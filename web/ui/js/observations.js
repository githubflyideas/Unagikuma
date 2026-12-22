// Source-owned observations never decide another site's alert state.
import { html } from './lib.js';
import { t, fmtTime } from './i18n.js';
import { Card, Dot, msText, reasonText } from './ui.js';
export function observationSummary(snapshot) {
 const rows = snapshot?.rows || [];
 return rows.map(r => siteLabel(r) + ' ' + markOf(r)).join(', ');
}
// ObservationMarks is the compact form for a list row: each site with
// ✓ (normal), ✗ (failing) or ⊘ (no recent word), coloured.
// A long site name is cut short (the full one is in the tooltip). The
// console is laid out for up to five sites: every one of them is shown with
// its mark. With more than MARKS_MAX sites the row names the sites that fail
// or are silent (up to NAMED_MAX of them: which sites see a failure is what
// a row is read for) and counts the rest; with more of those it counts what
// each mark has.
const MARKS_MAX = 5;
// siteLabel names a site by its title (Munich), as the overview does, and
// by its node id when it has none.
const siteLabel = (r) => r.title || r.node_id;
const siteTip = (r) => r.title && r.title !== r.node_id ? r.title + ' (' + r.node_id + ')' : r.node_id;
const NAMED_MAX = 3;
const markOf = (r) => r.stale ? '⊘' : r.status === 'up' ? '✓' : r.status === 'down' ? '✗' : r.status === 'paused' ? '⏸' : '?';
// List-row chips are plain status: no click target of their own, the
// row opens the monitor detail. Only the detail table links a site
// name to that node's own sign-in page in a new tab.
const siteChip = (r) => html`<span class="obs-site" title=${siteTip(r)}>${siteLabel(r)}</span>`;
const siteName = (r) => r.url
  ? html`<a class="obs-site" href=${r.url} target="_blank" rel="noopener noreferrer" title=${siteTip(r)} onClick=${(e) => e.stopPropagation()}>${siteLabel(r)} <span aria-hidden="true">↗</span></a>`
  : siteChip(r);
const clsOf = (r) => r.stale ? 'muted' : r.status === 'up' ? 'ok-text' : r.status === 'down' ? 'err-text' : 'muted';
export function ObservationMarks({ snapshot }) {
 const rows = snapshot?.rows || [];
 if (rows.length > MARKS_MAX) {
   const bad = rows.filter(r => markOf(r) !== '✓');
   if (bad.length > 0 && bad.length <= NAMED_MAX) {
     const okN = rows.length - bad.length;
     return html`<span class="tag obs nowrap" title=${observationSummary(snapshot)}>${bad.map((r, i) =>
       html`${i > 0 ? ' ' : ''}${siteChip(r)} <b class=${clsOf(r)}>${markOf(r)}</b>`)}${okN > 0 && html` <b class="ok-text">✓</b>${okN}`}</span>`;
   }
   const n = (m) => rows.filter(r => markOf(r) === m).length;
   return html`<span class="tag obs nowrap" title=${observationSummary(snapshot)}>${['✓', '✗', '⏸', '⊘'].filter(m => n(m)).map((m, i) =>
     html`${i > 0 ? ' ' : ''}<b class=${m === '✓' ? 'ok-text' : m === '✗' ? 'err-text' : 'muted'}>${m}</b>${n(m)}`)}</span>`;
 }
 return html`<span class="tag obs nowrap" title=${observationSummary(snapshot)}>${rows.map((r, i) =>
   html`${i > 0 ? ' ' : ''}${siteChip(r)} <b class=${clsOf(r)}>${markOf(r)}</b>`)}</span>`;
}
export function ObservationCell({ value: r }) {
 if (!r) return html`<span class="muted">?</span>`;
 const status = r.stale ? 'unknown' : r.status === 'up' ? 'ok' : r.status === 'down' ? 'critical' : r.status === 'paused' ? 'paused' : 'unknown';
 return html`<span class="nowrap" title=${(r.epoch || '') + ':' + (r.seq || 0)}><${Dot} status=${status} /> ${t('status.' + status)} ${r.stale && html`<span class="tag weak">${t('ui.obs.stale')}</span>`}</span>`;
}
export function ObservationTable({ snapshot }) {
 if (!snapshot?.rows?.length) return null;
 return html`<${Card} title=${t('ui.mon.votes')}><p class="small muted">${t('ui.node.intro')}</p><p class="mono">${observationSummary(snapshot)}</p>
 <table class="tbl"><tbody>${snapshot.rows.map(r => html`<tr>
 <td class="ltr" style=${{ wordBreak: 'break-all' }}>${siteName(r)}${r.title && r.title !== r.node_id ? html` <span class="muted small">${r.node_id}</span>` : ''}</td><td><${ObservationCell} value=${r} /></td>
 <td class="small">${r.checked_at && !r.checked_at.startsWith('0001-') ? fmtTime(r.checked_at) : '—'}</td>
 <td class="right">${r.status === 'up' ? msText(r.latency_ms) : reasonText(r.error || '')}</td>
 </tr>`)}</tbody></table><//>`;
}
