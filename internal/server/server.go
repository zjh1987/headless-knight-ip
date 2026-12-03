package server

import (
	"io/fs"
	"net/http"
	"path/filepath"
	"time"

	"github.com/zjh1987/headless-knight-ip/internal/store"
	"github.com/zjh1987/headless-knight-ip/web"
)

// Server 组装全部路由与依赖。
type Server struct {
	Store        *store.Store
	Auth         *Auth
	Hub          *Hub
	AgentToken   string
	WolBroadcast string
	DownloadDir  string
	LANURL       string
	PublicURL    string
	SendWOL      func(mac, broadcast string, port int) error
	mux          *http.ServeMux
}

// New 构造 Server 并注册路由。
func New(st *store.Store, auth *Auth, agentToken, wolBroadcast, dataDir, lanURL, publicURL string) *Server {
	s := &Server{
		Store:        st,
		Auth:         auth,
		Hub:          NewHub(),
		AgentToken:   agentToken,
		WolBroadcast: wolBroadcast,
		DownloadDir:  filepath.Join(dataDir, "downloads"),
		LANURL:       lanURL,
		PublicURL:    publicURL,
		SendWOL:      SendMagicPacket,
	}
	s.buildMux()
	return s
}

func (s *Server) buildMux() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/report", s.handleReport)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)

	mux.Handle("GET /api/v1/hosts", s.Auth.Require(http.HandlerFunc(s.handleListHosts)))
	mux.Handle("GET /api/v1/agent/install", s.Auth.Require(http.HandlerFunc(s.handleAgentInstall)))
	mux.Handle("PATCH /api/v1/hosts/{id}", s.Auth.Require(http.HandlerFunc(s.handlePatchHost)))
	mux.Handle("DELETE /api/v1/hosts/{id}", s.Auth.Require(http.HandlerFunc(s.handleDeleteHost)))
	mux.Handle("POST /api/v1/hosts/{id}/wol", s.Auth.Require(http.HandlerFunc(s.handleWOL)))
	mux.Handle("GET /api/v1/events", s.Auth.Require(http.HandlerFunc(s.handleEvents)))
	mux.Handle("POST /api/v1/auth/password", s.Auth.Require(http.HandlerFunc(s.handleChangePassword)))

	mux.Handle("GET /downloads/", http.StripPrefix("/downloads/", http.FileServer(http.Dir(s.DownloadDir))))

	static, err := fs.Sub(web.Files, ".")
	if err != nil {
		panic(err)
	}
	staticHandler := http.FileServer(http.FS(static))
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		staticHandler.ServeHTTP(w, r)
	}))
	s.mux = mux
}

// ServeHTTP 实现 http.Handler。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// now 便于测试注入时间。
func (s *Server) now() time.Time { return time.Now() }
