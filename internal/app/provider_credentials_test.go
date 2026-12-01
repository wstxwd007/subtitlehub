package app

import (
 "errors"
 "io"
 "log/slog"
 "testing"

 "github.com/wstxwd007/subtitlehub/internal/model"
)

func TestProviderCredentialReplaceClearAndCustom(t *testing.T){
 application,err:=Open(t.TempDir(),slog.New(slog.NewTextHandler(io.Discard,nil)));if err!=nil{t.Fatal(err)};defer application.Close()
 if err:=application.UpdateProviderCredential("assrt","token","replace","assrt-secret-canary");err!=nil{t.Fatal(err)}
 if got:=application.Configuration().Providers.ASSRT.Token;got!="assrt-secret-canary"{t.Fatalf("ASSRT token not persisted: %q",got)}
 if err:=application.UpdateProviderCredential("assrt","token","clear","");err!=nil{t.Fatal(err)}
 if got:=application.Configuration().Providers.ASSRT.Token;got!=""{t.Fatalf("ASSRT token not cleared: %q",got)}

 config:=application.Configuration()
 config.Providers.Custom=append(config.Providers.Custom,model.CustomProviderSettings{ID:"custom-os",Name:"Custom OpenSubtitles",Type:"opensubtitles",BaseURL:"https://api.opensubtitles.com/api/v1"})
 if err:=application.UpdateConfiguration(config);err!=nil{t.Fatal(err)}
 if err:=application.UpdateProviderCredential("custom-os","api_key","replace","custom-api-key-canary");err!=nil{t.Fatal(err)}
 if got:=application.Configuration().Providers.Custom[0].APIKey;got!="custom-api-key-canary"{t.Fatalf("custom API key not persisted: %q",got)}
 config=application.Configuration()
 config.Providers.Custom[0].Type="assrt"
 config.Providers.Custom[0].BaseURL="https://api.assrt.net"
 if err:=application.UpdateConfiguration(config);err!=nil{t.Fatal(err)}
 custom:=application.Configuration().Providers.Custom[0]
 if custom.APIKey!=""||custom.Password!=""||custom.Token!=""{t.Fatalf("type change retained incompatible credentials: %+v",custom)}
}

func TestProviderCredentialRejectsMaskedAndInvalidValues(t *testing.T){
 application,err:=Open(t.TempDir(),slog.New(slog.NewTextHandler(io.Discard,nil)));if err!=nil{t.Fatal(err)};defer application.Close()
 for _,value:=range []string{"********","••••••••","[REDACTED]","   "}{
  if err:=application.UpdateProviderCredential("assrt","token","replace",value);err==nil{t.Errorf("masked/blank value %q was accepted",value)}
 }
 if err:=application.UpdateProviderCredential("assrt","cookie","replace","some-secret");err==nil{t.Fatal("invalid field accepted")}
 if err:=application.UpdateProviderCredential("missing","token","replace","some-secret");err==nil{t.Fatal("unknown provider accepted")}
 if err:=application.UpdateProviderCredential("assrt","token","clear","non-empty");err==nil{t.Fatal("clear accepted a submitted value")}
}

func TestProviderCredentialConcurrentRevisionConflict(t *testing.T){
 application,err:=Open(t.TempDir(),slog.New(slog.NewTextHandler(io.Discard,nil)));if err!=nil{t.Fatal(err)};defer application.Close()
 stale,revision:=application.ConfigurationSnapshot()
 if err:=application.UpdateProviderCredential("assrt","token","replace","current-secret-canary");err!=nil{t.Fatal(err)}
 if err:=application.updateConfiguration(stale,&revision,nil);!errors.Is(err,ErrConfigurationConflict){t.Fatalf("stale config update should conflict, got %v",err)}
 if got:=application.Configuration().Providers.ASSRT.Token;got!="current-secret-canary"{t.Fatalf("stale update overwrote credential: %q",got)}
}
