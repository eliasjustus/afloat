package ytdlp

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// fileID identifies a file's content: device, inode, size and modification
// time.
type fileID struct {
	dev, ino uint64
	size     int64
	mtime    syscall.Timespec
}

func identity(info os.FileInfo) fileID {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}
	}
	return fileID{st.Dev, st.Ino, st.Size, st.Mtim}
}

// toDisk has all that was written on the file system of dir reach the disk.
func toDisk(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return unix.Syncfs(int(f.Fd()))
}
