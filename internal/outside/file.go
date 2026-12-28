// Package outside keeps the programs of sources that aren't Afloat's own: it
// takes one in, brings it up to date, goes back to the one before, and takes
// it off again. It decides who may have made one, not what it may do: such a
// program can do on this computer what the listener can.
package outside

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"afloat/internal/fetch"
	"afloat/library"
	"afloat/source"
)

// A source comes as one file: a line that says what it is, one with its
// maker's key and signature, one about it, and then the program. The signature
// covers the first and the third line, and the third covers the program. A list
// is the same without the program: what is asked for to learn of a newer one.
const (
	first   = "afloat source 1"
	product = "afloat-source"

	headLimit = 16 << 10
	fileLimit = 64 << 20
)

// System is the kind of computer that a program is for.
const System = runtime.GOOS + "-" + runtime.GOARCH

// About is what its maker says of a program.
type About struct {
	Product string         `json:"product"`
	ID      library.Source `json:"id"`
	Name    string         `json:"name"`
	Version string         `json:"version"`
	System  string         `json:"system"`
	Line    int            `json:"line"` // the number of the line that it speaks
	Day     string         `json:"day"`
	Size    int64          `json:"size"`
	Sum     string         `json:"sum"`
	From    string         `json:"from,omitempty"` // the folder with newer ones; "": nowhere
}

// Why a file isn't taken.
var (
	ErrNot     = errors.New("that isn't a source for Afloat")
	ErrAltered = errors.New("it isn't as its maker made it")
	ErrSystem  = errors.New("it is for another kind of computer")
	ErrLine    = errors.New("it is for a newer Afloat")
	ErrTheirs  = errors.New("it calls itself like one that only Afloat's makers can give out")
	ErrMaker   = errors.New("it is from somebody else than the one that is here")
	ErrHere    = errors.New("this version or a newer one is here already")
	ErrOld     = errors.New("only an older one than was here is given out")
	ErrPassed  = errors.New("the newer one doesn't start on this computer")
	ErrName    = errors.New("its name holds signs that can't be shown")
	ErrOther   = errors.New("its program says that it is another source")
	ErrMute    = errors.New("it doesn't start on this computer")
	ErrBusy    = errors.New("another Afloat looks after the sources")
	ErrNowhere = errors.New("it doesn't say where newer ones are")
)

// opened is a file whose signature is good.
type opened struct {
	About
	key     string // base64
	head    []byte // its first three lines
	program []byte // nil: it is a list
}

// open reads a file, or a list, for this computer.
func open(b []byte) (*opened, error) { return openFor(System, b) }

// openFor reads it for that kind of computer, "" for any.
func openFor(system string, b []byte) (*opened, error) {
	var lines [3][]byte
	rest := b
	for i := range lines {
		at := bytes.IndexByte(rest[:min(len(rest), headLimit)], '\n')
		if at < 0 {
			return nil, ErrNot
		}
		lines[i], rest = rest[:at], rest[at+1:]
	}
	if string(lines[0]) != first {
		if bytes.HasPrefix(lines[0], []byte("afloat source ")) {
			return nil, ErrLine
		}
		return nil, ErrNot
	}
	key, sig, _ := strings.Cut(string(lines[1]), " ")
	k, err1 := base64.StdEncoding.Strict().DecodeString(key)
	s, err2 := base64.StdEncoding.Strict().DecodeString(sig)
	if err1 != nil || err2 != nil || len(k) != ed25519.PublicKeySize {
		return nil, ErrNot
	}
	if !ed25519.Verify(k, signs(lines[2]), s) {
		return nil, ErrAltered
	}
	o := &opened{key: key, head: b[:len(b)-len(rest)]}
	if json.Unmarshal(lines[2], &o.About) != nil || o.Product != product || !o.sound() {
		return nil, ErrNot
	}
	switch {
	case !named(o.Name):
		return nil, ErrName
	case system != "" && o.System != system:
		return nil, ErrSystem
	case o.Line > source.Line:
		return nil, ErrLine
	case len(rest) == 0:
		return o, nil
	case int64(len(rest)) != o.Size || !fetch.SumsTo(rest, o.Sum):
		return nil, ErrAltered
	}
	o.program = rest
	return o, nil
}

// named says that a name can stand in a sentence. A sign that turns the way
// something is read would turn the sentence around, too, and many marks on one
// letter lie over the lines above. No language needs more than three.
func named(s string) bool {
	marks := 0
	for _, r := range s {
		if marks++; !unicode.Is(unicode.Mn, r) && !unicode.Is(unicode.Me, r) {
			marks = 0
		}
		if marks > 3 || unicode.Is(unicode.Bidi_Control, r) {
			return false
		}
	}
	return s != "" && s == library.Short(s) && len(s) <= 60
}

func signs(about []byte) []byte { return slices.Concat([]byte(first+"\n"), about) }

// site is a name of a site that is read as it is, in any sentence.
var site = regexp.MustCompile(`^[a-zA-Z0-9.-]{1,60}(:[0-9]{1,5})?$`)

func sourceID(id library.Source) bool {
	return id == library.SoundCloud || id == library.YouTube || library.Outside(id) && id != library.Server && id != "lock"
}

func (a About) sound() bool {
	if a.From != "" {
		u, err := url.Parse(a.From)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !site.MatchString(u.Host) {
			return false
		}
	}
	return sourceID(a.ID) && numbers(a.Version) != nil && a.Line > 0 && a.Size > 0 && a.Size <= fileLimit && len(a.Sum) == 64
}

// Make puts program into a file as somebody who gives out a source does, and
// gives the list of it, too.
func Make(a About, program []byte, key ed25519.PrivateKey) (file, list []byte, err error) {
	sum := sha256.Sum256(program)
	a.Product, a.Line, a.Size, a.Sum = product, source.Line, int64(len(program)), hex.EncodeToString(sum[:])
	if a.System == "" {
		a.System = System
	}
	if a.Day == "" {
		a.Day = time.Now().UTC().Format(time.DateOnly)
	}
	about, err := json.Marshal(a)
	if err != nil || !a.sound() {
		return nil, nil, errors.Join(err, errors.New("what is said of it isn't whole"))
	}
	public := key.Public().(ed25519.PublicKey)
	list = slices.Concat([]byte(first+"\n"+base64.StdEncoding.EncodeToString(public)+" "+base64.StdEncoding.EncodeToString(ed25519.Sign(key, signs(about)))+"\n"), about, []byte("\n"))
	file = slices.Concat(list, program)
	_, err = openFor(a.System, file)
	return file, list, err
}

// Files are the names of a file and of its list, as they are looked for.
func (a About) Files() (file, list string) {
	return string(a.ID) + "-" + a.Version + "-" + a.System + ".afloat", string(a.ID) + "-" + a.System + ".list"
}

var version = regexp.MustCompile(`^\d{1,6}(\.\d{1,6}){1,3}$`)

// numbers are the parts of a version, nil if it is none.
func numbers(v string) (all []int) {
	if !version.MatchString(v) {
		return nil
	}
	for _, s := range strings.Split(v, ".") {
		n, _ := strconv.Atoi(s)
		all = append(all, n)
	}
	for len(all) > 2 && all[len(all)-1] == 0 { // 0.2.0 is 0.2
		all = all[:len(all)-1]
	}
	return all
}

func newer(a, b string) bool { return slices.Compare(numbers(a), numbers(b)) > 0 }
