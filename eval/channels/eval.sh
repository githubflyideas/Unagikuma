#!/bin/sh
# Channel eval. Usage (as root: it maps the services' hosts in /etc/hosts
# and listens on ports 80, 443 and 2525):
#   eval.sh unagikuma          score this tree; fail on any check that passed before
#   eval.sh uptime-kuma <dir>  score Uptime Kuma 2.5.13 in <dir>, the reference
# The checks are frozen (FROZEN.sha256): Uptime Kuma must still match its
# expected results before a change to them is accepted.
set -eu
cd "$(dirname "$0")"
here=$(pwd)
product=$1
sha256sum -c --quiet FROZEN.sha256
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
if [ "$product" = unagikuma ]; then
	(cd ../.. && go build -o "$work/driver" ./eval/channels/driver)
	target=$work/driver
else
	target=$(cd "$2" && pwd)
fi

# A throwaway CA, and a server certificate for every host a part stands in for.
openssl req -x509 -newkey rsa:2048 -nodes -keyout "$work/ca.key" -out "$work/ca.crt" -days 2 -subj /CN=channel-eval \
	-addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign" 2>/dev/null
fail=0
for part in part1 part2 part3; do
	d=$here/$part
	cp "$work/ca.crt" "$d/ca.crt"
	cat /etc/ssl/certs/ca-certificates.crt "$work/ca.crt" >"$d/bundle.crt"
	{
		printf 'basicConstraints=CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\nsubjectAltName=@alt\n[alt]\n'
		(cd "$d" && node -e 'require("./spec.js").C.forEach((c, i) => console.log("DNS." + (i + 1) + " = " + c.host))')
	} >"$work/ext.cnf"
	openssl req -new -newkey rsa:2048 -nodes -keyout "$d/srv.key" -subj /CN=channel-eval -out "$work/srv.csr" 2>/dev/null
	openssl x509 -req -in "$work/srv.csr" -CA "$work/ca.crt" -CAkey "$work/ca.key" -CAcreateserial -days 2 \
		-extfile "$work/ext.cnf" -out "$d/srv.crt" 2>/dev/null
	mkdir -p "$d/kuma-data"
	[ -f "$d/kuma-data/db-config.json" ] || echo '{"type":"sqlite"}' >"$d/kuma-data/db-config.json"

	run=kuma
	[ "$product" = unagikuma ] && run=unagikuma
	node "$d/run.js" "$run" "$target" >"$work/$part.txt"
	tail -n 1 "$work/$part.txt"

	# A check that passed in the expected results must still pass.
	got=$(grep -E '^(PASS|FAIL)  ' "$work/$part.txt" | sed 's/  -- .*//')
	grep '^PASS' "$d/expected-$product.txt" | while IFS= read -r line; do
		printf '%s\n' "$got" | grep -qxF "$line" || echo "REGRESSION $part: ${line#PASS  }"
	done >"$work/$part.reg"
	if [ -s "$work/$part.reg" ]; then
		cat "$work/$part.reg"
		grep -E '^FAIL' "$work/$part.txt" || true
		fail=1
	fi
	printf '%s\n' "$got" | grep '^PASS' | while IFS= read -r line; do
		grep -qxF "$line" "$d/expected-$product.txt" || echo "improved $part: ${line#PASS  } (update expected-$product.txt)"
	done
done
exit $fail
