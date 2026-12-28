package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"afloat/internal/programs"
)

func TestMain(m *testing.M) {
	if os.Getenv("AFLOAT_IS_STARTER") != "" {
		if d, err := time.ParseDuration(os.Getenv("AFLOAT_PATIENCE")); err == nil {
			patience = d
		}
		if d, err := time.ParseDuration(os.Getenv("AFLOAT_ENDS")); err == nil {
			ends = d
		}
		if steps := os.Getenv("AFLOAT_STEPS"); steps != "" {
			after = func(time.Duration) <-chan time.Time {
				over := make(chan time.Time)
				go func() {
					for there := false; !there; time.Sleep(10 * time.Millisecond) {
						_, err := os.Stat(filepath.Join(steps, "over"))
						there = err == nil
					}
					close(over)
				}()
				return over
			}
			pause = func(d time.Duration) {
				os.WriteFile(filepath.Join(steps, "waits"), nil, 0o644)
				time.Sleep(d)
			}
		}
		main()
		return
	}
	os.Exit(m.Run())
}

// A stand-in for a version: a player that holds its folder and a window. What
// "how" beside it holds is how it behaves, "computer" beside the starter what
// ails the computer. Every start is written down.
const standin = `#!/bin/bash
here=$(cd "$(dirname "$0")" && pwd)
[ "$OWN" ] || OWN=1 exec "$here/bash" "$0" "$@" # so that it is a program of that version
v=${here##*/}; root=${here%/*}; how=$(cat "$here/how"); ails=$(cat "$root/computer" 2>/dev/null)
echo "$v $*" >>"$root/said"
runs() { [ -e "$root/pid" ] && kill -0 "$(cat "$root/pid")" 2>/dev/null; }
case $1 in
quit) if [ "$how" = stubborn ] || [ "$how" = deaf ] || [ "$how" = mute ] || [ "$how" = frozen ]; then exit 0; fi; runs && touch "$root/end" ;;
window)
  case $how in
  library) echo "$0: error while loading shared libraries: libnothing.so.4: cannot open shared object file: No such file or directory" >&2; exit 127 ;;
  dies) echo "terribly wrong" >&2; kill -SEGV $$ ;;
  esac
  if ! runs; then
    rm -f "$root/end"
    ( [ "$how" = deaf ] && trap "" TERM; [ "$how" = frozen ] && trap 'sleep 3; echo renewed >"$root/renewed"; rm -f "$root/pid"; exit' TERM; exec 9<"$here/whole"; flock -s 9; echo $BASHPID >"$root/pid"; [ "$how" = frozen ] && kill -STOP $BASHPID; while [ -d "$root" ] && [ ! -e "$root/end" ]; do read -t .02 <> <(:) || :; done; rm -f "$root/pid" ) >/dev/null 2>&1 </dev/null &
    until runs || [ ! -d "$root" ]; do read -t .01 <> <(:) || :; done
  fi
  case $ails in screen) echo "could not connect to display" >&2; kill -ABRT $$ ;; esac
  case $how in
  window|stubborn|deaf) echo "no window from me" >&2; exit 1 ;;
  closed) exit 0 ;;
  never|mute|frozen) while [ -e "$here/how" ]; do sleep .05; done; exit 1 ;;
  hidden) until [ -e "$root/shown" ]; do sleep .02; [ -e "$here/how" ] || exit 1; done ;;
  esac
  [ "$AFLOAT_UP" ] && : >"$AFLOAT_UP"
  sleep 1 ;;
*) echo "did $*" ;;
esac
`

type place struct {
	t    *testing.T
	home string
	most string // the patience of its starter, where a test waits for its end
	ends string // what it gives a player to end, where a test's player doesn't
	// A folder: its patience ends once "over" is in it, and "waits" comes there
	// when it waits for another start.
	steps string
	programs.Folder
}

func (p place) file(name string) string { return filepath.Join(string(p.Folder), name) }

// program copies one there by a process of its own: open for writing here, it
// would be handed to whatever another test starts just then, and be busy.
func (p place) program(from, name string) {
	p.t.Helper()
	if out, err := exec.Command("install", "-m", "755", from, p.file(name)).CombinedOutput(); err != nil {
		p.t.Fatalf("%v: %s", err, out)
	}
}

// set puts a version there: how it behaves, and whether it came up before.
func (p place) set(v, how string, came bool) {
	os.Mkdir(p.file(v), 0o755)
	os.WriteFile(p.file(v+"/text"), []byte(standin), 0o644)
	p.program(p.file(v+"/text"), v+"/afloat")
	bash, _ := exec.LookPath("bash")
	p.program(bash, v+"/bash")
	os.WriteFile(p.file(v+"/how"), []byte(how), 0o644)
	os.WriteFile(p.file(v+"/whole"), nil, 0o644)
	if came {
		os.WriteFile(p.file(v+"/came"), nil, 0o644)
	}
}

func (p place) cmd(words ...string) *exec.Cmd {
	cmd := exec.Command(p.file("afloat"), words...)
	cmd.Env = []string{"AFLOAT_IS_STARTER=1", "PATH=/usr/bin:/bin", "HOME=" + p.home, "XDG_RUNTIME_DIR=" + p.file("run"), "DBUS_SESSION_BUS_ADDRESS=unix:path=/nowhere", "AFLOAT_PATIENCE=" + p.most, "AFLOAT_ENDS=" + p.ends, "AFLOAT_STEPS=" + p.steps}
	return cmd
}

// starts clicks on it and returns what it said and which versions were started.
func (p place) starts(words ...string) (said string, started string, code int) {
	p.t.Helper()
	os.Remove(p.file("said"))
	out, err := p.cmd(words...).CombinedOutput()
	if err != nil {
		code = err.(*exec.ExitError).ExitCode()
	}
	raw, _ := os.ReadFile(p.file("said"))
	return string(out), strings.ReplaceAll(strings.TrimSpace(string(raw)), "\n", ", "), code
}

// end ends the player that runs.
func (p place) end() {
	p.t.Helper()
	os.WriteFile(p.file("end"), nil, 0o644)
	for i := 0; p.Running() != ""; i++ {
		if time.Sleep(10 * time.Millisecond); i > 500 {
			p.t.Fatal("the stand-in doesn't end")
		}
	}
}

// here is a folder with 1.0, which works, and 1.1, which waits to be taken.
func here(t *testing.T, how string) place {
	t.Helper()
	for _, tool := range []string{"bash", "flock"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	home := t.TempDir()
	p := place{t: t, home: home, Folder: programs.Folder(filepath.Join(home, ".local/lib/afloat-download"))}
	os.MkdirAll(string(p.Folder), 0o755)
	self, _ := os.Executable()
	p.program(self, "afloat")
	os.Mkdir(p.file("run"), 0o700)
	p.set("1.0", "works", true)
	p.set("1.1", how, false)
	os.Symlink("1.0", p.file("now"))
	os.Symlink("1.1", p.file("next"))
	t.Cleanup(func() { os.WriteFile(p.file("end"), nil, 0o644); time.Sleep(60 * time.Millisecond) })
	return p
}

func (p place) want(when, now, running string) {
	p.t.Helper()
	if n, r := p.At(programs.Now), p.Running(); n != now || r != running {
		p.t.Errorf("%s: now %s, running %q; want %s, %q", when, n, r, now, running)
	}
}

func TestTheNewOneWorks(t *testing.T) {
	t.Parallel()
	p := here(t, "works")
	if said, started, code := p.starts(); said != "" || started != "1.1 window" || code != 0 {
		t.Errorf("%q, %q, %d", said, started, code)
	}
	p.want("taken", "1.1", "1.1")
	if !p.Came("1.1") || p.Tries("1.1") != 0 {
		t.Error("it isn't known that it came up")
	}
	p.set("1.2", "works", false)
	p.Point(programs.Next, "1.2")
	if _, started, _ := p.starts(); started != "1.1 window" {
		t.Errorf("while one runs: %q", started)
	}
	p.want("while one runs", "1.1", "1.1")
	p.end()
	p.starts()
	p.want("after it", "1.2", "1.2")
	if p.Spare("1.2") != "1.1" {
		t.Errorf("before it: %q", p.Spare("1.2"))
	}
}

// The window asks for the version that waits: the player ends as usual first.
func TestRestart(t *testing.T) {
	t.Parallel()
	p := here(t, "works")
	os.Remove(p.file("next"))
	p.starts()
	p.want("before", "1.0", "1.0")
	p.set("1.1", "works", false) // what nothing led to was tidied away
	p.Point(programs.Next, "1.1")
	if said, started, code := p.starts("restart"); said != "" || started != "1.0 quit, 1.1 window" || code != 0 {
		t.Errorf("%q, %q, %d", said, started, code)
	}
	p.want("then", "1.1", "1.1")
	p.set("1.2", "library", false)
	p.Point(programs.Next, "1.2")
	if said, started, code := p.starts("restart"); !strings.Contains(said, "1.1 runs") || started != "1.1 quit, 1.2 window, 1.1 window" || code != 0 {
		t.Errorf("a broken one: %q, %q, %d", said, started, code)
	}
	p.want("a broken one", "1.2", "1.1")
	p.end()
	if _, started, code := p.starts("restart"); started != "1.2 window, 1.1 window" || code != 0 { // nothing runs: it is a start
		t.Errorf("when nothing runs: %q, %d", started, code)
	}
	p.want("when nothing runs", "1.1", "1.1")
}

// Broken in each way, the listener has a player at every click, and hears why.
func TestTheNewOneIsBroken(t *testing.T) {
	t.Parallel()
	for how, why := range map[string]string{"library": "Afloat needs libnothing.so.4, which isn't on this computer.", "dies": "Afloat didn't start: terribly wrong",
		"window": "Afloat didn't start: no window from me", "empty": "Afloat"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			p := here(t, how)
			if how == "empty" {
				p.program(os.DevNull, "1.1/afloat")
			}
			for n := 1; n <= 2; n++ {
				said, started, code := p.starts()
				if !strings.Contains(said, why) || !strings.Contains(said, "1.0 runs") || code != 0 || !strings.HasSuffix(started, "1.0 window") {
					t.Errorf("click %d: %q, %q, %d", n, said, started, code)
				}
				now := []string{"", "1.1", "1.0"}[n]
				p.want(fmt.Sprint("click ", n), now, "1.0")
				p.end()
			}
			if said, started, _ := p.starts(); said != "" || started != "1.0 window" {
				t.Errorf("later: %q, %q", said, started)
			}
			p.end()
			p.Point(programs.Next, "1.1") // offered again
			if _, started, _ := p.starts(); started != "1.0 window" || p.Left("1.1") == "" {
				t.Errorf("offered again: %q", started)
			}
		})
	}
}

// No screen is no version's fault, however often.
func TestTheComputerIsBroken(t *testing.T) {
	t.Parallel()
	p := here(t, "works")
	os.WriteFile(p.file("computer"), []byte("screen"), 0o644)
	for range 3 {
		if said, _, code := p.starts(); !strings.Contains(said, "could not connect to display") || code == 0 {
			t.Errorf("%q, %d", said, code)
		}
		if p.Left("1.1") != "" || p.Tries("1.1") != 0 {
			t.Errorf("it is blamed: %q, %d", p.Left("1.1"), p.Tries("1.1"))
		}
		p.end()
	}
	os.Remove(p.file("computer"))
	p.starts()
	p.want("with a screen", "1.1", "1.1")
}

func TestClosedBeforeItWasUp(t *testing.T) {
	t.Parallel()
	p := here(t, "closed")
	for range 3 {
		if said, _, code := p.starts(); said != "" || code != 0 {
			t.Errorf("%q, %d", said, code)
		}
		p.end()
	}
	if p.Left("1.1") != "" || p.Tries("1.1") != 0 {
		t.Error("closing it is held against it")
	}
}

// click starts it and lets the test read what it says while it runs.
func (p place) click() (cmd *exec.Cmd, said func() string) {
	p.t.Helper()
	out, err := os.Create(filepath.Join(p.t.TempDir(), "out"))
	if err != nil {
		p.t.Fatal(err)
	}
	cmd = p.cmd()
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		p.t.Fatal(err)
	}
	out.Close()
	said = func() string { raw, _ := os.ReadFile(out.Name()); return string(raw) }
	p.t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	return cmd, said
}

func (p place) until(what string, is func() bool) {
	p.t.Helper()
	for i := 0; !is(); i++ {
		if time.Sleep(10 * time.Millisecond); i > 2000 {
			p.t.Fatal("it never happens: " + what)
		}
	}
}

// A version that never shows a window and doesn't end either: the next click
// has the one before, and so has the way back in the menu.
func TestTheNewOneHangs(t *testing.T) {
	t.Parallel()
	p := here(t, "never")
	p.steps = t.TempDir()
	step := func(name string) string { return filepath.Join(p.steps, name) }
	_, said := p.click()
	p.until("it runs", func() bool { return p.Running() == "1.1" })
	clicked, second := p.click() // while that waits: it is no word that none came
	p.until("the second waits", func() bool { _, err := os.Stat(step("waits")); return err == nil })
	os.WriteFile(step("over"), nil, 0o644)
	p.until("it says that none came", func() bool { return strings.Contains(said(), "open Afloat once more: then 1.0 opens") })
	if err := clicked.Wait(); err != nil {
		t.Error(err)
	}
	p.want("two clicks", "1.1", "1.1")
	if second() != "" {
		t.Errorf("the second says %q", second())
	}
	p.steps, p.most = "", "700ms"
	if said, started, code := p.starts(); !strings.Contains(said, "so 1.0 runs. It showed no window.") || code != 0 || !strings.HasSuffix(started, "1.1 quit, 1.0 window") {
		t.Errorf("a click later: %q, %q, %d", said, started, code)
	}
	p.want("a click later", "1.1", "1.0")
	p.end()
	// Once more, and it is left for good.
	_, said = p.click()
	p.until("it says so again", func() bool { return said() != "" })
	p.until("it runs again", func() bool { return p.Running() == "1.1" })
	if said, _, code := p.starts(); !strings.Contains(said, "until there is a newer one") || code != 0 {
		t.Errorf("the second time: %q, %d", said, code)
	}
	p.want("the second time", "1.0", "1.0")
}

func TestBackFromOneThatHangs(t *testing.T) {
	t.Parallel()
	p := here(t, "never")
	p.most = "700ms"
	_, said := p.click()
	p.until("it runs", func() bool { return p.Running() == "1.1" })
	if back, _, code := p.starts("before"); back != "" || code != 0 { // also while the other still waits
		t.Errorf("%q, %d, %q", back, code, said())
	}
	p.want("back", "1.0", "1.0")
	if p.Left("1.1") != programs.WentBack {
		t.Errorf("left: %q", p.Left("1.1"))
	}
}

// Whoever only logs out and in again has a player at the third start.
func TestHangsUntilTheSessionEnds(t *testing.T) {
	t.Parallel()
	p := here(t, "never")
	p.most = "300ms"
	for n := range 2 {
		cmd, said := p.click()
		p.until("it says that none came", func() bool { return said() != "" })
		p.until("it runs", func() bool { return p.Running() == "1.1" })
		cmd.Process.Signal(syscall.SIGTERM)
		cmd.Wait()
		p.end()
		if p.Tries("1.1") != n+1 {
			t.Errorf("%d tries after %d", p.Tries("1.1"), n+1)
		}
	}
	if said, started, code := p.starts(); started != "1.0 window" || !strings.Contains(said, "doesn't start here") || code != 0 {
		t.Errorf("%q, %q, %d", said, started, code)
	}
	p.want("then", "1.0", "1.0")
}

// A window that comes late, as on a slow computer or a screen that isn't looked
// at, isn't held against a version.
func TestComesLate(t *testing.T) {
	t.Parallel()
	p := here(t, "hidden")
	p.most = "300ms"
	cmd, said := p.click()
	p.until("it says that none came", func() bool { return said() != "" })
	os.WriteFile(p.file("shown"), nil, 0o644)
	if err := cmd.Wait(); err != nil || !p.Came("1.1") || p.Tries("1.1") != 0 {
		t.Errorf("%v, came %v, %d tries", err, p.Came("1.1"), p.Tries("1.1"))
	}
	p.want("late", "1.1", "1.1")
	// Its starter was cut off before that could be noted.
	os.Remove(p.file("1.1/came"))
	p.Try("1.1", 1)
	p.most = ""
	if said, started, code := p.starts(); said != "" || started != "1.1 window" || code != 0 || !p.Came("1.1") {
		t.Errorf("%q, %q, %d", said, started, code)
	}
}

// Going back to one that doesn't open any more costs nothing.
func TestTheOneBeforeIsBroken(t *testing.T) {
	t.Parallel()
	p := here(t, "works")
	p.starts()
	p.end()
	os.WriteFile(p.file("1.0/how"), []byte("library"), 0o644)
	if said, started, code := p.starts("before"); !strings.Contains(said, "1.0 doesn't start any more, so 1.1 stays. Afloat needs libnothing") || started != "1.0 window, 1.1 window" || code == 0 {
		t.Errorf("%q, %q, %d", said, started, code)
	}
	p.want("then", "1.1", "1.1")
}

// A player that hangs and never came up is ended in the end, so that there is
// one that plays. One that worked before is left alone: it may be renewing the
// sign-in.
func TestItDoesNotEnd(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"stubborn", "deaf"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			p := here(t, how)
			p.most, p.ends = "2s", "6s"
			reader := exec.Command("tail", "-f", p.file("1.1/whole")) // no program of its
			if err := reader.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { reader.Process.Kill(); reader.Wait() }()
			exe := fmt.Sprintf("/proc/%d/exe", reader.Process.Pid)
			said, started, code := p.starts()
			if _, err := os.Readlink(exe); err != nil {
				t.Error("another program is ended, too")
			}
			if !strings.Contains(said, "1.1 doesn't answer") || !strings.Contains(said, "so 1.0 runs") || code != 0 || !strings.HasSuffix(started, "1.0 window") {
				t.Errorf("%q, %q, %d", said, started, code)
			}
			p.want("a click", "1.1", "1.0")
			p.end()
			if p.starts(); p.Left("1.1") == "" {
				t.Error("it isn't left the second time")
			}
			p.want("the second", "1.0", "1.0")
		})
	}
	t.Run("before", func(t *testing.T) {
		t.Parallel()
		p := here(t, "mute") // no window either
		p.most, p.ends = "2s", "6s"
		_, said := p.click()
		p.until("it says that none came", func() bool { return said() != "" })
		p.until("it runs", func() bool { return p.Running() == "1.1" })
		if said, _, code := p.starts("before"); !strings.Contains(said, "doesn't answer") || code != 0 {
			t.Errorf("%q, %d", said, code)
		}
		p.want("back", "1.0", "1.0")
	})
	t.Run("worked before", func(t *testing.T) {
		t.Parallel()
		p := here(t, "works")
		p.starts()
		os.WriteFile(p.file("1.1/how"), []byte("stubborn"), 0o644)
		p.ends = "3s"
		if said, started, code := p.starts("before"); !strings.Contains(said, "still ending") || code == 0 || strings.Contains(started, "1.0") {
			t.Errorf("%q, %q, %d", said, started, code)
		}
		p.want("then", "1.1", "1.1")
	})
}

// A command had started the player of a version that hangs: a click has the one
// before all the same.
func TestHangsAfterACommand(t *testing.T) {
	t.Parallel()
	p := here(t, "never")
	cmd, _ := p.click()
	p.until("it runs", func() bool { return p.Running() == "1.1" })
	cmd.Process.Signal(syscall.SIGTERM) // cut off before it was noted
	cmd.Wait()
	if p.Tries("1.1") != 0 {
		t.Fatal("it is noted")
	}
	p.most = "2s"
	if said, _, code := p.starts(); !strings.Contains(said, "so 1.0 runs") || code != 0 {
		t.Errorf("%q, %d", said, code)
	}
	p.want("then", "1.1", "1.0")
}

// The first click in an unpacked folder: one file is to be seen, and it runs
// from its own place then, also once the folder is gone.
func TestFirstClick(t *testing.T) {
	t.Parallel()
	p := here(t, "works")
	down := filepath.Join(p.home, "Down loads", "Afloat")
	os.MkdirAll(down, 0o755)
	at := func(name string) string { return filepath.Join(down, name) }
	p.program(p.file("afloat"), "../../../Down loads/Afloat/Afloat")
	os.Remove(p.file("next"))
	os.Rename(string(p.Folder), at(".afloat"))
	os.Remove(at(".afloat/afloat"))
	click := func(words ...string) (string, error) {
		cmd := exec.Command(at("Afloat"), words...)
		cmd.Env = p.cmd().Env
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := click("status"); out != "did status\n" || err != nil {
		t.Errorf("a command: %q, %v", out, err)
	}
	if _, err := os.Stat(string(p.Folder)); err == nil {
		t.Error("a command puts it there")
	}
	if out, err := click("remove"); !strings.Contains(out, "isn't installed") || err == nil {
		t.Errorf("%q, %v", out, err)
	}
	if out, err := click(); !strings.Contains(out, "in the app menu now") || err != nil {
		t.Errorf("%q, %v", out, err)
	}
	// A newer download, and only the command is another's.
	command := filepath.Join(p.home, ".local/bin/afloat")
	os.Remove(command)
	os.WriteFile(command, []byte("another"), 0o755)
	os.Rename(at(".afloat/1.1"), at(".afloat/1.2"))
	os.Remove(at(".afloat/now"))
	os.Symlink("1.2", at(".afloat/now"))
	if out, err := click(); out != "Afloat 1.2 is ready and comes with the next start.\n" || err != nil {
		t.Errorf("a newer one: %q, %v", out, err)
	}
	os.Remove(command)
	os.Symlink(p.file("afloat"), command)
	os.RemoveAll(at(".afloat")) // the archive's window hands over one file
	if out, err := click(); !strings.Contains(out, "Unpack the whole download first") || err == nil {
		t.Errorf("without its folder: %q, %v", out, err)
	}
	os.RemoveAll(down)
	p.want("clicked", "1.0", "1.0")
	p.starts("remove") // the stand-in's own notes stay in the folder, and it says so
	for _, gone := range []string{p.file("afloat"), p.file("1.0"), p.file("now"), filepath.Join(p.home, ".local/bin/afloat"), filepath.Join(p.home, ".local/share/applications/afloat.desktop")} {
		if _, err := os.Lstat(gone); err == nil {
			t.Errorf("%s is still there", gone)
		}
	}
	if p.Running() != "" {
		t.Error("it still runs")
	}
}

// Whoever downloads a version again that was left here is told why another one
// opens, and what helps.
func TestLeftOneDownloadedAgain(t *testing.T) {
	t.Parallel()
	for why, says := range map[string]string{programs.WentBack: "You went back from Afloat 1.1 here, so 1.0 opens.", "It never came up.": "Afloat 1.1 didn't start here before, so 1.0 opens."} {
		p := here(t, "works")
		down := filepath.Join(p.home, "Afloat")
		os.MkdirAll(filepath.Join(down, ".afloat"), 0o755)
		p.program(p.file("afloat"), "../../../Afloat/Afloat")
		os.CopyFS(filepath.Join(down, ".afloat/1.1"), os.DirFS(p.file("1.1")))
		os.Symlink("1.1", filepath.Join(down, ".afloat/now"))
		os.Remove(p.file("next"))
		os.WriteFile(p.file("1.1/left"), []byte(why+"\n"), 0o644)
		cmd := exec.Command(filepath.Join(down, "Afloat"))
		cmd.Env = p.cmd().Env
		out, err := cmd.CombinedOutput()
		if !strings.Contains(string(out), says) || !strings.Contains(string(out), "Remove Afloat") || err != nil {
			t.Errorf("%s: %q, %v", why, out, err)
		}
		p.want("clicked", "1.0", "1.0")
		p.end()
	}
}

// Two clicks on a download, one while the other copies: the version that runs
// keeps its folder. A home that is reached through a link is the same home.
func TestTwoFirstClicks(t *testing.T) {
	t.Parallel()
	p := here(t, "works")
	down := filepath.Join(p.home, "Afloat")
	os.Mkdir(down, 0o755)
	p.program(p.file("afloat"), "../../../Afloat/Afloat")
	os.Remove(p.file("next"))
	os.RemoveAll(p.file("1.1"))
	os.Rename(string(p.Folder), filepath.Join(down, ".afloat"))
	os.Remove(filepath.Join(down, ".afloat/afloat"))
	for i := range 3000 { // so that copying takes a while
		os.WriteFile(filepath.Join(down, ".afloat/1.0/part"+strconv.Itoa(i)), []byte("x"), 0o644)
	}
	link := p.home + "-link"
	os.Symlink(p.home, link)
	defer os.Remove(link)
	os.Mkdir(filepath.Join(p.home, "run"), 0o700)
	run := func(program string, words ...string) *exec.Cmd {
		cmd := exec.Command(program, words...)
		cmd.Env = append(p.cmd().Env, "HOME="+link, "XDG_RUNTIME_DIR="+filepath.Join(p.home, "run"))
		return cmd
	}
	var clicks []*exec.Cmd
	for range 4 {
		cmd := run(filepath.Join(down, "Afloat"))
		cmd.Stderr = new(strings.Builder)
		cmd.Start()
		clicks = append(clicks, cmd)
		time.Sleep(30 * time.Millisecond)
	}
	for i, c := range clicks {
		if err := c.Wait(); err != nil || strings.Contains(c.Stderr.(*strings.Builder).String(), "couldn't") {
			t.Errorf("click %d: %v, %s", i, err, c.Stderr)
		}
	}
	p.want("clicked", "1.0", "1.0") // it holds the folder that is there
	p.end()
	os.RemoveAll(down)
	if out, err := run(filepath.Join(link, ".local/bin/afloat"), "remove").CombinedOutput(); strings.Contains(string(out), "isn't installed") {
		t.Errorf("%s, %v", out, err)
	}
	if _, err := os.Lstat(p.file("1.0")); err == nil {
		t.Error("it isn't removed")
	}
}

func TestCommands(t *testing.T) {
	t.Parallel()
	p := here(t, "works")
	if said, started, _ := p.starts("status"); said != "did status\n" || started != "1.0 status" || p.At(programs.Now) != "1.0" {
		t.Errorf("a command takes no version: %q, %q", said, started)
	}
	p.starts()
	p.end()
	if said, _, code := p.starts("before"); said != "" || code != 0 {
		t.Errorf("%q, %d", said, code)
	}
	p.want("gone back", "1.0", "1.0")
	if said, _, code := p.starts("before"); !strings.Contains(said, "no version before") || code == 0 {
		t.Errorf("%q, %d", said, code)
	}
	p.want("no further", "1.0", "1.0")
	p.end()
	p.set("1.2", "works", false) // the next one is taken again
	p.Point(programs.Next, "1.2")
	p.starts()
	p.want("the next one", "1.2", "1.2")
	if said, _, code := p.starts("before"); said != "" || code != 0 { // while it runs
		t.Errorf("%q, %d", said, code)
	}
	p.want("back while it ran", "1.0", "1.0")
}

// Killed at any moment: what is there next is a version that works, the new
// one or the old one, and a new one that works isn't lost.
func TestKilledAtAnyMoment(t *testing.T) {
	t.Parallel()
	for i := range 24 {
		how := []string{"works", "dies"}[i%2]
		t.Run(how+strconv.Itoa(i), func(t *testing.T) {
			p := here(t, how)
			cmd := p.cmd()
			cmd.Start()
			time.Sleep(time.Duration(i) * 9 * time.Millisecond)
			cmd.Process.Signal(syscall.SIGKILL)
			cmd.Wait()
			time.Sleep(150 * time.Millisecond) // what it started may still come
			for range 3 {
				p.end()
				if _, _, code := p.starts(); code != 0 {
					t.Error("nothing starts")
				}
			}
			if want := map[string]string{"works": "1.1", "dies": "1.0"}[how]; p.Running() != want || p.At(programs.Now) != want {
				t.Errorf("now %s, running %s, want %s", p.At(programs.Now), p.Running(), want)
			}
		})
	}
}

func TestTwoClicks(t *testing.T) {
	t.Parallel()
	p := here(t, "works")
	one, two := p.cmd(), p.cmd()
	one.Start()
	two.Start()
	if a, b := one.Wait(), two.Wait(); a != nil || b != nil {
		t.Errorf("%v, %v", a, b)
	}
	raw, _ := os.ReadFile(p.file("said"))
	if string(raw) != "1.1 window\n1.1 window\n" {
		t.Errorf("%q", raw)
	}
}

func TestNothingThere(t *testing.T) {
	t.Parallel()
	p := here(t, "works")
	os.Remove(p.file("1.0/whole"))
	os.Remove(p.file("1.1/whole"))
	for _, words := range [][]string{nil, {"status"}, {"before"}} {
		if said, _, code := p.starts(words...); said == "" || code == 0 {
			t.Errorf("%v: %q, %d", words, said, code)
		}
	}
}

// A drive that can't be written to, as of a folder opened from an archive.
func TestReadOnly(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	p := here(t, "works")
	root := string(p.Folder)
	out, err := exec.Command("bwrap", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp", "--ro-bind", root, "/tmp/d", "--dir", "/tmp/run", "--unshare-pid", "--die-with-parent",
		"--setenv", "AFLOAT_IS_STARTER", "1", "--setenv", "XDG_RUNTIME_DIR", "/tmp/run", "--unsetenv", "DBUS_SESSION_BUS_ADDRESS", "/tmp/d/afloat", "status").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "did status") {
		t.Errorf("%s, %v", out, err)
	}
}
