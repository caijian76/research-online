package api

import (
	"errors"
	"net/http"

	"research-platform/backend/internal/db"
	"research-platform/backend/internal/models"
)

func (s *Server) unitForTemplateAdmin(w http.ResponseWriter, r *http.Request, u *models.User, unitID int64) *models.Unit {
	unit, err := s.db.GetUnit(r.Context(), unitID)
	if err != nil {
		writeError(w, http.StatusNotFound, "单位不存在")
		return nil
	}
	if !u.IsPlatformAdmin {
		m, err := s.db.GetMembership(r.Context(), unitID, u.ID)
		if err != nil || m.Role != "unit_admin" {
			writeError(w, http.StatusForbidden, "需要该单位的二级管理员权限")
			return nil
		}
	}
	return unit
}

func (s *Server) handleListUnitTemplates(w http.ResponseWriter, r *http.Request, u *models.User) {
	unitID, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.unitForTemplateAdmin(w, r, u, unitID) == nil {
		return
	}
	list, err := s.db.ListUnitTemplates(r.Context(), unitID, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateUnitTemplate(w http.ResponseWriter, r *http.Request, u *models.User) {
	unitID, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	unit := s.unitForTemplateAdmin(w, r, u, unitID)
	if unit == nil {
		return
	}
	var req models.Template
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Scope = "unit"
	req.UnitID = &unitID
	req.CreatedBy = u.ID
	req.CreatedByName = u.Username
	if msg := s.applyTemplateCustomImage(r, &req, &unitID); msg != "" {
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
		writeError(w, http.StatusBadRequest, "创建模板失败（本单位内名称可能已存在）: "+err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "create_unit_template", tpl.Name, "unit="+unit.Name)
	writeJSON(w, http.StatusCreated, tpl)
}

func (s *Server) handleUpdateUnitTemplate(w http.ResponseWriter, r *http.Request, u *models.User) {
	unitID, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.unitForTemplateAdmin(w, r, u, unitID) == nil {
		return
	}
	tid, err := pathID(r, "tid")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.db.GetTemplate(r.Context(), tid)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "模板不存在")
		} else {
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	if existing.Scope != "unit" || existing.UnitID == nil || *existing.UnitID != unitID {
		writeError(w, http.StatusNotFound, "本单位模板不存在")
		return
	}
	req := *existing
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ID = tid
	req.Scope = "unit"
	req.UnitID = &unitID
	req.CreatedBy = existing.CreatedBy
	req.CreatedByName = existing.CreatedByName
	if msg := s.applyTemplateCustomImage(r, &req, &unitID); msg != "" {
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
		writeError(w, http.StatusBadRequest, "更新模板失败（本单位内名称可能已存在）: "+err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "update_unit_template", req.Name, "")
	updated, err := s.db.GetTemplate(r.Context(), tid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteUnitTemplate(w http.ResponseWriter, r *http.Request, u *models.User) {
	unitID, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.unitForTemplateAdmin(w, r, u, unitID) == nil {
		return
	}
	tid, err := pathID(r, "tid")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.db.GetTemplate(r.Context(), tid)
	if err != nil {
		writeError(w, http.StatusNotFound, "模板不存在")
		return
	}
	if existing.Scope != "unit" || existing.UnitID == nil || *existing.UnitID != unitID {
		writeError(w, http.StatusNotFound, "本单位模板不存在")
		return
	}
	if err := s.db.DeleteTemplate(r.Context(), tid); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "delete_unit_template", existing.Name, "")
	writeJSON(w, http.StatusOK, map[string]string{"message": "模板已删除"})
}
