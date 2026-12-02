package app

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/model"
)
func TestProviderCredentialReplaceClearAndCustom(t *testing.T){
 application,err:=Open(t.TempDir(),slog.New(slog.NewTextHandler(io.Discard,nil)));if err!=nil{t.Fatal(err)};defer application.Close()
 if err:=application.UpdateProviderCredential("assrt","token","replace","assrt-secret-canary");err!=nil{t.Fatal(err)}
 if got:=application.Configuration().Providers.ASSRT.Token;got!="assrt-secret-canary"{t.Fatalf("ASSRT token not persisted: %q",got)}
 if err:=application.UpdateProviderCredential("assrt","token","clear","");err!=nil{t.Fatal(err)}
 if err:=application.UpdateProviderCredential("opensubtitles","username","replace","opensubtitles-user-canary");err!=nil{t.Fatal(err)}
 if got:=application.Configuration().Providers.OpenSubtitles.Username;got!="opensubtitles-user-canary"{t.Fatalf("OpenSubtitles username not stored: %q",got)}
 if got:=application.Configuration().Providers.ASSRT.Token;got!=""{t.Fatalf("ASSRT token not cleared: %q",got)}

 config:=application.Configuration()
 config.Providers.Custom=append(config.Providers.Custom,model.CustomProviderSettings{ID:"custom-os",Name:"Custom OpenSubtitles",Type:"opensubtitles",BaseURL:"https://api.opensubtitles.com/api/v1"})
 if err:=application.UpdateConfiguration(config);err!=nil{t.Fatal(err)}
 if err:=application.UpdateProviderCredential("custom-os","api_key","replace","custom-api-key-canary");err!=nil{t.Fatal(err)}
 if err:=application.UpdateProviderCredential("custom-os","username","replace","custom-user-canary");err!=nil{t.Fatal(err)}
 if got:=application.Configuration().Providers.Custom[0].APIKey;got!="custom-api-key-canary"{t.Fatalf("custom API key not persisted: %q",got)}
 config=application.Configuration()
 config.Providers.Custom[0].Cookie="custom-cookie-canary"
 config.Providers.Custom[0].Token="custom-token-canary"
 config.Providers.Custom[0].Password="custom-password-canary"
 if err:=application.UpdateConfiguration(config);err!=nil{t.Fatal(err)}
 config=application.Configuration()
 config.Providers.Custom[0].Type="assrt"
 config.Providers.Custom[0].BaseURL="https://api.assrt.net"
 if err:=application.UpdateConfiguration(config);err!=nil{t.Fatal(err)}
 custom:=application.Configuration().Providers.Custom[0]
 if custom.APIKey!=""||custom.Password!=""||custom.Token!=""||custom.Username!=""{t.Fatalf("type change retained incompatible credentials: %+v",custom)}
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


func TestProviderCredentialsAreEncryptedAtRestAndBackupDeclaresKeyVersions(t *testing.T) {
	root := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	application, err := Open(root, logger)
	if err != nil { t.Fatal(err) }
	if err := application.UpdateProviderCredential("assrt", "token", "replace", "plaintext-provider-canary"); err != nil { t.Fatal(err) }
	config := application.Configuration()
	config.Settings.ProxyURL = "http://proxy-user-canary:proxy-password-canary@proxy.example:8080?token=proxy-token-canary"
	if err := application.UpdateConfiguration(config); err != nil { t.Fatal(err) }

	raw, found, err := application.store.Load()
	if err != nil || !found { t.Fatalf("load persisted state: found=%v err=%v", found, err) }
	if !strings.HasPrefix(raw.Providers.ASSRT.Token, "shcred:v1:") { t.Fatal("provider token is not encrypted in SQLite state") }
	if !strings.HasPrefix(raw.Settings.ProxyURL, "shcred:v1:") { t.Fatal("proxy credentials are not encrypted in SQLite state") }
	databaseBytes, err := os.ReadFile(filepath.Join(root, "subtitlehub.db"))
	if err != nil { t.Fatal(err) }
	for _, secret := range []string{"plaintext-provider-canary","proxy-user-canary","proxy-password-canary","proxy-token-canary"} { if strings.Contains(string(databaseBytes), secret) { t.Fatalf("plaintext credential %q found in SQLite database",secret) } }

	backupPath := filepath.Join(root, "backups", "encrypted.db")
	if err := application.BackupTo(backupPath); err != nil { t.Fatal(err) }
	manifestBytes, err := os.ReadFile(backupPath + ".manifest.json")
	if err != nil { t.Fatal(err) }
	var manifest struct {
		RequiredKeyIDs []string `json:"required_key_ids"`
		PlaintextCredentials bool `json:"plaintext_credentials"`
	}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil { t.Fatal(err) }
	if manifest.PlaintextCredentials || len(manifest.RequiredKeyIDs) != 1 { t.Fatalf("unexpected backup manifest: %s", manifestBytes) }
	keyringBytes, err := os.ReadFile(filepath.Join(root, "provider-keys.json"))
	if err != nil { t.Fatal(err) }
	if strings.Contains(string(manifestBytes), string(keyringBytes)) { t.Fatal("backup manifest contains keyring material") }
	if err := application.Close(); err != nil { t.Fatal(err) }

	restarted, err := Open(root, logger)
	if err != nil { t.Fatal(err) }
	defer restarted.Close()
	if got := restarted.Configuration().Settings.ProxyURL; got != "http://proxy-user-canary:proxy-password-canary@proxy.example:8080?token=proxy-token-canary" { t.Fatalf("proxy credentials did not survive restart: %q",got) }
	if got := restarted.Configuration().Providers.ASSRT.Token; got != "plaintext-provider-canary" {
		t.Fatalf("credential did not survive restart: %q", got)
	}
}

func TestKeyRotationDatabaseFailureRemainsRecoverableAfterRestart(t *testing.T) {
	root := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	application, err := Open(root, logger)
	if err != nil { t.Fatal(err) }
	if err := application.UpdateProviderCredential("assrt", "token", "replace", "rotation-recovery-canary"); err != nil { t.Fatal(err) }
	oldID := application.credentialKeys.CurrentKeyID()
	application.persistStateFn = func(_ model.State) error { return errors.New("simulated sqlite write failure") }
	if err := application.RotateProviderCredentialKey(); err == nil { t.Fatal("rotation unexpectedly succeeded with failed database persistence") }
	if application.credentialKeys.CurrentKeyID() == oldID { t.Fatal("new key was not durably staged") }
	backupPath := filepath.Join(root, "backups", "interrupted-rotation.db")
	if err := application.BackupTo(backupPath); err != nil { t.Fatalf("backup during interrupted rotation: %v", err) }
	manifestBytes, err := os.ReadFile(backupPath + ".manifest.json")
	if err != nil { t.Fatal(err) }
	var manifest struct { RequiredKeyIDs []string `json:"required_key_ids"` }
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil { t.Fatal(err) }
	if len(manifest.RequiredKeyIDs) != 1 || manifest.RequiredKeyIDs[0] != oldID {
		t.Fatalf("backup manifest does not reference durable old key version: %#v, old=%s", manifest.RequiredKeyIDs, oldID)
	}
	if err := application.Close(); err != nil { t.Fatal(err) }

	restarted, err := Open(root, logger)
	if err != nil { t.Fatalf("restart could not recover old ciphertext with retained key: %v", err) }
	defer restarted.Close()
	if got := restarted.Configuration().Providers.ASSRT.Token; got != "rotation-recovery-canary" {
		t.Fatalf("credential lost after interrupted rotation: %q", got)
	}
}

func TestEncryptedDatabaseFailsClosedWhenKeyringIsMissing(t *testing.T) {
	root := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	application, err := Open(root, logger)
	if err != nil { t.Fatal(err) }
	if err := application.UpdateProviderCredential("assrt", "token", "replace", "missing-keyring-canary"); err != nil { t.Fatal(err) }
	if err := application.Close(); err != nil { t.Fatal(err) }
	if err := os.Remove(filepath.Join(root, "provider-keys.json")); err != nil { t.Fatal(err) }
	if reopened, err := Open(root, logger); err == nil {
		reopened.Close()
		t.Fatal("encrypted database started after silently replacing its missing keyring")
	}
}

func TestSuccessfulKeyRotationSurvivesProcessRestartAndRetainsBackupKeys(t *testing.T) {
	root:=t.TempDir()
	logger:=slog.New(slog.NewTextHandler(io.Discard,nil))
	application,err:=Open(root,logger);if err!=nil{t.Fatal(err)}
	if err:=application.UpdateProviderCredential("assrt","token","replace","successful-rotation-canary");err!=nil{t.Fatal(err)}
	oldID:=application.credentialKeys.CurrentKeyID()
	if err:=application.RotateProviderCredentialKey();err!=nil{t.Fatalf("rotate key: %v",err)}
	newID:=application.credentialKeys.CurrentKeyID()
	if newID==oldID{t.Fatal("rotation did not change key ID")}
	if err:=application.Close();err!=nil{t.Fatal(err)}
	restarted,err:=Open(root,logger);if err!=nil{t.Fatalf("restart after successful rotation: %v",err)}
	defer restarted.Close()
	if got:=restarted.Configuration().Providers.ASSRT.Token;got!="successful-rotation-canary"{t.Fatalf("credential lost after successful rotation: %q",got)}
	if !restarted.credentialKeys.HasKeyVersion(oldID){t.Fatal("previous key version was discarded while backups may still reference it")}
	if restarted.credentialKeys.CurrentKeyID()!=newID{t.Fatal("current key version changed unexpectedly on restart")}
}
