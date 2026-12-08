// Package hostlist reads a list of hosts handed over by another system and
// turns the kinds of checks an administrator chose into monitor records.
//
// The list is data: only the fields below are read, text is cleaned, and
// the records are built here, so nothing in a list can add a record type,
// an option or a reference to a secret.
package hostlist

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/githubflyideas/unagikuma/internal/addrcheck"
)

const (
	MaxHosts = 5000
	MaxBytes = 2 << 20
	// DefaultGroup holds the monitors of a list that names none.
	DefaultGroup = "dcasset"
)

// Host is one host of a list, as cleaned.
type Host struct {
	ID          string   `json:"id"`
	Address     string   `json:"address"`
	Name        string   `json:"name,omitempty"`
	Device      string   `json:"device,omitempty"`
	Description string   `json:"description,omitempty"`
	Room        string   `json:"room,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Group       string   `json:"group,omitempty"`
	Type        string   `json:"type,omitempty"`
	Port        int      `json:"port,omitempty"`
	// Suggest is what to check, from the list's own hint or the device class.
	Suggest []Add `json:"suggest"`
}

// Add is one kind of check for a host.
type Add struct {
	Kind   string `json:"kind"`
	Port   int    `json:"port,omitempty"`
	Secret string `json:"secret,omitempty"`
}

// Skip is a row of the list that was left out, and why.
type Skip struct {
	Row    int    `json:"row"`
	ID     string `json:"id,omitempty"`
	Reason string `json:"reason"`
}

// Kind is a kind of check the administrator can choose.
type Kind struct {
	Key  string `json:"key"`
	Port int    `json:"port,omitempty"` // the usual port; 0: none
	// NeedsPort: the port must be given (tcp).
	NeedsPort bool `json:"needs_port,omitempty"`
	// NeedsSecret: a secret names the credential (snmp).
	NeedsSecret bool `json:"needs_secret,omitempty"`
}

// Kinds are the checks a list can be turned into.
var Kinds = []Kind{
	{Key: "ping"},
	{Key: "ssh", Port: 22},
	{Key: "tcp", NeedsPort: true},
	{Key: "http", Port: 80},
	{Key: "https", Port: 443},
	{Key: "snmp", NeedsSecret: true},
}

func kindOf(key string) (Kind, bool) {
	for _, k := range Kinds {
		if k.Key == key {
			return k, true
		}
	}
	return Kind{}, false
}

// classSuggest is what each device class is usually checked with. A class
// not here, or none, has no suggestion: the administrator chooses.
var classSuggest = map[string][]string{
	"switch":   {"ping", "snmp"},
	"router":   {"ping", "snmp"},
	"firewall": {"ping", "snmp"},
	"server":   {"ping", "ssh"},
	"printer":  {"ping"},
}

var (
	idRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,47}$`)
	hostRe  = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_-]{0,61}[A-Za-z0-9_])?(\.[A-Za-z0-9_]([A-Za-z0-9_-]{0,61}[A-Za-z0-9_])?)*$`)
	tagRe   = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}_.:-]{0,39}$`)
	groupRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}_.-]{0,39}$`)
)

// Classes returns the checks suggested for each device class.
func Classes() map[string][]string {
	out := make(map[string][]string, len(classSuggest))
	for k, v := range classSuggest {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// ValidID says whether id can be the first part of a monitor name.
func ValidID(id string) bool { return idRe.MatchString(id) }

// ValidAddress says whether s is an IP address or a host name (and nothing
// else: no scheme, path, port, credentials, spaces). A zone
// (fe80::1%eth0), a trailing dot and an underscore name are addresses a
// user may really mean; a form that cannot work (10.0.0.256) or that
// other systems read differently (127.1) is not.
func ValidAddress(s string) bool { return addressError(s) == nil }

// addressError is why s is not a usable address, or nil. The message
// names the input and suggests the plain form where there is one, so
// the import report can carry it as the row's reason.
func addressError(s string) error {
	if err := addrcheck.Check(s); err != nil {
		return err
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return nil
	}
	if len(s) <= 253 && hostRe.MatchString(strings.TrimSuffix(s, ".")) && !strings.Contains(s, "..") {
		return nil
	}
	return errors.New("address must be an IP address or a host name")
}

// ValidGroup says whether s can be a monitor group.
func ValidGroup(s string) bool { return groupRe.MatchString(s) }

// Text cleans free text for a record: control characters, quotes,
// backslashes and "${" (a reference) are removed, and it is cut to max runes.
func Text(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
		case unicode.IsControl(r) || r == ' ' || r == ' ':
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	s = b.String()
	// "${" opens a reference; remove it until none is left. One pass is
	// not enough: removing one can join a "$" and a "{" that stood apart,
	// and the quotes and backslashes deleted above can do the same.
	for strings.Contains(s, "${") {
		s = strings.ReplaceAll(s, "${", "")
	}
	out := strings.Join(strings.Fields(s), " ")
	if rs := []rune(out); len(rs) > max {
		out = string(rs[:max])
	}
	return out
}

// Token makes a room or similar into one tag value: spaces become "-" and
// anything a tag cannot hold is dropped ("" when nothing is left).
func Token(s string) string {
	var b strings.Builder
	for _, r := range strings.Join(strings.Fields(s), "-") {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_.:-", r) {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if rs := []rune(out); len(rs) > 40 {
		out = string(rs[:40])
	}
	if !tagRe.MatchString(out) {
		return ""
	}
	return out
}

type rawHost struct {
	ID          json.RawMessage `json:"id"`
	Address     json.RawMessage `json:"address"`
	Name        json.RawMessage `json:"name"`
	Device      json.RawMessage `json:"device"`
	Description json.RawMessage `json:"description"`
	Room        json.RawMessage `json:"room"`
	Tags        json.RawMessage `json:"tags"`
	Group       json.RawMessage `json:"group"`
	Type        json.RawMessage `json:"type"`
	Port        json.RawMessage `json:"port"`
}

func str(m json.RawMessage) string {
	var s string
	if len(m) > 0 && json.Unmarshal(m, &s) == nil {
		return strings.TrimSpace(s)
	}
	return ""
}

// Parse reads a list. Rows that cannot be used are returned in skipped; the
// rest are cleaned. An error means the whole text is not a host list.
func Parse(data []byte) (hosts []Host, skipped []Skip, err error) {
	var doc struct {
		Hosts *[]json.RawMessage `json:"hosts"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&doc); err != nil || doc.Hosts == nil {
		return nil, nil, errors.New(`not a host list: expected {"hosts":[...]}`)
	}
	if len(*doc.Hosts) > MaxHosts {
		return nil, nil, fmt.Errorf("the list has more than %d hosts", MaxHosts)
	}
	seen := map[string]bool{}
	for i, rm := range *doc.Hosts {
		row := i + 1
		var rh rawHost
		if err := json.Unmarshal(rm, &rh); err != nil {
			skipped = append(skipped, Skip{Row: row, Reason: "not an object"})
			continue
		}
		id, addr := str(rh.ID), str(rh.Address)
		skip := func(why string) { skipped = append(skipped, Skip{Row: row, ID: Text(id, 48), Reason: why}) }
		switch {
		case id == "":
			skip("id is missing")
			continue
		case !ValidID(id):
			skip("id must be 1 to 48 letters, digits, _ . - and start with a letter or digit")
			continue
		case addr == "":
			skip("address is missing")
			continue
		case addressError(addr) != nil:
			skip(addressError(addr).Error())
			continue
		case seen[id]:
			skip("id appears more than once")
			continue
		}
		seen[id] = true
		h := Host{ID: id, Address: addr, Name: Text(str(rh.Name), 120), Description: Text(str(rh.Description), 200)}
		if d := strings.ToLower(str(rh.Device)); tagRe.MatchString(d) {
			h.Device = d
		}
		h.Room = Token(str(rh.Room))
		if g := str(rh.Group); ValidGroup(g) {
			h.Group = g
		}
		var tags []string
		if len(rh.Tags) > 0 && json.Unmarshal(rh.Tags, &tags) == nil {
			for _, t := range tags {
				if t = strings.TrimSpace(t); tagRe.MatchString(t) && len(h.Tags) < 10 {
					h.Tags = append(h.Tags, t)
				}
			}
		}
		var hint Add
		hint.Kind = strings.ToLower(str(rh.Type))
		var port int
		if len(rh.Port) > 0 {
			_ = json.Unmarshal(rh.Port, &port)
		}
		hint.Port = port
		if k, ok := kindOf(hint.Kind); ok && validPort(k, port) {
			h.Type, h.Port = hint.Kind, port
			h.Suggest = []Add{hint}
		} else {
			for _, k := range classSuggest[h.Device] {
				h.Suggest = append(h.Suggest, Add{Kind: k})
			}
		}
		if h.Suggest == nil {
			h.Suggest = []Add{}
		}
		hosts = append(hosts, h)
	}
	return hosts, skipped, nil
}

// validPort says whether port can go with the kind: none for a kind that
// has no port or a usual one, 1 to 65535 for a kind that takes a port.
func validPort(k Kind, port int) bool {
	if port == 0 {
		return !k.NeedsPort
	}
	return (k.Port != 0 || k.NeedsPort) && port >= 1 && port <= 65535
}

// Monitor is a record to add: the name, type, target and options.
type Monitor struct {
	Name, Type, Target string
	Opts               [][2]string
}

// Item is one host of an import with the checks chosen for it.
type Item struct {
	Host
	Adds []Add `json:"adds"`
}

// Name is the monitor name of a check, and the port it uses ("" kind: error).
func Name(id string, a Add) (name string, port int, err error) {
	k, ok := kindOf(a.Kind)
	if !ok {
		return "", 0, fmt.Errorf("%q is not a kind of check", Text(a.Kind, 20))
	}
	if k.Port == 0 && !k.NeedsPort {
		return id + "-" + k.Key, 0, nil
	}
	port = a.Port
	if port == 0 {
		port = k.Port
	}
	if port < 1 || port > 65535 {
		if k.NeedsPort && a.Port == 0 {
			return "", 0, errors.New("a port is needed")
		}
		return "", 0, errors.New("the port must be 1 to 65535")
	}
	return id + "-" + k.Key + "-" + strconv.Itoa(port), port, nil
}

// Build makes the monitor for one check of a host. The host's id and
// address must already be valid; the secret's existence is the caller's.
func Build(it Item, a Add) (Monitor, error) {
	if !ValidID(it.ID) || !ValidAddress(it.Address) {
		return Monitor{}, errors.New("the host's id or address is not valid")
	}
	name, port, err := Name(it.ID, a)
	if err != nil {
		return Monitor{}, err
	}
	k, _ := kindOf(a.Kind)
	m := Monitor{Name: name}
	hostport := func() string { return net.JoinHostPort(it.Address, strconv.Itoa(port)) }
	switch k.Key {
	case "ping":
		m.Type, m.Target = "PING", it.Address
	case "ssh", "tcp":
		m.Type, m.Target = "TCP", hostport()
	case "http", "https":
		// A zone is written %25 in a URL; the dialer reads it back.
		m.Type, m.Target = "HTTP", k.Key+"://"+strings.Replace(hostport(), "%", "%25", 1)+"/"
	case "snmp":
		m.Type, m.Target = "SNMP", it.Address
		if a.Secret == "" {
			return Monitor{}, errors.New("a secret holding the SNMP community is needed")
		}
		m.Opts = append(m.Opts, [2]string{"community", "${secret:" + a.Secret + "}"})
	}
	if n := Text(it.Name, 120); n != "" {
		label := k.Key
		if port != 0 {
			label += ":" + strconv.Itoa(port)
		}
		m.Opts = append(m.Opts, [2]string{"title", n + " - " + label})
	}
	if d := Text(it.Description, 200); d != "" {
		m.Opts = append(m.Opts, [2]string{"description", d})
	}
	g := it.Group
	if g == "" {
		g = DefaultGroup
	}
	if !ValidGroup(g) {
		return Monitor{}, errors.New("the group is not valid")
	}
	m.Opts = append(m.Opts, [2]string{"group", g}, [2]string{"device", it.ID})
	var tags []string
	if d := strings.ToLower(it.Device); tagRe.MatchString(d) {
		tags = append(tags, "class:"+d)
	}
	if r := Token(it.Room); r != "" {
		tags = append(tags, "room:"+r)
	}
	for _, t := range it.Tags {
		if tagRe.MatchString(t) && len(tags) < 12 {
			tags = append(tags, t)
		}
	}
	if len(tags) > 0 {
		m.Opts = append(m.Opts, [2]string{"tags", strings.Join(tags, ",")})
	}
	return m, nil
}
