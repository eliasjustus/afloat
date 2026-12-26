package mpris

import (
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func record() (*handler, *[]Command) {
	var got []Command
	return &handler{send: func(c Command) { got = append(got, c) }}, &got
}

func TestMethodsMapToCommands(t *testing.T) {
	h, got := record()
	h.PlayPause()
	h.Play()
	h.Pause()
	h.Stop()
	h.Next()
	h.Previous()
	h.DoSeek(-5_000_000)
	h.SetPosition(trackPath(3), 42_000_000)
	want := []Command{
		{Kind: PlayPause}, {Kind: Play}, {Kind: Pause}, {Kind: Stop}, {Kind: Next}, {Kind: Previous},
		{Kind: Seek, Offset: -5 * time.Second},
		{Kind: SetPosition, Track: 3, Position: 42 * time.Second},
	}
	if len(*got) != len(want) {
		t.Fatalf("got %v", *got)
	}
	for i := range want {
		if (*got)[i] != want[i] {
			t.Errorf("command %d = %+v, want %+v", i, (*got)[i], want[i])
		}
	}
}

// TestSetPositionCarriesItsTrack: the track id goes with the command, so the
// player checks it when it acts on it; a malformed id or a negative position
// is dropped here.
func TestSetPositionCarriesItsTrack(t *testing.T) {
	h, got := record()
	h.SetPosition(trackPath(2), 1_000_000)
	h.SetPosition("/org/mpris/MediaPlayer2/TrackList/NoTrack", 1_000_000)
	h.SetPosition(trackPath(3), -1)
	if len(*got) != 1 || (*got)[0] != (Command{Kind: SetPosition, Track: 2, Position: time.Second}) {
		t.Fatalf("got %v", *got)
	}
}

func TestMetadata(t *testing.T) {
	m := Metadata(State{Title: "a\x00b", Artist: "Z", Length: 200 * time.Second,
		ArtPath: "/home/u/.cache/afloat/covers/7 x.jpg"}, trackPath(9))
	if v := m["mpris:trackid"].Value(); v != dbus.ObjectPath("/org/mpris/MediaPlayer2/Track/9") {
		t.Errorf("trackid %v", v)
	}
	if v := m["xesam:title"].Value(); v != "ab" {
		t.Errorf("title %q", v)
	}
	if v := m["xesam:artist"].Value().([]string); len(v) != 1 || v[0] != "Z" {
		t.Errorf("artist %v", v)
	}
	if v := m["mpris:length"].Value(); v != int64(200_000_000) {
		t.Errorf("length %v", v)
	}
	if v := m["mpris:artUrl"].Value(); v != "file:///home/u/.cache/afloat/covers/7%20x.jpg" {
		t.Errorf("artUrl %v", v)
	}
	e := Metadata(State{}, trackPath(0))
	if len(e) != len(m) || e["mpris:artUrl"].Value() != "" || len(e["xesam:artist"].Value().([]string)) != 0 ||
		e["xesam:title"].Value() != "" || e["mpris:length"].Value() != int64(0) {
		t.Errorf("empty state metadata %v: every key must be present and empty", e)
	}
}

// TestMetadataReplacesThePreviousTrack stores a track without artist or art
// over one with both, the way the properties package updates a property.
func TestMetadataReplacesThePreviousTrack(t *testing.T) {
	cur := Metadata(State{Title: "a", Artist: "A", Length: time.Minute, ArtPath: "/a.jpg"}, trackPath(1))
	if err := dbus.Store([]any{Metadata(State{Title: "b"}, trackPath(2))}, cur); err != nil {
		t.Fatal(err)
	}
	if a := cur["xesam:artist"].Value().([]string); len(a) != 0 || cur["mpris:artUrl"].Value() != "" ||
		cur["mpris:length"].Value() != int64(0) {
		t.Fatalf("previous track's values kept: %v", cur)
	}
}

func TestGetAllReturnsIndependentPropertyMap(t *testing.T) {
	p := &properties{m: map[string]map[string]dbus.Variant{
		playerIface: {"PlaybackStatus": dbus.MakeVariant(Playing)},
	}}
	all, err := p.GetAll(playerIface)
	if err != nil {
		t.Fatal(err)
	}
	all["PlaybackStatus"] = dbus.MakeVariant(Paused)
	next, err := p.GetAll(playerIface)
	if err != nil {
		t.Fatal(err)
	}
	if got := next["PlaybackStatus"].Value(); got != Playing {
		t.Fatalf("GetAll returned the stored property map: changing the reply changed PlaybackStatus to %v", got)
	}
}
