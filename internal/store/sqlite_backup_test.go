package store

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestBackupToIncludesCommittedWALStateAndUsesPrivatePermissions(t *testing.T) {
	root := t.TempDir()
	databasePath := filepath.Join(root, "data", "state.db")
	store, err := Open(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	want := model.State{
		Version: model.StateVersion,
		Settings: model.Settings{
			MediaRoots:            []string{"/media/movies", "/media/series"},
			ManualOnlyDirectories: []string{"/media/documentaries"},
			ScanIntervalMinutes:   45,
			SubtitleLanguageTag:   "zh-CN",
		},
	}
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}

	// The committed transaction must still be present in WAL before backup;
	// this proves the backup does not depend on a prior checkpoint.
	walInfo, err := os.Stat(databasePath + "-wal")
	if err != nil {
		t.Fatalf("expected live WAL file before backup: %v", err)
	}
	if walInfo.Size() == 0 {
		t.Fatal("expected committed state to remain in a non-empty WAL")
	}

	backupPath := filepath.Join(root, "backups", "state.db")
	if err := store.BackupTo(backupPath); err != nil {
		t.Fatalf("create online backup: %v", err)
	}
	info, err := os.Stat(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("backup file permissions = %04o, want 0600", got)
	}

	backup, err := Open(backupPath)
	if err != nil {
		t.Fatalf("open backup: %v", err)
	}
	defer backup.Close()
	got, found, err := backup.Load()
	if err != nil {
		t.Fatalf("load backup: %v", err)
	}
	if !found {
		t.Fatal("backup did not contain the committed state")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("backup state mismatch: got %#v, want %#v", got, want)
	}
}

func TestBackupToNeverOverwritesExistingDestination(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	backupPath := filepath.Join(t.TempDir(), "existing.db")
	const sentinel = "preserve existing backup"
	if err := os.WriteFile(backupPath, []byte(sentinel), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.BackupTo(backupPath); err == nil {
		t.Fatal("BackupTo succeeded with an existing destination")
	}
	got, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != sentinel {
		t.Fatalf("existing destination changed: %q", got)
	}
}

func TestBackupToRemovesPartialFileWhenStoreIsClosed(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	backupPath := filepath.Join(t.TempDir(), "failed", "state.db")
	if err := store.BackupTo(backupPath); err == nil {
		t.Fatal("BackupTo succeeded on a closed store")
	}
	if _, err := os.Lstat(backupPath); !os.IsNotExist(err) {
		t.Fatalf("failed backup left a partial file: %v", err)
	}
}

func TestRestoreFromBackupRestoresLiveStoreWithoutReopeningProcess(t *testing.T) {
	root := t.TempDir()
	databasePath := filepath.Join(root, "active.db")
	active, err := Open(databasePath)
	if err != nil { t.Fatal(err) }
	defer active.Close()

	original := model.State{Version:model.StateVersion, Settings:model.Settings{SubtitleLanguageTag:"zh-CN", ScanIntervalMinutes:30}}
	if err := active.Save(original); err != nil { t.Fatal(err) }
	backupPath := filepath.Join(root, "backup.db")
	if err := active.BackupTo(backupPath); err != nil { t.Fatal(err) }

	changed := model.State{Version:model.StateVersion, Settings:model.Settings{SubtitleLanguageTag:"en-US", ScanIntervalMinutes:90}}
	if err := active.Save(changed); err != nil { t.Fatal(err) }
	if err := active.RestoreFromBackup(backupPath); err != nil { t.Fatalf("restore backup: %v", err) }
	got, found, err := active.Load()
	if err != nil { t.Fatal(err) }
	if !found || !reflect.DeepEqual(got, original) {
		t.Fatalf("restored state mismatch: found=%v got=%#v want=%#v", found, got, original)
	}
	// The same open Store remains usable after restore; a subsequent write
	// must target the restored live database, not an orphaned old file.
	changed.Settings.SubtitleLanguageTag = "ja-JP"
	if err := active.Save(changed); err != nil { t.Fatalf("write after restore: %v", err) }
	got, found, err = active.Load()
	if err != nil || !found || got.Settings.SubtitleLanguageTag != "ja-JP" {
		t.Fatalf("live store unusable after restore: found=%v state=%#v err=%v", found, got, err)
	}
}

func TestRestoreFromBackupRejectsCorruptAndInsecureSourcesWithoutChangingLiveState(t *testing.T) {
	root := t.TempDir()
	active, err := Open(filepath.Join(root, "active.db"))
	if err != nil { t.Fatal(err) }
	defer active.Close()
	original := model.State{Version:model.StateVersion, Settings:model.Settings{SubtitleLanguageTag:"zh-CN"}}
	if err := active.Save(original); err != nil { t.Fatal(err) }

	corrupt := filepath.Join(root, "corrupt.db")
	if err := os.WriteFile(corrupt, []byte("not a sqlite database"), 0o600); err != nil { t.Fatal(err) }
	if err := active.RestoreFromBackup(corrupt); err == nil { t.Fatal("corrupt backup was accepted") }

	insecure := filepath.Join(root, "insecure.db")
	if err := os.WriteFile(insecure, []byte("not used"), 0o644); err != nil { t.Fatal(err) }
	if err := active.RestoreFromBackup(insecure); err == nil { t.Fatal("insecure backup permissions were accepted") }

	got, found, err := active.Load()
	if err != nil || !found || !reflect.DeepEqual(got, original) {
		t.Fatalf("failed restore changed live state: found=%v got=%#v err=%v", found, got, err)
	}
}

func TestOpenSecuresDatabaseFilePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "state.db")
	db, err := Open(path)
	if err != nil { t.Fatal(err) }
	defer db.Close()
	if err := db.Save(model.State{Version:model.StateVersion}); err != nil { t.Fatal(err) }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("database permissions = %04o, want 0600", got)
	}
	for _, sidecar := range []string{path+"-wal", path+"-shm"} {
		if info, err := os.Stat(sidecar); err == nil && info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("SQLite sidecar %s has unsafe permissions %04o", sidecar, info.Mode().Perm())
		}
	}
}
