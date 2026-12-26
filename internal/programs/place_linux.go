package programs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Place is where a downloaded Afloat lives on this computer, and what leads
// there. It is a folder of its own: ~/.local/lib/afloat belongs to
// tools/install, and holds the way back to what was there before.
type Place struct {
	Folder  Folder
	Command string // in the terminal
	Menu    string // the entry in the app menu
	Icon    string
	Login   string // the entry that starts it at login, if the listener wants that
}

// Usual is that place for the listener whose home it is.
func Usual(home string) Place {
	dir := func(name, usual string) string {
		if d := os.Getenv(name); filepath.IsAbs(d) {
			return d
		}
		return filepath.Join(home, usual)
	}
	data := dir("XDG_DATA_HOME", ".local/share")
	return Place{Folder(filepath.Join(home, ".local/lib/afloat-download")), filepath.Join(home, ".local/bin/afloat"),
		filepath.Join(data, "applications/afloat.desktop"), filepath.Join(data, "icons/hicolor/scalable/apps/afloat.svg"),
		filepath.Join(dir("XDG_CONFIG_HOME", ".config"), "autostart/afloat.desktop")}
}

// Quote writes a program's path as a desktop entry's Exec needs it.
func Quote(path string) string {
	return `"` + strings.NewReplacer("%", "%%", `\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", "$", `\\$`).Replace(path) + `"`
}

var exec1 = regexp.MustCompile(`(?m)^Exec=("(?:[^"\\]|\\\\(?:\\\\|[^\\]))*"|\S+)`)

// Opens is the program that a desktop entry opens, "" if that can't be told.
func Opens(entry []byte) string {
	m := exec1.FindSubmatch(entry)
	if m == nil {
		return ""
	}
	p := string(m[1])
	if strings.HasPrefix(p, `"`) {
		p = strings.NewReplacer(`\\\\`, `\`, `\\"`, `"`, "\\\\`", "`", `\\$`, "$").Replace(p[1 : len(p)-1])
	}
	return strings.ReplaceAll(p, "%%", "%")
}

// mine says that a file isn't there, or is this Afloat's.
func (p Place) mine(entry string) bool {
	raw, err := os.ReadFile(entry)
	return errors.Is(err, fs.ErrNotExist) || err == nil && same(Opens(raw), p.starter())
}

func (p Place) mineCommand() bool {
	to, err := os.Readlink(p.Command)
	return err == nil && same(to, p.starter()) || errors.Is(err, fs.ErrNotExist)
}

func (p Place) entry() []byte {
	run := Quote(p.starter())
	return []byte("[Desktop Entry]\nType=Application\nName=Afloat\nComment=A music player\nExec=" + run + " window\nIcon=afloat\nStartupWMClass=afloat\nTerminal=false\n" +
		"Categories=AudioVideo;Audio;Player;\nActions=before;\n\n[Desktop Action before]\nName=Start the version before\nExec=" + run + " before\n")
}

// Lead has the app menu and the command lead there.
func (p Place) Lead() error {
	var other error
	if p.mine(p.Menu) {
		icon, err := os.ReadFile(filepath.Join(string(p.Folder), "afloat.svg"))
		if err == nil {
			err = write(p.Icon, icon, 0o644)
		}
		if errors.Is(err, fs.ErrNotExist) {
			err = nil // without a picture, then
		}
		if err = errors.Join(err, write(p.Menu, p.entry(), 0o644)); err != nil {
			return err
		}
	} else {
		other = ErrOther
	}
	if !p.mineCommand() {
		if other == nil {
			other = ErrOtherCommand
		}
		return other
	}
	if _, err := os.Lstat(p.Command); err != nil {
		if err := os.MkdirAll(filepath.Dir(p.Command), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(p.starter(), p.Command); err != nil {
			return err
		}
	}
	return other
}

// unlead takes away what leads to this Afloat.
func (p Place) unlead(gone func(path string)) error {
	if raw, err := os.ReadFile(p.Menu); err == nil && same(Opens(raw), p.starter()) {
		gone(p.Menu)
		gone(p.Icon)
	}
	if raw, err := os.ReadFile(p.Login); err == nil && same(Opens(raw), p.starter()) {
		gone(p.Login)
	}
	if to, err := os.Readlink(p.Command); err == nil && same(to, p.starter()) {
		gone(p.Command)
	}
	gone(p.Menu + fresh)
	gone(p.Icon + fresh)
	return nil
}

// instead puts another starter in the place of the one that may run.
func instead(starter string, raw []byte) error { return write(starter, raw, 0o755) }

// away removes the starter, which may be this program.
func away(starter string) error {
	if err := os.Remove(starter); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
