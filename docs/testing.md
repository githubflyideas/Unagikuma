# Tests

Every test in this repository, by what it proves and where it is. The
frozen evals and comparisons with other tools are kept outside (see
`CLAUDE.md`).

| Kind | Proves | Where | Run |
| --- | --- | --- | --- |
| Logic | one rule at a time, on a clock the test moves: states, incidents, repeats, dependencies, grouping, value rules, schedules | `internal/engine`, `valuerule`, `schedule`, `config`, `postmortem` | `go test ./internal/engine` |
| Protocol | each check against a stand-in that speaks the protocol, right and wrong answers | `internal/probe/proto_*_test.go`, `*_test.go` beside each check | `go test ./internal/probe` |
| Misbehaving peer | a service that is silent, slow, endless or lies ends the check in its own time and a bounded amount of memory; a wrong setting is refused | tests of every check and channel; `internal/config`; the limits of `internal/server` | part of the above |
| Services | what each notification service answers, from recorded and documented answers | `internal/notify/service_answers_test.go`, `preset_contract_test.go`, `testdata/` | `go test ./internal/notify` |
| Contract | the API answers what `openapi.json` says; every language has every text; every file of a style is scoped | `internal/server/openapi_test.go`, `internal/i18n`, `web` | `go test ./internal/server ./internal/i18n ./web` |
| Storage | what a crash, a lock held by another program, a full disk and an upgrade leave behind | `internal/store`, `internal/backup` | `go test ./internal/store` |
| Cluster | joining, copying, takeover, mixed releases | `internal/cluster`, `internal/app` | `go test ./internal/app` |
| Fuzz | every parser of outside input | `Fuzz*`, listed in the `Makefile` | `make fuzz` |
| Browser | the console as people use it: the monitor form of every type, the channel form, the daily pages on a desktop, the problems of a machine that went away, and every page style in every colour theme | `e2e/editor.cjs`, `channels.cjs`, `desktop.cjs`, `problems.cjs`, `themes.cjs` | `node e2e/themes.cjs bin/unagikuma` |
| Live | the same checks against real servers | build tag `live`, servers started by `scripts/live/` | `go test -tags live ./internal/probe` |

The live tests that need more than one server have a script each:
`kafka-cluster.sh` (three brokers, of which the test stops and starts one),
`oracle-cluster.sh` (a listener that sends clients on to two databases, over
TCP and TLS), `replicas.sh` (Redis with Sentinels, a Redis Cluster, a MongoDB replica
set, a RabbitMQ cluster, and PostgreSQL and MariaDB with a replica each;
the test stops members and lets others take over), `sql-cluster.sh` (a Galera
cluster and a MySQL replication group of three each, which lose their majority,
and PgBouncer in front of PostgreSQL), `tls.sh` (seven servers with a certificate of an authority of
their own) and `proxies.sh` (squid, tinyproxy and a SOCKS5 proxy in front
of the real domain registries). What they do not cover: a real RAC, whose
nodes share their data, and WHOIS over port 43, which needs a network that
lets it out (`LIVE_WHOIS=whois.verisign-grs.com`).

All of them but the live ones run on every push. The unit tests run there
in four parts at the same time (`.github/workflows/ci.yml`).

## Conventions

- A test file is named after what it is about, not after the review or the
  bug that led to it, and stands beside the code it tests.
- A test that found a bug states the behaviour that is right, and fails
  without the fix.
- A new check or channel comes with a test against a misbehaving peer and
  one for a wrong setting, written first.
- Tests that wait for the engine's own clock call `t.Parallel()`.
- A browser test asserts that the data it needs is there before it looks at
  the page: an empty page passes every check of its looks.
