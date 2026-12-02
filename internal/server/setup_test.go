package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/auth"
)

func TestWebSetupRouteLifecycle(t *testing.T) {
	manager, err := auth.Open(filepath.Join(t.TempDir(), "admin-auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	code, err := manager.BeginSetup()
	if err != nil {
		t.Fatal(err)
	}
	handler := NewWithAuth(nil, "test", nil, manager).Handler()
	request := func(method, path, origin, contentType, body string) *httptest.ResponseRecorder {
		req := localRequest(method, path, strings.NewReader(body))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	const origin = "http://127.0.0.1"
	const password = "correct horse battery staple"
	payload := func(c, p, confirm string) string {
		b, e := json.Marshal(map[string]string{"code": c, "password": p, "confirm_password": confirm})
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	body := payload(code, password, password)
	status := request("GET", "/api/auth/status", "", "", "")
	if status.Code != 200 || !strings.Contains(status.Body.String(), `"setup_available":true`) || strings.Contains(status.Body.String(), code) {
		t.Fatal("setup status incorrect or leaked code")
	}
	cases := []struct {
		name, method, path, origin, contentType, body string
		want                                          int
	}{
		{"anonymous admin", "GET", "/api/admin/config", "", "", "", 401},
		{"cross origin", "POST", "/api/auth/setup", "https://attacker.example", "application/json", body, 403},
		{"missing origin", "POST", "/api/auth/setup", "", "application/json", body, 403},
		{"wrong content type", "POST", "/api/auth/setup", origin, "text/plain", body, 415},
		{"wrong method", "GET", "/api/auth/setup", "", "", "", 404},
		{"unknown route", "POST", "/api/auth/setup/extra", origin, "application/json", body, 404},
		{"oversized", "POST", "/api/auth/setup", origin, "application/json", strings.Repeat("x", 9000), 400},
		{"unknown field", "POST", "/api/auth/setup", origin, "application/json", `{"unknown":true}`, 400},
		{"mismatch", "POST", "/api/auth/setup", origin, "application/json", payload(code, password, "different"), 400},
		{"invalid code", "POST", "/api/auth/setup", origin, "application/json", payload("bad", password, password), 401},
		{"weak password", "POST", "/api/auth/setup", origin, "application/json", payload(code, "short", "short"), 400},
		{"success", "POST", "/api/auth/setup", origin, "application/json", body, 200},
		{"replay", "POST", "/api/auth/setup", origin, "application/json", body, 409},
		{"anonymous admin after setup", "GET", "/api/admin/config", "", "", "", 401},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := request(c.method, c.path, c.origin, c.contentType, c.body)
			if res.Code != c.want {
				t.Fatalf("status=%d want=%d body=%s", res.Code, c.want, res.Body.String())
			}
			if strings.Contains(res.Body.String(), code) || strings.Contains(res.Body.String(), password) {
				t.Fatal("secret returned")
			}
			if len(res.Result().Cookies()) != 0 {
				t.Fatal("setup route issued session")
			}
		})
	}
	status = request("GET", "/api/auth/status", "", "", "")
	if !strings.Contains(status.Body.String(), `"initialized":true`) || !strings.Contains(status.Body.String(), `"setup_available":false`) {
		t.Fatal("setup did not close")
	}
	login := request("POST", "/api/auth/login", origin, "application/json", `{"password":"correct horse battery staple"}`)
	if login.Code != http.StatusOK || len(login.Result().Cookies()) != 1 {
		t.Fatal("normal login failed")
	}
}
