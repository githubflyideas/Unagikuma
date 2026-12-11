// The situation in one plain sentence, and the one mark that goes with it.
// Used at the top of the Overview and of the public status page, in the
// Display type role. Colour is only ever the status's own.
import { html } from './lib.js';
import { t, tn } from './i18n.js';

// tally reduces a list of statuses (or the overview's counts) to the four
// numbers the sentence needs.
export function tallyOf(counts) {
  const c = counts || {};
  const ok = c.ok || 0;
  const bad = (c.critical || 0) + (c.degraded || 0) + (c.unknown || 0);
  const paused = (c.paused || 0) + (c.maintenance || 0);
  const total = c.total != null ? c.total : ok + bad + paused + (c.pending || 0);
  return { ok, bad, paused, total, pending: Math.max(0, total - ok - bad - paused) };
}

// statusOf is the state the mark shows: the worst thing that is going on.
export function statusOf(tl, counts) {
  const c = counts || {};
  if (tl.total === 0 || (tl.ok === 0 && tl.bad === 0)) return 'paused';
  if (c.critical) return 'critical';
  if (tl.bad > 0) return 'degraded';
  return tl.pending > 0 ? 'pending' : 'ok';
}

// "All 37 monitors are OK", "3 problems · 2 paused", "Checking 4 monitors".
export function headlineText(tl) {
  if (!tl.total) return t('ui.head.none');
  let main;
  if (tl.bad > 0) main = tn('ui.head.problems', tl.bad);
  else if (tl.ok > 0 && tl.pending === 0) main = tn('ui.head.ok', tl.ok);
  else if (tl.pending > 0) main = tn('ui.head.checking', tl.pending);
  else return t('ui.head.paused', { n: tl.paused });
  return tl.paused > 0 ? main + ' · ' + t('ui.head.paused', { n: tl.paused }) : main;
}

const GLYPH = {
  ok: 'M7 12.5l3.2 3.2L17 8.8',
  degraded: 'M12 7v6.2M12 16.4v.2',
  critical: 'M8.4 8.4l7.2 7.2M15.6 8.4l-7.2 7.2',
  paused: 'M8 12h8',
  pending: 'M8 12h8',
};
// StatusMark: one bold SVG mark per state (a disc with a knocked-out
// glyph), drawn in the status colour and nothing else.
export function StatusMark({ status = 'ok', size = 48 }) {
  const g = GLYPH[status] || GLYPH.paused;
  return html`<svg class=${'mark ' + (status === 'pending' ? 'paused' : status)} viewBox="0 0 24 24" width=${size} height=${size} aria-hidden="true" focusable="false">
    <circle cx="12" cy="12" r="11" fill="currentColor" />
    <path d=${g} fill="none" stroke="var(--panel)" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round" /></svg>`;
}

// Headline: the mark, the sentence (Display role) and an optional line
// under it.
export function Headline({ counts, sub, size }) {
  const tl = tallyOf(counts);
  return html`<div class="headline" role="status">
    <${StatusMark} status=${statusOf(tl, counts)} size=${size} />
    <div class="headline-text"><h2 class="display">${headlineText(tl)}</h2>${sub && html`<p class="headline-sub">${sub}</p>`}</div></div>`;
}
