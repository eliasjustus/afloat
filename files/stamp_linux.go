package files

import (
	"fmt"
	"syscall"
)

// stamp changes with the file. The time of its last change of any kind can't
// be set back, as programs do with the other one.
func stamp(path string) string {
	var s syscall.Stat_t
	if syscall.Stat(path, &s) != nil {
		return ""
	}
	return fmt.Sprintf("%d %d.%09d %d.%09d", s.Size, s.Mtim.Sec, s.Mtim.Nsec, s.Ctim.Sec, s.Ctim.Nsec)
}
