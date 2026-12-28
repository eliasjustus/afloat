package childproc

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// own is a job: Windows ends all that is in it when it is told to, or when the
// last handle to it is gone, so also when this process dies.
type own struct{ job, program windows.Handle }

var resume = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")

// rights are what is done with a program here. PROCESS_ALL_ACCESS, as Go has
// it, lacks waiting for its end.
const rights = windows.SYNCHRONIZE | windows.PROCESS_TERMINATE | windows.PROCESS_SET_QUOTA | windows.PROCESS_SUSPEND_RESUME

// Held is path with args, which waits once it is started until Release.
func Held(path string, args []string) (*Group, error) {
	return &Group{Cmd: exec.Command(path, args...), held: true}, nil
}

// Start starts it in a job of its own, before it has done anything. Windows
// ends the job with this process, whatever dies says.
func (g *Group) Start(dies bool) (err error) {
	if g.job, err = windows.CreateJobObject(nil, nil); err != nil {
		return err
	}
	var limit windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limit.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if g.Most > 0 {
		limit.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY
		limit.ProcessMemoryLimit = uintptr(g.Most)
	}
	if _, err = windows.SetInformationJobObject(g.job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limit)), uint32(unsafe.Sizeof(limit))); err != nil {
		g.let()
		return err
	}
	g.Cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: !g.Seen, CreationFlags: windows.CREATE_SUSPENDED | windows.CREATE_NEW_PROCESS_GROUP}
	if !g.Seen {
		g.Cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
	}
	if g.First {
		g.Cmd.SysProcAttr.CreationFlags |= windows.ABOVE_NORMAL_PRIORITY_CLASS
	}
	if err = g.Cmd.Start(); err != nil {
		g.let()
		return err
	}
	if g.program, err = windows.OpenProcess(rights, false, uint32(g.Cmd.Process.Pid)); err == nil {
		err = windows.AssignProcessToJobObject(g.job, g.program)
	}
	if err == nil && !g.held {
		err = g.Release()
	}
	if err != nil {
		g.Cmd.Process.Kill()
		g.Cmd.Wait()
		g.over = true
		g.let()
	}
	return err
}

// Release lets a held one run.
func (g *Group) Release() error {
	if r, _, _ := resume.Call(uintptr(g.program)); int32(r) < 0 {
		return errors.New("the program can't be let go")
	}
	return nil
}

func (g *Group) kill() { windows.TerminateJobObject(g.job, 1) }

func (g *Group) let() {
	windows.CloseHandle(g.job)
	if g.program != 0 {
		windows.CloseHandle(g.program)
	}
	g.job, g.program = 0, 0
}

// Ended waits until the program has ended.
func (g *Group) Ended() {
	for {
		if got, _ := windows.WaitForSingleObject(g.program, windows.INFINITE); got == windows.WAIT_OBJECT_0 {
			return
		}
		time.Sleep(50 * time.Millisecond) // it couldn't be waited for: that is no end
	}
}

// Dies would have Windows end a program with this one; it only keeps it from
// showing a window. It is for those that soon end by themselves.
func Dies(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

var post = windows.NewLazySystemDLL("user32.dll").NewProc("PostMessageW")

// Close asks the program to end as if by hand: its windows are closed.
func (g *Group) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.over || g.Cmd.Process == nil {
		return
	}
	var in struct {
		assigned, listed uint32
		pids             [512]uintptr
	}
	if windows.QueryInformationJobObject(g.job, windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&in)), uint32(unsafe.Sizeof(in)), nil) != nil {
		return
	}
	const closes = 0x10
	windows.EnumWindows(syscall.NewCallback(func(w windows.HWND, _ uintptr) uintptr {
		var pid uint32
		windows.GetWindowThreadProcessId(w, &pid)
		for _, p := range in.pids[:min(int(in.listed), len(in.pids))] {
			if uint32(p) == pid && windows.IsWindowVisible(w) {
				post.Call(uintptr(w), closes, 0, 0)
			}
		}
		return 1
	}), nil)
}
