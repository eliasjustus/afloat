package ytdlp

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"afloat/internal/disk"
)

// Command is how to run yt-dlp, decided at every start: the real
// yt-dlp (an absolute path) or, with an unpacked copy of it (see Prepare),
// that copy with python, as long as the copy is there, real is still the
// file the copy was made from (yt-dlp updates itself) and there are no
// plugins beside real, which yt-dlp loads only from there. Either way it
// runs without the owner's yt-dlp configuration and with its cache in
// cache/yt-dlp, ahead of the engine's own arguments.
func Command(cache, real string, c Copy) (string, []string) {
	args := []string{"--ignore-config", "--cache-dir", filepath.Join(cache, "yt-dlp")}
	if c.app != "" && c.current(real) {
		path, first := c.program()
		return path, append(first, args...)
	}
	return real, args
}

// current reports whether c may run in place of real now.
func (c Copy) current(real string) bool {
	if info, err := os.Stat(filepath.Join(c.app, begins)); err != nil || !info.Mode().IsRegular() {
		return false
	}
	info, err := os.Stat(real)
	return err == nil && !plugged(real) && identity(info) == c.id
}

// plugged says that plugins lie beside real.
func plugged(real string) bool {
	return slices.ContainsFunc([]string{"yt-dlp-plugins", "ytdlp_plugins"}, func(name string) bool {
		_, err := os.Stat(filepath.Join(filepath.Dir(real), name))
		return err == nil
	})
}

// Copy is an unpacked copy of a zipped yt-dlp: python runs app. id is
// the identity of the file it was made from.
type Copy struct {
	python, app string
	id          fileID
}

// apps is the cache's folder of unpacked copies.
const apps = "yt-dlp-app"

// Prepare unpacks real when it is the yt-dlp release file: on Linux a Python
// zip application (a #! line, then a zip archive), on Windows the archive with
// yt-dlp.exe and its Python. The copy is made once per content, in cache/yt-dlp-app/<hash>, on disk as a
// whole before it has that name. Others there are left alone: a lookup may be
// reading them.
//
// It returns the copy; nothing when real is not one, and an
// error with nothing when the copy can't be made: then real is run as it is.
func Prepare(cache, real string) (Copy, error) {
	root := filepath.Join(cache, apps)
	f, err := os.Open(real)
	if err != nil {
		return Copy{}, err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil {
		return Copy{}, err
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return Copy{}, err
	}
	if !unpacks(b) {
		return Copy{}, nil
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return Copy{}, nil
	}
	hasMain := false
	for _, f := range zr.File {
		hasMain = hasMain || f.Name == begins
	}
	if !hasMain {
		return Copy{}, nil
	}

	sum := sha256.Sum256(b)
	name := hex.EncodeToString(sum[:16]) + "-whole" // without that word a power cut could have left its files empty
	c := Copy{app: filepath.Join(root, name)}
	if c.python, err = runner(b); err != nil {
		return Copy{}, err
	}
	// The identity of what was read, from the open file: it holds only if
	// the file did not change while it was read (a replaced file is another
	// inode; the open one is unchanged).
	after, err := f.Stat()
	if err != nil {
		return Copy{}, err
	}
	if after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return Copy{}, errors.New("it changed while it was read")
	}
	c.id = identity(after)
	appRead()

	if complete(zr, c.app) {
		return c, nil
	}
	if err := os.RemoveAll(c.app); err != nil {
		return Copy{}, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return Copy{}, err
	}
	tmp, err := os.MkdirTemp(root, name+".tmp-")
	if err != nil {
		return Copy{}, err
	}
	if err := unzipTo(zr, tmp); err != nil {
		os.RemoveAll(tmp)
		return Copy{}, err
	}
	if err := ready(c, tmp); err != nil {
		os.RemoveAll(tmp)
		return Copy{}, err
	}
	if err := toDisk(tmp); err != nil {
		os.RemoveAll(tmp)
		return Copy{}, err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		os.RemoveAll(tmp)
		return Copy{}, err
	}
	if err := disk.Rename(tmp, c.app); err != nil {
		os.RemoveAll(tmp)
		return Copy{}, err
	}
	return c, nil
}

// appRead runs in Prepare right after real has been read and its
// identity taken; tests change real there.
var appRead = func() {}

// unzipTo writes the regular files and folders of zr into dir. Any other
// entry, or a name that leads out of dir, fails it.
func unzipTo(zr *zip.Reader, dir string) error {
	for _, f := range zr.File {
		if !filepath.IsLocal(f.Name) {
			return fmt.Errorf("unsafe name %q", f.Name)
		}
		path := filepath.Join(dir, f.Name)
		if f.Mode().IsDir() {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
			continue
		}
		if !f.Mode().IsRegular() {
			return fmt.Errorf("%q is not a regular file", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := unzipFile(f, path); err != nil {
			return err
		}
	}
	return nil
}

// complete says that all of zr's files are in dir, as large as they are to be.
func complete(zr *zip.Reader, dir string) bool {
	for _, f := range zr.File {
		if f.Mode().IsDir() {
			continue
		}
		info, err := os.Lstat(filepath.Join(dir, f.Name))
		if err != nil || !info.Mode().IsRegular() || uint64(info.Size()) != f.UncompressedSize64 {
			return false
		}
	}
	return true
}

func unzipFile(f *zip.File, path string) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	return errors.Join(err, w.Close())
}

// removeOthers removes everything in root but keep.
func removeOthers(root string, keep ...string) {
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if !slices.Contains(keep, e.Name()) {
			os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
}

// LookAbs finds name on PATH as an absolute path.
func LookAbs(name string) (string, error) {
	p, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	return filepath.Abs(p)
}
