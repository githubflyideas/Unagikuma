// The situation in one plain sentence, and the one mark that goes with it.
// Used at the top of the Overview and of the public status page, in the
// Display type role. Colour is only ever the status's own.
import { html } from './lib.js';
import { t, tn } from './i18n.js';
import { tallyOf } from './tally.js';

// statusOf is the state the mark shows: the worst thing that is going on.
export function statusOf(tl) {
  if (tl.total === 0 || (tl.ok === 0 && tl.attention === 0)) return 'paused';
  if (tl.critical) return 'critical';
  if (tl.attention > 0) return 'degraded';
  return tl.pending > 0 ? 'pending' : 'ok';
}

// "All 37 monitors are OK", "3 problems · 1 cannot be checked · 2 paused",
// "Checking 4 monitors". The first number is the sidebar badge's.
export function headlineText(tl) {
  if (!tl.total) return t('ui.head.none');
  const parts = [];
  if (tl.problems > 0) parts.push(tn('ui.head.problems', tl.problems));
  if (tl.handled > 0) parts.push(t('ui.top.handled', { n: tl.handled }));
  if (tl.confirming > 0) parts.push(t('ui.top.confirming', { n: tl.confirming }));
  if (tl.unknown > 0) parts.push(t('ui.top.unknown', { n: tl.unknown }));
  if (!parts.length) {
    if (tl.ok > 0 && tl.pending === 0) parts.push(tn('ui.head.ok', tl.ok));
    else if (tl.pending > 0) parts.push(tn('ui.head.checking', tl.pending));
  }
  if (tl.paused > 0 || !parts.length) parts.push(t('ui.head.paused', { n: tl.paused }));
  return parts.join(' · ');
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
export function Headline({ counts, own, sub, size }) {
  const tl = tallyOf(counts, own);
  return html`<div class="headline" role="status">
    <${StatusMark} status=${statusOf(tl)} size=${size} />
    <div class="headline-text"><h2 class="display">${headlineText(tl)}</h2>${sub && html`<p class="headline-sub">${sub}</p>`}</div></div>`;
}
