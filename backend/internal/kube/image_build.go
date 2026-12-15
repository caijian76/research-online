package kube

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const ImageBuildLabel = "research-image-build"

type ImageBuildSpec struct {
	ID              int64
	Namespace       string
	JobName         string
	PVCName         string
	SecretName      string
	SourceUpperPath string
	BuilderImage    string
	BaseImageRef    string
	TargetRef       string
	Insecure        bool
	Timeout         time.Duration
	MaxLayerBytes   int64
	AliasIP         string
	AliasHost       string
}

type ImageJobState struct {
	State   string // running | succeeded | failed | missing
	Message string
}

func (c *Client) EnsureImageBuildSecret(ctx context.Context, namespace, name string, dockerConfig []byte) error {
	if len(dockerConfig) == 0 {
		return nil
	}
	sec := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, Labels: map[string]string{"app": "research-image-build"}},
		Type:       corev1.SecretTypeDockerConfigJson,
		Data:       map[string][]byte{corev1.DockerConfigJsonKey: dockerConfig},
	}
	existing, err := c.cs.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = c.cs.CoreV1().Secrets(namespace).Create(ctx, sec, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	sec.ResourceVersion = existing.ResourceVersion
	_, err = c.cs.CoreV1().Secrets(namespace).Update(ctx, sec, metav1.UpdateOptions{})
	return err
}

func (c *Client) EnsureImageBuildPVC(ctx context.Context, namespace, pvcName, sourcePVCName, snapshotName, buildID string, sizeBytes int64) error {
	if _, err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, pvcName, metav1.GetOptions{}); err == nil {
		return nil
	} else if !apierrors.IsNotFound(err) {
		return err
	}
	scName := c.storageClass
	accessModes := []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}
	size := resource.NewQuantity(sizeBytes, resource.BinarySI)
	if sourcePVC, err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, sourcePVCName, metav1.GetOptions{}); err == nil {
		if sourcePVC.Spec.StorageClassName != nil && *sourcePVC.Spec.StorageClassName != "" {
			scName = *sourcePVC.Spec.StorageClassName
		}
		if len(sourcePVC.Spec.AccessModes) > 0 {
			accessModes = sourcePVC.Spec.AccessModes
		}
		if sizeBytes <= 0 {
			if q, ok := sourcePVC.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
				size = &q
			}
		}
	}
	if sizeBytes <= 0 {
		size = resource.NewQuantity(1*1024*1024*1024, resource.BinarySI)
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      pvcName,
			Namespace: namespace,
			Labels:    map[string]string{ImageBuildLabel: buildID, "app": "research-image-build"},
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      accessModes,
			StorageClassName: ptrString(scName),
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: *size},
			},
			DataSource: &corev1.TypedLocalObjectReference{
				APIGroup: ptrString("snapshot.storage.k8s.io"),
				Kind:     "VolumeSnapshot",
				Name:     snapshotName,
			},
		},
	}
	if _, err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Create(ctx, pvc, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("创建构建临时 PVC 失败: %w", err)
	}
	return nil
}

func (c *Client) WaitPVCBound(ctx context.Context, namespace, name string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		pvc, err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if pvc.Status.Phase == corev1.ClaimBound {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("等待快照克隆 PVC 就绪超时")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (c *Client) CreateImageBuildJob(ctx context.Context, spec ImageBuildSpec) error {
	if spec.Timeout <= 0 {
		spec.Timeout = 30 * time.Minute
	}
	if spec.MaxLayerBytes <= 0 {
		spec.MaxLayerBytes = 5 * 1024 * 1024 * 1024
	}
	if _, err := c.cs.BatchV1().Jobs(spec.Namespace).Get(ctx, spec.JobName, metav1.GetOptions{}); err == nil {
		return nil
	} else if !apierrors.IsNotFound(err) {
		return err
	}
	buildLabel := strconv.FormatInt(spec.ID, 10)
	deadline := int64(spec.Timeout.Seconds())
	insecure := ""
	if spec.Insecure {
		insecure = " --insecure"
	}
	script := fmt.Sprintf(`set -e
test -d "$UPPER"
rpimage-export --upper "$UPPER" --output /work/layer.tar.gz
ls -lh /work/layer.tar.gz
if crane digest%s "$TARGET" >/dev/null 2>&1; then echo "TAG_EXISTS"; exit 1; fi
crane append%s -b "$BASE" -f /work/layer.tar.gz -t "$TARGET"
DIGEST=$(crane digest%s "$TARGET")
echo "BUILD_MANIFEST_DIGEST=$DIGEST"
`, insecure, insecure, insecure)
	workLimit := resource.NewQuantity(spec.MaxLayerBytes, resource.BinarySI)
	volumes := []corev1.Volume{
		{Name: "source", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: spec.PVCName}}},
		{Name: "work", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{SizeLimit: workLimit}}},
	}
	mounts := []corev1.VolumeMount{
		{Name: "source", MountPath: "/source-pvc", ReadOnly: true},
		{Name: "work", MountPath: "/work"},
	}
	var pullSecrets []corev1.LocalObjectReference
	if spec.SecretName != "" {
		pullSecrets = []corev1.LocalObjectReference{{Name: spec.SecretName}}
		volumes = append(volumes, corev1.Volume{Name: "auth", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{
			SecretName: spec.SecretName,
			Items:      []corev1.KeyToPath{{Key: corev1.DockerConfigJsonKey, Path: "config.json"}},
		}}})
		mounts = append(mounts, corev1.VolumeMount{Name: "auth", MountPath: "/auth", ReadOnly: true})
	}
	var hostAliases []corev1.HostAlias
	if spec.AliasIP != "" && spec.AliasHost != "" {
		hostAliases = []corev1.HostAlias{{IP: spec.AliasIP, Hostnames: []string{spec.AliasHost}}}
	}
	podSpec := corev1.PodSpec{
		RestartPolicy:                corev1.RestartPolicyNever,
		AutomountServiceAccountToken: ptrBool(false),
		ImagePullSecrets:             pullSecrets,
		HostAliases:                  hostAliases,
		SecurityContext:              &corev1.PodSecurityContext{SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}},
		Containers: []corev1.Container{{
			Name:            "builder",
			Image:           spec.BuilderImage,
			ImagePullPolicy: corev1.PullIfNotPresent,
			Command:         []string{"/bin/sh", "-ec"},
			Args:            []string{script},
			Env: []corev1.EnvVar{
				{Name: "DOCKER_CONFIG", Value: "/auth"},
				{Name: "BASE", Value: spec.BaseImageRef},
				{Name: "TARGET", Value: spec.TargetRef},
				{Name: "UPPER", Value: spec.SourceUpperPath},
			},
			SecurityContext: &corev1.SecurityContext{
				RunAsUser:                ptrInt64(0),
				AllowPrivilegeEscalation: ptrBool(false),
				Capabilities:             &corev1.Capabilities{Add: []corev1.Capability{"SYS_ADMIN"}},
			},
			Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("200m"),
					corev1.ResourceMemory: resource.MustParse("256Mi"),
				},
				Limits: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("2"),
					corev1.ResourceMemory: resource.MustParse("2Gi"),
				},
			},
			VolumeMounts: mounts,
		}},
		Volumes: volumes,
	}
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      spec.JobName,
			Namespace: spec.Namespace,
			Labels:    map[string]string{ImageBuildLabel: buildLabel, "app": "research-image-build"},
		},
		Spec: batchv1.JobSpec{
			BackoffLimit:          ptrInt32(0),
			ActiveDeadlineSeconds: &deadline,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{ImageBuildLabel: buildLabel, "app": "research-image-build"}},
				Spec:       podSpec,
			},
		},
	}
	if _, err := c.cs.BatchV1().Jobs(spec.Namespace).Create(ctx, job, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("创建镜像构建 Job 失败: %w", err)
	}
	return nil
}

func (c *Client) GetImageBuildJobState(ctx context.Context, namespace, jobName string) (ImageJobState, error) {
	job, err := c.cs.BatchV1().Jobs(namespace).Get(ctx, jobName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return ImageJobState{State: "missing"}, nil
	}
	if err != nil {
		return ImageJobState{}, err
	}
	for _, cond := range job.Status.Conditions {
		if cond.Status != corev1.ConditionTrue {
			continue
		}
		switch cond.Type {
		case batchv1.JobComplete:
			return ImageJobState{State: "succeeded"}, nil
		case batchv1.JobFailed:
			msg := cond.Message
			if cond.Reason != "" {
				msg = cond.Reason + ": " + msg
			}
			return ImageJobState{State: "failed", Message: msg}, nil
		}
	}
	if job.Status.Succeeded > 0 {
		return ImageJobState{State: "succeeded"}, nil
	}
	if job.Status.Failed > 0 {
		return ImageJobState{State: "failed", Message: "构建 Job 失败"}, nil
	}
	return ImageJobState{State: "running"}, nil
}

func (c *Client) GetImageBuildJobLogs(ctx context.Context, namespace, jobName string, tailLines int64) (string, error) {
	pods, err := c.cs.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: "job-name=" + jobName})
	if err != nil {
		return "", err
	}
	if len(pods.Items) == 0 {
		return "", errors.New("未找到构建 Pod")
	}
	pod := pods.Items[len(pods.Items)-1]
	limit := int64(64 * 1024)
	req := c.cs.CoreV1().Pods(namespace).GetLogs(pod.Name, &corev1.PodLogOptions{Container: "builder", TailLines: &tailLines, LimitBytes: &limit})
	rc, err := req.Stream(ctx)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (c *Client) DeleteImageBuildResources(ctx context.Context, namespace, jobName, pvcName, secretName string) {
	bg := metav1.DeletePropagationBackground
	if jobName != "" {
		_ = c.cs.BatchV1().Jobs(namespace).Delete(ctx, jobName, metav1.DeleteOptions{PropagationPolicy: &bg})
	}
	if pvcName != "" {
		_ = c.cs.CoreV1().PersistentVolumeClaims(namespace).Delete(ctx, pvcName, metav1.DeleteOptions{})
	}
	if secretName != "" {
		_ = c.cs.CoreV1().Secrets(namespace).Delete(ctx, secretName, metav1.DeleteOptions{})
	}
}

func ptrInt32(v int32) *int32 { return &v }

// PodImageDigest 返回运行中环境 workspace 容器实际使用的镜像 digest。
func (c *Client) PodImageDigest(ctx context.Context, namespace, podName string) (string, bool) {
	pod, err := c.cs.CoreV1().Pods(namespace).Get(ctx, podName, metav1.GetOptions{})
	if err != nil {
		return "", false
	}
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.Name != "workspace" {
			continue
		}
		id := cs.ImageID
		if i := strings.LastIndex(id, "@"); i >= 0 {
			d := id[i+1:]
			if strings.HasPrefix(d, "sha256:") {
				return d, true
			}
		}
	}
	return "", false
}
