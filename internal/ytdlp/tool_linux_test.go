package ytdlp

import (
	"archive/zip"
	"bytes"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// tool is a yt-dlp that says its version, and nothing else.
func tool(version string) []byte {
	var b bytes.Buffer
	b.WriteString("#!/usr/bin/env python3\n")
	zw := zip.NewWriter(&b)
	for name, body := range map[string]string{
		"__main__.py":         "import sys\nfrom yt_dlp.version import __version__\nprint(__version__ if '--version' in sys.argv else 'ran ' + __version__)\n",
		"yt_dlp/__init__.py":  "",
		"yt_dlp/version.py":   "# made\n__version__ = '" + version + "'\n",
		"yt_dlp/extra/__a.py": "x = 1\n",
	} {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	return b.Bytes()
}

// A computer that is too busy to answer in time says nothing about a release.
func TestSlowComputer(t *testing.T) {
	o := open(t)
	o.m.release("2027.01.05", 100*time.Hour, tool("2027.01.05"))
	python := filepath.Join(o.bin, "python3")
	real, _ := os.Readlink(python)
	os.Remove(python)
	os.WriteFile(python, []byte("#!/bin/sh\ncase \"$*\" in *--version*) exec /bin/sleep 9;; esac\nexec "+real+" \"$@\"\n"), 0o755)
	idle = time.Second
	defer func() { idle = 20 * time.Second }()
	if got := o.runs(t.Context()); got != ErrNone.Error() || len(o.here()) != 0 {
		t.Fatalf("%s runs, %v is there", got, o.here())
	}
	os.Remove(python)
	os.Symlink(real, python)
	idle = 20 * time.Second
	o.later = 2 * time.Hour
	if got := o.runs(t.Context()); got != "2027.01.05" {
		t.Errorf("then %s runs", got)
	}
}

// its is one as the computer has it.
func its(version string) []byte { return tool(version) }

// needs puts there what it needs.
func needs(t *testing.T, bin string) {
	needPython(t)
	python, _ := exec.LookPath("python3")
	os.Symlink(python, filepath.Join(bin, "python3"))
}

// another puts another Python there, if one is needed.
func another(bin string) bool {
	python := filepath.Join(bin, "python3")
	real, _ := os.Readlink(python)
	os.Remove(python)
	return os.WriteFile(python, []byte("#!/bin/sh\nexec "+real+" \"$@\"\n"), 0o755) == nil
}

// unfitTool is one that doesn't start on this computer.
func unfitTool(version string) []byte {
	bad := tool(version)
	zr, _ := zip.NewReader(bytes.NewReader(bad), int64(len(bad)))
	var b bytes.Buffer
	b.WriteString("#!/usr/bin/env python3\n")
	zw := zip.NewWriter(&b)
	for _, f := range zr.File {
		if f.Name == "__main__.py" {
			w, _ := zw.Create(f.Name)
			w.Write([]byte("raise SystemExit('needs a newer Python')\n"))
		} else {
			zw.Copy(f)
		}
	}
	zw.Close()
	return b.Bytes()
}

func TestLargeReplacement(t *testing.T) {
	o := open(t)
	o.has("2026.12.12")
	if got := o.runs(t.Context()); got != "2026.12.12" {
		t.Fatal(got)
	}
	path := filepath.Join(o.bin, "yt-dlp")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho 2027.01.05\nexit\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, fileLimit); err != nil {
		t.Fatal(err)
	}
	if got := o.State().Version; got != "" {
		t.Errorf("before asking: %q", got)
	}
	if got := o.runs(t.Context()); got != "2027.01.05" || o.State().Version != got {
		t.Errorf("ran %q, says %q", got, o.State().Version)
	}
}

// Keep starts its own probe. Only the probe under test may signal
// that the script was asked, or the file could be replaced too early.
func localTool(t *testing.T) *shop {
	o := &shop{t: t, bin: t.TempDir(), Keeper: &Keeper{cache: t.TempDir(), log: slog.New(slog.DiscardHandler)}}
	needs(t, o.bin)
	t.Setenv("PATH", o.bin)
	return o
}

func TestLateVersion(t *testing.T) {
	o := localTool(t)
	path := filepath.Join(o.bin, "yt-dlp")
	if err := os.WriteFile(path+".new", []byte("#!/bin/sh\n: >\"$0.asked\"\nwhile [ ! -e \"$0.done\" ]; do /bin/sleep .02; done\necho 2026.12.12\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	done := make(chan string, 1)
	go func() { _, v := o.computers(t.Context()); done <- v }()
	defer os.WriteFile(path+".done", nil, 0o600)
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(path + ".asked"); err == nil {
			break
		}
		if time.Since(start) > time.Minute {
			t.Fatal("version wasn't asked")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	o.has("2027.01.05")
	if got := o.runs(t.Context()); got != "2027.01.05" {
		t.Fatal(got)
	}
	if err := os.WriteFile(path+".done", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := <-done; got != "2027.01.05" || o.State().Version != got {
		t.Errorf("answered %q, now %q", got, o.State().Version)
	}
}

// A writer can still have the final bytes open when the startup probe
// runs. Closing that writer changes neither the size nor the timestamp.
func TestVersionWhileBeingInstalled(t *testing.T) {
	o := localTool(t)
	path := filepath.Join(o.bin, "yt-dlp")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString("#!/bin/sh\necho 2027.01.05\n"); err != nil {
		f.Close()
		t.Fatal(err)
	}
	_, first := o.computers(t.Context())
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if first != "" {
		t.Fatalf("helper ran while open for writing: %q", first)
	}
	if _, v := o.computers(t.Context()); v != "2027.01.05" {
		t.Fatalf("after installation: %q", v)
	}
}
