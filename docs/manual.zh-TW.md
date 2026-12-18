# Unagikuma 使用手冊

如何安裝、設定與執行 Unagikuma。[README](../README.zh-TW.md) 有簡短版說明。
**目錄**

- [快速開始](#快速開始)
- [monitors.conf](#monitorsconf)
- [告警](#告警)
- [狀態頁](#狀態頁)
- [兩台機器與叢集](#兩台機器與叢集)
- [使用者](#使用者)
- [註冊與限額](#註冊與限額)
- [從 Uptime Kuma 或 Nagios 遷移](#從-uptime-kumanagioscheckmate-或-gatus-遷移)
- [忘記密碼？](#忘記密碼了嗎)
- [命令列](#命令列)
- [資料與備份](#資料與備份)
- [API](#api)
- [疑難排解](#疑難排解)

## 快速開始

從 [releases](https://github.com/githubflyideas/Unagikuma/releases) 下載你的平台的壓縮檔，解壓縮後執行：

```sh
./unagikuma            # listens on :8077, keeps its data in ./data
```

開啟 `https://<host>:8077/`，建立管理員帳號。新安裝以自簽憑證用 HTTPS 提供主控台，瀏覽器會警告一次，這是正常現象。登入後在 **設定 › HTTPS** 下載憑證並在你的裝置上信任它，或在該頁核對指紋。從另一台機器開啟 UI 時，Unagikuma 會要求一次性的設定權杖：它在資料目錄的 `setup-token` 檔案裡（只有擁有者可讀；日誌會說在哪裡），帳號建立後就會移除。

在 macOS 上，二進位檔還沒有公證，所以第一次啟動會被擋下：執行一次 `xattr -d com.apple.quarantine ./unagikuma`（或在 Finder 中對它按右鍵，選擇 *Open*）。

在 UI 中新增監控項目，用 **快速新增監控項目** 貼上一份目標清單，或編輯 `data/monitors.conf`。

### 以服務執行（Linux、systemd）

[`contrib/systemd/unagikuma.service`](../contrib/systemd/unagikuma.service) 有可直接複製的 unit：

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

同一台機器上的多個安裝使用範本 unit [`contrib/systemd/unagikuma@.service`](../contrib/systemd/unagikuma@.service)。每個實例名稱都是 `/var/lib/unagikuma/` 下自己的資料目錄：

```sh
# /etc/systemd/system/unagikuma@.service  (copy from contrib/systemd)
systemctl enable --now unagikuma@shop    # data in /var/lib/unagikuma/shop
systemctl enable --now unagikuma@ops     # data in /var/lib/unagikuma/ops
```

第一個安裝使用連接埠 8077；下一個使用下一個空閒的連接埠（見[同一台機器上的多個安裝](#命令列)）。想要固定位址時，在 `ExecStart` 中傳入 `--listen`。

`systemctl reload unagikuma` 會讓伺服器重新讀取 `monitors.conf`（送出 `SIGHUP`）。這個單元把程序限制在所需的範圍內：`CAP_NET_RAW` 用於 ICMP、`CAP_NET_BIND_SERVICE` 用於 1024 以下的連接埠（自動憑證需要 80 或 443，syslog 監聽需要 514），系統唯讀且沒有家目錄。

只有在停用了非特權 ping socket 的系統（`net.ipv4.ping_group_range`）上，ICMP ping 才需要 `CAP_NET_RAW`。兩者都沒有時（例如原生的 Debian 或 Ubuntu），ping 檢查改為敲 TCP 連接埠 443、80 與 22：主機接受或拒絕連線就是上線，結果會說明這是透過 TCP 檢查的。如果三個連接埠都沒有回應，檢查會回報這台主機缺乏權限，而不是把目標標記為下線。`fallback=off` 可關閉 TCP 敲門。

### 在容器中

[`Dockerfile`](../Dockerfile) 以兩階段從原始碼建置，並以非特權使用者執行；資料放在 `/data` 磁碟區：

```sh
docker build -t unagikuma .
docker run -d --name unagikuma -p 8077:8077 -v unagikuma-data:/data unagikuma
```

要使用 ICMP ping 請加上 `--cap-add NET_RAW`（否則 ping 檢查改為敲 TCP 連接埠）。映像會自行檢查 `/healthz`。

### 以服務執行（Windows）

在管理員 PowerShell 中，在 `unagikuma.exe` 的資料夾裡：

```powershell
.\unagikuma.exe service install -- server --data C:\ProgramData\unagikuma --log-file C:\ProgramData\unagikuma\unagikuma.log
.\unagikuma.exe service uninstall
```

服務會自動啟動，停止時會重新啟動。第二個安裝需要自己的服務名稱與資料目錄：

```powershell
.\unagikuma.exe service install --name unagikuma-shop -- server --data C:\ProgramData\unagikuma-shop --listen 127.0.0.1:8078 --log-file C:\ProgramData\unagikuma-shop\unagikuma.log
.\unagikuma.exe service uninstall --name unagikuma-shop
```

支援 Windows，但有些檢查可能不支援：

- ICMP ping 需要服務以 Administrator（或 LocalSystem）身分執行；否則 ping 檢查改為敲 TCP 連接埠。
- 弱 UDP 檢查（L1）可能回報此平台看不到已關閉的連接埠，並保持 UNKNOWN，而不是 OK 或下線。
- 被其他程式佔用的固定來源連接埠（`src-port=`）可能偵測不到。

## monitors.conf

2.6 之前的版本把這個檔案叫做 `monitors.bind`。伺服器啟動時會重新命名它，命令列工具仍找得到舊名稱。

```text
; revision, then the defaults for every monitor
$FILE revision=2026102301 interval=1m retry=15s timeout=5s attempts=3

$SET notify.repeat=30m

; notification channels, and the alert channels every alert goes to
ops      IN CHANNEL feishu url=${secret:ops_webhook}
mail     IN CHANNEL email host=smtp.example.com port=587 tls=starttls username=alerts@example.com password=${secret:smtp} from=alerts@example.com to=oncall@example.com system=yes
default  IN POLICY chain=ops,mail

; monitors: name [interval] IN TYPE target key=value...
www      IN HTTP https://www.example.com/ title="Website" keyword="Welcome" cert-days=62 group=public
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

- 修訂版號是一個日期加上當天變更次數的兩位數計數（`2026102301` 是 2026 年 10 月 23 日的第一次變更），就像 DNS zone serial 一樣。它只會往上：從一天的第 100 次變更起，它接續使用下一天的數字（日誌會說明），手動編輯必須使用比目前更大的數字 — `unagikuma serial bump` 可設定它。
- 手動編輯檔案後，**提高** `$FILE` 行上的**修訂版號**；Unagikuma 就會驗證並套用它。在網頁 UI 中儲存監控項目或通道會幫你提高它。舊版的檔案改以 `@ IN SOA … ( serial interval retry timeout attempts )` 行開頭；它仍以同樣方式運作，第一個數字就是修訂版號。**設定與匯入 › monitors.conf** 以唯讀方式顯示檔案，並有複製按鈕；在伺服器上編輯它。有錯誤的檔案永遠不會被套用：最後一個良好的版本繼續執行，UI 會顯示哪裡有錯。第一次啟動時還沒有最後一個良好的版本；Unagikuma 不會拒絕啟動，而是以修復模式啟動 — 網頁 UI 會執行，橫幅顯示錯誤，在設定修正並儲存之前不監控任何東西，儲存後就開始正常運作，不需重新啟動。
- 認證資訊永遠不需要放在檔案裡：把它們存在 **進階 › 密鑰** 下，以 `${secret:name}` 引用它們。設定仍在使用的密鑰不能刪除：拒絕訊息會列出使用它的記錄。伺服器以 `--allow-env NAME` 啟動時，可用 `${env:NAME}` 使用環境變數的值。
- 監控項目依它們檢查的位址分組到主機；`device=core-sw1` 把多個位址的監控項目分組在一個名稱下。有 PING 監控項目的主機，依該 ping 判定 UP 或 DOWN。
- `parent=gw`（或 `parent=sw1,gw`）宣告相依性：上層下線時，失敗的下層顯示為 UNREACHABLE，且不通知。如果上層恢復後下層仍下線，就照常通知。
- 維護時段會保留它們選取的監控項目的通知；那段時間不計入可用時間，時段結束時仍下線的監控項目會在那時通知：

  ```text
  sunday  IN MAINT "Server room work" select="tag:site:bj" every=sun start=02:00 duration=2h notify=yes
  upgrade IN MAINT "Core switch upgrade" select="cidr:10.0.0.0/24" at="2026-11-01 22:00" duration=3h
  backups IN MAINT "Nightly backup" select="group:db" cron="30 2 * * 1-5" duration=40m
  ```

  `select=` 接受只取決於設定的欄位：`name`、`title`、`type`、`svc`、`port`、`host`、`cidr`、`tag`、`group`、`policy`、`node`、`area`，加上自由文字；條件之間是 AND，逗號表示「任一」，`-` 表示否定，`/…/` 是正規表示式。
- HTTPS 檢查與帶 `tls=yes` 的 TCP 檢查會監看它們的憑證：在 `probe.cert-warn-days`（62）內降級，在 `probe.cert-critical-days`（7）內失敗，過期的憑證永遠失敗 — 帶 `insecure=yes` 時也是。監控項目上的 `cert-days=` 與 `cert-critical-days=` 設定它自己的門檻（0 關閉其中一個）。
- HTTP 檢查依 `Content-Encoding` 解碼（gzip，以及 zlib 與原始兩種形式的 deflate）後讀取回應主體的前 1 MiB；斷言只看這些位元組，其餘的不讀。主體比宣告的長度短、分塊傳輸缺少最後一塊，或無法解碼時，檢查失敗，即使預期的文字已經收到。轉址最多跟隨 `max-redirects=` 次（0 到 10，預設 10）；再多一次或形成迴圈就失敗，檢查會顯示跟隨了幾次、最後停在哪裡（不含查詢字串）。`no-follow=yes` 則改為判斷轉址本身。`cookies=yes` 讓回應設定的 Cookie 在同一次檢查的下一個請求中帶上，例如登入後轉址到頁面；每次執行都從沒有 Cookie 開始，監控項目之間從不共用，也從不顯示在證據中。
- 說 TLS 的檢查（HTTPS、帶 `tls=yes` 的 TCP、帶 `ssl=yes` 的 PostgreSQL 或 MySQL）也會顯示它交握協商出的內容 — TLS 版本、cipher suite、金鑰交換，以及憑證的簽章與金鑰 — 在監控項目頁面與檢查證據中，不需開啟任何設定。弱設定（舊的 TLS 版本、SHA1 或 MD5 憑證簽章、2048 位元以下的 RSA 金鑰）在清單中標記為 *弱 TLS*；協商出後量子金鑰交換時會註明。這只回報檢查已經完成的交握：它不做額外連線，也不自己發送告警。只說 TLS 1.1 或更舊版本的伺服器，交握會失敗，和以前一樣。
- PING 檢查送出 3 個 echo request，超過 `probe.ping-loss`（50%）沒有回應時失敗；遺失較少時標記為降級。監控項目上的 `loss=` 設定它自己的門檻（`loss=0` 只有在每個 request 都遺失時才失敗）。`size=` 是負載位元組數：0 送出空的 echo request（以識別碼與序號比對回覆），否則為 8 到 1400。數值規則也能判斷 ping：`value=loss`（遺失 request 的比例，百分比）、`value=jitter`（相鄰往返時間差的平均）或 `value=rtt`（平均往返時間），搭配 `warn=` 與 `crit=`，和其他數值一樣 — `count=20 value=loss warn=10% crit=30%` 超過 10% 降級、超過 30% 失敗，剛好 30% 不算超過。抖動需要兩個回覆：不足時規則沒有數值，並會註明。
- 只顯示連接埠未關閉的 UDP 檢查（L1，標記為 *弱*：`SYSLOG`、`snmptrap`、未知連接埠），只有在主機本身回應 ping（或 TCP 敲門）時，才把沉默算作「可能開啟」。如果主機也不回應，檢查是 UNKNOWN 而不是 OK；如果它被回報為不可達，檢查就失敗。`host-check=off` 接受單靠沉默，適用於什麼都不回應的主機。
- 同一位址的 ping 與弱 UDP 檢查，在每個節點上至少間隔 `probe.same-target-gap`（1s）才開始，因為裝置限制它送出的 ICMP 回覆數量，爆發可能看起來像封包遺失或連接埠開啟。共用固定來源連接埠（`src-port=`）的檢查輪流進行；如果連接埠一直忙碌，或被其他程式佔用，該輪檢查是 UNKNOWN，而不是下線。
- 檢查完全相同東西的兩個監控項目（相同類型、目標、選項、逾時與節點 — 通常是同一個服務加了兩次）會把每個 request 送兩次。`unagikuma check` 與監控項目表單會指出這一點；其中一個加上 `share=yes`，它就使用另一個在最近 `probe.share-window`（10s）內的檢查結果，而不是再檢查一次。每個監控項目保留自己的門檻、事件與通知。
- `DOMAIN` 監看網域註冊何時到期，透過 RDAP 向註冊機構查詢（沒有 RDAP 的地方用 WHOIS），預設每 6 小時一次，最多每小時一次。在 `days=`（30）內降級，在 `critical-days=`（7）內失敗；如果沒有註冊機構回應，它是 UNKNOWN，永遠不是下線。**監控項目 › 到期日期** 列出每個網域與 TLS 憑證，最快到期的在前。
- `unagikuma keywords` 列出 UDP 關鍵字，以及每個檢查證明什麼。
- 每天 10:00（`notify.daily-report-at`），狀態報告列出 DOWN 與 UP 的主機，以及每個不是 OK 的服務；**通知與狀態 › 每日報告** 可預覽它，也可隨時送出。它涵蓋每個監控項目，送到告警通道（沒有告警通道時送到系統通道）。可以在 **聯絡人** 中關閉某個人，通道用 `report=no` 關閉。

### 數值：限制與突然變化

有些檢查讀取一個數字：HTTP 檢查在 `json-path=` 的值、SNMP 檢查讀取的 OID、網路連接埠的流量（`port=`）或溫度感測器（`sensor=`）。同樣的規則判斷它們任何一個：

限制的單位必須能衡量該值：`value=util` 接受 `70` 或 `70%`，`value=in` 接受 `500Mbps`，溫度接受 `35` 或 `35°C`；把 `500Mbps` 當作百分比的限制會被拒絕。在同一側，`crit` 比 `warn` 更靠外，`>=` / `<=` 包含限制本身。是計數器（Counter32、Counter64）的 OID，依它每秒的速率判斷，而不是它不斷增長的總量。SNMP 數字上的 `expect=` 必須正好是那個數字；用 `expect-num=` 來比較。在 DNS A、AAAA、CNAME、NS 或 PTR 回應上，`expect=` 必須是相同的位址或名稱；在 MX 或 TXT 上，它可以是回應的一部分。每個選項的類型，以及它可以用什麼判斷，都在 [value-types](value-types.md) 中。

```text
sw1-g0-1   1m IN SNMP 10.0.0.2 port=Gi0/1 community=${secret:ro} value=util warn=70 crit=90 change=50% compare=24h min=5
room-temp     IN SNMP 10.0.0.3 sensor="Inlet" version=3 user=mon auth=sha auth-pass=${secret:a} priv=aes priv-pass=${secret:p} warn=35 crit=40 for=5m
api-queue     IN HTTP https://api.example.com/q json-path=$.data.depth warn=500 crit=1000
stock         IN HTTP https://shop.example.com/s json-path=$.n crit=<10
```

- `warn=` 使監控項目在該值以上降級，`crit=` 使它失敗（`<10` 表示低於 10）。可以寫單位：`80%`、`500Mbps`、`1.5GB`、`35`。大寫 B 是位元組，bps 是速率；小寫 b（`1Gb`）因含糊而被拒絕。在時間上，`m` 是分鐘：`5m`、`500ms`、`2h`、`1d12h`。
- `change=50%` 在值偏離其參考值超過該幅度時警告：上一次檢查（`compare=previous`，預設），或一天或一週前同一時間前後 `values.median-window`（10m）內的值的中位數（`compare=24h`、`7d`）。在有這樣的參考值之前，監控項目頁面會說它在學習，不判斷任何東西。`min=` 在兩個值都低於它時忽略變化；`direction=up` 或 `down` 只看一個方向；值從高於 `min=` 跌到 0 也會警告。
- `for=5m` 只在超出已持續那麼久後才計算。
- 連接埠：`value=` 是 `util`（較忙的方向佔連接埠速度的比例，預設）、`in` 或 `out`（每秒位元數）。裝置有 64 位元計數器時使用它，速率以完整整數計算，即使接近 64 位元計數器的上限也精確。沒有速率可判斷的一輪（第一次讀取、重新啟動後倒退的計數器，或在不回報速度的連接埠上用 `value=util`）在設了 `crit=` 時為 UNKNOWN，既不讓檢查失敗也不讓它通過；只設 `warn=` 時以連接埠本身的狀態為準。連接埠下線時失敗，除非是管理員關閉它；連接埠重新協商到較低速度時警告。連接埠依名稱尋找（`ifName`，然後是描述），只找一次，裝置重新編號後再找一次。多個連接埠同名時為 UNKNOWN，絕不取找到的第一個：此時用 `if-index=5` 依索引指定連接埠，該索引消失或名稱不同時檢查失敗。
- 感測器：預設 ENTITY-SENSOR-MIB，或用 `profile=huawei`、`h3c` 或 `cisco` 使用那些廠商的表格。
- SNMPv3：`version=3 user=` 加上 `auth=`（md5、sha、sha256、sha512）與 `auth-pass=`，加密則加 `priv=`（des、aes）與 `priv-pass=`。把密碼放在密鑰中；它們永遠不會出現在證據或日誌中。
- 只送出 GET（以及 GETNEXT，用來依名稱尋找連接埠或感測器）；不變更裝置上的任何東西，也不大量 walk。
- `change=` 背後的值保留 `values.retain`（24h），重新啟動後仍保留。

### 內容斷言

HTTP、原始 TCP/UDP 與 SNMP 檢查可以對回覆本身做斷言：在編輯器的斷言建立器中設定，或在檔案中寫 `assert.1` … `assert.6`，配合 `assert-match=all`（預設：每條斷言都必須成立）或 `assert-match=any`（一條成立即可）。舊的單一選項——`keyword=`、`absent=`、`keyword-regex=`、`json-path=` 加 `json-expect=` / `json-expect-num=`、`expect=`、`expect-hex=`、`expect-regex=`、`expect-num=`——照常運作，並加入同一個 all/any 判斷：使用 `assert-match=any` 時，舊選項成立就足夠，和 `assert.N` 列完全一樣。

```text
api   30s IN HTTP https://api.example.com/health assert.1="json $.status eq ok" assert.2="json $.queue num <100" assert.3="not-contains maintenance"
cache     IN TCP 10.0.0.20:6379 send="PING\r\n" assert.1="contains +PONG" assert.2="not-contains ERR"
```

- HTTP 列是對本文的 `contains`、`not-contains` 或 `regex`，或 `json <path> <op> [value]`，op 為 `exists`、`eq`、`ne`、`contains`、`not-contains`、`regex` 或 `num`（如 `>=10` 的比較）。未設定 `json-path=` 時，第一個 JSON 路徑也供 `warn=` / `crit=` 判斷。
- 原始 TCP/UDP 列是對回覆位元組的 `contains`、`not-contains`、`hex` 或 `regex`。`expect-hex=` 在回覆的**任何位置**比對其位元組（以前表示回覆必須以它們開頭）；`expect=` 與 `expect-hex=` 同時設定時兩者都檢查，互不遮蔽。只送出不判斷的 TCP 檢查（`send=` 而無斷言）不會等待回覆。
- SNMP 列是對讀到的值的 `eq`、`ne`、`contains`、`not-contains`、`regex` 或 `num`。
- DNS `expect-all=` 是回應的**確切集合**：多一筆或少一筆都失敗，不只是少一筆。
- DNS `ttl-min=` 與 `ttl-max=`（秒，含兩端）限制回答查詢的每筆記錄的 TTL。經由別名（CNAME）的回答，從查詢的名稱一路跟到所查類型的記錄，最多經過 `max-cname=` 個別名（0 至 16，預設 8）；超過、形成迴圈，或別名終點沒有該類型的記錄，都會失敗。
- 格式錯誤的斷言——壞掉的 hex、壞掉的 pattern、未知運算子——在載入設定時就被拒絕，即使漏過也會讓檢查失敗；永遠不會被悄悄丟棄。
- `warn=` / `crit=` 限制接受 `>`、`>=`、`<`、`<=`、`=` 與 `!=`，可單獨使用，或以一個 `and` 或一個 `or` 連結二到四個（`warn="<18 or >28"`、`crit="busy>50 and queue>100"`）。具名欄位沒有回報任何值時，判斷為 *missing*（降級並明說），永遠不是悄悄的 OK；已成立的具名 warn 即使主值缺席也會顯示。

### 指令碼檢查

> 實驗性功能。

`EXEC` 使用 Nagios plugin 慣例執行檢查指令碼：結束狀態 0 是 OK，1 是 WARNING（顯示為 DEGRADED），2 是 CRITICAL，3 是 UNKNOWN；第一行輸出是狀態文字，`|` 後的效能資料保留為指標，證據中會照原樣連同單位顯示每個值（`42 ms`、`80 %`、`1024 B`、`123 c`）；值為 `U` 表示沒有值，不會記錄。現有的 plugin 與內部指令碼不需修改即可運作：

```text
disk-db1  IN EXEC check_disk args="-w 20% -c 10% -p /data" device=db1
load-db1  IN EXEC check_load args="-w 5,4,3 -c 10,8,6" device=db1
nrpe-web  IN EXEC "check_nrpe -H $HOSTADDRESS$ -c check_users" address=10.0.0.21
```

- 指令碼只在執行檢查的機器的檢查指令碼目錄中尋找：`<data>/check-scripts`，或 `--script-dir dir1,dir2`。該目錄在第一次啟動時建立，附 README 與範例（`check_example`）。設定在那裡命名一個檔案，永遠不是路徑，任何東西都不經過 shell。
- 在叢集中，每台機器執行自己的副本，所以把指令碼複製到每台執行檢查的機器（scp、Ansible…）；Unagikuma 不上傳它們。新的指令碼檢查以 **已暫停** 狀態開始：啟用一個時，會檢查每個執行它的節點都有該指令碼，並以缺乏它的節點清單拒絕。**設定 › 檢查指令碼** 顯示每個檢查的指令碼在每個節點上的狀態（存在、缺失、不可執行、另一個版本），當已啟用的指令碼檢查在某處無法執行時，側邊欄顯示紅色計數。
- Plugin 取得最小的環境（`PATH`、`UNAGIKUMA_MONITOR`、`UNAGIKUMA_ADDRESS`、`UNAGIKUMA_TIMEOUT`），而不是伺服器的。`$HOSTADDRESS$`、`$SERVICEDESC$` 與 `$TIMEOUT$` 會在引數中被取代。逾時時，plugin 與它啟動的一切都被殺掉，檢查是 UNKNOWN：它的回答從未到來，所以既不是下線，也不是它上一次的結果。
- 只有管理員可以新增 EXEC 檢查或變更它們執行的內容。`probe.exec-concurrency` 限制每個節點同時執行的 plugin 數量。


### 應用程式狀態頁（APP）

知名應用程式有自己的狀態頁，APP 監控項目讀取它：`app=` 命名應用程式，它的 profile 說明頁面在哪裡，以及頁面上每個數字是什麼。位址可以是 URL、`host` 或 `host:port`；profile 的頁面與連接埠補上它省略的部分。`field=` 命名限制要判斷的數字（未給定時是 profile 的主要數字）；只會增長的總量，例如 requests，依它每秒的速率判斷。不是該應用程式頁面的回覆會失敗，並說明缺少什麼。`warn=` 與 `crit=` 也可以用全部 `and` 或全部 `or` 連接二到四個頁面欄位的比較，例如 `crit="busy>50 and queue>100"`（每個比較都必須成立）或 `warn="free_bytes<100GB or drives_offline>0"`（任一成立）；同樣適用於帶 `field=` 的 REDIS 監控項目。單位依每個欄位而定，只會增長的總量依速率比較，`and` 與 `or` 不在同一個條件中混合。

```
web1  30s IN APP 10.0.0.5 app=nginx warn=800 crit=1500
web2  30s IN APP 10.0.0.5 app=nginx field=requests warn=2000
apa   30s IN APP 10.0.0.6 app=apache field=busy crit=45
lb    30s IN APP 10.0.0.7:8404 app=haproxy select=proxy=www field=sessions warn=500
node  30s IN APP 10.0.0.9:9100 app=metrics field=node_load1 warn=4 crit=8
```

| `app=` | 頁面 | 讀取方式 | 應用程式需要 |
|---|---|---|---|
| `nginx` | `/nginx_status` | 文字 | location 區塊中的 `stub_status` |
| `apache` | `/server-status?auto` | 文字 | `mod_status` |
| `lighttpd` | `/server-status?auto` | 文字 | `mod_status`、`status.status-url` |
| `php-fpm` | `/status` | 文字 | pool 中的 `pm.status_path` |
| `haproxy` | `/metrics`（連接埠 8404） | 指標 | 內建的 Prometheus exporter |
| `prometheus` | `/metrics`（連接埠 9090） | 指標 | 無 |
| `etcd` | `/metrics`（連接埠 2379） | 指標 | 無 |
| `caddy` | `/metrics`（管理連接埠 2019） | 指標 | `servers { metrics }` |
| `rabbitmq` | `/metrics`（連接埠 15692） | 指標 | `rabbitmq_prometheus` 外掛程式 |
| `grafana` | `/metrics`（連接埠 3000） | 指標 | 無 |
| `traefik` | `/metrics`（連接埠 8082） | 指標 | 在其自己的入口點上設定 `metrics.prometheus` |
| `minio` | `/minio/v2/metrics/cluster`（連接埠 9000） | 指標 | `MINIO_PROMETHEUS_AUTH_TYPE=public` |
| `metrics` | `/metrics`（不猜連接埠） | 指標，自動發現 | 任意 Prometheus exposition 頁面 |

`app=metrics` 用於其他所有 Prometheus exporter：它會自己發現頁面上的指標。給完整 URL，或給 `host:port` 並自動加上 `/metrics`；只給 host 表示連接埠 80，因為沒有應用程式的連接埠可猜。`field=` 先留空，在編輯器點「立即測試」查看發現的指標，再點一個來判斷；`# TYPE counter` 指標依每秒速率判斷，`select=label=value` 可限定到一條序列，`warn=`/`crit=` 需要 `field=`（沒有會被拒絕，不會默默忽略）。直方圖桶與摘要分位數序列會被標記：其數值是各桶或分位數之和，請用 `select=le=...` 或 `select=quantile=...` 限定，或改判斷 `_sum`/`_count` 序列。

REDIS 監控項目以相同方式讀取 Redis：`field=` 指定 `INFO` 中的一個數字（已連線用戶端、已用記憶體、被逐出的鍵等，列在監控項目表單中），由限值來判斷它；像已處理命令數這樣的計數器，則以其速率判斷：

```
cache IN REDIS 10.0.0.20 password=${secret:redis} field=used_memory warn=1GB crit=2GB
```

POSTGRES 或 MYSQL 監控項目可以判斷查詢傳回的數字：`query=` 是一個 `SELECT`，必須恰好傳回一列，其第一欄就是該數字（像 `pg_is_in_recovery()` 這樣的布林值算作 1 或 0），並由 `warn=`、`crit=` 和其他規則判斷它。沒有列、多於一列、NULL、文字、NaN 或無限大都不是值；帳號無權執行的查詢，或指名此伺服器沒有的資料表、欄、函式或變數的查詢也不是：此時檢查為 UNKNOWN 而不是下線，也不記錄任何東西。其他錯誤（連線過多、語法錯誤）會使它失敗。檢查會以 `user=` 登入來執行它。它旨在不改變任何東西，也盡力做到：陳述式必須是單一 `SELECT`（其中不能有 `;`、不能有 `INTO`、不能有像 `FOR UPDATE` 這樣的鎖定讀取，因此包含 `;` 或 `INTO` 的字面值也會被拒絕），執行前工作階段會設為唯讀（PostgreSQL 使用啟動參數，MySQL 使用 `SET SESSION TRANSACTION READ ONLY`），檢查放棄時會請伺服器停止該陳述式（PostgreSQL 使用 `statement_timeout`，MySQL 和 MariaDB 使用 `max_execution_time` 或 `max_statement_time`），而且帳號應該是只能讀取的帳號：唯讀工作階段無法阻止每個有副作用的函式（`pg_terminate_backend()`、`dblink_exec()`、`GET_LOCK()`），沒有那些權限的帳號就無法呼叫它們。只有管理員可以新增執行查詢的檢查。

```
orders IN POSTGRES db1 user=monitor password=${secret:pg} database=shop query="SELECT count(*) FROM orders WHERE created_at > now() - interval '5 minutes'" crit=<1
conn   IN MYSQL    db2 user=monitor password=${secret:my} query="SELECT COUNT(*) FROM information_schema.processlist" warn=150
```

`DOCKER` 監控項目透過 Docker socket（`socket=`，預設 `/var/run/docker.sock`）檢查執行探測的節點上的容器：它必須在執行中，而且有健康檢查時必須健康。設 `health=yes` 時它必須有健康檢查（沒有則為 UNKNOWN）並通過：健康檢查仍在啟動時，自容器啟動起 `start-grace=`（預設 30s，最多 1h）內為警告，之後失敗。設 `job=yes` 時容器是一次性任務：執行中最多 `max-runtime=`（預設 1h，1s 至 24h）都沒問題，超過則失敗；結束後它的結束碼必須為 0、沒有因記憶體不足被終止，而且執行時間不超過 `max-runtime=`。已不存在（執行後被移除）或尚未啟動的任務容器為 UNKNOWN。

`PUSH` 監控項目不主動檢查：被監看的工作呼叫它的 push URL（顯示在監控項目頁面；Uptime Kuma 的格式 `/api/push/<token>?status=up|down&msg=…&ping=…` 照舊可用），在 `period=` 加 `grace=` 內沒有呼叫就判為失敗。呼叫也可以說明它回報的是哪個事件，讓重試或重放的呼叫不會被算兩次：`source=` 在多個傳送者共用同一個 URL 時標示傳送者（1 到 64 個字母、數字、`.`、`_`、`:` 或 `-`）；`seq=` 是該傳送者每個事件遞增的數字，不大於上次已接受數字的呼叫會被略過；`id=` 是事件 ID（最多 128 個可見字元），已接受過的 ID 不論狀態都會被略過，保留最近 1024 個 ID；`ts=` 是事件發生的時間（Unix 秒數或 RFC 3339）：監控項目設了 `max-age=`（1s 到 24h）時，比這更舊的事件判為失敗；比伺服器時鐘快 5 秒以上的事件判為 UNKNOWN。`monitor=` 寫出傳送者要回報的監控項目；若 push URL 屬於另一個監控項目就會被拒絕。被略過的呼叫回應 `{"ok":true,"ignored":"…"}`。push URL 已接受的紀錄在重新啟動後仍保留，更換 URL 會清除。被拒絕的呼叫（未知或已更換的 token，或指向另一個監控項目的 URL）會以 `push.reject` 寫入稽核紀錄，每分鐘最多一筆並附次數，token 只以短雜湊標示。

更多服務是透過說其自身協定的第一部分來檢查。`SMTP` 預期 220 問候訊息和對 EHLO 的回應，並在提供 `user=` 和 `password=` 時登入（AUTH PLAIN）；`MQTT` 傳送 CONNECT（提供時附上 `user=` 和 `password=`），並預期 CONNACK 已接受；`WEBSOCKET` 在 `path=` 上升級（預設 `/`）；`AMQP` 預期 `connection.start`，`MONGODB` 預期帶有 `ok: 1` 的 `hello` 回應，`SSH` 預期 `SSH-2.0` 行，`KAFKA` 預期無錯誤的 `ApiVersions` 回應，`MSSQL` 預期 TDS pre-login 回應，`ORACLE` 預期針對 `service=` 的 TNS ACCEPT。最後這六種不會登入。`tls=yes` 會以 TLS 包裝連線。預設連接埠是 25、80、1883、5672、27017、22、9092、1433 和 1521。在 UDP 上，`SIP` 傳送 OPTIONS 並預期 2xx 回應，`RADIUS` 傳送以 `secret=` 簽署的 Status-Server 請求，並預期 Access-Accept（不知道密鑰的伺服器會保持沉默，因此檢查會逾時）：

```
mail  IN SMTP      mail1 user=monitor password=${secret:smtp}
bus   IN MQTT      broker1 tls=yes
auth  IN RADIUS    10.0.0.5 secret=${secret:radius}
pbx   IN SIP       10.0.0.4
```

SERVICE 監控項目會詢問它所在機器的服務管理員（systemd、Windows 服務控制管理員或 launchd）某個服務是否正在執行；它只讀取狀態。只有管理員可以新增或變更它，和 EXEC 一樣。MANUAL 監控項目沒有檢查：它保存你寫入的狀態，`status=up` 或 `status=down`，並以 `message=` 作為原因；編輯該行即可變更它。COMPOSITE 監控項目由其他監控項目判斷：`members=` 指定它們，當它們全部正常時它就正常，或當其中 `need=` 個正常時它就正常。已暫停或處於維護中的成員不計入，在有足夠成員被檢查之前，複合監控項目保持未知。複合監控項目有自己的事件和通知，與其成員的分開，成員也可以是複合監控項目（不能形成迴圈）：

```
nginx IN SERVICE nginx
hold  IN MANUAL  status=down message="database move until 18:00"
site  IN COMPOSITE members=web1,web2,web3 need=2
```

只對監控主機開放該頁面。`select=label=value` 將指標頁面縮小到單一代理、主題或類似項目；多個標籤以逗號分隔，必須全部符合（`select=vhost=/,queue=orders` 表示單一 RabbitMQ 佇列，從 `/metrics/detailed` 或 `/metrics/per-object` 讀取）。符合多個 RabbitMQ 虛擬主機中序列的 select（只給兩個 vhost 都有的佇列名稱）為 UNKNOWN，絕不是它們的總和；頁面上沒有任何序列帶有的 select、頁面沒有的欄位也一樣：數字是缺少，不是零。設定檔是資料檔案（`internal/appprofile/profiles/`）。每個設定檔都說明它最後針對哪個應用程式版本執行（顯示在監控項目表單中）；`scripts/live/start.sh` 會啟動那些應用程式，`go test -tags live ./internal/probe` 會針對它們執行每個設定檔。如要新增應用程式，請參閱 [value-types](value-types.md)，了解欄位可有的類型。
## 告警

通知透過**通道**傳送（訊息傳送到的地方）。**告警通道**是它們的有序清單，每個告警都會傳送到那裡，在**告警 › 通道**下設定（`monitors.conf` 中 `default` 政策的 `chain=`）；通道是 `monitors.conf` 中的記錄，在**告警**下有表單。監控項目可以用 `policy=` 指定另一個清單。

```text
ops-im    IN CHANNEL feishu url=${secret:feishu_ops}
oncall    IN CHANNEL aliyun-sms access-key-id=LTAI… access-key-secret=${secret:ali} sign-name=Ops template-code=SMS_123 phones=13800000000
manager   IN CHANNEL email host=smtp.example.com from=alerts@example.com to=boss@example.com
office    IN PERIOD "mon-fri 09:00-18:00; sat 10:00-12:00"
ops-all   IN CHANNEL group members=ops-im,oncall
night-sms IN CHANNEL aliyun-sms … period=!office
default   IN POLICY chain=ops-all,night-sms mode=all
```

### 通道種類

| 位置 | 種類 | 需要什麼 |
|-------|------|---------------|
| Feishu / Lark、DingTalk、WeCom | `feishu`、`dingtalk`、`wecom` | 群組機器人的 webhook `url=`；機器人簽署時需要 `secret=`（Feishu、DingTalk） |
| Telegram | `telegram` | 機器人的 `token=` 和 `chat=` |
| Slack、Discord | `slack`、`discord` | 傳入 webhook `url=` |
| Microsoft Teams、Mattermost、Google Chat | `webhook preset=teams`、`mattermost`、`googlechat` | webhook `url=` |
| LINE | `webhook preset=line` | Messaging API 通道的 channel access `token=` 和 `to=`（使用者、群組或聊天室 id） |
| Matrix | `webhook preset=matrix` | `homeserver=`、`token=`、`room=` |
| 電子郵件 | `email` | SMTP 伺服器或本機 `sendmail`（見下文） |
| 透過 API 的電子郵件 | `gmail-api`、`msgraph-mail`、`webhook preset=sendgrid`、`resend`、`brevo` | 對於不再透過 SMTP 接受密碼的 Gmail 和 Microsoft 365：應用程式的憑證（見下文）；其他則需要 `api-key=` |
| 簡訊和通話 | `aliyun-sms`、`aliyun-voice`、`tencent-sms`、`tencent-voice`、`twilio-sms`、`twilio-voice`、`webhook preset=clicksend` | 供應商的金鑰，Aliyun 和 Tencent Cloud 還需要已核准的範本 |
| PagerDuty、Opsgenie、Datadog | `webhook preset=pagerduty`、`opsgenie`、`datadog` | `routing-key=`、`api-key=`（Datadog：還需要 `site=`） |
| Jira Service Management、Keep | `webhook preset=jsm`、`keep` | `api-key=`（Keep：自架 Keep 還需要 `server=`） |
| ntfy、Gotify、Bark、Pushover、Pushbullet、ServerChan、PushPlus | `webhook preset=ntfy`、`gotify`、`bark`、`pushover`、`pushbullet`、`serverchan`、`pushplus` | 伺服器和主題，或應用程式的權杖或金鑰 |
| Apprise | `webhook preset=apprise` | Apprise API 的 `server=` 和儲存在那裡的設定 `key=`（`tag=` 挑選其部分服務） |
| 團隊聊天 | `webhook preset=rocketchat`、`zohocliq`、`pumble`、`stackfield`、`webex`、`zulip`、`nextcloudtalk`、`clickup`、`signal`、`threema` | 傳入 webhook `url=`，或機器人權杖和聊天室、串流或通道 |
| 中國、日本、韓國 | `webhook preset=kook`、`onebot`、`milky`（QQ）、`wxpusher`、`pushdeer`、`wpush`、`spug`、`yzj`、`flashduty`、`chatwork`、`kakaowork`、`dooray`、`jandi`、`onechat` | 機器人權杖或 webhook `url=`，以及聊天室或群組 |
| 俄羅斯、伊朗 | `webhook preset=vkteams`、`vk`、`max`、`bitrix24`、`bale` | 機器人權杖和 `chat=` |
| 事件和待命 | `webhook preset=alerta`、`alertnow`、`goalert`、`grafanaoncall`、`pagertree`、`signl4`、`splunk`、`squadcast`、`heii`、`ilert`、`incidentio`、`newrelic`、`halopsa`、`flowtriq`、`gitlab` | 整合 `url=` 或金鑰。復原會解決它們開啟的告警，以事件為鍵 |
| 議題 | `webhook preset=github`、`gitea` | `token=`、`repo=owner/name`；每個告警開啟一個議題 |
| 自動化 | `webhook preset=zapier`、`n8n`、`ifttt` | catch-hook `url=`，或 IFTTT `key=` 和 `event=` |
| WhatsApp | `webhook preset=whatsapp`（Meta Cloud API）、`zapi`、`zenvia`、`waha`、`evolution`、`openwa`、`whapi`、`callmebot`、`onesender`、`360messenger` | 權杖、執行個體或電話號碼 id，以及 `to=` |
| 簡訊 | `webhook preset=infobip`、`plivo`、`telnyx`、`vonage`、`messagebird`、`sevenio`、`46elks`、`octopush`、`freemobile`、`smsc`、`smseagle`、`smsgateway`、`unifonic`、`taqnyat`、`ooredoo`、`zenvia`、`serwersms`、`smspartner`、`promosms`、`smsmanager`、`smsplanet`、`cellsynt`、`gtx`、`bearsms`、`egosms` | 供應商的金鑰、`from=` 和 `to=`（服務接受時，多個號碼以逗號分隔） |
| 電子郵件 API | `webhook preset=sendgrid`、`brevo`、`resend`、`turbosmtp` | `api-key=`、`from=`、`to=` |
| 其他推播應用程式 | `webhook preset=homeassistant`、`gorush`、`lunasea`、`techulus`、`pushy`、`notifery`、`notifyapp`、`signalgrid` | 伺服器或應用程式的金鑰 |
| 其他任何項目 | `webhook` | `url=`；訊息以 JSON 形式，或你自己的 `body=` |
| 你自己的簡訊或語音閘道 | `custom-sms`、`custom-voice` | `url=` 和 `phones=`；每個號碼一個請求，位址中有 `{{.Phone}}` 和 `{{.Title}}`，`header.Name=value` 和 `body=`（預設 `{"phone":"{{.Phone}}","message":"{{.Title}}"}`），`success-match=` |

**告警與通知 › 通道**為每個通道提供表單，**測試**會透過它傳送一則訊息。兩個服務接受任何金鑰，之後才拒絕它，因此它們的測試無法辨別錯誤的金鑰：PagerDuty 和 Datadog。

### 傳送什麼，以及如何變更它

每則訊息都有標題和內文，語言在**設定**下設定。通道可以用 `template=`（**訊息範本**欄位）取代問題和復原的文字。結果的第一行是標題：

```text
ops-im IN CHANNEL feishu url=${secret:feishu_ops} at=all template="{{.Icon}} {{.KindText}}: {{.Name}} {{.StatusText}}\n{{.ReasonText}} — {{.Detail}}\nfor {{.DurationText}} · {{.DetailURL}}"
```

| 名稱 | 說明 |
|------|------------|
| `{{.Name}}`、`{{.Monitor}}` | 監控項目的標題及其在檔案中的名稱 |
| `{{.Kind}}`、`{{.KindText}}` | `PROBLEM`、`REPEAT`、`REOPEN`、`ESCALATE`、`RECOVERY`；以及以文字表示 |
| `{{.Status}}`、`{{.StatusText}}` | `critical`、`degraded`、`ok`…；以及以文字表示 |
| `{{.Reason}}`、`{{.ReasonText}}`、`{{.Detail}}` | 它為何失敗：代碼、以文字表示，以及檢查所看到的內容 |
| `{{.Type}}`、`{{.Target}}`、`{{.Depth}}` | 檢查 |
| `{{.Started}}`、`{{.DurationText}}`、`{{seconds .Duration}}`、`{{rfc3339 .Time}}` | 從何時開始以及持續多久 |
| `{{.Count}}`、`{{.Max}}` | 這是第 … 則通知，共 … 則 |
| `{{.DetailURL}}` | 主控台連結（在**設定**下設定其位址） |
| `{{.Tags}}`、`{{.Priority}}`、`{{.Class}}`、`{{.IncidentID}}`、`{{.Instance}}`、`{{.Site}}`、`{{.DeliveryID}}`、`{{.Icon}}` | 其餘項目 |
| `{{.Title}}`、`{{.Body}}`、`{{.Text}}` | 內建文字，用來在其上新增一行，而不是取代它 |
| `{{.owner}}`、`{{index . "my-key"}}` | 通道自己的選項 |

函式：`upper`、`lower`、`trunc 20 .Name`、`join ", " .Tags`、`json .Tags`、`urlquery`、`pathescape`、`seconds`、`rfc3339`。

- 摘要、報告和系統通知保留自己的文字。**測試**會顯示以範例填入的範本。
- 無法解析的範本，或使用不存在名稱的範本，在主控台儲存通道時會被拒絕。在檔案中它是一個警告（`template_problem`）：會傳送內建文字，不存在的名稱為空。
- `dingtalk`、`wecom` 或 `feishu` 通道上的 `at=` 會在問題時提及人員：`at=all`，或以逗號分隔的電話號碼（Feishu：使用者 id）。復原和報告不提及任何人。
- `webhook` 通道以 JSON 傳送上述全部內容；`body=` 以你自己的範本取代它（`content-type=json|form|text`，標頭用 `header.Name=value`），`url=` 也可以包含名稱，這是 `method=GET` hook 能攜帶的全部內容。在 `form` 內文中，值會為你做 URL 跳脫，和 JSON 內文跳脫其值完全一樣，因此包含 `&` 或 `=` 的名稱仍是一個欄位的值；`{{raw .X}}` 傳送未跳脫的值，`{{urlquery .X}}` 不需要第二次跳脫。送往 Slack 的 hook 可用 `{{slack .X}}` 跳脫 `&`、`<` 與 `>`，使監控名稱或受監控服務回應中的 `<!channel>` 或偽裝的 `<url|label>` 只是純文字。
- 中國的簡訊供應商只傳送已核准的範本：`params="{{.Name}}|{{.StatusText}}|{{.ReasonText}}"` 依序填入範本的變數。

### 限制、重試和後備

- **長度。** 每個服務接受的訊息有大小上限（WeCom 2048 位元組、Telegram 4096 個字元、Discord 2000、Pushover 1024、…）。較長的訊息，通常是每日報告，會在某一行截斷，其最後一行會說明省略了多少行。
- **速率。** 通道最多傳送 `notify.channel-rate`（每分鐘 20 則；通道上的 `rate=6/m` 會變更它），且永遠不超過其服務一分鐘內從單一機器人接受的數量（`notify.service-limits`：DingTalk、WeCom 和 Telegram 20，Discord 30，Slack 60，Feishu 100）。尚無法傳送的內容會等待，長佇列會變成一則摘要。
- **重試。** 失敗的傳送會再嘗試兩次（`notify.channel-retries`，通道上的 `retries=`，`retries=0` 表示不重試），在 2 秒和 5 秒後。會重複的失敗（錯誤的權杖、被拒絕的訊息）不會再嘗試。要求等待的服務（帶有 `Retry-After` 的 HTTP 429，或其自己的「太快」回應）會在該時間後再次被詢問；如果它要求超過 `notify.retry-after-max`（30s），政策的下一個通道會接手該告警。
- **當每個通道都失敗時。** 該告警不計入 `notify.max`，並在 `notify.failed-retry` 後再次傳送（2 分鐘，然後 4、8、…，直到重複間隔），直到有人收到它或問題結束。系統通道和管理員會被告知一次告警通道失敗。
- **每日報告。** 簡訊和語音通道只有在 `report=yes` 時才接收它；其他每個通道都接收它，除非 `report=no`。

- **電子郵件。** `email` 通道傳送到 SMTP 伺服器（`host=`、`port=`、`tls=starttls|tls|none`、`username=`、`password=`、`from=`），或以 `via=sendmail` 透過這台機器自己的郵件系統傳送，就像 Nagios 和 cron 一樣：

  ```text
  ops-mail  IN CHANNEL email via=sendmail to=ops@example.com,dba@example.com
  ```

  不需要其他東西：機器執行的任何郵件系統（postfix、sendmail、exim、OpenSMTPD、msmtp、ssmtp、nullmailer、dma）都會安裝 `sendmail` 命令，並使用該命令，連同其自己的轉送、佇列和重試。它會在 `/usr/sbin`、`/usr/lib`、`/usr/bin`、`/usr/local/sbin` 和 `/usr/local/bin` 中尋找；`program=` 指定另一個位置（只接受郵件系統自己的命令，例如 `/usr/bin/msmtp`）。沒有 `from=` 時，郵件系統會選擇寄件者，就像它為 Nagios 所做的一樣。一旦郵件系統接受了訊息，就計為已傳送；它之後是否到達信箱取決於該郵件系統，因此設定後請試一次**測試**。Windows 上不可用。

- **通道的代理和憑證。** 透過 HTTP 傳送的通道接受 `proxy=`（`http://proxy:3128`、`socks5://…`，或 `env` 以遵循 `HTTPS_PROXY`；其中的使用者和密碼會以密鑰保存）、`ca-file=`（包含簽署服務憑證的 CA 的 PEM 檔案，會加入系統的 CA）和 `insecure=yes`（不檢查憑證；能用 `ca-file=` 時就用它）。透過 SMTP 的電子郵件不經過代理。

- **通道檢查。** 每天一次（`notify.verify-interval`，`0` 關閉它），每個可以詢問的通道都會在不傳送訊息的情況下檢查：Gmail 和 Microsoft 365 取得存取權杖，查詢 Telegram 的機器人、Discord 的 webhook 和 Twilio 的帳號，並登入 SMTP 伺服器。停止運作的通道會成為帶有原因的系統通知，恢復運作時會有另一則；持續損壞的通道會在一週後再次告知。其他通道無法在不傳送的情況下檢查，因此被排除。

- **透過 API 的電子郵件。** `gmail-api` 和 `msgraph-mail` 透過供應商的 API 傳送郵件，適用於不再允許以密碼使用 SMTP 的帳號。

  ```text
  gmail  IN CHANNEL gmail-api client-id=123.apps.googleusercontent.com client-secret=${secret:gcs} refresh-token=${secret:grt} from=alerts@example.com to=ops@example.com
  office IN CHANNEL msgraph-mail tenant=contoso.onmicrosoft.com client-id=0a1b… client-secret=${secret:ms} from=alerts@contoso.com to=ops@example.com
  ```

  *Gmail：* 在 Google Cloud 中，啟用 Gmail API 並建立 OAuth 用戶端（類型「Desktop app」）；以傳送帳號登入一次，範圍為 `https://www.googleapis.com/auth/gmail.send`（例如在 OAuth Playground 中使用你自己的用戶端），並保留它傳回的重新整理權杖。`from=` 是該帳號或其寄件身分地址之一。Google 會在 7 天後結束仍處於「Testing」的應用程式的重新整理權杖：將應用程式設為「In production」（未驗證的應用程式可用於你自己的帳號；Google 會在登入時顯示警告頁面）。已撤銷或過期的權杖顯示為 `invalid_grant`。

  *Microsoft 365：* 在 Microsoft Entra 中，註冊應用程式，新增用戶端密鑰，給予它應用程式權限 `Mail.Send` 並授予管理員同意。`tenant=` 是目錄（租用戶）ID，`from=` 是該租用戶的信箱；應用程式存取政策可以將應用程式限制為那一個信箱。
- **頻率。** `notify.repeat`、`notify.max` 和其他 `notify.*` 可調項目（**進階 › 可調項目**）設定問題重複的頻率以及它傳送多少則通知。
- **時間段。** `PERIOD` 記錄是每週規則（`mon-fri 09:00-18:00`、跨午夜範圍如 `22:00-07:00`、`24:00` 表示一天結束）。通道上的 `period=office` 只在該時間段內使用它，`period=!office` 只在該時間段外使用它。被跳過的通道不是失敗：會嘗試後備鏈中的下一個。
- **聯絡人群組。** `group` 通道同時通知其所有 `members=`；如果任何成員成功，它就成功。成員保留自己的時間段。
- **摘要說明問題種類。** 當許多通知同時排隊時（`notify.coalesce-queue`、`notify.coalesce-wait`），它們會被摘要取代，摘要會區分服務和網路：
  - 自行失敗的服務排在前面，作為「請立即處理」，給它們的負責人；
  - `notify.group-min`（3）個或更多監控項目一起無法解析其名稱時，會報告為 DNS 故障——「請聯絡網路團隊」。不回應的目標不會歸咎於其位址區塊：區塊無法確定哪個交換器或連結失敗。被拒絕的連線是服務的問題：主機有回應，但沒有東西在該連接埠上聆聽。

- **當這台主機失去網路時**，它無法通知任何人，因此在持續期間不傳送任何東西，期間排隊的任何東西之後也不傳送。在辨識出中斷前剛開始、且沒有人被告知（`localnet.backdate`）的失敗會被收回。網路恢復後，每個監控項目都會重新檢查，一則訊息會說明主機失明多久以及什麼仍在失敗；短於 `localnet.notify-after`（5 分鐘）的中斷只會記錄。只會為有人實際收到的問題傳送復原通知。如要在主機離線*期間*被告知，請使用外部心跳（`--heartbeat-url`）或第二個節點。

  主機如何辨識自己的中斷：其閘道停止回應；或至少 `localnet.min-domains`（3）個不同網路（IPv4 /24、IPv6 /48 或註冊網域）中的網際網路目標一起失敗，且其中沒有一個回應；或每個 WAN 錨點都失敗（這台機器上的**執行模式 › 編輯**，**錨點** `wan:IP,IP`）。在網際網路失敗成為告警之前，主機還會詢問網際網路上的幾個**參考點**（`localnet.references`：223.5.5.5、1.1.1.1 和 8.8.8.8，在 TCP 443 上）。如果其中任何一個回應，它自己的網路運作正常，目標會照常告警，即使你的所有目標同時失敗；如果沒有一個回應，它們會計入三個網路，因此只監看一兩個網站的機器仍能辨識自己的中斷，並在之後傳送摘要。如果你的網路封鎖這些位址，請在**進階 › 可調項目**下設定它能到達的位址。
- **簡訊和語音通話。** `aliyun-sms`、`aliyun-voice`、`tencent-sms`、`tencent-voice`、`twilio-sms` 和 `twilio-voice` 通道。範本參數預設為監控項目名稱和狀態；`params="{{.Monitor}}|{{.StatusText}}"` 會變更它們。從 UI 儲存時，金鑰會以密鑰儲存。
- **事件處理常式。** 監控項目上的 `handler="restart-web $SERVICESTATE$ $SERVICESTATETYPE$"` 會在每次狀態變更時，從檢查指令碼目錄執行指令碼，Nagios 風格，環境中有 `UNAGIKUMA_MONITOR`、`UNAGIKUMA_STATE`、`UNAGIKUMA_STATE_TYPE`、`UNAGIKUMA_ATTEMPT`、`UNAGIKUMA_ADDRESS` 和 `UNAGIKUMA_REASON`。它在主節點上執行，每個監控項目一次一個，最多 `engine.handler-timeout`；結果在事件日誌中。只有管理員可以設定它。
- **聯絡人。** **告警與通知 › 聯絡人**列出每個可能接收告警的人，及其電子郵件地址、電話號碼和狀態：**在職**、**休假中**、**已調職**或**已離職**。電子郵件、簡訊和語音通道只傳送給其中在職的人（聊天和 webhook 通道不檢查）：
  - 休假中、已調職或已離職者的地址不會傳送；離職也會停止他們連結的登入和 API 權杖；
  - 被拒絕為不存在的地址（未知信箱、無效號碼）達到 `contacts.bounce-threshold` 次（3）後，不再傳送；
  - 不在目錄中的地址不會傳送。

  一個被排除的收件者永遠不會阻止傳送給其他人的訊息。每個被排除者在通道傳送時都會記錄，通道和**告警**選單會出現紅點說明原因。開啟**告知管理員**（`contacts.notify-admins`）時，系統通道也會收到訊息，每個通道每天一次。

  在 2.6 首次啟動時，你的通道已使用的地址會以在職狀態加入目錄，因此升級後沒有東西會停止。

  寫入 `to=@li` 或 `phones=@li,@oncall` 可使用某人的地址，而不是輸入它們。儲存帶有新地址的通道時，會提供將它們加入目錄，帶來新地址的匯入也會；**匯入它們**會加入你的通道已使用的每個地址。`unagikuma check` 在能讀取資料目錄時報告相同問題。

  每個聯絡人都可以被聯絡：他們需要至少一個有效的電子郵件地址或電話號碼，**透過以下方式通知**指定系統直接聯絡他們的電子郵件、簡訊或語音通道，每個都符合他們擁有的地址。從通道新增的聯絡人透過該通道被聯絡。沒有選擇方式的聯絡人，或其通道已消失或缺少其地址種類的聯絡人，在清單中有紅點。
- **每個告警都說明失敗種類。** 問題通知帶有一行：自行失敗的服務（「服務本身」）、同一個 IP 網段的數個監控項目一起失敗（「可能是該網段、其交換器或上行連結」）、尚無法區分的單一網路層失敗（「不確定」），或這台主機自己的網路。Webhook 以 `"class"` 取得相同內容：`business`、`network`、`uncertain`、`channel_down` 或 `system`。
- **沒有訊息洪水。** 沒有人會在 `notify.backstop-window`（1 分鐘）內收到超過 `notify.backstop-max`（20）個告警。一個人是聯絡人目錄中的某人——他們的電話和電子郵件是一個人——或目錄不知道的地址；聊天室或 webhook 是其中每個人的單一收件者。告警會同時傳送給它針對的每個人：當它傳送給的任何人已用完其份額時，整個告警會被保留，保留的告警會在第一個告警一分鐘後，透過相同通道以一則摘要一起傳出，列出每個告警及其目標，依位址排序，因此沒有東西被遺漏，一串相鄰位址會顯示交換器或連結。問題、提醒、升級和復原都計入，無論多少通道攜帶它，每個告警對每個人只計一次。關於系統本身的訊息永遠會傳出。`notify.backstop-max=0` 關閉此功能。
- **為什麼我（沒有）收到通知？** 監控項目抽屜的**通知**區段以文字說明：維護、父項目已停止、這台主機自己的中斷、只有部分節點失敗、仍是 SOFT、已確認、已靜音、已消音，或通知限額。

### 事件報告

關於告警的每個決定都會記錄：已排隊、已傳送或失敗（以及在哪個通道上）、在本機中斷期間保留並釋放、合併成摘要、已捨棄、被維護抑制、已確認。從該記錄中，每個事件都會得到一份報告，一份你可以轉交的事後檢討：

- **前因**——前一天的設定變更和系統事件；
- **偵測**——第一個失敗的檢查、如何確認它，以及證據；
- **通知**——告知了誰、何時、在哪個通道上、什麼被保留或合併以及原因、多久後有人被告知以及多久後被確認；
- **復原**——何時再次正常以及持續多久；
- 這台主機是否一直在監看（檢查中的間隙、重新啟動、本機中斷），因此安靜時段不會被誤認為一切正常。

從問題頁面上事件的**報告**連結開啟它，並下載為 Markdown、HTML 或 JSON，或從命令列寫出：

```text
unagikuma report incident 42 --format md|html|json [--lang zh] [-o report.md]
```

`GET /api/v1/incidents/ID/report?format=md|json|html` 將相同內容提供給任何可以讀取它的人。報告只使用已記錄的內容；保留期後修剪的歷史也會從中消失。

### 已公告的變更

**通知與狀態 › 變更**向相關人員公告計劃工作——交換器升級、資料庫遷移：

- 公告會立即透過政策傳出（或直接傳送到選定的通道），並在開始前提醒（`changes.reminders`，`24h,1h`；只有在公告之後到來的提醒），開始時有一則通知，如果它超過結束時間仍未關閉，也有一則通知。
- 其篩選器（`group:core`、`tag:site:bj`、…）符合的監控項目在該時段處於維護中：失敗不會通知，也不計入正常運作時間。不需要 `MAINT` 記錄。
- 它可以在狀態頁上放置維護通知，該通知會以結果關閉。
- 它以回執結束：**已完成**或**已復原**並附備註，或在開始前**已取消**。移動時段會告知每個人新時間，並重新開始提醒。
- 歷史可以搜尋並匯出為 CSV。通知是你可以變更的範本；內建範本是英文和中文。
### 計數方式

- **未處理問題**是任何種類的未結事件，包括區域性和低優先級的事件，且沒有人確認或靜音。側邊欄、總覽、問題頁和 `/metrics`（`unagikuma_unhandled_problems`）都使用同一個定義。無法判斷的監控項目（UNKNOWN）沒有事件；它依其狀態計數。
- **可用率**是上線時間 ÷（上線 + 停機時間）。DEGRADED（緩慢）算作上線，其占比會另外報告。維護時段和沒有檢查的空缺兩者都不算。確認故障所花的時間（SOFT）會先保留：如果故障確認，就算停機；如果檢查先恢復，就算上線。因此從一開始就失敗的監控項目會顯示 0%。
- **覆蓋率。** 只有當監控項目在某個時段內至少被監看 `uptime.min-coverage`（10%）時，才會顯示該時段的可用率；在此之前，UI 顯示「—」和已監看的比例。因此一小時前才新增的監控項目不會宣稱有 30 天的數字。
- **變更正在失敗的檢查**，例如逾時、預期關鍵字，甚至目標，會保留其未結事件，並立即再次檢查。如果仍然失敗，不會第二次通知任何人；如果通過，會送出通常的恢復通知。沒有未結問題的檢查會重新從 PENDING 開始。
- **確認**會保留為歷史記錄：再次確認會新增一筆帶備註的記錄，而不是取代第一筆，第一筆確認的時間也會保留。

## 狀態頁

```text
public IN STATUSPAGE "Example Inc. status" select="group:public" subscribe=mailer domain=status.example.com
```

- 頁面會在 `/status/NAME` 顯示所選監控項目，以及它們在 `windows=`（24h、7d、30d、90d）內的可用率。目標和原因永遠不會顯示。即使沒有 `STATUSPAGE` 記錄，`/status` 仍有一個公開頁面，顯示公告板且不顯示監控項目（每個監控項目都在需要登入的值班牆面螢幕上）；你定義的第一筆記錄會取代它，並說明它顯示哪些監控項目，之後 `/status` 會重新導向到第一筆記錄的頁面，因此指向它的連結仍可使用。
- **公告**在**公告**下撰寫：標題、訊息和嚴重程度，`info`、`minor`、`major` 或 `maintenance`（API 拒絕其他值；主控台稱它們為 Notice、Minor issue、Major outage 和 Maintenance）；未結的公告顯示在最上方，已解決的公告在 *Past notices*（過去的通知）下顯示 `statuspage.resolved-shown`（7 天）。該頁面監控項目在未來一週內的維護時段也會列出。
- **訂閱。** 使用 `subscribe=CHANNEL`（一個電子郵件通道）時，訪客可以透過電子郵件訂閱。他們先用連結確認，每封訊息都有取消訂閱連結。當你發布或更新公告時，勾選 *E-mail subscribers*（寄給訂閱者）。請求依地址限制（`statuspage.subscribe-rate`），未確認的訂閱有上限（`statuspage.max-pending`）。每個頁面在 `/status/NAME/feed.atom` 也有 Atom 摘要。
- **自有主機名稱。** 使用 `domain=status.example.com` 時，對該名稱的請求會在 `/`（和 `/feed.atom`）取得該頁面；主控台和其 API 無法透過該名稱存取。將該名稱指向伺服器，並在前面放一個 TLS 代理，或給伺服器一張該名稱的憑證。
- 徽章：公開頁面上監控項目的 `/badge/MONITOR/status.svg`、`uptime.svg` 和 `latency.svg`。

## 兩台機器與叢集

單台機器就是完整的設定。當一台機器或一個站點的網路停機時監控仍須繼續運作，或要從多個地點查看目標時，就新增第二台機器，或更多台。

**每台機器都是完整的伺服器，會自行檢查和告警。** 叢集的機器共用一份設定，並互相顯示各自看到的情況，但它們永遠不會投票決定目標是否停機，也永遠不會阻止彼此的告警。當兩台機器都看到問題時，你會收到兩封訊息。這是刻意的：問題永遠不會因為預期另一台機器會報告而被漏掉。

### 加入一台機器

1. 在第二台機器上安裝 Unagikuma，並照常執行，使用它自己的資料目錄和管理員帳號。
2. 在第一台機器，也就是**主節點**上，開啟**執行模式 › 加入碼**並產生一組碼。它只能使用一次，有效期為 `cluster.join-code-ttl`（1 小時）。
3. 在第二台機器上，開啟**執行模式 › 加入叢集**並貼上該碼。它自己的監控項目會被刪除，或者如果你選擇，會以暫停狀態匯入主節點，放在以它命名的區段中，以便在那裡檢視並恢復。

加入的機器會透過 TLS 向外連線到主節點的連接埠（預設 8077），因此它可以位於 NAT 後面。如果中間必須放東西，請使用 TCP 代理，不要使用 HTTP 代理。

> 在 2.2 之前，節點也可以是只做探測的代理程式（`unagikuma agent`）。代理程式已經移除：每個成員都是完整的伺服器，`unagikuma agent` 只會印出錯誤。要遷移舊代理程式，請見[將叢集升級到 2.2](per-site-upgrade.md)。

### 每台機器做什麼

- **檢查**共用設定的每個監控項目，但限於其他站點的監控項目除外（見下文），並使用它自己的排程、歷史和事件。
- **告警**透過共用通道自行送出。每封訊息都會以節點名稱指出送出的站點，主節點的訊息也一樣（標題中的 `[b]`、webhook 內容中的 `site`），並列出每個站點的最新結果，例如 `Observations: b ×, unagikuma ×, 0/2`；過時的結果會標記 `~`。這些結果只是背景資訊：它們永遠不會阻止或觸發告警。
- **立即詢問其他站點。** 當其他站點也檢查的監控項目在這裡第一次失敗時，在故障確認之前，會要求那些站點立即檢查它。當這裡確認故障時（經過重試後），它們的回覆通常已經到達，因此告警的站點列會對每個站點說明它是否「在故障後檢查過」，或給出它最後的結果以及那是在故障前多久。沒有任何事會等它們：無法連到的站點，或回覆太晚的站點，只會顯示它最後的結果。只有證明自己身分的站點才會被聽取，只有站點自己檢查且以相同方式定義的監控項目才會被檢查，每個監控項目最多每五分鐘詢問一次，許多故障同時發生時會以一個請求送到每個站點。
- **判斷自己的網路。** 每台機器會辨識自己的中斷，並在中斷期間保留自己的告警，如[告警](#告警)下所述。網路停機的機器無法送出任何東西，這正是其他機器存在的目的。
- **保留自己的確認與靜音。** 確認或靜音告警會影響送出它的站點的事件，即使是在節點上操作也一樣。共用設定中的維護時段適用於每個站點。
- **只在本站點暫停與恢復。** 暫停或恢復監控項目會停止或啟動你操作的那台機器上的檢查和告警；其他站點保留自己的暫停狀態。主節點不可達時它也能運作，且不會變更共用設定。（設定檔中的 `disabled=yes` 仍是共用設定。）
- **將記錄送到主節點**：連線時每分鐘送一次，連結恢復後立即送出它自行記錄的一切，並標記撰寫它的站點。主節點的歷史和事件清單會顯示每個站點；每個站點保留自己的稽核鏈。

使用兩台機器時，主節點 `unagikuma` 和 `b`，情況如下：

| 發生什麼事 | 訊息 |
|---|---|
| 商店對所有人停機 | 兩封：每台機器各一封，每封都列出兩個結果 |
| 商店只從 b 的辦公室不可達 | 一封，來自 b |
| 主節點停機 | b 說一次它的對等節點不可達，然後繼續自行檢查和告警 |
| 主節點恢復 | 主節點說明它停機了多久；b 說它已恢復上線 |

### 主節點停機時

其他機器會用它們收到的最後一份設定副本繼續檢查和告警。主節點停機時無法變更設定：每台其他機器都會以「configuration is read-only on this site」拒絕編輯。等主節點恢復後再編輯，或將主節點角色移到另一台機器（見下文）。

### 只給部分站點的監控項目

預設每台機器檢查每個監控項目。只存在於一個站點的目標放在一個區段中：

```text
bj  IN NODE "Beijing office" region=north
$SCOPE region:north                    ; checked by north sites only
bj-core IN PING 10.10.0.1
$SCOPE *                               ; back to every site
```

只有指定的站點會檢查這些監控項目。單一監控項目上的 `nodes=bj,sh`（或 `nodes=region:north`）作用相同，並優先於區段。

限於部分站點的監控項目只在那裡檢查：當這樣的站點停機時，沒有其他人會接手。叢集會報告該站點離線，但監控項目本身在站點恢復前不會被檢查。對於任何一台機器運作時都必須監看的目標，請不要指定站點（預設），或至少指定兩個站點。

`quorum=` 和 `partial-escalate=` 仍被接受，讓舊檔案可以載入，但它們不再有任何作用：沒有站點會在告警前等其他站點。

### 站點本機設定

在**節點 › 站點本機設定**下（`<data>/local.monitors.conf`，格式與 `monitors.conf` 相同；儲存時會加入 `$FILE` 列，簡短形式如 `ping 8.8.8.8` 會回覆要寫入的完整列）。在單台機器上，該區段會隱藏，直到檔案中有內容。每台機器可以有自己的監控項目和通道，例如該辦公室的路由器。它們會在那裡以任何角色檢查和告警，永遠不會送到其他機器，也永遠不會被主節點的副本、加入或提升覆寫。共用設定已使用的名稱會保留共用定義。

### 節點狀態

**執行模式**顯示每台機器。每台機器每 `cluster.peer-interval`（10 秒）檢查其他機器，並報告它連到什麼、自己的健康狀況，以及它上次通知如何送出。只有當叢集超過一半無法連到一台機器時，它才會被報告為**停機**，而且只有本身能連到超過一半的機器才能報告；少數派的機器會說它無法判斷。使用兩台機器時，兩邊都無法確認對方停機，因此每台只報告它的對等節點不可達。使用三台時，一台遺失的機器會由其他兩台確認。這個狀態只關於機器本身；它不會改變目標的判斷方式。

`unagikuma node list` 列出機器，`unagikuma node revoke NAME` 會在一個 ping 間隔內中斷一台機器的連線。機器只能用加入碼新增；`node add` 和 `node token` 曾服務舊代理程式，現在會說明這一點並停止。

### 移動主節點角色

沒有選舉：哪台機器是主節點由你決定，移動它只需一次點擊。

1. 給應該能接管的機器一個**備援位址**，在**節點 › 編輯**下（`bj IN NODE standby=https://10.0.0.2:8077`）。它之後會保留主節點狀態的副本，包括資料庫、`monitors.conf`、密鑰和叢集 CA，每 `cluster.standby-sync`（5 分鐘）更新一次，並在每次設定變更後更新。每台機器都會得知備援的位址。
2. **計畫性**（維護、新硬體）：在備援上選擇**節點 › 設為主節點**。它會取得目前狀態並以主節點身分重新啟動；其他機器會自行移過去。人員及其聯絡方式、節點權杖、密鑰和 CA 都會一起過去，因此不需要重新加入任何東西。登入帳號不會（見下文）。
3. **主節點遺失**：在備援上選擇**執行模式 › 接管為主節點**（或停止它並執行 `unagikuma promote`）。主節點仍有回應時，接管會被拒絕，因為那會產生兩個主節點：改為從主節點交接來移動角色。只有對於仍在執行但已損壞的主節點，才能強制接管。被網路與主節點切斷的成員無法分辨主節點是否仍在執行，因此要像對待主節點自己的管理員帳號一樣對待成員的管理員帳號。舊主節點不可達後，其他機器會移到它那裡。

**登入帳號屬於一台機器。** 它們不會在叢集的機器之間複製，API 權杖也不會：每台機器保留在它上面建立的帳號和權杖。接管後，備援擁有它之前的帳號，而不是主節點的帳號。因此在你依賴備援之前，先在它上面建立你需要的管理員和操作員帳號（**設定 › 使用者**）；安裝時建立的帳號已經在那裡。副本唯一做的事是針對聯絡目錄中標記為已離職的人員：他們在備援上的登入會在每次複製後停用。

如果備援的主節點狀態副本比 `cluster.standby-stale`（15 分鐘）更舊，它會開啟一個系統事件，**Standby … has an old copy of the master's state**（備援……擁有主節點狀態的舊副本），因此停止更新的副本會現在被發現，而不是在主節點遺失時。副本再次更新時它會結束。離線的備援會改為報告為離線，不是備援的節點不會以此判斷。

每次交接都會提高一個 **term**（任期）。機器會跟隨它們看過的最高 term。被取代的主節點回來時，新主節點會告訴它（以叢集 CA 簽署的通知），或由第一台連到它的機器告訴它；它之後會以自己的站點名稱重新加入為普通成員並繼續檢查，只有新主節點接受設定變更。遺失後的接管永遠由人執行：沒有法定人數時，自動接管會在網路分割時每次都分割叢集。

## 使用者

**設定 › 使用者**管理這台機器的帳號；在叢集中每台機器有自己的帳號（見[移動主節點角色](#移動主節點角色)）。有三種角色：

- **管理員**：一切，包括所有監控項目、使用者、聯絡人、通道、區域和節點。
- **操作員**：新增、變更、暫停、恢復和刪除監控項目，確認和靜音問題，並設定維護時段。
- **檢視者**：讀取。

操作員也可以限於某些 `$SCOPE` 區段（`region:north`、`bj`）：他們之後只能變更那些區段中寫的內容。

### 登入限制

登入依來源和帳號分層限制，永遠不以全域「所有登入」限制，因為來自許多地址的洪流可能填滿它，然後把所有人鎖在外面。請求依每個來源網路（IPv4 地址，或 IPv6 /64）以 `api.login-rate` 可調參數計量（預設每分鐘 5 次）。失敗的登入分開計數：一分鐘內來自一個來源網路的五次失敗，或針對一個帳號的五次失敗，會將該鍵鎖定一分鐘。鎖定在檢查密碼之前套用。已成功登入過的瀏覽器帶有裝置 cookie；該裝置不會被鎖定，因此在針對帳號的洪流期間，正確密碼仍可使用。從未登入過的瀏覽器在洪流持續時會和所有人一起被鎖定；要讓它進入，在伺服器上執行 `unagikuma device-link [USER]`，並在該瀏覽器中開啟它印出的連結（有效 15 分鐘，將瀏覽器標記為 USER 的已知裝置，且不登入任何人），然後照常登入。成功登入會清除計數。密碼檢查本身有界限作為後備（最多同時執行兩個，每個約 64 MiB 雜湊記憶體）；進一步的檢查會等幾秒鐘等空位，然後以「too many requests」拒絕，讓記憶體保持有界。

### 群組

監控項目可以屬於一個**群組**（監控項目上的 `group=`，其表單中的 Group 欄位）。非管理員的帳號在建立或編輯時可以被給予一些群組（**設定 › 使用者**）：它之後只能看到那些群組中的監控項目，作為操作員也只能變更它們。沒有被給予群組的帳號看不到監控項目。沒有群組的監控項目只有管理員可見。

限於群組的帳號：

- 只看到其群組中的監控項目，及其事件、事件記錄、報告、主機、到期日和維護時段；即時更新會省略其餘部分。任何其他監控項目都回應得像不存在一樣；只有其自己的監控項目所依賴的監控項目（`parent=`）的狀態會顯示在依賴者旁邊。
- 將新監控項目放入其群組（有多個時由它選擇），且無法將監控項目移出其群組。
- 選單有總覽、監控項目、問題和事件。通道、聯絡人、區域、狀態頁和設定仍歸管理員。事件報告只列出觸及該監控項目的設定變更。
- API 權杖由管理員建立，且不限於群組，除非管理員限制它們：以 `groups` 建立的權杖（**進階 › API 權杖**下的 Monitor groups 欄位）會像帳號一樣受那些群組限制，它只看到它們的監控項目，並且以 `write` 範圍只能變更它們；它不能有 `admin` 範圍，也得不到全域數字（`/metrics`）。

要讓兩個部門完全分開（他們自己的通道、人員和設定），請執行第二套安裝：見[在同一台機器上安裝多套](#命令列)。

### 區域

區域是一組節點（`NODE` 記錄上的 `region=`）。監控項目由其區域的節點檢查（`region=north`）；**global**（全域）是預設，也就是每個節點。**進階 › 區域**（管理員）從節點新增區域、變更其節點，並刪除它們：被刪除區域的監控項目會移到全域。在清單中選取監控項目並使用**移動**，在一次變更中變更它們的群組或區域（管理員；它在稽核日誌中）。

監控項目清單依群組、區域和標籤篩選；搜尋也接受 `group:web`、`region:north` 和 `tag:db`。

通知去向：

- **告警通道**（**告警 › 通道**）會依序嘗試，直到一個成功，或以 *Send to all*（送給全部）送給全部。每個監控項目都使用它們，除非它指定自己的政策（`policy=`）。
- 監控項目可以有兩個例外之一：`mute=yes`（記錄問題，不送出任何東西）或 `system-channel=yes`（改為送到系統通道）。
- **系統通道**是 `system=yes` 的通道。它們接收系統自己的通知、沒有告警通道時的每個告警，以及告警通道未能送達的問題。

**設定 › 稽核**列出帳號、角色和區段（變更前後）、權杖、密鑰（只有名稱）、節點和設定的每個變更，並附人員或權杖、區段和來源地址；磁碟檔案中的設定編輯也會列出（每筆記錄變更前和現在的樣子），登入和失敗登入、備份、還原、匯入、密碼重設，以及系統自行做的事（本機中斷期間的保留及其解除、重新啟動、當機、時鐘跳躍、升級）也一樣。高風險項目會醒目標示，並可依風險、人員、來源地址、登入和時間篩選。`GET /api/v1/audit?actor=&action=&area=&session=` 為管理員提供相同內容。

透過 Web UI 或 API 做的每個項目也會說明它來自哪個登入和哪個瀏覽器或程式（`detail.client`：`session` 和 `ua`；CSV 匯出將它們作為最後兩欄）。登入是一個短標籤，在一次登入中做的每個變更都相同，每次登入都不同，因此共用一個帳號的人，即使在一個辦公室地址後面，仍可區分；點擊標籤可列出該登入的變更。API 權杖的標籤是它的前綴。在**設定 › 使用者**下給每個人自己的帳號，仍比標籤能說明更多。

項目保留兩年。只有伺服器的 `--audit-retention`（或 `UNAGIKUMA_AUDIT_RETENTION`），30d 到 3660d，可以縮短它：設定中的 `retention.audit`，Web UI 可以存取，只會讓它更長，Web UI 會顯示它但不讓任何人變更，因此沒有人可以從 Web 清除日誌。

日誌無法被悄悄變更：每個項目都帶有前一個項目的雜湊。頁面的**檢查完整性**按鈕和 `unagikuma audit verify` 會說明項目是否被變更、插入或移除，以及是哪一個。`verify` 印出最新項目的雜湊；將它保存在別處，之後以 `--head HASH` 傳入，以證明尾端沒有被切掉。`unagikuma audit export --format csv|json [--since 30d] [--high]`（或頁面的匯出按鈕）會寫出日誌。和頁面一樣，兩個命令都需要已註冊的安裝；未註冊時它們會說明並以狀態 1 結束。

無論安裝是否註冊，日誌都會記錄，但讀取它，包括頁面、匯出和完整性檢查，需要註冊；未註冊的安裝會被告知，註冊前記錄的一切在註冊後都在那裡。見[註冊與限額](#註冊與限額)。

## 牆面螢幕

給營運室的電視：每個監控項目是一個大六邊形，問題在前並亮起（嚴重問題會閃爍，直到有人確認），底部有計數、時鐘和最新問題。它是唯讀的，每 10 秒更新一次；如果一分鐘沒有新資料到達，紅色橫幅會說明，因此凍結的螢幕永遠不會被誤認為安靜的螢幕。

- 登入後，開啟 `/wall`（或**公告 › 值班牆面螢幕**）。
- 對於不應登入的電視，在**進階 › API 權杖**下建立唯讀 API 權杖，並開啟 `https://monitor.example.com/wall#token=uka_…`。`#` 後的權杖不會被瀏覽器送到伺服器或 Referer 標頭中。任何有該地址的人都可以看到監控項目名稱和狀態，因此要像密碼一樣對待它；撤銷權杖即可結束它。

牆面永遠是深色的。

## 給管理者的摘要

`/summary` 是給不負責監控的人的一頁：現在是否一切都在運作、7、30 或 90 天的可用率與前一時期的比較、事件數量、平均恢復時間和總停機時間、每日可用率圖表、需要關注的服務和最新事件。它是唯讀的，每分鐘更新，並以 A4 列印。

登入後開啟（**公告 › 摘要**），或對於不登入的人，以唯讀 API 權杖開啟 `/summary#token=uka_…`，和牆面螢幕一樣。讀者只看到其帳號或權杖可看的監控項目。數字來自 `GET /api/v1/reports/summary?range=7d|30d|90d`。

## 主題

點擊標誌可依序切換免費的淺色綠、鄉村和深色綠；彩色主題則在淺色與深色之間切換。選擇會保留在你的帳號中。狀態顏色在每個主題中意思相同。

「設定 › 進階 › Buy me a coffee」（註冊後顯示為「樣式與品牌」）提供十九套色彩主題（Classic Indigo、Engineering Blue、Forest Green、Midnight Navy、Graphite、Ocean Teal、Arctic Blue、Bamboo、Matcha、Sandstone、Glacier、Sakura、Lavender、Burgundy、Tangerine、Terminal、Nordic、Solar Paper、Obsidian），每套都有淺色與深色。沒有淺色／深色開關：預設的 Matcha 配色、鄉村配色和前三套主題（Classic Indigo、Engineering Blue、Forest Green）免費，點名稱旁的調色板按鈕（🎨）依序切換淺色 Matcha、鄉村、深色 Matcha。其餘十六套主題和樣式一樣，保留需要註冊：未註冊時，管理員或帳號只能在這個瀏覽器分頁試用（不儲存），要保留——作為整個安裝的預設（套用於所有帳號與公開狀態頁）或供某個帳號使用——需要註冊。每個帳號也可以自行覆蓋安裝的主題（點擊側邊欄底部的你的名字 › 我的配色主題：使用系統預設、免費的預設 Matcha、鄉村，或十九套之一；點名稱旁的調色板按鈕（🎨）依序切換淺色 Matcha、鄉村、深色 Matcha，並保留為這個帳號自己的選擇）。管理員選擇整個安裝的主題時，會放棄自己帳號的主題，讓主控台顯示剛選的顏色。註冊期間保留的主題在授權結束後不會再使用：安裝和帳號會回到預設的 Matcha 配色，儲存的選擇在再次註冊時會回來。以舊主題名稱儲存的選擇會回到預設的 Matcha 配色。每套主題的文字與狀態顏色都符合 WCAG AA（4.5:1）。

## HTTPS

**設定 › HTTPS** 在同一連接埠用 TLS 提供主控台，不需要反向代理。新安裝預設使用自簽憑證；已有安裝升級時保持原設定（包括明文 HTTP），不會自行切換。在此切換立即生效，不用重啟。切回明文 HTTP 前會先警告：密碼和工作階段 Cookie 將未加密傳送，網路路徑上的任何人都能讀到。

- **自簽**（免費，新安裝預設）：一年期憑證，到期前自動續期。填你開啟主控台用的主機名或 IP；`localhost` 和本機名稱永遠包含。瀏覽器會警告，因為沒有公開機構簽發；可在同一頁下載憑證並在你的裝置上信任它，或在接受警告前核對指紋。
- **上傳**（免費）：自己的 PEM 憑證與私鑰。過期、尚未生效、弱金鑰（RSA 小於 2048 位）會被拒絕並說明原因。
- **自動（Let's Encrypt / ACME）**（註冊）：公開域名的憑證，自動簽發與續期。Let's Encrypt 必須能從公網存取本伺服器，先把公網 80 連接埠（HTTP-01）或 443 連接埠（TLS-ALPN-01）轉發到主控台連接埠；沒有轉發，簽發會失敗。IP 和本機名稱拿不到公開憑證，請用自簽。ACME 聯絡信箱為選填；想收到 Let's Encrypt 的到期與帳號通知，請填入你自己的信箱。

明文 HTTP 可跳轉到 HTTPS（上傳與自動憑證預設開啟，並送 HSTS；自簽預設關閉，讓說明瀏覽器警告的頁面仍可開啟）。跳轉開啟時，瀏覽器頁面會跳轉，明文 HTTP 的工作階段 API 呼叫則回 `426` 與 JSON 代碼 `https_required`（HTTPS 位址在 `Location`），而不是跳轉；Bearer 權杖呼叫（登入與首次設定除外，它們帶著密碼）、叢集協定、push 端點、公開狀態 API 與 `/healthz` 既不跳轉也不拒絕。跳轉保留瀏覽器使用的位址（區域網路上的 IP 位址、`.lan` 名稱）與連接埠；`Host` 不是單純主機名稱或位址的請求會以 400 拒絕，而不是被送到別處。跳轉關閉時，經明文 HTTP 開啟的登入頁會在 HTTPS 啟用時指向同一主控台的 HTTPS 位址。用 `--tls-cert` / `--tls-key` 啟動會把此頁鎖定為你的憑證，用 `--http` 啟動則鎖定為明文 HTTP：命令列優先，直到移除參數，之後回到已儲存的選擇。

## 註冊與限額

沒有授權時一切都能運作，在這些限制內：最多 5 個帳號；在單套安裝上最多 300 個監控項目；在叢集中共用設定最多 300 個監控項目，每個站點自己的設定最多 30 個，最多 2 個節點，包括主節點。每個帳號都計入 5 個，無論其角色。稽核日誌只有註冊後可用（無論如何都會記錄；讀取、匯出和驗證它需要註冊）。要註冊，請聯絡作者，並提供**設定 › 註冊**下顯示的安裝編號；會為該編號發行試用授權。在那裡安裝你收到的 `license.json`。

在單套安裝上，一切都計在一個數字下：`monitors.conf` 和站點本機設定一起，無論是在 Web UI 中新增、手動新增或透過匯入。在叢集中，共用設定在主節點計數，無論其監控項目在哪裡執行；每個站點自己的設定（`local.monitors.conf`）只在該站點計數和判斷。安裝為自己新增的兩個閘道監控項目不計數；暫停的監控項目計數。節點在主節點計數：主節點和每個 `NODE` 記錄，無論如何新增（加入碼、Web UI、API、手動編輯的檔案或匯入）。第三個節點會以 402 `quota_exceeded` 拒絕，加入被拒絕時加入碼保持未使用。節點限制沒有既有權益保留：超過限制的設定——手動編輯、匯入，或授權結束後留下的——會被拒絕且不套用；最後一個在限制內的版本繼續運作，若沒有，Unagikuma 會停在修復模式等待。安裝涵蓋這些節點的授權後，設定無需重新啟動即可套用。

監控項目限制只會拒絕成長：會使計數超過其限制*且*超過已在運作數量的變更會被拒絕，在 Web UI 中、透過 API、透過匯入和在手動編輯的檔案中都一樣，在手動編輯的檔案中運作中的設定保持原樣，通知會指出限制。編輯或刪除監控項目永遠不會被拒絕，因此超過限制的安裝正常運作，並透過刪除縮小回來；超過時，主控台會顯示常駐通知，顯示計數與限制的對比。Unagikuma 停止時成長超過限制的檔案，在下次啟動時以相同方式判斷：最後版本繼續運作，橫幅說明原因。第一次啟動沒有可比較的東西，因此檔案照原樣運作，超過時顯示超限通知。匯入會取得直到限制的監控項目；超過的監控項目不會匯入，並在報告中列出，以限制為原因。

經典介面樣式免費。其他樣式各自變更整個版面，不只是顏色：現代儀表盤（網路營運中心，深色藍圖格線、會在頁面上方展開的細圖示列、帶括號的面板、等寬數字、失敗會閃爍直到處理）、連鎖店（側邊的大色塊觸控磚）和匠心工坊（右邊緣的索引標籤、帳本頁）。在手機上，無論選了哪種樣式，主控台都是經典樣式加短選單。這些樣式需要註冊：在任何安裝上都可以先看（在頁面樣式設定中點擊它；只在這個瀏覽器分頁顯示、不儲存，開新分頁或登出即結束），但要保留——作為預設、供某個帳號使用、或用在狀態頁上——需要註冊；選擇它時會要求註冊。標誌同樣可以先試用，不會上傳也不會儲存。仍設定為舊版本樣式的安裝或帳號會回到經典。

在叢集中，每個其他站點看到的每個監控項目情況，清單中和其頁面上的 ✓ ✗ ⊘，以及告警中的站點列，永遠顯示且免費：也沒有授權。

授權新增稽核日誌（帶匯出和完整性檢查）、產品自己的名稱、標誌、狀態頁頁尾，以及可保留的十六套註冊配色主題和所有這些樣式；沒有什麼可選，已註冊的安裝擁有全部。它說明自己的帳號、監控項目和節點數量（未說明：沒有限制；在節點受限之前發行的授權未說明節點數量，因此它們不受限），且永遠不給少於免費數量的數量。授權到期或移除時，免費限制再次適用。超過限制時，新增新帳號或匯入帳號、節點，或超過上述規則的監控項目，會被拒絕並顯示訊息。移除授權時，已在使用中的監控項目和帳號不會被關閉；超過節點限制的設定如上所述會被拒絕。註冊頁顯示使用量與限制的對比。

## 從 Uptime Kuma、Nagios、Checkmate 或 Gatus 遷移

匯入會新增 Unagikuma 能執行的內容，並列出其他一切及原因和替代做法。它永遠不會變更或刪除已在這裡的監控項目，因此執行兩次是安全的：第一次過來的內容會列為已在這裡。每個匯入的監控項目都以暫停狀態開始，在你恢復它之前不會檢查或告警。永遠先以 `--dry-run` 查看。在新機器上，你可以在第一次啟動前匯入：匯入會建立資料目錄。

**從另一套 Unagikuma。** 在**設定與匯入 › 匯入與匯出**下選擇 Unagikuma，並上傳另一套安裝的 `monitors.conf`（其*僅設定*匯出，見下文）。預覽在新增任何東西前列出每筆記錄：

- 已在這裡實際生效的記錄（相同的檢查，填入其檔案的預設值）會保持不動，因此匯入相同檔案兩次不會新增任何東西；
- 名稱被不同監控項目占用的監控項目會以空閒名稱新增（`web-2`），與它一起匯入的監控項目的 `parent=` 會跟隨；
- 名稱被占用的通道、時段、狀態頁或通知政策保持這裡的樣子，因為監控項目以名稱指它們；
- 監控項目保留它原有的時序：另一個檔案標頭中的間隔、重試、逾時和嘗試次數，在與這個檔案不同時會寫入它；
- 每套安裝為自己新增的閘道監控項目會省略；區段（`$SCOPE`）不會保留，監控項目會到你選擇的區段；
- 密鑰值不在檔案中。指定了這裡不存在的 `${secret:NAME}` 的通道會被省略——因此沒有通道剩下的群組或通知政策也會省略——監控項目仍會匯入；預覽會指明省略了什麼、移除了哪些引用（`policy=`、`subscribe=`、`members=`、`chain=`、`escalate=`），請在**告警 › 通道**下以其認證資訊重新新增這些通道，或以完整的加密備份遷移。其他指定缺少密鑰的記錄仍會阻擋匯入，直到你在**進階 › 密鑰**下新增它，因為指定缺少密鑰的設定會被拒絕；
- `$INCLUDE` 會被拒絕，`$SET`、`$DEFAULT`、`$TAG`、`$QUORUM` 和 `$DIALECT` 會在預覽中指明未帶過來。

相同功能可透過 `POST /api/v1/import/unagikuma` 使用（加上 `?apply=1` 以套用）。

**從 Uptime Kuma**（1.23 和 2.x）。停止 Uptime Kuma，然後：
```sh
unagikuma import kuma --dry-run /path/to/uptime-kuma/data/kuma.db
unagikuma import kuma /path/to/uptime-kuma/data/kuma.db
```

Uptime Kuma 1.x 的 JSON 備份也可以用，但裡面沒有帳號、維護時段或狀態頁。會匯入的內容：HTTP、keyword、JSON query、TCP port、ping、DNS、push（push URL 會繼續可用：只有伺服器位址改變）、Docker、gRPC、Redis、PostgreSQL 和 MySQL 監控項目，以及它們的間隔、重試、群組（巢狀群組會變成 `Parent / Child`）、標籤和暫停狀態；通知（Feishu、DingTalk、WeCom、Telegram、Slack、Discord、webhook、SMTP、ntfy、Gotify、Pushover、Teams、PagerDuty、Matrix、Mattermost、Google Chat、Bark、ServerChan、PushPlus、Opsgenie）會變成通道，其認證資訊存為密鑰；每週、每月、cron 和一次性維護時段；狀態頁；以及帳號和密碼（在新安裝中，第一個帳號會成為管理員）。Unagikuma 無法執行的監控項目（遊戲伺服器、upside-down 模式、…）會列出來，並附建議的替代方式。

**來自 Nagios**（以及 Icinga 1、Naemon）。將它指向 `nagios.cfg`，這樣它指名的檔案（`cfg_file=`、`cfg_dir=`、`resource_file=`）就會以 Nagios 讀取的方式讀取：

```sh
unagikuma import nagios --dry-run /etc/nagios4/nagios.cfg
unagikuma import nagios /etc/nagios4/nagios.cfg
```

資料夾或單一 `.cfg` 檔案也可以。範本會被解析；主機會變成 ping 檢查，其服務依賴這些檢查（`parent=`）；如果檔案中有服務，但沒有定義這些服務的主機（有些安裝在部署時才產生主機定義），就會為每個這樣的主機以主機名稱編造一個 ping 檢查，報告也會標示它是編造的，這樣服務仍能匯入；`check_http`、`check_tcp`、`check_ssh`、`check_dns`、`check_dig`、`check_ntp`、`check_snmp`（uptime）、`check_mysql`、`check_pgsql` 和類似的外掛會變成內建檢查；其他外掛會變成指令碼檢查，一開始是暫停狀態，直到你把外掛複製到檢查指令碼目錄。`resource.cfg` 中的 `$USERn$` 值會變成密鑰，只接受被動結果的服務會變成 push 監控項目，有電子郵件地址的聯絡人會變成電子郵件通道（透過這台機器的 sendmail 命令寄送，就像 Nagios 寄送時一樣；如果機器上沒有 sendmail，就寄到 localhost 的 SMTP 連接埠，報告會指出這一點），聯絡人群組會變成群組通道，時間段會變成 `PERIOD` 記錄。

在 Web UI（**設定與匯入 › 匯入**，Nagios）可以分批加入物件檔案、拖放到頁面，並在預覽前移除任何一個；變更選擇會作廢預覽。檔案會一起讀取，所以範本、命令與群組可以放在不同檔案，每條診斷都會指名檔案與行號。同一個檔案加入兩次只算一次。兩個檔案定義相同的主機、服務、命令、群組、聯絡人、時間段或範本時會被拒絕，並指名兩個位置；`use` 指名不在檔案中的範本時，預覽會顯示警告；選擇沒有產生任何記錄時不能套用。伺服器不會跟隨上傳內容中的 `cfg_file=`/`cfg_dir=`：請把設定需要的每個檔案都包含進來。

**來自 Checkmate**（bluewave-labs/Checkmate：**設定 › 匯出監控項目**，即 `monitors.json` 檔案）**或 Gatus**（它的 YAML 設定檔）：

```sh
unagikuma import checkmate --dry-run monitors.json
unagikuma import gatus --dry-run config.yaml
```

HTTP 檢查會匯入：名稱、群組、位址（可以有查詢字串）、方法、間隔、暫停狀態和預期的狀態碼，還有 TLS 與重新導向設定、標頭、請求主體，以及 Checkmate 的 bearer 權杖，這些會存為密鑰。Checkmate 的 port 監控項目會變成 TCP 檢查，ping 監控項目會變成 ping 檢查；它的狀態視窗會變成 `attempts=`（報告會說明如何對應），而繼承了 Checkmate proxy 設定的監控項目，匯入時不會帶 proxy，報告也會說明。對於 Gatus，`icmp://` 端點會變成 ping 檢查，`tcp://` 端點會變成 TCP 檢查，有 `dns` 區塊的端點會變成 DNS 檢查；`[STATUS]` 條件會合併成預期的狀態碼，`[BODY]` 和 `[BODY].path` 條件會變成 keyword 和 JSON 路徑檢查，整天數的憑證到期條件會變成 `cert-days=`。無法帶過來的內容——反轉的檢查、仍是環境預留位置的位址、位址中的認證資訊、其他檢查類型——會列在報告中並說明原因，而且只有該監控項目會被略過：其餘仍會匯入，報告也會指出任何未帶過來的內容（告警、回應時間條件、沒有對應項目的設定）。如果某個名稱在這裡已經用於不同的檢查，該監控項目會被略過；請重新命名來源監控項目。不會建立帳號或通知通道。檔案大小上限為 1 MiB。

**報告。**它們都會印出摘要（已匯入／需要查看／未匯入）、已匯入內容的表格，以及每個需要查看或未匯入項目的原因和處理方式。同一份報告會以文字和 Markdown 儲存在 `<data>/import-reports/`。新記錄會放在 `monitors.conf` 結尾的一個區塊中，並依來源分節，節標題會標示來源；`title=` 保留原始名稱。網頁 UI 在 **設定與匯入 › 匯入** 下做同樣的事。選項：`--area SECTION` 將監控項目放在某個節中，`--role` 設定匯入帳號的角色，`--report DIR` 將報告儲存在其他地方。結束狀態：0 完成（或沒有新內容），1 失敗（沒有任何變更），2 用法錯誤。

透過 API，用檔案作為主體向 `POST /api/v1/import/{kuma|nagios|checkmate|gatus|unagikuma}` 發送請求，會回覆預覽且不改變任何內容；將相同主體傳送到 `…?apply=1` 即可匯入。`area=` 和 `role=` 的作用與上述選項相同。

## 忘記密碼了嗎？

在 Unagikuma 執行的機器上（它可以繼續執行）：

```sh
unagikuma reset-password --data /path/to/data admin
```

輸入新密碼兩次（不會顯示），或使用 `--generate` 取得一個隨機密碼，只印出一次。所有以該使用者身分登入的人都會被登出。API 權杖仍可使用；加上 `--revoke-tokens` 也會撤銷該使用者的權杖。如果使用者名稱錯誤，命令會列出現有的使用者。

## 命令列

```text
unagikuma [server] [flags]       run the monitor and its web UI (default)
unagikuma node list|revoke       list the machines of a cluster, or disconnect one
unagikuma check [file]           validate a monitors.conf file
unagikuma apply FILE             check a monitors.conf, show what it changes and apply it on a running server
unagikuma serial [bump] [file]   print or increase the revision
unagikuma probe <target> [k=v]   run one check now, e.g. "udp 10.0.0.1:ntp"
unagikuma keywords [dialect]     list the UDP keywords
unagikuma backup [--passphrase-file F] [--history]
                                write a backup archive
unagikuma restore ARCHIVE        restore a backup
unagikuma reset-password [user]  set a new password (--generate makes one)
unagikuma audit verify|export   check the audit log for tampering, or export it
unagikuma report incident ID     write an incident's report (Markdown, HTML or JSON)
unagikuma version
```

### 將 monitors.conf 放在 Git 中

`unagikuma apply` 是一個可用於 pipeline 的命令：它將檔案傳送到正在執行的伺服器，伺服器會檢查它（就像在網頁 UI 中儲存時一樣），顯示它改變了什麼，在檔案的修訂版號不高於正在執行的修訂版號時自行提高修訂版號，然後套用它。Git 中的 `$FILE revision=` 行可以保持原樣。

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

- **再次執行，什麼都不會發生。**沒有改變設定中任何內容的檔案不會被套用，也不會產生新的修訂版號（`--force` 會強制套用）。註解和排版不算變更。
- **被拒絕的檔案不會改變任何內容。**錯誤會連同其行號印出（`monitors.conf:3:9: error: …`），結束狀態為 1，伺服器繼續執行最後一個良好的版本。`--strict` 將警告視為錯誤。
- **結束狀態：**0 已套用、沒有需要變更的內容，或 `--dry-run` 發現檔案良好；1 檔案被拒絕或無法連上伺服器；2 用法錯誤。
- **權杖。**在 `UNAGIKUMA_TOKEN` 中傳入，或使用 `--token-file FILE`，不要放在命令列上，因為機器上的其他使用者可以讀到它。含有 EXEC 檢查或 `${secret:…}` 的檔案需要管理員的權杖。權杖只會傳送到你給的位址：重新導向會被拒絕，純 `http://` 會印出警告。對於使用私有 CA 的 https 伺服器，請使用 `--cacert FILE`。
- **在叢集上，套用到主節點**；成員會拒絕設定變更。
- **檔案取代的內容。**整個設定：在網頁 UI 中變更但不在 Git 中的記錄，會在下一次套用時消失。它不會遺失：每次套用都是一個修訂版，附有備註 `apply FILE`（或 `--message TEXT`，例如 commit），而 **設定與匯入** 可以顯示差異並回復到之前的修訂版。

例如在 GitHub Actions 中，當推送到 `main` 時：

```yaml
- name: apply monitors.conf
  env:
    UNAGIKUMA_SERVER: ${{ vars.UNAGIKUMA_SERVER }}
    UNAGIKUMA_TOKEN: ${{ secrets.UNAGIKUMA_TOKEN }}
  run: |
    unagikuma apply --dry-run monitors.conf
    unagikuma apply --message "${{ github.sha }}" monitors.conf
```

帳號、API 權杖、密鑰的值和聯絡人目錄不在 `monitors.conf` 中，也不會被 `apply` 觸及。

`unagikuma probe` 在檢查為 up 時以 0 結束，down 時以 1 結束，警告時以 2 結束（憑證在其警告天數內、遺失率超過門檻）。它使用預設門檻，而不是伺服器的 `$SET` 行；如需其他門檻，傳入 `cert-days=` 或 `cert-critical-days=`。

主要伺服器旗標：`--data DIR`（或 `UNAGIKUMA_DATA`）、`--listen ADDR`（或 `UNAGIKUMA_LISTEN`；沒有它時，連接埠會自行尋找，見下文）、`--tls-cert`/`--tls-key`（鎖定你自己的憑證）、`--http`（鎖定明文 HTTP；新安裝否則預設自簽 HTTPS）、`--base-url` 用於通知中的連結、`--heartbeat-url` 用於外部 dead man's switch（例如 healthchecks.io）、`--trusted-proxy CIDR,...` 用於在反向 proxy 後執行時、`--audit-retention 730d` 用於稽核日誌至少保留多久。該連接埠同時回應純 HTTP 和 TLS；使用 `--tls-cert` 時，UI 使用你的憑證，純請求會重新導向到 https；使用 `--http` 時，無論設定如何，UI 都保持明文 HTTP。

在以路徑前綴提供應用程式的反向 proxy 後面（例如 `https://ops.example.com/uk/` → `http://127.0.0.1:8077/`），請讓 proxy 去除前綴，並在每個請求中傳送 `X-Forwarded-Prefix: /uk`，並在 `--trusted-proxy` 中列出該 proxy。主控台、公開狀態頁和 session cookie 然後就會留在前綴內；沒有該標頭時，相同的 proxy 設定會提供一個主控台，其資產和 API 呼叫會逃逸到根目錄。通知和狀態頁 feed 中的連結來自 `--base-url`，所以也要在那裡包含前綴。在終止 TLS 的 proxy 後面，當 proxy 傳送 `X-Forwarded-Proto: https` 時，session cookie 為 `Secure`：Caddy 和 Traefik 預設會這樣做，nginx 需要 `proxy_set_header X-Forwarded-Proto $scheme;`。Unagikuma 中不需要設定任何內容。

**一台機器上的多個安裝。**每個安裝都有自己的資料目錄：在另一個目錄中啟動程式（或給它另一個 `--data`），它就是一個獨立的安裝，有自己的監控項目、帳號和告警。沒有 `--listen` 時，它使用連接埠 8077，或在該連接埠被占用時使用直到 8099 的第一個可用連接埠，將它記在 `<data>/listen.port` 中，並在之後的啟動中保留它；位址會在啟動時印出。在已在執行的資料目錄上啟動第二個伺服器會被拒絕。使用 `--listen` 時，連接埠就是給定的那一個。

session cookie 和瀏覽器儲存的語言、樣式和檢視，都以安裝編號為範圍，所以同一主機上的兩個主控台（不同連接埠）不會共用登入。升級到 3.0.1 後，你可能需要再登入一次。在 Linux 上，使用 `unagikuma@.service` 範本（見[作為服務](#以服務執行linuxsystemd)）；在 Windows 上，使用 `service install --name` 並給定不同的 `--data`。

通知中顯示的名稱，當你沒有傳入 `--instance` 且沒有在設定下設定名稱時，是主機名稱加上資料目錄的最後一個組成部分（例如 `--data /var/lib/unagikuma/shop` 為 `box-shop`）。如果該組成部分是 `data` 或 `unagikuma` 之類的通用名稱，則改用監聽連接埠（當它不是 8077 時）（`box-8078`）；在連接埠 8077 上的單一安裝保留主機名稱本身，就像以前一樣。`monitors.conf` 中的叢集節點名稱（`$FILE master=` / SOA 名稱，預設為 `unagikuma`）不會自動變更：如果要將它們加入叢集，或想讓告警明確指出節點，請給每個安裝自己的節點名稱。

連接埠也可以在 **設定 › 系統 › 連接埠** 下變更：新的連接埠會檢查是否可用，並在下次啟動時生效（在程式會自行回來的地方，會提供 **立即重新啟動** 按鈕：在 Linux 和 macOS 上總是如此，在 Windows 上作為服務時如此）。如果到那時新連接埠被占用，程式會留在之前的連接埠上，頁面也會這樣說明，所以主控台永遠不會變得無法連上。用 `--listen` 給定的連接埠，在程式啟動的地方變更，叢集主節點的連接埠也是如此，因為其節點保留著它的位址。

### 升級

用新版本的檔案升級每台機器。新版本帶來自己的資料佈局，並在第一次啟動時升級資料目錄，之前會將舊資料庫的副本保留為它旁邊的 `core.db.bak-<schema>`。**依這個順序升級叢集的機器：先待命節點和其他成員，最後主節點。**仍執行舊版本的待命節點無法開啟較新主節點傳送給它的狀態，所以接管會失敗。

在每台機器上（範例中的資料目錄是 `/var/lib/unagikuma`）：

1. 在它執行時備份：`unagikuma backup --data /var/lib/unagikuma --passphrase-file pass.txt`
2. 查看叢集的機器，在主節點上：`unagikuma node list --data /var/lib/unagikuma`
3. 停止它：`systemctl stop unagikuma`
4. 將新檔案放到位置：`install -m 0755 unagikuma /usr/local/bin/unagikuma`
5. 啟動它：`systemctl start unagikuma`
6. 檢查版本：`unagikuma --version`。在叢集中，**執行模式**會顯示機器再次上線，然後你再繼續下一台。

單一機器是步驟 1 和 3 到 6。

## 資料與備份

資料目錄包含 `monitors.conf`、`core.db`（使用者、事件、通知日誌、設定歷史、加密的密鑰）、`history.db`（檢查結果和正常運行時間）和 `unagikuma.key`，即加密密鑰的金鑰。3.0.1 之前版本建立的資料目錄無法開啟；請從新的目錄開始。`cluster-ca.*` 和 `cluster.*` 是叢集其他機器所釘選的憑證授權中心；將它們與金鑰一起保留，這樣它們就會繼續信任還原的主節點。

在 **設定與匯入 › 匯入與匯出** 下，選擇 **Unagikuma** 來源時（匯出和還原屬於該來源；其他來源只匯入），有兩種匯出方式：

- **僅設定**下載 `monitors.conf`：監控項目、通道、時間段和狀態頁。沒有帳號、沒有密鑰值、沒有歷史。另一個 Unagikuma 可以匯入它（見上文）。
- **全部**下載一個封存檔，以至少 8 個字元的密碼短語加密：帳號、密鑰及其金鑰、叢集 CA、設定和檢查歷史。從同一頁面或用 `unagikuma restore` 還原它。

要從頁面還原，開啟 **設定與匯入 › 匯入與匯出**，選擇 **Unagikuma** 來源，然後在*從備份還原*下選擇封存檔（如果它已加密，給出密碼短語）並確認。正在執行的程式無法交換自己的資料庫，所以封存檔只會被檢查並保留：損壞的檔案、錯誤的密碼短語或沒有資料庫的封存檔會被拒絕，不會留下任何東西。停止程式並再次啟動它，備份就會被放到位置；它取代的檔案（資料庫、`monitors.conf`、金鑰）會移到資料目錄中的 `restore-before-<date>` 資料夾，每個人都用備份的帳號再次登入。頁面會顯示正在等待的還原，並可以取消它。如果放到位置失敗，一切都會回復原狀，暫存的還原會被放到 `restore-failed-<date>` 資料夾中。不含檢查歷史的備份，只有在目前的 `history.db` 屬於被還原的資料庫時才會保留它（本伺服器較舊的備份，含本伺服器有過的每個監控）；否則歷史也會移到 `restore-before-<date>`，以免舊的檢查結果顯示在其他監控下。設定檔可以放在與資料目錄不同的磁碟上：那時它會被複製而不是移動。

同一個封存檔來自命令列，在伺服器執行時：

```sh
unagikuma backup --history                         # databases and monitors.conf
unagikuma backup --passphrase-file pass.txt        # encrypted, also the key and the cluster CA
unagikuma restore --passphrase-file pass.txt unagikuma-20261101-0300.ukbackup
```

使用密碼短語時，封存檔會加密（argon2id、AES-256-GCM），還原的主節點會保留其密鑰和叢集。沒有密碼短語時，請另外保留 `unagikuma.key`（或 `UNAGIKUMA_SECRET_KEY`）。還原到已停止的安裝中；`--force` 會取代現有的安裝。

### 慢速磁碟上的許多監控項目

監控項目狀態的每次變更都會立即寫入 `core.db`，所以當機不會遺失任何東西。在慢速磁碟（網路共用、SD 卡）上有許多監控項目的安裝中，這些小寫入和其他站點記錄的合併共用一個寫入鎖，檢查迴圈會等待它。設定 `storage.state-snapshot`（例如 `1m`），以該間隔寫入狀態，而不是在每次變更時寫入：事件和排隊中的通知仍會立即寫入，當機後狀態最多是那麼舊。小硬體設定檔已經這樣做（5 分鐘）。

### 回到較早的版本

不支援回到較早版本：較新版本已升級的資料目錄會被較舊版本拒絕（`core.db was written by a newer unagikuma`）。在緊急情況下使這成為可能的是升級保留的副本。升級後寫入的一切——事件、確認、通知日誌、帳號和權杖變更——都會遺失；`monitors.conf` 不會被觸及。

1. 停止它：`systemctl stop unagikuma`
2. 前往資料目錄並將新檔案放到一旁：`cd /var/lib/unagikuma && mv core.db core.db.new && rm -f core.db-wal core.db-shm`
3. 查看升級保留了哪些副本：`ls core.db.bak-* history.db.bak-*`（數字是升級前的 schema 版本）
4. 將副本放回去：`cp core.db.bak-1001 core.db`（如果有 `history.db.bak-<n>`，對 `history.db` 做同樣的事）
5. 將較早版本的檔案放到位置：`install -m 0755 unagikuma-3.1.5 /usr/local/bin/unagikuma`
6. 啟動它：`systemctl start unagikuma`

在叢集中，以同樣方式在每台機器上回到較早版本，先主節點，後成員，這樣主節點永遠不會比它傳送狀態給的成員還新。

## API

UI 做的所有事都透過 `/api/v1` 下的 REST API。在 **進階 › API 權杖** 下建立權杖，並以 `Authorization: Bearer uk_…` 傳送它；權杖的範圍為 read、ack、write 或 admin。

- **同時編輯。**API 回傳的每個監控項目、通道、政策、節點和維護時段都帶有 `etag`。變更或刪除記錄時，將它作為 `If-Match` 傳回：如果有人在此期間變更了該記錄，請求會以 `412` 和代碼 `record_changed` 失敗，不會有任何內容被覆寫。對其他記錄的變更永遠不會衝突。沒有 `If-Match` 時，最後一次寫入獲勝。
- **安全重試。**帶有 `Idempotency-Key` 標頭（任何唯一字串，最多 255 個字元）的 `POST` 只會套用一次；在 `api.idempotency-ttl`（24 小時）內重複它，會回傳第一個答案，並帶有 `Idempotent-Replayed: true`。失敗的請求不會被記住，所以可以用相同的金鑰重試。
- **分頁。**`GET /api/v1/monitors?limit=100` 以 id 順序回傳監控項目，並帶有 `next_cursor`；將它作為 `cursor=` 傳入以取得下一頁，直到它為 `null`。沒有 `limit` 時，整個清單會依顯示排序回傳。
- **穩定的 id。**每個監控項目都有一個在重新命名後仍保留的 `id`；`/api/v1/monitors/id:42` 在接受名稱的任何地方定址它。
- **答案。**每個清單都以 `{"items": [...]}` 形式出現，永遠不是 null。每個 `DELETE` 都以 `204` 回答，沒有主體。時間是帶毫秒的 RFC 3339，持續時間以毫秒為單位（`…_ms`）。位址區段是 snake_case，例如 `/api/v1/alert_channels`。
- **錯誤。**失敗的請求以 `{"code": "…", "message": "…"}` 回答，有時帶有更多欄位，例如 `etag`。代碼是穩定的，所以測試它而不是訊息；例如 `record_changed`（412）、`conflict`（409）、`forbidden`（403）或 `method_not_allowed`（405，帶有 `Allow` 標頭）。
- **規格。**`GET /api/v1/openapi.json` 提供每個位址和答案的 OpenAPI 3.1 說明，無論你是否已登入。
- 檔案格式本身在 [monitors.conf 語法](spec/monitors-conf.md) 中說明。

## 疑難排解

- **一切同時變紅。**查看總覽上的*斷點在哪裡*：如果這台主機的閘道或上行鏈路失敗，問題在這一側，目標的告警會被保留到它恢復為止。網際網路目標下的網際網路閘道（`localnet.exit-target`、8.8.8.8）只在網際網路目標失敗時才 ping 一次，以區分損壞的站點和損壞的出口；當它們全部回應時，它顯示為未檢查。它只是顯示；這台主機還是目標該負責，是用參考點（`localnet.references`）決定的。在 **設定 › 一般** 下變更它的位址（空白會關閉它）。
- **監控項目 down 了，但沒有人被告知。**開啟它並閱讀抽屜中的*通知*；事件日誌顯示每次傳送及其錯誤，**告警與通知 › 通道 › 測試**會傳送測試訊息。
- **Ping 檢查說 "checked over TCP" 或 "privilege"。**這台主機不允許 Unagikuma ping。允許非特權 ping（`sudo sysctl -w net.ipv4.ping_group_range="0 2147483647"`）或給二進位檔 `CAP_NET_RAW`；見快速開始。
- **指令碼檢查保持暫停。**啟用它會列出缺少指令碼的節點；**設定 › 檢查指令碼**顯示每個節點的副本。
- **"Monitoring data cannot be written"。**資料目錄拒絕寫入（磁碟已滿、唯讀檔案系統）超過 `storage.write-alert`（1 分鐘）。結果和事件保留在記憶體中，並在空間恢復後寫入；同時 UI 中的紅色橫幅和 `/healthz`（`"status": "degraded"`）會這樣說明。釋放磁碟空間；事件會自行解決。
- **對 monitors.conf 的編輯被忽略。**提高修訂版號；有錯誤的檔案永遠不會被套用，UI 會顯示錯誤及其行號。
- **待命節點沒有副本。****執行模式**顯示它上次取得主節點狀態的時間和上次錯誤；它在 `cluster.standby-retry` 後和每次設定變更時重試。

