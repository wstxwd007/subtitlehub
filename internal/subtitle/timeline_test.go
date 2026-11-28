package subtitle

import (
	"math"
	"testing"
)

func TestSRTTimelineParsingHandlesBOMLineEndingsAndBadCues(t *testing.T) {
	content := []byte("\ufeff1\r\n00:00:01,250 --> 00:00:03,500\r\nFirst\r\n\r\n" +
		"2\r\n00:00:05.000 --> 00:00:08.750\r\nSecond\r\n\r\n" +
		"3\r\nbad --> 00:00:12,000\r\nBroken\r\n")
	result := CheckTimeline("Movie.srt", content, 120)
	assertTimeline(t, result, TimelineStatusPass, TimelineReasonWithinTolerance, 1.25, 8.75, 2, 1)
}

func TestASSTimelineParsingUsesEventsFormatAndSkipsComments(t *testing.T) {
	content := []byte(`[Script Info]
Title: Test

[Events]
Format: Layer, End, Start, Style, Text
Comment: 0,0:00:30.00,0:00:20.00,Default,Not a cue
Dialogue: 0,0:00:03.50,0:00:01.25,Default,First
Dialogue: 0,0:00:08.75,0:00:05.00,Default,Second, with comma
Dialogue: 0,bad,0:00:09.00,Default,Broken

[Fonts]
Dialogue: 0,0:01:00.00,0:00:50.00,Default,Outside events
`)
	result := CheckTimeline("Movie.ass", content, 120)
	assertTimeline(t, result, TimelineStatusPass, TimelineReasonWithinTolerance, 1.25, 8.75, 2, 1)
}

func TestSSATimelineParsing(t *testing.T) {
	content := []byte(`[Events]
Format: Marked, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: Marked=0,0:00:02.00,0:00:04.50,Default,,0,0,0,,Hello
`)
	result := CheckTimeline("Movie.ssa", content, 120)
	assertTimeline(t, result, TimelineStatusPass, TimelineReasonWithinTolerance, 2, 4.5, 1, 0)
}

func TestASSTimelineWithoutEventsIsUnknown(t *testing.T) {
	result := CheckTimeline("Movie.ass", []byte(`[Script Info]
Dialogue: 0,0:00:02.00,0:00:04.50,Default,Hello
`), 120)
	assertTimeline(t, result, TimelineStatusUnknown, TimelineReasonNoValidCues, 0, 0, 0, 0)
}

func TestVTTTimelineParsingSkipsMetadataBlocksAndSupportsShortTime(t *testing.T) {
	content := []byte("\ufeffWEBVTT\r\n\r\nNOTE 00:59.000 --> 01:00.000\r\nignored\r\n\r\n" +
		"STYLE\r\n::cue { color: lime }\r\n\r\n" +
		"first\r\n00:01.250 --> 00:03.500 align:start\r\nHello\r\n\r\n" +
		"00:00:05.000 --> 00:00:08.750\r\nWorld\r\n")
	result := CheckTimeline("Movie.vtt", content, 120)
	assertTimeline(t, result, TimelineStatusPass, TimelineReasonWithinTolerance, 1.25, 8.75, 2, 0)
}

func TestTimelineGrossMismatchRulesAreConservative(t *testing.T) {
	tests := []struct {
		name         string
		videoSeconds int64
		subtitleEnd  string
		wantStatus   string
		wantReason   string
	}{
		{name: "movie ends normally", videoSeconds: 120 * 60, subtitleEnd: "01:59:00,000", wantStatus: TimelineStatusPass, wantReason: TimelineReasonWithinTolerance},
		{name: "five second overrun", videoSeconds: 120 * 60, subtitleEnd: "02:00:05,000", wantStatus: TimelineStatusPass, wantReason: TimelineReasonWithinTolerance},
		{name: "episode twice as long", videoSeconds: 45 * 60, subtitleEnd: "01:30:00,000", wantStatus: TimelineStatusReject, wantReason: TimelineReasonExceedsVideoDuration},
		{name: "subtitle ends early", videoSeconds: 120 * 60, subtitleEnd: "01:10:00,000", wantStatus: TimelineStatusPass, wantReason: TimelineReasonWithinTolerance},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			content := []byte("1\n00:00:01,000 --> " + test.subtitleEnd + "\nSubtitle\n")
			result := CheckTimeline("Movie.srt", content, test.videoSeconds)
			if result.Status != test.wantStatus || result.Reason != test.wantReason {
				t.Fatalf("timeline result = %+v, want status=%s reason=%s", result, test.wantStatus, test.wantReason)
			}
		})
	}
}

func TestTimelineUnknownCasesRemainNeutral(t *testing.T) {
	missingDuration := CheckTimeline("Movie.srt", []byte("1\n00:00:01,000 --> 00:00:03,000\nSubtitle\n"), 0)
	if missingDuration.Status != TimelineStatusUnknown || missingDuration.Reason != TimelineReasonVideoDurationMissing {
		t.Fatalf("missing duration must be unknown: %+v", missingDuration)
	}
	unsupported := CheckTimeline("Movie.sup", []byte("binary"), 120)
	if unsupported.Status != TimelineStatusUnknown || unsupported.Reason != TimelineReasonUnsupportedFormat {
		t.Fatalf("unsupported format must be unknown: %+v", unsupported)
	}
	broken := CheckTimeline("Movie.srt", []byte("not a subtitle timeline"), 120)
	if broken.Status != TimelineStatusUnknown || broken.Reason != TimelineReasonNoValidCues {
		t.Fatalf("unparseable supported format must be unknown: %+v", broken)
	}
}

func assertTimeline(t *testing.T, result TimelineCheckResult, status, reason string, first, last float64, cues, invalid int) {
	t.Helper()
	if result.Status != status || result.Reason != reason || math.Abs(result.Info.FirstStartSeconds-first) > 0.001 ||
		math.Abs(result.Info.LastEndSeconds-last) > 0.001 || result.Info.CueCount != cues || result.Info.InvalidCueCount != invalid {
		t.Fatalf("timeline result mismatch: %+v", result)
	}
}
