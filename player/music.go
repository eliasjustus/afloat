package player

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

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
				m.on(func() (string, error) {
					if len(m.changed) == 0 { // no new folder waiting for this loop
						m.note = "It is still being read."
						m.Changed()
					}
					return "", nil
				})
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
	var anew uint64
	var were []library.Place
	m.on(func() (string, error) {
		folder, anew, were = m.folder(), m.folders.chosen, m.Library.At(library.File)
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
	some := &files.Some{}
	if errors.As(err, &some) {
		err = nil
	}
	went := moved(were, places)
	if err != nil && !errors.Is(err, files.ErrNone) {
		m.log.Info("the music folder was not read", "err", err)
	}
	stays := false
	m.on(func() (string, error) {
		if stays = anew != m.folders.chosen; stays {
			return "", nil
		}
		for from, to := range went {
			if !m.Library.Move(from, to) {
				continue
			}
			if err := m.from.Shelf.Move(string(from), string(to)); err != nil {
				m.log.Error("a song's own words didn't come along", "err", err)
			}
			if m.at == from {
				m.at = to
			}
			m.unsaved.queue = m.Queue.Move(from, to) || m.unsaved.queue
			m.Changed()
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
		default:
			if places, stays = m.stayed(l.Songs, places, some.Away); stays {
				m.note, stays = "A part of the folder isn't there, or can't be opened. Its songs stay in the list.", false
			} else if some.Of > 0 {
				m.note = fmt.Sprintf("Only the newest %d of its %d songs are in the list.", files.Most, some.Of)
			}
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
		if anew != m.folders.chosen {
			return "", nil
		}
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
		if anew != m.folders.chosen {
			return "", nil
		}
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

// moved are the files that lie at another path than they did, by the one they
// had: a folder was given another name, say. Size and time tell that it is
// the same file, where only one was and only one is like that.
func moved(were, are []library.Place) map[library.Key]library.Key {
	like := func(p library.Place) string { // without the time of the change itself
		f := strings.Fields(p.Stamp)
		return strings.Join(f[:min(2, len(f))], " ")
	}
	known, came := map[library.Key]bool{}, map[string][]library.Place{}
	for _, p := range were {
		known[p.Key] = true
	}
	for _, p := range are {
		if !known[p.Key] && p.Stamp != "" {
			came[like(p)] = append(came[like(p)], p)
		}
	}
	gone := map[string][]library.Place{}
	for _, p := range were {
		if p.Stamp == "" || len(came[like(p)]) != 1 {
			continue
		}
		if _, err := os.Stat(p.Key.ID()); errors.Is(err, os.ErrNotExist) {
			gone[like(p)] = append(gone[like(p)], p)
		}
	}
	went := map[library.Key]library.Key{}
	for its, p := range gone {
		if is := came[its][0]; len(p) == 1 && (is.Length == 0 || p[0].Length == 0 || is.Length == p[0].Length) {
			went[p[0].Key] = is.Key
		}
	}
	return went
}

// stayed is places with those of the songs before that lie where nothing can be
// looked into now, each behind the one it stood behind.
func (m *music) stayed(before []library.Key, places []library.Place, away []string) (all []library.Place, some bool) {
	if len(away) == 0 {
		return places, false
	}
	is := map[library.Key]bool{}
	for _, p := range places {
		is[p.Key] = true
	}
	behind := map[library.Key][]library.Place{}
	var last library.Key
	for _, k := range before {
		if is[k] {
			last = k
		} else if slices.ContainsFunc(away, func(a string) bool {
			return k.ID() == a || strings.HasPrefix(k.ID(), a+string(filepath.Separator))
		}) {
			p := m.Library.Place(k)
			behind[last], some = append(behind[last], p), true
		}
	}
	all = append(all, behind[""]...)
	for _, p := range places {
		all = append(append(all, p), behind[p.Key]...)
	}
	return all, some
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
		if !m.silent(p) && lasts(p) {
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
	if k := library.Key(m.set.Folder); k.Source() == library.File {
		return k.ID()
	}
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
	return m.chooseFolder(ctx, path, m.folders.asked.Add(1))
}

func (m *music) chooseFolder(ctx context.Context, path string, n uint64) (string, error) {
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
		if ctx.Err() != nil || n < m.folders.chosen {
			return "", context.Canceled
		}
		if m.from.Files.Music == nil {
			return "", problem("There is no music folder here.")
		}
		if m.set.Folder = path; !utf8.ValidString(path) { // which can't be written down as it is
			m.set.Folder = string(library.KeyOf(library.File, path))
		}
		m.Control.keep()
		m.folders.chosen = n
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
func (m *music) windowFolder(ctx context.Context, w *window, a ask, n uint64) {
	note, err := "", error(nil)
	path := paths.Whole(a.Text)
	if a.Do == "usualfolder" {
		path = ""
	} else if path == "" {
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
		if note, err = m.chooseFolder(ctx, path, n); err != nil {
			note = err.Error()
		}
	}
	m.on(func() (string, error) {
		if ctx.Err() == nil && n >= m.folders.chosen {
			w.say(message{Said: note})
		}
		return "", nil
	})
}

// keepFiles reads the files that were found but not read yet, those that play
// next first, until ctx ends. Those nothing needs any more are left. What holds no sound leaves the queue; what can't
// be reached now is tried again after the next start.
func (m *music) keepFiles(ctx context.Context) {
	away := map[library.Key]bool{}
	readers := make(chan struct{}, filesAtOnce+filesStuck)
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
			var all sync.WaitGroup
			for range min(filesAtOnce, len(keys)) {
				all.Go(func() {
					for i := range next {
						read[i] = m.readFile(ctx, readers, keys[i])
					}
				})
			}
			n := 0
			for ; n < len(keys) && len(m.unread) == 0; n++ { // or others were named, which may be wanted first
				next <- n
			}
			close(next)
			all.Wait()
			if ctx.Err() != nil {
				return
			}
			m.on(func() (string, error) { m.haveRead(keys[:n], read, away); return "", nil })
		}
	}
}

const (
	filesAtOnce = 4
	filesInARow = 64               // read before they are shown
	filesStuck  = 32               // on drives that don't answer, till nothing more is read
	fileAnswers = 30 * time.Second // longer than a slow one is read
)

// readFile reads a file; nothing if it holds no sound. A drive that doesn't
// answer holds up neither the other files nor the end: whoever asked it is
// left behind, still among the readers.
func (m *music) readFile(ctx context.Context, readers chan struct{}, k library.Key) library.Place {
	select {
	case readers <- struct{}{}:
	default:
		return library.Place{Unread: true}
	}
	p, ok := soon(ctx, fileAnswers, func() (p library.Place) {
		defer func() { <-readers }()
		if got, err := m.from.Files.Read(ctx, k.ID(), nil); len(got) > 0 {
			p = got[0]
		} else if _, there := os.Stat(k.ID()); !errors.Is(err, files.ErrNone) || there != nil {
			p.Unread = true
		}
		return p
	})
	p.Unread = p.Unread || !ok
	return p
}

// soon is what f gives, if it does before ctx ends and within so long. f may
// be reading from a drive that never answers, which nothing can end.
func soon[T any](ctx context.Context, within time.Duration, f func() T) (what T, ok bool) {
	is := make(chan T, 1)
	go func() { is <- f() }()
	late := time.NewTimer(within)
	defer late.Stop()
	select {
	case what = <-is:
		return what, true
	case <-ctx.Done():
	case <-late.C:
	}
	return what, false
}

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
	m.Player.changed()
	m.saveWithin(keepRead)
}
