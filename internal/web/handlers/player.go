package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bitsandben/homeplate/internal/mlb"
	"github.com/bitsandben/homeplate/internal/stream"
)

func (h *Handler) Player(w http.ResponseWriter, r *http.Request) {
	gamePk := parseIntParam(r.URL.Query().Get("game_pk"))
	if gamePk <= 0 {
		http.Redirect(w, r, "/", http.StatusTemporaryRedirect)
		return
	}

	feed := normalizeFeed(r.URL.Query().Get("feed"))
	if r.URL.Query().Get("feed") == "" {
		feed = normalizeFeed(h.cfg.DefaultBroadcast)
	}
	quality := normalizeQuality(r.URL.Query().Get("quality"))
	if r.URL.Query().Get("quality") == "" {
		quality = normalizeQuality(h.cfg.DefaultQuality)
	}
	mediaID := r.URL.Query().Get("media_id")
	audioTrack := r.URL.Query().Get("audio_track")
	if audioTrack == "" {
		audioTrack = h.cfg.DefaultAudioTrack
	}
	if audioTrack == "" {
		audioTrack = "English"
	}
	audioTracks, selectedAudioTrack := h.resolvePlayerAudioTracks(r, gamePk, feed, mediaID, quality, audioTrack)
	audioTrack = selectedAudioTrack
	forceVOD := h.forceVODEnabled(r)

	params := buildPlaybackParams(gamePk, feed, mediaID, quality)
	if audioTrack != "" {
		params.Set("audio_track", audioTrack)
	}
	if forceVOD {
		params.Set("force_vod", "on")
	}
	meta := h.loadPlaybackMeta(r.Context(), gamePk, feed)
	streamPath := "/master.m3u8"
	if meta.IsPreview {
		streamPath = "/transition.m3u8"
	}
	showTransitionNotice := shouldShowTransitionNotice(meta, time.Now())
	streamURL := streamPath + "?" + params.Encode()
	chromecastBaseURL := h.chromecastBaseURL(r)
	chromecastURL := buildChromecastHandoffURL(meta.Title, chromecastBaseURL+streamURL)

	linkType := normalizeLinkType(h.cfg.LinkType)
	if linkType == "stream" {
		http.Redirect(w, r, streamURL, http.StatusTemporaryRedirect)
		return
	}

	skipMode := "commercials"
	if normalizedSkipMode, ok := normalizeSkipMode(h.cfg.SkipMode); ok {
		skipMode = normalizedSkipMode
	}

	gamePkStr := fmt.Sprintf("%d", gamePk)
	page := buildPageData(h.liveDate(), mlb.SportMLB, h.cfg.SpoilerMode, "/player", false, h.liveDate())
	page.Data = PlayerData{
		Title:                meta.Title,
		GamePk:               gamePk,
		IsLive:               meta.IsLive,
		IsPreview:            meta.IsPreview,
		IsStreamReady:        meta.IsStreamReady,
		UseTransitionStream:  meta.IsPreview,
		ShowTransitionNotice: showTransitionNotice,
		FormattedStart:       meta.FormattedStart,
		TimezoneLabel:        meta.TimezoneLabel,
		TimeFormat:           meta.TimeFormat,
		ScheduledStartISO:    meta.ScheduledStartISO,
		Feed:                 feed,
		Channel:              meta.Channel,
		FeedOptions:          meta.FeedOptions,
		AudioTracks:          audioTracks,
		CurrentAudio:         audioTrack,
		ForceVOD:             forceVOD,
		AutoAdvance:          r.URL.Query().Get("auto_advance") == "true",
		StreamURL:            streamURL,
		ChromecastURL:        chromecastURL,
		ChromecastBaseURL:    chromecastBaseURL,
		ChromecastLaunchMode: normalizeChromecastLaunchMode(h.cfg.ChromecastLaunchMode),
		ComskipURL:           "/comskip.edl?game_pk=" + gamePkStr,
		HighlightsURL:        "/highlights-page?game_pk=" + gamePkStr,
		NeedsLogin:           !h.mlb.IsLoggedIn(),
		SpoilerMode:          h.cfg.SpoilerMode,
		CurrentTheme:         h.cfg.PlayerTheme,
		AutoSkipAds:          h.cfg.AutoSkipAds,
		AutoSkipBreaks:       h.cfg.AutoSkipBreaks,
		SkipMode:             skipMode,
		SkipPrePost:          h.cfg.SkipPrePost,
		PadDuration:          h.cfg.PadDuration,
		SubtitlesDefaultOn:   h.cfg.SubtitlesEnabledByDefault,
		WatchSaveIntervalMs: func() int {
			if h.cfg.WatchSaveIntervalSec > 0 {
				return h.cfg.WatchSaveIntervalSec * 1000
			}
			return 15000
		}(),
		LinkType:       linkType,
		CurrentQuality: quality,
	}
	render(w, "player", page)
}

func shouldShowTransitionNotice(meta playbackMeta, now time.Time) bool {
	if !meta.IsPreview {
		return false
	}

	startISO := strings.TrimSpace(meta.ScheduledStartISO)
	if startISO == "" {
		return true
	}

	startTime, err := time.Parse(time.RFC3339, startISO)
	if err != nil {
		return true
	}

	return startTime.Sub(now) > 30*time.Minute
}

func (h *Handler) resolvePlayerAudioTracks(r *http.Request, gamePk int, feed, mediaID, quality, preferred string) ([]stream.AudioTrack, string) {
	resolved, err := h.resolveLivePlayback(r.Context(), gamePk, feed, mediaID, quality, preferred)
	if err != nil {
		return chooseAudioTracks(nil, preferred)
	}

	masterBody, err := stream.ProxyPlaylist(r, resolved.URL, resolved.CDNToken, h.mlb)
	if err != nil {
		return chooseAudioTracks(nil, preferred)
	}

	return chooseAudioTracks(stream.ParseAudioTracks(masterBody), preferred)
}

func chooseAudioTracks(available []stream.AudioTrack, preferred string) ([]stream.AudioTrack, string) {
	if len(available) == 0 {
		fallback := []stream.AudioTrack{{Name: "English", Default: true}, {Name: "none"}}
		if strings.EqualFold(strings.TrimSpace(preferred), "none") {
			return fallback, "none"
		}
		return fallback, "English"
	}

	tracks := make([]stream.AudioTrack, 0, len(available)+1)
	seen := map[string]bool{}
	hasNone := false
	for _, t := range available {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		if key == "none" {
			hasNone = true
		}
		tracks = append(tracks, stream.AudioTrack{Name: name, Language: t.Language, Default: t.Default})
	}

	if len(tracks) == 0 {
		tracks = append(tracks, stream.AudioTrack{Name: "English", Default: true})
	}
	if !hasNone {
		tracks = append(tracks, stream.AudioTrack{Name: "none"})
	}

	preferred = strings.TrimSpace(preferred)
	if preferred != "" {
		for _, t := range tracks {
			if strings.EqualFold(t.Name, preferred) {
				return tracks, t.Name
			}
		}
	}

	for _, t := range tracks {
		if t.Default {
			return tracks, t.Name
		}
	}

	return tracks, tracks[0].Name
}
