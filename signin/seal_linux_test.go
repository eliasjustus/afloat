package signin

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
)

// keeps is the file in the folder that says how it is.
func keeps() []byte { return []byte("{}") }

// sealed is a value as Chromium writes it without a password store.
func sealed(host, value string) string {
	sum := sha256.Sum256([]byte(host))
	text := append(sum[:], value...)
	pad := aes.BlockSize - len(text)%aes.BlockSize
	text = append(text, bytes.Repeat([]byte{byte(pad)}, pad)...)
	key, _ := pbkdf2.Key(sha1.New, "peanuts", []byte("saltysalt"), 1, 16)
	block, _ := aes.NewCipher(key)
	cipher.NewCBCEncrypter(block, bytes.Repeat([]byte{' '}, 16)).CryptBlocks(text, text)
	return hex.EncodeToString(append([]byte("v10"), text...))
}
