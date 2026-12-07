// A `systemctl` on PATH that answers `is-active UNIT` as its manual page
// describes: the state on standard output and exit status 0 only for an
// active unit (3 for inactive, failed or activating ones, 4 for no such unit).
const fs = require("fs"), os = require("os"), path = require("path");
const STATES = { nginx: "active", "nginx.service": "active", "getty@tty1": "active", stopped: "inactive", crashed: "failed", slow: "activating" };
function install() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "svc-"));
  const cases = Object.entries(STATES).map(([u, s]) => `  ${u}) echo ${s}; exit ${s === "active" ? 0 : 3};;`).join("\n");
  fs.writeFileSync(path.join(dir, "systemctl"), `#!/bin/sh
cmd=""; unit=""
for a in "$@"; do
  case "$a" in -*) ;; *) if [ -z "$cmd" ]; then cmd=$a; elif [ -z "$unit" ]; then unit=$a; fi;; esac
done
[ "$cmd" = is-active ] || { echo "unsupported: $cmd" >&2; exit 1; }
case "$unit" in
${cases}
  *) echo inactive; exit 4;;
esac
`, { mode: 0o755 });
  return dir;
}
module.exports = { install };
