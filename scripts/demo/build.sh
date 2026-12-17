#!/bin/sh
# Builds the static demo of the console into $1 (default dist-demo): the
# web UI as shipped, every language, the recording in scripts/demo/data.json
# and demo.js, which answers the console's requests from it. Serve the
# directory as plain files (GitHub Pages).
set -e
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
out=${1:-$root/dist-demo}
rm -rf "$out"; mkdir -p "$out/demo"
cp -R "$root/web/ui/." "$out/"
cp "$here/demo.js" "$out/demo/demo.js"
python3 - "$here/data.json" "$root/internal/i18n/locales" "$out/demo/data.json" <<'PY'
import json, os, sys
d = json.load(open(sys.argv[1]))
for f in os.listdir(sys.argv[2]):
    if f.endswith('.json'):
        d['responses']['/i18n/' + f[:-5]] = json.load(open(os.path.join(sys.argv[2], f)))
json.dump(d, open(sys.argv[3], 'w'), ensure_ascii=False)
PY
for page in index.html wall.html summary.html; do
  [ -f "$out/$page" ] || continue
  sed -i.bak 's#<link rel="stylesheet" href="app.css">#<link rel="stylesheet" href="app.css">\n<script src="demo/demo.js"></script>\n<style>.demo-ribbon{position:fixed;z-index:100;inset-block-end:12px;inset-inline:12px;margin-inline:auto;width:fit-content;max-width:calc(100vw - 24px);box-sizing:border-box;padding:8px 14px;line-height:18px;display:flex;gap:12px;align-items:center;font:13px system-ui,sans-serif;background:\#1f7a4d;color:\#fff;border-radius:999px;box-shadow:0 6px 20px rgba(0,0,0,.3)}.demo-ribbon span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}.demo-ribbon a{color:\#fff;text-decoration:underline}.demo-ribbon button{all:unset;cursor:pointer;padding:0 4px;font-size:16px;line-height:18px}.demo-ribbon button:focus-visible{outline:2px solid \#fff;outline-offset:2px}.toasts{inset-block-end:64px!important}</style>#' "$out/$page"
  rm -f "$out/$page.bak"
done
touch "$out/.nojekyll"
echo "demo built in $out"
