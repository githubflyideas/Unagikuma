// The pages people look at all day, on a desktop screen: names are whole,
// there is one conclusion and it is true, nothing scrolls sideways.
//
//   go build -o bin/unagikuma ./cmd/unagikuma && node e2e/desktop.cjs bin/unagikuma
//
// Needs the same browser as editor.cjs.
'use strict';
const assert = require('node:assert');
const http = require('node:http');
const { base, run, fail } = require('./lib.cjs');

const LONG = ['Payment gateway (production, Shanghai zone one)', '订单中心开放接口 order-center-openapi.internal.example.com', 'Elasticsearch 日志检索集群（7 节点）'];

(async () => {
  const web = http.createServer((q, r) => { r.statusCode = q.url === '/bad' ? 503 : 200; r.end('ok'); }).listen(0, '127.0.0.1');
  await new Promise((r) => web.once('listening', r));
  const site = 'http://127.0.0.1:' + web.address().port;
  const conf = '$FILE revision=2026010101 interval=5s retry=1s attempts=1\n$SET engine.first-round-delay=0s\nlogc IN CHANNEL log\ndefault IN POLICY chain=logc\n' +
    `pay IN HTTP ${site}/bad title="${LONG[0]}" group="Core services"\n` +
    `order IN HTTP ${site}/a title="${LONG[1]}" group="Core services" tags=env:prod\n` +
    `logs IN HTTP ${site}/bad title="${LONG[2]}" group="Data"\n` +
    Array.from({ length: 12 }, (_, i) => `svc${i} IN HTTP ${site}/${i} title="Service ${i}" group="Services"\n`).join('');
  await run(conf, async ({ page, step }) => {
    const sideways = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    await page.waitForFunction(async () => {
      const d = await (await fetch('api/v1/monitors')).json();
      return d.items.filter((r) => r.status === 'critical' && r.title.length > 20).length === 2 && d.items.every((r) => r.status !== 'pending');
    }, null, { timeout: 20000 });

    await step('the overview has one conclusion, which names what is down', async () => {
      await page.goto(base + '/#/');
      const s = page.locator('.situation');
      await s.locator('a', { hasText: LONG[0] }).waitFor();
      assert.equal(await page.locator('h2.display, .story').count(), 0);
      const text = await s.innerText();
      assert.ok(text.includes(LONG[2]), text);
      const net = await page.locator('.sit-net').allInnerTexts();
      const broken = await page.locator('.fp-break').count();
      assert.ok(!(broken && net.join().includes('normal')), 'the map shows a break and the conclusion says normal');
      assert.ok(await sideways() <= 0, 'the page scrolls sideways');
    });
    await step('a number opens the monitors it counts', async () => {
      const n = page.locator('.sit-n.ok');
      assert.ok(Number(await n.locator('b').innerText()) > 0, 'no monitor is counted as normal');
      await n.click();
      // The gateway the program found itself may answer for the first time in
      // between, so the count to compare with is the one there is now.
      await page.waitForFunction(async () => {
        const items = (await (await fetch('api/v1/monitors')).json()).items;
        const rows = document.querySelectorAll('.mon-table tbody tr').length;
        return rows > 0 && rows === items.filter((r) => r.status === 'ok').length;
      });
    });
    await step('the key figures are there, and lead to what they are about', async () => {
      await page.goto(base + '/#/');
      await page.reload();
      await page.waitForSelector('.kpis .kpi-c');
      assert.equal(await page.locator('.kpis .kpi-c').count(), 4);
      const slots = await page.locator('.fleet i').count();
      assert.ok(slots >= 24, slots + ' slots');
      await page.waitForSelector('.fleet i.critical', { timeout: 30000 });
      const down = await page.locator('.hex.critical:not(.acked)').count();
      assert.ok(down >= 2, down + ' failures in the honeycomb');
      assert.equal(await page.locator('.hex.critical:not(.acked) path.sym').count(), down, 'a failure is told by its colour alone');
      assert.ok(await sideways() <= 0, 'the page scrolls sideways');
    });
    for (const width of [1280, 1440, 1920]) {
      await step('every monitor name is whole at ' + width + 'px', async () => {
        await page.setViewportSize({ width, height: 900 });
        await page.goto(base + '/#/');
        await page.goto(base + '/#/monitors');
        await page.waitForSelector('.mon-table tbody tr');
        const cut = await page.locator('.mon-line .name').evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth + 1 || e.scrollHeight > e.clientHeight + 1).map((e) => e.textContent));
        assert.deepEqual(cut, []);
        assert.ok(await sideways() <= 0, 'the page scrolls sideways');
      });
    }
    await step('in a cluster the line with what each site sees can be switched off', async () => {
      const lines = page.locator('.mon-table .mon-sites'), sw = page.getByRole('switch', { name: 'Observations by site' });
      await page.goto(base + '/#/monitors');
      await page.waitForSelector('.mon-table tbody tr');
      assert.equal(await sw.count(), 0, 'one machine has no sites to show');
      // A cluster's list, without a cluster: two sites, which disagree about one monitor.
      const list = /\/api\/v1\/monitors\?/;
      await page.route(list, async (route) => {
        const r = await route.fetch(), d = await r.json();
        const row = (node_id, status) => ({ node_id, title: '', status, checked_at: new Date().toISOString() });
        for (const m of d.items) m.observations = { taken_at: new Date().toISOString(), gateway: '', uplink: '', rows: [row('osa', 'up'), row('chiba', m.name === 'svc3' ? 'down' : 'up')] };
        await route.fulfill({ response: r, json: d });
      });
      await page.reload();
      await lines.first().waitFor();
      const all = await page.locator('.mon-table tbody tr').count(), high = (await page.locator('.mon-table').boundingBox()).height;
      assert.equal(await lines.count(), all);
      assert.equal(await sw.getAttribute('aria-checked'), 'true');
      await sw.click();
      await page.waitForFunction(() => document.querySelectorAll('.mon-table .mon-sites').length === 1);
      const left = await lines.first().innerText();
      assert.ok(/osa/.test(left) && /✗/.test(left), 'where the sites disagree the line stays: ' + left);
      assert.ok((await page.locator('.mon-table').boundingBox()).height < high * 0.85, 'the list is not shorter');
      await page.reload();
      await page.waitForSelector('.mon-table tbody tr');
      assert.equal(await sw.getAttribute('aria-checked'), 'false', 'the choice is kept');
      assert.equal(await lines.count(), 1);
      await sw.press('Space');
      await page.waitForFunction((n) => document.querySelectorAll('.mon-table .mon-sites').length === n, all);
      await page.unroute(list);
      await page.reload();
    });
    await step('the edit button of a row is an icon with a name, and opens the form', async () => {
      const row = page.locator('.mon-table tbody tr').first();
      await row.hover();
      const edit = row.locator('td.act a');
      assert.match(await edit.getAttribute('aria-label'), /\S+: \S+/);
      await edit.click();
      await page.waitForSelector('form.card');
    });
    await step('a phone shows the names too', async () => {
      await page.setViewportSize({ width: 390, height: 844 });
      await page.goto(base + '/#/monitors');
      await page.reload();
      await page.waitForSelector('.mon-table tbody tr');
      const hidden = await page.locator('.mon-line .name').evaluateAll((els) => els.filter((e) => e.getBoundingClientRect().width < 20 || e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent));
      assert.deepEqual(hidden, []);
      assert.ok(await sideways() <= 0, 'the page scrolls sideways');
      await page.setViewportSize({ width: 1440, height: 900 });
      await page.reload();
    });
    await step('a new monitor claims no availability, and its history comes first', async () => {
      await page.goto(base + '/#/monitors/pay');
      await page.waitForSelector('.uplot', { timeout: 30000 });
      assert.doesNotMatch(await page.locator('.tiles').innerText(), /%/);
      const order = await page.evaluate(() => {
        const chart = document.querySelector('.chart').getBoundingClientRect().top;
        const path = [...document.querySelectorAll('.card')].find((c) => /path/i.test((c.querySelector('h3') || {}).textContent || ''));
        return path ? path.getBoundingClientRect().top - chart : 1;
      });
      assert.ok(order > 0);
      assert.doesNotMatch(await page.locator('.timeline').innerText(), /INCIDENT|NOTIFY|STATE/);
    });
    await step('going from one monitor to another never shows the first one under the address of the second', async () => {
      await page.goto(base + '/#/monitors/pay');
      await page.locator('.mon-head h1', { hasText: LONG[0] }).waitFor();
      await page.route('**/api/v1/monitors/svc1', (r) => r.fulfill({ status: 500, contentType: 'application/json', body: '{"code":"internal","error":"no"}' }));
      await page.evaluate(() => { location.hash = '#/monitors/svc1'; });
      await page.waitForSelector('.mon-detail .banner.error');
      assert.equal(await page.locator('.mon-head h1').count(), 0, 'the page still shows the monitor before');
      await page.unroute('**/api/v1/monitors/svc1');
    });
  });
  web.close();
})().catch(fail);
