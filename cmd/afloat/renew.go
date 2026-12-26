package main

import (
	"context"
	"time"

	"afloat/library"
)

// How sources that were added keep themselves up to date.

const (
	renewOften = time.Hour       // that it is looked who is to be asked
	renewIn    = 3 * time.Minute // after a start, which has other things to do
	renewLong  = 30 * time.Minute
)

// change waits until one may come or go because the listener said so. An update
// that nobody asked for makes way. What it gives is called when that is done.
func (o *outsiders) change() (done func()) {
	o.mu.Lock()
	o.wanted++
	if o.callOff != nil {
		o.callOff()
	}
	o.mu.Unlock()
	o.changing.Lock()
	return func() {
		o.changing.Unlock()
		o.mu.Lock()
		o.wanted--
		o.mu.Unlock()
	}
}

// Renew says whether newer ones may be looked for.
func (o *outsiders) Renew(on bool) {
	o.mu.Lock()
	if o.leave = !on; !on && o.callOff != nil {
		o.callOff()
	}
	o.mu.Unlock()
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// renew has each that is on ask once a day for a newer one, until ctx ends. came is
// called after each time: it may be somewhere else that is asked from now on.
func (o *outsiders) renew(ctx context.Context, on func(library.Source) bool, came func()) {
	wait := time.NewTimer(renewIn)
	defer wait.Stop()
	asked := map[library.Source]time.Time{} // where that can't be noted
	for {
		select {
		case <-ctx.Done():
			return
		case <-o.wake:
		case <-wait.C:
		}
		wait.Reset(renewOften)
		for _, a := range o.shelf.All() {
			if in, ok := o.shelf.Due(a.ID); !ok || in > 0 || !on(a.ID) || time.Since(asked[a.ID]) < 24*time.Hour {
				continue
			}
			if !o.renewOne(ctx, a.ID) {
				continue
			}
			came()
			if in, ok := o.shelf.Due(a.ID); ok && in <= 0 { // the disk is full, say
				asked[a.ID] = time.Now()
			}
		}
	}
}

// renewOne fetches a newer one for the next start. It says whether it came to
// an end by itself.
func (o *outsiders) renewOne(ctx context.Context, id library.Source) bool {
	ctx, stop := context.WithTimeout(ctx, renewLong)
	defer stop()
	o.mu.Lock()
	may := !o.leave && o.wanted == 0 && !o.closed
	if may {
		o.callOff = stop
	}
	o.mu.Unlock()
	if !may {
		return false
	}
	defer func() {
		o.mu.Lock()
		o.callOff = nil
		o.mu.Unlock()
	}()
	o.changing.Lock()
	defer o.changing.Unlock()
	if ctx.Err() != nil {
		return false
	}
	if a, err := o.update(ctx, id); ctx.Err() == context.Canceled {
		return false
	} else if err != nil {
		o.log.Info("no newer source could be taken", "of", id, "why", err)
	} else if a.Next != "" {
		o.log.Info("a newer source is ready", "of", id, "version", a.Next)
	}
	return true
}
