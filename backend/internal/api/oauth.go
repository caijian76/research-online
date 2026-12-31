package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"research-platform/backend/internal/models"
)

const (
	oauthStateCookie     = "rp_oauth_state"
	oauthTicketCookie    = "rp_oauth_ticket"
	oauthAutologinCookie = "autologin_trustie"
	oauthCookiePath      = "/api/auth/oauth"
	oauthStateTTL        = 5 * time.Minute
	oauthTicketTTL       = 60 * time.Second
	oauthIconEducoder    = "data:image/svg+xml;base64,PHN2ZyB3aWR0aD0iMzMiIGhlaWdodD0iMjYiIHhtbG5zPSJodHRwOi8vd3d3LnczLm9yZy8yMDAwL3N2ZyI+PGcgZmlsbD0ibm9uZSIgZmlsbC1ydWxlPSJldmVub2RkIj48cGF0aCBkPSJtMjYuOTQyIDIyLjYxOSAzLjk3NS0xLjc0IDEuMzI1LTkuMTM1Yy0uNjY3LTIuMDA0LTEuMjU2LTMuNDU0LTEuNzY3LTQuMzUtLjUxMS0uODk1LTEuMjQ3LTEuNzY1LTIuMjA4LTIuNjFMNC40MTcgNC4zNS44ODMgMTQuMzU0bDMuNTM0IDYuNTI1IDcuMDY2IDEuMzA1IDE1LjQ1OS40MzVaIiBmaWxsPSIjRkZGIi8+PHBhdGggZD0iTTExLjE0IDBjLTEuMDMuNTA1LTEuODkgMS42OS0xLjcxIDIuNzA1aDEyLjQ4NWM1LjkgMCA5LjY5IDEuNjc2IDEwLjY5IDcuMzc1LjIzLjk0LjM4IDEuOTk4LjM5IDIuOTE4IDAgLjE2OC4wMDUuMzMyIDAgLjUgMCAuMTM1LjAwNS4yNy4wMDUuNDA1QzMzIDIyLjM4IDI3Ljc0IDI2IDIxLjg2NSAyNmMuOTctLjQzOCAxLjc4LTEuNDA2IDEuNzEtMi43MUgxMS4xNGMtNC44OSAwLTkuNTk1LTIuMjY4LTEwLjc4NS03LjU5Mi0uMTk1LS44NzEtLjM1LTEuNzc2LS4zNS0yLjcgMC0uMDk3IDAtLjE4OC4wMDUtLjI4NC0uMDA1LS4yMDctLjAxLS40MS0uMDEtLjYyMUMuMDA1IDMuNjIgNS4yNjUgMCAxMS4xNCAwWm0xNi40MSAxMi40N2gtMS44MnYuMDY4bC0uMDAzLjFjLS4wMzMuODktLjEzIDEuNzgtLjI5MiAyLjY1Ni0uMjU4IDEuNDA4LS43OTYgMy4zODYtMS45MDQgNC44NjZsLS4wMzQuMDQ1LS4wODMuMTA4aDIuMTE1bC4wMjQtLjAyNWMuMDI4LS4wMy40NDItLjU2LjktMS43NjkuMTkyLS41MDMuNDAzLTEuMTc3LjU5LTIuMDI4bDEuNDU2IDMuODAyaDIuMDI2bC0yLjA3LTQuOTVoLTEuMTlsLjAxLS4wNmMuMTI0LS43NzcuMjIyLTEuNjY2LjI3MS0yLjY2NWwuMDA0LS4wNzV2LS4wNzNabS0xMy45OTMgMy44MzRoLTIuMTM0bDEuODIyIDQuMDA5aDIuMzM3bC0yLjAyNS00LjAxWm0xMC43NzYtMi44NjdoLTcuNDJ2MS43NDVoNC43N3YyLjk0Yy0uMDA2LjI0LS4xNjUuNDQ4LS4zNDkuNDU2SDE4Ljc2N3YtLjc5MmgyLjI1MnYtMS42OGgtMy44OHY0LjIwMmg1LjM4MWMuNDg5LS4wMS44ODUtLjQ1Ni44OTgtMS4wMTNWMTUuMmguOTE1di0xLjc2NFptLTExLjk2LTcuNzVoLTEuOTE2bC4wMDMuMTQ0Yy4wODcgNC43MTctLjM3OSA2LjQzLS4zNzkgNi40M2E2LjI4NCA2LjI4NCAwIDAgMS0uMjk3IDEuMTk0SDIuNDc1bC4wMSAxLjcwOGg2LjUxMmwtLjA0OC4wODNjLTEuNTc5IDIuNzE2LTQuMTc4IDUuMDE1LTQuMjMgNS4wNnYuMDAyaDIuNDhsLjA2NS0uMDU3YzIuMTI0LTEuODY1IDMuNjE0LTQuNjcyIDMuNjE0LTQuNjcyLjA4LS4xMzIuMTU5LS4yNzQuMjI4LS40MTZoNC45ODFsLS4wMS0xLjcwOEgxMS43MWwuMDI1LS4wOTljLjgyOC0zLjI4NC42MzktNy42NjguNjM5LTcuNjY4Wm0xMS45NiAwaC03LjQydjEuNzQ1aDQuNzd2Mi45NDVjLS4wMDYuMjQtLjE2NS40NDgtLjM0OS40NTZIMTguNzY3di0uNzk3aDIuMjUydi0xLjY4aC0zLjg4djQuMTk3aDUuMzgxYy40ODktLjAxLjg4NS0uNDUuODk4LTEuMDAzVjcuNDQ3aC45MTV2LTEuNzZabTIuNCAwaC0xLjcyNnYuMjQ1bC4wMDIuMDUyYTcuMzA0IDcuMzA0IDAgMCAxLS43OTUgMy40OTlsLS4wMjMuMDQ1LS4wMy4wNTQtLjA1NCAyLjYuMzc5LS4yNi4wMTYtLjAxYy40NDctLjMwNC45LS45ODkgMS4zNjYtMi4wNDIuMjM2LS41NDIuNDExLTEuMDQyLjQ5Ny0xLjNsLjAwNC0uMDE0aDEuODhsLS4wMS4wNTJjLS4xOC45MzItLjM3NyAxLjY1Mi0uNzQ4IDIuMzcxLS4yNTIuNDgxLS40MjMuNzI2LS41MTIuNzMzaC0uMDA1IDEuNzMxbC4wMTItLjAwOWMuMTU0LS4xMjUuMzEyLS4zNjYuNDc1LS43MjQuMjUxLS41NDIuNzc3LTIuODgzLjg3LTMuMzE3LjA5NC0uNDM1LjAzNS0uNjc1LS4zNDgtLjctLjI1NC0uMDE0LTEuMjgzLS4wMjgtMy4wODgtLjA0M2gtLjA1NWwuMTYyLTEuMjMxWk00LjU1NSA5LjUzbC0uMTQ5IDEuODMgNC4wNC42NDIuMjg4LTEuODE2LTQuMTgtLjY1NlptLjEwOS0zLjM5Ny0uMTQ5IDEuODMgNC4wNC42NDIuMjg4LTEuODIxLTQuMTgtLjY1MVoiIGZpbGw9IiNFMDIwMjAiIGZpbGwtcnVsZT0ibm9uemVybyIvPjwvZz48L3N2Zz4="
)

type oauthProviderInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Icon     string `json:"icon"`
	StartURL string `json:"start_url"`
}

type oauthSignedPayload struct {
	State    string `json:"state,omitempty"`
	Redirect string `json:"redirect,omitempty"`
	Token    string `json:"token,omitempty"`
	Exp      int64  `json:"exp"`
}

func (s *Server) oauthEducoderEnabled() bool {
	return s.cfg.OAuthEducoderEnabled &&
		strings.TrimSpace(s.cfg.OAuthEducoderClientID) != "" &&
		strings.TrimSpace(s.cfg.OAuthEducoderClientSecret) != ""
}

func oauthRedirectURI(cfgOAuth string, r *http.Request) string {
	if strings.TrimSpace(cfgOAuth) != "" {
		return strings.TrimSpace(cfgOAuth)
	}
	scheme := "http"
	if secureCookieRequest(r) || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/api/auth/oauth/educoder/callback"
}

func oauthSafeRedirect(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.ContainsAny(raw, "\\\r\n") {
		return "/"
	}
	return raw
}

func (s *Server) oauthSign(v oauthSignedPayload) string {
	data, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	encoded := base64.RawURLEncoding.EncodeToString(data)
	mac := hmac.New(sha256.New, []byte(s.cfg.JWTSecret+":oauth"))
	_, _ = mac.Write([]byte(encoded))
	return encoded + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) oauthVerify(raw string) (oauthSignedPayload, error) {
	var v oauthSignedPayload
	parts := strings.Split(raw, ".")
	if len(parts) != 2 {
		return v, errors.New("invalid signature format")
	}
	mac := hmac.New(sha256.New, []byte(s.cfg.JWTSecret+":oauth"))
	_, _ = mac.Write([]byte(parts[0]))
	want := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(want)) {
		return v, errors.New("invalid signature")
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return v, err
	}
	if v.Exp <= time.Now().Unix() {
		return v, errors.New("expired")
	}
	return v, nil
}

func oauthRandomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

func oauthSetCookie(w http.ResponseWriter, r *http.Request, name, value string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     oauthCookiePath,
		MaxAge:   int(ttl.Seconds()),
		Expires:  time.Now().Add(ttl),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secureCookieRequest(r),
	})
}

func oauthClearCookie(w http.ResponseWriter, r *http.Request, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     oauthCookiePath,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secureCookieRequest(r),
	})
}

func oauthRedirectError(w http.ResponseWriter, r *http.Request, msg string) {
	http.Redirect(w, r, "/login?oauth_error="+url.QueryEscape(msg), http.StatusFound)
}

func (s *Server) handleOAuthProviders(w http.ResponseWriter, r *http.Request) {
	providers := []oauthProviderInfo{}
	if s.oauthEducoderEnabled() {
		providers = append(providers, oauthProviderInfo{
			ID:       "educoder",
			Name:     "头歌平台",
			Icon:     oauthIconEducoder,
			StartURL: "/api/auth/oauth/educoder/start",
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": providers})
}

func (s *Server) handleOAuthEducoderStart(w http.ResponseWriter, r *http.Request) {
	if !s.oauthEducoderEnabled() {
		oauthRedirectError(w, r, "头歌平台 OAuth 登录未启用")
		return
	}
	state := oauthRandomHex(16)
	if state == "" {
		oauthRedirectError(w, r, "生成授权状态失败，请重试")
		return
	}
	redirect := oauthSafeRedirect(r.URL.Query().Get("redirect"))
	signed := s.oauthSign(oauthSignedPayload{
		State:    state,
		Redirect: redirect,
		Exp:      time.Now().Add(oauthStateTTL).Unix(),
	})
	if signed == "" {
		oauthRedirectError(w, r, "生成授权状态失败，请重试")
		return
	}
	oauthSetCookie(w, r, oauthStateCookie, signed, oauthStateTTL)
	params := url.Values{}
	params.Set("client_id", s.cfg.OAuthEducoderClientID)
	params.Set("response_type", "code")
	params.Set("redirect_uri", oauthRedirectURI(s.cfg.OAuthEducoderRedirectURI, r))
	if s.cfg.OAuthEducoderScope != "" {
		params.Set("scope", s.cfg.OAuthEducoderScope)
	}
	params.Set("state", state)
	http.Redirect(w, r, s.cfg.OAuthEducoderAuthURL+"?"+params.Encode(), http.StatusFound)
}

type oauthUserInfo struct {
	Username    string
	DisplayName string
	Email       string
	Phone       string
	ExternalID  string
}

func oauthString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch x := v.(type) {
			case string:
				if s := strings.TrimSpace(x); s != "" {
					return s
				}
			case float64:
				return strings.TrimSpace(fmt.Sprintf("%.0f", x))
			case json.Number:
				return strings.TrimSpace(x.String())
			}
		}
	}
	return ""
}

func parseOAuthUserInfo(body []byte) oauthUserInfo {
	var root map[string]any
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return oauthUserInfo{}
	}
	data := root
	if nested, ok := root["data"].(map[string]any); ok {
		data = nested
	}
	return oauthUserInfo{
		Username:    oauthString(data, "login", "username", "preferred_username", "user_name"),
		DisplayName: oauthString(data, "name", "display_name", "nickname", "real_name"),
		Email:       oauthString(data, "email", "mail"),
		Phone:       oauthString(data, "phone", "mobile", "mobile_phone"),
		ExternalID:  oauthString(data, "sub", "user_id", "resource_owner_id", "id", "uid"),
	}
}

func oauthSanitizeUsername(raw, externalID string) string {
	base := strings.TrimSpace(raw)
	if base == "" && externalID != "" {
		base = "edu_" + externalID
	}
	var b strings.Builder
	for _, c := range strings.ToLower(base) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '.' || c == '-' {
			b.WriteRune(c)
		} else {
			b.WriteByte('_')
		}
	}
	s := strings.Trim(b.String(), "_.-")
	if len(s) > 28 {
		s = strings.TrimRight(s[:28], "_.-")
	}
	if len(s) < 3 {
		digest := sha256.Sum256([]byte(raw + "|" + externalID))
		s = "edu_" + hex.EncodeToString(digest[:])[:12]
	}
	if !validUsername(s) {
		digest := sha256.Sum256([]byte(raw + "|" + externalID))
		s = "edu_" + hex.EncodeToString(digest[:])[:12]
	}
	return s
}

func (s *Server) oauthHTTPClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second}
}

func logOAuthError(step string, err error) {
	log.Printf("oauth %s: %v", step, err)
}

func (s *Server) exchangeOAuthCode(r *http.Request, code, redirectURI string) (string, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", s.cfg.OAuthEducoderClientID)
	form.Set("client_secret", s.cfg.OAuthEducoderClientSecret)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, s.cfg.OAuthEducoderTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := s.oauthHTTPClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("token endpoint returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("token endpoint returned no access_token (%s)", out.Error)
	}
	return out.AccessToken, nil
}

func (s *Server) fetchOAuthUser(r *http.Request, accessToken string) (oauthUserInfo, error) {
	endpoint := s.cfg.OAuthEducoderUserinfoURL
	sep := "?"
	if strings.Contains(endpoint, "?") {
		sep = "&"
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint+sep+"access_token="+url.QueryEscape(accessToken), nil)
	if err != nil {
		return oauthUserInfo{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := s.oauthHTTPClient().Do(req)
	if err == nil {
		defer resp.Body.Close()
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if readErr == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
			info := parseOAuthUserInfo(body)
			if info.Username != "" || info.ExternalID != "" {
				var probe map[string]any
				_ = json.Unmarshal(body, &probe)
				keys := make([]string, 0, len(probe))
				for k := range probe {
					keys = append(keys, k)
				}
				log.Printf("oauth userinfo fields: %v", keys)
				return info, nil
			}
		}
	}
	// Fallback: Doorkeeper token info endpoint (Bearer token).
	tokenInfoURL := strings.TrimSuffix(strings.TrimSuffix(s.cfg.OAuthEducoderTokenURL, "/token"), "/") + "/token/info"
	req2, err := http.NewRequestWithContext(r.Context(), http.MethodGet, tokenInfoURL, nil)
	if err != nil {
		return oauthUserInfo{}, err
	}
	req2.Header.Set("Accept", "application/json")
	req2.Header.Set("Authorization", "Bearer "+accessToken)
	resp2, err := s.oauthHTTPClient().Do(req2)
	if err != nil {
		return oauthUserInfo{}, err
	}
	defer resp2.Body.Close()
	body2, err := io.ReadAll(io.LimitReader(resp2.Body, 1<<20))
	if err != nil {
		return oauthUserInfo{}, err
	}
	if resp2.StatusCode < 200 || resp2.StatusCode >= 300 {
		return oauthUserInfo{}, fmt.Errorf("userinfo failed (%d)", resp2.StatusCode)
	}
	info := parseOAuthUserInfo(body2)
	if info.Username == "" && info.ExternalID == "" {
		return oauthUserInfo{}, errors.New("userinfo contains no identity")
	}
	return info, nil
}

func (s *Server) oauthResolveUser(r *http.Request, info oauthUserInfo) (*models.User, string) {
	username := oauthSanitizeUsername(info.Username, info.ExternalID)
	user, err := s.db.GetUserByUsername(r.Context(), username)
	if err != nil || user == nil {
		if info.ExternalID != "" {
			if bySub, subErr := s.db.GetUserByOAuthSub(r.Context(), info.ExternalID); subErr == nil && bySub != nil {
				user = bySub
				if user.Username != username {
					if renameErr := s.db.RenameOAuthUser(r.Context(), user.ID, username, info.DisplayName, info.Email, info.Phone, info.ExternalID); renameErr != nil {
						logOAuthError("oauth rename user", renameErr)
						if syncErr := s.db.UpdateOAuthProfile(r.Context(), user.ID, info.DisplayName, info.Email, info.Phone, info.ExternalID); syncErr != nil {
							logOAuthError("oauth sync profile", syncErr)
						}
					} else {
						user.Username = username
					}
				} else if syncErr := s.db.UpdateOAuthProfile(r.Context(), user.ID, info.DisplayName, info.Email, info.Phone, info.ExternalID); syncErr != nil {
					logOAuthError("oauth sync profile", syncErr)
				}
			}
		}
	}
	if user == nil {
		if !s.cfg.OAuthEducoderAutoCreate {
			return nil, "该头歌账号尚未在平台注册，请联系管理员"
		}
		randomPassword := oauthRandomHex(24)
		if randomPassword == "" {
			return nil, "创建用户失败，请稍后重试"
		}
		displayName := info.DisplayName
		if displayName == "" {
			displayName = info.Username
		}
		if displayName == "" {
			displayName = username
		}
		user, err = s.db.ReserveCreateUser(r.Context(), username, randomPassword, displayName, info.Email, info.Phone, info.ExternalID, false, 0, 0, 0)
		if err != nil {
			logOAuthError("oauth create user", err)
			return nil, "创建平台账号失败，请稍后重试"
		}
		s.db.Audit(r.Context(), user.ID, user.Username, "oauth_register", "educoder", info.ExternalID)
	} else if err := s.db.UpdateOAuthProfile(r.Context(), user.ID, info.DisplayName, info.Email, info.Phone, info.ExternalID); err != nil {
		logOAuthError("oauth sync profile", err)
	}
	if user.Disabled {
		return nil, "账号已被禁用，请联系平台管理员"
	}
	return user, ""
}

func (s *Server) oauthIssueToken(r *http.Request, user *models.User, target, detail string) (string, error) {
	token, err := s.auth.Token(user.ID, user.Username)
	if err != nil {
		return "", err
	}
	s.db.Audit(r.Context(), user.ID, user.Username, "oauth_login", target, detail)
	return token, nil
}

func oauthAutologinToken(r *http.Request) string {
	if r.Body != nil {
		var body struct {
			Token string `json:"token"`
		}
		dec := json.NewDecoder(io.LimitReader(r.Body, 1<<16))
		if err := dec.Decode(&body); err == nil {
			if token := strings.Trim(strings.TrimSpace(body.Token), "\""); token != "" {
				return token
			}
		}
	}
	if c, err := r.Cookie(oauthAutologinCookie); err == nil {
		return strings.Trim(strings.TrimSpace(c.Value), "\"")
	}
	return ""
}

func (s *Server) fetchOAuthSessionUser(r *http.Request, token string) (oauthUserInfo, error) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, s.cfg.OAuthEducoderSessionUserinfoURL, nil)
	if err != nil {
		return oauthUserInfo{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cookie", (&http.Cookie{Name: oauthAutologinCookie, Value: token}).String())
	resp, err := s.oauthHTTPClient().Do(req)
	if err != nil {
		return oauthUserInfo{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return oauthUserInfo{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return oauthUserInfo{}, fmt.Errorf("session userinfo failed (%d)", resp.StatusCode)
	}
	var root map[string]any
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return oauthUserInfo{}, err
	}
	data := root
	if nested, ok := root["data"].(map[string]any); ok {
		data = nested
	}
	if oauthString(data, "login") == "" {
		return oauthUserInfo{}, errors.New("autologin cookie is not associated with a logged-in user")
	}
	info := parseOAuthUserInfo(body)
	if info.Username == "" && info.ExternalID == "" {
		return oauthUserInfo{}, errors.New("session userinfo contains no identity")
	}
	return info, nil
}

func (s *Server) handleOAuthEducoderAutologin(w http.ResponseWriter, r *http.Request) {
	if !s.oauthEducoderEnabled() {
		writeError(w, http.StatusUnauthorized, "头歌平台 OAuth 登录未启用")
		return
	}
	token := oauthAutologinToken(r)
	if token == "" {
		writeError(w, http.StatusUnauthorized, "未检测到自动登录凭据")
		return
	}
	info, err := s.fetchOAuthSessionUser(r, token)
	if err != nil {
		logOAuthError("oauth autologin userinfo", err)
		writeError(w, http.StatusUnauthorized, "自动登录凭据无效或已过期")
		return
	}
	user, msg := s.oauthResolveUser(r, info)
	if user == nil {
		writeError(w, http.StatusForbidden, msg)
		return
	}
	platformToken, err := s.oauthIssueToken(r, user, "educoder_autologin", "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "签发登录令牌失败，请稍后重试")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": platformToken, "user": *user})
}

func (s *Server) handleOAuthEducoderCallback(w http.ResponseWriter, r *http.Request) {
	if !s.oauthEducoderEnabled() {
		oauthRedirectError(w, r, "头歌平台 OAuth 登录未启用")
		return
	}
	cookie, err := r.Cookie(oauthStateCookie)
	if err != nil {
		oauthRedirectError(w, r, "授权状态已失效，请重新发起登录")
		return
	}
	state, err := s.oauthVerify(cookie.Value)
	if err != nil || state.State == "" || !hmac.Equal([]byte(state.State), []byte(r.URL.Query().Get("state"))) {
		oauthClearCookie(w, r, oauthStateCookie)
		oauthRedirectError(w, r, "授权状态校验失败，请重新发起登录")
		return
	}
	oauthClearCookie(w, r, oauthStateCookie)
	if oauthErr := r.URL.Query().Get("error"); oauthErr != "" {
		oauthRedirectError(w, r, "头歌平台授权失败："+oauthErr)
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		oauthRedirectError(w, r, "未获取到授权码，请重新发起登录")
		return
	}
	redirectURI := oauthRedirectURI(s.cfg.OAuthEducoderRedirectURI, r)
	accessToken, err := s.exchangeOAuthCode(r, code, redirectURI)
	if err != nil {
		logOAuthError("oauth code exchange", err)
		oauthRedirectError(w, r, "向头歌平台换取令牌失败，请稍后重试")
		return
	}
	info, err := s.fetchOAuthUser(r, accessToken)
	if err != nil {
		logOAuthError("oauth userinfo", err)
		oauthRedirectError(w, r, "获取头歌平台用户信息失败，请确认应用已获授权")
		return
	}
	user, msg := s.oauthResolveUser(r, info)
	if user == nil {
		oauthRedirectError(w, r, msg)
		return
	}
	token, err := s.oauthIssueToken(r, user, "educoder", "")
	if err != nil {
		oauthRedirectError(w, r, "签发登录令牌失败，请稍后重试")
		return
	}
	ticket := s.oauthSign(oauthSignedPayload{
		Token: token,
		Exp:   time.Now().Add(oauthTicketTTL).Unix(),
	})
	if ticket == "" {
		oauthRedirectError(w, r, "完成登录失败，请重试")
		return
	}
	oauthSetCookie(w, r, oauthTicketCookie, ticket, oauthTicketTTL)
	query := url.Values{}
	query.Set("oauth_callback", "1")
	query.Set("redirect", oauthSafeRedirect(state.Redirect))
	http.Redirect(w, r, "/login?"+query.Encode(), http.StatusFound)
}

func (s *Server) handleOAuthExchange(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(oauthTicketCookie)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "登录凭据已失效，请重新通过头歌平台登录")
		return
	}
	ticket, err := s.oauthVerify(cookie.Value)
	if err != nil || ticket.Token == "" {
		oauthClearCookie(w, r, oauthTicketCookie)
		writeError(w, http.StatusUnauthorized, "登录凭据已失效，请重新通过头歌平台登录")
		return
	}
	oauthClearCookie(w, r, oauthTicketCookie)
	claims, err := s.auth.Parse(ticket.Token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "登录凭据无效")
		return
	}
	user, err := s.db.GetUserByID(r.Context(), claims.UserID)
	if err != nil || user == nil || user.Disabled {
		writeError(w, http.StatusUnauthorized, "账号不可用")
		return
	}
	var u models.User = *user
	writeJSON(w, http.StatusOK, map[string]any{"token": ticket.Token, "user": u})
}
