package matcher

import (
	"github.com/wstxwd007/subtitlehub/internal/model"
	"testing"
)

func TestBlurayRuntimeReleaseContextOverridesNumericClipName(t *testing.T) {
	request := model.SearchRequest{Query: "Movie 2026", Year: 2026, MediaKind: "movie", VideoPath: "/media/Movie/BDMV/STREAM/00001.m2ts", VideoSource: "BluRay", VideoResolution: "1080p"}
	result := model.SearchResult{Release: "Movie.2026.1080p.BluRay", FileName: "Movie.2026.1080p.BluRay.srt"}
	AssessResult(request, &result, nil, nil)
	if result.ReleaseFit.Source != "exact" || result.ReleaseFit.Resolution != "exact" || result.MatchGrade != model.MatchGradeA {
		t.Fatalf("context ignored: %+v", result)
	}
	plain := request
	plain.VideoSource = ""
	plain.VideoResolution = ""
	if ReleaseEvidence(plain, result).Source != "unknown" {
		t.Fatal("M2TS guessed as Blu-ray")
	}
}
