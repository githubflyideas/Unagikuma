# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**一个文件的自托管监控。** 先在一台机器上运行。以后加入更多机器，就成了集群。同一个程序，不用迁移。

名字来自 u(ptime) + nagi(os) + kuma（Uptime Kuma）。它适合自己运维网站和服务器的人：出问题马上知道，又不会被告警刷屏。

[English](README.md) · **简体中文** · [हिन्दी](README.hi.md) · [Español](README.es.md) · [Français](README.fr.md) · [العربية](README.ar.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [اردو](README.ur.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

**▶ [在线演示（只读，示例数据）](https://route66traffic66-star.github.io/Unagikuma/) / [githubflyideas](https://githubflyideas.github.io/Unagikuma/)**

![运行 Unagikuma、打开浏览器、查看监控列表](docs/images/tour-v3939.gif)

![五站点集群的监控列表：洛杉矶、慕尼黑、东京、巴黎、新加坡各自看到的结果](docs/images/screen-monitors.png)

![总览：先看问题，再看全部监控和需要处理的事](docs/images/screen-overview.png)

## 为什么选择 Unagikuma

- **下载、运行、打开浏览器。** 不用安装程序，也不用注册云服务账号。
- **只有一个文件，不用装别的。** 支持 Linux、macOS、Windows 和 FreeBSD。不需要 Node.js 或 Docker，也不用另外装数据库服务器（存储是内嵌的）；在 Windows 上用 `unagikuma service install` 就能装成系统服务。
- **多个地点，一个视图。** 加入其他机器就成了集群：共用一份配置，每个站点各自检查，并能看到其他站点的结果。
- **改错了能退回。** 每次配置修改都是一个版本，可以和当前版本对比差异，也可以回退到任何旧版本；回退本身也是一个新版本。
- **每次修改都有记录。** 审计日志记下谁改了什么、改之前和改之后的内容，哈希链能发现记录被改动。查看审计日志需要注册。
- **35 种监控类型。** HTTP、TCP、UDP、Ping、DNS、NTP、SNMP、Syslog、Push、脚本检查、Docker、gRPC、Redis、PostgreSQL、MySQL、域名到期，还有 SMTP、WebSocket、MQTT、AMQP、MongoDB、SSH、Kafka、MSSQL、Oracle、SIP、RADIUS 等服务检查。也可以盯一个系统服务、手工设一个状态，或把几个监控项组合起来。
- **能登录、能取数，不只是测端口。** PostgreSQL、MySQL、SQL Server、Oracle、MongoDB、Redis、RabbitMQ、Kafka 都可以用只读账号登录，并取回一个数值来判断：SQL 查询结果、队列积压消息数、无 leader 的分区数、符合条件的文档数等。RabbitMQ、Kafka、MQTT 还可以实际发送一条消息并确认收回，也可以监听 MQTT 主题，判断设备上报的内容。
- **不用反向代理的 HTTPS。** 设置 › HTTPS 在同一端口用 TLS 提供控制台：自签证书（一年，自动续期）或上传自己的 PEM，免费；注册后可用 Let's Encrypt 自动证书。明文 HTTP 可跳转到 HTTPS。 新安装默认使用自签证书（可在该页下载并在你的设备上信任）；已有安装保持原设置，`--http` 可锁定明文 HTTP。
- **127 种告警发送方式。** 邮件、短信和语音电话；飞书、钉钉、企业微信、Telegram、Slack、Discord、Teams、LINE、Mattermost、Google Chat；PagerDuty、Jira Service Management、Datadog；ntfy、Gotify、Bark、Pushover、ServerChan、PushPlus、Apprise；以及任意 Webhook。每个通道都可以有自己的消息模板。
- **看得见协商出的 TLS。** 每个 HTTPS 或 TLS 检查都会显示协商的版本、密码套件、密钥交换和证书签名，标出弱项，协商上后量子密钥交换时也会注明。无需任何设置。
- **状态页**，让你的用户随时了解服务状态。
- **轻松迁移。** 可以把 Uptime Kuma、Nagios、Checkmate、Gatus 或另一个 Unagikuma 里的监控搬过来，网页上或命令行都行。
- **主题和样式。** 十九套配色主题，各有浅色和深色：Classic Indigo、Engineering Blue、Forest Green 免费（默认 Matcha 配色和乡村也免费）；其余十六套和另外三种样式只能在这个浏览器标签页试用（不保存），注册后保留。管理员选安装默认，每个账号可用自己的。状态颜色含义不变。
- **也盯数字。** SNMP 的交换机端口流量和温度（支持 v3）、JSON 回复里的任意数值、常见应用的指标（nginx、Apache、Redis、Prometheus、etcd、Caddy、RabbitMQ、Grafana、Traefik、MinIO 等，或自动发现的任意 Prometheus /metrics 页面）、Redis INFO 字段、SQL 查询返回的数字，都可以设限值、两个字段的组合条件，以及与昨天同一时刻对比的突变告警。
- **不只是活着或挂了，还有断言。** HTTP、原始 TCP/UDP 与 SNMP 回复最多可加六条内容断言（正文、JSON 路径、十六进制、模式匹配），可选全部满足或任一满足，在编辑器里逐行添加；数值限值也支持范围和等于。
- **备份简单。** 可以只下载配置，也可以把全部内容下载成一个加密压缩包，在同一页恢复。
- **免费，由赞助支持。** 未注册也能监控和告警：5 个管理员账号、单机 500 个监控项（集群全局共享 500 个，每个站点自己的配置另各 50 个）、集群 3 个节点（含主节点），以及自己的名称、logo 和状态页页脚。向作者索取注册码，可解锁更多监控项、账号和节点、账号角色、审计日志、自动 ACME 证书，并可保留十六种颜色主题和额外样式。许可证只会提高其写明的限额，绝不会给得更少。
- **说你的语言。** 界面支持 16 种语言。

## 快速上手

**1.** 从 [Releases](https://github.com/route66traffic66-star/Unagikuma/releases/latest) / [githubflyideas](https://github.com/githubflyideas/Unagikuma/releases/latest) 下载适合你系统的文件并解压。

**2.** 运行：

```sh
./unagikuma
```

Windows 上双击 `unagikuma.exe`：不会弹出控制台窗口，程序在托盘图标后运行（右键图标可打开控制台或退出），浏览器会自动打开控制台页面。在终端里，同一个文件照常是命令行工具，如 `unagikuma.exe --version`、`unagikuma.exe service install` 等。

macOS 上二进制还没有公证，用浏览器下载的压缩包第一次启动会被拦：先运行一次 `xattr -d com.apple.quarantine ./unagikuma`；或者先尝试启动一次，再打开「系统设置 › 隐私与安全性」，点「仍要打开」（macOS 14 及更早版本也可以在 Finder 里右键选「打开」）。用 `curl` 或 `wget` 下载的压缩包没有这个标记，可以直接启动。

**3.** 在浏览器打开 https://localhost:8077,创建管理员账号。 浏览器会对自签证书警告一次，这是正常现象。

**4.** 点击 **添加监控项**，填入网址，就完成了。

> 从另一台电脑打开？访问 `https://<服务器地址>:8077`，并输入数据目录里 `setup-token` 文件中的 **初始化令牌**。日志会写明这个文件在哪。

**Docker**（需自行构建，目前不发布镜像）：

```sh
docker build -t unagikuma .
docker run -d --name unagikuma --restart unless-stopped -p 8077:8077 -v unagikuma-data:/data unagikuma
```

也可以用自带的 `compose.yaml` 执行 `docker compose up -d --build`，构建的是同一个本地镜像。然后打开 https://localhost:8077（默认 HTTPS，浏览器会对自签证书警告一次）。从另一台电脑访问时，初始化令牌在 `docker logs unagikuma` 的输出里。

升级：更新源码，重新构建（`docker build -t unagikuma .` 或 `docker compose up -d --build`），再重建容器；数据保留在卷里。不用卷而用目录挂载？先执行 `chown -R 10001:10001 <目录>`——镜像以这个用户运行。

## 下载校验

每个版本都在压缩包旁边发布 `SHA256SUMS`，校验和文件本身用 [cosign](https://docs.sigstore.dev) 无密钥签名（签名者身份是 GitHub 上的发布工作流——没有可丢失的私钥）。校验下载的方法：

```sh
# 1. SHA256SUMS 上的签名是真的：
cosign verify-blob SHA256SUMS \
  --signature SHA256SUMS.sig \
  --certificate SHA256SUMS.pem \
  --certificate-identity-regexp '^https://github\.com/(route66traffic66-star|githubflyideas)/Unagikuma/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

# 2. 你下载的压缩包与已签名的校验和一致：
sha256sum -c SHA256SUMS
```

版本还附带软件物料清单（`unagikuma-<version>-sbom.cdx.json`，CycloneDX 1.6），列出构建二进制所用的 Go 模块；它的校验和也在已签名的 `SHA256SUMS` 里。

## 单机、双机、集群

- **单机：** 运行文件，加一个监控项，完成。不用另外装数据库服务器，也不用装 agent。
- **双机：** 在 **运行模式** 里粘贴加入码即可。两台各自检测、各自告警，任何一台宕机，告警都不会断。
- **集群：** 在许可证的节点限额内加站点（免费 3 个节点，含主节点）。每条告警都附上各站点看到的结果，一眼分清“全网都挂了”还是“只是这里连不上”。
- **账号：** 登录账号属于各自的机器，不会在机器之间复制。备用节点接管之前，先在它上面建好需要的账号（**设置 › 用户**）。

![一个故障监控项，以及每个站点看到的结果](docs/images/screen-site-view.png)

## 不刷屏

- **自己的网络断了？** 只发一条关于网络的消息，而不是每个监控项一条。
- **主机宕机？** 它上面的服务不会一个个分别报警。
- **限速加汇总。** 默认每个通道每分钟最多发 20 条，每个人每分钟最多收到 20 条告警；被暂缓的会合成一条汇总，逐条列出。系统自身的消息总是直接发出。

## 从其他工具迁移

在网页上打开 **配置 › 导入和导出**，选 Uptime Kuma、Nagios、Checkmate、Gatus 或 Unagikuma，上传文件，看一眼预览，确认添加即可。

![在网页上从 Uptime Kuma、Nagios、Checkmate 或 Gatus 导入](docs/images/import.png)

导入的监控项以暂停状态开始：在你恢复之前，不会检查也不会告警。

也可以用命令行：先加 `--dry-run` 预览（不做任何改动），确认没问题后去掉它再运行一次。

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate 和 Gatus 迁移的是 HTTP、端口、Ping 和 DNS 检测，连同它们的设置。无法原样迁移的项目会列出并写明原因，只有那一项被留下，其余照常导入，报告会写明没带过来的内容。

## 忘记密码？

在运行 Unagikuma 的机器上执行：

```sh
./unagikuma reset-password admin
```

输入两次新密码（不会显示）。加上 `--generate` 可以改为自动生成一个随机密码。


## 告警、通讯录与监听地址

- **通讯录。** 邮件和短信只发给通讯录里在职的人。通道的 **测试** 按钮默认也走同一份名单，所以真实告警没人可收时，测试不会显示成成功。
- **重试。** 通知通道失败后会再试几次再转到备用通道（可用 `notify.channel-retries=0` 保持以前的不重试）。探测重试是另一套配置。
- **监听。** 新安装在监听地址（常见为 `:8077`）上默认使用自签 HTTPS；已有安装保持原设置。`--http` 锁定明文 HTTP，`--tls-cert` / `--tls-key` 锁定你自己的证书。同端口上的 Agent 流量本来就是钉扎 TLS。

## 了解更多

- [用户手册（英文）](docs/manual.md) — 其他所有内容，一步一步讲清楚
- [更新日志](CHANGELOG.md)

## 许可证

Unagikuma 源码可见许可证 1.0（Unagikuma Source-Available License 1.0），详见 [LICENSE](LICENSE)。在免费额度内（5 个管理员账号；单机 500 个监控项，集群全局共享 500 个、每个站点自己的另各 50 个；集群 3 个节点，含主节点）可免费用于生产，但不得绕过这些限制，也不得作为服务提供给他人；超出需购买商业许可。 不会转为开源：没有转换日期。以托管、代运维、嵌入、OEM 或贴牌方式提供给他人，需要另行书面协议。v2.6.37 及以前的版本以 Apache License 2.0 发布，v2.7.0 至 v3.1.5 以 Business Source License 1.1 发布，仍适用各自发布时的许可。
