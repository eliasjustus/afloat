package lyrics

import (
	"slices"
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
