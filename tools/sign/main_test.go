package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"afloat/internal/testpath"
	"afloat/internal/updates"
)

func TestSign(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	if err := run([]string{"key", at("key")}); err != nil {
		t.Fatal(err)
	}
	was, _ := os.ReadFile(at("key"))
	if info, _ := os.Stat(at("key")); !testpath.Has(info, 0o600) {
		t.Errorf("others can read the key: %v", info.Mode())
	}
	if err := run([]string{"key", at("key")}); err == nil {
		t.Error("a key was written over")
	}
	if now, _ := os.ReadFile(at("key")); string(now) != string(was) {
		t.Error("the key is another")
	}
	os.WriteFile(at("afloat-1.2-x86_64.tar.gz"), []byte("an archive"), 0o644)
	if err := run([]string{"list", at("key"), at("afloat-1.2-x86_64.tar.gz")}); err != nil {
		t.Fatal(err)
	}
	seed, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(string(was)))
	public := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	list, _ := os.ReadFile(at(updates.Systems["linux"].List))
	sig, _ := os.ReadFile(at(updates.Systems["linux"].List + ".sig"))
	if err := updates.Verify(public, list, sig); err != nil || !strings.Contains(string(list), `"1.2"`) {
		t.Errorf("%v: %s", err, list)
	}
	if strings.Contains(string(list)+string(sig), strings.TrimSpace(string(was))) {
		t.Error("the key is in it")
	}
	// Windows has a list of its own.
	other := updates.Systems["windows"]
	os.WriteFile(at(other.Archive("1.2")), []byte("another"), 0o644)
	if err := run([]string{"list", at("key"), at(other.Archive("1.2"))}); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(at(updates.Systems["linux"].List)); string(now) != string(list) {
		t.Error("the list for Linux is another")
	}
	if its, _ := os.ReadFile(at(other.List)); !strings.Contains(string(its), "afloat windows") {
		t.Errorf("%s", its)
	}
	for _, wrong := range [][]string{{"list", at("key"), at("key")}, {"list", at("afloat-1.2-x86_64.tar.gz"), at("afloat-1.2-x86_64.tar.gz")}, {"list", at("key"), at("afloat-1.3-x86_64.tar.gz")}, {}} {
		if run(wrong) == nil {
			t.Errorf("%q does something", wrong)
		}
	}
}
