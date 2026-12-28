package api

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"

	"research-platform/backend/internal/auth"
	"research-platform/backend/internal/db"
	"research-platform/backend/internal/models"
)

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request, u *models.User) {
	users, err := s.db.ListUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
		Phone       string `json:"phone"`
		Role        string `json:"role"`
		IsAdmin     bool   `json:"is_platform_admin"`
		CPUMilli    int64  `json:"cpu_milli"`
		MemMi       int64  `json:"mem_mi"`
		StorageGi   int64  `json:"storage_gi"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if !validUsername(req.Username) {
		writeError(w, http.StatusBadRequest, "用户名只能包含字母、数字、下划线、点或短横线，长度 3-32")
		return
	}
	if len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "密码长度至少 8 位")
		return
	}
	role := strings.TrimSpace(req.Role)
	if role == "" {
		if req.IsAdmin {
			role = "admin"
		} else {
			role = "developer"
		}
	}
	if role == "platform_admin" {
		role = "admin"
	}
	if role == "unit_admin" || role == "member" {
		role = "developer"
	}
	if role != "admin" && role != "developer" {
		writeError(w, http.StatusBadRequest, "无效的角色类型")
		return
	}
	if _, err := s.platformLimitsOrInit(r); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	isAdmin := role == "admin"
	user, err := s.db.ReserveCreateUser(r.Context(), req.Username, req.Password, req.DisplayName, req.Email, strings.TrimSpace(req.Phone), "", isAdmin, req.CPUMilli, req.MemMi, req.StorageGi)
	if err != nil {
		var qe *db.QuotaError
		if errors.As(err, &qe) {
			writeError(w, http.StatusBadRequest, qe.Message)
			return
		}
		writeError(w, http.StatusBadRequest, "创建用户失败（用户名可能已存在）: "+err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "create_user", user.Username, role)
	writeJSON(w, http.StatusCreated, user)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	target, err := s.db.GetUserByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "用户不存在")
		return
	}
	var req struct {
		DisplayName *string `json:"display_name"`
		Email       *string `json:"email"`
		Phone       *string `json:"phone"`
		IsAdmin     *bool   `json:"is_platform_admin"`
		Disabled    *bool   `json:"disabled"`
		Password    string  `json:"password"`
		Role        string  `json:"role"`
		CPUMilli    *int64  `json:"cpu_milli"`
		MemMi       *int64  `json:"mem_mi"`
		StorageGi   *int64  `json:"storage_gi"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	displayName, email := target.DisplayName, target.Email
	if req.DisplayName != nil {
		displayName = *req.DisplayName
	}
	if req.Email != nil {
		email = *req.Email
	}
	if target.OAuthSub != "" {
		if displayName != target.DisplayName || email != target.Email ||
			(req.Phone != nil && strings.TrimSpace(*req.Phone) != target.Phone) || req.Password != "" {
			writeError(w, http.StatusBadRequest, "头歌 OAuth 用户的显示名称、邮箱、手机号由头歌同步，且不支持设置密码")
			return
		}
	}
	isAdmin := target.IsPlatformAdmin
	role := strings.TrimSpace(req.Role)
	if role != "" {
		if role == "platform_admin" {
			role = "admin"
		}
		if role == "unit_admin" || role == "member" {
			role = "developer"
		}
		if role != "admin" && role != "developer" {
			writeError(w, http.StatusBadRequest, "无效的角色类型")
			return
		}
		isAdmin = role == "admin"
	} else if req.IsAdmin != nil {
		isAdmin = *req.IsAdmin
	}
	cpu, mem, storage := target.CPUMilli, target.MemMi, target.StorageGi
	if req.CPUMilli != nil {
		cpu = *req.CPUMilli
	}
	if req.MemMi != nil {
		mem = *req.MemMi
	}
	if req.StorageGi != nil {
		storage = *req.StorageGi
	}
	disabled := target.Disabled
	if req.Disabled != nil {
		disabled = *req.Disabled
	}
	if target.ID == u.ID && (!isAdmin || disabled) {
		writeError(w, http.StatusBadRequest, "不能取消自己的系统管理员权限或禁用自己")
		return
	}
	if req.Password != "" && len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "密码长度至少 8 位")
		return
	}
	if _, err := s.platformLimitsOrInit(r); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	phone := target.Phone
	if req.Phone != nil {
		phone = strings.TrimSpace(*req.Phone)
	}
	if err := s.db.ReserveUpdateUser(r.Context(), id, displayName, email, phone, isAdmin, disabled, req.Password, cpu, mem, storage); err != nil {
		var qe *db.QuotaError
		if errors.As(err, &qe) {
			writeError(w, http.StatusBadRequest, qe.Message)
			return
		}
		var ce *db.ConflictError
		if errors.As(err, &ce) {
			writeError(w, http.StatusConflict, ce.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, err := s.db.GetUserByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取更新后的用户失败")
		return
	}
	messageContent, auditSummary := quotaChangeDetails(*target, *updated)
	detail := strings.TrimSpace(role + " " + auditSummary)
	s.db.Audit(r.Context(), u.ID, u.Username, "update_user", target.Username, detail)
	if messageContent != "" {
		operator := u.DisplayName
		if operator == "" {
			operator = u.Username
		}
		if _, err := s.db.SendMessage(r.Context(), &models.MessageBatch{
			SenderID:   u.ID,
			SenderName: operator,
			Category:   "system",
			Title:      "资源配额已调整",
			Content:    fmt.Sprintf("管理员 %s 调整了您的个人资源配额：\n\n%s\n\n调整后配额：CPU %s 核 / 内存 %s GiB / 存储 %d GiB",
				operator, messageContent, formatMilliCPU(updated.CPUMilli), formatMemGi(updated.MemMi), updated.StorageGi),
			Link: "/",
		}, []int64{updated.ID}); err != nil {
			log.Printf("send quota change message failed: %v", err)
		}
	}
	writeJSON(w, http.StatusOK, updated)
}

// quotaChangeDetails 对比配额调整前后，返回发给用户的详细变化说明与审计摘要；未变化时返回空串。
func quotaChangeDetails(before, after models.User) (string, string) {
	type quotaItem struct {
		name   string
		unit   string
		old    int64
		now    int64
		format func(int64) string
	}
	items := []quotaItem{
		{"CPU", "核", before.CPUMilli, after.CPUMilli, formatMilliCPU},
		{"内存", "GiB", before.MemMi, after.MemMi, formatMemGi},
		{"存储", "GiB", before.StorageGi, after.StorageGi, func(v int64) string { return fmt.Sprintf("%d", v) }},
	}
	var lines, auditParts []string
	changed := false
	for _, it := range items {
		if it.old == it.now {
			lines = append(lines, fmt.Sprintf("%s：%s %s（未变）", it.name, it.format(it.old), it.unit))
			continue
		}
		changed = true
		delta := it.now - it.old
		sign := ""
		if delta > 0 {
			sign = "+"
		}
		lines = append(lines, fmt.Sprintf("%s：%s %s → %s %s（%s%s %s）",
			it.name, it.format(it.old), it.unit, it.format(it.now), it.unit, sign, it.format(delta), it.unit))
		auditParts = append(auditParts, fmt.Sprintf("%s %s→%s%s", it.name, it.format(it.old), it.format(it.now), it.unit))
	}
	if !changed {
		return "", ""
	}
	return strings.Join(lines, "\n"), "配额变更: " + strings.Join(auditParts, ", ")
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	target, err := s.db.GetUserByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "用户不存在")
		return
	}
	if target.ID == u.ID {
		writeError(w, http.StatusBadRequest, "不能删除自己的账号，可选择禁用")
		return
	}
	if target.IsPlatformAdmin {
		admins, err := s.db.CountPlatformAdmins(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if admins <= 1 {
			writeError(w, http.StatusBadRequest, "平台至少需要保留一名平台管理员")
			return
		}
	}
	if err := s.db.DeleteUserReserved(r.Context(), id); err != nil {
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
	s.db.Audit(r.Context(), u.ID, u.Username, "delete_user", target.Username, "")
	writeJSON(w, http.StatusOK, map[string]string{"message": "用户已删除"})
}

func validUsername(name string) bool {
	if len(name) < 3 || len(name) > 32 {
		return false
	}
	for _, c := range name {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '.' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request, u *models.User) {
	templates, err := s.db.ListTemplatesForUser(r.Context(), u.ID, u.IsPlatformAdmin)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, templates)
}

func (s *Server) handleAdminListTemplates(w http.ResponseWriter, r *http.Request, u *models.User) {
	templates, err := s.db.ListAllTemplatesForAdmin(r.Context(), true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, templates)
}

func (s *Server) handleListPersonalTemplates(w http.ResponseWriter, r *http.Request, u *models.User) {
	templates, err := s.db.ListPersonalTemplates(r.Context(), u.ID, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, templates)
}

func (s *Server) handleCreatePersonalTemplate(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req models.Template
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Scope = "personal"
	req.CreatedBy = u.ID
	req.CreatedByName = u.Username
	owner := u.ID
	if !u.IsPlatformAdmin && (req.CustomImageID == nil || *req.CustomImageID <= 0) {
		writeError(w, http.StatusBadRequest, "个人模板必须选择自己的自定义镜像")
		return
	}
	if msg := s.applyTemplateCustomImage(r, &req, &owner); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := validateTemplate(req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	exists, err := s.db.TemplateCategoryExists(r.Context(), req.CategoryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !exists {
		writeError(w, http.StatusBadRequest, "模板类别不存在")
		return
	}
	tpl, err := s.db.CreateTemplate(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "创建个人模板失败（同名模板可能已存在）: "+err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "create_personal_template", tpl.Name, "")
	writeJSON(w, http.StatusCreated, tpl)
}

func (s *Server) handleUpdatePersonalTemplate(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.db.GetTemplate(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "模板不存在")
		return
	}
	if existing.Scope != "personal" || existing.CreatedBy != u.ID {
		writeError(w, http.StatusForbidden, "无权修改该个人模板")
		return
	}
	req := *existing
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ID = id
	req.Scope = "personal"
	req.CreatedBy = existing.CreatedBy
	req.CreatedByName = existing.CreatedByName
	owner := existing.CreatedBy
	if !u.IsPlatformAdmin && (req.CustomImageID == nil || *req.CustomImageID <= 0) {
		writeError(w, http.StatusBadRequest, "个人模板必须选择自己的自定义镜像")
		return
	}
	if msg := s.applyTemplateCustomImage(r, &req, &owner); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := validateTemplate(req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	exists, err := s.db.TemplateCategoryExists(r.Context(), req.CategoryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !exists {
		writeError(w, http.StatusBadRequest, "模板类别不存在")
		return
	}
	if err := s.db.UpdateTemplate(r.Context(), req); err != nil {
		writeError(w, http.StatusBadRequest, "更新模板失败（同名模板可能已存在）: "+err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "update_personal_template", req.Name, "")
	updated, err := s.db.GetTemplate(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeletePersonalTemplate(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.db.GetTemplate(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "模板不存在")
		return
	}
	if existing.Scope != "personal" || existing.CreatedBy != u.ID {
		writeError(w, http.StatusForbidden, "无权删除该个人模板")
		return
	}
	if err := s.db.DeleteTemplate(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "delete_personal_template", existing.Name, "")
	writeJSON(w, http.StatusOK, map[string]string{"message": "模板已删除"})
}

func (s *Server) handleListTemplateCategories(w http.ResponseWriter, r *http.Request, u *models.User) {
	categories, err := s.db.ListTemplateCategories(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, categories)
}

func (s *Server) handleCreateTemplateCategory(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "类别名称不能为空")
		return
	}
	if len([]rune(name)) > 20 {
		writeError(w, http.StatusBadRequest, "类别名称不能超过 20 个字符")
		return
	}
	exists, err := s.db.TemplateCategoryNameExists(r.Context(), name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if exists {
		writeError(w, http.StatusConflict, "类别名称已存在")
		return
	}
	var cat *models.TemplateCategory
	for i := 0; i < 4; i++ {
		cat, err = s.db.CreateTemplateCategory(r.Context(), "cat-"+auth.RandomSuffix(6), name)
		if errors.Is(err, db.ErrCategoryCodeTaken) {
			continue
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		break
	}
	if cat == nil {
		writeError(w, http.StatusInternalServerError, "类别代码生成失败，请重试")
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "create_template_category", cat.Name, "code="+cat.Code)
	writeJSON(w, http.StatusCreated, cat)
}

func (s *Server) handleDeleteTemplateCategory(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cat, err := s.db.GetTemplateCategory(r.Context(), id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "类别不存在")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if cat.RefCount > 0 {
		writeError(w, http.StatusConflict, fmt.Sprintf("该类别下还有 %d 个模板，请先调整这些模板的类别", cat.RefCount))
		return
	}
	if err := s.db.DeleteTemplateCategory(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "delete_template_category", cat.Name, "code="+cat.Code)
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Server) handleReorderTemplateCategories(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cats, err := s.db.ReorderTemplateCategories(r.Context(), req.IDs)
	if errors.Is(err, db.ErrCategoryOrder) {
		writeError(w, http.StatusBadRequest, "顺序列表必须完整包含全部类别，且不能重复或包含无效 ID")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	names := make([]string, 0, len(cats))
	for _, c := range cats {
		names = append(names, c.Name)
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "reorder_template_categories", fmt.Sprintf("共 %d 个类别", len(cats)), strings.Join(names, " > "))
	writeJSON(w, http.StatusOK, cats)
}

func (s *Server) handleCreateTemplate(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req models.Template
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Scope = "platform"
	req.CreatedBy = u.ID
	req.CreatedByName = u.Username
	if msg := s.applyTemplateCustomImage(r, &req, nil); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := validateTemplate(req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	exists, err := s.db.TemplateCategoryExists(r.Context(), req.CategoryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !exists {
		writeError(w, http.StatusBadRequest, "模板类别不存在")
		return
	}
	tpl, err := s.db.CreateTemplate(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "创建模板失败（名称可能已存在）: "+err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "create_template", tpl.Name, "")
	writeJSON(w, http.StatusCreated, tpl)
}

func (s *Server) handleUpdateTemplate(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.db.GetTemplate(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "模板不存在")
		return
	}
	req := *existing
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ID = id
	req.Scope = existing.Scope
	req.CreatedBy = existing.CreatedBy
	req.CreatedByName = existing.CreatedByName
	if msg := s.applyTemplateCustomImage(r, &req, nil); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := validateTemplate(req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	exists, err := s.db.TemplateCategoryExists(r.Context(), req.CategoryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !exists {
		writeError(w, http.StatusBadRequest, "模板类别不存在")
		return
	}
	if err := s.db.UpdateTemplate(r.Context(), req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "update_template", req.Name, "")
	tpl, err := s.db.GetTemplate(r.Context(), req.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tpl)
}

func (s *Server) handleDeleteTemplate(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	tpl, err := s.db.GetTemplate(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "模板不存在")
		return
	}
	if err := s.db.DeleteTemplate(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "delete_template", tpl.Name, "")
	writeJSON(w, http.StatusOK, map[string]string{"message": "模板已删除"})
}

var customServiceNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// 内置服务由工作区镜像的 SERVICES 机制管理，自定义服务不能与之重名。
var reservedServiceNames = map[string]string{
	"ssh":        "SSH",
	"sshd":       "SSH",
	"vnc":        "noVNC",
	"novnc":      "noVNC",
	"websockify": "noVNC",
	"coder":      "Coder",
	"codeserver": "Coder",
	"jupyter":    "Jupyter",
}

func validateTemplate(t models.Template) string {
	if t.CategoryID <= 0 {
		return "请选择模板类别"
	}
	if strings.TrimSpace(t.Name) == "" || strings.TrimSpace(t.Image) == "" {
		return "模板名称和镜像不能为空"
	}
	if t.CPUMilli <= 0 || t.MemMi <= 0 {
		return "默认 CPU / 内存必须大于 0"
	}
	if !t.RootPV && !t.Ephemeral {
		return "请至少选择一种根文件系统模式（持久化或临时）"
	}
	if t.RootPV && t.StorageGi <= 0 {
		return "支持持久化的模板必须配置根文件系统容量"
	}
	if t.SSHPort <= 0 || t.SSHPort > 65535 || t.VNCPort <= 0 || t.VNCPort > 65535 ||
		t.CoderPort <= 0 || t.CoderPort > 65535 || t.JupyterPort <= 0 || t.JupyterPort > 65535 {
		return "端口必须在 1-65535 之间"
	}
	if len(t.Services) > 20 {
		return "自定义服务最多 20 个"
	}
	systemPorts := map[int32]string{}
	if t.SSHPort > 0 {
		systemPorts[t.SSHPort] = "SSH"
	}
	if t.VNCPort > 0 {
		systemPorts[t.VNCPort] = "noVNC"
	}
	if t.CoderPort > 0 {
		systemPorts[t.CoderPort] = "Coder"
	}
	if t.JupyterPort > 0 {
		systemPorts[t.JupyterPort] = "Jupyter"
	}
	seenName := map[string]bool{}
	seenPort := map[int32]bool{}
	for _, svc := range t.Services {
		name := strings.TrimSpace(svc.Name)
		if name == "" {
			return "自定义服务名称不能为空"
		}
		if len([]rune(name)) > 40 {
			return "自定义服务名称不能超过 40 个字符：" + name
		}
		if !customServiceNameRe.MatchString(name) {
			return "自定义服务名称只能包含字母、数字、点、下划线、连字符，且以字母或数字开头：" + name
		}
		key := strings.ToLower(name)
		if label, ok := reservedServiceNames[key]; ok {
			return "自定义服务名称与系统内置服务冲突：" + label
		}
		if svc.Port <= 0 || svc.Port > 65535 {
			return "自定义服务端口必须在 1-65535 之间"
		}
		if label, ok := systemPorts[svc.Port]; ok {
			return fmt.Sprintf("自定义服务端口 %d 与系统 %s 端口冲突", svc.Port, label)
		}
		if len([]rune(strings.TrimSpace(svc.Description))) > 200 {
			return "自定义服务描述不能超过 200 个字符"
		}
		if seenName[key] {
			return "自定义服务名称重复：" + name
		}
		seenName[key] = true
		if seenPort[svc.Port] {
			return fmt.Sprintf("自定义服务端口重复：%d", svc.Port)
		}
		seenPort[svc.Port] = true
	}
	if !strings.Contains(t.Image, ":") && !strings.Contains(t.Image, "@") {
		return "镜像建议使用明确的 tag，例如 ubuntu:22.04"
	}
	return ""
}

func (s *Server) applyTemplateCustomImage(r *http.Request, t *models.Template, ownerUserID *int64) string {
	if t.CustomImageID != nil && *t.CustomImageID > 0 {
		img, err := s.db.GetCustomImage(r.Context(), *t.CustomImageID)
		if err != nil {
			return "所选自定义镜像不存在"
		}
		if img.Status != "ready" {
			return "只能选择已发布的自定义镜像"
		}
		if ownerUserID != nil && img.CreatedBy != *ownerUserID {
			return "个人模板只能选择自己创建的自定义镜像"
		}
		if img.ManifestDigest == "" {
			return "自定义镜像缺少 digest，不能绑定"
		}
		id := img.ID
		t.CustomImageID = &id
		t.Image = img.Repository + "@" + img.ManifestDigest
		t.ImageDisplay = img.Repository + ":" + img.Tag
		return ""
	}
	t.CustomImageID = nil
	t.ImageDisplay = t.Image
	return ""
}
