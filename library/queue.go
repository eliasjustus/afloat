package library

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"time"
)

// Entry is a song in the queue, by the place it was chosen at. Each entry has
// its own ID, so the same song can be queued twice.
type Entry struct {
	ID  uint64
	Key Key
	Why Why
}

// Why says why a song is in the queue.
type Why int

const (
	Chosen  Why = iota // one of the list that was started, or the single song
	Added              // put ahead of the others by the listener, and not played yet; the current one can be that while nothing plays
	Passed             // that, once it was its turn
	Similar            // it came by itself
)

// Origin is what the queue was started with.
type Origin struct {
	ID   string `json:"id,omitempty"`   // of a list
	Name string `json:"name,omitempty"` // for the listener
	One  bool   `json:"one,omitempty"`  // a single song, no list
}

// same says that both are one list.
func (o Origin) same(p Origin) bool {
	return !o.One && !p.One && (o.ID != "" || o.Name != "") && o.ID == p.ID && (o.ID != "" || o.Name == p.Name)
}

// Away is the list the listener left before its end, as it was then.
type Away struct {
	Origin
	Songs    []Key         `json:"songs"`
	Pos      int           `json:"pos"`
	Offset   time.Duration `json:"offset"`
	Original []int         `json:"original,omitempty"` // as in Saved, where it was shuffled
}

// Repeat is the queue's repeat mode.
type Repeat int

const (
	RepeatOff Repeat = iota
	RepeatAll
	RepeatOne
)

var repeats = []string{"off", "all", "one"}

func (r Repeat) String() string { return repeats[r] }

// MarshalText and UnmarshalText use the words a listener would.
func (r Repeat) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

func (r *Repeat) UnmarshalText(word []byte) error {
	i := slices.Index(repeats, string(word))
	if i < 0 {
		return fmt.Errorf("repeat %q, want off, all or one", word)
	}
	*r = Repeat(i)
	return nil
}

// Outcome is what the player does after a queue decision.
type Outcome int

const (
	// Play the current entry from its start.
	Play Outcome = iota
	// EndOfQueue: stop; the position stays at the last track.
	EndOfQueue
	// NothingPlayable: stop after the failure budget ran out or a failure
	// found no next track.
	NothingPlayable
	// Refill: autoplay is on and no track follows; wait for a station refill
	// and then Continue. If the refill yields nothing, the outcome is
	// EndOfQueue, or NothingPlayable after a failure.
	Refill
)

const (
	// RefillBatch is what the failure budget counts for songs that come by themselves.
	RefillBatch = 15
	// Nearby is the most of them that come at once.
	Nearby = 50
	// before is how many entries stay behind a single song, to step back to.
	before = 50
)

// Queue is an ordered list of entries with a current position. Played entries
// stay in it. What is still to come lies in this order: what the listener
// added, what was started (a list, from the song that was pressed), and similar
// songs. Shuffle and repeat all are about the list alone.
type Queue struct {
	Repeat   Repeat
	Autoplay bool

	origin Origin
	start  uint64 // the entry that what was started begins with; 0: the first
	away   *Away

	entries      []Entry
	pos          int // -1 when empty
	lastID       uint64
	budget       int    // failures left; -1 when no failure is being counted
	backtracking bool   // current opening was reached by moving toward earlier queue entries; not saved
	left         uint64 // while backtracking: the entry it set out from

	shuffled bool
	original []uint64 // entry IDs in their original order, while shuffled
	version  uint64   // bumped on every change of the entries or their order

	fresh uint64 // the added entry whose turn has just come, until it was heard or left; not saved
}

// NewQueue returns an empty queue as it is at the first start: autoplay on,
// repeat off.
func NewQueue() *Queue { return &Queue{Autoplay: true, pos: -1, budget: -1} }

// Copy is a queue like it, to try steps with.
func (q *Queue) Copy() *Queue {
	c := *q
	c.entries, c.original = slices.Clone(q.entries), slices.Clone(q.original)
	return &c
}

// Append adds tracks behind the list, ahead of the similar songs. Behind a
// single song they are Added. The first track appended to an empty queue
// becomes current.
func (q *Queue) Append(keys ...Key) {
	if q.origin.One {
		q.Add(keys...)
		return
	}
	at := q.pos + 1
	for at < len(q.entries) && q.entries[at].Why != Similar {
		at++
	}
	q.insert(at, Chosen, keys)
}

// Add puts tracks ahead of all others that are to come, behind those that were
// put there before. An empty queue stays silent: the first becomes current, and
// is a single song once it plays.
func (q *Queue) Add(keys ...Key) {
	if q.pos < 0 && len(keys) > 0 {
		q.origin = Origin{One: true}
	}
	at := q.pos + 1
	for at < len(q.entries) && q.entries[at].Why == Added {
		at++
	}
	q.insert(at, Added, keys)
}

// AddSimilar puts tracks that nobody chose at the end.
func (q *Queue) AddSimilar(keys ...Key) { q.insert(len(q.entries), Similar, keys) }

// DropSimilar takes out those that are still to come and that nobody chose, and
// returns them.
func (q *Queue) DropSimilar() (keys []Key) {
	for i := q.Len() - 1; i > q.pos; i-- {
		if e := q.entries[i]; e.Why == Similar {
			q.Remove(i)
			keys = append(keys, e.Key)
		}
	}
	slices.Reverse(keys)
	return keys
}

func (q *Queue) insert(at int, why Why, keys []Key) {
	for i := q.Len() - 1; why != Similar && i > q.pos; i-- { // chosen now, it doesn't come by itself as well
		if e := q.entries[i]; e.Why == Similar && slices.Contains(keys, e.Key) {
			q.Remove(i) // behind at: similar songs come last
		}
	}
	fresh := make([]Entry, len(keys))
	for i, k := range keys {
		q.lastID++
		fresh[i] = Entry{q.lastID, k, why}
		if q.shuffled { // added while shuffled: last in both orders
			q.original = append(q.original, q.lastID)
		}
	}
	q.entries = slices.Insert(q.entries, at, fresh...)
	q.version++
	if q.pos < 0 && len(q.entries) > 0 {
		q.pos = 0
	}
}

// Begun says that it is the current entry's turn, if it was added.
func (q *Queue) Begun() {
	if q.pos < 0 || q.entries[q.pos].Why != Added {
		return
	}
	e := &q.entries[q.pos]
	q.fresh = e.ID
	if e.Why = Passed; q.origin.One && len(q.Since(Chosen)) == 0 { // nothing else was started
		e.Why, q.start = Chosen, e.ID
	}
	q.version++
}

// Stand makes the next entry current while nothing plays: its turn comes once
// it does.
func (q *Queue) Stand() {
	if q.pos >= 0 && q.pos+1 < len(q.entries) {
		q.pos++
	}
}

// arrive follows every step to another entry. What the listener added comes
// next, wherever the step led.
func (q *Queue) arrive() {
	if q.pos < 0 {
		return
	}
	q.fresh = 0
	q.Begun()
	added := false // behind the current one, among others or before it
	last := q.pos
	for i, e := range q.entries {
		if e.Why == Added {
			added = added || i != last+1
			last = i
		}
	}
	if !added {
		return
	}
	id := q.entries[q.pos].ID
	var first, rest []Entry
	for _, e := range q.entries {
		if e.Why == Added {
			first = append(first, e)
		} else {
			rest = append(rest, e)
		}
	}
	q.pos = slices.IndexFunc(rest, func(e Entry) bool { return e.ID == id })
	q.entries = slices.Insert(rest, q.pos+1, first...)
	q.version++
}

// begins is the index of what was started.
func (q *Queue) begins() int { return max(0, q.Index(q.start)) }

// Origin is what the queue was started with.
func (q *Queue) Origin() Origin { return q.origin }

// Since are the songs that are there for one of these reasons since something
// was started, in the order they play in.
func (q *Queue) Since(why ...Why) []Key {
	var keys []Key
	for _, e := range q.entries[q.begins():] {
		if slices.Contains(why, e.Why) {
			keys = append(keys, e.Key)
		}
	}
	return keys
}

// Loops says that the end leads back to the beginning. Behind a single song
// similar ones follow instead, unless none are wanted.
func (q *Queue) Loops() bool { return q.Repeat == RepeatAll && (!q.origin.One || !q.Autoplay) }

// Wants says that similar songs should be there soon: behind a single song at
// once, behind a list near its end.
func (q *Queue) Wants() bool {
	if q.pos < 0 || q.Loops() {
		return false
	}
	if q.Left() <= 1 {
		return true
	}
	return q.origin.One && !slices.ContainsFunc(q.entries[q.pos+1:], func(e Entry) bool { return e.Why != Added })
}

// leave keeps the list that is being left, if it isn't over: from the current
// song at offset, or from the one that would have followed. as is what comes
// instead. An offset below zero says that its last song was over.
func (q *Queue) leave(offset time.Duration, as Origin) {
	if q.origin.One || q.pos < 0 || offset < 0 || q.origin.same(as) {
		return
	}
	from := q.begins()
	if q.pos > from && slices.ContainsFunc(q.entries[from:q.pos+1], func(e Entry) bool { return e.Why == Similar }) {
		return // that was over
	}
	a := Away{Origin: q.origin, Pos: -1}
	index := map[uint64]int{}
	for i, e := range q.entries[from:] {
		if e.Why != Chosen {
			continue
		}
		if a.Pos < 0 && from+i >= q.pos {
			a.Pos = len(a.Songs)
			if from+i == q.pos {
				a.Offset = offset
			}
		}
		index[e.ID] = len(a.Songs)
		a.Songs = append(a.Songs, e.Key)
	}
	if a.Pos < 0 {
		return
	}
	if q.shuffled {
		for _, id := range q.original {
			if i, ok := index[id]; ok {
				a.Original = append(a.Original, i)
			}
		}
	}
	q.away = &a
}

// Away is the list that Back leads to, or nil.
func (q *Queue) Away() *Away { return q.away }

// Back takes the listener back to the list they left, and gives where in its
// song they were. Of its songs those stay that has knows. What was added is
// still to come. The list left for it, if one is, can be gone back to.
func (q *Queue) Back(offset time.Duration, has func(Key) bool) (time.Duration, bool) {
	a := q.away
	if a == nil {
		return 0, false
	}
	q.away = nil
	if !slices.ContainsFunc(a.Songs, has) {
		q.version++
		return 0, false
	}
	q.leave(offset, a.Origin)
	added, on := q.added(), q.shuffled
	q.entries, q.original, q.shuffled, q.pos, q.start = nil, nil, false, -1, 0
	q.ClearBudget()
	q.origin = a.Origin
	q.insert(0, Chosen, a.Songs)
	q.pos = a.Pos
	if a.Original != nil {
		q.shuffled = true
		for _, i := range a.Original {
			q.original = append(q.original, q.entries[i].ID)
		}
	}
	at := a.Offset
	for i := len(q.entries) - 1; i >= 0; i-- {
		if has(q.entries[i].Key) {
			continue
		}
		if i == q.pos {
			at = 0
			if q.pos+1 < len(q.entries) { // those behind it are looked at already
				q.pos++
			} else {
				q.pos--
			}
		}
		q.Remove(i)
	}
	q.SetShuffle(on)
	q.put(added)
	q.version++
	return at, true
}

// added are the entries that the listener added and that haven't played.
func (q *Queue) added() (out []Key) {
	for _, e := range q.entries {
		if e.Why == Added {
			out = append(out, e.Key)
		}
	}
	return out
}

// put puts them ahead in a new queue.
func (q *Queue) put(added []Key) {
	if q.pos >= 0 && len(added) > 0 {
		q.Add(added...)
	}
}

// PlayNow starts a single song: what is left is a list to go back to, what was
// added comes next, and the songs before stay to step back to.
func (q *Queue) PlayNow(k Key, offset time.Duration) {
	q.leave(offset, Origin{One: true})
	if q.pos >= 0 && q.entries[q.pos].Key == k { // it was waiting for just that
		q.Begun()
	}
	added := q.added()
	past := slices.DeleteFunc(slices.Clone(q.entries[:q.pos+1]), func(e Entry) bool { return e.Why == Added })
	q.entries = past[max(0, len(past)-before):]
	q.lastID++
	q.entries = append(q.entries, Entry{q.lastID, k, Chosen})
	q.pos, q.start, q.origin = len(q.entries)-1, q.lastID, Origin{One: true}
	if q.original = nil; q.shuffled {
		for _, e := range q.entries {
			q.original = append(q.original, e.ID)
		}
	}
	q.ClearBudget()
	q.put(added)
	q.version++
}

// Len is the number of entries.
func (q *Queue) Len() int { return len(q.entries) }

// Pos is the current position, -1 when the queue is empty.
func (q *Queue) Pos() int { return q.pos }

// Entries returns a copy of the entries in order.
func (q *Queue) Entries() []Entry { return append([]Entry(nil), q.entries...) }

// At returns the entry at index i, which must be inside the queue.
func (q *Queue) At(i int) Entry { return q.entries[i] }

// Index is the index of the entry with this ID, or -1.
func (q *Queue) Index(id uint64) int {
	return slices.IndexFunc(q.entries, func(e Entry) bool { return e.ID == id })
}

// Left is the number of entries after the current one.
func (q *Queue) Left() int {
	if q.pos < 0 {
		return 0
	}
	return len(q.entries) - q.pos - 1
}

// Current returns the current entry.
func (q *Queue) Current() (Entry, bool) {
	if q.pos < 0 {
		return Entry{}, false
	}
	return q.entries[q.pos], true
}

// Ended decides what follows a track that played to its natural end. It
// clears the failure budget.
func (q *Queue) Ended() Outcome {
	q.ClearBudget()
	return q.advance(true)
}

// Next follows the natural-end rules, except that repeat one doesn't
// hold the track. It clears the failure budget.
func (q *Queue) Next() Outcome {
	q.ClearBudget()
	return q.advance(false)
}

// Previous depends on how much of the current track has played: more
// than 3 s restarts it; otherwise it goes to the previous track, or restarts
// the first one. An added song whose turn has only just come waits again. It
// clears the failure budget.
func (q *Queue) Previous(played time.Duration) Outcome {
	q.ClearBudget()
	if q.pos < 0 {
		return EndOfQueue
	}
	if played <= 3*time.Second {
		q.backtracking, q.left = true, q.entries[q.pos].ID
		if q.pos > 0 {
			if e := &q.entries[q.pos]; e.ID == q.fresh && e.Why == Passed {
				e.Why = Added
			}
			q.pos--
			q.arrive()
		}
	} else {
		q.Heard()
	}
	return Play
}

// Heard says that the current entry has been listened to: stepped back from,
// it doesn't wait again.
func (q *Queue) Heard() { q.fresh = 0 }

// Restart is space at the end of the queue: start again from the first track
// of what was started. It clears the failure budget.
func (q *Queue) Restart() Outcome {
	q.ClearBudget()
	if q.pos < 0 {
		return EndOfQueue
	}
	q.again()
	return Play
}

// again begins what was started once more, without what the listener had put
// in between, and without similar songs where it is for good.
func (q *Queue) again() {
	from := q.begins()
	first := q.entries[from+max(0, slices.IndexFunc(q.entries[from:], func(e Entry) bool { return e.Why == Chosen }))].ID
	kept := map[uint64]bool{}
	q.entries = slices.DeleteFunc(q.entries, func(e Entry) bool {
		kept[e.ID] = e.Why != Passed && (e.Why != Similar || !q.Loops()) || e.ID == first
		return !kept[e.ID]
	})
	q.original = slices.DeleteFunc(q.original, func(id uint64) bool { return !kept[id] })
	q.pos = q.Index(first)
	q.version++
	q.arrive()
}

// ClearBudget starts a new forward recovery after a fresh choice or play action.
func (q *Queue) ClearBudget() { q.budget, q.backtracking, q.left = -1, false, 0 }

// Opened says that the current entry plays. Should its stream break later,
// that is no longer a step back that failed, and the queue goes on forward.
func (q *Queue) Opened() { q.backtracking, q.left = false, 0 }

// Backtracking says that the current entry was reached by stepping back and
// has not opened yet.
func (q *Queue) Backtracking() bool { return q.backtracking }

// Failed carries a backward opening through earlier entries only. With none
// left it returns to the entry it set out from, once. Otherwise
// it skips by the rules for Next, within
// a budget of the queue's length plus one refill batch, set at the first
// failure and spent one per failed track.
func (q *Queue) Failed() Outcome {
	if q.pos < 0 {
		return NothingPlayable
	}
	if q.backtracking {
		if q.pos == 0 {
			back := q.Index(q.left)
			q.Opened()
			if back <= 0 {
				return NothingPlayable
			}
			q.pos = back
			q.arrive()
			return Play
		}
		q.pos--
		q.arrive()
		return Play
	}
	if q.budget < 0 {
		q.budget = len(q.entries) + RefillBatch
	}
	q.budget--
	if q.budget <= 0 {
		return NothingPlayable
	}
	switch q.advance(false) {
	case Play:
		return Play
	case Refill: // refills never raise the budget
		return Refill
	}
	return NothingPlayable
}

// Continue moves on after a refill appended tracks: the next entry becomes
// current. It leaves the failure budget alone.
func (q *Queue) Continue() Outcome {
	if q.pos < 0 || q.pos+1 >= len(q.entries) {
		return EndOfQueue
	}
	q.pos++
	q.arrive()
	return Play
}

// Replace is playing the list of: the queue becomes keys, with entry start
// current and the ones before it played. What the listener added stays to come.
// Another list that is left so, offset into its song, can be gone back to.
// Shuffle stays as it was; on, the upcoming entries are reordered once. It
// clears the failure budget.
func (q *Queue) Replace(keys []Key, start int, of Origin, offset time.Duration) {
	if start < 0 || start >= len(keys) {
		start = 0
	}
	q.leave(offset, of)
	if q.away != nil && q.away.same(of) {
		q.away = nil
	}
	shuffled, added := q.shuffled, q.added()
	q.entries, q.original, q.shuffled, q.pos, q.start, q.origin = nil, nil, false, -1, 0, of
	q.ClearBudget()
	q.insert(0, Chosen, keys)
	if len(keys) > 0 {
		q.pos = start
	}
	if shuffled {
		if q.pos >= 0 {
			q.SetShuffle(true)
		} else {
			q.shuffled = true
		}
	}
	q.put(added)
	q.version++
}

// advance goes on in this order: repeat one, the next entry (of the list
// alone where it repeats), repeat all, autoplay, the end. holdOne lets repeat
// one keep the current track.
func (q *Queue) advance(holdOne bool) Outcome {
	o, pos := q.following(holdOne)
	switch {
	case o != Play:
	case pos <= q.pos && !(holdOne && q.Repeat == RepeatOne):
		q.again()
	default:
		q.Begun() // also where it is passed by
		q.pos = pos
		q.arrive()
	}
	return o
}

// following is what advance decides, without changing the queue: the
// outcome and the position after it.
func (q *Queue) following(holdOne bool) (Outcome, int) {
	switch {
	case q.pos < 0:
		return EndOfQueue, q.pos
	case holdOne && q.Repeat == RepeatOne:
		return Play, q.pos
	case q.pos+1 < len(q.entries) && !(q.Loops() && q.entries[q.pos+1].Why == Similar && q.entries[q.pos].Why != Similar):
		return Play, q.pos + 1
	case q.Loops():
		from := q.begins()
		return Play, from + max(0, slices.IndexFunc(q.entries[from:], func(e Entry) bool { return e.Why == Chosen }))
	case q.Autoplay:
		return Refill, q.pos
	}
	return EndOfQueue, q.pos
}

// PeekEnded is what Ended would decide now, without changing anything (not
// the failure budget either): the outcome, and for Play the entry that
// would become current.
func (q *Queue) PeekEnded() (Outcome, Entry) {
	o, pos := q.following(true)
	if o != Play {
		return o, Entry{}
	}
	return o, q.entries[pos]
}

// Upcoming returns the entries after the current one, in order: what the
// queue panel lists.
func (q *Queue) Upcoming() []Entry {
	if q.pos < 0 {
		return nil
	}
	return append([]Entry(nil), q.entries[q.pos+1:]...)
}

// Jump is Enter on a queue row: the entry at index i becomes current. The
// entries in between stay in the queue as played. It clears the failure
// budget; an index outside the queue changes nothing.
func (q *Queue) Jump(i int) bool {
	if i < 0 || i >= len(q.entries) {
		return false
	}
	q.pos = i
	q.arrive()
	q.ClearBudget()
	return true
}

// Went follows the sound to the entry that Ended would have led to, or to
// whichever it is.
func (q *Queue) Went(id uint64) {
	if o, e := q.PeekEnded(); o == Play && e.ID == id {
		q.Ended()
	} else {
		q.Jump(q.Index(id))
	}
}

// TurnBack chooses a specific earlier occurrence shown on a cover turn.
// Unlike selecting an arbitrary row, a refusal still travels backward.
func (q *Queue) TurnBack(i int) bool {
	if i < 0 || i >= q.pos {
		return false
	}
	from := q.entries[q.pos].ID
	q.Jump(i)
	q.backtracking, q.left = true, from
	return true
}

// Remove deletes the played or upcoming entry at
// index i. The current entry can't be removed.
func (q *Queue) Remove(i int) bool {
	if q.pos < 0 || i == q.pos || i < 0 || i >= len(q.entries) {
		return false
	}
	id := q.entries[i].ID
	if id == q.start {
		q.start = q.entries[min(i+1, q.Len()-1)].ID
		if i == q.Len()-1 {
			q.start = q.entries[q.pos].ID
		}
	}
	q.entries = slices.Delete(q.entries, i, i+1)
	if i < q.pos {
		q.pos--
	}
	if k := slices.Index(q.original, id); k >= 0 {
		q.original = slices.Delete(q.original, k, k+1)
	}
	q.version++
	return true
}

// Shuffled reports whether shuffle is on.
func (q *Queue) Shuffled() bool { return q.shuffled }

// SetShuffle turns shuffle on or off. On, it reorders the upcoming songs of
// the list once, randomly; off, it puts them back in their original order. All
// other entries stay where they are.
func (q *Queue) SetShuffle(on bool) { q.setShuffle(on, rand.Shuffle) }

func (q *Queue) setShuffle(on bool, shuffle func(n int, swap func(i, j int))) {
	if on == q.shuffled {
		return
	}
	q.shuffled = on
	q.version++
	var at []int // where the list's songs lie
	for i := q.pos + 1; i < len(q.entries); i++ {
		if q.entries[i].Why == Chosen {
			at = append(at, i)
		}
	}
	if on {
		q.original = make([]uint64, len(q.entries))
		for i, e := range q.entries {
			q.original[i] = e.ID
		}
		shuffle(len(at), func(i, j int) {
			q.entries[at[i]], q.entries[at[j]] = q.entries[at[j]], q.entries[at[i]]
		})
		return
	}
	order := make(map[uint64]int, len(q.original))
	for i, id := range q.original {
		order[id] = i
	}
	songs := make([]Entry, len(at))
	for n, i := range at {
		songs[n] = q.entries[i]
	}
	slices.SortStableFunc(songs, func(a, b Entry) int { return order[a.ID] - order[b.ID] })
	for n, i := range at {
		q.entries[i] = songs[n]
	}
	q.original = nil
}

// Version changes whenever the entries or their order change.
func (q *Queue) Version() uint64 { return q.version }

// Saved is the queue as written to disk: its songs in play order, the current
// position, and while shuffled the original order as indices into Songs.
type Saved struct {
	Songs    []Key  `json:"songs"`
	Pos      int    `json:"pos"` // -1 when empty
	Shuffled bool   `json:"shuffled"`
	Original []int  `json:"original,omitempty"`
	Repeat   Repeat `json:"repeat"`
	Autoplay bool   `json:"autoplay"`

	// An older version doesn't know these, and leaves them out.
	Why    []Why  `json:"why,omitempty"` // of Songs, where one isn't Chosen
	Start  int    `json:"start,omitempty"`
	Origin Origin `json:"origin,omitzero"`
	Away   *Away  `json:"away,omitempty"`
}

// All are the songs that must stay known: also those of the list to go back to.
func (s Saved) All() []Key {
	if s.Away == nil {
		return s.Songs
	}
	return append(slices.Clone(s.Songs), s.Away.Songs...)
}

// Save returns the queue for saving.
func (q *Queue) Save() Saved {
	s := Saved{Pos: q.pos, Shuffled: q.shuffled, Repeat: q.Repeat, Autoplay: q.Autoplay, Start: q.begins(), Origin: q.origin, Away: q.away}
	index := map[uint64]int{}
	why, plain := make([]Why, len(q.entries)), true
	for i, e := range q.entries {
		s.Songs = append(s.Songs, e.Key)
		index[e.ID] = i
		why[i], plain = e.Why, plain && e.Why == Chosen
	}
	if !plain {
		s.Why = why
	}
	for _, id := range q.original {
		s.Original = append(s.Original, index[id])
	}
	return s
}

// Restore returns the queue s holds. It reports false, and returns a new
// queue, if s is not a consistent one. What only says why songs are there is
// left out where it isn't: the songs matter more.
func Restore(s Saved) (*Queue, bool) {
	n := len(s.Songs)
	if s.Pos >= n || s.Pos < 0 && (n > 0 || s.Pos != -1) || s.Repeat < RepeatOff || s.Repeat > RepeatOne ||
		s.Shuffled && len(s.Original) != n || !s.Shuffled && s.Original != nil {
		return NewQueue(), false
	}
	if !validOrder(s.Original, n) {
		return NewQueue(), false
	}
	q := NewQueue()
	q.Repeat, q.Autoplay = s.Repeat, s.Autoplay
	q.insert(0, Chosen, s.Songs)
	q.pos, q.shuffled = s.Pos, s.Shuffled
	if len(s.Why) == n && !slices.ContainsFunc(s.Why, func(w Why) bool { return w < Chosen || w > Similar }) {
		for i, w := range s.Why {
			q.entries[i].Why = w
		}
	}
	q.origin = Origin{Short(s.Origin.ID), Short(s.Origin.Name), s.Origin.One}
	if s.Start > 0 && s.Start < n {
		q.start = q.entries[s.Start].ID
	}
	if a := s.Away; a != nil && a.consistent() {
		q.away = a
	}
	for _, i := range s.Original {
		q.original = append(q.original, q.entries[i].ID)
	}
	return q, true
}

func (a *Away) consistent() bool {
	n := len(a.Songs)
	if a.Pos < 0 || a.Pos >= n || a.Offset < 0 || a.One || a.Original != nil && len(a.Original) != n {
		return false
	}
	return validOrder(a.Original, n)
}

func validOrder(order []int, n int) bool {
	seen := make([]bool, n)
	for _, i := range order {
		if i < 0 || i >= n || seen[i] {
			return false
		}
		seen[i] = true
	}
	return true
}

// Move has a song that stands at from stand at to: its file was moved.
func (q *Queue) Move(from, to Key) (news bool) {
	for i := range q.entries {
		if q.entries[i].Key == from {
			q.entries[i].Key, news = to, true
		}
	}
	if q.away != nil && slices.Contains(q.away.Songs, from) {
		away := *q.away
		away.Songs = replaced(away.Songs, from, to)
		q.away, news = &away, true
	}
	if news {
		q.version++
	}
	return news
}

// Forget takes the way back to the list that was left. It is said where what an
// account showed goes from here: that list would keep it.
func (q *Queue) Forget() { q.away = nil; q.version++ }

// Unname takes the name of the list that was started, for the same reason.
func (q *Queue) Unname() { q.origin.ID, q.origin.Name = "", ""; q.version++ }

// Rename has a list the queue was started with, or that was left, go by the ID
// and the name it has now. It reports whether there is news.
func (q *Queue) Rename(id string, to Origin) (news bool) {
	if id == "" {
		return false
	}
	if q.origin.ID == id && q.origin != to {
		q.origin, news = to, true
	}
	if q.away != nil && q.away.ID == id && q.away.Origin != to {
		away := *q.away
		away.Origin = to
		q.away, news = &away, true
	}
	if news {
		q.version++
	}
	return news
}
