# Rencana Implementasi — Kasir dan Point of Sale

## Tujuan

Melengkapi POS agar dapat menangani pesanan manual dan QR, meja, pembayaran, koreksi transaksi, serta rekonsiliasi kasir. Transaksi yang telah dibayar tetap tersimpan; perubahan dilakukan lewat pembatalan atau refund dengan audit.

## Kondisi kode saat ini

Sudah tersedia checkout POS, self-order QR, CRUD meja dan QR, pengaturan metode pembayaran, gateway pembayaran, pembatalan/refund sale, serta buka/tutup shift dan ringkasan rekonsiliasi. Tes unit backend yang terkait lulus: `go test ./internal/sale ./internal/cashier ./internal/payment ./internal/table`.

Gap yang perlu ditutup:

- Pilihan dine-in/takeaway saat ini hanya berada di frontend dan struk; belum tersimpan sebagai atribut order. Checkout manual juga belum menerima meja.
- Tabel belum mendukung pindah meja, gabung order, atau split bill.
- Checkout POS langsung menerima satu metode pembayaran. Service charge dan aturan diskon yang dapat dikonfigurasi belum tersedia.
- Server menggunakan `unit_price` dan `tax_rate` dari request tanpa menjadikannya nilai otoritatif dari database/pengaturan toko.
- Alasan cancel/refund tidak diwajibkan atau disimpan. Refund belum menjalankan refund ke penyedia pembayaran.
- Shift belum mencatat kas masuk/keluar dan belum mempunyai proses review supervisor untuk selisih.

## Aturan yang harus dipertahankan

1. Semua data transaksi tetap dibatasi ke `store_id` pengguna terautentikasi.
2. Harga, pajak, service charge, diskon akhir, dan total dihitung ulang di server.
3. Perubahan stok, sale, pembayaran, refund, dan ledger terkait dilakukan atomik dalam transaksi database.
4. Sale `PAID` tidak dihapus atau diedit untuk mengoreksi histori. Koreksi dicatat sebagai cancel/refund.
5. Pindah/gabung/split hanya untuk order yang belum dibayar. Sale yang sudah dibayar dikoreksi melalui refund.
6. Alur QRIS baru dianggap lunas setelah status penyedia pembayaran diverifikasi oleh server.

## Tahapan implementasi

### Tahap 1 — Kunci perhitungan transaksi

- Jadikan harga jual produk/SKU di database sebagai sumber harga checkout. Jika perubahan harga manual memang dibutuhkan, batasi dengan permission tersendiri dan catat nilai awal, nilai baru, aktor, serta alasan.
- Ambil tarif pajak dan service charge dari pengaturan toko di server. Jangan menggunakan angka dari request sebagai dasar transaksi.
- Tambahkan pengaturan toko untuk service charge dan aturan diskon V1: diskon nominal atau persentase per order, batas nilai, serta apakah service charge dikenai pajak.
- Tolak harga, kuantitas, tarif, dan diskon negatif; batasi diskon agar tidak melebihi nilai yang dapat didiskon.
- Simpan snapshot harga, diskon, service charge, pajak, dan total pada sale/item agar perubahan pengaturan berikutnya tidak mengubah histori.

**Kriteria selesai:** request API yang mengubah `unit_price`/`tax_rate` tidak bisa mengubah harga atau pajak transaksi tanpa aturan yang sah; semua total dapat direproduksi dari snapshot tersimpan.

### Tahap 2 — Simpan kanal order dan dukung order meja manual

- Tambahkan `order_channel` pada sale, terpisah dari `order_source` yang sudah membedakan `CASHIER` dan `SELF_ORDER`. Nilai awal: `DINE_IN`, `TAKEAWAY`, `DELIVERY`, `OTHER`.
- Tambahkan kanal dan `table_id` pada API checkout manual. Untuk `DINE_IN`, validasi meja aktif dan berada di toko yang sama; kanal lain tidak wajib memakai meja.
- Gunakan kembali `sales`, `tables`, dan alur self-order yang ada; jangan membuat penyimpanan order paralel tanpa kebutuhan yang terbukti.
- Catat perubahan kanal/meja pada audit log, termasuk nilai sebelum dan sesudah.

**Kriteria selesai:** order manual dan QR menampilkan kanal/meja yang sama pada detail sale, daftar order, POS, dan struk.

### Tahap 3 — Operasi meja dan split bill

- Tambahkan operasi pindah meja, gabung order, dan split bill untuk order `PENDING`.
- Pindah meja memvalidasi toko dan status meja. Gabung/split menyimpan relasi asal agar riwayat dan audit dapat ditelusuri.
- Split bill memindahkan item atau kuantitas item ke tagihan terpisah, lalu menghitung ulang snapshot harga dan total di server.
- Jalankan tiap operasi dalam transaksi dan kunci order terkait untuk mencegah dua kasir mengubahnya bersamaan.
- Tolak operasi tersebut pada sale `PAID`, `CANCELLED`, atau `REFUNDED`.

**Kriteria selesai:** operasi meja tidak mengubah nilai transaksi yang telah dibayar dan tidak bisa memindahkan order lintas toko.

### Tahap 4 — Pembayaran dan refund yang dapat direkonsiliasi

- Pertahankan metode yang sudah ada: tunai, kartu, transfer, QRIS gateway, e-wallet, dan metode toko lainnya.
- Dukung beberapa tender dalam satu checkout dengan menyimpan setiap tender sebagai payment terpisah dalam transaksi checkout yang sama. Validasi jumlah total yang dibayar dan hitung kembalian tunai di server.
- Untuk QRIS, pertahankan alur gateway yang sudah ada. Tambahkan alur refund provider dan simpan status, nominal, metode, referensi provider, aktor, waktu, dan alasan refund.
- Untuk refund manual, simpan metode serta referensi bukti pembayaran. Jangan hanya mengubah status sale menjadi `REFUNDED`.
- Pastikan perhitungan refund campuran menggunakan nominal per metode. Jangan mengurangi seluruh `grand_total` dari kas tunai hanya karena salah satu tender sale menggunakan tunai.

**Kriteria selesai:** pembayaran dan refund dapat dicocokkan per metode, dan refund yang gagal di provider tidak ditampilkan sebagai selesai.

### Tahap 5 — Void/refund dengan alasan dan otorisasi

- Wajibkan alasan tidak kosong pada request dan dialog frontend untuk cancel/refund.
- Terus gunakan permission `sales.cancel` dan `sales.refund`; validasi permission dilakukan di backend.
- Simpan alasan, aktor, waktu, sale terkait, serta detail nominal/metode di audit trail. Gunakan event audit yang konsisten untuk perubahan finansial.
- Tetapkan transisi status: order belum dibayar dapat dibatalkan; sale dibayar dikoreksi melalui refund. Status terminal tidak dapat diproses ulang.
- Pertahankan endpoint kompatibilitas penghapusan payment, tetapi selalu tolak penghapusan permanen.

**Kriteria selesai:** setiap cancel/refund memiliki alasan dan aktor yang dapat ditinjau, dan tidak ada API yang menghapus transaksi/payment secara permanen.

### Tahap 6 — Kas masuk/keluar dan review selisih shift

- Tambahkan ledger kas masuk/keluar per shift dengan tipe, nominal positif, alasan, referensi, aktor, dan waktu. Ledger bersifat append-only.
- Hitung `expected_cash` di server dengan rumus:

  ```text
  opening_cash + cash_sales + cash_in - cash_out - cash_refund
  ```

- Saat tutup shift, simpan snapshot total per metode, kas aktual, selisih, dan waktu tutup dalam satu transaksi.
- Tambahkan status review selisih dan catatan supervisor, termasuk reviewer dan waktu review. Shift tanpa selisih tidak perlu menunggu review.
- Tampilkan ringkasan serta status review pada halaman kasir/admin.

**Kriteria selesai:** angka shift dapat ditelusuri sampai transaksi pembayaran/pergerakan kas dan selisih mempunyai tindak lanjut supervisor.

### Tahap 7 — Integrasi frontend, API, dokumentasi, dan verifikasi

- Perbarui komponen POS untuk kanal, meja, split bill, beberapa metode pembayaran, dan dialog alasan cancel/refund.
- Perbarui UI shift untuk kas masuk/keluar dan review selisih.
- Perbarui proto, generated Go, migrasi, Swagger, serta dokumentasi endpoint dan contoh request.
- Tambahkan tes unit untuk aturan harga, diskon, pajak, service charge, tender campuran, refund, dan transisi status.
- Tambahkan tes PostgreSQL untuk atomic checkout, split/merge/pindah meja, tenant isolation, refund, serta race antara checkout dan tutup shift.
- Jalankan tes frontend/build yang tersedia dan tes integrasi dengan `TEST_DATABASE_DSN` sebelum dinyatakan siap.

## Urutan prioritas

1. Tahap 1: otoritas harga dan perhitungan finansial.
2. Tahap 4–5: tender/refund yang akurat dan alasan koreksi.
3. Tahap 2–3: kanal, meja, pindah/gabung/split order.
4. Tahap 6: pergerakan kas dan review supervisor.
5. Tahap 7: penyelesaian UI, dokumentasi, dan verifikasi menyeluruh.

Urutan ini mendahulukan akurasi uang dan histori transaksi, kemudian melengkapi operasi restoran dan rekonsiliasi kas.

## Area kode utama

- Sale dan checkout: `internal/sale`, `internal/handler/sale.go`, `proto/sale/v1/sale.proto`, `fe/src/components/pos/`.
- Pembayaran dan gateway: `internal/payment`, `internal/payment/gateway`, `proto/payment/v1/payment.proto`.
- Meja dan self-order: `internal/table`, `internal/selforder`, `proto/table/v1/table.proto`, `proto/selforder/v1/selforder.proto`.
- Shift kasir: `internal/cashier`, `proto/cashier/v1/cashier.proto`, `fe/src/components/pos/PosShiftDialogs.vue`, `fe/src/components/admin/CashierPage.vue`.
- Pengaturan dan skema: `internal/settings`, `internal/database/gorm/models.go`, `db/migration/`, `docs/swagger-enhanced.json`.
