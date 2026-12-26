package login

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLogin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "relative")
	e := Usual(home)
	if e.Menu != home+"/.local/share/applications/afloat.desktop" || e.Start != home+"/.config/autostart/afloat.desktop" {
		t.Fatalf("%+v", e)
	}
	self, other, link := filepath.Join(home, "version", "afloat"), filepath.Join(home, "other"), filepath.Join(home, "bin")
	os.MkdirAll(filepath.Dir(self), 0o755)
	os.WriteFile(self, nil, 0o755)
	os.WriteFile(other, nil, 0o755)
	os.Symlink(self, link)
	if e.Installed(self) || e.On() || e.Set(true) == nil || e.Set(false) != nil {
		t.Error("nothing is installed")
	}
	os.MkdirAll(filepath.Dir(e.Menu), 0o755)
	const entry = "[Desktop Entry]\nName=Afloat\n"
	os.WriteFile(e.Menu, []byte(entry), 0o644)
	if e.Installed(self) {
		t.Error("an entry that opens nothing")
	}
	os.WriteFile(e.Menu, []byte(entry+"Exec="+link+" window\n"), 0o644)
	if !e.Installed(self) || e.Installed(other) || e.Installed(home+"/none") {
		t.Error("it isn't known who is installed")
	}
	if err := e.Set(true); err != nil || !e.On() {
		t.Errorf("on: %v", err)
	}
	if raw, _ := os.ReadFile(e.Start); string(raw) != entry+"Exec="+link+" window\n" {
		t.Errorf("%q", raw)
	}
	if err := e.Set(false); err != nil || e.On() {
		t.Errorf("off: %v", err)
	}
	os.WriteFile(e.Start, []byte(entry+"Hidden=true\n"), 0o644) // as desktops turn it off
	if e.On() {
		t.Error("a hidden one starts")
	}
	if e.Set(true); !e.On() {
		t.Error("it stays hidden")
	}
}
