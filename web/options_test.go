package web

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os/exec"
	"strings"
	"testing"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/i18n"
	"github.com/githubflyideas/unagikuma/internal/probe"
)

// Every option the monitor form offers says what it is and does: a name,
// a dash and an explanation, not the key of the configuration file.
func TestEveryOptionIsExplained(t *testing.T) {
	cat, _ := i18n.Catalog("en")
	var en map[string]string
	if err := json.Unmarshal(cat, &en); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, typ := range config.MonitorTypes() {
		for _, s := range probe.OptionSpecs(typ) {
			key := "ui.opt." + s.Key
			if s.Help != "" {
				key = "ui.opt." + s.Help
			}
			if text := en[key]; !seen[key] && !strings.Contains(text, " — ") && s.Key != "database" {
				t.Errorf("%s %s: %s is %q, want a name and an explanation", typ, s.Key, key, text)
			}
			seen[key] = true
			for _, k := range []string{"ui.sec." + s.Section, "ui.unit." + s.Unit, "ui.optgroup." + s.OneOf} {
				if _, ok := en[k]; !ok && !strings.HasSuffix(k, ".") && s.Section != probe.SectionCheck {
					t.Errorf("%s %s: no text %s", typ, s.Key, k)
				}
			}
		}
	}
	if len(seen) < 100 {
		t.Fatalf("only %d options seen", len(seen))
	}
}

// The form and the server read what an option depends on the same way,
// and leaving a version or a mode takes the options along that only it
// had.
func TestOptionConditionsInTheForm(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	src, err := fs.ReadFile(ui, "js/views/options.js")
	if err != nil {
		t.Fatal(err)
	}
	type tcase struct {
		Typ   string
		Key   string
		Needs string
		Opts  map[string]string
		Want  bool
	}
	types := map[string][]probe.OptSpec{}
	var cases []tcase
	for _, typ := range config.MonitorTypes() {
		specs := probe.OptionSpecs(typ)
		types[typ] = specs
		var states []map[string]string
		states = append(states, map[string]string{})
		for _, s := range specs {
			vals := append([]string{"x", "yes", "no", "off"}, s.Values...)
			for _, v := range vals {
				states = append(states, map[string]string{s.Key: v})
			}
		}
		for _, s := range specs {
			if s.Needs == "" {
				continue
			}
			for _, o := range states {
				cases = append(cases, tcase{typ, s.Key, s.Needs, o, probe.Applies(s.Needs, specs, o)})
			}
		}
	}
	in, _ := json.Marshal(map[string]any{"types": types, "cases": cases})
	head, _, ok := strings.Cut(string(src), "const helpKey")
	if !ok {
		t.Fatal("options.js: the pure part is not where it was")
	}
	var pure []string
	for _, l := range strings.Split(head, "\n") {
		if !strings.HasPrefix(l, "import ") {
			pure = append(pure, strings.TrimPrefix(l, "export "))
		}
	}
	script := strings.Join(pure, "\n") + `
const assert = require('assert');
const { types, cases } = JSON.parse(require('fs').readFileSync(0, 'utf8'));
const met = { https: true, number: true, raw: true, assert: true, labels: true };
for (const c of cases) {
  const got = optApplies(c.Needs, types[c.Typ], (k) => c.Opts[k] || '', met);
  assert.strictEqual(got, c.Want, c.Typ + ' ' + c.Key + ' needs ' + c.Needs + ' with ' + JSON.stringify(c.Opts));
}
const kv = (o) => Object.entries(o).map(([k, v]) => ({ k, v }));
const obj = (l) => Object.fromEntries(l.map((o) => [o.k, o.v]));
const v3 = kv({ version: '3', user: 'u', auth: 'sha', 'auth-pass': 'p', priv: 'aes', 'priv-pass': 'q', port: 'Gi0/1', value: 'util', timeout: '3s' });
assert.deepStrictEqual(obj(changeOpts(v3, [['version', '2c']], types.SNMP)), { port: 'Gi0/1', value: 'util', timeout: '3s', version: '2c' });
assert.deepStrictEqual(obj(changeOpts(v3, [['auth', '']], types.SNMP)), { version: '3', user: 'u', port: 'Gi0/1', value: 'util', timeout: '3s' });
assert.deepStrictEqual(obj(changeOpts(kv({ health: 'yes', 'start-grace': '1m' }), [['health', '']], types.DOCKER)), {});
assert.deepStrictEqual(obj(changeOpts(kv({ 'x-unknown': '1', timeout: '3s' }), [['timeout', '5s']], types.TCP)), { 'x-unknown': '1', timeout: '5s' });
console.log(cases.length);
`
	cmd := exec.Command(node, "-e", script)
	cmd.Stdin = bytes.NewReader(in)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(cases) < 1000 {
		t.Errorf("only %d cases", len(cases))
	}
}
