package handlers

import (
	"net/http"
	"strconv"
)

func (h *Handler) WatchProgressGet(w http.ResponseWriter, r *http.Request) {
	gamePk := parseIntParam(r.URL.Query().Get("game_pk"))
	if gamePk <= 0 {
		writeError(w, http.StatusBadRequest, "game_pk required")
		return
	}
	feed := normalizeFeed(r.URL.Query().Get("feed"))

	entry, ok := h.watchHistory.Get(gamePk, feed)
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]float64{
		"position_sec": entry.PositionSec,
		"duration_sec": entry.DurationSec,
	})
}

func (h *Handler) WatchProgressSet(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}

	gamePk := parseIntParam(r.FormValue("game_pk"))
	if gamePk <= 0 {
		writeError(w, http.StatusBadRequest, "game_pk required")
		return
	}
	feed := normalizeFeed(r.FormValue("feed"))

	position, err := strconv.ParseFloat(r.FormValue("position"), 64)
	if err != nil || position < 0 {
		writeError(w, http.StatusBadRequest, "invalid position")
		return
	}
	duration, _ := strconv.ParseFloat(r.FormValue("duration"), 64)

	if err := h.watchHistory.Set(gamePk, feed, position, duration); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) WatchProgressDelete(w http.ResponseWriter, r *http.Request) {
	gamePk := parseIntParam(r.URL.Query().Get("game_pk"))
	if gamePk <= 0 {
		writeError(w, http.StatusBadRequest, "game_pk required")
		return
	}
	feed := normalizeFeed(r.URL.Query().Get("feed"))

	if err := h.watchHistory.Delete(gamePk, feed); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
