package handlers

import (
	"context"
	"net/http"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 4.2 Quotation. draft -> (pending_approval) -> approved -> sent -> accepted -> converted (SO)
// Cabang: declined (ditolak pelanggan), rejected (ditolak approver), expired (lewat masa berlaku; dihitung saat tampil), cancelled.

// sdTransition: perpindahan status sederhana beserta histori. Menulis respons error sendiri; ok=false bila gagal.
func (h *Handler) sdTransition(w http.ResponseWriter, r *http.Request, col, notFound string, allowed []string, to, action string, needNote bool,
	extra func(d map[string]any, note string) []firestore.Update) (*firestore.DocumentRef, map[string]any, bool) {
	note, ok := noteFromBody(w, r, needNote)
	if !ok {
		return nil, nil, false
	}
	ref, d, ok := h.loadDoc(w, r, col, notFound)
	if !ok {
		return nil, nil, false
	}
	st := strField(d, "status")
	if !inStrs(allowed, st) {
		writeError(w, http.StatusConflict, "dokumen berstatus \""+st+"\" tidak dapat diproses untuk aksi ini")
		return nil, nil, false
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: to},
		{Path: "history", Value: appendHist(d, histEntry(u, name, action, st, to, note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if extra != nil {
		ups = append(ups, extra(d, note)...)
	}
	if err := h.txUpdateIf(r.Context(), ref, allowed, ups); writeTxError(w, err, notFound) {
		return nil, nil, false
	}
	return ref, d, true
}

func custSnapshot(c map[string]any, custID string) map[string]any {
	return map[string]any{
		"customerId": custID, "customerCode": strField(c, "code"), "customerName": strField(c, "name"),
		"customerAddress": strField(c, "address"), "customerCity": strField(c, "city"), "customerPhone": strField(c, "phone"),
		"customerEmail": strField(c, "email"), "customerRegion": strField(c, "region"),
	}
}

// defaultShipTo: alamat pengiriman default pelanggan (bila ada), jika tidak alamat penagihan.
func defaultShipTo(c map[string]any) string {
	for _, a := range anyList(c["shippingAddresses"]) {
		if a["default"] == true {
			return strField(a, "address")
		}
	}
	return strField(c, "address")
}

type quotationInput struct {
	CustomerID      string        `json:"customerId"`
	QuotationDate   string        `json:"quotationDate"`
	ValidUntil      string        `json:"validUntil"`
	DeliveryDate    string        `json:"deliveryDate"`
	PaymentTermDays *int          `json:"paymentTermDays"`
	TaxPercent      float64       `json:"taxPercent"`
	Notes           string        `json:"notes"`
	Items           []sdItemInput `json:"items"`
}

// buildDocBody menyusun isi Quotation/SO (customer, harga, pajak, total). Mengembalikan (map, flags, pesan, error).
func (h *Handler) buildDocBody(ctx context.Context, custID, date, deliveryDate string, term *int, taxPct float64, notes string, items []sdItemInput, s salesSettings) (map[string]any, *priceFlags, string, error) {
	notes = strings.TrimSpace(notes)
	switch {
	case badID(custID):
		return nil, nil, "customer wajib dipilih", nil
	case !okDate(date):
		return nil, nil, "tanggal dokumen tidak valid (format YYYY-MM-DD)", nil
	case deliveryDate != "" && (!okDate(deliveryDate) || deliveryDate < date):
		return nil, nil, "tanggal pengiriman tidak valid atau sebelum tanggal dokumen", nil
	case badNumber(taxPct) || taxPct < 0 || taxPct > 100:
		return nil, nil, "pajak (%) harus antara 0 dan 100", nil
	case len(notes) > 1000:
		return nil, nil, "catatan maksimal 1000 karakter", nil
	case term != nil && (*term < 0 || *term > 365):
		return nil, nil, "termin pembayaran 0-365 hari", nil
	}
	cust, msg, err := h.loadCustomer(ctx, custID)
	if err != nil || msg != "" {
		return nil, nil, msg, err
	}
	if !custUsable(cust) {
		return nil, nil, "customer berstatus \"" + strField(cust, "status") + "\" tidak dapat dipakai untuk transaksi", nil
	}
	lines, subtotal, flags, msg, err := h.priceItems(ctx, custID, date, items)
	if err != nil || msg != "" {
		return nil, nil, msg, err
	}
	termDays := int(toInt(cust["paymentTermDays"]))
	if termDays == 0 {
		termDays = s.DefaultTermDays
	}
	if term != nil {
		termDays = *term
	}
	tax := round2(subtotal * taxPct / 100)
	out := custSnapshot(cust, custID)
	out["deliveryDate"], out["notes"], out["paymentTermDays"] = deliveryDate, notes, int64(termDays)
	out["items"], out["subtotal"], out["taxPercent"], out["taxAmount"], out["total"] = lines, subtotal, taxPct, tax, round2(subtotal+tax)
	out["pricingFlags"] = flags.toMap()
	out["shipTo"] = defaultShipTo(cust)
	return out, flags, "", nil
}

func (h *Handler) buildQuotation(ctx context.Context, in *quotationInput, s salesSettings) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.CustomerID, in.QuotationDate, in.ValidUntil, in.DeliveryDate = t(in.CustomerID), t(in.QuotationDate), t(in.ValidUntil), t(in.DeliveryDate)
	if in.ValidUntil == "" && okDate(in.QuotationDate) {
		in.ValidUntil = addDays(in.QuotationDate, s.QuotationValidDays)
	}
	if in.ValidUntil != "" && (!okDate(in.ValidUntil) || in.ValidUntil < in.QuotationDate) {
		return nil, "masa berlaku tidak valid atau sebelum tanggal quotation", nil
	}
	d, _, msg, err := h.buildDocBody(ctx, in.CustomerID, in.QuotationDate, in.DeliveryDate, in.PaymentTermDays, in.TaxPercent, in.Notes, in.Items, s)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	d["quotationDate"], d["validUntil"] = in.QuotationDate, in.ValidUntil
	return d, "", nil
}

func quoteExpired(d map[string]any) bool {
	st := strField(d, "status")
	return (st == "draft" || st == "approved" || st == "sent") && strField(d, "validUntil") != "" && strField(d, "validUntil") < ymd(todayWIB())
}

// ListQuotations: GET /api/quotations
func (h *Handler) ListQuotations(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colQuotations)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, q := range list {
		q["expired"] = quoteExpired(q)
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

// GetQuotation: GET /api/quotations/{id}
func (h *Handler) GetQuotation(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colQuotations, "quotation tidak ditemukan")
	if !ok {
		return
	}
	d["id"], d["expired"] = ref.ID, quoteExpired(d)
	writeJSON(w, http.StatusOK, d)
}

// CreateQuotation: POST /api/quotations — nomor QT-YYYYMM-0001.
func (h *Handler) CreateQuotation(w http.ResponseWriter, r *http.Request) {
	var in quotationInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	d, msg, err := h.buildQuotation(r.Context(), &in, s)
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
	d["status"] = "draft"
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	period := strings.ReplaceAll(periodOf(in.QuotationDate), "-", "")
	ref, _, err := h.createNumbered(r.Context(), colQuotations, "qt_"+period, "QT", period, "quotationNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateQuotation: PUT /api/quotations/{id} — hanya draft/revision/rejected.
func (h *Handler) UpdateQuotation(w http.ResponseWriter, r *http.Request) {
	var in quotationInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colQuotations, "quotation tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "quotation berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	s, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	d, msg, err := h.buildQuotation(r.Context(), &in, s)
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
	ups := make([]firestore.Update, 0, len(d)+3)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))},
		firestore.Update{Path: "updatedAt", Value: time.Now()}, firestore.Update{Path: "updatedBy", Value: u.UID})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "quotation tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteQuotation: DELETE /api/quotations/{id} — draft/dibatalkan saja.
func (h *Handler) DeleteQuotation(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colQuotations, "quotation tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "cancelled" {
		writeError(w, http.StatusConflict, "hanya quotation draft/dibatalkan yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func flagsOf(d map[string]any) (bool, string) {
	f, _ := d["pricingFlags"].(map[string]any)
	return f["needsApproval"] == true, strField(f, "tier")
}

// SubmitQuotation: POST /api/quotations/{id}/submit — approval bila harga/diskon melewati kewenangan, selain itu langsung approved.
func (h *Handler) SubmitQuotation(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colQuotations, "quotation tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" && st != "rejected" {
		writeError(w, http.StatusConflict, "quotation berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	if quoteExpired(d) {
		writeError(w, http.StatusConflict, "masa berlaku quotation sudah lewat; ubah masa berlakunya terlebih dahulu")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	need, tier := flagsOf(d)
	var ups []firestore.Update
	if need {
		var err error
		ups, err = h.beginApproval(r.Context(), dtQuotation, d, u, name, toFloat(d["total"]), approvalExtra(tier))
		if err != nil {
			serverError(w, err)
			return
		}
	} else {
		now := time.Now()
		ups = []firestore.Update{
			{Path: "status", Value: "approved"}, {Path: "approvedAt", Value: now}, {Path: "priceLocked", Value: true},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "approve", st, "approved", "Otomatis: harga & diskon sesuai kewenangan"))},
			{Path: "updatedAt", Value: now},
		}
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "quotation tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SendQuotation: POST /api/quotations/{id}/send {note} — dikirim ke pelanggan.
func (h *Handler) SendQuotation(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colQuotations, "quotation tidak ditemukan", []string{"approved"}, "sent", "send", false,
		func(d map[string]any, note string) []firestore.Update { return []firestore.Update{{Path: "sentAt", Value: time.Now()}} })
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// AcceptQuotation: POST /api/quotations/{id}/accept {note} — pelanggan menyetujui.
func (h *Handler) AcceptQuotation(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colQuotations, "quotation tidak ditemukan", []string{"sent"}, "accepted", "accept", false,
		func(d map[string]any, note string) []firestore.Update { return []firestore.Update{{Path: "acceptedAt", Value: time.Now()}} })
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeclineQuotation: POST /api/quotations/{id}/decline {note} — pelanggan menolak.
func (h *Handler) DeclineQuotation(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colQuotations, "quotation tidak ditemukan", []string{"sent", "approved"}, "declined", "decline", true, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelQuotation: POST /api/quotations/{id}/cancel {note}
func (h *Handler) CancelQuotation(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colQuotations, "quotation tidak ditemukan", []string{"draft", "revision", "rejected", "pending_approval", "approved", "sent", "accepted"}, "cancelled", "cancel", true, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ConvertQuotation: POST /api/quotations/{id}/convert — membuat SO draft dari quotation yang disepakati (harga mengikuti quotation).
func (h *Handler) ConvertQuotation(w http.ResponseWriter, r *http.Request) {
	ref, q, ok := h.loadDoc(w, r, colQuotations, "quotation tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(q, "status"); st != "accepted" {
		writeError(w, http.StatusConflict, "hanya quotation yang sudah disepakati pelanggan yang dapat dikonversi (status: "+st+")")
		return
	}
	if v := strField(q, "validUntil"); v != "" && v < ymd(todayWIB()) {
		writeError(w, http.StatusConflict, "masa berlaku quotation sudah lewat")
		return
	}
	cust, msg, err := h.loadCustomer(r.Context(), strField(q, "customerId"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" || !custUsable(cust) {
		writeError(w, http.StatusConflict, "customer tidak ditemukan atau tidak aktif")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	// kunci quotation lebih dulu agar tidak terkonversi ganda
	lock := []firestore.Update{{Path: "status", Value: "converted"}, {Path: "updatedAt", Value: time.Now()}}
	if err := h.txUpdateIf(r.Context(), ref, []string{"accepted"}, lock); writeTxError(w, err, "quotation tidak ditemukan") {
		return
	}
	today := ymd(todayWIB())
	d := custSnapshot(cust, strField(q, "customerId"))
	for _, k := range []string{"deliveryDate", "notes", "paymentTermDays", "items", "subtotal", "taxPercent", "taxAmount", "total", "pricingFlags"} {
		d[k] = q[k]
	}
	d["shipTo"] = defaultShipTo(cust)
	d["orderDate"], d["status"] = today, "draft"
	d["quotationId"], d["quotationNumber"] = ref.ID, strField(q, "quotationNumber")
	if dd := strField(q, "deliveryDate"); dd != "" && dd < today {
		d["deliveryDate"] = ""
	}
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "Dari quotation "+strField(q, "quotationNumber"))}
	now := time.Now()
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"], d["createdByEmail"] = now, now, u.UID, name, u.Email
	soRef, soNo, err := h.insertSO(r.Context(), d, today)
	if err != nil {
		_, _ = ref.Update(r.Context(), []firestore.Update{{Path: "status", Value: "accepted"}})
		serverError(w, err)
		return
	}
	_, _ = ref.Update(r.Context(), []firestore.Update{
		{Path: "soId", Value: soRef.ID}, {Path: "soNumber", Value: soNo}, {Path: "convertedAt", Value: now},
		{Path: "history", Value: appendHist(q, histEntry(u, name, "convert", "accepted", "converted", soNo))},
	})
	h.writeDoc(w, r, soRef, http.StatusCreated)
}
