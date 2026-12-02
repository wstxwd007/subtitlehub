package server

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/model"
)

func (s *Server) adminOverview(w http.ResponseWriter, _ *http.Request) {
	overview := s.app.VersionedOverview(s.version)
	overview.WebBundle = s.webBundle
	writeAPI(w, http.StatusOK, overview)
}

func (s *Server) adminConfig(w http.ResponseWriter, _ *http.Request) {
	config, revision := s.app.ConfigurationSnapshot()
	writeAPI(w, http.StatusOK, toSafeConfigResponse(config, revision))
}
func (s *Server) adminUpdateConfig(w http.ResponseWriter, r *http.Request) {
	var request configUpdateRequest
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, errors.New("配置请求无效；请重新加载，不得提交凭据或展示字段"))
		return
	}
	config, err := request.publicConfig()
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.app.UpdatePublicConfiguration(config, request.Revision); err != nil {
		if errors.Is(err, app.ErrConfigurationConflict) {
			writeAPIError(w, http.StatusConflict, app.ErrConfigurationConflict)
			return
		}
		writeAPIError(w, http.StatusBadRequest, errors.New("配置更新失败；请检查媒体路径、字幕源地址及凭据更新方式"))
		return
	}
	s.adminConfig(w, r)
}

func (s *Server) adminSearch(w http.ResponseWriter, r *http.Request) {
	var request model.SearchRequest
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	results, providerErrors, thresholds, err := s.app.SearchWithThresholds(r.Context(), request)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	writeAPI(w, http.StatusOK, map[string]any{
		"results": results, "provider_errors": providerErrors, "provider_names": s.app.ProviderNames(),
		"minimum_score": thresholds.MinimumScore, "minimum_match_grade": thresholds.MinimumMatchGrade,
	})
}

func (s *Server) adminMedia(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, http.StatusOK, s.app.CachedMediaLibrary())
}

func (s *Server) adminMediaRefresh(w http.ResponseWriter, r *http.Request) {
	full := r.URL.Query().Get("full") == "1" || r.URL.Query().Get("full") == "true"
	writeAPI(w, http.StatusAccepted, s.app.StartMediaRefresh(full))
}

func (s *Server) adminMediaRefreshStatus(w http.ResponseWriter, _ *http.Request) {
	writeAPI(w, http.StatusOK, s.app.MediaRefreshStatus())
}

func (s *Server) adminSubtitles(w http.ResponseWriter, _ *http.Request) {
	writeAPI(w, http.StatusOK, s.app.SubtitleInventory())
}

func (s *Server) adminSubtitleDelete(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Items []app.SubtitleDeleteTarget `json:"items"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.app.DeleteMediaSubtitles(request.Items)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	writeAPI(w, http.StatusOK, result)
}

func (s *Server) adminDirectories(w http.ResponseWriter, r *http.Request) {
	listing, err := s.app.BrowseDirectories(r.URL.Query().Get("path"))
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	writeAPI(w, http.StatusOK, listing)
}

func (s *Server) adminMediaImage(w http.ResponseWriter, r *http.Request) {
	imagePath, err := s.app.ValidateMediaImagePath(r.URL.Query().Get("path"))
	if err != nil {
		writeAPIError(w, http.StatusNotFound, err)
		return
	}
	file, err := os.Open(imagePath)
	if err != nil {
		writeAPIError(w, http.StatusNotFound, errors.New("图片文件不可用"))
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		writeAPIError(w, http.StatusNotFound, errors.New("图片文件不可用"))
		return
	}
	if contentType := mime.TypeByExtension(filepath.Ext(imagePath)); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, filepath.Base(imagePath), info.ModTime(), file)
}

func (s *Server) adminMediaDownload(w http.ResponseWriter, r *http.Request) {
	var request struct {
		VideoPath string `json:"video_path"`
		Force     bool   `json:"force"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.app.DownloadBestForMedia(r.Context(), request.VideoPath, request.Force)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeAPI(w, http.StatusOK, result)
}

func (s *Server) adminMediaSave(w http.ResponseWriter, r *http.Request) {
	var request struct {
		VideoPath string `json:"video_path"`
		FileID    int64  `json:"file_id"`
		Force     bool   `json:"force"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	if request.FileID <= 0 {
		writeAPIError(w, http.StatusBadRequest, errors.New("字幕 ID 无效"))
		return
	}
	result, err := s.app.SaveSearchResultForMedia(r.Context(), request.VideoPath, request.FileID, request.Force)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeAPI(w, http.StatusOK, result)
}

func (s *Server) adminMediaUpload(w http.ResponseWriter, r *http.Request) {
	const maxUploadBody = 128 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBody)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeAPIError(w, http.StatusBadRequest, errors.New("上传内容无效或超过 128 MiB"))
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	headers := r.MultipartForm.File["files"]
	if len(headers) == 0 {
		headers = r.MultipartForm.File["file"]
	}
	if len(headers) == 0 {
		writeAPIError(w, http.StatusBadRequest, errors.New("请选择要上传的字幕文件"))
		return
	}
	if len(headers) > 100 {
		writeAPIError(w, http.StatusBadRequest, errors.New("一次最多上传 100 个字幕文件"))
		return
	}
	files := make([]app.MediaUploadFile, 0, len(headers))
	for _, header := range headers {
		if header.Size > 32<<20 {
			writeAPIError(w, http.StatusBadRequest, errors.New("单个字幕文件不能超过 32 MiB"))
			return
		}
		stream, err := header.Open()
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, errors.New("无法读取上传的字幕文件"))
			return
		}
		content, readErr := io.ReadAll(io.LimitReader(stream, (32<<20)+1))
		stream.Close()
		if readErr != nil || len(content) > 32<<20 {
			writeAPIError(w, http.StatusBadRequest, errors.New("读取字幕文件失败或文件过大"))
			return
		}
		files = append(files, app.MediaUploadFile{Name: header.Filename, Content: content})
	}
	force, _ := strconv.ParseBool(r.FormValue("force"))
	result, err := s.app.UploadSubtitles(
		r.Context(), r.FormValue("video_path"), r.FormValue("scope"),
		r.FormValue("language"), force, files,
	)
	if err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeAPI(w, http.StatusOK, result)
}

func (s *Server) adminMediaIgnore(w http.ResponseWriter, r *http.Request) {
	var request struct {
		VideoPath string `json:"video_path"`
		Ignored   bool   `json:"ignored"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	result, err := s.app.SetMediaIgnored(request.VideoPath, request.Ignored)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	writeAPI(w, http.StatusOK, result)
}

func (s *Server) adminDownload(w http.ResponseWriter, r *http.Request) {
	var request struct {
		FileID int64 `json:"file_id"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	if request.FileID <= 0 {
		writeAPIError(w, http.StatusBadRequest, errors.New("字幕 ID 无效"))
		return
	}
	savedPath, err := s.app.SaveToDownloads(r.Context(), request.FileID)
	if err != nil {
		writeAPIError(w, http.StatusBadGateway, err)
		return
	}
	writeAPI(w, http.StatusOK, map[string]string{"saved_path": savedPath})
}

func (s *Server) adminScan(w http.ResponseWriter, r *http.Request) {
	taskID, err := s.app.StartScan(r.Context(), false)
	if err != nil {
		writeAPIError(w, http.StatusConflict, err)
		return
	}
	writeAPI(w, http.StatusAccepted, map[string]string{"task_id": taskID})
}

func (s *Server) adminTasks(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, http.StatusOK, s.app.TasksFiltered(
		r.URL.Query().Get("status"), r.URL.Query().Get("scope"),
	))
}

func (s *Server) adminDownloads(w http.ResponseWriter, _ *http.Request) {
	writeAPI(w, http.StatusOK, s.app.Downloads())
}

func (s *Server) adminProviderTest(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, http.StatusOK, s.app.ProviderStatuses(r.Context(), true))
}

func (s *Server) adminProviderTestOne(w http.ResponseWriter, r *http.Request) {
	status, ok := s.app.ProviderStatus(r.Context(), r.PathValue("id"), true)
	if !ok {
		writeAPIError(w, http.StatusNotFound, errors.New("字幕源不存在"))
		return
	}
	writeAPI(w, http.StatusOK, status)
}
