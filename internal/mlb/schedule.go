package mlb

import (
	"context"
	"fmt"
	"time"
)

type scheduleResponse struct {
	Dates []struct {
		Date  string `json:"date"`
		Games []Game `json:"games"`
	} `json:"dates"`
}

func (c *Client) GetDayData(ctx context.Context, date time.Time, sportID int) ([]Game, error) {
	dateStr := date.Format("2006-01-02")
	url := fmt.Sprintf(
		"%s/api/v1/schedule?sportId=%d&date=%s&hydrate=team,broadcasts(all),game(content(media(epg))),linescore,flags,lineups&language=en",
		statsBase, sportID, dateStr,
	)

	var resp scheduleResponse
	if err := c.get(ctx, url, &resp); err != nil {
		return nil, fmt.Errorf("schedule %s: %w", dateStr, err)
	}

	if len(resp.Dates) == 0 {
		return nil, nil
	}
	return resp.Dates[0].Games, nil
}

func (c *Client) GetWeeksData(ctx context.Context, startDate time.Time, sportID int) ([]Game, error) {
	endDate := startDate.AddDate(0, 0, 6)
	url := fmt.Sprintf(
		"%s/api/v1/schedule?sportId=%d&startDate=%s&endDate=%s&hydrate=team,broadcasts(all),game(content(media(epg)))&language=en",
		statsBase, sportID, startDate.Format("2006-01-02"), endDate.Format("2006-01-02"),
	)

	var resp scheduleResponse
	if err := c.get(ctx, url, &resp); err != nil {
		return nil, fmt.Errorf("weekly schedule: %w", err)
	}

	var games []Game
	for _, d := range resp.Dates {
		games = append(games, d.Games...)
	}
	return games, nil
}

func LiveDate() time.Time {
	loc, _ := time.LoadLocation("America/New_York")
	return LiveDateIn(loc)
}

func LiveDateIn(loc *time.Location) time.Time {
	if loc == nil {
		loc, _ = time.LoadLocation("America/New_York")
	}
	now := time.Now().In(loc)
	if now.Hour() < 10 {
		return now.AddDate(0, 0, -1)
	}
	return now
}
