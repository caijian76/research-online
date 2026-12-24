package api

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"research-platform/backend/internal/auth"
)

// eventHub 管理所有前端 WebSocket 连接，向它们广播“数据已变更”的信号。
// 信号只包含 scope（数据类别），不含业务数据；前端收到后自行调用已有的 REST
// 接口重新加载，从而复用现有的按用户/团队鉴权逻辑。
type eventHub struct {
	mu      sync.RWMutex
	clients map[*eventClient]struct{}
}

type eventClient struct {
	conn *websocket.Conn
	send chan []byte
}

var eventUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := url.Parse(origin)
		return err == nil && strings.EqualFold(u.Host, r.Host)
	},
}

func newEventHub() *eventHub {
	return &eventHub{clients: make(map[*eventClient]struct{})}
}

// Broadcast 暴露给 main（Pod 状态变化等非 HTTP 路径）用于广播变更信号。
func (s *Server) Broadcast(scopes ...string) {
	s.hub.Broadcast(scopes...)
}

// Broadcast 向所有在线连接推送一个变更信号。
func (h *eventHub) Broadcast(scopes ...string) {
	if len(scopes) == 0 {
		return
	}
	payload, err := json.Marshal(map[string]any{
		"type":   "change",
		"scopes": scopes,
		"ts":     time.Now().UnixMilli(),
	})
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		select {
		case c.send <- payload:
		default: // 客户端处理过慢，丢弃本次信号（前端仍有断线重连与首次加载兜底）
		}
	}
}

// handleEventsWS 升级为 WebSocket 并登记连接。鉴权方式与 WebSSH 一致：
// 浏览器 WS 无法自定义请求头，优先用 Authorization 头，其次 ?token=。
func (s *Server) handleEventsWS(w http.ResponseWriter, r *http.Request) {
	token := auth.BearerToken(r.Header.Get("Authorization"))
	if token == "" {
		token = r.URL.Query().Get("token")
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

	conn, err := eventUpgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("events ws upgrade failed: %v", err)
		return
	}
	c := &eventClient{conn: conn, send: make(chan []byte, 16)}

	s.hub.mu.Lock()
	s.hub.clients[c] = struct{}{}
	s.hub.mu.Unlock()
	defer func() {
		s.hub.mu.Lock()
		delete(s.hub.clients, c)
		s.hub.mu.Unlock()
		conn.Close()
	}()

	// 写循环（单 goroutine 写，避免并发写冲突）；定时 ping 保活。
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	// 连接建立后先发一个 ready 信号，便于前端确认链路就绪。
	ready, _ := json.Marshal(map[string]any{"type": "ready"})
	_ = conn.WriteMessage(websocket.TextMessage, ready)

	for {
		select {
		case payload := <-c.send:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.TextMessage, payload); err != nil {
				return
			}
		case <-ticker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-done:
			return
		}
	}
}
