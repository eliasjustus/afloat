package player

import (
	"context"
	"encoding/json"
	"net"
	"runtime"
	"testing"
	"time"

	"afloat/engine"
	"afloat/library"
)

// Afloat is opened once more: the window opened last on that screen comes, and
// nobody waits long for one that doesn't.
func TestTheOpenWindowComes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("there is one screen: TestSameScreen")
	}
	at(t, func(d *desk) {
		type one struct {
			asked  []string // with these tokens
			silent bool     // it hangs, but reads
			coming bool
			conn   net.Conn
		}
		var all []net.Conn
		open := func(screen ...string) *one {
			near, far := net.Pipe()
			o := &one{conn: near}
			all = append(all, near)
			go d.windows.serve(d.t.Context(), far, func(context.Context, []library.Place) (string, error) { return "", nil }, func(uint64, uint32) engine.PrintLevels { return engine.PrintLevels{} })
			say := json.NewEncoder(near)
			go func() {
				in := json.NewDecoder(near)
				for {
					var m message
					if in.Decode(&m) != nil {
						return
					}
					if m.Front != nil {
						o.asked = append(o.asked, m.Front.Token)
						if !o.silent && !o.coming {
							o.coming = true // and says so once, however often it was asked till then
							time.AfterFunc(300*time.Millisecond, func() {
								o.coming = false
								say.Encode(map[string]string{"do": "front"})
							})
						}
					}
				}
			}()
			say.Encode(ask{Do: "here", Screen: screen})
			time.Sleep(time.Second)
			return o
		}
		front := func(token string, want bool, most time.Duration, screen ...string) {
			t.Helper()
			begin := time.Now()
			if came := d.windows.front(d.t.Context(), screen, token); came != want {
				t.Errorf("%v, %s: came %v", screen, token, came)
			}
			if took := time.Since(begin); took > most {
				t.Errorf("%v, %s: after %v", screen, token, took)
			}
			time.Sleep(time.Second)
		}
		front("none is open", false, 0, "WAYLAND_DISPLAY=w-1")
		first := open("WAYLAND_DISPLAY=w-1", "DISPLAY=:0")
		front("a", true, 300*time.Millisecond, "WAYLAND_DISPLAY=w-1", "DISPLAY=:0")
		twice := make(chan bool)
		for range 2 { // a double click
			go func() { twice <- d.windows.front(d.t.Context(), []string{"DISPLAY=:0"}, "t") }()
		}
		if a, b := <-twice, <-twice; !a || !b {
			t.Errorf("called twice at once it came: %v, %v", a, b)
		}
		front("other", false, 0, "WAYLAND_DISPLAY=w-2", "DISPLAY=:0")
		front("b", true, 300*time.Millisecond, "DISPLAY=:0") // a program that knows only the second name
		front("far", false, 0, "DISPLAY=localhost:10.0")
		front("nowhere", false, 0)
		second := open("WAYLAND_DISPLAY=w-1")
		elsewhere := open("DISPLAY=:7")
		front("c", true, 300*time.Millisecond, "WAYLAND_DISPLAY=w-1")
		second.silent = true
		front("d", false, frontWait, "WAYLAND_DISPLAY=w-1")
		json.NewEncoder(second.conn).Encode(ask{Do: "front"}) // too late
		time.Sleep(time.Second)
		front("e", false, frontWait, "WAYLAND_DISPLAY=w-1") // and that isn't taken for an answer now
		second.conn.Close()
		time.Sleep(time.Second)
		front("f", true, 300*time.Millisecond, "WAYLAND_DISPLAY=w-1")
		for _, c := range []struct {
			o    *one
			want string
		}{{first, "a t t b f"}, {second, "c d e"}, {elsewhere, ""}} {
			got := ""
			for i, a := range c.o.asked {
				if i > 0 {
					got += " "
				}
				got += a
			}
			if got != c.want {
				t.Errorf("asked with %q, want %q", got, c.want)
			}
		}
		for _, conn := range all {
			conn.Close()
		}
	})
}
