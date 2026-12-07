// node run.js unagikuma <binary>
// Writes each scenario as a file, runs `<binary> check FILE`, and scores:
// reject = exit status not 0 and a message "FILE:LINE:" for the line holding
// the setting; accept = exit status 0 and no error.
const fs = require("fs"), os = require("os"), path = require("path"), { spawnSync } = require("child_process");
const { C } = require("./spec.js");
const [product, bin] = process.argv.slice(2);
const dir = fs.mkdtempSync(path.join(os.tmpdir(), "misconfig-"));
let score = 0;
for (const c of C) {
  const file = path.join(dir, c.id + ".conf");
  fs.writeFileSync(file, c.head + "\n" + c.body + "\n");
  const r = spawnSync(bin, ["check", file], { encoding: "utf8", timeout: 30000, env: { PATH: process.env.PATH, HOME: process.env.HOME } });
  const out = (r.stdout || "") + (r.stderr || "");
  const errLines = out.split("\n").filter((l) => /: error: /.test(l) || /^.*:\d+:\d+: error/.test(l));
  let got;
  if (r.status === 0 && errLines.length === 0) got = "accept";
  else if (errLines.length && errLines.every((l) => l.startsWith(file + ":")) && r.status !== 0) got = "reject";
  else got = "reject-unlocated";
  const ok = got === c.want;
  if (ok) score++;
  console.log(`${ok ? "PASS" : "FAIL"}  ${c.id.padEnd(28)} want ${c.want}${ok ? "" : "  -- got " + got}`);
}
console.log(`\n${product}: ${score}/${C.length}`);
fs.rmSync(dir, { recursive: true, force: true });
