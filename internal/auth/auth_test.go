package auth

import (
 "errors"
 "fmt"
 "os"
 "path/filepath"
 "testing"
 "time"
)

func TestRecoveryReplacesCorruptState(t *testing.T){
 path:=filepath.Join(t.TempDir(),"admin.json")
 if err:=os.WriteFile(path,[]byte("{corrupt"),0600);err!=nil{t.Fatal(err)}
 if _,err:=Open(path);err==nil{t.Fatal("corrupt state was accepted")}
 recovery,err:=NewForRecovery(path);if err!=nil{t.Fatal(err)}
 if err:=recovery.ResetPassword("recovered secure password");err!=nil{t.Fatal(err)}
 restored,err:=Open(path);if err!=nil{t.Fatalf("recovered state did not reopen: %v",err)}
 if !restored.Initialized(){t.Fatal("recovered administrator is not initialized")}
 if _,_,err:=restored.Login("local","recovered secure password");err!=nil{t.Fatalf("recovered password rejected: %v",err)}
}

func TestReloadInvalidatesAllProcessSessions(t *testing.T){
 path:=filepath.Join(t.TempDir(),"admin.json")
 manager,err:=Open(path);if err!=nil{t.Fatal(err)}
 if err:=manager.Initialize("correct horse battery staple");err!=nil{t.Fatal(err)}
 token,_,err:=manager.Login("local","correct horse battery staple");if err!=nil{t.Fatal(err)}
 reloaded,err:=Open(path);if err!=nil{t.Fatal(err)}
 if reloaded.Validate(token){t.Fatal("session survived process restart")}
}

func TestSessionCacheCapacityIsBounded(t *testing.T){
 manager,err:=Open(filepath.Join(t.TempDir(),"admin.json"));if err!=nil{t.Fatal(err)}
 if err:=manager.Initialize("correct horse battery staple");err!=nil{t.Fatal(err)}
 manager.mu.Lock()
 for i:=0;i<maxSessions;i++{manager.sessions[fmt.Sprintf("session-%d",i)]=session{ExpiresAt:manager.now().Add(time.Hour),CSRFToken:"token"}}
 manager.mu.Unlock()
 if _,_,err:=manager.Login("client","correct horse battery staple");!errors.Is(err,ErrSessionCapacity){t.Fatalf("expected session capacity rejection, got %v",err)}
}
