package web

import (
	"bytes"
	"io/fs"
	"os/exec"
	"testing"
)

// TestEditorLimitAndAssertHelpers exercises the pure parsing and serialization
// helpers inside web/ui/js/views/editor.js using Node (matching headline_test.go).
func TestEditorLimitAndAssertHelpers(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	ui, err := FS()
	if err != nil {
		t.Fatal(err)
	}
	src, err := fs.ReadFile(ui, "js/views/editor.js")
	if err != nil {
		t.Fatal(err)
	}

	// Verify the module parses cleanly as ES module syntax.
	chk := exec.Command(node, "--input-type=module", "--check")
	chk.Stdin = bytes.NewReader(src)
	if out, err := chk.CombinedOutput(); err != nil {
		t.Fatalf("editor.js ESM syntax check failed: %v\n%s", err, out)
	}

	script := `
const fs = require('fs');
const vm = require('vm');
const assert = require('assert');
const norm = (v) => JSON.parse(JSON.stringify(v));

const src = fs.readFileSync(0, 'utf8');
const lines = src.split('\n');

const headEnd = lines.findIndex((l) => l.startsWith('function LimitRowGroup('));
assert(headEnd > 0, 'LimitRowGroup marker not found');
const head = lines
  .slice(0, headEnd)
  .filter((l) => !l.trimStart().startsWith('import '))
  .join('\n');

const bodyStart = lines.findIndex((l) => l.includes('const NUM_ASSERT_OPS'));
const bodyEnd = lines.findIndex((l) => l.startsWith('function AssertionBuilder('));
assert(bodyStart > 0 && bodyEnd > bodyStart, 'AssertionBuilder helper slice markers not found');
const body = lines.slice(bodyStart, bodyEnd).join('\n');

const ctx = {};
vm.runInNewContext(head + '\n' + body, ctx);
const {
  parseLimitExpr,
  serializeLimitExpr,
  assertManagedKeys,
  assertSig,
  parseAssertRows,
  serializeAssertPairs,
} = ctx;

// 1. Single-value unnamed range and operators.
const r1 = norm(parseLimitExpr('<18 or >28', null, ''));
assert.strictEqual(r1.raw, false);
assert.strictEqual(r1.join, 'or');
assert.deepStrictEqual(r1.rows, [
  { field: '', op: '<', val: '18' },
  { field: '', op: '>', val: '28' },
]);
assert.strictEqual(serializeLimitExpr(r1.join, r1.rows, null).text, '<18 or >28');

const r2 = norm(parseLimitExpr('>=10 and <=50', null, ''));
assert.strictEqual(r2.raw, false);
assert.strictEqual(r2.join, 'and');
assert.strictEqual(serializeLimitExpr(r2.join, r2.rows, null).text, '>=10 and <=50');

// 2. Bare numeric values (including units, decimals, negatives) never misparse as field names.
for (const bare of ['0', '8', '80', '100', '80%', '100MB', '50ms', '-5', '0.95']) {
  const u = norm(parseLimitExpr(bare, null, ''));
  assert.strictEqual(u.raw, false, 'bare value fell back to raw: ' + bare);
  assert.deepStrictEqual(u.rows, [{ field: '', op: '>', val: bare }]);
  assert.strictEqual(serializeLimitExpr(u.join, u.rows, null).text, bare);
}

// 3. Equality normalization and inequality.
const eq = norm(parseLimitExpr('==0', null, ''));
assert.strictEqual(eq.raw, false);
assert.deepStrictEqual(eq.rows, [{ field: '', op: '=', val: '0' }]);
assert.strictEqual(serializeLimitExpr(eq.join, eq.rows, null).text, '=0');

const ne = norm(parseLimitExpr('!=200', null, ''));
assert.strictEqual(ne.raw, false);
assert.strictEqual(serializeLimitExpr(ne.join, ne.rows, null).text, '!=200');

// 4. Empty input yields one blank editable row with fallback field.
const fields = [{ key: 'busy' }, { key: 'queue' }, { key: 'idle' }];
const empty = norm(parseLimitExpr('', fields, 'queue'));
assert.strictEqual(empty.raw, false);
assert.deepStrictEqual(empty.rows, [{ field: 'queue', op: '>', val: '' }]);
assert.deepStrictEqual(norm(serializeLimitExpr(empty.join, empty.rows, fields)), { text: '', singleField: '' });

// 5. Named multi-field expressions (up to 4 rows) and single-row field return.
const named = norm(parseLimitExpr('busy>=10 and queue!=0 and idle<5', fields, 'busy'));
assert.strictEqual(named.raw, false);
assert.strictEqual(named.join, 'and');
assert.strictEqual(named.rows.length, 3);
assert.strictEqual(serializeLimitExpr(named.join, named.rows, fields).text, 'busy>=10 and queue!=0 and idle<5');

const bareNamed = norm(parseLimitExpr('80', fields, 'busy'));
assert.strictEqual(bareNamed.raw, false);
assert.deepStrictEqual(bareNamed.rows, [{ field: 'busy', op: '>', val: '80' }]);
assert.deepStrictEqual(norm(serializeLimitExpr(bareNamed.join, bareNamed.rows, fields)), {
  text: '80',
  singleField: 'busy',
});

// 6. Unrepresentable limit expressions fall back to raw editing cleanly.
for (const rawExpr of [
  'busy>10 and queue>1 or idle<2',
  'unknown>10 and busy>5',
  'busy',
  'busy>1 and busy<100 and queue>0 and idle>0 and idle<50',
]) {
  assert.strictEqual(parseLimitExpr(rawExpr, fields, 'busy').raw, true, 'expected raw fallback for: ' + rawExpr);
}

// 7. HTTP legacy single-row mappings.
const httpSingles = [
  [{ src: 'body', path: '', op: 'contains', val: 'ok' }, [['keyword', 'ok']]],
  [{ src: 'body', path: '', op: 'not-contains', val: 'error' }, [['absent', 'error']]],
  [{ src: 'body', path: '', op: 'regex', val: 'ok-[0-9]+' }, [['keyword-regex', 'ok-[0-9]+']]],
  [{ src: 'json', path: '$.status', op: 'exists', val: '' }, [['json-path', '$.status']]],
  [{ src: 'json', path: '$.status', op: 'eq', val: 'ok' }, [['json-path', '$.status'], ['json-expect', 'ok']]],
  [{ src: 'json', path: '$.count', op: 'num_ge', val: '10' }, [['json-path', '$.count'], ['json-expect-num', '>=10']]],
  [{ src: 'json', path: '$.status', op: 'ne', val: 'down' }, [['assert.1', 'json $.status ne down']]],
];
for (const [row, wantPairs] of httpSingles) {
  const got = norm(serializeAssertPairs('http', false, 'all', [row]));
  assert.deepStrictEqual(got, wantPairs);
  const back = norm(parseAssertRows('http', got.map(([k, v]) => ({ k, v })), false));
  assert.strictEqual(back.match, 'all');
  assert.deepStrictEqual(back.rows, [row]);
}

// 8. HTTP multi-row with assert-match=any and quoted JSON key containing spaces.
const httpMultiIn = [
  { k: 'assert-match', v: 'any' },
  { k: 'assert.1', v: 'json $.meta["total count"] num >=10' },
  { k: 'assert.2', v: 'json $.status not-contains fatal' },
  { k: 'assert.3', v: 'not-contains maintenance' },
];
const httpMulti = norm(parseAssertRows('http', httpMultiIn, false));
assert.strictEqual(httpMulti.match, 'any');
assert.strictEqual(httpMulti.rows.length, 3);
assert.strictEqual(httpMulti.rows[0].path, '$.meta["total count"]');
const httpMultiOut = norm(serializeAssertPairs('http', false, httpMulti.match, httpMulti.rows));
assert.deepStrictEqual(
  norm(parseAssertRows('http', httpMultiOut.map(([k, v]) => ({ k, v })), false)),
  httpMulti
);

// 9. UDP preserves special expect=any and expect=none outside the assertion builder,
//    while literal "any"/"none" entered as contains serialize into assert.1.
for (const special of ['any', 'none']) {
  const opts = [{ k: 'expect', v: special }];
  assert.strictEqual(parseAssertRows('raw', opts, true).rows.length, 0);
  assert.strictEqual(assertManagedKeys('raw', opts, true).has('expect'), false);
  assert.deepStrictEqual(
    norm(serializeAssertPairs('raw', true, 'all', [{ src: 'raw', path: '', op: 'contains', val: special }])),
    [['assert.1', 'contains ' + special]]
  );
  // On TCP, "any" and "none" are ordinary literal substrings mapped to expect=.
  assert.strictEqual(assertManagedKeys('raw', opts, false).has('expect'), true);
  const tcpRows = norm(parseAssertRows('raw', opts, false));
  assert.deepStrictEqual(tcpRows.rows, [{ src: 'raw', path: '', op: 'contains', val: special }]);
  assert.deepStrictEqual(norm(serializeAssertPairs('raw', false, 'all', tcpRows.rows)), [['expect', special]]);
}

// 10. SNMP numeric contains uses assert.1 so it is not reinterpreted as numeric equality.
assert.deepStrictEqual(
  norm(serializeAssertPairs('snmp', false, 'all', [{ src: 'snmp', path: '', op: 'contains', val: '42' }])),
  [['assert.1', 'contains 42']]
);
assert.deepStrictEqual(
  norm(serializeAssertPairs('snmp', false, 'all', [{ src: 'snmp', path: '', op: 'contains', val: 'Linux' }])),
  [['expect', 'Linux']]
);
const snmpLegacyNum = norm(parseAssertRows('snmp', [{ k: 'expect', v: '42' }], false));
assert.deepStrictEqual(snmpLegacyNum.rows, [{ src: 'snmp', path: '', op: 'num_eq', val: '42' }]);
assert.deepStrictEqual(
  norm(serializeAssertPairs('snmp', false, 'all', [{ src: 'snmp', path: '', op: 'num_lt', val: '80' }])),
  [['expect-num', '<80']]
);

// 11. assertSig is order-independent and ignores unrelated options.
const sigA = assertSig('http', [{ k: 'timeout', v: '5s' }, { k: 'keyword', v: 'ok' }, { k: 'absent', v: 'err' }], false);
const sigB = assertSig('http', [{ k: 'absent', v: 'err' }, { k: 'keyword', v: 'ok' }, { k: 'method', v: 'POST' }], false);
assert.strictEqual(sigA, sigB);

// 12. Non-numbered / out-of-range assert keys are not builder-managed and
// survive a commit untouched.
const odd = [{ k: 'assert.foo', v: 'contains x' }, { k: 'assert.7', v: 'contains y' }, { k: 'assert.1', v: 'contains z' }];
const managed = assertManagedKeys('http', odd, false);
assert.strictEqual(managed.has('assert.foo'), false);
assert.strictEqual(managed.has('assert.7'), false);
assert.strictEqual(managed.has('assert.1'), true);
`

	cmd := exec.Command(node, "-e", script)
	cmd.Stdin = bytes.NewReader(src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("editor.js helper tests failed: %v\n%s", err, out)
	}
}
