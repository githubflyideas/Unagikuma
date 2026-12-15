# 八套监控方案的对照验收

沿用 [936 条单次验收](../monitorlab/CASES.csv)、[297 组三阶段验收](../monitorlab/CYCLES.csv) 和 [460 条功能补充](../baseline-v1.1/FUNCTIONS.csv)。每张表 1,693 行，三种清单分开评分。单次检查与三阶段场景具有交集，以清单名和原始 ID 联合定位。所有结论初始化为未验证。

| 对照对象 | 优先核查 | 不能直接推断的部分 |
|---|---|---|
| [Unagikuma](../monitorlab/) | 原始配置、探测结果和调度状态 | 配置通过不能证明运行通过 |
| [Uptime Kuma](https://github.com/louislam/uptime-kuma) | 编辑器、应用检查、心跳 | UP/DOWN 不足以证明 WARNING 和 UNKNOWN |
| [Nagios](https://www.nagios-plugins.org/doc/) | Core 与标准插件、性能数据、被动检查 | 区分标准插件和自维护脚本 |
| [Zabbix](https://www.zabbix.com/documentation/current/en/manual/config) | 模板、Item、Trigger、依赖 | 记录 Agent、Proxy 和模板版本 |
| [Gatus](https://github.com/TwiN/gatus#endpoints) | YAML 条件、协议检查、外部心跳 | 只连通端口无法证明业务握手 |
| [Checkmate](https://github.com/bluewave-labs/Checkmate) | Uptime、Docker 监控、主机指标 | 单列 [Capture](https://github.com/bluewave-labs/capture) 和直接访问 Docker 的差异 |
| [夜莺](https://github.com/ccfos/nightingale) | 复用同一时序源，验证规则、事件和通知 | [Categraf](https://github.com/flashcatcloud/categraf) 或 Exporter 的采集能力分列 |
| [Prometheus](https://prometheus.io/docs/prometheus/latest/configuration/alerting_rules/) + Exporters | 原始指标、PromQL、规则和 Alertmanager | 按实际组件记账，禁止把告警归给 Exporter |

## 生成结果表

在仓库根目录运行，参数是一个尚不存在的输出目录。仅使用 Python 3.10+ 标准库，离线核对三份清单的指纹。脚本只生成验收表，不连接目标。每行的核查入口是调查建议，不表示支持。表中 Unagikuma 配置仅描述原测试意图，不可直接导入其他产品。

```bash
python3 -B scripts/comparison/matrix.py results
python3 -B scripts/comparison/matrix.py gatus-only --product gatus
python3 -B -m unittest discover -s scripts/comparison
```

分别填写版本、采集组件、判断组件、实现方式、实际结果、附加断言、证据编号和结论。记录脱敏证据。每种部署组合单独生成一张表。实现方式分为内置、官方组件、第三方组件、自写脚本、适配器。结论分为通过、失败、部分支持、不支持、不适用、未验证。仅凭文档或空白结果不能判通过或不支持。只适用于某产品的语法/API 合约在其他产品记为不适用，并单列数量。优先比功能等价、无需自写脚本的比例和实际组件数。禁止用 1,693 作统一得分分母。

## 四个新增对象怎么复测

1. **Gatus** 用私有 HTTP 回显端点，先返回 200 和 ready，再返回 200 和 offline，最后恢复。对照 HTTP.keyword，保存三次评估和正文断言结果。以下 YAML 仅供同一网络命名空间的实验实例使用，替换端口为实际端口。

```yaml
endpoints:
  - name: qa-keyword
    url: "http://127.0.0.1:18080/health"
    interval: 30s
    conditions:
      - "[STATUS] == 200"
      - "[BODY] == pat(*ready*)"
```

2. **Checkmate** 对照 F11.CTR.health。在 Docker 监控中分别记录直连和 Capture 两种数据来源。用相同测试容器依次准备 healthy、starting 10 秒、starting 60 秒、unhealthy、无 Health 五种样本。用 Docker inspect 的状态和时间作参照。只能展示健康字段而无法表达宽限期的，记录部分支持。
3. **夜莺** 连接与 Prometheus 对照组相同的数据源，保持目标标签、查询窗口与评估间隔一致。先用下方查询验证目标故障，再单独测试抓取失败和时序消失。核对告警触发、恢复事件与分派记录。切换到 Categraf 后另起结果表，写明存储后端。
4. **Prometheus 组合** 用 [Blackbox Exporter](https://github.com/prometheus/blackbox_exporter) 做 HTTP、DNS、TCP、ICMP 等探测，用 [Node Exporter](https://github.com/prometheus/node_exporter) 查主机指标，用 [SNMP Exporter](https://github.com/prometheus/snmp_exporter) 读取设备 MIB。插件和模块逐个记录。配置 HTTP 正文匹配时可参考 [模块定义](https://github.com/prometheus/blackbox_exporter/blob/master/CONFIGURATION.md)。

假设实验抓取任务为 qa-http 且只有一个目标。多目标必须按 instance 等标签分别处理。以下三条表达式分别检查目标探测失败、抓取失败和时间窗内没有样本。第三种也可能由第二种导致，按时间线归因，避免重复计故障。

```promql
probe_success{job="qa-http"} == 0
up{job="qa-http"} == 0
absent_over_time(probe_success{job="qa-http"}[5m])
```

先确认 up 为 1 且 probe_success 为 1。让测试目标返回错误时应看到 up 仍为 1、probe_success 为 0。恢复目标后再单独停止实验采集端，检查 up 为 0。空结果不能推定目标健康。这些步骤用于诊断，不改变既有基线。
