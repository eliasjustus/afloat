package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"golang.org/x/sys/windows"

	"afloat/internal/carry"
	"afloat/internal/programs"
)

const (
	menu   = "start menu"
	partly = "This file isn't whole. Download Afloat once more."
)

// carried unpacks what the download carries into a folder for a moment.
func carried(self string) (from programs.Folder, starter string, gone func(), err error) {
	return carry.Unpack(self)
}

// paper is a file for what is said, which can be removed while it is written:
// Windows has to be told so.
func paper(dir string) (*os.File, error) {
	at, err := windows.UTF16PtrFromString(filepath.Join(dir, "said"))
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(at, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_TEMPORARY, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), "said"), nil
}

var (
	user  = windows.NewLazySystemDLL("user32.dll")
	allow = user.NewProc("AllowSetForegroundWindow")
	post  = user.NewProc("PostMessageW")
)

// letFront passes on what a click gave this process: its window may come to
// the front.
func letFront() {
	const anyone = 1<<32 - 1
	allow.Call(anyone)
}

var told sync.WaitGroup

// tell says it in a window: a click has no terminal. What there is to do goes
// on meanwhile.
func tell(what string) {
	fmt.Fprintln(os.Stderr, what)
	told.Go(func() {
		text, _ := windows.UTF16PtrFromString(what)
		title, _ := windows.UTF16PtrFromString("Afloat")
		windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND)
	})
}

// seen waits until the listener has closed what was told: it would go with
// this process.
func seen() { told.Wait() }

// outdated closes what was told before the window came: it would lie before it.
func outdated() {
	const closes = 0x10
	windows.EnumWindows(syscall.NewCallback(func(w windows.HWND, _ uintptr) uintptr {
		var pid uint32
		windows.GetWindowThreadProcessId(w, &pid)
		if pid == uint32(os.Getpid()) && windows.IsWindowVisible(w) {
			post.Call(uintptr(w), closes, 0, 0)
		}
		return 1
	}), nil)
}
