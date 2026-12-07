// node run.js unagikuma <driverBinary>
// Starts the stand-ins, has the product run every scenario once, and scores
// its verdicts against "want", core and extra scenarios apart.
const fs = require("fs"), path = require("path"), { spawn } = require("child_process");
const { C } = require("./spec.js");
const { start, stop } = require("./fix.js");
const [product, target] = process.argv.slice(2);
const H = __dirname;
function drive(ca) {
  return new Promise((resolve) => {
    const p = spawn(target, [path.join(H, "unagi.conf")], { env: { PATH: process.env.PATH, HOME: process.env.HOME, SSL_CERT_FILE: ca, NO_PROXY: "*", no_proxy: "*" }, cwd: H });
    let out = "", err = "";
    p.stdout.on("data", (d) => (out += d));
    p.stderr.on("data", (d) => (err += d));
    const t = setTimeout(() => p.kill("SIGKILL"), 120000);
    p.on("close", () => { clearTimeout(t); try { resolve(JSON.parse(out.trim().split("\n").pop())); } catch { console.error(err.slice(-1500)); resolve({}); } });
  });
}
(async () => {
  fs.writeFileSync(path.join(H, "unagi.conf"), "$FILE revision=1 interval=1m timeout=5s attempts=1\n" + C.map((c) => `${c.id.replace(/-/g, "_")} ${c.line}`).join("\n") + "\n");
  const { ca } = await start();
  let got = {};
  try { got = await drive(ca); } finally { stop(); }
  const score = { core: [0, 0], extra: [0, 0] };
  for (const c of C) {
    const v = got[c.id] || "no verdict";
    score[c.tier][1]++;
    if (v === c.want) score[c.tier][0]++;
    console.log(`${v === c.want ? "PASS" : "FAIL"}  ${c.id.padEnd(24)} want ${c.want}${v === c.want ? "" : "  -- got " + v}`);
  }
  console.log(`\n${product}: ${score.core[0] + score.extra[0]}/${C.length} (core ${score.core[0]}/${score.core[1]}, extra ${score.extra[0]}/${score.extra[1]})`);
  process.exit(0);
})();
