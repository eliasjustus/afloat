// Package writing reads text files as other programs write them: in UTF-8, in
// UTF-16 with its mark, or in the old way of Windows.
package writing

import (
	"bytes"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// Text is the text of a file that may not say how it is written.
func Text(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\xef\xbb\xbf")):
		b = b[3:]
	case bytes.HasPrefix(b, []byte("\xff\xfe")), bytes.HasPrefix(b, []byte("\xfe\xff")):
		high, low := 1, 0
		if b[0] == 0xfe {
			high, low = 0, 1
		}
		var out strings.Builder
		for b = b[2:]; len(b) > 1; b = b[2:] {
			r := rune(b[high])<<8 | rune(b[low])
			if utf16.IsSurrogate(r) && len(b) > 3 {
				if both := utf16.DecodeRune(r, rune(b[2+high])<<8|rune(b[2+low])); both != utf8.RuneError {
					r, b = both, b[2:]
				}
			}
			out.WriteRune(r)
		}
		return out.String()
	}
	if utf8.Valid(b) {
		return string(b)
	}
	old, _ := charmap.Windows1252.NewDecoder().Bytes(b) // it reads anything
	return string(old)
}
