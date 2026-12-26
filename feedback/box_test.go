package feedback

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"afloat/internal/testpath"
)

// bench is a box with an inbox on this computer. Its loop is a list of jobs.
type bench struct {
	*Box
	t     *testing.T
	jobs  chan func()
	clock time.Time
	file  string
	log   bytes.Buffer
	s     *Sender
	came  *[]map[string]string
	code  int
	hold  chan struct{} // the inbox answers once this is closed
	saw   func()        // while it is asked
}

func newBench(t *testing.T) *bench {
	b := &bench{t: t, jobs: make(chan func(), 1000), clock: time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC), file: filepath.Join(t.TempDir(), "feedback.json"), code: 200}
	b.s, b.came = inboxOf(t, func(w http.ResponseWriter, r *http.Request) {
		if b.saw != nil {
			b.saw()
		}
		if b.hold != nil {
			select {
			case <-b.hold:
			case <-r.Context().Done():
			}
		}
		w.WriteHeader(b.code)
	})
	b.open()
	return b
}

func (b *bench) open(done ...string) (err error) {
	b.Box, err = Open(b.file, b.s, func(f func()) { b.jobs <- f }, slog.New(slog.NewTextHandler(&b.log, nil)))
	b.now = func() time.Time { return b.clock }
	for _, d := range done {
		b.done[d] = true
	}
	return err
}

// settle runs what comes back to the loop.
func (b *bench) settle() {
	b.work.Wait()
	for len(b.jobs) > 0 {
		(<-b.jobs)()
		b.work.Wait()
	}
}

func (b *bench) again(done ...string) { // Afloat ends and starts
	b.Close()
	for len(b.jobs) > 0 {
		<-b.jobs // the loop has ended
	}
	if err := b.open(done...); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) hears(d time.Duration) {
	for step := 20 * time.Second; d > 0; d -= step {
		b.Listen(step)
		b.clock = b.clock.Add(step)
	}
	b.settle()
}

// waits lets days pass, with a little music.
func (b *bench) waits(d time.Duration) {
	b.clock = b.clock.Add(d - time.Hour)
	b.hears(time.Hour)
}

func (b *bench) want(what string, ok bool) {
	b.t.Helper()
	if !ok {
		b.t.Errorf("%s: %+v, kept %+v", what, b.Told(), b.kept)
	}
}

func TestABottleComesEachHourOfMusicTillOneIsClicked(t *testing.T) {
	b := newBench(t)
	b.hears(40 * time.Minute)
	b.again()
	b.clock = b.clock.Add(48 * time.Hour) // nothing was heard then
	b.want("no hour yet", b.Told().Due == "")
	b.hears(20 * time.Minute)
	b.want("an hour", b.Told().Due == First)
	b.hears(2 * time.Hour)
	b.again()
	b.want("it is due till it has come", b.Told().Due == First)
	b.Floated(First)
	b.want("it came", b.Told().Due == "")
	b.hears(59 * time.Minute)
	b.want("not yet again", b.Told().Due == "")
	b.hears(time.Minute)
	b.want("again", b.Told().Due == First)
	b.Clicked("own") // from the sign
	b.want("clicked", b.Told().Due == "" && b.Told().Clicked)
	b.waits(20 * 24 * time.Hour)
	b.want("not within three weeks", b.Told().Due == "")
	b.waits(24 * time.Hour)
	b.want("after three weeks", b.Told().Due == Passing)
	b.Floated(Passing)
	b.clock = b.clock.Add(30 * 24 * time.Hour)
	b.want("not without music", b.Told().Due == "")
	b.hears(time.Hour)
	b.want("with music", b.Told().Due == Passing)
}

func TestAWrongClockBringsNoFlood(t *testing.T) {
	b := newBench(t)
	real := b.clock
	b.clock = real.Add(20 * 365 * 24 * time.Hour)
	b.Clicked(First)
	b.clock = real
	b.hears(2 * time.Hour)
	b.want("the clock was set right", b.Told().Due == "")
	b.waits(21 * 24 * time.Hour)
	b.want("three weeks later", b.Told().Due == Passing)
	b.Floated(Passing)
	b.clock = b.clock.Add(20 * 365 * 24 * time.Hour)
	b.hears(time.Hour)
	b.want("one", b.Told().Due == Passing)
	b.Floated(Passing)
	b.hears(5 * time.Hour)
	b.want("and no more", b.Told().Due == "")
}

// goes says that something is on its way.
func goes(b *bench) bool { t := b.Told().Try; return t.ID != "" && !t.Over }

func TestSendingIsToldAsItIs(t *testing.T) {
	b := newBench(t)
	b.hold = make(chan struct{})
	b.saw = func() { // it is on disk before it leaves
		raw, _ := os.ReadFile(b.file)
		var k kept
		if json.Unmarshal(raw, &k) != nil || len(k.Sent) != 1 || k.Sent[0].Text != "a sleep timer" || !k.Sent[0].Unsure || len(k.Sent[0].ID) != 32 {
			t.Errorf("on disk: %s", raw)
		}
	}
	b.Send(t.Context(), "a sleep timer")
	b.Send(t.Context(), "a sleep timer")
	b.Send(t.Context(), "another")
	b.want("on its way", goes(b) && b.Told().Try.Text == "a sleep timer" && !b.Told().Arrived)
	first := b.Told().Try.ID
	close(b.hold)
	b.settle()
	b.want("arrived", b.Told().Try == Try{first, "a sleep timer", true, ""} && b.Told().Arrived)
	if len(*b.came) != 1 {
		t.Errorf("%d came", len(*b.came))
	}
	b.saw = nil
	b.Send(t.Context(), "a sleep timer, please")
	b.settle()
	b.want("the second", b.Told().Try.Over && b.Told().Try.ID != first && b.Told().Try.Why == "" && (*b.came)[1]["id"] != (*b.came)[0]["id"])
	b.Send(t.Context(), "a sleep timer") // the same words once more are another message
	b.settle()
	b.want("the third", len(*b.came) == 3 && (*b.came)[2]["id"] != (*b.came)[0]["id"])
	b.Send(t.Context(), "  ")
	b.want("nothing to send", b.Told().Try.Over && b.Told().Try.Why == ErrRefused.Error())
	// Too long, it is refused here, each time in a way that a window can tell from the one before.
	long := strings.Repeat("wish ", 2100)
	for range 2 {
		was := b.Told()
		b.Send(t.Context(), long)
		if is := b.Told(); is.Try.ID == was.Try.ID || !is.Try.Over || is.Try.Why != ErrLong.Error() {
			t.Errorf("too long: %+v", is)
		}
	}
	b.again()
	b.want("known for good", b.Told().Arrived && b.Told().Try == Try{})
}

func TestWhatDidNotArriveStays(t *testing.T) {
	b := newBench(t)
	for code, why := range map[int]error{429: ErrTooMany, 400: ErrRefused, 302: ErrNotSent, 503: ErrNotSent} {
		b.code = code
		b.Send(t.Context(), "marker 夜")
		b.settle()
		b.want("not sent", b.Told().Try.Over && b.Told().Try.Why == why.Error() && !b.Told().Arrived)
	}
	b.again()
	b.want("after a new start", b.Told().Try == Try{})
	b.code = 200
	b.Send(t.Context(), "marker 夜")
	b.settle()
	for _, m := range *b.came {
		if m["id"] != (*b.came)[0]["id"] {
			t.Error("the same message had two numbers")
		}
	}
	b.want("sent", b.Told().Arrived && len(b.kept.Sent) == 1)
	if strings.Contains(b.log.String(), "marker") {
		t.Error("the log has it:", b.log.String())
	}
}

func TestTheEndOfAfloatCutsItOff(t *testing.T) {
	b := newBench(t)
	b.hold = make(chan struct{})
	ctx, end := context.WithCancel(t.Context())
	b.Send(ctx, "hello")
	time.AfterFunc(50*time.Millisecond, end)
	b.again()
	b.want("nobody knows", b.Told().Try == Try{} && !b.Told().Arrived)
	close(b.hold)
	b.hold = nil
	b.settle()
	if n := len(*b.came); n > 1 {
		t.Error("sent by itself:", n)
	}
	b.Send(t.Context(), "hello")
	b.settle()
	if ids := *b.came; len(ids) == 2 && ids[0]["id"] != ids[1]["id"] {
		t.Error("two numbers for one message")
	}
	b.want("arrived", b.Told().Arrived)
}

// A window that wasn't there, or its player ended, hears of it later, and can
// tell the same words typed since from those.
func TestWhatArrivedLastIsKnownForGood(t *testing.T) {
	b := newBench(t)
	b.want("nothing", b.Told().Went == Went{})
	b.Send(t.Context(), "hello")
	b.clock = b.clock.Add(time.Second)
	b.settle()
	one := Went{"hello", b.clock.UnixMilli()}
	b.want("one", b.Told().Went == one)
	b.clock = b.clock.Add(time.Hour)
	b.code = 503
	b.Send(t.Context(), "another")
	b.settle()
	b.want("tried, and not arrived", b.Told().Went == one)
	b.again()
	b.want("after a new start", b.Told().Went == one)
	b.code = 200
	b.Send(t.Context(), "hello") // once more
	b.settle()
	b.want("the last of them", b.Told().Went == Went{"hello", b.clock.UnixMilli()})
}

func TestAnAnswerComesBackOnce(t *testing.T) {
	b := newBench(t)
	b.Send(t.Context(), "one")
	b.settle()
	b.code = 503 // the inbox has it, but its answer is lost
	b.Send(t.Context(), "two")
	b.settle()
	b.code = 200
	b.Send(t.Context(), "two and more")
	b.settle()
	one, two := (*b.came)[0]["id"][:16], (*b.came)[1]["id"][:16]
	b.Clicked("own")
	b.again("0123456789abcdef")
	b.hears(time.Hour)
	b.want("nobody's number", b.Told().Due == "" && b.Told().Answers == "")
	b.again(one, two)
	b.want("not at once", b.Told().Due == "" && !b.Told().Lies)
	b.hears(3 * time.Minute)
	b.want("one", b.Told().Due == Back && b.Told().Answers == "one")
	b.again(one, two)
	b.hears(3 * time.Minute)
	b.want("still, it didn't come", b.Told().Due == Back)
	b.Floated(Back)
	b.want("unopened", b.Told().Due == "" && b.Told().Lies && b.Told().Answers == "one")
	b.again(one, two)
	b.waits(30 * 24 * time.Hour)
	b.want("still unopened, and nothing else comes", b.Told().Due == "" && b.Told().Lies)
	b.Clicked(Back)
	b.want("then the next", b.Told().Due == Back && b.Told().Answers == "two" && !b.Told().Lies)
	b.Clicked(Back)
	b.want("no more", b.Told().Due == "" && b.Told().Answers == "" && len(b.kept.Sent) == 1)
	b.again()
	b.again(one, two) // an older version and this one again
	b.hears(time.Hour)
	b.want("told once", b.Told().Answers == "")
}

func TestItsFile(t *testing.T) {
	b := newBench(t)
	b.Clicked("own")
	b.settle()
	if at, err := os.Stat(b.file); err != nil || !testpath.Has(at, 0o600) {
		t.Error(at.Mode(), err)
	}
	b.again()
	b.want("kept", b.Told().Clicked)

	os.WriteFile(b.file, []byte(`{"sent": "my words`), 0o600)
	err := b.open()
	if err == nil || strings.Contains(err.Error(), "my words") {
		t.Error(err)
	}
	b.want("anew", !b.Told().Clicked)
	if aside, _ := filepath.Glob(b.file + ".broken-*"); len(aside) != 1 {
		t.Error("set aside:", aside)
	}
	b.Clicked("own")
	b.again()
	b.want("kept again", b.Told().Clicked)
}
