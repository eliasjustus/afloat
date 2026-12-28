package main

import (
	"os"
	"testing"
	"time"

	"afloat/internal/patient"
)

func await(t *testing.T, what string, ok func() bool) {
	t.Helper()
	waitFor(t, what, 20*time.Second, 50*time.Millisecond, ok)
}

func waitFor(t *testing.T, what string, most, every time.Duration, ok func() bool) {
	t.Helper()
	for over := patient.For(most); !ok(); time.Sleep(every) {
		if over() {
			t.Fatalf("waited in vain for %s", what)
		}
	}
}

// self is this test's program.
func self(t interface{ Fatal(...any) }) string {
	at, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return at
}
