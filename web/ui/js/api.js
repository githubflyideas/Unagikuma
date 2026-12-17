// REST client. Writes carry the session's CSRF token.
import { currentLang } from './i18n.js';
let csrf = '';
let onAuthLost = null;

export function setCSRF(v) { csrf = v || ''; }

// The signed-in account: groups is set for an account limited to some
// monitor groups,
// who works within them (the menu and pages show only what they own).
export const me = { groups: null };
export function setMe(s) {
  me.groups = (s && s.groups) || null;
  me.role = (s && s.role) || '';
  me.version = (s && s.version) || '';
  me.registered = !!(s && s.registered);
  me.cluster = !!(s && s.cluster);
  // A node of a cluster: the shared configuration is changed on the master.
  me.member = !!(s && s.member);
  me.masterURL = (s && s.master_url) || '';
  me.masterName = (s && s.master_name) || '';
}
export function getCSRF() { return csrf; }
export function onUnauthorized(f) { onAuthLost = f; }

export class ApiError extends Error {
  constructor(status, body) {
    super((body && body.message) || 'HTTP ' + status);
    this.status = status;
    this.code = body && body.code;
    this.body = body || {};
  }
}

// The session's CSRF token changes when the session is renewed (another
// tab signed in again, the server restarted): a write then fails with
// csrf_invalid although the user is signed in. That refusal happens
// before the handler runs, so nothing was applied and the same request
// may be sent once more with the fresh token. Any other 403 (role,
// group, licence) is never retried: replaying a non-idempotent request
// on a guess could apply it twice.
//
// refreshCSRF(used) says whether a request sent with the token used may go
// again: yes when the token has changed since (another request already
// fetched it), or when a fresh one fetched now differs. Requests refused
// at the same time share one fetch.
let csrfRefresh = null;
async function refreshCSRF(used) {
  if (csrf && csrf !== used) return true;
  if (!csrfRefresh) {
    csrfRefresh = (async () => {
      try {
        const r = await fetch('api/v1/session', { credentials: 'same-origin' });
        if (!r.ok) return;
        const s = await r.json();
        if (s && s.csrf) csrf = s.csrf;
      } catch { /* keep the old token; the original error stands */ }
    })().finally(() => { csrfRefresh = null; });
  }
  await csrfRefresh;
  return !!csrf && csrf !== used;
}

const isWrite = (method) => method !== 'GET' && method !== 'HEAD';
// Signing in has no session yet, so no token to refresh.
const isSignIn = (method, path) => method === 'POST' && (path === '/session' || path === '/session/2fa');

// authFetch is fetch with the session's CSRF header and the one
// csrf_invalid retry, for the calls that move files (import, backup,
// licence) instead of JSON.
export async function authFetch(url, opt = {}) {
  const method = (opt.method || 'GET').toUpperCase();
  const build = () => {
    const headers = { 'Accept-Language': currentLang(), ...(opt.headers || {}) };
    if (isWrite(method) && csrf) headers['X-Unagikuma-CSRF'] = csrf;
    return { ...opt, method, credentials: 'same-origin', headers };
  };
  const used = csrf;
  let r = await fetch(url, build());
  if (r.status === 403 && isWrite(method)) {
    const code = await r.clone().json().then((b) => b && b.code, () => '');
    if (code === 'csrf_invalid' && await refreshCSRF(used)) r = await fetch(url, build());
  }
  if (r.status === 401 && onAuthLost) {
    const b = await r.clone().json().catch(() => ({}));
    onAuthLost(new ApiError(401, b));
  }
  return r;
}

export async function api(method, path, body, headers, retried) {
  // Errors come back in the console's language, not the browser's.
  const opt = { method, headers: { 'Accept-Language': currentLang(), ...(headers || {}) }, credentials: 'same-origin' };
  if (body instanceof Blob) {
    // A file goes as it is (an uploaded image).
    opt.body = body;
  } else if (body !== undefined) {
    opt.headers['Content-Type'] = 'application/json';
    opt.body = JSON.stringify(body);
  }
  const used = csrf;
  if (isWrite(method) && used) opt.headers['X-Unagikuma-CSRF'] = used;
  let r;
  try {
    r = await fetch('api/v1' + path, opt);
  } catch (e) {
    throw new ApiError(0, { code: 'network', message: e.message });
  }
  if (r.status === 204) return null;
  const ct = r.headers.get('content-type') || '';
  const data = ct.includes('json') ? await r.json() : await r.text();
  if (!r.ok) {
    if (!retried && r.status === 403 && isWrite(method) && !isSignIn(method, path) &&
        typeof data === 'object' && data.code === 'csrf_invalid' && await refreshCSRF(used)) {
      return api(method, path, body, headers, true);
    }
    const err = new ApiError(r.status, typeof data === 'object' ? data : { message: String(data).slice(0, 200) });
    if (r.status === 401 && onAuthLost && !path.startsWith('/session') && !path.startsWith('/setup')) onAuthLost(err);
    throw err;
  }
  return data;
}

export const get = (p) => api('GET', p);
// listOf reads a list endpoint: every list answers {"items": [...]}.
export const listOf = (p) => get(p).then((r) => r.items);
export const post = (p, b, h) => api('POST', p, b === undefined ? {} : b, h);
export const put = (p, b, h) => api('PUT', p, b, h);
export const del = (p, h) => api('DELETE', p, undefined, h);

// ifMatch sends a record's etag back so a save fails instead of
// overwriting what someone else changed in the meantime.
export const ifMatch = (etag) => (etag ? { 'If-Match': etag } : undefined);

export function qs(params) {
  const u = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== null && v !== '') u.set(k, v);
  const s = u.toString();
  return s ? '?' + s : '';
}

// newKey is an Idempotency-Key for one create: retrying it (double click,
// lost answer) cannot add the record twice. getRandomValues also works
// over plain HTTP, unlike randomUUID.
export function newKey() {
  const b = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');
}
