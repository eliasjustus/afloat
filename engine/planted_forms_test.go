package engine

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"afloat/internal/testpath"
)

func TestOwnMPEGTSWithLateAudio(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "late.ts")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	// Video carries the opening of the transport stream. Audio packets
	// arrive later, when the 550 Hz tone starts.
	cmd := exec.CommandContext(ctx, testpath.FFmpeg, "-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=s=160x90:r=25:d=0.8",
		"-itsoffset", "0.4", "-f", "lavfi", "-i", "sine=frequency=550:sample_rate=44100:duration=0.4",
		"-c:v", "mpeg2video", "-c:a", "mp2", "-threads", "1", "-muxdelay", "0", "-f", "mpegts", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make transport stream: %v: %s", err, out)
	}
	want, err := samplesOf(path)
	if err != nil {
		t.Fatalf("decode reference transport stream: %v", err)
	}
	if len(want) < 4096 {
		t.Fatalf("reference transport stream has only %d frames", len(want))
	}
	checkFormsAudio(t, newStand(t, dir), "late.ts", want[:4096])
}

func TestOwnHLSImplicitIV(t *testing.T) {
	// In network byte order, media sequence 65535 is 0xffff.
	checkFormsEncryptedAudio(t, "#EXT-X-MEDIA-SEQUENCE:65535\n", [aes.BlockSize]byte{14: 0xff, 15: 0xff}, false)
}

func TestOwnHLSExplicitIV(t *testing.T) {
	checkFormsEncryptedAudio(t, "", [aes.BlockSize]byte([]byte("0123456789abcdef")), true)
}

func checkFormsEncryptedAudio(t *testing.T, sequence string, iv [aes.BlockSize]byte, explicit bool) {
	t.Helper()
	fragment := formsFixture(t, "fm0.m4s")
	moof := bytes.Index(fragment, []byte("moof"))
	if moof < 4 {
		t.Fatal("fixture is missing a movie fragment box")
	}
	// Put the movie fragment header in the first CBC block, where an
	// incorrect IV changes the plaintext. Leave the initialization clear.
	fragment = append([]byte("\x00\x00\x00\x08free"), fragment[moof-4:]...)
	const key = "0123456789abcdef"
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	pad := aes.BlockSize - len(fragment)%aes.BlockSize
	ciphertext := append(fragment, bytes.Repeat([]byte{byte(pad)}, pad)...)
	cipher.NewCBCEncrypter(block, iv[:]).CryptBlocks(ciphertext, ciphertext)
	keyTag := `#EXT-X-KEY:METHOD=AES-128,URI="key.bin"`
	if explicit {
		keyTag += ",IV=0x" + hex.EncodeToString(iv[:])
	}
	list := formsPlaylist + sequence + "#EXT-X-MAP:URI=\"init.mp4\"\n" + keyTag +
		"\n#EXTINF:4.0,\nsegment.m4s\n#EXT-X-ENDLIST\n"
	server := serveForms(t, map[string][]byte{
		"audio.m3u8":  []byte(list),
		"init.mp4":    formsFixture(t, "fm-init.mp4"),
		"key.bin":     []byte(key),
		"segment.m4s": ciphertext,
	})
	checkFormsAudio(t, server, "audio.m3u8", refOf(t, "fm.m3u8")[:4096])
}

const formsPlaylist = "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:5\n"

func TestOwnHLSImplicitByteRange(t *testing.T) {
	init := formsFixture(t, "fm-init.mp4")
	first := formsFixture(t, "fm0.m4s")
	second := formsFixture(t, "fm1.m4s")
	list := fmt.Sprintf(formsPlaylist+`#EXT-X-MAP:URI="shared.mp4",BYTERANGE="%d@0"
#EXTINF:4.0,
#EXT-X-BYTERANGE:%d@%d
shared.mp4
#EXTINF:4.0,
#EXT-X-BYTERANGE:%d
shared.mp4
#EXT-X-ENDLIST
`, len(init), len(first), len(init), len(second))
	server := serveForms(t, map[string][]byte{
		"audio.m3u8": []byte(list),
		"shared.mp4": bytes.Join([][]byte{init, first, second}, nil),
	})
	// Compare sound on both sides of the boundary between the two ranges.
	checkFormsAudio(t, server, "audio.m3u8", refOf(t, "fm.m3u8")[:framesAt(4200*time.Millisecond)])
}

func TestOwnHLSByteRangeWithWholeFileResponse(t *testing.T) {
	first := formsFixture(t, "fm0.m4s")
	second := formsFixture(t, "fm1.m4s")
	// Only the first clip belongs in the playlist, even though its bytes
	// follow a different clip and the server sends the entire resource.
	list := fmt.Sprintf(formsPlaylist+`#EXT-X-MAP:URI="init.mp4"
#EXTINF:4.0,
#EXT-X-BYTERANGE:%d@%d
/norange/shared.m4s
#EXT-X-ENDLIST
`, len(first), len(second))
	server := serveForms(t, map[string][]byte{
		"audio.m3u8": []byte(list),
		"init.mp4":   formsFixture(t, "fm-init.mp4"),
		"shared.m4s": append(second, first...),
	})
	checkFormsAudio(t, server, "audio.m3u8", refOf(t, "fm.m3u8")[:4096])
}

func TestOwnHLSFirstAudioRendition(t *testing.T) {
	const master = `#EXTM3U
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="mix",NAME="Opening mix",DEFAULT=YES,AUTOSELECT=YES,URI="first.m3u8"
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="mix",NAME="Alternate mix",DEFAULT=NO,URI="second.m3u8"
#EXT-X-STREAM-INF:BANDWIDTH=160000,CODECS="mp4a.40.2",AUDIO="mix"
first.m3u8
`
	const media = formsPlaylist + "#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:4.0,\n%s\n#EXT-X-ENDLIST\n"
	server := serveForms(t, map[string][]byte{
		"audio.m3u8":  []byte(master),
		"first.m3u8":  fmt.Appendf(nil, media, "first.m4s"),
		"second.m3u8": fmt.Appendf(nil, media, "second.m4s"),
		"init.mp4":    formsFixture(t, "fm-init.mp4"),
		"first.m4s":   formsFixture(t, "fm0.m4s"),
		"second.m4s":  formsFixture(t, "fm1.m4s"),
	})
	checkFormsAudio(t, server, "audio.m3u8", refOf(t, "fm.m3u8")[:4096])
}

// yt-dlp's headers are for the stream's own server: a redirect to another
// host plays, and that host is never sent them.
func TestOwnRedirectKeepsPlaybackTokenAtItsOrigin(t *testing.T) {
	const header = "X-Playback-Token"
	const token = "test-playback-credential"
	files := http.FileServer(http.Dir(fixtures(t)))
	var mu sync.Mutex
	var leaked, asked int
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked++
		if strings.Contains(fmt.Sprint(r.Header), token) {
			leaked++
		}
		mu.Unlock()
		files.ServeHTTP(w, r)
	}))
	defer other.Close()
	// The same machine by another name: another host.
	destination := strings.Replace(other.URL, "127.0.0.1", "localhost", 1) + "/src.mp3"
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(header) != token {
			t.Error("the stream's own server was not sent yt-dlp's header")
		}
		http.Redirect(w, r, destination, http.StatusFound)
	}))
	defer origin.Close()
	answer := fmt.Sprintf(`{"url": %q, "protocol": "http", "http_headers": {%q: %q}}`, origin.URL+"/src.mp3", header, token)
	if err := playForms(t, ytdlForms(t, answer), nil, refOf(t, "src.mp3")[:4096]); err != nil {
		t.Fatalf("audio did not start: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if asked == 0 {
		t.Fatal("the redirect was not followed")
	}
	if leaked != 0 {
		t.Fatalf("%d of %d requests to the other host carried yt-dlp's header", leaked, asked)
	}
}

// ytdlForms is Commands under which every page is left to a yt-dlp
// stand-in giving answer.
func ytdlForms(t *testing.T, answer string) *Commands {
	t.Helper()
	script := filepath.Join(t.TempDir(), "yt-dlp")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ncat >/dev/null\necho '"+answer+"'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Commands{
		Program: func(name string) (string, []string, error) {
			if name == "yt-dlp" {
				return viaShell(script)
			}
			return testpath.FFmpeg, nil, nil
		},
		Lookup: lookedUp(func(context.Context, string) (string, bool, time.Duration, error) {
			return "", false, 0, fmt.Errorf("SoundCloud lookup: %w", ErrLookupNotUnderstood)
		}),
	}
}

func formsFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtures(t), name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func serveForms(t *testing.T, files map[string][]byte) *stand {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return newStand(t, dir)
}

func checkFormsAudio(t *testing.T, server *stand, name string, want [][2]float64) {
	t.Helper()
	cmds := &Commands{
		Lookup: lookedUp(func(context.Context, string) (string, bool, time.Duration, error) {
			return server.URL + "/" + name, strings.HasSuffix(name, ".m3u8"), 0, nil
		}),
	}
	if err := playForms(t, cmds, server, want); err != nil {
		t.Fatalf("audio did not start: %v", err)
	}
}

// playForms opens a page under cmds (trusting server's certificate when
// set) and checks that it sounds as want; an error is the opening's.
func playForms(t *testing.T, cmds *Commands, server *stand, want [][2]float64) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	backend := newBackend()
	defer backend.client.CloseIdleConnections()
	if server != nil {
		backend.client.Transport.(*http.Transport).TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig
	}
	backend.cmds = cmds
	track, err := backend.openTrack(backend.with(ctx), pagePrefix+"forms", 0, 0)
	if err != nil {
		return err
	}
	defer track.close()
	got := make([][2]float64, len(want))
	if n, _ := track.Stream(got); n != len(want) {
		t.Fatalf("decoded %d frames, want %d", n, len(want))
	}
	for i, frame := range got {
		if !same(frame, want[i]) {
			t.Fatalf("decoded audio differs at frame %d: got %v, want %v", i, frame, want[i])
		}
	}
	return nil
}
