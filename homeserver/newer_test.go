package homeserver

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Whoever goes back to an older Afloat doesn't lose the server by it.
func TestOneOfANewerAfloat(t *testing.T) {
	for text, stays := range map[string]bool{`{"version":2}`: true, `{"version":2,"servers":[{"token":"secret-value"}],"user":7}`: true,
		`{"version":1,"token":"secret-value"}`: false, "{": false, "": false} {
		file := filepath.Join(t.TempDir(), "server.json")
		os.WriteFile(file, []byte(text), 0o600)
		c, err := Open(file, slog.New(slog.DiscardHandler))
		if err == nil || strings.Contains(err.Error(), "newer Afloat") != stays || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", text, err)
		}
		if address, _, _ := c.State(); address != "" {
			t.Errorf("%s: connected to %s", text, address)
		}
		if c.Kept() != stays {
			t.Errorf("%s: kept %v", text, c.Kept())
		}
		if is, err := os.ReadFile(file); stays && string(is) != text || !stays && err == nil {
			t.Errorf("%s: it holds %q now", text, is)
		}
		if err := c.Leave(); err != nil || c.Kept() {
			t.Errorf("%s: %v", text, err)
		}
		if _, err := os.Stat(file); err == nil {
			t.Errorf("%s: it is there after leaving", text)
		}
	}
}
