package stream

import (
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func EncodeSegmentURL(rawURL string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(rawURL))
}

func DecodeSegmentURL(encoded string) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("decode segment URL: %w", err)
	}
	return string(b), nil
}

func RewriteMasterPlaylist(body, baseURL, upstreamBase, params string) string {
	base, _ := url.Parse(upstreamBase)

	var out strings.Builder
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#EXT-X-MEDIA:") && strings.Contains(trimmed, `URI="`) {
			out.WriteString(rewriteMediaURI(trimmed, base, baseURL, params))
		} else if isURLLine(trimmed) {
			abs := resolveURL(base, trimmed)
			encoded := EncodeSegmentURL(abs)
			fmt.Fprintf(&out, "%s/playlist.m3u8?u=%s&%s", baseURL, encoded, params)
		} else {
			out.WriteString(line)
		}
		if i < len(lines)-1 {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

type masterVariant struct {
	InfoLine  string
	URILine   string
	Bandwidth int
	Width     int
	Height    int
	FrameRate float64
}

func FilterMasterPlaylist(body, quality string) string {
	quality = strings.ToLower(strings.TrimSpace(quality))
	if quality == "" || quality == "auto" || quality == "adaptive" {
		return body
	}

	hasTrailingNewline := strings.HasSuffix(body, "\n")
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	preserved := make([]string, 0, len(lines))
	var variants []masterVariant

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#EXT-X-STREAM-INF:") && i+1 < len(lines) {
			variants = append(variants, parseMasterVariant(trimmed, lines[i+1]))
			i++
			continue
		}
		preserved = append(preserved, line)
	}

	selected := selectMasterVariant(variants, quality)
	if selected < 0 {
		return body
	}

	out := append(preserved, variants[selected].InfoLine, variants[selected].URILine)
	filtered := strings.Join(out, "\n")
	if hasTrailingNewline {
		filtered += "\n"
	}
	return filtered
}

func parseMasterVariant(infoLine, uriLine string) masterVariant {
	variant := masterVariant{
		InfoLine: infoLine,
		URILine:  uriLine,
	}

	for _, part := range strings.Split(strings.TrimPrefix(infoLine, "#EXT-X-STREAM-INF:"), ",") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "BANDWIDTH=") {
			variant.Bandwidth, _ = strconv.Atoi(strings.TrimPrefix(part, "BANDWIDTH="))
			continue
		}
		if strings.HasPrefix(part, "RESOLUTION=") {
			res := strings.TrimPrefix(part, "RESOLUTION=")
			if dims := strings.SplitN(res, "x", 2); len(dims) == 2 {
				variant.Width, _ = strconv.Atoi(dims[0])
				variant.Height, _ = strconv.Atoi(dims[1])
			}
			continue
		}
		if strings.HasPrefix(part, "FRAME-RATE=") {
			variant.FrameRate, _ = strconv.ParseFloat(strings.TrimPrefix(part, "FRAME-RATE="), 64)
		}
	}

	return variant
}

func selectMasterVariant(variants []masterVariant, quality string) int {
	if len(variants) == 0 {
		return -1
	}
	if quality == "best" {
		best := 0
		for i := 1; i < len(variants); i++ {
			bestHeight := variants[best].Height
			if bestHeight == 0 {
				bestHeight = variants[best].Width
			}
			candidateHeight := variants[i].Height
			if candidateHeight == 0 {
				candidateHeight = variants[i].Width
			}

			if candidateHeight != bestHeight {
				if candidateHeight > bestHeight {
					best = i
				}
				continue
			}

			bestFrameRate := variants[best].FrameRate
			candidateFrameRate := variants[i].FrameRate
			if candidateFrameRate != bestFrameRate {
				if candidateFrameRate > bestFrameRate {
					best = i
				}
				continue
			}

			if variants[i].Bandwidth > variants[best].Bandwidth {
				best = i
			}
		}
		return best
	}
	if quality == "worst" {
		best := 0
		for i := 1; i < len(variants); i++ {
			if variants[i].Bandwidth > 0 && (variants[best].Bandwidth == 0 || variants[i].Bandwidth < variants[best].Bandwidth) {
				best = i
			}
		}
		return best
	}

	targetHeight, prefer60 := qualityTarget(quality)
	if targetHeight == 0 {
		return -1
	}

	best := -1
	bestScore := math.MaxFloat64
	bestBandwidth := -1
	for i, variant := range variants {
		height := float64(variant.Height)
		if height == 0 && variant.Width > 0 {
			height = float64(variant.Width)
		}

		score := math.Abs(height-float64(targetHeight)) * 100
		if prefer60 {
			if variant.FrameRate >= 50 {
				score -= 25
			} else if variant.FrameRate > 0 {
				score += 25
			}
		}

		if best == -1 || score < bestScore || (score == bestScore && variant.Bandwidth > bestBandwidth) {
			best = i
			bestScore = score
			bestBandwidth = variant.Bandwidth
		}
	}
	return best
}

func qualityTarget(quality string) (height int, prefer60 bool) {
	switch quality {
	case "1080p60":
		return 1080, true
	case "720p60":
		return 720, true
	case "720p":
		return 720, false
	case "540p":
		return 540, false
	case "504p":
		return 504, false
	case "360p":
		return 360, false
	case "288p":
		return 288, false
	case "216p":
		return 216, false
	case "180p":
		return 180, false
	default:
		return 0, false
	}
}

func rewriteMediaURI(line string, base *url.URL, baseURL, params string) string {
	start := strings.Index(line, `URI="`)
	if start < 0 {
		return line
	}
	start += len(`URI="`)
	end := strings.Index(line[start:], `"`)
	if end < 0 {
		return line
	}
	end += start
	rawURI := line[start:end]
	abs := resolveURL(base, rawURI)
	encoded := EncodeSegmentURL(abs)
	localURI := fmt.Sprintf("%s/playlist.m3u8?u=%s&%s", baseURL, encoded, params)
	return line[:start] + localURI + line[end:]
}

func RewriteVariantPlaylist(body, baseURL, upstreamBase, cdnToken string) string {
	base, _ := url.Parse(upstreamBase)

	var out strings.Builder
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.Contains(trimmed, "#EXT-X-KEY") && strings.Contains(trimmed, `URI="`) {
			rewritten := rewriteKeyURI(trimmed, base, baseURL, cdnToken)
			out.WriteString(rewritten)
		} else if isURLLine(trimmed) {
			abs := resolveURL(base, trimmed)
			encoded := EncodeSegmentURL(abs)
			fmt.Fprintf(&out, "%s/segment.ts?u=%s&cdn_token=%s", baseURL, encoded, cdnToken)
		} else {
			out.WriteString(line)
		}
		if i < len(lines)-1 {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func rewriteKeyURI(line string, base *url.URL, baseURL, cdnToken string) string {
	start := strings.Index(line, `URI="`)
	if start < 0 {
		return line
	}
	start += len(`URI="`)
	end := strings.Index(line[start:], `"`)
	if end < 0 {
		return line
	}
	end += start
	rawURI := line[start:end]
	abs := resolveURL(base, rawURI)
	encoded := EncodeSegmentURL(abs)
	localURI := fmt.Sprintf("%s/key?u=%s&cdn_token=%s", baseURL, encoded, cdnToken)
	return line[:start] + localURI + line[end:]
}

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

func ProxySegment(w http.ResponseWriter, r *http.Request, upstreamURL, cdnToken string, doer HTTPDoer) error {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, upstreamURL, nil)
	if err != nil {
		return err
	}
	if v := r.Header.Get("Range"); v != "" {
		req.Header.Set("Range", v)
	}
	if cdnToken != "" {
		req.Header.Set("x-cdn-token", cdnToken)
	}

	resp, err := doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	w.Header().Set("Content-Type", "video/MP2T")
	if v := resp.Header.Get("Content-Length"); v != "" {
		w.Header().Set("Content-Length", v)
	}
	w.WriteHeader(resp.StatusCode)
	_, err = io.Copy(w, resp.Body)
	return err
}

func ProxyKey(w http.ResponseWriter, r *http.Request, upstreamURL, cdnToken string, doer HTTPDoer) error {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, upstreamURL, nil)
	if err != nil {
		return err
	}
	if cdnToken != "" {
		req.Header.Set("x-cdn-token", cdnToken)
	}
	resp, err := doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(resp.StatusCode)
	_, err = io.Copy(w, resp.Body)
	return err
}

func ProxyPlaylist(r *http.Request, upstreamURL, cdnToken string, doer HTTPDoer) (string, error) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, upstreamURL, nil)
	if err != nil {
		return "", err
	}
	if cdnToken != "" {
		req.Header.Set("x-cdn-token", cdnToken)
	}
	resp, err := doer.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("upstream returned %d for %s", resp.StatusCode, upstreamURL)
	}
	body, err := io.ReadAll(resp.Body)
	return string(body), err
}

func RandomPadCount() int {
	return rand.Intn(1800) + 900 // 900–2699 segments × 4s = 1–3 hours
}

func PadVariantPlaylist(body string, padCount int) string {
	if padCount <= 0 {
		return body
	}
	const endTag = "#EXT-X-ENDLIST"
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[len(lines)-1]) != endTag {
		return body
	}
	lastSeg := ""
	for i := len(lines) - 2; i >= 0; i-- {
		if !strings.HasPrefix(strings.TrimSpace(lines[i]), "#") && strings.TrimSpace(lines[i]) != "" {
			lastSeg = lines[i]
			break
		}
	}
	if lastSeg == "" {
		return body
	}
	lines = lines[:len(lines)-1]
	for i := 0; i < padCount; i++ {
		lines = append(lines, "#EXT-X-DISCONTINUITY")
		lines = append(lines, "#EXTINF:4.00000,")
		lines = append(lines, lastSeg)
	}
	lines = append(lines, endTag)
	return strings.Join(lines, "\n") + "\n"
}

func InjectVODHeaders(body string) string {
	if strings.Contains(body, "#EXT-X-PLAYLIST-TYPE:VOD") {
		return body
	}

	lines := strings.Split(body, "\n")
	out := make([]string, 0, len(lines)+2)
	hasEndList := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "#EXTM3U" {
			out = append(out, line, "#EXT-X-PLAYLIST-TYPE:VOD")
			continue
		}
		if trimmed == "#EXT-X-ENDLIST" {
			hasEndList = true
		}
		out = append(out, line)
	}
	if !hasEndList {
		out = append(out, "#EXT-X-ENDLIST")
	}
	return strings.Join(out, "\n")
}

func isURLLine(line string) bool {
	if line == "" || strings.HasPrefix(line, "#") {
		return false
	}
	return true
}

func resolveURL(base *url.URL, ref string) string {
	if base == nil {
		return ref
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return base.ResolveReference(r).String()
}

type AudioTrack struct {
	Name     string
	Language string
	Default  bool
}

func ParseAudioTracks(body string) []AudioTrack {
	var tracks []AudioTrack
	seen := map[string]bool{}
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#EXT-X-MEDIA:") {
			continue
		}
		attrs := parseMediaAttrs(trimmed)
		if strings.ToUpper(attrs["TYPE"]) != "AUDIO" {
			continue
		}
		name := attrs["NAME"]
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		tracks = append(tracks, AudioTrack{
			Name:     name,
			Language: attrs["LANGUAGE"],
			Default:  strings.ToUpper(attrs["DEFAULT"]) == "YES",
		})
	}
	return tracks
}

func FilterAudioTrack(body, trackName string) string {
	if trackName == "" {
		return body
	}
	if strings.EqualFold(trackName, "none") {
		return stripAudioTracks(body)
	}
	tracks := ParseAudioTracks(body)
	found := false
	for _, t := range tracks {
		if strings.EqualFold(t.Name, trackName) {
			found = true
			break
		}
	}
	if !found {
		return body
	}

	lines := strings.Split(body, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#EXT-X-MEDIA:") {
			continue
		}
		attrs := parseMediaAttrs(trimmed)
		if strings.ToUpper(attrs["TYPE"]) != "AUDIO" {
			continue
		}
		name := attrs["NAME"]
		isTarget := strings.EqualFold(name, trackName)
		newLine := setMediaAttr(trimmed, "DEFAULT", boolAttr(isTarget))
		newLine = setMediaAttr(newLine, "AUTOSELECT", boolAttr(isTarget))
		lines[i] = newLine
	}
	return strings.Join(lines, "\n")
}

func stripAudioTracks(body string) string {
	lines := strings.Split(body, "\n")
	filtered := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#EXT-X-MEDIA:") {
			attrs := parseMediaAttrs(trimmed)
			if strings.ToUpper(attrs["TYPE"]) == "AUDIO" {
				continue
			}
		}
		if strings.HasPrefix(trimmed, "#EXT-X-STREAM-INF:") {
			filtered = append(filtered, stripAttribute(line, "AUDIO"))
			continue
		}
		filtered = append(filtered, line)
	}
	return strings.Join(filtered, "\n")
}

func stripAttribute(line, key string) string {
	parts := strings.SplitN(line, ":", 2)
	if len(parts) != 2 {
		return line
	}
	prefix := parts[0] + ":"
	attrs := parts[1]
	segments := splitPlaylistAttributes(attrs)
	result := make([]string, 0, len(segments))
	for _, seg := range segments {
		if eq := strings.IndexByte(seg, '='); eq >= 0 {
			if strings.EqualFold(strings.TrimSpace(seg[:eq]), key) {
				continue
			}
		}
		if strings.TrimSpace(seg) != "" {
			result = append(result, seg)
		}
	}
	return prefix + strings.Join(result, ",")
}

func boolAttr(v bool) string {
	if v {
		return "YES"
	}
	return "NO"
}

func parseMediaAttrs(line string) map[string]string {
	attrs := map[string]string{}
	raw := line
	if idx := strings.Index(line, ":"); idx >= 0 {
		raw = line[idx+1:]
	}
	inQuote := false
	cur := strings.Builder{}
	for _, ch := range raw + "," {
		switch {
		case ch == '"':
			inQuote = !inQuote
			cur.WriteRune(ch)
		case ch == ',' && !inQuote:
			part := cur.String()
			if eq := strings.IndexByte(part, '='); eq >= 0 {
				key := strings.TrimSpace(part[:eq])
				val := strings.Trim(strings.TrimSpace(part[eq+1:]), `"`)
				attrs[key] = val
			}
			cur.Reset()
		default:
			cur.WriteRune(ch)
		}
	}
	return attrs
}

func setMediaAttr(line, key, value string) string {
	upper := strings.ToUpper(key)
	parts := strings.SplitN(line, ":", 2)
	if len(parts) != 2 {
		return line
	}
	prefix := parts[0] + ":"
	attrs := parts[1]

	segments := splitPlaylistAttributes(attrs)
	replaced := false
	result := make([]string, 0, len(segments))
	for _, seg := range segments {
		if seg == "" {
			continue
		}
		if eq := strings.IndexByte(seg, '='); eq >= 0 {
			k := strings.TrimSpace(seg[:eq])
			if strings.ToUpper(k) == upper {
				result = append(result, key+"="+value)
				replaced = true
				continue
			}
		}
		result = append(result, seg)
	}
	if !replaced {
		result = append(result, key+"="+value)
	}
	return prefix + strings.Join(result, ",")
}

func splitPlaylistAttributes(attrs string) []string {
	inQuote := false
	cur := strings.Builder{}
	segments := []string{}
	for _, ch := range attrs + "," {
		switch {
		case ch == '"':
			inQuote = !inQuote
			cur.WriteRune(ch)
		case ch == ',' && !inQuote:
			segments = append(segments, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(ch)
		}
	}
	return segments
}
