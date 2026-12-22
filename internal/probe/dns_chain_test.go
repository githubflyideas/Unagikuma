package probe

import (
	"encoding/binary"
	"strings"
	"sync"
	"testing"
)

// dnsRec is one answer record for dnsServe.
type dnsRec struct {
	name string
	typ  uint16 // 1 A, 5 CNAME
	ttl  uint32
	data string // an IPv4 address or a name
}

func dnsRecBytes(t *testing.T, r dnsRec) []byte {
	t.Helper()
	name, err := encodeName(r.name)
	if err != nil {
		t.Fatal(err)
	}
	var rdata []byte
	if r.typ == 1 {
		var a [4]byte
		for i, p := range strings.Split(r.data, ".") {
			var n int
			for _, c := range p {
				n = n*10 + int(c-'0')
			}
			a[i] = byte(n)
		}
		rdata = a[:]
	} else if rdata, err = encodeName(r.data); err != nil {
		t.Fatal(err)
	}
	b := append(name, 0, byte(r.typ), 0, 1)
	b = binary.BigEndian.AppendUint32(b, r.ttl)
	b = binary.BigEndian.AppendUint16(b, uint16(len(rdata)))
	return append(b, rdata...)
}

// dnsServe answers every query with the records set last.
func dnsServe(t *testing.T) (string, func(...dnsRec)) {
	var mu sync.Mutex
	var recs []dnsRec
	addr := udpServer(t, func(req []byte) []byte {
		mu.Lock()
		defer mu.Unlock()
		resp := append([]byte(nil), req...)
		resp[2] |= 0x80
		binary.BigEndian.PutUint16(resp[6:], uint16(len(recs)))
		for _, r := range recs {
			resp = append(resp, dnsRecBytes(t, r)...)
		}
		return resp
	})
	return addr, func(r ...dnsRec) { mu.Lock(); recs = r; mu.Unlock() }
}

// ttl-min= and ttl-max= bound the TTL of the answers, both ends included.
func TestDNSTTLRange(t *testing.T) {
	addr, set := dnsServe(t)
	spec := map[string]string{"query": "www.example.com", "ttl-min": "60", "ttl-max": "300"}
	for ttl, vote := range map[uint32]Vote{59: VoteFail, 60: VoteOK, 180: VoteOK, 300: VoteOK, 301: VoteFail} {
		set(dnsRec{"www.example.com", 1, ttl, "192.0.2.10"})
		r := run(t, udpSpec(addr, "dns", spec))
		if r.Vote != vote {
			t.Errorf("TTL %d: %s %s", ttl, r.Vote, r.Detail)
		}
		if vote == VoteFail && (r.Reason != ReasonAssertFailed || !strings.Contains(r.Detail, "TTL")) {
			t.Errorf("TTL %d: %s %q", ttl, r.Reason, r.Detail)
		}
		if r.Metrics["dns.ttl_min"] != float64(ttl) {
			t.Errorf("TTL %d: metric %v", ttl, r.Metrics["dns.ttl_min"])
		}
	}
	// Every record counts, not only the first.
	set(dnsRec{"www.example.com", 1, 120, "192.0.2.10"}, dnsRec{"www.example.com", 1, 30, "192.0.2.11"})
	want(t, run(t, udpSpec(addr, "dns", spec)), VoteFail, ReasonAssertFailed)
	for _, bad := range []map[string]string{
		{"query": "a.example", "ttl-min": "-1"},
		{"query": "a.example", "ttl-max": "2147483648"},
		{"query": "a.example", "ttl-min": "300", "ttl-max": "60"},
		{"query": "a.example", "ttl-min": "1m"},
		{"ttl-min": "60"}, // the liveness query has no answers to judge
	} {
		if err := Validate(udpSpec(addr, "dns", bad)); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

// An A query answered by aliases follows them to the A record: at most
// max-cname= of them (default 8), never round a loop, and an alias that
// ends with no A record is no answer.
func TestDNSCNAMEChain(t *testing.T) {
	addr, set := dnsServe(t)
	spec := map[string]string{"query": "www.example.com", "max-cname": "2"}
	a := func(name string) dnsRec { return dnsRec{name, 1, 60, "192.0.2.10"} }
	c := func(name, to string) dnsRec { return dnsRec{name, 5, 60, to} }
	cases := []struct {
		name string
		recs []dnsRec
		vote Vote
		why  string
	}{
		{"direct", []dnsRec{a("www.example.com")}, VoteOK, ""},
		{"one alias", []dnsRec{c("www.example.com", "a.example.net"), a("a.example.net")}, VoteOK, ""},
		{"two aliases", []dnsRec{c("www.example.com", "a.example.net"), c("a.example.net", "b.example.net"), a("b.example.net")}, VoteOK, ""},
		{"three aliases", []dnsRec{c("www.example.com", "a.example.net"), c("a.example.net", "b.example.net"),
			c("b.example.net", "c.example.net"), a("c.example.net")}, VoteFail, "max-cname"},
		{"loop", []dnsRec{c("www.example.com", "a.example.net"), c("a.example.net", "www.example.com")}, VoteFail, "loop"},
		{"no target", []dnsRec{c("www.example.com", "a.example.net")}, VoteFail, "no A record"},
		{"target elsewhere", []dnsRec{c("www.example.com", "a.example.net"), a("other.example.net")}, VoteFail, "no A record"},
	}
	for _, tc := range cases {
		set(tc.recs...)
		r := run(t, udpSpec(addr, "dns", spec))
		if r.Vote != tc.vote || (tc.why != "" && !strings.Contains(r.Detail, tc.why)) {
			t.Errorf("%s: %s %q", tc.name, r.Vote, r.Detail)
		}
	}
	// Without max-cname= an alias with no target still fails.
	set(c("www.example.com", "a.example.net"))
	want(t, run(t, udpSpec(addr, "dns", map[string]string{"query": "www.example.com"})), VoteFail, ReasonAssertFailed)
	// A CNAME query is answered by the alias itself.
	set(c("www.example.com", "a.example.net"))
	want(t, run(t, udpSpec(addr, "dns", map[string]string{"query": "www.example.com", "qtype": "CNAME", "expect": "a.example.net"})), VoteOK, ReasonOK)
	for _, bad := range []string{"-1", "17", "x"} {
		if err := Validate(udpSpec(addr, "dns", map[string]string{"query": "a.example", "max-cname": bad})); err == nil {
			t.Errorf("max-cname=%s accepted", bad)
		}
	}
}
