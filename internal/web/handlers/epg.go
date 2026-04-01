package handlers

import (
	"net/http"

	"github.com/bitsandben/homeplate/internal/epg"
	"github.com/bitsandben/homeplate/internal/mlb"
)

func (h *Handler) ChannelsM3U(w http.ResponseWriter, r *http.Request) {
	games, err := h.mlb.GetDayData(r.Context(), h.liveDate(), mlb.SportMLB)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	base := h.baseURL(r)
	w.Header().Set("Content-Type", "application/x-mpegurl")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(epg.GenerateM3U(games, base)))
}

func (h *Handler) GuideXML(w http.ResponseWriter, r *http.Request) {
	games, err := h.mlb.GetDayData(r.Context(), h.liveDate(), mlb.SportMLB)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out, err := epg.GenerateXMLTV(games)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	w.Write(out)
}

func (h *Handler) CalendarICS(w http.ResponseWriter, r *http.Request) {
	games, err := h.mlb.GetDayData(r.Context(), h.liveDate(), mlb.SportMLB)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(epg.GenerateICal(games)))
}
