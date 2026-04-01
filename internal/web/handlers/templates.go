package handlers

import (
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/bitsandben/homeplate/internal/mlb"
)

type TeamRowData struct {
	TeamID     int
	Abbr       string
	Name       string
	Score      int
	IsWinner   bool
	ShowScore  bool
	IsFavorite bool
}

func funcMap() template.FuncMap {
	return template.FuncMap{
		"statusClass": func(state string) string {
			switch strings.ToLower(state) {
			case "live":
				return "live"
			case "final":
				return "final"
			case "delayed":
				return "delayed"
			case "preview":
				return "preview"
			default:
				return "preview"
			}
		},
		"gameStatusLabel": func(s mlb.GameStatus) string {
			switch s.AbstractGameState {
			case "Live":
				return "LIVE"
			case "Final":
				return "FINAL"
			case "Preview":
				if s.DetailedState == "Delayed" {
					return "DELAYED"
				}
				return "PREVIEW"
			default:
				return s.DetailedState
			}
		},
		"teamRow": func(record mlb.TeamRecord, spoilerMode bool, state string) TeamRowData {
			showScore := !spoilerMode && (state == "Live" || state == "Final")
			return TeamRowData{
				TeamID:    record.Team.ID,
				Abbr:      record.Team.Abbreviation,
				Name:      record.Team.Name,
				Score:     record.Score,
				IsWinner:  record.IsWinner,
				ShowScore: showScore,
			}
		},
		"teamLogoURL": func(id int) string {
			if id <= 0 {
				return ""
			}
			return fmt.Sprintf("https://www.mlbstatic.com/team-logos/%d.svg", id)
		},
		"not": func(v any) bool {
			if v == nil {
				return true
			}
			rv := reflect.ValueOf(v)
			switch rv.Kind() {
			case reflect.Bool:
				return !rv.Bool()
			case reflect.Slice, reflect.Map, reflect.Chan, reflect.Array:
				return rv.Len() == 0
			case reflect.String:
				return rv.Len() == 0
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
				return rv.Int() == 0
			case reflect.Ptr, reflect.Interface:
				return rv.IsNil()
			default:
				return false
			}
		},
		"title": func(s string) string {
			if s == "" {
				return ""
			}
			s = strings.ReplaceAll(s, "_", " ")
			return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
		},
		"hasPrefix": strings.HasPrefix,
		"highlightImageURL": func(item mlb.HighlightItem) string {
			for _, cut := range item.Image.Cuts {
				if cut.URL == "" {
					continue
				}
				if cut.AspectRatio == "16:9" {
					return cut.URL
				}
			}
			if len(item.Image.Cuts) > 0 {
				return item.Image.Cuts[0].URL
			}
			return ""
		},
		"highlightPlaybackURL": func(item mlb.HighlightItem) string {
			for _, playback := range item.Playbacks {
				if playback.Name == "mp4Avc" && playback.URL != "" {
					return playback.URL
				}
			}
			if len(item.Playbacks) > 0 {
				return item.Playbacks[0].URL
			}
			return ""
		},
		"slice": func(args ...any) []any { return args },
		"seq": func(start, end int) []int {
			if end < start {
				return nil
			}
			result := make([]int, end-start+1)
			for i := range result {
				result[i] = start + i
			}
			return result
		},
		"dict": func(args ...any) map[string]any {
			m := make(map[string]any)
			for i := 0; i+1 < len(args); i += 2 {
				if k, ok := args[i].(string); ok {
					m[k] = args[i+1]
				}
			}
			return m
		},
		"map": func(args ...any) map[string]any {
			m := make(map[string]any)
			for i := 0; i+1 < len(args); i += 2 {
				if k, ok := args[i].(string); ok {
					m[k] = args[i+1]
				}
			}
			return m
		},
		"parseIntParam": parseIntParam,
	}
}

var tmpl *template.Template

func InitTemplates(fs embed.FS) error {
	var err error
	tmpl, err = template.New("").Funcs(funcMap()).ParseFS(fs,
		"templates/base.html",
		"templates/dashboard.html",
		"templates/player.html",
		"templates/linear_player.html",
		"templates/chromecast.html",
		"templates/highlights.html",
		"templates/multiview.html",
		"templates/settings.html",
		"templates/partials/*.html",
	)
	return err
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, fmt.Sprintf("template %s: %v", name, err), http.StatusInternalServerError)
	}
}

func renderPartial(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, fmt.Sprintf("template %s: %v", name, err), http.StatusInternalServerError)
	}
}

func parseIntParam(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
