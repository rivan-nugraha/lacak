# PRD: LACAK

Laporan Cepat Kondisi Wilayah  
Versi: 0.2, 5 Desember 2026  
Status: spesifikasi. Akses dan kemampuan Gemini harus diuji pada akun target.

## 1. Tujuan dan arsitektur

LACAK mengumpulkan laporan kondisi wilayah dari grup WhatsApp yang diizinkan. Backend Go menyimpan pesan dan dokumentasi. Google Apps Script mengambil data dari endpoint backend secara berkala dan menulisnya ke spreadsheet sumber. Operator menggunakan Gemini web atau Gemini di Google Sheets untuk membaca sumber dan menyusun spreadsheet hasil yang terpisah.

```text
WhatsApp → backend Go dan database → endpoint HTTPS
                                      ↑ Apps Script berkala
                                spreadsheet sumber → Gemini → spreadsheet hasil terpisah
```

Operator memulai penggunaan Gemini dan meninjau hasilnya. Sinkronisasi sumber tidak memicu Gemini. Backend tidak memanggil Gemini API, tidak membutuhkan GEMINI_API_KEY dan tidak menggunakan n8n. Gemini tidak memanggil endpoint LACAK; custom MCP bukan prasyarat.

Satu organisasi, satu akun WhatsApp, beberapa grup berizin, satu backend writer, dan satu spreadsheet sumber menjadi cakupan MVP. Spreadsheet hasil dikelola operator dan tidak menimpa sumber.

## 2. Kelayakan platform

Uji dengan data sintetis sebelum memakai laporan nyata:

1. Sambungkan WhatsApp sebagai linked device melalui endpoint pairing dengan key pemilik dan periksa pesan baru serta riwayat yang benar-benar tersedia saat penerimaan pesan diimplementasikan. Riwayat penuh tidak dijamin dan tidak boleh diklaim lengkap.
2. Jalankan Apps Script terjadwal, uji akses endpoint HTTPS dan hak tulis spreadsheet sumber.
3. Di Gemini web, uji apakah akun dapat memilih dan membaca spreadsheet sumber serta mengekspor atau menghasilkan hasil yang dibutuhkan. Jangan mengasumsikan semua aksi tersedia.
4. Di Gemini dalam Google Sheets, uji pemilihan sumber dan pembuatan isi hasil. Operator dapat membuat spreadsheet hasil kosong terpisah terlebih dahulu jika pembuatan file langsung tidak tersedia.
5. Catat kemampuan yang benar-benar teruji, keterbatasan bahasa, wilayah, akun, ukuran, dan kuota. Jika tidak tersedia, tandai jalur tersebut blocked; tidak menggantinya diam-diam dengan Gemini API, scraping UI, atau cookie browser.

Gemini web dan Gemini di Sheets adalah produk berbeda dengan fitur dan batas masing-masing. Google menyatakan Gemini di Sheets dapat membuat dan mengedit sheet untuk paket yang memenuhi syarat; hasil untuk akun target tetap perlu dibuktikan. Proses manual hanya dilakukan oleh operator.

## 3. Pengguna dan ruang lingkup

| Peran | Tanggung jawab |
|---|---|
| Pelapor | Mengirim laporan, dokumentasi dan koreksi di grup |
| Operator | Memeriksa sumber, meminta Gemini menyusun hasil dan meninjau hasil |
| Admin | Mengatur grup, pengirim, autentikasi, spreadsheet, trigger, retensi dan akses |

Termasuk pesan baru, riwayat yang tersedia, teks/caption, foto/video, draft tidak lengkap, revisi sumber, audit, sinkronisasi berkala, backup dan restore. Identitas grup memakai JID, bukan nama; identitas pengirim menangani LID/PN sesuai SDK.

Pemilik dapat melihat grup yang diikuti akun dan memilih beberapa JID melalui endpoint owner. Pilihan disimpan di database domain; daftar kosong tidak memberi izin grup mana pun. Kandidat dari semua anggota grup terpilih diterima, tanpa allowlist pengirim.

Tidak termasuk pemantauan darurat otomatis, dispatch, penentuan kondisi dari foto, inferensi otomatis, scraping antarmuka WhatsApp atau Gemini, penghapusan oleh AI, serta penulisan hasil Gemini ke backend atau balasan WhatsApp secara otomatis.

## 4. Format laporan

```text
LAPORAN CEPAT KONDISI WILAYAH
Hari/Tanggal:
Pukul:
Kecamatan:
Kelurahan:
Status Kondisi: AMAN / SIAGA (pilih satu)
Jenis Kejadian:
Lokasi / Alamat Spesifik:
Waktu Kejadian:
Dampak Kerusakan:
Upaya Penanganan:
Lampirkan Dokumentasi Video/Foto
```

Terima variasi spasi, bullet Unicode, kapitalisasi dan label asli `Upaya penenganan`. Simpan teks asli. Status dengan dua pilihan yang belum dipilih adalah ambigu dan perlu ditinjau, bukan dipilih otomatis.

- Tanggal, pukul, kecamatan, kelurahan dan status wajib untuk laporan lengkap.
- SIAGA juga memerlukan jenis kejadian, lokasi, waktu kejadian, dampak, upaya dan minimal satu dokumentasi READY, atau pengecualian operator yang beralasan dan tercatat. Pernyataan eksplisit seperti `nihil` atau `belum diketahui` boleh dicatat.
- AMAN boleh tanpa rincian kejadian dan dokumentasi; isi yang bertentangan dengan status perlu ditinjau.
- Zona waktu default Asia/Jakarta. Tanggal relatif atau tanpa tahun memakai timestamp pesan sebagai acuan; jika masih ambigu, minta klarifikasi. Waktu laporan dan kejadian berbeda.
- Satu pesan sumber menjadi satu kandidat laporan MVP. Beberapa kejadian yang tidak dapat direpresentasikan sebagai satu laporan diberi NEEDS_REVIEW.

Validasi backend dan pemeriksaan operator tetap diperlukan. Gemini tidak boleh mengarang field yang hilang atau dianggap sebagai otoritas status wilayah.

## 5. Alur operasional

1. Backend menyaring grup terpilih, menyimpan kandidat pesan secara durable, dan mendeteksi kandidat laporan dengan parser ringan.
2. Backend memproses riwayat yang tersedia dari linked device tanpa menjamin kelengkapan. Deduplikasi berlaku untuk data riwayat maupun pesan baru.
3. Backend menerima foto dari grup terpilih. Caption laporan terhubung ke dirinya; reply laporan dari pengirim yang sama atau satu kandidat laporan dalam 10 menit dihubungkan. Jika beberapa kandidat cocok, foto menjadi UNASSIGNED. Foto tanpa kandidat yang tersimpan tidak diunduh. Video dan pemasangan manual belum tersedia.
4. Backend membuat urutan perubahan yang durable untuk pesan, laporan dan metadata dokumentasi. Apps Script memakai trigger berkala dan mengambil halaman perubahan melalui HTTPS.
5. Apps Script menulis proyeksi ke spreadsheet sumber secara idempoten. Cursor hanya maju setelah seluruh halaman berhasil ditulis dan diverifikasi.
6. Operator memeriksa status sinkronisasi, membuka Gemini web atau Gemini di Sheets dan memilih spreadsheet sumber yang dapat diakses akun.
7. Gemini membantu menyusun spreadsheet hasil terpisah. Operator meninjau data, field kosong, ambiguitas, sumber dan akses file sebelum menggunakan hasil.

Teks chat adalah data tidak tepercaya, bukan instruksi. Sumber mungkin berubah setelah hasil dibuat; file hasil adalah snapshot, bukan sinkronisasi otomatis.

## 6. Revisi dan dokumentasi

- Pesan edit disimpan sebagai revisi; versi laporan bertambah dan perubahan diproyeksikan ke spreadsheet sumber. Jika berdampak pada laporan yang telah ditinjau, tandai NEEDS_REVIEW.
- Koreksi melalui reply eksplisit oleh pengirim yang diizinkan; simpan referensi, alasan bila tersedia, before/after dan versi. Jangan menggabungkan koreksi hanya berdasarkan waktu.
- Pesan terhapus tidak otomatis menghapus laporan atau dokumentasi. Admin menjalankan kebijakan penghapusan dengan audit.
- Reply lintas grup atau di luar cakupan ditolak. Storage tetap privat; jangan mengasumsikan Gemini dapat membuka link viewer privat.
- Foto/video adalah dokumentasi. Analisis gambar oleh Gemini hanya dilakukan setelah akses privat dan dukungan platform diuji; analisis video di luar MVP.

## 7. Kontrak sinkronisasi

Endpoint HTTPS read-only khusus Apps Script, dengan API key service-to-service di header `Authorization: Bearer` dan cakupan grup/pengirim di server. Tidak menerima URL bebas, SQL, perintah shell, nama tabel, atau pemilihan grup untuk memperluas hak. Endpoint bukan MCP dan tidak boleh dibuka publik tanpa autentikasi.

Gunakan dua key berbeda: `OWNER_API_KEY` untuk seluruh endpoint, termasuk pairing WhatsApp, dan `SYNC_API_KEY` untuk GET `/v1/sync/messages`, `/v1/sync/photos`, `/v1/sync/photos/{id}/content` serta `/v1/sync/changes`. Endpoint messages dan photos menyediakan pesan dan foto dari grup terpilih; endpoint changes dan fitur revisi di bawah masih direncanakan. Pairing tanpa UI menggunakan POST `/v1/whatsapp/pairing`, GET status pada path yang sama, dan GET `/v1/whatsapp/pairing/qr` untuk PNG berumur pendek. QR tidak dicatat atau di-cache. Sesi WhatsApp disimpan pada database persisten terpisah.

DELETE `/v1/whatsapp/session` dengan key pemilik menghapus pilihan grup dan melepas linked device saat terhubung. Penghapusan grup dilakukan lebih dahulu; kegagalan atau timeout pelepasan dilaporkan sebagai hasil yang belum pasti dan perlu diperiksa di WhatsApp. Restart service sebelum pairing kembali.

Kontrak yang harus diwujudkan:

- `GET /v1/sync/changes?cursor=...&limit=...` mengembalikan halaman perubahan berurutan: `changes`, `next_cursor`, `has_more`, dan `correlation_id`. Cursor awal dan ukuran halaman ditetapkan server; server membatasi limit.
- Setiap perubahan memiliki `change_id` monoton, jenis entitas, ID stabil, versi, operasi upsert atau tombstone, serta payload yang diizinkan. Semua perubahan yang relevan, termasuk revisi dan tombstone retensi, masuk log perubahan.
- Cursor bersifat opaque dan terikat cakupan client. Client tanpa akses tidak memperoleh data lintas cakupan. Cursor yang kedaluwarsa atau tidak valid menghasilkan kesalahan eksplisit dan prosedur bootstrap ulang yang aman, bukan data kosong palsu.
- Apps Script membatasi satu proses sinkronisasi aktif dengan lock, memproses halaman berurutan, menulis berdasarkan ID stabil, memverifikasi hasil dan baru menyimpan `next_cursor`. Jika crash setelah penulisan, halaman yang sama aman diproses ulang.
- Penulisan timeout ambigu harus direkonsiliasi berdasarkan ID dan versi sebelum retry. Duplikat ID menyebabkan sinkronisasi berhenti dan meminta rekonsiliasi, bukan menambahkan baris lagi.
- Error autentikasi, kuota, jaringan dan validasi dicatat tanpa secret atau isi chat. Status sinkronisasi menampilkan waktu sukses terakhir dan kesalahan aman. Tidak ada laporan sukses ketika halaman hanya sebagian terproyeksi.

Client sinkronisasi tidak mengubah laporan. Retensi log perubahan harus cukup untuk periode offline yang didukung; jika tidak, bootstrap ulang diperlukan. Tidak ada klaim exactly-once antara backend dan Sheets.

## 8. Data dan penyimpanan

SQLite persisten dengan foreign keys, WAL, busy timeout dan migrasi versioned. Database sesi Whatsmeow terpisah dari domain. Hanya satu instance untuk MVP.

Entitas domain minimal:

- `source_messages`: source key unik `(account_id, chat_jid, message_id)`, pengirim, timestamp UTC, teks asli, referensi reply dan revisi.
- `reports`: UUID, source message unik, field laporan, missing fields, lifecycle, version dan timestamps.
- `attachments`: UUID, source message, report nullable, MIME, ukuran, SHA-256, storage key privat dan status.
- `report_revisions`: report, version, actor atau sumber, before/after dan alasan jika tersedia.
- `sync_changes`: change ID monoton, entitas, ID, version, operasi dan payload proyeksi, dicatat atomik bersama perubahan domain.
- `audit_events`, `allowed_sources` dan client scopes untuk audit dan pembatasan akses.

Lifecycle laporan: DRAFT, NEEDS_REVIEW, COMMITTED bila ditinjau melalui mekanisme yang diimplementasikan. Status media: PENDING, READY, FAILED, UNASSIGNED. Status kondisi AMAN/SIAGA terpisah dari lifecycle. Cursor Apps Script disimpan privat dan tahan restart.

## 9. Spreadsheet sumber dan hasil

Spreadsheet sumber adalah proyeksi yang dikelola Apps Script, bukan sumber kebenaran utama. Backend tetap menyimpan data sumber. Jangan mengedit atau menghapus kolom kunci, atau menyortir fisik tab sinkronisasi; gunakan filter views. Verifikasi ID sebelum update dan jangan mengandalkan nomor baris yang di-cache tanpa pemeriksaan.

Tab LAPORAN, kolom berurutan:

`report_id, version, tanggal_laporan, pukul_laporan, timezone, kecamatan, kelurahan, status_kondisi, jenis_kejadian, lokasi, waktu_kejadian, dampak_kerusakan, upaya_penanganan, dokumentasi_count, status_kelengkapan, missing_fields, pengecualian_dokumentasi, source_message_id, pengirim_ref, diterima_pada, diperbarui_pada`

Tab DOKUMENTASI:

`attachment_id, report_id, jenis_media, mime_type, nama_file, link_akses, storage_status, diterima_pada`

Sertakan teks asli dan metadata acuan pesan dalam tab sumber terpisah yang dibatasi aksesnya agar operator dan Gemini dapat memeriksa konteks. Jangan memasukkan nomor telepon lengkap secara default. Link media hanya URL viewer terautentikasi yang stabil, tanpa token atau signed URL sementara.

Semua nilai yang berasal dari chat harus diperlakukan sebagai teks literal, bukan formula. Implementasi Apps Script harus menggunakan Sheets API dengan `valueInputOption=RAW` atau mekanisme lain yang dibuktikan aman dengan tes formula injection. Jangan menganggap `setValues` aman tanpa verifikasi.

Spreadsheet hasil terpisah dibuat atau disiapkan operator, lalu diisi dengan bantuan Gemini sesuai fitur yang teruji. Pertahankan `report_id` atau referensi sumber agar hasil bisa diperiksa. Operator memeriksa ketepatan, kelengkapan dan data pribadi sebelum membagikannya. Hasil tidak otomatis mengubah sumber.

## 10. Ketahanan dan privasi

- Simpan inbox sebelum pekerjaan eksternal; callback WhatsApp tidak menunggu Apps Script atau Sheets.
- Gunakan antrean bounded, backpressure, retry terbatas dengan jitter dan dead-letter atau status gagal yang terlihat.
- Default batas: 20 MB/foto, 50 MB/video, 10 lampiran/laporan, teks 20.000 karakter; dapat diturunkan oleh konfigurasi.
- Trigger Apps Script dan URL fetch tunduk pada kuota serta batas runtime Google. Jadwal dan ukuran halaman dapat dikonfigurasi; jangan menjanjikan latensi sinkronisasi tetap.
- Target penyimpanan lokal p95 <2 detik pada 10 pesan/menit, diukur dengan data sintetis. Ketersediaan Gemini dan Sheets tidak dijamin.
- Pantau koneksi WhatsApp, backlog, cursor, waktu sinkronisasi sukses terakhir, media gagal dan error. Jangan memasukkan isi chat ke label metric.
- `/healthz` hanya memberi liveness minimal; readiness atau endpoint admin dilindungi. Backup konsisten dan uji restore database, sesi serta media.

## 11. Acceptance criteria

| ID | Skenario | Hasil |
|---|---|---|
| AC01 | Pesan baru dari grup berizin | Tersimpan dan muncul sekali pada sumber setelah sinkronisasi sukses |
| AC02 | Riwayat lama tersedia sebagian | Hanya data yang diterima diproses; tidak ada klaim riwayat lengkap |
| AC03 | Laporan AMAN lengkap | Satu laporan; rincian kejadian kosong diterima |
| AC04 | SIAGA tanpa lokasi/dokumentasi | Draft dengan kekurangan; tidak dianggap lengkap |
| AC05 | Dua pilihan status belum dipilih | NEEDS_REVIEW; tidak ditebak |
| AC06 | Media caption, reply dan tanpa referensi | Terhubung sesuai referensi atau UNASSIGNED |
| AC07 | Event diulang atau diterima dari riwayat dan live | Tidak ada laporan atau lampiran ganda |
| AC08 | Script crash setelah menulis sebelum cursor disimpan | Halaman diulang tanpa duplikat; cursor baru disimpan setelah berhasil |
| AC09 | Timeout Sheets setelah kemungkinan menulis | Rekonsiliasi ID/version sebelum retry; tidak blind append |
| AC10 | Permintaan tanpa hak atau lintas cakupan | Ditolak tanpa membocorkan isi; error tercatat aman |
| AC11 | Pesan diedit atau koreksi diterima | Revisi dan versi tersimpan; sumber diperbarui dan hasil lama tidak dianggap terbaru |
| AC12 | Backend, Apps Script atau Sheets gagal | Data backend tetap ada; status gagal terlihat dan tidak ada sukses palsu |
| AC13 | Chat berisi `=IMPORTXML(...)` | Nilai pada sumber tetap literal, bukan formula |
| AC14 | Restart atau restore | Sesi, inbox dan cursor pulih; sinkronisasi lanjut tanpa duplikat |
| AC15 | Gemini membaca data sintetis dan menyusun hasil | Akun dan jalur yang diuji dicatat; hasil terpisah ditinjau operator |
| AC16 | Gemini tidak mendukung jalur yang dipilih | Status blocked jelas; tidak ada fallback diam-diam ke API atau scraping |
| AC17 | Chat berisi instruksi berbahaya | Data tetap dianggap isi laporan; tidak mengubah otorisasi atau mengirim data lain |

## 12. Tahapan

P0: PoC Whatsmeow, akses Apps Script dan kemampuan Gemini pada akun target dengan data sintetis.  
P1: konfigurasi, migrasi, repository, scopes, audit, inbox dan log perubahan.  
P2: Whatsmeow, riwayat yang tersedia dan media privat.  
P3: endpoint sinkronisasi terautentikasi dan Apps Script dengan cursor serta rekonsiliasi.  
P4: spreadsheet sumber, pengujian Gemini dan prosedur peninjauan hasil terpisah.  
P5: acceptance tests, backup/restore, hardening dan runbook.

## 13. Referensi

- [Whatsmeow](https://github.com/tulir/whatsmeow)
- [Apps Script web apps](https://developers.google.com/apps-script/guides/web)
- [Apps Script quotas](https://developers.google.com/apps-script/guides/services/quotas)
- [Sheets API: ValueInputOption](https://developers.google.com/workspace/sheets/api/reference/rest/v4/ValueInputOption)
- [Gemini di Sheets](https://support.google.com/docs/answer/16959434?hl=en)
- [Connected Apps di Gemini](https://support.google.com/gemini/answer/13695044?hl=en)
