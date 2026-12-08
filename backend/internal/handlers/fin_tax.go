package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 1.5 Tax Management.
//
// Konfigurasi (tax_codes): kode pajak, tarif, jenis (vat_output PPN Keluaran, vat_input PPN Masukan, withholding PPh dipotong, other),
// berlaku untuk penjualan/pembelian, rentang tanggal berlaku, dan akun GL. Untuk PPN, rentang berlaku satu jenis tidak boleh bertabrakan.
// Buku pajak (tax_entries): komponen pajak tiap transaksi — otomatis dari invoice penjualan (AR) saat terbit dan invoice pembelian terposting
// (lewat "Tarik data pajak"), atau dicatat manual (mis. PPh dipotong, dengan jurnal opsional). Perlakuan pajak ditentukan dari kode pajak yang
// berlaku pada tanggal transaksi dan tarif dokumen; entri tanpa kode yang cocok ditandai.
// Rekonsiliasi: total buku pajak vs mutasi akun pajak di GL per periode + pemeriksaan kelengkapan data (NPWP, nomor faktur pajak).
// Pelaporan: ringkasan SPT Masa PPN (keluaran - masukan - kredit bawaan) dan ekspor data CSV. Pembayaran/penyetoran dan pelaporan dicatat pada
// tax_filings: draft -> paid (jurnal penyelesaian PPN/PPh + mutasi bank) -> reported (nomor bukti/NTPN).
// Catatan: format ekspor bersifat generik dan tarif bawaan hanya contoh; sesuaikan dengan ketentuan perpajakan yang berlaku.

type taxCodeIn struct {
	Code          string  `json:"code"`
	Name          string  `json:"name"`
	Kind          string  `json:"kind"`
	RatePct       float64 `json:"ratePct"`
	AppliesTo     string  `json:"appliesTo"`
	AccountCode   string  `json:"accountCode"`
	EffectiveFrom string  `json:"effectiveFrom"`
	EffectiveTo   string  `json:"effectiveTo"`
	Description   string  `json:"description"`
	Active        *bool   `json:"active"`
}

var (
	taxKinds    = []string{"vat_output", "vat_input", "withholding", "other"}
	taxCodeRe   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9.-]{1,24}$`)
	taxKindType = map[string]string{"vat_output": "liability", "vat_input": "asset", "withholding": "liability"}
	npwpDigits  = regexp.MustCompile(`[^0-9]`)
)

const taxCodeNotFound = "kode pajak tidak ditemukan"

func (h *Handler) validateTaxCode(ctx context.Context, in *taxCodeIn, selfID string) (string, error) {
	t := strings.TrimSpace
	in.Code, in.Name, in.Kind, in.AppliesTo, in.AccountCode, in.EffectiveFrom, in.EffectiveTo, in.Description = strings.ToUpper(t(in.Code)), t(in.Name), t(in.Kind), t(in.AppliesTo), t(in.AccountCode), t(in.EffectiveFrom), t(in.EffectiveTo), t(in.Description)
	in.RatePct = round2(in.RatePct)
	if in.AppliesTo == "" {
		in.AppliesTo = "both"
	}
	switch {
	case !taxCodeRe.MatchString(in.Code):
		return "kode pajak 2-25 karakter (huruf besar, angka, titik, strip)", nil
	case len(in.Name) < 2 || len(in.Name) > 100 || len(in.Description) > 300:
		return "nama 2-100 karakter, deskripsi maks 300", nil
	case !inStrs(taxKinds, in.Kind):
		return "jenis harus vat_output, vat_input, withholding, atau other", nil
	case !inStrs([]string{"sales", "purchase", "both"}, in.AppliesTo):
		return "berlaku untuk harus sales, purchase, atau both", nil
	case badNumber(in.RatePct) || in.RatePct < 0 || in.RatePct > 100:
		return "tarif 0-100%", nil
	case in.EffectiveFrom == "" || !okDate(in.EffectiveFrom) || (in.EffectiveTo != "" && (!okDate(in.EffectiveTo) || in.EffectiveTo < in.EffectiveFrom)):
		return "tanggal berlaku mulai wajib dan tanggal akhir tidak boleh sebelum tanggal mulai", nil
	}
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return "", err
	}
	a := coa.byCode[in.AccountCode]
	if a == nil || a["active"] == false {
		return "akun GL pajak tidak ditemukan/tidak aktif", nil
	}
	if want := taxKindType[in.Kind]; want != "" && strField(a, "type") != want {
		return "jenis akun GL tidak sesuai (PPN keluaran/PPh = kewajiban, PPN masukan = aset)", nil
	}
	if strings.HasPrefix(in.Kind, "vat_") && (in.Active == nil || *in.Active) {
		list, err := h.listDocs(ctx, colTaxCodes)
		if err != nil {
			return "", err
		}
		for _, o := range list {
			if strField(o, "id") == selfID || o["active"] == false || strField(o, "kind") != in.Kind || (strField(o, "appliesTo") != in.AppliesTo && strField(o, "appliesTo") != "both" && in.AppliesTo != "both") {
				continue
			}
			oTo, nTo := strField(o, "effectiveTo"), in.EffectiveTo
			if oTo == "" {
				oTo = "9999-12-31"
			}
			if nTo == "" {
				nTo = "9999-12-31"
			}
			if in.EffectiveFrom <= oTo && strField(o, "effectiveFrom") <= nTo {
				return "rentang berlaku bertabrakan dengan kode " + strField(o, "code"), nil
			}
		}
	}
	return "", nil
}

func taxCodeDoc(in *taxCodeIn, accountName string) map[string]any {
	return map[string]any{
		"code": in.Code, "name": in.Name, "kind": in.Kind, "ratePct": in.RatePct, "appliesTo": in.AppliesTo, "accountCode": in.AccountCode, "accountName": accountName,
		"effectiveFrom": in.EffectiveFrom, "effectiveTo": in.EffectiveTo, "description": in.Description,
	}
}

// ListTaxCodes: GET /api/finance/tax/codes
func (h *Handler) ListTaxCodes(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colTaxCodes)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(list, func(i, j int) bool { return strField(list[i], "code") < strField(list[j], "code") })
	writeJSON(w, http.StatusOK, list)
}

func (h *Handler) saveTaxCode(w http.ResponseWriter, r *http.Request, create bool) {
	var in taxCodeIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	selfID := ""
	var ref *firestore.DocumentRef
	if !create {
		var ok bool
		var old map[string]any
		ref, old, ok = h.loadDoc(w, r, colTaxCodes, taxCodeNotFound)
		if !ok {
			return
		}
		selfID = ref.ID
		if in.Code = strField(old, "code"); in.Code == "" {
			in.Code = ref.ID
		}
	}
	msg, err := h.validateTaxCode(r.Context(), &in, selfID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	coa, err := h.loadCOA(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	d := taxCodeDoc(&in, strField(coa.byCode[in.AccountCode], "name"))
	d["active"], d["updatedAt"] = in.Active == nil || *in.Active, time.Now()
	if create {
		d["createdAt"] = time.Now()
		nref := h.FS.Collection(colTaxCodes).Doc(in.Code)
		if _, err := nref.Create(r.Context(), d); err != nil {
			if isAlreadyExists(err) {
				writeError(w, http.StatusConflict, "kode pajak sudah dipakai")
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

// CreateTaxCode: POST /api/finance/tax/codes (admin)
func (h *Handler) CreateTaxCode(w http.ResponseWriter, r *http.Request) { h.saveTaxCode(w, r, true) }

// UpdateTaxCode: PUT /api/finance/tax/codes/{id} (admin)
func (h *Handler) UpdateTaxCode(w http.ResponseWriter, r *http.Request) { h.saveTaxCode(w, r, false) }

// DeleteTaxCode: DELETE /api/finance/tax/codes/{id} (admin)
func (h *Handler) DeleteTaxCode(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colTaxCodes, taxCodeNotFound)
	if !ok {
		return
	}
	used, err := h.docsWhere(r.Context(), colTaxEntries, "taxCode", strField(d, "code"))
	if err != nil {
		serverError(w, err)
		return
	}
	if len(used) > 0 {
		writeError(w, http.StatusConflict, "kode pajak sudah dipakai pada buku pajak; nonaktifkan saja")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SeedTaxCodes: POST /api/finance/tax/codes/seed (admin) — contoh konfigurasi awal (verifikasi tarif dengan ketentuan yang berlaku).
func (h *Handler) SeedTaxCodes(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colTaxCodes)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(list) > 0 {
		writeError(w, http.StatusConflict, "kode pajak sudah terisi")
		return
	}
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	seeds := []taxCodeIn{
		{Code: "PPN-KELUARAN-11", Name: "PPN Keluaran 11%", Kind: "vat_output", RatePct: 11, AppliesTo: "sales", AccountCode: s.VATOutAccount, EffectiveFrom: "2022-04-01"},
		{Code: "PPN-MASUKAN-11", Name: "PPN Masukan 11%", Kind: "vat_input", RatePct: 11, AppliesTo: "purchase", AccountCode: s.VATInAccount, EffectiveFrom: "2022-04-01"},
		{Code: "PPH23-2", Name: "PPh Pasal 23 (2%)", Kind: "withholding", RatePct: 2, AppliesTo: "purchase", AccountCode: "2-1700", EffectiveFrom: "2020-01-01"},
		{Code: "PPH4A2-10", Name: "PPh Pasal 4 ayat 2 (10%)", Kind: "withholding", RatePct: 10, AppliesTo: "purchase", AccountCode: "2-1700", EffectiveFrom: "2020-01-01"},
	}
	coa, err := h.loadCOA(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	n := 0
	for i := range seeds {
		if coa.byCode[seeds[i].AccountCode] == nil {
			continue
		}
		d := taxCodeDoc(&seeds[i], strField(coa.byCode[seeds[i].AccountCode], "name"))
		d["active"], d["createdAt"], d["updatedAt"] = true, time.Now(), time.Now()
		if _, err := h.FS.Collection(colTaxCodes).Doc(seeds[i].Code).Create(r.Context(), d); err == nil {
			n++
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"created": n})
}

// findVATCode: kode PPN yang berlaku pada tanggal (dan tarif bila diberikan). kind: "output" (penjualan) atau "input" (pembelian).
func (h *Handler) findVATCode(ctx context.Context, kind, date string, rate float64) (map[string]any, error) {
	list, err := h.listDocs(ctx, colTaxCodes)
	if err != nil {
		return nil, err
	}
	want, side := "vat_output", "sales"
	if kind == "input" {
		want, side = "vat_input", "purchase"
	}
	for _, c := range list {
		to := strField(c, "effectiveTo")
		if c["active"] == false || strField(c, "kind") != want || (strField(c, "appliesTo") != side && strField(c, "appliesTo") != "both") ||
			date < strField(c, "effectiveFrom") || (to != "" && date > to) {
			continue
		}
		if rate > 0 && math.Abs(toFloat(c["ratePct"])-rate) > 0.005 {
			continue
		}
		return c, nil
	}
	return nil, nil
}

// TaxTreatment: GET /api/finance/tax/treatment?kind=sales|purchase&date=&rate=
func (h *Handler) TaxTreatment(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := "output"
	if q.Get("kind") == "purchase" {
		kind = "input"
	}
	date := q.Get("date")
	if date == "" {
		date = ymd(todayWIB())
	}
	var rate float64
	if s := q.Get("rate"); s != "" {
		if _, err := fmt.Sscanf(s, "%g", &rate); err != nil || badNumber(rate) {
			return400(w, "rate tidak valid")
			return
		}
	}
	if !okDate(date) {
		return400(w, "tanggal tidak valid")
		return
	}
	c, err := h.findVATCode(r.Context(), kind, date, rate)
	if err != nil {
		serverError(w, err)
		return
	}
	if c == nil {
		writeJSON(w, http.StatusOK, map[string]any{"found": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"found": true, "code": c})
}

/* ------------------------------- buku pajak ------------------------------- */

type taxEntrySpec struct {
	Kind, DocType, DocID, DocNumber, Date, PartnerName, PartnerNPWP, TaxInvoiceNumber, Notes string
	Base, Rate, Amount                                                                       float64
}

// recordTaxEntry mencatat komponen pajak sebuah dokumen (idempoten menurut jenis+dokumen).
func (h *Handler) recordTaxEntry(ctx context.Context, u *middleware.User, name string, sp taxEntrySpec) error {
	code, err := h.findVATCode(ctx, sp.Kind, sp.Date, sp.Rate)
	if err != nil {
		return err
	}
	now := time.Now()
	d := map[string]any{
		"kind": sp.Kind, "docType": sp.DocType, "docId": sp.DocID, "docNumber": sp.DocNumber, "date": sp.Date, "period": periodOf(sp.Date),
		"partnerName": sp.PartnerName, "partnerNpwp": sp.PartnerNPWP, "taxInvoiceNumber": sp.TaxInvoiceNumber, "base": fmtMoney2(sp.Base), "rate": sp.Rate, "amount": fmtMoney2(sp.Amount),
		"taxCode": strField(code, "code"), "taxCodeName": strField(code, "name"), "accountCode": strField(code, "accountCode"), "codeMatched": code != nil,
		"status": "recorded", "reviewed": false, "source": "auto", "notes": sp.Notes, "entryNumber": sp.DocNumber,
		"history": []any{histEntry(u, name, "record", "", "recorded", sp.DocType)}, "createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name,
	}
	ref := h.FS.Collection(colTaxEntries).Doc("te_" + sanitizeKey(sp.DocType+":"+sp.DocID+":"+sp.Kind))
	if _, err := ref.Create(ctx, d); err != nil && !isAlreadyExists(err) {
		return err
	}
	return nil
}

// voidTaxEntries membatalkan entri pajak dokumen yang dibatalkan (hanya yang belum dilaporkan).
func (h *Handler) voidTaxEntries(ctx context.Context, docType, docID string) {
	list, err := h.docsWhere(ctx, colTaxEntries, "docId", docID)
	if err != nil {
		return
	}
	for _, e := range list {
		if strField(e, "docType") == docType && strField(e, "status") == "recorded" {
			_, _ = h.FS.Collection(colTaxEntries).Doc(strField(e, "id")).Update(ctx, []firestore.Update{{Path: "status", Value: "voided"}, {Path: "updatedAt", Value: time.Now()}})
		}
	}
}

// SyncTax: POST /api/finance/tax/sync {from,to} — menarik komponen pajak dari invoice pembelian terposting dan invoice penjualan terbit.
func (h *Handler) SyncTax(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := decode(w, r, &in); err != nil || !okDate(strings.TrimSpace(in.From)) || !okDate(strings.TrimSpace(in.To)) {
		return400(w, "from/to wajib berformat YYYY-MM-DD")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	sups, err := h.idMap(r.Context(), colSuppliers)
	if err != nil {
		serverError(w, err)
		return
	}
	have, err := h.listDocs(r.Context(), colTaxEntries)
	if err != nil {
		serverError(w, err)
		return
	}
	exist := map[string]bool{}
	for _, e := range have {
		exist[strField(e, "docType")+":"+strField(e, "docId")+":"+strField(e, "kind")] = true
	}
	created := 0
	invs, err := h.listDocs(r.Context(), colPInvoices)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, inv := range invs {
		tax, sub, date := toFloat(inv["taxAmount"]), toFloat(inv["subtotal"]), dateOfAny(inv["invoiceDate"])
		id := strField(inv, "id")
		if strField(inv, "status") != "posted" || tax <= 0 || sub <= 0 || date < in.From || date > in.To || exist["purchase_invoice:"+id+":input"] {
			continue
		}
		if err := h.recordTaxEntry(r.Context(), u, name, taxEntrySpec{
			Kind: "input", DocType: "purchase_invoice", DocID: id, DocNumber: strField(inv, "invoiceNumber"), Date: date, PartnerName: strField(inv, "supplierName"),
			PartnerNPWP: strField(sups[strField(inv, "supplierId")], "npwp"), TaxInvoiceNumber: strField(inv, "taxInvoiceNumber"), Base: sub, Rate: round2(tax / sub * 100), Amount: tax,
		}); err != nil {
			serverError(w, err)
			return
		}
		created++
	}
	ars, err := h.listDocs(r.Context(), colARInvoices)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, inv := range ars {
		tax, sub, date := toFloat(inv["taxAmount"]), toFloat(inv["subtotal"]), strField(inv, "invoiceDate")
		id := strField(inv, "id")
		if !inStrs([]string{"issued", "partial", "paid"}, strField(inv, "status")) || tax <= 0 || date < in.From || date > in.To || exist["ar_invoice:"+id+":output"] {
			continue
		}
		if err := h.recordTaxEntry(r.Context(), u, name, taxEntrySpec{
			Kind: "output", DocType: "ar_invoice", DocID: id, DocNumber: strField(inv, "invoiceNumber"), Date: date, PartnerName: strField(inv, "customerName"),
			PartnerNPWP: strField(inv, "customerNpwp"), Base: sub, Rate: toFloat(inv["taxPercent"]), Amount: tax,
		}); err != nil {
			serverError(w, err)
			return
		}
		created++
	}
	writeJSON(w, http.StatusOK, map[string]any{"created": created})
}

// ListTaxEntries: GET /api/finance/tax/entries?period=&kind=&status=
func (h *Handler) ListTaxEntries(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colTaxEntries)
	if err != nil {
		serverError(w, err)
		return
	}
	q := r.URL.Query()
	out := []map[string]any{}
	for _, e := range list {
		if (q.Get("period") != "" && strField(e, "period") != q.Get("period")) || (q.Get("kind") != "" && strField(e, "kind") != q.Get("kind")) || (q.Get("status") != "" && strField(e, "status") != q.Get("status")) {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := strField(out[i], "date"), strField(out[j], "date"); a != b {
			return a > b
		}
		return strField(out[i], "docNumber") > strField(out[j], "docNumber")
	})
	if len(out) > 1000 {
		out = out[:1000]
	}
	writeJSON(w, http.StatusOK, out)
}

type taxManualIn struct {
	Kind             string  `json:"kind"` // output | input | withholding
	Date             string  `json:"date"`
	PartnerName      string  `json:"partnerName"`
	PartnerNPWP      string  `json:"partnerNpwp"`
	DocNumber        string  `json:"docNumber"`
	TaxInvoiceNumber string  `json:"taxInvoiceNumber"`
	Base             float64 `json:"base"`
	TaxCode          string  `json:"taxCode"`
	Amount           float64 `json:"amount"`
	CounterAccount   string  `json:"counterAccount"`
	Notes            string  `json:"notes"`
}

func validNPWP(s string) bool {
	if s == "" {
		return true
	}
	n := len(npwpDigits.ReplaceAllString(s, ""))
	return n == 15 || n == 16
}

// CreateTaxEntry: POST /api/finance/tax/entries — pencatatan manual (mis. PPh dipotong) dengan jurnal opsional.
func (h *Handler) CreateTaxEntry(w http.ResponseWriter, r *http.Request) {
	var in taxManualIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Kind, in.Date, in.PartnerName, in.PartnerNPWP, in.DocNumber, in.TaxInvoiceNumber, in.TaxCode, in.CounterAccount, in.Notes = t(in.Kind), t(in.Date), t(in.PartnerName), t(in.PartnerNPWP), t(in.DocNumber), t(in.TaxInvoiceNumber), strings.ToUpper(t(in.TaxCode)), t(in.CounterAccount), t(in.Notes)
	in.Base, in.Amount = fmtMoney2(in.Base), fmtMoney2(in.Amount)
	switch {
	case !inStrs([]string{"output", "input", "withholding"}, in.Kind):
		return400(w, "jenis harus output, input, atau withholding")
		return
	case !okDate(in.Date) || in.Date == "" || in.Date > ymd(todayWIB()):
		return400(w, "tanggal wajib dan tidak boleh di masa depan")
		return
	case in.PartnerName == "" || len(in.PartnerName) > 100 || in.DocNumber == "" || len(in.DocNumber) > 60 || len(in.TaxInvoiceNumber) > 40 || len(in.Notes) > 300:
		return400(w, "pihak & nomor dokumen wajib (maks 100/60), faktur pajak maks 40, catatan maks 300")
		return
	case !validNPWP(in.PartnerNPWP):
		return400(w, "NPWP harus 15 atau 16 digit")
		return
	case !validMoney(in.Base) || in.Base <= 0:
		return400(w, "dasar pengenaan pajak (DPP) harus lebih dari 0")
		return
	}
	snap, err := h.FS.Collection(colTaxCodes).Doc(in.TaxCode).Get(r.Context())
	if err != nil {
		return400(w, "pilih kode pajak yang valid")
		return
	}
	code := snap.Data()
	wantKind := map[string]string{"output": "vat_output", "input": "vat_input", "withholding": "withholding"}[in.Kind]
	to := strField(code, "effectiveTo")
	switch {
	case strField(code, "kind") != wantKind || code["active"] == false:
		return400(w, "kode pajak tidak sesuai jenis atau tidak aktif")
		return
	case in.Date < strField(code, "effectiveFrom") || (to != "" && in.Date > to):
		return400(w, "kode pajak tidak berlaku pada tanggal transaksi")
		return
	}
	rate := toFloat(code["ratePct"])
	calc := fmtMoney2(in.Base * rate / 100)
	if in.Amount == 0 {
		in.Amount = calc
	} else if math.Abs(in.Amount-calc) > 1 {
		return400(w, fmt.Sprintf("nilai pajak menyimpang dari perhitungan tarif (%s)", fmtRp(calc)))
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	d := map[string]any{
		"kind": in.Kind, "docType": "manual", "docId": "", "docNumber": in.DocNumber, "date": in.Date, "period": periodOf(in.Date), "partnerName": in.PartnerName, "partnerNpwp": in.PartnerNPWP,
		"taxInvoiceNumber": in.TaxInvoiceNumber, "base": in.Base, "rate": rate, "amount": in.Amount, "taxCode": in.TaxCode, "taxCodeName": strField(code, "name"), "accountCode": strField(code, "accountCode"),
		"codeMatched": true, "status": "recorded", "reviewed": false, "source": "manual", "notes": in.Notes, "journalId": "", "journalNumber": "",
		"history": []any{histEntry(u, name, "record", "", "recorded", "manual")}, "createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name,
	}
	if in.CounterAccount != "" {
		taxAcc := strField(code, "accountCode")
		desc := fmt.Sprintf("Pajak %s %s — %s", strField(code, "name"), in.DocNumber, in.PartnerName)
		lines := []jLine{{Account: in.CounterAccount, Debit: in.Amount}, {Account: taxAcc, Credit: in.Amount}}
		if in.Kind == "input" {
			lines = []jLine{{Account: taxAcc, Debit: in.Amount}, {Account: in.CounterAccount, Credit: in.Amount}}
		}
		jn, jid, err := h.postJournal(r.Context(), u, name, &journalSpec{Date: in.Date, Type: "auto", Description: desc, Lines: lines, SourceType: "tax_entry", SourceNumber: in.DocNumber})
		if err != nil {
			writeTxError(w, err, taxCodeNotFound)
			return
		}
		d["journalId"], d["journalNumber"] = jid, jn
	}
	period := strings.ReplaceAll(periodOf(in.Date), "-", "")
	ref, _, err := h.createNumbered(r.Context(), colTaxEntries, "tx_"+period, "TX", period, "entryNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateTaxEntry: PUT /api/finance/tax/entries/{id} {taxInvoiceNumber, partnerNpwp, partnerName, notes} — melengkapi data entri yang belum difile.
func (h *Handler) UpdateTaxEntry(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TaxInvoiceNumber string `json:"taxInvoiceNumber"`
		PartnerNPWP      string `json:"partnerNpwp"`
		PartnerName      string `json:"partnerName"`
		Notes            string `json:"notes"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.TaxInvoiceNumber, in.PartnerNPWP, in.PartnerName, in.Notes = t(in.TaxInvoiceNumber), t(in.PartnerNPWP), t(in.PartnerName), t(in.Notes)
	if len(in.TaxInvoiceNumber) > 40 || in.PartnerName == "" || len(in.PartnerName) > 100 || len(in.Notes) > 300 || !validNPWP(in.PartnerNPWP) {
		return400(w, "data tidak valid (faktur maks 40, nama wajib, NPWP 15/16 digit, catatan maks 300)")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colTaxEntries, "entri pajak tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "recorded" || strField(d, "filingId") != "" {
		writeError(w, http.StatusConflict, "entri berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "taxInvoiceNumber", Value: in.TaxInvoiceNumber}, {Path: "partnerNpwp", Value: in.PartnerNPWP}, {Path: "partnerName", Value: in.PartnerName}, {Path: "notes", Value: in.Notes},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "update", "recorded", "recorded", ""))}, {Path: "updatedAt", Value: time.Now()},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ReviewTaxEntry: POST /api/finance/tax/entries/{id}/review — Finance menandai entri telah diperiksa.
func (h *Handler) ReviewTaxEntry(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colTaxEntries, "entri pajak tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "recorded" {
		writeError(w, http.StatusConflict, "hanya entri recorded yang dapat ditandai diperiksa")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "reviewed", Value: true}, {Path: "reviewedByName", Value: name},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "review", "recorded", "recorded", ""))}, {Path: "updatedAt", Value: time.Now()},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// VoidTaxEntry: POST /api/finance/tax/entries/{id}/void {note} — hanya entri manual yang belum difile (jurnal dibalik).
func (h *Handler) VoidTaxEntry(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colTaxEntries, "entri pajak tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "recorded" || strField(d, "source") != "manual" || strField(d, "filingId") != "" {
		writeError(w, http.StatusConflict, "hanya entri manual yang belum difile yang dapat dibatalkan (entri otomatis dibatalkan lewat dokumen asalnya)")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if jid := strField(d, "journalId"); jid != "" {
		js, err := h.FS.Collection(colJournals).Doc(jid).Get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		orig := js.Data()
		orig["id"] = jid
		if _, err := h.reverseJournal(r.Context(), orig, ymd(todayWIB()), "pembatalan entri pajak: "+note, "reversal:"+jid, u, name); err != nil {
			writeTxError(w, err, "entri pajak tidak ditemukan")
			return
		}
	}
	ups := []firestore.Update{
		{Path: "status", Value: "voided"}, {Path: "voidNote", Value: note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "void", "recorded", "voided", note))}, {Path: "updatedAt", Value: time.Now()},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ----------------------------- rekonsiliasi & laporan ----------------------------- */

func periodParam(r *http.Request) (string, string) {
	p := strings.TrimSpace(r.URL.Query().Get("period"))
	if p == "" {
		p = ymd(todayWIB())[:7]
	}
	if len(p) != 7 || !okDate(p+"-01") {
		return "", "periode harus berformat YYYY-MM"
	}
	return p, ""
}

func entriesOf(list []map[string]any, period, kind string) []map[string]any {
	out := []map[string]any{}
	for _, e := range list {
		if strField(e, "period") == period && strField(e, "status") != "voided" && (kind == "" || strField(e, "kind") == kind) {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "date") < strField(out[j], "date") })
	return out
}

func sumTax(list []map[string]any) (float64, float64) {
	var b, a float64
	for _, e := range list {
		b += toFloat(e["base"])
		a += toFloat(e["amount"])
	}
	return fmtMoney2(b), fmtMoney2(a)
}

// TaxReconciliation: GET /api/finance/tax/reconciliation?period=
func (h *Handler) TaxReconciliation(w http.ResponseWriter, r *http.Request) {
	period, msg := periodParam(r)
	if msg != "" {
		return400(w, msg)
		return
	}
	from, to := monthRange(period)
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	entries, err := h.listDocs(r.Context(), colTaxEntries)
	if err != nil {
		serverError(w, err)
		return
	}
	rows, err := h.postedRows(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	glNet := func(code string, creditNormal bool) float64 {
		sum := 0.0
		for _, g := range rows {
			if g.Code == code && g.Date >= from && g.Date <= to && g.SourceType != "tax_filing" {
				if creditNormal {
					sum += g.Credit - g.Debit
				} else {
					sum += g.Debit - g.Credit
				}
			}
		}
		return fmtMoney2(sum)
	}
	build := func(label, kind, account string, creditNormal bool) map[string]any {
		list := entriesOf(entries, period, kind)
		_, ledger := sumTax(list)
		gl := glNet(account, creditNormal)
		return map[string]any{"label": label, "kind": kind, "account": account, "entries": int64(len(list)), "ledger": ledger, "gl": gl, "difference": fmtMoney2(ledger - gl), "ok": math.Abs(ledger-gl) < 0.01}
	}
	checks := []map[string]any{build("PPN Keluaran", "output", s.VATOutAccount, true), build("PPN Masukan", "input", s.VATInAccount, false)}
	issues := []map[string]any{}
	reviewed, total := 0, 0
	for _, e := range entriesOf(entries, period, "") {
		total++
		if e["reviewed"] == true {
			reviewed++
		}
		add := func(kind, text string) {
			issues = append(issues, map[string]any{"entryId": strField(e, "id"), "docNumber": strField(e, "docNumber"), "partner": strField(e, "partnerName"), "kind": kind, "issue": text})
		}
		if strField(e, "kind") != "withholding" || strField(e, "partnerNpwp") == "" {
			if strField(e, "partnerNpwp") == "" {
				add("npwp", "NPWP "+strField(e, "partnerName")+" belum diisi")
			}
		}
		if strField(e, "kind") != "withholding" && strField(e, "taxInvoiceNumber") == "" {
			add("faktur", "nomor faktur pajak belum diisi")
		}
		if e["codeMatched"] == false {
			add("code", fmt.Sprintf("tidak ada kode pajak yang berlaku untuk tarif %.2f%% pada %s", toFloat(e["rate"]), strField(e, "date")))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"period": period, "checks": checks, "issues": issues, "entryCount": total, "reviewedCount": reviewed})
}

// PPNReport: GET /api/finance/tax/report/ppn?period= — ringkasan SPT Masa PPN.
func (h *Handler) PPNReport(w http.ResponseWriter, r *http.Request) {
	period, msg := periodParam(r)
	if msg != "" {
		return400(w, msg)
		return
	}
	out, err := h.ppnSummary(r.Context(), period)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) ppnSummary(ctx context.Context, period string) (map[string]any, error) {
	entries, err := h.listDocs(ctx, colTaxEntries)
	if err != nil {
		return nil, err
	}
	s, err := h.loadFinSettings(ctx)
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
	from, _ := monthRange(period)
	carry := math.Max(0, accountBalanceAsOf(rows, coa, s.VATRefundAccount, addDays(from, -1)))
	outs, ins := entriesOf(entries, period, "output"), entriesOf(entries, period, "input")
	outBase, outTax := sumTax(outs)
	inBase, inTax := sumTax(ins)
	net := fmtMoney2(outTax - inTax - carry)
	return map[string]any{
		"period": period, "outputs": outs, "inputs": ins, "outputBase": outBase, "outputTax": outTax, "inputBase": inBase, "inputTax": inTax,
		"carryIn": carry, "net": net, "position": map[bool]string{true: "kurang_bayar", false: "lebih_bayar"}[net > 0.005],
	}, nil
}

func csvField(s string) string {
	if strings.ContainsAny(s, ";\"\n") {
		return "\"" + strings.ReplaceAll(s, "\"", "\"\"") + "\""
	}
	return s
}

// ExportTax: GET /api/finance/tax/export?kind=output|input|withholding&period= — data siap ekspor (CSV generik).
func (h *Handler) ExportTax(w http.ResponseWriter, r *http.Request) {
	period, msg := periodParam(r)
	if msg != "" {
		return400(w, msg)
		return
	}
	kind := r.URL.Query().Get("kind")
	if !inStrs([]string{"output", "input", "withholding"}, kind) {
		return400(w, "kind harus output, input, atau withholding")
		return
	}
	entries, err := h.listDocs(r.Context(), colTaxEntries)
	if err != nil {
		serverError(w, err)
		return
	}
	list := entriesOf(entries, period, kind)
	var sb strings.Builder
	sb.WriteString("NPWP;Nama;No Faktur Pajak;Tanggal;DPP;Tarif;Pajak;Kode Pajak;Dokumen\n")
	for _, e := range list {
		sb.WriteString(strings.Join([]string{
			csvField(npwpDigits.ReplaceAllString(strField(e, "partnerNpwp"), "")), csvField(strField(e, "partnerName")), csvField(strField(e, "taxInvoiceNumber")), strField(e, "date"),
			fmt.Sprintf("%.2f", toFloat(e["base"])), fmt.Sprintf("%.2f", toFloat(e["rate"])), fmt.Sprintf("%.2f", toFloat(e["amount"])), csvField(strField(e, "taxCode")), csvField(strField(e, "docNumber")),
		}, ";") + "\n")
	}
	writeJSON(w, http.StatusOK, map[string]any{"filename": fmt.Sprintf("pajak-%s-%s.csv", kind, period), "count": len(list), "csv": sb.String()})
}

/* -------------------------------- pembayaran & pelaporan -------------------------------- */

const filingNotFound = "pelaporan pajak tidak ditemukan"

func (h *Handler) filingSnapshot(ctx context.Context, taxType, period string) (map[string]any, []map[string]any, error) {
	if taxType == "ppn" {
		sum, err := h.ppnSummary(ctx, period)
		if err != nil {
			return nil, nil, err
		}
		list := append(append([]map[string]any{}, sum["outputs"].([]map[string]any)...), sum["inputs"].([]map[string]any)...)
		return map[string]any{
			"outputTax": sum["outputTax"], "inputTax": sum["inputTax"], "carryIn": sum["carryIn"], "net": sum["net"], "outputBase": sum["outputBase"], "inputBase": sum["inputBase"],
			"outputCount": int64(len(sum["outputs"].([]map[string]any))), "inputCount": int64(len(sum["inputs"].([]map[string]any))),
		}, list, nil
	}
	entries, err := h.listDocs(ctx, colTaxEntries)
	if err != nil {
		return nil, nil, err
	}
	list := entriesOf(entries, period, "withholding")
	byCode := map[string]float64{}
	for _, e := range list {
		byCode[strField(e, "taxCode")] += toFloat(e["amount"])
	}
	codes := []map[string]any{}
	total := 0.0
	for c, v := range byCode {
		codes = append(codes, map[string]any{"code": c, "amount": fmtMoney2(v)})
		total += v
	}
	sort.Slice(codes, func(i, j int) bool { return strField(codes[i], "code") < strField(codes[j], "code") })
	return map[string]any{"byCode": codes, "total": fmtMoney2(total), "net": fmtMoney2(total), "entryCount": int64(len(list))}, list, nil
}

// ListFilings: GET /api/finance/tax/filings
func (h *Handler) ListFilings(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colTaxFilings)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(list, func(i, j int) bool { return strField(list[i], "period") > strField(list[j], "period") })
	writeJSON(w, http.StatusOK, list)
}

// CreateFiling: POST /api/finance/tax/filings {taxType, period}
func (h *Handler) CreateFiling(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TaxType string `json:"taxType"`
		Period  string `json:"period"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.TaxType, in.Period = strings.TrimSpace(in.TaxType), strings.TrimSpace(in.Period)
	if !inStrs([]string{"ppn", "pph"}, in.TaxType) || len(in.Period) != 7 || !okDate(in.Period+"-01") || in.Period > ymd(todayWIB())[:7] {
		return400(w, "jenis pajak harus ppn atau pph dan periode YYYY-MM tidak boleh di masa depan")
		return
	}
	list, err := h.docsWhere(r.Context(), colTaxFilings, "period", in.Period)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, f := range list {
		if strField(f, "taxType") == in.TaxType && strField(f, "status") != "cancelled" {
			writeError(w, http.StatusConflict, "sudah ada pelaporan "+strField(f, "filingNumber")+" untuk periode ini")
			return
		}
	}
	snap, entries, err := h.filingSnapshot(r.Context(), in.TaxType, in.Period)
	if err != nil {
		serverError(w, err)
		return
	}
	open := 0
	for _, e := range entries {
		if strField(e, "filingId") == "" {
			open++
		}
	}
	if open == 0 {
		writeError(w, http.StatusConflict, "tidak ada entri pajak yang belum dilaporkan pada periode ini")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	d := map[string]any{"taxType": in.TaxType, "period": in.Period, "snapshot": snap, "status": "draft", "history": []any{histEntry(u, name, "create", "", "draft", "")},
		"createdAt": time.Now(), "updatedAt": time.Now(), "createdBy": u.UID, "createdByName": name}
	period := strings.ReplaceAll(in.Period, "-", "")
	ref, _, err := h.createNumbered(r.Context(), colTaxFilings, "tf_"+period, "TF", period, "filingNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// GetFiling: GET /api/finance/tax/filings/{id}
func (h *Handler) GetFiling(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colTaxFilings, filingNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// PayFiling: POST /api/finance/tax/filings/{id}/pay {date, bankAccountId, billingCode, note}
// Jurnal penyelesaian: PPN -> Dr PPN Keluaran / Cr PPN Masukan / Cr kredit bawaan / Cr Bank (kurang bayar) atau Dr PPN lebih bayar;
// PPh -> Dr Utang PPh (per kode) / Cr Bank.
func (h *Handler) PayFiling(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date          string `json:"date"`
		BankAccountID string `json:"bankAccountId"`
		BillingCode   string `json:"billingCode"`
		Note          string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Date, in.BankAccountID, in.BillingCode, in.Note = strings.TrimSpace(in.Date), strings.TrimSpace(in.BankAccountID), strings.TrimSpace(in.BillingCode), strings.TrimSpace(in.Note)
	if in.Date == "" || !okDate(in.Date) || in.Date > ymd(todayWIB()) || len(in.BillingCode) > 30 || len(in.Note) > 300 {
		return400(w, "tanggal wajib dan tidak boleh di masa depan; kode billing maks 30, catatan maks 300")
		return
	}
	ref, f, ok := h.loadDoc(w, r, colTaxFilings, filingNotFound)
	if !ok {
		return
	}
	if st := strField(f, "status"); st != "draft" {
		writeError(w, http.StatusConflict, "pelaporan berstatus \""+st+"\" tidak dapat dibayar")
		return
	}
	taxType, period := strField(f, "taxType"), strField(f, "period")
	snap, entries, err := h.filingSnapshot(r.Context(), taxType, period)
	if err != nil {
		serverError(w, err)
		return
	}
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	net := toFloat(snap["net"])
	var lines []jLine
	if taxType == "ppn" {
		outT, inT, carry := toFloat(snap["outputTax"]), toFloat(snap["inputTax"]), toFloat(snap["carryIn"])
		lines = []jLine{}
		if outT > 0 {
			lines = append(lines, jLine{Account: s.VATOutAccount, Debit: outT})
		}
		if inT > 0 {
			lines = append(lines, jLine{Account: s.VATInAccount, Credit: inT})
		}
		if carry > 0 {
			lines = append(lines, jLine{Account: s.VATRefundAccount, Credit: carry})
		}
		if net > 0.005 {
			lines = append(lines, jLine{Credit: net})
		} else if net < -0.005 {
			lines = append(lines, jLine{Account: s.VATRefundAccount, Debit: -net})
		}
	} else {
		for _, c := range snap["byCode"].([]map[string]any) {
			acc := "2-1700"
			for _, e := range entries {
				if strField(e, "taxCode") == strField(c, "code") && strField(e, "accountCode") != "" {
					acc = strField(e, "accountCode")
					break
				}
			}
			lines = append(lines, jLine{Account: acc, Debit: toFloat(c["amount"])})
		}
		lines = append(lines, jLine{Credit: net})
	}
	var bank map[string]any
	if net > 0.005 {
		b, msg, err := h.loadBankAccount(r.Context(), in.BankAccountID)
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			return400(w, "rekening pembayaran pajak: "+msg)
			return
		}
		bank = b
		for i := range lines {
			if lines[i].Account == "" {
				lines[i].Account = strField(b, "glAccount")
			}
		}
	} else {
		// tidak ada setoran: baris bank (jika ada karena pembulatan) dibuang
		kept := lines[:0]
		for _, l := range lines {
			if l.Account != "" {
				kept = append(kept, l)
			}
		}
		lines = kept
	}
	if len(lines) < 2 {
		return400(w, "tidak ada nilai pajak untuk diselesaikan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	no := strField(f, "filingNumber")
	jn, jid, err := h.postJournal(r.Context(), u, name, &journalSpec{
		Date: in.Date, Type: "auto", Description: fmt.Sprintf("Penyelesaian pajak %s periode %s (%s)", strings.ToUpper(taxType), period, no), Lines: lines,
		SourceType: "tax_filing", SourceID: ref.ID, SourceKey: "tax_filing:" + ref.ID, SourceNumber: no,
	})
	if err != nil {
		writeTxError(w, err, filingNotFound)
		return
	}
	cashNo := ""
	if bank != nil {
		cashNo, _ = h.recordSystemCashTxn(r.Context(), u, name, cashSpec{
			AccountID: in.BankAccountID, Type: "payment", Date: in.Date, Amount: net, Counterparty: "Kas Negara", Reference: firstNonEmpty(in.BillingCode, no),
			Description: fmt.Sprintf("Setoran pajak %s periode %s", strings.ToUpper(taxType), period), Source: "tax_payment", SourceID: ref.ID, SourceKey: "tax_payment:" + ref.ID,
		})
	}
	for _, e := range entries {
		if strField(e, "filingId") == "" {
			_, _ = h.FS.Collection(colTaxEntries).Doc(strField(e, "id")).Update(r.Context(), []firestore.Update{{Path: "filingId", Value: ref.ID}, {Path: "filingNumber", Value: no}, {Path: "updatedAt", Value: time.Now()}})
		}
	}
	ups := []firestore.Update{
		{Path: "snapshot", Value: snap}, {Path: "status", Value: "paid"}, {Path: "paidDate", Value: in.Date}, {Path: "paidAmount", Value: math.Max(0, net)}, {Path: "billingCode", Value: in.BillingCode},
		{Path: "bankAccountId", Value: in.BankAccountID}, {Path: "journalId", Value: jid}, {Path: "journalNumber", Value: jn}, {Path: "cashTxnNumber", Value: cashNo},
		{Path: "history", Value: appendHist(f, histEntry(u, name, "pay", "draft", "paid", fmt.Sprintf("setor %s, jurnal %s", fmtRp(math.Max(0, net)), jn)))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft"}, ups); writeTxError(w, err, filingNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ReportFiling: POST /api/finance/tax/filings/{id}/report {reportDate, receiptNumber}
func (h *Handler) ReportFiling(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ReportDate    string `json:"reportDate"`
		ReceiptNumber string `json:"receiptNumber"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.ReportDate, in.ReceiptNumber = strings.TrimSpace(in.ReportDate), strings.TrimSpace(in.ReceiptNumber)
	if !okDate(in.ReportDate) || in.ReportDate == "" || in.ReportDate > ymd(todayWIB()) || in.ReceiptNumber == "" || len(in.ReceiptNumber) > 60 {
		return400(w, "tanggal lapor (tidak di masa depan) dan nomor bukti penerimaan (NTPN/BPE) wajib")
		return
	}
	ref, f, ok := h.loadDoc(w, r, colTaxFilings, filingNotFound)
	if !ok {
		return
	}
	if strField(f, "status") != "paid" {
		writeError(w, http.StatusConflict, "pelaporan hanya setelah pembayaran/penyelesaian dicatat")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "reported"}, {Path: "reportDate", Value: in.ReportDate}, {Path: "receiptNumber", Value: in.ReceiptNumber},
		{Path: "history", Value: appendHist(f, histEntry(u, name, "report", "paid", "reported", in.ReceiptNumber))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"paid"}, ups); writeTxError(w, err, filingNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelFiling: POST /api/finance/tax/filings/{id}/cancel {note} — hanya draft.
func (h *Handler) CancelFiling(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, f, ok := h.loadDoc(w, r, colTaxFilings, filingNotFound)
	if !ok {
		return
	}
	if strField(f, "status") != "draft" {
		writeError(w, http.StatusConflict, "hanya pelaporan draft yang dapat dibatalkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"}, {Path: "history", Value: appendHist(f, histEntry(u, name, "cancel", "draft", "cancelled", note))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft"}, ups); writeTxError(w, err, filingNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
