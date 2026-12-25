// Every page style in every colour theme, light and dark, as a browser
// draws it: text can be read, nothing scrolls sideways, no page breaks.
//
//   go build -o bin/unagikuma ./cmd/unagikuma && node e2e/themes.cjs bin/unagikuma
//
// The tests in web/ check the colours a theme declares; this one checks
// what comes out where styles, themes and states meet. SHOTS=dir keeps a
// picture of the overview in each. Needs the same browser as editor.cjs.
'use strict';
const assert = require('node:assert');
const http = require('node:http');
const path = require('node:path');
const { base, run, fail } = require('./lib.cjs');

// In the page: every visible text whose contrast with what is behind it is
// below WCAG AA (4.5, or 3 for large text), worst first.
function unreadable() {
  const cv = document.createElement('canvas').getContext('2d', { willReadFrequently: true });
  const memo = new Map();
  const rgba = (c) => {
    if (!memo.has(c)) {
      cv.clearRect(0, 0, 1, 1); cv.fillStyle = '#000'; cv.fillStyle = c; cv.fillRect(0, 0, 1, 1);
      const d = cv.getImageData(0, 0, 1, 1).data;
      memo.set(c, [d[0], d[1], d[2], d[3] / 255]);
    }
    return memo.get(c);
  };
  const over = (a, b) => [0, 1, 2].map((i) => a[i] * a[3] + b[i] * (1 - a[3])).concat(1);
  const lum = (c) => { const f = [0, 1, 2].map((i) => { const v = c[i] / 255; return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }); return 0.2126 * f[0] + 0.7152 * f[1] + 0.0722 * f[2]; };
  const behind = (el) => { // null when a picture or a gradient is behind it
    const layers = [];
    for (let e = el; e; e = e.parentElement) {
      const s = getComputedStyle(e);
      if (s.backgroundImage !== 'none') return null;
      const c = rgba(s.backgroundColor);
      if (c[3] > 0) layers.push(c);
      if (c[3] === 1) break;
    }
    return layers.reverse().reduce((b, c) => over(c, b), [255, 255, 255, 1]);
  };
  const bad = [], seen = new Set();
  let texts = 0;
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n = walk.nextNode(); n; n = walk.nextNode()) {
    const el = n.parentElement, text = n.textContent.trim();
    if (!text || !el || seen.has(el) || el.closest('[disabled],[aria-disabled=true],[aria-hidden=true],option,script,style')) continue;
    seen.add(el);
    const r = el.getBoundingClientRect(), s = getComputedStyle(el);
    if (r.width < 2 || r.height < 2 || s.visibility !== 'visible') continue;
    let op = 1;
    for (let e = el; e; e = e.parentElement) op *= Number(getComputedStyle(e).opacity);
    const bg = behind(el);
    if (!bg || op === 0) continue;
    texts++;
    const fg = rgba(el instanceof SVGElement ? s.fill : s.color);
    const a = lum(over([fg[0], fg[1], fg[2], fg[3] * op], bg)), b = lum(bg);
    const ratio = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
    const px = parseFloat(s.fontSize), large = px >= 24 || px >= 18.66 && Number(s.fontWeight) >= 700;
    if (ratio < (large ? 3 : 4.5) - 0.05) bad.push({ ratio: +ratio.toFixed(2), what: `${el.tagName.toLowerCase()}.${String(el.getAttribute('class') || '')} "${text.slice(0, 30)}" in ${el.parentElement.className || el.parentElement.tagName}` });
  }
  return { texts, bad: bad.sort((x, y) => x.ratio - y.ratio).slice(0, 4), sideways: document.documentElement.scrollWidth - document.documentElement.clientWidth };
}

(async () => {
  const web = http.createServer((q, r) => { r.statusCode = q.url === '/bad' ? 503 : 200; setTimeout(() => r.end('ok'), q.url === '/slow' ? 80 : 0); }).listen(0, '127.0.0.1');
  await new Promise((r) => web.once('listening', r));
  const site = 'http://127.0.0.1:' + web.address().port;
  const conf = '$FILE revision=2026010101 interval=5s retry=1s timeout=2s attempts=1\n$SET engine.first-round-delay=0s\nlogc IN CHANNEL log\ndefault IN POLICY chain=logc\n' +
    `pay IN HTTP ${site}/bad title="Payment gateway" group="Core services" tags=env:prod\n` +
    `cart IN HTTP ${site}/bad title="Shopping cart" group="Core services"\n` +
    `slow IN HTTP ${site}/slow title="Order service" group="Core services" degraded=40ms tags=env:prod\n` +
    `off IN HTTP ${site}/a title="Paused service" group="Core services" disabled=yes\n` +
    Array.from({ length: 8 }, (_, i) => `svc${i} IN HTTP ${site}/${i} title="Service ${i}" group="Services"\n`).join('');
  const PAGES = ['/', '/monitors', '/monitors/pay', '/problems', '/alerts', '/events', '/monitors/new', '/config', '/settings', '/advanced'];
  await run(conf, async ({ page, step }) => {
    // A page without a failure, a slow monitor and a paused one would prove
    // little about their colours.
    await page.waitForFunction(async () => {
      const has = (await (await fetch('api/v1/monitors')).json()).items.map((r) => r.status);
      return has.length === 12 && !has.includes('pending') && ['critical', 'degraded', 'paused', 'ok'].every((x) => has.includes(x));
    }, null, { timeout: 20000 });
    const { styles, themes } = await page.evaluate(async () => {
      const [s, t] = await Promise.all([import(new URL('js/styles.js', document.baseURI).href), import(new URL('js/themes.js', document.baseURI).href)]);
      return { styles: s.brand.styles.map((x) => x.id), themes: ['brand.light', 'brand.dark', 'country'].concat(t.THEMES.flatMap((x) => [x.id + '.light', x.id + '.dark'])) };
    });
    if (!styles.includes('classic')) styles.unshift('classic');
    assert.ok(styles.length >= 4 && themes.length === 41, `${styles.length} styles, ${themes.length} themes`);
    let views = 0, texts = 0;
    const context = page.context(); // each style has a tab of its own, all at once
    await Promise.all(styles.map((style) => step(`${style}: ${PAGES.length} pages in ${themes.length} colour themes`, async () => {
      const tab = await context.newPage(), wrong = [];
      tab.on('pageerror', (e) => wrong.push('error on the page: ' + e.message));
      for (const p of PAGES) {
        await tab.goto(base + '/#' + p);
        await tab.waitForFunction(() => [...document.querySelectorAll('.page')].some((e) => e.innerText.length > 80), null, { timeout: 15000 });
        await tab.evaluate(async (id) => {
          if (window.look) return; // only the address behind # changed
          window.look = await import(new URL('js/styles.js', document.baseURI).href);
          const still = new CSSStyleSheet(); // not a <style>: the page's policy refuses those
          still.replaceSync('*,*::before,*::after{transition:none!important;animation:none!important}');
          document.adoptedStyleSheets = [still];
          await new Promise((done) => { const off = window.look.onStyleLoaded(() => { off(); done(); }); window.look.setPreviewStyle(id); });
        }, style);
        await tab.waitForTimeout(250);
        if (p === '/problems') await tab.locator('.twist').first().click(); // a machine's entry, opened
        for (const t of themes) {
          await tab.evaluate((w) => window.look.setPreviewTheme(w), t);
          const r = await tab.evaluate(unreadable);
          views++; texts += r.texts;
          if (r.texts < 5) wrong.push(`${p} ${t}: the page is empty`);
          if (r.sideways > 0) wrong.push(`${p} ${t}: scrolls sideways by ${r.sideways}px`);
          for (const b of r.bad) wrong.push(`${p} ${t}: ${b.ratio} ${b.what}`);
          if (process.env.SHOTS && p === '/') await tab.screenshot({ path: path.join(process.env.SHOTS, `${style}-${t}.png`) });
        }
      }
      await tab.close();
      for (const w of process.env.ALL ? wrong : wrong.slice(0, 12)) console.log(`     ${style} ${w}`);
      assert.equal(wrong.length, 0, wrong.length + ' wrong');
    })));
    console.log(`     ${styles.length} styles × ${themes.length} themes × ${PAGES.length} pages: ${views} views, ${texts} texts measured`);
  });
  web.close();
})().catch(fail);
