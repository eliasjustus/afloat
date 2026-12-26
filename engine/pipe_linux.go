package engine

import (
	"os"
	"syscall"
)

// widen has a pipe hold a whole block, so that whoever fills it waits less.
func widen(w *os.File) {
	syscall.Syscall(syscall.SYS_FCNTL, w.Fd(), syscall.F_SETPIPE_SZ, rangeBlock)
}
