# Unagikuma user manual

How to install, configure and run Unagikuma. The [README](../README.md) has the short version.
**Contents**

- [Quick start](#quick-start)
- [monitors.conf](#monitorsconf)
- [Alerting](#alerting)
- [Status pages](#status-pages)
- [Two machines and clusters](#two-machines-and-clusters)
- [Users](#users)
- [Registration and quotas](#registration-and-quotas)
- [Moving from Uptime Kuma or Nagios](#moving-from-uptime-kuma-or-nagios)
- [Forgot your password?](#forgot-your-password)
- [Command line](#command-line)
- [Data and backups](#data-and-backups)
- [API](#api)
- [Troubleshooting](#troubleshooting)

## Quick start

Download the archive for your platform from the [releases](https://github.com/route66traffic66-star/Unagikuma/releases) (also at [githubflyideas](https://github.com/githubflyideas/Unagikuma/releases)), unpack it and run:

```sh
./unagikuma            # listens on :8077, keeps its data in ./data
```

Open `https://<host>:8077/` and create the admin account. A fresh installation serves the console over HTTPS with a self-signed certificate, so the browser warns once; that is expected. After signing in, download the certificate under **Settings › HTTPS** to trust it on your devices, or compare its fingerprint there. When you open the UI from another machine, Unagikuma asks for the one-time setup token: it is in the file `setup-token` in the data directory (readable by its owner only; the log says where), and is removed once the account exists.

On macOS the binaries are not notarized yet, so when the archive was downloaded with a browser the first start is blocked: run `xattr -d com.apple.quarantine ./unagikuma` once, or try to start it and then click *Open Anyway* under System Settings › Privacy & Security (on macOS 14 and earlier, right-clicking it in Finder and choosing *Open* also works). An archive fetched with `curl` or `wget` carries no such mark and starts at once.

Add a monitor in the UI, use **Quick add monitors** to paste a list of targets, or edit `data/monitors.conf`. Quick add takes one target per line, up to 500: a web address (`https://example.com`, `example.com/health`), `host:port`, a type and its target (`ping 10.0.0.5`, `smtp mail.example.com`), or a connection address as programs keep it (`mysql://user:password@db.lan/app`, `redis://cache.lan`, `amqps://mq.lan`, `jdbc:postgresql://db.lan/app`), whose password goes to the encrypted store. An address is written plainly: a form that cannot work (`10.0.0.256`) is refused, and a form other systems read differently (`127.1`, `010.0.0.1`) is refused with the plain address suggested, so a check is never aimed somewhere else than written. A single-label name (`nas`), a `.local` name, a trailing dot (`example.com.`) and an IPv6 zone (`fe80::1%eth0`) are accepted as written. A file that already holds a refused form keeps loading and names it as a warning.

### As a service (Linux, systemd)

A ready-to-copy unit is in [`contrib/systemd/unagikuma.service`](../contrib/systemd/unagikuma.service):

```ini
# /etc/systemd/system/unagikuma.service
[Unit]
Description=unagikuma monitoring
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/unagikuma server --data /var/lib/unagikuma
ExecReload=/bin/kill -HUP $MAINPID
Restart=on-failure
RestartSec=5
TimeoutStopSec=30
LimitNOFILE=65536
DynamicUser=yes
StateDirectory=unagikuma
AmbientCapabilities=CAP_NET_RAW CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_RAW CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ProtectKernelTunables=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes

[Install]
WantedBy=multi-user.target
```

Several installations on one machine use the template unit [`contrib/systemd/unagikuma@.service`](../contrib/systemd/unagikuma@.service). Each instance name is its own data directory under `/var/lib/unagikuma/`:

```sh
# /etc/systemd/system/unagikuma@.service  (copy from contrib/systemd)
systemctl enable --now unagikuma@shop    # data in /var/lib/unagikuma/shop
systemctl enable --now unagikuma@ops     # data in /var/lib/unagikuma/ops
```

The first installation takes port 8077; the next takes the next free port, and each keeps its own from then on (see [Several installations on one machine](#command-line)). Pass `--listen` in `ExecStart` if you want a fixed address.

`systemctl reload unagikuma` makes the server re-read `monitors.conf` (it sends `SIGHUP`). The unit keeps the process to what it needs: `CAP_NET_RAW` for ICMP and `CAP_NET_BIND_SERVICE` for ports below 1024 (an automatic certificate needs 80 or 443, a syslog listener 514), a read-only system and no home directories.

`CAP_NET_RAW` is only needed for ICMP ping on systems where unprivileged ping sockets are disabled (`net.ipv4.ping_group_range`). Without either (as on a stock Debian or Ubuntu), a ping check knocks on TCP ports 443, 80 and 22 instead: a host that accepts or refuses the connection is up, and the result says it was checked over TCP. If all three ports stay silent, the check reports that this host lacks the privilege rather than marking the target down. `fallback=off` turns the TCP knock off.

### In a container

No container image is published for now. The [`Dockerfile`](../Dockerfile) builds the server from source in two stages and runs it as an unprivileged user; the data is the `/data` volume. The included `compose.yaml` builds the same local image (`docker compose up -d --build`):

```sh
docker build -t unagikuma .
docker run -d --name unagikuma -p 8077:8077 -v unagikuma-data:/data unagikuma
```

Add `--cap-add NET_RAW` for ICMP ping (without it a ping check knocks on TCP ports). The image checks `/healthz` itself.

### As a service (Windows)

In an Administrator PowerShell, in the folder of `unagikuma.exe`:

```powershell
.\unagikuma.exe service install -- server --data C:\ProgramData\unagikuma --log-file C:\ProgramData\unagikuma\unagikuma.log
.\unagikuma.exe service uninstall
```

The service starts automatically and is restarted if it stops. A second installation needs its own service name and data directory:

```powershell
.\unagikuma.exe service install --name unagikuma-shop -- server --data C:\ProgramData\unagikuma-shop --listen 127.0.0.1:8078 --log-file C:\ProgramData\unagikuma-shop\unagikuma.log
.\unagikuma.exe service uninstall --name unagikuma-shop
```

Windows is supported, with some checks possibly unsupported:

- ICMP ping needs the service to run as Administrator (or LocalSystem); otherwise ping checks knock on TCP ports instead.
- A weak UDP check (L1) may report that this platform cannot see a closed port, and stays UNKNOWN instead of OK or down.
- A fixed source port (`src-port=`) held by another program may not be detected.

## monitors.conf

```text
; revision, then the defaults for every monitor
$FILE revision=2026102301 interval=1m retry=15s timeout=5s attempts=3

$SET notify.repeat=30m

; notification channels, and the alert channels every alert goes to
ops      IN CHANNEL feishu url=${secret:ops_webhook}
mail     IN CHANNEL email host=smtp.example.com port=587 tls=starttls username=alerts@example.com password=${secret:smtp} from=alerts@example.com to=oncall@example.com system=yes
default  IN POLICY chain=ops,mail

; monitors: name [interval] IN TYPE target key=value...
www      IN HTTP https://www.example.com/ title="Website" keyword="Welcome" group=public
api  30s IN HTTP https://api.example.com/health json-path=$.status json-expect=ok
db       IN TCP  10.0.0.5:5432 title="Postgres"
gw       IN PING 192.168.1.1
time     IN UDP  10.0.0.1:ntp authorized=yes
switch   IN UDP  10.0.0.2:snmp community=${secret:snmp_ro}
backup   IN PUSH period=24h grace=2h
company  IN DOMAIN example.com days=45 critical-days=10

; a public status page at /status/main
main     IN STATUSPAGE "Service status" select="group:public"
```

- The revision is a date and a two-digit count of that day's changes (`2026102301` is the first change of 23 October 2026), as DNS zone serials are. It only ever goes up: from the 100th change of a day on, it continues with the next day's numbers (the log says so), and a hand edit must use a number above the current one — `unagikuma serial bump` sets it.
- After editing the file by hand, **increase the revision** on the `$FILE` line; Unagikuma then validates and applies it. Saving a monitor or channel in the web UI raises it for you. Files from earlier releases start with an `@ IN SOA … ( serial interval retry timeout attempts )` line instead; it still works the same way, and its first number is the revision. **Config & import › monitors.conf** shows the file read-only, with a copy button; edit it on the server. A file with errors is never applied: the last good version keeps running and the UI shows what is wrong. On a first start there is no last good version yet; instead of refusing to start, Unagikuma starts in a repair mode — the web UI runs, the banner shows the errors, and nothing is monitored until the configuration is fixed and saved, which starts normal operation without a restart.
- Credentials never need to be in the file: store them under **Advanced › Secrets** and refer to them as `${secret:name}`. A credential an administrator enters in the monitor form is stored that way by itself, as `mon_<monitor>_<option>` (for a monitor of a site's own configuration with a mark of that installation at the end, because the master's secrets are copied to every machine); the form shows it as stored and can only replace it. A secret the configuration still uses cannot be deleted: the refusal names the records that use it. On a monitor that uses one, an operator may change the title, description, tags, group, timing, limits and alerts, and pause or delete it; what it checks and with what is an administrator's to change. Values from the environment can be used as `${env:NAME}` when the server is started with `--allow-env NAME`.
- Every monitor also takes `description=` (a line of text shown on its page), `tags=` (`tags=site:bj,rack:a3`: comma-separated names, each with a value after `:` or without one, which `select="tag:…"` matches), `recover-attempts=` (good checks in a row before a failed monitor counts as recovered, 1 to 100; `engine.recover-attempts`, 1, by default), `scope=` (`lan` for a target on the local network, `wan` for one behind the uplink; `auto`, the default, decides by the address the check reached, and decides what an outage of this host's network or uplink holds back) and `was=` (the monitor's previous name, written by hand when renaming it in the file: its history is carried over, and the option does nothing afterwards).
- Monitors are grouped into hosts by the address they check; `device=core-sw1` groups monitors of several addresses under one name. A host with a PING monitor is UP or DOWN by that ping.
- `parent=gw` (or `parent=sw1,gw`) declares a dependency: while a parent is down, a failing child is shown as UNREACHABLE and not notified. If the child is still down once its parents are back, it is notified as usual.
- Maintenance windows hold notifications for the monitors they select; that time does not count against uptime, and a monitor still down when the window closes is notified then:

  ```text
  sunday  IN MAINT "Server room work" select="tag:site:bj" every=sun start=02:00 duration=2h notify=yes
  upgrade IN MAINT "Core switch upgrade" select="cidr:10.0.0.0/24" at="2026-11-01 22:00" duration=3h
  backups IN MAINT "Nightly backup" select="group:db" cron="30 2 * * 1-5" duration=40m
  ```

  `select=` takes fields that only depend on the configuration: `name`, `title`, `type`, `svc`, `port`, `host`, `cidr`, `tag`, `group`, `policy`, `node`, `area`, plus free text; terms are AND-ed, commas mean "any of", `-` negates, `/…/` is a regular expression.
- HTTPS checks and TCP checks with `tls=yes` watch their certificate: inside `probe.cert-warn-days` (62) they are degraded, inside `probe.cert-critical-days` (7) they fail, and an expired certificate always fails — also with `insecure=yes`. For a certificate with a short life these defaults are shorter: at most a quarter of its life for the warning and an eighth for the failure, so one of 90 days warns at 22 days and one of 47 at 11. Such certificates are renewed when a third of their life is left, so a warning means that the renewal did not happen. `cert-days=` and `cert-critical-days=` on a monitor set its own thresholds and are taken as written (0 turns one off).
- An HTTP check reads the first 1 MiB of the body, after undoing its `Content-Encoding` (gzip, and deflate in both the zlib and the raw form); assertions see those bytes and the rest is not read. A body that ends before its length, a chunked body without its last chunk, or one that does not decode fails the check, even when the expected text had already arrived. Redirects are followed up to `max-redirects=` (0 to 10, default 10); one more, or a loop, fails, and the check shows how many it followed and where it ended (without the query). `no-follow=yes` judges the redirect itself instead. `cookies=yes` keeps the cookies a reply sets for the next request of the same check, such as a sign-in that redirects to the page; each run starts with none, monitors never share them, and they are never shown in the evidence.
- A check that speaks TLS (HTTPS, TCP with `tls=yes`, PostgreSQL or MySQL with `ssl=yes`) also shows what its handshake negotiated — the TLS version, cipher suite, key exchange and the certificate's signature and key — on the monitor page and in the check evidence, with no setting to turn on. Weak settings (an old TLS version, a SHA1 or MD5 certificate signature, an RSA key under 2048 bits) are marked *weak TLS* in the list; a post-quantum key exchange is noted when one is negotiated. This only reports the handshake the check already made: it makes no extra connections, and it sends no alerts of its own. A server that only speaks TLS 1.1 or older fails the handshake, as before.
- A PING check sends 3 echo requests and fails when more than `probe.ping-loss` (50%) of them go unanswered; less loss marks it degraded. `loss=` on a monitor sets its own threshold (`loss=0` fails only when every request is lost). `source=ADDR` sends from one of this machine's addresses (an IP, not a name; its family must match the target's), and `echo-timeout=` (100ms–60s) counts a reply that comes later as lost. `size=` is the payload in bytes: 0 sends empty echo requests (matched by their identifier and sequence), otherwise 8 to 1400. The value rules judge a ping too: `value=loss` (the share of requests lost, in percent), `value=jitter` (the mean difference between consecutive round trips) or `value=rtt` (the average round trip), with `warn=` and `crit=` as on any value — `count=20 value=loss warn=10% crit=30%` is degraded above 10% and fails above 30%, and exactly 30% does not cross. Jitter needs two replies: with fewer the rules have no value and say so. A name with both IPv4 and IPv6 addresses is tried on the second family when the first gets no answer, so a run of a name may send twice the packets; `family=4` or `family=6` pins one.
- **What a check may send.** One run sends at most 64 KiB, a UDP payload at most 1472 bytes, and one monitor averages at most 16 KiB a second (bytes x attempts / interval). All the monitors of one host together may send it at most 64 KiB a second and start at most 100 checks a second (each node that checks counts). A file over a limit is refused when it is loaded, with the line and the host named; this machine's own addresses are not limited.
- A UDP check that only shows the port is not closed (L1, marked *weak*: `SYSLOG`, `snmptrap`, unknown ports) counts silence as "probably open" only while the host itself answers a ping (or a TCP knock). If the host does not answer either, the check is UNKNOWN instead of OK; if it is reported unreachable, the check fails. `host-check=off` accepts silence alone, for hosts that answer nothing at all.
- Pings and weak UDP checks of the same address start at least `probe.same-target-gap` (1s) apart on each node, because devices limit how many ICMP replies they send and a burst can look like packet loss or an open port. Checks that share a fixed source port (`src-port=`) take turns; if the port stays busy, or another program holds it, the check is UNKNOWN for that round instead of down.
- Two monitors that check exactly the same thing (same type, target, options, timeout and nodes — typically one service added twice) send every request twice. `unagikuma check` and the monitor form point this out; `share=yes` on one of them makes it use the result of the other's check from the last `probe.share-window` (10s) instead of checking again. Each monitor keeps its own thresholds, incidents and notifications.
- `DOMAIN` watches when a domain's registration expires, asking the registry over RDAP (or WHOIS where there is no RDAP), every 6 hours by default and at most hourly. Inside `days=` (30) it is degraded, inside `critical-days=` (7) it fails; if no registry answers it is UNKNOWN, never down. A name the registry does not know is not registered, and the check fails: the registration has lapsed, or the monitor names a host (`www.example.com`) in place of the domain. The registry is asked through the proxy in `HTTPS_PROXY` (and not for the names in `NO_PROXY`) when the server has one; `proxy=` names another for this monitor (`http://proxy:3128`, `socks5://proxy:1080`), and `proxy=none` goes without. In a cluster each machine follows its own `HTTPS_PROXY`, while a `proxy=` holds for all of them. WHOIS needs a proxy that allows connections to port 43; RDAP uses 443. The result names the proxy it went through. Every other check tests the path it names and never uses the proxy of the environment. **Monitors › Expiry dates** lists every domain and TLS certificate, soonest first.
- `unagikuma keywords` lists the UDP keywords and what each check proves.
- Every day at 10:00 (`notify.daily-report-at`) a status report lists the hosts that are DOWN and UP and every service that is not OK; **Notices & status › Daily report** previews it and sends it on demand. It covers every monitor and goes to the alert channels (the system channels while there are none). A person can be switched off in **Contacts**, a channel with `report=no`.

**What else a check takes.** The monitor form shows each of these at the types that take it, and `GET /api/v1/monitor_schema` lists every option with its limits:

| Option | Types | What it does |
|---|---|---|
| `basic=`, `bearer=`, `header.<name>=` | `HTTP`, `APP` (`basic=`, `bearer=`) | signs in with `user:password` or a token, or sends a header such as `header.Authorization=`; `basic=` and `bearer=` exclude each other |
| `user-agent=` | `HTTP`, `APP` | the browser name to send |
| `servername=` | every type over TLS | the name asked for in the handshake (SNI) and expected in the certificate, when it is not the address |
| `qtype=` | `DNS` | the record type to ask for: `A` (default), `AAAA`, `CNAME`, `MX`, `NS`, `TXT`, `SOA`, `PTR`, `SRV` or `CAA`; needs `query=` |
| `rcode=` | `DNS` | the answer code that is right: `NOERROR` (default), `NXDOMAIN`, `SERVFAIL` or `REFUSED` |
| `min-answers=` | `DNS` | fails with fewer answer records (0 to 1000) |
| `aa=yes` | `DNS` | only an authoritative answer is right |
| `recurse=no` | `DNS` | asks the server for what it knows itself, as for an authoritative server (default `yes`) |
| `max-offset=` | `NTP` | fails when the server's clock differs from this machine's by more (1 ms to 24 h, default 1 s) |
| `max-stratum=` | `NTP` | fails when the server's stratum is higher (1 to 16, default 15) |
| `oid=` | `SNMP` | the object to read |
| `rdap=`, `whois=` | `DOMAIN` | the RDAP service, or the WHOIS server, to ask instead of the registry's own |
| `send-hex=` | `TCP`, `UDP` | the bytes to send, in hexadecimal, instead of `send=` |
| `expect-len=` | `UDP` | the reply must have this many bytes (1 to 65535) |
| `accept-from=` | `UDP` | whose replies count: `connected` (default) and `same-ip` (the same over an unconnected socket) take the address and port asked, `any-port` any port of that address, for a device that answers from another one |
| `retransmit=` | `UDP` and the types over it | how often an unanswered request is sent again within one check (0 to 5, default 1) |
| `on-filtered=abstain` | every network check | the check is UNKNOWN, not down (`fail`, the default), when a firewall refuses the packet with an ICMP "prohibited" answer or this machine's own firewall does not let it out; a firewall that drops it silently looks like a timeout |
| `allow-metadata=yes` | every network check | lets the check reach a cloud metadata address such as 169.254.169.254, which is refused otherwise; only administrators may set it |

### Values: limits and sudden changes

Some checks read a number: the value at `json-path=` of an HTTP check, the OID an SNMP check reads, a network port's traffic (`port=`) or a temperature sensor (`sensor=`). The same rules judge any of them:

A limit's unit has to measure the value: `value=util` takes `70` or `70%`, `value=in` takes `500Mbps`, a temperature takes `35` or `35°C`; `500Mbps` as a limit on a percentage is refused. On one side `crit` lies further out than `warn`, and `>=` / `<=` include the limit itself. An OID that is a counter (Counter32, Counter64) is judged by its rate per second, not its ever-growing total. `expect=` on an SNMP number must be that number exactly; use `expect-num=` to compare. On a DNS A, AAAA, CNAME, NS or PTR answer `expect=` must be the same address or name; on MX or TXT it may be part of the answer. Every option's type and what it may be judged by is in [value-types](value-types.md).

```text
sw1-g0-1   1m IN SNMP 10.0.0.2 port=Gi0/1 community=${secret:ro} value=util warn=70 crit=90 change=50% compare=24h min=5
room-temp     IN SNMP 10.0.0.3 sensor="Inlet" version=3 user=mon auth=sha auth-pass=${secret:a} priv=aes priv-pass=${secret:p} warn=35 crit=40 for=5m
api-queue     IN HTTP https://api.example.com/q json-path=$.data.depth warn=500 crit=1000
stock         IN HTTP https://shop.example.com/s json-path=$.n crit=<10
```

- `warn=` makes the monitor degraded above the value, `crit=` fails it (`<10` means below 10). Units can be written: `80%`, `500Mbps`, `1.5GB`, `35`. A capital B is bytes and bps a rate; a small b (`1Gb`) is refused as ambiguous. On a time, `m` is minutes: `5m`, `500ms`, `2h`, `1d12h`.
- `change=50%` warns when the value moves more than that from its reference: the check before (`compare=previous`, the default) or the median of the values within `values.median-window` (10m) around the same time a day or a week earlier (`compare=24h`, `7d`). Until there is such a reference the monitor page says it is learning and nothing is judged. `min=` ignores changes while both values are below it; `direction=up` or `down` looks one way only; a value that falls to 0 from above `min=` warns too.
- `for=5m` counts a breach only after it has lasted that long.
- A port: `value=` is `util` (the busier direction as a share of the port speed, the default), `in` or `out` (bits per second). Counters are 64-bit where the device has them, and the rate is worked out on the whole number, exact even near the top of a 64-bit counter. A round with no rate to judge (the first reading, a counter that went back after a restart, or `value=util` on a port that reports no speed) is UNKNOWN when `crit=` is set, so it neither fails nor passes the check; with only `warn=` the port's own state stands. The port fails while it is down, unless an administrator shut it; a port that renegotiates to a lower speed warns. Ports are found by name (`ifName`, then the description), once, and found again after the device renumbers them. A name that more than one port has is UNKNOWN, never the first one found: `if-index=5` then picks the port by its index, and the check fails if that index is gone or has another name.
- A sensor: ENTITY-SENSOR-MIB by default, or `profile=huawei`, `h3c` or `cisco` for those vendors' tables.
- SNMPv3: `version=3 user=` with `auth=` (md5, sha, sha256, sha512) and `auth-pass=`, and for encryption `priv=` (des, aes) and `priv-pass=`. Keep the passwords in secrets; they never appear in evidence or logs.
- Only GET (and GETNEXT, to find a port or sensor by name) is sent; nothing on the device is changed or walked in bulk.
- The values behind `change=` are kept for as long as `compare=` reaches back (at most 30 days), thinned out for long times, and survive a restart. Monitors without `change=` keep none. `for=` is at most 30 days too.

### Content assertions

HTTP, raw TCP/UDP and SNMP checks can assert on the reply itself, in the editor's assertion builder or in the file as `assert.1` … `assert.6` with `assert-match=all` (the default: every assertion must hold) or `assert-match=any` (one holding is enough). The older single options — `keyword=`, `absent=`, `keyword-regex=`, `json-path=` with `json-expect=` / `json-expect-num=`, `expect=`, `expect-hex=`, `expect-regex=`, `expect-num=` — keep working and join the same all/any evaluation: with `assert-match=any`, a legacy option holding is enough on its own, exactly like an `assert.N` row.

```text
api   30s IN HTTP https://api.example.com/health assert.1="json $.status eq ok" assert.2="json $.queue num <100" assert.3="not-contains maintenance"
cache     IN TCP 10.0.0.20:6379 send="PING\r\n" assert.1="contains +PONG" assert.2="not-contains ERR"
```

- HTTP rows are `contains`, `not-contains` or `regex` on the body, or `json <path> <op> [value]` with `exists`, `eq`, `ne`, `contains`, `not-contains`, `regex` or `num` (a comparison such as `>=10`). The first JSON path also feeds `warn=` / `crit=` when `json-path=` is not set.
- Raw TCP/UDP rows are `contains`, `not-contains`, `hex` or `regex` on the reply bytes. `expect-hex=` matches its bytes **anywhere** in the reply (it used to mean the reply must start with them); `expect=` and `expect-hex=` are both checked when both are set, neither shadows the other. A TCP check that only sends (`send=` with no assertion) does not wait for a reply.
- SNMP rows are `eq`, `ne`, `contains`, `not-contains`, `regex` or `num` on the value read.
- DNS `expect-all=` is the **exact set** of answers: an added or a missing record fails, not only a missing one.
- DNS `ttl-min=` and `ttl-max=` (seconds, both included) bound the TTL of every record that answers the query. An answer through aliases (CNAME) is followed from the name asked to the record of the type asked, through at most `max-cname=` aliases (0 to 16, default 8); more, a loop, or an alias that ends with no such record fails.
- A malformed assertion — bad hex, a broken pattern, an unknown operator — is refused when the configuration loads and fails the check if it ever gets through; it is never silently dropped.
- `warn=` / `crit=` limits take `>`, `>=`, `<`, `<=`, `=` and `!=`, alone or joined two to four at a time with one `and` or one `or` (`warn="<18 or >28"`, `crit="busy>50 and queue>100"`). A named field that reports nothing makes the judgement *missing* (degraded, named as such), never a silent OK; a named warn that already holds shows even when the primary value is absent.

### Script checks

> Experimental.

`EXEC` runs a check script using the Nagios plugin conventions: exit status 0 is OK, 1 WARNING (shown as DEGRADED), 2 CRITICAL, 3 UNKNOWN; the first output line is the status text and performance data after `|` is kept as metrics, with each value shown in the evidence as written with its unit (`42 ms`, `80 %`, `1024 B`, `123 c`); a value of `U` is no value and is not recorded. Existing plugins and in-house scripts work unchanged:

```text
disk-db1  IN EXEC check_disk args="-w 20% -c 10% -p /data" device=db1
load-db1  IN EXEC check_load args="-w 5,4,3 -c 10,8,6" device=db1
nrpe-web  IN EXEC "check_nrpe -H $HOSTADDRESS$ -c check_users" address=10.0.0.21
```

- Scripts are looked up only in the check-scripts directory of the machine that runs the check: `<data>/check-scripts`, or `--script-dir dir1,dir2`. The directory is created on first start with a README and an example (`check_example`). The configuration names a file there, never a path, and nothing goes through a shell.
- In a cluster each machine runs its own copy, so copy scripts to every machine that runs the check (scp, Ansible…); Unagikuma does not upload them. New script checks start **paused**: enabling one checks that every node running it has the script, and refuses with the list of nodes that lack it. **Settings › Check scripts** shows each check's script on each node (present, missing, not executable, another version) and the sidebar shows a red count while an enabled script check cannot run somewhere.
- Plugins get a minimal environment (`PATH`, `UNAGIKUMA_MONITOR`, `UNAGIKUMA_ADDRESS`, `UNAGIKUMA_TIMEOUT`), not the server's. `$HOSTADDRESS$`, `$SERVICEDESC$` and `$TIMEOUT$` are replaced in arguments. At the timeout the plugin and everything it started are killed and the check is UNKNOWN: its answer never came, so it is neither down nor what it said last time.
- Only administrators can add EXEC checks or change what they run. `probe.exec-concurrency` limits plugins running at once per node.


### Application status pages (APP)

A well-known application has a status page of its own, and an APP monitor reads it: `app=` names the application, and its profile says where the page is and what each number on it is. The address may be a URL, `host` or `host:port`; the profile's page and port fill in what it leaves out. `field=` names the number the limits judge (the profile's main one when it is not given); a total that only grows, such as requests, is judged by its rate per second. A reply that is not that application's page fails and says what is missing. `warn=` and `crit=` may also join two to four comparisons of the page's fields, all with `and` or all with `or`, such as `crit="busy>50 and queue>100"` (every comparison must hold) or `warn="free_bytes<100GB or drives_offline>0"` (any one); the same works on a REDIS monitor with `field=`. The units follow each field, a total that only grows is compared by its rate, and `and` and `or` are not mixed in one condition.

```
web1  30s IN APP 10.0.0.5 app=nginx warn=800 crit=1500
web2  30s IN APP 10.0.0.5 app=nginx field=requests warn=2000
apa   30s IN APP 10.0.0.6 app=apache field=busy crit=45
lb    30s IN APP 10.0.0.7:8404 app=haproxy select=proxy=www field=sessions warn=500
node  30s IN APP 10.0.0.9:9100 app=metrics field=node_load1 warn=4 crit=8
```

| `app=` | Page | Reader | Needs in the application |
|---|---|---|---|
| `nginx` | `/nginx_status` | text | `stub_status` in a location block |
| `apache` | `/server-status?auto` | text | `mod_status` |
| `lighttpd` | `/server-status?auto` | text | `mod_status`, `status.status-url` |
| `php-fpm` | `/status` | text | `pm.status_path` in the pool |
| `haproxy` | `/metrics` (port 8404) | metrics | the built-in Prometheus exporter |
| `prometheus` | `/metrics` (port 9090) | metrics | nothing |
| `etcd` | `/metrics` (port 2379) | metrics | nothing |
| `caddy` | `/metrics` (admin port 2019) | metrics | `servers { metrics }` |
| `rabbitmq` | `/metrics` (port 15692) | metrics | the `rabbitmq_prometheus` plugin |
| `grafana` | `/metrics` (port 3000) | metrics | nothing |
| `traefik` | `/metrics` (port 8082) | metrics | `metrics.prometheus` on its own entry point |
| `minio` | `/minio/v2/metrics/cluster` (port 9000) | metrics | `MINIO_PROMETHEUS_AUTH_TYPE=public` |
| `metrics` | `/metrics` (no port guessed) | metrics, auto-discovered | any Prometheus exposition page |

`app=metrics` is for every other Prometheus exporter: it discovers the page's metrics itself. Give the full URL, or `host:port` and `/metrics` is added; a bare host means port 80, because there is no application's port to guess. Leave `field=` empty and use Test now in the editor to see the discovered metrics, then click one to judge it; a `# TYPE counter` metric is judged by its rate per second, `select=label=value` narrows to one series, and `warn=`/`crit=` need a `field=` (without one they are refused, not silently ignored). Histogram bucket and summary quantile series are marked as such: their value sums the buckets or quantiles, so narrow with `select=le=...` or `select=quantile=...`, or judge the `_sum`/`_count` series instead.

A REDIS monitor reads Redis the same way: `field=` names a number of `INFO` (connected clients, memory used, keys evicted, and so on, listed in the monitor form) and the limits judge it, with a counter such as commands processed judged by its rate:

```
cache IN REDIS 10.0.0.20 password=${secret:redis} field=used_memory warn=1GB crit=2GB
```

A POSTGRES or MYSQL monitor can judge a number a query returns: `query=` is one `SELECT` that returns exactly one row whose first column is the number (a boolean such as `pg_is_in_recovery()` counts as 1 or 0), and `warn=`, `crit=` and the other rules judge it. No row, more than one row, NULL, text, NaN or infinity is no value, and neither is a query the account may not run or that names a table, column, function or variable this server does not have: the check is then UNKNOWN, not down, and nothing is recorded. Other errors (too many connections, a syntax error) fail it. The check logs in with `user=` to run it. It is meant to change nothing, and does its best to: the statement must be a single `SELECT` (no `;` inside it, no `INTO`, no locking read such as `FOR UPDATE`, no lock hint of SQL Server such as `UPDLOCK`, no comment that MySQL runs such as `/*! … */`, so a literal containing `;` or `INTO` is refused too), the session is made read-only before it runs (a read-only transaction in PostgreSQL, which PgBouncer passes on, though not with `pool_mode = statement`; `SET SESSION TRANSACTION READ ONLY` in MySQL), the server is asked to stop the statement when the check gives up (`statement_timeout` in PostgreSQL, `max_execution_time` or `max_statement_time` in MySQL and MariaDB), and the account should be one that can only read: a read-only session does not stop every function with a side effect (`pg_terminate_backend()`, `dblink_exec()`, `GET_LOCK()`), which an account without those rights cannot call. Only administrators may add a check that runs a query.

```
orders IN POSTGRES db1 user=monitor password=${secret:pg} database=shop query="SELECT count(*) FROM orders WHERE created_at > now() - interval '5 minutes'" crit=<1
conn   IN MYSQL    db2 user=monitor password=${secret:my} query="SELECT COUNT(*) FROM information_schema.processlist" warn=150
```

**Members of a replicated service.** A server can answer while the service around it is broken. `role=` holds a member to its part, and then the check also asks whether that part is fulfilled:

| Type | `role=` | Fails when | Degraded when |
|---|---|---|---|
| `POSTGRES` | `primary` | the server is a standby | |
| | `replica` | it is a primary, or receives nothing from its primary | |
| `MYSQL` (and MariaDB) | `primary` | the server is read-only | |
| | `replica` | it is no replica, or receives or applies nothing from one of the servers it follows; the reason the server gives is in the result, and otherwise how many seconds it is behind | it is a member of a group that has no majority, or copies the data of its group |
| `REDIS` (and Valkey) | `master` | it is a replica | |
| | `replica` | it is a master, or not connected to its master | it is copying the data of its master |
| | `sentinel` | the Sentinels agree that a master is down and none took its place | this Sentinel alone misses a master, or too few Sentinels are left to replace one |
| `MONGODB` | `primary`, `secondary`, … | the member has another part | the replica set has no primary, so nothing can be written |

`POSTGRES` and `MYSQL` need `user=` for it; the account of a MySQL replica needs `REPLICATION CLIENT` (MariaDB: `REPLICA MONITOR`) and is told so when it lacks it. A member of a MySQL replication group (InnoDB Cluster) that is not its primary counts as a replica; the account needs `GRANT SELECT ON performance_schema.replication_group_members` to see the group, also for what follows. A standby of PostgreSQL that takes its changes from an archive, and services that replicate in their own way, are held to the part alone. How far a standby is behind is a query: `query="SELECT coalesce(extract(epoch FROM now() - pg_last_xact_replay_timestamp()), 0)" warn=60`.

Without `role=`, a `MYSQL` monitor that signs in fails when the server is a Galera node (MariaDB Galera Cluster, Percona XtraDB Cluster) that serves nothing, as one without the majority does although it answers a ping, or the primary of a replication group that has lost its majority, where every write waits without end, or a server its group has dropped. A `REDIS` monitor fails when the node belongs to a Redis Cluster that serves nothing (it looks up one key, `unagikuma`, that need not exist), a `MONGODB` monitor when the member is neither primary nor secondary, and it is degraded when the set has no primary. A RabbitMQ cluster that has lost its majority still accepts logins and names its queues: `roundtrip=yes` finds that out.

More services are signed in to and asked for a number. Each needs an account that can only read; without `user=` the check ends at the service's greeting, as before.

- `MSSQL` signs in with a SQL Server login and runs `SELECT 1`, or `query=` with the same rules as above (`database=` picks the database). The login is sent over an encrypted connection only, and a server without encryption is refused; `ssl=yes` also verifies its certificate, which many servers sign themselves. `tls=yes` is for a server that expects TLS from the first byte (TDS 8, "strict"). SQL Server has no read-only session, so the statement itself is held to one `SELECT`: no word that starts another statement, writes or locks, and no comments; write a column with such a name in `[brackets]`. Windows authentication is not supported.
- `ORACLE` signs in to the service named by `service=` (a service name, as in `lsnrctl services`; not a SID) and runs `SELECT 1 FROM DUAL`, or `query=`. It needs no Oracle client, and works with 11.2 and later. The password is never sent as such: both sides prove that they know it, and a server that cannot prove it is reported. The statement runs in a read-only transaction; database links (`@`), sequences, `DBMS_…` and `UTL_…` packages and comments are refused when the file is loaded. The first column has to be a number, or a text that is one; for a `CLOB` use `TO_CHAR`. When the password of the account is about to expire, the result says so. An account that has only the old 10g password verifier, and a server that demands native network encryption, are reported as such; use `tls=yes` with a TCPS port. The address of a cluster (a RAC SCAN address) belongs to a listener that sends each client on to a node. Name the nodes in `cluster=`, as the listener names them, and the check signs in where it is sent, at most two steps away: `cluster=node1-vip:1521,node2-vip:1521`. To a host that is neither the monitor's own nor in `cluster=` it does not go, because the account would go along; the result then names the address that is missing. To watch each node, give each a monitor of its own.
- `AMQP` signs in (PLAIN), opens `vhost=` (default `/`) and, with `queue=`, asks for that queue without creating it or taking a message: `messages` are the ones waiting, `consumers` those reading. A queue that does not exist fails the check. `roundtrip=yes` sends a message and receives it, through a temporary queue that only this connection sees and that ends with it; no queue of yours is touched. The account needs the rights to configure, write and read `amq.gen-…`.
- `KAFKA` signs in with `mechanism=` (`plain`, `scram-sha-256` or `scram-sha-512`) and reads the cluster's metadata: `brokers`, `partitions`, `offline` (partitions without a leader) and `under_replicated`. With `topic=` they count that topic, which is never created by asking, and the check fails when it does not exist or a partition has no leader. It asks the broker it was given, and that monitor is about this broker. For a monitor of the whole cluster, name its other brokers in `cluster=host:port,host:port` (up to 16): one after the other is asked until one answers, each with its share of `timeout=`. It fails when none does, and is degraded when one is missing; the result names it, or says how many of those named the cluster has. The account goes to all of them. `roundtrip=yes` writes one short message to `topic=` with every check, waits until the replicas have it, and reads it back from the place the broker names; it fails when too few replicas are in sync, or when the account may not write or read. A broker that was restarted leads no partition for some minutes and can take no message; that is degraded and not a failure, and with `cluster=` another broker takes the message. The topic is one your consumers see: give the check one of its own, with a short retention. `message=` sets the text (up to 1024 bytes); without it each message is different.
- `MONGODB` signs in with SCRAM (`auth-source=` is the database that holds the account, default `admin`). `role=` (`primary`, `secondary`, `arbiter`, `mongos` or `standalone`) holds the member to its part. `field=` is a number of `serverStatus`, such as `connections.current` (role `clusterMonitor`); or `database=`, `collection=` and `filter=` (JSON) count the documents that match; or `command=` runs one command that reads, written as JSON, on `database=` (default `admin`): `ping`, `hello`, `buildInfo`, `hostInfo`, `connectionStatus`, `serverStatus`, `dbStats`, `collStats`, `count`, `top`, `replSetGetStatus` or `balancerStatus`. `json-path=` names a value in the reply, for `json-expect=`, `json-expect-num=` or the limits. Any other command is refused when the file is loaded.
- `MQTT` with `topic=` subscribes and waits for one message until the `timeout=`: the one the broker keeps for the topic, or the next that arrives (`+` stands for one level, `#` for all below). `keyword=` is a text it must contain; `json-path=` with `json-expect=` or `json-expect-num=` a value in it; and a number, the whole message or the one at `json-path=`, is judged by `warn=` and `crit=`. No message in time fails the check, so set `timeout=` longer than the device is silent. `roundtrip=yes` instead sends a message to the topic and waits for that one to come back (`message=` sets its text); it is not kept by the broker.

`field=` picks the number that `warn=` and `crit=` judge; a condition may also name several (`crit="messages > 1000 or consumers = 0"`). With `roundtrip=yes` the time the message took is a number too, `roundtrip` (`crit="roundtrip > 500ms"`), and the one judged unless a queue or `field=` says otherwise. As with SQL, only administrators may add or change a query, a count or a command, or set `roundtrip=`, which writes into the service; a number the account may not read is UNKNOWN, not down. Give the monitor an account of its own that can only read: many servers lock an account after a number of wrong passwords (Oracle after ten, by default).

A login that is refused is therefore not repeated in every round. For `ORACLE`, `MSSQL`, `MYSQL`, `POSTGRES`, `SMTP` and `SFTP` each machine signs in once, keeps reporting the refusal, and tries the same account and password again after `probe.login-retry` (1 hour); each further refusal doubles the wait, up to 24 hours. A corrected password in the monitor is tried at once. When the server's side was corrected instead, use **Check now** on each machine, or wait: it signs in once more before the wait is over, and a refusal counts like any other, so pressing it again and again does not lock the account either. `probe.login-retry=0` signs in with every check. Brokers, Redis and MongoDB do not lock accounts and are asked in every round.

In a cluster every machine that runs the check signs in, and with `roundtrip=yes` every machine sends a message of its own in each round. Leave out `message=` for MQTT there: without it each message is different, and no machine takes another one's for its own. Limit the monitor with `nodes=` when one site is enough.

```
sales  IN MSSQL   db3 user=monitor password=${secret:ms} database=shop query="SELECT count(*) FROM orders WHERE state = 'failed'" crit=>0
backup IN ORACLE  ora1 user=monitor password=${secret:ora} service=ORCLPDB1 query="SELECT (SYSDATE - max(completion_time)) * 24 FROM v$backup_set" crit=>26
jobs   IN AMQP    mq1 user=monitor password=${secret:mq} queue=orders crit="messages > 1000 or consumers = 0"
events IN KAFKA   kafka1:9094 user=monitor password=${secret:kf} mechanism=scram-sha-512 topic=orders field=under_replicated warn=>0
beat   IN KAFKA   kafka1:9094 user=monitor password=${secret:kf} topic=monitoring roundtrip=yes crit=>500ms
cellar IN MQTT    broker1 user=monitor password=${secret:iot} topic=cellar/climate json-path=$.temperature warn=>18 crit=>22 timeout=2m
store  IN MONGODB mongo1 user=monitor password=${secret:mg} role=primary field=connections.current warn=500
```

A `DOCKER` monitor checks a container on the node that probes it, through the Docker socket (`socket=`, default `/var/run/docker.sock`): it must be running and, when it has a health check, healthy. With `health=yes` it must have a health check (none is UNKNOWN) and pass it: while the check is still starting it warns for `start-grace=` (default 30s, at most 1h) from the container's start, and fails after that. With `job=yes` the container is a one-shot task: running is fine for up to `max-runtime=` (default 1h, 1s to 24h) and fails after it; once it has exited it must have exit code 0, not have been killed for memory, and not have run longer than `max-runtime=`. A job container that is gone (removed after it ran) or not started yet is UNKNOWN.

A `PUSH` monitor is not checked: the job it watches calls its push URL (shown on the monitor page; the Uptime Kuma form `/api/push/<token>?status=up|down&msg=…&ping=…` works unchanged), and the monitor fails when no call comes within `period=` plus `grace=`. A call may also say which event it reports, so that a retried or replayed call is not counted twice: `source=` names the sender when several share the URL (1 to 64 letters, digits, `.`, `_`, `:` or `-`); `seq=` is a number that grows with every event of that source, and a call whose number is not above the last one taken is ignored; `id=` is an event ID (up to 128 visible characters), and a call whose ID was already taken is ignored, whatever its status — the last 1024 IDs are kept; `ts=` is when the event happened (Unix seconds or RFC 3339): with `max-age=` on the monitor (1s to 24h) an event older than that is a failure, and an event more than 5 seconds ahead of the server's clock is UNKNOWN. `monitor=` names the monitor the sender means; a push URL of another monitor is then refused. An ignored call is answered `{"ok":true,"ignored":"…"}`. `ping=` is the round trip in milliseconds, from 0 to an hour; any other value is refused with 400. `msg=` keeps its first 200 bytes. Calls with a token that is not known are limited per client network as well as per token (`api.push-rate`), so guessing tokens is refused before each guess is looked up. What a push URL has taken is kept across restarts, and rotating the URL clears it. Refused calls (an unknown or rotated token, or a URL aimed at another monitor) are written to the audit log as `push.reject`, at most one entry a minute with counts, naming the token only by a short hash. `period=` is 1 second to 366 days, `grace=` at most 30 days. In a cluster the address is the same on every machine: a job can use any of them, and the machine that receives a push hands it on to the one that judges the monitor (the master, or the one in `nodes=`). When that one is away the job gets a `502`, so that it can try again. The address is changed on the master.

More services are checked by speaking the first part of their own protocol. A target without a port means the usual port of the service; with `tls=yes` that is 465 for `SMTP`, 443 for `WEBSOCKET`, 8883 for `MQTT` and 5671 for `AMQP`. `SMTP` expects the 220 greeting and an answer to EHLO, and logs in (AUTH PLAIN) when `user=` and `password=` are given; `MQTT` sends CONNECT (with `user=` and `password=` when given) and expects CONNACK accepted, and may go on to a topic (above); `WEBSOCKET` upgrades on `path=` (default `/`); without `user=`, `ORACLE` expects the listener to accept `service=`, `AMQP` expects `connection.start`, `MONGODB` a `hello` answer with `ok: 1`, `KAFKA` an `ApiVersions` answer without error and `MSSQL` a TDS pre-login answer; `SSH` expects the `SSH-2.0` line and does not log in. `SFTP` logs in over SSH with `user=` and either `password=` or `key=` (an unencrypted private key), opens the `sftp` subsystem and expects the server's version reply; set `fingerprint=SHA256:…` (as `ssh-keygen -l` prints it) to pin the host key, which is checked before any credential is sent, and without it the result says the key was not pinned. `MINECRAFT` sends the Server List Ping (no login) and expects a status reply, and reports the players online as `minecraft.players`; its default port is 25565. `tls=yes` wraps the connection in TLS. The default ports are 25, 80, 1883, 5672, 27017, 22, 9092, 1433 and 1521. Over UDP, `SIP` sends OPTIONS and expects a 2xx answer, and `STEAM` asks a Steam or Source-engine game server for its info (A2S_INFO, default port 27015; answers a challenge once; reports `steam.players`); the reply is read up to one datagram only. `RADIUS` sends a Status-Server request signed with `secret=` and expects Access-Accept (a server that does not know the secret stays silent, so the check times out):

```
mail  IN SMTP      mail1 user=monitor password=${secret:smtp}
bus   IN MQTT      broker1 tls=yes
auth  IN RADIUS    10.0.0.5 secret=${secret:radius}
pbx   IN SIP       10.0.0.4
```

A SERVICE monitor asks the service manager of the machine it runs on (systemd, the Windows service control manager or launchd) whether a service is running; it only reads the state. With `manager=pm2` it runs `pm2 jlist` instead and the service is a PM2 process name: every instance with that name must be online. Only administrators may add or change one, as with EXEC. A TAILSCALE monitor runs the local `tailscale ping` (a fixed command line, 1 to 5 pings with `count=`, default 1) against a node name or address, and reports the path and `tailscale.latency_ms`; it needs `tailscale` and a running tailscaled on the node, and is administrators-only too. A MANUAL monitor has no check: it holds the status you write, `status=up` or `status=down`, with `message=` as the reason; change it by editing the line. A COMPOSITE monitor is judged from other monitors: `members=` names them, and it is up while all of them are up, or while `need=` of them are. Members that are paused or in maintenance are not counted, and until enough members have been checked the composite stays unknown. A composite has its own incident and notifications, separate from its members', and members may be composites (not in a loop):

```
nginx IN SERVICE nginx
hold  IN MANUAL  status=down message="database move until 18:00"
site  IN COMPOSITE members=web1,web2,web3 need=2
```

Open the page only to the monitoring host. `select=label=value` narrows a metrics page to one proxy, topic or the like; several labels, separated by commas, must all match (`select=vhost=/,queue=orders` for one RabbitMQ queue, read from `/metrics/detailed` or `/metrics/per-object`). A select that matches series in more than one RabbitMQ virtual host (a queue name alone that two vhosts have) is UNKNOWN, never their sum; so is a select nothing on the page carries, or a field the page does not have: the number is missing, not zero. The profiles are data files (`internal/appprofile/profiles/`). Each says the version of the application it was last run against (shown in the monitor form); `scripts/live/start.sh` starts those applications and `go test -tags live ./internal/probe` runs every profile against them. To add an application, see [value-types](value-types.md) for the types a field may have.
## Alerting

Notifications go through **channels** (where a message is sent). The **alert channels** are an ordered list of them that every alert goes to, set under **Alerting › Channels** (the `default` policy's `chain=` in `monitors.conf`); channels are records in `monitors.conf` with forms under **Alerting**. A monitor can name another list with `policy=`.

```text
ops-im    IN CHANNEL feishu url=${secret:feishu_ops}
oncall    IN CHANNEL aliyun-sms access-key-id=LTAI… access-key-secret=${secret:ali} sign-name=Ops template-code=SMS_123 phones=13800000000
manager   IN CHANNEL email host=smtp.example.com from=alerts@example.com to=boss@example.com
office    IN PERIOD "mon-fri 09:00-18:00; sat 10:00-12:00"
ops-all   IN CHANNEL group members=ops-im,oncall
night-sms IN CHANNEL aliyun-sms … period=!office
default   IN POLICY chain=ops-all,night-sms mode=all
```

### Channel kinds

| Where | Kind | What it needs |
|-------|------|---------------|
| Feishu / Lark, DingTalk, WeCom | `feishu`, `dingtalk`, `wecom` | the group robot's webhook `url=`; `secret=` when the robot signs (Feishu, DingTalk) |
| Telegram | `telegram` | `token=` of the bot and `chat=` |
| Slack, Discord | `slack`, `discord` | the incoming webhook `url=` |
| Microsoft Teams, Mattermost, Google Chat | `webhook preset=teams`, `mattermost`, `googlechat` | the webhook `url=` |
| LINE | `webhook preset=line` | the channel access `token=` of a Messaging API channel and `to=` (a user, group or room id) |
| Matrix | `webhook preset=matrix` | `homeserver=`, `token=`, `room=` |
| E-mail | `email` | an SMTP server or the local `sendmail` (below) |
| E-mail through an API | `gmail-api`, `msgraph-mail`, `webhook preset=sendgrid`, `resend`, `brevo` | for Gmail and Microsoft 365, which no longer take a password over SMTP: the app's credentials (below); for the others an `api-key=` |
| SMS and calls | `aliyun-sms`, `aliyun-voice`, `tencent-sms`, `tencent-voice`, `twilio-sms`, `twilio-voice`, `webhook preset=clicksend` | the provider's keys, and for Aliyun and Tencent Cloud an approved template |
| PagerDuty, Datadog | `webhook preset=pagerduty`, `datadog` | `routing-key=`, `api-key=` (Datadog: also `site=`) |
| Jira Service Management | `webhook preset=jsm` | `api-key=` |
| ntfy, Gotify, Bark, Pushover, ServerChan, PushPlus | `webhook preset=ntfy`, `gotify`, `bark`, `pushover`, `serverchan`, `pushplus` | the server and topic, or the token or key of the app |
| Apprise | `webhook preset=apprise` | `server=` of an Apprise API and the `key=` of a configuration saved there (`tag=` picks some of its services) |
| Team chat | `webhook preset=rocketchat`, `zohocliq`, `pumble`, `stackfield`, `webex`, `zulip`, `nextcloudtalk`, `clickup`, `signal`, `threema` | the incoming webhook `url=`, or the bot token and the room, stream or channel |
| China, Japan, Korea | `webhook preset=kook`, `onebot`, `milky` (QQ), `wxpusher`, `wpush`, `spug`, `yzj`, `flashduty`, `chatwork`, `kakaowork`, `dooray`, `jandi`, `onechat` | the bot token or webhook `url=`, and the room or group |
| Russia, Iran | `webhook preset=vkteams`, `vk`, `max`, `bitrix24`, `bale` | the bot token and `chat=` |
| Incident and on-call | `webhook preset=alerta`, `alertnow`, `goalert`, `grafanaoncall`, `pagertree`, `signl4`, `splunk`, `squadcast`, `heii` (HeyOnCall), `ilert`, `incidentio`, `newrelic`, `halopsa`, `flowtriq`, `gitlab` | the integration `url=` or key. Recoveries resolve the alert they opened, keyed by the incident |
| Issues | `webhook preset=github`, `gitea` | `token=`, `repo=owner/name`; each alert opens an issue |
| Automation | `webhook preset=zapier`, `n8n`, `ifttt` | the catch-hook `url=`, or the IFTTT `key=` and `event=` |
| WhatsApp | `webhook preset=whatsapp` (Meta Cloud API), `zapi`, `zenvia`, `waha`, `evolution`, `openwa`, `whapi`, `callmebot`, `onesender`, `360messenger` | the token, the instance or phone number id, and `to=` |
| SMS | `webhook preset=infobip`, `plivo`, `telnyx`, `vonage`, `sevenio`, `46elks`, `octopush`, `freemobile`, `smsc`, `smseagle`, `smsgateway`, `unifonic`, `taqnyat`, `ooredoo`, `zenvia`, `serwersms`, `smspartner`, `promosms`, `smsmanager`, `smsplanet`, `cellsynt`, `gtx`, `bearsms`, `egosms` | the provider's keys, `from=` and `to=` (several numbers separated by commas) |
| E-mail APIs | `webhook preset=sendgrid`, `brevo`, `resend`, `turbosmtp` | `api-key=`, `from=`, `to=` |
| Other push apps | `webhook preset=homeassistant`, `gorush`, `techulus`, `pushy`, `notifery`, `notifyapp`, `signalgrid` | the server or the app's key |
| Anything else | `webhook` | `url=`; the message as JSON, or your own `body=` |
| Your own SMS or voice gateway | `custom-sms`, `custom-voice` | `url=` and `phones=`; one request per number, `{{.Phone}}` and `{{.Title}}` in the address, `header.Name=value` and `body=` (default `{"phone":"{{.Phone}}","message":"{{.Title}}"}`), `success-match=` |

**Alerts & notifications › Channels** has a form for each: the required fields first, with an example of their format, and a link to the documentation of the service.

**Several recipients.** `to=` takes a list separated by commas. A service that accepts one recipient per request gets one request each, up to 50 per channel; the delivery succeeds when one of them received it, and the notification record names those that did not. A `callmebot` key belongs to a single number, so that channel takes one.

**Testing.** **Test** sends a message through the channel. A delivery counts as successful only when the answer of the service says so: many services answer HTTP 200 to a refused message. When it fails, the console states the cause and what to do, with the words of the service below. The API returns it as `cause`:

| `cause` | Meaning |
|---------|---------|
| `credentials`, `gone`, `security` | the key was refused; the webhook or robot does not exist; the robot's own rules (signature, keyword, allowed addresses) |
| `recipient`, `refused`, `quota` | an unknown recipient; the message or a setting is not accepted; the balance or allowance is used up |
| `rate`, `service`, `timeout` | too many messages; the service is failing; no answer in time |
| `connect`, `name`, `certificate`, `proxy`, `redirect` | no connection; the host name does not resolve; the certificate is not accepted; the proxy did not take the request; the address redirects elsewhere |
| `reply`, `retired` | the answer does not confirm the message; the service is no longer supported |

Five services report success for a key or address that does not exist, so a test cannot detect a wrong one; confirm that the message arrived: ntfy, PagerDuty, Datadog, AlertNow and Zapier.

**Services that have ended.** Opsgenie (Atlassian shuts it down on 5 April 2027; use `jsm`) and LunaSea (its notification service closed on 30 April 2025) are no longer supported, nor are MessageBird, Pushbullet and Keep, whose services are being wound down or no longer answer, and PushDeer, which its author no longer maintains (use `serverchan`). A file that still names one loads with the warning `retired_channel`; that channel sends nothing, every other channel and monitor keeps working.

### What is sent, and changing it

Every message has a title and a body in the language set under **Settings**. A channel can replace the text of problems and recoveries with `template=` (the **Message template** field). The first line of the result is the title:

```text
ops-im IN CHANNEL feishu url=${secret:feishu_ops} at=all template="{{.Icon}} {{.KindText}}: {{.Name}} {{.StatusText}}\n{{.ReasonText}} — {{.Detail}}\nfor {{.DurationText}} · {{.DetailURL}}"
```

| Name | What it is |
|------|------------|
| `{{.Name}}`, `{{.Monitor}}` | the monitor's title and its name in the file |
| `{{.Kind}}`, `{{.KindText}}` | `PROBLEM`, `REPEAT`, `REOPEN`, `ESCALATE`, `RECOVERY`; and in words |
| `{{.Status}}`, `{{.StatusText}}` | `critical`, `degraded`, `ok`…; and in words |
| `{{.Reason}}`, `{{.ReasonText}}`, `{{.Detail}}` | why it fails: the code, in words, and what the check saw |
| `{{.Type}}`, `{{.Target}}`, `{{.Depth}}` | the check |
| `{{.Started}}`, `{{.DurationText}}`, `{{seconds .Duration}}`, `{{rfc3339 .Time}}` | since when and for how long |
| `{{.Count}}`, `{{.Max}}` | this is notification number … of … |
| `{{.DetailURL}}` | link to the console (set its address under **Settings**) |
| `{{.ObservationsText}}` | every site's state for this monitor in a cluster, e.g. `chiba ✓, osa ✗, unagikuma ✓` (empty on a single machine); an alert carries this line even when the template never names it |
| `{{.GroupText}}` | the services a message about a whole machine stands for, one a line under their cause (empty in a message about one service); `{{.Monitor}}` and `{{.Name}}` then name the machine and what happened to it |
| `{{.Tags}}`, `{{.Priority}}`, `{{.Class}}`, `{{.IncidentID}}`, `{{.Instance}}`, `{{.Site}}`, `{{.DeliveryID}}`, `{{.Icon}}` | the rest |
| `{{.Title}}`, `{{.Body}}`, `{{.Text}}` | the built-in text, to add a line to it instead of replacing it |
| `{{.owner}}`, `{{index . "my-key"}}` | the channel's own options |

Functions: `upper`, `lower`, `trunc 20 .Name` (at most 20 characters, the last one `…` when more were cut), `first 20 .Name` (the first 20 and nothing else), `join ", " .Tags`, `split "," .X`, `json .Tags`, `b64`, `urlquery`, `pathescape`, `seconds`, `rfc3339`. They work on the value and keep its escaping, so a shortened text is valid in a JSON body and in a form.

- Summaries, reports and system notices keep their own text. **Test** shows the template filled with an example.
- A template that does not parse, or uses a name that does not exist, is refused when the channel is saved in the console. In a file it is a warning (`template_problem`): the built-in text is sent, and a name that does not exist is empty.
- `at=` on a `dingtalk`, `wecom` or `feishu` channel mentions people on problems: `at=all`, or phone numbers separated by commas (Feishu: user ids). Recoveries and reports mention nobody.
- A `webhook` channel sends all of the above as JSON; `body=` replaces it with your own template (`content-type=json|form|text`, `header.Name=value` for headers), and the `url=` may hold names too, which is all a `method=GET` hook can carry. In a cluster the sites' states ride along even when `body=` never names them: a JSON object gains `observations` and `observations_text` fields, a form an `observations_text` field, a text body the line at the end. In a recovery (`observations.recovery` is true) a site that last looked before the service was back is marked `before`, with `before_ms` for how long before: its `down` is what it saw then, not what holds now. For a failure the mark says the same of a site that still calls it up. The services of a message about a whole machine ride along the same way, as `group` and `group_text`. In a `form` body the values are URL-escaped for you, exactly as JSON bodies escape their values, so a name holding `&` or `=` stays one field's value; `{{raw .X}}` sends a value unescaped, and `{{urlquery .X}}` needs no second escaping. For a hook into Slack, `{{slack .X}}` escapes `&`, `<` and `>`, so `<!channel>` or a disguised `<url|label>` in a monitor name or in what a monitored service answered stays plain text.
- SMS providers in China only send approved templates: `params="{{.Name}}|{{.StatusText}}|{{.ReasonText}}"` fills the template's variables in order.

### Limits, retries and falling back

- **Length.** Each service takes messages up to a size (WeCom 2048 bytes, Telegram 4096 characters, Discord 2000, Pushover 1024, …). A longer message, usually the daily report, is cut at a line and says how many lines are left out; an alert about many services lists fewer of them and keeps what follows the list: since when, what the other sites see, and the link. A service that names no size in its documentation gets at most 4000 characters, with a title of 250.
- **Rate.** A channel sends at most `notify.channel-rate` (20 a minute; `rate=6/m` on a channel changes it), and never more than its service takes from one robot in a minute (`notify.service-limits`: DingTalk, WeCom and Telegram 20, Discord 30, Slack 60, Feishu 100). What cannot go yet waits, and a long queue becomes one summary.
- **Retries.** A failed delivery is tried again twice (`notify.channel-retries`, `retries=` on a channel, `retries=0` for none), after 2 and 5 seconds. A failure that will repeat (a wrong token, a refused message) is not tried again. A service that asks to wait (HTTP 429 with `Retry-After`, or its own "too fast" answer) is asked again after that long; if it asks for more than `notify.retry-after-max` (30s) the next channel of the policy takes the alert.
- **When every channel fails.** The alert does not count towards `notify.max` and is sent again after `notify.failed-retry` (2 minutes, then 4, 8, … up to the repeat interval) until someone gets it or the problem is over. The system channels and the administrators are told once that the alert channels failed.
- **Daily report.** SMS and voice channels take it only with `report=yes`; every other channel takes it unless `report=no`.

- **E-mail.** An `email` channel sends either to an SMTP server (`host=`, `port=`, `tls=starttls|tls|none`, `username=`, `password=`, `from=`) or, with `via=sendmail`, through this machine's own mail system, the way Nagios and cron do:

  ```text
  ops-mail  IN CHANNEL email via=sendmail to=ops@example.com,dba@example.com
  ```

  Nothing else is needed: whatever mail system the machine runs (postfix, sendmail, exim, OpenSMTPD, msmtp, ssmtp, nullmailer, dma) installs a `sendmail` command, and that is used, with its own relay, queue and retries. It is looked for in `/usr/sbin`, `/usr/lib`, `/usr/bin`, `/usr/local/sbin` and `/usr/local/bin`; `program=` names another place (only a mail system's own command, such as `/usr/bin/msmtp`, is accepted). Without `from=` the mail system chooses the sender, as it does for Nagios. The message counts as sent once the mail system has accepted it; whether it then reaches the mailbox depends on that mail system, so try **Test** once after setting it up. Not available on Windows.

- **Proxy and certificates of a channel.** A channel that sends over HTTP takes `proxy=` (`http://proxy:3128`, `socks5://…`, or `env` to follow `HTTPS_PROXY`; a user and password in it are kept as a secret), `ca-file=` (a PEM file with the CA that signed the service's certificate, added to the system's) and `insecure=yes` (no certificate check; use `ca-file=` where you can). E-mail over SMTP does not go through a proxy.

- **Channel checks.** Once a day (`notify.verify-interval`, `0` turns it off) every channel that can be asked is checked without sending a message: Gmail and Microsoft 365 get an access token, Telegram's bot, Discord's webhook and Twilio's account are looked up, and an SMTP server is signed in to. A channel that stops working is a system notice with the reason, and another when it works again; one that stays broken is told again after a week. Other channels cannot be checked without sending and are left out.

- **E-mail through an API.** `gmail-api` and `msgraph-mail` send mail through the provider's API, for accounts where SMTP with a password is no longer allowed.

  ```text
  gmail  IN CHANNEL gmail-api client-id=123.apps.googleusercontent.com client-secret=${secret:gcs} refresh-token=${secret:grt} from=alerts@example.com to=ops@example.com
  office IN CHANNEL msgraph-mail tenant=contoso.onmicrosoft.com client-id=0a1b… client-secret=${secret:ms} from=alerts@contoso.com to=ops@example.com
  ```

  *Gmail:* in Google Cloud, enable the Gmail API and create an OAuth client (type "Desktop app"); sign in once as the sending account with the scope `https://www.googleapis.com/auth/gmail.send` (for example in the OAuth Playground with your own client) and keep the refresh token it returns. `from=` is that account or one of its send-as addresses. Google ends the refresh tokens of an app still in "Testing" after 7 days: set the app to "In production" (an unverified app works for your own account; Google shows a warning page at sign-in). A revoked or expired token shows as `invalid_grant`.

  *Microsoft 365:* in Microsoft Entra, register an app, add a client secret, give it the application permission `Mail.Send` and grant admin consent. `tenant=` is the directory (tenant) ID and `from=` a mailbox of that tenant; an application access policy can limit the app to that one mailbox.
- **How often.** `notify.repeat`, `notify.max` and the other `notify.*` tunables (**Advanced › Tunables**) set how often a problem is repeated and how many notices it sends. A service that goes down, comes back and goes down again within `notify.reopen-window` (30 minutes) stays in the same incident, and once its notices are used up the flapping is summed up in one message when it has been fine for the whole window. If the last message said it had recovered and it then fails and stays down for 5 minutes, that is told once, also past the limit and after an acknowledgement; a silence holds it until it ends.
- **Time periods.** `PERIOD` records are weekly rules (`mon-fri 09:00-18:00`, ranges past midnight such as `22:00-07:00`, `24:00` for end of day). `period=office` on a channel uses it only inside the period, `period=!office` only outside it. A skipped channel is not a failure: the next one in a fallback chain is tried.
- **Contact groups.** A `group` channel notifies all its `members=` at once; it succeeds if any member does. Members keep their own time periods.
- **One machine is one message.** When a machine with 20 services goes away you get one message that lists all 20, and one when they are back. Nothing has to be set up for it:
  - Monitors belong to one machine when they name the same `device=`; when they do not, by the address they reach, so that `www.example.com`, `api.example.com` and `203.0.113.7` are one machine if they lead to the same address. Two machines behind one address (port forwarding) are told apart by `device=`. Containers and services of this server itself are one machine.
  - As soon as one service fails, the others of its machine are checked at once instead of at their next interval. The message goes out when each of them has either failed or answered, after `notify.group-wait` (30 seconds) at the latest; one that is still being confirmed then is named as such, and is not told again. A service that fails alone is told without delay.
  - A service that was told alone, and whose machine then loses others, joins their message; it is counted in the list and is not a problem of its own any more.
  - Machines that fail in the same moment: the first is told at once, those that follow within `notify.group-wait` are one message, listed machine by machine.
  - A machine that comes back starts its services one after the other. The recovery is sent when the last one is back. When some stay down, one message says which are back and which are not, after a minute and then at most every `notify.group-interval` (5 minutes); the problem stays open.
  - Reminders and escalations of the services told together are one message as well. For PagerDuty, Jira Service Management and other services that open and close incidents, a group is one incident from the first message to the last.
  - Each policy tells its own services: a machine whose services belong to two teams is one message for each team. In a cluster every site sends its own, as for every other alert, and names how many of the services each site sees failing.
  - **Problems** and the overview show a machine the same way: one entry with all its services, which you acknowledge or silence as one, or open to handle a single service. The daily reminder and the daily status report have one line for it.
  - Acknowledging, silencing and maintenance still work on each service, and each has its own history. `parent=` remains useful for what an address does not show, such as the machines behind a switch.
  - Webhooks receive the list as `group` (`hosts[].name`, `total`, `down[]`, `pending[]`, `back[]`); a template can place it with `{{.GroupText}}`, and one that does not still carries it. `notify.group-wait=0` sends a message for each service.
- **Summaries say what kind of problem it is.** When many notices queue up at once (`notify.coalesce-queue`, `notify.coalesce-wait`) they are replaced by a summary, and the summary tells services from the network:
  - services that fail on their own come first, as "please act now", for their owners;
  - `notify.group-min` (3) or more monitors failing to resolve their names together are reported as a DNS fault — "please contact the network team". Targets that do not answer are not blamed on their address block: a block says nothing certain about which switch or link failed. A refused connection is the service's: the host answers, but nothing listens on the port.

- **When this host loses its network** it cannot notify anyone, so nothing is sent while it lasts and nothing queued meanwhile is sent afterwards. Failures that began just before the outage was recognised (`localnet.backdate`) and that nobody was told about are taken back. When the network is back every monitor is re-checked, and one message says how long the host was blind and what is still failing; outages shorter than `localnet.notify-after` (5 minutes) are only recorded. A recovery is sent only for problems someone actually received. To be told *while* the host is offline, use an external heartbeat (`--heartbeat-url`) or a second node.

  How the host recognises its own outage: its gateway stops answering; or internet targets in at least `localnet.min-domains` (3) different networks (an IPv4 /24, an IPv6 /48 or a registered domain) fail together while none of them answers; or every WAN anchor fails (**Run mode › Edit** on this machine, **Anchors** `wan:IP,IP`). Before an internet failure becomes an alert, the host also asks a few **reference points** on the internet (`localnet.references`: 223.5.5.5, 1.1.1.1 and 8.8.8.8, on TCP 443). If any of them answers, its own network works and the target is alerted as usual, even when all your targets fail at once; if none answers, they count towards the three networks, so a machine watching only one or two sites still recognises its own outage and sends the summary afterwards. Where your network blocks these addresses, set ones it can reach under **Advanced › Tunables**.
- **SMS and voice calls.** `aliyun-sms`, `aliyun-voice`, `tencent-sms`, `tencent-voice`, `twilio-sms` and `twilio-voice` channels. Template parameters default to the monitor name and the status; `params="{{.Monitor}}|{{.StatusText}}"` changes them. Keys are stored as secrets when saved from the UI.
- **Event handlers.** `handler="restart-web $SERVICESTATE$ $SERVICESTATETYPE$"` on a monitor runs a script from the check-scripts directory on each state change, Nagios style, with `UNAGIKUMA_MONITOR`, `UNAGIKUMA_STATE`, `UNAGIKUMA_STATE_TYPE`, `UNAGIKUMA_ATTEMPT`, `UNAGIKUMA_ADDRESS` and `UNAGIKUMA_REASON` in its environment. It runs on the master, one at a time per monitor, for at most `engine.handler-timeout`; the result is in the event log. Only administrators may set it.
- **Contacts.** **Alerts & notifications › Contacts** lists everyone who may receive alerts, with their e-mail addresses, phone numbers and status: **active**, **on leave**, **transferred** or **left**. E-mail, SMS and voice channels send only to active people in it (chat and webhook channels are not checked):
  - an address of someone on leave, transferred or gone is not sent to; leaving also stops their linked login and API tokens;
  - an address refused as nonexistent (unknown mailbox, invalid number) `contacts.bounce-threshold` times (3) is no longer sent to;
  - an address that is not in the directory is not sent to.

  One left-out recipient never stops a message to the others. Each one is logged when the channel sends, and the channel and the **Alerting** menu get a red dot saying why. With **Tell the administrators** (`contacts.notify-admins`) on, the system channels also get a message, once a day per channel.

  On the first start of 2.6, the addresses your channels already use are added to the directory as active, so nothing stops after the upgrade.

  Write `to=@li` or `phones=@li,@oncall` to use a person's addresses instead of typing them. Saving a channel with new addresses offers to add them to the directory, and so does an import that brings new ones; **Import them** adds every address your channels already use. `unagikuma check` reports the same problems when it can read the data directory.

  Every contact can be reached: they need at least one valid e-mail address or phone number, and **Notify via** names the e-mail, SMS or voice channels through which the system reaches them directly, each matching an address they have. Contacts added from a channel are reached through it. A contact with no way chosen, or whose channel is gone or lacks their kind of address, has a red dot in the list.
- **Every alert says what kind of failure it is.** A problem notice carries one line: a service failing on its own ("the service itself"), several monitors of one IP segment failing together ("probably that segment, its switch or uplink"), a single network-level failure that cannot be told apart yet ("uncertain"), or this host's own network. Webhooks get the same as `"class"`: `business`, `network`, `uncertain`, `channel_down` or `system`.
- **No flood of messages.** Nobody is sent more than `notify.backstop-max` (20) alerts in `notify.backstop-window` (1 minute). A person is someone in the contact directory — their phone and e-mail are one person — or an address the directory does not know; a chat room or webhook is one recipient for everyone in it. An alert goes to everyone it is for at once: when anyone it goes to has had their share, the whole alert is held, and the held alerts go out together as one summary through the same channels a minute after the first of them, listing every one with its target, ordered by address, so nothing is left out and a run of neighbouring addresses shows a switch or a link. Problems, reminders, escalations and recoveries all count, each alert once per person however many channels carry it. Messages about the system itself always go out. `notify.backstop-max=0` turns this off.
- **Why was I (not) notified?** The monitor drawer's **Notifications** section says it in words: maintenance, a parent is down, this host's own outage, only some nodes failing, still SOFT, acknowledged, silenced, muted, or the notification limit.
- **What happened to an alert that was not sent?** The overview's **Alerts not sent** card lists them by reason (notification limit reached, held during a local outage, grouped into a summary). **Time machine** on a row opens **Events** at that moment for that monitor, an hour either side, with the closest event marked; step an hour earlier or later, or go back to now. The search box on **Events** finds monitor names and event text as you type.

### Incident reports

Every decision about an alert is recorded: queued, sent or failed (and on which channel), held during a local outage and released, merged into a summary, dropped, suppressed by maintenance, acknowledged. From that record each incident gets a report, a postmortem you can hand on:

- **What led up to it** — configuration changes and system events of the day before;
- **Detection** — the first failing check, how it was confirmed, and the evidence;
- **Notification** — who was told, when, on which channel, what was held or merged and why, how long until someone was told and until it was acknowledged;
- **Recovery** — when it was fine again and how long it lasted;
- whether this host was watching all along (gaps in the checks, restarts, local outages), so a quiet stretch is not mistaken for an all-clear.

Open it from the incident's **Report** link on the Problems page and download it as Markdown, HTML or JSON, or write it from the command line:

```text
unagikuma report incident 42 --format md|html|json [--lang zh] [-o report.md]
```

`GET /api/v1/incidents/ID/report?format=md|json|html` serves the same to anyone who may read it. The report uses only what was recorded; history pruned after its retention is gone from it too.

### Announced changes

**Notices & status › Changes** announces planned work — a switch upgrade, a database migration — to the people it concerns:

- The announcement goes out at once through a policy (or straight to chosen channels), with reminders before the start (`changes.reminders`, `24h,1h`; only those that come after the announcement), a notice when it starts and one if it runs past its end without being closed.
- The monitors matched by its filter (`group:core`, `tag:site:bj`, …) are in maintenance during the window: failures are not notified and not counted against uptime. No `MAINT` record is needed.
- It can put a maintenance notice on a status page, which is closed with the outcome.
- It ends with a receipt: **Done** or **Rolled back** with a note, or **Cancelled** before it starts. Moving the window tells everyone the new time and starts the reminders again.
- The history can be searched and exported as CSV. The notices are templates you can change; the built-in ones are in English and Chinese.

### How things are counted

- **Unhandled problems** are open incidents of any kind — including regional and low-priority ones — that nobody has acknowledged or silenced. The sidebar, the overview, the problems page and `/metrics` (`unagikuma_unhandled_problems`) all use this one definition. A monitor that cannot be judged (UNKNOWN) has no incident; it is counted under its status.
- **Uptime** is up time ÷ (up + down time). DEGRADED (slow) counts as up, and its share is reported separately. Maintenance windows and gaps without checks count as neither. Time spent confirming a failure (SOFT) is held back: it counts as down if the failure is confirmed and as up if the check recovers first, so a monitor that fails from the start shows 0%.
- **Coverage.** A window's uptime is shown only once the monitor was watched for at least `uptime.min-coverage` (10%) of it; until then the UI shows “—” and how much was watched, so a monitor added an hour ago does not claim a 30-day figure.
- **Changing a check** that is failing — a timeout, an expected keyword, even the target — keeps its open incident and checks again right away. If it still fails, nobody is paged a second time; if it passes, the usual recovery is sent. A check with no open problem starts over as PENDING.
- **Acknowledgements** are kept as a history: acknowledging again adds an entry with its note instead of replacing the first one, and the time of the first acknowledgement is kept.

## Status pages

```text
public IN STATUSPAGE "Example Inc. status" select="group:public" subscribe=mailer domain=status.example.com
```

- A page shows the selected monitors with their uptime over `windows=` (24h, 7d, 30d, 90d), at `/status/NAME`. Targets and reasons are never shown. With no `STATUSPAGE` record there is still a public page at `/status` that shows the announcement board and no monitor, titled with the product name (or your registered name), never the machine's host name (every monitor is on the on-duty wall screen, which needs a sign-in); the first record you define takes its place and says which monitors it shows, and `/status` then redirects to the first record's page, so links to it keep working.
- **Announcements** are written under **Announcements**: a title, a message and a severity, `info`, `minor`, `major` or `maintenance` (the API refuses any other; the console calls them Notice, Minor issue, Major outage and Maintenance); open ones are shown on top, resolved ones under *Past notices* for `statuspage.resolved-shown` (7 days). Maintenance windows of the page's monitors within the next week are listed too.
- **Subscriptions.** With `subscribe=CHANNEL` (an e-mail channel) visitors can subscribe by e-mail. They confirm with a link first, and every message has an unsubscribe link. When you publish or update an announcement, tick *E-mail subscribers*. Requests are limited per address (`statuspage.subscribe-rate`) and unconfirmed subscriptions are capped (`statuspage.max-pending`). Every page also has an Atom feed at `/status/NAME/feed.atom`.
- **Own host name.** With `domain=status.example.com`, requests for that name get the page at `/` (and `/feed.atom`); the console and its API are not reachable under it. Point the name at the server and put a TLS proxy in front, or give the server a certificate for it.
- Badges: `/badge/MONITOR/status.svg`, `uptime.svg` and `latency.svg` for monitors on a public page.

## Two machines and clusters

A single machine is a complete setup. Add a second machine, or more, when monitoring has to keep working while one machine or one site's network is down, or to see your targets from several places.

**Every machine is a complete server that checks and alerts on its own.** The machines of a cluster share one configuration and show each other what they see, but they never vote on whether a target is down and never hold back each other's alerts. When two machines see a problem, you get two messages. This is deliberate: a problem is never missed because another machine was expected to report it.

### Joining a machine

1. Install Unagikuma on the second machine and run it as usual, with its own data directory and admin account.
2. On the first machine, the **master**, open **Run mode › Join code** and generate a code. It works once, for `cluster.join-code-ttl` (1 hour).
3. On the second machine, open **Run mode › Join cluster** and paste the code. Its own monitors are deleted, or, if you choose, imported to the master paused, in a section named after it, to review and resume there.

The joining machine connects out to the master's port (8077 by default) over TLS, so it can sit behind NAT. If something has to sit in between, use a TCP proxy, not an HTTP one.

### What every machine does

- **Checks** every monitor of the shared configuration, except monitors limited to other sites (below), with its own schedule, history and incidents.
- **Alerts** through the shared channels, on its own. It writes in the language set on the master, unless another is chosen on the machine itself (**Settings**). Every message names the site that sent it by its node name, the master's too (`[b]` in the title, `site` in webhook payloads) and lists the latest result of every site, for example `Observations: chiba ✓, osa ✗, unagikuma ✓`; a site with no recent word is marked `⊘`. These results are context only: they never hold back or trigger an alert.
- **Asks the other sites at once.** When a monitor that other sites check too fails here for the first time, before the failure is confirmed, those sites are asked to check it right away. By the time the failure is confirmed here (after its retries) their answers have usually arrived, so the alert's site line says for each of them whether it was "checked after the failure" or gives its last word and how long before the failure that was. Nothing waits for them: a site that cannot be reached, or answers late, just shows its last word. Only sites that prove their identity are heard, only monitors a site checks itself and defines the same way are checked, each monitor asks at most once in five minutes, and many failures at once go to each site as one request.
- **Judges its own network.** Each machine recognises its own outage and holds its own alerts while it lasts, as described under [Alerting](#alerting). A machine whose network is down cannot send anything, which is what the other machines are for.
- **Keeps its own acknowledgements and silences.** Acknowledging or silencing an alert affects the incident of the site that sent it, also when done on a node. Maintenance windows in the shared configuration apply at every site.
- **Pauses and resumes on this site only.** Pausing or resuming a monitor stops or starts checks and alerts on the machine where you do it; other sites keep their own pause state. It works while the master is unreachable, and does not change the shared configuration. (`disabled=yes` in the configuration file remains a shared setting.)
- **Sends its records to the master** every minute while connected, and everything it recorded on its own as soon as the link is back, tagged with the site that wrote it. The master's history and incident list show every site; each site keeps its own audit chain.
- **Shows all sites side by side:** the monitor list has a line under each monitor with what every site sees. The switch **Observations by site** above the list turns that line off for a list of one row each; where the sites do not agree it stays.

What that looks like with two machines, the master `unagikuma` and `b`:

| What happens | Messages |
|---|---|
| The shop is down for everyone | two: one from each machine, each listing both results |
| The shop is unreachable from b's office only | one, from b |
| The master is down | b says once that its peer is unreachable, and goes on checking and alerting alone |
| The master comes back | the master says how long it was down; b says it is back online |

### When the master is down

The other machines keep checking and alerting with the last copy of the configuration they received. While the master is down the configuration cannot be changed: every other machine refuses edits with "configuration is read-only on this site". Edit again once the master is back, or move the master role to another machine (below).

### Monitors for some sites only

By default every machine checks every monitor. Targets that only exist at one site go in a section:

```text
bj  IN NODE "Beijing office" region=north
$SCOPE region:north                    ; checked by north sites only
bj-core IN PING 10.10.0.1
$SCOPE *                               ; back to every site
```

Only the sites named check these monitors. `nodes=bj,sh` (or `nodes=region:north`) on a single monitor does the same and wins over the section.

A monitor limited to some sites is checked only there: when such a site is down, nobody else takes it over. The cluster reports the site as offline, but the monitor itself is not checked until the site is back. Leave the sites out (the default) for targets that must be watched while any machine is up, or name at least two sites.


### Site-local configuration

Under **Nodes › Site-local configuration** (`<data>/local.monitors.conf`, same format as `monitors.conf`; the `$FILE` line is added when you save, and a short form such as `ping 8.8.8.8` is answered with the full line to write). On a single machine the section is hidden until the file holds something. Each machine can have monitors and channels of its own — a router in that office, say. They are checked and alerted on there in every role, never sent to other machines, and never overwritten by the master's copy, a join or a promotion. A name the shared configuration already uses keeps the shared definition. The seeded `lan-gateway` and `internet-gateway` monitors live here too: each machine seeds its own, for its own gateway, and they are never synced to other nodes.

### Node status

**Run mode** shows every machine. Each one checks the others every `cluster.peer-interval` (10 seconds) and reports what it reaches, its own health and how its last notifications went out. A machine is reported **down** only when more than half of the cluster cannot reach it, and only by a machine that itself reaches more than half; a machine in the minority says it cannot judge. With two machines neither side can confirm the other is down, so each only reports its peer as unreachable. With three, one lost machine is confirmed by the two others. This status is about the machines only; it does not change how targets are judged.

`unagikuma node list` lists the machines and `unagikuma node revoke NAME` disconnects one within one ping interval. Machines are added with a join code only; `node add` and `node token`, which served the old agents, now say so and stop.

### Machines of different releases

While a cluster is being upgraded, the shared configuration may hold a check, an option or a channel that one of the machines does not know yet. That machine sets aside what it cannot read and runs everything else. The monitor stays in its list as "unknown", with the option it does not know and the advice to upgrade; it is never run without the option, which would be a different check. A channel it cannot read counts as failed, so the next one of the policy is tried.

The master names the machine and what it is missing in **Run mode**, and opens a system incident, **Node … cannot read all of the configuration**, when this lasts longer than `cluster.node-timeout`. The same holds for a variable (`${env:NAME}`) that only one of the machines is allowed to read. If a machine cannot use the new configuration at all, it keeps running the one before, also after a restart, and says why. When such a machine takes over as master, the records it cannot read stay in `monitors.conf` as comments, above a paused stand-in of the same name; put them back after the upgrade.

The configuration serial shown for a machine is the one it runs, not the one it was told about.

### Moving the master role

There is no election: which machine is the master is your decision, and moving it is one click.

1. Give the machine that should be able to take over a **standby address** under **Nodes › Edit** (`bj IN NODE standby=https://10.0.0.2:8077`). It then keeps a copy of the master's state — databases, `monitors.conf`, the secret key and the cluster CA — refreshed every `cluster.standby-sync` (5 minutes) and after each configuration change. Every machine learns the standby's address.
2. **Planned** (maintenance, new hardware): **Nodes › Make master** on the standby. It takes the current state and restarts as master; the other machines move over by themselves. The people and their contacts, the node tokens, the secrets, the push addresses, the subscribers and announcements of the status pages, and the CA come along, so nothing has to be joined again. Sign-in accounts do not (below).
3. **Master lost**: on the standby, **Run mode › Take over as master** (or stop it and run `unagikuma promote`). While the master still answers, taking over is refused, since it would make two masters: move the role with a handover from the master instead. Only for a master that runs but is broken can the take-over be forced. A member cut off from the master by the network cannot tell that it still runs, so treat the administrator accounts of members like the master's own. The other machines move to it once the old master is unreachable. The standby that takes over carries the master's licence with it, so a cluster registered on its master alone keeps its nodes and monitors. A master that finds a node of its cluster answering but refusing its proof (another cluster key) does not step down for it, since it cannot tell what that node is, but opens a system incident, "A node of this cluster cannot be verified", until the node is verified again.

**Sign-in accounts belong to one machine.** They are not copied between the machines of a cluster, and neither are API tokens: each machine keeps the accounts and tokens made on it. After a takeover the standby has the accounts it had before, not the master's. So before you rely on a standby, create on it the administrator and operator accounts you will need (**Settings › Users**); the account made when it was installed is there already. If after a takeover nobody can sign in, run `unagikuma reset-password --data DIR admin` on the standby (and `reset-2fa` for a lost phone). The one thing the copy does is for people marked as having left in the contact directory: their sign-in on the standby is disabled after each copy.

When a standby cannot take over, because its copy is damaged or there is no room to unpack it, it changes nothing, goes on as the member it was, and tells the administrators why.

A standby whose copy of the master's state is older than `cluster.standby-stale` (15 minutes) opens a system incident, **Standby … has an old copy of the master's state**, so a copy that stopped refreshing is found now and not when the master is lost. It ends when the copy is fresh again. A standby that is away is reported as offline instead, and a node that is not a standby is not judged by this.

Every handover raises a **term**. Machines follow the highest term they have seen. A replaced master that comes back is told so by the new one (with a notice signed by the cluster CA) or by the first machine that reaches it; it then rejoins as an ordinary member under its own site name and keeps checking, and only the new master accepts configuration changes. Taking over after a loss is always done by a person: without a quorum, an automatic takeover would split the cluster whenever the network splits.

## Users

**Settings › Users** manages the accounts of this machine; in a cluster each machine has its own (see [Moving the master role](#moving-the-master-role)). There are three roles:

- **Administrator**: everything — all monitors, users, contacts, channels, regions and nodes.
- **Operator**: adds, changes, pauses, resumes and deletes monitors, acknowledges and silences problems, and sets maintenance windows.
- **Viewer**: reads.

An operator can also be limited to some `$SCOPE` sections (`region:north`, `bj`): they then change only what is written in those sections.

### Sign-in limits

Sign-ins are limited in layers, per source and per account — never by a global "all logins" limit, which a flood from many addresses could fill and then lock everyone out. Requests are metered by the `api.login-rate` tunable (5 per minute by default) for each source net (an IPv4 address, or an IPv6 /64). Failed sign-ins count separately: five failures from one source net, or five against one account, within a minute lock that key out for a minute. The lock is applied before the password is checked. A browser that has already signed in successfully carries a device cookie; that device is not locked out, so the correct password still works during a flood against the account. A browser that has never signed in is locked out with everyone else while the flood lasts; to let it in, run `unagikuma device-link [USER]` on the server and open the link it prints in that browser (it works for 15 minutes, marks the browser as a known device of USER and signs nobody in), then sign in as usual. A successful sign-in clears the counts. A sign-in ends after 30 days, or earlier after `api.session-idle` (12 hours by default) without use. New passwords of at least 8 characters are refused when they are the user name, one character repeated or among the most common ones. An API token can be given a lifetime of 1 to 730 days when it is made (`expires_in_days`; the web form offers 30, 90 or 365 days or none) and stops working then. Password checks themselves are bounded as a backstop (at most two run at once, about 64 MiB of hashing memory each); further checks wait a few seconds for a free slot, then are refused as "too many requests" so memory stays bounded.

### Groups

A monitor can belong to a **group** (`group=` on the monitor, the Group field in its form). An account that is not an administrator can be given some groups when it is created or edited (**Settings › Users**): it then sees, and as an operator changes, only the monitors in those groups. An account given no groups sees no monitors. Monitors with no group are visible only to administrators.

An account limited to groups:

- sees only the monitors in its groups, with their incidents, events, reports, hosts, expiry dates and maintenance windows; the live updates leave out the rest. Any other monitor answers as if it did not exist; only the state of a monitor its own ones depend on (`parent=`) is shown, next to the dependant.
- puts a new monitor into its group (it chooses when it has several), and cannot move a monitor out of its groups.
- has the menu Overview, Monitors, Problems and Events. Channels, contacts, regions, status pages and settings stay with administrators. An incident report lists only the configuration changes that touched that monitor.
- API tokens are made by administrators and are not limited to groups unless the administrator limits them: a token created with `groups` (the Monitor groups field under **Advanced › API tokens**) is held to those groups like an account — it sees only their monitors and, with the `write` scope, changes only them; it cannot have the `admin` scope and gets no global figures (`/metrics`).

To keep two departments entirely apart (their own channels, people and settings), run a second installation: see [Several installations on one machine](#command-line).

### Regions

A region is a group of nodes (`region=` on `NODE` records). A monitor is checked by the nodes of its region (`region=north`); **global**, the default, is every node. **Advanced › Regions** (administrators) adds regions from nodes, changes their nodes, and deletes them: a deleted region's monitors move to global. Select monitors in the list and use **Move** to change their group or region in one change (administrators; it is in the audit log).

The monitor list filters by group, region and tag; the search accepts `group:web`, `region:north` and `tag:db` as well.

Where notifications go:

- The **alert channels** (**Alerting › Channels**) are tried in order until one succeeds, or all are sent to with *Send to all*. Every monitor uses them, unless it names its own policy (`policy=`).
- A monitor may have one of two exceptions: `mute=yes` (problems are recorded, nothing is sent) or `system-channel=yes` (it goes to the system channels instead).
- **System channels** are channels with `system=yes`. They receive the system's own notices, every alert while there are no alert channels, and the problems the alert channels failed to deliver.

**Advanced › Audit** lists every change to accounts, roles and sections (before and after), tokens, secrets (names only), nodes and the configuration, with the person or token, the section, and the source address; configuration edits made in the file on disk are listed too (each record as it was and as it is now), and so are sign-ins and failed logins, backups, restores, imports, password resets, and what the system did by itself (holds during a local outage and their release, restarts, crashes, clock jumps, upgrades). High-risk entries are highlighted and can be filtered by risk, person, source address, sign-in and time. `GET /api/v1/audit?actor=&action=&area=&session=` serves the same to administrators.

Every entry made through the web UI or the API also says which sign-in and which browser or program it came from (`detail.client`: `session` and `ua`; the CSV export has them as its last two columns). The sign-in is a short tag, the same for every change made in one sign-in and different for every sign-in, so people who share one account, even behind one office address, can still be told apart; click a tag to list that sign-in's changes. An API token's tag is its prefix. Giving each person their own account under **Settings › Users** still says more than a tag can.

Entries are kept for two years. Only the server's `--audit-retention` (or `UNAGIKUMA_AUDIT_RETENTION`), 30d to 3660d, can shorten that: `retention.audit` in the configuration, which the web UI can reach, only ever makes it longer, and the web UI shows it without letting anyone change it, so nobody can clear the log from the web.

The log cannot be changed quietly: each entry carries the hash of the one before it. The page's **Check integrity** button and `unagikuma audit verify` say whether an entry was changed, inserted or removed, and which. `verify` prints the newest entry's hash; keep it elsewhere and pass it later with `--head HASH` to prove nothing was cut off the end. `unagikuma audit export --format csv|json [--since 30d] [--high]` (or the page's export buttons) writes the log out. Like the page, both commands need a registered installation; unregistered they say so and exit with status 1.

The log is recorded whether or not the installation is registered, but reading it — the page, the export and the integrity check — needs a registration; an unregistered installation is told so, and everything recorded before registering is there once it does. See [Registration and quotas](#registration-and-quotas).

## Wall screen

For a TV in the operations room: every monitor as a large hexagon, problems first and lit (critical ones pulse until someone acknowledges them), with the counts, a clock and the latest problems along the bottom. It is read-only and refreshes every 10 seconds; if no new data arrives for a minute, a red banner says so, so a frozen screen is never mistaken for a quiet one.

- Signed in, open `/wall` (or **Announcements › On-duty wall screen**).
- For a TV that should not sign in, create a read-only API token under **Advanced › API tokens** and open `https://monitor.example.com/wall#token=uka_…`. The token after the `#` is not sent to the server or in the Referer header by browsers. Anyone with the address can see monitor names and states, so treat it like a password; revoke the token to end it.

The wall is always dark.

## Summary for managers

`/summary` is one page for people who do not run the monitoring: whether everything is running right now, availability over 7, 30 or 90 days compared with the period before, the number of incidents, the average time to recover and the total downtime, daily availability as a chart, the services that need attention and the latest incidents. It is read-only, refreshes every minute and prints on A4.

Open it signed in (**Announcements › Summary**), or for someone who does not sign in open `/summary#token=uka_…` with a read-only API token, as for the wall screen. Readers see only the monitors their account or token may see. The figures come from `GET /api/v1/reports/summary?range=7d|30d|90d`.

## Themes

Status colours mean the same in every theme. A colour theme toggles between its light and dark variants, and the choice is kept for your account.

Settings › Advanced › Buy me a coffee (Style and branding once registered) offers nineteen colour themes (Classic Indigo, Engineering Blue, Forest Green, Midnight Navy, Graphite, Ocean Teal, Arctic Blue, Bamboo, Matcha, Sandstone, Glacier, Sakura, Lavender, Burgundy, Tangerine, Terminal, Nordic, Solar Paper and Obsidian), each with a light and a dark variant. There is no light/dark switch: the default Matcha palette, the Country palette and the first three themes (Classic Indigo, Engineering Blue, Forest Green) are free, and the palette button cycles light Matcha, Country and dark Matcha. The other sixteen need registration to keep, like the styles: without a licence the administrator or an account can try one in this browser tab only (nothing is saved), and keeping one — as the installation's default for every account and the public status pages, or for one account — needs a registration. Each account may override the installation's theme for itself (click your name at the bottom of the sidebar › Your colour theme: Use installation default, the free default Matcha, Country, or one of the nineteen; the palette button cycles light Matcha, Country and dark Matcha, and keeps that as the account's own). An administrator who picks the installation's theme gives up their account's own one, so the console shows what was picked. A theme kept while registered is not worn after the licence goes: the installation and the account fall back to the default Matcha palette, and the stored choice comes back on registering again. A choice stored under an old theme name falls back to the default Matcha palette. Text and status colours in every theme meet WCAG AA (4.5:1).

## HTTPS

**Settings › HTTPS** serves the console over TLS on the same port, without a reverse proxy. A fresh installation starts with a self-signed certificate; an existing installation that upgrades keeps its setting — plain HTTP included — and is never switched by itself. Switching here takes effect at once, without a restart. Switching back to plain HTTP warns first: passwords and session cookies would travel unencrypted, readable by anyone on the network path.

- **Self-signed** (free, the fresh-install default): a one-year certificate, renewed automatically before it expires. Add the host names or IP addresses you open the console by; `localhost` and the machine's own name are always included. Browsers warn because no public authority signed it; download the certificate from the same page to trust it on your devices, or compare its fingerprint before accepting the warning.
- **Upload** (free): your own certificate and private key in PEM form. Expired, not-yet-valid and weak (RSA under 2048 bits) certificates are refused with the reason.
- **Automatic (Let's Encrypt / ACME)** (registered): certificates for public domain names, issued and renewed automatically. Let's Encrypt must reach this server from the public Internet, so forward public port 80 (HTTP-01) or 443 (TLS-ALPN-01) to this console's port first; without that forwarding, issuance fails. IP addresses and local names cannot get public certificates — use self-signed for those. The ACME contact email is optional; enter your own address if you want expiry and account notices from Let's Encrypt to reach you. If the licence later expires or is removed, the certificate already issued keeps serving until its own expiry but is not renewed. A handshake with an unknown or missing SNI name gets the first configured domain certificate by default, so clients without SNI and health checks by IP keep working; turn on strict SNI to refuse such handshakes instead.

Plain HTTP requests can redirect to HTTPS (on by default for uploaded and automatic certificates, which also send HSTS; off by default for self-signed, so the page that explains the browser warning stays reachable). With redirect on, browser pages redirect and a plain-HTTP session API call answers `426` with JSON code `https_required` (the HTTPS address is in `Location`) instead of a redirect; bearer-token calls (except signing in and the first-run setup, which carry a password), the cluster protocol, push endpoints, the public status API and `/healthz` are neither redirected nor refused. The redirect keeps the address the browser used (an IP address on the local network, a `.lan` name) and the port; a request whose `Host` is not a plain host name or address is refused with 400 rather than sent somewhere else. With redirect off, the sign-in page reached over plain HTTP points at the same console on HTTPS when HTTPS is active. Starting with `--tls-cert` / `--tls-key` locks this page to your certificate, and starting with `--http` locks it to plain HTTP: the command line wins until the flag is removed, and the saved choice then returns.

## Registration and quotas

Without a licence everything works free, supported by sponsorship, within these limits: up to 5 administrator accounts (operator and viewer roles are registered-only); on a single installation up to 500 monitors; in a cluster up to 500 monitors in the shared configuration and up to 50 in each site's own configuration, and up to 3 nodes, the master included. Branding (name, logo, browser icon and status page footer) is registered-only, on the Buy me a coffee page: unregistered it can be previewed in the tab but not kept, and a stored brand waits unused until registration. The audit log and automatic ACME certificates are registered-only and hidden until registration (the audit log is recorded either way). To register, contact the author with the installation number shown under **Settings › Registration** and ask for a registration code. Install the `license.json` you receive there.

On a single installation everything counts under one number: `monitors.conf` and the site-local configuration together, whether added in the web UI, by hand or by an import. In a cluster the shared configuration is counted on the master, wherever its monitors run; each site's own configuration (`local.monitors.conf`) is counted and judged at that site alone. The two gateway monitors the installation adds for itself do not count; a paused monitor does. Nodes are counted on the master: the master and every `NODE` record, however it was added (a join code, the web UI, the API, a hand-edited file or an import). A third node is refused with 402 `quota_exceeded`, and a join code stays unused when its join is refused. The node limit has no grandfathering: a configuration past it — hand-edited, imported, or left over after a licence ends — is refused and not applied; the last version within the limit runs on, or, with none, Unagikuma waits in repair mode. Installing a licence that covers the nodes applies the configuration without a restart.

The monitor limit only ever refuses growth: a change that would take a count past its limit *and* past what is already running is refused — in the web UI, through the API, by an import and in a hand-edited file alike, where the running configuration stays as it was and a notice names the limit. Editing or deleting monitors is never refused, so an installation over a limit works normally and shrinks back by deleting; while it is over, the console shows a standing notice with the count against the limit. A file that grew past the limit while Unagikuma was stopped is judged the same way at the next start: the last version keeps running, and the banner says why. A first start has nothing to compare with, so the file runs as it is, with the over-limit notice if it is over. An import takes monitors up to the limit; those past it are not imported and are listed in the report with the limit as the reason.

The classic interface style is free. The other styles each change the whole layout, not only the colours: Modern Dashboard (a network operations centre — a dark blueprint grid, a slim icon rail that opens over the page, bracketed panels, monospaced figures, failures that pulse until handled), Chain Store (big coloured touch tiles at the side) and Craftsman Workshop (index tabs down the right edge, and ledger pages). On a phone the console is Classic with a short menu, whatever style was chosen. They are registered: on any installation you can look at one (click it in the page style settings; it shows in this browser tab only, nothing is saved, and a new tab or signing out ends it), but keeping one — as the default, for an account, on the status pages — needs a registration; choosing one asks for it. Likewise a logo can be tried out without being uploaded or saved. An installation or account still set to a style from an older release falls back to classic.

In a cluster, what every other site sees of each monitor — ✓ ✗ ⊘ next to it in the list and on its page, and the sites line in an alert — is always shown and free: there is no licence for it.

A licence adds the audit log (with export and the integrity check), the product's own name, logo and status page footer, the sixteen registered colour themes and all of these styles to keep, and automatic ACME certificates; there is nothing to pick, a registered installation has all of it. It states its own number of accounts, of monitors and of nodes (none stated: no limit; a licence issued before nodes were limited states no number of nodes, so they are not limited) and never gives fewer than the free numbers. When a licence expires or is removed the free limits apply again. An automatic ACME certificate already issued keeps serving until its own expiry, but it is not renewed while the installation is unregistered; register again before it expires, or switch to a self-signed or uploaded certificate. Beyond a limit, adding a new or imported account, a node, or a monitor past the rule above, is refused with a message saying so. Monitors and accounts already in use are not switched off when a licence is removed; a configuration past the node limit is refused as above. The registration page shows the usage against the limits.

## Moving from Uptime Kuma, Nagios, Checkmate or Gatus

The import adds what Unagikuma can run and lists everything else with the reason and what to do instead. It never changes or deletes monitors that are already here, so running it twice is safe: what came over the first time is listed as already here. Every imported monitor starts paused, so nothing checks or alerts until you resume it. Always look first with `--dry-run`. On a new machine you can import before the first start: the import creates the data directory.

**From another Unagikuma.** Under **Config & import › Import and export** choose Unagikuma and upload another installation's `monitors.conf` (its *Configuration only* export, below). The preview lists every record before anything is added:

- a record already here, in effect (the same check, with its file's defaults filled in), is left alone, so importing the same file twice adds nothing;
- a monitor whose name is taken by a different one is added under a free name (`web-2`), and the `parent=` of the monitors imported with it follows;
- a channel, period, status page or notification policy whose name is taken stays as it is here, because monitors name them;
- a monitor keeps the timing it had: the interval, retry, timeout and attempts from the other file's header are written into it when they differ from this file's;
- the gateway monitors every installation adds for itself are left out; sections (`$SCOPE`) are not kept, the monitors go to the section you choose;
- secret values are not in the file. A channel naming a `${secret:NAME}` that does not exist here is left out — and so are a group or a notification policy left with no channel — while the monitors still import; the preview names what was left out and which references (`policy=`, `subscribe=`, `members=`, `chain=`, `escalate=`) were removed, so re-add those channels under **Alerting › Channels** with their credentials, or migrate with a full encrypted backup. Any other record naming a missing secret blocks the import until you add it under **Advanced › Secrets**, because a configuration naming a missing secret is refused;
- `$INCLUDE` is refused, and `$SET`, `$DEFAULT`, `$TAG`, `$QUORUM` and `$DIALECT` are named in the preview as not carried over.

The same is available as `POST /api/v1/import/unagikuma` (add `?apply=1` to apply).

**From Uptime Kuma** (1.23 and 2.x). Stop Uptime Kuma, then:

```sh
unagikuma import kuma --dry-run /path/to/uptime-kuma/data/kuma.db
unagikuma import kuma /path/to/uptime-kuma/data/kuma.db
```

A JSON backup from Uptime Kuma 1.x works too, but has no accounts, maintenance windows or status pages. What comes over: HTTP, keyword, JSON query, TCP port, ping, DNS, push (the push URLs keep working: only the server address changes), Docker, gRPC, Redis, PostgreSQL, MySQL, SQL Server, MongoDB, Kafka, RabbitMQ, MQTT, WebSocket, SMTP, RADIUS, SNMP (with its OID and comparison), Steam, Minecraft, Tailscale, system service and manual monitors with their intervals, retries, groups (nested groups become `Parent / Child`), tags and paused state; notifications (Feishu, DingTalk, WeCom, Telegram, Slack, Discord, webhook, SMTP, ntfy, Gotify, Pushover, Teams, PagerDuty, Matrix, Mattermost, Google Chat, Bark, ServerChan, PushPlus) as channels with their credentials stored as secrets; weekly, monthly, cron and one-time maintenance windows; status pages; and accounts with their passwords (on a new installation the first one becomes the administrator). Monitors Unagikuma cannot run (game servers, upside-down mode, …) are listed with a suggested replacement.

**From Nagios** (and Icinga 1, Naemon). Point it at `nagios.cfg`, so the files it names (`cfg_file=`, `cfg_dir=`, `resource_file=`) are read the way Nagios reads them:

```sh
unagikuma import nagios --dry-run /etc/nagios4/nagios.cfg
unagikuma import nagios /etc/nagios4/nagios.cfg
```

A folder or single `.cfg` files work too. Templates are resolved; hosts become ping checks that their services depend on (`parent=`); if the files carry services for hosts they do not define (installations that generate their host definitions when they deploy), a ping check on the host's name is made up for each such host and the report marks it as made up, so the services still import; `check_http`, `check_tcp`, `check_ssh`, `check_dns`, `check_dig`, `check_ntp`, `check_snmp` (uptime), `check_mysql`, `check_pgsql` and similar plugins become built-in checks; other plugins become script checks that start paused until you copy the plugin into the check-scripts directory. `$USERn$` values from `resource.cfg` become secrets, passive-only services become push monitors, contacts with an e-mail address become e-mail channels (sent through this machine's sendmail command, as Nagios sent them; on a machine without one, to its SMTP port on localhost, which the report points out), contact groups become group channels, and time periods become `PERIOD` records.

In the web UI (**Config & import › Import**, Nagios) you can add the object files one batch at a time, drop them onto the page, and remove any of them before previewing; changing the selection discards the preview. The files are read together, so templates, commands and groups may live in different files, and every diagnostic names its file and line. Adding the same file twice counts once. Two files defining the same host, service, command, group, contact, time period or template are refused with both locations named; a `use` naming a template that is not among the files is a warning in the preview, and a selection that yields nothing cannot be applied. The server never follows `cfg_file=`/`cfg_dir=` from an upload: include every file the configuration needs.

**From Checkmate** (bluewave-labs/Checkmate: **Settings › Export monitors**, the `monitors.json` file) **or Gatus** (its YAML configuration file):

```sh
unagikuma import checkmate --dry-run monitors.json
unagikuma import gatus --dry-run config.yaml
```

HTTP checks come over: name, group, address (a query string is fine), method, interval, paused state and the expected status codes, plus TLS and redirect settings, headers, request body and Checkmate's bearer token, which are stored as secrets. Checkmate's port monitors become TCP checks and its ping monitors ping checks; its status window becomes `attempts=` (the report says how it was mapped), and a monitor that inherited Checkmate's proxy settings is imported without a proxy, which the report also says. For Gatus, `icmp://` endpoints become ping checks, `tcp://` endpoints TCP checks and endpoints with a `dns` block DNS checks; `[STATUS]` conditions combine into the expected status codes, `[BODY]` and `[BODY].path` conditions become keyword and JSON-path checks, and a certificate-expiration condition in whole days becomes `cert-days=`. What cannot be carried — an inverted check, an address that is still an environment placeholder, credentials in an address, another check type — is listed in the report with its reasons, and only that monitor is left out: the rest still import, and the report names anything that was not carried over (alerting, response-time conditions, settings with no equivalent). A name that is already used here for a different check leaves that monitor out; rename the source monitor. No accounts or notification channels are created. The file may be up to 1 MiB.

**The report.** All of them print a summary (imported / needs a look / not imported), a table of what was imported, and for each item that needs a look or was not imported the reason and what to do. The same report is saved as text and Markdown in `<data>/import-reports/`. The new records go in one block at the end of `monitors.conf`, in sections headed by where they came from; `title=` keeps the original names. The web UI does the same under **Config & import › Import**. Options: `--area SECTION` puts the monitors in a section, `--role` sets the role of imported accounts, `--report DIR` saves the report elsewhere. Exit status: 0 done (or nothing new), 1 failed (nothing changed), 2 wrong usage.

Over the API, `POST /api/v1/import/{kuma|nagios|checkmate|gatus|unagikuma}` with the file as the body answers with the preview and changes nothing; send the same body to `…?apply=1` to import. `area=` and `role=` work as the options above.

## Forgot your password?

On the machine where Unagikuma runs (it may keep running):

```sh
unagikuma reset-password --data /path/to/data admin
```

Type the new password twice (it is not shown), or use `--generate` to get a random one printed once. Everyone signed in as that user is signed out. API tokens keep working; add `--revoke-tokens` to revoke that user's tokens too. If the user name is wrong, the command lists the existing users.

## Two-factor sign-in

Each person turns it on for their own account: click your name at the bottom of the sidebar, choose **Set up**, enter your password, add the key to an authenticator app (type it in, or open the link on your phone) and enter the 6-digit code it shows. You then get 10 recovery codes, shown once; each works once if you lose the phone.

Signing in then takes the password and a code. After 5 wrong codes in a row the account refuses every code, a right one too, for 15 minutes. A code works only once, so right after setting up wait for the next code. API tokens are not affected.

The key is stored sealed with `unagikuma.key` (or `UNAGIKUMA_SECRET_KEY`), recovery codes only as hashes. A backup restored without that key cannot open the keys: restore it with the key, or run `reset-2fa` for each account. Rotating the key rewraps them.

A person who lost the phone and the recovery codes: an administrator opens the user and chooses **Reset two-factor**, or on the machine that runs Unagikuma:

```sh
unagikuma reset-2fa --data /path/to/data alice
```

The password stays; the person signs in with it and sets the second factor up again. Both ways are written to the audit log.

## Command line

```text
unagikuma [server] [flags]       run the monitor and its web UI (default)
unagikuma node list|revoke       list the machines of a cluster, or disconnect one
unagikuma check [file]           validate a monitors.conf file (--json for tools)
unagikuma fmt [--check] [file]   align and normalise monitors.conf (meaning unchanged)
unagikuma apply FILE             check a monitors.conf, show what it changes and apply it on a running server
unagikuma serial [bump] [file]   print or increase the revision
unagikuma probe <target> [k=v]   run one check now, e.g. "udp 10.0.0.1:ntp"
unagikuma keywords [dialect]     list the UDP keywords
unagikuma import kuma FILE       move from Uptime Kuma (kuma.db or a JSON backup); try --dry-run first
unagikuma import nagios FILE|DIR move from Nagios (nagios.cfg or a folder of .cfg files)
unagikuma import checkmate FILE  move from Checkmate (a Settings export); gatus FILE for a Gatus config
unagikuma backup [--passphrase-file F] [--history]
                                write a backup archive
unagikuma restore ARCHIVE        restore a backup
unagikuma service install|uninstall [--name N]
                                run unagikuma as a Windows service
unagikuma reset-password [user]  set a new password (--generate makes one)
unagikuma reset-2fa [user]       turn off two-factor sign-in for a user
unagikuma device-link [user]     a link that lets a new browser sign in while the account is locked
unagikuma audit verify|export   check the audit log for tampering, or export it
unagikuma report incident ID     write an incident's report (Markdown, HTML or JSON)
unagikuma promote [--data DIR]   make this stopped standby the master at its next start
unagikuma version
```

### Keeping monitors.conf in Git

`unagikuma apply` is one command for a pipeline: it sends the file to a running server, which checks it (as saving in the web UI does), shows what it changes, raises the revision by itself when the file's is not higher than the running one, and applies it. The `$FILE revision=` line in Git can stay as it is.

```sh
export UNAGIKUMA_SERVER=https://monitor.example.com:8077
export UNAGIKUMA_TOKEN=uk_...          # an API token with the write scope (Advanced › API tokens)

unagikuma apply --dry-run monitors.conf    # check it and list the changes; nothing is applied
unagikuma apply monitors.conf              # apply it
```

```text
+ www (MONITOR)
~ db (MONITOR): target, title
- old-switch (MONITOR)
1 added, 1 changed, 1 removed
applied monitors.conf: revision 2026113002
```

- **Run again, nothing happens.** A file that changes nothing in the configuration is not applied and does not make a new revision (`--force` applies it anyway). Comments and layout are not changes.
- **A refused file changes nothing.** An error is printed with its line (`monitors.conf:3:9: error: …`), the exit status is 1 and the server keeps running its last good version. `--strict` treats warnings as errors.
- **Exit status:** 0 applied, nothing to change, or `--dry-run` found the file good; 1 the file was refused or the server cannot be reached; 2 wrong usage.
- **The token.** Pass it in `UNAGIKUMA_TOKEN` or with `--token-file FILE`, not on the command line, where other users of the machine can read it. A file with EXEC checks or `${secret:…}` needs an administrator's token. The token is sent only to the address you give: a redirect is refused, and plain `http://` prints a warning. For an https server with a private CA use `--cacert FILE`.
- **On a cluster apply to the master**; a member refuses configuration changes.
- **What the file replaces.** The whole configuration: a record changed in the web UI and not in Git is gone with the next apply. It is not lost: every apply is a revision with the note `apply FILE` (or `--message TEXT`, for example the commit), and **Config & import** can show the difference and roll back to the revision before.

For example in GitHub Actions, on a push to `main`:

```yaml
- name: apply monitors.conf
  env:
    UNAGIKUMA_SERVER: ${{ vars.UNAGIKUMA_SERVER }}
    UNAGIKUMA_TOKEN: ${{ secrets.UNAGIKUMA_TOKEN }}
  run: |
    unagikuma apply --dry-run monitors.conf
    unagikuma apply --message "${{ github.sha }}" monitors.conf
```

Accounts, API tokens, the values of secrets and the contact directory are not in `monitors.conf` and are not touched by `apply`.

`unagikuma probe` exits 0 when the check is up, 1 when it is down and 2 for a warning (a certificate inside its warning days, loss above the threshold). It uses the default thresholds, not the server's `$SET` lines; pass `cert-days=` or `cert-critical-days=` for others.

Main server flags: `--data DIR` (or `UNAGIKUMA_DATA`), `--listen ADDR` (or `UNAGIKUMA_LISTEN`; without it the port is found by itself, see below), `--tls-cert`/`--tls-key` (lock your own certificate), `--http` (lock plain HTTP; a fresh installation otherwise starts on self-signed HTTPS), `--base-url` for links in notifications, `--heartbeat-url` for an external dead man's switch (for example healthchecks.io), `--trusted-proxy CIDR,...` when running behind a reverse proxy, `--audit-retention 730d` for how long the audit log is kept at least. The port answers plain HTTP and TLS; with `--tls-cert` the UI uses your certificate and plain requests are redirected to https, and with `--http` the UI stays plain HTTP whatever Settings says.

Behind a reverse proxy that serves the app under a path prefix (for example `https://ops.example.com/uk/` → `http://127.0.0.1:8077/`), have the proxy strip the prefix and send `X-Forwarded-Prefix: /uk` with each request, and list the proxy in `--trusted-proxy`. The console, the public status pages and the session cookie then stay inside the prefix; without the header the same proxy setup serves a console whose assets and API calls escape to the root. Links in notifications and status-page feeds come from `--base-url`, so include the prefix there as well. Behind a proxy that ends TLS the session cookie is `Secure` when the proxy sends `X-Forwarded-Proto: https`: Caddy and Traefik do by default, nginx needs `proxy_set_header X-Forwarded-Proto $scheme;`. Nothing is set in Unagikuma.

**Several installations on one machine.** Each installation is a data directory of its own: start the program in another directory (or give it another `--data`) and it is a separate installation, with its own monitors, accounts and alerts. Without `--listen` its first start takes port 8077, or the first free one up to 8099 when that is taken, and remembers it in `<data>/listen.port`; the address is printed at start. A second server on a data directory that is already running is refused. With `--listen` the port is exactly the one given.

**When another program holds the port.** After its first start an installation keeps its port, because nodes, push jobs, bookmarks and proxies have that address. If another program holds it at a later start, Unagikuma waits 5 seconds, then runs with the console on another port (from 8099 down) and opens a system incident, **The port of this server is taken by another program**. Checks and alerts are not affected. As soon as the port is free it answers there again by itself, without a restart; the port in use meanwhile stays open until the next start. Until then no machine can join, since it would keep the temporary address. To stay on the other port, save it under **Settings › System › Port**. A port given with `--listen` that is taken is an error, and the program does not start.

The session cookie and the browser's saved language, style and view are scoped to the installation number, so two consoles on the same host (different ports) do not share a login. After upgrading to 3.0.1 you may need to sign in once more. On Linux, use the `unagikuma@.service` template (see [As a service](#as-a-service-linux-systemd)); on Windows, `service install --name` with a distinct `--data`.

The name shown in notifications, when you do not pass `--instance` and have not set one under Settings, is the host name plus the data directory's last component (for example `box-shop` for `--data /var/lib/unagikuma/shop`). If that component is a generic name such as `data` or `unagikuma`, the listen port is used instead when it is not 8077 (`box-8078`); a single installation on port 8077 keeps the host name alone, as before. The cluster node name in `monitors.conf` (the `$FILE master=` / SOA name, default `unagikuma`) is not changed automatically: give each installation its own node name if you will join them in a cluster or want alerts to name the node distinctly.

The port can also be changed under **Settings › System › Port**: the new one is checked to be free and takes effect at the next start (a **Restart now** button is offered where the program comes back by itself: always on Linux and macOS, as a service on Windows). If the new port is taken by then, the program stays on the one before and the page says so, so the console never ends up out of reach. A port given with `--listen` is changed where the program is started, and so is the port of a cluster's master, whose nodes keep its address.

### Upgrading

Upgrade every machine with the new release's file. A new release brings its own data layout and upgrades the data directory the first time it starts, after keeping a copy of the old database as `core.db.bak-<schema>` beside it. **Upgrade the machines of a cluster in this order: the standbys and the other members first, the master last.** A standby that still runs the old release cannot open the state a newer master sends it, so a takeover would fail.

On each machine (the data directory is `/var/lib/unagikuma` in the examples):

1. Back it up while it runs: `unagikuma backup --data /var/lib/unagikuma --passphrase-file pass.txt`
2. See the machines of a cluster, on the master: `unagikuma node list --data /var/lib/unagikuma`
3. Stop it: `systemctl stop unagikuma`
4. Put the new file in place: `install -m 0755 unagikuma /usr/local/bin/unagikuma`
5. Start it: `systemctl start unagikuma`
6. Check the release: `unagikuma --version`. In a cluster, **Run mode** shows the machine online again before you go on to the next one.

A single machine is steps 1 and 3 to 6.

## Data and backups

The data directory holds `monitors.conf`, `core.db` (users, incidents, notification log, configuration history, encrypted secrets), `history.db` (check results and uptime) and `unagikuma.key`, the key that encrypts the secrets. A data directory created by a release before 3.0.1 cannot be opened; start with a fresh directory. `cluster-ca.*` and `cluster.*` are the certificate authority the other machines of a cluster pin; keep them with the key so they keep trusting a restored master.

Under **Config & import › Import and export**, with the **Unagikuma** source chosen (export and restore belong to that source; the other sources only import), there are two ways out:

- **Configuration only** downloads `monitors.conf`: the monitors, channels, periods and status pages. No accounts, no secret values, no history. Another Unagikuma imports it (see above).
- **Everything** downloads one archive, encrypted with a passphrase of at least 8 characters: accounts, secrets with their key, the cluster CA, settings and the check history. Restore it from the same page or with `unagikuma restore`.

To restore from the page, open **Config & import › Import and export**, choose the **Unagikuma** source, then choose the archive under *Restore from a backup* (and give the passphrase if it is encrypted) and confirm. A running program cannot swap its own databases, so the archive is only checked and kept: a damaged file, a wrong passphrase or an archive without a database is refused and nothing is left behind. Stop the program and start it again and the backup is put in place; the files it replaces (databases, `monitors.conf`, keys) are moved to a `restore-before-<date>` folder in the data directory, and everyone signs in again with the accounts of the backup. The page shows a restore that is waiting and can cancel it. If putting it in place fails, everything is put back as it was and the staged restore is set aside in a `restore-failed-<date>` folder. A backup without the check history keeps the current `history.db` only when it belongs to the restored database (an older backup of this server, with every monitor this server has had); otherwise the history is moved to `restore-before-<date>` too, so old rounds do not show under other monitors. The configuration file may live on another disk than the data directory: it is then copied rather than moved.

The same archive comes from the command line, while the server runs:

```sh
unagikuma backup --history                         # databases and monitors.conf
unagikuma backup --passphrase-file pass.txt        # encrypted, also the key and the cluster CA
unagikuma restore --passphrase-file pass.txt unagikuma-20261101-0300.ukbackup
```

With a passphrase the archive is encrypted (argon2id, AES-256-GCM) and a restored master keeps its secrets and its cluster. Without one, keep `unagikuma.key` (or `UNAGIKUMA_SECRET_KEY`) separately. Restore into a stopped installation; `--force` replaces an existing one.

The housekeeping that removes old rows (events, check results, audit entries, expired sessions) works in small batches (sized to the speed of the disk, about 20 milliseconds each) and lets the checks write in between, on indexes added at the first start of 3.9.23. After a very long time without housekeeping the first rounds take a while; the checks are not held up by them.

### Many monitors on a slow disk

Every change of a monitor's state is written to `core.db` at once, so a crash loses nothing. On an installation with many monitors on a slow disk (a network share, an SD card) these small writes and the merging of other sites' records share one write lock, and the checking loop waits for it. Set `storage.state-snapshot` (for example `1m`) to write the states at that interval instead of on every change: incidents and queued notifications are still written at once, and after a crash the states are at most that old. The small hardware profile already does this (5 minutes).

### Going back to an earlier release

Going back is not supported: a data directory that a newer release has upgraded is refused by an older one (`core.db was written by a newer unagikuma`). What makes it possible in an emergency is the copy the upgrade kept. Everything written since the upgrade — incidents, acknowledgements, notification log, account and token changes — is lost; `monitors.conf` is not touched.

1. Stop it: `systemctl stop unagikuma`
2. Go to the data directory and keep the new files aside: `cd /var/lib/unagikuma && mv core.db core.db.new && rm -f core.db-wal core.db-shm`
3. See which copies the upgrade kept: `ls core.db.bak-* history.db.bak-*` (the number is the schema version before the upgrade)
4. Put the copy back: `cp core.db.bak-1001 core.db` (and, if there is a `history.db.bak-<n>`, the same for `history.db`)
5. Put the earlier release's file in place: `install -m 0755 unagikuma-3.1.5 /usr/local/bin/unagikuma`
6. Start it: `systemctl start unagikuma`

In a cluster, go back on every machine the same way, the master first and the members after, so that the master is never newer than a member it sends its state to.

## API

Everything the UI does goes through a REST API under `/api/v1`. Create a token under **Advanced › API tokens** and send it as `Authorization: Bearer uk_…`; tokens are scoped to read, ack, write or admin.

- **Concurrent edits.** Every monitor, channel, policy, node and maintenance window the API returns carries an `etag`. Send it back as `If-Match` when changing or deleting the record: if someone changed that record in the meantime the request fails with `412` and code `record_changed`, and nothing is overwritten. Changes to other records never conflict. Without `If-Match` the last write wins.
- **Safe retries.** A `POST` with an `Idempotency-Key` header (any unique string, at most 255 characters) is applied once; repeating it within `api.idempotency-ttl` (24 hours) returns the first answer with `Idempotent-Replayed: true`. Failed requests are not remembered, so they can be retried with the same key.
- **Pages.** `GET /api/v1/monitors?limit=100` returns monitors in id order with a `next_cursor`; pass it as `cursor=` for the next page until it is `null`. Without `limit` the whole list comes back sorted for display.
- **Stable ids.** Every monitor has an `id` that survives renames; `/api/v1/monitors/id:42` addresses it wherever a name is accepted.
- **Answers.** Every list comes as `{"items": [...]}` and is never null. Every `DELETE` answers `204` with no body. Times are RFC 3339 with milliseconds, and durations are in milliseconds (`…_ms`). Address segments are snake_case, such as `/api/v1/alert_channels`.
- **Errors.** A failed request answers `{"code": "…", "message": "…"}`, sometimes with more fields such as `etag`. The code is stable, so test it rather than the message; for example `record_changed` (412), `conflict` (409), `forbidden` (403) or `method_not_allowed` (405, with an `Allow` header).
- **Specification.** `GET /api/v1/openapi.json` serves the OpenAPI 3.1 description of every address and answer, whether or not you are signed in.
- The file format itself is specified in [monitors.conf syntax](spec/monitors-conf.md).

## Troubleshooting

- **Everything turned red at once.** Look at *Where it breaks* on the overview: if this host's gateway or uplink fails, the problem is on this side, and alerts for the targets are held until it is back. The Internet gateway under the internet targets (`localnet.exit-target`, 8.8.8.8) is pinged only once an internet target fails, to tell a broken site from a broken way out; while they all answer it shows as not checked. It is shown only; whether this host or the target is to blame is decided with the reference points (`localnet.references`). Change its address under **Settings › General** (empty turns it off).
- **A monitor is down but nobody was told.** Open it and read *Notifications* in the drawer; the event log shows each delivery with its error, and **Alerts & notifications › Channels › Test** sends a test message.
- **Ping checks say "checked over TCP" or "privilege".** This host does not allow ping for Unagikuma. Allow unprivileged ping (`sudo sysctl -w net.ipv4.ping_group_range="0 2147483647"`) or give the binary `CAP_NET_RAW`; see Quick start.
- **A script check stays paused.** Enabling it lists the nodes that lack the script; **Settings › Check scripts** shows each node's copy.
- **"Monitoring data cannot be written".** The data directory refuses writes (full disk, read-only file system) for longer than `storage.write-alert` (1 minute). Results and events are kept in memory and written once space is back; a red banner in the UI and `/healthz` (`"status": "degraded"`) say so meanwhile. Free disk space; the incident resolves itself.
- **An edit to monitors.conf is ignored.** Increase the revision; a file with errors is never applied, and the UI shows the error with its line.
- **The standby has no copy.** **Run mode** shows when it last fetched the master's state and the last error; it retries after `cluster.standby-retry` and on every configuration change.
