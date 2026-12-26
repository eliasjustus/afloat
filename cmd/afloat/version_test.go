package main

import (
	"os"
	"os/exec"
	"testing"
)

// It says which it is without a home, a runtime folder or a player.
func TestVersion(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"version", "--version"} {
		cmd := exec.Command(self, word)
		cmd.Env = []string{"AFLOAT_IS_PROGRAM=1", "XDG_RUNTIME_DIR=/nowhere"}
		if out, err := cmd.Output(); err != nil || string(out) != "Afloat built from source\n" {
			t.Errorf("%s: %q, %v", word, out, err)
		}
	}
}
