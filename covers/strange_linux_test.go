package covers

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// What lies in the folder under a cover's name and is none is made anew.
func TestStrangeThingsInTheFolder(t *testing.T) {
	s, w := shelf(t, func(string) (int, []byte) { return 200, painted(50, 50) })
	a := at("https://i1.sndcdn.com/a.png")
	path, err := s.Path(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(t.TempDir(), strings.Repeat("ab", 16)+".jpg")
	os.WriteFile(mine, []byte("mine"), 0o600)
	long := time.Now().Add(-1000 * time.Hour)
	os.Chtimes(mine, long, long)
	for name, put := range map[string]func(){
		"a link": func() { os.Symlink(mine, path) }, "a dangling link": func() { os.Symlink(mine+"no", path) },
		"an empty file": func() { os.WriteFile(path, nil, 0o600) }, "a pipe": func() { syscall.Mkfifo(path, 0o600) },
	} {
		os.Remove(path)
		put()
		asked := len(w.asked)
		if got, err := s.Path(t.Context(), a); err != nil || got != path || len(w.asked) != asked+1 || !blue(opened(t, path).At(25, 25)) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
		if i, _ := os.Lstat(path); !i.Mode().IsRegular() {
			t.Errorf("%s is still there", name)
		}
	}
	// Only its own go when it makes room, also where the folder leads elsewhere.
	other := filepath.Join(filepath.Dir(mine), "holiday.jpg")
	os.WriteFile(other, make([]byte, 1000), 0o600)
	os.Chtimes(other, long, long)
	s.folder, s.room = filepath.Dir(mine), 1
	s.tidy(1)
	if raw, _ := os.ReadFile(other); len(raw) != 1000 {
		t.Error("a stranger's picture is gone")
	}
}
