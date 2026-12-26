package main

import (
	"os"
	"testing"
	"time"
)

func await(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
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
