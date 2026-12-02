package app

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/credentials"
	"github.com/wstxwd007/subtitlehub/internal/model"
	"github.com/wstxwd007/subtitlehub/internal/store"
)

func TestV024FixtureMigratesWithRestorablePreEncryptionSQLiteBackup(t *testing.T) {
	fixtureBytes, err := os.ReadFile(filepath.Join("testdata", "v0.2.24-state.json"))
	if err != nil { t.Fatal(err) }
	var legacy model.State
	if err := json.Unmarshal(fixtureBytes, &legacy); err != nil { t.Fatalf("decode v0.2.24 fixture: %v", err) }
	if legacy.Version != 12 || legacy.Providers.ASSRT.Token != "v024-fixture-assrt-token" {
		t.Fatalf("fixture does not match the v0.2.24 serialized state format: version=%d", legacy.Version)
	}

	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "subtitlehub.db"))
	if err != nil { t.Fatal(err) }
	if err := db.Save(legacy); err != nil { t.Fatal(err) }
	if err := db.Close(); err != nil { t.Fatal(err) }

	logger := slog.New(slog.NewTextHandler(io.Discard,nil))
	application, err := Open(root,logger)
	if err != nil { t.Fatalf("upgrade v0.2.24 fixture: %v",err) }
	config := application.Configuration().Providers
	if config.ASSRT.Token != "v024-fixture-assrt-token" || config.SubHD.Cookie != "v024-fixture-subhd-cookie" ||
		config.OpenSubtitles.APIKey != "v024-fixture-opensubtitles-api-key" || config.OpenSubtitles.Username != "v024-fixture-user" || config.Custom[0].Token != "v024-fixture-custom-token" || config.Custom[0].Username != "v024-fixture-custom-user" {
		t.Fatalf("provider credentials changed during migration: %#v",config)
	}
	raw, found, err := application.store.Load()
	if err != nil || !found { t.Fatalf("load encrypted state: found=%v err=%v",found,err) }
	for _, value := range []string{raw.Providers.ASSRT.Token,raw.Providers.SubHD.Cookie,raw.Providers.OpenSubtitles.APIKey,raw.Providers.OpenSubtitles.Username,raw.Providers.Custom[0].Token,raw.Providers.Custom[0].Username} {
		if !strings.HasPrefix(value,"shcred:v1:") { t.Fatalf("credential was not encrypted at rest: %q",value) }
	}
	matches, err := filepath.Glob(filepath.Join(root,"backups","pre-migration-*.db"))
	if err != nil || len(matches)!=1 { t.Fatalf("expected one pre-migration backup, got %v err=%v",matches,err) }
	manifestPath:=matches[0]+".manifest.json"
	if err:=credentials.ValidateBackupKeyVersions(manifestPath,filepath.Join(root,"provider-keys.json"));err!=nil{t.Fatalf("validate migration backup manifest: %v",err)}
	manifestBytes,err:=os.ReadFile(manifestPath);if err!=nil{t.Fatal(err)}
	var manifest struct{PlaintextCredentials bool `json:"plaintext_credentials"`;RequiredKeyIDs []string `json:"required_key_ids"`}
	if err:=json.Unmarshal(manifestBytes,&manifest);err!=nil{t.Fatal(err)}
	if !manifest.PlaintextCredentials || len(manifest.RequiredKeyIDs)!=0 {t.Fatalf("legacy backup metadata incorrect: %s",manifestBytes)}
	if err:=application.Close();err!=nil{t.Fatal(err)}
	restarted,err:=Open(root,logger)
	if err!=nil{t.Fatalf("repeat startup after migration: %v",err)}
	if err:=restarted.Close();err!=nil{t.Fatal(err)}
	afterRestart,err:=filepath.Glob(filepath.Join(root,"backups","pre-migration-*.db"))
	if err!=nil||len(afterRestart)!=1{t.Fatalf("repeat startup created duplicate migration backup: %v err=%v",afterRestart,err)}

	// Restore the actual SQLite snapshot, not an in-memory fixture, then read
	// the plaintext state that the v0.2.24 release schema expects.
	if err:=store.RestoreDatabase(filepath.Join(root,"subtitlehub.db"),matches[0]);err!=nil{t.Fatalf("restore pre-encryption backup: %v",err)}
	restored,err:=store.Open(filepath.Join(root,"subtitlehub.db"));if err!=nil{t.Fatal(err)}
	defer restored.Close()
	restoredState,found,err:=restored.Load()
	if err!=nil||!found{t.Fatalf("read restored legacy state: found=%v err=%v",found,err)}
	if restoredState.Providers.ASSRT.Token!="v024-fixture-assrt-token"||restoredState.Providers.OpenSubtitles.Password!="v024-fixture-opensubtitles-password" || restoredState.Providers.OpenSubtitles.Username!="v024-fixture-user" || restoredState.Providers.Custom[0].Username!="v024-fixture-custom-user" {
		t.Fatalf("restored legacy credentials differ from v0.2.24 fixture: %#v",restoredState.Providers)
	}
}

func TestMigrationBackupFailureBlocksCredentialRewrite(t *testing.T) {
	fixtureBytes,err:=os.ReadFile(filepath.Join("testdata","v0.2.24-state.json"));if err!=nil{t.Fatal(err)}
	var legacy model.State
	if err:=json.Unmarshal(fixtureBytes,&legacy);err!=nil{t.Fatal(err)}
	root:=t.TempDir()
	if err:=os.WriteFile(filepath.Join(root,"backups"),[]byte("not a directory"),0o600);err!=nil{t.Fatal(err)}
	db,err:=store.Open(filepath.Join(root,"subtitlehub.db"));if err!=nil{t.Fatal(err)}
	if err:=db.Save(legacy);err!=nil{t.Fatal(err)}
	if err:=db.Close();err!=nil{t.Fatal(err)}
	logger:=slog.New(slog.NewTextHandler(io.Discard,nil))
	if application,err:=Open(root,logger);err==nil{application.Close();t.Fatal("startup proceeded despite failed migration backup")}
	if _,err:=os.Stat(filepath.Join(root,"provider-keys.json"));!os.IsNotExist(err){t.Fatalf("keyring was created before backup succeeded: %v",err)}
	check,err:=store.Open(filepath.Join(root,"subtitlehub.db"));if err!=nil{t.Fatal(err)}
	state,found,err:=check.Load()
	if err!=nil||!found||state.Providers.ASSRT.Token!="v024-fixture-assrt-token"{t.Fatalf("failed backup altered legacy database: found=%v state=%#v err=%v",found,state,err)}
	check.Close()
}

func TestInterruptedCredentialMigrationCanResumeWithoutLosingLegacyData(t *testing.T) {
	fixtureBytes,err:=os.ReadFile(filepath.Join("testdata","v0.2.24-state.json"));if err!=nil{t.Fatal(err)}
	var legacy model.State
	if err:=json.Unmarshal(fixtureBytes,&legacy);err!=nil{t.Fatal(err)}
	legacy.Version=11
	root:=t.TempDir()
	db,err:=store.Open(filepath.Join(root,"subtitlehub.db"));if err!=nil{t.Fatal(err)}
	if err:=db.Save(legacy);err!=nil{t.Fatal(err)}
	if err:=db.Close();err!=nil{t.Fatal(err)}
	keyringPath:=filepath.Join(root,"provider-keys.json")
	if err:=os.Mkdir(keyringPath,0o700);err!=nil{t.Fatal(err)}
	logger:=slog.New(slog.NewTextHandler(io.Discard,nil))
	if application,err:=Open(root,logger);err==nil{application.Close();t.Fatal("migration unexpectedly passed with invalid keyring path")}
	backups,err:=filepath.Glob(filepath.Join(root,"backups","pre-migration-*.db"))
	if err!=nil||len(backups)!=1{t.Fatalf("pre-migration backup missing after interrupted startup: %v err=%v",backups,err)}
	if err:=os.Remove(keyringPath);err!=nil{t.Fatal(err)}
	application,err:=Open(root,logger)
	if err!=nil{t.Fatalf("migration did not resume after fixing keyring path: %v",err)}
	defer application.Close()
	if got:=application.Configuration().Providers.ASSRT.Token;got!="v024-fixture-assrt-token"{t.Fatalf("legacy credential lost during retry: %q",got)}
}
