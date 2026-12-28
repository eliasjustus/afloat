// Command windows makes the one file that installs Afloat on Windows, and
// what the programs say of themselves there.
//
//	go run ./tools/pack/windows one STARTER ARCHIVE OUT
//	go run ./tools/pack/windows carries FILE ARCHIVE   whether it does
//	go run ./tools/pack/windows signer PACKED SIGNED   who signed what was packed
//	go run ./tools/pack/windows unsigned OUT SIGNED FOLDER...   copies to OUT what has to be signed, but for what SIGNED has
//	go run ./tools/pack/windows put SIGNED FOLDER...   puts what was signed in its places
//	go run ./tools/pack/windows whole ONE ARCHIVE PROGRAM...   whether every program in there is signed
//	go run ./tools/pack/windows about VERSION WHAT ICON MANIFEST OUT.rc
package main

import (
	"bytes"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"afloat/internal/carry"
	"afloat/internal/version"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "windows: "+err.Error())
		os.Exit(1)
	}
}

func run(words []string) error {
	switch {
	case len(words) == 4 && words[0] == "one":
		return one(words[1], words[2], words[3])
	case len(words) == 3 && words[0] == "carries":
		return carries(words[1], words[2])
	case len(words) == 3 && words[0] == "signer":
		return signer(words[1], words[2])
	case len(words) > 3 && words[0] == "unsigned":
		return unsigned(words[1], words[2], words[3:])
	case len(words) > 2 && words[0] == "put":
		return put(words[1], words[2:])
	case len(words) > 2 && words[0] == "whole":
		return whole(words[1], words[2], words[3:])
	case len(words) == 6 && words[0] == "about":
		return about(words[1], words[2], words[3], words[4], words[5])
	}
	return errors.New("usage: one STARTER ARCHIVE OUT, or: carries FILE ARCHIVE, or: signer PACKED SIGNED, or: unsigned OUT SIGNED FOLDER..., or: put SIGNED FOLDER..., or: whole ONE ARCHIVE PROGRAM..., or: about VERSION WHAT ICON MANIFEST OUT.rc")
}

func one(starter, archive, to string) error {
	raw, err := os.ReadFile(starter)
	if err != nil {
		return err
	}
	in, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = out.Write(raw)
	if err == nil {
		err = carry.Append(out, in)
	}
	return errors.Join(err, out.Close())
}

func carries(name, archive string) error {
	file, err := os.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	in, err := carry.Archive(file)
	if err != nil {
		return err
	}
	has, err := io.ReadAll(in)
	want, err2 := os.ReadFile(archive)
	if err := errors.Join(err, err2); err != nil {
		return err
	}
	if !bytes.Equal(has, want) {
		return errors.New("it carries something else")
	}
	return nil
}

func signer(packed, signed string) error {
	c, err := who(packed, signed)
	if err != nil {
		return err
	}
	fmt.Printf("signed for Windows by %s, whose certificate from %s ends on %s\n", c.Subject.CommonName, c.Issuer.CommonName, c.NotAfter.Format("2 January 2006"))
	return nil
}

func who(packed, signed string) (*x509.Certificate, error) {
	a, err := os.ReadFile(packed)
	b, err2 := os.ReadFile(signed)
	if err := errors.Join(err, err2); err != nil {
		return nil, err
	}
	return carry.Signer(a, b)
}

func about(v, what, icon, manifest, to string) error {
	if !version.Is(v) {
		return fmt.Errorf("%q is no version", v)
	}
	n := strings.Split(v, ".")
	for len(n) < 4 {
		n = append(n, "0")
	}
	return os.WriteFile(to, fmt.Appendf(nil, `IDI_ICON1 ICON "%s"
1 24 "%s"
1 VERSIONINFO
FILEVERSION %[3]s
PRODUCTVERSION %[3]s
FILEOS 0x40004
FILETYPE 1
{
 BLOCK "StringFileInfo"
 {
  BLOCK "040904b0"
  {
   VALUE "FileDescription", "%[4]s"
   VALUE "ProductName", "Afloat"
   VALUE "CompanyName", "Afloat"
   VALUE "FileVersion", "%[5]s"
   VALUE "ProductVersion", "%[5]s"
   VALUE "LegalCopyright", "GPL version 3"
  }
 }
 BLOCK "VarFileInfo" { VALUE "Translation", 0x409, 1200 }
}
`, icon, manifest, strings.Join(n, ","), what, v), 0o644)
}
