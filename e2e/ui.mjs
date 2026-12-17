// Browser tests of the web UI against a running server.
// Usage: node e2e/ui.mjs http://127.0.0.1:PORT OUTDIR NAGIOS_CFG
// Run through `go test -tags e2e ./e2e/`, which starts the server.
import { createRequire } from 'module';
const require = createRequire(import.meta.url);
const { chromium } = require('playwright');

const [base, out, nagiosCfg] = process.argv.slice(2);
// UNAGIKUMA_E2E_CHROME names a Chrome already installed (as on CI
// runners), so the tests need no browser download.
const exe = process.env.UNAGIKUMA_E2E_CHROME;
const browser = await chromium.launch(exe ? { executablePath: exe } : {});
const errors = [];
let failed = 0;
let ctx = await browser.newContext({ viewport: { width: 1366, height: 900 }, locale: 'en-US' });
let page = await ctx.newPage();
const watch = (p) => p.on('pageerror', (e) => errors.push(e.message));
watch(page);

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

await step('first run creates the admin', async () => {
  await page.goto(base);
  await page.fill('input[autocomplete=username]', 'admin');
  await page.locator('input[autocomplete=new-password]').nth(0).fill('ui-test-pass-1');
  await page.locator('input[autocomplete=new-password]').nth(1).fill('ui-test-pass-1');
  await page.click('.auth .btn.primary');
  await page.waitForSelector('nav.nav');
});

await step('overview shows the first-run guide', async () => {
  await page.waitForSelector('.ob');
});

await step('command palette adds a monitor', async () => {
  await page.keyboard.press('Control+k');
  await page.waitForSelector('.pal input');
  await page.keyboard.type('127.0.0.1:1');
  await page.waitForTimeout(300);
  await page.keyboard.press('Enter');
  await page.waitForSelector('.drawer', { timeout: 10000 });
  await page.keyboard.press('Escape');
  await until('the new monitor to fail', async () => {
    const r = await api('/monitors');
    return r.items.some((m) => m.target === '127.0.0.1:1' && m.status === 'critical');
  });
});

await step('pages render with delivery statistics', async () => {
  await until('a notification to be delivered', async () => (await api('/overview')).channels.some((c) => c.sent_24h > 0));
  for (const [route, sel] of [['#/', '.fp-scroll'], ['#/monitors', '.mon-list, .tbl, .hive'], ['#/problems', '.page']]) {
    await page.goto(base + '/' + route);
    await page.waitForSelector(sel, { timeout: 8000 });
  }
  if (errors.length) throw new Error(errors.join(' | '));
});

await step('monitor list and detail open', async () => {
  await page.goto(base + '/#/monitors');
  const name = (await api('/monitors')).items.find((m) => m.target === '127.0.0.1:1').name;
  // Clicking a row opens the monitor's page.
  await page.click(`tr:has(a.name[href="#/monitors/${encodeURIComponent(name)}"]) td:nth-child(3)`);
  await page.waitForSelector('.mon-head');
});

await step('ticked monitors are deleted together', async () => {
  await page.goto(base + '/#/monitors');
  await page.click('button:has-text("Quick add")');
  await page.fill('.modal textarea', '127.0.0.1:2\n127.0.0.1:3');
  await page.click('.modal button:has-text("Preview")');
  await page.click('.modal .btn.primary:has-text("Add")');
  await until('two new monitors', async () => (await api('/monitors')).items.filter((m) => /^127\.0\.0\.1:[23]$/.test(m.target)).length === 2);
  const names = (await api('/monitors')).items.filter((m) => /^127\.0\.0\.1:[23]$/.test(m.target)).map((m) => m.name);
  await page.goto(base + '/#/monitors?q=' + encodeURIComponent('127.0.0.1:'));
  for (const n of names) await page.check(`tr:has(a.name[href="#/monitors/${encodeURIComponent(n)}"]) td.sel input`);
  await page.click('.mon-bulk button.danger:has-text("Delete")');
  await page.click('.modal .btn.danger');
  await until('both monitors deleted', async () => !(await api('/monitors')).items.some((m) => names.includes(m.name)));
  if (!(await api('/monitors')).items.some((m) => m.target === '127.0.0.1:1')) throw new Error('an unticked monitor was deleted');
});

await step('a second monitor of the same check offers to share it', async () => {
  await page.goto(base + '/#/monitors/new');
  await page.selectOption('form select', 'TCP');
  await page.fill('form input[pattern]', 'same-check-b');
  await page.fill('form input[placeholder="db.example.lan"]', '127.0.0.1');
  await page.fill('form input[list=common-ports]', '1');
  await page.waitForSelector('.banner.warning:has-text("already check exactly this")', { timeout: 8000 });
  await page.check('.banner.warning input[type=checkbox]');
  await page.click('form button.primary');
  await until('the sharing monitor to be saved', async () => (await api('/monitors')).items.some((m) => m.name === 'same-check-b'));
  const text = (await api('/config')).text || '';
  if (!/same-check-b\s.*share=yes/.test(text)) throw new Error('share=yes not written: ' + text.split('\n').filter((l) => l.includes('same-check-b')).join(' '));
  if (errors.length) throw new Error(errors.join(' | '));
});

await step('changing the type drops the rows the old type added', async () => {
  await page.goto(base + '/#/monitors/new');
  await page.reload();
  await page.waitForSelector('form select');
  await page.selectOption('form select', 'MANUAL');
  const has = (v) => page.evaluate((x) => [...document.querySelectorAll('form input')].some((i) => i.value === x), v);
  await page.waitForFunction(() => [...document.querySelectorAll('form input')].some((i) => i.value === 'up'));
  await page.selectOption('form select', 'COMPOSITE');
  await page.waitForFunction(() => [...document.querySelectorAll('form select')].some((x) => x.options[x.selectedIndex]?.text === 'Members (members)'));
  if (await has('status')) throw new Error('the status row of MANUAL stayed');
  await page.selectOption('form select', 'TCP');
  if (await page.locator('form input[placeholder=Value]').count()) throw new Error('an option row of COMPOSITE stayed');
  await page.selectOption('form select', 'MANUAL');
  await page.fill('form input[pattern]', 'manual-flag');
  await page.click('form button.primary');
  await until('the manual monitor to be saved', async () => (await api('/monitors')).items.some((m) => m.name === 'manual-flag'));
  if (errors.length) throw new Error(errors.join(' | '));
});

await step('a monitor is put in a group', async () => {
  await page.goto(base + '/#/monitors/same-check-b/edit');
  await page.waitForSelector('form select >> nth=1');
  await page.fill('.field:has(label:text-is("Group")) input', 'web');
  await page.click('form button.primary');
  await until('the monitor to join the group', async () => (await api('/monitors')).items.some((m) => m.name === 'same-check-b' && m.group === 'web'));
  await page.goto(base + '/#/monitors?q=' + encodeURIComponent('group:web'));
  await page.waitForSelector('.tag:has-text("web")');
  if (errors.length) throw new Error(errors.join(' | '));
});

await step('the alert channels are chosen, and a monitor can be muted', async () => {
  await page.goto(base + '/#/alerts');
  await page.waitForSelector('.tabs');
  if (await page.locator('a[href="#/alerts/policies"]').count()) throw new Error('the policies tab is still there');
  await page.locator('.card:has-text("Alert channels") button:has-text("Edit")').click();
  if (!(await page.locator('.modal li, .modal .row.nowrap:has-text("alerts")').count())) await page.click('.modal .chip:has-text("+ alerts")');
  await page.click('.modal .btn.primary:has-text("Save")');
  await until('the alert channels to include it', async () => (await api('/alert_channels')).channels.includes('alerts'));
  await page.goto(base + '/#/monitors/same-check-b/edit');
  await page.locator('label.switch:has-text("Mute") input').check();
  await page.click('form button.primary');
  await until('mute=yes to be written', async () => /same-check-b\s.*mute=yes/.test((await api('/config')).text || ''));
  if (errors.length) throw new Error(errors.join(' | '));
});

await step('an account limited to a group sees only it', async () => {
  // The administrator adds an operator account limited to the web group.
  const ok = await page.evaluate(async () => {
    const csrf = (await (await fetch('/api/v1/session')).json()).csrf;
    const h = { 'Content-Type': 'application/json', 'X-Unagikuma-CSRF': csrf };
    const u = await fetch('/api/v1/users', { method: 'POST', headers: h, body: JSON.stringify({ username: 'teamop', password: 'team-pass-1', role: 'operator', groups: ['web'] }) });
    return u.ok;
  });
  if (!ok) throw new Error('could not set up the account');
  const tctx = await browser.newContext({ viewport: { width: 1366, height: 900 }, locale: 'en-US' });
  const tp = await tctx.newPage();
  const terr = [];
  tp.on('pageerror', (e) => terr.push(e.message));
  await tp.goto(base);
  await tp.fill('input[autocomplete=username]', 'teamop');
  await tp.fill('input[autocomplete=current-password]', 'team-pass-1');
  await tp.click('.auth .btn.primary');
  await tp.waitForSelector('nav.nav');
  const nav = await tp.$$eval('nav.nav a', (as) => as.map((a) => a.getAttribute('href')));
  // Their own password is changed from their name in the sidebar.
  if (nav.join(' ') !== '#/ #/monitors #/problems #/events') throw new Error('menu: ' + nav.join(' '));
  await tp.click('.side .acct-user');
  await tp.waitForSelector('.modal input[autocomplete=current-password]');
  await tp.keyboard.press('Escape');
  const mons = await tp.evaluate(async () => (await (await fetch('/api/v1/monitors')).json()).items.map((m) => m.name));
  if (mons.join(',') !== 'same-check-b') throw new Error('monitors: ' + mons.join(','));
  for (const [route, sel] of [['#/', '.fp-scroll'], ['#/monitors', '.mon-list, .tbl, .hive'], ['#/problems', '.page'], ['#/events', '.page'], ['#/monitors/same-check-b', '.mon-head']]) {
    await tp.goto(base + '/' + route);
    try {
      await tp.waitForSelector(sel, { timeout: 8000 });
    } catch (e) {
      await tp.screenshot({ path: `${out}/limited-${route.replace(/\W+/g, '-')}.png`, fullPage: true }).catch(() => {});
      throw new Error(route + ': ' + e.message.split('\n')[0] + (terr.length ? ' — script errors: ' + terr.join(' | ') : ''));
    }
  }
  if ((await tp.content()).includes('127.0.0.1-1')) throw new Error('another monitor is shown');
  // Channels and users are for administrators.
  const r = await tp.evaluate(async () => {
    const csrf = (await (await fetch('/api/v1/session')).json()).csrf;
    const h = { 'Content-Type': 'application/json', 'X-Unagikuma-CSRF': csrf };
    const read = (await fetch('/api/v1/alert_channels')).status;
    const save = (await fetch('/api/v1/alert_channels', { method: 'PUT', headers: h, body: JSON.stringify({ channels: [] }) })).status;
    return { read, save };
  });
  if (r.read !== 403 || r.save !== 403) throw new Error('alert channels for a limited account: ' + JSON.stringify(r));
  await tctx.close();
  if (terr.length) throw new Error(terr.join(' | '));
});

// totp is RFC 6238 (SHA-1, 6 digits, 30 s), to read what an authenticator app would show.
function totp(secret, shift = 0) {
  const { createHmac } = require('crypto');
  const A = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  let bits = '';
  for (const c of secret) bits += A.indexOf(c).toString(2).padStart(5, '0');
  const key = Buffer.from(bits.match(/.{8}/g).map((b) => parseInt(b, 2)));
  const ctr = Buffer.alloc(8);
  ctr.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000) + shift));
  const h = createHmac('sha1', key).update(ctr).digest();
  const o = h[19] & 15;
  return String(((h.readUInt32BE(o) & 0x7fffffff) % 1000000)).padStart(6, '0');
}

await step('two-factor sign-in: set up in the account, then sign in in two steps', async () => {
  const ok = await page.evaluate(async () => {
    const csrf = (await (await fetch('/api/v1/session')).json()).csrf;
    const h = { 'Content-Type': 'application/json', 'X-Unagikuma-CSRF': csrf };
    return (await fetch('/api/v1/users', { method: 'POST', headers: h, body: JSON.stringify({ username: 'twofa', password: 'two-pass-1', role: 'viewer' }) })).ok;
  });
  if (!ok) throw new Error('could not set up the account');
  const see = async (p, sel) => {
    try { await p.waitForSelector(sel, { timeout: 8000 }); } catch (e) {
      await p.screenshot({ path: `${out}/twofa.png`, fullPage: true }).catch(() => {});
      throw new Error('waiting for ' + sel + '; page text: ' + (await p.innerText('body').catch(() => '')).replace(/\s+/g, ' ').slice(0, 300));
    }
  };
  const login = async (p, withCode) => {
    await p.goto(base);
    await p.fill('input[autocomplete=username]', 'twofa');
    await p.fill('input[autocomplete=current-password]', 'two-pass-1');
    await p.click('.auth .btn.primary');
  };
  const c1 = await browser.newContext({ viewport: { width: 1366, height: 900 }, locale: 'en-US' });
  const p1 = await c1.newPage();
  const perr = [];
  p1.on('pageerror', (e) => perr.push(e.message));
  await login(p1);
  await see(p1, 'nav.nav');
  await p1.click('.side .acct-user');
  await see(p1, '.modal');
  await p1.click('.modal button:has-text("Set up")');
  await p1.fill('.modal input[autocomplete=current-password]', 'two-pass-1');
  await p1.click('.modal button.primary:has-text("Set up")');
  await see(p1, '.modal code.mono');
  const secret = (await p1.textContent('.modal code.mono')).replace(/\s+/g, '');
  if (!/^[A-Z2-7]{32}$/.test(secret)) throw new Error('key: ' + secret);
  if (!(await p1.$('.modal svg.qr'))) throw new Error('no QR code');
  // Six digits send themselves.
  await p1.fill('.modal input[autocomplete=one-time-code]', '000000');
  await see(p1, '.modal .banner.error');
  await p1.fill('.modal input[autocomplete=one-time-code]', totp(secret));
  await see(p1, '.modal .banner.warning');
  const codes = await p1.$$eval('.modal .mono span', (xs) => xs.map((x) => x.textContent));
  if (codes.length !== 10) throw new Error('recovery codes: ' + codes.length);
  await p1.click('.modal button:has-text("I saved them")');
  await c1.close();
  // A new browser: the password alone no longer signs in.
  const c2 = await browser.newContext({ viewport: { width: 1366, height: 900 }, locale: 'en-US' });
  const p2 = await c2.newPage();
  p2.on('pageerror', (e) => perr.push(e.message));
  await login(p2);
  await see(p2, 'input[autocomplete=one-time-code]');
  if (await p2.$('nav.nav')) throw new Error('signed in without the code');
  await p2.fill('input[autocomplete=one-time-code]', '000000');
  await see(p2, '.banner.error');
  await p2.fill('input[autocomplete=one-time-code]', totp(secret, 1)); // the next step: the setup code is spent
  await see(p2, 'nav.nav');
  await c2.close();
  // A recovery code signs in once.
  const c3 = await browser.newContext({ viewport: { width: 1366, height: 900 }, locale: 'en-US' });
  const p3 = await c3.newPage();
  await login(p3);
  await p3.fill('input[autocomplete=one-time-code]', codes[0]);
  await p3.click('.auth .btn.primary');
  await see(p3, 'nav.nav');
  await c3.close();
  if (perr.length) throw new Error(perr.join(' | '));
});

await step('configuration editor shows monitors.conf', async () => {
  await page.goto(base + '/#/config/edit');
  // Polled with evaluate: waitForFunction needs eval, which the UI's CSP forbids.
  await until('monitors.conf in the editor', () => page.evaluate(() =>
    /IN SOA|\$FILE/.test(document.body.innerText) || [...document.querySelectorAll('textarea')].some((t) => /IN SOA|\$FILE/.test(t.value))));
});

await step('Nagios import previews', async () => {
  await page.goto(base + '/#/config/import');
  await page.click('.src-card:has-text("Nagios")');
  await page.setInputFiles('input[type=file]', nagiosCfg);
  await page.click('button:has-text("Preview")');
  await page.waitForSelector('pre.code:has-text("IN PING")');
});

await step('a channel is added', async () => {
  await page.goto(base + '/#/alerts/channels');
  await page.click('button:has-text("Add channel")');
  await page.selectOption('.modal select', 'log');
  await page.fill('.modal input[pattern]', 'ops-log');
  await page.click('.modal .btn.primary');
  await page.waitForSelector('td:has-text("ops-log")');
});

await step('an e-mail channel shows the fields of its way of sending', async () => {
  await page.goto(base + '/#/alerts/channels');
  await page.click('button:has-text("Add channel")');
  await page.selectOption('.modal select', 'email');
  const labels = async () => (await page.$$eval('.modal .field > label', (ls) => ls.map((l) => l.textContent))).join('|');
  let l = await labels();
  if (!l.includes('SMTP server *') || l.includes('sendmail command')) throw new Error('SMTP form: ' + l);
  await page.selectOption('.modal .field:has(label:text-is("Send through")) select', 'sendmail');
  l = await labels();
  if (l.includes('SMTP server') || !l.includes('sendmail command') || l.includes('From *')) throw new Error('sendmail form: ' + l);
  await page.click('.modal button:has-text("Cancel")');
});

await step('a new e-mail address is offered for the contact directory', async () => {
  await page.goto(base + '/#/alerts/channels');
  await page.click('button:has-text("Add channel")');
  await page.selectOption('.modal select', 'email');
  await page.fill('.modal input[pattern]', 'ops-mail');
  const field = (label) => `.modal .field:has(label:text-is("${label}")) input`;
  await page.fill(field('SMTP server *'), '127.0.0.1');
  await page.fill(field('From *'), 'mon@example.com');
  await page.fill(field('To *'), 'li@example.com');
  await page.click('.modal .btn.primary:has-text("Save")');
  await page.waitForSelector('.modal h2:has-text("New addresses")');
  await page.fill('.modal:has(h2:has-text("New addresses")):not(:has(form)) input', 'Li Lei');
  await page.click('button:has-text("Add and save")');
  await page.waitForSelector('td:has-text("ops-mail")');
  if (await page.$('tr:has-text("ops-mail") .rdot')) throw new Error('a registered address has a red dot');
  const li = (await api('/people')).items.find((p) => p.emails.includes('li@example.com'));
  if (!li || li.notify.join(',') !== 'ops-mail' || li.reach) throw new Error('the new contact is not reached through ops-mail: ' + JSON.stringify(li));
  // Li goes on leave: the channel gets a red dot with the reason.
  await page.goto(base + '/#/alerts/contacts');
  await page.waitForSelector('td:has-text("Li Lei")');
  await page.selectOption('tr:has-text("Li Lei") select', 'leave');
  await until('Li to be on leave', async () => (await api('/people')).items.some((p) => p.id === li.id && p.status === 'leave'));
  await page.goto(base + '/#/alerts/channels');
  await page.waitForSelector('tr:has-text("ops-mail") .rdot');
  // Then leaves, which asks first.
  await page.goto(base + '/#/alerts/contacts');
  await page.waitForSelector('td:has-text("Li Lei")');
  await page.selectOption('tr:has-text("Li Lei") select', 'left');
  await page.click('.modal .btn.danger');
  await until('Li to have left', async () => (await api('/people')).items.some((p) => p.id === li.id && p.status === 'left'));
  // It is a problem too: listed on the Problems page, whose menu entry gets a red dot.
  await page.goto(base + '/#/problems');
  await page.waitForSelector('.setup-issues a[href="#/alerts/contacts"]');
  await page.waitForSelector('.nav a[href="#/problems"] .rdot');
  if (errors.length) throw new Error(errors.join(' | '));
});

await step('an announcement is posted on the board', async () => {
  await page.goto(base + '/#/notices/pages');
  await page.click('button:has-text("New announcement")');
  await page.fill('.modal .field:has(label:text-is("Title")) input', 'Core switch upgrade');
  await page.fill('.modal textarea[name="body"]', 'VPN down for 10 minutes');
  const start = new Date(Date.now() - 60 * 1000);
  const pad = (n) => String(n).padStart(2, '0');
  const stamp = `${start.getFullYear()}-${pad(start.getMonth() + 1)}-${pad(start.getDate())}T${pad(start.getHours())}:${pad(start.getMinutes())}`;
  await page.fill('.modal input[type="datetime-local"]', stamp);
  await page.click('.modal button:has-text("Preview")');
  await page.waitForSelector('.modal .md-preview:has-text("VPN down for 10 minutes")');
  await page.check('.modal label.switch:has-text("Pin to the top") input');
  await page.click('.modal .btn.primary:has-text("Save")');
  // The board must show the message, not only the title, including when a
  // start time is picked (the schedule is a datetime-local control).
  await page.waitForSelector('tr:has-text("Core switch upgrade") .tag:has-text("pinned")');
  await page.waitForSelector('tr:has-text("Core switch upgrade") .notice-body:has-text("VPN down for 10 minutes")');
  if (errors.length) throw new Error(errors.join(' | '));
});

await step('the daily report covers every monitor and can be switched off per person', async () => {
  await page.goto(base + '/#/notices/report');
  await page.waitForSelector('.card pre.report');
  const rep = await api('/reports/daily');
  if (!rep.title || 'teams' in rep) throw new Error('report: ' + JSON.stringify(rep).slice(0, 200));
  await page.goto(base + '/#/alerts/contacts');
  await page.waitForSelector('td:has-text("Li Lei")');
  await page.uncheck('tr:has-text("Li Lei") label.switch input');
  await until('Li to have switched it off', async () => (await api('/people')).items.some((p) => p.name === 'Li Lei' && p.no_report));
  if (errors.length) throw new Error(errors.join(' | '));
});

await step('an announcement reaches the public status page', async () => {
  await page.goto(base + '/#/notices/pages');
  await page.click('button:has-text("New announcement")');
  if (await page.locator('.modal select:has(option[value="public"])').count()) await page.selectOption('.modal select:has(option[value="public"])', 'public');
  await page.fill('.modal input[type=text]', 'Planned database upgrade');
  await page.fill('.modal textarea[name="body"]', 'The primary database is upgraded tonight.');
  const soon = new Date(Date.now() + 5 * 60 * 1000);
  const pad2 = (n) => String(n).padStart(2, '0');
  await page.fill('.modal input[type="datetime-local"]', `${soon.getFullYear()}-${pad2(soon.getMonth() + 1)}-${pad2(soon.getDate())}T${pad2(soon.getHours())}:${pad2(soon.getMinutes())}`);
  await page.click('.modal .btn.primary');
  await page.waitForSelector('td:has-text("Planned database upgrade")');
  await page.waitForSelector('tr:has-text("Planned database upgrade") .notice-body:has-text("The primary database is upgraded tonight.")');
  const pub = await browser.newPage();
  watch(pub);
  await pub.goto(base + '/status/public');
  await pub.waitForSelector('.notice:has-text("Planned database upgrade")');
  await pub.waitForSelector('.notice:has-text("The primary database is upgraded tonight.")');
  await pub.close();
});

await step('the language can be switched', async () => {
  await page.goto(base + '/#/');
  // The language select lives in the sidebar's folded "Mode and language" block.
  const fold = page.locator('.foot-toggle');
  if ((await fold.count()) && (await fold.getAttribute('aria-expanded')) === 'false') await fold.click();
  await page.selectOption('select:has(option[value="zh"])', 'zh');
  await page.waitForSelector('nav.nav:has-text("监控")');
  await page.selectOption('select:has(option[value="en"])', 'en');
  await page.waitForSelector('nav.nav:has-text("Monitors")');
});

await step('the name and the status page footer are one card', async () => {
  await page.goto(base + '/#/settings/branding');
  await page.waitForSelector('.style-btns');
  const cards = await page.locator('.card:has(input[name=support-text])').count();
  const same = await page.locator('.card:has(input[name=brand-name]):has(input[name=support-text])').count();
  if (cards !== 1 || same !== 1) throw new Error('the footer is not in the branding card: ' + cards + '/' + same);
});

await step('a registered style can be looked at but is not kept', async () => {
  await page.goto(base + '/#/settings/branding');
  await page.waitForSelector('.style-btns');
  const locked = page.locator('.style-btns').first().locator('.style-btn.locked').first();
  await locked.click();
  await page.waitForSelector('p:has-text("not saved")');
  const shown = await page.evaluate(() => document.documentElement.dataset.style);
  if (!shown || shown === 'classic') throw new Error('the preview did not change the style: ' + shown);
  const kept = await api('/preferences');
  if (kept.style) throw new Error('the preview was saved for the account: ' + JSON.stringify(kept));
  const other = await ctx.newPage();
  watch(other);
  await other.goto(base + '/#/');
  await other.waitForSelector('nav.nav, .nav');
  const there = await other.evaluate(() => document.documentElement.dataset.style);
  if (there && there !== 'classic') throw new Error('another tab shows the preview: ' + there);
  await other.close();
  await page.locator('button:has-text("Stop preview")').first().click();
  await page.waitForFunction(() => document.documentElement.dataset.style === 'classic');
});

await step('phones get no sideways scrolling', async () => {
  const state = await ctx.storageState();
  const phone = await browser.newContext({ viewport: { width: 390, height: 844 }, locale: 'en-US', storageState: state, isMobile: true });
  const p = await phone.newPage();
  watch(p);
  const mon = (await api('/monitors')).items.find((m) => m.target === '127.0.0.1:1').name;
  for (const route of ['#/', '#/monitors', '#/monitors/' + encodeURIComponent(mon), '#/alerts/channels', '#/alerts/contacts', '#/notices/pages', '#/settings']) {
    await p.goto(base + '/' + route);
    await p.waitForTimeout(800);
    const w = await p.evaluate(() => document.documentElement.scrollWidth);
    if (w > 392) {
      // Name the widest elements so the fix is easy to find.
      const wide = await p.evaluate(() => [...document.querySelectorAll('body *')]
        .filter((e) => e.getBoundingClientRect().right > 392)
        .slice(0, 6).map((e) => `${e.tagName.toLowerCase()}.${[...e.classList].join('.')} ${Math.round(e.getBoundingClientRect().right)}`).join(', '));
      throw new Error(`${route} is ${w}px wide: ${wide}`);
    }
  }
  // A phone has Classic and a short menu; other pages open the monitor list.
  await p.goto(base + '/#/events');
  await p.waitForTimeout(800);
  const hash = await p.evaluate(() => location.hash);
  if (!hash.startsWith('#/monitors')) throw new Error('a phone on #/events went to ' + hash);
  const look = await p.evaluate(() => ({ style: document.documentElement.dataset.style,
    nav: [...document.querySelectorAll('nav.nav a')].map((a) => a.getAttribute('href')) }));
  if (look.style !== 'classic') throw new Error('a phone shows ' + look.style);
  if (look.nav.join(' ') !== '#/monitors #/alerts #/settings') throw new Error('phone menu: ' + look.nav.join(' '));
  await phone.close();
});

await step('no script errors', async () => {
  if (errors.length) throw new Error(errors.join(' | '));
});

await browser.close();
console.log(failed ? `${failed} failed` : 'all passed');
process.exit(failed ? 1 : 0);
