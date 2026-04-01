package mlb

import (
	"context"
	"fmt"
	"strings"
)

type blackoutsResponse struct {
	Blackouts []struct {
		GamePk     int  `json:"gamePk"`
		BlackedOut bool `json:"blackedOut"`
	} `json:"blackouts"`
}

func (c *Client) GetBlackouts(ctx context.Context, gamePks []int) (map[int]bool, error) {
	if len(gamePks) == 0 {
		return nil, nil
	}
	if !c.IsLoggedIn() {
		return nil, fmt.Errorf("not authenticated")
	}

	ids := make([]string, len(gamePks))
	for i, id := range gamePks {
		ids[i] = fmt.Sprintf("%d", id)
	}
	url := fmt.Sprintf("%s/api/v1/game/blackouts?gamePks=%s&sportId=1", statsBase, strings.Join(ids, ","))

	var resp blackoutsResponse
	if err := c.getWithAuth(ctx, url, &resp); err != nil {
		return map[int]bool{}, nil
	}

	result := make(map[int]bool, len(resp.Blackouts))
	for _, b := range resp.Blackouts {
		result[b.GamePk] = b.BlackedOut
	}
	return result, nil
}
