package server

import (
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
)

func TestQuickTypes(t *testing.T) {
	used := map[string]bool{}
	for _, c := range []struct{ line, typ, target string }{
		{"icmp 9.9.9.9", "PING", "9.9.9.9"}, {"udp 8.8.8.8:53", "UDP", "8.8.8.8:53"}, {"tcp 12.23.23.23:22", "TCP", "12.23.23.23:22"},
		{"http://1.3.5.7:8080", "HTTP", "http://1.3.5.7:8080"}, {"ping 1.1.1.1", "PING", "1.1.1.1"},
		{"https://pay.example.com name=pay title=支付网关 region=global scope=wan group=payments tags=env:prod,tier:1 policy=default", "HTTP", "https://pay.example.com"},
	} {
		spec, err := quickRecord(c.line, used)
		if err != nil || spec.Type != c.typ || spec.Target != c.target {
			t.Errorf("%s: %+v %v", c.line, spec, err)
		}
		used[spec.Name] = true
	}
	if _, err := quickRecord("ping 1.1.1.1 , udp 8.8.8.8:53", used); err == nil || !strings.Contains(err.Error(), "one target per line") {
		t.Fatalf("two targets on a line: %v", err)
	}
	// Every type the configuration accepts is a type word here too, from
	// config's list rather than a copy that drifts behind a new type.
	for _, typ := range config.MonitorTypes() {
		spec, err := quickRecord(strings.ToLower(typ)+" target.example", map[string]bool{})
		if err != nil || spec.Type != typ {
			t.Errorf("quickRecord(%s …): %+v %v", strings.ToLower(typ), spec, err)
		}
	}
	// The types with no target take none.
	for _, line := range []string{"manual status=down", "push period=5m", "composite members=a,b"} {
		if _, err := quickRecord(line, map[string]bool{}); err != nil {
			t.Errorf("quickRecord(%q): %v", line, err)
		}
	}
}

// The quick-add help shows title="Payment gateway"; a quoted value with a
// space is one option, not a second target.
func TestQuickQuotedTitle(t *testing.T) {
	spec, err := quickRecord(`https://pay.example.com name=pay title="Payment gateway" region=global`, map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	title := ""
	for _, o := range spec.Opts {
		if o.Key == "title" {
			title = o.Value
		}
	}
	if spec.Name != "pay" || spec.Target != "https://pay.example.com" || title != "Payment gateway" {
		t.Fatalf("got %+v", spec)
	}
	if got := quickFields(`  a  "b c"d  e `); strings.Join(got, "|") != `a|"b c"d|e` {
		t.Fatalf("quickFields: %q", got)
	}
}

// Quick-add judges the address form: impossible and ambiguous forms
// are refused per line with the plain form suggested; legitimate
// special forms pass as written.
func TestQuickAddressClasses(t *testing.T) {
	for line, want := range map[string]string{
		"ping 10.0.0.256":  "is not a valid IP address or host name",
		"tcp 010.0.0.1:22": "write 10.0.0.1",
		"https://127.1/":   "write 127.0.0.1",
		"127.1":            "write 127.0.0.1",
		"dns 192.168.1":    "write 192.168.0.1",
		"ping 0x7f.0.0.1":  "write 127.0.0.1",
	} {
		if _, err := quickRecord(line, map[string]bool{}); err == nil ||
			!strings.Contains(err.Error(), want) {
			t.Errorf("quickRecord(%q) error = %v, want %q", line, err, want)
		}
	}
	for _, line := range []string{
		"ping nas", "ping printer.local", "ping example.com.",
		"ping _dmarc.example.com", "ping fe80::1%eth0",
		"tcp [fe80::1%eth0]:22", "https://example.com./",
	} {
		if _, err := quickRecord(line, map[string]bool{}); err != nil {
			t.Errorf("quickRecord(%q): %v", line, err)
		}
	}
}
