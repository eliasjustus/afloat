package signin

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"unsafe"

	"golang.org/x/sys/windows"
)

var testKey = bytes.Repeat([]byte("invented"), 4)

// keeps is the file in the folder that holds the key, sealed for this user.
func keeps() []byte {
	in, out := windows.DataBlob{Size: uint32(len(testKey)), Data: &testKey[0]}, windows.DataBlob{}
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		panic(err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	shut := append([]byte("DPAPI"), unsafe.Slice(out.Data, out.Size)...)
	raw, _ := json.Marshal(map[string]any{"os_crypt": map[string]any{"encrypted_key": shut}})
	return raw
}

// sealed is a value as Chromium writes it in a folder that isn't its usual one.
func sealed(host, value string) string {
	sum := sha256.Sum256([]byte(host))
	block, _ := aes.NewCipher(testKey)
	seal, _ := cipher.NewGCM(block)
	nonce := []byte("twelve bytes")
	return hex.EncodeToString(append([]byte("v10"), seal.Seal(nonce, nonce, append(sum[:], value...), nil)...))
}
