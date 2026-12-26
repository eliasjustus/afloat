package childproc

import (
	"fmt"
	"os"
	"strings"
)

// CleanDir empties dir.
func CleanDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		os.RemoveAll(dir + string(os.PathSeparator) + e.Name())
	}
}

// Temp makes dir (mode 0700) the folder of the children's temporary
// folders, emptied of what earlier runs left.
func Temp(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// MkdirAll accepts a symlink to a directory. Never clean its target.
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("%s must be a private directory", dir)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	CleanDir(dir)
	return nil
}

// Env returns the environment for one helper: this process's, with
// the folder for temporary files a new one in dir that is removed again by the returned function,
// once the helper and its group are gone. dir is made again if it was deleted.
func Env(dir string) ([]string, func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	tmp, err := os.MkdirTemp(dir, "run-")
	if err != nil {
		return nil, nil, err
	}
	env := []string{"TMPDIR=" + tmp, "TMP=" + tmp, "TEMP=" + tmp} // the last two are Windows'
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !strings.EqualFold(name, "TMPDIR") && !strings.EqualFold(name, "TMP") && !strings.EqualFold(name, "TEMP") {
			env = append(env, kv)
		}
	}
	return env, func() { os.RemoveAll(tmp) }, nil
}
