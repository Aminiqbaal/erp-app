package handlers

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Purchase Order (2.4).
// status: draft -> pending_approval -> approved -> issued -> (confirmed) -> partially_received -> received -> closed
//         rejected | revision | cancelled. PO lama (tanpa field status) diperlakukan sebagai "legacy":
//         tetap bisa diedit selama belum ada penerimaan dan dapat diterima barangnya.

func payTermsLabel(days int) string {
	if days <= 0 {
		return "Tunai (COD)"
	}
	return fmt.Sprintf("Net %d hari", days)
}

func poFulfillment(items []map[string]any) map[string]any {
	ordered, received := 0.0, 0.0
	for _, it := range items {
		q, rc := toFloat(it["qty"]), toFloat(it["receivedQty"])
		if rc > q {
			rc = q
		}
		ordered += q
		received += rc
	}
	pct := 0.0
	if ordered > 0 {
		pct = round2(received / ordered * 100)
	}
	return map[string]any{"orderedQty": ordered, "receivedQty": received, "remainingQty": ordered - received, "percent": pct}
}

// poItemMap mengubah item PR/RFQ menjadi baris PO.
func poItemMap(it map[string]any, price float64) map[string]any {
	qty := toInt(it["qty"])
	return map[string]any{
		"productId": strField(it, "productId"), "name": strField(it, "name"), "sku": strField(it, "sku"),
		"productType": strField(it, "productType"), "itemType": strField(it, "itemType"), "uom": strField(it, "uom"),
		"specification": strField(it, "specification"), "qty": qty, "price": price,
		"subtotal": round2(float64(qty) * price), "receivedQty": int64(0), "invoicedQty": int64(0),
	}
}

// loadActiveSupplier: (nil, pesan, nil) bila supplier tidak ada atau belum berstatus active.
func (h *Handler) loadActiveSupplier(ctx context.Context, id string) (map[string]any, string, error) {
	if badID(id) {
		return nil, "supplier wajib dipilih", nil
	}
	snap, err := h.FS.Collection(colSuppliers).Doc(id).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "supplier tidak ditemukan", nil
		}
		return nil, "", err
	}
	d := snap.Data()
	if st := strField(d, "status"); st != "active" {
		return nil, "supplier \"" + strField(d, "name") + "\" belum aktif (status: " + st + ") sehingga tidak dapat dipakai untuk transaksi", nil
	}
	return d, "", nil
}

func supplierAddress(s map[string]any) string {
	parts := []string{}
	for _, k := range []string{"address", "city", "province"} {
		if v := strField(s, k); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, ", ")
}

type poDraft struct {
	SupplierID      string
	Supplier        map[string]any
	OrderDate       string // kosong => hari ini
	ExpectedDate    string
	DeliveryAddress string
	PaymentTerms    string
	PaymentTermDays int
	TaxPercent      float64
	Notes           string
	CostCenterID    string
	CostCenterCode  string
	CostCenterName  string
	Category        string
	PRIDs           []string
	PRNumbers       []string
	RFQID           string
	RFQNumber       string
	Items           []map[string]any
}

// createDraftPO menyimpan PO baru berstatus draft (dipakai PO manual, dari PR, dan dari RFQ).
func (h *Handler) createDraftPO(ctx context.Context, u *middleware.User, name string, p poDraft) (*firestore.DocumentRef, string, error) {
	orderDay := todayWIB()
	if d, ok := parseDay(p.OrderDate); ok {
		orderDay = d
	}
	period := orderDay.Format("200601")
	subtotal := 0.0
	for _, it := range p.Items {
		subtotal += toFloat(it["subtotal"])
	}
	subtotal = round2(subtotal)
	tax := round2(subtotal * p.TaxPercent / 100)
	days := p.PaymentTermDays
	if days == 0 && p.PaymentTerms == "" {
		days = int(toInt(p.Supplier["paymentTermDays"]))
	}
	terms := p.PaymentTerms
	if terms == "" {
		terms = payTermsLabel(days)
	}
	addr := p.DeliveryAddress
	prIDs := make([]any, 0, len(p.PRIDs))
	for _, id := range p.PRIDs {
		prIDs = append(prIDs, id)
	}
	prNums := make([]any, 0, len(p.PRNumbers))
	for _, n := range p.PRNumbers {
		prNums = append(prNums, n)
	}
	now := time.Now()
	data := map[string]any{
		"supplierId": p.SupplierID, "supplierName": strField(p.Supplier, "name"),
		"supplierAddress": supplierAddress(p.Supplier), "supplierPhone": strField(p.Supplier, "phone"),
		"supplierCode": strField(p.Supplier, "code"),
		"orderDate":    ymd(orderDay), "expectedDate": p.ExpectedDate, "deliveryAddress": addr,
		"paymentTerms": terms, "paymentTermDays": int64(days), "currency": "IDR", "notes": p.Notes,
		"items": p.Items, "subtotal": subtotal, "taxPercent": p.TaxPercent, "taxAmount": tax, "total": round2(subtotal + tax),
		"invoicedTotal": float64(0), "fulfillment": poFulfillment(p.Items),
		"costCenterId": p.CostCenterID, "costCenterCode": p.CostCenterCode, "costCenterName": p.CostCenterName,
		"category": p.Category, "budgetYear": int64(orderDay.Year()),
		"prIds": prIDs, "prNumbers": prNums, "rfqId": p.RFQID, "rfqNumber": p.RFQNumber,
		"status": "draft", "history": []any{histEntry(u, name, "create", "", "draft", "")},
		"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name, "createdByEmail": u.Email,
	}
	return h.createNumbered(ctx, colPO, "po_"+period, "PO", period, "poNumber", data)
}

type poItemIn struct {
	ProductID     string   `json:"productId"`
	Name          string   `json:"name"`
	ItemType      string   `json:"itemType"`
	UOM           string   `json:"uom"`
	Specification string   `json:"specification"`
	Qty           float64  `json:"qty"`
	Price         *float64 `json:"price"`
}

type poInput struct {
	SupplierID      string     `json:"supplierId"`
	OrderDate       string     `json:"orderDate"`
	ExpectedDate    string     `json:"expectedDate"`
	DeliveryAddress string     `json:"deliveryAddress"`
	PaymentTerms    string     `json:"paymentTerms"`
	PaymentTermDays *int       `json:"paymentTermDays"`
	TaxPercent      float64    `json:"taxPercent"`
	Notes           string     `json:"notes"`
	CostCenterID    string     `json:"costCenterId"`
	Category        string     `json:"category"`
	Items           []poItemIn `json:"items"`
	// field lama (PO tanpa master supplier)
	SupplierName    string `json:"supplierName"`
	SupplierAddress string `json:"supplierAddress"`
	SupplierPhone   string `json:"supplierPhone"`
}

func (in *poInput) prItems() []prItemInput {
	out := make([]prItemInput, len(in.Items))
	for i, it := range in.Items {
		out[i] = prItemInput{ProductID: it.ProductID, Name: it.Name, ItemType: it.ItemType, UOM: it.UOM,
			Qty: it.Qty, EstimatedPrice: it.Price, Specification: it.Specification}
	}
	return out
}

func (in *poInput) validate(legacy bool) (string, time.Time) {
	t := strings.TrimSpace
	in.SupplierID, in.OrderDate, in.ExpectedDate = t(in.SupplierID), t(in.OrderDate), t(in.ExpectedDate)
	in.DeliveryAddress, in.PaymentTerms, in.Notes = t(in.DeliveryAddress), t(in.PaymentTerms), t(in.Notes)
	in.CostCenterID, in.Category = t(in.CostCenterID), t(in.Category)
	in.SupplierName, in.SupplierAddress, in.SupplierPhone = t(in.SupplierName), t(in.SupplierAddress), t(in.SupplierPhone)
	od, ok := parseDay(in.OrderDate)
	if !ok {
		return "tanggal PO tidak valid (YYYY-MM-DD)", od
	}
	if in.ExpectedDate != "" {
		ed, ok := parseDay(in.ExpectedDate)
		if !ok || ed.Before(od) {
			return "tanggal pengiriman diharapkan tidak valid atau sebelum tanggal PO", od
		}
	}
	switch {
	case len(in.DeliveryAddress) > 500 || len(in.PaymentTerms) > 100 || len(in.Notes) > 1000 || len(in.Category) > 100:
		return "alamat kirim maks 500, termin maks 100, catatan maks 1000 karakter", od
	case badNumber(in.TaxPercent) || in.TaxPercent < 0 || in.TaxPercent > 100:
		return "pajak harus antara 0 dan 100%", od
	case in.PaymentTermDays != nil && (*in.PaymentTermDays < 0 || *in.PaymentTermDays > 365):
		return "termin pembayaran 0-365 hari", od
	case legacy && in.SupplierID == "" && (in.SupplierName == "" || len(in.SupplierName) > 200):
		return "nama supplier wajib diisi", od
	case !legacy && in.SupplierID == "":
		return "supplier wajib dipilih dari master supplier", od
	case !legacy && in.CostCenterID == "":
		return "cost center wajib dipilih", od
	}
	return validatePRItems(in.prItems()), od
}

// poItemsFrom membangun baris PO dari input (snapshot produk + harga).
func (h *Handler) poItemsFrom(ctx context.Context, in *poInput) ([]map[string]any, string, error) {
	items, _, msg, err := h.buildPRItems(ctx, in.prItems())
	if err != nil || msg != "" {
		return nil, msg, err
	}
	out := make([]map[string]any, len(items))
	for i, it := range items {
		out[i] = poItemMap(it, toFloat(it["estimatedPrice"]))
	}
	return out, "", nil
}

func hasReceipts(d map[string]any) bool {
	for _, it := range anyList(d["items"]) {
		if toFloat(it["receivedQty"]) > 0 {
			return true
		}
	}
	return false
}

// ListPurchaseOrders: GET /api/purchase-orders
func (h *Handler) ListPurchaseOrders(w http.ResponseWriter, r *http.Request) {
	h.listCol(w, r, colPO, nil)
}

// GetPurchaseOrder: GET /api/purchase-orders/{id}
func (h *Handler) GetPurchaseOrder(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPO, "purchase order tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreatePurchaseOrder: POST /api/purchase-orders — draft; nomor PO-YYYYMM-0001.
func (h *Handler) CreatePurchaseOrder(w http.ResponseWriter, r *http.Request) {
	var in poInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg, _ := in.validate(false); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	sup, msg, err := h.loadActiveSupplier(r.Context(), in.SupplierID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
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
	items, msg, err := h.poItemsFrom(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	days := 0
	if in.PaymentTermDays != nil {
		days = *in.PaymentTermDays
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref, _, err := h.createDraftPO(r.Context(), u, name, poDraft{
		SupplierID: in.SupplierID, Supplier: sup, OrderDate: in.OrderDate, ExpectedDate: in.ExpectedDate,
		DeliveryAddress: in.DeliveryAddress, PaymentTerms: in.PaymentTerms, PaymentTermDays: days,
		TaxPercent: in.TaxPercent, Notes: in.Notes, CostCenterID: in.CostCenterID,
		CostCenterCode: strField(cc, "code"), CostCenterName: strField(cc, "name"), Category: in.Category, Items: items,
	})
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdatePurchaseOrder: PUT /api/purchase-orders/{id} — draft/revision, atau PO lama tanpa penerimaan.
func (h *Handler) UpdatePurchaseOrder(w http.ResponseWriter, r *http.Request) {
	var in poInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPO, "purchase order tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	legacy := st == ""
	if !legacy && st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "PO berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	if hasReceipts(d) {
		writeError(w, http.StatusConflict, "PO sudah memiliki penerimaan barang dan tidak dapat diubah")
		return
	}
	if msg, _ := in.validate(legacy); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	items, msg, err := h.poItemsFrom(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	days := int(toInt(d["paymentTermDays"]))
	if in.PaymentTermDays != nil {
		days = *in.PaymentTermDays
	}
	terms := in.PaymentTerms
	if terms == "" {
		terms = payTermsLabel(days)
	}
	subtotal := 0.0
	for _, it := range items {
		subtotal += toFloat(it["subtotal"])
	}
	subtotal = round2(subtotal)
	tax := round2(subtotal * in.TaxPercent / 100)
	od, _ := parseDay(in.OrderDate)
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "orderDate", Value: in.OrderDate}, {Path: "expectedDate", Value: in.ExpectedDate},
		{Path: "deliveryAddress", Value: in.DeliveryAddress}, {Path: "paymentTerms", Value: terms},
		{Path: "paymentTermDays", Value: int64(days)}, {Path: "notes", Value: in.Notes},
		{Path: "items", Value: items}, {Path: "subtotal", Value: subtotal}, {Path: "taxPercent", Value: in.TaxPercent},
		{Path: "taxAmount", Value: tax}, {Path: "total", Value: round2(subtotal + tax)},
		{Path: "fulfillment", Value: poFulfillment(items)}, {Path: "category", Value: in.Category},
		{Path: "budgetYear", Value: int64(od.Year())}, {Path: "updatedAt", Value: time.Now()},
	}
	if in.SupplierID != "" {
		sup, msg, err := h.loadActiveSupplier(r.Context(), in.SupplierID)
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		ups = append(ups,
			firestore.Update{Path: "supplierId", Value: in.SupplierID}, firestore.Update{Path: "supplierName", Value: strField(sup, "name")},
			firestore.Update{Path: "supplierAddress", Value: supplierAddress(sup)}, firestore.Update{Path: "supplierPhone", Value: strField(sup, "phone")},
			firestore.Update{Path: "supplierCode", Value: strField(sup, "code")})
	} else {
		ups = append(ups,
			firestore.Update{Path: "supplierName", Value: in.SupplierName}, firestore.Update{Path: "supplierAddress", Value: in.SupplierAddress},
			firestore.Update{Path: "supplierPhone", Value: in.SupplierPhone})
	}
	if in.CostCenterID != "" {
		cc, msg, err := h.loadCostCenter(r.Context(), in.CostCenterID)
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		ups = append(ups,
			firestore.Update{Path: "costCenterId", Value: in.CostCenterID}, firestore.Update{Path: "costCenterCode", Value: strField(cc, "code")},
			firestore.Update{Path: "costCenterName", Value: strField(cc, "name")})
	}
	if !legacy {
		ups = append(ups, firestore.Update{Path: "history", Value: appendHist(d, histEntry(u, name, "update", st, st, ""))})
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "purchase order tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeletePurchaseOrder: DELETE /api/purchase-orders/{id}
func (h *Handler) DeletePurchaseOrder(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPO, "purchase order tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "" && st != "draft" && st != "revision" && st != "rejected" && st != "cancelled" {
		writeError(w, http.StatusConflict, "PO berstatus \""+st+"\" tidak dapat dihapus; batalkan terlebih dahulu")
		return
	}
	if hasReceipts(d) {
		writeError(w, http.StatusConflict, "PO sudah memiliki penerimaan barang")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	h.afterStatusChange(r.Context(), dtPO, ref)
	w.WriteHeader(http.StatusNoContent)
}

// SubmitPurchaseOrder: POST /api/purchase-orders/{id}/submit {exceptionReason?}
// Validasi supplier, harga, dan anggaran; tentukan approver berdasarkan nominal/kategori/cost center.
func (h *Handler) SubmitPurchaseOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExceptionReason string `json:"exceptionReason"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPO, "purchase order tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "PO berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	if _, msg, err := h.loadActiveSupplier(r.Context(), strField(d, "supplierId")); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if _, msg, err := h.loadCostCenter(r.Context(), strField(d, "costCenterId")); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	for i, it := range anyList(d["items"]) {
		if toFloat(it["price"]) <= 0 {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("item #%d: harga harus diisi sebelum PO diajukan", i+1))
			return
		}
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	amount := toFloat(d["total"])
	exclPR := map[string]bool{}
	for _, id := range strList(d["prIds"]) {
		exclPR[id] = true
	}
	extra, info, err := h.budgetGate(r.Context(), s, strField(d, "costCenterId"), int(toInt(d["budgetYear"])), amount, exclPR, ref.ID, req.ExceptionReason)
	if writeTxError(w, err, "") {
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups, err := h.beginApproval(r.Context(), dtPO, d, u, name, amount, extra)
	if err != nil {
		serverError(w, err)
		return
	}
	ups = append(ups, firestore.Update{Path: "budgetCheck", Value: info})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision"}, ups); writeTxError(w, err, "purchase order tidak ditemukan") {
		return
	}
	h.afterStatusChange(r.Context(), dtPO, ref)
	h.writeDoc(w, r, ref, http.StatusOK)
}

// IssuePurchaseOrder: POST /api/purchase-orders/{id}/issue — PO disetujui diterbitkan kepada supplier.
func (h *Handler) IssuePurchaseOrder(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPO, "purchase order tidak ditemukan")
	if !ok {
		return
	}
	if _, msg, err := h.loadActiveSupplier(r.Context(), strField(d, "supplierId")); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "issued"}, {Path: "issuedAt", Value: now}, {Path: "issuedByName", Value: name},
		{Path: "supplierConfirmation", Value: map[string]any{"status": "pending"}},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "issue", "approved", "issued", ""))},
		{Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"approved"}, ups); writeTxError(w, err, "purchase order tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ConfirmPurchaseOrder: POST /api/purchase-orders/{id}/confirm {result: confirmed|rejected, reference, note}
func (h *Handler) ConfirmPurchaseOrder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Result    string `json:"result"`
		Reference string `json:"reference"`
		Note      string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Reference, in.Note = strings.TrimSpace(in.Reference), strings.TrimSpace(in.Note)
	if (in.Result != "confirmed" && in.Result != "rejected") || len(in.Reference) > 100 || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "hasil harus confirmed/rejected; referensi maks 100 dan catatan maks 500 karakter")
		return
	}
	if in.Result == "rejected" && in.Note == "" {
		writeError(w, http.StatusBadRequest, "alasan penolakan supplier wajib diisi")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPO, "purchase order tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	newStatus := "confirmed"
	if in.Result == "rejected" {
		newStatus = "revision" // dinegosiasi ulang dan perlu approval ulang
	}
	ups := []firestore.Update{
		{Path: "status", Value: newStatus},
		{Path: "supplierConfirmation", Value: map[string]any{
			"status": in.Result, "reference": in.Reference, "note": in.Note, "at": now, "recordedBy": name,
		}},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "supplier_"+in.Result, "issued", newStatus, in.Note))},
		{Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"issued"}, ups); writeTxError(w, err, "purchase order tidak ditemukan") {
		return
	}
	h.afterStatusChange(r.Context(), dtPO, ref)
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelPurchaseOrder: POST /api/purchase-orders/{id}/cancel {note}
func (h *Handler) CancelPurchaseOrder(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPO, "purchase order tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	st := strField(d, "status")
	allowed := []string{"draft", "revision", "pending_approval", "approved", "issued", "confirmed"}
	switch {
	case !inStrs(allowed, st):
		writeError(w, http.StatusConflict, "PO berstatus \""+st+"\" tidak dapat dibatalkan")
		return
	case hasReceipts(d):
		writeError(w, http.StatusConflict, "PO sudah ada penerimaan barang; gunakan Tutup PO")
		return
	case strField(d, "createdBy") != u.UID && !u.IsAdmin():
		writeError(w, http.StatusForbidden, "hanya pembuat PO atau admin yang dapat membatalkan")
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"}, {Path: "cancelNote", Value: note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "purchase order tidak ditemukan") {
		return
	}
	h.afterStatusChange(r.Context(), dtPO, ref)
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ClosePurchaseOrder: POST /api/purchase-orders/{id}/close {note} — menutup PO (termasuk sisa yang tidak jadi dikirim).
func (h *Handler) ClosePurchaseOrder(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPO, "purchase order tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"issued", "confirmed", "partially_received", "received"}, st) {
		writeError(w, http.StatusConflict, "PO berstatus \""+st+"\" tidak dapat ditutup")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "closed"}, {Path: "closeNote", Value: note}, {Path: "closedAt", Value: time.Now()},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "close", st, "closed", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "purchase order tidak ditemukan") {
		return
	}
	h.afterStatusChange(r.Context(), dtPO, ref)
	h.writeDoc(w, r, ref, http.StatusOK)
}
