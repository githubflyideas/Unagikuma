// Event log and notification log.
import { html, useState, useEffect, useRef } from '../lib.js';
import { t, tip, fmtTime } from '../i18n.js';
import { get, qs, me } from '../api.js';
import { useFetch, useLive, Loading, ErrorBox, Empty, Dot, msText, enc, href, useDocTitle, useRoute, go, causeText } from '../ui.js';

import { HistorySite } from './history-site.js';

const SEV = { critical: 'critical', warning: 'degraded', info: 'ok', ok: 'ok' };
const TYPES = ['STATE', 'INCIDENT', 'NOTIFY', 'ACK', 'SILENCE', 'CONFIG', 'SYSTEM', 'PARTIAL', 'DRILL'];

// eventText shows an event in the UI language from the code it was
// recorded with; events written before codes existed keep their text.
export function eventText(e) {
  const d = e.data || {};
  if (!d.msg) return e.message;
  if (d.msg === 'state') return t('status.' + d.from) + ' → ' + t('status.' + d.to);
  const kind = d.kind ? t('ev.kind.' + d.kind) : '';
  const params = { ...d, kind: kind === 'ev.kind.' + d.kind ? d.kind : kind };
  // System texts that take no arguments share the notification wording.
  for (const k of ['ev.' + d.msg, 'sys.' + d.msg]) {
    const s = t(k, params);
    if (s !== k) return s;
  }
  return e.message;
}

const RANK = { critical: 3, warning: 2, info: 1, ok: 1 };

// Timeline is one monitor's history: what happened in the same second (the
// state changed, a problem opened, the alert went out) is one line, in the
// order it happened.
function Timeline({ items }) {
  const lines = [];
  for (const e of items) {
    const at = String(e.at).slice(0, 19), last = lines[lines.length - 1];
    if (last && last.at === at && last.site === (e.site || '')) last.events.unshift(e);
    else lines.push({ at, site: e.site || '', events: [e] });
  }
  return html`<table class="tbl timeline"><tbody>${lines.map(l => {
    const worst = l.events.reduce((a, e) => (RANK[e.severity] > (RANK[a] || 0) ? e.severity : a), l.events[0].severity);
    return html`<tr>
      <td class="tl-dot"><${Dot} status=${SEV[worst] || 'pending'} /></td>
      <td class="nowrap small muted tl-at">${fmtTime(l.events[0].at)}</td>
      <td>${l.site && html`<span class="tag">${l.site}</span> `}${l.events.map((e, i) => html`${i ? html`<span class="faint"> · </span>` : ''}<span class=${i ? 'muted' : ''} title=${typeText(e.type)}>${eventText(e)}</span>`)}</td></tr>`;
  })}</tbody></table>`;
}

const typeText = (x) => t('ui.evtype.' + x);

export function EventRows({ items, hideMonitor, mark = -1 }) {
  if (!items.length) return html`<${Empty}>${t('ui.events.none')}<//>`;
  if (hideMonitor && mark < 0) return html`<${Timeline} items=${items} />`;
  return html`<div class="tbl-wrap"><table class="tbl ev-rows"><tbody>${items.map((e, i) => html`<tr class=${i === mark ? 'ev-mark' : ''}>
    <td style=${{ width: '18px' }}><${Dot} status=${SEV[e.severity] || 'pending'} /></td>
    <td class="nowrap small muted">${fmtTime(e.at)}</td>
    <td class="nowrap"><span class="tag">${typeText(e.type)}</span></td>
    ${!hideMonitor && html`<td class="nowrap">${e.monitor ? html`<a href=${href('/monitors/' + enc(e.monitor))}>${e.monitor}</a>` : ''}</td>`}
    <td>${i === mark && html`<span class="tm-here">${t('ui.tm.here')}</span> `}${e.site && html`<span class="tag">${e.site}</span>`} ${eventText(e)}</td>
  </tr>`)}</tbody></table></div>`;
}

// The time machine opens the log at a moment (#/events?at=…&monitor=…),
// e.g. from an alert that was not sent: an hour either side of it, for that
// monitor, and steps an hour at a time. The server caps the search text
// at MAX_Q characters; the box counts them the same way (capQ).
const HOUR = 3600e3;
const MAX_Q = 64;
const WHY = ['outage_saved', 'outage_merged', 'cap_saved', 'soft_filtered'];
export function timeMachinePath(at, monitor, why) {
  const p = new URLSearchParams({ at: new Date(at).toISOString() });
  if (monitor) p.set('monitor', monitor);
  if (why) p.set('why', why);
  return '/events/events?' + p.toString();
}

// The time machine loads pages until it reaches the moment, at most this
// many (the first page holds the newest 100 of the window only).
const MAX_PAGES = 10;

// capQ keeps the search text to MAX_Q characters counted as the server and
// the API document count them: code points (an emoji is one), without the
// spaces around the text.
export function capQ(v) {
  if ([...v.trim()].length <= MAX_Q) return v;
  const rest = v.trimStart();
  return v.slice(0, v.length - rest.length) + [...rest].slice(0, MAX_Q).join('');
}

// nearest is the index of the event recorded closest to a time.
function nearest(items, at) {
  let best = -1, gap = Infinity;
  items.forEach((e, i) => { const g = Math.abs(Date.parse(e.at) - at); if (g < gap) { gap = g; best = i; } });
  return best;
}

function EventsTab() {
  const route = useRoute();
  const monitor = route.query.get('monitor') || '';
  const atRaw = Date.parse(route.query.get('at') || '');
  const at = Number.isFinite(atRaw) ? atRaw : 0;
  const why = WHY.includes(route.query.get('why')) ? route.query.get('why') : '';
  const [shift, setShift] = useState(0);
  const [site, setSite] = useState('');
  const [type, setType] = useState('');
  const [sev, setSev] = useState('');
  const [draft, setDraft] = useState('');
  const [text, setText] = useState('');
  const [pages, setPages] = useState([]);
  // A page asked for before the filters or the window changed is dropped
  // when it comes back.
  const gen = useRef(0);
  const busy = useRef(false);
  const reset = () => { gen.current++; setPages([]); };
  // Typing searches as it goes, once the keys pause.
  useEffect(() => {
    const id = setTimeout(() => { reset(); setText(draft.trim()); }, 300);
    return () => clearTimeout(id);
  }, [draft]);
  useEffect(() => { setShift(0); reset(); }, [at, monitor]);
  const from = at + shift * HOUR - HOUR, to = at + shift * HOUR + HOUR;
  const win = at ? { since: new Date(from).toISOString(), until: new Date(to).toISOString() } : {};
  const params = { site, type, severity: sev, monitor, q: text, ...win, limit: 100 };
  // Each answer remembers the query it is for: right after the filters or
  // the window change, the previous answer is still on screen for a moment
  // and must not be marked (or scrolled to) as the moment.
  const query = qs(params);
  const first = useFetch(() => get('/events' + query).then((d) => ({ ...d, query })), [site, type, sev, monitor, text, at, shift]);
  const current = !!first.data && first.data.query === query;
  useLive(at > 0 ? [] : ['event'], first.reload, 1000);
  const more = async () => {
    const last = pages.length ? pages[pages.length - 1] : first.data;
    if (!last || !last.next_cursor || busy.current) return;
    const g = gen.current;
    busy.current = true;
    try {
      const p = await get('/events' + qs({ ...params, before: last.next_cursor }));
      if (g === gen.current) setPages([...pages, p]);
    } finally { busy.current = false; }
  };
  // The first page is read again as events arrive: a row already on a
  // later page is shown once.
  const seen = new Set();
  const items = first.data ? [first.data, ...pages].flatMap(p => p.items).filter((e) => !seen.has(e.id) && seen.add(e.id)) : [];
  const last = pages.length ? pages[pages.length - 1] : first.data;
  const step = (n) => { reset(); setShift(shift + n); };
  // The moment is marked only in a window that holds it, and only once the
  // rows reach back to it; until then the next pages are read (newest first).
  const inWindow = at > 0 && at >= from && at <= to;
  const reached = !!first.data && (!last.next_cursor || items.some((e) => Date.parse(e.at) <= at));
  useEffect(() => {
    if (inWindow && !reached && !first.loading && pages.length < MAX_PAGES) more().catch(() => {});
  });
  const mark = inWindow && reached && current ? nearest(items, at) : -1;
  // The marked row is brought to the middle of the view once per moment and
  // window; scrolling away afterwards is left alone.
  const box = useRef(null);
  const shown = useRef('');
  useEffect(() => {
    const key = at + '|' + shift + '|' + monitor;
    if (mark < 0 || shown.current === key || !box.current) return;
    const row = box.current.querySelector('tr.ev-mark');
    if (!row) return;
    shown.current = key;
    const still = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
    row.scrollIntoView({ block: 'center', behavior: still ? 'auto' : 'smooth' });
  });
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    ${at > 0 && html`<div class="banner info tmachine">
      <div><b>${t('ui.tm.title')}</b> · <span class="ltr">${fmtTime(at + shift * HOUR - HOUR)} – ${fmtTime(at + shift * HOUR + HOUR)}</span>
        ${why && html` <span class="tag warn">${t('ui.value.' + why)}</span>`}
        ${why && html`<div class="small muted">${t('ui.value.hint.' + why)}</div>`}</div>
      <div class="spacer"></div>
      <div class="row" style=${{ gap: 'var(--sp-2)' }}>
        <button class="btn sm" onClick=${() => step(-1)}>${t('ui.tm.earlier')}</button>
        <button class="btn sm" onClick=${() => step(1)}>${t('ui.tm.later')}</button>
        <button class="btn sm" onClick=${() => go('/events/events')}>${t('ui.tm.now')}</button>
      </div>
    </div>`}
    <div class="row">
      <${HistorySite} value=${site} onChange=${s => { setPages([]); setSite(s); }} />
      <select style=${{ width: 'auto' }} value=${type} onChange=${(e) => { setPages([]); setType(e.target.value); }} aria-label=${t('ui.type')}>
        <option value="">${t('ui.events.all_types')}</option>${TYPES.map(x => html`<option value=${x}>${typeText(x)}</option>`)}
      </select>
      <select style=${{ width: 'auto' }} value=${sev} onChange=${(e) => { setPages([]); setSev(e.target.value); }} aria-label=${t('ui.events.severity')}>
        <option value="">${t('ui.events.all_severities')}</option>
        ${['critical', 'warning', 'info'].map(x => html`<option value=${x}>${t('ui.sev.' + x)}</option>`)}
      </select>
      <input type="search" class="ev-search" style=${{ maxWidth: '240px' }} placeholder=${t('ui.events.search')} value=${draft} onInput=${(e) => { const v = capQ(e.target.value); if (v !== e.target.value) e.target.value = v; setDraft(v); }} aria-label=${t('ui.events.search')} />
      ${monitor && html`<span class="tag">${monitor} <a href=${href('/events/events' + (at ? '?at=' + enc(new Date(at).toISOString()) : ''))} aria-label=${t('ui.remove')}>×</a></span>`}
    </div>
    <div class="card scroll" ref=${box}><div class="bd flush">
      <${ErrorBox} error=${first.error} retry=${first.reload} />
      ${first.data ? html`<${EventRows} items=${items} mark=${mark} />` : html`<${Loading} />`}
    </div></div>
    ${last && last.next_cursor ? html`<div class="row"><button class="btn" onClick=${more}>${t('ui.more')}</button></div>` : null}
  </div>`;
}

function NotificationsTab() {
 const [site,setSite]=useState('');
  const [filter, setFilter] = useState('');
  const list = useFetch(() => get('/notifications' + qs({site,filter, limit: 100 })), [site,filter]);
  useLive(['event'], list.reload, 1500);
  return html`<div class="col" style=${{ gap: 'var(--sp-3)' }}>
    <${HistorySite} value=${site} onChange=${setSite} />
 <div class="chips">${['', 'failed', 'fallback', 'drill'].map(f => html`<button class=${'chip' + (filter === f ? ' on' : '')} onClick=${() => setFilter(f)}>${t('ui.notif.filter.' + (f || 'all'))}</button>`)}</div>
    <div class="card scroll"><div class="bd flush tbl-wrap">
      <${ErrorBox} error=${list.error} retry=${list.reload} />
      ${!list.data ? html`<${Loading} />` : !list.data.items.length ? html`<${Empty}>${t('ui.notif.none')}<//>` : html`<table class="tbl">
        <thead><tr><th></th><th>${t('ui.time')}</th><th>${t('ui.notif.kind')}</th><th>${t('ui.notif.attempts')}</th></tr></thead>
        <tbody>${list.data.items.map(d => html`<tr>
          <td style=${{ width: '18px' }}><${Dot} status=${d.ok ? 'ok' : 'critical'} /></td>
          <td class="nowrap small">${fmtTime(d.at)}${d.delayed_s > 0 ? html`<div class="sub">${t('ui.notif.delayed')}</div>` : ''}</td>
          <td class="nowrap">${d.site && html`<span class="tag">${d.site}</span>`} <span class="tag">${t('msg.kind.' + d.kind)}</span>${d.seq ? html` <span class="small muted">#${d.seq}</span>` : ''}
            ${d.fallback && html` <span class="tag warn">${t('ui.notif.fallback')}</span>`}${d.drill && html` <span class="tag">${t('ui.notif.drill')}</span>`}
            ${d.incident_id ? html`<div class="sub">${t('ui.notif.incident', { id: d.incident_id })}</div>` : ''}</td>
          <td>${(d.attempts || []).map(a => html`<div class="small">
            <span class=${a.ok ? 'ok-text' : 'err-text'}>${a.ok ? '✓' : '✗'}</span> <b>${a.channel}</b>
            <span class="muted">${msText(a.latency_ms)}${a.status ? ' · HTTP ' + a.status : ''}</span>
            ${causeText(a.cause) && html`<div>${causeText(a.cause)}</div>`}
            ${a.error && html`<div class="err-text ltr">${a.error}</div>`}
            ${a.partial && html`<div class="warn-text">${t('ui.ch.test_partial')} <span class="ltr">${a.partial}</span></div>`}
          </div>`)}</td>
        </tr>`)}</tbody>
      </table>`}
    </div></div>
  </div>`;
}

export function Events({ tab }) {
  useDocTitle(t('ui.nav.events'));
  return html`<div class="page list">
    <div class="tabs">
      <a href="#/events/events" class=${tab === 'events' ? 'on' : ''} title=${tip('ui.events.tab')}>${t('ui.events.tab')}</a>
      ${!me.groups && html`<a href="#/events/notifications" class=${tab === 'notifications' ? 'on' : ''} title=${tip('ui.notif.tab')}>${t('ui.notif.tab')}</a>`}
    </div>
    ${tab === 'notifications' && !me.groups ? html`<${NotificationsTab} />` : html`<${EventsTab} />`}
  </div>`;
}
