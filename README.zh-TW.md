# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**一個檔案的自架監控。** 先在一台機器上執行。之後加入更多機器，就成了叢集。同一個程式，不用遷移。

名字來自 u(ptime) + nagi(os) + kuma（Uptime Kuma）。它適合自己維運網站和伺服器的人：出問題馬上知道，又不會被通知洗版。

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [Français](README.fr.md) · [العربية](README.ar.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [اردو](README.ur.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · **繁體中文**

**▶ [線上示範（唯讀，範例資料）](https://route66traffic66-star.github.io/Unagikuma/) / [githubflyideas](https://githubflyideas.github.io/Unagikuma/)**

![執行 Unagikuma、開啟瀏覽器、查看監控清單](docs/images/tour-v3939.gif)

![五個站點叢集的監控清單：洛杉磯、慕尼黑、東京、巴黎、新加坡各自看到的結果](docs/images/screen-monitors.png)

![總覽：先看問題，再看全部監控和需要處理的事](docs/images/screen-overview.png)

## 為什麼選 Unagikuma

- **下載、執行、開啟瀏覽器。** 不用安裝程式，也不用註冊雲端服務帳號。
- **只有一個檔案，不用裝別的。** 支援 Linux、macOS、Windows 和 FreeBSD。不需要 Node.js 或 Docker，也不用另外裝資料庫伺服器（儲存是內嵌的）；在 Windows 上用 `unagikuma service install` 就能裝成系統服務。
- **多個地點，一個畫面。** 加入其他機器就成了叢集：共用一份設定，每個站點各自檢查，也能看到其他站點的結果。
- **改錯了能退回。** 每次設定修改都是一個版本，可以和目前版本比對差異，也可以退回任何舊版本；退回本身也是一個新版本。
- **每次修改都有記錄。** 稽核日誌記下誰改了什麼、改之前和改之後的內容，雜湊鏈能發現記錄被竄改。查看稽核日誌需要註冊。
- **35 種監控類型。** HTTP、TCP、UDP、Ping、DNS、NTP、SNMP、Syslog、Push、腳本檢查、Docker、gRPC、Redis、PostgreSQL、MySQL、網域到期，還有 SMTP、WebSocket、MQTT、AMQP、MongoDB、SSH、Kafka、MSSQL、Oracle、SIP、RADIUS 等服務檢查。也可以盯一個系統服務、手動設一個狀態，或把幾個監控項目組合起來。
- **看得見協商出的 TLS。** 每個 HTTPS 或 TLS 檢查都會顯示協商的版本、密碼套件、金鑰交換和憑證簽名，標出弱項，協商上後量子金鑰交換時也會註明。無需任何設定。
- **能登入、能取數，不只是測連接埠。** PostgreSQL、MySQL、SQL Server、Oracle、MongoDB、Redis、RabbitMQ、Kafka 都能用唯讀帳號登入，取回一個數值來判斷：SQL 查詢結果、佇列積壓訊息數、沒有 leader 的分區數、符合條件的文件數等。RabbitMQ、Kafka、MQTT 還能實際送出一則訊息並確認收回，也能監聽 MQTT 主題，判斷裝置回報的內容。
- **也盯數字。** SNMP 的交換器連接埠流量和溫度（支援 v3）、JSON 回覆裡的任意數值、常見應用的指標（nginx、Apache、Redis、Prometheus、etcd、Caddy、RabbitMQ、Grafana、Traefik、MinIO 等），或自動發現的任意 Prometheus /metrics 頁面）、Redis INFO 欄位、SQL 查詢回傳的數字，都可以設限值、雙欄位條件和與昨天同時刻相比的突變通知。
- **不只是活著或掛了，還有斷言。** HTTP、原始 TCP/UDP 與 SNMP 回覆可加最多六條內容斷言（本文、JSON 路徑、hex、pattern），以 all-or-any 連結，在編輯器中以列建立；數值限制也接受範圍與等號。
- **不用反向代理的 HTTPS。** 設定 › HTTPS 在同一連接埠用 TLS 提供主控台：自簽憑證（一年，自動續期）或上傳自己的 PEM，免費；註冊後可用 Let's Encrypt 自動憑證。明文 HTTP 可跳轉到 HTTPS。 新安裝預設使用自簽憑證（可在該頁下載並在你的裝置上信任）；已有安裝保持原設定，`--http` 可鎖定明文 HTTP。
- **127 種通知方式。** 電子郵件、簡訊和語音電話；飛書、釘釘、企業微信、Telegram、Slack、Discord、Teams、LINE、Mattermost、Google Chat；PagerDuty、Jira Service Management、Datadog；ntfy、Gotify、Bark、Pushover、ServerChan、PushPlus、Apprise；以及任意 Webhook。每個通道都可以有自己的訊息範本。
- **狀態頁**，讓你的使用者隨時了解服務狀態。
- **輕鬆遷移。** 可以把 Uptime Kuma、Nagios、Checkmate、Gatus 或另一台 Unagikuma 裡的監控搬過來，網頁上或命令列都行。
- **備份簡單。** 可以只下載設定，也可以把全部內容下載成一個加密壓縮檔，在同一頁還原。
- **免費，由贊助支持。** 未註冊也能監控和通知：5 個管理員帳號、單機 500 個監控項目（叢集共用 500 個、每個站點自己的另各 50 個）、叢集 3 個節點（含主控），以及自己的名稱、logo 和狀態頁頁尾。向作者索取註冊碼，即可解鎖更多監控項目、帳號和節點、帳號角色、稽核日誌、ACME 自動憑證，並保留十六套配色主題和額外樣式。授權只會放寬它寫明的限額，不會更少。
- **主題和樣式。** 十九套配色主題，各有淺色和深色：Classic Indigo、Engineering Blue、Forest Green 免費（預設 Matcha 配色和鄉村也免費）；其餘十六套和另外三種樣式只能在這個瀏覽器分頁試用（不儲存），註冊後保留。管理員選安裝預設，每個帳號可用自己的。狀態顏色含義不變。
- **說你的語言。** 介面支援 16 種語言。

## 快速上手

**1.** 從 [Releases](https://github.com/route66traffic66-star/Unagikuma/releases/latest) / [githubflyideas](https://github.com/githubflyideas/Unagikuma/releases/latest) 下載適合你系統的檔案並解壓縮。

**2.** 執行：

```sh
./unagikuma
```

Windows 上執行 `unagikuma.exe`。macOS 上執行檔還沒有公證，用瀏覽器下載的壓縮檔第一次啟動會被擋：先執行一次 `xattr -d com.apple.quarantine ./unagikuma`；或先嘗試啟動一次，再到「系統設定 › 隱私權與安全性」按「強制打開」（macOS 14 以前也可以在 Finder 裡按右鍵選「打開」）。用 `curl` 或 `wget` 下載的壓縮檔沒有這個標記，可以直接啟動。

**3.** 在瀏覽器開啟 https://localhost:8077，建立管理員帳號。 瀏覽器會對自簽憑證警告一次，這是正常現象。

**4.** 點 **新增監控項目**，填入網址，就完成了。

> 從另一台電腦開啟？連到 `https://<伺服器位址>:8077`，並輸入資料目錄裡 `setup-token` 檔案中的 **初始化權杖**。日誌會寫明這個檔案在哪。

**Docker**（需自行建置，目前不發布映像檔）：

```sh
docker build -t unagikuma .
docker run -d --name unagikuma --restart unless-stopped -p 8077:8077 -v unagikuma-data:/data unagikuma
```

也可以用附帶的 `compose.yaml` 執行 `docker compose up -d --build`，建置的是同一個本機映像檔。接著開啟 https://localhost:8077（預設 HTTPS，瀏覽器會對自簽憑證警告一次）。從另一台電腦連線時，初始化權杖在 `docker logs unagikuma` 的輸出裡。

升級：更新原始碼、重新建置（`docker build -t unagikuma .` 或 `docker compose up -d --build`），再重建容器；資料保留在磁碟區裡。不用磁碟區而用目錄掛載？先執行 `chown -R 10001:10001 <目錄>`——映像檔以這個使用者執行。

## 下載驗證

每個版本都在壓縮檔旁邊發布 `SHA256SUMS`，校驗和檔案本身用 [cosign](https://docs.sigstore.dev) 無金鑰簽章（簽章者身分是 GitHub 上的發布工作流程——沒有可遺失的私鑰）。驗證下載的方法：

```sh
# 1. SHA256SUMS 上的簽章是真的：
cosign verify-blob SHA256SUMS \
  --signature SHA256SUMS.sig \
  --certificate SHA256SUMS.pem \
  --certificate-identity-regexp '^https://github\.com/(route66traffic66-star|githubflyideas)/Unagikuma/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

# 2. 你下載的壓縮檔與已簽章的校驗和一致：
sha256sum -c SHA256SUMS
```

版本還附帶軟體物料清單（`unagikuma-<version>-sbom.cdx.json`，CycloneDX 1.6），列出建置執行檔所用的 Go 模組；它的校驗和也在已簽章的 `SHA256SUMS` 裡。

## 單機、雙機、叢集

- **單機：** 執行檔案，加一個監控項目，完成。不用另外裝資料庫伺服器，也不用裝代理程式。
- **雙機：** 在 **執行模式** 裡貼上加入碼即可。兩台各自檢查、各自通知，任何一台當機，通知都不會斷。
- **叢集：** 在授權的節點限額內加站點（免費 3 個節點，含主控）。每則通知都附上各站點看到的結果，一眼分清「全網都掛了」還是「只是這裡連不上」。
- **帳號：** 登入帳號屬於各自的機器，不會在機器之間複製。備援節點接管之前，先在它上面建好需要的帳號（**設定 › 使用者**）。

![一個故障監控項目，以及每個站點看到的結果](docs/images/screen-site-view.png)

## 不洗版

- **自己的網路斷了？** 只發一則關於網路的訊息，而不是每個監控項目一則。
- **主機當機？** 它上面的服務不會一個個分別通知。
- **限速加彙總。** 預設每個通道每分鐘最多發 20 則，每個人每分鐘最多收到 20 則通知；被延後的會合成一則彙總，逐條列出。系統自身的訊息總是直接發出。

## 從其他工具遷移

在網頁上開啟 **設定 › 匯入和匯出**，選 Uptime Kuma、Nagios、Checkmate、Gatus 或 Unagikuma，上傳檔案，看一眼預覽，確認加入即可。

![在網頁上從 Uptime Kuma、Nagios、Checkmate 或 Gatus 匯入](docs/images/import.png)

匯入的監控項目以暫停狀態開始:在你恢復之前,不會檢查也不會告警。

也可以用命令列：先加 `--dry-run` 預覽（不做任何改動），確認沒問題後去掉它再執行一次。

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate 和 Gatus 遷移的是 HTTP、連接埠、Ping 和 DNS 檢查，連同它們的設定。無法原樣遷移的項目會列出並寫明原因，只有那一項被留下，其餘照常匯入，報告會寫明沒帶過來的內容。

## 忘記密碼？

在執行 Unagikuma 的機器上執行：

```sh
./unagikuma reset-password admin
```

輸入兩次新密碼（不會顯示）。加上 `--generate` 可以改為自動產生一個隨機密碼。

## 通知、通訊錄與監聽位址

- **通訊錄。** 電子郵件和簡訊只發給通訊錄裡在職的人。通道的 **測試** 按鈕預設也走同一份名單，所以真實通知沒人可收時，測試不會顯示成成功。
- **重試。** 通知通道失敗後會再試幾次再走備援（可用 `notify.channel-retries=0` 保持以前的不重試）。探測重試是另一套設定。
- **監聽。** 新安裝在監聽位址（常見為 `:8077`）上預設使用自簽 HTTPS；已有安裝保持原設定。`--http` 鎖定明文 HTTP，`--tls-cert` / `--tls-key` 鎖定你自己的憑證。同連接埠上的 Agent 流量本來就是釘選 TLS。

## 了解更多

- [使用者手冊（英文）](docs/manual.md) — 其他所有內容，一步一步講清楚
- [更新日誌](CHANGELOG.md)

## 授權

Unagikuma 原始碼可見授權 1.0（Unagikuma Source-Available License 1.0），詳見 [LICENSE](LICENSE)。在免費限額內（5 個管理員帳號；單機 500 個監控項目，叢集共用 500 個、每個站點自己的另各 50 個；叢集 3 個節點，含主控）可免費用於生產，但不得繞過這些限制，也不得作為服務提供給他人；超出需購買商業授權。不會轉為開源：沒有轉換日期。以託管、嵌入、OEM 或貼牌方式提供給他人，需要另行書面協議。v2.6.37 及以前的版本以 Apache License 2.0 發布，v2.7.0 至 v3.1.5 以 Business Source License 1.1 發布，仍適用各自發布時的授權。
