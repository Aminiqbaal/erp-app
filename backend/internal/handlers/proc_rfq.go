package handlers

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Request for Quotation (2.2).
// status: draft -> issued -> evaluating -> (pending_approval) -> awarded -> po_created ; cancelled
// Quotation supplier disimpan di dalam dokumen RFQ (satu per supplier, dapat diperbarui).

type rfqItemIn struct {
	ProductID     string  `json:"productId"`
	Name          string  `json:"name"`
	ItemType      string  `json:"itemType"`
	UOM           string  `json:"uom"`
	Specification string  `json:"specification"`
	Qty           float64 `json:"qty"`
}

type rfqInput struct {
	Title            string      `json:"title"`
	PRIDs            []string    `json:"prIds"`
	IssueDate        string      `json:"issueDate"`
	Deadline         string      `json:"deadline"`
	DeliveryAddress  string      `json:"deliveryAddress"`
	PaymentTerms     string      `json:"paymentTerms"`
	Notes            string      `json:"notes"`
	SoleSourceReason string      `json:"soleSourceReason"`
	SupplierIDs      []string    `json:"supplierIds"`
	Items            []rfqItemIn `json:"items"`
}

func (in *rfqInput) validate() string {
	t := strings.TrimSpace
	in.Title, in.IssueDate, in.Deadline = t(in.Title), t(in.IssueDate), t(in.Deadline)
	in.DeliveryAddress, in.PaymentTerms, in.Notes, in.SoleSourceReason = t(in.DeliveryAddress), t(in.PaymentTerms), t(in.Notes), t(in.SoleSourceReason)
	switch {
	case in.Title == "" || len(in.Title) > 200:
		return "judul RFQ wajib diisi (maks 200 karakter)"
	case len(in.PRIDs) == 0 || len(in.PRIDs) > 20:
		return "pilih 1-20 PR yang sudah disetujui"
	case len(in.SupplierIDs) > 30:
		return "maksimal 30 supplier diundang"
	case len(in.DeliveryAddress) > 500 || len(in.PaymentTerms) > 200 || len(in.Notes) > 1000 || len(in.SoleSourceReason) > 500:
		return "alamat maks 500, termin maks 200, catatan maks 1000, alasan maks 500 karakter"
	}
	id, ok1 := parseDay(in.IssueDate)
	dl, ok2 := parseDay(in.Deadline)
	if !ok1 || !ok2 {
		return "tanggal terbit dan tenggat penawaran wajib diisi (YYYY-MM-DD)"
	}
	if dl.Before(id) {
		return "tenggat penawaran tidak boleh sebelum tanggal terbit"
	}
	items := make([]prItemInput, len(in.Items))
	for i, it := range in.Items {
		items[i] = prItemInput{ProductID: it.ProductID, Name: it.Name, ItemType: it.ItemType, UOM: it.UOM, Qty: it.Qty, Specification: it.Specification}
	}
	return validatePRItems(items)
}

// rfqBase memvalidasi PR sumber dan membangun item/supplier undangan.
func (h *Handler) rfqBase(ctx context.Context, in *rfqInput, selfID string) (map[string]any, []string, []map[string]any, []map[string]any, string, error) {
	var cc map[string]any
	prNumbers := []string{}
	seen := map[string]bool{}
	for _, id := range in.PRIDs {
		if badID(id) || seen[id] {
			return nil, nil, nil, nil, "daftar PR tidak valid", nil
		}
		seen[id] = true
		snap, err := h.FS.Collection(colPR).Doc(id).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, nil, nil, nil, "PR tidak ditemukan", nil
			}
			return nil, nil, nil, nil, "", err
		}
		d := snap.Data()
		if strField(d, "status") != "approved" {
			return nil, nil, nil, nil, "PR " + strField(d, "prNumber") + " belum disetujui", nil
		}
		if strField(d, "sourcing") == "ordered" {
			return nil, nil, nil, nil, "PR " + strField(d, "prNumber") + " sudah dibuatkan PO", nil
		}
		if cc == nil {
			cc = map[string]any{"id": strField(d, "costCenterId"), "code": strField(d, "costCenterCode"),
				"name": strField(d, "costCenterName"), "category": strField(d, "category")}
		} else if cc["id"] != strField(d, "costCenterId") {
			return nil, nil, nil, nil, "semua PR dalam satu RFQ harus berasal dari cost center yang sama", nil
		}
		prNumbers = append(prNumbers, strField(d, "prNumber"))
	}
	pri := make([]prItemInput, len(in.Items))
	for i, it := range in.Items {
		pri[i] = prItemInput{ProductID: it.ProductID, Name: it.Name, ItemType: it.ItemType, UOM: it.UOM, Qty: it.Qty, Specification: it.Specification}
	}
	items, _, msg, err := h.buildPRItems(ctx, pri)
	if err != nil || msg != "" {
		return nil, nil, nil, nil, msg, err
	}
	invited, msg, err := h.inviteList(ctx, in.SupplierIDs, nil)
	return cc, prNumbers, items, invited, msg, err
}

// inviteList membuat daftar undangan dari supplierIds (hanya supplier aktif); existing dilewati.
func (h *Handler) inviteList(ctx context.Context, ids []string, existing []map[string]any) ([]map[string]any, string, error) {
	out := append([]map[string]any{}, existing...)
	have := map[string]bool{}
	for _, e := range existing {
		have[strField(e, "supplierId")] = true
	}
	for _, id := range ids {
		if have[id] {
			continue
		}
		sup, msg, err := h.loadActiveSupplier(ctx, id)
		if err != nil || msg != "" {
			return nil, msg, err
		}
		have[id] = true
		out = append(out, map[string]any{
			"supplierId": id, "name": strField(sup, "name"), "code": strField(sup, "code"),
			"email": strField(sup, "email"), "phone": strField(sup, "phone"), "status": "invited",
		})
	}
	return out, "", nil
}

func prIDsAny(ids []string) []any {
	out := make([]any, len(ids))
	for i, v := range ids {
		out[i] = v
	}
	return out
}

// ListRFQs: GET /api/rfqs
func (h *Handler) ListRFQs(w http.ResponseWriter, r *http.Request) { h.listCol(w, r, colRFQ, nil) }

// GetRFQ: GET /api/rfqs/{id}
func (h *Handler) GetRFQ(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colRFQ, "RFQ tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateRFQ: POST /api/rfqs — draft dari satu atau beberapa PR yang disetujui.
func (h *Handler) CreateRFQ(w http.ResponseWriter, r *http.Request) {
	var in rfqInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	cc, prNums, items, invited, msg, err := h.rfqBase(r.Context(), &in, "")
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
	nums := make([]any, len(prNums))
	for i, n := range prNums {
		nums[i] = n
	}
	period := todayWIB().Format("200601")
	data := map[string]any{
		"title": in.Title, "prIds": prIDsAny(in.PRIDs), "prNumbers": nums,
		"costCenterId": cc["id"], "costCenterCode": cc["code"], "costCenterName": cc["name"], "category": cc["category"],
		"issueDate": in.IssueDate, "deadline": in.Deadline, "deliveryAddress": in.DeliveryAddress,
		"paymentTerms": in.PaymentTerms, "notes": in.Notes, "soleSourceReason": in.SoleSourceReason,
		"items": items, "invitedSuppliers": invited, "quotations": []any{}, "status": "draft",
		"history":   []any{histEntry(u, name, "create", "", "draft", "")},
		"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name,
	}
	ref, _, err := h.createNumbered(r.Context(), colRFQ, "rfq_"+period, "RFQ", period, "rfqNumber", data)
	if err != nil {
		serverError(w, err)
		return
	}
	h.refreshPRs(r.Context(), in.PRIDs)
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateRFQ: PUT /api/rfqs/{id} — hanya draft.
func (h *Handler) UpdateRFQ(w http.ResponseWriter, r *http.Request) {
	var in rfqInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, d, ok := h.loadDoc(w, r, colRFQ, "RFQ tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" {
		writeError(w, http.StatusConflict, "hanya RFQ draft yang dapat diubah")
		return
	}
	cc, prNums, items, invited, msg, err := h.rfqBase(r.Context(), &in, ref.ID)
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
	nums := make([]any, len(prNums))
	for i, n := range prNums {
		nums[i] = n
	}
	ups := []firestore.Update{
		{Path: "title", Value: in.Title}, {Path: "prIds", Value: prIDsAny(in.PRIDs)}, {Path: "prNumbers", Value: nums},
		{Path: "costCenterId", Value: cc["id"]}, {Path: "costCenterCode", Value: cc["code"]},
		{Path: "costCenterName", Value: cc["name"]}, {Path: "category", Value: cc["category"]},
		{Path: "issueDate", Value: in.IssueDate}, {Path: "deadline", Value: in.Deadline},
		{Path: "deliveryAddress", Value: in.DeliveryAddress}, {Path: "paymentTerms", Value: in.PaymentTerms},
		{Path: "notes", Value: in.Notes}, {Path: "soleSourceReason", Value: in.SoleSourceReason},
		{Path: "items", Value: items}, {Path: "invitedSuppliers", Value: invited},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "update", "draft", "draft", ""))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft"}, ups); writeTxError(w, err, "RFQ tidak ditemukan") {
		return
	}
	h.refreshPRs(r.Context(), append(strList(d["prIds"]), in.PRIDs...))
	h.writeDoc(w, r, ref, http.StatusOK)
}

// InviteRFQSuppliers: POST /api/rfqs/{id}/invite {supplierIds}
func (h *Handler) InviteRFQSuppliers(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SupplierIDs []string `json:"supplierIds"`
	}
	if err := decode(w, r, &in); err != nil || len(in.SupplierIDs) == 0 || len(in.SupplierIDs) > 30 {
		writeError(w, http.StatusBadRequest, "pilih 1-30 supplier untuk diundang")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colRFQ, "RFQ tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "issued" {
		writeError(w, http.StatusConflict, "supplier hanya dapat ditambah saat RFQ draft atau terbit")
		return
	}
	invited, msg, err := h.inviteList(r.Context(), in.SupplierIDs, anyList(d["invitedSuppliers"]))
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
	ups := []firestore.Update{
		{Path: "invitedSuppliers", Value: invited},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "invite", st, st, ""))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "RFQ tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// IssueRFQ: POST /api/rfqs/{id}/issue — menerbitkan RFQ ke supplier yang diundang.
func (h *Handler) IssueRFQ(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colRFQ, "RFQ tidak ditemukan")
	if !ok {
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	invited := anyList(d["invitedSuppliers"])
	if len(invited) == 0 {
		writeError(w, http.StatusBadRequest, "undang minimal 1 supplier sebelum RFQ diterbitkan")
		return
	}
	if len(invited) < s.MinInvitedSuppliers && strField(d, "soleSourceReason") == "" {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("kebijakan mewajibkan minimal %d supplier diundang, atau isi alasan sole source", s.MinInvitedSuppliers))
		return
	}
	if dl, ok := parseDay(strField(d, "deadline")); !ok || dl.Before(todayWIB()) {
		writeError(w, http.StatusBadRequest, "tenggat penawaran sudah lewat; perbarui tanggal sebelum menerbitkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "issued"}, {Path: "issuedAt", Value: time.Now()},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "issue", "draft", "issued", ""))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft"}, ups); writeTxError(w, err, "RFQ tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

type quoteLineIn struct {
	Line  int     `json:"line"`
	Price float64 `json:"price"`
}

type quotationIn struct {
	SupplierID      string        `json:"supplierId"`
	QuotationNumber string        `json:"quotationNumber"`
	ReceivedDate    string        `json:"receivedDate"`
	ValidUntil      string        `json:"validUntil"`
	LeadTimeDays    int           `json:"leadTimeDays"`
	PaymentTermDays int           `json:"paymentTermDays"`
	PaymentTerms    string        `json:"paymentTerms"`
	TaxPercent      float64       `json:"taxPercent"`
	ShippingCost    float64       `json:"shippingCost"`
	Notes           string        `json:"notes"`
	Declined        bool          `json:"declined"`
	Items           []quoteLineIn `json:"items"`
}

// SaveQuotation: POST /api/rfqs/{id}/quotations — mencatat/memperbarui penawaran satu supplier.
func (h *Handler) SaveQuotation(w http.ResponseWriter, r *http.Request) {
	var in quotationIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.QuotationNumber, in.ReceivedDate, in.ValidUntil = t(in.QuotationNumber), t(in.ReceivedDate), t(in.ValidUntil)
	in.PaymentTerms, in.Notes = t(in.PaymentTerms), t(in.Notes)
	if in.ReceivedDate == "" {
		in.ReceivedDate = ymd(todayWIB())
	}
	rd, okR := parseDay(in.ReceivedDate)
	switch {
	case !okR:
		writeError(w, http.StatusBadRequest, "tanggal penawaran diterima tidak valid")
		return
	case len(in.QuotationNumber) > 100 || len(in.PaymentTerms) > 200 || len(in.Notes) > 1000:
		writeError(w, http.StatusBadRequest, "nomor penawaran maks 100, termin maks 200, catatan maks 1000 karakter")
		return
	case in.LeadTimeDays < 0 || in.LeadTimeDays > 730 || in.PaymentTermDays < 0 || in.PaymentTermDays > 365:
		writeError(w, http.StatusBadRequest, "lead time 0-730 hari dan termin 0-365 hari")
		return
	case badNumber(in.TaxPercent) || in.TaxPercent < 0 || in.TaxPercent > 100 || !validMoney(in.ShippingCost):
		writeError(w, http.StatusBadRequest, "pajak 0-100% dan ongkos kirim harus valid")
		return
	}
	if in.ValidUntil != "" {
		if vu, ok := parseDay(in.ValidUntil); !ok || vu.Before(rd) {
			writeError(w, http.StatusBadRequest, "masa berlaku penawaran tidak valid")
			return
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colRFQ).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "RFQ tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		st := strField(d, "status")
		if st != "issued" && st != "evaluating" {
			return nil, uerr(http.StatusConflict, "penawaran hanya dapat dicatat saat RFQ terbit/dievaluasi")
		}
		invited := anyList(d["invitedSuppliers"])
		var inv map[string]any
		for _, s := range invited {
			if strField(s, "supplierId") == in.SupplierID {
				inv = s
			}
		}
		if inv == nil {
			return nil, uerr(http.StatusBadRequest, "supplier tidak termasuk dalam undangan RFQ")
		}
		items := anyList(d["items"])
		q := map[string]any{
			"supplierId": in.SupplierID, "supplierName": strField(inv, "name"), "quotationNumber": in.QuotationNumber,
			"receivedDate": in.ReceivedDate, "validUntil": in.ValidUntil, "leadTimeDays": int64(in.LeadTimeDays),
			"paymentTermDays": int64(in.PaymentTermDays), "paymentTerms": in.PaymentTerms, "taxPercent": in.TaxPercent,
			"shippingCost": in.ShippingCost, "notes": in.Notes, "recordedBy": name, "recordedAt": time.Now(),
		}
		if in.Declined {
			q["status"] = "declined"
			inv["status"] = "declined"
		} else {
			if len(in.Items) != len(items) {
				return nil, uerr(http.StatusBadRequest, "harga wajib diisi untuk seluruh item RFQ")
			}
			lines := make([]any, len(items))
			subtotal := 0.0
			for i, ln := range in.Items {
				if ln.Line != i || !validMoney(ln.Price) || ln.Price <= 0 {
					return nil, uerr(http.StatusBadRequest, fmt.Sprintf("item #%d: harga satuan harus lebih dari 0", i+1))
				}
				sub := round2(toFloat(items[i]["qty"]) * ln.Price)
				subtotal += sub
				lines[i] = map[string]any{"line": int64(i), "price": ln.Price, "subtotal": sub}
			}
			subtotal = round2(subtotal)
			tax := round2((subtotal + in.ShippingCost) * in.TaxPercent / 100)
			q["status"], q["lines"], q["subtotal"], q["taxAmount"] = "received", lines, subtotal, tax
			q["total"] = round2(subtotal + in.ShippingCost + tax)
			inv["status"] = "quoted"
		}
		quotes := anyList(d["quotations"])
		replaced := false
		for i := range quotes {
			if strField(quotes[i], "supplierId") == in.SupplierID {
				quotes[i], replaced = q, true
			}
		}
		if !replaced {
			quotes = append(quotes, q)
		}
		return []firestore.Update{
			{Path: "quotations", Value: toAnyList(quotes)},
			{Path: "invitedSuppliers", Value: toAnyList(invited)},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "quotation", st, st, strField(inv, "name")))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// evaluateQuotations menghitung skor tiap penawaran: harga, kualitas, lead time, termin (bobot dari pengaturan).
func evaluateQuotations(quotes []map[string]any, quality map[string]float64, s procSettings) []map[string]any {
	var valid []map[string]any
	for _, q := range quotes {
		if strField(q, "status") == "received" {
			valid = append(valid, q)
		}
	}
	minTotal, minLead, maxTerm := 0.0, 0.0, 0.0
	for _, q := range valid {
		if t := toFloat(q["total"]); minTotal == 0 || t < minTotal {
			minTotal = t
		}
		if l := toFloat(q["leadTimeDays"]); l > 0 && (minLead == 0 || l < minLead) {
			minLead = l
		}
		if p := toFloat(q["paymentTermDays"]); p > maxTerm {
			maxTerm = p
		}
	}
	wsum := s.WeightPrice + s.WeightQuality + s.WeightLeadTime + s.WeightTerms
	rows := make([]map[string]any, 0, len(valid))
	for _, q := range valid {
		id := strField(q, "supplierId")
		total, lead, term := toFloat(q["total"]), toFloat(q["leadTimeDays"]), toFloat(q["paymentTermDays"])
		price := 100.0
		if total > 0 {
			price = minTotal / total * 100
		}
		leadS := 100.0
		if lead > 0 && minLead > 0 {
			leadS = minLead / lead * 100
		}
		termS := 100.0
		if maxTerm > 0 {
			termS = term / maxTerm * 100
		}
		qual := quality[id]
		qualS := qual * 20
		score := (price*s.WeightPrice + qualS*s.WeightQuality + leadS*s.WeightLeadTime + termS*s.WeightTerms) / wsum
		rows = append(rows, map[string]any{
			"supplierId": id, "name": strField(q, "supplierName"), "total": total, "leadTimeDays": lead,
			"paymentTermDays": term, "qualityScore": qual, "validUntil": strField(q, "validUntil"),
			"scores":     map[string]any{"price": round2(price), "quality": round2(qualS), "leadTime": round2(leadS), "terms": round2(termS)},
			"totalScore": round2(score), "lowestPrice": total == minTotal,
		})
	}
	sort.SliceStable(rows, func(i, j int) bool { return toFloat(rows[i]["totalScore"]) > toFloat(rows[j]["totalScore"]) })
	for i := range rows {
		rows[i]["rank"] = int64(i + 1)
	}
	return rows
}

// EvaluateRFQ: POST /api/rfqs/{id}/evaluate {qualityScores: {supplierId: 1-5}, notes}
func (h *Handler) EvaluateRFQ(w http.ResponseWriter, r *http.Request) {
	var in struct {
		QualityScores map[string]float64 `json:"qualityScores"`
		Notes         string             `json:"notes"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Notes = strings.TrimSpace(in.Notes)
	if len(in.Notes) > 1000 {
		writeError(w, http.StatusBadRequest, "catatan evaluasi maksimal 1000 karakter")
		return
	}
	for _, v := range in.QualityScores {
		if badNumber(v) || v < 1 || v > 5 {
			writeError(w, http.StatusBadRequest, "skor kualitas harus antara 1 dan 5")
			return
		}
	}
	ref, d, ok := h.loadDoc(w, r, colRFQ, "RFQ tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "issued" && st != "evaluating" {
		writeError(w, http.StatusConflict, "evaluasi hanya dapat dilakukan saat RFQ terbit/dievaluasi")
		return
	}
	quotes := anyList(d["quotations"])
	quality := map[string]float64{}
	for _, q := range quotes {
		id := strField(q, "supplierId")
		if v, ok := in.QualityScores[id]; ok {
			quality[id] = v
			continue
		}
		quality[id] = 3
		if badID(id) {
			continue
		}
		if ss, err := h.FS.Collection(colSuppliers).Doc(id).Get(r.Context()); err == nil {
			if v := toFloat(ss.Data()["lastEvalOverall"]); v >= 1 && v <= 5 {
				quality[id] = v
			}
		}
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	rows := evaluateQuotations(quotes, quality, s)
	if len(rows) == 0 {
		writeError(w, http.StatusBadRequest, "belum ada penawaran yang dapat dievaluasi")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	eval := map[string]any{
		"rows": toAnyList(rows), "recommendedSupplierId": rows[0]["supplierId"], "notes": in.Notes,
		"weights": map[string]any{"price": s.WeightPrice, "quality": s.WeightQuality, "leadTime": s.WeightLeadTime, "terms": s.WeightTerms},
		"evaluatedBy": name, "evaluatedAt": time.Now(),
	}
	ups := []firestore.Update{
		{Path: "status", Value: "evaluating"}, {Path: "evaluation", Value: eval},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "evaluate", st, "evaluating", in.Notes))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "RFQ tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// AwardRFQ: POST /api/rfqs/{id}/award {supplierId, justification}
// Approval diperlukan bila nilai >= ambang, atau pemenang bukan penawaran termurah.
func (h *Handler) AwardRFQ(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SupplierID    string `json:"supplierId"`
		Justification string `json:"justification"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Justification = strings.TrimSpace(in.Justification)
	if len(in.Justification) > 1000 {
		writeError(w, http.StatusBadRequest, "justifikasi maksimal 1000 karakter")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colRFQ, "RFQ tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "evaluating" {
		writeError(w, http.StatusConflict, "RFQ harus berstatus evaluating (jalankan evaluasi terlebih dahulu)")
		return
	}
	eval, _ := d["evaluation"].(map[string]any)
	var chosen map[string]any
	lowest := ""
	for _, row := range anyList(eval["rows"]) {
		if row["lowestPrice"] == true && lowest == "" {
			lowest = strField(row, "supplierId")
		}
		if strField(row, "supplierId") == in.SupplierID {
			chosen = row
		}
	}
	if chosen == nil {
		writeError(w, http.StatusBadRequest, "supplier pemenang tidak ada dalam hasil evaluasi")
		return
	}
	if vu := strField(chosen, "validUntil"); vu != "" && vu < ymd(todayWIB()) {
		writeError(w, http.StatusConflict, "masa berlaku penawaran supplier terpilih sudah habis")
		return
	}
	if _, msg, err := h.loadActiveSupplier(r.Context(), in.SupplierID); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	notRecommended := in.SupplierID != strField(eval, "recommendedSupplierId")
	notLowest := in.SupplierID != lowest
	if (notRecommended || notLowest) && in.Justification == "" {
		writeError(w, http.StatusBadRequest, "justifikasi wajib diisi karena pemenang bukan penawaran termurah/skor tertinggi")
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	total := toFloat(chosen["total"])
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "awardedSupplierId", Value: in.SupplierID}, {Path: "awardedSupplierName", Value: strField(chosen, "name")},
		{Path: "awardedTotal", Value: total}, {Path: "awardJustification", Value: in.Justification},
	}
	if total >= s.RFQApprovalThreshold || notLowest {
		ap, err := h.beginApproval(r.Context(), dtRFQ, d, u, name, total, "")
		if err != nil {
			serverError(w, err)
			return
		}
		ups = append(ups, ap...)
	} else {
		ups = append(ups,
			firestore.Update{Path: "status", Value: "awarded"}, firestore.Update{Path: "awardedAt", Value: now},
			firestore.Update{Path: "updatedAt", Value: now},
			firestore.Update{Path: "history", Value: appendHist(d, histEntry(u, name, "award", "evaluating", "awarded", in.Justification))})
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"evaluating"}, ups); writeTxError(w, err, "RFQ tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelRFQ: POST /api/rfqs/{id}/cancel {note}
func (h *Handler) CancelRFQ(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colRFQ, "RFQ tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "issued", "evaluating", "awarded", "pending_approval"}, st) {
		writeError(w, http.StatusConflict, "RFQ berstatus \""+st+"\" tidak dapat dibatalkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "RFQ tidak ditemukan") {
		return
	}
	h.refreshPRs(r.Context(), strList(d["prIds"]))
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteRFQ: DELETE /api/rfqs/{id} — hanya draft.
func (h *Handler) DeleteRFQ(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colRFQ, "RFQ tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "draft" {
		writeError(w, http.StatusConflict, "hanya RFQ draft yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	h.refreshPRs(r.Context(), strList(d["prIds"]))
	w.WriteHeader(http.StatusNoContent)
}

// CreatePOFromRFQ: POST /api/rfqs/{id}/create-po — PO draft dari penawaran supplier pemenang.
func (h *Handler) CreatePOFromRFQ(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colRFQ, "RFQ tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "awarded" {
		writeError(w, http.StatusConflict, "RFQ harus berstatus awarded untuk dibuatkan PO")
		return
	}
	supID := strField(d, "awardedSupplierId")
	sup, msg, err := h.loadActiveSupplier(r.Context(), supID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	var quote map[string]any
	for _, q := range anyList(d["quotations"]) {
		if strField(q, "supplierId") == supID && strField(q, "status") == "received" {
			quote = q
		}
	}
	if quote == nil {
		writeError(w, http.StatusConflict, "penawaran pemenang tidak ditemukan")
		return
	}
	rfqItems, lines := anyList(d["items"]), anyList(quote["lines"])
	if len(rfqItems) != len(lines) {
		writeError(w, http.StatusConflict, "item RFQ dan penawaran tidak sinkron")
		return
	}
	items := make([]map[string]any, 0, len(rfqItems)+1)
	for i, it := range rfqItems {
		items = append(items, poItemMap(it, toFloat(lines[i]["price"])))
	}
	if ship := toFloat(quote["shippingCost"]); ship > 0 {
		items = append(items, poItemMap(map[string]any{"name": "Ongkos kirim", "itemType": "service", "uom": "lot", "qty": int64(1)}, ship))
	}
	expected := ymd(todayWIB().AddDate(0, 0, int(toInt(quote["leadTimeDays"]))))
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	poRef, poNumber, err := h.createDraftPO(r.Context(), u, name, poDraft{
		SupplierID: supID, Supplier: sup, ExpectedDate: expected, DeliveryAddress: strField(d, "deliveryAddress"),
		PaymentTerms: strField(quote, "paymentTerms"), PaymentTermDays: int(toInt(quote["paymentTermDays"])),
		TaxPercent: toFloat(quote["taxPercent"]), Notes: "Dibuat dari " + strField(d, "rfqNumber"),
		CostCenterID: strField(d, "costCenterId"), CostCenterCode: strField(d, "costCenterCode"),
		CostCenterName: strField(d, "costCenterName"), Category: strField(d, "category"),
		PRIDs: strList(d["prIds"]), PRNumbers: strList(d["prNumbers"]),
		RFQID: ref.ID, RFQNumber: strField(d, "rfqNumber"), Items: items,
	})
	if err != nil {
		serverError(w, err)
		return
	}
	ups := []firestore.Update{
		{Path: "status", Value: "po_created"}, {Path: "poId", Value: poRef.ID}, {Path: "poNumber", Value: poNumber},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "create_po", "awarded", "po_created", poNumber))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"awarded"}, ups); writeTxError(w, err, "RFQ tidak ditemukan") {
		_, _ = poRef.Delete(r.Context())
		return
	}
	h.writeDoc(w, r, poRef, http.StatusCreated)
}
