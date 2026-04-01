package handlers

import (
	"context"
	"embed"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bitsandben/homeplate/internal/config"
	"github.com/bitsandben/homeplate/internal/mlb"
	"github.com/bitsandben/homeplate/internal/stream"
	vpnpkg "github.com/bitsandben/homeplate/internal/vpn"
	"github.com/bitsandben/homeplate/internal/watchhistory"
)

type Handler struct {
	mlb                  *mlb.Client
	cfg                  *config.Config
	fs                   embed.FS
	vpnMgr               *vpnpkg.Manager
	waitingStreams       *stream.WaitingStreamManager
	transitionProbeMu    sync.Mutex
	transitionProbeCache map[string]transitionProbeState
	multiviewMu          sync.Mutex
	multiview            *stream.MultiviewSession
	multiviewCancel      context.CancelFunc
	watchHistory         *watchhistory.Store
}

func New(mlbClient *mlb.Client, cfg *config.Config, fs embed.FS, vpnMgr *vpnpkg.Manager) *Handler {
	assetPath := resolveWaitingAssetPath()

	return &Handler{
		mlb:                  mlbClient,
		cfg:                  cfg,
		fs:                   fs,
		vpnMgr:               vpnMgr,
		waitingStreams:       stream.NewWaitingStreamManager(cfg.FFmpegPath, cfg.DataDir, assetPath),
		transitionProbeCache: make(map[string]transitionProbeState),
		watchHistory:         watchhistory.New(cfg.DataDir),
	}
}

func resolveWaitingAssetPath() string {
	const relAssetPath = "assets/waiting_for_stream.jpg"

	cwd, _ := os.Getwd()
	exePath, _ := os.Executable()
	_, sourceFile, _, _ := runtime.Caller(0)

	return resolveWaitingAssetPathFrom(cwd, exePath, sourceFile, os.Stat)
}

func resolveWaitingAssetPathFrom(cwd, exePath, sourceFile string, statFn func(string) (os.FileInfo, error)) string {
	const relAssetPath = "assets/waiting_for_stream.jpg"

	candidates := make([]string, 0, 4)
	if strings.TrimSpace(cwd) != "" {
		candidates = append(candidates, filepath.Join(cwd, relAssetPath))
	}
	if strings.TrimSpace(exePath) != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(exePath), relAssetPath))
	}
	if strings.TrimSpace(sourceFile) != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(sourceFile), "..", "..", "..", relAssetPath))
	}
	candidates = append(candidates, relAssetPath)

	for _, candidate := range candidates {
		if strings.TrimSpace(candidate) == "" {
			continue
		}
		if info, err := statFn(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}

	return relAssetPath
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("writeJSON encode error: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (h *Handler) Entitlements(w http.ResponseWriter, r *http.Request) {
	ents, err := h.mlb.GetEntitlements(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ents)
}

func (h *Handler) Schedule(w http.ResponseWriter, r *http.Request) {
	dateStr := r.URL.Query().Get("date")
	sportIDStr := r.URL.Query().Get("sport_id")
	if sportIDStr == "" {
		sportIDStr = r.URL.Query().Get("sport")
	}

	var date time.Time
	if dateStr != "" {
		var err error
		date, err = time.Parse("2006-01-02", dateStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid date format, use YYYY-MM-DD")
			return
		}
	} else {
		date = h.liveDate()
	}

	sportID := mlb.SportMLB
	if sportIDStr != "" {
		if id, err := strconv.Atoi(sportIDStr); err == nil {
			for _, valid := range mlb.AllSportIDs() {
				if id == valid {
					sportID = id
					break
				}
			}
		}
	}

	games, err := h.mlb.GetDayData(r.Context(), date, sportID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, games)
}

func (h *Handler) Highlights(w http.ResponseWriter, r *http.Request) {
	gamePkStr := r.URL.Query().Get("game_pk")
	if gamePkStr == "" {
		writeError(w, http.StatusBadRequest, "game_pk required")
		return
	}
	gamePk, err := strconv.Atoi(gamePkStr)
	if err != nil || gamePk <= 0 {
		writeError(w, http.StatusBadRequest, "game_pk must be a positive integer")
		return
	}

	items, err := h.mlb.GetHighlights(r.Context(), gamePk)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *Handler) UploadCredentials(w http.ResponseWriter, r *http.Request) {
	var creds struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&creds); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		creds.Username = r.FormValue("username")
		creds.Password = r.FormValue("password")
	}
	if creds.Username == "" || creds.Password == "" {
		if isAPIRequest(r) {
			writeError(w, http.StatusBadRequest, "username and password required")
		} else {
			redirectWithQuery(w, r, "/settings", map[string]string{"tab": "credentials", "error": "Username and password are required."})
		}
		return
	}
	if err := h.mlb.SaveCredentials(creds.Username, creds.Password); err != nil {
		if isAPIRequest(r) {
			writeError(w, http.StatusInternalServerError, err.Error())
		} else {
			redirectWithQuery(w, r, "/settings", map[string]string{"tab": "credentials", "error": err.Error()})
		}
		return
	}
	if err := h.mlb.Login(r.Context(), creds.Username, creds.Password); err != nil {
		if isAPIRequest(r) {
			writeError(w, http.StatusUnauthorized, err.Error())
		} else {
			redirectWithQuery(w, r, "/settings", map[string]string{"tab": "credentials", "error": err.Error()})
		}
		return
	}
	if isAPIRequest(r) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	redirectWithQuery(w, r, "/settings", map[string]string{"tab": "credentials", "message": "Credentials saved and login succeeded."})
}

func (h *Handler) ClearCache(w http.ResponseWriter, r *http.Request) {
	if err := clearCacheEntries(h, r.URL.Query().Get("key")); err != nil {
		if isAPIRequest(r) {
			writeError(w, http.StatusInternalServerError, err.Error())
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}

	if isHTMXRequest(r) {
		renderPartial(w, "cache-status", cacheEntries(h))
		return
	}
	if isAPIRequest(r) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "cache cleared"})
		return
	}
	redirectWithQuery(w, r, "/settings", map[string]string{"tab": "cache", "message": "Cache cleared."})
}

func (h *Handler) NotImplemented(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotImplemented, "endpoint not implemented yet")
}

func FaviconHandler(fs embed.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := fs.ReadFile("static/favicon.svg")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write(data)
	}
}
