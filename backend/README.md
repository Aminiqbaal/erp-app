# ERP Backend (Golang + Firebase)

REST API untuk FE ReactJS (`../src`). Database: Cloud Firestore. Autentikasi: Firebase Auth
(FE login memakai Firebase SDK, lalu mengirim **ID token** sebagai `Authorization: Bearer <token>`).

## Menjalankan

```bash
cd backend
cp .env.example .env            # lalu isi sesuai kebutuhan
# Unduh service account: Firebase Console > Project settings > Service accounts > Generate new private key
# simpan sebagai backend/serviceAccountKey.json (sudah di .gitignore)
go mod tidy                     # membuat go.sum
export $(grep -v '^#' .env | xargs)
go run ./cmd/server
```

FE: `cp .env.example .env` (root), pastikan `VITE_API_URL=http://localhost:8080/api`, lalu `npm run dev`.

Satu kali, hapus password plaintext yang disimpan FE lama di koleksi `users`:

```bash
go run ./cmd/purge-passwords
```

## Endpoint

| Method | Path | Akses | Keterangan |
|---|---|---|---|
| GET | `/api/health` | publik | health check |
| POST | `/api/auth/register` | publik | `{name,email,password}`. User pertama = `super_admin`; selanjutnya `staff` (super_admin yang login boleh mengirim `role_name`) |
| POST | `/api/auth/session` | login | catat `last_login` |
| POST | `/api/activity` | login | `{menu}` → `last_activity` |
| GET/PUT | `/api/me` | login | profil sendiri; PUT hanya `name` |
| GET | `/api/users` | admin | daftar user (tanpa field password) |
| PUT | `/api/users/{id}` | super_admin | ubah nama/role |
| GET/POST | `/api/product-types` | login | |
| PUT/DELETE | `/api/product-types/{id}` | login | rename ikut memperbarui `products`; hapus ditolak (409) jika masih dipakai |
| GET/POST | `/api/products` | login | validasi tipe ada, SKU unik (409), harga/stok >= 0 |
| GET/PUT/DELETE | `/api/products/{id}` | menu `products` (GET juga `sales-orders`/`purchase-orders`) | |
| GET/PUT | `/api/module-settings/{products\|product_type}` | login | layout field per user (`{uid}_{module}`) |
| POST | `/api/auth/register` | publik | pendaftar mandiri berstatus **pending tanpa role** (tidak bisa memakai API) sampai disetujui; user pertama otomatis super_admin aktif; token super_admin → user langsung aktif dengan role pilihan |
| GET | `/api/me` | login (semua status) | profil + `status`, `menus` (id menu yang boleh diakses role) dan, untuk super_admin, `pending_registrations`. Satu-satunya endpoint yang boleh dipakai akun pending/ditolak/nonaktif |
| GET | `/api/registrations?status=pending\|rejected\|all` | super_admin | daftar pendaftar |
| POST | `/api/registrations/{id}/approve` | super_admin | `{role_name}` → status active + role pilihan (pendaftar yang ditolak boleh disetujui ulang) |
| POST | `/api/registrations/{id}/reject` | super_admin | `{note?}` hanya dari status pending |
| DELETE | `/api/users/{id}` | super_admin | **menonaktifkan** akun (status `inactive`, Firebase Auth di-disable, data tetap). Tidak bisa pada akun sendiri |
| POST | `/api/users/{id}/activate` | super_admin | mengaktifkan kembali akun nonaktif |
| GET | `/api/roles` | super_admin | katalog menu/modul + hak akses tiap role |
| PUT | `/api/roles/{role}` | super_admin | `{menus:[id,...]}` menu yang diizinkan (super_admin tidak bisa diubah) |
| POST | `/api/roles/{role}/reset` | super_admin | kembali ke pengaturan bawaan |
| GET/POST | `/api/purchase-orders` | menu terkait (lihat Hak akses menu) | PO multi-produk. Body: `{supplierName,supplierAddress,supplierPhone,orderDate,expectedDate,notes,taxPercent,items:[{productId,qty,price?}]}`. Minimal 1 item, produk unik, **qty bilangan bulat > 0 (0 ditolak, 400)**. Nama/SKU/tipe produk di-snapshot, subtotal/pajak/total dihitung server. Nomor otomatis `PO-YYYYMM-0001` (counter atomik per bulan) |
| GET/PUT/DELETE | `/api/purchase-orders/{id}` | menu terkait (lihat Hak akses menu) | nomor PO tidak berubah saat PUT |
| GET | `/api/po-templates` | menu terkait (lihat Hak akses menu) | template report PO |
| POST | `/api/po-templates` | admin | template pertama otomatis menjadi default. Tanda tangan: `signatures:{show,labels[],names[]}` — `names` = nama terang di bawah garis; `{pembuat}` diganti email pembuat dokumen |
| PUT/DELETE | `/api/po-templates/{id}` | admin | default tidak bisa dicabut lewat PUT (jadikan template lain default); hapus default → template tersisa dipromosikan |
| GET/POST/PUT/DELETE | `/api/so-templates[/{id}]` | baca: login kecuali karyawan; ubah: admin | template report SO — skema & aturan sama dengan `po-templates`, koleksi terpisah (`so_templates`) |
| GET/POST | `/api/customers` | menu terkait (lihat Hak akses menu) | master customer; kode otomatis `CUST-0001`; nama unik (409) |
| GET/PUT/DELETE | `/api/customers/{id}` | menu terkait (lihat Hak akses menu) | hapus ditolak (409) jika sudah dipakai di Sales Order |
| GET/POST | `/api/sales-orders` | menu terkait (lihat Hak akses menu) | SO multi-produk. Body: `{customerId,orderDate,deliveryDate,notes,taxPercent,items:[{productId,qty,price?}]}`. Aturan item sama dengan PO (qty > 0). Nama/alamat customer di-snapshot. Nomor `SO-YYYYMM-0001`. **Belum mengurangi stok** |
| GET/PUT/DELETE | `/api/sales-orders/{id}` | menu terkait (lihat Hak akses menu) | |
| GET/POST | `/api/cash-advances` | GET: karyawan (miliknya) / manager, admin (semua); POST: karyawan | pengajuan kas bon `{amount,installments(1-12),reason}` |
| POST | `/api/cash-advances/{id}/cancel` | karyawan (pemohon) | hanya saat `pending` |
| POST | `/api/cash-advances/{id}/approve\|reject` | manager | reject wajib `{note}`; tidak boleh memproses pengajuan sendiri; hanya saat `pending` |
| GET/POST | `/api/leave-requests` | GET: karyawan (miliknya) / manager, admin (semua); POST: karyawan | cuti tahunan `{startDate,endDate,reason}`. Hari kerja (Senin-Jumat) dihitung server; jatah 12 hari/tahun (pending + approved), tanggal tidak boleh bentrok, tidak boleh lampau/lintas tahun |
| POST | `/api/leave-requests/{id}/cancel` | karyawan (pemohon) | hanya saat `pending` |
| POST | `/api/leave-requests/{id}/approve\|reject` | manager | sama seperti kas bon |
| GET | `/api/leave-balance?year=` | karyawan | saldo cuti sendiri |
| GET | `/api/payroll/employees` | admin | user ber-role karyawan + master gaji |
| PUT | `/api/payroll/employees/{userId}` | admin | `{baseSalary,allowance,deduction}` |
| GET/POST | `/api/payrolls` | admin | POST `{period:"YYYY-MM"}` membuat draft untuk semua karyawan (1 dokumen per periode, 409 jika ada) |
| GET/PUT/DELETE | `/api/payrolls/{id}` | admin | PUT `{items:[{userId,bonus,otherDeduction,note}]}` (draft saja) = simpan + hitung ulang master gaji & cicilan kas bon; DELETE hanya draft |
| POST | `/api/payrolls/{id}/finalize` | admin | atomik: kurangi saldo kas bon sebesar potongan, tandai `lunas` bila habis, kunci slip |

Error selalu berbentuk `{"error": "pesan"}`. Format dokumen Firestore lama tidak berubah
(`users`, `products`, `product_type`, `module_settings`); koleksi baru: `role_permissions`, `purchase_orders`, `po_templates`, `sales_orders`, `so_templates`, `customers`, `cash_advances`, `leave_requests`, `employee_salaries`, `payrolls`, `counters`, sehingga data lama tetap terbaca.

Role: `super_admin` (id 1), `admin` (2), `staff` (3), `manager` (4), `karyawan` (5). Role diubah super_admin lewat menu Users (`PUT /api/users/{id}`). Karyawan tidak dapat mengakses data produk-transaksi (customer/SO/PO/template); hanya modul HR. Nilai lama seperti "Super Admin" dinormalisasi.

## Setelah FE memakai backend sepenuhnya

Terapkan `firestore.rules` (tolak semua akses klien; backend memakai Admin SDK):

```bash
firebase deploy --only firestore:rules
```

## Struktur

```
backend/
  cmd/server            entrypoint
  cmd/purge-passwords   utilitas sekali jalan
  internal/config       env
  internal/firebase     Admin SDK (Auth + Firestore)
  internal/middleware   auth (verifikasi ID token + role), CORS, logging, recover
  internal/handlers     endpoint
  internal/server       routing
```

## Hak akses menu per role

Pengaturan disimpan di `role_permissions/{role}` (`menus: [id,...]`); tanpa dokumen dipakai bawaan
(`defaultRoleMenus` di `handlers/permissions.go`). Route data memakai `h.can("menu", ...)` di `router.go`
sehingga pembatasan ditegakkan di server. Data referensi ikut dibuka untuk menu yang memakainya
(mis. `GET /api/products` boleh untuk menu `products`, `sales-orders`, atau `purchase-orders`).
Menu sistem tetap: `users` (admin + super_admin), `user-registrations` dan `roles` (super_admin).
Super_admin selalu memiliki semua menu. Cache izin di server 15 detik dan dibersihkan saat role diubah.

Status akun (`users.status`): `active` (dokumen lama tanpa field = aktif), `pending`, `rejected`, `inactive`.
Selain `GET /api/me`, akun non-aktif ditolak middleware dengan 403.

## Modul HR (erp-app-7)

Semua endpoint di bawah dilindungi `can("<menu>")` (hak akses menu per role, lihat modul Roles) ditambah peran yang
berwenang atas aksinya. Persetujuan oleh **atasan langsung** (relasi `employees.supervisorId` → akun login) diperiksa di handler.

| Area | Endpoint utama | Aturan |
|---|---|---|
| Employee Database | `GET/POST /api/employees`, `PUT /api/employees/{id}`, `POST .../submit\|approve\|reject\|deactivate`, `GET .../history`, `POST /api/employees/import-users`, `GET /api/me/employee` | HR membuat/mengajukan; Manager/Super Admin menyetujui. Status data: draft → pending_approval → active → inactive. Karyawan aktif: jabatan/departemen/atasan/status/gaji hanya via perubahan data. Data sensitif (gaji, NIK, bank) hanya HR & pemilik |
| Departemen | `/api/departments` | HR; hapus ditolak bila dipakai |
| Perubahan data | `/api/employee-changes` (+ `/approve`, `/reject`) | promosi, mutasi, status, jabatan, gaji; perubahan role akun hanya disetujui Super Admin; dicatat di `employee_history` |
| Recruitment | `/api/manpower-requests` (+ `/validate`, `/approve`, `/reject`, `/cancel`), `/api/job-postings` (+ `/publish`, `/close`), `/api/candidates` (+ `/advance`, `/offer`, `/offer-response`, `/documents`, `/hire`, `/reject`) | Permintaan: submitted → validated (HR) → approved (Manager/SA). Lowongan hanya dari permintaan approved. Kandidat: administrative → test → interview → evaluation → offer → accepted → hired. Rekrut mensyaratkan dokumen wajib lengkap, membuat karyawan (draft) + onboarding |
| Onboarding | `/api/onboardings`, `POST .../tasks/{taskId}` | checklist otomatis saat rekrut; status kandidat ikut diperbarui |
| Attendance | `/api/shifts`, `/api/holidays`, `/api/attendance/settings`, `/api/shift-schedules[/bulk]`, `/api/attendance/today\|clock-in\|clock-out\|records\|summary`, `/api/attendance/corrections`, `/api/attendance/periods/{month}/validate` | Waktu & identitas clock-in dari **server**/token. Menghitung terlambat, pulang cepat, kurang jam, lembur (hari kerja vs libur). Koreksi disetujui atasan/Manager. Validasi periode mengunci koreksi |
| Leave | `/api/leave-types`, `/api/leave-requests`, `/api/leave-balance`, `/api/leave-balances`, `/api/leave-calendar` | Kebijakan per jenis (kuota, akumulasi upfront/monthly, carry-over, masa kerja, maks hari, % tim bersamaan). Hari kerja menurut kalender kerja. Saldo = kuota − (pending + disetujui) |
| Payroll | `/api/payroll/settings`, `/api/payroll/employees`, `PUT /api/payroll/salary/{employeeId}`, `/api/payrolls` (+ `/submit`, `/approve`, `/reject`, `/pay`, `/close`), `GET /api/my/payslips` | draft → submitted → approved → paid → closed. Menghitung bruto, lembur, potongan kehadiran/cuti tanpa gaji, BPJS (aturan tarif), PPh 21 **estimasi**, kas bon, bersih; anomali (error memblokir pengajuan). Kas bon dipotong saat `paid`; jurnal (debit = kredit) dibuat saat `closed` |

Koleksi Firestore baru: `departments`, `employees`, `employee_changes`, `employee_history`, `shifts`, `holidays`, `attendance`,
`shift_schedules`, `attendance_corrections`, `attendance_periods`, `attendance_settings`, `leave_types`, `payroll_settings`,
`manpower_requests`, `job_postings`, `candidates`, `onboardings`. Koleksi lama (`leave_requests`, `cash_advances`, `payrolls`) tetap dipakai;
pengajuan cuti lama dianggap jenis `annual`. Dokumen `payrolls` buatan versi lama tidak bisa dibuka di tampilan baru.

Catatan PPh 21: perhitungan di `payroll.go` adalah estimasi sederhana (dianualisasi, biaya jabatan 5% maks Rp6 jt/tahun, PTKP, tarif
Pasal 17, tanpa true-up). Sesuaikan/nonaktifkan sesuai kebijakan perusahaan dan konsultan pajak.
