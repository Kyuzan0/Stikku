![Stikku — Atur hingga empat stik sekaligus di Windows 64-bit](docs/images/banner.svg)

<p align="center">
  <a href="https://github.com/Kyuzan0/Stikku/releases/latest"><img src="docs/images/download.svg" alt="Unduh Stikku untuk Windows" width="238"></a>
</p>

<p align="center">
  <a href="#kompatibilitas">Kompatibilitas</a> ·
  <a href="#fitur">Fitur</a> ·
  <a href="#pengembangan">Pengembangan</a>
</p>

Pakai beberapa merek stik sekaligus di satu PC. Stikku menampilkan input dan baterai tiap stik, serta menyimpan profil kontrol untuk perangkat yang mendukungnya.

**Mulai pakai** — Pilih installer `.exe` di halaman rilis atau ekstrak seluruh isi `.zip` dan jalankan `Stikku.exe`.

## Kompatibilitas

| Stick | Dibaca lewat | Lampu warna | Getaran | Baterai | Atur tombol dan deadzone |
|---|---|---|---|---|---|
| DualShock 4 | USB, Bluetooth | ya | ya | ya | ya |
| DualSense, DualSense Edge | USB, Bluetooth | ya | ya | ya | ya |
| Switch Pro | USB, Bluetooth | tidak ada | ya | 5 tingkat | ya |
| Xbox dan merek lain dengan mode XInput | XInput | tidak | hanya tes | 4 tingkat, tanpa kabel | tidak, game membacanya langsung |

Hanya DualShock 4 yang sudah dicoba dengan stick asli. Yang lain baru diuji dengan laporan tiruan.
Stick tanpa mode XInput (DirectInput saja) belum didukung.

## Fitur

- **Monitor**: tombol, analog, trigger, touchpad, baterai
- **Putuskan**: memutus Bluetooth, dari jendela atau tray
- **Kontrol** dan **Tombol**: setelan tiap stick, disimpan menurut alamat Bluetooth-nya; profil untuk menyalin setelan
- **Pengaturan**: cek kebutuhan komputer dan tombol Install, Update, dan Hapus untuk driver, tema, tray, notifikasi, emulasi Xbox 360 (butuh [ViGEmBus](https://github.com/nefarius/ViGEmBus/releases/tag/v1.22.0)) dan
  menyembunyikan stick asli (butuh [HidHide](https://github.com/nefarius/HidHide/releases/latest))

## Audio DualShock 4

Buka **Audio** dan pilih stik yang ingin dipakai. Speaker internal telah diuji lewat Bluetooth dan kabel USB pada perangkat yang mendukungnya.

| Koneksi | Cara memutar suara |
|---|---|
| Bluetooth, semua suara PC | Pilih **Cerminkan audio** lalu **Mulai audio**. Output utama Windows tetap berbunyi. |
| Bluetooth, satu game | Pilih **Output Windows** dan **CABLE Input**. Pilih perangkat yang sama di mixer volume game lalu tekan **Mulai audio**. Mode ini memerlukan VB-CABLE. |
| USB, DS4 V2 | Pilih **Output Windows** untuk sumber otomatis, Wireless Controller langsung, atau VB-CABLE. Gunakan **Cerminkan audio** untuk menyalin suara PC. Pilih output stik dan tekan **Mulai audio**. |

Mulai dengan volume rendah. Pada Bluetooth, batas speaker versi beta lama kini setara sekitar 25%. Pada USB, slider mengatur volume perangkat dalam mode langsung atau volume salinan saat mencerminkan audio.

[Panduan audio](docs/audio.md) menjelaskan pengaturan VB-CABLE, penyambungan ulang, dan tes suara. Jack dan deteksi headset otomatis masih perlu pengujian fisik. Mikrofon Bluetooth belum didukung.

## Pengembangan

Stikku dibuat dengan Go dan MyGo.

```powershell
go tool mygo dev      # jalankan sambil mengedit
go test ./...         # tes; tes XInput berjalan kalau ViGEmBus terpasang
go tool mygo build    # exe dan installer di build\windows-amd64
```

Tutup Stikku dulu, lalu coba lampu dan getaran controller asli:

```powershell
$env:STIKKU_LIVE=1; go test ./internal/gamepad -run Live -v
```

Ikon ada di `assets` sebagai SVG. Setelah mengubah ikon aplikasi atau tray, buat ulang PNG-nya:

```powershell
go run ./tools/assets
```

## Susunan

| Paket | Isi |
|---|---|
| `internal/gamepad` | membaca dan mengatur stick; satu berkas untuk tiap jenis |
| `internal/pad` | deadzone dan pemetaan tombol |
| `internal/vigem` | controller Xbox 360 virtual |
| `internal/hidhide` | menyembunyikan stick asli |
| `internal/engine` | menggabungkan semuanya |
| `internal/require` | memeriksa Windows, Bluetooth, dan driver (hanya membaca) |
| `internal/setup` | mengunduh, memeriksa (SHA-256), memasang, memperbarui, dan menghapus driver resmi |
| `internal/config` | pengaturan di `%APPDATA%\Stikku\config.json`; yang lama dari `DS4 Manager` disalin sekali |

Kalau aplikasi mati mendadak saat stick tersembunyi, buka lagi aplikasinya: stick ditampilkan kembali.

## Referensi protokol

- DualShock 4 dan DualSense: [hid-playstation.c](https://github.com/torvalds/linux/blob/master/drivers/hid/hid-playstation.c)
- Switch Pro: [hid-nintendo.c](https://github.com/torvalds/linux/blob/master/drivers/hid/hid-nintendo.c),
  [Nintendo_Switch_Reverse_Engineering](https://github.com/dekuNukem/Nintendo_Switch_Reverse_Engineering)

Hanya fakta protokolnya yang dipakai; kodenya (GPL) tidak disalin.
