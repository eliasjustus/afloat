package childproc

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

type own struct{ in, out *os.File } // what a held one waits on

// held waits for a line on fd 3 (its start is on record), then runs the
// program ($0) with its arguments; at end of file it exits instead.
const held = `IFS= read -r _ <&3 || exit 125; exec "$0" "$@" 3<&-`

// Held is path with args, which waits once it is started until Release.
func Held(path string, args []string) (*Group, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("/bin/sh", append([]string{"-c", held, path}, args...)...)
	cmd.ExtraFiles = []*os.File{r}
	return &Group{Cmd: cmd, held: true, own: own{r, w}}, nil
}

// Start starts it in a process group of its own. The kernel ends the program
// when this process dies, if dies says so.
func (g *Group) Start(dies bool) error {
	g.Cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if dies {
		g.Cmd.SysProcAttr.Pdeathsig = syscall.SIGKILL
	}
	runtime.LockOSThread() // whose end the kernel would take for this process's
	err := g.Cmd.Start()
	runtime.UnlockOSThread()
	if err == nil && g.Most > 0 { // it has done little by now; without it, it runs all the same
		unix.Prlimit(g.Cmd.Process.Pid, unix.RLIMIT_DATA, &unix.Rlimit{Cur: uint64(g.Most), Max: uint64(g.Most)}, nil)
	}
	if g.held {
		g.in.Close()
		if err != nil {
			g.out.Close()
		}
	}
	return err
}

// Release lets a held one run.
func (g *Group) Release() error {
	_, err := g.out.Write([]byte("\n"))
	return err
}

// kill also ends it by its own number: it may have left the group.
func (g *Group) kill() {
	pid := g.Cmd.Process.Pid
	syscall.Kill(-pid, syscall.SIGKILL)
	syscall.Kill(pid, syscall.SIGKILL)
}

func (g *Group) let() {
	if g.held {
		g.out.Close()
	}
}

// Ended waits until the program has ended, and leaves it to be reaped: until
// then its number, and its group's, is nobody else's.
func (g *Group) Ended() {
	var info unix.Siginfo
	for errors.Is(unix.Waitid(unix.P_PID, g.Cmd.Process.Pid, &info, unix.WEXITED|unix.WNOWAIT, nil), unix.EINTR) {
	}
}

// Dies has the kernel end a program that is about to be started when the
// thread that starts it does.
func Dies(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL} }

// Close asks the program to end as if by hand.
func (g *Group) Close() { syscall.Kill(g.Cmd.Process.Pid, syscall.SIGTERM) }
