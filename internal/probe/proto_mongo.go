package probe

import (
	"context"
	"crypto/md5" //nolint:gosec // SCRAM-SHA-1 in MongoDB is defined over an MD5 digest
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
)

// MongoDB. Without credentials the check ends at the greeting every server
// answers. With user= it signs in (SCRAM-SHA-256, or SCRAM-SHA-1 where the
// account has no other). role= holds the member to its part in the replica
// set. The number to judge comes from field=, a number of serverStatus,
// from collection= and filter=, how many documents match, or from the reply
// to a command= (proto_mongo_cmd.go). The check only sends commands that
// read.

const mongoMaxReply = 1 << 20

func mongoCheck(ctx context.Context, conn net.Conn, o opts, r Result) Result {
	m := &mongoConn{conn: conn, ctx: ctx}
	hello := (&bsonDoc{}).i32("isMaster", 1)
	source := o.str("auth-source", "admin")
	if o.has("user") {
		hello.str("saslSupportedMechs", source+"."+o.str("user", ""))
	}
	reply, res, ok := m.run("isMaster", "admin", hello, r)
	if !ok {
		return res
	}
	r.Detail = "MongoDB hello ok"
	if w, ok := bsonNumber2(reply, "maxWireVersion"); ok {
		r.Detail = fmt.Sprintf("MongoDB hello ok (wire version %d)", int(w))
	}
	role := mongoRole(reply)
	if o.has("user") {
		if r, ok = m.login(o, source, reply, r); !ok {
			return r
		}
		r.Detail = "MongoDB login ok"
		if role != "" {
			r.Detail += ", " + role
		}
	}
	if want := strings.ToLower(o.str("role", "")); want != "" && want != role {
		if role == "" {
			role = "not in a replica set"
		}
		return failKeep(r, ReasonAssertFailed, "MongoDB role is %s, expected %s", role, want)
	}
	if role == mongoIdle {
		return failKeep(r, ReasonAssertFailed, "the MongoDB member serves nothing: it is neither primary nor secondary (starting, copying the data, or recovering)")
	}
	switch {
	case o.has("field"):
		r = m.status(o.str("field", ""), r)
	case o.has("collection"):
		r = m.count(o, r)
	case o.has("command"):
		r = m.command(o, r)
	}
	// A set that has lost its majority still answers and reads: the member
	// says it by naming no primary.
	if t, v, ok := bsonField(reply, "setName"); ok && r.Vote == VoteOK && role != "primary" {
		if _, _, named := bsonField(reply, "primary"); !named {
			set, _ := bsonString(t, v)
			r.Degraded = true
			r.Detail = oneLine(r.Detail + "; the replica set " + set + " has no primary, so nothing can be written")
		}
	}
	return r
}

func bsonNumber2(doc []byte, name string) (float64, bool) {
	t, v, ok := bsonField(doc, name)
	if !ok {
		return 0, false
	}
	return bsonNumber(t, v)
}

// mongoRole is what the member says it is.
// mongoIdle is a member that has no part in its set at the moment.
const mongoIdle = "neither primary nor secondary"

func mongoRole(hello []byte) string {
	is := func(k string) bool { v, _ := bsonNumber2(hello, k); return v == 1 }
	t, v, _ := bsonField(hello, "msg")
	msg, _ := bsonString(t, v)
	_, _, inSet := bsonField(hello, "setName")
	switch {
	case msg == "isdbgrid":
		return "mongos"
	case is("arbiterOnly"):
		return "arbiter"
	case is("secondary"):
		return "secondary"
	case is("ismaster") || is("isWritablePrimary"):
		if inSet {
			return "primary"
		}
		return "standalone"
	case inSet || is("isreplicaset"):
		return mongoIdle
	}
	return ""
}

type mongoConn struct {
	conn net.Conn
	ctx  context.Context
	id   uint32
}

// run sends one command and returns its reply when it says ok: 1.
func (m *mongoConn) run(what, db string, cmd *bsonDoc, r Result) ([]byte, Result, bool) {
	doc := cmd.str("$db", db).bytes()
	m.id++
	msg := make([]byte, 16, 16+5+len(doc))
	msg = append(msg, 0, 0, 0, 0, 0) // flags, section kind 0
	msg = append(msg, doc...)
	binary.LittleEndian.PutUint32(msg[0:], uint32(len(msg)))
	binary.LittleEndian.PutUint32(msg[4:], m.id)
	binary.LittleEndian.PutUint32(msg[12:], 2013) // OP_MSG: every server since 3.6 answers it
	if _, err := m.conn.Write(msg); err != nil {
		return nil, protoFail(r, what, err), false
	}
	h := make([]byte, 16)
	if _, err := io.ReadFull(m.conn, h); err != nil {
		return nil, protoFail(r, what, err), false
	}
	n := int64(binary.LittleEndian.Uint32(h))
	if n < 16+5+5 || n > mongoMaxReply || binary.LittleEndian.Uint32(h[12:]) != 2013 {
		return nil, failKeep(r, ReasonProtoError, "not a MongoDB server: the reply is not an OP_MSG"), false
	}
	body := make([]byte, n-16)
	if _, err := io.ReadFull(m.conn, body); err != nil {
		return nil, protoFail(r, what, err), false
	}
	if body[4] != 0 {
		return nil, failKeep(r, ReasonProtoError, "MongoDB reply has an unexpected section"), false
	}
	reply := body[5:]
	okv, found := bsonNumber2(reply, "ok")
	if !found {
		return nil, failKeep(r, ReasonProtoError, "not a MongoDB server: the reply has no ok field"), false
	}
	if okv == 1 {
		return reply, r, true
	}
	code, _ := bsonNumber2(reply, "code")
	t, v, _ := bsonField(reply, "errmsg")
	why, _ := bsonString(t, v)
	text := "MongoDB answered ok: 0"
	if why != "" {
		text += ": " + oneLine(why)
	}
	switch int(code) {
	case 13, 18: // Unauthorized, AuthenticationFailed
		return nil, failKeep(r, ReasonAuthError, "%s", text), false
	case 50: // MaxTimeMSExpired
		return nil, failKeep(r, ReasonTimeout, "%s: the server gave up in time: %s", what, why), false
	}
	reason := ReasonProtoError
	if what != "isMaster" {
		reason = ReasonAssertFailed
	}
	return nil, failKeep(r, reason, "%s", text), false
}

// login signs in with SCRAM.
func (m *mongoConn) login(o opts, source string, hello []byte, r Result) (Result, bool) {
	user, pass := o.str("user", ""), o.str("password", "")
	mech := "SCRAM-SHA-1"
	if t, v, ok := bsonField(hello, "saslSupportedMechs"); ok && t == 0x04 {
		if strings.Contains(string(v), "SCRAM-SHA-256\x00") {
			mech = "SCRAM-SHA-256"
		} else if !strings.Contains(string(v), "SCRAM-SHA-1\x00") {
			return failKeep(r, ReasonAuthError, "MongoDB offers this user no sign-in the check speaks (SCRAM)"), false
		}
	}
	s := newSCRAM(sha256.New, user, pass)
	if mech == "SCRAM-SHA-1" {
		sum := md5.Sum([]byte(user + ":mongo:" + pass)) //nolint:gosec // as MongoDB defines it
		s = newSCRAM(sha1.New, user, hex.EncodeToString(sum[:]))
	}
	reply, res, ok := m.run("login", source, (&bsonDoc{}).i32("saslStart", 1).str("mechanism", mech).bin("payload", []byte(s.clientFirst())).
		doc("options", (&bsonDoc{}).flag("skipEmptyExchange", true).bytes()), r)
	if !ok {
		return mongoRefused(res), false
	}
	final, err := s.clientFinal(mongoPayload(reply))
	if err != nil {
		return failKeep(r, ReasonProtoError, "MongoDB SCRAM: %v", err), false
	}
	step := func(payload string) ([]byte, Result, bool) {
		t, id, _ := bsonField(reply, "conversationId")
		if t != 0x10 && t != 0x12 {
			t, id = 0x10, []byte{1, 0, 0, 0}
		}
		return m.run("login", source, (&bsonDoc{}).i32("saslContinue", 1).add(t, "conversationId", id).bin("payload", []byte(payload)), r)
	}
	last, res, ok := step(final)
	if !ok {
		return mongoRefused(res), false
	}
	if !s.verify(mongoPayload(last)) {
		return failKeep(r, ReasonAuthError, "the server's SCRAM signature does not match: it does not know the password"), false
	}
	if done, _ := bsonNumber2(last, "done"); done != 1 { // before 4.4: one empty step more
		if last, res, ok = step(""); !ok {
			return mongoRefused(res), false
		}
		if done, _ := bsonNumber2(last, "done"); done != 1 {
			return failKeep(r, ReasonProtoError, "MongoDB did not finish the sign-in"), false
		}
	}
	return r, true
}

func mongoRefused(r Result) Result {
	if r.Reason == ReasonAuthError {
		r.Detail = "MongoDB refused the login: " + strings.TrimPrefix(r.Detail, "MongoDB answered ok: 0: ")
	}
	return r
}

func mongoPayload(reply []byte) string {
	t, v, _ := bsonField(reply, "payload")
	switch {
	case t == 0x05 && len(v) >= 5:
		return string(v[5:])
	case t == 0x02:
		s, _ := bsonString(t, v)
		return s
	}
	return ""
}

// limited adds the time the server may spend on a command.
func (m *mongoConn) limited(d *bsonDoc) *bsonDoc {
	if ms := remainingMS(m.ctx); ms > 0 {
		d.i64("maxTimeMS", ms)
	}
	return d
}

// status reads one number of serverStatus.
func (m *mongoConn) status(field string, r Result) Result {
	reply, res, ok := m.run("serverStatus", "admin", m.limited((&bsonDoc{}).i32("serverStatus", 1)), r)
	if !ok {
		if res.Reason == ReasonAuthError {
			return noData(r, "the account may not read serverStatus (role clusterMonitor): %s", res.Detail)
		}
		return res
	}
	t, v, found := bsonPath(reply, field)
	if !found {
		return noData(r, "serverStatus has no %s on this server", field)
	}
	n, isNumber := bsonNumber(t, v)
	if !isNumber {
		return noData(r, "serverStatus %s is not a number", field)
	}
	r.Detail += fmt.Sprintf("; %s = %s", field, number(n))
	return namedValues(r, map[string]float64{field: n}, field)
}

// count counts the documents that match filter=.
func (m *mongoConn) count(o opts, r Result) Result {
	coll := o.str("collection", "")
	filter, err := filterDocument(o.str("filter", "{}"))
	if err != nil {
		return failKeep(r, ReasonConfig, "%v", err)
	}
	cmd := m.limited((&bsonDoc{}).str("count", coll).doc("query", filter))
	cmd.doc("$readPreference", (&bsonDoc{}).str("mode", "secondaryPreferred").bytes())
	reply, res, ok := m.run("count", o.str("database", ""), cmd, r)
	if !ok {
		if res.Reason == ReasonAuthError {
			return noData(r, "the account may not read the collection: %s", res.Detail)
		}
		return res
	}
	n, found := bsonNumber2(reply, "n")
	if !found {
		return failKeep(r, ReasonProtoError, "MongoDB answered count without a number")
	}
	r.Detail += fmt.Sprintf("; %s.%s: %s documents match", o.str("database", ""), coll, number(n))
	return namedValues(r, map[string]float64{"count": n}, "count")
}

// number writes a count or a measure without needless digits.
func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

var (
	mongoFieldRe = regexp.MustCompile(`^[A-Za-z0-9_ -]{1,64}(\.[A-Za-z0-9_ -]{1,64}){0,7}$`)
	mongoDBRe    = regexp.MustCompile(`^[^/\\. "$*<>:|?\x00]{1,63}$`)
	mongoCollRe  = regexp.MustCompile(`^[^$\x00]{1,120}$`)
)

// mongoRoles are the parts a member can have, as role= names them.
var mongoRoles = []string{"primary", "secondary", "arbiter", "mongos", "standalone"}

func validateMongo(o opts) error {
	if !mongoDBRe.MatchString(o.str("auth-source", "admin")) {
		return errors.New("auth-source must be the name of a database")
	}
	if o.has("auth-source") && !o.has("user") {
		return errors.New("auth-source needs user=")
	}
	if o.has("field") && o.has("collection") {
		return errors.New("use field= or collection=, not both: a monitor judges one number")
	}
	if o.has("field") && !mongoFieldRe.MatchString(o.str("field", "")) {
		return errors.New("field must be a path in serverStatus, such as connections.current")
	}
	if o.has("collection") {
		if !mongoCollRe.MatchString(o.str("collection", "")) {
			return errors.New("collection is not a collection name")
		}
		if !o.has("database") {
			return errors.New("collection needs database=")
		}
	} else if o.has("filter") || o.has("database") && !o.has("command") {
		return errors.New("database and filter need collection=")
	}
	if err := validateMongoCommand(o); err != nil {
		return err
	}
	if o.has("database") && !mongoDBRe.MatchString(o.str("database", "")) {
		return errors.New("database is not a database name")
	}
	if o.has("filter") {
		if _, err := filterDocument(o.str("filter", "")); err != nil {
			return err
		}
	}
	return nil
}
