// Locale × width checks: the Modern Dashboard top menu stays on one
// row (overflow goes into More), and the Craftsman Workshop monitor
// table keeps its Edit column on screen. At 1280, table headers and
// chrome labels (nav, tabs, chips, buttons) stay on one line, and the
// brand line always shows the version in full. Screenshots go to OUTDIR.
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

// The registered styles cannot be kept on this (unregistered) installation:
// they are looked at the way a person does, as a preview in this tab.
const FREE_STYLES = ['classic'];

async function setPrefs(lang, style) {
  const headers = await csrfHeaders();
  const body = FREE_STYLES.includes(style) ? { lang, style } : { lang };
  const res = await page.evaluate(async ({ headers, body }) => {
    const r = await fetch('/api/v1/preferences', { method: 'PUT', headers, body: JSON.stringify(body) });
    return { status: r.status, text: await r.text() };
  }, { headers, body });
  if (res.status !== 200) throw new Error('preferences ' + res.status + ' ' + res.text);
  await page.evaluate(({ lang, style, free }) => {
    try { localStorage.setItem('unagikuma.lang', lang); } catch { /* ignore */ }
    try {
      const id = (document.documentElement.dataset.install || '').replace(/[^0-9A-Za-z_-]/g, '');
      const key = id ? 'unagikuma.' + id + '.preview.style' : 'unagikuma.preview.style';
      if (free) sessionStorage.removeItem(key); else sessionStorage.setItem(key, style);
    } catch { /* ignore */ }
  }, { lang, style, free: FREE_STYLES.includes(style) });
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


// listLayout measures the monitor list and the top bar. One rule for every
// language: the table fits its card (no sideways scroll), every column that
// is shown lies inside it, and no header element lies on another.
function listLayout() {
  return page.evaluate(() => {
    const vis = (e) => e && e.getClientRects().length > 0 && getComputedStyle(e).visibility !== 'hidden';
    const wrap = document.querySelector('.tbl-wrap');
    const res = { present: !!wrap, hscroll: 0, outside: [], overlaps: [], docScroll: 0, placeholder: '', editionEllipsis: true };
    if (!wrap) return res;
    const wr = wrap.getBoundingClientRect();
    res.hscroll = Math.max(0, wrap.scrollWidth - wrap.clientWidth);
    res.docScroll = Math.max(0, document.documentElement.scrollWidth - window.innerWidth);
    const cells = [...document.querySelectorAll('.tbl thead th'), ...(document.querySelector('.tbl tbody tr') ? [...document.querySelector('.tbl tbody tr').children] : [])];
    for (const c of cells) {
      if (!vis(c)) continue;
      const b = c.getBoundingClientRect();
      if (b.width > 0 && (b.left < wr.left - 1 || b.right > wr.right + 1)) res.outside.push((c.innerText || c.className || c.tagName).trim().slice(0, 24) + ' [' + Math.round(b.left) + '-' + Math.round(b.right) + '] wrap [' + Math.round(wr.left) + '-' + Math.round(wr.right) + ']');
    }
    // Header elements: brand text box, the page title's text, the search box and its parts.
    const rect = (e) => { const b = e.getBoundingClientRect(); return { l: b.left, r: b.right, t: b.top, b: b.bottom }; };
    const textRect = (e) => { const rg = document.createRange(); rg.selectNodeContents(e); const b = rg.getBoundingClientRect(); return { l: b.left, r: b.right, t: b.top, b: b.bottom }; };
    const parts = [];
    const brandText = document.querySelector('.brand > div:last-child');
    if (vis(brandText)) parts.push(['brand', rect(brandText)]);
    const logo = document.querySelector('.brand .logo-cycle');
    if (vis(logo)) parts.push(['logo', rect(logo)]);
    const crumbs = document.querySelector('.top .crumbs');
    if (vis(crumbs) && (crumbs.innerText || '').trim()) parts.push(['title', textRect(crumbs)]);
    const search = document.querySelector('.top .search');
    if (vis(search)) {
      parts.push(['search', rect(search)]);
      const kids = [...search.children].filter(vis);
      for (let i = 0; i < kids.length; i++) for (let j = i + 1; j < kids.length; j++) {
        const a = rect(kids[i]), b = rect(kids[j]);
        if (a.l < b.r - 1 && b.l < a.r - 1 && a.t < b.b && b.t < a.b) res.overlaps.push('search ' + kids[i].tagName.toLowerCase() + '/' + kids[j].tagName.toLowerCase());
      }
      const input = search.querySelector('input');
      if (input) res.placeholder = getComputedStyle(input).textOverflow;
    }
    const ed = document.querySelector('.brand .edition');
    const edLabel = document.querySelector('.brand .edition-label') || ed;
    if (vis(edLabel)) res.editionEllipsis = getComputedStyle(edLabel).textOverflow === 'ellipsis';
    for (let i = 0; i < parts.length; i++) for (let j = i + 1; j < parts.length; j++) {
      const a = parts[i][1], b = parts[j][1];
      if (a.l < b.r - 1 && b.l < a.r - 1 && a.t < b.b - 1 && b.t < a.b - 1) res.overlaps.push(parts[i][0] + '/' + parts[j][0]);
    }
    return res;
  });
}

function visibleEl(el) {
  if (!el) return false;
  const cs = getComputedStyle(el);
  if (cs.display === 'none' || cs.visibility === 'hidden' || Number(cs.opacity) === 0) return false;
  if (el.offsetParent === null && cs.position !== 'fixed' && cs.position !== 'sticky') return false;
  const b = el.getBoundingClientRect();
  return b.width >= 1 && b.height >= 1 && b.bottom > 0 && b.top < window.innerHeight && b.right > 0 && b.left < window.innerWidth;
}

// lineCount is the number of text rows drawn for an element (1 is one line).
function lineCount(el) {
  const range = document.createRange();
  range.selectNodeContents(el);
  const rects = [...range.getClientRects()].filter((r) => r.width >= 1 && r.height >= 1);
  if (!rects.length) return 0;
  const tops = [];
  for (const r of rects) {
    if (!tops.some((t) => Math.abs(t - r.top) < 3)) tops.push(r.top);
  }
  return tops.length;
}

function chromeFit() {
  return page.evaluate(() => {
    const visibleEl = (el) => {
      if (!el) return false;
      const cs = getComputedStyle(el);
      if (cs.display === 'none' || cs.visibility === 'hidden' || Number(cs.opacity) === 0) return false;
      if (el.offsetParent === null && cs.position !== 'fixed' && cs.position !== 'sticky') return false;
      const b = el.getBoundingClientRect();
      return b.width >= 1 && b.height >= 1 && b.bottom > 0 && b.top < window.innerHeight && b.right > 0 && b.left < window.innerWidth;
    };
    const lineCount = (el) => {
      const range = document.createRange();
      range.selectNodeContents(el);
      const rects = [...range.getClientRects()].filter((r) => r.width >= 1 && r.height >= 1);
      if (!rects.length) return 0;
      const tops = [];
      for (const r of rects) {
        if (!tops.some((t) => Math.abs(t - r.top) < 3)) tops.push(r.top);
      }
      return tops.length;
    };
    const wrap = (el, n) => {
      const text = (el.innerText || '').replace(/\s+/g, ' ').trim();
      if (!text || n <= 1) return null;
      return text.slice(0, 40) + ' (' + n + ' lines)';
    };
    const headers = [];
    for (const el of document.querySelectorAll('.tbl thead th')) {
      if (!visibleEl(el)) continue;
      const n = lineCount(el);
      const w = wrap(el, n);
      if (w) headers.push(w);
    }
    const chrome = [];
    const sels = ['nav.nav a .lbl', 'nav.top-nav a .lbl', '.tabs a', '.seg button', '.mon-head .btn', '.mon-head a.btn', '.chips .chip'];
    for (const sel of sels) {
      for (const el of document.querySelectorAll(sel)) {
        if (!visibleEl(el)) continue;
        const n = lineCount(el);
        const w = wrap(el, n);
        if (w) chrome.push((sel.split(' ')[0]) + ': ' + w);
      }
    }
    const ed = document.querySelector('.brand .edition');
    let version = { shown: false, ok: true, why: '' };
    if (visibleEl(ed)) {
      const ver = ed.querySelector('.edition-ver');
      const title = ed.getAttribute('title') || '';
      const m = title.match(/·\s*(\S+)\s*$/);
      const want = m ? m[1] : '';
      if (!ver) {
        const text = (ed.innerText || '').replace(/\s+/g, ' ').trim();
        const clipped = ed.scrollWidth > ed.clientWidth + 1;
        const has = !want || text.toLowerCase().includes(want.toLowerCase());
        version = { shown: true, ok: has && !clipped, why: !has ? ('version missing from brand line: ' + JSON.stringify(text)) : (clipped ? 'brand line cuts the version' : '') };
      } else {
        const text = (ver.innerText || '').replace(/\s+/g, ' ').trim();
        const b = ver.getBoundingClientRect();
        let why = '';
        if (want && !text.toLowerCase().includes(want.toLowerCase())) why = 'version text incomplete: ' + JSON.stringify(text);
        if (ver.scrollWidth > ver.clientWidth + 1) why = why || 'version element is clipped';
        const box = document.querySelector('.brand > div:last-child') || ed;
        const br = box.getBoundingClientRect();
        if (b.right > br.right + 1 || b.left < br.left - 1) why = why || 'version clipped by the brand box';
        let p = ver.parentElement;
        while (p && p !== document.body) {
          const cs = getComputedStyle(p);
          if (cs.overflowX === 'hidden' || cs.overflowX === 'clip') {
            const pr = p.getBoundingClientRect();
            if (b.right > pr.right + 1 || b.left < pr.left - 1) why = why || 'version clipped by ' + (p.className || p.tagName);
          }
          p = p.parentElement;
        }
        version = { shown: true, ok: !why, why };
      }
    }
    return { headers, chrome, version };
  });
}

async function assertListLayout(style, lang, w, pal) {
  const L = await listLayout();
  if (!L.present) return;
  const bad = [];
  if (L.hscroll > 1) bad.push('the table scrolls sideways by ' + L.hscroll + 'px');
  if (L.docScroll > 1) bad.push('the page scrolls sideways by ' + L.docScroll + 'px');
  if (L.outside.length) bad.push('columns outside the card: ' + L.outside.join('; '));
  if (L.overlaps.length) bad.push('header elements overlap: ' + L.overlaps.join(', '));
  if (!w.mobile && L.placeholder && L.placeholder !== 'ellipsis') bad.push('search box cuts its text without an ellipsis (' + L.placeholder + ')');
  if (!L.editionEllipsis) bad.push('the brand line is cut without an ellipsis');
  if (!w.mobile) {
    const C = await chromeFit();
    if (C.version.shown && !C.version.ok) bad.push('version not fully visible: ' + C.version.why);
    if (w.width === 1280) {
      if (C.headers.length) bad.push('table headers wrap: ' + C.headers.join('; '));
      if (C.chrome.length) bad.push('labels wrap: ' + C.chrome.join('; '));
    }
  }
  if (bad.length) {
    await shot(style, lang, w.name, pal);
    throw new Error(w.name + ': ' + bad.join(' | '));
  }
}

async function assertChromePages(style, lang, w, pal) {
  if (w.width !== 1280) return;
  const pages = ['/#/alerts', '/#/events', '/#/config', '/#/problems', '/#/notices', '/#/settings', '/#/advanced'];
  for (const hash of pages) {
    await page.goto(base + hash);
    // Either the top menu or a visible side menu (the side nav is hidden in
    // Modern Dashboard, and Playwright would otherwise wait on that hidden node).
    await page.waitForFunction(() => {
      return [...document.querySelectorAll('nav.top-nav, .chrome-side nav.nav')].some((el) => {
        const cs = getComputedStyle(el);
        return el.getClientRects().length > 0 && cs.display !== 'none' && cs.visibility !== 'hidden' && Number(cs.opacity) !== 0;
      });
    }, { timeout: 8000 });
    await page.waitForTimeout(400);
    const C = await chromeFit();
    const bad = [];
    if (C.version.shown && !C.version.ok) bad.push('version not fully visible: ' + C.version.why);
    if (C.chrome.length) bad.push('labels wrap: ' + C.chrome.join('; '));
    if (C.headers.length) bad.push('table headers wrap: ' + C.headers.join('; '));
    if (bad.length) {
      await shot(style, lang, w.name, pal);
      throw new Error(w.name + ' ' + hash + ': ' + bad.join(' | '));
    }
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
        await assertListLayout('atelier', lang, w, pal);
        // The list uses the screen's height: the account dock and index tabs sit in
        // the right margin from 1280px, so nothing reserves room under the card.
        if (w.width >= 1280) {
          const gap = await page.evaluate(() => { const c = document.querySelector('.page.list .card.scroll'); return c ? innerHeight - c.getBoundingClientRect().bottom : null; });
          if (gap !== null && gap > 60) { await shot('atelier', lang, w.name, pal); throw new Error(w.name + ': the monitor list leaves ' + Math.round(gap) + 'px unused under it'); }
        }
        await assertChromePages('atelier', lang, w, pal);
        await shot('atelier', lang, w.name, pal);
      }
    });

    // The other styles share the same list: the same rule at 1280, 1024 and on a phone.
    for (const style of ['classic', 'noc', 'retail']) {
      await step('list fit ' + style + ' ' + lang + (pal ? ' ' + pal : ''), async () => {
        await setPrefs(lang, style);
        if (pal) await setPalette(pal);
        for (const w of WIDTHS) {
          await page.setViewportSize({ width: w.width, height: w.height });
          await page.goto(base + '/#/monitors');
          await page.waitForSelector('.tbl', { timeout: 8000 });
          await page.waitForTimeout(500);
          await assertListLayout(style, lang, w, pal);
          await assertChromePages(style, lang, w, pal);
        }
      });
    }
  }
}

await step('no script errors', async () => {
  if (errors.length) throw new Error(errors.join(' | '));
});

await browser.close();
console.log(failed ? `${failed} failed` : 'all passed');
process.exit(failed ? 1 : 0);
