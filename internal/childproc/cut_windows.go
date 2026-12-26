package childproc

import "os"

// Cut says that a program crashed before it came to its end: Windows gives
// it a code of its own then, from 0xC0000000 on.
func Cut(p *os.ProcessState) bool { return uint32(p.ExitCode()) >= 0xC0000000 }

// Illegal says that it asked for what this processor can't do.
func Illegal(p *os.ProcessState) bool { return uint32(p.ExitCode()) == 0xC000001D }
