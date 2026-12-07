# Evals

Fixed checks that score Unagikuma, written from each service's or protocol's public behaviour. They are frozen (`FROZEN.sha256`): the checks are not edited to suit the code.

- CI (`ci.yml`, job `eval`): every check that passes in `expected-unagikuma.txt` must still pass. The scores are in the run summary.
- A check that starts passing is reported; add it to `expected-unagikuma.txt`.

Run locally as root: `sh eval/channels/eval.sh` or `sh eval/monitors/eval.sh`.

## channels

One problem alert and one recovery per channel, against stand-ins for the services on this machine, checked against each service's public API: the request and the credential, the sender reporting success, the monitor named, the recovery differing or closing the alert.

- part1: 25 common channels, 100 checks.
- part2: 68 more channels, 272 checks.
- part3: AlertNow, Heii On-Call, SquadCast, Apprise, Aliyun SMS, SMTP, 24 checks.

Known failures: the SMTP password is not sent without TLS, which the part3 stand-in does not offer (4 checks).

## monitors

One check per scenario against stand-ins on this machine; the verdict (up or down) must be the one any monitor should reach. Each `monitors.conf` line runs through Unagikuma's checks.

26 scenarios in two tiers: 24 core (what the common monitoring tools all conclude the same way) and 2 extra (a JSON value, which only some do). Both are scored. HTTP status, accepted status, refused, unknown host, timeout, redirects and a redirect loop, keyword present, missing and required absent, JSON value, basic auth, POST body, custom header, expired, untrusted and wrong-name certificates, ignoring TLS errors, TCP open and closed, DNS answer and NXDOMAIN.

## redaction

What a caller without administrator rights can read or reach: the configuration text and monitor a read token gets (values in quotes with spaces), and a test run by a write token, which must not reach this machine by loopback address forms or by a redirect (the administrator's own test still does). 18 checks. A name that resolves to loopback is covered by a unit test, not here: it needs a hosts entry the eval cannot count on.
