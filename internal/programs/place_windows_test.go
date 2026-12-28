package programs

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Whatever is in the way, a starter is there at every moment.
func TestAStarterIsAlwaysThere(t *testing.T) {
	if os.Getenv("AFLOAT_WAITS") != "" {
		time.Sleep(time.Minute)
		return
	}
	self, _ := os.Executable()
	older, _ := os.ReadFile(self)
	newer := []byte("a newer starter")
	for _, c := range []struct {
		name          string
		runs, scanned bool
		most          time.Duration
		becomes       []byte
	}{
		{"nothing in the way", false, false, time.Second, newer},
		{"the new one is looked at", false, true, 3 * time.Second, newer},
		{"the old one runs", true, false, 5 * time.Second, older},
		{"both", true, true, 5 * time.Second, older},
	} {
		t.Run(c.name, func(t *testing.T) {
			starter := filepath.Join(t.TempDir(), StarterFile)
			os.WriteFile(starter, older, 0o755)
			if c.runs {
				cmd := exec.Command(starter, "-test.run=^TestAStarterIsAlwaysThere$")
				cmd.Env = append(os.Environ(), "AFLOAT_WAITS=1")
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				defer func() { cmd.Process.Kill(); cmd.Wait() }()
				time.Sleep(200 * time.Millisecond)
			}
			var gone atomic.Int32
			scanned := false
			if c.scanned {
				was := step
				defer func() { step = was }()
				// Take the scanner's handle after the file reaches disk and before the rename.
				step = func() {
					name, _ := windows.UTF16PtrFromString(starter + fresh)
					h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
					if err != nil {
						t.Error(err)
						return
					}
					scanned = true
					time.AfterFunc(time.Second, func() { windows.CloseHandle(h) })
				}
			}
			stop, over := make(chan bool), make(chan bool)
			go func() {
				defer close(over)
				for {
					select {
					case <-stop:
						return
					default:
					}
					if _, err := os.Lstat(starter); os.IsNotExist(err) {
						gone.Add(1)
					}
				}
			}()
			begin := time.Now()
			err := instead(starter, newer)
			took := time.Since(begin)
			close(stop)
			<-over
			is, _ := os.ReadFile(starter)
			if err != nil || gone.Load() != 0 || !bytes.Equal(is, c.becomes) || took > c.most {
				t.Errorf("%v after %v; %d times none was there; %d bytes", err, took, gone.Load(), len(is))
			}
			if c.scanned && (!scanned || took < time.Second) {
				t.Error("the scanner never held up the rename")
			}
			if all, _ := os.ReadDir(filepath.Dir(starter)); len(all) != 1 && !c.scanned {
				t.Errorf("left %v", all)
			}
		})
	}
}

// A player lets go of its version before it has ended, and so does the window.
func TestRemovedWhileProgramsEnd(t *testing.T) {
	if d, err := time.ParseDuration(os.Getenv("AFLOAT_ENDS")); err == nil {
		time.Sleep(d)
		return
	}
	self, _ := os.Executable()
	for _, ends := range []string{"1s", "1m"} { // the last one never does by itself
		p := Place{a(t, map[string][]string{"0.1": nil}, map[string]string{Now: "0.1"}), filepath.Join(t.TempDir(), "no.lnk"), `Software\Afloat-none`, `Software\Afloat-none`}
		program := p.Folder.Program("0.1", "afloat")
		raw, _ := os.ReadFile(self)
		os.WriteFile(program, raw, 0o755)
		cmd := exec.Command(program, "-test.run=^TestRemovedWhileProgramsEnd$")
		cmd.Env = append(os.Environ(), "AFLOAT_ENDS="+ends)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		go cmd.Wait()
		if err := p.Remove(); err != nil || there(string(p.Folder)) {
			t.Errorf("one that ends after %s: %v, still there: %v", ends, err, there(string(p.Folder)))
		}
	}
}

// What a process that was ended left among the temporary folders goes, and
// what one uses stays.
func TestSweep(t *testing.T) {
	t.Setenv("TMP", t.TempDir())
	used, gone, err := Moment("", "afloat-new")
	if err != nil {
		t.Fatal(err)
	}
	left := filepath.Join(os.TempDir(), "afloat-start-1")
	os.MkdirAll(filepath.Join(left, "in"), 0o700)
	os.WriteFile(filepath.Join(left, uses), nil, 0o600)
	other := filepath.Join(os.TempDir(), "another's")
	os.Mkdir(other, 0o700)
	sweep()
	if there(left) || !there(used) || !there(other) {
		t.Errorf("left %v, used %v, another's %v", there(left), there(used), there(other))
	}
	if gone(); there(used) {
		t.Error("it stays")
	}
}
