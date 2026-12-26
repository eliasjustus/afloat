package main

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A player that stood still for long and goes on has the time that it needs to
// end as usual: it may be renewing the sign-in.
func TestItGoesOnLate(t *testing.T) {
	t.Parallel()
	p := here(t, "frozen")
	p.most = "1500ms" // it is given 4.5 s
	_, said := p.click()
	p.until("it says that none came", func() bool { return said() != "" })
	raw, _ := os.ReadFile(p.file("pid"))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	go func() {
		time.Sleep(3 * time.Second) // long after the first 1.5, and well before the end also on a busy computer
		syscall.Kill(pid, syscall.SIGCONT)
	}()
	if said, _, code := p.starts("before"); code != 0 {
		t.Errorf("%q, %d", said, code)
	}
	if raw, _ := os.ReadFile(p.file("renewed")); len(raw) == 0 {
		t.Error("it was cut off")
	}
	p.want("back", "1.0", "1.0")
}
