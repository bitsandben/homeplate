package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bitsandben/homeplate/internal/comskip"
	"github.com/bitsandben/homeplate/internal/mlb"
	"github.com/bitsandben/homeplate/internal/stream"
)

func (h *Handler) ComskipMarkers(w http.ResponseWriter, r *http.Request) {
	gamePk, err := parseRequiredGamePk(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	markers, err := h.resolveSkipMarkers(r, gamePk)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	payload := make([]map[string]any, 0, len(markers))
	for _, marker := range markers {
		payload = append(payload, map[string]any{
			"start": marker.StartSec,
			"end":   marker.EndSec,
			"type":  marker.Type,
		})
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *Handler) Subtitle(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotImplemented, "subtitle proxy not implemented")
}

func (h *Handler) Download(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotImplemented, "download pipeline not implemented")
}

func (h *Handler) KodiStrm(w http.ResponseWriter, r *http.Request) {
	gamePk := parseIntParam(r.URL.Query().Get("game_pk"))
	if gamePk <= 0 {
		writeError(w, http.StatusBadRequest, "game_pk required")
		return
	}

	feed := normalizeFeed(r.URL.Query().Get("feed"))
	if r.URL.Query().Get("feed") == "" {
		feed = normalizeFeed(h.cfg.DefaultBroadcast)
	}
	quality := ""
	if rawQuality := r.URL.Query().Get("quality"); rawQuality != "" {
		quality = normalizeQuality(rawQuality)
	}
	mediaID := r.URL.Query().Get("media_id")
	values := buildPlaybackParams(gamePk, feed, mediaID, quality)

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(h.baseURL(r) + "/master.m3u8?" + values.Encode()))
}

func (h *Handler) Chromecast(w http.ResponseWriter, r *http.Request) {
	base := h.baseURL(r)
	videoURL := strings.TrimSpace(r.URL.Query().Get("src"))
	feed := normalizeFeed(r.URL.Query().Get("feed"))
	if r.URL.Query().Get("feed") == "" {
		feed = normalizeFeed(h.cfg.DefaultBroadcast)
	}

	title := "Homeplate stream"
	if videoURL == "" {
		gamePk := parseIntParam(r.URL.Query().Get("game_pk"))
		if gamePk <= 0 {
			http.Redirect(w, r, "/", http.StatusTemporaryRedirect)
			return
		}

		if !h.mlb.IsLoggedIn() {
			http.Redirect(w, r, "/settings?tab=credentials", http.StatusTemporaryRedirect)
			return
		}

		quality := ""
		if rawQuality := r.URL.Query().Get("quality"); rawQuality != "" {
			quality = normalizeQuality(rawQuality)
		}
		mediaID := r.URL.Query().Get("media_id")
		meta := h.loadPlaybackMeta(r.Context(), gamePk, feed)
		if meta.Title != "" {
			title = meta.Title
		}

		path := "/master.m3u8"
		params := buildPlaybackParams(gamePk, feed, mediaID, quality)
		if meta.IsPreview {
			path = "/transition.m3u8"
		}
		videoURL = base + path + "?" + params.Encode()
	} else if parsed, err := url.Parse(videoURL); err == nil && !parsed.IsAbs() {
		videoURL = base + videoURL
	} else if err != nil {
		writeError(w, http.StatusBadRequest, "invalid stream URL")
		return
	}

	handoff := "https://chromecast.link#title=" + url.QueryEscape(title) + "&content=" + url.QueryEscape(videoURL)
	http.Redirect(w, r, handoff, http.StatusTemporaryRedirect)
}

func streamStatusMessage(err error) string {
	if err == nil {
		return ""
	}

	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		return "Homeplate could not resolve the requested stream."
	}

	lower := strings.ToLower(msg)
	switch {
	case errors.Is(err, context.Canceled):
		return "The stream request was canceled before Homeplate finished resolving it."
	case strings.Contains(lower, "not authenticated"):
		return "MLB.TV authentication is required before Homeplate can prepare this cast stream."
	case strings.Contains(lower, "no matching media found"):
		return "The selected feed is not available for streaming right now. Try another feed from the dashboard."
	case strings.Contains(lower, "no stream url") || strings.Contains(lower, "stream error"):
		return "MLB.TV did not return a playable stream for this request."
	default:
		return msg
	}
}

func (h *Handler) ComskipEDL(w http.ResponseWriter, r *http.Request) {
	gamePk, err := parseRequiredGamePk(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	markers, err := h.resolveSkipMarkers(r, gamePk)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(comskip.GenerateEDL(markers)))
}

func (h *Handler) ComskipTXT(w http.ResponseWriter, r *http.Request) {
	gamePk, err := parseRequiredGamePk(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	fps, err := strconv.ParseFloat(strings.TrimSpace(r.URL.Query().Get("fps")), 64)
	if err != nil || fps <= 0 {
		writeError(w, http.StatusBadRequest, "fps required")
		return
	}
	markers, err := h.resolveSkipMarkers(r, gamePk)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(comskip.GenerateTXT(markers, fps)))
}

func (h *Handler) resolveSkipMarkers(r *http.Request, gamePk int) ([]mlb.SkipMarker, error) {
	ctx := r.Context()
	pbp, err := h.mlb.GetPlayByPlay(ctx, gamePk)
	if err != nil {
		return nil, err
	}

	gameStart := time.Now()
	gameFinal := false
	if game, err := h.mlb.GetGame(ctx, gamePk); err == nil && game != nil {
		gameStart = game.GameDate
		gameFinal = strings.EqualFold(game.Status.AbstractGameState, "Final")
	}

	skipMode := skipModeFromRequest(r, h.cfg.SkipMode)
	markers := comskip.DetectBreaks(pbp, gameStart, skipMode)
	markers = appendPrePostMarkers(markers, pbp, gameStart, gameFinal)

	return applyComskipRequestOptions(r, markers), nil
}

func appendPrePostMarkers(markers []mlb.SkipMarker, pbp *mlb.PlayByPlay, gameStart time.Time, gameFinal bool) []mlb.SkipMarker {
	if pbp == nil || len(pbp.AllPlays) == 0 {
		return markers
	}

	const minDurationSec = 5.0

	firstPlayStart := time.Time{}
	lastPlayEnd := time.Time{}
	for _, play := range pbp.AllPlays {
		if firstPlayStart.IsZero() && !play.About.StartTime.IsZero() {
			firstPlayStart = play.About.StartTime
		}
		end := play.About.EndTime
		if end.IsZero() {
			end = play.About.StartTime
		}
		if !end.IsZero() && (lastPlayEnd.IsZero() || end.After(lastPlayEnd)) {
			lastPlayEnd = end
		}
	}

	anchor := gameStart
	if anchor.IsZero() {
		anchor = firstPlayStart
	}
	if anchor.IsZero() {
		return markers
	}

	if !firstPlayStart.IsZero() && firstPlayStart.After(anchor) {
		offset := firstPlayStart.Sub(anchor).Seconds()
		if offset >= minDurationSec {
			for i := range markers {
				markers[i].StartSec += offset
				markers[i].EndSec += offset
			}
		}
	}

	toOffset := func(ts time.Time) float64 {
		offset := ts.Sub(anchor).Seconds()
		if offset < 0 {
			return 0
		}
		return offset
	}

	if !firstPlayStart.IsZero() {
		preEnd := toOffset(firstPlayStart)
		if preEnd >= minDurationSec {
			markers = append(markers, mlb.SkipMarker{StartSec: 0, EndSec: preEnd, Type: "preshow"})
		}
	}

	if gameFinal && !lastPlayEnd.IsZero() {
		postStart := toOffset(lastPlayEnd)
		postEnd := postStart + (4 * time.Hour).Seconds()
		if postEnd-postStart >= minDurationSec {
			markers = append(markers, mlb.SkipMarker{StartSec: postStart, EndSec: postEnd, Type: "postshow"})
		}
	}

	sort.Slice(markers, func(i, j int) bool {
		if markers[i].StartSec == markers[j].StartSec {
			return markers[i].EndSec < markers[j].EndSec
		}
		return markers[i].StartSec < markers[j].StartSec
	})

	return markers
}

func parseRequiredGamePk(r *http.Request) (int, error) {
	gamePk := parseIntParam(r.URL.Query().Get("game_pk"))
	if gamePk <= 0 {
		return 0, fmt.Errorf("game_pk required")
	}
	return gamePk, nil
}

func applyComskipRequestOptions(r *http.Request, markers []mlb.SkipMarker) []mlb.SkipMarker {
	if len(markers) == 0 {
		return nil
	}

	padSeconds := 0.0
	if r.URL.Query().Get("pad") == "on" {
		padSeconds = 1
	}

	skipAdjust := 0.0
	if raw := strings.TrimSpace(r.URL.Query().Get("skip_adjust")); raw != "" {
		if parsed, err := strconv.ParseFloat(raw, 64); err == nil {
			skipAdjust = parsed
		}
	}

	adjusted := make([]mlb.SkipMarker, 0, len(markers))
	for _, marker := range markers {
		start := marker.StartSec + skipAdjust - padSeconds
		end := marker.EndSec + skipAdjust + padSeconds
		if start < 0 {
			start = 0
		}
		if end < 0 {
			continue
		}
		if end < start {
			end = start
		}
		adjusted = append(adjusted, mlb.SkipMarker{StartSec: start, EndSec: end, Type: marker.Type})
	}

	return adjusted
}

func skipModeFromRequest(r *http.Request, fallback string) string {
	if skipMode, ok := normalizeSkipMode(r.URL.Query().Get("skip")); ok {
		return skipMode
	}
	if skipMode, ok := normalizeSkipMode(fallback); ok {
		return skipMode
	}
	return "commercials"
}

func normalizeSkipMode(v string) (string, bool) {
	skipMode := strings.ToLower(strings.TrimSpace(v))
	switch skipMode {
	case "off", "commercials", "breaks", "idle time", "pitches":
		return skipMode, true
	default:
		return "", false
	}
}

type streamFinderResponse struct {
	RedirectURL string `json:"redirect_url,omitempty"`
	Message     string `json:"message,omitempty"`
}

func (h *Handler) BigInningPage(w http.ResponseWriter, r *http.Request) {
	streamPath := "/gamechangerplaylist.m3u8"
	linkType := normalizeLinkType(h.cfg.LinkType)

	if linkType == "stream" {
		http.Redirect(w, r, streamPath, http.StatusTemporaryRedirect)
		return
	}

	chromecastURL := "/chromecast?src=" + url.QueryEscape(streamPath)

	page := buildPageData(h.liveDate(), mlb.SportMLB, h.cfg.SpoilerMode, "/big-inning", false, h.liveDate())
	page.Data = LinearPlayerData{
		Title:         "Big Inning",
		StreamURL:     streamPath,
		ChromecastURL: chromecastURL,
		LinkType:      linkType,
	}
	render(w, "linear-player", page)
}

func (h *Handler) StreamFinder(w http.ResponseWriter, r *http.Request) {
	autoAdvance := r.URL.Query().Get("auto_advance") == "true"
	jsonMode := r.URL.Query().Get("format") == "json"
	settings := mlb.StreamFinderSettings{
		FeedType:  normalizeFeed(h.cfg.DefaultBroadcast),
		SportID:   currentSportID(r),
		SkipFinal: true,
	}
	if h.cfg.FavoriteTeamID > 0 {
		settings.FavoriteTeamIDs = []int{h.cfg.FavoriteTeamID}
	}
	if ex := parseIntParam(r.URL.Query().Get("exclude")); ex > 0 {
		settings.ExcludeGamePks = []int{ex}
	}

	game, mediaItem, err := h.mlb.BestGame(r.Context(), settings)
	if err != nil || game == nil {
		if jsonMode && autoAdvance {
			writeJSON(w, http.StatusOK, streamFinderResponse{Message: "No more games today"})
			return
		}
		writeError(w, http.StatusNotFound, "no games available")
		return
	}

	feed := settings.FeedType
	mediaID := ""
	if mediaItem != nil {
		if mediaItem.FeedType != "" {
			feed = mediaItem.FeedType
		}
		mediaID = mediaItem.MediaID
	}

	linkType := h.cfg.LinkType
	if autoAdvance {
		linkType = "embed"
	}
	_, target, _ := buildWatchAction(game.GamePk, feed, mediaID, "", linkType)
	if autoAdvance {
		target += "&auto_advance=true"
	}
	if jsonMode {
		writeJSON(w, http.StatusOK, streamFinderResponse{RedirectURL: target})
		return
	}
	http.Redirect(w, r, target, http.StatusTemporaryRedirect)
}

func (h *Handler) GameChangerM3U8(w http.ResponseWriter, r *http.Request) {
	upstreamURL, err := h.mlb.GetGameChangerStreamURL(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	delay := h.cfg.GamechangerDelay
	if d := parseIntParam(r.URL.Query().Get("delay")); d > 0 {
		delay = d
	}
	if delay > 0 {
		delay = (delay / 10) * 10
		if parsed, err2 := url.Parse(upstreamURL); err2 == nil {
			q := parsed.Query()
			q.Set("dvr_window_length", strconv.Itoa(delay))
			parsed.RawQuery = q.Encode()
			upstreamURL = parsed.String()
		}
	}
	h.proxyLinearChannel(w, r, upstreamURL)
}

func (h *Handler) BigInning(w http.ResponseWriter, r *http.Request) {
	upstreamURL, err := h.mlb.GetBigInningStreamURL(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	h.proxyLinearChannel(w, r, upstreamURL)
}

func (h *Handler) proxyLinearChannel(w http.ResponseWriter, r *http.Request, upstreamURL string) {
	body, err := stream.ProxyPlaylist(r, upstreamURL, "", h.mlb)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	rewritten := stream.RewriteMasterPlaylist(body, h.baseURL(r), upstreamURL, "")
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	_, _ = w.Write([]byte(rewritten))
}

func (h *Handler) InningSeekOffset(w http.ResponseWriter, r *http.Request) {
	gamePk := parseIntParam(r.URL.Query().Get("game_pk"))
	if gamePk <= 0 {
		writeError(w, http.StatusBadRequest, "game_pk required")
		return
	}

	inning := parseIntParam(r.URL.Query().Get("inning"))
	if inning < 1 || inning > 12 {
		writeError(w, http.StatusBadRequest, "inning must be 1-12")
		return
	}

	half := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("half")))
	if half != "top" && half != "bottom" {
		writeError(w, http.StatusBadRequest, "half must be top or bottom")
		return
	}

	pbp, err := h.mlb.GetPlayByPlay(r.Context(), gamePk)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	gameStart := time.Now()
	game, err := h.mlb.GetGame(r.Context(), gamePk)
	if err == nil && game != nil {
		gameStart = game.GameDate
	}

	offset, ok := mlb.InningSeekOffset(pbp, gameStart, inning, half)
	if !ok {
		writeError(w, http.StatusNotFound, "inning not found in play-by-play")
		return
	}

	writeJSON(w, http.StatusOK, map[string]float64{"offset_sec": offset})
}
