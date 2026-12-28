package programs

import (
	"os"
	"os/exec"
	"path/filepath"
)

// parts is the folder of a version's own helpers.
const parts = "parts"

// own is the folder of this program, links followed.
var own = func() string {
	self, err := os.Executable()
	if err == nil {
		self, err = filepath.EvalSymlinks(self)
	}
	if err != nil {
		return ""
	}
	return filepath.Dir(self)
}()

// Find is where a helper of that name is: the one that came with this version,
// else the computer's.
func Find(name string) (string, error) { return find(own, name) }

func find(own, name string) (string, error) {
	if own != "" && filepath.Base(name) == name {
		if p, err := exec.LookPath(filepath.Join(own, parts, name)); err == nil {
			return p, nil
		}
	}
	return LookAbs(name)
}

// LookAbs finds name on PATH as an absolute path.
func LookAbs(name string) (string, error) {
	p, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	return filepath.Abs(p)
}
