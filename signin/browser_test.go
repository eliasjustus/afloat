package signin

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"afloat/internal/testpath"
	"runtime"
)

// jar writes a cookie file with SQLite itself. rows are host, name, sealed value.
func jar(t *testing.T, file string, rows [][3]string) {
	t.Helper()
	script := `import sqlite3,sys
c=sqlite3.connect(sys.argv[1])
c.execute('CREATE TABLE meta(key LONGVARCHAR NOT NULL UNIQUE PRIMARY KEY, value LONGVARCHAR)')
c.execute('CREATE TABLE cookies(creation_utc INTEGER NOT NULL,host_key TEXT NOT NULL,top_frame_site_key TEXT NOT NULL,name TEXT NOT NULL,value TEXT NOT NULL,encrypted_value BLOB NOT NULL,path TEXT NOT NULL,expires_utc INTEGER NOT NULL)')
c.execute('CREATE UNIQUE INDEX i ON cookies(host_key,top_frame_site_key,name,path)')
for l in sys.stdin.read().split('\n'):
    if l:
        h,n,v=l.split('\t'); c.execute('insert into cookies values(?,?,?,?,?,?,?,?)',(13400000000000000,h,'',n,'',bytes.fromhex(v),'/',0))
c.commit()`
	cmd := exec.Command("python3", "-I", "-c", script, file)
	var in strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&in, "%s\t%s\t%s\n", r[0], r[1], r[2])
	}
	cmd.Stdin = strings.NewReader(in.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

const host = ".soundcloud.com"

func TestCookies(t *testing.T) {
	profile := t.TempDir()
	os.MkdirAll(profile+"/Default/Network", 0o700)
	file := profile + "/Default/Network/Cookies"
	os.WriteFile(profile+"/Local State", keeps(), 0o600)
	want := func(what, access string, fails error) {
		t.Helper()
		got, err := cookies(profile, "soundcloud.com", "oauth_token", "oauth_refresh_token")
		if got["oauth_token"] != access || !errors.Is(err, fails) {
			t.Errorf("%s: %.60q %v", what, got, err)
		}
	}
	want("no file", "", nil)
	long := strings.Repeat("long", 2500) // lies on several pages
	var rows [][3]string
	for i := range 900 {
		rows = append(rows, [3]string{fmt.Sprintf(".other%d.example", i), "oauth_token", sealed("x", fmt.Sprint("not this one ", i))})
	}
	rows = append(rows, [3]string{host, "oauth_token", sealed(host, long)}, [3]string{"soundcloud.com", "oauth_refresh_token", sealed("soundcloud.com", "next")},
		[3]string{".evilsoundcloud.com", "oauth_token", sealed("x", "evil")}, [3]string{host, "sc_anonymous_id", sealed(host, "x")})
	jar(t, file, rows)
	want("all of them", long, nil)
	raw, _ := os.ReadFile(file)
	for cut := 0; cut < len(raw); cut += 1021 { // half written, or damaged: never a crash, never another's
		os.WriteFile(file, raw[:cut], 0o600)
		cookies(profile, "soundcloud.com", "oauth_token")
		torn := bytes.Clone(raw)
		clear(torn[cut:min(cut+700, len(torn))])
		os.WriteFile(file, torn, 0o600)
		if got, _ := cookies(profile, "soundcloud.com", "oauth_token"); strings.Contains(got["oauth_token"], "not this") || strings.Contains(got["oauth_token"], "evil") {
			t.Fatalf("torn at %d: %.40q", cut, got)
		}
	}
	// Whatever is in it, it is soon over.
	small := t.TempDir() + "/small"
	jar(t, small, [][3]string{{host, "oauth_token", sealed(host, "access")}})
	raw, _ = os.ReadFile(small)
	chance := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		b := bytes.Clone(raw)
		for range 1 + chance.IntN(6) {
			p := chance.IntN(len(b))
			if chance.IntN(2) == 0 { // where a page says what is in it
				p = p/4096*4096 + chance.IntN(130)
			}
			b[p] = []byte{0, 1, 5, 13, 127, 128, 255, byte(chance.IntN(256))}[chance.IntN(8)]
		}
		start := time.Now()
		table(b, "cookies")
		if d := time.Since(start); d > time.Second {
			t.Fatalf("read for %v", d)
		}
	}
	os.Remove(file)
	jar(t, file, [][3]string{{host, "oauth_token", hex.EncodeToString([]byte("v11 something else"))}})
	want("sealed otherwise", "", ErrHidden)
	os.Truncate(file, cookiesLimit+4096)
	want("enormous", "", errTable)
}

// foxJar writes a cookie file as Firefox does, with SQLite itself: what is
// committed last stays in the log beside it. steps are SQL, one a line, with
// COMMIT where a change ends and KEEP where the log moves into the file.
func foxJar(t *testing.T, folder, steps string) {
	t.Helper()
	script := `import sqlite3,sys,shutil,os
d=sys.argv[1]; f=d+'/w.sqlite'
c=sqlite3.connect(f,isolation_level=None)
c.execute('PRAGMA page_size=512'); c.execute('PRAGMA journal_mode=WAL'); c.execute('PRAGMA wal_autocheckpoint=0'); c.execute('PRAGMA cache_size=1')
c.execute("CREATE TABLE moz_cookies (id INTEGER PRIMARY KEY, originAttributes TEXT NOT NULL DEFAULT '', name TEXT, value TEXT, host TEXT, path TEXT, expiry INTEGER, lastAccessed INTEGER, creationTime INTEGER, isSecure INTEGER, isHttpOnly INTEGER, inBrowserElement INTEGER DEFAULT 0, sameSite INTEGER DEFAULT 0, schemeMap INTEGER DEFAULT 0, CONSTRAINT moz_uniqueid UNIQUE (name, host, path, originAttributes))")
c.execute('BEGIN')
for l in sys.stdin.read().split('\n'):
    if l=='COMMIT': c.execute('COMMIT'); c.execute('BEGIN')
    elif l=='KEEP': c.execute('COMMIT'); c.execute('PRAGMA wal_checkpoint(RESTART)'); c.execute('BEGIN')
    elif l: h,n,v,*o=l.split('\t'); c.execute('INSERT OR REPLACE INTO moz_cookies(name,value,host,path,originAttributes) VALUES(?,?,?,?,?)',(n,v,h,'/',o[0] if o else ''))
for e in ('','-wal'):
    if os.path.exists(f+e): shutil.copy(f+e,d+'/cookies.sqlite'+e)
os._exit(0)`
	cmd := exec.Command("python3", "-I", "-c", script, folder)
	cmd.Stdin = strings.NewReader(steps)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

func TestFoxCookies(t *testing.T) {
	var many strings.Builder
	for i := range 300 {
		fmt.Fprintf(&many, ".other%d.example\toauth_token\tnot this one %d\n", i, i)
	}
	long := strings.Repeat("long", 1500)
	mine := func(access, refresh string) string {
		return host + "\toauth_token\t" + access + "\n" + host + "\toauth_refresh_token\t" + refresh + "\n"
	}
	want := func(what, folder, access, refresh string) {
		t.Helper()
		got, err := foxCookies(folder, "soundcloud.com", "oauth_token", "oauth_refresh_token")
		if err != nil || got["oauth_token"] != access || got["oauth_refresh_token"] != refresh {
			t.Errorf("%s: %.80q %v", what, got, err)
		}
	}
	want("no file", t.TempDir(), "", "")
	for _, c := range []struct{ name, steps, access, refresh string }{
		{"all in the log", mine("a1", "r1") + "COMMIT", "a1", "r1"},
		{"all in the file", mine("a1", "r1") + "KEEP", "a1", "r1"},
		{"the newer one in the log", many.String() + mine("a1", "r1") + "KEEP\n" + mine("a2", "r2") + "COMMIT", "a2", "r2"},
		{"a log begun anew over an older one", many.String() + mine("a1", "r1") + "KEEP\n" + mine("a2", "r2") + "KEEP\n" + mine("a3", "r3") + "COMMIT", "a3", "r3"},
		{"on several pages", many.String() + mine(long, "r1") + "COMMIT", long, "r1"},
		{"not committed", mine("a1", "r1") + "COMMIT\n" + mine("a2", "r2") + many.String(), "a1", "r1"},
		{"given for its own page alone", strings.ReplaceAll(mine("a2", "r2"), "2\n", "2\t^partitionKey=%28https%2Csoundcloud.com%29\n") + "COMMIT", "a2", "r2"},
		{"given inside another's page, as Firefox writes it", mine("a1", "r1") + strings.ReplaceAll(mine("a2", "r2"), "2\n", "2\t^partitionKey=%28https%2Cother.example%29\n") + "COMMIT", "a1", "r1"},
		{"given inside another's page", mine("a1", "r1") + strings.ReplaceAll(mine("a2", "r2"), "2\n", "2\t^partitionKey=(https,other.example)\n") + "COMMIT", "a1", "r1"},
		{"of others", ".evilsoundcloud.com\toauth_token\tevil\nCOMMIT", "", ""},
	} {
		at := t.TempDir()
		foxJar(t, at, c.steps)
		want(c.name, at, c.access, c.refresh)
	}
	// Half written or damaged: never a crash, never another's, and soon over.
	at := t.TempDir()
	foxJar(t, at, many.String()+mine("a1", "r1")+"KEEP\n"+mine("a2", "r2")+"COMMIT\n"+mine("a3", "r3")+"COMMIT")
	raw, _ := os.ReadFile(at + "/cookies.sqlite")
	log, _ := os.ReadFile(at + "/cookies.sqlite-wal")
	for cut := 0; cut < len(log); cut += 37 {
		os.WriteFile(at+"/cookies.sqlite-wal", log[:cut], 0o600)
		got, err := foxCookies(at, "soundcloud.com", "oauth_token", "oauth_refresh_token")
		if pair := got["oauth_token"] + got["oauth_refresh_token"]; err != nil || pair != "a1r1" && pair != "a2r2" && pair != "a3r3" {
			t.Fatalf("cut at %d of %d: %.80q %v", cut, len(log), got, err)
		}
	}
	chance := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		b := bytes.Clone(log)
		for range 1 + chance.IntN(4) {
			b[chance.IntN(len(b))] = byte(chance.IntN(256))
		}
		start := time.Now()
		if got := newest(raw, b); len(got) > cookiesLimit || time.Since(start) > time.Second {
			t.Fatalf("%d bytes in %v", len(got), time.Since(start))
		}
	}
}

// pretend is a browser of a few lines of shell. $P is its folder.
func pretend(t *testing.T, script string) Browser {
	t.Helper()
	at := t.TempDir()
	program := filepath.Join(at, "chromium")
	testpath.Script(program, "#!/bin/sh\nfor a; do case $a in --user-data-dir=*) P=${a#*=} ;; esac; done\nJAR='"+filepath.ToSlash(at)+"'\n"+script)
	os.WriteFile(at+"/state", keeps(), 0o600)
	jar(t, at+"/both", [][3]string{{host, "oauth_token", sealed(host, "access")}, {host, "oauth_refresh_token", sealed(host, "refresh")}})
	jar(t, at+"/newer", [][3]string{{host, "oauth_token", sealed(host, "access2")}, {host, "oauth_refresh_token", sealed(host, "refresh2")}})
	jar(t, at+"/one", [][3]string{{host, "oauth_token", sealed(host, "access")}})
	os.Mkdir(at+"/groups", 0o700)
	os.Mkdir(at+"/run", 0o700)
	return Browser{Folder: at + "/run", Groups: at + "/groups", Log: slog.New(slog.DiscardHandler), program: program, every: 20 * time.Millisecond}
}

var there = At{"https://soundcloud.com/signin", "soundcloud.com", []string{"oauth_token", "oauth_refresh_token"}}

func TestAsk(t *testing.T) {
	const starts = `cp $JAR/state "$P/Local State"` + "\n"
	for _, c := range []struct {
		name, script, want string
		fails              error
	}{
		{"signs in and is ended", starts + `trap 'cp $JAR/newer "$P/Default/Cookies"; exit' TERM; sleep .1; cp $JAR/both "$P/Default/Cookies"; while :; do sleep .02; done`, "access2 refresh2", nil},
		{"is closed at once after", starts + `cp $JAR/both "$P/Default/Cookies"`, "access refresh", nil},
		{"leaves another process behind", starts + `(trap '' TERM; while :; do sleep .05; touch "$P/x" 2>/dev/null; done) & cp $JAR/both "$P/Default/Cookies"`, "access refresh", nil},
		{"is closed without", starts, "", ErrLeft},
		{"has only half of it", starts + `cp $JAR/one "$P/Default/Cookies"`, "", ErrLeft},
		{"doesn't start", "exit 1", "", ErrStart},
		{"uses another folder", "exit 0", "", ErrStart},
	} {
		t.Run(c.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && strings.Contains(c.script, "TERM; sleep") {
				t.Skip("a shell isn't asked to end there: TestRealBrowser")
			}
			t.Parallel()
			b := pretend(t, c.script)
			seen := false
			got, err := b.Ask(t.Context(), there, func() { seen = true })
			if strings.Join(got, " ") != c.want || !errors.Is(err, c.fails) || seen != !errors.Is(c.fails, ErrStart) {
				t.Errorf("%q %v, opened %v", got, err, seen)
			}
			for _, folder := range []string{b.Folder, b.Groups} {
				if left, _ := os.ReadDir(folder); len(left) != 0 {
					t.Errorf("left %v", left)
				}
			}
		})
	}
}

func TestAskFirefox(t *testing.T) {
	b := pretend(t, `while [ $# -gt 0 ]; do [ "$1" = --profile ] && P=$2; shift; done
grep -q 'signon.rememberSignons", false' "$P/user.js" || exit 1
cp $JAR/none/cookies* "$P"; sleep .1; cp $JAR/old/cookies* "$P"; sleep .4; cp $JAR/new/cookies* "$P"; while :; do sleep .02; done`)
	at := filepath.Dir(b.Folder)
	for name, steps := range map[string]string{"none": "", "old": host + "\toauth_token\ta1\n" + host + "\toauth_refresh_token\tr1\nCOMMIT", "new": host + "\toauth_token\ta2\n" + host + "\toauth_refresh_token\tr2\nCOMMIT"} {
		os.Mkdir(at+"/"+name, 0o700)
		foxJar(t, at+"/"+name, steps)
	}
	fox := filepath.Join(at, "firefox")
	os.Rename(b.program, fox)
	os.Rename(b.program+".cmd", fox+".cmd") // on Windows
	b.program = fox
	opened := false
	got, err := b.Ask(t.Context(), there, func() { opened = true })
	if strings.Join(got, " ") != "a2 r2" || err != nil || !opened {
		t.Errorf("%q %v, opened %v", got, err, opened)
	}
	if left, _ := os.ReadDir(b.Folder); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}
