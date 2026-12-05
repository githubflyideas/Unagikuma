# Evals

Fixed checks that score Unagikuma, written from each service's or protocol's public behaviour. They are frozen (`FROZEN.sha256`): the checks are not edited to suit the code.

- CI (`ci.yml`, job `eval`): every check that passes in `expected-unagikuma.txt` must still pass. The scores are in the run summary.
- A check that starts passing is reported; add it to `expected-unagikuma.txt`.

Run locally: `sh eval/hostlist/eval.sh`, and as root `sh eval/channels/eval.sh` or `sh eval/monitors/eval.sh`.

## channels

One problem alert and one recovery per channel, against stand-ins for the services on this machine, checked against each service's public API: the request and the credential, the sender reporting success, the monitor named, the recovery differing or closing the alert.

- part1: 25 common channels, 100 checks.
- part2: 68 more channels, 272 checks.
- part3: AlertNow, Heii On-Call, SquadCast, Apprise, Aliyun SMS, SMTP, 24 checks.

Known failures: the SMTP password is not sent without TLS, which the part3 stand-in does not offer (4 checks).

## monitors

One check per scenario against stand-ins on this machine; the verdict (up or down) must be the one any monitor should reach. Each `monitors.conf` line runs through Unagikuma's checks.

26 scenarios: HTTP status, accepted status, refused, unknown host, timeout, redirects and a redirect loop, keyword present, missing and required absent, JSON value, basic auth, POST body, custom header, expired, untrusted and wrong-name certificates, ignoring TLS errors, TCP open and closed, DNS answer and NXDOMAIN.

## hostlist

Importing a list of hosts from another system, through the public API only: reading the list (from text or from a link, with a bearer token, basic or a header), the monitors that come out of it, and what the audit keeps. The checks are written before the feature and not edited to suit it.

76 checks: only an administrator may use it; ids and addresses that are refused and the rest kept; suggestions from the device class and the list's own hint; every kind (ping, ssh, tcp, http, https, snmp) with its name and record; the same list imported twice makes no duplicate, a new kind or port is added; text from the list cannot add records or options; links refused (redirects, loopback, cloud metadata, other schemes, credentials in the address, too big, too slow); the link's secret part and any credential never reach the audit or the configuration.

Known failures (5): the checks for the ssh and tcp records and the IPv6 ssh record expect one space between `TCP` and the address, but the file writer aligns columns and writes two; the two audit checks cannot read the audit of an unregistered installation. The records are right and the audit is covered by `internal/server/hostlist_audit_test.go`.

Needs a network address other than loopback on the machine (the stand-in for the source system).
