package lyrics

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Line is one line of a song's words, and when it is sung.
type Line struct {
	At   time.Duration
	Text string
}

// More than these no song has. Anybody can write what is looked up, and a line
// with thousands of times is as many lines.
const (
	mostLines = 5000
	mostSung  = 1 << 20 // letters in all of them
)

var offset = regexp.MustCompile(`(?im)^\s*\[offset:\s*([+-]?\d{1,6})\s*\]`)

var stamp = regexp.MustCompile(`^\s*\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)

// Lines reads words with times, in the order they are sung. A line without a
// time (whose words they are, say) is left out, and all come sooner by the
// file's offset.
func Lines(text string) []Line {
	var out []Line
	text = strings.TrimPrefix(text, "\ufeff")
	sooner, sung := time.Duration(0), 0
	if m := offset.FindStringSubmatch(text); m != nil {
		ms, _ := strconv.Atoi(m[1])
		sooner = time.Duration(ms) * time.Millisecond
	}
rows:
	for row := range strings.Lines(text) {
		var at []time.Duration
		for {
			m := stamp.FindStringSubmatch(row)
			if m == nil {
				break
			}
			row = row[len(m[0]):]
			minutes, _ := strconv.Atoi(m[1])
			seconds, _ := strconv.Atoi(m[2])
			part, _ := strconv.Atoi((m[3] + "000")[:3]) // .5 is half a second
			at = append(at, time.Duration(minutes)*time.Minute+time.Duration(seconds)*time.Second+time.Duration(part)*time.Millisecond)
		}
		for _, t := range at {
			line := Line{max(0, t-sooner), strings.TrimSpace(row)}
			if sung += len(line.Text); len(out) == mostLines || sung > mostSung {
				break rows
			}
			out = append(out, line)
		}
	}
	slices.SortStableFunc(out, func(a, b Line) int { return int(a.At - b.At) })
	return out
}
