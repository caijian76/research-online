package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseOAuthUserInfo_Educoder(t *testing.T) {
	body := []byte(`{
		"sub": "1170676",
		"login": "pqyr82v69",
		"username": "pqyr82v69",
		"preferred_username": "pqyr82v69",
		"name": "蔡坚",
		"firstname": "",
		"lastname": "蔡坚",
		"given_name": "",
		"family_name": "蔡坚",
		"email": "jcai76@163.com",
		"mail": "jcai76@163.com",
		"phone": "15307310420"
	}`)
	info := parseOAuthUserInfo(body)
	if info.Username != "pqyr82v69" || info.DisplayName != "蔡坚" ||
		info.Email != "jcai76@163.com" || info.Phone != "15307310420" || info.ExternalID != "1170676" {
		t.Fatalf("unexpected oauth user info: %+v", info)
	}
	if got := oauthSanitizeUsername(info.Username, info.ExternalID); got != "pqyr82v69" {
		t.Fatalf("unexpected sanitized username: %s", got)
	}
}

func TestParseOAuthUserInfo_NestedData(t *testing.T) {
	body := []byte(`{"status":200,"data":{"login":"alice_01","name":"Alice","email":"a@example.com","phone":"13800000000","user_id":42}}`)
	info := parseOAuthUserInfo(body)
	if info.Username != "alice_01" || info.DisplayName != "Alice" || info.Email != "a@example.com" || info.Phone != "13800000000" || info.ExternalID != "42" {
		t.Fatalf("unexpected nested oauth user info: %+v", info)
	}
}

func TestOAuthSafeRedirect(t *testing.T) {
	for _, bad := range []string{"", "https://evil.example", "//evil.example", "/\\evil", "/a\r\nb"} {
		if got := oauthSafeRedirect(bad); got != "/" {
			t.Fatalf("unsafe redirect %q became %q", bad, got)
		}
	}
	if got := oauthSafeRedirect("/environments?x=1"); got != "/environments?x=1" {
		t.Fatalf("unexpected safe redirect: %q", got)
	}
}

func TestOAuthAutologinToken(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/auth/oauth/educoder/autologin", strings.NewReader(`{"token":"  body-token  "}`))
	if got := oauthAutologinToken(r); got != "body-token" {
		t.Fatalf("unexpected body token: %q", got)
	}
	r = httptest.NewRequest("POST", "/api/auth/oauth/educoder/autologin", nil)
	r.AddCookie(&http.Cookie{Name: "autologin_trustie", Value: "\"cookie-token\""})
	if got := oauthAutologinToken(r); got != "cookie-token" {
		t.Fatalf("unexpected cookie token: %q", got)
	}
	r = httptest.NewRequest("POST", "/api/auth/oauth/educoder/autologin", strings.NewReader(`{}`))
	if got := oauthAutologinToken(r); got != "" {
		t.Fatalf("expected empty token, got %q", got)
	}
}
