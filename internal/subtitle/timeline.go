package subtitle

import (
	"math"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	TimelineStatusPass    = "pass"
	TimelineStatusReject  = "reject"
	TimelineStatusUnknown = "unknown"

	TimelineReasonWithinTolerance       = "within_video_tolerance"
	TimelineReasonExceedsVideoDuration  = "subtitle_exceeds_video_duration"
	TimelineReasonVideoDurationMissing  = "video_duration_unavailable"
	TimelineReasonUnsupportedFormat     = "unsupported_format"
	TimelineReasonNoValidCues           = "no_valid_cues"
	maximumReasonableTimelineSeconds    = 7 * 24 * 60 * 60
	minimumTimelineToleranceSeconds     = 60
	relativeTimelineTolerancePercentage = 0.05
)

type TimelineInfo struct {
	FirstStartSeconds float64
	LastEndSeconds    float64
	CueCount          int
	InvalidCueCount   int
}

type TimelineCheckResult struct {
	Status string
	Reason string
	Info   TimelineInfo
}

// CheckTimeline only detects gross duration mismatches. A pass means that no
// obvious overrun was found; it does not prove that the subtitle is in sync.
func CheckTimeline(name string, content []byte, videoDurationSeconds int64) TimelineCheckResult {
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	var info TimelineInfo
	switch format {
	case "srt":
		info = parseArrowTimeline(string(content), false)
	case "vtt":
		info = parseArrowTimeline(string(content), true)
	case "ass", "ssa":
		info = parseASSTimeline(string(content))
	default:
		return TimelineCheckResult{Status: TimelineStatusUnknown, Reason: TimelineReasonUnsupportedFormat}
	}
	if videoDurationSeconds <= 0 {
		return TimelineCheckResult{Status: TimelineStatusUnknown, Reason: TimelineReasonVideoDurationMissing, Info: info}
	}
	if info.CueCount == 0 {
		return TimelineCheckResult{Status: TimelineStatusUnknown, Reason: TimelineReasonNoValidCues, Info: info}
	}
	duration := float64(videoDurationSeconds)
	tolerance := math.Max(minimumTimelineToleranceSeconds, duration*relativeTimelineTolerancePercentage)
	if info.LastEndSeconds > duration+tolerance {
		return TimelineCheckResult{Status: TimelineStatusReject, Reason: TimelineReasonExceedsVideoDuration, Info: info}
	}
	return TimelineCheckResult{Status: TimelineStatusPass, Reason: TimelineReasonWithinTolerance, Info: info}
}

func parseArrowTimeline(content string, webVTT bool) TimelineInfo {
	accumulator := timelineAccumulator{}
	ignoredBlock := false
	for _, rawLine := range strings.Split(strings.TrimPrefix(content, "\ufeff"), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" {
			ignoredBlock = false
			continue
		}
		if webVTT && !ignoredBlock {
			upper := strings.ToUpper(line)
			if upper == "STYLE" || upper == "REGION" || upper == "NOTE" || strings.HasPrefix(upper, "NOTE ") {
				ignoredBlock = true
				continue
			}
		}
		if ignoredBlock || !strings.Contains(line, "-->") {
			continue
		}
		parts := strings.SplitN(line, "-->", 2)
		start, startOK := parseTimelineTimestamp(strings.TrimSpace(parts[0]))
		endFields := strings.Fields(strings.TrimSpace(parts[1]))
		if len(endFields) == 0 {
			accumulator.invalid++
			continue
		}
		end, endOK := parseTimelineTimestamp(endFields[0])
		accumulator.add(start, end, startOK && endOK)
	}
	return accumulator.info()
}

func parseASSTimeline(content string) TimelineInfo {
	accumulator := timelineAccumulator{}
	inEvents := false
	startIndex, endIndex, fieldCount := -1, -1, 0
	for _, rawLine := range strings.Split(strings.TrimPrefix(content, "\ufeff"), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inEvents = strings.EqualFold(line, "[Events]")
			continue
		}
		if !inEvents {
			continue
		}
		if value, ok := cutCaseInsensitivePrefix(line, "Format:"); ok {
			fields := strings.Split(value, ",")
			startIndex, endIndex, fieldCount = -1, -1, len(fields)
			for index, field := range fields {
				switch strings.ToLower(strings.TrimSpace(field)) {
				case "start":
					startIndex = index
				case "end":
					endIndex = index
				}
			}
			continue
		}
		value, ok := cutCaseInsensitivePrefix(line, "Dialogue:")
		if !ok {
			continue
		}
		if fieldCount == 0 || startIndex < 0 || endIndex < 0 {
			accumulator.invalid++
			continue
		}
		fields := strings.SplitN(value, ",", fieldCount)
		if len(fields) != fieldCount || startIndex >= len(fields) || endIndex >= len(fields) {
			accumulator.invalid++
			continue
		}
		start, startOK := parseTimelineTimestamp(strings.TrimSpace(fields[startIndex]))
		end, endOK := parseTimelineTimestamp(strings.TrimSpace(fields[endIndex]))
		accumulator.add(start, end, startOK && endOK)
	}
	return accumulator.info()
}

func cutCaseInsensitivePrefix(value, prefix string) (string, bool) {
	if len(value) < len(prefix) || !strings.EqualFold(value[:len(prefix)], prefix) {
		return "", false
	}
	return strings.TrimSpace(value[len(prefix):]), true
}

func parseTimelineTimestamp(value string) (float64, bool) {
	value = strings.ReplaceAll(strings.TrimSpace(value), ",", ".")
	parts := strings.Split(value, ":")
	if len(parts) != 2 && len(parts) != 3 {
		return 0, false
	}
	var hours, minutes float64
	var secondsText string
	var err error
	if len(parts) == 3 {
		hours, err = strconv.ParseFloat(parts[0], 64)
		if err != nil {
			return 0, false
		}
		minutes, err = strconv.ParseFloat(parts[1], 64)
		secondsText = parts[2]
	} else {
		minutes, err = strconv.ParseFloat(parts[0], 64)
		secondsText = parts[1]
	}
	if err != nil {
		return 0, false
	}
	seconds, err := strconv.ParseFloat(secondsText, 64)
	if err != nil || hours < 0 || minutes < 0 || minutes >= 60 || seconds < 0 || seconds >= 60 {
		return 0, false
	}
	total := hours*3600 + minutes*60 + seconds
	if math.IsNaN(total) || math.IsInf(total, 0) || total > maximumReasonableTimelineSeconds {
		return 0, false
	}
	return total, true
}

type timelineAccumulator struct {
	first   float64
	last    float64
	count   int
	invalid int
}

func (a *timelineAccumulator) add(start, end float64, parsed bool) {
	if !parsed || end < start {
		a.invalid++
		return
	}
	if a.count == 0 || start < a.first {
		a.first = start
	}
	if a.count == 0 || end > a.last {
		a.last = end
	}
	a.count++
}

func (a timelineAccumulator) info() TimelineInfo {
	return TimelineInfo{
		FirstStartSeconds: a.first,
		LastEndSeconds:    a.last,
		CueCount:          a.count,
		InvalidCueCount:   a.invalid,
	}
}
