package server

import (
	"crypto/subtle"
	"errors"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/auth"
)

const adminSessionCookie = "subtitlehub_session"

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		publicAuthRoute := (r.Method == http.MethodGet && r.URL.Path == "/api/auth/status") ||
			(r.Method == http.MethodPost && (r.URL.Path == "/api/auth/login" || r.URL.Path == "/api/auth/setup"))
		adminRoute := strings.HasPrefix(r.URL.Path, "/api/admin/")
		sessionAuthRoute := r.Method == http.MethodPost && (r.URL.Path == "/api/auth/password" || r.URL.Path == "/api/auth/logout")
		if !publicAuthRoute && !adminRoute && !sessionAuthRoute {
			if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/v1/") {
				writeAPIError(w, http.StatusNotFound, errors.New("接口不存在"))
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if publicAuthRoute {
			next.ServeHTTP(w, r)
			return
		}
		if s.auth == nil {
			writeAPIError(w, http.StatusServiceUnavailable, errors.New("administrator authentication unavailable"))
			return
		}
		cookie, err := r.Cookie(adminSessionCookie)
		if err != nil || !s.auth.Validate(cookie.Value) {
			writeAPIError(w, http.StatusUnauthorized, errors.New("authentication required"))
			return
		}
		if isUnsafeMethod(r.Method) {
			expected, ok := s.auth.CSRF(cookie.Value)
			supplied := r.Header.Get("X-CSRF-Token")
			if !ok || len(expected) != len(supplied) || subtle.ConstantTimeCompare([]byte(expected), []byte(supplied)) != 1 {
				writeAPIError(w, http.StatusForbidden, errors.New("CSRF validation failed"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authStatus(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeAPIError(w, http.StatusServiceUnavailable, errors.New("administrator authentication unavailable"))
		return
	}
	authenticated := false
	csrfToken := ""
	if cookie, err := r.Cookie(adminSessionCookie); err == nil {
		authenticated = s.auth.Validate(cookie.Value)
		if authenticated {
			csrfToken, _ = s.auth.CSRF(cookie.Value)
		}
	}
	writeAPI(w, http.StatusOK, map[string]any{"initialized": s.auth.Initialized(), "setup_available": s.auth.SetupAvailable(), "authenticated": authenticated, "csrf_token": csrfToken})
}

func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeAPIError(w, http.StatusServiceUnavailable, errors.New("administrator authentication unavailable"))
		return
	}
	var request struct {
		Password string `json:"password"`
		Remember bool   `json:"remember"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, errors.New("invalid login request"))
		return
	}
	remote := r.RemoteAddr
	if host, _, err := net.SplitHostPort(remote); err == nil {
		remote = host
	}
	token, expires, err := s.auth.LoginWithRemember(remote, request.Password, request.Remember)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrUninitialized):
			writeAPIError(w, http.StatusConflict, errors.New("administrator initialization required"))
		case errors.Is(err, auth.ErrRateLimited):
			writeAPIError(w, http.StatusTooManyRequests, errors.New("login temporarily limited"))
		default:
			writeAPIError(w, http.StatusUnauthorized, errors.New("invalid credentials"))
		}
		return
	}
	csrfToken, _ := s.auth.CSRF(token)
	http.SetCookie(w, &http.Cookie{Name: adminSessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: s.isHTTPS(r), SameSite: http.SameSiteStrictMode, Expires: expires, MaxAge: int(time.Until(expires).Seconds())})
	writeAPI(w, http.StatusOK, map[string]any{"authenticated": true, "expires_at": expires.UTC().Format(time.RFC3339), "csrf_token": csrfToken})
}

func (s *Server) authLogout(w http.ResponseWriter, r *http.Request) {
	if s.auth != nil {
		if cookie, err := r.Cookie(adminSessionCookie); err == nil {
			s.auth.Logout(cookie.Value)
		}
	}
	http.SetCookie(w, &http.Cookie{Name: adminSessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: s.isHTTPS(r), SameSite: http.SameSiteStrictMode, MaxAge: -1, Expires: time.Unix(1, 0)})
	writeAPI(w, http.StatusOK, map[string]any{"authenticated": false})
}

func (s *Server) authChangePassword(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeAPIError(w, http.StatusServiceUnavailable, errors.New("administrator authentication unavailable"))
		return
	}
	cookie, err := r.Cookie(adminSessionCookie)
	if err != nil {
		writeAPIError(w, http.StatusUnauthorized, errors.New("authentication required"))
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAPIError(w, http.StatusUnsupportedMediaType, errors.New("application/json required"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 24<<10)
	var request struct {
		CurrentPassword string `json:"current_password"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirm_password"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, errors.New("invalid password request"))
		return
	}
	if request.CurrentPassword == "" || len(request.CurrentPassword) > 1024 || request.Password != request.ConfirmPassword {
		writeAPIError(w, http.StatusBadRequest, errors.New("请输入当前密码并确认新密码"))
		return
	}
	if err := s.auth.ChangePassword(cookie.Value, request.CurrentPassword, request.Password); err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidSession):
			writeAPIError(w, http.StatusUnauthorized, errors.New("authentication required"))
		case errors.Is(err, auth.ErrInvalidCredentials):
			writeAPIError(w, http.StatusUnprocessableEntity, errors.New("当前密码错误"))
		case errors.Is(err, auth.ErrRateLimited):
			writeAPIError(w, http.StatusTooManyRequests, errors.New("密码修改尝试过多，请稍后重试"))
		case errors.Is(err, auth.ErrWeakPassword):
			writeAPIError(w, http.StatusBadRequest, errors.New("密码至少 12 个字符，最多 1024 字节"))
		default:
			writeAPIError(w, http.StatusInternalServerError, errors.New("密码保存失败"))
		}
		return
	}
	http.SetCookie(w, &http.Cookie{Name: adminSessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: s.isHTTPS(r), SameSite: http.SameSiteStrictMode, MaxAge: -1, Expires: time.Unix(1, 0)})
	writeAPI(w, http.StatusOK, map[string]any{"authenticated": false})
}
