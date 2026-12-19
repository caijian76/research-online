package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"research-platform/backend/internal/config"
	"research-platform/backend/internal/models"
)

func TestPlatformAdminCannotCreateCustomImage(t *testing.T) {
	s := &Server{cfg: config.Config{
		CustomImagesEnabled:   true,
		CustomImageRegistry:   "registry.example",
		CustomImageRepository: "registry.example/custom",
	}}
	req := httptest.NewRequest(http.MethodPost, "/api/custom-images", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	s.handleCreateCustomImage(rec, req, &models.User{ID: 1, Username: "admin", IsPlatformAdmin: true})

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestPlatformAdminCannotListImageSourceSnapshots(t *testing.T) {
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/custom-images/source-snapshots", nil)
	rec := httptest.NewRecorder()
	s.handleListImageSourceSnapshots(rec, req, &models.User{ID: 1, Username: "admin", IsPlatformAdmin: true})

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rec.Code, rec.Body.String())
	}
}
