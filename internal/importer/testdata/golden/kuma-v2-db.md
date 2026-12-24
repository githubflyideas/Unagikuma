# Migration report: Uptime Kuma 2.x → Unagikuma

2026-10-30 09:00, kuma.

| | |
|---|---|
| Imported | 40 monitors, 10 notification channels, 9 notification policies, 1 maintenance window, 1 status page, 1 account |
| Needs a look | 10 items (imported; see below) |
| Not imported | 4 items (see below for what to do) |

Added to `monitors.conf`.

## Monitors

| Name | Type | Checks | Group |
|---|---|---|---|
| no-maintenance-banner | HTTP keyword | https://example.com/ | Production |
| postgres-port | TCP port | db.internal.example:5432 | Production |
| website | HTTP | https://example.com | Production |
| www.example.cn | HTTP | https://www.example.cn/ | Production |
| api-health-json | HTTP JSON | https://api.example.com/health | Production / API |
| api-with-headers | HTTP | https://api.example.com/v1/ping | Production / API |
| login-page | HTTP keyword | https://example.com/login | Production / API |
| gateway | Ping | gw.example.com | Staging |
| website-2 | HTTP | https://staging.example.com | Staging |
| a-very-long-monitor-name-that-goes-on | HTTP | https://long.example.com/ |  |
| admin-basic-auth | HTTP | https://admin.example.com/ |  |
| api-v2-health | HTTP | https://api.example.com/v2/health |  |
| billing-db | PostgreSQL | postgres://pg.example.com:5432/billing?sslmode=require |  |
| cache | Redis | redis://cache.example.com:6379 |  |
| core-router | Ping | 10.0.0.1 |  |
| cron-heartbeat | Push | waits for a push |  |
| dns-default-resolver \* | DNS | example.org |  |
| dns-example.com-a | DNS | example.com |  |
| grpc-users \* | gRPC | users.example.com:443 |  |
| ipv6-web-port | TCP port | [2001:db8::10]:443 |  |
| mail-mx | DNS | example.com |  |
| mail-server-smtp | SMTP | mail.example.com:25 |  |
| minecraft-server | Game server | mc.example.com:25565 |  |
| mongo | MongoDB | mongodb://mongo.example.com:27017 |  |
| mqtt-sensors \* | MQTT | mqtt.example.com:1883 |  |
| mssql | SQL Server | Server=mssql.example.com,1433;Database=x;User Id=sa;Password=… |  |
| nightly-backup | Push | waits for a push |  |
| old-site-paused \* | HTTP | https://old.example.com/ |  |
| orders-db | MySQL | mysql://db.example.com:3306/orders |  |
| private-api-returns-401 | HTTP | https://api.example.com/private |  |
| rabbitmq | RabbitMQ |  |  |
| radius \* | RADIUS | radius.example.com |  |
| redis-container | Docker | container redis |  |
| shop-tls | HTTP | https://shop.example.com/ |  |
| ssh-bastion | TCP port | 10.0.0.5:22 |  |
| steam-game-server | Steam game server | steam.example.com:27015 |  |
| switch-uptime-snmp | SNMP | 10.0.0.2:161 |  |
| tailscale-node \* | Tailscale ping | node1 |  |
| webhook-receiver-post | HTTP | https://hooks.example.com/in |  |
| websocket | WebSocket | wss://ws.example.com/ |  |

## Also imported

| Name | What | Details |
|---|---|---|
| dingtalk-bot | channel (DingTalk) |  |
| discord-alerts | channel (Discord) |  |
| feishu-bot | channel (Feishu) |  |
| generic-webhook \* | channel (Webhook) | https://hooks.example.com/… |
| ntfy-phone | channel (ntfy) | topic kuma-fake |
| ops-email \* | channel (Email) | to ops@example.com,lead@example.com |
| ops-telegram | channel (Telegram) | chat -1001234567 |
| team-slack \* | channel (Slack) |  |
| webhook-custom-body | channel (Webhook) | https://hooks.example.com/… |
| wecom-bot | channel (WeCom) |  |
| notify-dingtalk-bot-feishu-bot | policy | sends to dingtalk-bot, feishu-bot |
| notify-discord-alerts | policy | sends to discord-alerts |
| notify-generic-webhook | policy | sends to generic-webhook |
| notify-ntfy-phone-ops-telegram | policy | sends to ntfy-phone, ops-telegram |
| notify-ops-email | policy | sends to ops-email |
| notify-ops-telegram-team-slack | policy | sends to ops-telegram, team-slack |
| notify-team-slack | policy | sends to team-slack |
| notify-webhook-custom-body | policy | sends to webhook-custom-body |
| notify-wecom-bot | policy | sends to wecom-bot |
| weekly-patch-window | maintenance (weekly) | sun, 2h |
| public \* | status page | /status/public |
| admin | account | keeps its Uptime Kuma password |

_* needs a look: see below._

## Needs a look (imported)

1. **DNS default resolver (DNS) → dns-default-resolver**  
   Uptime Kuma asked the system's resolver; this check asks 1.1.1.1. It was imported paused: the check made here is not the one Uptime Kuma ran.  
   To do: Change the target to your own DNS server if that is what you meant to watch. Read the notes above, then resume it if this check is what you want.
2. **gRPC users (gRPC) → grpc-users**  
   It uses the standard gRPC health check instead of a keyword match. It was imported paused: the check made here is not the one Uptime Kuma ran.  
   To do: Read the notes above, then resume it if this check is what you want.
3. **MQTT sensors (MQTT) → mqtt-sensors**  
   It connects and signs in to the broker; Uptime Kuma also waited for a message on the topic sensors/#. It was imported paused: the check made here is not the one Uptime Kuma ran.  
   To do: To hear of a device that went silent, have it call a push URL (a Push monitor). Read the notes above, then resume it if this check is what you want.
4. **Old site (paused) (HTTP) → old-site-paused**  
   It was paused in Uptime Kuma, so it is imported paused.  
   To do: Resume it when you want it checked.
5. **RADIUS (RADIUS) → radius**  
   It checks that the server answers with the shared secret; it does not log in as a user. It was imported paused: the check made here is not the one Uptime Kuma ran.  
   To do: Read the notes above, then resume it if this check is what you want.
6. **Tailscale node (Tailscale ping) → tailscale-node**  
   It runs tailscale ping on the machine that makes the check, as Uptime Kuma did.  
   To do: That machine needs tailscale and a connection to your tailnet.
7. **Channel "Team Slack" → team-slack**  
   Messages go to the webhook's own channel; the channel override (#alerts) is not used.
8. **Channel "Generic webhook" → generic-webhook**  
   The message body differs from Uptime Kuma's.  
   To do: Check that the receiving side understands it (Alerts & notifications › Channels › Test).
9. **Channel "Ops email" → ops-email**  
   Copy (CC/BCC) addresses are sent to as normal recipients.
10. **Status page "Public status" → public**  
   Its monitors are shown in one list; the sections of the Uptime Kuma page are not kept.

## Not imported

1. **Old host must be down (HTTP)**  
   Why: It is in upside-down mode (it is up when the service is down). Unagikuma has no such mode, so it would report the opposite.  
   To do: If you still need it, add it by hand as a normal check and decide what “up” should mean.
2. **Group "Empty group"**  
   Why: The group has no monitors that were imported.  
   To do: Nothing to do: groups appear here as soon as a monitor uses them (group=).
3. **Channels: Pushover (Pushover), Teams (Microsoft Teams), Gotify (Gotify), PagerDuty (PagerDuty), Unused Matrix (Matrix)**  
   Why: No imported monitor uses them.  
   To do: Add them under Alerts & notifications › Channels if you still need them.
4. **Maintenance "Manual maintenance"**  
   Why: It is switched on and off by hand, which has no schedule to copy. It was on when exported.  
   To do: Silence the monitors (Problems › Silence) or announce the work under Notices & status › Changes.

## Good to know

- Past checks, uptime history and incidents stay in Uptime Kuma: history starts fresh here.
- Credentials (tokens, passwords, webhook addresses) are stored as encrypted secrets, not in the configuration file.
- Every imported monitor starts paused, so nothing checks or alerts until you resume it.
