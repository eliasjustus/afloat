package engine

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// slowly gives a file by ranges at so many bytes a second.
func slowly(dir string, perSecond int) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		f, err := os.Open(filepath.Join(dir, filepath.Base(r.URL.Path)))
		if err != nil {
			return false
		}
		defer f.Close()
		http.ServeContent(&paced{w, perSecond}, r, "", time.Time{}, f)
		return true
	}
}

type paced struct {
	http.ResponseWriter
	perSecond int
}

func (p *paced) Write(b []byte) (n int, err error) {
	for len(b) > 0 {
		k := min(len(b), p.perSecond/20)
		m, err := p.ResponseWriter.Write(b[:k])
		if n += m; err != nil {
			return n, err
		}
		p.ResponseWriter.(http.Flusher).Flush()
		time.Sleep(50 * time.Millisecond)
		b = b[k:]
	}
	return n, nil
}

// A seek far into a file that isn't MP3, as YouTube's are, while its data
// comes without a break and three times faster than it plays. audioWait is 3 s
// here and 30 s in the product: 20 s of song here stand for 200 s
// there at this speed, or an hour at 2 MB/s.
func TestFarSeekOnSteadyData(t *testing.T) {
	r := newRig(t, func(_ *rig, c *Commands) { c.audioWait = 3 * time.Second })
	r.s.setHook(slowly(fixtures(t), 80_000)) // 160 kbit/s = 20 kB/s: four times real time
	gen := r.load("src.opus", 0, false)
	r.want(t, Started)
	began := time.Now()
	r.p.SeekTo(gen, 20*time.Second)
	for time.Since(began) < 25*time.Second {
		time.Sleep(100 * time.Millisecond)
		select {
		case e := <-r.ev:
			t.Fatalf("after %v: event kind %d, %v", time.Since(began).Round(time.Second), e.Kind, e.Err)
		default:
		}
		switch pos := r.p.Heard().Pos; {
		case pos < 20*time.Second:
			t.Fatalf("after %v without a sound it goes on at %v, not at 20 s", time.Since(began).Round(time.Second), pos.Round(time.Second))
		case pos > 21*time.Second:
			t.Logf("it plays from there within %v", time.Since(began).Round(time.Second))
			return
		}
	}
	t.Fatal("no sound")
}

// The same with the place that a song goes on from after a restart.
func TestFarResumeOnSteadyData(t *testing.T) {
	r := newRig(t, func(_ *rig, c *Commands) { c.audioWait = 3 * time.Second })
	r.s.setHook(slowly(fixtures(t), 80_000))
	began := time.Now()
	r.load("src.opus", 20*time.Second, false)
	select {
	case e := <-r.ev:
		if e.Kind != Started {
			t.Fatalf("after %v: event kind %d, %v", time.Since(began).Round(time.Second), e.Kind, e.Err)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("nothing in a minute")
	}
}

// swallow is a way through which every connection goes; those there when it
// is told to stop are dead from then on without a word, as after a change of
// the network, and new ones work.
type swallow struct {
	net.Listener
	to string
	mu sync.Mutex
	on []*pipe
}

type pipe struct {
	mu   sync.Mutex
	dead bool
}

func (p *pipe) copy(to, from net.Conn) {
	buf := make([]byte, 32<<10)
	for {
		n, err := from.Read(buf)
		p.mu.Lock()
		dead := p.dead
		p.mu.Unlock()
		if dead {
			if err != nil {
				return
			}
			continue // taken, and gone
		}
		if n > 0 {
			to.Write(buf[:n])
		}
		if err != nil {
			to.Close()
			return
		}
	}
}

func (s *swallow) run() {
	for {
		c, err := s.Accept()
		if err != nil {
			return
		}
		out, err := net.Dial("tcp", s.to)
		if err != nil {
			c.Close()
			continue
		}
		p := &pipe{}
		s.mu.Lock()
		s.on = append(s.on, p)
		s.mu.Unlock()
		go p.copy(out, c)
		go p.copy(c, out)
	}
}

func (s *swallow) cut() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.on {
		p.mu.Lock()
		p.dead = true
		p.mu.Unlock()
	}
}

// The network changed: the connection from before is dead without a word, and
// new ones work. One is made soon.
func TestDeadConnection(t *testing.T) {
	h := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, r.Proto) }))
	h.EnableHTTP2 = true
	h.StartTLS()
	defer h.Close()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	s := &swallow{Listener: l, to: h.Listener.Addr().String()}
	go s.run()
	b := newBackend()
	b.client.Transport.(*http.Transport).TLSClientConfig = h.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	b.client.Transport.(*http.Transport).TLSClientConfig.NextProtos = nil
	src := &source{address: "https://" + l.Addr().String() + "/x", own: true}
	ask := func() (string, error) {
		body, _, err := b.fetch(t.Context(), src, src.address, 0, -1)
		return string(body), err
	}
	if got, err := ask(); err != nil || got != "HTTP/2.0" {
		t.Fatalf("%q, %v", got, err)
	}
	s.cut()
	for i := range 2 {
		if _, err = ask(); err == nil {
			return
		}
		t.Logf("try %d: %v", i+1, err)
	}
	t.Error("no new connection is made")
}

// A live stream names a few pieces at a time and never ends: it is said that it
// isn't played, rather than its first seconds taken for a song.
func TestLiveStream(t *testing.T) {
	const pieces = "#EXTINF:4.0,\nfm0.m4s\n#EXTINF:4.0,\nfm1.m4s\n"
	for _, c := range []struct {
		name, text string
		length     time.Duration
		live       bool
	}{
		{"live", "#EXTM3U\n" + pieces, 0, true}, {"a song", "#EXTM3U\n" + pieces + "#EXT-X-ENDLIST\n", 0, false},
		{"said to be whole", "#EXTM3U\n#EXT-X-PLAYLIST-TYPE:VOD\n" + pieces, 0, false}, {"its length is known", "#EXTM3U\n" + pieces, 8 * time.Second, false},
	} {
		u, _ := url.Parse("https://music.example/list.m3u8")
		src := &source{address: u.String(), length: c.length}
		_, err := parsePlaylist(src, c.text, u)
		if live := err != nil && strings.Contains(err.Error(), "live stream") && WhyOf(err) == Refused; live != c.live || !c.live && (err != nil || len(src.pieces) != 2) {
			t.Errorf("%s: %v, %d pieces", c.name, err, len(src.pieces))
		}
	}
}
