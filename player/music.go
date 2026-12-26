package player

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"afloat/files"
	"afloat/internal/paths"
	"afloat/library"
	"afloat/source"
)

// music is the folder with the listener's own, and the files that are read out
// of it and elsewhere.
type music struct {
	*Control
	songs    []library.Key          // the folder's files, the newest first; nil: not looked at yet
	mute     map[library.Key]string // files without sound, by the stamp they had then
	numbers  map[string]bool        // of files' songs at SoundCloud that were asked about
	note     string                 // why its list isn't what is there now, or ""
	mayEmpty bool                   // the folder was just chosen: its list may be empty then
	chosen   int                    // how often it was
	changed  nudge                  // it was, or should be looked at again
	unread   nudge                  // there are files to read
}

func (m *music) begin(c *Control) { m.Control, m.changed, m.unread = c, make(nudge, 1), make(nudge, 1) }

const (
	musicList    = "downloads" // its list's ID
	musicEvery   = 5 * time.Minute
	shortestSong = 30 * time.Second // shorter sounds are no songs
)

const musicSlow = 20 * time.Second // then it is said that it is still being read

// keep has the songs of the music folder stand together in a list, and
// looks for new ones until ctx ends. A folder on a disk that doesn't answer
// holds up neither the end nor another folder.
func (m *music) keep(ctx context.Context) {
	for m.from.Files.Music != nil {
		its, stop := context.WithCancel(ctx)
		over := make(chan struct{})
		go func() { m.look(its); close(over) }()
		looked, slow := over, time.After(musicSlow)
		var next <-chan time.Time
		for wait := true; wait; {
			select {
			case <-ctx.Done():
				stop()
				return
			case <-looked:
				looked, slow, next = nil, nil, time.After(musicEvery)
			case <-slow:
				m.on(func() (string, error) { m.note = "It is still being read."; m.Changed(); return "", nil })
			case <-next:
				wait = false
			case <-m.changed: // another one was chosen
				wait = false
			}
		}
		stop()
	}
}

func (m *music) look(ctx context.Context) {
	var known map[string]string
	var folder string
	var anew int
	m.on(func() (string, error) {
		folder, anew = m.folder(), m.chosen
		known = m.Library.Stamps()
		for k, stamp := range m.mute {
			known[k.ID()] = stamp
		}
		return "", nil
	})
	var places []library.Place
	err := files.ErrNone
	if folder != "" {
		places, err = m.from.Files.Music(ctx, folder, known)
	}
	if ctx.Err() != nil {
		return
	}
	if err != nil && !errors.Is(err, files.ErrNone) {
		m.log.Info("the music folder was not read", "err", err)
	}
	stays := false
	m.on(func() (string, error) {
		if stays = anew != m.chosen; stays {
			return "", nil
		}
		// A drive that isn't there, or whose folder is empty without it, takes nothing away.
		l, there := m.Library.List(musicList)
		had := there && len(l.Songs) > 0
		none := errors.Is(err, files.ErrNone) || err == nil && !slices.ContainsFunc(places, lasts)
		if errors.Is(err, files.ErrAway) && m.set.Folder == "" && (m.mayEmpty || !had) { // the desktop's own needn't be there
			m.note = "The folder isn't there, or can't be opened."
			if errors.Is(err, os.ErrNotExist) && !m.mayEmpty {
				m.note = "" // nothing is wrong: they never had one
			}
			m.mayEmpty, places, err = false, nil, nil
			return "", nil
		}
		before := m.note
		switch m.note = ""; {
		case err != nil && !none:
			m.note, stays = noteOnMusic(err), true
		case none && folder != "" && had && !m.mayEmpty:
			m.note, stays = noteOnMusic(files.ErrNone), true
		case none && folder != "":
			m.note = "There are no songs in it."
		}
		m.mayEmpty = m.mayEmpty && stays
		if m.note != before {
			m.Changed()
		}
		return "", nil
	})
	if stays {
		return
	}
	var ask []string
	m.on(func() (string, error) {
		places = slices.DeleteFunc(places, func(p library.Place) bool { return p.Stamp != "" && m.mute[p.Key] == p.Stamp })
		m.songs = append([]library.Key{}, m.Library.Put(places...)...) // none is an answer too
		for _, k := range m.songs {
			if n := m.meet(k); n != "" && !m.numbers[n] {
				ask = append(ask, n)
			}
		}
		if slices.ContainsFunc(m.songs, func(k library.Key) bool { return m.Library.Place(k).Unread }) {
			m.unread.now()
		}
		if m.lay() {
			m.Changed()
		}
		return "", nil
	})
	if len(ask) == 0 {
		return
	}
	// What a file doesn't say: its cover, and what plays after it.
	songs, err := m.numbersOf().Songs(ctx, ask)
	if err != nil {
		m.log.Info("the music folder's songs were not asked about", "err", err)
		return
	}
	m.on(func() (string, error) {
		if m.numbers == nil {
			m.numbers = map[string]bool{}
		}
		for _, n := range ask {
			m.numbers[n] = true
		}
		m.Library.Put(songs...)
		for _, k := range m.songs {
			m.meet(k)
		}
		m.Changed()
		return "", nil
	})
}

// numbersOf is the source whose numbers names of files hold.
func (m *music) numbersOf() source.Source {
	o, _ := m.from.first(func(o source.Source) bool { return o.Songs != nil })
	return o
}

// meet joins a file to the song that it was downloaded from. Of
// one that isn't known here it gives the number there.
func (m *music) meet(k library.Key) (unknown string) {
	n := files.Number(k.ID())
	from := m.numbersOf().ID
	if n == "" || from == "" {
		return ""
	}
	there := library.KeyOf(from, n)
	if !m.Library.Has(there) {
		return n
	}
	a, b := m.Library.Place(k), m.Library.Place(there)
	x, y := strings.ToLower(a.Title), strings.ToLower(b.Title)
	if !a.Unread && x != "" && y != "" && (strings.Contains(x, y) || strings.Contains(y, x)) && (a.Length-b.Length).Abs() < 5*time.Second {
		m.Library.Meet(k, there)
	}
	return ""
}

// lasts says that a file is no mere sound, as far as is known.
func lasts(p library.Place) bool { return p.Length == 0 || p.Length >= shortestSong }

// lay puts the music folder's songs into their list. It reports whether
// that is another one now.
func (m *music) lay() bool {
	if m.songs == nil {
		return false
	}
	var songs []library.Key
	for _, k := range m.songs {
		p := m.Library.Place(k)
		if _, mute := m.mute[k]; !(mute && !p.Unread) && lasts(p) {
			m.meet(k)
			songs = append(songs, k)
		}
	}
	was, there := m.Library.List(musicList)
	if there == (len(songs) > 0) && slices.Equal(was.Songs, songs) {
		return false
	}
	if len(songs) == 0 {
		m.Library.Leave(library.File, func(library.Part) bool { return true })
		return true
	}
	m.Library.Mirror(library.File, 0, []library.Part{{Name: "music", Lists: []library.List{{ID: musicList, Title: "Downloads", Kind: "playlist", Songs: songs}}}}, nil)
	return true
}

// folder is where the listener's music is, "" for nowhere.
func (m *music) folder() string {
	if m.set.Folder != "" {
		return m.set.Folder
	}
	if usual := m.from.Files.Usual; usual != nil {
		return usual()
	}
	return ""
}

const folderAnswers = 10 * time.Second // a folder that is chosen

// opens tells why a path is no folder to read. On a disk that doesn't answer
// it can take for ever.
var opens = func(path string) error {
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return problem("There is no folder " + library.Short(path) + ".")
	}
	d, err := os.Open(path)
	if err != nil {
		return problem("That folder can't be opened.")
	}
	d.Close()
	return nil
}

// choose has another folder be the music folder; "" is the desktop's.
func (m *music) choose(ctx context.Context, path string) (string, error) {
	if path != "" {
		path = filepath.Clean(path)
		if !filepath.IsAbs(path) {
			return "", problem("There is no folder " + library.Short(path) + ".")
		}
		is := make(chan error, 1)
		go func() { is <- opens(path) }()
		select {
		case err := <-is:
			if err != nil {
				return "", err
			}
		case <-time.After(folderAnswers):
			return "", problem("That folder doesn't answer.")
		case <-ctx.Done():
			return "", problem("Afloat has ended.")
		}
	}
	return m.on(func() (string, error) {
		if m.from.Files.Music == nil {
			return "", problem("There is no music folder here.")
		}
		m.set.Folder = path
		m.Control.keep()
		m.chosen++
		m.note, m.mayEmpty = "It is being read.", true
		m.changed.now()
		m.Changed()
		if path = m.folder(); path == "" {
			return "The desktop has no music folder.", nil
		}
		return "Your music is now what is in " + library.Short(path) + ".", nil
	})
}

// noteOnMusic says why the music folder's list isn't what is there now.
func noteOnMusic(err error) string {
	var words problem
	switch {
	case errors.Is(err, files.ErrAway):
		return "The folder isn't there, or can't be opened. Its songs stay in the list."
	case errors.Is(err, files.ErrNone):
		return "There are no songs in it now. Those from before stay in the list."
	case errors.Is(err, files.ErrTooMany):
		return "There is too much in that folder. Choose one inside it."
	case errors.As(err, &words):
		return words.Error()
	}
	return library.Short(err.Error())
}

// windowFolder takes the music folder that a window names, or has the listener
// choose one.
func (m *music) windowFolder(ctx context.Context, w *window, path string) {
	note, err := "", error(nil)
	path = paths.Whole(path)
	if path == "" {
		if m.from.Folder == nil {
			err = errors.New("nothing to choose with")
		} else {
			path, err = m.from.Folder(ctx)
		}
		if err != nil && ctx.Err() == nil {
			m.log.Info("no folder was chosen", "err", err)
			note = "The desktop shows no folders to choose from. Type its path instead."
		}
		if path == "" && note == "" || ctx.Err() != nil {
			return
		}
	}
	if note == "" {
		if note, err = m.choose(ctx, path); err != nil {
			note = err.Error()
		}
	}
	m.on(func() (string, error) { w.say(message{Said: note}); return "", nil })
}

// keepFiles reads the files that were found but not read yet, those that play
// next first, until ctx ends. Those nothing needs any more are left. What holds no sound leaves the queue; what can't
// be reached now is tried again after the next start.
func (m *music) keepFiles(ctx context.Context) {
	away := map[library.Key]bool{}
	m.unread.now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.unread:
			clear(away)
		}
		for len(m.unread) == 0 {
			var keys []library.Key
			m.on(func() (string, error) { keys = m.nextUnread(away); return "", nil })
			if len(keys) == 0 {
				break
			}
			read := make([]library.Place, len(keys))
			next := make(chan int)
			var readers sync.WaitGroup
			for range min(filesAtOnce, len(keys)) {
				readers.Go(func() {
					for i := range next {
						if got, err := m.from.Files.Read(ctx, keys[i].ID(), nil); len(got) > 0 {
							read[i] = got[0]
						} else if _, there := os.Stat(keys[i].ID()); !errors.Is(err, files.ErrNone) || there != nil {
							read[i].Unread = true
						}
					}
				})
			}
			n := 0
			for ; n < len(keys) && len(m.unread) == 0; n++ { // or others were named, which may be wanted first
				next <- n
			}
			close(next)
			readers.Wait()
			if ctx.Err() != nil {
				return
			}
			m.on(func() (string, error) { m.haveRead(keys[:n], read, away); return "", nil })
		}
	}
}

const (
	filesAtOnce = 4
	filesInARow = 64 // read before they are shown
)

// nextUnread are files to read now.
func (m *music) nextUnread(away map[library.Key]bool) []library.Key {
	var keys []library.Key
	seen := map[library.Key]bool{}
	add := func(k library.Key) {
		if len(keys) < filesInARow && !seen[k] && !away[k] && m.Library.Place(k).Unread {
			keys = append(keys, k)
			seen[k] = true
		}
	}
	queue := m.Queue.Entries()
	from := max(0, m.Queue.Pos())
	for i := range queue {
		add(queue[(from+i)%len(queue)].Key)
	}
	for _, k := range append(slices.Clone(m.shown.keys), m.Library.Unread()...) {
		add(k)
	}
	return keys
}

// silent says of a file that it holds no sound.
func (m *music) silent(at library.Place) bool {
	_, mute := m.mute[at.Key]
	return mute && !at.Unread
}

// tell adds to t what is known of the folder.
func (m *music) tell(t *toldSource) {
	l, _ := m.Library.List(musicList)
	t.Name, t.Folder, t.Chosen, t.Songs, t.Trouble = "Your music", m.folder(), m.set.Folder != "", len(l.Songs), m.note
}

// haveRead takes in what the files at keys say.
func (m *music) haveRead(keys []library.Key, read []library.Place, away map[library.Key]bool) {
	silent := map[library.Key]bool{}
	for i, k := range keys {
		switch p := read[i]; {
		case p.Unread:
			away[k] = true
		case p.Key == k:
			m.Library.Put(p)
		default:
			silent[k] = true
			p = m.Library.Place(k)
			if m.mute == nil {
				m.mute = map[library.Key]string{}
			}
			m.mute[k] = p.Stamp
			p.Unread, p.Stamp = false, "" // named again, it is looked at again
			m.Library.Put(p)
		}
	}
	gone := false
	for i := m.Queue.Len() - 1; i >= 0 && len(silent) > 0; i-- {
		gone = silent[m.Queue.At(i).Key] && m.Queue.Remove(i) || gone
	}
	if e, ok := m.Queue.Current(); ok && m.length == 0 {
		m.length = listed(m.Library.Place(e.Key).Length, m.position)
	}
	m.unsaved.queue = m.unsaved.queue || gone
	m.lay()
	m.Changed()
}
