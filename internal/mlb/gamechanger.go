package mlb

import (
	"context"
	"fmt"
	"strings"
)

func (c *Client) GetGameChangerStreamURL(ctx context.Context) (string, error) {
	if !c.IsLoggedIn() {
		return "", fmt.Errorf("not authenticated")
	}
	url := fmt.Sprintf("%s/api/v1/linearStream?sportId=%d", mediaBase, SportAFL)
	var resp struct {
		StreamURL string `json:"stream_url"`
	}
	if err := c.getWithAuth(ctx, url, &resp); err != nil {
		return "", fmt.Errorf("gamechanger stream: %w", err)
	}
	return resp.StreamURL, nil
}

func (c *Client) GetBigInningStreamURL(ctx context.Context) (string, error) {
	const featuredVideoListURL = "https://dapi.cms.mlbinfra.com/v2/content/en-us/sel-mlbtv-featured-svod-video-list"
	var resp struct {
		Items []struct {
			Title  string `json:"title"`
			Fields struct {
				Blurb string `json:"blurb"`
				URL   string `json:"url"`
			} `json:"fields"`
		} `json:"items"`
		References struct {
			Video []struct {
				Title  string `json:"title"`
				Fields struct {
					Blurb string `json:"blurb"`
					URL   string `json:"url"`
				} `json:"fields"`
			} `json:"video"`
		} `json:"references"`
	}
	if err := c.get(ctx, featuredVideoListURL, &resp); err != nil {
		return "", fmt.Errorf("big inning stream: %w", err)
	}

	for _, item := range resp.Items {
		if isBigInningItem(item.Title, item.Fields.Blurb, item.Fields.URL) {
			return item.Fields.URL, nil
		}
	}
	for _, item := range resp.References.Video {
		if isBigInningItem(item.Title, item.Fields.Blurb, item.Fields.URL) {
			return item.Fields.URL, nil
		}
	}
	return "", fmt.Errorf("big inning stream: no active Big Inning stream found")
}

func isBigInningItem(title, blurb, streamURL string) bool {
	if strings.TrimSpace(blurb) == "" || strings.TrimSpace(streamURL) == "" {
		return false
	}
	title = strings.TrimSpace(title)
	return strings.HasPrefix(title, "LIVE") && strings.Contains(title, "Big Inning")
}
