# Changelog

## Unreleased

**Security**
- A login in the address of a web monitor (`https://user:password@host`, or a token alone, `https://token@host`) stayed in a check's result when the service sent it back, and so did any `basic=` login that came back as the `Authorization` header writes it, in base64. All of it is replaced by `***`, also where the kept part of an answer ends in the middle of a password. A proxy's token without a password is hidden as well.
- A token alone in an address that was pasted into quick add or the monitor form stayed in the address and was stored in clear text; only a user with a password was moved into the encrypted option. Both are moved now, and so is an address typed into the form. A file with such an address gets a warning, which names the option to use instead.

**Fixed**
- Texts that are cut (a check's detail, the statement of a query, an error of a channel) could end in half a character, shown as `�`, with Chinese, Japanese, Korean and other languages.

## v3.10.0 — 2026-12-26

The largest release so far: a new console, one alert for one machine, and checks that look inside a service instead of only at its port.

**Highlights**
- A new look for the console, with a control for every option of all 35 monitor types and for every setting.
- Services of one machine that fail together are one message and one problem.
- SQL Server, Oracle, RabbitMQ, Kafka and MongoDB monitors sign in and judge a number; RabbitMQ, Kafka and MQTT can send a message and wait for it.
- Notifications keep to the limit of each service, and a long one is shortened so that it still arrives.
- Certificate warnings follow the life of the certificate: a healthy automatic renewal no longer looks like a problem.
- Hundreds of monitors failing at once no longer hold up the checks or the console.

**Upgrading**
- The data and the configuration of v3.9 are used as they are. The database format has not changed, so v3.9.47 can be started on them again, once options that are new in this version are taken out of the file. A backup first (`unagikuma backup`) is still a good idea.
- Replace channels of Opsgenie, LunaSea, MessageBird, Pushbullet, Keep and PushDeer: they send nothing any more (see Removed).
- An SNMP monitor with `version=2c` that also names `user=`, `auth=` or `priv=` is refused; these had no effect and belong to `version=3`. `unagikuma check` names such a line before you upgrade.


**Changed**
- One machine is one message. Services of one machine that fail together are told in one alert that lists all of them, and so are their reminders, escalations and recovery; machines that fail in the same moment share a message too. Which monitors belong to one machine is known from `device=` or from the address they reach; `parent=` is not needed for it. When one service fails, the others of its machine are checked at once. A machine with 20 services that stopped was 19 messages in the first 46 seconds and is one. Set by `notify.group-wait` (30s; 0 = one message for each service) and `notify.group-interval` (5m).
- Problems page and overview: the problems of one machine are one entry that names its services, says how many of all they are and why they fail, and can be acknowledged or silenced as one; it opens to the single problems. What is over is grouped the same way when it began together. `GET /api/v1/incidents` returns the machines as `machines`, and `POST /api/v1/incidents/bulk` takes `unack` as well.
- The daily reminder and the daily status report name a machine once, with its services: `app-01 (20/20)`. In the report, one machine with many failing services could use up the lines of the list, so that other failures were only counted. The overview's headline names the machine as well.
- Monitor list in a cluster: a switch shows or hides the line with what each site sees. Switched off, every monitor is one row, and the line stays only where the sites do not agree. The browser keeps the choice.
- A new look for the console. The menu is a dark surface with three groups; pages are white cards on a light canvas; titles, figures and buttons follow one scale. The Matcha accent, the logo, the nineteen colour themes and the three other styles stay. A colour theme keeps the menu colours it defines.
- Overview: a row of key figures under the path map: the availability of all monitors over 24 hours with the times at which some failed, the median latency and the slowest monitor, the checks per minute, and the notifications sent. The path map is redrawn, and each group of targets shows the share of each state.
- Monitor list: name, type and address stand in columns. The 24-hour strip shows a healthy slot in green; it was grey, close to the colour of a slot without data. Below 1400px the "changed" column gives its room to the name; the time is the tooltip of the state.
- Monitor detail: the state leads the page, availability below 99% is shown in red, failures next to each other are one band in the chart, and a pause in the checks is a gap instead of a sloping line.
- States differ by shape as well as by colour: failed and slow monitors carry a mark in the honeycomb, and stand taller in the 24-hour strip.
- The sign-in page shows the product beside the form, in the colours of the theme.
- The monitor form offers a control for every option of all 35 monitor types: a switch, a list, a number with its limits, a time with its unit, a masked credential, a choice of other monitors. Options are grouped (failure conditions, connection settings, timeout and retries, dependencies and alert actions), appear only when they apply, and a closed group names what is set in it. Options without a field are kept and can still be edited as text.
- A refused monitor names the option at fault, in the language of the console and beside its field. `POST /api/v1/monitors`, `PUT /api/v1/monitors/{name}` and `POST /api/v1/probe` return it as `option`.
- Credentials an administrator enters in the monitor form are stored encrypted, and `monitors.conf` refers to them as `${secret:mon_…}`. As with every record that uses a secret, only administrators can then change that monitor. Clients of the API get this with `"encrypt_credentials": true`; without it a record is kept as sent.
- SSH and Minecraft monitors no longer offer TLS certificate options, which their checks never evaluate. Files that set them still load.
- Overview: one conclusion instead of two. It stands on top of the path map, names the monitors that are down, says which hop of the network does not answer (it stated that the network was normal while the map showed a hop that did not answer), and counts the monitors in each state; each name and number opens what it is about. The first steps move to the side once there is a monitor and a channel.
- Monitor list: names are shown in full, on a second line when they need one. The reason of a failure comes before the group and the address.
- Monitor detail: the history comes before the check path, the chart has a light grid and times that tell its ticks apart, and what happened in the same second is one line of the timeline. Uptime figures appear once 1% of their window has been watched; a new monitor showed 0.00% for 90 days.
- With the menu at the side, the page title and the search share one row. On screens from 1680px the pages are up to 1600px wide.
- Event types are translated.
- The channel form shows the required fields first, with an example of their format, and links to the documentation of the service. Message template, sending times, proxy and the preview of the request are in closed sections that name what is set in them.
- A failed test or delivery states its cause and what to do about it, in the language of the console, with the words of the service below. The API returns it as `cause`. A wrong key that a service refuses under HTTP 200 (PushPlus, WPush, WxPusher, Spug and others) is no longer retried: the next channel takes over at once.
- A successful test reads "accepted by the service". Five services (ntfy, PagerDuty, Datadog, AlertNow, Zapier) accept any key, and the form says so.
- For services that accept one recipient per request, `to=` sends one request to each of up to 50 recipients. Recipients that did not get a message others got are recorded as `partial`, also for custom SMS and voice gateways and the SMS providers.
- `success-match=` applies to presets as well; until now it was accepted and ignored.
- WhatsApp uses version 26.0 of the Graph API; 21.0 is available only until January 2027.
- Heii On-Call is now HeyOnCall, at its new address. The old address only redirects, which is not followed, so these channels did not deliver.
- The form of the types that sign in puts the limits right under what is asked, says in the description of the type what an account adds, and names the rules for a query it refuses.
- Proportions of the console. The words of the menu are 15px instead of 14px in rows 40px high, so that they match the 15px of the tables beside them, and the menu grows from 240px to 256px on wide screens. The path map of the overview is drawn at the width it has instead of being scaled, so its labels keep the size of the page's. In the monitor list the columns of numbers take what they need and the name gets the rest: at 1440px it had less room than at 1280px.
- Monitor form: its fields fill two or four even columns instead of stopping short of them, the type and the interval come first, then what is checked, then how it is named. A choice or an example that needs more room takes two columns; none of the 748 fields of the 35 types is cut in nine languages measured. The two switches for the alert channels, the system channels and no notification are one choice. The hints no longer explain the syntax of the file. The normal status codes show the default, 200-399.
- The delivery rules and the advanced settings have a control for each kind of value instead of a text: a time with its unit, a rate per second, minute or hour, a number with its limits, a switch, a time of day. Defaults and limits are written in the language of the console (`30 分钟`, not `30m`).
- Channel form: it says how long a message of the channel can be; a longer one is shortened.
- The menus of the other three styles have the size of the page's words (14px instead of 13px).
- In a window 650px high, such as a laptop's, the whole menu is visible without scrolling. On the problems page the names of machines and of single monitors start at the same place.
- Editing the interval of several monitors at once uses the same number and unit as the form.
- Overview: while most monitors have not been checked yet, it says that they are being checked and not that all is well.
- Settings: the groups of the advanced settings have titles in the language of the console.
- The default certificate thresholds follow the life of the certificate: `probe.cert-warn-days` (62) is at most a quarter of it and `probe.cert-critical-days` (7) at most an eighth. A certificate of 90 days, which is renewed when 30 are left, was reported as degraded for a third of the time, and one of 47 days always; they now warn at 22 and 11 days, when the renewal is overdue. Thresholds written on a monitor are taken as they are. An import from Uptime Kuma no longer writes `cert-days=62` on the monitors that asked for the notice, since the default covers them.
- The overview and the list of expiry dates use the window of each monitor (`cert-days=`, `days=`) instead of 62 and 30 days for all; `GET /api/v1/expiry` and the overview return it as `warn_days` and `critical_days`.
- The state between normal and failed is called 警告 in Chinese, and a warning in Hindi, Bengali and Urdu; it was called "slow", which did not fit an expiring certificate or a full disk.
- Console texts are worded more formally, in all sixteen languages for the monitor form, and for a number of other texts in Chinese.

**Removed**
- The setting `values.retain`: how long values are kept follows from the rules. A file that still sets it loads with a warning.
- The Opsgenie, LunaSea, MessageBird, Pushbullet, Keep and PushDeer channels, whose services have ended or are being wound down. Atlassian shuts Opsgenie down on 5 April 2027 (use Jira Service Management, `preset=jsm`); LunaSea closed its notification service on 30 April 2025. PushDeer, which its author no longer maintains and whose Android app has stopped working, is gone as well (use ServerChan, `preset=serverchan`). A configuration that still names one loads with a warning and its other channels and monitors keep working, but that channel sends nothing: replace it before upgrading. An import from Uptime Kuma lists such notifications as not imported.

**Added**
- Quick add reads an address as it is pasted: `example.com/health` and `www.example.com` are web checks, connection addresses such as `mysql://user:password@db/app`, `redis://`, `amqps://`, `mongodb://`, `wss://` or `jdbc:…` become a monitor of their type with its account (the password is stored encrypted and not shown), and list marks, quotes, trailing commas, `#` comments and full-width signs are read past. What cannot be read is explained in the language of the console, line by line; on the first page nothing is lost when a line is refused. The target field of the monitor form takes such an address too: pasted there, it fills the type, the host, the port and the account.
- Release workflow: when the Apple secrets are set, the macOS binaries are signed with a Developer ID (hardened runtime, secure timestamp) and notarized by Apple on the Linux runner, before they are archived and summed. Without the secrets nothing changes. See docs/releasing.md.
- SQL Server, Oracle, RabbitMQ (AMQP), Kafka and MongoDB monitors can sign in with `user=` and `password=` and read a number for `warn=`, `crit=` and the other rules: an SQL `query=`; the messages and consumers of a `queue=`; brokers, partitions without a leader and under-replicated partitions, per `topic=`; a number of `serverStatus` or a count of a `collection=`. MongoDB can also be held to a `role=`, or run a `command=` that reads and judge a value in its reply. The password of SQL Server is sent over an encrypted connection only. Oracle needs no client software, works with 11.2 and later, runs its query in a read-only transaction, and says when the password of the account is about to expire.
- RabbitMQ, Kafka and MQTT monitors can send a message and receive it with `roundtrip=yes`: RabbitMQ through a temporary queue of the check's own, Kafka and MQTT through `topic=`. The time it took can be judged (`crit="roundtrip > 500ms"`). Only administrators may set it.
- MQTT monitors can wait for a message on a `topic=` and judge it: a `keyword=`, a value at `json-path=`, or a number with `warn=` and `crit=`.
- Import from Uptime Kuma brings over MongoDB, SQL Server, Kafka, RabbitMQ, MQTT, WebSocket, RADIUS, Steam, Minecraft, system service and manual monitors, which were left out; SMTP and Tailscale monitors become checks of their own kind instead of a TCP and a ping check; SNMP monitors keep their OID and comparison; MQTT monitors keep their topic and what the message must hold, Kafka monitors write their message, and MongoDB monitors run their command when it is one that reads. In the test data of versions 1.23 and 2.0 this is 36 instead of 30 and 40 instead of 32 monitors.
- `role=primary` and `role=replica` for PostgreSQL and MySQL: the check fails when the server has the other part (after a failover, say), and when a replica no longer receives or applies the changes of its primary, with the reason the server gives.
- `cluster=` for Kafka and Oracle names the other nodes of a cluster. A Kafka monitor then judges the cluster: another broker answers for one that is gone, which is degraded and named, not down. An Oracle monitor of a cluster's address (a RAC SCAN address) signs in at the node the listener sends it to; it could only report that as a failure. The account goes to the addresses named and to no other. An import from Uptime Kuma fills it with the further brokers of a Kafka monitor; only the first was taken over.
- `DOMAIN` monitors reach the registry through `HTTPS_PROXY` (respecting `NO_PROXY`), or through the monitor's own `proxy=` (`http://`, `https://` or `socks5://`); `proxy=none` goes without. A server that can only get out through a proxy could reach neither RDAP nor WHOIS.
- `GET /api/v1/monitor_schema` describes every option of every monitor type: kind, limits, choices, default, dependencies.

**Fixed**
- Notifications: a message that was shortened could become one the service refuses.
  - The limit of a whole request is counted as the text travels. With quotes, `&` or `<` in the names of a long list, Bark, Pushy, Gorush and HeyOnCall got more than they take (up to 12.9 KB of 10 KB).
  - `{{trunc 130 .Title}}` cut the escaping of a quote or a line break in half, so that the request was no JSON: Jira Service Management and WxPusher were concerned, and templates of one's own. It also returned one character more than asked, 131 of the 130 that Jira Service Management takes. All text functions of a template now work on the value.
  - Bitrix24 gets the message in the body of the request; in Chinese it made an address of 14 KB. For CallMeBot, which takes an address only, it is kept to 6 KB.
  - Text message services that are sent the title and what each site sees kept to their limit only up to about 20 sites. The list of the sites is shortened now, not the name of the monitor.
- Alibaba Cloud and Tencent Cloud text messages: a name longer than 20 characters was sent with 21, and one that is an address (`www.example.com`, `10.0.0.5`) or holds an emoji as it is. Alibaba Cloud refuses such variables, and with them the message. A variable now has 1 to 35 characters without emoji, and an address in it reads `www-example-com`.
- `SMTP`, `WEBSOCKET`, `MQTT` and `AMQP` monitors with `tls=yes` and no port asked the plain port, which cannot answer a TLS handshake, so the check always failed. They ask the port of the service over TLS: 465, 443, 8883 and 5671. The form shows the port that applies.
- Cluster: when hundreds of monitors failed at once, every alert read the results of the other sites at the same time and took all connections to the database; the checks waited for one, and the console for the checks. What the checks write has a connection of its own. The longest wait for the overview, with 2000 monitors on each of three sites failing together, went from 12 to 3 seconds.
- Cluster: the monitor list read what the sites saw of each monitor one by one. With 2000 monitors on three sites it took 2.4 seconds, and 19 seconds while all of them were failing; it takes 0.3 seconds.
- With thousands of monitors the console did not answer for some time after the start and after every change of the configuration: 12 seconds with 5000 monitors, a hundredth of that with 500. The overview answers in 0.1 seconds.
- While another program held the database locked, every result of a check still waited for it, up to ten seconds each: the checks stood still, and so did the console. The last result of each monitor is now noted in memory and written with the next batch. With the database locked for 25 seconds the checks go on, the overview answers in under 15 ms, and all results are written afterwards.
- When thousands of monitors failed in the same moment, going through the alerts that were held back took most of the time, and checks were skipped. 5000 monitors on 250 machines that all fail are now all judged, with their problems opened, within 15 seconds; it was one in ten.
- Gotify, Pushover and Techulus: a recovery came with the priority of an alarm. It is of normal priority.
- A node of a Redis Cluster that had lost the majority of its masters, and so refused every command, was reported as healthy because it answers `PING`. So were a Redis replica cut off from its master (`role=replica`), a Sentinel that knew the master was down, a MongoDB replica set without a primary, and a MongoDB member that was still starting or recovering. Found with real clusters whose members were stopped one after the other.
- **Check now** and **Test now** signed in with a refused password every time they were pressed, which could lock the account: Oracle locks after ten refusals. They sign in once more before the wait of `probe.login-retry` is over, and a refusal counts like any other.
- An operator could not change even the title of a monitor whose credential is stored encrypted. Title, description, tags, group, timing, limits and alerts are theirs to change again; what the check does and with what stays with administrators, and the form says so.
- Cluster: a password typed into a monitor of a site's own configuration was stored under a name that a monitor of the same name on the master also gave, and the copy of the master's secrets replaced it. The name now carries a mark of the installation.
- `query=` for MySQL and MariaDB accepted a comment that the server runs, such as `/*!50000INTO OUTFILE …*/`, and a locking read whose words were set apart by a comment (`FOR/**/UPDATE`). Only an administrator may set a query; both are refused now, and so is SQL Server's `REPEATABLEREAD` hint.
- `POST /api/v1/incidents/bulk` answered 200 to an unknown action when it had nothing to act on, and left out the problems the caller may not act on without a word. It answers 400, and names them under `failed`.
- The notice that a configuration is past the number of monitors or nodes was a line of English in every language, with a line number that meant nothing.
- Error messages named the missing thing in English inside a sentence of another language ("找不到 monitor"). The Traditional Chinese error messages still used mainland words (短信, 渠道, 服務器, 隻讀); they use the Taiwan ones now.
- A public status page without monitors and announcements was blank; it says that there are none. The wall screen split a long word of a name in the middle; the name is smaller instead. The monitor list cut the port off an address at 1440px.
- An SNMP monitor with `user=`, `auth=` or `priv=` but without `version=3` was read as SNMPv2c, and the account was not used, without a word. It is refused, as are `retry=0` (at least 500ms) and an unknown `field=` of a RabbitMQ monitor without a queue. An option that needs another one is refused in the language of the console and names the other.
- An address with a character no host name has, such as `https://a.com,`, was accepted and then always down. It is refused.
- Reading 200 quick-add lines with 3000 monitors configured took 6.6 seconds; it takes 0.07.
- New Relic drops an event whose text is longer than 4096 characters and still answers that all is well, so an alert about a machine with hundreds of services was lost. The text is kept within the limit. For Flashduty and GitLab, which cut a longer text themselves, the message ends with how many lines are missing.
- Webex, Threema, Pushy, gorush and LINE count the length of a message in bytes or UTF-16 units and refuse a longer one; it was kept to that number of characters, so a long alert in Chinese, Russian or another script beyond ASCII did not arrive.
- Notifery (2048 characters), GoAlert, HeyOnCall and Squadcast name a longest text that was not kept to. Services that name none get at most 4000 characters, a title of 250: a long alert that is cut arrives, one that is refused does not. Mail, Zapier, n8n and PagerDuty get the whole.
- An alert that is cut lists fewer services and keeps what follows the list: since when, what the other sites see, and the link to the rest. These were cut off first.
- Services of one machine that failed again shortly after a recovery were not one message: the first was told alone, and the message about the machine half a minute later named it once more; their recoveries came in two parts. They are one message again. A service that was told alone before the others failed joins the message of its machine, and services that open and close incidents keep one incident for it.
- Cluster: a recovery listed the other sites as down, with what they had seen before the service was back, and did not say so. The message says how long before the recovery a site looked (`site-2 ✗ 2/2 (19s before the recovery)`), and webhooks carry `before` and `before_ms` for each site and `recovery` for the whole. For a machine that failed again, what the sites saw was compared with the start of the first failure and so read "checked after the failure" where it was from before.
- Cluster: the path map on the overview of a member called that member the master. The member is "this machine", and the master is named where it is.
- The path diagram of a monitor showed the gateway on the way to targets on this machine or its own network, which are not reached through it.
- The latency graph showed only the time that had data, so a range of 24 hours could show half a minute; it shows the whole range now.
- A service that flapped until the notices of its incident were used up (three by default) and then stayed down was silent from then on, and the last message it had sent said it had recovered. The same after an acknowledgement. It is told again now once it has stayed down for 5 minutes.
- The command in the README that checks a download's signature accepted only one of the two accounts that publish releases, so files from the other failed it. It accepts both, and the README names both addresses.
- The manual did not mention twenty options, `accept-from=`, `allow-metadata=`, `qtype=` and `rdap=` among them. A test keeps it complete.
- A MySQL or MariaDB server whose cluster had lost its majority was reported as healthy: a Galera node lets clients in and answers a ping but refuses every statement on a table, and the primary of a replication group says it takes writes while every write waits without end. Both fail now, with what the cluster says. Found with real clusters of three whose members were stopped.
- `role=replica` for MySQL reported a healthy member of a replication group, a replica with named connections (MariaDB) and a replica of several servers as down, and overlooked a broken second connection; `role=primary` reported the primary as read-only on MariaDB 12 and later, where `read_only` is a word.
- `query=` for PostgreSQL never worked through PgBouncer, which refuses the start parameters it was sent with. The statement now runs in a transaction that cannot write and has a limit, and leaves nothing on the connection for the next client.
- A RabbitMQ cluster without a majority made `roundtrip=yes` end in "no reply in time"; the result says what that means.
- A new installation adds the ping monitors for its gateway and for 8.8.8.8 only once these have answered. Where ping is blocked, or 8.8.8.8 cannot be reached, the console began with a fault about a monitor nobody had set up.
- The first steps counted "who receives alerts" as done as soon as the first monitor was added. It is asked for once a channel writes to people.
- Translations: help texts of six monitor options were still in an older English wording in thirteen languages, and the announcement, Markdown, threshold and Let's Encrypt hints were out of date in most of them (Japanese said announcements are plain text); they now say what the English says, in Arabic, Urdu, Hindi and Bengali too. Traditional Chinese used mainland words and character forms throughout (服務器, 網絡, 默認, 爲, 裏); it now uses the Taiwan ones (伺服器, 網路, 預設, 為, 裡). Japanese called silencing an incident and muting a monitor both ミュート; silence is now サイレンス. Spanish addressed the reader as tú in some texts and as usted in most; it is usted throughout now, as in the AWS and Microsoft consoles. Portuguese mixed European and Brazilian words (ficheiro and arquivo, utilizador and usuário, ecrã and tela); it is Brazilian Portuguese throughout, as in the AWS, Google Cloud and Microsoft consoles. Korean had two words for monitoring, region and silence, and called maintenance and a check both 점검; it now keeps one word for each. Tests catch an untranslated older English text, mainland forms in Traditional Chinese, tú in Spanish, European words in Portuguese, the mixed Korean words, and Urdu and Arabic letter forms in each other's catalog.
- macOS: the README and the manual describe the first start on macOS 15 and later, where right-click › Open no longer passes Gatekeeper (System Settings › Privacy & Security › Open Anyway does), and say that an archive fetched with `curl` or `wget` is not blocked.
- `ORACLE` monitors with `tls=yes` never worked against a real server: Oracle begins the encryption a second time in the middle of the connection, and the check reported "bad record MAC". Verified against 23ai, with the certificate checked.
- A Kafka broker that was restarted was reported as down by `roundtrip=yes` for some minutes, until the cluster handed partitions back to it. It is degraded, and the result says that no message was sent. Found with a real cluster of three brokers.
- A domain that is not registered, or no longer, was UNKNOWN and raised no alarm. When the registry says that it does not know the name, the check fails.
- A `DOMAIN` monitor whose proxy refuses its user and password says so, instead of "HTTP 407".
- "Oracle takes no more connections" (ORA-12516, ORA-12520) also stood for a listener that cannot reach its database. The text names both.
- A page chosen while the console was still starting was not shown: the address changed, the first page stayed.
- Page styles: in Modern Dashboard and Chain Store the chosen filter above a list was text in the colour of its background. In Craftsman Workshop the number of problems in the menu could hardly be read in forty of the forty-one colour themes, and some menu labels fell short of WCAG AA. Ten pages in every style and theme are now measured in a browser on every change.
- While another program held the database locked (a backup, an open shell), each write of the monitoring loop waited a second of its own, so a larger failure stopped all checks for up to a minute. The loop waits once and writes the rest when the lock is gone.
- Checks that time out, with a timeout longer than `retry=`, were counted as checks the host could not start in time, and could raise "Host overloaded".
- Cluster: when another machine became the master, the address of every PUSH monitor changed. The jobs got a 404, and after one period all these monitors were down. The address is now the same on every machine and stays through a takeover, and a push that arrives at any machine is handed on to the one that judges the monitor.
- Cluster: a takeover left the subscribers and the announcements of the status pages behind.
- Cluster: the members wrote their messages in their own language, English unless set otherwise, so one outage was told in two languages on the same channel. They follow the master's, unless a language is chosen on the member.
- PUSH monitors in a site's own configuration had no address, so they were always overdue.
- An outage that ended while its alert was still on its way (a slow mail server, a second try) was announced and never called off: nobody heard that the service was back. The recovery now follows the alert.
- A standby that could not take over (a damaged copy, less than 256 MB of free space) ended at every start and watched nothing. It now goes on as a member and says why.
- A member with less than 256 MB of free space did not follow the configuration, and a new one checked nothing at all, while the master called it unreachable. The state of a cluster needs about 8 MB, and the master names the reason.
- Outages that began or ended while the disk was full were missing from the history, or came back as open after a restart. They are written as soon as there is room.
- `change=` with `compare=7d` lost its reference at every restart and judged nothing for a week, because only a day of values was kept. Values are kept for as long as each rule needs them. Monitors with `warn=` and `crit=` only no longer write every value to the database, which each member of a cluster copied as well (about 11 MB a day per 100 monitors at one check a minute).
- Times without an upper limit are refused outside a sensible range, naming the line: `degraded=`, `rtt=`, `max-offset=`, `period=`, `grace=`, `for=`, `compare=`, the times of a `POLICY`, `node-timeout=`, and the windows of a status page. A `period=` of a nanosecond or a `compare=` of ten years was accepted; very large numbers ran over into small ones. A policy takes at most 50 channels and 10 escalation steps, a status page 10 windows.
- Cluster: a node that had just joined could be reported as unreachable, because the others checked it only after a whole interval. `cluster.node-timeout` has to be at least twice `cluster.peer-interval`.
- The notice about an abnormal exit named no time when the program had run for less than half a minute.
- Cluster: one check, option or channel that a member does not know (its release is older than the master's, or a variable is not allowed there) made it refuse the whole configuration. It kept running the old one, the master showed it in sync, and after a restart it checked nothing. A member now sets aside only what it cannot read, shows why, tells the master, and the master opens a system incident. The last usable copy survives a restart, and such a member can take over as master.
- Cluster: a change made while a member was still copying the one before was not copied until the next periodic sync (5 minutes), and a member that came back after a while ran its old copy until then. Both follow at once, and the master shows the configuration a member runs instead of the one it was told about.
- Cluster: members copied `monitors.conf` as it lay on the master's disk, also when the master had refused it. They get the configuration the master runs.
- Cluster: the "Other version" mark in Run mode never appeared, because the master did not state its own version.
- A server whose port was taken at a start moved to the next free one for good and told nobody: the nodes of a cluster, push jobs and bookmarks lost it, although the console refuses to change the port of a master. It now keeps its port, answers on another one for the time being, opens a system incident, and returns by itself when the port is free.
- A monitor with a wrong password signed in again in every round, with every retry and on every machine of a cluster, until the service locked the account that the application uses as well (Oracle with its limit of ten: 34 seconds with three machines). For Oracle, SQL Server, MySQL, PostgreSQL, SMTP and SFTP each machine now signs in once and waits `probe.login-retry` (1 hour, doubling up to 24 hours) before it tries the same password again; a new password or Check now tries at once.
- Moving from one monitor's page to another's kept the first one's name and state on the page until the second had loaded, and for good when loading failed.
- Cluster: a member refused to change or delete the monitors of its own site from their page, although they belong to that site; only the text under Run mode worked. The pages of the shared monitors no longer offer to edit or delete them there.
- The text of a system incident stood twice in the list of problems.
- A takeover failed when the configuration used a variable allowed with `--allow-env`.
- `ORACLE` monitors reported a healthy database as down: the request they sent was turned down by the listeners of Oracle 11.2, 21c and 23ai, and a listener that asks for the request again, as most do, was not answered. Each check also left `TNS-12592` and `ORA-609` in the alert log of the database; it now leaves nothing. Checked against all three, and against 23ai in CI. A refusal now says what it means: no such service, no more connections, or an instance that is starting.
- A TCP monitor with `proto=postgres` or `proto=mysql` and a `query=` could be added by users who are not administrators; the rule for SQL queries covered only the types POSTGRES and MYSQL.
- `SIP` and `STEAM` monitors on their usual port, and `DOMAIN` monitors, were labelled with depth L1 (a packet was delivered), although the check reads the whole reply of the protocol; they are L3.
- Importing two SNMP monitors of one device kept only the first, whatever they asked for.
- Thirteen services report a refused message under HTTP 200, which was recorded as delivered: CallMeBot, Cellsynt, EgoSMS, SerwerSMS, seven.io, Signalgrid, SMSC, SmsManager, SMSPLANET, Stackfield, VK, Vonage and YZJ. Their answers are now read as documented; so are those of Apprise, BearSMS, Dooray, Gorush, Infobip, Milky, OneBot, SMSEagle, Splunk On-Call and Unifonic. A preset with a success field no longer takes an answer without that field as a success.
- GoAlert: all incidents shared one deduplication key, so a second incident was merged into the first.
- VK: several alerts to one chat in the same second carried the same `random_id`, by which VK discards repeated messages.
- A problem that opens again is logged as critical, not as information.
- RADIUS and SFTP monitors could not be created from the visible fields of the form: the shared secret and the user name are now fields of their own.
- The monitor list on a phone did not show the names of the monitors.
- In right-to-left languages the labels of the path map were drawn over its pictures.
- A refused configuration is reported by its first error. It was reported by its first diagnostic, which could be a warning about another monitor; past a monitor or node limit, such a warning also turned the 402 answer into a 400.
- The help for `accept-from` suggested the value `any`, which is refused; the values are `connected`, `same-ip` and `any-port`.
- The description of SNMP monitors stated that version 3 supports discovery only.

**Security**
- A monitor of a site's own configuration could be changed, through its page or `PUT /api/v1/monitors/{name}`, without the rules that hold for shared monitors: a caller who is not an administrator, such as an API token with write, could make it send a saved `${secret:…}` to an address of their choosing, aim it at this machine itself or a cloud metadata address, run an SQL query or write a message into a broker. Such an edit is judged by the same rules now.
- **Test now** (`POST /api/v1/probe`) let a non-administrator run once what only an administrator may save: an SQL query, a MongoDB collection, filter or command, and `roundtrip=` or `message=` on AMQP, Kafka and MQTT. It is refused now.
- A password, key, community, bearer or basic credential, a proxy password or a credential header written in the record itself (not as `${secret:…}`) was kept in a check's result when the service sent it back, as a Redis refusal that quotes the command or an HTTP error page that echoes an API key do. It is replaced by `***` now, like the values of secrets. A Redis reply to AUTH that is neither a refusal nor OK is a protocol error, not a refused login.

## v3.9.47 — 2026-12-23

**Changed**
- No Docker image is published for now: the image-publishing workflow is removed, and the README, manual and `compose.yaml` build the image locally from source instead of pulling one. The Dockerfile and compose file stay for self-builds.

## v3.9.46 — 2026-12-23

**Fixed**
- Webhook alerts in a cluster now always name every site's state, like every other channel. A webhook with a custom `body=` that never mentions `{{.Body}}`, `{{.Text}}` or `{{.ObservationsText}}` gains `observations` and `observations_text` fields (JSON), an `observations_text` field (form), or the line at the end (text); title-only SMS presets name the sites in the title. A body that already carries the sites is sent exactly as written.
- Branding is registered-only again, as its Buy me a coffee page says: the product name, logo, browser icon and status page footer can be previewed unregistered but not kept, and a stored brand waits unused until registration. v3.9.39 had opened it by mistake.

## v3.9.45 — 2026-12-23

**Changed**
- Monitor detail: the site names in "Observations by site" are plain status, like the monitor list chips; they no longer link to a node's sign-in page (the ↗ is gone).
- Monitors list and monitor detail read one step larger. The monitor name is 18px bold in the list (24px on the detail page), larger than the site pills, whose text is 12px.
- Multi-node site observations are solid pills in each theme's own ink, one pill per site, in the monitor list and on the detail page: deep ink with light text in light themes, light ink with dark text in dark themes, across all 19 themes. The check type tag (HTTP, TCP, PING) is a neutral outline so it belongs to the monitor.

## v3.9.44 — 2026-12-22

**Changed**
- The fault-location path map is now the first card on the Overview, above the headline counts: where a failure is comes before everything else.

## v3.9.43 — 2026-12-22

**Changed**
- Monitor list site chips are plain status again: clicking a chip no longer jumps to that node's sign-in page (the row opens the monitor detail; the detail table still links to the node).
- Alerts in a cluster always name every site's state for the monitor (for example `chiba ✓, osa ✗, unagikuma ✓`), on every channel: a connected member's alerts fetch the other sites too, a channel template that never mentions `{{.ObservationsText}}` still carries the line once, and the short/SMS template presets include it.
- The seeded lan-gateway and internet-gateway monitors are site-local: each node seeds its own, for its own gateway, instead of the master's copies syncing to followers. Seeded copies already in the shared configuration move to the master's site-local zone and are deleted from the shared file, so followers drop them on sync and seed their own.

## v3.9.42 — 2026-12-22

**Changed**
- Docker is one line: no NET_RAW needed, restart policy in the examples, HTTPS by default, the setup token shown once in `docker logs` on first run, compose presets time zone and volume, upgrade and bind-mount notes in the README, one image name (ghcr.io/route66traffic66-star/unagikuma), and UNAGIKUMA_LISTEN is honoured instead of being overridden by the entrypoint.

## v3.9.41 — 2026-12-22

**Fixed**
- Monitor list status sorting now counts each site's observation: a monitor that is fine here but failing or silent at one or two nodes sorts with the problems (more failing nodes first) instead of with the healthy rows.
- Turning HTTPS off no longer strands sign-in: plain HTTP uses its own session cookie name, so the Secure cookie from an HTTPS visit cannot block it (which looked like a wrong password).
- Fresh installations redirect plain HTTP to the self-signed HTTPS console by default, and choosing any HTTPS mode in Settings turns the redirect on; it can still be turned off.
- Behind a TLS-terminating (L7) proxy listed in --trusted-proxy, X-Forwarded-Proto: https is honoured for the redirect and the Secure cookie, so sign-in does not loop; untrusted senders are ignored, and L4 passthrough keeps working as direct HTTPS.
- Node names in the monitor list and detail link to that node's own sign-in page in a new tab (↗) when its address is known.
- Docker: multi-arch (amd64/arm64) images publish to GHCR on release, with compose.yaml and a healthcheck; the image build pins GOAMD64=v1.
- The HTTP monitor type is labelled HTTP(S) everywhere, since https:// targets and certificate expiry were already supported.

## v3.9.40 — 2026-12-22

**Fixed**
- Heartbeats: naming more than 500 monitors explicitly is now a clear 400 instead of silently returning only the first 500; the implicit all-monitors form stays capped at 500.
- The OpenAPI heartbeats schema describes the per-monitor map it actually returns.
- Check now on a large selection checks every ticked monitor (10 at a time) instead of only the first 50, and the summary counts failures instead of swallowing them.
- Hardened cached ACME certificate lookup. Unknown or missing SNI still gets the first configured domain certificate by default; the new strict SNI option (off by default) refuses such handshakes instead.

## v3.9.39 — 2026-12-22

**Changed**
- Sponsorship model: free use now covers 500 monitors (a cluster: 500 shared plus 50 of each site's own), 5 administrator accounts and 3 nodes, and branding (name, logo and status page footer) is free. Account roles, the audit log and automatic ACME certificates are registered-only and hidden until registration; colour themes and extra styles still need registration to keep. Ask the author for a registration code to unlock larger limits.

## v3.9.38 — 2026-12-21

**Changed**

- Releases no longer need a macOS runner: CI runs the Windows tests and vets the darwin build on Linux, and the macOS archives are cross-compiled there as before. A billing or spending-limit block on macOS runners can no longer stop a release.

## v3.9.37 — 2026-12-21

**Fixed**

- A monitor paused at one site now shows as paused at the other sites instead of going stale, and a check that was already running when it was paused can no longer overwrite the paused state.
- Pending alerts restored after a restart carry their sites' observations again, and alert digests no longer wait on observation lookups in the engine loop.
- The master shares its licence state with cluster members, kept in memory only on each member and cleared when it leaves; licence changes, including limit-only changes, reach members and re-evaluate their limits.
- A replica in a cluster of three or more nodes shows the cluster layout and lists the master.
- Notification templates gain `ObservationsText`, with paused sites marked.
- Pressing Enter in the search box closes the hints.

## v3.9.36 — 2026-12-21

**Changed**

- A monitor row is two lines by default instead of wrapping only when squeezed: the name with its check type, group and target on the first line, and the site chips alone on the second line.
- The monitor-row chips are coloured by kind in every theme, light and dark: the sites that see the monitor wear the theme accent, the check type its second accent (squared, where the site chip is a pill), and the group stays neutral with a dashed border.

## v3.9.35 — 2026-12-20

**Fixed**

- Opening an incident report now keeps the Problems entry highlighted in the navigation, instead of leaving no entry highlighted.

## v3.9.34 — 2026-12-20

**Fixed**

- The HTTPS settings mark the automatic ACME certificate option as registered-only for unregistered installations, before the form is filled in instead of after saving fails.
- The registration page no longer claims everything else is free. In all sixteen languages it names the registered-only features: the audit log, keeping the sixteen colour themes and the extra styles, branding, and automatic ACME certificates.
- The manual's list of what a licence adds includes automatic ACME certificates.

**Changed**

- When a licence expires or is removed, an automatic ACME certificate already issued keeps serving until its own expiry, but it is not renewed while the installation is unregistered. Register again before it expires, or switch to a self-signed or uploaded certificate.

## v3.9.33 — 2026-12-19

**Fixed**

- The OpenAPI document describes installing a licence with the same `LicenseView` as reading it, `node_limit` included, instead of the bare licence state.
- The cluster-join refusal "already in a cluster" is translated in all fifteen non-English API message files; it no longer falls back to English.
- The shutdown log line states its reason: SIGTERM, SIGINT, a service stop, an internal restart, or an HTTP server error.
- CI and release workflows use current action majors (checkout/setup-go/setup-node/upload-artifact v7, Pages v5, cosign-installer v4) instead of the Node 20 based ones.

## v3.9.32 — 2026-12-19

Fixes from the v3.9.31 test round.

**Fixed**

- Importing the same monitors.conf again no longer duplicates a monitor whose policy was left out because its channels' secrets are missing here: the record written without `policy=` is recognised on the second import.
- The registration page states the free site-local monitor limit as 30, not 300, in all sixteen languages.
- The OpenAPI error-code enum includes `https_required`; installing a licence answers with the same view as reading it, `node_limit` included; joining a cluster from a server already in one says so instead of calling it the master.
- The managers' summary no longer says every service was fully available while problems are open, and its chart date labels are not clipped at the edges.
- The incident report title no longer doubles the `#` before the incident number.
- The atelier search box is wider, so its placeholder is not cut off; the manual's themes section no longer repeats itself.

## v3.9.31 — 2026-12-19

The closing items from the v3.9.30 review, and a few hardening fixes.

**Fixed**

- A push that looks up its token just before its URL is rotated, and reaches the monitor's seq/id record after the rotation, is refused like a push with an unknown token. The token is checked again while the record is held, so the old URL's `seq=` and `id=` can no longer be written into the new URL's record.
- While the system incident "A node of this cluster cannot be verified" is open, its detail follows the nodes: when another node refuses this master's proof, or a named node is verified again, the same incident is updated. No second incident is opened and no new notice is sent.
- `heartbeat_url` must be empty or an `http://` or `https://` URL with a host.
- On shutdown, the audit entries of refused pushes that are still being written finish before the store closes.

**Tests**

- `TestLocalOutageSendsOneSummary` sets `localnet.exit-windows=1` and runs its five cases in parallel; it takes about 6 seconds instead of about 80.
- Helpers used only by tests or only on Windows build only there; `deadcode ./...` lists `license.SingleKey` and `license.Sign`, which other packages' tests and the e2e binary use.
- The release checks require the systemd `CapabilityBoundingSet` to be exactly `CAP_NET_RAW CAP_NET_BIND_SERVICE`, and the Dockerfile build stage to use the Go version in `go.mod`.
- The headline test runs a copy of `tally.js` as `.mjs`, so Node no longer warns about the module type.

## v3.9.30 — 2026-12-18

Fixes from a three-machine cluster test and two outside reviews of v3.9.29, and the removal of the probe-only agent's last code.

**Fixed**

- A standby that takes over carries the master's licence (`license.json` and the installation number it was issued for). Before, a cluster registered on its master alone fell back to the free limits after a promotion: the new master refused its own three-node configuration, ran none of its monitors, and the other nodes could not connect to it.
- A standby looking at a peer known by its own identity kept that peer's refusal of its proof. A second look under the cluster CA failed at TLS and turned the refusal into "not there", so a standby cut off from the cluster could take a live master's place without `force`. That second look also filled the log with `tls: bad certificate`.
- A master that finds a node of its cluster answering but refusing its proof (another cluster key) opens a system incident, "A node of this cluster cannot be verified", and resolves it once the node is verified. It still does not step down on an answer it cannot verify; before, the split was silent.
- The one-time rejoin code a new master sends with its retire notice is used only by the node it is for. Another replaced master that hears the notice asks for an offer of its own, and a code the master refuses (used or expired) is not retried every 15 seconds.
- A push of the old URL still being handled when the URL is rotated can no longer write its `seq=` and `id=` back after the rotation cleared them. A failed write of them is tried again with the next event.
- A join that fails at its last step and cannot undo what it wrote says so in its error and the log, naming the node to remove from `monitors.conf`.
- The command line counts passwords and backup passphrases in characters, as the web page does: three Chinese characters are not eight.
- Redirects of an HTTP check drop `Authorization` and the monitor's own `header.` values when they leave the first origin: another host or port, a subdomain included, or HTTPS down to HTTP on the same host.
- With `proxy=`, `host=` names the TLS server of the first request only, as it already did without a proxy.
- `ping=` on a push call is refused unless it is a number of milliseconds from 0 to an hour (it took `NaN`, infinities and negative values); `msg=` is cut at a character boundary.
- Push calls with a token that is not known are limited per client network, before the lookup, as well as per token. The cluster's join and node requests and status page subscriptions are limited per network (a /64 for IPv6), as sign-ins are, not per address.
- The keyed request limits no longer empty every bucket when ten thousand keys fill them: the least recently used go. The sign-in lockout per account keeps the count of an account under attack when made-up names fill its table: single failures go first.
- A notification channel with `proxy=`, `ca-file=` or `insecure=` sent by a sender without a client of its own got a new transport, and its idle connections, for every message. The transports are reused, and their number is bounded.
- The remembered SNMP port and sensor indexes are bounded.
- Writing the audit entry of refused pushes no longer holds the counter while the database is busy.

**Removed**

- `unagikuma agent`, the probe-only agent, which since 2.2 only printed an error, with its emergency webhook (`--emergency-webhook`) and the `cluster.emergency-after` tunable, now refused as unknown. A node is a full server; a replica that loses its master opens its own incident.
- The agent install commands in the answer to adding a node or replacing its token.
- The migration of the first history tables (before 3.0.1), reading theme packs in backups made before 2.6.11, and the fallback to unscoped browser storage keys from before 3.0.1.
- Code nothing called: setting a pause in `monitors.conf` from code, redacting a whole configuration text, an unused stream handler, an unused password check, and the licence key encoding of the issuing side.
- The Traditional Chinese manual and the 2.2 upgrade guides. The manual is in English only.

**Docs**

- The manual's command line list has every command the program's help has (`fmt`, `import`, `service`, `device-link` and `promote` were missing); a test keeps the two the same.

## v3.9.29 — 2026-12-18

**Removed**

The last code that carried databases of old releases forward is gone; nothing in it was in use. The schema steps themselves are not touched.

- The one-time pass that gave the incidents, queue and history of a release from before per-site records their source site and epoch, and closed cluster verdicts that would otherwise have looked new. A database made by a current release already has them. Restoring a backup still starts a new epoch.
- Secrets and second-factor values sealed without the binding to their row (the format before v3.9.23) are no longer read or sealed again at start-up: such a value is refused, like one moved to another row. Values written by this release always carry the binding.
- The upgrade notes for 3.9.23 in the manual: the mixed-release warning for a cluster and the one-time re-sealing of secrets.

## v3.9.28 — 2026-12-18

**Added**

- HTTP checks decode deflate bodies (zlib and raw) before matching, and gzip bodies the transport did not decode; a body that does not decode fails the check.
- `max-redirects=` (0 to 10) sets how many redirects an HTTP check follows; one more fails it, and the check records how many it followed and where it ended.
- PING checks take value rules: `value=loss`, `value=jitter` or `value=rtt` with `warn=` and `crit=`, so loss and jitter can warn before they fail.
- `size=0` sends ping echo requests with no payload.
- `cookies=yes` keeps cookies across the requests of one HTTP check, by the usual path, Secure and expiry rules.
- DNS checks take `ttl-min=` and `ttl-max=` to bound the TTL of the answer, and `max-cname=` to limit how many aliases it may pass through.
- DOCKER checks take `health=yes` (the container must have a health check and pass it, with `start-grace=` after it starts) and `job=yes` for one-shot containers, which must exit 0 within `max-runtime=` and not be killed for memory.
- Plugin performance data is shown in the evidence with its unit as written (`ms`, `%`, `B`, `c`); `U` is shown as no value.
- `select=` on a metrics page takes several labels separated by commas, all of which must match: `select=vhost=/,queue=orders` reads one RabbitMQ queue.
- PUSH calls may carry `source=`, `seq=`, `id=`, `ts=` and `monitor=`: a call with a `seq=` not above its source's last one, or an `id=` already taken, is ignored, so retried and replayed calls count once (kept across restarts, cleared when the URL is rotated); with `max-age=` on the monitor an event older than that fails, and one more than 5 seconds ahead of the server's clock is UNKNOWN; a URL aimed at another monitor with `monitor=` is refused. Refused push calls are written to the audit log as `push.reject`, at most one entry a minute with counts. Calls without the new parameters work as before.
- `if-index=` picks an SNMP port by its index when more than one port has its name; the check fails if that index is gone or has another name.

**Removed**

The code that carried installations of old releases forward is gone; nothing in it was in use. Upgrades of the databases (the schema steps) are not touched.

- The old file names are no longer read or renamed: `monitors.bind`, `site-local.bind`, `site-local.conf` and the replica copy `master.bind`. The command-line tools look for `monitors.conf` only.
- Encrypted backups with the header of releases before v1.6, and archives that name their configuration `monitors.bind`, are no longer restored.
- The one-time rewrites of configuration files: the multi-site `PUSH` receiver scope and the check options a `PUSH` monitor once ignored (`warn=`, `crit=`). A file that still has them is refused, naming the line.
- On-call rotation options of a group channel (`rotate=`, `handoff=`, `start=`, `tz=`) are refused as unknown options; before, they were ignored with a warning.
- A cluster node that announces no capabilities is no longer assumed to run the first check types; it can run none until it announces its own.
- The start-up removal of the ACME contact address that releases before v3.9.23 stored, and the hash of that address kept in the code for it.
- The browser no longer reads the style name saved under the old `unagikuma.theme` key.
- Settings that were accepted and then did nothing since the cluster stopped voting are refused, naming the line: the `$QUORUM` directive, the monitor options `quorum=`, `on-insufficient=`, `on-node-loss=` and `partial-escalate=`, and the tunables `engine.partial-escalate`, `cluster.vote-grace` and `cluster.replica-after`. The post-incident report no longer prints a quorum.

**Fixed**

- A configuration saved, or a system notice raised, at the moment the engine starts is applied before the engine reads its configuration or through the engine, never at the same time.
- Lowering `probe.max-concurrency` or `probe.exec-concurrency` while checks run no longer lets more checks run than the new limit: no new check starts until fewer than the new limit are running.
- When several accounts are created at once, those past the account limit are refused before their passwords are hashed, so they are answered at once.
- Ping jitter is summed in whole nanoseconds, so a jitter of exactly a limit compares equal to it.
- A DNS answer through aliases must end in a record of the type asked: an alias with no target, or a loop of aliases, now fails instead of passing.
- A database `query=` must return exactly one row with a finite number (a boolean counts as 1 or 0). No row, several rows, NULL, text, NaN, a query the account may not run, or one naming a table, column, function or variable the server does not have is UNKNOWN instead of failing the check.
- A plugin killed at its timeout is UNKNOWN instead of CRITICAL.
- A metrics-page check whose `select=` matches series in more than one RabbitMQ vhost, matches nothing on the page, or names a field the page does not have is UNKNOWN instead of a sum or a failure.
- SNMP port rates are worked out on the whole 64-bit counter, so a rate stays exact above 2^53 bytes.
- An SNMP port or sensor name that more than one row has is UNKNOWN instead of the first one found.
- A value rule round with no rate to judge (a counter's first reading, a counter that went back, utilisation of a port with no speed) is UNKNOWN when `crit=` could fire, instead of passing the check.
- `host=` on an HTTP check changes the TLS server name of the first request only. A redirect to another HTTPS host is verified against that host's own name, not against the name meant for the first one. (With `proxy=` the name still applies to the connection to the proxy's target, as before.)
- The description of `cluster.emergency-after` said it had no effect. It does: it is how long an agent started with `--emergency` waits for the master before it tells that channel itself.
- The OpenAPI description of the audit log's `detail` allows the `check` and `type` entries that monitor changes record.

## v3.9.27 — 2026-12-18

v3.9.25 and v3.9.26 were not released; this release carries what they list.

**Fixed**

- An HTTP check fails when the response body cannot be read to its end (a cut connection, a gzip stream or chunked body that stops short), even if the expected text had already arrived. The status, peer and certificate details are kept; a timeout is reported as a timeout.
- A ping check no longer reports a loss above `loss=30%` when exactly 6 of 20 packets are lost: loss is the count of missing replies over the count sent, not `1` minus a rounded ratio.

## v3.9.26 — 2026-12-18

**Fixed**

- Writing a record under a name that two records of the file share is refused, naming the name, and changes nothing; before, one of the two was picked and rewritten. (A file with a repeated name does not load, so this only met a hand-edited file; the fuzz smoke of the release check found it by chance and failed a build.)

## v3.9.25 — 2026-12-17

v3.9.24 was tagged but its release build failed before any file was published; this release carries everything in it and the fix below.

**Fixed**

- A manual promote looks at each peer once to find a master and a peer that refuses the proof (v3.9.24 looked twice, which on a peer that hangs added three seconds and could outlast a client's wait).

## v3.9.24 — 2026-12-17

Fixes from an outside review of v3.9.23, and a half-joined node that a failed join left behind.

**Fixed**

- A notification that was kept in memory while the database was busy could be written back over its newer state: after the next flush every such notification was `pending` again, and a restart sent all of them a second time. The kept copy is now dropped when a newer state is saved, and a retry never writes a copy that was replaced meanwhile (both are checked under the write lock).
- Passwords and backup passphrases are counted in characters, as the screens say ("at least 8 characters"): three Chinese characters or four emoji used to pass, because the length was counted in bytes. The forms count the same way.
- The check that stops two machines from both becoming master no longer reads a peer that refuses it as "offline". A member whose clock is more than two minutes off is told the other side's time and signs once for it. A peer that answers but still refuses the proof (another key, another release) stops a manual promote with a message naming it; a forced promote still goes ahead.
- Turning off two-factor sign-in removes the second factor and its recovery codes in one transaction, never one without the other.
- A join that failed after the node was recorded (the token could not be made) leaves nothing behind: the node, its imported names and the code are released, and the same code works again.
- Limits that come from a licence say so: "this licence allows up to N nodes / accounts / monitors" instead of the wording for the free edition.
- The Nodes card counts every row it shows, as the top bar does ("5/5 online").
- A comment in the configuration builder no longer names the removed host-list import.

**Tests**

- The release script's pin of the baseline amd64 level (`GOAMD64=v1`) is checked by a test.

## v3.9.23 — 2026-12-17

A security and polish release: it closes the findings of an outside audit of v3.9.19 that v3.9.21 had left open. Upgrade the members of a cluster together (see the note under **Security**).

**Security**

- `GET /api/v1/agent/reach`, the question members ask each other before a standby may take over, answers only members: the request carries a signature made from a key the master hands every member over the cluster channel, and anyone else gets 401. It used to list the cluster's members to any caller who could reach the port. The key is made once by the master and kept in its settings; every member keeps the one it is given, so a standby that takes over uses the same key and a restarted old master is still understood. While a cluster runs different releases the check shows less than it should, so upgrade all its members promptly.
- A check run by hand (**Check now**) stays inside the sections of the account that asks. An operator limited to some areas could run a monitor of another area.
- Quick add no longer reveals monitors of other groups: its duplicate and name-clash answers only name monitors the account may see.
- The brand image preview is for administrators; it fetched a picture from an address for any signed-in account.
- `X-Forwarded-Proto` is believed only from the reverse proxy named by `--trusted-proxy`; before, any client could make the server treat a plain connection as HTTPS (secure cookies, HSTS). HSTS is sent only on a connection that really is HTTPS.
- Encrypted secrets and two-factor secrets are bound to their own name: AES-GCM now authenticates the name (`secret/value/<name>`, `2fa/<account>`) with the ciphertext, so a sealed value copied onto another row no longer opens. Stored values are re-sealed once at the first start; the backup kept beside the data (`core.db.bak-<schema>`) is the way back to an older release.
- The ACME contact address is no longer prefilled with a default: nothing is sent to the certificate authority unless you enter one. An address an older release stored for you is removed from the saved settings at the first start (only that one; an address you entered stays). A test now fails the build if a personal address is shipped anywhere in the repository.

**Fixed**

- Housekeeping of old rows (events, check results, audit entries, sessions, acknowledgements) runs on new indexes in small batches, sized to the speed of the disk so that one takes about 20 milliseconds, and lets the checks write in between. On a large database it held the write lock for seconds.
- A standby's hand-over timer no longer outlives the program: stopping the server stops it, and nothing starts it after the stop.
- A change of the brand (name, logo, icon, default style or colour) reaches the other open windows at once; the browser tab icon and the logo no longer need a reload, and a replaced picture is not served from the browser's cache.
- Dialogs, the monitor drawer and the search palette (Ctrl+K) take the keyboard: focus goes into them, Tab stays inside, Escape closes only the top one and focus returns to where it was. The dialog is named for screen readers. The menu marks the page you are on (`aria-current`), and the honeycomb on the overview can be reached and opened with the keyboard.
- Right-to-left languages: the three registered styles mirror their side decorations (shadows, edge bars, index tabs, rounded corners, gradients); a test keeps new styles honest. The tuning descriptions in Settings, the search palette and the editor's field labels use their Chinese texts for Traditional Chinese too (they only did for Simplified).
- The static demo reports its live feed as connected, and its notice sits at the bottom instead of covering the top bar of Craftsman Workshop.
- Settings: leftover HTTPS-form code in the general and audit tabs is gone.

**API**

- OpenAPI: `PUT /api/v1/ssl` documents its body and the CSRF header; `POST /api/v1/session`, `POST /api/v1/setup` and `PUT /api/v1/ssl` document the `426 https_required` answer; `POST /api/v1/import/{source}` documents `target`, the raw and multipart bodies and their size limits.
- `GET /api/v1/brand` returns `rev`, a short fingerprint of the brand that changes when it does.

**Delivery**

- The systemd units reload with `systemctl reload` (`SIGHUP`), restart after 5 seconds, allow 65,536 open files and run with a read-only system, no home directories, no new privileges and only the two capabilities they need (`CAP_NET_RAW`, `CAP_NET_BIND_SERVICE`).
- A multi-stage `Dockerfile` (unprivileged user, `/data` volume, health check) and `.dockerignore`.
- CI runs `make fuzz` for 5 seconds per parser.

## v3.9.22 — 2026-12-17

**Changed**

- The amd64 release archives are built explicitly for the baseline x86-64 instruction set (`GOAMD64=v1` pinned in `scripts/dist.sh`), so they run on any x86-64 machine, including older CPUs and virtual machines without newer instruction sets, whatever the build environment is set to.

## v3.9.21 — 2026-12-17

**Changed**

- The time machine goes straight to its moment: the event log scrolls the marked row to the middle of the view, lights it (a stronger fill, a bar at its start, a short glow) and labels it "This moment". Before, it was marked somewhere below the newer events and had to be found by scrolling.

**Removed**

- The Quiet style. An installation or account that chose it shows Classic.

**Fixed**

- Picking the installation's colour theme under Style and branding shows it. When the administrator's account had a colour of its own (one click of the palette button keeps one), the pick was saved but the page did not change, so registered colours looked impossible to switch. The pick now drops the account's own colour.
- Stopping or restarting the server with console pages open takes milliseconds: the live update streams are closed first. Each open page held the stop for the full 10 seconds.
- Writes from the checking loop (monitor states, incidents, their audit entries) give up after about a second when another program holds the database (a backup tool, an `sqlite3` shell) and keep the data to write later. They waited up to 10 seconds, and the checks with them.
- Changing `engine.concurrency` while checks are running no longer leaves the engine unable to stop: a check returns its slot to the limit it started under.
- `/healthz` while the engine does not answer: requests at the same time share one question to the engine instead of leaving one waiting goroutine each, and a client that hangs up stops waiting.
- `/metrics` lists each metric family's samples together, as the text format requires; the monitor gauges were interleaved by monitor.
- `GET /api/v1/events` refuses a `type` list of more than 20 types with 400, and stops its query when the client goes away.
- Maintenance windows: an operator limited to some areas or groups can no longer overwrite or delete a window that selects no monitor yet (for example a tag nobody uses); only an unrestricted account can. Their own windows work as before.
- The cloud metadata guard also covers the container credential addresses: `169.254.170.2` (ECS), `169.254.170.23` and `fd00:ec2::23` (EKS Pod Identity). The rest of the link-local range stays checkable.
- Redirect to HTTPS: the redirect keeps the address the browser used and its port, and is not cached; a request whose `Host` is not a plain host name or address is refused with 400 instead of being sent there. Signing in and the first-run setup over plain HTTP are no longer let through because they carry a bearer token.
- The files a cluster hands authority over with (handover, promotion, standby state, peer list, agent membership) are written whole: to a temporary file that reaches the disk, then renamed. A crash or a full disk part-way left them half written. They are readable only by the server's user.
- Restoring a backup when `monitors.conf` is on another disk than the data directory: it is copied instead of renamed, which failed. On Windows too (another volume), where the original is closed before it is removed.
- Restoring a backup taken without history keeps the current `history.db` only when it belongs to the restored database (an older backup of this server). The history of another server, or of monitors added since the backup, is moved to `restore-before-<date>` with the other replaced files instead of showing under other monitors.
- The account window opens above everything in every style. It sat inside the side menu: its title row was under the top bar, and in Modern Dashboard it did not show at all. In Craftsman Workshop the search (Ctrl+K) and every dialog are above the top bar and the menus too.
- Signing out leaves nothing of the account's colours on the sign-in page, neither its theme (also after a reload) nor one previewed in the tab.
- Several changes sent at once after the session's security token changed (another tab signed in) are all sent again with the new token; only the first was. An upload or download that finds the session gone signs the page out like any other request.
- The time machine no longer marks a row of the list it was opened from: right after the filters change, the previous answer is still on screen for a moment, and it was marked and scrolled to. A stray "0" under the event list (no next page) is gone.
- The time machine does not reload while new events arrive: the moment it shows does not change.

## v3.9.20 — 2026-12-17

**Fixed**

- The time machine marks the event at the moment it opened at. With more than 100 events in the hour after that moment, it marked the oldest row of the first page, up to an hour off; it now reads the next pages (newest first, up to ten) until the rows reach the moment. A window moved off the moment (two hours earlier or later) marks nothing, and a row read again when new events arrive is shown once.
- The event search box counts its 64 characters as the server and the API document do: code points, without the spaces around the text. It stopped at 32 emoji, and counted surrounding spaces.
- The same for the brand name (40), the status page footer (120) and an announcement's title (200): an emoji counts as one character, as on the server, instead of two.

## v3.9.19 — 2026-12-17

**Fixed**

- After registering in the console, every colour theme can be kept for the account straight away: the account picker no longer offers them as previews only until the page is reloaded. The edition label and the registered styles refresh at the same time.
- The search box on the Events page works: it searches monitor names and event text as one types (no Enter needed), up to 64 characters, and no longer shows "Monitor" as its placeholder.
- An uploaded logo is drawn at full size in the Modern Dashboard, Chain Store, Craftsman Workshop and Quiet styles, not only in the classic one. A wide logo (a word mark) keeps its shape instead of being shrunk into a square or round box: in Modern Dashboard and Craftsman Workshop it sits on one line with the name, in the narrow sidebars of Chain Store and Quiet it has a row of its own.

**Added**

- Time machine: every alert listed under "Alerts not sent" on the overview (notification limit reached, held during a local network outage, grouped into a summary) has a Time machine button. It opens the event log at that moment for that monitor, an hour either side, marks the event closest to it, steps an hour earlier or later, and returns to now.
- `GET /api/v1/events` takes `q` (monitor name or event text, at most 64 characters) and `since` / `until` (RFC 3339 times); a bad value is refused with 400 naming the parameter.

## v3.9.18 — 2026-12-16

**Changed**

- Colour switching moved off the logo: a small palette button beside the name cycles light, Country and dark; the logo goes home.
- The default palette and the Matcha theme swapped colours: the console now opens in Matcha, and the Matcha theme carries the old default green.
- Style and branding: the name and status page footer save when the field loses focus; the Save button is gone. Once registered, the tab is named "Style and branding" instead of "Buy me a coffee".

## v3.9.17 — 2026-12-16

**Changed**

- Code comments and this changelog are English only. Localized interface strings, language packs and test data that exercises non-English handling are unchanged.

## v3.9.16 — 2026-12-16

**Fixed**

- A write whose session CSRF token went stale (another tab signed in again, the server restarted) no longer fails for good: the refusal carries the new `csrf_invalid` code, and the web UI refreshes the token and sends the request once more. Other refusals are never replayed. Import, backup and licence upload take the same path.
- Reaching the sign-in or setup form over plain HTTP when the console requires HTTPS now shows the HTTPS banner with the way over, instead of a raw error or an error page whose retry could only fail the same way.
- In the atelier style the monitor list's sticky header keeps its background, so rows scrolling under it no longer show through.

## v3.9.15 — 2026-12-15

**Changed**

- Nagios import in the web UI takes the object files together: add them in batches or by dropping them, remove any before previewing, and every diagnostic names its file and line. Adding the same file twice counts once; two files defining the same host, service, command, group, contact, time period or template are refused with both locations named; a missing template is a preview warning; a selection that yields nothing cannot be applied. A host naming a hostgroup that has no block of its own still expands to that group.

## v3.9.14 — 2026-12-15

**Fixed**

- The atelier style no longer draws a dashed line under the top bar, beneath the logo and version.
- The atelier style gives the page title clear breathing room below the logo and top bar instead of crowding it.
- The atelier logo and navigation spacing are roomier, and the noc rail centres its logo, growing it when the rail opens.

## v3.9.13 — 2026-12-15

**Changed**

- The sign-in page's HTTPS prompt now reads, in every language, that HTTPS is enabled and to open the HTTPS address to sign in, with the button naming the HTTPS login.

## v3.9.12 — 2026-12-15

**Changed**

- Importing another Unagikuma's `monitors.conf` no longer stops at a channel whose `${secret:NAME}` does not exist here: that channel is left out (secret values are not in the file), and so are a group or a notification policy left with no channel; references to them (`policy=`, `subscribe=`, `members=`, `chain=`, `escalate=`) are removed and named in the preview, and the monitors still import. A channel of the same name already here stays and keeps receiving references. Notification policies now come over with the import instead of being left out. Any other record naming a missing secret still blocks the import until the secret is added.
- The monitor list's list/hive view switch sits in the title row beside the add buttons, instead of in the filter row.
- With HTTPS redirect on, a plain-HTTP session API call now answers `426` with JSON code `https_required` and the HTTPS address in `Location`, instead of a redirect an API client would follow with its password or cookie. Browser pages still redirect. Bearer-token calls, the cluster protocol, push endpoints, the public status API and `/healthz` are neither redirected nor refused, so automation and nodes keep working. With redirect off, signing in over plain HTTP shows a banner pointing at the same console on HTTPS when HTTPS is active.
- The sign-in and first-run pages are one centred box: language picker in the title row, full-width submit button.
- The ACME contact email was prefilled with a default address (removed again in v3.9.23).

## v3.9.11 — 2026-12-15

**Fixed**

- Certificate validity (Monitors › Certificate validity) scrolls inside its card like the other list pages; with more rows than fit the window, the ones below the fold were cut off with no way to reach them.
- List pages stay locked to the window at page sizes above 100% and on short screens: the shell and main column now divide by the page zoom the same way the list height already did, so the page itself no longer scrolls behind the list. The NOC and Retail styles lock their lists the same way, and Retail's title bar stays in place while a page scrolls.

**Changed**

- Atelier (Craftsman Workshop) moves the account, language and page-size controls from the bottom-right corner into a fixed bar at the top, beside the brand stamp, and the page title row stays under it while scrolling. The index tabs keep the right edge.

## v3.9.10 — 2026-12-15

**Changed**

- The colour themes are a new set of nineteen, each light and dark: Classic Indigo, Engineering Blue and Forest Green are free; the other sixteen (Midnight Navy to Obsidian) are previewed in the tab and kept once registered. A choice stored under an old theme name falls back to the default green.

## v3.9.9 — 2026-12-15

**Changed**

- A fresh installation now starts on HTTPS with a self-signed certificate (Settings › HTTPS, same port): the browser warns once, and the first-run page and the log say why and where to download the certificate to trust it or compare its fingerprint. Plain HTTP is not redirected onto the self-signed certificate by default. An existing installation that upgrades keeps its setting — plain HTTP included — and is never switched by itself. Switching back to plain HTTP in Settings warns that passwords and session cookies would travel unencrypted. `--http` locks plain HTTP from the command line, the mirror of `--tls-cert` / `--tls-key`; removing the flag brings the saved choice back.

## v3.9.8 — 2026-12-15

**Added**

- Content assertions with a builder in the monitor editor: HTTP (body and JSON paths), raw TCP/UDP (text, hex, pattern) and SNMP checks take up to six `assert.1` … `assert.6` rows joined by `assert-match=all` (default) or `assert-match=any`. The older single options (`keyword=`, `absent=`, `json-path=`, `expect=`, `expect-hex=`, `expect-regex=`, `expect-num=`) keep working and join the same all/any evaluation — under `assert-match=any` a legacy option holding is enough on its own.
- Value limits take `=`, `!=` and ranges joined with one `and` or one `or` (`warn="<18 or >28"`), in the editor as rows; Redis limits may name INFO fields directly (`crit="connected_clients>100 and used_memory>1GB"`) without `field=`.
- Composite monitors follow their members' hard state: a member still in its SOFT attempts no longer fails the composite at once.

**Changed**

- `expect-hex=` matches its bytes anywhere in the reply; it used to mean the reply must start with them. `expect=` and `expect-hex=` set together are both checked.
- DNS `expect-all=` is the exact set of answers: an added record fails too, not only a missing one.
- A named value field that reports nothing now judges *missing* (degraded) instead of a silent OK, and a named warn that holds is no longer masked by a missing primary value.
- A TCP check that only sends no longer waits for a reply; an `any` assertion set with a `not-contains` row finishes as soon as a positive row matches.

**Fixed**

- Malformed assertions (bad hex, broken pattern, unknown operator) fail closed instead of being silently dropped.
- Non-administrators can no longer keep hidden credentials while redirecting a monitor to another host or adding a proxy, probe monitors outside their groups or ones inheriting secrets, or build composites over members they cannot see; hidden-secret handling is consistent across option names.
- Editor: UDP `expect=any` / `expect=none` stays visible, non-numbered `assert.*` options are preserved, and the Redis field picker no longer breaks while profiles load.

## v3.9.7 — 2026-12-15

**Added**

- HTTPS for the console without a reverse proxy (Settings › HTTPS, same port, hot switch): self-signed certificate (one year, auto-renewed) and uploaded PEM are free; automatic Let's Encrypt (ACME) certificates need registration and public port 80 or 443 forwarded to the console port. Plain HTTP can redirect to HTTPS (default on for uploaded and automatic certificates, with HSTS). Applying settings is transactional — a failure restores the previous certificate and configuration. `--tls-cert` / `--tls-key` still lock the page.

## v3.9.6 — 2026-12-14

**Added**

- APP monitors can read any Prometheus `/metrics` page, not only the named applications: choose "Prometheus /metrics (Auto-discover)", leave the metric empty and press Test now to discover what the page offers, then click a metric to judge it (counters by their rate per second, `select=` to narrow to one series). Give the full URL or `host:port` and `/metrics` is added; a bare host means port 80. Histogram and summary series are marked, since their value sums the buckets or quantiles until `select=` narrows them.
- The monitor editor warns when a target points at this host itself or a cloud metadata address, and when credentials are written in plain text instead of a `${secret:...}` reference. Warn/crit limits now sit right under the metric, field or query they judge.

**Changed**

- The UDP keyword catalogue no longer has its own settings tab; it stays in the command palette, where it is searched while adding a monitor.
- Craftsman Workshop breathes a little more: wider row padding and a centred ledger width, index tabs still down the right edge.

## v3.9.5 — 2026-12-14

**Changed**

- Clicking the logo now cycles the free light green, Country and dark green; a colour theme toggles between its light and dark variants. The base palettes (the default green, Country, Perfume and Passion) are free to keep, unregistered included.
- Craftsman Workshop puts its index tabs back down the right edge, with a compact brand and title/search row at the top so lists use the remaining height. Monitor toolbar buttons share the standard control height.

## v3.9.4 — 2026-12-14

**Fixed**

- A configuration import interrupted by a crash no longer leaves half of itself behind. The import is journaled before its first secret: a crash before the configuration was saved has its orphan secrets removed at the next start, and a crash after it keeps the monitors, names the accounts still missing, and lets re-importing the same file finish them. A failure part-way through the accounts rolls the whole import back — configuration, accounts and secrets — instead of half-landing.
- Saving the configuration now syncs the directory after the atomic rename, so the new file itself survives a crash, and a rollback snapshot that cannot be saved is shown as a banner instead of only written to the log.

## v3.9.3 — 2026-12-14

**Fixed**

- An HTTPS check that redirects to another host now sends that host's name in the TLS handshake (and checks its certificate against it), instead of the first host's.
- Audit entries queued while the database was locked can no longer be dropped or miscounted when the queue is full and new entries arrive during the retry.
- When every monitor is still being checked for the first time, the overview headline says so instead of showing the paused mark.
- Restoring a backup: if a step of the rollback fails too, it is now reported with the first error, naming where the original file is kept, instead of being passed over as if everything were back.
- A standby fetching state from its master now rejects a missing or malformed term header instead of silently treating it as term 0, and caps the archive size, so a wrong or impersonated master cannot fill the standby's disk.

## v3.9.2 — 2026-12-13

**Changed**

- The "Light or dark" switch is gone from the theme picker. The free default green is given in three modes — follow device, light and dark — and clicking the logo steps through them; a colour theme previewed without registration cycles its mode in that tab only. The sixteen colour themes still preview freely and need registration to keep.

## v3.9.1 — 2026-12-13

**Changed**

- The monitor, problem and event lists are compact: a monitor is one line (name, type and target beside it), the rows and the chrome above them take less height, and a screen holds about twice as many rows.
- Craftsman Workshop: the index tabs leave the right edge and lie in one horizontal row at the top, right of the logo. The account block is a compact strip at the bottom left.
- The sixteen colour themes are a new, livelier batch — Crimson, Coral, Tangerine, Amber, Citron, Chartreuse, Emerald, Jade, Teal, Azure, Cobalt, Iris, Grape, Fuchsia, Peony and Sakura — each light and dark, with saturated sidebars and accents. Status colours mean the same in every theme.
- The sidebar's "Mode and language" fold row is gone; the host, run mode, language, zoom and account are simply shown.

**Fixed**

- The password fields state the whole rule up front (at least 8 characters; not the user name, not a common password such as unagikuma, not one character repeated), and a refused password is explained in the interface language instead of English.

## v3.9.0 — 2026-12-12

**Added**

- Sixteen colour themes, each with a light and a dark variant, chosen under Branding. Each theme has one hue, its own button colour and sidebar tint, and a second colour from the same family or a neighbouring one. They are: Grey, Brown, Mecha, Orange, Lime, Moss, Yoga, Lagoon, Milan, Sky, Slate, Volt, Indigo, Violet, Orchid and Rock. Status colours stay the same in every theme.
- The logo click cycles follow-the-system, light and dark. The default brand green is a free choice in every mode.
- The sixteen colour themes need registration, like the styles. Without a licence an installation or an account can try one in its own tab, and cannot keep it. The default green stays free. The name, logo, footer and styles were already registration features.

**Changed**

- Atelier: the account block (run mode, language, account) folds into a small tile at the bottom right, so the monitor, event and problem lists fill the height. The buttons beside the filter chips are the same height as the chips.
- Modern dashboard: the list fills the window, and the account bar at the foot is no longer cut off.

**Fixed**

- The headline counts a degraded monitor as neither a problem nor handled: it opens no incident, and it is named apart ("degraded, not alerting").
- A system incident with no failing monitor no longer shows the OK tick beside a problem count.
- A theme that is kept only while registered is not worn after the licence goes: the installation and the account fall back to the default green, and the stored choice comes back on registering again.

## v3.8.1 — 2026-12-12

**Fixed**

- The Overview's headline counts the same problems as the sidebar badge and the Needs attention list (the unhandled incidents). A monitor that cannot be checked (UNKNOWN, such as a gateway monitor held because no probe could judge it) is not a problem to handle and has no incident; it is now named apart ("3 problems · 1 cannot be checked · 2 paused") instead of making the headline say 4 next to a badge of 3. Failures that are still being confirmed, or already handled, are named apart in the same way. The public status page headline no longer counts UNKNOWN monitors as problems either.
- The header search box is as wide as the content column, and its two edges line up with the column's; it stays on its own row below the header.
- The default theme is the brand green of 3.7.0 again (`#127544` in light, `#2fbf82` in dark, with the green-tinted surfaces), instead of the ink blue and grey of 3.8.0. The sixteen themes are unchanged.

## v3.8.0 — 2026-12-11

**Fixed**

- Upgrading to 3.7 no longer signs out everyone who signed in more than 12 hours before it. A session made by an earlier version starts its idle time (`api.session-idle`) when it is first used after the upgrade, not when it was made.
- A changed or reset password (your own, an administrator's reset, `unagikuma reset-password`) is refused when it is the user name, as a new account's already was in 3.7.0, and the message now says so ("the password may not be the user name") instead of calling it too common.
- The check that published text writes `@names` in code now reads `docs/spec/` and `CLAUDE.md` too.
- The manual's link to the releases page (English and Traditional Chinese) led to a missing page on github.com; a test now checks the relative links of the READMEs and docs.
- The READMEs said 31 monitor types; since 3.7.0 there are 35.
- A monitors.conf written for 3.6 loads again: an empty `nodes=` or `region=`, or a `$SCOPE` that names no node, is a warning (every node checks it, as before 3.7) instead of an error that kept the whole file from loading.
- A monitors.conf that is refused, at startup or when it is reloaded, is written to the log with its errors; one that loads with warnings logs them. Before, only the console banner said so.
- The default public status page and its line in Announcements carry the logo and the organisation name (the registered ones, or Unagikuma) instead of the machine's host name.
- The setup problems card at the top of the Problems page is no longer cut to a thin bar with half a button when the list below it is long.
- The monitor editor was titled "Change {n} monitors" with the placeholder showing; it now says Edit and the monitor's name.

**Changed**

- The audit log is under Settings › Advanced; old `#/settings/audit` links still open it.
- Problems, events and the overview's Needs attention list show more at once: a problem's age, notifications and report link share one line, rows are tighter, the overview puts the list above the path map and scrolls it inside its card. At 1366×768 the Problems page shows 9 problems (was 6) and Overview 3 (was 0); at 1920×1080, 15 (was 10), 8 (was 1) and 27 events (was 22).
- Classic layout: the logo is larger (64px) and on a line of its own, with the name and edition under it; a registered logo of another shape keeps its proportions within the sidebar, and the collapsed sidebar still shows it at 36px.
- New default colours, quiet when everything is healthy and loud when it is not: grey surfaces and borders, one ink blue (`#24466f`) for the brand, primary buttons, the selected menu item, links and focus; OK is a small green dot, a warning amber, CRITICAL a red pill with the red bar on its row, paused and pending grey; healthy slots of the 24-hour bar are grey and only bad ones coloured. Industrial, the dark scheme, follows the same rules; the other schemes keep their colours with the same status meanings.
- Classic layout: the logo, the name and the edition line are centred in the sidebar header.
- Overview: Getting started is a short checklist, one line per step left with its action at the end (the full hint is the tooltip), instead of a row of tall boxes; Hide still dismisses it.
- The menu icons are one line-drawn set (same size, stroke and rounded ends) instead of a mix of text symbols; every style and colour scheme recolours them.
- One finish across the console: a single type scale (page title, section title, body, meta, table header) with tabular figures for times, latencies and percentages; cards, tiles and dialogs share one radius and one soft shadow; buttons, inputs, selects, checkboxes, tabs and the search box show the same hover, pressed, keyboard-focus ring and disabled states; one filled primary button per view (a list's per-row Acknowledge is now a secondary button); table rows highlight on hover without losing a red row's tint; empty states have a mark and room, the loading spinner is centred, banners use softer borders.
- Settings › Advanced › Buy me a coffee (the former Style & Branding tab, now the last Advanced item; old `#/settings/branding` links still open it) offers sixteen colour themes, each with a light and a dark variant (follow the device, light or dark). Every text and status colour meets WCAG AA; the current palette stays the default; a pick is kept at once as the installation's default theme and is free. Each account may override it in its own settings (Your colour theme: Use installation default, or one of the sixteen, following the device, light or dark); clicking the logo steps the account through the sixteen themes and back to the default. The public status pages wear the installation's theme (`theme` in `PUT /api/v1/branding` and `GET /api/v1/brand`).
- The sidebar's bottom block (host name, run mode, language and zoom) is folded by default behind a "Mode and language" toggle (a real button with aria-expanded and aria-controls; the account row stays visible); the open or folded state is remembered in this browser.
- One type hierarchy for the whole console, keyed to layout roles: page title 18/600, section title 13/600, sidebar menu item and sub-menu tab 13/500, group label and table header 12/600, body and table cell 14/400, secondary text 13/400, badge 12/600, key figure 24/650, display figure 36/700; each role has one size, weight and line height (custom properties `--fs-*`, `--fw-*`, `--lh-*`, taller line heights for Chinese, Japanese, Korean, Arabic, Urdu, Hindi and Bengali) and the wall screen scales the same ratios from its own base. Card titles in the Atelier and Chain styles (22px, 20px), headings of 15, 20, 21 and 26px and the two-factor code boxes no longer set their own sizes; `web/typescale_test.go` fails on a raw size in CSS or script.
- On the Monitors page, Quick add, Add monitor, the status chips, the view switcher and the filter selects are one height (36px) and centred on one line; the chips were 30px beside a 36px switcher.
- Text boxes in settings forms are as wide as their content (48ch at most, 32ch for the product name, 20ch for numbers) instead of the whole card; the Buy me a coffee form lines labels and hints up in a column of their own.
- Overview and the public status page open with one large plain-language headline in the Display type role ("All 37 monitors are OK", "3 problems · 2 paused", "Checking 4 monitors"; plural-correct in all 16 languages) and one bold SVG status mark beside it, replacing the coloured banner on the status page; the mark honours the branding logo and name already on that page.
- One 4px step on an 8px grid for every padding, margin and gap (`--sp-1` … `--sp-12`, also in the style packs and the script's inline styles); `web/spacing_test.go` fails on a value off the scale. Rows and bars grew by up to 2px where a value was snapped (for instance the top bar, 10px to 12px).
- Colour only means something: the brand name, the saved-time and big-number figures and the progress bar are neutral text or the one accent instead of link blue and gradients, the cards lose their drop shadow, and the sidebar footer and the Classic logo block lose their divider lines; whitespace separates them. Status colours (OK, warning, critical, paused) and the accent are all that is left.
- Warmer, still plain empty states in all 16 languages ("Nothing needs you", "Nothing to watch yet", "All quiet. Events show up here as things change.").

**Removed**

- The host list import is gone: the Host list tab under Config, its two endpoints (`/api/v1/hostlist/preview` and `/api/v1/hostlist/import`, now 404), and its text in the READMEs. `#/config/hosts` opens Import. The Uptime Kuma, Nagios, Checkmate, Gatus and Unagikuma imports are unchanged. Audit entries it wrote earlier are still shown as high risk.
- The fourteen numbered colour schemes (Lilac, Fern … Tailwind Zinc Dark) and their "Colour schemes" row in Settings › Advanced › Buy me a coffee are gone, with `web/ui/js/skins.js` and its translations. An account that had one saved wears the installation's theme instead, without an error; the preference key stays `skin` and now holds a theme word.

## v3.7.0 — 2026-12-11

**Fixed**

- A limit that is cleaned down to nothing no longer means no limit. Creating or changing an operator with a blank section (or `*` beside names), an account or an API token with a blank monitor group, is refused with 400 instead of giving it access to everything; in monitors.conf an empty `nodes=` or `region=`, or a `$SCOPE` that names no node, is refused where it is written (`region=global` and `$SCOPE *` say "every node"). An empty list still means all.
- A release made by hand on github.com for the tag being published no longer stops the release guard when it has no files yet; the workflow adds them. A release that already has files still stops it.
- A database locked by another process no longer stalls the monitoring loop: incident, intent and audit writes give up after one second, are kept in memory and written once the lock is gone, and the log says the database is busy.
- A sign-in now ends after 12 hours without use (`api.session-idle`, 5 minutes to 30 days); before, only the 30 days counted. An API token can be given a lifetime of 1 to 730 days (`expires_in_days`; the form offers 30, 90, 365 days or never), and the tokens list shows when each expires.
- New passwords are refused when they are the user name, one character repeated or on a list of the most common ones (`password`, `12345678`, …); the eight-character minimum stays.
- An open event stream ends at once, not at the next heartbeat, when its account is deleted, its password is changed or it signs out.
- Restoring a backup stops an archive that expands to far more than it weighs (a compression bomb) while it is written, instead of filling the disk first and checking the manifest last.
- A request body that trickles in (a byte every few seconds) is cut off: after 10 seconds it must average 1 KiB/s. Before, such a client kept its connection for up to 10 minutes.
- A monitored service can no longer write Feishu's `<at>` tag in an alert to ping everyone (the native channel and the custom-webhook preset); only `at=` on the channel does.
- An API token with the admin scope can read a push monitor's address again (since 3.5.3 it was refused with 403, so scripts that look the address up never reported).

**Changed**

- The seven-day trial of the three layout styles is gone. Without a registration you can look at a style (the page style settings are now buttons; a registered style shows in that browser tab only, nothing is saved) and try a logo the same way, but keeping a style as the default, for an account or on the status pages needs a registration; choosing one is refused with 402 `registration_required`. A style kept from an earlier trial falls back to Classic. The `style_trial` field of `/api/v1/brand` and `/api/v1/branding` is removed.
- Nodes page: a machine that runs another version than the one you are looking at is marked "Other version".
- Craftsman Workshop: from 1280px wide the pages no longer keep 190px free at the bottom, so the monitor, problem and event lists show several more rows.
- Thirteen colour schemes are kept and the rest of the two hundred tried are gone. The scheme's number no longer shows beside the logo or in the picker; a stored choice of a removed scheme falls back to the default.

**Added**

- STEAM checks a Steam or Source-engine game server (A2S_INFO) and records the players.
- TAILSCALE pings a node over the tailnet with the local `tailscale ping` (administrators only).
- SERVICE takes `manager=pm2` to check a PM2 process (every instance online).
- SFTP logs in over SSH (password or key, optional pinned host key) and opens the sftp subsystem.
- MINECRAFT checks a Minecraft server (Server List Ping, no login) and records the players online.
- All the monitors of one host together may send it at most 64 KiB a second and start at most 100 checks a second; a configuration over that is refused at load, naming the host. Loopback addresses are not limited.
- PING takes `source=` (send from one of this machine's addresses) and `echo-timeout=` (a reply later than this counts as lost). A name with both IPv4 and IPv6 addresses is tried on the second family when the first gets no answer; the send budget counts both.
- Two-factor sign-in (authenticator app, 6-digit codes) with 10 one-time recovery codes. Five wrong codes in a row lock the account's second step for 15 minutes. Turn it on from your name in the sidebar; an administrator can reset another account, and `unagikuma reset-2fa USER` does it on the server. API tokens are unchanged.

**Security**

- Built with Go 1.27.5 and `golang.org/x/net` 0.64.0, which fix four advisories in the HTTP/2 server and client, `net/http` and `encoding/json` (GO-2026-7038, GO-2026-7049, GO-2026-7051, GO-2026-7052).

## v3.6.0 — 2026-12-10

**Changed**

- On Windows, double-clicking `unagikuma.exe` no longer opens a black console window: it runs behind a tray icon, opens the dashboard in your browser, and the tray menu opens the dashboard again or quits. The log goes to `unagikuma.log` in the data directory. Started from a terminal, the same file is the CLI exactly as before; `unagikuma.exe service install` still runs it as a Windows service.
- Without a licence a cluster may now have 2 nodes, the master counted (was 3): the third node needs a licence and is refused with 402 `quota_exceeded`, joining with a join code, added through the API, or written into the configuration by hand. A configuration past the node limit is refused and not applied, however it got there; installing a licence that covers the nodes applies it without a restart.
- Discord notifications no longer trigger `@everyone` or `@here` mentions, and Slack notifications show <!channel> and links in the text as plain text.
- A new template function, `{{slack .X}}`, escapes values for hand-written Slack webhook bodies, and the Slack example uses it. **If you wrote your own Slack body, change `{{.Text}}` to `{{slack .Text}}`.**
- Deleting the only channel in a policy that has other settings or is in use, or the last member of a group channel, is now refused with a message naming the policy or group, instead of silently removing the policy.

**Security**

- Validation of imported password hashes was strengthened further.
- Text from monitored services and monitor settings is now escaped more strictly in event handlers, chat notifications, webhook bodies and the audit CSV export.

## v3.5.5 — 2026-12-10

**Security**
- Access checks around monitor targets were strengthened.
- Validation of stored and imported password hashes was strengthened.

**Fixed**
- The verdict at the top of the Problems page no longer says "All OK" beside a failing count while a failure is still being confirmed (or while every failing incident is acknowledged or silenced): it says the monitors are failing and confirming, or failing and handled.
- The first notification channel you add now joins the alert channels at once, so alerts actually go to it. Channels added later, and installations that already have channels, are left as they are.
- The external heartbeat row in the overview's health card is now a link to the heartbeat settings.
- The overview columns are balanced on wide screens: the health card and the channel list sit under the monitors in the wide column instead of stretching the side column and leaving a blank under the monitors.

## v3.5.4 — 2026-12-08

**Changed**
- Two hundred numbered colour schemes to try, in Settings, Style and branding. The first hundred were redone so they actually look different: accent colour, gray temperature, light or dark, surface tint, sidebar treatment, a companion colour and mood (pastel, vivid, vintage, earthy, neon) vary independently, instead of twenty hues in five near-identical shades. Fifty named specials follow (cream, Morandi, black and gold, blue-and-white porcelain, matcha, sakura, and more), then twenty-five in the style of Apple's system colours and twenty-five in the style of the Tailwind palette. The number you wear shows beside the logo, and clicking the logo steps to the next scheme, so favourites can be noted. They are called colour schemes, not skins.

## v3.5.3 — 2026-12-08

**Changed**
- One hundred numbered colour skins to try, in Settings, Style and branding. The number of the skin you wear shows beside the logo, and clicking the logo steps to the next skin, so favourites can be noted.
- The alert channel list is sorted by name or by type; the "most used" sorting is gone.
- In the atelier style the index tabs and account dock no longer cover the page, and the Style and branding settings use the full page width like the other settings. The modern dashboard menu text is larger.

## v3.5.2 — 2026-12-08

**Changed**
- The header has a clear order in every style: the brand on its own row, the page title and menu below it, and the search box on its own row under the menu, aligned with the page column. The search box is in the same place in every style, and the page column is centred on wide screens.
- The colour system has more colour in it: the brand green carries the sidebar, the current menu item and the main buttons, surfaces are tinted instead of plain grey, and status colours stand out more, in light and dark.
- Every control shares one shape in every style: buttons, menus, inputs, tabs and tags have the same heights, corners and borders; only the colour says which is primary or dangerous. The language, zoom, account and sign-out controls match too.

## v3.5.1 — 2026-12-08

**Changed**
- Every imported monitor now starts paused, from every source (Uptime Kuma, Nagios, Checkmate, Gatus and another Unagikuma's monitors.conf): nothing checks or alerts after an import until you resume it. The import summary says so.
- The interface has one colour system in every style: a quiet grey scale, one deep-green accent, and the same status colours everywhere, in light and dark. The import page's own-file card is grey like its neighbours, the search box sits centred in the top bar on every page, and the language, zoom, account and sign-out controls share one shape.

## v3.5.0 — 2026-12-08

**New**
- A check that speaks TLS now shows what the handshake negotiated: the TLS version, cipher suite, key exchange and the certificate's signature and key, on the monitor page and in the check evidence. Weak settings — an old TLS version, a SHA1 or MD5 certificate signature, an RSA key under 2048 bits — are marked in the list and on the page. A post-quantum key exchange is noted when one is negotiated. It is on by default, with no setting to change, and it sends no new alerts.

**Security**
- Access checks around monitor evidence, configuration previews, incident reports and push addresses were strengthened.
- Sign-ins from this machine itself, and from a device that has already signed in, check their password in reserved lanes, so a flood of wrong passwords from the network cannot keep the owner out on a small machine. Behind a trusted reverse proxy, priority follows the forwarded client, so a relayed flood gains nothing.
- Incident comments are plain text: a comment containing a URL is refused, with the reason stated.
- Imported monitor names and descriptions are cleaned the same way as host-list text, and the import summary lists anything that was changed.

**Fixed**
- ServerChan channels now reach all three ServerChan generations: the sendkey's shape picks the endpoint (Turbo, ServerChan³, Max), where before every key went to the Turbo endpoint and newer keys were refused there. A key that claims a newer generation but does not parse is reported instead of being sent to the wrong place.
- PagerDuty channels gained a region choice (US/EU), matching Opsgenie's: an EU account's events now go to the EU endpoint, where its routing key is accepted.
- Address forms are judged when a monitor is added (the form, quick-add, host-list import): a form that cannot work (`10.0.0.256`) is refused, and a form other systems read differently (`127.1`, `010.0.0.1`, `0x7f.0.0.1`) is refused with the plain address suggested. A single-label name, a `.local` name, a trailing dot and an IPv6 zone (`fe80::1%eth0`) are accepted as written, including in host lists. A configuration file that already holds a refused form keeps loading and names it as a warning.
- `unagikuma probe` and quick-add accept every monitor type name (`smtp`, `websocket`, `domain`, `sip`, …), not only the older shorthand list. The type list is read from one place, so a new type works in both at once.
- The channel request preview accepts a preset in its stored form (`webhook` with `preset=`) as well as the form's `webhook:<name>` kind; it no longer reports the custom webhook's `url` as an unknown option of the preset (Jira Service Management, Keep, and every other preset).

- The frozen eval scenarios moved out of the repository and no longer run in CI; the unit tests and browser tests stay.
- The user manual is now also available in Traditional Chinese (`docs/manual.zh-TW.md`), and the language list in the README matches the one in the interface.

## v3.4.0 — 2026-12-07

**New**
- Config, Host list: fetch a list of hosts from a link (http or https; none, basic, bearer or header sign-in, used once and not stored) or a file, choose the checks for each host in a table, and add them as monitors named `<id>-ping`, `<id>-snmp`, `<id>-<kind>-<port>`. Existing checks are skipped and never changed.

## v3.3.0 — 2026-12-07

**New monitor types**
- Service checks on a TCP connection: `SMTP` (greeting, EHLO, optional login), `WEBSOCKET` (upgrade on `path=`), `MQTT` (CONNECT, optional login), `AMQP` (RabbitMQ connection.start), `MONGODB` (hello), `SSH` (identification line), `KAFKA` (ApiVersions), `MSSQL` (TDS pre-login) and `ORACLE` (TNS connect for `service=`). Also written `TCP host:port proto=smtp`. `AMQP`, `MONGODB`, `SSH`, `KAFKA`, `MSSQL` and `ORACLE` do not log in.
- UDP checks: `SIP` (OPTIONS, expects 2xx; the `sip` keyword now runs it) and `RADIUS` (Status-Server signed with `secret=`, expects Access-Accept with a valid response authenticator).
- `SERVICE` (is a systemd, Windows or launchd service running; administrators only), `MANUAL` (a status set by hand with `status=up|down`) and `COMPOSITE` (up while all, or `need=`, of its `members=` are up).
- The new checks are scored by `eval/protocols`, `eval/services`, `eval/builtin`, `eval/extra` (gRPC, Docker, certificate expiry) and `eval/push` (38, 9, 20, 15 and 7 scenarios).
- `eval/hostile` (117 scenarios) points every protocol check at nine misbehaving peers and requires "down" within the timeout and under 128 MiB.
- `eval/misconfig` (38 scenarios) feeds the `check` command settings a person could get wrong, and `eval/budget` (23) what a check may send.

**Security**
- The Redis, SMTP, SSH and WebSocket checks (and the Redis INFO reply) read a line without a limit: a service sending endless data without a line end made the monitor use over 2 GiB in 3 seconds. A line is now read to 8 KiB at most; longer is "not this protocol".
- Timings are checked when the file is loaded: an interval must be between 1 s and 30 d, a retry at least 500 ms, a timeout between 100 ms and 10 min (it was only required to be above 0), and an HTTP `method=` must be one HTTP knows. A file with a value outside these now fails the check, and the line is named. Files that use values inside the range are unchanged.
- A check's own traffic is limited when the file is loaded: one run sends at most 64 KiB (`send=`, `send-hex=`, an HTTP `body=`, ping `count` × `size`), a raw UDP payload at most 1472 bytes (one packet, never fragmented), a monitor on average at most 16 KiB per second (bytes × attempts ÷ interval), and ping `interval=` at least 10 ms. A longer or faster monitor fails the check and the line is named. `unagikuma check` and the server now apply the same monitor checks.

## v3.2.16 — 2026-12-06

**Security**
- A test run by someone who is not an administrator is refused at the connection if it leads to this machine itself (a name that resolves to loopback, a redirect), not only by the written address.
- Connection strings (`user:password@tcp(host)/db`) and JSON passwords or tokens in a failed check's text are hidden in alerts and reports.
- Viewers, operators and read tokens no longer see a monitor's request body, `send`/`header.*` options, saved request bytes or decoded secrets in its evidence. The configuration text and the config diff are for administrators only; the Config page is hidden from everyone else.
- A request body that stops arriving is cut off after 30 seconds (10 minutes at most for one body); the event stream and downloads are not affected.
- A restore that would unpack more than the free disk space, or a configuration or key file over 16 MB, is refused before it is written.
- A restore whose saved secrets cannot be opened (a backup made without a passphrase, restored on another server) is refused and says why.

**Fixes**
- Changing only a channel's token now changes its etag, and a save made from an older copy fails with 412 before the token is written.
- A check line keeps brackets that are part of the address (`/f()`); only the empty depth brackets go.
- In repair mode the daily report says monitors.conf has errors and nothing is monitored, and `/healthz` answers `repair`.
- A monitor's state is written by the background writer: another program locking the database no longer holds up checks and alerts. The storage alert names a locked database as such.
- The first start after a restore is no longer reported as an abnormal exit.

## v3.2.15 — 2026-12-05

**Changes**
- New `jsm` (Jira Service Management alerts, opened and closed by incident) and `keep` channel presets.
- ntfy messages name the monitor in the body too, not only in the title header.
- A check line no longer shows empty brackets when the check has no depth.

**Tests**
- `eval/`: frozen checks for 99 alert channels (396 checks) and 26 monitor-check scenarios (HTTP, keyword, JSON, auth, TLS, TCP, DNS). A check that passed before must still pass.

## v3.2.14 — 2026-12-04

**Security**
- A password or token in a monitor's address or in the text of a failed check (`https://user:pass@host/?token=…`, a database address, `password=…`) is no longer sent in alerts, mail, SMS or the log channel, and is left out of incident reports. The address and its path stay.
- Anyone who is not an administrator (a viewer, an operator, a read-only token) no longer sees passwords and tokens in `GET /api/v1/config`, a monitor's options or a webhook channel's address. Failed-check text is cleaned where it is made.
- A monitor with `basic=`, `bearer=` or a user and password in its address now gets the clear-text warning.
- An HTTP monitor's `header.*` values are no longer sent to another host when the page redirects there.
- A test run (`POST /api/v1/probe`) by anyone but an administrator can no longer use `${secret:…}`, lift the cloud-metadata guard, reach this machine's own address or see the reply bytes.
- Replacing or rolling back the whole configuration needs an administrator; the config diff hides secrets from everyone else.
- A live event stream ends once its account is deleted or signed out.
- First-account setup and sign-in take only a JSON body and refuse cross-site requests.
- Changing a password limits wrong guesses of the current one like sign-in does.
- A daily or weekly maintenance window starts at its written time on the day the clocks change (it was an hour off).

**Alert channels**
- New `gmail-api` and `msgraph-mail` channels send mail through the Gmail API and Microsoft Graph, for mailboxes that no longer take a password over SMTP. Setup is in the manual.
- A channel that sends over HTTP takes `proxy=`, `ca-file=` and `insecure=yes`, for networks that need a proxy and services with a private CA. Alerts used to go out without any proxy.
- Channels are checked once a day without sending a message (Gmail, Microsoft 365, Telegram, Discord, Twilio, SMTP login). A channel that stops working, a token that ran out or a password that was changed, is a system notice with the reason, and another when it works again. `notify.verify-interval`, 0 turns it off.
- An SMTP server's final refusal (relay denied, message refused, wrong login) is not tried again; the next channel takes the alert.

**Tests**
- Every channel kind is held to the same failure rules, the alert chain is tested end to end, and every preset must carry the fields filled in and keep to its declared limits.

## v3.2.13 — 2026-12-04

**UI**
- The monitor list has one layout for every language and every style. Its short columns (status, latency, uptime, changed, Edit) take the width their data needs, and the monitor column takes the rest and cuts its long second line with an ellipsis (the full line is its tooltip). The table now fits its card without a sideways scroll at 1280px in all 16 languages and all four styles. Before, English, German, French, Russian and others needed up to 260px of scrolling, and the uptime and changed columns were clipped or out of sight.
- A label is shortened only when it would wrap onto a second line at 1280px (or at 1024px in a style that supports that width). The shortened wording stays clear on its own; the original full wording is the tooltip. Most table headers, such as the Chinese 24-hour uptime header, already fit on one line at 1280px, so they stay. In German, French, Spanish, Portuguese and Russian, the "last 24 hours" and "uptime 24h" headers are shortened because the original wording made the list scroll sideways at 1024px. Navigation entries that named two things (for example "Alerts & notifications", "Konfiguration & Import") are shortened where they wrapped, especially on Chain Store tiles.
- Below 1120px the list drops its "changed" column in every language (the time is the status cell's tooltip) and the heartbeat bars get narrower, so the list fits at 1024px too.
- Craftsman Workshop: the book runs up to the index tabs; the 60px that stayed empty between them is used by the table.
- The brand line always shows the version in full. When the registered or unregistered label is too long, only that label ends in an ellipsis (the full text, including the version, stays in the tooltip). Before, German and Russian cut the version. The search box and its sort menu share their width; the placeholder ends in an ellipsis when it is cut.

**Tests**
- The language test checks, for all 16 languages at 1280, 1024 and on a phone and in every style: no sideways scroll of the table or the page, every column shown inside the card, no header element on top of another, an ellipsis on the search box and on the brand label when it is cut, and the version fully visible. At 1280px, table headers, navigation, tabs, chips and buttons stay on one line, including on the alerts, events, configuration, problems, notices and settings pages.

## v3.2.12 — 2026-12-04

**Security**
- `GET /api/v1/config` (`path`) and `GET /api/v1/system` (`config_path`) give the full path of the configuration file, which names the data directory, only to an administrator. A viewer, an operator and a read or write token get the file's base name. Before, any signed-in account or token saw the data directory there, although v3.2.11 hid it from the validation errors.
- Correction to v3.2.11: with a 20-address wrong-password flood and ten administrator sign-ins, the peak memory measured 175–245 MB over ten runs (it said about 180 MB). Password hashing is still capped at two at a time.

**UI**
- The sticky Edit column of a monitor list is opaque in every style. When the table is wider than the card (Craftsman Workshop at 1280px, Modern Dashboard at 1024px), the uptime and change columns scrolled under it showed through around the Edit button.
- Craftsman Workshop: the index tabs from 1280px are a little wider and hyphenate a long word, so no name is cut ("Problems" next to its count, "Benachrichtigungen" in German).

**Code**
- The password-hash slot used when setting a password waits without an error path; the last `panic` outside tests is gone.

## v3.2.11 — 2026-12-03

**Security**
- Sign-in no longer uses a global "all logins" rate limit. A flood of wrong passwords from many addresses (including many IPv6 addresses in one /64) cannot refuse a legitimate administrator. Limits are per source net (IPv4 /32, IPv6 /64) and per account. A device cookie from a previous successful sign-in skips those locks, so the correct password still works. Password hashing stays capped at two at a time; further checks wait briefly and then return "too many requests" instead of growing memory. A 20-address flood no longer blocks ten administrator sign-ins, and peak hashing memory stays around 180 MB.
- A browser that has never signed in can be let in while a flood keeps the account locked: `unagikuma device-link [USER]` on the server prints a link that marks it as a known device for 15 minutes (it signs nobody in).
- Sign-in attempts are counted before the password is checked, so attempts that arrive together stop at the limit of five; up to 22 got through before.

**API**
- `POST /api/v1/config/validate` (and other diagnostics) name a file by its base name only. The data directory is not returned to the client; it is still written in the server log.

**Release**
- Pushing a version tag runs the full CI workflow (including the browser tests and the macOS and Windows jobs) and waits for it before building. The tag must be the tip of `main`, newer than every published release, and must match the OpenAPI version and the CHANGELOG section. An older commit on `main` can no longer be tagged as a new version.
- CI on `push` keeps a `branches` filter next to `tags-ignore: ['v*']`. With only `tags-ignore`, GitHub does not run the workflow on branch pushes, so a merge to `main` would not start CI.
- The tag is checked before CI starts (tip of main, newer than every release, matching OpenAPI and CHANGELOG) and again before publishing (still on main). A failed lookup of the published releases refuses the tag.

**UI**
- Modern Dashboard: the top menu stays on one row in every language; entries that do not fit go into a More menu (Russian at 1280px and English at 1024px no longer wrap).
- Craftsman Workshop: the monitor table's Edit column stays visible (sticky) at 1280px in every language, including German. Long names are truncated.
- The top bar keeps its height above a long monitor list; with the top menu it was squeezed and the menu was hidden. Escape closes the More menu.

## v3.2.10 — 2026-12-03

**API**
- `PUT /api/v1/cluster/site_local` answers a refused file with an error instead of 200 with `ok: false`: 402 `quota_exceeded` when it would go over the monitor limit, 400 `invalid` for a record that is not valid. The error keeps the `diagnostics` and `suggestions`, and `location` names the line and column. A success is `{ok: true, text}`.
- `GET /api/v1/announcements` is paged: `limit` (100 when not given, at most the API's page limit) and `cursor`, with `next_cursor` in the answer (null on the last page). A bad `limit` or `cursor` is a 400. Before, every announcement came in one answer.
- Pausing a monitor (`POST /api/v1/monitors/{name}/pause` and `POST /api/v1/monitors/bulk_pause`) without `paused` is a 400 `invalid`. Before, `{}` resumed the monitor.
- The announcement `severity` is documented as one of `info`, `minor`, `major` and `maintenance` in the OpenAPI description, as the server accepts.

**Public pages**
- `/status` (and `/status/`) redirects to the first STATUSPAGE once one is configured, unless a page is named `status` or a page matches the domain. Before, it kept showing the announcement board, so a configured page was reachable only under its own name. The redirect is relative, so it keeps a proxy prefix.
- A monitor whose uptime window has no history yet says "collecting" instead of "–", in the server-drawn first screen and in the page. Times on the page show their time zone.

**Security**
- At most 2 password hashes run at once (it was 8). A burst of wrong passwords from 10 addresses, 3 at a time, took the process to about 570 MB at its peak; now about 170 MB. The lockout and the global sign-in limit are unchanged.

**Command line**
- `unagikuma audit export` and `audit verify` need a registered installation, as the audit log does in the web console. Without one they say so and exit with a non-zero status.

**Release**
- A release is made only by pushing a tag `vX.Y.Z` on `main` that has a CHANGELOG section; the workflow can no longer be started by hand from a branch. The procedure is in `docs/releasing.md`.

**Console**
- Announcements: the board loads 100 at a time and has a Load more button.
- Announcements: the board lists the message under the title (it used to show only the title, so a notice whose start time was filled in looked empty after saving). A start time from the date picker (local time, including milliseconds) is kept on the board and on the public page, with the body.
- Craftsman Workshop at 1280 pixels: the monitor table fits without scrolling sideways, the search field is narrower, and the tab names are shown (two lines at most). A rule for smaller screens that was not applied now is.
- Modern Dashboard: status pills reach a contrast of 5:1 and more (they were 3.8 to 4.2), and the top menu stays on one row at 1280 pixels (Run mode wrapped).
- Chain Store: card titles such as "All problems" are no longer cut; a card's buttons go to a second line instead.
- Site marks show the site's title (its node description) with the name in the tooltip. A long node name in the sidebar wraps onto two lines.
- On a phone the monitor list is a list of cards (status, uptime and Edit on one line, the name under it) instead of a table to scroll sideways.
- Translations: the announcement board, the palette, the heartbeat fields, the onboarding step and the style names are translated in every language, along with other texts that were still in English (German and French most). A test keeps the count of texts identical to English within a budget per language, and every style must be named in every language.
- Quick add: the full example uses a title in the console's language, and a quoted value with a space (`title="Payment gateway"`) is now one option; it used to be refused as a second target.
- Settings: the gap between the General card and the About and Port cards is the normal one. Monitor editor: required fields are marked with an asterisk, and the Group field's placeholder reads "Ungrouped" instead of a group name that looked like a value.
- The problem icon on the Overview and faint text on a Chain Store problem row reach 4.5:1.

**Documentation**
- The manual lists the announcement severities as the server accepts them, describes the `/status` redirect, and says the audit commands need a registration.

## v3.2.9 — 2026-12-03

**Import**
- Nagios: a `check_http`, `check_tcp` or other check that cannot be converted is no longer turned into a check of another type. It is imported as an invalid script check, paused, with the original `check_command` and the reason, and listed in the report. This covers a command the imported files do not define (no `commands.cfg`), a macro that is not set, and a command whose name merely contains "ping".
- Nagios: the time a plugin allows is carried: `-t` as `timeout=` (10s when not given, as Nagios does), `-c` as the point where a slow answer fails, `-w` as `degraded=`. Options of `check_http` and `check_tcp` that are not carried over are named in the report.
- Uptime Kuma, Gatus and Checkmate: a monitor that checks less than the original did, or something else (a Tailscale ping, a browser check, a login or proxy login not carried over, a dropped condition, an inherited proxy) is imported paused, with the reason in the report. A maintenance window that was turned off in Uptime Kuma is no longer imported as an active one that would silence alerts.
- The web import lists Nagios first, then Uptime Kuma, Gatus and Checkmate (this product's own file last, in the accent colour), and shows an import report (what needs a look, what was not imported) before and after the import, with a button to download it as a Markdown file.

**Monitor editor**
- TCP monitor: the port starts at 80 and is a list of 26 common ports (SSH, SMTP, HTTPS, MySQL, RDP and the like); any number can still be typed, and only digits are accepted.
- Add monitor: the Name can be left empty; it is made from the target (`https://www.example.com/api/health` becomes `example.com-api-health`, a TCP target `10.0.0.5` with port 80 becomes `10.0.0.5-80`) and shown while you type.

## v3.2.8 — 2026-12-01

**Security**
- The session cookie is `Secure` behind a TLS-terminating proxy that sends `X-Forwarded-Proto: https`.

## v3.2.7 — 2026-12-01

**UI**
- The sidebar fits a short screen (it did not on a laptop, and the account and Sign out fell off the bottom). In Classic the logo sits beside the name instead of above it, the navigation is a little tighter, and the foot is two rows of small controls: the language list and a magnifier (+ makes the page larger, − takes it back), then the account and a door icon for Sign out. Chain Store has smaller tiles and Craftsman Workshop slimmer tabs on a short screen.
- Overview: "the default policy has no channel: problems are sent nowhere" no longer shows when they are. An import from Uptime Kuma makes one policy per set of notifications and names it on each monitor, with no default policy, so its alerts were sent while the notice said they were not; the notice (and the first-run step "choose an alert channel") now counts a policy named by a monitor. The overview's channel list is documented as it is: `success_rate` is null until a channel has sent something, and `last_error` is absent when there is none.
- Import and export: this product's own `monitors.conf` card is last, in the accent colour with a dashed edge, apart from the four tools you import from.

## v3.2.6 — 2026-12-01

**Public pages**
- The default public page at `/status` (added in 3.2.4) shows the announcement board and no monitor. It used to show every monitor tagged `public`, which would publish monitors of an installation that uses that tag for something else, and repeat the on-duty wall screen. A STATUSPAGE record, which says which monitors it shows, still takes its place. A page with no monitor no longer shows an overall state (the first screen sent by the server called a page with nothing judged yet an outage).

## v3.2.5 — 2026-11-30

**Limits**
- Free limits in a cluster: the shared configuration may have up to 300 monitors (it was 100), the same as a single installation, so going from one machine to a cluster never runs into a limit; each site's own configuration may have up to 30 (it was 100). Nothing already running is switched off: a site that has more than 30 of its own monitors keeps them and cannot add more. Accounts (5), a single installation (300) and nodes (3) are unchanged. The code, LICENSE, manual and every README say the same.

## v3.2.4 — 2026-11-30

**UI**
- Monitor list: the button that deletes the picked monitors showed `ui.mon.delete (1)` in every language; it now says "Delete" in the console's language, and a test fails when the console names a text that no language has.
- The actions on the picked monitors (pause, resume, check now, move, edit, delete) have a row of their own under the tabs that never wraps (it scrolls inside itself when short of room); the Quick add and Add buttons stay in place. "Quick add" and "Certificate expiry" have shorter names, the counts next to Pause and Delete are gone, and so is the query help line under the list.
- **Edit** (administrators): set the attempts and the interval of the picked monitors together (new `POST /api/v1/monitors/set`).
- Search keeps its first form: one box, the order beside it, Ctrl K. Clicking the box lists the ways to write a search (status, type, group, tag, `attempts:>=3`, `interval:>15`, a minus to leave out); a click adds one. The search box keeps its place whatever the page title, and the order shows only on the monitor list. The `interval:` term (`15`, `>15`, `<=5m`) is new, in the console and in the API's `q=`.
- Sidebar foot: the language has a full row (no name is cut), the zoom is a 100% / 125% switch, and the account and Sign out sit side by side in equal cells. In Classic the sidebar has its own tint, a clear edge and a rule under the logo.
- The Calm palette is a bright ocean blue instead of grey-teal.
- Themes: the **Starship** theme is removed (an account that had it falls back to Classic). Modern Dashboard keeps its logo in the top-left corner while the title and menu change. Craftsman Workshop has its title on the masthead's row (the list starts about 150px higher), readable index tabs and plain paper without ruled lines or binder holes. Chain Store has deeper tile colours, white lettering and readable buttons in every palette.
- Announcements: a public page exists at `/status` from the start (with no STATUSPAGE record it shows the announcement board and the monitors tagged `public`; the first record you define takes its place), and the page lists its address with Open and Copy. The wall screen's "Create a link for a TV" button is removed: a TV that does not sign in uses a read-only API token (`/wall#token=…`), as the manual says.
- Detail pass: action buttons in table rows are spaced (and wrap on a phone), the Events "site" picker keeps its label on one line, the file pickers look like the other buttons, the five import sources sit in one row, and the About card lines up.

## v3.2.3 — 2026-11-30

**Docs**
- The README screenshots (the monitor list, a failing monitor with each site's result) and the live demo are recorded again with a cluster of five sites (Los Angeles, Munich, Tokyo, Paris and Singapore) instead of three, and every README says so in its caption (the German one still named the old Chinese cities). The demo, and so the screenshots, open on Classic, the style of an installation that has not chosen another, not on a registered style. `scripts/demo/` has the configuration the recording is made with and the script that shapes it.

## v3.2.2 — 2026-11-30

**Command line**
- `unagikuma apply FILE`: one command to put a `monitors.conf` on a running server, for a pipeline that keeps it in Git. The server checks the file, `--dry-run` lists what it would change, the revision is raised by itself when the file's is not higher than the running one, and a file that changes nothing is not applied, so it can run on every push. A refused file prints its errors with their lines, exits with status 1 and changes nothing. It talks to the server's API (`--server`, an API token with the write scope from `--token-file` or `UNAGIKUMA_TOKEN`); it never follows a redirect with the token. The manual has a section with an example for GitHub Actions.

**UI**
- In the monitor list, a cluster of more than four sites showed only how many sites see a monitor up or down (✓3 ✗2), not which. The list is now laid out for five sites: each of them is shown with its result, as it was for up to four. Beyond five it names the sites that fail or are silent (up to three) and counts the rest: `sin ✗ tyo ✗ ✓3`.
- On a phone the banner of a node of a cluster ("This server is a node of the cluster …") no longer squeezes its text into a narrow column and pushes its buttons off the screen, which made the whole page scroll sideways. A banner's text now takes a line of its own and its buttons wrap below it.

**Docs**
- The manual has an **Upgrading** section (back up, then upgrade the standbys and members first and the master last, with the commands) and a **Going back to an earlier release** section (not supported; what the upgrade's own backup allows in an emergency, with the commands). A standby on the old release cannot open the state of a newer master, so the order matters.

## v3.2.1 — 2026-11-29

**Cluster**
- A standby whose copy of the master's state is older than `cluster.standby-stale` (15 minutes by default, 1 minute to 24 hours) opens a system incident, and it ends when the copy is fresh again. Until now a standby that failed to refresh its copy said so only on its own page, and the master and the notices did not; it was found when a takeover started from the old copy. A standby reports the age of its copy with its status (-1 while it has none yet, judged by how long it has been connected); a standby on an older release does not report it and is not judged, so a rolling upgrade raises nothing.

**Docs**
- Sign-in accounts and API tokens belong to one machine and are not copied between the machines of a cluster, and a takeover brings the people, contacts, node tokens, secrets and CA but not the accounts. The manual said that users came along, which was wrong; it now says what is copied and that the accounts a standby will need have to be made on it first. The README says the same in the cluster section.

## v3.2.0 — 2026-11-29

**License**
- Unagikuma is now under the Unagikuma Source-Available License 1.0 (see LICENSE), not the Business Source License 1.1. It never becomes open source: there is no change date and no change license. The free limits and the rules against getting around them are the same; the license now also says plainly that offering Unagikuma to others as a hosted, managed, embedded, OEM or white-label product, or a theme or branding pack of your own, needs a written agreement. Releases up to v2.6.37 (Apache License 2.0) and v2.7.0 to v3.1.5 (Business Source License 1.1) stay under the license they were published with.

**Themes**
- A style is now a theme pack: one folder `web/ui/styles/<id>/` with `theme.json` (id, registered, order, menu position, names by language) and `style.css`. The program no longer names any style: the list, the menu position and the names come from the packs, and a new style touches nothing else. The four shipped styles moved into the format with the same look and the same free trial. The style names left the locale files. `GET /api/v1/brand` lists each style's `chrome` and `names`; a style's sheet is now `styles/<id>/style.css`. See docs/styles.md.

**Data safety**
- If `unagikuma.key` is missing but the data directory holds saved secrets, the server and the import command now stop with a message instead of making a new key that cannot open them. A data directory without secrets still gets a new key, and two programs starting together get the same one (the file is written whole and never replaced).
- The import command syncs `monitors.conf` to disk before it replaces the old file, as the server already did.
- A failed import into a new data directory can be retried once the input is fixed.

**Stability**
- A check that crashes now ends its round without a vote and is run again next time; it no longer takes the process down. Periodic background tasks log a crash and carry on.

**Docs**
- The manual says that a monitor limited to some sites is not taken over when those sites are down.

## v3.1.5 — 2026-11-29
**UI**
- Compact monitor list and fix 4 theme layouts (#41).
  
## v3.1.4 — 2026-11-28

**Free limits**
- Without a licence a cluster may have 3 nodes, the master counted. The limit was written in the code but never took effect; now a fourth node is refused — joining with a join code, `POST /api/v1/nodes`, a hand-edited or imported `NODE` record — with 402 `quota_exceeded` and a message saying so. Nothing already running is dropped: a file that already has more nodes (a licence that ran out, a file edited while Unagikuma was stopped) keeps its nodes, the last version keeps running, and a banner names the limit. An expired or removed licence means 3 nodes again.
- A licence may state `max_nodes` (licence format 5). 0 or absent means no limit, and it never gives fewer than the free 3. Licences issued before this release carry no node limit and keep working as they did, with unlimited nodes.
- `GET /api/v1/license` answers `node_limit` and `free_nodes`; `GET /api/v1/overview` answers `node_over` to administrators when the cluster has more nodes than it may. Settings › Registration shows the nodes against the limit.
- A node joining through a master that refuses it for its licence now gets 402 `quota_exceeded` (it was 400 `invalid`).

**Site view**
- The seven-day trial of the site view is gone. What every other site sees of each monitor is always shown, on every installation, with or without a licence. `site_view` is no longer in `GET /api/v1/session`.

**Docs**
- The README, LICENSE and manual state the same free limits as the code: 5 accounts (every role counts), 300 monitors on a single installation, in a cluster 100 shared plus 100 in each site's own configuration, and 3 nodes.
- Corrected: the README said the audit log can be read for 3 days without a licence (reading it needs a registration; it is recorded either way), and that every interface style is free (Classic is; the four other styles have a seven-day trial).

**API**
- The OpenAPI document now describes what the server answers for `GET /api/v1/session` (`groups` only for a group-limited account, `scopes` holding only the scopes the caller has, `admin` included) and for a node that is offline in `GET /api/v1/overview` (`gateway` is null).

## v3.1.3 — 2026-11-27

**Security**
- Sign-in: five failed sign-ins from one address within a minute lock that address out for a minute, and the lock is applied before the password is checked; a successful sign-in clears the count. A flood of wrong passwords from one address no longer keeps the password checks busy for everyone else. As a backstop, at most eight password hashes now run at once (was two).

## v3.1.2 — 2026-11-27

**Breaking (API)** — scripts and integrations that call the `/api/v1` API must be updated:
- Path segments are snake_case: `alert_channels`, `app_profiles`, `bulk_delete`, `bulk_pause`, `channel_kinds`, `exit_countries`, `exit_suggest`, `join_codes`, `monitor_options`, `request_preview`, `same_check`, `saved_alerts`, `site_local`, `status_pages`, `status_support` (they had hyphens).
- Every list answers `{"items": [...]}` and is never null. Lists that were bare arrays now sit under `items`, and `GET /api/v1/people` answers `items` instead of `people`.
- Every DELETE answers 204 with no body; where a delete changes the configuration, its new version is in the ETag header. Before, some answered `{"ok":true}`.
- Every time in an answer is RFC 3339 with exactly three fraction digits (milliseconds).
- `POST /api/v1/settings/heartbeat/test` answers `configured`, `target`, `last_ok`, `last_try`, `last_error`, with null for "never" (it answered `Configured`, `LastOK` and so on).
- A node's `health` (in `GET /api/v1/nodes`) gives `gateway_rtt_ms` and `exit_rtt_ms` in milliseconds, and `local_nodes` gives `rtt_ms` and `skew_ms`; they were nanoseconds under other names.
- `PUT /api/v1/preferences` takes only `style`, `lang` and `timezone`, each a short name, in at most 4 KiB.
- Every failed If-Match answers 412 with code `record_changed`; bulk pause and delete, pause and whole-file saves answered `conflict`. A port or restart refusal answers 409 with code `conflict` (it said `invalid`).
- The OpenAPI document moved to `GET /api/v1/openapi.json` (it was `/api/openapi.json`).
- The cluster protocol between machines is unchanged, so a cluster can be upgraded one machine at a time.

**Security**
- Only an enabled administrator's API tokens authenticate. Moving an administrator to another role revokes their tokens. The token list shows each token's owner.
- Sign-in: at most two password hashes run at once, their memory is handed back after each, and an overall sign-in limit applies across all addresses. Failed logins from many addresses no longer drive memory up by gigabytes.
- The one-time setup token is kept in `setup-token` in the data directory (readable by the owner only). The log and the console name the file instead of printing the token, and the file is removed once the first account exists.

**Fixed**
- Public status pages load their styles and scripts again, also behind a reverse proxy under a path. The security policy now allows the page's own `<base>` (`base-uri 'self'`).
- Before its first checks, a status page says the checks have not run yet, on a neutral background. It used to say "Some systems are down" in white on white.
- `unagikuma restore` runs the same checks as a restore from the web UI: a database this version cannot open, or a configuration with errors, is refused and nothing changes. It refuses while the server is running and keeps the files it replaced in `restore-before-<time>`.
- Every wrong method at an API address answers a JSON 405 (code `method_not_allowed`) with an Allow header. An unknown API address answers a JSON 404. Write-only addresses answered GET with a plain 404 before, and every 405 was plain text.
- A signed-in account refused for its role is told that its role does not allow it, not that a token lacks a scope.
- A push to a token whose monitor is no longer a push monitor answers 404 like an unknown token, not 500.
- Rate tunables (`api.rate`, `api.login-rate`, `api.push-rate`, `cluster.join-rate`, `statuspage.subscribe-rate`) hold as soon as the configuration changes. Before, they only took effect after a restart, while the tunables page already showed the new value.
- Node anchors, peers and a request preview's query and headers are empty lists, never null.
- The 100th configuration change of a day carries on into the next day's revision numbers and says so. The manual explains the revision form.
- The console reads the API through relative addresses, so it also works under a path prefix.
- Craftsman Workshop: the account box is wide enough for the run mode in every language.
- The program no longer panics on bad built-in data. It reports the error and refuses to start.

**Changed**
- The OpenAPI document (3.1.2) describes every answer, with schemas taken from the code and checked against real answers. It also gives the session cookie's real name, all error codes, the push, health, metrics, badge and feed endpoints, and the error statuses. Every answer the server tests receive is checked against it, so the document and the server cannot drift apart.
- Dead code was removed, `routes()` was split by area, and the monitors.conf import was split into its steps.
- The browser tests use Playwright 1.65.1.

## v3.1.1 — 2026-11-27

**Fixed**
- A backup is checked before a restore is staged: a database written by a newer version (or from before 3.0.1) and a configuration that fails this version's checks are refused with the reason, and nothing is changed. Before, such a backup was accepted and the program would not start afterwards.
- The status line (the verdict chip with its counts) moved from the top bar to the Problems page.
- Under the top and bottom menus, the node, run mode, language, zoom and account are really on one line (a missing `display: flex` had kept them stacked). In Starship the bottom menu and these controls are one solid strip that the page no longer runs under, and its labels no longer overlap.
- Chain Store cards follow the palette in the dark palettes (they were white with pale text).
- Craftsman Workshop: the account box is wide enough for its text, the mascot keeps its own colours, and the open tab no longer covers the page's buttons.
- Starship: the alert channels dialog opens in full (the blur of the card behind it had cut it off) and is opaque.
- Under a top or bottom menu the page is centred on wide screens.
- Announcements lists the public status pages with their addresses, each with a Copy button.
- Languages are listed by number of speakers; Traditional Chinese now comes last.

## v3.1.0 — 2026-11-27

**Changed**
- Phones (860 px wide or less) get a short console: Classic layout only, and three tabs: Monitors, Alerts and notifications, Settings (general settings only). Any other address opens the monitor list, failing monitors first. The layout an account chose still applies on a computer. The other layouts' phone versions are removed.

## v3.0.3 — 2026-11-27

**Fixed**
- Each layout has its own menu again: Classic a sidebar on the left, Chain Store two columns of tiles on the left, Modern Dashboard a bar on top, Craftsman Workshop index tabs on the right, Starship a dock at the bottom. In 3.0.2 Chain Store and Craftsman Workshop had been turned into top menus.
- The search is one box again: group, failure count and retry interval sit behind its Filter button instead of next to it in the top bar.
- Under a top or bottom menu, the node, run mode, language, zoom and account are one quiet row instead of a large block.
- Modern Dashboard and Starship are readable with every palette: tables and cards no longer keep dark backgrounds from before the shared palettes.
- The layout is chosen only in Settings, Style and branding. The chips in the menu are gone; a small colour wheel on the logo shows that clicking it changes the colours.
- Craftsman Workshop: the page is centred again (equal margins on both sides), and the logo lines up with the page title above it.
- The logo loads from a relative address, so it shows in the demo (served under /Unagikuma/) and behind a reverse proxy that serves the console under a path.
- The demo is recorded again with this release, so the announcement board and the port setting show sample data, and it shows no paths of the machine it was recorded on.

## v3.0.2 — 2026-11-27

**Changed**
- Console layout is centred and aligned more carefully. Run mode and the node name live in the left sidebar (node name above run mode, run mode above the language selector). In top-menu themes the theme dock is centred and language, zoom and sign-out move to a centred footer; in bottom-menu themes they sit under the menu bar.
- Five layouts: Classic (default) plus Chain Store, Modern Dashboard, Starship and Craftsman Workshop. Colour comes from five shared palettes (Calm, Perfume, Country, Industrial, Passion); click the logo to cycle them. The palette chips were removed. Other console themes were removed.
- Search can filter by failure count, retry interval and group (`failures:`, `retry:`, `group:`).
- One announcement board, with a Markdown editor, preview, severity, schedule and pinning. Publishing changes and creating extra status pages were removed.
- External heartbeats carry `host`, `ip` and `agent` (`unagikuma <version>`). Status, problem count, monitor count and time were dropped.
- Traditional Chinese (`zh-TW`) is a full language, third in the list; the previous Chinese catalog is labelled Simplified Chinese (in Chinese).

## v3.0.1 — 2026-11-27

**Changed**
- Monitors with no group are visible only to administrators. An operator or viewer sees only the monitors in the groups they were given; with no groups assigned they see no monitors. (In 3.0, an account given no groups saw every monitor.)
- `TEAM` records, the `team=` option and the `team:` selector are no longer accepted (breaking). There is no rewrite of old files on start. Put monitors in a group with `group=` and assign that group to a user, or run a second installation.
- `tenant=` is no longer accepted, and the unused `tenant_id` columns are dropped from new and existing databases. There is no multi-tenant edition.
- The session cookie is named `unagikuma_session_<installation-number>`, so two installations on the same host no longer share a login. The console's saved language, style and view in the browser are scoped the same way.
- Without `--instance` (and without a name under Settings), the name shown in notifications is the host name plus the data directory's last component (`box-shop` for `--data /var/lib/unagikuma/shop`). A generic directory name such as `data` keeps the host name on port 8077, and uses `hostname-port` on another port. The cluster node name in `monitors.conf` is not changed automatically.
- `contrib/systemd/unagikuma@.service` runs a second installation (`systemctl enable --now unagikuma@shop`). On Windows, `service install --name` now starts the service under that name.

**Fixed**
- Starting a second server on a data directory that is already running reported an error that began with a capital letter (the message is unchanged in meaning).
- A Windows `.exe` built locally had been committed to the source tree; it is no longer in the repository.

**Docs**
- `docs/spec/monitors-conf.md` and the user manual no longer document `TEAM` records, `team=` or `tenant=`. The user manual covers several installations, the systemd template, and Windows `--name`.


## v3.0.0 — 2026-11-26

**Changed**
- Teams are gone; groups take their place, and the code behind both is much simpler. Every alert goes to the **alert channels**, set under Alerting › Channels (a monitor can still name its own policy). A user can be given monitor groups (`group=` on a monitor): they then see, and as an operator change, only those monitors; a user given no groups sees everything. To keep departments entirely apart, run a second installation in another directory. The first start of this release rewrites a file with `TEAM` records so that nobody sees or receives anything different (the old file is kept as `monitors.conf.before-groups`): the admin team's channels become the alert channels, another team's channels a policy its monitors name, its monitors get `group=<team>`, and its members those groups. The daily and weekly reports cover every monitor and go to the alert channels. Advanced › Teams, the teams API and `notify.daily-report-teams` are gone.

**Added**
- Several installations on one machine: start the program in another directory and it is a separate installation. Without `--listen` it takes 8077 or, when that is taken, the next free port up to 8099, and keeps it on later starts (`<data>/listen.port`); the address is printed at start. A second server on a data directory that is already running is refused instead of sharing its databases.
- A live demo of the console on GitHub Pages: a three-site cluster with sample data, read-only, every page and style. It is built from a recording (`scripts/demo`) and published by the `demo` workflow. The READMEs link to it and show new screenshots.

**Changed**
- The ISP style is redrawn as a network operations centre: a dark blueprint grid, a slim icon rail that opens over the page instead of a hidden drawer, panels with bracketed corners, monospaced figures, and failing rows and the problem count that pulse until handled. The Starship bridge style turns violet so the two dark styles no longer look alike, and the Retail chain table header is readable again.
- Every style keeps the page centred on a wide screen, with the navigation beside it.
- Fewer things to type. Adding or changing a user: the role is a drop-down, groups are clicked, and an operator's sections are picked from the regions and nodes instead of typed as names separated by commas (on a single machine the choice is not shown). A channel group's members are clicked from the existing channels. An import's section is chosen from a list and shown only in a cluster; the import's "section manager" choice is gone (give an operator sections when editing the user instead).
- Adding a user asks for the name, e-mail address and phone number in the same form, so the user can receive alerts at once.
- The Small business, Data centre and Modern dashboard styles are gone. An installation or account set to one of them falls back to classic.

**Fixed**
- A long site name no longer stretches a monitor row: it is cut short with the full name in the tooltip, and with more than four sites the row shows how many see ✓, ✗ and ⊘. The node form says names take up to 63 characters (letters, digits, `.`, `_`, `-`) and read best at 2 to 8.
- At a zoom of 125% or more, a dialog (such as adding a channel) and the menu ran past the bottom of the window; they now fit and scroll.
- On a phone, the ISP, Retail chain, Starship bridge and Atelier styles lost their menu: the menu button was hidden and the navigation spilled over the page. Every style now uses the usual menu drawer on a phone.

## v2.7.1 — 2026-11-26

**Added**
- In a cluster, each site's own configuration reaches the master as a copy (`<data>/sites/<node>.local.monitors.conf`, never applied, never sent on), so a site's own monitors survive the loss of its disk.
- On a node of a cluster, the console says that the shared configuration is changed on the master and links to it, and the buttons that would change it (quick add, add monitor) are greyed out instead of failing on save. This site's own monitors are still edited on the node.
- An import can go into this site's own configuration instead of the shared one ("Import into" in a cluster). On a node it is the only choice; a shared import there is refused at once, before anything is stored. An import is held by the same monitor limit as any other addition.
- In a cluster, a monitor that other sites check too asks them to check it at once the moment it first fails here, before the failure is confirmed. When the alert goes out after the retries, its site line says for each other site whether it was checked after the failure or gives that site's last word and how long before the failure it was — so it shows whether the target is down or only this site's way to it. Nothing ever waits for the other sites; an unreachable or slow site just shows its last word. Each monitor asks at most once in five minutes, many failures at once go to each site as one request, and only sites that prove their identity are heard.
- In a cluster, the monitor list shows what every site sees next to each monitor — ✓ normal, ✗ failing, ⊘ no recent word — so it is clear at a glance whether one site's way to a target fails or the target itself. Before, it was only on the monitor's own page.

**Changed**
- New logo: the eel and the bear in a green circle, in the console, the browser tab and the READMEs.
- Simpler monitor limits without a licence. A single installation may have up to 300 monitors in all — the shared configuration and the site-local one together, however they were added. In a cluster the shared configuration may have up to 100, and each site's own configuration up to 100 of its own, judged at that site alone. An import is held to the same limits; the separate 200-monitor import ceiling is gone. The registration page shows this site's own count in a cluster. The licence text and the READMEs say the same.
- The sites' observations an alert carries are read where the alert is sent, not in the engine loop: a slow disk holds back that one alert for three seconds at most, then it goes without the site line, and the checks and other alerts never wait. Before, the read happened in the engine loop and could hold up everything for up to ten seconds.
- A site's observation of a monitor counts as stale (⊘) after three missed checks and never sooner than three minutes, so a monitor checked every few seconds no longer flickers to unknown on a short network hiccup.

**Fixed**
- On a single installation the site-local configuration counts toward the monitor limit like the shared one. Before, it did not count at all. Saving one that would pass the limit is refused, and one changed by hand past it is not applied — the last one runs on.
- The monitor limit now holds at startup too. A monitors.conf grown past the limit while the program was stopped is not applied; the last version runs on and a banner says why. A first start has nothing to compare with: the file runs as it is, with the over-limit notice if it is over.

## v2.7.0 — 2026-11-25

**Changed**
- The registered styles are redrawn so each one changes the whole layout, not only the colours, and there are three more. Small business: a floating icon rail that opens on hover. Data centre: a green terminal with a function-key bar for navigation. Retail chain: big coloured touch tiles and coupon-shaped cards. ISP: a wallboard whose navigation is a drawer at the left edge and whose failing rows are solid. New: Modern dashboard (a navigation bar across the top), Starship bridge (a dock at the bottom over a starfield, glass panels) and Atelier (index tabs on the right edge, ledger pages). On a phone every style keeps the usual drawer. The free seven-day trial covers all of them.
- Unagikuma is now licensed under the Business Source License 1.1 (see LICENSE). Production use is free within the free limits — 100 monitors, 5 accounts, an import may bring the count to 200 — without getting around them and not as a hosted service for others; beyond that a commercial licence is needed. Each version becomes Apache License 2.0 four years after it is published. Releases up to v2.6.37 were published under the Apache License 2.0 and stay under it.
- An import may now take the number of monitors to 200, down from 300.
- No flood of messages when many monitors fail at once. Nobody is sent more than 20 alerts a minute (`notify.backstop-max`, `notify.backstop-window`); a person is someone in the contact directory (phone and e-mail together) or an unknown address, and a chat room is one recipient. When anyone an alert goes to has had their share, the whole alert waits for one summary through the same channels, listing every held alert with its target, ordered by address. Before, the limit was 3 a minute per channel, new problems had a share of their own, recoveries and escalations were never held, and the summary named only the first ten monitors.

**Fixed**
- Alerts no longer blame an address block. Several monitors in one /24 failing used to be called "a network failure: the segment, its switch or its uplink", in alerts and summaries alike, though an address block says nothing certain about switches or links; a target that does not answer is now said to be unreachable, nothing more. A refused connection was counted as a network failure too; it now says what it is: the host answers, but nothing accepts the connection on that port, so the service is not running or not listening.
- In a summary of held alerts, alerts on the same address are listed by port, not by monitor name.
- Adding a monitor past the monitor limit through the API is answered 402 `quota_exceeded`, like the account limit, instead of 400 `invalid`; the diagnostic is still included.

## v2.6.37 — 2026-11-25

**Added**
- The web UI can now be served under a path prefix behind a reverse proxy (for example `/uk/`): pages, assets, the API and the sign-in all stay inside the prefix when the proxy sends `X-Forwarded-Prefix` and is listed as a trusted proxy.
- A first start whose monitors.conf has errors no longer stops the program. It starts in repair mode — the web UI is up, nothing is monitored yet, and the file can be fixed in the editor; saving a correct configuration starts monitoring without a restart. A configuration that was already running is unchanged: its last good version keeps running, as before.

**Changed**
- Importing from Uptime Kuma keeps every check's timing as it was: retry intervals are carried over (they could be lost before, which made retries happen more often than in Uptime Kuma), timeouts are no longer shortened, and a check whose interval is missing says which default it will run at.
- Gatus and Checkmate imports now bring over everything they can instead of refusing the whole file when one item cannot be carried over; every item that is not carried over is listed with its reason. More Gatus conditions are understood, Checkmate's status windows become attempt counts, and Nagios services whose host is only named — by a host group or a service — get that host, marked as made up in the report.

**Fixed**
- Webhook channels with a form body and a custom template now send values intact: a value holding `&` or `=` stays one field's value. Use `{{raw .X}}` in the template for a value that must be sent unescaped.
- The notice that a cluster node has gone down now says when the node was last in contact.

## v2.6.36 — 2026-11-25

**Added**
- Licences can now carry a monitor limit of their own, next to the account limit; a licence without one allows any number of monitors.
- The four registered styles can be tried free for 7 days before a licence is needed; the style picker shows how many trial days are left.

**Changed**
- A free (unregistered) installation now allows 5 accounts and 100 monitors; the two gateway monitors Unagikuma adds by itself do not count towards the 100. Adding a monitor beyond the limit is refused — in the web UI, through the API and in a hand-edited configuration alike — while everything already there keeps running. Importing from another tool, or restoring, may bring the total up to 300 instead, and the import report says how many monitors there are afterwards; an installation above its limit shows a notice until it is back under it or registered.
- The audit trail — viewing it, exporting it and checking its integrity — is now registered-only. It is still recorded either way.

## v2.6.35 — 2026-11-25

**Changed**
- Licence files are now signed with ECDSA P-521 (licence format version 3), replacing the Ed25519 signatures of earlier releases. The old keys and format are retired outright: a licence issued for an earlier release is not accepted by this one, and a reissued licence file is needed to register. Everything else about licences — what they lift, the account limit, the audit window — is unchanged.

## v2.6.34 — 2026-11-25

**Added**
- Four scenario styles — Small business, Data centre, Retail chain and ISP — are now the registered styles. A registered installation can set any of them for an account or as the installation default; without a licence they are listed in the style picker but cannot be used. The wall and summary views now follow the installation's style too; before, they always used the classic look.

**Removed**
- The fifteen legacy styles are removed: modern, relic, legend, starship, rune, aurora, nebula, ocean, sunset, forest, sakura, dune, neon, glacier and ink. The classic style stays, and stays free. An installation or account still set to a removed style falls back to classic on its own.

## v2.6.33 — 2026-11-22

**Changed**
- In cluster alerts, the per-node summary now marks each node with a symbol that works without colour: ✓ for normal, ✗ for not normal and ⊘ for unreachable. The old circle/cross/tilde marks are gone, and the summary no longer appends the up-count fraction or the gateway/uplink reading — a delivered alert could only ever show those as fine, so they carried no information.
- The daily report's title now labels its host count as "down or unreachable" instead of folding unreachable hosts into "down".
- A notification delayed by less than a minute now shows the delay in seconds (for example "[delayed 30 s]") instead of "0 min".
- Removed data fields that were defined but never populated: the notification quorum value, the monitor votes/quorum data and the node witnesses count. The `{{.Quorum}}` and `{{.AckURL}}` notification template variables are removed with them — a template that still names one is refused at configuration-check time, so remove the name to save that channel.

**Fixed**
- When the server restarts after an abnormal exit and the previous shutdown left no heartbeat to measure from, the notice now says the downtime is unknown instead of reporting a made-up "0s". The event data no longer carries a downtime value in that case either.
- A public status page no longer claims an overall "ok" before anything has been judged: with no monitors, or only monitors that have never produced a verdict, the overall status is "unknown". It turns "ok" only once a monitor actually holds an ok verdict.
- A monitor that has never been measured no longer shows a latency of "0 ms". The interface shows "n/a", and the API's `latency_ms` is null until the first measurement, the same way `uptime_24h` already behaves.

## v2.6.32 — 2026-11-22

**Fixed**
- Branding changes (instance name, logo and icon) now require registration, like the other registered features. Styles are unchanged and stay free for everyone.
- When an upgrade adds the two gateway monitors to an existing installation, the addition is now recorded in the event stream and the audit log instead of happening silently.
- The two gateway monitors are pinned to the top of the monitor list, in that order, whichever sorting the list uses.
- The degraded status pill in the calm theme now meets the 4.5:1 contrast minimum.

## v2.6.31 — 2026-11-22

**Added**
- The /api/v1 API now has a machine-readable OpenAPI spec. The server serves it at /api/openapi.json, and every release archive ships it as docs/openapi.json. A test compares the spec with the real routes on every run, so the two cannot quietly drift apart.
- Releases now include a CycloneDX SBOM (unagikuma-v2.6.31-sbom.cdx.json) listing the exact modules in the build.
- Release checksums are signed. SHA256SUMS.sig and SHA256SUMS.pem are published with each release, and the README's "Verifying downloads" section shows how to check them with cosign before trusting a download.

## v2.6.30 — 2026-11-20

**Fixed**
- Operators can no longer use a secret or redirect an administrator's check through a `$DEFAULT`.
- Upgrading from a release before v2.6.28 with `warn=`/`crit=` on a PUSH monitor no longer stops the server from starting: the options are removed once and the original file is kept as `monitors.conf.before-push-options`.

## v2.6.29 — 2026-11-20

More of the review's findings.

**Fixed**
- A Redis-like page that lacks some INFO fields (Valkey, KeyDB, a managed service) is still Redis: the missing numbers are absent from the value, only a page without the identifying field is refused.
- No more "critical → critical" state events, and a value already in the check's own text is not added again ("Inlet = 31 °C · 31 °C").
- A service target written as a URL gets one clear error (host and port only; account and database go in their own options).
- `unagikuma probe -h` prints help. SNMP port and sensor indexes are kept per community and user.
- Kuma-style notifications: `tags` is an array, `description` is the monitor's own, `timezone` is a zone name.
- The daily report no longer counts the gateway monitors the installation adds.
- Incidents show as `#5` instead of the long internal id (the whole id stays as the tooltip).
- The code for registered-only styles is gone: every style was already free.
- Interface: the Run mode icon is drawn, the sign-in title is no longer squeezed by the language box, and a monitor's details name the common metrics (latency, HTTP status, packet loss, certificate days, clock offset) instead of showing their keys.

## v2.6.28 — 2026-11-19

A review by a tester: two critical and six high findings, and most of the medium ones.

**Fixed**
- A target answering "NaN", "Infinity" or 1e999 made every monitor list come back empty; such values are refused where they are read, never stored, and an answer that cannot be encoded is a 500 with a reason.
- The account limit could be passed with requests at the same moment; the count and the insert now share one transaction.
- Operators could read any saved secret by adding a check that sent it to their own server; records that use `${secret:…}` or `${env:…}` or run an SQL query are now the administrators'.
- SNMPv3 checks whose passwords are secrets could not be saved from the web page or the API.
- With 1000 monitors the list was unusable: it draws 200 rows (more on request), applies changes once a second and filters after typing pauses.
- warn=, crit= and unknown options on a PUSH monitor are refused instead of looking set.
- Importing another Unagikuma names what it would do here: secrets of this installation sent to its addresses, alerts going to a team or policy that exists here; team members are not carried over.
- Limits mean one thing: `5m` on a time is minutes, `1Gb` is refused (bits or bytes?), `1d12h` is 36 hours, no temperature below −273.15 °C.
- Values kept for a change rule belong to the definition that produced them; a redefined, deleted or renamed monitor leaves none behind. The new tables reserve `tenant_id`.
- "N notifications sent" counts what was delivered. A value beyond its limit is its own reason class.
- SQL checks are stopped by the server when the check gives up (`statement_timeout`, `max_execution_time`).
- The packet budget also covers DNS, NTP, SNMP and syslog checks.
- The daily report preview is as restricted as the weekly one.
- The built-in team is called the default team (with a localized Chinese role name).
- Chinese: application field names and the messages of value rules and Redis are translated.
- Phone width: batch buttons only when rows are ticked, the toolbar wraps.
- Documentation, README and command-line help follow the product (APP, `$QUORUM`, import sources, `docs/value-types.md` in the packages).

## v2.6.27 — 2026-11-19

**Fixed**
- The outbound packet budget (`probe.max-pps`, 200 a second) held back every check, not only pings and UDP: with thousands of HTTP or TCP monitors on short intervals many went unchecked. It now applies to pings and UDP checks only.
- The monitor list and the overview slowed down with the square of the number of monitors. With 20,000 monitors a page of the list took 2.7 s; it now takes about 0.2 s.

## v2.6.26 — 2026-11-19

**Changed**
- Registration: without a licence the audit log shows the last 3 days (export and the integrity check need a registration), and up to 5 accounts can be added. All interface styles are free. A licence no longer limits nodes, has no tiers and lists no features (registered means all of them); it never gives fewer than the free 5 accounts.

## v2.6.25 — 2026-11-18

**Added**
- Config & import can import another Unagikuma's `monitors.conf`: what is already here is left alone (importing a file twice adds nothing), a monitor with a taken name is added under a new name with its `parent=` following, a taken channel, period, team or status page name keeps the one here. A secret the file names but this installation lacks blocks the import until it is added.
- Config & import is now Import and export, with two downloads: *Configuration only* (`monitors.conf`, no accounts, secret values or history) and *Everything* (one passphrase-encrypted archive with accounts, secrets and their key, settings and history). The old Settings › Configuration backup tab is gone.
- A backup can be restored from the same page: the archive is checked and kept, and the next start of the program puts it in place, keeping the files it replaces in a `restore-before-…` folder (a failed restore puts everything back). Cancel it while it waits.
- The monitor list's search takes `failed:2`, `failed:>=1`, `-failed:1`: monitors whose check has failed that many rounds in a row.

**Fixed**
- A monitor edited so that it must be checked again showed PENDING for a whole interval if it was paused and resumed meanwhile. A resumed monitor, and one with no result yet, is now checked at once.
- "Check now" answers with the result (`HTTP 200`, or why it failed) instead of "queued".
- The first-run screen said "No permission" when the setup token was wrong. It now says the token is wrong, where to copy it from and that restarting prints a new one.
- Every text of the console is translated in all 13 other languages (some were still English).

**Changed**
- Settings: the System tab is gone, its cards sit under General; Style and branding and Audit come just before Registration.
- Status pages › Wall screen now also holds the managers' summary.
- The overview no longer says "Not probed: …" under the internet gateway.
- The Sport theme is removed (accounts that had it get Calm); the Country theme is a little earthier and lighter.

## v2.6.24 — 2026-11-15

**Added**
- `warn=` and `crit=` on an application or Redis monitor can join two to four comparisons with `and` or `or`: `crit="busy>50 and queue>100"`.

**Fixed**
- Limits that could never work (same number for warn and crit, a limit below zero on a count, over 100%, a unit that does not fit the field) are refused when the file is checked.
- A text and a number are no longer judged on the same value; an SNMP port's limits need `value=`.
- `change=` now judges a rise from 0; a counter not yet listed by the application is 0, not a failure.
- `query=` refuses locking reads (`FOR UPDATE` and the like).
- The top bar's state label is readable in every theme.

**Changed**
- Five application fields whose meaning was not certain are no longer offered (Redis `master_last_io`, Traefik `reload_failures`, Apache `cpu` and `rps`, MinIO `open_fds`).
- The automatic gateway monitors head the list.
- `unagikuma probe` applies `warn=` and `crit=` to its reading.

## v2.6.23 — 2026-11-15

**Added**
- APP profiles for Prometheus, etcd, Caddy, RabbitMQ, Grafana, Traefik and MinIO, each run on the real application.

## v2.6.22 — 2026-11-15

**Added**
- REDIS monitors can judge a number of `INFO` with `field=`, `warn=` and `crit=`: clients, memory, hit rate, evictions, replication. Verified on Redis 7.0.15.
- POSTGRES and MYSQL monitors can judge the number a `query=` returns (one read-only `SELECT`). Verified on PostgreSQL 16 and MariaDB 10.11.

## v2.6.21 — 2026-11-15

**Fixed**
- The HAProxy profile read a metric HAProxy does not have (`haproxy_backend_up`) and failed on every real HAProxy; it now reads backend and server status as HAProxy names it, and a frontend in TCP mode (no HTTP counters) reads too.
- The Nginx, Apache, Lighttpd, PHP-FPM and HAProxy profiles were run on the real applications; each says the version.

## v2.6.20 — 2026-11-15

**Added**
- Application status pages (type APP): Nginx, Apache, Lighttpd, PHP-FPM and HAProxy, read through profiles kept as data.

## v2.6.19 — 2026-11-15

**Fixed**
- SNMP `expect=` on a number matched part of it (10 matched 100); it is now exact, and `expect-num=` compares.
- DNS `expect=` on an address or name matched part of it; it is now the same address or name.
- Value rules on a counter OID compared its ever-growing total; they now judge its rate.
- A limit whose unit does not measure the value (500Mbps on a percentage) is refused; so is crit lying nearer than warn.
- SNMP uptime is read as seconds, as shown.

**Added**
- `>=` and `<=` limits.
- Value types: what each option may judge, in docs/value-types.md.

## v2.6.18 — 2026-11-15

**Added**
- Rune style for registered installations: carved titles, corner brackets, framed status plates; its fonts are built in.
- Ten wallpaper styles for registered installations: Aurora, Nebula, Ocean, Sunset, Forest, Sakura, Dune, Neon, Glacier and Ink.

**Fixed**
- Starship's background grid did not show.

## v2.6.17 — 2026-11-15

**Added**
- Three page styles for registered installations: Relic, Legend and Starship.

## v2.6.16 — 2026-11-14

**Added**
- Page styles: Classic or Modern, chosen per account, with a default for everyone.
- Branding for registered installations: product name, logo and browser icon.

**Fixed**
- Contrast of warning text and pending labels.

## v2.6.15 — 2026-11-14

**Fixed**
- Value rules on an SNMP `oid=` check never fired.
- Value rules that get no value now show the monitor as degraded.
- `{{monitorJSON}}` and `{{heartbeatJSON}}` in Kuma templates print JSON.
- Contrast of the status page banner, status colours and sidebar text.

## v2.6.14 — 2026-11-14

**Added**
- SNMPv3 with authentication and encryption.
- SNMP port checks by name: traffic, utilisation, state and speed.
- SNMP temperature sensors, with Huawei, H3C and Cisco tables.
- Value rules for any number a check reads: limits, sudden change, duration.
- Value card on the monitor page.

## v2.6.13 — 2026-11-14

**Added**
- Perfume theme.
- Weekly report.
- Daily report up to four times a day.
- Monitor list sorted by clicking a column.

**Changed**
- Settings: internet gateway, external heartbeat and backup have their own tabs.
- Interface size: 100% or 125%.
- Page tabs and view switches look different.
- Live-update status no longer replaces the run mode label.
- Adding a region needs two or more nodes.

**Removed**
- The auto theme and the failures filter menu.

**Fixed**
- Paused monitors kept sending repeat and escalation alerts.

## v2.6.12 — 2026-11-14

**Added**
- Interface size: 100%, 125%, 150%, 200%.
- Ping monitors for the LAN and internet gateways.
- Failed checks marked on the latency chart.
- Monitor list filter by failures before an alert (`attempts:1`).
- Common values to pick for interval, timeout and failures.

**Changed**
- Larger small text; path view fonts made consistent.

**Fixed**
- Daily report through an Uptime Kuma webhook template showed an empty monitor that was DOWN.

## v2.6.11 — 2026-11-14

**Added**
- Five new themes: Country, Industrial, Calm, Sport, Passion.
- Suppressed alerts can be opened per day and per reason.
- Time periods are made from days and hours.
- Daily report: send time, teams and channels.
- Channel headers field; channels can be renamed.
- Health card shows the DNS servers in use; custom DNS servers.

**Changed**
- Users and contacts merged under Alerts › Users.
- Expiry is a tab on the monitors page; quick add is the main button.
- Account settings open from the user name in the sidebar.
- Monitor options match each monitor type.
- Change notices moved to status pages.

**Removed**
- Theme packs and the Appearance tab.

**Fixed**
- Gateway shown on Windows.
- Uptime Kuma channel headers imported.
- Channel edits keep options not shown in the form.

## v2.6.10 — 2026-11-13

**Added**
- Uptime Kuma webhook templates work as pasted; imports keep them.
- Channel forms show the request in each service's own format, with ready-made bodies.
- Delivery rules are set on the channels tab.
- Simpler external heartbeat form: GET or PUSH, host information and credentials as fields.
- Internet gateway chosen by city.

**Changed**
- Menus renamed and reordered; run mode shown in the top bar.
- Monitor list, status pages and problems pages tidied; expiry moved under problems.
- Channel kinds grouped by type, with search and sorting.
- Bright and Modern themes redesigned; themes picked from colour dots.
- Change-notice templates, team form and monitor options easier to use.
- Dialogs open over the page content.

**Fixed**
- First-account setup appears even when the browser holds an old session cookie.
- Form validation messages follow the interface language.

## v2.6.9 — 2026-11-13

**Added**
- Custom SMS and voice gateways (`custom-sms`, `custom-voice`): an operator's own HTTP interface, one request per number, with `{{.Phone}}` and the message names in the address, headers and body. They follow the contact directory like the provider channels. The generic webhook is shown as a custom webhook.
- Status pages can be edited (title and the monitors shown) and deleted, and another one added at any time. Only creating one was possible, and the form went away once a page existed. `PUT` and `DELETE /api/v1/status-pages/{name}`.
- The channel form: the built-in kinds are grouped too (chat robots, e-mail, SMS and calls, custom). The message template has buttons that insert a name at the cursor, ready-made templates (short, detailed, one line for SMS) and a preview of an example problem as it is typed (`POST /api/v1/channels/preview`). DingTalk and WeCom mentions are picked from the contact directory or set to everyone. The time period is chosen from the defined ones, inside or outside it (`GET /api/v1/periods`).
- SMS, voice-gateway and WhatsApp channels take `prefix=`, put in front of every message, such as `【Beijing host1】`, so the reader knows which site sent it. Aliyun and Tencent Cloud SMS start with their approved signature instead.
- **Advanced** in the sidebar holds the settings most installations set once: appearance, teams, regions, tunables, API tokens, secrets and UDP keywords. The old addresses still open them.
- **Settings › General › Internet gateway** can be chosen two ways. **By country**: pick one of 12 countries or regions and the public resolvers local to it are measured from this host. **Detect automatically**: this host's public address and country are read from two fixed HTTPS services (what `curl ifconfig.me` does), the route out is traced in Go (what traceroute does; it needs root or CAP_NET_RAW and is skipped otherwise), and the fastest resolver of that country and the first public router on the way out are proposed. Only listed addresses, or routers on this host's own route, are measured; no shell or external program runs; one run every 20 seconds at most; nothing is saved until the administrator picks one.
- 95 more channel presets, 112 in all, grouped in the channel menu by kind and region: team chat (Rocket.Chat, Webex, Zulip, Zoho Cliq, Nextcloud Talk, ClickUp, Signal, Threema …), China, Japan and Korea (QQ through OneBot and Milky, KOOK, WxPusher, PushDeer, Chatwork, KakaoWork, Dooray!, JANDI …), incident tools (Alerta, GoAlert, Grafana OnCall, ilert, incident.io, Squadcast, SIGNL4, Splunk On-Call, PagerTree, GitLab alerts …), WhatsApp (Meta Cloud API, Z-API and Zenvia for Brazil and Latin America, WAHA, Evolution …), SMS (Infobip, Vonage, Plivo, Telnyx, MessageBird, Unifonic and Taqnyat for the Gulf, Ooredoo …), e-mail APIs (SendGrid, Brevo, Resend) and automation (Zapier, n8n, IFTTT). Incident tools resolve on recovery. That covers 98 of the 111 Uptime Kuma notification kinds, 42 of 43 in Gatus and all of Checkmate's; the rest need request signing or a login step (AWS SES, Web Push, Nostr, Microsoft Graph) or are single-vendor stores.
- Template function `digits` keeps the digits of an id so it can be a JSON number.
- Quick add takes `icmp 9.9.9.9`, and its examples stay visible under the box, to copy or insert, down to one with every option: `https://pay.example.com name=pay title=payment-gateway team=admin region=global scope=wan group=payments tags=env:prod,tier:1 policy=default`. A line with more than one target is refused instead of keeping the first and dropping the rest.

**Changed**
- The search box sits next to the page title instead of at the far right of the top bar.
- The screens tab keeps the on-duty wall screen only; the managers' summary is no longer offered as a wall link.
- The overview's texts are worded for operators, and the cluster summary says what the per-site design does: each node checks and alerts on its own, the others' observations are for reference. It still described the majority vote that 2.6 removed.
- The contact form shows name, status, e-mail, phone and the daily report; the channels follow the addresses until they are picked by hand, and the department, linked login and `@name` are under More. The status (active, on leave, moved, left) says what each one does.
- The site-local configuration is `local.monitors.conf` (`site-local.conf` is renamed at startup) and shows its file name. A missing `$FILE` line is added on save, a short form such as `ping 8.8.4.4` is answered with the full line to write, and the errors say what a monitor line looks like. On a single machine the section stays hidden until the file holds something.
- A new status page is titled "<this host> Unagikuma notice board", and the form says the title can be changed at any time.
- The managers' summary is opened from the report tab, signed in; its form no longer makes links with a token.
- On a wide screen the pages sit in the middle, with the top bar lined up.
- Themes: Mist is now Bright, Graphite is now Modern and Violet is now Egypt (papyrus, lapis lazuli and terracotta), with new colours. A theme chosen before stays chosen.
- **Configuration** in the sidebar is named after what it mostly shows: the configuration and its history.

## v2.6.8 — 2026-11-12

- Update golang.org/x/crypto to v0.59.0.

## v2.6.7 — 2026-11-12

Every channel kind was sent problems, recoveries and a long daily report through stand-ins that check requests the way the real services do, and through the real services with wrong credentials. What that found:

**Fixed**
- A long message, usually the daily report, went over the limit of WeCom (2048 bytes) and was refused. Every chat kind and preset now cuts a message to its service's limit at a line, and the last line says how many lines are left out.
- More than 20 alerts a minute to a DingTalk robot were lost: the robot refused them and nothing sent them again. A channel never sends more than its service takes in a minute (`notify.service-limits`); the rest wait and a long queue becomes one summary.
- An alert that no channel delivered counted towards `notify.max` and was only sent again at the repeat interval (30 minutes); after three failures the incident went quiet without anyone having been told. It no longer counts, and is sent again after `notify.failed-retry` (2 minutes, doubled each time up to the repeat interval). The system channels are told once, not at every try.
- `Retry-After` of a rate-limiting service was not read. The next try now comes when the service says; if that is longer than `notify.retry-after-max` (30s), the next channel takes the alert.
- `rate=` and `retries=0` on a channel had no effect.
- A wrong webhook token that the service reports under HTTP 200 (Feishu, DingTalk, WeCom) was tried three times, so the next channel got the alert 9 seconds late. It is tried once.
- An alert showed `<no value>` for a name its template did not know. It is empty, and such a template is reported: refused in the console, a `template_problem` warning in a file.
- A `webhook` with `method=GET` carried nothing: its `url=` may now hold names.
- A failed delivery says why, not only "HTTP 400": the service's own words follow.
- A Twilio call was read by the English voice whatever the language, emoji and brackets included. It is read in the message language, without them.
- The daily report lists services that failed at the same moment by name instead of in a different order each day.
- The diagnostic of a channel test no longer lists an issue without an address; the case is the `no_recipients` field, as in `people/lookup`.

**Added**
- `template=` (the **Message template** field) sets the text of problems and recoveries on chat, e-mail, push and Twilio channels; **Test** shows it filled with an example. New names: `{{.StatusText}}`, `{{.KindText}}`, `{{.ReasonText}}`, `{{.DurationText}}`, `{{.Started}}`, `{{.Icon}}`, `{{.Class}}`. The option used to be accepted and ignored.
- `at=` mentions people on DingTalk, WeCom and Feishu: `all`, or phone numbers (Feishu: user ids).
- Channels for Pushbullet, LINE (Messaging API), ClickSend SMS, Datadog events and Apprise API.
- The manual lists every channel kind, the names a template can use, and how limits, retries and falling back work.

**Changed**
- SMS and voice channels take the daily report only with `report=yes`. It used to fill an approved alert template with report text, and ring every morning.

## v2.6.6 — 2026-11-11

**Fixed**
- A master that restarts after a take-over joins the new master within a few seconds, also when it never learnt the new master's own identity. It checks the new master through the cluster CA and looks for it every 2 seconds for the first two minutes. It used to need about a minute, and both machines acted as master until then.
- A promote sent to a server that is already the master (for example a request repeated after a client timeout) is refused. It used to take over again at a higher term and forget which master it had replaced, so that master's rejoin was refused as a duplicate node name.
- A bare `standby=127.0.0.1:8077` is accepted again: it is read as `https://127.0.0.1:8077`, with a `standby_scheme_added` warning. 2.6.5 refused such a file and would not start.
- `POST /api/v1/people/lookup` no longer lists an empty issue when nobody would be notified. The case is a separate `no_recipients` field.
- `POST /api/v1/incidents/{id}/silence` accepts the duration wrapped as `{"record": {"duration_s": …}}` as well as flat. A wrapped and a flat duration that differ are refused.
- API errors are in the caller's language (the `Accept-Language` header, or the console's language), with a `Content-Language` header. They were always in English.
- Counted texts use the right plural in French, Portuguese, German, Spanish, Hindi, Bengali, Urdu, Russian and Arabic.

**Accessibility**
- Every console page and the public status page pass the WCAG 2.1 A and AA checks of axe-core in all seven themes. Form fields are tied to their labels, the segmented controls are tabs, code blocks can be scrolled with the keyboard, links in text are underlined and faint texts have enough contrast.

**Changed**
- The command line reads passwords and the terminal width without golang.org/x/term. The only modules besides the standard library are golang.org/x/crypto, x/net, x/sys and modernc.org/sqlite.

**Internal**
- Long functions in the importers, the configuration reader, the engine, the store, the checks, the start-up and the server are split into smaller ones. Behaviour is unchanged; no function outside the tests has a cyclomatic complexity above 30.
- New tests run the command line against a real installation, translate every API error message, check every plural form, and restart a replaced master in three ways (by address, by name, after losing its peer list).

## v2.6.5 — 2026-11-11

**Fixed**
- A replaced master that learns of the new master from its notice, and whose join is then refused (for example by the rate limit), keeps the offer and tries it again every 15 seconds while its code is valid, also after a restart. It used to stay outside the cluster.
- A master keeps the identities of its standbys within seconds of their joining, not up to 30 seconds later. A master lost right after a standby joined could not recognise the new master when it came back, and waited for its notice.
- A member refused because another member is taking over at the same time is told so, instead of being told that another master is already running.

**Security**
- Built with Go 1.27.4, which fixes an HTTP server crash in the standard library (GO-2026-6859).

**Tests**
- End-to-end tests run real clusters for the cases above: two promotes at once, a promote after a handover round trip (master killed or frozen), rejoining while refused and after a restart, several machines joining from one address, and editing a file whose revision counts 1, 2, 3.
- The browser test expects the Settings entry that team members have had since 2.6.3 for their own password.

## v2.6.4 — 2026-11-11

**Fixed**
- A master replaced by the same-term tie-break, whose first rejoin request was refused (for example by the rate limit), retries every 15 seconds, also after a restart. The retry loop never ran, so such a node stayed outside the cluster.
- Two members promoted at the same moment no longer both become master. A member waiting to take over shows it to its peers; the higher term goes ahead, and at the same term the smaller node name, and the other promote is refused.
- A member that was master once and handed the role back promotes to a term above the cluster's, so its take-over is not undone when the old master returns. A forced promote from such a member is no longer refused either.
- A configuration whose revision counts 1, 2, 3 … can be edited in the console and over the API. The first edit moves it to a date revision, which used to be refused as a jump of more than 1000000.
- `unagikuma probe` reports a warning (a certificate inside its warning days, loss above the threshold) as `warn` and exits 2; it used to say `ok`.
- `unagikuma restore` accepts its flags after the archive too.

**Changed**
- Joining, rejoining, retiring and node requests without a valid token have their own rate limit per address, `cluster.join-rate` (30 a minute), apart from sign-ins. Several nodes joining one after another from one address no longer run into the five sign-ins a minute.
- A preview from `POST /api/v1/import/{source}` carries an `Unagikuma-Import` header that says to send the same body with `?apply=1` to import. The manual describes the API import.

## v2.6.3 — 2026-11-11

**Fixed**
- A master replaced by a higher term rejoins as a replica without a restart (join URL works when listen is `:8077`; CA-signed rejoin offer with nonce / no replay; only after Reach confirms the winner).
- Channel **Test** uses the same active-contact directory as real alerts by default. An empty whitelist is not reported as success. Optional connection-only mode is labelled as such.
- A manual take-over (promote) is refused while the current master still answers, since it would make two masters; move the role with a handover from the master. It can be forced for a master that runs but is broken. Two members promoting at once are still refused as before.
- A secret that the configuration still uses can no longer be deleted. Deleting it used to make the file invalid, so every later edit was refused until the secret was put back. The refusal names the records that use it.
- Operators and viewers can change their own password (**Settings › Account**). An API token cannot change a password.
- HTTP and TCP checks of a name that resolves to both IPv6 and IPv4 try the other family when the first does not connect: `localhost` with a service listening on IPv4 only is no longer reported down. `family=4|6` still pins one.
- `unagikuma probe` and **Check now** apply the default certificate expiry thresholds (`probe.cert-warn-days`, `probe.cert-critical-days`) like running monitors do.
- HTTP checks follow up to 10 redirects, as the error message says (they stopped at 9).
- `/healthz` no longer says "replaced by a newer master" once that server has rejoined as a member.
- Running a Checkmate or Gatus import again skips what the first run brought over, instead of failing on the names it already added. The same name for a different check still stops the import.
- `GET /api/v1/reports/summary` refuses a `range` other than 7d, 30d or 90d instead of quietly answering for 30 days.
- A Telegram bot token without the `number:` part is refused when the channel is saved, not when the first alert fails. An Aliyun reply without a result code says so instead of an empty error.
- `unagikuma node revoke` fails for a node that has no token; `unagikuma report incident --format` checks the format before reading the incident; `unagikuma version` refuses extra arguments.

**Removed**
- On-call rotations, the **On call** page and its stand-ins, swaps and response-time statistics. A group that still has `rotate=`, `handoff=`, `start=` or `tz=` keeps loading with a `rotation_removed` warning and notifies all its members. The `oncall.*` tunables have no effect and stay only so old `$SET` lines remain valid.

**Changed**
- Default `notify.channel-retries` is 2 (about 2s then 5s). Permanent errors are not retried. Explicit `0` still means no retries. Probe retries are unchanged.
- Startup and the System page warn when the UI is served over plain HTTP. The listen address is unchanged; agent traffic on the same port remains pinned TLS.
- An HTTP monitor with both `basic=` and `bearer=` gets a `conflicting_auth` warning: only `bearer=` is sent. The configuration spec now lists the `invalid_option` and `unknown_secret` diagnostics.


## v2.6.2 — 2026-11-10

**Fixed**
- Pausing or resuming a monitor is local to the site where you do it. It no longer goes to the master, does not write `disabled=yes` into the shared configuration, and does not change other sites. A replica can pause while the master is unreachable. Shared `disabled=yes` in the configuration file remains a default; resume on one site overrides it only there.

## v2.6.1 — 2026-11-10

**Changed**
- The project moved to https://github.com/githubflyideas/Unagikuma. The README, the console's links and the status page footer point there. Nothing changes for running installations.

## v2.6.0 — 2026-11-10

**Added**
- Teams own monitors. The built-in admin team owns every monitor without `team=` and cannot be deleted or renamed. `TEAM` records list `members=`, `channels=` and `mode=all`. What a member may do follows their account role: administrator, operator or viewer.
- Regions: `region=` on monitors, **Settings › Regions**, and moving monitors between teams and regions in bulk (one audited change). The monitor list filters by team, region and tag, and quick add fills in the team and region.
- Notifications follow the teams. A team's monitors are sent to its channels. Channels with `system=yes` carry the system's own notices and the problems of a team whose channels are not set or failed; the team's administrators are told in those cases. On a monitor, `mute=yes` sends nothing and `system-channel=yes` sends to the system channels.
- Contacts have a status: active, on leave, transferred or left. E-mail and SMS go only to active contacts in the directory; anything else is left out and logged. `contacts.notify-admins` (off by default) tells the team's administrators, once a day per channel.
- The daily status report is sent per team (**Notices & status › Daily report**, `notify.daily-report-teams`, default `admin`), each on its own monitors. A person can switch it off in **Contacts**, and a channel with `report=no`.
- On a cluster node, pausing and resuming a monitor are passed on to the master, which writes them; acknowledging stays with the site's own incident.
- Under the logo: the edition (registered or not) and the version.
- Configuration diff: side by side, changes only, or unified.
- A `tenant_id` column is reserved in the core tables. It is not used.

**Changed**
- The configuration file is `monitors.conf`. `monitors.bind` (and a node's `master.bind` and `site-local.bind`) is renamed at startup, and backups with the old name are still accepted. The record syntax is unchanged.
- `POLICY` records that only list channels become team channels at startup. A copy of the file is kept as `monitors.conf.before-teams`. Policies with timing options keep working from the file. The **Policies** tab is gone.
- Channel addresses missing from the directory are added to it once on upgrade, so nothing stops being sent.
- The top search uses the monitor list's syntax and status filter; the monitor page no longer has a second box. List pages scroll inside the list, under a fixed header.
- **Run mode** (formerly Settings › Nodes) is in the sidebar. The wall screen and the managers' summary are under **Notices & status**.
- The Problems page shows its site selector only in a cluster.
- Status pages have no Atom link. A registered installation can change the footer line.
- The Paper and Ink themes are removed; saved choices move to Mist and Graphite.
- Channels, contacts, teams and regions are changed by administrators only.

**Upgrading a cluster**
- Upgrade the nodes before the master.

## v2.5.0 — 2026-11-07

**Added**
- Every audit entry made through the web UI or the API says which sign-in and which browser or program it came from: people who share one account, even behind one office address, can be told apart. Settings › Audit shows a sign-in tag and the browser for each entry; click a tag to list that sign-in's changes, or filter by it. The configuration change each action makes (`config.apply`) carries the same tag. The CSV export has two more columns at its end, `session` and `user_agent`; the API takes `session=`.
- `--audit-retention` (or `UNAGIKUMA_AUDIT_RETENTION`), 30d to 3660d, default 730d: how long the audit log is kept at least.

**Changed**
- The audit retention can no longer be shortened from the web, so nobody can clear the log from there. Settings › Tunables shows `retention.audit` without letting anyone change it, the API refuses it, and a `retention.audit` in the configuration only ever makes the retention longer than the server's.

## v2.4.3 — 2026-11-07

**Fixed**
- A standby could fail to copy the master's state, and so take over with an old copy or none. Its copies and the nodes' connections were held to the login limit of five a minute per address even with a valid token, so a few sign-ins or configuration changes from the same address, or several nodes behind one NAT reconnecting together, got them refused. Only requests whose token fails count against the limit now.
- Messages and the overview say "node" where they said "probe node" in every language, not only English and Chinese.

## v2.4.2 — 2026-11-07

**Fixed**
- Settings › Nodes no longer offers **Add node** or **New token**: both printed commands for the probe-only agents that are gone since 2.2, which only failed. Machines are added with **Join code**, now the page's main button. `unagikuma node add` and `node token` say so instead of printing the agent commands.
- Every message of a cluster names its site the same way, by node name: problems and system notices used the node name and the node title in turn ("[b]" and "[Site B]"), and the master's messages named no site at all when it kept the default name. A single machine still names none.
- Messages and the overview say "node" where they said "probe node".

## v2.4.1 — 2026-11-07

**Fixed**
- Targets that all fail at once are alerted on time when this host's network works. A machine watching only a few sites took their failing together for its own outage and held the alerts back for 10 to 15 minutes, and could report an outage of its own that never happened. Before an internet failure becomes an alert the host now also asks reference points on the internet (`localnet.references`, by default 223.5.5.5, 1.1.1.1 and 8.8.8.8 on TCP 443): if any answers, the failure is the target's.
- A machine watching sites in fewer than three networks recognises its own uplink outage: the reference points that do not answer count as evidence too. It holds the alerts while the outage lasts and sends one summary when it is back, as machines watching more sites already did.

**Changed**
- The manual describes clusters as they work since 2.2: every machine checks and alerts on its own, and probe-only agents, `quorum=`, partial escalation and the emergency webhook are gone. The tunables that no longer do anything say so.
- `localnet.exit-target` is only shown on the path view; the reference points replace it in the check before an alert.

## v2.4.0 — 2026-11-07

**Added**
- Two more themes: Sky (light blue) and Violet (purple).
- Theme packs (Settings › Appearance): upload a zip with your colours, and on a registered installation your own product name, logo and browser icon, used in the console, notifications and reports, with "Powered by" optionally left out of status pages. Packs can be exported, go into backups and are taken over by every site of a cluster. An example is in docs/theme-pack-example.

- Wall screen (`/wall`) for a TV in the operations room: every monitor as a large hexagon, problems first, counts and a clock, a loud banner when data stops arriving. It opens signed in, or from a read-only link made under Settings › Appearance.
- Summary for managers (`/summary`): whether everything is running, availability over 7, 30 or 90 days against the period before, incidents, average time to recover, downtime, a daily chart, what needs attention and the latest incidents. Read-only, printable, opened signed in or from a read-only link.

**Changed**
- The console's sidebar logo and the browser tab icon use the new logo.
- The sidebar has its own shade in every theme, a step apart from the page, and the current page is marked with an accent bar.

**Fixed**
- A team member's incident report could still label a kept configuration change with the whole file (monitors.bind); it is now labelled with the member's own monitor.

## v2.3.0 — 2026-11-06

**Added**
- Import monitors from Checkmate (its `monitors.json` export) and Gatus (its YAML configuration), on the command line and under Configuration › Import. HTTP checks are moved; anything that cannot be moved exactly is listed and stops the import.

## v2.2.2 — 2026-11-06

**Fixed**
- A newly joined site starts checking and alerting right after it joins. It used to wait for the next periodic copy of the main server's state, up to five minutes. The main server now sends the copy as soon as the site connects, and lists the site as online only once it has that copy.
- Recovery messages are never held back by the flood guard. When many alerts went out in a short time, a recovery could be folded into the "alerts held back" summary, leaving people unsure whether the problem was over.
- Messages from a server still using the default site name no longer repeat the product name in the subject ("[unagikuma] [Unagikuma] …").

**Changed**
- Five display tones from white to black: Paper, Mist, Slate, Graphite and Ink, plus "System", which follows the device. Earlier "light" and "dark" settings carry over as Paper and Ink.
- Status labels are solid colour blocks, and tables have alternating row shading, so states read at a glance in long lists.

## v2.2.1 — 2026-11-06

**Fixed**
- Incident reports for a team member no longer show configuration changes to other teams' monitors. A change that touched both this monitor and another one used to carry the whole change into the report, with the other monitor's name and values; now only this monitor's part of the change is kept.

## v2.2.0 — 2026-11-06

- Each site in a cluster now monitors and sends alerts independently, even when the main server is available. A problem may produce alerts from more than one site.
- Alerts and recovery messages include other sites' latest results, with out-of-date results marked. This information provides context; it does not control alerts.
- Acknowledging an alert affects its source site. Changing the main server is still manual.
- Back up before upgrading. Older probe-only nodes need manual migration to full servers. See the [cluster upgrade guide](https://github.com/githubflyideas/Unagikuma/blob/v2.2.0/docs/per-site-upgrade.md).
- Container images are no longer published. Use the downloadable application or run it as a system service.

## v2.1.1 — 2026-11-05

**New**
- E-mail channels can send through the machine's own mail system (`via=sendmail`), the way Nagios and cron do: no server, port or password to set, whatever runs behind the `sendmail` command (postfix, sendmail, exim, OpenSMTPD, msmtp, ssmtp, nullmailer, dma). `program=` names a sendmail command in an unusual place. Nagios contacts are imported this way when the machine has one.

## v2.1.0 — 2026-11-05

Version 2.1: teams. Several teams share one installation and its checks, each sees and changes only its own monitors, and when the shared infrastructure fails the managers of the teams it affects are told. Contacts now always have a way to be reached. Nothing changes until a team is defined.

**New**
- Teams (**Settings › Teams**): people who own monitors, each with one role per team (manager, operator, viewer); a person can be in several teams and manage several. A monitor joins a team with **Team** in its form (`team=NAME`, also through `$DEFAULT`); monitors without one are the shared infrastructure. Teams are `TEAM` records in monitors.bind, so they reach every node with the configuration. The monitor list shows the team and filters with `team:`.
- Teams are isolated from each other. A team member sees only their teams' monitors, incidents, events, reports and maintenance windows (and only the state of shared monitors theirs depend on); managers and operators change only their teams' monitors, viewers read. Everything else, from channels to the raw configuration, stays with administrators: an API route is closed to team members unless it was reviewed for them, so new routes are closed too. Live updates and incident reports are filtered the same way.
- Team notifications: a team's monitors use the team's `policy=` unless they name their own. When the shared infrastructure fails, the managers of the teams it affects (those with monitors depending on it, or every team when none does) are told right away through their own contact channels, and told again when it recovers. **Settings › Teams** names managers who cannot be reached.
- A team's managers change their own team's people, title and description under **Settings › Teams**; creating and deleting teams and changing a team's policy stay with administrators.
- Whoever an escalation step told about a problem also gets its recovery notice.

**Changed**
- A contact always has a way to be reached: at least one valid e-mail address or phone number (both are checked), and **Notify via**, the e-mail, SMS or voice channels the system uses to reach them directly. Contacts added while saving a channel, or imported from the channels, are reached through those channels; older contacts without one are marked in the list.
- The user manual is in English only; the separate Chinese manual is gone. The web UI and the README stay in 15 languages, and each README links to the English manual.

**Fixed**
- Saving a channel, policy or other record under a name a monitor already used replaced that monitor. Names of another kind are now refused.

## v2.0.0 — 2026-11-04

Version 2.0: servers in a cluster keep monitoring and alerting on their own while the master is out of reach, checks are more careful with the targets they share, and monitors.bind starts with a plain `$FILE` line. Files and data from 1.x are read and upgraded as they are.

**New**
- Every server that joined a cluster is a replica, like a secondary DNS server: it keeps a copy of the master's configuration, secrets and data, and when it cannot reach the master for `cluster.replica-after` (1 minute) it checks, stores and alerts on its own until the master is back. Every message names the site that sent it (`[site]` in the title, `site` in webhooks).
- Node status is judged by majority: every node checks the others and reports what it reaches, its own health and how its notifications went out. A node is reported down only when more than half of the cluster cannot reach it; a node in the minority reports itself cut off instead.
- After a split, what a replica recorded on its own is merged into the master: history, incidents, decisions and audit entries are tagged with site and term, each site keeps its own audit chain, and incidents show which site recorded them.
- Promoting a replica keeps this site's records and merges them in, and shows how old its copy is. A replaced master that comes back rejoins as a replica, offers its data, sends its agents to the new master, and a configuration that diverged meanwhile is kept aside under **Nodes**. Configuration versions carry their term.
- Site-local configuration (**Nodes › Site-local configuration**, `site-local.bind`): monitors, channels and policies of one server only, checked there in every role and never overwritten by the master.
- Monitors that check exactly the same thing (one service watched by two teams, say) are pointed out by `unagikuma check` and, while you type, by the monitor form. `share=yes` lets one use the other's check instead of sending its own (`probe.share-window`, 10s); each keeps its own thresholds, incidents and notifications. The form also says how many other monitors watch the same host.

**Changed**
- monitors.bind starts with a plain header line instead of an SOA record: `$FILE revision=2026110401 interval=1m retry=15s timeout=5s attempts=3`. Only `revision=` is required; `master=` and `admin=` are optional. New installations write it; existing files with `@ IN SOA … ( … )` are read exactly as before and need no change. The web UI and messages now say "revision" instead of "serial".
- A UDP check that only proves the port is not closed (L1: `SYSLOG`, `snmptrap`, unknown ports) no longer counts silence as OK on its own: a host that is switched off cannot say the port is closed either. The host is pinged alongside (or knocked on over TCP without ping permission); silence is OK while it answers, UNKNOWN when it does not, and a failure when it is reported unreachable. `host-check=off` keeps the old reading.
- Pings and weak UDP checks of the same address start at least a second apart on each node (`probe.same-target-gap`). A host watched by several people, or a ping next to a few UDP ports, no longer gets them in one burst, which devices answer only in part.
- PING checks fail when more than half of their echo requests go unanswered (`probe.ping-loss`, 50%); before, only a total loss failed. `loss=` on a monitor still wins, and `loss=0` keeps the old behaviour.

**Fixed**
- Pages and the menu badges stopped updating while live events kept coming faster than their refresh delay, as they do with a few failing monitors on short intervals: each event pushed the refresh back. They now refresh at most a moment after the first event.
- Two UDP checks with the same fixed source port (`src-port=`) at the same time: the second could not bind it and failed. They now take turns; a port that stays busy, or that another program holds, leaves that round UNKNOWN.
- A PING check with `size=8` reported an internal error when an ICMP error came back.
- A UDP reply that only came after a retransmission had its latency measured from the retransmission, so a service that needed a second try looked fast. It now counts from the first request.
- The UDP echo check failed on a stray datagram that arrived before the echo; it now waits for the echo and fails only if nothing else came.

## v1.5.6 — 2026-10-30

**New**
- Moving from Uptime Kuma or Nagios is no longer a preview. `unagikuma import kuma|nagios` prints a clear report (imported / needs a look / not imported, each with what to do) and saves it as text and Markdown in `<data>/import-reports/`. `--dry-run` checks everything without changing anything; running it again adds only what is new.
- Uptime Kuma: 1.23 and 2.x databases (also while it runs), nested groups, maintenance windows, status pages, push URLs that keep working, ntfy, Gotify, Pushover, Teams, PagerDuty and more notification types, passwords and tokens stored as secrets. On a new installation the first Uptime Kuma account becomes the administrator.
- Nagios: point it at `nagios.cfg` and the files it names and `resource.cfg` are read; quoted Debian plugin arguments, passive checks (push monitors), DNS, NTP and SNMP checks are understood; plugins come over paused until they are in the check-scripts directory.
- The imported records go in one tidy block at the end of `monitors.bind`, in sections headed by where they came from, aligned like `unagikuma fmt`.
- `unagikuma reset-password` asks for the new password twice without showing it, lists the users when the name is wrong, and `--generate` makes a random one.

- Incident reports: each incident has a report of what led up to it, how it was detected, who was told when and on which channel (and what was held or merged, and why), and how it recovered, with whether this host was watching all along. Open it from **Report** on the Problems page, download it as Markdown, HTML or JSON, or write it with `unagikuma report incident ID`.
- Every decision about an alert (queued, sent, failed, held, released, merged, dropped, suppressed, acknowledged) is recorded, so a missing or late alert can be explained afterwards.
- Problem notices say what kind of failure it is: the service itself, a network segment, not certain yet, or this host's network. Webhooks get it as `class`.
- A channel sends at most 3 alerts a minute (`notify.backstop-max`, `notify.backstop-window`); the rest come as one summary at the end of the minute. Escalations and system notices always go out; new problems have a share of their own.
- The audit log is tamper-evident: `unagikuma audit verify` and **Check integrity** find changed, inserted or removed entries. It also records sign-ins, backups, restores, imports, password resets and what the system did by itself, highlights high-risk entries, filters by risk, address and time, and exports CSV or JSON (`unagikuma audit export`).
- `unagikuma reset-password --revoke-tokens` also revokes that user's API tokens.
- On call: a month or week calendar of who is on call each day (`GET /api/v1/oncall/calendar`), and swapping two shifts (`POST /api/v1/oncall/swap`), on top of stand-ins.
- Monitors: tick monitors and **Pause** or **Resume** them together (`POST /api/v1/monitors/bulk-pause`, one change to the file).
- Certificates now warn 62 days before they expire (`probe.cert-warn-days`, was 21), also for monitors imported from Uptime Kuma; thresholds you set yourself are kept. The overview lists certificates inside that window, and the expiry list is now called **Certificate validity**.

**Fixed**
- On call: response times were counted for whoever was scheduled, even when a stand-in since cancelled, or the next member because the person on call could not be reached, took the alert. They now count for whoever was told.
- On call: shifts of hours (such as `rotate=12h`) moved by an hour at each daylight saving change; they now keep their local handoff times like day shifts. A handoff time the clocks skip happens when they resume, and one that happens twice is the first.
- On call: handoffs were always read in the server's time zone, so a server running in UTC handed over at the wrong hour for a team elsewhere. `tz=` gives a rotation its own time zone.
- On call: the recovery of a problem went to whoever was on call when it recovered, so a stand-in (or the person before a handoff) who was told about the problem never heard that it was over, and the next person got a recovery for a problem they never saw. It now goes to the person who was told.
- A local outage whose last reply and first failure came at the same instant was not recognised, and its failures were alerted.
- A problem that began while the disk was full got no recovery notice.
- A service that failed on its own shortly before this host lost its network was taken back as part of the outage.
- When this host's DNS resolver stopped answering while targets checked by address still answered, it was taken for a lost uplink; it is now recognised as the resolver, and its summary says so. An HTTP check that runs out of time before its name resolves says the name could not be resolved.
- A crash notice that could not be sent during a local outage was lost; the outage summary now names what could not be sent.
- After the process was stopped or the VM paused for a while, "Host overloaded" was reported on resume.
- A notice no longer repeats its reason ("No response within the timeout — no response within the timeout").
- The local-outage summary gives the time the network came back, not the time that was confirmed a minute later.
- `unagikuma check` now finds channel settings the server would refuse.
- A monitor added to a group from the web UI is aligned like that group's records.

## v1.5.1 — 2026-10-29

**Upgrading from v1.0.0**
- The database gets a table for on-call stand-ins on the first start; v1.0.0 then refuses to open it, so make a backup first (`unagikuma backup`) if you may want to go back.
- Announced changes, status pages and the daily report moved from Alerting to **Notices & status**; bookmarks to their old addresses still work.

**New**
- On call: `rotate=daily|weekly|Nd|Nh` on a contact group makes it a rotation that notifies only whoever is on call, and tries the others in turn only when that person cannot be reached; `handoff="mon 09:00"` sets when shifts change and `start=` the date from which the first member is on call. The **On call** page shows who is on call now and the next shifts, creates rotations, arranges stand-ins (someone covers for a while; the order stays), and measures MTTA and MTTR over `oncall.stats-window` (30 days), counting each incident for whoever was on call when it opened.
- The Problems page lists setup problems that keep alerts from reaching anyone: no channel, a default policy without channels, recipients missing from the contacts, broken check scripts. Its menu entry gets a red dot while there are any.
- The monitor list: tick monitors (or all of them) to check them now or delete them together; each row has an Edit button, and clicking a row opens the monitor's page. **Add monitor** and **Quick add monitors** sit together. `POST /api/v1/monitors/bulk-delete` deletes several monitors in one configuration change.
- The internet gateway of *Where it breaks* is set under **Settings › General** (8.8.8.8 by default, empty turns it off); its label on the path view links there.
- The sidebar lists Monitors before Problems, and On call and **Notices & status** get their own entries.
- **Configuration › monitors.bind** keeps only the copy button; the error banner offers to view the configuration rather than to edit it.
- A new logo: the eel and the bear.

## v1.0.0 — 2026-10-29

The first stable release. The `monitors.bind` syntax is frozen as version 1 (see `docs/spec/monitors-bind.md`): later 1.x releases read every file this one accepts the same way.

**Upgrading from v0.2.0**
- Make a backup first (`unagikuma backup`, or Settings › Backup) if you may want to go back: the history moves to a new layout on the first start, which takes a moment on large installations, and older versions then refuse to open it. A copy of the previous `core.db` is kept as `core.db.bak-N`.
- Monitors get a stable id. Renaming one in the web UI or the API keeps its history, incidents and push token; when renaming by hand in the file, write `was=OLD` once.
- The container image is `ghcr.io/githubflyideas/unagikuma`.
- Addresses used by e-mail, SMS and voice channels get a red dot until they are in the new contact directory: **Alerting › Contacts › Import them** adds them all at once. They are still sent to meanwhile.
- Uptime shows "—" with the share watched until a monitor has been watched for `uptime.min-coverage` (10%) of a window, instead of a figure from a few minutes of data.
- The "unhandled" count now includes regional and low-priority incidents and no longer counts UNKNOWN monitors, so the sidebar, the overview and the problems page always agree.
- One recipient that does not exist no longer fails a whole e-mail; SMS and voice channels send number by number.

**New in 1.0**
- Contact directory (**Alerting › Contacts**): channels only send to people in it; someone marked as left stops receiving alerts and their login and API tokens stop working; addresses refused as nonexistent `contacts.bounce-threshold` times (3) are no longer sent to; unknown addresses are flagged with a red dot on the channel, the policies using it and the Alerting menu. Channels can name people as `@handle`. New addresses are offered for the directory when a channel is saved, and `unagikuma check` reports the same problems.
- Announced changes (**Alerting › Changes**): planned work is announced through a policy or channels, reminded before it starts (`changes.reminders`), holds the monitors it touches in maintenance, can post a status page notice, and ends with a receipt (done, rolled back, cancelled). Searchable history with CSV export; the notice templates can be replaced.
- `DOMAIN` checks watch when a domain's registration expires (RDAP, or WHOIS where a registry has none); **Monitors › Expiry dates** lists every domain and certificate.
- Status pages render their first screen on the server: they read at once, without JavaScript and in search results. Status pages can be created from the UI.
- Changing a failing check (timeout, keyword, target) keeps its incident instead of closing it and paging again for the same outage.
- Acknowledgements are kept as a history with who, when, through what and the note; the first acknowledgement time is kept.
- API: every record has an etag for `If-Match` (412 when someone else changed it), creates accept `Idempotency-Key`, monitor lists page with `limit`/`cursor` in stable id order, and `/monitors/id:N` addresses a monitor by id.
- Writing back from the UI keeps option order, quoting and column alignment; `$VERSION 1`; `unagikuma fmt [--check]` and `unagikuma check --json`; URLs with a query are always targets.
- `/metrics` describes the monitoring host too: rounds started, dropped and late, history writes, database size, memory, live connections. Every engine event is also one structured log line.
- Nodes announce their check types: a node too old for a check is not sent it and is shown as needing an upgrade.
- The raw history shrinks to `storage.low-disk-raw` while the disk is nearly full; script directories given relative to the working directory work.
- The first-run guide adds registering who receives alerts and publishing a status page.
- The monitor form: the check type is a dropdown grouped by kind; host and port are separate fields, and an empty port uses the type's default without writing it into the target; DNS checks have their own fields for the name to look up, the record type and the expected answer; the group field suggests the existing groups.
- **Configuration › monitors.bind** shows the file read-only, with copy and download; monitors, channels and policies are changed on their own pages. **Import** shows Uptime Kuma and Nagios as two sources to pick from.
- *Where it breaks* draws the internet gateway (`localnet.exit-target`) as a small mark under the internet targets. It is pinged only once an internet target fails; while they all answer it is shown as not checked. The line to the internal targets shows as working when the gateway cannot be judged but those targets answer.

**Also since v0.2.0**
- A first-run guide on the overview: add the first monitors in one box, add a channel, put it in the default policy; each step ticks itself off.
- The command palette (Ctrl+K): type an address to add it, `host:?` for the UDP keywords, `ack NAME`, `silence NAME 1h`, `check NAME`, or part of a name to open a monitor.
- The monitor drawer says why a monitor did or did not notify: maintenance, its parent is down, this host's own outage, only some nodes failing, soft state, acknowledged, silenced, the notification limit, a policy without channels.
- The monitor page header no longer overlaps on phones.
- Service checks: `REDIS` (login, PONG, optional role=master/replica), `POSTGRES` (md5 or SCRAM login, SELECT 1, ssl=yes), `MYSQL` (native or caching_sha2 login, ping, ssl=yes), `GRPC` (the standard health check), and `DOCKER` (a container on each probing node: running and healthy). Without credentials the database checks prove the server answers. Uptime Kuma's Redis, PostgreSQL, MySQL, Docker and gRPC monitors are imported as these (without passwords).
- DNS checks can require an exact answer set with `expect-all=`, so an added or replaced record fails.
- Time periods: `office IN PERIOD "mon-fri 09:00-18:00; sat 10:00-14:00"`, and `period=office` (or `period=!office`) on a channel to use it only inside (or outside) them.
- Contact groups: `ops IN CHANNEL group members=feishu,oncall-sms` notifies all members at once and succeeds when any of them does.
- Escalation: `escalate=30m:leader,2h:director+sms` on a policy notifies more channels while an incident stays open and unacknowledged.
- Event handlers: `handler="restart.sh $SERVICESTATE$ $SERVICESTATETYPE$"` on a monitor runs a script from the check-scripts directory on each state change, with the Nagios macros and `UNAGIKUMA_*` variables; only administrators may set it.
- SMS and voice calls through Aliyun, Tencent Cloud and Twilio.
- Status pages: announcements with severity and resolution, upcoming maintenance, e-mail subscriptions with double opt-in (`subscribe=`), an Atom feed, and an own host name (`domain=`) that serves nothing but the page.
- Licence quotas: a licence that limits nodes or accounts refuses adding more beyond it (when adding a node, a machine joining, creating an account or importing accounts); nothing already there is switched off. Settings › Registration shows the usage. Without a licence there is no limit.
- A user manual in English and Chinese (`docs/manual.md`, also in the release archives), and a shorter README with a tour of the UI.
- Fixed: the overview and the monitor list stayed blank once a channel had delivered notifications (a missing import in the channel statistics).
- A standby whose copy of the master's state fails tries again after `cluster.standby-retry` (30 seconds, three times) instead of waiting for the next sync.
- End-to-end tests in CI: browser tests of the web UI (Playwright) and a master failover with real processes (`go test -tags e2e ./e2e/`).
- Nagios import (`unagikuma import nagios DIR`, or Configuration › Import): hosts, services, commands, contacts, contact groups, time periods and event handlers, with templates resolved. Common plugins become native checks, others EXEC checks running the same plugin; services depend on their host.

## v0.2.0 — 2026-10-28

- The event log and the monitor timeline read in the UI language: events record a message code and its values, and the UI writes the text. Events recorded by earlier versions keep their English text.
- Known issue: the overview and the monitor list go blank once a channel has delivered notifications; fixed in v0.3.0.

## v0.1.1 — 2026-10-28

**Upgrading from v0.1.0**
- The default port is now **8077** (8066 collided with another common tool). Pass `--listen :8066` to keep the old one; agents installed with the old address need their `--server` URL updated.
- Built with Go 1.27.3; no reachable known vulnerabilities in the dependencies.
- API: latency is reported as `latency_ms` and captured packets as `request_hex`/`response_hex`.

**Fixes**
- Secret values no longer appear in evidence, details or the packet viewer, wherever they occur in the request or response.
- A host started without network no longer sends one alert per monitor; a dead site on a working network still alerts at once.
- New, redefined or resumed PUSH monitors get a full period before they are late.
- Status page `select=` accepts the same selectors as maintenance windows.
- URLs with a query string (`?a=b`) can be saved from the UI and the API.
- Paused and maintenance states show the same everywhere; a slow monitor that fails no longer sends "degraded ended" first.
- Quorum percentages, durations and numeric options refuse NaN, infinities, negative and overflowing values.

**New**
- `/healthz` for load balancers and containers, `/metrics` in the Prometheus format.
- A new console look, dark by default: the overview shows where a failure is on the way out (node → gateway → uplink → internet gateway → targets) for every probe node, a one-line verdict, every monitor as a honeycomb (or as a vote matrix with several nodes), what needs attention and the alerts held back this week. The sidebar folds to icons. Clicking a monitor opens it in a side drawer (how the round was decided, its path, what happened, its record); the monitor list has a honeycomb view; phones get the path as a list; vote verdicts are translated.
- A check path on each monitor: this host → gateway → internet exit (8.8.8.8 by default, `localnet.exit-target`) → target, so a broken uplink is told apart from a broken site. The exit is for display only and never holds alerts.
- Registration: the audit log can be viewed with a licence; everything else stays free.
- Script checks (Nagios plugin compatible), Uptime Kuma database import, master handover with a warm standby, daily status report — all experimental in this release.

## v0.1.0 — 2026-10-23

First public preview. One binary, one machine, everything included.

**Monitoring**
- HTTP(S) checks with status, keyword, JSON path and certificate-expiry assertions; TCP with TLS and send/expect; ICMP ping (unprivileged when the system allows it); UDP checks that speak the real protocol of DNS, NTP, SNMP v1/v2c (and v3 discovery), TFTP, ONC RPC, time and syslog by keyword, plus raw send/expect.
- Every check reports its depth (L1 sent, L2 port answers, L3 service answered correctly) and a specific reason when it fails.
- Push monitors compatible with Uptime Kuma push URLs.
- Soft/hard states with retries; incidents with acknowledgement, silences, reopen windows and notification limits.
- Detection of problems on the monitoring host itself (gateway, uplink, DNS, sleep or stalls): affected checks are held instead of alerting on every target, and a summary is sent afterwards.

**Probe nodes (optional)**
- Run `unagikuma agent` on other machines to check the same targets from several places; a single machine needs none of it.
- Each round is decided by a quorum of the nodes, so one site's broken link does not page you; a failure seen from only some nodes is shown as partial and, if it lasts, becomes one low-priority regional alert.
- Agents connect out to the master over TLS on the same port, pin its certificate and use a per-node token that can be rotated or revoked. They receive only the checks they run; secrets stay in memory.
- Nodes that drop out are reported, and judgement continues with the remaining ones.

**Notifications**
- Feishu/Lark, DingTalk, WeCom, Telegram, Slack, Discord, email (SMTP) and webhooks, with presets for Bark, Gotify, ntfy, PagerDuty, Opsgenie, Pushover, Matrix, Mattermost, Microsoft Teams, Google Chat, PushPlus and ServerChan.
- Policies with fallback or broadcast chains, repeats, delays and limits; deliveries survive restarts and are logged with their result.
- External heartbeat URL so you also hear about it when the monitoring host goes down.

**Configuration and UI**
- `monitors.bind`: one readable text file, editable in the browser or by hand, validated before it is applied, with history and one-click restore.
- Web UI with overview, problems, monitors with heartbeat bars and live updates, latency charts, configuration editor, channels and policies, tunables, API tokens and encrypted secrets.
- Public status pages and SVG badges.
- 15 languages for the UI and notifications, with right-to-left layouts for Arabic and Urdu.

**Platforms**
- Static binaries for Linux (amd64, arm64, armv7, 386, riscv64), macOS (amd64, arm64), Windows (amd64, arm64) and FreeBSD (amd64).
