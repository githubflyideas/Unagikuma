// node run.js unagikuma <driverBinary>
// Starts the stand-ins, has the product run every scenario once, and scores
// its verdicts against "want". Needs root: host names in /etc/hosts, port 443.
const https = require("https"), net = require("net"), dgram = require("dgram"), fs = require("fs"), path = require("path"), { spawn } = require("child_process");
const { C, HOSTS } = require("./spec.js");
const [product, target] = process.argv.slice(2);
const H = __dirname, rd = (f) => fs.readFileSync(path.join(H, f));
const tls = (n) => ({ key: rd(n + ".key"), cert: rd(n + ".crt") });
function site(req, res) {
  let body = "";
  req.on("data", (d) => (body += d));
  req.on("end", () => {
    const send = (s, b, h = {}) => { res.writeHead(s, { "Content-Type": "text/html", ...h }); res.end(b); };
    const p = req.url.split("?")[0];
    if (p === "/ok") return send(200, "<h1>Welcome home</h1>");
    if (p === "/500") return send(500, "error");
    if (p === "/json") return send(200, JSON.stringify({ status: "ok" }), { "Content-Type": "application/json" });
    if (p === "/slow") return setTimeout(() => send(200, "late"), 6000);
    if (p === "/redir") return send(302, "", { Location: "/ok" });
    if (p === "/loop") return send(302, "", { Location: "/loop" });
    if (p === "/auth") return req.headers.authorization === "Basic " + Buffer.from("u:p").toString("base64") ? send(200, "in") : send(401, "no", { "WWW-Authenticate": 'Basic realm="x"' });
    if (p === "/post") return req.method === "POST" && body === "ping=1" ? send(200, "pong") : send(400, "bad");
    if (p === "/header") return req.headers["x-token"] === "T1" ? send(200, "ok") : send(403, "no");
    if (p === "/") return send(200, "tls site");
    send(404, "not found");
  });
}
function dns(msg, rinfo, sock) { // A record for a.dns.test, NXDOMAIN otherwise
  let i = 12, labels = [];
  while (msg[i]) { labels.push(msg.slice(i + 1, i + 1 + msg[i]).toString()); i += msg[i] + 1; }
  const q = msg.slice(12, i + 5), name = labels.join(".").toLowerCase(), hit = name === "a.dns.test";
  const h = Buffer.alloc(12);
  msg.copy(h, 0, 0, 2);
  h.writeUInt16BE(0x8400 | (msg.readUInt16BE(2) & 0x0100) | (hit ? 0 : 3), 2);
  h.writeUInt16BE(1, 4); h.writeUInt16BE(hit ? 1 : 0, 6);
  const a = hit ? Buffer.from([0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 10, 1, 2, 3]) : Buffer.alloc(0);
  sock.send(Buffer.concat([h, q, a]), rinfo.port, rinfo.address);
}
function drive() {
  const env = { PATH: process.env.PATH, HOME: process.env.HOME, NO_PROXY: "*", no_proxy: "*", NODE_OPTIONS: "--use-openssl-ca",
    NODE_EXTRA_CA_CERTS: path.join(H, "ca.crt"), SSL_CERT_FILE: path.join(H, "bundle.crt") };
  const cmd = [target, [path.join(H, "unagi.conf")]];
  return new Promise((resolve) => {
    const p = spawn(cmd[0], cmd[1], { env, cwd: H });
    let out = "", err = "";
    p.stdout.on("data", (d) => (out += d));
    p.stderr.on("data", (d) => (err += d));
    const t = setTimeout(() => p.kill("SIGKILL"), 180000);
    p.on("close", () => { clearTimeout(t); try { resolve(JSON.parse(out.trim().split("\n").pop())); } catch { console.error(err.slice(-2000)); resolve({}); } });
  });
}
(async () => {
  fs.writeFileSync(path.join(H, "unagi.conf"), "$FILE revision=1 interval=1m timeout=5s attempts=1\n" + C.map((c) => `${c.id.replace(/-/g, "_")} ${c.unagi}`).join("\n") + "\n");
  const up = [];
  const listen = (s, port, proto) => new Promise((r, j) => { s.once("error", j); (proto === "udp" ? s.bind(port, "127.0.0.1", r) : s.listen(port, "127.0.0.1", r)); up.push(s); });
  await listen(https.createServer(tls("srv"), site), 443);
  await listen(https.createServer(tls("expired"), site), 8443);
  await listen(https.createServer(tls("self"), site), 8444);
  await listen(https.createServer(tls("other"), site), 8445);
  await listen(net.createServer((s) => s.end()), 7001);
  const d = dgram.createSocket("udp4"); d.on("message", (m, r) => dns(m, r, d)); await listen(d, 53, "udp");
  const orig = fs.readFileSync("/etc/hosts", "utf8");
  fs.writeFileSync("/etc/hosts", orig.replace(/.*# monitor-eval\n?/g, "") + "127.0.0.1 " + HOSTS.join(" ") + " # monitor-eval\n");
  for (const sig of ["SIGINT", "SIGTERM"]) process.on(sig, () => { fs.writeFileSync("/etc/hosts", orig); process.exit(1); });
  let got = {};
  try { got = await drive(); } finally { fs.writeFileSync("/etc/hosts", orig); up.forEach((s) => s.close()); }
  const score = { core: 0, extra: 0 }, total = { core: 0, extra: 0 };
  for (const c of C) {
    const tier = c.tier || "core", v = got[c.id] || "no verdict";
    total[tier]++;
    if (v === c.want) score[tier]++;
    console.log(`${v === c.want ? "PASS" : "FAIL"}  ${c.id.padEnd(24)} want ${c.want}${v === c.want ? "" : "  -- got " + v}`);
  }
  console.log(`\ncore ${score.core}/${total.core}, extra ${score.extra}/${total.extra}`);
  console.log(`${product}: ${score.core + score.extra}/${C.length}`);
  process.exit(0);
})();
