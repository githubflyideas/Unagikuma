// The problems page when a machine goes away: its services are one row that
// names them all, can be handled as one, and opens to the single problems.
// The overview's side list says the same.
//
//   go build -o bin/unagikuma ./cmd/unagikuma && node e2e/problems.cjs bin/unagikuma
//
// Needs the same browser as editor.cjs.
'use strict';
const assert = require('node:assert');
const http = require('node:http');
const { base, run, fail } = require('./lib.cjs');

const N = 6, IP = '127.0.0.5'; // the machine; the other one is 127.0.0.6

(async () => {
  let gone = true;
  const answer = (q, r) => { r.statusCode = gone ? 503 : 200; r.end('ok'); };
  const web = http.createServer(answer).listen(0, IP);
  await new Promise((r) => web.once('listening', r));
  const port = web.address().port;
  const other = http.createServer(answer).listen(port, '127.0.0.6');
  await new Promise((r) => other.once('listening', r));
  const names = Array.from({ length: N }, (_, i) => `Service ${i + 1}`);
  const conf = '$FILE revision=2026010101 interval=3s retry=1s timeout=1s attempts=1\n$SET engine.first-round-delay=0s notify.group-wait=1s\nlogc IN CHANNEL log\ndefault IN POLICY chain=logc\n' +
    names.map((n, i) => `svc${i + 1} IN HTTP http://${IP}:${port}/${i} title="${n}"\n`).join('') +
    `fine IN TCP ${IP}:${port} title="Still fine"\nlone IN HTTP http://127.0.0.6:${port}/ title="Another machine"\n`;
  await run(conf, async ({ page, step }) => {
    const down = (n) => page.waitForFunction(async (want) => (await (await fetch('api/v1/monitors')).json()).items.filter((r) => /^(svc|lone)/.test(r.name) && r.status === 'critical').length === want, n, { timeout: 20000 });
    const group = page.locator('.tbl tr.grp');
    // A scratch server may be on a machine without a way out: its own
    // gateway checks are not what this test is about.
    const rows = async (sel) => (await page.locator(sel).evaluateAll((l) => l.map((x) => x.innerText))).filter((x) => !/gateway/i.test(x));
    await down(N + 1);

    await step('a page chosen while the console starts is the page shown', async () => {
      const tab = await page.context().newPage();
      await tab.addInitScript(() => { // the address changes between the first drawing and the listener for it
        const listen = window.addEventListener.bind(window);
        let early = true;
        window.addEventListener = (type, ...rest) => {
          if (type === 'hashchange' && early) { early = false; history.replaceState(null, '', '#/problems'); }
          return listen(type, ...rest);
        };
      });
      await tab.goto(base + '/#/');
      await tab.locator('.tabs a.on', { hasText: 'Unhandled' }).waitFor();
      await tab.close();
    });
    await step('a machine is one row that names its services', async () => {
      await page.goto(base + '/#/problems');
      await group.waitFor();
      // A monitor is red a moment before its problem is on the page.
      await page.locator('.tbl tr', { hasText: 'Another machine' }).first().waitFor();
      await page.locator('.tbl tr.grp', { hasText: `${N} of ${N + 1}` }).waitFor();
      assert.equal(await group.count(), 1);
      const text = await group.innerText();
      assert.ok(text.includes(IP) && text.includes(`${N} of ${N + 1}`), text);
      for (const n of names) assert.ok(text.includes(n), n + ' is not named: ' + text);
      assert.ok(!text.includes('Still fine'), text);
      assert.equal(await page.locator('.tbl tr', { hasText: 'Another machine' }).count(), 1, 'the other machine has a row of its own');
      assert.equal((await rows('.tbl tr')).length, 2);
    });
    await step('it opens to the single problems, and stays open when the list is read again', async () => {
      await group.locator('button[aria-expanded]').click();
      assert.equal(await page.locator('.tbl tr.grp-in').count(), N);
      await page.waitForTimeout(3500);
      assert.equal(await page.locator('.tbl tr.grp-in').count(), N);
      await page.locator('.tbl tr.grp-in a.name', { hasText: 'Service 3' }).waitFor();
      await group.locator('button[aria-expanded]').click();
      assert.equal(await page.locator('.tbl tr.grp-in').count(), 0);
    });
    await step('its box chooses all of them', async () => {
      await group.locator('input[type=checkbox]').check();
      await page.getByText(`${N} selected`).waitFor();
      await group.locator('input[type=checkbox]').uncheck();
      assert.equal(await page.getByText(`${N} selected`).count(), 0);
    });
    await step('the overview says it in one entry', async () => {
      await page.goto(base + '/#/');
      const card = page.locator('.ov-o2 .inc', { hasText: IP });
      await card.waitFor();
      assert.equal((await rows('.ov-o2 .inc')).length, 2);
      for (const n of names) assert.ok((await card.innerText()).includes(n), n);
      const said = await page.locator('.situation').innerText();
      assert.ok(said.includes(`${IP} (${N})`) && said.includes('Another machine') && !said.includes('Service 1'), said);
    });
    await step('one acknowledgement covers the machine, with its note, and can be undone', async () => {
      await page.goto(base + '/#/problems');
      await group.getByRole('button', { name: 'Acknowledge', exact: true }).click();
      await page.locator('.modal textarea').fill('power supply, on my way');
      await page.locator('.modal').getByRole('button', { name: 'Acknowledge', exact: true }).click();
      await group.waitFor({ state: 'detached' });
      const left = await rows('.tbl tr');
      assert.ok(left.length === 1 && left[0].includes('Another machine'), 'still unhandled: ' + left.join(' | '));
      await page.goto(base + '/#/problems/handled');
      await group.waitFor();
      assert.match(await group.innerText(), /acknowledged by admin/);
      assert.match(await group.innerText(), /power supply/);
      const items = await page.evaluate(async () => (await (await fetch('api/v1/incidents?state=handled')).json()).items);
      assert.equal(items.length, N);
      assert.ok(items.every((i) => i.acks.length === 1 && i.acks[0].comment === 'power supply, on my way'));
      await group.getByRole('button', { name: 'Undo acknowledge' }).click();
      await group.waitFor({ state: 'detached' });
      await page.goto(base + '/#/problems');
      await group.waitFor();
    });
    await step('when only the machine is left, it is the headline', async () => {
      await page.evaluate(async () => {
        const csrf = (await (await fetch('api/v1/session')).json()).csrf;
        const items = (await (await fetch('api/v1/incidents?state=unhandled')).json()).items;
        await fetch('api/v1/incidents/bulk', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Unagikuma-CSRF': csrf }, body: JSON.stringify({ ids: items.filter((i) => !i.monitor.startsWith('svc')).map((i) => i.id), action: 'ack', comment: '', duration_s: 0 }) });
      });
      await page.goto(base + '/#/');
      await page.reload();
      await page.locator('.situation h2', { hasText: `${IP} — ${N} of ${N + 1}` }).waitFor();
    });
    await step('silence covers the machine', async () => {
      await page.goto(base + '/#/problems');
      await group.locator('select').selectOption('3600');
      await group.waitFor({ state: 'detached' });
      const items = await page.evaluate(async () => (await (await fetch('api/v1/incidents?state=handled')).json()).items);
      assert.equal(items.filter((i) => i.state.silenced_until).length, N);
    });
    await step('what is over is one row in the history as well', async () => {
      gone = false;
      await down(0);
      await page.goto(base + '/#/problems/resolved');
      await group.waitFor();
      const text = await group.innerText();
      assert.ok(names.every((n) => text.includes(n)) && text.includes(IP), text);
      assert.equal(await group.locator('button', { hasText: 'Acknowledge' }).count(), 0);
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth) <= 0, 'the page scrolls sideways');
    });
  });
  web.close(); other.close();
})().catch(fail);
