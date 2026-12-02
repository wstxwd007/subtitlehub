package store

/*
#cgo linux LDFLAGS: -lsqlite3
#include <stdlib.h>

typedef struct sqlite3 sqlite3;
typedef struct sqlite3_stmt sqlite3_stmt;
typedef struct sqlite3_backup sqlite3_backup;

int sqlite3_open_v2(const char*, sqlite3**, int, const char*);
int sqlite3_close(sqlite3*);
const char *sqlite3_errmsg(sqlite3*);
int sqlite3_exec(sqlite3*, const char*, int (*)(void*,int,char**,char**), void*, char**);
void sqlite3_free(void*);
int sqlite3_prepare_v2(sqlite3*, const char*, int, sqlite3_stmt**, const char**);
int sqlite3_bind_text(sqlite3_stmt*, int, const char*, int, void (*)(void*));
int sqlite3_step(sqlite3_stmt*);
const unsigned char *sqlite3_column_text(sqlite3_stmt*, int);
int sqlite3_finalize(sqlite3_stmt*);
sqlite3_backup *sqlite3_backup_init(sqlite3*, const char*, sqlite3*, const char*);
int sqlite3_backup_step(sqlite3_backup*, int);
int sqlite3_backup_finish(sqlite3_backup*);

static int sh_sqlite_bind_text(sqlite3_stmt *stmt, int index, const char *value, int length) {
    return sqlite3_bind_text(stmt, index, value, length, (void (*)(void*))-1);
}
*/
import "C"

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"sync"
	"time"
	"unsafe"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

const (
	sqliteOpenReadOnly  = 0x00000001
	sqliteOK            = 0
	sqliteRow           = 100
	sqliteDone          = 101
	sqliteBusy          = 5
	sqliteLocked        = 6
	sqliteOpenReadWrite = 0x00000002
	sqliteOpenCreate    = 0x00000004
)

type Store struct {
	mu sync.Mutex
	db *C.sqlite3
	path string
	lockFile *os.File
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	lockFile, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil { return nil, fmt.Errorf("open sqlite process lock: %w", err) }
	if err := lockFile.Chmod(0o600); err != nil { lockFile.Close(); return nil, fmt.Errorf("secure sqlite process lock: %w", err) }
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lockFile.Close()
		return nil, errors.New("database is already open by another SubtitleHub process")
	}
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	var db *C.sqlite3
	rc := C.sqlite3_open_v2(cPath, &db, sqliteOpenReadWrite|sqliteOpenCreate, nil)
	if rc != sqliteOK {
		if db != nil {
			defer C.sqlite3_close(db)
		}
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		lockFile.Close()
		return nil, fmt.Errorf("open sqlite database: code %d", int(rc))
	}
	s := &Store{db: db, path: path, lockFile: lockFile}
	for _, statement := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA busy_timeout=5000;",
		`CREATE TABLE IF NOT EXISTS app_state (
            id INTEGER PRIMARY KEY CHECK (id = 1),
            data TEXT NOT NULL,
            updated_at TEXT NOT NULL
        );`,
	} {
		if err := s.exec(statement); err != nil {
			s.Close()
			return nil, err
		}
	}
	for _, candidate := range []string{path, path + "-wal", path + "-shm"} {
		if info, statErr := os.Lstat(candidate); statErr == nil {
			if !info.Mode().IsRegular() {
				s.Close()
				return nil, fmt.Errorf("sqlite file is not a regular file: %s", candidate)
			}
			if chmodErr := os.Chmod(candidate, 0o600); chmodErr != nil {
				s.Close()
				return nil, fmt.Errorf("secure sqlite file permissions: %w", chmodErr)
			}
		} else if !os.IsNotExist(statErr) {
			s.Close()
			return nil, fmt.Errorf("inspect sqlite file permissions: %w", statErr)
		}
	}
	return s, nil
}

func (s *Store) exec(query string) error {
	cQuery := C.CString(query)
	defer C.free(unsafe.Pointer(cQuery))
	var cErr *C.char
	rc := C.sqlite3_exec(s.db, cQuery, nil, nil, &cErr)
	if rc == sqliteOK {
		return nil
	}
	message := "unknown sqlite error"
	if cErr != nil {
		message = C.GoString(cErr)
		C.sqlite3_free(unsafe.Pointer(cErr))
	}
	return fmt.Errorf("sqlite exec: %s", message)
}

func (s *Store) Load() (model.State, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var state model.State
	stmt, err := s.prepare("SELECT data FROM app_state WHERE id = 1")
	if err != nil {
		return state, false, err
	}
	defer C.sqlite3_finalize(stmt)
	rc := C.sqlite3_step(stmt)
	if rc == sqliteDone {
		return state, false, nil
	}
	if rc != sqliteRow {
		return state, false, s.dbError("load state")
	}
	value := C.sqlite3_column_text(stmt, 0)
	if value == nil {
		return state, false, errors.New("state row contains null data")
	}
	if err := json.Unmarshal([]byte(C.GoString((*C.char)(unsafe.Pointer(value)))), &state); err != nil {
		return state, false, fmt.Errorf("decode state: %w", err)
	}
	return state, true, nil
}

func (s *Store) Save(state model.State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	payload, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	stmt, err := s.prepare(`INSERT INTO app_state (id, data, updated_at)
        VALUES (1, ?, datetime('now'))
        ON CONFLICT(id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at`)
	if err != nil {
		return err
	}
	defer C.sqlite3_finalize(stmt)
	cPayload := C.CString(string(payload))
	defer C.free(unsafe.Pointer(cPayload))
	if rc := C.sh_sqlite_bind_text(stmt, 1, cPayload, C.int(len(payload))); rc != sqliteOK {
		return s.dbError("bind state")
	}
	if rc := C.sqlite3_step(stmt); rc != sqliteDone {
		return s.dbError("save state")
	}
	return nil
}

func (s *Store) prepare(query string) (*C.sqlite3_stmt, error) {
	cQuery := C.CString(query)
	defer C.free(unsafe.Pointer(cQuery))
	var stmt *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(s.db, cQuery, -1, &stmt, nil); rc != sqliteOK {
		return nil, s.dbError("prepare statement")
	}
	return stmt, nil
}

func (s *Store) dbError(action string) error {
	return fmt.Errorf("%s: %s", action, C.GoString(C.sqlite3_errmsg(s.db)))
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var closeErr error
	if s.db != nil {
		rc := C.sqlite3_close(s.db)
		s.db = nil
		if rc != sqliteOK { closeErr = fmt.Errorf("close sqlite database: code %d", int(rc)) }
	}
	if s.lockFile != nil {
		_ = syscall.Flock(int(s.lockFile.Fd()), syscall.LOCK_UN)
		if err := s.lockFile.Close(); closeErr == nil && err != nil { closeErr = err }
		s.lockFile = nil
	}
	return closeErr
}

// BackupTo writes a consistent SQLite snapshot using the Online Backup API.
// The destination must not already exist; backups are created with mode 0600.

// RestoreFromBackup replaces the database only after the Store has been
// closed. It obtains the same process lock as Open, validates the snapshot,
// builds a complete replacement file, and atomically renames it into place.
func (s *Store) RestoreFromBackup(source string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil || s.lockFile != nil {
		return errors.New("restore requires the application database to be closed")
	}
	absolute, err := filepath.Abs(source)
	if err != nil { return fmt.Errorf("resolve restore source: %w", err) }
	current, err := filepath.Abs(s.path)
	if err != nil { return fmt.Errorf("resolve active database path: %w", err) }
	if absolute == current { return errors.New("restore source must differ from the active database") }
	info, err := os.Stat(absolute)
	if err != nil { return fmt.Errorf("inspect restore source: %w", err) }
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return errors.New("restore source must be a private regular file (0600 or stricter)")
	}

	lockFile, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil { return fmt.Errorf("open restore process lock: %w", err) }
	defer lockFile.Close()
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("another SubtitleHub process still owns the database; restore refused")
	}
	defer syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)

	sourcePath := C.CString(absolute)
	defer C.free(unsafe.Pointer(sourcePath))
	var sourceDB *C.sqlite3
	if rc := C.sqlite3_open_v2(sourcePath, &sourceDB, sqliteOpenReadOnly, nil); rc != sqliteOK {
		if sourceDB != nil { _ = C.sqlite3_close(sourceDB) }
		return fmt.Errorf("open restore source: sqlite code %d", int(rc))
	}
	defer C.sqlite3_close(sourceDB)

	var integrity *C.sqlite3_stmt
	checkSQL := C.CString("PRAGMA integrity_check")
	defer C.free(unsafe.Pointer(checkSQL))
	if rc := C.sqlite3_prepare_v2(sourceDB, checkSQL, -1, &integrity, nil); rc != sqliteOK {
		return errors.New("prepare restore integrity check failed")
	}
	rc := int(C.sqlite3_step(integrity))
	integrityText := ""
	if rc == sqliteRow {
		if value := C.sqlite3_column_text(integrity, 0); value != nil { integrityText = C.GoString((*C.char)(unsafe.Pointer(value))) }
	}
	C.sqlite3_finalize(integrity)
	if rc != sqliteRow || integrityText != "ok" { return fmt.Errorf("restore source failed SQLite integrity check: %s", integrityText) }

	var stateStmt *C.sqlite3_stmt
	stateSQL := C.CString("SELECT data FROM app_state WHERE id = 1")
	defer C.free(unsafe.Pointer(stateSQL))
	if rc := C.sqlite3_prepare_v2(sourceDB, stateSQL, -1, &stateStmt, nil); rc != sqliteOK {
		return errors.New("restore source has no compatible application state table")
	}
	stateRC := int(C.sqlite3_step(stateStmt))
	if stateRC != sqliteRow {
		C.sqlite3_finalize(stateStmt)
		return errors.New("restore source does not contain an application state row")
	}
	value := C.sqlite3_column_text(stateStmt, 0)
	if value == nil {
		C.sqlite3_finalize(stateStmt)
		return errors.New("restore source contains null application state")
	}
	var state model.State
	decodeErr := json.Unmarshal([]byte(C.GoString((*C.char)(unsafe.Pointer(value)))), &state)
	C.sqlite3_finalize(stateStmt)
	if decodeErr != nil { return fmt.Errorf("decode restore state: %w", decodeErr) }
	if state.Version < 0 || state.Version > model.StateVersion {
		return fmt.Errorf("unsupported restore state version %d", state.Version)
	}

	if err := os.MkdirAll(filepath.Dir(current), 0o700); err != nil { return fmt.Errorf("create database directory: %w", err) }
	tmp, err := os.CreateTemp(filepath.Dir(current), ".subtitlehub-restore-*.db")
	if err != nil { return fmt.Errorf("create restore staging file: %w", err) }
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil { tmp.Close(); os.Remove(tmpPath); return err }
	if err := tmp.Close(); err != nil { os.Remove(tmpPath); return err }
	defer os.Remove(tmpPath)

	stagingPath := C.CString(tmpPath)
	defer C.free(unsafe.Pointer(stagingPath))
	var stagingDB *C.sqlite3
	if rc := C.sqlite3_open_v2(stagingPath, &stagingDB, sqliteOpenReadWrite|sqliteOpenCreate, nil); rc != sqliteOK {
		if stagingDB != nil { _ = C.sqlite3_close(stagingDB) }
		return fmt.Errorf("open restore staging database: sqlite code %d", int(rc))
	}
	mainName := C.CString("main")
	defer C.free(unsafe.Pointer(mainName))
	backup := C.sqlite3_backup_init(stagingDB, mainName, sourceDB, mainName)
	if backup == nil {
		message := C.GoString(C.sqlite3_errmsg(stagingDB)); _ = C.sqlite3_close(stagingDB)
		return fmt.Errorf("initialize restore copy: %s", message)
	}
	var restoreErr error
	deadline := time.Now().Add(5*time.Second)
	for {
		stepRC := int(C.sqlite3_backup_step(backup, 128))
		switch stepRC {
		case sqliteDone: goto finishRestore
		case sqliteOK: deadline = time.Now().Add(5*time.Second)
		case sqliteBusy, sqliteLocked:
			if time.Now().After(deadline) { restoreErr=errors.New("sqlite restore remained busy"); goto finishRestore }
			time.Sleep(10*time.Millisecond)
		default: restoreErr=fmt.Errorf("copy restore pages: sqlite code %d",stepRC); goto finishRestore
		}
	}
finishRestore:
	finishRC := int(C.sqlite3_backup_finish(backup))
	if restoreErr==nil && finishRC==sqliteOK { restoreErr=(&Store{db:stagingDB}).exec("PRAGMA journal_mode=DELETE;") }
	closeRC := int(C.sqlite3_close(stagingDB))
	if restoreErr != nil { return restoreErr }
	if finishRC != sqliteOK { return fmt.Errorf("finish restore copy: sqlite code %d",finishRC) }
	if closeRC != sqliteOK { return fmt.Errorf("close restore staging database: sqlite code %d",closeRC) }
	if err := os.Chmod(tmpPath,0o600); err != nil { return err }
	file, err := os.OpenFile(tmpPath,os.O_RDONLY,0)
	if err != nil { return err }
	if err := file.Sync(); err != nil { file.Close(); return err }
	if err := file.Close(); err != nil { return err }
	for _, sidecar := range []string{current+"-wal",current+"-shm",current+"-journal"} {
		if _, err := os.Lstat(sidecar); err == nil {
			return fmt.Errorf("stale SQLite sidecar exists; refusing restore until database is cleanly closed: %s", filepath.Base(sidecar))
		} else if !os.IsNotExist(err) { return fmt.Errorf("inspect SQLite sidecar: %w",err) }
	}
	if err := os.Rename(tmpPath,current); err != nil { return fmt.Errorf("atomically replace sqlite database: %w",err) }
	dir, err := os.Open(filepath.Dir(current))
	if err != nil { return err }
	defer dir.Close()
	return dir.Sync()
}

func (s *Store) BackupTo(destination string) (err error) {
	if destination == "" {
		return errors.New("backup destination is required")
	}
	absolute, err := filepath.Abs(destination)
	if err != nil {
		return fmt.Errorf("resolve backup destination: %w", err)
	}
	if _, statErr := os.Lstat(absolute); statErr == nil {
		return fmt.Errorf("backup destination already exists")
	} else if !os.IsNotExist(statErr) {
		return fmt.Errorf("inspect backup destination: %w", statErr)
	}
	if err := os.MkdirAll(filepath.Dir(absolute), 0o700); err != nil {
		return fmt.Errorf("create backup directory: %w", err)
	}
	file, err := os.OpenFile(absolute, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create backup file: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(absolute)
		return fmt.Errorf("close backup file: %w", err)
	}
	if err := os.Chmod(absolute, 0o600); err != nil {
		_ = os.Remove(absolute)
		return fmt.Errorf("secure backup file permissions: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(absolute)
			_ = os.Remove(absolute + "-journal")
			_ = os.Remove(absolute + "-wal")
			_ = os.Remove(absolute + "-shm")
		}
	}()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return errors.New("cannot back up a closed sqlite store")
	}

	cPath := C.CString(absolute)
	defer C.free(unsafe.Pointer(cPath))
	var destinationDB *C.sqlite3
	if rc := C.sqlite3_open_v2(cPath, &destinationDB, sqliteOpenReadWrite, nil); rc != sqliteOK {
		message := "unknown sqlite error"
		if destinationDB != nil {
			message = C.GoString(C.sqlite3_errmsg(destinationDB))
			_ = C.sqlite3_close(destinationDB)
		}
		return fmt.Errorf("open backup database: %s", message)
	}
	defer func() {
		if destinationDB != nil {
			_ = C.sqlite3_close(destinationDB)
		}
	}()

	mainName := C.CString("main")
	defer C.free(unsafe.Pointer(mainName))
	backup := C.sqlite3_backup_init(destinationDB, mainName, s.db, mainName)
	if backup == nil {
		return fmt.Errorf("initialize sqlite backup: %s", C.GoString(C.sqlite3_errmsg(destinationDB)))
	}

	var backupErr error
	deadline := time.Now().Add(5 * time.Second)
	for {
		rc := int(C.sqlite3_backup_step(backup, 128))
		switch rc {
		case sqliteDone:
			// All source pages have been copied.
			goto finishBackup
		case sqliteOK:
			deadline = time.Now().Add(5 * time.Second)
		case sqliteBusy, sqliteLocked:
			if time.Now().After(deadline) {
				backupErr = fmt.Errorf("sqlite backup remained busy: %s", C.GoString(C.sqlite3_errmsg(destinationDB)))
				goto finishBackup
			}
			time.Sleep(10 * time.Millisecond)
		default:
			backupErr = fmt.Errorf("copy sqlite backup pages: %s", C.GoString(C.sqlite3_errmsg(destinationDB)))
			goto finishBackup
		}
	}

finishBackup:
	finishRC := int(C.sqlite3_backup_finish(backup))
	if backupErr != nil {
		return backupErr
	}
	if finishRC != sqliteOK {
		return fmt.Errorf("finish sqlite backup: %s", C.GoString(C.sqlite3_errmsg(destinationDB)))
	}
	// The snapshot is a standalone artifact. Do not leave a WAL-mode header
	// that makes read-only verification create orphan WAL/SHM sidecars.
	if err := (&Store{db: destinationDB}).exec("PRAGMA journal_mode=DELETE;"); err != nil { return err }
	if rc := int(C.sqlite3_close(destinationDB)); rc != sqliteOK {
		return fmt.Errorf("close backup database: code %d", rc)
	}
	destinationDB = nil
	if _, err := readStateFromDatabase(absolute); err != nil {
		return fmt.Errorf("verify SQLite backup: %w", err)
	}
	verifiedFile, err := os.Open(absolute)
	if err != nil {
		return err
	}
	syncErr := verifiedFile.Sync()
	closeErr := verifiedFile.Close()
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	dir, err := os.Open(filepath.Dir(absolute))
	if err != nil {
		return err
	}
	syncErr = dir.Sync()
	closeErr = dir.Close()
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	return nil
}

func RestoreDatabase(databasePath, backupPath string) error {
	closed := &Store{path: databasePath}
	return closed.RestoreFromBackup(backupPath)
}


func BackupDatabaseOnline(sourcePath, destination string) (model.State, error) {
	var empty model.State
	source, err := filepath.Abs(sourcePath)
	if err != nil { return empty, fmt.Errorf("resolve sqlite source: %w",err) }
	target, err := filepath.Abs(destination)
	if err != nil { return empty, fmt.Errorf("resolve backup destination: %w",err) }
	if source==target { return empty, errors.New("backup destination must differ from source database") }
	if _,err:=os.Stat(source);err!=nil{return empty,fmt.Errorf("inspect sqlite source: %w",err)}
	if _,err:=os.Lstat(target);err==nil{return empty,errors.New("backup destination already exists")}else if !os.IsNotExist(err){return empty,err}
	if err:=os.MkdirAll(filepath.Dir(target),0o700);err!=nil{return empty,fmt.Errorf("create backup directory: %w",err)}
	tmp,err:=os.CreateTemp(filepath.Dir(target),".subtitlehub-online-backup-*.db")
	if err!=nil{return empty,fmt.Errorf("create backup staging file: %w",err)}
	tmpPath:=tmp.Name()
	if err:=tmp.Chmod(0o600);err!=nil{tmp.Close();os.Remove(tmpPath);return empty,err}
	if err:=tmp.Close();err!=nil{os.Remove(tmpPath);return empty,err}
	defer os.Remove(tmpPath)

	sourceName:=C.CString(source);defer C.free(unsafe.Pointer(sourceName))
	var sourceDB *C.sqlite3
	if rc:=C.sqlite3_open_v2(sourceName,&sourceDB,sqliteOpenReadOnly,nil);rc!=sqliteOK{
		if sourceDB!=nil{_ = C.sqlite3_close(sourceDB)}
		return empty,fmt.Errorf("open online backup source: sqlite code %d",int(rc))
	}
	defer C.sqlite3_close(sourceDB)

	targetName:=C.CString(tmpPath);defer C.free(unsafe.Pointer(targetName))
	var targetDB *C.sqlite3
	if rc:=C.sqlite3_open_v2(targetName,&targetDB,sqliteOpenReadWrite|sqliteOpenCreate,nil);rc!=sqliteOK{
		if targetDB!=nil{_ = C.sqlite3_close(targetDB)}
		return empty,fmt.Errorf("open backup staging database: sqlite code %d",int(rc))
	}
	mainName:=C.CString("main");defer C.free(unsafe.Pointer(mainName))
	backup:=C.sqlite3_backup_init(targetDB,mainName,sourceDB,mainName)
	if backup==nil{
		message:=C.GoString(C.sqlite3_errmsg(targetDB));_ = C.sqlite3_close(targetDB)
		return empty,fmt.Errorf("initialize online SQLite backup: %s",message)
	}
	var backupErr error
	deadline:=time.Now().Add(10*time.Second)
	for{
		rc:=int(C.sqlite3_backup_step(backup,128))
		switch rc{
		case sqliteDone: goto finishOnlineBackup
		case sqliteOK: deadline=time.Now().Add(10*time.Second)
		case sqliteBusy,sqliteLocked:
			if time.Now().After(deadline){backupErr=errors.New("online SQLite backup remained busy");goto finishOnlineBackup}
			time.Sleep(10*time.Millisecond)
		default: backupErr=fmt.Errorf("copy online SQLite backup pages: sqlite code %d",rc);goto finishOnlineBackup
		}
	}
finishOnlineBackup:
	finishRC:=int(C.sqlite3_backup_finish(backup))
	if backupErr==nil && finishRC==sqliteOK { backupErr=(&Store{db:targetDB}).exec("PRAGMA journal_mode=DELETE;") }
	closeRC:=int(C.sqlite3_close(targetDB))
	if backupErr!=nil{return empty,backupErr}
	if finishRC!=sqliteOK{return empty,fmt.Errorf("finish online SQLite backup: sqlite code %d",finishRC)}
	if closeRC!=sqliteOK{return empty,fmt.Errorf("close online backup staging database: sqlite code %d",closeRC)}
	if err:=os.Chmod(tmpPath,0o600);err!=nil{return empty,err}
	file,err:=os.OpenFile(tmpPath,os.O_RDONLY,0);if err!=nil{return empty,err}
	if err:=file.Sync();err!=nil{file.Close();return empty,err}
	if err:=file.Close();err!=nil{return empty,err}
	if err:=os.Link(tmpPath,target);err!=nil{return empty,fmt.Errorf("publish backup file without overwriting an existing destination: %w",err)}
	if err:=os.Remove(tmpPath);err!=nil{os.Remove(target);return empty,err}
	dir,err:=os.Open(filepath.Dir(target));if err!=nil{os.Remove(target);return empty,err}
	if err:=dir.Sync();err!=nil{dir.Close();os.Remove(target);return empty,err}
	dir.Close()
	state,err:=readStateFromDatabase(target)
	if err!=nil{os.Remove(target);return empty,fmt.Errorf("validate online backup state: %w",err)}
	return state,nil
}

func readStateFromDatabase(path string) (model.State,error) {
	var state model.State
	name:=C.CString(path);defer C.free(unsafe.Pointer(name))
	var db *C.sqlite3
	if rc:=C.sqlite3_open_v2(name,&db,sqliteOpenReadOnly,nil);rc!=sqliteOK{
		if db!=nil{_ = C.sqlite3_close(db)}
		return state,fmt.Errorf("open backup for validation: sqlite code %d",int(rc))
	}
	defer C.sqlite3_close(db)
	query:=C.CString("PRAGMA integrity_check");defer C.free(unsafe.Pointer(query))
	var integrityStmt *C.sqlite3_stmt
	if rc:=C.sqlite3_prepare_v2(db,query,-1,&integrityStmt,nil);rc!=sqliteOK{return state,errors.New("prepare backup integrity check failed")}
	integrityRC:=int(C.sqlite3_step(integrityStmt))
	integrityText:=""
	if integrityRC==sqliteRow{if value:=C.sqlite3_column_text(integrityStmt,0);value!=nil{integrityText=C.GoString((*C.char)(unsafe.Pointer(value)))}}
	C.sqlite3_finalize(integrityStmt)
	if integrityRC!=sqliteRow||integrityText!="ok"{return state,fmt.Errorf("backup failed SQLite integrity check: %s",integrityText)}
	stateQuery:=C.CString("SELECT data FROM app_state WHERE id = 1");defer C.free(unsafe.Pointer(stateQuery))
	var stmt *C.sqlite3_stmt
	if rc:=C.sqlite3_prepare_v2(db,stateQuery,-1,&stmt,nil);rc!=sqliteOK{return state,errors.New("backup has no compatible application state table")}
	rc:=int(C.sqlite3_step(stmt))
	if rc!=sqliteRow{C.sqlite3_finalize(stmt);return state,errors.New("backup has no application state row")}
	value:=C.sqlite3_column_text(stmt,0)
	if value==nil{C.sqlite3_finalize(stmt);return state,errors.New("backup application state is null")}
	decodeErr:=json.Unmarshal([]byte(C.GoString((*C.char)(unsafe.Pointer(value)))),&state)
	C.sqlite3_finalize(stmt)
	if decodeErr!=nil{return state,fmt.Errorf("decode backup application state: %w",decodeErr)}
	if state.Version<0||state.Version>model.StateVersion{return state,fmt.Errorf("unsupported backup state version %d",state.Version)}
	return state,nil
}

func ReadState(databasePath string) (model.State,error) {
	return readStateFromDatabase(databasePath)
}
