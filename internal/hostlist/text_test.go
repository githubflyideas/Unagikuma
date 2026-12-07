package hostlist

import (
	"strings"
	"testing"
)

// Text is the cleaning every free-text field of a list passes through on
// its way into a record. Its output must never carry "${": that is the
// opening of a reference the configuration layer resolves, and nothing in
// a list may add one. The cases below are the shapes that used to slip
// past a single removal pass — doubled, nested, and split by a character
// the cleaning itself deletes.
func TestTextNeverLeavesAReferenceOpening(t *testing.T) {
	for in, want := range map[string]string{
		"${secret:smtp}":    "secret:smtp}",
		"$${{secret:smtp}}": "secret:smtp}}",
		"$$${{{secret:x}}}": "secret:x}}}",
		"${${secret:x}}":    "secret:x}}",
		"x ${env:HOME} y":   "x env:HOME} y",
		"$${{env:HOME}}":    "env:HOME}}",
		`$"\{secret:smtp}`:  "secret:smtp}",
		`$\{secret:smtp}`:   "secret:smtp}",
		`$"{secret:smtp}`:   "secret:smtp}",
		`a $\"{secret:x} b`: "a secret:x} b",
		"$${":               "$",
		"$${{":              "",
		"${":                "",
		// Legitimate text: a lone $ or { that forms no reference is
		// kept as written.
		"price $5":         "price $5",
		"cost {approx} $5": "cost {approx} $5",
		"a$b":              "a$b",
		"{x}":              "{x}",
		"$":                "$",
		"{":                "{",
		"$ {secret:x}":     "$ {secret:x}",
		"rack $A {east}":   "rack $A {east}",
		"100$ {net}":       "100$ {net}",
	} {
		got := Text(in, 200)
		if strings.Contains(got, "${") {
			t.Errorf("Text(%q) = %q, still carries a reference opening", in, got)
		}
		if got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

// The same guarantee end to end: a list entry whose name and description
// try to smuggle references produces a host and a monitor whose title
// and description carry none.
func TestParseAndBuildCarryNoReferenceFromListText(t *testing.T) {
	data := []byte(`{"hosts":[{"id":"h1","address":"10.0.0.1",` +
		`"name":"$${{secret:smtp}}","description":"$\"\\{env:HOME}",` +
		`"room":"$${{secret:x}}","group":"dc","type":"ping"}]}`)
	hosts, skipped, err := Parse(data)
	if err != nil || len(hosts) != 1 || len(skipped) != 0 {
		t.Fatalf("Parse = %v hosts, %v skipped, %v", len(hosts), skipped, err)
	}
	h := hosts[0]
	for field, v := range map[string]string{"Name": h.Name, "Description": h.Description, "Room": h.Room} {
		if strings.Contains(v, "${") {
			t.Errorf("Host.%s = %q, carries a reference opening", field, v)
		}
	}
	m, err := Build(Item{Host: h}, Add{Kind: "ping"})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range m.Opts {
		if strings.Contains(o[1], "${secret:") || strings.Contains(o[1], "${env:") {
			t.Errorf("option %s = %q, carries a reference", o[0], o[1])
		}
	}
}
