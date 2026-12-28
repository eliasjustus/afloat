package carry

import (
	"bytes"
	"crypto"
	"crypto/x509"
	"encoding/asn1"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"afloat/internal/carry/invented"
)

// part is one with others in it: where it lies, and the parts around it.
type part struct{ at, inside, end, around int }

// parts finds them all in one thing that asn1 wrote down.
func parts(raw []byte) (all []part) {
	var look func(from, to, around int)
	look = func(from, to, around int) {
		for from < to {
			var v asn1.RawValue
			if _, err := asn1.Unmarshal(raw[from:to], &v); err != nil {
				return
			}
			end := from + len(v.FullBytes)
			if v.IsCompound {
				all = append(all, part{from, end - len(v.Bytes), end, around})
				look(end-len(v.Bytes), end, len(all)-1)
			}
			from = end
			if around < 0 {
				return
			}
		}
	}
	look(0, len(raw), -1)
	return all
}

// certs are those in a signature and in its date, one behind the other.
func certs(raw []byte) (all []byte) {
	for _, p := range parts(raw) {
		if c, err := x509.ParseCertificate(raw[p.at:p.end]); err == nil {
			all = append(all, c.Raw...)
		}
	}
	return all
}

// stuffed puts words at the end of one part and makes all around it longer.
func stuffed(raw []byte, i int) (_ []byte, where []byte) {
	all := parts(raw)
	p := all[i]
	words := invented.Der("words that nobody signed")
	put := func(p part, inside []byte) []byte {
		var v asn1.RawValue
		invented.Must(asn1.Unmarshal(raw[p.at:], &v))
		return invented.Set(v.Tag, v.Class, inside)
	}
	is := put(p, slices.Concat(raw[p.inside:p.end], words))
	for p.around >= 0 {
		out := all[p.around]
		is = put(out, slices.Concat(raw[out.inside:p.at], is, raw[p.end:out.end]))
		p = out
	}
	return is, raw[all[i].at:all[i].inside]
}

func TestSignedForWindows(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TMP", os.Getenv("TMPDIR"))
	with := func(change func(m *invented.Maker)) invented.Maker { m := invented.Right(); change(&m); return m }
	at := filepath.Join(t.TempDir(), "Afloat-1.2.exe")
	for more := range 8 { // however much has to be filled up
		out := bytes.NewBuffer(invented.Program(more))
		if err := Append(out, bytes.NewReader(archive(t))); err != nil {
			t.Fatal(err)
		}
		packed := out.Bytes()
		signed := invented.Right().Sign(packed)
		for what, b := range map[string][]byte{"as packed": packed, "signed": signed} {
			os.WriteFile(at, b, 0o755)
			from, _, gone, err := Unpack(at)
			if err != nil || !from.Runs("1.2") {
				t.Fatalf("%d more, %s: %v", more, what, err)
			}
			gone()
		}
		if c, err := Signer(packed, signed); err != nil || c.Subject.CommonName != "Ana Invented" {
			t.Fatalf("%d more: %v", more, err)
		}

		change := func(b []byte, at int) []byte { b = slices.Clone(b); b[at] ^= 1; return b }
		other, table := change(packed, 600), int(binary.LittleEndian.Uint32(signed[invented.EntryAt:]))
		for what, b := range map[string][]byte{
			"not signed":              packed,
			"another file, signed":    invented.Right().Sign(other),
			"changed after signing":   change(signed, 600),
			"changed before":          change(signed, 300),
			"no date":                 with(func(m *invented.Maker) { m.Date = false }).Sign(packed),
			"not to sign programs":    with(func(m *invented.Maker) { m.Use = x509.ExtKeyUsageServerAuth }).Sign(packed),
			"cut off":                 signed[:len(signed)-8],
			"more behind it":          append(slices.Clone(signed), 0, 0, 0, 0, 0, 0, 0, 0),
			"only its beginning":      signed[:100],
			"nothing":                 nil,
			"a signature of nonsense": change(signed, table+8),
			"of another kind":         change(signed, table+6),
			"a broken signature": with(func(m *invented.Maker) {
				m.Change = func(p, _ *invented.Made) {
					if p != nil {
						p.Value[9] ^= 1
					}
				}
			}).Sign(packed),
			"a signature of zeros": with(func(m *invented.Maker) {
				m.Change = func(p, _ *invented.Made) {
					if p != nil {
						clear(p.Value)
					}
				}
			}).Sign(packed),
			"a broken date": with(func(m *invented.Maker) {
				m.Change = func(_, d *invented.Made) {
					if d != nil {
						d.Value[9] ^= 1
					}
				}
			}).Sign(packed),
			"dated by just anybody": with(func(m *invented.Maker) { m.Dates = x509.ExtKeyUsageServerAuth }).Sign(packed),
			"dated too late":        with(func(m *invented.Maker) { m.When = m.When.Add(2 * time.Hour) }).Sign(packed),
			"dated too early":       with(func(m *invented.Maker) { m.When = m.When.Add(-2 * time.Hour) }).Sign(packed),
			"signed twice in one":   with(func(m *invented.Maker) { m.Second = true }).Sign(packed),
			"summed up the old way": with(func(m *invented.Maker) { m.Hash = crypto.SHA1 }).Sign(packed),
			"text behind it":        invented.Behind(signed[:table], append(slices.Clone(signed[table+8:]), "words that nobody signed"...)),
			"zeros behind it":       invented.Behind(signed[:table], append(slices.Clone(signed[table+8:]), make([]byte, 64)...)),
			"not at a multiple of 8": func() []byte {
				b := append(slices.Clone(packed), make([]byte, (8-len(packed)%8)%8+1)...)
				return invented.Behind(b[:len(b):len(b)], signed[table+8:])
			}(),
			"shorter than it says": func() []byte { b := slices.Clone(signed); b[table+1]++; return b }(),
		} {
			if c, err := Signer(packed, b); err == nil {
				t.Errorf("%d more, %s: taken as signed by %s", more, what, c.Subject)
			}
		}
		for _, hash := range []crypto.Hash{crypto.SHA384, crypto.SHA512} {
			if _, err := Signer(packed, with(func(m *invented.Maker) { m.Hash = hash }).Sign(packed)); err != nil {
				t.Errorf("%d more, by %v: %v", more, hash, err)
			}
		}
		// Words at the end of any part of it that nobody signed. What is
		// in the certificates their issuers signed, for Windows to look at.
		for i, p := range parts(signed[table+8:]) {
			if bytes.Contains(certs(signed[table+8:]), signed[table+8:][p.at:p.end]) {
				continue
			}
			raw, where := stuffed(signed[table+8:], i)
			if _, err := Signer(packed, invented.Behind(signed[:table], raw)); err == nil {
				t.Errorf("%d more: words at the end of part %d (%x) are taken", more, i, where)
			}
		}
		// One file's signature put to another one, as it is and with the sum in it changed.
		mixed := slices.Clone(signed)
		copy(mixed[600:], other[600:601])
		if _, err := Signer(other, mixed); err == nil {
			t.Errorf("%d more: a signature for another file is taken", more)
		}
		sumOf := func(b []byte) []byte {
			b = append(slices.Clone(b), make([]byte, (8-len(b)%8)%8)...)
			return invented.Right().Sum(b[:invented.SumAt], b[invented.SumAt+4:invented.EntryAt], b[invented.EntryAt+8:])
		}
		faked := bytes.Replace(mixed, sumOf(packed), sumOf(other), 1)
		if _, err := Signer(other, faked); err == nil || bytes.Equal(faked, mixed) {
			t.Errorf("%d more: a signature with another sum put into it is taken", more)
		}
	}
	if left, _ := os.ReadDir(os.Getenv("TMPDIR")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}
