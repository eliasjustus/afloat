package portal

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"afloat/internal/ownbus"
)

func TestMain(m *testing.M) { os.Exit(ownbus.Main(m)) }

type chooser struct {
	conn   *dbus.Conn
	answer func(at dbus.ObjectPath)
	closed chan bool
	title  string
	filter any
	folder any
}

func (c *chooser) OpenFile(from dbus.Sender, _, title string, options map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	name := []byte(string(from)[1:])
	for i := range name {
		if name[i] == '.' {
			name[i] = '_'
		}
	}
	at := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/" + string(name) + "/" + options["handle_token"].Value().(string))
	c.title, c.filter, c.folder = title, options["filters"].Value(), options["directory"].Value()
	c.conn.Export(c, at, request)
	c.answer(at)
	return at, nil
}

func (c *chooser) Close() *dbus.Error { c.closed <- true; return nil }

func TestOpenFile(t *testing.T) {
	if !ownbus.Here() {
		t.Skip("needs dbus-run-session for a private bus")
	}
	if _, err := OpenFile(t.Context(), "Words", "Words", "*.lrc"); err == nil {
		t.Fatal("a desktop without such a dialog has chosen a file")
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c := &chooser{conn: conn, closed: make(chan bool, 1)}
	conn.Export(c, "/org/freedesktop/portal/desktop", "org.freedesktop.portal.FileChooser")
	if r, err := conn.RequestName(desktop, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatal(r, err)
	}
	says := func(code uint32, uris ...string) func(dbus.ObjectPath) {
		return func(at dbus.ObjectPath) {
			conn.Emit(at, request+".Response", code, map[string]dbus.Variant{"uris": dbus.MakeVariant(uris)})
		}
	}
	for _, x := range []struct {
		answer func(dbus.ObjectPath)
		want   string
		none   bool
	}{
		{says(0, "file:///home/a%20b/w%C3%B6rds.lrc"), "/home/a b/wörds.lrc", false},
		{says(1), "", true},
		{says(0), "", true},
		{says(0, "https://example.com/a.lrc"), "", false},
	} {
		c.answer = x.answer
		got, err := OpenFile(t.Context(), "Choose the words", "Words", "*.lrc")
		if got != x.want || errors.Is(err, ErrNone) != x.none || (err == nil) != (x.want != "") {
			t.Errorf("%q, %v; want %q", got, err, x.want)
		}
	}
	if c.title != "Choose the words" {
		t.Errorf("title %q", c.title)
	}
	if c.filter == nil || c.folder != nil {
		t.Errorf("a file: filter %v, folder %v", c.filter, c.folder)
	}
	c.answer = says(0, "file:///home/a%20b/Musik")
	if got, err := OpenFolder(t.Context(), "Your music"); got != "/home/a b/Musik" || err != nil || c.title != "Your music" || c.filter != nil || c.folder != true {
		t.Errorf("a folder: %q, %v, filter %v, folder %v", got, err, c.filter, c.folder)
	}
	ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	c.answer = func(dbus.ObjectPath) {}
	if _, err := OpenFile(ctx, "", "", "*"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
	select {
	case <-c.closed:
	case <-time.After(3 * time.Second):
		t.Error("the dialog stays")
	}
}
