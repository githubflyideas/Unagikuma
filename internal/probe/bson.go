package probe

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// BSON, as far as a MongoDB check needs it: building commands, reading
// fields of a reply, and turning the JSON of filter= into a document.

type bsonDoc struct{ b []byte }

func (d *bsonDoc) add(t byte, key string, v []byte) *bsonDoc {
	d.b = append(append(append(d.b, t), key...), 0)
	d.b = append(d.b, v...)
	return d
}
func (d *bsonDoc) str(k, v string) *bsonDoc {
	return d.add(0x02, k, append(append(binary.LittleEndian.AppendUint32(nil, uint32(len(v)+1)), v...), 0))
}
func (d *bsonDoc) i32(k string, v int32) *bsonDoc {
	return d.add(0x10, k, binary.LittleEndian.AppendUint32(nil, uint32(v)))
}
func (d *bsonDoc) i64(k string, v int64) *bsonDoc {
	return d.add(0x12, k, binary.LittleEndian.AppendUint64(nil, uint64(v)))
}
func (d *bsonDoc) flag(k string, v bool) *bsonDoc {
	b := byte(0)
	if v {
		b = 1
	}
	return d.add(0x08, k, []byte{b})
}
func (d *bsonDoc) bin(k string, v []byte) *bsonDoc {
	return d.add(0x05, k, append(append(binary.LittleEndian.AppendUint32(nil, uint32(len(v))), 0), v...))
}
func (d *bsonDoc) doc(k string, v []byte) *bsonDoc { return d.add(0x03, k, v) }

// bytes is the finished document.
func (d *bsonDoc) bytes() []byte {
	out := binary.LittleEndian.AppendUint32(make([]byte, 0, len(d.b)+5), uint32(len(d.b)+5))
	return append(append(out, d.b...), 0)
}

// bsonSize is the length of a value of type t at the start of b.
func bsonSize(t byte, b []byte) (int, bool) {
	length := func(extra int) (int, bool) {
		if len(b) < 4 {
			return 0, false
		}
		n := int64(binary.LittleEndian.Uint32(b)) + int64(extra)
		return int(n), n >= 0 && n <= int64(len(b))
	}
	fixed := func(n int) (int, bool) { return n, n <= len(b) }
	switch t {
	case 0x01, 0x09, 0x11, 0x12:
		return fixed(8)
	case 0x10:
		return fixed(4)
	case 0x08:
		return fixed(1)
	case 0x07:
		return fixed(12)
	case 0x13:
		return fixed(16)
	case 0x06, 0x0a, 0x7f, 0xff:
		return 0, true
	case 0x02, 0x0d, 0x0e:
		return length(4)
	case 0x03, 0x04, 0x0f:
		return length(0)
	case 0x05:
		return length(5)
	case 0x0b: // a regular expression: two strings
		i := bytes.IndexByte(b, 0)
		if i < 0 {
			return 0, false
		}
		j := bytes.IndexByte(b[i+1:], 0)
		return i + j + 2, j >= 0
	}
	return 0, false
}

// bsonField returns the type and raw value of a top-level field.
func bsonField(doc []byte, name string) (byte, []byte, bool) {
	if len(doc) < 5 || uint64(binary.LittleEndian.Uint32(doc)) > uint64(len(doc)) {
		return 0, nil, false
	}
	b := doc[4:]
	for len(b) > 1 {
		t := b[0]
		end := bytes.IndexByte(b[1:], 0)
		if t == 0 || end < 0 {
			return 0, nil, false
		}
		key := string(b[1 : 1+end])
		b = b[2+end:]
		n, ok := bsonSize(t, b)
		if !ok {
			return 0, nil, false
		}
		if key == name {
			return t, b[:n], true
		}
		b = b[n:]
	}
	return 0, nil, false
}

// bsonPath follows a dotted path into nested documents.
func bsonPath(doc []byte, path string) (byte, []byte, bool) {
	return bsonWalk(doc, strings.Split(path, "."))
}

func bsonWalk(doc []byte, parts []string) (byte, []byte, bool) {
	for i, p := range parts {
		t, v, ok := bsonField(doc, p)
		if !ok {
			return 0, nil, false
		}
		if i == len(parts)-1 {
			return t, v, true
		}
		if t != 0x03 && t != 0x04 {
			return 0, nil, false
		}
		doc = v
	}
	return 0, nil, false
}

func bsonNumber(t byte, v []byte) (float64, bool) {
	switch {
	case t == 0x01 && len(v) == 8:
		f := math.Float64frombits(binary.LittleEndian.Uint64(v))
		return f, finite(f)
	case t == 0x10 && len(v) == 4:
		return float64(int32(binary.LittleEndian.Uint32(v))), true
	case t == 0x12 && len(v) == 8:
		return float64(int64(binary.LittleEndian.Uint64(v))), true
	case t == 0x08 && len(v) == 1:
		return float64(v[0]), true
	}
	return 0, false
}

func bsonString(t byte, v []byte) (string, bool) {
	if t != 0x02 || len(v) < 5 {
		return "", false
	}
	return string(v[4 : len(v)-1]), true
}

// The limits of filter=.
const (
	maxFilterLen   = 2000
	maxFilterDepth = 16
)

// filterDocument turns the JSON of filter= into a document. The order of
// the keys is kept, as MongoDB compares embedded documents in it. {"$oid":…}
// and {"$date":…} are written as in the shell's extended JSON. Operators
// that run JavaScript on the server are refused.
func filterDocument(text string) ([]byte, error) {
	if len(text) > maxFilterLen {
		return nil, fmt.Errorf("filter is longer than %d characters", maxFilterLen)
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, errors.New(`filter must be a JSON object, such as {"status":"failed"}`)
	}
	t, v, err := filterObject(dec, 1)
	if err != nil {
		return nil, err
	}
	if t != 0x03 {
		return nil, errors.New(`filter must be a JSON object, such as {"status":"failed"}`)
	}
	if dec.More() {
		return nil, errors.New("filter holds more than one JSON object")
	}
	if _, err := dec.Token(); err == nil {
		return nil, errors.New("filter holds more than one JSON object")
	}
	return v, nil
}

func filterFault(err error) error { return fmt.Errorf("filter is not valid JSON: %v", err) }

// filterObject reads the rest of an object whose { has been read.
func filterObject(dec *json.Decoder, depth int) (byte, []byte, error) {
	if depth > maxFilterDepth {
		return 0, nil, fmt.Errorf("filter is nested deeper than %d", maxFilterDepth)
	}
	d := &bsonDoc{}
	n := 0
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return 0, nil, filterFault(err)
		}
		key, _ := tok.(string)
		if strings.ContainsRune(key, 0) {
			return 0, nil, errors.New("filter holds a NUL character")
		}
		switch key {
		case "$where", "$function", "$accumulator":
			return 0, nil, fmt.Errorf("filter must not use %s: it runs a script on the server", key)
		}
		t, v, err := filterValue(dec, depth)
		if err != nil {
			return 0, nil, err
		}
		if n == 0 && !dec.More() && (key == "$oid" || key == "$date") {
			if _, err := dec.Token(); err != nil {
				return 0, nil, filterFault(err)
			}
			return extendedValue(key, t, v)
		}
		d.add(t, key, v)
		n++
	}
	if _, err := dec.Token(); err != nil {
		return 0, nil, filterFault(err)
	}
	return 0x03, d.bytes(), nil
}

// extendedValue is {"$oid": "…"} or {"$date": "…" or milliseconds}.
func extendedValue(key string, t byte, v []byte) (byte, []byte, error) {
	s, isText := bsonString(t, v)
	if key == "$oid" {
		id, err := hex.DecodeString(s)
		if !isText || err != nil || len(id) != 12 {
			return 0, nil, errors.New("$oid must be 24 hexadecimal digits")
		}
		return 0x07, id, nil
	}
	var ms int64
	if isText {
		at, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return 0, nil, errors.New("$date must look like 2026-01-31T08:00:00Z")
		}
		ms = at.UnixMilli()
	} else if n, ok := bsonNumber(t, v); ok {
		ms = int64(n)
	} else {
		return 0, nil, errors.New("$date must look like 2026-01-31T08:00:00Z")
	}
	return 0x09, binary.LittleEndian.AppendUint64(nil, uint64(ms)), nil
}

func filterValue(dec *json.Decoder, depth int) (byte, []byte, error) {
	tok, err := dec.Token()
	if err != nil {
		return 0, nil, filterFault(err)
	}
	one := &bsonDoc{}
	switch x := tok.(type) {
	case json.Delim:
		if x == '{' {
			return filterObject(dec, depth+1)
		}
		if depth+1 > maxFilterDepth {
			return 0, nil, fmt.Errorf("filter is nested deeper than %d", maxFilterDepth)
		}
		for i := 0; dec.More(); i++ {
			t, v, err := filterValue(dec, depth+1)
			if err != nil {
				return 0, nil, err
			}
			one.add(t, strconv.Itoa(i), v)
		}
		if _, err := dec.Token(); err != nil {
			return 0, nil, filterFault(err)
		}
		return 0x04, one.bytes(), nil
	case string:
		one.str("", x)
		return 0x02, one.b[2:], nil
	case bool:
		one.flag("", x)
		return 0x08, one.b[2:], nil
	case json.Number:
		if n, err := x.Int64(); err == nil {
			if n >= math.MinInt32 && n <= math.MaxInt32 {
				return 0x10, binary.LittleEndian.AppendUint32(nil, uint32(int32(n))), nil
			}
			return 0x12, binary.LittleEndian.AppendUint64(nil, uint64(n)), nil
		}
		f, err := x.Float64()
		if err != nil {
			return 0, nil, filterFault(err)
		}
		return 0x01, binary.LittleEndian.AppendUint64(nil, math.Float64bits(f)), nil
	}
	return 0x0a, nil, nil // null
}
