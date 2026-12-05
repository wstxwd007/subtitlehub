package main

import (
 "context"
 _ "embed"
	"encoding/json"
 "errors"
 "fmt"
 "log/slog"
 "net"
 "net/http"
 "os"
 "os/signal"
 "path/filepath"
 "strings"
 "syscall"
 "time"

 "github.com/wstxwd007/subtitlehub/internal/app"
 "github.com/wstxwd007/subtitlehub/internal/auth"
	"github.com/wstxwd007/subtitlehub/internal/credentials"
	"github.com/wstxwd007/subtitlehub/internal/store"
 "github.com/wstxwd007/subtitlehub/internal/server"
 "golang.org/x/term"
)

//go:embed VERSION
var sourceVersion string

// Release builds override version through the linker.
var version string

func main() {
 if version == "" { version = strings.TrimSpace(sourceVersion) }
 if len(os.Args)>1 && os.Args[1]=="admin" {
  if err:=runAdminCommand(os.Args[2:]);err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(1)}
  return
 }
 logger:=newLogger()
 if location,err:=time.LoadLocation(env("TZ","Asia/Shanghai"));err==nil{time.Local=location}
 dataDir:=env("SUBTITLEHUB_DATA_DIR","/data")
 authManager,err:=auth.Open(filepath.Join(dataDir,"admin-auth.json"))
 if err!=nil{logger.Error("管理员认证状态不可用，拒绝无认证启动","error",err);os.Exit(1)}
 application,err:=app.Open(dataDir,logger)
 if err!=nil{logger.Error("启动失败","error",err);os.Exit(1)}
 defer application.Close()
 rootContext,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM);defer stop()
 application.Start(rootContext)
 // Emit a short-lived bootstrap capability only once, directly to the local
 // operator console (including Docker logs), independent of log level.
 if !authManager.Initialized() && strings.EqualFold(env("SUBTITLEHUB_WEB_SETUP","true"),"true") {
  if code,setupErr:=authManager.BeginSetup();setupErr==nil {
   fmt.Fprintf(os.Stderr,"SUBTITLEHUB_SETUP_CODE=%s (valid for 30 minutes; keep private; restart to renew)\n",code)
  } else { logger.Warn("网页初始化不可用，请使用本地管理员 CLI") }
 }
 handler:=server.NewWithAuth(application,version,logger,authManager).Handler()
 httpServer:=&http.Server{
  Addr:env("SUBTITLEHUB_LISTEN",":19036"),Handler:handler,
  ReadHeaderTimeout:10*time.Second,ReadTimeout:60*time.Second,WriteTimeout:90*time.Second,IdleTimeout:120*time.Second,MaxHeaderBytes:1<<20,
  BaseContext:func(net.Listener)context.Context{return rootContext},
 }
 serverErrors:=make(chan error,1)
 go func(){logger.Info("SubtitleHub 已启动","version",version,"listen",httpServer.Addr);serverErrors<-httpServer.ListenAndServe()}()
 select{
 case <-rootContext.Done():
  shutdownContext,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
  if err:=httpServer.Shutdown(shutdownContext);err!=nil{logger.Error("服务关闭超时","error",err)}
 case err:=<-serverErrors:
  if !errors.Is(err,http.ErrServerClosed){logger.Error("HTTP 服务异常退出","error",err);return}
 }
 logger.Info("SubtitleHub 已停止")
}

func runAdminCommand(args []string) error {
 if len(args)<1{return errors.New("usage: subtitlehub admin <init|reset-password> [--data-dir /data]")}
 operation:=args[0]
 dataDir:=env("SUBTITLEHUB_DATA_DIR","/data")
 backupPath:=""
 destinationPath:=""
 for i:=1;i<len(args);i++{
  if args[i]=="--data-dir"&&i+1<len(args){dataDir=args[i+1];i++}else if args[i]=="--backup"&&i+1<len(args){backupPath=args[i+1];i++}else if args[i]=="--destination"&&i+1<len(args){destinationPath=args[i+1];i++}else{return fmt.Errorf("unknown admin argument %q",args[i])}
 }
 if operation=="rotate-provider-key" {
  if backupPath!=""||destinationPath!="" { return errors.New("backup/destination flags are not valid with key rotation") }
  application,err:=app.Open(dataDir,newLogger());if err!=nil{return fmt.Errorf("open application for key rotation: %w",err)}
  rotateErr:=application.RotateProviderCredentialKey()
  closeErr:=application.Close()
  if rotateErr!=nil{return rotateErr};return closeErr
 }
 if operation=="backup" {
  if destinationPath=="" { return errors.New("usage: subtitlehub admin backup --destination /data/backups/state.db [--data-dir /data]") }
  if backupPath!="" { return errors.New("--backup is not valid with admin backup") }
  state,err:=store.BackupDatabaseOnline(filepath.Join(dataDir,"subtitlehub.db"),destinationPath)
  if err!=nil{return fmt.Errorf("create consistent SQLite backup: %w",err)}
  requiredKeyIDs:=[]string{}
  encrypted:=credentials.ContainsEncrypted(state.Providers)||credentials.IsEncryptedValue(state.Settings.ProxyURL)
  plaintext:=credentials.ContainsPlaintext(state.Providers)||credentials.IsPlaintextValue(state.Settings.ProxyURL)
  if encrypted {
   keyManager,openErr:=credentials.Open(filepath.Join(dataDir,"provider-keys.json"),true)
   if openErr!=nil{os.Remove(destinationPath);return fmt.Errorf("backup keyring validation failed: %w",openErr)}
   if _,openErr=keyManager.OpenSettings(state.Providers);openErr!=nil{os.Remove(destinationPath);return fmt.Errorf("backup Provider credential validation failed: %w",openErr)}
   if _,openErr=keyManager.OpenProxyURL(state.Settings.ProxyURL);openErr!=nil{os.Remove(destinationPath);return fmt.Errorf("backup proxy credential validation failed: %w",openErr)}
   requiredKeyIDs=keyManager.RequiredKeyIDsForState(state)
  }
  manifest:=struct{
   FormatVersion int `json:"format_version"`
   StateVersion int `json:"state_version"`
   RequiredKeyIDs []string `json:"required_key_ids"`
   PlaintextCredentials bool `json:"plaintext_credentials"`
  }{1,state.Version,requiredKeyIDs,plaintext}
  manifestBytes,err:=json.Marshal(manifest);if err!=nil{os.Remove(destinationPath);return err}
  if err:=writeExclusiveAtomic(destinationPath+".manifest.json",manifestBytes,0o600);err!=nil{os.Remove(destinationPath);return fmt.Errorf("write backup manifest: %w",err)}
  return nil
 }
 if destinationPath!="" { return errors.New("--destination is only valid with admin backup") }
 if operation=="restore" {
  if backupPath=="" { return errors.New("usage: subtitlehub admin restore --backup /data/backups/state.db [--data-dir /data]") }
  if err:=credentials.ValidateBackupKeyVersions(backupPath+".manifest.json",filepath.Join(dataDir,"provider-keys.json"));err!=nil{return fmt.Errorf("backup key-version validation failed; refusing restore: %w",err)}
  restoredState,err:=store.ReadState(backupPath)
  if err!=nil{return fmt.Errorf("backup integrity/state validation failed; refusing restore: %w",err)}
  if credentials.ContainsEncrypted(restoredState.Providers)||credentials.IsEncryptedValue(restoredState.Settings.ProxyURL) {
   keyManager,err:=credentials.Open(filepath.Join(dataDir,"provider-keys.json"),true)
   if err!=nil{return fmt.Errorf("backup encryption key validation failed; refusing restore: %w",err)}
   if _,err:=keyManager.OpenSettings(restoredState.Providers);err!=nil{return fmt.Errorf("backup Provider credential decryption failed; refusing restore: %w",err)}
   if _,err:=keyManager.OpenProxyURL(restoredState.Settings.ProxyURL);err!=nil{return fmt.Errorf("backup proxy credential decryption failed; refusing restore: %w",err)}
  }
  return store.RestoreDatabase(filepath.Join(dataDir,"subtitlehub.db"),backupPath)
 }
 if backupPath!="" { return errors.New("--backup is only valid with admin restore") }
 if !term.IsTerminal(int(os.Stdin.Fd())){return errors.New("administrator password input requires an interactive local terminal")}
 statePath:=filepath.Join(dataDir,"admin-auth.json")
 manager,err:=auth.Open(statePath)
 if err!=nil {
  if operation!="reset-password" { return fmt.Errorf("administrator authentication state is unreadable; refusing initialization: %w",err) }
  manager,err=auth.NewForRecovery(statePath)
  if err!=nil{return fmt.Errorf("prepare local password recovery: %w",err)}
 }
 if operation!="init"&&operation!="reset-password"{return fmt.Errorf("unknown admin operation %q",operation)}
 if operation=="init"&&manager.Initialized(){return errors.New("administrator is already initialized; use reset-password for local recovery")}
 fmt.Fprint(os.Stderr,"New administrator password (12+ characters): ")
 first,err:=term.ReadPassword(int(os.Stdin.Fd()));fmt.Fprintln(os.Stderr);if err!=nil{return fmt.Errorf("read password: %w",err)}
 fmt.Fprint(os.Stderr,"Confirm password: ")
 second,err:=term.ReadPassword(int(os.Stdin.Fd()));fmt.Fprintln(os.Stderr);if err!=nil{return fmt.Errorf("confirm password: %w",err)}
 if string(first)!=string(second){return errors.New("password confirmation does not match")}
 if operation=="init"{err=manager.Initialize(string(first))}else{err=manager.ResetPassword(string(first))}
 if err!=nil{return err}
 fmt.Fprintln(os.Stdout,"Administrator credential updated. Existing sessions are revoked.")
 return nil
}

func newLogger()*slog.Logger{
 level:=slog.LevelInfo
 switch strings.ToLower(os.Getenv("SUBTITLEHUB_LOG_LEVEL")){case "debug":level=slog.LevelDebug;case "warn":level=slog.LevelWarn;case "error":level=slog.LevelError}
 options:=&slog.HandlerOptions{Level:level}
 if strings.EqualFold(os.Getenv("SUBTITLEHUB_LOG_FORMAT"),"json"){return slog.New(slog.NewJSONHandler(os.Stdout,options))}
 return slog.New(slog.NewTextHandler(os.Stdout,options))
}
func env(key,fallback string)string{if value:=strings.TrimSpace(os.Getenv(key));value!=""{return value};return fallback}

func writeExclusiveAtomic(path string,data []byte,mode os.FileMode) error {
	dir:=filepath.Dir(path)
	if err:=os.MkdirAll(dir,0o700);err!=nil{return err}
	tmp,err:=os.CreateTemp(dir,".subtitlehub-manifest-*")
	if err!=nil{return err}
	name:=tmp.Name()
	defer os.Remove(name)
	if err:=tmp.Chmod(mode);err!=nil{tmp.Close();return err}
	if _,err:=tmp.Write(data);err!=nil{tmp.Close();return err}
	if err:=tmp.Sync();err!=nil{tmp.Close();return err}
	if err:=tmp.Close();err!=nil{return err}
	if err:=os.Link(name,path);err!=nil{return fmt.Errorf("backup manifest already exists or cannot be created: %w",err)}
	if err:=os.Remove(name);err!=nil{os.Remove(path);return err}
	d,err:=os.Open(dir);if err!=nil{os.Remove(path);return err}
	defer d.Close()
	return d.Sync()
}
