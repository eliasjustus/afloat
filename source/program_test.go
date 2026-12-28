package source

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"afloat/source/standin"
)

// The test's own program is the stand-in: a source as somebody else may
// write it, in the manner that AFLOAT_STANDIN names.
func TestMain(m *testing.M) {
	if how := os.Getenv("AFLOAT_STANDIN"); how != "" {
		standin.Run(how)
		return
	}
	if dir := os.Getenv("AFLOAT_SERVES"); dir != "" {
		serveInvented(dir)
		return
	}
	os.Exit(m.Run())
}

func load(t *testing.T, how string, env ...string) (*Program, Source, error) {
	p := &Program{Wait: 4 * time.Second, Command: func() *exec.Cmd {
		c := exec.Command(os.Args[0])
		c.Env = append(env, "AFLOAT_STANDIN="+how)
		return c
	}}
	t.Cleanup(p.Close)
	s, err := p.Load(context.Background())
	return p, s, err
}

func TestProgram(t *testing.T) {
	_, s, err := load(t, "well")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	found, err := s.Search(ctx, "song")
	if err != nil || len(found) != 2 || found[0].Key != "standin:a" || found[1].Key.Source() != "standin" {
		t.Fatal(found, err)
	}
	if l, places, err := s.Open(ctx, "https://standin.example/l"); err != nil || l.ID != "standin:l" || len(places) != 2 {
		t.Fatal(l, places, err)
	}
	if next, err := s.After(ctx, found[0]); err != nil || len(next) != 1 {
		t.Fatal(next, err)
	}
	if at, err := s.Stream(ctx, Want{Address: found[0].Address}); err != nil || at.Length != 200*time.Second {
		t.Fatal(at, err)
	}
	if _, err := s.Stream(ctx, Want{Address: "https://standin.example/bad"}); err == nil {
		t.Fatal("an address on this computer was taken")
	}
	if !s.Takes("https://standin.example/a") || s.Takes("https://soundcloud.com/a/b/s-secret") {
		t.Fatal("takes the wrong addresses")
	}
	for range 2 { // the second time it isn't asked
		if _, err := s.Ask(ctx, found[0]); KindOf(err) != Limited {
			t.Fatal(err)
		}
	}
	if _, err := s.Search(ctx, "song"); KindOf(err) != Limited {
		t.Fatal("asked in its quiet")
	}
}

func TestProgramThatFails(t *testing.T) {
	t.Parallel()
	if _, _, err := load(t, "silent"); err == nil {
		t.Fatal("a silent one was taken")
	}
	for _, how := range []string{"hangs", "crashes", "rubbish", "endless"} {
		t.Run(how, func(t *testing.T) {
			p, s, err := load(t, how)
			if err != nil {
				t.Fatal(err)
			}
			for range again + 1 {
				if _, err := s.Search(context.Background(), "song"); KindOf(err) != Passing {
					t.Fatal(err)
				}
			}
			p.mu.Lock()
			runs := len(p.ends)
			p.mu.Unlock()
			if runs != again {
				t.Fatal("ran", runs, "times")
			}
		})
	}
}

// The sites of the sources that Afloat brings along, and what is no site in
// the internet, aren't anybody else's.
func TestProgramTakesNoOnesSites(t *testing.T) {
	for _, site := range []string{"www.youtube.com", "YouTube.com", "youtu.be", "api.soundcloud.com", "soundcloud.com", "localhost", "nas.local", "127.0.0.1", "[::1]", "com", "soundcloud.com.", "*.example", "a b.example"} {
		if _, _, err := load(t, "well", "AFLOAT_STANDIN_SITE="+site); err == nil {
			t.Errorf("a source for %q was taken", site)
		}
	}
	if _, s, err := load(t, "well", "AFLOAT_STANDIN_SITE=notyoutube.com"); err != nil || !s.Takes("https://notyoutube.com/a") {
		t.Error(err)
	}
}

// Who is called off neither waits for a run that says nothing nor ends it for
// the others.
func TestProgramCalledOff(t *testing.T) {
	p, s, err := load(t, "stuck", "AFLOAT_STANDIN_MARK="+t.TempDir()+"/ran")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Search(t.Context(), "song"); KindOf(err) != Passing {
		t.Fatal(err)
	}
	go s.Search(t.Context(), "another") // waits for the whole start
	time.Sleep(50 * time.Millisecond)
	for range 3 {
		ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
		began := time.Now()
		_, err := s.Search(ctx, "song")
		stop()
		if took := time.Since(began); err == nil || took > time.Second {
			t.Errorf("%v after %v", err, took)
		}
		s.Takes("https://standin.example/a") // while it starts
	}
	began := time.Now()
	p.Close()
	if took := time.Since(began); took > time.Second {
		t.Error("closed after", took)
	}
}

// One that leaves its process group is ended all the same.
func TestProgramThatLeaves(t *testing.T) {
	t.Parallel()
	p, s, err := load(t, "leaves")
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	r := p.run
	p.mu.Unlock()
	soon := func(what string, most time.Duration, f func()) {
		over := make(chan struct{})
		go func() { f(); close(over) }()
		select {
		case <-over:
		case <-time.After(most):
			t.Errorf("%s isn't over after %v", what, most)
		}
	}
	soon("a question", 6*time.Second, func() {
		if _, err := s.Search(t.Context(), "song"); KindOf(err) != Passing {
			t.Error(err)
		}
	})
	soon("closing", 2*time.Second, p.Close)
	if r.cmd.ProcessState == nil {
		r.cmd.Process.Kill()
		t.Error("it still runs")
	}
}

// A run that ends right after its first line isn't taken for one that answers.
// Its end and its start are held up together, so that either can come first.
func TestProgramThatEndsAtOnce(t *testing.T) {
	t.Parallel()
	for range 300 {
		p := &Program{Wait: 4 * time.Second, Command: func() *exec.Cmd {
			return exec.Command("/bin/sh", "-c", `sleep .003; echo '{"afloat":1,"id":"standin","name":"S","sites":["standin.example"]}'`)
		}}
		loaded := make(chan error, 1)
		go func() { _, err := p.Load(t.Context()); loaded <- err }()
		var r *run
		for until := time.Now().Add(p.Wait + margin); r == nil; {
			p.mu.Lock()
			if r = p.last; r != nil {
				time.Sleep(8 * time.Millisecond)
			}
			p.mu.Unlock()
			if r == nil {
				if time.Now().After(until) {
					t.Fatal("no run started")
				}
				time.Sleep(time.Millisecond)
			}
		}
		if err := <-loaded; err != nil {
			t.Fatal(err)
		}
		<-r.over
		p.mu.Lock()
		left := p.run != nil
		p.mu.Unlock()
		if left {
			t.Fatal("a run that is over is still the one that answers")
		}
	}
}

func TestKindOfSeveral(t *testing.T) {
	missing, passing, limited := Fail(Missing, "m"), Fail(Passing, "p"), Fail(Limited, "l")
	for _, c := range []struct {
		err  error
		is   Kind
		soon bool
	}{
		{errors.Join(missing, passing), Passing, true},
		{errors.Join(missing, fmt.Errorf("read: %w", limited)), Limited, true},
		{errors.Join(passing, missing), Passing, true},
		{errors.Join(missing, Fail(SignIn, "s")), Missing, false},
		{errors.New("other"), Unclear, false},
		{nil, Unclear, false},
	} {
		if KindOf(c.err) != c.is || Soon(c.err) != c.soon {
			t.Errorf("%v: %v, soon %v", c.err, KindOf(c.err), Soon(c.err))
		}
	}
	if !Has(errors.Join(passing, missing), Missing) || Has(passing, Missing) {
		t.Error("a kind among several isn't found")
	}
}
