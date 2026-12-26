package paths

import (
	"path/filepath"
	"strings"
)

// ToAddress is path as an address has it: /C:/Music/a.mp3, or
// //nas/music/a.mp3 for one on another computer.
func ToAddress(path string) string {
	path = filepath.ToSlash(path)
	if drive(path) {
		return "/" + path
	}
	return path
}

// FromAddress is the path that an address has.
func FromAddress(path string) string {
	if strings.HasPrefix(path, "/") && drive(path[1:]) {
		path = path[1:]
	}
	return filepath.FromSlash(path)
}

func drive(path string) bool {
	return len(path) > 1 && path[1] == ':' && (path[0]|0x20 >= 'a' && path[0]|0x20 <= 'z')
}

// Exe ends the name of a program.
const Exe = ".exe"
