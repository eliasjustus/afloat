package ytdlp

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

// The archive for Windows is unpacked once, and its version read without
// running it.
func TestWindowsRelease(t *testing.T) {
	exe := []byte("MZ")
	for _, c := range utf16.Encode([]rune("ProductVersion\x00\x002026.12.12\x00")) {
		exe = binary.LittleEndian.AppendUint16(exe, c)
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, body := range map[string][]byte{"yt-dlp.exe": exe, "_internal/base.zip": []byte("x")} {
		w, _ := z.Create(name)
		w.Write(body)
	}
	z.Close()
	if v := inside(b.Bytes()); v != "2026.12.12" {
		t.Errorf("version %q", v)
	}
	cache := t.TempDir()
	real := filepath.Join(cache, "2026.12.12", release)
	os.MkdirAll(filepath.Dir(real), 0o700)
	os.WriteFile(real, b.Bytes(), 0o600)
	c, err := Prepare(cache, real)
	if err != nil {
		t.Fatal(err)
	}
	path, args := Command(cache, real, c)
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, exe) || args[0] != "--ignore-config" {
		t.Errorf("%s %q: %v", path, args, err)
	}
}

// The real one, named in AFLOAT_YTDLP: its version is read, and it runs.
func TestRealRelease(t *testing.T) {
	real := os.Getenv("AFLOAT_YTDLP")
	if real == "" {
		t.Skip("set AFLOAT_YTDLP to a yt-dlp_win.zip to run it")
	}
	b, err := os.ReadFile(real)
	if err != nil {
		t.Fatal(err)
	}
	v := inside(b)
	c, err := Prepare(t.TempDir(), real)
	if err != nil {
		t.Fatal(err)
	}
	path, _ := c.program()
	out, err := exec.Command(path, "--ignore-config", "--version").CombinedOutput()
	if err != nil || string(bytes.TrimSpace(out)) != v || v == "" {
		t.Errorf("read %q, it says %q, %v", v, out, err)
	}
}
