# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**ファイル1つのセルフホスト型監視。** まず1台のマシンで動かします。あとからマシンを追加すればクラスターになります。同じプログラムで、移行は不要です。

名前は u(ptime) + nagi(os) + kuma（Uptime Kuma）から来ています。自分のサイトやサーバーを運用していて、落ちたらすぐに知りたいけれど通知でうるさくなりたくない人のためのものです。

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [Français](README.fr.md) · [العربية](README.ar.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [اردو](README.ur.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md) · **日本語** · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

**▶ [オンラインデモ（読み取り専用・サンプルデータ）](https://route66traffic66-star.github.io/Unagikuma/) / [githubflyideas](https://githubflyideas.github.io/Unagikuma/)**

![Unagikuma を起動し、ブラウザを開き、監視リストを見る](docs/images/tour-v3939.gif)

![5 拠点クラスターの監視一覧：ロサンゼルス・ミュンヘン・東京・パリ・シンガポールそれぞれの見え方](docs/images/screen-monitors.png)

![概要：まず問題、次に全監視と対応が必要なもの](docs/images/screen-overview.png)

## Unagikuma が選ばれる理由

- **ダウンロードして、実行して、ブラウザーを開くだけ。** インストーラーも、クラウドサービスの登録も不要です。
- **ファイルは 1 つだけ。ほかに入れるものはありません。** Linux、macOS、Windows、FreeBSD で動きます。Node.js も Docker も不要で、別にデータベースサーバーを入れる必要もありません（保存は内蔵です）。Windows では `unagikuma service install` でサービスとして動かせます。
- **複数の拠点を 1 つの画面で。** マシンを追加するとクラスターになります。設定は共通で、各拠点が自分で確認し、ほかの拠点の結果も表示します。
- **変更しても戻せます。** 設定の変更はすべてバージョンとして残ります。現在との差分を見比べ、以前のバージョンに戻せます。戻す操作も新しいバージョンになります。
- **変更はすべて記録されます。** 監査ログには、誰が何をどう変えたか(変更前と変更後)が残り、ハッシュの連鎖で記録の改ざんを検出できます。閲覧には登録が必要です。
- **監視タイプは 35 種類。** HTTP、TCP、UDP、Ping、DNS、NTP、SNMP、Syslog、Push、スクリプトチェック、Docker、gRPC、Redis、PostgreSQL、MySQL、ドメイン有効期限、さらに SMTP、WebSocket、MQTT、AMQP、MongoDB、SSH、Kafka、MSSQL、Oracle、SIP、RADIUS のサービスチェック。システムサービスの監視、手動で決めるステータス、ほかの監視の組み合わせもできます。
- **リバースプロキシなしの HTTPS。** 設定 › HTTPS で同じポートから TLS でコンソールを配信：自己署名証明書（1年、自動更新）または自分の PEM アップロードは無料。登録後は Let's Encrypt の自動証明書も使えます。平文 HTTP から HTTPS へリダイレクトできます。 新規インストールは自己署名証明書で始まります（そのページでダウンロードして端末で信頼できます）。既存のインストールは設定を維持し、`--http` で平文 HTTP に固定できます。
- **通知の送り方は 127 通り。** メール、SMS、音声通話。Feishu、DingTalk、WeCom、Telegram、Slack、Discord、Teams、LINE、Mattermost、Google Chat。PagerDuty、Jira Service Management、Datadog。ntfy、Gotify、Bark、Pushover、ServerChan、PushPlus、Apprise。任意の Webhook も使えます。チャンネルごとにメッセージテンプレートを持てます。
- **交渉した TLS が見えます。** HTTPS や TLS のチェックごとに、合意したバージョン、暗号スイート、鍵交換、証明書の署名を表示し、弱い設定に印を付け、ポスト量子鍵交換が成立したときはそれも示します。設定は不要です。
- **ノックするだけでなく、サインインして確かめます。** データベース、ブローカー、ストア（PostgreSQL、MySQL、SQL Server、Oracle、MongoDB、Redis、RabbitMQ、Kafka）に読み取り専用アカウントでサインインし、数値を取得して判定します：SQL の結果、キューに溜まったメッセージ数、リーダーのないパーティション数、条件に合うドキュメント数など。RabbitMQ、Kafka、MQTT では戻ってくるはずのメッセージを実際に送ることもでき、MQTT ではデバイスのメッセージをトピックで見張れます。
- **ステータスページ**で、利用者にいつでも状況を伝えられます。
- **乗り換えもかんたん。** Uptime Kuma、Nagios、Checkmate、Gatus から、Web 画面でもコマンドラインでも監視を取り込めます。
- **数値も見張ります。** SNMP のスイッチポート流量や温度（v3 対応）、JSON 応答の中の任意の値、よく知られたアプリの数値（nginx、Apache、Redis、Prometheus、etcd、Caddy、RabbitMQ、Grafana、Traefik、MinIO など）、または自動検出する任意の Prometheus /metrics ページ）、Redis INFO のフィールド、SQL クエリが返す数値に、上限や急変のアラートを設定できます。
- **単なる死活ではなくアサーション。** HTTP、生の TCP/UDP、SNMP の応答に最大6つのコンテンツアサーション（本文、JSON パス、hex、パターン）を all-or-any で組み合わせ、エディタで行として作れます。値の制限には範囲と比較も使えます。
- **バックアップもかんたん。** 設定だけ、または全部を 1 つの暗号化アーカイブでダウンロードし、同じページから復元できます。
- **スポンサーシップの支援で無料。** 未登録でも監視と通知は動きます：管理者アカウント 5 件、単体で監視 500 件（クラスターでは共有 500 件と各サイト独自 50 件）、クラスターのノード 3 台（マスター含む）、自分の名前・ロゴ・ステータスページのフッターも使えます。作者に登録コードを依頼すると、監視・アカウント・ノードの上限拡大、アカウントのロール、監査ログ、ACME 自動証明書、16 種のカラーテーマと追加スタイルの保持が有効になります。ライセンスは、記載された上限を引き上げるもので、それより少なくなることはありません。
- **テーマとスタイル。** カラーテーマは19種、各ライトとダーク：Classic Indigo、Engineering Blue、Forest Green は無料（既定の Matcha パレットとカントリーも無料）。他の16種と他の3スタイルはこのブラウザタブでのみ試用でき（保存されません）、登録後に保持できます。管理者がインストールの既定を選び、各アカウントは自分のものを使えます。ステータスの色の意味は変わりません。
- **あなたの言語で。** 画面は 16 の言語に対応しています。

## クイックスタート

**1.** [Releases](https://github.com/route66traffic66-star/Unagikuma/releases/latest) / [githubflyideas](https://github.com/githubflyideas/Unagikuma/releases/latest) からお使いのシステム用のファイルをダウンロードして展開します。

**2.** 実行します:

```sh
./unagikuma
```

Windows では `unagikuma.exe` を実行します。

macOS ではバイナリがまだ公証されていないため、ブラウザーでダウンロードしたアーカイブは初回起動が止められます。`xattr -d com.apple.quarantine ./unagikuma` を 1 回実行するか、一度起動を試してから「システム設定 › プライバシーとセキュリティ」で「このまま開く」を押してください（macOS 14 以前は Finder で右クリックして「開く」でも可）。`curl` や `wget` で取得したアーカイブにはこの印が付かず、そのまま起動できます。

**3.** ブラウザーで https://localhost:8077 を開き、管理者アカウントを作成します。 ブラウザーが自己署名証明書について一度警告しますが、想定どおりです。

**4.** **監視を追加** をクリックし、Web サイトのアドレスを入力すれば完了です。

> 別のパソコンから開く場合は `https://<サーバーのアドレス>:8077` にアクセスし、データディレクトリの `setup-token` ファイルにある **セットアップトークン** を入力してください。ファイルの場所はログに出ます。

**Docker**（自分でビルドします。イメージは今のところ公開していません）：

```sh
docker build -t unagikuma .
docker run -d --name unagikuma --restart unless-stopped -p 8077:8077 -v unagikuma-data:/data unagikuma
```

同梱の `compose.yaml` で `docker compose up -d --build` を実行しても、同じローカルイメージがビルドされます。その後 https://localhost:8077 を開きます（既定で HTTPS。ブラウザーは自己署名証明書について一度警告します）。別のパソコンから開く場合、セットアップトークンは `docker logs unagikuma` に出ます。

アップグレード：ソースを更新して再ビルド（`docker build -t unagikuma .` または `docker compose up -d --build`）し、コンテナーを作り直します。データはボリュームに残ります。ボリュームではなくバインドマウントを使う場合は、先に `chown -R 10001:10001 <ディレクトリ>` を実行してください（イメージはこのユーザーで動きます）。

## ダウンロードの検証

各リリースではアーカイブの横に `SHA256SUMS` が公開され、チェックサムファイル自体は [cosign](https://docs.sigstore.dev) のキーレス署名で署名されています（署名者の身元は GitHub 上のリリースワークフローで、失くす秘密鍵はありません）。ダウンロードを検証するには：

```sh
# 1. SHA256SUMS の署名が本物であること：
cosign verify-blob SHA256SUMS \
  --signature SHA256SUMS.sig \
  --certificate SHA256SUMS.pem \
  --certificate-identity-regexp '^https://github\.com/(route66traffic66-star|githubflyideas)/Unagikuma/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

# 2. ダウンロードしたアーカイブが署名済みチェックサムと一致すること：
sha256sum -c SHA256SUMS
```

リリースにはソフトウェア部品表（`unagikuma-<version>-sbom.cdx.json`、CycloneDX 1.6）も含まれ、バイナリのビルドに使われた Go モジュールが列挙されています。そのチェックサムも署名済みの `SHA256SUMS` に含まれます。

## 1 台、2 台、クラスター

- **1 台：** ファイルを実行して監視を追加すれば完了。別にデータベースサーバーもエージェントも入れる必要はありません。
- **2 台：** **運用モード** で参加コードを貼り付けるだけ。それぞれが独立してチェックと通知を行うので、どちらかが止まっても通知は途切れません。
- **クラスター：** ライセンスのノード上限の中でサイトを追加できます（無料はマスター含め 3 台）。すべての通知に各サイトの結果が添えられ、「どこからもダウン」か「ここからだけダウン」かがわかります。
- **アカウント:** ログインアカウントは各マシンのもので、マシン間ではコピーされません。スタンバイが引き継ぐ前に、必要なアカウントをスタンバイ側で作成してください（**設定 › ユーザー**）。

![障害中の監視と、サイトごとの結果](docs/images/screen-site-view.png)

## アラートの洪水を防ぐ

- **自分のネットワークが落ちた？** 監視ごとではなく、ネットワークについて 1 通だけ送ります。
- **ホストが落ちた？** その上のサービスを 1 つずつ通知しません。
- **レート制限とまとめ通知。** 既定ではチャンネルごとに 1 分あたり最大 20 件、1 人あたり 1 分あたり最大 20 件のアラートまで送ります。保留された分は、保留されたアラートをすべて挙げた 1 通のまとめで届きます。システム自身についてのメッセージは常に送られます。

## 他のツールからの移行

Web 画面で **設定 › インポートとエクスポート** を開き、Uptime Kuma、Nagios、Checkmate、Gatus のいずれかを選んでファイルをアップロードし、プレビューを確認して追加します。

![Web 画面で Uptime Kuma、Nagios、Checkmate、Gatus から取り込む](docs/images/import.png)

インポートしたモニターは一時停止で始まります。再開するまでチェックもアラートも行いません。

コマンドラインでも可能です。まず `--dry-run` で確認し(何も変更されません)、問題なければ外して同じコマンドを実行します。

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate と Gatus からは、HTTP・ポート・Ping・DNS チェックが設定ごと移行します。そのまま移せない項目は理由とともに一覧に出て、その監視だけが外れます。残りは取り込まれ、移せなかった内容はレポートに名前が出ます。

## パスワードを忘れたら

Unagikuma が動いているマシンで実行します:

```sh
./unagikuma reset-password admin
```

新しいパスワードを 2 回入力します(画面には表示されません)。代わりにランダムなパスワードを作るには `--generate` を付けます。

## 通知・連絡先・待受

- メール/SMS は連絡先の在職者のみ。チャネルのテストも原則同じ名簿。
- 通知の失敗は数回再試行（`notify.channel-retries=0` で再試行なし）。プローブ再試行は別。
- 新規インストールの UI は待受（多くは `:8077`）で自己署名 HTTPS が既定。既存は設定を維持。`--http` で平文 HTTP、`--tls-cert`/`--tls-key` で自分の証明書に固定。エージェントは同一ポートでピン留め TLS。

## さらに詳しく

- [ユーザーマニュアル(英語)](docs/manual.md) — そのほかのすべてを順を追って説明
- [変更履歴](CHANGELOG.md)

## ライセンス

Unagikuma Source-Available License 1.0。詳しくは [LICENSE](LICENSE) をご覧ください。無料の上限内（管理者アカウント 5 件、単体で監視 500 件、クラスターでは共有 500 件と各サイト独自 50 件、クラスターのノード 3 台）であれば本番利用は無料ですが、上限の回避や他者へのサービス提供はできません。それを超える場合は商用ライセンスが必要です。 オープンソースに移行することはありません（切り替え日はありません）。ホスティング、マネージド、組み込み、OEM、ホワイトラベルとして他者に提供するには書面での契約が必要です。v2.6.37 までのリリースは Apache License 2.0、v2.7.0 から v3.1.5 は Business Source License 1.1 で公開されており、それぞれ公開時のライセンスが引き続き適用されます。
