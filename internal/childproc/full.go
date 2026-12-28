package childproc

import (
	"errors"
	"runtime"
	"slices"
	"syscall"
)

// Full are the words, in lower case, with which programs and systems say that
// the computer has no room left for what they are to do, on its disk or in its
// memory.
var Full = []string{"no space left on device", "disk quota exceeded", "cannot allocate memory", "could not create temporary directory", "not enough space on the disk"}

// Why is what is added to a word that a program couldn't be started: one of
// Full where that is the reason.
func Why(err error) string {
	no := func(all ...syscall.Errno) bool {
		return slices.ContainsFunc(all, func(e syscall.Errno) bool { return errors.Is(err, e) })
	}
	switch windows := runtime.GOOS == "windows"; {
	case windows && no(112, 39): // ERROR_DISK_FULL, ERROR_HANDLE_DISK_FULL
		return ": " + Full[4]
	case !windows && no(syscall.ENOSPC):
		return ": " + Full[0]
	case !windows && no(syscall.EDQUOT):
		return ": " + Full[1]
	case no(syscall.ENOMEM) || windows && no(8, 14, 1455): // ERROR_NOT_ENOUGH_MEMORY, ERROR_OUTOFMEMORY, ERROR_COMMITMENT_LIMIT
		return ": " + Full[2]
	}
	return ""
}
