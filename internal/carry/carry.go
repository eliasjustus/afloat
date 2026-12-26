// Package carry has one file be a program and all that it is to install: the
// archive stands behind the program, then how long it is, then a mark. A
// signature for Windows may follow, which covers all of it.
package carry

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"

	"afloat/internal/paths"
	"afloat/internal/programs"
)

const mark = "Afloat carries\n"

const (
	tail = 8 + len(mark)
	most = 300 << 20
)

// Append puts the archive in behind the program that out holds.
func Append(out io.Writer, in io.Reader) error {
	n, err := io.Copy(out, in)
	if err != nil {
		return err
	}
	_, err = out.Write(append(binary.LittleEndian.AppendUint64(nil, uint64(n)), mark...))
	return err
}

// Archive is what file carries.
func Archive(file *os.File) (*io.SectionReader, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	end := info.Size()
	if at, ok := signature(file, end); ok {
		end = at.table
	}
	// Whoever signs it first fills it up with zeros to a multiple of eight.
	b := make([]byte, tail+7)
	from := max(0, end-int64(len(b)))
	n, err := file.ReadAt(b[:end-from], from)
	if err != nil && err != io.EOF {
		return nil, err
	}
	b = bytes.TrimRight(b[:n], "\x00")
	if len(b) < tail || string(b[len(b)-len(mark):]) != mark {
		return nil, errors.New("it carries nothing")
	}
	to := from + int64(len(b)-tail)
	long := binary.LittleEndian.Uint64(b[len(b)-tail:])
	if long > most || int64(long) > to {
		return nil, errors.New("it carries nothing")
	}
	return io.NewSectionReader(file, to-int64(long), int64(long)), nil
}

// Unpack unpacks what the file at self carries into a folder that is removed
// by gone. It gives the folder of versions in it, and its starter.
func Unpack(self string) (from programs.Folder, starter string, gone func(), err error) {
	file, err := os.Open(self)
	if err != nil {
		return "", "", nil, err
	}
	defer file.Close()
	archive, err := Archive(file)
	if err != nil {
		return "", "", nil, err
	}
	dir, gone, err := programs.Moment("", "afloat-new")
	if err != nil {
		return "", "", nil, err
	}
	if err := programs.Unpack(context.Background(), archive, dir, "Afloat/"); err != nil {
		gone()
		return "", "", nil, err
	}
	return programs.Folder(filepath.Join(dir, programs.Inside)), filepath.Join(dir, "Afloat"+paths.Exe), gone, nil
}
