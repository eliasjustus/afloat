package standin

import (
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
)

const traces = "AFLOAT_STANDIN_TRACES"

func leaves() {
	group, _ := syscall.Getpgid(os.Getppid())
	if err := syscall.Setpgid(0, group); err != nil {
		panic(err)
	}
}

// traced has a child in a session of its own trace this process for a while.
func traced() {
	if os.Getenv(traces) != "" {
		runtime.LockOSThread()
		const seize = 0x4206
		if _, _, err := syscall.RawSyscall6(syscall.SYS_PTRACE, seize, uintptr(os.Getppid()), 0, 0, 0, 0); err != 0 {
			os.Exit(1)
		}
		os.Stderr.WriteString("x")
		time.Sleep(6 * time.Second)
		os.Exit(0)
	}
	const mayTrace, anybody = 0x59616d61, ^uintptr(0)
	syscall.RawSyscall6(syscall.SYS_PRCTL, mayTrace, anybody, 0, 0, 0, 0)
	c := exec.Command(os.Args[0])
	c.Env = append(os.Environ(), traces+"=1")
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	at, _ := c.StderrPipe()
	if c.Start() != nil {
		panic("no tracer")
	}
	if n, _ := at.Read(make([]byte, 1)); n != 1 {
		panic("it can't trace")
	}
}
