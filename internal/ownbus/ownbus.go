// Package ownbus runs tests on a session bus of their own.
package ownbus

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// It starts no services: the usual one would start the desktop's own for
// whoever calls them, and those find the listener's screen by themselves.
const config = `<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>unix:tmpdir=/tmp</listen>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
`

// Main runs a package's tests on a bus that is there for them alone, without
// a screen or the session's runtime folder; where there can't be one, without a bus.
func Main(m *testing.M) int {
	run, err := exec.LookPath("dbus-run-session")
	if err != nil || Here() {
		return m.Run()
	}
	folder, err := os.MkdirTemp("", "afloat-bus-")
	if err != nil {
		return 1
	}
	defer os.RemoveAll(folder)
	file := filepath.Join(folder, "bus.conf")
	if err := os.WriteFile(file, []byte(config), 0o600); err != nil {
		return 1
	}
	runtime := filepath.Join(folder, "run")
	if err := os.Mkdir(runtime, 0o700); err != nil {
		return 1
	}
	cmd := exec.Command(run, append([]string{"--config-file=" + file, "--"}, os.Args...)...)
	for _, v := range os.Environ() {
		switch name, _, _ := strings.Cut(v, "="); {
		case name == "DISPLAY", name == "WAYLAND_DISPLAY", name == "XDG_RUNTIME_DIR",
			strings.HasPrefix(name, "DBUS_"), strings.HasPrefix(name, "HYPRLAND_"):
		default:
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "AFLOAT_PRIVATE_BUS=1", "XDG_RUNTIME_DIR="+runtime)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if cmd.Run() != nil {
		return 1
	}
	return 0
}

// Here says that the session bus is such a one.
func Here() bool { return os.Getenv("AFLOAT_PRIVATE_BUS") == "1" }
