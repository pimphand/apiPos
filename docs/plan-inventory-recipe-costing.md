# Rencana Implementasi Inventory dan Recipe Costing SMART CAFÉ LENNE

Status: **implementasi inti selesai; tes dan build paket terkait lulus; tes integrasi PostgreSQL belum dijalankan; build seluruh repo masih tertahan**

Dokumen ini mencatat perubahan agar stok bahan, resep, pembelian, HPP, dan opname mengikuti kebutuhan operasional SMART CAFÉ LENNE.

## Keputusan implementasi

- SKU bahan dapat memakai unit standar massa (`g`/`kg`), volume (`ml`/`l`), atau hitung (`pcs`/`dozen`). Untuk takaran café yang presisi, gunakan `g`, `ml`, dan `pcs` sebagai satuan dasar.
- Konversi pembelian harus konsisten dengan dimensi satuan dasar. Konversi standar memakai faktor tetap; kemasan khusus boleh memakai faktor eksplisit yang disimpan untuk SKU tersebut.
- Kebijakan valuasi awal adalah **weighted average**. FIFO belum termasuk kebijakan yang diaktifkan.
- Kuantitas tetap bilangan bulat pada implementasi ini. Contoh 18 g, 150 ml, dan 1 pcs dapat direpresentasikan. Pecahan gram/ml memerlukan migrasi kontrak API terpisah.
- Biaya pembelian awal berasal dari harga per satuan pesanan pada purchase order yang disalin ke penerimaan. Invoice tetap menyimpan harga aktual dan selisih akuntansinya.

## Checklist

### Data dan migrasi

- [x] Simpan biaya rata-rata SKU dengan presisi desimal enam angka.
- [x] Simpan sesi opname dan baris jumlah fisik/selisih.
- [x] Simpan biaya SKU per baris penjualan sebagai snapshot untuk COGS.
- [x] Pertahankan saldo lama; migrasi tidak membuat lot atau riwayat pembelian fiktif.

### Pembelian dan konversi

- [x] Validasi dimensi satuan pembelian terhadap satuan dasar SKU.
- [x] Tolak faktor standar yang tidak cocok, misalnya 1 kg tidak boleh menjadi faktor selain 1.000 g.
- [x] Perbarui biaya rata-rata saat penerimaan diposting.
- [x] Riwayat supplier, tanggal, batch, dan kedaluwarsa tetap tersimpan pada data penerimaan.
- [x] Tolak pembelian langsung untuk SKU yang stoknya dihitung dari resep.

### Resep dan penjualan

- [x] Hitung HPP resep dari biaya rata-rata bahan dan kuantitas resep.
- [x] Simpan biaya SKU yang dijual pada sale item agar HPP transaksi stabil saat biaya bahan berubah.
- [x] Konsumsi bahan tetap atomik dan tercatat untuk checkout kasir serta self-order.

### Stock opname

- [x] Sediakan endpoint opname untuk stok SKU langsung.
- [x] Simpan stok sistem, stok fisik, selisih, pengguna, waktu, dan catatan.
- [x] Terapkan selisih atomik serta catat mutasi `ADJUSTMENT` dan jurnal penyesuaian.
- [x] Tampilkan sepuluh opname terbaru beserta selisih di halaman inventory.

### Dokumentasi dan verifikasi

- [x] Perbarui proto, generated code, Swagger, dan dokumentasi API.
- [x] Typecheck frontend berhasil.
- [x] Build handler, service inventory, purchasing, sale, self-order, accounting, repository, dan expense berhasil.
- [x] Tambahkan tes konversi satuan dan jalankan tes inventory, sale, self-order, serta purchasing (86 tes lulus).
- [x] Tes accounting terkait lulus (8 tes pada 3 paket).
- [x] Tambahkan assertion integrasi untuk HPP resep dan weighted average.
- [x] Tambahkan tes integrasi stocktake yang memeriksa perubahan saldo dan histori.
- [ ] Tes integrasi berbasis PostgreSQL belum dijalankan karena `TEST_DATABASE_DSN` tidak tersedia.
- [x] Build handler berhasil.
- [ ] Build seluruh repo tertahan karena aset `cmd/swagger/swagger-ui/*` tidak tersedia.

## Risiko dan batasan

- SKU lama dengan nama unit bebas perlu dipetakan ke dimensi yang benar sebelum aturan baru diterapkan.
- Weighted average memakai harga purchase order pada saat goods receipt diposting. Selisih invoice tetap dicatat dalam akuntansi, tetapi penilaian ulang biaya stok setelah invoice belum termasuk tahap ini.
- Jumlah stok dan takaran resep masih integer; gunakan gram/ml utuh sampai kontrak desimal tersedia.
- Konversi mg ke g belum didukung karena memerlukan faktor pecahan; input tersebut ditolak.
- FIFO dan pengeluaran bahan per lot belum diaktifkan. Batch dan kedaluwarsa tetap tersedia dari riwayat penerimaan.
- Foto bukti pembelian via R2 adalah perubahan terpisah dan tidak termasuk cakupan plan ini.
