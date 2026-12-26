package feedback

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"afloat/state"
)

// done lists the messages that this version answers: the first 16 digits of
// each one's ID, one a line. A change that settles one adds it.
//
//go:embed feedback-done.txt
var done string

const (
	each  = time.Hour           // of music, from one bottle to the next
	apart = 21 * 24 * time.Hour // once somebody has clicked one
	after = 3 * time.Minute     // of music, then an answer comes
	most  = 200                 // messages that wait for an answer, before those that may never have arrived go
)

// What a bottle is there for.
const (
	First   = "first"   // nobody has clicked one yet
	Passing = "passing" // one of those that still come now and then
	Back    = "back"    // an answer to what was written
)

// message is one that was sent, or tried.
type message struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type sent struct {
	message
	Unsure bool      `json:"unsure,omitempty"` // nobody said that it arrived
	At     time.Time `json:"at"`
	Lies   bool      `json:"lies,omitempty"` // its answer floated by, and nobody opened it
}

// kept is what is saved, for the listener only.
type kept struct {
	Heard   time.Duration `json:"heard_ns"` // music since the last bottle
	Last    time.Time     `json:"last"`     // when that was
	Clicked bool          `json:"clicked"`
	Arrived bool          `json:"arrived"`        // a message did, once
	Sent    []sent        `json:"sent,omitempty"` // each one that was tried, till its answer was opened
}

// Box keeps what belongs to feedback. All of it but the sending and the
// writing belongs to the player's loop, post is the way back there.
type Box struct {
	kept   kept
	file   string // "" where nothing may be written over it
	sender *Sender
	post   func(func())
	log    *slog.Logger
	now    func() time.Time
	done   map[string]bool
	ran    time.Duration // music in this run
	saved  time.Duration // as much was heard when it was saved
	try    Try

	work    sync.WaitGroup
	disk    sync.Mutex
	turn    uint64 // of what is to be written, on the loop
	written uint64 // under disk
}

// Try is one sending. How it went is said here and nowhere else.
type Try struct {
	ID   string `json:"id"` // of the try, not of the message: no two are the same, also after a new start
	Text string `json:"text"`
	Over bool   `json:"over,omitempty"`
	Why  string `json:"why,omitempty"` // it wasn't sent. Over without that, it has arrived
}

// Went is a message that has arrived.
type Went struct {
	Text string `json:"text"`
	At   int64  `json:"at"` // in milliseconds, as clocks count
}

// Told is what a window needs to know.
type Told struct {
	Due     string `json:"due,omitempty"`     // the bottle that is to come
	Clicked bool   `json:"clicked,omitempty"` // one was, once
	Arrived bool   `json:"arrived,omitempty"` // a message has, once
	Lies    bool   `json:"lies,omitempty"`    // an answer floated by unopened
	Answers string `json:"answers,omitempty"` // what the listener had written that is answered now
	Try     Try    `json:"try,omitzero"`      // the last since Afloat was started
	Went    Went   `json:"went,omitzero"`     // the last that has arrived: a window may still have it on its paper
	Version string `json:"version"`           // goes along with a message
	System  string `json:"system"`            // so does this
}

var number = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Open reads what was kept. Its error is that a file could not be read; the
// box is good all the same.
func Open(file string, s *Sender, post func(func()), log *slog.Logger) (*Box, error) {
	b := &Box{file: file, sender: s, post: post, log: log, now: time.Now, done: map[string]bool{}}
	for l := range strings.Lines(done) {
		if l = strings.TrimSpace(l); number.MatchString(l) {
			b.done[l] = true
		}
	}
	err := state.Load(file, func(raw []byte) error {
		var k kept
		if err := json.Unmarshal(raw, &k); err != nil {
			return errors.New("not what was saved") // the error could quote it
		}
		b.kept = k
		return nil
	})
	var lost *state.Unpreserved
	if errors.As(err, &lost) {
		b.file = ""
	}
	b.kept.Heard = max(0, b.kept.Heard)
	return b, err
}

// answered is the first message that this version answers.
func (b *Box) answered() *sent {
	for i, s := range b.kept.Sent {
		if len(s.ID) == 32 && b.done[s.ID[:16]] {
			return &b.kept.Sent[i]
		}
	}
	return nil
}

func (b *Box) due() string {
	if a := b.answered(); a != nil {
		if !a.Lies && b.ran >= after {
			return Back
		}
		return "" // nothing else comes meanwhile
	}
	if b.kept.Heard < each {
		return ""
	}
	if !b.kept.Clicked {
		return First
	}
	if b.now().Sub(b.kept.Last) >= apart {
		return Passing
	}
	return ""
}

// Told says how things are.
func (b *Box) Told() Told {
	t := Told{Due: b.due(), Clicked: b.kept.Clicked, Arrived: b.kept.Arrived,
		Try: b.try, Version: b.sender.version, System: system}
	if a := b.answered(); a != nil {
		t.Lies, t.Answers = a.Lies, a.Text
	}
	for _, s := range b.kept.Sent {
		if at := s.At.UnixMilli(); !s.Unsure && at >= t.Went.At {
			t.Went = Went{s.Text, at}
		}
	}
	return t
}

// Listen counts music that was heard.
func (b *Box) Listen(d time.Duration) {
	b.kept.Heard += d
	b.ran += d
	if b.kept.Last.After(b.now()) { // the clock was wrong then
		b.kept.Last = b.now()
	}
	if b.saved += d; b.saved >= 5*time.Minute {
		b.save()
	}
}

func (b *Box) begin() { b.kept.Heard, b.kept.Last = 0, b.now() }

// Floated says that a bottle of this kind came by, to its end or long enough
// to be seen.
func (b *Box) Floated(kind string) {
	if a := b.answered(); kind == Back && a != nil {
		a.Lies = true
	}
	b.begin()
	b.save()
}

// Clicked says that one was opened. An answer is told once: then what was
// written is let go of.
func (b *Box) Clicked(kind string) {
	if a := b.answered(); kind == Back && a != nil {
		id := a.ID
		b.kept.Sent = slices.DeleteFunc(b.kept.Sent, func(s sent) bool { return s.ID == id })
	}
	b.kept.Clicked = true
	b.begin()
	b.save()
}

// Send sends a text. How that went is told after it. The same text keeps its
// ID until it has arrived, so it can't be there twice.
func (b *Box) Send(ctx context.Context, text string) {
	if b.try.ID != "" && !b.try.Over {
		return // the one before it is on its way
	}
	b.try = Try{ID: NewID(), Text: text}
	if !Fits(text) {
		if b.try.Over, b.try.Why = true, ErrLong.Error(); strings.TrimSpace(text) == "" {
			b.try.Why = ErrRefused.Error()
		}
		return
	}
	i := slices.IndexFunc(b.kept.Sent, func(s sent) bool { return s.Unsure && s.Text == text && len(s.ID) == 32 })
	if i < 0 {
		// Those that nobody confirmed are kept too: the answer may have got lost, not the message. Not for ever.
		for i := 0; len(b.kept.Sent) >= most && i < len(b.kept.Sent); {
			if b.kept.Sent[i].Unsure {
				b.kept.Sent = slices.Delete(b.kept.Sent, i, i+1)
			} else {
				i++
			}
		}
		i = len(b.kept.Sent)
		b.kept.Sent = append(b.kept.Sent, sent{message: message{NewID(), text}, Unsure: true, At: b.now()})
	}
	m, write := b.kept.Sent[i].message, b.next()
	b.work.Go(func() {
		write() // before it leaves
		err := b.sender.Send(ctx, m.ID, m.Text)
		b.post(func() { b.ended(m, err) })
	})
}

func (b *Box) ended(m message, err error) {
	b.try.Over = true
	if err != nil {
		b.try.Why = err.Error()
		b.log.Info("feedback was not sent", "why", err)
		return
	}
	b.kept.Arrived = true
	for i := range b.kept.Sent {
		if s := &b.kept.Sent[i]; s.ID == m.ID {
			s.Unsure, s.At = false, b.now()
		}
	}
	b.save()
}

// next has the kept as they are now written by what it returns, which may run
// anywhere. Something older never goes over something newer.
func (b *Box) next() (write func()) {
	b.saved = 0
	b.turn++
	turn := b.turn
	raw, err := json.MarshalIndent(b.kept, "", "  ")
	if err != nil || b.file == "" {
		return func() {}
	}
	return func() {
		b.disk.Lock()
		defer b.disk.Unlock()
		if turn <= b.written {
			return
		}
		if err := state.WriteAtomic(b.file, append(raw, '\n')); err != nil {
			b.log.Error("feedback could not be saved", "err", err)
		}
		b.written = turn
	}
}

func (b *Box) save() {
	b.work.Go(b.next())
}

// Close saves and waits for what is on its way; the context of a sending has
// ended by then. The loop has too.
func (b *Box) Close() {
	b.save()
	b.work.Wait()
}
