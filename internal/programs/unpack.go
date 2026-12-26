package programs

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	mostFiles    = 5000
	mostUnpacked = 1 << 30
)

// Unpack writes the files and folders of an archive that lie in the folder
// inside into dir. What lies elsewhere is left out. Anything there but a file
// or a folder, or with a name that isn't plain, fails it.
func Unpack(ctx context.Context, from io.Reader, dir, inside string) error {
	z, err := gzip.NewReader(from)
	if err != nil {
		return err
	}
	t := tar.NewReader(z)
	files, room := 0, int64(mostUnpacked)
	for {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return err
		}
		if files++; files > mostFiles {
			return errors.New("there are far too many files in it")
		}
		name, ok := strings.CutPrefix(h.Name, inside)
		if !ok || name == "" {
			continue
		}
		name = strings.TrimSuffix(name, "/")
		if !filepath.IsLocal(name) || path.Clean(name) != name || strings.ContainsAny(name, "\\\x00") {
			return fmt.Errorf("a file is called %.80q", h.Name)
		}
		at := filepath.Join(dir, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			err = os.Mkdir(at, 0o755)
		case tar.TypeReg:
			if Mark(name) { // those are for whoever makes sure of it, and starts it
				continue
			}
			if room -= h.Size; h.Size < 0 || room < 0 {
				return errors.New("it is far too large")
			}
			mode := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			err = fill(at, t, mode)
		default:
			return fmt.Errorf("%.80q is neither a file nor a folder", h.Name)
		}
		if err != nil {
			return err
		}
	}
	_, err = io.Copy(io.Discard, z) // to the end, where its own sum is
	return err
}

func fill(at string, from io.Reader, mode os.FileMode) error {
	f, err := os.OpenFile(at, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, from)
	return errors.Join(err, f.Close())
}
