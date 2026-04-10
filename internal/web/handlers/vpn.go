package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	vpnpkg "github.com/bitsandben/homeplate/internal/vpn"
)

func (h *Handler) VPNStatus(w http.ResponseWriter, r *http.Request) {
	view := vpnViewData(h)
	writeJSON(w, http.StatusOK, map[string]any{
		"status": map[string]any{
			"state":       view.State,
			"connected":   view.Connected,
			"has_config":  view.HasConfig,
			"protocol":    view.Protocol,
			"interface":   view.Interface,
			"kill_switch": view.KillSwitch,
		},
		"state": view.State,
	})
}

func (h *Handler) VPNStatusPartial(w http.ResponseWriter, r *http.Request) {
	renderPartial(w, "vpn-status", vpnViewData(h))
}

func (h *Handler) VPNStart(w http.ResponseWriter, r *http.Request) {
	if err := h.vpnMgr.Start(context.Background()); err != nil {
		if isAPIRequest(r) {
			writeError(w, http.StatusInternalServerError, err.Error())
		} else {
			redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "error": err.Error()})
		}
		return
	}
	if isAPIRequest(r) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "connecting"})
		return
	}
	redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "message": "VPN starting."})
}

func (h *Handler) VPNStop(w http.ResponseWriter, r *http.Request) {
	if err := h.vpnMgr.Stop(); err != nil {
		if isAPIRequest(r) {
			writeError(w, http.StatusInternalServerError, err.Error())
		} else {
			redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "error": err.Error()})
		}
		return
	}
	if isAPIRequest(r) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "disconnected"})
		return
	}
	redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "message": "VPN stopped."})
}

func (h *Handler) VPNUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		if isAPIRequest(r) {
			writeError(w, http.StatusBadRequest, "invalid multipart form")
		} else {
			redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "error": "Invalid upload form."})
		}
		return
	}
	file, _, err := r.FormFile("config")
	if err != nil {
		if isAPIRequest(r) {
			writeError(w, http.StatusBadRequest, "config file required")
		} else {
			redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "error": "Select an .ovpn file to upload."})
		}
		return
	}
	defer file.Close()

	content, err := io.ReadAll(io.LimitReader(file, 512*1024))
	if err != nil {
		if isAPIRequest(r) {
			writeError(w, http.StatusInternalServerError, "read error")
		} else {
			redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "error": "Could not read the uploaded file."})
		}
		return
	}

	_, err = h.vpnMgr.SaveConfig(h.cfg.DataDir, content)
	if err != nil {
		if isAPIRequest(r) {
			writeError(w, http.StatusInternalServerError, err.Error())
		} else {
			redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "error": err.Error()})
		}
		return
	}

	proto := vpnpkg.DetectProtocol(content)
	if isAPIRequest(r) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":   "saved",
			"protocol": proto,
		})
		return
	}
	redirectWithQuery(w, r, "/settings", map[string]string{
		"tab":     "vpn",
		"status":  "saved",
		"message": "VPN config uploaded (" + strings.ToUpper(proto) + ").",
	})
}

func (h *Handler) VPNSaveCredentials(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		var payload struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		if err := h.vpnMgr.SaveCredentials(h.cfg.DataDir, payload.Username, payload.Password); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
		return
	}

	if err := r.ParseForm(); err != nil {
		redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "error": "Invalid form."})
		return
	}
	username := strings.TrimSpace(r.FormValue("vpn_username"))
	password := r.FormValue("vpn_password")
	if username == "" || password == "" {
		redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "error": "Username and password are required."})
		return
	}
	if err := h.vpnMgr.SaveCredentials(h.cfg.DataDir, username, password); err != nil {
		redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "error": err.Error()})
		return
	}
	redirectWithQuery(w, r, "/settings", map[string]string{"tab": "vpn", "message": "VPN credentials saved."})
}

func (h *Handler) VPNKillSwitch(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Enabled bool `json:"enabled"`
	}

	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid form")
			return
		}
		payload.Enabled = r.FormValue("enabled") == "on" || r.FormValue("enabled") == "true" || r.FormValue("enabled") == "1"
	}

	h.cfg.VPNKillSwitch = payload.Enabled
	if err := h.cfg.Save(h.cfg.DataDir); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "enabled": h.cfg.VPNKillSwitch})
}
