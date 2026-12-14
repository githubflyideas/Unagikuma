// Monitor editor and quick add. Both write records into monitors.conf.
import { html, useState, useEffect } from '../lib.js';
import { t, has, detailText, currentLang } from '../i18n.js';
import { get, post, put, ifMatch, newKey, me, listOf } from '../api.js';
import { useFetch, Loading, ErrorBox, Field, Modal, Pill, msText, reasonText, enc, go, toast, toastError, errText, useDocTitle, regionTitle, Copy, Combo, PRESETS } from '../ui.js';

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
const hasPort = (type) => type in DEFAULT_PORT;
// Types with nothing to reach: PUSH waits for a call, MANUAL holds a status, COMPOSITE follows other monitors.
const NO_TARGET = ['PUSH', 'MANUAL', 'COMPOSITE'];
// Options a new monitor of the type must have.
const REQUIRED_OPTS = { MANUAL: [['status', 'up']], COMPOSITE: [['members', '']] };
// The option rows after the type changes: rows the old type added and the
// person left as they were go, the new type's required rows come in.
const optsForType = (f, next) => {
  const added = REQUIRED_OPTS[f.type] || [];
  const kept = f.opts.filter(o => o.k.trim() && !added.some(([k, v]) => o.k === k && o.v === v));
  return [...kept, ...(REQUIRED_OPTS[next] || []).filter(([k]) => !kept.some(o => o.k === k)).map(([k, v]) => ({ k, v }))];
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

// ValueLimits edits warn= and crit= right under the metric being judged.
function ValueLimits({ optVal, setOwn, field }) {
  const [exWarn, exCrit] = limitExamples(field);
  const isRate = field && field.type === 'counter';
  return html`<div class="two">
    <${Field} label=${t('ui.val.warn')} hint=${isRate ? t('ui.val.warn_rate_hint') : t('ui.val.warn_hint')}>
      <input type="text" class="ltr" value=${optVal('warn')} onInput=${setOwn('warn')} placeholder=${t('ui.mon.opt_example', { v: exWarn })} /><//>
    <${Field} label=${t('ui.val.crit')} hint=${t('ui.val.crit_hint')}>
      <input type="text" class="ltr" value=${optVal('crit')} onInput=${setOwn('crit')} placeholder=${t('ui.mon.opt_example', { v: exCrit })} /><//>
  </div>`;
}

// AppFields chooses the application an APP monitor watches and the number
// of its status page that is judged.
function AppFields({ profiles, optVal, setMany, setOwn, probe }) {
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
      <${Field} label=${t('ui.mon.app')} hint=${t('ui.mon.app_hint')}>
        <select value=${app} onChange=${(e) => setMany([['app', e.target.value], ['field', '']])} required>
          <option value="">—</option>
          <option value="metrics">${t('ui.mon.app_metrics')}</option>
          ${profiles.filter(x => x.transport === 'http').map(x => html`<option value=${x.id}>${x.title}</option>`)}
        </select><//>
      ${isAuto ? html`<${Field} label=${t('ui.mon.app_field')} hint=${t('ui.mon.app_metrics_field_hint')}>
        <input type="text" class="ltr" list="discovered-metrics" value=${field} onInput=${setOwn('field')} placeholder=${t('ui.mon.app_metrics_field_ph')} />
        <datalist id="discovered-metrics">${discovered.map(m => html`<option value=${m.key}>${m.val}${counterSet.has(m.key) ? ' (' + t('ui.mon.app_rate') + ')' : ''}</option>`)}</datalist><//>`
      : html`<${Field} label=${t('ui.mon.app_field')} hint=${t('ui.mon.app_field_hint')}>
        <select value=${field} disabled=${!p} onChange=${(e) => setMany([['app', p.id], ['field', e.target.value === primary ? '' : e.target.value]])}>
          ${p && p.fields.map(x => html`<option value=${x.key}>${fieldLabel(x)}${x.type === 'counter' ? ' (' + t('ui.mon.app_rate') + ')' : ''}</option>`)}
        </select><//>`}
    </div>
    ${(p || (isAuto && field.trim())) && html`<${ValueLimits} optVal=${optVal} setOwn=${setOwn} field=${selected} />`}
    ${liveMetric !== undefined && html`<div class="small muted">${t('ui.mon.app_live_val', { v: String(liveMetric) })}${isAutoCounter || (selected && selected.type === 'counter') ? ' (' + t('ui.mon.app_rate') + ')' : ''}${isAuto && multiMap[field] ? ' · ' + t('ui.mon.metrics_multi', { n: multiMap[field] }) : ''}${isAuto && untypedSet.has(field) ? ' · ' + t('ui.mon.metrics_untyped') : ''}${isAuto && histogramSet.has(field) ? ' · ' + t('ui.mon.metrics_histogram') : ''}</div>`}
    ${isMetricsReader && html`<div class="two">
      <${Field} label=${t('ui.mon.select_label')} hint=${t('ui.opt.select').split(' — ').slice(1).join(' — ')}>
        <input type="text" class="ltr" value=${optVal('select')} onInput=${setOwn('select')} placeholder="proxy=www" /><//>
      <${Field} label=${t('ui.mon.for_label')} hint=${t('ui.opt.for').split(' — ').slice(1).join(' — ')}>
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
function RedisField({ profiles, optVal, setMany, setOwn }) {
  const p = profiles.find(x => x.id === 'redis');
  if (!p) return null;
  const field = optVal('field');
  const selected = field && p.fields.find(x => x.key === field);
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <${Field} label=${t('ui.mon.redis_field')} hint=${t('ui.mon.redis_field_hint')}>
      <select value=${field} onChange=${(e) => setMany([['field', e.target.value]])}>
        <option value="">—</option>
        ${p.fields.map(x => html`<option value=${x.key}>${fieldLabel(x)}${x.type === 'counter' ? ' (' + t('ui.mon.app_rate') + ')' : ''}</option>`)}
      </select><//>
    ${field && html`<${ValueLimits} optVal=${optVal} setOwn=${setOwn} field=${selected} />`}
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
const OWN_FIELDS = { DNS: ['query', 'qtype', 'expect'], APP: ['app', 'field'], REDIS: ['field'], POSTGRES: ['query'], MYSQL: ['query'] };

const PLACEHOLDER = {
  HTTP: 'https://example.com/health', APP: '10.0.0.5 or http://10.0.0.5:8404', TCP: 'db.example.lan:5432', PING: '192.168.1.1', UDP: '10.0.0.1:ntp',
  DNS: '192.168.1.1', NTP: 'pool.ntp.org', SNMP: '10.0.0.2', SYSLOG: '10.0.0.3', EXEC: 'check_disk -w 20% -c 10% -p /', PUSH: '', SERVICE: 'nginx', TAILSCALE: 'nas', MANUAL: '', COMPOSITE: '',
  REDIS: '10.0.0.20:6379', POSTGRES: 'db.example.lan:5432', MYSQL: 'db.example.lan:3306', GRPC: 'api.example.lan:50051',
  SIP: '10.0.0.4', RADIUS: '10.0.0.5', STEAM: 'game.example.lan', SMTP: 'mail.example.lan', WEBSOCKET: 'app.example.lan', MQTT: 'broker.example.lan', AMQP: 'mq.example.lan', MONGODB: 'db.example.lan', SSH: 'host.example.lan', KAFKA: 'kafka.example.lan', MSSQL: 'db.example.lan', ORACLE: 'db.example.lan', MINECRAFT: 'mc.example.lan', SFTP: 'files.example.lan', DOCKER: 'nginx', DOMAIN: 'example.com',
};

// An example value of each option, shown in the value box; what the
// option does is in the language catalogue (ui.opt.<key>).
const OPT_EXAMPLE = {
  timeout: '5s', retry: '15s', attempts: '3', 'recover-attempts': '2', degraded: '800ms', scope: 'wan', authorized: 'yes', family: '6',
  'on-filtered': 'abstain', parent: 'core-gw', 'cert-days': '30', 'cert-critical-days': '7', handler: 'restart-web $SERVICESTATE$',
  method: 'POST', expect: '200-299', keyword: 'OK', 'keyword-regex': 'version [0-9.]+', absent: 'Maintenance', 'json-path': '$.status',
  'json-expect': 'up', 'json-expect-num': '< 500', body: '{"ping":1}', host: 'www.example.com', basic: 'user:${secret:web_pw}',
  bearer: '${secret:api_token}', proxy: 'http://10.0.0.8:3128', 'no-follow': 'yes', insecure: 'yes', 'user-agent': 'unagikuma',
  'header.Authorization': 'Bearer ${secret:api_token}', send: 'PING\\r\\n', 'send-hex': '0a0b0c', 'expect-hex': '0d0e', 'expect-regex': '^\\+OK',
  tls: 'yes', servername: 'mail.example.com', count: '3', loss: '20%', rtt: '150ms', size: '64', query: 'www.example.com', qtype: 'AAAA',
  rcode: 'NOERROR', recurse: 'no', community: '${secret:snmp_ro}', version: '2c', oid: '1.3.6.1.2.1.1.3.0', 'expect-program': '100003',
  'accept-from': 'any', 'expect-all': '10.0.0.1,10.0.0.2', password: '${secret:db_pw}', user: 'monitor', role: 'master', database: 'app',
  ssl: 'yes', service: 'grpc.health.v1.Health', socket: '/var/run/docker.sock', days: '30', 'critical-days': '7', rdap: 'https://rdap.example.net/',
  whois: 'whois.example.net', 'expect-num': '> 0', args: '-w 20% -c 10%', address: '10.0.0.21', period: '24h', grace: '2h',
  aa: 'yes', 'allow-metadata': 'yes', 'expect-len': '48', fallback: 'off', 'host-check': 'off', 'max-offset': '500ms', 'max-stratum': '4',
  'min-answers': '2', retransmit: '2', 'src-port': '1024', template: 'snmp',
  auth: 'sha', 'auth-pass': '${secret:snmp_auth}', priv: 'aes', 'priv-pass': '${secret:snmp_priv}', port: 'Gi0/1', sensor: 'Inlet',
  profile: 'huawei', value: 'util', warn: '70', crit: '90', change: '50%', compare: '24h', min: '10', for: '5m', direction: 'up',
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
const fieldLabel = (x) => (currentLang() === 'zh' && x.label_zh ? x.label_zh : x.label);

export function MonitorEditor({ name }) {
  useDocTitle(name ? t('ui.edit') + ' ' + name : t('ui.mon.add'));
  const editing = !!name;
  const regions = useFetch(() => get('/regions'), []);
  const mons = useFetch(() => get('/monitors'), []);
  const optList = useFetch(() => get('/monitor_options'), []);
  const apps = useFetch(() => listOf('/app_profiles'), []);
  const [f, setF] = useState(null);
  const [err, setErr] = useState(null);
  const [busy, setBusy] = useState(false);
  const [probe, setProbe] = useState(null);
  const [probing, setProbing] = useState(false);
  const [same, setSame] = useState(null);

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
        if (port === DEFAULT_PORT[type]) port = '';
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

  if (!f) return html`<div class="page">${err ? html`<${ErrorBox} error=${err} />` : html`<${Loading} />`}</div>`;
  const set = (k) => (e) => setF({ ...f, [k]: e.target.value });
  const setOpt = (i, k, v) => { const opts = f.opts.slice(); opts[i] = { ...opts[i], [k]: v }; setF({ ...f, opts }); };
  // Options with their own fields live in the same list as the others.
  const optVal = (k) => (f.opts.find(o => o.k === k) || {}).v || '';
  const isMetricsReader = f.type === 'APP' && (optVal('app') === 'metrics' || (((apps.data || []).find(x => x.id === optVal('app')) || {}).reader === 'metrics'));
  const showLimits = (f.type === 'APP' && !!optVal('app') && (optVal('app') !== 'metrics' || !!optVal('field').trim()))
    || (f.type === 'REDIS' && !!optVal('field'))
    || ((f.type === 'POSTGRES' || f.type === 'MYSQL') && !!optVal('query').trim());
  const own = [...(OWN_FIELDS[f.type] || []), ...(showLimits ? ['warn', 'crit'] : []), ...(isMetricsReader ? ['select', 'for'] : [])];
  // Several options at once (choosing an application clears the number judged).
  const setOwnMany = (pairs) => {
    let opts = f.opts.filter(o => !pairs.some(([k]) => k === o.k));
    for (const [k, v] of pairs) if (v) opts = [...opts, { k, v }];
    setF({ ...f, opts });
  };
  const setOwn = (k) => (e) => {
    const v = e.target.value;
    const opts = f.opts.filter(o => o.k !== k);
    setF({ ...f, opts: v ? [...opts, { k, v }] : opts });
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
  const test = async () => {
    setProbing(true);
    setProbe(null);
    try { setProbe(await post('/probe', { record: { ...record(), name: record().name || 'probe-test' } })); } catch (e) { setProbe({ error: e }); }
    setProbing(false);
  };
  const save = async (e) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      const body = { record: record(), message: f.message };
      if (editing) await put('/monitors/' + enc(name), body, ifMatch(f.etag));
      else await post('/monitors', body, { 'Idempotency-Key': f.key });
      toast(t('ui.saved'));
      go('/monitors/' + enc(body.record.name));
    } catch (e2) { setErr(e2); }
    setBusy(false);
  };
  // The options this type takes, as the server's checks accept them.
  const suggestions = (optList.data && optList.data[f.type]) || [];
  const diags = err && err.body && err.body.diagnostics;
  return html`<div class="page">
    <div class="row"><a href=${editing ? '#/monitors/' + enc(name) : '#/monitors'} class="muted">← ${t('ui.back')}</a></div>
    <form class="card" onSubmit=${save}>
      <div class="hd"><h2>${editing ? html`${t('ui.edit')} <span class="hd-name ltr">${name}</span>` : t('ui.mon.add')}</h2></div>
      <div class="bd form">
        <${Field} label=${t('ui.type')} hint=${editing && f.type === 'PUSH' ? t('ui.mon.push_type_locked') : t('ui.mon.type_hint.' + f.type)}>
          <select value=${f.type} onChange=${(e) => setF({ ...f, type: e.target.value, port: e.target.value === 'TCP' ? TCP_START_PORT : '', opts: optsForType(f, e.target.value) })} disabled=${editing && f.type === 'PUSH'}>
            ${TYPE_GROUPS.map(([, list], i) => html`${i > 0 && html`<hr />`}${list.map(x => html`<option value=${x}>${x} — ${t('ui.mon.tname.' + x)}</option>`)}`)}
          </select><//>
        <div class="two">
          <${Field} label=${t('ui.name')} hint=${!editing && !f.name && suggestName(f) ? t('ui.mon.name_auto', { name: suggestName(f) }) : t('ui.mon.name_hint')}><input type="text" class="ltr" value=${f.name} onInput=${set('name')} placeholder=${editing ? '' : suggestName(f)} required=${editing} pattern="[A-Za-z0-9][A-Za-z0-9_.\\-]{0,62}" /><//>
          <${Field} label=${t('ui.title')}><input type="text" value=${f.title} onInput=${set('title')} placeholder=${f.name || suggestName(f)} /><//>
        </div>
        ${!NO_TARGET.includes(f.type) && !hasPort(f.type) && html`<${Field} label=${t('ui.target')} hint=${t('ui.mon.target_hint.' + f.type)}>
          <input type="text" class="ltr" value=${f.target} onInput=${set('target')} placeholder=${PLACEHOLDER[f.type]} required /><//>`}
        ${hasPort(f.type) && html`<div class="two">
          <${Field} label=${t('ui.mon.host')} hint=${t('ui.mon.host_hint')}>
            <input type="text" class="ltr" value=${f.target} onInput=${set('target')} placeholder=${splitHostPort(PLACEHOLDER[f.type])[0]} required /><//>
          <${Field} label=${t('ui.mon.port')} hint=${DEFAULT_PORT[f.type] ? t('ui.mon.port_default', { port: DEFAULT_PORT[f.type] }) : t('ui.mon.port_pick')}>
            ${DEFAULT_PORT[f.type]
              ? html`<input type="number" class="ltr" min="1" max="65535" value=${f.port} onInput=${set('port')} placeholder=${DEFAULT_PORT[f.type]} />`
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
          const hasPlainOptAuth = ['basic', 'bearer', 'header.Authorization'].some(k => { const v = optVal(k); return v && !v.includes('${secret:'); });
          return html`
            ${isLocalTarget && html`<div class="banner warning small">${t('ui.mon.local_target_warn')}</div>`}
            ${(hasPlainURLAuth || hasPlainOptAuth) && html`<div class="banner warning small">${t('ui.mon.plaintext_secret_warn')}</div>`}
          `;
        })()}
        ${same && same.same.length === 0 && same.host > 0 && html`<div class="small muted">${t('ui.mon.same_host', { n: same.host })}</div>`}
        ${(f.type === 'POSTGRES' || f.type === 'MYSQL') && html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
          <${Field} label=${t('ui.mon.sql_query')} hint=${t('ui.mon.sql_query_hint')}>
            <input type="text" class="ltr" value=${optVal('query')} onInput=${setOwn('query')} placeholder="SELECT count(*) FROM orders" /><//>
          ${optVal('query').trim() && html`<${ValueLimits} optVal=${optVal} setOwn=${setOwn} />`}
        </div>`}
        ${f.type === 'REDIS' && html`<${RedisField} profiles=${apps.data || []} optVal=${optVal} setMany=${setOwnMany} setOwn=${setOwn} />`}
        ${f.type === 'APP' && html`<${AppFields} profiles=${apps.data || []} optVal=${optVal} setMany=${setOwnMany} setOwn=${setOwn} probe=${probe} />`}
        ${f.type === 'DNS' && html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
          <div class="two">
            <${Field} label=${t('ui.mon.dns_query')} hint=${t('ui.mon.dns_query_hint')}>
              <input type="text" class="ltr" value=${optVal('query')} onInput=${setOwn('query')} placeholder="www.example.com" /><//>
            <${Field} label=${t('ui.mon.dns_qtype')} hint=${optVal('query') ? '' : t('ui.mon.dns_qtype_hint')}>
              <select value=${optVal('qtype') || 'A'} onChange=${setOwn('qtype')} disabled=${!optVal('query')}>${DNS_TYPES.map(x => html`<option value=${x}>${x}</option>`)}</select><//>
          </div>
          <${Field} label=${t('ui.mon.dns_expect')} hint=${t('ui.mon.dns_expect_hint')}>
            <input type="text" class="ltr" value=${optVal('expect')} onInput=${setOwn('expect')} disabled=${!optVal('query')} placeholder="203.0.113.10" /><//>
        </div>`}
        <div class="two">
          <${Field} label=${t('ui.interval')} hint=${t('ui.mon.interval_hint')}><${Combo} value=${f.interval} onValue=${(v) => setF({ ...f, interval: v })} options=${PRESETS.interval} placeholder="1m" /><//>
          <${Field} label=${t('ui.mon.notify')} hint=${f.mute ? t('ui.mon.mute_hint') : f.sys ? t('ui.mon.system_channel_hint') : t('ui.mon.notify_hint')}>
            <div class="col" style=${{ gap: 'var(--sp-2)' }}>
              <label class="switch"><input type="checkbox" checked=${f.mute} onChange=${(e) => setF({ ...f, mute: e.target.checked, sys: e.target.checked ? false : f.sys })} /> ${t('ui.mon.mute')}</label>
              <label class="switch"><input type="checkbox" checked=${f.sys} onChange=${(e) => setF({ ...f, sys: e.target.checked, mute: e.target.checked ? false : f.mute })} /> ${t('ui.mon.system_channel')}</label>
            </div><//>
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
          ${regions.data && regions.data.items.length > 1 && html`<${Field} label=${t('ui.region.field')} hint=${t('ui.region.field_hint')}>
            <select value=${f.region || 'global'} onChange=${(e) => setF({ ...f, region: e.target.value === 'global' ? '' : e.target.value })}>
              ${regions.data.items.map(rg => html`<option value=${rg.name}>${regionTitle(rg.name)}</option>`)}
            </select><//>`}
        </div>
        <${Field} label=${t('ui.description')}><textarea rows="2" value=${f.description} onInput=${set('description')}></textarea><//>
        <details class="adv-opts" open=${f.opts.some(o => !own.includes(o.k))}>
          <summary>${t('ui.mon.options')} <span class="small muted">${t('ui.mon.options_summary')}</span></summary>
          <p class="small muted" style=${{ margin: 'var(--sp-2) 0 var(--sp-2)' }}>${t('ui.mon.options_hint2')}</p>
          <div class="col">
            ${f.opts.map((o, i) => {
              if (own.includes(o.k)) return null;
              const known = suggestions.includes(o.k);
              const custom = o.custom || (o.k && !known);
              return html`<div class="opt-row">
                <div class="row nowrap" style=${{ gap: 'var(--sp-2)' }}>
                  <select value=${custom ? '__custom' : o.k} aria-label=${t('ui.key')} style=${{ maxWidth: '260px' }}
                    onChange=${(e) => { const opts = f.opts.slice(); opts[i] = e.target.value === '__custom' ? { k: '', v: o.v, custom: true } : { k: e.target.value, v: o.v }; setF({ ...f, opts }); }}>
                    <option value="">${t('ui.mon.opt_pick')}</option>
                    ${suggestions.map(k => html`<option value=${k} disabled=${k !== o.k && f.opts.some(x => x.k === k)}>${has('ui.opt.' + k) ? t('ui.opt.' + k).split(' — ')[0] + ' (' + k + ')' : k}</option>`)}
                    <option value="__custom">${t('ui.mon.opt_custom')}</option>
                  </select>
                  ${custom && html`<input type="text" class="ltr" value=${o.k} onInput=${(e) => setOpt(i, 'k', e.target.value)} placeholder=${t('ui.key')} style=${{ maxWidth: '180px' }} />`}
                  ${PRESETS[o.k] ? html`<${Combo} value=${o.v} onValue=${(v) => setOpt(i, 'v', v)} options=${PRESETS[o.k]} label=${t('ui.value')} placeholder=${OPT_EXAMPLE[o.k] ? t('ui.mon.opt_example', { v: OPT_EXAMPLE[o.k] }) : t('ui.value')} />`
                    : html`<input type="text" class="ltr" value=${o.v} onInput=${(e) => setOpt(i, 'v', e.target.value)} placeholder=${OPT_EXAMPLE[o.k] ? t('ui.mon.opt_example', { v: OPT_EXAMPLE[o.k] }) : t('ui.value')} />`}
                  <button type="button" class="btn sm ghost" onClick=${() => setF({ ...f, opts: f.opts.filter((_, j) => j !== i) })} aria-label=${t('ui.remove')}>✕</button>
                </div>
                ${o.k && has('ui.opt.' + o.k) && html`<div class="small muted">${t('ui.opt.' + o.k).split(' — ').slice(1).join(' — ')}</div>`}
              </div>`;
            })}
            <div><button type="button" class="btn sm" onClick=${() => setF({ ...f, opts: [...f.opts, { k: '', v: '' }] })}>+ ${t('ui.mon.add_option')}</button></div>
          </div>
        </details>
        ${editing && html`<${Field} label=${t('ui.config.message')}><input type="text" value=${f.message} onInput=${set('message')} placeholder=${t('ui.config.message_ph')} /><//>`}
        ${err && html`<div class="banner error"><div>${errText(err)}${diags && html`<ul class="small">${diags.map(d => html`<li class="ltr">${d.pos.line}:${d.pos.col} ${d.message}</li>`)}</ul>`}</div></div>`}
        ${probe && (probe.error ? html`<div class="banner error">${errText(probe.error)}</div>` : html`<${ProbeResult} r=${probe} onPickMetric=${f.type === 'APP' ? (m) => setOwn('field')({ target: { value: m } }) : null} onPickSelect=${isMetricsReader ? (s) => setOwn('select')({ target: { value: s } }) : null} />`)}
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
  ['tcp 12.23.23.23:22', 'tcp'], ['10.0.0.5:5432', 'tcp'], ['udp 8.8.8.8:53', 'udp'], ['udp 10.0.0.1:ntp', 'udp_kw'],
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
        await post('/monitors', { record: { name: r.name, type: r.type, target: r.target, opts }, message: 'quick add' });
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
        <td><code class="ltr">${r.text}</code>${r.warnings.map(w => html`<div class="small warn-text">${w}</div>`)}</td>
      </tr>`)}</tbody></table>
    </div>`}
  <//>`;
}
