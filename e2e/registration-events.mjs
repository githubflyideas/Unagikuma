// Browser tests: a colour theme can be kept right after registering, the
// event search filters as one types, and the time machine opens the event
// log at an alert that was not sent.
// Usage: node e2e/registration-events.mjs http://127.0.0.1:PORT OUTDIR LICENCE_FILE
// Run through `go test -tags e2e ./e2e/` (TestUIRegistrationAndEvents),
// which starts a server whose failing monitor "down" reaches its
// notification limit (max=1) at once.
import { createRequire } from 'module';
import { readFileSync } from 'fs';
const require = createRequire(import.meta.url);
const { chromium } = require('playwright');

const [base, out, licFile] = process.argv.slice(2);
const exe = process.env.UNAGIKUMA_E2E_CHROME;
const browser = await chromium.launch(exe ? { executablePath: exe } : {});
const ctx = await browser.newContext({ viewport: { width: 1366, height: 900 }, locale: 'en-US' });
const page = await ctx.newPage();
const errors = [];
page.on('pageerror', (e) => errors.push(e.message));
let failed = 0;

async function step(name, fn) {
  try {
    await fn();
    console.log('ok   ' + name);
  } catch (e) {
    failed++;
    console.log('FAIL ' + name + ': ' + e.message.split('\n')[0]);
    await page.screenshot({ path: `${out}/${name.replace(/\W+/g, '-')}.png`, fullPage: true }).catch(() => {});
  }
}
const api = (path) => page.evaluate(async (p) => (await fetch('/api/v1' + p)).json(), path);
async function until(what, cond, ms = 15000) {
  const end = Date.now() + ms;
  while (!(await cond())) {
    if (Date.now() > end) throw new Error('timed out: ' + what);
    await page.waitForTimeout(250);
  }
}
const eventRows = () => page.$$eval('.tbl.ev-rows tbody tr', (rows) => rows.map((r) => r.textContent));

await step('first run creates the admin', async () => {
  await page.goto(base);
  await page.fill('input[autocomplete=username]', 'admin');
  await page.locator('input[autocomplete=new-password]').nth(0).fill('ui-test-pass-1');
  await page.locator('input[autocomplete=new-password]').nth(1).fill('ui-test-pass-1');
  await page.click('.auth .btn.primary');
  await page.waitForSelector('nav.nav');
});

const accountTheme = () => page.locator('select', { has: page.locator('option[value=sakura]') });

await step('unregistered, a paid colour is only previewed', async () => {
  await page.goto(base + '#/settings/account');
  await accountTheme().waitFor();
  const label = await accountTheme().locator('option[value=sakura]').textContent();
  if (!/Preview/i.test(label)) throw new Error('sakura is offered without a preview tag: ' + label);
});

await step('registering in the console lets the account keep any colour, without a reload', async () => {
  await page.goto(base + '#/settings/registration');
  await page.fill('textarea', readFileSync(licFile, 'utf8'));
  await page.click('button.btn.primary:not([disabled])');
  await until('the licence to be installed', async () => (await api('/license')).registered === true);
  // The same page, no reload: the account picker must already know.
  await page.goto(base + '#/settings/account');
  await accountTheme().waitFor();
  await until('the preview tags to go', async () => !/Preview/i.test(await accountTheme().locator('option[value=sakura]').textContent()));
  const saved = page.waitForResponse((r) => r.url().endsWith('/api/v1/preferences') && r.request().method() === 'PUT', { timeout: 5000 });
  await accountTheme().selectOption('sakura');
  const r = await saved;
  if (r.status() !== 200) throw new Error('PUT /preferences answered ' + r.status());
  const prefs = await api('/preferences');
  if (!String(prefs.skin || '').includes('sakura')) throw new Error('the account did not keep sakura: ' + JSON.stringify(prefs).slice(0, 200));
});

// An uploaded word mark (4:1) was squeezed into the square or round box of
// every style but classic: 44 or 52 pixels wide, a dozen tall.
await step('an uploaded wide logo is shown at full height in every style', async () => {
  const code = await page.evaluate(async () => {
    const c = document.createElement('canvas');
    c.width = 480; c.height = 120;
    const g = c.getContext('2d');
    g.fillStyle = '#1e5ac8'; g.fillRect(0, 0, 480, 120);
    const blob = await new Promise((r) => c.toBlob(r, 'image/png'));
    const m = await import('/js/api.js');
    await m.api('PUT', '/branding/logo', blob, { 'Content-Type': 'image/png' });
    return 200;
  });
  if (code !== 200) throw new Error('upload');
  const bad = [];
  for (const style of ['classic', 'noc', 'retail', 'atelier', 'quiet']) {
    await page.evaluate(async (s) => { const m = await import('/js/api.js'); await m.api('PUT', '/branding', { style: s }); }, style);
    await page.goto(base + '#/');
    await page.reload();
    await until('the logo of ' + style, async () => page.evaluate(() => [...document.querySelectorAll('.brand-logo img')].some((i) => i.offsetParent && i.complete && i.naturalWidth === 480)));
    await page.waitForTimeout(300);
    // The size the image is drawn at: its content box, less the padding,
    // with object-fit: contain.
    const drawn = await page.evaluate(() => {
      const i = [...document.querySelectorAll('.brand-logo img')].find((x) => x.offsetParent);
      const r = i.getBoundingClientRect();
      const cs = getComputedStyle(i);
      const cw = r.width - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
      const ch = r.height - parseFloat(cs.paddingTop) - parseFloat(cs.paddingBottom);
      const k = Math.min(cw / i.naturalWidth, ch / i.naturalHeight);
      return { w: Math.round(i.naturalWidth * k), h: Math.round(i.naturalHeight * k) };
    });
    if (drawn.h < 40) bad.push(`${style} drawn ${drawn.w}x${drawn.h}`);
    // In the wide top bars (Modern Dashboard, Craftsman Workshop) the name
    // stays beside the logo, on the same line, and is shown.
    if (style === 'noc' || style === 'atelier') {
      const line = await page.evaluate(() => {
        const shown = (e) => getComputedStyle(e).display !== 'none' && e.getBoundingClientRect().width > 0;
        const b = [...document.querySelectorAll('.brand')].find(shown);
        const i = b.querySelector('img').getBoundingClientRect();
        const n = b.querySelector('.brand-name a').getBoundingClientRect();
        return { beside: n.left >= i.right, mid: Math.abs((i.top + i.bottom) / 2 - (n.top + n.bottom) / 2), w: n.width };
      });
      if (!line.beside || line.mid > 12 || line.w < 20) bad.push(`${style} name not beside the logo ${JSON.stringify(line)}`);
    }
  }
  await page.evaluate(async () => { const m = await import('/js/api.js'); await m.api('PUT', '/branding', { style: 'classic' }); await m.api('DELETE', '/branding/logo'); });
  if (bad.length) throw new Error('logo too small: ' + bad.join(', '));
});

await step('the failing monitor reaches its notification limit', async () => {
  await until('a cap_saved alert', async () => ((await api('/saved_alerts')).items || []).some((x) => x.name === 'cap_saved' && x.monitor === 'down'), 90000);
  await until('events for down and up', async () => {
    const ev = (await api('/events?limit=200')).items || [];
    return ev.some((e) => e.monitor === 'down') && ev.some((e) => e.monitor === 'up');
  }, 60000);
});

await step('the event search has no "Monitor" placeholder and filters while typing', async () => {
  await page.goto(base + '#/events/events');
  const box = page.locator('input.ev-search');
  await box.waitFor();
  const ph = (await box.getAttribute('placeholder')) || '';
  if (/monitor/i.test(ph)) throw new Error('placeholder still says ' + ph);
  await until('rows of both monitors', async () => {
    const rows = await eventRows();
    return rows.some((r) => r.includes('down')) && rows.some((r) => r.includes('up'));
  });
  // Part of a name, no Enter, no blur.
  await box.pressSequentially('dow', { delay: 40 });
  await until('only rows about down', async () => {
    const rows = await eventRows();
    return rows.length > 0 && rows.every((r) => /dow/i.test(r));
  }, 5000);
  await box.fill('');
  await until('all rows back', async () => (await eventRows()).some((r) => r.includes('up')), 5000);
  // The server refuses more than 64 characters; the box stops there.
  await box.fill('x'.repeat(100));
  if ((await box.inputValue()).length !== 64) throw new Error('the box took ' + (await box.inputValue()).length + ' characters');
  await box.fill('');
});

await step('the time machine opens the log at a capped alert', async () => {
  await page.goto(base + '#/');
  const bar = page.locator('.sbar', { hasText: 'Notification limit reached' });
  await bar.waitFor();
  await bar.click();
  const tm = page.locator('.modal a.tm-open').first();
  await tm.waitFor();
  const want = (await api('/saved_alerts')).items.find((x) => x.name === 'cap_saved');
  await tm.click();
  await page.waitForSelector('.banner.tmachine');
  const h = new URLSearchParams(page.url().split('?')[1]);
  if (h.get('monitor') !== 'down' || h.get('why') !== 'cap_saved') throw new Error('opened ' + page.url());
  if (Math.abs(Date.parse(h.get('at')) - Date.parse(want.at)) > 1000) throw new Error('at ' + h.get('at') + ', alert at ' + want.at);
  await until('rows of down only, one marked', async () => {
    const rows = await eventRows();
    return rows.length > 0 && rows.every((r) => r.includes('down')) && (await page.$$('.tbl.ev-rows tr.ev-mark')).length === 1;
  });
  const hint = await page.textContent('.banner.tmachine');
  if (!hint.includes('Notification limit reached')) throw new Error('banner: ' + hint);
  // An hour later than a moment minutes ago: nothing recorded yet.
  await page.click('.banner.tmachine button:has-text("later")');
  await until('an empty later window', async () => (await eventRows()).length === 0 && (await page.$$('.empty, .ev-rows')).length > 0);
  await page.click('.banner.tmachine button:has-text("earlier")');
  await until('the moment again', async () => (await eventRows()).length > 0);
  await page.click('.banner.tmachine button:has-text("Back to now")');
  await until('the plain log', async () => !(await page.$('.banner.tmachine')) && !page.url().includes('at='));
});

if (errors.length) {
  failed++;
  console.log('FAIL page errors: ' + errors.join(' | '));
}
await browser.close();
process.exit(failed ? 1 : 0);
