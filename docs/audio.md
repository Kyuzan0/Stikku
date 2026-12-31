# Audio DualShock 4

Untuk stik kabel, ikuti [panduan speaker dan jack USB](#speaker-dan-jack-melalui-usb). Untuk Bluetooth, buka tab **Audio** dan pilih stik.

- **Cerminkan audio** menyalin suara dari output multimedia atau komunikasi default Windows. Output fisik tetap berbunyi.
- **Output Windows** mengambil audio dari output VB-CABLE yang dipilih. Arahkan aplikasi yang diinginkan ke output itu agar suaranya dikirim ke DS4.

## Mengarahkan satu game ke DS4

1. Di **Pengaturan → Cek kebutuhan → VB-CABLE**, pilih **Install** untuk mengunduh ZIP resmi melalui browser. Ekstrak seluruh paket vendor, jalankan `VBCABLE_Setup_x64.exe` sebagai administrator, lalu restart Windows. Status **Siap** berarti endpoint pemutarannya sudah aktif.
2. Di Stikku, buka **Audio → Output Windows**, lalu klik **Pindai ulang**. Pilih **CABLE Input (VB-Audio Virtual Cable)** dan tekan **Mulai audio**. Jika hanya ada pasangan standar dan 16 kanal, Stikku memilih perangkat standar untuk profil baru. Pilihan yang pernah disimpan tetap berlaku.
3. Di **Pengaturan → Sistem → Suara → Volume mixer**, ubah output game ke perangkat **CABLE Input** yang sama. Jalankan game terlebih dahulu jika belum terlihat di mixer. Jika game menyediakan pilihan perangkat audio sendiri, kamu juga bisa memilihnya di sana.
4. Aplikasi lain dapat tetap memakai XFW-M18 atau output Windows lainnya. Jika kamu ingin mengembalikan suara game ke perangkat semula, ubah kembali pilihan output game di Windows.

Windows menampilkan nama perangkat dari driver VB-CABLE. Stikku tidak mengubah output default atau pilihan output aplikasi. Jika perangkat VB-CABLE terputus, Stikku menghentikan audio dan menampilkan pesan. Jalankan ulang setelah perangkat tersedia. Audio diambil dengan WASAPI mode bersama.

Opsi **Lanjutkan audio** nonaktif secara bawaan. Saat aktif, Stikku menunggu hingga 10 detik setelah koneksi Bluetooth terputus. Audio hanya dilanjutkan untuk stik yang sama pada slot yang sama dengan laporan lengkap dan sumber Windows yang sama. Tekan **Batalkan sambung ulang audio** untuk menghentikan percobaan. Jika perangkat virtual hilang atau output default yang dicerminkan berubah, mulai ulang audio secara manual.

Status aktif muncul sesudah pengiriman paket audio pertama berhasil. Angka antrean menunjukkan durasi PCM yang menunggu pengiriman. Jumlah frame terbuang dihitung sejak sesi pengiriman terakhir dimulai. Slider 0–100% menggunakan level 0–79 untuk speaker Bluetooth dan 0–20 untuk headset. Batas speaker versi sebelumnya (20) kini tampil sebagai 25%. Nilai lama tetap sama. Naikkan bertahap dan turunkan jika terdengar distorsi. Di atas 20 hanya volume perangkat yang naik. Stikku membatasi puncak sinyal sebelum kompresi SBC. Saat streaming, Stikku menggabungkan volume stik dengan volume sumber dan volume utama Windows. Jika sumber dan output utama sama, Stikku membaca satu kontrol saja. Mute pada salah satu kontrol tersebut juga membisukan stream. Nada tes Bluetooth mengikuti slider stik.

Gunakan **Hentikan audio** untuk berhenti. Output DS4 dan volume dapat diubah saat audio aktif. Untuk pindah sumber Windows, hentikan lalu mulai lagi. Tombol **Save** menyimpan preferensi per stik. Jika memilih **Otomatis dari jack**, Stikku beralih ke headset ketika stik melaporkan jack terpasang. Nada baterai rendah bersifat opsional dan diputar ketika notifikasi baterai Stikku aktif serta audio stik sedang tidak digunakan.

Mikrofon DS4 V2 lewat USB dapat dipilih dari Pengaturan Suara Windows. Mikrofon Bluetooth belum didukung. Mode Output Windows menggunakan driver VB-CABLE terpisah. Streaming dengan beberapa stik dan pengujian jangka panjang masih perlu validasi fisik.

## Mengelola VB-CABLE

Di **Pengaturan → Cek kebutuhan**, Stikku menampilkan versi driver jika tersedia. Hentikan audio sebelum mengubah driver. **Update** membuka halaman resmi untuk memeriksa versi terbaru. Ikuti petunjuk penggantian driver dari vendor. **Uninstall** membuka daftar aplikasi Windows. Jika VB-CABLE tidak terdaftar, jalankan setup resmi sebagai administrator dan pilih **Remove Driver**. Restart setelah menghapus dan setelah memasang. Stikku memeriksa ulang status selama Pengaturan terbuka.

## Jika suara tidak terdengar

- **Bluetooth** — Pastikan audio berjalan di tab Audio, periksa mute dan volume Windows, lalu cocokkan nama output game dengan perangkat yang dipilih di Stikku. Coba **Cerminkan audio** untuk memeriksa jalur tanpa VB-CABLE.
- **USB** — Pilih **Tes speaker**. Jika tes berbunyi tetapi game diam, pilih **Wireless Controller** di game. Pastikan kanal kanan tidak dibisukan.
- **Dua stik** — Periksa tab stik yang aktif sebelum mengganti output. Jika stik terputus dan tidak tersambung ulang dalam 10 detik, mulai lagi secara manual.

## Alat uji

Alat ini mengirim nada sintetis singkat ke satu DS4 via Bluetooth. Jalankan dari root proyek dengan Stikku dan alat pengelola controller lain ditutup.

```powershell
go run ./tools/ds4audio probe
go run ./tools/ds4audio speaker
go run ./tools/ds4audio headset
go run ./tools/ds4audio stereo
```

Lepas headset saat menguji speaker. Pasang headset sebelum menjalankan tes jack, lalu pastikan nada pada tes stereo berbunyi di kiri dan kemudian di kanan. Volume bawaan adalah 10 (speaker 1–79, headset 1–20). Ubah volume dengan menambahkan `-volume 5` setelah nama tes. Tekan Ctrl+C untuk menghentikan tes.

Pesan bahwa Windows menerima paket HID hanya mengonfirmasi penulisan ke perangkat. Catat secara terpisah apakah nada terdengar dari output yang dipilih. Setelah tes, buka kembali Stikku dan periksa input, baterai, touchpad, lampu, dan getaran.

## Streaming audio Windows

```powershell
go run ./tools/ds4audio stream -volume 10 -duration 10s
```

Perintah ini menyalin audio dari output default Windows ke speaker DS4 lewat Bluetooth. Audio tetap terdengar di output Windows. Hapus `-duration` untuk streaming sampai Ctrl+C. Gunakan `-output headset` untuk mengarahkan suara ke jack Bluetooth pada stik yang mendukungnya. Jalur speaker sudah diuji dengan tiga nada sintetis dari Windows. Jalur jack Bluetooth masih eksperimental.

Alat menyimpan audio sementara dalam RAM. Jika output default berubah, streaming berhenti. Jalankan kembali perintah untuk memakai output baru. Setelah stik terputus, sambungkan kembali lewat Windows dan jalankan ulang perintah.

Untuk memeriksa endpoint virtual dari terminal:

```powershell
go run ./tools/ds4audio outputs
go run ./tools/ds4audio stream -cable '<ID dari outputs>' -volume 10 -duration 10s
```

## Speaker dan jack melalui USB

Pilih DS4 V2 di tab **Audio**, lalu pilih **Speaker internal**, **Headset 3,5 mm**, atau **Otomatis dari jack**. Tekan **Mulai audio**. VB-CABLE bersifat opsional untuk USB.

- **Output Windows → Otomatis** mengikuti output multimedia utama Windows. Saat VB-CABLE menjadi output utama, Stikku menyalin audionya ke USB. Jika perangkat lain dipilih, Stikku menggunakan jalur langsung Wireless Controller. Untuk game dengan output tersendiri, pilih sumber secara manual.
- **Output Windows → VB-CABLE** meneruskan audio dari kabel virtual yang dipilih ke stik meskipun output utama PC berbeda. Pilih **CABLE Input** yang sama di mixer game dan di Stikku. Speaker memutar kedua kanal dalam mono, headset tetap stereo. Pilihan perangkat VB-CABLE dipakai bersama mode Bluetooth.
- **Output Windows → Wireless Controller** memakai perangkat Wireless Controller secara langsung. Pilih perangkat tersebut di mixer game atau Windows. Namanya bisa diawali Speakers atau Headset Earphone. Slider aktif mengatur volume perangkat USB untuk semua aplikasi yang memakainya. Speaker hanya memutar kanal kanan.
- **Cerminkan audio** menyalin output multimedia atau komunikasi Windows ke stik. Pilih perangkat lain sebagai sumber agar audio tidak berulang. Stikku mencampur kedua kanal untuk speaker dan mempertahankan stereo untuk headset. Slider mengatur salinan suaranya.

**Perkuat speaker USB** bersifat opsional dan nonaktif secara bawaan. Turunkan volume sebelum mengaktifkannya. Selama sesi, Stikku menaikkan level speaker perangkat ke 79. Pada VB-CABLE dan pencerminan, penguat adaptif mengurangi frekuensi rendah, mengangkat bagian pelan hingga sekitar 12 dB, dan membatasi puncak sinyal sebelum menerapkan volume pilihan pengguna. Jalur langsung Wireless Controller hanya memakai pengaturan perangkat. Penguat tidak berlaku untuk headset atau nada tes. Turunkan volume bila suara pecah.

**Tes speaker** dan **Tes headset** hanya mengaktifkan jalur selama nada uji. **Hentikan audio** mengakhiri sesi Stikku dan mengembalikan jalur speaker ke jack. Pada mode langsung, Stikku mencoba memulihkan volume sebelumnya jika tidak ada perubahan manual di Windows. Game yang diarahkan ke Wireless Controller tetap menggunakan output tersebut. Pindahkan output game jika diperlukan.

Tekan **Save** agar preferensi tersimpan. Mode USB dan Bluetooth disimpan terpisah. Pilihan speaker atau headset, volume, sumber multimedia atau komunikasi, notifikasi, dan opsi melanjutkan audio dibagikan pada profil stik yang sama. Opsi sambung ulang berlaku untuk sesi aktif saat stik yang sama kembali ke slot yang sama dalam 10 detik.

## Tes jack melalui terminal

Untuk DS4 V2 (`054c:09cc`), hubungkan controller menggunakan kabel data USB dan buka **Settings → System → Sound**. Jika Windows menampilkan output **Wireless Controller**, pasang headset di jack DS4 dan jalankan `go run ./tools/ds4audio usb-headset`. Alat memilih endpoint controller secara langsung tanpa mengubah output default Windows. Untuk memeriksa mikrofon, pilih input terkait dan lihat meter level saat berbicara. Catat hasil setiap jalur. Alat `probe` mendeteksi antarmuka HID, sedangkan keberadaan endpoint audio diperiksa di Windows.

## Referensi implementasi

- Parameter SBC dan format report Bluetooth mengacu pada [DS4AudioStreamer](https://github.com/nefarius/DS4AudioStreamer).
- Encoder SBC pure Go berasal dari [tinygo-bluetooth-classic](https://github.com/wieoapps/tinygo-bluetooth-classic/tree/v0.1.0/sbc) dengan lisensi BSD-3-Clause.
- Dukungan audio USB menurut model tercatat di [dokumentasi DS4Windows](https://kanuan.github.io/DS4WSite/troubleshooting/audio-related/).

- Pemutaran USB memakai [go-wca](https://github.com/moutend/go-wca/tree/v0.3.0) untuk WASAPI.
- Mode laporan yang mempertahankan input dan bit deteksi jack mengacu pada [catatan protokol PadForge](https://padforge.org/docs/reference/controller-audio-internals/).
