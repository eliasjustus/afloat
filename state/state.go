// Package state keeps what the player saves between runs. Every file is
// written as a whole, and one that can't be read is set aside under another
// name, never written over: some of it is the listener's only copy.
package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"afloat/internal/disk"
	"afloat/library"
)

// Dirs are the player's own folders.
type Dirs struct {
	State string // the library, the queue and the log
	Cache string // what can be fetched again
	Data  string // the programs of sources that aren't Afloat's own, with what they keep
}

// LibraryFile and QueueFile are the state files' paths.
func (d Dirs) LibraryFile() string { return filepath.Join(d.State, "library.json") }
func (d Dirs) QueueFile() string   { return filepath.Join(d.State, "queue.json") }

// PlaceFile is where it is kept how far a song has played since the queue was
// last written.
func (d Dirs) PlaceFile() string { return filepath.Join(d.State, "place.json") }

// SettingsFile is the settings' path, and LogFile the log's.
func (d Dirs) SettingsFile() string  { return filepath.Join(d.State, "settings.json") }
func (d Dirs) WindowFile() string    { return filepath.Join(d.State, "window.json") }   // the window's own
func (d Dirs) AccountFile() string   { return filepath.Join(d.State, "account.json") }  // the sign-in, and nothing else has it
func (d Dirs) ServerFile() string    { return filepath.Join(d.State, "server.json") }   // what opens the home server, likewise
func (d Dirs) WordsFolder() string   { return filepath.Join(d.State, "words") }         // of songs, the listener's own
func (d Dirs) SourcesFolder() string { return filepath.Join(d.Data, "sources") }        // no update of Afloat's touches it
func (d Dirs) FeedbackFile() string  { return filepath.Join(d.State, "feedback.json") } // what the listener has sent to Afloat's makers
func (d Dirs) LogFile() string       { return filepath.Join(d.State, "afloat.log") }

// LoadSettings reads the settings: the usual ones where the file says
// nothing. A missing file gives those, and so does an unreadable one, which
// is set aside.
func LoadSettings[T any](d Dirs, usual T) (T, error) {
	set := usual
	err := d.load(d.SettingsFile(), func(raw []byte) error {
		read := usual
		err := json.Unmarshal(raw, &read)
		if err == nil {
			set = read
		}
		return err
	})
	return set, err
}

// WriteAtomic writes data to file, for the owner only, through a temporary
// file in the same folder, synced before it is renamed over the old file.
func WriteAtomic(file string, data []byte) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(file)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = disk.Rename(tmp.Name(), file)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return SyncFolder(dir)
}

// SyncFolder has the names in dir written down for good.
func SyncFolder(dir string) error { return disk.Sync(dir) }

// now is the clock for broken-file names; tests replace it.
var now = time.Now

// setAside has how, a rename or a link, take an unreadable file to
// <name>.broken-<time>, and returns the new path. An older one of that name
// stays.
func setAside(file string, how func(from, to string) error) (string, error) {
	base := file + ".broken-" + now().UTC().Format("20060102T150405Z")
	to := base
	for i := 2; ; i++ {
		if _, err := os.Lstat(to); errors.Is(err, os.ErrNotExist) {
			return to, how(file, to)
		} else if err != nil {
			return to, err
		}
		to = fmt.Sprintf("%s-%d", base, i)
	}
}

// Broken reports a file that could not be read: it is at Moved. One that a
// newer version wrote is still in its place too, until Settle.
type Broken struct {
	File, Moved string
	Err         error
	Back        time.Time // it is a newer version's, and what this one knew then is there again
	doubt       bool      // see Doubt
}

func (b *Broken) Error() string {
	return fmt.Sprintf("%s unreadable (%v); moved to %s", b.File, b.Err, b.Moved)
}

func (b *Broken) Unwrap() error { return b.Err }

// Unpreserved reports a file that could not be opened, or that could not be
// read and not be set aside either. Its part starts empty, but nothing may be saved over it.
type Unpreserved struct {
	File string
	Err  error
}

func (u *Unpreserved) Error() string { return fmt.Sprintf("%s: %v", u.File, u.Err) }

func (u *Unpreserved) Unwrap() error { return u.Err }

// Newer says that raw was written by a version of Afloat that keeps it in
// another form than known, the newest one this version reads. It isn't damaged.
func Newer(raw []byte, known int) bool {
	var f struct {
		Version int `json:"version"`
	}
	return json.Unmarshal(raw, &f) == nil && f.Version > known
}

// load reads file with decode. A missing file is fine and changes nothing. A
// file that makes no sense is set aside and reported as *Broken. If a newer
// version wrote it, the copy from before that is read, if there is one.
func (d Dirs) load(file string, decode func([]byte) error) error {
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil { // it may be whole, and there again in a moment
		return &Unpreserved{File: file, Err: err}
	}
	if err = decode(raw); err == nil {
		return nil
	}
	var back time.Time
	var moved string
	var rerr error
	if Newer(raw, formats) {
		err, back = ErrNewer, d.older(file, decode)
		moved, rerr = beside(file, raw)
	} else {
		moved, rerr = setAside(file, os.Rename)
	}
	if rerr != nil {
		return &Unpreserved{File: file, Err: fmt.Errorf("unreadable (%v); setting it aside failed: %w", err, rerr)}
	}
	return &Broken{File: file, Moved: moved, Err: err, Back: back}
}

// Load is load for a file that another part of Afloat understands.
func Load(file string, decode func([]byte) error) error {
	return Dirs{State: filepath.Dir(file)}.load(file, decode)
}

// LoadLibrary reads the library. A missing file gives an empty one, and so
// does an unreadable one, which is set aside.
func (d Dirs) LoadLibrary() (*library.Library, error) {
	l := library.New()
	var is []byte // what lies in its place
	err := d.load(d.LibraryFile(), func(raw []byte) error {
		if is == nil {
			is = raw
		}
		read, err := library.Decode(raw)
		if err == nil {
			l = read
		}
		return err
	})
	if b := (*Broken)(nil); errors.As(err, &b) && b.Err == ErrNewer {
		b.doubt = !hide(l, is)
		Doubt(l, err)
	}
	return l, err
}

// formats is the newest form of library and queue that this version reads.
// Two rules keep a listener safe who goes back: a new form is first read by
// one published version and only written by the next, and a field that an older
// version would get wrong, or lose to the listener's harm, needs a new form.
const formats = library.Format

// queueFile holds the places of its songs too: it can be read without the
// library, and the two files needn't be written together.
type queueFile struct {
	Version int             `json:"version"`
	Offset  int64           `json:"offset_ms"` // how far the current song had played
	Queue   library.Saved   `json:"queue"`
	Places  []library.Place `json:"places"`
	// Written is when, in nanoseconds: a song that is begun again leaves the
	// same queue, and the place of its last hearing isn't this one's.
	Written int64 `json:"written,omitempty"`
}

// placeFile is how far the current song of one written queue has played. The
// queue can be megabytes, and this is written again and again while it plays.
type placeFile struct {
	Queue  string `json:"queue"` // which one, see Mark
	Offset int64  `json:"offset_ms"`
}

// Mark tells a queue as it was written from every other one.
func Mark(queue []byte) string {
	sum := sha256.Sum256(queue)
	return hex.EncodeToString(sum[:16])
}

// EncodePlace returns how far the current song of the queue with that mark has
// played, for saving.
func EncodePlace(mark string, offset time.Duration) ([]byte, error) {
	return json.Marshal(placeFile{mark, max(0, offset.Milliseconds())})
}

func validOffset(ms int64) bool { return ms >= 0 && ms <= math.MaxInt64/int64(time.Millisecond) }

// place is how far the song had played, if that was kept for this very queue.
// Where it wasn't, or can't be read, what the queue says holds.
func (d Dirs) place(queue []byte) (time.Duration, bool) {
	raw, err := os.ReadFile(d.PlaceFile())
	var f placeFile
	if err != nil || json.Unmarshal(raw, &f) != nil || f.Queue != Mark(queue) || !validOffset(f.Offset) {
		return 0, false
	}
	return time.Duration(f.Offset) * time.Millisecond, true
}

// LoadQueue reads the queue and how far its current song had played. A
// missing file gives an empty queue, and so does an unreadable one, which is
// set aside. l takes in the songs it doesn't know.
func (d Dirs) LoadQueue(l *library.Library) (*library.Queue, time.Duration, error) {
	q, offset := library.NewQueue(), time.Duration(0)
	err := d.load(d.QueueFile(), func(raw []byte) error {
		var f queueFile
		if err := json.Unmarshal(raw, &f); err != nil {
			return err
		}
		if f.Version != formats {
			return fmt.Errorf("version %d, want 1", f.Version)
		}
		read, ok := library.Restore(f.Queue)
		if !ok || !validOffset(f.Offset) || !l.Adopt(f.Places, f.Queue.Songs) {
			return errors.New("inconsistent queue")
		}
		if a := read.Away(); a != nil {
			for _, k := range a.Songs {
				if !l.Has(k) {
					read.Forget()
					break
				}
			}
		}
		q, offset = read, time.Duration(f.Offset)*time.Millisecond
		if at, ok := d.place(raw); ok {
			offset = at
		}
		return nil
	})
	return q, offset, err
}

// EncodeQueue returns the queue and how far its current song has played for
// saving.
func EncodeQueue(l *library.Library, q library.Saved, offset time.Duration) ([]byte, error) {
	f := queueFile{Version: formats, Offset: max(0, offset.Milliseconds()), Queue: q, Written: time.Now().UnixNano()}
	seen := map[library.Key]bool{}
	for _, k := range q.All() {
		if !seen[k] {
			seen[k] = true
			f.Places = append(f.Places, l.Place(k))
		}
	}
	return json.Marshal(f)
}
