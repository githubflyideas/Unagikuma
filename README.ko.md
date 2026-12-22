# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**파일 하나로 셀프 호스팅 모니터링.** 한 대에서 실행하세요. 나중에 컴퓨터를 더하면 클러스터가 됩니다. 같은 프로그램, 옮길 것은 없습니다.

이름은 u(ptime) + nagi(os) + kuma(Uptime Kuma)에서 왔습니다. 자기 웹사이트와 서버를 직접 운영하며, 문제가 생기면 바로 알되 알림 폭탄은 피하고 싶은 사람을 위한 것입니다.

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [Français](README.fr.md) · [العربية](README.ar.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [اردو](README.ur.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · **한국어** · [繁體中文](README.zh-TW.md)

**▶ [온라인 데모 (읽기 전용, 예시 데이터)](https://route66traffic66-star.github.io/Unagikuma/)**

![Unagikuma 실행, 브라우저 열기, 모니터 목록 보기](docs/images/tour-v3939.gif)

![5개 사이트 클러스터의 모니터 목록: 로스앤젤레스·뮌헨·도쿄·파리·싱가포르 각각의 결과](docs/images/screen-monitors.png)

![개요: 문제 먼저, 그다음 모든 모니터와 주의가 필요한 것](docs/images/screen-overview.png)

## Unagikuma를 써야 하는 이유

- **내려받아 실행하고 브라우저를 열면 됩니다.** 설치 프로그램도, 클라우드 서비스 계정도 필요 없습니다.
- **파일 하나, 따로 설치할 것 없음.** Linux, macOS, Windows, FreeBSD에서 동작합니다. Node.js나 Docker가 필요 없고, 별도 데이터베이스 서버도 필요 없으며(저장소는 내장), Windows에서는 `unagikuma service install`로 서비스로 실행할 수 있습니다.
- **여러 곳을 한 화면에서.** 컴퓨터를 추가하면 클러스터가 됩니다. 설정은 하나를 공유하고, 각 사이트가 직접 확인하며 다른 사이트의 결과도 보여 줍니다.
- **바꿔도 되돌릴 수 있습니다.** 설정을 바꿀 때마다 버전이 남습니다. 현재 버전과 비교하고 이전 버전으로 되돌릴 수 있으며, 되돌리기도 새 버전으로 기록됩니다.
- **모든 변경이 기록됩니다.** 감사 로그에는 누가 무엇을 어떻게 바꿨는지(변경 전과 후)가 남고, 해시 체인으로 기록 변조를 알 수 있습니다. 보려면 등록이 필요합니다.
- **모니터 종류 35가지.** HTTP, TCP, UDP, ping, DNS, NTP, SNMP, syslog, push, 스크립트 검사, Docker, gRPC, Redis, PostgreSQL, MySQL, 도메인 만료, 그리고 SMTP, WebSocket, MQTT, AMQP, MongoDB, SSH, Kafka, MSSQL, Oracle, SIP, RADIUS 서비스 검사. 시스템 서비스를 지켜보거나, 손으로 정한 상태를 유지하거나, 다른 모니터를 묶을 수도 있습니다.
- **리버스 프록시 없는 HTTPS.** 설정 › HTTPS에서 같은 포트로 TLS 콘솔을 제공합니다. 자체 서명 인증서(1년, 자동 갱신)와 PEM 업로드는 무료이며, 등록하면 Let's Encrypt 자동 인증서를 쓸 수 있습니다. 일반 HTTP를 HTTPS로 리다이렉트할 수 있습니다. 새 설치는 자체 서명 인증서로 시작합니다(그 페이지에서 내려받아 기기에서 신뢰할 수 있습니다). 기존 설치는 설정을 유지하며, `--http`로 평문 HTTP를 잠글 수 있습니다.
- **알림을 보내는 방법 132가지.** 이메일, SMS, 음성 통화; Feishu, DingTalk, WeCom, Telegram, Slack, Discord, Teams, LINE, Mattermost, Google Chat; PagerDuty, Opsgenie, Jira Service Management, Keep, Datadog; ntfy, Gotify, Bark, Pushover, Pushbullet, ServerChan, PushPlus, Apprise; 그리고 어떤 웹훅이든. 채널마다 메시지 템플릿을 따로 둘 수 있습니다.
- **협상된 TLS가 보입니다.** 모든 HTTPS 또는 TLS 검사는 합의된 버전, 암호 스위트, 키 교환, 인증서 서명을 보여주고, 약한 설정을 표시하며, 포스트 양자 키 교환이 성립하면 그것도 알립니다. 켤 설정은 없습니다.
- **상태 페이지**로 사용자에게 언제나 상황을 알려 줍니다.
- **옮겨 오기 쉽습니다.** Uptime Kuma, Nagios, Checkmate, Gatus의 모니터를 웹 화면이나 명령줄에서 가져올 수 있습니다.
- **숫자도 지켜봅니다.** SNMP의 스위치 포트 트래픽과 온도(v3 포함), JSON 응답 속 어떤 값이든, 잘 알려진 앱의 숫자(nginx, Apache, Redis, Prometheus, etcd, Caddy, RabbitMQ, Grafana, Traefik, MinIO 등), 또는 자동으로 발견하는 모든 Prometheus /metrics 페이지), Redis INFO 필드, SQL 쿼리가 돌려주는 숫자에 한계와 급변 알림을 걸 수 있습니다.
- **단순한 업/다운이 아닌 어설션.** HTTP, 원시 TCP/UDP, SNMP 응답에 최대 여섯 개의 콘텐츠 어설션(본문, JSON 경로, hex, 패턴)을 all-or-any로 결합하고 편집기에서 행으로 만듭니다. 값 제한에는 범위와 등호도 쓸 수 있습니다.
- **백업이 쉽습니다.** 설정만, 또는 전부 암호화된 아카이브 하나로 내려받아 같은 페이지에서 복원합니다.
- **무료, 스폰서십의 지원으로.** 등록 없이도 모니터링과 알림이 동작합니다: 관리자 계정 5개, 단일 설치 모니터 500개(클러스터는 공유 500개와 사이트별 자체 50개), 클러스터 노드 3개(마스터 포함), 자기 이름·로고·상태 페이지 푸터까지 쓸 수 있습니다. 작성자에게 등록 코드를 요청하면 모니터·계정·노드를 더 늘리고, 계정 역할, 감사 로그, ACME 자동 인증서, 색상 테마 16가지와 추가 스타일 유지를 열 수 있습니다. 라이선스는 명시된 한도를 높일 뿐, 그보다 적게 주지 않습니다.
- **테마와 스타일.** 색상 테마 19가지, 각각 라이트와 다크: Classic Indigo, Engineering Blue, Forest Green은 무료입니다(기본 Matcha 팔레트과 전원도 무료). 나머지 16가지와 다른 스타일 3가지는 이 브라우저 탭에서만 써 볼 수 있고(저장되지 않음) 등록 후 유지됩니다. 관리자가 설치 기본값을 고르고 각 계정은 자기 것을 쓸 수 있습니다. 상태 색상의 의미는 그대로입니다.
- **내 언어로.** 화면은 16개 언어를 지원합니다.

## 빠른 시작

**1.** [Releases](https://github.com/route66traffic66-star/Unagikuma/releases/latest)에서 내 시스템에 맞는 파일을 내려받아 압축을 풉니다.

**2.** 실행합니다:

```sh
./unagikuma
```

Windows에서는 `unagikuma.exe`를 실행합니다.

macOS에서는 바이너리가 아직 공증되지 않아 첫 실행이 막힙니다. `xattr -d com.apple.quarantine ./unagikuma`를 한 번 실행하거나, Finder에서 오른쪽 클릭해 *열기*를 고르세요.

**3.** 브라우저에서 https://localhost:8077 을 열고 관리자 계정을 만듭니다. 브라우저가 자체 서명 인증서에 대해 한 번 경고하지만 정상입니다.

**4.** **모니터 추가**를 누르고 웹사이트 주소를 입력하면 끝입니다.

> 다른 컴퓨터에서 여나요? `https://<서버-주소>:8077`에 접속해 데이터 디렉터리의 `setup-token` 파일에 있는 **설정 토큰**을 입력하세요. 파일 위치는 로그에 나옵니다.

## 다운로드 검증

모든 릴리스는 아카이브 옆에 `SHA256SUMS`를 게시하고, 체크섬 파일 자체는 [cosign](https://docs.sigstore.dev) 키리스 서명으로 서명됩니다(서명자 신원은 GitHub의 릴리스 워크플로이며, 잃어버릴 개인 키가 없습니다). 다운로드를 확인하려면:

```sh
# 1. SHA256SUMS의 서명이 진짜인지:
cosign verify-blob SHA256SUMS \
  --signature SHA256SUMS.sig \
  --certificate SHA256SUMS.pem \
  --certificate-identity-regexp 'https://github.com/route66traffic66-star/Unagikuma/.github/workflows/release\.yml@.*' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

# 2. 다운로드한 아카이브가 서명된 체크섬과 일치하는지:
sha256sum -c SHA256SUMS
```

릴리스에는 소프트웨어 구성 요소 목록(`unagikuma-<version>-sbom.cdx.json`, CycloneDX 1.6)도 들어 있어 바이너리를 빌드한 Go 모듈을 나열합니다. 그 체크섬도 서명된 `SHA256SUMS`에 포함됩니다.

## 한 대, 두 대, 클러스터

- **한 대:** 파일을 실행하고 모니터를 추가하면 끝. 별도 데이터베이스 서버도, 설치할 에이전트도 필요 없습니다.
- **두 대:** **운영 모드** 에서 참여 코드를 붙여 넣으면 됩니다. 각자 검사하고 알리므로 어느 한쪽이 멈춰도 알림은 끊기지 않습니다.
- **클러스터:** 라이선스의 노드 한도 안에서 사이트를 추가하세요(무료 3개, 마스터 포함). 모든 알림에 사이트별 결과가 함께 표시되어 "모든 곳에서 다운"인지 "여기서만 다운"인지 알 수 있습니다.
- **계정:** 로그인 계정은 각 머신에 속하며 머신 간에 복사되지 않습니다. 스탠바이가 인계하기 전에 필요한 계정을 스탠바이에서 만들어 두세요(**설정 › 사용자**).

![장애 중인 모니터와 사이트별 결과](docs/images/screen-site-view.png)

## 알림 폭주 없음

- **내 네트워크가 끊겼다면?** 모니터마다가 아니라 네트워크에 대한 메시지 하나만 보냅니다.
- **호스트가 다운됐다면?** 그 위의 서비스를 하나하나 알리지 않습니다.
- **속도 제한과 요약.** 기본으로 채널 하나는 1분에 최대 20건, 한 사람에게는 1분에 최대 20건의 알림까지 보냅니다. 보류된 것은 보류된 알림을 모두 적은 요약 하나로 옵니다. 시스템 자체에 대한 메시지는 항상 나갑니다.

## 다른 도구에서 옮겨 오기

웹 화면에서 **설정 파일 › 가져오기** 를 열고 Uptime Kuma, Nagios, Checkmate, Gatus 중 하나를 고른 뒤 파일을 올리고, 미리 보기를 확인한 다음 추가하세요.

![웹 화면에서 Uptime Kuma, Nagios, Checkmate, Gatus 가져오기](docs/images/import.png)

가져온 모니터는 일시 중지 상태로 시작합니다. 다시 시작하기 전까지는 검사도 알림도 없습니다.

명령줄에서도 됩니다. 먼저 `--dry-run` 으로 확인하고(아무것도 바뀌지 않음), 괜찮으면 빼고 같은 명령을 실행하세요.

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate와 Gatus는 HTTP, 포트, ping, DNS 검사를 설정과 함께 옮깁니다. 그대로 옮길 수 없는 항목은 이유와 함께 목록에 표시되고 그 모니터만 남으며, 나머지는 가져오고, 보고서에 옮기지 못한 것이 적힙니다.

## 비밀번호를 잊으셨나요?

Unagikuma가 실행 중인 컴퓨터에서:

```sh
./unagikuma reset-password admin
```

새 비밀번호를 두 번 입력합니다(화면에 표시되지 않음). 대신 무작위 비밀번호를 받으려면 `--generate`를 붙이세요.


## 알림, 연락처, 수신 주소

- 이메일/SMS는 연락처의 재직자만. 채널 테스트도 기본적으로 같은 목록.
- 알림 실패 시 몇 번 재시도(`notify.channel-retries=0`이면 없음). 프로브 재시도는 별도.
- 새 설치의 UI는 수신 주소(흔히 `:8077`)에서 자체 서명 HTTPS가 기본입니다. 기존 설치는 설정을 유지합니다. `--http`는 평문 HTTP를, `--tls-cert`/`--tls-key`는 자체 인증서를 잠급니다. Agent는 같은 포트에서 고정 TLS를 씁니다.

## 더 알아보기

- [사용자 설명서(영어)](docs/manual.md) — 나머지 모든 내용을 단계별로
- [변경 내역](CHANGELOG.md)

## 스폰서

<a href="SPONSORS.md"><img src="docs/sponsor/sponsor-racks.svg" alt="Example layout of two 46U sponsor racks. Baidu AI Cloud, DuckDB and SQLite are examples, not sponsors. Click for prices and how to rent." width="800"></a>

<sub>Example layout: Baidu AI Cloud, DuckDB and SQLite are examples, not sponsors.</sub>

## 라이선스

Unagikuma Source-Available License 1.0, [LICENSE](LICENSE)를 참고하세요. 무료 한도(관리자 계정 5개, 단일 설치 모니터 500개, 클러스터는 공유 500개와 사이트별 자체 50개, 3개) 안에서는 운영 환경에서도 무료로 쓸 수 있지만, 한도를 우회하거나 다른 사람에게 서비스로 제공할 수 없습니다. 그 이상은 상용 라이선스가 필요합니다. 오픈소스로 전환되지 않습니다(전환일이 없습니다). 호스팅, 관리형, 임베디드, OEM, 화이트라벨 제품으로 다른 사람에게 제공하려면 서면 계약이 필요합니다. v2.6.37까지의 릴리스는 Apache License 2.0, v2.7.0부터 v3.1.5까지는 Business Source License 1.1로 공개되었으며, 각각 공개 당시의 라이선스가 계속 적용됩니다.
