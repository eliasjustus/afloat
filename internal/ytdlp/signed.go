package ytdlp

import (
	"crypto"
	"crypto/rsa"
	_ "crypto/sha256"
	_ "crypto/sha512"
	"crypto/x509"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"strings"
	"time"
)

// releaseKey is the key that yt-dlp's releases are signed with, of the
// fingerprint AC0CBBE6 848D6A87 3464AF4E 57CF6593 3B5A7581.
//
//go:embed release-key.pem
var releaseKey []byte

func theKey() *rsa.PublicKey {
	block, _ := pem.Decode(releaseKey)
	key, err := x509.ParsePKCS1PublicKey(block.Bytes)
	if err != nil {
		panic(err) // it is ours
	}
	return key
}

var errSignature = errors.New("the release isn't signed by yt-dlp")

// signed makes sure that sig is key's signature of what, and says when it was
// made. It reads just the one form of OpenPGP (RFC 9580) that yt-dlp's
// releases have: one version 4 signature of a file by an RSA key.
func signed(key *rsa.PublicKey, what, sig []byte) (time.Time, error) {
	var none time.Time
	if len(sig) < 3 || sig[0] != 0x89 || int(binary.BigEndian.Uint16(sig[1:])) != len(sig)-3 {
		return none, errSignature
	}
	p := sig[3:]
	if len(p) < 6 || p[0] != 4 || p[1] != 0 || p[2] != 1 { // version 4, of a file's bytes, RSA
		return none, errSignature
	}
	by, ok := map[byte]crypto.Hash{8: crypto.SHA256, 10: crypto.SHA512}[p[3]]
	hashed := 6 + int(binary.BigEndian.Uint16(p[4:]))
	if !ok || len(p) < hashed+2 {
		return none, errSignature
	}
	rest := hashed + 2 + int(binary.BigEndian.Uint16(p[hashed:])) // over what isn't signed
	if len(p) < rest+4 {                                          // the hash's first two bytes, and a number's length in bits
		return none, errSignature
	}
	number := p[rest+4:]
	if len(number) != (int(binary.BigEndian.Uint16(p[rest+2:]))+7)/8 || len(number) > key.Size() {
		return none, errSignature
	}
	h := by.New()
	h.Write(what)
	h.Write(p[:hashed])
	h.Write(binary.BigEndian.AppendUint32([]byte{4, 0xff}, uint32(hashed)))
	full := make([]byte, key.Size())
	copy(full[len(full)-len(number):], number)
	if rsa.VerifyPKCS1v15(key, by, h.Sum(nil), full) != nil {
		return none, errSignature
	}
	for sub := p[6:hashed]; len(sub) > 0; {
		n := int(sub[0])
		if n == 0 || n >= 192 || n+1 > len(sub) {
			return none, errSignature
		}
		if sub[1]&0x7f == 2 && n == 5 {
			return time.Unix(int64(binary.BigEndian.Uint32(sub[2:])), 0), nil
		}
		sub = sub[n+1:]
	}
	return none, errSignature // it always says when
}

// sumOf is the SHA-256 of the file of that name in a list of sums.
func sumOf(sums []byte, name string) (string, bool) {
	for line := range strings.Lines(string(sums)) {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == 64 {
			if _, err := hex.DecodeString(f[0]); err == nil {
				return strings.ToLower(f[0]), true
			}
		}
	}
	return "", false
}
