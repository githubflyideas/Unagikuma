// node run.js kuma <kumaDir> | node run.js unagikuma <driverBinary>
// Stand-ins: HTTPS on 127.0.0.1:443, plain HTTP on :80 (Aliyun accepts both), SMTP on :2525.
// 4 checks per channel: down delivered (credential where the API wants it, sender reports success),
// down content, up delivered, up content.
const https = require("https"), http = require("http"), net = require("net"), crypto = require("crypto");
const fs = require("fs"), path = require("path"), qs = require("querystring"), { spawn } = require("child_process");
const { C } = require("./spec.js");
const [product, target] = process.argv.slice(2);
const H = __dirname;
let log = [];
const pct = (s) => encodeURIComponent(s).replace(/[!'()*]/g, (x) => "%" + x.charCodeAt(0).toString(16).toUpperCase()).replace(/%7E/g, "~");
function aliyunSigned(method, params, secret) { // Aliyun RPC signature v1
  const p = { ...params }; const sig = p.Signature; delete p.Signature;
  const canon = Object.keys(p).sort().map((k) => pct(k) + "=" + pct(p[k])).join("&");
  const want = crypto.createHmac("sha1", secret + "&").update(method + "&%2F&" + pct(canon)).digest("base64");
  return sig === want;
}
function onHttp(req, res) {
  let body = "";
  req.on("data", (d) => (body += d));
  req.on("end", () => {
    const host = (req.headers.host || "").split(":")[0];
    const u = new URL(req.url, "https://" + host);
    const c = C.find((x) => x.host === host);
    const q = { host, method: req.method, path: u.pathname, query: u.search, headers: req.headers, body };
    let s = q.path + " " + q.query + " " + JSON.stringify(q.headers) + " " + body;
    let text = body + " " + q.path + " " + q.query;
    try { text += " " + decodeURIComponent((body + q.query).replace(/\+/g, " ")); } catch {}
    if (c && c.proto === "aliyun") {
      const params = { ...Object.fromEntries(u.searchParams), ...(req.method === "POST" ? qs.parse(body) : {}) };
      q.cred = aliyunSigned(req.method, params, c.S);
    } else q.cred = s.includes(c ? c.S : "\0");
    q.text = text;
    log.push(q);
    const r = c && c.reply ? c.reply : { status: 404, body: {} };
    res.writeHead(r.status, { "Content-Type": typeof r.body === "string" ? "text/plain" : "application/json" });
    res.end(typeof r.body === "string" ? r.body : JSON.stringify(r.body));
  });
}
function onSmtp(sock) { // minimal SMTP: EHLO, AUTH PLAIN/LOGIN, MAIL, RCPT, DATA, QUIT
  const m = { host: "smtp.test", method: "SMTP", path: "", query: "", body: "", auth: "", cred: false, text: "" };
  let buf = "", mode = "cmd", login = [];
  const say = (l) => sock.write(l + "\r\n");
  say("220 smtp.test ESMTP");
  sock.on("data", (d) => {
    buf += d.toString("latin1");
    let i;
    while ((i = buf.indexOf("\r\n")) >= 0) {
      const line = buf.slice(0, i); buf = buf.slice(i + 2);
      if (mode === "data") {
        if (line === ".") { mode = "cmd"; finish(); say("250 OK queued"); } else m.body += (line.startsWith("..") ? line.slice(1) : line) + "\n";
        continue;
      }
      if (mode === "login") { login.push(Buffer.from(line, "base64").toString()); if (login.length === 1) say("334 UGFzc3dvcmQ6"); else { m.auth = login.join("\0"); mode = "cmd"; say("235 OK"); } continue; }
      const cmd = line.toUpperCase();
      if (cmd.startsWith("EHLO")) { sock.write("250-smtp.test\r\n250-AUTH PLAIN LOGIN\r\n250 8BITMIME\r\n"); }
      else if (cmd.startsWith("HELO")) say("250 smtp.test");
      else if (cmd.startsWith("AUTH PLAIN")) { const a = line.split(" ")[2]; if (a) { m.auth = Buffer.from(a, "base64").toString(); say("235 OK"); } else { mode = "login"; login = [""]; say("334 "); } }
      else if (cmd.startsWith("AUTH LOGIN")) { const a = line.split(" ")[2]; login = []; if (a) login.push(Buffer.from(a, "base64").toString()); mode = "login"; say(login.length ? "334 UGFzc3dvcmQ6" : "334 VXNlcm5hbWU6"); }
      else if (cmd.startsWith("MAIL") || cmd.startsWith("RCPT") || cmd.startsWith("RSET") || cmd.startsWith("NOOP")) say("250 OK");
      else if (cmd === "DATA") { mode = "data"; say("354 go"); }
      else if (cmd === "QUIT") { say("221 bye"); sock.end(); }
      else say("502 no");
    }
  });
  sock.on("error", () => {});
  function finish() {
    let t = m.body;
    t += " " + m.body.replace(/=\r?\n/g, "").replace(/=([0-9A-F]{2})/g, (_, h) => String.fromCharCode(parseInt(h, 16))); // quoted-printable
    for (const b of m.body.match(/(?:^[A-Za-z0-9+/=]{16,}\n)+/gm) || []) t += " " + Buffer.from(b.replace(/\n/g, ""), "base64").toString(); // base64 parts
    t = t.replace(/=\?utf-8\?b\?([^?]+)\?=/gi, (_, b) => Buffer.from(b, "base64").toString()); // encoded words
    m.text = Buffer.from(t, "latin1").toString("utf8") + " " + t;
    m.cred = m.auth.includes(C.find((x) => x.id === "smtp").S);
    log.push({ ...m });
  }
}
function send(c, ev) {
  const env = { PATH: process.env.PATH, HOME: process.env.HOME, NO_PROXY: "*", no_proxy: "*", NODE_OPTIONS: "--use-openssl-ca",
    NODE_EXTRA_CA_CERTS: path.join(H, "ca.crt"), SSL_CERT_FILE: path.join(H, "bundle.crt"), REQUESTS_CA_BUNDLE: path.join(H, "bundle.crt") };
  const cmd = product === "kuma" ? ["node", [path.join(H, "kuma-driver.js"), target, c.id, ev]] : [target, [path.join(H, "unagi.json"), c.id, ev]];
  return new Promise((resolve) => {
    const p = spawn(cmd[0], cmd[1], { env, cwd: product === "kuma" ? target : H });
    let err = "";
    p.stderr.on("data", (d) => (err += d));
    const t = setTimeout(() => p.kill("SIGKILL"), 60000);
    p.on("close", (status) => { clearTimeout(t); resolve({ status, err }); });
  });
}
(async () => {
  fs.writeFileSync(path.join(H, "unagi.json"), JSON.stringify(Object.fromEntries(C.map((c) => [c.id, c.unagi]))));
  const tls = { key: fs.readFileSync(path.join(H, "srv.key")), cert: fs.readFileSync(path.join(H, "srv.crt")) };
  const servers = [https.createServer(tls, onHttp), http.createServer(onHttp), net.createServer(onSmtp)];
  for (const [s, port] of [[servers[0], 443], [servers[1], 80], [servers[2], 2525]]) await new Promise((r, j) => { s.once("error", j); s.listen(port, "127.0.0.1", r); });
  const orig = fs.readFileSync("/etc/hosts", "utf8");
  fs.writeFileSync("/etc/hosts", orig.replace(/.*# channel-bench\n?/g, "") + "127.0.0.1 " + C.map((c) => c.host).join(" ") + " # channel-bench\n");
  for (const sig of ["SIGINT", "SIGTERM"]) process.on(sig, () => { fs.writeFileSync("/etc/hosts", orig); process.exit(1); });
  const rows = []; let score = 0;
  try {
    for (const c of C) {
      const got = {};
      for (const ev of ["down", "up"]) {
        log = [];
        const p = await send(c, ev);
        await new Promise((r) => setTimeout(r, 100));
        const reqs = log.filter((q) => q.host === c.host && c.path.test(q.path));
        got[ev] = { ok: p.status === 0, err: p.err.trim().split("\n").pop(), reqs, all: log };
      }
      const d = got.down.reqs[0] || { text: "" };
      for (const ev of ["down", "up"]) {
        const g = got[ev];
        const delivered = g.ok && g.reqs.some((q) => q.cred);
        const why = delivered ? "" : !g.ok ? "sender failed: " + g.err : g.reqs.length ? "credential not where the API wants it" : "no matching request; saw " + g.all.map((q) => q.method + " " + q.host + q.path).join(", ");
        const content = g.reqs.some((q) => (ev === "down" ? c.down(q) : c.up(q, d)));
        for (const [what, pass, w] of [[`${ev}: delivered per the API, credential valid, sender reports success`, delivered, why], [`${ev}: content per the API`, content, ""]]) {
          if (pass) score++;
          rows.push(`${pass ? "PASS" : "FAIL"}  ${c.id.padEnd(10)} ${what}${w ? "  -- " + w : ""}`);
        }
      }
    }
  } finally { fs.writeFileSync("/etc/hosts", orig); servers.forEach((s) => s.close()); }
  console.log(rows.join("\n"));
  console.log(`\n${product}: ${score}/${C.length * 4}`);
  process.exit(0);
})();
