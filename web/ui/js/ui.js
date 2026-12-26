// Shared components and hooks.
import { html, useState, useEffect, useRef, useCallback, useLayoutEffect } from './lib.js';
import { t, has, ago, fmtTime, fmtNum, detailText } from './i18n.js';
import { onLive, onConnection } from './live.js';
import { post } from './api.js';

// The product's name, in titles and headers: the installation's own when
// it has one (see styles.js).
export let PRODUCT = 'Unagikuma';
export function setProduct(name) { if (name) PRODUCT = name; }

// ---- routing (hash based, so the server needs no fallback routes) ----

export function parseHash() {
  const raw = location.hash.replace(/^#/, '') || '/';
  const [path, query] = raw.split('?');
  return { path, parts: path.split('/').filter(Boolean).map(decodeURIComponent), query: new URLSearchParams(query || '') };
}

export function useRoute() {
  const [r, setR] = useState(parseHash());
  const drawn = location.hash;
  useEffect(() => {
    const f = () => setR(parseHash());
    addEventListener('hashchange', f);
    // Effects run after the first page is drawn: a page chosen in between
    // told nobody, and the address said one page while another was shown.
    if (location.hash !== drawn) f();
    return () => removeEventListener('hashchange', f);
  }, []);
  return r;
}

export function go(path) { location.hash = '#' + path; }
// replaceRoute changes the address without a new history entry and tells
// every view, as a navigation would.
export function replaceRoute(path) {
  history.replaceState(null, '', '#' + path);
  dispatchEvent(new HashChangeEvent('hashchange'));
}
// monitorsPath is the monitor list for a query and an order.
export function monitorsPath(q, sort) {
  const p = new URLSearchParams();
  if (q) p.set('q', q);
  if (sort && sort !== 'status') p.set('sort', sort);
  const s = p.toString();
  return '/monitors' + (s ? '?' + s : '');
}
export const MON_SORTS = ['status', 'name', 'last_change', 'latency', 'uptime'];
export function href(path) { return '#' + path; }
// capChars keeps a text box to n characters as the server counts them:
// code points, so an emoji is one (maxlength would count it as two and
// stop the box early). It returns the text kept.
export function capChars(e, n) {
  const v = e.target.value;
  const cs = [...v];
  if (cs.length <= n) return v;
  e.target.value = cs.slice(0, n).join('');
  return e.target.value;
}
export const enc = encodeURIComponent;

// ---- data ----

// useFetch loads a value; reload() refetches without blanking the view.
export function useFetch(fn, deps) {
  const [state, setState] = useState({ data: null, error: null, loading: true });
  const seq = useRef(0);
  const load = useCallback(() => {
    const my = ++seq.current;
    setState(s => ({ ...s, loading: true }));
    return Promise.resolve().then(fn).then(
      data => { if (my === seq.current) setState({ data, error: null, loading: false }); },
      error => { if (my === seq.current) setState(s => ({ data: s.data, error, loading: false })); });
  }, deps);
  useEffect(() => { load(); }, [load]);
  return { ...state, reload: load, setData: (d) => setState(s => ({ ...s, data: typeof d === 'function' ? d(s.data) : d })) };
}

// useLive calls f on the given live event types, at most once per delay:
// the first event of a burst starts the wait and later ones join it. A
// wait that restarted on every event would never end while events keep
// coming (critical monitors report every round), and the page would stop
// updating on exactly the busy installations that need it.
export function useLive(types, f, delay = 400) {
  const ref = useRef(f);
  ref.current = f;
  useEffect(() => {
    let timer = null;
    const fire = () => {
      if (timer) return;
      timer = setTimeout(() => { timer = null; ref.current(); }, delay);
    };
    const offs = [...types, 'reset'].map(tp => onLive(tp, fire));
    // Without the live stream the view refreshes on its own.
    let poll = null;
    offs.push(onConnection((up) => {
      clearInterval(poll);
      poll = up ? null : setInterval(fire, 15000);
    }));
    return () => { clearTimeout(timer); clearInterval(poll); offs.forEach(o => o()); };
  }, [types.join(','), delay]);
}

export function useInterval(f, ms) {
  const ref = useRef(f);
  ref.current = f;
  useEffect(() => {
    const id = setInterval(() => ref.current(), ms);
    return () => clearInterval(id);
  }, [ms]);
}

// useTick re-renders periodically (relative times).
export function useTick(ms = 15000) {
  const [, set] = useState(0);
  useInterval(() => set(x => x + 1), ms);
}

// ---- toasts ----

let toastSet = null;
// causeText is why a delivery failed and what to do about it, for a cause
// the server named.
export function causeText(cause) {
  const key = 'ui.ch.cause.' + cause;
  return cause && has(key) ? t(key) : '';
}

export function toast(msg, kind) {
  if (toastSet) {
    const id = Math.random();
    toastSet(ts => [...ts, { id, msg, kind }]);
    setTimeout(() => toastSet(ts => ts.filter(x => x.id !== id)), kind === 'error' ? 7000 : 3500);
  }
}
export function toastError(e) { toast(errText(e), 'error'); }

// checkNow runs a monitor's check and says what came out, at once: the
// state and why, not that something was queued. A check that outlasts the
// wait says it is still running.
export async function checkNow(name, title) {
  const r = await post('/monitors/' + encodeURIComponent(name) + '/check');
  if (!r || !r.done) { toast(t('ui.mon.check_running', { name: title || name })); return r; }
  const why = r.status !== 'ok' && r.reason ? ' — ' + reasonText(r.reason, r.detail) : (r.detail ? ' — ' + r.detail : '');
  toast(t('ui.mon.check_done', { name: title || name, status: t('status.' + r.status) }) + why, r.status === 'critical' || r.status === 'unknown' ? 'error' : undefined);
  return r;
}

// addQuick adds a monitor read from a quick-add line. A password in a pasted
// connection address is stored encrypted, as from the monitor form.
export const addQuick = (r, message) => post('/monitors', { record: { name: r.name, type: r.type, target: r.target, opts: r.opts }, message, encrypt_credentials: true });
// quickText is that record as shown on the screen, without the password.
export const quickText = (r) => r.text.replace(/ (password|basic)=("(?:[^"\\]|\\.)*"|\S+)/g, ' $1=•••');

export function Toasts() {
  const [items, set] = useState([]);
  toastSet = set;
  return html`<div class="toasts" role="status">${items.map(i => html`<div key=${i.id} class=${'toast ' + (i.kind || '')}>${i.msg}</div>`)}</div>`;
}

export function errText(e) {
  if (!e) return '';
  if (e.code && e.code !== 'internal') {
    const k = 'ui.err.' + e.code;
    const tr = t(k);
    if (tr !== k && !e.message) return tr;
    if (e.code === 'invalid' || e.code === 'conflict' || e.code === 'not_found') return detailText(e.message);
    if (tr !== k) return tr;
  }
  if (e.status === 0) return t('ui.err.network');
  return detailText(e.message) || String(e);
}

// ---- small components ----

export function Pill({ status, soft }) {
  const s = status || 'pending';
  return html`<span class=${'pill ' + s + (soft ? ' soft' : '')}>${t('status.' + s)}</span>`;
}

// Glyph is a small line drawing beside or instead of a button's text, in
// the hand of the menu's icons.
const GLYPHS = {
  edit: 'M4 16h2.6l8.2-8.2-2.6-2.6L4 13.4zM11 6.4 13.6 9',
  plus: 'M10 4.5v11M4.5 10h11',
  trash: 'M4.5 6h11M8 6V4.2h4V6M6 6l.6 9.8h6.8L14 6M8.7 8.8v4.2M11.3 8.8v4.2',
  play: 'M7 4.8v10.4l8-5.2z',
  pause: 'M7.5 5v10M12.5 5v10',
  refresh: 'M15.5 8A6 6 0 1 0 16 10.8M16 4.5V8h-3.5',
  back: 'M11.5 5 6.5 10l5 5',
};
export function Glyph({ name }) {
  return html`<svg class="glyph" viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d=${GLYPHS[name]} /></svg>`;
}

export function Dot({ status, pulse }) {
  return html`<i class=${'dot ' + (status || 'pending') + (pulse ? ' pulse' : '')}></i>`;
}

export function Beats({ cells, big }) {
  if (!cells) return html`<div class=${'beats' + (big ? ' big' : '')}></div>`;
  return html`<div class=${'beats' + (big ? ' big' : '')}>${cells.map(c => {
    const st = c.s || '';
    const cls = st === 'ok' && c.fail > 0 ? 'partial' : st;
    const tip = c.n ? `${fmtTime(c.t)} · ${t('status.' + (st || 'unknown'))}${c.fail ? ' · ' + t('ui.beats.failed', { n: c.fail, total: c.n }) : ''}` : `${fmtTime(c.t)} · ${t('ui.beats.nodata')}`;
    return html`<i class=${cls} title=${tip}></i>`;
  })}</div>`;
}

export function Ago({ at, title }) {
  useTick();
  if (!at) return html`<span class="faint">–</span>`;
  return html`<span title=${title || fmtTime(at)}>${ago(at)}</span>`;
}

export function Loading() { return html`<div class="empty"><span class="spin"></span></div>`; }

export function Empty({ title, children }) {
  return html`<div class="empty">${title && html`<b>${title}</b>`}${children}</div>`;
}

export function ErrorBox({ error, retry }) {
  if (!error) return null;
  return html`<div class="banner error"><div class="spacer">${errText(error)}</div>${retry && html`<button class="btn sm" onClick=${retry}>${t('ui.retry')}</button>`}</div>`;
}

export function Card({ title, actions, children, flush, class: cls }) {
  return html`<section class=${'card ' + (cls || '')}>
    ${(title || actions) && html`<div class="hd"><h2>${title}</h2><div class="spacer"></div>${actions}</div>`}
    <div class=${'bd' + (flush ? ' flush' : '')}>${children}</div>
  </section>`;
}

// ---- dialogs: the keyboard goes in, stays in, and comes back ----

const FOCUSABLE = 'a[href],button:not([disabled]),input:not([disabled]):not([type=hidden]),select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])';
const dialogs = []; // the open windows, the last one on top

function focusables(box) {
  return [...box.querySelectorAll(FOCUSABLE)].filter((e) => e.getClientRects().length > 0);
}

// useDialogFocus makes a window of its container: the keyboard moves into
// it when it opens (to its first field, else its first control, else the
// window itself), Tab and Shift+Tab go round inside it, and the keyboard
// returns to what had it before when it closes. With a window over a
// window only the top one holds the keyboard.
export function useDialogFocus(ref, { first } = {}) {
  // What had the keyboard when the window was first drawn, before anything
  // in it takes it.
  const was = useRef(undefined);
  if (was.current === undefined) was.current = document.activeElement;
  // Layout time: the keyboard is in the window when it is first drawn, not
  // a frame later (a busy or hidden page can hold that frame back).
  useLayoutEffect(() => {
    const box = ref.current;
    if (!box) return undefined;
    const opener = was.current;
    dialogs.push(box);
    if (!box.hasAttribute('tabindex')) box.setAttribute('tabindex', '-1');
    if (!box.contains(document.activeElement)) {
      const into = (first && box.querySelector(first)) || focusables(box.querySelector('.bd') || box)[0] || focusables(box)[0] || box;
      into.focus({ preventScroll: true });
    }
    const top = () => dialogs[dialogs.length - 1] === box;
    const key = (e) => {
      if (e.key !== 'Tab' || !top()) return;
      const list = focusables(box);
      if (!list.length) { e.preventDefault(); box.focus(); return; }
      const a = document.activeElement;
      const at = list.indexOf(a);
      if (!box.contains(a) || (e.shiftKey && (at <= 0)) || (!e.shiftKey && at === list.length - 1)) {
        e.preventDefault();
        (e.shiftKey ? list[list.length - 1] : list[0]).focus();
      }
    };
    const stray = (e) => {
      if (!top() || box.contains(e.target)) return;
      const list = focusables(box);
      (list[0] || box).focus();
    };
    document.addEventListener('keydown', key, true);
    document.addEventListener('focusin', stray);
    return () => {
      document.removeEventListener('keydown', key, true);
      document.removeEventListener('focusin', stray);
      const i = dialogs.lastIndexOf(box);
      if (i >= 0) dialogs.splice(i, 1);
      const a = document.activeElement;
      if (opener && opener !== document.body && document.contains(opener) && (!a || a === document.body || box.contains(a) || !document.contains(a))) {
        try { opener.focus({ preventScroll: true }); } catch { /* it cannot take the keyboard now */ }
      }
    };
  }, []);
}

// onlyTop reports whether box is the window on top (a key such as Escape
// closes that one, not the ones under it).
export function isTopDialog(box) { return !box || dialogs[dialogs.length - 1] === box; }

let modalSeq = 0;
export function Modal({ title, onClose, children, footer, wide }) {
  const box = useRef(null);
  const id = useRef('');
  if (!id.current) id.current = 'mdl-' + (++modalSeq);
  useDialogFocus(box);
  useEffect(() => {
    const f = (e) => { if (e.key === 'Escape' && isTopDialog(box.current)) onClose(); };
    addEventListener('keydown', f);
    return () => removeEventListener('keydown', f);
  }, [onClose]);
  // The dialog sits over the page content, not over the menu beside it.
  const main = document.querySelector('.main');
  const r = main && main.getBoundingClientRect();
  // Measured in window pixels; the page may be zoomed, so convert back.
  const z = parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--zoom')) || 1;
  const pad = r && r.width < innerWidth / z - 100 ? { paddingLeft: r.left + 16 + 'px', paddingRight: Math.max(16, innerWidth / z - r.right + 16) + 'px' } : null;
  return html`<div class="modal-bg" style=${pad} onMouseDown=${(e) => { if (e.target === e.currentTarget) onClose(); }}>
    <div ref=${box} class=${'modal' + (wide ? ' wide' : '')} role="dialog" aria-modal="true" aria-labelledby=${id.current}>
      <div class="hd"><h2 id=${id.current}>${title}</h2><div class="spacer"></div><button class="btn ghost sm" onClick=${onClose} aria-label=${t('ui.close')}>✕</button></div>
      <div class="bd">${children}</div>
      ${footer && html`<div class="ft">${footer}</div>`}
    </div>
  </div>`;
}

// Toggle is an on/off switch for how a page shows something.
export function Toggle({ on, onChange, title, children }) {
  return html`<button type="button" class=${'tgl' + (on ? ' on' : '')} role="switch" aria-checked=${on ? 'true' : 'false'} title=${title || ''} onClick=${() => onChange(!on)}><i aria-hidden="true"></i>${children}</button>`;
}

// confirmDialog shows a modal and resolves true/false.
let confirmSet = null;
export function confirmDialog(message, { danger, ok } = {}) {
  return new Promise(resolve => confirmSet && confirmSet({ message, danger, ok, resolve }));
}
export function ConfirmHost() {
  const [c, set] = useState(null);
  confirmSet = set;
  if (!c) return null;
  const done = (v) => { set(null); c.resolve(v); };
  return html`<${Modal} title=${t('ui.confirm')} onClose=${() => done(false)} footer=${html`
      <button class="btn" onClick=${() => done(false)}>${t('ui.cancel')}</button>
      <button class=${'btn ' + (c.danger ? 'danger solid' : 'primary')} onClick=${() => done(true)}>${c.ok || t('ui.ok')}</button>`}>
    <p>${c.message}</p>
  <//>`;
}

let fieldSeq = 0;

// Field labels the first control inside it, so screen readers announce the
// label and a click on it focuses the control.
export function Field({ label, hint, children, error, opt }) {
  const box = useRef(null);
  const id = useRef('');
  if (!id.current) id.current = 'fld-' + (++fieldSeq);
  useLayoutEffect(() => {
    const el = box.current?.querySelector('input:not([type=hidden]), select, textarea');
    const lb = box.current?.querySelector(':scope > label');
    if (!el || !lb) return;
    if (!el.id) el.id = id.current;
    lb.htmlFor = el.id;
    // A field the form cannot be sent without gets an asterisk, drawn by
    // the style sheet, unless its label already carries one.
    lb.classList.toggle('req', el.required && !/\*\s*$/.test(lb.textContent));
  });
  return html`<div class=${'field' + (error ? ' bad' : '')} ref=${box} data-opt=${opt}>${label && html`<label>${label}</label>`}${children}${error ? html`<div class="hint err-text">${error}</div>` : hint && html`<div class="hint">${hint}</div>`}</div>`;
}

export function Seg({ value, options, onChange, label }) {
  return html`<div class="seg" role="tablist" aria-label=${label}>${options.map((opt) => {
    const [v, text, title] = opt;
    return html`<button type="button" role="tab" aria-selected=${v === value} class=${v === value ? 'on' : ''} title=${title || text} onClick=${() => onChange(v)}>${text}</button>`;
  })}</div>`;
}

export function Copy({ text, label }) {
  const [done, set] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      const ta = document.createElement('textarea');
      ta.value = text;
      document.body.appendChild(ta);
      ta.select();
      document.execCommand('copy');
      ta.remove();
    }
    set(true);
    setTimeout(() => set(false), 1500);
  };
  return html`<button type="button" class="btn sm" onClick=${copy}>${done ? t('ui.copied') : (label || t('ui.copy'))}</button>`;
}

// expiryClass colours what expires as its check judges it: a monitor sets
// when it warns and when it fails.
export const expiryClass = (x) => (x.days < Math.max(x.critical_days, 0) ? 'err-text' : x.days < x.warn_days ? 'warn-text' : '');

export function pct(r, digits = 2) {
  if (r == null) return '–';
  if (r >= 1) return '100%';
  return fmtNum(Math.floor(r * 100 * 10 ** digits) / 10 ** digits, digits) + '%';
}

export function msText(v) {
  if (v == null || v === 0) return '–';
  if (v < 10) return fmtNum(v, 1) + ' ms';
  if (v < 10000) return fmtNum(Math.round(v)) + ' ms';
  return fmtNum(v / 1000, 1) + ' s';
}

export function bytes(n) {
  if (n == null) return '–';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return fmtNum(n, i ? 1 : 0) + ' ' + u[i];
}

export function reasonText(reason, detail) {
  if (!reason || reason === 'ok') return detailText(detail);
  const k = 'reason.' + reason;
  const tr = t(k);
  return tr === k ? (detailText(detail) || reason) : tr;
}

// moreDetail is what the detail adds to the reason, '' when it only says
// the same again ("Connection refused", "connection refused").
export function moreDetail(reason, detail) {
  const d = detailText(detail);
  return d && d.toLowerCase() !== reasonText(reason, detail).toLowerCase() ? d : '';
}

export function useDocTitle(title) {
  useEffect(() => { document.title = title ? title + ' · ' + PRODUCT : PRODUCT; }, [title, PRODUCT]);
}

// quorumText says how a round was decided, in the UI language: failures
// out of nodes, how many were needed, and which nodes failed.
export function quorumText(q) {
  if (!q || !q.n || q.n < 2) return '';
  let s = t('ui.mon.quorum', { fail: q.fail, n: q.n, q: q.q_eff });
  if (q.degraded) s += ' · ' + t('ui.mon.quorum_degraded', { healthy: q.healthy, n: q.n });
  if (q.failing_nodes && q.failing_nodes.length) s += ' · ' + q.failing_nodes.join(', ');
  return s;
}

// openMonitor shows a monitor in the side drawer without leaving the page.
export function openMonitor(name) { dispatchEvent(new CustomEvent('unagikuma:monitor', { detail: name })); }

// gwBad: the gateway answered ping before and is down now. One that never
// answered (many routers ignore ping) is not a fault. Older nodes send no
// state: then any failure counts.
export function gwBad(g) { return g.state ? g.state === 'down' : !g.ok; }

// Regions: the global region is shown by a translated name.
// An incident's number as people say it: "#5" for "unagikuma:81c7f8adec9b:5"
// (the whole id is kept as the tooltip; it matters only between sites).
export function shortId(gid) {
  const n = String(gid || '').split(':').pop();
  return n ? '#' + n : '';
}

export function regionTitle(name) {
  return name === 'global' ? t('ui.region.global') : name;
}


// Common values offered for a duration or count field; any other value can
// still be typed.
export const PRESETS = {
  interval: ['1s', '2s', '3s', '5s', '10s', '20s', '30s', '45s', '1m', '2m', '5m', '10m', '20m'],
  timeout: ['1s', '2s', '3s', '4s', '5s', '10s', '20s', '30s', '45s', '1m', '2m', '3m', '4m', '5m'],
  attempts: ['1', '2', '3', '4', '5', '6', '10'],
};
PRESETS.retry = PRESETS.interval;
Object.assign(PRESETS, {
  version: ['1', '2c', '3'], auth: ['md5', 'sha', 'sha256', 'sha512'], priv: ['des', 'aes'], profile: ['entity', 'huawei', 'h3c', 'cisco'],
  value: ['util', 'in', 'out'], change: ['25%', '50%', '100%', '200%'], compare: ['previous', '24h', '7d'], for: ['1m', '3m', '5m', '10m', '30m'],
  direction: ['up', 'down', 'both'],
});
PRESETS['recover-attempts'] = PRESETS.attempts;

// Combo is a text field with a list of common values beside it: pick one,
// or type your own.
export function Combo({ value, onValue, options, placeholder, label }) {
  return html`<div class="combo">
    <input type="text" class="ltr" value=${value} onInput=${(e) => onValue(e.target.value)} placeholder=${placeholder} aria-label=${label} />
    <select value="" onChange=${(e) => { if (e.target.value) onValue(e.target.value); e.target.value = ''; }} aria-label=${t('ui.pick_value')} title=${t('ui.pick_value')}>
      <option value="">▾</option>
      ${options.map(o => html`<option value=${o}>${o}</option>`)}
    </select>
  </div>`;
}

// Pick chooses any number of values from a known list by clicking chips,
// instead of typing names separated by commas. A chosen value the list
// does not know (written by hand in the file) stays shown and can be
// removed. options: [{ value, label }]; none: the label shown, chosen when
// nothing is (e.g. "All").
export function Pick({ options, value, onChange, none }) {
  const known = new Set(options.map(o => o.value));
  const all = [...options, ...value.filter(v => !known.has(v)).map(v => ({ value: v, label: v }))];
  const toggle = (v) => onChange(value.includes(v) ? value.filter(x => x !== v) : [...value, v]);
  return html`<div class="chips" role="group">
    ${none && html`<button type="button" class=${'chip' + (value.length ? '' : ' on')} aria-pressed=${String(!value.length)} onClick=${() => onChange([])}>${none}</button>`}
    ${all.map(o => html`<button type="button" class=${'chip' + (value.includes(o.value) ? ' on' : '')} aria-pressed=${String(value.includes(o.value))} onClick=${() => toggle(o.value)}>${value.includes(o.value) ? '✓ ' : ''}${o.label}</button>`)}
  </div>`;
}
