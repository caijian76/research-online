package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandleLogoutClearsProxyCookies(t *testing.T) {
	s := &Server{}
	body := `{"scopes":[
		{"env_id":78,"kind":"vnc"},
		{"env_id":78,"kind":"vnc"},
		{"env_id":78,"kind":"jupyter"},
		{"env_id":0,"kind":"vnc"},
		{"env_id":79,"kind":"bad"}
	]}`
	req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.handleLogout(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 3 {
		t.Fatalf("expected 3 cookies, got %d", len(cookies))
	}
	byPath := map[string]*http.Cookie{}
	for _, c := range cookies {
		if !c.HttpOnly {
			t.Fatal("expected HttpOnly cookie")
		}
		if c.MaxAge >= 0 {
			t.Fatalf("expected expired cookie, MaxAge=%d", c.MaxAge)
		}
		byPath[c.Path] = c
	}
	if c := byPath[proxySessionCookiePath]; c == nil || c.Name != proxySessionCookieName {
		t.Fatalf("missing clear cookie for session path %q", proxySessionCookiePath)
	}
	for _, want := range []string{"/api/environments/78/vnc", "/api/environments/78/jupyter"} {
		if c := byPath[want]; c == nil || c.Name != proxyCookieName {
			t.Fatalf("missing legacy clear cookie for path %q", want)
		}
	}
}

func TestHandleLogoutWithEmptyBodyClearsSessionCookie(t *testing.T) {
	s := &Server{}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	rec := httptest.NewRecorder()
	s.handleLogout(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != proxySessionCookieName || cookies[0].Path != proxySessionCookiePath {
		t.Fatalf("unexpected cookies: %+v", cookies)
	}
}

func TestHandleEnvProxyRejectsLegacyCookie(t *testing.T) {
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/environments/78/coder/", nil)
	req.SetPathValue("id", "78")
	req.AddCookie(&http.Cookie{Name: proxyCookieName, Value: "legacy-token"})
	rec := httptest.NewRecorder()
	s.handleEnvProxy("coder")(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for legacy cookie, got %d: %s", rec.Code, rec.Body.String())
	}
}
