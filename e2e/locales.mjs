// Locale × width checks: the Modern Dashboard top menu stays on one
// row (overflow goes into More), and the Craftsman Workshop monitor
// table keeps its Edit column on screen. Screenshots go to OUTDIR.
// Usage: node e2e/locales.mjs http://127.0.0.1:PORT OUTDIR
import { createRequire } from 'module';
const require = createRequire(import.meta.url);
const { chromium } = require('playwright');
import { mkdirSync } from 'fs';

const [base, out] = process.argv.slice(2);
const exe = process.env.UNAGIKUMA_E2E_CHROME;
const sweepPalettes = process.env.UNAGIKUMA_E2E_PALETTES === '1';
const PALETTES = ['calm', 'perfume', 'country', 'industrial', 'passion'];
const WIDTHS = [
  { name: '1280', width: 1280, height: 800 },
  { name: '1024', width: 1024, height: 800 },
  { name: 'phone', width: 390, height: 844, mobile: true },
];

mkdirSync(out, { recursive: true });
const browser = await chromium.launch(exe ? { executablePath: exe } : {});
const errors = [];
let failed = 0;
const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, locale: 'en-US' });
const page = await ctx.newPage();
page.on('pageerror', (e) => errors.push(e.message));

async function step(name, fn) {
  try {
    await fn();
    console.log('ok   ' + name);
  } catch (e) {
    failed++;
    console.log('FAIL ' + name + ': ' + (e && e.message ? e.message.split('\n')[0] : e));
    await page.screenshot({ path: `${out}/${name.replace(/\W+/g, '-')}.png`, fullPage: true }).catch(() => {});
  }
}

async function csrfHeaders() {
  const s = await page.evaluate(async () => (await fetch('/api/v1/session')).json());
  return { 'Content-Type': 'application/json', 'X-Unagikuma-CSRF': s.csrf };
}

async function setPrefs(lang, style) {
  const headers = await csrfHeaders();
  const body = { lang, style };
  const res = await page.evaluate(async ({ headers, body }) => {
    const r = await fetch('/api/v1/preferences', { method: 'PUT', headers, body: JSON.stringify(body) });
    return { status: r.status, text: await r.text() };
  }, { headers, body });
  if (res.status !== 200) throw new Error('preferences ' + res.status + ' ' + res.text);
  await page.evaluate(({ lang }) => {
    try { localStorage.setItem('unagikuma.lang', lang); } catch { /* ignore */ }
  }, { lang });
  await page.reload({ waitUntil: 'domcontentloaded' });
}

async function setPalette(name) {
  await page.evaluate((name) => {
    const id = (document.documentElement.dataset.install || '').replace(/[^0-9A-Za-z_-]/g, '');
    const key = id ? 'unagikuma.' + id + '.palette' : 'unagikuma.palette';
    localStorage.setItem(key, name);
  }, name);
  await page.reload({ waitUntil: 'domcontentloaded' });
}

async function shot(style, lang, widthName, palette) {
  const pal = palette || 'default';
  await page.screenshot({ path: `${out}/${style}-${lang}-${widthName}-${pal}.png`, fullPage: false });
}

function menuRows() {
  return page.evaluate(() => {
    const nav = document.querySelector('nav.top-nav');
    if (!nav) return { present: false };
    const cut = nav.getAttribute('data-cut');
    const sw = Math.round(nav.scrollWidth), cw = Math.round(nav.clientWidth);
    const visible = [...nav.children].filter((n) => !n.hidden && !n.classList.contains('is-overflow'));
    const tops = visible.map((n) => n.getBoundingClientRect().top).sort((a, b) => a - b);
    let rows = 0, last = -999;
    for (const top of tops) {
      if (top - last > 4) { rows++; last = top; }
    }
    const r = nav.getBoundingClientRect();
    const overflow = visible.flatMap((n) => {
      const b = n.getBoundingClientRect();
      const dxR = b.right - r.right, dxL = r.left - b.left, dy = b.bottom - r.bottom;
      if (dxR > 3 || dxL > 3 || dy > 3) {
        return [(n.innerText || '').replace(/\s+/g, ' ').trim() + ' dR=' + dxR.toFixed(1) + ' dL=' + dxL.toFixed(1) + ' nav=' + Math.round(r.width) + 'x' + Math.round(r.height)];
      }
      return [];
    });
    return { present: true, rows, height: Math.round(r.height), navWidth: Math.round(r.width), scroll: sw, client: cw, cut, overflow, labels: visible.map((n) => (n.innerText || '').replace(/\s+/g, ' ').trim()) };
  });
}

function tableClip() {
  return page.evaluate(() => {
    const wrap = document.querySelector('.page.list .tbl-wrap, .tbl-wrap');
    const act = document.querySelector('.tbl td.act, .tbl th.act, .tbl td.act a, .tbl a.btn');
    if (!wrap) return { present: false };
    const wr = wrap.getBoundingClientRect();
    const last = document.querySelector('.tbl tbody tr td.act') || document.querySelector('.tbl tbody tr td:last-child');
    if (!last) return { present: true, empty: true };
    const b = last.getBoundingClientRect();
    const side = document.querySelector('aside.side, .side');
    const sr = side ? side.getBoundingClientRect() : null;
    // Side rail on the right (atelier) must not cover the Edit button.
    const covered = sr && sr.width > 0 && b.right > sr.left + 2 && b.left < sr.right - 2 && b.bottom > sr.top && b.top < sr.bottom;
    return {
      present: true,
      clipped: b.right > wr.right + 2 || b.left < wr.left - 2 || covered,
      covered: !!covered,
      actRight: Math.round(b.right),
      wrapRight: Math.round(wr.right),
      sideLeft: sr ? Math.round(sr.left) : 0,
      text: (last.innerText || '').trim(),
      // The sticky Edit cell must be opaque, or the columns scrolled
      // under it show through around the button.
      actBg: getComputedStyle(last).backgroundColor,
      headBg: (() => { const h = document.querySelector('.tbl thead th.act'); return h ? getComputedStyle(h).backgroundColor : 'none'; })(),
      // Navigation labels shown in full (no word cut at the tab edge).
      navCut: [...document.querySelectorAll('nav.nav a .lbl')].filter((l) => {
        if (getComputedStyle(l).opacity === '0' || l.offsetParent === null) return false;
        const r = l.getBoundingClientRect();
        return l.scrollWidth > l.clientWidth + 1 || l.scrollHeight > l.clientHeight + 1 || r.right > window.innerWidth + 1;
      }).map((l) => (l.innerText || '').trim()),
    };
  });
}

// transparent reports a CSS colour that lets what is under it show through.
function transparent(c) {
  if (!c || c === 'transparent') return true;
  const m = c.match(/rgba?\(([^)]*)\)/);
  if (!m) return false;
  const parts = m[1].split(/[ ,\/]+/).filter(Boolean);
  return parts.length === 4 && parseFloat(parts[3]) < 1;
}

await step('first run creates the admin', async () => {
  await page.goto(base);
  await page.fill('input[autocomplete=username]', 'admin');
  await page.locator('input[autocomplete=new-password]').nth(0).fill('ui-test-pass-1');
  await page.locator('input[autocomplete=new-password]').nth(1).fill('ui-test-pass-1');
  await page.click('.auth .btn.primary');
  await page.waitForSelector('nav.nav');
});

const langs = await page.evaluate(async () => {
  const r = await fetch('/api/v1/languages');
  const data = await r.json();
  return (data.items || data).map((l) => l.code || l);
});
if (!langs || !langs.length) throw new Error('no languages');
const only = process.env.UNAGIKUMA_E2E_LANGS;
const langsRun = only ? only.split(',').map((s) => s.trim()).filter(Boolean) : langs;
console.log('languages ' + langsRun.join(','));

const palettes = sweepPalettes ? PALETTES : [null];

for (const lang of langsRun) {
  for (const pal of palettes) {
    await step('noc menu ' + lang + (pal ? ' ' + pal : ''), async () => {
      await setPrefs(lang, 'noc');
      if (pal) await setPalette(pal);
      for (const w of WIDTHS) {
        if (w.mobile) {
          // A phone always uses Classic with a short side menu.
          await page.setViewportSize({ width: w.width, height: w.height });
          await page.goto(base + '/#/monitors');
          await page.waitForTimeout(400);
          await shot('noc', lang, w.name, pal);
          continue;
        }
        await page.setViewportSize({ width: w.width, height: w.height });
        await page.goto(base + '/#/monitors');
        await page.waitForSelector('nav.top-nav', { timeout: 8000 });
        await page.waitForTimeout(700);
        const m = await menuRows();
        if (!m.present) throw new Error(w.name + ': no top-nav');
        if (m.rows > 1) throw new Error(w.name + ': menu wrapped into ' + m.rows + ' rows (' + m.labels.join(' | ') + ')');
        if (m.overflow.length) throw new Error(w.name + ': overflow ' + m.overflow.join(' | ') + ' cut=' + m.cut + ' scroll=' + m.scroll + ' client=' + m.client);
        await shot('noc', lang, w.name, pal);
      }
    });

    await step('atelier table ' + lang + (pal ? ' ' + pal : ''), async () => {
      await setPrefs(lang, 'atelier');
      if (pal) await setPalette(pal);
      for (const w of WIDTHS) {
        await page.setViewportSize({ width: w.width, height: w.height });
        await page.goto(base + '/#/monitors');
        await page.waitForSelector('.tbl, .mon-table, .page.list', { timeout: 8000 });
        await page.waitForTimeout(700);
        const t = await tableClip();
        if (!t.present || t.empty) throw new Error(w.name + ': monitor table has no rows (cannot check the Edit column)');
        if (t.clipped) {
          throw new Error(w.name + ': Edit column clipped (act ' + t.actRight + ' wrap ' + t.wrapRight + ' text ' + JSON.stringify(t.text) + ')');
        }
        // A phone shows one card per monitor: the Edit cell is not sticky there.
        if (!w.mobile && (transparent(t.actBg) || (t.headBg !== 'none' && transparent(t.headBg)))) {
          await shot('atelier', lang, w.name, pal);
          throw new Error(w.name + ': the sticky Edit column is see-through (cell ' + t.actBg + ', head ' + t.headBg + ')');
        }
        // On a phone the menu is a drawer, off screen until opened.
        if (!w.mobile && t.navCut.length) {
          await shot('atelier', lang, w.name, pal);
          throw new Error(w.name + ': navigation labels cut: ' + t.navCut.join(' | '));
        }
        await shot('atelier', lang, w.name, pal);
      }
    });
  }
}

await step('no script errors', async () => {
  if (errors.length) throw new Error(errors.join(' | '));
});

await browser.close();
console.log(failed ? `${failed} failed` : 'all passed');
process.exit(failed ? 1 : 0);
