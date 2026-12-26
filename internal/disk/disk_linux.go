package disk

import (
	"errors"
	"os"
)

// Rename gives a file or folder another name, also that of a file that is there.
func Rename(from, to string) error { return os.Rename(from, to) }

// RemoveAll removes a file or a folder with all that is in it.
func RemoveAll(path string) error { return os.RemoveAll(path) }

// Sync has the names in a folder written down for good.
func Sync(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
