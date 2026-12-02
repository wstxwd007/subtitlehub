package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/credentials"
	"github.com/wstxwd007/subtitlehub/internal/model"
	"github.com/wstxwd007/subtitlehub/internal/store"
)

func main() {
	dbPath := flag.String("db", "", "SQLite database path")
	fixturePath := flag.String("fixture", "", "v0.2.24 JSON state fixture")
	flag.Parse()
	if *dbPath == "" || *fixturePath == "" {
		fmt.Fprintln(os.Stderr, "db and fixture are required")
		os.Exit(2)
	}
	data, err := os.ReadFile(*fixturePath)
	if err != nil {
		panic(err)
	}
	var state model.State
	if err := json.Unmarshal(data, &state); err != nil {
		panic(err)
	}
	if err := os.MkdirAll(filepath.Dir(*dbPath), 0o700); err != nil {
		panic(err)
	}
	database, err := store.Open(*dbPath)
	if err != nil {
		panic(err)
	}
	if err := database.Save(state); err != nil {
		panic(err)
	}
	before, found, err := database.Load()
	if err != nil || !found {
		panic("legacy fixture persistence failed")
	}
	beforeJSON, err := json.Marshal(before)
	if err != nil {
		panic(err)
	}
	if err := database.Close(); err != nil {
		panic(err)
	}
	// Exercise the candidate's actual upgrade and automatic backup path.
	root := filepath.Dir(*dbPath)
	if filepath.Base(*dbPath) != "subtitlehub.db" {
		panic("rollback test database must be subtitlehub.db")
	}
	application, err := app.Open(root, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		panic(err)
	}
	if err := application.Close(); err != nil {
		panic(err)
	}
	upgradedDB, err := store.Open(*dbPath)
	if err != nil {
		panic(err)
	}
	upgraded, found, err := upgradedDB.Load()
	if err != nil || !found {
		panic("upgraded state unavailable")
	}
	if err := upgradedDB.Close(); err != nil {
		panic(err)
	}
	if !credentials.ContainsEncrypted(upgraded.Providers) || credentials.ContainsPlaintext(upgraded.Providers) {
		panic("candidate did not encrypt the legacy Provider state")
	}
	backups, err := filepath.Glob(filepath.Join(root, "backups", "pre-migration-*.db"))
	if err != nil || len(backups) != 1 {
		panic("candidate did not produce exactly one migration backup")
	}
	if err := credentials.ValidateBackupKeyVersions(backups[0]+".manifest.json", filepath.Join(root, "provider-keys.json")); err != nil {
		panic(err)
	}
	if err := store.RestoreDatabase(*dbPath, backups[0]); err != nil {
		panic(err)
	}
	restored, err := store.ReadState(*dbPath)
	if err != nil {
		panic(err)
	}
	restoredJSON, err := json.Marshal(restored)
	if err != nil {
		panic(err)
	}
	if !bytes.Equal(restoredJSON, beforeJSON) {
		panic("restored database does not equal the original legacy state")
	}
	fmt.Println("Candidate migration and restoration of actual pre-migration backup verified.")
}
