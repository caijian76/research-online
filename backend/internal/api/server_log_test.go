package api

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLogMiddlewareSkipsHealthyHealthz(t *testing.T) {
	var buf bytes.Buffer
	oldOut := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(oldOut)

	handler := logMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/healthz" {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"ok": "1"})
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/healthz", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if buf.Len() != 0 {
		t.Fatalf("expected no log for healthy healthz, got %q", buf.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/environments", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if !strings.Contains(buf.String(), "GET /api/environments") {
		t.Fatalf("expected normal api request to be logged, got %q", buf.String())
	}
	buf.Reset()

	failing := logMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "error"})
	}))
	req = httptest.NewRequest(http.MethodGet, "/api/healthz", nil)
	failing.ServeHTTP(httptest.NewRecorder(), req)
	if !strings.Contains(buf.String(), "GET /api/healthz") {
		t.Fatalf("expected failed healthz to be logged, got %q", buf.String())
	}
}
