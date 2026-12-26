// Package portal asks the desktop for what only it can show: a dialog in
// which the listener chooses a file.
package portal

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"afloat/internal/com"
)

// ErrNone says that nothing was chosen.
var ErrNone = errors.New("portal: nothing was chosen")

var (
	classOpen  = com.GUID("{DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7}")
	isOpen     = com.GUID("{D57C7288-D4AD-4768-BE02-9D969532D960}")
	user32     = windows.NewLazySystemDLL("user32.dll")
	foreground = user32.NewProc("GetForegroundWindow")
	post       = user32.NewProc("PostMessageW")
)

const (
	apartment   = 0x2 // a dialog needs a thread of its own, that answers messages
	cancelled   = com.Error(0x800704C7)
	mustBeThere = 0x1000 // a file
	pathThere   = 0x800
	onDisk      = 0x40
	folders     = 0x20
	noRecent    = 0x2000000
	asPath      = 0x80058000
)

type kindOf struct{ name, names *uint16 }

// either is a pattern with both cases of a letter in brackets. Windows makes
// no difference there.
var either = regexp.MustCompile(`\[([a-z])[A-Z]\]`)

// OpenFile has the listener choose one file whose name fits a pattern, and
// waits for it. The dialog goes away when ctx ends.
func OpenFile(ctx context.Context, title, kind string, names ...string) (string, error) {
	for i, n := range names {
		names[i] = either.ReplaceAllString(n, "$1")
	}
	return open(ctx, title, mustBeThere|pathThere, &kindOf{windows.StringToUTF16Ptr(kind), windows.StringToUTF16Ptr(strings.Join(names, ";"))})
}

// OpenFolder is OpenFile for a folder.
func OpenFolder(ctx context.Context, title string) (string, error) {
	return open(ctx, title, folders|pathThere, nil)
}

func open(ctx context.Context, title string, how uintptr, kind *kindOf) (string, error) {
	type answer struct {
		path string
		err  error
	}
	thread, got := make(chan uint32, 1), make(chan answer, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := windows.CoInitializeEx(0, apartment); err != nil && err != syscall.Errno(1) { // it is so already
			thread <- 0
			got <- answer{"", fmt.Errorf("portal: %w", err)}
			return
		}
		defer windows.CoUninitialize()
		thread <- windows.GetCurrentThreadId()
		path, err := choose(title, how, kind)
		got <- answer{path, err}
	}()
	id := <-thread
	select {
	case a := <-got:
		return a.path, a.err
	case <-ctx.Done():
	}
	for { // it may be opening just now
		closeAll(id)
		select {
		case <-got:
			return "", ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func choose(title string, how uintptr, kind *kindOf) (string, error) {
	d, err := com.Create(classOpen, isOpen)
	if err != nil {
		return "", fmt.Errorf("portal: %w", err)
	}
	defer d.Release()
	head := windows.StringToUTF16Ptr(title)
	errs := []error{d.Call(17, uintptr(unsafe.Pointer(head))), d.Call(9, how|onDisk|noRecent)}
	if kind != nil {
		errs = append(errs, d.Call(4, 1, uintptr(unsafe.Pointer(kind))))
	}
	if err := errors.Join(errs...); err != nil {
		return "", fmt.Errorf("portal: %w", err)
	}
	if err := d.Call(3, ours()); err == cancelled {
		return "", ErrNone
	} else if err != nil {
		return "", fmt.Errorf("portal: %w", err)
	}
	var item *com.Object
	if err := d.Call(20, uintptr(unsafe.Pointer(&item))); err != nil {
		return "", fmt.Errorf("portal: %w", err)
	}
	defer item.Release()
	var name *uint16
	if err := item.Call(5, asPath, uintptr(unsafe.Pointer(&name))); err != nil {
		return "", errors.New("portal: what was chosen is no file on this computer")
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(name))
	return windows.UTF16PtrToString(name), nil
}

// ours is Afloat's window if the listener is in it: the dialog comes before
// that one. Otherwise it would open behind it.
func ours() uintptr {
	w, _, _ := foreground.Call()
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(w), &pid); err != nil {
		return 0
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(h)
	name := make([]uint16, 32<<10)
	n := uint32(len(name))
	if windows.QueryFullProcessImageName(h, 0, &name[0], &n) != nil || !strings.EqualFold(filepath.Base(windows.UTF16ToString(name[:n])), "afloat-window.exe") {
		return 0
	}
	return w
}

// closeAll closes the windows of a thread.
func closeAll(thread uint32) {
	enum.Call(uintptr(thread), closer, 0)
}

var (
	enum   = user32.NewProc("EnumThreadWindows")
	closer = syscall.NewCallback(func(w, _ uintptr) uintptr {
		const closes = 0x10
		post.Call(w, closes, 0, 0)
		return 1
	})
)
