package comskip

import (
	"sort"
	"strings"
	"time"

	"github.com/bitsandben/homeplate/internal/mlb"
)

const minBreakDuration = 5.0

func DetectBreaks(pbp *mlb.PlayByPlay, streamStart time.Time, skipMode string) []mlb.SkipMarker {
	mode := strings.ToLower(strings.TrimSpace(skipMode))
	markers := make([]mlb.SkipMarker, 0)
	if pbp == nil || len(pbp.AllPlays) == 0 || mode == "" || mode == "off" {
		return markers
	}

	anchor := time.Time{}
	for _, play := range pbp.AllPlays {
		if !play.About.StartTime.IsZero() {
			anchor = play.About.StartTime
			break
		}
	}
	if anchor.IsZero() {
		anchor = streamStart
	}

	toOffset := func(ts time.Time) float64 {
		if ts.IsZero() || anchor.IsZero() {
			return 0
		}
		offset := ts.Sub(anchor).Seconds()
		if offset < 0 {
			return 0
		}
		return offset
	}

	if mode == "pitches" {
		for i, play := range pbp.AllPlays {
			markers = append(markers, detectPitchMarkers(play, toOffset)...)
			if i == 0 {
				continue
			}

			prev := pbp.AllPlays[i-1]
			if prev.About.Inning != play.About.Inning || !strings.EqualFold(prev.About.HalfInning, play.About.HalfInning) {
				continue
			}

			lastPitchTime := lastPitchStart(prev)
			firstPitchTime := firstPitchStart(play)
			if lastPitchTime.IsZero() || firstPitchTime.IsZero() || firstPitchTime.Sub(lastPitchTime).Seconds() < minBreakDuration {
				continue
			}

			markers = append(markers, mlb.SkipMarker{
				StartSec: toOffset(lastPitchTime),
				EndSec:   toOffset(firstPitchTime),
				Type:     "break",
			})
		}
	}

	for i := 1; i < len(pbp.AllPlays); i++ {
		prev := pbp.AllPlays[i-1]
		curr := pbp.AllPlays[i]

		if prev.About.EndTime.IsZero() || curr.About.StartTime.IsZero() {
			continue
		}

		gapStart := toOffset(prev.About.EndTime)
		gapEnd := toOffset(curr.About.StartTime)
		if gapEnd-gapStart < minBreakDuration {
			continue
		}

		isInningBreak := prev.About.Inning != curr.About.Inning || !strings.EqualFold(prev.About.HalfInning, curr.About.HalfInning)

		markerType := ""
		switch mode {
		case "commercials":
			if isInningBreak {
				markerType = "commercial"
			}
		case "breaks":
			if isInningBreak {
				markerType = "commercial"
			} else if isBreakResultGap(prev) {
				markerType = "break"
			}
		case "idle time", "pitches":
			if isInningBreak {
				markerType = "commercial"
			} else if isSubstitutionGap(prev) || isIdleResultGap(prev) {
				markerType = "break"
			}
		}

		if markerType == "" {
			continue
		}

		markers = append(markers, mlb.SkipMarker{
			StartSec: gapStart,
			EndSec:   gapEnd,
			Type:     markerType,
		})
	}

	sort.Slice(markers, func(i, j int) bool {
		if markers[i].StartSec == markers[j].StartSec {
			return markers[i].EndSec < markers[j].EndSec
		}
		return markers[i].StartSec < markers[j].StartSec
	})

	return markers
}

func firstPitchStart(play mlb.Play) time.Time {
	for _, event := range play.PlayEvents {
		if event.IsPitch && !event.StartTime.IsZero() {
			return event.StartTime
		}
	}

	return time.Time{}
}

func lastPitchStart(play mlb.Play) time.Time {
	lastPitchTime := time.Time{}
	for _, event := range play.PlayEvents {
		if event.IsPitch && !event.StartTime.IsZero() {
			lastPitchTime = event.StartTime
		}
	}

	return lastPitchTime
}

func detectPitchMarkers(play mlb.Play, toOffset func(time.Time) float64) []mlb.SkipMarker {
	markers := make([]mlb.SkipMarker, 0)
	lastPitchTime := time.Time{}

	for _, event := range play.PlayEvents {
		if !event.IsPitch || event.StartTime.IsZero() {
			continue
		}
		if !lastPitchTime.IsZero() && event.StartTime.Sub(lastPitchTime).Seconds() >= minBreakDuration {
			markers = append(markers, mlb.SkipMarker{
				StartSec: toOffset(lastPitchTime),
				EndSec:   toOffset(event.StartTime),
				Type:     "break",
			})
		}
		lastPitchTime = event.StartTime
	}

	return markers
}

func isSubstitutionGap(play mlb.Play) bool {
	for _, term := range []string{
		"pitching substitution",
		"defensive sub",
		"mound visit",
		"offensive substitution",
		"defensive switch",
	} {
		if resultContains(play.Result, term) {
			return true
		}
	}

	return false
}

func isBreakResultGap(play mlb.Play) bool {
	return isSubstitutionGap(play) || resultContains(play.Result, "batter timeout") || resultContains(play.Result, "batter-timeout")
}

func isIdleResultGap(play mlb.Play) bool {
	if resultContainsAll(play.Result, "runner", "placed", "base") {
		return true
	}

	for _, term := range []string{
		"challenge",
		"step off",
		"step-off",
		"batter timeout",
		"batter-timeout",
		"placed runner",
	} {
		if resultContains(play.Result, term) {
			return true
		}
	}

	return false
}

func resultContains(result mlb.PlayResult, term string) bool {
	text := normalizedResultText(result)
	return strings.Contains(text, strings.ToLower(term))
}

func resultContainsAll(result mlb.PlayResult, terms ...string) bool {
	text := normalizedResultText(result)
	for _, term := range terms {
		if !strings.Contains(text, strings.ToLower(term)) {
			return false
		}
	}

	return true
}

func normalizedResultText(result mlb.PlayResult) string {
	return strings.ToLower(strings.TrimSpace(result.Event + " " + result.EventType))
}
