package server

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/auth"
	"github.com/wstxwd007/subtitlehub/internal/webui"
)

type Server struct {
	app       *app.App
	version   string
	webBundle string
	logger    *slog.Logger
	auth      *auth.Manager
	security  *requestSecurity
	assets    fs.FS
	handler   http.Handler
}

func New(application *app.App, version string, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		app: application, version: version, webBundle: webui.BundleID(), logger: logger, assets: webui.Assets(),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /api/auth/status", s.authStatus)
	mux.HandleFunc("POST /api/auth/login", s.authLogin)
	mux.HandleFunc("POST /api/auth/setup", s.authSetup)
	mux.HandleFunc("POST /api/auth/logout", s.authLogout)
	mux.HandleFunc("POST /api/auth/password", s.authChangePassword)
	mux.HandleFunc("GET /api/admin/overview", s.adminOverview)
	mux.HandleFunc("GET /api/admin/config", s.adminConfig)
	mux.HandleFunc("PUT /api/admin/config", s.adminUpdateConfig)
	mux.HandleFunc("POST /api/admin/search", s.adminSearch)
	mux.HandleFunc("GET /api/admin/media", s.adminMedia)
	mux.HandleFunc("POST /api/admin/media/refresh", s.adminMediaRefresh)
	mux.HandleFunc("GET /api/admin/media/refresh", s.adminMediaRefreshStatus)
	mux.HandleFunc("GET /api/admin/media/image", s.adminMediaImage)
	mux.HandleFunc("GET /api/admin/directories", s.adminDirectories)
	mux.HandleFunc("POST /api/admin/media/download", s.adminMediaDownload)
	mux.HandleFunc("POST /api/admin/media/bluray/select-playlist", s.adminBluraySelectPlaylist)
	mux.HandleFunc("POST /api/admin/media/save", s.adminMediaSave)
	mux.HandleFunc("POST /api/admin/media/upload", s.adminMediaUpload)
	mux.HandleFunc("POST /api/admin/media/ignore", s.adminMediaIgnore)
	mux.HandleFunc("POST /api/admin/media/browser-event", s.adminMediaBrowserEvent)
	mux.HandleFunc("POST /api/admin/ui/render-error", s.adminUIRenderError)
	mux.HandleFunc("GET /api/admin/subtitles", s.adminSubtitles)
	mux.HandleFunc("POST /api/admin/subtitles/delete", s.adminSubtitleDelete)
	mux.HandleFunc("POST /api/admin/download", s.adminDownload)
	mux.HandleFunc("POST /api/admin/scan", s.adminScan)
	mux.HandleFunc("GET /api/admin/tasks", s.adminTasks)
	mux.HandleFunc("GET /api/admin/downloads", s.adminDownloads)
	mux.HandleFunc("POST /api/admin/providers/test", s.adminProviderTest)
	mux.HandleFunc("POST /api/admin/providers/{id}/test", s.adminProviderTestOne)
	mux.HandleFunc("GET /api/admin/providers/credentials", s.providerCredentialStatuses)
	mux.HandleFunc("PUT /api/admin/providers/{id}/credentials", s.updateProviderCredential)
	mux.HandleFunc("/", s.static)
	s.handler = s.middleware(mux)
	return s
}

func NewWithAuth(application *app.App, version string, logger *slog.Logger, manager *auth.Manager) *Server {
	s := New(application, version, logger)
	s.auth = manager
	s.security = loadRequestSecurity()
	s.handler = s.requestSecurityMiddleware(s.authMiddleware(s.handler))
	return s
}

func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/v1/") {
		writeAPIError(w, http.StatusNotFound, errors.New("接口不存在"))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	}
	content, err := fs.ReadFile(s.assets, name)
	if err != nil {
		if filepath.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		name = "index.html"
		content, err = fs.ReadFile(s.assets, name)
	}
	if err != nil {
		http.Error(w, "web interface unavailable", http.StatusServiceUnavailable)
		return
	}
	if contentType := mime.TypeByExtension(filepath.Ext(name)); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	if name == "index.html" {
		w.Header().Set("Cache-Control", "no-store, max-age=0")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(content))
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path != "/healthz" {
			w.Header().Set("X-SubtitleHub-Version", s.version)
			w.Header().Set("X-SubtitleHub-Web-Bundle", s.webBundle)
		}
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.Error("request panic", "method", r.Method, "path", r.URL.Path, "panic", recovered)
				http.Error(w, "服务内部错误", http.StatusInternalServerError)
			}
			s.logger.Debug("request", "method", r.Method, "path", r.URL.Path, "duration", time.Since(started))
		}()
		next.ServeHTTP(w, r)
	})
}
