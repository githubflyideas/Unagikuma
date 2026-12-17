// The CSRF retry in web/ui/js/api.js, with fetch stubbed: a write refused
// with csrf_invalid (the token went stale; the handler never ran) is sent
// once more with the refreshed token, and no other 403 is ever replayed.
import assert from 'node:assert';
import { api, authFetch, onUnauthorized, setCSRF } from '../web/ui/js/api.js';

const json = (status, body) => new Response(JSON.stringify(body),
  { status, headers: { 'Content-Type': 'application/json' } });

let calls;
function stub(handler) {
  calls = [];
  globalThis.fetch = async (url, opt = {}) => {
    calls.push({ url, method: opt.method || 'GET', csrf: (opt.headers || {})['X-Unagikuma-CSRF'] });
    return handler(url, opt);
  };
}

// api(): stale token, refresh, one retry with the new token.
setCSRF('old');
stub((url, opt) => {
  if (url === 'api/v1/session') return json(200, { csrf: 'new' });
  return opt.headers['X-Unagikuma-CSRF'] === 'new'
    ? json(200, { ok: true })
    : json(403, { code: 'csrf_invalid', message: 'missing or wrong CSRF token' });
});
assert.deepEqual(await api('POST', '/things', { a: 1 }), { ok: true });
assert.deepEqual(calls.map((c) => c.method + ' ' + c.url + ' ' + c.csrf), [
  'POST api/v1/things old',
  'GET api/v1/session undefined',
  'POST api/v1/things new',
]);

// api(): a role/group 403 is not replayed.
setCSRF('old');
stub(() => json(403, { code: 'forbidden', message: 'only administrators' }));
await assert.rejects(api('POST', '/things', {}), (e) => e.status === 403 && e.code === 'forbidden');
assert.equal(calls.length, 1);

// api(): csrf_invalid twice stops after the one retry.
setCSRF('old');
stub((url) => url === 'api/v1/session'
  ? json(200, { csrf: 'new' })
  : json(403, { code: 'csrf_invalid', message: 'missing or wrong CSRF token' }));
await assert.rejects(api('POST', '/things', {}), (e) => e.code === 'csrf_invalid');
assert.equal(calls.filter((c) => c.method === 'POST').length, 2);

// authFetch(): the file-moving calls get the same single retry.
setCSRF('old');
stub((url, opt) => {
  if (url === 'api/v1/session') return json(200, { csrf: 'new' });
  return opt.headers['X-Unagikuma-CSRF'] === 'new'
    ? json(200, { ok: true })
    : json(403, { code: 'csrf_invalid', message: 'missing or wrong CSRF token' });
});
const r = await authFetch('api/v1/license', { method: 'PUT', body: 'x' });
assert.equal(r.status, 200);
assert.equal(calls.filter((c) => c.method === 'PUT').length, 2);

// authFetch(): a non-CSRF 403 is returned as-is, not replayed.
setCSRF('old');
stub(() => json(403, { code: 'registration_required', message: 'register first' }));
const r2 = await authFetch('api/v1/backup', { method: 'POST', body: '{}' });
assert.equal(r2.status, 403);
assert.equal(calls.length, 1);

// api(): several writes refused at once with the same stale token share one
// refresh, and every one of them is sent again with the new token.
setCSRF('old');
stub(async (url, opt) => {
  if (url === 'api/v1/session') {
    await new Promise((r) => setTimeout(r, 20));
    return json(200, { csrf: 'new' });
  }
  return opt.headers['X-Unagikuma-CSRF'] === 'new'
    ? json(200, { ok: true })
    : json(403, { code: 'csrf_invalid', message: 'missing or wrong CSRF token' });
});
const many = await Promise.allSettled([1, 2, 3].map((n) => api('POST', '/things', { n })));
assert.deepEqual(many.map((m) => m.status), ['fulfilled', 'fulfilled', 'fulfilled']);
assert.equal(calls.filter((c) => c.url === 'api/v1/session').length, 1);
assert.equal(calls.filter((c) => c.method === 'POST' && c.csrf === 'new').length, 3);

// A write that went out after another request already refreshed the token
// is retried with that token, without asking for it again.
setCSRF('old');
stub((url, opt) => {
  if (url === 'api/v1/session') return json(200, { csrf: 'new' });
  return opt.headers['X-Unagikuma-CSRF'] === 'new'
    ? json(200, { ok: true })
    : json(403, { code: 'csrf_invalid', message: 'missing or wrong CSRF token' });
});
const late = api('POST', '/late', {});
setCSRF('new');
assert.deepEqual(await late, { ok: true });
assert.equal(calls.filter((c) => c.url === 'api/v1/session').length, 0);

// Signing out with a stale token is retried like any other write (only
// signing in, which has no session yet, is not).
setCSRF('old');
stub((url, opt) => {
  if (url === 'api/v1/session' && opt.method !== 'DELETE') return json(200, { csrf: 'new' });
  return opt.headers['X-Unagikuma-CSRF'] === 'new'
    ? json(200, { ok: true })
    : json(403, { code: 'csrf_invalid', message: 'missing or wrong CSRF token' });
});
assert.deepEqual(await api('DELETE', '/session'), { ok: true });
setCSRF('old');
stub(() => json(403, { code: 'csrf_invalid', message: 'missing or wrong CSRF token' }));
await assert.rejects(api('POST', '/session', { user: 'a', password: 'b' }), (e) => e.code === 'csrf_invalid');
assert.equal(calls.length, 1);

// authFetch(): a lost session (401) on a file-moving call signs the page
// out, as api() does.
let lost = null;
onUnauthorized((e) => { lost = e; });
setCSRF('old');
stub(() => json(401, { code: 'unauthorized', message: 'sign in' }));
const r3 = await authFetch('api/v1/backup', { method: 'POST', body: '{}' });
assert.equal(r3.status, 401);
assert.ok(lost && lost.status === 401, 'authFetch 401 did not reach onUnauthorized');
onUnauthorized(null);

console.log('api-csrf: ok');
