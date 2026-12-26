// Package login has an installed Afloat start when the listener logs in: a copy
// of its entry in the app menu lies in the desktop's autostart folder.
package login

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"afloat/internal/programs"
	"afloat/state"
)

// Entry is Afloat's entry in the app menu, and the one that starts it.
type Entry struct{ Menu, Start string }

// Usual is where tools/install puts them.
func Usual(home string) Entry {
	dir := func(name, usual string) string {
		if d := os.Getenv(name); filepath.IsAbs(d) {
			return d
		}
		return filepath.Join(home, usual)
	}
	return Entry{filepath.Join(dir("XDG_DATA_HOME", ".local/share"), "applications", "afloat.desktop"),
		filepath.Join(dir("XDG_CONFIG_HOME", ".config"), "autostart", "afloat.desktop")}
}

// Installed says that the menu's entry opens the program self, or the starter
// that leads to it, and not another Afloat: only then is there something to
// start.
func (e Entry) Installed(self string) bool {
	raw, err := os.ReadFile(e.Menu)
	if err != nil {
		return false
	}
	its, err := filepath.EvalSymlinks(programs.Opens(raw))
	mine, failed := filepath.EvalSymlinks(self)
	return err == nil && failed == nil && (its == mine || its == programs.StarterOf(mine))
}

// On says that it starts.
func (e Entry) On() bool {
	raw, err := os.ReadFile(e.Start)
	return err == nil && !strings.Contains("\n"+string(raw), "\nHidden=true")
}

// Set has it start, or no longer.
func (e Entry) Set(on bool) error {
	if !on {
		if err := os.Remove(e.Start); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	raw, err := os.ReadFile(e.Menu)
	if err != nil {
		return err
	}
	return state.WriteAtomic(e.Start, raw)
}
