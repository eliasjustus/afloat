// Command sign makes what a downloaded Afloat trusts: the list that names its
// newest version, signed. The key belongs in no repository and with
// no service that builds or hosts the files.
//
//	go run ./tools/sign key FILE              a new key; its public half is printed
//	go run ./tools/sign list FILE ARCHIVE...  the list and its signature, beside the archive
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"afloat/internal/updates"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "sign: "+err.Error())
		os.Exit(1)
	}
}

func run(words []string) error {
	switch {
	case len(words) == 2 && words[0] == "key":
		return newKey(words[1])
	case len(words) == 3 && words[0] == "list":
		return sign(words[1], words[2])
	}
	return errors.New("usage: sign key FILE, or: sign list FILE ARCHIVE")
}

func newKey(file string) error {
	public, secret, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // one that is there stays
	if err != nil {
		return err
	}
	_, err = out.WriteString(base64.StdEncoding.EncodeToString(secret.Seed()) + "\n")
	if err = errors.Join(err, out.Sync(), out.Close()); err != nil {
		return err
	}
	fmt.Println(base64.StdEncoding.EncodeToString(public))
	return nil
}

func sign(file, archive string) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New(file + " holds no key")
	}
	key := ed25519.NewKeyFromSeed(seed)
	var its updates.System
	v, ok := "", false
	for _, its = range updates.Systems {
		if v, ok = its.Of(filepath.Base(archive)); ok {
			break
		}
	}
	if !ok {
		return errors.New(archive + " isn't called " + updates.Systems["linux"].Archive("<version>") + " or " + updates.Systems["windows"].Archive("<version>"))
	}
	in, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer in.Close()
	h := sha256.New()
	size, err := io.Copy(h, in)
	if err != nil {
		return err
	}
	list, sig, err := its.Sign(key, v, time.Now().UTC().Format(time.DateOnly), size, h.Sum(nil))
	if err != nil {
		return err
	}
	at := filepath.Join(filepath.Dir(archive), its.List)
	if err := errors.Join(os.WriteFile(at, list, 0o644), os.WriteFile(at+".sig", sig, 0o644)); err != nil {
		return err
	}
	fmt.Printf("%s and its .sig name Afloat %s, signed with the key whose public half is %s\n", at, v, base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)))
	return nil
}
