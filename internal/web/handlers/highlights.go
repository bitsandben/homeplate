package handlers

import (
	"net/http"

	"github.com/bitsandben/homeplate/internal/mlb"
)

func (h *Handler) HighlightsPage(w http.ResponseWriter, r *http.Request) {
	gamePk := parseIntParam(r.URL.Query().Get("game_pk"))
	data := HighlightsData{
		GamePk:  gamePk,
		Message: r.URL.Query().Get("message"),
		Error:   r.URL.Query().Get("error"),
	}

	if gamePk > 0 {
		items, err := h.mlb.GetHighlights(r.Context(), gamePk)
		if err != nil {
			data.Error = err.Error()
		} else {
			data.Items = items
		}
	}

	page := buildPageData(h.liveDate(), mlb.SportMLB, h.cfg.SpoilerMode, "/highlights-page", false, h.liveDate())
	page.Data = data
	render(w, "highlights", page)
}
