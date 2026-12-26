package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"afloat/internal/programs"
)

const (
	menu   = "app menu"
	partly = "Only a part of Afloat is here. Unpack the whole download first, and open the Afloat in it."
)

// carried is for Windows: here a download is a folder.
func carried(string) (from programs.Folder, starter string, gone func(), err error) {
	return "", "", nil, errors.New("nothing is in it")
}

// tell says it where it is seen: a click has no terminal.
func tell(what string) {
	fmt.Fprintln(os.Stderr, what)
	done := make(chan struct{})
	go func() {
		defer close(done)
		bus, err := dbus.ConnectSessionBus()
		if err != nil {
			return
		}
		defer bus.Close()
		bus.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").Call("org.freedesktop.Notifications.Notify", 0,
			"Afloat", uint32(0), "afloat", "Afloat", strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(what),
			[]string{}, map[string]dbus.Variant{}, int32(-1)).Store(new(uint32))
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

// paper is a file for what is said, which can be removed while it is written.
func paper(dir string) (*os.File, error) { return os.CreateTemp(dir, "said") }

func letFront() {} // the desktop's token does it

func seen() {} // it stays when this process has ended

func outdated() {} // the desktop takes it away by itself
