// Monitor list: dense table with heartbeat bars, or the honeycomb, with
// search and status chips. A row opens the monitor's page; ticked rows can
// be checked now, paused, resumed or deleted together.
import { html, useState, useEffect, useMemo, useRef } from '../lib.js';
import { t, tn, tip, fmtNum, fmtTime } from '../i18n.js';
import { get, post, me } from '../api.js';
import { storageGet, storageSet } from '../storage.js';
import { onLive } from '../live.js';
import { ObservationMarks, sitesDisagree } from '../observations.js';
import { useFetch, useLive, Loading, ErrorBox, Empty, Pill, Beats, Ago, Seg, Toggle, pct, msText, reasonText, enc, go, toast, toastError, confirmDialog, useDocTitle, replaceRoute, monitorsPath, Modal, Field, regionTitle, Dot, Glyph } from '../ui.js';
import { QuickAdd } from './editor.js';
import { DurationInput } from './options.js';
import { Hive, Legend } from './overview.js';

function savedView() {
  return storageGet('unagikuma.monview') || 'list';
}

const CHIPS = ['critical', 'degraded', 'unknown', 'ok', 'pending', 'paused'];

function splitStatus(q) {
  const m = q.match(/(^|\s)status:(\w+)/);
  return { status: m ? m[2] : '', rest: q.replace(/(^|\s)status:\w+/, '').trim() };
}

// MonitorTabs switches between the monitor list and the certificate and
// domain expiry dates the checks found.
// cmpNum matches a number against "3", "<3", ">=2" and the like.
function cmpNum(n, v) {
  const m = /^(<=|>=|<|>|=)?(\d+)$/.exec(v);
  if (!m) return false;
  const x = Number(m[2]);
  return { '<': n < x, '<=': n <= x, '>': n > x, '>=': n >= x }[m[1]] ?? n === x;
}

// durSeconds turns 15, 15s, >=5m into the same comparison in seconds.
function durSeconds(v) {
  const m = /^(<=|>=|<|>|=)?(\d+)([smh]?)$/.exec(v);
  return m ? (m[1] || '') + Number(m[2]) * ({ m: 60, h: 3600 }[m[3]] || 1) : '';
}

export function MonitorTabs({ tab }) {
  return html`<div class="tabs"><a href="#/monitors" class=${tab === 'list' ? 'on' : ''} title=${tip('ui.mon.tab_list')}>${t('ui.mon.tab_list')}</a><a href="#/expiry" class=${tab === 'expiry' ? 'on' : ''} title=${tip('ui.exp.title')}>${t('ui.exp.title')}</a></div>`;
}

const PAGE = 200;

const hasSites = (r) => !!(r.observations && r.observations.rows && r.observations.rows.length);

export function Monitors({ query }) {
  useDocTitle(t('ui.nav.monitors'));
  const [q, setQ] = useState(query.get('q') || '');
  const [sort, setSort] = useState(query.get('sort') || 'status');
  const [quick, setQuick] = useState(false);
  const [sel, setSel] = useState(new Set());
  const regions = useFetch(() => get('/regions'), []);
  const [view, setView] = useState(savedView());
  const changeView = (v) => { setView(v); storageSet('unagikuma.monview', v); };
  // In a cluster each monitor has a line with what every site sees. It can
  // be switched off for a shorter list; where sites disagree it stays.
  const [sites, setSites] = useState(storageGet('unagikuma.monsites') !== 'off');
  const showSites = (on) => { setSites(on); storageSet('unagikuma.monsites', on ? 'on' : 'off'); };
  // "-latency" is the latency order reversed.
  const sortKey = sort.replace(/^-/, ''), sortDesc = sort.startsWith('-');
  const list = useFetch(() => get('/monitors?sort=' + sortKey + (sortDesc ? '&order=desc' : '')), [sort]);
  const sortBy = (k) => replaceRoute(monitorsPath(q, sortKey === k && !sortDesc ? '-' + k : k));
  const Th = ({ k, cls, title, children }) => html`<th class=${cls || ''} title=${title || ''} aria-sort=${sortKey === k ? (sortDesc ? 'descending' : 'ascending') : 'none'}>
    <button type="button" class=${'th-sort' + (sortKey === k ? ' on' : '')} onClick=${() => sortBy(k)}>${children}<span aria-hidden="true">${sortKey === k ? (sortDesc ? ' ▴' : ' ▾') : ''}</span></button></th>`;
  const beats = useFetch(() => get('/monitors/heartbeats?range=24h&cells=36'), []);
  useLive(['heartbeat'], beats.reload, 5000);
  useLive(['reset'], list.reload, 500);
  // State events carry the full row: patch it in place. They are
  // gathered for a second and applied together, so a burst of changes
  // re-renders the table once, not once per monitor.
  const pending = useRef(new Map());
  useEffect(() => {
    let timer = 0;
    const flush = () => {
      timer = 0;
      const batch = pending.current;
      pending.current = new Map();
      list.setData(d => {
        if (!d) return d;
        const items = d.items.slice();
        let missing = false;
        const at = new Map(items.map((x, i) => [x.name, i]));
        for (const [name, row] of batch) {
          const i = at.get(name);
          if (i === undefined) missing = true; else items[i] = row;
        }
        if (missing) list.reload();
        return { ...d, items };
      });
    };
    const off = onLive('state', (row) => {
      if (!row || !row.name) return;
      pending.current.set(row.name, row);
      if (!timer) timer = setTimeout(flush, 1000);
    });
    return () => { off && off(); if (timer) clearTimeout(timer); };
  }, []);
  // The search box and the order are in the top bar.
  useEffect(() => { setQ(query.get('q') || ''); }, [query.get('q')]);
  useEffect(() => { setSort(query.get('sort') || 'status'); }, [query.get('sort')]);

  // The table follows the search a moment after typing stops.
  const [fq, setFq] = useState(q);
  useEffect(() => { const id = setTimeout(() => setFq(q), 200); return () => clearTimeout(id); }, [q]);
  const { status, rest } = splitStatus(fq);
  const counts = useMemo(() => {
    const c = {};
    for (const r of (list.data ? list.data.items : [])) c[r.status] = (c[r.status] || 0) + 1;
    return c;
  }, [list.data]);
  const rows = useMemo(() => {
    if (!list.data) return [];
    const words = rest.toLowerCase().split(/\s+/).filter(Boolean);
    return list.data.items.filter(r => {
      if (status && r.status !== status) return false;
      return words.every(w => {
        const neg = w.startsWith('-') && w.length > 1;
        const term = neg ? w.slice(1) : w;
        const [k, v] = term.includes(':') ? term.split(/:(.*)/) : ['', term];
        let hit;
        switch (k) {
          case 'type': hit = r.type.toLowerCase() === v || r.written_type.toLowerCase() === v; break;
          case 'tag': hit = r.tags.some(tg => tg.k.toLowerCase() === v.split(':')[0] && (!v.includes(':') || (tg.v || '').toLowerCase() === v.split(':')[1])); break;
          case 'group': hit = (r.group || '').toLowerCase().includes(v); break;
          case 'depth': hit = r.depth.toLowerCase() === v; break;
          case 'policy': hit = (r.policy || '').toLowerCase() === v; break;
          case 'region': hit = (r.region || '').toLowerCase() === v; break;
          case 'flag': hit = r.flags.includes(v); break;
          case 'attempts': hit = cmpNum(r.max_attempts, v); break;
          // failed:2 / failed:>=2 — rounds that failed in a row so far (a hard failure shows the monitor's attempts).
          case 'failed':
          case 'failures': hit = cmpNum(r.attempt, v); break;
          case 'interval':
          case 'interval_s': hit = cmpNum(r.interval_s || 0, durSeconds(v)); break;
          case 'retry':
          case 'retry_s': hit = cmpNum(r.retry_s || 0, String(v).replace(/s$/, '')); break;
          default: hit = [r.name, r.title, r.target, r.group, r.keyword].join(' ').toLowerCase().includes(term);
        }
        return hit !== neg;
      });
    });
  }, [list.data, status, rest]);

  // The group, region and tag filters are terms of the search.
  const termOf = (k) => { const m = q.match(new RegExp('(^|\\s)' + k + ':(\\S+)')); return m ? m[2] : ''; };
  const setTerm = (k, v) => {
    const next = (q.replace(new RegExp('(^|\\s)' + k + ':\\S+', 'g'), ' ') + (v ? ' ' + k + ':' + v : '')).replace(/\s+/g, ' ').trim();
    setQ(next);
    replaceRoute(monitorsPath(next, sort));
  };
  const groupNames = useMemo(() => [...new Set(((list.data && list.data.items) || []).map(r => r.group).filter(Boolean))].sort(), [list.data]);
  const tagKeys = useMemo(() => [...new Set(((list.data && list.data.items) || []).flatMap(r => r.tags.map(tg => tg.k)))].sort(), [list.data]);
  const [moving, setMoving] = useState(null);
  // Attempts and interval of the picked monitors, changed together.
  const [editing, setEditing] = useState(null);
  const change = async (e) => {
    e.preventDefault();
    try {
      const body = { names: picked.map(r => r.name) };
      if (editing.attempts !== '') body.attempts = Number(editing.attempts);
      if (editing.interval.trim()) body.interval = editing.interval.trim();
      const res = await post('/monitors/set', body);
      toast(tn('ui.mon.changed_n', res.changed));
      setEditing(null);
      setSel(new Set());
      list.reload();
    } catch (e2) { toastError(e2); }
  };
  const move = async (e) => {
    e.preventDefault();
    try {
      const res = await post('/monitors/move', { names: picked.map(r => r.name), ...(moving.group.trim() ? { group: moving.group.trim() } : {}), region: moving.region });
      toast(tn('ui.mon.moved_n', res.moved));
      setMoving(null);
      setSel(new Set());
      list.reload();
    } catch (e2) { toastError(e2); }
  };

  const setStatus = (s) => {
    const next = (s === status ? rest : (rest + ' status:' + s)).trim();
    setQ(next);
    replaceRoute(monitorsPath(next, sort));
  };
  // Only ticked rows that are still listed count: a filter or a deletion
  // elsewhere must not leave hidden monitors selected.
  const picked = rows.filter(r => sel.has(r.name));
  const allPicked = rows.length > 0 && picked.length === rows.length;
  const toggle = (name) => {
    const n = new Set(sel);
    n.has(name) ? n.delete(name) : n.add(name);
    setSel(n);
  };
  const toggleAll = () => setSel(allPicked ? new Set() : new Set(rows.map(r => r.name)));
  const checkNow = async () => {
    let n = 0, bad = 0, failed = 0;
    const queue = [...picked];
    const worker = async () => {
      for (let r = queue.shift(); r; r = queue.shift()) {
        try {
          const res = await post('/monitors/' + enc(r.name) + '/check');
          n++;
          if (res && res.done && res.status !== 'ok') bad++;
        } catch (err) {
          if (++failed === 1) toastError(err);
        }
      }
    };
    await Promise.all(Array.from({ length: Math.min(10, queue.length) }, worker));
    toast(t('ui.mon.checks_done', { n, bad, failed }), bad || failed ? 'error' : undefined);
    list.reload();
  };
  // Pause or resume every ticked monitor in one change to the file.
  const pauseAll = async (paused) => {
    const names = picked.map(r => r.name);
    const etags = {};
    for (const r of picked) if (r.etag) etags[r.name] = r.etag;
    try {
      const res = await post('/monitors/bulk_pause', { names, paused, etags });
      toast(t(paused ? 'ui.mon.paused_n' : 'ui.mon.resumed_n', { n: fmtNum(res.changed) }));
      if (res.skipped && res.skipped.length) toast(t('ui.mon.resume_skipped', { names: res.skipped.join(', ') }), 'error');
      list.reload();
    } catch (e) { toastError(e); }
  };
  const nPaused = picked.filter(r => r.status === 'paused').length;
  const remove = async () => {
    const names = picked.map(r => r.name);
    if (!await confirmDialog(tn('ui.mon.delete_selected_confirm', names.length, { names: names.slice(0, 8).join(', ') + (names.length > 8 ? ' …' : '') }), { danger: true, ok: t('ui.delete') })) return;
    const etags = {};
    for (const r of picked) if (r.etag) etags[r.name] = r.etag;
    try {
      await post('/monitors/bulk_delete', { names, etags });
      toast(tn('ui.mon.deleted_n', names.length));
      setSel(new Set());
      list.reload();
    } catch (e) { toastError(e); }
  };

  const total = list.data ? list.data.items.length : 0;
  // Thousands of rows at once make the page slow: the first PAGE are
  // drawn, more on request; the search and the counts cover them all.
  const [shown, setShown] = useState(PAGE);
  useEffect(() => setShown(PAGE), [fq, sort]);
  const visible = useMemo(() => (rows.length > shown ? rows.slice(0, shown) : rows), [rows, shown]);
  // Typing in the search box re-renders this page on every key; the rows
  // only change when the filtered list, the heartbeats or the ticks do.
  const tbody = useMemo(() => visible.map(r => html`<tr key=${r.name} class=${'click ' + r.status + (sel.has(r.name) ? ' picked' : '')} onClick=${() => go('/monitors/' + enc(r.name))}>
            <td class="sel" onClick=${(e) => e.stopPropagation()}><input type="checkbox" checked=${sel.has(r.name)} onChange=${() => toggle(r.name)} aria-label=${r.title} /></td>
            <td class="nowrap mon-st" title=${r.last_change ? t('ui.mon.changed') + ': ' + fmtTime(r.last_change) : ''}><${Pill} status=${r.status} soft=${r.state_type === 'soft' && r.status !== 'ok' && r.status !== 'pending'} />
              ${r.state_type === 'soft' && r.attempt > 0 && r.status !== 'ok' && html` <span class="small muted">${r.attempt}/${r.max_attempts}</span>`}</td>
            <td class="mon-name">
              <div class="row nowrap mon-line" title=${[r.written_type, r.group, r.target, r.status !== 'ok' && r.reason ? reasonText(r.reason, r.detail) : ''].filter(Boolean).join(' · ')}><span class="mon-nm"><a class="name" href=${'#/monitors/' + enc(r.name)} onClick=${(e) => e.stopPropagation()}>${r.title}</a>
                ${r.flags.includes('weak') && html`<span class="tag weak" title=${t('ui.flag.weak_hint')}>${t('ui.flag.weak')}</span>`}
                ${r.flags.includes('weak_tls') && html`<span class="tag weak" title=${t('ui.flag.weak_tls_hint')}>${t('ui.flag.weak_tls')}</span>`}
                ${r.flags.includes('held') && html`<span class="tag" title=${t('ui.flag.held_hint')}>${t('ui.flag.held')}</span>`}
                ${r.incident && r.incident.acked && html`<span class="tag">${t('ui.inc.acked_short')}</span>`}</span>
                <span class="tag type">${r.written_type}</span><span class="mon-more">${r.status !== 'ok' && r.reason ? html`<span class=${'mon-reason' + (r.status === 'critical' ? ' err-text' : '')}>${reasonText(r.reason, r.detail)}</span>` : ''}${r.group ? html`<span class="tag group" title=${t('ui.group')}>${r.group}</span>` : ''}<span class="ltr mon-target">${r.target}</span></span>
              </div>
              ${hasSites(r) && (sites || sitesDisagree(r.observations)) && html`<div class="mon-sites"><${ObservationMarks} snapshot=${r.observations} /></div>`}
            </td>
            <td class="hide-sm mon-beats"><${Beats} cells=${beats.data && beats.data.items[r.name]} /></td>
            <td class="right nowrap hide-sm">${msText(r.latency_ms)}</td>
            <td class="right nowrap mon-up" title=${r.uptime_24h == null && r.coverage_24h > 0 ? t('ui.uptime.coverage', { pct: pct(r.coverage_24h, 0) }) : ''}>${r.uptime_24h == null && r.status !== 'paused' ? html`<span class="faint small">${t('ui.uptime.collecting')}</span>` : pct(r.uptime_24h)}</td>
            <td class="nowrap small muted hide-sm hide-md"><${Ago} at=${r.last_change} /></td>
            <td class="right nowrap act">${!(me.member && !r.site_local) && html`<a class="btn sm icon" href=${'#/monitors/' + enc(r.name) + '/edit'} onClick=${(e) => e.stopPropagation()} title=${t('ui.edit')} aria-label=${t('ui.edit') + ': ' + r.title}><${Glyph} name="edit" /></a>`}</td>
          </tr>`), [visible, beats.data, sel, sites]);
  return html`<div class="page list">
    <div class="row mon-head" style=${{ flexWrap: 'wrap', alignItems: 'center' }}>
      <${MonitorTabs} tab="list" />
      <div class="spacer"></div>
      ${view === 'list' && list.data && list.data.items.some(hasSites) && html`<${Toggle} on=${sites} onChange=${showSites} title=${t('ui.mon.sites_hint')}>${t('ui.mon.votes')}<//>`}
      <${Seg} value=${view} onChange=${changeView} options=${[['list', t('ui.mon.view_list'), tip('ui.mon.view_list')], ['hive', t('ui.mon.view_hive'), tip('ui.mon.view_hive')]]} />
      ${me.member
        ? html`<button class="btn primary" disabled title=${t('ui.member.shared_on_master', { name: me.masterName })}>${t('ui.mon.quick_add')}</button>
          <button class="btn" disabled title=${t('ui.member.shared_on_master', { name: me.masterName })}>${t('ui.mon.add')}</button>`
        : html`<button class="btn primary" title=${tip('ui.mon.quick_add')} onClick=${() => setQuick(true)}><${Glyph} name="plus" />${t('ui.mon.quick_add')}</button>
          <a class="btn" href="#/monitors/new" title=${tip('ui.mon.add')}>${t('ui.mon.add')}</a>`}
      ${editing && html`<${Modal} title=${tn('ui.mon.edit_title', picked.length)} onClose=${() => setEditing(null)}>
      <form class="form" onSubmit=${change}>
        <p class="muted small">${t('ui.mon.edit_hint')}</p>
        <${Field} label=${t('ui.opt.attempts')}><input type="number" min="1" max="100" value=${editing.attempts} placeholder=${t('ui.mon.move_keep')} onInput=${(e) => setEditing({ ...editing, attempts: e.target.value })} /><//>
        <${Field} label=${t('ui.interval')}><${DurationInput} value=${editing.interval} onValue=${(v) => setEditing({ ...editing, interval: v })} min="1s" max="720h" example="1m" none=${t('ui.mon.move_keep')} /><//>
        <div class="row"><div class="spacer"></div><button class="btn primary" disabled=${editing.attempts === '' && !editing.interval.trim()}>${t('ui.save')}</button></div>
      </form>
    <//>`}
      ${moving && html`<${Modal} title=${tn('ui.mon.move_title', picked.length)} onClose=${() => setMoving(null)}>
      <form class="form" onSubmit=${move}>
        <${Field} label=${t('ui.group')} hint=${t('ui.mon.move_group_hint')}><input type="text" list="move-groups" value=${moving.group} onInput=${(e) => setMoving({ ...moving, group: e.target.value })} />
          <datalist id="move-groups">${groupNames.map(g => html`<option value=${g} />`)}</datalist><//>
        <${Field} label=${t('ui.region.field')}><select value=${moving.region} onChange=${(e) => setMoving({ ...moving, region: e.target.value })}>
          <option value="">${t('ui.mon.move_keep')}</option>
          ${((regions.data && regions.data.items) || []).map(rg => html`<option value=${rg.name}>${regionTitle(rg.name)}</option>`)}</select><//>
        <div class="row"><div class="spacer"></div><button class="btn primary" disabled=${!moving.group.trim() && !moving.region}>${t('ui.mon.move')}</button></div>
      </form>
    <//>`}
    </div>
    ${picked.length > 0 && html`<div class="mon-bulkrow"><div class="row mon-bulk"><button class="btn sm" onClick=${() => pauseAll(true)} disabled=${picked.length === nPaused}>${t('ui.mon.pause')}</button> <button class="btn sm" onClick=${() => pauseAll(false)} disabled=${!nPaused}>${t('ui.mon.resume')}</button>
          <button class="btn sm" onClick=${checkNow}>${t('ui.mon.check_all')}</button> ${me.role === 'admin' && !me.member && html`<button class="btn sm" onClick=${() => setMoving({ group: '', region: '' })}>${t('ui.mon.move')}</button> <button class="btn sm" onClick=${() => setEditing({ attempts: '', interval: '' })}>${t('ui.mon.edit')}</button>`} ${!me.member && html`<button class="btn sm danger" onClick=${remove}>${t('ui.delete')}</button>`}<button class="btn sm" onClick=${() => setSel(new Set())} aria-label=${t('ui.close')}>×</button></div></div>`}
    <div class="row filters">
      <div class="chips">
        <button class=${'chip' + (!status ? ' on' : '')} onClick=${() => setStatus(status)}>${t('ui.all')} <b>${fmtNum(total)}</b></button>
        ${CHIPS.filter(s => counts[s]).map(s => html`<button class=${'chip' + (status === s ? ' on' : '')} onClick=${() => setStatus(s)}><${Dot} status=${s} />${t('status.' + s)} <b>${fmtNum(counts[s])}</b></button>`)}
      </div>
      ${groupNames.length > 1 && html`<select value=${termOf('group')} onChange=${(e) => setTerm('group', e.target.value)} aria-label=${t('ui.group')}>
        <option value="">${t('ui.mon.all_groups')}</option>
        ${groupNames.map(g => html`<option value=${g.toLowerCase()}>${g}</option>`)}</select>`}
      ${regions.data && regions.data.items.length > 1 && html`<select value=${termOf('region')} onChange=${(e) => setTerm('region', e.target.value)} aria-label=${t('ui.region.field')}>
        <option value="">${t('ui.mon.all_regions')}</option>
        ${regions.data.items.map(rg => html`<option value=${rg.name}>${regionTitle(rg.name)}</option>`)}</select>`}
      ${tagKeys.length > 0 && html`<select value=${termOf('tag')} onChange=${(e) => setTerm('tag', e.target.value)} aria-label=${t('ui.tags')}>
        <option value="">${t('ui.mon.all_tags')}</option>
        ${tagKeys.map(k => html`<option value=${k.toLowerCase()}>${k}</option>`)}</select>`}
    </div>
    <${ErrorBox} error=${list.error} retry=${list.reload} />
    <div class="card scroll"><div class="bd flush tbl-wrap">
      ${!list.data ? html`<${Loading} />` : !total ? html`<${Empty} title=${t('ui.mon.none')}><p>${t('ui.mon.none_hint')}</p>${me.member ? html`<p class="small muted">${t('ui.member.shared_on_master', { name: me.masterName })}</p>` : html`<a class="btn primary" href="#/monitors/new" title=${tip('ui.mon.add')}>${t('ui.mon.add')}</a>`}<//>` :
        !rows.length ? html`<${Empty} title=${t('ui.mon.no_match')} /> ` :
        view === 'hive' ? html`<div class="row" style=${{ padding: 'var(--sp-3) var(--sp-4) 0' }}><${Legend} /></div><${Hive} rows=${rows} />` :
        html`<table class="tbl mon-table">
          <thead><tr>
            <th class="sel"><input type="checkbox" checked=${allPicked} onChange=${toggleAll} aria-label=${t('ui.mon.select_all')} title=${t('ui.mon.select_all')} /></th>
            <${Th} k="status">${t('ui.status')}<//><${Th} k="name">${t('ui.monitor')}<//><th class="hide-sm" title=${t('ui.mon.window24h')}>${t('ui.mon.last24h')}</th>
            <${Th} k="latency" cls="right hide-sm" title=${tip('ui.latency')}>${t('ui.latency')}<//><${Th} k="uptime" cls="right" title=${t('ui.mon.window24h')}>${t('ui.uptime24h')}<//><${Th} k="last_change" cls="hide-sm hide-md" title=${tip('ui.mon.changed')}>${t('ui.mon.changed')}<//><th class="act"></th>
          </tr></thead>
          <tbody>${tbody}</tbody>
        </table>${rows.length > shown ? html`<div class="row" style=${{ justifyContent: 'center', padding: 'var(--sp-3)' }}>
          <button class="btn" onClick=${() => setShown(shown + PAGE)}>${t('ui.mon.show_more', { n: fmtNum(Math.min(PAGE, rows.length - shown)), left: fmtNum(rows.length - shown) })}</button>
          <button class="btn" onClick=${() => setShown(rows.length)}>${t('ui.mon.show_all', { n: fmtNum(rows.length) })}</button></div>` : ''}`}
    </div></div>
    ${quick && html`<${QuickAdd} onClose=${() => setQuick(false)} onDone=${() => { setQuick(false); list.reload(); beats.reload(); }} region=${termOf('region')} />`}
  </div>`;
}
