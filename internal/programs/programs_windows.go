package programs

import (
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"afloat/internal/lock"
)

const StarterFile = "Afloat.exe"

// Only an administrator may make links on Windows, so what leads to a version
// is a small file with its number.
func leads(link string) (string, error) {
	raw, err := os.ReadFile(link)
	return strings.TrimSpace(string(raw)), err
}

func lead(link, v string) error {
	f, err := os.OpenFile(link, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(v + "\n")
	if err == nil {
		err = f.Sync()
	}
	if failed := f.Close(); err == nil {
		err = failed
	}
	return err
}

// A folder can't be held on Windows, so a file beside it is.
const heldPart = ".held"

func holdPart(dir string) (free func(), err error) {
	h, err := lock.Take(dir + heldPart)
	if err != nil {
		return nil, err
	}
	return func() { os.Remove(dir + heldPart); h.Free() }, nil
}

func partHeld(path string) bool { return lock.Busy(strings.TrimSuffix(path, heldPart) + heldPart) }

func starts(dir string) bool { return true }

// Still can't be told on Windows.
func (f Folder) Still(v string) bool { return false }

// gone waits until none of v's programs is there any more: its player no longer
// holds v a moment before it has ended, and the window ends after it. Windows
// keeps their files as long. What stays is ended, with no player to lose by it.
func (f Folder) gone(v string) {
	for end := time.Now().Add(settle); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		any := false
		if f.each(v, func(*os.Process) { any = true }); !any {
			return
		}
	}
	f.End(v, os.Kill)
}

// each is called for every process whose program lies in v's folder.
func (f Folder) each(v string, do func(*os.Process)) {
	dir, err := filepath.EvalSymlinks(filepath.Join(string(f), v))
	if err != nil {
		return
	}
	all, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(all)
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(all, &e); err == nil; err = windows.Process32Next(all, &e) {
		if e.ProcessID == 0 || int(e.ProcessID) == os.Getpid() {
			continue
		}
		p, err := os.FindProcess(int(e.ProcessID)) // before it is looked at, so that it is still the same one
		if err != nil {
			continue
		}
		if program := programOf(e.ProcessID); len(program) > len(dir) && strings.EqualFold(program[:len(dir)+1], dir+`\`) {
			do(p)
		}
		p.Release()
	}
}

func programOf(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	name := make([]uint16, 32<<10)
	n := uint32(len(name))
	if windows.QueryFullProcessImageName(h, 0, &name[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(name[:n])
}
