package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"

	"research-platform/backend/internal/db"
	"research-platform/backend/internal/models"
)

var (
	storageNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	invalidNameRe = regexp.MustCompile(`[^a-z0-9]+`)
)

// storageOwnerName 把用户名规范化为可用于 PVC 名称的前缀：
// 用户名允许大写、下划线和点，这里统一转小写并把非法字符替换为连字符。
func storageOwnerName(username string) string {
	out := strings.Trim(invalidNameRe.ReplaceAllString(strings.ToLower(username), "-"), "-")
	if out == "" {
		return "user"
	}
	return out
}

func storagePVCName(username, name string) string {
	return storageOwnerName(username) + "-" + name
}

func publicSharedPVCName(name string) string {
	return "public-shared-" + name
}

func validStorageName(name string) bool {
	if len(name) < 2 || len(name) > 32 {
		return false
	}
	return storageNameRe.MatchString(name)
}

func (s *Server) decorateSharedStorages(ctx context.Context, list []models.SharedStorage) {
	for i := range list {
		status, err := s.kube.SharedStorageState(ctx, list[i].Namespace, list[i].PVCName)
		if err != nil {
			list[i].Status = "unknown"
			continue
		}
		list[i].Status = status
	}
}

func (s *Server) handleListSharedStorages(w http.ResponseWriter, r *http.Request, u *models.User) {
	list, err := s.db.ListSharedStoragesByUser(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.decorateSharedStorages(r.Context(), list)
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateSharedStorage(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req struct {
		Name   string `json:"name"`
		SizeGi int64  `json:"size_gi"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.ToLower(strings.TrimSpace(req.Name))
	if !validStorageName(name) {
		writeError(w, http.StatusBadRequest, "存储名称只能包含小写字母、数字和连字符，长度 2-32，且以字母或数字开头结尾")
		return
	}
	if req.SizeGi <= 0 {
		writeError(w, http.StatusBadRequest, "共享存储大小必须大于 0 GiB")
		return
	}
	exists, err := s.db.SharedStorageNameExists(r.Context(), u.ID, name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if exists {
		writeError(w, http.StatusConflict, "已存在同名共享存储，请更换名称")
		return
	}
	ns := s.cfg.WorkspaceNamespace
	pvcName := storagePVCName(u.Username, name)
	if taken, err := s.db.SharedStoragePVCExists(r.Context(), ns, pvcName); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if taken {
		writeError(w, http.StatusConflict, "生成的 PVC 名称已被占用，请更换存储名称")
		return
	}
	if taken, err := s.db.EnvironmentPVCExists(r.Context(), ns, pvcName); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if taken {
		writeError(w, http.StatusConflict, "生成的 PVC 名称与环境根文件系统冲突，请更换存储名称")
		return
	}

	rec, err := s.db.ReserveSharedStorage(r.Context(), &models.SharedStorage{
		UserID:    u.ID,
		Name:      name,
		PVCName:   pvcName,
		Namespace: ns,
		SizeGi:    req.SizeGi,
		Scope:     "personal",
	})
	if err != nil {
		var qe *db.QuotaError
		if errors.As(err, &qe) {
			writeError(w, http.StatusBadRequest, qe.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, "保存共享存储记录失败: "+err.Error())
		return
	}
	if err := s.kube.CreateSharedStoragePVC(r.Context(), ns, pvcName, storageOwnerName(u.Username), req.SizeGi); err != nil {
		if relErr := s.db.DeleteSharedStorageReserved(r.Context(), rec.ID); relErr != nil {
			log.Printf("rollback shared storage reservation %d: %v", rec.ID, relErr)
		}
		writeError(w, http.StatusInternalServerError, "创建共享存储 PVC 失败: "+err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "create_shared_storage", rec.Name, ns+"/"+pvcName)
	if status, err := s.kube.SharedStorageState(r.Context(), ns, pvcName); err == nil {
		rec.Status = status
	}
	rec.Username = u.Username
	rec.DisplayName = u.DisplayName
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleUpdateSharedStorage(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rec, err := s.db.GetSharedStorage(r.Context(), id)
	if err != nil || rec.Scope != "personal" {
		writeError(w, http.StatusNotFound, "共享存储不存在")
		return
	}
	if rec.UserID != u.ID {
		writeError(w, http.StatusForbidden, "无权编辑该共享存储")
		return
	}
	var req struct {
		SizeGi int64 `json:"size_gi"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.SizeGi <= rec.SizeGi {
		writeError(w, http.StatusBadRequest, "共享存储只能扩容，不能缩小或保持不变")
		return
	}
	oldSize := rec.SizeGi
	reserved, _, err := s.db.ReserveSharedStorageSize(r.Context(), rec.ID, req.SizeGi)
	if err != nil {
		var qe *db.QuotaError
		if errors.As(err, &qe) {
			writeError(w, http.StatusBadRequest, qe.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rec = reserved
	if err := s.kube.ResizePVC(r.Context(), rec.Namespace, rec.PVCName, req.SizeGi); err != nil {
		if rbErr := s.db.RollbackSharedStorageSize(r.Context(), rec.ID, oldSize, req.SizeGi); rbErr != nil {
			log.Printf("rollback shared storage size %d: %v", rec.ID, rbErr)
		}
		writeError(w, http.StatusInternalServerError, "扩容共享存储失败: "+err.Error())
		return
	}
	if status, err := s.kube.SharedStorageState(r.Context(), rec.Namespace, rec.PVCName); err == nil {
		rec.Status = status
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "update_shared_storage", rec.Name, fmt.Sprintf("%s: %dGi -> %dGi", rec.PVCName, oldSize, req.SizeGi))
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDeleteSharedStorage(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rec, err := s.db.GetSharedStorage(r.Context(), id)
	if err != nil || rec.Scope != "personal" {
		writeError(w, http.StatusNotFound, "共享存储不存在")
		return
	}
	if rec.UserID != u.ID {
		writeError(w, http.StatusForbidden, "无权删除该共享存储")
		return
	}
	if err := s.db.DeleteSharedStorageReserved(r.Context(), rec.ID); err != nil {
		var ce *db.ConflictError
		if errors.As(err, &ce) {
			writeError(w, http.StatusConflict, ce.Message)
			return
		}
		var qe *db.QuotaError
		if errors.As(err, &qe) {
			writeError(w, http.StatusBadRequest, qe.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.kube.DeleteSharedStoragePVC(r.Context(), rec.Namespace, rec.PVCName); err != nil {
		writeError(w, http.StatusInternalServerError, "删除共享存储 PVC 失败: "+err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "delete_shared_storage", rec.Name, rec.Namespace+"/"+rec.PVCName)
	writeJSON(w, http.StatusOK, map[string]string{"message": "共享存储已删除"})
}

// handleListEnvSharedStorages 返回某个环境可挂载的共享存储：所属用户的个人存储 + 全部公共存储。
func (s *Server) handleListEnvSharedStorages(w http.ResponseWriter, r *http.Request, u *models.User) {
	env := s.getEnvForAction(w, r, u)
	if env == nil {
		return
	}
	list, err := s.db.ListSharedStoragesByUser(r.Context(), env.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	publicList, err := s.db.ListPublicSharedStorages(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list = append(list, publicList...)
	s.decorateSharedStorages(r.Context(), list)
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleListPublicStorages(w http.ResponseWriter, r *http.Request, u *models.User) {
	list, err := s.db.ListPublicSharedStorages(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.decorateSharedStorages(r.Context(), list)
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreatePublicStorage(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req struct {
		Name   string `json:"name"`
		SizeGi int64  `json:"size_gi"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.ToLower(strings.TrimSpace(req.Name))
	if !validStorageName(name) {
		writeError(w, http.StatusBadRequest, "存储名称只能包含小写字母、数字和连字符，长度 2-32，且以字母或数字开头结尾")
		return
	}
	if req.SizeGi <= 0 {
		writeError(w, http.StatusBadRequest, "共享存储大小必须大于 0 GiB")
		return
	}
	exists, err := s.db.PublicSharedStorageNameExists(r.Context(), name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if exists {
		writeError(w, http.StatusConflict, "已存在同名公共共享存储，请更换名称")
		return
	}
	ns := s.cfg.WorkspaceNamespace
	pvcName := publicSharedPVCName(name)
	if taken, err := s.db.SharedStoragePVCExists(r.Context(), ns, pvcName); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if taken {
		writeError(w, http.StatusConflict, "生成的 PVC 名称已被占用，请更换存储名称")
		return
	}
	if taken, err := s.db.EnvironmentPVCExists(r.Context(), ns, pvcName); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if taken {
		writeError(w, http.StatusConflict, "生成的 PVC 名称与环境根文件系统冲突，请更换存储名称")
		return
	}
	rec, err := s.db.ReserveSharedStorage(r.Context(), &models.SharedStorage{
		UserID:    u.ID,
		Name:      name,
		PVCName:   pvcName,
		Namespace: ns,
		SizeGi:    req.SizeGi,
		Scope:     "public",
	})
	if err != nil {
		var qe *db.QuotaError
		if errors.As(err, &qe) {
			writeError(w, http.StatusBadRequest, qe.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, "保存公共共享存储记录失败: "+err.Error())
		return
	}
	if err := s.kube.CreateSharedStoragePVC(r.Context(), ns, pvcName, "public", req.SizeGi); err != nil {
		if relErr := s.db.DeleteSharedStorageReserved(r.Context(), rec.ID); relErr != nil {
			log.Printf("rollback public shared storage reservation %d: %v", rec.ID, relErr)
		}
		writeError(w, http.StatusInternalServerError, "创建共享存储 PVC 失败: "+err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "create_public_storage", rec.Name, ns+"/"+pvcName)
	if status, err := s.kube.SharedStorageState(r.Context(), ns, pvcName); err == nil {
		rec.Status = status
	}
	rec.Username = u.Username
	rec.DisplayName = u.DisplayName
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleUpdatePublicStorage(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rec, err := s.db.GetSharedStorage(r.Context(), id)
	if err != nil || rec.Scope != "public" {
		writeError(w, http.StatusNotFound, "公共共享存储不存在")
		return
	}
	var req struct {
		SizeGi int64 `json:"size_gi"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.SizeGi <= rec.SizeGi {
		writeError(w, http.StatusBadRequest, "共享存储只能扩容，不能缩小或保持不变")
		return
	}
	oldSize := rec.SizeGi
	reserved, _, err := s.db.ReserveSharedStorageSize(r.Context(), rec.ID, req.SizeGi)
	if err != nil {
		var qe *db.QuotaError
		if errors.As(err, &qe) {
			writeError(w, http.StatusBadRequest, qe.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rec = reserved
	if err := s.kube.ResizePVC(r.Context(), rec.Namespace, rec.PVCName, req.SizeGi); err != nil {
		if rbErr := s.db.RollbackSharedStorageSize(r.Context(), rec.ID, oldSize, req.SizeGi); rbErr != nil {
			log.Printf("rollback public shared storage size %d: %v", rec.ID, rbErr)
		}
		writeError(w, http.StatusInternalServerError, "扩容共享存储失败: "+err.Error())
		return
	}
	if status, err := s.kube.SharedStorageState(r.Context(), rec.Namespace, rec.PVCName); err == nil {
		rec.Status = status
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "update_public_storage", rec.Name, fmt.Sprintf("%s: %dGi -> %dGi", rec.PVCName, oldSize, req.SizeGi))
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDeletePublicStorage(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rec, err := s.db.GetSharedStorage(r.Context(), id)
	if err != nil || rec.Scope != "public" {
		writeError(w, http.StatusNotFound, "公共共享存储不存在")
		return
	}
	if err := s.db.DeleteSharedStorageReserved(r.Context(), rec.ID); err != nil {
		var ce *db.ConflictError
		if errors.As(err, &ce) {
			writeError(w, http.StatusConflict, ce.Message)
			return
		}
		var qe *db.QuotaError
		if errors.As(err, &qe) {
			writeError(w, http.StatusBadRequest, qe.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.kube.DeleteSharedStoragePVC(r.Context(), rec.Namespace, rec.PVCName); err != nil {
		writeError(w, http.StatusInternalServerError, "删除共享存储 PVC 失败: "+err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "delete_public_storage", rec.Name, rec.Namespace+"/"+rec.PVCName)
	writeJSON(w, http.StatusOK, map[string]string{"message": "公共共享存储已删除"})
}
