package programs

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFind(t *testing.T) {
	end := ""
	if runtime.GOOS == "windows" {
		end = ".exe" // which says there that it can be run
	}
	version, computer := t.TempDir(), t.TempDir()
	put := func(mode os.FileMode, path ...string) string {
		p := filepath.Join(path...) + end
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), mode)
		return p
	}
	mine, its, other := put(0o755, version, "parts", "ffmpeg"), put(0o755, computer, "ffmpeg"), put(0o755, computer, "ffprobe")
	if end == "" {
		put(0o644, version, "parts", "ffprobe") // it can't be run
	}
	put(0o755, version, "afloat")
	t.Setenv("PATH", computer)
	for _, c := range []struct{ own, name, want string }{{version, "ffmpeg", mine}, {computer, "ffmpeg", its}, {"", "ffmpeg", its}, {version, "ffprobe", other}} {
		if got, err := find(c.own, c.name); got != c.want || err != nil {
			t.Errorf("%s: %s, %v, want %s", c.name, got, err, c.want)
		}
	}
	for _, name := range []string{"yt-dlp", "../afloat", "afloat"} {
		if got, err := find(version, name); got != "" || !errors.Is(err, exec.ErrNotFound) && !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}
