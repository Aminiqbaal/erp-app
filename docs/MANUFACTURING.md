# Manufacturing & Production (Manufaktur) — modul 5.1–5.7

Grup menu **🏭 Manufacturing & Production** di `src/components/Dashboard.jsx`. Akses per menu diatur Super Admin di modul **Roles**
(id menu sama dengan `backend/internal/handlers/permissions.go`). Role bawaan yang belum pernah disimpan di Roles mendapat
menu baru otomatis (Admin: semua, Manager: semua, Karyawan: BOM/MRP/Planning/Order/Work Center/QC). **Role yang sudah
disimpan Super Admin perlu dicentang ulang untuk menu baru.**

| Menu (id) | Frontend | Backend | Koleksi Firestore |
|---|---|---|---|
| 5.1 BOM (`mfg-bom`) | `BomModule.jsx` | `mfg_bom.go` | `boms` |
| 5.2 MRP (`mfg-mrp`) | `MrpModule.jsx` | `mfg_mrp.go` | `mrp_runs` |
| 5.3 Production Planning (`mfg-planning`) | `PlanningModule.jsx` | `mfg_planning.go` | `production_plans` |
| 5.4 Work/Production Order (`mfg-orders`) | `OrdersModule.jsx` | `mfg_orders.go`, `mfg_orders_exec.go` | `production_orders` |
| 5.5 Work Center (`mfg-workcenter`) | `WorkCenterModule.jsx` | `mfg_workcenter.go` | `work_centers`, `wc_downtimes` |
| 5.6 Quality Control (`mfg-quality`) | `QualityModule.jsx` | `mfg_quality.go` | `qc_specs`, `qc_inspections` |
| 5.7 Costing & Scrap (`mfg-costing`) | `CostingModule.jsx` | `mfg_costing.go` | `cost_standards`, `production_costings`, `mfg_settings/costing` |

## Alur end-to-end
BOM (disetujui, versi, tanggal berlaku) → MRP (demand + Sales Order terbuka → planned order beli/produksi/transfer → approval → PR/transfer/production order draft)
→ Production Planning (target, kapasitas work center, material, jadwal prioritas; approval bila ada peringatan → rilis ke production order)
→ Production Order (cek kesiapan → approval → rilis → ambil material [stok keluar] → lapor hasil/scrap [stok masuk barang jadi] → QC → tutup)
→ Costing (biaya standar vs aktual, selisih, scrap, posting).

## Aturan penting
- Semua pergerakan stok memakai `postMoves` (inventory): saldo gudang/bin, batch/serial, kartu stok, penilaian ikut konsisten. Kuantitas stok bilangan bulat → material order dibulatkan ke atas.
- Barang jadi masuk stok pada **biaya standar**; selisih terhadap biaya aktual dihitung di 5.7.
- Produk yang punya spesifikasi QC titik `final`: hasil baik **ditahan** (belum masuk stok) sampai inspeksi lulus / keputusan manajer.
- Approval: Manager/Admin/Super Admin; pembuat dokumen tidak dapat menyetujui miliknya sendiri (kecuali Super Admin).
- Sales Order tidak punya status penyelesaian: sisa permintaan MRP = qty SO − stock-out terposting yang mereferensikan SO; SO > 14 hari lewat diabaikan.
- Perubahan BOM disetujui hanya lewat "Buat versi baru"; menyetujui versi baru otomatis mengakhiri versi lama sehari sebelum tanggal berlaku.
- Tidak ada query komposit Firestore baru (hanya filter satu field) sehingga tidak perlu menambah index.

## Dependensi antar-berkas (hook)
`createProdOrderFromPlan` / `createProdOrdersFromMRP` (mfg_orders.go) ← dipanggil 5.3 / 5.2;
`qcOutputRequirement` / `createOutputInspection` (mfg_quality.go) ← dipanggil 5.4; `applyQCDecision` (mfg_orders_exec.go) ← dipanggil 5.6;
`productionStdCost` (mfg_costing.go) ← dipanggil 5.4.
