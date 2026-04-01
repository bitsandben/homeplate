package mlb

import (
	"context"
	"fmt"
)

func (c *Client) GetEntitlements(ctx context.Context) ([]Entitlement, error) {
	if !c.IsLoggedIn() {
		return nil, fmt.Errorf("not authenticated")
	}
	result := make([]Entitlement, len(c.session.Entitlements))
	for i, code := range c.session.Entitlements {
		result[i] = Entitlement{Code: code}
	}
	return result, nil
}
