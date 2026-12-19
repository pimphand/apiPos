# SMART CAFÉ LENNE

## Product Knowledge & Master Solution

> **Dokumen konsep produk** untuk Lénne. Koffie Eatery · Versi 1.0 · Desember 2026  
> *One café. One connected flow. Total operational clarity.*

Sistem manajemen café terintegrasi untuk menyatukan pengalaman pelanggan, pemesanan, kasir, bar dan kitchen, persediaan, keuangan, serta tim Lénne dalam satu alur kerja digital.

Dokumen ini merupakan product knowledge dan rancangan kebutuhan. Implementasi akhir perlu divalidasi terhadap alur kerja café. Seluruh contoh harga, stok, HPP, nama item, angka KPI, transaksi, nomor order, waktu, dan mockup UI adalah ilustrasi, bukan data aktual Lénne.

## Ringkasan Produk

SMART CAFÉ LENNE menghubungkan aktivitas pelanggan, kasir, bar/kitchen, gudang, keuangan, dan manajemen tim melalui satu pusat data. Tujuannya adalah membuat operasional Lénne lebih terukur, transparan, cepat, dan mudah dipantau.

### Tantangan dan solusi

| Tantangan operasional | Solusi SMART CAFÉ LENNE |
|---|---|
| Pesanan salah tulis atau tertukar | Digital ordering dan tiket kerja bar/kitchen yang terstruktur. |
| Stok fisik tidak sama dengan catatan | Mutasi stok, stock opname, dan histori perubahan. |
| Biaya bahan sulit dipantau | Resep, takaran gram/ml, dan perhitungan HPP. |
| Data penjualan dan biaya tersebar | Transaksi, pembelian, biaya, dan laporan terintegrasi. |
| Jadwal serta kehadiran tim sulit direkap | Data karyawan, absensi, shift, dan evaluasi. |
| Owner membutuhkan pantauan cepat | Dashboard ringkasan dan laporan berbasis hak akses. |

### Nilai inti

- **Connected:** satu transaksi mengalir ke kasir, dapur, inventory, dan pembukuan.
- **Measurable:** biaya bahan dan performa operasional dapat dianalisis.
- **Controlled:** aktivitas penting tercatat dan akses dibatasi sesuai peran.
- **Scalable:** struktur sistem dapat dikembangkan ketika kebutuhan Lénne bertambah.

## Ekosistem Terhubung

Setiap modul menggunakan satu pusat data. Tim hanya melihat dan mengelola fungsi sesuai tanggung jawabnya.

| Area | Fungsi |
|---|---|
| Customer | QR menu, pilihan produk, catatan pesanan, dan status order. |
| Front of house | POS kasir, meja, pembayaran, dan struk. |
| Bar & kitchen | Tiket pesanan, antrean, timer, dan status penyajian. |
| Back office | Produk, resep, stok, pembelian, keuangan, dan SDM. |

### Lapisan sistem

| Lapisan | Cakupan |
|---|---|
| Interface peran | QR menu pelanggan, POS kasir, KDS bar/kitchen, dashboard owner, panel admin. |
| Application services | Order, pembayaran, resep, stok, pembelian, akuntansi, SDM, notifikasi. |
| Central database | Produk, meja, pesanan, pembayaran, bahan, jurnal, karyawan, dan audit. |
| Integrations | QRIS/payment gateway, printer struk, printer dapur, ekspor laporan, notifikasi. |

### Prinsip desain

- Satu sumber data untuk menghindari pencatatan ganda.
- Setiap transaksi memiliki ID, waktu, pengguna, dan status.
- Data keuangan serta stok memiliki histori perubahan.
- Hak akses mengikuti peran kerja dan prinsip least privilege.

Dari pelanggan memindai QR sampai owner membaca laporan, setiap tahap menghasilkan data yang saling terhubung.

## QR Ordering dan Menu Digital

Pelanggan memindai QR Code pada meja untuk membuka menu digital yang terhubung dengan identitas meja. Pesanan masuk ke sistem secara terstruktur.

### Alur pelanggan

1. **Scan:** pelanggan memindai QR unik di meja.
2. **Browse:** pelanggan melihat menu, foto, kategori, harga, dan ketersediaan.
3. **Customize:** pelanggan memilih ukuran, topping, level gula/es, atau menambahkan catatan khusus.
4. **Send order:** pelanggan mengonfirmasi dan mengirim pesanan ke sistem.

### Fitur pelanggan

- Menu dengan foto, kategori, deskripsi, harga, dan status ketersediaan.
- Pilihan ukuran, topping, level gula/es, serta catatan khusus.
- Keranjang, konfirmasi pesanan, dan permintaan tambahan.
- Status pesanan dan informasi nomor meja.
- Pilihan pembayaran sesuai kanal yang diaktifkan Lénne.

### Kontrol admin

- Membuat, mencetak, mengaktifkan, atau menonaktifkan QR unik per meja.
- Mengatur menu tersedia/habis dan jadwal menu.
- Mengelola harga, variasi, foto, kategori, serta promo.

**Keamanan QR:** QR meja memerlukan token atau identitas aman. Sistem juga perlu prosedur jika QR rusak, dipindahkan, atau tidak dapat dipindai.

## Kasir dan Point of Sale

POS menjadi pusat pencatatan transaksi, baik pesanan yang berasal dari QR maupun pesanan yang dimasukkan langsung oleh kasir.

| Kemampuan | Detail |
|---|---|
| Order manual | Membuat pesanan, memilih meja, dine-in, takeaway, atau kanal lain. |
| Manajemen meja | Memindahkan meja, menggabungkan pesanan, dan split bill sesuai aturan. |
| Pembayaran | Tunai, QRIS melalui penyedia, transfer, kartu, atau metode lain. |
| Diskon & pajak | Aturan diskon, service charge, dan pajak dapat dikonfigurasi. |
| Void & refund | Memerlukan alasan, otorisasi, dan jejak audit. |
| Shift kasir | Buka kas, kas masuk/keluar, tutup kas, dan rekonsiliasi. |

### Alur tutup kasir

1. Kasir mengakhiri shift.
2. Sistem menghitung transaksi per metode pembayaran.
3. Kasir memasukkan jumlah uang fisik.
4. Sistem membandingkan saldo seharusnya dengan saldo aktual.
5. Selisih dicatat untuk diperiksa supervisor.

Transaksi yang sudah dibayar tidak boleh dihapus permanen. Koreksi dilakukan melalui pembatalan atau refund yang tercatat, bukan dengan mengubah histori transaksi.

## Kitchen Display System (KDS)

Pesanan digital diteruskan ke stasiun kerja yang sesuai. Bar menerima minuman, kitchen menerima makanan, dan supervisor dapat melihat seluruh antrean.

| Stasiun | Fungsi |
|---|---|
| Bar / coffee station | Tiket minuman, urutan pengerjaan, catatan custom, dan timer. |
| Kitchen | Tiket makanan, prioritas, status proses, dan kesiapan. |
| Ready to serve | Pesanan yang selesai ditandai siap disajikan. |

### Fitur inti

- Tiket pesanan otomatis dengan nomor order dan meja.
- Pembagian stasiun: bar, coffee station, kitchen, dessert, atau lainnya.
- Status pesanan: baru, diproses, siap, dan disajikan.
- Timer pengerjaan, indikator keterlambatan, dan prioritas.
- Catatan alergi atau permintaan khusus dari pelanggan.
- Riwayat waktu proses untuk evaluasi produktivitas.

Contoh alur: QR order masuk → tiket minuman ke bar → tiket makanan ke kitchen → setiap stasiun memperbarui status → pesanan lengkap siap disajikan. Tetap siapkan prosedur cadangan ketika perangkat atau jaringan bermasalah.

## Inventory dan Recipe Costing

SMART CAFÉ LENNE mendukung pencatatan bahan baku dalam satuan dasar yang presisi. Bahan padat seperti kopi bubuk dan gula dapat menggunakan gram; cairan seperti susu cair dapat menggunakan mililiter. Harga dasar dihitung dari data pembelian.

### Contoh konversi pembelian (ilustrasi)

| Bahan | Pembelian | Harga beli | Satuan dasar | Biaya dasar |
|---|---:|---:|---|---:|
| Kopi | 1.000 gram | Rp150.000 | gram | Rp150/gram |
| Gula | 1.000 gram | Rp18.000 | gram | Rp18/gram |
| Susu cair | 1.000 ml | Rp20.000 | ml | Rp20/ml |
| Susu bubuk | 1.000 gram | Rp80.000 | gram | Rp80/gram |

### Contoh resep dan HPP Es Kopi Susu (ilustrasi)

| Bahan | Takaran | Biaya contoh |
|---|---:|---:|
| Kopi | 18 gram | Rp2.700 |
| Gula aren | 20 gram | Rp360 |
| Susu cair | 150 ml | Rp3.000 |
| Es batu | 100 gram | Rp200 |
| Cup & kemasan | 1 set | Rp1.200 |
| **Total HPP bahan** |  | **Rp7.460** |

### Kontrol inventory

- Mutasi stok otomatis berdasarkan aturan pemakaian resep.
- Stock opname dan histori selisih.
- Riwayat harga, pemasok, tanggal pembelian, batch, dan kedaluwarsa.
- Weighted average atau FIFO sesuai kebijakan valuasi stok.
- Konversi satuan hanya digunakan jika faktor konversinya valid. Gram dan mililiter tidak otomatis setara.

Seluruh angka harga, stok, dan HPP pada contoh di atas hanya ilustrasi, bukan data aktual Lénne.

## Keuangan dan Akuntansi

Modul keuangan mengubah aktivitas operasional menjadi catatan keuangan yang dapat ditinjau dan direkonsiliasi.

| Area | Fungsi |
|---|---|
| Penjualan | Pendapatan dan rincian metode pembayaran. |
| Pengeluaran | Biaya operasional, utilitas, transportasi, dan biaya lain. |
| Pembelian | Tagihan supplier, pembayaran, dan hutang usaha. |
| Kas & bank | Kas masuk/keluar, saldo, dan rekonsiliasi. |
| HPP | Biaya bahan berdasarkan resep dan metode valuasi stok. |
| Jurnal | Pencatatan debit-kredit dan pemetaan akun. |
| Laporan | Laba rugi, arus kas, neraca, dan ringkasan outlet. |

### Contoh alur pencatatan

`ORDER PAID → STOCK UPDATED → FINANCIAL REPORT`

Pesanan dibayar → pendapatan dan kewajiban terkait dicatat sesuai konfigurasi → pemakaian bahan menghasilkan beban HPP dan pengurangan persediaan → biaya operasional dicatat → laporan keuangan diperbarui.

### Laporan

- Penjualan per hari, minggu, bulan, kategori, dan produk.
- Laporan HPP, margin, laba rugi, dan arus kas.
- Hutang supplier, pembayaran, serta biaya operasional.
- Ekspor PDF/Excel dan histori periode.

Omzet, laba kotor, dan laba bersih adalah ukuran berbeda. Perlakuan pajak, service charge, diskon, biaya payment gateway, persediaan, dan pengakuan pendapatan perlu dikonfigurasi sesuai kebijakan akuntansi dan ketentuan yang berlaku.

## SDM dan Purchasing

### Manajemen karyawan

| Fitur | Detail |
|---|---|
| Data karyawan | Profil, jabatan, status, dokumen, dan kontak. |
| Absensi | Check-in/out dengan PIN, QR, atau metode yang disetujui. |
| Shift | Jadwal, hari libur, pertukaran shift, dan persetujuan. |
| Payroll | Gaji, tunjangan, lembur, potongan yang sah, dan slip gaji. |
| Evaluasi | Kehadiran, ketepatan waktu, dan penilaian kinerja. |

### Purchasing dan supplier

- Database supplier dan daftar harga bahan.
- Permintaan pembelian, persetujuan, dan purchase order.
- Penerimaan barang, pemeriksaan kuantitas, dan pembaruan stok.
- Invoice supplier, hutang, pembayaran, serta riwayat pembelian.

### Alur pembelian

`REQUEST → APPROVAL → PURCHASE ORDER → RECEIVING → STOCK & INVOICE`

Tim mengajukan kebutuhan bahan → permintaan diperiksa dan disetujui → purchase order diterbitkan → barang diterima dan diperiksa → stok diperbarui, invoice dicatat, dan pembayaran direkonsiliasi.

Payroll perlu mengikuti perjanjian kerja, peraturan ketenagakerjaan, dan kewajiban administrasi yang berlaku. Pengolahan data pribadi serta lokasi absensi perlu memperhatikan privasi karyawan.

## Dashboard Owner dan Keamanan

Dashboard owner menyajikan indikator utama tanpa harus membuka setiap modul.

| Indikator | Kegunaan |
|---|---|
| Omzet & transaksi | Memantau penjualan dan jumlah transaksi. |
| Produk terlaris | Membantu keputusan menu dan promosi. |
| HPP & margin | Menilai biaya bahan dan profitabilitas menu. |
| Stok kritis | Mencegah kehabisan bahan dan pembelian mendadak. |
| Selisih kas/stok | Mendeteksi ketidaksesuaian yang perlu diperiksa. |
| Kinerja tim | Memantau absensi, shift, dan waktu proses. |
| Performa outlet | Membandingkan kinerja bila bisnis memiliki cabang. |

### Keamanan dan kontrol akses

- Role-based access untuk owner, manajer, kasir, dapur, gudang, HR, dan accounting.
- Audit log untuk perubahan harga, stok, transaksi, diskon, void, refund, dan data penting.
- Otorisasi berlapis untuk tindakan berisiko.
- Backup terjadwal, enkripsi koneksi, dan kebijakan kata sandi.
- Pembatasan sesi dan pencabutan akses karyawan yang sudah tidak aktif.
- Prosedur pemulihan data dan uji backup secara berkala.

Sistem membantu pengawasan, tetapi tidak menggantikan pemeriksaan internal. Anomali tetap perlu ditinjau dan ditindaklanjuti oleh penanggung jawab.

## Alur Operasional End-to-End

| Langkah | Aktivitas | Data yang dihasilkan |
|---|---|---|
| 01 · Order | Pelanggan scan QR atau kasir input order. | Order, meja, item, catatan. |
| 02 · Process | Order diarahkan ke bar/kitchen. | Tiket dapur, status, timer. |
| 03 · Serve | Pesanan ditandai siap dan disajikan. | Waktu proses dan status. |
| 04 · Pay | Kasir memproses pembayaran. | Payment, struk, sesi kas. |
| 05 · Stock | Resep mengurangi bahan sesuai aturan. | Mutasi stok dan HPP. |
| 06 · Finance | Transaksi dipetakan ke akun. | Jurnal dan laporan. |
| 07 · Analyze | Owner memantau KPI dan pengecualian. | Dashboard dan laporan. |

### Skenario mini

Pelanggan di Meja 04 memesan dua Es Kopi Susu dan satu Nasi Goreng. Sistem membuat satu order dengan tiga item. Bar menerima dua minuman, kitchen menerima satu makanan. Setelah seluruh item siap, pesanan disajikan. Pembayaran tercatat di POS. Resep mengurangi bahan sesuai takaran. Data penjualan, pembayaran, dan HPP diteruskan ke laporan.

### Aturan bisnis yang perlu difinalisasi

- Pembayaran dilakukan sebelum diproses atau setelah makan?
- Bagaimana menangani item habis setelah pesanan dikirim?
- Kapan stok berkurang: order dikonfirmasi, mulai dibuat, atau disajikan?
- Bagaimana menangani pembatalan setelah bahan terpakai?
- Bagaimana sinkronisasi ketika koneksi internet terputus?

## Teknologi dan Implementasi

### Rekomendasi awal dalam dokumen

| Komponen | Rekomendasi awal |
|---|---|
| Frontend | Web responsif / PWA untuk pelanggan, kasir, KDS, dan admin. |
| Backend | Laravel atau NestJS dengan API terstruktur. |
| Database | PostgreSQL dengan transaksi dan relasi konsisten. |
| Realtime | WebSocket untuk pembaruan order dan status dapur. |
| Cache / queue | Redis untuk antrean dan proses latar belakang bila diperlukan. |
| Hosting | Cloud VPS atau infrastruktur terkelola sesuai kebutuhan. |
| Backup | Backup otomatis, retensi, dan uji pemulihan. |
| Integrasi | Payment gateway/QRIS, printer, notifikasi, ekspor laporan. |

### Perangkat operasional

- Smartphone pelanggan untuk scan QR.
- Tablet atau komputer POS untuk kasir.
- Tablet/monitor untuk setiap stasiun dapur.
- Printer thermal untuk struk atau tiket cadangan.
- Router jaringan dan UPS untuk perangkat penting.

### Roadmap implementasi

| Fase | Ruang lingkup |
|---|---|
| 1 · Discovery | Pemetaan proses bisnis, kebutuhan, dan prioritas. |
| 2 · Design | UI/UX, arsitektur, database, dan prototipe. |
| 3 · Core system | QR order, POS, pembayaran, dan KDS. |
| 4 · Operations | Inventory, resep, purchasing, HR, dan accounting. |
| 5 · Integration & QA | Pengujian alur, keamanan, rekonsiliasi, dan performa. |
| 6 · Launch | Migrasi data, pelatihan, soft launch, dan evaluasi. |

Estimasi awal 12–20 minggu untuk satu outlet dapat digunakan sebagai asumsi perencanaan, bukan komitmen jadwal. Durasi aktual ditentukan oleh ruang lingkup, jumlah integrasi, kebutuhan offline, dan kesiapan data.

## Checklist Sebelum Peluncuran

| Area | Kriteria penerimaan minimum |
|---|---|
| QR ordering | QR meja membuka menu dan mengaitkan order ke meja yang benar. |
| POS | Transaksi, diskon, pembayaran, struk, dan tutup kasir tercatat. |
| KDS | Tiket masuk ke stasiun yang benar dan status diperbarui realtime. |
| Inventory | Penerimaan, pemakaian resep, waste, dan opname menghasilkan saldo yang dapat ditelusuri. |
| Precision costing | Harga per gram/ml dihitung dari kuantitas dan biaya pembelian yang valid. |
| Accounting | Transaksi dapat direkonsiliasi dengan pembayaran, stok, dan jurnal. |
| HR | Absensi, shift, dan payroll dibatasi berdasarkan hak akses. |
| Security | Aksi sensitif membutuhkan otorisasi dan tersimpan di audit log. |
| Backup | Data dapat dipulihkan dari backup yang telah diuji. |

### Data yang perlu disiapkan Lénne

- Daftar menu, kategori, harga, foto, variasi, dan modifier.
- Daftar bahan baku, satuan dasar, pemasok, dan harga pembelian.
- Resep standar per produk beserta takaran dan yield.
- Daftar meja, area, stasiun dapur, dan alur pelayanan.
- Daftar jabatan, karyawan, shift, dan aturan otorisasi.
- Daftar akun keuangan, biaya, pajak, service charge, dan metode pembayaran.

Langkah berikutnya: validasi kebutuhan bersama owner dan tim Lénne, lalu turunkan menjadi dokumen SRS, desain database, prototipe UI/UX, serta test case sebelum development dimulai.

## Konsep Antarmuka dan Pengalaman Owner

Bagian mockup pada sumber PDF memberi arahan elemen antarmuka. Nama, harga, nomor order, waktu, KPI, dan angka pada mockup merupakan data simulasi. Logo/identitas final, alamat, kontak, pajak, service charge, dan metode pembayaran perlu dikonfirmasi sebelum implementasi.

### Customer experience: QR menu dan digital ordering

Tampilan pelanggan untuk scan QR, mengeksplorasi menu, memilih varian, dan mengirim order. Elemen utama: identitas meja, kategori menu, kartu produk, harga, opsi custom, keranjang, konfirmasi pesanan, dan status order.

### Front of house: POS kasir dan table management

Contoh antarmuka kasir untuk input pesanan, pengelolaan meja, dan pembayaran. Elemen utama: navigasi modul, katalog produk, status kasir, order aktif, subtotal, diskon, total, dan aksi pembayaran.

### Bar & kitchen: Kitchen Display System

Tampilan operasional untuk membagi antrean ke bar dan kitchen. Elemen utama: ringkasan pesanan aktif, kolom per stasiun, nomor order, meja, catatan khusus, timer, serta pembaruan status.

### Back office: Inventory dan recipe costing

Contoh panel untuk memantau stok bahan, satuan, harga dasar, dan status persediaan. Elemen utama: ringkasan item, stok menipis, nilai persediaan, satuan gram/ml/pcs, harga per unit, resep, dan kalkulasi HPP.

### Management: Owner dashboard

Ringkasan performa café dalam satu tampilan untuk membantu pengambilan keputusan. Elemen utama: penjualan, jumlah transaksi, estimasi gross profit, rasio HPP, tren penjualan per jam, dan menu terlaris.

### Customer payment: Struk dan digital receipt

Contoh format nota thermal dan bukti transaksi digital yang konsisten dengan identitas Lénne. Elemen utama: nama café, alamat/kontak placeholder, nomor order, waktu, meja, rincian item, subtotal, total bayar, metode pembayaran, dan ucapan terima kasih.

## Owner PWA

PWA responsif untuk owner yang terasa seperti aplikasi mobile native. Owner dapat melihat bisnis bergerak dari satu layar, dengan data order, pembayaran, status bar/kitchen, dan aktivitas outlet yang diperbarui otomatis.

### Owner overview

- Penjualan hari ini dan jumlah transaksi.
- Estimasi gross profit dan rasio HPP.
- Tren penjualan per jam.
- Menu terlaris.
- Ringkasan operasional realtime dan smart alerts.
- Akses aman berbasis peran, PIN/biometrik perangkat, serta audit aktivitas.

Contoh mockup bertanggal Sabtu, 19 Desember 2026 (live) menampilkan:

| Metrik | Contoh mockup |
|---|---:|
| Penjualan hari ini | Rp8,45 juta (+12,8%) |
| Transaksi | 184 (+8,2%) |
| Estimasi gross profit | Rp7,2 juta (indikatif) |
| Rasio HPP | 23,4% (target tercapai) |

Menu terlaris pada mockup: Es Kopi Susu 68 terjual, Americano 42 terjual, dan Matcha Latte 31 terjual. Semua angka tersebut adalah simulasi, bukan data aktual Lénne.

### Pengalaman PWA

- Owner dapat memasang shortcut Lénne di home screen Android/iPhone melalui browser yang mendukung.
- Ikon aplikasi, tampilan fullscreen, navigasi bawah, dan layout yang nyaman untuk satu tangan.
- Push notification dapat dikirim saat aplikasi diizinkan menerima notifikasi.
- Data realtime melalui WebSocket; indikator waktu sinkronisasi dan status koneksi selalu terlihat.

### Analytics dan finance

- **Sales & revenue:** omzet per hari/minggu/bulan, jumlah transaksi, rata-rata nilai transaksi, dan perbandingan periode.
- **Menu performance:** produk terlaris, produk kurang bergerak, kontribusi kategori, serta tren penjualan per jam.
- **Cost & profit:** HPP berdasarkan resep dan valuasi stok, margin per produk, gross profit, dan biaya operasional.
- **Cash control:** rincian metode pembayaran, tutup shift, selisih kas, void, refund, dan transaksi yang memerlukan review.
- **Report export:** unduh ringkasan periode ke PDF/Excel sesuai hak akses.

Mockup analytics menampilkan total penjualan Rp8.450.000 (+12,8%), tren penjualan, dan pembagian metode pembayaran simulasi: QRIS 56%, cash 31%, debit/transfer 13%. Contoh transaksi terbaru pada mockup:

| Order | Kanal / meja | Metode / status | Nilai |
|---|---|---|---:|
| LN-0042 | Meja 04 | QRIS · Lunas | Rp91.000 |
| LN-0041 | Takeaway | Cash · Lunas | Rp68.000 |
| LN-0040 | Meja 02 | QRIS · Lunas | Rp124.000 |
| LN-0039 | Meja 07 | Refund · Ditinjau | Rp45.000 |
| LN-0038 | Meja 01 | Cash · Lunas | Rp72.000 |

Angka dan transaksi ini bukan data aktual.

### Operations dan alerts

- **Live order status:** pantau order baru, diproses, siap disajikan, dan selesai; lihat antrean bar/kitchen serta waktu proses.
- **Inventory control:** stok kritis, mutasi, opname, waste, pembelian, dan histori perubahan stok.
- **Team & shift:** status kehadiran, jadwal shift, keterlambatan, dan ringkasan aktivitas tim.
- **Approval center:** tinjau permintaan pembelian, diskon khusus, void/refund, dan tindakan sensitif sesuai otorisasi.
- **Notification rules:** owner dapat mengatur ambang stok, jenis alert, jam notifikasi, dan penerima yang berwenang.

Mockup inventory mencontohkan House blend coffee 2.450 g (aman), fresh milk 320 ml (menipis), cup 16 oz 85 pcs (menipis), gula aren 420 g (aman), dan matcha powder 750 g (aman). Nilai persediaan mockup adalah Rp8,4 juta. Mockup alerts mencakup stok susu menipis, refund LN-0039 menunggu review, selisih kas Rp25.000, serta tiga staf yang sudah check-in. Semua angka dan status tersebut merupakan simulasi.

### Arsitektur dan keandalan PWA

Alur pengalaman: **Web app** dibuka melalui browser pada alamat resmi Lénne → **Install PWA** melalui Add to Home Screen / Install App → **Secure login** dan verifikasi hak akses owner → **Realtime sync** dari server → **Push alert** untuk peristiwa penting yang diizinkan.

- Satu aplikasi web menyesuaikan layar smartphone, tablet, dan desktop.
- Koneksi dienkripsi dengan HTTPS/TLS dan sesi login dikelola dengan aman.
- Role-based access mencakup owner, manager, kasir, kitchen, gudang, HR, dan accounting.
- Audit log mencatat transaksi, stok, harga, diskon, void, refund, dan approval.
- Backup terjadwal, pemantauan server, dan prosedur pemulihan data diperlukan.
- Realtime memakai WebSocket, dengan fallback refresh/sinkronisasi saat koneksi pulih.
- Push notification memerlukan izin pengguna dan dukungan browser/perangkat.

Mockup dan angka merupakan konsep visual/simulasi. Fitur realtime, notifikasi, keamanan, dan offline behavior perlu diuji saat implementasi.

## Catatan Implementasi untuk Proyek Ini

Dokumen sumber merekomendasikan backend Laravel atau NestJS. Instruksi proyek apiPos saat ini menetapkan Go dan gRPC. Pilihan backend perlu diselaraskan saat kebutuhan Lénne diturunkan menjadi SRS; kebutuhan produk dalam dokumen ini tidak menentukan bahwa rekomendasi teknologi harus diikuti.

## Identitas Produk

**SMART CAFÉ LENNE — Your café. Your flow. Smarter every day.**  
Satu sistem. Satu data. Kendali operasional yang lebih jelas.

Dokumen khusus Lénne. Koffie Eatery. Dari first scan sampai final report, setiap proses dirancang agar pengalaman pelanggan dan operasional tim berjalan lebih smooth.
