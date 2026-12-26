package state

import (
	"os"
	"path/filepath"
)

// folder is the player's own folder in each place.
const folder = "afloat"

// DefaultDirs resolves the folders from the XDG variables, falling back to
// ~/.local/state, ~/.cache and ~/.local/share.
func DefaultDirs(home string) Dirs {
	dir := func(env, fallback string) string {
		if d := os.Getenv(env); filepath.IsAbs(d) {
			return filepath.Join(d, folder)
		}
		return filepath.Join(home, fallback, folder)
	}
	return Dirs{State: dir("XDG_STATE_HOME", filepath.Join(".local", "state")), Cache: dir("XDG_CACHE_HOME", ".cache"),
		Data: dir("XDG_DATA_HOME", filepath.Join(".local", "share"))}
}
