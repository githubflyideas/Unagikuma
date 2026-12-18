package probe

import (
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/valuerule"
)

// Two ports with the same name cannot be told apart by name: the check is
// unknown and says which indexes match, never silently the first one.
// if-index= picks one, and checks it still has that name.
func TestSNMPPortDuplicateName(t *testing.T) {
	mib := switchMIB()
	mib[oidIfName+".5"] = tlv(berOctets, []byte("Gi0/7"))
	mib[oidIfName+".6"] = tlv(berOctets, []byte("Gi0/7"))
	for _, i := range []string{".5", ".6"} {
		mib[oidIfHCIn+i], mib[oidIfHCOut+i] = counter64(1), counter64(1)
		mib[oidIfOper+i], mib[oidIfAdmin+i], mib[oidIfHighSpeed+i] = berInteger(1), berInteger(1), berInteger(1000)
	}
	a := &mibAgent{mib: mib, community: "ro"}
	addr := a.serve(t)
	spec := func(extra ...string) Spec {
		o := map[string]string{"community": "ro", "port": "Gi0/7"}
		for i := 0; i+1 < len(extra); i += 2 {
			o[extra[i]] = extra[i+1]
		}
		return udpSpec(addr, "snmp", o)
	}
	r := run(t, spec())
	want(t, r, VoteAbstain, ReasonNoData)
	if !strings.Contains(r.Detail, "ifIndex 5, 6") || !strings.Contains(r.Detail, "if-index=") {
		t.Fatalf("detail %q", r.Detail)
	}
	r = run(t, spec("if-index", "6"))
	if r.Vote != VoteOK || !strings.Contains(r.Detail, "ifIndex 6") {
		t.Fatalf("if-index=6: %+v", r)
	}
	// The index holds another port now: not this one.
	r = run(t, spec("if-index", "2"))
	want(t, r, VoteFail, ReasonAssertFailed)
	if !strings.Contains(r.Detail, `"Gi0/2"`) {
		t.Fatalf("renamed index: %q", r.Detail)
	}
	// The index is gone.
	want(t, run(t, spec("if-index", "9")), VoteFail, ReasonAssertFailed)
	// Several partial matches are as ambiguous as two equal names.
	r = run(t, udpSpec(addr, "snmp", map[string]string{"community": "ro", "port": "Gi0"}))
	want(t, r, VoteAbstain, ReasonNoData)
	for _, bad := range []string{"0", "-1", "2147483648", "x"} {
		if err := Validate(spec("if-index", bad)); err == nil {
			t.Errorf("if-index=%s accepted", bad)
		}
	}
	if err := Validate(udpSpec(addr, "snmp", map[string]string{"community": "ro", "if-index": "3"})); err == nil {
		t.Error("if-index= without port= accepted")
	}
}

// A 64-bit counter reaches the value rules whole, so the rate between
// 2^53 and 2^53+3 is 3, not 4.
func TestSNMPPortCounter64Exact(t *testing.T) {
	mib := switchMIB()
	mib[oidIfHCIn+".2"] = counter64(9007199254740995)
	a := &mibAgent{mib: mib, community: "ro"}
	r := run(t, udpSpec(a.serve(t), "snmp", map[string]string{"community": "ro", "port": "Gi0/2"}))
	want(t, r, VoteOK, ReasonOK)
	if r.Metrics["if.in_octets.hi"] != 2097152 || r.Metrics["if.in_octets.lo"] != 3 {
		t.Fatalf("metrics %v", r.Metrics)
	}
	// And the same for an OID read as the value.
	mib2 := switchMIB()
	mib2["1.3.6.1.4.1.9.9.9.1"] = counter64(9007199254740995)
	a2 := &mibAgent{mib: mib2, community: "ro"}
	r = run(t, udpSpec(a2.serve(t), "snmp", map[string]string{"community": "ro", "oid": "1.3.6.1.4.1.9.9.9.1"}))
	if r.Metrics["value.lo"] != 3 || r.Metrics["value.counter"] != 1 {
		t.Fatalf("oid metrics %v", r.Metrics)
	}
	m := map[string]float64{}
	valuerule.SetCounter(m, "x", 9007199254740995)
	if m["x.hi"] != r.Metrics["value.hi"] {
		t.Fatal("probe and value rules split a counter differently")
	}
}

// A counter longer than its type is not read as one.
func TestSNMPCounterLength(t *testing.T) {
	for _, c := range []struct {
		e  berElem
		ok bool
		v  uint64
	}{
		{berElem{0x46, []byte{0, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}}, true, 1<<64 - 1},
		{berElem{0x46, []byte{1, 0, 0, 0, 0, 0, 0, 0, 0}}, false, 0},
		{berElem{0x41, []byte{0, 0xff, 0xff, 0xff, 0xff}}, true, 1<<32 - 1},
		{berElem{0x41, []byte{1, 0, 0, 0, 0}}, false, 0},
		{berElem{0x41, nil}, false, 0},
		{berElem{0x42, []byte{1}}, false, 0}, // a gauge is no counter
	} {
		if v, ok := snmpCounter(c.e); ok != c.ok || v != c.v {
			t.Errorf("% x: %d %v", c.e.body, v, ok)
		}
	}
}
