package probe

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"github.com/githubflyideas/unagikuma/internal/valuerule"
	"io"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/githubflyideas/unagikuma/internal/appprofile"
)

// Protocol checks run over a TCP connection that is already established
// (and TLS-wrapped when tls=yes): they speak enough of the service's own
// protocol to prove it answers, and log in when credentials are given.

var protoNames = map[string]bool{"redis": true, "postgres": true, "mysql": true, "grpc": true,
	"smtp": true, "websocket": true, "mqtt": true, "amqp": true, "mongodb": true, "ssh": true, "kafka": true, "mssql": true, "oracle": true, "minecraft": true, "sftp": true}

// protoList is protoNames as the error message gives it.
const protoList = "redis, postgres, mysql, grpc, smtp, websocket, mqtt, amqp, mongodb, ssh, kafka, mssql, oracle, minecraft or sftp"

// protoOpts are the options each protocol accepts on top of the TCP ones.
var protoOpts = map[string]bool{"proto": true, "path": true, "user": true, "password": true, "database": true, "service": true, "role": true, "ssl": true, "key": true, "fingerprint": true,
	// A number read from the service (Redis INFO) and the rules judging it.
	"field": true, "query": true, "warn": true, "crit": true, "change": true, "compare": true, "min": true, "for": true, "direction": true,
	// What a broker or a document store is asked about.
	"vhost": true, "queue": true, "mechanism": true, "topic": true, "auth-source": true, "collection": true, "filter": true, "command": true,
	// What a broker carries: a message sent through it, or one that arrives.
	"roundtrip": true, "message": true, "keyword": true, "json-path": true, "json-expect": true, "json-expect-num": true,
	// The other nodes the account is for.
	"cluster": true}

// protoOnly names the options that belong to certain protocols.
var protoOnly = []struct {
	opt    string
	protos []string
}{
	{"key", []string{"sftp"}}, {"fingerprint", []string{"sftp"}}, {"path", []string{"websocket"}},
	{"role", []string{"redis", "mongodb"}}, {"service", []string{"grpc", "oracle"}},
	{"database", []string{"postgres", "mysql", "mssql", "mongodb"}}, {"ssl", []string{"postgres", "mysql", "mssql"}},
	{"query", []string{"postgres", "mysql", "mssql", "oracle"}}, {"field", []string{"redis", "amqp", "kafka", "mongodb"}},
	{"vhost", []string{"amqp"}}, {"queue", []string{"amqp"}}, {"mechanism", []string{"kafka"}}, {"topic", []string{"kafka", "mqtt"}},
	{"roundtrip", roundtripProtos}, {"message", []string{"kafka", "mqtt"}}, {"keyword", []string{"mqtt"}}, {"json-path", []string{"mqtt", "mongodb"}}, {"json-expect", []string{"mqtt", "mongodb"}}, {"json-expect-num", []string{"mqtt", "mongodb"}},
	{"cluster", []string{"kafka", "oracle"}}, {"auth-source", []string{"mongodb"}}, {"collection", []string{"mongodb"}}, {"filter", []string{"mongodb"}}, {"command", []string{"mongodb"}},
}

// protoNumber lists the protocols whose check can read a number that the
// value rules judge.
var protoNumber = map[string]bool{"redis": true, "postgres": true, "mysql": true, "mssql": true, "oracle": true, "amqp": true, "kafka": true, "mongodb": true, "mqtt": true}

func protoWords(list []string) string {
	out := "proto=" + list[0]
	for i, p := range list[1:] {
		sep := ", "
		if i == len(list)-2 {
			sep = " and "
		}
		out += sep + "proto=" + p
	}
	return out
}

// Limits of what goes into a request as a name.
const (
	maxCredential = 1024 // user and password, in bytes
	maxAMQPName   = 255  // a short string of the protocol
)

var kafkaTopic = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,249}$`)

func validateProto(o opts) error {
	p := strings.ToLower(o.str("proto", ""))
	if p == "" {
		for k := range protoOpts {
			if o.has(k) {
				return fmt.Errorf("%s needs proto=", k)
			}
		}
		return nil
	}
	if !protoNames[p] {
		return fmt.Errorf("unknown proto %q (%s)", p, protoList)
	}
	for _, k := range []string{"send", "send-hex", "expect", "expect-hex", "expect-regex"} {
		if o.has(k) {
			return fmt.Errorf("%s cannot be combined with proto=%s", k, p)
		}
	}
	for _, x := range protoOnly {
		if o.has(x.opt) && !slices.Contains(x.protos, p) {
			if x.opt == "ssl" {
				return fmt.Errorf("ssl applies to postgres, mysql and mssql; use tls=yes for %s", p)
			}
			return fmt.Errorf("%s applies to %s", x.opt, protoWords(x.protos))
		}
	}
	if p == "mssql" && o.on("tls") && o.has("ssl") {
		return errors.New("tls=yes verifies the certificate already: ssl= goes with a connection that negotiates TLS itself")
	}
	if (p == "postgres" || p == "mysql") && o.on("tls") {
		return fmt.Errorf("proto=%s negotiates TLS itself: use ssl=yes instead of tls=yes", p)
	}
	if _, err := o.boolOpt("ssl", false); err != nil {
		return err
	}
	if (o.has("user") || o.has("password")) && !protoLogin[p] {
		return fmt.Errorf("user and password do not apply to proto=%s", p)
	}
	if o.has("password") && !o.has("user") && slices.Contains([]string{"amqp", "kafka", "mongodb", "mssql", "oracle"}, p) {
		return errors.New("password needs user=")
	}
	if len(o.str("user", "")) > maxCredential || len(o.str("password", "")) > maxCredential {
		return fmt.Errorf("user and password take at most %d bytes", maxCredential)
	}
	if p == "sftp" {
		if o.on("tls") {
			return errors.New("proto=sftp runs inside SSH: tls=yes does not apply")
		}
		if !o.has("user") {
			return errors.New("proto=sftp needs user=")
		}
		if o.has("password") == o.has("key") {
			return errors.New("proto=sftp needs exactly one of password= and key=")
		}
		if o.has("fingerprint") && !sftpFingerprint.MatchString(o.str("fingerprint", "")) {
			return errors.New("fingerprint must be SHA256: and 43 base64 characters, as ssh-keygen -l prints it")
		}
		if o.has("key") && len(o.str("key", "")) > 16<<10 {
			return errors.New("key is too long")
		}
	}
	if p == "websocket" {
		if v := o.str("path", "/"); !strings.HasPrefix(v, "/") || strings.ContainsAny(v, " \r\n") {
			return errors.New("path must start with / and have no spaces")
		}
	}
	if r := strings.ToLower(o.str("role", "")); r != "" {
		roles := []string{"master", "replica", "sentinel"}
		if p == "mongodb" {
			roles = mongoRoles
		}
		if !slices.Contains(roles, r) && !(p == "redis" && r == "slave") {
			return fmt.Errorf("role must be %s or %s", strings.Join(roles[:len(roles)-1], ", "), roles[len(roles)-1])
		}
	}
	if err := validateRoundtrip(o, p); err != nil {
		return err
	}
	if err := validateAsked(o, p); err != nil {
		return err
	}
	if err := validateNumber(o, p); err != nil {
		return err
	}
	return nil
}

// validateAsked checks what a broker, a document store, SQL Server or
// Oracle is asked about.
func validateAsked(o opts, p string) error {
	switch p {
	case "amqp":
		for _, k := range []string{"vhost", "queue"} {
			if v := o.str(k, "/"); o.has(k) && (v == "" || len(v) > maxAMQPName || !utf8.ValidString(v)) {
				return fmt.Errorf("%s must be a name of 1 to %d bytes", k, maxAMQPName)
			}
			if o.has(k) && !o.has("user") {
				return fmt.Errorf("%s needs user= (the check signs in to ask for it)", k)
			}
		}
	case "kafka":
		if _, err := clusterAddrs(o); err != nil {
			return err
		}
		if v := strings.ToLower(o.str("mechanism", "plain")); v != "plain" && v != "scram-sha-256" && v != "scram-sha-512" {
			return errors.New("mechanism must be plain, scram-sha-256 or scram-sha-512")
		}
		if o.has("mechanism") && !o.has("user") {
			return errors.New("mechanism needs user=")
		}
		if o.has("topic") && !kafkaTopic.MatchString(o.str("topic", "")) {
			return errors.New("topic must be a topic name (letters, digits and . _ -, at most 249)")
		}
	case "mqtt":
		return validateMQTT(o)
	case "mongodb":
		return validateMongo(o)
	case "mssql":
		if o.has("database") && !o.has("user") {
			return errors.New("database needs user=")
		}
		if n := utf8.RuneCountInString(o.str("user", "")); n > 128 {
			return errors.New("user takes at most 128 characters")
		}
		if n := utf8.RuneCountInString(o.str("password", "")); n > 128 {
			return errors.New("password takes at most 128 characters")
		}
		if n := utf8.RuneCountInString(o.str("database", "")); n > 128 {
			return errors.New("database takes at most 128 characters")
		}
	case "oracle":
		if _, err := clusterAddrs(o); err != nil {
			return err
		}
		if o.has("service") && !oracleService.MatchString(o.str("service", "")) {
			return errors.New("service must be a service name (letters, digits and . _ - $ #, at most 64)")
		}
		if o.has("user") && o.str("password", "") == "" {
			return errors.New("user needs password= (Oracle has no login without one)")
		}
		if u := o.str("user", ""); o.has("user") && (u == "" || len(u) > 128) {
			return errors.New("user must be a name of 1 to 128 bytes")
		}
	}
	return nil
}

// runProto finishes a TCP check with the service's protocol.
func runProto(ctx context.Context, conn net.Conn, host string, o opts, r Result, start time.Time) Result {
	var res Result
	switch strings.ToLower(o.str("proto", "")) {
	case "redis":
		res = redisCheck(conn, o, r)
	case "postgres":
		res = postgresCheck(ctx, conn, host, o, r)
	case "mysql":
		res = mysqlCheck(ctx, conn, host, o, r)
	case "grpc":
		res = grpcCheck(ctx, conn, host, o, r)
	case "smtp":
		res = smtpCheck(conn, o, r)
	case "websocket":
		res = websocketCheck(conn, host, o, r)
	case "mqtt":
		res = mqttCheck(conn, o, r)
	case "amqp":
		res = amqpCheck(conn, o, r)
	case "mongodb":
		res = mongoCheck(ctx, conn, o, r)
	case "ssh":
		res = sshCheck(conn, r)
	case "kafka":
		res = kafkaCheck(conn, o, r)
	case "mssql":
		res = mssqlCheck(ctx, conn, host, o, r)
	case "oracle":
		res = oracleCheck(ctx, conn, host, o, r)
	case "sftp":
		res = sftpCheck(conn, host, o, r)
	case "minecraft":
		_, port, _ := net.SplitHostPort(conn.RemoteAddr().String())
		res = minecraftCheck(conn, host, port, o, r)
	default:
		return failKeep(r, ReasonConfig, "unknown proto")
	}
	res.Latency = time.Since(start)
	if res.Metrics == nil {
		res.Metrics = map[string]float64{}
	}
	res.Metrics["latency_ms"] = ms(res.Latency)
	return res
}

// protoLogin lists the protocols that take user= and password=.
var protoLogin = map[string]bool{"redis": true, "postgres": true, "mysql": true, "smtp": true, "mqtt": true, "sftp": true,
	"amqp": true, "kafka": true, "mongodb": true, "mssql": true, "oracle": true}

var oracleService = regexp.MustCompile(`^[A-Za-z0-9._$#-]{1,64}$`)

// protoFail turns an I/O error during a protocol exchange into a result.
func protoFail(r Result, what string, err error) Result {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return failKeep(r, ReasonProtoError, "%s: the server closed the connection", what)
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return failKeep(r, ReasonTimeout, "%s: no reply in time", what)
	}
	return failKeep(r, ReasonProtoError, "%s: %v", what, rootErr(err))
}

// ---- Redis ----

func respCommand(args ...string) []byte {
	b := []byte("*" + strconv.Itoa(len(args)) + "\r\n")
	for _, a := range args {
		b = append(b, "$"+strconv.Itoa(len(a))+"\r\n"+a+"\r\n"...)
	}
	return b
}

func redisCheck(conn net.Conn, o opts, r Result) Result {
	br := bufio.NewReader(conn)
	line := func() (string, error) {
		s, err := readLine(br, lineCap)
		return strings.TrimRight(s, "\r\n"), err
	}
	if pw := o.str("password", ""); pw != "" {
		args := []string{"AUTH", pw}
		if u := o.str("user", ""); u != "" {
			args = []string{"AUTH", u, pw}
		}
		if _, err := conn.Write(respCommand(args...)); err != nil {
			return protoFail(r, "AUTH", err)
		}
		s, err := line()
		if err != nil {
			return protoFail(r, "AUTH", err)
		}
		if !strings.HasPrefix(s, "+") {
			return failKeep(r, ReasonAuthError, "Redis refused the login: %s", strings.TrimPrefix(s, "-"))
		}
	}
	if _, err := conn.Write(respCommand("PING")); err != nil {
		return protoFail(r, "PING", err)
	}
	s, err := line()
	if err != nil {
		return protoFail(r, "PING", err)
	}
	switch {
	case s == "+PONG":
	case strings.HasPrefix(s, "-NOAUTH"), strings.HasPrefix(s, "-WRONGPASS"), strings.HasPrefix(s, "-NOPERM"):
		return failKeep(r, ReasonAuthError, "Redis needs a password: %s", strings.TrimPrefix(s, "-"))
	case strings.HasPrefix(s, "-LOADING"):
		return failKeep(r, ReasonAssertFailed, "Redis is loading its dataset")
	case strings.HasPrefix(s, "-"):
		return failKeep(r, ReasonProtoError, "Redis: %s", strings.TrimPrefix(s, "-"))
	default:
		return failKeep(r, ReasonProtoError, "not a Redis reply: %q", s)
	}
	r.Detail = "Redis PONG"
	info := ""
	if redisNeedsInfo(o) {
		// Before ROLE: INFO's reply is read whole, so nothing is left in
		// the reader for the next command.
		if r = redisInfo(conn, br, o, r); r.Vote != VoteOK {
			return r
		}
		info = r.Detail
	}
	want := strings.ToLower(o.str("role", ""))
	if want == "" {
		return r
	}
	if _, err := conn.Write(respCommand("ROLE")); err != nil {
		return protoFail(r, "ROLE", err)
	}
	// ROLE answers an array whose first element is the role name.
	head, err := line()
	if err != nil || !strings.HasPrefix(head, "*") {
		return failKeep(r, ReasonProtoError, "ROLE: unexpected reply %q", head)
	}
	l, err := line()
	if err != nil || !strings.HasPrefix(l, "$") {
		return failKeep(r, ReasonProtoError, "ROLE: unexpected reply %q", l)
	}
	role, err := line()
	if err != nil {
		return protoFail(r, "ROLE", err)
	}
	got := strings.ToLower(role)
	if got == "slave" {
		got = "replica"
	}
	if want == "slave" {
		want = "replica"
	}
	if got != want {
		return failKeep(r, ReasonAssertFailed, "Redis role is %s, expected %s", got, want)
	}
	r.Detail = "Redis PONG, role " + got
	if info != "" {
		r.Detail = info + ", role " + got
	}
	return r
}

// protoFields are the numbers a check over proto reads under a name of its
// own: conditions may name them, and field= picks the one to judge.
func protoFields(proto string) []string {
	switch proto {
	case "amqp":
		return amqpFields
	case "kafka":
		return kafkaFields
	}
	return nil
}

// validateNumber checks the options that pick a number out of what the
// service says (field=, query=, collection=), and the rules judging it.
func validateNumber(o opts, proto string) error {
	sql := proto == "postgres" || proto == "mysql" || proto == "mssql" || proto == "oracle"
	redisNamed := proto == "redis" && redisHasNamedRules(o)
	// judged: the check reads a number; where says what makes it read one.
	judged, where := false, ""
	switch {
	case proto == "redis":
		judged, where = o.has("field") || redisNamed, "judges a number of Redis INFO: set field="
	case sql:
		judged, where = o.has("query"), "judges the number a query returns: set query="
	case proto == "amqp":
		judged, where = o.has("queue") || o.on("roundtrip"), "judges a queue or the time of a round trip: set queue= or roundtrip=yes"
	case proto == "mqtt":
		judged, where = o.has("topic"), "judges a message: set topic="
	case proto == "kafka":
		judged = true
	case proto == "mongodb":
		judged, where = o.has("field") || o.has("collection") || o.has("json-path"), "judges a number of serverStatus, a count or a number in the reply to a command: set field=, collection= or command= with json-path="
	}
	for _, k := range []string{"warn", "crit", "change", "compare", "min", "for", "direction"} {
		if !o.has(k) {
			continue
		}
		if !protoNumber[proto] {
			return fmt.Errorf("%s needs a check that reads a number, which proto=%s does not", k, proto)
		}
		if !judged {
			return fmt.Errorf("%s= %s", k, where)
		}
	}
	if err := validateRoundtripRules(o, proto); err != nil {
		return err
	}
	unit := protoUnit(o, proto)
	switch {
	case !judged:
		return nil
	case sql:
		if !o.has("user") {
			return errors.New("query needs user= (the check logs in to run it)")
		}
		check := validateQuery
		switch proto {
		case "mssql":
			check = validateTSQL
		case "oracle":
			check = validateOraSQL
		}
		if err := check(o.str("query", "")); err != nil {
			return err
		}
	case proto == "redis" && o.has("field"):
		f, ok := redisField(o)
		if !ok {
			var keys []string
			for _, f := range redisProfile().Fields {
				keys = append(keys, f.Key)
			}
			return fmt.Errorf("redis has no field %q (%s)", o.str("field", ""), strings.Join(keys, ", "))
		}
		unit = f.LimitUnit()
	case proto == "redis":
		if o.has("change") || (o.has("warn") && !valuerule.HasNamedCond(o.str("warn", ""))) || (o.has("crit") && !valuerule.HasNamedCond(o.str("crit", ""))) {
			return errors.New("warn=, crit= (without field names) and change= on Redis INFO need field=")
		}
	case o.has("field") && protoFields(proto) != nil:
		if f := o.str("field", ""); !slices.Contains(protoFields(proto), f) {
			return fmt.Errorf("%s has no field %q (%s)", proto, f, strings.Join(protoFields(proto), ", "))
		}
	}
	return validateValueRules(o, unit)
}

func redisProfile() *appprofile.Profile {
	p, _ := appprofile.Get("redis")
	return p
}

func redisHasNamedRules(o opts) bool {
	return valuerule.HasNamedCond(o.str("warn", "")) || valuerule.HasNamedCond(o.str("crit", ""))
}

func redisNeedsInfo(o opts) bool {
	return o.has("field") || redisHasNamedRules(o)
}

func redisField(o opts) (*appprofile.Field, bool) {
	return redisProfile().Field(o.str("field", ""))
}

// redisInfo sends INFO and turns its reply into the metrics the value
// rules judge ("app.<field>", and "value" for field=).
func redisInfo(conn net.Conn, br *bufio.Reader, o opts, r Result) Result {
	if _, err := conn.Write(respCommand("INFO")); err != nil {
		return protoFail(r, "INFO", err)
	}
	head, err := readLine(br, lineCap)
	if err != nil {
		return protoFail(r, "INFO", err)
	}
	head = strings.TrimRight(head, "\r\n")
	if strings.HasPrefix(head, "-") {
		reason := ReasonProtoError
		if strings.HasPrefix(head, "-NOPERM") || strings.HasPrefix(head, "-NOAUTH") {
			reason = ReasonAuthError
		}
		return failKeep(r, reason, "Redis refused INFO: %s", strings.TrimPrefix(head, "-"))
	}
	n, err := strconv.Atoi(strings.TrimPrefix(head, "$"))
	if !strings.HasPrefix(head, "$") || err != nil || n < 0 || n > 1<<20 {
		return failKeep(r, ReasonProtoError, "INFO: unexpected reply %q", head)
	}
	body := make([]byte, n+2) // the text and its closing CRLF
	if _, err := io.ReadFull(br, body); err != nil {
		return protoFail(r, "INFO", err)
	}
	p := redisProfile()
	vals, err := p.Read(body[:n], appprofile.Select{})
	if err != nil {
		return failKeep(r, ReasonProtoError, "%s", strings.Replace(err.Error(), "this is not the Redis status page", "this is not Redis INFO", 1))
	}
	if r.Metrics == nil {
		r.Metrics = map[string]float64{}
	}
	for k, x := range vals {
		r.Metrics["app."+k] = x
	}
	if o.has("field") {
		f, ok := redisField(o)
		if ok {
			v, exists := vals[f.Key]
			if !exists {
				return failKeep(r, ReasonAssertFailed, "Redis INFO has no %q (a replica-only field on a master?)", f.Label)
			}
			r.Metrics["value"] = v
			if f.Type == "counter" {
				r.Metrics["value.counter"] = 1
			}
		}
	}
	r.Detail = p.Describe(vals)
	return r
}

// tlsALPN is the protocol list offered in the TLS handshake: gRPC runs
// over HTTP/2, which must be agreed there.
func tlsALPN(o opts) []string {
	if strings.EqualFold(o.str("proto", ""), "grpc") {
		return []string{"h2"}
	}
	return nil
}
