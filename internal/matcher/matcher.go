package matcher

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/wstxwd007/subtitlehub/internal/model"
)

var (
	seasonEpisodePattern        = regexp.MustCompile(`(?i)(?:^|[ ._\-])s(\d{1,2})[ ._\-]*e(\d{1,3})(?:$|[ ._\-])`)
	episodePattern              = regexp.MustCompile(`(?i)(?:^|[ ._\-])e(?:p)?[ ._\-]*(\d{1,3})(?:$|[ ._\-])`)
	yearPattern                 = regexp.MustCompile(`(?:^|[ ._\-(])(19\d{2}|20\d{2})(?:$|[ ._\-)])`)
	resolutionPattern           = regexp.MustCompile(`(?i)(2160p|1080p|720p|480p|4k)`)
	sourcePattern               = regexp.MustCompile(`(?i)(blu[ ._\-]?ray|web[ ._\-]?dl|web[ ._\-]?rip|hd[ ._\-]?tv|bd[ ._\-]?rip|dvd[ ._\-]?rip|remux)`)
	releaseCodecPattern         = regexp.MustCompile(`(?i)(x264|x265|h[ ._\-]?264|h[ ._\-]?265|hevc|avc|av1)`)
	releaseGroupBracketPattern  = regexp.MustCompile(`\[([^\[\]\r\n]{2,32})\]`)
	releaseGroupTailPattern     = regexp.MustCompile(`(?i)-([a-z][a-z0-9_]{1,31})(?:\.[a-z0-9]{2,5})?(?:$|[\s\[])`)
	releaseGroupChecksumPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}$`)
	nonWordPattern              = regexp.MustCompile(`[^\p{L}\p{N}]+`)
)

var releaseGroupTechnicalTags = map[string]bool{
	"1080p": true, "2160p": true, "720p": true, "480p": true, "4k": true,
	"web": true, "webdl": true, "webrip": true, "bluray": true, "bdrip": true,
	"remux": true, "hdtv": true, "dvdrip": true, "dl": true, "rip": true, "ray": true,
	"x264": true, "x265": true, "h264": true, "h265": true, "hevc": true,
	"avc": true, "av1": true, "aac": true, "dts": true, "flac": true,
	"ddp": true, "eac3": true, "truehd": true, "atmos": true,
	"hdr": true, "dv": true, "dolbyvision": true, "10bit": true, "8bit": true,
	"cn": true, "tw": true, "chs": true, "cht": true, "gb": true, "big5": true,
	"zh": true, "zhcn": true, "zhtw": true, "hans": true, "hant": true, "hk": true, "sc": true, "tc": true,
	"hd": true, "ma": true, "extended": true, "director": true, "directors": true,
	"cut": true, "uncut": true, "theatrical": true, "unrated": true, "final": true,
	"ultimate": true, "special": true, "edition": true, "proper": true, "repack": true,
	"internal": true, "remastered": true, "imax": true,
	"baha": true,
}

var titleStopWords = map[string]bool{
	"the": true, "a": true, "an": true, "and": true, "or": true,
	"of": true, "to": true, "in": true, "on": true, "for": true,
	"with": true, "from": true, "by": true, "at": true,
}

type MediaInfo struct {
	Original     string   `json:"original"`
	Title        string   `json:"title"`
	Year         int      `json:"year"`
	Season       int      `json:"season"`
	Episode      int      `json:"episode"`
	Resolution   string   `json:"resolution"`
	Source       string   `json:"source"`
	ReleaseGroup string   `json:"release_group"`
	Edition      string   `json:"edition"`
	Tokens       []string `json:"tokens"`
	sourceFamily string
}

func Parse(name string) MediaInfo {
	return parse(name, true)
}

// ParseRelease parses provider release text without treating the last dotted
// release tag (for example .WEB-DL or .2025) as a filesystem extension.
func ParseRelease(name string) MediaInfo {
	return parse(name, false)
}

func parse(name string, stripExtension bool) MediaInfo {
	base := filepath.Base(name)
	if stripExtension {
		ext := filepath.Ext(base)
		if ext != "" {
			base = strings.TrimSuffix(base, ext)
		}
	}
	info := MediaInfo{Original: base}
	info.ReleaseGroup = parseReleaseGroup(base)
	info.Edition = parseEdition(base)
	cutAt := len(base)
	if match := seasonEpisodePattern.FindStringSubmatchIndex(base); match != nil {
		info.Season, _ = strconv.Atoi(base[match[2]:match[3]])
		info.Episode, _ = strconv.Atoi(base[match[4]:match[5]])
		cutAt = min(cutAt, match[0])
	} else if match := episodePattern.FindStringSubmatchIndex(base); match != nil {
		info.Episode, _ = strconv.Atoi(base[match[2]:match[3]])
		cutAt = min(cutAt, match[0])
	}
	if match := yearPattern.FindStringSubmatchIndex(base); match != nil {
		info.Year, _ = strconv.Atoi(base[match[2]:match[3]])
		cutAt = min(cutAt, match[0])
	}
	if value := resolutionPattern.FindString(base); value != "" {
		info.Resolution = strings.ToLower(value)
		if index := resolutionPattern.FindStringIndex(base); index != nil {
			cutAt = min(cutAt, index[0])
		}
	}
	if matches := sourcePattern.FindAllStringIndex(base, -1); len(matches) > 0 {
		var sources []string
		for _, match := range matches {
			source := normalizeSource(base[match[0]:match[1]])
			sources = append(sources, source)
			cutAt = min(cutAt, match[0])
		}
		info.Source = sources[0]
		for _, source := range sources {
			if source == "remux" {
				info.Source = "remux"
				continue
			}
			if info.sourceFamily == "" {
				info.sourceFamily = sourceFamily(source)
			}
		}
		if info.Source != "remux" {
			info.sourceFamily = sourceFamily(info.Source)
		}
	}
	title := strings.Trim(nonWordPattern.ReplaceAllString(base[:cutAt], " "), " ")
	if title == "" {
		title = strings.Trim(nonWordPattern.ReplaceAllString(base, " "), " ")
	}
	info.Title = title
	info.Tokens = tokens(title)
	return info
}

func Score(request model.SearchRequest, result model.SearchResult, preferredLanguages, preferredFormats []string) (int, []string) {
	query := Parse(request.Query)
	targetRelease := targetReleaseInfo(request)
	release := ParseRelease(strings.TrimSpace(result.Release + " " + result.FileName + " " + result.Title))
	identity := assessIdentity(request, query, release, result)
	score := 25
	reasons := []string{"基础匹配 +25"}

	titlePoints := int(identity.titleSimilarity * 35)
	if titlePoints > 0 {
		score += titlePoints
		reasons = append(reasons, fmt.Sprintf("片名相似 +%d", titlePoints))
	}

	if identity.imdbCompared {
		if identity.imdbMatched {
			score += 30
			reasons = append(reasons, "IMDb 编号一致 +30")
		} else {
			score -= 35
			reasons = append(reasons, "IMDb 编号冲突 -35")
		}
	}
	if !identity.imdbCompared {
		if identity.tmdbCompared {
			if identity.tmdbMatched {
				score += 25
				reasons = append(reasons, "TMDB 编号一致 +25")
			} else {
				score -= 30
				reasons = append(reasons, "TMDB 编号冲突 -30")
			}
		}
	}
	if result.MatchMethod == "moviehash" {
		reasons = append(reasons, "MovieHash 精确命中")
	}

	if identity.episode > 0 {
		if identity.Evidence.Episode == "exact" {
			score += 18
			reasons = append(reasons, "集数一致 +18")
		} else if identity.Evidence.Episode == "conflict" {
			score -= 45
			reasons = append(reasons, "集数冲突 -45")
		}
	}
	if identity.season > 0 {
		if identity.Evidence.Season == "exact" {
			score += 8
			reasons = append(reasons, "季数一致 +8")
		} else if identity.Evidence.Season == "conflict" {
			score -= 20
			reasons = append(reasons, "季数冲突 -20")
		}
	}

	if identity.year > 0 {
		if identity.Evidence.Year == "exact" {
			score += 7
			reasons = append(reasons, "年份一致 +7")
		} else if identity.Evidence.Year == "conflict" {
			score -= 12
			reasons = append(reasons, "年份冲突 -12")
		}
	}

	if points := languagePreferencePoints(result.Language, preferredLanguages); points > 0 {
		score += points
		reasons = append(reasons, fmt.Sprintf("语言偏好 +%d", points))
	}
	if index := indexFold(preferredFormats, result.Format); index >= 0 {
		points := max(2, 8-index*2)
		score += points
		reasons = append(reasons, fmt.Sprintf("格式偏好 +%d", points))
	}
	if result.Trusted {
		score += 4
		reasons = append(reasons, "可信来源 +4")
	}
	if result.MachineTranslated || result.AITranslated {
		score -= 8
		reasons = append(reasons, "机器翻译 -8")
	}
	if result.HearingImpaired {
		score -= 3
		reasons = append(reasons, "听障标注 -3")
	}

	strongIdentityConflict := identity.strongConflict()

	// Keep the established media-identity score bounded before applying release-fit
	// adjustments. This lets conflicting source/resolution metadata reduce a
	// saturated score, while Sort can still use positive release fit to break
	// otherwise equal scores at the 100-point ceiling.
	score = clamp(score, 0, 100)
	fit, fitReasons := releaseFit(targetRelease, release, !strongIdentityConflict)
	score = clamp(score+fit, 0, 100)
	reasons = append(reasons, fitReasons...)
	return score, reasons
}

func hasStrongIdentityConflict(request model.SearchRequest, query, release MediaInfo, result model.SearchResult) bool {
	return assessIdentity(request, query, release, result).strongConflict()
}

type identityAssessment struct {
	Evidence        model.IdentityFitEvidence
	titleSimilarity float64
	isEpisode       bool
	imdbCompared    bool
	imdbMatched     bool
	tmdbCompared    bool
	tmdbMatched     bool
	year            int
	season          int
	episode         int
}

func assessIdentity(request model.SearchRequest, query, release MediaInfo, result model.SearchResult) identityAssessment {
	assessment := identityAssessment{Evidence: model.IdentityFitEvidence{
		Title: "unknown", IMDB: "unknown", TMDB: "unknown",
		Year: "unknown", Season: "unknown", Episode: "unknown",
	}}
	assessment.isEpisode = request.MediaKind == "episode" || request.MediaKind == "series" || request.EpisodeNumber > 0 || query.Episode > 0
	if len(query.Tokens) > 0 && len(release.Tokens) > 0 {
		assessment.titleSimilarity = tokenSimilarity(query.Tokens, release.Tokens)
		if assessment.titleSimilarity > 0 {
			assessment.Evidence.Title = "similar"
		} else {
			assessment.Evidence.Title = "none"
		}
	}
	assessment.Evidence.TitleStrength = titleStrength(assessment.Evidence.Title, assessment.titleSimilarity)
	assessment.Evidence.TitleSimilarity = int(assessment.titleSimilarity*100 + 0.5)
	assessment.imdbCompared, assessment.imdbMatched = compareIdentity(request, result, true)
	if assessment.imdbCompared {
		assessment.Evidence.IMDB = exactOrConflict(assessment.imdbMatched)
	}
	assessment.tmdbCompared, assessment.tmdbMatched = compareIdentity(request, result, false)
	if assessment.tmdbCompared {
		assessment.Evidence.TMDB = exactOrConflict(assessment.tmdbMatched)
	}

	assessment.season = request.SeasonNumber
	if assessment.season == 0 {
		assessment.season = query.Season
	}
	assessment.episode = request.EpisodeNumber
	if assessment.episode == 0 {
		assessment.episode = query.Episode
	}
	assessment.year = request.Year
	if assessment.year == 0 {
		assessment.year = query.Year
	}
	assessment.Evidence.Season = numericIdentityEvidence(assessment.season, release.Season, result.SeasonNumber)
	assessment.Evidence.Episode = numericIdentityEvidence(assessment.episode, release.Episode, result.EpisodeNumber)
	candidateYear := result.Year
	if candidateYear == 0 {
		candidateYear = release.Year
	}
	assessment.Evidence.Year = numericIdentityEvidence(assessment.year, candidateYear)
	assessment.Evidence.StrongConflict = assessment.strongConflict()
	return assessment
}

func (assessment identityAssessment) strongConflict() bool {
	if assessment.imdbCompared && !assessment.imdbMatched {
		return true
	}
	if assessment.tmdbCompared && !assessment.tmdbMatched {
		return true
	}
	if assessment.isEpisode {
		return assessment.Evidence.Episode == "conflict" || assessment.Evidence.Season == "conflict"
	}
	exactID := assessment.imdbMatched || assessment.tmdbMatched
	return assessment.Evidence.Year == "conflict" && assessment.Evidence.Title != "unknown" && !exactID
}

func numericIdentityEvidence(expected int, candidates ...int) string {
	if expected <= 0 {
		return "unknown"
	}
	matched := false
	for _, candidate := range candidates {
		if candidate > 0 && candidate != expected {
			return "conflict"
		}
		matched = matched || candidate == expected
	}
	if matched {
		return "exact"
	}
	return "unknown"
}

func exactOrConflict(matched bool) string {
	if matched {
		return "exact"
	}
	return "conflict"
}

// compareIdentity only compares IDs that describe the same media level. For
// episodes, an unclassified provider ID is deliberately neutral: a series IMDb
// or TMDB ID and an episode ID are both valid, but they are not interchangeable.
func compareIdentity(request model.SearchRequest, result model.SearchResult, imdb bool) (bool, bool) {
	resultID := result.TMDBID
	resultLevel := result.TMDBIDLevel
	prefix := ""
	legacyID := request.TMDBID
	seriesID := request.SeriesTMDBID
	episodeID := request.EpisodeTMDBID
	if imdb {
		resultID = result.IMDBID
		resultLevel = result.IMDBIDLevel
		prefix = "tt"
		legacyID = request.IMDBID
		seriesID = request.SeriesIMDBID
		episodeID = request.EpisodeIMDBID
	}
	if resultID <= 0 {
		return false, false
	}
	isEpisode := request.MediaKind == "episode" || request.MediaKind == "series" || request.EpisodeNumber > 0 || Parse(request.Query).Episode > 0
	if !isEpisode {
		if resultLevel != "" && resultLevel != model.IdentityLevelMovie {
			return false, false
		}
		requested := numericMediaID(legacyID, prefix)
		return requested > 0, requested > 0 && requested == resultID
	}
	if resultLevel == "" && result.EpisodeNumber > 0 {
		resultLevel = model.IdentityLevelEpisode
	}
	var requested int
	switch resultLevel {
	case model.IdentityLevelEpisode:
		requested = numericMediaID(episodeID, prefix)
		if requested == 0 && seriesID == "" && episodeID == "" {
			requested = numericMediaID(legacyID, prefix)
		}
	case model.IdentityLevelSeries:
		requested = numericMediaID(seriesID, prefix)
	case model.IdentityLevelMovie:
		return false, false
	default:
		return false, false
	}
	return requested > 0, requested > 0 && requested == resultID
}

// releaseFit compares exact source, source family, resolution, release group and edition. Missing metadata
// is deliberately neutral. Positive release-fit signals are suppressed when a
// strong media-identity conflict (IMDb/TMDB/year/season/episode) has already been
// detected, so matching release tags can never compensate for a known wrong
// movie or episode. Negative release-fit signals still apply.
func releaseFit(target, candidate MediaInfo, allowPositive bool) (int, []string) {
	fit := 0
	var reasons []string
	evidence := releaseFitEvidence(target, candidate)
	switch evidence.Source {
	case "exact":
		if allowPositive {
			fit += 5
			reasons = append(reasons, "片源来源一致 +5")
		}
	case "family":
		if allowPositive {
			fit += 2
			reasons = append(reasons, "片源家族一致 +2")
		}
	case "conflict":
		fit -= 8
		reasons = append(reasons, "片源来源冲突 -8")
	}
	switch evidence.Resolution {
	case "exact":
		if allowPositive {
			fit += 3
			reasons = append(reasons, "分辨率一致 +3")
		}
	case "conflict":
		fit -= 4
		reasons = append(reasons, "分辨率冲突 -4")
	}
	switch evidence.ReleaseGroup {
	case "exact":
		if allowPositive {
			fit += 4
			reasons = append(reasons, "发布组一致 +4")
		}
	case "different":
		fit -= 2
		reasons = append(reasons, "发布组不同 -2")
	}
	switch evidence.Edition {
	case "exact":
		if allowPositive {
			fit += 4
			reasons = append(reasons, "剪辑版本一致 +4")
		}
	case "conflict":
		fit -= 10
		reasons = append(reasons, "剪辑版本冲突 -10")
	}
	return fit, reasons
}

func releaseFitEvidence(target, candidate MediaInfo) model.ReleaseFitEvidence {
	evidence := model.ReleaseFitEvidence{
		Source: "unknown", Resolution: "unknown", ReleaseGroup: "unknown", Edition: "unknown",
	}
	if target.Source != "" && candidate.Source != "" {
		sameSource := target.Source == candidate.Source
		sameFamily := target.sourceFamily != "" && target.sourceFamily == candidate.sourceFamily
		familyConflict := target.sourceFamily != "" && candidate.sourceFamily != "" && !sameFamily
		switch {
		case sameSource && !familyConflict:
			evidence.Source = "exact"
		case !sameSource && sameFamily:
			evidence.Source = "family"
		case familyConflict:
			evidence.Source = "conflict"
		}
	}
	targetResolution := normalizeResolution(target.Resolution)
	candidateResolution := normalizeResolution(candidate.Resolution)
	if targetResolution != "" && candidateResolution != "" {
		if targetResolution == candidateResolution {
			evidence.Resolution = "exact"
		} else {
			evidence.Resolution = "conflict"
		}
	}
	if target.ReleaseGroup != "" && candidate.ReleaseGroup != "" {
		if strings.EqualFold(target.ReleaseGroup, candidate.ReleaseGroup) {
			evidence.ReleaseGroup = "exact"
		} else {
			evidence.ReleaseGroup = "different"
		}
	}
	if target.Edition != "" && candidate.Edition != "" {
		if target.Edition == candidate.Edition {
			evidence.Edition = "exact"
		} else {
			evidence.Edition = "conflict"
		}
	}
	return evidence
}

func targetReleaseInfo(request model.SearchRequest) MediaInfo {
	target := ParseRelease(request.Query)
	if strings.TrimSpace(request.VideoPath) != "" {
		target = Parse(request.VideoPath)
	}
	if request.VideoSource != "" {
		source := ParseRelease(request.VideoSource)
		target.Source = source.Source
		target.sourceFamily = source.sourceFamily
	}
	if request.VideoResolution != "" {
		target.Resolution = request.VideoResolution
	}
	return target
}

func ReleaseEvidence(request model.SearchRequest, result model.SearchResult) model.ReleaseFitEvidence {
	target := targetReleaseInfo(request)
	candidate := ParseRelease(strings.TrimSpace(result.Release + " " + result.FileName + " " + result.Title))
	return releaseFitEvidence(target, candidate)
}

// IdentityEvidence exposes the same runtime identity assessment used by Score
// without turning the Provider retrieval method into match evidence.
func IdentityEvidence(request model.SearchRequest, result model.SearchResult) model.IdentityFitEvidence {
	query := Parse(request.Query)
	release := ParseRelease(strings.TrimSpace(result.Release + " " + result.FileName + " " + result.Title))
	return assessIdentity(request, query, release, result).Evidence
}

func parseReleaseGroup(value string) string {
	position := 0
	for _, match := range releaseGroupBracketPattern.FindAllStringSubmatchIndex(value, -1) {
		if strings.TrimSpace(value[position:match[0]]) != "" {
			break
		}
		position = match[1]
		if group := normalizeReleaseGroup(value[match[2]:match[3]]); group != "" {
			return group
		}
	}
	for _, match := range releaseGroupTailPattern.FindAllStringSubmatchIndex(value, -1) {
		if !hasReleaseGroupContext(value[:match[0]]) {
			continue
		}
		if group := normalizeReleaseGroup(value[match[2]:match[3]]); group != "" {
			return group
		}
	}
	return ""
}

func hasReleaseGroupContext(value string) bool {
	return resolutionPattern.MatchString(value) || sourcePattern.MatchString(value) ||
		releaseCodecPattern.MatchString(value)
}

func normalizeReleaseGroup(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || releaseGroupChecksumPattern.MatchString(value) {
		return ""
	}
	key := strings.ToLower(nonWordPattern.ReplaceAllString(value, ""))
	if len(key) < 2 || len(key) > 32 || releaseGroupTechnicalTags[key] {
		return ""
	}
	hasLetter := false
	for _, character := range value {
		if unicode.IsLetter(character) {
			hasLetter = true
			continue
		}
		if !unicode.IsDigit(character) && character != '-' && character != '_' {
			return ""
		}
	}
	if !hasLetter {
		return ""
	}
	return strings.ToLower(value)
}

// parseEdition deliberately recognizes edition markers only in a conventional
// release suffix: after a year and alongside technical release metadata. This
// avoids treating title text such as "Final Cut (2024)" as an edition marker.
func parseEdition(value string) string {
	normalized := strings.ToLower(nonWordPattern.ReplaceAllString(value, " "))
	parts := strings.Fields(normalized)
	yearIndex := -1
	for index, part := range parts {
		year, err := strconv.Atoi(part)
		if err == nil && year >= 1900 && year <= 2099 {
			yearIndex = index
			break
		}
	}
	technicalIndex := -1
	technicalStart := 0
	if yearIndex >= 0 {
		technicalStart = yearIndex + 1
	}
	for index := technicalStart; index < len(parts); index++ {
		end := min(index+3, len(parts))
		probe := strings.Join(parts[index:end], " ")
		if patternStartsAtZero(resolutionPattern, probe) || patternStartsAtZero(sourcePattern, probe) || patternStartsAtZero(releaseCodecPattern, probe) {
			technicalIndex = index
			break
		}
	}
	if technicalIndex < 0 {
		return ""
	}
	start := 0
	if yearIndex >= 0 {
		start = yearIndex + 1
	}
	releaseParts := parts[start:]
	for index := 0; index < len(releaseParts); index++ {
		part := releaseParts[index]
		next := ""
		if index+1 < len(releaseParts) {
			next = releaseParts[index+1]
		}
		edition := ""
		length := 1
		switch {
		case part == "director" && next == "s" && index+2 < len(releaseParts) && releaseParts[index+2] == "cut":
			edition, length = "directors_cut", 3
		case (part == "director" || part == "directors") && next == "cut":
			edition, length = "directors_cut", 2
		case part == "final" && next == "cut":
			edition, length = "final_cut", 2
		case part == "ultimate" && next == "cut":
			edition, length = "ultimate_cut", 2
		case part == "special" && next == "edition":
			edition, length = "special_edition", 2
		case part == "extended":
			edition = "extended"
			if next == "edition" || next == "cut" {
				length = 2
			}
		case part == "theatrical":
			edition = "theatrical"
			if next == "cut" {
				length = 2
			}
		case part == "unrated":
			edition = "unrated"
		case part == "uncut":
			edition = "uncut"
		}
		if edition == "" {
			continue
		}
		absoluteIndex := start + index
		if yearIndex >= 0 || absoluteIndex+length == technicalIndex {
			return edition
		}
	}
	return ""
}

func patternStartsAtZero(pattern *regexp.Regexp, value string) bool {
	match := pattern.FindStringIndex(value)
	return match != nil && match[0] == 0
}

func normalizeResolution(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "4k" {
		return "2160p"
	}
	return value
}

func numericMediaID(value, prefix string) int {
	value = strings.TrimSpace(strings.ToLower(value))
	if prefix != "" {
		value = strings.TrimPrefix(value, prefix)
	}
	id, _ := strconv.Atoi(value)
	return id
}

// HasStrongIdentityConflict reports whether a candidate is known to describe a
// different movie or episode than the request. Provider ordering must never
// promote such a result ahead of a candidate without a known strong conflict.
func HasStrongIdentityConflict(request model.SearchRequest, result model.SearchResult) bool {
	query := Parse(request.Query)
	release := ParseRelease(strings.TrimSpace(result.Release + " " + result.FileName + " " + result.Title))
	return hasStrongIdentityConflict(request, query, release, result)
}

func Sort(request model.SearchRequest, results []model.SearchResult) {
	SortWithProviderPriority(request, results, nil)
}

func SortWithProviderPriority(request model.SearchRequest, results []model.SearchResult, priority map[string]int) {
	for index := range results {
		assessRuntime(request, &results[index])
	}
	sort.SliceStable(results, func(i, j int) bool {
		if left, right := GradeRank(results[i].MatchGrade), GradeRank(results[j].MatchGrade); left != right {
			return left > right
		}
		if results[i].MatchGrade != model.MatchGradeReject {
			leftHash := results[i].MatchMethod == "moviehash"
			rightHash := results[j].MatchMethod == "moviehash"
			if leftHash != rightHash {
				return leftHash
			}
		}
		leftFit := releaseLevelRank(results[i].ReleaseFitLevel)
		rightFit := releaseLevelRank(results[j].ReleaseFitLevel)
		if leftFit != rightFit {
			return leftFit > rightFit
		}
		if results[i].QualityRank != results[j].QualityRank {
			return results[i].QualityRank > results[j].QualityRank
		}
		if results[i].Rating != results[j].Rating {
			return results[i].Rating > results[j].Rating
		}
		if results[i].DownloadCount != results[j].DownloadCount {
			return results[i].DownloadCount > results[j].DownloadCount
		}
		if priority != nil {
			left, leftOK := priority[results[i].Provider]
			right, rightOK := priority[results[j].Provider]
			if !leftOK {
				left = len(priority) + 1
			}
			if !rightOK {
				right = len(priority) + 1
			}
			if left != right {
				return left < right
			}
		}
		return false
	})
}

func IsChineseText(content []byte) bool {
	if len(content) > 128*1024 {
		content = content[:128*1024]
	}
	var han, letters int
	for _, r := range string(content) {
		if unicode.Is(unicode.Han, r) {
			han++
		}
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return han >= 4 && (letters == 0 || float64(han)/float64(letters) >= 0.02)
}

func tokens(value string) []string {
	value = strings.ToLower(nonWordPattern.ReplaceAllString(value, " "))
	ignored := map[string]bool{
		"1080p": true, "2160p": true, "720p": true, "web": true, "dl": true,
		"webrip": true, "bluray": true, "x264": true, "x265": true, "h264": true,
		"h265": true, "hevc": true, "aac": true, "dts": true, "remux": true,
	}
	seen := map[string]bool{}
	var output []string
	for _, token := range strings.Fields(value) {
		if len([]rune(token)) < 2 || ignored[token] || seen[token] {
			continue
		}
		seen[token] = true
		output = append(output, token)
	}
	return output
}

func tokenSimilarity(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	substantiveA := substantiveTitleTokens(a)
	substantiveB := substantiveTitleTokens(b)
	if len(substantiveA) == 0 || len(substantiveB) == 0 {
		if equalTokens(a, b) {
			return 1
		}
		return 0
	}
	set := make(map[string]bool, len(substantiveA))
	for _, value := range substantiveA {
		set[value] = true
	}
	common := 0
	for _, value := range substantiveB {
		if set[value] {
			common++
		}
	}
	return float64(common) / float64(max(len(substantiveA), len(substantiveB)))
}

func substantiveTitleTokens(values []string) []string {
	output := make([]string, 0, len(values))
	for _, value := range values {
		if !titleStopWords[value] {
			output = append(output, value)
		}
	}
	return output
}

func equalTokens(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

func normalizeSource(value string) string {
	value = strings.ToLower(nonWordPattern.ReplaceAllString(value, ""))
	switch value {
	case "bluray":
		return "bluray"
	case "webdl":
		return "webdl"
	case "webrip":
		return "webrip"
	case "bdrip":
		return "bdrip"
	case "hdtv":
		return "hdtv"
	case "dvdrip":
		return "dvdrip"
	case "remux":
		return "remux"
	default:
		return value
	}
}

func sourceFamily(source string) string {
	switch source {
	case "webdl", "webrip":
		return "web"
	case "bluray", "bdrip":
		return "bluray"
	case "hdtv":
		return "broadcast"
	case "dvdrip":
		return "dvd"
	default:
		return ""
	}
}

func isChinese(value string) bool {
	value = strings.ToLower(value)
	return value == "ze" || strings.Contains(value, "zh") || strings.Contains(value, "chi") ||
		strings.Contains(value, "chs") || strings.Contains(value, "cht") ||
		strings.Contains(value, "简") || strings.Contains(value, "繁") ||
		strings.Contains(value, "双语")
}

func languagePreferencePoints(value string, preferred []string) int {
	normalized := strings.ToLower(strings.TrimSpace(value))
	switch normalized {
	case "zh-cn", "chs", "chi", "zho":
		return 12
	case "ze", "zh-en", "zh-cn-en":
		return 10
	case "zh-tw", "cht":
		return 8
	}
	if isChinese(normalized) {
		return 9
	}
	if containsFold(preferred, value) {
		return 10
	}
	return 0
}

func containsFold(values []string, target string) bool { return indexFold(values, target) >= 0 }

func indexFold(values []string, target string) int {
	for index, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(target)) {
			return index
		}
	}
	return -1
}

func clamp(value, low, high int) int { return max(low, min(high, value)) }
