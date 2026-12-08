# Finance & Accounting — modul 1.1–1.7

Grup menu **💼 Finance & Accounting** di `src/components/Dashboard.jsx`. Akses per menu diatur Super Admin di modul **Roles**
(`fin-gl`, `fin-apar`, `fin-cash`, `fin-budget`, `fin-tax`, `fin-assets`, `fin-closing`; lihat `permissions.go`).
Role bawaan yang belum pernah disimpan di Roles mendapat menu baru otomatis (Admin & Manager); **role yang sudah disimpan perlu dicentang ulang**.

| Menu | Frontend (`src/modules/finance/`) | Backend (`handlers/`) | Koleksi Firestore |
|---|---|---|---|
| 1.1 General Ledger | `GlModule.jsx` | `fin_core.go`, `fin_gl.go` | `gl_accounts`, `gl_account_map`, `gl_journals`, `gl_periods`, `fin_settings` |
| 1.2 AP & AR | `AparModule.jsx` | `fin_apar.go` | `ap_payment_runs`, `ar_invoices` (+ memakai `purchase_invoices`, `ap_ledger`) |
| 1.3 Cash & Bank | `CashModule.jsx` | `fin_cash.go` | `bank_accounts`, `cash_txns`, `bank_statement_lines`, `bank_reconciliations` |
| 1.4 Budgeting & Reporting | `BudgetModule.jsx` | `fin_budget.go` | `fin_budgets` (terpisah dari `budgets` milik Procurement) |
| 1.5 Tax | `TaxModule.jsx` | `fin_tax.go` | `tax_codes`, `tax_entries`, `tax_filings` |
| 1.6 Asset & Depreciation | `AssetsModule.jsx` | `fin_assets.go` | `asset_categories`, `fixed_assets`, `asset_depreciations` |
| 1.7 Closing & Reconciliation | `ClosingModule.jsx` | `fin_closing.go` | `fin_closings`, `prepaid_expenses` (+ `gl_periods`) |

## Cara kerja inti
- **Bagan akun** (kode `X-NNNN`, digit pertama = jenis) diisi lewat tombol *Isi bagan akun standar* (Admin). Kode payroll lama (5-1100, 2-1100…) sudah tercakup.
- **Jurnal dari modul lama** (invoice & pembayaran pembelian, stok, opname, transfer, payroll, produksi, costing) dibawa ke GL lewat **Sinkronisasi** yang idempoten
  (ID dokumen jurnal = kunci sumber). Nama akun modul lama dipetakan ke kode akun (tab *Sinkronisasi modul*); dokumen dengan akun belum terpetakan atau periode tertutup dilewati dan dilaporkan.
  Modul Finance (AR, kas, aset, pajak, penutupan) memposting jurnal langsung ke GL.
- **Periode**: jurnal ditolak di periode yang sudah ditutup dari semua jalur. Penutupan berurutan, dengan validasi otomatis, checklist, persetujuan, snapshot laporan, dan jurnal penutup tahun (Desember).
- **Approval** (Manager/Admin/Super Admin; pembuat tidak boleh menyetujui miliknya sendiri, kecuali Super Admin): jurnal (ambang), payment run (selalu), transaksi kas (ambang/transfer), aset, anggaran (review Finance → persetujuan Admin), penutupan.
- **Anggaran terkontrol**: kebijakan *warn / approval / block* (Pengaturan GL) dievaluasi pada jurnal manual dan pengeluaran kas ber-cost center.

## Catatan & batasan
- Tarif pajak bawaan hanya contoh; format ekspor CSV bersifat generik (bukan format e-Faktur resmi).
- Pembayaran gaji (kas keluar) tidak dijurnal oleh Payroll: catat lewat Cash & Bank dengan akun lawan 2-1100 Hutang Gaji.
- Akun persediaan modul lama dipetakan ke satu akun (1-1400) agar sejalan dengan nilai Inventory; "Persediaan / Biaya Pembelian" dipetakan ke 2-1510 (GRNI). Ubah di pemetaan bila kebijakan akuntansi berbeda.
- Laporan GL membaca seluruh jurnal terposting pada setiap permintaan — cukup untuk volume menengah; pertimbangkan saldo teragregasi bila data sangat besar.
