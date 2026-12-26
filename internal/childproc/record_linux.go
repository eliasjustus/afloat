package childproc

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Stat returns the fields of /proc/pid/stat after the command name, which
// may hold spaces and parentheses.
func Stat(pid int) []string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return nil
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return nil
	}
	return strings.Fields(s[i+1:])
}

// StartTime is the start time of pid ("" if it does not exist).
func StartTime(pid int) string {
	if f := Stat(pid); len(f) >= 20 {
		return f[19]
	}
	return ""
}

// Process groups. Every helper the engine starts (yt-dlp, ffmpeg, ffprobe)
// runs in a process group of its own, created at its start, and the engine
// stops each group with the load or seek it belongs to. So that a crash
// leaves nothing running, each group is recorded in a private directory right after
// its start and forgotten once it has been stopped and reaped; the next
// start stops every group still recorded. (Should Afloat die between a
// start and its record, the kernel kills the helper: see the engine's
// commands.)
//
// A record is the file <dir>/<pgid> holding "pgid starttime", the start
// time of the group's leader. A pgid can't be reused while any process is
// in that group; once the group is empty, the number can come back only as
// the pid of a new process, which then has another start time.
// RecordGroup records the process group of pid (its leader, just started
// and held until this returns) and returns the function that forgets it.
// A group that can't be recorded must not run: the error says why.
func RecordGroup(groupsDir string, pid int) (func(), error) {
	if groupsDir == "" {
		return func() {}, nil
	}
	start := StartTime(pid)
	if start == "" {
		return nil, fmt.Errorf("process %d is gone", pid)
	}
	if err := os.MkdirAll(groupsDir, 0o700); err != nil { // a cleaning program can take the cache at any time
		return nil, err
	}
	file := filepath.Join(groupsDir, strconv.Itoa(pid))
	tmp := filepath.Join(groupsDir, "."+strconv.Itoa(pid)+".tmp")
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(pid)+" "+start+"\n"), 0o600); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	if err := os.Rename(tmp, file); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	return func() { os.Remove(file) }, nil
}

// SetupGroups makes dir the record of process groups, after stopping every
// group an earlier run left (checked by identity) and emptying it.
func SetupGroups(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	StopLeftGroups(dir)
	CleanDir(dir)
	return nil
}

// StopLeftGroups kills every process group recorded in dir that still
// exists and belongs to the recorded leader, and returns how many it found.
func StopLeftGroups(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		// Only RecordGroup's completed, private records identify a group.
		// Leave unrelated entries and links alone during recovery.
		if !e.Type().IsRegular() {
			continue
		}
		file := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		f := strings.Fields(string(b))
		if len(f) != 2 {
			continue // cut off while being written
		}
		pgid, err := strconv.Atoi(f[0])
		if err != nil || pgid <= 1 || e.Name() != strconv.Itoa(pgid) {
			continue
		}
		if _, err := strconv.ParseUint(f[1], 10, 64); err != nil {
			continue
		}
		group := syscall.Kill(-pgid, 0) != syscall.ESRCH
		switch start := StartTime(pgid); {
		case start != "" && start != f[1]:
			// The number now belongs to another process.
		case group:
			// The leader recorded, or (gone) the members it left: the
			// number can't have been reused while they are in its group.
			if err := syscall.Kill(-pgid, syscall.SIGKILL); err != nil {
				continue
			}
			n++
		}
		os.Remove(file)
	}
	return n
}
