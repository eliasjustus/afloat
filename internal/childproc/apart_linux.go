package childproc

import (
	"os"
	"os/exec"
	"syscall"
)

// Apart has cmd, which is to be started, go on when this process has ended.
func Apart(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// Become has a program take this process's place. It returns only where that
// fails.
func Become(program string, args []string) error {
	return syscall.Exec(program, append([]string{program}, args...), os.Environ())
}
