package childproc

import (
	"os/exec"
	"sync"
)

// Group is a program with all that it starts. It is ended as a whole.
type Group struct {
	Cmd   *exec.Cmd // to be completed before Start
	held  bool
	Seen  bool  // it has a window
	First bool  // sound waits for it: Windows gives it its turn before other programs
	Most  int64 // bytes of memory it may take; 0: any

	mu   sync.Mutex
	over bool // its number may be another's by now
	own
}

// Of is the group of cmd, which runs at once when it is started.
func Of(cmd *exec.Cmd) *Group { return &Group{Cmd: cmd} }

// Kill ends all of it, without waiting. After Over it does nothing.
func (g *Group) Kill() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.over && g.Cmd.Process != nil {
		g.kill()
	}
}

// Over ends what the program left, once that has ended itself and before it is
// waited for: from here on its number may be another's.
func (g *Group) Over() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.over && g.Cmd.Process != nil {
		g.kill()
		g.let()
	}
	g.over = true
}
