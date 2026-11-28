package matcher

import (
	"strings"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

func titleStrength(state string, similarity float64) string {
	if state == "unknown" {
		return "unknown"
	}
	switch {
	case similarity >= 1:
		return "exact"
	case similarity >= .8:
		return "high"
	case similarity >= .6:
		return "medium"
	case similarity > 0:
		return "low"
	default:
		return "none"
	}
}

// AssessResult derives grade from identity evidence, never from legacy Score.
func AssessResult(request model.SearchRequest, result *model.SearchResult, languages, formats []string) {
	result.Score, result.ScoreReasons = Score(request, *result, languages, formats)
	assessRuntime(request, result)
	result.QualityRank = qualityRank(*result, languages, formats)
}

func assessRuntime(request model.SearchRequest, result *model.SearchResult) {
	query := Parse(request.Query)
	candidate := ParseRelease(strings.TrimSpace(result.Release + " " + result.FileName + " " + result.Title))
	identity := assessIdentity(request, query, candidate, *result)
	result.IdentityFit = identity.Evidence
	result.ReleaseFit = ReleaseEvidence(request, *result)
	result.MatchGrade, result.MatchGradeReasons = assessMatchGrade(identity, *result)
	result.ReleaseFitLevel = releaseCompatibility(result.ReleaseFit, result.MatchMethod == "moviehash" && !identity.strongConflict())
	if identity.strongConflict() && result.ReleaseFitLevel != "conflict" {
		result.ReleaseFitLevel = "unknown"
	}
	result.MatchGradeReasons = append([]string{}, result.MatchGradeReasons...)
	result.ScoreReasons = append([]string{}, result.ScoreReasons...)
}

func assessMatchGrade(identity identityAssessment, result model.SearchResult) (model.MatchGrade, []string) {
	e := identity.Evidence
	if identity.strongConflict() {
		reasons := []string{}
		for _, field := range []struct{ name, state string }{{"IMDb", e.IMDB}, {"TMDB", e.TMDB}, {"季数", e.Season}, {"集数", e.Episode}} {
			if field.state == "conflict" {
				reasons = append(reasons, field.name+"身份冲突")
			}
		}
		if len(reasons) == 0 {
			reasons = append(reasons, "影片年份冲突且缺少精确 ID 锚点")
		}
		return model.MatchGradeReject, reasons
	}
	idExact := e.IMDB == "exact" || e.TMDB == "exact"
	high := e.TitleStrength == "exact" || e.TitleStrength == "high"
	medium := e.TitleStrength == "medium"
	if !identity.isEpisode {
		switch {
		case idExact:
			reasons := []string{"同层唯一 ID 精确一致"}
			if e.Year == "conflict" {
				reasons = append(reasons, "年份元数据不同；保留精确 ID 身份锚点")
			}
			return model.MatchGradeS, reasons
		case high && e.Year == "exact":
			return model.MatchGradeA, []string{"片名高度一致且年份一致"}
		case high:
			return model.MatchGradeB, []string{"片名高度一致，唯一 ID 或年份信息不足"}
		case medium && e.Year == "exact":
			return model.MatchGradeB, []string{"片名中度一致且年份一致"}
		default:
			return model.MatchGradeC, []string{"影片身份证据较弱或不完整"}
		}
	}
	episodeIDExact := e.IMDB == "exact" && effectiveIDLevel(result.IMDBIDLevel, result.EpisodeNumber) == model.IdentityLevelEpisode ||
		e.TMDB == "exact" && effectiveIDLevel(result.TMDBIDLevel, result.EpisodeNumber) == model.IdentityLevelEpisode
	bothNumbers := e.Season == "exact" && e.Episode == "exact"
	var grade model.MatchGrade
	var reason string
	switch {
	case episodeIDExact:
		grade, reason = model.MatchGradeS, "单集唯一 ID 精确一致"
	case idExact && bothNumbers:
		grade, reason = model.MatchGradeS, "系列 ID 与季集信息精确一致"
	case high && bothNumbers:
		grade, reason = model.MatchGradeS, "系列标题与季集信息高度一致"
	case medium && bothNumbers:
		grade, reason = model.MatchGradeA, "季集一致且标题中度一致"
	case idExact || e.Episode == "exact" || high:
		grade, reason = model.MatchGradeB, "剧集身份大概率正确，但证据不完整"
	default:
		grade, reason = model.MatchGradeC, "剧集身份证据较弱或不完整"
	}
	reasons := []string{reason}
	if e.Year == "conflict" {
		reasons = append(reasons, "年份元数据不同；剧集年份语义可能不同，不单独排除")
	}
	return grade, reasons
}

func effectiveIDLevel(level string, episode int) string {
	if level == "" && episode > 0 {
		return model.IdentityLevelEpisode
	}
	return level
}

func releaseCompatibility(e model.ReleaseFitEvidence, moviehash bool) string {
	// Explicit edition/source conflicts remain unsafe for automatic selection,
	// even when retrieval reports a hash hit.
	if e.Edition == "conflict" || e.Source == "conflict" {
		return "conflict"
	}
	if moviehash {
		return "exact"
	}
	if e.Resolution == "conflict" || e.ReleaseGroup == "different" {
		return "mixed"
	}
	positives, strong := 0, 0
	for _, state := range []string{e.Source, e.Resolution, e.ReleaseGroup, e.Edition} {
		if state == "exact" || state == "family" {
			positives++
		}
	}
	for _, state := range []string{e.Source, e.ReleaseGroup, e.Edition} {
		if state == "exact" || state == "family" {
			strong++
		}
	}
	switch {
	case strong >= 2:
		return "exact"
	case positives >= 2:
		return "good"
	case positives == 1:
		return "compatible"
	default:
		return "unknown"
	}
}

func qualityRank(r model.SearchResult, languages, formats []string) int {
	rank := languagePreferencePoints(r.Language, languages)
	if index := indexFold(formats, r.Format); index >= 0 {
		rank += max(2, 8-index*2)
	}
	if r.Trusted {
		rank += 4
	}
	if r.MachineTranslated || r.AITranslated {
		rank -= 8
	}
	if r.HearingImpaired {
		rank -= 3
	}
	return rank
}

func GradeRank(grade model.MatchGrade) int {
	switch grade {
	case model.MatchGradeS:
		return 4
	case model.MatchGradeA:
		return 3
	case model.MatchGradeB:
		return 2
	case model.MatchGradeC:
		return 1
	default:
		return 0
	}
}

func NormalizeMinimumGrade(grade model.MatchGrade) model.MatchGrade {
	normalized := model.MatchGrade(strings.ToLower(strings.TrimSpace(string(grade))))
	if GradeRank(normalized) > 0 {
		return normalized
	}
	return model.MatchGradeA
}

// GradeFromLegacyMinimumScore is configuration migration only, not grading.
func GradeFromLegacyMinimumScore(score int) model.MatchGrade {
	switch {
	case score >= 90 && score <= 100:
		return model.MatchGradeS
	case score >= 70 && score <= 89:
		return model.MatchGradeA
	case score >= 50 && score <= 69:
		return model.MatchGradeB
	case score >= 1 && score <= 49:
		return model.MatchGradeC
	default:
		return model.MatchGradeA
	}
}

func LegacyMinimumScore(grade model.MatchGrade) int {
	switch grade {
	case model.MatchGradeS:
		return 90
	case model.MatchGradeB:
		return 50
	case model.MatchGradeC:
		return 1
	default:
		return 70
	}
}

func MeetsMinimumGrade(result model.SearchResult, minimum model.MatchGrade) bool {
	return !result.IdentityFit.StrongConflict && GradeRank(result.MatchGrade) >= GradeRank(NormalizeMinimumGrade(minimum))
}

func IsAutoDownloadEligible(result model.SearchResult, minimum model.MatchGrade) bool {
	return MeetsMinimumGrade(result, minimum) && result.ReleaseFitLevel != "conflict"
}

func releaseLevelRank(level string) int {
	switch level {
	case "exact":
		return 5
	case "good":
		return 4
	case "compatible":
		return 3
	case "unknown":
		return 2
	case "mixed":
		return 1
	default:
		return 0
	}
}
