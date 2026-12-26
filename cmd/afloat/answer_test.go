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
	for word, want := range map[string]string{"signin": "in", "search": context.DeadlineExceeded.Error()} {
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
			if err := json.NewDecoder(here).Decode(&a); err != nil || a.Text+a.Error != want {
				t.Errorf("%s: %+v %v", word, a, err)
			}
			here.Close()
			synctest.Wait()
		})
	}
}

// That a browser opens is said only where one does.
func TestARefusedSignInOpensNothing(t *testing.T) {
	for _, c := range []struct {
		word  string
		after time.Duration
		opens bool
	}{{"signin", 0, false}, {"signin", 3 * time.Minute, true}, {"search", 3 * time.Minute, false}} {
		synctest.Test(t, func(t *testing.T) {
			here, there := net.Pipe()
			go func() {
				time.Sleep(c.after)
				json.NewEncoder(there).Encode(answer{Text: "done"})
			}()
			opened := false
			a, err := reply(here, c.word, func() { opened = true })
			if a.Text != "done" || err != nil || opened != c.opens {
				t.Errorf("%+v: %+v %v, opened %v", c, a, err, opened)
			}
		})
	}
}
