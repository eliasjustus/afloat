package ytdlp

import (
	"os"
	"slices"
	"testing"
	"time"
)

// The real sums and their signature, of the release 2026.12.12, are taken, and
// nothing else is: any other byte in the sums, or in what counts of the signature.
func TestSigned(t *testing.T) {
	sums, _ := os.ReadFile("testdata/SHA2-256SUMS")
	sig, _ := os.ReadFile("testdata/SHA2-256SUMS.sig")
	key := theKey()
	at, err := signed(key, sums, sig)
	if err != nil || at.UTC() != time.Date(2026, 12, 13, 0, 15, 54, 0, time.UTC) {
		t.Fatalf("%v, %v", at, err)
	}
	for i := range sums {
		b := slices.Clone(sums)
		b[i] ^= 1
		if i%97 == 0 || i == len(sums)-1 {
			if _, err := signed(key, b, sig); err == nil {
				t.Fatalf("byte %d of the sums doesn't matter", i)
			}
		}
	}
	free := 0
	for i := range sig {
		b := slices.Clone(sig)
		b[i] ^= 1
		if _, err := signed(key, sums, b); err == nil {
			free++
		}
	}
	if free > 8+2+2 { // who signed, as it is said apart from what is signed, and the start of the hash
		t.Errorf("%d bytes of the signature don't matter", free)
	}
	for n := range sig {
		if _, err := signed(key, sums, sig[:n]); err == nil {
			t.Fatalf("%d bytes are enough", n)
		}
	}
	if _, err := signed(key, sums, append(slices.Clone(sig), sig...)); err == nil {
		t.Error("two signatures are taken for one")
	}
	if sum, ok := sumOf(sums, "yt-dlp"); !ok || sum != "64dc23fcd1838b1c085d20b4e60c63add7d8847f93348f58f28dc91ddf9a07cf" {
		t.Errorf("%q", sum)
	}
	if _, ok := sumOf(sums, "yt-dl"); ok {
		t.Error("part of a name is enough")
	}
}

func FuzzSigned(f *testing.F) {
	sums, _ := os.ReadFile("testdata/SHA2-256SUMS")
	sig, _ := os.ReadFile("testdata/SHA2-256SUMS.sig")
	f.Add(sig)
	key := theKey()
	f.Fuzz(func(t *testing.T, b []byte) { signed(key, append(sums, 'x'), b) })
}
