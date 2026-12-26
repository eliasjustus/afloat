package signin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAskIsGivenUp(t *testing.T) {
	b := pretend(t, "touch \"$P/Local State\"; echo $$ >$JAR/pid; echo \"$WAYLAND_DISPLAY $*\" >$JAR/said; while :; do sleep .02; done")
	b.Env = []string{"WAYLAND_DISPLAY=invented-7"}
	ctx, stop := context.WithCancel(t.Context())
	if _, err := b.Ask(ctx, there, func() { time.Sleep(50 * time.Millisecond); stop() }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	at := filepath.Dir(b.Folder)
	raw, _ := os.ReadFile(at + "/pid")
	var pid int
	fmt.Sscan(string(raw), &pid)
	if pid == 0 || syscall.Kill(pid, 0) == nil {
		t.Errorf("%d still runs", pid)
	}
	said, _ := os.ReadFile(at + "/said")
	if s := string(said); !strings.HasPrefix(s, "invented-7 ") || !strings.HasSuffix(s, " https://soundcloud.com/signin\n") || strings.Contains(s, "remote-debugging") {
		t.Errorf("%s", s)
	}
	if left, _ := os.ReadDir(b.Folder); len(left) != 0 {
		t.Errorf("left %v", left)
	}
	os.Mkdir(b.Folder+"/afloat-signin-old", 0o700)
	os.Mkdir(b.Folder+"/other", 0o700)
	b.Tidy()
	if left, _ := os.ReadDir(b.Folder); len(left) != 1 {
		t.Errorf("left %v", left)
	}
}
