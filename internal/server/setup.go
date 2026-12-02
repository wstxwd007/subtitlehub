package server

import (
	"errors"
	"mime"
	"net/http"

	"github.com/wstxwd007/subtitlehub/internal/auth"
)

func (s *Server) authSetup(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeAPIError(w, http.StatusServiceUnavailable, errors.New("administrator authentication unavailable"))
		return
	}
	if !s.auth.SetupAvailable() {
		writeAPIError(w, http.StatusConflict, errors.New("初始化不可用，请刷新页面或在本地重启容器"))
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAPIError(w, http.StatusUnsupportedMediaType, errors.New("application/json required"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	var request struct {
		Code            string `json:"code"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirm_password"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, errors.New("invalid setup request"))
		return
	}
	if request.Password != request.ConfirmPassword {
		writeAPIError(w, http.StatusBadRequest, errors.New("两次输入的密码不一致"))
		return
	}
	if err := s.auth.CompleteSetup(request.Code, request.Password); err != nil {
		switch {
		case errors.Is(err, auth.ErrSetupUnavailable), errors.Is(err, auth.ErrAlreadyInitialized):
			writeAPIError(w, http.StatusConflict, errors.New("初始化不可用，请刷新页面或在本地重启容器"))
		case errors.Is(err, auth.ErrInvalidSetupCode):
			writeAPIError(w, http.StatusUnauthorized, errors.New("激活码无效，请检查容器最新日志"))
		case errors.Is(err, auth.ErrWeakPassword):
			writeAPIError(w, http.StatusBadRequest, errors.New("密码至少 12 个字符，最多 1024 字节"))
		default:
			writeAPIError(w, http.StatusInternalServerError, errors.New("初始化保存失败，请检查本地数据目录并重启容器"))
		}
		return
	}
	// Require a normal login, rather than creating an implicit session.
	writeAPI(w, http.StatusOK, map[string]any{"initialized": true})
}
