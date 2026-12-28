package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	line "afloat/source"
	"afloat/youtube"
	"afloat/youtube/addon"
	"runtime"
	"strings"

	"afloat/internal/testpath"
)

// The ways in which YouTube's songs are looked up: the engine runs yt-dlp
// itself, or asks YouTube's add-on, a program of its own, which does.
const addOn = "add-on"

func inEachWay(t *testing.T, f func(t *testing.T, how string)) {
	for _, how := range []string{"itself", addOn} {
		t.Run(how, func(t *testing.T) { f(t, how) })
	}
}

// The tests' own program is the add-on where it is told so.
func isAddOn() bool {
	if os.Getenv("AFLOAT_ADDON") == "" {
		return false
	}
	if err := addon.Run(); err != nil {
		os.Stderr.WriteString(err.Error())
		os.Exit(1)
	}
	return true
}

type wayKey struct{}

// throughAddOn has c look pages up through YouTube's add-on, for which script
// is the computer's yt-dlp. When the test ends nothing of it may be left.
func throughAddOn(t *testing.T, c *Commands, script string) {
	t.Helper()
	bin, cache := t.TempDir(), t.TempDir()
	const says = "#!/bin/sh\ncase \"$*\" in *--version*) echo 2026.12.12; exit;; esac\n"
	if runtime.GOOS == "windows" {
		raw, _ := os.ReadFile(script)
		if err := testpath.Script(filepath.Join(bin, "yt-dlp"), says+string(raw)); err != nil {
			t.Fatal(err)
		}
	} else if out, err := exec.Command("/bin/sh", "-c", // another process writes it, so that no start here still holds it open
		`{ printf %s "$2"; tail -n +2 "$0"; } > "$1" && chmod 700 "$1"`, script, filepath.Join(bin, "yt-dlp"), says).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	p := &line.Program{Wait: 10 * time.Second, Known: &line.Known{ID: "youtube", Takes: youtube.Link}, Command: func() *exec.Cmd {
		cmd := exec.Command(os.Args[0])
		cmd.Env = []string{"AFLOAT_ADDON=1", "AFLOAT_CACHE=" + cache, "PATH=" + strings.Join([]string{bin, "/usr/bin", "/bin"}, string(filepath.ListSeparator)), "HOME=" + t.TempDir()}
		return cmd
	}}
	yt, err := p.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p.Close()
		for _, dir := range []string{"groups", "tmp"} {
			if left, _ := os.ReadDir(filepath.Join(cache, dir)); len(left) != 0 {
				t.Errorf("the add-on left %v in %s", left, dir)
			}
		}
	})
	way := func(ctx context.Context) string { w, _ := ctx.Value(wayKey{}).(string); return w }
	c.YTDL = func(context.Context) (string, []string, string, error) {
		t.Error("the engine asks yt-dlp itself")
		return "", nil, "", exec.ErrNotFound
	}
	c.Lookup = func(ctx context.Context, w Want) (Found, error) {
		s, err := yt.Stream(ctx, line.Want{Address: w.Page, CutOff: w.CutOff, Way: way(ctx), Early: w.Early})
		return Found{URL: s.URL, Plain: s.Plain, HLS: s.HLS, Length: s.Length, Headers: s.Headers, Cookies: s.Cookies, Quiet: s.Quiet, By: s.By}, err
	}
	c.Again = func(ctx context.Context, by string, failed error) (context.Context, bool) {
		w, err := yt.Again(ctx, by, way(ctx), failed)
		return context.WithValue(ctx, wayKey{}, w), err == nil
	}
	c.Played = func(ctx context.Context, by string) { yt.Played(ctx, by, way(ctx)) }
}
