package epg

import (
	"encoding/xml"
	"fmt"
	"time"

	"github.com/bitsandben/homeplate/internal/mlb"
)

const xmltvTimeFormat = "20060102150405 -0700"

type xmltvDoc struct {
	XMLName           xml.Name         `xml:"tv"`
	GeneratorInfoName string           `xml:"generator-info-name,attr"`
	Channels          []xmltvChannel   `xml:"channel"`
	Programmes        []xmltvProgramme `xml:"programme"`
}

type xmltvChannel struct {
	ID          string `xml:"id,attr"`
	DisplayName string `xml:"display-name"`
}

type xmltvProgramme struct {
	Start   string        `xml:"start,attr"`
	Stop    string        `xml:"stop,attr"`
	Channel string        `xml:"channel,attr"`
	Title   xmltvLangText `xml:"title"`
	Desc    xmltvLangText `xml:"desc"`
}

type xmltvLangText struct {
	Lang string `xml:"lang,attr"`
	Text string `xml:",chardata"`
}

func GenerateXMLTV(games []mlb.Game) ([]byte, error) {
	doc := xmltvDoc{
		GeneratorInfoName: "homeplate",
	}

	seen := map[string]bool{}
	for _, g := range games {
		chID := fmt.Sprintf("mlb-%d", g.GamePk)
		if !seen[chID] {
			doc.Channels = append(doc.Channels, xmltvChannel{
				ID:          chID,
				DisplayName: fmt.Sprintf("%s vs %s", g.Teams.Away.Team.Abbreviation, g.Teams.Home.Team.Abbreviation),
			})
			seen[chID] = true
		}

		prog := xmltvProgramme{
			Start:   g.GameDate.Format(xmltvTimeFormat),
			Stop:    g.GameDate.Add(3 * time.Hour).Format(xmltvTimeFormat),
			Channel: chID,
		}
		prog.Title = xmltvLangText{Lang: "en", Text: fmt.Sprintf("%s @ %s", g.Teams.Away.Team.Name, g.Teams.Home.Team.Name)}
		prog.Desc = xmltvLangText{Lang: "en", Text: fmt.Sprintf("%s at %s — gamePk %d", g.Teams.Away.Team.Name, g.Teams.Home.Team.Name, g.GamePk)}
		doc.Programmes = append(doc.Programmes, prog)
	}

	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), out...), nil
}
