# 真机验收记录指南

每个 ID 建议记录设备版本、时区、检查时间、脱敏对照值、预期、实际和结论。先跑通过场景，在隔离副本上切换异常样本，再恢复原样。只认预期的错误原因，网络不通不能算业务断言失败。以下是对照来源和操作建议，不代表已经验证所有厂商版本。

| 类型 | 正常样本和对照来源 | 故障对照和验收边界 |
|---|---|---|
| HTTP | [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110) 回显 200、state=ready、n=42，核对方法和断言 | 返回 503 或移除字段，区分 http_status 与 assert_failed。证书有效期另看 cert.days |
| APP | 按下表从同一状态页取值，逐个 field 核对 | 错误页面或必填指标缺失不能显示正常。可选 counter 缺失时可能补零，单独检查原始样本 |
| TCP | 测试回显服务读 PING、答 PONG；单独核对 TLS 协商 | 端口开放但答错应失败，纯连接成功不证明内容正确 |
| PING | 允许 ICMP 的实验主机，核对丢包、往返和来源 | 隔离模拟丢包，核对降级与失败，区分 TCP fallback |
| DOMAIN | 名下测试域名，对照 [RDAP](https://www.rfc-editor.org/rfc/rfc9083) expiration 及 WHOIS | 使用测试记录模拟过期、缺失日期，区分查询异常与真实过期，避免频繁查询注册局 |
| DNS | [RFC 1035](https://www.rfc-editor.org/rfc/rfc1035) 私有测试区，逐个 qtype、rcode 对照 dig | 期望 NXDOMAIN 的样本应通过；错误 A 记录应失败。SRV、CAA 用例要求有答复，不断言解码文本 |
| NTP | [RFC 5905](https://www.rfc-editor.org/rfc/rfc5905) 用 stratum=2 的源核对时间偏移 | 同一源限制 max-stratum=1 应失败，不更改机器时钟 |
| SNMP | [IF-MIB](https://www.rfc-editor.org/rfc/rfc2863)、[ENTITY-SENSOR-MIB](https://www.rfc-editor.org/rfc/rfc3433)，使用只读测试账户 | 分别核对 v1、v2c、v3、发现、四种传感器档案。用两个采样的字节差×8/秒数对照 bps，端口改名后复核索引，管理关闭和链路断开要区分 |
| SYSLOG | [RFC 5426](https://www.rfc-editor.org/rfc/rfc5426) 核查隔离接收端新增的消息及时间 | L1 仅证明弱投递，接收日志缺失不能签收端到端通过 |
| SIP | [RFC 3261](https://www.rfc-editor.org/rfc/rfc3261) 核对 OPTIONS 响应 | 关联错误、无响应不能算一次成功通话 |
| RADIUS | [RFC 5997](https://www.rfc-editor.org/rfc/rfc5997) 配置专用 Status-Server 客户端和密钥 | 仅在同意测试的服务器核实响应校验，超时不能认定用户登录失败 |
| STEAM | [Valve A2S](https://developer.valvesoftware.com/wiki/Server_queries) 对照测试服名称、人数 | 用非游戏响应检查协议错误 |
| UDP | 回显 PING/PONG，按 [关键字目录](../../internal/keywords/keywords.go) 验证端口映射。dnsix 用华为方言 90，Cisco 为 195 | L0 只查配置，L1 单独对照接收端。只有指定模板的真实响应才可认定协议通过 |
| REDIS | [INFO](https://redis.io/docs/latest/commands/info/)、PING 和 ROLE，区分 REDIS 与 redis 槽位 | 用测试副本对照 master、replica、sentinel；角色错误应失败 |
| POSTGRES | [PostgreSQL 协议](https://www.postgresql.org/docs/current/protocol.html)，只读账户 SELECT 42 | 用只读测试查询返回 NULL 或非数字，不能当作零 |
| MYSQL | [MySQL 协议](https://dev.mysql.com/doc/dev/mysql-server/latest/PAGE_PROTOCOL.html)，只读账户 SELECT 42 | 核对 TLS 与明文配置、查询结果和连接失败的区别 |
| MONGODB | [MongoDB hello](https://www.mongodb.com/docs/manual/reference/command/hello/) 对照服务端应答 | 普通 TCP 回显不应满足握手 |
| MSSQL | [MS-TDS](https://learn.microsoft.com/en-us/openspecs/windows_protocols/ms-tds/) 测试实例核对预登录 | 不能将握手成功当成成功执行 SQL |
| ORACLE | Oracle Net 测试监听器，核对 service 和监听状态 | 对照未注册服务与监听端口不可达 |
| GRPC | [健康检查](https://grpc.io/docs/guides/health-checking/) 指定已注册服务 | 将实验服务设为 NOT_SERVING，确认和端口连通分离 |
| SMTP | [RFC 5321](https://www.rfc-editor.org/rfc/rfc5321) 测试服务器 220 与 EHLO | 异常 banner 不通过，不发送真实邮件 |
| MQTT | [OASIS MQTT](https://mqtt.org/mqtt-specification/) 测试 broker 核对 CONNACK | 拒绝连接和无响应要区分 |
| AMQP | [RabbitMQ 协议](https://www.rabbitmq.com/docs/protocols) 核对协商 | 将端口换成普通回显服务，应不能识别为 AMQP |
| KAFKA | [Kafka protocol](https://kafka.apache.org/protocol.html) 核对 ApiVersions | TCP 通但响应无法解析应失败 |
| WEBSOCKET | [RFC 6455](https://www.rfc-editor.org/rfc/rfc6455) 指定可升级的路径 | 返回普通 200 不算升级成功 |
| SSH | [RFC 4253](https://www.rfc-editor.org/rfc/rfc4253) 核对服务器版本行 | 无 SSH 标识的端口不能通过，不代表账号可登录 |
| MINECRAFT | 测试 Java 版服务，核对状态响应和在线人数 | 禁用测试实例的状态查询后复测 |
| SFTP | 只读账号，分 password 和 key，填写预先核实的 SHA256 指纹 | 换成专门的错误指纹应失败，不能仅以 SSH 握手判断 |
| DOCKER | [Engine API](https://docs.docker.com/reference/api/engine/) 在测试节点核对容器 Running 和 Health | 对照停止、启动中、unhealthy。不要将 Docker socket 暴露到网络 |
| EXEC | [Nagios 规范](https://nagios-plugins.org/doc/guidelines.html)，将 check_lab 部署到测试实例的 check-scripts 并设置可执行 | 0 正常、1 降级、2 严重、3 未知。核对 sample=42 |
| SERVICE | 分别用系统服务管理器及 PM2 查看状态 | 在一次性测试服务核实运行、停止、实例部分离线 |
| TAILSCALE | [tailscale ping](https://tailscale.com/kb/1080/cli) 对照测试节点 | 断开测试节点，区分本机客户端不可用与远端离线 |
| PUSH | 同一 QA 监控按收到、过期、恢复三次取证 | 记录最后心跳、宽限期及告警恢复时间，见 README |
| MANUAL | 固定 up 和 down | down 要求 fail 且原因为 assert_failed |
| COMPOSITE | 两成员一正常一故障，分别 need=1 和 2 | 预期 ok 和 critical，恢复故障成员后两组均应 ok |

## 设备环境键

- DNS 的 dns-* 使用相应类型的测试记录。A 为 192.0.2.10，AAAA 为 2001:db8::1，NS、CNAME、PTR 为 srv.qa.test，MX 为 10 srv.qa.test，TXT 为 ready。rcode-* 需要专门按查询名称返回预期错误的测试区，可直接用 fixtures。
- snmp42 选择值为 42 的数值 OID，snmp-text 选择返回 PONG 的文本 OID，额外设置 opts.oid。snmp-port 使用正常工作的有速率端口。旧算法仅在允许的隔离设备验证，不建议为测试降低现有设备安全设置。
- udp-* 为各模板独立的主机:端口，仅在明确授权后配置。SYSLOG 和 trap 会真的发送消息。RADIUS、SNMP 等校验使用服务端测试凭据。HTTP 的 DELETE 等方法只在专用模拟端点运行。
- SNMP 速率、阈值持续时间、告警去重和恢复通知属于调度行为。请在测试实例保存对应监控，等待至少两个完整采样周期及设定的 for、retry 时长，记录时间线。一次 POST probe 不能证明这些行为。

## 档案字段来源

下表为项目内置档案声明的上游文档。请核实实际部署版本和指标名称，默认路径可替换为受控状态页。

| 档案 | 字段数 | 默认路径 | 原始数据源 |
|---|---:|---|---|
| apache | 4 | /server-status?auto | [官方文档](https://httpd.apache.org/docs/2.4/mod/mod_status.html) |
| caddy | 3 | /metrics | [官方文档](https://caddyserver.com/docs/metrics) |
| etcd | 6 | /metrics | [官方文档](https://etcd.io/docs/latest/metrics/) |
| grafana | 7 | /metrics | [官方文档](https://grafana.com/docs/grafana/latest/setup-grafana/set-up-grafana-monitoring/) |
| haproxy | 9 | /metrics | [官方文档](https://github.com/haproxy/haproxy/blob/master/addons/promex/README) |
| lighttpd | 4 | /server-status?auto | [官方文档](https://redmine.lighttpd.net/projects/lighttpd/wiki/Docs_ModStatus) |
| minio | 7 | /minio/v2/metrics/cluster | [官方文档](https://min.io/docs/minio/linux/operations/monitoring/collect-minio-metrics-using-prometheus.html) |
| nginx | 7 | /nginx_status | [官方文档](https://nginx.org/en/docs/http/ngx_http_stub_status_module.html) |
| php-fpm | 7 | /status | [官方文档](https://www.php.net/manual/en/install.fpm.configuration.php#pm.status-path) |
| prometheus | 8 | /metrics | [官方文档](https://prometheus.io/docs/prometheus/latest/getting_started/) |
| rabbitmq | 11 | /metrics | [官方文档](https://www.rabbitmq.com/docs/prometheus) |
| redis | 16 | INFO | [官方文档](https://redis.io/docs/latest/commands/info/) |
| traefik | 4 | /metrics | [官方文档](https://doc.traefik.io/traefik/observability/metrics/prometheus/) |
