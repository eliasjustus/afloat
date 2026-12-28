package files

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWhatNamesSay(t *testing.T) {
	for name, want := range map[string]string{
		"Lantern.mp3": "Lantern||", "Ana - Lantern [123456789].opus": "Lantern|Ana|123456789", "01 - Lantern.mp3": "01 - Lantern||",
		"Ana - Lantern - Live.mp3": "Lantern - Live|Ana|", "[1234567].mp3": "[1234567]||1234567", "Lantern [2024].mp3": "Lantern [2024]||", "- x.mp3": "- x||",
	} {
		title, artist := named("/a/" + name)
		if got := title + "|" + artist + "|" + Number("/a/"+name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

func TestNewestFirst(t *testing.T) {
	dir := t.TempDir()
	for i, name := range []string{"b.mp3", "in/c.mp3", "a.mp3"} {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, nil, 0o600)
		at := time.Now().Add(time.Duration(i-10) * time.Hour)
		os.Chtimes(p, at, at)
	}
	known := map[string]string{} // so none of them needs reading
	for _, name := range []string{"b.mp3", "in/c.mp3", "a.mp3"} {
		p := filepath.Join(dir, name)
		known[p] = stamp(p)
	}
	got, err := Newest(t.Context(), dir, known)
	var names []string
	for _, p := range got {
		names = append(names, p.Title)
	}
	if err != nil || strings.Join(names, "") != "acb" {
		t.Errorf("%v %v", names, err)
	}
	if _, err := Newest(t.Context(), dir+"/none", nil); !errors.Is(err, ErrAway) || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no folder: %v", err)
	}
}

func TestFolderThatIsAway(t *testing.T) {
	dir := t.TempDir()
	if _, err := Newest(t.Context(), dir, nil); !errors.Is(err, ErrNone) {
		t.Errorf("empty: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "a"), nil, 0o600)
	for _, away := range []string{filepath.Join(dir, "none"), filepath.Join(dir, "a")} {
		if _, err := Newest(t.Context(), away, nil); !errors.Is(err, ErrAway) {
			t.Errorf("%s: %v", away, err)
		}
	}
}

// More songs than are taken: it is said how many there are.
func TestSongsBeyondTheMostAreTold(t *testing.T) {
	dir := t.TempDir()
	for i := range Most + 50 {
		os.WriteFile(filepath.Join(dir, strconv.Itoa(i)+".mp3"), nil, 0o600)
	}
	was := patience
	patience = 0
	defer func() { patience = was }()
	var some *Some
	if got, err := Newest(t.Context(), dir, nil); !errors.As(err, &some) || len(got) != Most || some.Of != Most+50 {
		t.Errorf("%d songs, %v, %+v", len(got), err, some)
	}
}
