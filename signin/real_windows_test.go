package signin

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The browser that this Windows has, and an invented site: its window opens,
// the sign-in is read out of it, and nothing of it is left.
func TestRealBrowser(t *testing.T) {
	b := Browser{Folder: t.TempDir(), Groups: t.TempDir(), program: os.Getenv("AFLOAT_BROWSER")}
	if b.program == "" {
		b.program = find(t.Context())
	}
	if b.program == "" {
		t.Skip("there is none")
	}
	t.Log(b.program)
	var visits atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/signin" {
			n := visits.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "oauth_token", Value: fmt.Sprint("2-access-", n), Path: "/", MaxAge: 3600})
			http.SetCookie(w, &http.Cookie{Name: "oauth_refresh_token", Value: fmt.Sprint("refresh-", n), Path: "/", MaxAge: 3600, HttpOnly: true})
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>Invented</title>signed in")
	}))
	defer site.Close()
	u, _ := url.Parse(site.URL)
	start := time.Now()
	go func() { // the listener is in, and closes the window
		for visits.Load() == 0 {
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(3 * time.Second)
		out, err := exec.Command("powershell", "-NoProfile", "-Command", "Get-CimInstance Win32_Process | Where-Object { $_.CommandLine -like '*afloat-signin-*' -and $_.CommandLine -notlike '*--type=*' -and $_.Name -ne 'powershell.exe' } | ForEach-Object { taskkill /PID $_.ProcessId }").CombinedOutput()
		t.Logf("closed after %v: %s %v", time.Since(start), out, err)
	}()
	got, err := b.Ask(t.Context(), At{site.URL + "/signin", u.Hostname(), there.Cookies}, func() { t.Logf("open after %v", time.Since(start)) })
	n := visits.Load()
	t.Logf("%q %v after %v; %d visits", got, err, time.Since(start), n)
	if err != nil || !slices.Equal(got, []string{fmt.Sprint("2-access-", n), fmt.Sprint("refresh-", n)}) {
		t.Error("not the pair that counts")
	}
	if left, _ := os.ReadDir(b.Folder); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	out, err := exec.Command("powershell", "-NoProfile", "-Command", "Get-CimInstance Win32_Process -ErrorAction Stop | Where-Object { $_.CommandLine -like '*afloat-signin-*' -and $_.Name -ne 'powershell.exe' } | ForEach-Object { $_.ProcessId }").CombinedOutput()
	if err != nil {
		t.Errorf("could not check for browser processes: %v", err)
	} else if strings.TrimSpace(string(out)) != "" {
		t.Errorf("browser processes still there: %s", out)
	}
}
