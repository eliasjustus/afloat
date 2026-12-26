package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"

	"afloat/state"
)

// meetingPlace is the socket's path, in a folder that is this user's alone.
func meetingPlace() (string, error) {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(base) {
		base = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	dir := filepath.Join(base, "afloat")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if own, ok := info.Sys().(*syscall.Stat_t); !ok || !info.IsDir() || int(own.Uid) != os.Getuid() || info.Mode().Perm()&0o077 != 0 {
		return "", errors.New(dir + " must be a folder of yours alone.")
	}
	return filepath.Join(dir, "socket"), nil
}

// accountDirs are the folders of this account's own Afloat, whatever the
// environment says. It fails where HOME is another one.
func accountDirs() (state.Dirs, error) {
	who, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err == nil && os.Getenv("HOME") != who.HomeDir {
		err = errors.New("another home")
	}
	if err != nil {
		return state.Dirs{}, err
	}
	return state.Dirs{State: filepath.Join(who.HomeDir, ".local", "state", "afloat")}, nil
}

func dial(place string) (net.Conn, error) { return net.Dial("unix", place) }

// listen opens the door there. The folder's lock is held, so a socket that is
// there is a dead one.
func listen(place string) (net.Listener, error) {
	if err := os.Remove(place); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return net.Listen("unix", place)
}

func letFront() {} // the token does it

// privately is a folder for this user alone that is gone with the session.
func privately(place string) string { return filepath.Dir(place) }

// isFull says that something wasn't written for want of room.
func isFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

func first() {} // it gets its turn as it is

func notPrivately() {} // it goes with the session

// alones are the folders that one player has for itself.
func alones(dirs state.Dirs, place string) []string {
	return []string{dirs.State, dirs.Cache, filepath.Dir(place)}
}
