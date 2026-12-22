package probe

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"
)

func TestHTTPMultiAssertions(t *testing.T) {
	body := []byte(`{"status":"degraded","count":12,"msg":"all nodes ready","meta":{"my key":"v2"}}`)

	// All match (default AND) across multiple JSON paths and quoted key with space.
	o := opts{
		"assert.1": `json $.status ne down`,
		"assert.2": `json $.count num >=10`,
		"assert.3": `json $.msg contains nodes ready`,
		"assert.4": `json $.msg not-contains fatal`,
		"assert.5": `json $.meta["my key"] eq v2`,
		"assert.6": `json $.status exists`,
	}
	if err := validateHTTP("https://example.com/health", o); err != nil {
		t.Fatalf("validateHTTP: %v", err)
	}
	res := httpAssertions(ok("HTTP 200"), o, 200, body)
	if res.Vote != VoteOK {
		t.Fatalf("expected OK, got %+v", res)
	}

	// Failing one term under default all fails.
	oFail := opts{
		"assert.1": "contains degraded",
		"assert.2": "not-contains ready",
	}
	if res := httpAssertions(ok("HTTP 200"), oFail, 200, body); res.Vote != VoteFail {
		t.Fatalf("expected fail under all, got %+v", res)
	}

	// Switching to assert-match=any succeeds when at least one matches.
	oFail["assert-match"] = "any"
	if res := httpAssertions(ok("HTTP 200"), oFail, 200, body); res.Vote != VoteOK {
		t.Fatalf("expected OK under any, got %+v", res)
	}

	// primaryJSONPath feeds numeric metric "value" for warn=/crit= even without json-path=.
	oMetric := opts{
		"assert.1": "json $.count num >0",
		"warn":     "<5 or >10",
	}
	if err := validateHTTP("https://example.com/health", oMetric); err != nil {
		t.Fatalf("validateHTTP warn with assert json: %v", err)
	}
	res = httpAssertions(ok("HTTP 200"), oMetric, 200, body)
	if res.Vote != VoteOK || res.Metrics["value"] != 12 {
		t.Fatalf("expected value=12, got %+v", res)
	}

	// Invalid assertion configurations are rejected.
	for _, bad := range []opts{
		{"assert.0": "contains ok"},
		{"assert.7": "contains ok"},
		{"assert.foo": "contains ok"},
		{"assert-match": "xor", "assert.1": "contains ok"},
		{"assert-match": "any"},
		{"assert.1": "bogus ok"},
		{"assert.1": "json $.a exists extra"},
		{"assert.1": "json $.a regex [unclosed"},
		{"app": "metrics", "assert.1": "contains ok"},
	} {
		if err := validateHTTP("https://example.com/", bad); err == nil {
			t.Errorf("expected error for %v", bad)
		}
	}
}

func TestRawAssertionsAndTCPRead(t *testing.T) {
	// Both expect and expect-hex are checked (expect-hex no longer shadows expect).
	chk := rawCheck(opts{"expect": "OK", "expect-hex": "0d0a"})
	if _, ok := chk([]byte("ERR\r\n")); ok {
		t.Fatal("expect=OK was shadowed by expect-hex")
	}
	if _, ok := chk([]byte("OK\r\n")); !ok {
		t.Fatal("both expect and expect-hex should match")
	}
	// UDP rawDepth upgrades to L2 when assert.* is set.
	if d := rawDepth(opts{"assert.1": "contains PONG"}); d != "L2" {
		t.Fatalf("rawDepth = %s, want L2", d)
	}
	if err := validateUDP(Spec{Type: "UDP", Target: "127.0.0.1:9999"}, opts{"expect": "none", "assert.1": "contains x"}); err == nil {
		t.Fatal("expected error combining expect=none with assert.1")
	}
	if err := validateTCP("127.0.0.1:6379", opts{"proto": "redis", "assert.1": "contains PONG"}); err == nil {
		t.Fatal("expected error using assert.1 on proto TCP check")
	}

	// Live TCP server returning "+OK ready\r\n" then closing.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("+OK ready\r\n"))
			_ = c.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	rOK := runTCP(ctx, Spec{Type: "TCP", Target: ln.Addr().String(), Opts: map[string]string{
		"assert.1": "contains +OK",
		"assert.2": "not-contains ERR",
	}})
	if rOK.Vote != VoteOK {
		t.Fatalf("TCP negative assertion OK case failed: %+v", rOK)
	}
	rFail := runTCP(ctx, Spec{Type: "TCP", Target: ln.Addr().String(), Opts: map[string]string{
		"assert.1": "not-contains ready",
	}})
	if rFail.Vote != VoteFail {
		t.Fatalf("TCP negative assertion fail case passed: %+v", rFail)
	}
}

func TestSNMPAssertionsAndRedisNamedCond(t *testing.T) {
	// SNMP text & numeric assertions with OR.
	res := Result{Metrics: map[string]float64{}}
	elem := berElem{tag: berOctets, body: []byte("Linux router 6.8")}
	o := opts{
		"assert-match": "any",
		"assert.1":     "contains FreeBSD",
		"assert.2":     "contains Linux",
	}
	snmpJudge(&res, "1.3.6.1.2.1.1.1.0", elem, o)
	if res.Vote != VoteOK {
		t.Fatalf("SNMP OR failed: %+v", res)
	}
	// Missing OID still fails even when assertion is not-contains.
	miss := berElem{tag: 0x80}
	resMiss := Result{Metrics: map[string]float64{}}
	snmpJudge(&resMiss, "1.3.6.1.2.1.1.1.0", miss, opts{"assert.1": "not-contains bad"})
	if resMiss.Vote != VoteFail {
		t.Fatalf("SNMP missing OID passed not-contains: %+v", resMiss)
	}
	if err := validateSNMP(opts{"port": "Gi0/1", "assert.1": "contains up"}); err == nil {
		t.Fatal("expected error using assert.1 on SNMP port= check")
	}

	// Redis named multi-field condition no longer requires a dummy field=.
	if err := validateTCP("127.0.0.1:6379", opts{"proto": "redis", "crit": "connected_clients>100 and used_memory>1GB"}); err != nil {
		t.Fatalf("Redis named cond without field= rejected: %v", err)
	}
	// Redis bare limit without field= is still rejected.
	if err := validateTCP("127.0.0.1:6379", opts{"proto": "redis", "crit": ">100"}); err == nil {
		t.Fatal("Redis bare limit without field= should fail")
	}
}

func TestLegacyMixedWithIndexedAssertions(t *testing.T) {
	body := []byte(`{"status":"ok","code":200,"note":"healthy cluster"}`)

	// HTTP: legacy keyword combined with indexed JSON & not-contains under all and any.
	mixAll := opts{
		"keyword":  "healthy",
		"assert.1": "not-contains panic",
		"assert.2": "json $.code num ==200",
	}
	if err := validateHTTP("https://example.com/", mixAll); err != nil {
		t.Fatalf("validateHTTP mixed: %v", err)
	}
	if res := httpAssertions(ok("HTTP 200"), mixAll, 200, body); res.Vote != VoteOK {
		t.Fatalf("expected mixed all OK, got %+v", res)
	}
	mixAny := opts{
		"keyword":      "missing-word",
		"assert-match": "any",
		"assert.1":     "json $.status eq ok",
	}
	if res := httpAssertions(ok("HTTP 200"), mixAny, 200, body); res.Vote != VoteOK {
		t.Fatalf("expected mixed any OK, got %+v", res)
	}
	mixAny["assert.1"] = "json $.status eq down"
	if res := httpAssertions(ok("HTTP 200"), mixAny, 200, body); res.Vote != VoteFail {
		t.Fatalf("expected mixed any Fail when none match, got %+v", res)
	}

	// Raw: legacy expect mixed with assert.* under any and all.
	chkAny := rawCheck(opts{"expect": "NOPE", "assert-match": "any", "assert.1": "hex 0d0a"})
	if _, matched := chkAny([]byte("hello\r\n")); !matched {
		t.Fatal("raw mixed legacy expect + assert.1 hex under any should match")
	}
	chkAll := rawCheck(opts{"expect": "hello", "assert.1": "regex [0-9]+", "assert.2": "not-contains err"})
	if _, matched := chkAll([]byte("hello 42")); !matched {
		t.Fatal("raw mixed all should match")
	}
	if _, matched := chkAll([]byte("hello 42 err")); matched {
		t.Fatal("raw mixed all should fail when not-contains hits")
	}

	// SNMP: legacy text expect mixed with indexed not-contains under any/all.
	elem := berElem{tag: berOctets, body: []byte("Ubuntu 24.04 LTS")}
	rOK := Result{Metrics: map[string]float64{}}
	snmpJudge(&rOK, "1.3.6.1.2.1.1.1.0", elem, opts{"expect": "Debian", "assert-match": "any", "assert.1": "contains Ubuntu"})
	if rOK.Vote != VoteOK {
		t.Fatalf("SNMP mixed any should pass, got %+v", rOK)
	}
}

func TestTCPReplyCapAndNegativeEarlyStop(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Bytes past tcpReplyCap (4096) are not read or matched.
	payload := append(bytes.Repeat([]byte("A"), 4096), []byte("TAIL_MARKER BAD_WORD")...)
	addrCap := startMockTCP(t, func(c net.Conn) {
		_, _ = c.Write(payload)
	})
	rBeyond := runTCP(ctx, Spec{Type: "TCP", Target: addrCap, Opts: map[string]string{
		"assert.1": "contains TAIL_MARKER",
	}})
	if rBeyond.Vote != VoteFail {
		t.Fatalf("expected bytes past 4096 cap not to match, got %+v", rBeyond)
	}
	rNegBeyond := runTCP(ctx, Spec{Type: "TCP", Target: addrCap, Opts: map[string]string{
		"assert.1": "not-contains BAD_WORD",
	}})
	if rNegBeyond.Vote != VoteOK {
		t.Fatalf("expected BAD_WORD past 4096 cap to be ignored, got %+v", rNegBeyond)
	}

	// Under default match=all, hitting a forbidden substring fails immediately without waiting for peer EOF.
	release := make(chan struct{})
	defer close(release)
	addrStall := startMockTCP(t, func(c net.Conn) {
		_, _ = c.Write([]byte("FATAL error occurred\r\n"))
		<-release
	})
	start := time.Now()
	shortCtx, shortCancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer shortCancel()
	rEarly := runTCP(shortCtx, Spec{Type: "TCP", Target: addrStall, Opts: map[string]string{
		"assert.1": "not-contains FATAL",
	}})
	if rEarly.Vote != VoteFail {
		t.Fatalf("expected early Fail on FATAL, got %+v", rEarly)
	}
	if elapsed := time.Since(start); elapsed > 700*time.Millisecond {
		t.Fatalf("negative assertion waited %v instead of failing early", elapsed)
	}
}

func TestUDPRawLoopbackAssertions(t *testing.T) {
	addr := startMockUDP(t, func(pc net.PacketConn, peer net.Addr, pkt []byte) {
		if string(pkt) == "PING" {
			_, _ = pc.WriteTo([]byte("PONG status=ok\r\n"), peer)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// All assertions match over live UDP loopback.
	rOK := runUDP(ctx, Spec{Type: "UDP", Target: addr, Opts: map[string]string{
		"send":       "PING",
		"retransmit": "0",
		"assert.1":   "contains PONG",
		"assert.2":   "not-contains fail",
		"assert.3":   "hex 0d0a",
		"assert.4":   "regex status=(ok|ready)",
	}})
	if rOK.Vote != VoteOK {
		t.Fatalf("expected UDP raw multi-assert OK, got %+v", rOK)
	}

	// Failing not-contains fails the probe.
	shortCtx, shortCancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer shortCancel()
	rFail := runUDP(shortCtx, Spec{Type: "UDP", Target: addr, Opts: map[string]string{
		"send":       "PING",
		"retransmit": "0",
		"assert.1":   "not-contains status=ok",
	}})
	if rFail.Vote != VoteFail {
		t.Fatalf("expected UDP raw not-contains Fail, got %+v", rFail)
	}

	// assert-match=any succeeds when one assertion matches.
	rAny := runUDP(ctx, Spec{Type: "UDP", Target: addr, Opts: map[string]string{
		"send":         "PING",
		"retransmit":   "0",
		"assert-match": "any",
		"assert.1":     "contains MISSING",
		"assert.2":     "contains PONG",
	}})
	if rAny.Vote != VoteOK {
		t.Fatalf("expected UDP raw any OK, got %+v", rAny)
	}

	// Legacy expect is not shadowed by expect-hex on UDP raw either.
	shortCtx2, shortCancel2 := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer shortCancel2()
	rShadow := runUDP(shortCtx2, Spec{Type: "UDP", Target: addr, Opts: map[string]string{
		"send":       "PING",
		"retransmit": "0",
		"expect":     "WRONG",
		"expect-hex": "0d0a",
	}})
	if rShadow.Vote != VoteFail {
		t.Fatalf("expected UDP expect=WRONG not shadowed by expect-hex, got %+v", rShadow)
	}
}

func TestSNMPNumericAndRegexAssertions(t *testing.T) {
	numElem := berElem{tag: berInt, body: []byte{42}}
	for _, tc := range []struct {
		expr string
		want Vote
	}{
		{"num >=40", VoteOK},
		{"num <40", VoteFail},
		{"num =42", VoteOK},
		{"num !=42", VoteFail},
		{"eq 42", VoteOK},
		{"ne 99", VoteOK},
		{"contains 4", VoteOK},
		{"not-contains 2", VoteFail},
	} {
		r := Result{Metrics: map[string]float64{}}
		snmpJudge(&r, "1.3.6.1.4.1.9999.1.0", numElem, opts{"assert.1": tc.expr})
		if r.Vote != tc.want {
			t.Errorf("SNMP assert %q on 42: got %v, want %v (%s)", tc.expr, r.Vote, tc.want, r.Detail)
		}
	}

	strElem := berElem{tag: berOctets, body: []byte("Linux 6.8.12")}
	rRe := Result{Metrics: map[string]float64{}}
	snmpJudge(&rRe, "1.3.6.1.2.1.1.1.0", strElem, opts{"assert.1": `regex ^Linux [0-9]+\.[0-9]+`})
	if rRe.Vote != VoteOK {
		t.Fatalf("SNMP regex should pass, got %+v", rRe)
	}

	for _, bad := range []opts{
		{"assert.1": "regex [bad"},
		{"sensor": "CPU", "assert.1": "num >50"},
	} {
		if err := validateSNMP(bad); err == nil {
			t.Errorf("expected validateSNMP error for %v", bad)
		}
	}
}

func TestAssertionsFailClosed(t *testing.T) {
	// Bad hex / pattern / operator never silently drop the check.
	for _, o := range []opts{
		{"expect-hex": "zz"},
		{"expect-regex": "[unclosed"},
		{"assert.1": "bogus ok"},
		{"assert.1": "hex zz"},
		{"assert-match": "xor", "assert.1": "contains ok"},
	} {
		if _, _, err := buildRawChecks(o); err == nil {
			t.Errorf("buildRawChecks(%v) = nil error, want fail-closed", o)
		}
		if _, ok := rawCheck(o)([]byte("ok")); ok {
			t.Errorf("rawCheck(%v) passed, want fail-closed", o)
		}
	}
	if res := httpAssertions(ok("HTTP 200"), opts{"assert.1": "bogus ok"}, 200, []byte("ok")); res.Vote != VoteFail {
		t.Fatalf("HTTP unknown op passed: %+v", res)
	}
	if res := httpAssertions(ok("HTTP 200"), opts{"keyword-regex": "[unclosed"}, 200, []byte("ok")); res.Vote != VoteFail {
		t.Fatalf("HTTP bad regex passed: %+v", res)
	}
	res := Result{Metrics: map[string]float64{}}
	snmpJudge(&res, "1.2.3", berElem{tag: berOctets, body: []byte("Linux")}, opts{"assert.1": "bogus Linux"})
	if res.Vote != VoteFail {
		t.Fatalf("SNMP unknown op passed: %+v", res)
	}
	if _, ok := evalHTTPAssertion(assertion{op: "bogus", arg: "x"}, []byte("x")); ok {
		t.Fatal("evalHTTPAssertion unknown op passed")
	}
	if _, ok := evalSNMPAssertion(assertion{op: "bogus", arg: "x"}, "1.2.3", "x", 0, false); ok {
		t.Fatal("evalSNMPAssertion unknown op passed")
	}
	// expect-hex is contains, not prefix: bytes may sit anywhere.
	chk := rawCheck(opts{"expect-hex": "0d0a"})
	if _, ok := chk([]byte("banner\r\nmore")); !ok {
		t.Fatal("expect-hex should match anywhere in the reply")
	}
}

func TestTCPAnyNotContainsEarlyExitAndSendOnly(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 64)
				_, _ = c.Read(buf)
				_, _ = c.Write([]byte("+OK ready\r\n"))
				// Hold the connection open: the check must not wait for EOF/timeout.
				time.Sleep(3 * time.Second)
			}(c)
		}
	}()
	// any + not-contains: the positive match settles it at once.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	r := runTCP(ctx, Spec{Type: "TCP", Target: ln.Addr().String(), Opts: map[string]string{
		"send": "PING\r\n", "assert-match": "any",
		"assert.1": "contains +OK", "assert.2": "not-contains ERR",
	}})
	if r.Vote != VoteOK {
		t.Fatalf("any+not-contains: %+v", r)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("any+not-contains waited %v, want early exit", time.Since(start))
	}
	// Send-only: no assertion, no waiting for a reply.
	start = time.Now()
	r = runTCP(ctx, Spec{Type: "TCP", Target: ln.Addr().String(), Opts: map[string]string{"send": "PING\r\n"}})
	if r.Vote != VoteOK {
		t.Fatalf("send-only: %+v", r)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("send-only waited %v, want no read", time.Since(start))
	}
}
