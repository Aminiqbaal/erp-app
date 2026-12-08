package handlers

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
	"erp-backend/internal/models"
)

// Modul Procurement & Purchasing: bagian inti yang dipakai bersama oleh PR, RFQ, Supplier, PO,
// Goods Receipt, Purchase Invoice, serta Approval & Budget Control.

const (
	colSuppliers     = "suppliers"
	colPR            = "purchase_requisitions"
	colRFQ           = "rfqs"
	colPO            = "purchase_orders"
	colGR            = "goods_receipts"
	colPInvoices     = "purchase_invoices"
	colAPLedger      = "ap_ledger"
	colCostCenters   = "cost_centers"
	colBudgets       = "budgets"
	colApprovalRules = "approval_rules"
	colProcSettings  = "procurement_settings"
	colStockMoves    = "stock_movements"
)

// Jenis dokumen yang melewati alur approval.
const (
	dtPR       = "pr"
	dtPO       = "po"
	dtRFQ      = "rfq"
	dtGR       = "gr"
	dtInvoice  = "invoice"
	dtSupplier = "supplier"
)

// Daftar menu yang berkaitan dengan modul Procurement (dipakai untuk data referensi bersama).
var ProcMenus = []string{
	"proc-requisitions", "proc-rfq", "proc-suppliers", "purchase-orders",
	"proc-receipts", "proc-invoices", "proc-approvals", "proc-budget",
}

/* ------------------------------ helper kecil ------------------------------ */

func inStrs(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func badID(id string) bool { return id == "" || strings.Contains(id, "/") }

// fmtRp: 1234567 -> "Rp 1.234.567" (untuk pesan error).
func fmtRp(v float64) string {
	n := int64(math.Round(v))
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-Rp " + b.String()
	}
	return "Rp " + b.String()
}

func sortByTimeDesc(list []map[string]any, key string) {
	sort.SliceStable(list, func(i, j int) bool {
		ti, _ := list[i][key].(time.Time)
		tj, _ := list[j][key].(time.Time)
		return ti.After(tj)
	})
}

func strList(v any) []string {
	raw, _ := v.([]any)
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func anyList(v any) []map[string]any {
	raw, _ := v.([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, x := range raw {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func toAnyList(list []map[string]any) []any {
	out := make([]any, len(list))
	for i := range list {
		out[i] = list[i]
	}
	return out
}

// loadDoc membaca dokumen {id} dari path; menulis respons error bila gagal.
func (h *Handler) loadDoc(w http.ResponseWriter, r *http.Request, col, notFound string) (*firestore.DocumentRef, map[string]any, bool) {
	ref := h.FS.Collection(col).Doc(r.PathValue("id"))
	snap, err := ref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, notFound)
			return nil, nil, false
		}
		serverError(w, err)
		return nil, nil, false
	}
	return ref, snap.Data(), true
}

// listCol: GET daftar dokumen satu koleksi (terbaru dulu, diurutkan di memori agar tanpa composite index).
func (h *Handler) listCol(w http.ResponseWriter, r *http.Request, col string, filter func(m map[string]any) bool) {
	it := h.FS.Collection(col).Documents(r.Context())
	defer it.Stop()
	out := []map[string]any{}
	for {
		snap, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			serverError(w, err)
			return
		}
		m := snapToMap(snap)
		if filter != nil && !filter(m) {
			continue
		}
		out = append(out, m)
	}
	sortByTimeDesc(out, "createdAt")
	writeJSON(w, http.StatusOK, out)
}

// hasAnyMenu: apakah role pemanggil memiliki salah satu menu (sama dengan penjaga route can()).
func (h *Handler) hasAnyMenu(ctx context.Context, u *middleware.User, keys ...string) bool {
	set, err := h.configuredMenus(ctx, u.RoleName)
	if err != nil {
		return false
	}
	for _, k := range keys {
		if set[k] {
			return true
		}
	}
	return false
}

// txUpdateIf memperbarui dokumen bila statusnya masih salah satu dari allowed (menghindari balapan).
func (h *Handler) txUpdateIf(ctx context.Context, ref *firestore.DocumentRef, allowed []string, ups []firestore.Update) error {
	return h.FS.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		st := strField(snap.Data(), "status")
		if !inStrs(allowed, st) {
			return uerr(http.StatusConflict, "status dokumen sudah berubah menjadi \""+st+"\"; muat ulang lalu coba lagi")
		}
		return tx.Update(ref, ups)
	})
}

// createNumbered membuat dokumen dengan nomor atomik. period kosong => PREFIX-0001 (global),
// selain itu PREFIX-YYYYMM-0001 (counter per bulan).
func (h *Handler) createNumbered(ctx context.Context, col, counterID, prefix, period, numberField string, data map[string]any) (*firestore.DocumentRef, string, error) {
	counterRef := h.FS.Collection("counters").Doc(counterID)
	ref := h.FS.Collection(col).NewDoc()
	number := ""
	err := h.FS.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		next, err := nextCounter(tx, counterRef)
		if err != nil {
			return err
		}
		if period == "" {
			number = fmt.Sprintf("%s-%04d", prefix, next)
		} else {
			number = fmt.Sprintf("%s-%s-%04d", prefix, period, next)
		}
		d := make(map[string]any, len(data)+1)
		for k, v := range data {
			d[k] = v
		}
		d[numberField] = number
		return tx.Create(ref, d)
	})
	return ref, number, err
}

/* -------------------------------- histori -------------------------------- */

func histEntry(u *middleware.User, name, action, from, to, note string) map[string]any {
	return map[string]any{
		"at": time.Now(), "by": u.UID, "byName": name, "byEmail": u.Email,
		"action": action, "from": from, "to": to, "note": note,
	}
}

// appendHist mengembalikan array history dokumen + entri baru.
func appendHist(d map[string]any, e map[string]any) []any {
	old, _ := d["history"].([]any)
	out := make([]any, 0, len(old)+1)
	out = append(out, old...)
	return append(out, e)
}

/* ------------------------------- pengaturan ------------------------------- */

type procSettings struct {
	BudgetMode               string   `json:"budgetMode"`               // block | warn | exception
	MinInvitedSuppliers      int      `json:"minInvitedSuppliers"`      // minimal supplier diundang pada RFQ
	RFQApprovalThreshold     float64  `json:"rfqApprovalThreshold"`     // nilai pemenang RFQ yang butuh approval
	POConfirmationRequired   bool     `json:"poConfirmationRequired"`   // PO harus dikonfirmasi supplier sebelum penerimaan
	GRTolerancePct           float64  `json:"grTolerancePct"`           // toleransi kelebihan penerimaan (%)
	GRApproval               string   `json:"grApproval"`               // exceptions | always | never
	MatchingMode             string   `json:"matchingMode"`             // 3way (PO+GR+Invoice) | 2way (PO+Invoice)
	PriceTolerancePct        float64  `json:"priceTolerancePct"`        // toleransi selisih harga invoice vs PO (%)
	TaxTolerance             float64  `json:"taxTolerance"`             // toleransi selisih pajak (Rp)
	InvoiceApprovalThreshold float64  `json:"invoiceApprovalThreshold"` // invoice >= nilai ini wajib approval
	WeightPrice              float64  `json:"weightPrice"`
	WeightQuality            float64  `json:"weightQuality"`
	WeightLeadTime           float64  `json:"weightLeadTime"`
	WeightTerms              float64  `json:"weightTerms"`
	EvalIntervalDays         int      `json:"evalIntervalDays"`     // jeda evaluasi berkala supplier
	RequiredSupplierDocs     []string `json:"requiredSupplierDocs"` // dokumen legal wajib supplier
}

func defaultProcSettings() procSettings {
	return procSettings{
		BudgetMode: "exception", MinInvitedSuppliers: 2, RFQApprovalThreshold: 25_000_000,
		POConfirmationRequired: false, GRTolerancePct: 0, GRApproval: "exceptions",
		MatchingMode: "3way", PriceTolerancePct: 2, TaxTolerance: 1000, InvoiceApprovalThreshold: 10_000_000,
		WeightPrice: 50, WeightQuality: 25, WeightLeadTime: 15, WeightTerms: 10,
		EvalIntervalDays: 180, RequiredSupplierDocs: []string{"NPWP", "NIB"},
	}
}

func (s procSettings) toMap() map[string]any {
	docs := make([]any, 0, len(s.RequiredSupplierDocs))
	for _, d := range s.RequiredSupplierDocs {
		docs = append(docs, d)
	}
	return map[string]any{
		"budgetMode": s.BudgetMode, "minInvitedSuppliers": int64(s.MinInvitedSuppliers),
		"rfqApprovalThreshold": s.RFQApprovalThreshold, "poConfirmationRequired": s.POConfirmationRequired,
		"grTolerancePct": s.GRTolerancePct, "grApproval": s.GRApproval, "matchingMode": s.MatchingMode,
		"priceTolerancePct": s.PriceTolerancePct, "taxTolerance": s.TaxTolerance,
		"invoiceApprovalThreshold": s.InvoiceApprovalThreshold,
		"weightPrice":              s.WeightPrice, "weightQuality": s.WeightQuality,
		"weightLeadTime": s.WeightLeadTime, "weightTerms": s.WeightTerms,
		"evalIntervalDays": int64(s.EvalIntervalDays), "requiredSupplierDocs": docs,
	}
}

func numOr(d map[string]any, key string, def float64) float64 {
	if v, ok := d[key]; ok {
		return toFloat(v)
	}
	return def
}

func procSettingsFromMap(d map[string]any) procSettings {
	s := defaultProcSettings()
	if v := strField(d, "budgetMode"); v != "" {
		s.BudgetMode = v
	}
	if v := strField(d, "grApproval"); v != "" {
		s.GRApproval = v
	}
	if v := strField(d, "matchingMode"); v != "" {
		s.MatchingMode = v
	}
	s.MinInvitedSuppliers = int(numOr(d, "minInvitedSuppliers", float64(s.MinInvitedSuppliers)))
	s.RFQApprovalThreshold = numOr(d, "rfqApprovalThreshold", s.RFQApprovalThreshold)
	if v, ok := d["poConfirmationRequired"].(bool); ok {
		s.POConfirmationRequired = v
	}
	s.GRTolerancePct = numOr(d, "grTolerancePct", s.GRTolerancePct)
	s.PriceTolerancePct = numOr(d, "priceTolerancePct", s.PriceTolerancePct)
	s.TaxTolerance = numOr(d, "taxTolerance", s.TaxTolerance)
	s.InvoiceApprovalThreshold = numOr(d, "invoiceApprovalThreshold", s.InvoiceApprovalThreshold)
	s.WeightPrice = numOr(d, "weightPrice", s.WeightPrice)
	s.WeightQuality = numOr(d, "weightQuality", s.WeightQuality)
	s.WeightLeadTime = numOr(d, "weightLeadTime", s.WeightLeadTime)
	s.WeightTerms = numOr(d, "weightTerms", s.WeightTerms)
	s.EvalIntervalDays = int(numOr(d, "evalIntervalDays", float64(s.EvalIntervalDays)))
	if _, ok := d["requiredSupplierDocs"]; ok {
		s.RequiredSupplierDocs = strList(d["requiredSupplierDocs"])
	}
	return s
}

func (s *procSettings) validate() string {
	switch {
	case s.BudgetMode != "block" && s.BudgetMode != "warn" && s.BudgetMode != "exception":
		return "kebijakan anggaran harus block, warn, atau exception"
	case s.GRApproval != "exceptions" && s.GRApproval != "always" && s.GRApproval != "never":
		return "approval penerimaan harus exceptions, always, atau never"
	case s.MatchingMode != "3way" && s.MatchingMode != "2way":
		return "mode matching harus 3way atau 2way"
	case s.MinInvitedSuppliers < 1 || s.MinInvitedSuppliers > 20:
		return "minimal supplier diundang antara 1 dan 20"
	case !validMoney(s.RFQApprovalThreshold) || !validMoney(s.InvoiceApprovalThreshold) || !validMoney(s.TaxTolerance):
		return "nilai ambang/toleransi tidak valid"
	case badNumber(s.GRTolerancePct) || s.GRTolerancePct < 0 || s.GRTolerancePct > 100:
		return "toleransi penerimaan harus 0-100%"
	case badNumber(s.PriceTolerancePct) || s.PriceTolerancePct < 0 || s.PriceTolerancePct > 100:
		return "toleransi harga harus 0-100%"
	case s.EvalIntervalDays < 1 || s.EvalIntervalDays > 3650:
		return "jeda evaluasi supplier 1-3650 hari"
	case len(s.RequiredSupplierDocs) > 20:
		return "maksimal 20 dokumen wajib supplier"
	}
	for _, w := range []float64{s.WeightPrice, s.WeightQuality, s.WeightLeadTime, s.WeightTerms} {
		if badNumber(w) || w < 0 || w > 1000 {
			return "bobot evaluasi harus 0-1000"
		}
	}
	if s.WeightPrice+s.WeightQuality+s.WeightLeadTime+s.WeightTerms <= 0 {
		return "total bobot evaluasi harus lebih dari 0"
	}
	clean := make([]string, 0, len(s.RequiredSupplierDocs))
	for _, d := range s.RequiredSupplierDocs {
		d = strings.TrimSpace(d)
		if d != "" && len(d) <= 50 {
			clean = append(clean, d)
		}
	}
	s.RequiredSupplierDocs = clean
	return ""
}

func (h *Handler) loadProcSettings(ctx context.Context) (procSettings, error) {
	snap, err := h.FS.Collection(colProcSettings).Doc("main").Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return defaultProcSettings(), nil
		}
		return defaultProcSettings(), err
	}
	return procSettingsFromMap(snap.Data()), nil
}

/* ------------------------------ alur approval ------------------------------ */

var approverLabels = map[string]string{
	"manager": "Manager", "admin": "Admin", "super_admin": "Super Admin", "budget_owner": "Pemilik Anggaran",
}

func validApprover(s string) bool { _, ok := approverLabels[s]; return ok }

// defaultSteps: alur bawaan bila tidak ada aturan approval yang cocok.
func defaultSteps(docType string, amount float64) []string {
	switch docType {
	case dtPR:
		if amount >= 25_000_000 {
			return []string{"manager", "admin"}
		}
	case dtSO, dtQuotation:
		if amount >= 500_000_000 {
			return []string{"manager", "admin"}
		}
	case dtPO:
		if amount >= 100_000_000 {
			return []string{"manager", "admin", "super_admin"}
		}
		if amount >= 25_000_000 {
			return []string{"manager", "admin"}
		}
	}
	return []string{"manager"}
}

// resolveSteps menentukan urutan approver berdasarkan nominal, cost center, dan kategori.
// Aturan paling spesifik (cost center + kategori) menang; lalu batas bawah nominal tertinggi.
func (h *Handler) resolveSteps(ctx context.Context, docType string, amount float64, ccID, category string) ([]string, string, error) {
	it := h.FS.Collection(colApprovalRules).Where("docType", "==", docType).Documents(ctx)
	defer it.Stop()
	var best []string
	bestName := ""
	bestScore := -1.0
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, "", err
		}
		d := s.Data()
		if d["active"] == false {
			continue
		}
		lo, hi := toFloat(d["minAmount"]), toFloat(d["maxAmount"])
		if amount < lo || (hi > 0 && amount >= hi) {
			continue
		}
		score := lo / 1e13
		if c := strField(d, "costCenterId"); c != "" {
			if c != ccID {
				continue
			}
			score += 2
		}
		if c := strings.ToLower(strField(d, "category")); c != "" {
			if c != strings.ToLower(category) {
				continue
			}
			score++
		}
		var steps []string
		for _, sv := range strList(d["steps"]) {
			if validApprover(sv) {
				steps = append(steps, sv)
			}
		}
		if len(steps) == 0 {
			continue
		}
		if score > bestScore {
			best, bestName, bestScore = steps, strField(d, "name"), score
		}
	}
	if best != nil {
		return best, bestName, nil
	}
	return defaultSteps(docType, amount), "Bawaan sistem", nil
}

func newApproval(steps []string, ownerUID string, u *middleware.User, name, rule string) map[string]any {
	list := make([]any, 0, len(steps))
	for _, s := range steps {
		list = append(list, map[string]any{
			"approver": s, "label": approverLabels[s], "status": "pending", "ownerUid": ownerUID,
		})
	}
	return map[string]any{
		"steps": list, "current": int64(0), "rule": rule,
		"requestedBy": u.UID, "requestedByName": name, "requestedAt": time.Now(),
	}
}

// approvalOf membaca langkah approval dan indeks langkah aktif.
func approvalOf(d map[string]any) ([]map[string]any, int) {
	ap, _ := d["approval"].(map[string]any)
	return anyList(ap["steps"]), int(toInt(ap["current"]))
}

func canDecideStep(step map[string]any, u *middleware.User) bool {
	if u.IsSuperAdmin() {
		return true
	}
	switch strField(step, "approver") {
	case "budget_owner":
		if owner := strField(step, "ownerUid"); owner != "" {
			return u.UID == owner
		}
		return u.IsManager()
	case "manager":
		return u.IsManager()
	case "admin":
		return u.RoleName == models.RoleAdmin
	}
	return false
}

func (h *Handler) costCenterOwner(ctx context.Context, ccID string) string {
	if badID(ccID) {
		return ""
	}
	snap, err := h.FS.Collection(colCostCenters).Doc(ccID).Get(ctx)
	if err != nil {
		return ""
	}
	return strField(snap.Data(), "ownerUid")
}

// beginApproval menyusun update Firestore untuk memasukkan dokumen ke antrean approval.
// extraStep (mis. "admin" untuk pengecualian anggaran) ditambahkan di akhir alur bila belum ada.
func (h *Handler) beginApproval(ctx context.Context, docType string, d map[string]any, u *middleware.User, name string, amount float64, extraStep string) ([]firestore.Update, error) {
	ccID := strField(d, "costCenterId")
	steps, rule, err := h.resolveSteps(ctx, docType, amount, ccID, strField(d, "category"))
	if err != nil {
		return nil, err
	}
	if extraStep != "" && steps[len(steps)-1] != extraStep {
		steps = append(steps, extraStep)
	}
	now := time.Now()
	return []firestore.Update{
		{Path: "status", Value: "pending_approval"},
		{Path: "approval", Value: newApproval(steps, h.costCenterOwner(ctx, ccID), u, name, rule)},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "submit", strField(d, "status"), "pending_approval", ""))},
		{Path: "submittedAt", Value: now},
		{Path: "updatedAt", Value: now},
	}, nil
}

// procKind menjelaskan perilaku approval tiap jenis dokumen.
type procKind struct {
	Type, Col, NotFound, Number                    string
	ApprovedStatus, RejectedStatus, RevisionStatus string
}

var procKinds = map[string]procKind{
	dtPR:       {dtPR, colPR, "purchase requisition tidak ditemukan", "prNumber", "approved", "rejected", "revision"},
	dtPO:       {dtPO, colPO, "purchase order tidak ditemukan", "poNumber", "approved", "rejected", "revision"},
	dtRFQ:      {dtRFQ, colRFQ, "RFQ tidak ditemukan", "rfqNumber", "awarded", "evaluating", "evaluating"},
	dtGR:       {dtGR, colGR, "goods receipt tidak ditemukan", "grNumber", "posted", "rejected", "revision"},
	dtInvoice:  {dtInvoice, colPInvoices, "invoice tidak ditemukan", "invoiceNumber", "posted", "rejected", "revision"},
	dtSupplier: {dtSupplier, colSuppliers, "supplier tidak ditemukan", "code", "active", "rejected", "revision"},
	dtShipPlan: {dtShipPlan, colShipPlans, "rencana pengiriman tidak ditemukan", "planNumber", "approved", "rejected", "revision"},
	dtForecast: {dtForecast, colForecasts, "forecast tidak ditemukan", "forecastNumber", "approved", "rejected", "revision"},
	dtStockDoc: {dtStockDoc, colStockDocs, "transaksi stok tidak ditemukan", "docNumber", "posted", "rejected", "revision"},
	dtTransfer: {dtTransfer, colTransfers, "transfer tidak ditemukan", "transferNumber", "approved", "rejected", "revision"},
	dtCount:    {dtCount, colCounts, "stock opname tidak ditemukan", "countNumber", "posted", "rejected", "revision"},
	dtReplen:   {dtReplen, colReplen, "usulan replenishment tidak ditemukan", "replenNumber", "approved", "rejected", "revision"},
}

// onApproved: efek samping saat approval terakhir disetujui (dijalankan di dalam transaksi).
// Tidak boleh mengembalikan path status/approval/history/updatedAt.
func (h *Handler) onApproved(ctx context.Context, tx *firestore.Transaction, typ string, ref *firestore.DocumentRef, d map[string]any, u *middleware.User) ([]firestore.Update, error) {
	now := time.Now()
	switch typ {
	case dtGR:
		return h.postGR(ctx, tx, ref, d, u)
	case dtInvoice:
		return h.postInvoice(ctx, tx, ref, d, u)
	case dtStockDoc:
		return h.postStockDoc(ctx, tx, ref, d, u)
	case dtCount:
		return h.postCountAdjustments(ctx, tx, ref, d, u)
	case dtSupplier:
		s, err := h.loadProcSettings(ctx)
		if err != nil {
			return nil, err
		}
		return []firestore.Update{
			{Path: "activatedAt", Value: now},
			{Path: "nextEvaluationDue", Value: ymd(now.AddDate(0, 0, s.EvalIntervalDays))},
		}, nil
	case dtRFQ:
		return []firestore.Update{{Path: "awardedAt", Value: now}}, nil
	case dtPMBudget:
		// total yang disetujui menjadi dasar (baseline) anggaran proyek
		return []firestore.Update{{Path: "approvedAt", Value: now}, {Path: "approvedTotal", Value: toFloat(d["total"])}}, nil
	case dtSO, dtQuotation:
		// harga dikunci setelah disetujui
		return []firestore.Update{{Path: "approvedAt", Value: now}, {Path: "priceLocked", Value: true}}, nil
	}
	return []firestore.Update{{Path: "approvedAt", Value: now}}, nil
}

// DecideApproval: POST /api/procurement/approvals/{type}/{id}/{approve|reject|revise} {note}
func (h *Handler) DecideApproval(w http.ResponseWriter, r *http.Request) {
	kind, ok := procKinds[r.PathValue("type")]
	action := r.PathValue("action")
	if !ok || (action != "approve" && action != "reject" && action != "revise") {
		writeError(w, http.StatusNotFound, "jenis dokumen atau aksi tidak dikenal")
		return
	}
	note, ok := noteFromBody(w, r, action != "approve")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(kind.Col).Doc(r.PathValue("id"))

	err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if strField(d, "status") != "pending_approval" {
			return uerr(http.StatusConflict, "dokumen tidak sedang menunggu persetujuan")
		}
		if strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
			return uerr(http.StatusForbidden, "tidak dapat memproses dokumen yang Anda buat sendiri")
		}
		steps, cur := approvalOf(d)
		if cur < 0 || cur >= len(steps) {
			return uerr(http.StatusConflict, "alur approval tidak valid")
		}
		step := steps[cur]
		if !canDecideStep(step, u) {
			return uerr(http.StatusForbidden, "Anda bukan approver pada tahap ini ("+strField(step, "label")+")")
		}
		now := time.Now()
		step["decidedBy"], step["decidedByName"], step["decidedAt"], step["note"] = u.UID, name, now, note

		newStatus := "pending_approval"
		var extra []firestore.Update
		switch action {
		case "approve":
			step["status"] = "approved"
			if cur+1 < len(steps) {
				cur++
			} else {
				newStatus = kind.ApprovedStatus
				extra, err = h.onApproved(ctx, tx, kind.Type, ref, d, u)
				if err != nil {
					return err
				}
			}
		case "reject":
			step["status"] = "rejected"
			newStatus = kind.RejectedStatus
		default:
			step["status"] = "revision"
			newStatus = kind.RevisionStatus
		}

		oldAp, _ := d["approval"].(map[string]any)
		newAp := make(map[string]any, len(oldAp)+2)
		for k, v := range oldAp {
			newAp[k] = v
		}
		newAp["steps"] = toAnyList(steps)
		newAp["current"] = int64(cur)

		e := histEntry(u, name, action, "pending_approval", newStatus, note)
		e["step"] = strField(step, "label")
		ups := []firestore.Update{
			{Path: "status", Value: newStatus},
			{Path: "approval", Value: newAp},
			{Path: "history", Value: appendHist(d, e)},
			{Path: "updatedAt", Value: now},
		}
		return tx.Update(ref, append(ups, extra...))
	})
	if writeTxError(w, err, kind.NotFound) {
		return
	}
	h.afterStatusChange(r.Context(), kind.Type, ref)
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* --------------------- sinkronisasi PR <-> RFQ/PO --------------------- */

var rfqLiveStatuses = []string{"draft", "issued", "evaluating", "pending_approval", "awarded", "po_created"}
var poCommitStatuses = []string{"pending_approval", "approved", "issued", "confirmed", "partially_received", "received"}
var poLiveStatuses = []string{"pending_approval", "approved", "issued", "confirmed", "partially_received", "received", "closed"}

// refreshPR menghitung ulang status sumber (sourcing) PR: open | in_rfq | ordered.
func (h *Handler) refreshPR(ctx context.Context, id string) error {
	if badID(id) {
		return nil
	}
	ref := h.FS.Collection(colPR).Doc(id)
	snap, err := ref.Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil
		}
		return err
	}
	next := "open"
	it := h.FS.Collection(colRFQ).Where("prIds", "array-contains", id).Documents(ctx)
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			it.Stop()
			return err
		}
		if inStrs(rfqLiveStatuses, strField(s.Data(), "status")) {
			next = "in_rfq"
		}
	}
	it.Stop()
	it2 := h.FS.Collection(colPO).Where("prIds", "array-contains", id).Documents(ctx)
	for {
		s, err := it2.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			it2.Stop()
			return err
		}
		if inStrs(poLiveStatuses, strField(s.Data(), "status")) {
			next = "ordered"
		}
	}
	it2.Stop()
	if next == strField(snap.Data(), "sourcing") {
		return nil
	}
	_, err = ref.Update(ctx, []firestore.Update{{Path: "sourcing", Value: next}, {Path: "updatedAt", Value: time.Now()}})
	return err
}

func (h *Handler) refreshPRs(ctx context.Context, ids []string) {
	for _, id := range ids {
		if err := h.refreshPR(ctx, id); err != nil {
			log.Printf("peringatan: gagal menyegarkan status PR %s: %v", id, err)
		}
	}
}

// afterStatusChange: sinkronisasi setelah status PO/RFQ berubah (di luar transaksi).
func (h *Handler) afterStatusChange(ctx context.Context, typ string, ref *firestore.DocumentRef) {
	if typ == dtShipPlan {
		h.afterPlanDecision(ctx, ref)
		return
	}
	if typ != dtPO && typ != dtRFQ {
		return
	}
	snap, err := ref.Get(ctx)
	if err != nil {
		return
	}
	d := snap.Data()
	h.refreshPRs(ctx, strList(d["prIds"]))
	// PO yang batal/ditolak melepaskan RFQ pemenangnya agar bisa dibuatkan PO lagi.
	if typ == dtPO {
		st := strField(d, "status")
		if (st == "cancelled" || st == "rejected") && strField(d, "rfqId") != "" && !badID(strField(d, "rfqId")) {
			rr := h.FS.Collection(colRFQ).Doc(strField(d, "rfqId"))
			if rs, err := rr.Get(ctx); err == nil && strField(rs.Data(), "status") == "po_created" && strField(rs.Data(), "poId") == ref.ID {
				_, _ = rr.Update(ctx, []firestore.Update{
					{Path: "status", Value: "awarded"}, {Path: "poId", Value: ""}, {Path: "poNumber", Value: ""},
					{Path: "updatedAt", Value: time.Now()},
				})
				h.refreshPRs(ctx, strList(d["prIds"]))
			}
		}
	}
}

/* ------------------------------ kontrol anggaran ------------------------------ */

type budgetUsage struct {
	Defined     bool
	Budget      float64
	PRCommitted float64
	POCommitted float64
	Actual      float64
}

func (b budgetUsage) Used() float64      { return b.PRCommitted + b.POCommitted + b.Actual }
func (b budgetUsage) Available() float64 { return b.Budget - b.Used() }

// budgetUsage menghitung pemakaian anggaran sebuah cost center pada tahun tertentu:
//   - PR disetujui/menunggu approval (belum dibuatkan PO) = komitmen PR
//   - PO yang sudah masuk approval s.d. diterima, dikurangi yang sudah ditagih = komitmen PO
//   - Invoice yang sudah diposting = realisasi
//
// exclPR / exclPO dikecualikan (dokumen yang sedang dicek, dan PR sumber PO tersebut).
func (h *Handler) budgetUsage(ctx context.Context, ccID string, year int, exclPR map[string]bool, exclPO string) (budgetUsage, error) {
	var b budgetUsage
	bs, err := h.FS.Collection(colBudgets).Doc(fmt.Sprintf("%s_%d", ccID, year)).Get(ctx)
	switch {
	case err == nil:
		b.Defined = true
		b.Budget = toFloat(bs.Data()["amount"])
	case !isNotFound(err):
		return b, err
	}

	it := h.FS.Collection(colPR).Where("costCenterId", "==", ccID).Documents(ctx)
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			it.Stop()
			return b, err
		}
		d := s.Data()
		if int(toInt(d["budgetYear"])) != year || exclPR[s.Ref.ID] {
			continue
		}
		st := strField(d, "status")
		if (st == "pending_approval" || st == "approved") && strField(d, "sourcing") != "ordered" {
			b.PRCommitted += toFloat(d["estimatedTotal"])
		}
	}
	it.Stop()

	it2 := h.FS.Collection(colPO).Where("costCenterId", "==", ccID).Documents(ctx)
	for {
		s, err := it2.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			it2.Stop()
			return b, err
		}
		d := s.Data()
		if int(toInt(d["budgetYear"])) != year || s.Ref.ID == exclPO {
			continue
		}
		if inStrs(poCommitStatuses, strField(d, "status")) {
			if rest := toFloat(d["total"]) - toFloat(d["invoicedTotal"]); rest > 0 {
				b.POCommitted += rest
			}
		}
	}
	it2.Stop()

	it3 := h.FS.Collection(colPInvoices).Where("costCenterId", "==", ccID).Documents(ctx)
	for {
		s, err := it3.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			it3.Stop()
			return b, err
		}
		d := s.Data()
		if int(toInt(d["budgetYear"])) == year && strField(d, "status") == "posted" {
			b.Actual += toFloat(d["total"])
		}
	}
	it3.Stop()

	b.PRCommitted, b.POCommitted, b.Actual = round2(b.PRCommitted), round2(b.POCommitted), round2(b.Actual)
	return b, nil
}

func budgetInfo(b budgetUsage, year int, amount float64, mode string) map[string]any {
	avail := b.Available()
	return map[string]any{
		"year": int64(year), "defined": b.Defined, "budget": b.Budget,
		"prCommitted": b.PRCommitted, "poCommitted": b.POCommitted, "actual": b.Actual,
		"available": round2(avail), "required": amount,
		"enough": b.Defined && avail+0.005 >= amount, "mode": mode,
	}
}

// budgetGate menerapkan kebijakan anggaran. Mengembalikan (langkah approval tambahan, info untuk disimpan, error).
//   - anggaran cukup           -> lanjut
//   - tidak cukup + block      -> ditolak (409)
//   - tidak cukup + warn       -> lanjut dengan peringatan
//   - tidak cukup + exception  -> wajib alasan pengecualian; ditambah approver "admin"
func (h *Handler) budgetGate(ctx context.Context, s procSettings, ccID string, year int, amount float64, exclPR map[string]bool, exclPO, exception string) (string, map[string]any, error) {
	b, err := h.budgetUsage(ctx, ccID, year, exclPR, exclPO)
	if err != nil {
		return "", nil, err
	}
	info := budgetInfo(b, year, amount, s.BudgetMode)
	info["checkedAt"] = time.Now()
	if info["enough"] == true {
		return "", info, nil
	}
	var msg string
	if !b.Defined {
		msg = fmt.Sprintf("anggaran tahun %d untuk cost center ini belum ditetapkan", year)
	} else {
		msg = fmt.Sprintf("anggaran tidak cukup: tersedia %s, dibutuhkan %s", fmtRp(b.Available()), fmtRp(amount))
	}
	switch s.BudgetMode {
	case "warn":
		info["warning"] = msg
		return "", info, nil
	case "exception":
		exception = strings.TrimSpace(exception)
		if exception == "" {
			return "", nil, uerr(http.StatusConflict, msg+" — isi alasan pengecualian anggaran untuk melanjutkan")
		}
		if len(exception) > 500 {
			return "", nil, uerr(http.StatusBadRequest, "alasan pengecualian maksimal 500 karakter")
		}
		info["warning"] = msg
		info["exceptionReason"] = exception
		return "admin", info, nil
	}
	return "", nil, uerr(http.StatusConflict, msg+" — pengajuan diblokir oleh kebijakan anggaran")
}

// loadCostCenter: (nil, pesan, nil) bila tidak ada / nonaktif.
func (h *Handler) loadCostCenter(ctx context.Context, id string) (map[string]any, string, error) {
	if badID(id) {
		return nil, "cost center wajib dipilih", nil
	}
	snap, err := h.FS.Collection(colCostCenters).Doc(id).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "cost center tidak ditemukan", nil
		}
		return nil, "", err
	}
	if snap.Data()["active"] == false {
		return nil, "cost center sudah nonaktif", nil
	}
	return snap.Data(), "", nil
}
