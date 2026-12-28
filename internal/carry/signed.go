package carry

import (
	"bytes"
	"crypto"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"io"
	"math/big"
	"reflect"
	"slices"
	"time"
)

// places are where a program for Windows has what a signature changes: its
// sum, the entry that says where the signature is, and the signature itself,
// which ends the file.
type places struct{ sum, entry, table int64 }

// signature finds that of a program. Without one table is where it would be.
func signature(file io.ReaderAt, size int64) (at places, ok bool) {
	number := func(at int64) int64 {
		b := make([]byte, 4)
		if _, err := file.ReadAt(b, at); err != nil {
			return -1
		}
		return int64(binary.LittleEndian.Uint32(b))
	}
	if number(0)&0xffff != 'M'|'Z'<<8 {
		return at, false
	}
	head := number(60)
	if head < 0 || number(head) != 'P'|'E'<<8 || number(head+24)&0xffff != 0x20b { // of 64 bits, as all of ours
		return at, false
	}
	at = places{head + 24 + 64, head + 24 + 112 + 4*8, size}
	from, long := number(at.entry), number(at.entry+4)
	if from <= at.entry || long <= 8 || from+long != size {
		return at, false
	}
	at.table = from
	return at, true
}

var (
	isSigned   = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2}
	isProgram  = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 2, 1, 4} // the sum of a program for Windows
	isMoment   = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 16, 1, 4}
	hasKind    = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 3}
	hasSum     = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 4}
	hasMoment  = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 311, 3, 3, 1}
	unreadable = errors.New("its signature can't be read")
	broken     = errors.New("its signature is broken")
)

// sums are the ways to sum up that are in use, with what each is called in
// signatures of the two kinds of keys.
var sums = []struct {
	is         asn1.ObjectIdentifier
	hash       crypto.Hash
	rsa, ecdsa x509.SignatureAlgorithm
}{
	{asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}, crypto.SHA256, x509.SHA256WithRSA, x509.ECDSAWithSHA256},
	{asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 2}, crypto.SHA384, x509.SHA384WithRSA, x509.ECDSAWithSHA384},
	{asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 3}, crypto.SHA512, x509.SHA512WithRSA, x509.ECDSAWithSHA512},
}

// sum is what a signature says of something else: how it was summed up, and
// what came out.
type sum struct {
	How pkix.AlgorithmIdentifier
	Is  []byte
}

// plain tells whether these ways go without further words, as all in use here do.
func plain(ways ...pkix.AlgorithmIdentifier) bool {
	return !slices.ContainsFunc(ways, func(w pkix.AlgorithmIdentifier) bool {
		return len(w.Parameters.FullBytes) != 0 && !bytes.Equal(w.Parameters.FullBytes, asn1.NullBytes)
	})
}

func (s sum) of(parts ...[]byte) bool {
	for _, by := range sums {
		if by.is.Equal(s.How.Algorithm) && plain(s.How) {
			h := by.hash.New()
			for _, part := range parts {
				h.Write(part)
			}
			return bytes.Equal(h.Sum(nil), s.Is)
		}
	}
	return false
}

type attribute struct {
	Is     asn1.ObjectIdentifier
	Values asn1.RawValue
}

// whole reads all of raw, or fails. What asn1 passes over without a word, more
// at the end of a part, is missing when it is written down again.
func whole(raw []byte, to any, how string) bool {
	if _, err := asn1.UnmarshalWithParams(raw, to, how); err != nil {
		return false
	}
	again, err := asn1.MarshalWithParams(reflect.ValueOf(to).Elem().Interface(), how)
	return err == nil && bytes.Equal(again, raw)
}

// attributes reads those of a signature, each of which has one value.
func attributes(raw asn1.RawValue) (all map[string][]byte, ok bool) {
	var list []attribute
	if len(raw.FullBytes) == 0 {
		return nil, true
	}
	if !whole(asSet(raw), &list, "set") {
		return nil, false
	}
	all = map[string][]byte{}
	for _, a := range list {
		all[a.Is.String()] = a.Values.Bytes
	}
	return all, len(all) == len(list)
}

func asSet(raw asn1.RawValue) []byte {
	b := slices.Clone(raw.FullBytes)
	b[0] = asn1.TagSet | 0x20
	return b
}

// signed is something of a kind with one signature that holds: who made it,
// what it is of, the signature, and what was put to that later.
type signed struct {
	by        *x509.Certificate
	of, value []byte
	later     map[string][]byte
}

// open reads what raw has of that kind, signed by one who may do so (CMS, RFC 5652).
func open(raw []byte, kind asn1.ObjectIdentifier, use x509.ExtKeyUsage) (*signed, error) {
	var outer struct {
		Is   asn1.ObjectIdentifier
		Data struct {
			Version int
			Sums    []pkix.AlgorithmIdentifier `asn1:"set"`
			What    struct {
				Is asn1.ObjectIdentifier
				In asn1.RawValue `asn1:"explicit,tag:0"`
			}
			Certs asn1.RawValue `asn1:"optional,tag:0"`
			Lists asn1.RawValue `asn1:"optional,tag:1"`
			By    []struct {
				Version int
				Who     struct {
					Issuer asn1.RawValue
					Number *big.Int
				}
				Sum   pkix.AlgorithmIdentifier
				Says  asn1.RawValue `asn1:"tag:0"`
				How   pkix.AlgorithmIdentifier
				Value []byte
				Later asn1.RawValue `asn1:"optional,tag:1"`
			} `asn1:"set"`
		} `asn1:"explicit,tag:0"`
	}
	var what asn1.RawValue
	if !whole(raw, &outer, "") || !outer.Is.Equal(isSigned) || !outer.Data.What.Is.Equal(kind) || !whole(outer.Data.What.In.Bytes, &what, "") || len(outer.Data.By) != 1 || len(outer.Data.Lists.FullBytes) != 0 {
		return nil, unreadable
	}
	by := outer.Data.By[0]
	says, ok := attributes(by.Says)
	later, ok2 := attributes(by.Later)
	certs, err := x509.ParseCertificates(outer.Data.Certs.Bytes)
	if !ok || !ok2 || err != nil || !plain(append(outer.Data.Sums, by.Sum, by.How)...) {
		return nil, unreadable
	}
	i := slices.IndexFunc(certs, func(c *x509.Certificate) bool {
		return bytes.Equal(c.RawIssuer, by.Who.Issuer.FullBytes) && c.SerialNumber.Cmp(by.Who.Number) == 0
	})
	if i < 0 || !slices.Contains(certs[i].ExtKeyUsage, use) {
		return nil, errors.New("who signed it may not sign that")
	}
	var is asn1.ObjectIdentifier
	in := sum{How: by.Sum}
	if !whole(says[hasKind.String()], &is, "") || !is.Equal(kind) || !whole(says[hasSum.String()], &in.Is, "") || !in.of(what.Bytes) {
		return nil, broken
	}
	for _, s := range sums {
		if s.is.Equal(by.Sum.Algorithm) {
			how := s.rsa
			if certs[i].PublicKeyAlgorithm == x509.ECDSA {
				how = s.ecdsa
			}
			if certs[i].CheckSignature(how, asSet(by.Says), by.Value) == nil {
				return &signed{certs[i], what.Bytes, by.Value, later}, nil
			}
		}
	}
	return nil, broken
}

// Signer looks whether file is packed with nothing but a signature for
// Windows put to it, and that holds (Signed). It gives who signed.
func Signer(packed, file []byte) (*x509.Certificate, error) {
	at, ok := signature(bytes.NewReader(file), int64(len(file)))
	if !ok {
		return nil, errUnsigned
	}
	bare := slices.Clone(file[:at.table])
	was, _ := signature(bytes.NewReader(packed), int64(len(packed)))
	if was != (places{at.sum, at.entry, int64(len(packed))}) || len(bare) < len(packed) || len(bare)%8 != 0 || !filling(bare[len(packed):]) {
		return nil, errors.New("it isn't the file that was packed")
	}
	copy(bare[at.sum:at.sum+4], packed[at.sum:])
	copy(bare[at.entry:at.entry+8], packed[at.entry:])
	if !bytes.Equal(bare[:len(packed)], packed) {
		return nil, errors.New("it isn't the file that was packed")
	}
	return Signed(file)
}

var errUnsigned = errors.New("it isn't signed")

// Program tells whether b is a program or a library for Windows, whatever it
// is called: what Windows wants to see signed.
func Program(b []byte) bool { return bytes.HasPrefix(b, []byte("MZ")) }

// Unsigned tells whether the program b has no signature at all, not even a
// broken one.
func Unsigned(b []byte) bool {
	at, ok := signature(bytes.NewReader(b), int64(len(b)))
	return !ok && at.entry != 0 && at.entry+8 <= int64(len(b)) && len(bytes.Trim(b[at.entry:at.entry+8], "\x00")) == 0
}

// Signed looks whether the program in file has one signature for Windows,
// which holds, is for this very file and was dated while its certificate held.
// It gives who signed. Whether Windows trusts them, and who dated it, is
// Windows' to say, and with it whether the certificates are as their issuers
// signed them.
func Signed(file []byte) (*x509.Certificate, error) {
	at, ok := signature(bytes.NewReader(file), int64(len(file)))
	if !ok {
		return nil, errUnsigned
	}
	bare := file[:at.table]

	// One signature, and nothing behind it.
	table := file[at.table:]
	var raw asn1.RawValue
	rest, err := asn1.Unmarshal(table[8:], &raw)
	long := int(binary.LittleEndian.Uint32(table))
	if err != nil || !bytes.Equal(table[4:8], []byte{0, 2, 2, 0}) || long > len(table) || long < 8+len(raw.FullBytes) || !filling(rest) {
		return nil, unreadable
	}
	own, err := open(raw.FullBytes, isProgram, x509.ExtKeyUsageCodeSigning)
	if err != nil {
		return nil, err
	}
	var what asn1.RawValue
	var of sum
	if rest, err := asn1.Unmarshal(own.of, &what); err != nil || !whole(rest, &of, "") {
		return nil, unreadable
	}
	if !of.of(bare[:at.sum], bare[at.sum+4:at.entry], bare[at.entry+8:]) {
		return nil, errors.New("its signature is for another file")
	}

	// Its date, by which it outlasts its certificate (RFC 3161).
	if len(own.later) != 1 || own.later[hasMoment.String()] == nil {
		return nil, errors.New("its signature has no date to it, or more than that: without one it would end with the certificate")
	}
	date, err := open(own.later[hasMoment.String()], isMoment, x509.ExtKeyUsageTimeStamping)
	if err != nil {
		return nil, errors.New("its date: " + err.Error())
	}
	var moment struct {
		Version int
		Rules   asn1.ObjectIdentifier
		Of      sum
		Number  *big.Int
		When    asn1.RawValue
	}
	if _, err := asn1.Unmarshal(date.of, &moment); err != nil {
		return nil, errors.New("its date can't be read")
	}
	when, err := time.Parse("20060102150405Z", string(moment.When.Bytes))
	if err != nil || !moment.Of.of(own.value) || when.Before(own.by.NotBefore) || when.After(own.by.NotAfter) {
		return nil, errors.New("its date is for another signature, or its certificate didn't hold then")
	}
	return own.by, nil
}

// filling tells whether b is only what fills a file up to a multiple of 8.
func filling(b []byte) bool { return len(b) < 8 && len(bytes.Trim(b, "\x00")) == 0 }
