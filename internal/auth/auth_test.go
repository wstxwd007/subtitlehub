package auth

import (
 "errors"
 "fmt"
 "os"
 "path/filepath"
 "testing"
 "time"
)

func TestInitializeLoginAndReload(t *testing.T){
 path:=filepath.Join(t.TempDir(),"state","admin.json")
 m,err:=Open(path);if err!=nil{t.Fatal(err)}
 if m.Initialized(){t.Fatal("unexpected initialized state")}
 if err:=m.Initialize("correct horse battery staple");err!=nil{t.Fatal(err)}
 if err:=m.Initialize("another secure password");!errors.Is(err,ErrAlreadyInitialized){t.Fatalf("expected already initialized, got %v",err)}
 token,expires,err:=m.Login("127.0.0.1","correct horse battery staple");if err!=nil{t.Fatal(err)}
 if !expires.After(time.Now())||!m.Validate(token){t.Fatal("expected valid session")}
 m.Logout(token);if m.Validate(token){t.Fatal("session remained valid after logout")}
 reloaded,err:=Open(path);if err!=nil{t.Fatal(err)}
 if !reloaded.Initialized(){t.Fatal("credential was not persisted")}
 info,err:=os.Stat(path);if err!=nil{t.Fatal(err)}
 if info.Mode().Perm()!=0600{t.Fatalf("credential mode = %o",info.Mode().Perm())}
}
func TestLoginRateLimit(t *testing.T){
 m,err:=Open(filepath.Join(t.TempDir(),"admin.json"));if err!=nil{t.Fatal(err)}
 if err:=m.Initialize("correct horse battery staple");err!=nil{t.Fatal(err)}
 for i:=0;i<loginLimit;i++{if _,_,err:=m.Login("client","wrong password");!errors.Is(err,ErrInvalidCredentials){t.Fatalf("attempt %d: %v",i,err)}}
 if _,_,err:=m.Login("client","correct horse battery staple");!errors.Is(err,ErrRateLimited){t.Fatalf("expected rate limit, got %v",err)}
}
func TestBoundedLoginAttemptCache(t *testing.T){
 m,err:=Open(filepath.Join(t.TempDir(),"admin.json"));if err!=nil{t.Fatal(err)}
 now:=m.now()
 m.mu.Lock()
 for i:=0;i<maxLoginClients+10;i++{m.attempts[fmt.Sprintf("client-%d",i)]=loginAttempt{StartedAt:now,Count:1}}
 m.evictOldestAttemptLocked()
 count:=len(m.attempts)
 m.mu.Unlock()
 if count>maxLoginClients{t.Fatalf("attempt cache grew to %d",count)}
}
func TestPasswordChangeRevokesSessions(t *testing.T){
 m,err:=Open(filepath.Join(t.TempDir(),"admin.json"));if err!=nil{t.Fatal(err)}
 if err:=m.Initialize("correct horse battery staple");err!=nil{t.Fatal(err)}
 token,_,err:=m.Login("client","correct horse battery staple");if err!=nil{t.Fatal(err)}
 if err:=m.ChangePassword(token,"a different secure password");err!=nil{t.Fatal(err)}
 if m.Validate(token){t.Fatal("password change did not revoke session")}
 if _,_,err:=m.Login("client","correct horse battery staple");!errors.Is(err,ErrInvalidCredentials){t.Fatalf("old password accepted: %v",err)}
 if _,_,err:=m.Login("client","a different secure password");err!=nil{t.Fatalf("new password rejected: %v",err)}
}
func TestCorruptCredentialFailsClosed(t *testing.T){
 path:=filepath.Join(t.TempDir(),"admin.json")
 if err:=os.WriteFile(path,[]byte("{broken"),0600);err!=nil{t.Fatal(err)}
 if _,err:=Open(path);err==nil{t.Fatal("corrupt auth state accepted")}
}
func TestExpiredSessionCleanup(t *testing.T){
 m,err:=Open(filepath.Join(t.TempDir(),"admin.json"));if err!=nil{t.Fatal(err)}
 if err:=m.Initialize("correct horse battery staple");err!=nil{t.Fatal(err)}
 token,_,err:=m.Login("client","correct horse battery staple");if err!=nil{t.Fatal(err)}
 m.mu.Lock();m.sessions[tokenDigest(token)]=session{ExpiresAt:m.now().Add(-time.Second)};m.cleanupLocked(m.now());count:=len(m.sessions);m.mu.Unlock()
 if count!=0{t.Fatalf("expired session remained: %d",count)}
}
