package kube

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	listersv1 "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/remotecommand"

	"research-platform/backend/internal/models"
)

const (
	EnvLabel           = "research-env"
	PlatformLabel      = "research-platform"
	UnitLabel          = "research-unit"
	UserLabel          = "research-user"
	QuotaName          = "research-unit-quota"
	LimitRangeName     = "research-unit-limits"
	HeadlessLabel      = "research-headless"
	SharedStorageLabel = "research-shared-storage"
	rootPVNodeKey      = "openfuyao.cn/persistent-rootfs"
)

type Client struct {
	cs                 kubernetes.Interface
	dyn                dynamic.Interface
	disc               discovery.DiscoveryInterface
	cfg                *rest.Config
	storageClass       string
	sharedStorageClass string
	publicHost         string
	unitNSPrefix       string
	workspaceNamespace string
	podFactory         informers.SharedInformerFactory
	podLister          listersv1.PodLister
	podInformer        cache.SharedIndexInformer
	// Pod 状态变更通知：informer 事件节流后回调上层（由上层广播 WebSocket 信号）。
	changeMu     sync.Mutex
	onPodChange  func()
	changeSynced atomic.Bool
	lastChangeAt time.Time
	changeTimer  *time.Timer
}

// SetPodChangeHandler 设置 Pod 状态变更回调。上层据此广播 environments 信号，
// 让前端在环境启停导致 Pod 状态变化时实时刷新，无需轮询。
func (c *Client) SetPodChangeHandler(fn func()) {
	c.changeMu.Lock()
	defer c.changeMu.Unlock()
	c.onPodChange = fn
}

// notifyPodChange 对 informer 事件做节流合并：短时间内多次变化合并为一次回调，
// 保证启动过程中的中间态不会刷屏，同时用 trailing timer 确保最后一次变化一定会通知。
func (c *Client) notifyPodChange() {
	if !c.changeSynced.Load() {
		return
	}
	c.changeMu.Lock()
	defer c.changeMu.Unlock()
	if c.onPodChange == nil {
		return
	}
	const debounce = 800 * time.Millisecond
	now := time.Now()
	if now.Sub(c.lastChangeAt) >= debounce && c.changeTimer == nil {
		c.lastChangeAt = now
		fn := c.onPodChange
		go fn()
		return
	}
	if c.changeTimer != nil {
		c.changeTimer.Stop()
	}
	c.changeTimer = time.AfterFunc(debounce, func() {
		c.changeMu.Lock()
		c.changeTimer = nil
		c.lastChangeAt = time.Now()
		fn := c.onPodChange
		c.changeMu.Unlock()
		if fn != nil {
			fn()
		}
	})
}

var (
	snapshotGVR      = schema.GroupVersionResource{Group: "snapshot.storage.k8s.io", Version: "v1", Resource: "volumesnapshots"}
	snapshotClassGVR = schema.GroupVersionResource{Group: "snapshot.storage.k8s.io", Version: "v1", Resource: "volumesnapshotclasses"}
)

func New(storageClass, sharedStorageClass, publicHost, unitNSPrefix, workspaceNamespace string) (*Client, error) {
	var cfg *rest.Config
	var err error
	if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		cfg, err = rest.InClusterConfig()
	} else {
		kubeconfig := os.Getenv("KUBECONFIG")
		if kubeconfig == "" {
			home, _ := os.UserHomeDir()
			kubeconfig = filepath.Join(home, ".kube", "config")
		}
		cfg, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
	}
	if err != nil {
		return nil, err
	}
	cfg.QPS = 50
	cfg.Burst = 100
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	disc, err := discovery.NewDiscoveryClientForConfig(cfg)
	if err != nil {
		return nil, err
	}
	// 共享 informer：只缓存本平台的环境 Pod（带 research-platform=true label），
	// 所有 Pod 状态读走本地 lister，避免列表页对 apiserver 的 N+1 直连请求。
	factory := informers.NewSharedInformerFactoryWithOptions(cs, 5*time.Minute,
		informers.WithTweakListOptions(func(o *metav1.ListOptions) {
			o.LabelSelector = PlatformLabel + "=true"
		}))
	podInf := factory.Core().V1().Pods()
	return &Client{
		cs: cs, dyn: dyn, disc: disc, cfg: cfg, storageClass: storageClass, sharedStorageClass: sharedStorageClass, publicHost: publicHost, unitNSPrefix: unitNSPrefix, workspaceNamespace: workspaceNamespace,
		podFactory: factory, podLister: podInf.Lister(), podInformer: podInf.Informer(),
	}, nil
}

// StartInformers 启动共享 informer 并等待初始缓存同步完成。
// 必须在对外提供 HTTP 服务前调用，否则启动瞬间 lister 为空会导致状态误判。
func (c *Client) CleanupOrphanEnvironmentResources(ctx context.Context, existing map[string]map[string]bool) (int, error) {
	selector := PlatformLabel + "=true"
	deleted := 0
	var errs []string
	orphan := func(ns string, labels map[string]string) bool {
		name := labels[EnvLabel]
		if name == "" {
			return false
		}
		return !existing[ns][name]
	}
	if pods, err := c.cs.CoreV1().Pods("").List(ctx, metav1.ListOptions{LabelSelector: selector}); err != nil {
		errs = append(errs, "list pods: "+err.Error())
	} else {
		for i := range pods.Items {
			pod := &pods.Items[i]
			if !orphan(pod.Namespace, pod.Labels) {
				continue
			}
			if err := c.cs.CoreV1().Pods(pod.Namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
				errs = append(errs, "delete pod "+pod.Namespace+"/"+pod.Name+": "+err.Error())
			} else {
				deleted++
			}
		}
	}
	if svcs, err := c.cs.CoreV1().Services("").List(ctx, metav1.ListOptions{LabelSelector: selector}); err != nil {
		errs = append(errs, "list services: "+err.Error())
	} else {
		for i := range svcs.Items {
			svc := &svcs.Items[i]
			if !orphan(svc.Namespace, svc.Labels) {
				continue
			}
			if err := c.cs.CoreV1().Services(svc.Namespace).Delete(ctx, svc.Name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
				errs = append(errs, "delete service "+svc.Namespace+"/"+svc.Name+": "+err.Error())
			} else {
				deleted++
			}
		}
	}
	if pvcs, err := c.cs.CoreV1().PersistentVolumeClaims("").List(ctx, metav1.ListOptions{LabelSelector: selector}); err != nil {
		errs = append(errs, "list pvcs: "+err.Error())
	} else {
		for i := range pvcs.Items {
			pvc := &pvcs.Items[i]
			if pvc.Labels[SharedStorageLabel] == "true" || !orphan(pvc.Namespace, pvc.Labels) {
				continue
			}
			if err := c.cs.CoreV1().PersistentVolumeClaims(pvc.Namespace).Delete(ctx, pvc.Name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
				errs = append(errs, "delete pvc "+pvc.Namespace+"/"+pvc.Name+": "+err.Error())
			} else {
				deleted++
			}
		}
	}
	if len(errs) > 0 {
		return deleted, errors.New(strings.Join(errs, "; "))
	}
	return deleted, nil
}

func (c *Client) StartInformers(stopCh <-chan struct{}) error {
	// 订阅 Pod 变更用于向前端推送状态刷新信号。初始 list 会产生大量 Add 事件，
	// 故先由 changeSynced 门控屏蔽，等初始同步完成后再放开。
	c.podInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) { c.notifyPodChange() },
		UpdateFunc: func(oldObj, newObj any) {
			oldPod, ok1 := oldObj.(*corev1.Pod)
			newPod, ok2 := newObj.(*corev1.Pod)
			if ok1 && ok2 && oldPod.ResourceVersion == newPod.ResourceVersion {
				return // resync 无实质变化
			}
			c.notifyPodChange()
		},
		DeleteFunc: func(obj any) { c.notifyPodChange() },
	})
	c.podFactory.Start(stopCh)
	if !cache.WaitForCacheSync(stopCh, c.podInformer.HasSynced) {
		return errors.New("pod informer cache sync failed")
	}
	c.changeSynced.Store(true)
	return nil
}

// podFromCache 从 informer 本地缓存读取 Pod。NotFound 语义与直连 Get 一致，
// 调用方原有的 apierrors.IsNotFound 判断无需改动。
func (c *Client) podFromCache(namespace, name string) (*corev1.Pod, error) {
	return c.podLister.Pods(namespace).Get(name)
}

func (c *Client) PublicHost(ctx context.Context) string {
	if c.publicHost != "" {
		return c.publicHost
	}
	if ip, err := c.NodeAddress(ctx); err == nil && ip != "" {
		c.publicHost = ip
		return ip
	}
	return "127.0.0.1"
}

func (c *Client) WorkspaceNamespace() string {
	return c.workspaceNamespace
}

func (c *Client) NodeAddress(ctx context.Context) (string, error) {
	nodes, err := c.cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", err
	}
	for _, n := range nodes.Items {
		for _, addr := range n.Status.Addresses {
			if addr.Type == corev1.NodeInternalIP {
				return addr.Address, nil
			}
		}
	}
	if len(nodes.Items) > 0 {
		for _, addr := range nodes.Items[0].Status.Addresses {
			if addr.Type == corev1.NodeExternalIP {
				return addr.Address, nil
			}
		}
	}
	return "", fmt.Errorf("no node address found")
}

func (c *Client) NodeCapacity(ctx context.Context) ([]models.NodeInfo, int64, int64, error) {
	nodes, err := c.cs.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, 0, 0, err
	}
	out := make([]models.NodeInfo, 0, len(nodes.Items))
	var totalCPU, totalMem int64
	for _, n := range nodes.Items {
		info := models.NodeInfo{Name: n.Name}
		if cpu, ok := n.Status.Allocatable[corev1.ResourceCPU]; ok {
			info.CPUMilli = cpu.MilliValue()
		}
		if mem, ok := n.Status.Allocatable[corev1.ResourceMemory]; ok {
			info.MemMi = mem.Value() / (1024 * 1024)
		}
		for _, cond := range n.Status.Conditions {
			if cond.Type == corev1.NodeReady {
				info.Ready = cond.Status == corev1.ConditionTrue
			}
		}
		_, isControlPlane := n.Labels["node-role.kubernetes.io/control-plane"]
		_, isMaster := n.Labels["node-role.kubernetes.io/master"]
		if isControlPlane || isMaster {
			info.Role = "control-plane"
		} else {
			info.Role = "worker"
		}
		if info.Role != "control-plane" {
			totalCPU += info.CPUMilli
			totalMem += info.MemMi
		}
		out = append(out, info)
	}
	return out, totalCPU, totalMem, nil
}

const (
	PlatformReserveCPUMilliPerWorker = int64(2000)
	PlatformReserveMemMiPerWorker    = int64(4096)
)

// CalculatePlatformLimits 按 worker 节点可分配资源、每节点预留和超分率计算平台 CPU/内存上限。
func CalculatePlatformLimits(nodes []models.NodeInfo, cpuRatio, memRatio float64) (cpuMilli, memMi int64, workerCount int) {
	if cpuRatio < 1 {
		cpuRatio = 1
	}
	if memRatio < 1 {
		memRatio = 1
	}
	var totalCPU, totalMem int64
	for _, n := range nodes {
		if n.Role != "worker" {
			continue
		}
		workerCount++
		totalCPU += n.CPUMilli
		totalMem += n.MemMi
	}
	baseCPU := totalCPU - int64(workerCount)*PlatformReserveCPUMilliPerWorker
	if baseCPU < 0 {
		baseCPU = 0
	}
	baseMem := totalMem - int64(workerCount)*PlatformReserveMemMiPerWorker
	if baseMem < 0 {
		baseMem = 0
	}
	return int64(math.Round(float64(baseCPU) * cpuRatio)),
		int64(math.Round(float64(baseMem) * memRatio)),
		workerCount
}

func overcommittedRequest(limit int64, ratio float64) int64 {
	if ratio <= 1 || limit <= 0 {
		return limit
	}
	req := int64(math.Ceil(float64(limit) / ratio))
	if req < 1 {
		req = 1
	}
	if req > limit {
		req = limit
	}
	return req
}

// EnsureWorkspaceNamespace 创建统一工作区命名空间并同步平台配额。
func (c *Client) EnsureWorkspaceNamespace(ctx context.Context, namespace string, cpuMilli, memMi, storageGi int64) error {
	if namespace == "" {
		return fmt.Errorf("workspace namespace is empty")
	}
	labels := map[string]string{
		PlatformLabel:               "true",
		"app.kubernetes.io/part-of": "research-platform",
		"lxcfs-admission-webhook":   "enabled",
	}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace, Labels: labels}}
	if _, err := c.cs.CoreV1().Namespaces().Create(ctx, ns, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		return err
	}
	const (
		buildReserveCPUMilli = int64(2000)
		buildReserveMemMi    = int64(2048)
	)
	quota := &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{Name: QuotaName, Namespace: namespace, Labels: labels},
		Spec: corev1.ResourceQuotaSpec{Hard: corev1.ResourceList{
			corev1.ResourceRequestsCPU:    *resource.NewMilliQuantity(cpuMilli+buildReserveCPUMilli, resource.DecimalSI),
			corev1.ResourceRequestsMemory: *resource.NewQuantity((memMi+buildReserveMemMi)*1024*1024, resource.BinarySI),
			corev1.ResourceLimitsCPU:      *resource.NewMilliQuantity(cpuMilli+buildReserveCPUMilli, resource.DecimalSI),
			corev1.ResourceLimitsMemory:   *resource.NewQuantity((memMi+buildReserveMemMi)*1024*1024, resource.BinarySI),
		}},
	}
	if err := c.applyQuota(ctx, quota); err != nil {
		return err
	}
	defReqCPU, defReqMem, defCPU, defMem := int64(200), int64(256), int64(500), int64(512)
	if defReqCPU > cpuMilli {
		defReqCPU = cpuMilli
	}
	if defCPU > cpuMilli {
		defCPU = cpuMilli
	}
	if defReqMem > memMi {
		defReqMem = memMi
	}
	if defMem > memMi {
		defMem = memMi
	}
	limitRange := &corev1.LimitRange{
		ObjectMeta: metav1.ObjectMeta{Name: LimitRangeName, Namespace: namespace, Labels: labels},
		Spec: corev1.LimitRangeSpec{Limits: []corev1.LimitRangeItem{{
			Type: corev1.LimitTypeContainer,
			Max: corev1.ResourceList{
				corev1.ResourceCPU:    *resource.NewMilliQuantity(cpuMilli+buildReserveCPUMilli, resource.DecimalSI),
				corev1.ResourceMemory: *resource.NewQuantity((memMi+buildReserveMemMi)*1024*1024, resource.BinarySI),
			},
			DefaultRequest: corev1.ResourceList{
				corev1.ResourceCPU:    *resource.NewMilliQuantity(defReqCPU, resource.DecimalSI),
				corev1.ResourceMemory: *resource.NewQuantity(defReqMem*1024*1024, resource.BinarySI),
			},
			Default: corev1.ResourceList{
				corev1.ResourceCPU:    *resource.NewMilliQuantity(defCPU, resource.DecimalSI),
				corev1.ResourceMemory: *resource.NewQuantity(defMem*1024*1024, resource.BinarySI),
			},
		}}},
	}
	if _, err := c.cs.CoreV1().LimitRanges(namespace).Create(ctx, limitRange, metav1.CreateOptions{}); err != nil {
		if !apierrors.IsAlreadyExists(err) {
			return err
		}
		existing, getErr := c.cs.CoreV1().LimitRanges(namespace).Get(ctx, LimitRangeName, metav1.GetOptions{})
		if getErr != nil {
			return getErr
		}
		limitRange.ResourceVersion = existing.ResourceVersion
		if _, err := c.cs.CoreV1().LimitRanges(namespace).Update(ctx, limitRange, metav1.UpdateOptions{}); err != nil {
			return err
		}
	}
	return nil
}

// EnsureUnitNamespace creates the unit namespace and enforces its ResourceQuota/LimitRange.
func (c *Client) EnsureUnitNamespace(ctx context.Context, name, slug, namespace string, cpuMilli, memMi, storageGi int64) error {
	if !strings.HasPrefix(namespace, c.unitNSPrefix) {
		return fmt.Errorf("invalid unit namespace %q", namespace)
	}
	labels := map[string]string{
		PlatformLabel:               "true",
		UnitLabel:                   slug,
		"app.kubernetes.io/part-of": "research-platform",
		// lxcfs admission webhook 按该 label 在 namespace 级别开启 lxcfs 挂载。
		"lxcfs-admission-webhook": "enabled",
	}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace, Labels: labels}}
	if _, err := c.cs.CoreV1().Namespaces().Create(ctx, ns, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		return err
	}

	// 预留少量平台构建资源配额，避免团队配额用满时无法创建镜像构建 Job 与临时 PVC；
	// 用户环境额度仍由平台数据库按团队上限严格校验。
	const (
		buildReserveCPUMilli = int64(2000)
		buildReserveMemMi    = int64(2048)
	)
	quota := &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{Name: QuotaName, Namespace: namespace, Labels: labels},
		Spec: corev1.ResourceQuotaSpec{Hard: corev1.ResourceList{
			corev1.ResourceRequestsCPU:    *resource.NewMilliQuantity(cpuMilli+buildReserveCPUMilli, resource.DecimalSI),
			corev1.ResourceRequestsMemory: *resource.NewQuantity((memMi+buildReserveMemMi)*1024*1024, resource.BinarySI),
			corev1.ResourceLimitsCPU:      *resource.NewMilliQuantity(cpuMilli+buildReserveCPUMilli, resource.DecimalSI),
			corev1.ResourceLimitsMemory:   *resource.NewQuantity((memMi+buildReserveMemMi)*1024*1024, resource.BinarySI),
		}},
	}
	if err := c.applyQuota(ctx, quota); err != nil {
		return err
	}

	defReqCPU, defReqMem, defCPU, defMem := int64(200), int64(256), int64(500), int64(512)
	if defReqCPU > cpuMilli {
		defReqCPU = cpuMilli
	}
	if defCPU > cpuMilli {
		defCPU = cpuMilli
	}
	if defReqMem > memMi {
		defReqMem = memMi
	}
	if defMem > memMi {
		defMem = memMi
	}
	limitRange := &corev1.LimitRange{
		ObjectMeta: metav1.ObjectMeta{Name: LimitRangeName, Namespace: namespace, Labels: labels},
		Spec: corev1.LimitRangeSpec{Limits: []corev1.LimitRangeItem{{
			Type: corev1.LimitTypeContainer,
			Max: corev1.ResourceList{
				corev1.ResourceCPU:    *resource.NewMilliQuantity(cpuMilli+buildReserveCPUMilli, resource.DecimalSI),
				corev1.ResourceMemory: *resource.NewQuantity((memMi+buildReserveMemMi)*1024*1024, resource.BinarySI),
			},
			DefaultRequest: corev1.ResourceList{
				corev1.ResourceCPU:    *resource.NewMilliQuantity(defReqCPU, resource.DecimalSI),
				corev1.ResourceMemory: *resource.NewQuantity(defReqMem*1024*1024, resource.BinarySI),
			},
			Default: corev1.ResourceList{
				corev1.ResourceCPU:    *resource.NewMilliQuantity(defCPU, resource.DecimalSI),
				corev1.ResourceMemory: *resource.NewQuantity(defMem*1024*1024, resource.BinarySI),
			},
		}}},
	}
	if _, err := c.cs.CoreV1().LimitRanges(namespace).Create(ctx, limitRange, metav1.CreateOptions{}); err != nil {
		if !apierrors.IsAlreadyExists(err) {
			return err
		}
		existing, getErr := c.cs.CoreV1().LimitRanges(namespace).Get(ctx, LimitRangeName, metav1.GetOptions{})
		if getErr != nil {
			return getErr
		}
		limitRange.ResourceVersion = existing.ResourceVersion
		if _, err := c.cs.CoreV1().LimitRanges(namespace).Update(ctx, limitRange, metav1.UpdateOptions{}); err != nil {
			return err
		}
	}
	_ = name
	return nil
}

func (c *Client) applyQuota(ctx context.Context, quota *corev1.ResourceQuota) error {
	existing, err := c.cs.CoreV1().ResourceQuotas(quota.Namespace).Get(ctx, quota.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = c.cs.CoreV1().ResourceQuotas(quota.Namespace).Create(ctx, quota, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	quota.ResourceVersion = existing.ResourceVersion
	_, err = c.cs.CoreV1().ResourceQuotas(quota.Namespace).Update(ctx, quota, metav1.UpdateOptions{})
	return err
}

func (c *Client) DeleteUnitNamespace(ctx context.Context, namespace string) error {
	if !strings.HasPrefix(namespace, c.unitNSPrefix) {
		return fmt.Errorf("refusing to delete non-unit namespace %q", namespace)
	}
	err := c.cs.CoreV1().Namespaces().Delete(ctx, namespace, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

func imagePullPolicyFor(image string) corev1.PullPolicy {
	if strings.Contains(image, "@") {
		return corev1.PullIfNotPresent
	}
	name := image
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	if !strings.Contains(name, ":") || strings.HasSuffix(name, ":latest") {
		return corev1.PullAlways
	}
	return corev1.PullIfNotPresent
}

func (c *Client) buildPod(e *models.Environment, sshPassword, vncPassword, coderPassword, jupyterPassword string, cpuOvercommitRatio, memOvercommitRatio float64) *corev1.Pod {
	if vncPassword == "" {
		vncPassword = "changeme"
	}
	labels := map[string]string{
		"app":         "research-workspace",
		PlatformLabel: "true",
		UnitLabel:     e.Namespace,
		UserLabel:     strings.ReplaceAll(e.Username, "_", "-"),
		EnvLabel:      e.PodName,
	}
	annotations := map[string]string{}
	var volumes []corev1.Volume
	var mounts []corev1.VolumeMount
	if e.RootPV {
		annotations["openfuyao.cn/persistent-rootfs"] = "true"
		annotations["openfuyao.cn/rootfs-container"] = "workspace"
		annotations["openfuyao.cn/rootfs-volume"] = "rootfs-data"
		annotations["openfuyao.cn/rootfs-path"] = "containers/" + e.PodName
		annotations["openfuyao.cn/rootfs-base-image-policy"] = "Strict"
		volumes = append(volumes, corev1.Volume{
			Name:         "rootfs-data",
			VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: e.PVCName}},
		})
	}
	if e.SharedStorageID > 0 && e.SharedPVCName != "" && e.SharedMountPath != "" {
		volumes = append(volumes, corev1.Volume{
			Name: "shared-storage",
			VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
				ClaimName: e.SharedPVCName,
				ReadOnly:  e.SharedReadOnly,
			}},
		})
		mounts = append(mounts, corev1.VolumeMount{
			Name:      "shared-storage",
			MountPath: e.SharedMountPath,
			ReadOnly:  e.SharedReadOnly,
		})
	}
	if e.ShmEnabled && e.ShmMi > 0 {
		shmLimit := *resource.NewQuantity(e.ShmMi*1024*1024, resource.BinarySI)
		volumes = append(volumes, corev1.Volume{
			Name: "dev-shm",
			VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{
					Medium:    corev1.StorageMediumMemory,
					SizeLimit: &shmLimit,
				},
			},
		})
		mounts = append(mounts, corev1.VolumeMount{Name: "dev-shm", MountPath: "/dev/shm"})
	}
	cpuLimit := *resource.NewMilliQuantity(e.CPUMilli, resource.DecimalSI)
	memLimit := *resource.NewQuantity(e.MemMi*1024*1024, resource.BinarySI)
	cpuRequest := *resource.NewMilliQuantity(overcommittedRequest(e.CPUMilli, cpuOvercommitRatio), resource.DecimalSI)
	memRequest := *resource.NewQuantity(overcommittedRequest(e.MemMi, memOvercommitRatio)*1024*1024, resource.BinarySI)
	requests := corev1.ResourceList{corev1.ResourceCPU: cpuRequest, corev1.ResourceMemory: memRequest}
	limits := corev1.ResourceList{corev1.ResourceCPU: cpuLimit, corev1.ResourceMemory: memLimit}
	if !e.RootPV && e.EphemeralStorageMi > 0 {
		ephemeral := *resource.NewQuantity(e.EphemeralStorageMi*1024*1024, resource.BinarySI)
		requests[corev1.ResourceEphemeralStorage] = ephemeral
		limits[corev1.ResourceEphemeralStorage] = ephemeral
	}
	services := "sshd"
	envVars := []corev1.EnvVar{{Name: "ROOT_PW", Value: sshPassword}}
	ports := []corev1.ContainerPort{{Name: "ssh", ContainerPort: e.SSHPort, Protocol: corev1.ProtocolTCP}}
	if e.Graphical {
		services = "sshd,vnc,websockify"
		envVars = append(envVars,
			corev1.EnvVar{Name: "VNC_PW", Value: vncPassword},
			corev1.EnvVar{Name: "VNC_GEOMETRY", Value: "1440x900"},
		)
		ports = append(ports, corev1.ContainerPort{Name: "novnc", ContainerPort: e.VNCPort, Protocol: corev1.ProtocolTCP})
	}
	if e.CoderEnabled && e.CoderPort > 0 {
		services += ",codeserver"
		// 工作区镜像需将 CODER_BASE_URL 传给 coderaft 的 --base-url。
		envVars = append(envVars,
			corev1.EnvVar{Name: "CODESERVER_PW", Value: coderPassword},
			corev1.EnvVar{Name: "CODER_BASE_URL", Value: fmt.Sprintf("/api/environments/%d/coder/", e.ID)},
		)
		ports = append(ports, corev1.ContainerPort{Name: "coder", ContainerPort: e.CoderPort, Protocol: corev1.ProtocolTCP})
	}
	if e.JupyterEnabled && e.JupyterPort > 0 {
		services += ",jupyter"
		// 工作区镜像需将 JUPYTER_BASE_URL 传给 --ServerApp.base_url。
		envVars = append(envVars,
			corev1.EnvVar{Name: "JUPYTER_PW", Value: jupyterPassword},
			corev1.EnvVar{Name: "JUPYTER_BASE_URL", Value: fmt.Sprintf("/api/environments/%d/jupyter/", e.ID)},
		)
		ports = append(ports, corev1.ContainerPort{Name: "jupyter", ContainerPort: e.JupyterPort, Protocol: corev1.ProtocolTCP})
	}
	seenServices := map[string]bool{}
	for _, token := range strings.Split(services, ",") {
		seenServices[strings.ToLower(token)] = true
	}
	for _, svc := range e.Services {
		if !svc.Enabled {
			continue
		}
		name := strings.TrimSpace(svc.Name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seenServices[key] {
			continue
		}
		seenServices[key] = true
		services += "," + key
	}
	envVars = append(envVars,
		corev1.EnvVar{Name: "SERVICES", Value: services},
		corev1.EnvVar{Name: "WORKSPACE_NAME", Value: e.Name},
	)
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:        e.PodName,
			Namespace:   e.Namespace,
			Labels:      labels,
			Annotations: annotations,
		},
		Spec: corev1.PodSpec{
			RestartPolicy:                 corev1.RestartPolicyAlways,
			TerminationGracePeriodSeconds: ptrInt64(15),
			EnableServiceLinks:            ptrBool(false),
			Containers: []corev1.Container{{
				Name:            "workspace",
				Image:           e.Image,
				ImagePullPolicy: imagePullPolicyFor(e.Image),
				Env:             envVars,
				Ports:           ports,
				VolumeMounts:    mounts,
				Resources: corev1.ResourceRequirements{
					Requests: requests,
					Limits:   limits,
				},
				ReadinessProbe: &corev1.Probe{
					ProbeHandler:        corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromString("ssh")}},
					InitialDelaySeconds: 5,
					PeriodSeconds:       10,
					FailureThreshold:    30,
				},
			}},
			Volumes: volumes,
		},
	}
	if e.RootPV {
		pod.Spec.NodeSelector = map[string]string{rootPVNodeKey: "true"}
	}
	return pod
}

// EnvironmentNameTaken 检查命名空间里是否已有同名 Pod、RootPV 的 PVC 或 headless Service。
// 非 headless Service 使用 svc-<主机名>-<kind> 命名，主机名禁止 svc- 前缀后
// 不会与其他环境派生出的 Service 撞名，这里无需再扫描派生 Service。
func (c *Client) EnvironmentNameTaken(ctx context.Context, namespace, podName string) (bool, error) {
	if _, err := c.podFromCache(namespace, podName); err == nil {
		return true, nil
	} else if !apierrors.IsNotFound(err) {
		return false, err
	}
	if _, err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, podName+"-rootfs", metav1.GetOptions{}); err == nil {
		return true, nil
	} else if !apierrors.IsNotFound(err) {
		return false, err
	}
	if _, err := c.cs.CoreV1().Services(namespace).Get(ctx, HeadlessServiceName(podName), metav1.GetOptions{}); err == nil {
		return true, nil
	} else if !apierrors.IsNotFound(err) {
		return false, err
	}
	return false, nil
}

func ownedByEnvironment(svc *corev1.Service, e *models.Environment) bool {
	return svc.Labels[PlatformLabel] == "true" && svc.Labels[EnvLabel] == e.PodName
}

// CreateEnvironment provisions the persistent volume for a new environment.
// The Pod and Services are only created when the environment is started.
func (c *Client) CreateEnvironment(ctx context.Context, e *models.Environment, sshPassword, vncPassword string) (int32, int32, error) {
	if e.RootPV && e.PVCName != "" {
		pvc := &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      e.PVCName,
				Namespace: e.Namespace,
				Labels:    map[string]string{EnvLabel: e.PodName, PlatformLabel: "true"},
			},
			Spec: corev1.PersistentVolumeClaimSpec{
				AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
				StorageClassName: ptrString(c.storageClass),
				Resources: corev1.VolumeResourceRequirements{
					Requests: corev1.ResourceList{corev1.ResourceStorage: *resource.NewQuantity(e.StorageGi*1024*1024*1024, resource.BinarySI)},
				},
			},
		}
		if _, err := c.cs.CoreV1().PersistentVolumeClaims(e.Namespace).Create(ctx, pvc, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
			return 0, 0, fmt.Errorf("create pvc: %w", err)
		}
	}
	return 0, 0, nil
}

// CreateSharedStoragePVC creates a ReadWriteMany PVC backing a user's shared storage.
func (c *Client) CreateSharedStoragePVC(ctx context.Context, namespace, pvcName, owner string, sizeGi int64) error {
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      pvcName,
			Namespace: namespace,
			Labels: map[string]string{
				PlatformLabel:      "true",
				SharedStorageLabel: "true",
				UserLabel:          owner,
			},
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteMany},
			StorageClassName: ptrString(c.sharedStorageClass),
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: *resource.NewQuantity(sizeGi*1024*1024*1024, resource.BinarySI)},
			},
		},
	}
	if _, err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Create(ctx, pvc, metav1.CreateOptions{}); err != nil {
		if apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("命名空间内已存在同名 PVC %s", pvcName)
		}
		return err
	}
	return nil
}

func (c *Client) DeleteSharedStoragePVC(ctx context.Context, namespace, pvcName string) error {
	if pvcName == "" {
		return nil
	}
	err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Delete(ctx, pvcName, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

// SharedStorageState returns bound / pending / lost / missing for a shared PVC.
func (c *Client) SharedStorageState(ctx context.Context, namespace, pvcName string) (string, error) {
	pvc, err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, pvcName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return "missing", nil
	}
	if err != nil {
		return "", err
	}
	switch pvc.Status.Phase {
	case corev1.ClaimBound:
		return "bound", nil
	case corev1.ClaimPending:
		return "pending", nil
	case corev1.ClaimLost:
		return "lost", nil
	default:
		return strings.ToLower(string(pvc.Status.Phase)), nil
	}
}

func (c *Client) ensureService(ctx context.Context, e *models.Environment, kind string, targetPort, port int32) (*corev1.Service, error) {
	svcName := ServiceName(e.PodName, kind)
	// 所有内置服务仅提供集群内 ClusterIP，由平台内部转发或由用户按需添加 NodePort 映射。
	desiredType := corev1.ServiceTypeClusterIP
	existing, err := c.cs.CoreV1().Services(e.Namespace).Get(ctx, svcName, metav1.GetOptions{})
	if err == nil {
		if !ownedByEnvironment(existing, e) {
			return nil, fmt.Errorf("service %s 已存在但不属于环境 %s，请清理后重试", svcName, e.PodName)
		}
		if existing.Spec.Type == desiredType {
			return existing, nil
		}
		// 存量环境从 NodePort 切换为 ClusterIP（或反向），重建以释放/分配端口。
		if err := c.cs.CoreV1().Services(e.Namespace).Delete(ctx, svcName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return nil, err
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			_, getErr := c.cs.CoreV1().Services(e.Namespace).Get(ctx, svcName, metav1.GetOptions{})
			if apierrors.IsNotFound(getErr) {
				break
			}
			if getErr != nil {
				return nil, getErr
			}
			if time.Now().After(deadline) {
				return nil, errors.New("等待旧 Service 释放超时")
			}
			time.Sleep(200 * time.Millisecond)
		}
	} else if !apierrors.IsNotFound(err) {
		return nil, err
	}
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      svcName,
			Namespace: e.Namespace,
			Labels:    map[string]string{EnvLabel: e.PodName, PlatformLabel: "true"},
		},
		Spec: corev1.ServiceSpec{
			Type:     desiredType,
			Selector: map[string]string{EnvLabel: e.PodName},
			Ports: []corev1.ServicePort{{
				Name:       kind,
				Port:       port,
				TargetPort: intstr.FromInt32(targetPort),
				Protocol:   corev1.ProtocolTCP,
			}},
		},
	}
	return c.cs.CoreV1().Services(e.Namespace).Create(ctx, svc, metav1.CreateOptions{})
}

// ensureHeadlessService 为环境创建与主机名同名的 headless Service，使同一团队
// （命名空间）内的其他环境能直接用「主机名」解析到该 Pod 的 IP。
//
// 必须是 headless：普通 ClusterIP 由 kube-proxy 只在 TCP/UDP 上做 DNAT，
// 发往 ClusterIP 的 ICMP 会被内核回 port unreachable，ping 不通。
// clusterIP: None 时 DNS 直接返回 Pod IP，不经过 VIP。
//
// PublishNotReadyAddresses 必须开：否则环境刚启动、readiness 未通过的几十秒内
// 该 Pod 不在 endpoints 里，其他环境会解析失败，看起来像环境有问题。
func (c *Client) ensureHeadlessService(ctx context.Context, e *models.Environment) error {
	svcName := HeadlessServiceName(e.PodName)
	if existing, err := c.cs.CoreV1().Services(e.Namespace).Get(ctx, svcName, metav1.GetOptions{}); err == nil {
		if !ownedByEnvironment(existing, e) {
			return fmt.Errorf("headless service %s 已存在但不属于环境 %s，请清理后重试", svcName, e.PodName)
		}
		return nil
	} else if !apierrors.IsNotFound(err) {
		return err
	}
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      svcName,
			Namespace: e.Namespace,
			Labels: map[string]string{
				EnvLabel:      e.PodName,
				PlatformLabel: "true",
				HeadlessLabel: "true",
			},
		},
		Spec: corev1.ServiceSpec{
			ClusterIP: corev1.ClusterIPNone,
			Selector:  map[string]string{EnvLabel: e.PodName},
			// 不声明 ports：headless Service 只负责让 DNS 返回 Pod IP，客户端连的是
			// Pod IP + 实际端口（22 / 6080 / 业务端口都能通），声明了反而让人误以为
			// 只有列出的端口可达。
			PublishNotReadyAddresses: true,
		},
	}
	if _, err := c.cs.CoreV1().Services(e.Namespace).Create(ctx, svc, metav1.CreateOptions{}); err != nil && !apierrors.IsAlreadyExists(err) {
		return err
	}
	return nil
}

// removeStalePod deletes an existing terminal pod (Completed/Failed) or one that
// is already being deleted, so a start request can recreate it. Running pods are
// left untouched (idempotent start).
func (c *Client) removeStalePod(ctx context.Context, e *models.Environment) error {
	pod, err := c.cs.CoreV1().Pods(e.Namespace).Get(ctx, e.PodName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	terminal := pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed
	if pod.DeletionTimestamp == nil && !terminal {
		return nil
	}
	grace := int64(0)
	if err := c.cs.CoreV1().Pods(e.Namespace).Delete(ctx, e.PodName, metav1.DeleteOptions{GracePeriodSeconds: &grace}); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		_, getErr := c.cs.CoreV1().Pods(e.Namespace).Get(ctx, e.PodName, metav1.GetOptions{})
		if apierrors.IsNotFound(getErr) {
			return nil
		}
		if getErr != nil {
			return getErr
		}
		if time.Now().After(deadline) {
			return errors.New("等待旧 Pod 释放超时")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// EnsureServicesAndPod brings a stopped environment back to running.
func (c *Client) EnsureServicesAndPod(ctx context.Context, e *models.Environment, sshPassword, vncPassword, coderPassword, jupyterPassword string, cpuOvercommitRatio, memOvercommitRatio float64) error {
	if err := c.ensureHeadlessService(ctx, e); err != nil {
		return err
	}
	sshSvc, err := c.ensureService(ctx, e, ServiceKindSSH, e.SSHPort, 22)
	if err != nil {
		return err
	}
	var vncSvc, coderSvc, jupyterSvc *corev1.Service
	if e.Graphical {
		vncSvc, err = c.ensureService(ctx, e, ServiceKindVNC, e.VNCPort, 6080)
		if err != nil {
			return err
		}
	}
	if e.CoderEnabled && e.CoderPort > 0 {
		coderSvc, err = c.ensureService(ctx, e, ServiceKindCoder, e.CoderPort, e.CoderPort)
		if err != nil {
			return err
		}
	} else if err := c.DeleteService(ctx, e.Namespace, CoderServiceName(e.PodName)); err != nil {
		return err
	}
	if e.JupyterEnabled && e.JupyterPort > 0 {
		jupyterSvc, err = c.ensureService(ctx, e, ServiceKindJupyter, e.JupyterPort, e.JupyterPort)
		if err != nil {
			return err
		}
	} else if err := c.DeleteService(ctx, e.Namespace, JupyterServiceName(e.PodName)); err != nil {
		return err
	}
	nodePort := func(svc *corev1.Service) int32 {
		if svc == nil {
			return 0
		}
		for _, p := range svc.Spec.Ports {
			if p.NodePort > 0 {
				return p.NodePort
			}
		}
		return 0
	}
	e.NodePortSSH = nodePort(sshSvc)
	e.NodePortVNC = nodePort(vncSvc)
	e.NodePortCoder = nodePort(coderSvc)
	e.NodePortJupyter = nodePort(jupyterSvc)
	if err := c.removeStalePod(ctx, e); err != nil {
		return err
	}
	pod := c.buildPod(e, sshPassword, vncPassword, coderPassword, jupyterPassword, cpuOvercommitRatio, memOvercommitRatio)
	_, err = c.cs.CoreV1().Pods(e.Namespace).Create(ctx, pod, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return nil
	}
	return err
}

// EnsurePortService creates (or reads) a NodePort Service exposing a custom
// container port. The NodePort is assigned automatically by Kubernetes and
// returned to the caller. It is idempotent by service name.
func (c *Client) EnsurePortService(ctx context.Context, e *models.Environment, svcName string, containerPort int32, protocol corev1.Protocol) (int32, error) {
	existing, err := c.cs.CoreV1().Services(e.Namespace).Get(ctx, svcName, metav1.GetOptions{})
	if err == nil {
		if !ownedByEnvironment(existing, e) {
			return 0, fmt.Errorf("service %s 已存在但不属于环境 %s，请清理后重试", svcName, e.PodName)
		}
		for _, p := range existing.Spec.Ports {
			if p.NodePort > 0 {
				return p.NodePort, nil
			}
		}
		return 0, fmt.Errorf("service %s 尚未分配 NodePort", svcName)
	}
	if !apierrors.IsNotFound(err) {
		return 0, err
	}
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      svcName,
			Namespace: e.Namespace,
			Labels:    map[string]string{EnvLabel: e.PodName, PlatformLabel: "true", "research-port": "custom"},
		},
		Spec: corev1.ServiceSpec{
			Type:     corev1.ServiceTypeNodePort,
			Selector: map[string]string{EnvLabel: e.PodName},
			Ports: []corev1.ServicePort{{
				Name:       "port",
				Port:       containerPort,
				TargetPort: intstr.FromInt32(containerPort),
				Protocol:   protocol,
			}},
		},
	}
	created, err := c.cs.CoreV1().Services(e.Namespace).Create(ctx, svc, metav1.CreateOptions{})
	if err != nil {
		return 0, err
	}
	for _, p := range created.Spec.Ports {
		if p.NodePort > 0 {
			return p.NodePort, nil
		}
	}
	return 0, fmt.Errorf("service %s 创建后未分配 NodePort", svcName)
}

func (c *Client) StopEnvironment(ctx context.Context, e *models.Environment) error {
	err := c.cs.CoreV1().Pods(e.Namespace).Delete(ctx, e.PodName, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	// 等待 Pod 真正消失，否则紧接着的「编辑后启动」会复用还在终止的旧 Pod，
	// 导致新的环境变量与端口配置不生效。
	deadline := time.Now().Add(30 * time.Second)
	for {
		_, getErr := c.podFromCache(e.Namespace, e.PodName)
		if apierrors.IsNotFound(getErr) {
			return nil
		}
		if getErr != nil {
			return getErr
		}
		if time.Now().After(deadline) {
			return errors.New("等待环境停止超时")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(400 * time.Millisecond):
		}
	}
}

func (c *Client) ResizePVC(ctx context.Context, namespace, pvcName string, storageGi int64) error {
	if pvcName == "" || storageGi <= 0 {
		return nil
	}
	pvc, err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, pvcName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("获取 PVC 失败: %w", err)
	}
	want := resource.MustParse(fmt.Sprintf("%dGi", storageGi))
	current := pvc.Spec.Resources.Requests[corev1.ResourceStorage]
	if current.Cmp(want) >= 0 {
		return nil
	}
	patch := fmt.Sprintf(`{"spec":{"resources":{"requests":{"storage":%q}}}}`, want.String())
	_, err = c.cs.CoreV1().PersistentVolumeClaims(namespace).Patch(ctx, pvcName, types.MergePatchType, []byte(patch), metav1.PatchOptions{})
	if err != nil {
		return fmt.Errorf("扩容 PVC 失败: %w", err)
	}
	return nil
}

func (c *Client) DeleteService(ctx context.Context, namespace, name string) error {
	if name == "" {
		return nil
	}
	err := c.cs.CoreV1().Services(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

// DeleteEnvironmentResources 删除环境 Pod 并等待其退出后再清理 Service 与 PVC。
func (c *Client) DeleteEnvironmentResources(ctx context.Context, e *models.Environment) error {
	var errs []string
	if err := c.cs.CoreV1().Pods(e.Namespace).Delete(ctx, e.PodName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
		errs = append(errs, "pod: "+err.Error())
	} else if err == nil {
		deadline := time.Now().Add(30 * time.Second)
		for {
			_, getErr := c.cs.CoreV1().Pods(e.Namespace).Get(ctx, e.PodName, metav1.GetOptions{})
			if apierrors.IsNotFound(getErr) {
				break
			}
			if getErr != nil {
				errs = append(errs, "wait pod: "+getErr.Error())
				break
			}
			if time.Now().After(deadline) {
				errs = append(errs, "wait pod: 等待环境 Pod 退出超时")
				break
			}
			select {
			case <-ctx.Done():
				errs = append(errs, "wait pod: "+ctx.Err().Error())
			case <-time.After(300 * time.Millisecond):
			}
			if ctx.Err() != nil {
				break
			}
		}
	}
	// headless Service 与主机名同名；其余平台 Service 使用 svc-<主机名>-<kind>。
	for _, name := range []string{
		HeadlessServiceName(e.PodName),
		SSHServiceName(e.PodName),
		VNCServiceName(e.PodName),
		CoderServiceName(e.PodName),
		JupyterServiceName(e.PodName),
	} {
		if err := c.cs.CoreV1().Services(e.Namespace).Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			errs = append(errs, "service "+name+": "+err.Error())
		}
	}
	// Delete all custom port services belonging to this environment.
	svcs, listErr := c.cs.CoreV1().Services(e.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: EnvLabel + "=" + e.PodName + ",research-port=custom",
	})
	if listErr != nil {
		errs = append(errs, "list custom port services: "+listErr.Error())
	} else {
		for i := range svcs.Items {
			name := svcs.Items[i].Name
			if err := c.cs.CoreV1().Services(e.Namespace).Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
				errs = append(errs, "service "+name+": "+err.Error())
			}
		}
	}
	if e.PVCName != "" {
		if err := c.cs.CoreV1().PersistentVolumeClaims(e.Namespace).Delete(ctx, e.PVCName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			errs = append(errs, "pvc: "+err.Error())
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// ---------- volume snapshots ----------

type SnapshotState struct {
	Ready        bool
	SizeBytes    int64
	Error        string
	CreationTime time.Time
}

func (c *Client) snapshotClassFor(ctx context.Context, pvc *corev1.PersistentVolumeClaim) (string, error) {
	scName := c.storageClass
	if pvc.Spec.StorageClassName != nil && *pvc.Spec.StorageClassName != "" {
		scName = *pvc.Spec.StorageClassName
	}
	return c.snapshotClassForStorageClass(ctx, scName)
}

func (c *Client) snapshotClassForStorageClass(ctx context.Context, scName string) (string, error) {
	driver := ""
	if scName != "" {
		if sc, err := c.cs.StorageV1().StorageClasses().Get(ctx, scName, metav1.GetOptions{}); err == nil {
			driver = sc.Provisioner
		} else if !apierrors.IsNotFound(err) {
			return "", err
		}
	}
	list, err := c.dyn.Resource(snapshotClassGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", fmt.Errorf("读取卷快照类失败: %w", err)
	}
	var matched []string
	for _, item := range list.Items {
		d, _, _ := unstructured.NestedString(item.Object, "driver")
		if driver != "" && d != driver {
			continue
		}
		if item.GetAnnotations()["snapshot.storage.kubernetes.io/is-default-class"] == "true" {
			return item.GetName(), nil
		}
		matched = append(matched, item.GetName())
	}
	if len(matched) == 1 {
		return matched[0], nil
	}
	if len(matched) == 0 {
		if driver != "" {
			return "", fmt.Errorf("未找到与存储驱动 %s 匹配的卷快照类", driver)
		}
		return "", errors.New("集群未配置卷快照类")
	}
	return "", errors.New("存在多个卷快照类，请为存储类设置默认快照类")
}

func (c *Client) SyncEnvironmentFilesystem(ctx context.Context, e *models.Environment) error {
	pod, err := c.podFromCache(e.Namespace, e.PodName)
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if pod.Status.Phase != corev1.PodRunning {
		return nil
	}
	req := c.cs.CoreV1().RESTClient().Post().
		Resource("pods").Name(e.PodName).Namespace(e.Namespace).SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: "workspace",
			Command:   []string{"sync"},
			Stdout:    true,
			Stderr:    true,
		}, scheme.ParameterCodec)
	executor, err := remotecommand.NewSPDYExecutor(c.cfg, "POST", req.URL())
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	if err := executor.StreamWithContext(ctx, remotecommand.StreamOptions{Stdout: io.Discard, Stderr: &stderr}); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

func (c *Client) CreateVolumeSnapshot(ctx context.Context, namespace, pvcName, k8sName, envPodName string) error {
	pvc, err := c.cs.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, pvcName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return errors.New("根文件系统 PVC 不存在，无法创建快照")
		}
		return fmt.Errorf("读取根文件系统 PVC 失败: %w", err)
	}
	if pvc.Status.Phase != corev1.ClaimBound {
		return errors.New("根文件系统 PVC 尚未就绪，请稍后再试")
	}
	className, err := c.snapshotClassFor(ctx, pvc)
	if err != nil {
		return err
	}
	obj := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "snapshot.storage.k8s.io/v1",
		"kind":       "VolumeSnapshot",
		"metadata": map[string]any{
			"name":      k8sName,
			"namespace": namespace,
			"labels": map[string]any{
				"research-platform": "true",
				EnvLabel:            envPodName,
				"research-snapshot": "true",
			},
		},
		"spec": map[string]any{
			"volumeSnapshotClassName": className,
			"source": map[string]any{
				"persistentVolumeClaimName": pvcName,
			},
		},
	}}
	if _, err := c.dyn.Resource(snapshotGVR).Namespace(namespace).Create(ctx, obj, metav1.CreateOptions{}); err != nil {
		return fmt.Errorf("创建卷快照失败: %w", err)
	}
	return nil
}

func (c *Client) VolumeSnapshotState(ctx context.Context, namespace, k8sName string) (SnapshotState, error) {
	obj, err := c.dyn.Resource(snapshotGVR).Namespace(namespace).Get(ctx, k8sName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return SnapshotState{Error: "快照对象不存在"}, errors.New("快照对象不存在")
		}
		return SnapshotState{}, err
	}
	var st SnapshotState
	st.Ready, _, _ = unstructured.NestedBool(obj.Object, "status", "readyToUse")
	st.Error, _, _ = unstructured.NestedString(obj.Object, "status", "error", "message")
	if raw, ok, _ := unstructured.NestedString(obj.Object, "status", "restoreSize"); ok && raw != "" {
		if q, err := resource.ParseQuantity(raw); err == nil {
			st.SizeBytes = q.Value()
		}
	}
	if raw, ok, _ := unstructured.NestedString(obj.Object, "status", "creationTime"); ok && raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			st.CreationTime = t
		}
	}
	return st, nil
}

func (c *Client) DeleteVolumeSnapshot(ctx context.Context, namespace, k8sName string) error {
	err := c.dyn.Resource(snapshotGVR).Namespace(namespace).Delete(ctx, k8sName, metav1.DeleteOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("删除卷快照失败: %w", err)
	}
	return nil
}

// WaitVolumeSnapshotsDeleted waits until the snapshot objects are fully gone so
// the PVC source-protection finalizer can be released before the PVC is deleted.
func (c *Client) WaitVolumeSnapshotsDeleted(ctx context.Context, namespace string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	deadline := time.Now().Add(45 * time.Second)
	for {
		remaining := 0
		for _, name := range names {
			if _, err := c.dyn.Resource(snapshotGVR).Namespace(namespace).Get(ctx, name, metav1.GetOptions{}); err != nil {
				if apierrors.IsNotFound(err) {
					continue
				}
				return err
			}
			remaining++
		}
		if remaining == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待快照清理超时（剩余 %d 个）", remaining)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// RestoreVolumeSnapshot recreates the environment PVC in place from a snapshot,
// keeping the original PVC name.
func (c *Client) RestoreVolumeSnapshot(ctx context.Context, e *models.Environment, k8sName string) error {
	st, err := c.VolumeSnapshotState(ctx, e.Namespace, k8sName)
	if err != nil {
		return err
	}
	if st.Error != "" {
		return fmt.Errorf("快照不可用: %s", st.Error)
	}
	if !st.Ready {
		return errors.New("快照尚未就绪，暂不能恢复")
	}
	if _, err := c.podFromCache(e.Namespace, e.PodName); err == nil {
		return errors.New("请先停止环境后再恢复快照")
	} else if !apierrors.IsNotFound(err) {
		return err
	}

	accessModes := []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}
	scName := c.storageClass
	sizeGi := e.StorageGi
	existing, err := c.cs.CoreV1().PersistentVolumeClaims(e.Namespace).Get(ctx, e.PVCName, metav1.GetOptions{})
	if err == nil {
		if existing.Spec.StorageClassName != nil && *existing.Spec.StorageClassName != "" {
			scName = *existing.Spec.StorageClassName
		}
		if len(existing.Spec.AccessModes) > 0 {
			accessModes = existing.Spec.AccessModes
		}
		if q, ok := existing.Spec.Resources.Requests[corev1.ResourceStorage]; ok {
			if gi := (q.Value() + 1024*1024*1024 - 1) / (1024 * 1024 * 1024); gi > sizeGi {
				sizeGi = gi
			}
		}
		if err := c.cs.CoreV1().PersistentVolumeClaims(e.Namespace).Delete(ctx, e.PVCName, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("删除原 PVC 失败: %w", err)
		}
		deadline := time.Now().Add(60 * time.Second)
		for {
			_, getErr := c.cs.CoreV1().PersistentVolumeClaims(e.Namespace).Get(ctx, e.PVCName, metav1.GetOptions{})
			if apierrors.IsNotFound(getErr) {
				break
			}
			if getErr != nil && !apierrors.IsNotFound(getErr) {
				return getErr
			}
			if time.Now().After(deadline) {
				return errors.New("等待原 PVC 释放超时，请确认环境已停止")
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
	} else if !apierrors.IsNotFound(err) {
		return fmt.Errorf("读取原 PVC 失败: %w", err)
	}
	if st.SizeBytes > 0 {
		if gi := (st.SizeBytes + 1024*1024*1024 - 1) / (1024 * 1024 * 1024); gi > sizeGi {
			sizeGi = gi
		}
	}
	if sizeGi <= 0 {
		sizeGi = 1
	}

	restored := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      e.PVCName,
			Namespace: e.Namespace,
			Labels:    map[string]string{EnvLabel: e.PodName, PlatformLabel: "true"},
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      accessModes,
			StorageClassName: ptrString(scName),
			Resources: corev1.VolumeResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceStorage: *resource.NewQuantity(sizeGi*1024*1024*1024, resource.BinarySI)},
			},
			DataSource: &corev1.TypedLocalObjectReference{
				APIGroup: ptrString("snapshot.storage.k8s.io"),
				Kind:     "VolumeSnapshot",
				Name:     k8sName,
			},
		},
	}
	if _, err := c.cs.CoreV1().PersistentVolumeClaims(e.Namespace).Create(ctx, restored, metav1.CreateOptions{}); err != nil {
		return fmt.Errorf("从快照重建 PVC 失败: %w", err)
	}

	deadline := time.Now().Add(120 * time.Second)
	for {
		pvc, getErr := c.cs.CoreV1().PersistentVolumeClaims(e.Namespace).Get(ctx, e.PVCName, metav1.GetOptions{})
		if getErr != nil {
			if apierrors.IsNotFound(getErr) {
				return errors.New("从快照重建的 PVC 不存在")
			}
			return getErr
		}
		if pvc.Status.Phase == corev1.ClaimBound {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("PVC 已重建，但等待快照数据恢复超时，请稍后刷新")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// PodState returns a normalized state and human readable message.
// evictionInfo returns a human-readable reason when kubelet evicted the pod and
// whether it was caused by the ephemeral-storage limit. Evicted pods often keep
// phase=Succeeded/Failed with status.reason empty, so the event stream is the
// reliable source.
func (c *Client) evictionInfo(ctx context.Context, pod *corev1.Pod) (string, bool) {
	selector := fields.SelectorFromSet(fields.Set{
		"involvedObject.name": pod.Name,
		"involvedObject.kind": "Pod",
	}).String()
	events, err := c.cs.CoreV1().Events(pod.Namespace).List(ctx, metav1.ListOptions{FieldSelector: selector})
	if err != nil {
		return "", false
	}
	msg := ""
	var latest time.Time
	for i := range events.Items {
		ev := &events.Items[i]
		if ev.Reason != "Evicted" {
			continue
		}
		ts := ev.LastTimestamp.Time
		if ts.IsZero() {
			ts = ev.EventTime.Time
		}
		if msg == "" || ts.After(latest) {
			msg, latest = ev.Message, ts
		}
	}
	if msg == "" {
		return "", false
	}
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "ephemeral local storage"), strings.Contains(lower, "ephemeral-storage"):
		return "临时存储超额，环境已被强制停止", true
	case strings.Contains(lower, "memory"):
		return "内存不足，环境已被强制停止", false
	default:
		return "环境已被驱逐：" + msg, false
	}
}

func (c *Client) PodState(ctx context.Context, e *models.Environment) (string, string) {
	pod, err := c.podFromCache(e.Namespace, e.PodName)
	if apierrors.IsNotFound(err) {
		if e.DesiredState == "stopped" {
			if e.RootPV {
				return "stopped", "环境已停止，根文件系统数据保留。"
			}
			return "stopped", "环境已停止，临时环境数据不保留。"
		}
		return "pending", "Pod 尚未创建"
	}
	if err != nil {
		return e.Status, err.Error()
	}
	if pod.Status.Reason == "Evicted" {
		if msg, ephemeral := c.evictionInfo(ctx, pod); msg != "" {
			if ephemeral {
				return "evicted", msg
			}
			return "stopped", msg
		}
		return "stopped", "环境已被驱逐"
	}
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" && cs.State.Waiting.Reason != "ContainerCreating" {
			return "error", cs.State.Waiting.Reason + ": " + cs.State.Waiting.Message
		}
		if cs.State.Terminated != nil {
			if msg, ephemeral := c.evictionInfo(ctx, pod); msg != "" {
				if ephemeral {
					return "evicted", msg
				}
				return "stopped", msg
			}
			return "stopped", fmt.Sprintf("容器已退出 (%s)", cs.State.Terminated.Reason)
		}
	}
	switch pod.Status.Phase {
	case corev1.PodRunning:
		ready := true
		for _, cs := range pod.Status.ContainerStatuses {
			if !cs.Ready {
				ready = false
			}
		}
		if ready {
			return "running", "环境运行中"
		}
		return "starting", "容器启动中"
	case corev1.PodPending:
		return "starting", "调度/启动中"
	case corev1.PodFailed:
		if msg, ephemeral := c.evictionInfo(ctx, pod); msg != "" {
			if ephemeral {
				return "evicted", msg
			}
			return "stopped", msg
		}
		return "error", pod.Status.Message
	case corev1.PodSucceeded:
		return "stopped", "容器已结束"
	default:
		return "pending", string(pod.Status.Phase)
	}
}

// SyncNodeInfo refreshes environment status from the cluster.
func (c *Client) SyncEnvironment(ctx context.Context, e *models.Environment) (string, string) {
	status, msg := c.PodState(ctx, e)
	// 兼容未重新启动的存量环境：其 SSH Service 可能仍为 NodePort。
	if e.NodePortSSH == 0 {
		if svc, err := c.cs.CoreV1().Services(e.Namespace).Get(ctx, SSHServiceName(e.PodName), metav1.GetOptions{}); err == nil {
			for _, p := range svc.Spec.Ports {
				if p.NodePort > 0 {
					e.NodePortSSH = p.NodePort
				}
			}
		}
	}
	return status, msg
}

func ptrInt64(v int64) *int64    { return &v }
func ptrBool(v bool) *bool       { return &v }
func ptrString(v string) *string { return &v }
