package mlb

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type PlayByPlay struct {
	AllPlays []Play `json:"allPlays"`
}

type Play struct {
	Result     PlayResult  `json:"result"`
	About      PlayAbout   `json:"about"`
	PlayEvents []PlayEvent `json:"playEvents"`
}

type PlayResult struct {
	Event     string `json:"event"`
	EventType string `json:"eventType"`
}

type PlayAbout struct {
	AtBatIndex int       `json:"atBatIndex"`
	HalfInning string    `json:"halfInning"`
	Inning     int       `json:"inning"`
	StartTime  time.Time `json:"startTime"`
	EndTime    time.Time `json:"endTime"`
	IsComplete bool      `json:"isComplete"`
}

type PlayEvent struct {
	Details struct {
		Description string `json:"description"`
		Code        string `json:"code"`
	} `json:"details"`
	StartTime   time.Time `json:"startTime"`
	IsPitch     bool      `json:"isPitch"`
	PitchNumber int       `json:"pitchNumber"`
}

func (c *Client) GetPlayByPlay(ctx context.Context, gamePk int) (*PlayByPlay, error) {
	url := fmt.Sprintf("%s/api/v1/game/%d/playByPlay", statsBase, gamePk)
	var pbp PlayByPlay
	if err := c.get(ctx, url, &pbp); err != nil {
		return nil, fmt.Errorf("play-by-play %d: %w", gamePk, err)
	}
	return &pbp, nil
}

func InningSeekOffset(pbp *PlayByPlay, gameStart time.Time, inning int, halfInning string) (float64, bool) {
	if pbp == nil || len(pbp.AllPlays) == 0 {
		return 0, false
	}

	firstPitchTime := gameStart
	for _, play := range pbp.AllPlays {
		if !play.About.StartTime.IsZero() {
			firstPitchTime = play.About.StartTime
			break
		}
	}

	for _, play := range pbp.AllPlays {
		if play.About.Inning != inning || !strings.EqualFold(play.About.HalfInning, halfInning) || play.About.StartTime.IsZero() {
			continue
		}
		offset := play.About.StartTime.Sub(firstPitchTime).Seconds()
		if offset < 0 {
			return 0, true
		}
		return offset, true
	}

	return 0, false
}
