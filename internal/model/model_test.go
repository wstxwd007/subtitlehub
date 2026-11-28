package model

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestLegacyAccountFieldsAreIgnoredWithoutLosingSettings(t *testing.T) {
	legacy := []byte(`{
		"version": 10,
		"settings": {
			"account_username": "subtitlehub",
			"account_password_hash": "obsolete",
			"account_salt": "obsolete",
			"media_roots": ["/media/links/电影"],
			"scan_interval_minutes": 60
		}
	}`)

	var state State
	if err := json.Unmarshal(legacy, &state); err != nil {
		t.Fatalf("legacy state no longer loads: %v", err)
	}
	if len(state.Settings.MediaRoots) != 1 || state.Settings.MediaRoots[0] != "/media/links/电影" {
		t.Fatalf("active settings were lost while reading legacy state: %+v", state.Settings)
	}

	cleaned, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	for _, obsolete := range [][]byte{[]byte("account_username"), []byte("account_password_hash"), []byte("account_salt")} {
		if bytes.Contains(cleaned, obsolete) {
			t.Fatalf("obsolete account field was written back: %s", obsolete)
		}
	}
}
