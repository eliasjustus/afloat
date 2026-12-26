package main

import (
	"log/slog"
	"time"

	"afloat/mpris"
	"afloat/player"
)

// bus lets the desktop's media controls and keys drive the player, and shows
// them what plays. Without a session bus the player runs without them.
type bus struct {
	p    *player.Player
	log  *slog.Logger
	s    *mpris.Service
	last mpris.State
	then time.Time // last was published
}

func openBus(p *player.Player, loop *player.Loop, log *slog.Logger) *bus {
	b := &bus{p: p, log: log}
	if !mpris.There() {
		log.Info("no media keys: there is no session bus")
		return b
	}
	// A bus that doesn't answer holds nothing up.
	go func() {
		s, err := mpris.New(func(c mpris.Command) { loop.Post(func() { b.do(c) }) })
		if err != nil {
			log.Warn("no media keys", "err", err)
			return
		}
		loop.Post(func() { b.s = s })
	}()
	return b
}

func (b *bus) do(c mpris.Command) {
	switch c.Kind {
	case mpris.PlayPause:
		b.p.Toggle()
	case mpris.Play:
		b.p.Play()
	case mpris.Pause, mpris.Stop:
		b.p.Pause()
	case mpris.Next:
		b.p.Next()
	case mpris.Previous:
		b.p.Previous()
	case mpris.Seek:
		b.p.Seek(b.p.Now().Position + c.Offset)
	case mpris.SetPosition:
		// Not for a song that is over, nor past the end of this one.
		now := b.p.Now()
		if e, ok := b.p.Queue.Current(); ok && e.ID == c.Track && (now.Length <= 0 || c.Position <= now.Length) {
			b.p.Seek(c.Position)
		}
	}
}

// publish shows what plays. It is called after everything that is done.
func (b *bus) publish() {
	if b.s == nil {
		return
	}
	now := b.p.Now()
	st := mpris.State{Status: mpris.Stopped}
	if e, ok := b.p.Queue.Current(); ok {
		st = mpris.State{Status: mpris.Paused, Track: e.ID, Title: now.Song.Title, Artist: now.Song.Artist, Length: now.Length, Position: now.Position}
		if now.Playing || now.Waiting {
			st.Status = mpris.Playing
		}
	}
	expected := b.last.Position
	if b.last.Status == mpris.Playing {
		expected += time.Since(b.then)
	}
	jumped := st.Track == b.last.Track && (st.Position-expected).Abs() > 1500*time.Millisecond
	b.last, b.then = st, time.Now()
	if err := b.s.Update(st); err != nil {
		b.log.Warn("the media keys stopped: the session bus is gone", "err", err)
		b.close()
		return
	}
	if jumped {
		b.s.Seeked(st.Position)
	}
}

func (b *bus) close() {
	b.s.Close()
	b.s = nil
}
