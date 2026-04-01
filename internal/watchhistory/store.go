package watchhistory

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxAge = 90 * 24 * time.Hour

type Entry struct {
	GamePk      int       `json:"game_pk"`
	Feed        string    `json:"feed"`
	PositionSec float64   `json:"position_sec"`
	DurationSec float64   `json:"duration_sec"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Store struct {
	path string
	mu   sync.RWMutex
}

func New(dataDir string) *Store {
	return &Store{path: filepath.Join(dataDir, "watch_history.json")}
}

func entryKey(gamePk int, feed string) string {
	return fmt.Sprintf("%d_%s", gamePk, feed)
}

func (s *Store) load() (map[string]Entry, error) {
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return make(map[string]Entry), nil
	}
	if err != nil {
		return nil, err
	}
	var entries map[string]Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return make(map[string]Entry), nil
	}
	cutoff := time.Now().Add(-maxAge)
	for k, e := range entries {
		if e.UpdatedAt.Before(cutoff) {
			delete(entries, k)
		}
	}
	return entries, nil
}

func (s *Store) save(entries map[string]Entry) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0600)
}

func (s *Store) Get(gamePk int, feed string) (Entry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entries, _ := s.load()
	e, ok := entries[entryKey(gamePk, feed)]
	return e, ok
}

func (s *Store) Set(gamePk int, feed string, positionSec, durationSec float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.load()
	if err != nil {
		return err
	}
	entries[entryKey(gamePk, feed)] = Entry{
		GamePk:      gamePk,
		Feed:        feed,
		PositionSec: positionSec,
		DurationSec: durationSec,
		UpdatedAt:   time.Now(),
	}
	return s.save(entries)
}

func (s *Store) Delete(gamePk int, feed string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := s.load()
	if err != nil {
		return err
	}

	key := entryKey(gamePk, feed)
	if _, exists := entries[key]; !exists {
		return nil
	}
	delete(entries, key)

	return s.save(entries)
}
