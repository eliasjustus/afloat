package files

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestMusicFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	for said, want := range map[string]string{
		"": home + "/Music", "XDG_MUSIC_DIR=\"$HOME/My songs\"\n": home + "/My songs", "# x\nXDG_MUSIC_DIR=\"/data/music/\"": "/data/music",
		"XDG_MUSIC_DIR=\"$HOME/\"": "", "XDG_DESKTOP_DIR=\"$HOME/D\"": home + "/Music",
	} {
		os.MkdirAll(home+"/.config", 0o700)
		os.WriteFile(home+"/.config/user-dirs.dirs", []byte(said), 0o600)
		if got := Music(); got != want {
			t.Errorf("%q: %q, want %q", said, got, want)
		}
	}
}

// A drive linked into the music folder is unplugged: it is said what can't be
// looked into, also where nothing else is there.
func TestPartOfTheFolderIsAway(t *testing.T) {
	dir, drive := t.TempDir(), filepath.Join(t.TempDir(), "usb")
	os.Mkdir(drive, 0o700)
	os.Symlink(drive, dir+"/usb")
	os.WriteFile(dir+"/here.mp3", nil, 0o600)
	os.WriteFile(drive+"/there.mp3", nil, 0o600)
	was := patience
	patience = 0
	defer func() { patience = was }()
	if got, err := Newest(t.Context(), dir, nil); len(got) != 2 || err != nil {
		t.Fatal(got, err)
	}
	os.Rename(drive, drive+"-away")
	for left := 1; left >= 0; left-- {
		var some *Some
		if got, err := Newest(t.Context(), dir, nil); !errors.As(err, &some) || len(got) != left || !slices.Equal(some.Away, []string{dir + "/usb"}) || some.Of != 0 {
			t.Errorf("%d songs, %v, %+v", len(got), err, some)
		}
		os.Remove(dir + "/here.mp3")
	}
	os.Rename(drive+"-away", drive)
	os.Chmod(drive, 0) // it is there, and nobody may look into it
	defer os.Chmod(drive, 0o700)
	var some *Some
	if _, err := Newest(t.Context(), dir, nil); !errors.As(err, &some) || len(some.Away) != 1 {
		t.Errorf("closed: %v, %+v", err, some)
	}
}
