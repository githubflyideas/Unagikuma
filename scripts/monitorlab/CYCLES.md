# 同一监控的正常、故障与恢复

[297 组场景](CYCLES.csv)覆盖 35 种监控类型。每组按顺序验三次，共 891 个观察点。与[原单次用例](CASES.csv)有交集，不能相加宣传。场景覆盖 13 个档案的 93 个指标、10 种 DNS 查询、33 个非 L0 的 UDP 服务名。L0 的 10 个名字只能识别，8 个别名在配置层测试。端口名、OID、查询和脚本的所有可能值无法穷举。

## 先在本机运行

从仓库根目录执行。使用项目指定的 Go 和 Python 3.10+，无需 API 令牌。

```bash
python3 -B -m unittest discover -s scripts/monitorlab
go test -count=1 ./scripts/monitorlab
UK_LAB_LOOPBACK=1 go test -count=1 -v -run '^TestCycleProbes$' ./scripts/monitorlab
```

前两步检查清单、报告、配置与数值规则。第三步启动仅监听 127.0.0.1 的临时数据源，保持探测配置和地址不变，只更换应答，调用项目的 Go 探测器。每个子测试必须依次拿到正确样本、指定失败原因和恢复样本。传感器用例会把数值送入项目的阈值规则。未设置 UK_LAB_LOOPBACK 时回环测试会跳过，检查输出中的 SKIP。

| 本地应答类型 | 组数 | 核对内容 |
|---|---:|---|
| APP | 80 | 77 个指标和 3 项通用 metrics。正常与恢复时核对固定值、字段名及计数器标识。故障时空白状态页应触发断言失败 |
| REDIS | 16 | PING 正常，INFO 正常、空正文、恢复，逐字段核对 |
| DNS | 23 | 10 种记录、6 个返回码、7 个答案断言 |
| HTTP | 31 | 方法、状态码、正文、JSON、组合断言 |
| TCP、UDP | 9、10 | 字符串、十六进制、正则、组合断言与回显 |
| SNMP | 22 | v1、v2c、v3 发现、数值及文本、端口链路、4 种温度档案 |
| NTP | 1 | 正常、未同步、恢复 |
| 合计 | 192 | 共 576 次回环探测。没有走服务端调度和告警通知 |

其余 105 组需要其他环境。即使通过回环，所有 297 组仍可用下方方式复验调度行为。内置样本不能证明某个厂家固件、SNMPv3 认证或生产服务已经通过。回环的应用异常模拟整个页面无效，不保证每个可选字段缺失都应该报警。

## 跑通第一个完整场景

准备独立、单节点的鳗鱼熊测试实例。让模拟源与探测进程处于相同网络命名空间。使用单独的测试策略，关闭外部通知。操作前确认 qa-case 没有被占用。以下两个终端都从仓库根目录进入 scripts/monitorlab。

**终端 A** 启动可切换应答的 Nginx 状态页。

```bash
cd scripts/monitorlab
python3 -B cycle_fixtures.py --serve APP.nginx.active
```

将输出的单行配置加入测试实例并确认生效。该行含本次随机端口。先别按回车。可用 `python3 -B cycle_fixtures.py --list` 列出支持的 ID。模拟 SNMP v1/v2c 使用固定测试 community，按终端提示设置实验密钥。切勿沿用真实凭据。

**终端 B** 使用只读短期令牌。将地址替换为测试实例根地址，不含 /api/v1。远程连接要求 HTTPS。

```bash
cd scripts/monitorlab
export UK_URL=http://127.0.0.1:3001
read -rs -p 'Temporary API token: ' UK_TOKEN
export UK_TOKEN
python3 -B cycles.py watch APP.nginx.active --monitor qa-case \
  --confirm-lab --timeout 600 --report nginx.report.json
unset UK_TOKEN
```

1. 终端 B 先取一次当前时间戳，再等新检查。确认 normal 通过后，在 A 回车一次。正常值为 11。
2. 等 B 确认 hard critical 且原因是 assert_failed。再在 A 回车一次，恢复状态页。
3. 等 B 确认新的 hard ok 且正确读到活动连接数。确认报告有三步且 passed 为 true。在测试实例移除临时记录，再退出 A。中断也要恢复数据源并清理记录。

只读工具只调用 [OpenAPI](../../internal/server/openapi.json) 的 GET monitor_options、app_profiles 和 monitors/{name}。它不会创建监控、发心跳、改配置或操作设备。每两秒轮询一次，逐阶段超时，--timeout 以秒计。每次运行用新报告名。退出 0 表示三步通过，1 表示检查或运行失败。报告只保留通过的步骤、时间、状态、预定原因和有限数值。失败时看终端及服务端时间线。缺失、过期或乱序的样本、soft、held、partial 都不能推进。监控 ID、目标或可见选项更换会中止，MANUAL 和 EXEC 仅允许改变指定的测试输入。只读 API 会隐藏 send 和 send-hex 的内容，须另外核对实际发送数据。

## 换成真实目标

```bash
python3 -B cycles.py list 'SNMP.*'
python3 -B cycles.py list 'SNMP.port.in'
python3 -B cycles.py watch SNMP.port.in --monitor qa-switch-in \
  --confirm-lab --timeout 900 --report switch-in.report.json
```

先按上节设置地址和短期令牌。在测试实例预置对应行，将示例名称改成 --monitor 指定的名称。**清单每一行是单独的模板**，全部使用 qa-case 占位，不能整表导入。按需替换目标、端口名、传感器、OID、账号、密钥引用和测试 RDAP 地址。保留断言与阈值。原始输入与标准来源见[分项验收手册](ACCEPTANCE.md)、[应用档案](../../internal/appprofile/profiles)及[数值规则实现](../../internal/valuerule)。仅在获准的隔离环境操作。HTTP 多方法包含 DELETE，必须使用无业务数据的专用回显端点。不要停生产服务。

- **应用** 对照官方状态页或 INFO 记录选中字段的原始数值。watch 检查字段与 value 一致及计数器类型。真实值要独立核对。动态指标使用 qa_value=42，标签 site=lab。
- **HTTP、原始 TCP/UDP、DNS** 正常正文为 `{"state":"ready","n":42}`，原始回显为 PONG。DNS 测试区使用手册中的 qa.test 与 rcode 记录。故障时按 CSV 切换，不能用任意超时代替断言失败。
- **SNMP** 按 [RFC 3416](https://www.rfc-editor.org/rfc/rfc3416)、[IF-MIB](https://www.rfc-editor.org/rfc/rfc2863)、[ENTITY-SENSOR-MIB](https://www.rfc-editor.org/rfc/rfc3433) 和 [USM](https://www.rfc-editor.org/rfc/rfc3414) 对照。示例 OID 使用文档专用企业号 32473，须自行模拟或改为测试对象。数值断言正常为 42，文本为 PONG。v3 发现只验证引擎发现，认证和加密另有独立场景。
- **端口** 链路断开应为 admin=1、oper=2，管理关闭不算断链。流量需两次有效计数，差值乘 8 再除以实际秒数。入、出方向分别越过 1,000,000 bit/s，利用率以两者较大值除以链路速率，超过 80% 才越线。计数器回绕后等新样本。独立核对设备计数器与时间戳。
- **阈值** 指定 warn 时预期 degraded，crit 时预期 critical 和 value_breach。突变规则比较上一个样本，超过 20% 触发 degraded。稳定在新值即恢复，等恢复确认后再还原。轮询周期须短于采样间隔。
- **PUSH 与组合** 使用 [测试成员](states.conf.example)。PUSH 先持续发正常心跳，等确认再停发，恢复时继续发。组合 need=1 从一正常一离线开始，need=2 从两个都正常开始。成员保持启用且不在维护期。
- **UDP** dnsix 的示例约定 `$DIALECT huawei`。只测自有测试节点。不同模板可能回退为 L1，无法证明业务已接收。端口不可达场景要求系统能观测到明确的 ICMP，静默丢包不算通过。Trap、Syslog 仅向专用测试接收器发送。
- **长周期** DOMAIN 默认间隔 6 小时，测试注册源用独立域名和模拟数据。按周期增加超时。不要缩短协议规定的安全间隔。校验不包含通知投递、去重和接收端处理结果。

维护时运行 `python3 -B cycles.py list > CYCLES.csv`，再跑本页测试。变更选项或指标后，同时更新正常样本、可区分的故障和恢复检查。
