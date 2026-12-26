package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"afloat/internal/testpath"
)

// A song on this computer plays from its file, without a request, also from
// the middle.
func TestFilePlays(t *testing.T) {
	r := newRig(t, nil)
	// An MP4 file with its index at the end can't be read from a pipe.
	late := filepath.Join(t.TempDir(), "a song: 1.m4a")
	if out, err := exec.Command(testpath.FFmpeg, "-nostdin", "-v", "error", "-i", filepath.Join(fix.dir, "src.wav"), "-c:a", "aac", "file:"+late).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, page := range []string{filepath.Join(fix.dir, "src.wav"), late} {
		from := len(r.f.heardFrom(0))
		gen := r.p.Load(Source{Location: page, Duration: 24 * time.Second}, 10*time.Second, false)
		r.want(t, Started)
		r.sound(t, from, sampleRate/2)
		if at := r.p.Position().Pos; at < 10*time.Second || at > 24*time.Second {
			t.Fatalf("%s: at %v", filepath.Base(page), at)
		}
		r.seek(t, gen, 22*time.Second)
		r.want(t, Ended)
	}
	if n := len(r.s.requests()); n != 0 {
		t.Fatalf("%d requests for files", n)
	}
	bad := filepath.Join(t.TempDir(), "bad.mp3")
	if err := os.WriteFile(bad, []byte("#EXTM3U\n#EXTINF:4.0,\n"+r.s.URL+"/src.mp3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.p.Load(Source{Location: bad, Duration: 24 * time.Second}, 0, false)
	r.want(t, Failed)
	if n := len(r.s.requests()); n != 0 {
		t.Fatal("a file led to a request")
	}
}
