package ytdlp

import (
	"os"
	"time"
)

// fileID identifies a file's content: size and modification time.
type fileID struct {
	size  int64
	mtime time.Time
}

func identity(info os.FileInfo) fileID { return fileID{info.Size(), info.ModTime()} }

// toDisk: there is nothing for all of a folder on Windows.
func toDisk(string) error { return nil }
