// The servers the scenarios talk to. Real Redis, PostgreSQL, MariaDB and
// snmpd are started from their packages on local ports with a throw-away data
// directory; NTP is a small stand-in (a server's clock is not ours to set).
const fs = require("fs"), os = require("os"), path = require("path"), dgram = require("dgram"), { spawn, execFileSync } = require("child_process");
const S = require("./spec.js");
const kids = [], tmp = fs.mkdtempSync(path.join(os.tmpdir(), "builtin-"));
fs.chmodSync(tmp, 0o755); // the postgres user must reach its data directory
const bin = (names) => { for (const n of names) for (const d of ["/usr/bin", "/usr/sbin", ...fs.readdirSync("/usr/lib/postgresql").map((v) => `/usr/lib/postgresql/${v}/bin`)]) if (fs.existsSync(path.join(d, n))) return path.join(d, n); throw new Error("not installed: " + names[0]); };
const run = (cmd, args, opt = {}) => execFileSync(cmd, args, { stdio: "pipe", ...opt }).toString();
const wait = async (ok, what) => { for (let i = 0; i < 60; i++) { try { if (await ok()) return; } catch {} await new Promise((r) => setTimeout(r, 500)); } throw new Error("did not start: " + what); };
const tcpUp = (port) => () => new Promise((res) => { const s = require("net").connect(port, "127.0.0.1", () => { s.destroy(); res(true); }); s.on("error", () => res(false)); });

async function redis() {
  for (const [port, extra] of [[S.R, []], [S.RP, ["--requirepass", "secret"]]]) {
    kids.push(spawn(bin(["redis-server"]), ["--port", port, "--bind", "127.0.0.1", "--save", "", "--appendonly", "no", "--dir", tmp, ...extra], { stdio: "ignore" }));
    await wait(tcpUp(port), "redis " + port);
  }
}
async function postgres() {
  const dir = path.join(tmp, "pg"), sock = path.join(tmp, "pgsock");
  fs.mkdirSync(dir, { recursive: true }); fs.mkdirSync(sock, { recursive: true });
  run("chown", ["-R", "postgres", dir, sock]);
  const as = (cmd, args) => run("runuser", ["-u", "postgres", "--", cmd, ...args]);
  as(bin(["initdb"]), ["-D", dir, "-U", "postgres", "--auth-local=trust", "--auth-host=scram-sha-256"]);
  kids.push(spawn("runuser", ["-u", "postgres", "--", bin(["postgres"]), "-D", dir, "-p", String(S.PG), "-k", sock, "-c", "listen_addresses=127.0.0.1", "-c", "fsync=off"], { stdio: "ignore" }));
  await wait(tcpUp(S.PG), "postgres");
  const psql = (sql, db = "postgres") => as(bin(["psql"]), ["-h", sock, "-p", String(S.PG), "-U", "postgres", "-d", db, "-c", sql]);
  psql("CREATE ROLE mon LOGIN PASSWORD 'p'"); psql("CREATE DATABASE app OWNER mon");
}
async function mysql() {
  const dir = path.join(tmp, "my"), sock = path.join(tmp, "my.sock");
  run(bin(["mariadb-install-db", "mysql_install_db"]), ["--user=root", "--datadir=" + dir, "--auth-root-authentication-method=normal", "--skip-test-db"]);
  kids.push(spawn(bin(["mariadbd", "mysqld"]), ["--user=root", "--datadir=" + dir, "--port=" + S.MY, "--bind-address=127.0.0.1", "--socket=" + sock, "--skip-name-resolve", "--pid-file=" + path.join(tmp, "my.pid")], { stdio: "ignore" }));
  await wait(tcpUp(S.MY), "mariadb");
  await wait(() => { run(bin(["mariadb", "mysql"]), ["--socket=" + sock, "-uroot", "-e", "SELECT 1"]); return true; }, "mariadb client");
  run(bin(["mariadb", "mysql"]), ["--socket=" + sock, "-uroot", "-e", "CREATE USER 'mon'@'127.0.0.1' IDENTIFIED BY 'p'; GRANT SELECT ON *.* TO 'mon'@'127.0.0.1'"]);
}
async function snmp() {
  fs.writeFileSync(path.join(tmp, "snmpd.conf"), "rocommunity public 127.0.0.1\nsysDescr eval agent\nsysName eval\nagentaddress udp:127.0.0.1:" + S.SN + "\n");
  kids.push(spawn(bin(["snmpd"]), ["-f", "-C", "-c", path.join(tmp, "snmpd.conf"), "-Lo", "-p", path.join(tmp, "snmpd.pid")], { stdio: "ignore" }));
  await new Promise((r) => setTimeout(r, 1500));
}
// NTP (RFC 5905): a server reply to a client request; the stratum is the server's own.
const ntpServer = (port, stratum) => new Promise((res) => {
  const s = dgram.createSocket("udp4");
  s.on("message", (m, r) => {
    if (m.length < 48) return;
    const o = Buffer.alloc(48), now = (Date.now() / 1000 + 2208988800), sec = Math.floor(now), frac = Math.floor((now - sec) * 4294967296);
    o[0] = (stratum === 16 ? 3 : 0) << 6 | (m[0] >> 3 & 7) << 3 | 4; o[1] = stratum; o[2] = 6; o[3] = 0xec;
    o.write(stratum === 16 ? "\0\0\0\0" : "LOCL", 12, "latin1");
    m.copy(o, 24, 40, 48);                       // originate = the client's transmit
    for (const off of [16, 32, 40]) { o.writeUInt32BE(sec, off); o.writeUInt32BE(frac >>> 0, off + 4); }
    s.send(o, r.port, r.address);
  });
  s.bind(port, "127.0.0.1", () => { kids.push({ kill: () => s.close() }); res(); });
});
async function start() {
  await redis(); await postgres(); await mysql(); await snmp();
  await ntpServer(S.NTP, 2); await ntpServer(S.NTP16, 16);
}
function stop() {
  for (const k of kids) try { k.kill("SIGTERM"); } catch { try { k.kill(); } catch {} }
  try { execFileSync("pkill", ["-f", tmp]); } catch {}
  try { fs.rmSync(tmp, { recursive: true, force: true }); } catch {}
}
module.exports = { start, stop };
