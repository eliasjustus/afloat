package main

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"

	"afloat/state"
)

// me is this user's number at Windows.
func me() (string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}

// meetingPlace is the name of the pipe where the player listens. Everybody's
// lie in one place, so it has this user's number.
func meetingPlace() (string, error) {
	who, err := me()
	return `\\.\pipe\afloat-` + who, err
}

// dial reaches the player there, if it is this user's own.
func dial(place string) (net.Conn, error) {
	wait := 2 * time.Second
	conn, err := winio.DialPipe(place, &wait)
	if err != nil {
		return nil, err
	}
	if err := own(conn); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// own says that whoever made the pipe is this user: another one could have
// taken its name before the player did.
func own(conn net.Conn) error {
	fd, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return errors.New("the pipe's owner can't be told")
	}
	is, err := windows.GetSecurityInfo(windows.Handle(fd.Fd()), windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := is.Owner()
	if err != nil {
		return err
	}
	if who, err := me(); err != nil || owner.String() != who {
		return errors.New("somebody else listens where Afloat does")
	}
	return nil
}

// listen opens the door there, for this user alone. It fails where the name is
// taken.
func listen(place string) (net.Listener, error) {
	who, err := me()
	if err != nil {
		return nil, err
	}
	return winio.ListenPipe(place, &winio.PipeConfig{SecurityDescriptor: "O:" + who + "D:P(A;;GA;;;" + who + ")", InputBufferSize: 64 << 10, OutputBufferSize: 64 << 10})
}

var allow = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

// accountDirs are the folders of this account's own Afloat, whatever the
// environment says.
func accountDirs() (state.Dirs, error) {
	own, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return state.Dirs{}, err
	}
	return state.Dirs{State: filepath.Join(own, "Afloat", "State")}, nil
}

// letFront passes on what a click gave this process: the window may come to
// the front.
func letFront() {
	const anyone = 1<<32 - 1
	allow.Call(anyone)
}

// privately is a folder of this user's alone.
func privately(string) string {
	dir := filepath.Join(os.TempDir(), "Afloat")
	os.MkdirAll(dir, 0o700)
	return dir
}

// isFull says that something wasn't written for want of room: the disk's, the
// file handle's or the listener's own.
func isFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.Errno(112)) || errors.Is(err, syscall.Errno(39)) || errors.Is(err, syscall.Errno(1295))
}

// first has Windows give this process, which does little, its turn before the
// window's drawing: where there is no graphics card that takes all there is.
func first() { windows.SetPriorityClass(windows.CurrentProcess(), windows.ABOVE_NORMAL_PRIORITY_CLASS) }

// notPrivately removes it, if nothing is in it.
func notPrivately() { os.Remove(filepath.Join(os.TempDir(), "Afloat")) }

// alones are the folders that one player has for itself. The name of its pipe
// can't be another's as it is.
func alones(dirs state.Dirs, _ string) []string { return []string{dirs.State, dirs.Cache} }
