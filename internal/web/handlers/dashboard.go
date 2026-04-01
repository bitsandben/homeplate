package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/bitsandben/homeplate/internal/mlb"
	vpnpkg "github.com/bitsandben/homeplate/internal/vpn"
)

func (h *Handler) Dashboard(w http.ResponseWriter, r *http.Request) {
	h.dashboardForDate(w, r, h.liveDate(), currentSportID(r), true)
}

func (h *Handler) DateDashboard(w http.ResponseWriter, r *http.Request) {
	date, err := time.Parse("2006-01-02", r.PathValue("date"))
	if err != nil {
		date = h.liveDate()
	}
	h.dashboardForDate(w, r, date, currentSportID(r), true)
}

func (h *Handler) GamesPartial(w http.ResponseWriter, r *http.Request) {
	date, err := time.Parse("2006-01-02", r.URL.Query().Get("date"))
	if err != nil {
		date = h.liveDate()
	}
	h.dashboardForDate(w, r, date, currentSportID(r), false)
}

func gamePks(games []mlb.Game) []int {
	pks := make([]int, len(games))
	for i, g := range games {
		pks[i] = g.GamePk
	}
	return pks
}

func removeGameCardByPk(cards []GameCardData, gamePk int) []GameCardData {
	if gamePk <= 0 {
		return cards
	}
	for i := range cards {
		if cards[i].GamePk == gamePk {
			return append(cards[:i:i], cards[i+1:]...)
		}
	}
	return cards
}

func findGameCardByPk(cards []GameCardData, gamePk int) (*GameCardData, bool) {
	if gamePk <= 0 {
		return nil, false
	}
	for i := range cards {
		if cards[i].GamePk == gamePk {
			card := cards[i]
			return &card, true
		}
	}
	return nil, false
}

func selectDashboardCards(cards []GameCardData, bestMatchPk int) (featured *GameCardData, best *GameCardData, list []GameCardData) {
	list = append([]GameCardData(nil), cards...)

	var featuredCandidate *GameCardData
	for i := range cards {
		if cards[i].Away.IsFavorite || cards[i].Home.IsFavorite {
			card := cards[i]
			featuredCandidate = &card
			break
		}
	}

	if bestMatchCard, ok := findGameCardByPk(cards, bestMatchPk); ok {
		best = bestMatchCard
		list = removeGameCardByPk(list, bestMatchPk)
		return nil, best, list
	}

	if featuredCandidate != nil && strings.EqualFold(featuredCandidate.Status.AbstractGameState, "Final") {
		featured = featuredCandidate
		list = removeGameCardByPk(list, featuredCandidate.GamePk)
	}

	return featured, nil, list
}

func selectFavoritePreviewBestMatch(cards []GameCardData, now time.Time) int {
	for _, card := range cards {
		if !(card.Away.IsFavorite || card.Home.IsFavorite) {
			continue
		}
		if !strings.EqualFold(card.Status.AbstractGameState, "Preview") {
			continue
		}
		start, err := time.Parse(time.RFC3339, strings.TrimSpace(card.ScheduledStartISO))
		if err != nil {
			continue
		}
		if start.Sub(now) > 30*time.Minute {
			return card.GamePk
		}
	}
	return 0
}

func (h *Handler) dashboardForDate(w http.ResponseWriter, r *http.Request, date time.Time, sportID int, fullPage bool) {
	if sportID == 0 {
		sportID = mlb.SportMLB
	}

	games, err := h.mlb.GetDayData(r.Context(), date, sportID)
	blackouts, _ := h.mlb.GetBlackouts(r.Context(), gamePks(games))
	vpnAvail := h.vpnMgr.HasConfig()
	vpnConn := h.vpnMgr.StatusValue() == vpnpkg.StatusConnected
	cards := buildGameCards(games, sportID, h.cfg.SpoilerMode, h.cfg.DefaultBroadcast, h.cfg.FavoriteTeamID, h.cfg.LinkType, h.cfg.Timezone, h.cfg.TimeFormat, h.baseURL(r), blackouts, vpnAvail, vpnConn, h.cfg.HideBlackedOut)
	data := DashboardData{Date: date}
	if err != nil {
		data.Error = err.Error()
	}
	bestMatchPk := 0
	if sameDay(date, h.liveDate()) {
		settings := mlb.StreamFinderSettings{
			FeedType:  normalizeFeed(h.cfg.DefaultBroadcast),
			SportID:   sportID,
			SkipFinal: true,
		}
		if h.cfg.FavoriteTeamID > 0 {
			settings.FavoriteTeamIDs = []int{h.cfg.FavoriteTeamID}
		}
		if game, _, err := h.mlb.BestGame(r.Context(), settings); err == nil && game != nil && game.Status.AbstractGameState == "Live" {
			bestMatchPk = game.GamePk
		}

		if favoritePreviewPk := selectFavoritePreviewBestMatch(cards, time.Now()); favoritePreviewPk > 0 {
			bestMatchPk = favoritePreviewPk
		}
	}

	data.FeaturedGame, data.BestMatch, data.Games = selectDashboardCards(cards, bestMatchPk)

	if !fullPage {
		renderPartial(w, "games-grid", data)
		return
	}

	page := buildPageData(date, sportID, h.cfg.SpoilerMode, "/", true, h.liveDate())
	page.Data = data
	render(w, "dashboard", page)
}
