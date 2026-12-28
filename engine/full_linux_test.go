package engine

import (
	"context"
	"os"
	"strings"
	"syscall"
	"testing"
)

// A helper that finds no room on the disk says so, and names nothing else.
func TestFullDiskIsSaid(t *testing.T) {
	full := &os.PathError{Op: "mkdir", Path: "/home/CANARY", Err: syscall.ENOSPC}
	for _, c := range []Commands{
		{Env: func() ([]string, func(), error) { return nil, nil, full }},
		{Started: func(int) (func(), error) { return nil, full }},
	} {
		_, err := startHelper(context.WithValue(context.Background(), commandsKey{}, &c), "/bin/true", nil, nil, nil, nil, "")
		if err == nil || !strings.Contains(err.Error(), "no space left on device") || strings.Contains(err.Error(), "CANARY") {
			t.Errorf("%v", err)
		}
	}
}
