package mlb

import (
	"context"
	"fmt"
)

type highlightsResponse struct {
	Items []HighlightItem `json:"items"`
}

func (c *Client) GetHighlights(ctx context.Context, gamePk int) ([]HighlightItem, error) {
	url := fmt.Sprintf("%s/api/v1/game/%d/content?language=en", statsBase, gamePk)
	var resp struct {
		Highlights struct {
			Highlights highlightsResponse `json:"highlights"`
		} `json:"highlights"`
	}
	if err := c.get(ctx, url, &resp); err != nil {
		return nil, fmt.Errorf("highlights %d: %w", gamePk, err)
	}
	return resp.Highlights.Highlights.Items, nil
}

func (c *Client) GetRecapURL(ctx context.Context, gamePk int) (string, error) {
	items, err := c.GetHighlights(ctx, gamePk)
	if err != nil {
		return "", err
	}
	for _, item := range items {
		for _, pb := range item.Playbacks {
			if pb.Name == "mp4Avc" || pb.Name == "FLASH_2500K_1280X720" {
				return pb.URL, nil
			}
		}
	}
	return "", fmt.Errorf("no recap found for gamePk %d", gamePk)
}
