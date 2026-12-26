package programs

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"afloat/internal/lock"
)

// A player that starts while another process looks whether one runs is seen
// as running all the same.
func TestHeldWhileOneLooks(t *testing.T) {
	f := Folder(t.TempDir())
	os.Mkdir(filepath.Join(string(f), "1.0"), 0o755)
	mark := f.in("1.0", whole)
	os.WriteFile(mark, []byte("1.0\n"), 0o644)
	looks, err := lock.Take(mark)
	if err != nil {
		t.Fatal(err)
	}
	gone := make(chan bool)
	time.AfterFunc(100*time.Millisecond, func() { looks.Free(); close(gone) })
	Hold(filepath.Join(filepath.Dir(mark), "afloat"))
	defer func() {
		if running != nil {
			running.Free()
			running = nil
		}
	}()
	<-gone
	if got := f.Running(); got != "1.0" {
		t.Errorf("%q runs", got)
	}
}
