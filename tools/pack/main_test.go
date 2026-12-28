package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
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
	public, readErr := io.ReadAll(read)
	read.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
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
	secret, err := os.ReadFile(key)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(secret)))
	if err != nil || len(seed) != ed25519.SeedSize {
		t.Fatal("invalid seed")
	}
	want := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	if string(bytes.TrimSpace(public)) != base64.StdEncoding.EncodeToString(want) {
		t.Fatal("the public key printed doesn't match the saved key")
	}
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
