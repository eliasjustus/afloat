package lock

import (
	"os"

	"golang.org/x/sys/windows"
)

// hold locks one byte far behind the end: on Windows nobody else could read
// what lies under a lock.
func hold(path string, alone, make bool) (*Held, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	how, access := uint32(windows.OPEN_EXISTING), uint32(windows.GENERIC_READ)
	if make {
		how, access = windows.OPEN_ALWAYS, windows.GENERIC_READ|windows.GENERIC_WRITE
	}
	// It may be renamed and removed while it is held, as on Linux.
	h, err := windows.CreateFile(name, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, how,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	kind := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if alone {
		kind |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	if err := windows.LockFileEx(h, kind, 0, 1, 0, &windows.Overlapped{OffsetHigh: 0x40000000}); err != nil {
		windows.CloseHandle(h)
		if err == windows.ERROR_LOCK_VIOLATION || err == windows.ERROR_IO_PENDING {
			err = ErrHeld
		}
		return nil, err
	}
	return &Held{os.NewFile(uintptr(h), path), path}, nil
}
