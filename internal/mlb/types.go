package mlb

import "time"

const (
	SportMLB          = 1
	SportAAA          = 11
	SportAA           = 12
	SportHighA        = 13
	SportSingleA      = 14
	SportAFL          = 16
	SportWinterLeague = 23
	SportLIDOM        = 131 // Dominican Winter League
	SportLMP          = 132 // Mexican Pacific League
)

const (
	MarketHome     = "H"
	MarketAway     = "A"
	MarketNational = "N"
)

type Game struct {
	GamePk     int         `json:"gamePk"`
	GameDate   time.Time   `json:"gameDate"`
	Status     GameStatus  `json:"status"`
	Teams      GameTeams   `json:"teams"`
	Venue      Venue       `json:"venue"`
	Content    Content     `json:"content"`
	Broadcasts []Broadcast `json:"broadcasts"`
	SportID    int         `json:"sportId"`
	Flags      GameFlags   `json:"flags"`
}

type GameStatus struct {
	AbstractGameState string `json:"abstractGameState"` // Preview, Live, Final
	DetailedState     string `json:"detailedState"`
	StatusCode        string `json:"statusCode"`
	Reason            string `json:"reason"`
}

type GameTeams struct {
	Home TeamRecord `json:"home"`
	Away TeamRecord `json:"away"`
}

type TeamRecord struct {
	Team         Team `json:"team"`
	Score        int  `json:"score"`
	IsWinner     bool `json:"isWinner"`
	LeagueRecord struct {
		Wins   int `json:"wins"`
		Losses int `json:"losses"`
	} `json:"leagueRecord"`
}

type Team struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Abbreviation string `json:"abbreviation"`
	TeamName     string `json:"teamName"`
	ShortName    string `json:"shortName"`
	SportID      int    `json:"sportId"`
	ParentOrgID  int    `json:"parentOrgId"`
	LocationName string `json:"locationName"`
}

type Venue struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	City     string `json:"city"`
	TimeZone struct {
		ID     string `json:"id"`
		Offset int    `json:"offset"`
	} `json:"timeZone"`
}

type Content struct {
	Link  string `json:"link"`
	Media struct {
		EPG []EPGEntry `json:"epg"`
	} `json:"media"`
	Highlights struct {
		Highlights struct {
			Items []HighlightItem `json:"items"`
		} `json:"highlights"`
	} `json:"highlights"`
}

type GameFlags struct {
	FreeGame bool `json:"freeGame"`
}

type EPGEntry struct {
	Title string      `json:"title"` // e.g. "MLBTV", "Audio"
	Items []MediaItem `json:"items"`
}

type MediaItem struct {
	ID            string `json:"id"`
	ContentID     string `json:"contentId"`
	MediaID       string `json:"mediaId"`
	MediaState    string `json:"mediaState"` // MEDIA_ON, MEDIA_OFF, MEDIA_ARCHIVE
	Title         string `json:"title"`
	FeedType      string `json:"feedType"` // HOME, AWAY, NATIONAL, COMPOSITE
	MediaFeedType string `json:"mediaFeedType"`
	CallLetters   string `json:"callLetters"`
	Language      string `json:"language"`
	Type          string `json:"type"` // TV, RADIO
}

type Broadcast struct {
	ID                    int    `json:"id"`
	Name                  string `json:"name"`
	Type                  string `json:"type"` // "TV", "AM", "FM"
	Language              string `json:"language"`
	Market                string `json:"market"` // H, A, N (legacy field)
	IsNational            bool   `json:"isNational"`
	CallSign              string `json:"callSign"`
	MediaID               string `json:"mediaId"`
	HomeAway              string `json:"homeAway"` // "home", "away"
	AvailableForStreaming bool   `json:"availableForStreaming"`
	MediaState            struct {
		MediaStateCode string `json:"mediaStateCode"` // MEDIA_ON, MEDIA_ARCHIVE, MEDIA_OFF
	} `json:"mediaState"`
}

type HighlightItem struct {
	ID          string              `json:"id"`
	Title       string              `json:"title"`
	Description string              `json:"blurb"`
	Duration    string              `json:"duration"`
	Playbacks   []HighlightPlayback `json:"playbacks"`
	Image       struct {
		Cuts []struct {
			AspectRatio string `json:"aspectRatio"`
			Width       int    `json:"width"`
			URL         string `json:"src"`
		} `json:"cuts"`
	} `json:"image"`
}

type HighlightPlayback struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type Session struct {
	Token        string    `json:"token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	DeviceID     string    `json:"device_id"`
	SessionID    string    `json:"session_id"`
	ExpiresAt    time.Time `json:"expires_at"`
	Entitlements []string  `json:"entitlements"` // e.g. ["MLBALL","MiLBALL","SUBSCRIBERVOD"]
}

type StreamURL struct {
	URL      string `json:"url"`
	MediaID  string `json:"media_id"`
	FeedType string `json:"feed_type"`
	CDNToken string `json:"cdn_token"` // x-cdn-token required for all CDN requests
}

type SkipMarker struct {
	StartSec float64
	EndSec   float64
	Type     string // "ad", "break", "preshow", "postshow"
}

type Entitlement struct {
	Code string `json:"code"`
}

type BlackoutGame struct {
	GamePk     int       `json:"game_pk"`
	BlackedOut bool      `json:"blacked_out"`
	ExpiresAt  time.Time `json:"expires_at"`
}
