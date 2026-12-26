// Package portal asks the desktop for what only it can show: a dialog in
// which the listener chooses a file.
package portal

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"

	"github.com/godbus/dbus/v5"
)

// ErrNone says that nothing was chosen.
var ErrNone = errors.New("portal: nothing was chosen")

const (
	desktop = "org.freedesktop.portal.Desktop"
	request = "org.freedesktop.portal.Request"
)

type (
	pattern struct {
		Kind uint32 // 0: a pattern of names
		Text string
	}
	filter struct {
		Name string
		All  []pattern
	}
)

var asked atomic.Uint64

// OpenFile has the listener choose one file whose name fits a pattern, and
// waits for it. The dialog goes away when ctx ends.
func OpenFile(ctx context.Context, title, kind string, names ...string) (string, error) {
	var all []pattern
	for _, n := range names {
		all = append(all, pattern{0, n})
	}
	return open(ctx, title, map[string]dbus.Variant{"filters": dbus.MakeVariant([]filter{{kind, all}})})
}

// OpenFolder is OpenFile for a folder.
func OpenFolder(ctx context.Context, title string) (string, error) {
	return open(ctx, title, map[string]dbus.Variant{"directory": dbus.MakeVariant(true)})
}

func open(ctx context.Context, title string, options map[string]dbus.Variant) (string, error) {
	conn, err := dbus.ConnectSessionBus() // it outlasts ctx, to say that the dialog can go
	if err != nil {
		return "", fmt.Errorf("portal: %w", err)
	}
	defer conn.Close()
	token := fmt.Sprintf("afloat%d", asked.Add(1))
	own := strings.ReplaceAll(strings.TrimPrefix(conn.Names()[0], ":"), ".", "_")
	at := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + own + "/" + token)
	// The answer can come before the call returns.
	if err := conn.AddMatchSignal(dbus.WithMatchObjectPath(at), dbus.WithMatchInterface(request), dbus.WithMatchMember("Response")); err != nil {
		return "", fmt.Errorf("portal: %w", err)
	}
	answers := make(chan *dbus.Signal, 4)
	conn.Signal(answers)
	options["handle_token"] = dbus.MakeVariant(token)
	var got dbus.ObjectPath
	if err := conn.Object(desktop, "/org/freedesktop/portal/desktop").CallWithContext(ctx, "org.freedesktop.portal.FileChooser.OpenFile", 0, "", title, options).Store(&got); err != nil {
		return "", fmt.Errorf("portal: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			conn.Object(desktop, at).Go(request+".Close", dbus.FlagNoReplyExpected, nil)
			return "", ctx.Err()
		case s, ok := <-answers:
			if !ok {
				return "", errors.New("portal: the desktop has gone")
			}
			if s.Path != at || len(s.Body) != 2 {
				continue
			}
			results, _ := s.Body[1].(map[string]dbus.Variant)
			uris, _ := results["uris"].Value().([]string)
			if code, _ := s.Body[0].(uint32); code != 0 || len(uris) == 0 {
				return "", ErrNone
			}
			u, err := url.Parse(uris[0])
			if err != nil || u.Scheme != "file" || u.Path == "" {
				return "", errors.New("portal: what was chosen is no file on this computer")
			}
			return u.Path, nil
		}
	}
}
