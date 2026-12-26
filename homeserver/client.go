// Package homeserver plays from a music server of the listener's own that
// speaks OpenSubsonic, as Navidrome, gonic and others do.
//
// What opens the server is in one file and in the requests to that server. Its
// songs and covers go by addresses that name neither the server nor the
// sign-in; only this package turns them into requests.
package homeserver

import (
	"cmp"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"afloat/library"
	"afloat/source"
	"afloat/state"
)

// ID is what the player knows the source by.
const ID = library.Server

const (
	limit       = 15 * time.Second // for an answer to begin
	answerLimit = 32 << 20
	speaks      = "1.13.0" // the first version with tokens
	quiet       = time.Minute
)

// ErrPlain says that the server is only reached without encryption. Connect
// does that once the listener has agreed.
var ErrPlain = source.Fail(source.Plain, "This server has no encryption (https): others in the same network could see what gets you in. Connect all the same?")

var (
	errNone        = source.Fail(source.Missing, "no home server is connected")
	errAway        = source.Fail(source.Passing, "The server can't be reached.")
	errNoServer    = source.Fail(source.Odd, "There is no music server at that address that Afloat understands.")
	errAddress     = source.Fail(source.Unclear, "That isn't the address of a server. It looks like nas.local:4533 or https://music.example.org.")
	errNotHome     = source.Fail(source.Unclear, "Without encryption (https) Afloat only connects to a server in your home network.")
	errCertificate = source.Fail(source.Unclear, "The server's certificate isn't trusted by this computer.")
	errSignIn      = source.Fail(source.SignIn, "The name or the password is wrong.")
	errWay         = source.Fail(source.SignIn, "This server wants the password itself, which Afloat doesn't send.")
	errOld         = source.Fail(source.Unclear, "This server is too old for Afloat.")
	errNew         = source.Fail(source.Unclear, "This server is too new for this Afloat.")
	errNotAllowed  = source.Fail(source.Missing, "The server doesn't allow that to this account.")
	errMissing     = source.Fail(source.Missing, "The server has no such thing.")
	errBusy        = source.Fail(source.Limited, "The server asks us to wait. Try again later.")
	errVague       = source.Fail(source.Odd, "The server's answer isn't understood.") // it refuses, and doesn't say why
	errOdd         = source.Fail(source.Odd, "The server's answer isn't understood.")
	errChanged     = source.Fail(source.SignIn, "Another server answers there now. Connect it again.")
	errRedirect    = source.Fail(source.Unclear, "The server sends Afloat to another address. Use that one instead.")
)

// record is the file.
type record struct {
	Version int    `json:"version"`
	Number  string `json:"number"` // ours, which its songs' keys begin with
	Address string `json:"address"`
	User    string `json:"user"`
	Token   string `json:"token"` // md5(password+salt)
	Salt    string `json:"salt"`
	Refused bool   `json:"refused,omitempty"` // it isn't tried again by itself
	Other   bool   `json:"other,omitempty"`   // that is since another server answers there
}

// Client is the one server that is connected, or none. Its methods can be
// called from anywhere.
type Client struct {
	Changed func()                 // what State says is another now; called on any goroutine
	Known   func() []library.Place // the songs of servers that are known; called on any goroutine
	log     *slog.Logger
	file    string
	write   func(file string, data []byte) error
	home    func(netip.Addr) bool // it is in the home network
	roots   *x509.CertPool        // nil: the computer's

	mu      sync.Mutex
	now     *record // nil: none. Never changed, only replaced
	kept    bool    // none, and the file is a newer Afloat's
	open    context.Context
	end     context.CancelFunc // all that is asked of now
	until   time.Time          // it asked for quiet
	direct  *http.Client       // for now
	pending context.CancelFunc // a try to connect
	sure    *record            // it was looked whether it is still that server
	looking chan struct{}      // held meanwhile
}

// Open reads which server is connected. A file that can't be read is taken
// away: it would hold what opens the server, and connecting is quickly done.
// One of a newer Afloat stays for it, until a server is connected here.
func Open(file string, log *slog.Logger) (*Client, error) {
	c := &Client{log: log, file: file, write: state.WriteAtomic, home: atHome, looking: make(chan struct{}, 1)}
	raw, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err == nil && state.Newer(raw, 1) {
		c.kept = true
		return c, errors.New("it was connected by a newer Afloat, and that is kept for it")
	}
	var r record
	if err == nil {
		if err = json.Unmarshal(raw, &r); err == nil && !r.whole() {
			err = errors.New("it holds no server")
		}
	}
	if err != nil {
		os.Remove(file)
		return c, errors.New("the home server's file couldn't be read")
	}
	c.set(&r)
	return c, nil
}

func (r record) whole() bool {
	a, err := parse(r.Address)
	return err == nil && a.String() == r.Address && number(r.Number) && r.User != "" && len(r.Token) == 32 && r.Salt != ""
}

func number(s string) bool {
	return len(s) == 12 && strings.Trim(s, "0123456789abcdef") == ""
}

// set makes r the server. c.mu isn't held.
func (c *Client) set(r *record) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.end != nil {
		c.end()
		c.direct.CloseIdleConnections()
	}
	c.now, c.kept, c.open, c.end, c.direct, c.until = r, false, nil, nil, nil, time.Time{}
	if r != nil {
		c.open, c.end = context.WithCancel(context.Background())
		c.direct = c.client(strings.HasPrefix(r.Address, "http://"))
	}
}

// State is what a window shows: the address and the name, "" where none is
// connected, and why it isn't asked any more until it is connected again.
func (c *Client) State() (address, user, trouble string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now == nil {
		return "", "", ""
	}
	if c.now.Other {
		trouble = errChanged.Error()
	} else if c.now.Refused {
		trouble = "The server doesn't take the name and password any more. Connect it again."
	}
	return c.now.Address, c.now.User, trouble
}

// parse is the address of a server as somebody types it, or copies it from
// their browser: with a scheme, a host, maybe a port and a path, and no more.
// The scheme is "" where none was given.
func parse(text string) (*url.URL, error) {
	text = strings.TrimSpace(text)
	given := strings.Contains(text, "://")
	if !given {
		text = "//" + text
	}
	u, err := url.Parse(text)
	if err != nil || u.User != nil || u.Hostname() == "" || len(text) > 500 || strings.ContainsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) || strings.ContainsAny(u.Host, ";,!\"'()*+$&=<>\\^`{|}~%") {
		return nil, errAddress
	}
	if u.Scheme = strings.ToLower(u.Scheme); given && u.Scheme != "http" && u.Scheme != "https" {
		return nil, errAddress
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return nil, errAddress
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return nil, errAddress
	}
	path := strings.TrimRight(u.Path, "/")
	for _, end := range []string{"/rest", "/app"} { // where the browser was, or what other programs want
		path = strings.TrimSuffix(path, end)
	}
	return &url.URL{Scheme: u.Scheme, Host: strings.ToLower(u.Host), Path: strings.TrimRight(path, "/")}, nil
}

// atHome says that an address isn't out on the internet. 100.64.0.0/10 is what
// networks of one's own like Tailscale give, too.
func atHome(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || shared.Contains(a)
}

var shared = netip.MustParsePrefix("100.64.0.0/10")

// client speaks to one server. Without encryption it looks at each connection
// where it leads: a name can lead elsewhere the next time.
func (c *Client) client(plain bool) *http.Client {
	dial := &net.Dialer{Timeout: limit}
	t := &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: dial.DialContext, ForceAttemptHTTP2: true, TLSClientConfig: &tls.Config{RootCAs: c.roots},
		TLSHandshakeTimeout: limit, ResponseHeaderTimeout: limit, IdleConnTimeout: 90 * time.Second, MaxIdleConnsPerHost: 4, MaxConnsPerHost: 8, MaxResponseHeaderBytes: 64 << 10}
	if plain {
		t.Proxy = nil
		t.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			err = errNotHome
			for _, a := range found {
				if !c.home(a) {
					continue
				}
				var conn net.Conn
				if conn, err = dial.DialContext(ctx, network, net.JoinHostPort(a.String(), port)); err == nil {
					return conn, nil
				}
			}
			return nil, err
		}
	}
	return &http.Client{Transport: t, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if to, from := r.URL, via[0].URL; len(via) > 5 || to.Scheme != from.Scheme || to.Host != from.Host || to.User != nil {
			return errRedirect
		}
		r.Header.Del("Referer") // it would hold the sign-in
		return nil
	}}
}

// request asks r's server. Nothing of Go's errors gets out: they quote the
// address, and with it the sign-in.
func request(ctx context.Context, direct *http.Client, r *record, endpoint string, with url.Values, span string) (*http.Response, error) {
	u, err := url.Parse(r.Address)
	if err != nil {
		return nil, errAddress
	}
	q := url.Values{"v": {speaks}, "c": {"Afloat"}, "f": {"json"}, "u": {r.User}, "t": {r.Token}, "s": {r.Salt}}
	for k, v := range with {
		q[k] = v
	}
	u.Path, u.RawQuery = u.Path+"/rest/"+endpoint, q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errAddress
	}
	req.Header.Set("User-Agent", "Afloat")
	if span != "" {
		req.Header.Set("Range", span)
	}
	resp, err := direct.Do(req)
	if err != nil {
		return nil, trouble(ctx, err)
	}
	switch s := resp.StatusCode; {
	case s/100 == 2:
		return resp, nil
	case s == http.StatusTooManyRequests:
		err = errBusy
	case s >= 500:
		err = errAway
	case s == http.StatusRequestedRangeNotSatisfiable:
		err = errRange
	case s == http.StatusUnauthorized || s == http.StatusForbidden:
		err = errSignIn
	default:
		err = errNoServer
	}
	resp.Body.Close()
	return nil, err
}

var errRange = source.Fail(source.Odd, "the end of the song")

// trouble is what is said of an error of the network.
func trouble(ctx context.Context, err error) error {
	var host x509.HostnameError
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var check *tls.CertificateVerificationError
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, errNotHome):
		return errNotHome
	case errors.Is(err, errRedirect):
		return errRedirect
	case errors.As(err, &host), errors.As(err, &unknown), errors.As(err, &invalid), errors.As(err, &check):
		return errCertificate
	}
	return errAway
}

// answer is what every answer holds.
type answer struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Error   *struct {
		Code int `json:"code"`
	} `json:"error"`
}

func (a answer) err() error {
	if a.Status == "ok" {
		return nil
	}
	if a.Error == nil {
		return errOdd
	}
	switch a.Error.Code {
	case 20:
		return errNew
	case 30:
		return errOld
	case 40, 44:
		return errSignIn
	case 41, 42, 43:
		return errWay
	case 50, 60:
		return errNotAllowed
	case 70:
		return errMissing
	}
	return errVague
}

// ask asks for something that is answered in JSON.
func ask(asker context.Context, direct *http.Client, r *record, endpoint string, with url.Values, out any) error {
	ctx, stop := context.WithTimeout(asker, 4*limit)
	defer stop()
	resp, err := request(ctx, direct, r, endpoint, with, "")
	if err != nil {
		return away(asker, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, answerLimit+1))
	if err != nil {
		return away(asker, trouble(ctx, err))
	}
	var said struct {
		Is json.RawMessage `json:"subsonic-response"`
	}
	var a answer
	if len(raw) > answerLimit || json.Unmarshal(raw, &said) != nil || said.Is == nil || json.Unmarshal(said.Is, &a) != nil {
		return errNoServer
	}
	if err := a.err(); err != nil {
		return err
	}
	if out != nil && json.Unmarshal(said.Is, out) != nil {
		return errOdd
	}
	return nil
}

// away: that it takes too long is the server's trouble, unless the asker is gone.
func away(asker context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) && asker.Err() == nil {
		return errAway
	}
	return err
}

// Connect makes the server at address the one that is connected. known are
// songs of servers that were connected before: if this one has them, it is the
// same one and its songs are still those. plain says that the listener agreed
// to a connection without encryption. On an error everything is as it was.
func (c *Client) Connect(ctx context.Context, address, user, password string, plain bool, known []library.Place) error {
	at, err := parse(address)
	if err != nil {
		return err
	}
	if user = strings.TrimSpace(user); user == "" || password == "" || !utf8.ValidString(user) || len(user) > 300 || len(password) > 1000 {
		return errSignIn
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	c.mu.Lock()
	if c.pending != nil {
		c.pending()
	}
	c.pending = stop
	c.mu.Unlock()

	salt := make([]byte, 16)
	rand.Read(salt)
	r := record{Version: 1, User: user, Salt: hex.EncodeToString(salt)}
	sum := md5.Sum([]byte(password + r.Salt)) // the protocol's own way
	r.Token = hex.EncodeToString(sum[:])

	schemes := []string{at.Scheme}
	if at.Scheme == "" {
		schemes = []string{"https", "http"}
	}
	var direct *http.Client
	for i, scheme := range schemes {
		at.Scheme = scheme
		r.Address = at.String()
		if scheme == "http" && !plain {
			// Whether a server is there is asked without the sign-in.
			e := c.there(ctx, r.Address)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if e == nil {
				return ErrPlain
			}
			if i == 0 || errors.Is(e, errNotHome) && errors.Is(err, errAway) {
				return e
			}
			return err
		}
		direct = c.client(scheme == "http")
		defer direct.CloseIdleConnections()
		e := ask(ctx, direct, &r, "ping", nil, nil)
		if e == nil {
			err = nil
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if i == 0 || !errors.Is(e, errAway) {
			err = e
		}
		// Only where nobody speaks https is it tried without: a certificate that
		// isn't trusted is no reason to do without one.
		if !errors.Is(e, errAway) && !errors.Is(e, errNoServer) {
			return err
		}
	}
	if err != nil {
		return err
	}
	if r.Number, err = c.same(ctx, direct, &r, known); err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	c.mu.Lock()
	if ctx.Err() != nil {
		c.mu.Unlock()
		return ctx.Err()
	}
	err = c.write(c.file, raw)
	c.mu.Unlock()
	if err != nil {
		return errors.New("The server couldn't be saved on this computer.")
	}
	c.set(&r)
	c.mu.Lock()
	c.sure = c.now // its songs were just looked at
	c.mu.Unlock()
	c.changed()
	return nil
}

// there asks an address without encryption whether a server answers, and
// tells it nothing.
func (c *Client) there(asker context.Context, address string) error {
	direct := c.client(true)
	defer direct.CloseIdleConnections()
	ctx, stop := context.WithTimeout(asker, limit)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address+"/rest/ping?"+url.Values{"v": {speaks}, "c": {"Afloat"}, "f": {"json"}}.Encode(), nil)
	if err != nil {
		return errAddress
	}
	resp, err := direct.Do(req)
	if err != nil {
		return away(asker, trouble(ctx, err))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if !strings.Contains(string(raw), "subsonic-response") {
		return errNoServer
	}
	return nil
}

// looks is how many songs of a server are asked for to know it again.
const looks = 8

// look asks r's server for some of the songs that are known of number n,
// spread over all of them: how many are there as they were or nearly so, how
// many are other songs now, and how many are gone. It ends early once enough
// fit and none speaks against it. Not every server says of a song that is gone
// that this is why it refuses: that counts where others do fit.
func look(ctx context.Context, direct httpDoer, r *record, n string, known []library.Place, enough int) (fit, other, gone int, err error) {
	var vague error
	for i := range min(looks, len(known)) {
		p := known[i*len(known)/min(looks, len(known))]
		_, id, _ := split(p.Key)
		s, err := song(ctx, direct, r, id)
		if errors.Is(err, errVague) {
			vague = err
		} else if err != nil && !source.Has(err, source.Missing) {
			return 0, 0, 0, err
		}
		if o, ok := s.place(n); err != nil || !ok || o.Key != p.Key {
			gone++
		} else if o.Title == p.Title || p.Length > 0 && (o.Length-p.Length).Abs() <= time.Second { // a song can be named anew, or its file be replaced
			fit++
		} else {
			other++
		}
		if fit == enough && other == 0 {
			break
		}
	}
	if fit == 0 && vague != nil {
		return 0, 0, 0, vague
	}
	return fit, other, gone, nil
}

// numbered puts the songs that are known by the number of their server.
func numbered(known []library.Place) map[string][]library.Place {
	all := map[string][]library.Place{}
	for _, p := range known {
		if n, _, ok := split(p.Key); ok {
			all[n] = append(all[n], p)
		}
	}
	return all
}

// same finds the number of the server among those whose songs are known, or
// makes a new one. No server says a lasting number of itself, so it is asked
// for some of the songs. Some may have changed or be gone since: what the
// listener liked of all the others would be lost with the number.
func (c *Client) same(ctx context.Context, direct httpDoer, r *record, known []library.Place) (string, error) {
	all := numbered(known)
	numbers := slices.SortedFunc(maps.Keys(all), func(a, b string) int { return cmp.Or(cmp.Compare(len(all[b]), len(all[a])), cmp.Compare(a, b)) })
	for _, n := range numbers[:min(5, len(numbers))] {
		fit, other, gone, err := look(ctx, direct, r, n, all[n], 3)
		if err != nil {
			return "", err
		}
		if fit > other && 4*fit >= fit+other+gone {
			return n, nil
		}
	}
	fresh := make([]byte, 6)
	rand.Read(fresh)
	return hex.EncodeToString(fresh), nil
}

// still makes sure that r's address still leads to r's server, before the
// first question after a start or after it was away: another one, or the same
// one set up anew, can have other songs under the same numbers. One song that
// is there is enough, and one or two that are gone say nothing by themselves.
func (c *Client) still(ctx context.Context, direct httpDoer, r *record) error {
	sure := func(now bool) bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		if now && c.now == r {
			c.sure = r
		}
		return c.sure == r
	}
	if sure(false) || c.Known == nil {
		return nil
	}
	select {
	case c.looking <- struct{}{}:
		defer func() { <-c.looking }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if sure(false) {
		return nil
	}
	fit, other, gone, err := look(ctx, direct, r, r.Number, numbered(c.Known())[r.Number], 1)
	if err != nil {
		return err
	}
	if other > fit || fit == 0 && gone > 2 {
		return errChanged
	}
	sure(true)
	return nil
}

// CallOff ends a try to connect.
func (c *Client) CallOff() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending != nil {
		c.pending()
	}
}

// Leave forgets the server and what opens it.
func (c *Client) Leave() error {
	c.CallOff()
	c.mu.Lock()
	err := c.erase()
	c.mu.Unlock()
	if err != nil {
		return errors.New("What opens the server couldn't be deleted from this computer.")
	}
	c.set(nil)
	c.changed()
	return nil
}

// erase takes the file away, and what a write that was broken off left of it.
func (c *Client) erase() (err error) {
	dir, name := filepath.Split(c.file)
	all, _ := os.ReadDir(filepath.Clean(dir))
	files := []string{c.file}
	for _, e := range all {
		if strings.HasPrefix(e.Name(), "."+name+".") && strings.HasSuffix(e.Name(), ".tmp") {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	for _, f := range files {
		if e := os.Remove(f); e != nil && !errors.Is(e, fs.ErrNotExist) {
			err = e
		}
	}
	return err
}

func (c *Client) changed() {
	if c.Changed != nil {
		c.Changed()
	}
}

// Kept says that none is connected, and what a newer Afloat connected is kept
// for it.
func (c *Client) Kept() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.kept
}

// Connected says that there is one.
func (c *Client) Connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now != nil
}

// server is the one that is connected, if it may be asked now. What is asked
// ends with its context.
func (c *Client) server(ctx context.Context) (*record, *http.Client, context.Context, context.CancelFunc, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.now == nil:
		return nil, nil, nil, nil, errNone
	case c.now.Other:
		return nil, nil, nil, nil, errChanged
	case c.now.Refused:
		return nil, nil, nil, nil, errSignIn
	case time.Now().Before(c.until):
		return nil, nil, nil, nil, errBusy
	}
	its, end := context.WithCancel(ctx)
	stop := context.AfterFunc(c.open, end)
	return c.now, c.direct, its, func() { stop(); end() }, nil
}

// learned looks at what became of a question. A sign-in that was refused isn't
// shown again by itself: some servers shut everybody out after a few.
func (c *Client) learned(r *record, endpoint string, err error) error {
	c.log.Info("home server", "asked", endpoint, "failed", err != nil)
	switch {
	case errors.Is(err, errBusy):
		c.mu.Lock()
		if c.now == r {
			c.until = time.Now().Add(quiet)
		}
		c.mu.Unlock()
	case errors.Is(err, errAway): // whoever is there next may be another one
		c.mu.Lock()
		if c.sure == r {
			c.sure = nil
		}
		c.mu.Unlock()
	case errors.Is(err, errSignIn), errors.Is(err, errWay), errors.Is(err, errChanged):
		c.mu.Lock()
		if c.now != r {
			c.mu.Unlock()
			break
		}
		refused := *r
		refused.Refused, refused.Other = true, errors.Is(err, errChanged)
		c.now = &refused
		if raw, e := json.Marshal(refused); e == nil {
			c.write(c.file, raw)
		}
		c.mu.Unlock()
		c.changed()
	}
	return err
}

func (c *Client) ask(ctx context.Context, endpoint string, with url.Values, out any) (*record, error) {
	r, direct, its, end, err := c.server(ctx)
	if err != nil {
		return nil, err
	}
	defer end()
	if err = c.still(its, direct, r); err == nil {
		err = ask(its, direct, r, endpoint, with, out)
	}
	if ctx.Err() == nil && errors.Is(err, context.Canceled) { // another is connected now, or none
		return nil, errNone
	}
	return r, c.learned(r, endpoint, err)
}
