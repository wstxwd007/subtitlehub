package server

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
)

var (
	diagnosticSecretPattern = regexp.MustCompile(`(?i)(authorization|api[-_ ]?key|token|password|cookie)["']?\s*[:=]\s*("[^"]*"|'[^']*'|[^\s,;]+)`)
	diagnosticBearerPattern = regexp.MustCompile(`(?i)bearer\s+[a-z0-9._~+/=-]+`)
	diagnosticQuerySecretPattern = regexp.MustCompile(`(?i)([?&](token|api_key|key|auth)=)[^&#\s]+`)
)

type uiRenderError struct {
	Section  string `json:"section"`
	EntityID string `json:"entity_id"`
	Message  string `json:"message"`
}

func (s *Server) adminUIRenderError(w http.ResponseWriter, r *http.Request) {
	var event uiRenderError
	if err := decodeJSON(r, &event); err != nil {
		writeAPIError(w, http.StatusBadRequest, err)
		return
	}
	event.Section = diagnosticText(event.Section, 40)
	event.EntityID = diagnosticText(event.EntityID, 240)
	event.Message = redactDiagnosticSecrets(diagnosticText(event.Message, 500))
	if event.Section == "" || event.EntityID == "" || event.Message == "" || strings.ContainsAny(event.Section, "\r\n") {
		writeAPIError(w, http.StatusBadRequest, errors.New("界面诊断事件无效"))
		return
	}
	s.logger.Error("WEB_UI_RENDER_ERROR", "section", event.Section, "entity_id", event.EntityID, "message", event.Message)
	writeAPI(w, http.StatusAccepted, map[string]bool{"logged": true})
}

func redactDiagnosticSecrets(value string) string {
	value = diagnosticBearerPattern.ReplaceAllString(value, "Bearer [REDACTED]")
	value = diagnosticQuerySecretPattern.ReplaceAllString(value, "${1}[REDACTED]")
	return diagnosticSecretPattern.ReplaceAllString(value, "${1}=[REDACTED]")
}
