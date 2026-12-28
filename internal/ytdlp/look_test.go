package ytdlp

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// What is wrong is told in yt-dlp's words where the player goes by them, and
// nothing else of what it wrote.
func TestWhyItFailed(t *testing.T) {
	for said, want := range map[string]string{
		"ERROR: [youtube] abc: Video unavailable. This video has been removed by the uploader":                                                         ": video unavailable: this video has been removed",
		"ERROR: [youtube] abc: Private video. Sign in if you've been granted access to this video":                                                     ": private video",
		"ERROR: [youtube] abc: Sign in to confirm your age. This video may be inappropriate for some users.":                                           ": sign in to confirm your age",
		"ERROR: [youtube] abc: Sign in to confirm you’re not a bot. Use --cookies":                                                                     ": HTTP error 429: not a bot",
		"ERROR: [youtube] abc: Video unavailable. This content isn't available, try again later. The current session has been rate-limited by YouTube": ": HTTP error 429: video unavailable: try again",
		"ERROR: unable to download video data: HTTP Error 403: Forbidden":                                                                              ": HTTP error 403",
		"[PYI-7:ERROR] Could not create temporary directory!":                                                                                          ": could not create temporary directory",
		"OSError: [Errno 28] No space left on device: '/home/someone/abc'":                                                                             ": no space left on device",
		"ERROR: https://example.org/?key=invented":                                                                                                     "",
	} {
		if got := failure(errors.New("it ended"), said).Error(); got != "yt-dlp: it failed"+want || strings.Contains(got, "abc") {
			t.Errorf("%q is told as %q", said, got)
		}
	}
	// A newer one would do no better on a full disk.
	if err := failure(&os.PathError{Op: "mkdir", Path: "/abc", Err: syscall.ENOSPC}, ""); !strings.Contains(err.Error(), "no space left on device") && runtime.GOOS != "windows" || maybeOurs(failure(errors.New("it ended"), "No space left on device")) {
		t.Errorf("%v", err)
	}
}
