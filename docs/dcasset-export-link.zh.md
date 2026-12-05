# dcasset → Unagikuma：监控配置导出链接（需求说明）

## 1. 目标

现在要先在 dcasset 下载 `monitors.conf`，再手动上传到 Unagikuma。改成：

1. dcasset 管理员点一下"生成导入链接"，得到一个临时网址。
2. 把网址填进 Unagikuma 的"导入 › 从网址导入"，点获取。
3. Unagikuma 管理员看预览（新增 / 修改 / 风险），确认后点导入才生效。

**不推送，由 Unagikuma 来取。** 审核由 Unagikuma 管理员完成，dcasset 不需要处理审批。

## 2. dcasset 要做的

### 2.1 生成链接

- 页面上一个"生成导入链接"按钮，点击后立即得到一个网址，例如
  `https://dcasset.example.com/export/monitors/Xk3v9…`
- 网址里的随机串：**至少 128 位**随机数（如 `secrets.token_urlsafe(24)` 以上），不可由资产编号等推算。
- **有效期 10 分钟**，到期自动失效。页面显示剩余时间。
- **管理员可以随时手动删除**这个链接，删除后立即打不开。
- 建议**取一次就作废**（Unagikuma 取回后会保存内容，批准时不会再取第二次）。
- 同一时间可以只保留最新一个链接，生成新的就让旧的失效。
- 允许 `http://` 和 `https://`。用 http 时链接可能被中途截获，所以"取一次就作废"和短有效期尤其重要。
- 生成、被取走、删除、过期，都记进 dcasset 自己的审计（含操作人、来源 IP）。

### 2.2 链接的响应

| 情况 | 响应 |
|---|---|
| 正常 | `200`，`Content-Type: text/plain; charset=utf-8`，正文就是 monitors.conf 原文 |
| 链接不存在、已过期、已删除、已用过 | `404`（或 `410`），正文随意，**不要返回 conf 内容** |
| 文件大小 | 不超过 **2 MB**（Unagikuma 超过会拒绝） |
| 重定向 | **不要重定向**到别的主机（Unagikuma 不跟随） |
| 响应时间 | 10 秒内返回 |

可选：如果 dcasset 想在随机串之外再加一层验证，Unagikuma 的导入页支持带上请求头
（`Authorization: Bearer <token>`、`Authorization: Basic …`，或自定义头 `X-API-Key: …`）。
不加也可以，随机链接本身就是口令。

## 3. 文件格式要求

完整语法见 Unagikuma 的 `docs/spec/monitors-conf.md`，下面是 dcasset 必须遵守的部分。
文件已经能通过 `unagikuma check`、导入预览全部识别的写法保持不变即可。

### 3.1 只能包含监控记录

- 允许：文件头、`$VERSION`、`$DEFAULT`，以及**监控记录**（`PING`、`TCP`、`HTTP`、`SNMP`、`DNS` 等）。
- **不允许**：`CHANNEL`、`POLICY`、`NODE`、`PERIOD`、`MAINT`、`STATUSPAGE` 记录，`$SET`、`$SCOPE`、`$TAG` 指令。
  出现任何一种，Unagikuma **整份拒绝**。
- **不允许** `EXEC` 类型（会在服务器上执行命令），出现会被标为 blocked，审核人也不能批准。

### 3.2 文件头

```
$VERSION 1
$FILE revision=2026120501
```

`revision` 必填，每次生成递增，推荐 `YYYYMMDDnn`。

### 3.3 监控记录

```
名称  [间隔] IN 类型 目标 [选项=值 ...]
```

- **名称**：字母或数字开头，可含 `_ . -`，最长 63 个字符，**文件内不重复**。
  **名称要稳定**：同一台设备每次导出必须是同一个名字（建议由资产编号生成），名字就是 Unagikuma 里历史记录的归属。
  改名时在新名字那条记录上加 `was=旧名字`。
- **group=dcasset**：所有记录都带 `group=dcasset`（可用 `$DEFAULT group=dcasset` 一次设好）。
- **title=**：显示名称，含空格要加引号：`title="核心交换机 A"`。
- **parent=**：依赖关系，**只能指向本文件里存在的监控**（如 `parent=sw-core-1`）。
- **密钥**：只写名字，不写值，例如 `community=${secret:snmp_ro}`。
  密钥名要先和 Unagikuma 管理员约定，**由管理员在 Unagikuma 里创建**。dcasset 看不到也不需要知道密钥的值。
  文件里引用了不存在的密钥，预览里会提示，Unagikuma 管理员先添加密钥才能导入。
- 其他选项以 `unagikuma check` 的结果为准，它会指出不认识的选项和行号。

### 3.4 示例

```conf
$VERSION 1
$FILE revision=2026120501
$DEFAULT group=dcasset

sw-core-1   IN PING 10.1.0.1 title="核心交换机 A"
sw-core-1-snmp 1m IN SNMP 10.1.0.1 community=${secret:snmp_ro} parent=sw-core-1 title="核心交换机 A SNMP"
srv-web-01  30s IN HTTP https://10.1.2.10/health keyword=ok parent=sw-core-1 title="Web 服务器 01"
srv-db-01   IN TCP 10.1.2.20:5432 parent=sw-core-1 title="数据库 01"
```

### 3.5 自检

dcasset 生成文件后，用 `unagikuma check monitors.conf` 检查，没有 error 才算合格（warning 可以有）。

## 4. 导入后 Unagikuma 会怎样

- 预览里每条记录标 imported / attention / blocked 和原因，管理员确认后才写入。
- 指向云平台元数据地址、本机地址的记录会被挡掉。
- 与手动创建的监控重名时，如何处理在预览里显示，由 Unagikuma 管理员决定。
- 每次获取、导入都记入 Unagikuma 的审计：操作人、来源主机名、文件 SHA-256、导入结果。
  链接里的随机串在审计里**打码**，不会记完整地址。

## 5. Unagikuma 这边要做的（供参考）

导入页的来源有两种：

1. **本地文件**（现有）。
2. **网址**（新增）：填网址，可选择认证方式：无（链接即口令）/ Bearer token / Basic 用户名密码 / 自定义请求头。
   认证信息只用于这一次获取，不保存。

## 6. 验收

1. 生成链接 → 在 Unagikuma 填入获取 → 预览能看到全部记录 → 导入后监控出现在 `dcasset` 组。
2. 10 分钟后再取 → 失败，提示链接已过期或已被删除。
3. 管理员在 dcasset 手动删除链接后再取 → 失败。
4. （若实现了一次性）同一个链接取第二次 → 失败。
5. 文件里放一个 `CHANNEL` 或 `EXEC` 记录 → 被拒绝或 blocked。
