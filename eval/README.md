# Evals

Fixed checks that score Unagikuma. Each eval is calibrated on Uptime Kuma 2.5.13 first: the checks must give it its expected results, then they are frozen (`FROZEN.sha256`) and Unagikuma is scored with them unchanged.

- CI (`ci.yml`, job `eval`): every check that passed in `expected-unagikuma.txt` must still pass.
- `eval-calibrate.yml`: when anything under `eval/` changes, Uptime Kuma must still match `expected-uptime-kuma.txt`. A change to the checks is accepted only with that run green.
- A check that starts passing is reported; add it to `expected-unagikuma.txt`.

Run locally as root: `sh eval/channels/eval.sh unagikuma`, or `sh eval/channels/eval.sh uptime-kuma <dir>` with Uptime Kuma 2.5.13 in `<dir>` (`npm ci --omit=dev`; `pip install apprise` for part 3).

## channels

One problem alert and one recovery per channel, against stand-ins for the services on this machine, checked against each service's public API: the request and the credential, the sender reporting success, the monitor named, the recovery differing or closing the alert.

- part1: 25 common channels, 100 checks.
- part2: 68 more channels both products have, 272 checks.
- part3: AlertNow, Heii On-Call, SquadCast, Apprise, Aliyun SMS, SMTP, 24 checks.

Known failures: Uptime Kuma's AlertNow recovery fails on its own heartbeat data (2 checks). Unagikuma refuses to send an SMTP password without TLS, which the part3 stand-in does not offer (4 checks).
