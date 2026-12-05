// Host list: fetch a list of hosts from another system, choose what to check
// on each, and add them as monitors. Nothing is created until Add.
import { html, useState, useMemo } from '../lib.js';
import { t } from '../i18n.js';
import { get, post } from '../api.js';
import { Field, Card, toast, toastError, useFetch } from '../ui.js';

const KINDS = ['ping', 'ssh', 'tcp', 'http', 'https', 'snmp'];
const SHOWN = 200;

// A host's checks are kept as {kind: port}; port 0 means the kind's own.
function fromSuggest(h) {
  const adds = {};
  for (const s of h.suggest || []) adds[s.kind] = s.port || 0;
  return adds;
}

export function HostListTab() {
  const [mode, setMode] = useState('url');
  const [url, setUrl] = useState('');
  const [file, setFile] = useState(null);
  const [auth, setAuth] = useState({ kind: 'none', user: '', password: '', token: '', name: '', value: '' });
  const [busy, setBusy] = useState(false);
  const [list, setList] = useState(null); // {hosts, skipped, existing, kinds, sha256, source}
  const [rows, setRows] = useState([]);   // the hosts with what the administrator changed
  const [sel, setSel] = useState(new Set());
  const [filter, setFilter] = useState('');
  const [more, setMore] = useState(1);
  const [secret, setSecret] = useState('');
  const [batch, setBatch] = useState({ device: '', group: '', room: '' });
  const [done, setDone] = useState(null);
  const secrets = useFetch(() => get('/secrets').then(r => (r.items || r || []).map(x => x.name || x)).catch(() => []), []);

  const fetchList = async () => {
    setBusy(true); setDone(null);
    try {
      const body = mode === 'url' ? { url: url.trim(), auth } : { data: await file.text() };
      const r = await post('/hostlist/preview', body);
      setList(r);
      setRows(r.hosts.map(h => ({ ...h, adds: fromSuggest(h) })));
      setSel(new Set()); setMore(1); setFilter('');
    } catch (e) { toastError(e); }
    setBusy(false);
  };

  const existing = useMemo(() => new Set((list && list.existing) || []), [list]);
  const nameOf = (h, kind, port) => {
    if (kind === 'ping' || kind === 'snmp') return h.id + '-' + kind;
    const def = { ssh: 22, http: 80, https: 443 }[kind] || 0;
    return h.id + '-' + kind + '-' + (port || def);
  };
  const has = (h, kind) => existing.has(nameOf(h, kind, h.adds[kind]));

  const q = filter.trim().toLowerCase();
  const visible = rows.filter(h => !q || (h.id + ' ' + h.address + ' ' + (h.name || '')).toLowerCase().includes(q));
  const shown = visible.slice(0, SHOWN * more);

  const edit = (ids, f) => setRows(rows.map(h => (ids.has(h.id) ? f(h) : h)));
  const one = (h, f) => edit(new Set([h.id]), f);
  const toggleKind = (h, kind, on) => one(h, x => {
    const adds = { ...x.adds };
    if (on) adds[kind] = adds[kind] || 0; else delete adds[kind];
    return { ...x, adds };
  });
  const setPort = (h, kind, port) => one(h, x => ({ ...x, adds: { ...x.adds, [kind]: port } }));
  // A column header ticks the kind on the selected hosts, or clears it when all of them have it.
  const columnToggle = (kind) => {
    const target = rows.filter(h => sel.has(h.id) && !has(h, kind));
    if (!target.length) return;
    const allOn = target.every(h => kind in h.adds);
    edit(new Set(target.map(h => h.id)), x => {
      const adds = { ...x.adds };
      if (allOn) delete adds[kind]; else if (!(kind in adds)) adds[kind] = 0;
      return { ...x, adds };
    });
  };
  const applyBatch = (key) => {
    if (!sel.size) return;
    const v = batch[key].trim();
    edit(sel, x => {
      if (key !== 'device') return { ...x, [key]: v };
      // A device class chosen here also ticks its usual checks, on hosts with none yet.
      const usual = (list.classes || {})[v.toLowerCase()] || [];
      const adds = Object.keys(x.adds).length ? x.adds : Object.fromEntries(usual.map(k => [k, 0]));
      return { ...x, device: v.toLowerCase(), adds };
    });
  };
  const allShown = shown.length > 0 && shown.every(h => sel.has(h.id));
  const toggleAll = () => {
    const n = new Set(sel);
    for (const h of shown) allShown ? n.delete(h.id) : n.add(h.id);
    setSel(n);
  };

  const items = rows.map(h => ({
    id: h.id, address: h.address, name: h.name, device: h.device, description: h.description, room: h.room, tags: h.tags, group: h.group,
    adds: Object.entries(h.adds).filter(([k]) => !has(h, k)).map(([kind, port]) => ({ kind, ...(port ? { port } : {}), ...(kind === 'snmp' ? { secret } : {}) })),
  })).filter(i => i.adds.length);
  const total = items.reduce((n, i) => n + i.adds.length, 0);
  const needsSecret = items.some(i => i.adds.some(a => a.kind === 'snmp')) && !secret;
  const needsPort = items.some(i => i.adds.some(a => a.kind === 'tcp' && !a.port));
  const idle = rows.filter(h => !Object.keys(h.adds).length).length;

  const run = async () => {
    setBusy(true);
    try {
      const r = await post('/hostlist/import', { items, sha256: list.sha256 });
      setDone(r); toast(t('ui.saved'));
      // The checks just made now exist: show them as such.
      const again = await post('/hostlist/preview', mode === 'url' ? { url: url.trim(), auth } : { data: await file.text() }).catch(() => null);
      if (again) setList(l => ({ ...l, existing: again.existing }));
      setRows(rows.map(h => ({ ...h, adds: {} })));
    } catch (e) { toastError(e); }
    setBusy(false);
  };

  const canFetch = !busy && (mode === 'url' ? url.trim() !== '' : !!file);
  const a = auth, setA = (k, v) => setAuth({ ...auth, [k]: v });
  return html`<div class="col" style=${{ gap: '12px' }}>
    <div class="card"><div class="bd form">
      <p class="small muted" style=${{ margin: 0 }}>${t('ui.hosts.intro')}</p>
      <div class="seg" role="tablist">${[['url', 'ui.hosts.from_url'], ['file', 'ui.hosts.from_file']].map(([k, l]) =>
        html`<button type="button" role="tab" aria-selected=${mode === k} class=${'btn sm' + (mode === k ? ' primary' : '')} onClick=${() => setMode(k)}>${t(l)}</button>`)}</div>
      ${mode === 'url' ? html`
        <${Field} label=${t('ui.hosts.url')}><input type="url" class="ltr" placeholder="https://" value=${url} onInput=${(e) => setUrl(e.target.value)} /><//>
        ${/^http:\/\//i.test(url.trim()) && html`<div class="banner warning"><div class="spacer">${t('ui.hosts.http_warn')}</div></div>`}
        <${Field} label=${t('ui.hosts.auth')}>
          <select value=${a.kind} onChange=${(e) => setA('kind', e.target.value)}>
            ${[['none', 'ui.hosts.auth_none'], ['basic', 'ui.hosts.auth_basic'], ['bearer', 'ui.hosts.auth_bearer'], ['header', 'ui.hosts.auth_header']].map(([k, l]) => html`<option value=${k}>${t(l)}</option>`)}
          </select><//>
        ${a.kind === 'basic' && html`<div class="grid g2"><${Field} label=${t('ui.hosts.user')}><input autocomplete="off" value=${a.user} onInput=${(e) => setA('user', e.target.value)} /><//>
          <${Field} label=${t('ui.hosts.password')}><input type="password" autocomplete="new-password" value=${a.password} onInput=${(e) => setA('password', e.target.value)} /><//></div>`}
        ${a.kind === 'bearer' && html`<${Field} label=${t('ui.hosts.token')}><input type="password" autocomplete="new-password" value=${a.token} onInput=${(e) => setA('token', e.target.value)} /><//>`}
        ${a.kind === 'header' && html`<div class="grid g2"><${Field} label=${t('ui.hosts.header_name')}><input class="ltr" placeholder="X-API-Key" value=${a.name} onInput=${(e) => setA('name', e.target.value)} /><//>
          <${Field} label=${t('ui.hosts.header_value')}><input type="password" autocomplete="new-password" value=${a.value} onInput=${(e) => setA('value', e.target.value)} /><//></div>`}`
      : html`<input type="file" accept=".json,application/json" onChange=${(e) => setFile(e.target.files[0] || null)} />`}
      <div class="row"><div class="spacer"></div><button class="btn primary" disabled=${!canFetch} onClick=${fetchList}>${busy && !list ? html`<span class="spin"></span>` : t('ui.hosts.fetch')}</button></div>
    </div></div>
    ${done && html`<div class="banner ok"><div class="spacer">${t('ui.hosts.done', { added: done.added.length, skipped: done.skipped.length })}
      ${done.skipped.length > 0 && html`<ul class="small">${done.skipped.slice(0, 20).map(s => html`<li><span class="ltr">${s.name}</span>: ${s.reason}</li>`)}</ul>`}</div></div>`}
    ${list && html`<${Card} title=${t('ui.hosts.summary', { n: list.hosts.length, skipped: list.skipped.length, existing: list.existing.length })}>
      <div class="col" style=${{ gap: '10px' }}>
        ${list.skipped.length > 0 && html`<details><summary class="small">${t('ui.hosts.skipped')} (${list.skipped.length})</summary>
          <ul class="small">${list.skipped.slice(0, 100).map(s => html`<li>#${s.row} <span class="ltr">${s.id || ''}</span> ${s.reason}</li>`)}</ul></details>`}
        <div class="row" style=${{ flexWrap: 'wrap', gap: '8px' }}>
          <input type="search" placeholder=${t('ui.hosts.filter')} value=${filter} onInput=${(e) => { setFilter(e.target.value); setMore(1); }} />
          <span class="small muted">${t('ui.hosts.selected', { n: sel.size })}</span>
          ${[['device', 'ui.hosts.class'], ['group', 'ui.hosts.group'], ['room', 'ui.hosts.room']].map(([k, l]) => html`
            <span class="row" style=${{ gap: '4px' }}>
              <input style=${{ width: '9em' }} placeholder=${t(l)} value=${batch[k]} onInput=${(e) => setBatch({ ...batch, [k]: e.target.value })} />
              <button class="btn sm" disabled=${!sel.size} onClick=${() => applyBatch(k)}>${t('ui.hosts.set')}</button></span>`)}
          <select value=${secret} onChange=${(e) => setSecret(e.target.value)} title=${t('ui.hosts.snmp_secret')}>
            <option value="">${t('ui.hosts.snmp_secret')}</option>
            ${(secrets.data || []).map(n => html`<option value=${n}>${n}</option>`)}
          </select>
        </div>
        <div style=${{ overflowX: 'auto' }}><table class="tbl">
          <thead><tr>
            <th><input type="checkbox" checked=${allShown} onChange=${toggleAll} aria-label=${t('ui.hosts.select_all')} /></th>
            <th>${t('ui.hosts.host')}</th><th>${t('ui.hosts.class')}</th>
            ${KINDS.map(k => html`<th><button type="button" class="btn sm" title=${t('ui.hosts.tick_col')} disabled=${!sel.size} onClick=${() => columnToggle(k)}>${k}</button></th>`)}
          </tr></thead>
          <tbody>${shown.map(h => html`<tr key=${h.id}>
            <td><input type="checkbox" checked=${sel.has(h.id)} onChange=${(e) => { const n = new Set(sel); e.target.checked ? n.add(h.id) : n.delete(h.id); setSel(n); }} /></td>
            <td><b class="ltr">${h.id}</b> <span class="ltr small muted">${h.address}</span>${h.name && html`<div class="small">${h.name}</div>`}</td>
            <td class="small">${h.device || '–'}${h.group ? html`<div class="muted">${h.group}</div>` : ''}${h.room ? html`<div class="muted">${h.room}</div>` : ''}</td>
            ${KINDS.map(k => html`<td>${has(h, k) ? html`<span title=${t('ui.hosts.exists')}>✓</span>`
              : html`<input type="checkbox" checked=${k in h.adds} onChange=${(e) => toggleKind(h, k, e.target.checked)} />
                ${k === 'tcp' && k in h.adds && html`<input type="number" min="1" max="65535" style=${{ width: '5em' }} placeholder=${t('ui.hosts.port')} value=${h.adds[k] || ''} onInput=${(e) => setPort(h, k, Number(e.target.value) || 0)} />`}
                ${k !== 'tcp' && h.adds[k] ? html`<span class="small muted">:${h.adds[k]}</span>` : ''}`}</td>`)}
          </tr>`)}</tbody></table></div>
        ${visible.length > shown.length && html`<div class="row"><button class="btn sm" onClick=${() => setMore(more + 1)}>${t('ui.hosts.more')}</button></div>`}
        ${idle > 0 && html`<p class="small muted" style=${{ margin: 0 }}>${t('ui.hosts.unchosen', { n: idle })}</p>`}
        ${needsSecret && html`<p class="small" style=${{ margin: 0 }}>${t('ui.hosts.need_secret')}</p>`}
        ${needsPort && html`<p class="small" style=${{ margin: 0 }}>${t('ui.hosts.need_port')}</p>`}
        <div class="row"><div class="spacer"></div>
          <button class="btn primary" disabled=${busy || total === 0 || needsSecret || needsPort} onClick=${run}>${t('ui.hosts.add', { n: total })}</button></div>
      </div><//>`}
  </div>`;
}
