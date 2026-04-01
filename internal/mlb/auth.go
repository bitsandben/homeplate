package mlb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func (c *Client) Login(ctx context.Context, username, password string) error {
	if username == "" || password == "" {
		return fmt.Errorf("username and password required")
	}

	var result struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		TokenType    string `json:"token_type"`
	}

	err := c.postForm(ctx, loginURL, map[string]string{
		"grant_type": "password",
		"username":   username,
		"password":   password,
		"scope":      "openid offline_access",
		"client_id":  "0oa3e1nutA1HLzAKG356",
	}, &result)
	if err != nil {
		return fmt.Errorf("MLB login failed: %w", err)
	}

	if result.AccessToken == "" {
		return fmt.Errorf("MLB login returned empty token")
	}

	deviceID, sessionID, entitlements, err := c.initSession(ctx, result.AccessToken)
	if err != nil {
		return fmt.Errorf("session init failed: %w", err)
	}

	sess := &Session{
		Token:        result.AccessToken,
		RefreshToken: result.RefreshToken,
		DeviceID:     deviceID,
		SessionID:    sessionID,
		Entitlements: entitlements,
		ExpiresAt:    time.Now().Add(time.Duration(result.ExpiresIn) * time.Second),
	}
	c.session = sess
	return c.saveSession(sess)
}

func (c *Client) initSession(ctx context.Context, token string) (deviceID, sessionID string, entitlements []string, err error) {
	const query = `mutation initSession($device: InitSessionInput!, $clientType: ClientType!, $experience: ExperienceTypeInput) {
    initSession(device: $device, clientType: $clientType, experience: $experience) {
        deviceId
        sessionId
        entitlements { code }
    }
  }`

	var resp struct {
		Data struct {
			InitSession struct {
				DeviceID     string `json:"deviceId"`
				SessionID    string `json:"sessionId"`
				Entitlements []struct {
					Code string `json:"code"`
				} `json:"entitlements"`
			} `json:"initSession"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}

	body := map[string]any{
		"operationName": "initSession",
		"query":         query,
		"variables": map[string]any{
			"device": map[string]any{
				"appVersion":         "7.8.1",
				"deviceFamily":       "desktop",
				"knownDeviceId":      "",
				"languagePreference": "ENGLISH",
				"manufacturer":       "Apple",
				"model":              "Macintosh",
				"os":                 "macos",
				"osVersion":          "10.15",
			},
			"clientType": "WEB",
		},
	}

	if err = c.postGraphQL(ctx, token, body, &resp); err != nil {
		return "", "", nil, fmt.Errorf("initSession: %w", err)
	}
	if len(resp.Errors) > 0 {
		return "", "", nil, fmt.Errorf("initSession GraphQL error: %s", resp.Errors[0].Message)
	}
	is := resp.Data.InitSession
	codes := make([]string, 0, len(is.Entitlements))
	for _, e := range is.Entitlements {
		codes = append(codes, e.Code)
	}
	return is.DeviceID, is.SessionID, codes, nil
}

func (c *Client) IsLoggedIn() bool {
	if c.session == nil {
		return false
	}
	return time.Now().Before(c.session.ExpiresAt)
}

func (c *Client) GetSession() *Session {
	return c.session
}

func (c *Client) Logout() {
	c.session = nil
	os.Remove(filepath.Join(c.dataDir, "session.json"))
}

func (c *Client) LoadSession() error {
	data, err := os.ReadFile(filepath.Join(c.dataDir, "session.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var sess Session
	if err := json.Unmarshal(data, &sess); err != nil {
		return err
	}
	c.session = &sess
	return nil
}

func (c *Client) EnsureSession(ctx context.Context) error {
	if c.IsLoggedIn() {
		return nil
	}
	if c.session != nil && c.session.RefreshToken != "" {
		if err := c.refreshAccessToken(ctx); err == nil {
			return nil
		}
	}
	creds, err := c.LoadCredentials()
	if err != nil || creds == nil {
		return fmt.Errorf("not authenticated — please log in on the Settings page")
	}
	return c.Login(ctx, creds.Username, creds.Password)
}

func (c *Client) refreshAccessToken(ctx context.Context) error {
	var result struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	err := c.postForm(ctx, loginURL, map[string]string{
		"grant_type":    "refresh_token",
		"refresh_token": c.session.RefreshToken,
		"client_id":     "0oa3e1nutA1HLzAKG356",
	}, &result)
	if err != nil {
		return fmt.Errorf("token refresh failed: %w", err)
	}
	if result.AccessToken == "" {
		return fmt.Errorf("token refresh returned empty access token")
	}
	c.session.Token = result.AccessToken
	c.session.ExpiresAt = time.Now().Add(time.Duration(result.ExpiresIn) * time.Second)
	if result.RefreshToken != "" {
		c.session.RefreshToken = result.RefreshToken
	}
	return c.saveSession(c.session)
}

func (c *Client) saveSession(sess *Session) error {
	if err := os.MkdirAll(c.dataDir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(c.dataDir, "session.json"), data, 0600)
}

func (c *Client) getOrCreateDeviceID() string {
	path := filepath.Join(c.dataDir, "device_id")
	if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
		return string(data)
	}
	id := GenerateDeviceID()
	os.MkdirAll(c.dataDir, 0755)
	os.WriteFile(path, []byte(id), 0600)
	return id
}

func GenerateDeviceID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *Client) SaveCredentials(username, password string) error {
	if err := os.MkdirAll(c.dataDir, 0755); err != nil {
		return err
	}
	creds := Credentials{Username: username, Password: password}
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(c.dataDir, "credentials.json"), data, 0600)
}

func (c *Client) LoadCredentials() (*Credentials, error) {
	data, err := os.ReadFile(filepath.Join(c.dataDir, "credentials.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var creds Credentials
	return &creds, json.Unmarshal(data, &creds)
}
