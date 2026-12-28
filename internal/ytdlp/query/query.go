// Package query describes yt-dlp lookups shared by the engine and add-ons.
package query

import (
	"cmp"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Way is how yt-dlp is to ask for a song; the zero one leaves that to it.
type Way struct{ format, args string }

// format prefers direct HTTP(S) audio over HLS. From cliamp's player/ytdl.go
// (MIT, © Bjarne Øverli, see NOTICE).
const format = "bestaudio[protocol=https]/bestaudio[protocol=http]/bestaudio[protocol!=m3u8_native][protocol!=m3u8]/bestaudio/best"

// Ways gives the order of lookups. Asking YouTube for one client first
// saves a few seconds. Some addresses give only the first megabyte
// and refuse the rest (HTTP error 403). In December 2026 a fresh address
// usually worked and a playlist always did. The default sometimes failed
// from the first byte, so try it last.
func Ways(page string, cutOff bool) []Way {
	if !strings.HasPrefix(page, "https://www.youtube.com/watch?") {
		return []Way{{}}
	}
	whole := Way{format, "youtube:player_client=visionos;skip=hls,dash,translated_subs"}
	pieces := Way{"bestaudio[protocol^=m3u8]", "youtube:player_client=visionos;skip=dash,translated_subs"}
	if cutOff {
		return []Way{pieces, whole, {}}
	}
	return []Way{whole, pieces, {}}
}

// Args leaves the private batch file last so the caller can fill it in.
func (by Way) Args(file string) []string {
	args := []string{"-f", cmp.Or(by.format, format), "--no-playlist", "--no-warnings", "--socket-timeout", "15",
		"--print", "%(.{url,protocol,http_headers,cookies,duration})j"}
	if by.args != "" {
		args = append(args, "--extractor-args", by.args)
	}
	return append(args, "--batch-file", file)
}

// Answer is still untrusted. The engine checks addresses, headers and cookies.
type Answer struct {
	URL      string            `json:"url"`
	Protocol string            `json:"protocol"`
	Headers  map[string]string `json:"http_headers"`
	Cookies  string            `json:"cookies"`
	Duration float64           `json:"duration"`
}

// Read accepts exactly one stream.
func Read(text string) (Answer, error) {
	text = strings.TrimSpace(text)
	if text == "" || strings.Contains(text, "\n") || len(text) >= 64<<10 {
		return Answer{}, errors.New("yt-dlp: looking up the stream: not one stream")
	}
	var v Answer
	if json.Unmarshal([]byte(text), &v) != nil {
		return Answer{}, errors.New("yt-dlp: looking up the stream: unreadable answer")
	}
	return v, nil
}

func (v Answer) HLS() (bool, error) {
	switch v.Protocol {
	case "http", "https":
		return false, nil
	case "m3u8", "m3u8_native":
		return true, nil
	default:
		return false, errors.New("yt-dlp: looking up the stream: a protocol not played")
	}
}

func (v Answer) Length() time.Duration {
	if v.Duration > 0 && v.Duration < 1e6 {
		return time.Duration(v.Duration * float64(time.Second))
	}
	return 0
}
