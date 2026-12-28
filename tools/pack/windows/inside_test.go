package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"afloat/internal/carry"
	"afloat/internal/carry/invented"
)

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o755); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, folder string) (all []string) {
	t.Helper()
	list, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		all = append(all, e.Name())
	}
	return all
}

func packed(t *testing.T, folder string) string {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := tar.NewWriter(z)
	filepath.WalkDir(folder, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		b, _ := os.ReadFile(path)
		rel, _ := filepath.Rel(folder, path)
		w.WriteHeader(&tar.Header{Name: "Afloat/" + filepath.ToSlash(rel), Mode: 0o755, Size: int64(len(b))})
		_, err = w.Write(b)
		return err
	})
	w.Close()
	z.Close()
	at := filepath.Join(t.TempDir(), "a.tar.gz")
	write(t, at, out.Bytes())
	return at
}

// Windows looks at each program once it is unpacked, whatever installed it
// (0.1 was signed only as a whole, and didn't start with Smart App Control on).
func TestEveryProgramIsSigned(t *testing.T) {
	at := t.TempDir()
	tree, addons, out, signed := filepath.Join(at, "Afloat"), filepath.Join(at, "addons"), filepath.Join(at, "programs"), filepath.Join(at, "signed")
	maker := invented.Right()
	own := maker.Sign // with a certificate that its owner made
	maker.By = "Vouchers Invented"
	sign := maker.Sign
	build := func(player int) {
		os.RemoveAll(tree)
		write(t, filepath.Join(tree, "Afloat.exe"), invented.Program(1))
		in := filepath.Join(tree, ".afloat", "0.2")
		write(t, filepath.Join(in, "afloat.exe"), invented.Program(player))
		write(t, filepath.Join(in, "parts", "ffmpeg.exe"), invented.Program(3))
		write(t, filepath.Join(in, "a library with no such ending"), invented.Program(4))
		write(t, filepath.Join(in, "Qt6Core.dll"), sign(invented.Program(5)))
		write(t, filepath.Join(in, "licences", "SOURCES"), []byte("words"))
		write(t, filepath.Join(addons, "youtube-windows-amd64.exe"), invented.Program(6))
	}
	build(2)
	if err := run([]string{"unsigned", out, signed, tree, addons}); err != nil {
		t.Fatal(err)
	}
	want := []string{"Afloat.exe", "inside-a library with no such ending", "inside-afloat.exe", "inside-parts-ffmpeg.exe", "youtube-windows-amd64.exe"}
	if is := names(t, out); !slices.Equal(is, want) {
		t.Fatal("to be signed:", is)
	}

	one, addon := filepath.Join(at, "one.exe"), filepath.Join(addons, "youtube-windows-amd64.exe")
	write(t, one, sign(invented.Program(100)))
	whole := func() error { return run([]string{"whole", one, packed(t, tree), addon}) }
	if err := whole(); err == nil || !strings.Contains(err.Error(), "ffmpeg.exe") || !strings.Contains(err.Error(), "youtube") || !strings.Contains(err.Error(), "no such ending") {
		t.Fatal("what 0.1 was is taken, or not all of it is named:", err)
	}
	for i, name := range want {
		if err := run([]string{"put", signed, tree, addons}); err == nil {
			t.Fatalf("taken with %d of %d signed", i, len(want))
		}
		b, _ := os.ReadFile(filepath.Join(out, name))
		write(t, filepath.Join(signed, name), sign(b))
	}
	if b, _ := os.ReadFile(addon); !carry.Unsigned(b) {
		t.Fatal("something was put there although not all was signed")
	}

	// Another version, where only the player is another one.
	build(70)
	if err := run([]string{"unsigned", out, signed, tree, addons}); err != nil {
		t.Fatal(err)
	}
	if is := names(t, out); !slices.Equal(is, []string{"inside-afloat.exe"}) {
		t.Fatal("to be signed again:", is)
	}
	if is := names(t, signed); len(is) != len(want)-1 {
		t.Fatal("still signed:", is)
	}
	b, _ := os.ReadFile(filepath.Join(out, "inside-afloat.exe"))
	write(t, filepath.Join(signed, "inside-afloat.exe"), sign(invented.Program(90)))
	if run([]string{"put", signed, tree, addons}) == nil {
		t.Fatal("another program is taken for the player")
	}
	other := maker
	other.Name = "Ben Invented"
	write(t, filepath.Join(signed, "inside-afloat.exe"), other.Sign(b))
	if err := run([]string{"put", signed, tree, addons}); err == nil || !strings.Contains(err.Error(), "CN=Ben Invented: inside-afloat.exe") {
		t.Fatal("two signed them:", err)
	}
	write(t, filepath.Join(signed, "inside-afloat.exe"), sign(b))
	write(t, filepath.Join(signed, "stray.exe"), sign(b))
	if run([]string{"put", signed, tree, addons}) == nil {
		t.Fatal("a file that belongs nowhere is passed over")
	}
	os.Remove(filepath.Join(signed, "stray.exe"))
	if err := run([]string{"put", signed, tree, addons}); err != nil {
		t.Fatal(err)
	}
	if err := whole(); err != nil {
		t.Fatal(err)
	}

	if err := put(signed, []string{tree, addons}); err == nil {
		t.Fatal("what is signed already is put there again")
	}
	write(t, one, own(invented.Program(100)))
	if err := whole(); err == nil || !strings.Contains(err.Error(), "one.exe") {
		t.Fatal("nobody vouches for who signed it:", err)
	}
	write(t, one, sign(invented.Program(100)))

	// One that broke, and one that can't be read as a program of 64 bits.
	for what, b := range map[string][]byte{"broken": func() []byte { b := sign(invented.Program(9)); b[400] ^= 1; return b }(), "of another kind": []byte("MZ and nothing")} {
		write(t, filepath.Join(tree, ".afloat", "0.2", "more.dll"), b)
		if whole() == nil || run([]string{"unsigned", out, signed, tree, addons}) == nil {
			t.Errorf("one that is %s is taken", what)
		}
	}
}
