// Package fetch gets files that Afloat is brought up to date with. Who may
// have made one is for whoever asks to say.
package fetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

var (
	// ErrAnswer says that nothing usable came. It names no address.
	ErrAnswer = errors.New("no usable answer")
	// ErrGone says that somebody answered, but hasn't got it. It is an ErrAnswer, too.
	ErrGone = fmt.Errorf("%w: it isn't there", ErrAnswer)
	// ErrLarge says that more came than there can be.
	ErrLarge = errors.New("it is far too large")
)

// Client follows only what stays encrypted, and says nowhere where it came from.
func Client() *http.Client {
	return &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 5 {
			return errors.New("a redirect that isn't followed")
		}
		r.Header.Del("Referer")
		return nil
	}}
}

// Request asks for address as any browser would.
func Request(ctx context.Context, address string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrAnswer
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	return req, nil
}

// Get reads what is at address, up to limit bytes, as long as something comes
// at least every idle.
func Get(ctx context.Context, by *http.Client, address string, limit int64, idle time.Duration) ([]byte, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	late := time.AfterFunc(idle, stop)
	defer late.Stop()
	req, err := Request(ctx, address)
	if err != nil {
		return nil, err
	}
	resp, err := by.Do(req)
	if err != nil {
		return nil, ErrAnswer
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrGone
	}
	var b bytes.Buffer
	part := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(part)
		if n > 0 {
			late.Reset(idle)
		}
		if b.Write(part[:n]); int64(b.Len()) > limit {
			return nil, ErrLarge
		}
		if err == io.EOF {
			return b.Bytes(), nil
		}
		if err != nil {
			return nil, ErrAnswer
		}
	}
}

// SumsTo says that b has that SHA-256 sum.
func SumsTo(b []byte, sum string) bool {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:]) == sum
}
