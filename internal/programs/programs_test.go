package programs

import (
	"os"
	"path/filepath"
	"testing"
)

type stopped struct{}

// a makes a folder with these versions, each whole and with the marks named.
func a(t *testing.T, versions map[string][]string, links map[string]string) Folder {
	f := Folder(t.TempDir())
	for v, marks := range versions {
		os.Mkdir(f.in(v, ""), 0o755)
		for _, m := range append(marks, whole) {
			os.WriteFile(f.in(v, m), []byte("x\n"), 0o644)
		}
	}
	for l, v := range links {
		lead(filepath.Join(string(f), l), v)
	}
	return f
}

// stoppedAt does what with the power cut before its nth change, and says
// whether it got that far.
func stoppedAt(n int, what func()) (cut bool) {
	defer func(was func()) { step = was }(step)
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(stopped); !ok {
				panic(r)
			}
			cut = true
		}
	}()
	step = func() {
		if n--; n < 0 {
			panic(stopped{})
		}
	}
	what()
	return false
}

func TestTakingTheNext(t *testing.T) {
	for n := 0; ; n++ {
		f := a(t, map[string][]string{"1.0": {came}, "1.1": {came}, "1.2": nil}, map[string]string{Now: "1.1", Before: "1.0", Next: "1.2"})
		cut := stoppedAt(n, func() { f.Settle() })
		if v := f.At(Now); !f.Runs(v) || v != "1.2" && !f.Came(v) {
			t.Errorf("cut at %d: %q would run", n, v)
		}
		for range 2 {
			if err := f.Settle(); err != nil {
				t.Error(err)
			}
		}
		if f.At(Now) != "1.2" || f.At(Before) != "1.1" || f.At(Next) != "" || f.Spare("1.2") != "1.1" {
			t.Errorf("cut at %d: now %s, before %s, next %s", n, f.At(Now), f.At(Before), f.At(Next))
		}
		if !cut {
			if n < 5 {
				t.Errorf("only %d steps were tried", n)
			}
			break
		}
	}
}

func TestGoingBack(t *testing.T) {
	for n := 0; ; n++ {
		f := a(t, map[string][]string{"1.1": {came}, "1.2": nil}, map[string]string{Now: "1.2", Before: "1.1"})
		cut := stoppedAt(n, func() { f.Leave("1.2", "why") })
		if v := f.At(Now); v != "1.1" && v != "1.2" {
			t.Fatalf("cut at %d: now %q", n, v)
		}
		was := f.Left("1.2")
		f.Settle()
		if was != "" && f.At(Now) != "1.1" || was == "" && f.At(Now) != "1.2" {
			t.Errorf("cut at %d: %q, now %s", n, was, f.At(Now))
		}
		if !cut {
			if was != "why" {
				t.Errorf("left because of %q", was)
			}
			break
		}
	}
}

// What must never be started, whatever leads to it.
func TestNotTaken(t *testing.T) {
	for name, c := range map[string]struct {
		versions map[string][]string
		next     string
	}{
		"older":     {map[string][]string{"1.1": {came}, "1.0": nil}, "1.0"},
		"itself":    {map[string][]string{"1.1": {came}}, "1.1"},
		"left once": {map[string][]string{"1.1": {came}, "1.2": {left}}, "1.2"},
		"not there": {map[string][]string{"1.1": {came}}, "1.2"},
		"elsewhere": {map[string][]string{"1.1": {came}}, "../1.2"},
	} {
		f := a(t, c.versions, map[string]string{Now: "1.1", Next: c.next})
		if err := f.Settle(); err != nil || f.At(Now) != "1.1" || f.At(Before) != "" {
			t.Errorf("%s: %v, now %s, before %s", name, err, f.At(Now), f.At(Before))
		}
		if _, err := os.Lstat(filepath.Join(string(f), Next)); err == nil {
			t.Errorf("%s: it would be tried for ever", name)
		}
	}
	f := a(t, map[string][]string{"1.1": {came}, "1.2": nil}, map[string]string{Now: "1.1", Next: "1.2"})
	os.Remove(f.in("1.2", whole)) // cut off while it was unpacked
	if f.Settle(); f.At(Now) != "1.1" {
		t.Errorf("half a version was taken")
	}
	// One that never came up is nothing to go back to.
	f = a(t, map[string][]string{"1.0": {came}, "1.1": nil, "1.2": nil}, map[string]string{Now: "1.1", Before: "1.0", Next: "1.2"})
	if f.Settle(); f.At(Now) != "1.2" || f.Spare("1.2") != "1.0" {
		t.Errorf("now %s, spare %s", f.At(Now), f.Spare("1.2"))
	}
}

func TestHold(t *testing.T) {
	f := a(t, map[string][]string{"1.0": nil, "1.1": nil}, nil)
	if r := f.Running(); r != "" {
		t.Errorf("%s runs", r)
	}
	Hold(f.in("1.1", "afloat"))
	Hold(f.in("1.1", "afloat"))
	if r := f.Running(); r != "1.1" {
		t.Errorf("%q runs", r)
	}
	Hold(filepath.Join(t.TempDir(), "afloat")) // in no such folder: nothing
}

// An update brings only the version's own folder: the starter of 0.1, which
// nobody signed, would stay for good.
func TestTheStarterOfAnUpdate(t *testing.T) {
	const old, fresh = "starter of 0.1", "starter of 0.2"
	for _, c := range []struct {
		name     string
		versions map[string][]string
		brings   bool
		becomes  string
		again    bool // it has to be tried once more
	}{
		{"it came up", map[string][]string{"0.1": {came}, "0.2": {came}}, true, fresh, false},
		{"it didn't yet", map[string][]string{"0.1": {came}, "0.2": nil}, true, old, true},
		{"it brings none", map[string][]string{"0.1": {came}, "0.2": {came}}, false, old, false},
		{"a newer one waits", map[string][]string{"0.2": {came}, "0.3": nil}, true, old, false},
		{"the listener went back", map[string][]string{"0.2": {came}, "0.3": {came, left}}, true, old, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := Place{Folder: a(t, c.versions, map[string]string{Now: "0.2"})}
			os.WriteFile(p.starter(), []byte(old), 0o755)
			if c.brings {
				os.WriteFile(p.Folder.Program("0.2", "afloat-starter"), []byte(fresh), 0o755)
			}
			for range 2 {
				err := p.Renew("0.2")
				if is, _ := os.ReadFile(p.starter()); string(is) != c.becomes || (err != nil) != c.again {
					t.Errorf("%q, %v", is, err)
				}
			}
		})
	}
}

// Whatever stops it, a starter that is whole is there, and the next time does the rest.
func TestTheStarterOfAnUpdateCutShort(t *testing.T) {
	for n, cut := 0, true; cut; n++ {
		p := Place{Folder: a(t, map[string][]string{"0.1": {came}, "0.2": {came}}, map[string]string{Now: "0.2"})}
		os.WriteFile(p.starter(), []byte("old"), 0o755)
		os.WriteFile(p.Folder.Program("0.2", "afloat-starter"), []byte("fresh"), 0o755)
		cut = stoppedAt(n, func() { p.Renew("0.2") })
		if is, _ := os.ReadFile(p.starter()); string(is) != "old" && string(is) != "fresh" {
			t.Errorf("cut at %d: %q", n, is)
		}
		err := p.Renew("0.2")
		if is, _ := os.ReadFile(p.starter()); err != nil || string(is) != "fresh" {
			t.Errorf("after a cut at %d: %q, %v", n, is, err)
		}
	}
}
