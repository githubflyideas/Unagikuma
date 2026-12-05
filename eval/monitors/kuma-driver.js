// Runs every scenario on a real Uptime Kuma server: a fresh data directory,
// the first heartbeat of each monitor. node kuma-driver.js <kumaDir>  (cwd = kumaDir)
const path = require("path"), fs = require("fs"), os = require("os"), { spawn } = require("child_process");
const { C } = require("./spec.js");
const dir = process.argv[2];
const io = require(path.join(dir, "node_modules/socket.io-client"));
const data = fs.mkdtempSync(path.join(os.tmpdir(), "kuma-eval-")) + "/";
fs.writeFileSync(data + "db-config.json", '{"type":"sqlite"}');
const port = 3901;
const srv = spawn("node", ["server/server.js", "--data-dir=" + data, "--port=" + port, "--host=127.0.0.1"], { cwd: dir, env: process.env, stdio: ["ignore", "ignore", "pipe"] });
let srvErr = ""; srv.stderr.on("data", (d) => (srvErr += d));
const done = (out) => { srv.kill("SIGKILL"); console.log(JSON.stringify(out)); process.exit(0); };
const call = (s, ev, ...a) => new Promise((r) => { s.emit(ev, ...a, r); setTimeout(() => r({ ok: false, msg: ev + ": no answer" }), 20000); });
(async () => {
  let s;
  for (let i = 0; i < 120; i++) {
    await new Promise((r) => setTimeout(r, 1000));
    s = io("http://127.0.0.1:" + port, { transports: ["websocket"], reconnection: false });
    const ok = await new Promise((r) => { s.on("connect", () => r(true)); s.on("connect_error", () => r(false)); });
    if (ok) break;
    s.close(); s = null;
  }
  if (!s) { console.error(srvErr.slice(-2000)); return done({}); }
  await new Promise((r) => setTimeout(r, 3000)); // its handlers are attached a moment after the connection
  const verdict = {}, byId = {};
  s.on("heartbeat", (hb) => { const id = byId[hb.monitorID]; if (id && !(id in verdict)) verdict[id] = hb.status === 1 ? "up" : hb.status === 0 ? "down" : "status " + hb.status; });
  const st = await call(s, "setup", "admin", "Eval-pass-1234!");
  const li = await call(s, "login", { username: "admin", password: "Eval-pass-1234!", token: "" });
  if (!li.ok) { console.error("login", JSON.stringify(st), JSON.stringify(li)); return done({}); }
  for (const c of C) {
    const m = { name: c.id, notificationIDList: {}, kafkaProducerBrokers: [], kafkaProducerSaslOptions: { mechanism: "None" }, conditions: [], rabbitmqNodes: [], ...c.kuma };
    const r = await call(s, "add", m);
    if (r.ok) byId[r.monitorID] = c.id; else verdict[c.id] = "rejected: " + r.msg;
  }
  for (let i = 0; i < 90 && Object.keys(verdict).length < C.length; i++) await new Promise((r) => setTimeout(r, 1000));
  done(verdict);
})().catch((e) => { console.error(e); done({}); });
