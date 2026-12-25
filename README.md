# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**Self-hosted monitoring in one file.** Run it on one machine. Add more machines later and it becomes a cluster. Same program, nothing to migrate.

The name is u(ptime) + nagi(os) + kuma (Uptime Kuma). It is for people who run their own websites and servers and want to know at once when something goes down, without a flood of alerts.

**English** · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [Français](README.fr.md) · [العربية](README.ar.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [اردو](README.ur.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

<br>

### ▶ [Try the live demo (read-only, sample data)](https://route66traffic66-star.github.io/Unagikuma/) / [githubflyideas](https://githubflyideas.github.io/Unagikuma/)

<br>

![Running Unagikuma, opening the browser and the monitor list](docs/images/tour-v3939.gif)

![The monitor list of a five-site cluster: what Los Angeles, Munich, Tokyo, Paris and Singapore each see](docs/images/screen-monitors.png)

![The overview: the problems first, then every monitor and what needs attention](docs/images/screen-overview.png)

## Why Unagikuma

- **Download, run, open your browser.** No installer and no account with a cloud service.
- **One file, nothing else to install.** Works on Linux, macOS, Windows and FreeBSD. No Node.js or Docker, and no separate database server to install or run (storage is embedded); on Windows, `unagikuma service install` runs it as a service.
- **Several places, one view.** Add machines and they become a cluster: one shared configuration, and each site checks on its own and shows what the others see.
- **Changes with a safety net.** Every configuration change is a version. Compare it with the current one and restore any earlier version; the restore is itself a new version.
- **Every change on record.** The audit log lists who changed what, before and after, and its chain of hashes shows if an entry was altered. Reading it needs a registration.
- **35 monitor types.** HTTP, TCP, UDP, ping, DNS, NTP, SNMP, syslog, push, script checks, Docker, gRPC, Redis, PostgreSQL, MySQL, domain expiry, and service checks for SMTP, WebSocket, MQTT, AMQP, MongoDB, SSH, Kafka, MSSQL, Oracle, SIP and RADIUS. A monitor can also watch a system service, hold a status set by hand, or combine other monitors.
- **Sees the TLS it negotiates.** Every HTTPS or TLS check shows the version, cipher suite, key exchange and certificate signature it agreed on, marks weak settings, and notes a post-quantum key exchange when one is negotiated. Nothing to turn on.
- **Signs in, not only knocks.** Databases, brokers and stores (PostgreSQL, MySQL, SQL Server, Oracle, MongoDB, Redis, RabbitMQ, Kafka) are signed in to with a read-only account and asked for a number: an SQL result, the messages waiting in a queue, partitions without a leader, how many documents match. RabbitMQ, Kafka and MQTT can also be sent a message that has to come back, and MQTT topics watched for the messages of your devices.
- **Watches numbers too.** Switch port traffic and temperatures over SNMP (v3 included), any value in a JSON reply, the numbers of well-known applications (nginx, Apache, Redis, Prometheus, etcd, Caddy, RabbitMQ, Grafana, Traefik, MinIO and more, or any Prometheus /metrics page discovered automatically), a Redis INFO field or a number a SQL query returns, with limits, conditions of two fields and sudden-change alerts against the same time yesterday.
- **Assertions, not just up or down.** HTTP, raw TCP/UDP and SNMP replies take up to six content assertions (body, JSON paths, hex, patterns) joined all-or-any, built as rows in the editor; value limits take ranges and equality too.
- **HTTPS without a reverse proxy.** Settings › HTTPS serves the console over TLS on the same port: a self-signed certificate (one year, auto-renewed) or your own uploaded PEM, free; automatic Let's Encrypt certificates once registered. Plain HTTP can redirect to HTTPS. A fresh installation starts with the self-signed certificate (download it there to trust it on your devices); an existing one keeps its setting, and `--http` locks plain HTTP.
- **127 ways to send an alert.** Email, SMS and voice calls; Feishu, DingTalk, WeCom, Telegram, Slack, Discord, Teams, LINE, Mattermost, Google Chat; PagerDuty, Jira Service Management, Datadog; ntfy, Gotify, Bark, Pushover, ServerChan, PushPlus, Apprise; and any webhook. Each can have its own message template.
- **Status pages** to keep your users in the loop.
- **Easy to switch.** Bring your monitors over from Uptime Kuma, Nagios, Checkmate, Gatus or another Unagikuma, in the web page or on the command line.
- **Easy to back up.** Download the configuration alone or everything in one encrypted archive, and restore it from the same page.
- **Free, supported by sponsorship.** Monitoring and alerting work unregistered: 5 administrator accounts, 500 monitors on a single installation (in a cluster 500 shared plus 50 in each site's own configuration), 3 nodes in a cluster (the master included), and your own name, logo and status page footer. Ask the author for a registration code to unlock more monitors, accounts and nodes, account roles, the audit log, automatic ACME certificates, and keeping the sixteen colour themes and extra styles. A licence lifts the limits it states and never gives fewer.
- **Themes and styles.** Nineteen colour themes, each light and dark: Classic Indigo, Engineering Blue and Forest Green are free (with the default Matcha palette and Country); the other sixteen and the three other styles can be tried in this browser tab only (nothing is saved) and are kept once registered. The administrator picks the installation's defaults and each account may use its own. Status colours mean the same in each.
- **Speaks your language.** The interface comes in 16 languages.

## Quick start

**1.** Download the file for your system from [Releases](https://github.com/route66traffic66-star/Unagikuma/releases/latest) / [githubflyideas](https://github.com/githubflyideas/Unagikuma/releases/latest) and unpack it.

**2.** Run it:

```sh
./unagikuma
```

On Windows, double-click `unagikuma.exe`: no console window opens, it runs behind a tray icon (right-click it to open the dashboard or quit), and your browser opens on the dashboard. From a terminal the same file is the CLI as usual — `unagikuma.exe --version`, `unagikuma.exe service install`, and so on. On macOS the binary is not notarized yet, so when the archive was downloaded with a browser the first start is blocked. Run `xattr -d com.apple.quarantine ./unagikuma` once; or try to start it, then open System Settings › Privacy & Security and click *Open Anyway* (on macOS 14 and earlier, right-clicking it in Finder and choosing *Open* also works). An archive fetched with `curl` or `wget` carries no such mark and starts at once.

**3.** Open https://localhost:8077 in your browser and create your admin account. The browser warns once about the self-signed certificate; that is expected.

**4.** Click **Add monitor**, enter a website address, and you're done.

> Opening it from another computer? Use `https://<server-address>:8077` and enter the **Setup token** from the file `setup-token` in the data directory. The log says where that file is.

**Docker** (build it yourself; no image is published for now):

```sh
docker build -t unagikuma .
docker run -d --name unagikuma --restart unless-stopped -p 8077:8077 -v unagikuma-data:/data unagikuma
```

Or `docker compose up -d --build` with the included `compose.yaml`, which builds the same local image. Then open https://localhost:8077 (HTTPS by default; the browser warns once about the self-signed certificate). From another computer, the setup token is in `docker logs unagikuma`.

Upgrade: update the source, rebuild (`docker build -t unagikuma .` or `docker compose up -d --build`), and recreate the container; data stays in the volume. Using a bind mount instead of the volume? `chown -R 10001:10001 <dir>` first — the image runs as that user.

## Verifying downloads

Every release publishes `SHA256SUMS` next to the archives, and the
checksums file itself is signed with [cosign](https://docs.sigstore.dev)
keyless signing (the signer's identity is the release workflow on
GitHub — there is no private key to lose). To check a download:

```sh
# 1. The signature on SHA256SUMS is genuine:
cosign verify-blob SHA256SUMS \
  --signature SHA256SUMS.sig \
  --certificate SHA256SUMS.pem \
  --certificate-identity-regexp '^https://github\.com/(route66traffic66-star|githubflyideas)/Unagikuma/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

# 2. The archive you downloaded matches the signed checksums:
sha256sum -c SHA256SUMS
```

Releases also ship a software bill of materials
(`unagikuma-<version>-sbom.cdx.json`, CycloneDX 1.6) listing the Go
modules the binary was built from; its checksum is part of the signed
`SHA256SUMS`.

## One machine, two machines, a cluster

- **One machine:** run the file, add a monitor, done. No separate database server and no agents to install.
- **Two machines:** paste a join code under **Run mode**. Each machine checks and alerts on its own, so either one can go down without silencing your alerts.
- **A cluster:** add more sites, within the node limit of your licence (3 nodes free, the master included). Every alert shows what each site sees, so you can tell "down everywhere" from "down from here".
- **Accounts:** sign-in accounts belong to one machine and are not copied between machines. Before a standby can take over, create the accounts you need on it (**Settings › Users**).

![A failing monitor with each site's result](docs/images/screen-site-view.png)

## No alert floods

- **Your own network is down?** One message about the network, not one per monitor.
- **A host is down?** Its services are not reported one by one.
- **Rate limits with a summary.** By default a channel sends at most 20 messages a minute, and one person is sent at most 20 alerts a minute; what is held back arrives as one summary that lists every held alert. Messages about the system itself always go out.

## Moving from another tool

In the web page, open **Config › Import and export**, pick Uptime Kuma, Nagios, Checkmate, Gatus or Unagikuma, upload the file, check the preview and add it.

![Moving from Uptime Kuma, Nagios, Checkmate or Gatus in the web page](docs/images/import.png)

Imported monitors start paused: nothing checks or alerts until you resume them.

Or on the command line: look first with `--dry-run` (nothing is changed), then run the same command without it.

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate and Gatus: HTTP, port, ping and DNS checks are moved, with their settings. Anything that cannot be carried over is listed with the reason, and only that monitor is left out; the rest still import, and the report names what was not carried over.

## Forgot your password?

On the machine where Unagikuma runs:

```sh
./unagikuma reset-password admin
```

Type the new password twice (it is not shown). Add `--generate` to get a random one instead.


## Alerts, contacts and the listen address

- **Contacts.** E-mail and SMS go only to active people in the directory. The channel **Test** button uses that same list by default, so a test cannot look successful when nobody would receive a real alert.
- **Retries.** A failed notification channel is retried a couple of times before fallback (override with `notify.channel-retries=0` to keep the old no-retry behaviour). Probe retries are separate.
- **Listen.** A fresh installation serves the UI over self-signed HTTPS on the listen address (often `:8077`); an existing one keeps its setting. `--http` locks plain HTTP, `--tls-cert` / `--tls-key` lock your own certificate. Agents already use pinned TLS on the same port.

## Learn more

- [User manual](docs/manual.md) — everything else, step by step
- [Changelog](CHANGELOG.md)

## License

Unagikuma Source-Available License 1.0, see [LICENSE](LICENSE). Production use is free within the free limits (5 administrator accounts; 500 monitors on a single installation, in a cluster 500 shared plus 50 of each site's own and 3 nodes), without getting around them, and not as a service for others; beyond that a commercial licence is needed. It never becomes open source: there is no change date. Offering it to others as a hosted, managed, embedded, OEM or white-label product needs a written agreement. Releases up to v2.6.37 were published under the Apache License 2.0 and v2.7.0 to v3.1.5 under the Business Source License 1.1; they stay under the licence they were published with.
