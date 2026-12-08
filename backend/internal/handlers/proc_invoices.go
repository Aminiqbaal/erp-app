package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

// Purchase Invoice (2.6).
// status: draft (terdaftar + hasil matching) -> (pending_approval) -> posted (utang usaha tercatat)
//         rejected | revision | cancelled. paymentStatus (setelah posted): unpaid | partial | paid.
// Matching 3 arah: Invoice vs PO (harga) vs Goods Receipt (qty diterima) + pajak + deteksi duplikasi.

type invLineIn struct {
	POLine int     `json:"poLine"`
	Qty    float64 `json:"qty"`
	Price  float64 `json:"price"`
}

type invInput struct {
	POID                  string      `json:"poId"`
	SupplierInvoiceNumber string      `json:"supplierInvoiceNumber"`
	InvoiceDate           string      `json:"invoiceDate"`
	DueDate               string      `json:"dueDate"`
	TaxInvoiceNumber      string      `json:"taxInvoiceNumber"`
	TaxAmount             *float64    `json:"taxAmount"`
	Notes                 string      `json:"notes"`
	Items                 []invLineIn `json:"items"`
}

func normInvNo(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

func supplierKeyOf(po map[string]any) string {
	if id := strField(po, "supplierId"); id != "" {
		return id
	}
	return "name:" + strings.ToLower(strField(po, "supplierName"))
}

type invBuilt struct {
	po       map[string]any
	lines    []map[string]any
	subtotal float64
	tax      float64
	total    float64
	dueDate  string
}

// buildInvoice memvalidasi input dan menghitung baris + total.
func (h *Handler) buildInvoice(ctx context.Context, in *invInput) (*invBuilt, string, error) {
	t := strings.TrimSpace
	in.POID, in.SupplierInvoiceNumber, in.InvoiceDate, in.DueDate = t(in.POID), t(in.SupplierInvoiceNumber), t(in.InvoiceDate), t(in.DueDate)
	in.TaxInvoiceNumber, in.Notes = t(in.TaxInvoiceNumber), t(in.Notes)
	switch {
	case badID(in.POID):
		return nil, "PO wajib dipilih", nil
	case in.SupplierInvoiceNumber == "" || len(in.SupplierInvoiceNumber) > 100:
		return nil, "nomor invoice supplier wajib diisi (maks 100 karakter)", nil
	case len(in.TaxInvoiceNumber) > 100 || len(in.Notes) > 1000:
		return nil, "nomor faktur pajak maks 100 dan catatan maks 1000 karakter", nil
	case in.TaxAmount != nil && !validMoney(*in.TaxAmount):
		return nil, "nominal pajak tidak valid", nil
	case len(in.Items) == 0 || len(in.Items) > 200:
		return nil, "isi 1-200 baris tagihan", nil
	}
	id, ok := parseDay(in.InvoiceDate)
	if !ok {
		return nil, "tanggal invoice tidak valid (YYYY-MM-DD)", nil
	}
	if id.After(todayWIB()) {
		return nil, "tanggal invoice tidak boleh di masa depan", nil
	}
	snap, err := h.FS.Collection(colPO).Doc(in.POID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "PO tidak ditemukan", nil
		}
		return nil, "", err
	}
	po := snap.Data()
	if st := strField(po, "status"); !inStrs([]string{"", "issued", "confirmed", "partially_received", "received", "closed"}, st) {
		return nil, "PO berstatus \"" + st + "\" belum dapat ditagih", nil
	}
	due := in.DueDate
	if due == "" {
		due = ymd(id.AddDate(0, 0, int(toInt(po["paymentTermDays"]))))
	}
	if dd, ok := parseDay(due); !ok || dd.Before(id) {
		return nil, "jatuh tempo tidak valid atau sebelum tanggal invoice", nil
	}
	poItems := anyList(po["items"])
	seen := map[int]bool{}
	lines := make([]map[string]any, 0, len(in.Items))
	subtotal := 0.0
	for _, li := range in.Items {
		if li.POLine < 0 || li.POLine >= len(poItems) || seen[li.POLine] {
			return nil, fmt.Sprintf("baris PO #%d tidak valid atau terduplikasi", li.POLine+1), nil
		}
		seen[li.POLine] = true
		pi := poItems[li.POLine]
		name := strField(pi, "name")
		if badNumber(li.Qty) || li.Qty <= 0 || li.Qty > 1_000_000 || !validMoney(li.Price) {
			return nil, name + ": qty harus lebih dari 0 dan harga valid", nil
		}
		sub := round2(li.Qty * li.Price)
		subtotal += sub
		lines = append(lines, map[string]any{
			"poLine": int64(li.POLine), "name": name, "uom": strField(pi, "uom"), "productId": strField(pi, "productId"),
			"qty": li.Qty, "price": li.Price, "subtotal": sub,
		})
	}
	subtotal = round2(subtotal)
	tax := round2(subtotal * toFloat(po["taxPercent"]) / 100)
	if in.TaxAmount != nil {
		tax = round2(*in.TaxAmount)
	}
	return &invBuilt{po: po, lines: lines, subtotal: subtotal, tax: tax, total: round2(subtotal + tax), dueDate: due}, "", nil
}

// matchInvoice membandingkan invoice dengan PO dan penerimaan barang serta memeriksa duplikasi.
func (h *Handler) matchInvoice(ctx context.Context, s procSettings, b *invBuilt, invNumber, invDate, selfID string) (map[string]any, error) {
	poItems := anyList(b.po["items"])
	issues := []any{}
	lines := make([]any, 0, len(b.lines))
	for _, l := range b.lines {
		pi := poItems[int(toInt(l["poLine"]))]
		poQty, rcv, inv0 := toFloat(pi["qty"]), toFloat(pi["receivedQty"]), toFloat(pi["invoicedQty"])
		poPrice, qty, price := toFloat(pi["price"]), toFloat(l["qty"]), toFloat(l["price"])
		limit := poQty
		if s.MatchingMode == "3way" {
			limit = rcv
		}
		avail := limit - inv0
		name := strField(l, "name")
		qtyOK := qty <= avail+1e-9
		if !qtyOK {
			if s.MatchingMode == "3way" {
				issues = append(issues, fmt.Sprintf("%s: qty ditagih %v melebihi qty diterima yang belum ditagih (%v)", name, qty, avail))
			} else {
				issues = append(issues, fmt.Sprintf("%s: qty ditagih %v melebihi sisa PO yang belum ditagih (%v)", name, qty, avail))
			}
		}
		varPct := 0.0
		priceOK := true
		if poPrice > 0 {
			varPct = round2((price - poPrice) / poPrice * 100)
			priceOK = math.Abs(varPct) <= s.PriceTolerancePct
		} else {
			priceOK = price == 0
		}
		if !priceOK {
			issues = append(issues, fmt.Sprintf("%s: harga %s berbeda dari PO %s (%v%%)", name, fmtRp(price), fmtRp(poPrice), varPct))
		}
		lines = append(lines, map[string]any{
			"poLine": l["poLine"], "name": name, "poQty": poQty, "receivedQty": rcv, "invoicedBefore": inv0,
			"availableQty": avail, "invoiceQty": qty, "poPrice": poPrice, "invoicePrice": price,
			"priceVariancePct": varPct, "qtyOk": qtyOK, "priceOk": priceOK,
		})
	}
	expTax := round2(b.subtotal * toFloat(b.po["taxPercent"]) / 100)
	taxVar := round2(b.tax - expTax)
	if math.Abs(taxVar) > s.TaxTolerance {
		issues = append(issues, fmt.Sprintf("pajak %s berbeda dari perhitungan PO %s (selisih %s)", fmtRp(b.tax), fmtRp(expTax), fmtRp(taxVar)))
	}

	hard := ""
	key := supplierKeyOf(b.po)
	it := h.FS.Collection(colPInvoices).Where("supplierKey", "==", key).Documents(ctx)
	defer it.Stop()
	for {
		sn, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		if sn.Ref.ID == selfID {
			continue
		}
		d := sn.Data()
		if st := strField(d, "status"); st == "cancelled" || st == "rejected" {
			continue
		}
		if normInvNo(strField(d, "supplierInvoiceNumber")) == normInvNo(invNumber) {
			hard = strField(d, "invoiceNumber")
		} else if math.Abs(toFloat(d["total"])-b.total) < 0.01 && strField(d, "invoiceDate") == invDate {
			issues = append(issues, "kemungkinan duplikat: nominal dan tanggal sama dengan invoice "+strField(d, "invoiceNumber"))
		}
	}
	status := "matched"
	if len(issues) > 0 {
		status = "mismatch"
	}
	return map[string]any{
		"mode": s.MatchingMode, "status": status, "lines": lines, "issues": issues,
		"taxExpected": expTax, "taxVariance": taxVar, "duplicateOf": hard, "checkedAt": time.Now(),
	}, nil
}

func (h *Handler) invoiceFields(in *invInput, b *invBuilt, match map[string]any) map[string]any {
	lines := toAnyList(b.lines)
	return map[string]any{
		"poId": in.POID, "poNumber": strField(b.po, "poNumber"), "supplierKey": supplierKeyOf(b.po),
		"supplierId": strField(b.po, "supplierId"), "supplierName": strField(b.po, "supplierName"),
		"costCenterId": strField(b.po, "costCenterId"), "costCenterName": strField(b.po, "costCenterName"),
		"budgetYear": int64(toInt(b.po["budgetYear"])), "supplierInvoiceNumber": in.SupplierInvoiceNumber,
		"invoiceDate": in.InvoiceDate, "dueDate": b.dueDate, "taxInvoiceNumber": in.TaxInvoiceNumber, "notes": in.Notes,
		"items": lines, "subtotal": b.subtotal, "taxAmount": b.tax, "total": b.total,
		"matching": match, "matchStatus": match["status"],
	}
}

// ListInvoices: GET /api/purchase-invoices
func (h *Handler) ListInvoices(w http.ResponseWriter, r *http.Request) { h.listCol(w, r, colPInvoices, nil) }

// GetInvoice: GET /api/purchase-invoices/{id}
func (h *Handler) GetInvoice(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPInvoices, "invoice tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// PreviewInvoiceMatch: POST /api/purchase-invoices/preview — hasil matching tanpa menyimpan.
func (h *Handler) PreviewInvoiceMatch(w http.ResponseWriter, r *http.Request) {
	var in invInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	b, msg, err := h.buildInvoice(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	m, err := h.matchInvoice(r.Context(), s, b, in.SupplierInvoiceNumber, in.InvoiceDate, "")
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"matching": m, "subtotal": b.subtotal, "taxAmount": b.tax, "total": b.total, "dueDate": b.dueDate})
}

// CreateInvoice: POST /api/purchase-invoices — registrasi invoice (draft) + matching otomatis.
func (h *Handler) CreateInvoice(w http.ResponseWriter, r *http.Request) {
	var in invInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	b, msg, err := h.buildInvoice(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	m, err := h.matchInvoice(r.Context(), s, b, in.SupplierInvoiceNumber, in.InvoiceDate, "")
	if err != nil {
		serverError(w, err)
		return
	}
	if dup := strField(m, "duplicateOf"); dup != "" {
		writeError(w, http.StatusConflict, "invoice supplier dengan nomor yang sama sudah terdaftar ("+dup+")")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	d := h.invoiceFields(&in, b, m)
	d["status"] = "draft"
	d["paymentStatus"] = ""
	d["history"] = []any{histEntry(u, name, "register", "", "draft", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	period := todayWIB().Format("200601")
	ref, _, err := h.createNumbered(r.Context(), colPInvoices, "pinv_"+period, "PINV", period, "invoiceNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateInvoice: PUT /api/purchase-invoices/{id} — draft/revision; matching dihitung ulang.
func (h *Handler) UpdateInvoice(w http.ResponseWriter, r *http.Request) {
	var in invInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPInvoices, "invoice tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "invoice berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	b, msg, err := h.buildInvoice(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	m, err := h.matchInvoice(r.Context(), s, b, in.SupplierInvoiceNumber, in.InvoiceDate, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if dup := strField(m, "duplicateOf"); dup != "" {
		writeError(w, http.StatusConflict, "invoice supplier dengan nomor yang sama sudah terdaftar ("+dup+")")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	f := h.invoiceFields(&in, b, m)
	ups := make([]firestore.Update, 0, len(f)+2)
	for k, v := range f {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups,
		firestore.Update{Path: "history", Value: appendHist(d, histEntry(u, name, "update", st, st, ""))},
		firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "invoice tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteInvoice: DELETE /api/purchase-invoices/{id}
func (h *Handler) DeleteInvoice(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPInvoices, "invoice tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected", "cancelled"}, st) {
		writeError(w, http.StatusConflict, "invoice berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CancelInvoice: POST /api/purchase-invoices/{id}/cancel {note}
func (h *Handler) CancelInvoice(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPInvoices, "invoice tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "pending_approval"}, st) {
		writeError(w, http.StatusConflict, "invoice berstatus \""+st+"\" tidak dapat dibatalkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "invoice tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitInvoice: POST /api/purchase-invoices/{id}/submit {note}
// Matching dihitung ulang. Sesuai & di bawah ambang => langsung diposting (utang usaha tercatat).
// Tidak sesuai => wajib catatan dan masuk approval dengan tambahan approver Admin (pengecualian).
func (h *Handler) SubmitInvoice(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, false)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPInvoices, "invoice tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "invoice berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	in := invInput{POID: strField(d, "poId"), SupplierInvoiceNumber: strField(d, "supplierInvoiceNumber"),
		InvoiceDate: strField(d, "invoiceDate"), DueDate: strField(d, "dueDate"),
		TaxInvoiceNumber: strField(d, "taxInvoiceNumber"), Notes: strField(d, "notes")}
	tax := toFloat(d["taxAmount"])
	in.TaxAmount = &tax
	for _, l := range anyList(d["items"]) {
		in.Items = append(in.Items, invLineIn{POLine: int(toInt(l["poLine"])), Qty: toFloat(l["qty"]), Price: toFloat(l["price"])})
	}
	b, msg, err := h.buildInvoice(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	m, err := h.matchInvoice(r.Context(), s, b, in.SupplierInvoiceNumber, in.InvoiceDate, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if dup := strField(m, "duplicateOf"); dup != "" {
		writeError(w, http.StatusConflict, "invoice supplier dengan nomor yang sama sudah terdaftar ("+dup+")")
		return
	}
	mismatch := strField(m, "status") == "mismatch"
	if mismatch && note == "" {
		writeError(w, http.StatusBadRequest, "invoice tidak sesuai PO/penerimaan; isi catatan alasan pengecualian untuk melanjutkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	base := []firestore.Update{{Path: "matching", Value: m}, {Path: "matchStatus", Value: m["status"]}, {Path: "mismatchNote", Value: note}}
	if mismatch || b.total >= s.InvoiceApprovalThreshold {
		extra := ""
		if mismatch {
			extra = "admin"
		}
		ups, err := h.beginApproval(r.Context(), dtInvoice, d, u, name, b.total, extra)
		if err != nil {
			serverError(w, err)
			return
		}
		if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision"}, append(ups, base...)); writeTxError(w, err, "invoice tidak ditemukan") {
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
			return uerr(http.StatusConflict, "status invoice sudah berubah; muat ulang")
		}
		extra, err := h.postInvoice(ctx, tx, ref, cur, u)
		if err != nil {
			return err
		}
		now := time.Now()
		ups := append(base,
			firestore.Update{Path: "status", Value: "posted"}, firestore.Update{Path: "submittedAt", Value: now},
			firestore.Update{Path: "history", Value: appendHist(cur, histEntry(u, name, "post", st, "posted", "diposting otomatis (sesuai, di bawah ambang approval)"))},
			firestore.Update{Path: "updatedAt", Value: now})
		return tx.Update(ref, append(ups, extra...))
	})
	if writeTxError(w, err, "invoice tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// postInvoice memposting invoice: menambah qty/nilai tertagih pada PO dan mencatat utang usaha.
func (h *Handler) postInvoice(ctx context.Context, tx *firestore.Transaction, ref *firestore.DocumentRef, inv map[string]any, u *middleware.User) ([]firestore.Update, error) {
	name, _ := h.userIdentity(ctx, u)
	poRef := h.FS.Collection(colPO).Doc(strField(inv, "poId"))
	psnap, err := tx.Get(poRef)
	if err != nil {
		if isNotFound(err) {
			return nil, uerr(http.StatusConflict, "PO terkait tidak ditemukan")
		}
		return nil, err
	}
	po := psnap.Data()
	poSt := strField(po, "status")
	poItems := anyList(po["items"])
	for _, l := range anyList(inv["items"]) {
		line := int(toInt(l["poLine"]))
		if line < 0 || line >= len(poItems) {
			return nil, uerr(http.StatusConflict, "baris PO pada invoice tidak lagi valid")
		}
		poItems[line]["invoicedQty"] = toFloat(poItems[line]["invoicedQty"]) + toFloat(l["qty"])
	}
	total := toFloat(inv["total"])
	newSt := poSt
	if poSt == "received" {
		done := true
		for _, pi := range poItems {
			if toFloat(pi["invoicedQty"]) < toFloat(pi["qty"]) {
				done = false
			}
		}
		if done {
			newSt = "closed"
		}
	}
	now := time.Now()
	poUps := []firestore.Update{
		{Path: "items", Value: toAnyList(poItems)}, {Path: "invoicedTotal", Value: round2(toFloat(po["invoicedTotal"]) + total)},
		{Path: "updatedAt", Value: now},
	}
	if newSt != poSt {
		poUps = append(poUps, firestore.Update{Path: "status", Value: newSt},
			firestore.Update{Path: "history", Value: appendHist(po, histEntry(u, name, "invoiced", poSt, newSt, strField(inv, "invoiceNumber")))})
	}
	if err := tx.Update(poRef, poUps); err != nil {
		return nil, err
	}
	journal := []any{map[string]any{"account": "Persediaan / Biaya Pembelian", "debit": toFloat(inv["subtotal"]), "credit": float64(0)}}
	if tax := toFloat(inv["taxAmount"]); tax != 0 {
		journal = append(journal, map[string]any{"account": "PPN Masukan", "debit": tax, "credit": float64(0)})
	}
	journal = append(journal, map[string]any{"account": "Utang Usaha", "debit": float64(0), "credit": total})
	apRef := h.FS.Collection(colAPLedger).NewDoc()
	if err := tx.Create(apRef, map[string]any{
		"invoiceId": ref.ID, "invoiceNumber": strField(inv, "invoiceNumber"),
		"supplierInvoiceNumber": strField(inv, "supplierInvoiceNumber"), "supplierId": strField(inv, "supplierId"),
		"supplierName": strField(inv, "supplierName"), "poNumber": strField(inv, "poNumber"),
		"invoiceDate": strField(inv, "invoiceDate"), "dueDate": strField(inv, "dueDate"),
		"amount": total, "outstanding": total, "status": "open", "journal": journal, "postedAt": now,
	}); err != nil {
		return nil, err
	}
	return []firestore.Update{
		{Path: "postedAt", Value: now}, {Path: "postedByName", Value: name}, {Path: "apEntryId", Value: apRef.ID},
		{Path: "outstanding", Value: total}, {Path: "paymentStatus", Value: "unpaid"}, {Path: "journal", Value: journal},
		{Path: "payments", Value: []any{}},
	}, nil
}

// PayInvoice: POST /api/purchase-invoices/{id}/payments {amount, paymentDate, method, reference, note}
func (h *Handler) PayInvoice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Amount      float64 `json:"amount"`
		PaymentDate string  `json:"paymentDate"`
		Method      string  `json:"method"`
		Reference   string  `json:"reference"`
		Note        string  `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Reference, in.Note = strings.TrimSpace(in.Reference), strings.TrimSpace(in.Note)
	if in.Method == "" {
		in.Method = "transfer"
	}
	pd, ok := parseDay(in.PaymentDate)
	switch {
	case !ok:
		writeError(w, http.StatusBadRequest, "tanggal pembayaran tidak valid (YYYY-MM-DD)")
		return
	case pd.After(todayWIB()):
		writeError(w, http.StatusBadRequest, "tanggal pembayaran tidak boleh di masa depan")
		return
	case !validMoney(in.Amount) || in.Amount <= 0:
		writeError(w, http.StatusBadRequest, "nominal pembayaran harus lebih dari 0")
		return
	case in.Method != "transfer" && in.Method != "cash" && in.Method != "giro":
		writeError(w, http.StatusBadRequest, "metode harus transfer, cash, atau giro")
		return
	case len(in.Reference) > 100 || len(in.Note) > 500:
		writeError(w, http.StatusBadRequest, "referensi maks 100 dan catatan maks 500 karakter")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colPInvoices).Doc(r.PathValue("id"))
	err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if strField(d, "status") != "posted" {
			return uerr(http.StatusConflict, "hanya invoice yang sudah diposting yang dapat dibayar")
		}
		out := toFloat(d["outstanding"])
		if in.Amount > out+0.005 {
			return uerr(http.StatusBadRequest, "nominal melebihi sisa utang ("+fmtRp(out)+")")
		}
		var apRef *firestore.DocumentRef
		if id := strField(d, "apEntryId"); id != "" {
			apRef = h.FS.Collection(colAPLedger).Doc(id)
			if _, err := tx.Get(apRef); err != nil {
				return err
			}
		}
		rest := round2(out - in.Amount)
		ps := "partial"
		if rest <= 0.005 {
			rest, ps = 0, "paid"
		}
		now := time.Now()
		pays := anyList(d["payments"])
		pays = append(pays, map[string]any{
			"amount": in.Amount, "date": in.PaymentDate, "method": in.Method, "reference": in.Reference,
			"note": in.Note, "paidBy": name, "recordedAt": now,
		})
		if apRef != nil {
			st := "open"
			if ps == "paid" {
				st = "paid"
			}
			if err := tx.Update(apRef, []firestore.Update{{Path: "outstanding", Value: rest}, {Path: "status", Value: st}}); err != nil {
				return err
			}
		}
		return tx.Update(ref, []firestore.Update{
			{Path: "payments", Value: toAnyList(pays)}, {Path: "outstanding", Value: rest}, {Path: "paymentStatus", Value: ps},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "payment", "posted", "posted", fmtRp(in.Amount)))},
			{Path: "updatedAt", Value: now},
		})
	})
	if writeTxError(w, err, "invoice tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
