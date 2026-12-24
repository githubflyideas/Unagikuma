// The channel form in a real browser, against a real server and stand-ins
// for the services: what is asked for first, what a failed test says, what
// becomes of a channel whose service has ended.
//
//   go build -o bin/unagikuma ./cmd/unagikuma && node e2e/channels.cjs bin/unagikuma
//
// Needs the same browser as editor.cjs.
'use strict';
const assert = require('node:assert');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const { base, run, fail } = require('./lib.cjs');

const CONF = '$FILE revision=2026010101 interval=1m\n$SET engine.first-round-delay=0s\n' +
  'old IN CHANNEL webhook preset=opsgenie api-key=k region=eu\nlogc IN CHANNEL log\ndefault IN POLICY chain=logc\ndb IN TCP 127.0.0.1:9\n';

(async () => {
  // One stand-in for every service: the path says how it answers.
  const seen = [];
  const web = http.createServer((q, r) => {
    let b = '';
    q.on('data', (d) => { b += d; });
    q.on('end', () => {
      seen.push(q.url + ' ' + b);
      const say = (status, text) => { r.statusCode = status; r.end(text); };
      if (q.url.startsWith('/wrong')) return say(401, '{"error":"Unauthorized","errorDescription":"you need to provide a valid access token"}');
      if (q.url.startsWith('/busy')) return say(503, 'try later');
      if (b.includes('222')) return say(400, '{"message":"number not found"}');
      return say(200, '{"id":1}');
    });
  }).listen(0, '127.0.0.1');
  await new Promise((r) => web.once('listening', r));
  const service = 'http://127.0.0.1:' + web.address().port;

  await run(CONF, async ({ page, step, dir }) => {
    const form = page.locator('.modal form');
    const field = (label) => form.locator('.field', { has: page.locator('label', { hasText: new RegExp('^' + label + '$') }) }).locator('input, select, textarea').first();
    const list = async () => { await page.goto(base + '/#/monitors'); await page.goto(base + '/#/alerts/channels'); await page.waitForSelector('.tbl'); };
    const add = async (kind, name) => {
      await list();
      await page.getByRole('button', { name: 'Add channel' }).click();
      await form.locator('select').first().selectOption(kind);
      await field('Name').fill(name);
    };
    const test = async () => {
      await form.getByRole('button', { name: 'Send test' }).click();
      const b = form.locator('.banner:not(.info)').last();
      await b.waitFor();
      return b;
    };

    await step('what must be filled in comes first, the rest is closed', async () => {
      await add('webhook:ntfy', 'x1');
      const req = await form.locator('.field input, .field select, .field textarea').evaluateAll((els) => els.filter((e) => e.offsetParent && !e.closest('.two')).map((e) => e.required));
      assert.ok(req.length > 1 && req[0], 'the first field is not a required one: ' + req);
      assert.ok(!req.join().includes('false,true'), 'an optional field stands before a required one: ' + req);
      assert.equal(await form.locator('details[open]').count(), 0);
    });
    await step('every service says where its values come from', async () => {
      await add('webhook:gotify', 'x2');
      const a = form.locator('.ch-docs a');
      assert.match(await a.getAttribute('href'), /^https:\/\/gotify\.net\//);
      assert.match(await a.getAttribute('rel'), /noopener/);
      assert.ok(await field('Server').getAttribute('placeholder'));
    });
    await step('a wrong key is named, with what to do and the answer of the service', async () => {
      await add('webhook:gotify', 'push');
      await field('Server').fill(service + '/wrong');
      await field('Token').fill('AbC');
      const b = await test();
      assert.equal(await b.locator('[data-cause]').getAttribute('data-cause'), 'credentials');
      assert.match(await b.innerText(), /Copy the key, token or password/);
      assert.match(await b.innerText(), /HTTP 401/);
    });
    await step('a service that is down is not taken for a wrong key', async () => {
      await field('Server').fill(service + '/busy');
      const b = await test();
      await page.waitForFunction(() => document.querySelector('[data-cause=service]'));
      assert.match(await b.innerText(), /tried again automatically/);
    });
    await step('a test that was accepted asks to check the arrival, and the channel is saved', async () => {
      await field('Server').fill(service);
      await form.getByRole('button', { name: 'Send test' }).click();
      await form.locator('.banner.ok').waitFor();
      assert.match(await form.locator('.banner.ok').innerText(), /Check that it has arrived/);
      await form.getByRole('button', { name: 'Save' }).click();
      await page.locator('.tbl tr', { hasText: 'push' }).waitFor();
      assert.doesNotMatch(fs.readFileSync(path.join(dir, 'monitors.conf'), 'utf8'), /AbC/);
    });
    await step('a list of recipients is sent one by one, and who did not get it is named', async () => {
      await add('webhook:waha', 'wa');
      await field('Server').fill(service);
      await field('To').fill('111@c.us, 222@c.us, 333@c.us');
      seen.length = 0;
      await form.getByRole('button', { name: 'Send test' }).click();
      const b = form.locator('.banner.warning');
      await b.waitFor();
      assert.equal(seen.length, 3);
      assert.match(await b.innerText(), /1 of 3 .*222@c\.us/s);
    });
    await step('a service that accepts any key is said to do so', async () => {
      await add('webhook:pagerduty', 'x3');
      assert.match(await form.locator('.banner.info').innerText(), /even if the key is wrong/);
    });
    await step('an option set in a closed section shows on its line', async () => {
      await add('webhook:gotify', 'x4');
      const sec = form.locator('details[data-section=message]');
      await sec.locator('summary').click();
      await sec.locator('textarea').fill('{{.Name}}');
      await sec.locator('summary').click();
      assert.match(await sec.locator('.opt-set').innerText(), /template/i);
    });
    await step('a channel of a service that has ended is marked, explained and cannot be saved', async () => {
      await list();
      const row = page.locator('.tbl tr', { hasText: 'old' });
      assert.match(await row.innerText(), /discontinued/);
      assert.match(await row.innerText(), /opsgenie/);
      await row.getByRole('button', { name: 'Details' }).click();
      const box = page.locator('.modal');
      assert.match(await box.innerText(), /Add another channel and delete this one[\s\S]*Jira Service Management/);
      assert.equal(await box.locator('input, select').count(), 0);
      await page.keyboard.press('Escape');
      await list();
      await page.getByRole('button', { name: 'Add channel' }).click();
      assert.equal(await form.locator('option[value="webhook:opsgenie"], option[value="webhook:lunasea"]').count(), 0);
    });
  });
  web.close();
})().catch(fail);
