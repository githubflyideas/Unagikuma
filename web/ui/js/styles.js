// Styles and branding: the console's layout (classic, office, ...), the
// installation's default for it, each account's own choice, and the
// product name to show.
import { get, put } from './api.js';
import { setProduct } from './ui.js';
import { storageGet, storageSet, sessionGet, sessionSet } from './storage.js';
import { SKINS } from './skins.js';

const CACHE = 'unagikuma.style';
export const brand = { name: 'Unagikuma', style: 'classic', styles: [{ id: 'classic', allowed: true }] };
let mine = ''; // the account's choice; '' follows the default
let loaded = () => {};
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
  const known = brand.styles.find(s => s.id === id && (s.allowed || id === previewStyle()));
  if (!known) id = 'classic';
  if (id === previewStyle() && !brand.styles.find(s => s.id === id && s.allowed)) { /* a preview is not remembered */ } else storage(id);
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

export function signedOut() {
  mine = '';
  sessionSet(PREVIEW_STYLE, '');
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

// Numbered colour schemes (selection experiment): 0 = named palettes,
// a generated token set applied over the base palette. The choice follows
// the account (preferences), cached locally so it applies without a flash.
const SKIN_CACHE = 'unagikuma.skin';
let skin = 0;
const skinListeners = new Set();
export function currentSkin() { return skin; }
export function onSkinChange(f) { skinListeners.add(f); return () => skinListeners.delete(f); }
export function applySkin(n) {
  n = Number(n);
  const entry = Number.isInteger(n) ? SKINS.find(x => x.n === n) || null : null;
  skin = entry ? n : 0;
  const root = document.documentElement;
  if (entry) {
    root.dataset.theme = entry.dark ? 'industrial' : 'calm';
    for (const [k, v] of Object.entries(entry.tokens)) root.style.setProperty(k, v);
  } else {
    for (const k of Object.keys(SKINS[0].tokens)) root.style.removeProperty(k);
  }
  storageSet(SKIN_CACHE, skin ? String(skin) : '');
  for (const f of skinListeners) f(skin);
  return skin;
}
export function applyCachedSkin() { applySkin(storageGet(SKIN_CACHE)); }
export async function setMySkin(n) {
  applySkin(n);
  const p = await get('/preferences').catch(() => ({}));
  const next = { ...(p || {}) };
  delete next.user;
  if (skin) next.skin = String(skin); else delete next.skin;
  await put('/preferences', next);
}
