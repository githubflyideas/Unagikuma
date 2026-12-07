#!/bin/sh
# gRPC, Docker and certificate eval: score this tree, and fail on any scenario that passed
# before. Local ports 7301-7399 and a unix socket in /tmp; needs openssl.
set -eu
cd "$(dirname "$0")"
here=$(pwd)
product=unagikuma
sha256sum -c --quiet FROZEN.sha256
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
(cd ../.. && go build -o "$work/driver" ./eval/monitors/driver)
target=$work/driver run=unagikuma

node run.js "$run" "$target" >"$work/out.txt"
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
