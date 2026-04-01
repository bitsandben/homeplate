package mlb

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

var cdnSegmentRE = regexp.MustCompile(`/[A-Za-z0-9_]+/`)

func (c *Client) GetStreamURL(ctx context.Context, gamePk int, feedType, mediaID string) (*StreamURL, error) {
	if err := c.EnsureSession(ctx); err != nil {
		return nil, err
	}

	if mediaID == "" {
		game, err := c.getGameContent(ctx, gamePk)
		if err != nil {
			return nil, err
		}
		broadcast := selectBroadcast(game, feedType, "", false)
		if broadcast == nil {
			return nil, fmt.Errorf("no matching media found for gamePk %d feedType %q", gamePk, feedType)
		}
		item := broadcastToMediaItem(broadcast)
		mediaID = item.MediaID
		feedType = item.FeedType
	}

	streamURL, cdnToken, err := c.getPlaybackURL(ctx, mediaID)
	if err != nil {
		return nil, err
	}

	return &StreamURL{URL: streamURL, MediaID: mediaID, FeedType: feedType, CDNToken: cdnToken}, nil
}

func SelectPreviewBroadcastCandidate(game *Game, feedType, mediaID string) *Broadcast {
	return selectBroadcast(game, feedType, mediaID, true)
}

func BroadcastReadyForPlayback(b *Broadcast) bool {
	if b == nil {
		return false
	}
	if b.Type != "TV" || !b.AvailableForStreaming || strings.TrimSpace(b.MediaID) == "" {
		return false
	}
	return !strings.EqualFold(strings.TrimSpace(b.MediaState.MediaStateCode), "MEDIA_OFF")
}

func (c *Client) GetGame(ctx context.Context, gamePk int) (*Game, error) {
	return c.getGameContent(ctx, gamePk)
}

func (c *Client) getGameContent(ctx context.Context, gamePk int) (*Game, error) {
	url := fmt.Sprintf(
		"%s/api/v1/schedule?gamePks=%d&hydrate=team,broadcasts(all)&language=en",
		statsBase, gamePk,
	)
	var resp scheduleResponse
	if err := c.get(ctx, url, &resp); err != nil {
		return nil, fmt.Errorf("game broadcasts %d: %w", gamePk, err)
	}
	if len(resp.Dates) == 0 || len(resp.Dates[0].Games) == 0 {
		return nil, fmt.Errorf("game %d not found in schedule", gamePk)
	}
	g := resp.Dates[0].Games[0]
	return &g, nil
}

func (c *Client) selectMediaItem(game *Game, feedType string) *MediaItem {
	broadcast := selectBroadcast(game, feedType, "", false)
	if broadcast == nil {
		return nil
	}
	return broadcastToMediaItem(broadcast)
}

func selectBroadcast(game *Game, feedType, mediaID string, allowNotReady bool) *Broadcast {
	if game == nil {
		return nil
	}

	trimmedMediaID := strings.TrimSpace(mediaID)
	feedType = strings.ToUpper(strings.TrimSpace(feedType))
	var fallback *Broadcast

	for i := range game.Broadcasts {
		broadcast := &game.Broadcasts[i]
		if broadcast.Type != "TV" {
			continue
		}
		if trimmedMediaID != "" {
			if strings.EqualFold(strings.TrimSpace(broadcast.MediaID), trimmedMediaID) {
				return broadcast
			}
			continue
		}
		if !allowNotReady && !BroadcastReadyForPlayback(broadcast) {
			continue
		}
		if feedType == "" {
			return broadcast
		}
		if feedType == "NATIONAL" && broadcast.IsNational {
			return broadcast
		}
		if feedType == "HOME" && strings.EqualFold(broadcast.HomeAway, "home") && !broadcast.IsNational {
			return broadcast
		}
		if feedType == "AWAY" && strings.EqualFold(broadcast.HomeAway, "away") && !broadcast.IsNational {
			return broadcast
		}
		if fallback == nil {
			fallback = broadcast
		}
	}

	return fallback
}

func broadcastToMediaItem(b *Broadcast) *MediaItem {
	feedType := strings.ToUpper(b.HomeAway)
	if b.IsNational {
		feedType = "NATIONAL"
	}
	return &MediaItem{
		MediaID:       b.MediaID,
		FeedType:      feedType,
		MediaFeedType: feedType,
		MediaState:    b.MediaState.MediaStateCode,
		Title:         b.Name,
		CallLetters:   b.CallSign,
		Language:      b.Language,
	}
}

func (c *Client) getPlaybackURL(ctx context.Context, mediaID string) (url, cdnToken string, err error) {
	const query = `mutation initPlaybackSession(
        $adCapabilities: [AdExperienceType]
        $mediaId: String!
        $deviceId: String!
        $sessionId: String!
        $quality: PlaybackQuality
    ) {
        initPlaybackSession(
            adCapabilities: $adCapabilities
            mediaId: $mediaId
            deviceId: $deviceId
            sessionId: $sessionId
            quality: $quality
        ) {
            playback { url token expiration cdn }
        }
    }`

	var resp struct {
		Data struct {
			InitPlaybackSession struct {
				Playback struct {
					URL   string `json:"url"`
					Token string `json:"token"`
				} `json:"playback"`
			} `json:"initPlaybackSession"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}

	body := map[string]any{
		"operationName": "initPlaybackSession",
		"query":         query,
		"variables": map[string]any{
			"adCapabilities": []string{"NONE"},
			"deviceId":       c.session.DeviceID,
			"mediaId":        mediaID,
			"quality":        "PLACEHOLDER",
			"sessionId":      c.session.SessionID,
		},
	}

	if err = c.postGraphQL(ctx, c.session.Token, body, &resp); err != nil {
		return "", "", fmt.Errorf("initPlaybackSession: %w", err)
	}
	if len(resp.Errors) > 0 {
		return "", "", fmt.Errorf("stream error: %s", resp.Errors[0].Message)
	}

	rawURL := resp.Data.InitPlaybackSession.Playback.URL
	if rawURL == "" {
		return "", "", fmt.Errorf("no stream URL in playback response")
	}
	cleanURL := stripFirstCDNPathSegment(rawURL)
	return cleanURL, resp.Data.InitPlaybackSession.Playback.Token, nil
}

func stripFirstCDNPathSegment(rawURL string) string {
	match := cdnSegmentRE.FindStringIndex(rawURL)
	if match == nil {
		return rawURL
	}
	return rawURL[:match[0]] + "/" + rawURL[match[1]:]
}

func (c *Client) GetVariantPlaylist(ctx context.Context, masterURL, quality string) (string, error) {
	return masterURL, nil
}
