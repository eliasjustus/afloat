package player

import (
	"context"
	"math"
	"slices"
	"strconv"
	"time"

	"afloat/library"
)

// --- playlists the listener makes ---

const errNotSaved = problem("This can't be saved right now: the disk may be full or read-only.")

// toldChange is what became of a change to a list of the listener's own.
type toldChange struct {
	ID    string `json:"id,omitempty"` // the list; "" where nothing was changed
	Text  string `json:"text,omitempty"`
	Undo  bool   `json:"undo,omitempty"`  // it can be taken back
	There bool   `json:"there,omitempty"` // nothing went in: it is in the list. Asked with on, it goes in once more
}

// change does one, and has the queue call the list what it is called now.
func (c *Control) change(f func() (library.Edited, string)) (string, library.Edited, error) {
	e, said := f()
	if e.ID == "" {
		return said, e, nil
	}
	if !e.Gone {
		if c.Queue.Rename(e.Was, library.Origin{ID: e.ID, Name: e.Title}) {
			c.unsaved.queue = true
		}
		if e.Was != "" && e.Was != e.ID {
			c.windows.renamed(e.Was, e.ID)
		}
	}
	c.Asked()
	return said, e, nil
}

func first(keys []library.Key) library.Key {
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

func (ws *windows) renamed(was, is string) {
	if ws.was == nil {
		ws.was = map[string]string{}
	}
	delete(ws.was, was)
	ws.was[is] = was
}

func (c *Control) undo() (string, error) {
	said, e, err := c.change(c.undone)
	if err == nil && e.ID == "" {
		err = problem(said)
	}
	return said, err
}

func (c *Control) undone() (library.Edited, string) {
	e, ok := c.Library.Undo()
	if !ok {
		return e, "There is nothing to take back."
	}
	if e.Back {
		return e, "“" + brief(e.Title) + "” is back"
	}
	return e, "Taken back"
}

// edited does what a window asks for, and says what became of it.
func (c *Control) edited(a ask) (library.Edited, string) {
	quoted := func(e library.Edited) string { return "“" + brief(e.Title) + "”" }
	now := func(e library.Edited, n int) string {
		text := "In " + quoted(e) + " now"
		if n > 1 {
			text = counted(n, "song") + " are in " + quoted(e) + " now"
		}
		if there := len(a.Keys) - n; n > 0 && there > 0 {
			text += ", " + strconv.Itoa(there) + " were there"
		}
		return text
	}
	one := func() library.Key {
		if len(a.Keys) != 1 {
			return ""
		}
		return a.Keys[0]
	}
	at := int(max(0, min(a.N, math.MaxInt32)))
	if len(a.Keys) > 0 { // the player may have been started anew since the window heard of them
		a.Keys = slices.DeleteFunc(a.Keys, func(k library.Key) bool { return !c.Library.Has(k) })
		if len(a.Keys) == 0 {
			return library.Edited{}, "That song isn't known here any more. Look for it again."
		}
	}
	var e library.Edited
	ok := false
	switch a.Do {
	case "make":
		if e = c.Library.Make(a.Text, a.Keys); len(e.Songs) == 0 {
			return e, ""
		}
		return e, now(e, len(a.Keys))
	case "putin":
		l, _ := c.Library.List(a.List)
		n := 0
		if e, n = c.Library.PutIn(a.List, a.Keys, a.On); n > 0 {
			return e, now(e, n)
		}
		if c.Library.Own(a.List) {
			return e, "Already in “" + brief(l.Title) + "”"
		}
	case "rename":
		if e, ok = c.Library.Rename(a.List, a.Text); ok {
			return e, "Called " + quoted(e) + " now"
		}
		if c.Library.Own(a.List) { // it is called that
			return e, ""
		}
	case "takeout":
		if e, ok = c.Library.TakeOut(a.List, at, one()); ok {
			return e, "Taken out of " + quoted(e)
		}
	case "shift":
		if e, ok = c.Library.Shift(a.List, at, one(), a.To); ok {
			return e, "Moved"
		}
		if c.Library.Own(a.List) { // it is there
			return e, ""
		}
	case "discard":
		if e, ok = c.Library.Discard(a.List); ok {
			return e, "Deleted " + quoted(e)
		}
	case "undo":
		return c.undone()
	}
	if c.Library.Own(a.List) { // another window was quicker
		return e, "The playlist has changed meanwhile. Nothing was done."
	}
	return e, "That list isn't there any more."
}

// windowChange changes a list of the listener's own. Every window hears of the
// list before the one that asked hears the answer. Where it can't be saved the
// listener is told: nobody else has such a list.
func (ws *windows) windowChange(ctx context.Context, w *window, a ask, apart func(func())) error {
	if math.IsNaN(a.N) {
		return nil
	}
	done := false
	if _, err := ws.on(func() (string, error) {
		said, e, err := ws.change(func() (library.Edited, string) { return ws.edited(a) })
		done = e.ID != ""
		ws.watchAll()
		w.say(message{Changed: &toldChange{e.ID, said, done && a.Do != "undo", a.Do == "putin" && !done && ws.Library.Own(a.List) && ws.Library.Has(first(a.Keys))}})
		return "", err
	}); err != nil {
		return err
	}
	if done && ws.Saved != nil {
		apart(func() { ws.sees(ctx) })
	}
	return nil
}

const triesAgain = 20 * time.Second

// sees that a change gets on disk. As long as it doesn't, the windows are told
// so and it is tried again.
func (ws *windows) sees(ctx context.Context) {
	ws.on(func() (string, error) { return "", nil }) // the turn that changed it is over
	if ws.Saved() == nil {
		return
	}
	first := false
	ws.on(func() (string, error) {
		if first = !ws.unsaving; first {
			ws.unsaving = true
			ws.sayAll(message{Said: errNotSaved.Error()})
		}
		return "", nil
	})
	if !first { // somebody tries already
		return
	}
	for {
		select {
		case <-ctx.Done():
			ws.on(func() (string, error) { ws.unsaving = false; return "", nil })
			return
		case <-time.After(triesAgain):
		}
		if ws.Saved() == nil {
			ws.on(func() (string, error) {
				ws.unsaving = false
				ws.sayAll(message{Said: "Your playlists are saved now."})
				return "", nil
			})
			return
		}
	}
}
