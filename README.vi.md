# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**Giám sát tự lưu trữ trong một tệp duy nhất.** Chạy trên một máy. Thêm máy khác sau này là thành một cụm. Cùng một chương trình, không phải chuyển đổi gì.

Tên gọi từ u(ptime) + nagi(os) + kuma (Uptime Kuma). Dành cho người tự vận hành website và máy chủ của mình, muốn biết ngay khi có sự cố mà không bị cảnh báo làm phiền.

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [Français](README.fr.md) · [العربية](README.ar.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [اردو](README.ur.md) · [Bahasa Indonesia](README.id.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · **Tiếng Việt** · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

**▶ [Bản demo trực tuyến (chỉ đọc, dữ liệu mẫu)](https://route66traffic66-star.github.io/Unagikuma/) / [githubflyideas](https://githubflyideas.github.io/Unagikuma/)**

![Chạy Unagikuma, mở trình duyệt, xem danh sách giám sát](docs/images/tour-v3939.gif)

![Danh sách giám sát của cụm năm site: mỗi site thấy gì](docs/images/screen-monitors.png)

![Tổng quan: vấn đề trước, rồi mọi mục giám sát và việc cần chú ý](docs/images/screen-overview.png)

## Vì sao chọn Unagikuma

- **Tải xuống, chạy, rồi mở trình duyệt.** Không cần trình cài đặt và không cần tài khoản dịch vụ đám mây.
- **Chỉ một tệp, không cần cài thêm gì.** Chạy trên Linux, macOS, Windows và FreeBSD. Không cần Node.js hay Docker, và không cần máy chủ cơ sở dữ liệu riêng (lưu trữ đã tích hợp); trên Windows, `unagikuma service install` chạy nó như một dịch vụ.
- **Nhiều nơi, một màn hình.** Thêm máy là thành cụm: một cấu hình dùng chung, mỗi site tự kiểm tra và hiện những gì các site khác thấy.
- **Thay đổi có lưới an toàn.** Mỗi thay đổi cấu hình là một phiên bản. So sánh với bản hiện tại và khôi phục bất kỳ bản cũ nào; việc khôi phục tự nó cũng là một phiên bản mới.
- **Mọi thay đổi đều được ghi lại.** Nhật ký kiểm toán cho biết ai đã đổi gì, trước và sau, và chuỗi băm cho thấy một mục có bị sửa hay không. Muốn xem cần đăng ký.
- **35 loại giám sát.** HTTP, TCP, UDP, ping, DNS, NTP, SNMP, syslog, push, kiểm tra bằng script, Docker, gRPC, Redis, PostgreSQL, MySQL, hạn tên miền, và kiểm tra dịch vụ SMTP, WebSocket, MQTT, AMQP, MongoDB, SSH, Kafka, MSSQL, Oracle, SIP và RADIUS. Một mục giám sát cũng có thể theo dõi một dịch vụ hệ thống, giữ trạng thái đặt bằng tay, hoặc kết hợp các mục khác.
- **HTTPS không cần reverse proxy.** Cài đặt › HTTPS phục vụ bảng điều khiển qua TLS trên cùng cổng: chứng chỉ tự ký (một năm, tự gia hạn) hoặc PEM của bạn, miễn phí; chứng chỉ tự động Let's Encrypt sau khi đăng ký. HTTP có thể chuyển hướng sang HTTPS. Bản cài mới bắt đầu với chứng chỉ tự ký (tải xuống tại đó để tin cậy trên thiết bị của bạn); bản cài hiện có giữ nguyên cài đặt, và `--http` khóa HTTP thuần.
- **127 cách gửi cảnh báo.** E-mail, SMS và cuộc gọi thoại; Feishu, DingTalk, WeCom, Telegram, Slack, Discord, Teams, LINE, Mattermost, Google Chat; PagerDuty, Jira Service Management, Datadog; ntfy, Gotify, Bark, Pushover, ServerChan, PushPlus, Apprise; và mọi webhook. Mỗi kênh có thể có mẫu tin nhắn riêng.
- **Thấy TLS đã thỏa thuận.** Mỗi kiểm tra HTTPS hoặc TLS đều hiện phiên bản, bộ mã hóa, trao đổi khóa và chữ ký chứng chỉ đã thỏa thuận, đánh dấu thiết lập yếu và ghi nhận trao đổi khóa hậu lượng tử khi được thỏa thuận. Không cần bật gì cả.
- **Trang trạng thái** giúp người dùng của bạn luôn nắm được tình hình.
- **Dễ chuyển sang.** Mang các mục giám sát từ Uptime Kuma, Nagios, Checkmate hoặc Gatus sang, trên trang web hoặc bằng dòng lệnh.
- **Cũng theo dõi các con số.** Lưu lượng cổng switch và nhiệt độ qua SNMP (kèm v3), bất kỳ giá trị nào trong phản hồi JSON, số liệu của các ứng dụng quen thuộc (nginx, Apache, Redis, Prometheus, etcd, Caddy, RabbitMQ, Grafana, Traefik, MinIO và hơn nữa, hoặc bất kỳ trang Prometheus /metrics nào được tự động phát hiện), một trường Redis INFO hoặc một số do truy vấn SQL trả về, với giới hạn và cảnh báo thay đổi đột ngột.
- **Assertion, không chỉ sống hay chết.** Phản hồi HTTP, TCP/UDP thô và SNMP nhận tối đa sáu assertion nội dung (body, đường dẫn JSON, hex, mẫu) nối all-or-any, tạo thành hàng trong trình sửa; giới hạn giá trị cũng nhận khoảng và đẳng thức.
- **Dễ sao lưu.** Tải chỉ cấu hình hoặc tất cả trong một tệp lưu trữ đã mã hóa, và khôi phục từ cùng một trang.
- **Miễn phí, nhờ tài trợ.** Giám sát và cảnh báo chạy mà không cần đăng ký: 5 tài khoản quản trị viên, 500 mục giám sát cho cài đặt đơn (trong cụm 500 dùng chung cộng 50 riêng của mỗi site), 3 node trong cụm (gồm cả master), cùng tên, logo và chân trang trang trạng thái của riêng bạn. Hãy xin tác giả mã đăng ký để mở khóa thêm mục giám sát, tài khoản và node, vai trò tài khoản, nhật ký kiểm tra, chứng chỉ ACME tự động, và việc giữ mười sáu chủ đề màu cùng các kiểu giao diện bổ sung. Giấy phép nâng các giới hạn mà nó nêu và không bao giờ cho ít hơn.
- **Chủ đề và kiểu giao diện.** Mười chín chủ đề màu, mỗi chủ đề sáng và tối: Classic Indigo, Engineering Blue và Forest Green miễn phí (như bảng màu Matcha mặc định và Đồng quê); mười sáu chủ đề còn lại và ba kiểu khác chỉ có thể thử trong tab trình duyệt này (không lưu gì) và được giữ sau khi đăng ký. Quản trị viên chọn mặc định của bản cài đặt và mỗi tài khoản có thể dùng của riêng mình. Màu trạng thái giữ nguyên ý nghĩa.
- **Nói ngôn ngữ của bạn.** Giao diện có sẵn 16 ngôn ngữ.

## Bắt đầu nhanh

**1.** Tải tệp phù hợp với hệ điều hành của bạn từ [Releases](https://github.com/route66traffic66-star/Unagikuma/releases/latest) / [githubflyideas](https://github.com/githubflyideas/Unagikuma/releases/latest) rồi giải nén.

**2.** Chạy:

```sh
./unagikuma
```

Trên Windows, chạy `unagikuma.exe`.

Trên macOS tệp nhị phân chưa được công chứng; nếu tải kho lưu trữ bằng trình duyệt, lần chạy đầu bị chặn: chạy một lần `xattr -d com.apple.quarantine ./unagikuma`, hoặc thử chạy rồi bấm *Vẫn mở* trong Cài đặt hệ thống › Quyền riêng tư & Bảo mật (trên macOS 14 trở về trước, nhấp chuột phải trong Finder và chọn *Mở* cũng được). Kho lưu trữ tải bằng `curl` hoặc `wget` không bị gắn dấu này và chạy ngay.

**3.** Mở https://localhost:8077 trong trình duyệt và tạo tài khoản quản trị. Trình duyệt cảnh báo một lần về chứng chỉ tự ký; điều đó là dự kiến.

**4.** Bấm **Thêm giám sát**, nhập địa chỉ website, vậy là xong.

> Mở từ máy tính khác? Truy cập `https://<địa-chỉ-máy-chủ>:8077` và nhập **Mã thiết lập** trong tệp `setup-token` ở thư mục dữ liệu. Nhật ký cho biết tệp đó ở đâu.

## Kiểm tra bản tải xuống

Mỗi bản phát hành đều công bố `SHA256SUMS` cạnh các tệp nén, và chính tệp checksum được ký bằng [cosign](https://docs.sigstore.dev) không cần khóa (người ký là quy trình phát hành trên GitHub — không có khóa riêng nào để mất). Để kiểm tra bản tải xuống:

```sh
# 1. Chữ ký trên SHA256SUMS là thật:
cosign verify-blob SHA256SUMS \
  --signature SHA256SUMS.sig \
  --certificate SHA256SUMS.pem \
  --certificate-identity-regexp '^https://github\.com/(route66traffic66-star|githubflyideas)/Unagikuma/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

# 2. Tệp đã tải khớp với checksum đã ký:
sha256sum -c SHA256SUMS
```

Bản phát hành cũng kèm danh mục thành phần phần mềm (`unagikuma-<version>-sbom.cdx.json`, CycloneDX 1.6) liệt kê các module Go dùng để dựng tệp thực thi; checksum của nó nằm trong `SHA256SUMS` đã ký.

## Một máy, hai máy, một cụm

- **Một máy:** chạy tệp, thêm một mục giám sát là xong. Không cần máy chủ cơ sở dữ liệu riêng và không cần cài agent.
- **Hai máy:** dán mã tham gia ở **Chế độ vận hành**. Mỗi máy tự kiểm tra và cảnh báo, nên một máy ngừng thì cảnh báo vẫn không gián đoạn.
- **Một cụm:** thêm địa điểm, trong giới hạn node của giấy phép của bạn (3 node miễn phí, gồm cả master). Mỗi cảnh báo đều cho thấy từng địa điểm đang thấy gì, để phân biệt "sập ở mọi nơi" với "chỉ sập khi nhìn từ đây".
- **Tài khoản:** tài khoản đăng nhập thuộc về từng máy và không được sao chép giữa các máy. Trước khi standby tiếp quản, hãy tạo sẵn trên đó các tài khoản bạn cần (**Cài đặt › Người dùng**).

![Một mục giám sát đang lỗi cùng kết quả của từng địa điểm](docs/images/screen-site-view.png)

## Không lũ cảnh báo

- **Mạng của chính bạn bị đứt?** Chỉ một tin về mạng, không phải mỗi mục giám sát một tin.
- **Máy chủ sập?** Các dịch vụ trên nó không bị báo từng cái một.
- **Giới hạn tốc độ kèm bản tóm tắt.** Mặc định một kênh gửi tối đa 20 tin mỗi phút, và một người được gửi tối đa 20 cảnh báo mỗi phút; phần bị giữ lại đến thành một bản tóm tắt liệt kê mọi cảnh báo bị giữ. Tin về chính hệ thống luôn được gửi.

## Chuyển từ công cụ khác

Trên trang web, mở **Cấu hình › Nhập**, chọn Uptime Kuma, Nagios, Checkmate hoặc Gatus, tải tệp lên, xem bản xem trước rồi thêm vào.

![Nhập từ Uptime Kuma, Nagios, Checkmate hoặc Gatus trên trang web](docs/images/import.png)

Các monitor được nhập bắt đầu ở trạng thái tạm dừng: không kiểm tra hay cảnh báo cho đến khi bạn tiếp tục.

Hoặc bằng dòng lệnh: xem trước với `--dry-run` (không thay đổi gì), rồi chạy lại cùng lệnh nhưng bỏ nó đi.

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate và Gatus: chuyển các kiểm tra HTTP, cổng, ping và DNS cùng cài đặt của chúng. Những gì không chuyển được sẽ được liệt kê kèm lý do, và chỉ mục đó bị để lại; phần còn lại vẫn nhập, và báo cáo nêu tên những gì không đi theo.

## Quên mật khẩu?

Trên máy đang chạy Unagikuma:

```sh
./unagikuma reset-password admin
```

Nhập mật khẩu mới hai lần (không hiển thị). Thêm `--generate` để nhận một mật khẩu ngẫu nhiên.


## Cảnh báo, danh bạ và địa chỉ listen

- Email/SMS chỉ tới liên hệ đang làm việc. Nút kiểm tra kênh dùng cùng danh sách.
- Thông báo lỗi được thử lại vài lần (`notify.channel-retries=0` để tắt). Thử lại thăm dò là cấu hình khác.
- Bản cài mới phục vụ UI qua HTTPS tự ký (thường là `:8077`); bản cài hiện có giữ nguyên cài đặt. `--http` khóa HTTP thuần, `--tls-cert`/`--tls-key` khóa chứng chỉ của bạn. Agent đã dùng TLS ghim trên cùng cổng.

## Tìm hiểu thêm

- [Hướng dẫn sử dụng (tiếng Anh)](docs/manual.md) — mọi thứ còn lại, từng bước một
- [Nhật ký thay đổi](CHANGELOG.md)

## Giấy phép

Unagikuma Source-Available License 1.0, xem [LICENSE](LICENSE). Dùng cho sản xuất miễn phí trong giới hạn miễn phí (5 tài khoản quản trị viên; 500 giám sát cho cài đặt đơn, trong cụm 500 dùng chung cộng 50 riêng của mỗi site; 3 node trong cụm), không lách giới hạn và không cung cấp như dịch vụ cho người khác; vượt quá cần giấy phép thương mại. Giấy phép này không bao giờ chuyển thành mã nguồn mở: không có ngày chuyển đổi. Cung cấp cho người khác dưới dạng sản phẩm lưu trữ, được quản lý, nhúng, OEM hoặc white-label cần có thỏa thuận bằng văn bản. Các bản phát hành đến v2.6.37 theo Apache License 2.0 và từ v2.7.0 đến v3.1.5 theo Business Source License 1.1; vẫn theo giấy phép lúc phát hành.
