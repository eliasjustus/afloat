// The starter is what the app menu opens in a downloaded Afloat. It leads to
// the version that is there, takes a new one when nothing plays, and goes back
// to the one before where the new one doesn't come up. It needs nothing of the
// computer, so that it can say what is missing.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"

	"afloat/internal/childproc"
	"afloat/internal/lock"
	"afloat/internal/programs"
	"afloat/state"
)

func main() {
	os.Unsetenv("AFLOAT_UP") // only a sign made here belongs to this start
	self, err := os.Executable()
	if err == nil {
		self, err = filepath.EvalSymlinks(self)
	}
	if err != nil {
		tell("Afloat can't find its own folder.")
		leave(1)
	}
	f, words := programs.Folder(filepath.Dir(self)), os.Args[1:]
	if inside := programs.Folder(filepath.Join(string(f), programs.Inside)); inside.At(programs.Now) != "" {
		f = inside
	}
	home, err := os.UserHomeDir()
	place := programs.Usual(home)
	installed := err == nil && filepath.IsAbs(home) && place.Is(f)
	if installed {
		f = place.Folder
	}
	if !installed && f.At(programs.Now) == "" && (len(words) == 0 || words[0] != "remove") { // opened inside the archive, or all of it is in this one
		if len(words) > 0 || err != nil || !filepath.IsAbs(home) || !install(place, self) {
			leave(1)
		}
		f, words = place.Folder, []string{"window"}
	}
	if len(words) == 0 { // a click
		if !installed && err == nil && filepath.IsAbs(home) && put(f, place, self) {
			f = place.Folder
		}
		words = []string{"window"}
	}
	if words[0] == "remove" {
		if !installed {
			tell("This Afloat isn't installed: its folder can simply be deleted.")
			leave(1)
		}
		leave(remove(place, home))
	}
	leave(start(f, words))
}

// leave ends this process once all that it told was seen.
func leave(code int) {
	seen()
	os.Exit(code)
}

// install puts the version there that this very file carries, and says whether
// it runs from there.
func install(place programs.Place, self string) bool {
	from, starter, gone, err := carried(self)
	if err != nil {
		tell(partly)
		return false
	}
	defer gone()
	v := from.At(programs.Now)
	switch err := place.Put(from, v, starter); {
	case errors.Is(err, programs.ErrOther):
		other(place)
	case err != nil:
		tell("Afloat couldn't be installed: " + err.Error() + ".")
		return false
	}
	waits(place.Folder, v)
	return true
}

func other(place programs.Place) {
	tell("Another Afloat is in the " + menu + ", and stays there. This one opens with " + filepath.Join(string(place.Folder), programs.StarterFile) + ".")
}

// put has the first click in an unpacked download put it in the app menu, and
// says whether it runs from there: the folder it came in needn't stay.
func put(from programs.Folder, place programs.Place, self string) bool {
	v := from.At(programs.Now)
	was := place.Folder.At(programs.Now) != ""
	switch err := place.Put(from, v, self); {
	case errors.Is(err, programs.ErrOther):
		other(place)
	case errors.Is(err, programs.ErrOtherCommand) && !was:
		tell("Afloat is in the " + menu + " now. The command afloat is another one's, and stays it. The folder you unpacked isn't needed any more.")
	case errors.Is(err, programs.ErrOtherCommand):
		waits(place.Folder, v)
	case err != nil:
		tell("Afloat couldn't be put in the " + menu + ", and runs from its own folder: " + err.Error() + ".")
		return false
	case !was:
		tell("Afloat is in the " + menu + " now. The folder you unpacked isn't needed any more.")
	default:
		waits(place.Folder, v)
	}
	return true
}

// waits says so where v, just put there, isn't taken yet, or isn't at all.
func waits(f programs.Folder, v string) {
	if why, now := f.Left(v), f.At(programs.Now); why != "" && now != v {
		was := "Afloat " + v + " didn't start here before"
		if why == programs.WentBack {
			was = "You went back from Afloat " + v + " here"
		}
		tell(was + ", so " + now + " opens. To have " + v + " again, take " + now + " off with \"Remove Afloat\" in its settings and open this download once more. What you have saved stays.")
		return
	}
	if r := f.Running(); r != "" && r != v && f.At(programs.Next) == v {
		tell("Afloat " + v + " is ready and comes with the next start.")
	}
}

// remove takes the programs away. What the listener has saved stays.
func remove(p programs.Place, home string) int {
	free, err := p.Folder.Lock(func() bool { return false })
	if err != nil {
		tell("Afloat is starting just now. Try it again in a moment.")
		return 1
	}
	defer free()
	if v := p.Folder.Running(); v != "" && !quit(p.Folder, v) {
		tell("Afloat is still ending. Try it again in a minute.")
		return 1
	}
	if err := p.Remove(); err != nil {
		tell("Not all of Afloat could be removed: " + err.Error())
		return 1
	}
	tell("Afloat is removed. Your likes, lists and settings, and a sign-in if you didn't sign out, are still in " + state.DefaultDirs(home).State + ".")
	return 0
}

func start(f programs.Folder, words []string) int {
	if words[0] != "window" && words[0] != "before" && words[0] != "restart" { // a command is for the player that runs, or starts one
		v := f.Running()
		if v == "" {
			if v = f.At(programs.Now); !f.Runs(v) {
				v = f.Spare("")
			}
		}
		return become(f, v, words)
	}
	// Two clicks are one start after the other.
	late, waited := time.Now().Add(patience+5*time.Second), false
	held, err := f.Lock(func() bool { waited = true; pause(50 * time.Millisecond); return time.Now().Before(late) })
	if errors.Is(err, lock.ErrHeld) {
		if v := f.Running(); v != "" && words[0] != "before" && !f.HasWaiter() {
			return become(f, v, []string{"window"})
		}
		tell("Afloat is still starting. Try it again in a moment.")
		return 1
	}
	if err != nil { // nothing can be written there: what is there runs as it is
		held = func() {}
	}
	s := &starter{Folder: f, free: held}
	defer func() { s.free() }()
	if waited && words[0] == "window" {
		if v := f.Running(); v != "" && !s.Came(v) && s.Spare(v) != "" {
			return 0 // the click before this one is still waiting for its window
		}
	}
	if err := f.Starting(); err != nil {
		tell("Afloat is still starting. Try it again in a moment.")
		return 1
	}
	if words[0] == "before" {
		return s.before()
	}
	if v := f.Running(); words[0] == "restart" && v != "" && !quit(f, v) { // to have the next version now
		tell("Afloat is still ending. Start it again in a minute.")
		return 1
	}
	if v := f.Running(); v != "" {
		return s.again(v)
	}
	settled := f.Settle()
	v := f.At(programs.Now)
	if !f.Runs(v) {
		tell("Afloat isn't whole any more. Download it again: what you have saved is still there.")
		return 1
	}
	spare := f.Spare(v)
	if f.Came(v) || spare == "" || settled != nil {
		t := s.window(v, patience)
		if t.did == slow {
			if !f.Came(v) {
				tell("Afloat is still starting.")
			}
			s.wait(t)
			if t.did == up {
				outdated()
			}
		}
		switch t.did {
		case failed:
			tell(t.why)
			return 1
		case up:
			if f.ItCame(v) == nil {
				f.Tidy()
			}
		}
		return 0
	}
	return s.first(v, spare)
}

const often = 2 // so often a new version may fail

// patience is how long a start keeps others waiting. Tests have less.
var patience = 20 * time.Second

// Tests say themselves when patience ends, and see that a start waits for another.
var (
	after = time.After
	pause = time.Sleep
)

// noWindow is why a version is left that ran and was never seen.
const noWindow = "It showed no window."

// starter is a start that has the folder to itself until free.
type starter struct {
	programs.Folder
	free func()
}

// wait waits for a slow window, for as long as that takes, and lets others at
// the folder meanwhile: a click, or the way back. What a window that never
// comes is to blame for is noted before. It reports whether this start still counts.
func (s *starter) wait(t *try) bool {
	current := s.Waiting()
	s.free()
	s.free = func() {}
	t.more()
	late := time.Now().Add(time.Minute)
	if held, err := s.Lock(func() bool {
		if t.did == ended {
			return false
		}
		time.Sleep(50 * time.Millisecond)
		return time.Now().Before(late)
	}); err == nil {
		s.free = held
		if current() {
			return true
		}
	}
	t.did = ended // others are at it
	return false
}

// again is a click while v runs.
func (s *starter) again(v string) int {
	spare := s.Spare(v)
	if s.Came(v) || spare == "" {
		t := s.window(v, patience)
		if t.did == slow {
			s.wait(t)
		}
		if t.did == failed {
			tell(t.why)
			return 1
		}
		return 0
	}
	// It was started, and nobody has seen it yet.
	most := patience / 2 // the player is there already
	if s.Tries(v) == 0 { // by a command, say
		most = patience
	}
	t := s.window(v, most)
	switch t.did {
	case up:
		s.ItCame(v)
		return 0
	case ended:
		return 0
	case slow:
		t.drop()
		t.why = noWindow
	}
	return s.instead(v, spare, max(0, s.Tries(v)-1), t.why)
}

// first starts a version that never came up. Where it doesn't, the one before
// does, and only if that comes up is the new one to blame: it isn't for a
// screen, a driver or room on the disk that are missing.
func (s *starter) first(v, spare string) int {
	tries := s.Tries(v)
	if tries >= often { // it went down with the computer, was cut off or never seen, each time
		t := s.window(spare, patience)
		if t.did == slow {
			s.wait(t)
		}
		switch t.did {
		case failed:
			tell(t.why)
			return 1
		case up:
			return s.leave(v, spare, "It never came up.")
		}
		return 0
	}
	// Noted first: the computer may go down with it.
	noted := s.Try(v, tries+1) == nil
	if !noted {
		v = spare
	}
	t := s.window(v, patience)
	if t.did == slow {
		if noted {
			tell("Afloat " + v + " is new here and shows no window yet. If none comes, open Afloat once more: then " + spare + " opens instead.")
		}
		s.wait(t)
		if t.did == up {
			outdated()
		}
		if t.did == ended { // perhaps because none came
			return 0
		}
	}
	switch {
	case !noted && t.did == failed:
		tell(t.why)
		return 1
	case !noted:
		return 0
	case t.did == up:
		s.ItCame(v)
		return 0
	case t.did == ended:
		s.Try(v, tries)
		return 0
	case s.At(programs.Now) != v || s.Running() != "" && s.Running() != v: // another click went back meanwhile
		return 0
	}
	return s.instead(v, spare, tries, t.why)
}

// instead starts the version before v, which didn't come up. tries is how
// often that was so before.
func (s *starter) instead(v, spare string, tries int, why string) int {
	if !quit(s.Folder, v) { // which is held against it, too
		tell(why + " It is still ending. Start it again in a minute.")
		return 1
	}
	s.Try(v, tries) // until it is known that the computer isn't to blame
	t := s.window(spare, patience)
	if t.did == slow {
		s.wait(t)
	}
	switch {
	case t.did == ended:
		return 0
	case t.did != up:
		tell(why)
		return 1
	}
	if tries+1 < often {
		s.Try(v, tries+1)
		tell("Afloat " + v + " didn't start, so " + spare + " runs. " + why)
		return 0
	}
	return s.leave(v, spare, why)
}

func (s *starter) leave(v, spare, why string) int {
	if err := s.Leave(v, why); err != nil {
		tell("Afloat " + v + " didn't start, so " + spare + " runs.")
		return 0
	}
	tell("Afloat " + v + " doesn't start here, so " + spare + " runs until there is a newer one. " + why)
	return 0
}

// before goes back because the listener says so, once it is known that the
// version before still opens.
func (s *starter) before() int {
	v := s.At(programs.Now)
	spare := s.Spare(v)
	if spare == "" {
		tell("There is no version before this one here.")
		return 1
	}
	if r := s.Running(); r != "" && !quit(s.Folder, r) {
		tell("Afloat is still ending. Try it again in a minute.")
		return 1
	}
	t := s.window(spare, patience)
	if t.did == slow && !s.wait(t) {
		return 0
	}
	if t.did == failed {
		tell("Afloat " + spare + " doesn't start any more, so " + v + " stays. " + t.why)
		if quit(s.Folder, spare) {
			if t := s.window(v, patience); t.did == slow {
				t.drop()
			}
		}
		return 1
	}
	if s.At(programs.Now) != v {
		return 0
	}
	if err := s.Leave(v, programs.WentBack); err != nil {
		tell("Afloat " + spare + " runs this time, and " + v + " again at the next start: the folder can't be changed.")
		return 1
	}
	s.Point(programs.Next, "")
	return 0
}

type outcome int

const (
	up    outcome = iota // the window is there, and the player behind it
	ended                // it was closed before that, or the session ended
	failed
	slow // neither yet
)

// try is one start of a window, and what became of it.
type try struct {
	did  outcome
	why  string // it failed
	more func() // waits on, where it is slow, until it isn't any more
	drop func() // waits no longer
}

// window opens the window of v, and its player if none runs, and waits until
// it is there, but not longer than that. It goes on after this process.
func (s *starter) window(v string, most time.Duration) *try {
	dir, gone, err := programs.Moment(os.Getenv("XDG_RUNTIME_DIR"), "afloat-start")
	if err != nil {
		if dir, gone, err = programs.Moment("", "afloat-start"); err != nil {
			dir, gone = "", func() {}
		}
	}
	var said *os.File
	var sign string
	if dir != "" {
		sign = filepath.Join(dir, "up")
		said, err = paper(dir) // no pipe: it would break when this process ends
	}
	if err != nil {
		if said, err = os.OpenFile(os.DevNull, os.O_RDWR, 0); err != nil {
			gone()
			return &try{did: failed, why: "Afloat didn't start."}
		}
	}
	cmd := exec.Command(s.Program(v, "afloat"), "window")
	cmd.Env = append(os.Environ(), "AFLOAT_UP="+sign)
	cmd.Stdout, cmd.Stderr = said, said
	childproc.Apart(cmd)
	letFront()
	if err := cmd.Start(); err != nil {
		said.Close()
		gone()
		return &try{did: failed, why: broken(err.Error())}
	}
	over := make(chan error, 1)
	go func() { over <- cmd.Wait() }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	isUp := func() bool { _, err := os.Lstat(sign); return err == nil }
	t := &try{did: slow}
	wait := func(late <-chan time.Time) {
		look := time.NewTicker(50 * time.Millisecond)
		defer look.Stop()
		for t.did == slow {
			select {
			case <-look.C:
				if isUp() {
					t.did = up
				}
			case err := <-over:
				switch {
				case isUp():
					t.did = up
				case err == nil:
					t.did = ended
				default:
					raw := make([]byte, 8<<10)
					n, _ := said.ReadAt(raw, 0)
					t.did, t.why = failed, broken(string(raw[:n]))
				}
			case <-stop:
				t.did = ended
			case <-late:
				return
			}
		}
		t.drop()
	}
	t.drop = func() { signal.Stop(stop); said.Close(); gone() }
	t.more = func() { wait(nil) }
	wait(after(most))
	return t
}

var (
	library = regexp.MustCompile(`error while loading shared libraries: ([A-Za-z0-9_.+-]+): cannot open`)
	old     = regexp.MustCompile("version `(GLIBC|GLIBCXX|CXXABI)_[0-9.]+' not found")
)

// broken is a sentence for what a program said when it ended.
func broken(said string) string {
	if m := library.FindStringSubmatch(said); m != nil {
		return "Afloat needs " + m[1] + ", which isn't on this computer."
	}
	if old.MatchString(said) {
		return "Afloat needs a newer system than this one."
	}
	last := ""
	for _, l := range strings.Split(said, "\n") {
		if l = strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
				return -1
			}
			return r
		}, l)); l != "" {
			last = l
		}
	}
	if last == "" {
		return "Afloat ended at once, and didn't say why."
	}
	if r := []rune(last); len(r) > 200 {
		last = string(r[:200]) + "…"
	}
	return "Afloat didn't start: " + last
}

// ends is how long a player that was asked may take to end: three times the
// longest renewal of a sign-in. Tests have less.
var ends = 45 * time.Second

// quit ends v's player as the listener would. Cut off while it renews the
// sign-in it would sign the listener out, so that is never done by force to one
// that worked before. One that never came up is, where it doesn't end in all
// that time: it would keep the listener from every player.
func quit(f programs.Folder, v string) bool {
	if f.Running() == "" {
		return true
	}
	over := func(most time.Duration) bool {
		for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if f.Running() == "" {
				return true
			}
		}
		return false
	}
	cmd := exec.Command(f.Program(v, "afloat"), "quit")
	if cmd.Start() == nil {
		go cmd.Wait()
	}
	if f.Came(v) || f.Spare(v) == "" {
		return over(ends)
	}
	if over(ends / 9) {
		return true
	}
	tell("Afloat " + v + " doesn't answer. It is ended within a minute.")
	// It may not have been there yet to be asked. This it hears as soon as it
	// goes on, and it ends as usual then.
	f.End(v, syscall.SIGTERM)
	last, still := time.Now().Add(4*ends), f.Still(v)
	for asked := time.Now(); time.Since(asked) < ends && time.Now().Before(last); {
		if over(ends / 100) {
			return true
		}
		was := still
		if still = f.Still(v); was && !still { // it stood still, and only now has all that time
			asked = time.Now()
		}
	}
	if f.Came(v) {
		return false
	}
	for end := time.Now().Add(ends / 9); f.End(v, syscall.SIGKILL) && time.Now().Before(end); { // what it starts meanwhile, too
		time.Sleep(50 * time.Millisecond)
	}
	return f.Running() == ""
}

// become has v's program take this process's place.
func become(f programs.Folder, v string, words []string) int {
	err := errors.New("there is no version")
	if v != "" {
		err = childproc.Become(f.Program(v, "afloat"), words)
	}
	fmt.Fprintln(os.Stderr, "Afloat can't be started: "+err.Error())
	return 1
}
