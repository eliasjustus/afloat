package files

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// stamp changes with the file. The time of its last change of any kind can't
// be set back by most programs, as they do with the other one.
func stamp(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var its struct {
		created, read, written, changed int64
		attributes                      uint32
	}
	info, err := f.Stat()
	if err != nil || windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileBasicInfo, (*byte)(unsafe.Pointer(&its)), uint32(unsafe.Sizeof(its))) != nil {
		return ""
	}
	return fmt.Sprintf("%d %d %d", info.Size(), its.written, its.changed)
}
