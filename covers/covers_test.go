package covers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"afloat/library"
)

// web answers instead of the network.
type web struct {
	mu    sync.Mutex
	asked []string
	do    func(address string) (int, []byte)
}

func (w *web) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	w.asked = append(w.asked, r.URL.String())
	w.mu.Unlock()
	status, body := w.do(r.URL.String())
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	if status == 0 {
		return nil, errors.New("no network")
	}
	h := http.Header{}
	if status == http.StatusFound {
		h.Set("Location", string(body))
	}
	return &http.Response{StatusCode: status, Status: fmt.Sprint(status), Header: h, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

func shelf(t *testing.T, do func(string) (int, []byte)) (*Shelf, *web) {
	w := &web{do: do}
	s := New(filepath.Join(t.TempDir(), "covers"), slog.New(slog.DiscardHandler))
	s.client.Transport = w
	return s, w
}

func at(address string) []library.Place {
	return []library.Place{{Key: "soundcloud:1", Cover: address}}
}

// painted is a picture whose left and right are red and whose middle is blue.
func painted(w, h int) []byte {
	in := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{R: 255, A: 255}
			if x >= (w-h)/2 && x < (w+h)/2 {
				c = color.NRGBA{B: 255, A: 255}
			}
			in.Set(x, y, c)
		}
	}
	var out bytes.Buffer
	png.Encode(&out, in)
	return out.Bytes()
}

func opened(t *testing.T, path string) image.Image {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	in, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func blue(c color.Color) bool { r, _, b, _ := c.RGBA(); return b > 0xd000 && r < 0x3000 }

// What is kept is drawn here, a square of the middle, whatever came with it.
func TestACoverIsDrawnAnew(t *testing.T) {
	s, w := shelf(t, func(string) (int, []byte) { return 200, append(painted(2400, 1300), "something else"...) })
	path, err := s.Path(t.Context(), at("https://i1.sndcdn.com/a.png"))
	if err != nil {
		t.Fatal(err)
	}
	in := opened(t, path)
	if b := in.Bounds(); b.Dx() != 1000 || b.Dy() != 1000 {
		t.Errorf("%v", b)
	}
	for _, p := range []image.Point{{5, 5}, {994, 994}, {500, 500}} {
		if !blue(in.At(p.X, p.Y)) {
			t.Errorf("%v is %v", p, in.At(p.X, p.Y))
		}
	}
	if raw, _ := os.ReadFile(path); bytes.Contains(raw, []byte("something")) {
		t.Error("what came with it was kept")
	}
	if again, err := s.Path(t.Context(), at("https://i1.sndcdn.com/a.png")); err != nil || again != path || len(w.asked) != 1 {
		t.Errorf("%s, %v, asked %q", again, err, w.asked)
	}
}

func TestWhatIsNoCover(t *testing.T) {
	huge := painted(10, 10) // says it is 100,000 pixels wide and high
	binary.BigEndian.PutUint32(huge[16:], 100000)
	binary.BigEndian.PutUint32(huge[20:], 100000)
	binary.BigEndian.PutUint32(huge[29:], crc32.ChecksumIEEE(huge[12:29]))
	var half bytes.Buffer
	in, _ := png.Decode(bytes.NewReader(painted(300, 300)))
	jpeg.Encode(&half, in, nil)
	for name, c := range map[string]struct {
		address string
		status  int
		body    []byte
		asked   int
	}{
		"elsewhere":      {"https://example.org/a.png", 200, painted(9, 9), 0},
		"alike":          {"https://notsndcdn.com/a.png", 200, painted(9, 9), 0},
		"open":           {"http://i1.sndcdn.com/a.png", 200, painted(9, 9), 0},
		"another door":   {"https://i1.sndcdn.com:444/a.png", 200, painted(9, 9), 0},
		"this computer":  {"file:///etc/passwd", 200, painted(9, 9), 0},
		"sent elsewhere": {"https://i1.sndcdn.com/a.png", 302, []byte("https://example.org/a.png"), 1},
		"gone":           {"https://i1.sndcdn.com/a.png", 404, nil, 1},
		"no picture":     {"https://i1.sndcdn.com/a.png", 200, []byte("<html>"), 1},
		"half of one":    {"https://i1.sndcdn.com/a.png", 200, painted(90, 90)[:120], 1},
		"half a JPEG":    {"https://i1.sndcdn.com/a.jpg", 200, half.Bytes()[:half.Len()/2], 1},
		"huge":           {"https://i1.sndcdn.com/a.png", 200, huge, 1},
		"heavy":          {"https://i1.sndcdn.com/a.png", 200, append(painted(9, 9), make([]byte, mostBytes)...), 1},
		"none":           {"", 200, nil, 0},
	} {
		s, w := shelf(t, func(string) (int, []byte) { return c.status, c.body })
		for range 3 {
			if path, err := s.Path(t.Context(), at(c.address)); !errors.Is(err, ErrNone) || path != "" {
				t.Errorf("%s: %q, %v", name, path, err)
			}
		}
		if len(w.asked) != c.asked {
			t.Errorf("%s: asked %q", name, w.asked)
		}
		if left, _ := os.ReadDir(s.folder); len(left) != 0 {
			t.Errorf("%s: %v is left", name, left)
		}
	}
}

// A source that can't be reached is asked again after a minute.
func TestAskedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		up := false
		s, w := shelf(t, func(string) (int, []byte) {
			if !up {
				return 0, nil
			}
			return 200, painted(20, 20)
		})
		a := at("https://i1.sndcdn.com/a.png")
		if _, err := s.Path(t.Context(), a); err == nil || errors.Is(err, ErrNone) {
			t.Errorf("%v", err)
		}
		up = true
		s.Path(t.Context(), a)
		if len(w.asked) != 1 {
			t.Errorf("asked at once: %q", w.asked)
		}
		time.Sleep(awayFor + time.Second)
		if _, err := s.Path(t.Context(), a); err != nil {
			t.Error(err)
		}
	})
}

// Many who want the same get one fetch, also when the first one leaves.
func TestAskedAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, w := shelf(t, func(string) (int, []byte) { time.Sleep(time.Second); return 200, painted(20, 20) })
		first, leave := context.WithCancel(t.Context())
		var all sync.WaitGroup
		all.Go(func() {
			if _, err := s.Path(first, at("https://i1.sndcdn.com/a.png")); !errors.Is(err, context.Canceled) {
				t.Errorf("the one who left: %v", err)
			}
		})
		synctest.Wait()
		for range 20 {
			all.Go(func() {
				if _, err := s.Path(t.Context(), at("https://i1.sndcdn.com/a.png")); err != nil {
					t.Error(err)
				}
			})
		}
		time.Sleep(time.Millisecond)
		leave()
		all.Wait()
		if len(w.asked) != 2 {
			t.Errorf("asked %d times", len(w.asked))
		}
		if left, _ := os.ReadDir(s.folder); len(left) != 1 {
			t.Errorf("%v", left)
		}
	})
}

// An old video's still loses its bars.
func TestAnOldVideo(t *testing.T) {
	still := image.NewNRGBA(image.Rect(0, 0, 480, 360))
	for y := 46; y < 314; y++ {
		for x := range 480 {
			still.Set(x, y, color.NRGBA{B: 255, A: 255})
		}
	}
	var raw bytes.Buffer
	png.Encode(&raw, still)
	s, _ := shelf(t, func(a string) (int, []byte) {
		if strings.HasSuffix(a, "/hq720.jpg") {
			return 404, nil
		}
		return 200, raw.Bytes()
	})
	path, err := s.Path(t.Context(), at("https://i.ytimg.com/vi/abc/hq720.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if in := opened(t, path); in.Bounds().Dy() != 270 || !blue(in.At(100, 8)) || !blue(in.At(100, 261)) {
		t.Errorf("%v, %v", in.Bounds(), in.At(100, 8))
	}
}

// endless is a small picture that takes minutes to take apart: a JPEG that is
// drawn again and again, each time saying that nothing changes.
func endless(size int) []byte {
	const side, blocks = 4096, 512 * 512
	part := func(kind byte, body ...byte) []byte {
		return append([]byte{0xff, kind, byte((len(body) + 2) >> 8), byte(len(body) + 2)}, body...)
	}
	codes := func(class, code byte) []byte {
		body := make([]byte, 18)
		body[0], body[1], body[17] = class, 1, code
		return part(0xc4, body...)
	}
	out := []byte{0xff, 0xd8}
	out = append(out, part(0xdb, append([]byte{0}, bytes.Repeat([]byte{1}, 64)...)...)...)
	out = append(out, part(0xc2, 8, side>>8, side&255, side>>8, side&255, 1, 1, 0x11, 0)...)
	out = append(out, codes(0, 0)...)
	out = append(out, codes(0x10, 0xe0)...) // 16384 blocks and more in which nothing changes
	out = append(append(out, part(0xda, 1, 1, 0, 0, 0, 0)...), make([]byte, blocks/8+1)...)
	// Sixteen runs of 16384: a 0 and fourteen bits of 0 each.
	scan := append(part(0xda, 1, 1, 0, 1, 63, 0), make([]byte, 30)...)
	for len(out) < size {
		out = append(out, scan...)
	}
	return append(out, 0xff, 0xd9)
}

// A picture that is made to be costly holds nobody up.
func TestACostlyPicture(t *testing.T) {
	drawFor = time.Second
	defer func() { drawFor = 10 * time.Second }()
	raw := endless(3 << 20)
	s, _ := shelf(t, func(string) (int, []byte) { return 200, raw })
	ctx, leave := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer leave()
	begun := time.Now()
	if _, err := s.Path(ctx, at("https://i1.sndcdn.com/a.jpg")); !errors.Is(err, context.DeadlineExceeded) || time.Since(begun) > 2*time.Second {
		t.Errorf("%v after %v, though nobody waits for it any more", err, time.Since(begun))
	}
	begun = time.Now()
	if _, err := s.Path(t.Context(), at("https://i1.sndcdn.com/a.jpg")); !errors.Is(err, ErrNone) || time.Since(begun) > 4*time.Second {
		t.Errorf("%v after %v", err, time.Since(begun))
	}
}

// A picture beside the song that is changed, or can't be read.
func TestThePictureBeside(t *testing.T) {
	s, _ := shelf(t, nil)
	dir := t.TempDir() + "/100%d" // no row of numbered pictures
	os.Mkdir(dir, 0o700)
	song := library.KeyOf(library.File, dir+"/one.mp3")
	os.WriteFile(dir+"/one.mp3", []byte("no song"), 0o600)
	os.WriteFile(dir+"/cover.jpg", []byte("no picture"), 0o600)
	os.WriteFile(dir+"/folder.png", painted(50, 50), 0o600)
	first, err := s.Path(t.Context(), []library.Place{{Key: song}})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(dir+"/folder.png", painted(80, 60), 0o600)
	if again, err := s.Path(t.Context(), []library.Place{{Key: song}}); err != nil || again == first || opened(t, again).Bounds().Dx() != 60 {
		t.Errorf("%q, %v", again, err)
	}
}

func TestAWebP(t *testing.T) {
	raw, _ := base64.StdEncoding.DecodeString("UklGRlIAAABXRUJQVlA4IEYAAACwAwCdASpAAEAAPtFor1KoJiQioggBABoJaQDTYAWa6wAW9NiFMAD+8JtD//Qk//4mz/+k2fCK9hhMDymaDNoJHu6rAUAA")
	s, _ := shelf(t, func(string) (int, []byte) { return 200, raw })
	path, err := s.Path(t.Context(), at("https://i1.sndcdn.com/a.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if m := opened(t, path); !blue(m.At(30, 30)) {
		t.Errorf("it is %v", m.At(30, 30))
	}
}

func TestSeeThroughIsBlackBehind(t *testing.T) {
	in := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for i := 0; i < len(in.Pix); i += 4 {
		in.Pix[i], in.Pix[i+3] = 255, 128
	}
	var raw bytes.Buffer
	png.Encode(&raw, in)
	s, _ := shelf(t, func(string) (int, []byte) { return 200, raw.Bytes() })
	path, err := s.Path(t.Context(), at("https://i1.sndcdn.com/a.png"))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, _, _ := opened(t, path).At(20, 20).RGBA(); r>>8 < 120 || r>>8 > 136 || g>>8 > 8 {
		t.Errorf("%d, %d", r>>8, g>>8)
	}
}

// The folder keeps to its room: what was looked at longest ago goes.
func TestRoom(t *testing.T) {
	s, w := shelf(t, func(string) (int, []byte) { return 200, painted(200, 200) })
	one, err := s.Path(t.Context(), at("https://i1.sndcdn.com/0.png"))
	if err != nil {
		t.Fatal(err)
	}
	i, _ := os.Stat(one)
	s.room = 10 * i.Size()
	old := filepath.Join(s.folder, "12.part")
	os.WriteFile(old, []byte("x"), 0o600)
	long := time.Now().Add(-48 * time.Hour)
	os.Chtimes(old, long, long)
	for n := 1; n < 40; n++ {
		path, err := s.Path(t.Context(), at(fmt.Sprintf("https://i1.sndcdn.com/%d.png", n)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%d is gone at once", n)
		}
		var size int64
		entries, _ := os.ReadDir(s.folder)
		for _, e := range entries {
			if i, _ := e.Info(); filepath.Ext(e.Name()) == ".jpg" {
				size += i.Size()
			}
		}
		if size > s.room {
			t.Errorf("%d of %d with %d pictures", size, s.room, len(entries))
		}
		s.Path(t.Context(), at("https://i1.sndcdn.com/0.png")) // looked at all the time
	}
	if left, _ := os.ReadDir(s.folder); len(left) < 8 || len(left) > 11 {
		t.Errorf("%d are kept", len(left))
	}
	if len(w.asked) != 40 {
		t.Errorf("asked %d times", len(w.asked))
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("an unfinished one is still there")
	}
}

func TestCoversOfFiles(t *testing.T) {
	s, w := shelf(t, nil)
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("ffmpeg", append([]string{"-nostdin", "-v", "error", "-y"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	song := func(name string) []library.Place {
		k := library.KeyOf(library.File, filepath.Join(dir, name))
		return []library.Place{{Key: k, Address: string(k), Cover: "https://i1.sndcdn.com/not-this.png"}}
	}
	os.WriteFile(dir+"/art.png", painted(300, 200), 0o600)
	os.Mkdir(dir+"/album", 0o700)
	run("-f", "lavfi", "-i", "sine=duration=1", "-i", dir+"/art.png", "-map", "0:a", "-map", "1:v", "-c:v", "copy", "-disposition:v", "attached_pic", dir+"/with art.mp3")
	run("-f", "lavfi", "-i", "sine=duration=1", dir+"/without.mp3")
	run("-f", "lavfi", "-i", "sine=duration=1", dir+"/album/one.mp3")
	os.WriteFile(dir+"/album/Cover.PNG", painted(300, 200), 0o600)
	for _, name := range []string{"with art.mp3", "album/one.mp3"} {
		path, err := s.Path(t.Context(), song(name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if in := opened(t, path); in.Bounds().Dx() != 200 || !blue(in.At(100, 100)) {
			t.Errorf("%s: %v", name, in.Bounds())
		}
	}
	for _, name := range []string{"without.mp3", "missing.mp3"} {
		if path, err := s.Path(t.Context(), song(name)); !errors.Is(err, ErrNone) {
			t.Errorf("%s: %q, %v", name, path, err)
		}
	}
	// The song elsewhere may have one.
	s.client.Transport.(*web).do = func(string) (int, []byte) { return 200, painted(20, 20) }
	if _, err := s.Path(t.Context(), append(song("without.mp3"), at("https://i1.sndcdn.com/b.png")...)); err != nil || len(w.asked) != 1 {
		t.Errorf("%v, asked %q", err, w.asked)
	}
}

// What may not be fetched isn't, but a cover that is here is shown.
func TestCoversThatMayNotBeFetched(t *testing.T) {
	s, w := shelf(t, func(string) (int, []byte) { return 200, painted(200, 200) })
	place := []library.Place{{Key: library.KeyOf(library.SoundCloud, "1"), Cover: "https://i1.sndcdn.com/a-t500x500.jpg"}}
	other := []library.Place{{Key: library.KeyOf(library.SoundCloud, "2"), Cover: "https://i1.sndcdn.com/b-t500x500.jpg"}}
	if _, err := s.Path(t.Context(), place); err != nil {
		t.Fatal(err)
	}
	off := true
	s.May = func(site string) bool { return !off || site != "i1.sndcdn.com" }
	if _, err := s.Path(t.Context(), place); err != nil {
		t.Errorf("the one that is here: %v", err)
	}
	if _, err := s.Path(t.Context(), other); !errors.Is(err, ErrNone) || len(w.asked) != 1 {
		t.Errorf("%v, asked %v", err, w.asked)
	}
	off = false
	if _, err := s.Path(t.Context(), other); err != nil || len(w.asked) != 2 {
		t.Errorf("again: %v, asked %v", err, w.asked)
	}
}

// Here answers only as Path would, and never past a picture that has to be
// fetched.
func TestHere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		up := true
		s, w := shelf(t, func(address string) (int, []byte) {
			switch {
			case !up:
				return 0, nil
			case strings.HasSuffix(address, "none.png"):
				return 404, nil
			}
			return 200, painted(20, 20)
		})
		a, b, none := at("https://i1.sndcdn.com/a.png")[0], at("https://i1.sndcdn.com/b.png")[0], at("https://i1.sndcdn.com/none.png")[0]
		away := at("https://i2.sndcdn.com/away.png")[0]
		here := func(want string, ok bool, places ...library.Place) {
			t.Helper()
			asked := len(w.asked)
			if path, is := s.Here(places); path != want || is != ok || len(w.asked) != asked {
				t.Errorf("%q, %v", path, is)
			}
		}
		kept, err := s.Path(t.Context(), []library.Place{b})
		if err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		os.Chtimes(kept, old, old)
		here(kept, true, b)
		if i, err := os.Stat(kept); err != nil || !i.ModTime().After(old) {
			t.Errorf("it isn't marked as looked at: %v", err)
		}
		here("", false, a, b) // the first one's picture may be another
		here(kept, true, library.Place{Key: "soundcloud:2"}, b, a)
		here("", true)
		// One that is known to have none for now is passed over, as by Path.
		s.Path(t.Context(), []library.Place{none})
		up = false
		s.Path(t.Context(), []library.Place{away})
		here("", true, none, away)
		here(kept, true, none, away, b)
		here("", false, none, a, b)
		time.Sleep(awayFor + time.Second)
		here("", false, away, b)
		// What may not be fetched is passed over, but shown if it is here.
		s.May = func(string) bool { return false }
		here(kept, true, a, b)
		here(kept, true, b, a)
		here("", true, a)
		s.May = nil
		// One that is under way is waited for.
		up = true
		s.client.Transport.(*web).do = func(string) (int, []byte) { time.Sleep(time.Second); return 200, painted(20, 20) }
		var all sync.WaitGroup
		all.Go(func() { s.Path(t.Context(), []library.Place{a}) })
		synctest.Wait()
		here("", false, a, b)
		all.Wait()
	})
}
