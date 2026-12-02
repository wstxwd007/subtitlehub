package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/auth"
)

func TestProviderCredentialAPINeverReturnsSecretValues(t *testing.T) {
	application, err := app.Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer application.Close()
	if err := application.UpdateProviderCredential("assrt", "token", "replace", "original-secret-canary"); err != nil {
		t.Fatal(err)
	}
	manager, err := auth.Open(t.TempDir() + "/admin-auth.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Initialize("correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
	handler := NewWithAuth(application, "test", nil, manager).Handler()
	loginRequest := localRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"password":"correct horse battery staple"}`))
	loginRequest.Header.Set("Content-Type", "application/json")
	loginRequest.Header.Set("Origin", "http://127.0.0.1")
	login := httptest.NewRecorder()
	handler.ServeHTTP(login, loginRequest)
	if login.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", login.Code, login.Body.String())
	}
	cookie := login.Result().Cookies()[0]
	var payload struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/api/admin/config", "/api/admin/providers/credentials"} {
		request := localRequest(http.MethodGet, path, nil)
		request.AddCookie(cookie)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s failed: %d %s", path, response.Code, response.Body.String())
		}
		if strings.Contains(response.Body.String(), "original-secret-canary") {
			t.Fatalf("%s leaked credential value", path)
		}
	}

	_, revision := application.ConfigurationSnapshot()
	replace := localRequest(http.MethodPut, "/api/admin/providers/assrt/credentials", strings.NewReader(fmt.Sprintf(`{"revision":%d,"field":"token","action":"replace","value":"replacement-secret-canary"}`, revision)))
	replace.Header.Set("Content-Type", "application/json")
	replace.Header.Set("Origin", "http://127.0.0.1")
	replace.Header.Set("X-CSRF-Token", payload.Data.CSRFToken)
	replace.AddCookie(cookie)
	replaced := httptest.NewRecorder()
	handler.ServeHTTP(replaced, replace)
	if replaced.Code != http.StatusOK {
		t.Fatalf("credential replace failed: %d %s", replaced.Code, replaced.Body.String())
	}
	if strings.Contains(replaced.Body.String(), "replacement-secret-canary") {
		t.Fatal("credential update response leaked replacement value")
	}
	if got := application.Configuration().Providers.ASSRT.Token; got != "replacement-secret-canary" {
		t.Fatalf("replacement not persisted: %q", got)
	}

	clear := localRequest(http.MethodPut, "/api/admin/providers/assrt/credentials", strings.NewReader(fmt.Sprintf(`{"revision":%d,"field":"token","action":"clear"}`, revision+1)))
	clear.Header.Set("Content-Type", "application/json")
	clear.Header.Set("Origin", "http://127.0.0.1")
	clear.Header.Set("X-CSRF-Token", payload.Data.CSRFToken)
	clear.AddCookie(cookie)
	cleared := httptest.NewRecorder()
	handler.ServeHTTP(cleared, clear)
	if cleared.Code != http.StatusOK {
		t.Fatalf("credential clear failed: %d %s", cleared.Code, cleared.Body.String())
	}
	if got := application.Configuration().Providers.ASSRT.Token; got != "" {
		t.Fatalf("credential was not cleared: %q", got)
	}
}
