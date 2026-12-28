package ytdlp

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"afloat/internal/programs"
)

// The release for Linux is a Python zip application: one file, run by the
// computer's Python.
const (
	release = "yt-dlp"
	begins  = "__main__.py" // what is run of an unpacked one
)

// unfit is what the listener is told of one that doesn't run here.
func unfit() string { return "The newest yt-dlp doesn't run here: it needs Python 3.11 or newer." }

func unpacks(b []byte) bool { return bytes.HasPrefix(b, []byte("#!")) && bytes.IndexByte(b, '\n') > 0 }

// runner is the Python that the file asks for.
func runner(b []byte) (string, error) {
	line, _, _ := bytes.Cut(b, []byte("\n"))
	return interpreter(strings.TrimSpace(string(line[2:])))
}

func (c Copy) program() (string, []string) { return c.python, []string{c.app} }

// unpacked is how the file itself runs, where there is no copy of it.
func unpacked(file string) (string, []string, error) {
	python, err := interpreter("/usr/bin/env python3")
	if err != nil {
		return "", nil, errUnfit
	}
	return python, []string{file}, nil
}

// ready compiles a copy, which lies in tmp still. Python can't keep compiled
// modules for a zip, so every yt-dlp run from it compiles them all again;
// unpacked and precompiled, it starts in about half the CPU time. -d: the
// compiled modules name their files in the final folder.
func ready(c Copy, tmp string) error {
	if out, err := exec.Command(c.python, "-I", "-m", "compileall", "-q", "-d", c.app, tmp).CombinedOutput(); err != nil {
		return fmt.Errorf("compiling: %w: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// interpreter is the absolute path of the program a #! line (without the
// #!) names: an absolute path, or /usr/bin/env and a name to find on PATH.
func interpreter(line string) (string, error) {
	f := strings.Fields(line)
	switch {
	case len(f) == 2 && filepath.Base(f[0]) == "env":
		return programs.LookAbs(f[1])
	case len(f) == 1 && filepath.IsAbs(f[0]):
		return exec.LookPath(f[0])
	}
	return "", fmt.Errorf("unsupported #! line %q", line)
}

// inside is the version of a release file, read from it without running it.
func inside(b []byte) string {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return ""
	}
	f, err := zr.Open("yt_dlp/version.py")
	if err != nil {
		return ""
	}
	defer f.Close()
	text, _ := io.ReadAll(io.LimitReader(f, 64<<10))
	if m := regexp.MustCompile(`(?m)^__version__ = ['"]([0-9.]+)['"]`).FindSubmatch(text); m != nil && numbers(string(m[1])) != nil {
		return string(m[1])
	}
	return ""
}

// python says which one is here, so that another one is noticed.
func python() string {
	path, err := interpreter("/usr/bin/env python3")
	if err != nil {
		return "none"
	}
	info, err := os.Stat(path)
	if err != nil {
		return "none"
	}
	return fmt.Sprint(identity(info))
}
