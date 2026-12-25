package api

import (
	"errors"
	"math"
	"net/http"

	"research-platform/backend/internal/db"
	"research-platform/backend/internal/kube"
	"research-platform/backend/internal/models"
)

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request, u *models.User) {
	nodes, clusterCPU, clusterMem, err := s.kube.NodeCapacity(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取集群节点失败: "+err.Error())
		return
	}
	limits, err := s.db.GetPlatformLimits(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	workerCount := 0
	for _, n := range nodes {
		if n.Role == "worker" {
			workerCount++
		}
	}
	if limits.CPUMilli <= 0 && limits.MemMi <= 0 {
		cpuRatio, memRatio := limits.CPUOvercommitRatio, limits.MemOvercommitRatio
		if cpuRatio < 1 {
			cpuRatio = 1
		}
		if memRatio < 1 {
			memRatio = 1
		}
		cpu, mem, _ := kube.CalculatePlatformLimits(nodes, cpuRatio, memRatio)
		limits, err = s.db.InitPlatformLimitsIfEmpty(r.Context(), cpu, mem, s.cfg.PlatformStorageGi)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	allocated, err := s.db.GetPlatformAllocated(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	userCount, _ := s.db.CountUsers(r.Context())
	envCount, runningCount, _ := s.db.CountEnvironments(r.Context())
	writeJSON(w, http.StatusOK, models.Overview{
		Nodes:              nodes,
		ClusterCPUMilli:    clusterCPU,
		ClusterMemMi:       clusterMem,
		PlatformLimits:     limits,
		Allocated:          allocated,
		UserCount:          userCount,
		WorkerCount:        workerCount,
		EnvCount:           envCount,
		RunningEnvCount:    runningCount,
		StorageClass:       s.cfg.StorageClass,
		SharedStorageClass: s.cfg.SharedStorageClass,
	})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request, u *models.User) {
	limits, err := s.db.GetPlatformLimits(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, limits)
}

// handlePlatformSettings exposes only the settings that regular users need.
func (s *Server) handlePlatformSettings(w http.ResponseWriter, r *http.Request, u *models.User) {
	limits, err := s.db.GetPlatformLimits(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ephemeral_storage_mi": limits.EphemeralStorageMi,
		"allow_ephemeral":      limits.AllowEphemeral,
		"max_env_cpu_milli":    limits.MaxEnvCPUMilli,
		"max_env_mem_mi":       limits.MaxEnvMemMi,
		"max_env_storage_gi":   limits.MaxEnvStorageGi,
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req models.PlatformLimits
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if math.IsNaN(req.CPUOvercommitRatio) || math.IsInf(req.CPUOvercommitRatio, 0) || req.CPUOvercommitRatio < 1 || req.CPUOvercommitRatio > 5 {
		writeError(w, http.StatusBadRequest, "CPU 超分率必须在 1 到 5 之间")
		return
	}
	if math.IsNaN(req.MemOvercommitRatio) || math.IsInf(req.MemOvercommitRatio, 0) || req.MemOvercommitRatio < 1 || req.MemOvercommitRatio > 5 {
		writeError(w, http.StatusBadRequest, "内存超分率必须在 1 到 5 之间")
		return
	}
	req.CPUOvercommitRatio = math.Round(req.CPUOvercommitRatio*10) / 10
	req.MemOvercommitRatio = math.Round(req.MemOvercommitRatio*10) / 10
	nodes, _, _, err := s.kube.NodeCapacity(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取集群节点失败: "+err.Error())
		return
	}
	cpu, mem, workerCount := kube.CalculatePlatformLimits(nodes, req.CPUOvercommitRatio, req.MemOvercommitRatio)
	if workerCount == 0 {
		writeError(w, http.StatusBadRequest, "没有可用的工作节点，无法计算平台总资源上限")
		return
	}
	if cpu <= 0 || mem <= 0 {
		writeError(w, http.StatusBadRequest, "扣除工作节点预留后可分配资源不足，无法计算平台总资源上限")
		return
	}
	req.CPUMilli, req.MemMi = cpu, mem
	updated, err := s.db.ReserveUpdatePlatformLimits(r.Context(), req)
	if err != nil {
		var qe *db.QuotaError
		if errors.As(err, &qe) {
			writeError(w, http.StatusBadRequest, qe.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.kube.EnsureWorkspaceNamespace(r.Context(), s.cfg.WorkspaceNamespace, updated.CPUMilli, updated.MemMi, updated.StorageGi); err != nil {
		writeError(w, http.StatusInternalServerError, "更新集群命名空间配额失败: "+err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "update_platform_limits", "", "")
	writeJSON(w, http.StatusOK, updated)
}
