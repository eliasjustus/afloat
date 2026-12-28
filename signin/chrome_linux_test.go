package signin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A real browser and an invented site, in a box without a network. Slow: they
// are run with AFLOAT_CHROME=1, and with the folder of a Firefox in
// AFLOAT_FIREFOX.
func TestChrome(t *testing.T) {
	if os.Getenv("AFLOAT_CHROME") == "" {
		t.Skip("set AFLOAT_CHROME=1 to run it")
	}
	// Chrome's own box doesn't start inside this one.
	really(t, "google-chrome", "exec google-chrome-stable --no-sandbox --disable-gpu \"$@\"", "chrome", 2, "Default/Preferences", `"allowed":false`, // it writes only now and then, and by then there is a newer pair
		func(path string) bool {
			// Chrome makes a few empty folders and one for crashes there, whatever folder it is given.
			return strings.HasPrefix(path, "/home/x/.config/") && !strings.Contains(path, "/ibus/") && !strings.Contains(path, "/Crash Reports/")
		})
}

func TestFirefox(t *testing.T) {
	if os.Getenv("AFLOAT_FIREFOX") == "" {
		t.Skip("set AFLOAT_FIREFOX to the folder of one to run it")
	}
	really(t, "firefox", "exec /tmp/fox/firefox \"$@\"", "firefox", 1, "user.js", `signon.rememberSignons", false`,
		func(path string) bool {
			return strings.Contains(path, "mozilla") && !strings.Contains(path, "/Crash Reports/")
		})
}

// really signs in with a browser started by that line of shell. process is
// what it is called while it runs, pairs how many the site has given by the
// time the first is seen, told a file in its folder that has to say
// so, and touched whether a file in the home folder shows that the usual
// profile was used.
func really(t *testing.T, name, line, process string, pairs int32, told, says string, touched func(path string) bool) {
	if boxed(t) {
		return
	}
	var visits atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/signin" || r.URL.Path == "/renew" {
			n := visits.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "oauth_token", Value: fmt.Sprint("2-access-", n), Path: "/", MaxAge: 3600})
			http.SetCookie(w, &http.Cookie{Name: "oauth_refresh_token", Value: fmt.Sprint("refresh-", n), Path: "/", MaxAge: 3600, HttpOnly: true})
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<title>x</title><script>if(location.pathname=="/signin")setTimeout(()=>fetch("/renew"),5000)</script>signed in`)
	}))
	defer site.Close()
	u, _ := url.Parse(site.URL)
	os.Mkdir("/tmp/run", 0o700)
	os.Mkdir("/tmp/groups", 0o700)
	os.WriteFile("/tmp/"+name, []byte("#!/bin/sh\n"+line+"\n"), 0o700)
	b := Browser{Folder: "/tmp/run", Groups: "/tmp/groups", program: "/tmp/" + name, every: time.Second}
	start := time.Now()
	var settings []byte
	got, err := b.Ask(t.Context(), At{site.URL + "/signin", u.Hostname(), there.Cookies}, func() {
		t.Logf("open after %v", time.Since(start))
		files, err := filepath.Glob(filepath.Join(b.Folder, "*", told))
		if err != nil || len(files) != 1 {
			t.Errorf("settings at open: %v, %v", files, err)
			return
		}
		if settings, err = os.ReadFile(files[0]); err != nil {
			t.Error(err)
		}
	})
	n := visits.Load()
	t.Logf("%q %v after %v; the site gave %d pairs", got, err, time.Since(start), n)
	if err != nil || !slices.Equal(got, []string{fmt.Sprint("2-access-", n), fmt.Sprint("refresh-", n)}) || n != pairs {
		t.Error("not the pair that counts")
	}
	if left, _ := os.ReadDir("/tmp/run"); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	time.Sleep(2 * time.Second) // its helper for crashes notices that it is gone
	if out, _ := exec.Command("pgrep", "-l", process).Output(); len(strings.TrimSpace(string(out))) != 0 {
		t.Errorf("still there: %s", out)
	}
	if !strings.Contains(string(settings), says) {
		t.Errorf("%s at open lacked %q", told, says)
	}
	filepath.Walk("/home/x", func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && touched(path) {
			t.Errorf("the usual profile was touched: %s", path)
		}
		return nil
	})
}

// boxed runs the test once more in a box, or says that it runs in one.
func boxed(t *testing.T) bool {
	if os.Getenv("AFLOAT_BOX") == "" {
		fox := os.Getenv("AFLOAT_FIREFOX")
		if fox == "" {
			fox = t.TempDir()
		}
		self, _ := os.Executable()
		out, err := exec.Command("bwrap", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/run", "--tmpfs", "/tmp", "--tmpfs", "/home", "--dir", "/home/x",
			"--dir", "/tmp/.X11-unix", "--ro-bind", fox, "/tmp/fox", "--ro-bind", self, "/tmp/signin.test", "--unshare-net", "--unshare-pid", "--unshare-ipc", "--die-with-parent", "--clearenv",
			"--setenv", "PATH", "/usr/bin:/bin", "--setenv", "HOME", "/home/x", "--setenv", "AFLOAT_BOX", "1", "--setenv", "AFLOAT_CHROME", os.Getenv("AFLOAT_CHROME"), "--setenv", "AFLOAT_FIREFOX", os.Getenv("AFLOAT_FIREFOX"), "--chdir", "/tmp",
			"sh", "-c", "Xvfb :7 -screen 0 1200x800x24 >/dev/null 2>&1 & sleep 1; DISPLAY=:7 /tmp/signin.test -test.run '^"+t.Name()+"$' -test.v").CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		t.Logf("%s", out)
		return true
	}
	return false
}

// Once its greeting is answered Firefox would tell its maker how it is used:
// not the one that is opened here. Without the settings it does, so that a
// silent one says something.
func TestFirefoxTellsNobody(t *testing.T) {
	if os.Getenv("AFLOAT_FIREFOX") == "" {
		t.Skip("set AFLOAT_FIREFOX to the folder of one to run it")
	}
	if boxed(t) {
		return
	}
	var all sync.WaitGroup
	for name, spoil := range map[string]string{"as it is opened": "true", "without the settings": `sed -i '/telemetry\|usage\|normandy\|studies/d' "$P/user.js"`} {
		var mu sync.Mutex
		asked := map[string]int{}
		proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			asked[r.Host]++
			mu.Unlock()
			w.WriteHeader(http.StatusBadGateway)
		}))
		u, _ := url.Parse(proxy.URL)
		at := t.TempDir()
		os.Mkdir(at+"/groups", 0o700)
		// What its "Continue" does, and the way to the stand-in for the network.
		os.WriteFile(at+"/firefox", []byte(`#!/bin/sh
A="$*"; while [ $# -gt 0 ]; do [ "$1" = --profile ] && P=$2; shift; done
`+spoil+`
cat >> "$P/user.js" <<'X'
user_pref("datareporting.healthreport.uploadEnabled", true);
user_pref("datareporting.policy.dataSubmissionPolicyBypassNotification", true);
user_pref("termsofuse.bypassNotification", true);
user_pref("network.proxy.type", 1);
user_pref("network.proxy.http", "127.0.0.1");
user_pref("network.proxy.http_port", `+u.Port()+`);
user_pref("network.proxy.ssl", "127.0.0.1");
user_pref("network.proxy.ssl_port", `+u.Port()+`);
X
exec /tmp/fox/firefox $A
`), 0o700)
		all.Go(func() {
			defer proxy.Close()
			var visited atomic.Bool
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/signin" {
					visited.Store(true)
				}
				fmt.Fprint(w, "sign in")
			}))
			defer site.Close()
			ctx, stop := context.WithTimeout(t.Context(), 45*time.Second)
			defer stop()
			b := Browser{Folder: at, Groups: at + "/groups", program: at + "/firefox", every: time.Second}
			_, err := b.Ask(ctx, At{site.URL + "/signin", "127.0.0.1", there.Cookies}, nil)
			if !visited.Load() || !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%s: visited %v, browser ended with %v", name, visited.Load(), err)
			}
			mu.Lock()
			defer mu.Unlock()
			told := 0
			for host, n := range asked {
				if strings.Contains(host, "telemetry") || strings.Contains(host, "ads.mozilla") {
					told += n
				}
			}
			t.Logf("%s: %v", name, asked)
			if (told > 0) != (spoil != "true") {
				t.Errorf("%s it tells its maker %d times", name, told)
			}
		})
	}
	all.Wait()
}
