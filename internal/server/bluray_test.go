package server

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/app"
)

func TestBlurayPlaylistAPIUsesIndexedIDsAndRejectsPathInjection(t *testing.T) {
	root := t.TempDir()
	disc := filepath.Join(root, "Movie (2026)", "BDMV")
	for _, dir := range []string{"PLAYLIST", "STREAM"} {
		if err := os.MkdirAll(filepath.Join(disc, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(disc, "index.bdmv"), []byte("INDX0200"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"00001", "00002"} {
		b := make([]byte, 86)
		copy(b, "MPLS0200")
		binary.BigEndian.PutUint32(b[8:12], 40)
		binary.BigEndian.PutUint32(b[40:44], 42)
		binary.BigEndian.PutUint16(b[46:48], 1)
		binary.BigEndian.PutUint16(b[50:52], 34)
		copy(b[52:57], id)
		copy(b[57:61], "M2TS")
		binary.BigEndian.PutUint32(b[68:72], 7200*45000)
		os.WriteFile(filepath.Join(disc, "PLAYLIST", id+".mpls"), b, 0644)
		os.WriteFile(filepath.Join(disc, "STREAM", id+".m2ts"), []byte("clip"), 0644)
	}
	a, err := app.Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	c := a.Configuration()
	c.Settings.MediaRoots = []string{root}
	c.Settings.DetectEmbeddedSubtitles = false
	if err = a.UpdateConfiguration(c); err != nil {
		t.Fatal(err)
	}
	l, err := a.MediaLibrary(context.Background())
	if err != nil || len(l.Items) != 1 || l.Items[0].PlaylistSelectionStatus != "ambiguous" {
		t.Fatalf("%+v %v", l, err)
	}
	server := httptest.NewServer(New(a, "0.2.24", nil).Handler())
	defer server.Close()
	post := func(body string) int {
		t.Helper()
		r, e := http.Post(server.URL+"/api/admin/media/bluray/select-playlist", "application/json", strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		io.Copy(io.Discard, r.Body)
		return r.StatusCode
	}
	if code := post(`{"media_id":"fake","playlist_id":"00001"}`); code != 422 {
		t.Fatal(code)
	}
	if code := post(`{"media_id":"fake","playlist_id":"00001","disc_path":"/etc"}`); code != 400 {
		t.Fatal(code)
	}
	b, _ := json.Marshal(map[string]string{"media_id": l.Items[0].MediaID, "playlist_id": "../00"})
	if code := post(string(b)); code != 422 {
		t.Fatal(code)
	}
	b, _ = json.Marshal(map[string]string{"media_id": l.Items[0].MediaID, "playlist_id": "00002"})
	if code := post(string(b)); code != 200 {
		t.Fatal(code)
	}
	updated := a.CachedMediaLibrary().Items[0]
	if updated.SelectedPlaylistID != "00002" || updated.MediaID != l.Items[0].MediaID || updated.PlaylistSelectionStatus != "selected" {
		t.Fatal(updated)
	}
}
