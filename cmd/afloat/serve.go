package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"time"

	"afloat/covers"
	"afloat/engine"
	"afloat/feedback"
	"afloat/files"
	"afloat/homeserver"
	"afloat/internal/helpers"
	"afloat/internal/listfile"
	"afloat/internal/lock"
	"afloat/internal/login"
	"afloat/internal/programs"
	"afloat/internal/updates"
	"afloat/internal/version"
	"afloat/internal/ytdlp"
	"afloat/library"
	"afloat/lyrics"
	"afloat/player"
	"afloat/portal"
	"afloat/signin"
	"afloat/soundcloud"
	"afloat/source"
	"afloat/state"
	"afloat/youtube"
)

var errRunning = errors.New("Afloat is running already.")

// locks are held till this process ends.
var locks []*lock.Held

// alone holds path for this process alone, until it ends.
func alone(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	held, err := lock.Take(path)
	if errors.Is(err, lock.ErrHeld) {
		return errRunning
	}
	locks = append(locks, held)
	return err
}

// inbox is where feedback goes: "" for the real one, which only the listener's
// own Afloat writes to. A trial has another home or other folders, and tests
// have a bus of their own.
func inbox(installed bool, dirs state.Dirs) string {
	if other := os.Getenv("AFLOAT_FEEDBACK"); other != "" {
		return other
	}
	usual, err := accountDirs()
	if err != nil || !installed || os.Getenv("AFLOAT_PRIVATE_BUS") != "" || dirs.State != usual.State {
		return "off"
	}
	return ""
}

// choice leaves cancellation of a file or folder dialog silent.
func choice(path string, err error) (string, error) {
	if errors.Is(err, portal.ErrNone) {
		err = nil
	}
	return path, err
}

const lastCalls = 10 * time.Second

// inTime waits until all have ended, and says whether they did within so long.
func inTime(all *sync.WaitGroup, within time.Duration) bool {
	over := make(chan struct{})
	go func() { all.Wait(); close(over) }()
	select {
	case <-over:
		return true
	case <-time.After(within):
		return false
	}
}

// serve is the player: it runs until it is told to quit.
func serve(dirs state.Dirs, place string) error {
	if os.Getenv("GOMAXPROCS") == "" {
		// Its work is small, and on more threads the runtime's own watching
		// costs more than it.
		runtime.GOMAXPROCS(1)
	}
	first()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	// Heard from the first moment, and answered once there is something to end:
	// cut off while it renews the sign-in, it would sign the listener out.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	// One player for each state, cache and meeting place.
	defer func() { // a thread that waits for a drive that doesn't answer would hold them on
		for _, held := range locks {
			held.Free()
		}
	}()
	for _, dir := range alones(dirs, place) {
		if err := alone(filepath.Join(dir, "lock")); err != nil {
			return err
		}
	}
	if self, err := os.Executable(); err == nil {
		programs.Hold(self) // the folder of a version that runs stays
	}
	note := ""
	// A file that can't be read is set aside. Where even that fails nothing
	// may be written over it, and so nothing starts.
	loaded := func(what string, err error) error {
		var lost *state.Unpreserved
		if errors.As(err, &lost) {
			return fmt.Errorf("Afloat doesn't start, to keep your %s as it is: %w", what, err)
		}
		if b := (*state.Broken)(nil); errors.As(err, &b) && b.Err == state.ErrNewer {
			log.Error("a file of a newer version was set aside", "err", err)
			then := " It starts empty here."
			if !b.Back.IsZero() {
				then = " What it was on " + b.Back.Local().Format("2 January 2006") + " is back."
			}
			note += "A newer Afloat wrote your " + what + "; that is set aside in " + dirs.State + "." + then + " "
		} else if err != nil {
			log.Error("a file was set aside", "err", err)
			note += "Your " + what + " couldn't be read. It was set aside: " + dirs.State + ". "
		}
		return nil
	}
	if err := dirs.Enter(version.Number); err != nil { // no reason not to play
		log.Error("what was saved before this version couldn't be copied", "err", err)
	}
	set, err := state.LoadSettings(dirs, player.UsualSettings())
	unread := err != nil
	if err := loaded("settings", err); err != nil {
		return err
	}
	lib, aside := dirs.LoadLibrary()
	if err := loaded("library", aside); err != nil {
		return err
	}
	queue, offset, err := dirs.LoadQueue(lib)
	if err := loaded("queue", err); err != nil {
		return err
	}
	state.Doubt(lib, aside) // the queue brings songs of its own
	if err := dirs.Settle(version.Number, lib, queue, offset, aside, err); err != nil {
		if lib.QueueRestricted() {
			return fmt.Errorf("Afloat doesn't start, to keep your private songs private: %w", err)
		}
		log.Error("what came back couldn't be saved: the next start does it again", "err", err)
	}

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	loop := player.NewLoop()
	var p *player.Player
	server, serverErr := homeserver.Open(dirs.ServerFile(), log)
	if serverErr != nil {
		log.Error("no home server", "err", serverErr)
		note += "Your home server isn't connected any more: " + serverErr.Error() + ". "
	}
	relay, err := server.Relay()
	if err != nil {
		return err
	}
	defer relay.Close()
	var c *player.Control
	var added *outsiders
	var all []source.Source
	var sc *soundcloud.Client
	if !outsideOnly {
		sc = soundcloud.New(dirs.Cache, log)
		keeper, err := sc.KeepSignIn(ctx, dirs.AccountFile(), source.Leaving)
		if err != nil {
			log.Error("no sign-in", "err", err)
			note += "You are signed out: " + err.Error() + ". "
		}
		if keeper != nil {
			keeper.Changed = func() { loop.Post(func() {}) } // the windows are told then
			finishSignOut(dirs, keeper.SignOut, log)
		}
		cloud := soundcloud.Source(sc)
		cloud.Account.SignIn = soundcloud.SignIn(sc, func() *signin.Keeper { return keeper })
		all = []source.Source{source.Switched(cloud), source.Switched(youtube.Source(youtube.New()))}
	} else {
		added = openOutsiders(ctx, dirs, !set.LeaveTool, func() { loop.Post(func() {}) }, log)
		defer added.Close()
		// What Afloat knows of the two whether or not they are here.
		all = []source.Source{
			added.place(&source.Known{ID: library.SoundCloud, Takes: soundcloud.Link, Artist: soundcloud.Artist, ArtistList: soundcloud.ArtistList, Page: soundcloud.ProfilePage,
				Private: func(k library.Key) { c.Private(k) }},
				source.Source{ID: library.SoundCloud, Name: "SoundCloud", Pictures: soundcloud.Pictures, Takes: soundcloud.Link, Artist: soundcloud.Artist, ArtistList: soundcloud.ArtistList,
					Account: &source.Account{Page: soundcloud.ProfilePage, SignIn: &source.SigningIn{Page: soundcloud.SignInPage}}},
				"search", "open", "after", "ask", "stream", "drawn", "songs", "lists", "library"),
			added.place(&source.Known{ID: library.YouTube, Takes: youtube.Link},
				source.Source{ID: library.YouTube, Name: "YouTube", Pictures: youtube.Pictures, Needs: youtube.Needs, Takes: youtube.Link},
				"search", "open", "after", "stream", "again", "played"),
		}
		added.leave = set.LeaveSelf
		others, missing := added.startAll()
		note += missing
		all = append(all, others...)
	}
	all = append(all, source.Switched(homeserver.Source(server, relay)), files.Source())
	needed := func() bool { // by a source that is on; an add-on has its own
		return !outsideOnly && slices.ContainsFunc(all, func(o source.Source) bool { return o.On() && slices.Contains(o.Needs, "yt-dlp") })
	}
	tool := ytdlp.Keep(ctx, dirs.Cache, !outsideOnly && !set.LeaveTool, needed, log)
	clean, err := helpers.SetUp(dirs.Cache, tool, all, func(page string, excerpt bool) { loop.Post(func() { p.NotWhole(page, excerpt) }) }, log)
	if err != nil {
		return err
	}
	defer clean()
	writer := state.NewWriter(log)
	writer.Changed = func() { loop.Post(func() {}) } // the windows are told then
	defer writer.Close()
	files4 := map[string]string{"queue": dirs.QueueFile(), "place": dirs.PlaceFile(), "library": dirs.LibraryFile(), "settings": dirs.SettingsFile()}
	sound := engine.New(engine.Open(), func(ev engine.Event) { loop.Post(func() { p.Event(ev) }) })
	sound.SetHurry(600*time.Millisecond, 300*time.Millisecond)
	from := player.Sources{All: all, Files: files.Here(), Peaks: sound.Peaks, Words: lyrics.New().Find,
		Shelf: &lyrics.Shelf{Own: dirs.WordsFolder(), Found: filepath.Join(dirs.Cache, "words"), Write: state.WriteAtomic},
		Choose: func(ctx context.Context) (string, error) {
			return choice(portal.OpenFile(ctx, "Words for this song", "Words with times (.lrc)", "*.[lL][rR][cC]"))
		},
		Folder: func(ctx context.Context) (string, error) {
			return choice(portal.OpenFolder(ctx, "Your music folder"))
		},
		Lists: func(ctx context.Context) (string, error) {
			return choice(portal.OpenFile(ctx, "Playlists from a file", "Playlists (.csv, .zip, .json)", listfile.Patterns...))
		},
		AddOn: func(ctx context.Context) (string, error) {
			return choice(portal.OpenFile(ctx, "Another source", "Sources for Afloat (.afloat)", "*.afloat"))
		}}
	go from.Shelf.Tidy()
	p = player.New(ctx, sound, from, lib, queue, offset, loop.Post, func(part string, raw []byte) { writer.Save(files4[part], raw) }, log)
	c = player.NewControl(p, loop, from, sound, set, writer.Err, log)
	c.Note, c.Saved, c.Copies = note, writer.Wait, dirs.InCopies
	c.RestoreServer(server, serverErr)
	c.Tool = tool
	tool.OnChange(func() { loop.Post(func() {}) }) // the windows are told then
	if added != nil {
		c.Tool, c.AddOns = added, added
	}
	server.Changed = func() { loop.Post(func() {}) } // the windows are told then
	server.Known = c.KnownAt(library.Server)
	var newer *updates.Keeper
	installed := false
	var renew func() error // see programs.Place.Renew
	if home, err := os.UserHomeDir(); err == nil {
		if self, err := os.Executable(); err == nil {
			usual := programs.Usual(home)
			newer = updates.Open(self, usual, !set.LeaveSelf, log)
			newer.Changed = func() { loop.Post(func() {}) } // the windows are told then
			c.Newer = newer
			beside := programs.StarterOf(self)
			c.Goes = beside != "" && usual.Is(programs.Folder(filepath.Dir(beside)))
			if c.Goes {
				renew = func() error { return usual.Renew(filepath.Base(filepath.Dir(self))) }
			}
			if unread && (newer.State().Can || added != nil) { // they may have turned it off
				c.LeaveSelf()
				c.Note += "Afloat doesn't look for newer versions until you turn that on again. "
			}
			if entry := login.Usual(home); entry.Installed(self) {
				c.Login = entry
				installed = true
			}
		}
	}
	if sc != nil {
		sc.Private = c.Private
	}
	box, err := feedback.Open(dirs.FeedbackFile(), feedback.NewSender(inbox(installed, dirs)), loop.Post, log)
	if err != nil { // the music doesn't wait for that
		log.Error("what was written to Afloat's makers can't be read", "err", err)
		c.Note += "What you wrote to Afloat's makers couldn't be read. "
	}
	c.Feedback, p.Heard = box, box.Listen
	browser := signin.Browser{Folder: privately(place), Groups: filepath.Join(dirs.Cache, "groups")}
	browser.Tidy()
	defer notPrivately()
	c.SignIn = player.SignIn{Browser: func(ctx context.Context, at source.SignInPage, screen []string, opened func()) ([]string, error) {
		b := browser
		b.Env = screen
		return b.Ask(ctx, signin.At(at), opened)
	}}
	shelf := covers.New(filepath.Join(dirs.Cache, "covers"), log)
	shelf.May = from.Pictures
	c.OnDisk = shelf.Here
	shelf.Own = func(ctx context.Context, address string) (io.ReadCloser, bool, error) {
		if !homeserver.Own(address) {
			return nil, false, nil
		}
		if o, _ := from.Source(library.Server); !o.On() {
			return nil, true, covers.ErrNone
		}
		picture, err := server.Cover(ctx, address)
		if err != nil && !source.Soon(err) {
			err = covers.ErrNone
		}
		return picture, true, err
	}

	door, err := listen(place)
	if err != nil {
		return err
	}
	quit := make(chan struct{})
	var once sync.Once
	leave := func() { once.Do(func() { close(quit) }) }
	c.Quit = leave
	go func() { <-signals; leave() }()

	var calls sync.WaitGroup
	calls.Go(func() { c.Keep(ctx) })
	if newer != nil {
		calls.Go(func() { newer.Run(ctx, 3*time.Minute) }) // a start has other things to do
	}
	if renew != nil {
		calls.Go(func() {
			for wait := time.Minute; ; wait = min(2*wait, 10*time.Minute) {
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
				err := renew()
				if err == nil {
					return
				}
				log.Info("the starter isn't this version's yet", "why", err)
			}
		})
	}
	if added != nil {
		calls.Go(func() {
			added.renew(ctx, func(id library.Source) bool {
				return slices.ContainsFunc(all, func(o source.Source) bool { return o.ID == id && o.Asks() })
			}, c.Reshelve)
		})
	}
	calls.Go(func() {
		for {
			conn, err := door.Accept()
			if err != nil {
				if !errors.Is(err, net.ErrClosed) {
					log.Error("no more commands can be taken", "err", err)
					leave()
				}
				return
			}
			calls.Go(func() {
				answerOne(ctx, conn, func(ctx context.Context, r request) (string, error) {
					if len(r.Words) > 0 && r.Words[0] == "quit" {
						leave()
						<-ctx.Done() // the answer comes once everything is saved
						return "Afloat has ended.", nil
					}
					if len(r.Words) == 3 && r.Words[0] == "window" { // see front
						if !c.Front(ctx, r.Screen, r.Words[2]) {
							return "", errors.New("No window is open there.")
						}
						return "", nil
					}
					if len(r.Words) > 0 && r.Words[0] == "signin" {
						return c.SignInHere(ctx, r.Screen)
					}
					return c.Do(ctx, r.Folder, r.Words)
				}, func(ctx context.Context, conn net.Conn) { c.Window(ctx, conn, shelf.Path, sound.PrintHistory) })
			})
		}
	})
	log.Info("ready", "version", version.String(), "songs", queue.Len())
	bus := openBus(p, loop, log)
	loop.Run(quit, p.Busy, p.Tick, func() { c.EndTurn(); bus.publish() })
	bus.close()
	p.Close()
	failed := writer.Close()
	door.Close()
	stop() // whoever asked to quit has the answer now
	if n := engine.WaitCommands(3 * time.Second); n != 0 {
		log.Error("helpers did not end in time", "count", n)
	}
	if !inTime(&calls, lastCalls) { // all is saved, and the sign-in is waited for below
		log.Error("something didn't end in time: a drive that doesn't answer, say")
	}
	box.Close()
	c.Settle()
	log.Info("ended")
	return failed
}
