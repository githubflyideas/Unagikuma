package importer

import (
	"strings"
	"testing"
)

// Display text from another tool is cleaned: no "${" may survive into a
// record, where it would open a reference. The shapes below are plain,
// nested, and split by a character the cleaning itself deletes, and every
// change is named in the report. Legitimate text with a lone $ or { is
// untouched, whitespace alone is not reported, and a shared name is
// reported once.
func TestCleanDisplayText(t *testing.T) {
	res := &Result{}
	for in, want := range map[string]string{
		"${secret:smtp}":    "secret:smtp}",
		"$${{secret:smtp}}": "secret:smtp}}",
		"$$${{{secret:x}}}": "secret:x}}}",
		`$"\{secret:smtp}`:  "secret:smtp}",
		"x ${env:HOME} y":   "x env:HOME} y",
		"price $5":          "price $5",
		"rack $A {east}":    "rack $A {east}",
		"${${secret:x}}":    "secret:x}}",
		`$\{secret:smtp}`:   "secret:smtp}",
		`a $\"{secret:x} b`: "a secret:x} b",
		"$${":               "$",
		"$${{":              "",
		"$ {secret:x}":      "$ {secret:x}",
		"{x}":               "{x}",
	} {
		it := &Item{Status: StatusImported}
		if got := res.clean(it, "title", in); got != want {
			t.Errorf("clean(%q) = %q, want %q", in, got, want)
		}
		if strings.Contains(want, "${") {
			t.Errorf("want %q still carries a reference opening", want)
		}
		changed := want != in
		if changed && it.Status != StatusAttention {
			t.Errorf("clean(%q) changed the text but the item does not say so", in)
		}
		if !changed && it.Status != StatusImported {
			t.Errorf("clean(%q) left the text alone but flagged the item: %+v", in, it)
		}
	}
	it := &Item{Status: StatusImported}
	if got := res.clean(it, "title", "  spaced   out  "); got != "spaced out" || it.Status != StatusImported {
		t.Errorf("whitespace-only change reported: %q %+v", got, it)
	}
	first, second := &Item{Status: StatusImported}, &Item{Status: StatusImported}
	res.cleanShared(first, "group name", "ops ${secret:g}")
	res.cleanShared(second, "group name", "ops ${secret:g}")
	if first.Status != StatusAttention || second.Status != StatusImported {
		t.Errorf("shared name noted on first=%v second=%v, want attention then imported", first.Status, second.Status)
	}
}

func cleanedItems(res *Result) []Item {
	var out []Item
	for _, it := range res.Items {
		if strings.Contains(it.Why, "was cleaned on import") {
			out = append(out, it)
		}
	}
	return out
}

func TestKumaImportCleansDisplayText(t *testing.T) {
	data := []byte(`{"version":"1.23.13","notificationList":[],"monitorList":[
		{"id":1,"name":"Core ${secret:ops}","type":"group","active":1,"interval":60,"notificationIDList":{}},
		{"id":2,"name":"$${{secret:smtp}}","description":"x ${env:HOME} y","type":"http",
		 "url":"https://a.example.com/","method":"GET","interval":60,"retryInterval":30,
		 "maxretries":2,"timeout":48,"active":1,"parent":1,"notificationIDList":{},
		 "tags":[{"name":"env","value":"${secret:tag}"}]},
		{"id":3,"name":"$\"\\{secret:split}","description":"$$${{{secret:x}}}","type":"http",
		 "url":"https://b.example.com/","method":"GET","interval":60,"retryInterval":30,
		 "maxretries":2,"timeout":48,"active":1,"notificationIDList":{}},
		{"id":4,"name":"price $5 rack $A {east}","description":"cost {approx} $5","type":"http",
		 "url":"https://c.example.com/","method":"GET","interval":60,"retryInterval":30,
		 "maxretries":2,"timeout":48,"active":1,"notificationIDList":{}}
	]}`)
	res, err := Kuma(data, nil, Options{File: "kuma.json", Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Text, "${") {
		t.Fatalf("a reference opening survived into the records:\n%s", res.Text)
	}
	_, cfg := apply(t, soaLine, res)
	for _, m := range cfg.Monitors {
		for field, v := range map[string]string{"Title": m.Title, "Description": m.Description, "Group": m.Group} {
			if strings.Contains(v, "${") {
				t.Errorf("%s %s = %q, carries a reference opening", m.Name, field, v)
			}
		}
	}
	// The poisoned monitor: title, description, group and tag value
	// cleaned, each change named on its item.
	var poisoned *Item
	for i := range res.Items {
		if res.Items[i].Source == "$${{secret:smtp}}" {
			poisoned = &res.Items[i]
		}
	}
	if poisoned == nil || poisoned.Status != StatusAttention {
		t.Fatalf("poisoned monitor item: %+v", poisoned)
	}
	for _, want := range []string{"title was cleaned", "description was cleaned", "group name was cleaned", "tag value was cleaned"} {
		if !strings.Contains(poisoned.Why, want) {
			t.Errorf("report lacks %q:\n%s", want, poisoned.Why)
		}
	}
	m := cfg.FindMonitor(poisoned.Name)
	if m == nil || m.Title != "secret:smtp}}" || m.Description != "x env:HOME} y" || m.Group != "Core secret:ops}" {
		t.Fatalf("cleaned monitor: %+v", m)
	}
	if !strings.Contains(m.Opts["tags"], "env:secret:tag}") {
		t.Errorf("tags = %q, want the cleaned tag value", m.Opts["tags"])
	}
	// The split and nested shapes are cleaned and reported too.
	if n := len(cleanedItems(res)); n != 2 {
		t.Errorf("%d items report cleaning, want 2 (the legit monitor is untouched): %+v", n, res.Items)
	}
	// Legitimate text is carried as written, with no note.
	for _, it := range res.Items {
		if it.Source == "price $5 rack $A {east}" {
			if it.Status != StatusImported || strings.Contains(it.Why, "cleaned") {
				t.Errorf("legit monitor was flagged: %+v", it)
			}
			lm := cfg.FindMonitor(it.Name)
			if lm == nil || lm.Title != "price $5 rack $A {east}" || lm.Description != "cost {approx} $5" {
				t.Errorf("legit monitor changed: %+v", lm)
			}
		}
	}
}

func TestNagiosImportCleansDisplayText(t *testing.T) {
	// A Nagios object block ends at "}", so a value there cannot carry
	// a closed reference; the shapes that can exist are the unclosed
	// and quote-split ones. They are cleaned all the same, so no
	// reference opening reaches a record.
	data := []byte(`
define command {
    command_name    check-host-alive
    command_line    $USER1$/check_ping -H $HOSTADDRESS$
}
define command {
    command_name    check_http
    command_line    $USER1$/check_http -I $HOSTADDRESS$
}
define command {
    command_name    check_ssh
    command_line    $USER1$/check_ssh $HOSTADDRESS$
}
define hostgroup {
    hostgroup_name  ops-${secret:g
    alias           Ops
    members         web1
}
define host {
    host_name       web1
    alias           $"{secret:alias
    address         10.0.0.10
    check_command   check-host-alive
    notes           see ${env:HOME
}
define service {
    host_name           web1
    service_description HTTP $${{secret:svc
    check_command       check_http
    notes               price $5
    notes_url           https://example.com/${secret:u
}
define service {
    host_name           web1
    service_description SSH price $5
    check_command       check_ssh
    notes               cost approx $5
}
define service {
    host_name           web1
    service_description Odd plugin
    check_command       check_unknown!${secret:cmd
}
`)
	res, err := Nagios(data, nil, Options{Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	// The placeholder's target is the command itself, kept for the
	// owner to replace; everything else must carry no reference
	// opening. (No credentials are imported here, so the importer
	// itself writes no ${secret:} of its own.)
	for _, rec := range res.Records {
		for _, o := range rec.Opts {
			if strings.Contains(o.Value, "${") {
				t.Errorf("%s option %s = %q, carries a reference opening", rec.Name, o.Key, o.Value)
			}
		}
	}
	_, cfg := apply(t, soaLine, res)
	for _, m := range cfg.Monitors {
		for field, v := range map[string]string{"Title": m.Title, "Description": m.Description, "Group": m.Group} {
			if strings.Contains(v, "${") {
				t.Errorf("%s %s = %q, carries a reference opening", m.Name, field, v)
			}
		}
	}
	notes := strings.Join(res.Notes, "\n")
	for _, want := range []string{"title was cleaned", "description was cleaned", "group name was cleaned"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes lack %q:\n%s", want, notes)
		}
	}
	// Host: alias title and notes description cleaned, group cleaned.
	host := cfg.FindMonitor("web1")
	if host == nil || host.Title != "secret:alias" || host.Description != "see env:HOME" || host.Group != "ops-secret:g" {
		t.Fatalf("cleaned host: %+v", host)
	}
	// The poisoned service: title and description cleaned.
	svcFound := false
	for _, m := range cfg.Monitors {
		if m.Title == "web1 / HTTP secret:svc" {
			svcFound = true
			if m.Description != "price $5 https://example.com/secret:u" {
				t.Errorf("cleaned service description = %q", m.Description)
			}
		}
	}
	if !svcFound {
		t.Errorf("cleaned service title not found:\n%s", res.Text)
	}
	// Legitimate text is carried as written.
	found := false
	for _, m := range cfg.Monitors {
		if strings.HasSuffix(m.Title, "SSH price $5") {
			found = true
			if m.Description != "cost approx $5" {
				t.Errorf("legit description changed: %q", m.Description)
			}
		}
	}
	if !found {
		t.Errorf("legit service title not found:\n%s", res.Text)
	}
}
