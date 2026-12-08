package handlers

import (
	"context"
	"net/http"
	"sort"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Modul Sales & Distribution: bagian inti yang dipakai bersama oleh Customer, Quotation/SO, Pricing,
// Delivery Order, Sales Invoice (memakai koleksi ar_invoices milik Finance), Return/Credit Note, dan Reporting.

const (
	colSO            = "sales_orders"
	colCustomers     = "customers"
	colQuotations    = "quotations"
	colDO            = "delivery_orders"
	colSReturns      = "sales_returns"
	colCreditNotes   = "credit_notes"
	colPriceLists    = "price_lists"
	colDiscRules     = "discount_rules"
	colPriceAudit    = "price_audit"
	colSalesTargets  = "sales_targets"
	colSalesActions  = "sales_actions"
	colSalesSettings = "sales_settings"
)

// Jenis dokumen penjualan yang memakai engine approval Procurement.
const (
	dtCustomer   = "customer"
	dtQuotation  = "quotation"
	dtSO         = "so"
	dtSReturn    = "sreturn"
	dtCreditNote = "creditnote"
)

// SdMenus: menu modul Sales & Distribution (dipakai untuk data referensi bersama dan approval).
var SdMenus = []string{
	"customers", "sd-quotations", "sales-orders", "sd-pricing", "sd-delivery", "sd-invoices", "sd-returns", "sd-reports",
}

func init() {
	procKinds[dtCustomer] = procKind{dtCustomer, colCustomers, "customer tidak ditemukan", "code", "active", "rejected", "revision"}
	procKinds[dtQuotation] = procKind{dtQuotation, colQuotations, "quotation tidak ditemukan", "quotationNumber", "approved", "rejected", "revision"}
	procKinds[dtSO] = procKind{dtSO, colSO, "sales order tidak ditemukan", "soNumber", "approved", "rejected", "revision"}
	procKinds[dtSReturn] = procKind{dtSReturn, colSReturns, "retur tidak ditemukan", "returnNumber", "approved", "rejected", "revision"}
	procKinds[dtCreditNote] = procKind{dtCreditNote, colCreditNotes, "credit note tidak ditemukan", "cnNumber", "approved", "rejected", "revision"}
}

func custUsable(c map[string]any) bool {
	st := strField(c, "status")
	return st == "" || st == "active"
}

func tierRank(t string) int {
	switch t {
	case "manager":
		return 1
	case "admin":
		return 2
	case "super_admin":
		return 3
	}
	return 0
}

func raiseTier(cur, t string) string {
	if tierRank(t) > tierRank(cur) {
		return t
	}
	return cur
}

// approvalExtra: langkah approval tambahan yang dituntut oleh tingkat pelanggaran (manager sudah ada pada alur bawaan).
func approvalExtra(tier string) string {
	if tier == "admin" || tier == "super_admin" {
		return tier
	}
	return ""
}

/* ------------------------------- pengaturan ------------------------------- */

type salesSettings struct {
	CustomerApproval            bool    `json:"customerApproval"`            // pelanggan baru wajib approval sebelum aktif
	CreditMode                  string  `json:"creditMode"`                  // block | warn | exception
	StockMode                   string  `json:"stockMode"`                   // block | warn | off
	BillingBasis                string  `json:"billingBasis"`                // delivery (qty terkirim) | order (qty pesanan)
	QuotationValidDays          int     `json:"quotationValidDays"`          // masa berlaku bawaan quotation
	DefaultTermDays             int     `json:"defaultTermDays"`             // termin bawaan bila pelanggan belum punya
	SOApprovalThreshold         float64 `json:"soApprovalThreshold"`         // SO >= nilai ini wajib approval (0 = hanya bila ada pelanggaran)
	DiscountLimitStaff          float64 `json:"discountLimitStaff"`          // diskon manual s.d. batas ini tanpa approval (%)
	DiscountLimitManager        float64 `json:"discountLimitManager"`        // s.d. batas ini cukup Manager (%)
	DiscountLimitAdmin          float64 `json:"discountLimitAdmin"`          // s.d. batas ini cukup Admin; di atasnya Super Admin (%)
	MinMarginPct                float64 `json:"minMarginPct"`                // margin minimum (%) terhadap harga pokok; 0 = tidak diperiksa
	ReturnWindowDays            int     `json:"returnWindowDays"`            // periode klaim retur sejak barang dikirim
	CreditNoteApprovalThreshold float64 `json:"creditNoteApprovalThreshold"` // credit note >= nilai ini wajib approval
}

func defaultSalesSettings() salesSettings {
	return salesSettings{
		CustomerApproval: true, CreditMode: "exception", StockMode: "warn", BillingBasis: "delivery",
		QuotationValidDays: 14, DefaultTermDays: 30, SOApprovalThreshold: 100_000_000,
		DiscountLimitStaff: 5, DiscountLimitManager: 15, DiscountLimitAdmin: 25, MinMarginPct: 0,
		ReturnWindowDays: 14, CreditNoteApprovalThreshold: 5_000_000,
	}
}

func (h *Handler) loadSalesSettings(ctx context.Context) (salesSettings, error) {
	s := defaultSalesSettings()
	snap, err := h.FS.Collection(colSalesSettings).Doc("main").Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return s, nil
		}
		return s, err
	}
	d := snap.Data()
	if v, ok := d["customerApproval"].(bool); ok {
		s.CustomerApproval = v
	}
	if v := strField(d, "creditMode"); v != "" {
		s.CreditMode = v
	}
	if v := strField(d, "stockMode"); v != "" {
		s.StockMode = v
	}
	if v := strField(d, "billingBasis"); v != "" {
		s.BillingBasis = v
	}
	s.QuotationValidDays = int(numOr(d, "quotationValidDays", float64(s.QuotationValidDays)))
	s.DefaultTermDays = int(numOr(d, "defaultTermDays", float64(s.DefaultTermDays)))
	s.ReturnWindowDays = int(numOr(d, "returnWindowDays", float64(s.ReturnWindowDays)))
	s.SOApprovalThreshold = numOr(d, "soApprovalThreshold", s.SOApprovalThreshold)
	s.DiscountLimitStaff = numOr(d, "discountLimitStaff", s.DiscountLimitStaff)
	s.DiscountLimitManager = numOr(d, "discountLimitManager", s.DiscountLimitManager)
	s.DiscountLimitAdmin = numOr(d, "discountLimitAdmin", s.DiscountLimitAdmin)
	s.MinMarginPct = numOr(d, "minMarginPct", s.MinMarginPct)
	s.CreditNoteApprovalThreshold = numOr(d, "creditNoteApprovalThreshold", s.CreditNoteApprovalThreshold)
	return s, nil
}

func (s *salesSettings) validate() string {
	switch {
	case !inStrs([]string{"block", "warn", "exception"}, s.CreditMode):
		return "mode batas kredit harus block, warn, atau exception"
	case !inStrs([]string{"block", "warn", "off"}, s.StockMode):
		return "mode pemeriksaan stok harus block, warn, atau off"
	case !inStrs([]string{"delivery", "order"}, s.BillingBasis):
		return "dasar penagihan harus delivery atau order"
	case s.QuotationValidDays < 1 || s.QuotationValidDays > 365:
		return "masa berlaku quotation 1-365 hari"
	case s.DefaultTermDays < 0 || s.DefaultTermDays > 365 || s.ReturnWindowDays < 0 || s.ReturnWindowDays > 365:
		return "termin dan periode klaim retur 0-365 hari"
	case !validMoney(s.SOApprovalThreshold) || !validMoney(s.CreditNoteApprovalThreshold):
		return "ambang approval tidak valid"
	case badNumber(s.DiscountLimitStaff) || badNumber(s.DiscountLimitManager) || badNumber(s.DiscountLimitAdmin) ||
		s.DiscountLimitStaff < 0 || s.DiscountLimitStaff > s.DiscountLimitManager || s.DiscountLimitManager > s.DiscountLimitAdmin || s.DiscountLimitAdmin > 100:
		return "batas diskon harus berurutan: Staff <= Manager <= Admin <= 100 (%)"
	case badNumber(s.MinMarginPct) || s.MinMarginPct < 0 || s.MinMarginPct > 100:
		return "margin minimum harus antara 0 dan 100 (%)"
	}
	return ""
}

func (s salesSettings) toMap() map[string]any {
	return map[string]any{
		"customerApproval": s.CustomerApproval, "creditMode": s.CreditMode, "stockMode": s.StockMode, "billingBasis": s.BillingBasis,
		"quotationValidDays": int64(s.QuotationValidDays), "defaultTermDays": int64(s.DefaultTermDays), "returnWindowDays": int64(s.ReturnWindowDays),
		"soApprovalThreshold": s.SOApprovalThreshold, "discountLimitStaff": s.DiscountLimitStaff, "discountLimitManager": s.DiscountLimitManager,
		"discountLimitAdmin": s.DiscountLimitAdmin, "minMarginPct": s.MinMarginPct, "creditNoteApprovalThreshold": s.CreditNoteApprovalThreshold,
	}
}

// GetSalesSettings: GET /api/sales/settings
func (h *Handler) GetSalesSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// PutSalesSettings: PUT /api/sales/settings (Admin)
func (h *Handler) PutSalesSettings(w http.ResponseWriter, r *http.Request) {
	s := defaultSalesSettings()
	if err := decode(w, r, &s); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := s.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	d := s.toMap()
	d["updatedAt"], d["updatedBy"], d["updatedByName"] = time.Now(), u.UID, name
	if _, err := h.FS.Collection(colSalesSettings).Doc("main").Set(r.Context(), d); err != nil {
		serverError(w, err)
		return
	}
	h.priceAudit(r.Context(), u, name, "settings", "settings", "main", "", "Kebijakan penjualan diubah", d)
	writeJSON(w, http.StatusOK, s)
}

// priceAudit mencatat perubahan harga/diskon/kebijakan pada audit trail (best effort).
func (h *Handler) priceAudit(ctx context.Context, u *middleware.User, name, action, refType, refID, refNumber, note string, detail map[string]any) {
	d := map[string]any{
		"action": action, "refType": refType, "refId": refID, "refNumber": refNumber, "note": note,
		"by": u.UID, "byName": name, "at": time.Now(),
	}
	if detail != nil {
		d["detail"] = detail
	}
	_, _, _ = h.FS.Collection(colPriceAudit).Add(ctx, d)
}

/* ------------------------- alokasi stok & eksposur kredit ------------------------- */

// reservedByProduct: qty yang sudah dialokasikan untuk SO disetujui tetapi belum dikirim.
func (h *Handler) reservedByProduct(ctx context.Context, excludeSO string) (map[string]float64, error) {
	out := map[string]float64{}
	for _, st := range []string{"approved", "in_delivery"} {
		list, err := h.docsWhere(ctx, colSO, "status", st)
		if err != nil {
			return nil, err
		}
		for _, so := range list {
			if strField(so, "id") == excludeSO {
				continue
			}
			for _, it := range anyList(so["items"]) {
				if rest := toFloat(it["qty"]) - toFloat(it["delivered"]); rest > 0 {
					out[strField(it, "productId")] += rest
				}
			}
		}
	}
	return out, nil
}

// creditExposure: piutang berjalan (invoice terbit/sebagian) dan nilai SO terbuka yang belum ditagih.
func (h *Handler) creditExposure(ctx context.Context, custID, excludeSO string) (float64, float64, error) {
	invs, err := h.docsWhere(ctx, colARInvoices, "customerId", custID)
	if err != nil {
		return 0, 0, err
	}
	ar := 0.0
	billed := map[string]float64{}
	for _, inv := range invs {
		st := strField(inv, "status")
		if st == "draft" || st == "cancelled" {
			continue
		}
		if st == "issued" || st == "partial" {
			ar += toFloat(inv["outstanding"])
		}
		billed[strField(inv, "soId")] += toFloat(inv["total"])
	}
	sos, err := h.docsWhere(ctx, colSO, "customerId", custID)
	if err != nil {
		return 0, 0, err
	}
	open := 0.0
	for _, so := range sos {
		id := strField(so, "id")
		if id == excludeSO {
			continue
		}
		switch strField(so, "status") {
		case "approved", "in_delivery", "delivered":
			if rest := toFloat(so["total"]) - billed[id]; rest > 0 {
				open += rest
			}
		}
	}
	return fmtMoney2(ar), fmtMoney2(open), nil
}

// warehousePicks mengalokasikan qty dari saldo gudang (FEFO lalu FIFO menurut bin) dan mengembalikan
// daftar pick {binId, lotNo, qty} beserta kekurangan. claimed = qty yang sudah dipegang dokumen lain (kunci pid|bin|lot).
func (h *Handler) warehousePicks(ctx context.Context, wh, pid string, qty float64, claimed map[string]float64) ([]any, float64, error) {
	rows, err := h.docsWhere(ctx, colBalances, "productId", pid)
	if err != nil {
		return nil, 0, err
	}
	lots, err := h.docsWhere(ctx, colLots, "productId", pid)
	if err != nil {
		return nil, 0, err
	}
	expiry := map[string]string{}
	blocked := map[string]bool{}
	for _, l := range lots {
		expiry[strField(l, "lotNo")] = strField(l, "expiryDate")
		if st := strField(l, "status"); st == "quarantine" || st == "recalled" {
			blocked[strField(l, "lotNo")] = true
		}
	}
	cand := []map[string]any{}
	for _, b := range rows {
		if strField(b, "warehouseId") != wh || toFloat(b["qty"]) <= 0 || blocked[strField(b, "lotNo")] {
			continue
		}
		cand = append(cand, b)
	}
	exp := func(m map[string]any) string {
		if e := expiry[strField(m, "lotNo")]; e != "" {
			return e
		}
		return "9999-12-31"
	}
	sort.Slice(cand, func(i, j int) bool {
		if a, b := exp(cand[i]), exp(cand[j]); a != b {
			return a < b
		}
		if a, b := strField(cand[i], "lotNo"), strField(cand[j], "lotNo"); a != b {
			return a < b
		}
		return strField(cand[i], "binId") < strField(cand[j], "binId")
	})
	need := qty
	picks := []any{}
	for _, b := range cand {
		if need <= 0 {
			break
		}
		key := pid + "|" + strField(b, "binId") + "|" + strField(b, "lotNo")
		free := toFloat(b["qty"]) - claimed[key]
		if free <= 0 {
			continue
		}
		take := free
		if take > need {
			take = need
		}
		claimed[key] += take
		need -= take
		picks = append(picks, map[string]any{"binId": strField(b, "binId"), "lotNo": strField(b, "lotNo"), "qty": take})
	}
	return picks, need, nil
}

// openDOClaims: qty saldo gudang yang sudah dipegang DO lain yang belum dikirim (draft/picking/packed).
func (h *Handler) openDOClaims(ctx context.Context, wh, excludeDO string) (map[string]float64, error) {
	list, err := h.docsWhere(ctx, colDO, "warehouseId", wh)
	if err != nil {
		return nil, err
	}
	claimed := map[string]float64{}
	for _, d := range list {
		if strField(d, "id") == excludeDO {
			continue
		}
		if st := strField(d, "status"); st != "draft" && st != "picking" && st != "packed" {
			continue
		}
		for _, it := range anyList(d["items"]) {
			for _, p := range anyList(it["picks"]) {
				claimed[strField(it, "productId")+"|"+strField(p, "binId")+"|"+strField(p, "lotNo")] += toFloat(p["qty"])
			}
		}
	}
	return claimed, nil
}

/* ------------------------- sinkronisasi status Sales Order ------------------------- */

// refreshSO menghitung ulang qty tertagih/retur dan status pemenuhan SO (qty terkirim dijaga oleh DO).
// SO lama tanpa status tidak diubah statusnya.
func (h *Handler) refreshSO(ctx context.Context, soID string) {
	if badID(soID) {
		return
	}
	ref := h.FS.Collection(colSO).Doc(soID)
	invs, err := h.docsWhere(ctx, colARInvoices, "soId", soID)
	if err != nil {
		return
	}
	rets, err := h.docsWhere(ctx, colSReturns, "soId", soID)
	if err != nil {
		return
	}
	invoiced := map[int]float64{}
	for _, inv := range invs {
		if st := strField(inv, "status"); st == "draft" || st == "cancelled" {
			continue
		}
		for _, it := range anyList(inv["items"]) {
			invoiced[int(toInt(it["soLine"]))] += toFloat(it["qty"])
		}
	}
	returned := map[int]float64{}
	for _, rt := range rets {
		if st := strField(rt, "status"); st != "received" && st != "completed" {
			continue
		}
		for _, it := range anyList(rt["items"]) {
			returned[int(toInt(it["soLine"]))] += toFloat(it["acceptedQty"])
		}
	}
	_ = h.FS.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		so := snap.Data()
		items := anyList(so["items"])
		var ordered, delivered, billed float64
		out := make([]any, len(items))
		for i, it := range items {
			ordered += toFloat(it["qty"])
			delivered += toFloat(it["delivered"])
			billed += invoiced[i]
			it["invoiced"], it["returned"] = invoiced[i], returned[i]
			out[i] = it
		}
		st := strField(so, "status")
		ns := st
		if st == "approved" || st == "in_delivery" || st == "delivered" || st == "closed" {
			switch {
			case ordered > 0 && delivered >= ordered && billed >= ordered:
				ns = "closed"
			case ordered > 0 && delivered >= ordered:
				ns = "delivered"
			case delivered > 0:
				ns = "in_delivery"
			default:
				ns = "approved"
			}
		}
		dStat, bStat := "none", "none"
		if delivered > 0 {
			dStat = "partial"
		}
		if ordered > 0 && delivered >= ordered {
			dStat = "full"
		}
		if billed > 0 {
			bStat = "partial"
		}
		if ordered > 0 && billed >= ordered {
			bStat = "full"
		}
		ups := []firestore.Update{
			{Path: "items", Value: out}, {Path: "orderedQty", Value: ordered}, {Path: "deliveredQty", Value: delivered},
			{Path: "invoicedQty", Value: billed}, {Path: "deliveryStatus", Value: dStat}, {Path: "billingStatus", Value: bStat},
		}
		if ns != st {
			e := map[string]any{"at": time.Now(), "action": "status", "from": st, "to": ns, "byName": "Sistem", "note": "Pemenuhan pesanan diperbarui"}
			ups = append(ups, firestore.Update{Path: "status", Value: ns}, firestore.Update{Path: "history", Value: appendHist(so, e)})
		}
		return tx.Update(ref, ups)
	})
}

// filterDemandSOs: hanya SO yang sah sebagai permintaan (bukan draft/menunggu approval/ditolak/revisi/batal).
// SO lama tanpa status ikut dihitung.
func filterDemandSOs(list []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(list))
	for _, so := range list {
		switch strField(so, "status") {
		case "draft", "pending_approval", "rejected", "revision", "cancelled":
			continue
		}
		out = append(out, so)
	}
	return out
}
