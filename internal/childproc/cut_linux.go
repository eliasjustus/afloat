package childproc

import (
	"os"
	"syscall"
)

// Cut says that a program was ended, or crashed, before it came to its end.
func Cut(p *os.ProcessState) bool {
	s, ok := p.Sys().(syscall.WaitStatus)
	return ok && s.Signaled()
}

// Illegal says that it asked for what this processor can't do.
func Illegal(p *os.ProcessState) bool {
	s, ok := p.Sys().(syscall.WaitStatus)
	return ok && s.Signaled() && s.Signal() == syscall.SIGILL
}
