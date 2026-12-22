# Kitchen Display System (KDS)

## Tujuan

Menampilkan pesanan yang sudah dibayar pada layar operasional Bar dan Kitchen di URL `/kds/{store_name}`. Setiap stasiun mengerjakan tiketnya sendiri. Pesanan masuk ke antrean **Ready to serve** setelah semua tiket stasiunnya siap, lalu kasir menandainya sudah disajikan.

KDS memakai checkout, catatan pesanan, multi-tenancy, dan WebSocket yang sudah ada. Tidak menambah alur penjualan atau infrastruktur realtime baru.

## Keputusan desain

| Keputusan | Rincian |
|---|---|
| Penentuan stasiun | Setiap produk diarahkan ke `BAR` atau `KITCHEN`. Nilainya disalin ke item penjualan saat pesanan dibuat agar perubahan konfigurasi produk tidak memindahkan tiket lama. |
| Produk lama | Migrasi mengisi `KITCHEN`; admin mengubah produk minuman ke `BAR`. Produk baru juga memakai `KITCHEN` sebagai nilai awal. |
| Tiket | Satu tiket per pesanan untuk setiap stasiun yang memiliki item. Satu pesanan campuran menghasilkan tiket Bar dan Kitchen yang statusnya independen. |
| Pembayaran | Tiket dibuat hanya saat pembayaran berhasil, termasuk checkout kasir, pembayaran self-order, dan konfirmasi payment gateway. |
| Status tiket | `QUEUED` → `PREPARING` → `READY`. Tiket yang sudah siap tidak dapat dimundurkan lewat aksi KDS biasa. Pembatalan/refund membatalkan tiket aktif. |
| Prioritas dan timer | Tiket berprioritas ditampilkan lebih dahulu, kemudian FIFO. Timer menunjukkan waktu berlalu sejak tiket dibuat; tidak ada target atau hitung mundur. |
| Ready to serve | Antrean turunan yang memuat pesanan ketika semua tiket stasiunnya `READY`. Kasir memilih “Sudah disajikan” untuk menyelesaikan pesanan. |
| Akses | Admin, manager, dan cashier dapat melihat antrean gabungan dan mengoperasikan tiket. Izin khusus `kds.read` dan `kds.update` diberikan kepada ketiga peran tersebut. |
| Catatan | Gunakan `sales.notes` yang sudah ada dan tampilkan pada tiket stasiun terkait. |
| URL publik | Halaman `/kds/{store_name}` dapat dibuka lewat URL langsung. URL ini bukan akses anonim ke data: API tetap membutuhkan sesi pengguna yang sah. `store_name` hanya locator dan tidak menjadi kredensial. |

## Data dan transaksi

Tambahkan kolom `products.kds_station` dan `sale_items.kds_station`. Nilai pada `sale_items` adalah snapshot stasiun saat item pesanan dibuat.

Tambahkan tabel `kds_tickets` dengan kolom inti:

- `id`, `store_id`, `sale_id`, `station` (`BAR` atau `KITCHEN`)
- `status` (`QUEUED`, `PREPARING`, `READY`, `CANCELLED`), `is_priority`
- `created_at`, `started_at`, `ready_at`, `updated_at`

Tambahkan unique constraint pada `(store_id, sale_id, station)` untuk mencegah tiket duplikat dan index antrean pada `(store_id, status, created_at)`. Semua baca dan mutasi tiket wajib dibatasi oleh `store_id` token.

Pembuatan tiket dan perubahan `sales.order_status` harus berada di transaksi pembayaran yang menandai pesanan lunas. Retry pembayaran tidak boleh membuat tiket kedua. Ketika tiket pertama dibuat, status pemenuhan pesanan menjadi `ORDERED`. Setelah semua tiket `READY`, status menjadi `READY`; setelah kasir menandai pesanan disajikan, status menjadi `COMPLETED`.

Jika pesanan dibatalkan atau direfund, ubah tiket yang belum selesai menjadi `CANCELLED` dalam transaksi yang sama. Jangan tampilkan tiket yang dibatalkan sebagai pekerjaan aktif.

## API dan realtime

Tambahkan `KDSService` pada proto dengan REST gateway:

| Operasi | Endpoint | Perilaku |
|---|---|---|
| `ListTickets` | `GET /api/v1/kds/tickets` | Filter `station`, `status`, `page`, `per_page`. `station=READY_TO_SERVE` mengembalikan pesanan dengan semua tiket siap. |
| `UpdateTicketStatus` | `PATCH /api/v1/kds/tickets/{id}/status` | Validasi transisi status dan scope toko. |
| `SetTicketPriority` | `PATCH /api/v1/kds/tickets/{id}/priority` | Mengaktifkan atau menghapus prioritas tiket. |
| `MarkOrderServed` | `POST /api/v1/kds/orders/{sale_id}/served` | Menandai pesanan Ready sebagai selesai disajikan. |

Semua operasi yang mengubah tiket memakai `kds.update`; daftar antrean memakai `kds.read`. Tambahkan izin ke migrasi permission dan role-permission untuk admin, manager, serta cashier. Endpoint KDS tidak menerima `store_id` dari URL/query sebagai scope: backend mengambil tenant dari claims autentikasi. Nama toko pada path harus cocok dengan store pengguna yang terautentikasi; mismatch mengembalikan `NOT_FOUND` tanpa membocorkan tenant lain.

Publikasikan event store-scoped `kds.ticket.created`, `kds.ticket.updated`, dan perubahan pesanan Ready/served setelah transaksi commit. Frontend menggunakan event untuk memuat ulang antrean melalui API; database tetap menjadi sumber kebenaran.

## Antarmuka

Tambahkan halaman publik-tertaut `/kds/{store_name}` di luar layout dashboard, serta tautan dari sidebar aplikasi untuk pengguna yang sudah login. `{store_name}` adalah nama toko yang di-URL-encode. Halaman menyediakan tiga tampilan: **Bar**, **Kitchen**, dan **Ready to serve**. Tanpa sesi sah, arahkan ke login lalu kembali ke URL KDS setelah login. Kartu tiket menampilkan kode tiket, meja bila tersedia, waktu masuk dan timer, item beserta jumlah/varian, catatan persiapan, status, serta kontrol prioritas dan tindakan status yang tersedia.

### Keamanan akses dan payload

- URL dapat dibagikan dan diakses langsung, tetapi daftar tiket dan semua mutasi tetap di balik autentikasi serta izin `kds.read`/`kds.update`. Jangan pernah menganggap `store_name` sebagai secret atau bukti akses.
- Gunakan nama toko hanya untuk mencocokkan halaman dengan store pada claims pengguna. Semua query dan WebSocket tetap dibatasi ke `store_id` dari claims; jangan menerima tenant scope dari browser.
- KDS API memakai DTO allowlist: opaque `ticket_id`, kode tiket, station, status, prioritas, waktu antre, nama item, jumlah, varian, meja, dan catatan persiapan. Jangan serialisasi model `Sale` atau `Store` penuh.
- Jangan kirim nama/email/telepon/alamat pelanggan, identitas kasir, harga/modal/total, metode atau referensi pembayaran, UUID tenant/sale/user, token autentikasi, atau refresh token ke UI KDS.
- Catatan adalah teks tidak tepercaya: batasi panjang, escape saat render, jangan izinkan HTML, dan jangan catat isi catatan ke log. Tampilkan hanya catatan persiapan; data kontak atau identitas pelanggan tidak boleh dimasukkan ke catatan KDS.
- Responses antrean memakai `Cache-Control: no-store`; halaman tidak boleh diindeks (`noindex`) dan tidak memuat token dalam URL. Batasi CORS ke origin aplikasi, gunakan WebSocket bertiket autentikasi yang ada, serta jangan log payload tiket atau token.
- Kegagalan autentikasi tidak boleh mengembalikan daftar publik kosong yang dapat disalahartikan sebagai antrean kosong; UI harus meminta login. Terapkan rate limit pada API KDS dan event realtime tetap store-scoped.

Tambahkan pilihan stasiun pada create/edit produk. Perbarui service frontend, tipe data, lokalisasi Indonesia/Inggris, dokumentasi Swagger enhanced, dan kode generated dari `buf`.

## Verifikasi

- Unit test pemetaan produk ke stasiun, transisi tiket, prioritas/FIFO, dan agregasi status pesanan.
- Tes integrasi untuk tiket dari checkout kasir, pembayaran self-order dan gateway; hanya dibuat setelah lunas; retry idempoten; pesanan campuran; pembatalan/refund; serta penandaan disajikan.
- Tes isolasi tenant dan izin untuk membaca antrean, mengubah status/prioritas, dan menandai pesanan disajikan.
- Verifikasi halaman KDS menyegarkan antrean dari event realtime dan tetap dapat memuat ulang dari API.

## Batas fitur

Tidak mencakup printer dapur, timer SLA/hitung mundur, stasiun yang dapat dikonfigurasi, atau status pengerjaan per item.

Route `/kds/{store_name}` bersifat publik untuk navigasi, bukan untuk akses data anonim. Jika kelak diperlukan layar tanpa login, tambahkan pairing perangkat dengan token terbatas station dan masa berlaku; jangan membuka tiket hanya berdasarkan nama toko.

**Risiko rollout:** semua produk lama dimulai di Kitchen; admin perlu memindahkan produk minuman ke Bar agar tiket baru terarah dengan benar.
