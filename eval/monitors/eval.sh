#!/bin/sh
# Monitor-check eval: score this tree, and fail on any scenario that passed
# before. As root: host names in /etc/hosts, ports 443 and 8443-8445.
set -eu
cd "$(dirname "$0")"
here=$(pwd)
product=unagikuma
sha256sum -c --quiet FROZEN.sha256
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
(cd ../.. && go build -o "$work/driver" ./eval/monitors/driver)
target=$work/driver run=unagikuma

# Certificates: a trusted CA; www and other.test signed by it; an expired one
# signed by it; a self-signed one nobody trusts.
k() { openssl req -new -newkey rsa:2048 -nodes -keyout "$here/$1.key" -subj "/CN=$2" -out "$work/$1.csr" 2>/dev/null; }
openssl req -x509 -newkey rsa:2048 -nodes -keyout "$work/ca.key" -out ca.crt -days 2 -subj /CN=monitor-eval \
	-addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign" 2>/dev/null
cat /etc/ssl/certs/ca-certificates.crt ca.crt >bundle.crt
mkdir -p "$work/db" && : >"$work/db/index" && echo 01 >"$work/db/serial"
printf '[ca]\ndefault_ca=c\n[c]\ndatabase=%s/db/index\nnew_certs_dir=%s/db\nserial=%s/db/serial\ndefault_md=sha256\npolicy=p\nunique_subject=no\ncopy_extensions=none\n[p]\ncommonName=supplied\n[www]\nsubjectAltName=DNS:www.mon.test\nextendedKeyUsage=serverAuth\n[other]\nsubjectAltName=DNS:other.test\nextendedKeyUsage=serverAuth\n[expired]\nsubjectAltName=DNS:expired.mon.test\nextendedKeyUsage=serverAuth\n' "$work" "$work" "$work" >"$work/ca.cnf"
k srv www.mon.test && openssl ca -batch -config "$work/ca.cnf" -cert ca.crt -keyfile "$work/ca.key" -in "$work/srv.csr" -out srv.crt -extensions www -days 2 2>/dev/null
k other other.test && openssl ca -batch -config "$work/ca.cnf" -cert ca.crt -keyfile "$work/ca.key" -in "$work/other.csr" -out other.crt -extensions other -days 2 2>/dev/null
k expired expired.mon.test && openssl ca -batch -config "$work/ca.cnf" -cert ca.crt -keyfile "$work/ca.key" -in "$work/expired.csr" -out expired.crt -extensions expired -startdate 20200101000000Z -enddate 20200201000000Z 2>/dev/null
openssl req -x509 -newkey rsa:2048 -nodes -keyout self.key -out self.crt -days 2 -subj /CN=self.mon.test -addext subjectAltName=DNS:self.mon.test 2>/dev/null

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
