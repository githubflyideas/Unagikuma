package probe

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/githubflyideas/unagikuma/internal/valuerule"
)

// SNMP checks that read numbers: one OID (any version, v3 included), a
// network port found by its name (port=), or a temperature sensor found by
// its name (sensor=). A port or sensor is looked up by name once with
// GETNEXT and remembered; every round then GETs only its few values, and
// the name is read back each time so a renumbered device is noticed.

const (
	oidIfDescr       = "1.3.6.1.2.1.2.2.1.2"
	oidIfSpeed       = "1.3.6.1.2.1.2.2.1.5"
	oidIfAdmin       = "1.3.6.1.2.1.2.2.1.7"
	oidIfOper        = "1.3.6.1.2.1.2.2.1.8"
	oidIfInOctets    = "1.3.6.1.2.1.2.2.1.10"
	oidIfOutOctets   = "1.3.6.1.2.1.2.2.1.16"
	oidIfName        = "1.3.6.1.2.1.31.1.1.1.1"
	oidIfHCIn        = "1.3.6.1.2.1.31.1.1.1.6"
	oidIfHCOut       = "1.3.6.1.2.1.31.1.1.1.10"
	oidIfHighSpeed   = "1.3.6.1.2.1.31.1.1.1.15"
	oidIfAlias       = "1.3.6.1.2.1.31.1.1.1.18"
	oidEntName       = "1.3.6.1.2.1.47.1.1.1.1.7"
	oidEntSensorType = "1.3.6.1.2.1.99.1.1.1.1"
	oidEntSensorScl  = "1.3.6.1.2.1.99.1.1.1.2"
	oidEntSensorPrec = "1.3.6.1.2.1.99.1.1.1.3"
	oidEntSensorVal  = "1.3.6.1.2.1.99.1.1.1.4"
	// Vendor temperature tables, indexed like the entity table (Huawei,
	// H3C) or with their own names (Cisco).
	oidHuaweiTemp    = "1.3.6.1.4.1.2011.5.25.31.1.1.1.1.11"
	oidH3CTemp       = "1.3.6.1.4.1.25506.2.6.1.1.1.1.12"
	oidCiscoTempName = "1.3.6.1.4.1.9.9.13.1.3.1.2"
	oidCiscoTempVal  = "1.3.6.1.4.1.9.9.13.1.3.1.3"
)

// snmpProfiles are the temperature sources sensor= can read.
var snmpProfiles = map[string]bool{"entity": true, "huawei": true, "h3c": true, "cisco": true}

// maxLookup bounds a name lookup: GETNEXT steps through one column.
const maxLookup = 1024

// snmpView names who is asking: the same device lists its interfaces and
// sensors differently to another community or user (a view, a context).
func snmpView(o opts) string {
	return o.str("version", "2c") + "/" + o.str("community", "") + "/" + o.str("user", "") + "/" + o.str("context", "")
}

// snmpIndexes remembers where a port or sensor was found, per device. It
// is a cache: targets and names change over a long run, so it is bounded,
// and a dropped entry only means the next check looks the index up again.
var snmpIndexes = indexCache{max: 4096}

type indexCache struct {
	mu  sync.Mutex
	max int
	m   map[string]string
}

func (c *indexCache) Load(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[key]
	return v, ok
}

func (c *indexCache) Store(key, idx string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]string{}
	}
	if _, ok := c.m[key]; !ok && len(c.m) >= c.max {
		clear(c.m)
	}
	c.m[key] = idx
}

func (c *indexCache) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, key)
}

func validateSNMPValues(o opts) error {
	v := o.str("version", "2c")
	if v == "3" {
		if o.str("user", "") == "" {
			return errors.New("SNMPv3 needs user=")
		}
		switch a := o.str("auth", ""); a {
		case "", "md5", "sha", "sha1", "sha256", "sha512":
			if a != "" && len(o.str("auth-pass", "")) < 8 && !strings.HasPrefix(o.str("auth-pass", ""), "${") {
				return errors.New("auth-pass must be at least 8 characters")
			}
		default:
			return errors.New("auth must be md5, sha, sha256 or sha512")
		}
		switch p := o.str("priv", ""); p {
		case "":
		case "des", "aes", "aes128":
			if o.str("auth", "") == "" {
				return errors.New("priv= needs auth=: SNMPv3 encrypts only authenticated messages")
			}
			if len(o.str("priv-pass", "")) < 8 && !strings.HasPrefix(o.str("priv-pass", ""), "${") {
				return errors.New("priv-pass must be at least 8 characters")
			}
		default:
			return errors.New("priv must be des or aes")
		}
	}
	if v != "3" { // an account that is not used would read as one that is
		for _, k := range []string{"user", "auth", "auth-pass", "priv", "priv-pass"} {
			if o.has(k) {
				return fmt.Errorf("%s needs version=3: SNMPv%s signs in with a community", k, v)
			}
		}
	}
	if o.has("port") && o.has("sensor") {
		return errors.New("port= and sensor= cannot be used together")
	}
	if o.has("if-index") {
		if !o.has("port") {
			return errors.New("if-index= goes with port=")
		}
		if n, err := strconv.Atoi(o.str("if-index", "")); err != nil || n < 1 || n > math.MaxInt32 {
			return errors.New("if-index must be a whole number from 1 to 2147483647")
		}
	}
	if p := o.str("profile", ""); p != "" && !snmpProfiles[p] {
		return errors.New("profile must be entity, huawei, h3c or cisco")
	}
	if o.has("profile") && !o.has("sensor") {
		return errors.New("profile= goes with sensor=")
	}
	return nil
}

// usesSNMPClient reports whether a spec needs the multi-value client.
func usesSNMPClient(o opts) bool {
	return o.str("version", "2c") == "3" || o.has("port") || o.has("sensor")
}

func runSNMPValues(ctx context.Context, p udpPlan, o opts) Result {
	c, r, ok := newSNMPClient(ctx, p, o)
	if !ok {
		return r
	}
	defer c.Close()
	var res Result
	switch {
	case o.has("port"):
		res = snmpPort(ctx, c, p, o)
	case o.has("sensor"):
		res = snmpSensor(ctx, c, p, o)
	default:
		res = snmpOID(ctx, c, o)
	}
	res.Latency = c.lat
	if res.Evidence == nil {
		res.Evidence = newEvidence(c.u.peer, c.masked(c.req), c.masked(c.resp))
	}
	if res.Metrics == nil {
		res.Metrics = map[string]float64{}
	}
	res.Metrics["latency_ms"] = ms(c.lat)
	return res
}

// snmpFail turns a client error into a result.
func snmpFail(c *snmpClient, err error, o opts) Result {
	var auth snmpAuthFailed
	if errors.As(err, &auth) {
		return Result{Vote: VoteFail, Reason: ReasonAuthError, Detail: "SNMPv3: " + auth.why}
	}
	if errors.Is(err, errNotOurs) || strings.Contains(err.Error(), "error-status") || strings.Contains(err.Error(), "malformed") {
		return Result{Vote: VoteFail, Reason: ReasonProtoError, Detail: err.Error()}
	}
	hint := "check the community string and the agent's ACL"
	if c.version == 3 {
		hint = "check the user, passwords and security level, and the agent's ACL"
	}
	return udpFail(c.u, err, c.masked(c.req), o, hint)
}

func snmpOID(ctx context.Context, c *snmpClient, o opts) Result {
	oid := o.str("oid", sysUpTime)
	vbs, err := c.get(ctx, oid)
	if err != nil {
		return snmpFail(c, err, o)
	}
	if len(vbs) == 0 {
		return Result{Vote: VoteFail, Reason: ReasonProtoError, Detail: "empty varbind list"}
	}
	res := Result{Metrics: map[string]float64{}}
	snmpJudge(&res, oid, vbs[0].Value, o)
	return res
}

// snmpJudge reads one value into res (its numbers for the value rules) and
// judges it against expect= and expect-num=. Both paths that read an OID
// (v1/v2c and the client) use it, so they cannot drift apart.
//
// A text is matched by containing expect=; a number is not text: expect=
// must be that number exactly (10 does not match 100), and a comparison
// is expect-num=. A counter (Counter32 and Counter64) only ever grows, so
// the value rules judge its rate and not its total.
func snmpJudge(res *Result, oid string, e berElem, o opts) {
	text, num, isNum, missing := snmpValue(e)
	if isNum {
		res.Metrics["snmp.value"], res.Metrics["value"] = num, num
		if n, ok := snmpCounter(e); ok {
			valuerule.SetCounter(res.Metrics, "value", n)
			res.Metrics["value.counter"] = 1
		}
	}
	res.Vote, res.Reason, res.Detail = VoteOK, ReasonOK, oid+" = "+text
	fail := func(format string, args ...any) {
		res.Vote, res.Reason, res.Detail = VoteFail, ReasonAssertFailed, fmt.Sprintf(format, args...)
	}
	if missing {
		res.Vote, res.Reason = VoteFail, ReasonAssertFailed
		return
	}
	var checks []func() (string, bool)
	if exp := o.str("expect", ""); exp != "" {
		checks = append(checks, func() (string, bool) {
			if isNum {
				want, err := strconv.ParseFloat(strings.TrimSpace(exp), 64)
				if err != nil {
					return fmt.Sprintf("%s = %s is a number: expect= must be that number (use expect-num= to compare), got %q", oid, text, exp), false
				}
				if want != num {
					return fmt.Sprintf("%s = %s, expected %s", oid, text, exp), false
				}
				return "", true
			}
			if !strings.Contains(text, exp) {
				return fmt.Sprintf("%s = %q does not contain %q", oid, text, exp), false
			}
			return "", true
		})
	}
	if expNum := o.str("expect-num", ""); expNum != "" {
		ne, nerr := parseNumExpect(expNum)
		if nerr != nil {
			fail("expect-num: %v", nerr)
			return
		}
		checks = append(checks, func() (string, bool) {
			if !isNum || !ne.match(num) {
				return fmt.Sprintf("%s = %s, expected %s", oid, text, ne), false
			}
			return "", true
		})
	}
	extra, anyMatch, perr := parseAssertions(assertSNMP, o)
	if perr != nil {
		fail("%v", perr)
		return
	}
	for _, a := range extra {
		a := a
		checks = append(checks, func() (string, bool) {
			return evalSNMPAssertion(a, oid, text, num, isNum)
		})
	}
	if msg, ok := combineChecks(anyMatch, checks); !ok {
		fail("%s", msg)
	}
}

// snmpLookup finds the index of the row of column whose text is name:
// exactly (ignoring case), else the only row containing it. The whole
// column is read, so that two rows with the name are found: then the name
// alone cannot pick one (a snmpSameName error). dup lists the rows that contain
// the name when more than one does and none is it exactly.
func snmpLookup(ctx context.Context, c *snmpClient, column, name string) (idx string, dup []string, err error) {
	want := strings.ToLower(name)
	var exact, partial []string
	oid := column
	for i := 0; i < maxLookup; i++ {
		vb, err := c.next(ctx, oid)
		if err != nil {
			return "", nil, err
		}
		if !strings.HasPrefix(vb.OID, column+".") {
			break // past the column
		}
		oid = vb.OID
		text, _, _, missing := snmpValue(vb.Value)
		if missing {
			break
		}
		idx := strings.TrimPrefix(vb.OID, column+".")
		got := strings.ToLower(strings.TrimSpace(text))
		if got == want {
			exact = append(exact, idx)
		} else if strings.Contains(got, want) {
			partial = append(partial, idx)
		}
	}
	switch {
	case len(exact) == 1:
		return exact[0], nil, nil
	case len(exact) > 1:
		return "", nil, snmpSameName(exact)
	case len(partial) == 1:
		return partial[0], nil, nil
	}
	return "", partial, nil
}

// snmpSameName: two rows have exactly the name looked up.
type snmpSameName []string

func (s snmpSameName) Error() string { return "the name is on more than one row" }

// snmpAmbiguous is the result for a name more than one port answers to.
func snmpAmbiguous(name string, idx []string) Result {
	return Result{Vote: VoteAbstain, Reason: ReasonNoData, Detail: fmt.Sprintf(
		"%q matches more than one port (ifIndex %s): set if-index= to the one to watch", name, shortList(idx))}
}

// shortList joins the first few indexes.
func shortList(idx []string) string {
	if len(idx) > 8 {
		idx = append(idx[:8:8], "…")
	}
	return strings.Join(idx, ", ")
}

func snmpPort(ctx context.Context, c *snmpClient, p udpPlan, o opts) Result {
	name := o.str("port", "")
	key := "port|" + snmpView(o) + "|" + p.host + "|" + strconv.Itoa(p.port) + "|" + name
	idx, cached := "", false
	fixed := o.str("if-index", "") // set by hand: read there, never looked up
	if v, ok := snmpIndexes.Load(key); ok && fixed == "" {
		idx, cached = v, true
	}
	for attempt := 0; attempt < 2; attempt++ {
		if fixed != "" {
			idx = fixed
		} else if idx == "" {
			var dup []string
			for _, col := range []string{oidIfName, oidIfDescr, oidIfAlias} {
				var found []string
				var err error
				idx, found, err = snmpLookup(ctx, c, col, name)
				if same, ok := err.(snmpSameName); ok {
					return snmpAmbiguous(name, same)
				}
				if err != nil {
					return snmpFail(c, err, o)
				}
				if idx != "" {
					break
				}
				if dup == nil && len(found) > 1 {
					dup = found // part of several names, and no exact one anywhere
				}
			}
			if idx == "" && dup != nil {
				return snmpAmbiguous(name, dup)
			}
			if idx == "" {
				return Result{Vote: VoteFail, Reason: ReasonAssertFailed, Detail: fmt.Sprintf("no port named %q on this device", name)}
			}
			snmpIndexes.Store(key, idx)
		}
		oids := []string{oidIfName + "." + idx, oidIfDescr + "." + idx, oidIfHCIn + "." + idx, oidIfHCOut + "." + idx, oidIfHighSpeed + "." + idx,
			oidIfOper + "." + idx, oidIfAdmin + "." + idx, oidIfInOctets + "." + idx, oidIfOutOctets + "." + idx, oidIfSpeed + "." + idx}
		if fixed != "" {
			oids = append(oids, oidIfAlias+"."+idx)
		}
		vbs, err := c.get(ctx, oids...)
		if err != nil {
			return snmpFail(c, err, o)
		}
		val := map[string]berElem{}
		for _, vb := range vbs {
			val[strings.TrimSuffix(vb.OID, "."+idx)] = vb.Value
		}
		str := func(col string) string { s, _, _, _ := snmpValue(val[col]); return strings.TrimSpace(s) }
		num := func(col string) (float64, bool) {
			_, n, ok, missing := snmpValue(val[col])
			return n, ok && !missing
		}
		if fixed != "" {
			got := str(oidIfName)
			if _, _, _, missing := snmpValue(val[oidIfName]); missing || val[oidIfName].tag == 0 {
				return Result{Vote: VoteFail, Reason: ReasonAssertFailed, Detail: fmt.Sprintf("no port with ifIndex %s on this device", idx)}
			}
			if !strings.EqualFold(got, name) && !strings.EqualFold(str(oidIfDescr), name) && !strings.EqualFold(str(oidIfAlias), name) {
				return Result{Vote: VoteFail, Reason: ReasonAssertFailed, Detail: fmt.Sprintf("ifIndex %s is %q now, not %q", idx, got, name)}
			}
		}
		// Renumbered (a reboot, a new card): look the name up again.
		if cached && attempt == 0 && !strings.EqualFold(str(oidIfName), name) && !strings.EqualFold(str(oidIfDescr), name) {
			snmpIndexes.Delete(key)
			idx = ""
			continue
		}
		m := map[string]float64{}
		in, okIn := snmpCounter(val[oidIfHCIn])
		out, okOut := snmpCounter(val[oidIfHCOut])
		if !okIn || !okOut { // 32-bit counters on old devices
			in, okIn = snmpCounter(val[oidIfInOctets])
			out, okOut = snmpCounter(val[oidIfOutOctets])
		}
		if okIn && okOut { // whole, for an exact rate
			valuerule.SetCounter(m, "if.in_octets", in)
			valuerule.SetCounter(m, "if.out_octets", out)
		}
		if hs, ok := num(oidIfHighSpeed); ok && hs > 0 {
			m["if.speed_bps"] = hs * 1e6
		} else if sp, ok := num(oidIfSpeed); ok && sp > 0 && sp < math.MaxUint32 {
			m["if.speed_bps"] = sp
		}
		oper, _ := num(oidIfOper)
		admin, _ := num(oidIfAdmin)
		m["if.oper"], m["if.admin"] = oper, admin
		res := Result{Vote: VoteOK, Reason: ReasonOK, Metrics: m}
		label := name + " (ifIndex " + idx + ")"
		switch {
		case admin == 2:
			res.Detail = label + " is shut down by an administrator"
		case oper != 1:
			res.Vote, res.Reason, res.Detail = VoteFail, ReasonAssertFailed, fmt.Sprintf("%s is %s", label, operName(oper))
		default:
			res.Detail = label + " is up"
			if sp := m["if.speed_bps"]; sp > 0 {
				res.Detail += fmt.Sprintf(", %s", speedText(sp))
			}
		}
		return res
	}
	return Result{Vote: VoteFail, Reason: ReasonAssertFailed, Detail: fmt.Sprintf("no port named %q on this device", name)}
}

// snmpCounter reads a Counter32 or Counter64 as the whole number it is;
// one longer than its type holds is no counter.
func snmpCounter(e berElem) (uint64, bool) {
	size := map[byte]int{0x41: 4, 0x46: 8}[e.tag]
	b := e.body
	if len(b) > size && b[0] == 0 {
		b = b[1:] // the sign byte of a value with its top bit set
	}
	if size == 0 || len(b) == 0 || len(b) > size {
		return 0, false
	}
	return berUint(b), true
}

func operName(v float64) string {
	return map[float64]string{1: "up", 2: "down", 3: "testing", 4: "unknown", 5: "dormant", 6: "not present", 7: "lower layer down"}[v]
}

func speedText(bps float64) string {
	switch {
	case bps >= 1e9:
		return strconv.FormatFloat(bps/1e9, 'f', -1, 64) + " Gbps"
	case bps >= 1e6:
		return strconv.FormatFloat(bps/1e6, 'f', -1, 64) + " Mbps"
	}
	return strconv.FormatFloat(bps, 'f', -1, 64) + " bps"
}

func snmpSensor(ctx context.Context, c *snmpClient, p udpPlan, o opts) Result {
	name, profile := o.str("sensor", ""), o.str("profile", "entity")
	nameCol := oidEntName
	if profile == "cisco" {
		nameCol = oidCiscoTempName
	}
	key := "sensor|" + profile + "|" + snmpView(o) + "|" + p.host + "|" + strconv.Itoa(p.port) + "|" + name
	idx := ""
	if v, ok := snmpIndexes.Load(key); ok {
		idx = v
	} else {
		found, dup, err := snmpLookup(ctx, c, nameCol, name)
		if same, ok := err.(snmpSameName); ok {
			dup = same
		} else if err != nil {
			return snmpFail(c, err, o)
		}
		if len(dup) > 1 {
			return Result{Vote: VoteAbstain, Reason: ReasonNoData, Detail: fmt.Sprintf(
				"%q matches more than one sensor (index %s): give its full name", name, shortList(dup))}
		}
		if idx = found; idx == "" {
			return Result{Vote: VoteFail, Reason: ReasonAssertFailed, Detail: fmt.Sprintf("no sensor named %q on this device", name)}
		}
		snmpIndexes.Store(key, idx)
	}
	var oids []string
	switch profile {
	case "huawei":
		oids = []string{oidHuaweiTemp + "." + idx}
	case "h3c":
		oids = []string{oidH3CTemp + "." + idx}
	case "cisco":
		oids = []string{oidCiscoTempVal + "." + idx}
	default:
		oids = []string{oidEntSensorVal + "." + idx, oidEntSensorScl + "." + idx, oidEntSensorPrec + "." + idx, oidEntSensorType + "." + idx}
	}
	vbs, err := c.get(ctx, oids...)
	if err != nil {
		return snmpFail(c, err, o)
	}
	nums := make([]float64, len(vbs))
	for i, vb := range vbs {
		_, n, ok, missing := snmpValue(vb.Value)
		if !ok || missing {
			snmpIndexes.Delete(key) // look it up again next round
			return Result{Vote: VoteFail, Reason: ReasonAssertFailed, Detail: fmt.Sprintf("sensor %q gave no reading (%s)", name, vb.OID)}
		}
		nums[i] = n
	}
	v := nums[0]
	if profile == "entity" {
		// value × 10^(3·(scale−9)) ÷ 10^precision (ENTITY-SENSOR-MIB).
		v = v * math.Pow(10, 3*(nums[1]-9)) / math.Pow(10, nums[2])
	}
	return Result{Vote: VoteOK, Reason: ReasonOK, Detail: fmt.Sprintf("%s = %s °C", name, strconv.FormatFloat(v, 'f', -1, 64)),
		Metrics: map[string]float64{"value": v}}
}
