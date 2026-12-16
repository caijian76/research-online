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

var imageTagRe = regexp.MustCompile(`^[a-z0-9]+(?:[._-][a-z0-9]+)*$`)

func validImageTag(tag string) string {
	if len(tag) == 0 || len(tag) > 64 {
		return "镜像 tag 长度需为 1-64 个字符"
	}
	if !imageTagRe.MatchString(tag) {
		return "镜像 tag 只能包含小写字母、数字、点、下划线和连字符，且需以字母或数字开头结尾"
	}
	if tag == "latest" {
		return "镜像 tag 不能使用 latest"
	}
	return ""
}

func (s *Server) imageManageScope(w http.ResponseWriter, r *http.Request, u *models.User) (bool, []int64, bool) {
	if u.IsPlatformAdmin {
		return true, nil, true
	}
	ms, err := s.db.ListUserMemberships(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return false, nil, false
	}
	var units []int64
	for _, m := range ms {
		if m.Role == "unit_admin" {
			units = append(units, m.UnitID)
		}
	}
	if len(units) == 0 {
		writeError(w, http.StatusForbidden, "需要平台管理员或二级管理员权限")
		return false, nil, false
	}
	return false, units, true
}

func containsUnit(units []int64, id int64) bool {
	for _, u := range units {
		if u == id {
			return true
		}
	}
	return false
}

func (s *Server) canManageCustomImage(all bool, units []int64, img *models.CustomImage) bool {
	if all {
		return true
	}
	return img.OwnerUnitID != nil && containsUnit(units, *img.OwnerUnitID)
}

func (s *Server) handleListCustomImages(w http.ResponseWriter, r *http.Request, u *models.User) {
	all, units, ok := s.imageManageScope(w, r, u)
	if !ok {
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	list, err := s.db.ListCustomImages(r.Context(), all, units, status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleGetCustomImage(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	all, units, ok := s.imageManageScope(w, r, u)
	if !ok {
		return
	}
	img, err := s.db.GetCustomImage(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "镜像不存在")
		return
	}
	if !s.canManageCustomImage(all, units, img) {
		writeError(w, http.StatusForbidden, "无权访问该镜像")
		return
	}
	writeJSON(w, http.StatusOK, img)
}

func (s *Server) handleListImageSourceSnapshots(w http.ResponseWriter, r *http.Request, u *models.User) {
	all, units, ok := s.imageManageScope(w, r, u)
	if !ok {
		return
	}
	list, err := s.db.ListSourceSnapshots(r.Context(), all, units)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range list {
		s.repairSourceSnapshotImage(r.Context(), &list[i])
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateCustomImage(w http.ResponseWriter, r *http.Request, u *models.User) {
	if !s.cfg.CustomImagesEnabled {
		writeError(w, http.StatusForbidden, "自定义镜像功能未启用")
		return
	}
	if strings.TrimSpace(s.cfg.CustomImageRegistry) == "" || strings.TrimSpace(s.cfg.CustomImageRepository) == "" {
		writeError(w, http.StatusServiceUnavailable, "自定义镜像仓库未配置")
		return
	}
	all, units, ok := s.imageManageScope(w, r, u)
	if !ok {
		return
	}
	var req struct {
		SnapshotID         int64  `json:"snapshot_id"`
		Name               string `json:"name"`
		Description        string `json:"description"`
		Tag                string `json:"tag"`
		ConfirmPublication bool   `json:"confirm_publication"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	req.Tag = strings.TrimSpace(req.Tag)
	if req.Name == "" || len([]rune(req.Name)) > 100 {
		writeError(w, http.StatusBadRequest, "镜像名称不能为空且不超过 100 个字符")
		return
	}
	if len([]rune(req.Description)) > 500 {
		writeError(w, http.StatusBadRequest, "镜像说明不能超过 500 个字符")
		return
	}
	if msg := validImageTag(req.Tag); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if !req.ConfirmPublication {
		writeError(w, http.StatusBadRequest, "请确认镜像内容发布提示")
		return
	}
	if req.SnapshotID <= 0 {
		writeError(w, http.StatusBadRequest, "请选择来源快照")
		return
	}
	src, err := s.db.GetSourceSnapshot(r.Context(), req.SnapshotID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "来源快照不存在")
		} else {
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	if !all && !containsUnit(units, src.UnitID) {
		writeError(w, http.StatusForbidden, "无权使用该快照制作镜像")
		return
	}
	s.repairSourceSnapshotImage(r.Context(), src)
	if !src.Buildable {
		writeError(w, http.StatusBadRequest, "该快照无法用于制作镜像："+src.BuildBlockReason)
		return
	}
	st, err := s.kube.VolumeSnapshotState(r.Context(), src.Namespace, src.K8sName)
	if err != nil {
		writeError(w, http.StatusBadRequest, "读取快照状态失败: "+err.Error())
		return
	}
	if st.Error != "" {
		writeError(w, http.StatusBadRequest, "快照不可用: "+st.Error)
		return
	}
	if !st.Ready {
		writeError(w, http.StatusBadRequest, "快照尚未就绪")
		return
	}
	baseRef := src.Image
	parts := strings.SplitN(baseRef, "@", 2)
	if len(parts) != 2 || !strings.HasPrefix(parts[1], "sha256:") {
		writeError(w, http.StatusBadRequest, "环境镜像未固定为 digest，无法制作镜像")
		return
	}
	var ownerUnitID *int64
	if !u.IsPlatformAdmin {
		id := src.UnitID
		ownerUnitID = &id
	}
	img := &models.CustomImage{
		Name:               req.Name,
		Description:        req.Description,
		Repository:         s.cfg.CustomImageRepository,
		Tag:                req.Tag,
		BaseImageRef:       baseRef,
		BaseImageDigest:    parts[1],
		Architecture:       s.cfg.PlatformArch,
		SourceSnapshotID:   src.SnapshotID,
		SourceSnapshotName: src.SnapshotName,
		SourceEnvID:        src.EnvID,
		SourceEnvName:      src.EnvName,
		SourceEnvNamespace: src.Namespace,
		SourceEnvPodName:   src.PodName,
		SourceTemplateID:   src.TemplateID,
		SourceTemplateName: src.TemplateName,
		OwnerUnitID:        ownerUnitID,
		CreatedBy:          u.ID,
		CreatedByName:      u.Username,
	}
	created, err := s.db.CreateCustomImage(r.Context(), img)
	if err != nil {
		if errors.Is(err, db.ErrTagUsed) {
			writeError(w, http.StatusConflict, fmt.Sprintf("tag「%s」已被使用（包括已删除的镜像），请更换 tag", req.Tag))
			return
		}
		writeError(w, http.StatusInternalServerError, "创建镜像记录失败: "+err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "create_custom_image", created.Tag, fmt.Sprintf("snapshot=%s env=%s", created.SourceSnapshotName, created.SourceEnvName))
	s.imageWorker.Wake()
	writeJSON(w, http.StatusAccepted, created)
}

func (s *Server) handleRetireCustomImage(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	all, units, ok := s.imageManageScope(w, r, u)
	if !ok {
		return
	}
	img, err := s.db.GetCustomImage(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "镜像不存在")
		return
	}
	if !s.canManageCustomImage(all, units, img) {
		writeError(w, http.StatusForbidden, "无权操作该镜像")
		return
	}
	if img.Status == "retired" {
		writeJSON(w, http.StatusOK, img)
		return
	}
	if img.Status != "ready" {
		writeError(w, http.StatusConflict, "只有已发布的镜像可以下架")
		return
	}
	refs, err := s.db.CountCustomImageTemplateRefs(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if refs > 0 {
		writeError(w, http.StatusConflict, fmt.Sprintf("镜像正被 %d 个模板使用，请先修改模板", refs))
		return
	}
	if err := s.db.RetireCustomImage(r.Context(), id, u.ID, u.Username); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "retire_custom_image", img.Tag, img.ImageRef)
	updated, _ := s.db.GetCustomImage(r.Context(), id)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleRepublishCustomImage(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	all, units, ok := s.imageManageScope(w, r, u)
	if !ok {
		return
	}
	img, err := s.db.GetCustomImage(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "镜像不存在")
		return
	}
	if !s.canManageCustomImage(all, units, img) {
		writeError(w, http.StatusForbidden, "无权操作该镜像")
		return
	}
	if img.Status != "retired" {
		writeError(w, http.StatusConflict, "只有已下架的镜像可以上架")
		return
	}
	if img.ManifestDigest == "" {
		writeError(w, http.StatusConflict, "自定义镜像缺少 digest，不能上架")
		return
	}
	if err := s.db.RepublishCustomImage(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "republish_custom_image", img.Tag, img.ImageRef)
	updated, _ := s.db.GetCustomImage(r.Context(), id)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteCustomImage(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	all, units, ok := s.imageManageScope(w, r, u)
	if !ok {
		return
	}
	img, err := s.db.GetCustomImage(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "镜像不存在")
		return
	}
	if !s.canManageCustomImage(all, units, img) {
		writeError(w, http.StatusForbidden, "无权操作该镜像")
		return
	}
	switch img.Status {
	case "queued", "preparing", "building", "verifying":
		writeError(w, http.StatusConflict, "镜像正在制作中，不能删除")
		return
	case "purged":
		writeJSON(w, http.StatusOK, img)
		return
	}
	tplRefs, err := s.db.CountCustomImageTemplateRefs(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if tplRefs > 0 {
		writeError(w, http.StatusConflict, fmt.Sprintf("镜像正被 %d 个模板使用，不能物理删除", tplRefs))
		return
	}
	envRefs, err := s.db.CountCustomImageEnvRefs(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if envRefs > 0 {
		writeError(w, http.StatusConflict, fmt.Sprintf("镜像正被 %d 个环境使用，不能物理删除", envRefs))
		return
	}
	if img.ManifestDigest != "" {
		shared, err := s.db.CountOtherCustomImagesByDigest(r.Context(), img.Repository, img.ManifestDigest, id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if shared == 0 {
			ref := s.registry.TargetDigestRef(img.Repository, img.ManifestDigest)
			if err := s.registry.Delete(r.Context(), ref); err != nil && !isRegistryNotFound(err) {
				writeError(w, http.StatusBadGateway, "删除仓库镜像失败: "+err.Error())
				return
			}
		}
	}
	if err := s.db.PurgeCustomImage(r.Context(), id, u.ID, u.Username); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "purge_custom_image", img.Tag, img.ImageRef)
	updated, _ := s.db.GetCustomImage(r.Context(), id)
	writeJSON(w, http.StatusOK, updated)
}

func isRegistryNotFound(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToUpper(err.Error())
	return strings.Contains(msg, "404") || strings.Contains(msg, "NAME_UNKNOWN") || strings.Contains(msg, "MANIFEST_UNKNOWN")
}

// repairSourceSnapshotImage 对历史环境（镜像保存为 tag）做安全补固定：
// 只有运行中容器实际使用的 digest 与 tag 当前解析的 digest 一致时，才写回环境记录。
func (s *Server) repairSourceSnapshotImage(ctx context.Context, src *models.SourceSnapshot) {
	if src.Buildable || !src.RootPV || strings.Contains(src.Image, "@sha256:") {
		return
	}
	env, err := s.db.GetEnvironment(ctx, src.EnvID)
	if err != nil {
		return
	}
	if strings.Contains(env.Image, "@sha256:") {
		src.Image = env.Image
		src.Buildable = true
		src.BuildBlockReason = ""
		return
	}
	pinned, digest, err := s.registry.ResolvePinned(ctx, env.Image)
	if err != nil {
		return
	}
	podDigest, ok := s.kube.PodImageDigest(ctx, env.Namespace, env.PodName)
	if !ok || podDigest != digest {
		return
	}
	changed, err := s.db.PinEnvironmentImage(ctx, env.ID, env.Image, pinned)
	if err != nil {
		log.Printf("pin legacy environment image %d: %v", env.ID, err)
		return
	}
	if changed {
		s.db.Audit(ctx, 0, "system", "pin_environment_image", env.Name, env.Namespace+"/"+env.PodName+" "+pinned)
		log.Printf("pinned legacy environment %d image to %s", env.ID, pinned)
	}
	src.Image = pinned
	src.Buildable = true
	src.BuildBlockReason = ""
}

// pinLegacyEnvironmentImage 在启动/重启历史环境前把 tag 固定为当前解析到的 digest。
func (s *Server) pinLegacyEnvironmentImage(ctx context.Context, env *models.Environment) {
	if strings.Contains(env.Image, "@sha256:") {
		return
	}
	pinned, _, err := s.registry.ResolvePinned(ctx, env.Image)
	if err != nil {
		log.Printf("resolve legacy environment %d image: %v", env.ID, err)
		return
	}
	changed, err := s.db.PinEnvironmentImage(ctx, env.ID, env.Image, pinned)
	if err != nil {
		log.Printf("pin legacy environment %d image: %v", env.ID, err)
		return
	}
	if changed {
		env.Image = pinned
		s.db.Audit(ctx, 0, "system", "pin_environment_image", env.Name, env.Namespace+"/"+env.PodName+" "+pinned)
		log.Printf("pinned legacy environment %d image to %s", env.ID, pinned)
	}
}
