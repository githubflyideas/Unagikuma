// Monitor editor and quick add. Both write records into monitors.conf.
import { html, useState, useEffect } from '../lib.js';
import { t, has, detailText, currentLang } from '../i18n.js';
import { get, post, put, ifMatch, newKey, me, listOf } from '../api.js';
import { useFetch, Loading, ErrorBox, Field, Modal, Pill, msText, reasonText, enc, go, toast, toastError, errText, useDocTitle, regionTitle, Copy, addQuick, quickText } from '../ui.js';
import { OptGrid, OptSection, DurationInput, optApplies, changeOpts, optLabel } from './options.js';

// Check types, grouped for the type menu.
const TYPE_GROUPS = [
  ['web', ['HTTP', 'APP', 'TCP', 'PING', 'DOMAIN']],
  ['network', ['DNS', 'NTP', 'SNMP', 'SYSLOG', 'SIP', 'RADIUS', 'STEAM', 'UDP']],
  ['service', ['REDIS', 'POSTGRES', 'MYSQL', 'MONGODB', 'MSSQL', 'ORACLE', 'GRPC', 'SMTP', 'MQTT', 'AMQP', 'KAFKA', 'WEBSOCKET', 'SSH', 'MINECRAFT', 'SFTP', 'DOCKER']],
  ['other', ['EXEC', 'SERVICE', 'TAILSCALE', 'PUSH', 'MANUAL', 'COMPOSITE']],
];

// Types checked on a host and a port: the port has its own field and is
// left out of the target when it is the default (10.0.0.53, not
// 10.0.0.53:53). TCP has no default port.
const DEFAULT_PORT = { TCP: '', DNS: '53', NTP: '123', SNMP: '161', SYSLOG: '514', REDIS: '6379', POSTGRES: '5432', MYSQL: '3306', GRPC: '50051',
  SIP: '5060', RADIUS: '1812', STEAM: '27015', SMTP: '25', WEBSOCKET: '80', MQTT: '1883', AMQP: '5672', MONGODB: '27017', SSH: '22', KAFKA: '9092', MSSQL: '1433', ORACLE: '1521', MINECRAFT: '25565', SFTP: '22' };
// Those whose TLS has a port of its own.
const TLS_PORT = { SMTP: '465', WEBSOCKET: '443', MQTT: '8883', AMQP: '5671' };
const defaultPort = (type, tls) => (tls && TLS_PORT[type]) || DEFAULT_PORT[type];
const hasPort = (type) => type in DEFAULT_PORT;
// Types with nothing to reach: PUSH waits for a call, MANUAL holds a status, COMPOSITE follows other monitors.
const NO_TARGET = ['PUSH', 'MANUAL', 'COMPOSITE'];
// The options that stay when the type changes: those the new type has
// too. A status held by hand starts as up.
const optsForType = (f, next, specs) => {
  const kept = f.opts.filter(o => o.k.startsWith('header.') ? next === 'HTTP' : specs.some(s => s.key === o.k));
  return next === 'MANUAL' && !kept.some(o => o.k === 'status') ? [...kept, { k: 'status', v: 'up' }] : kept;
};
// TCP starts at 80 (the port is always written out); these are offered as a list and any other number can be typed.
const TCP_START_PORT = '80';
const COMMON_PORTS = [[21, 'FTP'], [22, 'SSH'], [23, 'Telnet'], [25, 'SMTP'], [53, 'DNS'], [80, 'HTTP'], [110, 'POP3'], [143, 'IMAP'], [389, 'LDAP'], [443, 'HTTPS'], [465, 'SMTPS'],
  [587, 'SMTP submission'], [636, 'LDAPS'], [993, 'IMAPS'], [995, 'POP3S'], [1433, 'SQL Server'], [1521, 'Oracle'], [3306, 'MySQL'], [3389, 'RDP'], [5432, 'PostgreSQL'],
  [5900, 'VNC'], [6379, 'Redis'], [8080, 'HTTP alternate'], [8443, 'HTTPS alternate'], [9200, 'Elasticsearch'], [27017, 'MongoDB']];

// Label pairs arrive as a JSON array: a label value may contain commas,
// so a comma join would break the pair a click should select whole.
function parseLabelPairs(decoded) {
  const raw = ((decoded.find(x => x.name === 'metrics.labels') || {}).value || '');
  try {
    const v = JSON.parse(raw);
    if (Array.isArray(v)) return v.filter(x => typeof x === 'string');
  } catch { /* fall through to the plain form */ }
  return raw.split(',').filter(Boolean);
}

function limitExamples(field) {
  if (field && field.unit === '%') return ['80%', '95%'];
  if (field && field.unit === 'B') return ['100MB', '500MB'];
  if (field && field.unit === 's') return ['30s', '60s'];
  if (field && field.type === 'counter') return ['5', '20'];
  return ['10', '50'];
}

const LIMIT_OPS = ['>', '>=', '<', '<=', '=', '!='];
const MAX_LIMIT_ROWS = 4;
const MAX_ASSERT_ROWS = 6;

function splitLimitExpr(raw) {
  const parts = [];
  let rest = raw.trim();
  const re = /\s+(and|or)\s+/i;
  while (true) {
    const m = re.exec(rest);
    if (!m) { parts.push(rest.trim()); break; }
    parts.push(rest.slice(0, m.index).trim(), m[1].toLowerCase());
    rest = rest.slice(m.index + m[0].length);
  }
  return parts;
}

function parseLimitTerm(term, allowFields, fallbackField) {
  const s = term.trim();
  const m = /^(?:([A-Za-z_][A-Za-z0-9_]*)\s*)?(<=|>=|!=|==|=|<|>)?\s*(.+)$/.exec(s);
  if (!m) return null;
  const field = m[1] || '';
  if (field && !allowFields) return null;
  if (field && !m[2]) return null;
  const op = m[2] === '==' ? '=' : (m[2] || '>');
  const val = (m[3] || '').trim();
  if (!val || /\s+(and|or)\s+/i.test(val)) return null;
  return { field: field || fallbackField || '', op, val };
}

function parseLimitExpr(raw, fields, defaultField) {
  const s = (raw || '').trim();
  const fallback = defaultField || (fields && fields[0] ? fields[0].key : '');
  if (!s) return { join: 'and', rows: [{ field: fallback, op: '>', val: '' }], raw: false };
  const parts = splitLimitExpr(s);
  if (parts.length === 1) {
    const term = parseLimitTerm(parts[0], false, fallback);
    if (!term) return { raw: true };
    return { join: 'and', rows: [term], raw: false };
  }
  let join = 'and';
  const rows = [];
  for (let i = 0; i < parts.length; i++) {
    if (i % 2 === 1) {
      if (i === 1) join = parts[i];
      else if (parts[i] !== join) return { raw: true };
      continue;
    }
    const term = parseLimitTerm(parts[i], !!fields, fallback);
    if (!term) return { raw: true };
    if (fields && !fields.some(f => f.key === term.field)) return { raw: true };
    rows.push(term);
  }
  if (!rows.length || rows.length > MAX_LIMIT_ROWS) return { raw: true };
  return { join, rows, raw: false };
}

function serializeLimitExpr(join, rows, fields) {
  const active = rows.filter(r => (r.val || '').trim() !== '');
  if (!active.length) return { text: '', singleField: '' };
  if (active.length === 1) {
    const r = active[0];
    const v = r.val.trim();
    return { text: r.op === '>' ? v : r.op + v, singleField: fields ? (r.field || '') : '' };
  }
  const hasFields = !!fields && active.every(r => r.field);
  const text = active.map(r => (hasFields ? r.field : '') + r.op + r.val.trim()).join(' ' + join + ' ');
  return { text, singleField: '' };
}

function LimitRowGroup({ label, hint, optKey, value, onCommit, placeholder, fields, defaultField, error }) {
  const fallback = defaultField || (fields && fields[0] ? fields[0].key : '');
  const syncKey = (value || '') + '\0' + (value ? '' : fallback);
  const [st, setSt] = useState(() => ({ ...parseLimitExpr(value, fields, fallback), synced: syncKey }));
  if (st.synced !== syncKey) {
    setSt({ ...parseLimitExpr(value, fields, fallback), synced: syncKey });
  }
  if (st.raw) {
    return html`<div class=${'rule-group' + (error ? ' field bad' : '')} data-opt=${optKey}>
      <div class="rule-head">
        <label class="small">${label}</label>
      </div>
      <input type="text" class="ltr" value=${value} onInput=${(e) => onCommit(optKey, e.target.value, '')} placeholder=${placeholder} />
      ${error ? html`<div class="small err-text">${error}</div>` : hint && html`<div class="small muted">${hint}</div>`}
    </div>`;
  }
  const update = (join, rows) => {
    const { text, singleField } = serializeLimitExpr(join, rows, fields);
    setSt({ join, rows, raw: false, synced: (text || '') + '\0' + (text ? '' : fallback) });
    onCommit(optKey, text, singleField);
  };
  const showField = !!fields && fields.length > 0 && (st.rows.length > 1 || !defaultField);
  return html`<div class=${'rule-group' + (error ? ' field bad' : '')} data-opt=${optKey}>
    <div class="rule-head">
      <div class="row nowrap" style=${{ gap: 'var(--sp-2)' }}>
        <span class="small"><b>${label}</b></span>
        ${st.rows.length > 1 && html`<select class="rule-join" value=${st.join} aria-label=${label} onChange=${(e) => update(e.target.value, st.rows)}>
          <option value="and">${t('ui.val.match_all')}</option>
          <option value="or">${t('ui.val.match_any')}</option>
        </select>`}
      </div>
      ${st.rows.length < MAX_LIMIT_ROWS && html`<button type="button" class="btn sm ghost" onClick=${() => update(st.join, [...st.rows, { field: fallback, op: '>', val: '' }])}>+ ${t('ui.val.add')}</button>`}
    </div>
    ${st.rows.map((r, i) => {
      const rowField = fields && fields.find(x => x.key === r.field);
      const ex = rowField ? limitExamples(rowField)[optKey === 'crit' ? 1 : 0] : placeholder;
      return html`<div class="rule-row">
        ${showField && html`<select class="rule-field" value=${r.field} onChange=${(e) => {
          const rows = st.rows.slice(); rows[i] = { ...r, field: e.target.value }; update(st.join, rows);
        }}>
          ${fields.map(x => html`<option value=${x.key}>${fieldLabel(x)}${x.type === 'counter' ? ' (' + t('ui.mon.app_rate') + ')' : ''}</option>`)}
        </select>`}
        <select class="rule-op ltr" value=${r.op} onChange=${(e) => {
          const rows = st.rows.slice(); rows[i] = { ...r, op: e.target.value }; update(st.join, rows);
        }}>
          ${LIMIT_OPS.map(op => html`<option value=${op}>${op}</option>`)}
        </select>
        <input type="text" class="rule-val ltr" value=${r.val} placeholder=${rowField ? t('ui.mon.opt_example', { v: ex }) : placeholder}
          onInput=${(e) => { const rows = st.rows.slice(); rows[i] = { ...r, val: e.target.value }; update(st.join, rows); }} />
        ${(st.rows.length > 1 || r.val) && html`<button type="button" class="btn sm ghost" aria-label=${t('ui.remove')} onClick=${() => {
          if (st.rows.length === 1) update('and', [{ field: fallback, op: '>', val: '' }]);
          else update(st.join, st.rows.filter((_, j) => j !== i));
        }}>✕</button>`}
      </div>`;
    })}
    ${error ? html`<div class="small err-text">${error}</div>` : hint && html`<div class="small muted">${hint}</div>`}
  </div>`;
}

// ValueLimits edits warn= and crit= as compact rows right under the metric being judged.
function ValueLimits({ optVal, setOwn, setMany, field, fields, defaultField, errorOf }) {
  const [exWarn, exCrit] = limitExamples(field);
  const isRate = field && field.type === 'counter';
  const commit = (k, text, singleField) => {
    if (setMany && fields && singleField && !defaultField && text) {
      setMany([['field', singleField], [k, text]]);
      return;
    }
    setOwn(k)({ target: { value: text } });
  };
  return html`<div class="rule-box">
    <div class="rule-title"><span>${t('ui.val.section')}</span><span class="small muted">${t('ui.val.section_hint')}</span></div>
    <${LimitRowGroup} label=${t('ui.val.warn')} hint=${isRate ? t('ui.val.warn_rate_hint') : t('ui.val.warn_hint')}
      optKey="warn" error=${errorOf('warn')} value=${optVal('warn')} onCommit=${commit} placeholder=${t('ui.mon.opt_example', { v: exWarn })}
      fields=${fields} defaultField=${defaultField} />
    <${LimitRowGroup} label=${t('ui.val.crit')} hint=${t('ui.val.crit_hint')}
      optKey="crit" error=${errorOf('crit')} value=${optVal('crit')} onCommit=${commit} placeholder=${t('ui.mon.opt_example', { v: exCrit })}
      fields=${fields} defaultField=${defaultField} />
  </div>`;
}

const NUM_ASSERT_OPS = [
  ['num_gt', '>', 'ui.assert.op.num_gt'],
  ['num_ge', '>=', 'ui.assert.op.num_ge'],
  ['num_lt', '<', 'ui.assert.op.num_lt'],
  ['num_le', '<=', 'ui.assert.op.num_le'],
  ['num_eq', '=', 'ui.assert.op.num_eq'],
  ['num_ne', '!=', 'ui.assert.op.num_ne'],
];
const BODY_ASSERT_OPS = [
  ['contains', 'ui.assert.op.contains'],
  ['not-contains', 'ui.assert.op.not_contains'],
  ['regex', 'ui.assert.op.regex'],
];
const JSON_ASSERT_OPS = [
  ['exists', 'ui.assert.op.exists'],
  ['eq', 'ui.assert.op.eq'],
  ['ne', 'ui.assert.op.ne'],
  ['contains', 'ui.assert.op.contains'],
  ['not-contains', 'ui.assert.op.not_contains'],
  ['regex', 'ui.assert.op.regex'],
  ...NUM_ASSERT_OPS.map(([k, , lbl]) => [k, lbl]),
];
const RAW_ASSERT_OPS = [
  ['contains', 'ui.assert.op.contains'],
  ['not-contains', 'ui.assert.op.not_contains'],
  ['hex', 'ui.assert.op.hex'],
  ['regex', 'ui.assert.op.regex'],
];
const SNMP_ASSERT_OPS = [
  ['contains', 'ui.assert.op.contains'],
  ['not-contains', 'ui.assert.op.not_contains'],
  ['eq', 'ui.assert.op.eq'],
  ['ne', 'ui.assert.op.ne'],
  ['regex', 'ui.assert.op.regex'],
  ...NUM_ASSERT_OPS.map(([k, , lbl]) => [k, lbl]),
];

function parseNumOp(expr) {
  const s = (expr || '').trim();
  for (const [key, sym] of [['num_ge', '>='], ['num_le', '<='], ['num_ne', '!='], ['num_eq', '=='], ['num_gt', '>'], ['num_lt', '<'], ['num_eq', '=']]) {
    if (s.startsWith(sym)) return { op: key, val: s.slice(sym.length).trim() };
  }
  return { op: 'num_eq', val: s };
}

function numOpPrefix(op) {
  const hit = NUM_ASSERT_OPS.find(([k]) => k === op);
  return hit ? hit[1] : '';
}

function splitJSONPathToken(s) {
  const t0 = s.replace(/^[ \t]+/, '');
  let depth = 0, q = '';
  for (let i = 0; i < t0.length; i++) {
    const c = t0[i];
    if (q) { if (c === q) q = ''; continue; }
    if ((c === '"' || c === "'") && depth > 0) q = c;
    else if (c === '[') depth++;
    else if (c === ']' && depth > 0) depth--;
    else if (c === ' ' || c === '\t') {
      if (depth === 0) return [t0.slice(0, i), t0.slice(i + 1).replace(/^[ \t]+/, '')];
    }
  }
  return [t0, ''];
}

function cutWord(s) {
  const t0 = s.replace(/^[ \t]+/, '');
  const i = t0.search(/[ \t]/);
  return i < 0 ? [t0.toLowerCase(), ''] : [t0.slice(0, i).toLowerCase(), t0.slice(i + 1)];
}

function assertManagedKeys(mode, optsList, isUDP) {
  const base = mode === 'http'
    ? ['keyword', 'absent', 'keyword-regex', 'json-path', 'json-expect', 'json-expect-num', 'assert-match']
    : mode === 'snmp'
      ? ['expect', 'expect-num', 'assert-match']
      : ['expect-hex', 'expect-regex', 'assert-match'];
  const set = new Set(base);
  for (const o of optsList) {
    // Only assert.1..assert.6 are builder rows; anything else (assert.foo,
    // assert.7) stays an advanced option and is never dropped by a commit.
    if (/^assert\.[1-6]$/.test(o.k)) set.add(o.k);
    if (mode === 'raw' && o.k === 'expect' && !(isUDP && (o.v === 'any' || o.v === 'none'))) set.add('expect');
  }
  return set;
}

function assertSig(mode, optsList, isUDP) {
  const keys = assertManagedKeys(mode, optsList, isUDP);
  return optsList.filter(o => keys.has(o.k)).map(o => o.k + '=' + o.v).sort().join('\n');
}

function parseAssertRows(mode, optsList, isUDP) {
  const map = Object.fromEntries(optsList.map(o => [o.k, o.v]));
  const match = (map['assert-match'] || '').toLowerCase() === 'any' ? 'any' : 'all';
  const rows = [];
  if (mode === 'http') {
    if (map.keyword) rows.push({ src: 'body', path: '', op: 'contains', val: map.keyword });
    if (map.absent) rows.push({ src: 'body', path: '', op: 'not-contains', val: map.absent });
    if (map['keyword-regex']) rows.push({ src: 'body', path: '', op: 'regex', val: map['keyword-regex'] });
    if (map['json-path']) {
      if ('json-expect-num' in map) {
        const n = parseNumOp(map['json-expect-num']);
        rows.push({ src: 'json', path: map['json-path'], op: n.op, val: n.val });
      } else if ('json-expect' in map) {
        rows.push({ src: 'json', path: map['json-path'], op: 'eq', val: map['json-expect'] });
      } else {
        rows.push({ src: 'json', path: map['json-path'], op: 'exists', val: '' });
      }
    }
  } else if (mode === 'raw') {
    if (map.expect && !(isUDP && (map.expect === 'any' || map.expect === 'none'))) rows.push({ src: 'raw', path: '', op: 'contains', val: map.expect });
    if (map['expect-hex']) rows.push({ src: 'raw', path: '', op: 'hex', val: map['expect-hex'] });
    if (map['expect-regex']) rows.push({ src: 'raw', path: '', op: 'regex', val: map['expect-regex'] });
  } else if (mode === 'snmp') {
    if (map.expect) rows.push({ src: 'snmp', path: '', op: /^-?\d+(?:\.\d+)?$/.test(map.expect.trim()) ? 'num_eq' : 'contains', val: map.expect });
    if (map['expect-num']) {
      const n = parseNumOp(map['expect-num']);
      rows.push({ src: 'snmp', path: '', op: n.op, val: n.val });
    }
  }
  const indexed = optsList
    .filter(o => /^assert\.[1-9]\d*$/.test(o.k))
    .sort((a, b) => Number(a.k.slice(7)) - Number(b.k.slice(7)));
  for (const o of indexed) {
    const [op, arg] = cutWord(o.v || '');
    if (mode === 'http' && op === 'json') {
      const [path, tail] = splitJSONPathToken(arg);
      const [jop, jarg] = cutWord(tail);
      if (jop === 'num') {
        const n = parseNumOp(jarg);
        rows.push({ src: 'json', path, op: n.op, val: n.val });
      } else {
        rows.push({ src: 'json', path, op: jop || 'exists', val: jarg });
      }
    } else if (mode === 'snmp' && op === 'num') {
      const n = parseNumOp(arg);
      rows.push({ src: 'snmp', path: '', op: n.op, val: n.val });
    } else {
      rows.push({ src: mode === 'http' ? 'body' : mode, path: '', op: op || 'contains', val: arg });
    }
  }
  return { match, rows };
}

function formatAssertExpr(mode, r) {
  const np = numOpPrefix(r.op);
  if (mode === 'http' && r.src === 'json') {
    const path = (r.path || '').trim();
    if (r.op === 'exists') return 'json ' + path + ' exists';
    if (np) return 'json ' + path + ' num ' + np + (r.val || '').trim();
    return 'json ' + path + ' ' + r.op + ' ' + (r.val || '');
  }
  if (np) return 'num ' + np + (r.val || '').trim();
  return r.op + ' ' + (r.val || '');
}

function serializeAssertPairs(mode, isUDP, match, rows) {
  const active = rows.filter(r => {
    if (mode === 'http' && r.src === 'json') {
      if (!(r.path || '').trim()) return false;
      return r.op === 'exists' || (r.val || '') !== '';
    }
    return (r.val || '') !== '';
  });
  const pairs = [];
  if (!active.length) return pairs;
  if (active.length === 1) {
    const r = active[0];
    const np = numOpPrefix(r.op);
    if (mode === 'http') {
      if (r.src === 'body' && r.op === 'contains') return [['keyword', r.val]];
      if (r.src === 'body' && r.op === 'not-contains') return [['absent', r.val]];
      if (r.src === 'body' && r.op === 'regex') return [['keyword-regex', r.val]];
      if (r.src === 'json' && r.op === 'exists') return [['json-path', r.path.trim()]];
      if (r.src === 'json' && r.op === 'eq') return [['json-path', r.path.trim()], ['json-expect', r.val]];
      if (r.src === 'json' && np) return [['json-path', r.path.trim()], ['json-expect-num', np + r.val.trim()]];
      return [['assert.1', formatAssertExpr(mode, r)]];
    }
    if (mode === 'raw') {
      if (r.op === 'contains' && !(isUDP && (r.val === 'any' || r.val === 'none'))) return [['expect', r.val]];
      if (r.op === 'hex') return [['expect-hex', r.val]];
      if (r.op === 'regex') return [['expect-regex', r.val]];
      return [['assert.1', formatAssertExpr(mode, r)]];
    }
    if (mode === 'snmp') {
      if (np) return [['expect-num', np + r.val.trim()]];
      if (r.op === 'contains' && !/^-?\d+(?:\.\d+)?$/.test(r.val.trim())) return [['expect', r.val]];
      return [['assert.1', formatAssertExpr(mode, r)]];
    }
  }
  if (match === 'any') pairs.push(['assert-match', 'any']);
  active.forEach((r, i) => pairs.push(['assert.' + (i + 1), formatAssertExpr(mode, r)]));
  return pairs;
}

// The options the assertion rows are written as, by what is read.
const ASSERT_KEYS = { http: ['keyword', 'absent', 'keyword-regex', 'json-path', 'json-expect', 'json-expect-num', 'assert-match'],
  snmp: ['expect', 'expect-num', 'assert-match'], raw: ['expect', 'expect-hex', 'expect-regex', 'assert-match'] };

// AssertionBuilder provides flat AND/OR content assertions with progressive disclosure.
function AssertionBuilder({ mode, isUDP, opts, onReplace, errorOf }) {
  const error = ASSERT_KEYS[mode].map(errorOf).find(Boolean);
  const sig = assertSig(mode, opts, isUDP);
  const [st, setSt] = useState(() => ({ ...parseAssertRows(mode, opts, isUDP), synced: sig }));
  if (st.synced !== sig) {
    setSt({ ...parseAssertRows(mode, opts, isUDP), synced: sig });
  }
  const commit = (match, rows) => {
    const pairs = serializeAssertPairs(mode, isUDP, match, rows);
    const nextSig = pairs.map(([k, v]) => k + '=' + v).sort().join('\n');
    setSt({ match, rows, synced: nextSig });
    onReplace(assertManagedKeys(mode, opts, isUDP), pairs);
  };
  const blankRow = () => ({ src: mode === 'http' ? 'body' : mode, path: '', op: 'contains', val: '' });
  const opsFor = (r) => mode === 'http' ? (r.src === 'json' ? JSON_ASSERT_OPS : BODY_ASSERT_OPS) : (mode === 'snmp' ? SNMP_ASSERT_OPS : RAW_ASSERT_OPS);
  return html`<div class="rule-box" data-opt=${ASSERT_KEYS[mode].join(' ')}>
    <div class="rule-head">
      <div class="rule-title">
        <span>${t('ui.assert.section')}</span>
        <span class="small muted">${t('ui.assert.section_hint')}</span>
        ${st.rows.length > 1 && html`<select class="rule-join" value=${st.match} aria-label=${t('ui.assert.section')} onChange=${(e) => commit(e.target.value, st.rows)}>
          <option value="all">${t('ui.val.match_all')}</option>
          <option value="any">${t('ui.val.match_any')}</option>
        </select>`}
      </div>
      ${st.rows.length < MAX_ASSERT_ROWS && html`<button type="button" class="btn sm" onClick=${() => commit(st.match, [...st.rows, blankRow()])}>+ ${t('ui.assert.add')}</button>`}
    </div>
    ${st.rows.map((r, i) => {
      const ops = opsFor(r);
      const setRow = (patch) => { const rows = st.rows.slice(); rows[i] = { ...r, ...patch }; commit(st.match, rows); };
      return html`<div class="rule-row">
        ${mode === 'http' && html`<select class="rule-src" value=${r.src} onChange=${(e) => {
          const src = e.target.value;
          const nextOp = src === 'json' ? (JSON_ASSERT_OPS.some(([k]) => k === r.op) ? r.op : 'eq') : (BODY_ASSERT_OPS.some(([k]) => k === r.op) ? r.op : 'contains');
          setRow({ src, op: nextOp });
        }}>
          <option value="body">${t('ui.assert.src_body')}</option>
          <option value="json">${t('ui.assert.src_json')}</option>
        </select>`}
        ${mode === 'http' && r.src === 'json' && html`<input type="text" class="rule-path ltr" value=${r.path} placeholder="$.status" onInput=${(e) => setRow({ path: e.target.value })} />`}
        <select class="rule-op" value=${r.op} onChange=${(e) => setRow({ op: e.target.value })}>
          ${ops.map(([k, lbl]) => html`<option value=${k}>${t(lbl)}</option>`)}
        </select>
        ${r.op !== 'exists' && html`<input type="text" class="rule-val ltr" value=${r.val} placeholder=${r.op === 'hex' ? '0d 0a' : t('ui.assert.value_ph')} onInput=${(e) => setRow({ val: e.target.value })} />`}
        <button type="button" class="btn sm ghost" aria-label=${t('ui.remove')} onClick=${() => commit(st.match, st.rows.filter((_, j) => j !== i))}>✕</button>
      </div>`;
    })}
    ${error && html`<div class="small err-text">${error}</div>`}
  </div>`;
}

// AppFields chooses the application an APP monitor watches and the number
// of its status page that is judged.
function AppFields({ profiles, optVal, setMany, setOwn, probe, errorOf }) {
  const app = optVal('app');
  const isAuto = app === 'metrics';
  const p = isAuto ? null : profiles.find(x => x.id === app);
  const primary = p ? (p.fields.find(x => x.primary) || p.fields[0]).key : '';
  const field = isAuto ? optVal('field') : (optVal('field') || primary);
  const decoded = (probe && probe.evidence && probe.evidence.decoded) || [];
  const counterSet = new Set(((decoded.find(x => x.name === 'metrics.counters') || {}).value || '').split(',').filter(Boolean));
  const untypedSet = new Set(((decoded.find(x => x.name === 'metrics.untyped') || {}).value || '').split(',').filter(Boolean));
  const histogramSet = new Set(((decoded.find(x => x.name === 'metrics.histogram') || {}).value || '').split(',').filter(Boolean));
  const multiMap = Object.fromEntries(((decoded.find(x => x.name === 'metrics.multi') || {}).value || '').split(',').filter(Boolean).map(s => {
    const i = s.lastIndexOf('=');
    return i > 0 ? [s.slice(0, i), s.slice(i + 1)] : [s, ''];
  }));
  const discovered = probe && probe.metrics ? Object.entries(probe.metrics).filter(([k]) => k.startsWith('app.')).map(([k, v]) => ({ key: k.slice(4), val: v })) : [];
  const isAutoCounter = isAuto && !!field && counterSet.has(field);
  const selected = isAuto ? (field.trim() ? { key: field, type: isAutoCounter ? 'counter' : 'quantity', unit: '1' } : null) : (p && p.fields.find(x => x.key === field));
  const liveMetric = probe && probe.metrics && field ? probe.metrics['app.' + field] : undefined;
  const isMetricsReader = isAuto || (p && p.reader === 'metrics');
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <div class="two">
      <${Field} opt="app" error=${errorOf('app')} label=${t('ui.mon.app')} hint=${t('ui.mon.app_hint')}>
        <select value=${app} onChange=${(e) => setMany([['app', e.target.value], ['field', '']])} required>
          <option value="">—</option>
          <option value="metrics">${t('ui.mon.app_metrics')}</option>
          ${profiles.filter(x => x.transport === 'http').map(x => html`<option value=${x.id}>${x.title}</option>`)}
        </select><//>
      ${isAuto ? html`<${Field} opt="field" error=${errorOf('field')} label=${t('ui.mon.app_field')} hint=${t('ui.mon.app_metrics_field_hint')}>
        <input type="text" class="ltr" list="discovered-metrics" value=${field} onInput=${setOwn('field')} placeholder=${t('ui.mon.app_metrics_field_ph')} />
        <datalist id="discovered-metrics">${discovered.map(m => html`<option value=${m.key}>${m.val}${counterSet.has(m.key) ? ' (' + t('ui.mon.app_rate') + ')' : ''}</option>`)}</datalist><//>`
      : html`<${Field} opt="field" error=${errorOf('field')} label=${t('ui.mon.app_field')} hint=${t('ui.mon.app_field_hint')}>
        <select value=${field} disabled=${!p} onChange=${(e) => setMany([['app', p.id], ['field', e.target.value === primary ? '' : e.target.value]])}>
          ${p && p.fields.map(x => html`<option value=${x.key}>${fieldLabel(x)}${x.type === 'counter' ? ' (' + t('ui.mon.app_rate') + ')' : ''}</option>`)}
        </select><//>`}
    </div>
    ${(p || (isAuto && field.trim())) && html`<${ValueLimits} errorOf=${errorOf} optVal=${optVal} setOwn=${setOwn} setMany=${setMany} field=${selected} fields=${p ? p.fields : null} defaultField=${p ? field : ''} />`}
    ${liveMetric !== undefined && html`<div class="small muted">${t('ui.mon.app_live_val', { v: String(liveMetric) })}${isAutoCounter || (selected && selected.type === 'counter') ? ' (' + t('ui.mon.app_rate') + ')' : ''}${isAuto && multiMap[field] ? ' · ' + t('ui.mon.metrics_multi', { n: multiMap[field] }) : ''}${isAuto && untypedSet.has(field) ? ' · ' + t('ui.mon.metrics_untyped') : ''}${isAuto && histogramSet.has(field) ? ' · ' + t('ui.mon.metrics_histogram') : ''}</div>`}
    ${isMetricsReader && html`<div class="two">
      <${Field} opt="select" error=${errorOf('select')} label=${t('ui.mon.select_label')} hint=${t('ui.opt.select').split(' — ').slice(1).join(' — ')}>
        <input type="text" class="ltr" value=${optVal('select')} onInput=${setOwn('select')} placeholder="proxy=www" /><//>
      <${Field} opt="for" error=${errorOf('for')} label=${t('ui.mon.for_label')} hint=${t('ui.opt.for').split(' — ').slice(1).join(' — ')}>
        <input type="text" class="ltr" value=${optVal('for')} onInput=${setOwn('for')} placeholder="5m" /><//>
    </div>`}
    ${isAuto && html`<div class="small muted">${t('ui.mon.app_metrics_hint')}</div>`}
    ${p && html`<div class="small muted">${t('ui.mon.app_needs')}: ${has('ui.app.needs.' + p.id) ? t('ui.app.needs.' + p.id) : p.needs}
      <a href=${p.docs} target="_blank" rel="noopener noreferrer">${t('ui.mon.app_docs')}</a>.
      ${p.verified === 'docs' ? t('ui.mon.app_verified_docs') : t('ui.mon.app_verified_live', { v: p.verified })}</div>`}
  </div>`;
}

// RedisField chooses the number of Redis INFO that the limits judge; with
// none chosen the monitor only checks that Redis answers.
function RedisField({ profiles, optVal, setMany, setOwn, errorOf }) {
  const [openMulti, setOpenMulti] = useState(false);
  const p = profiles.find(x => x.id === 'redis');
  if (!p) return null;
  const field = optVal('field');
  const selected = field && p.fields.find(x => x.key === field);
  const show = !!field || !!optVal('warn') || !!optVal('crit') || openMulti;
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <${Field} opt="field" error=${errorOf('field')} label=${t('ui.mon.redis_field')} hint=${t('ui.mon.redis_field_hint')}>
      <select value=${field} onChange=${(e) => setMany([['field', e.target.value]])}>
        <option value="">—</option>
        ${p.fields.map(x => html`<option value=${x.key}>${fieldLabel(x)}${x.type === 'counter' ? ' (' + t('ui.mon.app_rate') + ')' : ''}</option>`)}
      </select><//>
    ${show
      ? html`<${ValueLimits} errorOf=${errorOf} optVal=${optVal} setOwn=${setOwn} setMany=${setMany} field=${selected} fields=${p.fields} defaultField=${field} />`
      : html`<div><button type="button" class="btn sm ghost" onClick=${() => setOpenMulti(true)}>+ ${t('ui.mon.redis_multi_btn')}</button></div>`}
  </div>`;
}

// suggestName makes a name from the target (www.example.com/health -> example.com-health), so the Name field can be left empty.
function suggestName(f) {
  let s = (f.target || '').trim().toLowerCase().replace(/^[a-z][a-z0-9+.-]*:\/\//, '').replace(/^www\./, '').replace(/[?#].*$/, '');
  if (hasPort(f.type) && f.port && s) s += '-' + f.port;
  return s.replace(/[^a-z0-9_.-]+/g, '-').replace(/^[^a-z0-9]+/, '').replace(/[-._]+$/, '').slice(0, 63);
}

// splitHostPort reads "host", "host:port" or "[v6]:port".
function splitHostPort(target) {
  const v6 = /^\[([^\]]+)\](?::(\d+))?$/.exec(target);
  if (v6) return [v6[1], v6[2] || ''];
  const m = /^([^:]+):(\d+)$/.exec(target);
  return m ? [m[1], m[2]] : [target, ''];
}
function joinHostPort(host, port) {
  if (!port) return host;
  return (host.includes(':') ? '[' + host + ']' : host) + ':' + port;
}

const DNS_TYPES = ['A', 'AAAA', 'CNAME', 'MX', 'NS', 'TXT', 'SOA', 'PTR', 'SRV', 'CAA'];
// Options with their own form fields, per type.
const OWN_FIELDS = { DNS: ['query', 'qtype', 'expect'], APP: ['app', 'field'], REDIS: ['field'], POSTGRES: ['query'], MYSQL: ['query'], MSSQL: ['query'], ORACLE: ['query'] };
const SQL_TYPES = Object.keys(OWN_FIELDS).filter((k) => k !== 'DNS' && OWN_FIELDS[k].includes('query'));

const PLACEHOLDER = {
  HTTP: 'https://example.com/health', APP: '10.0.0.5 or http://10.0.0.5:8404', TCP: 'db.example.lan:5432', PING: '192.168.1.1', UDP: '10.0.0.1:ntp',
  DNS: '192.168.1.1', NTP: 'pool.ntp.org', SNMP: '10.0.0.2', SYSLOG: '10.0.0.3', EXEC: 'check_disk -w 20% -c 10% -p /', PUSH: '', SERVICE: 'nginx', TAILSCALE: 'nas', MANUAL: '', COMPOSITE: '',
  REDIS: '10.0.0.20:6379', POSTGRES: 'db.example.lan:5432', MYSQL: 'db.example.lan:3306', GRPC: 'api.example.lan:50051',
  SIP: '10.0.0.4', RADIUS: '10.0.0.5', STEAM: 'game.example.lan', SMTP: 'mail.example.lan', WEBSOCKET: 'app.example.lan', MQTT: 'broker.example.lan', AMQP: 'mq.example.lan', MONGODB: 'db.example.lan', SSH: 'host.example.lan', KAFKA: 'kafka.example.lan', MSSQL: 'db.example.lan', ORACLE: 'db.example.lan', MINECRAFT: 'mc.example.lan', SFTP: 'files.example.lan', DOCKER: 'nginx', DOMAIN: 'example.com',
};

// Options shown as their own form fields rather than in the table
// ("proto" is implied by the service types).
const META = new Set(['title', 'description', 'tags', 'group', 'policy', 'region', 'proto', 'mute', 'system-channel']);
const yes = (v) => ['yes', 'true', 'on', '1'].includes(String(v || '').toLowerCase());

function secondsToInterval(s) {
  if (!s) return '';
  if (s % 3600 === 0) return s / 3600 + 'h';
  if (s % 60 === 0) return s / 60 + 'm';
  return s + 's';
}

function ProbeResult({ r, onPickMetric, onPickSelect }) {
  const st = r.vote === 'ok' ? (r.degraded ? 'degraded' : 'ok') : r.vote === 'fail' ? 'critical' : 'unknown';
  const ev = r.evidence || {};
  const decoded = ev.decoded || [];
  const counterSet = new Set(((decoded.find(x => x.name === 'metrics.counters') || {}).value || '').split(',').filter(Boolean));
  const multiMap = Object.fromEntries(((decoded.find(x => x.name === 'metrics.multi') || {}).value || '').split(',').filter(Boolean).map(s => {
    const i = s.lastIndexOf('=');
    return i > 0 ? [s.slice(0, i), s.slice(i + 1)] : [s, ''];
  }));
  const isTruncated = decoded.some(x => x.name === 'metrics.truncated' && x.value === '1');
  const cappedAt = (decoded.find(x => x.name === 'metrics.capped') || {}).value;
  const histogramSet = new Set(((decoded.find(x => x.name === 'metrics.histogram') || {}).value || '').split(',').filter(Boolean));
  const labelPairs = parseLabelPairs(decoded);
  const metaFields = new Set(['metrics.counters', 'metrics.labels', 'metrics.truncated', 'metrics.untyped', 'metrics.multi', 'metrics.histogram', 'metrics.capped']);
  const plainDecoded = decoded.filter(f => !metaFields.has(f.name));
  const metricEntries = r.metrics ? Object.entries(r.metrics) : [];
  const appMetrics = onPickMetric ? metricEntries.filter(([k]) => k.startsWith('app.')) : [];
  const otherMetrics = onPickMetric ? metricEntries.filter(([k]) => !k.startsWith('app.')) : metricEntries;
  return html`<div class=${'banner ' + (st === 'ok' ? 'ok' : st === 'critical' ? 'error' : 'warning')}>
    <div class="col" style=${{ gap: 'var(--sp-1)' }}>
      <div class="row"><${Pill} status=${st} /> <b>${reasonText(r.reason, r.detail)}</b> <span class="muted">${msText(r.latency_ms)} · ${r.depth}</span></div>
      <div class="small">${detailText(r.detail)}</div>
      ${ev.peer && html`<div class="small ltr">${t('ui.ev.peer')}: ${ev.peer}</div>`}
      ${plainDecoded.map(f => html`<div class="small"><span class="muted">${f.name}:</span> <span class="ltr">${f.value}</span></div>`)}
      ${isTruncated && html`<div class="small" style=${{ color: 'var(--warn)' }}>${t('ui.mon.metrics_truncated')}</div>`}
      ${cappedAt && html`<div class="small" style=${{ color: 'var(--warn)' }}>${t('ui.mon.metrics_capped', { n: cappedAt })}</div>`}
      ${appMetrics.length > 0 && html`<div class="col" style=${{ gap: 'var(--sp-1)', marginTop: 'var(--sp-1)' }}>
        <div class="small muted">${t('ui.mon.pick_metric')}</div>
        <div class="chips">${appMetrics.map(([k, v]) => {
          const name = k.slice(4);
          const extra = [counterSet.has(name) ? t('ui.mon.app_rate') : '', histogramSet.has(name) ? t('ui.mon.metrics_histogram') : '', multiMap[name] ? t('ui.mon.metrics_multi', { n: multiMap[name] }) : ''].filter(Boolean).join(', ');
          return html`<button type="button" class="chip ltr" onClick=${() => onPickMetric(name)}>${name} = ${v}${extra ? ' (' + extra + ')' : ''}</button>`;
        })}</div>
      </div>`}
      ${onPickSelect && labelPairs.length > 0 && html`<div class="col" style=${{ gap: 'var(--sp-1)', marginTop: 'var(--sp-1)' }}>
        <div class="small muted">${t('ui.mon.pick_select')}</div>
        <div class="chips">${labelPairs.map(pair => html`<button type="button" class="chip ltr" onClick=${() => onPickSelect(pair)}>${pair}</button>`)}</div>
      </div>`}
      ${otherMetrics.map(([k, v]) => html`<div class="small ltr"><span class="muted">${k}:</span> ${v}</div>`)}
    </div>
  </div>`;
}

// A profile field's name: in Chinese when the interface is.
const fieldLabel = (x) => (currentLang().startsWith('zh') && x.label_zh ? x.label_zh : x.label);

export function MonitorEditor({ name }) {
  useDocTitle(name ? t('ui.edit') + ' ' + name : t('ui.mon.add'));
  const editing = !!name;
  const regions = useFetch(() => get('/regions'), []);
  const mons = useFetch(() => get('/monitors'), []);
  const schema = useFetch(() => get('/monitor_schema'), []);
  const apps = useFetch(() => listOf('/app_profiles'), []);
  const [f, setF] = useState(null);
  const [err, setErr] = useState(null);
  const [busy, setBusy] = useState(false);
  const [probe, setProbe] = useState(null);
  const [probing, setProbing] = useState(false);
  const [same, setSame] = useState(null);
  const [fault, setFault] = useState(null); // the field a save or a test was refused for

  useEffect(() => {
    if (!editing) {
      setF({ key: newKey(), type: 'HTTP', name: '', title: '', target: '', port: '', interval: '', group: '', tags: '', policy: '', region: '', description: '', mute: false, sys: false, opts: [], message: '' });
      return;
    }
    get('/monitors/' + enc(name)).then(d => {
      const o = d.opts || {};
      const opts = Object.entries(o).filter(([k]) => !META.has(k)).map(([k, v]) => ({ k, v }));
      const type = (d.row.written_type || d.row.type).toUpperCase();
      let target = d.row.target, port = '';
      if (hasPort(type)) {
        [target, port] = splitHostPort(target);
        if (port === defaultPort(type, yes(o.tls))) port = '';
      }
      setF({ etag: d.row.etag, type, name, title: o.title || '', target, port, interval: secondsToInterval(d.row.interval_s), group: o.group || '', tags: o.tags || '',
        policy: o.policy || '', region: o.region || '', description: o.description || '',
        mute: yes(o.mute), sys: yes(o['system-channel']), opts, message: '' });
    }, setErr);
  }, [name]);

  // While the target is being written: monitors that already check exactly
  // the same thing (they can share one check), and how many watch the host.
  const draftKey = f ? JSON.stringify([f.type, f.target, f.port, f.opts]) : '';
  useEffect(() => {
    if (!f || NO_TARGET.includes(f.type) || !f.target.trim()) { setSame(null); return undefined; }
    const timer = setTimeout(() => {
      post('/monitors/same_check', { record: { ...record(), name: 'x' }, exclude: name || '' }).then(setSame, () => setSame(null));
    }, 400);
    return () => clearTimeout(timer);
  }, [draftKey]);

  // An account limited to groups puts a new monitor into its only group;
  // with several it chooses.
  useEffect(() => {
    if (!editing && me.groups && me.groups.length === 1) setF((cur) => (cur && !cur.group ? { ...cur, group: me.groups[0] } : cur));
  }, [!!f]);

  // The field a refusal names is brought into view and focused.
  useEffect(() => {
    if (!fault) return;
    const box = [...document.querySelectorAll('form.card [data-opt]')].find((e) => e.dataset.opt.split(' ').includes(fault.option));
    if (!box) return;
    box.scrollIntoView({ block: 'center' });
    const input = box.querySelector('input:not([type=checkbox]), select, textarea');
    if (input) input.focus({ preventScroll: true });
  }, [fault]);

  if (!f || !schema.data) return html`<div class="page">${err || schema.error ? html`<${ErrorBox} error=${err || schema.error} />` : html`<${Loading} />`}</div>`;
  const specs = schema.data.types[f.type] || [];
  const set = (k) => (e) => setF({ ...f, [k]: e.target.value });
  // Options with their own fields live in the same list as the others.
  const optVal = (k) => (f.opts.find(o => o.k === k) || {}).v || '';
  const isMetricsReader = f.type === 'APP' && (optVal('app') === 'metrics' || (((apps.data || []).find(x => x.id === optVal('app')) || {}).reader === 'metrics'));
  const hasHTTPJson = f.type === 'HTTP' && (!!optVal('json-path').trim() || f.opts.some(o => o.k.startsWith('assert.') && /^json\s+/i.test(o.v || '')));
  const isSNMPInlineOID = f.type === 'SNMP' && optVal('version') !== '3-discovery' && !optVal('port') && !optVal('sensor');
  const showSNMPLimits = f.type === 'SNMP' && optVal('version') !== '3-discovery' && (!optVal('port') || !!optVal('value'));
  const assertMode = f.type === 'HTTP' ? 'http'
    : f.type === 'TCP' ? 'raw'
    : (f.type === 'UDP' && (optVal('template') === 'raw' || (!optVal('template') && !/:[a-zA-Z]/.test(f.target.trim())))) ? 'raw'
    : isSNMPInlineOID ? 'snmp'
    : null;
  const isOn = (k) => ['yes', 'true', 'on', '1'].includes(optVal(k));
  const judgesTime = isOn('roundtrip') && (optVal('field') === 'roundtrip' || (!optVal('field') && !(f.type === 'AMQP' && optVal('queue').trim())));
  const showLimits = (f.type === 'APP' && !!optVal('app') && (optVal('app') !== 'metrics' || !!optVal('field').trim()))
    || (f.type === 'REDIS' && (!!optVal('field') || !!optVal('warn') || !!optVal('crit')))
    || (SQL_TYPES.includes(f.type) && !!optVal('query').trim())
    || (f.type === 'AMQP' && (!!optVal('queue').trim() || isOn('roundtrip'))) || (f.type === 'MQTT' && !!optVal('topic').trim()) || (f.type === 'KAFKA' && (!!optVal('user') || !!optVal('topic') || !!optVal('field')))
    || (f.type === 'MONGODB' && (!!optVal('field').trim() || !!optVal('collection').trim() || !!optVal('json-path').trim()))
    || (hasHTTPJson || (f.type === 'HTTP' && (!!optVal('warn') || !!optVal('crit'))))
    || (f.type === 'PING' && !!optVal('value'))
    || (showSNMPLimits && (!!optVal('oid').trim() || !!optVal('sensor').trim() || (!!optVal('port').trim() && !!optVal('value').trim()) || !!optVal('warn') || !!optVal('crit')));
  const ownSet = new Set([
    ...(OWN_FIELDS[f.type] || []),
    ...(showLimits ? ['warn', 'crit'] : []),
    ...(isMetricsReader ? ['select', 'for'] : []),
    ...(assertMode ? assertManagedKeys(assertMode, f.opts, f.type === 'UDP') : []),
  ]);
  const replaceOpts = (dropSet, pairs) => {
    const kept = f.opts.filter(o => !dropSet.has(o.k));
    setF({ ...f, opts: [...kept, ...pairs.map(([k, v]) => ({ k, v }))] });
  };
  // Several options at once (choosing an application clears the number judged).
  const setOwnMany = (pairs) => {
    if (fault && pairs.some(([k]) => k === fault.option)) setFault(null);
    setF({ ...f, opts: changeOpts(f.opts, pairs, specs) });
  };
  const setOwn = (k) => (e) => setOwnMany([[k, e.target.value]]);
  // A whole address pasted into the empty target field: host:port fills both
  // fields, and a connection address as programs keep it
  // (mysql://user:password@host/db) the type and the account as well.
  const pasteAddress = async (e) => {
    const el = e.target, text = (e.clipboardData ? e.clipboardData.getData('text') : '').trim();
    if (!text || el.selectionEnd - el.selectionStart !== el.value.length) return;
    const [host, port] = splitHostPort(text);
    if (hasPort(f.type) && port) { e.preventDefault(); setF({ ...f, target: host, port }); return; }
    if (!/^(jdbc:)?[a-z][a-z0-9+.-]*:\/\/\S+$/i.test(text) || /^https?:\/\/(?![^/@\s]+:[^/@\s]+@)/i.test(text) || f.type === 'APP' || f.type === 'EXEC') return;
    e.preventDefault();
    try {
      const p = await post('/quickadd/parse', { text }), r = p.records[0];
      if (!r) throw { code: 'invalid', message: p.errors[0].msg };
      const [h, n] = hasPort(r.type) ? splitHostPort(r.target) : [r.target, ''];
      setF((now) => ({ ...now, type: r.type, target: h, port: n, opts: [...optsForType(now, r.type, schema.data.types[r.type] || []).filter(o => !(o.k in r.opts)), ...Object.entries(r.opts).map(([k, v]) => ({ k, v }))] }));
    } catch (err) { setF((now) => ({ ...now, target: text })); toastError(err); }
  };
  function record() {
    const opts = {};
    for (const o of f.opts) if (o.k.trim()) opts[o.k.trim()] = o.v;
    for (const k of ['title', 'group', 'tags', 'policy', 'region', 'description']) if (f[k].trim()) opts[k] = f[k].trim();
    if (f.mute) opts.mute = 'yes';
    else if (f.sys) opts['system-channel'] = 'yes';
    let target = NO_TARGET.includes(f.type) ? '' : f.target.trim();
    if (hasPort(f.type)) target = joinHostPort(target, f.port.trim());
    return { name: f.name.trim() || suggestName(f), type: f.type, target, interval: f.interval.trim(), opts };
  }
  const groups = [...new Set(((mons.data && mons.data.items) || []).map(r => r.group).filter(Boolean))].sort();
  // The server names the option it refused, in words for this language; the
  // key in front of them is the file's, and the field has its own label.
  const refusedFor = (e) => {
    const option = e.body && e.body.option;
    if (option) setFault({ option, text: errText(e).replace(new RegExp('^' + option.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\s?[:：]?\\s*'), '') });
  };
  const errorOf = (k) => (fault && fault.option === k ? fault.text : '');
  const errorLine = (e) => {
    const s2 = fault && e.body && e.body.option === fault.option && specs.find((x) => x.key === fault.option);
    return s2 ? optLabel(s2) + ': ' + fault.text : errText(e);
  };
  const test = async () => {
    setProbing(true);
    setProbe(null);
    setFault(null);
    try { setProbe(await post('/probe', { record: { ...record(), name: record().name || 'probe-test' } })); } catch (e) { setProbe({ error: e }); refusedFor(e); }
    setProbing(false);
  };
  const save = async (e) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    setFault(null);
    try {
      const body = { record: record(), message: f.message, encrypt_credentials: true };
      if (editing) await put('/monitors/' + enc(name), body, ifMatch(f.etag));
      else await post('/monitors', body, { 'Idempotency-Key': f.key });
      toast(t('ui.saved'));
      go('/monitors/' + enc(body.record.name));
    } catch (e2) { setErr(e2); refusedFor(e2); }
    setBusy(false);
  };
  const diags = err && err.body && !err.body.option && (err.body.diagnostics || []).filter(d => d.severity === 'error');
  // What the options' conditions ask about the check itself.
  const cond = { https: /^https:/i.test(f.target.trim()) || f.target.includes('${'), number: showLimits, raw: assertMode === 'raw', assert: false, labels: false };
  const setKeys = new Set(f.opts.filter(o => o.v !== '').map(o => o.k));
  const env = { val: optVal, set: setOwnMany, errorOf, defaults: schema.data.defaults, opts: f.opts, specs, self: name, monitors: (mons.data && mons.data.items) || [],
    setHeaders: (pairs) => replaceOpts(new Set(f.opts.filter(o => o.k.startsWith('header.')).map(o => o.k)), pairs) };
  const inSection = (sec) => specs.filter(s => s.section === sec && !ownSet.has(s.key) && (setKeys.has(s.key) || optApplies(s.needs, specs, optVal, cond)));
  const rules = [assertMode && f.opts.some(o => ownSet.has(o.k) && !['warn', 'crit', 'for'].includes(o.k)) && t('ui.assert.section'), (optVal('warn') || optVal('crit')) && t('ui.val.section')].filter(Boolean);
  // Options the form does not know (written in the file, or a newer
  // node's) stay as they are and can be edited as text.
  const isOther = (o) => !o.k.startsWith('header.') && !ownSet.has(o.k) && o.k !== 'share' && (o.custom || !specs.some(s => s.key === o.k));
  const setRaw = (i, patch) => setF({ ...f, opts: f.opts.map((o, j) => (j === i ? { ...o, ...patch } : o)) });
  // The description stands beside the notice, or on its own when the region does.
  const manyRegions = !!regions.data && regions.data.items.length > 1;
  const about = html`<${Field} label=${t('ui.description')}><textarea rows="2" value=${f.description} onInput=${set('description')}></textarea><//>`;
  return html`<div class="page">
    <div class="row"><a href=${editing ? '#/monitors/' + enc(name) : '#/monitors'} class="muted">← ${t('ui.back')}</a></div>
    <form class="card mon-form" onSubmit=${save} noValidate>
      <div class="hd"><h2>${editing ? html`${t('ui.edit')} <span class="hd-name ltr">${name}</span>` : t('ui.mon.add')}</h2></div>
      <div class="bd form">
        <div class="two">
          <${Field} label=${t('ui.type')} hint=${editing && f.type === 'PUSH' ? t('ui.mon.push_type_locked') : t('ui.mon.type_hint.' + f.type)}>
            <select value=${f.type} onChange=${(e) => setF({ ...f, type: e.target.value, port: e.target.value === 'TCP' ? TCP_START_PORT : '', opts: optsForType(f, e.target.value, schema.data.types[e.target.value] || []) })} disabled=${editing && f.type === 'PUSH'}>
              ${TYPE_GROUPS.map(([, list], i) => html`${i > 0 && html`<hr />`}${list.map(x => html`<option value=${x}>${x === 'HTTP' ? 'HTTP(S)' : x} — ${t('ui.mon.tname.' + x)}</option>`)}`)}
            </select><//>
          <${Field} opt="interval" error=${errorOf('interval')} label=${t('ui.interval')} hint=${t('ui.mon.interval_hint')}><${DurationInput} value=${f.interval} onValue=${(v) => setF({ ...f, interval: v })} min="1s" max="720h" fallback=${f.type === 'DOMAIN' ? '6h' : schema.data.defaults.interval} /><//>
        </div>
        ${!NO_TARGET.includes(f.type) && !hasPort(f.type) && html`<${Field} opt="target" error=${errorOf('target')} label=${t('ui.target')} hint=${t('ui.mon.target_hint.' + f.type)}>
          <input type="text" class="ltr" value=${f.target} onInput=${set('target')} onPaste=${pasteAddress} placeholder=${PLACEHOLDER[f.type]} required /><//>`}
        ${hasPort(f.type) && html`<div class="two host-port">
          <${Field} opt="target" error=${errorOf('target')} label=${t('ui.mon.host')} hint=${t('ui.mon.host_hint')}>
            <input type="text" class="ltr" value=${f.target} onInput=${set('target')} onPaste=${pasteAddress} placeholder=${splitHostPort(PLACEHOLDER[f.type])[0]} required /><//>
          <${Field} label=${t('ui.mon.port')} hint=${DEFAULT_PORT[f.type] ? t('ui.mon.port_default', { port: defaultPort(f.type, isOn('tls')) }) : t('ui.mon.port_pick')}>
            ${DEFAULT_PORT[f.type]
              ? html`<input type="number" class="ltr" min="1" max="65535" value=${f.port} onInput=${set('port')} placeholder=${defaultPort(f.type, isOn('tls'))} />`
              : html`<input type="text" inputmode="numeric" pattern="[0-9]{1,5}" maxlength="5" class="ltr" list="common-ports" value=${f.port} onInput=${(e) => setF({ ...f, port: e.target.value.replace(/\D/g, '') })} placeholder=${TCP_START_PORT} required />
              <datalist id="common-ports">${COMMON_PORTS.map(([n, label]) => html`<option value=${String(n)}>${label}</option>`)}</datalist>`}<//>
        </div>`}
        ${same && same.same.length > 0 && html`<div class="banner warning"><div class="col" style=${{ gap: 'var(--sp-2)' }}>
          <div>${t('ui.mon.same_check', { names: same.same.map(m => m.title || m.name).join(', ') })}</div>
          <label class="row nowrap"><input type="checkbox" checked=${optVal('share') === 'yes'} onChange=${(e) => setOwn('share')({ target: { value: e.target.checked ? 'yes' : '' } })} />
            <span>${t('ui.mon.share')}</span></label>
          <div class="small muted">${t('ui.mon.share_hint')}</div>
        </div></div>`}
        ${(() => {
          const targetHost = (f.target || '').trim().toLowerCase().replace(/^[a-z][a-z0-9+.-]*:\/\/(?:[^/@]+@)?/, '').split('/')[0].replace(/:\d+$/, '');
          const isLocalTarget = !NO_TARGET.includes(f.type) && /^(localhost|127\.\d+\.\d+\.\d+|\[::1\]|::1|169\.254\.169\.254)$/.test(targetHost);
          const hasPlainURLAuth = /^[a-z][a-z0-9+.-]*:\/\/[^/@\s]+:[^/@\s]+@/i.test(f.target || '') && !(f.target || '').includes('${secret:');
          const usesSaved = [f.target, ...f.opts.map(o => o.v)].some(v => /\$\{(secret|env):/.test(v || '')) || (SQL_TYPES.includes(f.type) && optVal('query'));
          const hasPlainOptAuth = ['basic', 'bearer', 'header.Authorization'].some(k => { const v = optVal(k); return v && !v.includes('${secret:'); });
          return html`
            ${isLocalTarget && html`<div class="banner warning small">${t('ui.mon.local_target_warn')}</div>`}
            ${editing && me.role !== 'admin' && usesSaved && html`<div class="banner info small">${t('ui.mon.admin_check')}</div>`}
            ${(hasPlainURLAuth || (hasPlainOptAuth && me.role !== 'admin')) && html`<div class="banner warning small">${t('ui.mon.plaintext_secret_warn')}</div>`}
          `;
        })()}
        ${same && same.same.length === 0 && same.host > 0 && html`<div class="small muted">${t('ui.mon.same_host', { n: same.host })}</div>`}
        <${OptGrid} two list=${inSection('check')} env=${env} />
        ${SQL_TYPES.includes(f.type) && html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
          <${Field} opt="query" error=${errorOf('query')} label=${t('ui.mon.sql_query')} hint=${t(f.type === 'MSSQL' ? 'ui.mon.sql_query_hint.mssql' : 'ui.mon.sql_query_hint')}>
            <input type="text" class="ltr" value=${optVal('query')} onInput=${setOwn('query')} placeholder="SELECT count(*) FROM orders" /><//>
          ${optVal('query').trim() && html`<${ValueLimits} errorOf=${errorOf} optVal=${optVal} setOwn=${setOwn} />`}
        </div>`}
        ${['AMQP', 'KAFKA', 'MONGODB', 'MQTT'].includes(f.type) && showLimits && html`<${ValueLimits} errorOf=${errorOf} optVal=${optVal} setOwn=${setOwn} field=${judgesTime ? { unit: 'ms' } : null} />`}
        ${f.type === 'REDIS' && html`<${RedisField} errorOf=${errorOf} profiles=${apps.data || []} optVal=${optVal} setMany=${setOwnMany} setOwn=${setOwn} />`}
        ${f.type === 'APP' && html`<${AppFields} errorOf=${errorOf} profiles=${apps.data || []} optVal=${optVal} setMany=${setOwnMany} setOwn=${setOwn} probe=${probe} />`}
        ${f.type === 'DNS' && html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
          <div class="two">
            <${Field} opt="query" error=${errorOf('query')} label=${t('ui.mon.dns_query')} hint=${t('ui.mon.dns_query_hint')}>
              <input type="text" class="ltr" value=${optVal('query')} onInput=${setOwn('query')} placeholder="www.example.com" /><//>
            <${Field} opt="qtype" error=${errorOf('qtype')} label=${t('ui.mon.dns_qtype')} hint=${optVal('query') ? '' : t('ui.mon.dns_qtype_hint')}>
              <select value=${optVal('qtype') || 'A'} onChange=${setOwn('qtype')} disabled=${!optVal('query')}>${DNS_TYPES.map(x => html`<option value=${x}>${x}</option>`)}</select><//>
          </div>
          <${Field} opt="expect" error=${errorOf('expect')} label=${t('ui.mon.dns_expect')} hint=${t('ui.mon.dns_expect_hint')}>
            <input type="text" class="ltr" value=${optVal('expect')} onInput=${setOwn('expect')} disabled=${!optVal('query')} placeholder="203.0.113.10" /><//>
        </div>`}
        <div class="two">
          <${Field} opt="name" error=${errorOf('name')} label=${t('ui.name')} hint=${!editing && !f.name && suggestName(f) ? t('ui.mon.name_auto', { name: suggestName(f) }) : t('ui.mon.name_hint')}><input type="text" class="ltr" value=${f.name} onInput=${set('name')} placeholder=${editing ? '' : suggestName(f)} required=${editing} pattern="[A-Za-z0-9][A-Za-z0-9_.\\-]{0,62}" /><//>
          <${Field} label=${t('ui.title')}><input type="text" value=${f.title} onInput=${set('title')} placeholder=${f.name || suggestName(f)} /><//>
        </div>
        <div class="two">
          <${Field} label=${t('ui.group')} hint=${groups.length ? t('ui.mon.group_hint', { groups: groups.slice(0, 6).join(', ') + (groups.length > 6 ? ' …' : '') }) : t('ui.mon.group_hint_none')}>
            ${me.groups ? html`<select value=${f.group} onChange=${set('group')} required>
              ${!f.group && html`<option value="">${t('ui.group.choose')}</option>`}
              ${[...new Set([...me.groups, ...(f.group ? [f.group] : [])])].map(g => html`<option value=${g}>${g}</option>`)}</select>`
            : html`<input type="text" list="groups" value=${f.group} onInput=${set('group')} placeholder=${t('ui.ov.ungrouped')} autocomplete="off" />
            <datalist id="groups">${groups.map(g => html`<option value=${g} />`)}</datalist>`}<//>
          <${Field} label=${t('ui.tags')} hint=${t('ui.mon.tags_hint')}><input type="text" class="ltr" value=${f.tags} onInput=${set('tags')} placeholder="env:prod,db" /><//>
        </div>
        <div class="two">
          <${Field} label=${t('ui.mon.notify')} hint=${f.mute ? t('ui.mon.mute_hint') : f.sys ? t('ui.mon.system_channel_hint') : t('ui.mon.notify_hint')}>
            <select value=${f.mute ? 'mute' : f.sys ? 'sys' : ''} onChange=${(e) => setF({ ...f, mute: e.target.value === 'mute', sys: e.target.value === 'sys' })}>
              <option value="">${t('ui.mon.route_alert')}</option><option value="sys">${t('ui.mon.route_system')}</option><option value="mute">${t('ui.mon.mute')}</option></select><//>
          ${!manyRegions && about}
          ${manyRegions && html`<${Field} label=${t('ui.region.field')} hint=${t('ui.region.field_hint')}>
            <select value=${f.region || 'global'} onChange=${(e) => setF({ ...f, region: e.target.value === 'global' ? '' : e.target.value })}>
              ${regions.data.items.map(rg => html`<option value=${rg.name}>${regionTitle(rg.name)}</option>`)}
            </select><//>`}
        </div>
        ${manyRegions && about}
        <${OptSection} id="judge" list=${inSection('judge')} env=${env} set=${rules}>
          ${assertMode && html`<${AssertionBuilder} errorOf=${errorOf} key=${assertMode + ':' + (name || 'new')} mode=${assertMode} isUDP=${f.type === 'UDP'} opts=${f.opts} onReplace=${replaceOpts} />`}
          ${(hasHTTPJson || (f.type === 'HTTP' && (!!optVal('warn') || !!optVal('crit')))) && html`<${ValueLimits} errorOf=${errorOf} optVal=${optVal} setOwn=${setOwn} />`}
          ${showSNMPLimits && (!!optVal('oid').trim() || !!optVal('sensor').trim() || (!!optVal('port').trim() && !!optVal('value').trim()) || !!optVal('warn') || !!optVal('crit')) && html`<${ValueLimits} errorOf=${errorOf} optVal=${optVal} setOwn=${setOwn} field=${optVal('sensor') ? { unit: '°C' } : null} />`}
          ${f.type === 'PING' && optVal('value') && html`<${ValueLimits} errorOf=${errorOf} optVal=${optVal} setOwn=${setOwn} field=${{ unit: optVal('value') === 'loss' ? '%' : 'ms' }} />`}<//>
        <${OptSection} id="connect" list=${inSection('connect')} env=${env} />
        <${OptSection} id="timing" list=${inSection('timing')} env=${env} />
        <${OptSection} id="alert" list=${inSection('alert')} env=${env} />
        <${OptSection} id="other" list=${[]} env=${env} set=${f.opts.filter(isOther).map(o => o.k)}>
          <p class="small muted" style=${{ margin: 0 }}>${t('ui.sec.other_hint')}</p>
          ${f.opts.map((o, i) => isOther(o) && html`<div class="hdr-row" data-opt=${o.k}>
            <input type="text" class="ltr" value=${o.k} aria-label=${t('ui.key')} placeholder=${t('ui.key')} onInput=${(e) => setRaw(i, { k: e.target.value.trim(), custom: true })} />
            <input type="text" class="ltr" value=${o.v} aria-label=${t('ui.value')} placeholder=${t('ui.value')} onInput=${(e) => setRaw(i, { v: e.target.value })} />
            <button type="button" class="btn sm ghost" onClick=${() => setF({ ...f, opts: f.opts.filter((_, j) => j !== i) })} aria-label=${t('ui.remove')}>✕</button></div>`)}
          <div><button type="button" class="btn sm" onClick=${() => setF({ ...f, opts: [...f.opts, { k: '', v: '', custom: true }] })}>+ ${t('ui.mon.add_option')}</button></div><//>
        ${editing && html`<${Field} label=${t('ui.config.message')}><input type="text" value=${f.message} onInput=${set('message')} placeholder=${t('ui.config.message_ph')} /><//>`}
        ${err && html`<div class="banner error"><div>${errorLine(err)}${diags && diags.length > 1 && html`<ul class="small">${diags.map(d => html`<li class="ltr">${d.pos.line}:${d.pos.col} ${d.message}</li>`)}</ul>`}</div></div>`}
        ${probe && (probe.error ? html`<div class="banner error">${errorLine(probe.error)}</div>` : html`<${ProbeResult} r=${probe} onPickMetric=${f.type === 'APP' ? (m) => setOwn('field')({ target: { value: m } }) : null} onPickSelect=${isMetricsReader ? (s) => setOwn('select')({ target: { value: s } }) : null} />`)}
        <div class="row">
          ${!NO_TARGET.includes(f.type) && html`<button type="button" class="btn" onClick=${test} disabled=${probing || !f.target}>${probing ? html`<span class="spin"></span>` : ''} ${t('ui.mon.test_now')}</button>`}
          <div class="spacer"></div>
          <a class="btn" href=${editing ? '#/monitors/' + enc(name) : '#/monitors'}>${t('ui.cancel')}</a>
          <button class="btn primary" disabled=${busy}>${t('ui.save')}</button>
        </div>
      </div>
    </form>
  </div>`;
}

// QuickAdd adds monitors from lines of text. Their region is filled in
// from the list's filter, else global; an account limited to groups puts
// them into one of its groups.
// Lines the quick add understands, shown under the box for copying: one
// item per line.
// The full example's title is in the console's language (quoted when it
// has a space), so an English console shows no Chinese.
const exTitle = () => { const v = t('ui.quick.ex_title'); return /\s/.test(v) ? '"' + v + '"' : v; };
const quickExamples = () => [
  ['https://www.example.com', 'http'], ['http://1.3.5.7:8080', 'http'], ['ping 1.1.1.1', 'ping'], ['icmp 9.9.9.9', 'ping'],
  ['tcp 12.23.23.23:22', 'tcp'], ['10.0.0.5:5432', 'tcp'], ['mysql://user:password@db.example.com/shop', 'conn'], ['udp 8.8.8.8:53', 'udp'], ['udp 10.0.0.1:ntp', 'udp_kw'],
  ['https://shop.example.com name=shop tags=env:prod', 'opts'],
  ['https://pay.example.com name=pay title=' + exTitle() + ' region=global scope=wan group=payments tags=env:prod,tier:1 policy=default', 'full'],
];

export function QuickAdd({ onClose, onDone, region = '' }) {
  const regions = useFetch(() => get('/regions'), []);
  const [where, setWhere] = useState({ group: me.groups && me.groups.length === 1 ? me.groups[0] : '', region });
  const [text, setText] = useState('');
  const [parsed, setParsed] = useState(null);
  const [pick, setPick] = useState(new Set());
  const [busy, setBusy] = useState(false);
  const parse = async () => {
    try {
      const r = await post('/quickadd/parse', { text });
      setParsed(r);
      setPick(new Set(r.records.map((_, i) => i)));
    } catch (e) { toastError(e); }
  };
  const add = async () => {
    setBusy(true);
    let n = 0;
    for (const [i, r] of parsed.records.entries()) {
      if (!pick.has(i)) continue;
      try {
        const opts = { ...r.opts };
        if (where.group) opts.group = where.group;
        if (where.region && where.region !== 'global') opts.region = where.region;
        await addQuick({ ...r, opts }, 'quick add');
        n++;
      } catch (e) { toast(r.name + ': ' + errText(e), 'error'); }
    }
    setBusy(false);
    toast(t('ui.quick.added', { n }));
    onDone();
  };
  return html`<${Modal} wide title=${t('ui.mon.quick_add')} onClose=${onClose} footer=${parsed ? html`
      <button class="btn" onClick=${() => setParsed(null)}>${t('ui.back')}</button>
      <button class="btn primary" disabled=${busy || !pick.size || (me.groups && !where.group)} onClick=${add}>${t('ui.quick.add_n', { n: pick.size })}</button>` : html`
      <button class="btn" onClick=${onClose}>${t('ui.cancel')}</button>
      <button class="btn primary" disabled=${!text.trim()} onClick=${parse}>${t('ui.quick.preview')}</button>`}>
    ${!parsed ? html`<div class="form">
      <p class="muted small">${t('ui.quick.hint')}</p>
      <textarea class="ltr mono" rows="8" value=${text} onInput=${(e) => setText(e.target.value)} aria-label=${t('ui.mon.quick_add')}></textarea>
      <div class="quick-examples">
        <div class="small muted">${t('ui.quick.examples')}</div>
        <table class="tbl small"><tbody>${quickExamples().map(([ex, k]) => html`<tr>
          <td><code class="ltr">${ex}</code></td><td class="muted">${t('ui.quick.ex.' + k)}</td>
          <td class="right nowrap"><button type="button" class="btn sm" onClick=${() => setText((text.trim() ? text.replace(/\s*$/, '\n') : '') + ex)}>${t('ui.quick.insert')}</button>
            <${Copy} text=${ex} /></td></tr>`)}</tbody></table>
      </div>
    </div>` : html`<div class="col">
      <div class="two">
        ${me.groups && me.groups.length > 1 && html`<${Field} label=${t('ui.group')}>
          <select value=${where.group} onChange=${(e) => setWhere({ ...where, group: e.target.value })}>
            ${!where.group && html`<option value="">${t('ui.group.choose')}</option>`}
            ${me.groups.map(g => html`<option value=${g}>${g}</option>`)}</select><//>`}
        ${regions.data && regions.data.items.length > 1 && html`<${Field} label=${t('ui.region.field')}>
          <select value=${where.region || 'global'} onChange=${(e) => setWhere({ ...where, region: e.target.value })}>
            ${regions.data.items.map(rg => html`<option value=${rg.name}>${regionTitle(rg.name)}</option>`)}</select><//>`}
      </div>
      ${parsed.errors.map(e => html`<div class="banner error small">${t('ui.quick.line', { line: e.line })}: ${e.msg}</div>`)}
      <table class="tbl"><tbody>${parsed.records.map((r, i) => html`<tr>
        <td style=${{ width: '28px' }}><input type="checkbox" checked=${pick.has(i)} onChange=${() => { const s = new Set(pick); s.has(i) ? s.delete(i) : s.add(i); setPick(s); }} /></td>
        <td><code class="ltr">${quickText(r)}</code>${r.warnings.map(w => html`<div class="small warn-text">${w}</div>`)}</td>
      </tr>`)}</tbody></table>
    </div>`}
  <//>`;
}
