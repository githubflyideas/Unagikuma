// What the browser tests share: a scratch server, a browser, a signed-in
// page and a list of steps.
'use strict';
process.env.NODE_TLS_REJECT_UNAUTHORIZED = '0'; // a scratch server's self-signed certificate
process.removeAllListeners('warning');
const assert = require('node:assert');
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
let pw;
try { pw = require('playwright'); } catch { pw = require('playwright-core'); }

const bin = path.resolve(process.argv[2] || 'bin/unagikuma');
const port = Number(process.env.E2E_PORT || 18993);
const base = 'https://127.0.0.1:' + port;
const PASSWORD = 'e2e-password-1';

async function launch() {
  if (process.env.CHROME) return pw.chromium.launch({ executablePath: process.env.CHROME });
  try { return await pw.chromium.launch(); } catch { return pw.chromium.launch({ channel: 'chrome' }); }
}

async function startServer(dir, conf) {
  fs.writeFileSync(path.join(dir, 'monitors.conf'), conf);
  const log = fs.openSync(path.join(dir, 'log'), 'w');
  const child = spawn(bin, ['server', '--data', dir, '--listen', '127.0.0.1:' + port], { stdio: ['ignore', log, log] });
  for (let i = 0; i < 100; i++) {
    try { if ((await fetch(base + '/healthz')).ok) return child; } catch { /* not up yet */ }
    await new Promise((r) => setTimeout(r, 100));
  }
  child.kill();
  throw new Error('the server did not start:\n' + fs.readFileSync(path.join(dir, 'log'), 'utf8'));
}

// run starts a server with conf, signs in, and hands the page to body with
// step(name, f), which reports one step and goes on after a failure.
async function run(conf, body) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'unagikuma-e2e-'));
  const server = await startServer(dir, conf);
  const browser = await launch();
  let failed = 0;
  try {
    const page = await (await browser.newContext({ viewport: { width: 1440, height: 1000 }, ignoreHTTPSErrors: true, locale: 'en-US' })).newPage();
    page.setDefaultTimeout(5000);
    const broken = [];
    page.on('pageerror', (e) => broken.push(e.message));
    await page.goto(base + '/');
    const r = await page.evaluate(async (password) => (await fetch('api/v1/setup', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ username: 'admin', password }) })).status, PASSWORD);
    assert.equal(r, 200, 'setup');
    await page.reload(); // signed in now
    const step = async (name, f) => {
      if (failed > 2) return; // the rest would only wait for the same thing
      try { await f(); console.log('ok   ' + name); } catch (e) { failed++; console.log('FAIL ' + name + '\n     ' + e.message.split('\n').slice(0, 4).join('\n     ')); }
    };
    await body({ page, step, dir });
    assert.deepEqual(broken, [], 'errors on the page');
  } finally {
    await browser.close();
    server.kill();
    await new Promise((r) => setTimeout(r, 300));
    fs.rmSync(dir, { recursive: true, force: true });
  }
  if (failed) { console.log(failed + ' failed'); process.exit(1); }
  console.log('e2e: ok');
}

// fail ends the test with an error of its own.
const fail = (e) => { console.error(e); process.exit(1); };

module.exports = { base, run, fail };
