package credentials

import (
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
