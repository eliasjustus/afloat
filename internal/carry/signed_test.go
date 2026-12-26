package carry

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	_ "crypto/sha1"
	_ "crypto/sha512"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/binary"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const (
	headAt  = 64
	sumAt   = headAt + 24 + 64
	entryAt = headAt + 24 + 112 + 32
)

// program is the beginning of one for Windows, with as many bytes behind it.
func program(more int) []byte {
	b := make([]byte, 512+more)
	copy(b, "MZ")
	binary.LittleEndian.PutUint32(b[60:], headAt)
	copy(b[headAt:], "PE")
	binary.LittleEndian.PutUint16(b[headAt+24:], 0x20b)
	return b
}

// maker signs like the tools for it, each part changeable.
type maker struct {
	use, dates   x509.ExtKeyUsage
	hash         crypto.Hash
	when         time.Time
	date, second bool
	change       func(program, moment *made)
}

// made is one signature before it is written down.
type made struct {
	of, value []byte
	by        []byte // who else is named as the one who signed
}

func right() maker {
	return maker{use: x509.ExtKeyUsageCodeSigning, dates: x509.ExtKeyUsageTimeStamping, hash: crypto.SHA256, when: time.Now(), date: true}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func set(tag, class int, inside ...[]byte) []byte {
	return must(asn1.Marshal(asn1.RawValue{Tag: tag, Class: class, IsCompound: true, Bytes: bytes.Join(inside, nil)}))
}

func seq(inside ...[]byte) []byte { return set(asn1.TagSequence, 0, inside...) }

func der(v any) []byte { return must(asn1.Marshal(v)) }

func (m maker) sum(b ...[]byte) []byte {
	h := m.hash.New()
	for _, b := range b {
		h.Write(b)
	}
	return h.Sum(nil)
}

func (m maker) how() []byte {
	for _, s := range sums {
		if s.hash == m.hash {
			return seq(der(s.is))
		}
	}
	return seq(der(asn1.ObjectIdentifier{1, 3, 14, 3, 2, 26})) // SHA-1
}

// cms signs what, with one more attribute later.
func (m maker) cms(name string, kind asn1.ObjectIdentifier, use x509.ExtKeyUsage, content []byte, edit func(*made), later func(value []byte) []byte) []byte {
	var key crypto.Signer = must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	if use == x509.ExtKeyUsageCodeSigning { // as the certificate it is for
		key = testKey
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{use}}
	cert := must(x509.CreateCertificate(rand.Reader, c, c, key.Public(), key))
	var what asn1.RawValue
	must(asn1.Unmarshal(content, &what))
	says := [][]byte{seq(der(hasKind), set(asn1.TagSet, 0, der(kind))), seq(der(hasSum), set(asn1.TagSet, 0, der(m.sum(what.Bytes))))}
	value := must(key.Sign(rand.Reader, m.sum(set(asn1.TagSet, 0, says...)), m.hash))
	is := made{of: content, value: value}
	if edit != nil {
		edit(&is)
	}
	issuer := must(x509.ParseCertificate(cert)).RawIssuer
	by := [][]byte{der(1), seq(issuer, der(7)), m.how(), set(0, asn1.ClassContextSpecific, says...), seq(der(asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 1})), der(is.value)}
	if later != nil {
		by = append(by, set(1, asn1.ClassContextSpecific, later(is.value)))
	}
	who := seq(by...)
	if m.second && use == x509.ExtKeyUsageCodeSigning {
		who = append(who, who...)
	}
	return seq(der(isSigned), set(0, asn1.ClassContextSpecific, seq(der(1), set(asn1.TagSet, 0, m.how()), seq(der(kind), set(0, asn1.ClassContextSpecific, is.of)),
		set(0, asn1.ClassContextSpecific, cert), set(asn1.TagSet, 0, who))))
}

var testKey = must(rsa.GenerateKey(rand.Reader, 2048))

// sign puts a signature to b.
func (m maker) sign(b []byte) []byte {
	b = append(slices.Clone(b), make([]byte, (8-len(b)%8)%8)...)
	var program, moment func(*made)
	if m.change != nil {
		program, moment = func(p *made) { m.change(p, nil) }, func(d *made) { m.change(nil, d) }
	}
	var later func([]byte) []byte
	if m.date {
		later = func(value []byte) []byte {
			info := seq(der(1), der(asn1.ObjectIdentifier{1, 2, 3}), seq(m.how(), der(m.sum(value))), der(9), must(asn1.MarshalWithParams(m.when.UTC(), "generalized")), der(true))
			return seq(der(hasMoment), set(asn1.TagSet, 0, m.cms("Clock Invented", isMoment, m.dates, der(info), moment, nil)))
		}
	}
	raw := m.cms("Ana Invented", isProgram, m.use, seq(seq(der("what it is")), seq(m.how(), der(m.sum(b[:sumAt], b[sumAt+4:entryAt], b[entryAt+8:])))), program, later)
	copy(b[sumAt:], "\x01\x02\x03\x04")
	return behind(b, raw)
}

// behind puts raw behind b as its signature.
func behind(b, raw []byte) []byte {
	long := uint32(len(raw) + 8)
	raw = append(slices.Clone(raw), make([]byte, (8-len(raw)%8)%8)...)
	b = slices.Clone(b)
	binary.LittleEndian.PutUint32(b[entryAt:], uint32(len(b)))
	binary.LittleEndian.PutUint32(b[entryAt+4:], uint32(len(raw)+8))
	b = binary.LittleEndian.AppendUint32(b, long)
	return append(append(b, 0, 2, 2, 0), raw...)
}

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
	words := der("words that nobody signed")
	put := func(p part, inside []byte) []byte {
		var v asn1.RawValue
		must(asn1.Unmarshal(raw[p.at:], &v))
		return set(v.Tag, v.Class, inside)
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
	with := func(change func(m *maker)) maker { m := right(); change(&m); return m }
	at := filepath.Join(t.TempDir(), "Afloat-1.2.exe")
	for more := range 8 { // however much has to be filled up
		out := bytes.NewBuffer(program(more))
		if err := Append(out, bytes.NewReader(archive(t))); err != nil {
			t.Fatal(err)
		}
		packed := out.Bytes()
		signed := right().sign(packed)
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
		other, table := change(packed, 600), int(binary.LittleEndian.Uint32(signed[entryAt:]))
		for what, b := range map[string][]byte{
			"not signed":              packed,
			"another file, signed":    right().sign(other),
			"changed after signing":   change(signed, 600),
			"changed before":          change(signed, 300),
			"no date":                 with(func(m *maker) { m.date = false }).sign(packed),
			"not to sign programs":    with(func(m *maker) { m.use = x509.ExtKeyUsageServerAuth }).sign(packed),
			"cut off":                 signed[:len(signed)-8],
			"more behind it":          append(slices.Clone(signed), 0, 0, 0, 0, 0, 0, 0, 0),
			"only its beginning":      signed[:100],
			"nothing":                 nil,
			"a signature of nonsense": change(signed, table+8),
			"of another kind":         change(signed, table+6),
			"a broken signature": with(func(m *maker) {
				m.change = func(p, _ *made) {
					if p != nil {
						p.value[9] ^= 1
					}
				}
			}).sign(packed),
			"a signature of zeros": with(func(m *maker) {
				m.change = func(p, _ *made) {
					if p != nil {
						clear(p.value)
					}
				}
			}).sign(packed),
			"a broken date": with(func(m *maker) {
				m.change = func(_, d *made) {
					if d != nil {
						d.value[9] ^= 1
					}
				}
			}).sign(packed),
			"dated by just anybody": with(func(m *maker) { m.dates = x509.ExtKeyUsageServerAuth }).sign(packed),
			"dated too late":        with(func(m *maker) { m.when = m.when.Add(2 * time.Hour) }).sign(packed),
			"dated too early":       with(func(m *maker) { m.when = m.when.Add(-2 * time.Hour) }).sign(packed),
			"signed twice in one":   with(func(m *maker) { m.second = true }).sign(packed),
			"summed up the old way": with(func(m *maker) { m.hash = crypto.SHA1 }).sign(packed),
			"text behind it":        behind(signed[:table], append(slices.Clone(signed[table+8:]), "words that nobody signed"...)),
			"zeros behind it":       behind(signed[:table], append(slices.Clone(signed[table+8:]), make([]byte, 64)...)),
			"not at a multiple of 8": func() []byte {
				b := append(slices.Clone(packed), make([]byte, (8-len(packed)%8)%8+1)...)
				return behind(b[:len(b):len(b)], signed[table+8:])
			}(),
			"shorter than it says": func() []byte { b := slices.Clone(signed); b[table+1]++; return b }(),
		} {
			if c, err := Signer(packed, b); err == nil {
				t.Errorf("%d more, %s: taken as signed by %s", more, what, c.Subject)
			}
		}
		for _, hash := range []crypto.Hash{crypto.SHA384, crypto.SHA512} {
			if _, err := Signer(packed, with(func(m *maker) { m.hash = hash }).sign(packed)); err != nil {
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
			if _, err := Signer(packed, behind(signed[:table], raw)); err == nil {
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
			return right().sum(b[:sumAt], b[sumAt+4:entryAt], b[entryAt+8:])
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
