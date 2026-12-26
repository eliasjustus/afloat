package main

import (
	"os/user"
	"path/filepath"
	"runtime"
	"testing"

	"afloat/state"
)

// Only the listener's own Afloat writes to the real inbox.
func TestWhoWritesToTheRealInbox(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", me.HomeDir)
	usual, err := accountDirs()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" && usual.State != filepath.Join(me.HomeDir, ".local/state/afloat") {
		t.Errorf("the usual folder: %q", usual.State)
	}
	t.Setenv("AFLOAT_PRIVATE_BUS", "")
	t.Setenv("AFLOAT_FEEDBACK", "")
	if to := inbox(true, usual); to != "" {
		t.Errorf("the installed one: %q", to)
	}
	if to := inbox(false, usual); to != "off" {
		t.Errorf("one that isn't installed: %q", to)
	}
	if to := inbox(true, state.Dirs{State: t.TempDir()}); to != "off" {
		t.Errorf("another folder: %q", to)
	}
	t.Setenv("AFLOAT_PRIVATE_BUS", "1")
	if to := inbox(true, usual); to != "off" {
		t.Errorf("a bus of its own: %q", to)
	}
	t.Setenv("AFLOAT_PRIVATE_BUS", "")
	if runtime.GOOS == "linux" { // Windows says itself where the folders are
		t.Setenv("HOME", t.TempDir())
		if to := inbox(true, usual); to != "off" {
			t.Errorf("another home: %q", to)
		}
	}
	t.Setenv("AFLOAT_FEEDBACK", "http://127.0.0.1:18787/messages")
	if to := inbox(false, usual); to != "http://127.0.0.1:18787/messages" {
		t.Errorf("an inbox to try with: %q", to)
	}
}
