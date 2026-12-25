# Rencana Pengembangan Self Order QR Meja

Status: Draft rencana implementasi  
Tanggal: 25 Desember 2026  
Ruang lingkup: menyempurnakan self-order dine-in yang sudah ada di POS.

## 1. Tujuan

Pelanggan memindai QR unik di meja, melihat menu toko tersebut, memilih varian dan kustomisasi, mengirim pesanan, membayar melalui kanal yang tersedia, lalu memantau statusnya. Pelanggan juga dapat mengirim pesanan tambahan ke meja yang sama tanpa mengubah pesanan yang sudah dikirim.

Implementasi akan memperluas fitur self-order saat ini. Tidak membuat aplikasi atau jalur pemesanan kedua.

## 2. Kondisi fitur di repository

Fondasi berikut sudah tersedia:

- QR token unik per meja, manajemen meja per toko, dan halaman pelanggan `/o`.
- Resolusi toko dan meja dari QR di server. Endpoint publik tidak menerima `store_id` dari pelanggan.
- Menu publik berisi kategori, nama, deskripsi, gambar, SKU/varian, harga, serta indikator tersedia.
- Keranjang dan submit pesanan menjadi sale `PENDING`; stok dikunci dan transaksi inventory dicatat.
- Catatan berlaku untuk seluruh pesanan dan nama pelanggan bersifat opsional.
- Pelanggan dapat melihat status, memilih pembayaran di kasir, atau memakai QRIS/Midtrans bila tersedia.
- POS menerima event pesanan self-order dan memiliki inbox pesanan.
- Status dapur/pemenuhan terpisah dari status pembayaran.

Referensi implementasi saat ini: [dokumen Self Order](/Users/admin/Project/apiPos/docs/pos-self-order.md), [proto self-order](/Users/admin/Project/apiPos/proto/selforder/v1/selforder.proto), [service self-order](/Users/admin/Project/apiPos/internal/selforder/service.go), [service frontend](/Users/admin/Project/apiPos/fe/src/services/selforder.ts), dan [halaman menu pelanggan](/Users/admin/Project/apiPos/fe/src/components/selforder/SelfOrderMenu.vue).

Kekurangan utama terhadap kebutuhan baru:

1. Pilihan kustomisasi belum mencakup grup opsi seperti topping, gula, atau es.
2. Catatan saat ini berada di sale, belum per baris item.
3. Belum ada konfigurasi opsi produk yang dapat dikelola admin.
4. Pesanan tambahan belum memiliki alur sesi yang jelas untuk menghubungkan beberapa sale dari meja yang sama.
5. UI pembayaran publik saat ini mengenal bayar di kasir dan QRIS; daftar kanal harus mengikuti konfigurasi toko serta kemampuan gateway yang benar-benar aktif.

## 3. Keputusan desain yang diusulkan

Keputusan berikut menjadi dasar estimasi dan implementasi. Perubahan keputusan bisa mengubah skema atau cakupan.

| Area | Keputusan usulan |
|---|---|
| Jenis pemesanan | Tetap dine-in melalui QR per meja. |
| Ukuran/varian | Gunakan `ProductSKU` yang sudah ada. Jangan membuat opsi ukuran kedua yang duplikat. |
| Kustomisasi | Gunakan grup opsi produk untuk pilihan seperti topping, level gula, dan level es. Satu grup dapat memilih satu atau beberapa opsi. |
| Harga | Harga SKU dan tambahan harga opsi ditentukan server. Klien hanya mengirim ID pilihan. |
| Catatan | Tambahkan catatan per item. Catatan sale yang ada tetap tersedia untuk catatan umum. |
| Stok topping | MVP mencatat pilihan dan harga topping, tetapi tidak mengurangi stok topping secara terpisah. Jika stok topping wajib dilacak, opsi perlu ditautkan ke SKU bahan/recipe dan masuk ke alur inventory. |
| Pesanan tambahan | Buat sale baru untuk setiap submit tambahan, hubungkan ke grup/sesi meja, dan jangan mengubah sale terdahulu. Pembayaran dan status tetap per sale. |
| Pembayaran | Tampilkan kanal aktif yang sudah dikonfigurasi dan memiliki jalur pemrosesan. Jangan menampilkan kanal yang belum didukung atau gateway yang belum siap. |
| Kompatibilitas | Request tanpa kustomisasi tetap valid agar klien lama dan produk tanpa grup opsi tetap dapat memesan. |
| Identitas tenant | Tetap ditentukan server dari table token. ID grup/opsi dari klien harus divalidasi terhadap produk dan store hasil resolusi token. |

## 4. Alur pengguna yang dituju

### 4.1 Pesanan pertama

1. Pelanggan scan QR meja.
2. Server memvalidasi token, status meja, status toko, dan pengaturan self-order.
3. Halaman menampilkan nama toko dan meja, menu, foto, kategori, harga, varian, opsi, serta ketersediaan.
4. Pelanggan membuka produk dan memilih SKU/ukuran serta opsi yang diminta.
5. Pelanggan menambahkan catatan khusus untuk item bila perlu.
6. Keranjang menampilkan harga dasar, tambahan harga opsi, jumlah, catatan, subtotal, pajak/service charge, dan total.
7. Pelanggan mengonfirmasi. Server mengulang validasi produk, pilihan, harga, stok, dan toko di dalam transaksi database.
8. Sale dibuat `PENDING`; item beserta snapshot kustomisasi tersimpan; stok dan inventory transaction diperbarui secara atomik.
9. POS menerima event pesanan baru. Pelanggan melihat nomor meja, nomor pesanan, dan status.
10. Pelanggan memilih kanal pembayaran yang tersedia. Status berubah setelah kasir atau gateway mengonfirmasi pembayaran.

### 4.2 Pesanan tambahan

1. Dari halaman status pesanan, pelanggan memilih **Tambah pesanan**.
2. Halaman tetap memakai table token dari QR dan mengirim token pesanan sebelumnya sebagai identitas sesi.
3. Server memastikan token sebelumnya milik meja yang sama dan masih dapat dipakai sebagai referensi sesi.
4. Pesanan tambahan dibuat sebagai sale baru dengan `order_group_id` yang sama. Item dan stok diproses seperti pesanan pertama.
5. POS menerima event baru. Status dan pembayaran pesanan tambahan tidak menimpa data pesanan sebelumnya.

Jika pelanggan membuka ulang QR tanpa token pesanan sebelumnya, sistem memperlakukannya sebagai sesi baru. Tidak ada perubahan pada pesanan historis.

## 5. Model data

### 5.1 Grup opsi produk

Tambahkan tabel `product_option_groups`:

| Kolom | Fungsi |
|---|---|
| `id` UUID | Primary key. |
| `store_id` UUID | Batas tenant dan indeks tenant. |
| `product_id` UUID | Produk pemilik grup. |
| `name` | Contoh: Topping, Level gula, Level es. |
| `selection_mode` | `SINGLE` atau `MULTIPLE`. |
| `is_required` | Menentukan apakah pelanggan wajib memilih. |
| `min_select` / `max_select` | Batas jumlah opsi yang dapat dipilih. |
| `sort_order` | Urutan tampil. |
| `is_active` | Mengaktifkan/nonaktifkan grup. |
| `created_at` / `updated_at` | Timestamp. |

Tambahkan tabel `product_options`:

| Kolom | Fungsi |
|---|---|
| `id` UUID | Primary key. |
| `store_id` UUID | Batas tenant dan indeks tenant. |
| `option_group_id` UUID | Grup pemilik opsi. |
| `name` | Contoh: Keju, 50% gula, tanpa es. |
| `price_delta` numeric | Tambahan/pengurang harga per unit; server menjadi sumber nilai. |
| `sort_order` | Urutan tampil. |
| `is_active` | Mengaktifkan/nonaktifkan opsi. |
| `created_at` / `updated_at` | Timestamp. |

Aturan database dan service:

- Foreign key opsi dan grup memakai kebijakan delete yang menjaga histori sale.
- Opsi/grup yang sudah dipakai transaksi historis dinonaktifkan atau dihapus secara soft-delete; histori sale tidak ikut berubah.
- Tabel tenant-scoped memiliki `store_id` dan indeksnya.
- Harga opsi bernilai numerik dan hanya boleh diperbarui oleh user berizin dari store pemilik produk.
- Validasi `min_select`, `max_select`, dan `selection_mode` dilakukan pada service. Database tetap memasang check constraint untuk nilai yang dapat dicek lokal.

### 5.2 Snapshot kustomisasi sale item

Tambahkan ke `sale_items`:

- `customizations JSONB NOT NULL DEFAULT '[]'`: snapshot ID, nama grup, nama opsi, dan harga delta saat transaksi dibuat.
- `notes TEXT NULL`: catatan khusus untuk item.

`sale_items.unit_price` menyimpan harga akhir per unit, yaitu harga SKU ditambah seluruh `price_delta` yang dipilih. `subtotal` tetap mengikuti rumus harga akhir dikali kuantitas dikurangi diskon item bila berlaku.

Contoh snapshot:

```json
[
  {
    "group_id": "uuid",
    "group_name": "Topping",
    "option_id": "uuid",
    "option_name": "Keju",
    "price_delta": 5000
  },
  {
    "group_id": "uuid",
    "group_name": "Level gula",
    "option_id": "uuid",
    "option_name": "50%",
    "price_delta": 0
  }
]
```

Snapshot dipakai untuk tampilan POS, nota dapur, struk, laporan, dan histori. Perubahan nama/harga katalog sesudah transaksi tidak mengubah sale lama.

### 5.3 Hubungan pesanan tambahan

`sales.order_group_id` dan `sales.parent_sale_id` sudah tersedia. Rencana memakai `order_group_id` untuk mengelompokkan sale yang dikirim dari sesi meja yang sama. `parent_sale_id` diisi hanya bila dibutuhkan oleh kontrak alur yang ada; jangan mengubah semantik merge/split sale yang sudah dipakai POS.

Tambahkan `self_order_request_id UUID NULL` pada `sales` untuk idempotensi submit publik. Buat unique index parsial per store pada request ID yang tidak null. Klien membuat ID sekali saat pelanggan menekan konfirmasi dan memakai ID yang sama jika request diulang akibat timeout.

## 6. API dan service

### 6.1 API konfigurasi opsi oleh admin

Perluas ProductService yang sudah ada dengan operasi pengelolaan konfigurasi grup opsi:

- `GetProductOptionGroups(product_id)` — membaca grup dan opsi untuk produk pada store dari claims.
- `ReplaceProductOptionGroups(product_id, groups[])` — mengganti konfigurasi satu produk secara atomik.

HTTP mapping yang disarankan:

```text
GET /api/v1/products/{product_id}/option-groups
PUT /api/v1/products/{product_id}/option-groups
```

Validasi service:

- Produk harus ada di store user.
- Nama grup/opsi tidak kosong dan batas pilihan valid.
- `SINGLE` maksimum satu pilihan; `MULTIPLE` mengikuti min/max.
- ID opsi yang diperbarui harus berasal dari grup dan produk yang sama.
- Replace dilakukan dalam transaksi; grup/opsi yang dipakai histori tidak dihapus secara destruktif.

### 6.2 API menu dan pesanan publik

Perluas `GetPublicMenu` agar setiap produk membawa grup opsi aktif dan opsi aktif. Hanya field aman yang dikirim: label, mode pilihan, jumlah minimum/maksimum, harga tambahan, dan ketersediaan. Jangan mengirim harga modal, stok mentah, QR token, atau data internal.

Perluas `OrderItem` dengan:

- `option_ids[]` untuk opsi terpilih.
- `notes` untuk catatan per item.

Perluas `CreatePublicOrderRequest` dengan:

- `request_id` untuk idempotensi submit.
- `parent_order_token` opsional untuk menghubungkan pesanan tambahan ke sesi yang sama.

Perluas response status/receipt agar pelanggan dapat melihat item, pilihan, catatan, meja, serta status masing-masing sale. Nilai sensitif tetap tidak dikembalikan.

Service submit wajib:

1. Resolve table token dan store di server.
2. Validasi item tidak kosong, kuantitas positif, produk/SKU aktif, dan seluruh record milik store yang sama.
3. Ambil grup dan opsi dari database; validasi pilihan wajib, jumlah pilihan, opsi duplikat, serta status aktif.
4. Hitung harga SKU, modifier, pajak, service charge, dan total di server.
5. Lock SKU/stock yang diperlukan, validasi stok terkini, simpan sale/item/snapshot, dan catat inventory transaction dalam satu transaksi GORM.
6. Kembalikan sale yang sudah ada jika `request_id` sama dikirim ulang untuk store yang sama.
7. Publish event self-order setelah commit. Event memuat store, meja, sale, status, dan total yang aman untuk inbox POS.

### 6.3 Kanal pembayaran

- Menu/resolve table mengirim daftar metode publik yang benar-benar tersedia untuk store.
- Daftar disusun dari konfigurasi metode toko dan status gateway yang aktif.
- Bayar di kasir tetap ditampilkan sesuai kebijakan self-order toko.
- QRIS/Midtrans tetap mengikuti status konfigurasi dan pemeriksaan gateway yang ada.
- Metode lain hanya ditampilkan jika backend mempunyai jalur checkout dan konfirmasi yang terimplementasi. Mengaktifkan label metode saja tidak cukup untuk menerima pembayaran.
- Rahasia gateway, token provider, dan kredensial tidak pernah dikirim ke browser.
- Pemilihan channel tidak mengubah aturan bahwa sale baru berstatus lunas setelah konfirmasi tepercaya.

## 7. Frontend

### 7.1 Admin produk

Di editor produk yang ada, tambahkan bagian **Opsi pesanan**:

- Buat/edit/nonaktifkan grup opsi.
- Atur mode satu atau banyak pilihan, wajib/opsional, batas pilihan, dan urutan.
- Tambah/edit/nonaktifkan opsi dan harga tambahan.
- Preview aturan pilihan agar admin dapat melihat apakah grup valid sebelum menyimpan.
- Gunakan permission produk yang sudah ada; tidak perlu role/permission baru jika `products.update` sudah mencakup konfigurasi produk.

### 7.2 Halaman pelanggan

Perluas `SelfOrderMenu.vue` dan `SelfOrderCartPanel.vue`:

- Detail produk muncul sebagai modal/sheet yang nyaman di mobile.
- Pelanggan harus memilih SKU/ukuran dan memenuhi aturan setiap grup wajib sebelum menambahkan item.
- Produk/opsi tidak tersedia tidak dapat ditambahkan.
- Catatan disimpan per baris item. Catatan umum pesanan tetap opsional.
- Identitas baris keranjang mencakup product, SKU, dan ID opsi yang dipilih. Item dengan pilihan berbeda tidak digabung hanya karena SKU sama.
- Ringkasan item menampilkan opsi, catatan, harga dasar, tambahan harga, kuantitas, dan subtotal.
- Tombol konfirmasi tidak aktif saat request sedang berjalan; retry memakai `request_id` yang sama.
- Halaman status menampilkan meja, item, status pembayaran, status dapur, dan tombol **Tambah pesanan**.
- Kanal pembayaran dirender dari response API, bukan daftar hard-coded di komponen.

### 7.3 POS dan dapur

- Inbox POS menampilkan opsi dan catatan per item, selain catatan umum.
- Nota dapur mencetak pilihan dan catatan item dengan format ringkas dan terbaca.
- Receipt menampilkan kustomisasi yang relevan dan mempertahankan harga final per unit.
- Event tambahan harus muncul sebagai sale/order baru; status lama tidak ditimpa.
- Notifikasi suara yang ada tetap memakai event self-order yang sama.

## 8. Keamanan, isolasi tenant, dan konsistensi

- Semua endpoint publik tetap menggunakan table token sebagai satu-satunya resolver tenant.
- Semua query konfigurasi opsi memakai `store_id` dan product ID hasil validasi server.
- Pelanggan tidak pernah dapat mengirim harga final, harga modifier tepercaya, store ID, atau table ID sebagai sumber otoritatif.
- `option_ids` harus valid untuk product dalam order dan store hasil resolusi QR.
- Token order hanya memberi akses ke order terkait; `parent_order_token` harus cocok dengan meja yang sama.
- Batasi jumlah item, jumlah opsi per item, ukuran catatan, dan payload request.
- Pertahankan rate limit endpoint publik yang sudah ada.
- Jangan tulis table token atau order token ke log aplikasi. Log error memakai ID internal yang aman bila diperlukan.
- Kesalahan DB dipetakan melalui `apperror`; detail SQL tidak dikirim ke pelanggan.
- Perubahan opsi yang dilakukan bersamaan dengan submit tidak boleh mengubah harga transaksi setelah server menyelesaikan validasi/lock dalam transaksi.

## 9. Rencana implementasi bertahap

### Tahap 0 — Kontrak dan keputusan

**Pekerjaan**

- Sepakati aturan grup wajib/opsional, min/max, dan harga delta.
- Sepakati batas stok topping: tidak dilacak di MVP atau harus memakai SKU/recipe.
- Sepakati apakah pelanggan boleh menambah order saat sale sebelumnya masih `PENDING` atau hanya setelah diterima/lunas.
- Inventarisasi kanal pembayaran Lénne yang benar-benar didukung backend.
- Tetapkan format response status/receipt untuk pilihan dan catatan per item.

**Hasil**: keputusan desain di §3 dikonfirmasi, atau dokumen diperbarui sebelum migrasi dibuat.

### Tahap 1 — Database dan konfigurasi produk

**Pekerjaan**

- Buat migrasi berikutnya setelah `000040` untuk tabel grup/opsi, kolom kustomisasi dan catatan item, serta request ID idempotensi.
- Tambahkan model GORM dan constraint/index.
- Tambahkan repository GORM untuk membaca dan mengganti grup opsi secara transaksional.
- Tambahkan ProductService API untuk get/replace grup opsi.
- Tambahkan editor opsi di UI produk.

**Keluar tahap jika**: admin dapat menyimpan konfigurasi valid, tenant lain tidak dapat membaca/mengubahnya, dan produk lama tetap berfungsi tanpa opsi.

### Tahap 2 — Menu publik dan kustomisasi keranjang

**Pekerjaan**

- Perluas proto/menu response dan generated code dengan grup opsi.
- Muat semua grup/opsi untuk daftar produk secara batch agar tidak membuat query N+1.
- Tambahkan UI detail produk, aturan pilihan, catatan item, dan kalkulasi preview.
- Perluas tipe TS dan normalisasi data di service frontend.

**Keluar tahap jika**: pelanggan dapat memilih opsi yang valid dan melihat total item yang konsisten dengan harga server.

### Tahap 3 — Submit, idempotensi, dan histori item

**Pekerjaan**

- Perluas request public order dengan pilihan, catatan item, dan `request_id`.
- Validasi dan kalkulasi harga ulang di service self-order.
- Simpan snapshot pilihan bersama sale item serta buat inventory transaction secara atomik.
- Tangani retry dengan request ID yang sama tanpa membuat sale atau pengurangan stok kedua.
- Perluas status/receipt response agar item dan kustomisasi tampil setelah submit.
- Tambahkan pilihan/catatan pada inbox POS, tampilan detail, dan nota dapur.

**Keluar tahap jika**: order valid tersimpan penuh; kesalahan apa pun rollback sale, item, stok, dan inventory transaction.

### Tahap 4 — Pesanan tambahan

**Pekerjaan**

- Saat submit pertama, buat `order_group_id` untuk sesi order.
- Terima `parent_order_token` saat submit tambahan dan validasi table/store yang sama.
- Buat sale baru per submit, tautkan ke order group, dan biarkan sale lama tidak berubah.
- Tampilkan status per sale dan tombol tambah pesanan di halaman pelanggan.
- Pastikan inbox POS dan realtime menerima setiap sale secara terpisah.

**Keluar tahap jika**: pesanan lanjutan muncul sebagai sale baru di meja yang sama, memiliki request ID sendiri, dan status/pembayaran sebelumnya tidak berubah.

### Tahap 5 — Kanal pembayaran dan pemolesan status

**Pekerjaan**

- Kembalikan daftar kanal aktif dan siap pakai dari backend.
- Render pilihan channel dari response tersebut.
- Validasi ulang ketersediaan channel saat memulai checkout.
- Pastikan status pelanggan memperbarui pembayaran dan status dapur tanpa mengungkap data internal.

**Keluar tahap jika**: channel nonaktif atau belum siap tidak dapat dipilih/checkout dan channel yang siap memiliki jalur konfirmasi tepercaya.

### Tahap 6 — Verifikasi dan rilis

**Pekerjaan**

- Jalankan migrasi pada database uji dan pastikan rollback migrasi aman.
- Verifikasi tenant isolation, atomicity, idempotensi, harga, status, dan alur gateway.
- Jalankan lint/build/test backend dan frontend sesuai command proyek.
- Lakukan uji manual dengan satu store, dua meja, produk dengan opsi, dan produk tanpa opsi.
- Rilis backend dan frontend setelah migrasi diterapkan; aktifkan konfigurasi opsi hanya untuk produk yang siap.

## 10. Matriks pengujian

| Area | Kasus utama | Hasil yang diharapkan |
|---|---|---|
| Isolasi tenant | QR store A dipakai dengan product/option ID store B | Ditolak; tidak ada data store B yang terbaca atau berubah. |
| Menu publik | Produk/opsi aktif dan nonaktif | Hanya data aktif tampil; harga modal/stok detail/token tidak tampil. |
| Aturan pilihan | Grup wajib kosong, pilihan di bawah min/atas max, opsi ganda | Request tidak valid ditolak dengan pesan ramah. |
| Harga | Client mengirim harga palsu atau option milik produk lain | Harga dihitung dari database atau request ditolak. |
| Ketersediaan | SKU/opsi dinonaktifkan atau stok berubah sebelum submit | Submit ditolak bila tidak lagi tersedia; tidak membuat sale parsial. |
| Item dan catatan | Dua baris SKU sama dengan topping/catatan berbeda | Disimpan sebagai baris berbeda dengan snapshot masing-masing. |
| Atomicity | Gagal saat create item atau inventory transaction | Sale, item, perubahan stok, dan transaksi inventory seluruhnya rollback. |
| Idempotensi | Request yang sama terkirim ulang setelah timeout | Mengembalikan order yang sama; tidak membuat sale/stok ganda. |
| Pesanan tambahan | Token induk dari meja sama dan meja lain | Meja sama berhasil dan satu grup; meja lain ditolak. Sale lama tidak berubah. |
| Pembayaran | Metode aktif, nonaktif, atau gateway belum siap | Hanya metode siap yang dapat dimulai; status lunas hanya setelah konfirmasi. |
| POS/KDS | Item punya beberapa opsi dan catatan | Inbox/nota dapur menampilkan pilihan dan catatan yang tepat. |
| Kompatibilitas | Order dari produk tanpa option group | Tetap berhasil memakai harga SKU dan alur yang ada. |
| UI | Mobile, cart kosong, request pending, error stok | Kontrol tetap dapat digunakan, state jelas, dan double submit dicegah. |

## 11. File dan area yang diperkirakan berubah

| Area | File/komponen |
|---|---|
| Database | Migrasi `db/migration/000041_*.up.sql` dan `.down.sql`; `internal/database/gorm/models.go`. Nomor final mengikuti migrasi terakhir saat implementasi dimulai. |
| Repository | `internal/repository/` untuk grup/opsi produk dan query menu batch. |
| Product API | `proto/product/v1/product.proto`, generated `gen/product/v1`, `internal/product/service.go`, `internal/handler/product.go`, registrasi route/server terkait. |
| Self-order API | `proto/selforder/v1/selforder.proto`, generated `gen/selforder/v1`, `internal/selforder/service.go`, `internal/handler/selforder.go`. |
| API docs | `docs/swagger-enhanced.json`; dokumentasi self-order diperbarui di `docs/pos-self-order.md`. |
| Admin FE | `fe/src/components/admin/ProductsTab.vue` dan service/type produk yang sudah ada. |
| Customer FE | `fe/src/components/selforder/SelfOrderMenu.vue`, `SelfOrderCartPanel.vue`, `fe/src/services/selforder.ts`, `fe/src/types/index.ts`, `fe/src/i18n/id.ts`, `fe/src/i18n/en.ts`. |
| POS/KDS | `fe/src/components/pos/SelfOrderOrdersInbox.vue` dan komponen/renderer receipt atau kitchen print yang digunakan sale. |
| Pengujian | `internal/product/*_test.go`, `internal/selforder/service_test.go`, `internal/integration/` untuk isolasi tenant dan DB; pengujian frontend sesuai setup yang ada. |

Generated proto tidak diedit manual. Jalankan `make proto` setelah perubahan `.proto`.

## 12. Kriteria selesai

- [ ] Admin toko dapat mengatur grup opsi dan opsi per produk.
- [ ] Menu pelanggan menampilkan opsi aktif, harga, batas pilihan, dan ketersediaan.
- [ ] Pelanggan dapat memilih SKU, opsi, dan catatan per item di mobile.
- [ ] Harga yang tersimpan dihitung backend dan mencakup tambahan opsi.
- [ ] Kustomisasi tampil konsisten di pelanggan, POS, nota dapur, dan receipt.
- [ ] Submit publik tenant-safe, atomik, dan idempoten.
- [ ] Pesanan tambahan membuat sale baru di meja/grup yang benar tanpa mengubah sale lama.
- [ ] Hanya kanal pembayaran aktif dan siap yang ditawarkan.
- [ ] Produk tanpa opsi dan klien dengan request lama tetap dapat memesan.
- [ ] Swagger, dokumentasi, generated proto, EN/ID, dan migrasi sudah diperbarui.
- [ ] Tes backend, integrasi tenant, typecheck/build frontend, dan uji manual utama lulus.

## 13. Di luar cakupan MVP

- Pemesanan take-away, delivery, atau kiosk.
- Akun pelanggan, loyalty, dan personalisasi menu.
- Pengurangan stok topping tersendiri, kecuali keputusan bisnis mengharuskannya sebelum tahap database.
- Menggabungkan banyak sale menjadi satu pembayaran gabungan atau mengedit sale yang sudah dikirim.
- Kanal pembayaran baru yang belum memiliki integrasi dan konfirmasi backend.
- Permintaan layanan non-menu seperti panggil staf, minta air, atau minta tagihan terpisah.

## 14. Risiko dan perhatian

1. **Stok topping** — tanpa tautan ke SKU/recipe, indikator tersedia hanya memastikan produk utama tersedia. Jangan menjanjikan stok topping real-time pada MVP.
2. **Perubahan opsi saat order aktif** — snapshot sale item menjaga histori, tetapi perubahan menu tidak mengubah order yang sudah dibuat.
3. **Gateway pembayaran** — konfigurasi aktif belum tentu berarti provider siap. Daftar publik harus memakai pemeriksaan gateway backend yang tepercaya.
4. **Pesanan tambahan dan pembayaran** — model satu sale per submit paling sederhana, tetapi pelanggan mungkin harus membayar tiap sale. Jika bisnis meminta satu tagihan untuk semua tambahan, perlu desain checkout gabungan terpisah.
5. **Migrasi** — kolom JSONB harus diberi default agar semua sale item lama terbaca sebagai tanpa kustomisasi; data historis tidak boleh ditulis ulang.
6. **Cetak dapur** — pastikan pilihan ditampilkan dengan ringkas agar keterbacaan nota tetap terjaga, terutama untuk beberapa opsi dan catatan panjang.

