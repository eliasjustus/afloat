package source

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"afloat/library"
)

// A source can be a program of its own, an add-on. It says who it is in its
// first line, then answers questions, one line of JSON each, in any order. It
// ends when its input does, once what can't be repeated is finished.

// Line is the number of the line's form, for whoever makes an add-on.
const Line = 1

// hello is an add-on's first line.
type hello struct {
	Afloat   int      `json:"afloat"`
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Version  string   `json:"version,omitempty"` // its own
	Sites    []string `json:"sites"`             // hosts whose addresses it takes
	Pictures []string `json:"pictures,omitempty"`
	Needs    []string `json:"needs,omitempty"`
	Can      []string `json:"can"`

	SignIn *SignInPage `json:"signin,omitempty"` // where one signs in there
}

// question is what Afloat says. One without a number wants no answer.
type question struct {
	N       int64  `json:"n,omitempty"`
	Ask     string `json:"ask,omitempty"`
	Off     int64  `json:"off,omitempty"` // that question is called off
	Words   string `json:"words,omitempty"`
	Address string `json:"address,omitempty"`
	ID      string `json:"id,omitempty"`
	CutOff  bool   `json:"cutoff,omitempty"`
	Way     string `json:"way,omitempty"`
	Early   bool   `json:"early,omitempty"`
	By      string `json:"by,omitempty"`
	Kind    string `json:"kind,omitempty"` // of what went wrong
	Why     string `json:"why,omitempty"`
	On      bool   `json:"on,omitempty"`

	Waveform string   `json:"waveform,omitempty"`
	Numbers  []string `json:"numbers,omitempty"`
	Profile  int64    `json:"profile,omitempty"` // whose likes and lists are read
	Signed   bool     `json:"signed,omitempty"`  // as the account that is signed in
	Values   []string `json:"values,omitempty"`  // that sign one in: this line is written down nowhere
	Pasted   bool     `json:"pasted,omitempty"`
}

// answer is what an add-on says: to a question, or of itself.
type answer struct {
	N      int64       `json:"n,omitempty"`
	Still  bool        `json:"still,omitempty"`  // it is at it: the answer comes later
	Error  string      `json:"error,omitempty"`  // a kind
	Errors []string    `json:"errors,omitempty"` // the kinds, where several things went wrong
	Why    string      `json:"why,omitempty"`
	Lacks  string      `json:"lacks,omitempty"` // the program it can't do without
	List   *saidList   `json:"list,omitempty"`
	Songs  songs       `json:"songs,omitempty"`
	More   bool        `json:"more,omitempty"`  // of the songs are to come
	Count  int         `json:"count,omitempty"` // in the last of several lines: the songs and parts in all of them
	Stream *saidStream `json:"stream,omitempty"`
	By     string      `json:"by,omitempty"`
	Again  bool        `json:"again,omitempty"`
	Way    string      `json:"way,omitempty"`

	Found   []saidList   `json:"found,omitempty"` // lists, without their songs
	Drawn   []float64    `json:"drawn,omitempty"`
	People  []saidPerson `json:"people,omitempty"`  // or whose profile it is
	Account *Signed      `json:"account,omitempty"` // who is signed in now
	Parts   []saidPart   `json:"parts,omitempty"`   // of an account, whole
	SoFar   *saidPart    `json:"so_far,omitempty"`  // what is new of one that is still read
	Anew    bool         `json:"anew,omitempty"`    // it isn't added to what was said of it before
	Step    *saidStep    `json:"step,omitempty"`    // how far that is
	Private []string     `json:"private,omitempty"` // songs of its own that turned out to be so

	Tool *Tool `json:"tool,omitempty"` // how the program is that it needs
}

type saidPerson struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
	Picture string `json:"picture,omitempty"`
	Likes   int    `json:"likes,omitempty"`
	Lists   int    `json:"lists,omitempty"`
}

type saidStep struct {
	What string `json:"what"`
	At   int    `json:"at,omitempty"`
	Of   int    `json:"of,omitempty"`
}

// saidPart is a library.Part, with songs by their own numbers.
type saidPart struct {
	Name     string     `json:"name"`
	Fetched  time.Time  `json:"fetched,omitzero"`
	SignedIn bool       `json:"signed_in,omitempty"`
	Likes    []saidLike `json:"likes,omitempty"`
	Lists    []saidList `json:"lists,omitempty"`
}

type saidLike struct {
	ID string    `json:"id"`
	At time.Time `json:"at,omitzero"`
}

type saidList struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Address string `json:"address,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Private bool   `json:"private,omitempty"`

	Fetched time.Time `json:"fetched,omitzero"`
	Songs   []string  `json:"songs,omitempty"`
	By      string    `json:"by,omitempty"` // where it was found: who made it, how many songs it has
	Holds   int       `json:"holds,omitempty"`
	Cover   string    `json:"cover,omitempty"`
}

func listOf(l library.List, of library.Source) saidList {
	out := saidList{ID: own(l.ID, of), Title: l.Title, Address: l.Address, Kind: l.Kind, Private: l.Private, Fetched: l.Fetched}
	for _, k := range l.Songs {
		out.Songs = append(out.Songs, k.ID())
	}
	return out
}

func partOf(p library.Part, of library.Source) saidPart {
	out := saidPart{Name: p.Name, Fetched: p.Fetched, SignedIn: p.SignedIn}
	for _, l := range p.Likes {
		out.Likes = append(out.Likes, saidLike{l.Key.ID(), l.At})
	}
	for _, l := range p.Lists {
		out.Lists = append(out.Lists, listOf(l, of))
	}
	return out
}

func (p saidPart) part(list func(saidList) library.List, of library.Source) library.Part {
	out := library.Part{Name: p.Name, Fetched: p.Fetched, SignedIn: p.SignedIn}
	for _, l := range p.Likes {
		out.Likes = append(out.Likes, library.Like{Key: library.KeyOf(of, l.ID), At: l.At})
	}
	for _, l := range p.Lists {
		out.Lists = append(out.Lists, list(l))
	}
	return out
}

type saidStream struct {
	URL     string            `json:"url"`
	Plain   bool              `json:"plain,omitempty"`
	HLS     bool              `json:"hls,omitempty"`
	Length  float64           `json:"length,omitempty"` // seconds
	Headers map[string]string `json:"headers,omitempty"`
	Cookies string            `json:"cookies,omitempty"`
	Excerpt bool              `json:"excerpt,omitempty"`
	Quiet   bool              `json:"quiet,omitempty"`
}

// song has no source in it: a program speaks for itself only.
type song struct {
	ID       string  `json:"id"`
	Address  string  `json:"address"`
	Title    string  `json:"title"`
	Artist   string  `json:"artist,omitempty"`
	Recorded string  `json:"recorded,omitempty"`
	Length   float64 `json:"length,omitempty"` // seconds
	Cover    string  `json:"cover,omitempty"`
	Waveform string  `json:"waveform,omitempty"`
	Public   bool    `json:"public,omitempty"`
	Unsure   bool    `json:"unsure,omitempty"`
	Blocked  bool    `json:"blocked,omitempty"`
	Preview  bool    `json:"preview,omitempty"`
}

// songs are read up to one more than there may be: a line can hold a million
// empty ones.
type songs []song

func (s *songs) UnmarshalJSON(text []byte) error {
	from := json.NewDecoder(bytes.NewReader(text))
	if first, err := from.Token(); err != nil || first == nil {
		return err
	} else if first != json.Delim('[') {
		return errors.New("not a list of songs")
	}
	for *s = nil; from.More() && len(*s) <= SongsMax; {
		var one song
		if err := from.Decode(&one); err != nil {
			return err
		}
		*s = append(*s, one)
	}
	return nil
}

func songOf(p library.Place) song {
	return song{ID: p.Key.ID(), Address: p.Address, Title: p.Title, Artist: p.Artist, Recorded: p.Recorded, Length: p.Length.Seconds(),
		Cover: p.Cover, Waveform: p.Waveform, Public: p.Public, Unsure: p.Unsure, Blocked: p.Blocked, Preview: p.Preview}
}

func (s song) place(of library.Source) library.Place {
	return library.Place{Key: library.KeyOf(of, s.ID), Address: s.Address, Title: s.Title, Artist: s.Artist, Recorded: s.Recorded, Length: seconds(s.Length),
		Cover: s.Cover, Waveform: s.Waveform, Public: s.Public, Unsure: s.Unsure, Blocked: s.Blocked, Preview: s.Preview}
}

func seconds(s float64) time.Duration {
	if !(s > 0 && s < 1e6) {
		return 0
	}
	return time.Duration(math.Round(s * float64(time.Second)))
}

// SongsMax is how many songs an add-on may give at once. The first Afloat took
// 10,000, so an add-on is told (AFLOAT_SONGS).
const SongsMax = 50000

const (
	most  = 4 << 20 // bytes of one line
	piece = 500     // songs in one line
	// An account has likes, lists and what is put together for it, each with
	// so many songs at most.
	accountMax = 4 * SongsMax
)

// kinds are the words for what went wrong. Any other says nothing more.
var kinds = map[string]Kind{"passing": Passing, "limited": Limited, "missing": Missing, "locked": Locked, "signin": SignIn, "other": Other, "odd": Odd, "unfit": Unfit}

func wordOf(k Kind) string {
	for word, is := range kinds {
		if is == k {
			return word
		}
	}
	return "unclear"
}

// Lacks is that a source can't do without a program that isn't here.
type Lacks struct{ Program string }

func (l Lacks) Error() string { return l.Program + " is needed for this" }

// several is what went wrong where that is more than one thing.
type several struct {
	text string
	all  []error
}

func (s *several) Error() string   { return s.text }
func (s *several) Unwrap() []error { return s.all }

// wrong is err as it is said on the line.
func wrong(err error) (word, why, lacks string) {
	var l Lacks
	if errors.As(err, &l) {
		lacks = l.Program
	}
	kind := KindOf(err)
	if kind == Unclear && errors.Is(err, context.DeadlineExceeded) {
		kind = Passing
	}
	return wordOf(kind), library.Short(err.Error()), lacks
}

var errFlood = errors.New("a line without an end")

// lines reads line by line. One that is too long is skipped, and given as far
// as its beginning goes, with long set; one that goes on and on is an error.
type lines struct{ from *bufio.Reader }

func (l lines) next(most int) (line []byte, long bool, err error) {
	for n := 0; ; {
		part, err := l.from.ReadSlice('\n')
		if n += len(part); n > 4*most {
			return nil, false, errFlood
		}
		if !long {
			if line = append(line, part...); len(line) > most {
				line, long = line[:64:64], true
			}
		}
		if err == nil {
			return line, long, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			if errors.Is(err, io.EOF) && len(line) > 0 {
				return line, long, nil // the end comes next time
			}
			return nil, false, err
		}
	}
}

var numbered = regexp.MustCompile(`^\{"n":([0-9]{1,18}),`)

// number is that of the question which the beginning of a line answers, or 0.
func number(line []byte) int64 {
	if m := numbered.FindSubmatch(line); m != nil {
		n, _ := strconv.ParseInt(string(m[1]), 10, 64)
		return n
	}
	return 0
}

// own is an ID without the source before it.
func own(id string, of library.Source) string { return strings.TrimPrefix(id, string(of)+":") }
