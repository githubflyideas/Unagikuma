# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**Yet another uptime check tool: u(ptime) + nagi(os) + kuma(Uptime Kuma).**

**Best of both worlds:** one file on one machine works out of the box, and when you want more, join other machines and it becomes a cluster. Same program, nothing to migrate.

Friendly, self-hosted monitoring: know the moment your websites and servers go down, without the noise.

**English** · [中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md)

**▶ [Try the live demo (read-only, sample data)](https://githubflyideas.github.io/Unagikuma/)**

![The monitor list of a five-site cluster: what Los Angeles, Munich, Tokyo, Paris and Singapore each see](docs/images/screen-monitors.png)

## Why Unagikuma

- **Ready in about 30 seconds.** Download one file, run it, open your browser.
- **One file, nothing else to install.** Works on Linux, macOS, Windows and FreeBSD. No Node.js, Docker or database needed; on Windows, `unagikuma service install` runs it as a service.
- **Several places, one view.** Add machines and they become a cluster: one shared configuration, and each site checks on its own and shows what the others see.
- **Changes with a safety net.** Every configuration change is a version. Compare it with the current one and restore any earlier version; the restore is itself a new version.
- **Every change on record.** The audit log lists who changed what, before and after, and its chain of hashes shows if an entry was altered. Reading it needs a registration.
- **Checks what matters.** Websites, servers, ports, ping, DNS, SSL certificates and domain expiry.
- **Watches numbers too.** Switch port traffic and temperatures over SNMP (v3 included), any value in a JSON reply, the numbers of well-known applications (nginx, Apache, Redis, Prometheus, etcd, Caddy, RabbitMQ, Grafana, Traefik, MinIO and more), a Redis INFO field or a number a SQL query returns, with limits, conditions of two fields and sudden-change alerts against the same time yesterday.
- **Alerts where you already are.** Email, SMS and calls; Feishu, DingTalk, WeCom, Telegram, Slack, Discord, Teams, LINE, Mattermost, Google Chat; PagerDuty, Opsgenie, Datadog; ntfy, Gotify, Bark, Pushover, Pushbullet, ServerChan, Apprise; and any webhook. Each can have its own message template.
- **Status pages** to keep your users in the loop.
- **Easy to switch.** Bring your monitors over from Uptime Kuma, Nagios, Checkmate, Gatus or another Unagikuma, in the web page or on the command line.
- **Easy to back up.** Download the configuration alone or everything in one encrypted archive, and restore it from the same page.
- **Free to start.** Everything works unregistered, within these limits: 5 accounts (every role counts), 300 monitors on a single installation (in a cluster 300 shared plus 30 in each site's own configuration) and 3 nodes in a cluster, the master included. The audit log is recorded either way; reading it needs a registration. A licence lifts the limits it states and never gives fewer.
- **Themes and styles.** Perfume, Country, Industrial, Calm and Passion colours and the classic interface style are free; the three other styles each have a free seven-day trial; status colours mean the same in each.
- **Speaks your language.** The interface comes in 15 languages.

## Quick start

**1.** Download the file for your system from [Releases](https://github.com/githubflyideas/Unagikuma/releases/latest) and unpack it.

**2.** Run it:

```sh
./unagikuma
```

On Windows, run `unagikuma.exe`.

**3.** Open http://localhost:8077 in your browser and create your admin account.

**4.** Click **Add monitor**, enter a website address, and you're done.

> Opening it from another computer? Use `http://<server-address>:8077` and enter the **Setup token** that the program printed when it first started.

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
  --certificate-identity-regexp 'https://github.com/githubflyideas/Unagikuma/.github/workflows/release\.yml@.*' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

# 2. The archive you downloaded matches the signed checksums:
sha256sum -c SHA256SUMS
```

Releases also ship a software bill of materials
(`unagikuma-<version>-sbom.cdx.json`, CycloneDX 1.6) listing the Go
modules the binary was built from; its checksum is part of the signed
`SHA256SUMS`.

## One machine, two machines, a cluster

- **One machine:** run the file, add a monitor, done. No database, no agents.
- **Two machines:** paste a join code under **Run mode**. Each machine checks and alerts on its own, so either one can go down without silencing your alerts.
- **A cluster:** add as many sites as you like. Every alert shows what each site sees, so you can tell "down everywhere" from "down from here".
- **Accounts:** sign-in accounts belong to one machine and are not copied between machines. Before a standby can take over, create the accounts you need on it (**Settings › Users**).

![A failing monitor with each site's result](docs/images/screen-site-view.png)

## No alert floods

- **Your own network is down?** One message about the network, not one per monitor.
- **A host is down?** Its services are not reported one by one.
- **At most three alerts a minute per channel;** the rest arrive as one summary. Recoveries always go out at once.

## Moving from another tool

In the web page, open **Config › Import and export**, pick Uptime Kuma, Nagios, Checkmate, Gatus or Unagikuma, upload the file, check the preview and add it.

![Moving from Uptime Kuma, Nagios, Checkmate or Gatus in the web page](docs/images/import.png)

Or on the command line: look first with `--dry-run` (nothing is changed), then run the same command without it.

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate and Gatus: HTTP checks are moved. Anything that cannot be moved exactly is listed and stops the import, so nothing is half-done.

## Forgot your password?

On the machine where Unagikuma runs:

```sh
./unagikuma reset-password admin
```

Type the new password twice (it is not shown). Add `--generate` to get a random one instead.


## Alerts, contacts and the listen address

- **Contacts.** E-mail and SMS go only to active people in the directory. The channel **Test** button uses that same list by default, so a test cannot look successful when nobody would receive a real alert.
- **Retries.** A failed notification channel is retried a couple of times before fallback (override with `notify.channel-retries=0` to keep the old no-retry behaviour). Probe retries are separate.
- **Listen.** The UI defaults to plain HTTP on the listen address (often `:8077`). Prefer a TLS reverse proxy or `--tls-cert` / `--tls-key` for anything beyond a private network. Agents already use pinned TLS on the same port.

## Learn more

- [User manual](docs/manual.md) — everything else, step by step
- [Changelog](CHANGELOG.md)

## License

Unagikuma Source-Available License 1.0, see [LICENSE](LICENSE). Production use is free within the free limits (5 accounts; 300 monitors on a single installation, in a cluster 300 shared plus 30 of each site's own and 3 nodes), without getting around them, and not as a service for others; beyond that a commercial licence is needed. It never becomes open source: there is no change date. Offering it to others as a hosted, managed, embedded, OEM or white-label product needs a written agreement. Releases up to v2.6.37 were published under the Apache License 2.0 and v2.7.0 to v3.1.5 under the Business Source License 1.1; they stay under the licence they were published with.
