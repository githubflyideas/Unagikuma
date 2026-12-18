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

// The colour an administrator picks for the installation is what the page
// then shows, also when the account had a colour of its own (from the
// step above, or from one click of the palette button): it showed nothing.
await step('picking the installation colour shows it, over the account\'s own colour', async () => {
  try {
    if (!String((await api('/preferences')).skin || '')) throw new Error('the account has no colour of its own to start from');
    await page.goto(base + '#/settings/branding');
    await page.waitForSelector('.theme-grid .skin-cell');
    for (const [name, bg] of [['Ocean', '#f4f8f8'], ['Lavender', '#f8f6fd']]) {
      await page.click(`.theme-grid .skin-cell:has-text("${name}")`);
      await until(name + ' worn', async () => page.evaluate((want) => document.documentElement.style.getPropertyValue('--bg') === want, bg), 5000)
        .catch(async (e) => { throw new Error(e.message + ': --bg is ' + await page.evaluate(() => document.documentElement.style.getPropertyValue('--bg'))); });
    }
    if ((await api('/preferences')).skin) throw new Error('the account still has a colour of its own');
    // A reload keeps it.
    await page.reload();
    await page.waitForSelector('.theme-grid .skin-cell');
    const bg = await page.evaluate(() => document.documentElement.style.getPropertyValue('--bg'));
    if (bg !== '#f8f6fd') throw new Error('after a reload --bg is ' + bg);
  } finally {
    await page.evaluate(async () => { const m = await import('/js/api.js'); await m.api('PUT', '/branding', { theme: '' }); });
  }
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
  for (const style of ['classic', 'noc', 'retail', 'atelier']) {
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

// Text boxes count characters as the server does (code points): 40 emoji
// make a brand name, not 20.
await step('the brand name takes 40 emoji, as the server counts them', async () => {
  await page.goto(base + '#/settings/branding');
  const box = page.locator('input[name=brand-name]');
  await box.waitFor();
  await box.fill('🐻'.repeat(45));
  if ([...(await box.inputValue())].length !== 40) throw new Error('the box holds ' + [...(await box.inputValue())].length + ' characters');
  const saved = page.waitForResponse((r) => r.url().endsWith('/api/v1/branding') && r.request().method() === 'PUT', { timeout: 5000 });
  await box.blur();
  const r = await saved;
  if (r.status() !== 200) throw new Error('PUT /branding answered ' + r.status());
  if ((await api('/branding')).name !== '🐻'.repeat(40)) throw new Error('the name was not kept');
  // Put the name back the same way, so the rest of the run shows the usual one.
  await box.fill('');
  const back = page.waitForResponse((r) => r.url().endsWith('/api/v1/branding') && r.request().method() === 'PUT', { timeout: 5000 });
  await box.blur();
  await back;
  await page.reload();
  await page.waitForSelector('input[name=brand-name]');
  if ((await api('/branding')).name !== '') throw new Error('the name was not put back');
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
  // The box, the server and the API document count the same 64 characters
  // (code points, after the spaces around them): an emoji is one character,
  // as for the server, and the spaces around the text are not counted.
  const sent = [];
  const onReq = (r) => { const u = new URL(r.url()); if (u.pathname === '/api/v1/events' && u.searchParams.get('q')) sent.push(u.searchParams.get('q')); };
  page.on('request', onReq);
  const cases = [['x'.repeat(100), 'x'.repeat(64)], ['😀'.repeat(70), '😀'.repeat(64)], ['  ' + 'y'.repeat(64) + '  ', 'y'.repeat(64)]];
  for (const [typed, want] of cases) {
    sent.length = 0;
    await box.fill(typed);
    await until('the search for ' + [...want].length + ' characters', async () => sent.includes(want), 5000).catch((e) => {
      throw new Error(e.message + ' (box holds ' + [...(sent.at(-1) || '')].length + ' characters: ' + JSON.stringify((sent.at(-1) || '').slice(0, 12)) + '…)');
    });
    await page.waitForTimeout(300);
    if (await page.$('.banner.error')) throw new Error('the server refused ' + JSON.stringify(want.slice(0, 8)) + '…');
  }
  page.off('request', onReq);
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

// The marked row is the event at the moment, however many events follow it
// in the window (the first page holds only the newest 100), and nothing is
// marked once the window has moved off the moment. The log is served by a
// stand-in here, so the numbers are exact.
await step('the time machine marks the event at the moment, not the edge of a page', async () => {
  const T = Date.parse('2026-06-01T12:00:00Z');
  const evs = [];
  const add = (ms, msg) => evs.push({ id: evs.length + 1, at: new Date(ms).toISOString(), type: 'STATE', severity: 'info', monitor: 'tm-stub', message: msg });
  for (let i = 0; i < 20; i++) add(T - 3 * 3600e3 + i * 6e3, 'long before ' + i); // two to three hours before
  for (let i = 0; i < 20; i++) add(T - 50 * 60e3 + i * 60e3, 'before ' + i);
  add(T, 'ANCHOR');
  for (let i = 0; i < 150; i++) add(T + 60e3 + i * 20e3, 'after ' + i);
  let calls = 0;
  await page.route(/\/api\/v1\/events\?/, (route) => {
    const u = new URL(route.request().url());
    if (u.searchParams.get('monitor') !== 'tm-stub') return route.continue();
    calls++;
    const since = Date.parse(u.searchParams.get('since') || '0');
    const until = Date.parse(u.searchParams.get('until') || '9999-01-01');
    const before = Number(u.searchParams.get('before') || 1e12);
    const limit = Number(u.searchParams.get('limit') || 100);
    const hit = evs.filter((e) => Date.parse(e.at) >= since && Date.parse(e.at) <= until && e.id < before).sort((a, b) => b.id - a.id);
    const items = hit.slice(0, limit);
    const body = { items, next_cursor: hit.length > limit ? items[items.length - 1].id : 0 };
    return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
  });
  try {
    await page.goto(base + '#/events/events?' + new URLSearchParams({ at: new Date(T).toISOString(), monitor: 'tm-stub' }));
    await page.waitForSelector('.banner.tmachine');
    await until('the anchor marked', async () => {
      const m = await page.$$eval('.tbl.ev-rows tr.ev-mark', (r) => r.map((x) => x.textContent));
      return m.length === 1 && m[0].includes('ANCHOR');
    }, 10000).catch(async (e) => {
      const m = await page.$$eval('.tbl.ev-rows tr.ev-mark', (r) => r.map((x) => x.textContent.trim().slice(-30)));
      throw new Error(e.message + '; marked: ' + JSON.stringify(m) + ' after ' + calls + ' requests');
    });
    const rows = await eventRows();
    if (new Set(rows).size !== rows.length) throw new Error('a row is shown twice');
    // The marked row is brought into view (150 later events are above it),
    // says it is the moment, and stands out from the rows around it.
    await until('the moment in view', async () => page.$eval('.tbl.ev-rows tr.ev-mark', (r) => {
      const b = r.getBoundingClientRect();
      return b.top >= 0 && b.bottom <= innerHeight;
    }), 5000).catch(async (e) => {
      throw new Error(e.message + ': row at ' + await page.$eval('.tbl.ev-rows tr.ev-mark', (r) => Math.round(r.getBoundingClientRect().top)) + ' of ' + await page.evaluate(() => innerHeight));
    });
    const look = await page.$eval('.tbl.ev-rows tr.ev-mark', (r) => {
      const bg = (row) => getComputedStyle(row.querySelector('td')).backgroundColor;
      return { label: (r.querySelector('.tm-here') || {}).textContent || '', mark: bg(r), next: bg(r.nextElementSibling || r.previousElementSibling) };
    });
    if (!look.label.trim()) throw new Error('the marked row does not say it is the moment');
    if (look.mark === look.next) throw new Error('the marked row looks like its neighbours: ' + look.mark);
    // Nothing stray under the list once the last page is read (a 0 showed).
    const after = await page.$eval('.card.scroll', (c) => (c.nextSibling && c.nextSibling.textContent || '').trim());
    if (after === '0') throw new Error('a stray 0 under the list');
    // A moment in the past does not change with new events: the live stream
    // (here a new event every few hundred milliseconds) does not reload it.
    await page.route(/\/api\/v1\/stream/, (route) => route.fulfill({ status: 200, contentType: 'text/event-stream', body: 'retry: 300\nevent: event\ndata: {}\n\n' }));
    await page.reload();
    await until('the anchor marked again', async () => (await page.$$('.tbl.ev-rows tr.ev-mark')).length === 1, 10000);
    await page.waitForTimeout(1500);
    const settled = calls;
    await page.waitForTimeout(4000);
    await page.unroute(/\/api\/v1\/stream/);
    if (calls !== settled) throw new Error(`the moment was fetched ${calls - settled} more times while events streamed in`);
    // Two hours earlier: the window ends an hour before the moment.
    await page.click('.banner.tmachine button:has-text("earlier")');
    await page.click('.banner.tmachine button:has-text("earlier")');
    await until('the earlier window', async () => (await eventRows()).some((r) => r.includes('long before')), 10000);
    const marked = await page.$$('.tbl.ev-rows tr.ev-mark');
    if (marked.length) throw new Error('an event is marked in a window without the moment');
  } finally {
    await page.unroute(/\/api\/v1\/events\?/);
    await page.unroute(/\/api\/v1\/stream/).catch(() => {});
  }
});

// A dialog is drawn above every menu and bar of every style: its title, its
// middle and its close button are what a click there reaches. In Modern
// Dashboard the account window sat inside the hidden side menu; in
// Craftsman Workshop the top bar covered the title and the search.
const setStyle = (s) => page.evaluate(async (x) => { const m = await import('/js/api.js'); await m.api('PUT', '/branding', { style: x }); }, s);
const coveredPoints = (sel) => page.evaluate((sel) => {
  const box = [...document.querySelectorAll(sel)].find((e) => e.getBoundingClientRect().width > 0);
  if (!box) return ['no ' + sel];
  const r = box.getBoundingClientRect();
  const pts = { 'top left': [r.left + 12, r.top + 12], middle: [r.left + r.width / 2, r.top + r.height / 2], 'top right': [r.right - 12, r.top + 12] };
  const bad = [];
  for (const [name, [x, y]] of Object.entries(pts)) {
    const hit = document.elementFromPoint(x, y);
    if (!hit || !box.contains(hit)) bad.push(name + ' under ' + (hit ? hit.tagName.toLowerCase() + '.' + String(hit.className).split(' ')[0] : 'nothing'));
  }
  return bad;
}, sel);
await step('dialogs are drawn above the menus in every style', async () => {
  const bad = [];
  try {
    for (const style of ['classic', 'noc', 'retail', 'atelier']) {
      await setStyle(style);
      await page.goto(base + '#/');
      await page.reload();
      await page.waitForSelector('.main', { timeout: 8000 });
      await page.waitForTimeout(400);
      const who = page.locator('.acct-user').filter({ visible: true }).first();
      if (!(await who.count())) { bad.push(`${style}: no account button`); continue; }
      await who.click({ timeout: 4000 });
      await page.waitForSelector('.modal-bg .modal', { timeout: 4000 }).catch(() => {});
      const shown = await page.evaluate(() => {
        const m = document.querySelector('.modal-bg .modal');
        return m ? m.getBoundingClientRect().width : 0;
      });
      if (shown < 100) bad.push(`${style}: the account window is not shown`);
      else for (const b of await coveredPoints('.modal-bg .modal')) bad.push(`${style} account window: ${b}`);
      await page.keyboard.press('Escape');
      await page.waitForTimeout(200);
      await page.keyboard.press('Control+k');
      if (!(await page.waitForSelector('.pal', { timeout: 4000 }).catch(() => null))) { bad.push(`${style}: the search did not open`); continue; }
      for (const b of await coveredPoints('.pal')) bad.push(`${style} search: ${b}`);
      await page.keyboard.press('Escape');
    }
  } finally {
    await setStyle('classic');
  }
  if (bad.length) throw new Error(bad.join('; '));
});

// Every part of the page that waits for a style sheet hears it load (the
// console's own listener used to replace the one that rescales the layout).
await step('every listener hears a style sheet load', async () => {
  const heard = await page.evaluate(async () => {
    const s = await import('/js/styles.js');
    const got = [];
    const a = s.onStyleLoaded(() => got.push('a'));
    const b = s.onStyleLoaded(() => got.push('b'));
    s.applyStyle('classic');
    await new Promise((r) => setTimeout(r, 50));
    a(); b();
    return got.join('');
  });
  if (heard !== 'ab') throw new Error('heard: ' + JSON.stringify(heard));
});

// A window takes the keyboard when it opens, keeps Tab inside it, and gives
// the keyboard back to what opened it when it closes.
await step('a dialog takes the keyboard, keeps it inside, and gives it back', async () => {
  await page.goto(base + '#/');
  await page.reload();
  await page.waitForSelector('nav.nav');
  const opener = page.locator('.acct-user').filter({ visible: true }).first();
  await opener.focus();
  await opener.evaluate((e) => { e.dataset.opener = '1'; });
  await opener.click();
  await page.waitForSelector('.modal-bg .modal');
  const bad = [];
  const inside = () => page.evaluate(() => !!(document.activeElement && document.activeElement.closest('.modal')));
  await page.waitForFunction(() => !!(document.activeElement && document.activeElement.closest('.modal')), null, { timeout: 2000 }).catch(() => {});
  if (!(await inside())) bad.push('the keyboard stayed outside when the window opened');
  const named = await page.evaluate(() => {
    const m = document.querySelector('.modal');
    const id = m.getAttribute('aria-labelledby');
    const h = id && document.getElementById(id);
    return !!(h && h.textContent.trim());
  });
  if (!named) bad.push('the window has no name for a screen reader (aria-labelledby)');
  for (let i = 0; i < 14; i++) {
    await page.keyboard.press(i % 5 === 4 ? 'Shift+Tab' : 'Tab');
    if (!(await inside())) { bad.push('Tab left the window at press ' + (i + 1)); break; }
  }
  await page.keyboard.press('Escape');
  // The keyboard goes back when the window is taken down, which a busy page
  // may do a little later: wait for it, not a fixed time.
  await page.waitForFunction(() => !!(document.activeElement && document.activeElement.dataset.opener), null, { timeout: 3000 }).catch(() => {});
  const back = await page.evaluate(() => !!(document.activeElement && document.activeElement.dataset.opener));
  if (!back) bad.push('the keyboard did not return to the button that opened the window');
  // The monitor drawer does the same.
  await page.evaluate(() => dispatchEvent(new CustomEvent('unagikuma:monitor', { detail: 'down' })));
  await page.waitForSelector('aside.drawer');
  await page.waitForTimeout(300);
  if (!(await page.evaluate(() => !!(document.activeElement && document.activeElement.closest('aside.drawer'))))) bad.push('the keyboard stayed outside when the drawer opened');
  for (let i = 0; i < 25; i++) {
    await page.keyboard.press('Tab');
    if (!(await page.evaluate(() => !!(document.activeElement && document.activeElement.closest('aside.drawer'))))) { bad.push('Tab left the drawer at press ' + (i + 1)); break; }
  }
  await page.keyboard.press('Escape');
  if (bad.length) throw new Error(bad.join('; '));
});

// The menu entry of the open page says so to a screen reader.
await step('the open page is marked in the menu', async () => {
  await page.goto(base + '#/monitors');
  await page.waitForSelector('nav.nav a.on');
  const marks = await page.$$eval('nav.nav a', (as) => as.map((a) => [a.classList.contains('on'), a.getAttribute('aria-current')]));
  const bad = marks.filter(([on, cur]) => on !== (cur === 'page'));
  if (!marks.some(([on]) => on) || bad.length) throw new Error('aria-current: ' + JSON.stringify(marks));
});

// The monitors of the overview can be reached and opened with the keyboard.
await step('the hive can be used with the keyboard', async () => {
  await page.goto(base + '#/');
  await page.waitForSelector('.hive g.hex', { timeout: 8000 });
  const cell = await page.$eval('.hive g.hex', (g) => ({ tab: g.getAttribute('tabindex'), role: g.getAttribute('role'), name: g.getAttribute('aria-label') }));
  if (cell.tab !== '0' || !cell.role || !cell.name) throw new Error('a hive cell: ' + JSON.stringify(cell));
  await page.locator('.hive g.hex').first().focus();
  await page.keyboard.press('Enter');
  await page.waitForSelector('aside.drawer', { timeout: 4000 });
  await page.keyboard.press('Escape');
});

// A brand change shows in a window that is already open, without a reload.
await step('a new logo and name reach another open window', async () => {
  await page.goto(base + '#/');
  await page.waitForSelector('nav.nav');
  const other = await ctx.newPage();
  try {
    await other.goto(base + '#/');
    await other.waitForSelector('nav.nav');
    const before = await other.$eval('.brand-logo img', (i) => i.getAttribute('src'));
    await page.evaluate(async () => {
      const c = document.createElement('canvas');
      c.width = 96; c.height = 96;
      c.getContext('2d').fillRect(0, 0, 96, 96);
      const blob = await new Promise((r) => c.toBlob(r, 'image/png'));
      const m = await import('/js/api.js');
      await m.api('PUT', '/branding/logo', blob, { 'Content-Type': 'image/png' });
      await m.api('PUT', '/branding', { name: 'Harbour Live' });
    });
    await other.waitForFunction(() => document.querySelector('.brand-name a') && document.querySelector('.brand-name a').textContent.includes('Harbour Live'), null, { timeout: 8000 });
    const after = await other.$eval('.brand-logo img', (i) => i.getAttribute('src'));
    if (after === before) throw new Error('the logo address did not change: ' + after);
    await other.waitForFunction(() => { const i = document.querySelector('.brand-logo img'); return i && i.complete && i.naturalWidth === 96; }, null, { timeout: 8000 });
    if (!(await other.title()).includes('Harbour Live') && !(await other.title()).includes('Unagikuma')) throw new Error('title: ' + (await other.title()));
  } finally {
    await page.evaluate(async () => { const m = await import('/js/api.js'); await m.api('DELETE', '/branding/logo'); await m.api('PUT', '/branding', { name: '' }); });
    await other.close();
  }
});

// Signing out leaves nothing of the account's colours on the sign-in page,
// neither its own theme nor one previewed in this tab.
await step('signing out drops the account theme and a previewed one', async () => {
  await page.goto(base + '#/');
  await page.reload();
  await page.waitForSelector('nav.nav');
  await page.evaluate(async () => {
    const s = await import('/js/styles.js');
    s.applySkin('sakura');
    s.setPreviewTheme('ocean.dark');
  });
  if (await page.evaluate(() => document.documentElement.dataset.theme) !== 'industrial') throw new Error('the preview was not worn');
  await page.locator('.acct-out').filter({ visible: true }).first().click();
  await page.waitForSelector('input[autocomplete=username]');
  const left = await page.evaluate(() => ({
    preview: sessionStorage.getItem('unagikuma.preview.theme') || '',
    theme: document.documentElement.dataset.theme || '',
    bg: document.documentElement.style.getPropertyValue('--bg'),
  }));
  if (left.preview || left.theme === 'industrial' || left.bg) throw new Error('left on the sign-in page: ' + JSON.stringify(left));
  // A reload must not bring the account's theme back either.
  await page.reload();
  await page.waitForSelector('input[autocomplete=username]');
  const bg = await page.evaluate(() => document.documentElement.style.getPropertyValue('--bg'));
  if (bg) throw new Error('the account theme came back after a reload: --bg ' + bg);
});

if (errors.length) {
  failed++;
  console.log('FAIL page errors: ' + errors.join(' | '));
}
await browser.close();
process.exit(failed ? 1 : 0);
