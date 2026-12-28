package soundcloud

import (
	"encoding/json"
	"errors"
	"os"
	"time"

	"afloat/source"
)

// pace is what a run must know of the one before it: SoundCloud doesn't forget
// how much it was asked because Afloat's program ended.
type pace struct {
	Quiet  time.Time `json:"quiet,omitzero"` // it asked for that until then
	NoID   time.Time `json:"no_id,omitzero"` // it refused to give a client id: not again until then
	Left   float64   `json:"left"`           // requests of whole profiles that may go without a pause
	LeftAt time.Time `json:"left_at,omitzero"`
}

// keepPace writes it down. c.mu is held. It isn't worth waiting for the disk.
func (c *Client) keepPace() {
	if c.Pace == "" {
		return
	}
	raw, _ := json.Marshal(pace{c.notBefore, c.idRetry, c.left, c.leftAt})
	next := c.Pace + ".new"
	err := os.WriteFile(next, raw, 0o600)
	if err == nil {
		err = os.Rename(next, c.Pace)
	}
	if err != nil {
		c.Log.Warn("how much SoundCloud was asked isn't kept", "err", err)
	}
}

// ReadPace takes over what the run before wrote down to file, and has this one
// write there. Without it, or with a clock that was set back, the usual holds.
func (c *Client) ReadPace(file string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Pace = file
	var p pace
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil || json.Unmarshal(raw, &p) != nil {
		c.Log.Warn("how much SoundCloud was asked can't be read")
		c.left, c.leftAt = 0, time.Now() // better slow than refused
		return
	}
	now := time.Now()
	if p.LeftAt.After(now.Add(quietMax + time.Minute)) { // the clock was ahead when it was written
		p.Quiet, p.NoID = time.Time{}, time.Time{}
	}
	if p.Quiet.Before(now.Add(24 * time.Hour)) {
		c.notBefore = p.Quiet
	}
	if p.NoID.After(now) && p.NoID.Before(now.Add(idRest+time.Second)) {
		c.idErr, c.idRetry = source.Fail(source.Passing, "soundcloud: it gave no client id a moment ago"), p.NoID
	}
	if c.left, c.leftAt = min(p.Left, atOnce), p.LeftAt; c.leftAt.After(now.Add(quietMax)) { // sooner: a refusal's quiet lasts until then
		c.leftAt = now
	}
}
