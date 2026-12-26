package main

import (
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"sync"

	"afloat/internal/outside"
	"afloat/library"
)

// giver gives out sources at an https address.
type giver struct {
	mu    sync.Mutex
	files map[string][]byte
	asked int
	holds chan struct{} // if there is one, nothing comes until it is closed
	site  string
}

func (r *trial) giver() *giver {
	g := &giver{files: map[string][]byte{}}
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		g.mu.Lock()
		g.asked++
		b, holds := g.files[path.Base(q.URL.Path)], g.holds
		g.mu.Unlock()
		if holds != nil {
			select {
			case <-holds:
			case <-q.Context().Done():
			}
		}
		if b == nil {
			w.WriteHeader(http.StatusNotFound)
		}
		w.Write(b)
	}))
	r.Cleanup(site.Close)
	was := http.DefaultTransport
	http.DefaultTransport = site.Client().Transport
	r.Cleanup(func() { http.DefaultTransport = was })
	g.site = site.URL
	return g
}

func (g *giver) gives(r *trial, version, tail string, key ed25519.PrivateKey) string {
	r.Helper()
	program, err := os.ReadFile(self(r))
	if err != nil {
		r.Fatal(err)
	}
	a := outside.About{ID: library.YouTube, Name: "Stand-in", Version: version, From: g.site}
	file, list, err := outside.Make(a, append(program, tail...), key)
	if err != nil {
		r.Fatal(err)
	}
	a.System = outside.System
	f, l := a.Files()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.files[f], g.files[l] = file, list
	return g.site + "/" + f
}
