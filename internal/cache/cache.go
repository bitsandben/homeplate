package cache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type entry struct {
	Value     json.RawMessage `json:"value"`
	ExpiresAt time.Time       `json:"expires_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

type Cache struct {
	dir string
	ttl time.Duration
	mu  sync.RWMutex
}

func New(dir string, ttl time.Duration) *Cache {
	return &Cache{dir: dir, ttl: ttl}
}

func (c *Cache) path(key string) string {
	return filepath.Join(c.dir, key+".json")
}

func (c *Cache) Get(key string, dst any) (bool, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	data, err := os.ReadFile(c.path(key))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	var e entry
	if err := json.Unmarshal(data, &e); err != nil {
		return false, err
	}
	if time.Now().After(e.ExpiresAt) {
		return false, nil
	}
	return true, json.Unmarshal(e.Value, dst)
}

func (c *Cache) Set(key string, val any) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := os.MkdirAll(c.dir, 0755); err != nil {
		return err
	}

	raw, err := json.Marshal(val)
	if err != nil {
		return err
	}

	e := entry{
		Value:     raw,
		ExpiresAt: time.Now().Add(c.ttl),
		UpdatedAt: time.Now(),
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(c.path(key), data, 0600)
}

func (c *Cache) Delete(key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	err := os.Remove(c.path(key))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (c *Cache) UpdatedAt(key string) (time.Time, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	data, err := os.ReadFile(c.path(key))
	if err != nil {
		return time.Time{}, false
	}
	var e entry
	if err := json.Unmarshal(data, &e); err != nil {
		return time.Time{}, false
	}
	return e.UpdatedAt, true
}
