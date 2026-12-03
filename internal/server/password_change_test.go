package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/auth"
)

func TestPasswordChangeHTTPRequiresOldPasswordAndConfirmation(t *testing.T) {
	application, err := app.Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	manager, err := auth.Open(t.TempDir() + "/admin-auth.json")
	if err != nil {
		t.Fatal(err)
	}
	const old = "correct horse battery staple"
	if err := manager.Initialize(old); err != nil {
		t.Fatal(err)
	}
	token, _, err := manager.Login("local", old)
	if err != nil {
		t.Fatal(err)
	}
	csrf, _ := manager.CSRF(token)
	handler := NewWithAuth(application, "test", nil, manager).Handler()
	const valid = `{"current_password":"correct horse battery staple","password":"new secure administrator password","confirm_password":"new secure administrator password"}`
	cases := []struct {
		name, body, origin, csrf, contentType string
		session                               bool
		want                                  int
	}{
		{"anonymous", valid, "http://127.0.0.1", csrf, "application/json", false, 401},
		{"csrf", valid, "http://127.0.0.1", "", "application/json", true, 403},
		{"origin", valid, "https://attacker.example", csrf, "application/json", true, 403},
		{"legacy", `{"password":"new secure administrator password"}`, "http://127.0.0.1", csrf, "application/json", true, 400},
		{"missing confirmation", `{"current_password":"correct horse battery staple","password":"new secure administrator password"}`, "http://127.0.0.1", csrf, "application/json", true, 400},
		{"mismatch", `{"current_password":"correct horse battery staple","password":"new secure administrator password","confirm_password":"different password"}`, "http://127.0.0.1", csrf, "application/json", true, 400},
		{"wrong old", strings.Replace(valid, old, "wrong current password", 1), "http://127.0.0.1", csrf, "application/json", true, 422},
		{"content type", valid, "http://127.0.0.1", csrf, "text/plain", true, 415},
		{"oversized", valid + strings.Repeat(" ", 25<<10), "http://127.0.0.1", csrf, "application/json", true, 400},
		{"valid", valid, "http://127.0.0.1", csrf, "application/json", true, 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := localRequest(http.MethodPost, "/api/auth/password", strings.NewReader(tc.body))
			request.Header.Set("Origin", tc.origin)
			request.Header.Set("X-CSRF-Token", tc.csrf)
			request.Header.Set("Content-Type", tc.contentType)
			if tc.session {
				request.AddCookie(&http.Cookie{Name: adminSessionCookie, Value: token})
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tc.want {
				t.Fatalf("status=%d want=%d", response.Code, tc.want)
			}
			if strings.Contains(response.Body.String(), old) || strings.Contains(response.Body.String(), "new secure administrator password") {
				t.Fatal("password leaked in response")
			}
			if tc.want != 200 && !manager.Validate(token) {
				t.Fatal("rejected request revoked session")
			}
			if tc.want == 200 {
				if manager.Validate(token) {
					t.Fatal("old session survived")
				}
				if cookies := response.Result().Cookies(); len(cookies) != 1 || cookies[0].MaxAge >= 0 {
					t.Fatal("session cookie not cleared")
				}
			}
		})
	}
}
