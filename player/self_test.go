package player

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"afloat/internal/version"
)

type news struct{ version.Updates }

func (n *news) State() version.Updates { return n.Updates }
func (n *news) Let(on bool)            { n.On = on }

func TestItself(t *testing.T) {
	was := version.Number
	defer func() { version.Number = was }()
	version.Number = ""
	at(t, func(d *desk) {
		v := d.window(nil, nil)
		if v.self.Keeps != "" || !strings.HasPrefix(v.self.Line, "built from source") || v.self.Version != "" {
			t.Errorf("built from source: %+v", v.self)
		}
		d.want("built from source", "updates")
		if _, err := d.Do(t.Context(), "/", []string{"updates", "on"}); err == nil {
			t.Error("it can be turned on where it can't be done")
		}
		v.ask(ask{Do: "updates", On: true}) // and nothing breaks
	})
	version.Number = "1.0"
	at(t, func(d *desk) {
		n := &news{version.Updates{Can: true, On: true, From: "example.org"}}
		d.on(func() (string, error) { d.Newer = n; return "", nil })
		v := d.window(nil, nil)
		heard := time.Date(2026, 12, 24, 12, 0, 0, 0, time.Local)
		for _, c := range []struct {
			with  version.Updates
			line  string
			ready string
		}{
			{version.Updates{}, "1.0", ""},
			{version.Updates{Heard: heard}, "1.0, the newest on 24 Dec 2026", ""},
			{version.Updates{Heard: heard, Seen: "1.1"}, "1.0, 1.1 couldn't be fetched yet", ""},
			{version.Updates{Heard: heard, Seen: "1.1", Left: true}, "1.0, as 1.1 doesn't start here", ""},
			{version.Updates{Heard: heard, Seen: "1.1", Left: true, Back: true}, "1.0, you went back from 1.1", ""},
			{version.Updates{Heard: heard, Seen: "1.1", Ready: true}, "1.0", "1.1"},
		} {
			c.with.Can, c.with.On, c.with.From = true, true, "example.org"
			d.on(func() (string, error) { n.Updates = c.with; return "", nil }) // the windows hear of it by themselves
			synctest.Wait()
			if v.self != (toldSelf{"1.0", c.line, "on", "example.org", c.ready, false, ""}) {
				t.Errorf("%+v, not %q", v.self, c.line)
			}
		}
		d.want("1.1 is ready and comes with the next start", "updates")
		if v.ask(ask{Do: "updates"}); n.On || v.self.Keeps != "off" || !d.settings().LeaveSelf {
			t.Errorf("turned off: %v, %+v, kept %v", n.On, v.self, d.settings().LeaveSelf)
		}
		d.want("ready", "updates on")
		if !n.On || d.settings().LeaveSelf {
			t.Error("it isn't on again")
		}
		n.Ready = false
		d.want("asks example.org every day", "updates")
		d.want("doesn't look", "updates off")
	})
}

// Sources that were added keep up to date by the same switch, and whoever is
// asked for them is named.
func TestAddedSourcesAreKeptUpToDate(t *testing.T) {
	was := version.Number
	defer func() { version.Number = was }()
	version.Number = "1.0"
	at(t, func(d *desk) {
		n := d.empties()
		n.site = "sources.example"
		v := d.window(nil, nil)
		d.want("^Sources that you add aren't kept up to date.$", "updates off") // also before there is one
		d.want("^Sources that you add are kept up to date from now on.$", "updates on")
		d.on(func() (string, error) { d.LeaveSelf(); return "", nil }) // as where the settings can't be read
		if !d.settings().LeaveSelf || !slices.Equal(n.renews, []bool{false, true, false}) {
			t.Errorf("it is still looked for: %v", n.renews)
		}
		d.want("up to date from now on", "updates on")
		n.renews = nil
		if v.self.Keeps != "" {
			t.Errorf("none is here: %+v", v.self)
		}
		v.ask(ask{Do: "addsource", Text: "soundcloud"})
		n.from = "https://sources.example/a.list"
		v.ask(ask{Do: "addsource", Text: "soundcloud"})
		if synctest.Wait(); v.self.Keeps != "on" || v.self.From != "" || v.self.Also != "sources.example" {
			t.Errorf("one is here: %+v", v.self)
		}
		if v.ask(ask{Do: "updates"}); v.self.Keeps != "off" || !d.settings().LeaveSelf || !slices.Equal(n.renews, []bool{false}) {
			t.Errorf("turned off: %+v, %v", v.self, n.renews)
		}
		d.want("For its sources it asks sources.example every day", "updates on")
		if d.settings().LeaveSelf || !slices.Equal(n.renews, []bool{false, true}) {
			t.Errorf("turned on: %v", n.renews)
		}
		d.want("off", "sources soundcloud off") // then nobody is asked
		if synctest.Wait(); v.self.Keeps != "" {
			t.Errorf("it is off: %+v", v.self)
		}
		d.want("on", "sources soundcloud on")
		d.on(func() (string, error) {
			d.Newer = &news{version.Updates{Can: true, On: true, From: "example.org"}}
			return "", nil
		})
		if synctest.Wait(); v.self.From != "example.org" || v.self.Also != "sources.example" {
			t.Errorf("both: %+v", v.self)
		}
		d.want("asks example.org and sources.example every day", "updates")
	})
}

func TestUpdateSwitchIgnoresCase(t *testing.T) {
	at(t, func(d *desk) {
		n := &news{version.Updates{Can: true, From: "example.org"}}
		a := d.empties()
		d.on(func() (string, error) { d.Newer = n; return "", nil })
		for _, word := range []string{"ON", "Off", "On"} {
			d.want("^Afloat", "updates "+word)
			want := strings.EqualFold(word, "on")
			if n.On != want || d.settings().LeaveSelf == want || len(a.renews) == 0 || a.renews[len(a.renews)-1] != want {
				t.Errorf("%s: player %v, sources %v", word, n.On, a.renews)
			}
		}
	})
}
