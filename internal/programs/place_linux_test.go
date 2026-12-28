package programs

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// download is an unpacked one, with this version.
func download(t *testing.T, v string) Folder {
	f := a(t, map[string][]string{v: nil}, map[string]string{Now: v})
	for name, text := range map[string]string{Starter: "starter of " + v, "afloat.svg": "<svg/>", v + "/afloat": "player " + v, v + "/lib/libQt.so.6": "qt"} {
		os.MkdirAll(filepath.Dir(filepath.Join(string(f), name)), 0o755)
		os.WriteFile(filepath.Join(string(f), name), []byte(text), 0o755)
	}
	return f
}

func putIn(p Place, from Folder, v string) error {
	return p.Put(from, v, filepath.Join(string(from), Starter))
}

func usual(t *testing.T, home string) Place {
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	return Usual(home)
}

// all is what lies in a folder: files with what they hold, links with where they lead.
func all(t *testing.T, dir string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, path)
		if to, err := os.Readlink(path); err == nil {
			out[rel] = "-> " + to
		} else if raw, err := os.ReadFile(path); err == nil {
			out[rel] = string(raw)
		}
		return nil
	})
	return out
}

func TestPut(t *testing.T) {
	for n := 0; ; n++ {
		home := t.TempDir()
		p := usual(t, home)
		from := download(t, "1.0")
		cut := stoppedAt(n, func() { putIn(p, from, "1.0") })
		if v := p.Folder.At(Next); v != "" && !p.Folder.Runs(v) {
			t.Errorf("cut at %d: %s would be taken", n, v)
		}
		if err := putIn(p, from, "1.0"); err != nil {
			t.Fatal(err)
		}
		p.Folder.Settle()
		p.Folder.Tidy()
		if p.Folder.At(Now) != "1.0" {
			t.Errorf("cut at %d: now %q", n, p.Folder.At(Now))
		}
		got := all(t, home)
		for name, want := range map[string]string{".local/bin/afloat": "-> " + home + "/.local/lib/afloat-download/afloat", ".local/lib/afloat-download/afloat": "starter of 1.0",
			".local/lib/afloat-download/1.0/afloat": "player 1.0", ".local/lib/afloat-download/1.0/lib/libQt.so.6": "qt", ".local/lib/afloat-download/1.0/whole": "1.0\n", ".local/lib/afloat-download/now": "-> 1.0",
			".local/lib/afloat-download/afloat.svg": "<svg/>", ".local/lib/afloat-download/lock": "", ".local/share/icons/hicolor/scalable/apps/afloat.svg": "<svg/>", ".local/share/applications/afloat.desktop": string(p.entry())} {
			if got[name] != want {
				t.Errorf("cut at %d: %s is %q, want %q", n, name, got[name], want)
			}
			delete(got, name)
		}
		for name := range got {
			if !cut || !strings.HasSuffix(name, ".new") && !strings.HasSuffix(name, ".afloat-new") {
				t.Errorf("cut at %d: left %s", n, name)
			}
		}
		if !cut {
			if n < 8 {
				t.Errorf("only %d steps were tried", n)
			}
			break
		}
	}
}

// Another Afloat is there: its own files stay as they are, byte for byte.
func TestBesideAnother(t *testing.T) {
	home := t.TempDir()
	p := usual(t, home)
	for name, text := range map[string]string{p.Menu: "[Desktop Entry]\nExec=" + home + "/.local/bin/afloat window\n", p.Icon: "its icon", p.Login: "[Desktop Entry]\nExec=" + home + "/.local/bin/afloat window\n",
		home + "/.local/lib/afloat/version-x/afloat": "its program", home + "/.local/lib/afloat/before/afloat": "the way back"} {
		os.MkdirAll(filepath.Dir(name), 0o755)
		os.WriteFile(name, []byte(text), 0o644)
	}
	os.MkdirAll(filepath.Dir(p.Command), 0o755)
	os.Symlink(home+"/.local/lib/afloat/version-x/afloat", p.Command)
	was := all(t, home)
	same := func(when string) {
		t.Helper()
		is := all(t, home)
		for name, text := range was {
			if is[name] != text {
				t.Errorf("%s: %s is %q, was %q", when, name, is[name], text)
			}
		}
	}
	if err := putIn(p, download(t, "1.0"), "1.0"); err != ErrOther {
		t.Errorf("%v", err)
	}
	same("put")
	p.Folder.Settle()
	if p.Folder.At(Now) != "1.0" {
		t.Error("it isn't there")
	}
	os.WriteFile(filepath.Join(string(p.Folder), Notes), nil, 0o600)
	for _, name := range []string{".updates.json.123.tmp", "afloat.afloat-new", "afloat.svg.afloat-new"} { // cut off
		os.WriteFile(filepath.Join(string(p.Folder), name), nil, 0o600)
	}
	if err := p.Remove(); err != nil {
		t.Error(err)
	}
	same("removed")
	if len(all(t, home)) != len(was) {
		t.Errorf("left: %v", all(t, home))
	}
	// The command alone is another's.
	os.Remove(p.Menu)
	if err := putIn(p, download(t, "1.0"), "1.0"); err != ErrOtherCommand {
		t.Errorf("%v", err)
	}
	if to, _ := os.Readlink(p.Command); !strings.Contains(to, "version-x") {
		t.Errorf("the command leads to %s", to)
	}
}

// What waited for the folder doesn't go on in one that was removed meanwhile.
func TestRemovedWhileWaiting(t *testing.T) {
	p := usual(t, t.TempDir())
	if err := putIn(p, download(t, "1.0"), "1.0"); err != nil {
		t.Fatal(err)
	}
	free, err := p.Folder.Lock(func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Folder.Lock(func() bool { p.Remove(); free(); return true }); err == nil {
		t.Error("it holds a folder that isn't there")
	}
}

func TestPutAgain(t *testing.T) {
	home := t.TempDir()
	p := usual(t, home)
	put := func(v string) {
		t.Helper()
		if err := putIn(p, download(t, v), v); err != nil {
			t.Fatal(err)
		}
	}
	put("1.1")
	p.Folder.Settle()
	p.Folder.ItCame("1.1")
	put("1.0") // an old download, found again
	put("1.1")
	if next := p.Folder.At(Next); next != "" {
		t.Errorf("%s is taken next", next)
	}
	put("1.2")
	if p.Folder.At(Now) != "1.1" || p.Folder.At(Next) != "1.2" {
		t.Error("the newer one isn't next")
	}
	p.Folder.Settle()
	p.Folder.Leave("1.2", "why")
	p.Folder.Tidy()
	if got := strings.Join(p.Folder.Versions(), " "); got != "1.1 1.2" || p.Folder.Left("1.2") != "why" || there(p.Folder.Program("1.2", "afloat")) {
		t.Errorf("after tidying: %s", got)
	}
	put("1.2") // it was left
	if p.Folder.At(Next) != "" || p.Folder.Runs("1.2") {
		t.Error("what was left is taken again")
	}
	put("1.3")
	os.WriteFile(filepath.Join(home, "saved"), nil, 0o600)
	os.WriteFile(filepath.Join(string(p.Folder), "not ours"), nil, 0o600)
	if err := p.Remove(); err == nil {
		t.Error("it says that all is gone")
	}
	if got := all(t, home); len(got) != 2 {
		t.Errorf("left %v", got)
	}
}

func TestHalfADownload(t *testing.T) {
	p := usual(t, t.TempDir())
	from := download(t, "1.0")
	os.Remove(from.in("1.0", whole))
	if err := putIn(p, from, "1.0"); err == nil {
		t.Error("it is taken")
	}
	from = download(t, "1.0")
	os.Symlink("/etc/passwd", from.in("1.0", "lib/link"))
	if err := putIn(p, from, "1.0"); err == nil || p.Folder.At(Next) != "" {
		t.Errorf("a link is taken: %v", err)
	}
	from = download(t, "1.0")
	os.Chmod(string(p.Folder), 0o500)
	defer os.Chmod(string(p.Folder), 0o700)
	if err := putIn(p, from, "1.0"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("%v", err)
	}
}

// Whatever a home is called, the entry leads there.
func TestStrangeHomes(t *testing.T) {
	for _, name := range []string{"ana", "ana maria", `a"b`, "50%", "%f", "$HOME", "a`id`b", `back\slash`, `two\\x`, "ü 音楽", "it's", "a;b&c"} {
		home := filepath.Join(t.TempDir(), name)
		os.MkdirAll(home, 0o755)
		p := usual(t, home)
		if err := putIn(p, download(t, "1.0"), "1.0"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		raw, _ := os.ReadFile(p.Menu)
		if got := Opens(raw); got != p.starter() {
			t.Errorf("%s: it opens %q", name, got)
		}
		if check, err := exec.LookPath("desktop-file-validate"); err == nil {
			if out, err := exec.Command(check, p.Menu).CombinedOutput(); err != nil {
				t.Errorf("%s: %s", name, out)
			}
		}
		// The desktop's own reading of it.
		gio, err := exec.LookPath("gio")
		if err != nil || strings.Contains(name, "%") { // GLib looks for the program before it reads %% as %
			continue
		}
		ran := filepath.Join(home, "ran")
		os.WriteFile(filepath.Join(home, "script"), []byte("#!/bin/sh\necho \"$1\" >\"${0%/.local/*}/ran\"\n"), 0o644)
		exec.Command("install", "-m", "755", filepath.Join(home, "script"), p.starter()).Run()
		cmd := exec.Command(gio, "launch", p.Menu)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "DBUS_SESSION_BUS_ADDRESS=unix:path=/nowhere"}
		out, _ := cmd.CombinedOutput()
		for i := 0; i < 200 && !there(ran); i++ {
			exec.Command("sleep", ".01").Run()
		}
		if raw, _ := os.ReadFile(ran); string(raw) != "window\n" {
			t.Errorf("%s: the desktop starts something else: %q, %s", name, raw, out)
		}
	}
}

// Another start tidies up while a version is being fetched: that stays, and
// only what a process left behind goes.
func TestTidyLeavesWhatIsBeingFetched(t *testing.T) {
	f := Folder(t.TempDir())
	part, gone, err := f.Part()
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(part, "half"), nil, 0o644)
	left := filepath.Join(string(f), ".part-left")
	os.Mkdir(left, 0o755)
	f.Tidy()
	if !there(filepath.Join(part, "half")) || there(left) {
		t.Errorf("being fetched: %v, left behind: %v", there(filepath.Join(part, "half")), there(left))
	}
	gone()
	if there(part) {
		t.Error("it stays")
	}
	// Its name can become a version's while it is held, and that is then as any other.
	part, gone, _ = f.Part()
	os.WriteFile(filepath.Join(part, "afloat"), nil, 0o755)
	if err := f.Add(part, "1.1"); err != nil || !f.Runs("1.1") {
		t.Errorf("%v", err)
	}
	if gone(); !f.Runs("1.1") || f.Running() != "" {
		t.Error("the version is gone, or counts as running")
	}
}

func TestNewestDownloadWaits(t *testing.T) {
	p := usual(t, t.TempDir())
	for _, v := range []string{"1.0", "1.3", "1.2"} {
		if err := putIn(p, download(t, v), v); err != nil {
			t.Fatal(err)
		}
	}
	if v := p.Folder.At(Next); v != "1.3" {
		t.Errorf("%s would run first", v)
	}
	if err := os.Remove(p.Folder.in("1.3", whole)); err != nil {
		t.Fatal(err)
	}
	if err := putIn(p, download(t, "1.2"), "1.2"); err != nil || p.Folder.At(Next) != "1.2" {
		t.Errorf("a broken download is in the way: %v, %q", err, p.Folder.At(Next))
	}
}
