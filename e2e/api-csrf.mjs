// The CSRF retry in web/ui/js/api.js, with fetch stubbed: a write refused
// with csrf_invalid (the token went stale; the handler never ran) is sent
// once more with the refreshed token, and no other 403 is ever replayed.
import assert from 'node:assert';
import { api, authFetch, setCSRF } from '../web/ui/js/api.js';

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

console.log('api-csrf: ok');
