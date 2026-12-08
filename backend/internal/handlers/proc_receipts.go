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

// Goods Receipt (2.5).
// status: draft -> (pending_approval) -> posted ; rejected | revision.
// Saat posted: qty diterima (accepted) menambah receivedQty PO dan stok produk; selisih/kerusakan dicatat sebagai exception.

type grItemIn struct {
	POLine          int      `json:"poLine"`
	DeliveryNoteQty *float64 `json:"deliveryNoteQty"` // qty pada surat jalan; default = qty diterima
	ReceivedQty     float64  `json:"receivedQty"`     // qty fisik diterima
	AcceptedQty     *float64 `json:"acceptedQty"`     // qty lolos pemeriksaan; default = diterima (kondisi good) atau 0
	Condition       string   `json:"condition"`       // good | damaged | wrong_item | expired
	Note            string   `json:"note"`
}

type grInput struct {
	POID               string     `json:"poId"`
	ReceiptDate        string     `json:"receiptDate"`
	DeliveryNoteNumber string     `json:"deliveryNoteNumber"`
	Warehouse          string     `json:"warehouse"`
	Notes              string     `json:"notes"`
	Items              []grItemIn `json:"items"`
}

var grConditions = []string{"good", "damaged", "wrong_item", "expired"}

func isWholeQty(v float64) bool {
	return !badNumber(v) && v >= 0 && v == math.Trunc(v) && v <= 1_000_000
}

// buildGR memvalidasi input terhadap PO dan menghasilkan baris penerimaan, exception, dan nilai penerimaan.
func (h *Handler) buildGR(ctx context.Context, in *grInput, s procSettings) (po map[string]any, items, exceptions []map[string]any, value float64, msg string, err error) {
	t := strings.TrimSpace
	in.POID, in.ReceiptDate, in.DeliveryNoteNumber = t(in.POID), t(in.ReceiptDate), t(in.DeliveryNoteNumber)
	in.Warehouse, in.Notes = t(in.Warehouse), t(in.Notes)
	if badID(in.POID) {
		return nil, nil, nil, 0, "PO wajib dipilih", nil
	}
	if in.DeliveryNoteNumber == "" || len(in.DeliveryNoteNumber) > 100 || len(in.Warehouse) > 100 || len(in.Notes) > 1000 {
		return nil, nil, nil, 0, "nomor surat jalan wajib diisi (maks 100); gudang maks 100, catatan maks 1000 karakter", nil
	}
	rd, ok := parseDay(in.ReceiptDate)
	if !ok {
		return nil, nil, nil, 0, "tanggal penerimaan tidak valid (YYYY-MM-DD)", nil
	}
	if rd.After(todayWIB()) {
		return nil, nil, nil, 0, "tanggal penerimaan tidak boleh di masa depan", nil
	}
	snap, err := h.FS.Collection(colPO).Doc(in.POID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, nil, nil, 0, "PO tidak ditemukan", nil
		}
		return nil, nil, nil, 0, "", err
	}
	po = snap.Data()
	st := strField(po, "status")
	if !inStrs([]string{"", "issued", "confirmed", "partially_received"}, st) {
		return nil, nil, nil, 0, "PO berstatus \"" + st + "\" tidak dapat menerima barang", nil
	}
	if s.POConfirmationRequired && st == "issued" {
		return nil, nil, nil, 0, "PO belum dikonfirmasi supplier (kebijakan mewajibkan konfirmasi)", nil
	}
	if od := strField(po, "orderDate"); od != "" && in.ReceiptDate < od {
		return nil, nil, nil, 0, "tanggal penerimaan tidak boleh sebelum tanggal PO", nil
	}
	poItems := anyList(po["items"])
	seen := map[int]bool{}
	for _, gi := range in.Items {
		n := gi.POLine + 1
		if gi.POLine < 0 || gi.POLine >= len(poItems) || seen[gi.POLine] {
			return nil, nil, nil, 0, fmt.Sprintf("baris PO #%d tidak valid atau terduplikasi", n), nil
		}
		seen[gi.POLine] = true
		pi := poItems[gi.POLine]
		name := strField(pi, "name")
		remaining := toFloat(pi["qty"]) - toFloat(pi["receivedQty"])
		cond := gi.Condition
		if cond == "" {
			cond = "good"
		}
		if !inStrs(grConditions, cond) {
			return nil, nil, nil, 0, name + ": kondisi barang tidak valid", nil
		}
		if !isWholeQty(gi.ReceivedQty) {
			return nil, nil, nil, 0, name + ": qty diterima harus bilangan bulat 0 atau lebih", nil
		}
		dn := gi.ReceivedQty
		if gi.DeliveryNoteQty != nil {
			dn = *gi.DeliveryNoteQty
		}
		if !isWholeQty(dn) {
			return nil, nil, nil, 0, name + ": qty surat jalan harus bilangan bulat 0 atau lebih", nil
		}
		acc := 0.0
		if cond == "good" {
			acc = gi.ReceivedQty
		}
		if gi.AcceptedQty != nil {
			acc = *gi.AcceptedQty
		}
		if !isWholeQty(acc) || acc > gi.ReceivedQty {
			return nil, nil, nil, 0, name + ": qty lolos pemeriksaan harus bilangan bulat dan tidak melebihi qty diterima", nil
		}
		if len(gi.Note) > 300 {
			return nil, nil, nil, 0, name + ": catatan maksimal 300 karakter", nil
		}
		if gi.ReceivedQty == 0 && dn == 0 {
			continue
		}
		maxQty := math.Floor(remaining * (1 + s.GRTolerancePct/100))
		if acc > maxQty {
			return nil, nil, nil, 0, fmt.Sprintf("%s: qty lolos %v melebihi sisa PO (%v, toleransi %v%%)", name, acc, remaining, s.GRTolerancePct), nil
		}
		rej := gi.ReceivedQty - acc
		if dn > gi.ReceivedQty {
			exceptions = append(exceptions, map[string]any{"type": "shortage", "itemName": name, "qty": dn - gi.ReceivedQty, "note": "kurang dari surat jalan"})
		}
		if gi.ReceivedQty > remaining {
			exceptions = append(exceptions, map[string]any{"type": "over_receipt", "itemName": name, "qty": gi.ReceivedQty - remaining, "note": "melebihi sisa PO"})
		}
		if rej > 0 || cond != "good" {
			typ := cond
			if typ == "good" {
				typ = "rejected"
			}
			exceptions = append(exceptions, map[string]any{"type": typ, "itemName": name, "qty": rej, "note": gi.Note})
		}
		price := toFloat(pi["price"])
		value += acc * price
		items = append(items, map[string]any{
			"poLine": int64(gi.POLine), "productId": strField(pi, "productId"), "name": name, "sku": strField(pi, "sku"),
			"itemType": strField(pi, "itemType"), "uom": strField(pi, "uom"), "price": price,
			"orderedQty": int64(toFloat(pi["qty"])), "receivedBefore": int64(toFloat(pi["receivedQty"])),
			"remainingBefore": int64(remaining), "deliveryNoteQty": int64(dn), "receivedQty": int64(gi.ReceivedQty),
			"acceptedQty": int64(acc), "rejectedQty": int64(rej), "condition": cond, "note": strings.TrimSpace(gi.Note),
		})
	}
	if len(items) == 0 {
		return nil, nil, nil, 0, "isi minimal 1 item yang diterima atau tercatat pada surat jalan", nil
	}
	return po, items, exceptions, round2(value), "", nil
}

func (h *Handler) grFields(in *grInput, po map[string]any, items, exceptions []map[string]any, value float64) map[string]any {
	return map[string]any{
		"poId": in.POID, "poNumber": strField(po, "poNumber"), "supplierId": strField(po, "supplierId"),
		"supplierName": strField(po, "supplierName"), "expectedDate": strField(po, "expectedDate"),
		"costCenterId": strField(po, "costCenterId"), "costCenterName": strField(po, "costCenterName"),
		"receiptDate": in.ReceiptDate, "deliveryNoteNumber": in.DeliveryNoteNumber, "warehouse": in.Warehouse,
		"notes": in.Notes, "items": items, "exceptions": exceptions, "hasExceptions": len(exceptions) > 0,
		"receivedValue": value,
	}
}

// ListGRs: GET /api/goods-receipts
func (h *Handler) ListGRs(w http.ResponseWriter, r *http.Request) { h.listCol(w, r, colGR, nil) }

// GetGR: GET /api/goods-receipts/{id}
func (h *Handler) GetGR(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colGR, "goods receipt tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateGR: POST /api/goods-receipts — draft; nomor GR-YYYYMM-0001.
func (h *Handler) CreateGR(w http.ResponseWriter, r *http.Request) {
	var in grInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	po, items, exc, value, msg, err := h.buildGR(r.Context(), &in, s)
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
	d := h.grFields(&in, po, items, exc, value)
	d["status"] = "draft"
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	period := todayWIB().Format("200601")
	ref, _, err := h.createNumbered(r.Context(), colGR, "gr_"+period, "GR", period, "grNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateGR: PUT /api/goods-receipts/{id} — draft/revision.
func (h *Handler) UpdateGR(w http.ResponseWriter, r *http.Request) {
	var in grInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colGR, "goods receipt tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "GR berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	if in.POID != strField(d, "poId") {
		writeError(w, http.StatusBadRequest, "PO pada GR tidak dapat diganti; buat GR baru")
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	po, items, exc, value, msg, err := h.buildGR(r.Context(), &in, s)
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
	f := h.grFields(&in, po, items, exc, value)
	ups := make([]firestore.Update, 0, len(f)+2)
	for k, v := range f {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups,
		firestore.Update{Path: "history", Value: appendHist(d, histEntry(u, name, "update", st, st, ""))},
		firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "goods receipt tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteGR: DELETE /api/goods-receipts/{id}
func (h *Handler) DeleteGR(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colGR, "goods receipt tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "revision" && st != "rejected" {
		writeError(w, http.StatusConflict, "GR berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SubmitGR: POST /api/goods-receipts/{id}/submit
// Bila kebijakan mewajibkan (selalu / ada exception) GR masuk approval; selain itu langsung diposting.
func (h *Handler) SubmitGR(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colGR, "goods receipt tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "GR berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	need := s.GRApproval == "always" || (s.GRApproval == "exceptions" && d["hasExceptions"] == true)
	if need {
		ups, err := h.beginApproval(r.Context(), dtGR, d, u, name, toFloat(d["receivedValue"]), "")
		if err != nil {
			serverError(w, err)
			return
		}
		if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision"}, ups); writeTxError(w, err, "goods receipt tidak ditemukan") {
			return
		}
		h.writeDoc(w, r, ref, http.StatusOK)
		return
	}
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		cur := snap.Data()
		if cs := strField(cur, "status"); cs != "draft" && cs != "revision" {
			return uerr(http.StatusConflict, "status GR sudah berubah; muat ulang")
		}
		extra, err := h.postGR(ctx, tx, ref, cur, u)
		if err != nil {
			return err
		}
		now := time.Now()
		ups := []firestore.Update{
			{Path: "status", Value: "posted"}, {Path: "submittedAt", Value: now},
			{Path: "history", Value: appendHist(cur, histEntry(u, name, "post", st, "posted", "diposting otomatis (tanpa approval)"))},
			{Path: "updatedAt", Value: now},
		}
		return tx.Update(ref, append(ups, extra...))
	})
	if writeTxError(w, err, "goods receipt tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// postGR menerapkan penerimaan ke PO dan stok (di dalam transaksi). Mengembalikan update untuk dokumen GR
// (tanpa status/approval/history/updatedAt, karena diatur pemanggil).
func (h *Handler) postGR(ctx context.Context, tx *firestore.Transaction, grRef *firestore.DocumentRef, gr map[string]any, u *middleware.User) ([]firestore.Update, error) {
	s, err := h.loadProcSettings(ctx)
	if err != nil {
		return nil, err
	}
	name, _ := h.userIdentity(ctx, u)
	poRef := h.FS.Collection(colPO).Doc(strField(gr, "poId"))
	psnap, err := tx.Get(poRef)
	if err != nil {
		if isNotFound(err) {
			return nil, uerr(http.StatusConflict, "PO terkait tidak ditemukan")
		}
		return nil, err
	}
	po := psnap.Data()
	poSt := strField(po, "status")
	if !inStrs([]string{"", "issued", "confirmed", "partially_received"}, poSt) {
		return nil, uerr(http.StatusConflict, "PO berstatus \""+poSt+"\" tidak dapat menerima barang")
	}
	poItems := anyList(po["items"])
	grItems := anyList(gr["items"])

	var prodRefs []*firestore.DocumentRef
	var prodQty []int64
	var prodName []string
	var prodCost []float64
	for _, gi := range grItems {
		line := int(toInt(gi["poLine"]))
		if line < 0 || line >= len(poItems) {
			return nil, uerr(http.StatusConflict, "baris PO pada GR tidak lagi valid")
		}
		pi := poItems[line]
		acc := toInt(gi["acceptedQty"])
		remaining := toFloat(pi["qty"]) - toFloat(pi["receivedQty"])
		if float64(acc) > math.Floor(remaining*(1+s.GRTolerancePct/100)) {
			return nil, uerr(http.StatusConflict, fmt.Sprintf("%s: qty lolos melebihi sisa PO saat ini (%v); PO sudah menerima penerimaan lain", strField(pi, "name"), remaining))
		}
		pid := strField(pi, "productId")
		if acc > 0 && pid != "" && strField(pi, "itemType") != "service" && !badID(pid) {
			prodRefs = append(prodRefs, h.FS.Collection("products").Doc(pid))
			prodQty = append(prodQty, acc)
			prodName = append(prodName, strField(pi, "name"))
			prodCost = append(prodCost, toFloat(pi["price"]))
		}
	}
	var psnaps []*firestore.DocumentSnapshot
	if len(prodRefs) > 0 {
		if psnaps, err = tx.GetAll(prodRefs); err != nil {
			return nil, err
		}
	}

	// ---- semua pembacaan selesai; mulai menulis ----
	now := time.Now()
	for _, gi := range grItems {
		pi := poItems[int(toInt(gi["poLine"]))]
		pi["receivedQty"] = toInt(pi["receivedQty"]) + toInt(gi["acceptedQty"])
	}
	allDone := true
	for _, pi := range poItems {
		if toFloat(pi["receivedQty"]) < toFloat(pi["qty"]) {
			allDone = false
		}
	}
	newSt := "partially_received"
	if allDone {
		newSt = "received"
	}
	poUps := []firestore.Update{
		{Path: "items", Value: toAnyList(poItems)}, {Path: "fulfillment", Value: poFulfillment(poItems)},
		{Path: "status", Value: newSt}, {Path: "lastReceiptDate", Value: strField(gr, "receiptDate")},
		{Path: "history", Value: appendHist(po, histEntry(u, name, "receipt", poSt, newSt, strField(gr, "grNumber")))},
		{Path: "updatedAt", Value: now},
	}
	if err := tx.Update(poRef, poUps); err != nil {
		return nil, err
	}
	stockUpdated := 0
	for i, ps := range psnaps {
		if !ps.Exists() {
			continue
		}
		if err := tx.Update(prodRefs[i], []firestore.Update{
			{Path: "stock", Value: firestore.Increment(prodQty[i])}, {Path: "updatedAt", Value: now},
		}); err != nil {
			return nil, err
		}
		if err := tx.Create(h.FS.Collection(colStockMoves).NewDoc(), map[string]any{
			"productId": prodRefs[i].ID, "productName": prodName[i], "type": "purchase_receipt", "qty": prodQty[i],
			"direction": "in", "signedQty": prodQty[i], "unitCost": prodCost[i], "value": float64(prodQty[i]) * prodCost[i], "affectsTotal": true,
			"warehouseId": "", "binId": "", "lotNo": "", "date": strField(gr, "receiptDate"), "reason": "penerimaan barang", "partner": strField(gr, "supplierName"),
			"refType": "goods_receipt", "refId": grRef.ID, "refNumber": strField(gr, "grNumber"),
			"poNumber": strField(gr, "poNumber"), "createdAt": now, "createdBy": u.UID,
		}); err != nil {
			return nil, err
		}
		stockUpdated++
	}
	return []firestore.Update{
		{Path: "postedAt", Value: now}, {Path: "postedByName", Value: name}, {Path: "stockUpdated", Value: int64(stockUpdated)},
	}, nil
}
