package player

import (
	"testing"
	"testing/synctest"
)

// What was posted before the end is done, also in the same moment.
func TestLoopEndsWithNothingLeftUndone(t *testing.T) {
	for range 200 {
		synctest.Test(t, func(t *testing.T) {
			l, stop, done := NewLoop(), make(chan struct{}), 0
			l.Post(func() {
				close(stop)
				l.Post(func() { done++ })
			})
			l.Run(stop, func() bool { return false }, func() {}, func() {})
			if done != 1 {
				t.Fatal("left undone")
			}
		})
	}
}
