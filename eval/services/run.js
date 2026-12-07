// node run.js unagikuma <driverBinary>
// Puts the fake service manager on PATH, has the product run every scenario
// once, and scores its verdicts against "want".
const fs = require("fs"), path = require("path"), { spawn } = require("child_process");
const { C } = require("./spec.js");
const { install } = require("./fakes.js");
const [product, target] = process.argv.slice(2);
const H = __dirname;
function drive(bin) {
  return new Promise((resolve) => {
    const p = spawn(target, [path.join(H, "unagi.conf")], { env: { PATH: bin + ":" + process.env.PATH, HOME: process.env.HOME }, cwd: H });
    let out = "", err = "";
    p.stdout.on("data", (d) => (out += d));
    p.stderr.on("data", (d) => (err += d));
    const t = setTimeout(() => p.kill("SIGKILL"), 60000);
    p.on("close", () => { clearTimeout(t); try { resolve(JSON.parse(out.trim().split("\n").pop())); } catch { console.error(err.slice(-1500)); resolve({}); } });
  });
}
(async () => {
  fs.writeFileSync(path.join(H, "unagi.conf"), "$FILE revision=1 interval=1m timeout=5s attempts=1\n" + C.map((c) => `${c.id.replace(/-/g, "_")} ${c.line}`).join("\n") + "\n");
  const bin = install();
  const got = await drive(bin);
  fs.rmSync(bin, { recursive: true, force: true });
  let score = 0;
  for (const c of C) {
    const v = got[c.id] || "no verdict";
    if (v === c.want) score++;
    console.log(`${v === c.want ? "PASS" : "FAIL"}  ${c.id.padEnd(26)} want ${c.want}${v === c.want ? "" : "  -- got " + v}`);
  }
  console.log(`\n${product}: ${score}/${C.length}`);
  process.exit(0);
})();
