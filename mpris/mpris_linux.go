// Package mpris publishes Afloat as org.mpris.MediaPlayer2.afloat on the
// session bus, so the desktop's media controls and media keys drive it.
//
// Adapted from cliamp's mediactl/service_linux.go and metadata.go (MIT,
// © Bjarne Øverli; see NOTICE). Unlike cliamp, Afloat queues for its name:
// if another process still holds it at start (another Afloat on its way out,
// or one run with other folders), the bus hands it over when that one
// leaves. It never takes the name from its owner.
package mpris

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

// Name is the bus name.
const Name = "org.mpris.MediaPlayer2.afloat"

const (
	objectPath  = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	playerIface = "org.mpris.MediaPlayer2.Player"
)

// Service is the exported player.
type Service struct {
	conn  *dbus.Conn
	props *properties
	h     *handler

	mu     sync.Mutex
	last   State
	failed error // the first failure to publish; nothing is published after it

	acquired chan struct{} // closed once Afloat owns the name
	once     sync.Once
}

const introspectXML = `
<node>
  <interface name="org.mpris.MediaPlayer2">
    <method name="Raise"/>
    <method name="Quit"/>
    <property name="Identity" type="s" access="read"/>
    <property name="CanQuit" type="b" access="read"/>
    <property name="CanRaise" type="b" access="read"/>
    <property name="HasTrackList" type="b" access="read"/>
    <property name="SupportedUriSchemes" type="as" access="read"/>
    <property name="SupportedMimeTypes" type="as" access="read"/>
  </interface>
  <interface name="org.mpris.MediaPlayer2.Player">
    <method name="Next"/>
    <method name="Previous"/>
    <method name="Pause"/>
    <method name="PlayPause"/>
    <method name="Stop"/>
    <method name="Play"/>
    <method name="Seek"><arg direction="in" type="x"/></method>
    <method name="SetPosition"><arg direction="in" type="o"/><arg direction="in" type="x"/></method>
    <method name="OpenUri"><arg direction="in" type="s"/></method>
    <signal name="Seeked"><arg type="x"/></signal>
    <property name="PlaybackStatus" type="s" access="read"/>
    <property name="Rate" type="d" access="read"/>
    <property name="Metadata" type="a{sv}" access="read"/>
    <property name="Position" type="x" access="read"/>
    <property name="MinimumRate" type="d" access="read"/>
    <property name="MaximumRate" type="d" access="read"/>
    <property name="CanGoNext" type="b" access="read"/>
    <property name="CanGoPrevious" type="b" access="read"/>
    <property name="CanPlay" type="b" access="read"/>
    <property name="CanPause" type="b" access="read"/>
    <property name="CanSeek" type="b" access="read"/>
    <property name="CanControl" type="b" access="read"/>
  </interface>
` + introspect.IntrospectDataString + prop.IntrospectDataString + `</node>`

// root is org.mpris.MediaPlayer2. Afloat can neither raise nor be quit
// from the bus (CanRaise and CanQuit are false).
type root struct{}

func (root) Raise() *dbus.Error { return nil }
func (root) Quit() *dbus.Error  { return nil }

// handler is org.mpris.MediaPlayer2.Player: it maps each method to a Command.
type handler struct {
	send func(Command)
}

func (h *handler) Next() *dbus.Error      { h.send(Command{Kind: Next}); return nil }
func (h *handler) Previous() *dbus.Error  { h.send(Command{Kind: Previous}); return nil }
func (h *handler) Pause() *dbus.Error     { h.send(Command{Kind: Pause}); return nil }
func (h *handler) PlayPause() *dbus.Error { h.send(Command{Kind: PlayPause}); return nil }
func (h *handler) Stop() *dbus.Error      { h.send(Command{Kind: Stop}); return nil }
func (h *handler) Play() *dbus.Error      { h.send(Command{Kind: Play}); return nil }

// OpenUri is not supported (no URI schemes are advertised).
func (h *handler) OpenUri(string) *dbus.Error { return nil }

// DoSeek is exported as Seek: the offset is in microseconds.
func (h *handler) DoSeek(offset int64) *dbus.Error {
	h.send(Command{Kind: Seek, Offset: time.Duration(offset) * time.Microsecond})
	return nil
}

// SetPosition passes the position on with the track it is meant for; the
// player ignores it if that is no longer the current track (as the MPRIS
// specification asks), checked when it acts on it. A malformed track id or a
// negative position is dropped here.
func (h *handler) SetPosition(track dbus.ObjectPath, position int64) *dbus.Error {
	n, ok := strings.CutPrefix(string(track), trackPrefix)
	id, err := strconv.ParseUint(n, 10, 64)
	if !ok || err != nil || position < 0 {
		return nil
	}
	h.send(Command{Kind: SetPosition, Track: id, Position: time.Duration(position) * time.Microsecond})
	return nil
}

// New connects to the session bus, exports the player and asks for the
// name. If another process owns it, New still succeeds: Afloat waits in the
// bus's queue and Acquired is closed when the name passes to it. send
// receives every command, from the bus's goroutine; it must not block.
func New(send func(Command)) (*Service, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("mpris: session bus: %w", err)
	}
	s := &Service{conn: conn, h: &handler{send: send}, acquired: make(chan struct{})}
	if err := s.export(); err != nil {
		conn.Close()
		return nil, err
	}
	// The bus says NameAcquired when the name becomes Afloat's, also after
	// a wait in the queue. The channel is closed with the connection.
	sigs := make(chan *dbus.Signal, 8)
	conn.Signal(sigs)
	go func() {
		for sig := range sigs {
			if sig.Name == "org.freedesktop.DBus.NameAcquired" && len(sig.Body) == 1 && sig.Body[0] == Name {
				s.own()
			}
		}
	}()
	reply, err := conn.RequestName(Name, 0)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("mpris: request name: %w", err)
	}
	switch reply {
	case dbus.RequestNameReplyPrimaryOwner:
		s.own()
	case dbus.RequestNameReplyInQueue:
	default:
		conn.Close()
		return nil, fmt.Errorf("mpris: request name: reply %d", reply)
	}
	return s, nil
}

func (s *Service) own() { s.once.Do(func() { close(s.acquired) }) }

// Acquired is closed once Afloat owns the name, so the media controls
// reach it.
func (s *Service) Acquired() <-chan struct{} { return s.acquired }

func (s *Service) export() error {
	if err := s.conn.Export(root{}, objectPath, "org.mpris.MediaPlayer2"); err != nil {
		return fmt.Errorf("mpris: export root: %w", err)
	}
	if err := s.conn.ExportWithMap(s.h, map[string]string{"DoSeek": "Seek"}, objectPath, playerIface); err != nil {
		return fmt.Errorf("mpris: export player: %w", err)
	}
	if err := s.conn.Export(introspect.Introspectable(introspectXML), objectPath,
		"org.freedesktop.DBus.Introspectable"); err != nil {
		return fmt.Errorf("mpris: export introspection: %w", err)
	}
	s.props = &properties{conn: s.conn, m: map[string]map[string]dbus.Variant{
		"org.mpris.MediaPlayer2": {
			"Identity":            dbus.MakeVariant("Afloat"),
			"CanQuit":             dbus.MakeVariant(false),
			"CanRaise":            dbus.MakeVariant(false),
			"HasTrackList":        dbus.MakeVariant(false),
			"SupportedUriSchemes": dbus.MakeVariant([]string{}),
			"SupportedMimeTypes":  dbus.MakeVariant([]string{}),
		},
		playerIface: {
			"PlaybackStatus": dbus.MakeVariant(Stopped),
			"Metadata":       dbus.MakeVariant(Metadata(State{}, trackPath(0))),
			"Position":       dbus.MakeVariant(int64(0)),
			"Rate":           dbus.MakeVariant(1.0),
			"MinimumRate":    dbus.MakeVariant(1.0),
			"MaximumRate":    dbus.MakeVariant(1.0),
			"CanControl":     dbus.MakeVariant(true),
			"CanPlay":        dbus.MakeVariant(true),
			"CanPause":       dbus.MakeVariant(true),
			"CanGoNext":      dbus.MakeVariant(true),
			"CanGoPrevious":  dbus.MakeVariant(true),
			"CanSeek":        dbus.MakeVariant(true),
		},
	}}
	if err := s.conn.Export(s.props, objectPath, "org.freedesktop.DBus.Properties"); err != nil {
		return fmt.Errorf("mpris: export properties: %w", err)
	}
	return nil
}

// properties is org.freedesktop.DBus.Properties for the player, every
// property read-only. A value, once published, is never changed: an update
// puts a new value in its place. godbus's prop package stores a new map into
// the one it handed out for an earlier read, which a reply still being
// encoded on another goroutine was reading: the window crashed with
// "concurrent map iteration and map write" under media-control traffic.
type properties struct {
	conn *dbus.Conn
	mu   sync.RWMutex
	m    map[string]map[string]dbus.Variant
}

func (p *properties) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	props, ok := p.m[iface]
	if !ok {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownInterface", []any{iface})
	}
	v, ok := props[name]
	if !ok {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", []any{name})
	}
	return v, nil
}

func (p *properties) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	props, ok := p.m[iface]
	if !ok {
		return nil, dbus.NewError("org.freedesktop.DBus.Error.UnknownInterface", []any{iface})
	}
	out := make(map[string]dbus.Variant, len(props))
	for k, v := range props {
		out[k] = v
	}
	return out, nil
}

func (p *properties) Set(iface, name string, _ dbus.Variant) *dbus.Error {
	return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", []any{name})
}

// set publishes v as the property's new value and, if emit, tells clients.
func (p *properties) set(iface, name string, v any, emit bool) error {
	nv := dbus.MakeVariant(v)
	p.mu.Lock()
	p.m[iface][name] = nv
	p.mu.Unlock()
	if !emit {
		return nil
	}
	return p.conn.Emit(objectPath, "org.freedesktop.DBus.Properties.PropertiesChanged",
		iface, map[string]dbus.Variant{name: nv}, []string{})
}

// Update publishes st, emitting changes for what differs from the last one.
// If the connection is closed or fails, Update closes it and returns the
// error, then and on every later call: the media controls are gone.
func (s *Service) Update(st State) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed != nil {
		return s.failed
	}
	fail := func(e error) error {
		s.failed = fmt.Errorf("mpris: publish: %w", e)
		s.conn.Close()
		return s.failed
	}
	if st.Status != s.last.Status {
		if err := s.props.set(playerIface, "PlaybackStatus", st.Status, true); err != nil {
			return fail(err)
		}
	}
	if st.Track != s.last.Track || st.Title != s.last.Title || st.Artist != s.last.Artist ||
		st.Length != s.last.Length || st.ArtPath != s.last.ArtPath {
		if err := s.props.set(playerIface, "Metadata", Metadata(st, trackPath(st.Track)), true); err != nil {
			return fail(err)
		}
	}
	if err := s.props.set(playerIface, "Position", st.Position.Microseconds(), false); err != nil {
		return fail(err)
	}
	s.last = st
	return nil
}

// Seeked tells clients the position jumped.
func (s *Service) Seeked(pos time.Duration) {
	if s == nil {
		return
	}
	s.conn.Emit(objectPath, playerIface+".Seeked", pos.Microseconds())
}

// Close releases the name, or its place in the queue for it, and the
// connection.
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.conn.ReleaseName(Name)
	s.conn.Close()
}

const trackPrefix = "/org/mpris/MediaPlayer2/Track/"

func trackPath(n uint64) dbus.ObjectPath {
	return dbus.ObjectPath(trackPrefix + strconv.FormatUint(n, 10))
}

// Metadata is the MPRIS metadata map for st. It always carries every key,
// empty where st has nothing, so a client that merges a change into what it
// holds keeps nothing of the previous track.
func Metadata(st State, track dbus.ObjectPath) map[string]dbus.Variant {
	artists := []string{}
	if a := clean(st.Artist); a != "" {
		artists = []string{a}
	}
	art := ""
	if st.ArtPath != "" {
		u := url.URL{Scheme: "file", Path: clean(st.ArtPath)}
		art = u.String()
	}
	return map[string]dbus.Variant{
		"mpris:trackid": dbus.MakeVariant(track),
		"xesam:title":   dbus.MakeVariant(clean(st.Title)),
		"xesam:artist":  dbus.MakeVariant(artists),
		"mpris:length":  dbus.MakeVariant(max(0, st.Length.Microseconds())),
		"mpris:artUrl":  dbus.MakeVariant(art),
	}
}

// clean makes s a valid D-Bus string.
func clean(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", "")
}

// There says that there is a session bus. Without one the library would start
// one of its own.
func There() bool {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return true
	}
	_, err := os.Stat(filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "bus"))
	return err == nil
}
