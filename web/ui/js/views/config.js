// monitors.conf: the file (read-only), its history and imports.
import { html, useState } from '../lib.js';
import { t, tn, tip, fmtTime, detailText } from '../i18n.js';
import { api, get, post, del, getCSRF, me } from '../api.js';
import { useFetch, useLive, Loading, ErrorBox, Empty, Field, Modal, Card, PRODUCT, toast, toastError, confirmDialog, useDocTitle } from '../ui.js';

// diffRows turns the line diff ("  " same, "- " old only, "+ " new only)
// into two-column rows: a run of removed lines is paired with the added
// lines that follow it.
function diffRows(text) {
  const lines = text.replace(/\n$/, '').split('\n');
  const rows = [];
  let ln = 0, rn = 0, i = 0;
  while (i < lines.length) {
    const l = lines[i];
    if (!l.startsWith('- ') && !l.startsWith('+ ')) {
      ln++; rn++;
      rows.push({ kind: 'same', l: l.slice(2), r: l.slice(2), ln, rn });
      i++;
      continue;
    }
    const del = [], add = [];
    while (i < lines.length && lines[i].startsWith('- ')) del.push(lines[i++].slice(2));
    while (i < lines.length && lines[i].startsWith('+ ')) add.push(lines[i++].slice(2));
    for (let k = 0; k < Math.max(del.length, add.length); k++) {
      const row = { kind: 'change' };
      if (k < del.length) { row.l = del[k]; row.ln = ++ln; }
      if (k < add.length) { row.r = add[k]; row.rn = ++rn; }
      if (k >= del.length) row.kind = 'add';
      else if (k >= add.length) row.kind = 'del';
      rows.push(row);
    }
  }
  return rows;
}

// onlyChanges keeps the changed rows and a little context around them;
// a gap stands for the unchanged lines left out.
function onlyChanges(rows, context = 2) {
  const keep = rows.map(() => false);
  rows.forEach((r, i) => {
    if (r.kind === 'same') return;
    for (let k = Math.max(0, i - context); k <= Math.min(rows.length - 1, i + context); k++) keep[k] = true;
  });
  const out = [];
  rows.forEach((r, i) => {
    if (keep[i]) out.push(r);
    else if (out.length && !out[out.length - 1].gap) out.push({ gap: true });
  });
  if (out.length && out[out.length - 1].gap) out.pop();
  return out;
}

function SplitDiff({ rows }) {
  return html`<div class="diff split"><table><tbody>${rows.map(r => r.gap
    ? html`<tr class="gap"><td colspan="4">⋯</td></tr>`
    : html`<tr class=${r.kind}>
      <td class="no">${r.ln || ''}</td><td class=${r.l !== undefined && r.kind !== 'same' ? 'del' : ''}>${r.l !== undefined ? r.l || ' ' : ''}</td>
      <td class="no">${r.rn || ''}</td><td class=${r.r !== undefined && r.kind !== 'same' ? 'add' : ''}>${r.r !== undefined ? r.r || ' ' : ''}</td>
    </tr>`)}</tbody></table></div>`;
}

// Diff shows two versions of the file: side by side (the default), only
// the changed lines side by side, or as one list of lines.
// ImportReport lists what an import needs you to look at, and keeps the
// whole report as a Markdown file to download.
function ImportReport({ r, source }) {
  const items = r.items || [];
  const look = items.filter(i => i.status === 'attention');
  const duplicates = source === 'nagios' ? items.filter(i => i.status === 'skipped' || i.status === 'merged') : [];
  const left = items.filter(i => i.status === 'left-out');
  const download = () => {
    const a = document.createElement('a');
    a.href = URL.createObjectURL(new Blob([r.report || ''], { type: 'text/markdown;charset=utf-8' }));
    a.download = 'import-report-' + (source || 'import') + '-' + new Date().toISOString().slice(0, 10) + '.md';
    document.body.appendChild(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  };
  const row = (i) => html`<li><b>${i.source}</b>${i.type ? html` <span class="small muted">(${i.type})</span>` : ''}<div class="small">${i.why}${i.todo ? html` <span class="muted">${i.todo}</span>` : ''}</div></li>`;
  return html`<div class="card"><div class="hd"><h2>${t('ui.import.report')}</h2><div class="spacer"></div>
      ${r.report && html`<button class="btn sm" onClick=${download}>${t('ui.import.report_dl')}</button>`}</div>
    <div class="bd col" style=${{ gap: 'var(--sp-3)' }}>
      <p style=${{ margin: 0 }}>${t('ui.import.report_counts', { look: look.length, left: left.length })}</p>
      ${look.length > 0 && html`<div><b>${t('ui.import.report_look')}</b><ul class="small">${look.map(row)}</ul></div>`}
      ${duplicates.length > 0 && html`<details><summary>${duplicates.length} · ${duplicates[0].why}</summary><ul class="small">${duplicates.map(row)}</ul></details>`}
      ${left.length > 0 && html`<div><b>${t('ui.import.report_left')}</b><ul class="small">${left.map(row)}</ul></div>`}
    </div></div>`;
}

export function Diff({ text }) {
  const [mode, setMode] = useState('split');
  if (!text) return html`<p class="muted small">${t('ui.config.no_diff')}</p>`;
  const rows = diffRows(text);
  const changed = rows.some(r => r.kind !== 'same');
  return html`<div class="col" style=${{ gap: 'var(--sp-2)' }}>
    <div class="seg" role="tablist">${[['split', 'ui.config.diff_split'], ['changes', 'ui.config.diff_changes'], ['unified', 'ui.config.diff_unified']].map(([k, label]) =>
      html`<button type="button" role="tab" aria-selected=${mode === k} class=${'btn sm' + (mode === k ? ' primary' : '')} onClick=${() => setMode(k)}>${t(label)}</button>`)}</div>
    ${!changed ? html`<p class="muted small">${t('ui.config.no_diff')}</p>`
      : mode === 'unified' ? html`<div class="diff">${text.split('\n').map(l => {
        const c = l.startsWith('+ ') ? 'add' : l.startsWith('- ') ? 'del' : '';
        return html`<div class=${c}>${l || ' '}</div>`;
      })}</div>`
      : html`<${SplitDiff} rows=${mode === 'changes' ? onlyChanges(rows) : rows} />`}
  </div>`;
}

// FileView shows monitors.conf read-only, with line numbers and the
// lines that have problems marked. Changes are made in the forms of the
// other pages, or in the file itself on the server.
function FileView({ value, diags }) {
  const marks = {};
  for (const d of diags || []) {
    const l = d.pos && d.pos.line;
    if (l) marks[l] = d.severity === 'error' ? 'bad' : (marks[l] || 'warn');
  }
  const lines = value.split('\n');
  return html`<div class="editor readonly">
    <div class="gutter">${lines.map((_, i) => html`<div class=${marks[i + 1] || ''}>${i + 1}</div>`)}</div>
    <pre class="file" aria-label="monitors.conf">${value}</pre>
  </div>`;
}

function EditTab() {
  const cur = useFetch(() => get('/config'), []);
  useLive(['serial'], cur.reload, 500);
  if (!cur.data) return cur.error ? html`<${ErrorBox} error=${cur.error} retry=${cur.reload} />` : html`<${Loading} />`;
  const diags = cur.data.diagnostics || [];
  const errors = diags.filter(d => d.severity === 'error');
  const copy = async () => {
    try { await navigator.clipboard.writeText(cur.data.text); toast(t('ui.copied')); } catch (e) { toastError(e); }
  };
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <div class="row">
      <span class="muted small ltr">${cur.data.path} · ${t('ui.config.serial')} ${cur.data.serial}</span>
      <div class="spacer"></div>
      <button class="btn" onClick=${copy}>${t('ui.config.copy')}</button>
      <button class="btn" onClick=${cur.reload}>${t('ui.config.reload')}</button>
    </div>
    <div class="banner info small">${t('ui.config.readonly')}</div>
    ${diags.length > 0 && html`<div class=${'banner ' + (errors.length ? 'error' : 'warning')}><ul class="small" style=${{ margin: 0, paddingInlineStart: 'var(--sp-4)' }}>
      ${diags.slice(0, 20).map(d => html`<li class="ltr">${t('ui.config.line', { line: d.pos.line })}: ${detailText(d.message)}</li>`)}
    </ul></div>`}
    <${FileView} value=${cur.data.text} diags=${diags} />
    <p class="small muted">${t('ui.config.help_readonly')}</p>
  </div>`;
}

function HistoryTab() {
  const h = useFetch(() => get('/config/history?limit=100'), []);
  const [diff, setDiff] = useState(null);
  const show = async (serial) => {
    try {
      const r = await get(`/config/diff?from=${serial}&to=current`);
      setDiff({ serial, text: r.unified });
    } catch (e) { toastError(e); }
  };
  const rollback = async (serial) => {
    if (!await confirmDialog(t('ui.config.rollback_confirm', { serial }), { danger: true })) return;
    try {
      const r = await post('/config/rollback', { serial });
      toast(t('ui.config.saved', { serial: r.serial }));
      setDiff(null);
      h.reload();
    } catch (e) { toastError(e); }
  };
  if (!h.data) return h.error ? html`<${ErrorBox} error=${h.error} />` : html`<${Loading} />`;
  if (!h.data.items.length) return html`<${Empty}>${t('ui.config.no_history')}<//>`;
  return html`<div class="card"><div class="bd flush tbl-wrap"><table class="tbl">
    <thead><tr><th>${t('ui.config.serial')}</th><th>${t('ui.time')}</th><th>${t('ui.config.source')}</th><th>${t('ui.config.message')}</th><th></th></tr></thead>
    <tbody>${h.data.items.map((s, i) => html`<tr>
      <td class="mono">${s.serial}${s.term > 0 ? html` <span class="tag" title=${t('ui.config.term_hint')}>${t('ui.ha.term', { n: s.term })}</span>` : ''}${i === 0 ? html` <span class="tag">${t('ui.config.current')}</span>` : ''}</td>
      <td class="nowrap small">${fmtTime(s.at)}</td>
      <td class="small">${t('ui.config.src.' + s.source)}${s.author ? ' · ' + s.author : ''}</td>
      <td class="small">${s.message || ''}${s.summary ? html`<div class="muted">${Object.entries(s.summary).filter(([, v]) => v).map(([k, v]) => `${t('ui.change.' + k)} ${v}`).join(' · ')}</div>` : ''}</td>
      <td class="right nowrap">${i > 0 && html`<button class="btn sm" onClick=${() => show(s.serial)}>${t('ui.config.diff')}</button> <button class="btn sm" onClick=${() => rollback(s.serial)}>${t('ui.config.rollback')}</button>`}</td>
    </tr>`)}</tbody>
  </table></div>
  ${diff && html`<${Modal} wide title=${t('ui.config.diff_title', { serial: diff.serial })} onClose=${() => setDiff(null)} footer=${html`
      <button class="btn" onClick=${() => setDiff(null)}>${t('ui.close')}</button>
      <button class="btn danger" onClick=${() => rollback(diff.serial)}>${t('ui.config.rollback')}</button>`}>
    <${Diff} text=${diff.text} />
  <//>`}
  </div>`;
}

// ImportTab converts another tool's monitors: an Uptime Kuma backup, Nagios object files, a Checkmate export, a Gatus file
// or another Unagikuma's monitors.conf: preview first, then add.
// Export and restore are this installation's own ways out and back in,
// so they are part of the Unagikuma source only; the other sources are
// import-only and never show them.
function ImportTab() {
  const [source, setSource] = useState('nagios');
  const [file, setFile] = useState(null);
  const [files, setFiles] = useState([]);
  const [prev, setPrev] = useState(null);
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(null);
  const [area, setArea] = useState('');
  // Where the monitors go: the shared configuration, or this site's own.
  // A node of a cluster cannot change the shared one.
  const [target, setTarget] = useState(me.member ? 'local' : 'global');
  const [role, setRole] = useState('operator');
  const mons = useFetch(() => get('/monitors'), []);
  const regionList = useFetch(() => get('/regions').catch(() => ({ items: [] })), []);
  const nodeList = useFetch(() => get('/nodes').catch(() => ({ items: [] })), []);
  const areas = [...new Set([
    ...((mons.data && mons.data.items) || []).map(m => m.area),
    ...((regionList.data && regionList.data.items) || []).filter(r => !r.builtin).map(r => 'region:' + r.name),
    ...((nodeList.data && (nodeList.data.items || nodeList.data.nodes)) || []).map(n => n.name),
  ].filter(Boolean))].sort();
  const reset = () => { setPrev(null); setDone(null); };
  const addFiles = (incoming) => {
    if (busy || !incoming.length) return;
    const batch = Array.from(incoming);
    setFiles(current => [...current, ...batch]);
    reset();
  };
  const send = async (apply) => {
    setBusy(true);
    try {
      const local = target === 'local';
      const q = new URLSearchParams({ area: local ? '' : area.trim(), role });
      if (local) q.set('target', 'local');
      if (apply) q.set('apply', '1');
      let upload = file;
      if (source === 'nagios') {
        upload = new FormData();
        for (const f of files) upload.append('files', f);
      }
      const r = await fetch('api/v1/import/' + source + '?' + q, { method: 'POST', credentials: 'same-origin', headers: { 'X-Unagikuma-CSRF': getCSRF() }, body: upload });
      const body = await r.json();
      if (!r.ok) throw new Error(body.message || 'HTTP ' + r.status);
      if (apply) {
        // E-mail and SMS go only to people in the contact directory: offer
        // the addresses the imported channels use.
        let unknown = 0;
        try { const d = await get('/people'); unknown = (d.unknown.email || []).length + (d.unknown.phone || []).length; } catch { /* only advice */ }
        setDone({ ...body, unknown }); setPrev(null); toast(t('ui.saved'));
      } else setPrev(body);
    } catch (e) { toastError(e); }
    setBusy(false);
  };
  const addContacts = async () => {
    try {
      const r = await post('/people/import', {});
      toast(tn('ui.dir.imported', r.created));
      setDone({ ...done, unknown: 0 });
    } catch (e) { toastError(e); }
  };
  const userList = (prev && prev.users) || [];
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <div class="card"><div class="bd form">
      <${Field} label=${t('ui.import.source')}>
        <div class="src-cards" role="radiogroup">${[['nagios', 'Nagios', 'ui.import.src_nagios'], ['kuma', 'Uptime Kuma', 'ui.import.src_kuma'], ['gatus', 'Gatus', 'ui.import.src_gatus'], ['checkmate', 'Checkmate', 'ui.import.src_checkmate'], ['unagikuma', PRODUCT, 'ui.import.src_unagikuma']].map(([k, name, hint]) => html`
          <button type="button" role="radio" disabled=${busy} aria-checked=${source === k} class=${'src-card' + (k === 'unagikuma' ? ' own' : '') + (source === k ? ' on' : '')} onClick=${() => { if (k !== source) { setSource(k); setFile(null); setFiles([]); reset(); } }}>
            <b>${name}</b><span class="small muted">${t(hint)}</span></button>`)}</div><//>
      <p class="small muted" style=${{ margin: 0 }}>${t(source === 'kuma' ? 'ui.import.intro' : source === 'nagios' ? 'ui.import.nagios_intro' : source === 'unagikuma' ? 'ui.import.unagikuma_intro' : 'ui.import.adapter_intro')}</p>
      ${source !== 'nagios'
        ? html`<input key=${source} type="file" accept=${source === 'kuma' ? '.db,.json,application/json,application/vnd.sqlite3' : source === 'checkmate' ? '.json,application/json' : source === 'unagikuma' ? '.conf,.txt,text/plain' : '.yaml,.yml,text/yaml'} onChange=${(e) => { setFile(e.target.files[0] || null); reset(); }} />`
        : html`<div key="nagios" class="col" style=${{ border: '1px dashed currentColor', padding: 'var(--sp-3)', gap: 'var(--sp-2)' }}
            onDragOver=${e => e.preventDefault()} onDrop=${e => { e.preventDefault(); addFiles(e.dataTransfer.files); }}>
          <input type="file" multiple accept=".cfg,.conf,.txt,text/plain" disabled=${busy} onChange=${e => {
            addFiles(e.target.files);
            e.target.value = '';
          }} />
          <div aria-live="polite">${files.map((f, i) => html`
            <div class="row">
              <bdi class="spacer" style=${{ overflowWrap: 'anywhere' }}>${f.name}</bdi>
              <span class="small muted">${Math.ceil(f.size / 1024)} KB</span>
              <button type="button" class="btn sm" disabled=${busy} aria-label=${t('ui.remove') + ' ' + f.name}
                onClick=${() => { setFiles(files.filter((_, j) => j !== i)); reset(); }}>${t('ui.remove')}</button>
            </div>`)}</div>
        </div>`}
      ${me.cluster && html`<${Field} label=${t('ui.import.target')} hint=${me.member ? t('ui.member.shared_on_master', { name: me.masterName }) : t('ui.import.target_hint')}>
        <select disabled=${busy} value=${target} onChange=${(e) => { setTarget(e.target.value); reset(); }}>
          <option value="global" disabled=${me.member}>${t('ui.import.target_global')}</option>
          <option value="local">${t('ui.import.target_local')}</option>
        </select><//>`}
      ${me.cluster && target === 'global' && html`<${Field} label=${t('ui.import.area')} hint=${t('ui.import.area_where')}>
        <select disabled=${busy} value=${area} onChange=${(e) => { setArea(e.target.value); reset(); }}>
          <option value="">${t('ui.import.area_global')}</option>
          ${[...new Set([...areas, ...(area ? [area] : [])])].map(a => html`<option value=${a}>${a}</option>`)}
        </select><//>`}
      ${source === 'kuma' && html`<${Field} label=${t('ui.import.role')} hint=${t('ui.import.role_hint')}>
        <select disabled=${busy} value=${role} onChange=${(e) => setRole(e.target.value)}>
          ${['operator', 'viewer', 'admin'].map(r => html`<option value=${r}>${t('ui.user.role.' + r)}</option>`)}
        </select><//>`}
      <div class="row"><div class="spacer"></div>
        <button class="btn" disabled=${busy || (source === 'nagios' ? !files.length : !file)} onClick=${() => send(false)}>${t('ui.import.preview')}</button></div>
    </div></div>
    ${done && html`<div class="banner ok"><div class="spacer">${t('ui.import.done', { monitors: done.monitors, channels: done.channels })}
      ${done.users && done.users.length > 0 && html`<ul class="small">${done.users.map(u => html`<li><span class="ltr">${u.username}</span>: ${t('ui.import.user.' + u.result)}</li>`)}</ul>`}</div></div>`}
    ${done && done.items && html`<${ImportReport} r=${done} source=${source} />`}
    ${done && done.unknown > 0 && html`<div class="banner warning row"><span class="rdot"></span><span class="spacer">${tn('ui.dir.unknown_banner', done.unknown)}</span>
      <button class="btn sm primary" onClick=${addContacts}>${t('ui.dir.import')}</button></div>`}
    ${prev && html`<div class="card"><div class="hd"><h2>${t('ui.import.summary', { monitors: prev.monitors, channels: prev.channels })}${userList.length > 0 ? ' · ' + t('ui.import.accounts', { n: userList.length }) : ''}</h2><div class="spacer"></div>
        <button class="btn primary" disabled=${busy || prev.blocked} onClick=${() => send(true)}>${t('ui.import.apply')}</button></div>
      <div class="bd col" style=${{ gap: 'var(--sp-3)' }}>
        <${ImportReport} r=${prev} source=${source} />
        ${userList.length > 0 && html`<p class="small" style=${{ margin: 0 }}>${t('ui.import.users_will', { role: t('ui.user.role.' + role), area: area.trim() || '*' })}
          <span class="ltr"> ${userList.map(u => u.username + (u.active ? '' : ' ✕')).join(', ')}</span></p>`}
        <pre class="code" tabindex="0">${prev.text}</pre>
      </div></div>`}
    ${source === 'unagikuma' && html`<${ExportCards} /><${RestoreCard} />`}
  </div>`;
}

// download saves what a request returns as a file, named as the server says.
async function download(req) {
  const r = await req;
  if (!r.ok) throw new Error((await r.json().catch(() => ({}))).message || 'HTTP ' + r.status);
  const name = ((r.headers.get('content-disposition') || '').match(/filename="([^"]+)"/) || [])[1] || 'unagikuma-export';
  const url = URL.createObjectURL(await r.blob());
  const a = document.createElement('a');
  a.href = url; a.download = name;
  document.body.appendChild(a); a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10000);
}

// ExportCards is the Export card: the two ways out, the configuration
// alone, which another Unagikuma imports on this page, and everything,
// which unagikuma restore brings back whole. One card with the section
// title in its header, like every other section of the console; the two
// ways out are its two columns.
function ExportCards() {
  const [pass, setPass] = useState('');
  const [busy, setBusy] = useState('');
  const run = async (what, f) => {
    setBusy(what);
    try { await f(); } catch (e) { toastError(e); }
    setBusy('');
  };
  const config = () => run('config', () => download(fetch('api/v1/backup?kind=config', { credentials: 'same-origin' })));
  const everything = (e) => {
    e.preventDefault();
    if (pass.length < 8) return toast(t('ui.sys.backup_pass_short'), 'error');
    return run('all', () => download(fetch('api/v1/backup', { method: 'POST', credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json', 'X-Unagikuma-CSRF': getCSRF() }, body: JSON.stringify({ passphrase: pass, history: true }) })));
  };
  return html`<${Card} title=${t('ui.export.title')}>
    <div class="grid g2">
      <div class="form">
        <h3 style=${{ margin: '0 0 var(--sp-2)' }}>${t('ui.export.config_title')}</h3>
        <p class="small muted" style=${{ margin: 0 }}>${t('ui.export.config_hint')}</p>
        <div class="row"><div class="spacer"></div><button class="btn primary" disabled=${!!busy} onClick=${config}>${busy === 'config' ? html`<span class="spin"></span>` : t('ui.export.config_btn')}</button></div>
      </div>
      <form class="form" onSubmit=${everything}>
        <h3 style=${{ margin: '0 0 var(--sp-2)' }}>${t('ui.export.all_title')}</h3>
        <p class="small muted" style=${{ margin: 0 }}>${t('ui.export.all_hint')}</p>
        <${Field} label=${t('ui.export.pass')} hint=${t('ui.export.pass_hint')}>
          <input type="password" autocomplete="new-password" value=${pass} onInput=${(e) => setPass(e.target.value)} /><//>
        <div class="row"><div class="spacer"></div><button class="btn primary" disabled=${!!busy}>${busy === 'all' ? html`<span class="spin"></span>` : t('ui.export.all_btn')}</button></div>
      </form>
    </div>
  <//>`;
}

// RestoreCard puts a backup back. The running program cannot swap its own
// databases, so the file is checked and kept, and the next start of the
// program puts it in place. Until then it can be cancelled.
function RestoreCard() {
  const [file, setFile] = useState(null);
  const [pass, setPass] = useState('');
  const [busy, setBusy] = useState(false);
  const { data, error, reload } = useFetch(() => get('/restore'), []);
  const staged = data && data.pending ? data.staged : null;
  const when = (d) => (d ? fmtTime(new Date(d)) : '');
  const submit = async (e) => {
    e.preventDefault();
    const form = e.target;
    if (!file) return toast(t('ui.restore.nofile'), 'error');
    if (!await confirmDialog(t('ui.restore.confirm'), { danger: true })) return;
    setBusy(true);
    try {
      // The passphrase travels in a header, never in an address.
      const b64 = btoa(String.fromCharCode(...new TextEncoder().encode(pass)));
      await api('POST', '/restore', file, pass ? { 'X-Backup-Passphrase': b64 } : undefined);
      toast(t('ui.restore.staged_ok'));
      setFile(null); setPass('');
      form.reset();
      reload();
    } catch (err) { toastError(err); }
    setBusy(false);
  };
  const cancel = async () => {
    try { await del('/restore'); toast(t('ui.restore.cancelled')); reload(); } catch (err) { toastError(err); }
  };
  return html`<${Card} title=${t('ui.restore.title')}>
    <div class="form">
      ${error ? html`<${ErrorBox} error=${error} />` : null}
      ${staged ? html`<div class="banner warning" role="status">
        <p style=${{ margin: 0 }}><strong>${t('ui.restore.staged', { instance: staged.instance || '-', created: when(staged.created), version: staged.version || '-' })}</strong></p>
        <div class="row" style=${{ marginTop: 'var(--sp-2)' }}><div class="spacer"></div><button type="button" class="btn" onClick=${cancel}>${t('ui.restore.cancel')}</button></div>
      </div>` : null}
      <form class="form" onSubmit=${submit}>
        <p class="small muted" style=${{ margin: 0 }}>${t('ui.restore.hint')}</p>
        <${Field} label=${t('ui.restore.file')}>
          <input type="file" accept=".gz,.tgz,.ukbackup,application/gzip,application/octet-stream" onChange=${(e) => setFile(e.target.files[0] || null)} /><//>
        <${Field} label=${t('ui.restore.pass')} hint=${t('ui.restore.pass_hint')}>
          <input type="password" autocomplete="off" value=${pass} onInput=${(e) => setPass(e.target.value)} /><//>
        <div class="row"><div class="spacer"></div><button class="btn primary" disabled=${busy}>${busy ? html`<span class="spin"></span>` : t('ui.restore.btn')}</button></div>
      </form>
    </div>
  <//>`;
}

export function ConfigView({ tab }) {
  useDocTitle(t('ui.nav.config'));
  return html`<div class="page">
    <div class="tabs">
      <a href="#/config/import" class=${tab === 'import' ? 'on' : ''} title=${tip('ui.import.tab')}>${t('ui.import.tab')}</a>
      <a href="#/config/edit" class=${tab === 'edit' ? 'on' : ''}>monitors.conf</a>
      <a href="#/config/history" class=${tab === 'history' ? 'on' : ''} title=${tip('ui.config.history')}>${t('ui.config.history')}</a>
    </div>
    ${tab === 'history' ? html`<${HistoryTab} />` : tab === 'import' ? html`<${ImportTab} />` : html`<${EditTab} />`}
  </div>`;
}
