# 鳗鱼熊监控验收

**新增** [正常、故障和恢复实测指南](CYCLES.md) · [297 组三阶段场景](CYCLES.csv)。可从 Nginx 演示开始，观察同一个监控连续三次状态。下面的 936 条为独立的单次测试清单。

基线为 Unagikuma 3.9.14（59441cc）。[逐项用例表](CASES.csv) 可在 GitHub 直接查看。每行一个 ID，包含阶段、API、环境键、输入和预期。配置中的示例地址和密码仅用于解析。运行探测只读本地指定的目标，绝不自动扫描网段。

| 阶段 | 数量 | 通过条件 |
|---|---:|---|
| config | 665 | 每个类型与选项组合单独验证。含 589 个编辑器选项组合、43 个 UDP 名称和 8 个别名、14 条附加规则、11 个反例。反例要求 error 诊断 |
| probe | 266 | 调用立即探测，逐项验 vote、指定的 reason、状态或数值。含 13 个内置档案的 93 个字段，另测通用 metrics |
| state | 5 | 读取预置 PUSH、COMPOSITE 监控，核对对应 hard 状态 |
| 合计 | 936 | 35 种类型。每个用例同时都有可离线检查的配置 |

配置通过只能说明解析和参数校验符合预期。例如 retry 的验证不证明实际重试间隔，SNMP 流量的单次采样不证明速率，L1 投递也不能证明业务处理成功。现场验证建议按[分项验收手册](ACCEPTANCE.md)做故障和恢复对照。没有穷举任意多条件组合、私有脚本和动态指标名。

## 1. 先在仓库根目录跑离线检查

仅使用标准库。Python 3.10+，Go 使用项目 go.mod 指定版本。Python 测试不要求安装 Go。

```bash
python3 -B scripts/monitorlab/lab.py list --match 'APP.nginx.*'
python3 -B scripts/monitorlab/test_lab.py
go test -count=1 -v ./scripts/monitorlab
UK_LAB_LOOPBACK=1 go test -count=1 -v ./scripts/monitorlab
```

第一条 go test 对所有输入使用 config.Load、app.ValidateMonitor 和 app.ValidateTargets。请确认 Python 3 可用，否则用例生成会显示 SKIP。第二条在 Linux 或 macOS 增加 178 项单次回环测试、192 组三阶段回环测试和 6 项手动状态、插件退出码验证。这些是上述用例的重复验证，不另计入总数。只监听 127.0.0.1 的随机端口，退出时清理。模拟响应是确定性样本，生产版本和设备实现仍需复核。

## 2. 在专用测试实例上跑官方 API

使用 [OpenAPI](../../internal/server/openapi.json)、[API 路由](../../internal/server/routes.go)、[立即探测实现](../../internal/server/h_monitors.go)、[选项接口](../../internal/server/h_monopts.go)、[应用档案](../../internal/appprofile/profiles)、[UDP 目录](../../internal/keywords/keywords.go)。所有路径相对 /api/v1。GET monitor_options 和 GET app_profiles 自动核对线上目录，发现漂移会停止，防止漏测新增字段。

以下命令在 Bash 执行。UK_URL 是实例根地址，可带部署前缀，不含 /api/v1。HTTPS 默认验证证书，可用 SSL_CERT_FILE 指定测试 CA。仅允许回环 IP 使用 HTTP。请使用隔离实例和短期令牌。catalog、config、state 需要 read，probe 需要 write。回环地址、脚本和引用服务端凭据的检查需要 admin。不要把令牌填入 Git 或命令参数。

```bash
cd scripts/monitorlab
export UK_URL='https://monitor.lab.example.test'
read -rs -p 'Temporary API token: ' UK_TOKEN
export UK_TOKEN
python3 -B lab.py catalog
python3 -B lab.py config --confirm-lab --match 'HTTP.*' --report http.report.json
python3 -B lab.py config --confirm-lab --report config.report.json
```

config 每条调用一次 POST config/validate，用独立最小配置，只看 diagnostics，不应用配置，不保存 diff。服务端可能记录校验日志。默认串行每秒最多 4 次。不同版本或安全策略产生的额外诊断需要复查。

如需用正在运行的鳗鱼熊执行回环样本，在与实例相同的网络命名空间调用下列命令，将地址改为实际回环地址。fixtures 会启动临时数据源，再走真实 POST probe，不会创建或修改监控。

```bash
UK_URL=http://127.0.0.1:3001 python3 -B lab.py fixtures --confirm-lab --report fixtures.report.json
```

## 3. 接入自己的真实设备

```bash
cp targets.example.json targets.json
python3 -B lab.py slots
# 修改 targets.json，只保留获准测试的环境键
python3 -B lab.py probe --targets targets.json --match 'APP.nginx.*' --confirm-lab --report nginx.report.json
python3 -B lab.py probe --targets targets.json --match 'SNMP.port.*' --confirm-lab --report ports.report.json
python3 -B lab.py probe --targets targets.json --confirm-lab --report probe.report.json
unset UK_TOKEN
```

- slots 列出全部环境键。配置格式见 [targets.example.json](targets.example.json)。大小写敏感。一个键可以供多项使用。大写 REDIS 是基础检查，小写 redis 是 INFO 字段。MANUAL 要写 {"target":""}。目标从监控服务器发起访问。
- 提供受信目标。凭据通过服务端已有的 `${secret:name}` 引用。HTTP 多方法测试包含 PUT、PATCH、DELETE，仅对专门回显且设置 fixture=true 的 http-fixture 运行，禁止指向业务数据接口。脚本只允许 check_lab。不要在公共网络或未授权设备上测试 UDP、SNMP、RADIUS 和告警接收端。
- APP 数值检查要求 metrics.value 与 app.<字段> 对应且计数器类型匹配。真实设备，可在槽位加 "values":{"active":11} 指定独立期望。动态值建议结合下文官方状态页对照。缺失可选字段会显式报错，需核查版本和样本，不能据此直接认定产品缺陷。
- 每份报告使用新文件名。仅记录 ID、状态、数值和有限错误分类，不落盘令牌、目标、原始证据或配置差异。退出 0 表示所选通过，1 表示失败或运行出错，2 表示缺少目标而跳过。401、403、429 中止本次批次，未运行项不计通过。请核对所选条数。
- 增加新项目后运行 python3 -B lab.py list > CASES.csv。更新 catalog.json 时对照 h_monopts.go 和 keywords.All()；不要仅通过修改快照消除失败。

## 4. 被动与组合监控

将 [states.conf.example](states.conf.example) 的记录加到隔离测试实例，先确认没有同名项，保留已有策略。PUSH、COMPOSITE 不使用 POST probe。建议逐阶段运行，每阶段记录报告。runner 不自动写入心跳或修改现有监控。

1. qa-a 为 up，qa-b 为 down。运行下方 COMPOSITE 检查。need=1 应 ok，need=2 应 critical。核实两个成员名和阈值。
2. 从实例复制 qa-push 专属心跳地址，用既有测试任务发送 status=up。等状态稳定，运行 received。
3. 停发超过 75 秒并等待调度确认 critical，运行 overdue。再次发送，确认事件恢复后运行 recovered。对照三个时间点的事件历史，单独一次 ok 快照不能证明恢复。

```bash
python3 -B lab.py state --targets targets.json --confirm-lab --match 'COMPOSITE.*' --report groups.report.json
python3 -B lab.py state --targets targets.json --confirm-lab --match PUSH.received --report before.report.json
python3 -B lab.py state --targets targets.json --confirm-lab --match PUSH.overdue --report during.report.json
python3 -B lab.py state --targets targets.json --confirm-lab --match PUSH.recovered --report after.report.json
```

测试结束撤销测试令牌，移除专用配置和 check_lab。套件不要求重启正在运行的生产服务。
