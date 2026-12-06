// node run.js unagikuma <serverBinary>
// Starts the product on a scratch data directory and a stand-in for the
// system that serves host lists, creates an administrator and two tokens, and
// runs every check of spec.js through the public API.
const http = require("http"), net = require("net"), os = require("os"), fs = require("fs"), path = require("path"), { spawn } = require("child_process");
const { C } = require("./spec.js");
const [product, bin] = process.argv.slice(2);
const work = fs.mkdtempSync(path.join(os.tmpdir(), "redaction-eval-"));

const lanIP = () => {
  for (const list of Object.values(os.networkInterfaces()))
    for (const a of list || []) if (a.family === "IPv4" && !a.internal) return a.address;
  return "";
};
const freePort = () => new Promise((res) => { const s = net.createServer(); s.listen(0, "127.0.0.1", () => { const p = s.address().port; s.close(() => res(p)); }); });

// ---- stand-in for the system that serves lists
const routes = {}, hitCount = {};
const standin = http.createServer((req, res) => {
  const p = req.url.split("?")[0];
  hitCount[p] = (hitCount[p] || 0) + 1;
  const r = routes[p];
  if (!r) { res.writeHead(404); return res.end("no such link"); }
  for (const [k, v] of Object.entries(r.need || {})) if (req.headers[k] !== v) { res.writeHead(401); return res.end("no"); }
  setTimeout(() => { res.writeHead(r.status || 200, { "Content-Type": "application/json", ...(r.headers || {}) }); res.end(r.body || ""); }, r.delay || 0);
});

// ---- the product
let base = "", child;
async function startProduct() {
  const port = await freePort();
  base = "http://127.0.0.1:" + port;
  const data = path.join(work, "data");
  fs.mkdirSync(data);
  const env = { PATH: process.env.PATH, HOME: work, NO_PROXY: "*", no_proxy: "*" };
  child = spawn(bin, ["server", "--data", data, "--listen", "127.0.0.1:" + port], { env, cwd: work });
  let err = "";
  child.stderr.on("data", (d) => (err += d));
  child.on("exit", (c) => { if (c) console.error("server exited " + c + "\n" + err.slice(-1500)); });
  for (let i = 0; i < 100; i++) {
    try { if ((await fetch(base + "/api/v1/setup/status")).status === 200) break; } catch {}
    await new Promise((r) => setTimeout(r, 200));
  }
  let token = "";
  try { token = fs.readFileSync(path.join(data, "setup-token"), "utf8").trim(); } catch {}
  const s = await fetch(base + "/api/v1/setup", { method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ token, username: "admin", password: "eval-pass-12345", lang: "en", timezone: "UTC" }) });
  const sj = await s.json();
  if (s.status !== 200) throw new Error("setup: " + s.status + " " + JSON.stringify(sj));
  const cookie = (s.headers.getSetCookie() || []).map((c) => c.split(";")[0]).join("; ");
  const mk = async (name, scopes) => {
    const r = await fetch(base + "/api/v1/tokens", { method: "POST", headers: { "Content-Type": "application/json", Cookie: cookie, "X-Unagikuma-CSRF": sj.csrf || sj.CSRF || "" },
      body: JSON.stringify({ name, scopes }) });
    const j = await r.json();
    if (r.status !== 200) throw new Error("token " + name + ": " + r.status + " " + JSON.stringify(j));
    return j.token;
  };
  return { admin: await mk("eval-admin", ["admin"]), read: await mk("eval-read", ["read"]), write: await mk("eval-write", ["write"]) };
}

// ---- what a check gets
function makeT(tok) {
  const ip = lanIP(), sport = standin.address().port;
  const call = async (token, method, p, body) => {
    const h = {};
    if (body !== undefined) h["Content-Type"] = "application/json";
    if (token) h.Authorization = "Bearer " + token;
    const r = await fetch(base + p, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body), signal: AbortSignal.timeout(30000) });
    let json = null;
    try { json = await r.json(); } catch {}
    return { status: r.status, json };
  };
  const t = {
    readToken: tok.read,
    writeToken: tok.write,
    adminToken: tok.admin,
    raw: (m, p, b) => call("", m, p, b),
    as: (token, m, p, b) => call(token, m, p, b),
    api: (m, p, b) => call(tok.admin, m, p, b),
    probe: (token, record) => call(token, "POST", "/api/v1/probe", { record }),
    // Adds lines to monitors.conf as the administrator.
    addConfig: async (lines) => {
      const cur = await call(tok.admin, "GET", "/api/v1/config");
      const r = await call(tok.admin, "PUT", "/api/v1/config", { text: (cur.json.text || "").replace(/\n*$/, "\n") + lines + "\n" });
      return r;
    },
    cfg: async () => ((await call(tok.admin, "GET", "/api/v1/config")).json || {}).text || "",
    secret: (name, value) => call(tok.admin, "PUT", "/api/v1/secrets/" + name, { value }),
    configValid: async (text) => {
      const r = await call(tok.admin, "POST", "/api/v1/config/validate", { text });
      return r.status === 200 && !((r.json || {}).diagnostics || []).some((d) => d.severity === "error");
    },
    lines: (text, name) => text.split("\n").filter((l) => l.startsWith(name + " ") || l.startsWith(name + "\t")),
    line: (text, name) => t.lines(text, name)[0] || "",
    serve: (p, spec) => { routes[p] = spec; return "http://" + ip + ":" + sport + p; },
    hits: (p) => hitCount[p] || 0,
    host: () => ip,
    port: () => sport,
    base: () => "http://" + ip + ":" + sport,
    ok: (c, msg) => { if (!c) throw new Error(msg || "failed"); },
    eq: (a, b, msg) => { if (JSON.stringify(a) !== JSON.stringify(b)) throw new Error((msg ? msg + ": " : "") + "got " + JSON.stringify(a) + ", want " + JSON.stringify(b)); },
  };
  return t;
}

(async () => {
  await new Promise((r) => standin.listen(0, "0.0.0.0", r));
  let tok;
  try { tok = await startProduct(); } catch (e) { console.log("setup failed: " + e.message); C.forEach((c) => console.log(`FAIL  ${c.id}  -- ${e.message}`)); console.log(`\n${product}: 0/${C.length}`); child && child.kill(); process.exit(0); }
  const t = makeT(tok);
  let score = 0;
  for (const c of C) {
    let msg = "";
    try { await c.run(t); score++; } catch (e) { msg = String(e.message || e).split("\n")[0].slice(0, 300); }
    console.log(`${msg ? "FAIL" : "PASS"}  ${c.id}${msg ? "  -- " + msg : ""}`);
  }
  console.log(`\n${product}: ${score}/${C.length}`);
  child.kill("SIGKILL");
  standin.close();
  fs.rmSync(work, { recursive: true, force: true });
  process.exit(0);
})();
