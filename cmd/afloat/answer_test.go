package main

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

// Signing in takes as long as somebody needs; anything else has an end.
func TestHowLongACommandTakes(t *testing.T) {
	for word, want := range map[string]answer{"signin": {Text: "in"}, "search": {Error: context.DeadlineExceeded.Error()}} {
		synctest.Test(t, func(t *testing.T) {
			here, there := net.Pipe()
			go answerOne(t.Context(), there, func(ctx context.Context, _ request) (string, error) {
				select {
				case <-time.After(20 * time.Minute):
					return "in", nil
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}, nil)
			if err := json.NewEncoder(here).Encode(request{Words: []string{word}}); err != nil {
				t.Fatal(err)
			}
			var a answer
			if err := json.NewDecoder(here).Decode(&a); err != nil || a != want {
				t.Errorf("%s: %+v %v", word, a, err)
			}
			here.Close()
			synctest.Wait()
		})
	}
}

// The client announces the browser only when sign-in takes a while.
func TestSignInMessage(t *testing.T) {
	for _, c := range []struct {
		word     string
		after    time.Duration
		reply    answer
		announce bool
	}{
		{"signin", 0, answer{Error: "Sign out first."}, false},
		{"signin", 0, answer{Text: "done"}, false},
		{"signin", 3 * time.Minute, answer{Text: "done"}, true},
		{"search", 3 * time.Minute, answer{Text: "done"}, false},
	} {
		synctest.Test(t, func(t *testing.T) {
			here, there := net.Pipe()
			go func() {
				time.Sleep(c.after)
				json.NewEncoder(there).Encode(c.reply)
			}()
			announced := false
			a, err := reply(here, c.word, func() { announced = true })
			if a != c.reply || err != nil || announced != c.announce {
				t.Errorf("%+v: %+v %v, announced %v", c, a, err, announced)
			}
		})
	}
}
