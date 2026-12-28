package player

import (
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"afloat/engine"
	"afloat/library"
	"afloat/source"
)

func TestPauseDuringEndOfFileRetry(t *testing.T) {
	in(t, 2, func(r *room) {
		r.Seek(199 * time.Second)
		r.Play()
		r.fails(io.EOF)
		r.Pause()
		r.fails(io.EOF)
		r.starts()
		if r.Queue.Pos() != 1 || !r.last().paused || !r.s.paused || r.Now().Playing {
			r.t.Fatalf("next song should be paused: %+v, load %+v", r.Now(), r.last())
		}
	})
}

func TestStepBeforeSwitchNotice(t *testing.T) {
	for _, step := range []string{"next", "back"} {
		t.Run(step, func(t *testing.T) {
			in(t, 4, func(r *room) {
				r.Play()
				r.starts()
				r.plays(199 * time.Second)
				ev := engine.Event{Kind: engine.Advanced, From: r.gen, Gen: r.gen + 1, Plan: *r.s.plan, Final: 200 * time.Second, Length: 200 * time.Second}
				r.s.gen, r.s.pos, r.s.sw = ev.Gen, 0, &ev // B is already audible
				want := 2
				if step == "next" {
					r.Next()
				} else {
					r.PlayNow(sc(4))
					if !r.Back() {
						r.t.Fatal("no list to go back to")
					}
					want = 1
				}
				r.Event(ev)
				r.run()
				if r.Queue.Pos() != want || r.last().from != 0 {
					r.t.Fatalf("at %d, %v, want %d at its start", r.Queue.Pos(), r.last().from, want)
				}
			})
		})
	}
}

func TestFolderAnswerAfterAnotherChoice(t *testing.T) {
	for _, later := range []string{"usualfolder", "folder"} {
		t.Run(later, func(t *testing.T) {
			was := opens
			defer func() { opens = was }()
			at(t, func(d *desk) {
				d.keeps(func(string) ([]library.Place, error) { return nil, nil })
				slow := d.t.TempDir()
				hold := make(chan struct{})
				opens = func(path string) error {
					if path == slow {
						<-hold
					}
					return nil
				}
				v := d.window(nil, nil)
				v.ask(ask{Do: "folder", Text: d.t.TempDir()})
				v.ask(ask{Do: "folder", Text: slow})
				want := ""
				if later == "folder" {
					want = d.t.TempDir()
					v = d.window(nil, nil)
				}
				v.ask(ask{Do: later, Text: want})
				close(hold)
				if got := d.settings().Folder; got != want {
					d.t.Fatalf("saved %q, want %q", got, want)
				}
			})
		})
	}
}

func TestProfileAnswerAfterAnotherChoice(t *testing.T) {
	for _, later := range []string{"off", "another"} {
		t.Run(later, func(t *testing.T) {
			at(t, func(d *desk) {
				a := d.from.account().Account
				resolve := a.Profile
				hold := make(chan struct{})
				a.Profile = func(ctx context.Context, page string) (int64, string, error) {
					id, name, err := resolve(ctx, page)
					if name == "slow" {
						<-hold
					}
					return id, name, err
				}
				v := d.window(nil, nil)
				v.ask(ask{Do: "profile", Text: "first"})
				v.ask(ask{Do: "profile", Text: "slow"})
				want := later
				if later == "off" {
					want = ""
				} else {
					v = d.window(nil, nil)
				}
				v.ask(ask{Do: "profile", Text: later})
				close(hold)
				if got := d.settings().Profile.Name; got != want || v.now.Profile != want {
					d.t.Fatalf("saved %q, showing %q, want %q", got, v.now.Profile, want)
				}
			})
		})
	}
}

func TestCoverAnswerAfterNewPicture(t *testing.T) {
	for _, stage := range []string{"disk", "fetch"} {
		t.Run(stage, func(t *testing.T) {
			at(t, func(d *desk) {
				p, k := some(1)
				p[0].Cover = "https://i1.sndcdn.com/old-large.jpg"
				d.has(p)
				d.on(func() (string, error) { d.Add(k, false); return "", nil })
				hold := make(chan struct{})
				d.OnDisk = func(places []library.Place) (string, bool) {
					if places[0].Cover == "https://i1.sndcdn.com/old-large.jpg" {
						if stage == "fetch" {
							return "", false
						}
						<-hold
						return "/old.jpg", true
					}
					return "/new.jpg", true
				}
				v := d.window(func(context.Context, []library.Place) (string, error) { <-hold; return "", nil }, nil)
				v.ask(ask{Do: "cover", Keys: k})
				p[0].Title, p[0].Cover = "Changed", "https://i1.sndcdn.com/new-large.jpg"
				d.has(p)
				synctest.Wait()
				v.ask(ask{Do: "cover", Keys: k})
				close(hold)
				synctest.Wait()
				if len(v.covers) != 1 || v.covers[0].Path != "/new.jpg" {
					d.t.Fatalf("covers %v", v.covers)
				}
			})
		})
	}
}

// A window waits for a read reply even when another client clears the
// profile. It must be released without showing the outdated result.
func TestWindowWaitsForSupersededProfile(t *testing.T) {
	at(t, func(d *desk) {
		a := d.from.account().Account
		resolve := a.Profile
		hold := make(chan struct{})
		a.Profile = func(ctx context.Context, page string) (int64, string, error) {
			id, name, err := resolve(ctx, page)
			<-hold
			return id, name, err
		}
		v := d.window(nil, nil)
		v.ask(ask{Do: "profile", Text: "first"})
		d.want("gone from here", "profile off")
		close(hold)
		synctest.Wait()
		if v.read == nil || v.read.OK || v.read.Text != "" || v.now.Profile != "" {
			d.t.Fatalf("profile %q, read %+v", v.now.Profile, v.read)
		}
	})
}

// While removal is waiting for its final acknowledgement, choose a
// public profile through a second window. The new library must survive.
func TestChoiceDuringRemoval(t *testing.T) {
	at(t, func(d *desk) {
		gate := make(chan struct{})
		signed := source.Signed{ID: 33, Name: "First"}
		d.from.account().Account.SignIn = &source.SigningIn{
			State:  func() source.Signed { return signed },
			Out:    func(context.Context) error { signed = source.Signed{}; <-gate; return nil },
			Settle: func() {},
		}
		p, k := some(2)
		d.w.sc, d.w.parts = p, []library.Part{{Name: "likes", Fetched: time.Now(), Likes: []library.Like{{Key: k[1]}}}}
		v, w := d.window(nil, nil), d.window(nil, nil)
		v.ask(ask{Do: "profile", Text: "off"})
		if signed.ID != 0 {
			d.t.Fatal("removal didn't start")
		}
		w.ask(ask{Do: "profile", Text: "other"})
		close(gate)
		synctest.Wait()
		if got := d.settings().Profile.Name; got != "other" || len(w.likes) != 1 {
			d.t.Fatalf("profile %q likes %v", got, w.likes)
		}
	})
}
