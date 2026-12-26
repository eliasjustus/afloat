package programs

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"afloat/internal/com"
	"afloat/internal/disk"
	"afloat/internal/version"
)

// Place is where a downloaded Afloat lives on this computer, and what leads
// there.
type Place struct {
	Folder Folder
	Menu   string // the shortcut in the start menu
	Apps   string // the entry among the installed apps, in this user's registry
	Starts string // the registry's place of what starts at login
}

// Usual is that place for the listener whose home it is.
func Usual(home string) Place {
	dir := func(name, usual string) string {
		if d := os.Getenv(name); filepath.IsAbs(d) {
			return d
		}
		return filepath.Join(home, usual)
	}
	return Place{Folder(filepath.Join(dir("LOCALAPPDATA", `AppData\Local`), `Programs\Afloat`)),
		filepath.Join(dir("APPDATA", `AppData\Roaming`), `Microsoft\Windows\Start Menu\Programs\Afloat.lnk`),
		`Software\Microsoft\Windows\CurrentVersion\Uninstall\Afloat`, `Software\Microsoft\Windows\CurrentVersion\Run`}
}

// AppID is what Windows calls Afloat by: the shortcut's and the window's are
// one button in the taskbar.
const AppID = "Afloat.Afloat"

var (
	classLink = com.GUID("{00021401-0000-0000-C000-000000000046}")
	isLink    = com.GUID("{000214F9-0000-0000-C000-000000000046}")
	isFile    = com.GUID("{0000010B-0000-0000-C000-000000000046}")
	isStore   = com.GUID("{886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99}")
)

type propertyKey struct {
	of windows.GUID
	n  uint32
}

type propertyValue struct {
	kind uint16
	_    [3]uint16
	text *uint16
	_    uintptr
}

// shortcut writes one that opens program.
func shortcut(at, program string) error {
	if err := com.Ready(); err != nil {
		return err
	}
	link, err := com.Create(classLink, isLink)
	if err != nil {
		return err
	}
	defer link.Release()
	text := func(s string) uintptr { return uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(s))) }
	const (
		setDescription, setFolder, setPath = 7, 9, 20
		setValue, commit                   = 6, 7
		save                               = 6
	)
	if err := errors.Join(link.Call(setPath, text(program)), link.Call(setFolder, text(filepath.Dir(program))), link.Call(setDescription, text("A music player"))); err != nil {
		return err
	}
	store, err := link.As(isStore)
	if err != nil {
		return err
	}
	defer store.Release()
	key := propertyKey{*com.GUID("{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}"), 5}
	const wide = 31
	value := propertyValue{kind: wide, text: windows.StringToUTF16Ptr(AppID)}
	if err := errors.Join(store.Call(setValue, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&value))), store.Call(commit)); err != nil {
		return err
	}
	file, err := link.As(isFile)
	if err != nil {
		return err
	}
	defer file.Release()
	part := at + fresh // half a shortcut would pass for another Afloat's
	if err := file.Call(save, text(part), 0); err != nil {
		os.Remove(part)
		return err
	}
	return disk.Rename(part, at)
}

// opens is the program that a shortcut opens, "" if that can't be told.
func opens(at string) string {
	if com.Ready() != nil {
		return ""
	}
	link, err := com.Create(classLink, isLink)
	if err != nil {
		return ""
	}
	defer link.Release()
	file, err := link.As(isFile)
	if err != nil {
		return ""
	}
	defer file.Release()
	const load, getPath = 5, 3
	if file.Call(load, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(at))), 0) != nil {
		return ""
	}
	path := make([]uint16, windows.MAX_PATH)
	if link.Call(getPath, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)), 0, 0) != nil {
		return ""
	}
	return windows.UTF16ToString(path)
}

func (p Place) mine() bool {
	if _, err := os.Stat(p.Menu); errors.Is(err, fs.ErrNotExist) {
		return true
	}
	return same(opens(p.Menu), p.starter())
}

// Lead has the start menu and the list of installed apps lead there.
func (p Place) Lead() error {
	if !p.mine() {
		return ErrOther
	}
	if !same(opens(p.Menu), p.starter()) {
		if err := os.MkdirAll(filepath.Dir(p.Menu), 0o755); err != nil {
			return err
		}
		if err := shortcut(p.Menu, p.starter()); err != nil {
			return err
		}
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, p.Apps, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	v := p.Folder.At(Next)
	if v == "" {
		v = p.Folder.At(Now)
	}
	var errs []error
	for name, text := range map[string]string{"DisplayName": "Afloat", "DisplayVersion": v, "DisplayIcon": p.starter(), "InstallLocation": string(p.Folder),
		"UninstallString": `"` + p.starter() + `" remove`} {
		errs = append(errs, k.SetStringValue(name, text))
	}
	for name, n := range map[string]uint32{"NoModify": 1, "NoRepair": 1, "EstimatedSize": p.Folder.size(v)} {
		errs = append(errs, k.SetDWordValue(name, n))
	}
	return errors.Join(errs...)
}

// size of a version, in KB.
func (f Folder) size(v string) uint32 {
	n := int64(0)
	if version.Is(v) {
		filepath.WalkDir(filepath.Join(string(f), v), func(_ string, e fs.DirEntry, err error) error {
			if err == nil {
				if info, err := e.Info(); err == nil && !e.IsDir() {
					n += info.Size()
				}
			}
			return nil
		})
	}
	return uint32(n >> 10)
}

// unlead takes away what leads to this Afloat.
func (p Place) unlead(gone func(path string)) error {
	gone(p.Menu + fresh)
	if _, err := os.Stat(p.Menu); err == nil && same(opens(p.Menu), p.starter()) {
		gone(p.Menu)
	}
	var errs []error
	if k, err := registry.OpenKey(registry.CURRENT_USER, p.Apps, registry.QUERY_VALUE); err == nil {
		at, _, _ := k.GetStringValue("InstallLocation")
		k.Close()
		if same(at, string(p.Folder)) {
			errs = append(errs, registry.DeleteKey(registry.CURRENT_USER, p.Apps))
		}
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, p.Starts, registry.QUERY_VALUE|registry.SET_VALUE); err == nil {
		if v, _, _ := k.GetStringValue("Afloat"); strings.HasPrefix(strings.ToLower(v), strings.ToLower(`"`+p.starter()+`"`)) {
			errs = append(errs, k.DeleteValue("Afloat"))
		}
		k.Close()
	}
	return errors.Join(errs...)
}

// instead puts another starter in the place of the one that is there, in one
// step: whatever ends this process, one is there. Windows doesn't let that
// happen while the old one runs. Then it stays: any starter leads to any
// version.
func instead(starter string, raw []byte) error {
	part := starter + fresh
	os.Remove(part)
	if err := os.WriteFile(part, raw, 0o755); err != nil {
		return err
	}
	if err := disk.Sync(part); err != nil {
		return err
	}
	step()
	err := disk.Rename(part, starter)
	if err != nil {
		os.Remove(part)
		if there(starter) {
			return nil
		}
	}
	return err
}

// away removes the starter. Where it is this program Windows keeps its file
// till it ends, and it ends once the listener has closed what it says: so the
// file goes to the folder for temporary ones and is removed from there later.
func away(starter string) error {
	os.RemoveAll(filepath.Join(os.TempDir(), "Afloat")) // the player's, which doesn't run
	sweep()
	err := os.Remove(starter)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	to := filepath.Join(os.TempDir(), "afloat-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".exe")
	if err := os.Rename(starter, to); err != nil {
		return err
	}
	later := exec.Command("cmd.exe")
	later.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW, CmdLine: `cmd.exe /d /c "for /l %i in (1,1,9999) do if exist "` + to + `" (ping -n 3 127.0.0.1 >nul & del /f "` + to + `") else exit"`}
	later.Dir = os.TempDir()
	later.Start()
	return nil
}
