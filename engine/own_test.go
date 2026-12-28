package engine

// The own backend at its interface: a Player over it, the system's ffmpeg
// (or a stand-in that records what it was given and runs it), a stand-in
// HTTPS service serving streams made from one chirp, and the fake sound
// device. What the device got is compared with the chirp itself: exactly for
// a WAV file, by correlation for the lossy forms.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"afloat/internal/patient"
	"afloat/internal/testpath"
)

var fix struct {
	once       sync.Once
	dir        string
	err        error
	ref, short [][2]float64 // src.wav and short.wav as samples
	mu         sync.Mutex
	refs       map[string][][2]float64
}

func TestMain(m *testing.M) {
	if isAddOn() {
		return
	}
	retryWait = 10 * time.Millisecond   // the product waits a second
	lingerWait = 300 * time.Millisecond // the product reads a stopped request for 2 s
	code := m.Run()
	if fix.dir != "" {
		os.RemoveAll(fix.dir)
	}
	os.Exit(code)
}

// Keep even the AAC encoder's opening transient below the limiter: these
// fixtures check decoded frames for exact identity, not gain reduction.
const chirp = "aevalsrc=0.25*sin(2*PI*(300*t+20*t*t))|0.25*sin(2*PI*(450*t+15*t*t)):s=44100:d="

// fixtures makes, once, the streams the stand-in serves: a 24 s chirp as
// WAV, MP3 with an ID3 tag, Ogg Opus, and HLS of fragmented MP4 (AAC), of
// MPEG-TS (MP3) with AES-128 keys, and of one file by byte ranges (and the
// fMP4 one naming its header before every piece); and the 3 s chirp as HLS
// of fragmented MP4 (AAC) in 1 s pieces.
func fixtures(t *testing.T) string {
	t.Helper()
	fix.once.Do(func() { fix.err = makeFixtures() })
	if fix.err != nil {
		t.Fatal(fix.err)
	}
	return fix.dir
}

func makeFixtures() error {
	dir, err := os.MkdirTemp("", "afloat-own-fixtures-")
	if err != nil {
		return err
	}
	fix.dir, fix.refs = dir, map[string][][2]float64{}
	for name, body := range map[string]string{
		"key.bin":         "0123456789abcdef",
		"keyinfo":         "key.bin\n" + filepath.Join(dir, "key.bin") + "\n",
		"master.m3u8":     "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=160000,CODECS=\"mp4a.40.2\"\nfm.m3u8\n",
		"opus.m3u8":       "#EXTM3U\n#EXT-X-TARGETDURATION:24\n#EXTINF:24.0,\nsrc.opus\n#EXT-X-ENDLIST\n",
		"sample-aes.m3u8": "#EXTM3U\n#EXT-X-KEY:METHOD=SAMPLE-AES,URI=\"key.bin\"\n#EXTINF:4.0,\nfm0.m4s\n#EXT-X-ENDLIST\n",
		"local.m3u8":      "#EXTM3U\n#EXTINF:4.0,\nfile:///etc/passwd\n#EXT-X-ENDLIST\n",
		"bad.m3u8":        "not a playlist\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			return err
		}
	}
	hls := func(name string, extra ...string) []string {
		return append(append([]string{"-i", "src.wav"}, extra...), "-f", "hls", "-hls_time", "4", "-hls_playlist_type", "vod", name)
	}
	ffmpeg := func(args []string) error {
		cmd := exec.Command(testpath.FFmpeg, append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("making fixtures: ffmpeg %q: %v: %s", args, err, out)
		}
		return nil
	}
	// The sources first, then the forms made of them, each step at once.
	for _, step := range [][][]string{{
		{"-f", "lavfi", "-i", chirp + "24", "-c:a", "pcm_s16le", "src.wav"},
		{"-f", "lavfi", "-i", chirp + "3", "-c:a", "pcm_s16le", "short.wav"},
	}, {
		hls("fm.m3u8", "-c:a", "aac", "-b:a", "160k", "-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", "fm-init.mp4", "-hls_segment_filename", "fm%d.m4s"),
		hls("ts.m3u8", "-c:a", "libmp3lame", "-b:a", "160k", "-hls_key_info_file", "keyinfo", "-hls_segment_filename", "ts%d.ts"),
		hls("bytes.m3u8", "-c:a", "aac", "-b:a", "160k", "-hls_segment_type", "fmp4", "-hls_flags", "single_file"),
		{"-i", "src.wav", "-c:a", "libmp3lame", "-b:a", "160k", "-id3v2_version", "3", "-metadata", "title=chirp", "src.mp3"},
		{"-i", "src.wav", "-c:a", "libopus", "-b:a", "160k", "src.opus"},
		{"-f", "lavfi", "-i", "aevalsrc=1.5*sin(2*PI*440*t)|1.5*sin(2*PI*440*t):s=44100:d=3", "-c:a", "aac", "-b:a", "256k", "loud.m4a"},
		{"-i", "short.wav", "-c:a", "aac", "-b:a", "160k", "-f", "hls", "-hls_time", "1", "-hls_playlist_type", "vod",
			"-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", "sfm-init.mp4", "-hls_segment_filename", "sfm%d.m4s", "sfm.m3u8"},
	}} {
		errs := make([]error, len(step))
		var wg sync.WaitGroup
		for i, args := range step {
			wg.Go(func() { errs[i] = ffmpeg(args) })
		}
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			return err
		}
	}
	if err := encryptHLS(dir); err != nil {
		return err
	}
	// rmap.m3u8: fm.m3u8 with its header named again before every piece.
	fm, err := os.ReadFile(filepath.Join(dir, "fm.m3u8"))
	if err != nil {
		return err
	}
	var rmap []string
	for line := range strings.Lines(string(fm)) {
		if strings.HasPrefix(line, "#EXTINF") {
			rmap = append(rmap, "#EXT-X-MAP:URI=\"fm-init.mp4\"\n")
		}
		rmap = append(rmap, line)
	}
	if err := os.WriteFile(filepath.Join(dir, "rmap.m3u8"), []byte(strings.Join(rmap, "")), 0o600); err != nil {
		return err
	}
	if fix.ref, err = samplesOf(filepath.Join(dir, "src.wav")); err == nil {
		fix.short, err = samplesOf(filepath.Join(dir, "short.wav"))
	}
	return err
}

// encryptHLS makes enc.m3u8: fm.m3u8 with its header piece and pieces
// encrypted by AES-128 under key.bin and an IV, the key named before the
// header piece.
func encryptHLS(dir string) error {
	text, err := os.ReadFile(filepath.Join(dir, "fm.m3u8"))
	if err != nil {
		return err
	}
	key, _ := os.ReadFile(filepath.Join(dir, "key.bin"))
	block, _ := aes.NewCipher(key)
	iv := []byte("0123456789abcdef")
	var out []string
	for _, line := range strings.Split(string(text), "\n") {
		name := line
		if v, ok := strings.CutPrefix(line, "#EXT-X-MAP:URI="); ok {
			name = strings.Trim(v, `"`)
			out = append(out, `#EXT-X-KEY:METHOD=AES-128,URI="key.bin",IV=0x30313233343536373839616263646566`)
			line = `#EXT-X-MAP:URI="enc-` + name + `"`
		} else if line == "" || strings.HasPrefix(line, "#") {
			out = append(out, line)
			continue
		} else {
			line = "enc-" + line
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		pad := aes.BlockSize - len(data)%aes.BlockSize
		data = append(data, bytes.Repeat([]byte{byte(pad)}, pad)...)
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(data, data)
		if err := os.WriteFile(filepath.Join(dir, "enc-"+name), data, 0o600); err != nil {
			return err
		}
		out = append(out, line)
	}
	return os.WriteFile(filepath.Join(dir, "enc.m3u8"), []byte(strings.Join(out, "\n")), 0o600)
}

func samplesOf(path string) ([][2]float64, error) {
	args := []string{"-nostdin", "-loglevel", "error", "-i", path, "-f", "f32le", "-ar", "44100", "-ac", "2", "-"}
	if strings.HasSuffix(path, ".m3u8") {
		args = append([]string{"-allowed_extensions", "ALL"}, args...)
	}
	out, err := exec.Command(testpath.FFmpeg, args...).Output()
	s := make([][2]float64, len(out)/8)
	for i := range s {
		s[i] = [2]float64{sample(out[8*i:]), sample(out[8*i+4:])}
	}
	return s, err
}

// stand is the stand-in service: the fixtures (with ranges), /r/<name>
// redirecting to <name>, /norange/<name> without ranges; a hook may answer
// first. It records every request.
type stand struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []*http.Request
	hook func(w http.ResponseWriter, r *http.Request) bool
}

func newStand(t *testing.T, dir string) *stand {
	s := &stand{}
	files := http.FileServer(http.Dir(dir))
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.Clone(context.Background()))
		hook := s.hook
		s.mu.Unlock()
		if hook != nil && hook(w, r) {
			return
		}
		if name, ok := strings.CutPrefix(r.URL.Path, "/r/"); ok {
			http.Redirect(w, r, "/"+name+"?"+r.URL.RawQuery, http.StatusFound)
		} else if name, ok := strings.CutPrefix(r.URL.Path, "/norange/"); ok {
			data, _ := os.ReadFile(filepath.Join(dir, name))
			w.Write(data)
		} else {
			files.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *stand) setHook(h func(w http.ResponseWriter, r *http.Request) bool) {
	s.mu.Lock()
	s.hook = h
	s.mu.Unlock()
}

func (s *stand) requests() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*http.Request(nil), s.reqs...)
}

// rangeFrom is where a request's range starts (0: none).
func rangeFrom(r *http.Request) int64 {
	v, _, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Range"), "bytes="), "-")
	n, _ := strconv.ParseInt(v, 10, 64)
	return n
}

// rig is an own backend under a Player, with Commands whose lookup gives
// pages[page] at the stand, ffmpeg the system's, and a record of starts.
type rig struct {
	b   *backend
	f   *fakeDevice
	s   *stand
	p   *Player
	ev  chan Event
	tmp string // TMPDIR

	mu       sync.Mutex
	pages    map[string]string // page → name at the stand, or an address
	length   time.Duration     // what the lookup gives
	lookups  int
	pids     []int
	released int
	gate     chan struct{} // when set, starting ffmpeg waits for it
	programs []string
	mark     int                    // a count of frames heard, for a test's later look
	wrap     func(*backend) Backend // when set, what the Player is given
	speed    float64                // of its device, if not rigSpeed
}

// prepares prepares src behind gen, and has the device go on (standsAt) once
// that is armed. How soon that is TestPreparationIsSoon says.
func (r *rig) prepares(t *testing.T, gen, entry uint64, src Source) {
	t.Helper()
	r.p.Prepare(&Plan{Gen: gen, Entry: entry, Src: src})
	await(t, "the preparation", func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.next != nil })
	r.f.goesOn()
}

const pagePrefix = "https://soundcloud.com/test/"

// rigSpeed is how many times faster than real time a rig's device plays.
const rigSpeed = 10

// newRig makes a rig for a test that runs beside others: its backend has
// Commands of its own, whose environment names its TMPDIR.
func newRig(t *testing.T, edit func(*rig, *Commands)) *rig {
	t.Parallel()
	return makeRig(t, false, edit)
}

// serialRig makes a rig for a test that runs alone: through SetCommands'
// Commands, with this process's environment, and every helper of the
// process counted.
func serialRig(t *testing.T, edit func(*rig, *Commands)) *rig { return makeRig(t, true, edit) }

func makeRig(t *testing.T, serial bool, edit func(*rig, *Commands)) *rig {
	dir := fixtures(t)
	r := &rig{s: newStand(t, dir), ev: make(chan Event, 64), pages: map[string]string{}, tmp: t.TempDir()}
	c := Commands{
		Program: func(name string) (string, []string, error) {
			r.mu.Lock()
			r.programs = append(r.programs, name)
			gate := r.gate
			r.mu.Unlock()
			if gate != nil {
				<-gate
			}
			if name == "ffmpeg" {
				return testpath.FFmpeg, nil, nil
			}
			return "", nil, exec.ErrNotFound
		},
		Started: func(pid int) (func(), error) {
			r.mu.Lock()
			r.pids = append(r.pids, pid)
			r.mu.Unlock()
			return func() { r.mu.Lock(); r.released++; r.mu.Unlock() }, nil
		},
		Lookup: lookedUp(func(ctx context.Context, page string) (string, bool, time.Duration, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.lookups++
			name, ok := r.pages[page]
			if !ok {
				return "", false, 0, errors.New("SoundCloud lookup: HTTP error 404 Not Found")
			}
			if !strings.Contains(name, "://") {
				name = r.s.URL + "/" + name
			}
			return name, strings.Contains(name, ".m3u8"), r.length, nil
		}),
	}
	if !serial {
		c.Env = func() ([]string, func(), error) { return append(os.Environ(), "TMPDIR="+r.tmp), nil, nil }
	}
	if edit != nil {
		edit(r, &c)
	}
	r.b = newBackend()
	if serial {
		t.Setenv("TMPDIR", r.tmp)
		old := ownCommands.Swap(&c)
		t.Cleanup(func() { ownCommands.Store(old) })
	} else {
		r.b.cmds = &c
	}
	r.b.client.Transport.(*http.Transport).TLSClientConfig = r.s.Client().Transport.(*http.Transport).TLSClientConfig
	r.f = &fakeDevice{speed: cmp.Or(r.speed, rigSpeed)}
	attach(r.b, r.f)
	var be Backend = r.b
	if r.wrap != nil {
		be = r.wrap(r.b)
	}
	r.p = New(be, func(e Event) { r.ev <- e })
	r.p.SetPoll(5*time.Millisecond, 5*time.Millisecond, 5*time.Millisecond)
	t.Cleanup(func() {
		// M8: quit leaves no helper, every start recorded and released, no
		// private file.
		r.p.Close()
		if serial { // WaitCommands counts every rig's helpers
			if n := WaitCommands(5 * time.Second); n != 0 {
				t.Errorf("%d helpers still run after Close", n)
			}
		}
		var started, released int
		for over := patient.For(5 * time.Second); ; time.Sleep(time.Millisecond) {
			r.mu.Lock()
			started, released = len(r.pids), r.released
			r.mu.Unlock()
			if started == released || over() {
				break
			}
		}
		if started != released {
			t.Errorf("%d helpers recorded, %d released (reaped)", started, released)
		}
		if left, _ := os.ReadDir(r.tmp); len(left) != 0 {
			t.Errorf("left in TMPDIR: %v", left)
		}
	})
	return r
}

func (r *rig) source(name string, d time.Duration) Source {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.pages[pagePrefix+name]; !ok {
		r.pages[pagePrefix+name] = name
	}
	return Source{Location: pagePrefix + name, Duration: d}
}

// load loads name (24 s) at at.
func (r *rig) load(name string, at time.Duration, paused bool) uint64 {
	return r.p.Load(r.source(name, 24*time.Second), at, paused)
}

func (r *rig) lookupCount() int { r.mu.Lock(); defer r.mu.Unlock(); return r.lookups }

func (r *rig) want(t *testing.T, kind Kind) Event {
	t.Helper()
	select {
	case e := <-r.ev:
		if e.Kind != kind {
			t.Fatalf("event %+v (%v), want kind %d", e, e.Err, kind)
		}
		return e
	case <-patient.Context(t, 15*time.Second).Done():
		t.Fatalf("no event, want kind %d", kind)
	}
	return Event{}
}

// seek asks for seeks to ats in turn, the device reading nothing from the
// stream from before the first until the player has run them: the
// adapter asks for a seek relative to the position it read just before,
// which a read in between moves on, by more at the rig's speed.
func (r *rig) seek(t *testing.T, gen uint64, ats ...time.Duration) {
	t.Helper()
	r.b.out.pass.Lock()
	defer r.b.out.pass.Unlock()
	for _, at := range ats {
		r.p.SeekTo(gen, at)
	}
	await(t, "the seeks to run", func() bool { r.p.mu.Lock(); defer r.p.mu.Unlock(); return !r.p.seekRun })
}

// sound waits until n frames from from on were audible.
func (r *rig) sound(t *testing.T, from, n int) {
	t.Helper()
	got := 0
	await(t, "sound", func() bool {
		more := r.f.heardFrom(from)
		from += len(more)
		got += audible(more)
		return got >= n
	})
}

func framesAt(d time.Duration) int { return int(math.Round(d.Seconds() * sampleRate)) }

// same: a frame heard is a frame of the stream.
func same(h, ref [2]float64) bool {
	return math.Abs(h[0]-ref[0]) <= 2.0/32768 && math.Abs(h[1]-ref[1]) <= 2.0/32768
}

// find is where, from from on, ref[at:at+n] was heard, or -1.
func find(heard [][2]float64, from int, ref [][2]float64, at, n int) int {
	for i := max(from, 0); i+n <= len(heard); i++ {
		k := 0
		for k < n && same(heard[i+k], ref[at+k]) {
			k++
		}
		if k == n {
			return i
		}
	}
	return -1
}

// continuous checks that what was heard from from on, its silence left
// out, is ref from at on, at least n frames of it: nothing skipped, nothing
// played twice.
func continuous(t *testing.T, heard [][2]float64, from int, ref [][2]float64, at, n int) {
	t.Helper()
	quiet := func(s [2]float64) bool { return math.Abs(s[0]) <= 1.0/32768 && math.Abs(s[1]) <= 1.0/32768 }
	k := at
	for i := from; i < len(heard) && k < len(ref); i++ {
		if quiet(heard[i]) {
			continue
		}
		for k < len(ref) && quiet(ref[k]) {
			k++
		}
		if k < len(ref) && !same(heard[i], ref[k]) {
			t.Fatalf("frame %d heard is not frame %d of the stream: %v, want %v (found at %d)", i, k, heard[i], ref[k], find(heard, from, ref, k, 64))
		}
		k++
	}
	if k-at < n {
		t.Fatalf("%d frames of the stream heard from frame %d, want %d", k-at, at, n)
	}
}

// lands checks that what was heard from from on, from its first sound
// after the old track's tail (the stream run on, frame for frame, with any
// silence between) and any silence, is ref from at on: frame for frame
// once the decoder has warmed up (skip frames in), and starting where at
// lies, give or take lo..hi frames of a cold decoder's silent start (or of
// an entry by bytes).
func (r *rig) lands(t *testing.T, from int, ref [][2]float64, at, lo, hi int) {
	t.Helper()
	const skip, n = 4096, 4096
	var heard [][2]float64
	h0, old, tail := 0, 0, from > 0
	onTail := func(s [2]float64) bool { // s is the old track's next frame, or silence
		switch {
		case old < len(ref) && same(s, ref[old]):
			old++
		case s != [2]float64{}:
			return false
		}
		return true
	}
	if tail { // where the old track was: its last sound before from
		pre := r.f.heardFrom(from - 1024)[:1024]
		e := len(pre)
		for e >= 64 && audible(pre[e-64:e]) < 64 {
			e--
		}
		k := 0
		for ; e >= 64 && k+64 <= len(ref) && find(pre[e-64:e], 0, ref, k, 64) != 0; k++ {
		}
		if e < 64 || k+64 > len(ref) {
			t.Fatal("what played before the seek is not the stream")
		}
		old = k + 64
		for _, s := range pre[e:] {
			onTail(s)
		}
	}
	await(t, "the sound", func() bool {
		heard = append(heard, r.f.heardFrom(from+len(heard))...)
		for ; tail && h0 < len(heard); h0++ {
			if tail = onTail(heard[h0]); tail {
				continue
			}
			break
		}
		for ; !tail && h0 < len(heard) && heard[h0] == [2]float64{}; h0++ {
		}
		return !tail && h0 < len(heard) && h0+skip+n <= len(heard)
	})
	for k := max(0, at+skip+lo); k+n <= len(ref) && k <= at+skip+hi; k++ {
		if find(heard[h0+skip:h0+skip+n], 0, ref, k, n) == 0 {
			t.Logf("sound from %d lies %d frames after the start heard", at, k-at-skip)
			return
		}
	}
	t.Fatalf("the sound heard is not the stream from frame %d (±%d..%d)", at, lo, hi)
}

// refOf is the reference for a form: the whole stream decoded by ffmpeg.
func refOf(t *testing.T, name string) [][2]float64 {
	t.Helper()
	fix.mu.Lock()
	defer fix.mu.Unlock()
	if ref, ok := fix.refs[name]; ok {
		return ref
	}
	ref, err := samplesOf(filepath.Join(fix.dir, name))
	if err != nil {
		t.Fatal(err)
	}
	fix.refs[name] = ref
	return ref
}

// M15, M7, M2: every form plays the stream itself, from an offset (never
// its opening first) and after a seek, landing where asked.
func TestOwnFormsPlay(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		lo, hi int // how far the start may lie from the place asked
	}{
		{"src.wav", 0, 0}, {"norange/src.wav", 0, 0}, {"fm.m3u8", 0, 0}, {"r/fm.m3u8", 0, 0},
		{"master.m3u8", 0, 0}, {"ts.m3u8", 0, 0}, {"bytes.m3u8", 0, 0}, {"opus.m3u8", 0, 0}, {"enc.m3u8", 0, 0},
		{"src.mp3", -1152, 1152}, {"norange/src.mp3", 0, 0}, // by its bytes: within a frame
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, nil)
			name := strings.TrimPrefix(strings.TrimPrefix(c.name, "r/"), "norange/")
			if other, ok := map[string]string{"master.m3u8": "fm.m3u8", "enc.m3u8": "fm.m3u8", "opus.m3u8": "src.opus"}[name]; ok {
				name = other
			}
			ref := refOf(t, name)
			gen := r.load(c.name, 7300*time.Millisecond, false)
			r.want(t, Started)
			for i, at := range []time.Duration{7300 * time.Millisecond, 15200 * time.Millisecond} {
				n0 := 0
				if i > 0 {
					n0 = r.f.count()
					r.seek(t, gen, at)
				}
				r.lands(t, n0, ref, framesAt(at), c.lo, c.hi)
			}
		})
	}
}

// M7, M1: seeks land exactly where asked, backward, to zero and fractional
// places; the newest wins and the one it superseded never sounds; a paused
// seek stays silent until the resume; past the end is the natural end.
func TestOwnSeeks(t *testing.T) {
	r := newRig(t, nil)
	gen := r.load("src.wav", 0, false)
	r.want(t, Started)
	r.sound(t, 0, 4096)
	landed := func(n0 int, at time.Duration) {
		t.Helper()
		r.f.awaitFind(t, fmt.Sprintf("sound from %v", at), n0, fix.ref, framesAt(at), 2048)
		if pos, _ := r.b.PositionAndDuration(); pos < at || pos > at+time.Second {
			t.Fatalf("position %v after landing at %v", pos, at)
		}
	}
	for _, at := range []time.Duration{10 * time.Second, 2500 * time.Millisecond, 0, 12345 * time.Millisecond} {
		n0 := r.f.count()
		r.seek(t, gen, at)
		landed(n0, at)
	}
	n0 := r.f.count()
	r.seek(t, gen, 15*time.Second, 5*time.Second)
	landed(n0, 5*time.Second)
	time.Sleep(200 * time.Millisecond)
	if find(r.f.heard(), n0, fix.ref, framesAt(15*time.Second), 256) >= 0 {
		t.Fatal("the superseded seek sounded")
	}

	r.p.SetPaused(true)
	time.Sleep(100 * time.Millisecond)
	n0 = r.f.count()
	r.p.SeekTo(gen, 8*time.Second)
	time.Sleep(300 * time.Millisecond)
	if n := audible(r.f.heard()[n0:]); n != 0 {
		t.Fatalf("%d frames heard while paused", n)
	}
	r.p.SetPaused(false)
	landed(n0, 8*time.Second)

	n0 = r.f.count()
	r.p.SeekTo(gen, 30*time.Second)
	landed(n0, 23*time.Second)
	if e := r.want(t, Ended); e.Err != nil {
		t.Fatalf("seek past the end: %v, want the natural end", e.Err)
	}
}

// M2: a stream started while a pause is wanted starts paused, then plays
// from its start.
func TestOwnPausedStart(t *testing.T) {
	r := newRig(t, nil)
	r.load("src.wav", 0, true)
	r.want(t, Started)
	time.Sleep(300 * time.Millisecond)
	if n := audible(r.f.heard()); n != 0 || !r.b.IsPaused() {
		t.Fatalf("%d frames heard, paused %v", n, r.b.IsPaused())
	}
	// M17: what is fetched ahead while it waits is bounded, and stops: a few
	// ranges of a 4 MB file.
	n := len(r.s.requests())
	time.Sleep(700 * time.Millisecond)
	if again := len(r.s.requests()); again != n || n > 6 {
		t.Fatalf("%d, then %d ranges of %d bytes fetched while paused", n, again, rangeBlock)
	}
	r.p.SetPaused(false)
	r.sound(t, 0, sampleRate)
	continuous(t, r.f.heard(), 0, fix.ref, 0, sampleRate)
}

// M6: a refused address (before the first sound, while playing, during a
// seek), a cut connection or a decoder that dies continue at the same
// place, a refusal after a fresh lookup; meanwhile the position stands
// (D7). Exhausted, the load fails with the cause's words (M14).
func TestOwnRecovery(t *testing.T) {
	t.Parallel()
	refuse := func(cond func(*http.Request) bool) func(http.ResponseWriter, *http.Request) bool {
		var done atomic.Bool
		return func(w http.ResponseWriter, req *http.Request) bool {
			if cond(req) && done.CompareAndSwap(false, true) {
				http.Error(w, "no", http.StatusForbidden)
				return true
			}
			return false
		}
	}
	far := func(req *http.Request) bool { return rangeFrom(req) >= 512<<10 }
	for _, c := range []struct {
		name    string
		lookups int
		before  func(*rig)
		during  func(*testing.T, *rig, uint64)
	}{
		{"refused before sound", 2, func(r *rig) { r.s.setHook(refuse(func(*http.Request) bool { return true })) }, nil},
		{"refused while playing", 2, nil, func(t *testing.T, r *rig, _ uint64) { r.s.setHook(refuse(far)) }},
		{"cut while playing", 1, nil, func(t *testing.T, r *rig, _ uint64) {
			var done atomic.Bool
			r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
				if !far(req) || !done.CompareAndSwap(false, true) {
					return false
				}
				w.Header().Set("Content-Length", strconv.Itoa(rangeBlock))
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/*", rangeFrom(req), rangeFrom(req)+rangeBlock-1))
				w.WriteHeader(http.StatusPartialContent)
				w.Write(make([]byte, 0)) // headers out; then a part of the body
				f, _ := os.Open(filepath.Join(fix.dir, "src.wav"))
				defer f.Close()
				f.Seek(rangeFrom(req), io.SeekStart)
				io.CopyN(w, f, 100_001)
				w.(http.Flusher).Flush()
				panic(http.ErrAbortHandler)
			})
		}},
		{"decoder died", 1, nil, func(t *testing.T, r *rig, _ uint64) {
			r.mu.Lock()
			pid := r.pids[len(r.pids)-1]
			r.gate = make(chan struct{})
			r.mu.Unlock()
			if p, err := os.FindProcess(pid); err == nil {
				p.Kill()
			}
			await(t, "the recovery to wait", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.programs) == 2 })
			time.Sleep(100 * time.Millisecond)
			pos, _ := r.b.PositionAndDuration()
			n := r.f.count()
			time.Sleep(300 * time.Millisecond)
			if again, _ := r.b.PositionAndDuration(); again != pos || audible(r.f.heard()[n:]) != 0 {
				t.Fatalf("position %v then %v during the recovery", pos, again)
			}
			r.mu.Lock()
			close(r.gate)
			r.gate = nil
			r.mu.Unlock()
		}},
		{"refused during a seek", 2, nil, func(t *testing.T, r *rig, gen uint64) {
			r.s.setHook(refuse(func(req *http.Request) bool { return rangeFrom(req) == 0 }))
			r.mark = r.f.count()
			r.seek(t, gen, 0)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, nil)
			if c.before != nil {
				c.before(r)
			}
			gen := r.load("src.wav", 0, false)
			r.want(t, Started)
			r.sound(t, 0, sampleRate/2)
			if c.during != nil {
				c.during(t, r, gen)
			}
			r.sound(t, 0, 4*sampleRate)
			if c.name == "refused during a seek" {
				n := find(r.f.heard(), r.mark, fix.ref, 0, 4096)
				if n < 0 {
					t.Fatal("the seek did not land")
				}
				continuous(t, r.f.heard(), n, fix.ref, 0, 2*sampleRate)
			} else {
				continuous(t, r.f.heard(), 0, fix.ref, 0, 4*sampleRate-deviceFrames)
			}
			if n := r.lookupCount(); n != c.lookups {
				t.Fatalf("%d lookups, want %d", n, c.lookups)
			}
			select {
			case e := <-r.ev:
				t.Fatalf("event %+v (%v)", e, e.Err)
			default:
			}
		})
	}
	for _, c := range []struct {
		name string
		kind Kind
		seek bool
	}{{"exhausted while playing", Ended, false}, {"exhausted during a seek", Failed, true}} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, nil)
			gen := r.load("src.wav", 0, false)
			r.want(t, Started)
			r.sound(t, 0, sampleRate/4)
			r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
				if c.seek || rangeFrom(req) >= 512<<10 {
					http.Error(w, "no", http.StatusForbidden)
					return true
				}
				return false
			})
			if c.seek {
				r.p.SeekTo(gen, 5*time.Second)
			}
			e := r.want(t, c.kind)
			if e.Err == nil || !strings.Contains(strings.ToLower(e.Err.Error()), "http error 403") {
				t.Fatalf("error %v, want the refusal's words", e.Err)
			}
		})
	}
}

// M9, M10, M15: yt-dlp is asked only when the own lookup does not
// understand the answer; its address, headers and cookies are used as
// today's rules allow.
func TestOwnYTDLFallback(t *testing.T) {
	var log string
	r := newRig(t, func(r *rig, c *Commands) {
		log = filepath.Join(filepath.Dir(r.tmp), "ytdl.log")
		script := filepath.Join(filepath.Dir(r.tmp), "yt-dlp")
		os.WriteFile(script, []byte(ytdlScript(log, r.s.URL+"/r/ts.m3u8?sig=CANARY-ADDR")), 0o700)
		c.Program = func(name string) (string, []string, error) {
			if name == "yt-dlp" {
				return viaShell(script)
			}
			return testpath.FFmpeg, nil, nil
		}
		understood := inParts(c.Lookup)
		c.Lookup = lookedUp(func(ctx context.Context, page string) (string, bool, time.Duration, error) {
			if strings.HasSuffix(page, "/odd") {
				return "", false, 0, fmt.Errorf("SoundCloud lookup: %w", ErrLookupNotUnderstood)
			}
			if strings.HasSuffix(page, "/refused") {
				return "", false, 0, errors.New("SoundCloud lookup: HTTP error 404 Not Found")
			}
			return understood(ctx, page)
		})
	})
	r.p.Load(r.source("refused", 0), 0, false)
	if e := r.want(t, Failed); !strings.Contains(e.Err.Error(), "404") {
		t.Fatalf("error %v", e.Err)
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("yt-dlp ran for a lookup that was not misunderstood")
	}
	r.p.Load(r.source("odd", 24*time.Second), 0, false)
	r.want(t, Started)
	r.sound(t, 0, 3*4096)
	r.lands(t, 0, refOf(t, "ts.m3u8"), 0, 0, 1152)
	for _, req := range r.s.requests() {
		if req.Header.Get("X-Canary") != "CANARY-HEADER" || req.Header.Get("Cookie") != "c=CANARY-COOKIE" ||
			req.Header.Get("Authorization") != "" || req.Header.Get("Referer") != "" {
			t.Fatalf("request for %s with headers %v", req.URL.Path, req.Header)
		}
	}
}

// ytdlScript is a yt-dlp stand-in that records its arguments, standard
// input and batch file, and answers address with a header and cookies; it
// fails, its message full of secrets, when the batch file names a page
// ending in /fail.
// viaShell is how a rig runs a script it wrote: through /bin/sh, since a
// file just written may not be run itself while another test's start is
// between fork and exec (ETXTBSY).
func viaShell(script string) (string, []string, error) { return "/bin/sh", []string{script}, nil }

func ytdlScript(log, address string) string {
	answer := `{"url": "` + address + `", "protocol": "m3u8_native", "duration": 24, ` +
		`"http_headers": {"X-Canary": "CANARY-HEADER", "Authorization": "OAuth CANARY-TOKEN"}, ` +
		`"cookies": "c=CANARY-COOKIE; Domain=127.0.0.1; Path=/; s=CANARY-SECURE; Domain=127.0.0.1; Path=/; Secure"}`
	return "#!/bin/sh\nfor a; do last=$a; done\n" +
		"{ printf 'arg %s\\n' \"$@\"; printf 'stdin '; cat; echo \"batch $(stat -c %a \"$last\") $(cat \"$last\")\"; } >> " + filepath.ToSlash(log) + "\n" +
		"case $(cat \"$last\") in *fail) echo \"ERROR: " + address + " CANARY-TOKEN refused\" >&2; echo 'cookie CANARY-COOKIE at /p?sig=CANARY-ADDR' >&2; exit 1;; esac\n" +
		"echo '" + answer + "'\n"
}

// Check 6, D5, M10: the decoder is given no address, header, cookie or
// token, in its arguments, environment or any file it has open, for an own
// lookup and for a yt-dlp answer with headers and cookies; no error, log
// line or event carries any of them, nor what yt-dlp says when it fails.
func TestOwnSecretsStayInTheProcess(t *testing.T) {
	var decLog, ytLog string
	r := newRig(t, func(r *rig, c *Commands) {
		dir := filepath.Dir(r.tmp)
		decLog, ytLog = filepath.ToSlash(filepath.Join(dir, "decoder.log")), filepath.ToSlash(filepath.Join(dir, "ytdl.log"))
		spy := filepath.Join(dir, "ffmpeg")
		os.WriteFile(spy, []byte("#!/bin/sh\n{ printf 'arg %s\\n' \"$@\"; env; for f in /proc/$$/fd/*; do l=$(readlink \"$f\"); echo \"fd $l\";"+
			" [ -f \"$l\" ] && [ \"$l\" != "+decLog+" ] && cat \"$l\"; done; } >> "+decLog+"\nexec "+testpath.FFmpeg+" \"$@\"\n"), 0o700)
		ytdl := filepath.Join(dir, "yt-dlp")
		os.WriteFile(ytdl, []byte(ytdlScript(ytLog, r.s.URL+"/r/ts.m3u8?sig=CANARY-ADDR")), 0o700)
		c.Program = func(name string) (string, []string, error) {
			return viaShell(map[string]string{"ffmpeg": spy, "yt-dlp": ytdl}[name])
		}
		understood := inParts(c.Lookup)
		c.Lookup = lookedUp(func(ctx context.Context, page string) (string, bool, time.Duration, error) {
			if strings.Contains(page, "/yt") {
				return "", false, 0, fmt.Errorf("SoundCloud lookup: %w", ErrLookupNotUnderstood)
			}
			return understood(ctx, page)
		})
	})
	r.pages[pagePrefix+"own"] = "r/ts.m3u8?sig=CANARY-ADDR"
	var said strings.Builder
	report := func(e Event) {
		fmt.Fprintf(&said, "%+v %v\n", e, e.Err)
	}
	for _, page := range []string{"own", "yt"} {
		r.p.Load(r.source(page, 24*time.Second), 3*time.Second, false)
		e := r.want(t, Started)
		report(e)
		n := r.f.count()
		r.sound(t, n, sampleRate/2)
	}
	// Failures: every media request refused; yt-dlp failing with secrets in
	// its message.
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		http.Error(w, "CANARY-ADDR refused", http.StatusForbidden)
		return true
	})
	for _, page := range []string{"own", "yt", "yt/fail"} {
		r.p.Load(r.source(page, 24*time.Second), 0, false)
		e := r.want(t, Failed)
		report(e)
	}
	r.p.Stop()
	decoder, _ := os.ReadFile(decLog)
	ytdl, _ := os.ReadFile(ytLog)
	os.Remove(decLog)
	os.Remove(ytLog)
	if !strings.Contains(string(decoder), "arg pipe:0") || runtime.GOOS != "windows" && !strings.Contains(string(decoder), "fd pipe:") {
		t.Fatalf("the decoder's record: %s", decoder)
	}
	if strings.Contains(string(decoder), "CANARY") {
		t.Fatalf("the decoder was given a secret: %s", decoder)
	}
	if strings.Contains(said.String(), "CANARY") || strings.Contains(said.String(), "127.0.0.1") {
		t.Fatalf("events carry a secret: %s", said.String())
	}
	if !strings.Contains(said.String(), "http error 403") && !strings.Contains(said.String(), "HTTP error 403") {
		t.Fatalf("events: %s", said.String())
	}
	for _, line := range strings.Split(string(ytdl), "\n") {
		if strings.HasPrefix(line, "arg ") && strings.Contains(line, "CANARY") {
			t.Fatalf("yt-dlp's arguments hold a secret: %s", line)
		}
		if strings.HasPrefix(line, "batch ") && !strings.HasPrefix(line, "batch 600 "+pagePrefix+"yt") && (runtime.GOOS != "windows" || !strings.HasSuffix(line, " "+pagePrefix+"yt") && !strings.HasSuffix(line, " "+pagePrefix+"yt/fail")) {
			t.Fatalf("yt-dlp's batch file: %s", line)
		}
	}
	if !strings.Contains(string(ytdl), "batch ") {
		t.Fatalf("yt-dlp wasn't asked: %s", ytdl)
	}
}

// M14, M15, M16: what fails keeps the words that tell why; a form not
// understood or an address not allowed fails plainly.
func TestOwnFailuresKeepTheirWords(t *testing.T) {
	t.Parallel()
	status := func(code int) func(w http.ResponseWriter, req *http.Request) bool {
		return func(w http.ResponseWriter, req *http.Request) bool {
			http.Error(w, "no", code)
			return true
		}
	}
	for _, c := range []struct {
		name, page string
		at         time.Duration
		hook       func(w http.ResponseWriter, req *http.Request) bool
		words      string
	}{
		{"missing", "gone.m3u8", 0, nil, "http error 404"},
		{"gone", "src.wav", 0, status(http.StatusGone), "http error 410"},
		{"too many", "src.wav", 0, status(http.StatusTooManyRequests), "http error 429"},
		{"server", "fm.m3u8", 0, status(http.StatusServiceUnavailable), "http error 503"},
		{"refused connection", "https://127.0.0.1:1/src.wav", 0, nil, "connection refused"},
		{"plain http", "http://127.0.0.1:1/src.wav", 0, nil, "not an https address"},
		{"redirect to http", "r/src.wav", 0, func(w http.ResponseWriter, req *http.Request) bool {
			if strings.HasPrefix(req.URL.Path, "/r/") {
				http.Redirect(w, req, "http://127.0.0.1:1/src.wav", http.StatusFound)
				return true
			}
			return false
		}, "not allowed"},
		{"local piece", "local.m3u8", 0, nil, "not allowed"},
		{"not a playlist", "bad.m3u8", 0, nil, "not a playlist"},
		{"sample-encrypted", "sample-aes.m3u8", 0, nil, "encrypted-only"},
		{"already over", "src.wav", 30 * time.Second, nil, "EOF"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, nil)
			r.s.setHook(c.hook)
			r.pages[pagePrefix+c.name] = c.page
			r.p.Load(Source{Location: pagePrefix + c.name}, c.at, false)
			e := r.want(t, Failed)
			if !strings.Contains(strings.ToLower(e.Err.Error()), strings.ToLower(c.words)) || c.words == "EOF" && !errors.Is(e.Err, io.EOF) {
				t.Fatalf("error %q, want %q", e.Err, c.words)
			}
			if strings.Contains(e.Err.Error(), "127.0.0.1") {
				t.Fatalf("error %q holds the address", e.Err)
			}
			if why := WhyOf(e.Err); (why == Locked) != (c.words == "encrypted-only") {
				t.Fatalf("error %q is %d", e.Err, why)
			}
			if n := audible(r.f.heard()); n != 0 {
				t.Fatalf("%d frames heard", n)
			}
		})
	}
}

// The next track is armed within a second, of the five it has (prepLead): on a
// busy computer in one of ten tries.
func TestPreparationIsSoon(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"src.wav", "fm.m3u8"} {
		for try := 1; ; try++ {
			r := makeRig(t, false, nil)
			r.f.standsAt(sampleRate)
			gen := r.p.Load(r.source("short.wav", 3*time.Second), 0, false)
			r.want(t, Started)
			asked := time.Now()
			r.prepares(t, gen, 2, r.source(name, 24*time.Second))
			d := time.Since(asked)
			r.p.Close()
			if d <= time.Second {
				break
			}
			if try == 10 {
				t.Fatalf("%s: prepared %v after it was asked for, and not within a second in %d tries", name, d, try)
			}
		}
	}
}

// M4, D8: the prepared track follows a natural end without a gap and is
// opened once; a failed preparation falls through to the end.
func TestOwnGapless(t *testing.T) {
	r := newRig(t, nil)
	r.f.standsAt(sampleRate)
	gen := r.p.Load(r.source("short.wav", 3*time.Second), 0, false)
	r.want(t, Started)
	r.prepares(t, gen, 2, r.source("src.wav", 24*time.Second))
	e := r.want(t, Advanced)
	if e.From != gen || e.Final < 2900*time.Millisecond || e.Final > 3100*time.Millisecond {
		t.Fatalf("switch %+v", e)
	}
	r.sound(t, 0, 4*sampleRate)
	heard := r.f.heard()
	end := find(heard, 0, fix.short, len(fix.short)-4096, 4096)
	if end < 0 || find(heard, end+4096, fix.ref, 0, 4096) != end+4096 {
		t.Fatal("the next track did not follow the end without a gap")
	}
	continuous(t, heard, 0, fix.short, 0, len(fix.short))
	opened := 0
	for _, req := range r.s.requests() {
		if req.URL.Path == "/src.wav" && rangeFrom(req) == 0 {
			opened++
		}
	}
	if opened != 1 {
		t.Fatalf("the prepared track was opened %d times", opened)
	}

	gen = r.p.Load(r.source("short.wav", 3*time.Second), 0, false)
	r.want(t, Started)
	r.p.Prepare(&Plan{Gen: gen, Entry: 3, Src: Source{Location: pagePrefix + "missing", Duration: time.Minute}})
	if e := r.want(t, Ended); e.Err != nil || e.Gen != gen {
		t.Fatalf("end %+v (%v), want the natural end", e, e.Err)
	}
}

// M5: a track shorter than listed ends naturally once a fresh lookup
// confirms it; an excerpt ends at its looked-up length.
func TestOwnLength(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		listed  time.Duration
		looked  time.Duration
		lookups int
	}{{"shorter than listed", time.Minute, 10 * time.Second, 2}, {"excerpt", time.Minute, 3 * time.Second, 1}} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, nil)
			r.length = c.looked
			r.p.Load(r.source("short.wav", c.listed), 0, false)
			r.want(t, Started)
			e := r.want(t, Ended)
			if e.Err != nil || e.Final < 2900*time.Millisecond || e.Length != e.Final {
				t.Fatalf("end %+v (%v), want the natural end at 3 s", e, e.Err)
			}
			if n := r.lookupCount(); n != c.lookups {
				t.Fatalf("%d lookups, want %d", n, c.lookups)
			}
		})
	}
}

// M11: the look-ahead's lookup is taken by the open of its page; one too old
// is looked up again, silently.
func TestOwnLookAhead(t *testing.T) {
	r := newRig(t, nil)
	gen := r.load("src.wav", 0, false)
	r.want(t, Started)
	for _, c := range []struct {
		page string
		old  bool
		want int // lookups the open adds
	}{{"fm.m3u8", false, 0}, {"ts.m3u8", true, 1}} {
		r.source(c.page, 24*time.Second)
		base := r.lookupCount()
		if !r.p.LookAhead(gen, pagePrefix+c.page) {
			t.Fatal("look-ahead not taken")
		}
		await(t, "the look-ahead", func() bool { return r.lookupCount() == base+1 })
		time.Sleep(20 * time.Millisecond)
		if c.old {
			r.b.lookMu.Lock()
			r.b.look.at = time.Now().Add(-lookAheadLifetime - time.Second)
			r.b.lookMu.Unlock()
		}
		gen = r.load(c.page, 0, false)
		r.want(t, Started)
		if n := r.lookupCount() - base - 1; n != c.want {
			t.Fatalf("%s: the open looked up %d times, want %d", c.page, n, c.want)
		}
	}
}

// M12: nothing opens the audio output until something plays; what was set
// before then holds. An output that fails to open fails that play, before
// any request, and the next play opens it again.
func TestOwnOutputOpensOnFirstPlay(t *testing.T) {
	r := newRig(t, nil)
	open, opens := r.b.out.open, 0
	r.b.out.open = func() (device, error) {
		if opens++; opens == 1 {
			return nil, errors.New("no output there")
		}
		return open()
	}
	r.p.SetVolume(-12)
	r.p.SetEQ("bass boost")
	r.p.SetEven(true)
	r.p.Stop()
	r.p.SetPaused(true)
	time.Sleep(50 * time.Millisecond)
	if opens != 0 {
		t.Fatalf("the output opened %d times with nothing played", opens)
	}
	r.load("src.wav", 0, false)
	if e := r.want(t, Failed); !strings.Contains(e.Err.Error(), "audio output unavailable: no output there") {
		t.Fatalf("error %v", e.Err)
	}
	if n := len(r.s.requests()); n != 0 {
		t.Fatalf("%d requests with no output to play on", n)
	}
	r.load("src.wav", 0, false)
	r.want(t, Started)
	r.sound(t, 0, sampleRate/10)
	if band := math.Float64frombits(r.b.eqBands[0].Load()); opens != 2 || r.p.Volume() != -12 || band != 8 || !r.b.even.Load() {
		t.Fatalf("%d opens, volume %v, band 0 %v, even %v: want what was set before", opens, r.p.Volume(), band, r.b.even.Load())
	}
}

// M12: volume and EQ keep their ranges.
func TestOwnVolumeEQ(t *testing.T) {
	r := newRig(t, nil)
	for _, c := range []struct{ set, want float64 }{{20, MaxVolume}, {-90, MinVolume}, {-3, -3}} {
		if r.b.SetVolume(c.set); r.b.Volume() != c.want {
			t.Fatalf("volume %v gave %v", c.set, r.b.Volume())
		}
	}
	r.b.SetEQBand(2, 30)
	r.b.SetEQBand(10, 3)
	if got := math.Float64frombits(r.b.eqBands[2].Load()); got != 12 {
		t.Fatalf("band gain %v", got)
	}
}

// Lifted: TestParseResolvedRefuses, TestParseResolvedHeaders,
// TestScopedCookies, TestRedaction (resolve_test.go).
func TestOwnResolvedAnswer(t *testing.T) {
	for name, out := range map[string]string{
		"nothing":       "",
		"two streams":   `{"url": "https://a/x", "protocol": "https"}` + "\n" + `{"url": "https://a/y", "protocol": "https"}`,
		"not JSON":      "https://a/x",
		"no address":    `{"protocol": "https"}`,
		"a file":        `{"url": "file:///etc/passwd", "protocol": "https"}`,
		"a flag":        `{"url": "-i", "protocol": "https"}`,
		"no host":       `{"url": "https:///x", "protocol": "https"}`,
		"a space":       `{"url": "https://a/x y", "protocol": "https"}`,
		"a line break":  `{"url": "https://a/x\r\n-y", "protocol": "https"}`,
		"other proto":   `{"url": "https://a/x", "protocol": "rtmp"}`,
		"dash segments": `{"url": "https://a/x", "protocol": "http_dash_segments"}`,
	} {
		src, err := parseResolved(out, time.Now())
		if err == nil {
			t.Errorf("%s: accepted (%v)", name, src)
		} else if strings.Contains(err.Error(), "passwd") || strings.Contains(err.Error(), "https://a") {
			t.Errorf("%s: the error holds the address: %v", name, err)
		}
	}
	src, err := parseResolved(`{"url": "https://cdn.example/a.m3u8?Signature=S", "protocol": "m3u8_native", `+
		`"http_headers": {"User-Agent": "UA/1", "Accept": "*/*", "Authorization": "OAuth T", "cookie": "a=1", "Host": "evil", `+
		`"X-Bad": "v\r\nX-Injected: 1", "Bad Name": "v", "Sec-Fetch-Mode": "navigate"}, "duration": 157.76}`, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(src.header) != "map[Accept:[*/*] Sec-Fetch-Mode:[navigate] User-Agent:[UA/1]]" ||
		src.length != 157760*time.Millisecond || !src.hls {
		t.Fatalf("headers %v, length %v, HLS %v", src.header, src.length, src.hls)
	}
	if s := fmt.Sprintf("%v %+v %#v %s", src, src, src, src); strings.Contains(s, "cdn.example") || strings.Contains(s, "UA/1") {
		t.Fatalf("printed source: %s", s)
	}

	u, _ := http.NewRequest("GET", "https://cf-media.sndcdn.com/abc/stream.mp3?Policy=P", nil)
	raw := strings.Join([]string{
		"a=1; Domain=.sndcdn.com; Path=/; Expires=2100000000",
		"s=1; Domain=.sndcdn.com; Path=/; Secure",
		"oauth_token=T; Domain=.sndcdn.com; Path=/",
		"b=2; Domain=.soundcloud.com; Path=/",
		"c=3; Domain=cf-media.sndcdn.com; Path=/abc",
		"d=4; Domain=.sndcdn.com; Path=/abcdef",
		"e=5; Domain=.sndcdn.com; Path=/; Expires=1900000000",
		"f=6; Domain=evilsndcdn.com; Path=/",
		"g=7; Domain=.sndcdn.com; Path=/; Version=0",
	}, "; ")
	got := fmt.Sprint(scopedCookies(raw, u.URL, time.Unix(2_000_000_000, 0)))
	if want := "[{a 1 .sndcdn.com / 2100000000} {c 3 cf-media.sndcdn.com /abc 0} {g 7 .sndcdn.com / 0}]"; got != want {
		t.Fatalf("cookies %s, want %s", got, want)
	}
	if got := scopedCookies("", u.URL, time.Now()); got != nil {
		t.Fatalf("no cookies gave %v", got)
	}
	err = decoderFailure(&helper{err: errors.New("exit status 1"), stderr: &tailBuffer{buf: []byte(
		"[https @ 0x1] HTTP error 403 Forbidden\nError opening input file https://cdn.example/a.m3u8?Signature=SECRET.")}})
	if strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), "HTTP error 403") {
		t.Fatalf("redacted: %v", err)
	}
}
