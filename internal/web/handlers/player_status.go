package handlers

import (
	"net/http"

	vpnpkg "github.com/bitsandben/homeplate/internal/vpn"
)

type streamStatusResponse struct {
	Ready     bool   `json:"ready"`
	IsFinal   bool   `json:"is_final,omitempty"`
	StreamURL string `json:"stream_url,omitempty"`
	Message   string `json:"message,omitempty"`
}

func (h *Handler) PlayerStreamStatus(w http.ResponseWriter, r *http.Request) {
	gamePk := parseIntParam(r.URL.Query().Get("game_pk"))
	if gamePk <= 0 {
		writeJSON(w, http.StatusBadRequest, streamStatusResponse{Ready: false, Message: "A valid game_pk is required."})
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
	audioTrack := r.URL.Query().Get("audio_track")
	if audioTrack == "" {
		audioTrack = h.cfg.DefaultAudioTrack
	}
	params := buildPlaybackParams(gamePk, feed, mediaID, quality)
	if audioTrack != "" {
		params.Set("audio_track", audioTrack)
	}
	if r.URL.Query().Get("check_final") == "true" {
		if game, err := h.mlb.GetGame(r.Context(), gamePk); err == nil && game != nil && game.Status.AbstractGameState == "Final" {
			writeJSON(w, http.StatusOK, streamStatusResponse{Ready: false, IsFinal: true})
			return
		}
	}

	if h.cfg.VPNKillSwitch && h.vpnMgr != nil && h.vpnMgr.StatusValue() != vpnpkg.StatusConnected {
		writeJSON(w, http.StatusOK, streamStatusResponse{Ready: false, Message: "VPN kill switch is enabled and the VPN is not connected."})
		return
	}
	if !h.mlb.IsLoggedIn() {
		writeJSON(w, http.StatusOK, streamStatusResponse{Ready: false, Message: "MLB.TV authentication is required before Homeplate can prepare this stream."})
		return
	}
	if _, err := h.resolveLivePlayback(r.Context(), gamePk, feed, mediaID, quality, audioTrack); err != nil {
		writeJSON(w, http.StatusOK, streamStatusResponse{Ready: false, Message: streamStatusMessage(err)})
		return
	}

	writeJSON(w, http.StatusOK, streamStatusResponse{
		Ready:     true,
		StreamURL: "/master.m3u8?" + params.Encode(),
	})
}
