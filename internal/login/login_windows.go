// Package login has an installed Afloat start when the listener logs in: its
// starter stands among those that Windows starts then.
package login

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"

	"afloat/internal/programs"
)

const (
	starts = `Software\Microsoft\Windows\CurrentVersion\Run`
	// The task manager's own switch: an entry it has turned off begins with an
	// odd number there.
	turned = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	name   = "Afloat"
)

// Entry is the starter that is started.
type Entry struct{ Starter string }

// Usual is where a download is put.
func Usual(home string) Entry {
	return Entry{filepath.Join(string(programs.Usual(home).Folder), programs.StarterFile)}
}

// Installed says that the starter leads to the program self.
func (e Entry) Installed(self string) bool {
	mine, err := filepath.EvalSymlinks(self)
	if err != nil {
		return false
	}
	of := programs.StarterOf(mine)
	is, err := os.Stat(e.Starter)
	its, failed := os.Stat(of)
	return of != "" && err == nil && failed == nil && os.SameFile(is, its)
}

func (e Entry) command() string { return `"` + e.Starter + `" window` }

// On says that it starts.
func (e Entry) On() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, starts, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	if v, _, err := k.GetStringValue(name); err != nil || !strings.EqualFold(v, e.command()) {
		return false
	}
	t, err := registry.OpenKey(registry.CURRENT_USER, turned, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer t.Close()
	how, _, err := t.GetBinaryValue(name)
	return err != nil || len(how) == 0 || how[0]&1 == 0
}

// Set has it start, or no longer.
func (e Entry) Set(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, starts, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(name); !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	if t, err := registry.OpenKey(registry.CURRENT_USER, turned, registry.SET_VALUE); err == nil {
		t.DeleteValue(name) // turned on here, it is on
		t.Close()
	}
	return k.SetStringValue(name, e.command())
}
