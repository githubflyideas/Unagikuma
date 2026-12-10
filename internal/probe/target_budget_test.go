package probe

import (
	"strings"
	"testing"
	"time"
)

func load(host string, bytes, attempts int, every time.Duration) Load {
	return Load{Host: host, Bytes: bytes, Attempts: attempts, Interval: every, Nodes: 1}
}

// Each monitor is within its own limit, together they are an attack on one host.
func TestTargetBytesBudget(t *testing.T) {
	var ls []Load
	for i := 0; i < 6; i++ {
		ls = append(ls, load("db.example.net", 28560, 1, 2*time.Second)) // 14 KiB/s each, under the 16 KiB/s of one
	}
	errs := CheckTargetLoads(ls)
	var over []int
	for i, e := range errs {
		if e != nil {
			over = append(over, i)
		}
	}
	if len(over) == 0 || over[0] != 4 { // 4 x 14 KiB = 56 KiB fits in 64 KiB; the fifth does not
		t.Fatalf("monitors over the host budget: %v (errors %v)", over, errs)
	}
	if !strings.Contains(errs[over[0]].Error(), "db.example.net") {
		t.Errorf("the error does not name the host: %v", errs[over[0]])
	}
}

func TestTargetRunsBudget(t *testing.T) {
	var ls []Load
	for i := 0; i < 130; i++ {
		ls = append(ls, load("api.example.net", 0, 1, time.Second)) // a small request each second
	}
	errs := CheckTargetLoads(ls)
	first := -1
	for i, e := range errs {
		if e != nil {
			first = i
			break
		}
	}
	if first != MaxTargetRunsPerSecond {
		t.Errorf("first refused at %d, want %d", first, MaxTargetRunsPerSecond)
	}
}

func TestTargetBudgetExemptionsAndNodes(t *testing.T) {
	var ls []Load
	for i := 0; i < 300; i++ {
		ls = append(ls, load("127.0.0.1", 0, 1, time.Second), load("localhost", 0, 1, time.Second), load("::1", 0, 1, time.Second))
	}
	for _, e := range CheckTargetLoads(ls) {
		if e != nil {
			t.Fatalf("this machine is not a victim: %v", e)
		}
	}
	// A disabled monitor sends nothing.
	d := load("h.example.net", 0, 1, time.Second)
	d.Disabled = true
	var many []Load
	for i := 0; i < 300; i++ {
		many = append(many, d)
	}
	for _, e := range CheckTargetLoads(many) {
		if e != nil {
			t.Fatalf("a disabled monitor counted: %v", e)
		}
	}
	// Every node that checks sends: 60 monitors from 2 nodes are 120 runs a second.
	var two []Load
	for i := 0; i < 60; i++ {
		l := load("n.example.net", 0, 1, time.Second)
		l.Nodes = 2
		two = append(two, l)
	}
	over := 0
	for i, e := range CheckTargetLoads(two) {
		if e != nil {
			over = i + 1
		}
	}
	if over != 51 { // 50 monitors x 2 nodes = 100 a second fit; the 51st does not
		t.Errorf("two nodes: first refused monitor %d, want 51", over)
	}
	// A lower rate on many hosts is nobody's problem.
	var spread []Load
	for i := 0; i < 400; i++ {
		spread = append(spread, load("h"+string(rune('a'+i%26))+string(rune('a'+i/26))+".example.net", 0, 1, time.Second))
	}
	for _, e := range CheckTargetLoads(spread) {
		if e != nil {
			t.Fatalf("one monitor per host refused: %v", e)
		}
	}
}
