package feedback

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

// inboxOf answers as it is told and says what came.
func inboxOf(t *testing.T, answer func(http.ResponseWriter, *http.Request)) (*Sender, *[]map[string]string) {
	t.Helper()
	var came []map[string]string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var m map[string]string
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Error(err)
		}
		if r.Method != "POST" || r.URL.Path != "/messages" || r.Header.Get("User-Agent") != "Afloat" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("asked as", r.Method, r.URL, r.Header)
		}
		came = append(came, m)
		answer(w, r)
	}))
	t.Cleanup(s.Close)
	return NewSender(s.URL + "/messages"), &came
}

func TestSendsWhatIsNamedAndNothingElse(t *testing.T) {
	s, came := inboxOf(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	text := "A sleep timer <please> & \"more\"\n夜 😀 \u2028 end "
	id := NewID()
	if err := s.Send(context.Background(), id, text); err != nil {
		t.Fatal(err)
	}
	m := (*came)[0]
	if len(m) != 6 || m["id"] != id || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) || m["project"] != "afloat" ||
		m["text"] != text || m["email"] != "" || m["system"] != map[string]string{"linux": "Linux", "windows": "Windows"}[runtime.GOOS] || m["version"] == "" || len(m["version"]) > 80 {
		t.Errorf("came: %q", m)
	}
}

func TestOnlyA200HasArrived(t *testing.T) {
	for code, want := range map[int]error{200: nil, 201: ErrNotSent, 204: ErrNotSent, 301: ErrNotSent, 307: ErrNotSent, 308: ErrNotSent, 400: ErrRefused,
		401: ErrNotSent, 404: ErrNotSent, 429: ErrTooMany, 500: ErrNotSent, 503: ErrNotSent} {
		s, came := inboxOf(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/messages") // and nobody goes there
			w.WriteHeader(code)
		})
		if err := s.Send(context.Background(), NewID(), "hello"); err != want {
			t.Errorf("%d: %v", code, err)
		}
		if len(*came) != 1 {
			t.Errorf("%d: asked %d times", code, len(*came))
		}
	}
}

func TestNobodyAnswers(t *testing.T) {
	hang := make(chan struct{})
	s, _ := inboxOf(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-hang:
		case <-r.Context().Done():
		}
	})
	defer close(hang)
	s.http.Timeout = 50 * time.Millisecond
	if err := s.Send(context.Background(), NewID(), "hello"); err != ErrNotSent {
		t.Error(err)
	}
	if err := NewSender("http://127.0.0.1:1/messages").Send(context.Background(), NewID(), "hello"); err != ErrNotSent {
		t.Error(err)
	}
	if NewSender("").http.Timeout != 30*time.Second {
		t.Error("it may take too long")
	}
}

func TestWhatFits(t *testing.T) {
	s, came := inboxOf(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	for text, fits := range map[string]bool{"": false, " \n\t": false, "a": true, strings.Repeat("a", 10_000): true, strings.Repeat("a", 10_001): false,
		strings.Repeat("😀", 5_000): true, strings.Repeat("😀", 5_001): false, strings.Repeat("夜", 10_000): true} {
		if err := s.Send(context.Background(), NewID(), text); (err == nil) != fits {
			t.Errorf("%d letters: %v", len([]rune(text)), err)
		}
	}
	if len(*came) != 4 {
		t.Error(len(*came), "were sent")
	}
}

// Whoever asks for another inbox never gets the real one.
func TestAnotherInboxIsOnThisComputer(t *testing.T) {
	for instead, want := range map[string]string{"": inbox, "http://127.0.0.1:18787/messages": "http://127.0.0.1:18787/messages",
		"https://127.0.0.1:1/x": "", "http://127.0.0.1.example.com/x": "", "http://127.0.0.1:1@example.com/x": "", "http://example.com/x": "", "off": "", "%": ""} {
		if got := NewSender(instead).address; got != want {
			t.Errorf("%q: %q", instead, got)
		}
	}
	if NewSender("off").Send(context.Background(), NewID(), "hello") != ErrTrial {
		t.Error("sent to nowhere")
	}
}
