package updates

import (
	"os"
	"testing"
)

// No room, or a folder that can't be written: what is there runs on.
func TestNoRoom(t *testing.T) {
	s := open(t)
	s.offers("1.1", whole("1.1"))
	k := s.keeper()
	f := string(s.place.Folder)
	os.Chmod(f, 0o555)
	defer os.Chmod(f, 0o755)
	k.once(t.Context())
	s.asUsual("read only")
	if k.State().Ready {
		t.Error("something is ready")
	}
}
