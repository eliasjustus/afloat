package player

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"afloat/library"
	"afloat/signin"
	"afloat/source"
)

// SignIn is how the listener gives the values of a sign-in at SoundCloud.
type SignIn struct {
	// Browser has them sign in at a page in their own browser, on the screen
	// that the variables name, and says when it is open. It gives the values of
	// the cookies, in order.
	Browser func(ctx context.Context, at source.SignInPage, screen []string, opened func()) (values []string, err error)
}

// The steps of a try. In whose, somebody else signed in than the one whose
// music is here, and the listener is asked.
const (
	stepOpening  = "opening"
	stepWaiting  = "waiting"
	stepChecking = "checking"
	stepOther    = "other"
)

// signing is one try to sign in. It belongs to nobody who asked for it: they
// wait for it, and it goes on when their window is gone.
type signing struct {
	step   string
	other  string // who that is
	yes    chan struct{}
	stop   context.CancelFunc
	over   chan struct{}
	answer string // once it is over
	err    error
}

// door is where the listener signs in and out.
type door struct {
	*Control
	now  *signing // a try under way, or nil
	note string   // what the listener should know of the last one
}

// signedIn is the sign-in that is there, one that has ended too.
func (c *Control) signedIn() source.Signed {
	if in := c.from.account().Account.SignIn; in != nil {
		return in.State()
	}
	return source.Signed{}
}

// account is whose likes and lists are here, and whether they are read with a
// sign-in.
func (c *Control) account() (of Profile, signed bool) {
	if s := c.signedIn(); s.ID != 0 {
		return Profile{ID: s.ID, Name: s.Name}, true
	}
	return c.set.Profile, false
}

const (
	signInEnded = "Your sign-in at SoundCloud has ended. Sign in again."
	signInHeld  = "Another Afloat is using your sign-in at SoundCloud. Quit that one, then start this one again."
)

// Screen are those of a program's variables that say which screen it is on.
func Screen(environ []string) []string {
	return slices.DeleteFunc(slices.Clone(environ), func(v string) bool {
		name, value, _ := strings.Cut(v, "=")
		return value == "" || len(v) > 4096 || strings.ContainsRune(v, 0) || !slices.Contains(
			[]string{"WAYLAND_DISPLAY", "DISPLAY", "XAUTHORITY", "XDG_SESSION_TYPE", "XDG_CURRENT_DESKTOP", "XDG_SESSION_DESKTOP", "DESKTOP_SESSION"}, name)
	})
}

// here is the command: it waits until the listener has signed in.
func (d *door) here(ctx context.Context, screen []string) (string, error) {
	s, err := d.start(screen, nil, false)
	if err != nil {
		return "", err
	}
	select {
	case <-s.over:
		return s.answer, s.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// start begins a try, or gives the one under way. values are a pair that
// was pasted; without them the browser opens. asks says that somebody is there
// who can be asked whether another account is meant.
func (d *door) start(screen, values []string, asks bool) (s *signing, err error) {
	_, err = d.on(func() (string, error) {
		if s = d.now; s != nil {
			return "", nil
		}
		if d.from.account().Account.SignIn == nil {
			return "", problem("There is no signing in here.")
		}
		if o := d.from.account(); !o.On() {
			return "", problem(o.Away())
		}
		if d.signedIn().Held {
			return "", problem(signInHeld)
		}
		if was := d.signedIn(); was.ID != 0 && !was.Ended {
			return "", problem("You are signed in as " + was.Name + ". Sign out first.")
		}
		s = &signing{step: stepOpening, yes: make(chan struct{}, 1), over: make(chan struct{})}
		if values != nil {
			s.step = stepChecking
		}
		var ctx context.Context
		ctx, s.stop = context.WithCancel(d.ctx)
		d.now, d.note = s, ""
		d.last.Go(func() { d.sign(ctx, s, Screen(screen), values, asks) })
		return "", nil
	})
	return s, err
}

// stepTo says how far a try is.
func (d *door) stepTo(s *signing, step string) {
	d.on(func() (string, error) { s.step = step; return "", nil })
}

func (d *door) sign(ctx context.Context, s *signing, screen, values []string, asks bool) {
	defer s.stop()
	who, note, err := d.signAs(ctx, s, screen, values, asks)
	d.on(func() (string, error) {
		d.now = nil
		if s.err = err; err != nil {
			if !errors.Is(err, context.Canceled) {
				d.note = err.Error()
			} else {
				s.err = problem("It was called off.")
			}
			return "", nil
		}
		s.answer = "You are signed in as " + who.Name + ". Your music is being read." + note
		if d.note = strings.TrimSpace(note); d.set.Profile.ID != who.ID {
			d.set.Profile = Profile{} // it isn't theirs
			d.keep()
		}
		d.reader.stop()
		d.leaves(d.theirs(who.ID))
		d.Asked()
		d.last.Go(d.reader.readNow)
		return "", nil
	})
	close(s.over)
}

const askFor = 10 * time.Minute // that a question stands

// signAs gets a pair and makes it the sign-in, once it is clear whose it is
// and that they are meant.
func (d *door) signAs(ctx context.Context, s *signing, screen, values []string, asks bool) (who Profile, note string, err error) {
	in, pasted := d.from.account().Account.SignIn, values != nil
	if !pasted {
		got, err := d.SignIn.Browser(ctx, in.Page, screen, func() { d.stepTo(s, stepWaiting) })
		if errors.Is(err, signin.ErrFolder) {
			d.log.Error("the browser's folder is still there")
			note = " What the browser left could not be removed. It is gone once you log out of the computer."
		}
		if len(got) == 0 {
			return who, "", signProblem(err)
		}
		values = got
		d.stepTo(s, stepChecking)
	}
	if who.ID, who.Name, err = in.Who(ctx, values); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return who, "", signProblem(err)
	}
	before := ""
	if _, err := d.on(func() (string, error) {
		if of, _ := d.account(); of.ID != 0 && of.ID != who.ID {
			before = of.Name
			if asks {
				s.step, s.other = stepOther, who.Name
			}
		}
		return "", nil
	}); err != nil {
		return who, "", err
	}
	if before != "" && !asks {
		return who, "", problem("That is " + who.Name + ", and the music here is of " + before + ". Take that away first: afloat profile off")
	}
	if before != "" {
		select {
		case <-s.yes:
			d.stepTo(s, stepChecking)
		case <-ctx.Done():
			return who, "", ctx.Err()
		case <-time.After(askFor):
			return who, "", context.Canceled
		}
	}
	if ctx.Err() != nil {
		return who, "", ctx.Err()
	}
	// From here on it is done, also when it is called off now. The copies first:
	// Afloat may end while the values are proved.
	note += d.inCopies(d.theirs(who.ID))
	err = in.Take(context.WithoutCancel(ctx), who.ID, pasted)
	return who, note, signProblem(err)
}

// signProblem puts in words why nobody is signed in.
func signProblem(err error) error {
	paste := " You can paste two values from it instead."
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, signin.ErrNone):
		return &trouble{"Afloat found no browser it can open: it needs Firefox or Chrome, not from Flatpak. You can paste two values instead.", err}
	case errors.Is(err, signin.ErrStart):
		return &trouble{"Your browser didn't open." + paste, err}
	case errors.Is(err, signin.ErrLeft):
		return &trouble{"The browser was closed, and Afloat found no sign-in in it." + paste, err}
	case errors.Is(err, signin.ErrHidden):
		return &trouble{"Your browser doesn't let Afloat see the sign-in." + paste, err}
	case source.Has(err, source.Unfit):
		return &trouble{"Those aren't the two values of a sign-in at SoundCloud.", err}
	case source.Has(err, source.SignIn):
		return &trouble{"SoundCloud doesn't take this sign-in. Try again.", err}
	case source.Has(err, source.Missing) || source.Soon(err):
		return say("SoundCloud", err)
	}
	return &trouble{"Signing in didn't work: " + err.Error() + ".", err}
}

// shut says why somebody was signed out.
func (d *door) shut(why string) {
	d.on(func() (string, error) { d.note = why; return "", nil })
}

// callOff ends the try under way and waits until nothing of it is left.
func (d *door) callOff() (was bool) {
	var s *signing
	d.on(func() (string, error) {
		if s = d.now; s != nil {
			s.stop()
		}
		d.note = ""
		return "", nil
	})
	if s != nil {
		<-s.over
	}
	return s != nil
}

const signedOut = "You are signed out here. SoundCloud ends it for good in its own settings, with Revoke all."

// signOut takes the sign-in away here, and with it what only it showed.
func (d *door) signOut(ctx context.Context) (string, error) {
	off := d.callOff()
	if o := d.from.account(); d.AddOns != nil && o.Empty() && d.AddOns.Left(o.ID) {
		stays := false
		d.on(func() (string, error) {
			stays = d.set.Profile.ID != 0
			d.Hide(func(l *library.Library) { l.SignedOut(o.ID, stays) })
			d.Forget()
			d.Asked()
			return "", nil
		})
		if err := d.saved(o.ID, stays); err != nil {
			return "", err
		}
		if err := d.AddOns.Forget(o.ID); err != nil {
			return "", &trouble{"You aren't signed out: " + err.Error() + ".", err}
		}
		return signedOut, nil
	}
	if answer, err := d.on(func() (string, error) {
		if off && d.signedIn().ID == 0 {
			return "Signing in was called off.", nil
		}
		if d.signedIn().Held {
			return "", problem(signInHeld)
		}
		if was := d.signedIn(); was.ID == 0 && !was.Kept {
			return "", problem("You aren't signed in.")
		}
		return "", nil
	}); answer != "" || err != nil {
		return answer, err
	}
	stays, err := d.letGo(false)
	if errors.Is(err, errUnsaved) {
		return "", err
	} else if err != nil {
		return "", &trouble{"You are signed out, but " + stillThere(err), err}
	}
	answer := signedOut
	if stays {
		answer += " Your public likes and playlists stay."
	}
	return answer, nil
}

// stillThere says that the values weren't erased, and what comes of that.
func stillThere(err error) string {
	if errors.Is(err, source.ErrLater) {
		return "the file with the sign-in is still there: SoundCloud's add-on doesn't answer. It is erased before the add-on is used again."
	}
	return "the file with the sign-in can't be erased: " + err.Error() + ". The next start signs you in again."
}

// letGo erases the sign-in. What the public profile shows stays if it was
// connected before. The source may take its time, so it isn't called on the
// loop.
//
// What only the sign-in showed goes first and is off the disk before the
// sign-in is: ended anywhere in between, Afloat is still signed in and reads
// it again. The other way round it would stay for good. So where that can't be
// saved nobody is signed out, errUnsaved, unless they must be.
func (d *door) letGo(must bool) (stays bool, failed error) {
	hide := func() {
		d.reader.stop()
		d.Hide(func(l *library.Library) { l.SignedOut(d.from.account().ID, stays) })
		d.Forget()
		d.Asked()
	}
	if _, err := d.on(func() (string, error) {
		was := d.signedIn()
		stays = d.set.Profile.ID != 0 && (was.Kept || d.set.Profile.ID == was.ID) // of a kept one it isn't known whose it is
		hide()
		return "", nil
	}); err != nil { // Afloat is ending
		return false, errUnsaved
	}
	if err := d.saved(d.from.account().ID, stays); err != nil && !must {
		d.on(func() (string, error) { d.last.Go(d.reader.readNow); return "", nil }) // what was hidden comes again
		return false, &trouble{err.Error() + rereads, err}
	}
	failed = d.from.account().Account.SignIn.Out(d.ctx)
	defer func() { d.saved(d.from.account().ID, stays) }()
	d.on(func() (string, error) {
		hide() // a reading may have begun meanwhile
		if stays {
			d.last.Go(d.reader.readNow)
		}
		return "", nil
	})
	return stays, failed
}

const rereads = " Until your likes and playlists are read again, some of them are missing here."

// Settle waits, once Afloat ends, until no try to sign in is under way and
// the sign-in is saved.
func (c *Control) Settle() {
	c.last.Wait()
	if in := c.from.account().Account.SignIn; in != nil {
		in.Settle()
	}
}

// toldAccount is the sign-in at SoundCloud and a try to get one.
type toldAccount struct {
	Name  string `json:"name,omitempty"` // who is signed in
	Ended bool   `json:"ended,omitempty"`
	Step  string `json:"step,omitempty"`  // of a try: opening, waiting, checking or other
	Other string `json:"other,omitempty"` // who signed in, where they aren't whose music is here
	Note  string `json:"note,omitempty"`  // what became of the last try
}

func (d *door) told() toldAccount {
	was := d.signedIn()
	t := toldAccount{Name: was.Name, Ended: was.Ended, Note: d.note}
	if s := d.now; s != nil {
		t.Step, t.Other = s.step, s.other
	} else if t.Note == "" && was.Held {
		t.Note = signInHeld
	} else if t.Note == "" && was.Why != "" {
		t.Note = "You are signed out: " + was.Why + "."
	}
	return t
}

// windowSign does what a window asks about the sign-in, outside of the loop.
func (d *door) windowSign(w *window, a ask) {
	note := ""
	switch a.Do {
	case "signin":
		if _, err := d.start(a.Screen, a.Values, true); err != nil {
			note = err.Error()
		}
	case "signinyes":
		d.on(func() (string, error) {
			if s := d.now; s != nil && s.step == stepOther {
				select {
				case s.yes <- struct{}{}:
				default:
				}
			}
			return "", nil
		})
	case "signinstop":
		d.callOff()
	case "signout":
		text, err := d.signOut(d.ctx)
		if note = text; err != nil {
			note = err.Error()
		}
	}
	if note != "" {
		d.on(func() (string, error) { w.say(message{Said: note}); return "", nil })
	}
}

// keyLike finds what may be a value of a sign-in: one that says so, three parts
// of letters that are a signed text, SoundCloud's older form, or a long word of
// letters and digits, whatever stands around it.
var (
	keyNamed = regexp.MustCompile(`(?i)(oauth|access|refresh)_token|\boauth\s+\S{16}|\bbearer\s+\S{16}`)
	keyWords = regexp.MustCompile(`\bey[\w-]{8,}\.[\w-]+(\.[\w-]*)?|\b\d-\d{3,}-\d{3,}-\w{8,}`)
	longWord = regexp.MustCompile(`[A-Za-z0-9_.+/=%~|:-]{32,}`)
)

// opensAccount says that text may hold such a value. It is sent nowhere.
func opensAccount(text string) bool {
	text = strings.Map(func(r rune) rune { // what can't be seen
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, text)
	if keyNamed.MatchString(text) || keyWords.MatchString(text) {
		return true
	}
	return slices.ContainsFunc(strings.Fields(text), func(w string) bool {
		if onSite(w) { // of which only the page goes out: small letters and hyphens, or a short sign
			page, _, _ := strings.Cut(w, "?")
			return slices.ContainsFunc(strings.Split(page, "/"), func(part string) bool {
				return len(part) >= 32 && !strings.Contains(part, "-") && strings.ContainsAny(part, "0123456789") && strings.ToLower(part) != part
			})
		}
		return slices.ContainsFunc(longWord.FindAllString(w, -1), func(w string) bool {
			return strings.ContainsAny(w, "0123456789") && strings.ContainsFunc(w, func(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' })
		})
	})
}

var errKey = problem("That looks like a password or a key. It wasn't sent anywhere.")

// notWords is why what isn't searched for.
func notWords(what string) error {
	if opensAccount(what) {
		return errKey
	}
	return errNamed
}
