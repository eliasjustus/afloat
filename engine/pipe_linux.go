package engine

import (
	"os"
	"syscall"
	"unsafe"
)

// widen has a pipe hold a whole block, so that whoever fills it waits less.
func widen(w *os.File) {
	syscall.Syscall(syscall.SYS_FCNTL, w.Fd(), syscall.F_SETPIPE_SZ, rangeBlock)
}

// waiting says whether something lies in a pipe. It allocates once.
func waiting(r *os.File) func() bool {
	conn, err := r.SyscallConn()
	if err != nil {
		return func() bool { return false }
	}
	var n int32
	ask := func(fd uintptr) {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCINQ, uintptr(unsafe.Pointer(&n))); e != 0 {
			n = 0
		}
	}
	return func() bool { return conn.Control(ask) == nil && n > 0 }
}
