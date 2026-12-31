package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"research-platform/backend/internal/auth"
	"research-platform/backend/internal/config"
	"research-platform/backend/internal/db"
	"research-platform/backend/internal/kube"
	"research-platform/backend/internal/models"
	"research-platform/backend/internal/registry"
)

type Server struct {
	db          *db.DB
	kube        *kube.Client
	auth        *auth.Manager
	cfg         config.Config
	webFS       http.Handler
	hub         *eventHub
	version     string
	registry    *registry.Client
	imageWorker *imageWorker
}

func New(database *db.DB, kc *kube.Client, am *auth.Manager, cfg config.Config, version string) *Server {
	s := &Server{db: database, kube: kc, auth: am, cfg: cfg, hub: newEventHub(), version: version, registry: registry.New(cfg)}
	s.imageWorker = newImageWorker(s)
	webDir := os.Getenv("WEB_DIR")
	if webDir == "" {
		webDir = "./web"
	}
	s.webFS = spaHandler(webDir)
	return s
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"version": s.version})
	})
	mux.HandleFunc("GET /api/healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.db.Ping(r.Context()); err != nil {
			writeError(w, http.StatusServiceUnavailable, "database unavailable")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "time": time.Now()})
	})
	mux.HandleFunc("GET /api/events", s.handleEventsWS)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/auth/oauth/providers", s.handleOAuthProviders)
	mux.HandleFunc("GET /api/auth/oauth/educoder/start", s.handleOAuthEducoderStart)
	mux.HandleFunc("GET /api/auth/oauth/educoder/callback", s.handleOAuthEducoderCallback)
	mux.HandleFunc("POST /api/auth/oauth/educoder/autologin", s.handleOAuthEducoderAutologin)
	mux.HandleFunc("POST /api/auth/oauth/exchange", s.handleOAuthExchange)

	mux.HandleFunc("GET /api/me", s.withAuth(s.handleMe))
	mux.HandleFunc("POST /api/me/password", s.withAuth(s.handleChangePassword))

	mux.HandleFunc("GET /api/templates", s.withAuth(s.handleListTemplates))
	mux.HandleFunc("GET /api/personal-templates", s.withAuth(s.handleListPersonalTemplates))
	mux.HandleFunc("POST /api/personal-templates", s.withAuth(s.handleCreatePersonalTemplate))
	mux.HandleFunc("PATCH /api/personal-templates/{id}", s.withAuth(s.handleUpdatePersonalTemplate))
	mux.HandleFunc("DELETE /api/personal-templates/{id}", s.withAuth(s.handleDeletePersonalTemplate))
	mux.HandleFunc("GET /api/template-categories", s.withAuth(s.handleListTemplateCategories))
	mux.HandleFunc("POST /api/template-categories", s.withAdmin(s.handleCreateTemplateCategory))
	mux.HandleFunc("DELETE /api/admin/template-categories/{id}", s.withAdmin(s.handleDeleteTemplateCategory))
	mux.HandleFunc("PUT /api/admin/template-categories/order", s.withAdmin(s.handleReorderTemplateCategories))
	mux.HandleFunc("GET /api/platform-settings", s.withAuth(s.handlePlatformSettings))

	mux.HandleFunc("GET /api/custom-images", s.withAuth(s.handleListCustomImages))
	mux.HandleFunc("GET /api/custom-images/source-snapshots", s.withAuth(s.handleListImageSourceSnapshots))
	mux.HandleFunc("POST /api/custom-images", s.withAuth(s.handleCreateCustomImage))
	mux.HandleFunc("GET /api/custom-images/{id}", s.withAuth(s.handleGetCustomImage))
	mux.HandleFunc("GET /api/custom-images/{id}/source-template", s.withAuth(s.handleGetCustomImageSourceTemplate))
	mux.HandleFunc("POST /api/custom-images/{id}/retire", s.withAuth(s.handleRetireCustomImage))
	mux.HandleFunc("POST /api/custom-images/{id}/republish", s.withAuth(s.handleRepublishCustomImage))
	mux.HandleFunc("DELETE /api/custom-images/{id}", s.withAuth(s.handleDeleteCustomImage))

	mux.HandleFunc("GET /api/environments", s.withAuth(s.handleListEnvironments))
	mux.HandleFunc("POST /api/environments", s.withAuth(s.handleCreateEnvironment))
	mux.HandleFunc("GET /api/environments/{id}", s.withAuth(s.handleGetEnvironment))
	mux.HandleFunc("PATCH /api/environments/{id}", s.withAuth(s.handleUpdateEnvironment))
	mux.HandleFunc("DELETE /api/environments/{id}", s.withAuth(s.handleDeleteEnvironment))
	mux.HandleFunc("POST /api/environments/{id}/stop", s.withAuth(s.handleStopEnvironment))
	mux.HandleFunc("POST /api/environments/{id}/start", s.withAuth(s.handleStartEnvironment))
	mux.HandleFunc("GET /api/environments/{id}/webssh", s.handleWebSSH)
	mux.HandleFunc("POST /api/environments/{id}/proxy-session/{kind}", s.withAuth(s.handleProxySession))
	mux.HandleFunc("/api/environments/{id}/vnc/", s.handleEnvProxy("vnc"))
	mux.HandleFunc("/api/environments/{id}/coder/", s.handleEnvProxy("coder"))
	mux.HandleFunc("/api/environments/{id}/jupyter/", s.handleEnvProxy("jupyter"))
	mux.HandleFunc("GET /api/environments/{id}/ports", s.withAuth(s.handleListPorts))
	mux.HandleFunc("POST /api/environments/{id}/ports", s.withAuth(s.handleCreatePort))
	mux.HandleFunc("DELETE /api/environments/{id}/ports/{pid}", s.withAuth(s.handleDeletePort))
	mux.HandleFunc("GET /api/environments/{id}/snapshots", s.withAuth(s.handleListSnapshots))
	mux.HandleFunc("POST /api/environments/{id}/snapshots", s.withAuth(s.handleCreateSnapshot))
	mux.HandleFunc("DELETE /api/environments/{id}/snapshots/{sid}", s.withAuth(s.handleDeleteSnapshot))
	mux.HandleFunc("POST /api/environments/{id}/snapshots/{sid}/restore", s.withAuth(s.handleRestoreSnapshot))
	mux.HandleFunc("GET /api/environments/{id}/shared-storages", s.withAuth(s.handleListEnvSharedStorages))

	mux.HandleFunc("GET /api/shared-storages", s.withAuth(s.handleListSharedStorages))
	mux.HandleFunc("POST /api/shared-storages", s.withAuth(s.handleCreateSharedStorage))
	mux.HandleFunc("PATCH /api/shared-storages/{id}", s.withAuth(s.handleUpdateSharedStorage))
	mux.HandleFunc("DELETE /api/shared-storages/{id}", s.withAuth(s.handleDeleteSharedStorage))
	mux.HandleFunc("GET /api/public-storages", s.withAuth(s.handleListPublicStorages))
	mux.HandleFunc("POST /api/public-storages", s.withAdmin(s.handleCreatePublicStorage))
	mux.HandleFunc("PATCH /api/public-storages/{id}", s.withAdmin(s.handleUpdatePublicStorage))
	mux.HandleFunc("DELETE /api/public-storages/{id}", s.withAdmin(s.handleDeletePublicStorage))

	mux.HandleFunc("GET /api/admin/overview", s.withAdmin(s.handleOverview))
	mux.HandleFunc("GET /api/admin/settings", s.withAdmin(s.handleGetSettings))
	mux.HandleFunc("PUT /api/admin/settings", s.withAdmin(s.handleUpdateSettings))
	mux.HandleFunc("GET /api/admin/users", s.withAdmin(s.handleListUsers))
	mux.HandleFunc("POST /api/admin/users", s.withAdmin(s.handleCreateUser))
	mux.HandleFunc("PATCH /api/admin/users/{id}", s.withAdmin(s.handleUpdateUser))
	mux.HandleFunc("DELETE /api/admin/users/{id}", s.withAdmin(s.handleDeleteUser))
	mux.HandleFunc("GET /api/admin/templates", s.withAdmin(s.handleAdminListTemplates))
	mux.HandleFunc("POST /api/admin/templates", s.withAdmin(s.handleCreateTemplate))
	mux.HandleFunc("PATCH /api/admin/templates/{id}", s.withAdmin(s.handleUpdateTemplate))
	mux.HandleFunc("DELETE /api/admin/templates/{id}", s.withAdmin(s.handleDeleteTemplate))
	mux.HandleFunc("GET /api/admin/environments", s.withAdmin(s.handleAdminListEnvironments))
	mux.HandleFunc("GET /api/admin/audit-logs", s.withAdmin(s.handleListAuditLogs))
	mux.HandleFunc("GET /api/admin/custom-images", s.withAdmin(s.handleAdminListCustomImages))
	mux.HandleFunc("DELETE /api/admin/audit-logs", s.withAdmin(s.handleDeleteAuditLogs))
	mux.HandleFunc("GET /api/help/docs", s.withAuth(s.handleListHelpDocs))
	mux.HandleFunc("GET /api/help/docs/{slug}", s.withAuth(s.handleGetHelpDoc))
	mux.HandleFunc("GET /api/admin/help/docs", s.withAdmin(s.handleAdminListHelpDocs))
	mux.HandleFunc("POST /api/admin/help/docs", s.withAdmin(s.handleCreateHelpDoc))
	mux.HandleFunc("PATCH /api/admin/help/docs/{id}", s.withAdmin(s.handleUpdateHelpDoc))
	mux.HandleFunc("DELETE /api/admin/help/docs/{id}", s.withAdmin(s.handleDeleteHelpDoc))
	mux.HandleFunc("PUT /api/admin/help/groups/order", s.withAdmin(s.handleUpdateHelpDocGroupsOrder))
	mux.HandleFunc("GET /api/help/assets/{filename}", s.handleGetHelpAsset)
	mux.HandleFunc("POST /api/admin/help/images", s.withAdmin(s.handleUploadHelpImage))
	mux.HandleFunc("GET /api/admin/help/images", s.withAdmin(s.handleListHelpImages))
	mux.HandleFunc("DELETE /api/admin/help/images/{id}", s.withAdmin(s.handleDeleteHelpImage))

	mux.HandleFunc("GET /api/messages", s.withAuth(s.handleListMessages))
	mux.HandleFunc("PATCH /api/messages/{id}/read", s.withAuth(s.handleReadMessage))
	mux.HandleFunc("DELETE /api/messages/{id}", s.withAuth(s.handleDeleteMessage))
	mux.HandleFunc("POST /api/messages/clear", s.withAuth(s.handleClearMessages))
	mux.HandleFunc("GET /api/admin/messages/sent", s.withAdmin(s.handleListSentMessages))
	mux.HandleFunc("POST /api/admin/messages", s.withAdmin(s.handleSendAdminMessage))
	mux.HandleFunc("GET /api/resource-requests", s.withAuth(s.handleListResourceRequests))
	mux.HandleFunc("POST /api/resource-requests", s.withAuth(s.handleCreateResourceRequest))
	mux.HandleFunc("GET /api/admin/resource-requests", s.withAdmin(s.handleAdminListResourceRequests))
	mux.HandleFunc("POST /api/admin/resource-requests/{id}/review", s.withAdmin(s.handleReviewResourceRequest))

	mux.Handle("/", s.webFS)
	return s.broadcastMiddleware(logMiddleware(mux))
}

// broadcastMiddleware 在所有 HTTP 写操作成功（2xx）后，按方法与路径推断受影响的
// 数据类别（scope），通过 WebSocket 广播给前端。前端收到信号后调用对应 REST 接口
// 重新加载。这样无需在每个 handler 里散落广播调用，且只对成功写操作发信号。
func (s *Server) broadcastMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if rec.status < 200 || rec.status >= 300 {
			return
		}
		scopes := scopesForWrite(r.Method, r.URL.Path)
		// 所有写操作都会同步写审计日志（db.Audit 为同步 Exec），
		// 统一追加 audit，让审计日志页在任何操作后实时更新。
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			scopes = append(scopes, "audit")
		}
		if len(scopes) > 0 {
			s.hub.Broadcast(scopes...)
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Hijack 实现 http.Hijacker，把底层连接劫持转发给 gorilla/websocket。
// broadcastMiddleware 包裹了所有请求，若 statusRecorder 不实现此接口，
// WS 升级（/api/events 与 WebSSH）会拿到 500 Internal Server Error。
func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("response writer does not implement http.Hijacker")
	}
	return hj.Hijack()
}

// scopesForWrite 把一次成功的写请求映射到需要刷新的数据类别。
// 路径与 server.go 路由表保持一致。读操作返回 nil。
func scopesForWrite(method, path string) []string {
	// 只读与鉴权类请求不广播。
	if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions {
		return nil
	}
	// 环境域统一分发，子路径（端口/快照）优先于环境本身。
	if path == "/api/environments" || strings.HasPrefix(path, "/api/environments/") {
		switch {
		case strings.Contains(path, "/ports"):
			return []string{"ports", "env"}
		case strings.Contains(path, "/snapshots"):
			return []string{"snapshots"}
		default: // 环境增删改、启停
			return []string{"environments", "overview", "env"}
		}
	}
	if strings.HasPrefix(path, "/api/shared-storages") || strings.HasPrefix(path, "/api/public-storages") {
		return []string{"storages", "overview", "environments", "env"}
	}
	switch {
	case strings.HasPrefix(path, "/api/personal-templates"):
		return []string{"templates", "images"}
	// 模板管理
	case strings.HasPrefix(path, "/api/admin/templates"),
		path == "/api/template-categories",
		strings.HasPrefix(path, "/api/admin/template-categories"):
		return []string{"templates", "images"}
	// 自定义镜像
	case strings.HasPrefix(path, "/api/custom-images"):
		return []string{"images"}
	// 用户管理（配额调整会向用户投递站内消息）
	case strings.HasPrefix(path, "/api/admin/users"):
		return []string{"users", "overview", "messages"}
	// 平台设置
	case path == "/api/admin/settings":
		return []string{"settings", "overview"}
	// 帮助文档
	case strings.HasPrefix(path, "/api/admin/help"):
		return []string{"help"}
	// 站内消息与资源申请
	case strings.HasPrefix(path, "/api/messages"),
		strings.HasPrefix(path, "/api/admin/messages"),
		strings.HasPrefix(path, "/api/resource-requests"),
		strings.HasPrefix(path, "/api/admin/resource-requests"):
		return []string{"messages"}
	}
	return nil
}

func (s *Server) platformLimitsOrInit(r *http.Request) (models.PlatformLimits, error) {
	limits, err := s.db.GetPlatformLimits(r.Context())
	if err != nil {
		return limits, err
	}
	if limits.CPUMilli <= 0 && limits.MemMi <= 0 {
		nodes, _, _, err := s.kube.NodeCapacity(r.Context())
		if err != nil {
			return limits, err
		}
		cpuRatio, memRatio := limits.CPUOvercommitRatio, limits.MemOvercommitRatio
		if cpuRatio < 1 {
			cpuRatio = 1
		}
		if memRatio < 1 {
			memRatio = 1
		}
		cpu, mem, _ := kube.CalculatePlatformLimits(nodes, cpuRatio, memRatio)
		return s.db.InitPlatformLimitsIfEmpty(r.Context(), cpu, mem, s.cfg.PlatformStorageGi)
	}
	return limits, nil
}

// ---------- middleware ----------

type authedHandler func(http.ResponseWriter, *http.Request, *models.User)

func (s *Server) withAuth(h authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := auth.BearerToken(r.Header.Get("Authorization"))
		if token == "" {
			writeError(w, http.StatusUnauthorized, "未登录")
			return
		}
		claims, err := s.auth.Parse(token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "登录已过期，请重新登录")
			return
		}
		user, err := s.db.GetUserByID(r.Context(), claims.UserID)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "用户不存在")
			return
		}
		if user.Disabled {
			writeError(w, http.StatusForbidden, "账号已被禁用")
			return
		}
		h(w, r, user)
	}
}

func (s *Server) withAdmin(h authedHandler) http.HandlerFunc {
	return s.withAuth(func(w http.ResponseWriter, r *http.Request, u *models.User) {
		if !u.IsPlatformAdmin {
			writeError(w, http.StatusForbidden, "需要平台管理员权限")
			return
		}
		h(w, r, u)
	})
}

func logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if r.URL.Path == "/api/healthz" && rec.status >= 200 && rec.status < 400 {
				return
			}
			log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}
	})
}

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("请求格式错误: %w", err)
	}
	return nil
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("无效的 ID")
	}
	return id, nil
}

func (s *Server) envAccess(r *http.Request, u *models.User, env *models.Environment) bool {
	return u.IsPlatformAdmin || env.UserID == u.ID
}

// ---------- auth handlers ----------

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	user, err := s.db.GetUserByUsername(r.Context(), strings.TrimSpace(req.Username))
	if err != nil || user == nil {
		writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if user.OAuthSub != "" {
		writeError(w, http.StatusForbidden, "该账号已绑定头歌平台登录，请使用「使用头歌平台登录」")
		return
	}
	if !auth.CheckPassword(user.PasswordHash, req.Password) {
		writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if user.Disabled {
		writeError(w, http.StatusForbidden, "账号已被禁用")
		return
	}
	token, err := s.auth.Token(user.ID, user.Username)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "签发令牌失败")
		return
	}
	s.db.Audit(r.Context(), user.ID, user.Username, "login", "", "")
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "user": user})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Scopes []struct {
			EnvID int64  `json:"env_id"`
			Kind  string `json:"kind"`
		} `json:"scopes"`
	}
	if r.Body != nil {
		dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<16))
		if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "请求格式错误: "+err.Error())
			return
		}
	}
	if len(req.Scopes) > 100 {
		writeError(w, http.StatusBadRequest, "清理范围过多")
		return
	}
	secure := secureCookieRequest(r)
	http.SetCookie(w, &http.Cookie{
		Name:     proxySessionCookieName,
		Value:    "",
		Path:     proxySessionCookiePath,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
	seen := map[string]bool{}
	for _, scope := range req.Scopes {
		if scope.EnvID <= 0 {
			continue
		}
		if scope.Kind != "vnc" && scope.Kind != "coder" && scope.Kind != "jupyter" {
			continue
		}
		cookiePath := fmt.Sprintf("/api/environments/%d/%s", scope.EnvID, scope.Kind)
		if seen[cookiePath] {
			continue
		}
		seen[cookiePath] = true
		http.SetCookie(w, &http.Cookie{
			Name:     proxyCookieName,
			Value:    "",
			Path:     cookiePath,
			MaxAge:   -1,
			Expires:  time.Unix(0, 0),
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   secure,
		})
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, u *models.User) {
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, u *models.User) {
	if u.OAuthSub != "" {
		writeError(w, http.StatusForbidden, "该账号已绑定头歌平台登录，不支持修改密码")
		return
	}
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !auth.CheckPassword(u.PasswordHash, req.OldPassword) {
		writeError(w, http.StatusBadRequest, "原密码不正确")
		return
	}
	if len(req.NewPassword) < 8 {
		writeError(w, http.StatusBadRequest, "新密码长度至少 8 位")
		return
	}
	if err := s.db.ChangePassword(r.Context(), u.ID, req.NewPassword); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.db.Audit(r.Context(), u.ID, u.Username, "change_password", "", "")
	writeJSON(w, http.StatusOK, map[string]string{"message": "密码已更新"})
}

// ---------- static SPA ----------

func spaHandler(dir string) http.Handler {
	fs := http.Dir(dir)
	fileServer := http.FileServer(fs)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Clean(r.URL.Path)
		if strings.HasPrefix(p, "/api/") {
			http.NotFound(w, r)
			return
		}
		if p != "/" {
			if f, err := fs.Open(p); err == nil {
				if st, err := f.Stat(); err == nil && !st.IsDir() {
					f.Close()
					fileServer.ServeHTTP(w, r)
					return
				}
				f.Close()
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		r.URL.Path = "/"
		fileServer.ServeHTTP(w, r)
	})
}

func ctxWithTimeout(r *http.Request, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), d)
}
