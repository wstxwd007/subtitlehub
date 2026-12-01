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

func TestAdminRoutesRequireSessionAndHealthRemainsPublic(t *testing.T){
 application,err:=app.Open(t.TempDir(),slog.New(slog.NewTextHandler(io.Discard,nil)));if err!=nil{t.Fatal(err)};defer application.Close()
 manager,err:=auth.Open(t.TempDir()+"/admin-auth.json");if err!=nil{t.Fatal(err)}
 if err:=manager.Initialize("correct horse battery staple");err!=nil{t.Fatal(err)}
 handler:=NewWithAuth(application,"test",nil,manager).Handler()
 health:=httptest.NewRecorder();handler.ServeHTTP(health,httptest.NewRequest(http.MethodGet,"/healthz",nil))
 if health.Code!=http.StatusOK{t.Fatalf("health endpoint status=%d",health.Code)}
 anonymous:=httptest.NewRecorder();handler.ServeHTTP(anonymous,httptest.NewRequest(http.MethodGet,"/api/admin/overview",nil))
 if anonymous.Code!=http.StatusUnauthorized{t.Fatalf("anonymous admin status=%d body=%s",anonymous.Code,anonymous.Body.String())}
 status:=httptest.NewRecorder();handler.ServeHTTP(status,httptest.NewRequest(http.MethodGet,"/api/auth/status",nil))
 if status.Code!=http.StatusOK||!strings.Contains(status.Body.String(),"\"initialized\":true"){t.Fatalf("auth status response: %d %s",status.Code,status.Body.String())}
 loginRequest:=httptest.NewRequest(http.MethodPost,"/api/auth/login",strings.NewReader(`{"password":"correct horse battery staple"}`));loginRequest.Header.Set("Content-Type","application/json")
 login:=httptest.NewRecorder();handler.ServeHTTP(login,loginRequest)
 if login.Code!=http.StatusOK{t.Fatalf("login status=%d body=%s",login.Code,login.Body.String())}
 cookies:=login.Result().Cookies();if len(cookies)!=1||cookies[0].Name!=adminSessionCookie||!cookies[0].HttpOnly||cookies[0].SameSite!=http.SameSiteStrictMode{t.Fatalf("unsafe session cookie: %+v",cookies)}
 authorizedRequest:=httptest.NewRequest(http.MethodGet,"/api/admin/overview",nil);authorizedRequest.AddCookie(cookies[0])
 authorized:=httptest.NewRecorder();handler.ServeHTTP(authorized,authorizedRequest)
 if authorized.Code!=http.StatusOK{t.Fatalf("authenticated admin status=%d body=%s",authorized.Code,authorized.Body.String())}
 logoutRequest:=httptest.NewRequest(http.MethodPost,"/api/auth/logout",nil);logoutRequest.AddCookie(cookies[0])
 logout:=httptest.NewRecorder();handler.ServeHTTP(logout,logoutRequest)
 if logout.Code!=http.StatusOK{t.Fatalf("logout status=%d",logout.Code)}
 revoked:=httptest.NewRecorder();handler.ServeHTTP(revoked,authorizedRequest)
 if revoked.Code!=http.StatusUnauthorized{t.Fatalf("revoked session status=%d",revoked.Code)}
}
