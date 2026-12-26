package outside

import (
	"os"
	"testing"
)

// Where nothing can be written down, nothing has changed, and it is said.
func TestFullDisk(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may write anywhere")
	}
	m := newMaker()
	s := shelf(t, t.TempDir(), "")
	one, _ := m.makes(t, "invented", "0.1", "one")
	two, _ := m.makes(t, "invented", "0.2", "two")
	os.Chmod(s.folder, 0o500)
	if _, err := add(t, s, one); err == nil || len(s.All()) != 0 {
		t.Error(err, s.All())
	}
	os.Chmod(s.folder, 0o700)
	add(t, s, one)
	os.Chmod(s.path("invented"), 0o500)
	if a, err := add(t, s, two); err == nil {
		t.Error(a)
	}
	os.Chmod(s.path("invented"), 0o700)
	if a, _ := s.Here("invented"); a.Version != "0.1" || a.Next != "" {
		t.Error(a)
	}
	if _, err := add(t, s, two); err != nil {
		t.Error(err)
	}
}
