#!/bin/sh
# Redaction and local-address eval: score this tree, and fail on any check that passed
# before. Needs a network address other than loopback (the stand-in source).
set -eu
cd "$(dirname "$0")"
product=unagikuma
sha256sum -c --quiet FROZEN.sha256
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
(cd ../.. && go build -o "$work/server" ./cmd/unagikuma)
node run.js "$product" "$work/server" >"$work/out.txt"
tail -n 1 "$work/out.txt"
got=$(grep -E '^(PASS|FAIL)  ' "$work/out.txt" | sed 's/  -- .*//')
fail=0
grep '^PASS' "expected-$product.txt" | while IFS= read -r line; do
	printf '%s\n' "$got" | grep -qxF "$line" || echo "REGRESSION: ${line#PASS  }"
done >"$work/reg"
if [ -s "$work/reg" ]; then cat "$work/reg"; grep '^FAIL' "$work/out.txt" || true; fail=1; fi
printf '%s\n' "$got" | grep '^PASS' | while IFS= read -r line; do
	grep -qxF "$line" "expected-$product.txt" || echo "improved: ${line#PASS  } (update expected-$product.txt)"
done
[ -n "${EVAL_OUT:-}" ] && cp "$work/out.txt" "$EVAL_OUT"
exit $fail
