package library

import "testing"

func TestTitleIsOneLine(t *testing.T) {
	if got := Short("  One\n▶ Two\r\x1b[2J\tThree  "); got != "One ▶ Two  [2J Three" {
		t.Errorf("%q", got)
	}
}
