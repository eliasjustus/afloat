package carry

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"afloat/internal/paths"
)

func archive(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := tar.NewWriter(z)
	for _, f := range [][2]string{{"Afloat/Afloat" + paths.Exe, "the starter"}, {"Afloat/.afloat/", ""}, {"Afloat/.afloat/1.2/", ""}, {"Afloat/.afloat/1.2/afloat" + paths.Exe, "the player"}, {"Afloat/.afloat/1.2/whole", "1.2\n"}} {
		h := &tar.Header{Name: f[0], Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(f[1]))}
		if f[1] == "" {
			h.Typeflag = tar.TypeDir
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(f[1]))
	}
	w.Close()
	z.Close()
	return out.Bytes()
}

func TestItIsWholeAgain(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TMP", os.Getenv("TMPDIR"))
	at := filepath.Join(t.TempDir(), "Afloat-1.2.exe")
	made := func(spoil func([]byte) []byte) {
		out := bytes.NewBufferString("a program")
		if err := Append(out, bytes.NewReader(archive(t))); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(at, spoil(out.Bytes()), 0o755)
	}
	made(func(b []byte) []byte { return b })
	from, starter, gone, err := Unpack(at)
	if err != nil || !from.Runs("1.2") {
		t.Fatal(from, err)
	}
	if raw, _ := os.ReadFile(starter); string(raw) != "the starter" {
		t.Errorf("%s holds %q", starter, raw)
	}
	if raw, _ := os.ReadFile(from.Program("1.2", "afloat")); string(raw) != "the player" {
		t.Errorf("the player is %q", raw)
	}
	gone()
	for what, spoil := range map[string]func([]byte) []byte{
		"cut off":        func(b []byte) []byte { return b[:len(b)-30] },
		"half":           func(b []byte) []byte { return b[:len(b)/2] },
		"only a program": func(b []byte) []byte { return []byte("a program") },
		"nothing":        func(b []byte) []byte { return nil },
		"a changed byte": func(b []byte) []byte { b[60] ^= 1; return b },
		"a wrong length": func(b []byte) []byte { b[len(b)-tail+7] = 0x80; return b },
		"far too long":   func(b []byte) []byte { b[len(b)-tail+2] = 0xff; return b },
	} {
		made(spoil)
		if _, _, _, err := Unpack(at); err == nil {
			t.Errorf("%s: it is taken", what)
		}
	}
	if left, _ := os.ReadDir(os.Getenv("TMPDIR")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}
