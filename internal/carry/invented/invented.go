// Package invented signs programs for Windows as the tools for it do, with a
// certificate that nobody trusts: for tests and trials.
package invented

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
	"slices"
	"time"
)

var (
	isSigned  = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2}
	isProgram = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 2, 1, 4}
	isMoment  = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 16, 1, 4}
	hasKind   = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 3}
	hasSum    = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 4}
	hasMoment = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 3, 3, 1}
)

const (
	headAt  = 64
	SumAt   = headAt + 24 + 64
	EntryAt = headAt + 24 + 112 + 32
)

// Program is the beginning of one for Windows, with as many bytes behind it.
func Program(more int) []byte {
	b := make([]byte, 512+more)
	copy(b, "MZ")
	binary.LittleEndian.PutUint32(b[60:], headAt)
	copy(b[headAt:], "PE")
	binary.LittleEndian.PutUint16(b[headAt+24:], 0x20b)
	return b
}

// places are where a real program, too, has what a signature changes.
func places(b []byte) (sumAt, entryAt int) {
	head := int(binary.LittleEndian.Uint32(b[60:]))
	return head + SumAt - headAt, head + EntryAt - headAt
}

// Maker signs like the tools for it, each part changeable.
type Maker struct {
	Use, Dates   x509.ExtKeyUsage
	Hash         crypto.Hash
	When         time.Time
	Date, Second bool
	Name         string // of who signs
	By           string // who made the certificate, "" is its owner
	Change       func(program, moment *Made)
}

// Made is one signature before it is written down.
type Made struct {
	Of, Value []byte
}

func Right() Maker {
	return Maker{Use: x509.ExtKeyUsageCodeSigning, Dates: x509.ExtKeyUsageTimeStamping, Hash: crypto.SHA256, When: time.Now(), Date: true, Name: "Ana Invented"}
}

func Must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func Set(tag, class int, inside ...[]byte) []byte {
	return Must(asn1.Marshal(asn1.RawValue{Tag: tag, Class: class, IsCompound: true, Bytes: bytes.Join(inside, nil)}))
}

func seq(inside ...[]byte) []byte { return Set(asn1.TagSequence, 0, inside...) }

func Der(v any) []byte { return Must(asn1.Marshal(v)) }

func (m Maker) Sum(b ...[]byte) []byte {
	h := m.Hash.New()
	for _, b := range b {
		h.Write(b)
	}
	return h.Sum(nil)
}

func (m Maker) how() []byte {
	return seq(Der(map[crypto.Hash]asn1.ObjectIdentifier{
		crypto.SHA1:   {1, 3, 14, 3, 2, 26},
		crypto.SHA256: {2, 16, 840, 1, 101, 3, 4, 2, 1},
		crypto.SHA384: {2, 16, 840, 1, 101, 3, 4, 2, 2},
		crypto.SHA512: {2, 16, 840, 1, 101, 3, 4, 2, 3},
	}[m.Hash]))
}

// cms signs what, with one more attribute later.
func (m Maker) cms(name string, kind asn1.ObjectIdentifier, use x509.ExtKeyUsage, content []byte, edit func(*Made), later func(value []byte) []byte) []byte {
	var key crypto.Signer = Must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	if use == x509.ExtKeyUsageCodeSigning { // as the certificate it is for
		key = testKey
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{use}}
	by := c
	if m.By != "" {
		by = &x509.Certificate{Subject: pkix.Name{CommonName: m.By}}
	}
	cert := Must(x509.CreateCertificate(rand.Reader, c, by, key.Public(), key))
	var what asn1.RawValue
	Must(asn1.Unmarshal(content, &what))
	says := [][]byte{seq(Der(hasKind), Set(asn1.TagSet, 0, Der(kind))), seq(Der(hasSum), Set(asn1.TagSet, 0, Der(m.Sum(what.Bytes))))}
	value := Must(key.Sign(rand.Reader, m.Sum(Set(asn1.TagSet, 0, says...)), m.Hash))
	is := Made{Of: content, Value: value}
	if edit != nil {
		edit(&is)
	}
	issuer := Must(x509.ParseCertificate(cert)).RawIssuer
	parts := [][]byte{Der(1), seq(issuer, Der(7)), m.how(), Set(0, asn1.ClassContextSpecific, says...), seq(Der(asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 1})), Der(is.Value)}
	if later != nil {
		parts = append(parts, Set(1, asn1.ClassContextSpecific, later(is.Value)))
	}
	who := seq(parts...)
	if m.Second && use == x509.ExtKeyUsageCodeSigning {
		who = append(who, who...)
	}
	return seq(Der(isSigned), Set(0, asn1.ClassContextSpecific, seq(Der(1), Set(asn1.TagSet, 0, m.how()), seq(Der(kind), Set(0, asn1.ClassContextSpecific, is.Of)),
		Set(0, asn1.ClassContextSpecific, cert), Set(asn1.TagSet, 0, who))))
}

var testKey = Must(rsa.GenerateKey(rand.Reader, 2048))

// Sign puts a signature to b.
func (m Maker) Sign(b []byte) []byte {
	b = append(slices.Clone(b), make([]byte, (8-len(b)%8)%8)...)
	sumAt, entryAt := places(b)
	var program, moment func(*Made)
	if m.Change != nil {
		program, moment = func(p *Made) { m.Change(p, nil) }, func(d *Made) { m.Change(nil, d) }
	}
	var later func([]byte) []byte
	if m.Date {
		later = func(value []byte) []byte {
			info := seq(Der(1), Der(asn1.ObjectIdentifier{1, 2, 3}), seq(m.how(), Der(m.Sum(value))), Der(9), Must(asn1.MarshalWithParams(m.When.UTC(), "generalized")), Der(true))
			return seq(Der(hasMoment), Set(asn1.TagSet, 0, m.cms("Clock Invented", isMoment, m.Dates, Der(info), moment, nil)))
		}
	}
	raw := m.cms(m.Name, isProgram, m.Use, seq(seq(Der("what it is")), seq(m.how(), Der(m.Sum(b[:sumAt], b[sumAt+4:entryAt], b[entryAt+8:])))), program, later)
	copy(b[sumAt:], "\x01\x02\x03\x04")
	return Behind(b, raw)
}

// Behind puts raw behind b as its signature.
func Behind(b, raw []byte) []byte {
	long := uint32(len(raw) + 8)
	raw = append(slices.Clone(raw), make([]byte, (8-len(raw)%8)%8)...)
	b = slices.Clone(b)
	_, entryAt := places(b)
	binary.LittleEndian.PutUint32(b[entryAt:], uint32(len(b)))
	binary.LittleEndian.PutUint32(b[entryAt+4:], uint32(len(raw)+8))
	b = binary.LittleEndian.AppendUint32(b, long)
	return append(append(b, 0, 2, 2, 0), raw...)
}
