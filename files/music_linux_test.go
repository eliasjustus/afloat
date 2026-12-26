package files

import (
	"os"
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
