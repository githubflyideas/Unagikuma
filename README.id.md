# Unagikuma

<p align="center"><img src="docs/images/logo.jpeg" alt="Unagikuma" width="240"></p>

**Pemantauan self-hosted dalam satu file.** Jalankan di satu mesin. Tambahkan mesin lain nanti dan jadilah klaster. Program yang sama, tanpa migrasi.

Namanya dari u(ptime) + nagi(os) + kuma (Uptime Kuma). Ini untuk orang yang mengelola situs dan server sendiri dan ingin langsung tahu saat ada yang mati, tanpa banjir peringatan.

[English](README.md) · [简体中文](README.zh.md) · [हिन्दी](README.hi.md) · [Español](README.es.md) · [Français](README.fr.md) · [العربية](README.ar.md) · [বাংলা](README.bn.md) · [Português](README.pt.md) · [Русский](README.ru.md) · [اردو](README.ur.md) · **Bahasa Indonesia** · [Deutsch](README.de.md) · [日本語](README.ja.md) · [Tiếng Việt](README.vi.md) · [한국어](README.ko.md) · [繁體中文](README.zh-TW.md)

**▶ [Demo daring (hanya baca, data contoh)](https://route66traffic66-star.github.io/Unagikuma/) / [githubflyideas](https://githubflyideas.github.io/Unagikuma/)**

![Menjalankan Unagikuma, membuka browser, melihat daftar monitor](docs/images/tour-v3939.gif)

![Daftar monitor klaster lima situs: apa yang dilihat tiap situs](docs/images/screen-monitors.png)

![Ringkasan: masalah dulu, lalu semua monitor dan yang perlu perhatian](docs/images/screen-overview.png)

## Mengapa Unagikuma

- **Unduh, jalankan, lalu buka browser.** Tanpa penginstal dan tanpa akun layanan cloud.
- **Cukup satu file, tidak perlu memasang apa pun lagi.** Berjalan di Linux, macOS, Windows, dan FreeBSD. Tidak perlu Node.js atau Docker, dan tidak perlu server database terpisah (penyimpanan tertanam); di Windows, `unagikuma service install` menjalankannya sebagai layanan.
- **Banyak lokasi, satu tampilan.** Tambahkan mesin dan jadilah klaster: satu konfigurasi bersama, tiap situs memeriksa sendiri dan menampilkan apa yang dilihat situs lain.
- **Perubahan dengan jaring pengaman.** Setiap perubahan konfigurasi adalah satu versi. Bandingkan dengan versi saat ini dan pulihkan versi mana pun sebelumnya; pemulihan itu sendiri menjadi versi baru.
- **Setiap perubahan tercatat.** Log audit menunjukkan siapa mengubah apa, sebelum dan sesudahnya, dan rantai hash-nya menunjukkan bila sebuah entri diubah. Untuk membacanya perlu registrasi.
- **35 jenis monitor.** HTTP, TCP, UDP, ping, DNS, NTP, SNMP, syslog, push, pemeriksaan skrip, Docker, gRPC, Redis, PostgreSQL, MySQL, masa berlaku domain, dan pemeriksaan layanan SMTP, WebSocket, MQTT, AMQP, MongoDB, SSH, Kafka, MSSQL, Oracle, SIP, dan RADIUS. Monitor juga bisa mengawasi layanan sistem, memegang status yang dipasang manual, atau menggabungkan monitor lain.
- **HTTPS tanpa reverse proxy.** Pengaturan › HTTPS menyajikan konsol lewat TLS di port yang sama: sertifikat self-signed (satu tahun, perpanjangan otomatis) atau PEM Anda, gratis; sertifikat otomatis Let's Encrypt setelah terdaftar. HTTP dapat dialihkan ke HTTPS. Instalasi baru mulai dengan sertifikat yang ditandatangani sendiri (unduh di sana untuk mempercayainya di perangkat Anda); instalasi yang ada mempertahankan pengaturannya, dan `--http` mengunci HTTP polos.
- **127 cara mengirim peringatan.** Email, SMS, dan panggilan suara; Feishu, DingTalk, WeCom, Telegram, Slack, Discord, Teams, LINE, Mattermost, Google Chat; PagerDuty, Jira Service Management, Datadog; ntfy, Gotify, Bark, Pushover, ServerChan, PushPlus, Apprise; dan webhook apa pun. Tiap kanal bisa punya templat pesan sendiri.
- **Melihat TLS yang dinegosiasikan.** Setiap pemeriksaan HTTPS atau TLS menunjukkan versi, cipher suite, pertukaran kunci, dan tanda tangan sertifikat yang disepakati, menandai pengaturan yang lemah, dan mencatat pertukaran kunci pasca-kuantum bila dinegosiasikan. Tidak ada yang perlu dinyalakan.
- **Halaman status** agar pengguna Anda selalu tahu kabar terbaru.
- **Mudah pindah.** Bawa monitor Anda dari Uptime Kuma, Nagios, Checkmate, atau Gatus, lewat halaman web atau baris perintah.
- **Mengawasi angka juga.** Lalu lintas port switch dan suhu lewat SNMP (termasuk v3), nilai apa pun dalam balasan JSON, angka aplikasi terkenal (nginx, Apache, Redis, Prometheus, etcd, Caddy, RabbitMQ, Grafana, Traefik, MinIO, dan lainnya, atau halaman Prometheus /metrics mana pun yang ditemukan otomatis), field Redis INFO, atau angka hasil kueri SQL, dengan batas dan peringatan perubahan mendadak.
- **Assertion, bukan hanya hidup atau mati.** Balasan HTTP, TCP/UDP mentah, dan SNMP menerima hingga enam assertion konten (body, path JSON, hex, pola) yang digabung all-or-any, dibuat sebagai baris di editor; batas nilai juga menerima rentang dan kesamaan.
- **Mudah dicadangkan.** Unduh konfigurasi saja atau semuanya dalam satu arsip terenkripsi, dan pulihkan dari halaman yang sama.
- **Gratis, didukung sponsor.** Pemantauan dan peringatan berjalan tanpa registrasi: 5 akun administrator, 500 monitor pada instalasi tunggal (pada klaster 500 bersama ditambah 50 dalam konfigurasi milik tiap situs), 3 node pada klaster (termasuk master), serta nama, logo, dan footer halaman status Anda sendiri. Minta kode registrasi kepada penulis untuk membuka lebih banyak monitor, akun, dan node, peran akun, log audit, sertifikat ACME otomatis, dan menyimpan enam belas tema warna serta gaya tambahan. Lisensi menaikkan batas yang disebutkannya dan tidak pernah memberi lebih sedikit.
- **Tema dan gaya.** Sembilan belas tema warna, masing-masing terang dan gelap: Classic Indigo, Engineering Blue dan Forest Green gratis (seperti palet Matcha bawaan dan Pedesaan); enam belas lainnya dan tiga gaya lain hanya dapat dicoba di tab browser ini (tidak ada yang disimpan) dan disimpan setelah registrasi. Administrator memilih bawaan instalasi dan setiap akun dapat memakai miliknya. Warna status tetap bermakna sama.
- **Berbicara dalam bahasa Anda.** Antarmuka tersedia dalam 16 bahasa.

## Mulai cepat

**1.** Unduh file untuk sistem Anda dari [Releases](https://github.com/route66traffic66-star/Unagikuma/releases/latest) / [githubflyideas](https://github.com/githubflyideas/Unagikuma/releases/latest) lalu ekstrak.

**2.** Jalankan:

```sh
./unagikuma
```

Di Windows, jalankan `unagikuma.exe`.

Di macOS binernya belum dinotarisasi; bila arsip diunduh dengan peramban, jalan pertama diblokir: jalankan sekali `xattr -d com.apple.quarantine ./unagikuma`, atau coba jalankan lalu klik *Tetap Buka* di Pengaturan Sistem › Privasi & Keamanan (di macOS 14 dan sebelumnya, klik kanan di Finder lalu pilih *Buka* juga bisa). Arsip yang diambil dengan `curl` atau `wget` tidak diberi tanda itu dan langsung berjalan.

**3.** Buka https://localhost:8077 di browser dan buat akun admin Anda. Peramban memperingatkan sekali tentang sertifikat yang ditandatangani sendiri; itu wajar.

**4.** Klik **Tambah monitor**, masukkan alamat situs web, selesai.

> Membukanya dari komputer lain? Buka `https://<alamat-server>:8077` dan masukkan **Token penyiapan** dari file `setup-token` di direktori data. Log menyebutkan di mana file itu.

## Memeriksa unduhan

Setiap rilis menerbitkan `SHA256SUMS` di samping arsipnya, dan file checksum itu sendiri ditandatangani dengan [cosign](https://docs.sigstore.dev) tanpa kunci (identitas penandatangan adalah alur kerja rilis di GitHub — tidak ada kunci privat yang bisa hilang). Untuk memeriksa unduhan:

```sh
# 1. Tanda tangan pada SHA256SUMS asli:
cosign verify-blob SHA256SUMS \
  --signature SHA256SUMS.sig \
  --certificate SHA256SUMS.pem \
  --certificate-identity-regexp '^https://github\.com/(route66traffic66-star|githubflyideas)/Unagikuma/\.github/workflows/release\.yml@refs/tags/v' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

# 2. Arsip yang diunduh cocok dengan checksum yang ditandatangani:
sha256sum -c SHA256SUMS
```

Rilis juga menyertakan daftar komponen perangkat lunak (`unagikuma-<version>-sbom.cdx.json`, CycloneDX 1.6) berisi modul Go yang dipakai membangun binernya; checksum-nya termasuk dalam `SHA256SUMS` yang ditandatangani.

## Satu mesin, dua mesin, klaster

- **Satu mesin:** jalankan file, tambahkan monitor, selesai. Tanpa server database terpisah dan tanpa agen untuk dipasang.
- **Dua mesin:** tempel kode bergabung di **Mode operasi**. Setiap mesin memeriksa dan memberi peringatan sendiri, jadi jika satu mati peringatan tetap jalan.
- **Klaster:** tambahkan situs lain, dalam batas node lisensi Anda (3 node gratis, termasuk master). Setiap peringatan menampilkan apa yang dilihat tiap situs, sehingga "mati di mana-mana" bisa dibedakan dari "mati dari sini saja".
- **Akun:** akun masuk milik satu mesin dan tidak disalin antarmesin. Sebelum standby dapat mengambil alih, buat akun yang Anda perlukan di sana (**Pengaturan › Pengguna**).

![Monitor yang gagal beserta hasil dari setiap situs](docs/images/screen-site-view.png)

## Tanpa banjir peringatan

- **Jaringan sendiri putus?** Satu pesan tentang jaringan, bukan satu per monitor.
- **Host mati?** Layanan di atasnya tidak dilaporkan satu per satu.
- **Batas laju dengan ringkasan.** Secara bawaan satu kanal mengirim paling banyak 20 pesan per menit, dan satu orang dikirimi paling banyak 20 peringatan per menit; yang ditahan datang sebagai satu ringkasan yang mencantumkan setiap peringatan yang ditahan. Pesan tentang sistem itu sendiri selalu dikirim.

## Pindah dari alat lain

Di halaman web, buka **Konfigurasi › Impor**, pilih Uptime Kuma, Nagios, Checkmate, atau Gatus, unggah file-nya, periksa pratinjau, lalu tambahkan.

![Impor dari Uptime Kuma, Nagios, Checkmate, atau Gatus di halaman web](docs/images/import.png)

Monitor yang diimpor mulai dalam keadaan jeda: tidak ada yang memeriksa atau memberi peringatan sampai Anda melanjutkannya.

Atau lewat baris perintah: lihat dulu dengan `--dry-run` (tidak ada yang diubah), lalu jalankan perintah yang sama tanpa itu.

```sh
./unagikuma import kuma      --dry-run /path/to/kuma.db
./unagikuma import nagios    --dry-run /etc/nagios4/nagios.cfg
./unagikuma import checkmate --dry-run monitors.json
./unagikuma import gatus     --dry-run config.yaml
```

Checkmate dan Gatus: pemeriksaan HTTP, port, ping, dan DNS dipindahkan beserta pengaturannya. Yang tidak bisa dipindahkan dicantumkan dengan alasannya, dan hanya monitor itu yang ditinggalkan; sisanya tetap diimpor, dan laporan menyebut apa yang tidak ikut.

## Lupa kata sandi?

Di mesin tempat Unagikuma berjalan:

```sh
./unagikuma reset-password admin
```

Ketik kata sandi baru dua kali (tidak ditampilkan). Tambahkan `--generate` untuk mendapatkan kata sandi acak.


## Peringatan, kontak, dan alamat listen

- Email/SMS hanya ke kontak aktif. Tombol uji saluran memakai daftar yang sama.
- Notifikasi gagal dicoba ulang beberapa kali (`notify.channel-retries=0` menonaktifkan). Coba ulang probe terpisah.
- Instalasi baru menyajikan UI lewat HTTPS yang ditandatangani sendiri (sering `:8077`); instalasi yang ada mempertahankan pengaturannya. `--http` mengunci HTTP polos, `--tls-cert`/`--tls-key` sertifikat Anda. Agen sudah memakai TLS terpasang di porta yang sama.

## Pelajari lebih lanjut

- [Panduan pengguna (dalam bahasa Inggris)](docs/manual.md) — semua hal lainnya, langkah demi langkah
- [Catatan perubahan](CHANGELOG.md)

## Lisensi

Unagikuma Source-Available License 1.0, lihat [LICENSE](LICENSE). Penggunaan produksi gratis dalam batas gratis (5 akun administrator; 500 monitor untuk instalasi tunggal, pada klaster 500 bersama ditambah 50 milik tiap situs; 3 node pada klaster), tanpa mengakali batas itu dan tidak sebagai layanan untuk pihak lain; di luar itu perlu lisensi komersial. Lisensi ini tidak pernah menjadi sumber terbuka: tidak ada tanggal perubahan. Menawarkannya kepada pihak lain sebagai produk hosting, terkelola, tertanam, OEM, atau white-label memerlukan perjanjian tertulis. Rilis hingga v2.6.37 diterbitkan dengan Apache License 2.0 dan v2.7.0 hingga v3.1.5 dengan Business Source License 1.1; semuanya tetap di bawah lisensi saat diterbitkan.
