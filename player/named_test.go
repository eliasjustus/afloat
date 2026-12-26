package player

import (
	"slices"
	"testing"
	"time"

	"afloat/library"
)

// What is typed: names of songs are searched, whatever is in them. Paths,
// addresses and what opens a private song stay here.
func TestNamed(t *testing.T) {
	for _, text := range []string{
		"QR/ST back in blue", "QR/ST / Drums N' Daisies", "One / Two / Three", "Me /You", "24/7", "24/12/99", "Night Set 12/05/2023", "Night Set 12.05.2023/live", "9/8 vs 7/8", "Loop in 4/4 and 3/4", "House/Techno/Trance mix", "S/M/L", "Mixtape Vol.1/2", "2.0/3.0", "Vol.2 / live",
		"Song w/o Drums", "QR/ST w/you", "Dr.Who?Yes", "Who?What?", "a.b?c", "K.L.M./N2", "St.Amber", "mr. x feat. y", "till.i.sm", "Free on soundcloud.com", "DJ X - soundcloud.com exclusive", "c: the song", "File:Under", "3:33", "mix 1:20/2",
		"s-bahn", "S-Bahn 24", "s-bahnstrecke", "QR/s-bahnhof", "s-tram 7", "me@you", "@artist song", "B$BP Stony/x", "$ilverboat$ x", "Me$ka / live", "...and harbours", "~ tilde ~", "日本/東京", "Ünal/ö/x", "'n' roll", "\"quoted song\"", "song (mp3)", "what? why?", "Track 5000x5000",
	} {
		if what, words := named(text); !words || what != text {
			t.Errorf("%s isn't searched: %q", text, what)
		}
	}
	for _, text := range []string{
		"/secret", "/home/someone/secret", " /home/someone/x", "play /home/someone/secret", "‘/secret’", "“/home/someone/secret song.wav”", "'/home/someone/My secret'", "'~/secret'", "~/secret", "~someone/secret", "./secret", "../secret", "(/home/x)", "path=/secret", "$HOME/secret", "${HOME}/x", ".config/secret", "file:secret", "file:/home/x", "see file:///home/x",
		"secret.wav", "Music/my secret/song.mp3", `C:\Users\someone`, "C:/secret", `(C:\Users\x)`, `\\nas\x`, "nas:/secret", "smb:/server/x",
		"https://example.com/x", "see https://soundcloud.com/a/b/s-abc", "http:soundcloud", "https//soundcloud.com/a/b/s-secret", "listen soundcloud.com/a/b/s-abc", "soundcloud .com/a/b/s-secret", "www.example.com", "example.com/x", "example.com./x", "(example.com/x)", "<example.com/x?token=abc>", "see:example.com/x", "example.com:8080/x", "example.com?token=abc", "example.com#x=y",
		"bücher.de/geheim", "my_host.example.com/x", "drive.google.com/file/d/secret", "soundcloud.app.goo.gl/abc", "192.168.1.2/share", "192.168.1.2:80/share", "localhost/secret", "localhost:8080/x", "nas:8080/x", "[fe80::1]:80/x", "user:pass@nas", "user:pass@nas/x", "someone@example.com", "mailto:someone@example.com",
		"someone/secret-song/s-AbCdEf12345", "secret-song/s-AbCdEf12345", "someone/secret-song/s-abcde", "secret-song/s-jXO2D", "s-AbCdEf12345", "a s-ABCDEFGHIJK b", "someone/secret-song?secret_token=s-AbCdEf12345", "secret_token=x", "someone/song?si=abcdef&utm_source=clipboard",
	} {
		if what, words := named(text); words {
			t.Errorf("%s would go out as %q", text, what)
		}
	}
}

// Nobody outside is asked for a song of one's own, so any name of it will do.
func TestOwnSongsWithOddNames(t *testing.T) {
	at(t, func(d *desk) {
		for i, title := range []string{"example.com/x", "s-AbCdEf12345", "Demo.wav remix.wav", "till.i.sm/x"} {
			p := place(library.KeyOf(library.SoundCloud, string(rune('1'+i))), title)
			d.has([]library.Place{p})
			d.on(func() (string, error) { d.Library.SetLiked(p.Key, true, time.Now()); return "", nil })
			if i != 2 { // that is a file by its name
				d.want(`▶ `, "play "+title)
				d.want(`Added: `, "add "+title)
				d.want(`Found\n.*1  `, "search "+title)
			}
			v := d.window(nil, nil)
			v.ask(ask{Do: "search", Text: title})
			if !slices.Equal(v.found.Keys, []library.Key{p.Key}) || v.found.Whole {
				t.Errorf("%s: %+v", title, v.found)
			}
		}
		if len(d.w.asked) != 0 {
			t.Errorf("asked %v", d.w.asked)
		}
	})
}
