// The cluster the demo is recorded from: five sites on this machine and the
// targets of monitors.conf, of which some are down.
//
//   go build -o bin/unagikuma ./cmd/unagikuma
//   node scripts/demo/cluster.js bin/unagikuma scripts/demo/data.json
//   python3 scripts/demo/patch.py scripts/demo/data.json
//   scripts/demo/build.sh dist-demo
//
// Five sites need a registered installation: record with a build that has
// license.FreeNodes = 5. Needs Playwright with a Chromium, as the browser tests do.
'use strict';
const { spawn } = require('node:child_process');
const fs = require('node:fs'), http = require('node:http'), os = require('node:os'), path = require('node:path');
const [bin, out] = process.argv.slice(2).map((p) => path.resolve(p));
const PASS = 'cluster-pass-1', NAMES = ['unagikuma', 'b', 'c', 'd', 'e'], PORT = 18961;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'demo-')) + '/cl';
class Site {
  constructor(name, i) { Object.assign(this, { name, dir: `${dir}/${name}`, base: `http://127.0.0.1:${PORT + i}`, port: PORT + i, jar: {}, csrf: '' }); }
  async start(conf) {
    fs.mkdirSync(this.dir, { recursive: true }); fs.writeFileSync(this.dir + '/monitors.conf', conf);
    const log = fs.openSync(this.dir + '/log', 'a');
    this.p = spawn(bin, ['server', '--http', '--data', this.dir, '--listen', '127.0.0.1:' + this.port, '--instance', this.name], { stdio: ['ignore', log, log], env: { ...process.env, HTTPS_PROXY: '', https_proxy: '' } });
    for (let i = 0; i < 100; i++) { try { if ((await fetch(this.base + '/healthz')).ok) return; } catch { /* not yet */ } await sleep(100); }
    throw new Error(this.name + ' did not start: ' + fs.readFileSync(this.dir + '/log', 'utf8').slice(-600));
  }
  async api(method, url, body) {
    const r = await fetch(this.base + '/api/v1' + url, { method, headers: { 'Content-Type': 'application/json', Origin: this.base, 'X-Unagikuma-CSRF': this.csrf, Cookie: Object.entries(this.jar).map((x) => x.join('=')).join('; ') }, body: body && JSON.stringify(body) });
    for (const c of r.headers.getSetCookie()) { const [k, v] = c.split(';')[0].split('='); this.jar[k] = v; }
    const j = await r.json(); if (!r.ok) throw new Error(`${method} ${url}: ${JSON.stringify(j)}`);
    if (j.csrf) this.csrf = j.csrf;
    return j;
  }
}
(async () => {
  const up = http.createServer((q, r) => r.end('ok')).listen(19999, '0.0.0.0'); // what is not on this port is down
  const conf = fs.readFileSync(__dirname + '/monitors.conf', 'utf8'), sites = NAMES.map((n, i) => new Site(n, i));
  const cities = Object.fromEntries([...conf.matchAll(/^(\S+) IN NODE "?([^"\n]+)"?$/gm)].map((m) => [m[1], m[2]]));
  const main = conf.replace(/^\S+ IN NODE .*\n?/gm, ''); // the sites write themselves in when they join
  const bare = conf.split('\n').filter((l) => /^\$|CHANNEL|POLICY/.test(l)).join('\n') + '\n';
  try {
    await Promise.all(sites.map((s, i) => s.start(i ? bare : main)));
    for (const s of sites) await s.api('POST', '/setup', { username: 'admin', password: PASS });
    for (const s of sites.slice(1)) await s.api('POST', '/cluster/join', { code: (await sites[0].api('POST', '/cluster/join_codes', { server: sites[0].base.replace('http:', 'https:') })).code, node: s.name });
    for (const n of NAMES) await sites[0].api('PUT', '/nodes/' + n, { title: cities[n] });
    await sleep(+process.env.DEMO_WAIT || 100000); // every site has checked everything, the problems have been told
    // Not waited for in place: the targets are served from here.
    const rec = spawn('node', [__dirname + '/record.js', sites[0].base, 'admin', PASS, out], { stdio: 'inherit' });
    if (await new Promise((r) => rec.once('exit', r))) throw new Error('the recording failed');
  } finally { for (const s of sites) if (s.p) s.p.kill(); up.close(); }
  await sleep(1000); fs.rmSync(path.dirname(dir), { recursive: true, force: true }); process.exit(0);
})().catch((e) => { console.error(e); process.exit(1); });
