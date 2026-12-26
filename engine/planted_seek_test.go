package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPlantedSeekStartsFinalSecond(t *testing.T) {
	for _, tc := range []struct {
		name string
		at   time.Duration
	}{
		{"exact_end", 24 * time.Second},
		{"past_end", 30 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := makeRig(t, false, nil)
			gen := r.load("src.wav", 5*time.Second, true)
			plantedSeekEvent(t, r, Started)
			r.seek(t, gen, tc.at)
			heard := plantedResume(t, r, 256)
			plantedSeekAudio(t, heard, 23*time.Second)
		})
	}
}

func TestPlantedSeekTriesFreshTargetBeforeFallback(t *testing.T) {
	r := makeRig(t, false, func(r *rig, c *Commands) {
		lookup := inParts(c.Lookup)
		c.Lookup = lookedUp(func(ctx context.Context, page string) (string, bool, time.Duration, error) {
			address, hls, length, err := lookup(ctx, page)
			// The original address and its first replacement serve a three-second
			// preview. Both can play at the old position, and neither reaches 12 s.
			if err == nil && r.lookupCount() <= 2 {
				address = r.s.URL + "/short.wav"
			}
			return address, hls, length, err
		})
	})
	gen := r.load("src.wav", time.Second, true)
	plantedSeekEvent(t, r, Started)
	r.seek(t, gen, 12*time.Second)
	plantedSeekAudio(t, plantedResume(t, r, 256), 12*time.Second)
}

func plantedSeekEvent(t *testing.T, r *rig, kind Kind) {
	t.Helper()
	select {
	case e := <-r.ev:
		if e.Kind != kind || e.Err != nil {
			t.Fatalf("playback event %v (%v), want %v", e.Kind, e.Err, kind)
		}
	case <-time.After(time.Second):
		t.Fatalf("no playback event %v", kind)
	}
}

func plantedResume(t *testing.T, r *rig, n int) [][2]float64 {
	t.Helper()
	from := r.f.count()
	r.p.SetPaused(false)
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		heard := r.f.heardFrom(from)
		for i, frame := range heard {
			if frame != [2]float64{} {
				if len(heard)-i >= n {
					return heard[i : i+n]
				}
				break
			}
		}
		select {
		case e := <-r.ev:
			t.Fatalf("playback ended before %d frames were heard after resume (%v)", n, e.Err)
		default:
		}
	}
	t.Fatalf("heard fewer than %d frames after resume", n)
	return nil
}

func plantedSeekAudio(t *testing.T, heard [][2]float64, at time.Duration) {
	t.Helper()
	want := framesAt(at)
	for want < len(fix.ref) && same(fix.ref[want], [2]float64{}) {
		want++
	}
	if find(heard, 0, fix.ref, want, 256) != 0 {
		if got := find(fix.ref, 0, heard, 0, 256); got >= 0 {
			t.Fatalf("first sound at %.3f s, want %v", float64(got)/sampleRate, at)
		}
		t.Fatalf("first sound did not match the track at %v", at)
	}
}

func TestPlantedVolumeChangesPCMByDecibels(t *testing.T) {
	flat, attenuated := plantedTone(t, 0, 0), plantedTone(t, -6, 0)
	got := 20 * math.Log10(attenuated[0]/flat[0])
	if math.IsNaN(got) || math.Abs(got+6) > 0.05 {
		t.Fatalf("volume changed by %.2f dB, want -6 dB", got)
	}
}

func TestPlantedEqualizerPreservesStereo(t *testing.T) {
	flat, boosted := plantedTone(t, 0, 0), plantedTone(t, 0, 8)
	if boosted[0] <= flat[0] {
		t.Fatalf("boost left at %.4f, flat %.4f", boosted[0], flat[0])
	}
	if boosted[1] != 0 {
		t.Fatalf("left-only tone leaked into the right channel (peak %.4f)", boosted[1])
	}
}

// Measure a left-only 70 Hz tone at the PCM output after the volume and EQ.
func plantedTone(t *testing.T, volume, bass float64) [2]float64 {
	t.Helper()
	b := newBackend()
	t.Cleanup(b.Close)
	pcm := make([]byte, sampleRate/4*bytesPerFrame)
	if _, err := io.ReadFull(&waveform{amp: 6000}, pcm); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(pcm); i += bytesPerFrame {
		clear(pcm[i+4 : i+8])
	}
	track := codedTrack(b, &coded{})
	track.r.rd.Reset(bytes.NewReader(pcm))
	if err := b.commit(track, 0); err != nil {
		t.Fatal(err)
	}
	b.SetVolume(volume)
	b.SetEQBand(0, bass)
	var peak [2]float64
	for _, s := range pulled(b.out, sampleRate/4/passFrames) {
		for ch := range peak {
			peak[ch] = max(peak[ch], math.Abs(float64(s[ch])))
		}
	}
	return peak
}

func TestPlantedProgressivePlaybackStaysContinuous(t *testing.T) {
	for _, mode := range []string{"cut_range", "repeated_whole_file_cuts", "short_range"} {
		t.Run(mode, func(t *testing.T) {
			r := makeRig(t, false, nil)
			data := plantedFixture(t, "short.wav")
			var answers atomic.Int32
			r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
				if req.URL.Path != "/short.wav" {
					return false
				}
				from := int(rangeFrom(req))
				switch mode {
				case "cut_range":
					if from == 0 && answers.Add(1) == 1 {
						_, last, _ := strings.Cut(req.Header.Get("Range"), "-")
						to, err := strconv.Atoi(last)
						if err != nil || to < 60001 {
							return false
						}
						w.Header().Set("Content-Length", strconv.Itoa(to+1))
						w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", to, len(data)))
						w.WriteHeader(http.StatusPartialContent)
						plantedCut(w, data[:60001])
					}
				case "repeated_whole_file_cuts":
					w.Header().Set("Content-Length", strconv.Itoa(len(data)))
					if n := answers.Add(1); n <= 2 {
						plantedCut(w, data[:int(n)*60001])
					}
					w.Write(data)
					return true
				case "short_range":
					if from > 0 && from+16000 < len(data) && answers.Add(1) == 1 {
						// The preceding 206 named the total. This complete but
						// shorter 206 leaves it unspecified.
						w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/*", from, from+15999))
						w.WriteHeader(http.StatusPartialContent)
						w.Write(data[from : from+16000])
						return true
					}
				}
				return false
			})
			r.length = 3 * time.Second
			r.p.Load(r.source("short.wav", r.length), 0, false)
			plantedSeekEvent(t, r, Started)
			plantedSeekEvent(t, r, Ended)
			// The end event arrives when decoding finishes. Play out the PCM
			// still buffered at the device before checking the last frames.
			r.b.out.Drain()
			if answers.Load() == 0 {
				t.Fatal("playback never encountered the scripted response")
			}
			continuous(t, r.f.heard(), 0, fix.short, 0, len(fix.short)-1)
		})
	}
}

func plantedCut(w http.ResponseWriter, prefix []byte) {
	w.Write(prefix)
	w.(http.Flusher).Flush()
	panic(http.ErrAbortHandler)
}

func plantedFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtures(t), name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPlantedMP3SeekIgnoresMetadata(t *testing.T) {
	data := plantedFixture(t, "src.mp3")
	if len(data) < 10 || string(data[:3]) != "ID3" {
		t.Fatal("MP3 fixture has no ID3 header")
	}
	tagSize := 0
	for _, b := range data[6:10] {
		tagSize = tagSize<<7 | int(b)
	}
	audio := data[10+tagSize:]
	// Pick a seek just inside an MPEG frame. Moving the entry backwards
	// by a few bytes can then give the decoder a different first frame.
	off := 0
	for range 200 {
		if off+4 > len(audio) || audio[off] != 0xff || audio[off+1]&0xe0 != 0xe0 {
			t.Fatalf("expected a CBR MPEG frame at byte %d", off)
		}
		off += 144*160000/44100 + int(audio[off+2]>>1&1)
	}
	const length = 24 * time.Second
	at := time.Duration(float64(length) * (float64(off) + 3.5) / float64(len(audio)))
	const title = "TIT2\x00\x00\x00\x06\x00\x00\x00chirp"
	for _, tc := range []struct {
		name string
		tag  []byte
	}{
		{"large_tag", append([]byte("ID3\x04\x00\x00\x00\x04\x00\x00"+title), make([]byte, 65536-len(title))...)},
		{"footer", []byte("ID3\x04\x00\x10\x00\x00\x00\x10" + title + "3DI\x04\x00\x10\x00\x00\x00\x10")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := makeRig(t, false, nil)
			r.length = length
			tagged := append(tc.tag, audio...)
			r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
				body := audio
				if req.URL.Path == "/tagged.mp3" {
					body = tagged
				}
				http.ServeContent(w, req, "chirp.mp3", time.Time{}, bytes.NewReader(body))
				return true
			})
			seek := func(name string) [][2]float64 {
				gen := r.load(name, 0, true)
				plantedSeekEvent(t, r, Started)
				r.seek(t, gen, at)
				return plantedResume(t, r, 2048)
			}
			plain, withTag := seek("plain.mp3"), seek("tagged.mp3")
			for i, frame := range withTag {
				if !same(frame, plain[i]) {
					t.Fatalf("ID3 changed the sound after seeking to %v (frame %d)", at, i)
				}
			}
		})
	}
}
