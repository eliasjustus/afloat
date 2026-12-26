package ytdlp

import (
	"archive/zip"
	"bytes"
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
