# LACAK

Laporan Cepat Kondisi Wilayah adalah rancangan sistem untuk mengumpulkan laporan grup WhatsApp ke Google Sheets dan membantu operator merapikannya dengan Gemini.

Backend Go masih tahap awal: konfigurasi, migrasi SQLite, pairing WhatsApp, pilihan grup, penyimpanan kandidat laporan, dan sinkronisasi pesan sumber tersedia. Alur Gemini dan sinkronisasi revisi belum diimplementasikan.

## Alur yang disepakati

```text
Grup WhatsApp
    ↓ pesan baru dan riwayat yang tersedia
Backend Go LACAK + database privat
    ↑ pengambilan berkala lewat endpoint HTTPS
Google Apps Script
    ↓
Spreadsheet sumber
    ↓ dipilih oleh operator
Gemini web atau Gemini di Google Sheets
    ↓ hasil ditinjau operator
Spreadsheet hasil terpisah
```

Whatsmeow menerima pesan dari grup yang diizinkan dan menyimpannya di backend. Apps Script mengambil perubahan secara berkala dari endpoint backend dan memperbarui spreadsheet sumber. Operator meminta Gemini membaca sumber dan membantu menyusun hasil dalam spreadsheet terpisah.

LACAK tidak memanggil Gemini API, tidak membutuhkan GEMINI_API_KEY, dan tidak menggunakan n8n. Gemini tidak memanggil endpoint backend dalam alur ini. Sinkronisasi sumber tidak otomatis menjalankan Gemini atau memperbarui spreadsheet hasil.

## Batas yang perlu diuji

- Riwayat lama hanya diambil jika WhatsApp dan Whatsmeow menyediakannya untuk linked device. Tidak ada jaminan semua riwayat tersedia.
- Gemini web dan Gemini di Sheets memiliki kemampuan, akses file, wilayah, bahasa, dan batas penggunaan yang bisa berbeda. Uji akun Google AI Pro dan data sintetis sebelum memakai data warga.
- Google mendokumentasikan pembuatan dan penyuntingan sheet lewat Gemini di Sheets untuk akun yang memenuhi syarat. Uji apakah akun dapat memilih spreadsheet sumber dan menghasilkan isi yang dibutuhkan. Jika Gemini tidak membuat file terpisah langsung, operator membuat file hasil kosong terlebih dahulu.
- Gemini web tidak diasumsikan dapat membaca semua isi spreadsheet atau membuat file hasil secara langsung. Uji fitur yang tersedia pada akun; jika tidak tersedia, gunakan Gemini di Sheets bila didukung atau proses manual atas keputusan operator.
- Custom MCP Connected Apps bukan prasyarat alur ini. Tidak ada scraping antarmuka Gemini, penggunaan cookie, atau penggantian diam-diam ke Gemini API.

## Dokumen

1. [PRD.md](PRD.md): kebutuhan, kontrak sinkronisasi, struktur data, dan acceptance criteria.
2. [SECURITY.md](SECURITY.md): perlindungan data, endpoint, Apps Script, Sheets, dan operasi.

## Stack yang ditargetkan

| Komponen | Pilihan MVP |
|---|---|
| Backend | Go dan Whatsmeow, satu linked device dan satu instance |
| Database | SQLite persisten; database domain dan sesi WhatsApp terpisah |
| Sinkronisasi | Apps Script dengan trigger berkala dan `UrlFetchApp` |
| Spreadsheet | Satu spreadsheet sumber yang dikelola sinkronisasi; hasil terpisah dikelola operator |
| AI | Gemini web atau Gemini di Google Sheets, sesuai kemampuan akun |
| Dokumentasi | Storage privat persisten dan viewer terautentikasi |
| Akses backend | HTTPS dan autentikasi service-to-service untuk Apps Script |

Interval sinkronisasi ditetapkan admin dalam konfigurasi trigger. Apps Script mempunyai [kuota dan batas waktu](https://developers.google.com/apps-script/guides/services/quotas); ukur kebutuhan dan jangan mengasumsikan trigger berjalan tepat waktu.

## Struktur yang diusulkan

| Path | Tanggung jawab |
|---|---|
| cmd/lacak/ | CLI, startup dan shutdown |
| internal/config/ | Konfigurasi dan validasi |
| internal/whatsapp/ | Pairing, penerimaan pesan, identitas, riwayat yang tersedia dan media |
| internal/inbox/ | Kandidat laporan dan deduplikasi sumber |
| internal/reports/ | Model laporan, validasi dan revisi sumber |
| internal/httpapi/ | Endpoint sinkronisasi terautentikasi |
| internal/authz/ | Cakupan grup dan sinkronisasi yang direncanakan |
| internal/storage/ | Media privat dan viewer |
| internal/audit/ | Audit dan redaksi log |
| internal/repository/ | SQLite, transaksi dan log perubahan |
| apps-script/ | Pengambilan berkala dan proyeksi ke spreadsheet sumber |
| migrations/ | Migrasi database domain |
| configs/ | Contoh konfigurasi tanpa secret |
| testdata/ | Data sintetis dan skenario kegagalan |

## Konfigurasi utama

Buat contoh konfigurasi tanpa secret saat implementasi. Go tidak otomatis membaca `.env`.

| Variabel | Kegunaan |
|---|---|
| APP_ENV, APP_TIMEZONE | Lingkungan dan zona waktu, default Asia/Jakarta |
| HTTP_ADDR, PUBLIC_BASE_URL | Alamat server dan URL HTTPS yang dapat dijangkau Apps Script |
| APP_DB_PATH, WA_SESSION_DB_PATH | Database domain dan sesi terpisah di volume persisten |
| Grup berizin | Diatur melalui API owner dan disimpan dalam database domain; kosong berarti tidak ada grup dipilih |
| Cakupan sinkronisasi | Direncanakan; daftar grup kosong berarti default deny |
| OWNER_API_KEY | Kunci pemilik untuk seluruh endpoint `/v1`, termasuk pairing |
| SYNC_API_KEY | Kunci Apps Script yang hanya dapat membaca endpoint sinkronisasi |
| MEDIA_ROOT | Lokasi media privat |
| MAX_PHOTO_BYTES, MAX_VIDEO_BYTES | Default 20 MB/foto dan 50 MB/video |
| MAX_ATTACHMENTS_PER_REPORT | Default 10 |
| LOG_LEVEL | Level log tanpa isi chat atau secret |

Pemilik mengatur ID spreadsheet sumber dan jadwal trigger. Apps Script akan mengirim `Authorization: Bearer <SYNC_API_KEY>`; batasi akses editor script dan simpan kedua kunci secara privat, bukan di spreadsheet atau repository. HTTPS wajib untuk deployment remote.

## Persiapan dan operasi

1. Siapkan nomor WhatsApp khusus dan grup uji; beri tahu anggota mengenai pengumpulan dan penggunaan Gemini.
2. Siapkan spreadsheet sumber dan spreadsheet hasil terpisah dengan akses terbatas.
3. Implementasikan backend, endpoint HTTPS terautentikasi, Apps Script, dan skema sinkronisasi pada PRD.
4. Pair WhatsApp melalui endpoint ber-key pemilik dan pilih grup berizin. Atur trigger Apps Script saat fitur tersebut tersedia.
5. Uji sinkronisasi, restart, duplikasi, perubahan pesan, serta keterbatasan riwayat dengan data sintetis.
6. Uji pemilihan spreadsheet sumber dan pembuatan hasil di Gemini web dan Gemini di Sheets pada akun target. Operator memeriksa hasil sebelum digunakan.
7. Pantau koneksi WhatsApp, cursor, waktu sinkronisasi terakhir dan kesalahan. Backup database, sesi dan media secara konsisten dan uji restore.

Data sumber di Sheets adalah proyeksi; database backend menyimpan sumber yang diterima. Jangan menyortir fisik, menghapus, atau mengedit kolom kunci pada tab yang dikelola Apps Script. Gunakan filter views. File hasil Gemini bukan sumber kebenaran dan tidak ditulis kembali ke WhatsApp atau backend secara otomatis.

## Menjalankan fondasi backend

Butuh Go 1.26 atau lebih baru. Konfigurasi dibaca dari environment, bukan otomatis dari `.env`; lihat `.env.example`. Buat dua kunci acak berbeda, masing-masing 32 byte berformat base64url tanpa padding. Simpan secara privat, lalu atur `OWNER_API_KEY` dan `SYNC_API_KEY` di environment sebelum menjalankan server. Buat masing-masing kunci di terminal tepercaya dengan `openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n'; echo`. Jangan bagikan hasilnya.

Saat upgrade dari versi satu key, `SYNC_API_KEY` lama tetap dipakai untuk sinkronisasi. Tambahkan `OWNER_API_KEY` yang berbeda dan `WA_SESSION_DB_PATH` ke environment systemd sebelum restart. Session DB harus terpisah dari `APP_DB_PATH` dan berada pada volume persisten, misalnya `/var/lib/lacak/whatsapp.db`. Server tidak akan mulai jika salah satu key tidak valid atau keduanya sama.

Build untuk sistem yang menjalankan script:

```bash
./scripts/build.sh
```

Binary tersimpan di `bin/lacak`. Script tidak memasang binary ke lokasi systemd atau me-restart service.

```bash
./bin/lacak migrate
./bin/lacak serve
```

Server menerapkan migrasi saat startup dan menyediakan `GET /healthz` pada `127.0.0.1:8080` secara default. Setelah berhasil mendengarkan, log menampilkan `APP_ENV` serta alamat dan port server tanpa mencetak API key. Beberapa variabel konfigurasi lain dalam tabel di atas masih direncanakan. Untuk akses remote, tempatkan server di belakang TLS yang dikonfigurasi dengan benar; server ini belum menyediakan TLS.

## Pairing WhatsApp melalui API

Endpoint berikut memerlukan `Authorization: Bearer <OWNER_API_KEY>`:

| Method dan path | Fungsi |
|---|---|
| POST `/v1/whatsapp/pairing` | Memulai pairing; hanya satu sesi pairing aktif |
| GET `/v1/whatsapp/pairing` | Melihat status dan masa berlaku QR |
| GET `/v1/whatsapp/pairing/qr` | Mengambil QR sebagai gambar PNG |

`SYNC_API_KEY` tidak dapat mengakses endpoint WhatsApp. Key tersebut diizinkan untuk GET `/v1/sync/messages`, `/v1/sync/photos`, `/v1/sync/photos/{id}/content`, dan `/v1/sync/changes`; endpoint changes belum diimplementasikan. Semua respons `/v1` menggunakan `Cache-Control: no-store`; proxy juga tidak boleh menyimpan respons atau log header Authorization.

Contoh dari komputer tepercaya, dengan `BASE_URL` berupa endpoint HTTPS deployment:

```bash
read -rs -p "Owner API key: " OWNER_API_KEY; echo
BASE_URL=https://your-lacak-host
curl --fail-with-body -X POST -H "Authorization: Bearer $OWNER_API_KEY" "$BASE_URL/v1/whatsapp/pairing"
curl --fail-with-body -H "Authorization: Bearer $OWNER_API_KEY" "$BASE_URL/v1/whatsapp/pairing"
umask 077
curl --fail-with-body -H "Authorization: Bearer $OWNER_API_KEY" "$BASE_URL/v1/whatsapp/pairing/qr" -o pairing-qr.png
```

Tunggu sampai status `QR_READY` sebelum mengambil PNG, buka file tersebut secara privat, lalu scan melalui WhatsApp → Perangkat tertaut. QR berputar dan kedaluwarsa; ambil ulang jika diperlukan. Hapus file PNG setelah dipakai. Status `CONNECTED` menunjukkan koneksi terautentikasi. Jika pairing gagal atau status `LOGGED_OUT`, restart service sebelum mencoba pairing lagi. Sesi yang tersimpan digunakan kembali saat restart.

### Melepas WhatsApp

Gunakan `DELETE /v1/whatsapp/session` dengan `Authorization: Bearer <OWNER_API_KEY>`, tanpa body. WhatsApp harus berstatus `CONNECTED`. Endpoint menghapus semua pilihan grup terlebih dahulu, lalu meminta WhatsApp melepas linked device. Laporan yang sudah ada tidak dihapus.

Jika berhasil, respons `{"status":"unregistered","restart_required":true}`. Restart service sebelum melakukan pairing nomor lain. Endpoint ini tidak bisa dipakai dengan `SYNC_API_KEY`.

Jika penghapusan pilihan grup gagal, endpoint tidak mencoba melepas WhatsApp. Jika permintaan WhatsApp gagal atau timeout, respons menyatakan `unregister_outcome_unknown`: pilihan grup sudah dihapus, tetapi status linked device belum dapat dipastikan. Periksa Perangkat tertaut di WhatsApp dan restart service sebelum melanjutkan; jangan menganggap perangkat sudah terlepas.

## Memilih grup WhatsApp

Gunakan `Authorization: Bearer <OWNER_API_KEY>` untuk setiap request berikut:

1. `GET /v1/whatsapp/groups` menampilkan grup yang diikuti akun dengan `id` dan `name`. WhatsApp harus berstatus `CONNECTED`.
2. `POST /v1/whatsapp/groups/selected` dengan `Content-Type: application/json` dan body `{"group_id":"ID_GRUP_DARI_DAFTAR"}` menambahkan satu grup. Ulangi untuk grup lain. ID harus sesuai grup yang saat ini diikuti; mengirim ulang ID yang sama tidak membuat duplikat.
3. `GET /v1/whatsapp/groups/selected` menampilkan ID yang tersimpan, termasuk saat WhatsApp tidak terhubung.
4. `DELETE /v1/whatsapp/groups/selected/ID_GRUP` menghapus pilihan, tanpa menghapus grup WhatsApp atau pesan.

Pilihan disimpan di database domain dan tetap ada setelah restart. Daftar kosong berarti belum ada grup yang dipilih. Key Apps Script tidak dapat mengakses endpoint grup. Jika berganti akun WhatsApp, tinjau ulang pilihan grup.

## Mengambil kandidat laporan

Backend menyimpan pesan dari semua anggota grup yang dipilih jika mengandung judul `LAPORAN CEPAT KONDISI WILAYAH`, atau setidaknya tiga label berbeda dari format pada PRD. Deteksi ini sederhana dan bisa melewatkan laporan yang memakai format berbeda atau menangkap pesan lain yang cocok. Teks dan caption foto/video disimpan apa adanya, maksimal 20.000 karakter. Pesan sekali lihat dan edit tidak diproses. Pesan sementara yang cocok dapat tetap tersimpan setelah kedaluwarsa di WhatsApp; penghapusan di WhatsApp tidak otomatis menghapus salinan backend.

Nama profil (`sender_name`) diambil dari informasi pesan WhatsApp bila tersedia. Nama bisa kosong, berubah, atau tidak unik; bukan identitas yang digunakan untuk pencocokan. Nama pesan lama yang sudah tersimpan tetap kosong jika sebelumnya tidak tersedia.

### Foto laporan

Foto JPEG, PNG, atau WebP dari grup terpilih dipasangkan jika membalas laporan dari pengirim yang sama, atau jika terdapat tepat satu laporan dari pengirim yang sama pada grup tersebut dalam 10 menit sebelum waktu foto. Caption foto yang merupakan laporan terhubung ke dirinya sendiri. Jika beberapa laporan cocok, foto disimpan sebagai `UNASSIGNED` tanpa memilih laporan; pemeriksaan dan pemasangan manual belum tersedia. Foto tanpa kandidat laporan yang sudah tersimpan tidak diunduh. Pencocokan otomatis hanya mempertimbangkan laporan yang sudah diterima saat itu, sehingga laporan yang terlambat masuk dapat membuat hasil tidak cocok atau foto terlewat. Perbedaan identitas LID/nomor tanpa identitas alternatif juga dapat membuat foto terlewat. Gunakan reply langsung ke laporan dan periksa hasilnya.

Maksimum 20 MiB per foto dan 10 foto yang terhubung per laporan. Video belum diunduh. Foto disimpan di database domain dan disalin ke Drive oleh Apps Script; backup database mencakup foto. Data dan file sementara backend harus dilindungi, serta kapasitas disk dan log error harus dipantau. Gagal unduh atau validasi dicatat tanpa isi chat; pengiriman ulang terutama untuk riwayat tidak dijamin. WhatsApp tidak menjamin riwayat atau file media lama masih tersedia.

Pesan baru diproses saat backend terhubung. Riwayat yang dikirim WhatsApp setelah listener aktif juga dicoba, tetapi riwayat yang sudah lewat atau diterima sebelum grup dipilih tidak dijamin tersedia. Kegagalan penyimpanan dicatat tanpa isi chat; WhatsApp tidak menjamin pengiriman ulang riwayat yang gagal disimpan. Pantau log dan uji dengan pesan sintetis setelah deploy.

Satu pesan disimpan sekali berdasarkan akun, ID grup, dan ID pesan WhatsApp, termasuk saat event diulang atau server restart. Grup yang dihapus dari pilihan tidak lagi diproses atau ditampilkan, tetapi pesan yang sebelumnya disimpan tidak dihapus.

Di Bruno, gunakan `GET /v1/whatsapp/messages?limit=50` dengan header `Authorization: Bearer <OWNER_API_KEY>`. Respons memiliki `messages` (berisi `id`, `group_id`, `message_id`, `timestamp`, `text`, `sender_name`), `next_cursor`, dan `has_more`. Untuk halaman berikutnya gunakan `GET /v1/whatsapp/messages?limit=50&after=NEXT_CURSOR`, ulangi sampai `has_more` bernilai `false`. Batas `limit` adalah 1-100; default 50. Simpan `next_cursor` bila ingin mengambil pesan baru yang tersimpan kemudian. Jika grup dihapus lalu dipilih kembali, mulai lagi dari awal untuk melihat pesan lama grup tersebut yang mungkin berada sebelum cursor. Endpoint ini hanya untuk owner, bukan endpoint sinkronisasi Apps Script, dan tidak mencakup revisi atau penghapusan.

## Google Apps Script

Script ini menyalin kandidat pesan ke tab `LACAK_SUMBER` dan foto ke folder Drive serta tab `LACAK_FOTO`, bukan membuat laporan terstruktur atau memanggil Gemini. Deploy dan restart backend terbaru terlebih dahulu. Uji `GET /v1/sync/messages?limit=1` dan `GET /v1/sync/photos?limit=1` di Bruno memakai `Authorization: Bearer <SYNC_API_KEY>`.

1. Buka spreadsheet sumber yang aksesnya dibatasi, lalu **Extensions > Apps Script**. Salin isi [`apps-script/Code.gs`](apps-script/Code.gs) ke editor dan buat file script kedua berisi [`apps-script/Photos.gs`](apps-script/Photos.gs).
2. Pada **Project Settings**, aktifkan tampilan file manifest `appsscript.json`, lalu samakan isinya dengan [`apps-script/appsscript.json`](apps-script/appsscript.json). Simpan. Tambahkan layanan Google Sheets API dan Google Drive API melalui **Services > +**. Jika memakai Cloud project standar, aktifkan juga kedua API pada Cloud project tersebut. Izin Drive penuh diminta untuk mengunggah foto ke folder yang dipilih.
3. Di **Project Settings > Script Properties**, tambahkan:
   - `LACAK_BASE_URL`: URL HTTPS backend tanpa slash akhir atau path, misalnya `https://lacak.example`.
   - `LACAK_SYNC_API_KEY`: nilai `SYNC_API_KEY`, bukan owner key.
   - `LACAK_SPREADSHEET_ID`: ID pada URL spreadsheet, bagian di antara `/d/` dan `/edit`.
   - `LACAK_DRIVE_FOLDER_ID`: ID folder Google Drive tujuan pada URL `drive.google.com/drive/folders/ID_FOLDER`. Gunakan folder privat di My Drive yang aksesnya dibatasi; Shared Drive belum didukung. Izin folder menentukan siapa yang dapat melihat foto.
4. Pilih fungsi `sinkronkanLacak`, jalankan secara manual, dan berikan izin Google yang diminta. Periksa tab `LACAK_SUMBER` dan coba dengan laporan sintetis. Script project editor dapat membaca Script Properties, sehingga akses editor harus dibatasi.
5. Di **Triggers**, tambahkan trigger berbasis waktu untuk `sinkronkanLacak` sesuai kebutuhan. Periksa riwayat eksekusi setelah trigger berjalan.

Script memakai lock dan menulis nilai dengan Sheets API `RAW`, kemudian memverifikasi halaman sebelum menyimpan cursor. Foto memakai ID Drive yang ditetapkan sebelum upload dan diverifikasi dengan checksum, sehingga hasil upload yang belum pasti dapat diperiksa saat retry. Jika ID duplikat atau isi sumber diubah, sinkronisasi berhenti untuk rekonsiliasi. Jangan edit, hapus, urutkan fisik, atau tambahkan data ke tab `LACAK_SUMBER` dan `LACAK_FOTO`; gunakan filter view atau tab lain. Jangan jalankan salinan project lain pada tab yang sama.

Setelah satu putaran selesai, script mulai lagi dari awal pada putaran berikutnya agar pesan lama grup yang dipilih kembali dapat ditemukan. Ini memerlukan pembacaan ulang semua halaman dan bisa memakan waktu atau kuota saat data membesar. Bila satu eksekusi mencapai batas waktu internal, putaran dilanjutkan pada trigger berikutnya. Status waktu sukses dan waktu kesalahan terakhir tersedia di Script Properties sebagai `LACAK_LAST_SUCCESS` dan `LACAK_LAST_ERROR`.

Grup yang dihapus dari pilihan tidak lagi dikirim backend, **tetapi baris spreadsheet dan foto Drive yang sudah tersalin tidak otomatis dihapus**. Kelola salinannya secara manual sesuai kebutuhan privasi. Link Drive memerlukan akses folder/file; script tidak menjadikannya publik. Sinkronisasi ini tidak memproses edit, penghapusan, video, atau tombstone, dan bukan implementasi `/v1/sync/changes` di PRD.

Untuk memakai URL backend, spreadsheet, atau folder Drive lain, nonaktifkan trigger dan periksa bahwa tujuan baru aman. Hapus Script Properties `LACAK_BINDING`, `LACAK_FOLDER_BINDING`, `LACAK_CURSOR`, `LACAK_PHOTO_CURSOR`, dan `LACAK_PHASE`, lalu jalankan secara manual untuk bootstrap ulang. Rekonsiliasi dulu properti `LACAK_FILE_...` dari upload yang belum selesai; jangan menghapusnya tanpa memeriksa file Drive karena dapat membuat duplikat. Gunakan tab sumber kosong atau data sumber yang cocok; jangan menghapus cursor saat sinkronisasi berjalan.

Jalankan `go vet ./...`, `go test -race ./...`, `go build -o bin/lacak ./cmd/lacak`, dan `node --test apps-script/Code.test.js` untuk memeriksa backend dan logika Apps Script. Pengujian nyata di Google Sheets dan alur Gemini tetap diperlukan.

## Referensi

- [Apps Script web apps](https://developers.google.com/apps-script/guides/web)
- [Apps Script quotas](https://developers.google.com/apps-script/guides/services/quotas)
- [Gemini di Google Sheets](https://support.google.com/docs/answer/16959434?hl=en)
- [Connected Apps di Gemini](https://support.google.com/gemini/answer/13695044?hl=en)
- [Whatsmeow](https://github.com/tulir/whatsmeow)
