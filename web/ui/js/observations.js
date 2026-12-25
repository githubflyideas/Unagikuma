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
// Site names are plain status everywhere, in the list row and in the
// detail table: no link to a node's own sign-in page.
const siteChip = (r) => html`<span class="obs-site" title=${siteTip(r)}>${siteLabel(r)}</span>`;
// One site and its mark, each in its own solid pill.
const sitePill = (r) => html`<span class="obs-chip">${siteChip(r)} <b class=${clsOf(r)}>${markOf(r)}</b></span>`;
const clsOf = (r) => r.stale ? 'muted' : r.status === 'up' ? 'ok-text' : r.status === 'down' ? 'err-text' : r.status === 'paused' ? 'paused-text' : 'muted';
// sitesDisagree reports whether one site sees a monitor up and another down.
export function sitesDisagree(snapshot) {
 const marks = new Set((snapshot?.rows || []).map(markOf));
 return marks.has('✓') && marks.has('✗');
}
export function ObservationMarks({ snapshot }) {
 const rows = snapshot?.rows || [];
 if (rows.length > MARKS_MAX) {
   const bad = rows.filter(r => markOf(r) !== '✓');
   if (bad.length > 0 && bad.length <= NAMED_MAX) {
     const okN = rows.length - bad.length;
     return html`<span class="tag obs nowrap" title=${observationSummary(snapshot)}>${bad.map((r, i) =>
       html`${sitePill(r)}`)}${okN > 0 && html`<span class="obs-chip"><b class="ok-text">✓</b>${okN}</span>`}</span>`;
   }
   const n = (m) => rows.filter(r => markOf(r) === m).length;
   return html`<span class="tag obs nowrap" title=${observationSummary(snapshot)}>${['✓', '✗', '⏸', '⊘'].filter(m => n(m)).map((m, i) =>
     html`<span class="obs-chip"><b class=${m === '✓' ? 'ok-text' : m === '✗' ? 'err-text' : m === '⏸' ? 'paused-text' : 'muted'}>${m}</b>${n(m)}</span>`)}</span>`;
 }
 return html`<span class="tag obs nowrap" title=${observationSummary(snapshot)}>${rows.map((r, i) =>
   html`${sitePill(r)}`)}</span>`;
}
export function ObservationCell({ value: r }) {
 if (!r) return html`<span class="muted">?</span>`;
 const status = r.stale ? 'unknown' : r.status === 'up' ? 'ok' : r.status === 'down' ? 'critical' : r.status === 'paused' ? 'paused' : 'unknown';
 return html`<span class="nowrap" title=${(r.epoch || '') + ':' + (r.seq || 0)}><${Dot} status=${status} /> ${t('status.' + status)} ${r.stale && html`<span class="tag weak">${t('ui.obs.stale')}</span>`}</span>`;
}
export function ObservationTable({ snapshot }) {
 if (!snapshot?.rows?.length) return null;
 return html`<${Card} title=${t('ui.mon.votes')}><p class="small muted">${t('ui.node.intro')}</p><p class="obs-summary" title=${observationSummary(snapshot)}><${ObservationMarks} snapshot=${snapshot} /></p>
 <table class="tbl"><tbody>${snapshot.rows.map(r => html`<tr>
 <td class="ltr" style=${{ wordBreak: 'break-all' }}>${siteChip(r)}${r.title && r.title !== r.node_id ? html` <span class="muted small">${r.node_id}</span>` : ''}</td><td><${ObservationCell} value=${r} /></td>
 <td class="small">${r.checked_at && !r.checked_at.startsWith('0001-') ? fmtTime(r.checked_at) : '—'}</td>
 <td class="right">${r.status === 'up' ? msText(r.latency_ms) : reasonText(r.error || '')}</td>
 </tr>`)}</tbody></table><//>`;
}
