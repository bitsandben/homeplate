package handlers

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bitsandben/homeplate/internal/config"
	"github.com/bitsandben/homeplate/internal/mlb"
)

func (h *Handler) Settings(w http.ResponseWriter, r *http.Request) {
	tab := r.URL.Query().Get("tab")
	if tab == "" {
		tab = "general"
	}

	creds, _ := h.mlb.LoadCredentials()
	h.cfg.ChromecastLaunchMode = normalizeChromecastLaunchMode(h.cfg.ChromecastLaunchMode)
	page := buildPageData(h.liveDate(), mlb.SportMLB, h.cfg.SpoilerMode, "/settings", false, h.liveDate())
	ents, _ := h.mlb.GetEntitlements(r.Context())
	entCodes := make([]string, len(ents))
	for i, e := range ents {
		entCodes[i] = e.Code
	}

	page.Data = SettingsData{
		Tab:          tab,
		Config:       h.cfg,
		Credentials:  creds,
		VPN:          vpnViewData(h),
		Cache:        cacheEntries(h),
		Teams:        allMLBTeams(),
		IsLoggedIn:   h.mlb.IsLoggedIn(),
		Entitlements: entCodes,
		Message:      r.URL.Query().Get("message"),
		Error:        r.URL.Query().Get("error"),
	}
	render(w, "settings", page)
}

func (h *Handler) SaveGeneralSettings(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	timezone := strings.TrimSpace(r.FormValue("timezone"))
	if timezone != "" {
		if _, err := time.LoadLocation(timezone); err != nil {
			redirectWithQuery(w, r, "/settings", map[string]string{"tab": "general", "error": "Invalid timezone. Use an IANA timezone like America/New_York."})
			return
		}
	}

	if v := strings.ToLower(normalizeFeed(r.FormValue("default_broadcast"))); v != "" {
		h.cfg.DefaultBroadcast = v
	}
	if v := normalizeQuality(r.FormValue("default_quality")); v != "" {
		h.cfg.DefaultQuality = v
	}
	if v := strings.TrimSpace(r.FormValue("default_audio_track")); v != "" {
		h.cfg.DefaultAudioTrack = v
	}
	h.cfg.ChromecastLaunchMode = normalizeChromecastLaunchMode(r.FormValue("chromecast_launch_mode"))
	if v, err := strconv.Atoi(r.FormValue("favorite_team_id")); err == nil {
		h.cfg.FavoriteTeamID = v
	}
	h.cfg.Timezone = timezone
	h.cfg.TimeFormat = normalizeTimeFormat(r.FormValue("time_format"))

	if err := h.cfg.Save(h.cfg.DataDir); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	redirectWithQuery(w, r, "/settings", map[string]string{"tab": "general", "message": "General settings saved."})
}

func (h *Handler) SavePlaybackSettings(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	h.cfg.AutoSkipAds = r.FormValue("auto_skip_ads") == "on"
	h.cfg.AutoSkipBreaks = r.FormValue("auto_skip_breaks") == "on"
	h.cfg.SpoilerMode = r.FormValue("spoiler_mode") == "on"
	h.cfg.PadDuration = r.FormValue("pad_duration") == "on"
	h.cfg.ForceVOD = r.FormValue("force_vod") == "on"
	if rawSkipMode := strings.TrimSpace(r.FormValue("skip_mode")); rawSkipMode != "" {
		skipMode, ok := normalizeSkipMode(rawSkipMode)
		if !ok {
			redirectWithQuery(w, r, "/settings", map[string]string{"tab": "playback", "error": "Invalid skip mode."})
			return
		}
		h.cfg.SkipMode = skipMode
		applyLegacySkipBooleans(h.cfg)
	}
	h.cfg.AutoplayNext = r.FormValue("autoplay_next") == "on"
	h.cfg.SubtitlesEnabledByDefault = r.FormValue("subtitles_enabled_by_default") == "on"
	if v, err := strconv.Atoi(r.FormValue("watch_save_interval_sec")); err == nil && v >= 5 {
		h.cfg.WatchSaveIntervalSec = v
	}
	if theme := r.FormValue("player_theme"); theme != "" {
		h.cfg.PlayerTheme = theme
	}
	h.cfg.HideBlackedOut = r.FormValue("hide_blacked_out") == "on"

	if err := h.cfg.Save(h.cfg.DataDir); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	redirectWithQuery(w, r, "/settings", map[string]string{"tab": "playback", "message": "Playback settings saved."})
}

func normalizeTimeFormat(v string) string {
	if strings.TrimSpace(strings.ToLower(v)) == "24h" {
		return "24h"
	}
	return "12h"
}

func (h *Handler) SaveAdvancedSettings(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	if portValue := r.FormValue("port"); portValue != "" {
		if port, err := strconv.Atoi(portValue); err == nil && port > 0 {
			h.cfg.Port = port
		}
	}
	if ffmpegPath := r.FormValue("ffmpeg_path"); ffmpegPath != "" {
		h.cfg.FFmpegPath = ffmpegPath
	}
	if encoder := r.FormValue("ffmpeg_encoder"); encoder != "" {
		h.cfg.FFmpegEncoder = encoder
	}
	h.cfg.ProtectKey = r.FormValue("protect_key")
	h.cfg.LinkType = normalizeLinkType(r.FormValue("link_type"))
	h.cfg.ScanMode = r.FormValue("scan_mode") == "on"
	h.cfg.Debug = r.FormValue("debug") == "on"
	if v, err := strconv.Atoi(r.FormValue("gamechanger_delay")); err == nil && v >= 0 {
		h.cfg.GamechangerDelay = (v / 10) * 10
	}

	if err := h.cfg.Save(h.cfg.DataDir); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	redirectWithQuery(w, r, "/settings", map[string]string{"tab": "advanced", "message": "Advanced settings saved."})
}

func (h *Handler) QuickPlaybackSetting(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	value := strings.TrimSpace(r.FormValue("value"))
	on := value == "on"
	switch name {
	case "auto_skip_ads":
		h.cfg.AutoSkipAds = on
	case "auto_skip_breaks":
		h.cfg.AutoSkipBreaks = on
	case "skip_mode":
		skipMode, ok := normalizeSkipMode(value)
		if !ok {
			http.Error(w, "invalid skip mode", http.StatusBadRequest)
			return
		}
		h.cfg.SkipMode = skipMode
		applyLegacySkipBooleans(h.cfg)
	case "pad_duration":
		h.cfg.PadDuration = on
	default:
		http.Error(w, "unknown setting", http.StatusBadRequest)
		return
	}
	if err := h.cfg.Save(h.cfg.DataDir); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func applyLegacySkipBooleans(cfg *config.Config) {
	switch strings.ToLower(strings.TrimSpace(cfg.SkipMode)) {
	case "commercials":
		cfg.AutoSkipAds = true
		cfg.AutoSkipBreaks = false
		cfg.SkipPrePost = true
	case "breaks", "idle time", "pitches":
		cfg.AutoSkipAds = true
		cfg.AutoSkipBreaks = true
		cfg.SkipPrePost = true
	default:
		cfg.AutoSkipAds = false
		cfg.AutoSkipBreaks = false
		cfg.SkipPrePost = false
	}
}

func (h *Handler) ToggleSpoiler(w http.ResponseWriter, r *http.Request) {
	h.cfg.SpoilerMode = !h.cfg.SpoilerMode
	if err := h.cfg.Save(h.cfg.DataDir); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	redirectBackOr(w, r, "/")
}

func (h *Handler) ToggleVPNKillSwitch(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	enabled := r.FormValue("enabled")
	h.cfg.VPNKillSwitch = enabled == "on" || enabled == "true" || enabled == "1"
	if err := h.cfg.Save(h.cfg.DataDir); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "message": "VPN settings saved."})
}

func (h *Handler) CacheStatusPartial(w http.ResponseWriter, r *http.Request) {
	renderPartial(w, "cache-status", cacheEntries(h))
}
