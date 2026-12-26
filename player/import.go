package player

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"afloat/internal/listfile"
	"afloat/library"
)

// --- playlists from a file ---

const (
	fileList = "from-file:" // the IDs of lists that came from one
	atOnce   = 200          // songs taken in before others have their turn
)

// offer is what files hold, till the listener says yes to it.
type offer struct {
	lists []listfile.List
	left  int      // songs beyond the limit
	bad   []string // files that gave nothing, and why
}

// match says which list here one from a file is.
type match struct {
	id          string
	here        bool // it is here already, and is brought up to date
	fresh, gone int
}

func readOffer(files []string) (o offer) {
	room := listfile.SongLimit
	for _, f := range files {
		lists, left, err := listfile.Read(f)
		o.left += left
		if err != nil {
			why := "it can't be read"
			switch {
			case errors.Is(err, listfile.ErrNone):
				why = "no playlists in it"
			case errors.Is(err, listfile.ErrLarge):
				why = "it is too large"
			case errors.Is(err, fs.ErrNotExist):
				why = "it isn't there"
			}
			o.bad = append(o.bad, brief(filepath.Base(f))+": "+why+".")
		}
		for _, l := range lists {
			if slices.ContainsFunc(o.lists, func(b listfile.List) bool { return b.Title == l.Title && slices.Equal(b.Songs, l.Songs) }) {
				continue // the same twice
			}
			if n := min(room, len(l.Songs)); n < len(l.Songs) {
				o.left += len(l.Songs) - n
				l.Songs = l.Songs[:n]
			}
			if room -= len(l.Songs); len(l.Songs) > 0 {
				o.lists = append(o.lists, l)
			}
		}
	}
	return o
}

func (o offer) songs() (n int) {
	for _, l := range o.lists {
		n += len(l.Songs)
	}
	return n
}

// matches finds for each of the lists the one here that it is a newer reading
// of: it came from a file too, has the same name, and a third of its songs are
// among these.
func (c *Control) matches(o offer) []match {
	taken := map[string]bool{}
	last := 0
	var here []library.List
	for _, l := range c.Library.Lists() {
		if n, ok := strings.CutPrefix(l.ID, fileList); ok && c.Library.Kept(l.ID) {
			here = append(here, l)
			i, _ := strconv.Atoi(n)
			last = max(last, i)
		}
	}
	out := make([]match, len(o.lists))
	for i, l := range o.lists {
		names := map[string]int{}
		for _, s := range l.Songs {
			names[library.Called(s.Title, s.Artist)]++
		}
		best := -1
		for _, old := range here {
			if taken[old.ID] || old.Title != library.Short(l.Title) {
				continue
			}
			left, same := len(l.Songs), 0
			had := map[string]int{}
			for _, k := range old.Songs {
				p := c.Library.Place(k)
				name := library.Called(p.Title, p.Artist)
				if had[name]++; had[name] <= names[name] {
					same++
				}
			}
			if left -= same; same*3 >= len(old.Songs) && same > best {
				best, out[i] = same, match{old.ID, true, left, len(old.Songs) - same}
			}
		}
		if best < 0 {
			last++
			out[i] = match{id: fileList + strconv.Itoa(last), fresh: len(l.Songs)}
		}
		taken[out[i].id] = true
	}
	return out
}

// brief is a name that is only mentioned.
func brief(s string) string {
	if r := []rune(s); len(r) > 40 {
		return string(r[:26]) + "…" + string(r[len(r)-12:])
	}
	return s
}

func counted(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s + " " + what + "s"
}

// question is what the listener says yes or no to: what comes in, what changes,
// and what then leaves this computer.
func (o offer) question(m []match) string {
	text := counted(len(o.lists), "playlist") + ", " + counted(o.songs(), "song") + "."
	if len(o.lists) == 1 {
		text = "“" + brief(o.lists[0].Title) + "”, " + counted(o.songs(), "song") + "."
	}
	here, fresh, gone := 0, 0, 0
	for _, q := range m {
		if q.here {
			here, fresh, gone = here+1, fresh+q.fresh, gone+q.gone
		}
	}
	if here > 0 {
		who := strconv.Itoa(here) + " are"
		if len(m) == 1 {
			who = "It is"
		} else if here == 1 {
			who = "One is"
		}
		if text += " " + who + " here already"; fresh+gone == 0 {
			text += ", with the same songs."
		} else {
			text += ": " + counted(fresh, "song") + " new, " + strconv.Itoa(gone) + " gone."
		}
	}
	text += " " + listsTell
	if o.left > 0 {
		text += " " + counted(o.left, "song") + " more are left out: " + counted(listfile.SongLimit, "song") + " at once are the most."
	}
	if n := len(o.bad); n > 0 {
		text += " " + o.bad[0]
		if n > 1 {
			text += " " + counted(n-1, "more file") + " gave nothing."
		}
	}
	return text
}

const listsTell = "To play a song from it, its title and artist go to YouTube and SoundCloud, and to lrclib.net for its words."

// takeOffer takes the lists in: their songs piece by piece, so that everything
// else goes on meanwhile, and at last the lists. Until then nothing is kept.
func (c *Control) takeOffer(ctx context.Context, o offer) (string, error) {
	var names *library.Names
	if _, err := c.on(func() (string, error) {
		if c.taking {
			return "", problem("Playlists are being added just now.")
		}
		c.taking, names = true, c.Library.Names()
		return "", nil
	}); err != nil {
		return "", err
	}
	defer c.on(func() (string, error) { c.taking = false; return "", nil })
	lists := make([]library.List, len(o.lists))
	for i, l := range o.lists {
		lists[i] = library.List{Title: library.Short(l.Title), Kind: "playlist"}
		for some := range slices.Chunk(l.Songs, atOnce) {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if _, err := c.on(func() (string, error) {
				for _, s := range some {
					if k, ok := names.Put(library.NameOnly(s.Title, s.Artist, s.Length, !s.Local)); ok {
						lists[i].Songs = append(lists[i].Songs, k)
					}
				}
				return "", nil
			}); err != nil {
				return "", err
			}
		}
	}
	return c.on(func() (string, error) {
		m := c.matches(o)
		for i, l := range slices.Backward(lists) { // the first goes first
			l.ID, l.Fetched = m[i].id, time.Now()
			c.Library.KeepList(l)
		}
		c.Asked()
		if len(lists) == 1 {
			return "Added: " + lists[0].Title + ", " + counted(o.songs(), "song"), nil
		}
		return "Added: " + counted(len(lists), "playlist") + ", " + counted(o.songs(), "song"), nil
	})
}

// offered reads files and says what is in them.
func (c *Control) offered(files []string) (o offer, question string, err error) {
	if o = readOffer(files); len(o.lists) == 0 {
		why := "There are no playlists in that."
		if len(files) == 1 && len(o.bad) == 1 {
			_, said, _ := strings.Cut(o.bad[0], ": ")
			why = strings.ToUpper(said[:1]) + said[1:]
		}
		return o, "", problem(why + " A CSV or Spotify's zip works.")
	}
	_, err = c.on(func() (string, error) { question = o.question(c.matches(o)); return "", nil })
	return o, question, err
}

// keepFile is that in the terminal: the question first, and with yes behind it
// what it asks.
func (c *Control) keepFile(ctx context.Context, path string, yes bool) (string, error) {
	o, question, err := c.offered([]string{path})
	if err != nil {
		return "", err
	}
	if !yes {
		return question + "\nIf that is fine, say it again with yes behind it.", nil
	}
	return c.takeOffer(ctx, o)
}

// windowLists offers a window what is in files; none: the listener chooses one.
func (ws *windows) windowLists(ctx context.Context, w *window, files []string) {
	note := ""
	if len(files) == 0 {
		path, err := "", errors.New("nothing to choose with")
		if ws.from.Lists != nil {
			path, err = ws.from.Lists(ctx)
		}
		if err != nil && ctx.Err() == nil {
			ws.log.Info("no file was chosen", "err", err)
			note = "The desktop shows no files to choose from. Drag one onto the window instead."
		}
		if path == "" && note == "" || ctx.Err() != nil {
			return
		}
		files = []string{path}
	}
	var o offer
	var question string
	if note == "" {
		var err error
		if o, question, err = ws.offered(files); err != nil {
			note = err.Error()
		}
	}
	if ctx.Err() != nil {
		return
	}
	ws.on(func() (string, error) {
		if note != "" {
			w.say(message{Said: note})
			return "", nil
		}
		w.offer = &o
		w.say(message{Offer: &toldOffer{Text: question}})
		return "", nil
	})
}

// windowTake says yes or no to what the window was offered.
func (ws *windows) windowTake(ctx context.Context, w *window, yes bool) {
	var o *offer
	ws.on(func() (string, error) {
		o, w.offer = w.offer, nil
		w.say(message{Offer: &toldOffer{Busy: yes && o != nil}})
		return "", nil
	})
	if o == nil || !yes {
		return
	}
	note, err := ws.takeOffer(ctx, *o)
	if err != nil {
		note = err.Error()
	}
	ws.on(func() (string, error) { w.say(message{Said: note, Offer: &toldOffer{}}); return "", nil })
}
