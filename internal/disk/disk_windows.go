package disk

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// Rename gives a file or folder another name, also that of a file that is
// there. On Windows that fails while anybody reads either of them, as a virus
// scanner does with every new file: it is tried for a while.
func Rename(from, to string) error {
	return patiently(func() error { return os.Rename(from, to) })
}

// RemoveAll removes a file or a folder with all that is in it, for which that
// is so, too.
func RemoveAll(path string) error {
	return patiently(func() error { return os.RemoveAll(path) })
}

// patiently tries again while another program holds the file.
func patiently(try func() error) error {
	for until := time.Now().Add(3 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		err := try()
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) || time.Now().After(until) {
			return err
		}
	}
}

// Sync has a file on the disk when it returns. Names Windows writes down by
// itself.
func Sync(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return err
	}
	var f *os.File
	if err := patiently(func() (err error) { f, err = os.OpenFile(path, os.O_RDWR, 0); return err }); err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
