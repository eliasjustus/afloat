package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"afloat/internal/testpath"
)

// A song that is lent plays from an address only its decoder learns, in any
// format, also from the middle and prepared behind another.
func TestRelayPlays(t *testing.T) {
	dir := t.TempDir()
	const secret = "0a1b2c3d4e"
	var files *httptest.Server
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { elsewhere.Add(1); http.NotFound(w, r) }))
	defer other.Close()
	broken := errors.New("the server can't be reached")
	r := newRig(t, func(r *rig, c *Commands) {
		c.Env = func() ([]string, func(), error) { // a proxy isn't told of it either
			return append(os.Environ(), "http_proxy="+other.URL, "HTTP_PROXY="+other.URL, "no_proxy="), nil, nil
		}
		c.Lookup = func(ctx context.Context, w Want) (Found, error) {
			name := strings.TrimPrefix(w.Page, pagePrefix)
			return Found{Length: 24 * time.Second, Relay: func(context.Context) (string, func() error, error) {
				return files.URL + "/" + secret + "/" + name, func() error {
					if name == "gone.mp3" {
						return broken
					}
					return nil
				}, nil
			}}, nil
		}
	})
	for name, codec := range map[string][]string{"late.m4a": {"-c:a", "aac"}, "a.flac": {"-c:a", "flac"}, "a.opus": {"-c:a", "libopus"}, "a.mp3": {"-c:a", "libmp3lame"}} {
		args := append([]string{"-nostdin", "-v", "error", "-i", filepath.Join(fix.dir, "src.wav")}, append(codec, "file:"+filepath.Join(dir, name))...)
		if out, err := exec.Command(testpath.FFmpeg, args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	os.WriteFile(filepath.Join(dir, "list.mp3"), []byte("#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4.0,\n"+other.URL+"/a.mp3\n#EXT-X-ENDLIST\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "list.flac"), []byte("ffconcat version 1.0\nfile '"+other.URL+"/a.mp3'\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "list.m3u8"), []byte("#EXTM3U\n#EXT-X-TARGETDURATION:4\n#EXTINF:4.0,\n"+other.URL+"/a.mp3\n#EXT-X-ENDLIST\n"), 0o600)
	files = httptest.NewServer(http.StripPrefix("/"+secret, http.FileServer(http.Dir(dir))))
	defer files.Close()
	for _, name := range []string{"late.m4a", "a.flac", "a.opus", "a.mp3"} {
		from := len(r.f.heardFrom(0))
		gen := r.p.Load(Source{Location: pagePrefix + name, Duration: 24 * time.Second}, 10*time.Second, false)
		r.want(t, Started)
		all, _ := filepath.Glob("/proc/[0-9]*/cmdline")
		for _, p := range all {
			if raw, _ := os.ReadFile(p); strings.Contains(string(raw), "concat\x00") && strings.Contains(string(raw), files.URL) {
				t.Fatalf("a program's arguments hold the address: %q", raw)
			}
		}
		r.sound(t, from, sampleRate/2)
		if at := r.p.Position().Pos; at < 10*time.Second || at > 24*time.Second {
			t.Fatalf("%s: at %v", name, at)
		}
		r.seek(t, gen, 22*time.Second)
		r.want(t, Ended)
	}
	for _, name := range []string{"list.mp3", "list.flac", "list.m3u8", "gone.mp3"} {
		r.p.Load(Source{Location: pagePrefix + name, Duration: 24 * time.Second}, 0, false)
		ev := r.want(t, Failed)
		if text := ev.Err.Error(); strings.Contains(text, secret) || strings.Contains(text, "127.0.0.1") || name == "gone.mp3" && !errors.Is(ev.Err, broken) {
			t.Errorf("%s: %v", name, ev.Err)
		}
	}
	if n := elsewhere.Load(); n != 0 {
		t.Fatalf("a song led to %d requests elsewhere", n)
	}
}
