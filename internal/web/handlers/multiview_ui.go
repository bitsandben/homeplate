package handlers

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bitsandben/homeplate/internal/mlb"
	"github.com/bitsandben/homeplate/internal/stream"
)

const multiviewPlaylistPath = "/multiview/playlist.m3u8"

func (h *Handler) MultiviewUI(w http.ResponseWriter, r *http.Request) {
	games, err := h.mlb.GetDayData(r.Context(), h.liveDate(), mlb.SportMLB)
	data := MultiviewUIData{
		IsRunning:   false,
		PlaylistURL: multiviewPlaylistPath,
		Message:     r.URL.Query().Get("message"),
		Error:       r.URL.Query().Get("error"),
	}
	if err != nil {
		data.Error = err.Error()
	}
	for _, game := range games {
		params := buildPlaybackParams(game.GamePk, "HOME", "", "")
		params.Set("pad", "on")
		data.Games = append(data.Games, MultiviewGameOption{
			GamePk:    game.GamePk,
			Label:     fmt.Sprintf("%s @ %s", game.Teams.Away.Team.Abbreviation, game.Teams.Home.Team.Abbreviation),
			StreamURL: fmt.Sprintf("http://localhost:%d/transition_media.m3u8?%s", h.cfg.Port, params.Encode()),
			Status:    game.Status,
		})
	}

	h.multiviewMu.Lock()
	if h.multiview != nil {
		data.IsRunning = h.multiview.IsRunning()
		data.Streams = h.multiview.Streams()
	}
	h.multiviewMu.Unlock()

	page := buildPageData(h.liveDate(), mlb.SportMLB, h.cfg.SpoilerMode, "/multiview", false, h.liveDate())
	page.Data = data
	render(w, "multiview", page)
}

func (h *Handler) MultiviewPlayer(w http.ResponseWriter, r *http.Request) {
	h.multiviewMu.Lock()
	session := h.multiview
	h.multiviewMu.Unlock()
	running := session != nil && session.IsRunning()

	if !running {
		redirectWithQuery(w, r, "/multiview", map[string]string{"error": "No multiview session is running."})
		return
	}

	linkType := normalizeLinkType(h.cfg.LinkType)
	if linkType == "stream" {
		http.Redirect(w, r, multiviewPlaylistPath, http.StatusTemporaryRedirect)
		return
	}

	chromecastURL := "/chromecast?src=" + url.QueryEscape(multiviewPlaylistPath)
	page := buildPageData(h.liveDate(), mlb.SportMLB, h.cfg.SpoilerMode, "/multiview", false, h.liveDate())
	page.Data = LinearPlayerData{
		Title:         "Multiview",
		StreamURL:     multiviewPlaylistPath,
		ChromecastURL: chromecastURL,
		LinkType:      linkType,
		StopURL:       "/multiview/stop",
		StopOnUnload:  true,
	}
	render(w, "linear-player", page)
}

func (h *Handler) MultiviewStart(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	streams := uniqueStrings(r.Form["streams"])
	streams = normalizeMultiviewInputStreams(streams, h.cfg.Port)
	if len(streams) < 2 || len(streams) > 4 {
		redirectWithQuery(w, r, "/multiview", map[string]string{"error": "Select between 2 and 4 games."})
		return
	}
	audioInputIndex := parseMultiviewAudioSource(r.FormValue("audio_source"), len(streams))

	outputDir := filepath.Join(h.cfg.DataDir, "multiview")
	if err := os.RemoveAll(outputDir); err != nil {
		redirectWithQuery(w, r, "/multiview", map[string]string{"error": err.Error()})
		return
	}

	layout := stream.Layout2Up
	if len(streams) > 2 {
		layout = stream.Layout4Up
	}

	ctx, cancel := context.WithCancel(context.Background())
	session := stream.NewMultiviewSession(streams, layout, h.cfg.Port)
	session.SetAudioInputIndex(audioInputIndex)
	session.SetOutputDir(outputDir)
	if err := session.Start(ctx, h.cfg.FFmpegPath); err != nil {
		cancel()
		redirectWithQuery(w, r, "/multiview", map[string]string{"error": err.Error()})
		return
	}

	h.multiviewMu.Lock()
	if h.multiview != nil && h.multiview.IsRunning() {
		h.multiviewMu.Unlock()
		cancel()
		_ = session.Stop()
		redirectWithQuery(w, r, "/multiview", map[string]string{"error": "A multiview session is already running."})
		return
	}
	if h.multiviewCancel != nil {
		h.multiviewCancel()
	}
	h.multiview = session
	h.multiviewCancel = cancel
	h.multiviewMu.Unlock()

	playlistPath := filepath.Join(outputDir, "playlist.m3u8")
	waitCtx, waitCancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer waitCancel()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if _, err := os.Stat(playlistPath); err == nil {
				redirectTo(w, r, multiviewLaunchURL(h.cfg.LinkType))
				return
			}
			if !session.IsRunning() {
				errMessage := multiviewStartupError(session.LastError(), session.LogTail(8))
				log.Printf("multiview startup failed: %s", errMessage)
				h.multiviewMu.Lock()
				h.multiview = nil
				h.multiviewCancel = nil
				h.multiviewMu.Unlock()
				cancel()
				_ = session.Stop()
				redirectWithQuery(w, r, "/multiview", map[string]string{"error": errMessage})
				return
			}
		case <-waitCtx.Done():
			errMessage := multiviewStartupError(session.LastError(), session.LogTail(8))
			if errMessage == "" {
				errMessage = "Timed out waiting for ffmpeg to start."
			}
			log.Printf("multiview startup timeout: %s", errMessage)
			h.multiviewMu.Lock()
			h.multiview = nil
			h.multiviewCancel = nil
			h.multiviewMu.Unlock()
			cancel()
			_ = session.Stop()
			redirectWithQuery(w, r, "/multiview", map[string]string{"error": errMessage})
			return
		}
	}
}

func multiviewStartupError(err error, logTail string) string {
	message := ""
	if err != nil {
		message = strings.Join(strings.Fields(strings.TrimSpace(err.Error())), " ")
	}
	if message == "" {
		message = strings.Join(strings.Fields(strings.TrimSpace(logTail)), " ")
	}
	if message == "" {
		return "Multiview failed to start before writing a playlist."
	}
	if len(message) > 220 {
		message = message[:220] + "..."
	}
	return message
}

func multiviewLaunchURL(linkType string) string {
	switch normalizeLinkType(linkType) {
	case "stream":
		return multiviewPlaylistPath
	case "chromecast":
		return "/chromecast?src=" + url.QueryEscape(multiviewPlaylistPath)
	default:
		return "/multiview/player"
	}
}

func normalizeMultiviewInputStreams(streams []string, port int) []string {
	base := fmt.Sprintf("http://localhost:%d", port)
	result := make([]string, 0, len(streams))
	for _, raw := range streams {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "/") {
			result = append(result, base+trimmed)
			continue
		}
		if parsed, err := url.Parse(trimmed); err == nil && parsed.IsAbs() {
			result = append(result, parsed.String())
			continue
		}
		result = append(result, trimmed)
	}
	return result
}

func parseMultiviewAudioSource(raw string, streamCount int) int {
	if streamCount <= 0 {
		return 0
	}
	idx, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || idx < 0 || idx >= streamCount {
		return 0
	}
	return idx
}

func (h *Handler) MultiviewStop(w http.ResponseWriter, r *http.Request) {
	h.multiviewMu.Lock()
	session := h.multiview
	cancel := h.multiviewCancel
	h.multiview = nil
	h.multiviewCancel = nil
	h.multiviewMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if session != nil {
		_ = session.Stop()
	}
	_ = os.RemoveAll(filepath.Join(h.cfg.DataDir, "multiview"))

	redirectWithQuery(w, r, "/multiview", map[string]string{"message": "Multiview session stopped."})
}

func (h *Handler) MultiviewPlaylist(w http.ResponseWriter, r *http.Request) {
	h.multiviewMu.Lock()
	session := h.multiview
	h.multiviewMu.Unlock()

	if session == nil {
		http.NotFound(w, r)
		return
	}

	data, err := os.ReadFile(session.PlaylistPath())
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}

	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lines[i] = "/multiview/assets/" + filepath.Base(trimmed)
	}

	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	_, _ = w.Write([]byte(strings.Join(lines, "\n")))
}

func (h *Handler) MultiviewAsset(w http.ResponseWriter, r *http.Request) {
	fileName := filepath.Base(r.PathValue("file"))
	if fileName == "." || fileName == "" {
		http.NotFound(w, r)
		return
	}

	path := filepath.Join(h.cfg.DataDir, "multiview", fileName)
	http.ServeFile(w, r, path)
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}
