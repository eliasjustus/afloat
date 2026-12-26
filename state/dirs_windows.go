package state

import (
	"os"
	"path/filepath"
)

// DefaultDirs are in the folder that Windows has for what programs keep on
// this computer.
func DefaultDirs(home string) Dirs {
	own := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(own) {
		own = filepath.Join(home, "AppData", "Local")
	}
	own = filepath.Join(own, "Afloat")
	return Dirs{State: filepath.Join(own, "State"), Cache: filepath.Join(own, "Cache"), Data: filepath.Join(own, "Data")}
}
