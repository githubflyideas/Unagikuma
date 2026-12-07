package hostlist

import (
	"strings"
	"testing"
)

func TestTextRemovesWhatCouldBecomeSyntax(t *testing.T) {
	for in, want := range map[string]string{
		"a\nb":                 "a b",
		`say "hi" \ there`:     "say hi there",
		"x ${secret:smtp} y":   "x secret:smtp} y",
		"  spaced   out  ":     "spaced out",
		strings.Repeat("é", 9): "ééé",
	} {
		max := 200
		if strings.HasPrefix(in, "é") {
			max = 3
		}
		if got := Text(in, max); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMaskKeepsOnlyWhereItPoints(t *testing.T) {
	if got := Mask("https://dcasset.example.com:8443/export/SECRET?t=1"); got != "https://dcasset.example.com:8443/…" {
		t.Errorf("Mask = %q", got)
	}
}

func TestRefusedAddresses(t *testing.T) {
	for _, u := range []string{"http://127.0.0.1/", "http://[::1]/", "http://169.254.169.254/", "http://0.0.0.0/", "http://100.100.100.200/", "ftp://10.0.0.1/", "http://u:p@10.0.0.1/"} {
		if _, err := Fetch(t.Context(), u, Auth{}); err == nil {
			t.Errorf("%s was fetched", u)
		}
	}
}

func TestNames(t *testing.T) {
	for _, c := range []struct {
		a    Add
		want string
	}{{Add{Kind: "ping"}, "h-ping"}, {Add{Kind: "snmp"}, "h-snmp"}, {Add{Kind: "ssh"}, "h-ssh-22"}, {Add{Kind: "https"}, "h-https-443"}, {Add{Kind: "tcp", Port: 5432}, "h-tcp-5432"}} {
		if got, _, err := Name("h", c.a); err != nil || got != c.want {
			t.Errorf("Name(%+v) = %q, %v", c.a, got, err)
		}
	}
	if _, _, err := Name("h", Add{Kind: "tcp"}); err == nil {
		t.Error("tcp without a port")
	}
}
