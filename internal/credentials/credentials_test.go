package credentials

import (
	"encoding/json"
	"encoding/base64"
	"os"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestAESGCMRoundTripAndAADBinding(t *testing.T) {
	manager, err := Open(t.TempDir()+"/keys.json", false); if err != nil { t.Fatal(err) }
	settings := model.ProviderSettings{ASSRT:model.ASSRTSettings{Token:"secret-token"}}
	sealed, err := manager.Seal(settings); if err != nil { t.Fatal(err) }
	if sealed.ASSRT.Token == "secret-token" || !strings.HasPrefix(sealed.ASSRT.Token,envelopePrefix) { t.Fatal("credential was not encrypted") }
	opened, err := manager.OpenSettings(sealed); if err != nil { t.Fatal(err) }
	if opened.ASSRT.Token != "secret-token" { t.Fatalf("round trip = %q",opened.ASSRT.Token) }
	sealed.SubHD.Cookie = sealed.ASSRT.Token
	if _, err := manager.OpenSettings(sealed); err == nil { t.Fatal("ciphertext substitution across AAD fields was accepted") }
}

func TestWrongMissingKeyAndTamperedCiphertextFailClosed(t *testing.T) {
	root:=t.TempDir()
	first,err:=Open(root+"/keys.json",false);if err!=nil{t.Fatal(err)}
	sealed,err:=first.Seal(model.ProviderSettings{ASSRT:model.ASSRTSettings{Token:"secret"}});if err!=nil{t.Fatal(err)}
	if _,err:=Open(root+"/missing.json",true);err==nil{t.Fatal("missing keyring was replaced")}
	second,err:=Open(root+"/other.json",false);if err!=nil{t.Fatal(err)}
	if _,err:=second.OpenSettings(sealed);err==nil{t.Fatal("wrong key decrypted credential")}
	sealed.ASSRT.Token=sealed.ASSRT.Token[:len(sealed.ASSRT.Token)-2]+"AA"
	if _,err:=first.OpenSettings(sealed);err==nil{t.Fatal("tampered ciphertext was accepted")}
}

func TestRotationRetainsOldKeyUntilDatabaseCommitCanBeConfirmed(t *testing.T) {
	manager,err:=Open(t.TempDir()+"/keys.json",false);if err!=nil{t.Fatal(err)}
	original:=model.ProviderSettings{ASSRT:model.ASSRTSettings{Token:"before-rotation"}}
	oldCipher,err:=manager.Seal(original);if err!=nil{t.Fatal(err)}
	oldID:=manager.CurrentKeyID()
	if err:=manager.Rotate();err!=nil{t.Fatal(err)}
	if manager.CurrentKeyID()==oldID{t.Fatal("rotation did not advance key id")}
	opened,err:=manager.OpenSettings(oldCipher);if err!=nil||opened.ASSRT.Token!="before-rotation"{t.Fatalf("old key not retained during rotation: %#v %v",opened,err)}
	newCipher,err:=manager.Seal(original);if err!=nil{t.Fatal(err)}
	opened,err=manager.OpenSettings(newCipher);if err!=nil||opened.ASSRT.Token!="before-rotation"{t.Fatalf("new key did not decrypt: %#v %v",opened,err)}
}

func TestRotationPersistenceFailureKeepsPreviousInMemoryKey(t *testing.T) {
	root:=t.TempDir()
	blocked:=root+"/not-a-directory"
	if err:=os.WriteFile(blocked,[]byte("x"),0o600);err!=nil{t.Fatal(err)}
	manager:=&Manager{path:blocked+"/keys.json",ring:keyring{Version:1,Current:"old",Keys:map[string]string{"old":base64.RawStdEncoding.EncodeToString(make([]byte,32))}}}
	if err:=manager.Rotate();err==nil{t.Fatal("rotation unexpectedly persisted through a non-directory parent")}
	if manager.CurrentKeyID()!="old"{t.Fatalf("failed keyring persistence left an unpersisted key active: %q",manager.CurrentKeyID())}
}

func TestBackupManifestRequiresEveryReferencedKeyVersion(t *testing.T) {
	root:=t.TempDir()
	manager,err:=Open(root+"/provider-keys.json",false);if err!=nil{t.Fatal(err)}
	id:=manager.CurrentKeyID()
	manifestPath:=root+"/backup.db.manifest.json"
	write:=func(required []string, plaintext bool) {
		t.Helper()
		data,err:=json.Marshal(map[string]any{"format_version":1,"required_key_ids":required,"plaintext_credentials":plaintext})
		if err!=nil{t.Fatal(err)}
		if err:=os.WriteFile(manifestPath,data,0o600);err!=nil{t.Fatal(err)}
	}
	write([]string{id},false)
	if err:=ValidateBackupKeyVersions(manifestPath,root+"/provider-keys.json");err!=nil{t.Fatalf("valid backup key version rejected: %v",err)}
	write([]string{"missing-version"},false)
	if err:=ValidateBackupKeyVersions(manifestPath,root+"/provider-keys.json");err==nil{t.Fatal("backup with unavailable key version was accepted")}
	write([]string{},true)
	if err:=ValidateBackupKeyVersions(manifestPath,root+"/missing-keyring.json");err!=nil{t.Fatalf("legacy plaintext backup should not require an encryption key: %v",err)}
}

func TestNonceRandomnessAndKeyringPermissions(t *testing.T) {
	path:=t.TempDir()+"/provider-keys.json"
	manager,err:=Open(path,false);if err!=nil{t.Fatal(err)}
	info,err:=os.Stat(path);if err!=nil{t.Fatal(err)}
	if got:=info.Mode().Perm();got!=0o600{t.Fatalf("keyring permissions=%04o, want 0600",got)}
	state:=model.ProviderSettings{ASSRT:model.ASSRTSettings{Token:"same-secret-value"}}
	first,err:=manager.Seal(state);if err!=nil{t.Fatal(err)}
	second,err:=manager.Seal(state);if err!=nil{t.Fatal(err)}
	if first.ASSRT.Token==second.ASSRT.Token{t.Fatal("AES-GCM reused a nonce for identical plaintext")}
	if !strings.HasPrefix(first.ASSRT.Token,envelopePrefix){t.Fatal("missing versioned ciphertext envelope")}
	keyringBytes,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
	if strings.Contains(string(keyringBytes),"same-secret-value"){t.Fatal("keyring unexpectedly contains provider plaintext")}
	if _,err:=manager.OpenSettings(first);err!=nil{t.Fatalf("first random nonce did not decrypt: %v",err)}
	if _,err:=manager.OpenSettings(second);err!=nil{t.Fatalf("second random nonce did not decrypt: %v",err)}
}

func TestUnknownCiphertextVersionFailsClosed(t *testing.T) {
	manager,err:=Open(t.TempDir()+"/keys.json",false);if err!=nil{t.Fatal(err)}
	sealed,err:=manager.Seal(model.ProviderSettings{ASSRT:model.ASSRTSettings{Token:"versioned-secret"}});if err!=nil{t.Fatal(err)}
	sealed.ASSRT.Token=strings.Replace(sealed.ASSRT.Token,"shcred:v1:","shcred:v2:",1)
	if _,err:=manager.OpenSettings(sealed);err==nil{t.Fatal("unknown ciphertext version was accepted")}
}

func TestEncryptAndDecryptDoNotMutateMirrorInputs(t *testing.T) {
 manager,err:=Open(t.TempDir()+"/keys.json",false);if err!=nil{t.Fatal(err)}
 original:=model.ProviderSettings{SubHD:model.SubHDSettings{MirrorURLs:[]string{"https://mirror.test?token=secret"}},Custom:[]model.CustomProviderSettings{{ID:"custom-test",MirrorURLs:[]string{"https://mirror2.test?token=secret2"}}}}
 before,_:=json.Marshal(original);sealed,err:=manager.Seal(original);if err!=nil{t.Fatal(err)};after,_:=json.Marshal(original)
 if string(before)!=string(after){t.Fatal("Seal mutated original plaintext settings")}
 sealedBefore,_:=json.Marshal(sealed);opened,err:=manager.OpenSettings(sealed);if err!=nil{t.Fatal(err)};sealedAfter,_:=json.Marshal(sealed);openedJSON,_:=json.Marshal(opened)
 if string(sealedBefore)!=string(sealedAfter)||string(openedJSON)!=string(before){t.Fatal("OpenSettings mutated ciphertext or failed round trip")}
}

func TestRotationDirectorySyncFailureNeverActivatesNewKey(t *testing.T) {
 path:=t.TempDir()+"/keys.json";manager,err:=Open(path,false);if err!=nil{t.Fatal(err)};old:=manager.CurrentKeyID()
 manager.syncDirectoryFn=func(*os.File)error{return os.ErrInvalid}
 if err:=manager.Rotate();err==nil{t.Fatal("expected directory sync failure")}
 if manager.CurrentKeyID()!=old{t.Fatal("unconfirmed new key became active")}
 sealed,err:=manager.Seal(model.ProviderSettings{ASSRT:model.ASSRTSettings{Token:"retained"}});if err!=nil{t.Fatal(err)}
 if !strings.HasPrefix(sealed.ASSRT.Token,envelopePrefix+old+":"){t.Fatal("save used unconfirmed key")}
 restarted,err:=Open(path,true);if err!=nil{t.Fatal(err)};opened,err:=restarted.OpenSettings(sealed);if err!=nil||opened.ASSRT.Token!="retained"{t.Fatal("restarted keyring cannot decrypt the still-durable old key")}
}
