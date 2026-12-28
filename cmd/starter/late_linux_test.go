package main

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"afloat/internal/lock"
)

// A player that stood still for long and goes on has the time that it needs to
// end as usual: it may be renewing the sign-in.
func TestItGoesOnLate(t *testing.T) {
	t.Parallel()
	p := here(t, "frozen")
	p.most, p.ends = "1500ms", "4500ms"
	_, said := p.click()
	p.until("it says that none came", func() bool { return said() != "" })
	raw, _ := os.ReadFile(p.file("pid"))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	go func() {
		time.Sleep(3 * time.Second) // long after the first 1.5, and well before the end also on a busy computer
		syscall.Kill(pid, syscall.SIGCONT)
	}()
	if said, _, code := p.starts("before"); code != 0 {
		t.Errorf("%q, %d", said, code)
	}
	if raw, _ := os.ReadFile(p.file("renewed")); len(raw) == 0 {
		t.Error("it was cut off")
	}
	p.want("back", "1.0", "1.0")
}

func TestNoPlaceForWindowSign(t *testing.T) {
	p := here(t, "works")
	dir := t.TempDir()
	for _, name := range []string{"up", "inherited", "said"} {
		if err := os.WriteFile(dir+"/"+name, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := p.cmd()
	cmd.Dir = dir
	cmd.Env = append(cmd.Env, "TMPDIR="+dir+"/missing", "XDG_RUNTIME_DIR="+dir+"/missing", "AFLOAT_UP="+dir+"/inherited")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%s: %v", out, err)
	}
	p.want("no sign", "1.1", "1.1")
	for _, name := range []string{"up", "inherited", "said"} {
		if b, err := os.ReadFile(dir + "/" + name); err != nil || string(b) != name {
			t.Errorf("%s changed: %q, %v", name, b, err)
		}
	}
}

func TestLateFailureAfterAnotherClick(t *testing.T) {
	for _, how := range []string{"works", "window", "read-only folder"} {
		t.Run(how, func(t *testing.T) {
			p := here(t, "never")
			p.most = "500ms"
			first, said := p.click()
			p.until("it waits", func() bool { return said() != "" && !lock.Busy(p.file("lock")) })
			readOnly := how == "read-only folder"
			if readOnly {
				how = "works"
				if err := os.Chmod(string(p.Folder), 0o500); err != nil {
					t.Fatal(err)
				}
				defer os.Chmod(string(p.Folder), 0o700)
			}
			if err := os.WriteFile(p.file("1.1/how"), []byte(how), 0o644); err != nil {
				t.Fatal(err)
			}
			p.most = "" // this click finds a window that comes, however slow the computer is
			if _, _, code := p.starts(); code != 0 {
				t.Fatal(code)
			}
			if readOnly {
				if err := os.Chmod(string(p.Folder), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			p.want("another click", "1.1", map[string]string{"works": "1.1", "window": "1.0"}[how])
			p.end()
			if err := os.Remove(p.file("1.1/how")); err != nil {
				t.Fatal(err)
			}
			if err := first.Wait(); err != nil {
				t.Fatal(err)
			}
			p.want("after quit", "1.1", "")
			if how == "works" && (!p.Came("1.1") || p.Tries("1.1") != 0) {
				t.Error("the later success is forgotten")
			}
		})
	}
}

func TestLateFailureAlone(t *testing.T) {
	p := here(t, "never")
	p.most = "500ms"
	first, said := p.click()
	p.until("it waits", func() bool { return said() != "" })
	if err := os.Remove(p.file("1.1/how")); err != nil {
		t.Fatal(err)
	}
	if err := first.Wait(); err != nil {
		t.Fatal(err)
	}
	p.want("after a slow failure", "1.1", "1.0")
	if p.Tries("1.1") != 1 {
		t.Error("its failure wasn't counted")
	}
}

func TestOtherWindowMarksStay(t *testing.T) {
	for _, kind := range []string{"file", "link", "inside"} {
		t.Run(kind, func(t *testing.T) {
			p := here(t, "works")
			dir := p.file(".afloat-waiting")
			path := dir
			switch kind {
			case "link":
				if err := os.Symlink(t.TempDir(), dir); err != nil {
					t.Fatal(err)
				}
				path += "/start"
			case "inside":
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				path += "/start"
			}
			if err := os.WriteFile(path, []byte("mine"), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, word := range []string{"window", "remove"} {
				if said, _, code := p.starts(word); word == "window" && code != 0 {
					t.Fatal(said)
				}
				if raw, err := os.ReadFile(path); err != nil || string(raw) != "mine" {
					t.Fatalf("after %s: %q, %v", word, raw, err)
				}
			}
		})
	}
}
