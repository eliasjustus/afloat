package signin

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	chromiums = []string{"google-chrome-stable", "google-chrome", "chromium", "chromium-browser", "brave-browser", "brave", "brave-browser-stable",
		"vivaldi-stable", "vivaldi", "microsoft-edge-stable", "microsoft-edge", "opera", "helium", "ungoogled-chromium", "thorium-browser", "google-chrome-beta"}
	foxes = []string{"firefox", "firefox-esr", "librewolf", "zen-browser", "zen", "waterfox", "floorp", "firefox-developer-edition", "firefox-beta", "firefox-nightly", "icecat"}
	// Its cookies are encrypted with a fixed word then (see unsealed).
	chromiumToo = []string{"--password-store=basic"}
)

// called is a program's name.
func called(program string) string { return filepath.Base(program) }

// find is the listener's usual browser if it fits, else one that is there.
func find(ctx context.Context) string {
	if out, err := exec.CommandContext(ctx, "xdg-settings", "get", "default-web-browser").Output(); err == nil {
		if p := opens(strings.TrimSpace(string(out))); p != "" {
			return p
		}
	}
	for _, f := range families {
		for _, k := range f.programs {
			if p, err := exec.LookPath(k); err == nil && filepath.IsAbs(p) {
				return behind(p)
			}
		}
	}
	return ""
}

var snap = regexp.MustCompile(`/snap/bin/[a-z0-9.-]+`)

// behind is the snap that a small script of the system leads to, or p: a snap
// has to be known as one, since it doesn't see every folder.
func behind(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return p
	}
	defer f.Close()
	head := make([]byte, 4096)
	n, _ := io.ReadFull(f, head)
	if at := snap.Find(head[:n]); at != nil && bytes.HasPrefix(head, []byte("#!")) && kind(string(at)) != nil {
		if _, err := os.Stat(string(at)); err == nil {
			return string(at)
		}
	}
	return p
}

// words are those of a desktop entry's command: one with a space stands between quotes.
var words = regexp.MustCompile(`"[^"]*"|\S+`)

// opens is the program of a desktop entry, if it is one of those.
func opens(entry string) string {
	if entry == "" || filepath.Base(entry) != entry {
		return ""
	}
	home, _ := os.UserHomeDir()
	folders := []string{os.Getenv("XDG_DATA_HOME"), filepath.Join(home, ".local", "share")}
	folders = append(folders, filepath.SplitList(os.Getenv("XDG_DATA_DIRS"))...)
	for _, f := range append(folders, "/usr/local/share", "/usr/share") {
		raw, err := os.ReadFile(filepath.Join(f, "applications", entry))
		if f == "" || err != nil {
			continue
		}
		for l := range strings.Lines(string(raw)) {
			line, ok := strings.CutPrefix(l, "Exec=")
			if !ok {
				continue
			}
			// Within quotes may also be a whole command, for a shell.
			for _, w := range append(words.FindAllString(line, -1), strings.Fields(line)...) {
				if w = strings.Trim(w, `"`); kind(w) != nil {
					if p, err := exec.LookPath(w); err == nil && filepath.IsAbs(p) {
						return behind(p)
					}
				}
			}
			break
		}
		return ""
	}
	return ""
}
