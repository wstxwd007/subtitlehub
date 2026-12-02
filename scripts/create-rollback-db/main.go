package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wstxwd007/subtitlehub/internal/model"
	"github.com/wstxwd007/subtitlehub/internal/store"
)

func main() {
	dbPath := flag.String("db", "", "SQLite database path")
	fixturePath := flag.String("fixture", "", "v0.2.24 JSON state fixture")
	flag.Parse()
	if *dbPath == "" || *fixturePath == "" { fmt.Fprintln(os.Stderr,"db and fixture are required"); os.Exit(2) }
	data, err := os.ReadFile(*fixturePath); if err != nil { panic(err) }
	var state model.State
	if err := json.Unmarshal(data,&state); err != nil { panic(err) }
	if err := os.MkdirAll(filepath.Dir(*dbPath),0o700); err != nil { panic(err) }
	database, err := store.Open(*dbPath); if err != nil { panic(err) }
	if err := database.Save(state); err != nil { panic(err) }
	if err := database.Close(); err != nil { panic(err) }
}
