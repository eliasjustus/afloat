package ytdlp

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"unicode/utf16"

	"golang.org/x/sys/windows/registry"
)

// The release for Windows is an archive with yt-dlp.exe and the Python that it
// needs. The single yt-dlp.exe unpacks itself anew for every song.
const (
	release = "yt-dlp_win.zip"
	begins  = "yt-dlp.exe" // what is run of an unpacked one
)

// guarded says that Smart App Control is on. Whoever makes yt-dlp doesn't sign
// it, and then Windows starts it only where Microsoft knows that very file.
// Tests have it their way.
var guarded = func() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\CI\Policy`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	on, _, err := k.GetIntegerValue("VerifiedAndReputablePolicyState")
	return err == nil && on == 1
}

// unfit is what the listener is told of one that doesn't run here.
func unfit() string {
	if guarded() {
		return "The newest yt-dlp doesn't run here: Smart App Control in Windows may be blocking it."
	}
	return "The newest yt-dlp doesn't run on this Windows."
}

func unpacks(b []byte) bool { return bytes.HasPrefix(b, []byte("PK")) }

func runner([]byte) (string, error) { return "", nil }

func (c Copy) program() (string, []string) { return filepath.Join(c.app, begins), nil }

// unpacked is how the file itself runs: not at all.
func unpacked(string) (string, []string, error) { return "", nil, errors.New("it isn't unpacked") }

func ready(Copy, string) error { return nil }

// python is its own. With Smart App Control turned off, one that was refused
// is tried again.
func python() string {
	if guarded() {
		return "its own, guarded"
	}
	return "its own"
}

var productVersion = regexp.MustCompile(`ProductVersion\x00+([0-9.]+)`)

// inside is the version of a release file, read from what yt-dlp.exe says of
// itself without running it.
func inside(b []byte) string {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return ""
	}
	f, err := zr.Open(begins)
	if err != nil {
		return ""
	}
	defer f.Close()
	exe, _ := io.ReadAll(io.LimitReader(f, fileLimit))
	return said(exe)
}

// said is the version that a program gives itself in its resources.
func said(exe []byte) string {
	var key []byte
	for _, c := range utf16.Encode([]rune("ProductVersion")) {
		key = binary.LittleEndian.AppendUint16(key, c)
	}
	for at := bytes.Index(exe, key); at >= 0; {
		var text []uint16
		for i := at; i+1 < len(exe) && i < at+200; i += 2 {
			text = append(text, binary.LittleEndian.Uint16(exe[i:]))
		}
		if m := productVersion.FindStringSubmatch(string(utf16.Decode(text))); m != nil && numbers(m[1]) != nil {
			return m[1]
		}
		next := bytes.Index(exe[at+1:], key)
		if next < 0 {
			break
		}
		at += 1 + next
	}
	return ""
}
