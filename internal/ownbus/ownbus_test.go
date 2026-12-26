package ownbus

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) { os.Exit(Main(m)) }

// What a test starts on its bus finds nothing of the listener's session: the
// desktop's services took over its folder of documents once.
func TestNothingOfTheSession(t *testing.T) {
	if !Here() {
		t.Skip("needs dbus-run-session")
	}
	for _, name := range []string{"DISPLAY", "WAYLAND_DISPLAY", "HYPRLAND_INSTANCE_SIGNATURE"} {
		if v, ok := os.LookupEnv(name); ok {
			t.Errorf("%s is %q", name, v)
		}
	}
	run := os.Getenv("XDG_RUNTIME_DIR")
	info, err := os.Stat(run)
	if err != nil || info.Mode().Perm() != 0o700 || filepath.Base(filepath.Dir(run)) == "user" {
		t.Errorf("the runtime folder is %q: %v", run, err)
	}
}
