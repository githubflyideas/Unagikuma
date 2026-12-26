// The monitor form in a real browser, against a real server: what a
// person fills in, what is saved, what is said when it is refused.
//
//   go build -o bin/unagikuma ./cmd/unagikuma && node e2e/editor.cjs bin/unagikuma
//
// Needs playwright or playwright-core, and a Chrome or Chromium: the one
// named in CHROME, else Playwright's own, else the installed Chrome.
'use strict';
const assert = require('node:assert');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const { base, run, fail } = require('./lib.cjs');

const CONF = '$FILE revision=2026010101 interval=1m\n$SET engine.first-round-delay=0s\nlogc IN CHANNEL log\ndefault IN POLICY chain=logc\n' +
  'other IN DNS 10.9.9.9\ndb IN TCP 127.0.0.1:9\ndb2 IN TCP 127.0.0.1:9 title="Second database"\n';

(async () => {
  const web = http.createServer((q, r) => r.end('{"status":"up","queue":12}')).listen(0, '127.0.0.1');
  await new Promise((r) => web.once('listening', r));
  const site = '127.0.0.1:' + web.address().port;
  await run(CONF, async ({ page, step, dir }) => {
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
    await step('who is not an administrator is told what of it can be changed', async () => {
      const told = page.locator('form.card .banner', { hasText: 'credentials that an administrator saved' });
      assert.equal(await told.count(), 0);
      const as = async (route) => { const r = await route.fetch(); await route.fulfill({ response: r, json: { ...(await r.json()), role: 'operator' } }); };
      await page.route('**/api/v1/session', as);
      await page.reload();
      await edit('10.0.0.5');
      await told.waitFor();
      await edit('other');
      assert.equal(await told.count(), 0);
      await page.unroute('**/api/v1/session', as);
      await page.reload();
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
    await step('a connection address pasted into the target fills the type, the host and the account', async () => {
      await add('HTTP');
      const paste = (text) => opt('target').locator('input').evaluate((el, v) => {
        const data = new DataTransfer();
        data.setData('text', v);
        el.focus();
        el.select();
        el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }));
      }, text);
      await paste('mysql://root:pasted-s3cret@127.0.0.1:3399/app');
      await page.waitForFunction(() => document.querySelector('form.card select').value === 'MYSQL');
      assert.equal(await opt('target').locator('input').inputValue(), '127.0.0.1');
      assert.equal(await opt('password').locator('input').getAttribute('type'), 'password');
      await save();
      const o = await saved('127.0.0.1-3399');
      assert.equal(o.user, 'root');
      assert.equal(o.database, 'app');
      assert.match(o.password, /^\$\{secret:mon_/);
      assert.doesNotMatch(fs.readFileSync(path.join(dir, 'monitors.conf'), 'utf8'), /pasted-s3cret/);
    });
    await step('a token in an address, pasted or typed, is stored encrypted and not in the address', async () => {
      await add('HTTP');
      await opt('target').locator('input').evaluate((el) => {
        const data = new DataTransfer();
        data.setData('text', 'https://ghp_pastedToken@127.0.0.1:9/health');
        el.focus();
        el.select();
        el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }));
      });
      await page.waitForFunction(() => document.querySelector('[data-opt~=target] input').value === 'https://127.0.0.1:9/health');
      await fill('name', 'pasted');
      await save();
      assert.match((await saved('pasted')).basic, /^\$\{secret:mon_/);
      await add('HTTP');
      await fill('target', 'https://ghp_typedToken@127.0.0.1:9/ready');
      await fill('name', 'typed');
      await save();
      assert.match((await saved('typed')).basic, /^\$\{secret:mon_/);
      const conf = fs.readFileSync(path.join(dir, 'monitors.conf'), 'utf8');
      assert.doesNotMatch(conf, /ghp_/);
      assert.match(conf, /https:\/\/127\.0\.0\.1:9\/ready/);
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
    // What each of them is asked, beside the account, and the limit on it.
    for (const [type, asked] of Object.entries({
      ORACLE: { service: 'ORCLPDB1', query: 'SELECT count(*) FROM orders' },
      MSSQL: { database: 'shop', query: 'SELECT count(*) FROM orders' },
      AMQP: { vhost: 'shop', queue: 'orders' },
      KAFKA: { topic: 'orders' },
      MQTT: { topic: 'sensors/1', 'json-path': '$.temperature' },
      MONGODB: { field: 'connections.current' },
    })) {
      await step(`${type}: an account, what is asked, and a limit on the answer`, async () => {
        await add(type);
        await fill('target', '10.7.0.1');
        assert.equal(await opt('password').count(), 0, 'a password without a user');
        await fill('user', 'monitor');
        await fill('password', 's3cr3t-value');
        if (type === 'MONGODB') await page.locator('form.card .field', { hasText: 'Number to read' }).locator('select').selectOption({ index: 1 });
        for (const [k, v] of Object.entries(asked)) await fill(k, v);
        await fill('crit', '> 100');
        await fill('name', 'deep-' + type.toLowerCase());
        await save();
        const o = await saved('deep-' + type.toLowerCase());
        assert.match(o.password, /^\$\{secret:mon_/);
        for (const [k, v] of Object.entries({ user: 'monitor', crit: '> 100', ...asked })) assert.equal(o[k], v, k);
      });
    }
    await step('a round trip is asked for, judged by its time, and gone with its switch', async () => {
      await add('KAFKA');
      await fill('target', '10.7.0.3');
      const names = () => opt('field').locator('option').evaluateAll((l) => l.map((o) => o.value));
      await fill('topic', 'beat');
      assert.ok(!(await names()).includes('roundtrip'), 'a time without a round trip');
      await opt('roundtrip').locator('input').first().check();
      assert.ok((await names()).includes('roundtrip'));
      await fill('message', 'ping');
      await fill('crit', '> 500ms');
      await fill('name', 'beat');
      await save();
      const o = await saved('beat');
      assert.deepEqual([o.topic, o.roundtrip, o.message, o.crit], ['beat', 'yes', 'ping', '> 500ms']);
      await edit('beat');
      await opt('roundtrip').locator('input').first().uncheck();
      assert.equal(await opt('message').count(), 0);
    });
    await step('a query that writes is refused at its field', async () => {
      await add('ORACLE');
      await fill('target', '10.7.0.2');
      await fill('user', 'monitor');
      await fill('password', 's3cr3t-value');
      await fill('query', 'SELECT id FROM orders FOR UPDATE');
      await save();
      await refused('query', /one SELECT that only reads/);
    });
    await step('test now runs with a credential that is not saved yet', async () => {
      await add('REDIS');
      await fill('target', '127.0.0.1');
      await fill('password', 'not-saved');
      await page.locator('form.card button.btn', { hasText: 'Test now' }).click();
      await page.locator('form.card .banner').first().waitFor();
    });
  });
  web.close();
})().catch(fail);
