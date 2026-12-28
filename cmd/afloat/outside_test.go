package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"afloat/internal/outside"
	"afloat/internal/paths"
	"afloat/library"
	"afloat/player"
	"afloat/soundcloud"
	"afloat/source"
	"afloat/state"
)

// standsIn is the test's program as a source. It is whom its file is named
// after. What stands behind the program in its file says how it goes wrong.
func standsIn() {
	id := library.Source(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(os.Args[0]), "afloat-"), paths.Exe))
	self, _ := os.ReadFile(os.Args[0])
	if _, err := os.Stat(os.Getenv("AFLOAT_STANDS_IN")); err == nil || bytes.HasSuffix(self, []byte("never starts")) {
		os.Exit(3)
	}
	if bytes.HasSuffix(self, []byte("fails in its place")) && !strings.Contains(os.Getenv("AFLOAT_KEPT"), "afloat-try-") {
		os.Exit(3)
	}
	if _, err := os.Stat(os.Getenv("AFLOAT_STANDS_IN") + "-late"); err == nil {
		time.Sleep(time.Minute)
	}
	of := "one"
	if bytes.HasSuffix(self, []byte("two")) {
		of = "two"
	}
	kept := os.Getenv("AFLOAT_KEPT")
	os.MkdirAll(kept, 0o700)
	os.WriteFile(filepath.Join(kept, "mine"), []byte("kept"), 0o600)
	os.WriteFile(filepath.Join(kept, "folders"), []byte(os.Getenv("AFLOAT_CACHE")+"\n"+os.Getenv("AFLOAT_LENT")), 0o600)
	os.WriteFile(filepath.Join(kept, "songs"), []byte(os.Getenv("AFLOAT_SONGS")), 0o600)
	s := source.Server{Version: of, Source: source.Source{ID: id, Name: "Stand-in", Search: func(_ context.Context, words string) ([]library.Place, error) {
		return []library.Place{{Key: library.KeyOf(id, "1"), Address: "https://" + string(id) + ".example/1", Title: of + " " + words}}, nil
	}}}
	if library.Outside(id) {
		s.Sites = []string{string(id) + ".example"}
	}
	if file := os.Getenv("AFLOAT_ACCOUNT"); file != "" {
		s.Source.Account = &source.Account{Library: func(context.Context, int64, bool, func(library.Part, []library.Place), func(string, int, int)) ([]library.Part, []library.Place, error) {
			return nil, nil, nil
		}, SignIn: &source.SigningIn{Page: soundcloud.SignInPage, State: func() source.Signed {
			if !there(file) {
				return source.Signed{}
			}
			return source.Signed{ID: 7, Name: "Anna"}
		}, Out: func(context.Context) error { return os.Remove(file) }}}
	}
	s.Run(context.Background(), os.Stdin, os.Stdout)
}

type trial struct {
	*testing.T
	dirs  state.Dirs
	fails string // while this file is there no program starts
	key   ed25519.PrivateKey
	now   *outsiders
	yt    source.Source
}

func trialOf(t *testing.T) *trial {
	at := t.TempDir()
	_, key, _ := ed25519.GenerateKey(nil)
	r := &trial{T: t, key: key, fails: filepath.Join(at, "fails"), dirs: state.Dirs{State: filepath.Join(at, "state"), Cache: filepath.Join(at, "cache"), Data: filepath.Join(at, "data")}}
	t.Setenv("AFLOAT_STANDS_IN", r.fails)
	was := makers
	makers = base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
	t.Cleanup(func() { makers = was })
	r.starts()
	return r
}

// anew and starts are a start of Afloat. The process holds the lock of the one
// before, so the folder is another each time.
func (r *trial) anew() {
	r.Helper()
	if r.now != nil {
		r.now.Close()
		to := r.TempDir()
		if err := os.CopyFS(to, os.DirFS(r.dirs.Data)); err != nil {
			r.Fatal(err)
		}
		r.dirs.Data = to
	}
	r.now = openOutsiders(r.Context(), r.dirs, false, func() {}, slog.New(slog.DiscardHandler))
	r.Cleanup(r.now.Close)
}

func (r *trial) starts() (others []source.Source, note string) {
	r.Helper()
	r.anew()
	r.yt = r.now.place(&source.Known{ID: library.YouTube, Takes: func(a string) bool { return strings.Contains(a, ".example/") }}, source.Source{ID: library.YouTube, Name: "YouTube"}, "search")
	return r.now.startAll()
}

// file is a source that is given out.
func (r *trial) file(id, version, tail string, key ed25519.PrivateKey) string {
	r.Helper()
	program, err := os.ReadFile(self(r))
	if err != nil {
		r.Fatal(err)
	}
	b, _, err := outside.Make(outside.About{ID: library.Source(id), Name: "Stand-in", Version: version}, append(program, tail...), key)
	if err != nil {
		r.Fatal(err)
	}
	to := filepath.Join(r.TempDir(), "a.afloat")
	if err := os.WriteFile(to, b, 0o600); err != nil {
		r.Fatal(err)
	}
	return to
}

func (r *trial) finds(want string) {
	r.Helper()
	got, err := r.yt.Search(r.Context(), "song")
	if err != nil && err.Error() != want || err == nil && (len(got) != 1 || got[0].Title != want) {
		r.Fatalf("found %+v, %v, want %s", got, err, want)
	}
}

func there(path string) bool { _, err := os.Stat(path); return err == nil }

func TestOutsiderComesAndGoes(t *testing.T) {
	r := trialOf(t)
	r.finds(source.ErrEmpty.Error())
	a, err := r.now.Add(t.Context(), r.file("youtube", "1.0", "", r.key), false)
	if err != nil || a.ID != library.YouTube || a.Version != "1.0" || a.Next != "" {
		t.Fatal(a, err)
	}
	r.finds("one song")
	if _, err := r.now.Add(t.Context(), r.file("youtube", "1.0", "", r.key), false); !errors.Is(err, outside.ErrHere) {
		t.Error(err)
	}
	// A newer one comes with the next start.
	if a, err = r.now.Add(t.Context(), r.file("youtube", "1.1", "two", r.key), false); err != nil || a.Next != "1.1" {
		t.Fatal(a, err)
	}
	r.finds("one song")
	if _, note := r.starts(); note != "" {
		t.Error(note)
	}
	r.finds("two song")
	// One that ended meanwhile, or doesn't start just then, is still there, and
	// is started once it is asked and can.
	if err := os.WriteFile(r.fails, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, note := r.starts(); note != "" || !r.yt.On() {
		t.Error("left out:", note)
	}
	if _, err := r.yt.Search(t.Context(), "song"); err == nil {
		t.Error("who answered?")
	}
	os.Remove(r.fails)
	r.finds("two song")
	kept := r.now.shelf.Kept(library.YouTube)
	if !there(filepath.Join(kept, "mine")) {
		t.Fatal("it has no folder of its own")
	}
	if err := r.now.Remove(library.YouTube); err != nil {
		t.Fatal(err)
	}
	r.finds(source.ErrEmpty.Error())
	if there(filepath.Dir(kept)) || there(r.now.cache(library.YouTube)) || len(r.now.Added()) != 0 {
		t.Error("something of it is left")
	}
	if err := r.now.Remove(library.YouTube); err == nil {
		t.Error("removed twice")
	}
	if a, err := r.now.Add(t.Context(), r.file("youtube", "1.0", "", r.key), false); err != nil || a.Version != "1.0" {
		t.Error("it can't come again:", a, err)
	}
	r.finds("one song")
}

// A newer one that would never start isn't taken, and one that stops starting
// goes back to the one before.
func TestOutsiderThatDoesNotStart(t *testing.T) {
	r := trialOf(t)
	if _, err := r.now.Add(t.Context(), r.file("youtube", "1.0", "never starts", r.key), false); !errors.Is(err, outside.ErrMute) || len(r.now.Added()) != 0 {
		t.Fatal(err)
	}
	if _, err := r.now.Add(t.Context(), r.file("youtube", "1.0", "", r.key), false); err != nil {
		t.Fatal(err)
	}
	if a, err := r.now.Add(t.Context(), r.file("youtube", "1.1", "two", r.key), false); err != nil || a.Next != "1.1" {
		t.Fatal(a, err)
	}
	os.WriteFile(r.fails, nil, 0o600)
	r.starts()
	if a := r.now.Added(); len(a) != 1 || a[0].Version != "1.0" {
		t.Errorf("%+v", a)
	}
	os.Remove(r.fails)
	r.starts()
	r.finds("one song")
}

// The sign-in, and what is remembered of it, go with SoundCloud, and with
// nothing else.
func TestSignInGoesWithItsSource(t *testing.T) {
	r := trialOf(t)
	left := []string{r.dirs.AccountFile(), filepath.Join(filepath.Dir(r.dirs.AccountFile()), ".account.json.1.tmp"), remembered(r.dirs, library.SoundCloud)}
	put := func() {
		for _, f := range left {
			os.MkdirAll(filepath.Dir(f), 0o700)
			if err := os.WriteFile(f, []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	put()
	youtubes := "" // its cache, where SoundCloud finds a yt-dlp
	for _, id := range []string{"youtube", "soundcloud"} {
		r.now.place(&source.Known{ID: library.SoundCloud, Takes: func(a string) bool { return strings.Contains(a, ".example/") }}, source.Source{ID: library.SoundCloud, Name: "SoundCloud"}, "search")
		if _, err := r.now.Add(t.Context(), r.file(id, "1.0", "", r.key), false); err != nil {
			t.Fatal(id, err)
		}
		folders, _ := os.ReadFile(filepath.Join(r.now.shelf.Kept(library.Source(id)), "folders"))
		if n, _ := os.ReadFile(filepath.Join(r.now.shelf.Kept(library.Source(id)), "songs")); string(n) != "50000" {
			t.Errorf("%s is told that %q songs at once are taken", id, n)
		}
		if cache, lent, _ := strings.Cut(string(folders), "\n"); id == "youtube" {
			youtubes = cache
		} else if lent != youtubes || lent == "" {
			t.Errorf("SoundCloud looks for a yt-dlp in %q, YouTube has it in %q", lent, youtubes)
		}
		put()
		if err := r.now.Remove(library.Source(id)); err != nil {
			t.Fatal(id, err)
		}
		for _, f := range left {
			if there(f) != (id == "youtube") {
				t.Errorf("%s gone, %s there: %v", id, filepath.Base(f), there(f))
			}
		}
	}
}

// Somebody else's: only once the listener is sure, never as one of the two, and
// there from the next start on.
func TestStranger(t *testing.T) {
	r := trialOf(t)
	_, theirs, _ := ed25519.GenerateKey(nil)
	if _, err := r.now.Add(t.Context(), r.file("youtube", "1.0", "", theirs), true); !errors.Is(err, outside.ErrTheirs) {
		t.Error(err)
	}
	file := r.file("another", "1.0", "", theirs)
	if a, err := r.now.Add(t.Context(), file, false); !errors.Is(err, player.ErrStranger) || a.Name != "Stand-in" || len(r.now.Added()) != 0 {
		t.Fatal(a, err)
	}
	if a, err := r.now.Add(t.Context(), r.file("other", "1.0", "", theirs), true); !errors.Is(err, player.ErrStranger) || len(r.now.Added()) != 0 {
		t.Fatal("a yes that was for another: ", a, err)
	}
	if _, err := r.now.Add(t.Context(), file, true); !errors.Is(err, player.ErrStranger) {
		t.Fatal("a yes that was for the one before: ", err)
	}
	a, err := r.now.Add(t.Context(), file, true)
	if err != nil || a.Next != "1.0" || a.Version != "" {
		t.Fatal(a, err)
	}
	others, note := r.starts()
	if note != "" || len(others) != 1 || others[0].ID != "another" {
		t.Fatal(others, note)
	}
	if got, err := others[0].Search(t.Context(), "song"); err != nil || len(got) != 1 || got[0].Title != "one song" {
		t.Error(got, err)
	}
	if err := r.now.Remove("another"); err != nil {
		t.Fatal(err)
	}
	if _, err := others[0].Search(t.Context(), "song"); err == nil {
		t.Error("it still answers")
	}
	for _, no := range []string{"/nonexistent", t.TempDir(), "/dev/zero"} {
		if _, err := r.now.Add(t.Context(), no, true); err == nil {
			t.Error("taken:", no)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(r.dirs.SourcesFolder(), "*")); !slices.Equal(left, []string{filepath.Join(r.dirs.SourcesFolder(), "lock")}) {
		t.Error("left:", left)
	}
}

// With SoundCloud's program damaged one can still sign out. That is made good
// once the program is there again, before anything is asked with it.
func TestSignOutOfADamagedOne(t *testing.T) {
	r := trialOf(t)
	account := r.dirs.AccountFile()
	place := func() source.Source {
		return r.now.place(&source.Known{ID: library.SoundCloud, Takes: soundcloud.Link}, source.Source{ID: library.SoundCloud, Name: "SoundCloud", Account: &source.Account{SignIn: &source.SigningIn{Page: soundcloud.SignInPage}}}, "search", "library")
	}
	sc := place()
	os.MkdirAll(filepath.Dir(account), 0o700)
	os.WriteFile(account, []byte("{}"), 0o600)
	if _, err := r.now.Add(t.Context(), r.file("soundcloud", "1.0", "", r.key), false); err != nil {
		t.Fatal(err)
	}
	if in := sc.Account.SignIn.State(); in.ID != 7 {
		t.Fatalf("%+v", in)
	}
	os.Rename(r.now.shelf.Program(library.SoundCloud), filepath.Join(t.TempDir(), "gone")) // one that runs can't be removed on Windows
	r.anew()
	sc = place()
	if _, note := r.now.startAll(); !strings.Contains(note, "damaged") {
		t.Error(note)
	}
	if in := sc.Account.SignIn.State(); in.ID != 7 || in.Name != "Anna" {
		t.Fatalf("it isn't known who is signed in: %+v", in)
	}
	if err := sc.Account.SignIn.Out(t.Context()); !errors.Is(err, source.ErrLater) || sc.Account.SignIn.State().ID != 0 {
		t.Error(err)
	}
	r.anew()
	sc = place()
	r.now.startAll()
	if in := sc.Account.SignIn.State(); in.ID != 0 || !there(account) {
		t.Errorf("%+v", in)
	}
	if _, err := r.now.Add(t.Context(), r.file("soundcloud", "1.0", "", r.key), false); err != nil {
		t.Fatal(err)
	}
	await(t, "the file's end", func() bool { return !there(account) })
	if in := sc.Account.SignIn.State(); in.ID != 0 {
		t.Errorf("%+v", in)
	}
}

// One that answers when it is tried but not in its place isn't there, and can
// be added again.
func TestOutsiderThatFailsInItsPlace(t *testing.T) {
	r := trialOf(t)
	for range 2 {
		if _, err := r.now.Add(t.Context(), r.file("youtube", "1.0", "fails in its place", r.key), false); !errors.Is(err, outside.ErrMute) {
			t.Fatal(err)
		}
		if len(r.now.Added()) != 0 || r.yt.On() || there(r.now.shelf.Kept(library.YouTube)) {
			t.Fatal("it is there all the same")
		}
	}
	// As a newer one it goes back, also where that can't be noted: the disk is full.
	if _, err := r.now.Add(t.Context(), r.file("youtube", "1.0", "", r.key), false); err != nil {
		t.Fatal(err)
	}
	if a, err := r.now.Add(t.Context(), r.file("youtube", "1.1", "fails in its place", r.key), false); err != nil || a.Next != "1.1" {
		t.Fatal(a, err)
	}
	r.anew()
	r.yt = r.now.place(&source.Known{ID: library.YouTube, Takes: func(a string) bool { return strings.Contains(a, ".example/") }}, source.Source{ID: library.YouTube, Name: "YouTube"}, "search")
	folder := filepath.Join(r.dirs.SourcesFolder(), "youtube")
	os.Chmod(folder, 0o500)
	defer os.Chmod(folder, 0o700)
	over := make(chan bool)
	go func() { r.now.startAll(); close(over) }()
	select {
	case <-over:
	case <-time.After(30 * time.Second):
		t.Fatal("it starts without an end")
	}
	r.finds("one song")
}

// A new version isn't up in time at a busy start: it is taken again.
func TestOutsiderThatIsLateOnce(t *testing.T) {
	r := trialOf(t)
	g := r.giver()
	if _, err := r.now.Add(t.Context(), g.gives(r, "1.0", "", r.key), false); err != nil {
		t.Fatal(err)
	}
	g.gives(r, "1.1", "two", r.key)
	newer := func() {
		t.Helper()
		if a, err := r.now.Update(t.Context(), library.YouTube); err != nil || a.Next != "1.1" {
			t.Fatalf("%+v, %v", a, err)
		}
	}
	newer()
	late := r.fails + "-late"
	os.WriteFile(late, nil, 0o600)
	r.starts()
	os.Remove(late)
	newer()
	r.starts()
	r.finds("two song")
}

// Afloat ends while a new version starts: that says nothing of it.
func TestOutsiderAtTheEnd(t *testing.T) {
	r := trialOf(t)
	g := r.giver()
	if _, err := r.now.Add(t.Context(), g.gives(r, "1.0", "", r.key), false); err != nil {
		t.Fatal(err)
	}
	g.gives(r, "1.1", "two", r.key)
	if _, err := r.now.Update(t.Context(), library.YouTube); err != nil {
		t.Fatal(err)
	}
	late := r.fails + "-late"
	os.WriteFile(late, nil, 0o600)
	r.anew()
	ctx, end := context.WithCancel(r.now.ctx)
	r.now.ctx = ctx
	time.AfterFunc(300*time.Millisecond, end)
	r.now.startAll()
	os.Remove(late)
	r.starts()
	r.finds("two song")
}

// What is known of SoundCloud can't be read: it is damaged, and can be taken
// off with its sign-in, or added again.
func TestOutsiderWithoutItsNote(t *testing.T) {
	for _, how := range []string{"remove", "add"} {
		r := trialOf(t)
		place := func() source.Source {
			return r.now.place(&source.Known{ID: library.SoundCloud, Takes: soundcloud.Link}, source.Source{ID: library.SoundCloud, Name: "SoundCloud", Account: &source.Account{SignIn: &source.SigningIn{Page: soundcloud.SignInPage}}}, "search", "library")
		}
		place()
		account := r.dirs.AccountFile()
		os.MkdirAll(filepath.Dir(account), 0o700)
		os.WriteFile(account, []byte("{}"), 0o600)
		if _, err := r.now.Add(t.Context(), r.file("soundcloud", "1.0", "", r.key), false); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(r.dirs.SourcesFolder(), "soundcloud", "note.json"), []byte("{"), 0o600)
		r.anew()
		sc := place()
		r.now.startAll()
		if a := r.now.Added(); len(a) != 1 || a[0].Name != "SoundCloud" || a[0].Version != "" || sc.Account.SignIn.State().ID != 7 {
			t.Fatalf("%+v, %+v", a, sc.Account.SignIn.State())
		}
		if how == "add" {
			if _, err := r.now.Add(t.Context(), r.file("soundcloud", "1.0", "", r.key), false); err != nil || sc.Account.SignIn.State().ID != 7 || !there(account) {
				t.Error(err, sc.Account.SignIn.State())
			}
		} else if err := r.now.Remove(library.SoundCloud); err != nil || there(account) || there(remembered(r.dirs, library.SoundCloud)) || len(r.now.Added()) != 0 {
			t.Error(err)
		}
	}
}

// Where the sign-in can't be erased, SoundCloud stays to be taken off again.
func TestSignInThatCannotBeErased(t *testing.T) {
	r := trialOf(t)
	sc := r.now.place(&source.Known{ID: library.SoundCloud, Takes: soundcloud.Link}, source.Source{ID: library.SoundCloud, Name: "SoundCloud"}, "search")
	if _, err := r.now.Add(t.Context(), r.file("soundcloud", "1.0", "", r.key), false); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(r.dirs.AccountFile(), "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := r.now.Remove(library.SoundCloud); err == nil || len(r.now.Added()) != 1 || !sc.On() {
		t.Error(err, r.now.Added(), sc.On())
	}
}

// Nobody else may bear the name of one of the two, of a part of Afloat, or of
// one that is there. Taken off, it isn't there at once.
func TestStrangersName(t *testing.T) {
	r := trialOf(t)
	_, theirs, _ := ed25519.GenerateKey(nil)
	named := func(id, name string) string {
		program, _ := os.ReadFile(self(t))
		b, _, err := outside.Make(outside.About{ID: library.Source(id), Name: name, Version: "1.0"}, program, theirs)
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(t.TempDir(), "a")
		os.WriteFile(to, b, 0o600)
		return to
	}
	first := named("first", "First")
	r.now.Add(t.Context(), r.file("first", "1.0", "", theirs), false)
	if _, err := r.now.Add(t.Context(), r.file("first", "1.0", "two", theirs), true); !errors.Is(err, player.ErrStranger) {
		t.Fatal("a yes that was for another program: ", err)
	}
	r.now.Add(t.Context(), first, false)
	if _, err := r.now.Add(t.Context(), first, true); err != nil {
		t.Fatal(err)
	}
	for id, name := range map[string]string{"aaa": "YouTube", "bbb": "youtube", "ccc": "home server", "ddd": "FIRST", "eee": "first",
		"fff": "You Tube", "ggg": "You\u00adTube", "hhh": "Y\u043euTube", "iii": "You-Tube",
		"jjj": "Y0uTube", "kkk": "\uff39\uff4f\uff55\uff34\uff55\uff42\uff45", "lll": "Afloat", "mmm": "This is from Afloat's makers", "nnn": "Another source", "ooo": "F1rst"} {
		if _, err := r.now.Add(t.Context(), named(id, name), true); err == nil || errors.Is(err, player.ErrStranger) {
			t.Errorf("%s called %s was taken: %v", id, name, err)
		}
	}
	if _, err := r.now.Add(t.Context(), named("ppp", "Sunafloatet Radio"), false); !errors.Is(err, player.ErrStranger) {
		t.Error("a harmless name:", err)
	}
	others, _ := r.starts()
	if len(others) != 1 || others[0].Name != "First" || !others[0].On() {
		t.Fatalf("%+v", others)
	}
	if err := r.now.Remove("first"); err != nil || others[0].On() || !others[0].Empty() {
		t.Error(err, "it is still on")
	}
	if _, err := r.now.Add(t.Context(), first, true); !errors.Is(err, player.ErrStranger) {
		t.Error("an old yes is enough:", err)
	}
	if a, err := r.now.Add(t.Context(), first, true); err != nil || a.Next != "" || !others[0].On() {
		t.Error("it can't come back at once:", a, err)
	}
}

// A sign-in whose source is gone altogether can still be erased; without that
// adding it takes it up again.
func TestSignInWithoutItsSource(t *testing.T) {
	r := trialOf(t)
	account := r.dirs.AccountFile()
	part := filepath.Join(filepath.Dir(account), ".account.json.1.tmp")
	if r.now.Left(library.SoundCloud) || r.now.Left(library.YouTube) {
		t.Error("there is none")
	}
	os.MkdirAll(filepath.Dir(remembered(r.dirs, library.SoundCloud)), 0o700)
	for _, f := range []string{part, account, remembered(r.dirs, library.SoundCloud)} {
		os.WriteFile(f, []byte("{}"), 0o600)
	}
	if !r.now.Left(library.SoundCloud) || r.now.Left(library.YouTube) {
		t.Error("it isn't seen")
	}
	if err := r.now.Forget(library.SoundCloud); err != nil || there(part) || there(account) || there(remembered(r.dirs, library.SoundCloud)) || r.now.Left(library.SoundCloud) {
		t.Error(err, "left")
	}
}

// What the add-on didn't sign out any more an Afloat with SoundCloud built in
// does, once.
func TestSignOutIsFinished(t *testing.T) {
	dirs := trialOf(t).dirs
	note, log := remembered(dirs, library.SoundCloud), slog.New(slog.DiscardHandler)
	os.MkdirAll(filepath.Dir(note), 0o700)
	did, fails := 0, error(nil)
	out := func() error { did++; return fails }
	for _, c := range []struct {
		raw   string
		fails error
		did   int
		left  bool
	}{{"", nil, 0, false}, {`{"id":7,"name":"Anna"}`, nil, 0, true}, {"{", nil, 0, true}, {`{"id":0,"out":true}`, errors.New("full"), 1, true}, {`{"id":0,"out":true}`, nil, 1, false}} {
		os.Remove(note)
		if c.raw != "" {
			os.WriteFile(note, []byte(c.raw), 0o600)
		}
		did, fails = 0, c.fails
		if finishSignOut(dirs, out, log); did != c.did || there(note) != c.left {
			t.Errorf("%q: %d, %v", c.raw, did, there(note))
		}
	}
}

// A damaged one that is replaced by one that doesn't start in its place is still
// damaged, with its sign-in, and any that starts can take its place.
func TestDamagedReplacedByOneThatFails(t *testing.T) {
	r := trialOf(t)
	place := func() source.Source {
		return r.now.place(&source.Known{ID: library.SoundCloud, Takes: soundcloud.Link}, source.Source{ID: library.SoundCloud, Name: "SoundCloud"}, "search")
	}
	place()
	if _, err := r.now.Add(t.Context(), r.file("soundcloud", "1.0", "", r.key), false); err != nil {
		t.Fatal(err)
	}
	os.Rename(r.now.shelf.Program(library.SoundCloud), filepath.Join(t.TempDir(), "gone")) // one that runs can't be removed on Windows
	r.anew()
	sc := place()
	r.now.startAll()
	if _, err := r.now.Add(t.Context(), r.file("soundcloud", "1.9", "fails in its place", r.key), false); !errors.Is(err, outside.ErrMute) {
		t.Fatal(err)
	}
	if a := r.now.Added(); len(a) != 1 || a[0].Version != "" || a[0].Next != "" || sc.Empty() {
		t.Errorf("%+v, %v", a, sc.Empty())
	}
	if a, err := r.now.Add(t.Context(), r.file("soundcloud", "1.2", "", r.key), false); err != nil || a.Version != "1.2" {
		t.Error(a, err)
	}
	if _, err := sc.Search(t.Context(), "x"); err != nil {
		t.Error("it doesn't answer:", err)
	}
}

// A press on SoundCloud never has another one come, whatever is given out
// there, and what went wrong is said without a path.
func TestOnlyWhatWasPressed(t *testing.T) {
	r := trialOf(t)
	r.now.place(&source.Known{ID: library.SoundCloud, Takes: func(string) bool { return false }}, source.Source{ID: library.SoundCloud, Name: "SoundCloud"}, "search")
	g := r.giver()
	was := given
	given = g.site
	defer func() { given = was }()
	if _, err := r.now.Fetch(t.Context(), library.SoundCloud); err == nil || err.Error() != "nothing usable is at that address" {
		t.Error("nothing is there:", err)
	}
	g.gives(r, "1.0", "", r.key)
	list := "/" + string(library.SoundCloud) + "-" + outside.System + ".list"
	g.files[list[1:]] = g.files[string(library.YouTube)+"-"+outside.System+".list"]
	if a, err := r.now.Fetch(t.Context(), library.SoundCloud); err == nil || err.Error() != "what came from there is another source" || len(r.now.Added()) != 0 {
		t.Errorf("YouTube came: %+v, %v", a, err)
	}
	if a, err := r.now.Fetch(t.Context(), library.YouTube); err != nil || a.Version != "1.0" {
		t.Errorf("%+v, %v", a, err)
	}
	for said, err := range map[string]error{
		"the disk is full": fmt.Errorf("it can't be written down: %w", &fs.PathError{Op: "write", Path: "/a/.new-1/b", Err: syscall.ENOSPC}),
		"it can't be written down: permission denied": fmt.Errorf("it can't be written down: %w", &fs.PathError{Op: "mkdir", Path: "/a/.new-1", Err: syscall.EACCES}),
	} {
		if got := inWords(err).Error(); got != said {
			t.Errorf("%q, not %q", got, said)
		}
	}
}
