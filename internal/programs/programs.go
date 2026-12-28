// Package programs is the folder that a downloaded Afloat lives in: one
// folder for each version, and which of them runs. Nothing of the listener's
// is in it.
//
//	afloat      the starter, which leads to the others
//	1.4/         a version, with "whole" in it once all of it is there
//	now          leads to the version that runs
//	before       leads to the one before, which came up
//	next         leads to one that is taken at the next start
//
// Every step can be stopped at any moment: what is there then is what was
// there before, or what it becomes.
package programs

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"afloat/internal/disk"
	"afloat/internal/lock"
	"afloat/internal/paths"
	"afloat/internal/version"
)

// The marks in a version's folder.
const (
	whole = "whole" // all of it is there, and on the disk
	came  = "came"  // it came up once
	tries = "tries" // how often it was started without coming up
	left  = "left"  // it didn't come up, or the listener left it: why
)

// Mark says that a file of that name in a version's folder is a mark, which no
// download brings along.
func Mark(name string) bool { return name == whole || name == came || name == tries || name == left }

// The links beside them.
const (
	Now    = "now"
	Before = "before"
	Next   = "next"
)

// WentBack is why a version was left that the listener went back from.
const WentBack = "The listener went back."

// step comes before every change of the disk. Tests stop there.
var step = func() {}

// Folder is that folder's path.
type Folder string

func (f Folder) in(v, name string) string { return filepath.Join(string(f), v, name) }

// Program is the path of one of a version's programs.
func (f Folder) Program(v, name string) string { return f.in(v, name+paths.Exe) }

func there(path string) bool { _, err := os.Lstat(path); return err == nil }

// Runs says that v is one that may be started.
func (f Folder) Runs(v string) bool {
	return version.Is(v) && there(f.in(v, whole)) && !there(f.in(v, left))
}

// Came says that v came up once.
func (f Folder) Came(v string) bool { return version.Is(v) && there(f.in(v, came)) }

// Left is why v isn't started any more, "" if it may be.
func (f Folder) Left(v string) string {
	raw, err := os.ReadFile(f.in(v, left))
	if err != nil {
		return ""
	}
	if why := strings.TrimSpace(string(raw)); why != "" {
		return why
	}
	return "It was left."
}

// At is the version that a link leads to, "" if none.
func (f Folder) At(link string) string {
	v, err := leads(filepath.Join(string(f), link))
	if err != nil || !version.Is(v) {
		return ""
	}
	return v
}

// CanQueue says whether v is newer than the current version and any
// runnable one waiting. Check again under the lock after a download.
func (f Folder) CanQueue(v string) bool {
	now, next := f.At(Now), f.At(Next)
	return (now == "" || version.Newer(v, now)) && (!f.Runs(next) || version.Newer(v, next))
}

// A window that takes a long time lets other starts through. Its result
// matters only until another start, even of the same version.
const waiting = ".afloat-waiting"

var waitMark = regexp.MustCompile(`^start-[A-Z2-7]{26,}$`)

// HasWaiter says a slow start may still act on its result. A click
// without the folder lock cannot supersede it.
func (f Folder) HasWaiter() bool {
	_, err := os.Lstat(filepath.Join(string(f), waiting))
	return !errors.Is(err, os.ErrNotExist)
}

// Starting supersedes a slow window. The folder is locked. The mark
// has its own directory so a read-only parent needn't prevent a new start.
func (f Folder) Starting() error {
	dir := filepath.Join(string(f), waiting)
	info, err := os.Lstat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil
	case err != nil:
		return err
	case !info.IsDir():
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() && waitMark.MatchString(entry.Name()) {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	os.Remove(dir) // only if empty and the parent lets it go
	return nil
}

// Waiting marks a slow start before giving up the lock. Once locked again,
// the returned function clears the mark if it is still this start's.
func (f Folder) Waiting() func() bool {
	dir := filepath.Join(string(f), waiting)
	path := filepath.Join(dir, "start-"+rand.Text())
	err := os.Mkdir(dir, 0o700)
	if err == nil {
		err = os.Mkdir(path, 0o700)
	}
	return func() bool {
		if err != nil {
			return false
		}
		if current, err := os.Lstat(path); err != nil || !current.IsDir() {
			return false
		}
		f.Starting()
		return true
	}
}

// Point has a link lead to v, or takes it away for "".
func (f Folder) Point(link, v string) error {
	path := filepath.Join(string(f), link)
	if v == "" {
		step()
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return disk.Sync(string(f))
	}
	fresh := path + ".new"
	os.Remove(fresh)
	step()
	if err := lead(fresh, v); err != nil {
		return err
	}
	step()
	if err := disk.Rename(fresh, path); err != nil {
		return err
	}
	return disk.Sync(string(f))
}

// mark writes one of v's marks as a whole.
func (f Folder) mark(v, name, text string) error {
	path := f.in(v, name)
	step()
	file, err := os.OpenFile(path+".new", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = file.WriteString(text + "\n")
	err = errors.Join(err, file.Sync(), file.Close())
	if err == nil {
		step()
		err = disk.Rename(path+".new", path)
	}
	if err != nil {
		os.Remove(path + ".new")
		return err
	}
	return disk.Sync(filepath.Dir(path))
}

// Tries is how often v was started without coming up.
func (f Folder) Tries(v string) int {
	raw, _ := os.ReadFile(f.in(v, tries))
	n, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	return max(0, n)
}

// Try notes that so many starts of v didn't come up.
func (f Folder) Try(v string, n int) error {
	if n <= 0 {
		step()
		if err := os.Remove(f.in(v, tries)); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return f.mark(v, tries, strconv.Itoa(n))
}

// ItCame notes that v came up.
func (f Folder) ItCame(v string) error {
	if f.Came(v) && f.Tries(v) == 0 {
		return nil
	}
	return errors.Join(f.mark(v, came, "yes"), f.Try(v, 0))
}

// Settle finishes what was stopped, and takes the next version if there is
// one. Nothing may run, and nobody else may be doing this.
func (f Folder) Settle() error {
	now := f.At(Now)
	if before := f.At(Before); now != "" && !f.Runs(now) && before != now && f.Runs(before) {
		if err := f.Point(Now, before); err != nil {
			return err
		}
		now = before
	}
	if !there(filepath.Join(string(f), Next)) {
		return nil
	}
	if next := f.At(Next); next != now && f.Runs(next) && (now == "" || version.Newer(next, now)) {
		if f.Runs(now) && f.Came(now) {
			if err := f.Point(Before, now); err != nil {
				return err
			}
		}
		if err := f.Point(Now, next); err != nil {
			return err
		}
	}
	return f.Point(Next, "")
}

// Spare is the version before v that is known to come up, "" if there is none.
func (f Folder) Spare(v string) string {
	if b := f.At(Before); b != v && f.Runs(b) && f.Came(b) {
		return b
	}
	return ""
}

// Leave goes back from v to the spare one and doesn't start v again.
func (f Folder) Leave(v, why string) error {
	spare := f.Spare(v)
	if spare == "" {
		return errors.New("There is no version before this one.")
	}
	if err := f.mark(v, left, why); err != nil {
		return err
	}
	return f.Point(Now, spare)
}

// Lock keeps others from changing the folder until free is called, or this
// process ends. wait is asked whether to go on waiting.
func (f Folder) Lock(wait func() bool) (free func(), err error) {
	for {
		h, err := lock.Take(filepath.Join(string(f), "lock"))
		switch {
		case err == nil && !h.There():
			h.Free() // removed while this one waited
			return nil, errors.New("Afloat was just removed")
		case err == nil:
			return h.Free, nil
		case !errors.Is(err, lock.ErrHeld) || !wait():
			return nil, err
		}
	}
}

var running *lock.Held

// Hold says for as long as this process lives that the version its program is
// of runs. A program that lies in no such folder needs none.
func Hold(program string) {
	mark := filepath.Join(filepath.Dir(program), whole)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		h, err := lock.Share(mark)
		if err == nil {
			running = h
		}
		if !errors.Is(err, lock.ErrHeld) || time.Now().After(end) { // who looks whether one runs holds it for a moment
			return
		}
	}
}

// held says that a player of v runs.
func (f Folder) held(v string) bool { return lock.Busy(f.in(v, whole)) }

// End ends all of v's own programs that run, without asking, and says whether
// there were any: its window would start the player again.
func (f Folder) End(v string, how os.Signal) (any bool) {
	f.each(v, func(p *os.Process) { any = p.Signal(how) == nil || any })
	return any
}

// Versions are those that are there, whole or not.
func (f Folder) Versions() []string {
	all, _ := os.ReadDir(string(f))
	var out []string
	for _, e := range all {
		if e.IsDir() && version.Is(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// Running is the version whose player runs, "" if none does.
func (f Folder) Running() string {
	for _, v := range f.Versions() {
		if f.held(v) {
			return v
		}
	}
	return ""
}
