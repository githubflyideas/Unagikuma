// Styles and branding: the console's layout (classic, office, ...), the
// installation's default for it, each account's own choice, and the
// product name to show.
import { get, put } from './api.js';
import { setProduct } from './ui.js';
import { storageGet, storageSet, sessionGet, sessionSet } from './storage.js';
import { THEMES } from './themes.js';

const CACHE = 'unagikuma.style';
export const brand = { name: 'Unagikuma', style: 'classic', styles: [{ id: 'classic', allowed: true }] };
let mine = ''; // the account's choice; '' follows the default
const loadedListeners = new Set();
const notifyLoaded = () => { for (const f of loadedListeners) f(); };
let phone = false; // a phone always shows Classic

// A preview is a registered style or a logo looked at without being kept:
// it lives in this tab only (session storage), is never sent to the server
// and is never cached for the next visit.
const PREVIEW_STYLE = 'unagikuma.preview.style';
const PREVIEW_LOGO = 'unagikuma.preview.logo';
const previewListeners = new Set();
export const PREVIEW_LOGO_MAX = 200 * 1024;
export function onPreviewChange(f) { previewListeners.add(f); return () => previewListeners.delete(f); }
export function previewStyle() { return sessionGet(PREVIEW_STYLE) || ''; }
export function previewLogo() {
  const v = sessionGet(PREVIEW_LOGO) || '';
  return /^data:image\/(png|jpeg|gif);base64,[A-Za-z0-9+/=]+$/.test(v) && v.length <= PREVIEW_LOGO_MAX * 2 ? v : '';
}
export function setPreviewStyle(id) {
  sessionSet(PREVIEW_STYLE, id || '');
  applyStyle(currentStyle());
  for (const f of previewListeners) f();
}
export function setPreviewLogo(dataUrl) {
  sessionSet(PREVIEW_LOGO, dataUrl || '');
  for (const f of previewListeners) f();
}

function storage(v) {
  if (v === undefined) return storageGet(CACHE) || '';
  storageSet(CACHE, v);
  return '';
}

// onStyleLoaded runs f once a style sheet has loaded (the layout's
// breakpoints may need adjusting to it).
export function onStyleLoaded(f) { loadedListeners.add(f); return () => loadedListeners.delete(f); }

// Where a style puts the menu (side, top or bottom) is in its theme pack's
// theme.json, which /brand passes on. The last one used is remembered with
// the style, so the next visit opens with the menu in place.
const CHROME_CACHE = 'unagikuma.chrome';
export function chromeOf(id) {
  const s = brand.styles.find(x => x.id === id);
  return (s && s.chrome) || 'side';
}

// applyStyle shows the page in a style; the last one used is remembered so
// the next visit opens in it without a flash of the other.

export function applyStyle(id) {
  const root = document.documentElement;
  const known = brand.styles.find(s => s.id === id && (s.allowed || id === previewStyle()));
  if (!known) id = 'classic';
  if (id === previewStyle() && !brand.styles.find(s => s.id === id && s.allowed)) { /* a preview is not remembered */ } else storage(id);
  if (phone) id = 'classic';
  let link = document.getElementById('ui-style');
  if (id === 'classic') {
    if (link) link.remove();
    setTimeout(notifyLoaded, 0);
  } else {
    const href = 'styles/' + id + '/style.css';
    if (!link) {
      link = document.createElement('link');
      link.id = 'ui-style';
      link.rel = 'stylesheet';
      document.head.appendChild(link);
    }
    if (link.getAttribute('href') !== href) {
      link.onload = notifyLoaded;
      link.setAttribute('href', href);
    }
  }
  root.dataset.style = id;
  root.dataset.chrome = chromeOf(id);
  storageSet(CHROME_CACHE, chromeOf(id));
}

// The style last used in this browser, until the server says otherwise.
export function applyCachedStyle() {
  const v = storage();
  if (v && v !== 'classic') {
    brand.styles = [...brand.styles, { id: v, allowed: true, chrome: storageGet(CHROME_CACHE) || 'side' }];
    applyStyle(v);
  }
}

// The brand's revision (it changes with the name, the images and the
// default look) is on the address of the logo and the icon, so a new
// picture is fetched, not shown from the browser's copy of the old one.
let brandRevision = '';
const brandListeners = new Set();
export function logoSrc() { return 'logo.png' + (brandRevision ? '?v=' + brandRevision : ''); }
export function onBrandChange(f) { brandListeners.add(f); return () => brandListeners.delete(f); }

// loadBrand reads the name and the default style; no account is needed.
export async function loadBrand() {
  let changed = false;
  try {
    const b = await get('/brand');
    Object.assign(brand, b);
    setProduct(b.name);
    setInstallTheme(b.theme);
    changed = typeof b.rev === 'string' && b.rev !== brandRevision;
    if (typeof b.rev === 'string') brandRevision = b.rev;
  } catch { /* keep the defaults */ }
  applyStyle(currentStyle());
  if (changed) {
    const icon = document.querySelector('link[rel~="icon"]');
    if (icon) icon.setAttribute('href', 'favicon.png?v=' + brandRevision);
    for (const f of brandListeners) f();
  }
}

// loadMyStyle reads the signed-in account's own choice.
export async function loadMyStyle() {
  try {
    const p = await get('/preferences');
    mine = (p && typeof p.style === 'string') ? p.style : '';
    applySkin(p ? p.skin : ''); // a number from the old colour schemes is not a theme: the default is worn
  } catch { mine = ''; }
  applyStyle(currentStyle());
}

export function myStyle() { return mine; }

export function currentStyle() {
  const ok = (id) => id && brand.styles.some(s => s.id === id && s.allowed);
  const pv = previewStyle();
  if (pv && brand.styles.some(s => s.id === pv)) return pv;
  return ok(mine) ? mine : ok(brand.style) ? brand.style : 'classic';
}

// setMyStyle keeps the account's choice ('' to follow the default).
export async function setMyStyle(id) {
  const p = await get('/preferences').catch(() => ({}));
  const next = { ...(p || {}) };
  delete next.user;
  if (id) next.style = id; else delete next.style;
  await put('/preferences', next);
  mine = id;
  applyStyle(currentStyle());
}

// setDefaultStyle changes the installation's default (administrators).
export function defaultChanged(id) {
  brand.style = id;
  applyStyle(currentStyle());
}

// signedOut leaves nothing of the account on the sign-in page: its style,
// its colour theme (also the cached one a reload would wear) and what was
// previewed in this tab.
export function signedOut() {
  mine = '';
  sessionSet(PREVIEW_STYLE, '');
  sessionSet(PREVIEW_LOGO, '');
  sessionSet(PREVIEW_THEME, '');
  applyStyle(currentStyle());
  applySkin('');
}

// setPhone switches the phone view on or off: on a phone the console is
// Classic with a short menu, whatever layout the account chose.
export function setPhone(on) {
  if (phone === on) return;
  phone = on;
  applyStyle(currentStyle());
}

// Colour themes: nineteen, each with a light and a dark variant. The
// installation has one default (a setting, free for everyone); an account
// may wear its own instead (preferences, key "skin", kept under that name
// so stored choices survive). "ocean" follows the device's light or dark
// setting, "ocean.light" and "ocean.dark" fix it. A value that is not a
// theme (an old numbered colour scheme) means the installation's default,
// silently. A theme is a token set laid over the base palette; the status
// colours stay with the base palette.
const SKIN_CACHE = 'unagikuma.skin';
const THEME_CACHE = 'unagikuma.theme.install';
let installTheme = ''; // the installation's colour theme word
let skin = ''; // the account's own theme word; '' wears the installation's
let theme = null; // {id, mode} while a theme is worn
let appliedKeys = [];
let restorePalette = () => {};
// BRAND_THEME is the default Matcha palette the console opens with; its
// word may carry a light or dark mode. Of the nineteen themes three are
// free; the other sixteen are a registration feature: unregistered, one
// is previewed in this tab only.
export const BRAND_THEME = 'brand';
const PREVIEW_THEME = 'unagikuma.preview.theme';
export function previewTheme() { return sessionGet(PREVIEW_THEME) || ''; }
// setPreviewTheme wears a colour theme in this tab without keeping it.
export function setPreviewTheme(word) {
  sessionSet(PREVIEW_THEME, word || '');
  wear();
  for (const f of skinListeners) f(skin);
}
const skinListeners = new Set();
const systemDark = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)') : null;
export function currentSkin() { return skin; }
export function currentTheme() { return theme; }
export function onSkinChange(f) { skinListeners.add(f); return () => skinListeners.delete(f); }
// The base palette the page opened with comes back when no scheme is worn.
export function onPaletteRestore(f) { restorePalette = f; }
export const BASE_PALETTES = new Set([BRAND_THEME, 'country', 'perfume', 'passion']);
// The three free themes of the nineteen; the other sixteen are kept
// with registration and previewed in this tab only without it.
export const FREE_THEMES = new Set(THEMES.filter(x => x.free).map(x => x.id));
export const themeFree = (id) => BASE_PALETTES.has(id) || FREE_THEMES.has(id);
export function parseTheme(v) {
  const m = /^([a-z]+)(?:\.(light|dark))?$/.exec(String(v == null ? '' : v));
  if (!m || (!BASE_PALETTES.has(m[1]) && !THEMES.some(x => x.id === m[1]))) return null;
  return { id: m[1], mode: m[2] || '' };
}
export const themeWord = (id, mode) => id + (mode ? '.' + mode : '');
function setTokens(root, tokens) {
  for (const k of appliedKeys) root.style.removeProperty(k);
  appliedKeys = Object.keys(tokens);
  for (const [k, v] of Object.entries(tokens)) root.style.setProperty(k, v);
}
function paintTheme() {
  const root = document.documentElement;
  const dark = theme.mode ? theme.mode === 'dark' : !!(systemDark && systemDark.matches);
  // A theme of the nineteen brings its own menu colours (see app.css, Look).
  if (BASE_PALETTES.has(theme.id)) delete root.dataset.skin; else root.dataset.skin = theme.id;
  if (theme.id === BRAND_THEME) {
    root.dataset.theme = dark ? 'industrial' : 'calm';
    setTokens(root, {});
    return;
  }
  if (BASE_PALETTES.has(theme.id)) {
    root.dataset.theme = theme.mode === 'dark' ? 'industrial' : theme.id;
    setTokens(root, {});
    return;
  }
  root.dataset.theme = dark ? 'industrial' : 'calm';
  const entry = THEMES.find(x => x.id === theme.id);
  setTokens(root, entry[dark ? 'dark' : 'light']);
}
if (systemDark && systemDark.addEventListener) systemDark.addEventListener('change', () => { if (theme && !theme.mode) paintTheme(); });
// What is worn: the account's own theme if it has one, else the
// installation's, else the stock palette.
function wear() {
  const root = document.documentElement;
  theme = parseTheme(previewTheme()) || parseTheme(skin) || parseTheme(installTheme);
  if (theme) paintTheme();
  else {
    delete root.dataset.skin;
    setTokens(root, {});
    restorePalette();
  }
}
export function applySkin(v) {
  const own = parseTheme(v);
  skin = own ? themeWord(own.id, own.mode) : '';
  wear();
  storageSet(SKIN_CACHE, skin);
  for (const f of skinListeners) f(skin);
  return skin;
}
// The installation's colour theme (set by an administrator, free for all).
export function installThemeOf() { return parseTheme(installTheme); }
export function setInstallTheme(v) {
  installTheme = parseTheme(v) ? String(v) : '';
  storageSet(THEME_CACHE, installTheme);
  wear();
  for (const f of skinListeners) f(skin);
}
// Public pages (the status pages) wear the installation's theme too.
export async function applyPublicTheme() {
  installTheme = storageGet(THEME_CACHE) || '';
  wear();
  try { setInstallTheme((await get('/brand')).theme); } catch { /* keep the cached one */ }
}
export function applyCachedSkin() { installTheme = storageGet(THEME_CACHE) || ''; applySkin(storageGet(SKIN_CACHE)); }
export async function setMySkin(word) {
  applySkin(word);
  const p = await get('/preferences').catch(() => ({}));
  const next = { ...(p || {}) };
  delete next.user;
  if (skin) next.skin = skin; else delete next.skin;
  await put('/preferences', next);
}
// nextTheme is the word for the palette button. The free default cycles
// brand.light -> country -> brand.dark. A colour theme (kept or
// previewed in this tab) toggles light/dark. There is no light/dark
// toggle anywhere: the palette button is the switch.
const DEFAULT_CYCLE = ['brand.light', 'country', 'brand.dark'];
export function nextTheme() {
  const cur = parseTheme(previewTheme()) || parseTheme(skin) || parseTheme(installTheme) || { id: BRAND_THEME, mode: '' };
  if (cur.id === BRAND_THEME || cur.id === 'country') {
    const dark = cur.mode ? cur.mode === 'dark' : !!(systemDark && systemDark.matches);
    const word = cur.id === 'country' ? 'country' : (dark ? 'brand.dark' : 'brand.light');
    return DEFAULT_CYCLE[(DEFAULT_CYCLE.indexOf(word) + 1) % DEFAULT_CYCLE.length];
  }
  const dark = cur.mode ? cur.mode === 'dark' : !!(systemDark && systemDark.matches);
  return themeWord(cur.id, dark ? 'light' : 'dark');
}
// cycleThemeMode is the palette button itself.
export function cycleThemeMode() {
  const word = nextTheme();
  if (parseTheme(previewTheme())) { setPreviewTheme(word); return Promise.resolve(); }
  return setMySkin(word);
}
