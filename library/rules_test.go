package library

import "testing"

func titlesOf(es []Entry) string {
	s := ""
	for _, e := range es {
		s += string(e.Key)
	}
	return s
}

// TestJumpKeepsPlayedEntries: Enter on a row jumps there; the tracks in
// between stay in the queue as played.
func TestJumpKeepsPlayedEntries(t *testing.T) {
	q := queue(5, RepeatOff)
	q.budget = 3
	if !q.Jump(3) || q.Pos() != 3 || q.Len() != 5 || q.budget != -1 {
		t.Fatalf("pos %d len %d budget %d", q.Pos(), q.Len(), q.budget)
	}
	if titlesOf(q.Upcoming()) != "e" {
		t.Fatalf("upcoming %q", titlesOf(q.Upcoming()))
	}
	if q.Jump(5) || q.Jump(-1) || q.Pos() != 3 {
		t.Fatal("jump outside the queue moved")
	}
}

// TestRemoveNotCurrent: Remove deletes the selected played or upcoming track; the
// current one can't be removed, and removing a played one keeps the current
// entry current. Each copy of a track queued twice is removed on its own.
func TestRemoveNotCurrent(t *testing.T) {
	q := NewQueue()
	q.Append(Key("a"), Key("x"), Key("b"), Key("x"))
	q.Jump(1)
	if q.Remove(1) || q.Remove(4) || q.Remove(-1) {
		t.Fatal("removed the current or a missing entry")
	}
	second := q.Entries()[3].ID
	if !q.Remove(3) || titlesOf(q.Entries()) != "axb" {
		t.Fatalf("after remove: %q", titlesOf(q.Entries()))
	}
	if c, _ := q.Current(); c.Key != "x" || c.ID == second {
		t.Fatal("removed the wrong copy")
	}
	cur, _ := q.Current()
	if !q.Remove(0) || titlesOf(q.Entries()) != "xb" || q.Pos() != 0 {
		t.Fatalf("after removing a played entry: %q pos %d", titlesOf(q.Entries()), q.Pos())
	}
	if c, _ := q.Current(); c.ID != cur.ID {
		t.Fatal("the current entry changed")
	}
}

// TestShuffle: on reorders the upcoming tracks once; off restores their
// original order; tracks added while shuffled go last in both orders.
func TestShuffle(t *testing.T) {
	q := queue(6, RepeatOff) // a b c d e f
	q.Jump(1)
	reverse := func(n int, swap func(i, j int)) {
		for i := 0; i < n/2; i++ {
			swap(i, n-1-i)
		}
	}
	q.setShuffle(true, reverse)
	if titlesOf(q.Entries()) != "abfedc" || !q.Shuffled() {
		t.Fatalf("shuffled %q", titlesOf(q.Entries()))
	}
	q.Append(Key("g"))
	if titlesOf(q.Entries()) != "abfedcg" {
		t.Fatalf("appended while shuffled: %q", titlesOf(q.Entries()))
	}
	q.Next()    // to f
	q.Remove(4) // d
	q.setShuffle(false, reverse)
	if titlesOf(q.Entries()) != "abfceg" || q.Pos() != 2 {
		t.Fatalf("unshuffled %q pos %d", titlesOf(q.Entries()), q.Pos())
	}
	v := q.Version()
	q.SetShuffle(false)
	if q.Version() != v {
		t.Fatal("no change bumped the version")
	}
}

func TestSaveRestore(t *testing.T) {
	q := queue(6, RepeatOne)
	q.Append("a") // the same song twice
	q.Jump(1)
	q.setShuffle(true, func(n int, swap func(i, j int)) { // the upcoming ones reversed
		for i := 0; i < n/2; i++ {
			swap(i, n-1-i)
		}
	})
	r, ok := Restore(q.Save())
	if !ok || r.Pos() != 1 || !r.Shuffled() || titlesOf(r.Entries()) != "abafedc" || r.Repeat != RepeatOne || r.Autoplay {
		t.Fatalf("ok %v pos %d %q", ok, r.Pos(), titlesOf(r.Entries()))
	}
	r.SetShuffle(false)
	if titlesOf(r.Entries()) != "abcdefa" || r.Pos() != 1 {
		t.Fatalf("original order %q pos %d", titlesOf(r.Entries()), r.Pos())
	}
	empty := NewQueue()
	empty.SetShuffle(true)
	if e, ok := Restore(empty.Save()); !ok || e.Len() != 0 || e.Pos() != -1 || !e.Shuffled() || !e.Autoplay {
		t.Fatal("an empty queue lost its settings")
	}
	for name, s := range map[string]Saved{
		"past the end": {Songs: []Key{"a"}, Pos: 1}, "before the start": {Songs: []Key{"a"}, Pos: -1}, "nowhere": {Pos: 0},
		"not an order":        {Songs: []Key{"a", "b"}, Shuffled: true, Original: []int{0, 0}},
		"too short":           {Songs: []Key{"a", "b"}, Shuffled: true, Original: []int{0}},
		"an order of nothing": {Songs: []Key{"a"}, Original: []int{0}}, "repeat": {Pos: -1, Repeat: 7},
	} {
		if q, ok := Restore(s); ok || q.Len() != 0 {
			t.Errorf("%s: restored", name)
		}
	}
}

func TestAlike(t *testing.T) {
	for _, c := range []struct {
		a, b, by string
		want     float64
	}{
		{"Blue Evening (Official Video)", "BLUE evening", "x", 1}, {"Blue Evening", "Evening", "x", .5}, {"Someone - Blue", "Blue", "Someone", 1},
		{"Blue", "Red", "x", 0}, {"Official Video", "Official Video", "x", 0}, {"", "Blue", "x", 0},
	} {
		if got := Alike(Place{Title: c.a}, Place{Title: c.b, Artist: c.by}); got != c.want {
			t.Errorf("%q in %q: %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestOtherVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"Blue", "Blue (Official Video)", false}, {"Blue", "Someone - Blue [Remastered 2009]", false}, {"Blue", "Blue (Instrumental)", true},
		{"Blue", "Blue KARAOKE", true}, {"Blue (Remix)", "Blue remix", false}, {"Blue", "Blue (Original Mix)", false}, {"Blue", "Blue (Red Mix)", true}, {"Blue (Remix)", "Blue", true}, {"Blue (slowed)", "Blue slowed + reverb", false},
		{"Blue", "Blue Live at the Mill", true}, {"Blue", "Blue (Acústico)", true}, {"Blue (Live)", "Blue (Instrumental)", true}, {"Blue", "Blue 1 Hour", true},
		{"Blue", "Blue (Off Vocal)", true}, {"Blue", "Blue (off-vocal ver.)", true}, {"Blue", "Blue [インストゥルメンタル]", true}, {"Blue", "Blue （オフボーカル）", true}, {"Blue", "Blue伴奏", true}, {"Blue", "Blue (Inst.)", true},
		{"Blue", "Blue (No Vocals)", true}, {"Blue", "Blue (Japanese Ver.)", true}, {"Blue", "Blue (Español)", true}, {"Blue", "Blue (Drumless)", true}, {"Blue", "Blue (No Drums)", true}, {"Blue", "Blue (TV Size)", true}, {"Blue", "Blue (Short Ver.)", true},
		{"Blue", "Blue (8-Bit)", true}, {"Blue", "Blue (Lo-Fi)", true}, {"Blue", "Blue (Spedup)", true}, {"Blue", "Blue (A Capella)", true}, {"Blue", "Blue (Stripped)", true}, {"Blue", "Blue (Male Version)", true}, {"Blue", "Blue 歌ってみた", true}, {"Blue", "Blue (커버)", true},
		{"Blue", "Blue (Album Version)", false}, {"Blue", "Blue (Original Version)", false}, {"Blue", "Blue (Radio Edit)", false}, {"Blue (Japanese Version)", "Blue - Japanese ver.", false}, {"Blue", "Blue (Explicit)", false}, {"Blue (Sped Up)", "Blue sped-up", false},
	} {
		a, b := Place{Title: c.a}, Place{Title: c.b}
		if OtherVersion(a, b) != c.want || OtherVersion(b, a) != c.want {
			t.Errorf("%q and %q: want %v", c.a, c.b, c.want)
		}
	}
	for _, who := range []string{"Nyssa Beats", "The Velvet Strings", "Radio Quillfen"} { // a name tells no version
		if a, b := (Place{Title: "Blue", Artist: who}), (Place{Title: who + " - Blue", Artist: "some channel"}); OtherVersion(a, b) || OtherVersion(b, a) {
			t.Errorf("%q names a version", who)
		}
	}
	if !OtherVersion(Place{Title: "Blue", Artist: "Beats"}, Place{Title: "Blue beats instrumental", Artist: "x"}) {
		t.Error("a name hides a version")
	}
}
