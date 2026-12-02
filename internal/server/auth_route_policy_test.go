package server

import (
 "encoding/json"
 "io"
 "log/slog"
 "net/http"
 "net/http/httptest"
 "testing"

 "github.com/wstxwd007/subtitlehub/internal/app"
 "github.com/wstxwd007/subtitlehub/internal/auth"
)

func TestRouteInventoryDefaultsToAdminSession(t *testing.T) {
 application,err:=app.Open(t.TempDir(),slog.New(slog.NewTextHandler(io.Discard,nil)));if err!=nil{t.Fatal(err)};defer application.Close()
 manager,err:=auth.Open(t.TempDir()+"/admin-auth.json");if err!=nil{t.Fatal(err)}
 if err:=manager.Initialize("correct horse battery staple");err!=nil{t.Fatal(err)}
 handler:=NewWithAuth(application,"test",nil,manager).Handler()
 routes:=[]struct{method,path string}{
  {"GET","/api/admin/overview"},{"GET","/api/admin/config"},{"PUT","/api/admin/config"},{"POST","/api/admin/search"},
  {"GET","/api/admin/media"},{"POST","/api/admin/media/refresh"},{"GET","/api/admin/media/refresh"},{"GET","/api/admin/media/image"},
  {"GET","/api/admin/directories"},{"POST","/api/admin/media/download"},{"POST","/api/admin/media/bluray/select-playlist"},
  {"POST","/api/admin/media/save"},{"POST","/api/admin/media/upload"},{"POST","/api/admin/media/ignore"},
  {"POST","/api/admin/media/browser-event"},{"POST","/api/admin/ui/render-error"},{"GET","/api/admin/subtitles"},
  {"POST","/api/admin/subtitles/delete"},{"POST","/api/admin/download"},{"POST","/api/admin/scan"},
  {"GET","/api/admin/tasks"},{"GET","/api/admin/downloads"},{"POST","/api/admin/providers/test"},
  {"POST","/api/admin/providers/assrt/test"},{"GET","/api/admin/providers/credentials"},{"PUT","/api/admin/providers/assrt/credentials"},
 }
 for _,route:=range routes{
  request:=localRequest(route.method,route.path,nil)
  if isUnsafeMethod(route.method){request.Header.Set("Origin","http://127.0.0.1")}
  response:=httptest.NewRecorder();handler.ServeHTTP(response,request)
  if response.Code!=http.StatusUnauthorized{t.Errorf("%s %s returned %d, want 401",route.method,route.path,response.Code)}
 }
 for _,path:=range []string{"/api/future-sensitive","/v1/future-sensitive"}{
  response:=httptest.NewRecorder();handler.ServeHTTP(response,localRequest(http.MethodGet,path,nil))
  if response.Code!=http.StatusNotFound{t.Errorf("unknown API %s returned %d, want 404",path,response.Code)}
 }
}

func TestHealthEndpointIsMinimal(t *testing.T){
 application,err:=app.Open(t.TempDir(),slog.New(slog.NewTextHandler(io.Discard,nil)));if err!=nil{t.Fatal(err)};defer application.Close()
 response:=httptest.NewRecorder();NewWithAuth(application,"private-version",nil,nil).Handler().ServeHTTP(response,localRequest(http.MethodGet,"/healthz",nil))
 if response.Code!=http.StatusOK{t.Fatalf("health status=%d",response.Code)}
 var body map[string]any
 if err:=json.Unmarshal(response.Body.Bytes(),&body);err!=nil{t.Fatal(err)}
 if len(body)!=1||body["status"]!="ok"{t.Fatalf("health response not minimal: %#v",body)}
 if response.Header().Get("X-SubtitleHub-Version")!=""||response.Header().Get("X-SubtitleHub-Web-Bundle")!=""{t.Fatal("health response exposed version metadata")}
}
