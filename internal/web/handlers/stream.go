package handlers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/bitsandben/homeplate/internal/stream"
	vpnpkg "github.com/bitsandben/homeplate/internal/vpn"
	"github.com/go-chi/chi/v5"
)

const waitingEnsureTimeout = 12 * time.Second

type playbackRequest struct {
	GamePk     int
	GamePkStr  string
	Feed       string
	MediaID    string
	Quality    string
	AudioTrack string
	ForceVOD   bool
	Pad        bool
}

type ResolvedPlayback struct {
	GamePk     int
	GamePkStr  string
	Feed       string
	MediaID    string
	Quality    string
	AudioTrack string
	URL        string
	CDNToken   string
}

const transitionReadinessCheckInterval = 30 * time.Second

type transitionProbeState struct {
	nextCheck  time.Time
	resolved   *ResolvedPlayback
	useWaiting bool
	errMessage string
}

func (h *Handler) MasterPlaylist(w http.ResponseWriter, r *http.Request) {
	if !h.ensureVPNReady(w) {
		return
	}

	req, err := h.parsePlaybackRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	resolved, err := h.resolveLivePlayback(r.Context(), req.GamePk, req.Feed, req.MediaID, req.Quality, req.AudioTrack)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	resolved.GamePkStr = req.GamePkStr
	if req.Pad {
		resolved.GamePk = req.GamePk
	}

	h.serveResolvedMasterPlaylist(w, r, resolved, req.Pad, req.ForceVOD)
}

func (h *Handler) TransitionPlaylist(w http.ResponseWriter, r *http.Request) {
	if !h.ensureVPNReady(w) {
		return
	}

	req, err := h.parsePlaybackRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	h.writePlaylist(w, buildTransitionMasterPlaylist(h.transitionVariantURL(h.baseURL(r), req)))
}

func (h *Handler) TransitionVariantPlaylist(w http.ResponseWriter, r *http.Request) {
	if !h.ensureVPNReady(w) {
		return
	}

	req, err := h.parsePlaybackRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	cacheKey := transitionPlaybackCacheKey(req)
	waitingKey := stream.BuildWaitingStreamKey(req.GamePk, req.Feed)
	resolved, useWaiting, errMessage := h.resolveTransitionPlayback(r.Context(), req)
	if resolved != nil {
		resolved.GamePkStr = req.GamePkStr
		if err := h.serveResolvedVariantPlaylist(w, r, resolved, req.Pad, req.ForceVOD); err == nil {
			if h.waitingStreams != nil {
				h.waitingStreams.Stop(waitingKey)
			}
			return
		} else if h.shouldUseWaitingStream(r.Context(), req, err) {
			h.cacheTransitionProbeState(cacheKey, transitionProbeState{
				nextCheck:  time.Now().Add(transitionReadinessCheckInterval),
				useWaiting: true,
				errMessage: err.Error(),
			})
			h.serveWaitingVariantPlaylist(w, r, req)
			return
		} else {
			h.cacheTransitionProbeState(cacheKey, transitionProbeState{
				nextCheck:  time.Now().Add(transitionReadinessCheckInterval),
				errMessage: err.Error(),
			})
			writeError(w, http.StatusBadGateway, transitionStreamClientMessage(err.Error()))
			return
		}
	}
	if !useWaiting {
		writeError(w, http.StatusBadGateway, transitionStreamClientMessage(errMessage))
		return
	}

	h.serveWaitingVariantPlaylist(w, r, req)
}

func (h *Handler) resolveTransitionPlayback(ctx context.Context, req playbackRequest) (*ResolvedPlayback, bool, string) {
	cacheKey := transitionPlaybackCacheKey(req)
	now := time.Now()

	h.transitionProbeMu.Lock()
	state, ok := h.transitionProbeCache[cacheKey]
	h.transitionProbeMu.Unlock()

	if ok && now.Before(state.nextCheck) {
		if state.resolved != nil {
			return cloneResolvedPlayback(state.resolved), false, ""
		}
		if state.useWaiting {
			return nil, true, ""
		}
		if state.errMessage != "" {
			return nil, false, state.errMessage
		}
		return nil, false, "stream playback could not be resolved"
	}

	resolved, err := h.resolveLivePlayback(ctx, req.GamePk, req.Feed, req.MediaID, req.Quality, req.AudioTrack)
	if err == nil {
		h.cacheTransitionProbeState(cacheKey, transitionProbeState{
			nextCheck: now.Add(transitionReadinessCheckInterval),
			resolved:  cloneResolvedPlayback(resolved),
		})
		return resolved, false, ""
	}

	useWaiting := h.shouldUseWaitingStream(ctx, req, err)
	h.cacheTransitionProbeState(cacheKey, transitionProbeState{
		nextCheck:  now.Add(transitionReadinessCheckInterval),
		useWaiting: useWaiting,
		errMessage: err.Error(),
	})
	if useWaiting {
		return nil, true, ""
	}

	return nil, false, err.Error()
}

func (h *Handler) cacheTransitionProbeState(cacheKey string, state transitionProbeState) {
	h.transitionProbeMu.Lock()
	h.transitionProbeCache[cacheKey] = state
	h.transitionProbeMu.Unlock()
}

func transitionPlaybackCacheKey(req playbackRequest) string {
	return fmt.Sprintf("%d|%s|%s|%s|%s", req.GamePk, normalizeFeed(req.Feed), strings.TrimSpace(req.MediaID), normalizeQuality(req.Quality), strings.TrimSpace(req.AudioTrack))
}

func cloneResolvedPlayback(resolved *ResolvedPlayback) *ResolvedPlayback {
	if resolved == nil {
		return nil
	}
	copy := *resolved
	return &copy
}

func (h *Handler) serveWaitingVariantPlaylist(w http.ResponseWriter, r *http.Request, req playbackRequest) {
	if h.waitingStreams == nil {
		writeError(w, http.StatusServiceUnavailable, "preview waiting stream unavailable")
		return
	}

	key := stream.BuildWaitingStreamKey(req.GamePk, req.Feed)
	ensureCtx, cancelEnsure := context.WithTimeout(context.Background(), waitingEnsureTimeout)
	defer cancelEnsure()
	_, waitingErr := h.waitingStreams.EnsureWithOptions(ensureCtx, key, h.waitingStreamOptions(r.Context(), req))
	if waitingErr != nil {
		log.Printf("waiting stream unavailable for key %q: %v", key, waitingErr)
		writeError(w, http.StatusServiceUnavailable, waitingStreamClientMessage(waitingErr, h.cfg.FFmpegPath))
		return
	}

	playlistPath, waitingErr := h.waitingStreams.PlaylistPath(key)
	if waitingErr != nil {
		log.Printf("waiting playlist path rejected for key %q: %v", key, waitingErr)
		writeError(w, http.StatusServiceUnavailable, "preview waiting playlist unavailable")
		return
	}

	body, waitingErr := os.ReadFile(playlistPath)
	if waitingErr != nil {
		log.Printf("waiting playlist unreadable for key %q: %v", key, waitingErr)
		writeError(w, http.StatusServiceUnavailable, "preview waiting playlist unavailable")
		return
	}

	h.writePlaylist(w, rewriteWaitingPlaylist(string(body), h.baseURL(r), key))
}

func waitingStreamClientMessage(err error, configuredFFmpegPath string) string {
	switch {
	case errors.Is(err, stream.ErrWaitingAssetUnavailable):
		return "preview waiting stream unavailable: waiting asset (waiting_for_stream.jpg) is missing or unreadable."
	case errors.Is(err, stream.ErrWaitingFFmpegUnavailable):
		if strings.TrimSpace(configuredFFmpegPath) != "" {
			return fmt.Sprintf("preview waiting stream unavailable: ffmpeg could not be started using %s. Fix FFmpegPath and restart Homeplate.", ffmpegPathContext(configuredFFmpegPath))
		}
		return "preview waiting stream unavailable: ffmpeg is not available on PATH. Install ffmpeg or set FFmpegPath, then restart Homeplate."
	case errors.Is(err, stream.ErrWaitingFFmpegStartFailed):
		return "preview waiting stream unavailable: ffmpeg failed to start. Verify FFmpegPath and ffmpeg permissions, then retry."
	case errors.Is(err, stream.ErrWaitingPlaylistUnavailable):
		return "preview waiting stream unavailable: waiting playlist is still starting. Retry in a few seconds."
	case errors.Is(err, context.DeadlineExceeded):
		return "preview waiting stream unavailable: startup timed out. Retry in a few seconds."
	case errors.Is(err, context.Canceled):
		return "preview waiting stream request canceled"
	default:
		return "preview waiting stream unavailable"
	}
}

func ffmpegPathContext(configuredFFmpegPath string) string {
	value := strings.TrimSpace(configuredFFmpegPath)
	if value == "" {
		return "the configured FFmpegPath"
	}
	if strings.ContainsAny(value, `/\\`) {
		return "the configured FFmpegPath setting"
	}
	return fmt.Sprintf(`configured FFmpegPath %q`, value)
}

func transitionStreamClientMessage(errMessage string) string {
	msg := strings.TrimSpace(errMessage)
	if msg == "" {
		return "stream unavailable"
	}

	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "not authenticated"):
		return "stream unavailable: MLB authentication required. Reconnect credentials and try again."
	case strings.Contains(lower, "no matching media found"), strings.Contains(lower, "no stream url"):
		return "stream unavailable: this feed is not ready yet. Try a different feed or retry shortly."
	default:
		return "stream unavailable: unable to resolve a playable feed right now."
	}
}

func (h *Handler) WaitingPlaylist(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(chi.URLParam(r, "key"))
	if key == "" || h.waitingStreams == nil {
		http.NotFound(w, r)
		return
	}

	playlistPath, err := h.waitingStreams.PlaylistPath(key)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	body, err := os.ReadFile(playlistPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	h.writePlaylist(w, rewriteWaitingPlaylist(string(body), h.baseURL(r), key))
}

func (h *Handler) WaitingSegment(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(chi.URLParam(r, "key"))
	name := strings.TrimSpace(chi.URLParam(r, "segment"))
	if key == "" || name == "" || h.waitingStreams == nil {
		http.NotFound(w, r)
		return
	}

	segmentPath, err := h.waitingStreams.SegmentPath(key, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(segmentPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "video/mp2t")
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

func (h *Handler) parsePlaybackRequest(r *http.Request) (playbackRequest, error) {
	gamePkStr := r.URL.Query().Get("game_pk")
	if gamePkStr == "" {
		return playbackRequest{}, fmt.Errorf("game_pk required")
	}
	gamePk := 0
	for _, c := range gamePkStr {
		if c < '0' || c > '9' {
			return playbackRequest{}, fmt.Errorf("game_pk must be numeric")
		}
		gamePk = gamePk*10 + int(c-'0')
	}

	quality := normalizeQuality(r.URL.Query().Get("quality"))
	if r.URL.Query().Get("quality") == "" {
		quality = normalizeQuality(h.cfg.DefaultQuality)
	}
	audioTrack := strings.TrimSpace(r.URL.Query().Get("audio_track"))
	if audioTrack == "" {
		audioTrack = strings.TrimSpace(h.cfg.DefaultAudioTrack)
	}
	if audioTrack == "" {
		audioTrack = "English"
	}

	return playbackRequest{
		GamePk:     gamePk,
		GamePkStr:  gamePkStr,
		Feed:       normalizeFeed(r.URL.Query().Get("feed")),
		MediaID:    r.URL.Query().Get("media_id"),
		Quality:    quality,
		AudioTrack: audioTrack,
		ForceVOD:   h.forceVODEnabled(r),
		Pad:        r.URL.Query().Get("pad") == "on" || h.cfg.PadDuration,
	}, nil
}

func (h *Handler) resolveLivePlayback(ctx context.Context, gamePk int, feed, mediaID, quality, audioTrack string) (*ResolvedPlayback, error) {
	su, err := h.mlb.GetStreamURL(ctx, gamePk, feed, mediaID)
	if err != nil {
		return nil, err
	}

	return &ResolvedPlayback{
		GamePk:     gamePk,
		Feed:       normalizeFeed(su.FeedType),
		MediaID:    su.MediaID,
		Quality:    normalizeQuality(quality),
		AudioTrack: audioTrack,
		URL:        su.URL,
		CDNToken:   su.CDNToken,
	}, nil
}

func (h *Handler) serveResolvedMasterPlaylist(w http.ResponseWriter, r *http.Request, resolved *ResolvedPlayback, pad, forceVOD bool) {
	if resolved == nil {
		writeError(w, http.StatusBadGateway, "stream playback could not be resolved")
		return
	}

	body, err := stream.ProxyPlaylist(r, resolved.URL, resolved.CDNToken, h.mlb)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if resolved.Quality != "auto" {
		body = stream.FilterMasterPlaylist(body, resolved.Quality)
	}
	if resolved.AudioTrack != "" && !strings.EqualFold(resolved.AudioTrack, "English") {
		body = stream.FilterAudioTrack(body, resolved.AudioTrack)
	}

	baseURL := h.baseURL(r)
	params := url.Values{}
	params.Set("game_pk", resolved.GamePkStr)
	params.Set("feed", resolved.Feed)
	params.Set("media_id", resolved.MediaID)
	params.Set("cdn_token", resolved.CDNToken)
	if resolved.AudioTrack != "" {
		params.Set("audio_track", resolved.AudioTrack)
	}
	encoded := params.Encode()
	if pad {
		encoded += fmt.Sprintf("&pad=%d", stream.RandomPadCount())
	}
	if forceVOD {
		encoded += "&force_vod=on"
	}
	rewritten := stream.RewriteMasterPlaylist(body, baseURL, resolved.URL, encoded)

	h.writePlaylist(w, rewritten)
}

func (h *Handler) serveResolvedVariantPlaylist(w http.ResponseWriter, r *http.Request, resolved *ResolvedPlayback, pad, forceVOD bool) error {
	if resolved == nil {
		return fmt.Errorf("stream playback could not be resolved")
	}

	masterBody, err := stream.ProxyPlaylist(r, resolved.URL, resolved.CDNToken, h.mlb)
	if err != nil {
		return err
	}
	if resolved.Quality != "auto" {
		masterBody = stream.FilterMasterPlaylist(masterBody, resolved.Quality)
	}

	variantURL, err := firstPlaylistURL(masterBody, resolved.URL)
	if err != nil {
		return err
	}

	variantBody, err := stream.ProxyPlaylist(r, variantURL, resolved.CDNToken, h.mlb)
	if err != nil {
		return err
	}

	rewritten := stream.RewriteVariantPlaylist(variantBody, h.baseURL(r), variantURL, resolved.CDNToken)
	if pad {
		rewritten = stream.PadVariantPlaylist(rewritten, stream.RandomPadCount())
	}
	if forceVOD {
		rewritten = stream.InjectVODHeaders(rewritten)
	}

	h.writePlaylist(w, rewritten)
	return nil
}

func (h *Handler) writePlaylist(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func (h *Handler) transitionVariantURL(baseURL string, req playbackRequest) string {
	params := url.Values{}
	params.Set("game_pk", req.GamePkStr)
	if req.Feed != "" {
		params.Set("feed", req.Feed)
	}
	if req.MediaID != "" {
		params.Set("media_id", req.MediaID)
	}
	if req.Quality != "" {
		params.Set("quality", req.Quality)
	}
	if req.AudioTrack != "" {
		params.Set("audio_track", req.AudioTrack)
	}
	if req.ForceVOD {
		params.Set("force_vod", "on")
	}
	if req.Pad {
		params.Set("pad", "on")
	}
	return baseURL + "/transition_media.m3u8?" + params.Encode()
}

func buildTransitionMasterPlaylist(variantURL string) string {
	return strings.Join([]string{
		"#EXTM3U",
		"#EXT-X-VERSION:6",
		"#EXT-X-INDEPENDENT-SEGMENTS",
		"#EXT-X-STREAM-INF:BANDWIDTH=4000000,AVERAGE-BANDWIDTH=3000000,RESOLUTION=1280x720,CODECS=\"avc1.64001f,mp4a.40.2\"",
		variantURL,
		"",
	}, "\n")
}

func firstPlaylistURL(body, masterURL string) (string, error) {
	base, err := url.Parse(masterURL)
	if err != nil {
		return "", fmt.Errorf("parse master playlist URL: %w", err)
	}

	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		ref, err := url.Parse(trimmed)
		if err != nil {
			return "", fmt.Errorf("parse variant playlist URL: %w", err)
		}
		return base.ResolveReference(ref).String(), nil
	}

	return "", fmt.Errorf("no variant playlist found in master playlist")
}

func rewriteWaitingPlaylist(body, baseURL, key string) string {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			if strings.HasPrefix(trimmed, "#EXT-X-MAP:") || strings.Contains(trimmed, "URI=") {
				lines[i] = rewriteWaitingDirective(line, baseURL, key)
			}
			continue
		}
		lines[i] = waitingSegmentURL(baseURL, key, trimmed)
	}
	return strings.Join(lines, "\n")
}

func rewriteWaitingDirective(line, baseURL, key string) string {
	rewritten := line
	for {
		start := strings.Index(rewritten, `URI="`)
		if start == -1 {
			return rewritten
		}
		valueStart := start + len(`URI="`)
		valueEnd := strings.Index(rewritten[valueStart:], `"`)
		if valueEnd == -1 {
			return rewritten
		}
		valueEnd += valueStart
		assetName := strings.TrimSpace(rewritten[valueStart:valueEnd])
		rewritten = rewritten[:valueStart] + waitingSegmentURL(baseURL, key, assetName) + rewritten[valueEnd:]
	}
}

func waitingSegmentURL(baseURL, key, name string) string {
	return baseURL + "/internal/waiting/" + url.PathEscape(key) + "/segments/" + url.PathEscape(strings.TrimSpace(name))
}

func (h *Handler) waitingStreamOptions(ctx context.Context, req playbackRequest) stream.WaitingStreamOptions {
	width, height := waitingStreamResolution(req.Quality)
	countdown := 300

	game, err := h.mlb.GetGame(ctx, req.GamePk)
	if err == nil && game != nil {
		seconds := int(time.Until(game.GameDate).Seconds())
		if seconds > 0 {
			countdown = seconds
		}
	}

	return stream.WaitingStreamOptions{
		Width:            width,
		Height:           height,
		CountdownSeconds: countdown,
	}
}

func waitingStreamResolution(quality string) (int, int) {
	switch strings.ToLower(strings.TrimSpace(quality)) {
	case "1080p60", "1080p":
		return 1920, 1080
	case "best":
		return 1920, 1080
	case "720p60", "720p", "auto", "adaptive", "":
		return 1280, 720
	case "540p":
		return 960, 540
	case "504p":
		return 896, 504
	case "360p":
		return 640, 360
	case "288p":
		return 512, 288
	case "216p":
		return 384, 216
	case "180p":
		return 320, 180
	default:
		return 1280, 720
	}
}

func (h *Handler) shouldUseWaitingStream(ctx context.Context, req playbackRequest, resolveErr error) bool {
	_ = ctx
	_ = req

	if resolveErr == nil || h.waitingStreams == nil {
		return false
	}

	lower := strings.ToLower(strings.TrimSpace(resolveErr.Error()))
	if lower == "" {
		return false
	}
	if strings.Contains(lower, "not authenticated") {
		return false
	}

	return true
}

func (h *Handler) VariantPlaylist(w http.ResponseWriter, r *http.Request) {
	if !h.ensureVPNReady(w) {
		return
	}

	encoded := r.URL.Query().Get("u")
	if encoded == "" {
		writeError(w, http.StatusBadRequest, "u parameter required")
		return
	}
	upstreamURL, err := stream.DecodeSegmentURL(encoded)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid u parameter")
		return
	}

	cdnToken := r.URL.Query().Get("cdn_token")

	body, err := stream.ProxyPlaylist(r, upstreamURL, cdnToken, h.mlb)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	baseURL := h.baseURL(r)
	rewritten := stream.RewriteVariantPlaylist(body, baseURL, upstreamURL, cdnToken)

	if padStr := r.URL.Query().Get("pad"); padStr != "" {
		padCount := 0
		fmt.Sscanf(padStr, "%d", &padCount)
		rewritten = stream.PadVariantPlaylist(rewritten, padCount)
	}
	if h.forceVODEnabled(r) {
		rewritten = stream.InjectVODHeaders(rewritten)
	}

	h.writePlaylist(w, rewritten)
}

func (h *Handler) Key(w http.ResponseWriter, r *http.Request) {
	if !h.ensureVPNReady(w) {
		return
	}

	encoded := r.URL.Query().Get("u")
	if encoded == "" {
		writeError(w, http.StatusBadRequest, "u parameter required")
		return
	}
	upstreamURL, err := stream.DecodeSegmentURL(encoded)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid u parameter")
		return
	}

	cdnToken := r.URL.Query().Get("cdn_token")
	if err := stream.ProxyKey(w, r, upstreamURL, cdnToken, h.mlb); err != nil {
		_ = err
	}
}

func (h *Handler) Segment(w http.ResponseWriter, r *http.Request) {
	if !h.ensureVPNReady(w) {
		return
	}

	encoded := r.URL.Query().Get("u")
	if encoded == "" {
		writeError(w, http.StatusBadRequest, "u parameter required")
		return
	}
	upstreamURL, err := stream.DecodeSegmentURL(encoded)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid u parameter")
		return
	}

	cdnToken := r.URL.Query().Get("cdn_token")
	if err := stream.ProxySegment(w, r, upstreamURL, cdnToken, h.mlb); err != nil {
		_ = err
	}
}

func (h *Handler) baseURL(r *http.Request) string {
	scheme := "http"
	if forwarded := r.Header.Get("X-Forwarded-Proto"); forwarded != "" {
		scheme = forwarded
	} else if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if forwardedHost := r.Header.Get("X-Forwarded-Host"); forwardedHost != "" {
		host = forwardedHost
	}
	return scheme + "://" + host
}

func (h *Handler) chromecastBaseURL(r *http.Request) string {
	return castBaseURLFrom(h.baseURL(r), h.detectLocalIPv4)
}

func castBaseURLFrom(base string, localIPv4Resolver func() string) string {
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		return base
	}

	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host != "localhost" && host != "127.0.0.1" && host != "::1" {
		return base
	}

	if localIPv4Resolver == nil {
		return base
	}
	ip := strings.TrimSpace(localIPv4Resolver())
	if ip == "" {
		return base
	}

	if port := parsed.Port(); port != "" {
		parsed.Host = net.JoinHostPort(ip, port)
	} else {
		parsed.Host = ip
	}

	return parsed.Scheme + "://" + parsed.Host
}

func (h *Handler) detectLocalIPv4() string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return ""
	}

	fallback := ""
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch value := addr.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			default:
				continue
			}

			ip4 := ip.To4()
			if ip4 == nil {
				continue
			}

			candidate := ip4.String()
			if ip4.IsPrivate() {
				return candidate
			}
			if fallback == "" {
				fallback = candidate
			}
		}
	}

	return fallback
}

func (h *Handler) ensureVPNReady(w http.ResponseWriter) bool {
	if !h.cfg.VPNKillSwitch {
		return true
	}
	if h.vpnMgr.StatusValue() == vpnpkg.StatusConnected {
		return true
	}
	writeError(w, http.StatusServiceUnavailable, "VPN kill switch is enabled and the VPN is not connected")
	return false
}
