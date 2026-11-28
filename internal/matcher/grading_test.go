package matcher

import (
	"encoding/json"
	"github.com/wstxwd007/subtitlehub/internal/model"
	"strings"
	"testing"
)

func TestGradeIdentityMatrix(t *testing.T) {
	movie := model.SearchRequest{Query: "Alpha Beta Gamma 2025", Year: 2025, IMDBID: "tt123", TMDBID: "456"}
	episode := model.SearchRequest{Query: "Alpha Beta Gamma S02E03", MediaKind: "episode", SeasonNumber: 2, EpisodeNumber: 3, Year: 2025, SeriesIMDBID: "tt123", EpisodeIMDBID: "tt789", SeriesTMDBID: "456", EpisodeTMDBID: "987"}
	tests := []struct {
		name    string
		request model.SearchRequest
		result  model.SearchResult
		want    model.MatchGrade
	}{
		{"movie IMDb", movie, model.SearchResult{Title: "Alpha Beta Gamma", IMDBID: 123}, model.MatchGradeS},
		{"movie TMDB", movie, model.SearchResult{Title: "Alpha Beta Gamma", TMDBID: 456}, model.MatchGradeS},
		{"movie title year", movie, model.SearchResult{Title: "Alpha Beta Gamma", Year: 2025}, model.MatchGradeA},
		{"movie unknown year", movie, model.SearchResult{Title: "Alpha Beta Gamma"}, model.MatchGradeB},
		{"movie medium year", movie, model.SearchResult{Title: "Alpha Beta Extra", Year: 2025}, model.MatchGradeB},
		{"movie weak", movie, model.SearchResult{Title: "Alpha Extra Other"}, model.MatchGradeC},
		{"IMDb conflict", movie, model.SearchResult{IMDBID: 999}, model.MatchGradeReject},
		{"TMDB conflict", movie, model.SearchResult{TMDBID: 999}, model.MatchGradeReject},
		{"IMDb exact does not hide TMDB conflict", movie, model.SearchResult{IMDBID: 123, TMDBID: 999}, model.MatchGradeReject},
		{"remake year", movie, model.SearchResult{Title: "Alpha Beta Gamma", Year: 1995}, model.MatchGradeReject},
		{"exact ID different year", movie, model.SearchResult{Title: "Alpha Beta Gamma", Year: 1995, IMDBID: 123}, model.MatchGradeS},
		{"series ID and numbers", episode, model.SearchResult{IMDBID: 123, IMDBIDLevel: "series", SeasonNumber: 2, EpisodeNumber: 3}, model.MatchGradeS},
		{"episode ID", episode, model.SearchResult{IMDBID: 789, IMDBIDLevel: "episode"}, model.MatchGradeS},
		{"title and numbers", episode, model.SearchResult{Title: "Alpha Beta Gamma", SeasonNumber: 2, EpisodeNumber: 3}, model.MatchGradeS},
		{"medium title numbers", episode, model.SearchResult{Title: "Alpha Beta Extra", SeasonNumber: 2, EpisodeNumber: 3}, model.MatchGradeA},
		{"unknown season", episode, model.SearchResult{Title: "Alpha Beta Gamma", EpisodeNumber: 3}, model.MatchGradeB},
		{"wrong episode", episode, model.SearchResult{Title: "Alpha Beta Gamma", SeasonNumber: 2, EpisodeNumber: 4}, model.MatchGradeReject},
		{"wrong season with exact ID", episode, model.SearchResult{IMDBID: 789, IMDBIDLevel: "episode", SeasonNumber: 1, EpisodeNumber: 3}, model.MatchGradeReject},
		{"episode year diagnostic", episode, model.SearchResult{Title: "Alpha Beta Gamma", SeasonNumber: 2, EpisodeNumber: 3, Year: 2020}, model.MatchGradeS},
		{"cross layer IDs neutral", episode, model.SearchResult{IMDBID: 123, IMDBIDLevel: "movie", TMDBID: 456, TMDBIDLevel: "movie"}, model.MatchGradeC},
		{"series conflict", episode, model.SearchResult{IMDBID: 999, IMDBIDLevel: "series"}, model.MatchGradeReject},
		{"movie cross layer neutral", movie, model.SearchResult{IMDBID: 999, IMDBIDLevel: "episode"}, model.MatchGradeC},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			AssessResult(tt.request, &tt.result, []string{"zh-cn"}, []string{"ass", "srt"})
			if tt.result.MatchGrade != tt.want {
				t.Fatalf("got %s want %s: %+v", tt.result.MatchGrade, tt.want, tt.result)
			}
			if tt.result.MatchGradeReasons == nil {
				t.Fatal("nil grade reasons")
			}
			raw, _ := json.Marshal(tt.result)
			if strings.Contains(string(raw), `"match_grade_reasons":null`) {
				t.Fatal(string(raw))
			}
		})
	}
}

func TestTitleStrengthMatrix(t *testing.T) {
	tests := []struct {
		query, title, strength string
		similarity             int
	}{
		{"The Death and Return of Superman", "Death Return Superman", "exact", 100},
		{"The Death and Return of Superman", "Dora and the Lost City of Gold", "none", 0},
		{"浪浪山小妖怪", "浪浪山小妖怪", "exact", 100},
		{"It", "IT", "exact", 100}, {"Up", "UP", "exact", 100},
		{"Alpha Beta Gamma Delta", "Alpha Beta Gamma Delta Extra", "high", 80},
		{"Alpha Beta Gamma", "Alpha Beta Extra", "medium", 67},
		{"Alpha Beta Gamma", "Alpha Extra Other", "low", 33},
		{"Alpha Beta", "Gamma Delta", "none", 0}, {"Alpha Beta", "", "unknown", 0},
	}
	for _, tt := range tests {
		t.Run(tt.query+"/"+tt.title, func(t *testing.T) {
			e := IdentityEvidence(model.SearchRequest{Query: tt.query}, model.SearchResult{Title: tt.title})
			if e.TitleStrength != tt.strength || e.TitleSimilarity != tt.similarity {
				t.Fatalf("got %+v", e)
			}
		})
	}
}

func TestReleaseCompatibilityMatrix(t *testing.T) {
	tests := []struct {
		name string
		e    model.ReleaseFitEvidence
		hash bool
		want string
	}{
		{"unknown", model.ReleaseFitEvidence{}, false, "unknown"},
		{"source only", model.ReleaseFitEvidence{Source: "exact"}, false, "compatible"},
		{"source resolution", model.ReleaseFitEvidence{Source: "exact", Resolution: "exact"}, false, "good"},
		{"source resolution group", model.ReleaseFitEvidence{Source: "exact", Resolution: "exact", ReleaseGroup: "exact"}, false, "exact"},
		{"edition only", model.ReleaseFitEvidence{Edition: "exact"}, false, "compatible"},
		{"edition group", model.ReleaseFitEvidence{Edition: "exact", ReleaseGroup: "exact"}, false, "exact"},
		{"hash", model.ReleaseFitEvidence{}, true, "exact"},
		{"resolution different", model.ReleaseFitEvidence{Resolution: "conflict"}, false, "mixed"},
		{"group different", model.ReleaseFitEvidence{ReleaseGroup: "different"}, false, "mixed"},
		{"edition conflict", model.ReleaseFitEvidence{Edition: "conflict"}, false, "conflict"},
		{"source conflict", model.ReleaseFitEvidence{Source: "conflict"}, false, "conflict"},
		{"hash does not erase explicit edition conflict", model.ReleaseFitEvidence{Edition: "conflict"}, true, "conflict"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := releaseCompatibility(tt.e, tt.hash); got != tt.want {
				t.Fatalf("%s want %s", got, tt.want)
			}
		})
	}
}

func TestSemanticGradeOrderingMatrix(t *testing.T) {
	req := model.SearchRequest{Query: "Movie 2025", Year: 2025, IMDBID: "tt123", VideoPath: "/media/Movie.2025.2160p.WEB-DL-FLUX.mkv"}
	tests := []struct {
		name          string
		first, second model.SearchResult
	}{
		{"S unknown beats A exact", model.SearchResult{IMDBID: 123, Release: "Movie.2025"}, model.SearchResult{Release: "Movie.2025.2160p.WEB-DL-FLUX", Trusted: true, Language: "zh-cn", Format: "ass"}},
		{"S mixed beats A exact", model.SearchResult{IMDBID: 123, Release: "Movie.2025.1080p.WEB-DL-NTb"}, model.SearchResult{Release: "Movie.2025.2160p.WEB-DL-FLUX"}},
		{"A exact beats A unknown", model.SearchResult{Release: "Movie.2025.2160p.WEB-DL-FLUX"}, model.SearchResult{Release: "Movie.2025", Trusted: true}},
		{"reject hash stays last", model.SearchResult{IMDBID: 123, Release: "Movie.2025"}, model.SearchResult{IMDBID: 999, MatchMethod: "moviehash", Release: "Movie.2025.2160p.WEB-DL-FLUX"}},
		{"same grade hash first", model.SearchResult{IMDBID: 123, MatchMethod: "moviehash", Release: "Movie.2025"}, model.SearchResult{IMDBID: 123, Release: "Movie.2025.2160p.WEB-DL-FLUX"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.first.Provider = "first"
			tt.second.Provider = "second"
			tt.first.Score = 1
			tt.second.Score = 100
			results := []model.SearchResult{tt.second, tt.first}
			for i := range results {
				AssessResult(req, &results[i], []string{"zh-cn"}, []string{"ass", "srt"})
			}
			SortWithProviderPriority(req, results, map[string]int{"second": 0, "first": 1})
			if results[0].Provider != "first" {
				t.Fatalf("unexpected order %+v", results)
			}
		})
	}
}

func TestQualityOnlyBreaksSameGradeReleaseTies(t *testing.T) {
	req := model.SearchRequest{Query: "Movie 2025", Year: 2025}
	base := model.SearchResult{Title: "Movie", Year: 2025, Language: "zh-cn", Format: "ass"}
	tests := []struct {
		name          string
		better, worse model.SearchResult
	}{
		{"language", base, func() model.SearchResult { r := base; r.Language = "en"; return r }()},
		{"format", base, func() model.SearchResult { r := base; r.Format = "srt"; return r }()},
		{"trusted", func() model.SearchResult { r := base; r.Trusted = true; return r }(), base},
		{"AI", base, func() model.SearchResult { r := base; r.AITranslated = true; return r }()},
		{"machine", base, func() model.SearchResult { r := base; r.MachineTranslated = true; return r }()},
		{"hearing", base, func() model.SearchResult { r := base; r.HearingImpaired = true; return r }()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.better.Provider = "better"
			tt.worse.Provider = "worse"
			results := []model.SearchResult{tt.worse, tt.better}
			for i := range results {
				AssessResult(req, &results[i], []string{"zh-cn"}, []string{"ass", "srt"})
			}
			SortWithProviderPriority(req, results, map[string]int{"worse": 0, "better": 1})
			if results[0].Provider != "better" {
				t.Fatalf("quality order %+v", results)
			}
		})
	}
	a, b := base, base
	a.Provider = "assrt"
	b.Provider = "subhd"
	AssessResult(req, &a, nil, nil)
	AssessResult(req, &b, nil, nil)
	if a.Score != b.Score || a.QualityRank != b.QualityRank || a.MatchGrade != b.MatchGrade {
		t.Fatal("provider fixed bonus remains")
	}
	results := []model.SearchResult{a, b}
	SortWithProviderPriority(req, results, map[string]int{"subhd": 0, "assrt": 1})
	if results[0].Provider != "subhd" {
		t.Fatal("priority must break complete tie")
	}
	results = []model.SearchResult{a, b}
	Sort(req, results)
	if results[0].Provider != "assrt" {
		t.Fatal("complete ties must remain stable")
	}
}

func TestConflictingEpisodeMetadataCannotBeMaskedByAnExactField(t *testing.T) {
	req := model.SearchRequest{Query: "Show S01E03", SeasonNumber: 1, EpisodeNumber: 3}
	r := model.SearchResult{Release: "Show.S01E04", EpisodeNumber: 3, SeasonNumber: 1}
	AssessResult(req, &r, nil, nil)
	if r.MatchGrade != model.MatchGradeReject {
		t.Fatalf("explicit episode conflict was masked: %+v", r)
	}
}
