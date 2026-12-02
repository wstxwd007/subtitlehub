package server

import (
 "encoding/json"
 "io"
 "log/slog"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"

 "github.com/wstxwd007/subtitlehub/internal/app"
 "github.com/wstxwd007/subtitlehub/internal/auth"
)

func localRequest(method,path string,body io.Reader)*http.Request{
 return httptest.NewRequest(method,"http://127.0.0.1"+path,body)
}

func TestAdminRoutesRequireSessionAndHealthRemainsPublic(t *testing.T){
 application,err:=app.Open(t.TempDir(),slog.New(slog.NewTextHandler(io.Discard,nil)));if err!=nil{t.Fatal(err)};defer application.Close()
 manager,err:=auth.Open(t.TempDir()+"/admin-auth.json");if err!=nil{t.Fatal(err)}
 if err:=manager.Initialize("correct horse battery staple");err!=nil{t.Fatal(err)}
 handler:=NewWithAuth(application,"test",nil,manager).Handler()
 health:=httptest.NewRecorder();handler.ServeHTTP(health,localRequest(http.MethodGet,"/healthz",nil))
 if health.Code!=http.StatusOK{t.Fatalf("health endpoint status=%d",health.Code)}
 anonymous:=httptest.NewRecorder();handler.ServeHTTP(anonymous,localRequest(http.MethodGet,"/api/admin/overview",nil))
 if anonymous.Code!=http.StatusUnauthorized{t.Fatalf("anonymous admin status=%d body=%s",anonymous.Code,anonymous.Body.String())}
 status:=httptest.NewRecorder();handler.ServeHTTP(status,localRequest(http.MethodGet,"/api/auth/status",nil))
 if status.Code!=http.StatusOK||!strings.Contains(status.Body.String(),"\"initialized\":true"){t.Fatalf("auth status response: %d %s",status.Code,status.Body.String())}
 loginRequest:=localRequest(http.MethodPost,"/api/auth/login",strings.NewReader(`{"password":"correct horse battery staple"}`))
 loginRequest.Header.Set("Content-Type","application/json");loginRequest.Header.Set("Origin","http://127.0.0.1")
 login:=httptest.NewRecorder();handler.ServeHTTP(login,loginRequest)
 if login.Code!=http.StatusOK{t.Fatalf("login status=%d body=%s",login.Code,login.Body.String())}
 cookies:=login.Result().Cookies();if len(cookies)!=1||cookies[0].Name!=adminSessionCookie||!cookies[0].HttpOnly||cookies[0].SameSite!=http.SameSiteStrictMode{t.Fatalf("unsafe session cookie: %+v",cookies)}
 var loginPayload struct{Data struct{CSRFToken string `json:"csrf_token"`} `json:"data"`}
 if err:=json.Unmarshal(login.Body.Bytes(),&loginPayload);err!=nil{t.Fatal(err)}
 if len(loginPayload.Data.CSRFToken)!=64{t.Fatalf("missing CSRF token in login response: %s",login.Body.String())}
 authorizedRequest:=localRequest(http.MethodGet,"/api/admin/overview",nil);authorizedRequest.AddCookie(cookies[0])
 authorized:=httptest.NewRecorder();handler.ServeHTTP(authorized,authorizedRequest)
 if authorized.Code!=http.StatusOK{t.Fatalf("authenticated admin status=%d body=%s",authorized.Code,authorized.Body.String())}
 writeWithoutCSRF:=localRequest(http.MethodPost,"/api/admin/scan",strings.NewReader(`{}`));writeWithoutCSRF.AddCookie(cookies[0]);writeWithoutCSRF.Header.Set("Origin","http://127.0.0.1")
 writeDenied:=httptest.NewRecorder();handler.ServeHTTP(writeDenied,writeWithoutCSRF)
 if writeDenied.Code!=http.StatusForbidden{t.Fatalf("admin mutation without CSRF returned %d",writeDenied.Code)}
 noCSRF:=localRequest(http.MethodPost,"/api/auth/logout",nil);noCSRF.AddCookie(cookies[0]);noCSRF.Header.Set("Origin","http://127.0.0.1")
 denied:=httptest.NewRecorder();handler.ServeHTTP(denied,noCSRF)
 if denied.Code!=http.StatusForbidden{t.Fatalf("logout without CSRF returned %d",denied.Code)}
 logoutRequest:=localRequest(http.MethodPost,"/api/auth/logout",nil);logoutRequest.AddCookie(cookies[0]);logoutRequest.Header.Set("Origin","http://127.0.0.1");logoutRequest.Header.Set("X-CSRF-Token",loginPayload.Data.CSRFToken)
 logout:=httptest.NewRecorder();handler.ServeHTTP(logout,logoutRequest)
 if logout.Code!=http.StatusOK{t.Fatalf("logout status=%d body=%s",logout.Code,logout.Body.String())}
 revoked:=httptest.NewRecorder();handler.ServeHTTP(revoked,authorizedRequest)
 if revoked.Code!=http.StatusUnauthorized{t.Fatalf("revoked session status=%d",revoked.Code)}
}

func TestLoginRejectsCrossOrigin(t *testing.T){
 application,err:=app.Open(t.TempDir(),slog.New(slog.NewTextHandler(io.Discard,nil)));if err!=nil{t.Fatal(err)};defer application.Close()
 manager,err:=auth.Open(t.TempDir()+"/admin-auth.json");if err!=nil{t.Fatal(err)}
 if err:=manager.Initialize("correct horse battery staple");err!=nil{t.Fatal(err)}
 request:=localRequest(http.MethodPost,"/api/auth/login",strings.NewReader(`{"password":"correct horse battery staple"}`))
 request.Header.Set("Content-Type","application/json");request.Header.Set("Origin","https://attacker.example")
 response:=httptest.NewRecorder();NewWithAuth(application,"test",nil,manager).Handler().ServeHTTP(response,request)
 if response.Code!=http.StatusForbidden{t.Fatalf("cross-origin login returned %d",response.Code)}
}
