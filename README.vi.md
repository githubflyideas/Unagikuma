# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**Thêm một công cụ kiểm tra uptime nữa: u(ptime) + nagi(os) + kuma(Uptime Kuma).**

**Một công đôi việc:** một tệp trên một máy là dùng được ngay; muốn nhiều hơn thì cho các máy khác tham gia để thành một cụm. Cùng một chương trình, không phải chuyển đổi gì.

Giám sát tự lưu trữ, dễ dùng: biết ngay khi website hay máy chủ của bạn gặp sự cố, mà không bị cảnh báo làm phiền.

[English](README.md) · [中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [العربية](README.ar.md) · [Français](README.fr.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [Bahasa Indonesia](README.id.md) · [اردو](README.ur.md) · [Deutsch](README.de.md) · [日本語](README.ja.md) · **Tiếng Việt** · [한국어](README.ko.md)

**▶ [Bản demo trực tuyến (chỉ đọc, dữ liệu mẫu)](https://githubflyideas.github.io/Unagikuma/)**

![Danh sách giám sát của cụm năm site: mỗi site thấy gì](docs/images/screen-monitors.png)

## Vì sao chọn Unagikuma

- **Sẵn sàng trong khoảng 30 giây.** Tải một tệp, chạy nó và mở trình duyệt.
- **Chỉ một tệp, không cần cài thêm gì.** Chạy trên Linux, macOS, Windows và FreeBSD. Không cần Node.js, Docker hay cơ sở dữ liệu; trên Windows, `unagikuma service install` chạy nó như một dịch vụ.
- **Nhiều nơi, một màn hình.** Thêm máy là thành cụm: một cấu hình dùng chung, mỗi site tự kiểm tra và hiện những gì các site khác thấy.
- **Thay đổi có lưới an toàn.** Mỗi thay đổi cấu hình là một phiên bản. So sánh với bản hiện tại và khôi phục bất kỳ bản cũ nào; việc khôi phục tự nó cũng là một phiên bản mới.
- **Mọi thay đổi đều được ghi lại.** Nhật ký kiểm toán cho biết ai đã đổi gì, trước và sau, và chuỗi băm cho thấy một mục có bị sửa hay không. Muốn xem cần đăng ký.
- **Kiểm tra những gì quan trọng.** Website, máy chủ, cổng, ping, DNS, chứng chỉ SSL và hạn tên miền.
- **Cảnh báo đến đúng nơi bạn dùng.** Email, Telegram, Slack, Discord, Feishu, DingTalk, WeCom, webhook và nhiều kênh khác.
- **Trang trạng thái** giúp người dùng của bạn luôn nắm được tình hình.
- **Dễ chuyển sang.** Mang các mục giám sát từ Uptime Kuma, Nagios, Checkmate hoặc Gatus sang, trên trang web hoặc bằng dòng lệnh.
- **Nói ngôn ngữ của bạn.** Giao diện có sẵn 15 ngôn ngữ.

## Bắt đầu nhanh

**1.** Tải tệp phù hợp với hệ điều hành của bạn từ [Releases](https://github.com/githubflyideas/Unagikuma/releases/latest) rồi giải nén.

**2.** Chạy:

```sh
./unagikuma
```

Trên Windows, chạy `unagikuma.exe`.

**3.** Mở http://localhost:8077 trong trình duyệt và tạo tài khoản quản trị.

**4.** Bấm **Thêm giám sát**, nhập địa chỉ website, vậy là xong.

> Mở từ máy tính khác? Truy cập `http://<địa-chỉ-máy-chủ>:8077` và nhập **Mã thiết lập** mà chương trình hiển thị khi khởi động lần đầu.

## Một máy, hai máy, một cụm

- **Một máy:** chạy tệp, thêm một mục giám sát là xong. Không cần cơ sở dữ liệu, không cần agent.
- **Hai máy:** dán mã tham gia ở **Chế độ vận hành**. Mỗi máy tự kiểm tra và cảnh báo, nên một máy ngừng thì cảnh báo vẫn không gián đoạn.
- **Một cụm:** thêm bao nhiêu địa điểm tùy ý. Mỗi cảnh báo đều cho thấy từng địa điểm đang thấy gì, để phân biệt "sập ở mọi nơi" với "chỉ sập khi nhìn từ đây".
- **Tài khoản:** tài khoản đăng nhập thuộc về từng máy và không được sao chép giữa các máy. Trước khi standby tiếp quản, hãy tạo sẵn trên đó các tài khoản bạn cần (**Cài đặt › Người dùng**).

![Một mục giám sát đang lỗi cùng kết quả của từng địa điểm](docs/images/screen-site-view.png)

## Không lũ cảnh báo

- **Mạng của chính bạn bị đứt?** Chỉ một tin về mạng, không phải mỗi mục giám sát một tin.
- **Máy chủ sập?** Các dịch vụ trên nó không bị báo từng cái một.
- **Mỗi kênh tối đa ba cảnh báo mỗi phút;** phần còn lại đến thành một bản tóm tắt. Thông báo khôi phục luôn được gửi ngay.

## Chuyển từ công cụ khác

Trên trang web, mở **Cấu hình › Nhập**, chọn Uptime Kuma, Nagios, Checkmate hoặc Gatus, tải tệp lên, xem bản xem trước rồi thêm vào.

![Nhập từ Uptime Kuma, Nagios, Checkmate hoặc Gatus trên trang web](docs/images/import.png)

Hoặc bằng dòng lệnh: xem trước với `--dry-run` (không thay đổi gì), rồi chạy lại cùng lệnh nhưng bỏ nó đi.

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate và Gatus: chuyển các kiểm tra HTTP. Những gì không chuyển được chính xác sẽ được liệt kê và dừng việc nhập, nên không có gì bị nhập dở dang.

## Quên mật khẩu?

Trên máy đang chạy Unagikuma:

```sh
./unagikuma reset-password admin
```

Nhập mật khẩu mới hai lần (không hiển thị). Thêm `--generate` để nhận một mật khẩu ngẫu nhiên.


## Cảnh báo, danh bạ và địa chỉ listen

- Email/SMS chỉ tới liên hệ đang làm việc. Nút kiểm tra kênh dùng cùng danh sách.
- Thông báo lỗi được thử lại vài lần (`notify.channel-retries=0` để tắt). Thử lại thăm dò là cấu hình khác.
- UI mặc định HTTP thuần. Nên dùng reverse proxy TLS hoặc `--tls-cert`/`--tls-key`. Agent đã dùng TLS ghim trên cùng cổng.

## Tìm hiểu thêm

- [Hướng dẫn sử dụng (tiếng Anh)](docs/manual.md) — mọi thứ còn lại, từng bước một
- [Nhật ký thay đổi](CHANGELOG.md)

## Giấy phép

Unagikuma Source-Available License 1.0, xem [LICENSE](LICENSE). Dùng cho sản xuất miễn phí trong giới hạn miễn phí (5 tài khoản; 300 giám sát cho cài đặt đơn, trong cụm 300 dùng chung cộng 30 riêng của mỗi site; 3 node trong cụm), không lách giới hạn và không cung cấp như dịch vụ cho người khác; vượt quá cần giấy phép thương mại. Giấy phép này không bao giờ chuyển thành mã nguồn mở: không có ngày chuyển đổi. Cung cấp cho người khác dưới dạng sản phẩm lưu trữ, được quản lý, nhúng, OEM hoặc white-label cần có thỏa thuận bằng văn bản. Các bản phát hành đến v2.6.37 theo Apache License 2.0 và từ v2.7.0 đến v3.1.5 theo Business Source License 1.1; vẫn theo giấy phép lúc phát hành.
