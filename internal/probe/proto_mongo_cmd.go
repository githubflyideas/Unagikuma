package probe

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// command= runs one command on MongoDB and judges its reply: that it says
// ok, and what stands at json-path=. Only commands that read are taken, by
// name; MongoDB has no read-only session that would hold the others off.

var mongoCommands = []string{"ping", "hello", "isMaster", "buildInfo", "hostInfo", "connectionStatus", "serverStatus", "dbStats", "collStats", "count", "top", "replSetGetStatus", "balancerStatus"}

// mongoCommand turns command= into a document and names the command.
func mongoCommand(text string) (name string, cmd *bsonDoc, err error) {
	doc, err := filterDocument(text)
	if err != nil {
		return "", nil, errors.New(strings.Replace(strings.Replace(err.Error(), "filter", "command", 1), `{"status":"failed"}`, `{"dbStats":1}`, 1))
	}
	for i, b := 0, doc[4:]; len(b) > 1; i++ {
		t := b[0]
		key, rest, _ := strings.Cut(string(b[1:]), "\x00")
		n, ok := bsonSize(t, []byte(rest))
		if !ok {
			return "", nil, errors.New("command is not valid")
		}
		b = b[1+len(key)+1+n:]
		switch {
		case i == 0:
			at := slices.IndexFunc(mongoCommands, func(c string) bool { return strings.EqualFold(c, key) })
			if at < 0 {
				return "", nil, fmt.Errorf("command %s is not one the check runs (%s)", key, strings.Join(mongoCommands, ", "))
			}
			name = mongoCommands[at]
		case strings.HasPrefix(key, "$") || key == "maxTimeMS":
			return "", nil, fmt.Errorf("command must not set %s: the check sets it", key)
		}
	}
	if name == "" {
		return "", nil, errors.New("command is empty")
	}
	return name, &bsonDoc{b: doc[4 : len(doc)-1]}, nil
}

// command runs command= and judges the reply.
func (m *mongoConn) command(o opts, r Result) Result {
	name, cmd, err := mongoCommand(o.str("command", ""))
	if err != nil {
		return failKeep(r, ReasonConfig, "%v", err)
	}
	reply, res, ok := m.run(name, o.str("database", "admin"), m.limited(cmd), r)
	if !ok {
		if res.Reason == ReasonAuthError {
			return noData(r, "the account may not run %s: %s", name, res.Detail)
		}
		return res
	}
	r.Detail += "; " + name + " ok"
	path := o.str("json-path", "")
	if path == "" {
		return r
	}
	steps, err := parseJSONPath(path)
	if err != nil {
		return failKeep(r, ReasonConfig, "%v", err)
	}
	keys := make([]string, len(steps))
	for i, s := range steps {
		if keys[i] = s.key; s.isIdx {
			keys[i] = strconv.Itoa(s.index)
		}
	}
	t, v, found := bsonWalk(reply, keys)
	if !found {
		return noData(r, "the reply to %s has no %s", name, path)
	}
	got := bsonText(t, v)
	if msg, good := checkJSONValue(got, path, o); !good {
		return failKeep(r, ReasonAssertFailed, "%s: %s", name, msg)
	}
	r.Detail += fmt.Sprintf(", %s = %s", path, oneLine(jsonText(got)))
	n, isNumber := bsonNumber(t, v)
	if !isNumber {
		if rulesSet(o) {
			return noData(r, "%s in the reply to %s is not a number", path, name)
		}
		return r
	}
	if r.Metrics == nil {
		r.Metrics = map[string]float64{}
	}
	r.Metrics["value"] = n
	return r
}

// bsonText is a value in the form checkJSONValue compares.
func bsonText(t byte, v []byte) any {
	if t == 0x08 && len(v) == 1 {
		return v[0] != 0
	}
	if n, ok := bsonNumber(t, v); ok {
		return json.Number(number(n))
	}
	if s, ok := bsonString(t, v); ok {
		return s
	}
	switch {
	case t == 0x0a:
		return nil
	case t == 0x07:
		return hex.EncodeToString(v)
	case t == 0x09 && len(v) == 8:
		return time.UnixMilli(int64(binary.LittleEndian.Uint64(v))).UTC().Format(time.RFC3339)
	case t == 0x03:
		return "a document"
	case t == 0x04:
		return "a list"
	}
	return fmt.Sprintf("a value of type %d", t)
}

func validateMongoCommand(o opts) error {
	if !o.has("command") {
		for _, k := range []string{"json-path", "json-expect", "json-expect-num"} {
			if o.has(k) {
				return fmt.Errorf("%s judges the reply to a command: set command=", k)
			}
		}
		return nil
	}
	if o.has("field") || o.has("collection") {
		return errors.New("use field=, collection= or command=, not two of them: a monitor asks one thing")
	}
	if _, _, err := mongoCommand(o.str("command", "")); err != nil {
		return err
	}
	return validateJSONOpts(o)
}
