# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**又一个可用性监控工具:u(ptime) + nagi(os) + kuma(Uptime Kuma)。**

**鱼和熊掌,可以兼得:** 一台机器、一个文件,开箱即用;想要更多,把其他机器加进来就成了集群。同一个程序,不用迁移。

简单好用的自托管监控:网站和服务器一出问题,马上就知道,而且不吵人。

[English](README.md) · **中文** · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md)

**▶ [在线演示（只读，示例数据）](https://githubflyideas.github.io/Unagikuma/)**

![五站点集群的监控列表：洛杉矶、慕尼黑、东京、巴黎、新加坡各自看到的结果](docs/images/screen-monitors.png)

## 为什么选择 Unagikuma

- **大约 30 秒就能用上。** 下载一个文件,运行它,打开浏览器即可。
- **只有一个文件,不用装别的。** 支持 Linux、macOS、Windows 和 FreeBSD。不需要 Node.js、Docker 或数据库;在 Windows 上用 `unagikuma service install` 就能装成系统服务。
- **多个地点,一个视图。** 加入其他机器就成了集群:共用一份配置,每个站点各自检查,并能看到其他站点的结果。
- **改错了能退回。** 每次配置修改都是一个版本,可以和当前版本对比差异,也可以回退到任何旧版本;回退本身也是一个新版本。
- **每次修改都有记录。** 审计日志记下谁改了什么、改之前和改之后的内容,哈希链能发现记录被改动。查看审计日志需要注册。
- **该查的都能查。** 网站、服务器、端口、Ping、DNS、SSL 证书,以及域名到期时间。
- **告警发到你常用的地方。** 邮件、Telegram、Slack、Discord、飞书、钉钉、企业微信、Webhook 等。
- **状态页**,让你的用户随时了解服务状态。
- **轻松迁移。** 可以把 Uptime Kuma、Nagios、Checkmate 或 Gatus 里的监控搬过来,网页上或命令行都行。
- **七种主题,也可以用自己的。** 从白到黑五种色调(纸白、雾灰、石板灰、石墨、墨黑),外加天空蓝和紫罗兰,配上 Nagios 式的状态颜色;上传主题包换成自己的配色,注册版还能换成自己的产品名和 logo。
- **说你的语言。** 界面支持 15 种语言。

## 快速上手

**1.** 从 [Releases](https://github.com/githubflyideas/Unagikuma/releases/latest) 下载适合你系统的文件并解压。

**2.** 运行:

```sh
./unagikuma
```

Windows 上运行 `unagikuma.exe`。

**3.** 在浏览器打开 http://localhost:8077,创建管理员账号。

**4.** 点击 **添加监控项**,填入网址,就完成了。

> 从另一台电脑打开?访问 `http://<服务器地址>:8077`,并输入程序首次启动时显示的 **初始化令牌**。

## 单机、双机、集群

- **单机:** 运行文件,加一个监控项,完成。不用数据库,不用代理。
- **双机:** 在 **运行模式** 里粘贴加入码即可。两台各自检测、各自告警,任何一台宕机,告警都不会断。
- **集群:** 想加多少站点都行。每条告警都附上各站点看到的结果,一眼分清"全网都挂了"还是"只是这里连不上"。
- **账号:** 登录账号属于各自的机器,不会在机器之间复制。备用节点接管之前,先在它上面建好需要的账号(**设置 › 用户**)。

![一个故障监控项,以及每个站点看到的结果](docs/images/screen-site-view.png)

## 不刷屏

- **自己的网络断了?** 只发一条关于网络的消息,而不是每个监控项一条。
- **主机宕机?** 它上面的服务不会一个个分别报警。
- **每个通道每分钟最多三条告警,** 其余汇成一条摘要。恢复通知总是立即发出。

## 从其他工具迁移

在网页上打开 **配置 › 导入**,选 Uptime Kuma、Nagios、Checkmate 或 Gatus,上传文件,看一眼预览,确认添加即可。

![在网页上从 Uptime Kuma、Nagios、Checkmate 或 Gatus 导入](docs/images/import.png)

也可以用命令行:先加 `--dry-run` 预览(不做任何改动),确认没问题后去掉它再运行一次。

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate 和 Gatus 迁移的是 HTTP 检测。无法原样迁移的项目会列出来并阻止导入,不会只导入一半。

## 忘记密码？

在运行 Unagikuma 的机器上执行：

```sh
./unagikuma reset-password admin
```

输入两次新密码（不会显示）。加上 `--generate` 可以改为自动生成一个随机密码。


## 告警、通讯录与监听地址

- **通讯录。** 邮件和短信只发给通讯录里在职的人。通道的 **测试** 按钮默认也走同一份名单,所以真实告警没人可收时,测试不会显示成成功。
- **重试。** 通知通道失败后会再试几次再走备援(可用 `notify.channel-retries=0` 保持以前的不重试)。探测重试是另一套配置。
- **监听。** UI 默认在监听地址上使用明文 HTTP(常见为 `:8077`)。内网以外请用 TLS 反代或 `--tls-cert` / `--tls-key`。同端口上的 Agent 流量本来就是钉扎 TLS。

## 了解更多

- [用户手册(英文)](docs/manual.md) — 其他所有内容,一步一步讲清楚;完整手册只有英文版
- [更新日志](CHANGELOG.md)

## 许可证

Unagikuma 源码可见许可证 1.0（Unagikuma Source-Available License 1.0），详见 [LICENSE](LICENSE)。在免费额度内（5 个账号；单机 300 个监控项，集群全局 300 个、每个站点自己的另各 30 个；集群 3 个节点，含主控）可免费用于生产，但不得绕过这些限制，也不得作为服务提供给他人；超出需购买商业许可。 不会转为开源：没有转换日期。以托管、嵌入、OEM 或贴牌方式提供给他人，需要另行书面协议。v2.6.37 及以前的版本以 Apache License 2.0 发布，v2.7.0 至 v3.1.5 以 Business Source License 1.1 发布，仍适用各自发布时的许可。
