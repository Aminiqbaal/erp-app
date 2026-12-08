package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 1.6 Asset Management & Depreciation.
//
// Kategori aset (asset_categories) menentukan akun aset, akumulasi penyusutan, beban penyusutan, masa manfaat dan metode bawaan.
// Aset (fixed_assets): draft -> pending_approval -> active (disetujui = masuk register + jurnal perolehan) -> disposed ; rejected | revision.
//   Jurnal perolehan: Dr akun aset (nilai perolehan) / Cr akun lawan yang dipilih (Kas/Bank, Utang, dll.) dan, untuk aset migrasi,
//   Cr akumulasi penyusutan awal. Bila aset dibeli lewat PO/invoice yang sudah dijurnal ke akun lain, pilih akun lawan = akun tempat biaya tadi dicatat (reklasifikasi).
// Penyusutan: garis lurus ((nilai - residu - akumulasi awal) / masa manfaat) atau saldo menurun ganda (nilai buku x 2 / masa manfaat per bulan),
//   tidak melewati nilai residu; bulan terakhir menghabiskan sisa. Masa manfaat = sisa masa manfaat sejak bulan mulai penyusutan di sistem.
//   "Jalankan penyusutan" memposting satu jurnal per periode (Dr beban / Cr akumulasi per kategori); idempoten per aset-periode; periode tertutup dilewati.
// Pelepasan: penyusutan harus sudah dijalankan sampai bulan sebelum tanggal pelepasan; selisih hasil - nilai buku menjadi laba/rugi pelepasan.

type assetCatIn struct {
	Code          string  `json:"code"`
	Name          string  `json:"name"`
	LifeMonths    int     `json:"usefulLifeMonths"`
	Method        string  `json:"method"`
	AssetAccount  string  `json:"assetAccount"`
	AccumAccount  string  `json:"accumAccount"`
	ExpenseAcc    string  `json:"expenseAccount"`
	Active        *bool   `json:"active"`
	SalvagePct    float64 `json:"salvagePct"`
}

var depMethods = []string{"straight_line", "declining_balance"}

const catNotFound = "kategori aset tidak ditemukan"

func (h *Handler) validateAssetCat(ctx context.Context, in *assetCatIn) (string, error) {
	t := strings.TrimSpace
	in.Code, in.Name, in.Method, in.AssetAccount, in.AccumAccount, in.ExpenseAcc = strings.ToUpper(t(in.Code)), t(in.Name), t(in.Method), t(in.AssetAccount), t(in.AccumAccount), t(in.ExpenseAcc)
	in.SalvagePct = round2(in.SalvagePct)
	switch {
	case !wcCodeRe.MatchString(in.Code):
		return "kode kategori 2-20 karakter (huruf besar, angka, strip)", nil
	case len(in.Name) < 2 || len(in.Name) > 80:
		return "nama kategori 2-80 karakter", nil
	case in.LifeMonths < 1 || in.LifeMonths > 600:
		return "masa manfaat 1-600 bulan", nil
	case !inStrs(depMethods, in.Method):
		return "metode harus straight_line atau declining_balance", nil
	case badNumber(in.SalvagePct) || in.SalvagePct < 0 || in.SalvagePct > 90:
		return "nilai residu bawaan 0-90%", nil
	}
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return "", err
	}
	for label, c := range map[string]string{"akun aset": in.AssetAccount, "akun akumulasi penyusutan": in.AccumAccount, "akun beban penyusutan": in.ExpenseAcc} {
		a := coa.byCode[c]
		if a == nil || a["active"] == false {
			return label + " tidak ditemukan/tidak aktif", nil
		}
	}
	if strField(coa.byCode[in.AssetAccount], "type") != "asset" || strField(coa.byCode[in.AccumAccount], "type") != "asset" || strField(coa.byCode[in.ExpenseAcc], "type") != "expense" {
		return "akun aset & akumulasi harus bertipe aset, akun beban penyusutan bertipe beban", nil
	}
	return "", nil
}

// ListAssetCats: GET /api/finance/asset-categories
func (h *Handler) ListAssetCats(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colAssetCats)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(list, func(i, j int) bool { return strField(list[i], "code") < strField(list[j], "code") })
	writeJSON(w, http.StatusOK, list)
}

func (h *Handler) saveAssetCat(w http.ResponseWriter, r *http.Request, create bool) {
	var in assetCatIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var ref *firestore.DocumentRef
	if !create {
		var ok bool
		var old map[string]any
		ref, old, ok = h.loadDoc(w, r, colAssetCats, catNotFound)
		if !ok {
			return
		}
		in.Code = strField(old, "code")
	}
	msg, err := h.validateAssetCat(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	d := map[string]any{
		"code": in.Code, "name": in.Name, "usefulLifeMonths": int64(in.LifeMonths), "method": in.Method, "assetAccount": in.AssetAccount, "accumAccount": in.AccumAccount,
		"expenseAccount": in.ExpenseAcc, "salvagePct": in.SalvagePct, "active": in.Active == nil || *in.Active, "updatedAt": time.Now(),
	}
	if create {
		d["createdAt"] = time.Now()
		nref := h.FS.Collection(colAssetCats).Doc(in.Code)
		if _, err := nref.Create(r.Context(), d); err != nil {
			if isAlreadyExists(err) {
				writeError(w, http.StatusConflict, "kode kategori sudah dipakai")
				return
			}
			serverError(w, err)
			return
		}
		h.writeDoc(w, r, nref, http.StatusCreated)
		return
	}
	ups := make([]firestore.Update, 0, len(d))
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CreateAssetCat: POST /api/finance/asset-categories
func (h *Handler) CreateAssetCat(w http.ResponseWriter, r *http.Request) { h.saveAssetCat(w, r, true) }

// UpdateAssetCat: PUT /api/finance/asset-categories/{id}
func (h *Handler) UpdateAssetCat(w http.ResponseWriter, r *http.Request) {
	h.saveAssetCat(w, r, false)
}

// DeleteAssetCat: DELETE /api/finance/asset-categories/{id}
func (h *Handler) DeleteAssetCat(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colAssetCats, catNotFound)
	if !ok {
		return
	}
	used, err := h.docsWhere(r.Context(), colAssets, "categoryId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(used) > 0 {
		writeError(w, http.StatusConflict, "kategori sudah dipakai aset; nonaktifkan saja")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SeedAssetCats: POST /api/finance/asset-categories/seed (admin) — kategori contoh sesuai bagan akun standar.
func (h *Handler) SeedAssetCats(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colAssetCats)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(list) > 0 {
		writeError(w, http.StatusConflict, "kategori aset sudah terisi")
		return
	}
	coa, err := h.loadCOA(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	seeds := []assetCatIn{
		{Code: "BANGUNAN", Name: "Tanah dan Bangunan", LifeMonths: 240, Method: "straight_line", AssetAccount: "1-2100", AccumAccount: "1-2190", ExpenseAcc: "5-2100"},
		{Code: "MESIN", Name: "Mesin dan Peralatan", LifeMonths: 96, Method: "straight_line", AssetAccount: "1-2200", AccumAccount: "1-2290", ExpenseAcc: "5-2100"},
		{Code: "KENDARAAN", Name: "Kendaraan", LifeMonths: 96, Method: "declining_balance", AssetAccount: "1-2300", AccumAccount: "1-2390", ExpenseAcc: "5-2100"},
		{Code: "KANTOR", Name: "Peralatan Kantor", LifeMonths: 48, Method: "straight_line", AssetAccount: "1-2400", AccumAccount: "1-2490", ExpenseAcc: "5-2100"},
	}
	n := 0
	for _, s := range seeds {
		if coa.byCode[s.AssetAccount] == nil || coa.byCode[s.AccumAccount] == nil || coa.byCode[s.ExpenseAcc] == nil {
			continue
		}
		d := map[string]any{"code": s.Code, "name": s.Name, "usefulLifeMonths": int64(s.LifeMonths), "method": s.Method, "assetAccount": s.AssetAccount, "accumAccount": s.AccumAccount, "expenseAccount": s.ExpenseAcc, "salvagePct": 0.0, "active": true, "createdAt": time.Now(), "updatedAt": time.Now()}
		if _, err := h.FS.Collection(colAssetCats).Doc(s.Code).Create(r.Context(), d); err == nil {
			n++
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"created": n})
}

/* ----------------------------------- aset ----------------------------------- */

type assetIn struct {
	Name              string  `json:"name"`
	CategoryID        string  `json:"categoryId"`
	AcquisitionDate   string  `json:"acquisitionDate"`
	Cost              float64 `json:"cost"`
	SalvageValue      float64 `json:"salvageValue"`
	LifeMonths        int     `json:"usefulLifeMonths"`
	Method            string  `json:"method"`
	DepreciationStart string  `json:"depreciationStart"` // YYYY-MM
	OpeningAccumDep   float64 `json:"openingAccumDep"`
	CreditAccount     string  `json:"creditAccount"`
	Location          string  `json:"location"`
	Custodian         string  `json:"custodian"`
	SerialNumber      string  `json:"serialNumber"`
	Supplier          string  `json:"supplier"`
	SourceRef         string  `json:"sourceRef"`
	Notes             string  `json:"notes"`
}

const assetNotFound = "aset tidak ditemukan"

func (h *Handler) buildAsset(ctx context.Context, in *assetIn) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.Name, in.CategoryID, in.AcquisitionDate, in.Method, in.DepreciationStart, in.CreditAccount = t(in.Name), t(in.CategoryID), t(in.AcquisitionDate), t(in.Method), t(in.DepreciationStart), t(in.CreditAccount)
	in.Location, in.Custodian, in.SerialNumber, in.Supplier, in.SourceRef, in.Notes = t(in.Location), t(in.Custodian), t(in.SerialNumber), t(in.Supplier), t(in.SourceRef), t(in.Notes)
	in.Cost, in.SalvageValue, in.OpeningAccumDep = fmtMoney2(in.Cost), fmtMoney2(in.SalvageValue), fmtMoney2(in.OpeningAccumDep)
	if in.DepreciationStart == "" && okDate(in.AcquisitionDate) {
		in.DepreciationStart = periodOf(in.AcquisitionDate)
	}
	switch {
	case len(in.Name) < 2 || len(in.Name) > 120:
		return nil, "nama aset 2-120 karakter", nil
	case badID(in.CategoryID):
		return nil, "pilih kategori aset", nil
	case in.AcquisitionDate == "" || !okDate(in.AcquisitionDate) || in.AcquisitionDate > ymd(todayWIB()):
		return nil, "tanggal perolehan wajib dan tidak boleh di masa depan", nil
	case !validMoney(in.Cost) || in.Cost <= 0:
		return nil, "nilai perolehan harus lebih dari 0", nil
	case !validMoney(in.SalvageValue) || in.SalvageValue >= in.Cost:
		return nil, "nilai residu harus >= 0 dan lebih kecil dari nilai perolehan", nil
	case in.LifeMonths < 1 || in.LifeMonths > 600:
		return nil, "masa manfaat 1-600 bulan", nil
	case !inStrs(depMethods, in.Method):
		return nil, "metode harus straight_line atau declining_balance", nil
	case len(in.DepreciationStart) != 7 || !okDate(in.DepreciationStart+"-01") || in.DepreciationStart < periodOf(in.AcquisitionDate):
		return nil, "bulan mulai penyusutan (YYYY-MM) tidak boleh sebelum bulan perolehan", nil
	case !validMoney(in.OpeningAccumDep) || in.OpeningAccumDep > in.Cost-in.SalvageValue:
		return nil, "akumulasi penyusutan awal harus 0 sampai (nilai perolehan - residu)", nil
	case len(in.Location) > 100 || len(in.Custodian) > 100 || len(in.SerialNumber) > 60 || len(in.Supplier) > 100 || len(in.SourceRef) > 60 || len(in.Notes) > 500:
		return nil, "lokasi/penanggung jawab/pemasok maks 100, serial/referensi maks 60, catatan maks 500 karakter", nil
	}
	cat, err := h.FS.Collection(colAssetCats).Doc(in.CategoryID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "kategori aset tidak ditemukan", nil
		}
		return nil, "", err
	}
	c := cat.Data()
	if c["active"] == false {
		return nil, "kategori aset tidak aktif", nil
	}
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return nil, "", err
	}
	ca := coa.byCode[in.CreditAccount]
	if ca == nil || ca["active"] == false || in.CreditAccount == strField(c, "assetAccount") {
		return nil, "pilih akun lawan perolehan (kas/bank/utang/akun reklasifikasi) yang aktif dan berbeda dari akun aset", nil
	}
	return map[string]any{
		"name": in.Name, "categoryId": in.CategoryID, "categoryName": strField(c, "name"), "assetAccount": strField(c, "assetAccount"), "accumAccount": strField(c, "accumAccount"), "expenseAccount": strField(c, "expenseAccount"),
		"acquisitionDate": in.AcquisitionDate, "cost": in.Cost, "salvageValue": in.SalvageValue, "usefulLifeMonths": int64(in.LifeMonths), "method": in.Method, "depreciationStart": in.DepreciationStart,
		"openingAccumDep": in.OpeningAccumDep, "creditAccount": in.CreditAccount, "location": in.Location, "custodian": in.Custodian, "serialNumber": in.SerialNumber, "supplier": in.Supplier,
		"sourceRef": in.SourceRef, "notes": in.Notes,
	}, "", nil
}

func assetSlim(a map[string]any) map[string]any {
	out := make(map[string]any, len(a))
	for k, v := range a {
		if k != "history" && k != "movements" && k != "maintenanceLog" {
			out[k] = v
		}
	}
	return out
}

// ListAssets: GET /api/finance/assets?status=&categoryId=
func (h *Handler) ListAssets(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colAssets)
	if err != nil {
		serverError(w, err)
		return
	}
	q := r.URL.Query()
	out := []map[string]any{}
	for _, a := range list {
		if (q.Get("status") != "" && strField(a, "status") != q.Get("status")) || (q.Get("categoryId") != "" && strField(a, "categoryId") != q.Get("categoryId")) {
			continue
		}
		out = append(out, assetSlim(a))
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "assetNumber") > strField(out[j], "assetNumber") })
	writeJSON(w, http.StatusOK, out)
}

// GetAsset: GET /api/finance/assets/{id}
func (h *Handler) GetAsset(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colAssets, assetNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

func (h *Handler) saveAsset(w http.ResponseWriter, r *http.Request, create bool) {
	var in assetIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildAsset(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	if create {
		d["status"], d["accumulatedDep"], d["bookValue"], d["depMonths"], d["lastDepPeriod"] = "draft", in.OpeningAccumDep, fmtMoney2(in.Cost-in.OpeningAccumDep), int64(0), ""
		d["movements"], d["maintenanceLog"] = []any{}, []any{}
		d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
		d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
		ref, _, err := h.createNumbered(r.Context(), colAssets, "fa", "FA", "", "assetNumber", d)
		if err != nil {
			serverError(w, err)
			return
		}
		h.writeDoc(w, r, ref, http.StatusCreated)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colAssets, assetNotFound)
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "aset berstatus \""+st+"\" tidak dapat diubah (gunakan mutasi untuk lokasi/penanggung jawab)")
		return
	}
	d["accumulatedDep"], d["bookValue"] = in.OpeningAccumDep, fmtMoney2(in.Cost-in.OpeningAccumDep)
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))}, firestore.Update{Path: "updatedAt", Value: now})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, assetNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CreateAsset: POST /api/finance/assets
func (h *Handler) CreateAsset(w http.ResponseWriter, r *http.Request) { h.saveAsset(w, r, true) }

// UpdateAsset: PUT /api/finance/assets/{id}
func (h *Handler) UpdateAsset(w http.ResponseWriter, r *http.Request) { h.saveAsset(w, r, false) }

// DeleteAsset: DELETE /api/finance/assets/{id}
func (h *Handler) DeleteAsset(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colAssets, assetNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "aset berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SubmitAsset: POST /api/finance/assets/{id}/submit
func (h *Handler) SubmitAsset(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colAssets, assetNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "aset berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "pending_approval"}, {Path: "history", Value: appendHist(d, histEntry(u, name, "submit", st, "pending_approval", ""))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, assetNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DecideAsset: POST /api/finance/assets/{id}/{approve|reject|revise} {note} — persetujuan memasukkan aset ke register dan menjurnal perolehan.
func (h *Handler) DecideAsset(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		note, ok := noteFromBody(w, r, action != "approve")
		if !ok {
			return
		}
		ref, d, ok := h.loadDoc(w, r, colAssets, assetNotFound)
		if !ok {
			return
		}
		u := middleware.FromContext(r.Context())
		if strField(d, "status") != "pending_approval" {
			writeError(w, http.StatusConflict, "aset tidak sedang menunggu persetujuan")
			return
		}
		if strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
			writeError(w, http.StatusForbidden, "pembuat tidak dapat menyetujui/menolak aset miliknya sendiri")
			return
		}
		name, _ := h.userIdentity(r.Context(), u)
		now := time.Now()
		if action != "approve" {
			to := map[string]string{"reject": "rejected", "revise": "revision"}[action]
			ups := []firestore.Update{
				{Path: "status", Value: to}, {Path: "decisionNote", Value: note},
				{Path: "history", Value: appendHist(d, histEntry(u, name, action, "pending_approval", to, note))}, {Path: "updatedAt", Value: now},
			}
			if err := h.txUpdateIf(r.Context(), ref, []string{"pending_approval"}, ups); writeTxError(w, err, assetNotFound) {
				return
			}
			h.writeDoc(w, r, ref, http.StatusOK)
			return
		}
		cost, opening := toFloat(d["cost"]), toFloat(d["openingAccumDep"])
		lines := []jLine{{Account: strField(d, "assetAccount"), Debit: cost}}
		if opening > 0 {
			lines = append(lines, jLine{Account: strField(d, "accumAccount"), Credit: opening})
		}
		if net := fmtMoney2(cost - opening); net > 0 {
			lines = append(lines, jLine{Account: strField(d, "creditAccount"), Credit: net})
		}
		no := strField(d, "assetNumber")
		jn, jid, err := h.postJournal(r.Context(), u, name, &journalSpec{
			Date: strField(d, "acquisitionDate"), Type: "auto", Description: "Perolehan aset tetap " + no + " — " + strField(d, "name"), Lines: lines,
			SourceType: "asset", SourceID: ref.ID, SourceKey: "asset_acq:" + ref.ID, SourceNumber: no,
		})
		if err != nil {
			writeTxError(w, err, assetNotFound)
			return
		}
		ups := []firestore.Update{
			{Path: "status", Value: "active"}, {Path: "registeredAt", Value: now}, {Path: "approvedByName", Value: name}, {Path: "acquisitionJournal", Value: jn}, {Path: "acquisitionJournalId", Value: jid},
			{Path: "decisionNote", Value: note}, {Path: "history", Value: appendHist(d, histEntry(u, name, "approve", "pending_approval", "active", "jurnal "+jn))}, {Path: "updatedAt", Value: now},
		}
		if err := h.txUpdateIf(r.Context(), ref, []string{"pending_approval"}, ups); writeTxError(w, err, assetNotFound) {
			return
		}
		h.writeDoc(w, r, ref, http.StatusOK)
	}
}

/* ------------------------------- perhitungan penyusutan ------------------------------- */

// depAmount: penyusutan bulan berikutnya untuk aset menurut keadaan saat ini.
func depAmount(method string, cost, salvage, opening, accum float64, life, monthsDone int) float64 {
	maxDep := cost - salvage - accum
	if maxDep <= 0.005 {
		return 0
	}
	if monthsDone+1 >= life {
		return fmtMoney2(maxDep)
	}
	var d float64
	if method == "declining_balance" {
		d = (cost - accum) * 2 / float64(life)
	} else {
		d = (cost - salvage - opening) / float64(life)
	}
	return fmtMoney2(math.Min(math.Max(d, 0), maxDep))
}

func assetNextPeriod(a map[string]any) string {
	if lp := strField(a, "lastDepPeriod"); lp != "" {
		return nextPeriod(lp)
	}
	return strField(a, "depreciationStart")
}

// assetSchedule: proyeksi penyusutan mulai periode berikutnya sampai habis (maks 600 baris).
func assetSchedule(a map[string]any) []map[string]any {
	cost, salvage, opening := toFloat(a["cost"]), toFloat(a["salvageValue"]), toFloat(a["openingAccumDep"])
	accum, months, life := toFloat(a["accumulatedDep"]), int(toInt(a["depMonths"])), int(toInt(a["usefulLifeMonths"]))
	method := strField(a, "method")
	out := []map[string]any{}
	p := assetNextPeriod(a)
	for i := 0; i < 600 && p != ""; i++ {
		amt := depAmount(method, cost, salvage, opening, accum, life, months)
		if amt <= 0 {
			break
		}
		accum += amt
		months++
		out = append(out, map[string]any{"period": p, "amount": amt, "accumulated": fmtMoney2(accum), "bookValue": fmtMoney2(cost - accum)})
		p = nextPeriod(p)
	}
	return out
}

// AssetSchedule: GET /api/finance/assets/{id}/schedule — riwayat penyusutan terposting + proyeksi.
func (h *Handler) AssetSchedule(w http.ResponseWriter, r *http.Request) {
	ref, a, ok := h.loadDoc(w, r, colAssets, assetNotFound)
	if !ok {
		return
	}
	posted, err := h.docsWhere(r.Context(), colAssetDeps, "assetId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(posted, func(i, j int) bool { return strField(posted[i], "period") < strField(posted[j], "period") })
	proj := []map[string]any{}
	if strField(a, "status") == "active" {
		proj = assetSchedule(a)
	}
	writeJSON(w, http.StatusOK, map[string]any{"posted": posted, "projected": proj})
}

type depCalc struct {
	asset  map[string]any
	period string
	amount float64
}

// dueDepreciations: penyusutan yang jatuh tempo sampai periode through (urut periode). Maks 36 periode.
func (h *Handler) dueDepreciations(assets []map[string]any, through string) []depCalc {
	out := []depCalc{}
	for _, a := range assets {
		if strField(a, "status") != "active" {
			continue
		}
		cost, salvage, opening := toFloat(a["cost"]), toFloat(a["salvageValue"]), toFloat(a["openingAccumDep"])
		accum, months, life := toFloat(a["accumulatedDep"]), int(toInt(a["depMonths"])), int(toInt(a["usefulLifeMonths"]))
		p := assetNextPeriod(a)
		for i := 0; i < 36 && p != "" && p <= through; i++ {
			amt := depAmount(strField(a, "method"), cost, salvage, opening, accum, life, months)
			if amt <= 0 {
				break
			}
			out = append(out, depCalc{asset: a, period: p, amount: amt})
			accum += amt
			months++
			p = nextPeriod(p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].period != out[j].period {
			return out[i].period < out[j].period
		}
		return strField(out[i].asset, "assetNumber") < strField(out[j].asset, "assetNumber")
	})
	return out
}

func throughParam(r *http.Request) (string, string) {
	p := strings.TrimSpace(r.URL.Query().Get("through"))
	if p == "" {
		p = ymd(todayWIB())[:7]
	}
	if len(p) != 7 || !okDate(p+"-01") || p > ymd(todayWIB())[:7] {
		return "", "periode (YYYY-MM) wajib dan tidak boleh di masa depan"
	}
	return p, ""
}

// DepPreview: GET /api/finance/assets/depreciation/preview?through=YYYY-MM
func (h *Handler) DepPreview(w http.ResponseWriter, r *http.Request) {
	through, msg := throughParam(r)
	if msg != "" {
		return400(w, msg)
		return
	}
	assets, err := h.listDocs(r.Context(), colAssets)
	if err != nil {
		serverError(w, err)
		return
	}
	closed, err := h.closedPeriods(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	by := map[string]map[string]any{}
	order := []string{}
	for _, c := range h.dueDepreciations(assets, through) {
		g := by[c.period]
		if g == nil {
			g = map[string]any{"period": c.period, "closed": closed[c.period], "total": 0.0, "items": []any{}}
			by[c.period] = g
			order = append(order, c.period)
		}
		g["total"] = fmtMoney2(toFloat(g["total"]) + c.amount)
		g["items"] = append(g["items"].([]any), map[string]any{"assetId": strField(c.asset, "id"), "assetNumber": strField(c.asset, "assetNumber"), "name": strField(c.asset, "name"), "category": strField(c.asset, "categoryName"), "amount": c.amount})
	}
	sort.Strings(order)
	rows := []map[string]any{}
	for _, p := range order {
		rows = append(rows, by[p])
	}
	writeJSON(w, http.StatusOK, map[string]any{"through": through, "periods": rows})
}

// DepRun: POST /api/finance/assets/depreciation/run {through} — posting penyusutan per periode.
func (h *Handler) DepRun(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Through string `json:"through"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	through := strings.TrimSpace(in.Through)
	if len(through) != 7 || !okDate(through+"-01") || through > ymd(todayWIB())[:7] {
		return400(w, "periode (YYYY-MM) wajib dan tidak boleh di masa depan")
		return
	}
	assets, err := h.listDocs(r.Context(), colAssets)
	if err != nil {
		serverError(w, err)
		return
	}
	closed, err := h.closedPeriods(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	runID := fmt.Sprintf("%d", time.Now().UnixNano())
	byPeriod := map[string][]depCalc{}
	periods := []string{}
	for _, c := range h.dueDepreciations(assets, through) {
		if len(byPeriod[c.period]) == 0 {
			periods = append(periods, c.period)
		}
		byPeriod[c.period] = append(byPeriod[c.period], c)
	}
	sort.Strings(periods)
	posted, total := 0, 0.0
	skipped := []string{}
	blocked := map[string]bool{} // aset yang tidak boleh lanjut karena periode sebelumnya terlewati
	for _, p := range periods {
		if closed[p] {
			skipped = append(skipped, p+": periode ditutup")
			for _, c := range byPeriod[p] {
				blocked[strField(c.asset, "id")] = true
			}
			continue
		}
		items := []depCalc{}
		for _, c := range byPeriod[p] {
			if !blocked[strField(c.asset, "id")] {
				items = append(items, c)
			}
		}
		if len(items) == 0 {
			continue
		}
		type pair struct{ exp, acc string }
		sums := map[pair]float64{}
		for _, c := range items {
			sums[pair{strField(c.asset, "expenseAccount"), strField(c.asset, "accumAccount")}] += c.amount
		}
		keys := make([]pair, 0, len(sums))
		for k := range sums {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i].exp+keys[i].acc < keys[j].exp+keys[j].acc })
		lines := []jLine{}
		sum := 0.0
		for _, k := range keys {
			lines = append(lines, jLine{Account: k.exp, Debit: sums[k]}, jLine{Account: k.acc, Credit: sums[k]})
			sum += sums[k]
		}
		_, end := monthRange(p)
		jn, jid, err := h.postJournal(r.Context(), u, name, &journalSpec{
			Date: end, Type: "auto", Description: "Penyusutan aset tetap periode " + p, Lines: lines, SourceType: "asset_depreciation", SourceKey: "asset_dep:" + p + ":" + runID, SourceNumber: p,
		})
		if err != nil {
			skipped = append(skipped, p+": "+err.Error())
			for _, c := range items {
				blocked[strField(c.asset, "id")] = true
			}
			continue
		}
		for _, c := range items {
			aid := strField(c.asset, "id")
			aref := h.FS.Collection(colAssets).Doc(aid)
			err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
				snap, err := tx.Get(aref)
				if err != nil {
					return err
				}
				cur := snap.Data()
				if assetNextPeriod(cur) != p || strField(cur, "status") != "active" {
					return uerr(http.StatusConflict, "aset berubah sejak perhitungan")
				}
				accum := fmtMoney2(toFloat(cur["accumulatedDep"]) + c.amount)
				depRef := h.FS.Collection(colAssetDeps).Doc("dep_" + aid + "_" + p)
				if err := tx.Create(depRef, map[string]any{
					"assetId": aid, "assetNumber": strField(cur, "assetNumber"), "assetName": strField(cur, "name"), "categoryName": strField(cur, "categoryName"), "period": p, "amount": c.amount,
					"accumulated": accum, "bookValue": fmtMoney2(toFloat(cur["cost"]) - accum), "journalId": jid, "journalNumber": jn, "createdAt": time.Now(), "createdByName": name,
				}); err != nil {
					return err
				}
				return tx.Update(aref, []firestore.Update{
					{Path: "accumulatedDep", Value: accum}, {Path: "bookValue", Value: fmtMoney2(toFloat(cur["cost"]) - accum)}, {Path: "depMonths", Value: toInt(cur["depMonths"]) + 1},
					{Path: "lastDepPeriod", Value: p}, {Path: "updatedAt", Value: time.Now()},
				})
			})
			if err != nil {
				skipped = append(skipped, strField(c.asset, "assetNumber")+" "+p+": "+err.Error())
				blocked[aid] = true
				continue
			}
			posted++
			total += c.amount
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"through": through, "posted": posted, "total": fmtMoney2(total), "skipped": skipped})
}

// ListDepreciations: GET /api/finance/assets/depreciations?period=
func (h *Handler) ListDepreciations(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colAssetDeps)
	if err != nil {
		serverError(w, err)
		return
	}
	p := r.URL.Query().Get("period")
	out := []map[string]any{}
	for _, d := range list {
		if p == "" || strField(d, "period") == p {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := strField(out[i], "period"), strField(out[j], "period"); a != b {
			return a > b
		}
		return strField(out[i], "assetNumber") < strField(out[j], "assetNumber")
	})
	if len(out) > 1000 {
		out = out[:1000]
	}
	writeJSON(w, http.StatusOK, out)
}

/* -------------------------------- mutasi, perawatan, pelepasan -------------------------------- */

// TransferAsset: POST /api/finance/assets/{id}/transfer {date, location, custodian, note}
func (h *Handler) TransferAsset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date      string `json:"date"`
		Location  string `json:"location"`
		Custodian string `json:"custodian"`
		Note      string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Date, in.Location, in.Custodian, in.Note = t(in.Date), t(in.Location), t(in.Custodian), t(in.Note)
	if in.Date == "" || !okDate(in.Date) || in.Date > ymd(todayWIB()) || (in.Location == "" && in.Custodian == "") || len(in.Location) > 100 || len(in.Custodian) > 100 || len(in.Note) > 300 {
		return400(w, "tanggal wajib (tidak di masa depan); isi lokasi dan/atau penanggung jawab baru (maks 100); catatan maks 300")
		return
	}
	ref, a, ok := h.loadDoc(w, r, colAssets, assetNotFound)
	if !ok {
		return
	}
	if strField(a, "status") != "active" {
		writeError(w, http.StatusConflict, "mutasi hanya untuk aset aktif")
		return
	}
	loc, cus := in.Location, in.Custodian
	if loc == "" {
		loc = strField(a, "location")
	}
	if cus == "" {
		cus = strField(a, "custodian")
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	mv := append(anyListToAny(a["movements"]), map[string]any{"date": in.Date, "fromLocation": strField(a, "location"), "toLocation": loc, "fromCustodian": strField(a, "custodian"), "toCustodian": cus, "note": in.Note, "by": name})
	ups := []firestore.Update{
		{Path: "location", Value: loc}, {Path: "custodian", Value: cus}, {Path: "movements", Value: mv},
		{Path: "history", Value: appendHist(a, histEntry(u, name, "transfer", "active", "active", loc+" / "+cus))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"active"}, ups); writeTxError(w, err, assetNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// MaintenanceAsset: POST /api/finance/assets/{id}/maintenance {date, type, cost, vendor, note, nextDueDate}
func (h *Handler) MaintenanceAsset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date        string  `json:"date"`
		Type        string  `json:"type"`
		Cost        float64 `json:"cost"`
		Vendor      string  `json:"vendor"`
		Note        string  `json:"note"`
		NextDueDate string  `json:"nextDueDate"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Date, in.Type, in.Vendor, in.Note, in.NextDueDate = t(in.Date), t(in.Type), t(in.Vendor), t(in.Note), t(in.NextDueDate)
	in.Cost = fmtMoney2(in.Cost)
	if in.Date == "" || !okDate(in.Date) || in.Date > ymd(todayWIB()) || !inStrs([]string{"preventive", "corrective", "inspection"}, in.Type) || !validMoney(in.Cost) || len(in.Vendor) > 100 || len(in.Note) > 300 || !okDate(in.NextDueDate) {
		return400(w, "tanggal (tidak di masa depan), jenis (preventive/corrective/inspection), biaya >= 0, vendor maks 100, catatan maks 300, dan jadwal berikutnya (YYYY-MM-DD) harus valid")
		return
	}
	ref, a, ok := h.loadDoc(w, r, colAssets, assetNotFound)
	if !ok {
		return
	}
	if st := strField(a, "status"); st != "active" {
		writeError(w, http.StatusConflict, "perawatan hanya dicatat untuk aset aktif")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	log := append(anyListToAny(a["maintenanceLog"]), map[string]any{"date": in.Date, "type": in.Type, "cost": in.Cost, "vendor": in.Vendor, "note": in.Note, "by": name})
	ups := []firestore.Update{
		{Path: "maintenanceLog", Value: log}, {Path: "nextMaintenanceDate", Value: in.NextDueDate},
		{Path: "history", Value: appendHist(a, histEntry(u, name, "maintenance", "active", "active", in.Type+" "+fmtRp(in.Cost)))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"active"}, ups); writeTxError(w, err, assetNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DisposeAsset: POST /api/finance/assets/{id}/dispose {date, type, proceeds, bankAccountId, note} (Manager/Admin)
func (h *Handler) DisposeAsset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date          string  `json:"date"`
		Type          string  `json:"type"`
		Proceeds      float64 `json:"proceeds"`
		BankAccountID string  `json:"bankAccountId"`
		Note          string  `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Date, in.Type, in.BankAccountID, in.Note = t(in.Date), t(in.Type), t(in.BankAccountID), t(in.Note)
	in.Proceeds = fmtMoney2(in.Proceeds)
	today := ymd(todayWIB())
	switch {
	case in.Date == "" || !okDate(in.Date) || in.Date > today:
		return400(w, "tanggal pelepasan wajib dan tidak boleh di masa depan")
		return
	case !inStrs([]string{"sale", "scrap", "donation", "lost"}, in.Type):
		return400(w, "jenis harus sale, scrap, donation, atau lost")
		return
	case !validMoney(in.Proceeds) || (in.Type != "sale" && in.Proceeds > 0) || len(in.Note) > 300 || in.Note == "":
		return400(w, "hasil pelepasan hanya untuk penjualan (>= 0); alasan/catatan wajib (maks 300)")
		return
	case in.Proceeds > 0 && in.BankAccountID == "":
		return400(w, "pilih rekening/kas penerima hasil penjualan")
		return
	}
	ref, a, ok := h.loadDoc(w, r, colAssets, assetNotFound)
	if !ok {
		return
	}
	if strField(a, "status") != "active" {
		writeError(w, http.StatusConflict, "hanya aset aktif yang dapat dilepas")
		return
	}
	if in.Date < strField(a, "acquisitionDate") {
		return400(w, "tanggal pelepasan sebelum tanggal perolehan")
		return
	}
	// penyusutan harus sudah dijalankan sampai bulan sebelum pelepasan (kecuali sudah habis)
	needThrough := addMonthsPeriod(periodOf(in.Date), -1)
	cost, accum := toFloat(a["cost"]), toFloat(a["accumulatedDep"])
	fully := cost-toFloat(a["salvageValue"])-accum <= 0.005
	if lp := strField(a, "lastDepPeriod"); !fully && assetNextPeriod(a) <= needThrough && lp < needThrough {
		return400(w, "jalankan penyusutan sampai periode "+needThrough+" sebelum melepas aset")
		return
	}
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	var bank map[string]any
	if in.Proceeds > 0 {
		b, msg, err := h.loadBankAccount(r.Context(), in.BankAccountID)
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			return400(w, "rekening penerima: "+msg)
			return
		}
		bank = b
	}
	book := fmtMoney2(cost - accum)
	gain := fmtMoney2(in.Proceeds - book)
	lines := []jLine{}
	if in.Proceeds > 0 {
		lines = append(lines, jLine{Account: strField(bank, "glAccount"), Debit: in.Proceeds})
	}
	if accum > 0 {
		lines = append(lines, jLine{Account: strField(a, "accumAccount"), Debit: accum})
	}
	if gain < -0.004 {
		lines = append(lines, jLine{Account: s.AssetLossAccount, Debit: -gain})
	}
	lines = append(lines, jLine{Account: strField(a, "assetAccount"), Credit: cost})
	if gain > 0.004 {
		lines = append(lines, jLine{Account: s.AssetGainAccount, Credit: gain})
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	no := strField(a, "assetNumber")
	jn, jid, err := h.postJournal(r.Context(), u, name, &journalSpec{
		Date: in.Date, Type: "auto", Description: fmt.Sprintf("Pelepasan aset %s — %s (%s)", no, strField(a, "name"), in.Type), Lines: lines,
		SourceType: "asset_disposal", SourceID: ref.ID, SourceKey: "asset_disp:" + ref.ID, SourceNumber: no,
	})
	if err != nil {
		writeTxError(w, err, assetNotFound)
		return
	}
	cashNo := ""
	if bank != nil {
		cashNo, _ = h.recordSystemCashTxn(r.Context(), u, name, cashSpec{
			AccountID: in.BankAccountID, Type: "receipt", Date: in.Date, Amount: in.Proceeds, Counterparty: "Pembeli aset", Reference: no, Description: "Penjualan aset " + no,
			Source: "asset_sale", SourceID: ref.ID, SourceKey: "asset_sale:" + ref.ID,
		})
	}
	ups := []firestore.Update{
		{Path: "status", Value: "disposed"}, {Path: "disposal", Value: map[string]any{"date": in.Date, "type": in.Type, "proceeds": in.Proceeds, "bookValue": book, "gainLoss": gain, "journalNumber": jn, "journalId": jid, "cashTxnNumber": cashNo, "note": in.Note, "by": name}},
		{Path: "history", Value: appendHist(a, histEntry(u, name, "dispose", "active", "disposed", fmt.Sprintf("%s, laba/rugi %s", in.Type, fmtRp(gain))))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"active"}, ups); writeTxError(w, err, assetNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

func addMonthsPeriod(period string, n int) string {
	t, ok := parseDay(period + "-01")
	if !ok {
		return ""
	}
	return t.AddDate(0, n, 0).Format("2006-01")
}

/* ----------------------------------- laporan ----------------------------------- */

// assetStateAsOf: nilai perolehan, akumulasi, dan status aset pada tanggal tertentu (berdasarkan jurnal penyusutan terposting & pelepasan).
func assetStateAsOf(a map[string]any, deps map[string][]map[string]any, asOf string) (cost, accum float64, inRegister bool) {
	if strField(a, "status") != "active" && strField(a, "status") != "disposed" {
		return 0, 0, false
	}
	if acq := strField(a, "acquisitionDate"); acq > asOf || strField(a, "registeredAt") == "" {
		return 0, 0, false
	}
	if d, ok := a["disposal"].(map[string]any); ok && strField(d, "date") <= asOf {
		return 0, 0, false
	}
	accum = toFloat(a["openingAccumDep"])
	endP := periodOf(asOf)
	for _, d := range deps[strField(a, "id")] {
		if strField(d, "period") <= endP {
			accum += toFloat(d["amount"])
		}
	}
	return toFloat(a["cost"]), fmtMoney2(accum), true
}

func (h *Handler) depsByAsset(ctx context.Context) (map[string][]map[string]any, error) {
	list, err := h.listDocs(ctx, colAssetDeps)
	if err != nil {
		return nil, err
	}
	out := map[string][]map[string]any{}
	for _, d := range list {
		out[strField(d, "assetId")] = append(out[strField(d, "assetId")], d)
	}
	return out, nil
}

// AssetRegister: GET /api/finance/assets/register?asOf=
func (h *Handler) AssetRegister(w http.ResponseWriter, r *http.Request) {
	asOf, msg := asOfParam(r.URL.Query())
	if msg != "" {
		return400(w, msg)
		return
	}
	assets, err := h.listDocs(r.Context(), colAssets)
	if err != nil {
		serverError(w, err)
		return
	}
	deps, err := h.depsByAsset(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	type agg struct{ cost, accum float64 }
	byCat := map[string]*agg{}
	rows := []map[string]any{}
	var tc, ta float64
	for _, a := range assets {
		cost, accum, in := assetStateAsOf(a, deps, asOf)
		if !in {
			continue
		}
		c := strField(a, "categoryName")
		if byCat[c] == nil {
			byCat[c] = &agg{}
		}
		byCat[c].cost += cost
		byCat[c].accum += accum
		tc += cost
		ta += accum
		rows = append(rows, map[string]any{
			"id": strField(a, "id"), "assetNumber": strField(a, "assetNumber"), "name": strField(a, "name"), "category": c, "acquisitionDate": strField(a, "acquisitionDate"), "cost": cost, "accumulated": accum,
			"bookValue": fmtMoney2(cost - accum), "location": strField(a, "location"), "custodian": strField(a, "custodian"), "method": strField(a, "method"), "lifeMonths": toInt(a["usefulLifeMonths"]),
		})
	}
	sort.Slice(rows, func(i, j int) bool { return strField(rows[i], "assetNumber") < strField(rows[j], "assetNumber") })
	cats := []map[string]any{}
	for c, g := range byCat {
		cats = append(cats, map[string]any{"category": c, "cost": fmtMoney2(g.cost), "accumulated": fmtMoney2(g.accum), "bookValue": fmtMoney2(g.cost - g.accum)})
	}
	sort.Slice(cats, func(i, j int) bool { return strField(cats[i], "category") < strField(cats[j], "category") })
	writeJSON(w, http.StatusOK, map[string]any{"asOf": asOf, "rows": rows, "byCategory": cats, "totals": map[string]any{"cost": fmtMoney2(tc), "accumulated": fmtMoney2(ta), "bookValue": fmtMoney2(tc - ta)}})
}

// AssetMovementReport: GET /api/finance/assets/movement-report?from=&to= — laporan mutasi aset per kategori.
func (h *Handler) AssetMovementReport(w http.ResponseWriter, r *http.Request) {
	today := ymd(todayWIB())
	from, to, msg := dateRange(r.URL.Query(), today[:4]+"-01-01", today)
	if msg != "" {
		return400(w, msg)
		return
	}
	assets, err := h.listDocs(r.Context(), colAssets)
	if err != nil {
		serverError(w, err)
		return
	}
	deps, err := h.depsByAsset(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	before := addDays(from, -1)
	type row struct{ openCost, add, disp, closeCost, openAcc, dep, dispAcc, closeAcc float64 }
	cats := map[string]*row{}
	get := func(c string) *row {
		if cats[c] == nil {
			cats[c] = &row{}
		}
		return cats[c]
	}
	for _, a := range assets {
		c := strField(a, "categoryName")
		oc, oa, inOpen := assetStateAsOf(a, deps, before)
		cc, ca, inClose := assetStateAsOf(a, deps, to)
		rw := get(c)
		if inOpen {
			rw.openCost += oc
			rw.openAcc += oa
		}
		if inClose {
			rw.closeCost += cc
			rw.closeAcc += ca
		}
		if st := strField(a, "status"); (st == "active" || st == "disposed") && strField(a, "registeredAt") != "" {
			if acq := strField(a, "acquisitionDate"); acq >= from && acq <= to {
				rw.add += toFloat(a["cost"])
			}
			if d, ok := a["disposal"].(map[string]any); ok && strField(d, "date") >= from && strField(d, "date") <= to {
				rw.disp += toFloat(a["cost"])
				// akumulasi saat dilepas = nilai buku saat itu
				rw.dispAcc += toFloat(a["cost"]) - toFloat(d["bookValue"])
			}
		}
		for _, d := range deps[strField(a, "id")] {
			if p := strField(d, "period"); p >= periodOf(from) && p <= periodOf(to) {
				rw.dep += toFloat(d["amount"])
			}
		}
	}
	out := []map[string]any{}
	var t row
	for c, rw := range cats {
		out = append(out, map[string]any{
			"category": c, "openingCost": fmtMoney2(rw.openCost), "additions": fmtMoney2(rw.add), "disposals": fmtMoney2(rw.disp), "closingCost": fmtMoney2(rw.closeCost),
			"openingAccum": fmtMoney2(rw.openAcc), "depreciation": fmtMoney2(rw.dep), "disposalAccum": fmtMoney2(rw.dispAcc), "closingAccum": fmtMoney2(rw.closeAcc), "closingBook": fmtMoney2(rw.closeCost - rw.closeAcc),
		})
		t.openCost, t.add, t.disp, t.closeCost = t.openCost+rw.openCost, t.add+rw.add, t.disp+rw.disp, t.closeCost+rw.closeCost
		t.openAcc, t.dep, t.dispAcc, t.closeAcc = t.openAcc+rw.openAcc, t.dep+rw.dep, t.dispAcc+rw.dispAcc, t.closeAcc+rw.closeAcc
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "category") < strField(out[j], "category") })
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "rows": out,
		"totals": map[string]any{"openingCost": fmtMoney2(t.openCost), "additions": fmtMoney2(t.add), "disposals": fmtMoney2(t.disp), "closingCost": fmtMoney2(t.closeCost), "openingAccum": fmtMoney2(t.openAcc),
			"depreciation": fmtMoney2(t.dep), "disposalAccum": fmtMoney2(t.dispAcc), "closingAccum": fmtMoney2(t.closeAcc), "closingBook": fmtMoney2(t.closeCost - t.closeAcc)},
	})
}

// AssetReconciliation: GET /api/finance/assets/reconciliation?asOf= — register aset vs saldo akun GL aset & akumulasi.
func (h *Handler) AssetReconciliation(w http.ResponseWriter, r *http.Request) {
	asOf, msg := asOfParam(r.URL.Query())
	if msg != "" {
		return400(w, msg)
		return
	}
	out, err := h.assetRecon(r.Context(), asOf)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) assetRecon(ctx context.Context, asOf string) (map[string]any, error) {
	assets, err := h.listDocs(ctx, colAssets)
	if err != nil {
		return nil, err
	}
	deps, err := h.depsByAsset(ctx)
	if err != nil {
		return nil, err
	}
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.postedRows(ctx)
	if err != nil {
		return nil, err
	}
	sub := map[string]float64{} // akun -> nilai register (aset +, akumulasi -)
	for _, a := range assets {
		cost, accum, in := assetStateAsOf(a, deps, asOf)
		if !in {
			continue
		}
		sub[strField(a, "assetAccount")] += cost
		sub[strField(a, "accumAccount")] -= accum
	}
	out := []map[string]any{}
	totalDiff := 0.0
	codes := make([]string, 0, len(sub))
	for c := range sub {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for _, c := range codes {
		gl := accountBalanceAsOf(rows, coa, c, asOf) // akun akumulasi bersifat aset (saldo kredit = negatif)
		diff := fmtMoney2(fmtMoney2(sub[c]) - gl)
		totalDiff += math.Abs(diff)
		out = append(out, map[string]any{"account": c, "name": strField(coa.byCode[c], "name"), "register": fmtMoney2(sub[c]), "gl": gl, "difference": diff, "ok": math.Abs(diff) < 0.01})
	}
	return map[string]any{"asOf": asOf, "rows": out, "ok": totalDiff < 0.01}, nil
}

// MaintenanceDue: GET /api/finance/assets/maintenance-due?days=30 — aset dengan jadwal perawatan jatuh tempo.
func (h *Handler) MaintenanceDue(w http.ResponseWriter, r *http.Request) {
	days := 30
	if s := r.URL.Query().Get("days"); s != "" {
		if _, err := fmt.Sscanf(s, "%d", &days); err != nil || days < 1 || days > 365 {
			return400(w, "days 1-365")
			return
		}
	}
	end := addDays(ymd(todayWIB()), days)
	assets, err := h.listDocs(r.Context(), colAssets)
	if err != nil {
		serverError(w, err)
		return
	}
	out := []map[string]any{}
	for _, a := range assets {
		if nd := strField(a, "nextMaintenanceDate"); strField(a, "status") == "active" && nd != "" && nd <= end {
			out = append(out, map[string]any{"id": strField(a, "id"), "assetNumber": strField(a, "assetNumber"), "name": strField(a, "name"), "location": strField(a, "location"), "custodian": strField(a, "custodian"), "dueDate": nd, "overdue": nd < ymd(todayWIB())})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "dueDate") < strField(out[j], "dueDate") })
	writeJSON(w, http.StatusOK, out)
}
