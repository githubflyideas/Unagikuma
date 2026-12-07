// gRPC health (HTTP/2, grpc.health.v1.Health/Check), the Docker Engine API on
// a unix socket (GET /containers/NAME/json), and two HTTPS sites whose
// certificate expires in 5 and in 90 days (made with openssl).
const fs = require("fs"), os = require("os"), path = require("path"), http = require("http"), http2 = require("http2"), https = require("https"), { execFileSync } = require("child_process");
const S = require("./spec.js");
const up = [];
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "extra-"));

// A gRPC reply is headers, one length-prefixed message and trailers carrying grpc-status.
function grpc() {
  const srv = http2.createServer();
  srv.on("stream", (st, h) => {
    const chunks = [];
    st.on("error", () => {});
    st.on("data", (d) => chunks.push(d));
    st.on("end", () => {
      const b = Buffer.concat(chunks).subarray(5);
      const service = b.length > 2 && b[0] === 0x0a ? b.subarray(2, 2 + b[1]).toString() : "";
      const known = h[":path"] === "/grpc.health.v1.Health/Check" && (service === "" || service === "healthy" || service === "off");
      st.respond({ ":status": 200, "content-type": "application/grpc" }, { waitForTrailers: true });
      st.on("wantTrailers", () => st.sendTrailers(known ? { "grpc-status": "0" } : { "grpc-status": "5", "grpc-message": "unknown service" }));
      if (known) { const msg = Buffer.from([0x08, service === "off" ? 2 : 1]); st.write(Buffer.concat([Buffer.from([0, 0, 0, 0, msg.length]), msg])); }
      st.end();
    });
  });
  srv.on("session", (s) => s.on("error", () => {}));
  return new Promise((res) => srv.listen(S.G, "127.0.0.1", () => { up.push(srv); res(); }));
}
const CONTAINERS = {
  web: { Running: true, Status: "running", ExitCode: 0 },
  healthy: { Running: true, Status: "running", ExitCode: 0, Health: { Status: "healthy" } },
  sick: { Running: true, Status: "running", ExitCode: 0, Health: { Status: "unhealthy" } },
  stopped: { Running: false, Status: "exited", ExitCode: 1 },
  looping: { Running: true, Restarting: true, Status: "restarting", ExitCode: 1 },
};
function docker() {
  try { fs.unlinkSync(S.SOCK); } catch {}
  const srv = http.createServer((req, res) => {
    const m = /^(?:\/v[\d.]+)?\/containers\/([^/]+)\/json$/.exec(req.url.split("?")[0]);
    const c = m && CONTAINERS[decodeURIComponent(m[1])];
    if (!c) { res.writeHead(404, { "Content-Type": "application/json" }); res.end(JSON.stringify({ message: "No such container: " + (m ? m[1] : "") })); return; }
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end(JSON.stringify({ Id: "abc", Name: "/" + m[1], State: { Pid: 1, OOMKilled: false, Dead: false, Paused: false, ...c } }));
  });
  return new Promise((res) => srv.listen(S.SOCK, () => { up.push(srv); res(); }));
}
function certs() {
  const o = (args) => execFileSync("openssl", args, { cwd: tmp, stdio: "pipe" });
  o(["req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", "ca.key", "-out", "ca.crt", "-days", "400", "-subj", "/CN=eval-ca"]);
  for (const [name, days] of [["soon", 5], ["long", 90]]) {
    fs.writeFileSync(path.join(tmp, name + ".ext"), "subjectAltName=IP:127.0.0.1\n");
    o(["req", "-newkey", "rsa:2048", "-nodes", "-keyout", name + ".key", "-out", name + ".csr", "-subj", "/CN=127.0.0.1"]);
    o(["x509", "-req", "-in", name + ".csr", "-CA", "ca.crt", "-CAkey", "ca.key", "-CAcreateserial", "-out", name + ".crt", "-days", String(days), "-extfile", name + ".ext"]);
  }
  return [["soon", S.TLS_SOON], ["long", S.TLS_LONG]].map(([n, port]) => new Promise((res) => {
    const srv = https.createServer({ key: fs.readFileSync(path.join(tmp, n + ".key")), cert: fs.readFileSync(path.join(tmp, n + ".crt")) }, (q, r) => { r.end("ok"); });
    srv.listen(port, "127.0.0.1", () => { up.push(srv); res(); });
  }));
}
async function start() {
  await grpc(); await docker(); await Promise.all(certs());
  return { ca: path.join(tmp, "ca.crt") };
}
function stop() { up.forEach((s) => { try { s.close(); } catch {} }); try { fs.unlinkSync(S.SOCK); } catch {} try { fs.rmSync(tmp, { recursive: true, force: true }); } catch {} }
module.exports = { start, stop };
