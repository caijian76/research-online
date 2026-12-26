package api

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"regexp"
	"strconv"

	"research-platform/backend/internal/auth"
	"research-platform/backend/internal/models"
)

const maxHelpImageBytes = 5 << 20

var helpAssetNameRe = regexp.MustCompile(`^[a-f0-9]{32}\.(png|jpg|webp|gif)$`)

func detectHelpImageType(data []byte) (string, string, bool) {
	switch {
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		return "image/png", ".png", true
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return "image/jpeg", ".jpg", true
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp", ".webp", true
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return "image/gif", ".gif", true
	}
	return "", "", false
}

func (s *Server) handleUploadHelpImage(w http.ResponseWriter, r *http.Request, u *models.User) {
	r.Body = http.MaxBytesReader(w, r.Body, maxHelpImageBytes+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "图片过大或表单格式错误（上限 5MB）")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "请选择图片文件")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxHelpImageBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "读取图片失败")
		return
	}
	if len(data) == 0 || len(data) > maxHelpImageBytes {
		writeError(w, http.StatusBadRequest, "图片大小不能超过 5MB")
		return
	}
	contentType, ext, ok := detectHelpImageType(data)
	if !ok {
		writeError(w, http.StatusBadRequest, "仅支持 PNG / JPEG / WebP / GIF 图片")
		return
	}
	sum := sha256.Sum256(data)
	sumHex := hex.EncodeToString(sum[:])
	asset := models.HelpAsset{
		Filename:       auth.RandomSuffix(32) + ext,
		ContentType:    contentType,
		SizeBytes:      int64(len(data)),
		UploadedBy:     u.ID,
		UploadedByName: u.DisplayName,
	}
	if asset.UploadedByName == "" {
		asset.UploadedByName = u.Username
	}
	reused, err := s.db.CreateOrReuseHelpAsset(r.Context(), &asset, sumHex, data)
	if err != nil {
		writeHelpError(w, err)
		return
	}
	if !reused {
		s.db.Audit(r.Context(), u.ID, u.Username, "help_image_upload", asset.Filename, "")
	}
	writeJSON(w, http.StatusCreated, map[string]any{"asset": asset, "url": "/api/help/assets/" + asset.Filename})
}

func (s *Server) handleListHelpImages(w http.ResponseWriter, r *http.Request, _ *models.User) {
	assets, err := s.db.ListHelpAssets(r.Context())
	if err != nil {
		writeHelpError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"assets": assets})
}

func (s *Server) handleDeleteHelpImage(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	asset, err := s.db.GetHelpAssetByID(r.Context(), id)
	if err != nil {
		writeHelpError(w, err)
		return
	}
	referenced, err := s.db.HelpAssetReferenced(r.Context(), asset.Filename)
	if err != nil {
		writeHelpError(w, err)
		return
	}
	if referenced {
		writeError(w, http.StatusConflict, "图片仍被帮助文档引用，不能删除")
		return
	}
	if err := s.db.DeleteHelpAsset(r.Context(), id); err != nil {
		writeHelpError(w, err)
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "help_image_delete", asset.Filename, "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleGetHelpAsset(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	if !helpAssetNameRe.MatchString(filename) {
		writeError(w, http.StatusNotFound, "图片不存在")
		return
	}
	asset, data, err := s.db.GetHelpAssetByFilename(r.Context(), filename)
	if err != nil {
		writeError(w, http.StatusNotFound, "图片不存在")
		return
	}
	w.Header().Set("Content-Type", asset.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
