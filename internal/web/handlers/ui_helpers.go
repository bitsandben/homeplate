package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bitsandben/homeplate/internal/cache"
	"github.com/bitsandben/homeplate/internal/config"
	"github.com/bitsandben/homeplate/internal/mlb"
	"github.com/bitsandben/homeplate/internal/stream"
	vpnpkg "github.com/bitsandben/homeplate/internal/vpn"
)

type PageData struct {
	CurrentDate string
	PrevDate    string
	NextDate    string
	DateLabel   string
	SportID     int
	SpoilerMode bool
	CurrentPath string
	ShowDateNav bool
	Data        any
}

type FeedOption struct {
	Value    string
	Label    string
	Channel  string // broadcast call sign, e.g. "NESN"
	Selected bool
}

type GameCardData struct {
	GamePk             int
	GameDate           time.Time
	FormattedGameTime  string
	TimezoneLabel      string
	TimeFormat         string
	ScheduledStartISO  string
	Status             mlb.GameStatus
	VenueName          string
	Away               TeamRowData
	Home               TeamRowData
	AwayChannel        string
	HomeChannel        string
	NationalChannel    string
	FeedOptions        []FeedOption
	DefaultFeed        string
	PlayerURL          string
	WatchURL           string
	WatchPath          string
	WatchLabel         string
	WatchNewTab        bool
	HighlightsURL      string
	MultiviewStreamURL string
	IsBlackedOut       bool
	FreeGame           bool
	VPNAvailable       bool
	VPNConnected       bool
}

type DashboardData struct {
	Date         time.Time
	Games        []GameCardData
	FeaturedGame *GameCardData
	BestMatch    *GameCardData
	Error        string
}

type PlayerData struct {
	Title                string
	GamePk               int
	IsLive               bool
	IsPreview            bool
	IsStreamReady        bool
	UseTransitionStream  bool
	ShowTransitionNotice bool
	FormattedStart       string
	TimezoneLabel        string
	TimeFormat           string
	ScheduledStartISO    string
	Feed                 string
	Channel              string
	FeedOptions          []FeedOption
	AudioTracks          []stream.AudioTrack
	CurrentAudio         string
	ForceVOD             bool
	AutoAdvance          bool
	StreamURL            string
	ChromecastURL        string
	ChromecastBaseURL    string
	ChromecastLaunchMode string
	ComskipURL           string
	HighlightsURL        string
	NeedsLogin           bool
	SpoilerMode          bool
	CurrentTheme         string
	AutoSkipAds          bool
	AutoSkipBreaks       bool
	SkipMode             string
	SkipPrePost          bool
	PadDuration          bool
	SubtitlesDefaultOn   bool
	WatchSaveIntervalMs  int
	LinkType             string
	CurrentQuality       string
}

type LinearPlayerData struct {
	Title         string
	StreamURL     string
	ChromecastURL string
	LinkType      string
	StopURL       string
	StopOnUnload  bool
}

func defaultAudioTracks() []stream.AudioTrack {
	return []stream.AudioTrack{
		{Name: "English", Default: true},
		{Name: "Home"},
		{Name: "Away"},
		{Name: "Spanish"},
		{Name: "Park"},
		{Name: "none"},
	}
}

type VPNViewData struct {
	State          string
	Connected      bool
	HasConfig      bool
	HasCredentials bool
	Protocol       string
	Interface      string
	KillSwitch     bool
	RecentLog      []string
	Error          string
	StatusClass    string
}

type CacheEntry struct {
	Name      string
	Key       string
	TTL       string
	UpdatedAt string
}

type MLBTeam struct {
	ID   int
	Abbr string
	Name string
}

type SettingsData struct {
	Tab          string
	Config       *config.Config
	Credentials  *mlb.Credentials
	VPN          VPNViewData
	Cache        []CacheEntry
	Teams        []MLBTeam
	IsLoggedIn   bool
	Entitlements []string // entitlement codes from session (e.g. "MLBALL", "MiLBALL")
	Message      string
	Error        string
}

func allMLBTeams() []MLBTeam {
	return []MLBTeam{
		{109, "ARI", "Arizona Diamondbacks"},
		{144, "ATL", "Atlanta Braves"},
		{110, "BAL", "Baltimore Orioles"},
		{111, "BOS", "Boston Red Sox"},
		{112, "CHC", "Chicago Cubs"},
		{145, "CWS", "Chicago White Sox"},
		{113, "CIN", "Cincinnati Reds"},
		{114, "CLE", "Cleveland Guardians"},
		{115, "COL", "Colorado Rockies"},
		{116, "DET", "Detroit Tigers"},
		{117, "HOU", "Houston Astros"},
		{118, "KC", "Kansas City Royals"},
		{108, "LAA", "Los Angeles Angels"},
		{119, "LAD", "Los Angeles Dodgers"},
		{146, "MIA", "Miami Marlins"},
		{158, "MIL", "Milwaukee Brewers"},
		{142, "MIN", "Minnesota Twins"},
		{121, "NYM", "New York Mets"},
		{147, "NYY", "New York Yankees"},
		{133, "OAK", "Oakland Athletics"},
		{143, "PHI", "Philadelphia Phillies"},
		{134, "PIT", "Pittsburgh Pirates"},
		{135, "SD", "San Diego Padres"},
		{137, "SF", "San Francisco Giants"},
		{136, "SEA", "Seattle Mariners"},
		{138, "STL", "St. Louis Cardinals"},
		{139, "TB", "Tampa Bay Rays"},
		{140, "TEX", "Texas Rangers"},
		{141, "TOR", "Toronto Blue Jays"},
		{120, "WSH", "Washington Nationals"},
	}
}

type HighlightsData struct {
	GamePk  int
	Items   []mlb.HighlightItem
	Message string
	Error   string
}

type MultiviewGameOption struct {
	GamePk    int
	Label     string
	StreamURL string
	Status    mlb.GameStatus
}

type MultiviewUIData struct {
	Games       []MultiviewGameOption
	IsRunning   bool
	PlaylistURL string
	Streams     []string
	Message     string
	Error       string
}

type playbackMeta struct {
	Title             string
	Channel           string
	FeedOptions       []FeedOption
	IsLive            bool
	IsPreview         bool
	IsStreamReady     bool
	FormattedStart    string
	TimezoneLabel     string
	TimeFormat        string
	ScheduledStartISO string
}

func (h *Handler) liveDate() time.Time {
	if h.cfg.Timezone != "" {
		if loc, err := time.LoadLocation(h.cfg.Timezone); err == nil {
			return mlb.LiveDateIn(loc)
		}
	}
	return mlb.LiveDate()
}

func buildPageData(date time.Time, sportID int, spoilerMode bool, currentPath string, showDateNav bool, today time.Time) PageData {
	prev := date.AddDate(0, 0, -1)
	next := date.AddDate(0, 0, 1)

	return PageData{
		CurrentDate: date.Format("2006-01-02"),
		PrevDate:    prev.Format("2006-01-02"),
		NextDate:    next.Format("2006-01-02"),
		DateLabel:   dateLabel(date, today),
		SportID:     sportID,
		SpoilerMode: spoilerMode,
		CurrentPath: currentPath,
		ShowDateNav: showDateNav,
	}
}

func (h *Handler) loadPlaybackMeta(ctx context.Context, gamePk int, feed string) playbackMeta {
	meta := playbackMeta{
		Title: fmt.Sprintf("Game %d", gamePk),
	}

	channels := map[string]string{}
	if game, err := h.mlb.GetGame(ctx, gamePk); err == nil {
		meta.Title = game.Teams.Away.Team.Abbreviation + " @ " + game.Teams.Home.Team.Abbreviation
		meta.IsLive = strings.EqualFold(game.Status.AbstractGameState, "Live")
		meta.IsPreview = strings.EqualFold(game.Status.AbstractGameState, "Preview")
		meta.IsStreamReady = streamReadyForFeed(game, feed)
		meta.FormattedStart, meta.TimezoneLabel, meta.TimeFormat, meta.ScheduledStartISO = scheduledTimeFields(game.GameDate, h.cfg.Timezone, h.cfg.TimeFormat)
		for _, b := range game.Broadcasts {
			if b.Type != "TV" || b.CallSign == "" {
				continue
			}
			switch {
			case b.IsNational:
				if channels["NATIONAL"] == "" {
					channels["NATIONAL"] = b.CallSign
				}
			case b.HomeAway == "home":
				if channels["HOME"] == "" {
					channels["HOME"] = b.CallSign
				}
			case b.HomeAway == "away":
				if channels["AWAY"] == "" {
					channels["AWAY"] = b.CallSign
				}
			}
		}
	}

	meta.Channel = channels[strings.ToUpper(feed)]
	meta.FeedOptions = buildFeedOptions(feed, channels)
	return meta
}

func streamReadyForFeed(game *mlb.Game, feed string) bool {
	if game == nil {
		return false
	}

	selectedFeed := normalizeFeed(feed)
	for i := range game.Broadcasts {
		broadcast := &game.Broadcasts[i]
		if !isStreamableBroadcast(broadcast) {
			continue
		}

		switch selectedFeed {
		case "NATIONAL":
			if broadcast.IsNational {
				return true
			}
		case "AWAY":
			if strings.EqualFold(broadcast.HomeAway, "away") && !broadcast.IsNational {
				return true
			}
		case "COMPOSITE":
			return true
		default:
			if strings.EqualFold(broadcast.HomeAway, "home") && !broadcast.IsNational {
				return true
			}
		}
	}

	return false
}

func isStreamableBroadcast(broadcast *mlb.Broadcast) bool {
	if broadcast == nil {
		return false
	}
	if broadcast.Type != "TV" || !broadcast.AvailableForStreaming || broadcast.MediaID == "" {
		return false
	}
	return broadcast.MediaState.MediaStateCode != "MEDIA_OFF"
}

func dateLabel(date, today time.Time) string {
	short := date.Format("Mon Jan 2")
	switch {
	case sameDay(date, today):
		return "Today (" + short + ")"
	case sameDay(date, today.AddDate(0, 0, -1)):
		return "Yesterday (" + short + ")"
	case sameDay(date, today.AddDate(0, 0, 1)):
		return "Tomorrow"
	default:
		return short
	}
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func parseSportID(s string) int {
	id := parseIntParam(s)
	for _, valid := range mlb.AllSportIDs() {
		if id == valid {
			return id
		}
	}
	return mlb.SportMLB
}

func currentSportID(r *http.Request) int {
	if sport := r.URL.Query().Get("sport"); sport != "" {
		return parseSportID(sport)
	}
	return parseSportID(r.URL.Query().Get("sport_id"))
}

func normalizeFeed(feed string) string {
	switch strings.ToUpper(strings.TrimSpace(feed)) {
	case "AWAY":
		return "AWAY"
	case "NATIONAL":
		return "NATIONAL"
	case "COMPOSITE":
		return "COMPOSITE"
	default:
		return "HOME"
	}
}

func normalizeQuality(quality string) string {
	switch strings.ToLower(strings.TrimSpace(quality)) {
	case "auto", "adaptive":
		return "auto"
	case "best":
		return "best"
	case "1080p60":
		return "1080p60"
	case "720p60":
		return "720p60"
	case "720p":
		return "720p"
	case "540p":
		return "540p"
	case "504p":
		return "504p"
	case "360p":
		return "360p"
	case "288p":
		return "288p"
	case "216p":
		return "216p"
	case "180p":
		return "180p"
	case "worst":
		return "worst"
	default:
		return "best"
	}
}

func resolveDisplayLocation(timezone string) *time.Location {
	timezone = strings.TrimSpace(timezone)
	if timezone == "" {
		return time.Local
	}

	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Local
	}
	return loc
}

func timeLayout(timeFormat string) string {
	if normalizeTimeFormat(timeFormat) == "24h" {
		return "15:04"
	}
	return "3:04 PM"
}

func dateTimeLayout(timeFormat string) string {
	if normalizeTimeFormat(timeFormat) == "24h" {
		return "2006-01-02 15:04"
	}
	return "2006-01-02 3:04 PM"
}

func formatTimeForDisplay(t time.Time, timezone, timeFormat string) string {
	return t.In(resolveDisplayLocation(timezone)).Format(timeLayout(timeFormat))
}

func formatDateTimeForDisplay(t time.Time, timezone, timeFormat string) string {
	return t.In(resolveDisplayLocation(timezone)).Format(dateTimeLayout(timeFormat))
}

func startOfLocalDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func formatRelativeScheduledTime(localized, now time.Time, timeFormat string) string {
	normalized := normalizeTimeFormat(timeFormat)
	prefix := localized.Format("Mon 02 Jan")
	dayDiff := int(startOfLocalDay(localized).Sub(startOfLocalDay(now)).Hours() / 24)
	switch dayDiff {
	case 0:
		prefix = "Today"
	case 1:
		prefix = "Tomorrow"
	case -1:
		prefix = "Yesterday"
	}

	return prefix + ", " + localized.Format(timeLayout(normalized))
}

func scheduledTimeFields(t time.Time, timezone, timeFormat string) (formatted string, timezoneLabel string, normalizedTimeFormat string, iso string) {
	normalizedTimeFormat = normalizeTimeFormat(timeFormat)
	localized := t.In(resolveDisplayLocation(timezone))
	formatted = formatRelativeScheduledTime(localized, time.Now().In(localized.Location()), normalizedTimeFormat)
	return formatted, localized.Format("MST"), normalizedTimeFormat, localized.Format(time.RFC3339)
}

func normalizeLinkType(linkType string) string {
	switch strings.ToLower(strings.TrimSpace(linkType)) {
	case "stream":
		return "stream"
	case "embed", "player":
		return "embed"
	case "chromecast":
		return "chromecast"
	default:
		return "embed"
	}
}

func normalizeChromecastLaunchMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "link", "chromecast_link", "chromecast.link":
		return "link"
	default:
		return "native"
	}
}

func buildPlaybackParams(gamePk int, feed, mediaID, quality string) url.Values {
	params := url.Values{}
	params.Set("game_pk", strconv.Itoa(gamePk))
	params.Set("feed", normalizeFeed(feed))
	if mediaID != "" {
		params.Set("media_id", mediaID)
	}
	if strings.TrimSpace(quality) != "" {
		params.Set("quality", normalizeQuality(quality))
	}
	return params
}

func (h *Handler) forceVODEnabled(r *http.Request) bool {
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("force_vod"))) {
	case "on":
		return true
	case "off":
		return false
	default:
		return h.cfg.ForceVOD
	}
}

func buildChromecastHandoffURL(title, contentURL string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Homeplate stream"
	}
	return "https://chromecast.link#title=" + url.QueryEscape(title) + "&content=" + url.QueryEscape(contentURL)
}

func buildWatchAction(gamePk int, feed, mediaID, quality, linkType string) (path, target, label string) {
	switch normalizeLinkType(linkType) {
	case "stream":
		path = "/master.m3u8"
		label = "Open Stream"
	default: // embed, chromecast — both route through /player
		path = "/player"
		label = "▶ Watch"
	}
	target = path + "?" + buildPlaybackParams(gamePk, feed, mediaID, quality).Encode()
	return path, target, label
}

func buildFeedOptions(defaultFeed string, channels map[string]string) []FeedOption {
	selected := normalizeFeed(defaultFeed)
	options := []FeedOption{
		{Value: "HOME", Label: "Home"},
		{Value: "AWAY", Label: "Away"},
		{Value: "NATIONAL", Label: "National"},
		{Value: "COMPOSITE", Label: "Composite"},
	}
	for i := range options {
		options[i].Selected = options[i].Value == selected
		options[i].Channel = channels[options[i].Value]
	}
	return options
}

func resolveGameSportID(game mlb.Game, fallbackSportID int) int {
	if game.SportID != 0 {
		return game.SportID
	}
	if fallbackSportID != 0 {
		return fallbackSportID
	}
	if game.Teams.Home.Team.SportID != 0 {
		return game.Teams.Home.Team.SportID
	}
	if game.Teams.Away.Team.SportID != 0 {
		return game.Teams.Away.Team.SportID
	}
	return 0
}

func preferredFeedForGame(game mlb.Game, fallbackSportID int, defaultFeed string, favoriteTeamID int) string {
	selected := normalizeFeed(defaultFeed)
	if favoriteTeamID <= 0 {
		return selected
	}
	sportID := resolveGameSportID(game, fallbackSportID)
	if isFavoriteTeamForGame(sportID, game.Teams.Home.Team, favoriteTeamID) {
		return "HOME"
	}
	if isFavoriteTeamForGame(sportID, game.Teams.Away.Team, favoriteTeamID) {
		return "AWAY"
	}
	return selected
}

func isFavoriteTeamForGame(gameSportID int, team mlb.Team, favoriteTeamID int) bool {
	if favoriteTeamID <= 0 {
		return false
	}
	if team.ID == favoriteTeamID {
		return true
	}

	if gameSportID == 0 {
		gameSportID = team.SportID
	}

	if (gameSportID == mlb.SportAAA || gameSportID == mlb.SportAA) && team.ParentOrgID == favoriteTeamID {
		return true
	}

	return false
}

func buildGameCards(games []mlb.Game, dashboardSportID int, spoilerMode bool, defaultFeed string, favoriteTeamID int, linkType, timezone, timeFormat, baseURL string, blackouts map[int]bool, vpnAvailable, vpnConnected, hideBlackedOut bool) []GameCardData {
	if len(games) == 0 {
		return nil
	}

	resolvedLinkType := normalizeLinkType(linkType)
	out := make([]GameCardData, 0, len(games))
	for _, game := range games {
		if hideBlackedOut && blackouts[game.GamePk] {
			continue
		}
		formattedGameTime, timezoneLabel, normalizedTimeFormat, scheduledStartISO := scheduledTimeFields(game.GameDate, timezone, timeFormat)
		showScore := !spoilerMode && (game.Status.AbstractGameState == "Live" || game.Status.AbstractGameState == "Final")
		var awayChannel, homeChannel, nationalChannel string
		for _, b := range game.Broadcasts {
			if b.Type != "TV" || b.CallSign == "" {
				continue
			}
			switch {
			case b.IsNational && nationalChannel == "":
				nationalChannel = b.CallSign
			case b.HomeAway == "home" && homeChannel == "":
				homeChannel = b.CallSign
			case b.HomeAway == "away" && awayChannel == "":
				awayChannel = b.CallSign
			}
		}
		channels := map[string]string{
			"HOME":     homeChannel,
			"AWAY":     awayChannel,
			"NATIONAL": nationalChannel,
		}
		sportID := resolveGameSportID(game, dashboardSportID)
		selectedFeed := preferredFeedForGame(game, dashboardSportID, defaultFeed, favoriteTeamID)
		watchPath, watchURL, watchLabel := buildWatchAction(game.GamePk, selectedFeed, "", "", resolvedLinkType)
		multiviewParams := buildPlaybackParams(game.GamePk, selectedFeed, "", "")
		multiviewParams.Set("pad", "on")

		out = append(out, GameCardData{
			GamePk:            game.GamePk,
			GameDate:          game.GameDate,
			FormattedGameTime: formattedGameTime,
			TimezoneLabel:     timezoneLabel,
			TimeFormat:        normalizedTimeFormat,
			ScheduledStartISO: scheduledStartISO,
			Status:            game.Status,
			VenueName:         game.Venue.Name,
			AwayChannel:       awayChannel,
			HomeChannel:       homeChannel,
			NationalChannel:   nationalChannel,
			Away: TeamRowData{
				TeamID:     game.Teams.Away.Team.ID,
				Abbr:       game.Teams.Away.Team.Abbreviation,
				Name:       game.Teams.Away.Team.Name,
				Score:      game.Teams.Away.Score,
				IsWinner:   game.Teams.Away.IsWinner,
				ShowScore:  showScore,
				IsFavorite: isFavoriteTeamForGame(sportID, game.Teams.Away.Team, favoriteTeamID),
			},
			Home: TeamRowData{
				TeamID:     game.Teams.Home.Team.ID,
				Abbr:       game.Teams.Home.Team.Abbreviation,
				Name:       game.Teams.Home.Team.Name,
				Score:      game.Teams.Home.Score,
				IsWinner:   game.Teams.Home.IsWinner,
				ShowScore:  showScore,
				IsFavorite: isFavoriteTeamForGame(sportID, game.Teams.Home.Team, favoriteTeamID),
			},
			FeedOptions:        buildFeedOptions(selectedFeed, channels),
			DefaultFeed:        selectedFeed,
			PlayerURL:          "/player?game_pk=" + strconv.Itoa(game.GamePk) + "&feed=" + url.QueryEscape(selectedFeed),
			WatchURL:           watchURL,
			WatchPath:          watchPath,
			WatchLabel:         watchLabel,
			WatchNewTab:        resolvedLinkType == "stream",
			HighlightsURL:      "/highlights-page?game_pk=" + strconv.Itoa(game.GamePk),
			MultiviewStreamURL: "/transition_media.m3u8?" + multiviewParams.Encode(),
			IsBlackedOut:       blackouts[game.GamePk],
			FreeGame:           game.Flags.FreeGame,
			VPNAvailable:       vpnAvailable,
			VPNConnected:       vpnConnected,
		})
	}
	return out
}

func isHTMXRequest(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true"
}

func isAPIRequest(r *http.Request) bool {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		return true
	}
	return strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json")
}

func redirectTo(w http.ResponseWriter, r *http.Request, location string) {
	if isHTMXRequest(r) {
		w.Header().Set("HX-Redirect", location)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, location, http.StatusSeeOther)
}

func redirectBackOr(w http.ResponseWriter, r *http.Request, fallback string) {
	location := r.Header.Get("Referer")
	if location == "" {
		location = fallback
	}
	redirectTo(w, r, location)
}

func redirectWithQuery(w http.ResponseWriter, r *http.Request, path string, params map[string]string) {
	values := url.Values{}
	for key, value := range params {
		if value != "" {
			values.Set(key, value)
		}
	}
	if encoded := values.Encode(); encoded != "" {
		path += "?" + encoded
	}
	redirectTo(w, r, path)
}

func cacheEntries(h *Handler) []CacheEntry {
	type entryMeta struct {
		Name string
		Key  string
		TTL  time.Duration
	}

	items := []entryMeta{
		{Name: "Schedule", Key: "schedule", TTL: 5 * time.Minute},
		{Name: "Stream URLs", Key: "stream", TTL: 4 * time.Hour},
		{Name: "Blackouts", Key: "blackouts", TTL: time.Hour},
		{Name: "Highlights", Key: "highlights", TTL: 30 * time.Minute},
		{Name: "Entitlements", Key: "entitlements", TTL: 24 * time.Hour},
		{Name: "EPG", Key: "epg", TTL: 10 * time.Minute},
	}

	cacheDir := filepath.Join(h.cfg.DataDir, "cache")
	result := make([]CacheEntry, 0, len(items))
	for _, item := range items {
		entry := CacheEntry{
			Name: item.Name,
			Key:  item.Key,
			TTL:  item.TTL.String(),
		}
		if updatedAt, ok := cache.New(cacheDir, item.TTL).UpdatedAt(item.Key); ok {
			entry.UpdatedAt = formatDateTimeForDisplay(updatedAt, h.cfg.Timezone, h.cfg.TimeFormat)
		}
		result = append(result, entry)
	}
	return result
}

func clearCacheEntries(h *Handler, key string) error {
	cacheDir := filepath.Join(h.cfg.DataDir, "cache")
	if key != "" {
		return cache.New(cacheDir, time.Minute).Delete(key)
	}

	for _, entry := range cacheEntries(h) {
		if err := cache.New(cacheDir, time.Minute).Delete(entry.Key); err != nil {
			return err
		}
	}
	return nil
}

func vpnViewData(h *Handler) VPNViewData {
	state := string(h.vpnMgr.StatusValue())
	view := VPNViewData{
		State:          state,
		Connected:      h.vpnMgr.StatusValue() == vpnpkg.StatusConnected,
		HasConfig:      h.vpnMgr.HasConfig(),
		HasCredentials: h.vpnMgr.HasCredentials(),
		Protocol:       strings.ToUpper(h.vpnMgr.Protocol()),
		Interface:      h.vpnMgr.InterfaceName(),
		KillSwitch:     h.cfg.VPNKillSwitch,
		RecentLog:      h.vpnMgr.RecentLog(20),
	}

	switch h.vpnMgr.StatusValue() {
	case vpnpkg.StatusConnected:
		view.StatusClass = "bg-emerald-500"
	case vpnpkg.StatusConnecting:
		view.StatusClass = "bg-amber-400"
	case vpnpkg.StatusError:
		view.StatusClass = "bg-rose-500"
	default:
		view.StatusClass = "bg-slate-500"
	}
	return view
}
