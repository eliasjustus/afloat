package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"afloat/internal/carry"
	"afloat/internal/programs"
	"afloat/internal/version"
)

// Windows looks at every program and library by itself when it is to run, and
// with Smart App Control refuses one that nobody signed. The signature of the
// file that carries them says nothing of them once they are unpacked.

// inside are the programs in these folders that nobody signed, by the name
// under which each is signed: that says nothing of the version, so that what
// stays the same needn't be signed again.
func inside(folders []string) (map[string]string, error) {
	all, taken := map[string]string{}, map[string]bool{}
	for _, folder := range folders {
		err := filepath.WalkDir(folder, func(path string, e fs.DirEntry, err error) error {
			if err != nil || !e.Type().IsRegular() {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil || !carry.Program(b) {
				return err
			}
			if !carry.Unsigned(b) {
				if _, err := carry.Signed(b); err != nil {
					return fmt.Errorf("%s: %w", path, err)
				}
				return nil
			}
			rel, err := filepath.Rel(folder, path)
			if err != nil {
				return err
			}
			name := called(rel)
			if taken[strings.ToLower(name)] {
				return fmt.Errorf("two programs would be called %s", name)
			}
			taken[strings.ToLower(name)] = true
			all[name] = path
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return all, nil
}

func called(rel string) string {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) > 2 && parts[0] == programs.Inside && version.Is(parts[1]) {
		parts = append([]string{"inside"}, parts[2:]...)
	}
	return strings.Join(parts, "-")
}

// unsigned copies to out what is still to be signed. What signed has of an
// older version goes.
func unsigned(out, signed string, folders []string) error {
	all, err := inside(folders)
	if err != nil {
		return err
	}
	if err := errors.Join(os.RemoveAll(out), os.MkdirAll(out, 0o755), os.MkdirAll(signed, 0o755)); err != nil {
		return err
	}
	had, err := os.ReadDir(signed)
	if err != nil {
		return err
	}
	for _, e := range had {
		at := filepath.Join(signed, e.Name())
		_, err := who(all[e.Name()], at)
		if err == nil {
			delete(all, e.Name())
		} else if err := os.RemoveAll(at); err != nil {
			return err
		}
	}
	for name, path := range all {
		b, err := os.ReadFile(path)
		if err == nil {
			err = os.WriteFile(filepath.Join(out, name), b, 0o755)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// put puts all that was signed in its places, or nothing.
func put(signed string, folders []string) error {
	all, err := inside(folders)
	if err != nil {
		return err
	}
	had, err := os.ReadDir(signed)
	if err != nil {
		return err
	}
	for _, e := range had {
		if all[e.Name()] == "" {
			return fmt.Errorf("nothing that was packed is called %s", e.Name())
		}
	}
	by := map[string][]string{}
	for name, path := range all {
		c, err := who(path, filepath.Join(signed, name))
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		by[c.Subject.String()] = append(by[c.Subject.String()], name)
	}
	if len(by) != 1 {
		says := []string{"not one signed them all. Take away what isn't by the right one, or, with another certificate than before, all, and pack again:"}
		for who, names := range by {
			slices.Sort(names)
			says = append(says, who+": "+strings.Join(names, ", "))
		}
		slices.Sort(says[1:])
		return errors.New(strings.Join(says, "\n"))
	}
	for name, path := range all {
		b, err := os.ReadFile(filepath.Join(signed, name))
		if err == nil {
			err = os.WriteFile(path, b, 0o755)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// whole fails unless every program in the archive, and each of the others, has
// a signature that holds. Ours are by whoever signed one, the file that
// installs them. Windows takes only those that somebody it trusts vouches for:
// that can't be looked up here, but nobody vouches for a certificate that its
// owner made.
func whole(one, archive string, others []string) error {
	b, err := os.ReadFile(one)
	if err != nil {
		return err
	}
	us, err := carry.Signed(b)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(one), err)
	}
	by, found := map[string]int{}, 0
	var bad []error
	look := func(name string, b []byte, ours bool) {
		c, err := carry.Signed(b)
		switch {
		case err != nil:
			bad = append(bad, fmt.Errorf("%s: %w", name, err))
		case bytes.Equal(c.RawIssuer, c.RawSubject):
			bad = append(bad, fmt.Errorf("%s: %s signed it with a certificate made by themselves", name, c.Subject.CommonName))
		case ours && c.Subject.String() != us.Subject.String():
			bad = append(bad, fmt.Errorf("%s: %s signed it, not %s", name, c.Subject.CommonName, us.Subject.CommonName))
		default:
			by[fmt.Sprintf("%s (certificate from %s)", c.Subject.CommonName, c.Issuer.CommonName)]++
		}
	}
	look(filepath.Base(one), b, true)
	in, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer in.Close()
	unzipped, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	for r := tar.NewReader(unzipped); ; {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		b, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		if carry.Program(b) {
			found++
			name := filepath.Base(h.Name)
			look(h.Name, b, strings.HasPrefix(strings.ToLower(name), "afloat"))
		}
	}
	if found == 0 {
		return errors.New("there is no program in it")
	}
	for _, name := range others {
		b, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		look(filepath.Base(name), b, true)
	}
	if err := errors.Join(bad...); err != nil {
		return err
	}
	var says []string
	for name, n := range by {
		says = append(says, fmt.Sprintf("%d by %s", n, name))
	}
	slices.Sort(says)
	fmt.Println("every program for Windows is signed: " + strings.Join(says, ", "))
	return nil
}
