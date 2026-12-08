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

// 4.2 Sales Order. Harga, diskon, pajak, dan total dihitung di server (pricing engine, lihat sd_pricing.go).
// Status: draft -> (pending_approval) -> approved -> in_delivery -> delivered -> closed; cabang rejected/revision/cancelled.
// SO lama (tanpa status) tetap dapat dipakai untuk pengiriman dan penagihan.
// SO disetujui => qty dialokasikan (dipesan) sampai terkirim; harga dikunci.

type soInput struct {
	CustomerID      string        `json:"customerId"`
	OrderDate       string        `json:"orderDate"`    // YYYY-MM-DD
	DeliveryDate    string        `json:"deliveryDate"` // YYYY-MM-DD, opsional
	ShipTo          string        `json:"shipTo"`
	CustomerPO      string        `json:"customerPo"`
	PaymentTermDays *int          `json:"paymentTermDays"`
	Notes           string        `json:"notes"`
	TaxPercent      float64       `json:"taxPercent"`
	Items           []sdItemInput `json:"items"`
}

// loadCustomer mengambil customer; (nil, pesan, nil) bila tidak ada.
func (h *Handler) loadCustomer(ctx context.Context, id string) (map[string]any, string, error) {
	if badID(id) {
		return nil, "customer wajib dipilih", nil
	}
	snap, err := h.FS.Collection(colCustomers).Doc(id).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "customer tidak ditemukan (mungkin sudah dihapus)", nil
		}
		return nil, "", err
	}
	return snap.Data(), "", nil
}

func strField(m map[string]any, k string) string {
	v, _ := m[k].(string)
	return v
}

func (h *Handler) buildSO(ctx context.Context, in *soInput, s salesSettings) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.CustomerID, in.OrderDate, in.DeliveryDate, in.ShipTo, in.CustomerPO = t(in.CustomerID), t(in.OrderDate), t(in.DeliveryDate), t(in.ShipTo), t(in.CustomerPO)
	if len(in.ShipTo) > 500 || len(in.CustomerPO) > 100 {
		return nil, "alamat pengiriman maks 500 dan nomor PO customer maks 100 karakter", nil
	}
	d, _, msg, err := h.buildDocBody(ctx, in.CustomerID, in.OrderDate, in.DeliveryDate, in.PaymentTermDays, in.TaxPercent, in.Notes, in.Items, s)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	d["orderDate"], d["customerPo"] = in.OrderDate, in.CustomerPO
	if in.ShipTo != "" {
		d["shipTo"] = in.ShipTo
	}
	return d, "", nil
}

// insertSO menyimpan SO dengan nomor atomik per bulan: SO-YYYYMM-0001.
func (h *Handler) insertSO(ctx context.Context, d map[string]any, orderDate string) (*firestore.DocumentRef, string, error) {
	period := strings.ReplaceAll(periodOf(orderDate), "-", "")
	return h.createNumbered(ctx, colSO, "so_"+period, "SO", period, "soNumber", d)
}

// hasSODependents: SO sudah memiliki Delivery Order aktif atau invoice (selain batal).
func (h *Handler) hasSODependents(ctx context.Context, soID string, includeDraftInvoice bool) (string, error) {
	dos, err := h.docsWhere(ctx, colDO, "soId", soID)
	if err != nil {
		return "", err
	}
	for _, d := range dos {
		if strField(d, "status") != "cancelled" {
			return "SO sudah memiliki Delivery Order " + strField(d, "doNumber"), nil
		}
	}
	invs, err := h.docsWhere(ctx, colARInvoices, "soId", soID)
	if err != nil {
		return "", err
	}
	for _, inv := range invs {
		st := strField(inv, "status")
		if st == "cancelled" || (st == "draft" && !includeDraftInvoice) {
			continue
		}
		return "SO sudah memiliki invoice " + strField(inv, "invoiceNumber"), nil
	}
	return "", nil
}

// ListSalesOrders: GET /api/sales-orders (terbaru dulu)
func (h *Handler) ListSalesOrders(w http.ResponseWriter, r *http.Request) {
	it := h.FS.Collection(colSO).OrderBy("createdAt", firestore.Desc).Documents(r.Context())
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
		out = append(out, snapToMap(snap))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetSalesOrder: GET /api/sales-orders/{id}
func (h *Handler) GetSalesOrder(w http.ResponseWriter, r *http.Request) {
	snap, err := h.FS.Collection(colSO).Doc(r.PathValue("id")).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "sales order tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapToMap(snap))
}

// CreateSalesOrder: POST /api/sales-orders — status draft.
func (h *Handler) CreateSalesOrder(w http.ResponseWriter, r *http.Request) {
	var in soInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	d, msg, err := h.buildSO(r.Context(), &in, s)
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
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"], d["createdByEmail"] = now, now, u.UID, name, u.Email
	ref, _, err := h.insertSO(r.Context(), d, in.OrderDate)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateSalesOrder: PUT /api/sales-orders/{id} — hanya SO lama/draft/revision/rejected dan belum punya DO/invoice. Nomor tidak berubah.
func (h *Handler) UpdateSalesOrder(w http.ResponseWriter, r *http.Request) {
	var in soInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colSO, "sales order tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if !inStrs([]string{"", "draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "SO berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	if msg, err := h.hasSODependents(r.Context(), ref.ID, true); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg+"; SO tidak dapat diubah")
		return
	}
	s, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	d, msg, err := h.buildSO(r.Context(), &in, s)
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
	ups := make([]firestore.Update, 0, len(d)+5)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))},
		firestore.Update{Path: "updatedAt", Value: time.Now()}, firestore.Update{Path: "updatedBy", Value: u.UID},
		firestore.Update{Path: "checks", Value: firestore.Delete})
	if err := h.txUpdateIf(r.Context(), ref, []string{"", "draft", "revision", "rejected"}, ups); writeTxError(w, err, "sales order tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteSalesOrder: DELETE /api/sales-orders/{id} — SO lama/draft/dibatalkan tanpa DO atau invoice.
func (h *Handler) DeleteSalesOrder(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colSO, "sales order tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"", "draft", "cancelled"}, st) {
		writeError(w, http.StatusConflict, "SO berstatus \""+st+"\" tidak dapat dihapus; batalkan terlebih dahulu")
		return
	}
	if msg, err := h.hasSODependents(r.Context(), ref.ID, true); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg+"; SO tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* ------------------------- pemeriksaan & approval SO ------------------------- */

type soCheckResult struct {
	Reasons   []string
	Tier      string
	Warnings  []string
	Shortages []any
	Credit    map[string]any
	Block     string
}

func (c *soCheckResult) block(msg string) {
	if c.Block != "" {
		c.Block += "; "
	}
	c.Block += msg
}

// quotationCovers: harga SO sama dengan quotation yang sudah disetujui/disepakati (tidak perlu approval harga ulang).
func (h *Handler) quotationCovers(ctx context.Context, so map[string]any) bool {
	qid := strField(so, "quotationId")
	if badID(qid) {
		return false
	}
	snap, err := h.FS.Collection(colQuotations).Doc(qid).Get(ctx)
	if err != nil {
		return false
	}
	prices := map[string]float64{}
	for _, it := range anyList(snap.Data()["items"]) {
		prices[strField(it, "productId")] = toFloat(it["price"])
	}
	for _, it := range anyList(so["items"]) {
		p, ok := prices[strField(it, "productId")]
		if !ok || math.Abs(p-toFloat(it["price"])) > 0.005 {
			return false
		}
	}
	return true
}

// checkSO menjalankan pemeriksaan harga, stok, batas kredit, dan tanggal pengiriman.
func (h *Handler) checkSO(ctx context.Context, soID string, so, cust map[string]any, s salesSettings) (*soCheckResult, error) {
	res := &soCheckResult{Reasons: []string{}, Warnings: []string{}, Shortages: []any{}}
	items := anyList(so["items"])
	total := toFloat(so["total"])
	if dd := strField(so, "deliveryDate"); dd != "" && dd < ymd(todayWIB()) {
		res.block("tanggal pengiriman " + dd + " sudah lewat")
	}
	if need, tier := flagsOf(so); need && !h.quotationCovers(ctx, so) {
		f, _ := so["pricingFlags"].(map[string]any)
		for _, r := range strList(f["reasons"]) {
			res.Reasons = append(res.Reasons, "Harga/diskon: "+r)
		}
		res.Tier = raiseTier(res.Tier, tier)
	}
	if s.StockMode != "off" {
		reserved, err := h.reservedByProduct(ctx, soID)
		if err != nil {
			return nil, err
		}
		prods, err := h.idMap(ctx, "products")
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			pid := strField(it, "productId")
			avail := toFloat(prods[pid]["stock"]) - reserved[pid]
			if q := toFloat(it["qty"]); q > avail {
				res.Shortages = append(res.Shortages, map[string]any{"productId": pid, "name": strField(it, "name"), "qty": q, "available": math.Max(avail, 0)})
			}
		}
		if n := len(res.Shortages); n > 0 {
			first, _ := res.Shortages[0].(map[string]any)
			msg := fmt.Sprintf("stok tersedia (setelah alokasi SO lain) tidak mencukupi untuk %d produk, mis. %s", n, strField(first, "name"))
			if s.StockMode == "block" {
				res.block(msg)
			} else {
				res.Warnings = append(res.Warnings, msg)
			}
		}
	}
	limit := toFloat(cust["creditLimit"])
	if limit > 0 {
		ar, open, err := h.creditExposure(ctx, strField(so, "customerId"), soID)
		if err != nil {
			return nil, err
		}
		exposure := fmtMoney2(ar + open + total)
		over := exposure > limit+0.005
		res.Credit = map[string]any{"limit": limit, "outstanding": ar, "openOrders": open, "thisOrder": total, "exposure": exposure, "over": over}
		if over {
			msg := fmt.Sprintf("batas kredit %s terlampaui (eksposur %s)", fmtRp(limit), fmtRp(exposure))
			switch s.CreditMode {
			case "block":
				res.block(msg)
			case "warn":
				res.Warnings = append(res.Warnings, msg)
			default:
				res.Reasons = append(res.Reasons, "Kredit: "+msg)
				res.Tier = raiseTier(res.Tier, "admin")
			}
		}
	} else {
		res.Credit = map[string]any{"limit": 0.0, "over": false}
	}
	if s.SOApprovalThreshold > 0 && total >= s.SOApprovalThreshold {
		res.Reasons = append(res.Reasons, "Nilai SO "+fmtRp(total)+" mencapai ambang approval "+fmtRp(s.SOApprovalThreshold))
		res.Tier = raiseTier(res.Tier, "manager")
	}
	return res, nil
}

// SubmitSalesOrder: POST /api/sales-orders/{id}/submit — periksa stok, kredit, harga, tanggal; approval bila dibutuhkan.
func (h *Handler) SubmitSalesOrder(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colSO, "sales order tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "SO berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	cust, msg, err := h.loadCustomer(r.Context(), strField(d, "customerId"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if !custUsable(cust) {
		writeError(w, http.StatusConflict, "customer berstatus \""+strField(cust, "status")+"\" tidak dapat dipakai untuk transaksi")
		return
	}
	s, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	res, err := h.checkSO(r.Context(), ref.ID, d, cust, s)
	if err != nil {
		serverError(w, err)
		return
	}
	if res.Block != "" {
		writeError(w, http.StatusConflict, "SO tidak dapat diajukan: "+res.Block)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	checks := map[string]any{
		"at": time.Now(), "warnings": res.Warnings, "shortages": res.Shortages, "credit": res.Credit, "reasons": res.Reasons,
	}
	var ups []firestore.Update
	if len(res.Reasons) > 0 {
		ups, err = h.beginApproval(r.Context(), dtSO, d, u, name, toFloat(d["total"]), approvalExtra(res.Tier))
		if err != nil {
			serverError(w, err)
			return
		}
	} else {
		now := time.Now()
		ups = []firestore.Update{
			{Path: "status", Value: "approved"}, {Path: "approvedAt", Value: now}, {Path: "priceLocked", Value: true}, {Path: "autoApproved", Value: true},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "approve", st, "approved", "Otomatis: memenuhi kebijakan harga, stok, dan kredit"))},
			{Path: "submittedAt", Value: now}, {Path: "updatedAt", Value: now},
		}
	}
	ups = append(ups, firestore.Update{Path: "checks", Value: checks})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "sales order tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CheckSalesOrder: GET /api/sales-orders/{id}/check — pratinjau hasil pemeriksaan tanpa mengubah SO.
func (h *Handler) CheckSalesOrder(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colSO, "sales order tidak ditemukan")
	if !ok {
		return
	}
	cust, msg, err := h.loadCustomer(r.Context(), strField(d, "customerId"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	s, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	res, err := h.checkSO(r.Context(), ref.ID, d, cust, s)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"block": res.Block, "reasons": res.Reasons, "tier": res.Tier, "warnings": res.Warnings, "shortages": res.Shortages, "credit": res.Credit,
	})
}

// CancelSalesOrder: POST /api/sales-orders/{id}/cancel {note} — selama belum ada DO/invoice.
func (h *Handler) CancelSalesOrder(w http.ResponseWriter, r *http.Request) {
	if msg, err := h.hasSODependents(r.Context(), r.PathValue("id"), false); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg+"; SO tidak dapat dibatalkan")
		return
	}
	ref, _, ok := h.sdTransition(w, r, colSO, "sales order tidak ditemukan", []string{"draft", "revision", "rejected", "pending_approval", "approved"}, "cancelled", "cancel", true, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
