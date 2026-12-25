# Rencana Fitur Manajemen Karyawan

> Status: backend dan UI dasar sudah diimplementasikan. Skema aktual memakai
> `employees`, `employee_schedules`, `employee_time_off_requests`,
> `employee_shift_swaps`, `employee_attendance_*`, `employee_compensation`,
> `employee_payroll_*`, dan `employee_performance_reviews`; lihat migrasi
> `000038` sampai `000040`. Implementasi tahap ini memakai PIN untuk absensi dan
> item payroll manual yang ditinjau operator. QR, kalkulasi pajak/BPJS/lembur
> otomatis, dan ekspor slip PDF belum termasuk.

## Tujuan

Menyediakan pengelolaan data karyawan per store, jadwal dan persetujuan shift, absensi, payroll, serta evaluasi. Implementasi mengikuti pola repo saat ini: gRPC + grpc-gateway, service, repository GORM, migrasi PostgreSQL, permission, activity log, dan dokumentasi Swagger.

## Temuan dan batas domain

- `users` adalah akun untuk autentikasi dan hak akses. `employees` menjadi profil hubungan kerja; satu karyawan boleh belum memiliki akun login, sehingga relasi `user_id` bersifat opsional. Akun karyawan memakai tabel `users` yang sama dengan admin, dengan role bawaan `employee`; akun dibuat di menu Pengguna lalu ditautkan ke profil karyawan.
- `cashier_shifts` mencatat sesi laci kas aktual. Jadwal kerja dan sesi absensi adalah domain berbeda; keduanya dapat menunjuk ke karyawan yang sama tanpa mengubah arti shift kasir.
- Semua tabel fitur ini harus memiliki `store_id`, indeks tenant, dan setiap operasi tenant harus memakai `store_id` dari klaim autentikasi, bukan nilai bebas dari request.
- Dokumen karyawan disimpan privat di object storage yang sudah tersedia. Database menyimpan metadata dan key, bukan isi dokumen atau URL publik.
- Nilai payroll memakai `NUMERIC` di PostgreSQL dan tipe decimal di Go; jangan memakai `float64` untuk perhitungan uang.

## Model data yang direncanakan

| Tabel | Peran dan data utama |
|---|---|
| `employees` | Profil, nomor karyawan, jabatan, kontak, status kerja, tanggal mulai/berakhir, `user_id` opsional. |
| `employee_documents` | Jenis dokumen, object key privat, metadata, tanggal berlaku/kedaluwarsa, uploader. |
| `shift_templates` | Pola jam kerja, durasi istirahat, label shift; mendukung shift lintas tengah malam. |
| `employee_shift_assignments` | Jadwal bertanggal untuk seorang karyawan, status draft/published, pembuat dan waktu perubahan. |
| `time_off_requests` | Permintaan hari libur/cuti, rentang tanggal, alasan, status dan approver. |
| `shift_swap_requests` | Permintaan tukar jadwal antara dua karyawan, persetujuan, dan jadwal hasil. |
| `attendance_sessions` | Check-in/out aktual, jadwal terkait jika ada, metode, waktu, status koreksi dan approver. |
| `attendance_credentials` | Kredensial absensi seperti PIN dalam bentuk hash; data rahasia tidak masuk response/log. |
| `employee_compensation` | Riwayat gaji dan komponen kompensasi dengan tanggal efektif. |
| `pay_periods`, `payroll_runs`, `payroll_items` | Periode, proses payroll dan snapshot setiap pendapatan/potongan. Run yang disetujui tidak dihitung ulang diam-diam. |
| `payslips` | Referensi slip untuk run dan karyawan; file dapat dibuat dari snapshot dan disimpan privat. |
| `performance_reviews` | Periode, rubric/indikator, skor, catatan, penilai, status dan acknowledgment karyawan. |

Status dan transisi harus eksplisit. Contoh payroll: `DRAFT → REVIEWED → APPROVED → PAID`; jadwal: `DRAFT → PUBLISHED`; pengajuan: `PENDING → APPROVED/REJECTED`. Perubahan setelah disetujui harus menghasilkan koreksi atau versi baru dengan audit trail.

## Urutan implementasi

### 0. Tetapkan keputusan produk dan aturan tenant

Konfirmasi sebelum migrasi:

1. Apakah profil karyawan boleh tanpa akun login? Rencana ini mengasumsikan boleh.
2. Bedakan hari istirahat rutin pada jadwal dari cuti/izin yang diajukan. Rencana ini memakai assignment jadwal dan `time_off_requests` terpisah.
3. Tentukan zona waktu per store untuk tanggal payroll, batas hari kerja, dan shift lintas tengah malam. Simpan timestamp sebagai UTC dan interpretasikan berdasarkan zona waktu store.
4. Pilih metode absensi awal (PIN, QR, atau keduanya), perangkat yang dipercaya, dan siapa yang boleh mengoreksi absensi.
5. Tetapkan siklus payroll, komponen gaji, kebijakan lembur, akses data, serta proses pemeriksaan aturan pajak dan BPJS oleh pihak payroll/akuntansi.

### 1. Data karyawan dan dokumen

- Tambahkan migration, model GORM, repository, service, handler/proto, registration ke server, dan permission untuk CRUD karyawan.
- Endpoint inti: create, get, list/filter/pagination, update, nonaktifkan/akhiri hubungan kerja, dan kelola metadata dokumen.
- Simpan `user_id` nullable dan pastikan akun karyawan tetap memakai sistem role yang ada. Jangan membuat salinan username/password pada profil karyawan.
- Implementasikan unggah/unduh dokumen privat melalui object storage; batasi jenis/ukuran, validasi store ownership, dan gunakan signed URL berumur pendek jika diperlukan.
- Tambahkan layar admin untuk daftar, detail, formulir, dan dokumen; semua aksi perubahan masuk activity log.

**Selesai bila:** data karyawan dapat dikelola dalam satu store, karyawan tanpa akun tetap valid, dokumen tidak dapat diakses lintas store, dan semua list memiliki pagination konsisten.

### 2. Jadwal, hari libur, pertukaran, dan absensi

- Buat shift template dan assignment tanggal tertentu; dukung hari istirahat dan jadwal yang melewati tengah malam.
- Tambahkan permintaan cuti/izin dan tukar shift dengan status persetujuan, aturan benturan jadwal, dan jejak siapa yang menyetujui.
- Catat check-in/out sebagai sesi terpisah dari shift kasir. Satu sesi tidak boleh memiliki check-in/out ganda; operasi berulang harus idempoten atau ditolak dengan error domain yang jelas.
- Untuk PIN, simpan hash, batasi percobaan, sediakan reset/rotasi, dan jangan pernah mengembalikan PIN.
- Untuk QR, gunakan token bertanda tangan dan berumur pendek; jangan menjadikan QR statis berisi identitas sebagai bukti absensi.
- Koreksi waktu absensi memerlukan alasan dan approver, serta tidak menghapus catatan awal.
- Hubungkan sesi absensi dengan assignment yang relevan. Overtime hanya dapat masuk payroll setelah ditinjau/disetujui.

**Selesai bila:** jadwal terbit dapat dilihat per karyawan/store, swap dan cuti memiliki alur persetujuan, absensi tervalidasi, koreksi dapat diaudit, dan race check-in tidak membuat sesi duplikat.

### 3. Evaluasi kinerja

- Buat evaluasi per periode dengan rubric/indikator yang terlihat oleh penilai dan karyawan yang berwenang.
- Hitung metrik faktual (jumlah hadir, terlambat, ketidakhadiran) dari jadwal terbit dan absensi yang telah disetujui; jelaskan definisi grace period dan data yang dikecualikan.
- Simpan penilaian subjektif terpisah dari metrik kehadiran. Catat penilai, waktu, revisi, dan acknowledgment karyawan.
- Batasi akses hasil evaluasi dengan permission tersendiri. Jangan gunakan skor evaluasi sebagai pemotong payroll otomatis.

**Selesai bila:** ringkasan kehadiran dapat ditelusuri ke sumbernya dan hasil review dapat dibaca/diubah hanya oleh role yang diizinkan.

### 4. Payroll dan slip gaji

- Mulai dari periode payroll, riwayat kompensasi efektif, komponen pendapatan/potongan, draft run, review, approval, dan snapshot slip.
- Ambil gaji pokok dari kompensasi yang berlaku pada periode; lembur berasal dari data absensi yang sudah disetujui; tunjangan dan potongan memiliki jenis, nilai, alasan/sumber, dan siapa yang memasukkannya.
- Simpan item payroll sebagai snapshot; setelah disetujui/paid, jangan mengubah hasil lama secara langsung. Buat adjustment run untuk koreksi.
- Batasi daftar payroll, detail gaji, dan unduh slip dengan permission khusus. Catat akses/perubahan sensitif ke activity log tanpa mencatat dokumen rahasia atau kredensial.
- Implementasikan kalkulasi otomatis pajak/iuran hanya setelah aturan, kategori pekerja, basis upah, batas, dan tanggal efektif disetujui ahli payroll/akuntansi. Simpan versi aturan dan hasil kalkulasi agar dapat diaudit; jangan menanam angka tarif sebagai konstanta permanen.

**Selesai bila:** payroll dapat direkonsiliasi per karyawan dan periode, item punya sumber yang jelas, run approved tidak berubah, serta slip dapat diakses secara privat.

### 5. API, UI, dan penguatan operasional

- Proto domain yang disarankan: `employee`, `schedule`, `attendance`, `payroll`, `evaluation`; REST gateway mengikuti `/api/v1/...` dan seluruh endpoint baru tercatat di `docs/swagger-enhanced.json`.
- Tambahkan permission, misalnya `employees.create/read/update/delete`, `schedules.create/read/update/delete/assign`, `attendance.read/check_in/check_out/correct`, `payroll.read/run/approve`, dan `evaluations.read/create/update`. Perluas katalog action permission untuk `check_in`, `check_out`, `correct`, `run`, dan `approve` jika belum tersedia.
- Untuk setiap service: validasi input, map error database melalui `apperror`, scope tenant di repository, dan gunakan transaksi GORM untuk perubahan multi-tabel.
- Tambahkan halaman admin sesuai modul dan hanya tampilkan tindakan yang diizinkan; data gaji dan dokumen tidak ikut response list umum.
- Tambahkan migrasi reversible, grpcurl/API examples, README, dan dokumentasi alur persetujuan.

## Pengujian minimum

- Regression test tenant isolation untuk setiap tabel dan endpoint baru.
- Unit test transisi status, benturan jadwal, shift lintas tengah malam, perhitungan keterlambatan, dan kalkulasi payroll.
- Integration test untuk persetujuan swap/cuti, check-in bersamaan, koreksi absensi, approval payroll, dan pembatasan dokumen.
- Uji payroll dengan nilai desimal, pembulatan yang ditentukan, kompensasi berubah di tengah periode, dan adjustment setelah approval.
- Verifikasi permission: cashier hanya melihat kebutuhan absensi/shift sendiri; akses data karyawan dan payroll tidak otomatis diberikan hanya karena role kasir.

## Risiko dan hal yang perlu diputuskan

- Payroll melibatkan aturan ketenagakerjaan, pajak, dan BPJS yang dapat berubah atau berbeda menurut kondisi pekerja. PP 35/2021 mencakup waktu kerja/lembur; PPh 21 dijalankan menurut PMK 168/2023; ketentuan BPJS memiliki komponen dan dasar yang perlu diverifikasi untuk kategori pekerja. Implementasi perhitungan harus merujuk aturan resmi terbaru serta mendapat validasi ahli, bukan mengasumsikan satu formula untuk semua store.
- Penentuan terlambat membutuhkan zona waktu store, toleransi, jadwal yang terbit, dan pengecualian yang disepakati.
- PIN mudah dibagikan dan QR statis mudah disalin; keputusan perangkat dan mitigasi kecurangan perlu ditetapkan sebelum metode absensi dipublikasikan.
- Dokumen identitas dan data gaji bersifat sensitif; retensi, akses, dan penghapusan harus ditentukan sebelum fitur dirilis.

## Rujukan regulasi untuk validasi payroll

- [PP Nomor 35 Tahun 2021 — JDIH BPK](https://peraturan.bpk.go.id/Details/161904/pp-no-35-tahun-2021)
- [Ketentuan PPh Pasal 21 — Direktorat Jenderal Pajak](https://pajak.go.id/id/siaran-pers/perhitungan-pph-21-lebih-mudah-berikut-ketentuannya)
- [Program pekerja penerima upah — BPJS Ketenagakerjaan](https://www.bpjsketenagakerjaan.go.id/landing-pages/pu)
