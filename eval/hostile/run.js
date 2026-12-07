// node run.js unagikuma <driverBinary>
// Runs every scenario as its own check, a dozen at a time, and scores the
// verdict and the time it took.
const fs = require("fs"), path = require("path"), os = require("os"), { spawn } = require("child_process");
const { C, MEM_MB } = require("./spec.js");
const { start, stop } = require("./peers.js");
const [product, target] = process.argv.slice(2);
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "hostile-"));
function one(c) {
  return new Promise((resolve) => {
    const conf = path.join(tmp, c.id + ".conf");
    fs.writeFileSync(conf, `$FILE revision=1 interval=1m timeout=3s attempts=1\n${c.id.replace(/-/g, "_")} ${c.line}\n`);
    const t0 = Date.now();
    const p = spawn(target, [conf], { env: { PATH: process.env.PATH, HOME: process.env.HOME, NO_PROXY: "*", no_proxy: "*" }, cwd: tmp });
    let out = "";
    p.stdout.on("data", (d) => (out += d));
    p.stderr.on("data", () => {});
    let peak = 0;
    const poll = setInterval(() => { try { const m = /VmHWM:\s+(\d+)/.exec(fs.readFileSync(`/proc/${p.pid}/status`, "utf8")); if (m) peak = Math.max(peak, +m[1] / 1024); } catch {} }, 20);
    const k = setTimeout(() => p.kill("SIGKILL"), 60000);
    p.on("close", () => {
      clearTimeout(k); clearInterval(poll);
      let v = "no verdict";
      try { v = Object.values(JSON.parse(out.trim().split("\n").pop()))[0]; } catch {}
      resolve({ v, secs: (Date.now() - t0) / 1000, mb: peak });
    });
  });
}
(async () => {
  await start();
  const res = new Array(C.length);
  let next = 0;
  try {
    await Promise.all(Array.from({ length: 12 }, async () => { while (next < C.length) { const i = next++; res[i] = await one(C[i]); } }));
  } finally { stop(); }
  let score = 0;
  C.forEach((c, i) => {
    const { v, secs, mb } = res[i];
    const why = v !== c.want ? `got ${v}` : secs > c.limit ? `took ${secs.toFixed(1)}s, limit ${c.limit}s` : mb > MEM_MB ? `used ${mb.toFixed(0)} MiB, limit ${MEM_MB}` : "";
    if (!why) score++;
    console.log(`${why ? "FAIL" : "PASS"}  ${c.id.padEnd(26)} want ${c.want} within ${c.limit}s and ${MEM_MB} MiB${why ? "  -- " + why : ""}`);
  });
  console.log(`\n${product}: ${score}/${C.length}`);
  fs.rmSync(tmp, { recursive: true, force: true });
  process.exit(0);
})();
