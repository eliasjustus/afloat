// Command afloat is the player without a window. One runs in the background;
// every call hands it one command and prints its answer.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"afloat/internal/alive"
	"afloat/internal/childproc"
	"afloat/internal/version"
	"afloat/player"
	"afloat/state"
)

// request is one command, and answer what came of it. Each is one line.
type request struct {
	Folder string   `json:"folder"`
	Words  []string `json:"words"`
	Screen []string `json:"screen,omitempty"` // where a browser can open
}

type answer struct {
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
}

// isRunning is how a start ends when there is a player already.
const isRunning = 3

func main() {
	alive.Always()
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, plain(err.Error()))
		if err == errRunning {
			os.Exit(isRunning)
		}
		os.Exit(1)
	}
}

func run(words []string) error {
	if len(words) > 0 && (words[0] == "version" || words[0] == "--version") { // before anything it could lack
		fmt.Println("Afloat " + version.String())
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dirs := state.DefaultDirs(home)
	place, err := meetingPlace()
	if err != nil {
		return err
	}
	switch {
	case len(words) == 0:
		words = []string{"status"}
	case words[0] == "run": // the player itself
		return serve(dirs, place)
	case words[0] == "help" || words[0] == "-h" || words[0] == "--help":
		fmt.Println(player.Help())
		return nil
	case !player.Known(words[0]):
		return errors.New("Unknown command: " + words[0] + "\n\n" + player.Help())
	}
	window := ""
	if words[0] == "window" {
		if window, err = besides("afloat-window"); err != nil {
			return errors.New("The window isn't installed beside Afloat.")
		}
	}
	conn, err := dial(place)
	if err == nil && window != "" {
		if front(conn) {
			return nil
		}
		conn.Close()
		conn, err = dial(place) // the player may have ended meanwhile
	}
	if err != nil {
		if words[0] == "quit" || words[0] == "status" {
			fmt.Println("Afloat isn't running.")
			return nil
		}
		if conn, err = start(dirs, place); err != nil {
			return err
		}
	}
	defer conn.Close()
	if window != "" { // it takes this process's place
		return childproc.Become(window, []string{place, dirs.WindowFile()})
	}
	opens := func() {
		closes := "The window is only for signing in and closes by itself, up to half a minute after you are in."
		if runtime.GOOS == "windows" {
			closes = "The window is only for signing in: close it when you are in."
		}
		fmt.Println("Your browser opens with SoundCloud's own page. " + closes + "\nYour saved passwords aren't there.")
	}
	folder, _ := os.Getwd()
	if err := json.NewEncoder(conn).Encode(request{folder, words, player.Screen(os.Environ())}); err != nil {
		return errors.New("Afloat doesn't answer.")
	}
	a, err := reply(conn, words[0], opens)
	if err != nil {
		return errors.New("Afloat ended before it answered.")
	}
	if a.Error != "" {
		return errors.New(a.Error)
	}
	fmt.Println(plain(a.Text))
	return nil
}

// reply is the player's answer. Where a sign-in isn't refused at once, a
// browser opens meanwhile, which opens tells.
func reply(from io.Reader, word string, opens func()) (a answer, err error) {
	came := make(chan struct{})
	go func() {
		err = json.NewDecoder(from).Decode(&a)
		close(came)
	}()
	if word == "signin" {
		select {
		case <-came:
		case <-time.After(time.Second):
			opens()
		}
	}
	<-came
	return a, err
}

// plain is text without what would steer the terminal: titles are others'.
func plain(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			return -1
		}
		return r
	}, text)
}

// front has a window that is open come to the listener. Where none does, for
// whatever reason, another one opens.
func front(conn net.Conn) bool {
	conn.SetDeadline(time.Now().Add(5 * time.Second)) // the player may hang
	token := os.Getenv("XDG_ACTIVATION_TOKEN")
	letFront()
	var a answer
	if json.NewEncoder(conn).Encode(request{Words: []string{"window", "front", token}, Screen: player.Screen(os.Environ())}) != nil ||
		json.NewDecoder(conn).Decode(&a) != nil || a.Error != "" {
		return false
	}
	if up := os.Getenv("AFLOAT_UP"); up != "" { // the starter waits for that file
		if err := os.WriteFile(up, nil, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "Whoever started the window can't be told that it is there.")
		}
	}
	return true
}

// besides is the program of that name in this one's folder.
func besides(name string) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return "", err
	}
	return exec.LookPath(filepath.Join(filepath.Dir(self), name))
}

// start starts the player in the background and connects to it.
func start(dirs state.Dirs, place string) (net.Conn, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	log, err := openLog(dirs)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	why := errors.New("Afloat couldn't start. Why is in " + dirs.LogFile())
	// The one before may be ending, and it doesn't cut off what can't be repeated.
	var ended chan error // the start under way
	for deadline := time.Now().Add(40 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if conn, err := dial(place); err == nil {
			return conn, nil
		}
		if ended == nil {
			cmd := exec.Command(self, "run")
			cmd.Dir = "/"
			cmd.Stdout, cmd.Stderr = log, log
			childproc.Apart(cmd)
			if err := cmd.Start(); err != nil {
				return nil, err
			}
			ended = make(chan error, 1)
			go func() { ended <- cmd.Wait() }()
		}
		select {
		case err := <-ended:
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != isRunning {
				return nil, why
			}
			// Another one is there: it is starting, and will answer, or it is
			// ending, and then this one is started again.
			ended = nil
			time.Sleep(200 * time.Millisecond)
		default:
		}
	}
	return nil, why
}

const logLimit = 1 << 20

func openLog(dirs state.Dirs) (*os.File, error) {
	if err := os.MkdirAll(dirs.State, 0o700); err != nil {
		return nil, err
	}
	mode := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Stat(dirs.LogFile()); err == nil && info.Size() > logLimit {
		if err := os.Rename(dirs.LogFile(), dirs.LogFile()+".old"); err != nil {
			return nil, err
		}
	}
	return os.OpenFile(dirs.LogFile(), mode, 0o600)
}

// line is a connection of which the first words were read already.
type line struct {
	net.Conn
	in io.Reader
}

func (l line) Read(b []byte) (int, error) { return l.in.Read(b) }

// answerOne takes one command from conn.
// "window" is no command for a listener: it keeps the line open.
func answerOne(ctx context.Context, conn net.Conn, do func(context.Context, request) (string, error), window func(context.Context, net.Conn)) {
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	leaving := context.AfterFunc(ctx, func() { conn.SetReadDeadline(time.Now()) }) // it has said nothing
	defer leaving()
	var r request
	in := json.NewDecoder(io.LimitReader(conn, 1<<20))
	if in.Decode(&r) != nil {
		return
	}
	if !leaving() {
		return
	}
	if len(r.Words) == 2 && r.Words[0] == "window" {
		if r.Words[1] != player.WindowLine {
			json.NewEncoder(conn).Encode(answer{Error: "The window and the player are of different versions. End Afloat and start it again."})
			return
		}
		conn.SetReadDeadline(time.Time{})
		window(ctx, line{conn, io.MultiReader(in.Buffered(), conn)})
		return
	}
	ctx, stop := context.WithCancel(ctx)
	if len(r.Words) == 0 || r.Words[0] != "signin" { // which takes as long as somebody needs
		var end func()
		ctx, end = context.WithTimeout(ctx, 5*time.Minute)
		defer end()
	}
	defer stop()
	conn.SetReadDeadline(time.Time{})
	go func() { // whoever asked has left
		conn.Read(make([]byte, 1))
		stop()
	}()
	var a answer
	text, err := do(ctx, r)
	if a.Text = text; err != nil {
		a.Error = err.Error()
	}
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	json.NewEncoder(conn).Encode(a)
}
