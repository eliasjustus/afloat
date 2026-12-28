package lyrics

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLines(t *testing.T) {
	const ms = time.Millisecond
	got := Lines("[ar: Someone]\r\n[00:10.50] Second\r\n[00:02.5]First\n\n[00:20][00:05.123] Twice \n[1:75:00]\nno time\n[xx:10.00]none\n[120:00.00]")
	want := []Line{{2500 * ms, "First"}, {5123 * ms, "Twice"}, {10500 * ms, "Second"}, {20 * time.Second, "Twice"}, {135 * time.Second, ""}, {2 * time.Hour, ""}}
	if !slices.Equal(got, want) {
		t.Errorf("%v", got)
	}
}

func TestLinesComeSooner(t *testing.T) {
	for text, want := range map[string]time.Duration{"[offset:+2000]\n[00:10.00]a": 8 * time.Second, "[ar:x]\n[Offset: -500]\n[00:10.00]a": 10500 * time.Millisecond,
		"[00:01.00]a\n[offset:2000]": 0, "[offset:]\n[00:10.00]a": 10 * time.Second} {
		if got := Lines(text); len(got) != 1 || got[0].At != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

// Anybody can write what is looked up: a line with thousands of times would
// fill the memory.
func TestLinesStaySmall(t *testing.T) {
	letters := 0
	all := Lines(strings.Repeat("[0:1]", 10000) + strings.Repeat("a", 10000))
	for _, l := range all {
		letters += len(l.Text)
	}
	if letters > 2<<20 || len(all) == 0 {
		t.Errorf("%d lines, %d MB", len(all), letters>>20)
	}
	if n := len(Lines(strings.Repeat("[0:1]", 50000) + "a")); n > 10000 {
		t.Errorf("%d lines", n)
	}
	if n := len(Lines(strings.Repeat("[00:01.00]One line of many\n", 3000))); n != 3000 {
		t.Errorf("only %d lines of a long song", n)
	}
}
