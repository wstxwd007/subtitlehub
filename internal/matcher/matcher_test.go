package matcher

import (
	"strings"
	"testing"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func TestParseEpisode(t *testing.T) {
	info := Parse("Breaking.Bad.S05E14.1080p.WEB-DL.mkv")
	if info.Title != "Breaking Bad" || info.Season != 5 || info.Episode != 14 || info.Resolution != "1080p" {
		t.Fatalf("unexpected parse result: %#v", info)
	}
}

func TestScoreRejectsWrongEpisode(t *testing.T) {
	request := model.SearchRequest{Query: "The.Last.of.Us.S01E03.1080p.WEB-DL.mkv"}
	good := model.SearchResult{Provider: "assrt", Release: "The Last of Us S01E03", Language: "zh-cn", Format: "ass", Trusted: true}
	bad := good
	bad.Release = "The Last of Us S01E04"
	goodScore, _ := Score(request, good, []string{"zh-cn"}, []string{"ass", "srt"})
	badScore, _ := Score(request, bad, []string{"zh-cn"}, []string{"ass", "srt"})
	if goodScore <= badScore || goodScore < 70 || badScore >= 70 {
		t.Fatalf("unexpected scores: good=%d bad=%d", goodScore, badScore)
	}
}

func TestChineseText(t *testing.T) {
	if !IsChineseText([]byte("1\n00:00:01,000 --> 00:00:03,000\n这是中文字幕测试。\n")) {
		t.Fatal("expected Chinese subtitle content")
	}
	if IsChineseText([]byte("1\n00:00:01,000 --> 00:00:03,000\nEnglish only subtitle.\n")) {
		t.Fatal("did not expect Chinese subtitle content")
	}
}

func TestScoreUsesNFOIdentityWhenAvailable(t *testing.T) {
	request := model.SearchRequest{Query: "同名电影.2024.mkv", IMDBID: "tt1234567", TMDBID: "7654321"}
	matching := model.SearchResult{Provider: "opensubtitles", Title: "同名电影", IMDBID: 1234567, Language: "zh-cn", Format: "srt"}
	conflicting := matching
	conflicting.IMDBID = 9999999
	matchingScore, matchingReasons := Score(request, matching, []string{"zh-cn"}, []string{"srt"})
	conflictingScore, _ := Score(request, conflicting, []string{"zh-cn"}, []string{"srt"})
	if matchingScore <= conflictingScore || matchingScore-conflictingScore < 50 {
		t.Fatalf("NFO identity did not separate candidates: match=%d conflict=%d reasons=%v", matchingScore, conflictingScore, matchingReasons)
	}
}

func TestEpisodeIdentityComparisonRespectsLevel(t *testing.T) {
	request := model.SearchRequest{
		Query: "Show S01E02", MediaKind: "episode", SeasonNumber: 1, EpisodeNumber: 2,
		SeriesIMDBID: "tt1000001", EpisodeIMDBID: "tt2000002",
		SeriesTMDBID: "1001", EpisodeTMDBID: "2002",
	}
	tests := []struct {
		name       string
		result     model.SearchResult
		wantReason string
	}{
		{name: "same episode imdb", result: model.SearchResult{IMDBID: 2000002, IMDBIDLevel: model.IdentityLevelEpisode}, wantReason: "IMDb 编号一致 +30"},
		{name: "same series imdb", result: model.SearchResult{IMDBID: 1000001, IMDBIDLevel: model.IdentityLevelSeries}, wantReason: "IMDb 编号一致 +30"},
		{name: "episode imdb conflict", result: model.SearchResult{IMDBID: 2999999, IMDBIDLevel: model.IdentityLevelEpisode}, wantReason: "IMDb 编号冲突 -35"},
		{name: "series imdb conflict", result: model.SearchResult{IMDBID: 1999999, IMDBIDLevel: model.IdentityLevelSeries}, wantReason: "IMDb 编号冲突 -35"},
		{name: "same episode tmdb", result: model.SearchResult{TMDBID: 2002, TMDBIDLevel: model.IdentityLevelEpisode}, wantReason: "TMDB 编号一致 +25"},
		{name: "series tmdb conflict", result: model.SearchResult{TMDBID: 1999, TMDBIDLevel: model.IdentityLevelSeries}, wantReason: "TMDB 编号冲突 -30"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, reasons := Score(request, test.result, nil, nil)
			if !containsReason(reasons, test.wantReason) {
				t.Fatalf("missing %q: %v", test.wantReason, reasons)
			}
		})
	}
}

func TestCrossLevelEpisodeIdentityIsNeutral(t *testing.T) {
	request := model.SearchRequest{
		Query: "Show S01E02", MediaKind: "episode", SeasonNumber: 1, EpisodeNumber: 2,
		SeriesIMDBID: "tt1000001", SeriesTMDBID: "1001",
	}
	result := model.SearchResult{
		IMDBID: 2000002, IMDBIDLevel: model.IdentityLevelEpisode,
		TMDBID: 2002, TMDBIDLevel: model.IdentityLevelEpisode,
		SeasonNumber: 1, EpisodeNumber: 2,
	}
	_, reasons := Score(request, result, nil, nil)
	if containsReason(reasons, "IMDb 编号") || containsReason(reasons, "TMDB 编号") {
		t.Fatalf("series request ID was compared with episode result ID: %v", reasons)
	}
}

func TestUnclassifiedEpisodeIdentityIsNeutral(t *testing.T) {
	request := model.SearchRequest{
		Query: "Show S01E02", MediaKind: "episode", SeasonNumber: 1, EpisodeNumber: 2,
		SeriesIMDBID: "tt1000001", EpisodeIMDBID: "tt2000002",
	}
	_, reasons := Score(request, model.SearchResult{IMDBID: 9999999}, nil, nil)
	if containsReason(reasons, "IMDb 编号冲突") {
		t.Fatalf("unclassified provider ID must remain neutral: %v", reasons)
	}
}

func TestIdentityEvidenceSeparatesTitleRetrievalFromTitleSimilarity(t *testing.T) {
	request := model.SearchRequest{Query: "浪浪山小妖怪 2025", Year: 2025}
	waaa := model.SearchResult{
		MatchMethod: "title", Title: "WAAA-542 Actress Collection", Release: "WAAA-542.S03E02",
		Language: "zh-cn", Format: "srt",
	}
	waaaEvidence := IdentityEvidence(request, waaa)
	if waaaEvidence.Title != "none" || waaaEvidence.Year != "unknown" {
		t.Fatalf("weak title candidate evidence = %+v", waaaEvidence)
	}
	_, reasons := Score(request, waaa, []string{"zh-cn"}, []string{"srt"})
	if containsReason(reasons, "片名相似") {
		t.Fatalf("title retrieval fabricated title similarity: %v", reasons)
	}

	matching := model.SearchResult{MatchMethod: "title", Title: "浪浪山小妖怪 (2025)"}
	matchingEvidence := IdentityEvidence(request, matching)
	if matchingEvidence.Title != "similar" || matchingEvidence.Year != "exact" {
		t.Fatalf("matching title evidence = %+v", matchingEvidence)
	}
	_, reasons = Score(request, matching, nil, nil)
	if !containsReason(reasons, "片名相似") {
		t.Fatalf("actual title similarity missing from score reasons: %v", reasons)
	}
}

func TestEnglishStopWordsCannotCreateTitleSimilarity(t *testing.T) {
	request := model.SearchRequest{Query: "The Death and Return of Superman", Year: 2019}
	candidate := model.SearchResult{
		MatchMethod: "title", Title: "Dora and the Lost City of Gold", Year: 2019,
		IMDBID: 9999999, IMDBIDLevel: model.IdentityLevelMovie,
	}
	evidence := IdentityEvidence(request, candidate)
	if evidence.Title != "none" || evidence.Year != "exact" {
		t.Fatalf("stop-word-only overlap evidence = %+v", evidence)
	}
	_, reasons := Score(request, candidate, nil, nil)
	if containsReason(reasons, "片名相似") {
		t.Fatalf("stop-word-only overlap received title points: %v", reasons)
	}
}

func TestSupermanRemainsQualifiedWhileDoraRemainsLowConfidence(t *testing.T) {
	request := model.SearchRequest{Query: "The Death and Return of Superman", Year: 2019, IMDBID: "tt7167686"}
	matching := model.SearchResult{
		Title: "The Death and Return of Superman", Year: 2019, IMDBID: 7167686,
		Language: "zh-cn", Format: "srt",
	}
	wrong := model.SearchResult{
		Title: "Dora and the Lost City of Gold", Year: 2019, IMDBID: 7547410,
		Language: "zh-cn", Format: "srt",
	}
	matchingScore, matchingReasons := Score(request, matching, []string{"zh-cn"}, []string{"srt"})
	wrongScore, wrongReasons := Score(request, wrong, []string{"zh-cn"}, []string{"srt"})
	if matchingScore < 70 || wrongScore >= 70 {
		t.Fatalf("confidence boundary regressed: matching=%d (%v) wrong=%d (%v)", matchingScore, matchingReasons, wrongScore, wrongReasons)
	}
	if containsReason(wrongReasons, "片名相似") {
		t.Fatalf("wrong title regained stop-word points: score=%d reasons=%v", wrongScore, wrongReasons)
	}
	if evidence := IdentityEvidence(request, wrong); !evidence.StrongConflict || evidence.Title != "none" {
		t.Fatalf("wrong title evidence regressed: %+v", evidence)
	}
}

func TestSubstantiveEnglishChineseAndShortTitlesRemainSimilar(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		candidate string
	}{
		{name: "full English title", query: "The Death and Return of Superman", candidate: "The.Death.and.Return.of.Superman.2019.1080p.BluRay"},
		{name: "English title without function words", query: "The Death and Return of Superman", candidate: "Death.Return.Superman.2019"},
		{name: "Chinese title", query: "浪浪山小妖怪", candidate: "浪浪山小妖怪.2025.1080p.WEB-DL"},
		{name: "It short title", query: "It", candidate: "IT.2017.1080p.BluRay"},
		{name: "Up short title", query: "Up", candidate: "UP.2009.1080p.BluRay"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := model.SearchRequest{Query: test.query}
			candidate := model.SearchResult{MatchMethod: "title", Release: test.candidate}
			evidence := IdentityEvidence(request, candidate)
			if evidence.Title != "similar" {
				t.Fatalf("title evidence = %+v", evidence)
			}
			_, reasons := Score(request, candidate, nil, nil)
			if !containsReason(reasons, "片名相似 +") {
				t.Fatalf("similar evidence and score reasons diverged: %v", reasons)
			}
		})
	}
}

func TestStopWordOnlyTitlesRequireExactNormalizedMatch(t *testing.T) {
	if similarity := tokenSimilarity(tokens("The And Of"), tokens("The And Of")); similarity != 1 {
		t.Fatalf("identical stop-word title similarity = %v, want 1", similarity)
	}
	if similarity := tokenSimilarity(tokens("The And Of"), tokens("The Of")); similarity != 0 {
		t.Fatalf("different stop-word-only titles similarity = %v, want 0", similarity)
	}
}

func TestIdentityEvidenceMissingTitleIsUnknown(t *testing.T) {
	request := model.SearchRequest{Query: "Movie 2025", Year: 2025}
	evidence := IdentityEvidence(request, model.SearchResult{})
	if evidence.Title != "unknown" {
		t.Fatalf("missing candidate title evidence = %+v", evidence)
	}
	missingTarget := IdentityEvidence(model.SearchRequest{}, model.SearchResult{Title: "Movie"})
	if missingTarget.Title != "unknown" {
		t.Fatalf("missing target title evidence = %+v", missingTarget)
	}
}

func TestIdentityEvidenceExactConflictAndUnknownStates(t *testing.T) {
	movieRequest := model.SearchRequest{Query: "Movie 2025", Year: 2025, IMDBID: "tt1234567", TMDBID: "7654321"}
	exact := IdentityEvidence(movieRequest, model.SearchResult{Title: "Movie 2025", Year: 2025, IMDBID: 1234567, TMDBID: 7654321})
	if exact.IMDB != "exact" || exact.TMDB != "exact" || exact.Year != "exact" {
		t.Fatalf("exact movie evidence = %+v", exact)
	}
	conflict := IdentityEvidence(movieRequest, model.SearchResult{Title: "Movie 2024", Year: 2024, IMDBID: 9999999, TMDBID: 8888888})
	if conflict.IMDB != "conflict" || conflict.TMDB != "conflict" || conflict.Year != "conflict" {
		t.Fatalf("conflicting movie evidence = %+v", conflict)
	}

	episodeRequest := model.SearchRequest{
		Query: "Show S02E03", MediaKind: "episode", SeasonNumber: 2, EpisodeNumber: 3,
		SeriesIMDBID: "tt1000001", EpisodeIMDBID: "tt2000003",
		SeriesTMDBID: "1001", EpisodeTMDBID: "2003",
	}
	seriesExact := IdentityEvidence(episodeRequest, model.SearchResult{IMDBID: 1000001, IMDBIDLevel: model.IdentityLevelSeries, TMDBID: 1001, TMDBIDLevel: model.IdentityLevelSeries, SeasonNumber: 2, EpisodeNumber: 3})
	if seriesExact.IMDB != "exact" || seriesExact.TMDB != "exact" || seriesExact.Season != "exact" || seriesExact.Episode != "exact" {
		t.Fatalf("series-level evidence = %+v", seriesExact)
	}
	episodeExact := IdentityEvidence(episodeRequest, model.SearchResult{IMDBID: 2000003, IMDBIDLevel: model.IdentityLevelEpisode, TMDBID: 2003, TMDBIDLevel: model.IdentityLevelEpisode, SeasonNumber: 2, EpisodeNumber: 3})
	if episodeExact.IMDB != "exact" || episodeExact.TMDB != "exact" {
		t.Fatalf("episode-level evidence = %+v", episodeExact)
	}
	crossLevelRequest := model.SearchRequest{
		Query: "Show S02E03", MediaKind: "episode", SeasonNumber: 2, EpisodeNumber: 3,
		SeriesIMDBID: "tt1000001", SeriesTMDBID: "1001",
	}
	crossLevel := IdentityEvidence(crossLevelRequest, model.SearchResult{IMDBID: 2000003, IMDBIDLevel: model.IdentityLevelEpisode, TMDBID: 2003, TMDBIDLevel: model.IdentityLevelEpisode})
	if crossLevel.IMDB != "unknown" || crossLevel.TMDB != "unknown" {
		t.Fatalf("cross-level identity was treated as conflict: %+v", crossLevel)
	}
	seasonEpisodeConflict := IdentityEvidence(episodeRequest, model.SearchResult{SeasonNumber: 1, EpisodeNumber: 4})
	if seasonEpisodeConflict.Season != "conflict" || seasonEpisodeConflict.Episode != "conflict" {
		t.Fatalf("season/episode conflict evidence = %+v", seasonEpisodeConflict)
	}
}

func TestIdentityEvidenceExposesTheExistingStrongConflictDecision(t *testing.T) {
	request := model.SearchRequest{Query: "Movie 2025", Year: 2025, IMDBID: "tt1234567"}
	matching := IdentityEvidence(request, model.SearchResult{Title: "Movie", Year: 2025, IMDBID: 1234567})
	if matching.StrongConflict {
		t.Fatalf("matching identity marked as strong conflict: %+v", matching)
	}
	conflicting := IdentityEvidence(request, model.SearchResult{Title: "Other Movie", Year: 2024, IMDBID: 9999999})
	if !conflicting.StrongConflict || conflicting.IMDB != "conflict" {
		t.Fatalf("existing matcher conflict was not exposed: %+v", conflicting)
	}
	unknown := IdentityEvidence(request, model.SearchResult{Title: "Movie"})
	if unknown.StrongConflict {
		t.Fatalf("unknown identity marked as strong conflict: %+v", unknown)
	}
}

func TestMovieHashSortEvidenceDoesNotChangeScore(t *testing.T) {
	request := model.SearchRequest{Query: "Movie 2026", IMDBID: "tt1234567"}
	hashResult := model.SearchResult{Title: "Movie", MatchMethod: "moviehash", IMDBID: 1234567, IMDBIDLevel: model.IdentityLevelMovie}
	titleResult := model.SearchResult{Title: "Movie", MatchMethod: "title", IMDBID: 1234567, IMDBIDLevel: model.IdentityLevelMovie}
	hashScore, hashReasons := Score(request, hashResult, nil, nil)
	titleScore, _ := Score(request, titleResult, nil, nil)
	if hashScore != titleScore || !containsReason(hashReasons, "MovieHash 精确命中") {
		t.Fatalf("MovieHash changed points instead of adding evidence: hash=%d title=%d reasons=%v", hashScore, titleScore, hashReasons)
	}
	results := []model.SearchResult{{Title: "Movie", MatchMethod: "title", Score: 100}, {Title: "Movie", MatchMethod: "moviehash", Score: 80}}
	Sort(request, results)
	if results[0].MatchMethod != "moviehash" {
		t.Fatalf("MovieHash evidence did not lead valid candidate ordering: %+v", results)
	}
}

func TestStrongIdentityConflictOverridesMovieHashSortEvidence(t *testing.T) {
	request := model.SearchRequest{Query: "Movie 2026", IMDBID: "tt1234567"}
	results := []model.SearchResult{
		{Title: "Movie", MatchMethod: "moviehash", IMDBID: 9999999, IMDBIDLevel: model.IdentityLevelMovie, Score: 100},
		{Title: "Movie", MatchMethod: "title", IMDBID: 1234567, IMDBIDLevel: model.IdentityLevelMovie, Score: 70},
	}
	Sort(request, results)
	if results[0].MatchMethod != "title" {
		t.Fatalf("conflicting MovieHash candidate outranked valid identity: %+v", results)
	}
}

func TestMovieHashBreaksScoreCeilingTieBeforeReleaseFit(t *testing.T) {
	request := model.SearchRequest{Query: "Movie 2026", VideoPath: "/media/Movie.2026.1080p.WEB-DL-FLUX.mkv"}
	results := []model.SearchResult{
		{Release: "Movie.2026.1080p.WEB-DL-FLUX", MatchMethod: "title", Score: 100},
		{Release: "Movie.2026.1080p.WEB-DL-NTb", MatchMethod: "moviehash", Score: 100},
	}
	Sort(request, results)
	if results[0].MatchMethod != "moviehash" {
		t.Fatalf("MovieHash did not break 100-point tie: %+v", results)
	}
}

func TestProviderPriorityOnlyBreaksCompleteQualityTie(t *testing.T) {
	request := model.SearchRequest{Query: "浪浪山小妖怪 2025", Year: 2025}
	results := []model.SearchResult{
		{Provider: "opensubtitles", Title: "浪浪山小妖怪", Score: 50},
		{Provider: "assrt", Title: "浪浪山小妖怪", Score: 86},
		{Provider: "subhd", Title: "浪浪山小妖怪", Score: 81},
	}
	SortWithProviderPriority(request, results, map[string]int{"opensubtitles": 0, "assrt": 1, "subhd": 2})
	if results[0].Provider != "opensubtitles" || results[1].Provider != "assrt" || results[2].Provider != "subhd" {
		t.Fatalf("provider priority overrode score: %+v", results)
	}

	tied := []model.SearchResult{{Provider: "assrt", Score: 92}, {Provider: "subhd", Score: 92}}
	SortWithProviderPriority(request, tied, map[string]int{"subhd": 0, "assrt": 1})
	if tied[0].Provider != "subhd" {
		t.Fatalf("provider priority did not break complete tie: %+v", tied)
	}
}

func TestChineseLanguagePreferenceOrdersSimplifiedBilingualTraditional(t *testing.T) {
	request := model.SearchRequest{Query: "Example Movie"}
	base := model.SearchResult{Title: "Example Movie", Format: "srt"}
	simplified, _ := Score(request, withLanguage(base, "zh-cn"), []string{"zh-cn", "ze", "zh-tw"}, []string{"srt"})
	bilingual, _ := Score(request, withLanguage(base, "ze"), []string{"zh-cn", "ze", "zh-tw"}, []string{"srt"})
	traditional, _ := Score(request, withLanguage(base, "zh-tw"), []string{"zh-cn", "ze", "zh-tw"}, []string{"srt"})
	if !(simplified > bilingual && bilingual > traditional) {
		t.Fatalf("language order mismatch: zh-cn=%d ze=%d zh-tw=%d", simplified, bilingual, traditional)
	}
}

func withLanguage(result model.SearchResult, language string) model.SearchResult {
	result.Language = language
	return result
}

func TestSourceAndResolutionReleaseFitScoring(t *testing.T) {
	request := model.SearchRequest{
		Query:     "Movie 2025",
		VideoPath: "/media/Movie.2025.2160p.WEB-DL.mkv",
		Year:      2025,
	}
	base := model.SearchResult{Provider: "subhd", Release: "Movie.2025"}
	matched := base
	matched.Release = "Movie.2025.2160p.WEB-DL"
	resolutionConflict := base
	resolutionConflict.Release = "Movie.2025.1080p.WEB-DL"
	sourceConflict := base
	sourceConflict.Release = "Movie.2025.2160p.BluRay"
	bothConflict := base
	bothConflict.Release = "Movie.2025.1080p.BluRay"

	neutralScore, neutralReasons := Score(request, base, nil, nil)
	matchedScore, matchedReasons := Score(request, matched, nil, nil)
	resolutionConflictScore, resolutionConflictReasons := Score(request, resolutionConflict, nil, nil)
	sourceConflictScore, sourceConflictReasons := Score(request, sourceConflict, nil, nil)
	bothConflictScore, bothConflictReasons := Score(request, bothConflict, nil, nil)

	if matchedScore-neutralScore != 8 {
		t.Fatalf("full release match delta = %d, want +8; matched=%d neutral=%d reasons=%v", matchedScore-neutralScore, matchedScore, neutralScore, matchedReasons)
	}
	if resolutionConflictScore-neutralScore != 1 {
		t.Fatalf("source match + resolution conflict delta = %d, want +1; reasons=%v", resolutionConflictScore-neutralScore, resolutionConflictReasons)
	}
	if sourceConflictScore-neutralScore != -5 {
		t.Fatalf("resolution match + source conflict delta = %d, want -5; reasons=%v", sourceConflictScore-neutralScore, sourceConflictReasons)
	}
	if bothConflictScore-neutralScore != -12 {
		t.Fatalf("full release conflict delta = %d, want -12; reasons=%v", bothConflictScore-neutralScore, bothConflictReasons)
	}
	if containsReason(neutralReasons, "片源来源") || containsReason(neutralReasons, "分辨率") {
		t.Fatalf("missing candidate metadata must remain neutral: %v", neutralReasons)
	}
}

func TestStructuredReleaseEvidenceStatesDoNotChangeScore(t *testing.T) {
	request := model.SearchRequest{
		Query: "Movie 2026", VideoPath: "/media/Movie.2026.2160p.WEB-DL-FLUX.mkv", Year: 2026,
	}
	tests := []struct {
		name    string
		release string
		want    model.ReleaseFitEvidence
	}{
		{name: "exact", release: "Movie.2026.2160p.WEB-DL-FLUX", want: model.ReleaseFitEvidence{Source: "exact", Resolution: "exact", ReleaseGroup: "exact", Edition: "unknown"}},
		{name: "family and different group", release: "Movie.2026.2160p.WEBRip-NTb", want: model.ReleaseFitEvidence{Source: "family", Resolution: "exact", ReleaseGroup: "different", Edition: "unknown"}},
		{name: "conflicts", release: "Movie.2026.1080p.BluRay-NTb", want: model.ReleaseFitEvidence{Source: "conflict", Resolution: "conflict", ReleaseGroup: "different", Edition: "unknown"}},
		{name: "unknown", release: "Movie.2026", want: model.ReleaseFitEvidence{Source: "unknown", Resolution: "unknown", ReleaseGroup: "unknown", Edition: "unknown"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := model.SearchResult{Release: test.release}
			before, beforeReasons := Score(request, result, nil, nil)
			evidence := ReleaseEvidence(request, result)
			if evidence != test.want {
				t.Fatalf("evidence = %+v, want %+v", evidence, test.want)
			}
			result.ReleaseFit = evidence
			after, afterReasons := Score(request, result, nil, nil)
			if after != before || strings.Join(afterReasons, "|") != strings.Join(beforeReasons, "|") {
				t.Fatalf("structured evidence changed score: before=%d/%v after=%d/%v", before, beforeReasons, after, afterReasons)
			}
		})
	}
}

func TestMissingTargetReleaseMetadataIsNeutral(t *testing.T) {
	request := model.SearchRequest{Query: "Movie 2025", VideoPath: "/media/Movie.2025.mkv", Year: 2025}
	candidate := model.SearchResult{Release: "Movie.2025.2160p.WEB-DL"}
	score, reasons := Score(request, candidate, nil, nil)
	if containsReason(reasons, "片源来源") || containsReason(reasons, "分辨率") {
		t.Fatalf("missing video release metadata must remain neutral: score=%d reasons=%v", score, reasons)
	}
}

func TestQueryReleaseMetadataFallbackWithoutVideoPath(t *testing.T) {
	request := model.SearchRequest{Query: "Movie.2025.2160p.WEB-DL", Year: 2025}
	matched := model.SearchResult{Release: "Movie.2025.2160p.WEB-DL"}
	neutral := model.SearchResult{Release: "Movie.2025"}
	matchedScore, reasons := Score(request, matched, nil, nil)
	neutralScore, _ := Score(request, neutral, nil, nil)
	if matchedScore-neutralScore != 8 || !containsReason(reasons, "片源来源一致 +5") || !containsReason(reasons, "分辨率一致 +3") {
		t.Fatalf("query fallback release fit mismatch: matched=%d neutral=%d reasons=%v", matchedScore, neutralScore, reasons)
	}
}

func TestReleaseNormalizationHandlesCommonSourceSpellingsAnd4K(t *testing.T) {
	variants := map[string][]string{
		"webdl":  {"WEB-DL", "WEBDL", "Web DL", "WEB_DL"},
		"webrip": {"WEBRip", "WEB-Rip", "WEB Rip", "WEB_Rip"},
		"bluray": {"BluRay", "BLURAY", "Blu-Ray", "Blu Ray", "Blu_Ray"},
		"bdrip":  {"BDRip", "BD-Rip", "BD Rip", "BD_Rip"},
		"hdtv":   {"HDTV", "HD-TV", "HD TV", "HD_TV"},
		"dvdrip": {"DVDRip", "DVD-Rip", "DVD Rip", "DVD_Rip"},
		"remux":  {"REMUX", "Remux"},
	}
	for want, spellings := range variants {
		for _, spelling := range spellings {
			value := "Movie.2160p." + spelling
			info := ParseRelease(value)
			if info.Source != want || normalizeResolution(info.Resolution) != "2160p" {
				t.Fatalf("source variant %q parsed as source=%q resolution=%q", value, info.Source, info.Resolution)
			}
		}
	}
	if normalizeResolution(ParseRelease("Movie.4K.WEB-DL").Resolution) != "2160p" {
		t.Fatal("4K must compare as 2160p without changing persisted parser output")
	}
}

func TestSourceFamilyScoringAndCompositeRemux(t *testing.T) {
	tests := []struct {
		name, target, candidate string
		want                    int
	}{
		{"exact source", "Movie.WEB-DL", "Movie.WEB-DL", 5},
		{"same web family", "Movie.WEB-DL", "Movie.WEBRip", 2},
		{"same disc family", "Movie.BluRay", "Movie.BDRip", 2},
		{"explicit family conflict", "Movie.WEB-DL", "Movie.BluRay", -8},
		{"matching composite remux", "Movie.BluRay.REMUX", "Movie.BluRay.REMUX", 5},
		{"different composite remux family", "Movie.BluRay.REMUX", "Movie.WEB-DL.REMUX", -8},
		{"remux and underlying family", "Movie.BluRay.REMUX", "Movie.BluRay", 2},
		{"missing source neutral", "Movie.WEB-DL", "Movie", 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			points, _ := releaseFit(ParseRelease(test.target), ParseRelease(test.candidate), true)
			if points != test.want {
				t.Fatalf("releaseFit(%q, %q) = %d, want %d", test.target, test.candidate, points, test.want)
			}
		})
	}
}

func TestStrongIdentityConflictSuppressesPositiveSourceFamilyFit(t *testing.T) {
	target := ParseRelease("Movie.WEB-DL")
	candidate := ParseRelease("Movie.WEBRip")
	points, reasons := releaseFit(target, candidate, false)
	if points != 0 || containsReason(reasons, "片源家族一致") {
		t.Fatalf("positive family fit survived identity conflict: points=%d reasons=%v", points, reasons)
	}
}

func TestParseReleaseGroupConservatively(t *testing.T) {
	tests := map[string]string{
		"Movie.2026.2160p.WEB-DL.DDP5.1.H265-FLUX.mkv": "flux",
		"Movie.2026.1080p.BluRay.x264-WiKi.mkv":        "wiki",
		"Series.S01E03.1080p.WEB-DL.H264-NTb.mkv":      "ntb",
		"Movie.2026.1080p.BluRay.x264-CtrlHD.mkv":      "ctrlhd",
		"Movie.2026.2160p.BluRay.REMUX-FraMeSToR.mkv":  "framestor",
		"[SubsPlease] Series S01E03 1080p WEB-DL.mkv":  "subsplease",
		"[Lilith-Raws] Anime - 03 [1080p].mkv":         "lilith-raws",
		"[ANi] Anime - 03 [1080p].mkv":                 "ani",
	}
	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			if got := Parse(name).ReleaseGroup; got != want {
				t.Fatalf("release group = %q, want %q", got, want)
			}
		})
	}

	combined := ParseRelease("Movie.2026.2160p.WEB-DL-FLUX Movie.2026.zh-CN.srt")
	if combined.ReleaseGroup != "flux" {
		t.Fatalf("combined provider release metadata group = %q, want flux", combined.ReleaseGroup)
	}
}

func TestReleaseGroupParserRejectsFalsePositives(t *testing.T) {
	for _, name := range []string{
		"Spider-Man.mkv",
		"Movie.Title.2026.mkv",
		"Movie.2026.zh-CN.srt",
		"Movie.2026.zh-TW.ass",
		"Movie.2026.1080p.WEB-DL.zh-CN.srt",
		"Movie.2026.1080p.WEB-DL.zh-TW.ass",
		"Movie.2026.1080p.WEB-DL.zh-Hans.srt",
		"Movie.2026.1080p.WEB-DL.zh-Hant.ass",
		"Movie.2026.1080p.WEB-DL.zh-HK.srt",
		"Movie.2026.chs.srt",
		"Movie.2026.cht.ass",
		"Movie.2026.SC.srt",
		"Movie.2026.TC.ass",
		"Movie.2026.1080p.BluRay.DTS-HD.MA.mkv",
		"Movie.2026-Extended.mkv",
		"[1080p] Movie Title.mkv",
		"[WEB-DL] Movie Title.mkv",
		"[CHS] Movie Title.mkv",
		"[A1B2C3D4] Movie Title.mkv",
	} {
		t.Run(name, func(t *testing.T) {
			if got := Parse(name).ReleaseGroup; got != "" {
				t.Fatalf("false-positive release group = %q", got)
			}
		})
	}
}

func TestReleaseGroupFitScoring(t *testing.T) {
	tests := []struct {
		name, target, candidate string
		want                    int
	}{
		{"same group", "FLUX", "flux", 4},
		{"case insensitive", "FraMeSToR", "framestor", 4},
		{"different group", "FLUX", "NTb", -2},
		{"candidate group missing", "FLUX", "", 0},
		{"target group missing", "", "FLUX", 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			points, _ := releaseFit(
				MediaInfo{ReleaseGroup: test.target},
				MediaInfo{ReleaseGroup: test.candidate},
				true,
			)
			if points != test.want {
				t.Fatalf("releaseFit(%q, %q) = %d, want %d", test.target, test.candidate, points, test.want)
			}
		})
	}
}

func TestSubtitleLanguageSuffixRemainsNeutralReleaseGroupFit(t *testing.T) {
	target := Parse("Movie.2026.1080p.WEB-DL-FLUX.mkv")
	if target.ReleaseGroup != "flux" {
		t.Fatalf("unexpected target release group: %q", target.ReleaseGroup)
	}

	request := model.SearchRequest{
		Query: "Movie 2026", VideoPath: "/media/Movie.2026.1080p.WEB-DL-FLUX.mkv", Year: 2026,
	}
	for _, fileName := range []string{
		"Movie.2026.1080p.WEB-DL.zh-CN.srt",
		"Movie.2026.1080p.WEB-DL.zh-Hans.srt",
		"Movie.2026.1080p.WEB-DL.zh-Hant.ass",
		"Movie.2026.1080p.WEB-DL.zh-HK.srt",
	} {
		t.Run(fileName, func(t *testing.T) {
			candidate := ParseRelease(fileName)
			if candidate.ReleaseGroup != "" {
				t.Fatalf("subtitle language suffix became release group: %q", candidate.ReleaseGroup)
			}
			result := model.SearchResult{FileName: fileName, Year: 2026}
			_, reasons := Score(request, result, nil, nil)
			if containsReason(reasons, "发布组不同") {
				t.Fatalf("missing candidate release group must remain neutral: %v", reasons)
			}
		})
	}
}

func TestStrongIdentityConflictSuppressesPositiveReleaseGroupFit(t *testing.T) {
	request := model.SearchRequest{
		Query: "Series S01E03", VideoPath: "/media/Series.S01E03.1080p.WEB-DL-FLUX.mkv",
		SeasonNumber: 1, EpisodeNumber: 3,
	}
	wrongEpisode := model.SearchResult{Release: "Series.S01E04.1080p.WEB-DL-FLUX"}
	_, reasons := Score(request, wrongEpisode, nil, nil)
	if containsReason(reasons, "发布组一致") {
		t.Fatalf("release group match rewarded a wrong episode: %v", reasons)
	}

	wrongGroup := ParseRelease("Series.S01E04.1080p.WEB-DL-NTb")
	points, reasons := releaseFit(Parse("Series.S01E03.1080p.WEB-DL-FLUX.mkv"), wrongGroup, false)
	if points != -2 || !containsReason(reasons, "发布组不同 -2") {
		t.Fatalf("negative release group fit must survive identity conflict: points=%d reasons=%v", points, reasons)
	}
}

func TestSortUsesReleaseGroupToBreakScoreCeilingTie(t *testing.T) {
	request := model.SearchRequest{Query: "Movie 2026", VideoPath: "/media/Movie.2026.1080p.WEB-DL-FLUX.mkv", Year: 2026}
	results := []model.SearchResult{
		{Release: "Movie.2026.1080p.WEB-DL-NTb", Score: 100, Rating: 10, DownloadCount: 1000},
		{Release: "Movie.2026.1080p.WEB-DL-FLUX", Score: 100, Rating: 1, DownloadCount: 1},
	}
	Sort(request, results)
	if results[0].Release != "Movie.2026.1080p.WEB-DL-FLUX" {
		t.Fatalf("release group did not break saturated score tie: %+v", results)
	}
}

func TestStrongIdentityConflictSuppressesPositiveReleaseFit(t *testing.T) {
	request := model.SearchRequest{
		Query:         "The Last of Us S01E03",
		VideoPath:     "/media/The.Last.of.Us.S01E03.2160p.WEB-DL.mkv",
		SeasonNumber:  1,
		EpisodeNumber: 3,
	}
	wrongEpisode := model.SearchResult{
		Provider: "assrt", Release: "The.Last.of.Us.S01E04.2160p.WEB-DL",
		Language: "zh-cn", Format: "ass", Trusted: true,
	}
	score, reasons := Score(request, wrongEpisode, []string{"zh-cn"}, []string{"ass"})
	if score >= 70 {
		t.Fatalf("wrong episode unexpectedly qualified: score=%d reasons=%v", score, reasons)
	}
	if containsReason(reasons, "片源来源一致") || containsReason(reasons, "分辨率一致") {
		t.Fatalf("release match rewarded a strong identity conflict: score=%d reasons=%v", score, reasons)
	}
	if !containsReason(reasons, "集数冲突 -45") {
		t.Fatalf("episode conflict reason missing: %v", reasons)
	}
}

func TestParseEditionConservatively(t *testing.T) {
	tests := map[string]string{
		"Movie.Extended.1080p.BluRay-FLUX.mkv":             "extended",
		"Movie.Directors.Cut.1080p.BluRay-FLUX.mkv":        "directors_cut",
		"Movie.2024.Extended.1080p.WEB-DL.mkv":             "extended",
		"Movie.2024.Extended.Edition.1080p.BluRay.mkv":     "extended",
		"Movie.2024.Directors.Cut.2160p.BluRay.mkv":        "directors_cut",
		"Movie.2024.Director's.Cut.2160p.BluRay.mkv":       "directors_cut",
		"Movie.2024.Theatrical.Cut.1080p.WEB-DL.mkv":       "theatrical",
		"Movie.2024.Unrated.1080p.WEB-DL.mkv":              "unrated",
		"Movie.2024.Uncut.1080p.WEB-DL.mkv":                "uncut",
		"Movie.2024.Final.Cut.1080p.BluRay.mkv":            "final_cut",
		"Movie.2024.Ultimate.Cut.1080p.BluRay.mkv":         "ultimate_cut",
		"Movie.2024.Special.Edition.1080p.BluRay.mkv":      "special_edition",
		"Movie.2024.1080p.BluRay.Special.Edition-FLUX.mkv": "special_edition",
	}
	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			if got := Parse(name).Edition; got != want {
				t.Fatalf("edition = %q, want %q", got, want)
			}
		})
	}
}

func TestEditionParserRejectsTitlesAndTechnicalTags(t *testing.T) {
	for _, name := range []string{
		"Final.Cut.2024.1080p.WEB-DL.mkv",
		"The.Extended.Family.2024.1080p.WEB-DL.mkv",
		"Movie.2024.Extended.mkv",
		"Movie.2024.PROPER.REPACK.INTERNAL.REMASTERED.1080p.WEB-DL.mkv",
		"Movie.2024.HDR.DV.IMAX.x264.x265.HEVC.AV1.1080p.WEB-DL.mkv",
	} {
		t.Run(name, func(t *testing.T) {
			if got := Parse(name).Edition; got != "" {
				t.Fatalf("false-positive edition = %q", got)
			}
		})
	}
}

func TestEditionReleaseFitEvidenceAndScoring(t *testing.T) {
	request := model.SearchRequest{
		Query: "Movie 2024", VideoPath: "/media/Movie.2024.Extended.1080p.WEB-DL.mkv", Year: 2024,
	}
	neutral := model.SearchResult{Release: "Movie.2024.1080p.WEB-DL"}
	exact := model.SearchResult{Release: "Movie.2024.Extended.1080p.WEB-DL"}
	conflict := model.SearchResult{Release: "Movie.2024.Directors.Cut.1080p.WEB-DL"}
	neutralScore, neutralReasons := Score(request, neutral, nil, nil)
	exactScore, exactReasons := Score(request, exact, nil, nil)
	conflictScore, conflictReasons := Score(request, conflict, nil, nil)
	if exactScore-neutralScore != 4 || !containsReason(exactReasons, "剪辑版本一致 +4") {
		t.Fatalf("edition exact scoring mismatch: exact=%d neutral=%d reasons=%v", exactScore, neutralScore, exactReasons)
	}
	if conflictScore-neutralScore != -10 || !containsReason(conflictReasons, "剪辑版本冲突 -10") {
		t.Fatalf("edition conflict scoring mismatch: conflict=%d neutral=%d reasons=%v", conflictScore, neutralScore, conflictReasons)
	}
	if containsReason(neutralReasons, "剪辑版本") {
		t.Fatalf("unknown edition must remain neutral: %v", neutralReasons)
	}
	if evidence := ReleaseEvidence(request, exact); evidence.Edition != "exact" {
		t.Fatalf("exact edition evidence = %+v", evidence)
	}
	if evidence := ReleaseEvidence(request, conflict); evidence.Edition != "conflict" {
		t.Fatalf("conflict edition evidence = %+v", evidence)
	}
	if evidence := ReleaseEvidence(request, neutral); evidence.Edition != "unknown" {
		t.Fatalf("unknown edition evidence = %+v", evidence)
	}
}

func TestEditionMissingEitherSideIsNeutral(t *testing.T) {
	for _, test := range []struct {
		target, candidate MediaInfo
	}{
		{target: MediaInfo{Edition: "extended"}},
		{candidate: MediaInfo{Edition: "extended"}},
	} {
		points, reasons := releaseFit(test.target, test.candidate, true)
		if points != 0 || containsReason(reasons, "剪辑版本") {
			t.Fatalf("missing edition was not neutral: points=%d reasons=%v", points, reasons)
		}
	}
}

func TestStrongIdentityConflictSuppressesPositiveEditionFit(t *testing.T) {
	request := model.SearchRequest{
		Query: "Series S01E03", VideoPath: "/media/Series.2024.S01E03.Extended.1080p.WEB-DL.mkv",
		Year: 2024, SeasonNumber: 1, EpisodeNumber: 3,
	}
	_, exactReasons := Score(request, model.SearchResult{Release: "Series.2024.S01E04.Extended.1080p.WEB-DL"}, nil, nil)
	if containsReason(exactReasons, "剪辑版本一致") {
		t.Fatalf("edition match rewarded wrong episode: %v", exactReasons)
	}
	_, conflictReasons := Score(request, model.SearchResult{Release: "Series.2024.S01E04.Directors.Cut.1080p.WEB-DL"}, nil, nil)
	if !containsReason(conflictReasons, "剪辑版本冲突 -10") {
		t.Fatalf("negative edition fit must survive identity conflict: %v", conflictReasons)
	}
}

func TestSortUsesEditionFitAfterScoreWithoutOverridingMovieHash(t *testing.T) {
	request := model.SearchRequest{Query: "Movie 2024", VideoPath: "/media/Movie.2024.Extended.1080p.WEB-DL.mkv", Year: 2024}
	results := []model.SearchResult{
		{Release: "Movie.2024.Directors.Cut.1080p.WEB-DL", Score: 100, Rating: 10},
		{Release: "Movie.2024.Extended.1080p.WEB-DL", Score: 100, Rating: 1},
	}
	Sort(request, results)
	if results[0].Release != "Movie.2024.Extended.1080p.WEB-DL" {
		t.Fatalf("edition fit did not break score tie: %+v", results)
	}
	results = []model.SearchResult{
		{Release: "Movie.2024.Extended.1080p.WEB-DL", MatchMethod: "title", Score: 100},
		{Release: "Movie.2024.Directors.Cut.1080p.WEB-DL", MatchMethod: "moviehash", Score: 80},
	}
	Sort(request, results)
	if results[0].MatchMethod != "moviehash" {
		t.Fatalf("edition fit overrode MovieHash priority: %+v", results)
	}
}

func TestIMDbConflictSuppressesPositiveReleaseFit(t *testing.T) {
	request := model.SearchRequest{
		Query: "Movie 2025", VideoPath: "/media/Movie.2025.2160p.WEB-DL.mkv",
		Year: 2025, IMDBID: "tt1234567",
	}
	candidate := model.SearchResult{
		Release: "Movie.2025.2160p.WEB-DL", Year: 2025, IMDBID: 7654321,
	}
	_, reasons := Score(request, candidate, nil, nil)
	if containsReason(reasons, "片源来源一致") || containsReason(reasons, "分辨率一致") {
		t.Fatalf("release fit rewarded IMDb conflict: %v", reasons)
	}
	if !containsReason(reasons, "IMDb 编号冲突 -35") {
		t.Fatalf("IMDb conflict reason missing: %v", reasons)
	}
}

func TestYearConflictSuppressesPositiveReleaseFit(t *testing.T) {
	request := model.SearchRequest{
		Query: "Movie 2025", VideoPath: "/media/Movie.2025.2160p.WEB-DL.mkv", Year: 2025,
	}
	candidate := model.SearchResult{Release: "Movie.2024.2160p.WEB-DL", Year: 2024}
	_, reasons := Score(request, candidate, nil, nil)
	if containsReason(reasons, "片源来源一致") || containsReason(reasons, "分辨率一致") {
		t.Fatalf("release fit rewarded year conflict: %v", reasons)
	}
	if !containsReason(reasons, "年份冲突 -12") {
		t.Fatalf("year conflict reason missing: %v", reasons)
	}
}

func TestSortUsesReleaseFitToBreakScoreCeilingTie(t *testing.T) {
	request := model.SearchRequest{Query: "Movie 2025", VideoPath: "/media/Movie.2025.2160p.WEB-DL.mkv", Year: 2025}
	results := []model.SearchResult{
		{Provider: "subhd", Release: "Movie.2025", Score: 100, Rating: 10, DownloadCount: 1000},
		{Provider: "subhd", Release: "Movie.2025.2160p.WEB-DL", Score: 100, Rating: 1, DownloadCount: 1},
	}
	Sort(request, results)
	if results[0].Release != "Movie.2025.2160p.WEB-DL" {
		t.Fatalf("release fit did not break saturated score tie: %+v", results)
	}
}

func TestSortDoesNotRewardReleaseFitForWrongEpisode(t *testing.T) {
	request := model.SearchRequest{
		Query: "Series S01E03", VideoPath: "/media/Series.S01E03.2160p.WEB-DL.mkv",
		SeasonNumber: 1, EpisodeNumber: 3,
	}
	results := []model.SearchResult{
		{Release: "Series.S01E04.2160p.WEB-DL", Score: 80, Rating: 1},
		{Release: "Series.S01E04", Score: 80, Rating: 9},
	}
	Sort(request, results)
	if results[0].Release != "Series.S01E04" {
		t.Fatalf("release fit must not break ties in favor of a wrong episode: %+v", results)
	}
}

func containsReason(reasons []string, fragment string) bool {
	for _, reason := range reasons {
		if strings.Contains(reason, fragment) {
			return true
		}
	}
	return false
}
