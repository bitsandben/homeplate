package mlb

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

type Client struct {
	mu      sync.RWMutex
	http    HTTPDoer
	dataDir string
	session *Session
	debug   bool
}

func NewClient(doer HTTPDoer, dataDir string, debug bool) *Client {
	if doer == nil {
		doer = defaultHTTPClient
	}
	return &Client{
		http:    doer,
		dataDir: dataDir,
		debug:   debug,
	}
}

func (c *Client) SetHTTPClient(doer HTTPDoer) {
	if doer == nil {
		doer = defaultHTTPClient
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.http = doer
}

func (c *Client) doer() HTTPDoer {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.http
}

func (c *Client) Do(req *http.Request) (*http.Response, error) {
	return c.doer().Do(req)
}

const (
	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36"
	statsBase = "https://statsapi.mlb.com"
	mediaBase = "https://media-gateway.mlb.com"
	loginURL  = "https://ids.mlb.com/oauth2/aus1m088yK07noBfh356/v1/token"
)

func (c *Client) get(ctx context.Context, url string, dst any) error {
	doer := c.doer()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, url, body)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func (c *Client) getWithAuth(ctx context.Context, url string, dst any) error {
	doer := c.doer()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	if c.session != nil && c.session.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.session.Token)
	}

	resp, err := doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, url, body)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func (c *Client) post(ctx context.Context, url string, body any, dst any) error {
	doer := c.doer()
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.session != nil && c.session.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.session.Token)
	}

	resp, err := doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, url, body)
	}
	if dst != nil {
		return json.NewDecoder(resp.Body).Decode(dst)
	}
	return nil
}

func (c *Client) postForm(ctx context.Context, rawURL string, values map[string]string, dst any) error {
	doer := c.doer()
	form := url.Values{}
	for k, v := range values {
		form.Set(k, v)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, rawURL, b)
	}
	if dst != nil {
		return json.NewDecoder(resp.Body).Decode(dst)
	}
	return nil
}

func (c *Client) postGraphQL(ctx context.Context, token string, body any, dst any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, mediaBase+"/graphql", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("x-client-name", "WEB")
	req.Header.Set("x-client-version", "7.8.1")
	req.Header.Set("Origin", "https://www.mlb.com")
	req.Header.Set("Referer", "https://www.mlb.com/")
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.doer().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("HTTP %d from media-gateway: %s", resp.StatusCode, b)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

var defaultHTTPClient = &http.Client{
	Timeout: 30 * time.Second,
}
