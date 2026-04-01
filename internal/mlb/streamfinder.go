package mlb

import (
	"context"
	"fmt"
	"sort"
	"time"
)

type StreamFinderSettings struct {
	FavoriteTeamIDs []int  `json:"favorite_team_ids"`
	FeedType        string `json:"feed_type"` // HOME, AWAY, NATIONAL
	SportID         int    `json:"sport_id"`
	SkipFinal       bool   `json:"skip_final"`
	ExcludeGamePks  []int  `json:"exclude_game_pks,omitempty"`
}

func (c *Client) BestGame(ctx context.Context, settings StreamFinderSettings) (*Game, *MediaItem, error) {
	sportID := settings.SportID
	if sportID == 0 {
		sportID = SportMLB
	}

	games, err := c.GetDayData(ctx, LiveDate(), sportID)
	if err != nil {
		return nil, nil, fmt.Errorf("stream finder: %w", err)
	}

	type scored struct {
		game  Game
		score int
	}
	var candidates []scored

	now := time.Now()
	for _, g := range games {
		excluded := false
		for _, ex := range settings.ExcludeGamePks {
			if g.GamePk == ex {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		if settings.SkipFinal && g.Status.AbstractGameState == "Final" {
			continue
		}
		s := 0
		if g.Status.AbstractGameState == "Live" {
			s += 100
		}
		for _, favID := range settings.FavoriteTeamIDs {
			if g.Teams.Home.Team.ID == favID || g.Teams.Away.Team.ID == favID {
				s += 50
				break
			}
		}
		if g.Status.AbstractGameState == "Preview" {
			sinceStart := now.Sub(g.GameDate)
			if sinceStart < 30*time.Minute && sinceStart > -2*time.Hour {
				s += 10
			}
		}
		candidates = append(candidates, scored{g, s})
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})

	if len(candidates) == 0 {
		return nil, nil, fmt.Errorf("no games available")
	}

	best := candidates[0].game
	item := c.selectMediaItem(&best, settings.FeedType)
	return &best, item, nil
}
