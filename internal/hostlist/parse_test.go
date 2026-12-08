package hostlist

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestParseKeepsGoodRowsAndReportsBadOnes(t *testing.T) {
	// The five classes of malformed row the 3.4.0 audit probed, plus the
	// missing-field rows: every bad row is reported with its row number,
	// the good rows survive.
	data := []byte(`{"hosts":[
		{"id":"web1","address":"10.0.0.11","device":"server"},
		{"id":"bad id!","address":"10.0.0.12"},
		{"id":"noaddr"},
		{"id":"web1","address":"10.0.0.13"},
		{"id":"urlhost","address":"https://example.com/x"},
		"just a string",
		{"address":"10.0.0.14"},
		{"id":"sw1","address":"switch1.example.com","device":"switch"}
	]}`)
	hosts, skipped, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 2 || hosts[0].ID != "web1" || hosts[1].ID != "sw1" {
		t.Fatalf("hosts = %+v", hosts)
	}
	want := []Skip{
		{Row: 2, ID: "bad id!", Reason: "id must be 1 to 48 letters, digits, _ . - and start with a letter or digit"},
		{Row: 3, ID: "noaddr", Reason: "address is missing"},
		{Row: 4, ID: "web1", Reason: "id appears more than once"},
		{Row: 5, ID: "urlhost", Reason: "address must be an IP address or a host name"},
		{Row: 6, Reason: "not an object"},
		{Row: 7, Reason: "id is missing"},
	}
	if !reflect.DeepEqual(skipped, want) {
		t.Errorf("skipped = %+v\nwant    %+v", skipped, want)
	}
	// Class suggestions ride along for the administrator to choose from.
	if got := hosts[0].Suggest; !reflect.DeepEqual(got, []Add{{Kind: "ping"}, {Kind: "ssh"}}) {
		t.Errorf("server suggest = %+v", got)
	}
	if got := hosts[1].Suggest; !reflect.DeepEqual(got, []Add{{Kind: "ping"}, {Kind: "snmp"}}) {
		t.Errorf("switch suggest = %+v", got)
	}
}

func TestParseRejectsWhatIsNotAHostList(t *testing.T) {
	for _, data := range []string{
		``, `not json`, `[]`, `{"hosts":null}`, `{"hosts":{}}`,
		`{"items":[]}`, `{"hosts":"web1"}`,
	} {
		if _, _, err := Parse([]byte(data)); err == nil {
			t.Errorf("Parse(%q) was accepted", data)
		}
	}
	hosts, skipped, err := Parse([]byte(`{"hosts":[]}`))
	if err != nil || len(hosts) != 0 || len(skipped) != 0 {
		t.Errorf("empty list = %v, %v, %v", hosts, skipped, err)
	}
}

func TestParseHostLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"hosts":[`)
	for i := 0; i <= MaxHosts; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"id":"h%d","address":"10.0.0.1"}`, i)
	}
	b.WriteString(`]}`)
	if _, _, err := Parse([]byte(b.String())); err == nil || !strings.Contains(err.Error(), "more than 5000") {
		t.Errorf("over-limit list error = %v", err)
	}
}

func TestParseRowShapes(t *testing.T) {
	// Non-object rows, and fields of the wrong JSON type, never abort the
	// list: the row is skipped or the field is treated as absent.
	data := []byte(`{"hosts":[
		42, ["web1"], true, null,
		{"id":123,"address":"10.0.0.1"},
		{"id":"web1","address":123},
		{"id":" web2 ","address":" 10.0.0.2 ","name":42,"tags":"prod","port":"22","type":"ssh"}
	]}`)
	hosts, skipped, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 1 || hosts[0].ID != "web2" || hosts[0].Address != "10.0.0.2" {
		t.Fatalf("hosts = %+v", hosts)
	}
	// name/tags of the wrong type are dropped, not fatal; the ssh hint
	// survives its string port (treated as no port, the usual one applies).
	if hosts[0].Name != "" || len(hosts[0].Tags) != 0 {
		t.Errorf("wrong-typed fields kept: %+v", hosts[0])
	}
	if hosts[0].Type != "ssh" || hosts[0].Port != 0 {
		t.Errorf("hint = %q/%d", hosts[0].Type, hosts[0].Port)
	}
	wantReasons := []string{"not an object", "not an object", "not an object", "id is missing",
		"id is missing", "address is missing"}
	if len(skipped) != len(wantReasons) {
		t.Fatalf("skipped = %+v", skipped)
	}
	for i, want := range wantReasons {
		if skipped[i].Row != i+1 || skipped[i].Reason != want {
			t.Errorf("skipped[%d] = %+v, want row %d %q", i, skipped[i], i+1, want)
		}
	}
}

func TestParseDuplicateOnlyCountsAcceptedRows(t *testing.T) {
	// A skipped row does not claim its id: the same id on a later good row
	// is accepted, and only the third occurrence is the duplicate.
	data := []byte(`{"hosts":[
		{"id":"web1","address":"not an address"},
		{"id":"web1","address":"10.0.0.1"},
		{"id":"web1","address":"10.0.0.2"}
	]}`)
	hosts, skipped, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 1 || hosts[0].Address != "10.0.0.1" {
		t.Fatalf("hosts = %+v", hosts)
	}
	if len(skipped) != 2 || skipped[1].Reason != "id appears more than once" {
		t.Errorf("skipped = %+v", skipped)
	}
}

func TestParseSkipIDIsCleaned(t *testing.T) {
	// The id echoed in a skip report is cleaned like any other text, so a
	// hostile id cannot smuggle syntax into the report.
	data := []byte(`{"hosts":[{"id":"bad\"${secret:x}","address":"10.0.0.1"}]}`)
	_, skipped, err := Parse(data)
	if err != nil || len(skipped) != 1 {
		t.Fatalf("skipped = %+v, %v", skipped, err)
	}
	if strings.ContainsAny(skipped[0].ID, "\"$") || strings.Contains(skipped[0].ID, "${") {
		t.Errorf("skip id not cleaned: %q", skipped[0].ID)
	}
}

func TestParseCleansAndCapsFields(t *testing.T) {
	long := strings.Repeat("n", 300)
	data := []byte(fmt.Sprintf(`{"hosts":[{
		"id":"web1","address":"10.0.0.1",
		"name":%q,"description":"a \"quoted\" ${secret:x} desc",
		"device":"SERVER","room":"DC 1 / Rack A","group":"prod eu",
		"tags":[" prod ","bad tag!","eu:west","a","b","c","d","e","f","g","h","i","j"]
	}]}`, long))
	hosts, skipped, err := Parse(data)
	if err != nil || len(hosts) != 1 || len(skipped) != 0 {
		t.Fatalf("hosts=%+v skipped=%+v err=%v", hosts, skipped, err)
	}
	h := hosts[0]
	if len([]rune(h.Name)) != 120 {
		t.Errorf("name not cut to 120 runes: %d", len([]rune(h.Name)))
	}
	if h.Description != "a quoted secret:x} desc" {
		t.Errorf("description = %q", h.Description)
	}
	if h.Device != "server" {
		t.Errorf("device = %q, want lower-cased", h.Device)
	}
	if h.Room != "DC-1--Rack-A" {
		t.Errorf("room token = %q", h.Room)
	}
	if h.Group != "" {
		t.Errorf("group with a space kept: %q", h.Group)
	}
	// Invalid tag dropped, the rest trimmed and capped at ten.
	wantTags := []string{"prod", "eu:west", "a", "b", "c", "d", "e", "f", "g", "h"}
	if !reflect.DeepEqual(h.Tags, wantTags) {
		t.Errorf("tags = %v, want %v", h.Tags, wantTags)
	}
}

func TestParseDeviceAndGroup(t *testing.T) {
	data := []byte(`{"hosts":[
		{"id":"a","address":"10.0.0.1","device":"core switch","group":"prod-eu"},
		{"id":"b","address":"10.0.0.2","device":"ups","group":"生产"},
		{"id":"c","address":"10.0.0.3","device":"printer"}
	]}`)
	hosts, _, err := Parse(data)
	if err != nil || len(hosts) != 3 {
		t.Fatalf("hosts=%+v err=%v", hosts, err)
	}
	// A device that is not one token is dropped, and with it the suggestion.
	if hosts[0].Device != "" || len(hosts[0].Suggest) != 0 {
		t.Errorf("spaced device kept: %+v", hosts[0])
	}
	if hosts[0].Group != "prod-eu" || hosts[1].Group != "生产" {
		t.Errorf("groups = %q, %q", hosts[0].Group, hosts[1].Group)
	}
	// An unknown class is kept as the device but suggests nothing; the
	// suggestion is an empty list, never null.
	if hosts[1].Device != "ups" || hosts[1].Suggest == nil || len(hosts[1].Suggest) != 0 {
		t.Errorf("unknown class = %+v", hosts[1])
	}
	if got := hosts[2].Suggest; !reflect.DeepEqual(got, []Add{{Kind: "ping"}}) {
		t.Errorf("printer suggest = %+v", got)
	}
}

func TestParseTypeHint(t *testing.T) {
	cases := []struct {
		row         string
		wantType    string
		wantPort    int
		wantSuggest []Add
	}{
		// A usable hint wins over the device class.
		{`{"id":"a","address":"10.0.0.1","device":"server","type":"https","port":8443}`,
			"https", 8443, []Add{{Kind: "https", Port: 8443}}},
		// The hint is case-insensitive; no port means the usual one.
		{`{"id":"a","address":"10.0.0.1","type":"SSH"}`,
			"ssh", 0, []Add{{Kind: "ssh"}}},
		{`{"id":"a","address":"10.0.0.1","type":"tcp","port":5432}`,
			"tcp", 5432, []Add{{Kind: "tcp", Port: 5432}}},
		{`{"id":"a","address":"10.0.0.1","type":"snmp"}`,
			"snmp", 0, []Add{{Kind: "snmp"}}},
		// An unusable hint (tcp without a port, a port out of range, a port
		// on a kind that takes none, an unknown kind) falls back to the
		// device class instead of failing the row.
		{`{"id":"a","address":"10.0.0.1","device":"server","type":"tcp"}`,
			"", 0, []Add{{Kind: "ping"}, {Kind: "ssh"}}},
		{`{"id":"a","address":"10.0.0.1","device":"server","type":"ssh","port":70000}`,
			"", 0, []Add{{Kind: "ping"}, {Kind: "ssh"}}},
		{`{"id":"a","address":"10.0.0.1","device":"server","type":"ssh","port":-1}`,
			"", 0, []Add{{Kind: "ping"}, {Kind: "ssh"}}},
		{`{"id":"a","address":"10.0.0.1","device":"printer","type":"ping","port":5}`,
			"", 0, []Add{{Kind: "ping"}}},
		{`{"id":"a","address":"10.0.0.1","device":"printer","type":"snmp","port":161}`,
			"", 0, []Add{{Kind: "ping"}}},
		{`{"id":"a","address":"10.0.0.1","device":"printer","type":"carrier-pigeon"}`,
			"", 0, []Add{{Kind: "ping"}}},
	}
	for _, c := range cases {
		hosts, skipped, err := Parse([]byte(`{"hosts":[` + c.row + `]}`))
		if err != nil || len(hosts) != 1 || len(skipped) != 0 {
			t.Fatalf("%s: hosts=%+v skipped=%+v err=%v", c.row, hosts, skipped, err)
		}
		h := hosts[0]
		if h.Type != c.wantType || h.Port != c.wantPort || !reflect.DeepEqual(h.Suggest, c.wantSuggest) {
			t.Errorf("%s: type/port/suggest = %q/%d/%+v, want %q/%d/%+v",
				c.row, h.Type, h.Port, h.Suggest, c.wantType, c.wantPort, c.wantSuggest)
		}
	}
}

func TestValidID(t *testing.T) {
	for _, id := range []string{"a", "web1", "a.b-c_d", "9lives", strings.Repeat("a", 48)} {
		if !ValidID(id) {
			t.Errorf("ValidID(%q) = false", id)
		}
	}
	for _, id := range []string{"", "-web", ".web", "_web", "web server", "web/server",
		"wéb", strings.Repeat("a", 49)} {
		if ValidID(id) {
			t.Errorf("ValidID(%q) = true", id)
		}
	}
}

func TestValidAddress(t *testing.T) {
	for _, s := range []string{"10.0.0.1", "192.168.1.254", "::1", "2001:db8::1",
		"example.com", "switch1", "a", "a-b.example-1.com", "under_score.example",
		// Legitimate special forms a user may really mean.
		"fe80::1%eth0", "example.com.", "printer.local", "nas",
		"_dmarc.example.com"} {
		if !ValidAddress(s) {
			t.Errorf("ValidAddress(%q) = false", s)
		}
	}
	for _, s := range []string{"", "https://example.com", "example.com/path",
		"example.com:8080", "user@example.com", "exa mple.com", "example..com",
		"-example.com", "example-.com.",
		// Impossible and ambiguous forms are refused, with the plain
		// form suggested where there is one (see addrcheck).
		"10.0.0.256", "1.2.3.4.5", "010.0.0.1", "127.1", "0x7f.0.0.1",
		"2130706433",
		strings.Repeat("a", 254)} {
		if ValidAddress(s) {
			t.Errorf("ValidAddress(%q) = true", s)
		}
	}
}

func TestValidGroup(t *testing.T) {
	for _, s := range []string{"prod", "prod-eu.1_a", "生产", strings.Repeat("g", 40)} {
		if !ValidGroup(s) {
			t.Errorf("ValidGroup(%q) = false", s)
		}
	}
	for _, s := range []string{"", "prod eu", "prod/eu", "-prod", strings.Repeat("g", 41)} {
		if ValidGroup(s) {
			t.Errorf("ValidGroup(%q) = true", s)
		}
	}
}

func TestToken(t *testing.T) {
	for in, want := range map[string]string{
		"Rack A":                "Rack-A",
		"  DC 1  ":              "DC-1",
		"room/101":              "room101",
		"a:b.c_d-e":             "a:b.c_d-e",
		"!!!":                   "",
		"-leading":              "",
		"":                      "",
		strings.Repeat("r", 50): strings.Repeat("r", 40),
		"trailing space ":       "trailing-space",
	} {
		if got := Token(in); got != want {
			t.Errorf("Token(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClassesReturnsACopy(t *testing.T) {
	got := Classes()
	if !reflect.DeepEqual(got["switch"], []string{"ping", "snmp"}) ||
		!reflect.DeepEqual(got["server"], []string{"ping", "ssh"}) ||
		!reflect.DeepEqual(got["printer"], []string{"ping"}) {
		t.Fatalf("Classes = %v", got)
	}
	got["switch"][0] = "mutated"
	got["new"] = []string{"x"}
	again := Classes()
	if again["switch"][0] != "ping" || len(again) != len(got)-1 {
		t.Errorf("Classes shares state with the package: %v", again)
	}
	// Every suggested kind is a kind the administrator can actually choose.
	for class, kinds := range again {
		for _, k := range kinds {
			if _, ok := kindOf(k); !ok {
				t.Errorf("class %s suggests unknown kind %q", class, k)
			}
		}
	}
}

// Address forms are judged in three classes and the row's reason says
// which: impossible forms refused plainly, ambiguous forms refused
// with the plain address suggested, legitimate special forms kept.
func TestParseAddressClasses(t *testing.T) {
	data := []byte(`{"hosts":[
		{"id":"typo","address":"10.0.0.256"},
		{"id":"short","address":"127.1"},
		{"id":"padded","address":"010.0.0.1"},
		{"id":"zone","address":"fe80::1%eth0"},
		{"id":"dot","address":"example.com."},
		{"id":"nas1","address":"nas"}
	]}`)
	hosts, skipped, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 3 || hosts[0].ID != "zone" || hosts[1].ID != "dot" || hosts[2].ID != "nas1" {
		t.Fatalf("hosts = %+v", hosts)
	}
	want := []Skip{
		{Row: 1, ID: "typo", Reason: `"10.0.0.256" is not a valid IP address or host name`},
		{Row: 2, ID: "short", Reason: `"127.1" can be read more than one way; write 127.0.0.1 if that is the address you mean`},
		{Row: 3, ID: "padded", Reason: `"010.0.0.1" can be read more than one way; write 10.0.0.1 if that is the address you mean`},
	}
	if !reflect.DeepEqual(skipped, want) {
		t.Errorf("skipped = %+v\nwant    %+v", skipped, want)
	}
}
