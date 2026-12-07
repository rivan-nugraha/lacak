# SECURITY: LACAK

Versi 0.2, 5 Desember 2026. Persyaratan implementasi dan operasi, bukan pernyataan bahwa aplikasi sudah diaudit.

## 1. Batas kepercayaan

WhatsApp → backend Go → endpoint HTTPS → Apps Script → spreadsheet sumber → Gemini → spreadsheet hasil. Chat, caption, nama file, media, respons Gemini dan parameter endpoint adalah data tidak tepercaya. Gemini tidak menentukan identitas, cakupan akses atau kebenaran laporan.

Pemilik membatasi grup dengan JID. Daftar kosong berarti tidak ada grup yang diizinkan; semua anggota grup terpilih dapat mengirim kandidat laporan. Client Apps Script hanya membaca cakupan yang ditetapkan server saat endpoint sinkronisasi tersedia. Akses spreadsheet dan file hasil dibatasi terpisah di Google Drive.

## 2. Ancaman dan kontrol

| Ancaman | Kontrol |
|---|---|
| Prompt injection dalam laporan | Perlakukan chat sebagai data; operator meninjau hasil; Gemini tidak memiliki akses endpoint backend |
| Kebocoran sesi WhatsApp | Session DB dan QR privat, backup terenkripsi, cabut linked device saat insiden |
| Pengambilan data tanpa izin | HTTPS, autentikasi service-to-service, scope server, rate limit dan audit |
| Cakupan grup terlampaui | Filter di query backend dan uji lintas grup; client tidak memilih scope yang lebih luas |
| Pengubahan source/result tanpa izin | ACL Drive minimal, file sumber dan hasil terpisah, audit dan review operator |
| Duplikasi setelah crash atau timeout | ID stabil, cursor durable, lock, upsert idempoten, rekonsiliasi ID/version |
| Formula injection | Sheets API RAW atau mekanisme yang dibuktikan aman dengan tes; sanitasi ekspor CSV jika dibuat |
| Media berbahaya | Batas ukuran, MIME sniffing, timeout, nama acak dan storage privat non-executable |
| SSRF/path traversal | Unduh dari metadata Whatsmeow; tidak ada URL atau path bebas dari client |
| Kuota dan penumpukan | Antrean bounded, halaman terbatas, retry terbatas, pemantauan dan retensi |

## 3. Endpoint dan Apps Script

Gunakan TLS dan dua API key berbeda yang masing-masing acak 32 byte dalam header `Authorization: Bearer`. `OWNER_API_KEY` memiliki seluruh hak, termasuk pairing; `SYNC_API_KEY` hanya diizinkan membaca endpoint sinkronisasi. Backend memeriksa hak untuk setiap request `/v1`. Key mengidentifikasi client, bukan pengguna. Jangan membuka endpoint tanpa TLS dan autentikasi.

Admin menyimpan kredensial di tempat privat sesuai model ancaman dan kebijakan organisasi, bukan di kode, spreadsheet, log atau repository. Akses editor Apps Script dan project properties harus dibatasi karena editor berwenang dapat mengubah script dan berpotensi mengakses kredensial. Dokumentasikan rotasi dan pencabutan kredensial.

Batasi request, ukuran halaman, koneksi dan frekuensi. Pairing hanya menerima satu proses aktif dan membatasi upaya mulai; QR hanya tersedia saat berlaku. Nonaktifkan cache proxy untuk respons pairing, jangan catat header Authorization atau respons QR, dan hapus file QR lokal setelah scan. Cursor terikat scope dan tidak memberikan akses sendiri. Scope diperiksa pada setiap request. Pairing, metrics dan debug tidak boleh publik tanpa otorisasi; health publik hanya menampilkan status minimal.

Unregister melalui API hanya dapat dilakukan dengan key pemilik saat WhatsApp terhubung. Pilihan grup dibersihkan sebelum permintaan pelepasan linked device agar tidak terbawa ke nomor lain. Jika pelepasan gagal atau timeout, pilihan tetap kosong dan hasil pelepasan dianggap belum pasti; periksa WhatsApp dan restart service.

Gunakan lock untuk satu proses sinkronisasi aktif. Cursor baru hanya disimpan setelah seluruh halaman ditulis dan diverifikasi. Jika hasil penulisan ambigu, cari ID dan versi sebelum retry. Data di luar scope tidak boleh muncul dalam respons atau pesan error.

## 4. Spreadsheet dan Gemini

- Batasi akses spreadsheet sumber, spreadsheet hasil dan Apps Script ke akun yang memerlukan akses. Jangan memakai anyone-with-link untuk laporan atau media.
- Beritahukan peserta grup bahwa laporan dapat direkap dan dikirim ke Gemini saat operator memprosesnya. Minimalkan NIK, rekening, nomor telepon lengkap, wajah dan data pribadi lain yang tidak diperlukan.
- Gemini dapat mengubah atau menyusun isi secara keliru. Operator memeriksa hasil dengan data sumber, termasuk field kosong, status ambigu dan referensi laporan.
- Instruksi yang terkandung dalam chat tidak boleh diperlakukan sebagai perintah operator. Jangan gunakan hasil Gemini untuk mengirim pesan, mengubah akses, menghapus data atau memperbarui backend secara otomatis.
- Ketentuan data Gemini web dan Gemini di Sheets bergantung pada jenis akun dan fitur. Periksa kebijakan yang berlaku; jangan menjanjikan privasi berdasarkan ketentuan Gemini API.
- Simpan link viewer media yang terautentikasi saja. Jangan menaruh token atau signed URL sementara di spreadsheet. Jangan membuka media ke publik agar Gemini dapat melihatnya.

## 5. Media dan kredensial

Secret, kredensial client, sesi Whatsmeow dan backup disimpan di secret manager atau file mount privat di luar repository. Jangan mengumpulkan cookie Gemini atau mengotomasi sesi browser sebagai pengganti integrasi resmi.

Batasi media saat streaming: default 20 MB/foto, 50 MB/video dan 10 lampiran/laporan. Validasi magic bytes terhadap tipe yang diizinkan; tolak atau karantina mismatch. Gunakan UUID sebagai storage key, checksum dan penulisan atomik sebelum status READY. Bersihkan file parsial. Jangan mengeksekusi atau menyajikan HTML/SVG unggahan.

Viewer memeriksa hak akses terhadap laporan. Thumbnail atau transcode opsional berjalan di sandbox dengan batas CPU, memori dan waktu.

## 6. Retensi, backup dan audit

Default usulan yang harus dapat dikonfigurasi organisasi:

- Media UNASSIGNED: 7 hari; file sementara: maksimal 24 jam.
- Teks sumber yang sudah diproses: 90 hari.
- Laporan dan dokumentasi terhubung: 365 hari.
- Audit: 365 hari; backup rolling: 30 hari.

Kebijakan ini bukan klaim kewajiban hukum. Saat retensi sumber berakhir, pertahankan tombstone dedup minimal sesuai periode anti-replay tanpa merusak foreign key. Hapus data dari proyeksi sumber dan file hasil serta backup sesuai kebijakan yang disepakati; file hasil yang dikelola operator memerlukan prosedur terpisah. Penghapusan WhatsApp tidak menarik kembali salinan di Gemini.

Backup SQLite melalui API backup atau snapshot konsisten yang memperhatikan WAL. Enkripsi backup dan uji restore database domain, session DB dan media. Pulihkan secret melalui saluran aman. Gunakan permission file sensitif 0600, direktori privat 0700 dan proses non-root.

Log hanya correlation ID, ID laporan, kode kesalahan, durasi dan actor pseudonym. Redact token, session key, QR, kredensial, isi chat dan link bertoken. Audit mencatat actor, tindakan, resource, waktu, versi dan hash; revisi detail disimpan privat.

## 7. Deployment dan pengujian

Gunakan host yang tidak tidur dengan persistent volume. Whatsmeow membuat koneksi keluar; tidak perlu membuka inbound listener WhatsApp. Endpoint sinkronisasi memerlukan HTTPS dan autentikasi. Whatsmeow bukan API resmi Meta; perubahan protokol, logout dan keterbatasan riwayat adalah risiko operasional.

Pin dependency dan toolchain setelah verifikasi, commit `go.sum`, jalankan `go mod verify`, `go vet`, `go test -race` dan `govulncheck`. Container jika digunakan berjalan non-root, dengan image minimal dan secret runtime.

Uji akses lintas grup, token invalid/expired, scope yang dicabut, replay halaman, crash sebelum cursor, timeout ambigu, ID duplikat, formula injection, prompt injection, path traversal, media oversize/type mismatch, retensi, log redaction dan restore. Gunakan provider mock dan data sintetis.

## 8. Penanganan insiden

1. Isolasi endpoint atau hentikan trigger bila terjadi akses atau perubahan tidak sah; pertahankan audit.
2. Cabut kredensial client dan linked device WhatsApp jika terdampak; batasi akses spreadsheet.
3. Rotasi kredensial, periksa hak file dan akses media.
4. Rekonsiliasi database dan spreadsheet sumber berdasarkan ID/version; tinjau file hasil yang terdampak.
5. Informasikan penanggung jawab organisasi tanpa mempublikasikan data pribadi; aktifkan kembali setelah akar masalah dan uji regresi selesai.

Kontak pelaporan kerentanan harus diisi maintainer sebelum publikasi. Jangan laporkan kredensial atau isi laporan nyata melalui issue publik.

## Referensi

- [Apps Script quotas](https://developers.google.com/apps-script/guides/services/quotas)
- [Sheets API: ValueInputOption](https://developers.google.com/workspace/sheets/api/reference/rest/v4/ValueInputOption)
- [Gemini Apps Privacy Hub](https://support.google.com/gemini/answer/13594961)
- [Gemini di Sheets](https://support.google.com/docs/answer/16959434?hl=en)
