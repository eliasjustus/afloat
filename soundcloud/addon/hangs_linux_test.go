package addon

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"testing"
	"time"

	"afloat/source"
)

// Signed out while the add-on hangs or is gone: at once here, and the values
// are erased before anything is asked with them.
func TestSignOutWithoutItsAddOn(t *testing.T) {
	for _, how := range []string{"hangs", "gone"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			f, c := clouded(t, time.Hour)
			var cmd *exec.Cmd
			gone := false
			var mu sync.Mutex
			var noted source.Remembered
			f.set = func(p *source.Program) {
				p.Grace = time.Second
				p.Command = func() *exec.Cmd {
					if cmd = f.command(); gone {
						cmd = exec.Command("/nowhere/afloat-soundcloud")
					}
					return cmd
				}
				p.Was, p.Remember = noted, func(r source.Remembered) error { mu.Lock(); noted = r; mu.Unlock(); return nil }
			}
			p, s := f.starts(t, &told{})
			is(t, s, anna)
			if how == "hangs" {
				syscall.Kill(cmd.Process.Pid, syscall.SIGSTOP)
				time.Sleep(200 * time.Millisecond) // until all of it stands
			} else {
				gone = true
				cmd.Process.Kill()
				time.Sleep(200 * time.Millisecond)
			}
			at := time.Now()
			if err := s.Account.SignIn.Out(t.Context()); !errors.Is(err, source.ErrLater) {
				t.Error(err)
			}
			if took := time.Since(at); took > 12*time.Second || s.Account.SignIn.State() != (source.Signed{}) {
				t.Error(took, s.Account.SignIn.State())
			}
			p.Close()
			if _, err := os.Stat(f.account); err != nil || !noted.Out || noted.ID != 0 {
				t.Fatal(err, noted)
			}
			gone = false
			_, _, before := c.counts()
			_, s = f.starts(t, &told{})
			if got := s.Account.SignIn.State(); got != (source.Signed{}) {
				t.Error(got)
			}
			if err := reads(t.Context(), s); source.KindOf(err) != source.SignIn {
				t.Error("asked with it:", err)
			}
			if _, err := os.Stat(f.account); err == nil {
				t.Error("it is still there")
			}
			if _, _, now := c.counts(); now != before {
				t.Error("it was shown", now-before, "times")
			}
			soon(t, "nothing left to do", func() bool { mu.Lock(); defer mu.Unlock(); return noted == source.Remembered{} })
		})
	}
}

// A sign-out that isn't answered in time is still done by the same run as soon
// as that goes on, and who signs in after it stays signed in.
func TestSignOutOfOneThatHangs(t *testing.T) {
	for n := range 4 {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			f, c := clouded(t, time.Hour)
			var cmd *exec.Cmd
			var mu sync.Mutex
			var last source.Remembered
			f.set = func(p *source.Program) {
				p.Command = func() *exec.Cmd { cmd = f.command(); return cmd }
				p.Remember = func(r source.Remembered) error { mu.Lock(); last = r; mu.Unlock(); return nil }
			}
			p, s := f.starts(t, &told{})
			in := s.Account.SignIn
			is(t, s, anna)
			cmd.Process.Signal(syscall.SIGSTOP)
			time.Sleep(200 * time.Millisecond) // until all of it stands
			if err := in.Out(t.Context()); !errors.Is(err, source.ErrLater) || in.State() != (source.Signed{}) {
				t.Error(err, in.State())
			}
			cmd.Process.Signal(syscall.SIGCONT)
			gone := func() bool { _, err := os.Stat(f.account); return errors.Is(err, os.ErrNotExist) }
			soon(t, "the file's end", gone)
			soon(t, "that it is known", func() bool { mu.Lock(); defer mu.Unlock(); return !last.Out })
			if id, _, err := in.Who(t.Context(), []string{"invented-access-1", "invented-next-1"}); err != nil || id != 7 {
				t.Fatal(id, err)
			}
			if err := in.Take(t.Context(), 7, false); err != nil {
				t.Fatal(err)
			}
			is(t, s, anna)
			p.Close()
			_, s = f.starts(t, &told{})
			is(t, s, anna)
			c.one(f)
		})
	}
}

func TestSignOutThatIsNotNoted(t *testing.T) {
	t.Parallel()
	f, _ := clouded(t, time.Hour)
	var cmd *exec.Cmd
	f.set = func(p *source.Program) {
		p.Command = func() *exec.Cmd { cmd = f.command(); return cmd }
		p.Remember = func(r source.Remembered) error {
			if r.Out {
				return errors.New("no space left on device")
			}
			return nil
		}
	}
	_, s := f.starts(t, &told{})
	is(t, s, anna)
	cmd.Process.Signal(syscall.SIGSTOP)
	time.Sleep(200 * time.Millisecond)
	defer cmd.Process.Signal(syscall.SIGCONT)
	if err := s.Account.SignIn.Out(t.Context()); err == nil || errors.Is(err, source.ErrLater) {
		t.Error(err)
	}
}
