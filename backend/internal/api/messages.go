package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"research-platform/backend/internal/db"
	"research-platform/backend/internal/models"
)

const (
	maxMessageTitleLen   = 100
	maxMessageContentLen = 2000
	maxMessageLinkLen    = 200
	maxMessageRecipients = 500
)

var messageCategories = map[string]bool{
	"notice":   true,
	"request":  true,
	"approval": true,
	"system":   true,
}

func validateMessageFields(title, content, link, category string) (string, string, string, string, error) {
	title = strings.TrimSpace(title)
	content = strings.TrimSpace(content)
	link = strings.TrimSpace(link)
	category = strings.TrimSpace(category)
	if category == "" {
		category = "notice"
	}
	if !messageCategories[category] {
		return "", "", "", "", errors.New("无效的消息类别")
	}
	if title == "" || utf8.RuneCountInString(title) > maxMessageTitleLen {
		return "", "", "", "", fmt.Errorf("消息标题不能为空且不超过 %d 字", maxMessageTitleLen)
	}
	if utf8.RuneCountInString(content) > maxMessageContentLen {
		return "", "", "", "", fmt.Errorf("消息内容不超过 %d 字", maxMessageContentLen)
	}
	if link != "" && (utf8.RuneCountInString(link) > maxMessageLinkLen ||
		(!strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "https://"))) {
		return "", "", "", "", errors.New("消息链接需为站内路径或 https 地址")
	}
	return title, content, link, category, nil
}

func writeMessageError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeError(w, http.StatusNotFound, "消息或申请不存在")
	case errors.Is(err, db.ErrConflict):
		writeError(w, http.StatusConflict, "该申请已处理，不能重复审批")
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request, u *models.User) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		var parsed int
		if _, err := fmt.Sscanf(v, "%d", &parsed); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	messages, unread, err := s.db.ListMessages(r.Context(), u.ID, limit)
	if err != nil {
		writeMessageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"messages":     messages,
		"unread_count": unread,
	})
}

func (s *Server) handleReadMessage(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.db.MarkMessageRead(r.Context(), u.ID, id); err != nil {
		writeMessageError(w, err)
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "message_read", fmt.Sprintf("%d", id), "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleDeleteMessage(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.db.DeleteMessage(r.Context(), u.ID, id); err != nil {
		writeMessageError(w, err)
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "message_delete", fmt.Sprintf("%d", id), "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleClearMessages(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req struct {
		OnlyRead *bool `json:"only_read"`
	}
	_ = decodeJSON(r, &req)
	onlyRead := true
	if req.OnlyRead != nil {
		onlyRead = *req.OnlyRead
	}
	n, err := s.db.ClearMessages(r.Context(), u.ID, onlyRead)
	if err != nil {
		writeMessageError(w, err)
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "message_clear", "", fmt.Sprintf("deleted=%d,only_read=%t", n, onlyRead))
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}

func (s *Server) handleSendAdminMessage(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req struct {
		Recipients json.RawMessage `json:"recipient_ids"`
		Title      string          `json:"title"`
		Content    string          `json:"content"`
		Category   string          `json:"category"`
		Link       string          `json:"link"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	title, content, link, category, err := validateMessageFields(req.Title, req.Content, req.Link, req.Category)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	activeIDs, err := s.db.ListActiveUserIDs(r.Context(), false)
	if err != nil {
		writeMessageError(w, err)
		return
	}
	active := make(map[int64]bool, len(activeIDs))
	for _, id := range activeIDs {
		active[id] = true
	}
	var recipients []int64
	raw := strings.TrimSpace(string(req.Recipients))
	if raw == `"all"` {
		recipients = activeIDs
	} else {
		var ids []int64
		if err := json.Unmarshal(req.Recipients, &ids); err != nil {
			writeError(w, http.StatusBadRequest, "recipient_ids 需为用户 ID 数组或 \"all\"")
			return
		}
		if len(ids) > maxMessageRecipients {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("单次最多发送给 %d 人", maxMessageRecipients))
			return
		}
		seen := map[int64]bool{}
		for _, id := range ids {
			if !active[id] || seen[id] {
				continue
			}
			seen[id] = true
			recipients = append(recipients, id)
		}
	}
	if len(recipients) == 0 {
		writeError(w, http.StatusBadRequest, "没有有效的收件人")
		return
	}
	senderName := u.DisplayName
	if senderName == "" {
		senderName = u.Username
	}
	batch, err := s.db.SendMessage(r.Context(), &models.MessageBatch{
		SenderID:   u.ID,
		SenderName: senderName,
		Category:   category,
		Title:      title,
		Content:    content,
		Link:       link,
	}, recipients)
	if err != nil {
		writeMessageError(w, err)
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "message_send", fmt.Sprintf("batch=%d", batch.ID),
		fmt.Sprintf("recipients=%d,title=%s", batch.RecipientCount, title))
	writeJSON(w, http.StatusOK, map[string]any{"batch": batch, "sent": batch.RecipientCount})
}

func (s *Server) handleListSentMessages(w http.ResponseWriter, r *http.Request, u *models.User) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		var parsed int
		if _, err := fmt.Sscanf(v, "%d", &parsed); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	batches, err := s.db.ListSentBatches(r.Context(), u.ID, limit)
	if err != nil {
		writeMessageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batches": batches})
}

func (s *Server) handleCreateResourceRequest(w http.ResponseWriter, r *http.Request, u *models.User) {
	var req struct {
		CPUMilli  int64  `json:"cpu_milli"`
		MemMi     int64  `json:"mem_mi"`
		StorageGi int64  `json:"storage_gi"`
		GPUGi     int64  `json:"gpu_gib"`
		Reason    string `json:"reason"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.CPUMilli < 0 || req.MemMi < 0 || req.StorageGi < 0 || req.GPUGi < 0 ||
		req.CPUMilli > 32*1000 || req.MemMi > 64*1024 || req.StorageGi > 200 || req.GPUGi > 32 {
		writeError(w, http.StatusBadRequest, "申请资源超出允许范围：CPU 0-32 核、内存 0-64 GiB、存储 0-200 GiB、GPU 0-32 GiB")
		return
	}
	if req.CPUMilli == 0 && req.MemMi == 0 && req.StorageGi == 0 && req.GPUGi == 0 {
		writeError(w, http.StatusBadRequest, "请至少申请一项资源")
		return
	}
	if req.Reason == "" || utf8.RuneCountInString(req.Reason) > 1000 {
		writeError(w, http.StatusBadRequest, "申请说明不能为空且不超过 1000 字")
		return
	}
	item := &models.ResourceRequest{
		UserID:    u.ID,
		CPUMilli:  req.CPUMilli,
		MemMi:     req.MemMi,
		StorageGi: req.StorageGi,
		GPUGi:     req.GPUGi,
		Reason:    req.Reason,
	}
	if err := s.db.CreateResourceRequest(r.Context(), item); err != nil {
		writeMessageError(w, err)
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "resource_request_create", fmt.Sprintf("%d", item.ID), req.Reason)

	admins, err := s.db.ListActiveUserIDs(r.Context(), true)
	if err != nil {
		writeMessageError(w, err)
		return
	}
	if len(admins) > 0 {
		applicant := u.DisplayName
		if applicant == "" {
			applicant = u.Username
		}
		content := fmt.Sprintf("申请人：%s（%s）\n申请资源：CPU %s 核、内存 %s GiB、存储 %d GiB、GPU %d GiB\n申请说明：%s",
			applicant, u.Username, formatMilliCPU(req.CPUMilli), formatMemGi(req.MemMi), req.StorageGi, req.GPUGi, req.Reason)
		_, _ = s.db.SendMessage(r.Context(), &models.MessageBatch{
			SenderID:   u.ID,
			SenderName: applicant,
			Category:   "request",
			Title:      "收到新的资源申请",
			Content:    content,
			Link:       "/messages?tab=requests",
		}, admins)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"request": item})
}

func (s *Server) handleListResourceRequests(w http.ResponseWriter, r *http.Request, u *models.User) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status != "" && status != "pending" && status != "approved" && status != "rejected" {
		writeError(w, http.StatusBadRequest, "无效的申请状态")
		return
	}
	list, err := s.db.ListResourceRequests(r.Context(), u.ID, status)
	if err != nil {
		writeMessageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": list})
}

func (s *Server) handleAdminListResourceRequests(w http.ResponseWriter, r *http.Request, _ *models.User) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status != "" && status != "pending" && status != "approved" && status != "rejected" {
		writeError(w, http.StatusBadRequest, "无效的申请状态")
		return
	}
	list, err := s.db.ListResourceRequests(r.Context(), 0, status)
	if err != nil {
		writeMessageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": list})
}

func (s *Server) handleReviewResourceRequest(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		Status     string `json:"status"`
		ReviewNote string `json:"review_note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Status = strings.TrimSpace(req.Status)
	req.ReviewNote = strings.TrimSpace(req.ReviewNote)
	if req.Status != "approved" && req.Status != "rejected" {
		writeError(w, http.StatusBadRequest, "审批结果必须为 approved 或 rejected")
		return
	}
	if utf8.RuneCountInString(req.ReviewNote) > 1000 {
		writeError(w, http.StatusBadRequest, "审批备注不超过 1000 字")
		return
	}
	reviewer := u.DisplayName
	if reviewer == "" {
		reviewer = u.Username
	}
	item, err := s.db.ReviewResourceRequest(r.Context(), id, u.ID, reviewer, req.Status, req.ReviewNote)
	if err != nil {
		writeMessageError(w, err)
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "resource_request_review", fmt.Sprintf("%d", id),
		fmt.Sprintf("status=%s", req.Status))

	title := "资源申请已通过"
	if req.Status == "rejected" {
		title = "资源申请已驳回"
	}
	content := fmt.Sprintf("申请单 #%d 的审批结果：%s。\n审批人：%s", item.ID, title, reviewer)
	if req.ReviewNote != "" {
		content += "\n备注：" + req.ReviewNote
	}
	if req.Status == "approved" {
		content += "\n\n提示：请管理员在「用户管理」中手动调整您的资源配额后生效。"
	}
	_, _ = s.db.SendMessage(r.Context(), &models.MessageBatch{
		SenderID:   u.ID,
		SenderName: reviewer,
		Category:   "approval",
		Title:      title,
		Content:    content,
		Link:       "/messages?tab=requests",
	}, []int64{item.UserID})
	writeJSON(w, http.StatusOK, map[string]any{"request": item})
}

func formatMilliCPU(m int64) string {
	if m%1000 == 0 {
		return fmt.Sprintf("%d", m/1000)
	}
	return fmt.Sprintf("%.2f", float64(m)/1000)
}

func formatMemGi(m int64) string {
	if m%1024 == 0 {
		return fmt.Sprintf("%d", m/1024)
	}
	return fmt.Sprintf("%.1f", float64(m)/1024)
}
