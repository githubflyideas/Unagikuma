package config

import (
	"fmt"
	"strings"
	"testing"
)

// Every time and every list a record takes has a lower and an upper bound,
// and a value outside it is refused on its own line, never cut to fit: a
// PUSH period of a nanosecond would schedule without end, a repeat of a
// second would write to somebody all night, and a status page with ten
// thousand windows would compute them for every visitor.
func TestRecordLimits(t *testing.T) {
	many := func(n int, f string) string {
		var l []string
		for i := range n {
			l = append(l, fmt.Sprintf(f, i+1))
		}
		return strings.Join(l, ",")
	}
	const head = "$FILE revision=1 master=a\nc IN CHANNEL log\n"
	for _, c := range []struct {
		rec  string // %s is the value
		good []string
		bad  []string
	}{
		{"m IN TCP h:1 degraded=%s", []string{"0", "1ms", "10m"}, []string{"1ns", "999us", "11m", "3650d", "99999999999999"}},
		{"m IN TCP h:1 retry=%s", []string{"500ms", "15s", "1h"}, []string{"0", "0s", "1ms", "499ms"}},
		{"m IN TCP h:1 timeout=%s", []string{"1s", "30s"}, []string{"0", "0s", "1ns"}},
		{"m IN PUSH period=%s", []string{"1s", "7d", "366d"}, []string{"0", "1ns", "999ms", "367d", "36500d"}},
		{"m IN PUSH period=1h grace=%s", []string{"0", "1s", "30d"}, []string{"31d", "3650d"}},
		{"m IN POLICY chain=c repeat=%s", []string{"0", "1m", "7d"}, []string{"1s", "59s", "8d"}},
		{"m IN POLICY chain=c delay=%s", []string{"0", "30s", "24h"}, []string{"25h", "3650d"}},
		{"m IN POLICY chain=c reopen-window=%s", []string{"0", "24h"}, []string{"25h"}},
		{"m IN POLICY chain=c ack-expire=%s", []string{"0", "1m", "30d"}, []string{"1s", "31d"}},
		{"m IN POLICY chain=c escalate=%s", []string{"1m:c", "30d:c", many(10, "%dh:c")}, []string{"1s:c", "31d:c", many(11, "%dh:c")}},
		{"m IN NODE \"n\" node-timeout=%s", []string{"20s", "24h"}, []string{"1s", "9s", "19s", "25h"}},
		{"$SET cluster.peer-interval=5s cluster.node-timeout=%s", []string{"10s", "1h"}, []string{"9s"}},
		{"$SET cluster.node-timeout=%s", []string{"20s"}, []string{"10s", "19s"}},
		{"$SET cluster.peer-interval=%s", []string{"30s"}, []string{"31s", "5m"}},
		{"m IN STATUSPAGE \"s\" windows=%s", []string{"1h", "24h,7d,30d,90d", "366d", many(10, "%dd")}, []string{"0", "1m", "367d", many(11, "%dd"), "24h,"}},
		{"m IN POLICY chain=" + strings.Repeat("c,", 49) + "%s", []string{"c"}, []string{"c,c"}},
	} {
		for _, v := range c.good {
			if _, _, d := Load("m", fmt.Appendf(nil, head+c.rec+"\n", v), Options{}); HasErrors(d) {
				t.Errorf("%s is refused: %v", fmt.Sprintf(c.rec, v), d)
			}
		}
		for _, v := range c.bad {
			_, _, d := Load("m", fmt.Appendf(nil, head+c.rec+"\n", v), Options{})
			named := false
			for _, x := range d {
				named = named || x.Severity == SevError && x.Pos.Line == 3
			}
			if !named {
				t.Errorf("%s is accepted, or its line is not named: %v", fmt.Sprintf(c.rec, v), d)
			}
		}
	}
}
