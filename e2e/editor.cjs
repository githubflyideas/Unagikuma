// The monitor form in a real browser, against a real server: what a
// person fills in, what is saved, what is said when it is refused.
//
//   go build -o bin/unagikuma ./cmd/unagikuma && node e2e/editor.cjs bin/unagikuma
//
// Needs playwright or playwright-core, and a Chrome or Chromium: the one
// named in CHROME, else Playwright's own, else the installed Chrome.
'use strict';
process.env.NODE_TLS_REJECT_UNAUTHORIZED = '0'; // a scratch server's self-signed certificate
process.removeAllListeners('warning');
const assert = require('node:assert');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
let pw;
try { pw = require('playwright'); } catch { pw = require('playwright-core'); }

const bin = path.resolve(process.argv[2] || 'bin/unagikuma');
const port = Number(process.env.E2E_PORT || 18993);
const base = 'https://127.0.0.1:' + port;
const PASSWORD = 'e2e-password-1';

async function launch() {
  if (process.env.CHROME) return pw.chromium.launch({ executablePath: process.env.CHROME });
  try { return await pw.chromium.launch(); } catch { return pw.chromium.launch({ channel: 'chrome' }); }
}

async function startServer(dir) {
  fs.writeFileSync(path.join(dir, 'monitors.conf'), '$FILE revision=2026010101 interval=1m\n$SET engine.first-round-delay=0s\nlogc IN CHANNEL log\ndefault IN POLICY chain=logc\n' +
    'other IN DNS 10.9.9.9\ndb IN TCP 127.0.0.1:9\ndb2 IN TCP 127.0.0.1:9 title="Second database"\n');
  const log = fs.openSync(path.join(dir, 'log'), 'w');
  const child = spawn(bin, ['server', '--data', dir, '--listen', '127.0.0.1:' + port], { stdio: ['ignore', log, log] });
  for (let i = 0; i < 100; i++) {
    try { if ((await fetch(base + '/healthz')).ok) return child; } catch { /* not up yet */ }
    await new Promise((r) => setTimeout(r, 100));
  }
  child.kill();
  throw new Error('the server did not start:\n' + fs.readFileSync(path.join(dir, 'log'), 'utf8'));
}

(async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'unagikuma-e2e-'));
  const web = http.createServer((q, r) => r.end('{"status":"up","queue":12}')).listen(0, '127.0.0.1');
  await new Promise((r) => web.once('listening', r));
  const site = '127.0.0.1:' + web.address().port;
  const server = await startServer(dir);
  const browser = await launch();
  let failed = 0;
  try {
    const page = await (await browser.newContext({ viewport: { width: 1440, height: 1000 }, ignoreHTTPSErrors: true, locale: 'en-US' })).newPage();
    page.setDefaultTimeout(5000);
    const broken = [];
    page.on('pageerror', (e) => broken.push(e.message));
    await page.goto(base + '/');
    const r = await page.evaluate(async (password) => (await fetch('api/v1/setup', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ username: 'admin', password }) })).status, PASSWORD);
    assert.equal(r, 200, 'setup');
    await page.reload(); // signed in now

    const opt = (k) => page.locator(`form.card [data-opt~="${k}"]`);
    const fill = (k, v) => opt(k).locator('input').first().fill(v);
    const open = (id) => page.locator(`details[data-section=${id}] > summary`).click();
    const ready = () => page.waitForSelector('form.card [data-opt=name]');
    const add = async (type) => {
      await page.goto(base + '/#/monitors');
      await page.waitForSelector('.mon-table');
      await page.goto(base + '/#/monitors/new');
      await ready();
      await page.selectOption('form.card select', type);
    };
    const edit = async (name) => { await page.goto(base + '/#/monitors'); await page.goto(base + '/#/monitors/' + name + '/edit'); await ready(); };
    const save = () => page.click('form.card button.primary');
    const saved = async (name) => {
      await page.waitForFunction((n) => location.hash === '#/monitors/' + encodeURIComponent(n), name);
      return page.evaluate(async (n) => (await (await fetch('api/v1/monitors/' + encodeURIComponent(n))).json()).opts, name);
    };
    const refused = async (k, text) => {
      await opt(k).locator('.err-text').waitFor();
      assert.match(await opt(k).locator('.err-text').innerText(), text);
    };
    const step = async (name, f) => {
      if (failed > 2) return; // the rest would only wait for the same thing
      try { await f(); console.log('ok   ' + name); } catch (e) { failed++; console.log('FAIL ' + name + '\n     ' + e.message.split('\n').slice(0, 4).join('\n     ')); }
    };

    await step('a missing credential is said at its field, and nothing about another monitor', async () => {
      await add('RADIUS');
      await fill('target', '10.0.0.5');
      await save();
      await refused('secret', /is required/);
      assert.doesNotMatch(await page.locator('form.card').innerText(), /reflection/);
    });
    await step('a credential is masked, saved encrypted, and never shown again', async () => {
      const box = opt('secret').locator('input');
      assert.equal(await box.getAttribute('type'), 'password');
      await box.fill('s3cr3t-value');
      await save();
      assert.match((await saved('10.0.0.5')).secret, /^\$\{secret:mon_/);
      assert.doesNotMatch(fs.readFileSync(path.join(dir, 'monitors.conf'), 'utf8'), /s3cr3t-value/);
      await edit('10.0.0.5');
      assert.match(await opt('secret').innerText(), /Stored encrypted/);
      assert.equal(await opt('secret').locator('input').count(), 0);
    });
    await step('saving again keeps the credential', async () => {
      await open('timing');
      await fill('timeout', '3');
      await save();
      const o = await saved('10.0.0.5');
      assert.equal(o.timeout, '3s');
      assert.match(o.secret, /^\$\{secret:mon_/);
    });
    await step('SNMP shows what its version needs', async () => {
      await add('SNMP');
      await fill('target', '10.0.0.2');
      assert.equal(await opt('user').count(), 0);
      await opt('version').locator('select').selectOption('3');
      assert.equal(await opt('community').count(), 0);
      await fill('user', 'monitor');
      await opt('auth').locator('select').selectOption('sha256');
      await fill('auth-pass', 'short');
      await save();
      await refused('auth-pass', /at least 8/);
      await fill('auth-pass', 'long-enough');
      await opt('port').locator('select').first().selectOption('port');
      await opt('port').locator('input').fill('Gi0/1');
      await save();
      const o = await saved('10.0.0.2');
      assert.equal(o.port, 'Gi0/1');
      assert.equal(o.auth, 'sha256');
    });
    await step('going back to version 2c takes the user and passwords along', async () => {
      await edit('10.0.0.2');
      await opt('version').locator('select').selectOption('2c');
      await save();
      const o = await saved('10.0.0.2');
      for (const k of ['user', 'auth', 'auth-pass']) assert.equal(o[k], undefined, k);
      assert.equal(o.port, 'Gi0/1');
    });
    await step('an HTTP request: method, body, sign-in, header, a limit out of range', async () => {
      await add('HTTP');
      await fill('target', 'http://' + site + '/x');
      await fill('name', 'web');
      await open('connect');
      assert.equal(await opt('body').count(), 0, 'a GET has no body');
      await opt('method').locator('select').selectOption('POST');
      await opt('body').locator('textarea').fill('{\n  "a": 1\n}');
      await opt('basic').locator('select').selectOption('basic');
      await opt('basic').locator('input').first().fill('bob');
      await opt('basic').locator('input[type=password]').fill('pass:word');
      await opt('header.Authorization').locator('button').click();
      await opt('header.Authorization').locator('input').first().fill('X-Api-Key');
      await opt('header.Authorization').locator('input[type=password]').fill('key-1');
      await fill('max-redirects', '99');
      await save();
      await refused('max-redirects', /from 0 to 10/);
      await fill('max-redirects', '2');
      await save();
      const o = await saved('web');
      assert.match(o.basic, /^\$\{secret:mon_/);
      assert.match(o['header.x-api-key'], /^\$\{secret:mon_/);
      assert.equal(o.body, '{ "a": 1 }');
      assert.equal(o['max-redirects'], '2');
    });
    await step('a closed section names what is set in it', async () => {
      await edit('web');
      assert.match(await page.locator('details[data-section=connect] > summary').innerText(), /Request method.*Request headers/);
      assert.match(await page.locator('details[data-section=timing] > summary').innerText(), /Default settings/);
    });
    await step('members are picked; one name does not get in the way of a longer one', async () => {
      await add('COMPOSITE');
      await fill('name', 'databases');
      const box = opt('members').locator('input');
      await box.pressSequentially('db2');
      await box.press('Enter');
      await box.pressSequentially('db');
      await box.press('Enter');
      await save();
      assert.equal((await saved('databases')).members, 'db2,db');
    });
    await step('a limit on packet loss', async () => {
      await add('PING');
      await fill('target', '127.0.0.1');
      await fill('name', 'loop');
      await open('judge');
      await opt('value').locator('select').selectOption('loss');
      await opt('warn').locator('.rule-val').fill('20%');
      await save();
      assert.equal((await saved('loop')).warn, '20%');
    });
    await step('a target of the wrong kind is said at the target', async () => {
      await add('DOMAIN');
      await fill('target', 'nodot');
      await save();
      await refused('target', /example\.com/);
    });
    await step('an option the form has no field for survives an edit', async () => {
      await add('TCP');
      await fill('target', '127.0.0.1');
      await fill('name', 'rack');
      await open('other');
      await page.locator('details[data-section=other] button').last().click();
      const row = page.locator('details[data-section=other] .hdr-row input');
      await row.nth(0).fill('device');
      await row.nth(1).fill('rack7');
      await save();
      await saved('rack');
      await edit('rack');
      await save();
      assert.equal((await saved('rack')).device, 'rack7');
    });
    await step('test now runs with a credential that is not saved yet', async () => {
      await add('REDIS');
      await fill('target', '127.0.0.1');
      await fill('password', 'not-saved');
      await page.locator('form.card button.btn', { hasText: 'Test now' }).click();
      await page.locator('form.card .banner').first().waitFor();
    });
    assert.deepEqual(broken, [], 'errors on the page');
  } finally {
    await browser.close();
    server.kill();
    web.close();
    await new Promise((r) => setTimeout(r, 300));
    fs.rmSync(dir, { recursive: true, force: true });
  }
  if (failed) { console.log(failed + ' failed'); process.exit(1); }
  console.log('e2e: ok');
})().catch((e) => { console.error(e); process.exit(1); });
