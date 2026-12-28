package lyrics

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func shelf(t *testing.T) *Shelf {
	dir := t.TempDir()
	return &Shelf{Own: dir + "/own", Found: dir + "/found", Write: func(f string, data []byte) error {
		os.MkdirAll(filepath.Dir(f), 0o700)
		return os.WriteFile(f, data, 0o600)
	}}
}

func TestShelf(t *testing.T) {
	s := shelf(t)
	if _, ok := s.Get("a:1"); ok {
		t.Error("an empty shelf has something")
	}
	s.Keep("a:1", Found{Kind: Plain, Text: "Hello"})
	if f, ok := s.Get("b:2", "a:1"); !ok || f != (Found{Kind: Plain, Text: "Hello"}) {
		t.Errorf("kept: %v %v", f, ok)
	}
	s.Keep("a:3", Found{})
	if f, ok := s.Get("a:3"); !ok || f.Kind != None {
		t.Error("it isn't known that there are none")
	}
	expired := fmt.Sprintf(`{"kind":0,"when":%q,"way":%d}`, time.Now().Add(-15*24*time.Hour).Format(time.RFC3339), way)
	if err := s.Write(file(s.Found, "a:3", ".json"), []byte(expired)); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("a:3"); ok {
		t.Error("it is never asked again")
	}

	dir := t.TempDir()
	put := func(name, text string) string {
		os.WriteFile(dir+"/"+name, []byte(text), 0o600)
		return dir + "/" + name
	}
	const stamp = "[00:01.00]"
	full := stamp + strings.Repeat("a", mostText-len(stamp))
	if _, err := s.Take("a:1", put("full", full)); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"none": "Hello", "bad": "[00:01.00]\xff\x00", "much": full + "a"} {
		if _, err := s.Take("a:1", put(name, text)); err != ErrNotTimed {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.Take("a:1", dir); err != ErrNotTimed {
		t.Errorf("a folder: %v", err)
	}
	if _, err := s.Take("a:1", put("good", "[00:01.00]Mine")); err != nil {
		t.Fatal(err)
	}
	s.Keep("a:1", Found{Kind: Timed, Text: "[00:01.00]Theirs"})
	if f, _ := s.Get("a:1"); f.Text != "[00:01.00]Mine" || !f.Own {
		t.Errorf("one's own words don't go first: %q", f.Text)
	}
	for _, broken := range []string{"", "{", `{"kind":9}`} {
		s.Write(file(s.Found, "a:4", ".json"), []byte(broken))
		if _, ok := s.Get("a:4"); ok {
			t.Errorf("%q is taken", broken)
		}
	}
	var none *Shelf
	if _, ok := none.Get("a:1"); ok || none.Keep("a:1", Found{}) != nil {
		t.Error("no shelf has something")
	}
}

func TestShelfStaysSmall(t *testing.T) {
	s := shelf(t)
	for i := range mostKept + 10 {
		s.Keep(fmt.Sprint(i), Found{})
	}
	s.Tidy()
	if all, _ := filepath.Glob(s.Found + "/*"); len(all) != mostKept*3/4 {
		t.Errorf("%d are kept", len(all))
	}
}

// What an older way of looking didn't find is asked for once more; what it
// found stays.
func TestOlderMissesAreAskedAgain(t *testing.T) {
	s := &Shelf{Own: t.TempDir(), Found: t.TempDir(), Write: func(file string, data []byte) error { return os.WriteFile(file, data, 0o600) }}
	for song, raw := range map[string]string{"miss": `{"kind":0,"when":"` + time.Now().Format(time.RFC3339) + `"}`, "hit": `{"kind":2,"text":"words","when":"2020-01-01T00:00:00Z"}`} {
		os.WriteFile(file(s.Found, song, ".json"), []byte(raw), 0o600)
	}
	if _, ok := s.Get("miss"); ok {
		t.Error("an older miss counts")
	}
	if f, ok := s.Get("hit"); !ok || f.Text != "words" {
		t.Errorf("an older find is gone: %+v", f)
	}
	s.Keep("miss", Found{})
	if f, ok := s.Get("miss"); !ok || f.Kind != None {
		t.Error("a miss is asked for each time")
	}
}

// Words come from other programs, which write files in their own ways.
func TestWordsOfOtherPrograms(t *testing.T) {
	wide := func(low, high int) string {
		b := []byte{0, 0}
		b[low], b[high] = 0xff, 0xfe
		for _, c := range "[00:01.00]Schön\r\n" {
			two := []byte{0, 0}
			two[low], two[high] = byte(c), byte(c>>8)
			b = append(b, two...)
		}
		return string(b)
	}
	s, dir := shelf(t), t.TempDir()
	for name, text := range map[string]string{"UTF-8": "[00:01.00]Schön", "UTF-8 with a mark": "\ufeff[00:01.00]Schön",
		"UTF-16": wide(0, 1), "UTF-16, the other way": wide(1, 0), "Windows": "[00:01.00]Sch\xf6n"} {
		os.WriteFile(dir+"/words.lrc", []byte(text), 0o600)
		s.Take("a:1", dir+"/words.lrc")
		f, _ := s.Get("a:1")
		if l := Lines(f.Text); len(l) != 1 || l[0] != (Line{time.Second, "Schön"}) {
			t.Errorf("%s: %v", name, l)
		}
		s = shelf(t)
	}
	os.WriteFile(dir+"/words.lrc", []byte("[ti:x]\n[00:01.00]\xcf\xf0\xe8\xe2\xe5\xf2"), 0o600) // Привет, as Windows once wrote it
	if _, err := s.Take("a:1", dir+"/words.lrc"); err != ErrWriting {
		t.Errorf("letters that can't be read: %v", err)
	}
}

// What was kept as words with times and has none is looked for again.
func TestKeptWithoutTimes(t *testing.T) {
	s := shelf(t)
	s.Keep("a:1", Found{Kind: Timed, Text: "[ar:One]\nla la"})
	if f, ok := s.Get("a:1"); ok {
		t.Errorf("%+v", f)
	}
}
