package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"research-platform/backend/internal/auth"
	"research-platform/backend/internal/config"
	"research-platform/backend/internal/db"
	"research-platform/backend/internal/kube"
	"research-platform/backend/internal/models"
)

type migrateOptions struct {
	DryRun  bool
	Cleanup bool
}

// migrateWorkspace 将旧研发团队命名空间中的环境 PVC、共享存储 PVC、快照迁移到统一工作区命名空间。
// 该命令需要在维护窗口执行，执行前请备份数据库。
func migrateWorkspace(ctx context.Context, database *db.DB, kc *kube.Client, am *auth.Manager, cfg config.Config, opts migrateOptions) error {
	target := cfg.WorkspaceNamespace
	if target == "" {
		return errors.New("WORKSPACE_NAMESPACE 不能为空")
	}
	activeBuilds, err := database.CountActiveCustomImageBuilds(ctx)
	if err != nil {
		return fmt.Errorf("检查自定义镜像构建任务失败: %w", err)
	}
	if activeBuilds > 0 {
		return fmt.Errorf("仍有 %d 个自定义镜像构建任务未完成，请等待完成后再迁移", activeBuilds)
	}

	envs, err := database.ListEnvironments(ctx, 0)
	if err != nil {
		return fmt.Errorf("读取环境列表失败: %w", err)
	}
	storages, err := database.ListAllSharedStorages(ctx)
	if err != nil {
		return fmt.Errorf("读取共享存储列表失败: %w", err)
	}
	legacyNamespaces := map[string]bool{}
	existingTargetPods := map[string]string{}
	existingTargetPVCs := map[string]string{}
	for i := range envs {
		e := &envs[i]
		if e.Namespace == "" || e.Namespace == target {
			existingTargetPods[e.PodName] = e.Name
			existingTargetPVCs[e.PVCName] = e.Name
			continue
		}
		legacyNamespaces[e.Namespace] = true
	}
	for i := range storages {
		s := &storages[i]
		if s.Namespace == "" || s.Namespace == target {
			existingTargetPVCs[s.PVCName] = s.Name
			continue
		}
		legacyNamespaces[s.Namespace] = true
	}

	// 预检查：合并到同一命名空间后 Pod / PVC 名称不能冲突。
	movingPods := map[string]bool{}
	movingPVCs := map[string]bool{}
	for i := range envs {
		e := &envs[i]
		if e.Namespace == target || e.Namespace == "" {
			continue
		}
		if prev, dup := existingTargetPods[e.PodName]; dup && prev != e.Name {
			return fmt.Errorf("主机名冲突：环境「%s」迁移后与「%s」同名（%s）", e.Name, prev, e.PodName)
		}
		if movingPods[e.PodName] {
			return fmt.Errorf("多个旧团队环境中存在同名主机「%s」，请先重命名或删除其中一个后再迁移", e.PodName)
		}
		if e.PodName != "" {
			movingPods[e.PodName] = true
		}
		if e.PVCName != "" {
			if prev, dup := existingTargetPVCs[e.PVCName]; dup && prev != e.Name {
				return fmt.Errorf("PVC 名称冲突：环境「%s」的 PVC %s 与「%s」冲突", e.Name, e.PVCName, prev)
			}
			if movingPVCs[e.PVCName] {
				return fmt.Errorf("多个旧团队环境使用同名 PVC「%s」，请先处理后再迁移", e.PVCName)
			}
			movingPVCs[e.PVCName] = true
		}
	}
	for i := range storages {
		s := &storages[i]
		if s.Namespace == target || s.Namespace == "" {
			continue
		}
		if prev, dup := existingTargetPVCs[s.PVCName]; dup && prev != s.Name {
			return fmt.Errorf("PVC 名称冲突：共享存储「%s」的 PVC %s 与「%s」冲突", s.Name, s.PVCName, prev)
		}
		if movingPVCs[s.PVCName] {
			return fmt.Errorf("共享存储与其他资源使用同名 PVC「%s」，请先处理后再迁移", s.PVCName)
		}
		movingPVCs[s.PVCName] = true
	}

	var snapshotJobs []struct {
		env      models.Environment
		snapshot models.Snapshot
	}
	for i := range envs {
		e := envs[i]
		if e.Namespace == target || e.Namespace == "" || !e.RootPV {
			continue
		}
		snaps, err := database.ListSnapshots(ctx, e.ID)
		if err != nil {
			return fmt.Errorf("读取环境「%s」快照失败: %w", e.Name, err)
		}
		for _, snap := range snaps {
			if snap.Status == "ready" {
				snapshotJobs = append(snapshotJobs, struct {
					env      models.Environment
					snapshot models.Snapshot
				}{env: e, snapshot: snap})
			}
		}
	}

	log.Printf("迁移计划：目标命名空间=%s，旧命名空间=%d，环境=%d，共享存储=%d，待迁移快照=%d",
		target, len(legacyNamespaces), len(movingPods), len(movingPVCs), len(snapshotJobs))
	if opts.DryRun {
		for ns := range legacyNamespaces {
			log.Printf("[dry-run] 旧命名空间: %s", ns)
		}
		for i := range envs {
			e := envs[i]
			if e.Namespace == target || e.Namespace == "" {
				continue
			}
			log.Printf("[dry-run] 环境 %s (%s/%s) -> %s，PVC=%s，期望状态=%s", e.Name, e.Namespace, e.PodName, target, e.PVCName, e.DesiredState)
		}
		for i := range storages {
			s := storages[i]
			if s.Namespace == target || s.Namespace == "" {
				continue
			}
			log.Printf("[dry-run] 共享存储 %s (%s/%s, scope=%s) -> %s", s.Name, s.Namespace, s.PVCName, s.Scope, target)
		}
		for _, job := range snapshotJobs {
			log.Printf("[dry-run] 快照 %s (%s/%s) 重建到 %s", job.snapshot.Name, job.env.Namespace, job.snapshot.K8sName, target)
		}
		return nil
	}

	limits, err := database.GetPlatformLimits(ctx)
	if err != nil {
		return fmt.Errorf("读取平台配额失败: %w", err)
	}
	if limits.CPUMilli <= 0 && limits.MemMi <= 0 {
		if nodes, _, _, capErr := kc.NodeCapacity(ctx); capErr == nil {
			cpuRatio, memRatio := limits.CPUOvercommitRatio, limits.MemOvercommitRatio
			if cpuRatio < 1 {
				cpuRatio = 1
			}
			if memRatio < 1 {
				memRatio = 1
			}
			cpu, mem, _ := kube.CalculatePlatformLimits(nodes, cpuRatio, memRatio)
			limits, _ = database.InitPlatformLimitsIfEmpty(ctx, cpu, mem, cfg.PlatformStorageGi)
		}
	}
	if limits.CPUMilli <= 0 && limits.MemMi <= 0 {
		return errors.New("平台总资源上限尚未初始化，请先在平台设置中配置")
	}
	if err := kc.EnsureWorkspaceNamespace(ctx, target, limits.CPUMilli, limits.MemMi, limits.StorageGi); err != nil {
		return fmt.Errorf("准备目标命名空间失败: %w", err)
	}
	for ns := range legacyNamespaces {
		if ns == "" || ns == target {
			continue
		}
		if err := kc.DeleteNamespaceQuota(ctx, ns); err != nil {
			return fmt.Errorf("移除旧命名空间 %s 配额限制失败: %w", ns, err)
		}
	}

	// 1. 停止旧环境 Pod，冻结文件系统。
	for i := range envs {
		e := &envs[i]
		if e.Namespace == target || e.Namespace == "" {
			continue
		}
		if err := kc.DeletePodAndWait(ctx, e.Namespace, e.PodName); err != nil {
			return fmt.Errorf("停止环境 %s/%s 失败: %w", e.Namespace, e.PodName, err)
		}
	}

	// 2. 复制环境根文件系统 PVC。
	for i := range envs {
		e := &envs[i]
		if e.Namespace == target || e.Namespace == "" || !e.RootPV || e.PVCName == "" {
			continue
		}
		exists, err := kc.PVCExists(ctx, e.Namespace, e.PVCName)
		if err != nil {
			return fmt.Errorf("检查环境 PVC %s/%s 失败: %w", e.Namespace, e.PVCName, err)
		}
		if !exists {
			log.Printf("环境 %s 的源 PVC %s/%s 不存在，跳过复制", e.Name, e.Namespace, e.PVCName)
			continue
		}
		log.Printf("复制环境 PVC: %s/%s -> %s/%s", e.Namespace, e.PVCName, target, e.PVCName)
		if err := kc.CopyPVC(ctx, e.Namespace, e.PVCName, target, e.PVCName, cfg.MigrationHelperImage); err != nil {
			return err
		}
	}

	// 3. 复制共享存储 PVC。
	for i := range storages {
		s := &storages[i]
		if s.Namespace == target || s.Namespace == "" {
			continue
		}
		exists, err := kc.PVCExists(ctx, s.Namespace, s.PVCName)
		if err != nil {
			return fmt.Errorf("检查共享存储 PVC %s/%s 失败: %w", s.Namespace, s.PVCName, err)
		}
		if exists {
			log.Printf("复制共享存储 PVC: %s/%s -> %s/%s", s.Namespace, s.PVCName, target, s.PVCName)
			if err := kc.CopyPVC(ctx, s.Namespace, s.PVCName, target, s.PVCName, cfg.MigrationHelperImage); err != nil {
				return err
			}
		}
		if err := database.UpdateSharedStorageNamespace(ctx, s.ID, target); err != nil {
			return fmt.Errorf("更新共享存储 %s 命名空间失败: %w", s.Name, err)
		}
	}

	// 4. 迁移快照：旧命名空间恢复临时 PVC -> 复制到目标命名空间 -> 重新创建 VolumeSnapshot。
	// 目标临时 PVC 会保留作为新 VolumeSnapshot 的源（Kubernetes 快照源保护 finalizer 不允许删除）。
	for _, job := range snapshotJobs {
		env := job.env
		snap := job.snapshot
		if state, err := kc.VolumeSnapshotState(ctx, target, snap.K8sName); err == nil && state.Ready {
			log.Printf("快照 %s 已存在于目标命名空间，跳过", snap.K8sName)
			continue
		}
		srcPVC, err := kc.GetPVC(ctx, env.Namespace, env.PVCName)
		if err != nil {
			return fmt.Errorf("读取快照来源环境 PVC %s/%s 失败: %w", env.Namespace, env.PVCName, err)
		}
		tmpOld := fmt.Sprintf("mig-snap-%d", snap.ID)
		tmpTarget := fmt.Sprintf("mig-snap-%d", snap.ID)
		log.Printf("迁移快照 %s (%s/%s)", snap.Name, env.Namespace, snap.K8sName)
		if err := kc.CreatePVCFromSnapshot(ctx, env.Namespace, tmpOld, snap.K8sName, srcPVC); err != nil {
			return fmt.Errorf("恢复旧快照 %s 到临时 PVC 失败: %w", snap.K8sName, err)
		}
		if err := kc.CopyPVC(ctx, env.Namespace, tmpOld, target, tmpTarget, cfg.MigrationHelperImage); err != nil {
			return fmt.Errorf("复制快照 %s 数据失败: %w", snap.K8sName, err)
		}
		if err := kc.DeletePVC(ctx, env.Namespace, tmpOld); err != nil {
			log.Printf("清理旧命名空间临时 PVC %s/%s 失败: %v", env.Namespace, tmpOld, err)
		}
		if err := kc.CreateVolumeSnapshot(ctx, target, tmpTarget, snap.K8sName, env.PodName); err != nil {
			return fmt.Errorf("在目标命名空间重建快照 %s 失败: %w", snap.K8sName, err)
		}
		var sizeBytes int64
		deadline := time.Now().Add(10 * time.Minute)
		for {
			st, stErr := kc.VolumeSnapshotState(ctx, target, snap.K8sName)
			if stErr != nil {
				return fmt.Errorf("读取目标快照 %s 状态失败: %w", snap.K8sName, stErr)
			}
			if st.Error != "" {
				return fmt.Errorf("目标快照 %s 创建失败: %s", snap.K8sName, st.Error)
			}
			if st.Ready {
				sizeBytes = st.SizeBytes
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("等待目标快照 %s 就绪超时", snap.K8sName)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		_ = database.UpdateSnapshotStatus(ctx, snap.ID, "ready", sizeBytes, "")
	}

	// 5. 复制环境 Service（保留 NodePort）并重建运行中环境的 Pod。
	for i := range envs {
		e := &envs[i]
		if e.Namespace == target || e.Namespace == "" {
			continue
		}
		oldNS := e.Namespace
		if err := kc.CopyEnvServices(ctx, oldNS, target, e.PodName); err != nil {
			return fmt.Errorf("复制环境 %s 的 Service 失败: %w", e.Name, err)
		}
		if err := database.UpdateEnvironmentNamespace(ctx, e.ID, target); err != nil {
			return fmt.Errorf("更新环境 %s 命名空间失败: %w", e.Name, err)
		}
		e.Namespace = target
		if e.DesiredState == "running" {
			sshPw, _ := am.Decrypt(e.SSHPasswordEnc)
			vncPw, _ := am.Decrypt(e.VNCPasswordEnc)
			coderPw, _ := am.Decrypt(e.CoderPasswordEnc)
			jupyterPw, _ := am.Decrypt(e.JupyterPasswordEnc)
			cpuRatio, memRatio := limits.CPUOvercommitRatio, limits.MemOvercommitRatio
			if cpuRatio < 1 {
				cpuRatio = 1
			}
			if memRatio < 1 {
				memRatio = 1
			}
			if err := kc.EnsureServicesAndPod(ctx, e, sshPw, vncPw, coderPw, jupyterPw, cpuRatio, memRatio); err != nil {
				return fmt.Errorf("重建环境 %s 的 Pod 失败: %w", e.Name, err)
			}
			_ = database.UpdateEnvNodePorts(ctx, e.ID, e.NodePortSSH, e.NodePortVNC, e.NodePortCoder, e.NodePortJupyter)
		}
		log.Printf("环境 %s 已迁移到命名空间 %s", e.Name, target)
	}

	// 6. 更新自定义镜像历史命名空间记录。
	for oldNS := range legacyNamespaces {
		if err := database.UpdateCustomImageNamespaces(ctx, oldNS, target); err != nil {
			return fmt.Errorf("更新自定义镜像命名空间记录失败: %w", err)
		}
	}

	// 7. 清理旧命名空间（需显式 --migrate-cleanup）。
	if opts.Cleanup {
		namespaces, err := kc.ListNamespacesByPrefix(ctx, cfg.UnitNSPrefix)
		if err != nil {
			return fmt.Errorf("列出旧团队命名空间失败: %w", err)
		}
		toDelete := map[string]bool{}
		for _, ns := range namespaces {
			toDelete[ns] = true
		}
		for ns := range legacyNamespaces {
			toDelete[ns] = true
		}
		for ns := range toDelete {
			if ns == "" || ns == target {
				continue
			}
			log.Printf("删除旧命名空间: %s", ns)
			if err := kc.DeleteLegacyNamespace(ctx, ns); err != nil {
				return fmt.Errorf("删除旧命名空间 %s 失败: %w", ns, err)
			}
		}
	} else {
		log.Printf("未指定 --migrate-cleanup，旧命名空间保留；确认迁移无误后可手动删除或重新执行并加上该参数")
	}
	log.Printf("迁移完成：环境 %d 个，共享存储 %d 个，快照 %d 个", len(movingPods), len(movingPVCs), len(snapshotJobs))
	return nil
}
