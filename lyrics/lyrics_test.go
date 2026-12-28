package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// service answers like LRCLIB, from invented records by "artist/title".
func service(t *testing.T, known map[string][]record, asked *[]*http.Request) *Client {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r)
		q := r.URL.Query()
		out := known[q.Get("artist_name")+"/"+q.Get("track_name")]
		if out == nil {
			out = []record{}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(s.Close)
	c := New()
	c.API = s.URL
	return c
}

const anyNumber = -1

func TestFind(t *testing.T) {
	timed := "[00:01.00]Invented line"
	words := func(track, artist string, d float64) record {
		return record{Track: track, Artist: artist, Duration: d, Synced: timed, Plain: "Invented line"}
	}
	known := map[string][]record{
		"Fenn/Lower Mirror":      {words("Lower Mirror", "Fenn", 212), words("lower mirror", "FENN", 180.4)},
		"Wren/Iron (Speed Up)":   {words("Iron - speed up", "Wren, Otto", 101)},
		"Wren/Iron":              {words("Iron", "Wren", 140)},
		"Tessel/Cover Song":      {words("Cover Song", "Somebody Else", 100)},
		"Tessel/Near":            {words("Near Enough", "Tessel", 100)},
		"Tessel/Words Only":      {{Track: "Words Only", Artist: "Tessel", Duration: 100, Plain: "Invented line", Instrumental: false}},
		"Tessel/Hum":             {{Track: "Hum", Artist: "Tessel", Duration: 100, Instrumental: true}},
		"Tessel/Both":            {{Track: "Both", Artist: "Tessel", Duration: 100, Instrumental: true}, words("Both", "Tessel", 102)},
		"Ann/Ann":                {words("Ann", "Joanna", 100)},
		"Tessel/Long":            {{Track: "Long", Artist: "Tessel", Duration: 100, Synced: timed + strings.Repeat("a", mostText+1-len(timed))}},
		"Tessel/Nought":          {{Track: "Nought", Artist: "Tessel", Duration: 100, Synced: "[00:01]a\x00b"}},
		"Мира/Где ты":            {words("где ты", "Мира", 100)},
		"Tessel/The Same Things": {words("Tessel - The Same Things", "Tessel", 100)},
		"The Harbour/Low Tide":   {words("Low Tide", "The Harbour", 240)},
		"theharbour/Second Tide": {words("Second Tide", "The Harbour", 200)},
		"Otto/Slow Bell":         {{Track: "Slow Bell", Artist: "Otto", Duration: 200, Synced: timed}, words("Slow Bell", "Otto", 203), words("Slow Bell", "Joanna", 200)},
		"Live/Tall Bell":         {words("Tall Bell", "Live", 200)},
		"Otto/Tall Bell (Remix)": {words("Tall Bell (Remix)", "Otto", 200)},
		"Reed and Sons/Dusk":     {words("Dusk", "Sons", 200)},
		"Otto/Round Bell":        {words("Round Bell", "Otto", 200)},
		"Otto Live/Round Bell":   {words("Round Bell", "Otto", 200)},
		"Lee/Night":              {words("Night", "Ann Lee", 200)},
		"Lee/Day":                {words("Day", "Otto feat. Lee", 200)},
		"Otto/Only Times":        {{Track: "Only Times", Artist: "Otto", Duration: 200, Synced: "[00:05.00]second\n[00:01.00]first"}},
		"Otto/No Times":          {{Track: "No Times", Artist: "Otto", Duration: 200, Synced: "[ar:Otto]\nInvented line", Plain: "Invented line"}},
		"Otto/Quiet Bell":        {{Track: "Quiet Bell", Artist: "Otto", Duration: 200, Instrumental: true}},
	}
	for _, c := range []struct {
		name, title, artist string
		seconds             int
		want                Kind
		requests            int
		recorded, text      string
	}{
		{"who recorded it is named", "Low Tide", "tapes for the drive", 240, Timed, 2, "The Harbour", timed},
		{"who recorded it, and advertisement", "Low Tide [Official Audio]", "tapes for the drive", 240, Timed, 2, "The Harbour", timed},
		{"named with the recording, another length", "Low Tide", "tapes for the drive", 260, None, 2, "The Harbour", ""},
		{"the same name written together", "Second Tide", "theharbour", 200, Timed, 1, "", timed},
		{"slowed down, the artist after the title", "Slow Bell - Otto (slowed + reverb)", "tapes", 236, Plain, 4, "", "Invented line"},
		{"slowed down, the artist before it", "Otto - Slow Bell (Slowed)", "tapes", 236, Plain, 3, "", "Invented line"},
		{"slowed down, recorded by", "Slow Bell slowed + reverb", "tapes", 236, Plain, 2, "Otto", "Invented line"},
		{"sped up", "Slow Bell (sped up)", "Otto", 160, Plain, 2, "", "Invented line"},
		{"slowed down, only words with times", "Only Times (slowed)", "Otto", 230, Plain, 2, "", "first\nsecond"},
		{"times that can't be read, and plain words", "No Times", "Otto", 200, Plain, 1, "", "Invented line"},
		{"slowed down, without words", "Quiet Bell (slowed)", "Otto", 230, Instrumental, 2, "", ""},
		{"slowed down but shorter", "Slow Bell (slowed)", "Otto", 150, None, 2, "", ""},
		{"sped up but longer", "Slow Bell (sped up)", "Otto", 230, None, 2, "", ""},
		{"slowed down to twice", "Slow Bell (slowed)", "Otto", 400, None, 2, "", ""},
		{"slowed down, somebody else's", "Slow Bell (slowed)", "Fenn", 236, None, 2, "", ""},
		{"longer without saying why", "Slow Bell", "Otto", 236, None, 1, "", ""},
		{"a remix is another song", "Slow Bell (Fenn Remix)", "Otto", 236, None, 1, "", ""},
		{"another version: (Remix)", "Otto - Slow Bell (Remix)", "tapes", 200, None, anyNumber, "Otto", ""},
		{"another version: (Instrumental)", "Otto - Slow Bell (Instrumental)", "tapes", 200, None, anyNumber, "Otto", ""},
		{"another version: (Live)", "Otto - Slow Bell (Live)", "tapes", 200, None, anyNumber, "Otto", ""},
		{"another version: (Acoustic)", "Otto - Slow Bell (Acoustic)", "tapes", 200, None, anyNumber, "Otto", ""},
		{"another version: [Mashup]", "Otto - Slow Bell [Mashup]", "tapes", 200, None, anyNumber, "Otto", ""},
		{"another version: (Bootleg)", "Otto - Slow Bell (Bootleg)", "tapes", 200, None, anyNumber, "Otto", ""},
		{"another version: (Flip)", "Otto - Slow Bell (Flip)", "tapes", 200, None, anyNumber, "Otto", ""},
		{"another version: (Hardstyle)", "Otto - Slow Bell (Hardstyle)", "tapes", 200, None, anyNumber, "Otto", ""},
		{"another version: - Instrumental", "Otto - Slow Bell - Instrumental", "tapes", 200, None, anyNumber, "Otto", ""},
		{"another version: (Official Live Video)", "Otto - Slow Bell (Official Live Video)", "tapes", 200, None, anyNumber, "Otto", ""},
		{"another version: (Remix) (slowed)", "Otto - Slow Bell (Remix) (slowed)", "tapes", 236, None, anyNumber, "Otto", ""},
		{"another version: (slowed remix)", "Otto - Slow Bell (slowed remix)", "tapes", 236, None, anyNumber, "Otto", ""},
		{"made by somebody called like a version", "Round Bell (prod. Techno Tom)", "Otto", 200, Timed, 1, "", ""},
		{"with somebody called like a version", "Round Bell ft. Mara Live", "Otto", 200, Timed, 1, "", ""},
		{"given away by a label called like a version", "Otto - Round Bell [Free DL on Hardcore Records]", "tapes", 200, Timed, 1, "", ""},
		{"another version by who is called so", "Round Bell (Live)", "Otto Live", 200, None, anyNumber, "", ""},
		{"slowed down, a band with and in its name", "Dusk (slowed)", "Reed and Sons", 236, None, anyNumber, "", ""},
		{"an artist called like a version", "Live - Tall Bell", "tapes", 200, Timed, 1, "", ""},
		{"another version that has its own words", "Tall Bell (Remix)", "tapes", 200, Timed, 2, "Otto", ""},
		{"slowed down, among advertisement", "Slow Bell (slowed tiktok audio)", "Otto", 236, Plain, 1, "", "Invented line"},
		{"slowed down, an artist whose name is part of another's", "Night (slowed)", "Lee", 300, None, 2, "", ""},
		{"slowed down, one of two artists", "Day (slowed)", "Lee", 236, Plain, 2, "", "Invented line"},
		{"the version of this length", "Lower Mirror", "Fenn", 180, Timed, 1, "", ""},
		{"another length is another version", "Lower Mirror", "Fenn", 196, None, 1, "", ""},
		{"no length", "Lower Mirror", "Fenn", 0, None, 0, "", ""},
		{"the artist stands in the title", "Wren - Iron [OUT NOW]", "Some Label", 140, Timed, 1, "", ""},
		{"the artist stands after the title", "Iron - Wren", "Some Label", 140, Timed, 2, "", ""},
		{"the version belongs to the name", "Wren - Iron (Speed Up)", "Wren", 101, Timed, 1, "", ""},
		{"somebody else's song of that name", "Cover Song", "Tessel", 100, None, 1, "", ""},
		{"a name that only begins so", "Near", "Tessel", 100, None, 1, "", ""},
		{"part of a name is no name", "Ann", "Ann", 100, None, 1, "", ""},
		{"words without times", "Words Only", "Tessel", 100, Plain, 1, "", ""},
		{"instrumental", "Hum", "Tessel", 100, Instrumental, 1, "", ""},
		{"words before instrumental", "Both", "Tessel", 100, Timed, 1, "", ""},
		{"too long to keep", "Long", "Tessel", 100, None, 1, "", ""},
		{"not text", "Nought", "Tessel", 100, None, 1, "", ""},
		{"decorated letters", "𝐋𝐨𝐰𝐞𝐫 𝐌𝐢𝐫𝐫𝐨𝐫", "Fenn", 180, Timed, 1, "", ""},
		{"other scripts", "Где Ты", "Мира", 100, None, 1, "", ""},
		{"other scripts, as written", "Где ты", "Мира", 100, Timed, 1, "", ""},
		{"the artist once more in their title", "The Same Things", "Tessel", 100, Timed, 1, "", ""},
		{"a title of signs", "♥ - ♥", "♥", 100, None, 0, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var asked []*http.Request
			got, err := service(t, known, &asked).Find(t.Context(), Song{Title: c.title, Artist: c.artist, Recorded: c.recorded, Length: time.Duration(c.seconds) * time.Second})
			if err != nil || got.Kind != c.want || c.requests != anyNumber && len(asked) != c.requests {
				t.Fatalf("got %v after %d requests (%v), want %v after %d", got.Kind, len(asked), err, c.want, c.requests)
			}
			if c.text != "" && got.Text != c.text || c.text == "" && c.want == Timed && got.Text != timed {
				t.Fatalf("got %q", got.Text)
			}
		})
	}
}

// Nothing but the title and the artist goes out, under no name of the user's.
func TestRequestHoldsTitleAndArtistOnly(t *testing.T) {
	var asked []*http.Request
	c := service(t, nil, &asked)
	if _, err := c.Find(t.Context(), Song{Title: "Lower Mirror", Artist: "Fenn", Length: 180 * time.Second}); err != nil || len(asked) != 1 {
		t.Fatal(err, len(asked))
	}
	r := asked[0]
	if want := (url.Values{"track_name": {"Lower Mirror"}, "artist_name": {"Fenn"}}).Encode(); r.URL.Path != "/api/search" || r.URL.RawQuery != want {
		t.Fatalf("asked %s", r.URL)
	}
	for name := range r.Header {
		if name != "User-Agent" && name != "Accept-Encoding" {
			t.Errorf("the request carries %s", name)
		}
	}
	if r.Header.Get("User-Agent") != agent {
		t.Errorf("the client calls itself %q", r.Header.Get("User-Agent"))
	}
}

func TestToldToWaitItAsksNothingMore(t *testing.T) {
	asked := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer s.Close()
	c := New()
	c.API = s.URL
	for range 3 {
		if _, err := c.Find(t.Context(), Song{Title: "Other - Lower Mirror", Artist: "Fenn", Length: 180 * time.Second}); !errors.Is(err, ErrBusy) {
			t.Fatalf("got %v", err)
		}
	}
	if asked != 1 {
		t.Fatalf("asked %d times while told to wait", asked)
	}
	if until := time.Until(c.until); until <= 0 || until > 1300*time.Millisecond {
		t.Fatalf("waits %v for a Retry-After of 1 s", until)
	}
	c.until = time.Now()
	if _, err := c.Find(t.Context(), Song{Title: "Lower Mirror", Artist: "Fenn", Length: 180 * time.Second}); !errors.Is(err, ErrBusy) || asked != 2 {
		t.Fatalf("after the wait: %v, asked %d", err, asked)
	}
}

func TestFailuresAreNotNothingFound(t *testing.T) {
	answer := func(w http.ResponseWriter) {}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { answer(w) }))
	defer s.Close()
	for name, f := range map[string]func(http.ResponseWriter){
		"an error": func(w http.ResponseWriter) { w.WriteHeader(500) },
		"not json": func(w http.ResponseWriter) { _, _ = w.Write([]byte("<html>")) },
		"another host": func(w http.ResponseWriter) {
			w.Header().Set("Location", "https://example.invalid/")
			w.WriteHeader(302)
		},
	} {
		answer = f
		c := New()
		c.API = s.URL
		_, err := c.Find(t.Context(), Song{Title: "Lower Mirror", Artist: "Fenn", Length: 180 * time.Second})
		if err == nil || errors.Is(err, ErrBusy) || strings.Contains(err.Error(), "Mirror") {
			t.Errorf("%s: %v", name, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := New().Find(ctx, Song{Title: "Lower Mirror", Artist: "Fenn", Length: 180 * time.Second}); !errors.Is(err, context.Canceled) {
		t.Errorf("given up: %v", err)
	}
}

func TestPause(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	for after, want := range map[string]time.Duration{"": 30 * time.Second, "0": time.Second, "7": 7 * time.Second, "-3": 30 * time.Second,
		"x": 30 * time.Second, now.Add(time.Minute).Format(http.TimeFormat): time.Minute, "999999999": 24 * time.Hour} {
		if got := pause(after, now); got < want || got > want*13/10 {
			t.Errorf("Retry-After %q: %v", after, got)
		}
	}
}
