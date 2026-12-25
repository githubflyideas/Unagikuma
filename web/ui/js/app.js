// Application shell: session, navigation and routing.
import { html, render, useState, useEffect, useLayoutEffect, useRef } from './lib.js';
import { t, tn, tip, setLang, detectLang, loadLanguages, langList, currentLang, fmtTime, detailText } from './i18n.js';
import { get, post, del, setCSRF, setMe, me, onUnauthorized } from './api.js';
import { startLive, stopLive, onConnection } from './live.js';
import { useRoute, href, Toasts, ConfirmHost, useFetch, useLive, errText, Field, replaceRoute, monitorsPath, MON_SORTS, PRODUCT, Modal } from './ui.js';
import { Overview } from './views/overview.js';
import { Monitors } from './views/monitors.js';
import { MonitorDetail } from './views/monitor.js';
import { MonitorEditor } from './views/editor.js';
import { Problems, setupIssues } from './views/problems.js';
import { Expiry } from './views/expiry.js';
import { Events } from './views/events.js';
import { ConfigView } from './views/config.js';
import { Alerts } from './views/alerts.js';
import { Notices } from './views/announce.js';
import { Settings, ADVANCED_TABS, Account } from './views/settings.js';
import { Nodes } from './views/nodes.js';
import { IncidentReport } from './views/incident.js';
import { DrawerHost } from './views/drawer.js';
import { PaletteHost, openPalette } from './views/palette.js';
import { loadBrand, logoSrc, onBrandChange, loadMyStyle, applyCachedStyle, onStyleLoaded, signedOut, currentStyle, chromeOf, setPhone, cycleThemeMode, applyCachedSkin, onPaletteRestore, onPreviewChange, previewLogo } from './styles.js';
import { storageGet, storageSet } from './storage.js';

// Layouts are chosen in Settings, Style and branding.
// Colour comes from five shared palettes, cycled by the palette button.
const PALETTES = ['calm', 'perfume', 'country', 'industrial', 'passion'];
const OLD_PALETTES = { light: 'calm', paper: 'calm', dark: 'industrial', ink: 'industrial',
  mist: 'calm', sport: 'calm', slate: 'industrial', graphite: 'industrial', sky: 'calm',
  violet: 'perfume', brand: 'calm', auto: 'calm', a: 'calm', b: 'country', c: 'industrial' };
function paletteOf(v) {
  v = OLD_PALETTES[v] || v;
  return PALETTES.includes(v) ? v : 'calm';
}
function applyPalette(v) {
  document.documentElement.dataset.theme = paletteOf(v);
}
onPaletteRestore(() => applyPalette(storage('unagikuma.palette')));

// The interface can be shown larger, as a whole: text, icons, charts and
// tables keep their proportions.
const ZOOMS = [100, 125];
function zoomOf(v) { const n = Number(v); return ZOOMS.includes(n) ? n : 100; }
// Scaling the page with CSS zoom leaves the layout's width breakpoints at
// the window's real width; scale them too, so a larger interface switches
// to the narrower layouts the way the browser's own zoom does.
const mediaText = new WeakMap();
function scaleBreakpoints(f) {
  for (const sheet of document.styleSheets) {
    let rules;
    try { rules = sheet.cssRules; } catch { continue; } // another origin
    for (const r of rules) {
      if (!(r instanceof CSSMediaRule)) continue;
      if (!mediaText.has(r)) mediaText.set(r, r.media.mediaText);
      const orig = mediaText.get(r);
      if (!/width/.test(orig)) continue;
      r.media.mediaText = orig.replace(/(\d+(?:\.\d+)?)px/g, (_, n) => Math.round(Number(n) * f) + 'px');
    }
  }
}
function zoomFactor() { return zoomOf(storage('unagikuma.zoom')) / 100; }
onStyleLoaded(() => scaleBreakpoints(zoomFactor()));
function applyZoom(v) {
  const z = zoomOf(v);
  document.documentElement.style.zoom = z === 100 ? '' : String(z / 100);
  // Viewport units do not shrink with the zoom: sizes that must fit the
  // window divide by it.
  document.documentElement.style.setProperty('--zoom', String(z / 100));
  scaleBreakpoints(z / 100);
}

// The page size is a magnifier: with + it makes the page larger, with − it
// takes it back; the title says the size in use.
function ZoomSelect() {
  const [z, setZ] = useState(zoomOf(storage('unagikuma.zoom')));
  const big = z !== ZOOMS[0];
  const next = big ? ZOOMS[0] : ZOOMS[ZOOMS.length - 1];
  const change = () => { setZ(next); storage('unagikuma.zoom', String(next)); applyZoom(next); };
  return html`<button type="button" class="icon-btn zoom-btn" aria-pressed=${String(big)} aria-label=${t('ui.zoom') + ': ' + z + '%'} title=${t('ui.zoom') + ': ' + z + '% → ' + next + '%'} onClick=${change}>
    <svg viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="8.5" cy="8.5" r="5.5"/><path d="M12.7 12.7 17 17"/><path d=${big ? 'M6 8.5h5' : 'M6 8.5h5M8.5 6v5'}/></svg></button>`;
}

function storage(k, v) {
  if (v === undefined) return storageGet(k);
  storageSet(k, v);
  return null;
}

function localZone() {
  try { return Intl.DateTimeFormat('en').resolvedOptions().timeZone; } catch { return ''; }
}

// A logo looked at but not kept (see styles.js) replaces the installation's
// for this tab only.
function Logo() {
  const [, bump] = useState(0);
  useEffect(() => onPreviewChange(() => bump(n => n + 1)), []);
  useEffect(() => onBrandChange(() => bump(n => n + 1)), []);
  // A wide logo (an uploaded word mark) is marked, so a style that sets the
  // logo beside the name can give it a row of its own instead of shrinking
  // it into a square (.brand:has(img.wide)).
  const [wide, setWide] = useState(false);
  const shape = (e) => {
    const i = e.currentTarget;
    setWide(i.naturalHeight > 0 && i.naturalWidth / i.naturalHeight >= 1.5);
  };
  return html`<img src=${previewLogo() || logoSrc()} alt="" class=${wide ? 'wide' : ''} onLoad=${shape} />`;
}

function LangSelect({ onChange }) {
  return html`<span class="auth-lang"><select aria-label=${t('ui.language')} value=${currentLang()} onChange=${(e) => onChange(e.target.value)}>
    ${langList().map(l => html`<option value=${l.code}>${l.name}</option>`)}
  </select></span>`;
}

// Reached over plain HTTP while this console also answers on HTTPS: say
// so before a password is typed into the clear, with the way over.
function HttpsBanner({ available }) {
  if (!available || location.protocol !== 'http:') return '';
  const url = 'https://' + location.host + location.pathname + location.hash;
  return html`<div class="banner warning small">${t('ui.login.https_required')} <a class="ltr" href=${url}>${t('ui.login.open_https')}</a></div>`;
}

// ---- setup and login ----

function Setup({ local, httpsAvailable, onDone, onLang }) {
  const [f, setF] = useState({ username: 'admin', password: '', confirm: '', token: '' });
  const [err, setErr] = useState('');
  // A 426 answer proves HTTPS is required even when the status check
  // before the form did not say so: show the same single banner.
  const [httpsForced, setHttpsForced] = useState(false);
  const [busy, setBusy] = useState(false);
  const submit = async (e) => {
    e.preventDefault();
    if ([...f.password].length < 8) return setErr(t('ui.setup.short'));
    if (f.password !== f.confirm) return setErr(t('ui.setup.mismatch'));
    setBusy(true);
    try {
      const r = await post('/setup', { username: f.username, password: f.password, token: f.token, lang: currentLang(), timezone: localZone() });
      onDone(r);
    } catch (e2) {
      if (e2 && (e2.code === 'https_required' || e2.status === 426)) {
        setHttpsForced(true); setErr('');
      } else {
        // The only thing this form can be refused for is the token: say so,
        // instead of the general "no permission".
        setErr(e2 && e2.code === 'forbidden' ? t('ui.setup.bad_token') : errText(e2));
      }
    }
    setBusy(false);
  };
  const set = (k) => (e) => setF({ ...f, [k]: e.target.value });
  return html`<div class="auth"><div class="auth-box">
    <div class="logo"><${Logo} /> ${PRODUCT}</div>
    <form class="card" onSubmit=${submit}>
      <div class="hd"><h2>${t('ui.setup.title')}</h2><${LangSelect} onChange=${onLang} /></div>
      <div class="bd form">
        <p class="muted small">${t('ui.setup.intro')}</p>
        <${HttpsBanner} available=${httpsAvailable || httpsForced} />
        ${location.protocol === 'https:' && html`<div class="banner warning small">${t('ui.setup.https_note')}</div>`}
        ${!local && html`<${Field} label=${t('ui.setup.token')} hint=${t('ui.setup.token_hint')}><input type="text" class="ltr" value=${f.token} onInput=${set('token')} required autocomplete="off" /><//>`}
        <${Field} label=${t('ui.username')}><input type="text" value=${f.username} onInput=${set('username')} required autocomplete="username" /><//>
        <${Field} label=${t('ui.password')} hint=${t('ui.password.rules')}><input type="password" value=${f.password} onInput=${set('password')} required autocomplete="new-password" /><//>
        <${Field} label=${t('ui.setup.confirm')}><input type="password" value=${f.confirm} onInput=${set('confirm')} required autocomplete="new-password" /><//>
        ${err && html`<div class="banner error">${err}</div>`}
        <button class="btn primary auth-submit" disabled=${busy}>${t('ui.setup.create')}</button>
      </div>
    </form>
  </div></div>`;
}

function Login({ httpsAvailable, onDone, onLang }) {
  const [f, setF] = useState({ username: '', password: '' });
  const [step2, setStep2] = useState(null); // {ticket} once the password was right and a code is wanted
  const [code, setCode] = useState('');
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const [httpsForced, setHttpsForced] = useState(false);
  const submit = async (e) => {
    e.preventDefault();
    setBusy(true);
    try {
      const r = await post('/session', f);
      if (r.needs_2fa) { setStep2({ ticket: r.ticket }); setErr(''); } else onDone(r);
    } catch (e2) {
      if (e2.code === 'https_required' || e2.status === 426) { setHttpsForced(true); setErr(''); }
      else setErr(e2.status === 401 ? t('ui.login.wrong') : errText(e2));
    }
    setBusy(false);
  };
  const submit2 = async (e, given) => {
    if (e) e.preventDefault();
    if (busy) return;
    setBusy(true);
    try {
      onDone(await post('/session/2fa', { ticket: step2.ticket, code: (given ?? code).trim() }));
    } catch (e2) {
      if (e2.code === 'https_required' || e2.status === 426) {
        setHttpsForced(true); setErr('');
      } else if (e2.status === 401 && e2.code === 'unauthorized' && /expired/.test(e2.message || '')) {
        setStep2(null); setCode(''); setErr(t('ui.login.2fa_expired'));
      } else {
        setErr(e2.status === 401 ? t('ui.login.2fa_wrong') : e2.status === 429 ? t('ui.login.2fa_locked') : errText(e2));
        setCode('');
      }
    }
    setBusy(false);
  };
  if (step2) return html`<div class="auth"><div class="auth-box">
    <div class="logo"><${Logo} /> ${PRODUCT}</div>
    <form class="card" onSubmit=${submit2}>
      <div class="hd"><h2>${t('ui.login.2fa_title')}</h2><${LangSelect} onChange=${onLang} /></div>
      <div class="bd form">
        <${HttpsBanner} available=${httpsAvailable || httpsForced} />
        <p class="muted small">${t('ui.login.2fa_hint')}</p>
        <${Field} label=${t('ui.login.2fa_code')}><input type="text" class="ltr mono code-input" value=${code} onInput=${(e) => { const v = e.target.value; setCode(v); if (/^\d{6}$/.test(v.trim())) submit2(null, v); }} required autofocus autocomplete="one-time-code" maxlength="32" spellcheck="false" /><//>
        ${err && html`<div class="banner error">${err}</div>`}
        <button class="btn primary auth-submit" disabled=${busy}>${t('ui.login.submit')}</button>
        <button type="button" class="btn" onClick=${() => { setStep2(null); setCode(''); setErr(''); }}>${t('ui.login.2fa_back')}</button>
        <p class="muted small">${t('ui.login.2fa_lost')} <code class="ltr">unagikuma reset-2fa</code></p>
      </div>
    </form>
  </div></div>`;
  return html`<div class="auth"><div class="auth-box">
    <div class="logo"><${Logo} /> ${PRODUCT}</div>
    <form class="card" onSubmit=${submit}>
      <div class="hd"><h2>${t('ui.login.title')}</h2><${LangSelect} onChange=${onLang} /></div>
      <div class="bd form">
        <${HttpsBanner} available=${httpsAvailable || httpsForced} />
        <${Field} label=${t('ui.username')}><input type="text" value=${f.username} onInput=${(e) => setF({ ...f, username: e.target.value })} required autofocus autocomplete="username" /><//>
        <${Field} label=${t('ui.password')}><input type="password" value=${f.password} onInput=${(e) => setF({ ...f, password: e.target.value })} required autocomplete="current-password" /><//>
        ${err && html`<div class="banner error">${err}</div>`}
        <button class="btn primary auth-submit" disabled=${busy}>${t('ui.login.submit')}</button>
        <p class="muted small">${t('ui.login.forgot')} <code class="ltr">unagikuma reset-password</code></p>
      </div>
    </form>
  </div></div>`;
}

// ---- shell ----

// One line icon set for the menu: 20px grid, 1.6 stroke, round ends, drawn
// in the text colour so every style and scheme recolours it.
const ICON_PATHS = {
  overview: () => html`<rect x="3" y="3" width="6" height="6" rx="1.5"/><rect x="11" y="3" width="6" height="6" rx="1.5"/><rect x="3" y="11" width="6" height="6" rx="1.5"/><rect x="11" y="11" width="6" height="6" rx="1.5"/>`,
  monitors: () => html`<path d="M2 10h3.5l2-5 4 10 2-5H18"/>`,
  problems: () => html`<path d="M10 3.2 2.6 16.2h14.8z"/><path d="M10 8.2v3.6M10 14.2v.01"/>`,
  events: () => html`<circle cx="10" cy="10" r="7"/><path d="M10 6.2V10l2.6 1.8"/>`,
  alerts: () => html`<path d="M5.2 13.8V9a4.8 4.8 0 0 1 9.6 0v4.8l1.4 1.9H3.8z"/><path d="M8.4 18h3.2"/>`,
  notices: () => html`<path d="M3.5 8v4h2.8l5.7 3.8V4.2L6.3 8z"/><path d="M14.8 7.6a3.4 3.4 0 0 1 0 4.8"/>`,
  config: () => html`<path d="M7.2 4C5.4 4 5.2 5 5.2 6.8S4.4 10 3 10c1.4 0 2.2 1.4 2.2 3.2S5.4 16 7.2 16"/><path d="M12.8 4c1.8 0 2 1 2 2.8s.8 3.2 2.2 3.2c-1.4 0-2.2 1.4-2.2 3.2s-.2 2.8-2 2.8"/>`,
  settings: () => html`<path d="M3.5 6.5h8M15.5 6.5h1M3.5 13.5h1M8.5 13.5h8"/><circle cx="13.5" cy="6.5" r="2"/><circle cx="6.5" cy="13.5" r="2"/>`,
  advanced: () => html`<path d="M12.6 3.4a4 4 0 0 0-5 5.1l-4.2 4.2a1.8 1.8 0 0 0 2.6 2.6l4.2-4.2a4 4 0 0 0 5-5.1l-2.3 2.3-2.1-.4-.4-2.1z"/>`,
  runmode: () => html`<rect x="3" y="3.5" width="14" height="5" rx="1.5"/><rect x="3" y="11.5" width="14" height="5" rx="1.5"/><path d="M6.2 6h.01M6.2 14h.01"/>`,
};
// icon draws one glyph in the same hand outside the menu.
const icon = (paths) => html`<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${paths}</svg>`;
const navIcon = (id) => html`<svg class="nav-svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICON_PATHS[id]()}</svg>`;

const NAV = [
  ['/', 'ui.nav.overview', 'overview'],
  ['/monitors', 'ui.nav.monitors', 'monitors'],
  ['/problems', 'ui.nav.problems', 'problems'],
  ['/events', 'ui.nav.events', 'events'],
  ['/alerts', 'ui.nav.alerts', 'alerts'],
  ['/notices', 'ui.nav.notices', 'notices'],
  ['/config', 'ui.nav.config', 'config'],
  ['/settings', 'ui.nav.settings', 'settings'],
  ['/advanced', 'ui.nav.advanced', 'advanced'],
  ['/nodes', 'ui.nav.runmode', 'runmode'],
];

// A phone shows a short menu: monitors, alerts and notifications, settings.
// Any other address opens the monitor list there.
const PHONE_NAV = new Set(['/monitors', '/alerts', '/settings']);
function isPhone() { return matchMedia(`(max-width: ${Math.round(860 * zoomFactor())}px)`).matches; }
function usePhone() {
  const [phone, set] = useState(() => { const p = isPhone(); setPhone(p); return p; });
  useEffect(() => {
    const f = () => { const p = isPhone(); setPhone(p); set(p); };
    addEventListener('resize', f);
    return () => removeEventListener('resize', f);
  }, []);
  return phone;
}

const LIMITED_NAV = new Set(['/', '/monitors', '/problems', '/events']);

const OLD_ALERT_TABS = { notices: 'pages', report: 'report' };

function Shell({ user, onLogout, onLang }) {
  const route = useRoute();
  const phone = usePhone();
  const [open, setOpen] = useState(false);
  const [live, setLive] = useState(false);
  const [styleRev, setStyleRev] = useState(0);
  const styleId = currentStyle();
  const chrome = phone ? 'side' : chromeOf(styleId);
  useEffect(() => onStyleLoaded(() => setStyleRev(n => n + 1)), []);
  // The name, the images or the default look were changed (here or in
  // another window): show them without a reload.
  useEffect(() => onBrandChange(() => setStyleRev(n => n + 1)), []);
  useLive(['brand'], loadBrand, 200);
  const [mini, setMini] = useState(storage('unagikuma.side') === 'mini');
  const [acct, setAcct] = useState(false);
  const ov = useFetch(() => get('/overview'), []);
  useLive(['incident', 'state', 'serial', 'banner', 'directory'], ov.reload, 1500);
  useEffect(() => onConnection(setLive), []);
  useEffect(() => setOpen(false), [route.path]);
  const unhandled = ov.data ? ov.data.unhandled : 0;
  const scriptProblems = ov.data ? ov.data.script_problems || 0 : 0;
  const contactIssues = ov.data ? ov.data.contact_issues || 0 : 0;
  const setup = setupIssues(ov.data);
  const first = route.parts[0] === 'settings' && ADVANCED_TABS.includes(route.parts[1]) ? '/advanced'
    : route.parts[0] === 'alerts' && route.parts[1] === 'changes' ? '/notices'
    : route.parts[0] === 'incidents' ? '/problems'
    : '/' + (route.parts[0] || '');
  // The palette button beside the name cycles brand.light, country and
  // brand.dark (a colour theme toggles light/dark). Picking one directly
  // lives in the account's settings. The logo itself just goes home.
  const cycleSkin = (e) => { e.preventDefault(); e.stopPropagation(); cycleThemeMode().catch(() => {}); };
  const skinTip = t('ui.theme.cycle');
  const paletteBtn = html`<button type="button" class="palette-btn" title=${skinTip} aria-label=${skinTip} onClick=${cycleSkin}>${icon(html`<path d="M10 2.8a7.2 7.2 0 1 0 0 14.4c1.2 0 1.7-.8 1.4-1.7-.4-1.3.4-2.1 1.6-2.1h1.6a2.6 2.6 0 0 0 2.6-2.8C16.9 6.2 13.9 2.8 10 2.8z"/><path d="M6.3 9.8v.01M8.3 6.4v.01M12.2 6.4v.01"/>`)}</button>`;
  const editionLabel = me.registered ? t('ui.edition.registered') : t('ui.edition.unregistered');
  const editionVer = me.version || '';
  const editionText = editionLabel + (editionVer ? ' · ' + editionVer : '');
  const edition = html`<div class="edition small muted" title=${editionText}><span class="edition-label">${editionLabel}</span>${editionVer ? html`<span class="edition-ver"> · ${editionVer}</span>` : ''}</div>`;
  const brandBlock = (cls) => html`<div class=${cls}><a class="brand-logo" href="#/" aria-label=${PRODUCT}><${Logo} /></a><div class="brand-name">${paletteBtn}<a href="#/">${PRODUCT}${edition}</a></div></div>`;
  const nodeName = ov.data && ov.data.instance ? html`<div class="host ellipsis" title=${ov.data.instance}>${ov.data.instance}</div>` : null;
  const runMode = html`<${RunMode} ov=${ov.data} live=${live} />`;
  const accountDock = html`<div class="account-dock">
      ${chrome !== 'side' && nodeName}
      ${chrome !== 'side' && runMode}
      <div class="row nowrap lang-zoom" id="side-lang"><${LangSelect} onChange=${onLang} /><${ZoomSelect} /></div>
      <div class="acct-row"><button type="button" class="acct-user" title=${t('ui.acc.open')} onClick=${() => setAcct(true)}><span class="acct-av" aria-hidden="true">${String(user || '?').trim().charAt(0).toUpperCase()}</span><span class="ellipsis">${user}</span></button><button type="button" class="icon-btn acct-out" onClick=${onLogout} aria-label=${t('ui.logout')} title=${t('ui.logout')}>
        <svg viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M8 3H5a1 1 0 0 0-1 1v12a1 1 0 0 0 1 1h3"/><path d="M12 6.5 15.5 10 12 13.5M15.5 10H8"/></svg></button></div>
    </div>`;
  // On a wide screen the button folds the sidebar to icons; on a phone it
  // slides the sidebar in.
  const toggleSide = () => {
    if (matchMedia(`(max-width: ${Math.round(860 * zoomFactor())}px)`).matches) return setOpen(!open);
    storage('unagikuma.side', mini ? 'full' : 'mini');
    setMini(!mini);
  };

  const phoneAway = phone && !PHONE_NAV.has(first);
  useEffect(() => { if (phoneAway) replaceRoute('/monitors'); }, [phoneAway]);
  let view;
  const p = route.parts;
  if (phoneAway) view = html`<${Monitors} query=${new URLSearchParams()} />`;
  else switch (p[0]) {
    case undefined: view = html`<${Overview} />`; break;
    case 'problems': view = p[1] === 'expiry' ? html`<${Expiry} />` : html`<${Problems} tab=${p[1] || 'unhandled'} />`; break;
    case 'monitors':
      if (p[1] === 'new') view = html`<${MonitorEditor} />`;
      else if (p[1] && p[2] === 'edit') view = html`<${MonitorEditor} key=${p[1]} name=${p[1]} />`;
      else if (p[1]) view = html`<${MonitorDetail} key=${p[1]} name=${p[1]} />`;
      else view = html`<${Monitors} query=${route.query} />`;
      break;
    case 'events': view = html`<${Events} tab=${p[1] || 'events'} />`; break;
    case 'expiry': view = html`<${Expiry} />`; break;
    case 'incidents': view = p[1] ? html`<${IncidentReport} id=${p[1]} />` : html`<${Problems} tab="all" />`; break;
    // Changes, status pages and the report used to live under Alerting;
    // their old addresses still open them.
    case 'alerts': view = OLD_ALERT_TABS[p[1]] || p[1] === 'changes' ? html`<${Notices} tab=${OLD_ALERT_TABS[p[1]] || 'pages'} />` : html`<${Alerts} tab=${['contacts', 'periods'].includes(p[1]) ? p[1] : 'channels'} />`; break;
    // Change notices moved to Alerts and notifications; the old address opens them there.
    case 'notices': view = html`<${Notices} tab=${p[1] === 'changes' ? 'pages' : p[1] || 'pages'} />`; break;
    // The host list import is gone; its old address opens the import page.
    case 'config': view = html`<${ConfigView} tab=${p[1] === 'hosts' ? 'import' : p[1] || 'import'} />`; break;
    // Nodes used to be a Settings tab; its old address opens Run mode.
    case 'settings': view = p[1] === 'nodes' ? html`<div class="page"><${Nodes} /></div>`
      : p[1] === 'users' ? html`<${Alerts} tab="contacts" />` // logins are in the user list now
      : ADVANCED_TABS.includes(p[1]) ? html`<${Settings} advanced tab=${p[1]} user=${user} />` // old addresses of the advanced tabs
      : html`<${Settings} tab=${p[1] || 'general'} user=${user} phone=${phone} />`; break;
    case 'advanced': view = html`<${Settings} advanced tab=${p[1] || ADVANCED_TABS[0]} user=${user} />`; break;
    case 'nodes': view = html`<div class="page"><${Nodes} /></div>`; break;
    default: view = html`<div class="page"><div class="empty"><b>404</b></div></div>`;
  }
  const banner = ov.data && ov.data.banner;
  // Run mode (single machine, two machines or a cluster, and its nodes)
  // has its own place in the sidebar.
  // An account limited to groups works with their monitors only.
  // Everyone has Settings for their own account (password).
  const nav = NAV.filter(([path]) => (!phone || PHONE_NAV.has(path)) && (!me.groups || LIMITED_NAV.has(path)) && ((path !== '/advanced' && path !== '/settings' && path !== '/config') || me.role === 'admin'));
  const navLinks = nav.map(([path, key, ico]) => html`<a href=${href(path)} class=${first === path ? 'on' : ''} aria-current=${first === path ? 'page' : null}>
          <span class="ico" title=${mini ? tip(key) : ''}>${navIcon(ico)}</span><span class="lbl" title=${tip(key)}>${t(key)}</span>
          ${path === '/problems' && setup.length > 0 && html`<span class="rdot setup" style=${{ marginTop: 0, marginInlineStart: 'auto' }} title=${setup.map(x => x.n ? tn(x.key, x.n) : t(x.key)).join('\n')}></span>`}
          ${path === '/problems' && unhandled > 0 && html`<span class="count">${unhandled}</span>`}
          ${path === '/settings' && scriptProblems > 0 && html`<span class="count" title=${t('ui.scripts.badge', { n: scriptProblems })}>${scriptProblems}</span>`}
          ${path === '/alerts' && contactIssues > 0 && html`<span class="rdot" style=${{ marginTop: 0, marginInlineStart: 'auto' }} title=${t('ui.dir.nav_dot', { n: contactIssues })}></span>`}
        </a>`);
  return html`<div class=${'shell chrome-' + chrome + (mini ? ' mini' : '')} data-style-rev=${styleRev}>
    <aside class=${'side' + (open ? ' open' : '')}>
      ${brandBlock('brand')}
      <nav class="nav">${navLinks}</nav>
      <div class="foot">
        <div class="foot-more" id="side-more">${nodeName}${runMode}</div>
        ${chrome === 'side' && accountDock}
      </div>
    </aside>
    <div class="main">
      <header class="top">
        <button type="button" class="side-toggle" onClick=${toggleSide} aria-label=${mini ? t('ui.side.expand') : t('ui.side.collapse')} title=${mini ? t('ui.side.expand') : t('ui.side.collapse')}>${icon(html`<rect x="3" y="3.5" width="14" height="13" rx="2.5"/><path d="M8 3.5v13"/>`)}</button>
        ${chrome !== 'side' && brandBlock('brand top-brand')}
        <div class="crumbs">${t((NAV.find(n => n[0] === (first === '/expiry' ? '/monitors' : first)) || NAV[0])[1])}</div>
        ${chrome === 'top' && html`<${TopNav} items=${nav} first=${first} setup=${setup} unhandled=${unhandled} scriptProblems=${scriptProblems} contactIssues=${contactIssues} />`}
        <${Search} route=${route} />
      </header>
      ${banner && html`<div class="page" style=${{ paddingBottom: 0 }}><${ConfigBanner} banner=${banner} /></div>`}
      ${ov.data && ov.data.storage && ov.data.storage.failing && html`<div class="page" style=${{ paddingBottom: 0 }}><div class="banner error">
        <div class="spacer">${t('ui.storage_failing', { since: fmtTime(ov.data.storage.since), lost: ov.data.storage.lost })}
          ${ov.data.storage.error && html`<div class="small ltr">${ov.data.storage.error}</div>`}</div></div></div>`}
      ${me.member && me.role === 'admin' && html`<div class="page" style=${{ paddingBottom: 0 }}><div class="banner info">
        <div class="spacer">${t('ui.member.banner', { name: me.masterName })}</div>
        ${me.masterURL && html`<a class="btn sm" href=${me.masterURL} target="_blank" rel="noopener">${t('ui.member.open_master')}</a>`}
        <a class="btn sm" href="#/nodes">${t('ui.member.local')}</a></div></div>`}
      ${ov.data && ov.data.superseded && html`<div class="page" style=${{ paddingBottom: 0 }}><div class="banner error"><div class="spacer">
        ${t('ui.ha.superseded', { term: ov.data.superseded.term, by: ov.data.superseded.by || '?', at: fmtTime(ov.data.superseded.at) })}</div></div></div>`}
      ${ov.data && ov.data.monitor_over && html`<div class="page" style=${{ paddingBottom: 0 }}><div class="banner warning">
        <div class="spacer">${t('ui.cap.over', { used: ov.data.monitor_over.used, limit: ov.data.monitor_over.limit })}${ov.data.monitor_over.registered ? '' : ' ' + t('ui.reg.contact')}</div>
        <a class="btn sm" href="#/settings/registration">${t('ui.set.tab.registration')}</a></div></div>`}
      ${view}
      ${chrome === 'top' && html`<footer class="page-foot">${accountDock}</footer>`}
    </div>
    ${acct && html`<${Modal} title=${t('ui.acc.title')} onClose=${() => setAcct(false)}><${Account} user=${user} embedded /><//>`}
  </div>`;
}

// TopNav is the one-row menu for layouts that put navigation in the
// header. Entries that do not fit go into a More menu, so a long
// translation cannot wrap the bar onto a second row.
function TopNav({ items, first, setup, unhandled, scriptProblems, contactIssues }) {
  const bar = useRef(null);
  const [cut, setCut] = useState(items.length);
  const [open, setOpen] = useState(false);

  useLayoutEffect(() => {
    const el = bar.current;
    if (!el) return;
    const overflowing = () => {
      const r = el.getBoundingClientRect();
      return [...el.children].filter((n) => !n.classList.contains('is-overflow')).some((n) => {
        const b = n.getBoundingClientRect();
        // A few pixels of slack: letter-spacing and subpixels otherwise
        // leave the last entry a hair over the edge.
        return b.right > r.right - 12 || b.left < r.left + 12 || b.bottom > r.bottom + 2 || b.top < r.top - 2;
      });
    };
    const measure = () => {
      // Start from every entry on the bar and hide from the end
      // until the row (and the More button, once it is needed) fits.
      let keep = items.length;
      setOpen(false);
      const apply = (n) => {
        keep = n;
        const links = [...el.querySelectorAll(':scope > a')];
        links.forEach((a, i) => { a.classList.toggle('is-overflow', i >= n); });
        const more = el.querySelector(':scope > .top-nav-more');
        if (more) more.classList.toggle('is-overflow', n >= items.length);
      };
      apply(items.length);
      if (overflowing()) {
        apply(items.length); // More becomes visible on the next shrink
        for (let n = items.length - 1; n >= 1; n--) {
          apply(n);
          if (!overflowing()) break;
        }
      }
      setCut((c) => c === keep ? c : keep);
    };
    const ro = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure);
    if (ro) {
      ro.observe(el);
      if (el.parentElement) ro.observe(el.parentElement);
    }
    measure();
    const later = [50, 200, 500].map((ms) => setTimeout(measure, ms));
    addEventListener('resize', measure);
    return () => {
      later.forEach(clearTimeout);
      if (ro) ro.disconnect();
      removeEventListener('resize', measure);
    };
  }, [items.length, first, items.map(([, key]) => t(key)).join('\0')]);

  useEffect(() => {
    if (!open) return;
    const close = (e) => {
      if (bar.current && !bar.current.contains(e.target)) setOpen(false);
    };
    // Escape closes it too, and gives the focus back to the More button.
    const key = (e) => {
      if (e.key !== 'Escape') return;
      setOpen(false);
      const btn = bar.current && bar.current.querySelector('.top-nav-more-btn');
      if (btn) btn.focus();
    };
    addEventListener('click', close);
    addEventListener('keydown', key);
    return () => { removeEventListener('click', close); removeEventListener('keydown', key); };
  }, [open]);

  const linkOf = ([path, key, ico], i) => html`<a href=${href(path)} class=${(first === path ? 'on' : '') + (i >= cut ? ' is-overflow' : '')} aria-current=${first === path ? 'page' : null} onClick=${() => setOpen(false)}>
          <span class="ico">${navIcon(ico)}</span><span class="lbl" title=${tip(key)}>${t(key)}</span>
          ${path === '/problems' && setup.length > 0 && html`<span class="rdot setup" style=${{ marginTop: 0, marginInlineStart: 'auto' }} title=${setup.map(x => x.n ? tn(x.key, x.n) : t(x.key)).join('\n')}></span>`}
          ${path === '/problems' && unhandled > 0 && html`<span class="count">${unhandled}</span>`}
          ${path === '/settings' && scriptProblems > 0 && html`<span class="count" title=${t('ui.scripts.badge', { n: scriptProblems })}>${scriptProblems}</span>`}
          ${path === '/alerts' && contactIssues > 0 && html`<span class="rdot" style=${{ marginTop: 0, marginInlineStart: 'auto' }} title=${t('ui.dir.nav_dot', { n: contactIssues })}></span>`}
        </a>`;

  const rest = items.slice(cut);
  return html`<nav class="top-nav" ref=${bar} data-cut=${cut}>
    ${items.map(linkOf)}
    <div class=${'top-nav-more' + (open ? ' open' : '') + (rest.some(([path]) => path === first) ? ' on' : '') + (rest.length === 0 ? ' is-overflow' : '')}>
      <button type="button" class="top-nav-more-btn" aria-haspopup="menu" aria-expanded=${open} onClick=${() => setOpen(!open)}>${t('ui.nav.more')}</button>
      ${open && rest.length > 0 && html`<div class="top-nav-menu" role="menu">${rest.map((it) => linkOf(it, 0))}</div>`}
    </div>
  </nav>`;
}

// RunMode names how this installation runs and opens the run mode page.
// The dot is green while live updates arrive and grey while they are
// paused; the pages refresh on their own meanwhile, so the label stays.
function RunMode({ ov, live }) {
  const layout = (ov && ov.layout) || 'single';
  const paths = (ov && ov.paths) || [];
  const label = layout === 'cluster'
    ? t('ui.top.mode.cluster', { online: paths.filter(p => p.online).length, n: paths.length })
    : t('ui.top.mode.' + (layout === 'replica' ? 'replica' : 'single'));
  return html`<a class=${'live' + (live ? ' on' : '')} href="#/nodes" title=${live ? t('ui.live.on') : t('ui.live.off')}>
    <i></i><span class="hide-sm">${label}</span></a>`;
}

// Search filters the monitor list, with the list's own query syntax
// (name, address, type:http, tag:, -group:, status:) and order; typing
// on another page opens the list. Ctrl+K still opens the command palette.
function Search({ route }) {
  const onList = route.parts[0] === 'monitors' && !route.parts[1];
  const q = onList ? route.query.get('q') || '' : '';
  const sort = onList ? route.query.get('sort') || 'status' : 'status';
  const [v, setV] = useState(q);
  useEffect(() => setV(q), [q]);
  const show = (nq, ns) => {
    const path = monitorsPath(nq.trim(), ns);
    if (onList) replaceRoute(path);
    else location.hash = '#' + path;
  };
  // The ways to write a search, shown while the box has the focus; a click
  // adds the example to the box.
  const [hint, setHint] = useState(false);
  const input = useRef(null);
  const add = (term) => {
    const next = (v.trim() + ' ' + term).trim();
    setV(next); show(next, sort);
    if (input.current) input.current.focus();
  };
  const HINTS = [['status:critical', 'status'], ['type:http', 'type'], ['group:core', 'group'], ['tag:site:bj', 'tag'], ['attempts:>=3', 'attempts'], ['interval:>15', 'interval'], ['-type:ping', 'not']];
  return html`<div class="search" role="search">${icon(html`<circle cx="9" cy="9" r="5.5"/><path d="m13.2 13.2 3.6 3.6"/>`)}
    <input type="search" class="spacer" ref=${input} placeholder=${t('ui.top.search')} aria-label=${t('ui.top.search')} value=${v}
      onFocus=${() => setHint(true)} onBlur=${() => setHint(false)} onKeyDown=${(e) => { if (e.key === 'Escape') setHint(false); else if (e.key === 'Enter') { setHint(false); if (!onList && v.trim()) show(v, sort); } }}
      onInput=${(e) => { setV(e.target.value); show(e.target.value, sort); }} />
    ${hint && html`<ul class="search-hint" onMouseDown=${(e) => e.preventDefault()}>
      ${HINTS.map(([term, k]) => html`<li><button type="button" onClick=${() => add(term)}><code class="ltr">${term}</code><span>${t('ui.search.' + k)}</span></button></li>`)}
    </ul>`}
    ${onList && html`<select class="sort" value=${sort.replace(/^-/, '')} onChange=${(e) => show(v, e.target.value)} aria-label=${t('ui.mon.sort')}>
      ${MON_SORTS.map(k => html`<option value=${k}>${t('ui.mon.sort.' + k)}</option>`)}
    </select>`}
    <button type="button" class="kbd" onClick=${openPalette} title=${t('ui.top.search')}><kbd>Ctrl K</kbd></button></div>`;
}

export function ConfigBanner({ banner }) {
  const k = 'ui.banner.' + banner.code;
  const msg = t(k, { serial: banner.serial });
  return html`<div class=${'banner ' + banner.kind}>
    <div class="spacer">${msg === k ? banner.message : msg}
      ${banner.diagnostics && banner.diagnostics.length > 0 && html`<ul class="small">${banner.diagnostics.slice(0, 5).map(d => html`<li>${/_limit$/.test(d.code || '') ? '' : html`<span class="ltr">${d.pos.line}:${d.pos.col} </span>`}${detailText(d.message)}</li>`)}</ul>`}
    </div>
    <a class="btn sm" href="#/config/edit">${t('ui.banner.open')}</a>
  </div>`;
}

// ---- root ----

function Root() {
  const [st, setSt] = useState({ phase: 'loading' });
  const [, setLangTick] = useState(0);
  const changeLang = async (code) => {
    await setLang(code, true);
    setLangTick(x => x + 1);
  };
  const check = async () => {
    try {
      const s = await get('/session');
      setCSRF(s.csrf);
      setMe(s);
      await loadMyStyle();
      startLive();
      setSt({ phase: 'in', user: s.user });
    } catch (e) {
      stopLive();
      if (e.code === 'https_required' || e.status === 426) {
        // Plain HTTP against a console that requires HTTPS: the sign-in
        // form with its HTTPS banner, not an error page with a retry
        // that can only fail the same way.
        setSt({ phase: 'login', httpsAvailable: true });
      } else if (e.code === 'setup_required' || e.status === 401) {
        let local = true, httpsAvailable = false;
        try { const ss = await get('/setup/status'); local = ss.local; httpsAvailable = !!ss.https_available; } catch { /* keep defaults */ }
        setSt({ phase: e.code === 'setup_required' ? 'setup' : 'login', local, httpsAvailable });
      } else {
        setSt({ phase: 'error', error: e });
      }
    }
  };
  useEffect(() => {
    onUnauthorized(() => { stopLive(); setSt((prev) => ({ phase: 'login', httpsAvailable: prev.httpsAvailable })); });
    check();
    // Registering (or removing the licence) changes what may be kept: the
    // colour themes, the registered styles, the brand and the edition.
    const registered = async () => {
      await loadBrand();
      try { setMe(await get('/session')); } catch { /* the next page load reads it */ }
      await loadMyStyle();
      setSt((prev) => ({ ...prev }));
    };
    addEventListener('unagikuma:registration', registered);
    return () => removeEventListener('unagikuma:registration', registered);
  }, []);
  const signedIn = async (r) => {
    setCSRF(r.csrf);
    try { setMe(await get('/session')); } catch { setMe(null); }
    await loadMyStyle();
    startLive();
    setSt({ phase: 'in', user: r.user });
    location.hash = '#/';
  };
  const logout = async () => {
    try { await del('/session'); } catch { /* ignore */ }
    stopLive();
    setCSRF('');
    signedOut();
    setSt((prev) => ({ phase: 'login', httpsAvailable: prev.httpsAvailable }));
  };
  let body;
  switch (st.phase) {
    case 'loading': body = html`<div class="boot">${PRODUCT}</div>`; break;
    case 'setup': body = html`<${Setup} local=${st.local} httpsAvailable=${st.httpsAvailable} onDone=${signedIn} onLang=${changeLang} />`; break;
    case 'login': body = html`<${Login} httpsAvailable=${st.httpsAvailable} onDone=${signedIn} onLang=${changeLang} />`; break;
    case 'error': body = html`<div class="auth"><div class="banner error">${errText(st.error)} <button class="btn sm" onClick=${check}>${t('ui.retry')}</button></div></div>`; break;
    default: body = html`<${Shell} user=${st.user} onLogout=${logout} onLang=${changeLang} />`;
  }
  return html`${body}${st.phase === 'in' && html`<${DrawerHost} /><${PaletteHost} />`}<${Toasts} /><${ConfirmHost} />`;
}

(async () => {
  applyPalette(storage('unagikuma.palette'));
  applyCachedSkin();
  applyZoom(storage('unagikuma.zoom'));
  applyCachedStyle();
  await Promise.all([loadLanguages(), loadBrand()]);
  // The browser's own message for a value of the wrong form is in its
  // language and says nothing useful; say what the field takes instead.
  document.addEventListener('invalid', (e) => {
    const el = e.target, v = el.validity;
    if (!v || !el.setCustomValidity) return;
    if (v.patternMismatch) el.setCustomValidity(t(/^\[a-z0-9\]/.test(el.getAttribute('pattern') || '') ? 'ui.err.pattern_handle' : 'ui.err.pattern_name'));
    else if (v.valueMissing) el.setCustomValidity(t('ui.err.required'));
  }, true);
  for (const ev of ['input', 'change']) document.addEventListener(ev, (e) => { if (e.target.setCustomValidity) e.target.setCustomValidity(''); }, true);
  await setLang(detectLang(), false);
  render(html`<${Root} />`, document.getElementById('app'));
})();
