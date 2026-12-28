package files

import (
	"bytes"
	"context"
	"encoding/binary"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"afloat/internal/programs"
	"afloat/library"
)

// What is read here is what ffprobe says, also of files that broke: else it is left to ffprobe.
func TestOwnSaysWhatFfprobeSays(t *testing.T) {
	probe, err := programs.Find("ffprobe")
	if err != nil {
		t.Skip("no ffprobe")
	}
	dir := t.TempDir()
	r := rand.New(rand.NewPCG(1, 2))
	same := func(path string, plain bool) {
		t.Helper()
		s, ok := own(t.Context(), path)
		if !ok {
			if plain {
				t.Errorf("%s is left to ffprobe", filepath.Base(path))
			}
			return
		}
		was := library.Place{Key: library.KeyOf(library.File, path), Title: "its file's name"}
		ours, theirs := with(was, s), asked(t.Context(), probe, path, was)
		if theirs.Key == "" || ours.Title != theirs.Title || ours.Artist != theirs.Artist || (ours.Length-theirs.Length).Abs() > 100*time.Millisecond {
			t.Errorf("%s: %q %q %v, ffprobe: %q %q %v", filepath.Base(path), ours.Title, ours.Artist, ours.Length, theirs.Title, theirs.Artist, theirs.Length)
		}
	}
	for _, kind := range []string{"mp3", "m4a", "flac", "ogg", "opus", "wav"} {
		path := filepath.Join(dir, "a."+kind)
		if out, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "sine=duration=3", "-metadata", "title=Größe 東京", "-metadata", "artist=Ä", path).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		same(path, true)
		whole, _ := os.ReadFile(path)
		broken := filepath.Join(dir, "broken."+kind)
		try := func(b []byte) { os.WriteFile(broken, b, 0o600); same(broken, false) }
		for _, n := range []int{0, 3, 11, 40, len(whole) / 2, len(whole) - 20} {
			try(whole[:n])
		}
		try(append(bytes.Clone(whole), whole...))
		for range 12 {
			b := bytes.Clone(whole)
			b[r.IntN(min(len(b), 600))] = byte(r.IntN(256))
			try(b)
		}
	}
}

// Nothing in a file, however large it says it is, ends the player or keeps it.
func FuzzOwn(f *testing.F) {
	for _, s := range []string{"fLaC", "OggS", "\x00\x00\x00\x10ftypM4A ", "RIFF\x00\x00\x00\x00WAVE", "ID3\x03\x00\x00\x00\x00\x00\x00"} {
		f.Add([]byte(s + "\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff"))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		path := filepath.Join(t.TempDir(), "a.mp3")
		os.WriteFile(path, b, 0o600)
		start := time.Now()
		own(t.Context(), path)
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%v for %d bytes", d, len(b))
		}
	})
}

// Boxes in boxes without end would end the whole player, not only this file.
func TestOwnBoxesInBoxes(t *testing.T) {
	const deep = 5 << 20
	b := []byte("\x00\x00\x00\x10ftypM4A \x00\x00\x00\x00")
	in := bytes.Repeat([]byte("\x00\x00\x00\x00udta"), deep) // 0: as far as the one around it
	path := filepath.Join(t.TempDir(), "a.m4a")
	os.WriteFile(path, append(b, in...), 0o600)
	if s, ok := own(t.Context(), path); ok {
		t.Errorf("%+v", s)
	}
}

// A file from a stranger costs little, however large it is: what is in small
// pieces without end, or has a name of megabytes, is left to ffprobe.
func TestOwnCostsLittle(t *testing.T) {
	const large = 32 << 20
	size := func(n int) string { return string(binary.BigEndian.AppendUint32(nil, uint32(n))) }
	safe := func(n int) string {
		return string([]byte{byte(n >> 21 & 127), byte(n >> 14 & 127), byte(n >> 7 & 127), byte(n & 127)})
	}
	long := func(n int) string { return string(bytes.Repeat([]byte("x"), n)) }
	info := "\x00\x00\x00\x22\x10\x00\x10\x00" + long(6) + "\x0a\xc4\x42\xf0\x00\x86\x91\x20" + long(16)
	name := "TIT2" + safe(5<<20+1) + "\x00\x00\x03" + long(5<<20)
	odd := size(15<<20+8) + "----" + string(bytes.Repeat([]byte{0xc3}, 15<<20))
	cover := "APIC" + safe(15<<20) + "\x00\x00" + long(15<<20) + "TIT2" + safe(2) + "\x00\x00\x03T"
	frames := string(bytes.Repeat([]byte("TIT3\x00\x00\x00\x00\x00\x00"), 1<<20))
	for kind, b := range map[string][2]string{
		"blocks.flac": {"fLaC" + info, "\x01\x00\x00\x00"},
		"infos.flac":  {"fLaC", info},
		"boxes.m4a":   {"\x00\x00\x00\x10ftypM4A \x00\x00\x00\x00", "\x00\x00\x00\x08free"},
		"chunks.wav":  {"RIFF\xff\xff\xff\x7fWAVE", "JUNK\x00\x00\x00\x00"},
		"lists.wav":   {"RIFF\xff\xff\xff\x7fWAVE", "LIST\x04\x00\x00\x00INFO"},
		"name.mp3":    {"ID3\x04\x00\x00" + safe(len(name)) + name, "\xff\xfb\x90\x00"},
		"frames.mp3":  {"ID3\x04\x00\x00" + safe(len(frames)) + frames, "\xff\xfb\x90\x00"},
		"name.m4a": {"\x00\x00\x00\x10ftypM4A \x00\x00\x00\x00" + size(5<<20+32) + "ilst" + size(5<<20+24) + "\xa9nam" + size(5<<20+16) + "data\x00\x00\x00\x01\x00\x00\x00\x00" + long(5<<20),
			"\x00\x00\x00\x08free"},
		"free.m4a":  {"\x00\x00\x00\x10ftypM4A \x00\x00\x00\x00" + size(2*len(odd)+8) + "ilst" + odd + odd, "\x00\x00\x00\x08free"},
		"cover.mp3": {"ID3\x04\x00\x00" + safe(len(cover)) + cover, "\xff\xfb\x90\x00"},
		"names.wav": {"RIFF\xff\xff\xff\x7fWAVE", "LIST\xfc\xff\xff\x00INFO" + long(16<<20-8)},
	} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), kind)
			os.WriteFile(path, append([]byte(b[0]), bytes.Repeat([]byte(b[1]), large/len(b[1]))...), 0o600)
			var was, is runtime.MemStats
			runtime.ReadMemStats(&was)
			start := time.Now()
			s, ok := own(t.Context(), path)
			d := time.Since(start)
			runtime.ReadMemStats(&is)
			if n := (is.TotalAlloc - was.TotalAlloc) >> 20; ok || d > time.Second || len(s.title) > 1<<16 || n > 2 {
				t.Errorf("%v, %v, a title of %d bytes, %d MB", d, ok, len(s.title), n)
			}
		})
	}
}

// Nobody waits any more: nothing more is read.
func TestOwnEnds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.flac")
	if out, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "sine=duration=1", path).CombinedOutput(); err != nil {
		t.Skipf("%v: %s", err, out)
	}
	ctx, stop := context.WithCancel(t.Context())
	if _, ok := own(ctx, path); !ok {
		t.Fatal("not read at all")
	}
	stop()
	if _, ok := own(ctx, path); ok {
		t.Error("read on")
	}
}

// What was recorded from a radio begins in the middle: its clock doesn't start at nought.
func TestOwnBeginsInTheMiddle(t *testing.T) {
	probe, err := programs.Find("ffprobe")
	if err != nil {
		t.Skip("no ffprobe")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("ffmpeg", append([]string{"-nostdin", "-v", "error"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	for _, kind := range []string{"ogg", "opus"} {
		whole := filepath.Join(dir, "whole."+kind)
		run("-f", "lavfi", "-i", "anoisesrc=duration=20:amplitude=.2", whole)
		same := func(name string) {
			t.Helper()
			path := filepath.Join(dir, name)
			was := library.Place{Key: library.KeyOf(library.File, path)}
			theirs := asked(t.Context(), probe, path, was)
			if theirs.Key == "" || theirs.Length <= 0 {
				t.Fatalf("%s: ffprobe reads nothing", name)
			}
			if s, ok := own(t.Context(), path); ok && (s.length-theirs.Length).Abs() > 100*time.Millisecond {
				t.Errorf("%s: %v, ffprobe: %v", name, s.length, theirs.Length)
			}
		}
		for _, from := range []string{"0.05", "0.3", "1", "2", "13"} {
			run("-copyts", "-ss", from, "-i", whole, "-c", "copy", filepath.Join(dir, "cut"+from+"."+kind))
			same("cut" + from + "." + kind)
		}
		run("-i", whole, "-c", "copy", "-output_ts_offset", "4000", filepath.Join(dir, "late."+kind))
		same("late." + kind)
		// The headers, and then whatever is sent just now.
		b, _ := os.ReadFile(whole)
		var pages []int
		for i := range b {
			if bytes.HasPrefix(b[i:], []byte("OggS")) {
				pages = append(pages, i)
			}
		}
		sound := 0
		for binary.LittleEndian.Uint64(b[pages[sound]+6:]) == 0 {
			sound++
		}
		for _, on := range []int{1, 2, len(pages) / 2} {
			os.WriteFile(filepath.Join(dir, "radio."+kind), append(bytes.Clone(b[:pages[sound]]), b[pages[sound+on]:]...), 0o600)
			same("radio." + kind)
		}
	}
}

// An M4A may show only a part of what lies in it.
func TestOwnShowsAPart(t *testing.T) {
	probe, err := programs.Find("ffprobe")
	if err != nil {
		t.Skip("no ffprobe")
	}
	path := filepath.Join(t.TempDir(), "a.m4a")
	if out, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "sine=duration=30", path).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	whole, _ := os.ReadFile(path)
	edit := bytes.Index(whole, []byte("elst")) + 12
	for _, c := range []struct{ shown, from uint32 }{{10000, 1024}, {10000, 1024 + 10*44100}, {29000, 1024}, {0, 1024}, {40000, 1024}} {
		b := bytes.Clone(whole)
		binary.BigEndian.PutUint32(b[edit:], c.shown)
		binary.BigEndian.PutUint32(b[edit+4:], c.from)
		os.WriteFile(path, b, 0o600)
		theirs := asked(t.Context(), probe, path, library.Place{Key: library.KeyOf(library.File, path)})
		if s, ok := own(t.Context(), path); ok && (s.length-theirs.Length).Abs() > 100*time.Millisecond {
			t.Errorf("%+v: %v, ffprobe: %v", c, s.length, theirs.Length)
		}
	}
}
