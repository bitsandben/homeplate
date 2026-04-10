package web

import (
	"embed"
	"io/fs"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/bitsandben/homeplate/internal/config"
	"github.com/bitsandben/homeplate/internal/mlb"
	"github.com/bitsandben/homeplate/internal/vpn"
	"github.com/bitsandben/homeplate/internal/web/handlers"
)

//go:embed static templates
var embedFS embed.FS

type Server struct {
	router    *chi.Mux
	cfg       *config.Config
	mlbClient *mlb.Client
	vpnMgr    *vpn.Manager
}

func NewServer(cfg *config.Config) *Server {
	mlbClient := mlb.NewClient(nil, cfg.DataDir, cfg.Debug)
	mlbClient.LoadSession()

	vpnMgr := vpn.New()
	if err := vpnMgr.Load(cfg.DataDir); err != nil {
		log.Printf("vpn: failed to load existing config: %v", err)
	}
	vpnMgr.OnConnectHTTP(func(c *http.Client) {
		mlbClient.SetHTTPClient(c)
	})
	vpnMgr.OnDisconnect(func() {
		mlbClient.SetHTTPClient(nil)
	})

	s := &Server{
		router:    chi.NewRouter(),
		cfg:       cfg,
		mlbClient: mlbClient,
		vpnMgr:    vpnMgr,
	}
	if err := handlers.InitTemplates(embedFS); err != nil {
		log.Fatalf("init templates: %v", err)
	}
	s.setupRoutes()
	return s
}

func (s *Server) setupRoutes() {
	r := s.router

	r.Use(chimw.Logger)
	r.Use(chimw.Recoverer)
	r.Use(corsMiddleware(s.cfg))
	r.Use(gzipMiddleware)
	if s.cfg.ProtectKey != "" {
		r.Use(protectionMiddleware(s.cfg.ProtectKey))
	}

	staticFS, _ := fs.Sub(embedFS, "static")
	r.Handle("/static/*", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))

	r.Get("/favicon.svg", handlers.FaviconHandler(embedFS))

	h := handlers.New(s.mlbClient, s.cfg, embedFS, s.vpnMgr)

	r.Get("/entitlements", h.Entitlements)
	r.Get("/schedule", h.Schedule)
	r.Get("/highlights", h.Highlights)
	r.Get("/api/player/stream-status", h.PlayerStreamStatus)
	r.Get("/api/comskip", h.ComskipMarkers)
	r.Get("/api/watch-progress", h.WatchProgressGet)
	r.Get("/api/inning-seek", h.InningSeekOffset)
	r.Post("/api/watch-progress", h.WatchProgressSet)
	r.Delete("/api/watch-progress", h.WatchProgressDelete)

	r.Get("/master.m3u8", h.MasterPlaylist)
	r.Get("/transition.m3u8", h.TransitionPlaylist)
	r.Get("/transition_media.m3u8", h.TransitionVariantPlaylist)
	r.Get("/playlist.m3u8", h.VariantPlaylist)
	r.Get("/internal/waiting/{key}/playlist.m3u8", h.WaitingPlaylist)
	r.Get("/internal/waiting/{key}/segments/{segment}", h.WaitingSegment)
	r.Get("/key", h.Key)
	r.Get("/segment.ts", h.Segment)
	r.Get("/subtitles.vtt", h.Subtitle)
	r.Get("/download.ts", h.Download)
	r.Get("/kodi.strm", h.KodiStrm)
	r.Get("/chromecast", h.Chromecast)
	r.Get("/chromecast.html", h.Chromecast)
	r.Get("/comskip.edl", h.ComskipEDL)
	r.Get("/comskip.txt", h.ComskipTXT)
	r.Get("/stream_finder", h.StreamFinder)
	r.Get("/gamechanger.m3u8", h.GameChangerM3U8)
	r.Get("/gamechangerplaylist.m3u8", h.BigInning)
	r.Get("/big-inning", h.BigInningPage)

	r.Get("/channels.m3u", h.ChannelsM3U)
	r.Get("/guide.xml", h.GuideXML)
	r.Get("/calendar.ics", h.CalendarICS)

	r.Get("/vpn/status", h.VPNStatus)
	r.Post("/vpn/start", h.VPNStart)
	r.Post("/vpn/stop", h.VPNStop)
	r.Post("/vpn/upload", h.VPNUpload)
	r.Post("/vpn/credentials", h.VPNSaveCredentials)
	r.Get("/api/vpn/status", h.VPNStatus)
	r.Post("/api/vpn/start", h.VPNStart)
	r.Post("/api/vpn/stop", h.VPNStop)
	r.Post("/api/vpn/upload", h.VPNUpload)
	r.Post("/api/vpn/credentials", h.VPNSaveCredentials)
	r.Post("/api/vpn/killswitch", h.VPNKillSwitch)

	r.Post("/upload", h.UploadCredentials)
	r.Get("/clearcache", h.ClearCache)
	r.Post("/settings/general", h.SaveGeneralSettings)
	r.Post("/settings/playback", h.SavePlaybackSettings)
	r.Post("/settings/playback/quick", h.QuickPlaybackSetting)
	r.Post("/settings/advanced", h.SaveAdvancedSettings)
	r.Post("/settings/spoiler", h.ToggleSpoiler)
	r.Post("/settings/vpn-killswitch", h.ToggleVPNKillSwitch)

	r.Get("/partials/games", h.GamesPartial)
	r.Get("/partials/vpn-status", h.VPNStatusPartial)
	r.Get("/partials/cache-status", h.CacheStatusPartial)

	r.Get("/", h.Dashboard)
	r.Get("/date/{date}", h.DateDashboard)
	r.Get("/player", h.Player)
	r.Get("/settings", h.Settings)
	r.Get("/highlights-page", h.HighlightsPage)
	r.Get("/multiview", h.MultiviewUI)
	r.Get("/multiview/player", h.MultiviewPlayer)
	r.Post("/multiview/start", h.MultiviewStart)
	r.Post("/multiview/stop", h.MultiviewStop)
	r.Get("/multiview/playlist.m3u8", h.MultiviewPlaylist)
	r.Get("/multiview/assets/{file}", h.MultiviewAsset)
}

func (s *Server) ListenAndServe(addr string) error {
	return http.ListenAndServe(addr, s.router)
}
