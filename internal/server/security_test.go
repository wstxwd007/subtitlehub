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

func newSecurityTestServer(t *testing.T)*Server{
 t.Helper()
 application,err:=app.Open(t.TempDir(),slog.New(slog.NewTextHandler(io.Discard,nil)));if err!=nil{t.Fatal(err)}
 t.Cleanup(func(){_ = application.Close()})
 manager,err:=auth.Open(t.TempDir()+"/admin-auth.json");if err!=nil{t.Fatal(err)}
 if err:=manager.Initialize("correct horse battery staple");err!=nil{t.Fatal(err)}
 return NewWithAuth(application,"test",nil,manager)
}

func TestTrustedProxyControlsForwardedHostAndHTTPS(t *testing.T){
 t.Setenv("SUBTITLEHUB_ALLOWED_HOSTS","subtitle.example.test")
 t.Setenv("SUBTITLEHUB_TRUSTED_PROXIES","127.0.0.1/32")
 server:=newSecurityTestServer(t)
 trusted:=httptest.NewRequest(http.MethodPost,"http://internal/api/auth/login",strings.NewReader(`{"password":"correct horse battery staple"}`))
 trusted.RemoteAddr="127.0.0.1:45000"
 trusted.Header.Set("Content-Type","application/json")
 trusted.Header.Set("X-Forwarded-Host","subtitle.example.test")
 trusted.Header.Set("X-Forwarded-Proto","https")
 trusted.Header.Set("Origin","https://subtitle.example.test")
 trustedResponse:=httptest.NewRecorder();server.Handler().ServeHTTP(trustedResponse,trusted)
 if trustedResponse.Code!=http.StatusOK{t.Fatalf("trusted proxy login returned %d: %s",trustedResponse.Code,trustedResponse.Body.String())}
 cookies:=trustedResponse.Result().Cookies()
 if len(cookies)!=1||!cookies[0].Secure{t.Fatalf("trusted HTTPS proxy did not set Secure cookie: %+v",cookies)}

 spoofed:=httptest.NewRequest(http.MethodPost,"http://subtitle.example.test/api/auth/login",strings.NewReader(`{"password":"correct horse battery staple"}`))
 spoofed.RemoteAddr="192.168.1.50:45001"
 spoofed.Header.Set("Content-Type","application/json")
 spoofed.Header.Set("X-Forwarded-Host","evil.example")
 spoofed.Header.Set("X-Forwarded-Proto","https")
 spoofed.Header.Set("Origin","http://subtitle.example.test")
 spoofedResponse:=httptest.NewRecorder();server.Handler().ServeHTTP(spoofedResponse,spoofed)
 if spoofedResponse.Code!=http.StatusOK{t.Fatalf("untrusted forwarded headers should be ignored, got %d: %s",spoofedResponse.Code,spoofedResponse.Body.String())}
 spoofedCookies:=spoofedResponse.Result().Cookies()
 if len(spoofedCookies)!=1||spoofedCookies[0].Secure{t.Fatalf("untrusted X-Forwarded-Proto incorrectly enabled Secure cookie: %+v",spoofedCookies)}
}

func TestLANHTTPAndHostOriginValidation(t *testing.T){
 server:=newSecurityTestServer(t)
 lan:=httptest.NewRequest(http.MethodPost,"http://192.168.1.30/api/auth/login",strings.NewReader(`{"password":"correct horse battery staple"}`))
 lan.Header.Set("Content-Type","application/json")
 lan.Header.Set("Origin","http://192.168.1.30")
 response:=httptest.NewRecorder();server.Handler().ServeHTTP(response,lan)
 if response.Code!=http.StatusOK{t.Fatalf("LAN HTTP login failed: %d %s",response.Code,response.Body.String())}
 cookies:=response.Result().Cookies()
 if len(cookies)!=1||cookies[0].Secure{t.Fatalf("LAN HTTP should use a non-Secure cookie: %+v",cookies)}

 badHost:=httptest.NewRequest(http.MethodGet,"http://attacker.example/api/auth/status",nil)
 badHostResponse:=httptest.NewRecorder();server.Handler().ServeHTTP(badHostResponse,badHost)
 if badHostResponse.Code!=http.StatusMisdirectedRequest{t.Fatalf("unapproved public Host returned %d",badHostResponse.Code)}

 badOrigin:=httptest.NewRequest(http.MethodPost,"http://127.0.0.1/api/auth/login",strings.NewReader(`{"password":"correct horse battery staple"}`))
 badOrigin.Header.Set("Content-Type","application/json");badOrigin.Header.Set("Origin","https://attacker.example")
 badOriginResponse:=httptest.NewRecorder();server.Handler().ServeHTTP(badOriginResponse,badOrigin)
 if badOriginResponse.Code!=http.StatusForbidden{t.Fatalf("cross-origin login returned %d",badOriginResponse.Code)}
}

func TestForceHTTPSRedirectsSafeRequestsButPreservesHealthcheck(t *testing.T){
 t.Setenv("SUBTITLEHUB_FORCE_HTTPS","true")
 server:=newSecurityTestServer(t)
 request:=httptest.NewRequest(http.MethodGet,"http://127.0.0.1/",nil)
 response:=httptest.NewRecorder();server.Handler().ServeHTTP(response,request)
 if response.Code!=http.StatusPermanentRedirect||!strings.HasPrefix(response.Header().Get("Location"),"https://127.0.0.1/"){t.Fatalf("HTTP request was not redirected: %d %q",response.Code,response.Header().Get("Location"))}
 health:=httptest.NewRecorder();server.Handler().ServeHTTP(health,httptest.NewRequest(http.MethodGet,"http://127.0.0.1/healthz",nil))
 if health.Code!=http.StatusOK{t.Fatalf("local health check blocked by HTTPS policy: %d",health.Code)}
}
