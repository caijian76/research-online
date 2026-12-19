package kube

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	rootPVNamespace        = "rootpv-system"
	rootPVControllerName   = "persistent-rootfs-controller"
	rootPVDaemonSetName    = "persistent-rootfsd"
	rootPVNodeReadyKey     = "openfuyao.cn/persistent-rootfs-ready"
	lxcfsNamespace         = "kube-system"
	lxcfsDaemonSetName     = "lxcfs"
	lxcfsWebhookDeployment = "lxcfs-admission-webhook-deployment"
)

func isRBDCSIProvisioner(provisioner string) bool {
	return provisioner == "rbd.csi.ceph.com" || strings.HasSuffix(provisioner, ".rbd.csi.ceph.com")
}

func isCephFSCIProvisioner(provisioner string) bool {
	return provisioner == "cephfs.csi.ceph.com" || strings.HasSuffix(provisioner, ".cephfs.csi.ceph.com")
}

// CheckDependencies 启动前检查集群必需依赖：StorageClass、RootPV、lxcfs。
func (c *Client) CheckDependencies(ctx context.Context) error {
	checks := []struct {
		name string
		run  func(context.Context) error
	}{
		{"STORAGE_CLASS", c.checkBlockStorageClass},
		{"SHARED_STORAGE_CLASS", c.checkSharedStorageClass},
		{"RootPV API", c.checkRootPVAPI},
		{"RootPV controller", c.checkRootPVController},
		{"RootPV daemonset", c.checkRootPVDaemonSet},
		{"RootPV nodes", c.checkRootPVNodes},
		{"lxcfs daemonset", c.checkLXCFSDaemonSet},
		{"lxcfs admission webhook", c.checkLXCFSWebhook},
	}
	var failures []string
	for _, check := range checks {
		if err := check.run(ctx); err != nil {
			log.Printf("startup dependency check failed: %s: %v", check.name, err)
			failures = append(failures, fmt.Sprintf("%s: %v", check.name, err))
			continue
		}
		log.Printf("startup dependency check ok: %s", check.name)
	}
	if len(failures) > 0 {
		return errors.New(strings.Join(failures, "; "))
	}
	return nil
}

func (c *Client) checkBlockStorageClass(ctx context.Context) error {
	name := strings.TrimSpace(c.storageClass)
	if name == "" {
		return errors.New("STORAGE_CLASS 未配置")
	}
	sc, err := c.cs.StorageV1().StorageClasses().Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("获取存储类 %q 失败: %w", name, err)
	}
	if !isRBDCSIProvisioner(sc.Provisioner) {
		return fmt.Errorf("存储类 %q 的 provisioner %q 不是 Ceph RBD CSI 驱动（需为 rbd.csi.ceph.com）", name, sc.Provisioner)
	}
	snapshotClass, err := c.snapshotClassForStorageClass(ctx, name)
	if err != nil {
		return fmt.Errorf("存储类 %q 不支持卷快照: %w", name, err)
	}
	log.Printf("startup dependency check info: STORAGE_CLASS=%s provisioner=%s snapshotClass=%s", name, sc.Provisioner, snapshotClass)
	if sc.AllowVolumeExpansion == nil || !*sc.AllowVolumeExpansion {
		log.Printf("startup dependency check warning: 存储类 %q 未开启 allowVolumeExpansion，PVC 在线扩容不可用", name)
	}
	return nil
}

func (c *Client) checkSharedStorageClass(ctx context.Context) error {
	name := strings.TrimSpace(c.sharedStorageClass)
	if name == "" {
		return errors.New("SHARED_STORAGE_CLASS 未配置")
	}
	sc, err := c.cs.StorageV1().StorageClasses().Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("获取存储类 %q 失败: %w", name, err)
	}
	if !isCephFSCIProvisioner(sc.Provisioner) {
		return fmt.Errorf("存储类 %q 的 provisioner %q 不是 CephFS CSI 驱动（需为 cephfs.csi.ceph.com）", name, sc.Provisioner)
	}
	log.Printf("startup dependency check info: SHARED_STORAGE_CLASS=%s provisioner=%s", name, sc.Provisioner)
	return nil
}

func (c *Client) checkRootPVAPI(ctx context.Context) error {
	if c.disc == nil {
		return errors.New("Kubernetes discovery client 未初始化")
	}
	resources, err := c.disc.ServerResourcesForGroupVersion("openfuyao.cn/v1alpha1")
	if err != nil {
		return fmt.Errorf("OpenFuyao RootPV API 不可用: %w", err)
	}
	for _, res := range resources.APIResources {
		if res.Name == "persistentrootfses" {
			return nil
		}
	}
	return errors.New("OpenFuyao RootPV API 缺少 persistentrootfses 资源")
}

func (c *Client) checkRootPVController(ctx context.Context) error {
	dep, err := c.cs.AppsV1().Deployments(rootPVNamespace).Get(ctx, rootPVControllerName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("获取 Deployment %s/%s 失败: %w", rootPVNamespace, rootPVControllerName, err)
	}
	desired := int32(1)
	if dep.Spec.Replicas != nil {
		desired = *dep.Spec.Replicas
	}
	if desired <= 0 {
		return fmt.Errorf("Deployment %s/%s 副本数为 0", rootPVNamespace, rootPVControllerName)
	}
	if dep.Status.AvailableReplicas < desired {
		return fmt.Errorf("Deployment %s/%s 未就绪: available=%d desired=%d", rootPVNamespace, rootPVControllerName, dep.Status.AvailableReplicas, desired)
	}
	return nil
}

func (c *Client) checkRootPVDaemonSet(ctx context.Context) error {
	ds, err := c.cs.AppsV1().DaemonSets(rootPVNamespace).Get(ctx, rootPVDaemonSetName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("获取 DaemonSet %s/%s 失败: %w", rootPVNamespace, rootPVDaemonSetName, err)
	}
	desired := ds.Status.DesiredNumberScheduled
	if desired <= 0 {
		return fmt.Errorf("DaemonSet %s/%s 期望调度数为 0（请确认存在带 %s=true 标签的节点）", rootPVNamespace, rootPVDaemonSetName, rootPVNodeKey)
	}
	if ds.Status.NumberReady < desired {
		return fmt.Errorf("DaemonSet %s/%s 未全部就绪: ready=%d desired=%d", rootPVNamespace, rootPVDaemonSetName, ds.Status.NumberReady, desired)
	}
	return nil
}

func (c *Client) checkRootPVNodes(ctx context.Context) error {
	nodes, err := c.cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{LabelSelector: rootPVNodeKey + "=true"})
	if err != nil {
		return fmt.Errorf("列出 RootPV 节点失败: %w", err)
	}
	readyCount := 0
	for i := range nodes.Items {
		node := &nodes.Items[i]
		if node.Labels[rootPVNodeReadyKey] != "true" {
			continue
		}
		if nodeReady(node) {
			readyCount++
		}
	}
	if readyCount == 0 {
		return fmt.Errorf("没有处于 Ready 且同时带有 %s=true、%s=true 标签的 RootPV 节点", rootPVNodeKey, rootPVNodeReadyKey)
	}
	log.Printf("startup dependency check info: RootPV ready nodes=%d", readyCount)
	return nil
}

func nodeReady(node *corev1.Node) bool {
	for _, cond := range node.Status.Conditions {
		if cond.Type == corev1.NodeReady {
			return cond.Status == corev1.ConditionTrue
		}
	}
	return false
}

func (c *Client) checkLXCFSDaemonSet(ctx context.Context) error {
	ds, err := c.cs.AppsV1().DaemonSets(lxcfsNamespace).Get(ctx, lxcfsDaemonSetName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("获取 DaemonSet %s/%s 失败: %w", lxcfsNamespace, lxcfsDaemonSetName, err)
	}
	desired := ds.Status.DesiredNumberScheduled
	if desired <= 0 {
		return fmt.Errorf("DaemonSet %s/%s 期望调度数为 0", lxcfsNamespace, lxcfsDaemonSetName)
	}
	if ds.Status.NumberReady < desired {
		return fmt.Errorf("DaemonSet %s/%s 未全部就绪: ready=%d desired=%d", lxcfsNamespace, lxcfsDaemonSetName, ds.Status.NumberReady, desired)
	}
	return nil
}

func (c *Client) checkLXCFSWebhook(ctx context.Context) error {
	dep, err := c.cs.AppsV1().Deployments(lxcfsNamespace).Get(ctx, lxcfsWebhookDeployment, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("获取 Deployment %s/%s 失败: %w", lxcfsNamespace, lxcfsWebhookDeployment, err)
	}
	desired := int32(1)
	if dep.Spec.Replicas != nil {
		desired = *dep.Spec.Replicas
	}
	if desired <= 0 {
		return fmt.Errorf("Deployment %s/%s 副本数为 0", lxcfsNamespace, lxcfsWebhookDeployment)
	}
	if dep.Status.AvailableReplicas < desired {
		return fmt.Errorf("Deployment %s/%s 未就绪: available=%d desired=%d", lxcfsNamespace, lxcfsWebhookDeployment, dep.Status.AvailableReplicas, desired)
	}
	return nil
}
