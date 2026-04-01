package epg

import (
	"fmt"
	"strings"
	"time"

	"github.com/bitsandben/homeplate/internal/mlb"
)

const icalTimeFormat = "20060102T150405Z"

func GenerateICal(games []mlb.Game) string {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//homeplate//EN\r\n")
	for _, g := range games {
		uid := fmt.Sprintf("mlb-%d@homeplate", g.GamePk)
		start := g.GameDate.UTC().Format(icalTimeFormat)
		end := g.GameDate.UTC().Add(3 * time.Hour).Format(icalTimeFormat)
		summary := fmt.Sprintf("%s @ %s", g.Teams.Away.Team.Name, g.Teams.Home.Team.Name)
		b.WriteString("BEGIN:VEVENT\r\n")
		fmt.Fprintf(&b, "UID:%s\r\n", uid)
		fmt.Fprintf(&b, "DTSTART:%s\r\n", start)
		fmt.Fprintf(&b, "DTEND:%s\r\n", end)
		fmt.Fprintf(&b, "SUMMARY:%s\r\n", summary)
		b.WriteString("END:VEVENT\r\n")
	}
	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}
