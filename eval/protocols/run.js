// node run.js unagikuma <driverBinary>
// Starts the stand-ins, has the product run every scenario once, and scores
// its verdicts against "want".
const fs = require("fs"), path = require("path"), { spawn } = require("child_process");
const { C } = require("./spec.js");
const { start, stop } = require("./standins.js");
const [product, target] = process.argv.slice(2);
const H = __dirname;
function drive() {
  return new Promise((resolve) => {
    const p = spawn(target, [path.join(H, "unagi.conf")], { env: { PATH: process.env.PATH, HOME: process.env.HOME, NO_PROXY: "*", no_proxy: "*" }, cwd: H });
    let out = "", err = "";
    p.stdout.on("data", (d) => (out += d));
    p.stderr.on("data", (d) => (err += d));
    const t = setTimeout(() => p.kill("SIGKILL"), 120000);
    p.on("close", () => { clearTimeout(t); try { resolve(JSON.parse(out.trim().split("\n").pop())); } catch { console.error(err.slice(-1500)); resolve({}); } });
  });
}
(async () => {
  fs.writeFileSync(path.join(H, "unagi.conf"), "$FILE revision=1 interval=1m timeout=5s attempts=1\n" + C.map((c) => `${c.id.replace(/-/g, "_")} ${c.line}`).join("\n") + "\n");
  await start();
  let got = {};
  try { got = await drive(); } finally { stop(); }
  let score = 0;
  for (const c of C) {
    const v = got[c.id] || "no verdict";
    if (v === c.want) score++;
    console.log(`${v === c.want ? "PASS" : "FAIL"}  ${c.id.padEnd(26)} want ${c.want}${v === c.want ? "" : "  -- got " + v}`);
  }
  console.log(`\n${product}: ${score}/${C.length}`);
  process.exit(0);
})();
