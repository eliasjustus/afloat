package ytdlp

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

// This test's program is yt-dlp where it is called so. What it says of itself
// stands at its end.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) != "yt-dlp.exe" {
		os.Exit(m.Run())
	}
	self, _ := os.Executable()
	raw, _ := os.ReadFile(self)
	version := said(raw[len(raw)-400:])
	switch {
	case strings.HasSuffix(string(raw), "unfit"):
		os.Exit(1)
	case slices.Contains(os.Args, "--version"):
		fmt.Println(version)
	default:
		fmt.Println("ran " + version)
	}
}

func its(version string) []byte {
	self, _ := os.Executable()
	raw, _ := os.ReadFile(self)
	for _, c := range utf16.Encode([]rune("ProductVersion\x00\x00" + version + "\x00")) {
		raw = binary.LittleEndian.AppendUint16(raw, c)
	}
	return append(raw, make([]byte, 200)...)
}

func tool(version string) []byte { return archive(its(version)) }

func unfitTool(version string) []byte { return archive(append(its(version), "unfit"...)) }

func archive(exe []byte) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, body := range map[string][]byte{"yt-dlp.exe": exe, "_internal/base_library.zip": []byte("made")} {
		w, _ := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		w.Write(body)
	}
	z.Close()
	return b.Bytes()
}

func needs(*testing.T, string) {}

// another is as if Smart App Control had been turned on or off.
func another(string) bool {
	was := guarded()
	guarded = func() bool { return !was }
	return true
}
