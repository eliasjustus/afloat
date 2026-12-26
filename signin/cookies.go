package signin

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The browser keeps its cookies in an SQLite file. Only what is needed of that
// format is read here: one table from its first page to its last. The file can
// be half written while it is read; then something doesn't fit, and it is read
// again.

const (
	cookiesLimit = 32 << 20
	rowLimit     = 64 << 10 // a cookie has 4 KB at most
)

var errTable = errors.New("the browser's cookies can't be read")

// ErrHidden is for cookies that are encrypted in a way that isn't known.
var ErrHidden = errors.New("this browser keeps its sign-ins in a way that can't be read")

// cookies gives the values of the named cookies of a site, as Chromium keeps
// them in a profile. One that isn't there is left out.
func cookies(profile, site string, names ...string) (map[string]string, error) {
	var raw []byte
	for _, at := range []string{"Default/Network/Cookies", "Default/Cookies"} {
		info, err := os.Stat(filepath.Join(profile, at))
		if err != nil {
			continue
		}
		if info.Size() > cookiesLimit {
			return nil, errTable
		}
		if raw, err = os.ReadFile(filepath.Join(profile, at)); err != nil {
			return nil, errTable
		}
		break
	}
	if raw == nil {
		return nil, nil
	}
	rows, err := table(raw, "cookies")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		host, name := string(r["host_key"]), string(r["name"])
		if strings.TrimPrefix(host, ".") != site {
			continue
		}
		for _, want := range names {
			if name != want {
				continue
			}
			v, err := open(profile, host, r["value"], r["encrypted_value"])
			if err != nil {
				return nil, err
			}
			if v != "" {
				out[name] = v
			}
		}
	}
	return out, nil
}

// open is the value of a cookie in that profile.
func open(profile, host string, value, sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return string(value), nil
	}
	body, ok := bytes.CutPrefix(sealed, []byte("v10"))
	if !ok {
		return "", ErrHidden
	}
	text, err := unsealed(profile, body)
	if err != nil {
		return "", err
	}
	// Newer ones put what the value belongs to before it.
	sum := sha256.Sum256([]byte(host))
	return string(bytes.TrimPrefix(text, sum[:])), nil
}

// foxCookies are those of a site as Firefox keeps them: open, and what is new
// in a file beside the first.
func foxCookies(profile, site string, names ...string) (map[string]string, error) {
	raw, err := small(filepath.Join(profile, "cookies.sqlite"))
	if raw == nil || err != nil {
		return nil, err
	}
	// Read after the first: what moved over meanwhile is still in it as well.
	log, err := small(filepath.Join(profile, "cookies.sqlite-wal"))
	if err != nil {
		return nil, err
	}
	rows, err := table(newest(raw, log), "moz_cookies")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		at, _ := url.PathUnescape(string(r["originAttributes"]))
		if _, page, parted := strings.Cut(at, "partitionKey="); parted && !strings.HasPrefix(page, "(https,"+site+")") { // given while it was part of another's page
			continue
		}
		if name := string(r["name"]); strings.TrimPrefix(string(r["host"]), ".") == site && slices.Contains(names, name) && len(r["value"]) > 0 {
			out[name] = string(r["value"])
		}
	}
	return out, nil
}

// small is what a file of the browser's holds, nothing if it isn't there.
func small(file string) ([]byte, error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, nil
	}
	if info.Size() > cookiesLimit {
		return nil, errTable
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, errTable
	}
	return raw, nil
}

// newest is the database with what its write-ahead log adds: pages, each with
// a sum over all that is before it, and at the end of every whole change the
// size the database has then. What comes after the last of those doesn't count.
func newest(raw, log []byte) []byte {
	const head, each = 32, 24
	if len(raw) < 100 || len(log) < head {
		return raw
	}
	var order binary.ByteOrder = binary.LittleEndian
	switch binary.BigEndian.Uint32(log) {
	case 0x377f0682:
	case 0x377f0683:
		order = binary.BigEndian
	default:
		return raw
	}
	page := int(binary.BigEndian.Uint32(log[8:]))
	if own := int(binary.BigEndian.Uint16(raw[16:])); page != own && !(own == 1 && page == 65536) || page < 512 || page&(page-1) != 0 {
		return raw
	}
	var a, b uint32
	sum := func(part []byte) {
		for ; len(part) >= 8; part = part[8:] {
			a += order.Uint32(part) + b
			b += order.Uint32(part[4:]) + a
		}
	}
	is := func(at []byte) bool { return a == binary.BigEndian.Uint32(at) && b == binary.BigEndian.Uint32(at[4:]) }
	if sum(log[:24]); !is(log[24:]) {
		return raw
	}
	whole, open := map[int][]byte{}, map[int][]byte{}
	size := 0
	for rest := log[head:]; len(rest) >= each+page; rest = rest[each+page:] {
		if !bytes.Equal(rest[8:16], log[16:24]) { // of the time before the log began anew
			break
		}
		sum(rest[:8])
		if sum(rest[each : each+page]); !is(rest[16:]) {
			break
		}
		open[int(binary.BigEndian.Uint32(rest))] = rest[each : each+page]
		if n := int(binary.BigEndian.Uint32(rest[4:])); n > 0 {
			maps.Copy(whole, open)
			clear(open)
			size = n
		}
	}
	if size == 0 || size > cookiesLimit/page {
		return raw
	}
	out := make([]byte, size*page)
	copy(out, raw)
	for n, p := range whole {
		if n >= 1 && n <= size {
			copy(out[(n-1)*page:], p)
		}
	}
	return out
}

// table reads all rows of an SQLite table, their texts and blobs by column.
func table(raw []byte, name string) ([]map[string][]byte, error) {
	d := &database{raw: raw}
	if len(raw) < 100 || string(raw[:16]) != "SQLite format 3\x00" {
		return nil, errTable
	}
	if d.page = int(binary.BigEndian.Uint16(raw[16:])); d.page == 1 {
		d.page = 65536
	}
	if d.page < 512 || d.page&(d.page-1) != 0 || len(raw)%d.page != 0 || binary.BigEndian.Uint32(raw[56:]) > 1 {
		return nil, errTable // texts other than UTF-8 aren't Chromium's
	}
	d.usable = d.page - int(raw[20])
	root, columns := 0, []string(nil)
	if err := d.walk(1, 0, func(values [][]byte) {
		if len(values) == 5 && string(values[0]) == "table" && string(values[1]) == name {
			root, columns = number(values[3]), columnsOf(string(values[4]))
		}
	}); err != nil {
		return nil, err
	}
	if root < 2 {
		return nil, errTable
	}
	var rows []map[string][]byte
	err := d.walk(root, 0, func(values [][]byte) {
		row := map[string][]byte{}
		for i, v := range values {
			if i < len(columns) {
				row[columns[i]] = v
			}
		}
		rows = append(rows, row)
	})
	return rows, err
}

// columnsOf are the names in CREATE TABLE x(name kind, …).
func columnsOf(create string) []string {
	_, inside, _ := strings.Cut(create, "(")
	var names []string
	depth, start := 0, 0
	for i, r := range inside + "," {
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case r == ',' && depth <= 0:
			if f := strings.Fields(inside[start:min(i, len(inside))]); len(f) > 0 {
				names = append(names, strings.Trim(f[0], "\"`[]"))
			}
			start = i + 1
		}
	}
	return names
}

func number(b []byte) (n int) {
	for _, c := range b {
		n = n<<8 | int(c)
	}
	return n
}

type database struct {
	raw          []byte
	page, usable int
	seen         int // pages, so that one that leads to itself ends
}

func (d *database) at(n int) ([]byte, error) {
	if d.seen++; n < 1 || n*d.page > len(d.raw) || d.seen > 2*len(d.raw)/d.page+8 {
		return nil, errTable
	}
	return d.raw[(n-1)*d.page : n*d.page], nil
}

// walk gives each row of the table whose tree begins at page n.
func (d *database) walk(n, depth int, row func([][]byte)) error {
	p, err := d.at(n)
	if err != nil || depth > 20 {
		return errTable
	}
	head := p
	if n == 1 {
		head = p[100:]
	}
	cells, inner := int(binary.BigEndian.Uint16(head[3:])), head[0] == 5
	if head[0] != 13 && !inner {
		return fmt.Errorf("%w: a page of kind %d", errTable, head[0])
	}
	list := head[8:]
	if inner {
		list = head[12:]
	}
	if 2*cells > len(list) {
		return errTable
	}
	for i := range cells {
		at := int(binary.BigEndian.Uint16(list[2*i:]))
		if at+5 > len(p) {
			return errTable
		}
		if inner {
			if err := d.walk(int(binary.BigEndian.Uint32(p[at:])), depth+1, row); err != nil {
				return err
			}
			continue
		}
		size, a := varint(p[at:])
		_, b := varint(p[min(at+a, len(p)):])
		if a == 0 || b == 0 || size > rowLimit {
			return errTable
		}
		body, err := d.payload(p, at+a+b, int(size))
		if err != nil {
			return err
		}
		values, err := fields(body)
		if err != nil {
			return err
		}
		row(values)
	}
	if inner {
		return d.walk(int(binary.BigEndian.Uint32(head[8:])), depth+1, row)
	}
	return nil
}

// payload is a row's bytes, with those that lie on other pages.
func (d *database) payload(p []byte, at, size int) ([]byte, error) {
	here := size
	if most := d.usable - 35; size > most {
		least := (d.usable-12)*32/255 - 23
		if here = least + (size-least)%(d.usable-4); here > most {
			here = least
		}
	}
	if at+here > len(p) || size > here && at+here+4 > len(p) {
		return nil, errTable
	}
	out := append(make([]byte, 0, size), p[at:at+here]...)
	if size == here {
		return out, nil
	}
	for next := int(binary.BigEndian.Uint32(p[at+here:])); len(out) < size; {
		more, err := d.at(next)
		if err != nil {
			return nil, err
		}
		next = int(binary.BigEndian.Uint32(more))
		out = append(out, more[4:4+min(size-len(out), d.usable-4)]...)
	}
	return out, nil
}

// fields are a row's values: a number as its bytes, nothing as nil.
func fields(body []byte) ([][]byte, error) {
	size, n := varint(body)
	if n == 0 || size < uint64(n) || size > uint64(len(body)) {
		return nil, errTable
	}
	kinds, rest := body[n:size], body[size:]
	var out [][]byte
	for len(kinds) > 0 {
		kind, n := varint(kinds)
		if n == 0 {
			return nil, errTable
		}
		kinds = kinds[n:]
		var long uint64
		switch {
		case kind == 9:
			out = append(out, []byte{1})
			continue
		case kind <= 4:
			long = kind
		case kind == 5:
			long = 6
		case kind <= 7:
			long = 8
		case kind >= 12:
			long = (kind - 12) / 2
		}
		if long > uint64(len(rest)) {
			return nil, errTable
		}
		out, rest = append(out, rest[:long]), rest[long:]
	}
	return out, nil
}

func varint(b []byte) (v uint64, n int) {
	for i := range min(9, len(b)) {
		if i == 8 {
			return v<<8 | uint64(b[i]), 9
		}
		if v = v<<7 | uint64(b[i]&0x7f); b[i] < 0x80 {
			return v, i + 1
		}
	}
	return 0, 0
}
