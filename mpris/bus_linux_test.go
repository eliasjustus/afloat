package mpris

import (
	"os"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"afloat/internal/ownbus"
)

func TestMain(m *testing.M) { os.Exit(ownbus.Main(m)) }

// privateBus connects to the session bus, which must be a private one
// (dbus-run-session) the test may take names on: AFLOAT_PRIVATE_BUS=1
// says it is. Without it the test is skipped, so a plain go test never
// touches the desktop's bus.
func privateBus(t *testing.T) *dbus.Conn {
	t.Helper()
	if !ownbus.Here() {
		t.Skip("needs dbus-run-session for a private bus")
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// takeName gives the name to a new connection of its own, as another
// process holding it.
func takeName(t *testing.T) *dbus.Conn {
	t.Helper()
	other, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	if r, err := other.RequestName(Name, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("other owner: %v %v", r, err)
	}
	return other
}

func owner(conn *dbus.Conn) string {
	var o string
	if err := conn.BusObject().Call("org.freedesktop.DBus.GetNameOwner", 0, Name).Store(&o); err != nil {
		return ""
	}
	return o
}

// playPause calls PlayPause on Name and waits for it to reach cmds.
func playPause(t *testing.T, conn *dbus.Conn, cmds chan Command) {
	t.Helper()
	if err := conn.Object(Name, objectPath).Call(playerIface+".PlayPause", 0).Err; err != nil {
		t.Fatalf("PlayPause: %v", err)
	}
	select {
	case c := <-cmds:
		if c.Kind != PlayPause {
			t.Fatalf("got %+v", c)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("PlayPause did not arrive")
	}
}

// waitOwner waits until want owns Name.
func waitOwner(t *testing.T, client *dbus.Conn, want *dbus.Conn) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); owner(client) != want.Names()[0]; {
		if time.Now().After(end) {
			t.Fatalf("name owned by %q, not by Afloat", owner(client))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestFreeNameIsTakenAtOnce: with nobody on the name, the controls work as
// soon as New returns.
func TestFreeNameIsTakenAtOnce(t *testing.T) {
	client := privateBus(t)
	cmds := make(chan Command, 4)
	s, err := New(func(c Command) { cmds <- c })
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if owner(client) != s.conn.Names()[0] {
		t.Fatal("not the owner when New returned")
	}
	playPause(t, client, cmds)
}

// TestTakenNameIsWaitedFor (M1): if another process holds the name when
// Afloat starts, Afloat waits in the bus's queue and its controls work as
// soon as the other one leaves, without a restart.
func TestTakenNameIsWaitedFor(t *testing.T) {
	client := privateBus(t)
	other := takeName(t)

	cmds := make(chan Command, 4)
	s, err := New(func(c Command) { cmds <- c })
	if err != nil {
		t.Fatalf("New with the name taken: %v", err)
	}
	defer s.Close()
	if owner(client) == s.conn.Names()[0] {
		t.Fatal("owner while another process holds the name")
	}
	select {
	case <-s.Acquired():
		t.Fatal("Acquired closed while another process holds the name")
	default:
	}

	other.Close() // the old owner leaves
	waitOwner(t, client, s.conn)
	select {
	case <-s.Acquired():
	case <-time.After(5 * time.Second):
		t.Fatal("Acquired not closed after the name passed to Afloat")
	}
	playPause(t, client, cmds)
}

// TestCloseWhileWaitingLeavesTheQueue: an Afloat that quits while still
// waiting does not take the name afterwards.
func TestCloseWhileWaitingLeavesTheQueue(t *testing.T) {
	client := privateBus(t)
	other := takeName(t)
	s, err := New(func(Command) {})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	other.ReleaseName(Name)
	if o := owner(client); o != "" {
		t.Fatalf("name owned by %s after both left", o)
	}
}

// TestUpdateAfterTheConnectionClosed: with the bus gone, Update returns an
// error instead of panicking, and keeps doing so; Seeked and Close do not
// panic either.
func TestUpdateAfterTheConnectionClosed(t *testing.T) {
	privateBus(t)
	s, err := New(func(Command) {})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Update(State{Status: Playing, Track: 1, Title: "a"}); err != nil {
		t.Fatalf("Update on a live bus: %v", err)
	}
	s.conn.Close() // as the bus going away does
	if err := s.Update(State{Status: Paused, Track: 1, Title: "a"}); err == nil {
		t.Fatal("Update on a closed connection returned no error")
	}
	if err := s.Update(State{Status: Playing, Track: 2, Title: "b"}); err == nil {
		t.Fatal("a later Update returned no error")
	}
	s.Seeked(time.Second)
}

// TestPublishedMetadataIsNeverChangedInPlace: a value handed out for a
// read (a reply the bus library is still encoding) must not change when
// the next track is published. The properties package used to store the
// new metadata into the map it had handed out, and a reply being encoded
// meanwhile crashed the window ("concurrent map iteration and map write").
func TestPublishedMetadataIsNeverChangedInPlace(t *testing.T) {
	privateBus(t)
	s, err := New(func(Command) {})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Update(State{Status: Playing, Track: 1, Title: "first", Artist: "A"}); err != nil {
		t.Fatal(err)
	}
	v, derr := s.props.Get(playerIface, "Metadata")
	if derr != nil {
		t.Fatal(derr)
	}
	held := v.Value().(map[string]dbus.Variant)
	all, derr := s.props.GetAll(playerIface)
	if derr != nil {
		t.Fatal(derr)
	}
	heldAll := all["Metadata"].Value().(map[string]dbus.Variant)
	if err := s.Update(State{Status: Playing, Track: 2, Title: "second"}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []map[string]dbus.Variant{held, heldAll} {
		if m["xesam:title"].Value() != "first" || m["mpris:trackid"].Value() != trackPath(1) {
			t.Fatalf("a value handed out before was changed by the next track: %v", m)
		}
	}
	now, _ := s.props.Get(playerIface, "Metadata")
	if now.Value().(map[string]dbus.Variant)["xesam:title"].Value() != "second" {
		t.Fatalf("the next track was not published: %v", now)
	}
}

// TestReadsWhileTracksChange reads the properties over the bus from several
// clients while tracks change; run with -race it also catches a shared map.
func TestReadsWhileTracksChange(t *testing.T) {
	client := privateBus(t)
	s, err := New(func(Command) {})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	stop := make(chan struct{})
	var readers sync.WaitGroup
	defer readers.Wait()
	defer close(stop)
	for range 4 {
		readers.Go(func() {
			obj := client.Object(Name, objectPath)
			for {
				var all map[string]dbus.Variant
				if err := obj.Call("org.freedesktop.DBus.Properties.GetAll", 0, playerIface).Store(&all); err != nil {
					t.Errorf("GetAll: %v", err)
					return
				}
				var md dbus.Variant
				if err := obj.Call("org.freedesktop.DBus.Properties.Get", 0, playerIface, "Metadata").Store(&md); err != nil {
					t.Errorf("Metadata: %v", err)
					return
				}
				select {
				case <-stop:
					return
				default:
				}
			}
		})
	}
	for n := uint64(1); n <= 2000; n++ {
		if err := s.Update(State{Status: Playing, Track: n, Title: "t", Artist: "a", Position: time.Duration(n)}); err != nil {
			t.Fatal(err)
		}
	}
}
