package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Purchase Requisition (2.1).
// status: draft -> pending_approval -> approved | rejected | revision (kembali ke pemohon) ; cancelled
// sourcing (tindak lanjut procurement): open -> in_rfq -> ordered  (dihitung ulang otomatis)

type prItemInput struct {
	ProductID      string   `json:"productId"`
	Name           string   `json:"name"`
	ItemType       string   `json:"itemType"` // goods | service
	UOM            string   `json:"uom"`
	Qty            float64  `json:"qty"`
	EstimatedPrice *float64 `json:"estimatedPrice"`
	Specification  string   `json:"specification"`
}

type prInput struct {
	CostCenterID string        `json:"costCenterId"`
	Department   string        `json:"department"`
	RequiredDate string        `json:"requiredDate"`
	Priority     string        `json:"priority"` // normal | urgent
	Category     string        `json:"category"`
	Purpose      string        `json:"purpose"` // alasan bisnis
	Notes        string        `json:"notes"`
	Items        []prItemInput `json:"items"`
}

func (in *prInput) validate(isNew bool) string {
	t := strings.TrimSpace
	in.CostCenterID, in.Department, in.Category = t(in.CostCenterID), t(in.Department), t(in.Category)
	in.Purpose, in.Notes, in.RequiredDate = t(in.Purpose), t(in.Notes), t(in.RequiredDate)
	if in.Priority == "" {
		in.Priority = "normal"
	}
	switch {
	case in.CostCenterID == "":
		return "cost center wajib dipilih"
	case in.Priority != "normal" && in.Priority != "urgent":
		return "prioritas harus normal atau urgent"
	case len(in.Purpose) < 5 || len(in.Purpose) > 1000:
		return "alasan bisnis wajib diisi (5-1000 karakter)"
	case len(in.Notes) > 1000 || len(in.Department) > 100 || len(in.Category) > 100:
		return "catatan maks 1000; departemen dan kategori maks 100 karakter"
	}
	rd, ok := parseDay(in.RequiredDate)
	if !ok {
		return "tanggal kebutuhan tidak valid (YYYY-MM-DD)"
	}
	if isNew && rd.Before(todayWIB()) {
		return "tanggal kebutuhan tidak boleh di masa lalu"
	}
	return validatePRItems(in.Items)
}

func validatePRItems(items []prItemInput) string {
	if len(items) == 0 {
		return "minimal 1 item barang/jasa harus diisi"
	}
	if len(items) > 200 {
		return "maksimal 200 item per PR"
	}
	seen := map[string]bool{}
	for i := range items {
		it := &items[i]
		n := i + 1
		it.ProductID, it.Name, it.UOM, it.Specification = strings.TrimSpace(it.ProductID), strings.TrimSpace(it.Name), strings.TrimSpace(it.UOM), strings.TrimSpace(it.Specification)
		if it.ItemType == "" {
			it.ItemType = "goods"
		}
		switch {
		case it.ItemType != "goods" && it.ItemType != "service":
			return fmt.Sprintf("item #%d: jenis harus goods atau service", n)
		case strings.Contains(it.ProductID, "/"):
			return fmt.Sprintf("item #%d: produk tidak valid", n)
		case it.ProductID != "" && seen[it.ProductID]:
			return fmt.Sprintf("item #%d: produk yang sama dipilih lebih dari sekali", n)
		case it.ProductID == "" && (it.Name == "" || len(it.Name) > 200):
			return fmt.Sprintf("item #%d: nama barang/jasa wajib diisi (maks 200 karakter)", n)
		case len(it.UOM) > 20 || len(it.Specification) > 500:
			return fmt.Sprintf("item #%d: satuan maks 20, spesifikasi maks 500 karakter", n)
		case it.Qty == 0:
			return fmt.Sprintf("item #%d: qty tidak boleh 0", n)
		case badNumber(it.Qty) || it.Qty < 0 || it.Qty != math.Trunc(it.Qty) || it.Qty > 1_000_000:
			return fmt.Sprintf("item #%d: qty harus bilangan bulat lebih dari 0", n)
		case it.EstimatedPrice != nil && !validMoney(*it.EstimatedPrice):
			return fmt.Sprintf("item #%d: estimasi harga tidak valid", n)
		}
		if it.ProductID != "" {
			seen[it.ProductID] = true
		}
	}
	return ""
}

// buildPRItems memvalidasi produk terhadap master, mengambil snapshot, dan memeriksa ketersediaan stok.
// Mengembalikan (items, estimasiTotal, pesanValidasi, error).
func (h *Handler) buildPRItems(ctx context.Context, in []prItemInput) ([]map[string]any, float64, string, error) {
	var refs []*firestore.DocumentRef
	for _, it := range in {
		if it.ProductID != "" {
			refs = append(refs, h.FS.Collection("products").Doc(it.ProductID))
		}
	}
	prod := map[string]map[string]any{}
	if len(refs) > 0 {
		snaps, err := h.FS.GetAll(ctx, refs)
		if err != nil {
			return nil, 0, "", err
		}
		for i, s := range snaps {
			if s.Exists() {
				prod[refs[i].ID] = s.Data()
			}
		}
	}
	items := make([]map[string]any, 0, len(in))
	total := 0.0
	for i, it := range in {
		m := map[string]any{
			"productId": it.ProductID, "name": it.Name, "sku": "", "productType": "", "itemType": it.ItemType,
			"uom": it.UOM, "specification": it.Specification,
		}
		price := 0.0
		if it.ProductID != "" {
			p, ok := prod[it.ProductID]
			if !ok {
				return nil, 0, fmt.Sprintf("item #%d: produk tidak ditemukan (mungkin sudah dihapus)", i+1), nil
			}
			m["name"], m["sku"], m["productType"] = strField(p, "name"), strField(p, "sku"), strField(p, "productType")
			m["itemType"] = "goods"
			price = toFloat(p["price"])
			stock := toFloat(p["stock"])
			m["stockAtRequest"] = stock
			m["stockCoversRequest"] = stock >= it.Qty
		}
		if it.EstimatedPrice != nil {
			price = *it.EstimatedPrice
		}
		line := round2(it.Qty * price)
		m["qty"], m["estimatedPrice"], m["subtotal"] = int64(it.Qty), price, line
		total += line
		items = append(items, m)
	}
	return items, round2(total), "", nil
}

// canSeeAllProc: admin/manager atau pengguna dengan menu procurement lintas-departemen.
func (h *Handler) canSeeAllPR(ctx context.Context, u *middleware.User) bool {
	return u.IsAdmin() || u.IsManager() || h.hasAnyMenu(ctx, u, "proc-rfq", "purchase-orders", "proc-approvals")
}

// ListPRs: GET /api/purchase-requisitions — pemohon biasa hanya melihat PR miliknya.
func (h *Handler) ListPRs(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	all := h.canSeeAllPR(r.Context(), u)
	h.listCol(w, r, colPR, func(m map[string]any) bool {
		return all || strField(m, "createdBy") == u.UID
	})
}

// GetPR: GET /api/purchase-requisitions/{id}
func (h *Handler) GetPR(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPR, "purchase requisition tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	if strField(d, "createdBy") != u.UID && !h.canSeeAllPR(r.Context(), u) {
		writeError(w, http.StatusForbidden, "Anda hanya dapat melihat PR milik sendiri")
		return
	}
	d["id"] = ref.ID
	delete(d, "password")
	writeJSON(w, http.StatusOK, d)
}

func ownerOrAdmin(d map[string]any, u *middleware.User) bool {
	return strField(d, "createdBy") == u.UID || u.IsAdmin()
}

// CreatePR: POST /api/purchase-requisitions — tersimpan sebagai draft; nomor PR-YYYYMM-0001.
func (h *Handler) CreatePR(w http.ResponseWriter, r *http.Request) {
	var in prInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	cc, msg, err := h.loadCostCenter(r.Context(), in.CostCenterID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	items, total, msg, err := h.buildPRItems(r.Context(), in.Items)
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
	today := todayWIB()
	now := time.Now()
	period := today.Format("200601")
	data := map[string]any{
		"costCenterId": in.CostCenterID, "costCenterCode": strField(cc, "code"), "costCenterName": strField(cc, "name"),
		"department": in.Department, "requiredDate": in.RequiredDate, "priority": in.Priority, "category": in.Category,
		"purpose": in.Purpose, "notes": in.Notes, "items": items, "estimatedTotal": total,
		"status": "draft", "sourcing": "open", "requestDate": ymd(today), "budgetYear": int64(today.Year()),
		"history":   []any{histEntry(u, name, "create", "", "draft", "")},
		"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name, "createdByEmail": u.Email,
	}
	ref, _, err := h.createNumbered(r.Context(), colPR, "pr_"+period, "PR", period, "prNumber", data)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdatePR: PUT /api/purchase-requisitions/{id} — hanya draft/revision oleh pemohon (atau admin).
func (h *Handler) UpdatePR(w http.ResponseWriter, r *http.Request) {
	var in prInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(false); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPR, "purchase requisition tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	st := strField(d, "status")
	switch {
	case !ownerOrAdmin(d, u):
		writeError(w, http.StatusForbidden, "hanya pemohon yang dapat mengubah PR")
		return
	case st != "draft" && st != "revision":
		writeError(w, http.StatusConflict, "PR berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	cc, msg, err := h.loadCostCenter(r.Context(), in.CostCenterID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	items, total, msg, err := h.buildPRItems(r.Context(), in.Items)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "costCenterId", Value: in.CostCenterID}, {Path: "costCenterCode", Value: strField(cc, "code")},
		{Path: "costCenterName", Value: strField(cc, "name")}, {Path: "department", Value: in.Department},
		{Path: "requiredDate", Value: in.RequiredDate}, {Path: "priority", Value: in.Priority},
		{Path: "category", Value: in.Category}, {Path: "purpose", Value: in.Purpose}, {Path: "notes", Value: in.Notes},
		{Path: "items", Value: items}, {Path: "estimatedTotal", Value: total},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "update", st, st, ""))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision"}, ups); writeTxError(w, err, "purchase requisition tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitPR: POST /api/purchase-requisitions/{id}/submit {exceptionReason?}
// Sistem memvalidasi cost center dan anggaran, menentukan approver, lalu memasukkan PR ke antrean approval.
func (h *Handler) SubmitPR(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExceptionReason string `json:"exceptionReason"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPR, "purchase requisition tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	st := strField(d, "status")
	switch {
	case !ownerOrAdmin(d, u):
		writeError(w, http.StatusForbidden, "hanya pemohon yang dapat mengajukan PR")
		return
	case st != "draft" && st != "revision":
		writeError(w, http.StatusConflict, "PR berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	if _, msg, err := h.loadCostCenter(r.Context(), strField(d, "costCenterId")); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	amount := toFloat(d["estimatedTotal"])
	extra, info, err := h.budgetGate(r.Context(), s, strField(d, "costCenterId"), int(toInt(d["budgetYear"])), amount,
		map[string]bool{ref.ID: true}, "", req.ExceptionReason)
	if writeTxError(w, err, "") {
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	ups, err := h.beginApproval(r.Context(), dtPR, d, u, name, amount, extra)
	if err != nil {
		serverError(w, err)
		return
	}
	ups = append(ups, firestore.Update{Path: "budgetCheck", Value: info})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision"}, ups); writeTxError(w, err, "purchase requisition tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelPR: POST /api/purchase-requisitions/{id}/cancel {note}
func (h *Handler) CancelPR(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPR, "purchase requisition tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	st := strField(d, "status")
	switch {
	case !ownerOrAdmin(d, u):
		writeError(w, http.StatusForbidden, "hanya pemohon yang dapat membatalkan PR")
		return
	case st != "draft" && st != "revision" && st != "pending_approval" && st != "approved":
		writeError(w, http.StatusConflict, "PR berstatus \""+st+"\" tidak dapat dibatalkan")
		return
	case st == "approved" && strField(d, "sourcing") != "open":
		writeError(w, http.StatusConflict, "PR sudah diproses procurement (RFQ/PO); batalkan RFQ/PO terkait terlebih dahulu")
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "purchase requisition tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeletePR: DELETE /api/purchase-requisitions/{id} — hanya draft.
func (h *Handler) DeletePR(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPR, "purchase requisition tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	if !ownerOrAdmin(d, u) || strField(d, "status") != "draft" {
		writeError(w, http.StatusConflict, "hanya PR draft milik sendiri yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CreatePOFromPR: POST /api/purchase-requisitions/{id}/create-po {supplierId}
// Procurement membuat PO draft langsung dari PR yang disetujui (tanpa RFQ, sesuai kebijakan).
func (h *Handler) CreatePOFromPR(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SupplierID string `json:"supplierId"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPR, "purchase requisition tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "approved" {
		writeError(w, http.StatusConflict, "hanya PR yang sudah disetujui yang dapat dibuatkan PO")
		return
	}
	if strField(d, "sourcing") == "ordered" {
		writeError(w, http.StatusConflict, "PR ini sudah dibuatkan PO yang berjalan")
		return
	}
	sup, msg, err := h.loadActiveSupplier(r.Context(), req.SupplierID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	items := make([]map[string]any, 0)
	for _, it := range anyList(d["items"]) {
		items = append(items, poItemMap(it, toFloat(it["estimatedPrice"])))
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	poRef, number, err := h.createDraftPO(r.Context(), u, name, poDraft{
		SupplierID: req.SupplierID, Supplier: sup,
		CostCenterID: strField(d, "costCenterId"), CostCenterCode: strField(d, "costCenterCode"), CostCenterName: strField(d, "costCenterName"),
		Category: strField(d, "category"), PRIDs: []string{ref.ID}, PRNumbers: []string{strField(d, "prNumber")},
		Items: items, ExpectedDate: strField(d, "requiredDate"),
		Notes: "Dibuat dari " + strField(d, "prNumber"),
	})
	if err != nil {
		serverError(w, err)
		return
	}
	_ = number
	h.refreshPRs(r.Context(), []string{ref.ID})
	h.writeDoc(w, r, poRef, http.StatusCreated)
}
