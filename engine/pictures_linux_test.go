package engine

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"afloat/internal/testpath"
)

// Pictures in a song, small there and huge once unpacked, take little memory
// while it is decoded, from the disk or a home server. The sound stays the
// same, also that beside a film, from wherever it is played.
func TestPicturesInASongTakeLittleMemory(t *testing.T) {
	dir := t.TempDir()
	made := func(name string, args ...string) {
		if out, err := exec.Command(testpath.FFmpeg, append(append([]string{"-v", "error", "-f", "lavfi", "-i", "sine=d=9"}, args...), filepath.Join(dir, name))...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	made("plain.mp3", "-write_id3v2", "0")
	sound, _ := os.ReadFile(filepath.Join(dir, "plain.mp3"))
	var pic, frames bytes.Buffer
	(&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&pic, image.NewNRGBA(image.Rect(0, 0, 8000, 8000)))
	for kind := range 5 {
		b := append(append([]byte("\x00image/png\x00"), byte(kind), 0), pic.Bytes()...)
		frames.WriteString("APIC")
		binary.Write(&frames, binary.BigEndian, uint32(len(b)))
		frames.Write([]byte{0, 0})
		frames.Write(b)
	}
	n := frames.Len()
	song := append([]byte{'I', 'D', '3', 3, 0, 0, byte(n >> 21 & 127), byte(n >> 14 & 127), byte(n >> 7 & 127), byte(n & 127)}, frames.Bytes()...)
	os.WriteFile(filepath.Join(dir, "pictures.mp3"), append(song, sound...), 0o600)
	for name, codec := range map[string]string{"film.mp4": "libx264", "film.mkv": "libx264", "film.mov": "mpeg4"} {
		made(name, "-f", "lavfi", "-i", "testsrc=d=9:s=640x360:r=25", "-c:v", codec, "-c:a", "aac")
	}
	server := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer server.Close()
	for _, name := range []string{"pictures.mp3", "film.mp4", "film.mkv", "film.mov"} {
		for _, lent := range []bool{false, true} {
			for _, at := range []time.Duration{0, 2 * time.Second, 5 * time.Second} {
				args, list := fileArgs(filepath.Join(dir, name), at), ""
				if lent {
					args, list = relayArgs(at), "ffconcat version 1.0\nfile '"+server.URL+"/"+name+"'\n"
				}
				// Of whoever may take what it wants.
				free := exec.Command(testpath.FFmpeg, args...)
				free.Stdin = bytes.NewReader([]byte(list))
				want, err := free.Output()
				if err != nil || len(want) < 8*48000*3 {
					t.Fatalf("%s from %v: %v, %d bytes", name, at, err, len(want))
				}
				in, inW, _ := os.Pipe()
				out, outW, _ := os.Pipe()
				h, err := startHelper(t.Context(), testpath.FFmpeg, nil, args, in, outW, "")
				if err != nil {
					t.Fatal(err)
				}
				in.Close()
				outW.Close()
				io.WriteString(inW, list)
				inW.Close()
				// Its own most: what it has at its end counts this test's too.
				most := make(chan int)
				go func() {
					kb := 0
					for {
						b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", h.group.Cmd.Process.Pid))
						_, rest, ok := bytes.Cut(b, []byte("VmHWM:"))
						if !ok {
							most <- kb
							return
						}
						fmt.Sscan(string(rest), &kb)
						time.Sleep(time.Millisecond)
					}
				}()
				got, _ := io.ReadAll(out)
				out.Close()
				mb := <-most >> 10
				if err := h.wait(); err != nil || !bytes.Equal(got, want) {
					t.Errorf("%s from %v, lent %v: %v, %d bytes for %d", name, at, lent, err, len(got), len(want))
				}
				if mb == 0 || mb > 520 {
					t.Errorf("%s from %v, lent %v: it took %d MB", name, at, lent, mb)
				}
			}
		}
	}
}

// An audiobook of 60 hours in one file takes over 600 MB once it goes on from
// its middle. What says it is longer than any gets no more for that.
func TestLongBookMayTakeMore(t *testing.T) {
	for _, of := range []struct {
		long        time.Duration
		least, most int
	}{{3 * time.Minute, 500, 520}, {60 * time.Hour, 1000, 2048}, {1e6 * time.Hour, 1000, 2200}} {
		t.Run(of.long.String(), func(t *testing.T) {
			r := newRig(t, nil)
			r.p.Load(r.source("src.wav", of.long), 0, false)
			r.want(t, Started)
			r.mu.Lock()
			pid := r.pids[len(r.pids)-1]
			r.mu.Unlock()
			b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/limits", pid))
			_, rest, _ := bytes.Cut(b, []byte("Max data size"))
			var may int
			fmt.Sscan(string(rest), &may)
			if mb := may >> 20; mb < of.least || mb > of.most {
				t.Errorf("it may take %d MB, want %d to %d", mb, of.least, of.most)
			}
		})
	}
}
