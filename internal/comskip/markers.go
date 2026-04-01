package comskip

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/bitsandben/homeplate/internal/mlb"
)

func ParseEDL(content string) ([]mlb.SkipMarker, error) {
	var markers []mlb.SkipMarker
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		start, err := strconv.ParseFloat(fields[0], 64)
		if err != nil {
			return nil, fmt.Errorf("parse start %q: %w", fields[0], err)
		}
		end, err := strconv.ParseFloat(fields[1], 64)
		if err != nil {
			return nil, fmt.Errorf("parse end %q: %w", fields[1], err)
		}
		markers = append(markers, mlb.SkipMarker{StartSec: start, EndSec: end, Type: "ad"})
	}
	return markers, nil
}

func GenerateEDL(markers []mlb.SkipMarker) string {
	var b strings.Builder
	for _, m := range markers {
		fmt.Fprintf(&b, "%.3f %.3f 3\n", m.StartSec, m.EndSec)
	}
	return b.String()
}

func GenerateTXT(markers []mlb.SkipMarker, fps float64) string {
	if len(markers) == 0 || fps <= 0 {
		return ""
	}

	var b strings.Builder
	lastFrame := markers[len(markers)-1].EndSec * fps
	fmt.Fprintf(&b, "FILE PROCESSING COMPLETE %.0f FRAMES AT  %.0f\n", lastFrame, fps*100)
	b.WriteString("-------------------\n")
	for _, m := range markers {
		fmt.Fprintf(&b, "%.0f\t%.0f\n", m.StartSec*fps, m.EndSec*fps)
	}
	return b.String()
}

func InjectCuePoints(playlist string, markers []mlb.SkipMarker) string {
	if len(markers) == 0 {
		return playlist
	}

	type cue struct {
		at    float64
		isOut bool
		dur   float64
	}
	var cues []cue
	for _, m := range markers {
		cues = append(cues, cue{m.StartSec, true, m.EndSec - m.StartSec})
		cues = append(cues, cue{m.EndSec, false, 0})
	}

	var out strings.Builder
	var elapsed float64
	lines := strings.Split(playlist, "\n")

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "#EXTINF:") {
			dur := 6.0
			after := strings.TrimPrefix(trimmed, "#EXTINF:")
			after = strings.TrimSuffix(after, ",")
			if f, err := strconv.ParseFloat(after, 64); err == nil {
				dur = f
			}
			for _, c := range cues {
				if elapsed <= c.at && c.at < elapsed+dur {
					if c.isOut {
						fmt.Fprintf(&out, "#EXT-X-CUE-OUT:DURATION=%.3f\n", c.dur)
					} else {
						out.WriteString("#EXT-X-CUE-IN\n")
					}
				}
			}
			elapsed += dur
		}

		out.WriteString(line)
		if i < len(lines)-1 {
			out.WriteByte('\n')
		}
	}
	return out.String()
}
