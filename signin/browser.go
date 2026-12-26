package signin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"afloat/internal/childproc"
)

// Browser has the listener sign in in a window of their own browser, with a
// folder that is empty and only for this. It is a browser like any other:
// nothing steers it, and it hides nothing.
type Browser struct {
	Folder string // where the folder of a try is made: gone with the session
	Groups string // the record of what was started (childproc)
	Env    []string
	Log    *slog.Logger

	program string // the browser; found by itself
	every   time.Duration
}

// At is where one signs in, and the cookies of that site that hold it then.
type At struct {
	Page, Site string
	Cookies    []string
}

var (
	// ErrNone says that there is no browser that fits.
	ErrNone = errors.New("no browser that fits was found")
	// ErrStart says that the browser didn't open as it should.
	ErrStart = errors.New("the browser didn't open")
	// ErrLeft says that the window was closed without a sign-in.
	ErrLeft = errors.New("the browser was closed before anyone was signed in")
	// ErrFolder says that what the browser left could not be removed.
	ErrFolder = errors.New("the browser's folder could not be removed")
)

// family is what browsers built on the same one have in common.
type family struct {
	programs []string
	settings string // the file in its folder that says how it should be
	text     string
	begun    string // a file that is there once it uses the folder
	command  func(folder, page string) []string
	cookies  func(folder, site string, names ...string) (map[string]string, error)
	late     time.Duration // it writes a cookie down this much later, and nothing at its end
}

// What a browser is told of its own folder: it signs nobody in to itself,
// takes nothing over from elsewhere, and doesn't offer to keep a password
// that would be gone with the folder.
var families = []*family{
	{
		programs: chromiums,
		settings: "Default/Preferences",
		text:     `{"signin":{"allowed":false,"allowed_on_next_startup":false},"credentials_enable_service":false,"profile":{"password_manager_enabled":false},"autofill":{"profile_enabled":false,"credit_card_enabled":false},"browser":{"check_default_browser":false}}`,
		begun:    "Local State",
		command: func(folder, page string) []string {
			return append([]string{"--user-data-dir=" + folder, "--no-first-run", "--no-default-browser-check", "--disable-sync"}, append(chromiumToo, page)...)
		},
		cookies: cookies,
	},
	{ // It may greet with its terms: to agree to them is the listener's. Its "Continue" also has it tell its maker how it is
		// used, whatever stood here before: the ways to do so are closed one by one.
		programs: foxes,
		settings: "user.js",
		text: `user_pref("browser.aboutwelcome.enabled", false);
user_pref("browser.shell.checkDefaultBrowser", false);
user_pref("browser.startup.homepage_override.mstone", "ignore");
user_pref("datareporting.healthreport.uploadEnabled", false);
user_pref("datareporting.usage.uploadEnabled", false);
user_pref("toolkit.telemetry.server", "");
user_pref("telemetry.fog.test.localhost_port", -1);
user_pref("app.normandy.enabled", false);
user_pref("app.shield.optoutstudies.enabled", false);
user_pref("browser.newtabpage.enabled", false);
user_pref("browser.newtab.preload", false);
user_pref("browser.newtabpage.activity-stream.feeds.topsites", false);
user_pref("browser.newtabpage.activity-stream.showSponsoredTopSites", false);
user_pref("browser.newtabpage.activity-stream.unifiedAds.tiles.enabled", false);
user_pref("identity.fxaccounts.enabled", false);
user_pref("signon.rememberSignons", false);
user_pref("extensions.formautofill.addresses.enabled", false);
user_pref("extensions.formautofill.creditCards.enabled", false);
user_pref("browser.privatebrowsing.autostart", false);
user_pref("privacy.sanitize.sanitizeOnShutdown", false);
`,
		begun: "cookies.sqlite",
		command: func(folder, page string) []string {
			return []string{"--no-remote", "--new-instance", "--profile", folder, page}
		},
		cookies: foxCookies,
		late:    1500 * time.Millisecond,
	},
}

// kind is the family of a program, or nil.
func kind(program string) *family {
	for _, f := range families {
		if slices.Contains(f.programs, called(program)) {
			return f
		}
	}
	return nil
}

const (
	opening = 15 * time.Second // to use its folder
	ending  = 8 * time.Second  // when asked to
)

// Ask opens the browser and waits until the listener is signed in there or
// closes it. The browser and its folder are gone when it returns. opened is
// told when the window is there. It gives the cookies' values, in order.
// ErrFolder can come with them.
func (b Browser) Ask(ctx context.Context, at At, opened func()) (values []string, err error) {
	if b.program == "" {
		b.program = find(ctx)
	}
	its := kind(b.program)
	if its == nil {
		return nil, ErrNone
	}
	if b.every == 0 {
		b.every = time.Second
	}
	folder, err := os.MkdirTemp(b.place(), "afloat-signin-")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStart, reason(err))
	}
	defer func() {
		for range 10 { // what ends last may still write
			if os.RemoveAll(folder) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		err = errors.Join(err, ErrFolder)
	}()
	settings := filepath.Join(folder, its.settings)
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStart, reason(err))
	}
	if err := os.WriteFile(settings, []byte(its.text), 0o600); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStart, reason(err))
	}
	cmd := exec.Command(b.program, its.command(folder, at.Page)...)
	cmd.Env, cmd.Dir = append(os.Environ(), b.Env...), filepath.VolumeName(folder)+string(filepath.Separator)
	group := childproc.Of(cmd)
	group.Seen = true
	if err := group.Start(false); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStart, reason(err))
	}
	forget, err := childproc.RecordGroup(b.Groups, cmd.Process.Pid)
	if err != nil {
		group.Over()
		cmd.Wait()
		return nil, fmt.Errorf("%w: %w", ErrStart, err)
	}
	over := make(chan struct{})
	go func() { cmd.Wait(); close(over) }()
	// end has it close as if by hand: some write down then what they still hold.
	end := func() {
		select {
		case <-over:
		default:
			group.Close()
			select {
			case <-over:
			case <-time.After(ending):
			}
		}
		group.Over()
		<-over
		forget()
	}

	look := func() (all []string, _ error) {
		got, err := its.cookies(folder, at.Site, at.Cookies...)
		if err != nil {
			return nil, err
		}
		for _, name := range at.Cookies {
			if got[name] == "" {
				return nil, nil
			}
			all = append(all, got[name])
		}
		return all, nil
	}
	tick := time.NewTicker(b.every)
	defer tick.Stop()
	started, inside := time.Now(), false
	for {
		gone := false
		select {
		case <-ctx.Done():
			end()
			return nil, ctx.Err()
		case <-over:
			gone = true
		case <-tick.C:
		}
		if !inside {
			if _, err := os.Stat(filepath.Join(folder, its.begun)); err == nil {
				if inside = true; opened != nil {
					opened()
				}
			} else if gone || time.Since(started) > opening {
				end()
				return nil, ErrStart
			}
		}
		found, err := look()
		if found == nil && !gone && !errors.Is(err, ErrHidden) {
			continue // it may be writing just now
		}
		if found != nil && !gone { // a page may just have been given newer ones
			select {
			case <-ctx.Done():
				end()
				return nil, ctx.Err()
			case <-over:
			case <-time.After(its.late):
			}
			if newer, _ := look(); newer != nil {
				found = newer
			}
		}
		end()
		// What it wrote at its end is the newest.
		if newest, e := look(); newest != nil || found == nil {
			found, err = newest, e
		}
		switch {
		case found != nil:
			return found, nil
		case err != nil:
			return nil, err
		}
		return nil, ErrLeft
	}
}

// place is where the folder can be: a snap sees only a folder of its own.
func (b Browser) place() string {
	if real, err := filepath.EvalSymlinks(b.program); err == nil && filepath.Base(real) == "snap" {
		if home, err := os.UserHomeDir(); err == nil {
			if at := filepath.Join(home, "snap", filepath.Base(b.program), "common"); os.MkdirAll(at, 0o700) == nil {
				return at
			}
		}
	}
	return b.Folder
}

// Tidy removes what a try that was cut off left.
func (b Browser) Tidy() {
	left, _ := filepath.Glob(filepath.Join(b.Folder, "afloat-signin-*"))
	home, _ := os.UserHomeDir()
	snaps, _ := filepath.Glob(filepath.Join(home, "snap", "*", "common", "afloat-signin-*"))
	for _, f := range append(left, snaps...) {
		os.RemoveAll(f)
	}
}
