// Styles and branding: the console's layout (classic, office, ...), the
// installation's default for it, each account's own choice, and the
// product name to show.
import { get, put } from './api.js';
import { setProduct } from './ui.js';
import { storageGet, storageSet, sessionGet, sessionSet } from './storage.js';
import { SKINS } from './skins.js';
import { THEMES } from './themes.js';

const CACHE = 'unagikuma.style';
export const brand = { name: 'Unagikuma', style: 'classic', styles: [{ id: 'classic', allowed: true }] };
let mine = ''; // the account's choice; '' follows the default
let loaded = () => {};
let phone = false; // a phone always shows Classic

// A logo can be looked at without being kept: it lives in this tab only
// (session storage), is never sent to the server and never cached.
const PREVIEW_LOGO = 'unagikuma.preview.logo';
const previewListeners = new Set();
export const PREVIEW_LOGO_MAX = 200 * 1024;
export function onPreviewChange(f) { previewListeners.add(f); return () => previewListeners.delete(f); }
export function previewLogo() {
  const v = sessionGet(PREVIEW_LOGO) || '';
  return /^data:image\/(png|jpeg|gif);base64,[A-Za-z0-9+/=]+$/.test(v) && v.length <= PREVIEW_LOGO_MAX * 2 ? v : '';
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
export function onStyleLoaded(f) { loaded = f; }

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
  const known = brand.styles.find(s => s.id === id && s.allowed);
  if (!known) id = 'classic';
  storage(id);
  if (phone) id = 'classic';
  let link = document.getElementById('ui-style');
  if (id === 'classic') {
    if (link) link.remove();
    setTimeout(() => loaded(), 0);
  } else {
    const href = 'styles/' + id + '/style.css';
    if (!link) {
      link = document.createElement('link');
      link.id = 'ui-style';
      link.rel = 'stylesheet';
      document.head.appendChild(link);
    }
    if (link.getAttribute('href') !== href) {
      link.onload = () => loaded();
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

// loadBrand reads the name and the default style; no account is needed.
export async function loadBrand() {
  try {
    const b = await get('/brand');
    Object.assign(brand, b);
    setProduct(b.name);
    setInstallTheme(b.theme);
  } catch { /* keep the defaults */ }
  applyStyle(currentStyle());
}

// loadMyStyle reads the signed-in account's own choice.
export async function loadMyStyle() {
  try {
    const p = await get('/preferences');
    mine = (p && typeof p.style === 'string') ? p.style : '';
    if (p && p.skin !== undefined) applySkin(p.skin);
  } catch { mine = ''; }
  applyStyle(currentStyle());
}

export function myStyle() { return mine; }

export function currentStyle() {
  const ok = (id) => id && brand.styles.some(s => s.id === id && s.allowed);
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

export function signedOut() {
  mine = '';
  sessionSet(PREVIEW_LOGO, '');
  applyStyle(currentStyle());
}

// setPhone switches the phone view on or off: on a phone the console is
// Classic with a short menu, whatever layout the account chose.
export function setPhone(on) {
  if (phone === on) return;
  phone = on;
  applyStyle(currentStyle());
}

// Colour schemes. The choice follows the account (preferences, key "skin")
// and is cached locally so it applies without a flash. It is either one of
// the numbered schemes (a number: 0 = the named palettes) or one of the
// sixteen themes: "ocean" follows the device's light or dark setting,
// "ocean.light" and "ocean.dark" fix it. Both are token sets laid over the
// base palette; the status colours stay with the base palette.
const SKIN_CACHE = 'unagikuma.skin';
const THEME_CACHE = 'unagikuma.theme.install';
let installTheme = ''; // the installation's colour theme word
let skin = 0; // a number, or the theme's stored word
let theme = null; // {id, mode} while a theme is worn
let appliedKeys = [];
let restorePalette = () => {};
const skinListeners = new Set();
const systemDark = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)') : null;
export function currentSkin() { return skin; }
export function currentTheme() { return theme; }
export function onSkinChange(f) { skinListeners.add(f); return () => skinListeners.delete(f); }
// The base palette the page opened with comes back when no scheme is worn.
export function onPaletteRestore(f) { restorePalette = f; }
export function parseTheme(v) {
  const m = /^([a-z]+)(?:\.(light|dark))?$/.exec(String(v == null ? '' : v));
  if (!m || !THEMES.some(x => x.id === m[1])) return null;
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
  const entry = THEMES.find(x => x.id === theme.id);
  const dark = theme.mode ? theme.mode === 'dark' : !!(systemDark && systemDark.matches);
  root.dataset.theme = dark ? 'industrial' : 'calm';
  setTokens(root, entry[dark ? 'dark' : 'light']);
}
if (systemDark && systemDark.addEventListener) systemDark.addEventListener('change', () => { if (theme && !theme.mode) paintTheme(); });
// What is worn: the account's own scheme (a number or a theme word) if it
// has one, else the installation's colour theme, else the stock palette.
function wear() {
  const root = document.documentElement;
  const entry = typeof skin === 'number' && skin ? SKINS.find(x => x.n === skin) || null : null;
  theme = typeof skin === 'string' ? parseTheme(skin) : null;
  if (!theme && !entry) theme = parseTheme(installTheme);
  if (theme) paintTheme();
  else if (entry) {
    root.dataset.theme = entry.dark ? 'industrial' : 'calm';
    setTokens(root, entry.tokens);
  } else {
    setTokens(root, {});
    restorePalette();
  }
}
export function applySkin(v) {
  const own = parseTheme(v);
  const n = Number(v);
  const entry = !own && v !== '' && v != null && Number.isInteger(n) ? SKINS.find(x => x.n === n) || null : null;
  skin = own ? themeWord(own.id, own.mode) : entry ? n : 0;
  wear();
  storageSet(SKIN_CACHE, skin ? String(skin) : '');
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
export async function setMySkin(n) {
  applySkin(n);
  const p = await get('/preferences').catch(() => ({}));
  const next = { ...(p || {}) };
  delete next.user;
  if (skin) next.skin = String(skin); else delete next.skin;
  await put('/preferences', next);
}
