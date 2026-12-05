// node run.js kuma <kumaDir> | node run.js unagikuma <driverBinary>
// Starts a stand-in for every service on 127.0.0.1:443 (hosts mapped in /etc/hosts,
// certificate from a local CA the drivers trust), sends one down and one up alert per
// service, and checks each request against the service's public API. 100 checks.
const https = require("https"), fs = require("fs"), path = require("path"), { spawn } = require("child_process");
const { C, NAME } = require("./spec.js");
const [product, target] = process.argv.slice(2);
const H = __dirname;
let log = [];
const srv = https.createServer({ key: fs.readFileSync(path.join(H, "srv.key")), cert: fs.readFileSync(path.join(H, "srv.crt")) }, (req, res) => {
  let body = "";
  req.on("data", (d) => (body += d));
  req.on("end", () => {
    const host = (req.headers.host || "").split(":")[0];
    const u = new URL(req.url, "https://" + host);
    log.push({ host, method: req.method, path: u.pathname, query: u.search, headers: req.headers, body });
    const c = C.find((x) => x.host === host);
    const r = c ? c.reply : { status: 404, body: {} };
    res.writeHead(r.status, { "Content-Type": typeof r.body === "string" ? "text/plain" : "application/json" });
    res.end(typeof r.body === "string" ? r.body : JSON.stringify(r.body));
  });
});
const hay = (q) => {
  let s = q.path + " " + q.query + " " + JSON.stringify(q.headers) + " " + q.body;
  const a = q.headers.authorization || "";
  if (/^basic /i.test(a)) s += " " + Buffer.from(a.slice(6), "base64").toString();
  try { s += " " + decodeURIComponent(s.replace(/\+/g, " ")); } catch {}
  return s;
};
const text = (q) => { let s = q.body + " " + q.path + " " + q.query; // some APIs (Bark) take the text in the URL
  try { s += " " + decodeURIComponent(q.path + q.query); } catch {} try { s += " " + decodeURIComponent(q.body.replace(/\+/g, " ")); } catch {} try { s += " " + JSON.stringify(JSON.parse(q.body)); } catch {} return s; };
function send(c, ev) {
  // A clean environment: no proxy of this machine, only the local CA added.
  const env = { PATH: process.env.PATH, HOME: process.env.HOME, NO_PROXY: "*", no_proxy: "*", NODE_OPTIONS: "--use-openssl-ca",
    NODE_EXTRA_CA_CERTS: path.join(H, "ca.crt"), SSL_CERT_FILE: path.join(H, "bundle.crt") };
  const cmd = product === "kuma" ? ["node", [path.join(H, "kuma-driver.js"), target, c.id, ev]] : [target, [path.join(H, "unagi.json"), c.id, ev]];
  // Asynchronous: the stand-ins answer from this same process meanwhile.
  return new Promise((resolve) => {
    const p = spawn(cmd[0], cmd[1], { env, cwd: product === "kuma" ? target : H }); // Kuma finds its files from its own directory
    let stderr = "";
    p.stderr.on("data", (d) => (stderr += d));
    const t = setTimeout(() => p.kill("SIGKILL"), 60000);
    p.on("close", (status) => { clearTimeout(t); resolve({ status, stderr }); });
  });
}
(async () => {
  fs.writeFileSync(path.join(H, "unagi.json"), JSON.stringify(Object.fromEntries(C.map((c) => [c.id, c.unagi]))));
  await new Promise((r, j) => { srv.once("error", j); srv.listen(443, "127.0.0.1", r); });
  const hostsLine = "127.0.0.1 " + C.map((c) => c.host).join(" ") + " # channel-bench";
  const orig = fs.readFileSync("/etc/hosts", "utf8");
  fs.writeFileSync("/etc/hosts", orig.replace(/.*# channel-bench\n?/g, "") + hostsLine + "\n");
  for (const sig of ["SIGINT", "SIGTERM"]) process.on(sig, () => { fs.writeFileSync("/etc/hosts", orig); process.exit(1); });
  const rows = [];
  let score = 0;
  try {
    for (const c of C) {
      const got = {};
      for (const ev of ["down", "up"]) {
        log = [];
        const p = await send(c, ev);
        await new Promise((r) => setTimeout(r, 50));
        const reqs = log.filter((q) => q.host === c.host && c.path.test(q.path));
        got[ev] = { ok: p.status === 0, err: (p.stderr || "").trim().split("\n").pop(), reqs, all: log };
      }
      const checks = [];
      for (const ev of ["down", "up"]) {
        const g = got[ev];
        const delivered = g.ok && g.reqs.some((q) => hay(q).includes(c.S));
        checks.push([`${ev}: request per the service's API, credential in place, sender reports success`, delivered,
          delivered ? "" : (!g.ok ? "sender failed: " + g.err : g.reqs.length ? "credential not where the API wants it" : "no matching request; saw " + g.all.map((q) => q.method + " " + q.host + q.path).join(", "))]);
        let content;
        if (ev === "down" || c.up === "name") {
          content = g.reqs.some((q) => text(q).includes(NAME));
          if (ev === "up" && content) content = got.up.reqs.map(text).join() !== got.down.reqs.map(text).join();
        } else {
          content = g.reqs.some((q) => /resolve|close/i.test(q.path + q.query + " " + q.body));
        }
        checks.push([`${ev}: ${ev === "up" && c.up === "resolve" ? "resolves the open alert" : "message names the monitor" + (ev === "up" ? " and differs from the down one" : "")}`, content, ""]);
      }
      for (const [what, pass, why] of checks) {
        if (pass) score++;
        rows.push(`${pass ? "PASS" : "FAIL"}  ${c.id.padEnd(11)} ${what}${why ? "  -- " + why : ""}`);
      }
    }
  } finally {
    fs.writeFileSync("/etc/hosts", orig);
    srv.close();
  }
  console.log(rows.join("\n"));
  console.log(`\n${product}: ${score}/${C.length * 4}`);
})();
