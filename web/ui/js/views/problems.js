// Problems: open incidents split by whether someone is on them.
import { html, useState } from '../lib.js';
import { t, tn, tip, dur, detailText } from '../i18n.js';
import { get, post, del } from '../api.js';
import { useFetch, useLive, Loading, ErrorBox, Empty, Ago, Dot, Modal, Field, toast, toastError, reasonText, enc, href, useDocTitle, shortId } from '../ui.js';

import { Verdict } from '../verdict.js';
import { byMachine, machineReasons } from '../by-machine.js';
import { HistorySite } from './history-site.js';

// AckTrail lists every acknowledgement of an incident, oldest first: a
// second ACK adds a line instead of replacing the first one's note.
function AckTrail({ inc, tag, cls }) {
  const acks = inc.acks || [];
  if (!acks.length) return inc.ack_comment ? html`<${tag} class=${cls}>💬 ${inc.ack_comment}<//>` : null;
  return acks.map((a, i) => html`<${tag} key=${i} class=${cls}>
    ${a.action === 'unack' ? '↩' : '✓'} ${a.by} · <${Ago} at=${a.at} />${a.via === 'api' ? ' · API' : ''}${a.action === 'unack' ? ' · ' + t('ui.inc.unacked') : ''}${a.comment ? html` — 💬 ${a.comment}` : ''}
  <//>`);
}

const SILENCE = [[3600, '1h'], [4 * 3600, '4h'], [24 * 3600, '24h'], [7 * 24 * 3600, '7d']];

// act does one thing to some problems: one of them, or all of a machine's.
async function act(incs, action, body = {}) {
  if (incs.length === 1) {
    const at = `/incidents/${incs[0].id}`;
    return action === 'unack' ? del(at + '/ack') : post(`${at}/${action}`, body);
  }
  const r = await post('/incidents/bulk', { ids: incs.map(x => x.id), action, comment: '', duration_s: 0, ...body });
  const failed = Object.values(r.failed || {});
  if (failed.length) toastError({ message: detailText(failed[0]) });
}

function AckDialog({ title, incs, onClose, onDone }) {
  const [comment, setComment] = useState('');
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    setBusy(true);
    try {
      await act(incs, 'ack', { comment });
      toast(t('ui.inc.acked'));
      onDone();
    } catch (e) { toastError(e); }
    setBusy(false);
  };
  return html`<${Modal} title=${t('ui.inc.ack_title', { title })} onClose=${onClose} footer=${html`
      <button class="btn" onClick=${onClose}>${t('ui.cancel')}</button>
      <button class="btn primary" disabled=${busy} onClick=${submit}>${t('ui.inc.ack')}</button>`}>
    <div class="form">
      <p class="muted small">${t('ui.inc.ack_hint')}</p>
      <${Field} label=${t('ui.inc.comment')}><textarea rows="3" value=${comment} onInput=${(e) => setComment(e.target.value)} placeholder=${t('ui.inc.comment_ph')}></textarea><//>
    </div>
  <//>`;
}

const silencedNow = (inc) => inc.state.silenced_until && new Date(inc.state.silenced_until) > new Date();

function SilenceMenu({ incs, onDone }) {
  const silence = async (s) => {
    try {
      await act(incs, 'silence', { duration_s: s });
      toast(s ? t('ui.inc.silenced') : t('ui.inc.unsilenced'));
      onDone();
    } catch (e) { toastError(e); }
  };
  return html`<select class="btn sm" value="" onChange=${(e) => { const v = +e.target.value; e.target.value = ''; silence(v); }} aria-label=${t('ui.inc.silence')}>
    <option value="">${t('ui.inc.silence')}…</option>
    ${SILENCE.map(([s, label]) => html`<option value=${s}>${label}</option>`)}
    ${incs.some(silencedNow) && html`<option value="0">${t('ui.inc.unsilence')}</option>`}
  </select>`;
}

function statusOf(inc) {
  if (inc.state.resolved_at) return 'ok';
  return inc.state.low ? 'degraded' : 'critical';
}

// Notifications that reached someone; an incident from before this was kept counts the planned ones.
const toldCount = (st) => (st.tracked ? st.told || 0 : st.notify_count || 0);

const since = (inc) => (Date.now() - new Date(inc.state.opened_at)) / 1000;
const lasted = (inc) => (new Date(inc.state.resolved_at) - new Date(inc.state.opened_at)) / 1000;

// Buttons are what can be done about some open problems.
function Buttons({ title, incs, ask, reload }) {
  const acked = incs.every(x => x.state.acked);
  const unack = async () => {
    try { await act(incs, 'unack'); reload(); } catch (e) { toastError(e); }
  };
  return html`${acked ? html`<button class="btn sm" onClick=${unack}>${t('ui.inc.unack')}</button>`
    : html`<button class="btn sm" onClick=${() => ask({ title, incs: incs.filter(x => !x.state.acked) })}>${t('ui.inc.ack')}</button>`}
    ${' '}<${SilenceMenu} incs=${incs} onDone=${reload} />`;
}

// Machine holds what an entry about a whole machine says: how many of its
// services, which, why, for how long, and who took it on.
function machineOf({ machine, items }) {
  const open = !items[0].state.resolved_at;
  const n = items.length;
  const by = items[0].state.acked_by;
  const all = items.every(x => x.state.acked && x.state.acked_by === by);
  const notes = new Set(items.map(x => x.ack_comment || ''));
  return {
    open, status: items.some(x => statusOf(x) === 'critical') ? 'critical' : statusOf(items[0]),
    count: open ? t('ui.inc.host_open', { n, total: Math.max(n, machine.total) }) : t('ui.inc.host_past', { n }),
    why: machineReasons(items, x => reasonText(x.reason, x.detail)),
    time: open ? t('ui.inc.open_for') + ' ' + dur(Math.max(...items.map(since))) : t('ui.inc.lasted') + ' ' + dur(Math.max(...items.map(lasted))),
    told: tn('ui.inc.notified', Math.max(...items.map(x => toldCount(x.state)))),
    ackedBy: all ? by : '', note: all && notes.size === 1 ? [...notes][0] : '',
    quiet: items.every(x => x.state.acked || silencedNow(x)),
  };
}

// Services names the services of a machine; what does not fit is counted.
const NAMED = 40;
function Services({ items }) {
  return html`<div class="grp-names">${items.slice(0, NAMED).map(x => html`<a key=${x.id} class=${statusOf(x)} href=${href('/monitors/' + enc(x.monitor))} title=${reasonText(x.reason, x.detail)}>${x.title}</a>`)}
    ${items.length > NAMED && html`<span class="muted">+${items.length - NAMED}</span>`}</div>`;
}

function Tags({ inc }) {
  return html`${inc.history_only && html`<span class="tag warn">${t('ui.inc.archive')}</span>`}
    ${inc.system && html`<span class="tag">${t('ui.inc.system')}</span>`}
    ${inc.site && html`<span class="tag" title=${t('ui.inc.site_hint')}>${t('ui.inc.site', { site: inc.site })}</span>`}`;
}

const Name = ({ inc }) => (inc.monitor && !inc.system ? html`<a class="name" href=${href('/monitors/' + enc(inc.monitor))}>${inc.title}</a>` : html`<span class="name">${inc.title}</span>`);

// Twist opens and closes an entry about a machine.
const Twist = ({ on, name, toggle }) => html`<button class=${'twist' + (on ? ' on' : '')} aria-expanded=${on ? 'true' : 'false'} aria-label=${t('ui.inc.host_each') + ': ' + name} title=${t('ui.inc.host_each')} onClick=${toggle}>
  <svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true"><path d="M4 2.5 8 6l-4 3.5" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" /></svg></button>`;

// The compact list fits a side column: a severity bar, what is wrong,
// and the action, without table columns.
function Entry({ inc, ask, reload }) {
  const st = inc.state;
  const open = !st.resolved_at;
  const meta = [open ? t('ui.inc.open_for') + ' ' + dur(since(inc)) : '', tn('ui.inc.notified', toldCount(st)),
    st.acked ? t('ui.inc.acked_by', { who: st.acked_by }) : ''].filter(Boolean).join(' · ');
  return html`<div class="inc">
    <i class=${'sev ' + (inc.system ? 'sys' : statusOf(inc))}></i>
    <div class="body">
      <${Name} inc=${inc} /> <${Tags} inc=${inc} />
      <p>${reasonText(inc.reason, inc.detail)}</p>
      <${AckTrail} inc=${inc} tag="p" />
      <p class="faint">${inc.global_id && html`<span class="ltr" title=${inc.global_id}>${shortId(inc.global_id)}</span> · `}${meta}${!open && html` · <a href=${href('/incidents/' + inc.id)}>${t('ui.inc.report')}</a>`}</p>
      ${open && html`<div class="acts">
        <${Buttons} title=${inc.title} incs=${[inc]} ask=${ask} reload=${reload} />
        <a class="btn sm ghost" href=${href('/incidents/' + inc.id)}>${t('ui.inc.report')}</a>
      </div>`}
    </div>
  </div>`;
}

function MachineEntry({ e, ask, reload }) {
  const m = machineOf(e);
  return html`<div class="inc grp">
    <i class=${'sev ' + m.status}></i>
    <div class="body">
      <span class="name">${e.machine.name}</span> <span class="tag">${m.count}</span>
      <p>${m.why}</p>
      <${Services} items=${e.items} />
      <p class="faint">${[m.time, m.told, m.ackedBy ? t('ui.inc.acked_by', { who: m.ackedBy }) : ''].filter(Boolean).join(' · ')}</p>
      ${m.open && html`<div class="acts"><${Buttons} title=${e.machine.name} incs=${e.items} ask=${ask} reload=${reload} /></div>`}
    </div>
  </div>`;
}

function Row({ inc, inside, pick, ask, reload }) {
  const st = inc.state;
  const open = !st.resolved_at;
  const silenced = silencedNow(inc);
  return html`<tr class=${(open ? statusOf(inc) : '') + (inside ? ' grp-in' : '')}>
    ${pick && html`<td style=${{ width: '28px' }}><input type="checkbox" checked=${pick.has(inc)} onChange=${() => pick.toggle([inc])} aria-label=${inc.title} /></td>`}
    <td style=${{ width: '18px' }}><${Dot} status=${statusOf(inc)} pulse=${open && !st.acked && !silenced} /></td>
    <td>
      <div class="row"><${Name} inc=${inc} />
        ${inc.global_id && html`<span class="tag ltr" title=${inc.global_id}>${shortId(inc.global_id)}</span>`}
        <${Tags} inc=${inc} />
        ${st.acked && html`<span class="tag">${t('ui.inc.acked_by', { who: st.acked_by })}</span>`}
        ${silenced && html`<span class="tag">${t('ui.inc.silenced_until')} <${Ago} at=${st.silenced_until} /></span>`}
        ${st.capped && html`<span class="tag warn">${t('ui.inc.capped')}</span>`}
      </div>
      <div class="sub">${reasonText(inc.reason, inc.detail)}${inc.detail && inc.reason && inc.reason !== 'ok' && reasonText(inc.reason, inc.detail) !== detailText(inc.detail) ? html` · <span>${detailText(inc.detail)}</span>` : ''}</div>
      <${AckTrail} inc=${inc} tag="div" cls="sub" />
    </td>
    <td class="nowrap small muted hide-sm inc-meta">
      ${open ? html`${t('ui.inc.open_for')} ${dur(since(inc))}` : html`${t('ui.inc.lasted')} ${dur(lasted(inc))}`}
      ${' · '}${tn('ui.inc.notified', toldCount(st))}
      ${' · '}<a href=${href('/incidents/' + inc.id)}>${t('ui.inc.report')}</a>
    </td>
    <td class="right nowrap">${open && html`<${Buttons} title=${inc.title} incs=${[inc]} ask=${ask} reload=${reload} />`}</td>
  </tr>`;
}

function MachineRow({ e, on, toggle, pick, ask, reload }) {
  const m = machineOf(e), name = e.machine.name;
  const chosen = pick ? e.items.filter(pick.has).length : 0;
  return html`<tr class=${'grp ' + (m.open ? m.status : '')}>
    ${pick && html`<td style=${{ width: '28px' }}><input type="checkbox" checked=${chosen === e.items.length} indeterminate=${chosen > 0 && chosen < e.items.length} onChange=${() => pick.toggle(e.items)} aria-label=${name} /></td>`}
    <td style=${{ width: '18px' }}><${Dot} status=${m.status} pulse=${m.open && !m.quiet} /></td>
    <td>
      <div class="row"><${Twist} on=${on} name=${name} toggle=${toggle} /><span class="name">${name}</span>
        <span class="tag">${m.count}</span>
        ${e.items[0].site && html`<${Tags} inc=${{ site: e.items[0].site }} />`}
        ${m.ackedBy && html`<span class="tag">${t('ui.inc.acked_by', { who: m.ackedBy })}</span>`}
      </div>
      <div class="sub">${m.why}${m.note && html` · 💬 ${m.note}`}</div>
      <${Services} items=${e.items} />
    </td>
    <td class="nowrap small muted hide-sm inc-meta">${m.time}${' · '}${m.told}</td>
    <td class="right nowrap">${m.open && html`<${Buttons} title=${name} incs=${e.items} ask=${ask} reload=${reload} />`}</td>
  </tr>`;
}

// IncidentList lists problems. With machines (see by-machine.js) the
// services of one machine are one entry, which opens to the single ones.
export function IncidentList({ items, machines, reload, compact, selectable, selected, setSelected, empty }) {
  const [asking, ask] = useState(null);
  const [opened, setOpened] = useState(new Set());
  if (!items.length) {
    if (empty) return html`<${Empty}>${empty}<//>`;
    return html`<${Empty} title=${t('ui.inc.none')}>${t('ui.inc.none_hint')}<//>`;
  }
  const entries = byMachine(items, machines);
  const dialog = asking && html`<${AckDialog} ...${asking} onClose=${() => ask(null)} onDone=${() => { ask(null); reload(); }} />`;
  if (compact) {
    return html`<div>${entries.map(e => (e.inc ? html`<${Entry} key=${e.inc.id} inc=${e.inc} ask=${ask} reload=${reload} />`
      : html`<${MachineEntry} key=${e.machine.id + e.items[0].id} e=${e} ask=${ask} reload=${reload} />`))}${dialog}</div>`;
  }
  const pick = selectable && {
    has: (inc) => selected.has(inc.id),
    toggle: (incs) => { // all of them, or none when all are chosen
      const s = new Set(selected), off = incs.every(x => s.has(x.id));
      for (const x of incs) { if (off) s.delete(x.id); else s.add(x.id); }
      setSelected(s);
    },
  };
  const row = (inc, inside) => html`<${Row} key=${inc.id} inc=${inc} inside=${inside} pick=${pick} ask=${ask} reload=${reload} />`;
  return html`<div class="tbl-wrap"><table class="tbl">
    <tbody>${entries.map(e => {
      if (e.inc) return row(e.inc);
      // The past is told apart by when it was: one machine can be there twice.
      const id = e.machine.id + (e.items[0].state.resolved_at ? '|' + e.items[e.items.length - 1].id : '');
      const on = opened.has(id);
      const toggle = () => { const s = new Set(opened); if (on) s.delete(id); else s.add(id); setOpened(s); };
      return [html`<${MachineRow} key=${id} e=${e} on=${on} toggle=${toggle} pick=${pick} ask=${ask} reload=${reload} />`, ...(on ? e.items.map(x => row(x, true)) : [])];
    })}</tbody>
  </table>${dialog}</div>`;
}

// setupIssues lists what keeps alerts from reaching anyone: no channel,
// a default policy without channels, recipients missing from the contact
// directory, broken check scripts. They are problems too, so the Problems
// page lists them and its menu entry gets a red dot.
export function setupIssues(ov) {
  if (!ov) return [];
  const out = [];
  const nch = (ov.channels || []).length;
  if (!nch) out.push({ key: 'ui.cfgissue.no_channel', link: '#/alerts/channels', act: 'ui.cfgissue.add_channel' });
  else if (!ov.alerting_configured) out.push({ key: 'ui.cfgissue.no_policy', link: '#/alerts/channels', act: 'ui.cfgissue.fix' });
  if (ov.contact_issues) out.push({ key: 'ui.cfgissue.contacts', n: ov.contact_issues, link: '#/alerts/contacts', act: 'ui.cfgissue.fix' });
  if (ov.script_problems) out.push({ key: 'ui.cfgissue.scripts', n: ov.script_problems, link: '#/settings/scripts', act: 'ui.cfgissue.fix' });
  return out;
}

function SetupIssues({ ov }) {
  const list = setupIssues(ov);
  if (!list.length) return null;
  return html`<div class="card setup-issues"><div class="hd"><h3><span class="rdot"></span> ${t('ui.cfgissue.title')}</h3></div>
    <div class="bd flush">${list.map(x => html`<div class="row setup-issue">
      <span class="spacer">${x.n ? tn(x.key, x.n) : t(x.key)}</span>
      <a class="btn sm primary" href=${x.link}>${t(x.act)}</a>
    </div>`)}</div></div>`;
}

const TABS = [['unhandled', 'ui.inc.tab.unhandled'], ['handled', 'ui.inc.tab.handled'], ['resolved', 'ui.inc.tab.resolved'], ['all', 'ui.inc.tab.all']];

const ProblemTabs = ({ tab }) => html`<div class="tabs">${TABS.map(([k, label]) => html`<a href=${'#/problems/' + k} class=${tab === k ? 'on' : ''} title=${tip(label)}>${t(label)}</a>`)}</div>`;


export function Problems({ tab }) {
  useDocTitle(t('ui.nav.problems'));
  const [selected, setSelected] = useState(new Set());
 const [site,setSite]=useState('');
  const list = useFetch(() => get('/incidents?state=' + tab + '&limit=200&site='+encodeURIComponent(site)), [tab,site]);
  useLive(['incident', 'state'], list.reload, 800);
  const ov = useFetch(() => get('/overview'), []);
  useLive(['incident', 'state', 'serial', 'directory'], ov.reload, 800);
  // Failing but not yet confirmed: no incident to list yet, and the
  // empty list must not say everything is fine.
  const confirming = ov.data && ov.data.confirming > 0;
  const empty = confirming && tab === 'unhandled'
    ? html`<b>${t('ui.top.confirming', { n: ov.data.confirming })}</b>${t('ui.inc.confirming_hint')}` : null;
  const bulk = async (action) => {
    try {
      const r = await post('/incidents/bulk', { ids: [...selected], action, duration_s: 3600 });
      toast(tn('ui.inc.bulk_done', r.done));
      if (Object.keys(r.failed || {}).length) toastError({ message: detailText(Object.values(r.failed)[0]) });
      setSelected(new Set());
      list.reload();
    } catch (e) { toastError(e); }
  };
  const selectable = tab === 'unhandled' || tab === 'handled';
  return html`<div class="page list">
    ${(tab==='all'||tab==='resolved') && html`<${HistorySite} value=${site} onChange=${s=>{setSite(s);setSelected(new Set());}} />`}
    <${ProblemTabs} tab=${tab} />
    <${Verdict} ov=${ov.data} />
    ${(tab === 'unhandled' || tab === 'all') && html`<${SetupIssues} ov=${ov.data} />`}
    ${selectable && selected.size > 0 && html`<div class="row card" style=${{ padding: 'var(--sp-2) var(--sp-3)' }}>
      <span>${tn('ui.inc.selected', selected.size)}</span><div class="spacer"></div>
      <button class="btn sm primary" onClick=${() => bulk('ack')}>${t('ui.inc.ack')}</button>
      <button class="btn sm" onClick=${() => bulk('silence')}>${t('ui.inc.silence')} 1h</button>
    </div>`}
    <div class="card scroll"><div class="bd flush">
      <${ErrorBox} error=${list.error} retry=${list.reload} />
      ${list.data ? html`<${IncidentList} items=${list.data.items} machines=${list.data.machines} reload=${list.reload} selectable=${selectable} selected=${selected} setSelected=${setSelected} empty=${empty} />` : html`<${Loading} />`}
    </div></div>
  </div>`;
}
