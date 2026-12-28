package programs

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"afloat/internal/disk"
	"afloat/internal/version"
)

// Notes is where a version keeps what it knows of newer ones.
const Notes = "updates.json"

// Starter is the name of the starter beside the versions, and StarterFile its file.
const Starter = "afloat"

var (
	// ErrOther says that the menu's entry is another Afloat's, and
	// ErrOtherCommand that only the command is.
	ErrOther        = errors.New("another Afloat is in the app menu")
	ErrOtherCommand = errors.New("the command is another Afloat's")
	// ErrNoStart says that programs can't be started from there.
	ErrNoStart = errors.New("the drive of your home folder doesn't let programs start")
)

// StarterOf is the starter that leads to a version's program, "" if that lies
// in no folder of versions.
func StarterOf(program string) string {
	dir := filepath.Dir(program)
	if !version.Is(filepath.Base(dir)) || !there(filepath.Join(dir, whole)) {
		return ""
	}
	return filepath.Join(filepath.Dir(dir), StarterFile)
}

// same says that two paths are one, also where a link leads there: a program
// is told where it really lies, and a home may be reached through a link.
func same(a, b string) bool {
	if a == b {
		return true
	}
	x, err := filepath.EvalSymlinks(a)
	y, failed := filepath.EvalSymlinks(b)
	return err == nil && failed == nil && x == y
}

// directory uses the usual location when the environment names no absolute path.
func directory(home, name, usual string) string {
	if d := os.Getenv(name); filepath.IsAbs(d) {
		return d
	}
	return filepath.Join(home, usual)
}

// Is says that the place's folder is f.
func (p Place) Is(f Folder) bool { return same(string(p.Folder), string(f)) }

func (p Place) starter() string { return filepath.Join(string(p.Folder), StarterFile) }

// write puts a file there as a whole.
func write(path string, raw []byte, mode fs.FileMode) error {
	if is, err := os.ReadFile(path); err == nil && bytes.Equal(is, raw) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return whole1(path, bytes.NewReader(raw), mode)
}

const fresh = ".afloat-new" // ends the name of a file that is being written

func whole1(path string, from io.Reader, mode fs.FileMode) error {
	part := path + fresh
	os.Remove(part)
	file, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, from)
	if err = errors.Join(err, file.Chmod(mode), file.Sync(), file.Close()); err == nil {
		step()
		err = disk.Rename(part, path)
	}
	if err != nil {
		os.Remove(part)
		return err
	}
	return disk.Sync(filepath.Dir(path))
}

// Inside is where the versions of an unpacked download lie, hidden, so that
// the starter is all that is to be seen.
const Inside = ".afloat"

// Put puts version v of the folder from there, to be taken at the next start,
// with program as the starter.
// Versions that are there stay. ErrOther and ErrOtherCommand come with
// everything done but what belongs to another Afloat.
func (p Place) Put(from Folder, v, program string) error {
	if !from.Runs(v) {
		return errors.New("this download isn't whole")
	}
	to := p.Folder
	if err := os.MkdirAll(string(to), 0o755); err != nil {
		return err
	}
	if !starts(string(to)) {
		os.Remove(string(to)) // if it is empty
		return ErrNoStart
	}
	// Another click, or the version that runs, may be putting one there.
	late := time.Now().Add(3 * time.Minute)
	free, err := to.Lock(func() bool { time.Sleep(50 * time.Millisecond); return time.Now().Before(late) })
	if err != nil {
		return fmt.Errorf("its folder is in use: %w", err)
	}
	defer free()
	if !to.Runs(v) && to.Left(v) == "" {
		if err := to.copied(from, v); err != nil {
			return err
		}
	}
	raw, err := os.ReadFile(program)
	if err != nil {
		return err
	}
	if is, err := os.ReadFile(p.starter()); err != nil || !bytes.Equal(is, raw) {
		if err := instead(p.starter(), raw); err != nil {
			return err
		}
	}
	if to.Runs(v) && to.CanQueue(v) {
		if err := to.Point(Next, v); err != nil {
			return err
		}
	}
	return p.Lead()
}

// Renew has version v, which runs, replace the starter of an older one: an
// update brings only the version's own folder, and whoever installed 0.1 has
// a starter that nobody signed. While a newer version is there the starter is
// that one's to replace. Unless it gives an error there is nothing left to do.
func (p Place) Renew(v string) error {
	f := p.Folder
	raw, err := os.ReadFile(f.Program(v, Starter+"-starter"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil // it brings none
	}
	if err != nil {
		return err
	}
	late := time.Now().Add(10 * time.Second)
	free, err := f.Lock(func() bool { time.Sleep(50 * time.Millisecond); return time.Now().Before(late) })
	if err != nil {
		return err
	}
	defer free()
	for _, other := range f.Versions() {
		if version.Newer(other, v) {
			return nil
		}
	}
	if !f.Came(v) {
		return errors.New("this version didn't come up yet")
	}
	is := func() bool { b, err := os.ReadFile(p.starter()); return err == nil && bytes.Equal(b, raw) }
	if is() {
		return nil
	}
	if err := instead(p.starter(), raw); err != nil {
		return err
	}
	if !is() {
		return errors.New("the one before still runs")
	}
	return nil
}

// Part is a new folder in f for a version that isn't whole yet. It is left alone
// by Tidy until gone, which removes it, or the end of this process.
func (f Folder) Part() (dir string, gone func(), err error) {
	if dir, err = os.MkdirTemp(string(f), ".part-"); err != nil {
		return "", nil, err
	}
	free, err := holdPart(dir)
	if err != nil {
		os.RemoveAll(dir)
		return "", nil, err
	}
	return dir, func() { os.RemoveAll(dir); free() }, nil
}

// copied copies version v from another folder.
func (f Folder) copied(from Folder, v string) error {
	part, gone, err := f.Part()
	if err != nil {
		return err
	}
	defer gone()
	if err := copyTree(filepath.Join(string(from), v), part); err != nil {
		return err
	}
	if icon, err := os.ReadFile(filepath.Join(string(from), "afloat.svg")); err == nil {
		if err := write(filepath.Join(string(f), "afloat.svg"), icon, 0o644); err != nil {
			return err
		}
	}
	return f.Add(part, v)
}

// copyTree copies files and folders without links or marks.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil || rel == "." {
			return err
		}
		at := filepath.Join(to, rel)
		info, err := e.Info()
		if err != nil {
			return err
		}
		switch {
		case e.IsDir():
			return os.Mkdir(at, 0o755)
		case info.Mode().IsRegular():
			if Mark(rel) {
				return nil
			}
			in, err := os.Open(path)
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := os.OpenFile(at, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm()|0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, in)
			return errors.Join(err, out.Close())
		}
		return fmt.Errorf("%s is neither a file nor a folder", rel)
	})
}

// Add makes the folder part, which lies in f and holds all of v, that version.
// It counts only once it is on the disk. The folder is locked.
func (f Folder) Add(part, v string) error {
	if !version.Is(v) || there(f.in(v, whole)) {
		return fmt.Errorf("version %q can't be added", v)
	}
	err := filepath.WalkDir(part, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return disk.Sync(path)
	})
	if err != nil {
		return err
	}
	if err := os.Chmod(part, 0o755); err != nil {
		return err
	}
	if there(f.in(v, whole)) { // it may run by now
		return fmt.Errorf("version %q is there already", v)
	}
	if err := os.RemoveAll(filepath.Join(string(f), v)); err != nil { // half of one
		return err
	}
	step()
	if err := disk.Rename(part, filepath.Join(string(f), v)); err != nil {
		return err
	}
	if err := disk.Sync(string(f)); err != nil {
		return err
	}
	return f.mark(v, whole, v)
}

// Tidy removes the versions that nothing leads to and that don't run, and what
// was left half done. Of one that was left only that is kept, so that it isn't
// taken again.
func (f Folder) Tidy() {
	stays := map[string]bool{f.At(Now): true, f.At(Before): true, f.At(Next): true}
	for _, v := range f.Versions() {
		if stays[v] || f.held(v) {
			continue
		}
		why := f.Left(v)
		os.Remove(f.in(v, whole)) // first: it is no version from here on
		if why == "" {
			os.RemoveAll(filepath.Join(string(f), v))
			continue
		}
		all, _ := os.ReadDir(filepath.Join(string(f), v))
		for _, e := range all {
			if e.Name() != left {
				os.RemoveAll(f.in(v, e.Name()))
			}
		}
	}
	parts, _ := filepath.Glob(filepath.Join(string(f), ".part-*"))
	for _, p := range parts {
		if !partHeld(p) {
			os.RemoveAll(p)
		}
	}
	sweep()
}

// Remove takes Afloat off the computer, but nothing that it saved, and
// nothing that is another Afloat's. Nothing of it may run.
func (p Place) Remove() error {
	if p.Folder.Running() != "" {
		return errors.New("Afloat is running")
	}
	var errs []error
	gone := func(path string) {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	errs = append(errs, p.unlead(gone))
	for _, v := range p.Folder.Versions() {
		p.Folder.gone(v)
		errs = append(errs, disk.RemoveAll(filepath.Join(string(p.Folder), v)))
	}
	parts, _ := filepath.Glob(filepath.Join(string(p.Folder), ".part-*"))
	for _, part := range parts {
		errs = append(errs, os.RemoveAll(part))
	}
	notes, _ := filepath.Glob(filepath.Join(string(p.Folder), ".updates.json.*.tmp")) // cut off while it was written
	for _, n := range notes {
		gone(n)
	}
	for _, path := range []string{p.starter(), filepath.Join(string(p.Folder), "afloat.svg")} { // likewise
		gone(path + fresh)
	}
	errs = append(errs, away(p.starter()), p.Folder.Starting())
	for _, name := range []string{Notes, Now, Before, Next, Now + ".new", Before + ".new", Next + ".new", "afloat.svg", "lock"} {
		gone(filepath.Join(string(p.Folder), name))
	}
	gone(string(p.Folder)) // only if nothing else is in it
	return errors.Join(errs...)
}
