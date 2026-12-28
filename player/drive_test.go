package player

import (
	"context"
	"io/fs"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"afloat/engine"
	"afloat/internal/testpath"
	"afloat/library"
)

// What is asked of a drive that doesn't answer: no context ends it.
func hangs(t *testing.T) (ask func()) {
	never := make(chan struct{})
	t.Cleanup(func() { synctest.Wait() })
	t.Cleanup(func() { close(never) })
	return func() { <-never }
}

// The player's loop, on which everything else waits, goes on without a drive
// that doesn't answer. Its songs keep their place, and playing stops once for
// all of them.
func TestLoopDoesNotWaitForADrive(t *testing.T) {
	in(t, 0, func(r *room) {
		waits := hangs(r.t)
		defer func(was func(string) (fs.FileInfo, error)) { stat = was }(stat)
		stat = func(path string) (fs.FileInfo, error) {
			if strings.Contains(path, "dead") {
				waits()
			}
			return os.Stat(path)
		}
		var keys []library.Key
		for _, path := range []string{"/dead/a/1.mp3", "/dead/b/2.mp3", "/dead/a/3.mp3", "/dead/c/4.mp3", "/there/5.mp3"} {
			keys = append(keys, r.Library.Put(place(library.KeyOf(library.File, testpath.Of(path)), path))...)
		}
		r.PlayAll(keys, 0, library.Origin{})
		r.starts()
		r.plays(5 * time.Second)
		ends := func() {
			began := time.Now()
			r.Event(engine.Event{Gen: r.gen, Kind: engine.Failed, Err: garbled})
			if took := time.Since(began); took > time.Second {
				t.Fatalf("the loop stood still for %v", took)
			}
		}
		ends()
		if s := r.Now(); r.Queue.Pos() != 0 || s.Position != 5*time.Second || !strings.HasPrefix(s.Note, "The file isn't there") {
			t.Fatalf("at %d: %+v", r.Queue.Pos(), s)
		}
		r.Next() // the listener goes on, and past all of them
		for i := 0; i < 20 && r.gen != 0 && r.Queue.Pos() != 4; i++ {
			ends()
			r.run()
		}
		if r.Queue.Pos() != 4 || r.paused {
			t.Errorf("at %d, paused %v: %q", r.Queue.Pos(), r.paused, r.note)
		}
	})
}

// A file on such a drive holds up neither the other files nor the end.
func TestFileThatDoesNotAnswer(t *testing.T) {
	at(t, func(d *desk) {
		waits := hangs(d.t)
		stuck, good := file("stuck.mp3", "Stuck"), file("good.mp3", "Good")
		read := map[string]bool{}
		d.from.Files.Read = func(_ context.Context, path string, _ map[string]string) ([]library.Place, error) {
			if path == stuck.Key.ID() {
				waits()
			}
			read[path] = true
			return []library.Place{good}, nil
		}
		ctx, stop := context.WithCancel(d.t.Context())
		over := make(chan struct{})
		go func() { d.music.keepFiles(ctx); close(over) }()
		for _, p := range []library.Place{stuck, good} {
			p.Unread = true
			d.on(func() (string, error) { d.Player.Add(d.Library.Put(p), false); d.music.unread.now(); return "", nil })
			time.Sleep(time.Second)
		}
		time.Sleep(time.Minute)
		if !read[good.Key.ID()] {
			t.Error("a minute later the good file isn't read")
		}
		d.on(func() (string, error) {
			if !d.Library.Place(stuck.Key).Unread {
				t.Error("the file that didn't answer counts as read")
			}
			d.music.unread.now()
			return "", nil
		})
		time.Sleep(time.Second)
		stop() // while it is asked again
		synctest.Wait()
		select {
		case <-over:
		default:
			t.Error("the end waits for the drive")
		}
	})
}

// Nor do its songs' covers hold up others, or a window that goes.
func TestCoverThatDoesNotAnswer(t *testing.T) {
	at(t, func(d *desk) {
		waits := hangs(d.t)
		places, k := some(9)
		d.has(places)
		d.OnDisk = func(p []library.Place) (string, bool) {
			if p[0].Key != k[8] {
				waits()
			}
			return "/good.jpg", true
		}
		w := d.window(nil, nil)
		for _, key := range k {
			w.ask(ask{Do: "cover", Keys: []library.Key{key}})
		}
		time.Sleep(time.Minute)
		if !slices.Contains(w.covers, toldCover{k[8], "/good.jpg"}) {
			t.Errorf("the cover that is there never came: %v", w.covers)
		}
		w.ask(ask{Do: "cover", Keys: k[:1]})
		near, far := net.Pipe()
		gone := make(chan struct{})
		go func() { d.windows.serve(d.t.Context(), far, nil, nil); close(gone) }()
		near.Close()
		time.Sleep(time.Second)
		select {
		case <-gone:
		default:
			t.Error("a window can't go")
		}
	})
}
