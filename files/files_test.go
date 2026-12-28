package files

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"afloat/internal/testpath"
	"afloat/library"
)

func TestReadsAFolder(t *testing.T) {
	dir := t.TempDir()
	song := func(name string, tags ...string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700)
		args := []string{"-nostdin", "-v", "error", "-f", "lavfi", "-i", "sine=duration=2"}
		for _, tag := range tags {
			args = append(args, "-metadata", tag)
		}
		if out, err := exec.Command("ffmpeg", append(args, "file:"+filepath.Join(dir, name))...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	song("10 last.ogg", "title=Last", "artist=Someone") // its tags stand with the stream
	odd := "2 #odd?%: name"
	if runtime.GOOS == "windows" { // which has no ? and : in names
		odd = "2 #odd% name"
	}
	song(odd + ".mp3")
	song("B/1.flac", "TITLE=Inside", "ARTIST=Else")
	song(".hidden/3.mp3", "title=Hidden")
	os.WriteFile(filepath.Join(dir, "3 none.mp3"), []byte("#EXTM3U\nhttp://127.0.0.1:1/x.mp3\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "cover.jpg"), []byte("x"), 0o600)
	got, err := Read(t.Context(), dir, nil)
	var titles []string
	for _, p := range got {
		titles = append(titles, p.Title+"/"+p.Artist)
		if p.Length.Round(100*time.Millisecond) != 2*time.Second || p.Public || p.Key.Source() != library.File {
			t.Errorf("%+v", p)
		}
	}
	if err != nil || !slices.Equal(titles, []string{odd + "/", "Last/Someone", "Inside/Else"}) {
		t.Fatalf("%q, %v", titles, err)
	}
	if path := got[0].Key.ID(); path != filepath.Join(dir, odd+".mp3") {
		t.Errorf("%q", path)
	}
	if n := len(library.New().Put(got...)); n != 3 {
		t.Errorf("the library takes %d", n)
	}
	for _, none := range []string{"cover.jpg", "3 none.mp3", "missing.mp3"} {
		if got, err := Read(t.Context(), filepath.Join(dir, none), nil); !errors.Is(err, ErrNone) {
			t.Errorf("%s: %v, %v", none, got, err)
		}
	}
}

// A large folder is there soon: what can't be read by then goes by its name.
func TestLargeFolderIsThereSoon(t *testing.T) {
	dir, bin := t.TempDir(), t.TempDir()
	testpath.Script(bin+"/ffprobe", `#!/bin/sh
sleep .1
echo '{"streams":[{}],"format":{"duration":"3","tags":{"title":"Read"}}}'
`)
	t.Setenv("PATH", testpath.First(bin))
	for i := range 200 {
		os.WriteFile(fmt.Sprintf("%s/%d song.mp3", dir, i+1), nil, 0o600)
	}
	begun := time.Now()
	got, err := Read(t.Context(), dir, nil)
	if took := time.Since(begun); err != nil || took > 3*time.Second || len(got) != 200 {
		t.Fatalf("%d songs after %v, %v", len(got), took, err)
	}
	read := 0
	for i, p := range got {
		name := fmt.Sprintf("%d song", i+1)
		if p.Key.ID() != filepath.Join(dir, name+".mp3") {
			t.Fatalf("%d is %s", i, p.Key)
		}
		if !p.Unread {
			read++
		}
		if p.Unread && (p.Title != name || p.Length != 0) || !p.Unread && (p.Title != "Read" || p.Length != 3*time.Second) {
			t.Errorf("%+v", p)
		}
	}
	if read == 0 || read > 100 || got[0].Unread {
		t.Errorf("%d read", read)
	}
	if n := len(library.New().Put(got...)); n != 200 {
		t.Errorf("the library takes %d", n)
	}
}

// Only a file that was looked at can be without sound: one that can't be
// opened, or whose reader died, is still to be read.
func TestWhatCannotBeReadStaysUnread(t *testing.T) {
	dir, bin := t.TempDir(), t.TempDir()
	os.WriteFile(dir+"/1.mp3", []byte("not music"), 0o600)
	shut := []string{"2true"}
	if os.WriteFile(dir+"/2.mp3", []byte("x"), 0); runtime.GOOS == "windows" { // where that shuts nobody out
		os.Remove(dir + "/2.mp3")
		shut = nil
	}
	names := func() (out []string) {
		got, _ := Read(t.Context(), dir, nil)
		for _, p := range got {
			out = append(out, fmt.Sprint(p.Title, p.Unread))
		}
		return out
	}
	if got := names(); !slices.Equal(got, shut) {
		t.Errorf("%q", got)
	}
	testpath.Crashes(bin+"/ffprobe", "KILL", 0xC0000005)
	t.Setenv("PATH", testpath.First(bin))
	if got := names(); !slices.Equal(got, append([]string{"1true"}, shut...)) {
		t.Errorf("%q", got)
	}
}

func TestStampTellsAChange(t *testing.T) {
	file := t.TempDir() + "/song.mp3"
	made := func() library.Place {
		t.Helper()
		if out, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-y", "-f", "lavfi", "-i", "sine=duration=1", "file:"+file).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		got, err := Read(t.Context(), file, nil)
		if err != nil || got[0].Stamp == "" {
			t.Fatalf("%+v, %v", got, err)
		}
		return got[0]
	}
	first := made()
	if again, _ := Read(t.Context(), file, nil); again[0] != first {
		t.Errorf("%+v, then %+v", first, again[0])
	}
	// Other tags of the same size, by a program that sets the old date again.
	info, _ := os.Stat(file)
	raw, _ := os.ReadFile(file)
	time.Sleep(20 * time.Millisecond)
	raw[len(raw)-1] ^= 1
	os.WriteFile(file, raw, 0o600)
	os.Chtimes(file, info.ModTime(), info.ModTime())
	if again, _ := Read(t.Context(), file, nil); again[0].Stamp == first.Stamp {
		t.Error("a changed file has the same stamp")
	}
}

// A file that is as it was when it was read is only named.
func TestKnownFilesAreNotRead(t *testing.T) {
	dir, bin := filepath.ToSlash(t.TempDir()), filepath.ToSlash(t.TempDir())
	for _, n := range []string{"1", "2", "3"} {
		os.WriteFile(dir+"/"+n+".mp3", []byte(n), 0o600)
	}
	testpath.Script(bin+"/ffprobe", "#!/bin/sh\nfor f; do :; done\necho \"$f\" >> "+bin+"/read\necho '{\"streams\":[{}]}'\n")
	t.Setenv("PATH", testpath.First(bin))
	first, err := Read(t.Context(), dir, nil)
	if err != nil || len(first) != 3 {
		t.Fatalf("%+v, %v", first, err)
	}
	os.Remove(bin + "/read")
	known := map[string]string{filepath.FromSlash(dir + "/1.mp3"): first[0].Stamp, filepath.FromSlash(dir + "/2.mp3"): "another", filepath.FromSlash(dir + "/3.mp3"): first[2].Stamp}
	got, err := Read(t.Context(), dir, known)
	if err != nil || len(got) != 3 || !got[0].Unread || got[0].Stamp != first[0].Stamp || got[1] != first[1] || !got[2].Unread {
		t.Errorf("%+v, %v", got, err)
	}
	if raw, _ := os.ReadFile(bin + "/read"); filepath.ToSlash(string(raw)) != "file:"+dir+"/2.mp3\n" {
		t.Errorf("read %q", raw)
	}
}

func TestOrder(t *testing.T) {
	names := []string{"a10", "a2", "a02b", "a", "b1", "a2a", "2", "10", "a99999999999999999999999"}
	slices.SortFunc(names, inOrder)
	if want := []string{"2", "10", "a", "a2", "a2a", "a02b", "a10", "a99999999999999999999999", "b1"}; !slices.Equal(names, want) {
		t.Errorf("%q", names)
	}
}

func TestLinkedFolders(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(dir+"/music/in", 0o700)
	if out, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "sine=duration=1", dir+"/music/in/one.mp3").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := os.Symlink(dir+"/music", dir+"/linked"); err != nil {
		t.Skip(err) // Windows lets only some
	}
	os.Symlink(dir+"/music", dir+"/music/in/round") // in a circle
	os.MkdirAll(dir+"/chosen", 0o700)
	os.Symlink(dir+"/music/in/one.mp3", dir+"/chosen/1.mp3")
	os.Symlink(dir+"/nothing.mp3", dir+"/chosen/2.mp3")
	for folder, want := range map[string]string{"linked": "/linked/in/one.mp3", "linked/": "/linked/in/one.mp3", "music": "/music/in/one.mp3", "chosen": "/chosen/1.mp3"} {
		got, err := Read(t.Context(), dir+"/"+folder, nil)
		if err != nil || len(got) != 1 || got[0].Key.ID() != filepath.FromSlash(dir+want) {
			t.Errorf("%s: %+v, %v", folder, got, err)
		}
	}
}

// An ffprobe that can't run says nothing of a file.
func TestBrokenProgramIsNoSilentFile(t *testing.T) {
	dir, bin := t.TempDir(), t.TempDir()
	testpath.Script(bin+"/ffprobe", "#!/bin/sh\necho 'error while loading shared libraries: libavutil.so.59' >&2\nexit 127\n")
	t.Setenv("PATH", testpath.First(bin))
	os.WriteFile(dir+"/song.mp3", []byte("x"), 0o600)
	got, err := Read(t.Context(), dir, nil)
	if errors.Is(err, ErrNone) {
		t.Errorf("the file counts as one without sound: %v, %v", got, err)
	}
}

// A title without an end is not read to it: the song is called by its file.
func TestTitleWithoutAnEnd(t *testing.T) {
	const size = 20 << 20
	var b bytes.Buffer
	b.WriteString("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00LIST")
	binary.Write(&b, binary.LittleEndian, uint32(4+8+size))
	b.WriteString("INFOINAM")
	binary.Write(&b, binary.LittleEndian, uint32(size))
	b.Write(bytes.Repeat([]byte("x"), size))
	b.WriteString("data\x00\xfa\x00\x00")
	b.Write(make([]byte, 64000))
	path := filepath.Join(t.TempDir(), "Song.wav")
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got, err := Read(t.Context(), path, nil)
	runtime.ReadMemStats(&after)
	if err != nil || len(got) != 1 || got[0].Title != "Song" || got[0].Unread {
		t.Errorf("%d songs, %v", len(got), err)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 6<<20 {
		t.Errorf("%d MB were taken for it", took>>20)
	}
}

// A song may lie beside a film in its file.
func TestSongBesideAFilm(t *testing.T) {
	path := filepath.Join(t.TempDir(), "film.mka")
	if out, err := exec.Command(testpath.FFmpeg, "-nostdin", "-v", "error", "-f", "lavfi", "-i", "sine=duration=1", "-f", "lavfi", "-i", "testsrc=d=1:s=320x240", "-metadata", "title=Fern", "-f", "matroska", path).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got, err := Read(t.Context(), path, nil); err != nil || len(got) != 1 || got[0].Title != "Fern" {
		t.Errorf("%+v, %v", got, err)
	}
}
