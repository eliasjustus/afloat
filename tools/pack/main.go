// Pack makes the file with which a source is added to Afloat.
//
//	pack -new -key <file>            makes a key and prints its public half
//	pack -key <file> -id soundcloud -name SoundCloud -version 0.1 [-from https://...] [-system linux-amd64] <program> <folder>
//
// The key's file is its maker's secret. Whoever has it can give out newer
// versions to everybody who added one.
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"afloat/internal/outside"
	"afloat/library"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pack:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	f := flag.NewFlagSet("pack", flag.ContinueOnError)
	anew, key := f.Bool("new", false, "make a key"), f.String("key", "", "the key's file")
	id, name, version := f.String("id", "", ""), f.String("name", "", ""), f.String("version", "", "")
	from, system := f.String("from", "", "the https folder with newer ones"), f.String("system", outside.System, "")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *key == "" {
		return errors.New("which key?")
	}
	if *anew {
		_, secret, err := ed25519.GenerateKey(nil)
		if err != nil {
			return err
		}
		to, err := os.OpenFile(*key, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // never over another
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(to, base64.StdEncoding.EncodeToString(secret.Seed()))
		if err = errors.Join(err, to.Sync(), to.Close()); err == nil {
			fmt.Println(public(secret))
		}
		return err
	}
	raw, err := os.ReadFile(*key)
	if err != nil {
		return err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("that isn't a key")
	}
	if f.NArg() != 2 {
		return errors.New("which program, and into which folder?")
	}
	program, err := os.ReadFile(f.Arg(0))
	if err != nil {
		return err
	}
	a := outside.About{ID: library.Source(*id), Name: *name, Version: *version, System: *system, From: *from}
	file, list, err := outside.Make(a, program, ed25519.NewKeyFromSeed(seed))
	if err != nil {
		return err
	}
	fileName, listName := a.Files()
	if err := os.WriteFile(filepath.Join(f.Arg(1), fileName), file, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(f.Arg(1), listName), list, 0o644) // last: it says that the file is there
}

func public(k ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey))
}
