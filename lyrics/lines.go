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

var stamp = regexp.MustCompile(`^\s*\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)

// Lines reads words with times, in the order they are sung. A line without a
// time (whose words they are, say) is left out.
func Lines(text string) []Line {
	var out []Line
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
			out = append(out, Line{t, strings.TrimSpace(row)})
		}
	}
	slices.SortStableFunc(out, func(a, b Line) int { return int(a.At - b.At) })
	return out
}
