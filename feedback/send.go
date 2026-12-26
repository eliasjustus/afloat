// Package feedback takes what a listener writes to the makers of Afloat to
// their inbox, and keeps what belongs to that on this computer.
package feedback

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf16"

	"afloat/internal/version"
)

const (
	inbox = "https://feedback.eliasjustus.workers.dev/messages"
	// Longest is how long a text may be, counted as the inbox does: in UTF-16.
	Longest = 10_000
	limit   = 30 * time.Second
)

// system is all that is said of the computer.
var system = map[string]string{"linux": "Linux", "windows": "Windows"}[runtime.GOOS]

// Why a message was not sent, in words for whoever wrote it.
var (
	ErrNotSent = errors.New("Not sent. Check your internet connection and try again.")
	ErrTooMany = errors.New("Not sent. The inbox takes no more messages today. Try again tomorrow.")
	ErrRefused = errors.New("Not sent. The inbox did not accept this message.")
	ErrLong    = errors.New("Not sent. There is room for 10,000 characters, and this is longer.")
	ErrTrial   = errors.New("Not sent. Only an Afloat that is installed and has its usual folder can send.")
)

// Sender sends messages. Nothing goes along that isn't named here.
type Sender struct {
	address string
	version string
	http    *http.Client
}

// NewSender returns one for the inbox. instead is another address to try
// things out with, taken only if it is on this computer.
func NewSender(instead string) *Sender {
	s := &Sender{address: inbox, version: Version(), http: &http.Client{
		Timeout:       limit,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, // it goes there or nowhere
	}}
	if instead != "" { // whoever asked for another one never means the real one
		s.address = ""
		if u, err := url.Parse(instead); err == nil && u.Scheme == "http" && u.Hostname() == "127.0.0.1" && u.User == nil {
			s.address = instead
		}
	}
	return s
}

// Through has the messages go another way, for tests.
func (s *Sender) Through(way http.RoundTripper) *Sender { s.http.Transport = way; return s }

// Version is this Afloat's number, or the commit it was built from.
var Version = func() string {
	if is := cmp.Or(version.Number, version.Commit); is != "" {
		return is
	}
	is, changed := "", ""
	if b, ok := debug.ReadBuildInfo(); ok {
		for _, s := range b.Settings {
			switch {
			case s.Key == "vcs.revision" && len(s.Value) >= 8:
				is = s.Value[:8]
			case s.Key == "vcs.modified" && s.Value == "true":
				changed = " changed"
			}
		}
	}
	if is == "" {
		return "unknown"
	}
	return is + changed
}

// NewID names a message. The same one again is the same message.
func NewID() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Fits says that a text can be sent: it says something and isn't too long.
func Fits(text string) bool {
	return strings.TrimSpace(text) != "" && len(utf16.Encode([]rune(text))) <= Longest
}

// Send posts a text under its ID. Only without an error it has arrived. The
// error is one of those above: what the network said may name addresses.
func (s *Sender) Send(ctx context.Context, id, text string) error {
	if s.address == "" {
		return ErrTrial
	}
	if !Fits(text) {
		return ErrRefused
	}
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	enc.SetEscapeHTML(false)
	if enc.Encode(map[string]string{"id": id, "project": "afloat", "version": s.version, "system": system, "text": text, "email": ""}) != nil {
		return ErrRefused
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, s.address, &body)
	if err != nil {
		return ErrNotSent
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "Afloat")
	a, err := s.http.Do(r)
	if err != nil {
		return ErrNotSent
	}
	io.Copy(io.Discard, io.LimitReader(a.Body, 4096))
	a.Body.Close()
	switch a.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusTooManyRequests:
		return ErrTooMany
	case http.StatusBadRequest:
		return ErrRefused
	}
	return ErrNotSent
}
