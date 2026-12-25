package probe

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"time"
)

// roundtrip=yes on Kafka: one record is written to the topic, to a
// partition that the broker asked leads, and read back from the place the
// broker says it is at. The brokers of other partitions are not connected
// to: the account is for the address the monitor names.

const (
	kafkaMaxTries   = 8    // partitions tried until one is led by this broker
	kafkaMaxFetches = 6    // times the record is asked for
	kafkaWait       = 500  // ms the broker may hold a request for data
	kafkaFetchBytes = 4096 // of the partition from the record on
	kafkaAckWait    = 3000 // ms the replicas may take
)

type kafkaPart struct{ index, leader int32 }

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

func zigzag(b []byte, v int) []byte {
	return binary.AppendUvarint(b, uint64(v)<<1)
}

// kafkaRecord is a batch of one record. It has a key, which a compacted
// topic demands, and always the same one, so that such a topic keeps one.
func kafkaRecord(text string, now time.Time) []byte {
	const key = "unagikuma"
	rec := []byte{0}     // attributes
	rec = zigzag(rec, 0) // time and offset, from those of the batch
	rec = zigzag(rec, 0)
	rec = append(zigzag(rec, len(key)), key...)
	rec = append(zigzag(rec, len(text)), text...)
	rec = zigzag(rec, 0) // no headers
	rec = append(zigzag(nil, len(rec)), rec...)

	at := uint64(now.UnixMilli())
	body := make([]byte, 6) // attributes, the last offset
	body = binary.BigEndian.AppendUint64(body, at)
	body = binary.BigEndian.AppendUint64(body, at)
	body = append(body, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff) // no producer id, epoch and sequence
	body = append(binary.BigEndian.AppendUint32(body, 1), rec...)

	b := make([]byte, 8) // the offset, which the broker sets
	b = binary.BigEndian.AppendUint32(b, uint32(4+1+4+len(body)))
	b = append(b, 0xff, 0xff, 0xff, 0xff, 2) // leader epoch, format 2
	b = binary.BigEndian.AppendUint32(b, crc32.Checksum(body, castagnoli))
	return append(b, body...)
}

// kafkaFindRecord looks for the record at offset in what a fetch returned:
// its text, and whether it is there. A topic that packs its batches keeps
// it packed; then being there has to do.
func kafkaFindRecord(b []byte, offset int64) (text string, packed, found bool, err error) {
	rd := &kafkaReader{b: b}
	for len(rd.b) >= 61 { // a batch cut off at the end is not looked at
		base := rd.i64()
		size := rd.i32()
		if size < 49 || int(size) > len(rd.b) {
			return "", false, false, nil
		}
		one := &kafkaReader{b: rd.take(int(size))}
		one.skip(4) // leader epoch
		if one.take(1)[0] != 2 {
			return "", false, false, errors.New("the records are in a format the check does not read")
		}
		one.skip(4) // checksum
		attributes := one.i16()
		last := one.i32()
		if last < 0 || offset < base || offset > base+int64(last) {
			continue
		}
		if attributes&7 != 0 {
			return "", true, true, nil
		}
		one.skip(8 + 8 + 14)
		count := one.i32()
		for i := int32(0); i < count && one.err == nil; i++ {
			rec := &kafkaReader{b: one.take(one.varint())}
			rec.skip(1)
			rec.varint()
			delta := rec.varint()
			rec.take(max(0, rec.varint()))
			value := rec.take(max(0, rec.varint()))
			if rec.err != nil {
				return "", false, false, rec.err
			}
			if base+int64(delta) == offset {
				return string(value), false, true, nil
			}
		}
		return "", false, false, one.err
	}
	return "", false, false, nil
}

func (k *kafkaReader) i64() int64 {
	if b := k.take(8); b != nil {
		return int64(binary.BigEndian.Uint64(b))
	}
	return 0
}

// varint is a length or a number in the variable form, 0 when it is cut off
// or too large to be one here.
func (k *kafkaReader) varint() int {
	if k.err != nil {
		return 0
	}
	u, n := binary.Uvarint(k.b)
	if n <= 0 || u > 1<<40 {
		k.err = errors.New("it holds a number that is none")
		return 0
	}
	k.b = k.b[n:]
	return int(int64(u>>1) ^ -int64(u&1))
}

// roundtrip writes and reads one record.
func (c *kafkaConn) roundtrip(o opts, topic string, parts []kafkaPart, r Result) (float64, Result, bool) {
	pv, ok1 := c.apis[0]
	fv, ok2 := c.apis[1]
	pver := min(pv[1], 7)
	if !ok1 || !ok2 || pver < 3 || pv[0] > 7 || fv[0] > 4 || fv[1] < 4 {
		return 0, failKeep(r, ReasonProtoError, "this Kafka broker speaks no version of writing and reading that the check uses"), false
	}
	text := roundtripText(o)
	begin := time.Now()
	batch := kafkaRecord(text, begin)
	offset, part := int64(-1), int32(-1)
	for _, p := range parts {
		req := []byte{0xff, 0xff, 0xff, 0xff} // no transaction; all replicas in sync have it
		req = binary.BigEndian.AppendUint32(req, kafkaAckWait)
		req = append(binary.BigEndian.AppendUint32(req, 1), kafkaString(topic)...)
		req = binary.BigEndian.AppendUint32(req, 1)
		req = binary.BigEndian.AppendUint32(req, uint32(p.index))
		b, res, ok := c.call(0, pver, append(req, kafkaBytes(batch)...), "writing", r)
		if !ok {
			return 0, res, false
		}
		rd := &kafkaReader{b: b}
		if rd.count() != 1 || rd.str() != topic || rd.count() != 1 || rd.i32() != p.index {
			return 0, failKeep(r, ReasonProtoError, "Kafka's answer to the message is malformed"), false
		}
		code, at := rd.i16(), rd.i64()
		if rd.err != nil {
			return 0, failKeep(r, ReasonProtoError, "Kafka's answer to the message is malformed: %v", rd.err), false
		}
		if code == 6 { // led by another broker: nothing was written
			continue
		}
		if code != 0 {
			return 0, kafkaRefused(r, "did not take the message for the topic "+topic, code), false
		}
		offset, part = at, p.index
		break
	}
	if part < 0 {
		// So does every broker for some minutes after a restart: the cluster
		// is fine, only this address cannot take the message now.
		hint := "name them in cluster="
		if o.has("cluster") {
			hint = "cluster= does not name them"
		}
		r.idle, r.Degraded = true, true
		r.Detail += "; no message was sent: other brokers lead the partitions (" + hint + ")"
		return 0, r, false
	}
	for range kafkaMaxFetches {
		req := []byte{0xff, 0xff, 0xff, 0xff} // as a consumer
		req = binary.BigEndian.AppendUint32(req, kafkaWait)
		req = binary.BigEndian.AppendUint32(req, 1)
		req = binary.BigEndian.AppendUint32(req, kafkaFetchBytes)
		req = append(req, 0)
		req = append(binary.BigEndian.AppendUint32(req, 1), kafkaString(topic)...)
		req = binary.BigEndian.AppendUint32(req, 1)
		req = binary.BigEndian.AppendUint32(req, uint32(part))
		req = binary.BigEndian.AppendUint64(req, uint64(offset))
		b, res, ok := c.call(1, 4, binary.BigEndian.AppendUint32(req, kafkaFetchBytes), "reading", r)
		if !ok {
			return 0, res, false
		}
		rd := &kafkaReader{b: b}
		rd.i32() // throttle time
		if rd.count() != 1 || rd.str() != topic || rd.count() != 1 || rd.i32() != part {
			return 0, failKeep(r, ReasonProtoError, "Kafka's reply to the reading is malformed"), false
		}
		code := rd.i16()
		rd.skip(16)
		for range rd.count() { // transactions that were given up
			rd.skip(16)
		}
		records := rd.bytes()
		if rd.err != nil {
			return 0, failKeep(r, ReasonProtoError, "Kafka's reply to the reading is malformed: %v", rd.err), false
		}
		if code != 0 {
			return 0, kafkaRefused(r, "took the message and does not let it be read from the topic "+topic, code), false
		}
		got, packed, found, err := kafkaFindRecord(records, offset)
		switch {
		case err != nil:
			return 0, failKeep(r, ReasonProtoError, "Kafka's reply to the reading is malformed: %v", err), false
		case !found:
			continue
		case !packed && got != text:
			return 0, failKeep(r, ReasonAssertFailed, "Kafka returned another message than the one written to %s at offset %d", topic, offset), false
		}
		return ms(time.Since(begin)), r, true
	}
	return 0, failKeep(r, ReasonAssertFailed, "Kafka took the message for the topic %s and did not return it", topic), false
}

func kafkaRefused(r Result, what string, code int16) Result {
	reason := ReasonAssertFailed
	if code == 29 || code == 31 {
		reason = ReasonAuthError
	}
	return failKeep(r, reason, "%s", fmt.Sprintf("Kafka %s: %s", what, kafkaError(code)))
}
