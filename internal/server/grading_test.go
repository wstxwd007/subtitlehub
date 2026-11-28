package server

import (
	"encoding/json"
	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/model"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchGradeAPIAndRegisteredSnapshot(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"status":0,"sub":{"subs":[{"id":123,"native_name":"Movie","videoname":"Movie.2025.2160p.WEB-DL-FLUX","subtype":"srt","lang":{"desc":"简体"}}]}}`)
	}))
	defer upstream.Close()
	a, err := app.Open(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	config := a.Configuration()
	config.Providers.SubHD.Enabled = false
	config.Providers.OpenSubtitles.Enabled = false
	config.Providers.ASSRT = model.ASSRTSettings{Enabled: true, BaseURL: upstream.URL, Token: "test"}
	config.Settings.MinimumMatchGrade = model.MatchGradeA
	if err = a.UpdateConfiguration(config); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(New(a, "0.2.24", nil).Handler())
	defer server.Close()
	response, err := http.Post(server.URL+"/api/admin/search", "application/json", strings.NewReader(`{"query":"Movie 2025","year":2025}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var payload struct {
		OK   bool `json:"ok"`
		Data struct {
			Results      []model.SearchResult `json:"results"`
			MinimumGrade model.MatchGrade     `json:"minimum_match_grade"`
			MinimumScore int                  `json:"minimum_score"`
		} `json:"data"`
	}
	if err = json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 || !payload.OK || len(payload.Data.Results) != 1 || payload.Data.MinimumGrade != model.MatchGradeA || payload.Data.MinimumScore != 70 {
		t.Fatalf("invalid response %+v", payload)
	}
	r := payload.Data.Results[0]
	if r.MatchGrade != model.MatchGradeA || r.MatchGradeReasons == nil || r.ScoreReasons == nil || r.IdentityFit.TitleStrength != "exact" || r.ReleaseFitLevel != "unknown" {
		t.Fatalf("invalid grade contract %+v", r)
	}
	ref, ok := a.FileRef(r.FileID)
	if !ok || ref.MatchGrade != r.MatchGrade || ref.ReleaseFitLevel != r.ReleaseFitLevel || ref.MatchGradeReasons == nil {
		t.Fatalf("lost snapshot %+v", ref)
	}
}
