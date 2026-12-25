package probe

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
)

// Kafka. Without credentials and without a topic the check ends at
// ApiVersions, which every listener answers. With user= it signs in (SASL
// PLAIN or SCRAM); with user=, topic= or field= it then reads the cluster's
// metadata: its brokers, and of the topic (or of all of them) the
// partitions that have no leader or lack replicas. The request never
// creates a topic, and the addresses the broker lists are not connected to.
// roundtrip=yes also writes a message and reads it back (proto_kafka_io.go).

const (
	kafkaMaxReply    = 4 << 20 // metadata of tens of thousands of partitions
	kafkaMaxAnswer   = 1 << 20 // any other
	kafkaMaxElements = 200_000 // brokers, topics, partitions and replicas together
)

// kafkaFields are the numbers of a cluster that value rules can judge.
var kafkaFields = []string{"brokers", "partitions", "offline", "under_replicated", roundtripField}

// kafkaNeedsMetadata reports whether the check goes past ApiVersions.
func kafkaNeedsMetadata(o opts) bool {
	return o.has("user") || o.has("topic") || o.has("field") || rulesSet(o)
}

func kafkaCheck(conn net.Conn, o opts, r Result) Result {
	c := &kafkaConn{conn: conn, corr: binary.BigEndian.Uint32(randBytes(4)) &^ (1 << 31)}
	b, res, ok := c.call(18, 0, nil, "ApiVersions", r)
	if !ok {
		return res
	}
	if len(b) < 6 {
		return failKeep(r, ReasonProtoError, "Kafka ApiVersions reply is malformed")
	}
	if code := int16(binary.BigEndian.Uint16(b)); code != 0 {
		return failKeep(r, ReasonProtoError, "Kafka broker answered ApiVersions with error code %d", code)
	}
	count := int(int32(binary.BigEndian.Uint32(b[2:])))
	if count < 0 || count > 1000 || 6+count*6 > len(b) {
		return failKeep(r, ReasonProtoError, "Kafka ApiVersions reply is malformed")
	}
	c.apis = map[int16][2]int16{}
	for i := range count {
		e := b[6+i*6:]
		c.apis[int16(binary.BigEndian.Uint16(e))] = [2]int16{int16(binary.BigEndian.Uint16(e[2:])), int16(binary.BigEndian.Uint16(e[4:]))}
	}
	if r.Metrics == nil {
		r.Metrics = map[string]float64{}
	}
	r.Metrics["kafka.apis"] = float64(count)
	r.Detail = fmt.Sprintf("Kafka ApiVersions: %d APIs", count)
	if !kafkaNeedsMetadata(o) {
		return r
	}
	if o.has("user") {
		if r, ok = c.login(o, r); !ok {
			return r
		}
	}
	return c.metadata(o, r)
}

type kafkaConn struct {
	conn net.Conn
	corr uint32
	apis map[int16][2]int16 // the versions the broker speaks, per request
}

// call sends one request (header version 1) and returns the reply's body.
func (c *kafkaConn) call(api, version int16, body []byte, what string, r Result) ([]byte, Result, bool) {
	c.corr = (c.corr + 1) &^ (1 << 31)
	const client = "unagikuma"
	req := make([]byte, 4, 32+len(body))
	req = binary.BigEndian.AppendUint16(req, uint16(api))
	req = binary.BigEndian.AppendUint16(req, uint16(version))
	req = binary.BigEndian.AppendUint32(req, c.corr)
	req = append(binary.BigEndian.AppendUint16(req, uint16(len(client))), client...)
	req = append(req, body...)
	binary.BigEndian.PutUint32(req, uint32(len(req)-4))
	if _, err := c.conn.Write(req); err != nil {
		return nil, protoFail(r, what, err), false
	}
	var h [8]byte
	if _, err := io.ReadFull(c.conn, h[:4]); err != nil {
		return nil, protoFail(r, what, err), false
	}
	n := int64(binary.BigEndian.Uint32(h[:]))
	if n < 4 || n > kafkaMaxReply || (api == 18 && (n < 10 || n > kafkaMaxAnswer)) {
		return nil, failKeep(r, ReasonProtoError, "not a Kafka broker: the reply has length %d", n), false
	}
	if _, err := io.ReadFull(c.conn, h[4:]); err != nil {
		return nil, protoFail(r, what, err), false
	}
	if binary.BigEndian.Uint32(h[4:]) != c.corr {
		return nil, failKeep(r, ReasonProtoError, "not a Kafka broker: the correlation id does not match"), false
	}
	b, err := io.ReadAll(io.LimitReader(c.conn, n-4))
	if err == nil && int64(len(b)) != n-4 {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		return nil, protoFail(r, what, err), false
	}
	return b, r, true
}

func kafkaString(s string) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(s))), s...)
}

func kafkaBytes(b []byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), b...)
}

// login signs in with the mechanism= the monitor names.
func (c *kafkaConn) login(o opts, r Result) (Result, bool) {
	mech := strings.ToUpper(o.str("mechanism", "plain"))
	if v, ok := c.apis[17]; !ok || v[1] < 1 {
		return failKeep(r, ReasonAuthError, "the Kafka broker does not offer a sign-in this check speaks"), false
	}
	b, res, ok := c.call(17, 1, kafkaString(mech), "sign-in", r)
	if !ok {
		if strings.Contains(res.Detail, "closed the connection") {
			res.Reason, res.Detail = ReasonAuthError, "the Kafka listener closed the connection at the sign-in: it may not use SASL, or expects TLS"
		}
		return res, false
	}
	rd := &kafkaReader{b: b}
	if code := rd.i16(); code != 0 {
		var offered []string
		for range min(rd.count(), 20) {
			offered = append(offered, rd.str())
		}
		if code == 33 && rd.err == nil {
			return failKeep(r, ReasonAuthError, "the Kafka broker does not take mechanism=%s; it offers %s", strings.ToLower(mech), strings.ToLower(strings.Join(offered, ", "))), false
		}
		return failKeep(r, ReasonAuthError, "Kafka refused the sign-in: %s", kafkaError(code)), false
	}
	user, pass := o.str("user", ""), o.str("password", "")
	if mech == "PLAIN" {
		_, res, ok = c.authenticate([]byte("\x00"+user+"\x00"+pass), r)
		return res, ok
	}
	h := sha512.New
	if mech == "SCRAM-SHA-256" {
		h = sha256.New
	}
	s := newSCRAM(h, user, pass)
	first, res, ok := c.authenticate([]byte(s.clientFirst()), r)
	if !ok {
		return res, false
	}
	final, err := s.clientFinal(string(first))
	if err != nil {
		return failKeep(r, ReasonProtoError, "Kafka SCRAM: %v", err), false
	}
	last, res, ok := c.authenticate([]byte(final), r)
	if !ok {
		return res, false
	}
	if !s.verify(string(last)) {
		return failKeep(r, ReasonAuthError, "the broker's SCRAM signature does not match: it does not know the password"), false
	}
	return r, true
}

// authenticate sends one step of the exchange.
func (c *kafkaConn) authenticate(step []byte, r Result) ([]byte, Result, bool) {
	b, res, ok := c.call(36, 0, kafkaBytes(step), "sign-in", r)
	if !ok {
		if strings.Contains(res.Detail, "closed the connection") {
			res.Reason, res.Detail = ReasonAuthError, "Kafka refused the sign-in: the broker closed the connection"
		}
		return nil, res, false
	}
	rd := &kafkaReader{b: b}
	code, msg, data := rd.i16(), rd.str(), rd.bytes()
	if rd.err != nil {
		return nil, failKeep(r, ReasonProtoError, "Kafka sign-in reply is malformed"), false
	}
	if code != 0 {
		if msg == "" {
			msg = kafkaError(code)
		}
		return nil, failKeep(r, ReasonAuthError, "Kafka refused the sign-in: %s", msg), false
	}
	return data, r, true
}

// metadata reads the cluster and judges the topic.
func (c *kafkaConn) metadata(o opts, r Result) Result {
	// Version 4 is the first that can say "do not create the topic".
	v, ok := c.apis[3]
	version := min(v[1], 7)
	if !ok || version < 4 || v[0] > 7 {
		return failKeep(r, ReasonProtoError, "this Kafka broker speaks no Metadata version the check uses (needs Kafka 0.11 or newer)")
	}
	topic, field := o.str("topic", ""), judgedField(o, "kafka")
	all := topic == "" && (field == "partitions" || field == "offline" || field == "under_replicated" || kafkaNamesPartitions(o))
	var req []byte
	switch {
	case topic != "":
		req = append(binary.BigEndian.AppendUint32(nil, 1), kafkaString(topic)...)
	case all:
		req = binary.BigEndian.AppendUint32(nil, 0xffffffff)
	default:
		req = binary.BigEndian.AppendUint32(nil, 0)
	}
	b, res, ok := c.call(3, version, append(req, 0), "metadata", r)
	if !ok {
		if strings.Contains(res.Detail, "closed the connection") && !o.has("user") {
			res.Reason, res.Detail = ReasonAuthError, "the Kafka listener closed the connection: it may need a sign-in (user=)"
		}
		return res
	}
	m, err := kafkaParseMetadata(b, version, topic)
	if err != nil {
		return failKeep(r, ReasonProtoError, "Kafka metadata reply is malformed: %v", err)
	}
	vals := map[string]float64{"brokers": float64(m.brokers)}
	r.Detail = fmt.Sprintf("Kafka: %d %s", m.brokers, plural(m.brokers, "broker", "brokers"))
	if m.controller < 0 {
		r.Detail += ", no controller"
	}
	if topic != "" || all {
		vals["partitions"], vals["offline"], vals["under_replicated"] = float64(m.partitions), float64(m.offline), float64(m.under)
		name := "all topics"
		if topic != "" {
			name = "topic " + topic
			switch m.topicError {
			case 0, 5, 6, 9:
			case 3:
				return failKeep(r, ReasonAssertFailed, "Kafka has no topic %s", topic)
			case 29:
				return failKeep(r, ReasonAuthError, "Kafka: the user may not describe the topic %s", topic)
			default:
				return failKeep(r, ReasonAssertFailed, "Kafka topic %s: %s", topic, kafkaError(m.topicError))
			}
		}
		r.Detail += fmt.Sprintf("; %s: %d %s, %d without a leader, %d under-replicated", name, m.partitions, plural(m.partitions, "partition", "partitions"), m.offline, m.under)
	}
	r = namedValues(r, vals, field)
	judged := rulesSet(o) && (field == "offline" || strings.Contains(o.str("warn", "")+" "+o.str("crit", ""), "offline"))
	if topic != "" && m.offline > 0 && !judged {
		// Nobody can write to or read from a partition without a leader. Only
		// a rule about just that takes the judgement over.
		return failKeep(r, ReasonAssertFailed, "Kafka topic %s: %d of %d partitions have no leader", topic, m.offline, m.partitions)
	}
	if !o.on("roundtrip") {
		return r
	}
	took, res, ok := c.roundtrip(o, topic, m.lead, r)
	if !ok {
		if res.idle && (o.str("field", "") == roundtripField || strings.Contains(o.str("warn", "")+" "+o.str("crit", ""), roundtripField)) {
			res = noData(res, "this Kafka broker leads no partition of the topic %s at the moment, so no message was sent", topic)
			res.idle = true
		}
		return res
	}
	r.Detail += fmt.Sprintf("; a message was written and read in %.1f ms", took)
	return namedValues(r, map[string]float64{roundtripField: took}, field)
}

// kafkaNamesPartitions reports whether a condition names a number that only
// the topics' metadata holds.
func kafkaNamesPartitions(o opts) bool {
	rules := o.str("warn", "") + " " + o.str("crit", "")
	for _, f := range kafkaFields[1:4] {
		if strings.Contains(rules, f) {
			return true
		}
	}
	return false
}

type kafkaMeta struct {
	brokers, controller        int
	partitions, offline, under int
	topicError                 int16
	lead                       []kafkaPart // a partition of each of the leaders
}

func kafkaParseMetadata(b []byte, version int16, topic string) (kafkaMeta, error) {
	rd := &kafkaReader{b: b}
	var m kafkaMeta
	rd.i32() // throttle time
	m.brokers = rd.count()
	for range m.brokers {
		rd.i32()
		rd.str()
		rd.i32()
		rd.str() // rack
		if rd.err != nil {
			return m, rd.err
		}
	}
	rd.str() // cluster id
	m.controller = int(rd.i32())
	for range rd.count() {
		code, name := rd.i16(), rd.str()
		rd.skip(1) // internal
		if name == topic {
			m.topicError = code
		}
		for range rd.count() {
			perr := rd.i16()
			index := rd.i32()
			leader := rd.i32()
			if version >= 7 {
				rd.i32() // leader epoch
			}
			replicas := rd.i32s()
			inSync := rd.i32s()
			if version >= 5 {
				rd.i32s() // offline replicas
			}
			if rd.err != nil {
				return m, rd.err
			}
			m.partitions++
			if leader < 0 || perr == 5 {
				m.offline++
			} else if len(m.lead) < kafkaMaxTries && !slices.ContainsFunc(m.lead, func(p kafkaPart) bool { return p.leader == leader }) {
				m.lead = append(m.lead, kafkaPart{index, leader})
			}
			if inSync < replicas {
				m.under++
			}
		}
		if rd.err != nil {
			return m, rd.err
		}
	}
	return m, rd.err
}

// kafkaReader reads the protocol's types; the first fault sticks.
type kafkaReader struct {
	b     []byte
	err   error
	total int
}

func (k *kafkaReader) take(n int) []byte {
	if k.err != nil {
		return nil
	}
	if n < 0 || n > len(k.b) {
		k.err = errors.New("it ends in the middle of a field")
		return nil
	}
	out := k.b[:n]
	k.b = k.b[n:]
	return out
}
func (k *kafkaReader) skip(n int) { k.take(n) }
func (k *kafkaReader) i16() int16 {
	if b := k.take(2); b != nil {
		return int16(binary.BigEndian.Uint16(b))
	}
	return 0
}
func (k *kafkaReader) i32() int32 {
	if b := k.take(4); b != nil {
		return int32(binary.BigEndian.Uint32(b))
	}
	return 0
}
func (k *kafkaReader) str() string { return string(k.take(max(0, int(k.i16())))) }
func (k *kafkaReader) bytes() []byte {
	return k.take(max(0, int(k.i32())))
}

// count reads the length of an array, bounded together with all others.
func (k *kafkaReader) count() int {
	n := max(0, int(k.i32()))
	if k.total += n; k.err == nil && k.total > kafkaMaxElements {
		k.err = errors.New("it lists too many items")
	}
	if k.err != nil {
		return 0
	}
	return n
}

// i32s passes over an array of numbers and returns how many there were.
func (k *kafkaReader) i32s() int {
	n := k.count()
	k.skip(4 * n)
	return n
}

// kafkaError names the errors a sign-in or a metadata request meets.
func kafkaError(code int16) string {
	names := map[int16]string{1: "the offset is out of range", 2: "the message arrived damaged", 7: "the replicas did not answer in time", 10: "the message is too large for the topic",
		19: "not enough replicas are in sync", 20: "not enough replicas were in sync to keep it", 56: "the disk of the broker failed", 87: "the topic does not accept the message",
		3: "unknown topic", 5: "leader not available", 17: "invalid topic name", 29: "not authorized for the topic", 31: "not authorized for the cluster",
		33: "unsupported SASL mechanism", 34: "the sign-in is not allowed at this point", 35: "unsupported version", 58: "wrong user or password"}
	if n, ok := names[code]; ok {
		return n
	}
	return fmt.Sprintf("error code %d", code)
}
