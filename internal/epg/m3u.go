package epg

import (
	"fmt"
	"strings"

	"github.com/bitsandben/homeplate/internal/mlb"
)

func GenerateM3U(games []mlb.Game, streamBaseURL string) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for _, g := range games {
		name := fmt.Sprintf("%s @ %s", g.Teams.Away.Team.Abbreviation, g.Teams.Home.Team.Abbreviation)
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-id=\"mlb-%d\",%s\n", g.GamePk, name)
		fmt.Fprintf(&b, "%s/master.m3u8?game_pk=%d\n", streamBaseURL, g.GamePk)
	}
	return b.String()
}
