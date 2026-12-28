package player

import (
	"strconv"
	"syscall"
	"testing"
	"time"

	"afloat/library"
)

// With very many likes one more like, and a song that enters history, are
// told in no time: the player does nothing else meanwhile.
func TestWindowWithVeryManyLikes(t *testing.T) {
	const many = 20000
	used := func() time.Duration { // by the processor: the clock stands still in here, and others may be busy
		var r syscall.Rusage
		if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
			t.Fatal(err)
		}
		return time.Duration(r.Utime.Nano() + r.Stime.Nano())
	}
	at(t, func(d *desk) {
		var places []library.Place
		var likes []library.Like
		for i := range many {
			p := place(library.KeyOf(library.SoundCloud, strconv.Itoa(i+1)), "Song "+strconv.Itoa(i))
			p.Length = time.Duration(100+i%300) * time.Second
			places = append(places, p)
			likes = append(likes, library.Like{Key: p.Key, At: time.Now().Add(-time.Duration(i) * time.Hour)})
		}
		d.on(func() (string, error) {
			d.Library.Mirror(library.SoundCloud, 1, []library.Part{{Name: "likes", Likes: likes[:many-1]}}, places)
			return "", nil
		})
		v := d.window(nil, nil)
		last := places[many-1].Key
		was := used()
		v.ask(ask{Do: "like", Keys: []library.Key{last}, On: true})
		if took := used() - was; took > 700*time.Millisecond {
			t.Errorf("one more like took %v", took)
		}
		if len(v.likes) != many || !v.songs[last].Liked || !v.songs[places[0].Key].Liked {
			t.Errorf("%d likes; the new one %v", len(v.likes), v.songs[last].Liked)
		}
		v.ask(ask{Do: "like", Keys: []library.Key{last}})
		if v.songs[last].Liked {
			t.Error("it is still liked")
		}
	})
}
