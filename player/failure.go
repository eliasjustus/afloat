package player

import (
	"errors"
	"strings"

	"afloat/engine"
	"afloat/internal/childproc"
	"afloat/source"
)

// failure is what follows from a song not playing at one of its places.
type failure int

const (
	unclear failure = iota // tried there once more, then as refused
	passing                // no network, or trouble at the source: it may be over soon
	limited                // the source asks for quiet
	refused                // not to be had there
	locked                 // offered there only encrypted
	silent                 // the sound output is gone
	away                   // a file whose folder isn't there
	lacking                // it needs a program that isn't on this computer
	full                   // this computer has no room left for it
)

var (
	errAway  = errors.New("the file's folder isn't there")
	errLater = errors.New("enough was looked for in this minute")
)

// notThere says that a refusal is about a page that isn't there for us.
func notThere(err error) bool {
	s := strings.ToLower(err.Error())
	return source.KindOf(err) == source.Missing || engine.WhyOf(err) == engine.Gone || strings.Contains(s, "http error 404") || strings.Contains(s, "http error 410")
}

// vanished says that a song isn't at its page any more, and not merely that it
// wasn't given: that can be the program's fault that asks for it.
func vanished(err error) bool {
	s := strings.ToLower(err.Error())
	return notThere(err) || !strings.Contains(s, "try again") && (strings.Contains(s, "video unavailable") || strings.Contains(s, "private video") || strings.Contains(s, "this video is not available") || strings.Contains(s, "this video has been removed"))
}

// classify sorts the engine's and the sources' errors: by the reason they
// give, and those of a source that gives none by their words.
func classify(err error) failure {
	var missing engine.Missing
	switch {
	case err == nil:
		return unclear
	case errors.As(err, &missing):
		return lacking
	case errors.Is(err, errAway):
		return away
	case errors.Is(err, errLater):
		return limited
	case errors.Is(err, engine.ErrOutputLost):
		return silent
	}
	switch source.KindOf(err) {
	case source.Locked:
		return locked
	case source.Limited:
		return limited
	case source.Passing:
		return passing
	case source.Missing:
		return refused
	}
	switch engine.WhyOf(err) {
	case engine.Locked:
		return locked
	case engine.Limited:
		return limited
	case engine.Passing:
		return passing
	case engine.Refused, engine.Gone:
		return refused
	}
	s := strings.ToLower(err.Error())
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(s, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has(childproc.Full...):
		return full
	case has("drm protected", "drm-protected"):
		return locked
	case has("http error 429"):
		return limited
	case has("http error 403", "http error 404", "http error 410", "requested format is not available",
		"video unavailable", "private video", "this video is not available", "sign in to confirm your age"):
		return refused
	case has("http error 5", "urlopen error", "timed out", "timeout", "the connection failed",
		"context deadline exceeded", "name resolution", "name or service not known",
		"network is unreachable", "connection refused", "connection reset", "connection aborted",
		"remote end closed connection", "remotedisconnected", "incompleteread",
		"eof occurred in violation of protocol", "no route to host", "temporary failure"):
		return passing
	}
	return unclear
}
