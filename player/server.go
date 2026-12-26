package player

import (
	"context"
	"strings"
	"time"

	"afloat/library"
	"afloat/source"
)

// Server is the listener's own music server.
type Server interface {
	State() (address, user, trouble string) // address "": none is connected; trouble: why it isn't asked until it is connected again
	Connect(ctx context.Context, address, user, password string, plain bool, known []library.Place) error
	CallOff()
	Kept() bool // none is connected, and what a newer Afloat connected is kept for it
	Leave() error
	Account() int64 // whose likes and lists Library reads, another for each server and name; 0: none is connected
	Library(ctx context.Context) ([]library.Part, []library.Place, error)
}

// toldServer is how a window shows it.
type toldServer struct {
	Address string `json:"address,omitempty"` // "": none is connected
	Trying  bool   `json:"trying,omitempty"`  // it is being connected
	Note    string `json:"note,omitempty"`    // why the last try was in vain
	Plain   bool   `json:"plain,omitempty"`   // that was for want of encryption: it can be done all the same, if the listener agrees
}

const serverWait = time.Minute // for a try to connect

// home is the listener's server, while it is connected and read.
type home struct {
	*Control
	told   toldServer
	trying *int  // the try to connect that is under way
	wanted nudge // its likes and lists are to be read
	stale  bool  // whatever was read before
}

func (h *home) begin(c *Control) { h.Control, h.wanted = c, make(nudge, 1) }

// connect connects a server. The password is in no answer, no log and no file.
func (h *home) connect(ctx context.Context, address, user, password string, plain bool) {
	var known []library.Place
	mine := new(int)
	if _, err := h.on(func() (string, error) {
		if h.Server == nil {
			return "", problem("There are no home servers here.")
		}
		known = h.Library.At(library.Server)
		h.trying, h.told = mine, toldServer{Trying: true}
		return "", nil
	}); err != nil {
		return
	}
	ctx, stop := context.WithTimeout(ctx, serverWait)
	defer stop()
	err := h.Server.Connect(ctx, address, user, password, plain, known)
	h.on(func() (string, error) {
		if h.trying != mine { // another try, or it was called off
			return "", nil
		}
		h.trying, h.told = nil, toldServer{}
		if err != nil {
			h.told.Note, h.told.Plain = err.Error(), source.Has(err, source.Plain)
			if ctx.Err() != nil {
				h.told.Note = "The server doesn't answer."
			}
			h.log.Info("the home server was not connected", "kind", source.KindOf(err))
			return "", nil
		}
		if o, ok := h.from.Source(library.Server); ok {
			o.Switch.Anew()
		}
		// Another one's likes and lists aren't this one's.
		account := h.Server.Account()
		theirs := func(l *library.Library) {
			l.Leave(library.Server, func(p library.Part) bool { return p.Account != account })
		}
		h.leaves(theirs)
		if note := strings.TrimSpace(h.inCopies(theirs)); note != "" {
			h.windows.sayAll(message{Said: note})
		}
		h.stale = true
		h.Switched(library.Server, true)
		h.Asked()
		h.wanted.now()
		return "", nil
	})
	if err == nil {
		if o, ok := h.from.Source(library.Server); ok && !o.On() {
			h.turn(library.Server, true)
		}
	}
}

// stop ends a try to connect, and forgets what became of the last.
func (h *home) stop() {
	if h.Server != nil {
		h.Server.CallOff()
	}
	h.on(func() (string, error) { h.trying, h.told = nil, toldServer{}; return "", nil })
}

// leave forgets the server. Its songs stay where the listener put them;
// the likes and lists that were read there go.
func (h *home) leave() (string, error) {
	if h.Server == nil {
		return "", problem("There are no home servers here.")
	}
	h.stop()
	at, _, _ := h.Server.State()
	kept := h.Server.Kept()
	if at == "" && !kept {
		return "", problem("No home server is connected.")
	}
	return h.on(func() (string, error) { // both in one turn, or neither
		if err := h.Server.Leave(); err != nil {
			return "", err
		}
		gone := func(l *library.Library) { l.Leave(library.Server, func(library.Part) bool { return true }) }
		h.leaves(gone)
		note := h.inCopies(gone)
		h.Switched(library.Server, false)
		h.Asked()
		if kept {
			return "The home server that a newer Afloat connected is forgotten." + note, nil
		}
		return "The home server is disconnected. Its songs stay in your own lists." + note, nil
	})
}

// keep reads the server's likes and lists again and again until ctx ends.
func (h *home) keep(ctx context.Context) {
	if h.Server == nil {
		return
	}
	for wait := 20 * time.Second; ; {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-h.wanted:
		}
		wait = h.read(ctx)
	}
}

// read reads them once, and says when to do so again.
func (h *home) read(ctx context.Context) time.Duration {
	o, _ := h.from.Source(library.Server)
	account := h.Server.Account()
	if _, _, trouble := h.Server.State(); account == 0 || trouble != "" || !o.On() {
		return readEvery
	}
	due := time.Duration(0)
	h.on(func() (string, error) {
		parts := 0
		for _, p := range h.Library.Parts() {
			if p.From == library.Server && p.Account == account {
				if left := max(0, readEvery-time.Since(p.Fetched).Abs()); parts == 0 || left < due {
					due = left
				}
				parts++
			}
		}
		if parts < 2 || h.stale {
			due = 0
		}
		h.stale = false
		return "", nil
	})
	if due > 0 {
		return due
	}
	ctx, stop := context.WithCancel(o.Switch.Within(ctx))
	defer stop()
	parts, places, err := h.Server.Library(ctx)
	h.on(func() (string, error) {
		if len(parts) > 0 && ctx.Err() == nil && h.Server.Account() == account {
			h.Library.Mirror(library.Server, account, parts, places)
			h.Asked()
		}
		return "", nil
	})
	if err != nil {
		h.log.Info("the home server's likes and lists were not read whole", "kind", source.KindOf(err))
		return readAgain
	}
	return readEvery
}

// tell adds to t what is known of the server.
func (h *home) tell(t *toldSource) {
	address, user, trouble := h.Server.State()
	t.Server = h.told
	t.Server.Address = address
	if t.Who = user; address == "" {
		t.Asked, t.Trouble = false, ""
	} else if trouble != "" {
		t.Asked, t.Trouble = false, trouble
	}
}

// KnownAt gives what the library knows of a source's songs, to whoever isn't
// on the loop.
func (c *Control) KnownAt(s library.Source) func() []library.Place {
	return func() (all []library.Place) {
		c.on(func() (string, error) { all = c.Library.At(s); return "", nil })
		return all
	}
}
