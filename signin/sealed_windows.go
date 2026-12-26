package signin

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// unsealed is what a cookie holds. In a folder that isn't its usual one
// Chromium on Windows encrypts with a key that lies in the same folder, for
// this user's programs to open.
func unsealed(profile string, body []byte) ([]byte, error) {
	raw, err := small(filepath.Join(profile, "Local State"))
	if raw == nil || err != nil {
		return nil, errTable
	}
	var state struct {
		Crypt struct {
			Key []byte `json:"encrypted_key"`
		} `json:"os_crypt"`
	}
	if json.Unmarshal(raw, &state) != nil {
		return nil, errTable // it may be writing just now
	}
	shut, ok := bytes.CutPrefix(state.Crypt.Key, []byte("DPAPI"))
	if !ok || len(shut) == 0 {
		return nil, ErrHidden
	}
	in, out := windows.DataBlob{Size: uint32(len(shut)), Data: &shut[0]}, windows.DataBlob{}
	if windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out) != nil {
		return nil, ErrHidden
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	block, err := aes.NewCipher(unsafe.Slice(out.Data, out.Size))
	if err != nil {
		return nil, ErrHidden
	}
	seal, err := cipher.NewGCM(block)
	if err != nil || len(body) < seal.NonceSize() {
		return nil, ErrHidden
	}
	text, err := seal.Open(nil, body[:seal.NonceSize()], body[seal.NonceSize():], nil)
	if err != nil {
		return nil, ErrHidden
	}
	return text, nil
}
