// Package testpath gives tests what differs from system to system.
package testpath

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

const windows = runtime.GOOS == "windows"

// Of is path, which begins with a slash, as this system has it: that of a file
// that isn't there.
func Of(path string) string {
	if windows {
		return "C:" + filepath.FromSlash(path)
	}
	return path
}

// FFmpeg is the computer's own, which knows more than the one that Afloat
// brings along.
var FFmpeg = func() string {
	if p, err := exec.LookPath("ffmpeg"); windows && err == nil {
		return filepath.ToSlash(p)
	}
	return "/usr/bin/ffmpeg"
}()

// Has says that a file has that mode. On Windows who may read one is said by
// the folder it lies in.
func Has(is fs.FileInfo, mode fs.FileMode) bool { return windows || is.Mode().Perm() == mode }

// Script puts a program there that is a shell's script. On Windows the test's
// computer has a shell at the usual place, and the script a door to it.
func Script(path, text string) error {
	if windows {
		if err := os.WriteFile(path+".cmd", []byte("@C:\\bin\\sh.exe \"%~dpn0\" %*\r\n"), 0o700); err != nil {
			return err
		}
	}
	return os.WriteFile(path, []byte(text), 0o700)
}

// First is a PATH with bin before all that is there.
func First(bin string) string { return bin + string(filepath.ListSeparator) + os.Getenv("PATH") }

// Says is a program, as its file holds it, that says a line, or for "" ends
// badly. On Windows it is made of says/says.c, which lies where AFLOAT_SAYS
// tells.
func Says(line string) string {
	if !windows {
		if line == "" {
			return "#!/bin/sh\nexit 1\n"
		}
		return "#!/bin/sh\necho '" + line + "'\n"
	}
	raw, err := os.ReadFile(os.Getenv("AFLOAT_SAYS"))
	if err != nil {
		panic(err)
	}
	if line != "" {
		line += "\n"
	}
	return string(raw) + "\nSAYS\n" + line
}

// Crashes puts a program there that dies as signal has it die, or on Windows
// with that code.
func Crashes(path, signal string, code uint32) error {
	if windows {
		return os.WriteFile(path+".cmd", fmt.Appendf(nil, "@exit %d\r\n", int32(code)), 0o700)
	}
	return os.WriteFile(path, []byte("#!/bin/sh\nsleep 0.1\nkill -"+signal+" $$\n"), 0o700)
}
