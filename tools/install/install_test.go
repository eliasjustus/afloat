// Package install tests the installer in homes of its own.
package install

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type home struct {
	t    *testing.T
	root string
}

func (h home) write(name, text string) {
	h.t.Helper()
	file := filepath.Join(h.root, name)
	os.MkdirAll(filepath.Dir(file), 0o755)
	if err := os.WriteFile(file, []byte(text), 0o755); err != nil {
		h.t.Fatal(err)
	}
}

// all is what lies in the home, with what is in it.
func (h home) all() string {
	var rows []string
	filepath.Walk(h.root, func(path string, info os.FileInfo, err error) error {
		name, _ := filepath.Rel(h.root, path)
		switch {
		case err != nil || info.IsDir() || strings.HasPrefix(name, "built"):
		case info.Mode()&os.ModeSymlink != 0:
			to, _ := os.Readlink(path)
			rows = append(rows, name+" -> "+to)
		default:
			raw, _ := os.ReadFile(path)
			rows = append(rows, name+": "+info.Mode().String()+" "+string(raw))
		}
		return nil
	})
	return strings.Join(rows, "\n")
}

// sh runs a script in a box that sees no other processes and can write to the
// home alone.
func (h home) sh(script string, args ...string) (string, error) {
	repo, _ := filepath.Abs("../..")
	box := []string{"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/run", "--unshare-pid", "--unshare-net", "--die-with-parent",
		"--bind", h.root, h.root, "--clearenv", "--setenv", "HOME", h.root, "--setenv", "PATH", "/usr/bin:/bin", "--setenv", "AFLOAT_BUILT", h.root + "/built", "--chdir", h.root,
		"sh", "-c", script, repo + "/tools/install/install.sh"}
	out, err := exec.Command("bwrap", append(box, args...)...).CombinedOutput()
	return string(out), err
}

func (h home) run(args ...string) string {
	h.t.Helper()
	out, err := h.sh(`sh "$0" "$@"`, args...)
	if err != nil {
		h.t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

func newHome(t *testing.T, older, login string) home {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap here")
	}
	h := home{t, t.TempDir()}
	h.write("built/afloat", "#!/bin/sh\necho new \"$@\"\n")
	h.write("built/afloat-window", "new window")
	h.write(".local/state/afloat/queue.json", "the old one's")
	h.write(".local/state/afloat/library.json", "songs")
	if older != "" {
		h.write(".local/bin/afloat", "#!/bin/sh\necho old \"$@\"\n")
		h.write(".local/bin/afloat-window", "#!/bin/sh\necho old window; afloat sync\n")
		h.write(".local/share/applications/afloat.desktop", "[Desktop Entry]\nExec="+h.root+"/.local/bin/afloat-window\n")
		h.write(".local/share/icons/hicolor/scalable/apps/afloat.svg", "old icon")
	}
	if login != "" {
		h.write(".config/autostart/afloat.desktop", login)
	}
	return h
}

func TestInstallAndUndo(t *testing.T) {
	for _, c := range []struct {
		name, older, login string
		starts             bool
	}{{"where nothing stood", "", "", false}, {"over something else of that name", "yes", "[Desktop Entry]\nExec=afloat-window\n", true},
		{"with start at login switched off", "yes", "[Desktop Entry]\nExec=afloat-window\nHidden=true\n", false}} {
		t.Run(c.name, func(t *testing.T) {
			h := newHome(t, c.older, c.login)
			was := h.all()
			for range 3 { // again is an update
				h.run()
			}
			if out, err := h.sh(`"$HOME/.local/bin/afloat" window`); err != nil || out != "new window\n" {
				t.Errorf("the command: %q %v", out, err)
			}
			menu, _ := os.ReadFile(h.root + "/.local/share/applications/afloat.desktop")
			if !strings.Contains(string(menu), "Exec="+h.root+"/.local/bin/afloat window\n") {
				t.Errorf("the entry:\n%s", menu)
			}
			login, err := os.ReadFile(h.root + "/.config/autostart/afloat.desktop")
			if c.starts != (err == nil) || c.starts && string(login) != string(menu) {
				t.Errorf("at login: %q %v", login, err)
			}
			if kept, _ := filepath.Glob(h.root + "/.local/lib/afloat/version-*"); len(kept) != 2 {
				t.Errorf("versions kept: %v", kept)
			}
			h.run("undo")
			if now := h.all(); now != was {
				t.Errorf("after undo:\n%s\n--- was:\n%s", now, was)
			}
			if out, err := h.sh(`sh "$0" undo`); err == nil {
				t.Errorf("undone twice: %s", out)
			}
		})
	}
}

// The quick ffmpeg and ffprobe come along where both are there and run.
func TestInstallParts(t *testing.T) {
	h := newHome(t, "", "")
	parts := func() string {
		out, _ := h.sh(`cd "$HOME/.local/lib/afloat/now/parts" 2>/dev/null && ls && ./ffmpeg`)
		return out
	}
	h.write("built/parts/ffmpeg", "#!/bin/sh\necho quick\n")
	h.run()
	if got := parts(); got != "" {
		t.Errorf("one alone came along: %q", got)
	}
	h.write("built/parts/ffprobe", "#!/bin/sh\n")
	h.run()
	if got := parts(); got != "ffmpeg\nffprobe\nquick\n" {
		t.Errorf("they didn't come along: %q", got)
	}
	h.write("built/parts/ffprobe", "#!/bin/sh\nexit 1\n")
	h.run()
	if got := parts(); got != "" {
		t.Errorf("one that doesn't run came along: %q", got)
	}
}

// Killed anywhere, it is finished or taken back by another run.
func TestInstallStopped(t *testing.T) {
	const login = "[Desktop Entry]\nExec=afloat-window\n"
	reference := newHome(t, "yes", login)
	was := strings.ReplaceAll(reference.all(), reference.root, "~")
	// Every program the script runs is counted, and the one at $STOP kills it.
	const cut = `mkdir -p "$HOME/built/cut"; for p in mkdir cp mv rm ln chmod cat mktemp; do
printf '#!/bin/sh\nn=$(($(/usr/bin/cat %s 2>/dev/null || echo 0)+1)); echo $n >%s\n[ $n = %s ] && kill -9 $PPID && exit 1\nexec /usr/bin/%s "$@"\n' "$HOME/built/n" "$HOME/built/n" "$STOP" $p >"$HOME/built/cut/$p"; chmod 755 "$HOME/built/cut/$p"; done
/usr/bin/rm -f "$HOME/built/n"; PATH=$HOME/built/cut:$PATH sh "$0" "$@"; true`
	reference.sh(strings.ReplaceAll(cut, "$STOP", "0"))
	count, _ := os.ReadFile(reference.root + "/built/n")
	steps, _ := strconv.Atoi(strings.TrimSpace(string(count)))
	if steps < 20 {
		t.Fatalf("only %d steps were seen", steps)
	}
	for stop := 1; stop <= steps; stop++ {
		for _, finished := range []bool{true, false} {
			t.Run(fmt.Sprintf("at %d of %d, finished %v", stop, steps, finished), func(t *testing.T) {
				t.Parallel()
				h := newHome(t, "yes", login)
				script := strings.ReplaceAll(cut, "$STOP", strconv.Itoa(stop))
				h.sh(script)
				if finished {
					h.run()
					if out, err := h.sh(`"$HOME/.local/bin/afloat" window`); err != nil || out != "new window\n" {
						t.Errorf("run again: %q %v", out, err)
					}
					h.sh(script, "undo") // stopped too, and then it is wanted after all
					h.run()
					if all := h.all(); strings.Contains(all, ".afloat-new") {
						t.Errorf("left behind:\n%s", all)
					}
					h.sh(script, "undo") // stopped too
				}
				h.sh(`sh "$0" undo`)
				if now := strings.ReplaceAll(h.all(), h.root, "~"); now != was {
					t.Errorf("after undo:\n%s\n--- was:\n%s", now, was)
				}
			})
		}
	}
}

func TestInstallRefuses(t *testing.T) {
	for script, says := range map[string]string{
		`printf '#!/bin/sh\nread x\n' >"$HOME/built/afloat-window"; mkfifo "$HOME/built/wait"; exec 3<>"$HOME/built/wait"; "$HOME/built/afloat-window" <&3 & sleep .2; sh "$0"`: "is running",
		`sh "$0" nonsense`:                  "usage",
		`AFLOAT_BUILT=/nowhere sh "$0"`:     "",
		`XDG_DATA_HOME="$HOME/a b" sh "$0"`: "can't handle",
	} {
		h := newHome(t, "yes", "")
		was := h.all()
		out, err := h.sh(script)
		if err == nil || !strings.Contains(out, says) || h.all() != was {
			t.Errorf("%s: %v %s", script, err, out)
		}
	}
}

// TestIcon: some desktops draw the icon with Qt, whose engine paints what
// stands in an element that it doesn't know, clipPath for one, as it comes.
func TestIcon(t *testing.T) {
	raw, err := os.ReadFile("afloat.svg")
	if err != nil {
		t.Fatal(err)
	}
	known := []string{"svg", "defs", "linearGradient", "radialGradient", "stop", "rect", "path", "g"}
	for d := xml.NewDecoder(bytes.NewReader(raw)); ; {
		part, err := d.Token()
		if err == io.EOF {
			return
		} else if err != nil {
			t.Fatal(err)
		}
		if start, ok := part.(xml.StartElement); ok && !slices.Contains(known, start.Name.Local) {
			t.Errorf("%s in the icon: look at it drawn by Qt first", start.Name.Local)
		}
	}
}
