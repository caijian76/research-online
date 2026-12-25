package api

import (
	"errors"
	"net/http"

	"research-platform/backend/internal/db"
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
	if limits.CPUMilli <= 0 && limits.MemMi <= 0 {
		limits, err = s.db.InitPlatformLimitsIfEmpty(r.Context(), clusterCPU, clusterMem, s.cfg.PlatformStorageGi)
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
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req models.PlatformLimits
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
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
