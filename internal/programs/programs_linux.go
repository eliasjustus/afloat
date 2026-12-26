package programs

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"afloat/internal/lock"
)

func leads(link string) (string, error) { return os.Readlink(link) }
func lead(link, v string) error         { return os.Symlink(v, link) }

const StarterFile = Starter

// holdPart holds the folder of a version that isn't whole yet.
func holdPart(dir string) (free func(), err error) {
	h, err := lock.Share(dir)
	if err != nil {
		return nil, err
	}
	return h.Free, nil
}

func partHeld(dir string) bool { return lock.Busy(dir) }

// starts says that programs can be started from a folder.
func starts(dir string) bool {
	var fs unix.Statfs_t
	return unix.Statfs(dir, &fs) != nil || fs.Flags&unix.ST_NOEXEC == 0
}

// Still says that one of v's programs is stopped, or waits for the disk.
func (f Folder) Still(v string) (still bool) {
	f.each(v, func(p *os.Process) {
		tasks, _ := filepath.Glob(filepath.Join("/proc", strconv.Itoa(p.Pid), "task", "*", "stat"))
		for _, t := range tasks {
			raw, _ := os.ReadFile(t)
			_, rest, _ := strings.Cut(string(raw), ") ") // after the name
			still = still || strings.HasPrefix(rest, "T") || strings.HasPrefix(rest, "D")
		}
	})
	return still
}

// each is called for every process whose program lies in v's folder.
func (f Folder) each(v string, do func(*os.Process)) {
	dir, err := filepath.EvalSymlinks(filepath.Join(string(f), v))
	if err != nil {
		return
	}
	all, _ := os.ReadDir("/proc")
	for _, e := range all {
		n, err := strconv.Atoi(e.Name())
		if err != nil || n == os.Getpid() {
			continue
		}
		p, err := os.FindProcess(n) // before it is looked at, so that it is still the same one
		if err != nil {
			continue
		}
		if program, err := os.Readlink(filepath.Join("/proc", e.Name(), "exe")); err == nil && strings.HasPrefix(program, dir+"/") {
			do(p)
		}
		p.Release()
	}
}

// gone waits for nothing: the files of a program that still ends can be removed.
func (f Folder) gone(v string) {}
