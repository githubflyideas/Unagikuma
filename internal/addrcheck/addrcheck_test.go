package addrcheck

import (
	"strings"
	"testing"
)

func TestCheckClasses(t *testing.T) {
	// Class 3 and ordinary forms: accepted as written.
	for _, h := range []string{
		"10.0.0.1", "0.0.0.0", "255.255.255.255", "::1", "2001:db8::1",
		"fe80::1%eth0", "[fe80::1%eth0]", // IPv6 zone
		"example.com", "example.com.", // trailing dot
		"nas", "router", "printer.local", // single label, mDNS
		"_dmarc.example.com", "under_score.example", // underscore
		"a-b.example-1.com", "switch1", "9lives.example",
		"${env:HOST}", "", // a reference is not judged here
		"fe80::1%25eth0", // malformed zone: another validator's business
		"example..com", "-example.com",
	} {
		if err := Check(h); err != nil {
			t.Errorf("Check(%q) = %v, want nil", h, err)
		}
	}
	// Class 1: impossible, refused with no suggestion.
	for _, h := range []string{
		"10.0.0.256", "256.0.0.1", "1.2.3.4.5", "10.0.0.99999",
		"127.16777216", "192.168.65536", "4294967296", "99999999999999999999",
		"0x100.0.0.1", "10.0.0.256.",
	} {
		err := Check(h)
		if err == nil || !strings.Contains(err.Error(), "is not a valid IP address or host name") {
			t.Errorf("Check(%q) = %v, want impossible-form refusal", h, err)
		}
		if err != nil && strings.Contains(err.Error(), "write ") {
			t.Errorf("Check(%q) = %v, must not guess an address", h, err)
		}
	}
	// Class 2: ambiguous, refused with the plain form suggested.
	for h, want := range map[string]string{
		"010.0.0.1":   "10.0.0.1",
		"10.0.0.01":   "10.0.0.1",
		"0177.0.0.1":  "177.0.0.1", // decimal reading suggested, never octal
		"127.1":       "127.0.0.1",
		"192.168.1":   "192.168.0.1",
		"10.1":        "10.0.0.1",
		"0x7f.0.0.1":  "127.0.0.1",
		"0X7F.1":      "127.0.0.1",
		"2130706433":  "127.0.0.1",
		"3232235521":  "192.168.0.1",
		"0x7f000001":  "127.0.0.1",
		"127.0.1":     "127.0.0.1",
		"010.1":       "10.0.0.1",
		"192.168.257": "192.168.1.1",
		"127.65537":   "127.1.0.1",
	} {
		err := Check(h)
		if err == nil || !strings.Contains(err.Error(), "write "+want+" ") {
			t.Errorf("Check(%q) = %v, want suggestion %s", h, err, want)
		}
	}
}

func TestCheckTarget(t *testing.T) {
	for _, c := range []struct{ typ, target string }{
		{"PING", "10.0.0.256"}, {"TCP", "010.0.0.1:22"}, {"HTTP", "https://127.1/"},
		{"HTTP", "https://10.0.0.256:8443/x"}, {"SMTP", "0x7f.0.0.1"},
		{"DNS", "192.168.1"}, {"DOMAIN", "10.0.0.256"}, {"APP", "127.1:8080"},
		{"UDP", "2130706433:53"}, {"SNMP", "10.0.0.256"},
	} {
		if err := CheckTarget(c.typ, c.target); err == nil {
			t.Errorf("CheckTarget(%s, %q) = nil, want refusal", c.typ, c.target)
		}
	}
	for _, c := range []struct{ typ, target string }{
		{"PING", "nas"}, {"PING", "fe80::1%eth0"}, {"TCP", "[fe80::1%eth0]:22"},
		{"HTTP", "https://[fe80::1%25eth0]/"}, {"HTTP", "https://example.com./"},
		{"HTTP", "https://_dmarc.example.com/"}, {"DOMAIN", "example.com."},
		{"EXEC", "10.0.0.256"},    // a command, not an address
		{"SERVICE", "10.0.0.256"}, // a service name
		{"DOCKER", "10.0.0.256"},  // a container name
		{"PUSH", "-"}, {"MANUAL", ""}, {"COMPOSITE", ""},
		{"PING", "${env:HOST}"}, {"HTTP", "https://${env:HOST}/"},
	} {
		if err := CheckTarget(c.typ, c.target); err != nil {
			t.Errorf("CheckTarget(%s, %q) = %v, want nil", c.typ, c.target, err)
		}
	}
}

func TestLocalHost(t *testing.T) {
	for host, want := range map[string]bool{
		"127.0.0.1": true, "127.0.0.2": true, "0.0.0.0": true, "::1": true, "::": true,
		"::ffff:127.0.0.1": true, "localhost": true, "LOCALHOST.": true, "x.localhost": true,
		"169.254.169.254": true, "100.100.100.200": true, "fd00:ec2::254": true,
		"2130706433": true, "127.1": true, "0x7f.0.0.1": true,
		"192.168.1.1": false, "10.0.0.1": false, "169.254.1.1": false,
		"example.com": false, "nas": false, "fe80::1%eth0": false, "": false,
	} {
		if got := LocalHost(host); got != want {
			t.Errorf("LocalHost(%q) = %v, want %v", host, got, want)
		}
	}
	if ThisMachineHost("169.254.169.254") || !ThisMachineHost("127.0.0.1") {
		t.Error("metadata is not this machine; loopback is")
	}
}

// The container credential endpoints hand out cloud credentials just as
// the instance metadata service does: ECS task roles at 169.254.170.2 and
// EKS Pod Identity at 169.254.170.23 (fd00:ec2::23 over IPv6). The rest of
// link-local stays the user's to check.
func TestContainerCredentialEndpointsAreMetadata(t *testing.T) {
	for _, h := range []string{"169.254.170.2", "169.254.170.23", "fd00:ec2::23", "::ffff:169.254.170.2", "[169.254.170.23]"} {
		if !LocalHost(h) || ThisMachineHost(h) {
			t.Errorf("%s: LocalHost=%v ThisMachineHost=%v, want a metadata address", h, LocalHost(h), ThisMachineHost(h))
		}
	}
	for _, h := range []string{"169.254.170.3", "169.254.1.1", "fe80::1"} {
		if LocalHost(h) {
			t.Errorf("%s counted as metadata or this machine", h)
		}
	}
}
