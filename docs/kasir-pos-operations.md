# Kasir dan POS

## Checkout

Checkout manual dan self-order QR menyimpan kanal (`DINE_IN`, `TAKEAWAY`, `DELIVERY`, atau `OTHER`). Pesanan dine-in membutuhkan meja aktif milik toko. Harga harus sama dengan harga produk/SKU terkini; pajak, service charge, dan aturan diskon diambil dari pengaturan toko di server. Menu QR menampilkan tarif yang sama sebagai estimasi sebelum order dikirim.

Contoh checkout dengan dua metode pembayaran:

```json
{
  "store_id": "<store-uuid>",
  "order_channel": "TAKEAWAY",
  "discount": 10,
  "discount_type": "PERCENT",
  "items": [
    { "product_id": "<product-uuid>", "sku_id": "<sku-uuid>", "quantity": 2, "unit_price": 25000 }
  ],
  "payments": [
    { "payment_method": "CASH", "amount": 20000 },
    { "payment_method": "CARD", "amount": 35500, "reference": "EDC-123" }
  ]
}
```

`payments` disimpan sebagai baris pembayaran terpisah. Jumlah tender harus menutup grand total; kembalian dihitung server. Kolom `tax_rate` dari request tidak mengubah pajak transaksi.

## Order meja

- `POST /api/v1/sales/{id}/table` memindahkan pesanan dine-in yang masih `PENDING` ke meja aktif.
- `POST /api/v1/sales/{targetId}/merge` menerima `source_id` dan `reason`. Kedua order harus pending dan berada pada shift/kasir, kanal, toko, dan snapshot aturan harga yang sama. Order asal tetap ada sebagai record `CANCELLED` dengan relasi `parent_sale_id`.
- `POST /api/v1/sales/{id}/split` menerima `items: [{"sale_item_id":"<uuid>","quantity":1}]`. Item dan kuantitas dipindahkan ke invoice pending baru. Sisakan sedikitnya satu item pada order asal.

Ketiga operasi mengunci order di dalam transaksi dan menolak order berstatus terminal.

## Void dan refund

`POST /api/v1/sales/{id}/cancel` dan `/refund` membutuhkan `reason` yang tidak kosong. Pembatalan hanya menerima order pending; sale paid harus direfund. Baris sale dan payment tidak dihapus.

Refund dialokasikan kembali ke metode pembayaran asli dan dicatat di `sale_refunds`. Refund QRIS meminta refund ke Midtrans dengan refund key tersimpan; bila permintaan provider gagal, sale tetap paid dan refund tetap dapat ditinjau/diulang. Respons Midtrans yang menerima permintaan dicatat `PENDING`; status berubah menjadi `COMPLETED` hanya setelah status provider menyertakan konfirmasi bank. Pastikan URL notifikasi Midtrans mengarah ke endpoint payment notification aplikasi.

## Shift kasir

`POST /api/v1/cashier/shifts/{shiftId}/cash-movements` menerima `type` (`IN`/`OUT`), `amount` positif, `reason`, dan referensi opsional. Catatan append-only hanya dapat dibuat pada shift terbuka milik kasir.

Saldo kas yang diharapkan dihitung server:

```text
opening_cash + cash_sales + cash_in - cash_out - cash_refund
```

Penutupan menyimpan angka rekonsiliasi dan mengubah review status menjadi `PENDING` bila selisih lebih dari satu sen. Admin/manager meninjau melalui `POST /api/v1/cashier/shifts/{id}/review` dengan `status` `APPROVED` atau `REJECTED`; penolakan membutuhkan catatan.

Migrasi fitur ini: `000036_pos_checkout_rules`.
