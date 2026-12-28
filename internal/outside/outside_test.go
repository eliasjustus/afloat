package outside

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"afloat/internal/paths"
	"afloat/internal/testpath"
	"afloat/library"
)

// maker gives out sources.
type maker struct{ private ed25519.PrivateKey }

func newMaker() maker { _, k, _ := ed25519.GenerateKey(nil); return maker{k} }
func (m maker) key() string {
	return base64.StdEncoding.EncodeToString(m.private.Public().(ed25519.PublicKey))
}

func (m maker) makes(t *testing.T, id, version, text string, set ...func(*About)) (file, list []byte) {
	t.Helper()
	a := About{ID: library.Source(id), Name: "Invented", Version: version}
	for _, f := range set {
		f(&a)
	}
	file, list, err := Make(a, []byte(text), m.private)
	if err != nil {
		t.Fatal(err)
	}
	return file, list
}

// fine is a try that every program passes whose text doesn't say otherwise.
func fine(_ context.Context, _ library.Source, program string) error {
	b, err := os.ReadFile(program)
	if is, _ := os.Stat(program); err == nil && !testpath.Has(is, 0o700) {
		return errors.New("it can't be started")
	}
	if strings.Contains(string(b), "broken") {
		return errors.New("broken")
	}
	return err
}

func shelf(t *testing.T, folder, ours string) *Shelf {
	t.Helper()
	s, err := Open(t.Context(), folder, ours, fine, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// again is a shelf as the next start of Afloat has it.
func (s *Shelf) again(t *testing.T) *Shelf {
	t.Helper()
	return shelf(t, copied(t, s.folder), s.ours)
}

// copied is the folder under another name: this process still holds the lock of
// the one before.
func copied(t *testing.T, folder string) string {
	t.Helper()
	to := filepath.Join(t.TempDir(), "sources")
	if err := filepath.WalkDir(folder, func(path string, e os.DirEntry, err error) error {
		rel, _ := filepath.Rel(folder, path)
		switch {
		case err != nil || rel == "lock": // which nobody else can read on Windows
			return err
		case e.IsDir():
			return os.MkdirAll(filepath.Join(to, rel), 0o700)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, _ := e.Info()
		return os.WriteFile(filepath.Join(to, rel), b, info.Mode().Perm())
	}); err != nil {
		t.Fatal(err)
	}
	return to
}

func add(t *testing.T, s *Shelf, b []byte) (Added, error) {
	got, err := s.Get(t.Context(), "", func(string) ([]byte, error) { return b, nil })
	if err != nil {
		return Added{}, err
	}
	return s.Add(t.Context(), got)
}

func runs(t *testing.T, s *Shelf, id, want string) {
	t.Helper()
	b, _ := os.ReadFile(s.Program(library.Source(id)))
	if string(b) != want {
		t.Errorf("%q runs, not %q", b, want)
	}
}

func names(folder string) (all []string) {
	filepath.WalkDir(folder, func(path string, e os.DirEntry, _ error) error {
		if rel, _ := filepath.Rel(folder, path); e != nil && !e.IsDir() && rel != "lock" {
			all = append(all, strings.TrimSuffix(filepath.ToSlash(rel), paths.Exe))
		}
		return nil
	})
	return all
}

func TestAddAndTakeOff(t *testing.T) {
	m := newMaker()
	s := shelf(t, t.TempDir(), "")
	file, _ := m.makes(t, "invented", "0.1", "one")
	a, err := add(t, s, file)
	if err != nil || a.ID != "invented" || a.Name != "Invented" || a.Version != "0.1" || a.Next != "" || a.Ours || a.OnTrial {
		t.Fatal(a, err)
	}
	runs(t, s, "invented", "one")
	os.MkdirAll(s.Kept("invented"), 0o700)
	os.WriteFile(filepath.Join(s.Kept("invented"), "x"), []byte("its own"), 0o600)
	if got := names(s.folder); !slices.Equal(got, []string{"invented/kept/x", "invented/note.json", "invented/program/0.1/afloat-invented"}) {
		t.Error(got)
	}
	if _, err := add(t, s, file); !errors.Is(err, ErrHere) {
		t.Error("twice:", err)
	}
	old, _ := m.makes(t, "invented", "0.0", "older")
	if _, err := add(t, s, old); !errors.Is(err, ErrHere) {
		t.Error("an older one:", err)
	}
	s = s.again(t)
	runs(t, s, "invented", "one")
	if err := s.Remove("invented"); err != nil {
		t.Error(err)
	}
	if got := names(s.folder); len(got) != 0 || len(s.All()) != 0 {
		t.Error(got, s.All())
	}
	if _, err := add(t, s, file); err != nil {
		t.Error("after it was taken off:", err)
	}
}

// What isn't as its maker made it, or isn't for here, leaves nothing behind.
func TestFilesThatArentTaken(t *testing.T) {
	m, other := newMaker(), newMaker()
	good, list := m.makes(t, "invented", "0.1", "one")
	theirs, _ := other.makes(t, "invented", "0.2", "two")
	sig := bytes.Fields(bytes.SplitN(good, []byte("\n"), 3)[1])[1]
	flip := func(b []byte, at int) []byte { b = slices.Clone(b); b[at] ^= 1; return b }
	signed := func(set func(*About)) []byte { // by hand: Make refuses it
		a := About{Product: product, ID: "invented", Name: "Invented", Version: "0.1", System: System, Line: 1, Size: 3, Sum: strings.Repeat("0", 64)}
		set(&a)
		about := fmt.Appendf(nil, `{"product":%q,"id":%q,"name":%q,"version":%q,"system":%q,"line":%d,"size":%d,"sum":%q,"from":%q}`, a.Product, a.ID, a.Name, a.Version, a.System, a.Line, a.Size, a.Sum, a.From)
		return slices.Concat([]byte(first+"\n"+m.key()+" "+base64.StdEncoding.EncodeToString(ed25519.Sign(m.private, signs(about)))+"\n"), about, []byte("\none"))
	}
	for name, c := range map[string]struct {
		b    []byte
		want error
	}{
		"nothing":                        {nil, ErrNot},
		"a page":                         {[]byte("<html>\n<body>\n\n"), ErrNot},
		"no end of a line":               {bytes.Repeat([]byte("x"), 1<<20), ErrNot},
		"a later form":                   {bytes.Replace(good, []byte("source 1"), []byte("source 2"), 1), ErrLine},
		"only the list":                  {list, ErrNot},
		"a changed program":              {flip(good, len(good)-1), ErrAltered},
		"cut off":                        {good[:len(good)-1], ErrAltered},
		"longer":                         {append(slices.Clone(good), 'x'), ErrAltered},
		"a changed word":                 {flip(good, bytes.Index(good, []byte("Invented"))), ErrAltered},
		"a changed signature":            {bytes.Replace(good, sig[:8], append(bytes.Clone(sig[4:8]), sig[:4]...), 1), ErrAltered},
		"another product":                {signed(func(a *About) { a.Product = "afloat" }), ErrNot},
		"another computer":               {signed(func(a *About) { a.System = "plan9-mips" }), ErrSystem},
		"a newer Afloat":                 {signed(func(a *About) { a.Line = 99 }), ErrLine},
		"a path as its version":          {signed(func(a *About) { a.Version = "../../x" }), ErrNot},
		"a path as its name":             {signed(func(a *About) { a.ID = "../x" }), ErrNot},
		"the home server":                {signed(func(a *About) { a.ID = library.Server }), ErrNot},
		"the shelf's lock":               {signed(func(a *About) { a.ID = "lock" }), ErrNot},
		"files":                          {signed(func(a *About) { a.ID = library.File }), ErrNot},
		"no encryption":                  {signed(func(a *About) { a.From = "http://a.example/x" }), ErrNot},
		"a secret address":               {signed(func(a *About) { a.From = "https://me:pw@a.example/x" }), ErrNot},
		"a name that lies over others":   {signed(func(a *About) { a.Name = "a" + strings.Repeat("\u0301", 8) }), ErrName},
		"a name that turns the sentence": {signed(func(a *About) { a.Name = "Safe.\u202eana" }), ErrName},
		"a site that turns it":           {signed(func(a *About) { a.From = "https://%E2%80%AEa.example/x" }), ErrNot},
		"a site without an end":          {signed(func(a *About) { a.From = "https://" + strings.Repeat("a.", 60) + "example/x" }), ErrNot},
		"SoundCloud": {signed(func(a *About) {
			a.ID = library.SoundCloud
			a.Sum = "7692c3ad3540bb803c020b3aee66cd8887123234ea0c6e7143c0add73ff431ed"
		}), ErrTheirs},
	} {
		s := shelf(t, t.TempDir(), other.key())
		if _, err := add(t, s, c.b); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if got, all := names(s.folder), s.All(); len(got) != 0 || len(all) != 0 {
			t.Errorf("%s: left %v, %v", name, got, all)
		}
	}
	s := shelf(t, t.TempDir(), "")
	if _, err := add(t, s, good); err != nil {
		t.Fatal(err)
	}
	if _, err := add(t, s, theirs); !errors.Is(err, ErrMaker) {
		t.Error("somebody else's:", err)
	}
	broken, _ := m.makes(t, "invented", "0.2", "broken")
	if _, err := add(t, s, broken); !errors.Is(err, ErrMute) {
		t.Error("one that doesn't start:", err)
	}
	if got := names(s.folder); len(got) != 2 {
		t.Error(got)
	}
	runs(t, s, "invented", "one")
}

// The two that Afloat knows come from its makers alone.
func TestOursAlone(t *testing.T) {
	m, other := newMaker(), newMaker()
	folder := t.TempDir()
	s := shelf(t, folder, m.key())
	mine, _ := m.makes(t, "soundcloud", "0.1", "one")
	theirs, _ := other.makes(t, "youtube", "0.1", "one")
	if a, err := add(t, s, mine); err != nil || !a.Ours {
		t.Error(a, err)
	}
	if _, err := add(t, s, theirs); !errors.Is(err, ErrTheirs) {
		t.Error(err)
	}
	// A note that was changed by hand, or an Afloat without a key.
	if got := shelf(t, copied(t, folder), other.key()).All(); len(got) != 0 {
		t.Error(got)
	}
	if got := shelf(t, copied(t, folder), "").All(); len(got) != 0 {
		t.Error(got)
	}
	if _, err := add(t, shelf(t, t.TempDir(), ""), mine); !errors.Is(err, ErrTheirs) {
		t.Error(err)
	}
}

// served is where a maker gives out its files. What is asked is noted.
func served(t *testing.T, s *Shelf) (give func(name string, b []byte), from string, asked *[]string) {
	files := map[string][]byte{}
	asked = &[]string{}
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.URL.Path+" "+r.Header.Get("Cookie")+r.Header.Get("Referer"))
		b, ok := files[strings.TrimPrefix(r.URL.Path, "/x/")]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(site.Close)
	s.client = site.Client()
	return func(name string, b []byte) { files[name] = b }, site.URL + "/x", asked
}

// A newer one is fetched while Afloat runs, runs from its next start on, and
// the one before is back if that doesn't start.
func TestUpdate(t *testing.T) {
	m := newMaker()
	s := shelf(t, t.TempDir(), "")
	give, from, asked := served(t, s)
	at := func(a *About) { a.From = from }
	gives := func(version, text string) About {
		a := About{ID: "invented", Version: version, System: System}
		file, list := m.makes(t, "invented", version, text, at)
		f, l := a.Files()
		give(f, file)
		give(l, list)
		return a
	}
	a := gives("0.1", "one")
	_, list := a.Files()
	if got, err := s.Get(t.Context(), from+"/"+list, nil); err != nil {
		t.Fatal(err)
	} else if got, err := s.Add(t.Context(), got); err != nil || got.Version != "0.1" || got.From == "" {
		t.Fatal(got, err)
	}
	if _, err := s.Update(t.Context(), "invented"); !errors.Is(err, ErrHere) || len(*asked) != 3 {
		t.Error(err, *asked)
	}
	s.Answered("invented", []byte(`{"a":1}`))
	gives("0.2", "two")
	if got, err := s.Update(t.Context(), "invented"); err != nil || got.Version != "0.1" || got.Next != "0.2" {
		t.Fatal(got, err)
	}
	runs(t, s, "invented", "one")
	client := s.client
	next := func() { s = s.again(t); s.client = client }
	next()
	runs(t, s, "invented", "two")
	if a, _ := s.Here("invented"); !a.OnTrial || a.Next != "" {
		t.Errorf("%+v", a)
	}
	// It is killed before it answered, and another one comes: the last that
	// answered stays the one to go back to.
	gives("0.3", "three")
	if _, err := s.Update(t.Context(), "invented"); err != nil {
		t.Fatal(err)
	}
	next()
	runs(t, s, "invented", "three")
	if !s.Failed("invented", false) {
		t.Error("it doesn't go back")
	}
	runs(t, s, "invented", "one")
	if s.Failed("invented", false) {
		t.Error("it goes back further than there is")
	}
	next()
	runs(t, s, "invented", "one")
	if got := names(s.path("invented", "program")); !slices.Equal(got, []string{"0.1/afloat-invented"}) {
		t.Error(got)
	}
	if _, err := s.Update(t.Context(), "invented"); !errors.Is(err, ErrPassed) {
		t.Error("what didn't start is fetched again:", err)
	}
	gives("0.2", "two")
	if _, err := s.Update(t.Context(), "invented"); !errors.Is(err, ErrOld) {
		t.Error("an older one than there was:", err)
	}
	gives("0.4", "four")
	if _, err := s.Update(t.Context(), "invented"); err != nil {
		t.Fatal(err)
	}
	next()
	s.Answered("invented", nil)
	if s.Failed("invented", false) {
		t.Error("back from one that has answered")
	}
	runs(t, s, "invented", "four")
	// One that was only late comes again, once.
	gives("0.5", "five")
	for _, want := range []error{nil, ErrPassed} {
		if _, err := s.Update(t.Context(), "invented"); err != nil {
			t.Fatal(err)
		}
		next()
		runs(t, s, "invented", "five")
		if !s.Failed("invented", true) {
			t.Error("it doesn't go back")
		}
		next()
		runs(t, s, "invented", "four")
		if want != nil {
			if _, err := s.Update(t.Context(), "invented"); !errors.Is(err, want) {
				t.Error("it was late twice:", err)
			}
		}
	}
}

func TestUpdatesThatArentTaken(t *testing.T) {
	m, other := newMaker(), newMaker()
	s := shelf(t, t.TempDir(), "")
	give, from, _ := served(t, s)
	at := func(a *About) { a.From = from }
	file, _ := m.makes(t, "invented", "0.5", "five", at)
	if _, err := add(t, s, file); err != nil {
		t.Fatal(err)
	}
	fileName := func(v string) string { f, _ := About{ID: "invented", Version: v, System: System}.Files(); return f }
	_, listName := About{ID: "invented", System: System}.Files()
	older, olderList := m.makes(t, "invented", "0.4", "four", at)
	next, nextList := m.makes(t, "invented", "0.6", "six", at)
	fake, fakeList := other.makes(t, "invented", "0.6", "six", at)
	second, secondList := m.makes(t, "another", "0.6", "six", at)
	again, _ := m.makes(t, "invented", "0.6", "another six", at)
	for name, c := range map[string]struct {
		list, file []byte
		version    string
		want       error
	}{
		"older":                 {olderList, older, "0.4", ErrHere},
		"somebody else's":       {fakeList, fake, "0.6", ErrMaker},
		"another source's":      {secondList, second, "0.6", ErrMaker},
		"a list that lies":      {nextList, again, "0.6", ErrAltered},
		"a file that isn't one": {nextList, []byte("<html>"), "0.6", ErrNot},
		"changed":               {nextList, append(slices.Clone(next[:len(next)-1]), 'y'), "0.6", ErrAltered},
	} {
		give(listName, c.list)
		give(fileName(c.version), c.file)
		if _, err := s.Update(t.Context(), "invented"); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if a, _ := s.Here("invented"); a.Next != "" || a.Version != "0.5" {
			t.Errorf("%s: %+v", name, a)
		}
	}
	give(listName, nil)
	if _, err := s.Update(t.Context(), "invented"); err == nil {
		t.Error("nothing is an answer")
	}
	give(listName, bytes.Repeat([]byte("x"), 1<<20))
	if _, err := s.Update(t.Context(), "invented"); err == nil {
		t.Error("too much is an answer")
	}
	give(listName, nextList)
	give(fileName("0.6"), next)
	if a, err := s.Update(t.Context(), "invented"); err != nil || a.Next != "0.6" {
		t.Error(a, err)
	}
}

// Stopped at any moment, a source is there as before or as it was to be, and
// nothing else is left at the next start.
func TestStoppedAnywhere(t *testing.T) {
	m := newMaker()
	one, _ := m.makes(t, "invented", "0.1", "one")
	two, _ := m.makes(t, "invented", "0.2", "two")
	base := t.TempDir()
	// What each change does on the disk, cut after every step.
	put := func(folder, name, text string) {
		os.MkdirAll(filepath.Dir(filepath.Join(folder, name)), 0o700)
		os.WriteFile(filepath.Join(folder, name), []byte(text), 0o700)
	}
	// while it is added
	for name, left := range map[string][]string{
		"written":      {".new-1/afloat-invented"},
		"half written": {".new-1/.afloat-invented.1.tmp"},
		"named":        {"invented/program/0.1/afloat-invented"},
		"noted half":   {"invented/program/0.1/afloat-invented", "invented/.note.json.1.tmp"},
	} {
		folder := filepath.Join(base, "add "+name)
		for _, f := range left {
			put(folder, f, "one")
		}
		s := shelf(t, folder, "")
		if got := names(folder); len(got) != 0 || len(s.All()) != 0 {
			t.Errorf("%s: %v", name, got)
		}
		if _, err := add(t, s, one); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// while a newer one comes
	for name, left := range map[string]string{"written": ".new-1/afloat-invented", "named": "invented/program/0.2/afloat-invented", "half named": "invented/program/0.2/x"} {
		folder := filepath.Join(base, "next "+name)
		s := shelf(t, folder, "")
		add(t, s, one)
		put(folder, left, "tw")
		s = s.again(t)
		runs(t, s, "invented", "one")
		if got := names(s.folder); len(got) != 2 {
			t.Errorf("%s: %v", name, got)
		}
		if _, err := add(t, s, two); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// while it is taken off
	s := shelf(t, filepath.Join(base, "off"), "")
	add(t, s, one)
	os.MkdirAll(filepath.Join(s.folder, ".gone-1"), 0o700)
	os.Rename(s.path("invented"), filepath.Join(s.folder, ".gone-1", "it"))
	if s = s.again(t); len(names(s.folder)) != 0 || len(s.All()) != 0 {
		t.Error(names(s.folder))
	}
}

// A program that is damaged, or a note that can't be read, costs nothing that
// the source kept.
func TestDamaged(t *testing.T) {
	m := newMaker()
	s := shelf(t, t.TempDir(), m.key())
	one, _ := m.makes(t, "soundcloud", "0.1", "one")
	two, _ := m.makes(t, "soundcloud", "0.2", "two")
	add(t, s, one)
	s.Answered("soundcloud", nil)
	kept := filepath.Join(s.Kept("soundcloud"), "x")
	os.MkdirAll(filepath.Dir(kept), 0o700)
	os.WriteFile(kept, []byte("its own"), 0o600)
	add(t, s, two)
	s = s.again(t)
	s.Answered("soundcloud", nil)
	runs(t, s, "soundcloud", "two")
	os.WriteFile(s.Program("soundcloud"), []byte("tw"), 0o700)
	s = s.again(t)
	runs(t, s, "soundcloud", "one")
	os.WriteFile(s.Program("soundcloud"), []byte("on"), 0o700)
	s = s.again(t)
	if a, ok := s.Here("soundcloud"); !ok || a.Version != "" || s.Program("soundcloud") != "" {
		t.Error(a, ok)
	}
	if a, err := add(t, s, two); err != nil || a.Version != "0.2" {
		t.Error("it can't be repaired:", a, err)
	}
	os.WriteFile(s.path("soundcloud", "note.json"), []byte("{"), 0o600)
	s = s.again(t)
	if a, ok := s.Here("soundcloud"); !ok || a.Version != "" { // so that it can be taken off
		t.Error(a, ok)
	}
	if _, err := add(t, s, two); err != nil {
		t.Error("it can't be repaired:", err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.Kept("soundcloud"), "x")); string(b) != "its own" {
		t.Errorf("%q", b)
	}
}

// Another Afloat looks after them: they run, but nothing changes.
func TestSecondOne(t *testing.T) {
	m := newMaker()
	s := shelf(t, t.TempDir(), "")
	one, _ := m.makes(t, "invented", "0.1", "one")
	two, _ := m.makes(t, "invented", "0.2", "two")
	add(t, s, one)
	os.MkdirAll(filepath.Join(s.folder, ".new-1"), 0o700) // of the first, just now
	o, err := Open(t.Context(), s.folder, "", fine, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	runs(t, o, "invented", "one")
	if _, err := add(t, o, two); !errors.Is(err, ErrBusy) {
		t.Error(err)
	}
	if err := o.Remove("invented"); !errors.Is(err, ErrBusy) {
		t.Error(err)
	}
	o.Answered("invented", []byte("{}"))
	o.Failed("invented", false)
	if _, err := os.Stat(filepath.Join(s.folder, ".new-1")); err != nil {
		t.Error(err)
	}
	runs(t, s, "invented", "one")
}

func TestVersions(t *testing.T) {
	for _, c := range []struct {
		a, b  string
		newer bool
	}{{"0.2", "0.1", true}, {"0.10", "0.9", true}, {"1.0", "0.99", true}, {"0.1", "0.1", false}, {"0.1.1", "0.1", true}, {"0.1.0", "0.1", false}, {"x", "0.1", false}} {
		if newer(c.a, c.b) != c.newer {
			t.Error(c)
		}
	}
}

// It is packed for another kind of computer, too.
func TestPackedForAnotherComputer(t *testing.T) {
	m := newMaker()
	file, list, err := Make(About{ID: "invented", Name: "Invented", Version: "1.0", System: "plan9-mips"}, []byte("one"), m.private)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range [][]byte{file, list} {
		if _, err := open(b); !errors.Is(err, ErrSystem) {
			t.Error(err)
		}
	}
}

// A program that broke on the disk is given again by an update, the same one
// or a newer.
func TestUpdateOfADamagedOne(t *testing.T) {
	for _, given := range []string{"0.5", "0.6"} {
		m := newMaker()
		s := shelf(t, t.TempDir(), "")
		give, from, _ := served(t, s)
		at := func(a *About) { a.From = from }
		file, _ := m.makes(t, "invented", "0.5", "five", at)
		if _, err := add(t, s, file); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(s.Program("invented"), []byte("x"), 0o700); err != nil {
			t.Fatal(err)
		}
		client := s.client
		s = s.again(t)
		s.client = client
		if a, ok := s.Here("invented"); !ok || a.Version != "" {
			t.Fatal(a, ok)
		}
		about := About{ID: "invented", Version: given, System: System}
		name, listName := about.Files()
		file, list := m.makes(t, "invented", given, "again", at)
		give(name, file)
		give(listName, list)
		if a, err := s.Update(t.Context(), "invented"); err != nil || a.Version != given || a.Next != "" {
			t.Error(given, a, err)
		}
		runs(t, s, "invented", "again")
	}
}

// A program that lost its right to run gets it back.
func TestProgramThatMayNotRun(t *testing.T) {
	s := shelf(t, t.TempDir(), "")
	file, _ := newMaker().makes(t, "invented", "0.5", "five")
	if _, err := add(t, s, file); err != nil {
		t.Fatal(err)
	}
	os.Chmod(s.Program("invented"), 0o600)
	s = s.again(t)
	runs(t, s, "invented", "five")
	if is, err := os.Stat(s.Program("invented")); err != nil || !testpath.Has(is, 0o700) {
		t.Error(is.Mode(), err)
	}
}

// What is known of it can't be read, or is gone: it is there as a damaged one,
// and can be taken off.
func TestDamagedNote(t *testing.T) {
	for _, note := range []string{"", "{", "{}"} {
		s := shelf(t, t.TempDir(), "")
		file, _ := newMaker().makes(t, "invented", "0.5", "five")
		if _, err := add(t, s, file); err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(s.Kept("invented"), 0o700)
		os.Remove(s.path("invented", "note.json"))
		if note != "" {
			os.WriteFile(s.path("invented", "note.json"), []byte(note), 0o600)
		}
		s = s.again(t)
		if a, ok := s.Here("invented"); !ok || a.Version != "" || s.Program("invented") != "" {
			t.Errorf("%q: %+v, %v", note, a, ok)
		}
		if err := s.Remove("invented"); err != nil || len(names(s.folder)) != 0 {
			t.Errorf("%q: %v", note, err)
		}
	}
}

// Somebody else's keeps the name it was added with.
func TestNameStaysThroughAnUpdate(t *testing.T) {
	m, s := newMaker(), shelf(t, t.TempDir(), "")
	for _, v := range []string{"0.1", "0.2"} {
		file, _ := m.makes(t, "invented", v, "one", func(a *About) { a.Name = "Name " + strings.ReplaceAll(v, ".", " ") })
		if a, err := add(t, s, file); err != nil || a.Name != "Name 0 1" {
			t.Error(a, err)
		}
	}
}

// It is asked for a newer one once a day, sooner where nobody answered, and
// what was called off doesn't count.
func TestDue(t *testing.T) {
	m := newMaker()
	s := shelf(t, t.TempDir(), "")
	give, from, _ := served(t, s)
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	file, list := m.makes(t, "invented", "0.1", "one", func(a *About) { a.From = from })
	f, l := About{ID: "invented", Version: "0.1", System: System}.Files()
	give(f, file)
	if got, err := s.Get(t.Context(), from+"/"+f, nil); err != nil {
		t.Fatal(err)
	} else if _, err := s.Add(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	is := func(want time.Duration, what string) {
		t.Helper()
		if in, ok := s.Due("invented"); !ok || in != want && (want > 0 || in > 0) {
			t.Errorf("%s: %v %v, not %v", what, in, ok, want)
		}
	}
	is(0, "never asked")
	off, stop := context.WithCancel(t.Context())
	stop()
	s.Update(off, "invented")
	is(0, "called off")
	s.Update(t.Context(), "invented") // there is no list
	is(6*time.Hour, "nobody answered")
	give(l, list)
	s.Update(t.Context(), "invented")
	is(24*time.Hour, "answered")
	now = now.Add(23 * time.Hour)
	is(time.Hour, "a day isn't over")
	now = now.Add(-240 * time.Hour)
	is(0, "the clock was wrong")
	if _, ok := s.Due("another"); ok {
		t.Error("one that isn't here")
	}
	mute, _ := m.makes(t, "mute", "0.1", "one")
	if got, err := s.Get(t.Context(), "a", func(string) ([]byte, error) { return mute, nil }); err != nil {
		t.Fatal(err)
	} else if _, err := s.Add(t.Context(), got); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Due("mute"); ok {
		t.Error("one that doesn't say whom to ask")
	}
}

// A list may say that newer ones will be somewhere else. What it is of still
// lies beside it: nobody was told of that other place yet.
func TestMoves(t *testing.T) {
	m := newMaker()
	s := shelf(t, t.TempDir(), "")
	give, from, asked := served(t, s)
	to := func(version, from string) {
		file, list := m.makes(t, "invented", version, "in "+version, func(a *About) { a.From = from })
		f, l := About{ID: "invented", Version: version, System: System}.Files()
		give(f, file)
		give(l, list)
	}
	to("0.1", from)
	_, l := About{ID: "invented", System: System}.Files()
	got, err := s.Get(t.Context(), from+"/"+l, nil)
	if err == nil {
		_, err = s.Add(t.Context(), got)
	}
	if err != nil {
		t.Fatal(err)
	}
	to("0.2", "https://elsewhere.example/x")
	n := len(*asked)
	if a, err := s.Update(t.Context(), "invented"); err != nil || a.Next != "0.2" || a.From != "elsewhere.example" || len(*asked) != n+2 {
		t.Errorf("%+v, %v, asked %v", a, err, (*asked)[n:])
	}
}
