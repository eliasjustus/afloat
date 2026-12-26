package addon

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"afloat/library"
	"afloat/source"
	"afloat/youtube"
	"runtime"
)

func TestMain(m *testing.M) {
	if os.Getenv("AFLOAT_CACHE") != "" {
		if err := run(recorded()); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// recorded is YouTube as far as the tests ask it, without a network.
func recorded() *youtube.Client {
	row := func(id, title string) string {
		name, _ := json.Marshal(title)
		return `{"musicResponsiveListItemRenderer":{"playlistItemData":{"videoId":"` + id + `"},
 "flexColumns":[{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":` + string(name) + `}]}}},
 {"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"One"},{"text":" & "},{"text":"Two"},{"text":" • "},{"text":"Album"},{"text":" • "},{"text":"3:47"}]}}}],
 "fixedColumns":[{"musicResponsiveListItemFixedColumnRenderer":{"text":{"runs":[{"text":"3:47"}]}}}],
 "thumbnail":{"musicThumbnailRenderer":{"thumbnail":{"thumbnails":[{"url":"https://yt3.googleusercontent.com/x=w120-h120-l90-rj"}]}}}}}`
	}
	next := func(id string) string {
		return `{"playlistPanelVideoRenderer":{"videoId":"` + id + `","title":{"runs":[{"text":"Next ` + id + `"}]},"longBylineText":{"runs":[{"text":"One"}]},"lengthText":{"runs":[{"text":"4:10"}]}}}`
	}
	c := youtube.New()
	c.HTTP.Transport = transport(func(r *http.Request) (*http.Response, error) {
		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(r.Body)
		}
		status, text := 200, ""
		has := func(s string) bool { return strings.Contains(string(body)+r.URL.String(), s) }
		switch {
		case has("no network"):
			return nil, errors.New("dial tcp: no route to host")
		case has("too many"):
			status = 429
		case has("rubbish"):
			text = "<html>"
		case has("nothing"):
			text = "{}"
		case has("oembed"):
			text = `{"title":"A \"linked\" one","author_name":"Somebody <&> 誰か"}`
		case r.URL.Path == "/youtubei/v1/next" && has("continuation"):
			text = `{"continuationContents":{"playlistPanelContinuation":{"contents":[` + next("abcdefghij3") + `]}}}`
		case has(`"continuation":"`):
			page := strings.Split(strings.SplitAfter(string(body), `"continuation":"`)[1], `"`)[0]
			n, _ := strconv.Atoi(page)
			text = `{"onResponseReceivedActions":[{"appendContinuationItemsAction":{"continuationItems":[` + rows(row, n) + `]}}]}`
		case has("VLPL"):
			text = `{"header":{"musicResponsiveHeaderRenderer":{"title":{"runs":[{"text":"Evening & \u2028 <songs>"}]}}},"contents":[{"musicPlaylistShelfRenderer":{"contents":[` + rows(row, 0) + `]}}]}`
		case r.URL.Path == "/youtubei/v1/next":
			text = `{"contents":[{"playlistPanelRenderer":{"contents":[` + next("abcdefghij1") + "," + next("abcdefghij2") + `],"continuations":[{"nextRadioContinuationData":{"continuation":"more"}}]}}]}`
		default:
			text = `{"contents":{"sectionListRenderer":{"contents":[{"musicShelfRenderer":{"contents":[` + row("abcdefghij1", "Blue \"song\"\\ </b>") + "," + row("abcdefghij2", "青い") + `]}}]}}}`
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Request: r, Body: io.NopCloser(strings.NewReader(text))}, nil
	})
	return c
}

// rows is a page of a long playlist, with the way to the next one.
func rows(row func(id, title string) string, page int) string {
	const pages = 30
	var all []string
	for i := range 100 {
		n := page*100 + i
		all = append(all, row(fmt.Sprintf("a%010d", n), fmt.Sprint("Song ", n)))
	}
	if page+1 < pages {
		all = append(all, `{"continuationItemRenderer":{"continuationEndpoint":{"continuationCommand":{"token":"`+strconv.Itoa(page+1)+`"}}}}`)
	}
	return strings.Join(all, ",")
}

// home is a folder for the add-on and one with the computer's yt-dlp.
type home struct{ cache, bin string }

// starts gives the add-on as Afloat would start it. No network is reached:
// there is nobody behind the proxy.
func (h home) starts(t *testing.T) (*source.Program, source.Source, error) {
	p := &source.Program{Wait: 10 * time.Second, Grace: 10 * time.Second, Known: &source.Known{ID: library.YouTube, Takes: youtube.Link}, Command: func() *exec.Cmd {
		c := exec.Command(os.Args[0])
		c.Env = []string{"AFLOAT_CACHE=" + h.cache, "PATH=" + h.bin + string(filepath.ListSeparator) + "/usr/bin" + string(filepath.ListSeparator) + "/bin", "HOME=" + h.bin, "HTTPS_PROXY=http://127.0.0.1:1"}
		return c
	}}
	t.Cleanup(p.Close)
	p.Let(true)
	s, err := p.Load(t.Context())
	return p, s, err
}

// soon waits up to a minute: an unpacked yt-dlp is only used once it is on the disk, and with it goes all that others are writing just then.
func soon(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not in time: " + what)
		}
	}
}

// Whatever YouTube is asked, the answer is to the letter the one that comes
// without the line between.
func TestSameThroughTheLine(t *testing.T) {
	_, over, err := home{t.TempDir(), t.TempDir()}.starts(t)
	if err != nil {
		t.Fatal(err)
	}
	here, ctx := youtube.Source(recorded()), t.Context()
	if over.ID != here.ID || over.Name != here.Name || !reflect.DeepEqual(over.Pictures, here.Pictures) || !reflect.DeepEqual(over.Needs, here.Needs) || over.Ask != nil || over.Account != nil || over.Late {
		t.Errorf("%+v", over)
	}
	same := func(what string, a, b any, ae, be error) {
		t.Helper()
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s: %.300v\nwithout the line: %.300v", what, a, b)
		}
		if (ae == nil) != (be == nil) || ae != nil && (ae.Error() != be.Error() || source.KindOf(ae) != source.KindOf(be)) {
			t.Errorf("%s: %v (%v), without the line: %v (%v)", what, ae, source.KindOf(ae), be, source.KindOf(be))
		}
	}
	for _, words := range []string{"blue song", "https://youtu.be/abcdefghij1", "no network", "too many", "rubbish", "nothing"} {
		a, ae := over.Search(ctx, words)
		b, be := here.Search(ctx, words)
		if ae == nil && words != "nothing" && len(a) == 0 {
			t.Error(words, "finds nothing")
		}
		same(words, a, b, ae, be)
	}
	for _, page := range []string{"https://www.youtube.com/playlist?list=PLabcdefghijklmnop&si=x", "https://music.youtube.com/playlist?list=OLAK5uy_nothing-in-it", "https://www.youtube.com/watch?v=abcdefghij1&list=PLabcdefghijklmnop"} {
		la, a, ae := over.Open(ctx, page)
		lb, b, be := here.Open(ctx, page)
		if ae == nil && la.ID != "" && (len(a) != 3000 || len(la.Songs) != 3000 || time.Since(la.Fetched) > time.Minute) {
			t.Error(len(a), len(la.Songs), la.Fetched)
		}
		if be != nil { // what is known of a list that couldn't be read is for nobody
			la, lb = library.List{}, library.List{}
		}
		la.Fetched, lb.Fetched = time.Time{}, time.Time{}
		same(page, a, b, ae, be)
		same(page, la, lb, nil, nil)
	}
	of := library.Place{Key: "youtube:abcdefghij1"}
	a, ae := over.After(ctx, of)
	b, be := here.After(ctx, of)
	if len(a) != 2 {
		t.Error(a)
	}
	same("after", a, b, ae, be)
	a, ae = over.Further(ctx, of)
	b, be = here.Further(ctx, of)
	if len(a) != 1 {
		t.Error(a)
	}
	same("further", a, b, ae, be)
	if a, err := over.Further(ctx, of); len(a) != 0 || err != nil {
		t.Errorf("there is no more: %v, %v", a, err)
	}
}

// A new yt-dlp is on trial: where it finds a song that doesn't play and the
// one before finds one that does, that one stays, also in the next run.
func TestTrialThroughTheLine(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil && runtime.GOOS == "linux" {
		t.Skip("no Python")
	}
	for _, better := range []bool{true, false} {
		t.Run(fmt.Sprint("the new one plays: ", better), func(t *testing.T) {
			h := home{t.TempDir(), t.TempDir()}
			own := func(version string) string {
				b := tool(version)
				dir := filepath.Join(h.cache, "yt-dlp-own", version)
				os.MkdirAll(dir, 0o700)
				os.WriteFile(filepath.Join(dir, toolFile), b, 0o600)
				sum := sha256.Sum256(b)
				return `{"version":"` + version + `","sum":"` + hex.EncodeToString(sum[:]) + `"}`
			}
			now, _ := json.Marshal(time.Now())
			note := filepath.Join(h.cache, "yt-dlp-own", "note.json")
			text := `{"now":` + own("2027.02.02") + `,"before":` + own("2027.01.01") + `,"trial":true,"looked":` + string(now) + `,"heard":` + string(now) + `}`
			os.WriteFile(note, []byte(text), 0o600)
			p, s, err := h.starts(t)
			if err != nil {
				t.Fatal(err)
			}
			soon(t, "its tool", func() bool { return p.State().Version == "2027.02.02" && p.State().Ours })
			ctx, w := t.Context(), source.Want{Address: "https://www.youtube.com/watch?v=abcdefghij1"}
			at, err := s.Stream(ctx, w)
			if err != nil || at.URL != "https://media.example/2027.02.02" || at.Length != 200*time.Second || at.By == "" {
				t.Fatal(at, err)
			}
			stays := "2027.02.02"
			if !better {
				if _, err := s.Again(ctx, at.By, "", source.Fail(source.Passing, "connection refused")); err == nil {
					t.Error("the tool is blamed for the network")
				}
				if w.Way, err = s.Again(ctx, at.By, "", errors.New("HTTP error 403")); err != nil || w.Way == "" {
					t.Fatal(w.Way, err)
				}
				if at, err = s.Stream(ctx, w); err != nil || at.URL != "https://media.example/2027.01.01" {
					t.Fatal(at, err)
				}
				stays = "2027.01.01"
			}
			s.Played(ctx, at.By, w.Way)
			p.Close() // what was just said is finished first
			var left struct {
				Now   struct{ Version string }
				Trial bool
			}
			raw, _ := os.ReadFile(note)
			if json.Unmarshal(raw, &left); left.Now.Version != stays || left.Trial {
				t.Errorf("%s", raw)
			}
			if _, s, err = h.starts(t); err != nil {
				t.Fatal(err)
			}
			if at, err = s.Stream(ctx, source.Want{Address: w.Address}); err != nil || at.URL != "https://media.example/"+stays {
				t.Error(at, err)
			}
		})
	}
}

// slow has a yt-dlp that takes for ever, and gives where it writes its number.
func slow(t *testing.T) (home, func() (pid int)) {
	h := home{t.TempDir(), t.TempDir()}
	// Written by another process, so that no start here still holds it open.
	script := "#!/bin/sh\ncase \"$*\" in *--version*) echo 2026.12.12; exit;; esac\necho $$ > " + h.bin + "/new && mv " + h.bin + "/new " + h.bin + "/pid\nsleep 300 & wait\n"
	c := exec.Command("/bin/sh", "-c", `cat > "$0" && chmod 700 "$0"`, filepath.Join(h.bin, "yt-dlp"))
	c.Stdin = strings.NewReader(script)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	return h, func() (pid int) {
		soon(t, "yt-dlp", func() bool {
			raw, _ := os.ReadFile(h.bin + "/pid")
			pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
			return pid != 0
		})
		os.Remove(h.bin + "/pid")
		return pid
	}
}
