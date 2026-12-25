package kube

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"
)

// ListNamespacesByPrefix 返回带有指定前缀的全部命名空间，用于清理旧团队命名空间。
func (c *Client) ListNamespacesByPrefix(ctx context.Context, prefix string) ([]string, error) {
	list, err := c.cs.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, ns := range list.Items {
		if strings.HasPrefix(ns.Name, prefix) {
			out = append(out, ns.Name)
		}
	}
	return out, nil
}

func (c *Client) PVCExists(ctx context.Context, namespace, name string) (bool, error) {
	_, err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// DeleteNamespaceQuota 在迁移旧团队命名空间期间移除旧的 ResourceQuota，
// 避免恢复快照临时 PVC / 辅助 Pod 被旧团队配额拦截；旧命名空间后续会被整体清理。
func (c *Client) DeleteNamespaceQuota(ctx context.Context, namespace string) error {
	err := c.cs.CoreV1().ResourceQuotas(namespace).Delete(ctx, QuotaName, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	return nil
}

func (c *Client) GetPVC(ctx context.Context, namespace, name string) (*corev1.PersistentVolumeClaim, error) {
	return c.cs.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, name, metav1.GetOptions{})
}

func (c *Client) DeleteLegacyNamespace(ctx context.Context, namespace string) error {
	if namespace == "" || namespace == c.workspaceNamespace {
		return fmt.Errorf("拒绝删除命名空间 %q", namespace)
	}
	if err := c.cs.CoreV1().Namespaces().Delete(ctx, namespace, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	deadline := time.Now().Add(2 * time.Minute)
	for {
		_, err := c.cs.CoreV1().Namespaces().Get(ctx, namespace, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待旧命名空间 %s 删除超时", namespace)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (c *Client) DeletePodAndWait(ctx context.Context, namespace, name string) error {
	grace := int64(0)
	if err := c.cs.CoreV1().Pods(namespace).Delete(ctx, name, metav1.DeleteOptions{GracePeriodSeconds: &grace}); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		_, err := c.cs.CoreV1().Pods(namespace).Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待 Pod %s/%s 删除超时", namespace, name)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (c *Client) DeletePVC(ctx context.Context, namespace, name string) error {
	if err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	deadline := time.Now().Add(120 * time.Second)
	for {
		_, err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待 PVC %s/%s 删除超时", namespace, name)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func waitPVCPVCBound(ctx context.Context, c *Client, namespace, name string, timeout time.Duration) error {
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
			return fmt.Errorf("等待 PVC %s/%s 就绪超时", namespace, name)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// CreatePVCFromSnapshot 在指定命名空间按模板 PVC 的规格从快照恢复出新的 PVC。
func (c *Client) CreatePVCFromSnapshot(ctx context.Context, namespace, pvcName, snapshotName string, template *corev1.PersistentVolumeClaim) error {
	if exists, err := c.PVCExists(ctx, namespace, pvcName); err != nil {
		return err
	} else if exists {
		return nil
	}
	size := template.Spec.Resources.Requests[corev1.ResourceStorage]
	accessModes := template.Spec.AccessModes
	if len(accessModes) == 0 {
		accessModes = []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      pvcName,
			Namespace: namespace,
			Labels:    map[string]string{PlatformLabel: "true", "research-migration": "true"},
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      accessModes,
			StorageClassName: template.Spec.StorageClassName,
			VolumeMode:       template.Spec.VolumeMode,
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: size},
			},
			DataSource: &corev1.TypedLocalObjectReference{
				APIGroup: ptrString("snapshot.storage.k8s.io"),
				Kind:     "VolumeSnapshot",
				Name:     snapshotName,
			},
		},
	}
	if _, err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Create(ctx, pvc, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		return err
	}
	return waitPVCPVCBound(ctx, c, namespace, pvcName, 10*time.Minute)
}

func (c *Client) createCopyPod(ctx context.Context, namespace, name, pvcName, helperImage string, readOnly bool) error {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			Labels:    map[string]string{PlatformLabel: "true", "research-migration": "true"},
		},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,
			Containers: []corev1.Container{{
				Name:    "copy",
				Image:   helperImage,
				Command: []string{"sh", "-c", "trap 'exit 0' TERM INT; sleep 86400 & wait"},
				VolumeMounts: []corev1.VolumeMount{{
					Name:      "data",
					MountPath: "/data",
					ReadOnly:  readOnly,
				}},
				SecurityContext: &corev1.SecurityContext{
					RunAsUser: ptrInt64(0),
				},
			}},
			Volumes: []corev1.Volume{{
				Name: "data",
				VolumeSource: corev1.VolumeSource{
					PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: pvcName,
						ReadOnly:  readOnly,
					},
				},
			}},
		},
	}
	if _, err := c.cs.CoreV1().Pods(namespace).Create(ctx, pod, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		return err
	}
	deadline := time.Now().Add(10 * time.Minute)
	for {
		p, err := c.cs.CoreV1().Pods(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if p.Status.Phase == corev1.PodRunning {
			return nil
		}
		if p.Status.Phase == corev1.PodFailed || p.Status.Phase == corev1.PodSucceeded {
			return fmt.Errorf("数据复制辅助 Pod %s/%s 异常退出: %s", namespace, name, p.Status.Message)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待数据复制辅助 Pod %s/%s 启动超时", namespace, name)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (c *Client) execPod(ctx context.Context, namespace, podName string, command []string, stdin io.Reader, stdout, stderr io.Writer) error {
	req := c.cs.CoreV1().RESTClient().Post().
		Resource("pods").Name(podName).Namespace(namespace).SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: "copy",
			Command:   command,
			Stdin:     stdin != nil,
			Stdout:    stdout != nil,
			Stderr:    true,
		}, scheme.ParameterCodec)
	exec, err := remotecommand.NewSPDYExecutor(c.cfg, "POST", req.URL())
	if err != nil {
		return err
	}
	return exec.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdin:  stdin,
		Stdout: stdout,
		Stderr: stderr,
	})
}

// CopyPVC 把源 PVC 的全部数据通过辅助 Pod 流式复制到目标命名空间的新 PVC。
func (c *Client) CopyPVC(ctx context.Context, srcNS, srcPVC, dstNS, dstPVC, helperImage string) error {
	src, err := c.cs.CoreV1().PersistentVolumeClaims(srcNS).Get(ctx, srcPVC, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("读取源 PVC %s/%s 失败: %w", srcNS, srcPVC, err)
	}
	if exists, err := c.PVCExists(ctx, dstNS, dstPVC); err != nil {
		return err
	} else if exists {
		return fmt.Errorf("目标 PVC %s/%s 已存在，请先确认是否已完成迁移或手动清理后重试", dstNS, dstPVC)
	}
	dst := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      dstPVC,
			Namespace: dstNS,
			Labels:    map[string]string{PlatformLabel: "true", "research-migration": "true"},
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      src.Spec.AccessModes,
			StorageClassName: src.Spec.StorageClassName,
			VolumeMode:       src.Spec.VolumeMode,
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{
					corev1.ResourceStorage: src.Spec.Resources.Requests[corev1.ResourceStorage],
				},
			},
		},
	}
	if _, err := c.cs.CoreV1().PersistentVolumeClaims(dstNS).Create(ctx, dst, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("创建目标 PVC %s/%s 失败: %w", dstNS, dstPVC, err)
	}
	if err := waitPVCPVCBound(ctx, c, dstNS, dstPVC, 10*time.Minute); err != nil {
		return err
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	srcPodName := "rp-mig-src-" + suffix
	dstPodName := "rp-mig-dst-" + suffix
	if err := c.createCopyPod(ctx, srcNS, srcPodName, srcPVC, helperImage, true); err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		_ = c.DeletePodAndWait(cleanupCtx, srcNS, srcPodName)
		cancel()
	}()
	if err := c.createCopyPod(ctx, dstNS, dstPodName, dstPVC, helperImage, false); err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		_ = c.DeletePodAndWait(cleanupCtx, dstNS, dstPodName)
		cancel()
	}()

	pr, pw := io.Pipe()
	var srcErr, dstErr bytes.Buffer
	srcDone := make(chan error, 1)
	go func() {
		err := c.execPod(ctx, srcNS, srcPodName,
			[]string{"sh", "-c", "tar --xattrs -C /data -cf - ."},
			nil, pw, &srcErr)
		_ = pw.CloseWithError(err)
		srcDone <- err
	}()
	err = c.execPod(ctx, dstNS, dstPodName,
		[]string{"sh", "-c", "tar --xattrs -C /data -xf -"},
		pr, nil, &dstErr)
	if err != nil {
		_ = pr.CloseWithError(err)
	}
	srcExecErr := <-srcDone
	if err != nil {
		return fmt.Errorf("复制 PVC %s/%s -> %s/%s 失败（目标端）: %w, stderr=%s", srcNS, srcPVC, dstNS, dstPVC, err, dstErr.String())
	}
	if srcExecErr != nil {
		return fmt.Errorf("复制 PVC %s/%s -> %s/%s 失败（源端）: %w, stderr=%s", srcNS, srcPVC, dstNS, dstPVC, srcExecErr, srcErr.String())
	}
	return nil
}

// CopyEnvServices 把旧命名空间中属于某个环境的全部 Service 复制到目标命名空间，
// 保留 NodePort；为释放端口会先删除旧 Service。
func (c *Client) CopyEnvServices(ctx context.Context, oldNS, newNS, podName string) error {
	svcs, err := c.cs.CoreV1().Services(oldNS).List(ctx, metav1.ListOptions{
		LabelSelector: EnvLabel + "=" + podName,
	})
	if err != nil {
		return err
	}
	for i := range svcs.Items {
		old := svcs.Items[i]
		clone := old.DeepCopy()
		clone.Namespace = newNS
		clone.ResourceVersion = ""
		clone.UID = ""
		clone.SelfLink = ""
		clone.CreationTimestamp = metav1.Time{}
		clone.ManagedFields = nil
		clone.DeletionTimestamp = nil
		clone.DeletionGracePeriodSeconds = nil
		if clone.Spec.ClusterIP == corev1.ClusterIPNone {
			clone.Spec.ClusterIP = corev1.ClusterIPNone
			clone.Spec.ClusterIPs = []string{corev1.ClusterIPNone}
		} else {
			clone.Spec.ClusterIP = ""
			clone.Spec.ClusterIPs = nil
		}
		if clone.Spec.Type == corev1.ServiceTypeNodePort {
			clone.Spec.HealthCheckNodePort = 0
		}
		if err := c.cs.CoreV1().Services(oldNS).Delete(ctx, old.Name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
		deadline := time.Now().Add(30 * time.Second)
		for {
			_, getErr := c.cs.CoreV1().Services(oldNS).Get(ctx, old.Name, metav1.GetOptions{})
			if apierrors.IsNotFound(getErr) {
				break
			}
			if getErr != nil {
				return getErr
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("等待旧 Service %s/%s 删除超时", oldNS, old.Name)
			}
			time.Sleep(200 * time.Millisecond)
		}
		if _, err := c.cs.CoreV1().Services(newNS).Create(ctx, clone, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("创建目标 Service %s/%s 失败: %w", newNS, clone.Name, err)
		}
	}
	return nil
}
