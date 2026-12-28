package engine

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func widen(*os.File) {}

var peekNamedPipe = windows.NewLazySystemDLL("kernel32.dll").NewProc("PeekNamedPipe")

// waiting says whether something lies in a pipe.
func waiting(r *os.File) func() bool {
	conn, err := r.SyscallConn()
	if err != nil {
		return func() bool { return false }
	}
	var n uint32
	ask := func(handle uintptr) {
		if ok, _, _ := peekNamedPipe.Call(handle, 0, 0, 0, uintptr(unsafe.Pointer(&n)), 0); ok == 0 {
			n = 0
		}
	}
	return func() bool { return conn.Control(ask) == nil && n > 0 }
}
