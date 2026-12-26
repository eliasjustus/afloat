// Package paths turns a file's path into the one of an address (file://…) and
// back, and one that begins with ~ into a whole one.
package paths

import (
	"os"
	"path/filepath"
	"strings"
)

// Whole is path with the listener's home for a ~ that it begins with.
func Whole(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") && !strings.HasPrefix(path, "~"+string(filepath.Separator)) {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, path[1:])
}
