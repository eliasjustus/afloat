package addon

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"unicode/utf16"
)

const toolFile = "yt-dlp_win.zip"

// This test's program is yt-dlp where it is called so. Which one stands at
// its end, as Windows has it in a program.
func init() {
	if filepath.Base(os.Args[0]) != "yt-dlp.exe" {
		return
	}
	self, _ := os.Executable()
	raw, _ := os.ReadFile(self)
	version := string(regexp.MustCompile(`[0-9.]{10}`).Find(bytes.ReplaceAll(raw[len(raw)-100:], []byte{0}, nil)))
	if slices.Contains(os.Args, "--version") {
		fmt.Println(version)
	} else {
		fmt.Println(`{"url":"https://media.example/` + version + `","protocol":"https","duration":200}`)
	}
	os.Exit(0)
}

func tool(version string) []byte {
	self, _ := os.Executable()
	raw, _ := os.ReadFile(self)
	for _, c := range utf16.Encode([]rune("ProductVersion\x00\x00" + version + "\x00")) {
		raw = binary.LittleEndian.AppendUint16(raw, c)
	}
	raw = append(raw, make([]byte, 50)...)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.CreateHeader(&zip.FileHeader{Name: "yt-dlp.exe", Method: zip.Store})
	w.Write(raw)
	w, _ = z.Create("_internal/base_library.zip")
	w.Write([]byte("made"))
	z.Close()
	return b.Bytes()
}
