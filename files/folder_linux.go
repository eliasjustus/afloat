package files

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// Music is the desktop's music folder, "" where there is none.
func Music() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		config = filepath.Join(home, ".config")
	}
	if f, err := os.Open(filepath.Join(config, "user-dirs.dirs")); err == nil {
		defer f.Close()
		for lines := bufio.NewScanner(f); lines.Scan(); {
			if v, ok := strings.CutPrefix(strings.TrimSpace(lines.Text()), "XDG_MUSIC_DIR="); ok {
				v = strings.Trim(v, `"`)
				if rest, ok := strings.CutPrefix(v, "$HOME"); ok {
					v = home + rest
				}
				if v = filepath.Clean(v); filepath.IsAbs(v) && v != filepath.Clean(home) { // the home itself: switched off
					return v
				}
				return ""
			}
		}
	}
	return filepath.Join(home, "Music")
}
