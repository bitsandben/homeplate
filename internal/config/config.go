package config

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strconv"
)

type Config struct {
	Port       int    `json:"port"`
	DataDir    string `json:"data_dir"`
	Debug      bool   `json:"debug"`
	ProtectKey string `json:"protect_key"`

	AutoSkipAds               bool   `json:"auto_skip_ads"`
	AutoSkipBreaks            bool   `json:"auto_skip_breaks"`
	SkipPrePost               bool   `json:"skip_pre_post"`
	DefaultBroadcast          string `json:"default_broadcast"` // home|away|national|radio
	DefaultQuality            string `json:"default_quality"`   // auto|best|1080p60|720p60|540p|360p|worst
	DefaultAudioTrack         string `json:"default_audio_track"`
	ChromecastLaunchMode      string `json:"chromecast_launch_mode"` // native|link
	ForceVOD                  bool   `json:"force_vod"`
	SkipMode                  string `json:"skip_mode"` // off|commercials|breaks|idle time|pitches
	SpoilerMode               bool   `json:"spoiler_mode"`
	PadDuration               bool   `json:"pad_duration"`
	AutoplayNext              bool   `json:"autoplay_next"`
	Timezone                  string `json:"timezone"`
	TimeFormat                string `json:"time_format"`
	SubtitlesEnabledByDefault bool   `json:"subtitles_enabled_by_default"`
	WatchSaveIntervalSec      int    `json:"watch_save_interval_sec"`
	PlayerTheme               string `json:"player_theme"` // dark|light
	VPNKillSwitch             bool   `json:"vpn_kill_switch"`
	HideBlackedOut            bool   `json:"hide_blacked_out"`
	FavoriteTeamID            int    `json:"favorite_team_id"` // MLB team ID, 0 = none

	FFmpegPath       string `json:"ffmpeg_path"`
	FFmpegEncoder    string `json:"ffmpeg_encoder"`
	ScanMode         bool   `json:"scan_mode"`
	LinkType         string `json:"link_type"`
	GamechangerDelay int    `json:"gamechanger_delay"` // delay in seconds, multiples of 10
}

func Defaults() *Config {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return &Config{
		Port:                 8080,
		DataDir:              filepath.Join(home, ".homeplate"),
		DefaultBroadcast:     "home",
		DefaultQuality:       "best",
		DefaultAudioTrack:    "English",
		ChromecastLaunchMode: "native",
		SkipMode:             "commercials",
		TimeFormat:           "12h",
		PlayerTheme:          "dark",
		FFmpegPath:           "ffmpeg",
		FFmpegEncoder:        "libx264",
		LinkType:             "embed",
		WatchSaveIntervalSec: 15,
	}
}

func Load(dataDir string) (*Config, error) {
	cfg := Defaults()
	cfg.DataDir = dataDir

	data, err := os.ReadFile(filepath.Join(dataDir, "config.json"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(data, cfg); err != nil {
			return nil, err
		}
		cfg.DataDir = dataDir
	}

	if v := os.Getenv("MLB_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			cfg.Port = p
		} else {
			log.Printf("warn: invalid MLB_PORT %q: %v", v, err)
		}
	}
	if v := os.Getenv("MLB_DEBUG"); v == "true" {
		cfg.Debug = true
	} else if v == "false" {
		cfg.Debug = false
	}
	if v := os.Getenv("MLB_PROTECT"); v != "" {
		cfg.ProtectKey = v
	}
	if v := os.Getenv("MLB_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}

	return cfg, nil
}

func (c *Config) Save(dataDir string) error {
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dataDir, "config.json"), data, 0600)
}
