# React + Vite

This template provides a minimal setup to get React working in Vite with HMR and some Oxlint rules.

Currently, two official plugins are available:

- [@vitejs/plugin-react](https://github.com/vitejs/vite-plugin-react/blob/main/packages/plugin-react) uses [Oxc](https://oxc.rs)
- [@vitejs/plugin-react-swc](https://github.com/vitejs/vite-plugin-react/blob/main/packages/plugin-react-swc) uses [SWC](https://swc.rs/)

## React Compiler

The React Compiler is not enabled on this template because of its impact on dev & build performances. To add it, see [this documentation](https://react.dev/learn/react-compiler/installation).

## Expanding the Oxlint configuration

If you are developing a production application, we recommend using TypeScript with type-aware lint rules enabled. Check out the [TS template](https://github.com/vitejs/vite/tree/main/packages/create-vite/template-react-ts) for information on how to integrate TypeScript and Oxlint's TypeScript related rules in your project.

## Modul Sales & Distribution

Menggantikan grup menu lama "Penjualan". **Products** dan **Products Type** dipindahkan ke grup **Inventory & Warehouse** (master barang berdampingan dengan stok); ID menu tidak berubah sehingga izin role yang sudah ada tetap berlaku.

| Menu | Fungsi |
|---|---|
| Customer Management (`customers`) | 4.1 — identitas, alamat penagihan & pengiriman, pajak (PKP/NPWP), termin, limit kredit, wilayah/segmen/sales; cek kelengkapan & duplikasi (nama/NPWP memblokir, email/telepon memberi peringatan); alur draft → approval → aktif; blokir/nonaktifkan; histori perubahan |
| Quotation (`sd-quotations`) | 4.2 — penawaran dengan harga dari price list + diskon, masa berlaku, approval bila di luar kewenangan, kirim → disepakati/ditolak pelanggan → konversi ke SO |
| Sales Order (`sales-orders`) | 4.2 — SO draft → pemeriksaan stok (setelah alokasi SO lain), batas kredit, harga, tanggal kirim → approval bila perlu → alokasi stok & harga terkunci → dalam pengiriman → terkirim → selesai; PDF/Template SO tetap |
| Pricing & Discount (`sd-pricing`) | 4.3 — price list (semua/customer/segmen/wilayah, periode, qty minimum), aturan diskon, batas kewenangan diskon Staff/Manager/Admin, margin minimum, audit trail perubahan harga |
| Delivery Order (`sd-delivery`) | 4.4 — DO dari SO (qty ≤ sisa, stok gudang dicek, bin/batch dialokasikan FEFO/FIFO), picking → packing → validasi petugas → kirim (stock-out diposting atomik, qty terkirim SO bertambah) → bukti serah terima |
| Sales Invoice (`sd-invoices`) | 4.5 — memakai mesin piutang (AR) Finance (`ar_invoices`); dasar penagihan qty terkirim atau qty pesanan (kebijakan), opsional per DO; penerimaan pembayaran tetap di Finance → Piutang |
| Return & Credit Note (`sd-returns`) | 4.6 — retur barang/klaim nilai dengan cek periode klaim, approval, penerimaan gudang (layak jual → stok bertambah / karantina / tolak), credit note (approval di atas ambang) yang mengurangi piutang atau menjadi saldo kredit pelanggan + jurnal + pajak |
| Sales Performance Report (`sd-reports`) | 4.7 — KPI (pesanan, kirim, invoice, retur, penjualan bersih, penerimaan, margin), per periode/produk/pelanggan/wilayah/sales, pembanding periode sebelumnya, target bulanan, tindak lanjut penyimpangan, ekspor CSV |

Kebijakan (menu Pricing & Discount → *Kewenangan & Margin*, Admin): batas diskon, margin minimum, mode batas kredit (blokir / peringatan / approval Admin), mode stok, dasar penagihan, ambang approval SO & credit note, periode klaim retur, approval customer baru.

Catatan perilaku:
- Jenis approval baru (`customer`, `quotation`, `so`, `sreturn`, `creditnote`) memakai engine approval Procurement; aturan approval per nominal dapat diatur di Anggaran & Aturan Approval.
- SO lama (tanpa status) tetap dapat dikirim/ditagih/diretur; statusnya tidak diubah otomatis. Stock-out manual lama dengan referensi SO tidak ikut mengurangi sisa kirim DO.
- Stok untuk SO dialokasikan secara logis (tersedia = stok − sisa SO disetujui); DO memegang bin/batch sampai dikirim atau dibatalkan.
- Qty terkirim hanya bertambah lewat DO; DO yang sudah dikirim tidak dibatalkan (koreksi lewat retur/credit note).
- Peran yang sudah punya izin kustom (Roles) perlu diberi menu baru: `sd-quotations`, `sd-pricing`, `sd-delivery`, `sd-invoices`, `sd-returns`, `sd-reports`. Bawaan: Manager semua; Staff Quotation, Delivery, Return.
- MRP, forecast, monitoring, dan replenishment hanya menghitung SO yang sah (bukan draft/menunggu approval/ditolak/dibatalkan) dan mengurangi sisa kebutuhan dengan qty terkirim lewat DO.

## Modul CRM

Grup menu baru **CRM** (menu: `crm-leads`, `crm-contacts`, `crm-pipeline`, `crm-tickets`, `crm-campaigns`, `crm-retention`) yang terhubung ke Customer, Quotation/SO, Invoice, dan Retur dari modul Sales & Distribution.

| Menu | Fungsi |
|---|---|
| Lead & Prospect | 8.1 — lead dari website/kampanye/referral/sales/event; cek duplikasi (email/telepon); kualifikasi skor BANT (minimum skor diatur); status new → contacted → qualified / unqualified / nurturing → converted; rencana tindak lanjut; konversi menjadi opportunity |
| Customer Contact History | 8.2 — catatan interaksi per customer/lead/peluang (tanggal, kanal, topik, hasil), tindak lanjut + PIC, visibilitas team/private, agenda tindak lanjut gabungan (kontak, lead, peluang, retensi), evaluasi aktivitas Manager |
| Sales Pipeline | 8.3 — papan peluang per tahap, probabilitas per tahap (dapat di-override), nilai pipeline terbobot, forecast per bulan, win rate, funnel & konversi antar tahap, peluang macet, tinjauan Manager, won/lost. **Won** menautkan customer yang ada atau membuat customer baru berstatus draft (lengkapi & setujui di Customer Management) dan opsional menautkan quotation |
| Customer Service & Complaint | 8.4 — ticket keluhan: prioritas & tim otomatis dari kategori, target SLA respons/penyelesaian, penugasan, catatan investigasi, eskalasi ke supervisor, solusi, konfirmasi penyelesaian, tutup dengan akar masalah; laporan SLA, backlog per tim, Pareto akar masalah, keluhan berulang |
| Campaign Management | 8.5 — rencana kampanye (tujuan, target, anggaran, kanal, segmen), daftar target dari segmen (customer aktif dan/atau lead), **approval** (engine approval, nilai = anggaran), jalankan, catat respons per target atau respons baru (menjadi lead untuk sales), laporan efektivitas (biaya per lead, respons, peluang, won, ROI) |
| Customer Retention | 8.6 — skor risiko pelanggan dari lama tidak membeli, pola pembelian, penurunan nilai 12 bulan, keluhan, retur, dan interaksi; status churn; rencana retensi per pelanggan dengan tindak lanjut & hasil; evaluasi program (pembelian ulang setelah rencana, retained rate) |

Pengaturan (menu Sales Pipeline → *Pengaturan CRM*, Admin): probabilitas tahap, batas peluang macet, skor BANT minimum, SLA per prioritas, prioritas & tim bawaan per kategori keluhan, batas tidak aktif/churn, ambang penurunan nilai.

Catatan perilaku:
- Jenis approval baru `campaign` memakai engine approval Procurement (aturan per nominal dapat diatur di Anggaran & Aturan Approval).
- SLA dihitung dalam jam kalender dan tidak ada penjadwal otomatis: ticket yang melewati SLA ditandai "perlu eskalasi" saat daftar dibuka.
- Skor retensi dihitung saat halaman dibuka dari data SO sah, ticket, kontak, invoice jatuh tempo, dan retur — tidak disimpan.
- Peran dengan izin kustom perlu diberi menu CRM baru. Bawaan: Manager semua menu CRM; Staff Lead, Contact History, Pipeline, dan Customer Service. Review peluang dan ringkasan aktivitas khusus Manager/Admin.

## Modul Project Management

Grup menu baru **Project Management** (menu: `pm-projects`, `pm-tasks`, `pm-resources`, `pm-budget`, `pm-costs`, `pm-progress`, `pm-profit`). Terhubung ke Procurement (cost center), Finance (invoice & credit note AR), HR (karyawan dan cuti disetujui), dan Sales (customer, Sales Order).

| Menu | Fungsi |
|---|---|
| Project Planning | 9.1 — pengajuan proyek + business case → approval manajemen → penunjukan PM → scope, deliverable, stakeholder → tinjauan stakeholder (sign-off) → **baseline** (jadwal, bobot task, biaya). Setelah baseline: jadwal akhir, nilai kontrak, dan anggaran hanya lewat **change control** (jadwal / anggaran / lingkup; approval; diterapkan ke proyek). Charter dapat dicetak; re-baseline oleh Manager |
| Task & Milestone | 9.2 — WBS hierarkis (kode 1.2.3), PIC, durasi, estimasi jam, prioritas, dependensi finish-to-start (tanpa siklus; task tidak bisa dimulai sebelum predecessor selesai). PIC melapor progres/hambatan; **Manager memverifikasi** (bukti wajib untuk 100%). Milestone dengan kriteria penerimaan; tercapai bila semua kriteria terpenuhi dan task terkait selesai. Papan task, Gantt, penanda terlambat/mendekati tenggat |
| Resource Allocation | 9.3 — master sumber daya (tenaga kerja terhubung karyawan HR, peralatan), kompetensi, kapasitas/hari, tarif/jam. Alokasi per proyek/periode/jam per hari dengan **deteksi konflik kapasitas** (cuti HR yang disetujui mengurangi kapasitas; mode blokir/peringatan), approval, penyesuaian oleh Manager. Ketersediaan, **timesheet** aktual (disetujui Manager → biaya tenaga kerja), laporan utilisasi |
| Project Budgeting | 9.4 — anggaran per work package dan kategori; persetujuan Finance/manajemen (engine approval); total yang disetujui = baseline biaya; penggunaan anggaran vs aktual vs komitmen |
| Cost Tracking | 9.5 — aktual & komitmen dari timesheet disetujui, procurement (PO terbuka, PR, invoice supplier **lewat cost center** proyek), dan entri biaya manual yang diverifikasi (maker-checker). Alokasi overhead (%), earned value (EV, CPI, SPI), **EAC/ETC/VAC**, peringatan ambang anggaran |
| Progress Monitoring | 9.6 — dashboard portofolio RAG (hijau/kuning/merah), SPI/CPI, progres terverifikasi vs rencana baseline, task terlambat, prakiraan tanggal selesai, milestone mendekati tenggat, issue/risk/action log (skor risiko P×I), **pemindaian otomatis** keterlambatan/hambatan/pembengkakan biaya menjadi issue (tanpa duplikasi), laporan status ke stakeholder (snapshot metrik) |
| Project Profitability | 9.7 — P&L proyek dengan tiga metode pengakuan pendapatan (persentase penyelesaian / milestone tercapai / invoice ditagihkan setelah credit note), margin berjalan, proyeksi biaya akhir (EAC) dan profit akhir vs target margin, portofolio proyek |

Pengaturan (menu Project Planning, Admin): alokasi overhead, ambang peringatan anggaran, PR/sisa jam alokasi sebagai komitmen, mode kelebihan beban, tarif bawaan, target margin bawaan, hari peringatan tenggat.

Catatan perilaku:
- Jenis approval baru: `project`, `pmbudget`, `pmchange`, `pmalloc` (engine approval Procurement; aturan per nominal di Anggaran & Aturan Approval).
- Satu proyek ditautkan ke satu cost center agar biaya procurement masuk otomatis; tanpa cost center, biaya pembelian dicatat sebagai entri biaya manual.
- Progres resmi hanya memakai **progres terverifikasi** Manager; progres yang dilaporkan PIC ditampilkan terpisah.
- Pendapatan metode *invoiced* memakai Sales Order yang ditautkan pada proyek (subtotal invoice terbit dikurangi credit note).
- Belum ada jalur kritis (critical path) otomatis, dependensi selain finish-to-start, atau sinkronisasi timesheet dengan absensi HR.
- Peran dengan izin kustom perlu diberi menu PM baru. Bawaan: Manager semua; Staff Task & Milestone, Resource Allocation (timesheet), dan Progress Monitoring. Verifikasi progres/biaya/timesheet dan re-baseline khusus Manager/Admin.

## Modul Reporting & Business Intelligence

Grup menu baru **Reporting & BI** (menu: `bi-dashboard`, `bi-ops`, `bi-finance`, `bi-sales-inv`, `bi-analytics`, `bi-budget`, `bi-export`). Modul ini **membaca data modul sumber** (tidak menyalin data) lewat katalog laporan seragam; tampilan layar, ekspor, dan laporan terjadwal memakai hasil yang sama.

| Menu | Fungsi |
|---|---|
| Dashboard KPI | 10.1 — definisi KPI (kode, metrik, target, arah, periode, pemilik) dengan 16 metrik bawaan lintas modul: margin laba bersih, arus kas, piutang jatuh tempo (Finance); ketepatan waktu supplier, selisih biaya pembelian (Procurement); perputaran stok, stockout, akurasi stok (Inventory); penjualan, pencapaian target, pertumbuhan (Sales); ketepatan kirim, biaya per kirim (Logistics); efisiensi & cacat produksi (Manufacturing); SLA keluhan, win rate (CRM); SPI proyek. Nilai vs target vs periode sebelumnya, status hijau/kuning/merah, **drill-down transaksi**, tren 6 bulan, daftar KPI yang butuh tindak lanjut, dan tindak lanjut ber-PIC/tenggat. Admin dapat membuat KPI contoh sekali klik |
| Operational Reports | 10.2 — SO outstanding, pengiriman belum ditagih, piutang & hutang jatuh tempo, PO outstanding, pengecualian DO, ticket & SLA, task proyek terlambat, stok di bawah titik pesan ulang, dokumen menunggu approval |
| Financial Reports | 10.3 — trial balance, laba rugi, neraca, arus kas dari laporan Finance/GL. **Snapshot → catatan tinjauan Finance → pemeriksaan periode sudah ditutup → approval → diterbitkan** (nomor FR-YYYYMM-0001) |
| Sales & Inventory Reports | 10.4 — penjualan per periode/produk/pelanggan/wilayah/sales dengan pembanding periode lalu, retur, pergerakan stok (FIFO), slow-moving, inventory aging, perputaran, risiko kehabisan stok |
| Data Analytics | 10.5 — tren + proyeksi (regresi linear), segmentasi RFM, klasifikasi ABC, deteksi anomali (z-score/IQR), korelasi antar deret, pemeriksaan kualitas data master, **rekomendasi berbasis aturan**, dan pencatatan keputusan dengan **pemantauan efeknya** (nilai metrik saat keputusan vs saat ditinjau) |
| Budget vs Actual | 10.6 — anggaran GL (versi disetujui di Finance) vs General Ledger, anggaran proyek vs aktual+komitmen+forecast, target vs realisasi penjualan; selisih nominal & %, penanda di luar toleransi, **penjelasan pemilik anggaran**, tindakan korektif / permintaan revisi / penutupan oleh Manager |
| Export & Scheduled Reports | 10.7 — ekspor **.xlsx asli**, PDF, dan CSV dari laporan apa pun; jadwal harian/mingguan/bulanan (WIB) dengan periode relatif, penerima email dan/atau inbox aplikasi; scheduler, log setiap pembuatan/pengiriman (termasuk ekspor manual), unduh ulang, ulangi yang gagal, ringkasan kesehatan, dan penonaktifan otomatis jadwal yang gagal berturut-turut |

Pengaturan (Dashboard KPI → Pengaturan BI, Admin): ambang kuning KPI, toleransi selisih anggaran, ambang anomali, batas baris ekspor, scheduler aktif, batas gagal berturut-turut.

Catatan teknis & perilaku:
- **Hak akses:** setiap laporan menyebut menu modul sumbernya; user hanya melihat/mengekspor laporan bila punya salah satu menu sumber (Admin: semua). Jadwal berjalan dengan hak akses pembuatnya dan gagal bila haknya hilang.
- **Email:** kirim lewat SMTP bila env `SMTP_HOST`, `SMTP_PORT` (587), `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM` diisi; tanpa itu pengiriman email dicatat gagal dan hanya inbox yang berfungsi.
- **Scheduler:** berjalan di dalam proses server (cek tiap menit, dengan kunci agar tidak ganda antar instance). Pada Cloud Run gunakan minimal 1 instance, atau panggil `POST /api/bi/schedules/run-due` secara berkala dari penjadwal eksternal.
- File hasil jadwal disimpan di Firestore bila ≤ 900 KB; yang lebih besar tetap tercatat di log namun harus dibuat ulang.
- PDF memakai tata letak tabel sederhana (font Helvetica; karakter di luar Latin-1 tampil sebagai `?`); gunakan Excel untuk data besar.
- Metrik KPI adalah daftar bawaan di kode; metrik baru perlu penambahan di `bi_kpi.go`. Model data belum memiliki dimensi perusahaan/cabang, sehingga filter berdasarkan periode (dan tipe produk pada pergerakan stok).
- Perhitungan definisi: penjualan bersih = subtotal invoice terbit − credit note terbit; stok dan persediaan memakai FIFO dari mutasi stok; proyeksi tren adalah ekstrapolasi linear sederhana.
- Peran dengan izin kustom perlu diberi menu BI baru. Bawaan: Manager semua menu BI; Staff Dashboard KPI, Operational Reports, dan Sales & Inventory Reports. Pembuatan/ubah definisi KPI, tindakan korektif anggaran, dan jadwal laporan khusus Manager/Admin (jadwal: Admin).

## Modul Procurement & Purchasing

Menu (grup **Modul Procurement & Purchasing**, hak akses diatur di modul Roles):

| Menu | Fitur |
|---|---|
| Purchase Requisition (`proc-requisitions`) | PR: item/jumlah/tgl kebutuhan/cost center, validasi produk & stok, cek anggaran, approval, tindak lanjut (RFQ/PO) |
| RFQ & Penawaran (`proc-rfq`) | RFQ dari PR disetujui, undang supplier aktif, catat penawaran, evaluasi berbobot (harga/kualitas/lead time/termin), pemenang (+approval), buat PO |
| Master Supplier (`proc-suppliers`) | Pendaftaran, dokumen legal + verifikasi, kualifikasi (approval), blokir/nonaktif, komplain, evaluasi berkala, performa |
| Purchase Order (`purchase-orders`) | PO draft → approval → terbit → konfirmasi supplier → pemantauan pemenuhan; PO lama (tanpa status) tetap bisa dipakai |
| Goods Receipt (`proc-receipts`) | Penerimaan terhadap PO, exception (kurang/lebih/rusak/salah barang), approval, stok bertambah sebesar qty lolos periksa |
| Purchase Invoice (`proc-invoices`) | Registrasi invoice, matching PO–GR–invoice, deteksi duplikasi, approval/posting, utang usaha (jurnal), pembayaran |
| Approval & Budget Control (`proc-approvals`) | Antrean approval lintas dokumen, laporan penggunaan anggaran (CSV), performa supplier |
| Anggaran & Aturan Approval (`proc-budget`) | Cost center (+pemilik anggaran), anggaran tahunan, aturan approval (nominal/kategori/cost center), kebijakan |

**Alur approval.** Approver ditentukan saat dokumen diajukan: aturan paling spesifik (cost center + kategori) lalu batas nominal tertinggi; tanpa aturan dipakai bawaan
(PR/PO < Rp 25 jt: Manager; ≥ 25 jt: + Admin; PO ≥ 100 jt: + Super Admin). Tahap `budget_owner` = pemilik anggaran cost center (fallback Manager).
Pembuat dokumen tidak dapat menyetujui dokumen sendiri (kecuali Super Admin). Keputusan: setujui / tolak / minta revisi, semua tercatat di `history`.

**Kontrol anggaran.** Pemakaian = komitmen PR (menunggu/disetujui, belum di-PO) + komitmen PO (nilai PO aktif − sudah ditagih) + realisasi (invoice diposting).
Bila tidak cukup, kebijakan (menu Kebijakan): `block` (ditolak), `warn` (lanjut dengan peringatan), `exception` (default; wajib alasan + approval Admin tambahan).

**Koleksi Firestore baru** (hanya diakses backend): `suppliers`, `purchase_requisitions`, `rfqs`, `goods_receipts`, `purchase_invoices`, `ap_ledger`,
`cost_centers`, `budgets` (`{costCenterId}_{tahun}`), `approval_rules`, `procurement_settings/main`, `stock_movements`. `purchase_orders` diperluas. Tidak memerlukan composite index.

**Catatan penerapan.**
- Role yang sudah punya pengaturan menu kustom (`role_permissions`) tidak otomatis mendapat menu baru — aktifkan di modul Roles.
- Urutan setup: cost center → anggaran → (opsional) aturan approval → supplier (lengkapi dokumen NPWP & NIB, verifikasi, approval) → PR → RFQ/PO → GR → invoice.
- Dokumen legal supplier disimpan sebagai metadata + referensi arsip (belum ada unggah file).
- GR yang sudah diposting belum bisa dibalik (retur); gunakan Tutup PO / penyesuaian stok manual.

## Modul Logistics & Supply Chain Management

Grup menu **Modul Logistics & Supply Chain** (hak akses per menu di modul Roles; role dengan pengaturan menu kustom perlu mengaktifkannya):

| Menu | Fitur |
|---|---|
| Shipment & Delivery Planning (`log-shipments`) | Permintaan pengiriman (opsional dari Sales Order), pengelompokan otomatis (rute/prioritas/kapasitas), rencana pengiriman dengan validasi kapasitas, kesiapan barang (stok), dan ketersediaan transportasi, lalu approval |
| Transportation Management (`log-transport`) | Master carrier + tarif, perbandingan opsi (biaya/kapasitas/transit/SLA/on-time historis), penugasan carrier atau armada sendiri, surat jalan + instruksi, pemantauan hambatan, biaya aktual, rekonsiliasi, performa pengiriman |
| Fleet Management (`log-fleet`) | Register kendaraan, dokumen (STNK/KIR/Pajak memblokir penugasan bila kedaluwarsa), jadwal perawatan (km/hari), mulai/selesai perawatan, log penggunaan (jarak/BBM/kejadian), pengingat, utilisasi & biaya |
| Shipment Tracking (`log-tracking`) | Timeline event (manual/GPS/aplikasi/carrier), ETA + riwayat perubahan, peringatan keterlambatan, konfirmasi penerimaan + bukti serah terima, laporan ketepatan waktu |
| Demand Forecasting (`log-forecast`) | Forecast dari histori Sales Order (rata-rata bergerak, berbobot, eksponensial, tren linear), penyesuaian planner + alasan, rencana penjualan, approval, publikasi ke MRP/procurement/inventory, akurasi (WAPE/MAPE/bias), rencana kebutuhan |
| Supplier Lead Time (`log-leadtime`) | Lead time aktual dari PO & Goods Receipt (definisi awal/akhir dapat dipilih), vs komitmen & standar, per supplier/produk, penerapan parameter lead time |
| Supply Chain Monitoring (`log-monitor`) | KPI terpadu, daftar exception (stockout, supplier terlambat, pengiriman, armada, approval tertahan), tindakan mitigasi + evaluasi efektivitas, laporan risiko (CSV) |

**Alur status.** Shipment: `requested → planned → approved → in_transit → delivered|failed`. Rencana: `draft → pending_approval → approved → in_execution → completed`
(memakai engine approval Procurement, tipe `shipplan`; forecast tipe `forecast`; aturan approval dapat diatur di menu Anggaran & Aturan Approval).
Transport order: `draft → assigned → docs_issued → in_transit → delivered → closed`. Saat semua shipment pada rencana selesai, rencana & transport order otomatis ditutup dan kendaraan dilepas.

**Koleksi Firestore baru** (hanya diakses backend): `shipments`, `shipment_plans`, `carriers`, `transport_orders`, `vehicles`, `vehicle_logs`, `forecasts`, `sc_actions`. Tanpa composite index.

**Batasan yang disengaja.**
- Berat/volume per unit diisi pada permintaan pengiriman (master produk belum memiliki atribut tersebut).
- Pengiriman tidak mengurangi stok otomatis (stok Sales Order dikelola modul penjualan yang ada).
- Update GPS/carrier dimasukkan lewat endpoint event (`source: gps|carrier|app`); belum ada integrasi perangkat GPS langsung.
- Modul produksi belum ada di aplikasi, sehingga indikator produksi pada monitoring ditandai belum terintegrasi.
- Lead time produk (`leadTimeDays`) default 14 hari bila belum diatur.

## Modul Inventory & Warehouse Management

Grup menu **Modul Inventory & Warehouse** (aktifkan per role di modul Roles):

| Menu | Fitur |
|---|---|
| Warehouse & Bin Location (`inv-warehouse`) | Gudang → zona → rak → bin (kapasitas, jenis material diizinkan, blokir), peta lokasi + utilisasi, putaway dengan rekomendasi bin, instruksi picking FEFO/FIFO, pindah antar-bin, saldo per lokasi |
| Stock In / Stock Out (`inv-stock`) | Transaksi masuk/keluar dengan alasan & dokumen sumber (Sales Order/manual), validasi stok tersedia, approval di atas ambang, kartu stok, saldo persediaan, alokasi ongkos angkut |
| Stock Transfer (`inv-transfer`) | Permintaan → approval → kirim (stok in transit) → terima & periksa → selisih/kerusakan diinvestigasi (hapuskan atau kembalikan ke asal), laporan stok dalam perjalanan |
| Stock Opname (`inv-count`) | Jadwal, pembekuan saldo, input hitung tanpa mengubah saldo, perbandingan, peninjauan + alasan/investigasi, hitung ulang, approval, posting adjustment + jurnal, laporan selisih |
| Inventory Valuation (`inv-valuation`) | FIFO atau rata-rata tertimbang, nilai per material/gudang, harga pokok barang keluar, rekonsiliasi dengan akun buku besar |
| Lot/Batch & Serial (`inv-lots`) | Konfigurasi pelacakan per material, batch (tanggal produksi/kedaluwarsa), serial, karantina/recall, ketertelusuran maju-mundur + daftar barang terdampak, peringatan kedaluwarsa |
| Reorder Point & Replenishment (`inv-reorder`) | Parameter ROP/safety stock/lead time (+ hitung usulan dari histori permintaan), posisi persediaan (stok − reservasi + PO/PR berjalan), peringatan, usulan → approval → PR/transfer draft |

**Model data.** `products.stock` tetap total persediaan resmi (dipakai modul lain; Goods Receipt menambahnya). Rincian lokasi ada di `stock_balances`
(gudang/bin/produk/batch). Selisih keduanya tampil sebagai **stok belum dialokasikan** (mis. hasil Goods Receipt) dan ditempatkan lewat *putaway*. Seluruh pergerakan
ditulis ke `stock_movements` (juga oleh Goods Receipt, kini beserta harga pokok) sehingga kartu stok dan valuasi dapat dihitung ulang dari histori.
Posting dilakukan atomik dalam satu transaksi Firestore (saldo, total produk, batch/serial, buku pergerakan).

**Koleksi baru:** `warehouses`, `bin_locations`, `stock_balances`, `stock_docs`, `stock_transfers`, `stock_counts`, `stock_lots`, `stock_serials`,
`inventory_params`, `inventory_settings/main`, `inventory_reconciliations`, `replenishments`. Tanpa composite index.

**Kebijakan** (menu Inventory Valuation, Admin): metode penilaian (tidak dapat diubah setelah ada barang keluar), stok negatif (blokir/izinkan),
ambang approval dokumen (0 = tanpa approval), alokasi ongkos angkut, peringatan kedaluwarsa. Aturan approval per nominal dapat diatur di menu Anggaran & Aturan Approval.

**Batasan yang disengaja.**
- Valuasi dihitung per material secara company-wide; nilai per gudang adalah qty × harga pokok material.
- Stok yang diubah langsung lewat form data produk tidak punya histori biaya: nilainya diestimasi dan ditandai; selisih alokasi dapat bernilai negatif sampai disesuaikan (Stock Opname).
- Penerimaan dari PO/GR tidak dicatat ulang lewat Stock In (menghindari hitung ganda); gunakan putaway untuk menempatkannya.
- Stock opname per kuantitas mengecualikan material berpelacakan serial.
- Posting yang sudah final tidak dapat dibatalkan (gunakan transaksi/penyesuaian pembalik).
