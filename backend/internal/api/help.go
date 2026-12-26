package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"research-platform/backend/internal/db"
	"research-platform/backend/internal/models"
)

var helpSlugRe = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

const maxHelpContentBytes = 512 * 1024

type helpDocInput struct {
	Slug      string `json:"slug"`
	Title     string `json:"title"`
	GroupName string `json:"group_name"`
	Sort      int    `json:"sort"`
	Content   string `json:"content"`
	Published bool   `json:"published"`
}

func validateHelpDocInput(in *helpDocInput) error {
	in.Slug = strings.TrimSpace(in.Slug)
	in.Title = strings.TrimSpace(in.Title)
	in.GroupName = strings.TrimSpace(in.GroupName)
	if len(in.Slug) == 0 || len(in.Slug) > 80 || !helpSlugRe.MatchString(in.Slug) {
		return errors.New("文档标识仅支持小写字母、数字和连字符，且长度不超过 80")
	}
	if in.Title == "" || len(in.Title) > 120 {
		return errors.New("文档标题不能为空且不超过 120 个字符")
	}
	if in.GroupName == "" || len(in.GroupName) > 60 {
		return errors.New("分组名称不能为空且不超过 60 个字符")
	}
	if len(in.Content) > maxHelpContentBytes {
		return errors.New("文档内容不能超过 512KB")
	}
	if in.Sort < -10000 || in.Sort > 10000 {
		return errors.New("排序值需在 -10000 到 10000 之间")
	}
	return nil
}

func writeHelpError(w http.ResponseWriter, err error) {
	if errors.Is(err, db.ErrHelpSlugTaken) {
		writeError(w, http.StatusConflict, "文档标识已存在")
		return
	}
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "文档不存在")
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

func (s *Server) handleListHelpDocs(w http.ResponseWriter, r *http.Request, _ *models.User) {
	docs, err := s.db.ListHelpDocs(r.Context(), true)
	if err != nil {
		writeHelpError(w, err)
		return
	}
	groups, err := s.db.ListHelpDocGroups(r.Context())
	if err != nil {
		writeHelpError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"docs": docs, "groups": groups})
}

func (s *Server) handleGetHelpDoc(w http.ResponseWriter, r *http.Request, u *models.User) {
	slug := r.PathValue("slug")
	doc, err := s.db.GetHelpDocBySlug(r.Context(), slug)
	if err != nil {
		writeHelpError(w, err)
		return
	}
	if !doc.Published && !u.IsPlatformAdmin {
		writeError(w, http.StatusNotFound, "文档不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"doc": doc})
}

func (s *Server) handleAdminListHelpDocs(w http.ResponseWriter, r *http.Request, _ *models.User) {
	docs, err := s.db.ListHelpDocs(r.Context(), false)
	if err != nil {
		writeHelpError(w, err)
		return
	}
	groups, err := s.db.ListHelpDocGroups(r.Context())
	if err != nil {
		writeHelpError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"docs": docs, "groups": groups})
}

func (s *Server) handleUpdateHelpDocGroupsOrder(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req struct {
		Names []string `json:"names"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.Names) == 0 || len(req.Names) > 100 {
		writeError(w, http.StatusBadRequest, "分组列表不能为空且不超过 100 个")
		return
	}
	seen := map[string]bool{}
	for i, name := range req.Names {
		name = strings.TrimSpace(name)
		if name == "" || len(name) > 60 {
			writeError(w, http.StatusBadRequest, "分组名称不能为空且不超过 60 个字符")
			return
		}
		if seen[name] {
			writeError(w, http.StatusBadRequest, "分组名称重复")
			return
		}
		seen[name] = true
		req.Names[i] = name
	}
	if err := s.db.ReplaceHelpDocGroupsOrder(r.Context(), req.Names); err != nil {
		writeHelpError(w, err)
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "help_doc_groups_reorder", "", strings.Join(req.Names, ","))
	groups, err := s.db.ListHelpDocGroups(r.Context())
	if err != nil {
		writeHelpError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

func (s *Server) handleCreateHelpDoc(w http.ResponseWriter, r *http.Request, u *models.User) {
	var in helpDocInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateHelpDocInput(&in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	doc := models.HelpDoc{
		Slug: in.Slug, Title: in.Title, GroupName: in.GroupName,
		Sort: in.Sort, Content: in.Content, Published: in.Published,
		UpdatedBy: u.ID, UpdatedByName: u.DisplayName,
	}
	if doc.UpdatedByName == "" {
		doc.UpdatedByName = u.Username
	}
	if err := s.db.CreateHelpDoc(r.Context(), &doc); err != nil {
		writeHelpError(w, err)
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "help_doc_create", doc.Slug, doc.Title)
	writeJSON(w, http.StatusCreated, map[string]any{"doc": doc})
}

func (s *Server) handleUpdateHelpDoc(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var in helpDocInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateHelpDocInput(&in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	doc, err := s.db.GetHelpDocByID(r.Context(), id)
	if err != nil {
		writeHelpError(w, err)
		return
	}
	doc.Slug = in.Slug
	doc.Title = in.Title
	doc.GroupName = in.GroupName
	doc.Sort = in.Sort
	doc.Content = in.Content
	doc.Published = in.Published
	doc.UpdatedBy = u.ID
	doc.UpdatedByName = u.DisplayName
	if doc.UpdatedByName == "" {
		doc.UpdatedByName = u.Username
	}
	if err := s.db.UpdateHelpDoc(r.Context(), &doc); err != nil {
		writeHelpError(w, err)
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "help_doc_update", doc.Slug, doc.Title)
	writeJSON(w, http.StatusOK, map[string]any{"doc": doc})
}

func (s *Server) handleDeleteHelpDoc(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	doc, err := s.db.GetHelpDocByID(r.Context(), id)
	if err != nil {
		writeHelpError(w, err)
		return
	}
	if err := s.db.DeleteHelpDoc(r.Context(), id); err != nil {
		writeHelpError(w, err)
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "help_doc_delete", doc.Slug, doc.Title)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
