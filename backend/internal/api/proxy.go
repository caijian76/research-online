package api

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"research-platform/backend/internal/kube"
	"research-platform/backend/internal/models"
)

const (
	proxyCookieName        = "rp_proxy" // legacy scoped cookie, only cleared on logout
	proxySessionCookieName = "rp_proxy_session"
	proxySessionCookiePath = "/api/environments"
)

func secureCookieRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// handleProxySession issues a short-lived cookie that authorizes the internal
// reverse proxy for one environment service. The browser first calls this with
// its normal bearer token, then opens the relative proxy URL.
func (s *Server) handleProxySession(w http.ResponseWriter, r *http.Request, u *models.User) {
	id, err := pathID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	kind := r.PathValue("kind")
	env, err := s.db.GetEnvironment(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "环境不存在")
		return
	}
	if !s.envAccess(r, u, env) {
		writeError(w, http.StatusForbidden, "无权访问该环境")
		return
	}
	if env.Status != "running" {
		writeError(w, http.StatusConflict, "环境未运行")
		return
	}
	switch kind {
	case "vnc":
		if !env.Graphical {
			writeError(w, http.StatusBadRequest, "该环境未开启图形界面")
			return
		}
	case "coder":
		if !env.CoderEnabled {
			writeError(w, http.StatusBadRequest, "该环境未开启 Coder Server")
			return
		}
	case "jupyter":
		if !env.JupyterEnabled {
			writeError(w, http.StatusBadRequest, "该环境未开启 Jupyter")
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "不支持的服务")
		return
	}
	ttl := 12 * time.Hour
	token, err := s.auth.ProxySessionToken(u.ID, ttl)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "创建代理会话失败")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     proxySessionCookieName,
		Value:    token,
		Path:     proxySessionCookiePath,
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secureCookieRequest(r),
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleEnvProxy forwards one of the environment web UIs to its in-cluster
// Service. Only fixed targets derived from the environment record are used, so
// request paths cannot redirect the proxy to arbitrary hosts.
func (s *Server) handleEnvProxy(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r, "id")
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		cookie, err := r.Cookie(proxySessionCookieName)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "代理会话不存在，请从连接弹窗重新打开")
			return
		}
		claims, err := s.auth.ParseProxySessionToken(cookie.Value)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "代理会话已失效，请从连接弹窗重新打开")
			return
		}
		user, err := s.db.GetUserByID(r.Context(), claims.UserID)
		if err != nil || user.Disabled {
			writeError(w, http.StatusUnauthorized, "代理会话已失效，请重新登录")
			return
		}
		env, err := s.db.GetEnvironment(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusNotFound, "环境不存在")
			return
		}
		if !s.envAccess(r, user, env) {
			writeError(w, http.StatusForbidden, "无权访问该环境")
			return
		}
		if env.Status != "running" {
			writeError(w, http.StatusConflict, "环境未运行")
			return
		}
		svcName, port, ok := proxyTarget(env, kind)
		if !ok {
			writeError(w, http.StatusNotFound, "该服务未启用")
			return
		}
		prefix := fmt.Sprintf("/api/environments/%d/%s", env.ID, kind)
		// Jupyter 与 Coder 的 base_url 就是该代理前缀，必须原样转发完整路径；
		// noVNC 仍按根路径提供，需要剥掉前缀。
		rest := r.URL.Path
		if kind != "jupyter" && kind != "coder" {
			rest = strings.TrimPrefix(r.URL.Path, prefix)
			if rest == "" {
				rest = "/"
			} else if !strings.HasPrefix(rest, "/") {
				rest = "/" + rest
			}
		}
		target := &url.URL{
			Scheme: "http",
			Host:   fmt.Sprintf("%s.%s.svc.cluster.local:%d", svcName, env.Namespace, port),
		}
		proxy := httputil.NewSingleHostReverseProxy(target)
		proxy.FlushInterval = -1
		proxy.Director = func(req *http.Request) {
			req.URL.Scheme = target.Scheme
			req.URL.Host = target.Host
			req.URL.Path = rest
			req.URL.RawPath = ""
			req.Header.Set("X-Forwarded-Host", r.Host)
			req.Header.Set("X-Forwarded-Prefix", prefix)
			if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
				req.Header.Set("X-Forwarded-Proto", "https")
			} else {
				req.Header.Set("X-Forwarded-Proto", "http")
			}
		}
		proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			writeError(w, http.StatusBadGateway, "服务暂时不可用: "+err.Error())
		}
		proxy.ServeHTTP(w, r)
	}
}

func proxyTarget(env *models.Environment, kind string) (string, int32, bool) {
	switch kind {
	case "vnc":
		if !env.Graphical {
			return "", 0, false
		}
		return kube.VNCServiceName(env.PodName), 6080, true
	case "coder":
		if !env.CoderEnabled || env.CoderPort <= 0 {
			return "", 0, false
		}
		return kube.CoderServiceName(env.PodName), env.CoderPort, true
	case "jupyter":
		if !env.JupyterEnabled || env.JupyterPort <= 0 {
			return "", 0, false
		}
		return kube.JupyterServiceName(env.PodName), env.JupyterPort, true
	default:
		return "", 0, false
	}
}
