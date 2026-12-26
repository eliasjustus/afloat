package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"afloat/internal/testpath"
)

func TestPack(t *testing.T) {
	at := t.TempDir()
	key, program := filepath.Join(at, "key"), filepath.Join(at, "program")
	os.WriteFile(program, []byte("a program"), 0o600)
	read, write, _ := os.Pipe()
	was := os.Stdout
	os.Stdout = write
	err := run([]string{"-new", "-key", key})
	os.Stdout = was
	write.Close()
	public, _ := io.ReadAll(read)
	if is, _ := os.Stat(key); err != nil || !testpath.Has(is, 0o600) {
		t.Fatal(err)
	}
	if run([]string{"-new", "-key", key}) == nil {
		t.Error("a key was written over")
	}
	if err := run([]string{"-key", key, "-id", "youtube", "-name", "YouTube", "-version", "0.1", "-from", "https://sources.example/a", program, at}); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(at, "youtube-*"))
	secret, _ := os.ReadFile(key)
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if !bytes.Contains(b, bytes.TrimSpace(public)) || bytes.Contains(b, bytes.TrimSpace(secret)) {
			t.Error(f, "holds the wrong half of the key")
		}
	}
	if len(files) != 2 {
		t.Error(files)
	}
	for _, no := range [][]string{{}, {"-key", program, program, at}, {"-key", key, program, at}, {"-key", key, "-id", "server", "-name", "A", "-version", "1.0", program, at}} {
		if run(no) == nil {
			t.Error("made:", no)
		}
	}
}
