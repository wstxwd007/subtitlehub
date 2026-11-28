package store

/*
#cgo linux LDFLAGS: -lsqlite3
#include <stdlib.h>

typedef struct sqlite3 sqlite3;
typedef struct sqlite3_stmt sqlite3_stmt;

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
	"sync"
	"unsafe"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

const (
	sqliteOK            = 0
	sqliteRow           = 100
	sqliteDone          = 101
	sqliteOpenReadWrite = 0x00000002
	sqliteOpenCreate    = 0x00000004
)

type Store struct {
	mu sync.Mutex
	db *C.sqlite3
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	var db *C.sqlite3
	rc := C.sqlite3_open_v2(cPath, &db, sqliteOpenReadWrite|sqliteOpenCreate, nil)
	if rc != sqliteOK {
		if db != nil {
			defer C.sqlite3_close(db)
		}
		return nil, fmt.Errorf("open sqlite database: code %d", int(rc))
	}
	s := &Store{db: db}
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
	if s.db == nil {
		return nil
	}
	rc := C.sqlite3_close(s.db)
	s.db = nil
	if rc != sqliteOK {
		return fmt.Errorf("close sqlite database: code %d", int(rc))
	}
	return nil
}
