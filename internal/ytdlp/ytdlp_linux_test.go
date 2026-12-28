package ytdlp

import (
	"archive/zip"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestYtdlpIgnoresConfigAndUsesOwnCache(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "it's cache")
	os.MkdirAll(dir, 0o755)
	argsFile := filepath.Join(dir, "args")
	real := filepath.Join(dir, "real yt-dlp")
	os.WriteFile(real, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \""+argsFile+"\"\n"), 0o755)
	// By its path: never the real yt-dlp on PATH.
	path, args := Command(dir, real, Copy{})
	cmd := exec.Command(path, append(args, "-o", "-", "--config-locations", "-", "--", "https://example.invalid/a")...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	b, _ := os.ReadFile(argsFile)
	got := strings.Split(strings.TrimSpace(string(b)), "\n")
	want := []string{"--ignore-config", "--cache-dir", filepath.Join(dir, "yt-dlp"),
		"-o", "-", "--config-locations", "-", "--", "https://example.invalid/a"}
	if !slices.Equal(got, want) {
		t.Fatalf("yt-dlp ran with %q, want %q", got, want)
	}
}

// zipApp writes a Python zip application like the yt-dlp release: a shebang
// line followed by a zip archive whose __main__.py writes its version, the
// folder its module came from and its arguments to out. extra entries are
// added as they are.
func zipApp(t *testing.T, path, shebang, version, out string, extra map[string]string) {
	t.Helper()
	var b bytes.Buffer
	b.WriteString(shebang + "\n")
	zw := zip.NewWriter(&b)
	files := map[string]string{
		"__main__.py": "import mod\nmod.run(" + strconv.Quote(out) + ")\n",
		"mod/__init__.py": "import os, sys\nVERSION = " + strconv.Quote(version) + "\n" +
			"def run(out):\n    open(out, 'w').write('\\n'.join([VERSION, os.path.dirname(os.path.abspath(__file__))] + sys.argv[1:]) + '\\n')\n",
	}
	for k, v := range extra {
		files[k] = v
	}
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o755); err != nil {
		t.Fatal(err)
	}
}

// ytdlpSetup prepares the app for real in dir, as Keep does, and returns
// a function that runs yt-dlp as a start does then (deciding which to run)
// and reports what ran.
func ytdlpSetup(t *testing.T, dir, real string) (appErr error, run func() []string) {
	t.Helper()
	app, appErr := Prepare(dir, real)
	if appErr == nil {
		removeOthers(filepath.Join(dir, apps), filepath.Base(app.app)) // as Keep does at the start
	} // on failure inspect the folder before cleanup
	return appErr, func() []string {
		t.Helper()
		out := filepath.Join(dir, "out")
		os.Remove(out)
		path, args := Command(dir, real, app)
		cmd := exec.Command(path, append(args, "-o", "-", "--", "https://example.invalid/a")...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		b, _ := os.ReadFile(out)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

func needPython(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3")
	}
}

func appDirs(t *testing.T, dir string) []string {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join(dir, "yt-dlp-app"))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// TestYtdlpZipAppRunsUnpacked: a yt-dlp that is a Python zip application is
// unpacked and precompiled once, and the unpacked copy runs with the same
// isolation arguments.
func TestYtdlpZipAppRunsUnpacked(t *testing.T) {
	needPython(t)
	dir := filepath.Join(t.TempDir(), "it's cache")
	os.MkdirAll(dir, 0o755)
	real := filepath.Join(dir, "real yt-dlp")
	zipApp(t, real, "#!/usr/bin/env python3", "v1", filepath.Join(dir, "out"), nil)
	appErr, run := ytdlpSetup(t, dir, real)
	if appErr != nil {
		t.Fatal(appErr)
	}
	apps := appDirs(t, dir)
	if len(apps) != 1 {
		t.Fatalf("app folders %q, want one", apps)
	}
	app := filepath.Join(dir, "yt-dlp-app", apps[0])
	got := run()
	want := []string{"v1", filepath.Join(app, "mod"), "--ignore-config", "--cache-dir", filepath.Join(dir, "yt-dlp"),
		"-o", "-", "--", "https://example.invalid/a"}
	if !slices.Equal(got, want) {
		t.Fatalf("ran %q, want %q", got, want)
	}
	if m, _ := filepath.Glob(filepath.Join(app, "mod", "__pycache__", "__init__.*.pyc")); len(m) == 0 {
		t.Fatal("not precompiled")
	}
	// The same version again: the unpacked copy is used as it is.
	os.WriteFile(filepath.Join(app, "kept"), nil, 0o644)
	if appErr, _ = ytdlpSetup(t, dir, real); appErr != nil {
		t.Fatal(appErr)
	}
	if _, err := os.Stat(filepath.Join(app, "kept")); err != nil {
		t.Fatal("the same version was unpacked again")
	}
	if a := appDirs(t, dir); !slices.Equal(a, apps) {
		t.Fatalf("app folders %q, want %q", a, apps)
	}
	// Files that are gone or empty by now: it is unpacked anew.
	for _, damage := range []func(string) error{os.Remove, func(name string) error { return os.Truncate(name, 0) }} {
		if err := damage(filepath.Join(app, "mod", "__init__.py")); err != nil {
			t.Fatal(err)
		}
		if appErr, run = ytdlpSetup(t, dir, real); appErr != nil {
			t.Fatal(appErr)
		}
		if got := run(); !slices.Equal(got, want) {
			t.Fatalf("damaged, it ran %q, want %q", got, want)
		}
	}
}

// TestYtdlpNewVersionReplacesOld: another yt-dlp version gets a folder of
// its own at the next start, and older ones are removed, as is the leftover
// of an interrupted unpacking.
func TestYtdlpNewVersionReplacesOld(t *testing.T) {
	needPython(t)
	dir := t.TempDir()
	real := filepath.Join(dir, "yt-dlp")
	out := filepath.Join(dir, "out")
	zipApp(t, real, "#!/usr/bin/env python3", "v1", out, nil)
	if appErr, _ := ytdlpSetup(t, dir, real); appErr != nil {
		t.Fatal(appErr)
	}
	old := appDirs(t, dir)
	os.MkdirAll(filepath.Join(dir, "yt-dlp-app", "0123.tmp-9"), 0o755)
	zipApp(t, real, "#!/usr/bin/env python3", "v2", out, nil)
	appErr, run := ytdlpSetup(t, dir, real)
	if appErr != nil {
		t.Fatal(appErr)
	}
	apps := appDirs(t, dir)
	if len(apps) != 1 || slices.Equal(apps, old) {
		t.Fatalf("app folders %q (before %q), want only a new one", apps, old)
	}
	if got := run(); got[0] != "v2" || got[1] != filepath.Join(dir, "yt-dlp-app", apps[0], "mod") {
		t.Fatalf("ran %q, want v2 from %s", got[:2], apps[0])
	}
}

// TestYtdlpUpdatedDuringStartUsesNewVersion: yt-dlp updates itself (in
// place, to a file of the same size) after Afloat has read it at start but
// before the copy is published or reused: the new file runs, not the copy of
// the old one.
func TestYtdlpUpdatedDuringStartUsesNewVersion(t *testing.T) {
	needPython(t)
	for _, reuse := range []bool{false, true} {
		t.Run(map[bool]string{false: "new copy", true: "reused copy"}[reuse], func(t *testing.T) {
			dir := t.TempDir()
			real := filepath.Join(dir, "yt-dlp")
			out := filepath.Join(dir, "out")
			zipApp(t, real, "#!/usr/bin/env python3", "v1", out, nil)
			if reuse {
				if appErr, _ := ytdlpSetup(t, dir, real); appErr != nil {
					t.Fatal(appErr)
				}
			}
			appRead = func() { zipApp(t, real, "#!/usr/bin/env python3", "v2", out, nil) }
			t.Cleanup(func() { appRead = func() {} })
			_, run := ytdlpSetup(t, dir, real)
			appRead = func() {}
			if got := run(); got[0] != "v2" || got[1] != filepath.Join(real, "mod") {
				t.Fatalf("ran %q, want v2 from the zip", got[:2])
			}
		})
	}
}

// TestYtdlpPluginsBesideItRunsZip: yt-dlp loads plugins from yt-dlp-plugins
// or ytdlp_plugins beside its executable, which the unpacked copy would not
// see: with either there, the zip runs as before.
func TestYtdlpPluginsBesideItRunsZip(t *testing.T) {
	needPython(t)
	for _, plugins := range []string{"yt-dlp-plugins", "ytdlp_plugins"} {
		t.Run(plugins, func(t *testing.T) {
			dir := t.TempDir()
			real := filepath.Join(dir, "yt-dlp")
			zipApp(t, real, "#!/usr/bin/env python3", "v1", filepath.Join(dir, "out"), nil)
			if err := os.Mkdir(filepath.Join(dir, plugins), 0o755); err != nil {
				t.Fatal(err)
			}
			_, run := ytdlpSetup(t, dir, real)
			if got := run(); got[1] != filepath.Join(real, "mod") || got[2] != "--ignore-config" {
				t.Fatalf("ran %q, want the zip with the isolation arguments", got)
			}
		})
	}
}

// TestYtdlpUpdatedWhileRunningUsesNewVersion: when yt-dlp is replaced (it
// updated itself) after the start, the next run is the new file, not the
// copy unpacked from the old one.
func TestYtdlpUpdatedWhileRunningUsesNewVersion(t *testing.T) {
	needPython(t)
	dir := t.TempDir()
	real := filepath.Join(dir, "yt-dlp")
	out := filepath.Join(dir, "out")
	zipApp(t, real, "#!/usr/bin/env python3", "v1", out, nil)
	appErr, run := ytdlpSetup(t, dir, real)
	if appErr != nil {
		t.Fatal(appErr)
	}
	if got := run(); got[0] != "v1" || got[1] == filepath.Join(real, "mod") {
		t.Fatalf("ran %q, want v1 unpacked", got[:2])
	}
	zipApp(t, real, "#!/usr/bin/env python3", "v2", out, nil)
	later := time.Now().Add(5 * time.Second)
	os.Chtimes(real, later, later)
	if got := run(); got[0] != "v2" || got[1] != filepath.Join(real, "mod") {
		t.Fatalf("ran %q, want v2 from the zip", got[:2])
	}
}

// TestYtdlpZipAppFallsBack: an archive that can't be unpacked safely, can't
// be compiled or names an interpreter that can't be found leaves nothing
// unpacked, and the zip runs as it is.
func TestYtdlpZipAppFallsBack(t *testing.T) {
	needPython(t)
	for name, c := range map[string]struct {
		shebang string
		extra   map[string]string
	}{
		"outside":     {"#!/usr/bin/env python3", map[string]string{"../escape.py": ""}},
		"interpreter": {"#!/usr/bin/env no-such-python-afloat", nil},
		"syntax":      {"#!/usr/bin/env python3", map[string]string{"bad.py": "def (:\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			real := filepath.Join(dir, "yt-dlp")
			zipApp(t, real, c.shebang, "v1", filepath.Join(dir, "out"), c.extra)
			appErr, run := ytdlpSetup(t, dir, real)
			if appErr == nil {
				t.Fatal("no error reported")
			}
			if _, err := os.Lstat(filepath.Join(dir, apps, "escape.py")); !os.IsNotExist(err) {
				t.Fatalf("outside the app folder before cleanup: %v", err)
			}
			if a := appDirs(t, dir); len(a) != 0 {
				t.Fatalf("left %q", a)
			}
			if name == "interpreter" {
				return // the zip itself can't run either
			}
			if got := run(); got[1] != filepath.Join(real, "mod") || got[2] != "--ignore-config" {
				t.Fatalf("ran %q, want the zip with the isolation arguments", got)
			}
		})
	}
}

// TestYtdlpNotZipUnchanged: a yt-dlp that is not a zip application (a
// script, a binary) is run as it is, and nothing is unpacked.
func TestYtdlpNotZipUnchanged(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "yt-dlp")
	os.WriteFile(real, []byte("#!/bin/sh\necho ran\n"), 0o755)
	app, err := Prepare(dir, real)
	if err != nil || app != (Copy{}) {
		t.Fatalf("got %+v %v, want nothing", app, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "yt-dlp-app")); err == nil {
		t.Fatal("app folder made")
	}
}
