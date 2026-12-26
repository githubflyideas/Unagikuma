// Settings: general, tunables, API tokens, secrets, system. (The UDP
// keyword catalogue lives in the command palette, not a settings tab.)
import { html, useState, useEffect, useMemo } from '../lib.js';
import { t, tn, tip, dur, fmtTime, currentLang, langList, has } from '../i18n.js';
import { SettingInput, settingText } from './options.js';
import { authFetch, get, post, put, del, setCSRF, me, listOf } from '../api.js';
import { Nodes } from './nodes.js';
import qrcode from '../../vendor/qrcode/qrcode.mjs';
import { DELIVERY_KEYS } from './alerts.js';
import { Branding, MyStyle, MyTheme } from './branding.js';
import { useFetch, Loading, ErrorBox, Empty, Field, Card, Modal, Copy, Ago, bytes, toast, toastError, errText, confirmDialog, Pick, useDocTitle, regionTitle, msText } from '../ui.js';

const EXIT_KEY = 'localnet.exit-target';
const DNS_KEY = 'probe.dns-servers';

// routeText is the traced route, without the run of silent hops at its
// end (routers that do not answer, or the trace stopping short).
function routeText(hops) {
  const h = hops.slice();
  while (h.length && !h[h.length - 1].addr) h.pop();
  return h.length ? h.map(x => x.addr || '*').join(' → ') + (h.length < hops.length ? ' → …' : '') : '—';
}

// General is one of three tabs (part): the installation itself, the
// internet gateway, or the external heartbeat; each saves its own fields.
function General({ part = 'general' }) {
  const s = useFetch(() => get('/settings'), []);
  const tun = useFetch(() => listOf('/tunables'), []);
  const [f, setF] = useState(null);
  const [hb, setHb] = useState(null);
  const [exit, setExit] = useState(null);
  const [sug, setSug] = useState(null);
  useEffect(() => { if (s.data) setF({ ...s.data }); }, [s.data]);
  const exitTun = tun.data && tun.data.find(x => x.key === EXIT_KEY);
  useEffect(() => { if (exitTun) setExit(exitTun.value); }, [tun.data]);
  // The DNS servers checks ask: this host's own unless some are set.
  const dnsTun = tun.data && tun.data.find(x => x.key === DNS_KEY);
  const [dns, setDns] = useState(null);
  useEffect(() => { if (dnsTun) setDns(dnsTun.value); }, [tun.data]);
  const ov = useFetch(() => get('/overview').catch(() => null), []);
  const systemDNS = (ov.data && ov.data.dns && !ov.data.dns.custom && ov.data.dns.servers) || [];
  if (!f) return s.error ? html`<${ErrorBox} error=${s.error} />` : html`<${Loading} />`;
  const set = (k) => (e) => setF({ ...f, [k]: e.target.value });
  const save = async (e) => {
    e.preventDefault();
    try {
      // The internet gateway is a tunable; it is written only when changed,
      // and going back to the default removes the override.
      if (dnsTun && dns !== null && dns.trim() !== dnsTun.value) {
        const v = dns.trim();
        await put('/tunables', v ? { set: { [DNS_KEY]: v }, unset: [] } : { set: {}, unset: [DNS_KEY] });
      }
      if (exitTun && exit !== null && exit.trim() !== exitTun.value) {
        const v = exit.trim();
        await put('/tunables', v === exitTun.default ? { set: {}, unset: [EXIT_KEY] } : { set: { [EXIT_KEY]: v }, unset: [] });
        tun.reload();
      }
      s.setData(await put('/settings', f));
      toast(t('ui.saved'));
    } catch (e2) { toastError(e2); }
  };
  // Two ways to choose the internet gateway: the public resolvers near a
  // city (cities only, no country names), or what this host's own route
  // suggests.
  const cities = useFetch(() => listOf('/settings/exit_countries'), []);
  const [cc, setCc] = useState('');
  const suggest = async (body) => {
    setSug({ busy: true });
    try { setSug(await post('/settings/exit_suggest', body)); } catch (e) { setSug({ err: e }); }
  };
  // Picking a measured address saves it at once: the form's own save
  // button is far below and easy to miss.
  const useExit = async (addr) => {
    setExit(addr);
    try {
      await put('/tunables', addr === exitTun.default ? { set: {}, unset: [EXIT_KEY] } : { set: { [EXIT_KEY]: addr }, unset: [] });
      tun.reload();
      toast(t('ui.set.exit_saved', { addr }));
    } catch (e) { toastError(e); }
  };
  const testHb = async () => {
    setHb({ busy: true });
    try { setHb(await post('/settings/heartbeat/test')); } catch (e) { setHb({ err: e }); }
  };
  return html`<form class="card" onSubmit=${save}><div class="bd form">
    ${part === 'general' && html`<div class="two">
      <${Field} label=${t('ui.set.instance')} hint=${t('ui.set.instance_hint')}><input type="text" value=${f.instance_name} onInput=${set('instance_name')} /><//>
      <${Field} label=${t('ui.set.base_url')} hint=${t('ui.set.base_url_hint')}><input type="url" class="ltr" value=${f.base_url} onInput=${set('base_url')} placeholder="https://monitor.example.com" /><//>
    </div>
    <div class="two">
      <${Field} label=${t('ui.set.message_lang')} hint=${t('ui.set.message_lang_hint')}>
        <select value=${f.message_lang || 'en'} onChange=${set('message_lang')}>${langList().map(l => html`<option value=${l.code}>${l.name}</option>`)}</select><//>
      ${dnsTun && html`<${Field} label=${t('ui.set.dns')} hint=${t('ui.set.dns_hint', { list: systemDNS.join(', ') || t('ui.set.dns_unknown') })}>
        <input type="text" class="ltr" value=${dns ?? ''} onInput=${(e) => setDns(e.target.value)} placeholder=${t('ui.set.dns_system')} /><//>`}
    </div>`}
    ${part === 'gateway' && exitTun && html`<${Field} label=${t('ui.set.exit')} hint=${t('ui.set.exit_hint', { addr: exitTun.default })}>
      <div class="row nowrap"><input type="text" class="ltr" value=${exit ?? ''} onInput=${(e) => setExit(e.target.value)} placeholder=${t('ui.set.exit_off')} style=${{ maxWidth: '320px' }} />
      </div><//>`}
    ${part === 'gateway' && exitTun && html`<div class="subopts">
      <div class="row nowrap">
        <select value=${cc} onChange=${(e) => { setCc(e.target.value); if (e.target.value) suggest({ mode: 'city', city: e.target.value }); }} aria-label=${t('ui.set.exit_by_city')} style=${{ maxWidth: '360px' }}>
          <option value="">${t('ui.set.exit_by_city')}</option>
          ${(cities.data || []).map(c => html`<option value=${c.id}>${t('ui.city.' + c.id)} — ${c.label}${c.anycast ? ' (' + t('ui.set.exit_anycast_tag') + ')' : ''}</option>`)}</select>
        <button type="button" class="btn" onClick=${() => { setCc(''); suggest({ mode: 'auto' }); }} disabled=${sug && sug.busy}>${sug && sug.busy ? t('ui.set.exit_measuring') : t('ui.set.exit_suggest')}</button></div>
    ${sug && sug.err && html`<div class="banner error">${errText(sug.err)}</div>`}
    ${sug && sug.candidates && html`<div class="card"><div class="bd col" style=${{ gap: 'var(--sp-2)' }}>
      <p class="small muted" style=${{ margin: 0 }}>${t('ui.set.exit_result')}${sug.public_addr ? ' · ' + t('ui.set.exit_public', { addr: sug.public_addr }) : ''}</p>
      ${sug.mode === 'auto' && html`<div class="small muted">${sug.trace_error ? t('ui.set.exit_no_trace') : t('ui.set.exit_route') + ': ' + routeText(sug.hops)}</div>`}
      ${!sug.suggested.length && html`<div class="banner warning">${t('ui.set.exit_none')}</div>`}
      <table class="tbl small"><tbody>${sug.candidates.map(c => html`<tr class=${c.ok ? '' : 'muted'}>
        <td class="ltr mono">${c.addr}</td><td>${c.source === 'route' ? t('ui.set.exit_hop', { label: c.label }) : c.label}</td>
        <td class="right nowrap">${c.ok ? msText(c.rtt_ms) + (c.loss > 0 ? ' · ' + Math.round(c.loss * 100) + '%' : '') + (c.via && c.via !== 'icmp' ? ' · ' + c.via : '') : t('ui.ov.exit_down')}</td>
        <td class="right nowrap">${sug.suggested.includes(c.addr) && html`<span class="tag">${t('ui.set.exit_recommended')}</span>`}
          ${c.ok && html` <button type="button" class=${'btn sm' + (sug.suggested[0] === c.addr ? ' primary' : '')} onClick=${() => useExit(c.addr)}>${t('ui.set.exit_use')}</button>`}</td>
      </tr>`)}</tbody></table>
    </div></div>`}
    </div>`}
    ${part === 'heartbeat' && html`<${Field} label=${t('ui.set.heartbeat')} hint=${t('ui.set.heartbeat_hint')}>
      <div class="row nowrap"><input type="text" class="ltr" value=${f.heartbeat_url} onInput=${set('heartbeat_url')} placeholder="https://hc-ping.com/…" />
        <button type="button" class="btn" onClick=${testHb} disabled=${!s.data.heartbeat_url}>${t('ui.set.heartbeat_test')}</button></div><//>
    <${HeartbeatForm} f=${f} setF=${setF} />
    ${hb && !hb.busy && html`<div class=${'banner ' + (hb.err || hb.last_error ? 'error' : 'ok')}>${hb.err ? errText(hb.err) : hb.last_error || t('ui.set.heartbeat_ok')}</div>`}`}
    <div class="row"><div class="spacer"></div><button class="btn primary">${t('ui.save')}</button></div>
  </div></form>`;
}

const HB_FIELDS = ['host', 'ip', 'agent'];

// HeartbeatForm sets how the external heartbeat is sent, field by field
// as an API client does it, and previews the request.
function HeartbeatForm({ f, setF }) {
  const set = (k) => (e) => setF({ ...f, [k]: e.target.type === 'checkbox' ? (e.target.checked ? 'on' : 'off') : e.target.value });
  const push = f.heartbeat_method === 'PUSH';
  const auth = f.heartbeat_auth || 'none';
  // Empty means every field (the default); "none" means none.
  const fields = !f.heartbeat_fields ? HB_FIELDS : f.heartbeat_fields === 'none' ? [] : f.heartbeat_fields.split(',');
  const toggleField = (k, on) => {
    const next = HB_FIELDS.filter(x => x === k ? on : fields.includes(x));
    setF({ ...f, heartbeat_fields: next.length === HB_FIELDS.length ? '' : next.length ? next.join(',') : 'none' });
  };
  const [pv, setPv] = useState(null);
  useEffect(() => {
    if (!f.heartbeat_url) { setPv(null); return; }
    const id = setTimeout(async () => {
      const form = Object.fromEntries(Object.entries(f).filter(([k]) => k.startsWith('heartbeat_')));
      try { setPv(await post('/settings/heartbeat/preview', form)); } catch (e) { setPv({ err: e }); }
    }, 300);
    return () => clearTimeout(id);
  }, [JSON.stringify(f)]);
  return html`<div class="subopts col" style=${{ gap: 'var(--sp-3)' }}>
    <div class="two">
      <${Field} label=${t('ui.hb.method')}><select value=${push ? 'PUSH' : 'GET'} onChange=${set('heartbeat_method')}>
        <option value="GET">GET</option><option value="PUSH">PUSH (POST)</option></select><//>
      ${push && html`<${Field} label=${t('ui.hb.format')}><select value=${f.heartbeat_format || 'json'} onChange=${set('heartbeat_format')}>
          <option value="json">JSON</option><option value="text">${t('ui.hb.text')}</option></select><//>`}
    </div>
    <${Field} label=${t('ui.hb.host_info')} hint=${push ? '' : t('ui.hb.host_info_hint')}>
      <div class="row" style=${{ gap: 'var(--sp-4)' }}>${HB_FIELDS.map(k => html`<label class="switch"><input type="checkbox" checked=${fields.includes(k)}
        onChange=${(e) => toggleField(k, e.target.checked)} /> ${t('ui.hb.field.' + k)} <span class="muted small ltr">${k}</span></label>`)}</div><//>
    <div class="two">
      <${Field} label=${t('ui.hb.auth')}><select value=${auth} onChange=${set('heartbeat_auth')}>
        <option value="none">${t('ui.hb.auth_none')}</option><option value="basic">${t('ui.hb.auth_basic')}</option><option value="apikey">API Key</option></select><//>
      ${auth === 'apikey' && html`<${Field} label=${t('ui.hb.key_in')}><select value=${f.heartbeat_key_in || 'header'} onChange=${set('heartbeat_key_in')}>
        <option value="header">${t('ui.hb.in_header')}</option><option value="query">${t('ui.hb.in_query')}</option></select><//>`}
    </div>
    ${auth === 'basic' && html`<div class="two">
      <${Field} label=${t('ui.hb.user')}><input type="text" class="ltr" autocomplete="off" value=${f.heartbeat_user || ''} onInput=${set('heartbeat_user')} /><//>
      <${Field} label=${t('ui.hb.password')}><input type="password" class="ltr" autocomplete="new-password" value=${f.heartbeat_password || ''} onInput=${set('heartbeat_password')} /><//></div>`}
    ${auth === 'apikey' && html`<div class="two">
      <${Field} label=${t('ui.hb.key_name')}><input type="text" class="ltr" value=${f.heartbeat_key_name || ''} placeholder="X-Api-Key" onInput=${set('heartbeat_key_name')} /><//>
      <${Field} label=${t('ui.hb.key_value')}><input type="password" class="ltr" autocomplete="new-password" value=${f.heartbeat_key_value || ''} onInput=${set('heartbeat_key_value')} /><//></div>`}
    ${pv && html`<div><div class="small muted">${t('ui.hb.preview')}</div>${pv.err ? html`<div class="banner error">${errText(pv.err)}</div>`
      : html`<pre class="ltr small" style=${{ whiteSpace: 'pre-wrap', wordBreak: 'break-all', margin: 'var(--sp-1) 0 0' }}>${pv.method + ' ' + pv.url + '\n' + pv.headers.map(([k, v]) => k + ': ' + v).join('\n') + (pv.body ? '\n\n' + pv.body : '')}</pre>`}</div>`}
  </div>`;
}

function Tunables() {
  const list = useFetch(() => listOf('/tunables'), []);
  const [filter, setFilter] = useState('');
  const [onlyChanged, setOnlyChanged] = useState(false);
  const [edits, setEdits] = useState({});
  const [unset, setUnset] = useState(new Set());
  const [busy, setBusy] = useState(false);
  const zh = currentLang().startsWith('zh');
  const rows = useMemo(() => {
    if (!list.data) return [];
    const q = filter.toLowerCase();
    return list.data.filter(x => !DELIVERY_KEYS.includes(x.key) && (!onlyChanged || x.overridden) && (!q || x.key.includes(q) || x.desc.toLowerCase().includes(q) || x.desc_zh.includes(q)));
  }, [list.data, filter, onlyChanged]);
  if (!list.data) return list.error ? html`<${ErrorBox} error=${list.error} />` : html`<${Loading} />`;
  const pending = Object.keys(edits).length + unset.size;
  const save = async () => {
    setBusy(true);
    try {
      await put('/tunables', { set: edits, unset: [...unset] });
      toast(t('ui.saved'));
      setEdits({});
      setUnset(new Set());
      list.reload();
    } catch (e) { toastError(e); }
    setBusy(false);
  };
  const groups = {};
  for (const r of rows) (groups[r.key.split('.')[0]] = groups[r.key.split('.')[0]] || []).push(r);
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <p class="muted small" style=${{ margin: 0 }}>${t('ui.tun.intro')}</p>
    <div class="row">
      <input type="search" style=${{ maxWidth: '320px' }} placeholder=${t('ui.tun.search')} value=${filter} onInput=${(e) => setFilter(e.target.value)} />
      <label class="switch small"><input type="checkbox" checked=${onlyChanged} onChange=${(e) => setOnlyChanged(e.target.checked)} /> ${t('ui.tun.only_changed')}</label>
      <div class="spacer"></div>
      ${pending > 0 && html`<button class="btn" onClick=${() => { setEdits({}); setUnset(new Set()); }}>${t('ui.discard')}</button>`}
      <button class="btn primary" disabled=${!pending || busy} onClick=${save}>${t('ui.tun.save', { n: pending })}</button>
    </div>
    ${Object.entries(groups).map(([g, items]) => html`<${Card} title=${has('ui.tun.group.' + g) ? t('ui.tun.group.' + g) : g} flush>
      <div class="tbl-wrap"><table class="tbl"><tbody>${items.map(x => {
        const editing = x.key in edits;
        const cleared = unset.has(x.key);
        const val = editing ? edits[x.key] : cleared ? x.default : x.value;
        return html`<tr>
          <td style=${{ width: '34%' }}><div class="mono ltr">${x.key}</div><div class="sub">${zh && x.desc_zh ? x.desc_zh : x.desc}</div></td>
          <td style=${{ width: '22%' }}>
            ${x.override ? html`<span class="small muted">${t('ui.tun.server_only')}</span>` : html`<${SettingInput} kind=${x.kind} value=${val} min=${x.min} max=${x.max} placeholder=${x.default} label=${x.key}
              onValue=${(v) => { const n = { ...edits }; if (v === x.value && !cleared) delete n[x.key]; else n[x.key] = v; setEdits(n); }} />`}
          </td>
          <td class="small muted nowrap">${t('ui.tun.default')}: <bdi>${settingText(x.kind, x.default) || '–'}</bdi>${x.min || x.max ? html`<div><bdi>${settingText(x.kind, x.min) || '…'}</bdi> – <bdi>${settingText(x.kind, x.max) || '…'}</bdi></div>` : ''}</td>
          <td class="right nowrap">${(x.overridden && !cleared) && html`<button class="btn sm" onClick=${() => { const s = new Set(unset); s.add(x.key); setUnset(s); const n = { ...edits }; delete n[x.key]; setEdits(n); }}>${t('ui.tun.reset')}</button>`}
            ${(editing || cleared) && html`<span class="tag warn">${t('ui.tun.changed')}</span>`}</td>
        </tr>`;
      })}</tbody></table></div>
    <//>`)}
  </div>`;
}

const SCOPES = ['read', 'ack', 'write', 'admin'];

// Regions: groups of nodes a monitor can be checked from. Global, the
// default, is every node.
function Regions() {
  const list = useFetch(() => get('/regions'), []);
  const nodes = useFetch(() => get('/nodes'), []);
  const [form, setForm] = useState(null);
  if (!list.data) return list.error ? html`<${ErrorBox} error=${list.error} />` : html`<${Loading} />`;
  const nodeNames = ((nodes.data && (nodes.data.items || nodes.data.nodes)) || []).map(n => n.name).filter(Boolean);
  const save = async (e) => {
    e.preventDefault();
    try {
      await post('/regions', { name: form.name.trim(), nodes: form.nodes });
      toast(t('ui.saved'));
      setForm(null);
      list.reload();
    } catch (e2) { toastError(e2); }
  };
  const remove = async (rg) => {
    if (!await confirmDialog(tn('ui.region.delete_confirm', rg.monitors, { name: rg.name }), { danger: true, ok: t('ui.delete') })) return;
    try { await del('/regions/' + encodeURIComponent(rg.name)); list.reload(); } catch (e) { toastError(e); }
  };
  const toggle = (n) => setForm({ ...form, nodes: form.nodes.includes(n) ? form.nodes.filter(x => x !== n) : [...form.nodes, n] });
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <div class="row"><p class="muted small spacer" style=${{ margin: 0 }}>${t('ui.region.intro')}</p>
      ${nodeNames.length > 1 ? html`<button class="btn primary" onClick=${() => setForm({ name: '', nodes: [] })}>${t('ui.region.add')}</button>`
        : html`<a class="small" href="#/nodes">${t('ui.region.no_nodes')}</a>`}</div>
    <div class="card"><div class="bd flush tbl-wrap"><table class="tbl">
      <thead><tr><th>${t('ui.name')}</th><th>${t('ui.region.nodes')}</th><th>${t('ui.monitors')}</th><th></th></tr></thead>
      <tbody>${list.data.items.map(rg => html`<tr>
        <td class="name">${regionTitle(rg.name)}</td>
        <td class="small">${rg.builtin ? html`<span class="faint">${t('ui.region.all_nodes')}</span>` : rg.nodes.join(', ')}</td>
        <td><a href=${'#/monitors?q=' + encodeURIComponent('region:' + rg.name)}>${rg.monitors}</a></td>
        <td class="right nowrap">${!rg.builtin && html`<button class="btn sm" onClick=${() => setForm({ edit: true, name: rg.name, nodes: rg.nodes.slice() })}>${t('ui.edit')}</button>
          ${' '}<button class="btn sm danger" onClick=${() => remove(rg)}>${t('ui.delete')}</button>`}</td>
      </tr>`)}</tbody></table></div></div>
    ${form && html`<${Modal} title=${form.edit ? form.name : t('ui.region.add')} onClose=${() => setForm(null)}>
      <form class="form" onSubmit=${save}>
        ${!form.edit && html`<${Field} label=${t('ui.name')}><input type="text" class="ltr" required pattern="[A-Za-z0-9][A-Za-z0-9_.\-]{0,62}" value=${form.name} onInput=${(e) => setForm({ ...form, name: e.target.value })} /><//>`}
        <${Field} label=${t('ui.region.nodes')}>
          <div class="col">${nodeNames.map(n => html`<label class="switch"><input type="checkbox" checked=${form.nodes.includes(n)} onChange=${() => toggle(n)} /> ${n}</label>`)}</div><//>
        <div class="row"><div class="spacer"></div><button class="btn primary" disabled=${!form.nodes.length}>${t('ui.save')}</button></div>
      </form>
    <//>`}
  </div>`;
}

function Tokens() {
  const list = useFetch(() => listOf('/tokens'), []);
  // The groups monitors are in (group= on a monitor): a token may be limited to some, as an account.
  const mons = useFetch(() => get('/monitors').catch(() => ({ items: [] })), []);
  const groupNames = [...new Set(((mons.data && mons.data.items) || []).map(m => m.group).filter(Boolean))].sort();
  const [form, setForm] = useState(null);
  const [created, setCreated] = useState(null);
  const create = async (e) => {
    e.preventDefault();
    try {
      const r = await post('/tokens', { name: form.name, scopes: [form.scope], groups: form.scope === 'admin' ? [] : form.groups, expires_in_days: form.days });
      setCreated(r.token);
      setForm(null);
      list.reload();
    } catch (e2) { toastError(e2); }
  };
  const remove = async (tk) => {
    if (!await confirmDialog(t('ui.tok.delete_confirm', { name: tk.name }), { danger: true, ok: t('ui.delete') })) return;
    try { await del('/tokens/' + tk.id); list.reload(); } catch (e) { toastError(e); }
  };
  if (!list.data) return list.error ? html`<${ErrorBox} error=${list.error} />` : html`<${Loading} />`;
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <div class="row"><p class="muted small spacer" style=${{ margin: 0 }}>${t('ui.tok.intro')}</p><button class="btn primary" onClick=${() => setForm({ name: '', scope: 'read', groups: [], days: 90 })}>${t('ui.tok.add')}</button></div>
    ${created && html`<div class="banner ok"><div class="col spacer"><b>${t('ui.tok.created')}</b><div class="row nowrap"><code class="code ltr" style=${{ flex: 1 }}>${created}</code><${Copy} text=${created} /></div></div></div>`}
    <div class="card"><div class="bd flush tbl-wrap">
      ${!list.data.length ? html`<${Empty} title=${t('ui.tok.none').replace(/[.。]$/, '')} />` : html`<table class="tbl">
        <thead><tr><th>${t('ui.name')}</th><th>${t('ui.tok.scopes')}</th><th>${t('ui.tok.created_at')}</th><th>${t('ui.tok.last_used')}</th><th>${t('ui.tok.expires')}</th><th></th></tr></thead>
        <tbody>${list.data.map(tk => html`<tr>
          <td><div class="name">${tk.name}</div><div class="sub mono ltr">${tk.prefix}…${tk.username ? ' · ' + tk.username : ''}</div></td>
          <td>${tk.scopes.map(s => html`<span class="tag">${t('ui.scope.' + s)}</span> `)}${(tk.groups || []).map(g => html`<span class="tag">${g}</span> `)}</td>
          <td class="small">${fmtTime(tk.created_at)}</td>
          <td class="small"><${Ago} at=${tk.last_used} /></td>
          <td class="small">${tk.expires_at ? fmtTime(tk.expires_at) : html`<span class="faint">${t('ui.tok.exp_never')}</span>`}</td>
          <td class="right"><button class="btn sm danger" onClick=${() => remove(tk)}>${t('ui.delete')}</button></td>
        </tr>`)}</tbody></table>`}
    </div></div>
    ${form && html`<${Modal} title=${t('ui.tok.add')} onClose=${() => setForm(null)}>
      <form class="form" onSubmit=${create}>
        <${Field} label=${t('ui.name')}><input type="text" value=${form.name} onInput=${(e) => setForm({ ...form, name: e.target.value })} required /><//>
        <${Field} label=${t('ui.tok.scope')}>
          <div class="col">${SCOPES.map(s => html`<label class="switch"><input type="radio" name="scope" checked=${form.scope === s} onChange=${() => setForm({ ...form, scope: s })} />
            <b>${t('ui.scope.' + s)}</b> <span class="small muted">${t('ui.scope.' + s + '_hint')}</span></label>`)}</div><//>
        <${Field} label=${t('ui.tok.expires')}>
          <select value=${String(form.days)} onChange=${(e) => setForm({ ...form, days: Number(e.target.value) })}>
            ${[30, 90, 365].map(n => html`<option value=${String(n)}>${t('ui.tok.exp_days', { n })}</option>`)}
            <option value="0">${t('ui.tok.exp_never')}</option></select><//>
        ${form.scope !== 'admin' && groupNames.length > 0 && html`<${Field} label=${t('ui.user.groups')}>
          <${Pick} options=${groupNames.map(g => ({ value: g, label: g }))} value=${form.groups} onChange=${(v) => setForm({ ...form, groups: v })} none=${t('ui.user.no_groups')} /><//>`}
        <div class="row"><div class="spacer"></div><button class="btn primary">${t('ui.tok.create')}</button></div>
      </form>
    <//>`}
  </div>`;
}

function Secrets() {
  const list = useFetch(() => listOf('/secrets'), []);
  const [form, setForm] = useState(null);
  const save = async (e) => {
    e.preventDefault();
    try { await put('/secrets/' + encodeURIComponent(form.name), { value: form.value }); toast(t('ui.saved')); setForm(null); list.reload(); } catch (e2) { toastError(e2); }
  };
  const remove = async (s) => {
    if (!await confirmDialog(t('ui.sec.delete_confirm', { name: s.name }), { danger: true, ok: t('ui.delete') })) return;
    try { await del('/secrets/' + encodeURIComponent(s.name)); list.reload(); } catch (e) { toastError(e); }
  };
  if (!list.data) return list.error ? html`<${ErrorBox} error=${list.error} />` : html`<${Loading} />`;
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <div class="row"><p class="muted small spacer" style=${{ margin: 0 }}>${t('ui.sec.intro')} <code class="ltr">${'${secret:name}'}</code></p>
      <button class="btn primary" onClick=${() => setForm({ name: '', value: '' })}>${t('ui.sec.add')}</button></div>
    <div class="card"><div class="bd flush tbl-wrap">
      ${!list.data.length ? html`<${Empty} title=${t('ui.sec.none').replace(/[.。]$/, '')} />` : html`<table class="tbl"><tbody>${list.data.map(s => html`<tr>
        <td class="mono ltr">${'${secret:' + s.name + '}'}</td><td class="small muted">${fmtTime(s.updated_at)}</td>
        <td class="right nowrap"><button class="btn sm" onClick=${() => setForm({ name: s.name, value: '', existing: true })}>${t('ui.sec.replace')}</button>
          <button class="btn sm danger" onClick=${() => remove(s)}>${t('ui.delete')}</button></td></tr>`)}</tbody></table>`}
    </div></div>
    ${form && html`<${Modal} title=${form.existing ? t('ui.sec.replace') : t('ui.sec.add')} onClose=${() => setForm(null)}>
      <form class="form" onSubmit=${save}>
        <${Field} label=${t('ui.name')}><input type="text" class="ltr" value=${form.name} disabled=${form.existing} onInput=${(e) => setForm({ ...form, name: e.target.value })} required /><//>
        <${Field} label=${t('ui.value')} hint=${t('ui.sec.value_hint')}><input type="password" class="ltr" value=${form.value} onInput=${(e) => setForm({ ...form, value: e.target.value })} required autocomplete="off" /><//>
        <div class="row"><div class="spacer"></div><button class="btn primary">${t('ui.save')}</button></div>
      </form>
    <//>`}
  </div>`;
}


// PortCard changes the port for the next start (never while running) and
// can restart the program, then opens the console at the new address.
function PortCard() {
  const d = useFetch(() => get('/system/port'), []);
  const [port, setPort] = useState('');
  const [busy, setBusy] = useState(false);
  if (!d.data) return d.error ? html`<${ErrorBox} error=${d.error} />` : html`<${Loading} />`;
  const p = d.data;
  const next = p.next || p.current;
  const urlFor = (n) => location.protocol + '//' + location.hostname + ':' + n + location.pathname;
  const save = async (e) => {
    e.preventDefault();
    setBusy(true);
    try { await put('/system/port', { port: Number(port) }); setPort(''); toast(t('ui.saved')); d.reload(); } catch (err) { toastError(err); }
    setBusy(false);
  };
  const restart = async () => {
    if (!await confirmDialog(t('ui.port.restart_confirm', { url: urlFor(next) }))) return;
    try { await post('/system/restart', {}); } catch (err) { toastError(err); return; }
    setBusy(true);
    toast(t('ui.port.restarting'));
    setTimeout(() => { location.href = urlFor(next); }, 4000);
  };
  return html`<${Card} title=${t('ui.port.title')}>
    <dl class="kv">
      <dt>${t('ui.port.current')}</dt><dd class="mono ltr">${p.current}</dd>
      <dt>${t('ui.port.data_dir')}</dt><dd class="mono ltr">${p.data_dir}</dd>
    </dl>
    ${p.home > 0 && html`<div class="banner warning small">${t('ui.port.home', { port: p.home, current: p.current })}</div>`}
    ${p.missed > 0 && html`<div class="banner warning small">${t('ui.port.missed', { port: p.missed, current: p.current })}</div>`}
    ${p.fixed ? html`<p class="small muted">${t('ui.port.fixed')}</p>`
      : p.master ? html`<p class="small muted">${t('ui.port.master')}</p>`
      : html`<form class="form" onSubmit=${save}>
        <${Field} label=${t('ui.port.new')} hint=${t('ui.port.hint')}>
          <div class="row" style=${{ gap: 'var(--sp-2)' }}><input type="number" min="1024" max="65535" class="ltr" value=${port} placeholder=${String(next)} onInput=${(e) => setPort(e.target.value)} style=${{ maxWidth: '140px' }} />
          <button class="btn" disabled=${busy || !port}>${t('ui.save')}</button></div><//>
      </form>`}
    ${p.next > 0 && html`<div class="banner info small"><div class="spacer">${t('ui.port.pending', { port: p.next, url: urlFor(p.next) })}</div>
      ${p.can_restart && html`<button class="btn sm primary" disabled=${busy} onClick=${restart}>${t('ui.port.restart')}</button>`}</div>`}
  <//>`;
}

function System() {
  const s = useFetch(() => get('/system'), []);
  if (!s.data) return s.error ? html`<${ErrorBox} error=${s.error} />` : html`<${Loading} />`;
  const d = s.data;
  return html`<div class="grid g2">
    <${Card} title=${t('ui.sys.about')}>
      <dl class="kv">
        <dt>${t('ui.sys.version')}</dt><dd class="mono">${d.version}</dd>
        <dt>${t('ui.sys.instance')}</dt><dd>${d.instance}</dd>
        <dt>${t('ui.sys.platform')}</dt><dd class="mono">${d.platform} · ${d.go}</dd>
        <dt>${t('ui.sys.uptime')}</dt><dd>${dur(d.uptime_s)}</dd>
        <dt>${t('ui.sys.config')}</dt><dd class="mono ltr">${d.config_path}</dd>
        <dt>${t('ui.sys.clients')}</dt><dd>${d.sse_clients}</dd>
        <dt>${t('ui.sys.listen')}</dt><dd class="mono ltr">${d.listen || '–'}</dd>
      </dl>
      ${d.ui_plaintext && html`<div class="banner warning small" style=${{ marginTop: 'var(--sp-3)' }}>${t('ui.sys.ui_plaintext')}</div>`}
    <//>
    ${me.role === 'admin' && html`<${PortCard} />`}
    <${Card} title=${t('ui.sys.storage')}>
      <dl class="kv">
        <dt>core.db</dt><dd>${bytes(d.storage.core_bytes)}</dd>
        <dt>history.db</dt><dd>${bytes(d.storage.history_bytes)}</dd>
        ${Object.entries(d.storage.rows || {}).map(([k, v]) => html`<dt class="mono">${k}</dt><dd>${v}</dd>`)}
      </dl>
    <//>
  </div>`;
}

// QR draws text as an SVG QR code, in the browser: the key never leaves the page.
function QR({ text }) {
  const q = qrcode(0, 'M');
  q.addData(text);
  q.make();
  const n = q.getModuleCount();
  let d = '';
  for (let y = 0; y < n; y++) for (let x = 0; x < n; x++) if (q.isDark(y, x)) d += `M${x + 4} ${y + 4}h1v1h-1z`;
  const side = n + 8; // four modules of quiet zone, as the standard asks
  return html`<svg class="qr" viewBox=${`0 0 ${side} ${side}`} width="176" height="176" role="img" aria-label=${t('ui.2fa.qr')} shape-rendering="crispEdges" style=${{ background: '#fff', borderRadius: '6px', flex: 'none' }}><path d=${d} fill="#000" /></svg>`;
}

// TwoFactor turns the authenticator-app second step on or off for the
// signed-in person: scan, confirm with a code, keep the recovery codes.
function TwoFactor() {
  const [st, setSt] = useState(null);
  const [mode, setMode] = useState(''); // '', 'setup', 'codes', 'off'
  const [f, setF] = useState({ password: '', code: '' });
  const [key, setKey] = useState(null);
  const [codes, setCodes] = useState([]);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const load = () => get('/session/2fa').then(setSt).catch(() => setSt(null));
  useEffect(() => { load(); }, []);
  if (!st) return null;
  const back = () => { setMode(''); setF({ password: '', code: '' }); setKey(null); setErr(''); load(); };
  const run = (fn) => async () => {
    if (busy) return;
    setBusy(true);
    try { await fn(); } catch (e2) { setErr(errText(e2)); }
    setBusy(false);
  };
  const start = run(async () => { setKey(await post('/session/2fa/setup', { password: f.password })); setF({ password: '', code: '' }); setErr(''); });
  const enable = (code) => run(async () => { setCodes((await post('/session/2fa/enable', { code: (code ?? f.code).trim() })).recovery_codes); setKey(null); setMode('codes'); setErr(''); })();
  const disable = run(async () => { await post('/session/2fa/disable', { password: f.password, code: f.code.trim() }); toast(t('ui.2fa.is_off')); back(); });
  const enter = (fn) => (e) => { if (e.key === 'Enter') { e.preventDefault(); fn(); } };
  const pw = html`<${Field} label=${t('ui.2fa.password')}><input type="password" value=${f.password} onInput=${(e) => setF({ ...f, password: e.target.value })} onKeyDown=${enter(mode === 'off' ? disable : start)} autofocus autocomplete="current-password" /><//>`;
  const error = err && html`<div class="banner error">${err}</div>`;
  const cancel = html`<button type="button" class="btn" onClick=${back}>${t('ui.cancel')}</button>`;
  const download = () => {
    const a = document.createElement('a');
    a.href = URL.createObjectURL(new Blob([codes.join('\n') + '\n'], { type: 'text/plain' }));
    a.download = 'unagikuma-recovery-codes.txt';
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  };
  let body;
  if (mode === 'codes') {
    body = html`<div class="form">
      <div class="banner warning small">${t('ui.2fa.recovery_hint')}</div>
      <div class="mono ltr" style=${{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 'var(--sp-1) var(--sp-6)', userSelect: 'all' }}>${codes.map((c) => html`<span>${c}</span>`)}</div>
      <div class="row"><${Copy} text=${codes.join('\n')} /><button type="button" class="btn" onClick=${download}>${t('ui.2fa.download')}</button><div class="spacer"></div><button type="button" class="btn primary" onClick=${back}>${t('ui.2fa.saved')}</button></div></div>`;
  } else if (mode === 'setup' && !key) {
    body = html`<div class="form">${pw}${error}<div class="row"><div class="spacer"></div>${cancel}<button type="button" class="btn primary" disabled=${busy} onClick=${start}>${t('ui.2fa.setup')}</button></div></div>`;
  } else if (mode === 'setup') {
    body = html`<div class="form">
      <p class="muted small" style=${{ margin: 0 }}>${t('ui.2fa.step1')}</p>
      <div class="row nowrap" style=${{ alignItems: 'flex-start', gap: 'var(--sp-4)' }}>
        <${QR} text=${key.uri} />
        <div class="col" style=${{ gap: 'var(--sp-2)', minWidth: 0 }}>
          <span class="muted small">${t('ui.2fa.cant_scan')}</span>
          <code class="mono ltr" style=${{ userSelect: 'all', wordBreak: 'break-all' }}>${key.secret.replace(/(.{4})/g, '$1 ').trim()}</code>
          <div class="row"><${Copy} text=${key.secret} /><a class="btn" href=${key.uri}>${t('ui.2fa.open')}</a></div>
        </div>
      </div>
      <p class="muted small" style=${{ margin: 0 }}>${t('ui.2fa.step2')}</p>
      <input type="text" class="ltr mono code-input" value=${f.code} inputmode="numeric" maxlength="7" autofocus autocomplete="one-time-code" spellcheck="false" placeholder="000000" aria-label=${t('ui.2fa.code')}
        onInput=${(e) => { const v = e.target.value; setF({ ...f, code: v }); if (/^\d{6}$/.test(v.trim())) enable(v); }} onKeyDown=${enter(() => enable())} />
      ${error}
      <div class="row"><div class="spacer"></div>${cancel}<button type="button" class="btn primary" disabled=${busy} onClick=${() => enable()}>${t('ui.2fa.enable')}</button></div></div>`;
  } else if (mode === 'off') {
    body = html`<div class="form"><p class="muted small" style=${{ margin: 0 }}>${t('ui.2fa.disable_hint')}</p>${pw}
      <${Field} label=${t('ui.2fa.code')}><input type="text" class="ltr mono" value=${f.code} onInput=${(e) => setF({ ...f, code: e.target.value })} onKeyDown=${enter(disable)} autocomplete="one-time-code" maxlength="32" spellcheck="false" /><//>
      ${error}<div class="row"><div class="spacer"></div>${cancel}<button type="button" class="btn danger" disabled=${busy} onClick=${disable}>${t('ui.2fa.disable')}</button></div></div>`;
  } else {
    body = html`<div class="row"><span class=${'pill ' + (st.enabled ? 'ok' : '')}>${st.enabled ? t('ui.2fa.state_on') : t('ui.2fa.state_off')}</span>
      <span class="muted small">${st.enabled ? t('ui.2fa.on', { n: st.recovery_left }) : t('ui.2fa.off')}</span><div class="spacer"></div>
      <button type="button" class="btn" onClick=${() => setMode(st.enabled ? 'off' : 'setup')}>${st.enabled ? t('ui.2fa.disable') : t('ui.2fa.setup')}</button></div>
      ${st.enabled && st.recovery_left <= 2 && html`<div class="banner warning small">${t('ui.2fa.low', { n: st.recovery_left })}</div>`}`;
  }
  return html`<div class="form"><strong>${t('ui.2fa.title')}</strong>${body}<hr style=${{ margin: 'var(--sp-1) 0' }} /></div>`;
}

// Account changes the signed-in person's password. It opens from their
// name at the bottom of the sidebar.
export function Account({ user, embedded }) {
  const [f, setF] = useState({ old: '', new: '', confirm: '' });
  const [err, setErr] = useState('');
  const save = async (e) => {
    e.preventDefault();
    if ([...f.new].length < 8) return setErr(t('ui.setup.short'));
    if (f.new !== f.confirm) return setErr(t('ui.setup.mismatch'));
    try {
      const r = await put('/session/password', { old: f.old, new: f.new });
      setCSRF(r.csrf);
      toast(t('ui.acc.changed'));
      setF({ old: '', new: '', confirm: '' });
      setErr('');
    } catch (e2) { setErr(errText(e2)); }
  };
  return html`<form class=${embedded ? '' : 'card'} onSubmit=${save} style=${embedded ? null : { maxWidth: '480px' }}><div class=${embedded ? 'form' : 'bd form'}>
    <p class="muted">${t('ui.acc.signed_in', { user })}</p>
    <${TwoFactor} />
    <${MyStyle} />
    <${MyTheme} />
    <hr style=${{ margin: 'var(--sp-1) 0' }} />
    <${Field} label=${t('ui.acc.old')}><input type="password" value=${f.old} onInput=${(e) => setF({ ...f, old: e.target.value })} required autocomplete="current-password" /><//>
    <${Field} label=${t('ui.acc.new')} hint=${t('ui.password.rules')}><input type="password" value=${f.new} onInput=${(e) => setF({ ...f, new: e.target.value })} required autocomplete="new-password" /><//>
    <${Field} label=${t('ui.setup.confirm')}><input type="password" value=${f.confirm} onInput=${(e) => setF({ ...f, confirm: e.target.value })} required autocomplete="new-password" /><//>
    ${err && html`<div class="banner error">${err}</div>`}
    <div class="row"><div class="spacer"></div><button class="btn primary">${t('ui.acc.change')}</button></div>
  </div></form>`;
}

function auditDetail(d) {
  if (!d) return '';
  const who = (x) => x ? t('ui.user.role.' + x.role) + (x.areas && x.areas.length ? ' [' + x.areas.join(', ') + ']' : '') : '';
  const parts = [];
  if (d.before || d.after) parts.push(who(d.before) + ' → ' + who(d.after));
  for (const [k, v] of Object.entries(d)) {
    if (k === 'before' || k === 'after' || k === 'client' || v === null) continue;
    const val = Array.isArray(v) ? v.map(x => typeof x === 'object' ? (x.username || '') + (x.result ? ':' + x.result : '') : x).join(', ') : typeof v === 'object' ? JSON.stringify(v) : String(v);
    if (val !== '') parts.push(k + ': ' + val);
  }
  return parts.join(' · ');
}

// browserOf shortens a User-Agent to the browser or program and the
// system, "Chrome 130 · macOS"; the whole string stays in its tooltip.
function browserOf(ua) {
  if (!ua) return '';
  const m = (re) => (ua.match(re) || [])[1];
  const name = m(/Edg\/(\d+)/) ? 'Edge ' + m(/Edg\/(\d+)/)
    : m(/Firefox\/(\d+)/) ? 'Firefox ' + m(/Firefox\/(\d+)/)
    : m(/Chrome\/(\d+)/) ? 'Chrome ' + m(/Chrome\/(\d+)/)
    : m(/Version\/(\d+)[\d.]* .*Safari/) ? 'Safari ' + m(/Version\/(\d+)/)
    : (ua.split(/[ ;(]/)[0] || ua);
  const os = /Windows/.test(ua) ? 'Windows' : /iPhone|iPad/.test(ua) ? 'iOS' : /Mac OS X|Macintosh/.test(ua) ? 'macOS'
    : /Android/.test(ua) ? 'Android' : /Linux/.test(ua) ? 'Linux' : '';
  return os ? name + ' · ' + os : name;
}

const AUDIT_ACTIONS = ['user', 'token', 'secret', 'node', 'cluster', 'config', 'monitor', 'maintenance', 'channel', 'policy', 'incident', 'session', 'import', 'backup', 'settings', 'tunables', 'people', 'system', 'audit'];

function CheckScripts() {
  const rep = useFetch(() => get('/scripts'), []);
  if (!rep.data) return rep.error ? html`<${ErrorBox} error=${rep.error} />` : html`<${Loading} />`;
  const r = rep.data;
  const chip = (st) => html`<span class=${'pill ' + (st === 'ok' ? 'ok' : st === 'differs' || st === 'offline' ? 'degraded' : 'critical')}>${t('ui.scripts.state.' + st)}</span>`;
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <p class="muted small" style=${{ margin: 0 }}>${t('ui.scripts.intro')} <code class="ltr">${(r.dirs || []).join(', ')}</code></p>
    ${r.problems > 0 && html`<div class="banner error">${t('ui.scripts.problems', { n: r.problems })}</div>`}
    <${Card} title=${t('ui.scripts.checks')} flush>
      ${!r.checks.length ? html`<p class="muted small" style=${{ padding: 'var(--sp-3)' }}>${t('ui.scripts.none')}</p>` : html`<div class="tbl-wrap"><table class="tbl dense">
        <thead><tr><th>${t('ui.monitor')}</th><th>${t('ui.scripts.script')}</th><th>${t('ui.audit.area')}</th><th>${t('ui.scripts.nodes')}</th></tr></thead>
        <tbody>${r.checks.map(c => html`<tr>
          <td><a href=${'#/monitors/' + encodeURIComponent(c.monitor)} class="ltr">${c.monitor}</a>${c.paused && html` <span class="tag">${t('ui.scripts.paused')}</span>`}</td>
          <td class="ltr"><code>${c.plugin}</code></td>
          <td class="ltr small">${c.area || ''}</td>
          <td>${c.nodes.map(n => html`<span class="nowrap" style=${{ marginInlineEnd: 'var(--sp-3)' }}><span class="ltr">${n.node}</span> ${chip(n.state)}</span>`)}</td>
        </tr>`)}</tbody></table></div>`}
    <//>
    ${r.nodes.map(n => html`<${Card} title=${n.node + (n.local ? ' · ' + t('ui.scripts.this_node') : '') + (n.online ? '' : ' · ' + t('ui.scripts.state.offline'))} flush>
      ${!n.scripts.length ? html`<p class="muted small" style=${{ padding: 'var(--sp-3)' }}>${t('ui.scripts.empty_dir')}</p>` : html`<div class="tbl-wrap"><table class="tbl dense">
        <thead><tr><th>${t('ui.scripts.script')}</th><th>${t('ui.scripts.size')}</th><th>${t('ui.scripts.hash')}</th><th></th></tr></thead>
        <tbody>${n.scripts.map(s => html`<tr><td class="ltr"><code>${s.name}</code></td><td class="small">${bytes(s.size)}</td><td class="ltr small muted">${s.hash || ''}</td>
          <td>${!s.exec && chip('not_executable')}</td></tr>`)}</tbody></table></div>`}
    <//>`)}
  </div>`;
}

// A licence put on or taken off changes what the console offers: the
// colour themes and registered styles that may be kept, the brand and the
// edition. The shell reads them again (app.js), so no reload is needed.
const registrationChanged = () => dispatchEvent(new CustomEvent('unagikuma:registration'));

function Registration() {
  const lic = useFetch(() => get('/license'), []);
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  if (!lic.data) return lic.error ? html`<${ErrorBox} error=${lic.error} />` : html`<${Loading} />`;
  const s = lic.data;
  const install = async (body) => {
    setBusy(true);
    try {
      const r = await authFetch('api/v1/license', { method: 'PUT', body });
      const j = await r.json();
      if (!r.ok) throw new Error(j.message || 'HTTP ' + r.status);
      toast(t('ui.reg.installed')); setText(''); lic.reload(); registrationChanged();
    } catch (e) { toastError(e); }
    setBusy(false);
  };
  const remove = async () => {
    if (!await confirmDialog(t('ui.reg.remove_confirm'))) return;
    try { await del('/license'); lic.reload(); registrationChanged(); } catch (e) { toastError(e); }
  };
  const row = (k, v) => v !== undefined && v !== '' && v !== null && html`<tr><th>${k}</th><td class="ltr">${v}</td></tr>`;
  // Over the limit only stops adding more; nothing is switched off.
  const quota = (used, limit) => !limit ? html`${used} <span class="muted small">· ${t('ui.reg.unlimited')}</span>`
    : html`<span class=${used > limit ? 'warn-text' : ''}>${t('ui.reg.usage', { used, limit })}</span>${used > limit ? html` <span class="small muted">${t('ui.reg.over_quota')}</span>` : ''}`;
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <${Card} title=${s.registered ? t('ui.reg.registered_to', { name: s.customer }) : s.kind === 'expired' ? t('ui.reg.expired') : t('ui.reg.unregistered')}
      actions=${s.registered && html`<button class="btn sm" onClick=${remove}>${t('ui.reg.remove')}</button>`}>
      ${!s.registered && html`<p class="small muted" style=${{ marginTop: 0 }}>${t('ui.reg.intro')} ${t('ui.reg.free_note', { n: s.free_users, m: s.free_monitors, c: s.free_shared_monitors, s: s.free_site_monitors })} ${t('ui.reg.free_nodes', { k: s.free_nodes })} ${t('ui.reg.contact')}</p>`}
      ${s.reason && html`<div class="banner warning small">${s.reason}</div>`}
      <table class="kvtable"><tbody>
        <tr><th>${t('ui.reg.installation')}</th><td class="ltr"><b>${s.installation_id}</b> <${Copy} text=${s.installation_id} /></td></tr>
        ${row(t('ui.reg.licensee'), s.customer && s.customer + (s.licensee ? ' (' + t('ui.reg.licensee.' + s.licensee) + ')' : ''))}
        ${row(t('ui.reg.type'), s.type)}
        ${row(t('ui.reg.expires'), s.registered ? (s.days < 0 ? t('ui.reg.never') : s.expires + ' (' + t('ui.reg.days_left', { n: s.days }) + ')') : s.expires)}
        ${row(t('ui.reg.updates'), s.updates_until)}
        ${s.usage && html`<tr><th>${t('ui.reg.nodes')}</th><td>${quota(s.usage.nodes, s.node_limit)}</td></tr>
          <tr><th>${t('ui.reg.users')}</th><td>${quota(s.usage.users, s.user_limit)}</td></tr>
          <tr><th>${t('ui.reg.monitors')}</th><td>${quota(s.usage.monitors, s.monitor_limit)}</td></tr>
          ${s.site_monitor_limit > 0 && html`<tr><th>${t('ui.member.local')}</th><td>${quota(s.site_monitors, s.site_monitor_limit)}</td></tr>`}`}
        ${row(t('ui.reg.fingerprint'), s.fingerprint)}
      </tbody></table>
    <//>
    <${Card} title=${t('ui.reg.import')}>
      <div class="form">
        <p class="small muted" style=${{ margin: 0 }}>${t('ui.reg.import_hint')}</p>
        <input type="file" accept=".json,application/json" onChange=${(e) => e.target.files[0] && install(e.target.files[0])} disabled=${busy} />
        <textarea class="ltr mono" rows="6" placeholder='{"key_id": "…", "signature": "…"}' value=${text} onInput=${(e) => setText(e.target.value)}></textarea>
        <div class="row"><div class="spacer"></div><button class="btn primary" disabled=${busy || !text.trim()} onClick=${() => install(text)}>${t('ui.reg.install')}</button></div>
      </div>
    <//>
  </div>`;
}

function Audit() {
  const [f, setF] = useState({ actor: '', action: '', area: '', addr: '', session: '', range: '', risk: '', site: '' });
  const [sites, setSites] = useState([]);
  const [items, setItems] = useState(null);
  const [more, setMore] = useState(false);
  const [err, setErr] = useState(null);
  const [check, setCheck] = useState(null);
  const [limited, setLimited] = useState(0);
  const query = () => {
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries(f)) if (v.trim()) q.set(k, v.trim());
    return q;
  };
  const verify = async () => {
    try { setCheck(await get('/audit/verify' + (f.site ? '?site=' + encodeURIComponent(f.site) : ''))); } catch (e) { toastError(e); }
  };
  const load = async (before) => {
    const q = query();
    q.set('limit', '100');
    if (before) q.set('before', before);
    try {
      const r = await get('/audit?' + q);
      setItems(before ? [...items, ...r.items] : r.items);
      setMore(!f.site && r.items.length === 100);
      setSites(r.sites || []);
      setLimited(r.limited_days || 0);
      setErr(null);
    } catch (e) { setErr(e); }
  };
  useEffect(() => { load(); setCheck(null); }, [f.action, f.range, f.risk, f.site, f.session]);
  if (err && err.code === 'registration_required') return html`<div class="card"><div class="bd col" style=${{ gap: 'var(--sp-3)' }}>
    <b>${t('ui.audit.locked')}</b><p class="small muted" style=${{ margin: 0 }}>${t('ui.audit.locked_hint')} ${t('ui.reg.contact')}</p>
    <div><a class="btn primary" href="#/settings/registration">${t('ui.set.tab.registration')}</a></div></div></div>`;
  const set = (k) => (e) => setF({ ...f, [k]: e.target.value });
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <p class="muted small" style=${{ margin: 0 }}>${t('ui.audit.intro')}</p>
    ${limited > 0 && html`<div class="banner warning small">${t('ui.audit.limited', { days: limited })} <a href="#/settings/registration">${t('ui.set.tab.registration')}</a></div>`}
    <form class="row" onSubmit=${(e) => { e.preventDefault(); load(); }}>
      <input type="text" class="ltr" placeholder=${t('ui.audit.actor')} value=${f.actor} onInput=${set('actor')} style=${{ maxWidth: '180px' }} />
      <select value=${f.action} onChange=${set('action')} style=${{ maxWidth: '180px' }}>
        <option value="">${t('ui.audit.all')}</option>
        ${AUDIT_ACTIONS.map(a => html`<option value=${a}>${a}</option>`)}
      </select>
      <input type="text" class="ltr" placeholder=${t('ui.audit.area')} value=${f.area} onInput=${set('area')} style=${{ maxWidth: '180px' }} />
      <input type="text" class="ltr" placeholder=${t('ui.audit.addr')} value=${f.addr} onInput=${set('addr')} style=${{ maxWidth: '160px' }} />
      <input type="text" class="ltr" placeholder=${t('ui.audit.session')} title=${t('ui.audit.session_hint')} value=${f.session} onInput=${set('session')} style=${{ maxWidth: '120px' }} />
      <select value=${f.range} onChange=${set('range')} aria-label=${t('ui.audit.since')}>
        <option value="">${t('ui.audit.any_time')}</option>
        ${['24h', '7d', '30d', '90d'].map(r => html`<option value=${r}>${r}</option>`)}
      </select>
      <label class="row small" style=${{ gap: 'var(--sp-1)' }}><input type="checkbox" checked=${f.risk === 'high'} onChange=${(e) => setF({ ...f, risk: e.target.checked ? 'high' : '' })} />${t('ui.audit.high_only')}</label>
      ${sites.length > 0 && html`<select value=${f.site} onChange=${set('site')} aria-label=${t('ui.audit.site')} title=${t('ui.audit.site_hint')}>
        <option value="">${t('ui.audit.site_here')}</option>
        ${sites.map((x) => html`<option value=${x}>${t('ui.audit.site_of', { site: x })}</option>`)}
      </select>`}
      <button class="btn">${t('ui.audit.filter')}</button>
      <div class="spacer"></div>
      ${!limited && html`<a class="btn" href=${'api/v1/audit/export?format=csv&' + query()} download>${t('ui.audit.export_csv')}</a>
      <a class="btn" href=${'api/v1/audit/export?format=json&' + query()} download>${t('ui.audit.export_json')}</a>
      <button type="button" class="btn" onClick=${verify}>${t('ui.audit.verify')}</button>`}
    </form>
    ${check && html`<div class=${'banner ' + (check.ok ? 'ok' : 'error')}>${check.ok ? html`${t('ui.audit.verify_ok', { n: check.entries, head: '' })}<code class="ltr small">${check.head.slice(0, 16)}…</code>` : t('ui.audit.verify_bad', { problem: check.problem })}</div>`}
    ${err && html`<${ErrorBox} error=${err} />`}
    ${!items ? (!err && html`<${Loading} />`) : !items.length ? html`<${Empty} title=${t('ui.audit.empty')} />` : html`
    <div class="card"><div class="bd flush tbl-wrap"><table class="tbl dense">
      <thead><tr><th>${t('ui.audit.time')}</th><th>${t('ui.audit.actor')}</th><th>${t('ui.audit.action')}</th><th>${t('ui.audit.target')}</th><th>${t('ui.audit.area')}</th><th>${t('ui.audit.detail')}</th><th>${t('ui.audit.addr')}</th><th title=${t('ui.audit.session_hint')}>${t('ui.audit.client')}</th></tr></thead>
      <tbody>${items.map(e => html`<tr class=${e.risk === 'high' ? 'risk-high' : ''}>
        <td class="nowrap small">${fmtTime(e.at)}</td>
        <td class="ltr">${e.actor}</td>
        <td><code class=${e.action.endsWith('failed') ? 'crit-text' : ''}>${e.action}</code>${e.risk === 'high' ? html` <span class="tag warn">${t('ui.audit.high')}</span>` : ''}</td>
        <td class="ltr">${e.target || ''}</td>
        <td class="ltr small">${e.area || ''}</td>
        <td class="small ltr" style=${{ maxWidth: '420px', wordBreak: 'break-word' }}>${auditDetail(e.detail)}</td>
        <td class="ltr small muted">${e.addr || ''}</td>
        <td class="ltr small muted nowrap">${e.detail && e.detail.client && html`${e.detail.client.session && html`<a href="#" class="mono" title=${t('ui.audit.session_hint')}
          onClick=${(ev) => { ev.preventDefault(); setF({ ...f, session: e.detail.client.session }); }}>${e.detail.client.session}</a>`}
          <div title=${e.detail.client.ua || ''}>${browserOf(e.detail.client.ua)}</div>`}</td>
      </tr>`)}</tbody>
    </table></div></div>
    ${more && html`<div><button class="btn" onClick=${() => load(items[items.length - 1].id)}>${t('ui.audit.more')}</button></div>`}`}
  </div>`;
}

// HTTPS for the console: off, self-signed, an uploaded certificate or one
// the server asks for itself (ACME).
function SSLSettings() {
  const s = useFetch(() => get('/ssl'), []);
  const [f, setF] = useState(null);
  const [busy, setBusy] = useState(false);
  const [switched, setSwitched] = useState(false);
  useEffect(() => {
    if (!s.data) return;
    setF({
      mode: s.data.mode || 'off',
      redirect: !!s.data.redirect,
      sans: (s.data.sans || []).join(', '),
      domains: (s.data.domains || []).join(', '),
      email: s.data.email || '',
      strict_sni: !!s.data.strict_sni,
      cert_pem: '',
      key_pem: '',
    });
  }, [s.data]);
  if (s.error) return html`<${ErrorBox} error=${s.error} />`;
  if (!f) return html`<${Loading} />`;
  const st = s.data;
  const set = (k) => (e) => setF({ ...f, [k]: e.target.value, ...(k === 'mode' && e.target.value !== 'off' ? { redirect: true } : {}) });
  const readFile = (k) => (e) => {
    const file = e.target.files && e.target.files[0];
    if (!file) return;
    file.text().then((txt) => setF((cur) => ({ ...cur, [k]: txt })));
  };
  const downloadCert = async () => {
    try {
      const r = await get('/ssl/cert');
      const a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([r.pem], { type: 'application/x-pem-file' }));
      a.download = r.filename || 'unagikuma.crt';
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 2000);
    } catch (e) { toastError(e); }
  };
  const save = async (e) => {
    e.preventDefault();
    setBusy(true);
    try {
      const split = (v) => v.split(',').map(x => x.trim()).filter(Boolean);
      const res = await put('/ssl', {
        mode: f.mode,
        redirect: f.mode === 'off' ? false : !!f.redirect,
        sans: split(f.sans),
        domains: split(f.domains),
        email: f.email.trim(),
        strict_sni: f.mode === 'acme' ? !!f.strict_sni : false,
        cert_pem: f.cert_pem,
        key_pem: f.key_pem,
      });
      toast(t('ui.saved'));
      if (res && res.active && location.protocol === 'http:') setSwitched(true);
      s.reload();
    } catch (err) { toastError(err); }
    setBusy(false);
  };
  const httpsURL = 'https://' + location.host + location.pathname + location.hash;
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <${Card} title=${t('ui.ssl.title')}
      actions=${(st.mode === 'self' || st.mode === 'upload') && st.active && html`<button type="button" class="btn sm" onClick=${downloadCert}>${t('ui.ssl.download')}</button>`}>
      <p class="small muted" style=${{ marginTop: 0 }}>${t('ui.ssl.intro')}</p>
      <div class="kvs">
        <div class="kv"><div class="k">${t('ui.status')}</div><div class="v">${st.active ? t('ui.ssl.status_active') : t('ui.ssl.status_off')}</div></div>
        ${st.names && st.names.length > 0 && html`<div class="kv"><div class="k">${t('ui.ssl.names')}</div><div class="v ltr">${st.names.join(', ')}</div></div>`}
        ${st.fingerprint && html`<div class="kv"><div class="k">${t('ui.ssl.fingerprint')}</div><div class="v ltr mono">${st.fingerprint}</div></div>`}
        ${st.not_after && html`<div class="kv"><div class="k">${t('ui.ssl.expires')}</div><div class="v ltr">${fmtTime(st.not_after)}</div></div>`}
      </div>
      ${st.self_signed && st.active && html`<p class="small muted">${t('ui.ssl.self_note')}</p>`}
      ${st.error && html`<div class="banner error small" style=${{ marginTop: 'var(--sp-2)' }}>${st.error}</div>`}
      ${(st.warnings || []).map(w => html`<div class="banner warning small" style=${{ marginTop: 'var(--sp-2)' }}>${w}</div>`)}
    </${Card}>
    ${switched && html`<div class="banner ok">${t('ui.ssl.open_https')} <a class="ltr" href=${httpsURL}>${httpsURL}</a></div>`}
    ${st.cli_locked ? html`<div class="banner warning">${t(st.cli_http ? 'ui.ssl.cli_http_locked' : 'ui.ssl.cli_locked')}</div>` : html`
      <form class="card" onSubmit=${save}>
        <div class="bd form">
          <${Field} label=${t('ui.ssl.mode')}>
            <select value=${f.mode} onChange=${set('mode')}>
              <option value="off">${t('ui.ssl.mode.off')}</option>
              <option value="self">${t('ui.ssl.mode.self')}</option>
              <option value="upload">${t('ui.ssl.mode.upload')}</option>
              ${(me.registered || f.mode === 'acme') && html`<option value="acme">${t('ui.ssl.mode.acme')}</option>`}
            </select>
          </${Field}>
          ${f.mode === 'off' && st.mode !== 'off' && html`<div class="banner warning small">${t('ui.ssl.off_warning')}</div>`}
          ${f.mode !== 'off' && html`<label class="switch"><input type="checkbox" checked=${f.redirect} onChange=${(e) => setF({ ...f, redirect: e.target.checked })} /> ${t('ui.ssl.redirect')}</label>`}
          ${f.mode === 'self' && html`<${Field} label=${t('ui.ssl.sans')} hint=${t('ui.ssl.sans_hint')}>
            <input type="text" class="ltr" value=${f.sans} onInput=${set('sans')} placeholder="192.168.1.10, monitor.lan" />
          </${Field}>`}
          ${f.mode === 'upload' && html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
            <${Field} label=${t('ui.ssl.cert_pem')}>
              <input type="file" accept=".pem,.crt,.cer" onChange=${readFile('cert_pem')} />
              <textarea class="ltr mono" rows="4" value=${f.cert_pem} onInput=${set('cert_pem')} placeholder="-----BEGIN CERTIFICATE-----" />
            </${Field}>
            <${Field} label=${t('ui.ssl.key_pem')}>
              <input type="file" accept=".pem,.key" onChange=${readFile('key_pem')} />
              <textarea class="ltr mono" rows="4" value=${f.key_pem} onInput=${set('key_pem')} placeholder="-----BEGIN PRIVATE KEY-----" />
            </${Field}>
          </div>`}
          ${f.mode === 'acme' && html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
            <${Field} label=${t('ui.ssl.domains')} hint=${t('ui.ssl.domains_hint')}>
              <input type="text" class="ltr" value=${f.domains} onInput=${set('domains')} placeholder="monitor.example.com" required />
            </${Field}>
            <${Field} label=${t('ui.ssl.email')}>
              <input type="email" class="ltr" value=${f.email} onInput=${set('email')} placeholder="ops@example.com" />
            </${Field}>
            <label class="switch"><input type="checkbox" checked=${f.strict_sni} onChange=${(e) => setF({ ...f, strict_sni: e.target.checked })} /> ${t('ui.ssl.strict_sni')}</label>
            <div class="banner warning small">${t('ui.ssl.acme_note')}</div>
          </div>`}
          <div class="row"><div class="spacer"></div><button class="btn primary" disabled=${busy}>${t('ui.save')}</button></div>
        </div>
      </form>
    `}
  </div>`;
}


const TABS = ['general', 'gateway', 'heartbeat', 'scripts', 'registration'];
// Style and branding ("Buy me a coffee" until registered, then its own
// name) is the last of the advanced tabs;
// its old address, #/settings/branding, opens it there.
export const ADVANCED_TABS = ['regions', 'tunables', 'tokens', 'secrets', 'audit', 'branding'];

export function Settings({ tab, user, advanced, phone }) {
  useDocTitle(t(advanced ? 'ui.nav.advanced' : 'ui.nav.settings'));
  // Operators and viewers have no settings; an old link still shows the
  // password form, which now opens from their name in the sidebar.
  if (me.role !== 'admin' || tab === 'account') return html`<div class="page"><${Account} user=${user} /></div>`;
  const base = advanced ? '#/advanced/' : '#/settings/';
  // A phone shows the general settings only.
  const tabs = phone ? ['general'] : advanced ? ADVANCED_TABS.filter(k => k !== 'audit' || me.registered) : [...TABS, 'ssl'];
  if (!tabs.includes(tab)) tab = tabs[0];
  let body;
  switch (tab) {
    case 'nodes': body = html`<${Nodes} embedded />`; break;
    case 'regions': body = html`<${Regions} />`; break;
    case 'audit': body = html`<${Audit} />`; break;
    case 'registration': body = html`<${Registration} />`; break;
    case 'ssl': body = html`<${SSLSettings} />`; break;
    case 'branding': body = html`<${Branding} />`; break;
    case 'scripts': body = html`<${CheckScripts} />`; break;
    case 'tunables': body = html`<${Tunables} />`; break;
    case 'tokens': body = html`<${Tokens} />`; break;
    case 'secrets': body = html`<${Secrets} />`; break;
    case 'gateway': body = html`<${General} part="gateway" />`; break;
    case 'heartbeat': body = html`<${General} part="heartbeat" />`; break;
    // What the installation is (version, host, storage) sits under the general settings.
    default: body = html`<${General} /><${System} />`;
  }
  return html`<div class="page">
    ${tabs.length > 1 && html`<div class="tabs">${tabs.map(k => html`<a href=${base + k} class=${tab === k ? 'on' : ''} title=${tip('ui.set.tab.' + k)}>${k === 'branding' && me.registered ? t('ui.set.tab.branding_registered') : t('ui.set.tab.' + k)}</a>`)}</div>`}
    ${body}
  </div>`;
}
