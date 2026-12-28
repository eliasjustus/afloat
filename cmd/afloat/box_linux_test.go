package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"afloat/internal/patient"
	"afloat/mpris"
	"afloat/player"
)

// The whole program with real files and the real sound service, in a box
// with no sound card, no network and a home of its own.
func TestAfloatInABox(t *testing.T) {
	if os.Getenv("AFLOAT_BOX") == "" {
		for _, tool := range []string{"bwrap", "dbus-run-session", "pipewire", "wireplumber", "pw-record", "ffmpeg"} {
			if _, err := exec.LookPath(tool); err != nil {
				t.Skipf("no %s here", tool)
			}
		}
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		// The box's own bus. It can't ask AppArmor: the system is read-only there.
		conf := filepath.Join(t.TempDir(), "bus.conf")
		os.WriteFile(conf, []byte(`<busconfig><type>session</type><listen>unix:dir=/tmp/run</listen><auth>EXTERNAL</auth><apparmor mode="disabled"/>
<policy context="default"><allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow own="*"/></policy></busconfig>`), 0o600)
		out, err := exec.Command("bwrap", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/run", "--tmpfs", "/tmp",
			"--dir", "/tmp/home", "--perms", "0700", "--dir", "/tmp/run", "--ro-bind", self, "/tmp/afloat.test", "--ro-bind", conf, "/tmp/bus.conf",
			"--unshare-net", "--unshare-pid", "--die-with-parent", "--clearenv",
			"--setenv", "PATH", "/usr/bin:/bin", "--setenv", "HOME", "/tmp/home", "--setenv", "XDG_RUNTIME_DIR", "/tmp/run",
			"--setenv", "AFLOAT_BOX", "1", "--chdir", "/tmp",
			"dbus-run-session", "--config-file=/tmp/bus.conf", "--", "/tmp/afloat.test", "-test.run=^TestAfloatInABox$", "-test.v").CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		t.Logf("%s", out)
		return
	}
	if cards, _ := filepath.Glob("/dev/snd/*"); len(cards) != 0 {
		t.Fatalf("sound cards in the box: %v", cards)
	}

	songs := "/tmp/home/songs"
	os.MkdirAll(songs+"/more", 0o700)
	for i, name := range []string{"1 one.flac", "2 two.mp3", "10 ten.ogg", "more/eleven.m4a"} {
		title := []string{"One", "T\x1b]0;x\awo", "Ten", ""}[i]
		if out, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "sine=frequency="+strconv.Itoa(300+100*i)+":duration=60",
			"-metadata", "title="+title, "-metadata", "artist=Someone", songs+"/"+name).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	os.WriteFile(songs+"/notes.txt", []byte("no song"), 0o600)
	os.WriteFile(songs+"/5 broken.mp3", []byte("no song either"), 0o600)

	conf := "/tmp/home/.config/pipewire/pipewire.conf.d"
	os.MkdirAll(conf, 0o700)
	os.WriteFile(conf+"/sink.conf", []byte(`context.objects = [ { factory = adapter args = { factory.name = support.null-audio-sink node.name = box
 media.class = Audio/Sink object.linger = true audio.position = [ FL FR ] } } ]
`), 0o600)
	run := func(name string, args ...string) (*exec.Cmd, io.Reader) {
		c := exec.Command(name, args...)
		out, _ := c.StdoutPipe()
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		return c, out
	}
	service, _ := run("pipewire")
	await(t, "the sound service", func() bool { _, err := os.Stat("/tmp/run/pipewire-0"); return err == nil })
	run("wireplumber")
	await(t, "its output", func() bool { return exec.Command("pw-cli", "info", "box").Run() == nil })
	_, recorded := run("pw-record", "--raw", "--target", "box", "-P", "{ stream.capture.sink=true }", "--rate", "44100", "--channels", "1", "--format", "s16", "-")
	var heard atomic.Int64 // samples that aren't silence
	go func() {
		buf := make([]byte, 2)
		for {
			if _, err := io.ReadFull(recorded, buf); err != nil {
				return
			}
			if v := int16(buf[0]) | int16(buf[1])<<8; v > 20 || v < -20 {
				heard.Add(1)
			}
		}
	}()

	ask := func(words ...string) (string, bool) {
		c := exec.Command("/tmp/afloat.test", words...)
		c.Env = append(os.Environ(), "AFLOAT_IS_PROGRAM=1")
		c.Dir = "/tmp/home"
		out, err := c.CombinedOutput()
		return string(out), err == nil
	}
	want := func(pattern string, words ...string) string {
		t.Helper()
		out, ok := ask(words...)
		if !ok || !regexp.MustCompile(pattern).MatchString(out) {
			log, _ := os.ReadFile("/tmp/home/.local/state/afloat/afloat.log")
			t.Fatalf("afloat %q answered (%v):\n%s\nwant %s\nlog:\n%s", words, ok, out, pattern, log)
		}
		return out
	}
	at := func() int { // seconds into the song
		t.Helper()
		m := regexp.MustCompile(`(\d+):(\d\d) / `).FindStringSubmatch(want(`/`, "status"))
		min, _ := strconv.Atoi(m[1])
		sec, _ := strconv.Atoi(m[2])
		return 60*min + sec
	}
	playerPID := func() int { // its process
		var pids []string
		for range 40 { // a helper that it starts goes by its name for a moment
			out, _ := exec.Command("pgrep", "-f", "^/tmp/afloat.test run$").Output()
			if pids = strings.Fields(string(out)); len(pids) == 1 {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if len(pids) != 1 {
			t.Fatalf("%d players run", len(pids))
		}
		pid, _ := strconv.Atoi(pids[0])
		return pid
	}
	helpers := func() bool { return exec.Command("pgrep", "-x", "ffmpeg").Run() == nil }

	want("isn't running", "status")
	if out, ok := ask("dance"); ok || !strings.Contains(out, "Unknown command") {
		t.Fatalf("%s", out)
	}

	if out, ok := ask("window"); ok || !strings.Contains(out, "isn't installed") {
		t.Fatalf("a window that isn't there: %s", out)
	}
	want("isn't running", "status")

	// A session bus that takes calls and never answers holds nothing up.
	bus := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	mute, err := net.Listen("unix", "/tmp/run/mute")
	if err != nil {
		t.Fatal(err)
	}
	os.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/tmp/run/mute")
	hangs := time.AfterFunc(20*time.Second, func() { panic("a mute session bus holds the player up") })
	os.WriteFile("/tmp/afloat-window", []byte("#!/bin/sh\necho \"a window for $1, remembered in $2\"\n"), 0o700)
	want("^a window for /tmp/run/afloat/socket, remembered in /tmp/home/\\.local/state/afloat/window.json\n$", "window")
	want("empty", "queue")

	// One that is open on this screen comes instead of another.
	comes, err := net.Dial("unix", "/tmp/run/afloat/socket")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(comes, "{\"Words\":[\"window\",%q]}\n{\"do\":\"here\",\"screen\":[\"DISPLAY=:7\"]}\n", player.WindowLine)
	token := make(chan string, 1)
	go func() {
		for in := json.NewDecoder(comes); ; {
			var m struct{ Front *struct{ Token string } }
			if in.Decode(&m) != nil {
				return
			}
			if m.Front != nil {
				token <- m.Front.Token
				fmt.Fprintln(comes, `{"do":"front"}`)
			}
		}
	}()
	os.Setenv("DISPLAY", ":7")
	os.Setenv("XDG_ACTIVATION_TOKEN", "its token")
	os.Setenv("AFLOAT_UP", "/tmp/up")
	await(t, "the window to come", func() bool { out, ok := ask("window"); return ok && strings.TrimSpace(out) == "" })
	if got := <-token; got != "its token" {
		t.Fatalf("it came with %q", got)
	}
	if _, err := os.Stat("/tmp/up"); err != nil {
		t.Fatal("the starter isn't told that the window is there")
	}
	os.Setenv("DISPLAY", ":8")
	want("^a window for ", "window")
	comes.Close()
	os.Setenv("DISPLAY", ":7")
	await(t, "another window", func() bool { out, _ := ask("window"); return strings.HasPrefix(out, "a window for ") })
	for _, name := range []string{"DISPLAY", "XDG_ACTIVATION_TOKEN", "AFLOAT_UP"} {
		os.Unsetenv(name)
	}
	want("ended", "quit")
	hangs.Stop()
	mute.Close()
	os.Setenv("DBUS_SESSION_BUS_ADDRESS", bus)

	// Ten callers at once start one player, also one that takes its time: a
	// yt-dlp that has to be unpacked first.
	os.MkdirAll("/tmp/bin", 0o700)
	if out, err := exec.Command("python3", "-c", `import zipfile
f = open("/tmp/bin/yt-dlp", "wb"); f.write(b"#!/usr/bin/env python3\n")
z = zipfile.ZipFile(f, "w"); z.writestr("__main__.py", "".join(f"def f{i}(x): return x + {i}\n" for i in range(40000))); z.close()`).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	os.Chmod("/tmp/bin/yt-dlp", 0o700)
	os.Setenv("PATH", "/tmp/bin:"+os.Getenv("PATH"))
	var callers sync.WaitGroup
	for range 10 {
		callers.Go(func() {
			if out, ok := ask("queue"); !ok || !strings.Contains(out, "empty") {
				t.Errorf("%s", out)
			}
		})
	}
	callers.Wait()
	playerPID()

	// A folder may take a second, and what isn't read by then goes by its file's
	// name. Where others kept the computer busy for half of that, it is asked again.
	whole := regexp.MustCompile(`(?s)1  One – Someone  1:00  · file.*2  T \]0;x wo – Someone.*3  Ten – .*4  eleven – Someone`)
	for range 10 {
		before := patient.Waited()
		if out, ok := ask("search", "./songs"); !ok || whole.MatchString(out) || patient.Waited()-before < time.Second/2 {
			break
		}
	}
	out := want(whole.String(), "search", "./songs")
	if strings.ContainsAny(out, "\x1b\a") || strings.Contains(out, "broken") {
		t.Fatalf("%q", out)
	}
	want(`▶ One(?s).*song 1 of 4  · file`, "play", "songs/")
	await(t, "sound", func() bool { return heard.Load() > 44100 })
	windowInABox(t)
	want(`❚❚ One`, "pause")
	time.Sleep(500 * time.Millisecond)
	silent := heard.Load()
	time.Sleep(500 * time.Millisecond)
	if heard.Load() != silent {
		t.Fatal("paused and still heard")
	}
	want(`0:57`, "seek", "57")

	// The keyboard's media key, over the session bus.
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	keys := conn.Object(mpris.Name, "/org/mpris/MediaPlayer2")
	shows := func(name, value string) bool {
		v, err := keys.GetProperty("org.mpris.MediaPlayer2.Player." + name)
		return err == nil && strings.Contains(v.String(), value)
	}
	pos, err := keys.GetProperty("org.mpris.MediaPlayer2.Player.Position")
	if err != nil || pos.Value() != (57*time.Second).Microseconds() {
		t.Fatalf("position after seek: %v, %v", pos, err)
	}
	if !shows("PlaybackStatus", "Paused") || !shows("Metadata", `"One"`) {
		t.Fatal("the desktop isn't shown what plays")
	}
	if err := keys.Call("org.mpris.MediaPlayer2.Player.PlayPause", 0).Err; err != nil {
		t.Fatal(err)
	}
	await(t, "the key to be heard", func() bool { return shows("PlaybackStatus", "Playing") })
	want(`▶`, "status")
	await(t, "the next song", func() bool {
		out, _ := ask("status")
		return strings.Contains(out, "wo – Someone") && strings.Contains(out, "▶")
	})
	want(`Liked: `, "like")
	want(`(?s)Likes.*wo – Someone.*♥`, "likes")
	want(`▶ Ten`, "next")
	want(`Liked: Ten`, "like")
	want(`▶ eleven`, "next")
	want(`▶ Ten`, "play", "someone", "TEN") // from the library, without the network
	want(`song 5 of 8`, "status")           // the four before it, and the other files after it

	// Killed, it leaves nothing running, and goes on from about there.
	want(`▶`, "play", "songs/2 two.mp3")
	want(`0:4`, "seek", "40")
	await(t, "the place to be saved", func() bool {
		raw, _ := os.ReadFile("/tmp/home/.local/state/afloat/queue.json")
		m := regexp.MustCompile(`"offset_ms": ?(\d+)`).FindSubmatch(raw)
		if m == nil {
			return false
		}
		n, _ := strconv.Atoi(string(m[1]))
		return n >= 40000
	})
	syscall.Kill(playerPID(), syscall.SIGKILL)
	await(t, "its helpers to end", func() bool { return !helpers() })
	want("isn't running", "status")
	want(`❚❚ T(?s).*0:4`, "pause")
	want(`▶ T`, "play")
	if s := at(); s < 40 || s > 55 {
		t.Fatalf("goes on at %d", s)
	}

	// Without a network it says so, and what plays plays on.
	why, whyNot := "can't be reached", "isn't one of"
	if outsideOnly { // until the listener adds one
		why, whyNot = "no other source is added", "No source that opens addresses is there"
	}
	if out, ok := ask("search", "blue", "song"); ok || !strings.Contains(out, why) {
		t.Fatalf("%s", out)
	}
	if out, ok := ask("play", "https://example.invalid/x"); ok || !strings.Contains(out, whyNot) {
		t.Fatalf("%s", out)
	}
	want(`▶`, "status")

	// Ended in order, everything is there again.
	want(`Volume 40`, "volume", "40")
	want(`has ended`, "quit")
	want(`isn't running`, "status")
	if helpers() {
		t.Fatal("a helper still runs")
	}
	want(`Volume 40`, "volume")
	want(`(?s)Likes.*wo – Someone`, "likes")

	// Someone who says nothing keeps nobody waiting: ended and started again.
	silent2, err := net.Dial("unix", "/tmp/run/afloat/socket")
	if err != nil {
		t.Fatal(err)
	}
	defer silent2.Close()
	want(`has ended`, "quit")
	want(`▶`, "play")

	// The sound service goes for good: it stops at its place and says why.
	was := at()
	service.Process.Kill()
	service.Wait()
	await(t, "the loss to be told", func() bool { out, _ := ask("status"); return strings.Contains(out, "There is no sound output") })
	if s := at(); s < was || s > was+15 {
		t.Fatalf("was at %d, stands at %d", was, s)
	}
	syscall.Kill(playerPID(), syscall.SIGTERM)
	await(t, "the end", func() bool { out, _ := ask("status"); return strings.Contains(out, "isn't running") })
	for _, name := range []string{"queue.json", "library.json", "settings.json", "afloat.log"} {
		if info, err := os.Stat("/tmp/home/.local/state/afloat/" + name); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v", name, info, err)
		}
	}
	log, _ := os.ReadFile("/tmp/home/.local/state/afloat/afloat.log")
	fmt.Printf("%s", log)

	// A close is a request on the window's own line, never just a disconnect.
	window := func(background bool) (net.Conn, *json.Decoder) {
		t.Helper()
		conn, err := net.Dial("unix", "/tmp/run/afloat/socket")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprintf(conn, "{\"Words\":[\"window\",%q]}\n", player.WindowLine)
		in := json.NewDecoder(conn)
		for {
			var m struct{ Now *struct{ Background bool } }
			if err := in.Decode(&m); err != nil {
				t.Fatal(err)
			}
			if m.Now != nil {
				if m.Now.Background != background {
					t.Fatalf("keep playing after close: got %t", m.Now.Background)
				}
				return conn, in
			}
		}
	}
	response := func(in *json.Decoder, key string) {
		t.Helper()
		for {
			var m map[string]json.RawMessage
			if err := in.Decode(&m); err != nil {
				t.Fatalf("waiting for %s: %v", key, err)
			}
			if string(m[key]) == "true" {
				return
			}
		}
	}
	want("Volume 40", "volume")
	a, first := window(false)
	b, second := window(false)
	fmt.Fprintln(a, `{"do":"close"}`)
	response(first, "ended")
	want("Volume 40", "volume")
	fmt.Fprintln(b, `{"do":"close"}`)
	response(second, "ended")
	want("isn't running", "status")

	want("Volume 40", "volume")
	w, in := window(false)
	fmt.Fprintln(w, `{"do":"background","on":true}
{"do":"close"}`)
	response(in, "hide")
	want("Volume 40", "volume")
	fmt.Fprintln(w, `{"do":"quit"}`)
	response(in, "ended")
	want("isn't running", "status")
	want("Volume 40", "volume")
	w, in = window(true)
	fmt.Fprintln(w, `{"do":"background","on":false}
{"do":"close"}`)
	response(in, "ended")
	want("isn't running", "status")
}

// A window's line to the real player: what it is told, what it asks for, and
// that one of another version is refused.
func windowInABox(t *testing.T) {
	t.Helper()
	open := func(version string) (net.Conn, *json.Decoder) {
		conn, err := net.Dial("unix", "/tmp/run/afloat/socket")
		if err != nil {
			t.Fatal(err)
		}
		conn.SetDeadline(time.Now().Add(20 * time.Second))
		// The first wish comes right behind, in the same piece.
		fmt.Fprintf(conn, "{\"Words\":[\"window\",%q]}\n{\"do\":\"levels\",\"on\":true}\n", version)
		return conn, json.NewDecoder(conn)
	}
	old, in := open("0")
	var refused answer
	var said json.RawMessage
	if err := in.Decode(&said); err != nil || json.Unmarshal(said, &refused) != nil || !strings.Contains(refused.Error, "different versions") || !strings.HasPrefix(string(said), `{"error":`) { // as the window reads it
		t.Fatalf("another version: %s, %v", said, err)
	}
	old.Close()
	conn, in := open(player.WindowLine)
	defer conn.Close()
	titles, cover, loud := map[string]string{}, "-", 0.0
	var keys []string
	for asked := false; cover == "-" || loud == 0; {
		var m struct {
			Songs  []struct{ Key, Title string }
			Queue  *struct{ Keys []string }
			Cover  *struct{ Path string }
			Levels [][3]float64
		}
		if err := in.Decode(&m); err != nil {
			t.Fatalf("%v; songs %v, cover %q, level %v", err, titles, cover, loud)
		}
		for _, s := range m.Songs {
			titles[s.Key] = s.Title
		}
		if m.Queue != nil {
			keys = m.Queue.Keys
		}
		if len(keys) == 4 && !asked {
			asked = true
			json.NewEncoder(conn).Encode(map[string]any{"do": "cover", "keys": keys[:1]})
		}
		if m.Cover != nil {
			cover = m.Cover.Path
		}
		for _, l := range m.Levels {
			loud = max(loud, l[0], l[1], l[2])
		}
	}
	if titles[keys[0]] != "One" || cover != "" { // these songs have none
		t.Fatalf("songs %v, cover %q", titles, cover)
	}
}
