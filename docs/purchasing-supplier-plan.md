# Rencana Purchasing dan Supplier

## Tujuan

Menambahkan alur supplier, daftar harga bahan, permintaan dan persetujuan pembelian, purchase order, penerimaan barang, invoice supplier, hutang, pembayaran, dan riwayat pembelian.

## Temuan pada schema saat ini

- `product_skus` sudah menjadi item stok, memiliki satuan, harga pokok, stok, serta `is_ingredient` untuk bahan.
- `inventory_transactions` sudah memiliki tipe `PURCHASE` dan kolom `product_sku_id`, `reference_type`, serta `reference_id`.
- `activity_logs` sudah tersedia untuk audit aksi pengguna.
- Accounting sudah memiliki `chart_of_accounts`, `accounting_periods`, `journal_entries`, dan `journal_lines`.
- `payments` yang ada terkait dengan `sales`; tabel ini tidak cocok untuk pembayaran supplier.
- Belum ditemukan tabel supplier, daftar harga supplier, PR, PO, penerimaan pembelian, invoice supplier, atau pembayaran supplier.

## Prinsip desain

1. Bahan dan barang yang dibeli memakai `product_skus`; bahan ditandai dengan `is_ingredient = true`.
2. Setiap tabel baru menyimpan `store_id`, memiliki index tenant, dan seluruh query dibatasi ke store dari token pengguna.
3. Detail pembelian menyimpan snapshot harga dan konversi satuan supaya transaksi lama tidak berubah ketika daftar harga diperbarui.
4. Stok hanya diperbarui saat penerimaan diposting. Perubahan stok dan pencatatan inventori berlangsung dalam satu transaksi database.
5. Riwayat dan audit memakai tabel transaksi yang relevan serta `activity_logs`; tidak dibuat tabel riwayat duplikat.
6. MVP menggunakan satu approver untuk setiap purchase request dan satu PO untuk setiap PR.

## Tabel yang digunakan kembali

| Tabel yang ada | Peran dalam purchasing |
| --- | --- |
| `stores` | Tenant induk |
| `users` | Pemohon, approver, penerima barang, dan pencatat pembayaran |
| `product_skus` | Barang/bahan yang dibeli dan stok per SKU |
| `inventory_transactions` | Mutasi stok bertipe `PURCHASE` |
| `activity_logs` | Audit submit, approval, penerimaan, invoice, dan pembayaran |
| `permissions`, `role_permissions` | Kontrol akses purchasing |
| `chart_of_accounts` | Akun Inventory, Goods Received Not Invoiced (GRNI), Accounts Payable, Cash, dan Bank |
| `accounting_periods`, `journal_entries`, `journal_lines` | Jurnal dan periode akuntansi |

Tabel `payments` tidak digunakan untuk membayar supplier karena tabel tersebut mewajibkan `sale_id` dan menjadi bagian dari pembayaran penjualan.

## Tabel baru

Semua tabel di bawah memiliki UUID `id`, `store_id` dengan foreign key ke `stores`, timestamp yang sesuai, serta index `store_id`. Foreign key antar tabel tenant harus memvalidasi `store_id` yang sama, bukan hanya ID record.

| Tabel | Kolom utama | Constraint dan fungsi |
| --- | --- | --- |
| `suppliers` | `id`, `store_id`, `code`, `name`, `email`, `phone`, `address`, `tax_number`, `is_active`, `created_at`, `updated_at` | `UNIQUE (store_id, code)`. Master supplier per store. |
| `supplier_prices` | `id`, `store_id`, `supplier_id`, `product_sku_id`, `supplier_item_code`, `purchase_unit`, `stock_units_per_purchase_unit`, `unit_price`, `updated_at` | Satu harga aktif per pasangan supplier dan SKU: `UNIQUE (store_id, supplier_id, product_sku_id)`. Kode supplier juga unik dalam supplier bila diisi. Menyimpan harga terkini; harga PO menjadi snapshot historis. |
| `purchase_requests` | `id`, `store_id`, `request_number`, `supplier_id` nullable, `requested_by`, `status`, `note`, `submitted_at`, `approved_by`, `approved_at`, `rejection_reason`, timestamps | `UNIQUE (store_id, request_number)`. Approval satu tahap tersimpan di header; keputusan sebelumnya diaudit di `activity_logs`. |
| `purchase_request_items` | `id`, `store_id`, `purchase_request_id`, `product_sku_id`, `requested_stock_qty`, `note`, timestamps | Jumlah diminta dalam satuan stok SKU. Detail PR. |
| `purchase_orders` | `id`, `store_id`, `purchase_request_id`, `supplier_id`, `po_number`, `status`, `ordered_at`, `note`, `created_by`, timestamps | `UNIQUE (store_id, purchase_request_id)` dan `UNIQUE (store_id, po_number)`. MVP satu PR menghasilkan maksimal satu PO. |
| `purchase_order_items` | `id`, `store_id`, `purchase_order_id`, `product_sku_id`, `order_qty`, `purchase_unit`, `stock_units_per_purchase_unit`, `unit_price`, timestamps | Snapshot harga/satuan dari supplier price; constraint jumlah dan harga tidak negatif serta faktor konversi positif. |
| `goods_receipts` | `id`, `store_id`, `purchase_order_id`, `receipt_number`, `status`, `received_by`, `received_at`, `note`, timestamps | `UNIQUE (store_id, receipt_number)`. Status `DRAFT`, `POSTED`, atau `CANCELLED`. Satu PO dapat memiliki beberapa penerimaan. |
| `goods_receipt_items` | `id`, `store_id`, `goods_receipt_id`, `purchase_order_item_id`, `received_qty`, `accepted_qty`, `damaged_qty`, `batch_number`, `expiry_date`, timestamps | Jumlah dalam satuan beli PO. `accepted_qty + damaged_qty <= received_qty`; jumlah total penerimaan tidak boleh melampaui sisa PO. |
| `supplier_invoices` | `id`, `store_id`, `supplier_id`, `invoice_number`, `invoice_date`, `due_date`, `subtotal`, `tax_amount`, `total_amount`, `status`, `posted_by`, `posted_at`, timestamps | `UNIQUE (store_id, supplier_id, invoice_number)`. Status dokumen `DRAFT`, `POSTED`, atau `VOID`; status lunas/parsial dihitung dari alokasi pembayaran. |
| `supplier_invoice_items` | `id`, `store_id`, `supplier_invoice_id`, `goods_receipt_item_id`, `invoice_qty`, `unit_price`, timestamps | Menghubungkan invoice ke jumlah barang yang benar-benar diterima. Mendukung invoice parsial atas penerimaan. Invoice tidak dapat menagih jumlah yang sama dua kali. |
| `supplier_payments` | `id`, `store_id`, `supplier_id`, `payment_method`, `amount`, `reference`, `paid_at`, `created_by`, `note`, timestamps | Jumlah harus positif. Menyimpan transaksi pembayaran ke supplier. |
| `supplier_payment_allocations` | `id`, `store_id`, `supplier_payment_id`, `supplier_invoice_id`, `amount`, `created_at` | Jumlah harus positif; pasangan payment/invoice unik. Validasi memastikan supplier dan store cocok serta total alokasi tidak melebihi pembayaran atau sisa invoice. |

### Sumber kebenaran saldo

- Sisa PO dihitung dari jumlah pesanan dikurangi jumlah yang diterima.
- Sisa invoice dihitung dari total invoice dikurangi jumlah `supplier_payment_allocations`.
- Saldo hutang per supplier dihitung dari total invoice terposting dikurangi alokasi pembayaran.
- Tidak menyimpan kolom saldo kedua yang dapat berbeda dari jumlah invoice dan pembayaran.

## Alur bisnis

### 1. Supplier dan harga

Admin membuat supplier dan daftar harga per `product_sku`. Harga menyimpan satuan beli dan faktor konversi ke satuan stok SKU. Perubahan harga memperbarui daftar harga aktif; PO yang sudah dibuat tetap menggunakan snapshot harga sebelumnya.

### 2. Purchase request dan approval

Pemohon membuat PR berisi SKU dan jumlah dalam satuan stok, lalu mengirimnya. Approver dengan izin `purchasing.approve` dapat menyetujui atau menolak. Permintaan yang ditolak menyimpan alasan; seluruh transisi dicatat dalam `activity_logs`.

### 3. Purchase order

PR yang disetujui dikonversi menjadi PO. Supplier dapat dipilih pada PR atau saat PO dibuat. Item PO menyimpan jumlah beli, satuan, konversi, dan harga snapshot. PO hanya dapat dibatalkan sebelum penerimaan diposting.

### 4. Penerimaan barang

Petugas membuat penerimaan draft per PO, lalu mencatat jumlah datang, diterima, rusak, batch, dan kedaluwarsa. Saat diposting, sistem dalam satu transaksi database:

1. Mengunci SKU dan PO item yang relevan.
2. Memvalidasi store, sisa jumlah PO, konversi, dan kuantitas.
3. Menambah stok SKU sesuai jumlah yang diterima dan konversinya.
4. Membuat satu `inventory_transactions` bertipe `PURCHASE` per detail penerimaan, dengan `reference_type = 'GOODS_RECEIPT_ITEM'` dan `reference_id` ke detail penerimaan.
5. Memperbarui status penerimaan/PO dan menulis audit.

Jika satu langkah gagal, seluruh perubahan rollback. Penerimaan yang sudah diposting tidak diedit; koreksi dilakukan melalui transaksi inventori koreksi yang diaudit.

### 5. Invoice supplier dan hutang

Invoice dicatat terhadap detail penerimaan. Posting invoice memvalidasi nomor invoice per supplier, kuantitas yang sudah diterima dan belum ditagih, nominal, tanggal, serta periode akuntansi. Selisih antara harga invoice dan nilai PO perlu alasan dan approval sesuai aturan bisnis.

### 6. Pembayaran supplier

Pembayaran dicatat satu kali, lalu dialokasikan ke satu atau beberapa invoice. Pembayaran yang belum dialokasikan tetap terlihat sebagai kredit supplier. Invoice dapat dibayar bertahap. Sistem menolak alokasi yang melebihi nilai pembayaran atau saldo invoice.

### 7. Riwayat dan laporan

Riwayat supplier menampilkan PR, PO, penerimaan, invoice, pembayaran, dan saldo terbuka dengan pagination. Laporan awal meliputi:

- Pembelian per periode dan supplier.
- Jumlah dipesan, diterima, rusak, dan belum diterima.
- Invoice belum jatuh tempo, jatuh tempo, parsial, dan lunas.
- Pembayaran supplier per periode.
- Rekonsiliasi saldo subledger supplier terhadap akun Accounts Payable.

## Integrasi accounting tanpa pencatatan ganda

Accounting saat ini memiliki `PostingService.PostPurchase`, yang mencatat Inventory lawan Accounts Payable berdasarkan `Product.CostPrice`. Perilaku ini perlu disesuaikan sebelum purchasing diaktifkan:

1. **Penerimaan diposting:** debit Inventory, kredit akun GRNI, memakai nilai harga PO untuk jumlah stok yang diterima.
2. **Invoice diposting:** debit GRNI untuk nilai penerimaan yang ditagihkan, kredit Accounts Payable sebesar nilai invoice. Selisih harga yang disetujui dicatat sebagai penyesuaian Inventory atau biaya sesuai kebijakan akuntansi.
3. **Pembayaran diposting:** debit Accounts Payable, kredit Cash atau Bank.

GRNI ditambahkan sebagai akun pada seed `chart_of_accounts`; tidak dibuat tabel accounting baru. Jurnal menggunakan `journal_entries` dan `journal_lines` yang ada, dengan source type dan idempotency key yang menunjuk transaksi sumber. Posting invoice tidak boleh mengkredit Accounts Payable dua kali untuk penerimaan yang sama.

## Proto, API, dan permission

Tambahkan satu service domain purchasing, misalnya `proto/purchasing/v1/purchasing.proto`, yang mencakup operasi berikut:

- Supplier: create, update, get, list, dan update/list harga.
- PR: create, update draft, submit, approve, reject, get, dan list.
- PO: create dari PR approved, get, list, dan cancel sebelum penerimaan.
- Penerimaan: create draft, update draft, post, get, dan list.
- Invoice: create, update draft, post, get, dan list.
- Pembayaran: create, allocate, get, dan list.
- Laporan: pembelian supplier, penerimaan, invoice jatuh tempo, dan saldo hutang.

Semua operasi list memakai pagination yang sudah menjadi pola proyek. Tambahkan dokumentasi ke `docs/swagger-enhanced.json` saat endpoint diimplementasikan.

Permission yang disarankan:

- `suppliers.read`, `suppliers.create`, `suppliers.update`
- `purchasing.read`, `purchasing.request`, `purchasing.approve`, `purchasing.order`, `purchasing.receive`, `purchasing.invoice`, `purchasing.pay`

`store_id` selalu berasal dari authenticated context, bukan input pengguna.

## Urutan implementasi

1. Tambahkan migration, model GORM, repository, dan service supplier serta harga.
2. Implementasikan PR, item, submit, approval, permission, dan activity log.
3. Implementasikan PO dan snapshot harga/konversi.
4. Implementasikan penerimaan atomik, update stok SKU, dan inventory transaction.
5. Ubah accounting purchase posting ke GRNI dan gunakan nilai PO/penerimaan.
6. Implementasikan invoice supplier, pencocokan penerimaan, posting AP, dan laporan saldo.
7. Implementasikan pembayaran, alokasi, dan jurnal pembayaran.
8. Tambahkan proto/gateway, Swagger, laporan, serta pengujian integrasi lintas tenant.

Gunakan nomor migration berikutnya setelah migration terakhir yang tersedia di repo, bukan membuat ulang tabel atau migration untuk entitas yang sudah ada.

## Pengujian penerimaan

- Query dan mutation lintas store ditolak.
- Harga PO tidak berubah saat daftar harga supplier diubah.
- PR hanya dapat disetujui role yang memiliki permission.
- Penerimaan parsial memperbarui stok tepat sesuai konversi.
- Penerimaan ganda atau melebihi sisa PO ditolak.
- Gagal membuat inventory transaction membatalkan update stok dan penerimaan.
- Invoice hanya dapat menagih kuantitas penerimaan yang belum ditagih.
- Invoice supplier unik per supplier/store.
- Pembayaran parsial, beberapa invoice per pembayaran, dan pembayaran tanpa alokasi ditangani.
- Alokasi di atas sisa invoice atau pembayaran ditolak.
- Posting jurnal idempotent dan saldo subledger dapat direkonsiliasi dengan GL.
- Activity log mencatat perubahan status PR, PO, receipt, invoice, dan payment.

## Batas MVP

- Satu approver dan satu PO untuk satu PR.
- Satu mata uang mengikuti mata uang dasar store.
- Tidak menangani retur ke supplier, biaya landed/freight, multi-level approval, atau konsolidasi beberapa PR ke satu PO.
- Stok SKU saat ini bertipe integer. Bahan pecahan dicatat memakai unit terkecil seperti gram atau mililiter; dukungan stok pecahan memerlukan perubahan tipe pada domain inventory.
