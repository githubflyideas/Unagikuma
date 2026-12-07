// node run.js unagikuma <serverBinary>
// Starts the product's server on an empty data directory, creates an
// administrator and an API token, then plays every scenario's calls and
// reads each monitor at its moment. Local port 7401.
const fs = require("fs"), os = require("os"), path = require("path"), http = require("http"), { spawn } = require("child_process");
const { C, PERIOD, GRACE } = require("./spec.js");
const [product, bin] = process.argv.slice(2);
const PORT = 7401, data = fs.mkdtempSync(path.join(os.tmpdir(), "push-"));
const req = (method, p, headers = {}, body) => new Promise((resolve) => {
  const r = http.request({ host: "127.0.0.1", port: PORT, method, path: p, headers: { ...headers, ...(body ? { "Content-Type": "application/json" } : {}) } }, (res) => {
    let b = ""; res.on("data", (d) => (b += d)); res.on("end", () => resolve({ status: res.statusCode, headers: res.headers, body: b }));
  });
  r.on("error", () => resolve({ status: 0, body: "" }));
  r.end(body ? JSON.stringify(body) : undefined);
});
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
(async () => {
  fs.writeFileSync(path.join(data, "monitors.conf"), "$FILE revision=1 interval=1m timeout=5s attempts=1\n" + C.map((c) => `${c.id.replace(/-/g, "_")} IN PUSH period=${PERIOD}s grace=${GRACE}s`).join("\n") + "\n");
  const srv = spawn(bin, ["server", "-data", data, "-listen", "127.0.0.1:" + PORT], { stdio: "ignore" });
  const got = {};
  try {
    for (let i = 0; i < 40; i++) { if ((await req("GET", "/api/v1/setup/status")).status === 200) break; await sleep(500); }
    const su = await req("POST", "/api/v1/setup", {}, { username: "admin", password: "Eval-pass-1234!" });
    const cookie = (su.headers["set-cookie"] || []).map((c) => c.split(";")[0]).join("; ");
    const csrf = JSON.parse(su.body).csrf;
    const tok = JSON.parse((await req("POST", "/api/v1/tokens", { Cookie: cookie, "X-Unagikuma-CSRF": csrf }, { name: "eval", scopes: ["admin"] })).body).token;
    const auth = { Authorization: "Bearer " + tok };
    const urls = {};
    for (const c of C) urls[c.id] = JSON.parse((await req("GET", `/api/v1/monitors/${c.id.replace(/-/g, "_")}/push`, auth)).body).path;
    const t0 = Date.now(), at = (s) => sleep(Math.max(0, t0 + s * 1000 - Date.now()));
    const events = [];
    for (const c of C) {
      for (const [s, what] of c.calls) events.push([s, () => req("GET", (what === "stray" ? "/api/push/nosuch" + c.id : urls[c.id]) + "?status=" + (what === "down" ? "down" : "up") + "&msg=" + what)]);
      events.push([c.at, async () => {
        const r = await req("GET", `/api/v1/monitors/${c.id.replace(/-/g, "_")}`, auth);
        let s = ""; try { s = JSON.parse(r.body).row.status; } catch {}
        got[c.id] = s === "ok" ? "up" : s === "critical" ? "down" : "status " + s;
      }]);
    }
    events.sort((a, b) => a[0] - b[0]);
    for (const [s, fn] of events) { await at(s); await fn(); }
  } finally { srv.kill("SIGKILL"); fs.rmSync(data, { recursive: true, force: true }); }
  let score = 0;
  for (const c of C) {
    const v = got[c.id] || "no verdict";
    if (v === c.want) score++;
    console.log(`${v === c.want ? "PASS" : "FAIL"}  ${c.id.padEnd(24)} want ${c.want}${v === c.want ? "" : "  -- got " + v}`);
  }
  console.log(`\n${product}: ${score}/${C.length}`);
  process.exit(0);
})();
