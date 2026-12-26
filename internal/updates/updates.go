// Package updates looks for a newer Afloat, and has it ready for the next
// start. Only a downloaded Afloat does that, and only what is signed with
// Afloat's own key is taken: whoever holds the place it comes from can keep
// it back, but not give out another.
package updates

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"afloat/internal/childproc"
	"afloat/internal/paths"
	"afloat/internal/programs"
	"afloat/internal/version"
	"afloat/state"
)

// Both are set when a version is built that is to be published, by tools/pack.
// Without them nothing is ever asked.
var (
	Key  string // the public one, in base64
	From string // the folder with the list, https://…/
)

// header comes before what is signed: a list for anything else can't pass for one.
const header = "Afloat's list of releases, form 1\n"

// System is one that there are versions for.
type System struct {
	kind string // stands in its list
	List string // the list's file name, and with .sig its signature's
	end  string // ends an archive's file name
}

// Systems are all of them, by their names in Go.
var Systems = map[string]System{
	"linux":   {"afloat linux-x86_64 1", "afloat-x86_64.json", "-x86_64.tar.gz"},
	"windows": {"afloat windows-x86_64 1", "afloat-windows-x86_64.json", "-windows-x86_64.tar.gz"},
}

var here = Systems[runtime.GOOS]

// Archive is the file name of a version's archive.
func (s System) Archive(version string) string { return "afloat-" + version + s.end }

// Of is the version whose archive has that file name.
func (s System) Of(archive string) (string, bool) {
	v, ok := strings.CutPrefix(archive, "afloat-")
	v, too := strings.CutSuffix(v, s.end)
	return v, ok && too && version.Is(v)
}

// list is what is signed.
type list struct {
	Kind    string `json:"kind"`
	Version string `json:"version"`
	Day     string `json:"day"` // it was made
	File    string `json:"file"`
	Size    int64  `json:"size"`
	Sum     string `json:"sha256"`
}

const (
	mostList = 64 << 10
	mostFile = 300 << 20
	every    = 24 * time.Hour
	again    = 2 * time.Hour // after it went wrong
)

// note is what is remembered beside the versions.
type note struct {
	Seen  string    `json:"seen,omitempty"`  // the newest version that a list told of
	Asked time.Time `json:"asked,omitzero"`  // last
	Heard time.Time `json:"heard,omitzero"`  // a list that is Afloat's came last
	Bad   int       `json:"failed,omitzero"` // so often since then
	Not   string    `json:"not,omitempty"`   // a version whose programs don't load here
	Nots  int       `json:"nots,omitzero"`   // so often they didn't
}

const oftenNot = 2 // then it isn't fetched again: a computer that is busy may be to blame once

// Keeper looks for newer versions. Its methods can be called from anywhere.
type Keeper struct {
	Changed func() // what State says is another now; called on any goroutine

	folder programs.Folder
	runs   string // the version that runs
	key    ed25519.PublicKey
	from   string
	on     atomic.Bool
	log    *slog.Logger
	client *http.Client
	now    func() time.Time
	tries  func(ctx context.Context, dir, version string) error
	idle   time.Duration

	wake chan struct{}

	mu    sync.Mutex
	note  note
	known version.Updates // but whether it is on
}

// Open says what there is to say for the program self. Its Keeper does nothing
// before Run.
func Open(self string, place programs.Place, on bool, log *slog.Logger) *Keeper {
	k := &Keeper{runs: version.Number, from: From, log: log, now: time.Now, tries: try, idle: 30 * time.Second, wake: make(chan struct{}, 1)}
	k.on.Store(on)
	key, err := base64.StdEncoding.DecodeString(Key)
	at := filepath.Dir(filepath.Dir(self))
	if err != nil || len(key) != ed25519.PublicKeySize || !strings.HasSuffix(From, "/") || !version.Is(k.runs) || !place.Is(programs.Folder(at)) || !place.Folder.Runs(filepath.Base(filepath.Dir(self))) {
		return k
	}
	k.folder, k.key = place.Folder, key
	k.client = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 || !k.safe(req.URL) {
			return errors.New("it leads elsewhere")
		}
		return nil
	}}
	if raw, err := os.ReadFile(k.noteFile()); err == nil {
		json.Unmarshal(raw, &k.note)
	}
	k.look()
	return k
}

func (k *Keeper) noteFile() string { return filepath.Join(string(k.folder), programs.Notes) }

// safe says that nobody on the way can read or change it. This computer itself
// is for tests, which have it in From.
func (k *Keeper) safe(u *url.URL) bool {
	return u.Scheme == "https" || u.Hostname() == "127.0.0.1" && strings.HasPrefix(k.from, "http://127.0.0.1:")
}

// look works out what there is to say. k.mu is held, or nobody else has k.
func (k *Keeper) look() {
	s := version.Updates{Can: true, Heard: k.note.Heard}
	if u, err := url.Parse(k.from); err == nil {
		s.From = u.Hostname()
	}
	if v := k.folder.At(programs.Next); k.folder.Runs(v) && version.Newer(v, k.runs) {
		s.Seen, s.Ready = v, true
	} else if v := k.note.Seen; version.Newer(v, k.runs) {
		s.Seen, s.Left, s.Back = v, k.gaveUp(v), k.folder.Left(v) == programs.WentBack
	}
	k.known = s
}

// State is what is known of newer versions.
func (k *Keeper) State() version.Updates {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.client != nil { // a click on a download may have put one there
		k.look()
	}
	s := k.known
	s.On = s.Can && k.on.Load()
	return s
}

// gaveUp says that v isn't tried again. k.mu is held.
func (k *Keeper) gaveUp(v string) bool {
	return k.folder.Left(v) != "" || k.note.Not == v && k.note.Nots >= oftenNot
}

// Let says whether it may look for newer versions.
func (k *Keeper) Let(on bool) {
	k.on.Store(on)
	select {
	case k.wake <- struct{}{}:
	default:
	}
}

// Run looks for newer versions until ctx ends, first after a while: a start
// has other things to do.
func (k *Keeper) Run(ctx context.Context, first time.Duration) {
	if k.client == nil {
		return
	}
	wait := first
	for {
		t := time.NewTimer(min(wait, time.Hour)) // which stands still while the computer sleeps
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-k.wake:
			t.Stop()
		case <-t.C:
		}
		if wait = k.due(); !k.on.Load() {
			wait = every
		} else if wait <= 0 {
			k.once(ctx)
			wait = max(k.due(), time.Minute) // also where nothing can be noted
		}
	}
}

// due is how long it is until it is time to ask.
func (k *Keeper) due() time.Duration {
	k.mu.Lock()
	defer k.mu.Unlock()
	usual := every
	if k.note.Bad > 0 {
		usual = min(every, again<<min(k.note.Bad-1, 4))
	}
	since := k.now().Round(0).Sub(k.note.Asked) // by the clock on the wall
	if since < 0 {                              // the clock was wrong, then or now
		return 0
	}
	return usual - since
}

// errNothing: there is nothing newer.
var errNothing = errors.New("nothing newer")

func (k *Keeper) once(ctx context.Context) {
	ctx, stop := context.WithTimeout(ctx, time.Hour)
	defer stop()
	go func() { // turned off, it ends
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(300 * time.Millisecond):
				if !k.on.Load() {
					stop()
				}
			}
		}
	}()
	k.mu.Lock()
	was := k.note.Asked
	k.note.Asked = k.now().Round(0) // noted first: a computer that goes down each time doesn't ask at every start
	k.save()
	k.mu.Unlock()
	v, err := k.fetch(ctx)
	k.mu.Lock()
	switch {
	case err != nil && errors.Is(ctx.Err(), context.Canceled): // Afloat ends, or it was turned off
		k.note.Asked = was
	case err == nil:
		k.log.Info("a newer version is ready", "version", v)
		k.note.Bad = 0
	case errors.Is(err, errNothing):
		k.note.Bad = 0
	default:
		k.note.Bad++
		k.log.Info("no newer version could be taken", "why", err)
	}
	k.save()
	k.look()
	k.mu.Unlock()
	if k.Changed != nil {
		k.Changed()
	}
}

// save is called with k.mu held.
func (k *Keeper) save() {
	raw, err := json.Marshal(k.note)
	if err == nil {
		err = state.WriteAtomic(k.noteFile(), raw)
	}
	if err != nil {
		k.log.Error("when it was asked for a newer version can't be noted", "err", err)
	}
}

// fetch has the newest version ready, if there is one that is newer than what
// runs and than what waits.
func (k *Keeper) fetch(ctx context.Context) (string, error) {
	l, err := k.ask(ctx)
	if err != nil {
		return "", err
	}
	k.mu.Lock()
	seen := k.note.Seen
	if !version.Newer(seen, l.Version) {
		k.note.Heard = k.now().Round(0)
	}
	if seen == "" || version.Newer(l.Version, seen) {
		k.note.Seen = l.Version
	}
	k.mu.Unlock()
	if version.Newer(seen, l.Version) {
		return "", fmt.Errorf("the list is an old one: %s, and there was %s", l.Version, seen)
	}
	k.mu.Lock()
	gaveUp := k.gaveUp(l.Version)
	k.mu.Unlock()
	if next := k.folder.At(programs.Next); !version.Newer(l.Version, k.runs) || gaveUp || next == l.Version && k.folder.Runs(next) {
		return "", errNothing
	}
	part := ""
	if !k.folder.Runs(l.Version) {
		var gone func()
		if part, gone, err = k.folder.Part(); err != nil {
			return "", err
		}
		defer gone()
		if err := k.take(ctx, l, part); err != nil {
			return "", err
		}
	}
	// A starter, or another download that is put here, may be at it just now.
	free, err := k.folder.Lock(func() bool { time.Sleep(200 * time.Millisecond); return ctx.Err() == nil })
	if err != nil {
		return "", errors.Join(ctx.Err(), err)
	}
	defer free()
	if !k.folder.Runs(l.Version) {
		if k.folder.Left(l.Version) != "" {
			return "", errNothing
		}
		if err := k.folder.Add(filepath.Join(part, "version"), l.Version); err != nil {
			return "", err
		}
	}
	return l.Version, k.folder.Point(programs.Next, l.Version)
}

// ask fetches the list and makes sure that it is Afloat's.
func (k *Keeper) ask(ctx context.Context) (list, error) {
	var l list
	raw, err := k.small(ctx, here.List)
	if err != nil {
		return l, err
	}
	sig, err := k.small(ctx, here.List+".sig")
	if err != nil {
		return l, err
	}
	if err := Verify(k.key, raw, sig); err != nil {
		return l, err
	}
	if err := json.Unmarshal(raw, &l); err != nil {
		return l, errors.New("the list can't be read")
	}
	return l, l.check(here)
}

func (l list) check(s System) error {
	sum, err := hex.DecodeString(l.Sum)
	switch {
	case l.Kind != s.kind:
		return fmt.Errorf("the list is of something else: %.40q", l.Kind)
	case !version.Is(l.Version) || err != nil || len(sum) != sha256.Size || l.Size <= 0 || l.Size > mostFile || l.File != s.Archive(l.Version):
		return errors.New("the list makes no sense")
	}
	return nil
}

// Verify says whether sig, in base64, is key's signature of a list.
func Verify(key ed25519.PublicKey, raw, sig []byte) error {
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, append([]byte(header), raw...), s) {
		return errors.New("the list isn't signed by Afloat")
	}
	return nil
}

// Sign makes the list for an archive, and its signature.
func (s System) Sign(key ed25519.PrivateKey, version, day string, size int64, sum []byte) (raw, sig []byte, err error) {
	l := list{s.kind, version, day, s.Archive(version), size, hex.EncodeToString(sum)}
	if err := l.check(s); err != nil {
		return nil, nil, err
	}
	if raw, err = json.MarshalIndent(l, "", " "); err != nil {
		return nil, nil, err
	}
	raw = append(raw, '\n')
	return raw, []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, append([]byte(header), raw...))) + "\n"), nil
}

// open asks for a file. It ends when nothing comes any more.
func (k *Keeper) open(ctx context.Context, name string) (io.ReadCloser, error) {
	u, err := url.Parse(k.from + name)
	if err != nil || !k.safe(u) {
		return nil, errors.New("the address isn't safe")
	}
	ctx, stop := context.WithCancel(ctx)
	late := time.AfterFunc(k.idle, stop)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		stop()
		return nil, err
	}
	req.Header.Set("User-Agent", "Afloat") // not which, and not for whom
	resp, err := k.client.Do(req)
	if err == nil && resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		err = fmt.Errorf("%s: %s", name, resp.Status)
	}
	if err != nil {
		late.Stop()
		stop()
		return nil, err
	}
	return &body{resp.Body, late, k.idle, stop}, nil
}

type body struct {
	io.ReadCloser
	late *time.Timer
	idle time.Duration
	stop func()
}

func (b *body) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.late.Reset(b.idle)
	}
	return n, err
}

func (b *body) Close() error {
	b.late.Stop()
	b.stop()
	return b.ReadCloser.Close()
}

func (k *Keeper) small(ctx context.Context, name string) ([]byte, error) {
	in, err := k.open(ctx, name)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	raw, err := io.ReadAll(io.LimitReader(in, mostList+1))
	if err == nil && len(raw) > mostList {
		err = errors.New(name + " is far too large")
	}
	return raw, err
}

// take fetches the archive, makes sure that it is the one the list names,
// unpacks it into "version" in the folder part, and has its programs say who
// they are.
func (k *Keeper) take(ctx context.Context, l list, part string) error {
	file, err := os.CreateTemp(part, "archive")
	if err != nil {
		return err
	}
	defer file.Close()
	in, err := k.open(ctx, l.File)
	if err != nil {
		return err
	}
	defer in.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, h), io.LimitReader(in, l.Size+1))
	if err != nil {
		return err
	}
	if n != l.Size || !is(h, l.Sum) {
		return errors.New("what came isn't what the list names")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	dir := filepath.Join(part, "version")
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	if err := programs.Unpack(ctx, file, dir, "Afloat/"+programs.Inside+"/"+l.Version+"/"); err != nil {
		return err
	}
	os.Remove(file.Name()) // the room is needed no more
	if err := k.tries(ctx, dir, l.Version); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		k.mu.Lock()
		if k.note.Not != l.Version {
			k.note.Not, k.note.Nots = l.Version, 0
		}
		k.note.Nots++
		k.mu.Unlock()
		return fmt.Errorf("%s doesn't run here: %w", l.Version, err)
	}
	return nil
}

func is(h hash.Hash, sum string) bool { return hex.EncodeToString(h.Sum(nil)) == sum }

// try has every program load and say its version, in empty folders of their own.
func try(ctx context.Context, dir, v string) error {
	home, gone, err := programs.Moment("", "afloat-try")
	if err != nil {
		return err
	}
	defer gone()
	ctx, stop := context.WithTimeout(ctx, 2*time.Minute) // a computer that is busy playing
	defer stop()
	for _, words := range [][]string{{"afloat", "version"}, {"afloat-window", "--version"}, {"parts/ffmpeg", "-version"}, {"parts/ffprobe", "-version"}} {
		cmd := exec.CommandContext(ctx, filepath.Join(dir, filepath.FromSlash(words[0])+paths.Exe), words[1:]...)
		cmd.Env = apart(home)
		childproc.Dies(cmd)
		cmd.Dir, cmd.WaitDelay = home, time.Second
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s: %w: %.200s", words[0], err, out)
		}
		if strings.HasPrefix(words[0], "afloat") && strings.TrimSpace(string(out)) != "Afloat "+v {
			return fmt.Errorf("%s calls itself %.60q", words[0], out)
		}
	}
	return nil
}
