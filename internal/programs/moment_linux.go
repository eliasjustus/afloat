package programs

import "os"

// Moment makes a folder for a moment, in that one or among the temporary ones.
// gone removes it.
func Moment(in, name string) (dir string, gone func(), err error) {
	dir, err = os.MkdirTemp(in, name+"-")
	return dir, func() { os.RemoveAll(dir) }, err
}

func sweep() {} // the system does it
