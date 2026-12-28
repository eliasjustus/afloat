package engine

import (
	"context"
	"errors"
	"time"
)

// Commands says how the engine runs its helpers, the decoder (ffmpeg) and
// yt-dlp. Each runs in a process group of its own, which is stopped with the
// load or seek it belongs to.
type Commands struct {
	// Program returns the executable for name, as an absolute path, and the
	// arguments to put before the engine's own. It is asked at every start.
	// Nil: name is looked up on PATH.
	Program func(name string) (path string, args []string, err error)
	// YTDL is Program for yt-dlp, which may have to be fetched first: as long
	// as ctx lasts. by names it for the two below. Nil: Program.
	YTDL func(ctx context.Context) (path string, args []string, by string, err error)
	// Again is told why an opening failed that yt-dlp, or what Found.By names,
	// was asked for, and says whether it is worth one more under the context it
	// gives. Nil: it isn't.
	Again func(ctx context.Context, by string, failed error) (context.Context, bool)
	// Played is told, with its context, that an opening gave sound which one of
	// them found. Nil: not told.
	Played func(ctx context.Context, by string)
	// Dir is the working directory ("" for this process's).
	Dir string
	// Env returns the environment for one start (nil: this process's) and a
	// function (or nil) to run once that command and its group are gone. It
	// is asked at every start. Nil: this process's environment.
	Env func() (env []string, release func(), err error)
	// Started runs right after a command started, with its pid, which is also
	// its process group, and before the program runs: until it returns, the
	// command waits in a shell, so a group whose record is lost in a crash
	// has started nothing. The function it returns runs once that group has
	// been stopped and the command reaped. An error stops the command, and
	// the start fails with it. Nil: nothing is recorded.
	Started func(pid int) (done func(), err error)
	// Within gives the context for everything that is fetched for page: one
	// that ends with ctx, or as soon as page may be asked for no more. Nil: ctx.
	Within func(ctx context.Context, page string) context.Context
	// Lookup finds where the sound of a page is with the embedding program's
	// own code, before yt-dlp is asked. An error wrapping
	// ErrLookupNotUnderstood leaves this one lookup to yt-dlp; any other error
	// is the lookup's. Nil: yt-dlp looks every address up.
	Lookup func(ctx context.Context, w Want) (Found, error)
	// Loudness is a page's loudness (LUFS) where it was measured before, and
	// Measured is told a new one. Nil: every song plays as loud as it is.
	Loudness func(page string) (lufs float64, known bool)
	Measured func(page string, lufs float64)
	// Drops are a page's drops where they were looked for before in a sound
	// of that length (0: unknown), and Dropped is told new ones, also that
	// there are none. Nil: nobody wants to know.
	Drops   func(page string, long time.Duration) (found []Drop, known bool)
	Dropped func(page string, long time.Duration, found []Drop)

	audioWait, readWait time.Duration // in place of the constants, for a test that has them pass; 0: those
}

// Want is what a page is looked up for.
type Want struct {
	Page string
	// CutOff: the last address was refused in the middle, and so was a fresh
	// one. Another way to the sound, if there is one, comes first.
	CutOff bool
	// Early: nobody asked for the song yet. What is learnt of it changes
	// nothing, and the same question may come again.
	Early bool
}

// Found is where the sound of a page is, and what fetching it takes. What of
// that isn't safe to send is left out.
type Found struct {
	URL     string // https
	Plain   bool   // or http
	HLS     bool
	Length  time.Duration // 0: unknown
	Headers map[string]string
	Cookies string // "name=value; Domain=d; Path=p; Secure; Expires=n; ..." for each
	Quiet   bool   // it was found, but wants to be asked less
	// By names what found it, also with an error, for Again and Played. "":
	// neither is told.
	By string
	// Relay, in place of an address, lends one on this computer (http) that
	// gives any part of the song's file while ctx lasts, and says what went
	// wrong there, if anything did. It is asked at every start, and only the
	// decoder learns the address.
	Relay func(ctx context.Context) (address string, failed func() error, err error)
}

// ErrLookupNotUnderstood, wrapped by a Commands.Lookup error,
// leaves that one lookup to yt-dlp.
var ErrLookupNotUnderstood = errors.New("lookup answer not understood")

// SetCommands sets how helper programs run, for every start from now on.
func SetCommands(c Commands) { ownCommands.Store(&c) }

// WaitCommands waits up to d for every helper process to be reaped, and for
// every fetch feeding a decoder to end, after their loads ended, and returns
// how many still run.
func WaitCommands(d time.Duration) int {
	left := func() int64 { return ownRunning.Load() + ownFetching.Load() }
	for deadline := time.Now().Add(d); left() > 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	return int(left())
}
