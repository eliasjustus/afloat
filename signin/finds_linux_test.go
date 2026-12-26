package signin

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFindsTheUsualBrowser(t *testing.T) {
	at := t.TempDir()
	os.MkdirAll(at+"/data/applications", 0o700)
	os.Mkdir(at+"/bin", 0o700)
	for name, text := range map[string]string{"bin/xdg-settings": "#!/bin/sh\necho mine.desktop\n", "bin/helium": "#!/bin/sh\n", "bin/chromium": "#!/bin/sh\n", "bin/firefox": "#!/bin/sh\n"} {
		os.WriteFile(filepath.Join(at, name), []byte(text), 0o700)
	}
	t.Setenv("PATH", at+"/bin")
	t.Setenv("HOME", at)
	t.Setenv("XDG_DATA_HOME", at+"/data")
	t.Setenv("XDG_DATA_DIRS", at+"/none")
	os.Mkdir(at+"/my bin", 0o700)
	os.WriteFile(at+"/my bin/librewolf", []byte("#!/bin/sh\n"), 0o700)
	for exec, want := range map[string]string{`"` + at + `/my bin/librewolf" --x "a b" %u`: "librewolf", "env A=b helium --password-store=kwallet6 %U": "helium", `"` + at + `/bin/helium" %U`: "helium", "firefox %u": "firefox", `sh -c "exec firefox %u"`: "firefox", "konqueror %u": "chromium", "/gone/helium": "chromium", "": "chromium"} {
		os.WriteFile(at+"/data/applications/mine.desktop", []byte("[Desktop Entry]\nExec="+exec+"\n[Desktop Action x]\nExec=helium\n"), 0o600)
		if got := find(t.Context()); filepath.Base(got) != want {
			t.Errorf("%s: %s", exec, got)
		}
	}
	os.Remove(at + "/my bin/librewolf")
	os.Remove(at + "/bin/helium")
	os.Remove(at + "/bin/chromium")
	if got := find(t.Context()); filepath.Base(got) != "firefox" {
		t.Errorf("another that is there: %s", got)
	}
	os.Remove(at + "/bin/firefox")
	if _, err := (Browser{Folder: at}).Ask(t.Context(), there, nil); !errors.Is(err, ErrNone) {
		t.Error(err)
	}
}

// A snap behind a small script of the system is known as one.
func TestBehindAScript(t *testing.T) {
	at := t.TempDir()
	for name, text := range map[string]string{"plain": "#!/bin/sh\nexec /usr/lib/firefox/firefox \"$@\"\n", "gone": "#!/bin/sh\nexec /snap/bin/firefox-that-is-not-here \"$@\"\n", "binary": "\x7fELF /snap/bin/firefox"} {
		p := filepath.Join(at, name)
		os.WriteFile(p, []byte(text), 0o700)
		if got := behind(p); got != p {
			t.Errorf("%s leads to %s", name, got)
		}
	}
}
