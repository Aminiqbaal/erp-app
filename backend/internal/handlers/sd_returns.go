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

// 4.6 Return & Sales Credit Note.
// Retur: draft -> pending_approval -> approved -> received -> completed ; rejected | revision | cancelled.
//   - kind "goods": barang kembali; gudang menerima & memutuskan tiap baris: sellable (stok bertambah), quarantine (ditahan,
//     diputuskan kemudian lewat resolve), reject (tidak diterima, tanpa kredit).
//   - kind "claim": koreksi nilai tanpa barang kembali (langsung ke credit note setelah disetujui).
// Credit note: draft -> (pending_approval) -> approved -> issued (jurnal + pengurangan piutang) ; rejected | cancelled.

var returnReasons = []string{"damaged", "wrong_item", "quality", "not_ordered", "other"}

type returnItemInput struct {
	SOLine int     `json:"soLine"`
	Qty    float64 `json:"qty"`
	Reason string  `json:"reason"`
}

type returnInput struct {
	SOID       string            `json:"soId"`
	InvoiceID  string            `json:"invoiceId"`
	Kind       string            `json:"kind"` // goods | claim
	ReasonCode string            `json:"reasonCode"`
	ReasonNote string            `json:"reasonNote"`
	ReturnDate string            `json:"returnDate"`
	Items      []returnItemInput `json:"items"`
}

// returnedByLine: qty per baris SO yang sudah/ sedang diretur oleh retur lain.
func (h *Handler) returnedByLine(ctx context.Context, soID, excludeID string) (map[int]float64, error) {
	list, err := h.docsWhere(ctx, colSReturns, "soId", soID)
	if err != nil {
		return nil, err
	}
	out := map[int]float64{}
	for _, d := range list {
		if strField(d, "id") == excludeID {
			continue
		}
		st := strField(d, "status")
		for _, it := range anyList(d["items"]) {
			switch st {
			case "pending_approval", "approved":
				out[int(toInt(it["soLine"]))] += toFloat(it["qty"])
			case "received", "completed":
				if strField(d, "kind") == "claim" {
					out[int(toInt(it["soLine"]))] += toFloat(it["qty"])
				} else {
					out[int(toInt(it["soLine"]))] += toFloat(it["acceptedQty"])
				}
			}
		}
	}
	return out, nil
}

func (h *Handler) buildReturn(ctx context.Context, in *returnInput, excludeID string, s salesSettings) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.SOID, in.InvoiceID, in.Kind, in.ReasonCode, in.ReasonNote, in.ReturnDate = t(in.SOID), t(in.InvoiceID), t(in.Kind), t(in.ReasonCode), t(in.ReasonNote), t(in.ReturnDate)
	if in.Kind == "" {
		in.Kind = "goods"
	}
	if in.ReturnDate == "" {
		in.ReturnDate = ymd(todayWIB())
	}
	switch {
	case badID(in.SOID):
		return nil, "pilih Sales Order asal barang", nil
	case !inStrs([]string{"goods", "claim"}, in.Kind):
		return nil, "jenis harus goods (retur barang) atau claim (koreksi nilai)", nil
	case !inStrs(returnReasons, in.ReasonCode):
		return nil, "alasan retur tidak valid", nil
	case in.ReasonNote == "" || len(in.ReasonNote) > 500:
		return nil, "keterangan alasan wajib diisi (maks 500 karakter)", nil
	case !okDate(in.ReturnDate) || in.ReturnDate > ymd(todayWIB()):
		return nil, "tanggal pengajuan tidak valid atau di masa depan", nil
	case len(in.Items) == 0 || len(in.Items) > 100:
		return nil, "pilih 1-100 baris yang diretur", nil
	}
	soSnap, err := h.FS.Collection(colSO).Doc(in.SOID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "Sales Order tidak ditemukan", nil
		}
		return nil, "", err
	}
	so := soSnap.Data()
	soItems := anyList(so["items"])
	invNo, invDate := "", ""
	if in.InvoiceID != "" {
		if badID(in.InvoiceID) {
			return nil, "invoice tidak valid", nil
		}
		is, err := h.FS.Collection(colARInvoices).Doc(in.InvoiceID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "invoice tidak ditemukan", nil
			}
			return nil, "", err
		}
		inv := is.Data()
		if strField(inv, "soId") != in.SOID || inStrs([]string{"draft", "cancelled"}, strField(inv, "status")) {
			return nil, "invoice harus milik SO ini dan sudah terbit", nil
		}
		invNo, invDate = strField(inv, "invoiceNumber"), strField(inv, "invoiceDate")
	}
	already, err := h.returnedByLine(ctx, in.SOID, excludeID)
	if err != nil {
		return nil, "", err
	}
	items := make([]any, 0, len(in.Items))
	seen := map[int]bool{}
	total := 0.0
	for i, it := range in.Items {
		n := i + 1
		if it.SOLine < 0 || it.SOLine >= len(soItems) || seen[it.SOLine] {
			return nil, fmt.Sprintf("baris #%d: baris SO tidak valid atau terduplikasi", n), nil
		}
		seen[it.SOLine] = true
		s0 := soItems[it.SOLine]
		sent := toFloat(s0["delivered"])
		if sent == 0 && strField(so, "status") == "" {
			sent = toFloat(s0["qty"]) // SO lama tanpa pencatatan pengiriman
		}
		rest := sent - already[it.SOLine]
		if !isWhole(it.Qty) || it.Qty <= 0 || it.Qty > rest {
			return nil, fmt.Sprintf("baris #%d (%s): qty retur harus bilangan bulat 1..%v (terkirim dikurangi retur lain)", n, strField(s0, "name"), rest), nil
		}
		reason := t(it.Reason)
		if len(reason) > 200 {
			return nil, fmt.Sprintf("baris #%d: alasan maksimal 200 karakter", n), nil
		}
		amt := round2(it.Qty * toFloat(s0["price"]))
		total += amt
		items = append(items, map[string]any{
			"soLine": int64(it.SOLine), "productId": strField(s0, "productId"), "name": strField(s0, "name"), "sku": strField(s0, "sku"),
			"qty": int64(it.Qty), "price": toFloat(s0["price"]), "amount": amt, "reason": reason,
			"receivedQty": int64(0), "acceptedQty": int64(0), "heldQty": int64(0), "disposition": "",
		})
	}
	// periode klaim: sejak pengiriman terakhir (atau tanggal invoice/SO bila tidak ada DO)
	basis := ""
	dos, err := h.docsWhere(ctx, colDO, "soId", in.SOID)
	if err != nil {
		return nil, "", err
	}
	for _, d := range dos {
		if st := strField(d, "status"); (st == "shipped" || st == "delivered") && strField(d, "shippedDate") > basis {
			basis = strField(d, "shippedDate")
		}
	}
	if basis == "" {
		basis = firstNonEmpty(invDate, strField(so, "orderDate"))
	}
	deadline := addDays(basis, s.ReturnWindowDays)
	outside := deadline != "" && in.ReturnDate > deadline
	return map[string]any{
		"kind": in.Kind, "reasonCode": in.ReasonCode, "reasonNote": in.ReasonNote, "returnDate": in.ReturnDate,
		"soId": in.SOID, "soNumber": strField(so, "soNumber"), "invoiceId": in.InvoiceID, "invoiceNumber": invNo,
		"customerId": strField(so, "customerId"), "customerName": strField(so, "customerName"),
		"items": items, "totalValue": round2(total),
		"policy": map[string]any{"windowDays": int64(s.ReturnWindowDays), "basisDate": basis, "deadline": deadline, "outsideWindow": outside},
	}, "", nil
}

// ListReturns: GET /api/sales-returns
func (h *Handler) ListReturns(w http.ResponseWriter, r *http.Request) { h.listCol(w, r, colSReturns, nil) }

// GetReturn: GET /api/sales-returns/{id}
func (h *Handler) GetReturn(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colSReturns, "retur tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateReturn: POST /api/sales-returns — nomor RT-YYYYMM-0001.
func (h *Handler) CreateReturn(w http.ResponseWriter, r *http.Request) {
	var in returnInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	d, msg, err := h.buildReturn(r.Context(), &in, "", s)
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
	period := strings.ReplaceAll(periodOf(in.ReturnDate), "-", "")
	ref, _, err := h.createNumbered(r.Context(), colSReturns, "rt_"+period, "RT", period, "returnNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateReturn: PUT /api/sales-returns/{id} — draft/revision/rejected.
func (h *Handler) UpdateReturn(w http.ResponseWriter, r *http.Request) {
	var in returnInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colSReturns, "retur tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "retur berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	s, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	d, msg, err := h.buildReturn(r.Context(), &in, ref.ID, s)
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
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "retur tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteReturn: DELETE /api/sales-returns/{id}
func (h *Handler) DeleteReturn(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colSReturns, "retur tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "cancelled" {
		writeError(w, http.StatusConflict, "hanya retur draft/dibatalkan yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SubmitReturn: POST /api/sales-returns/{id}/submit — cek ulang kebijakan; selalu melalui approval (di luar periode klaim: + Admin).
func (h *Handler) SubmitReturn(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colSReturns, "retur tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "retur berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	s, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	in := returnInput{SOID: strField(d, "soId"), InvoiceID: strField(d, "invoiceId"), Kind: strField(d, "kind"), ReasonCode: strField(d, "reasonCode"), ReasonNote: strField(d, "reasonNote"), ReturnDate: strField(d, "returnDate")}
	for _, it := range anyList(d["items"]) {
		in.Items = append(in.Items, returnItemInput{SOLine: int(toInt(it["soLine"])), Qty: toFloat(it["qty"]), Reason: strField(it, "reason")})
	}
	nd, msg, err := h.buildReturn(r.Context(), &in, ref.ID, s)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	extra := ""
	pol, _ := nd["policy"].(map[string]any)
	if pol["outsideWindow"] == true {
		extra = "admin"
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups, err := h.beginApproval(r.Context(), dtSReturn, d, u, name, toFloat(nd["totalValue"]), extra)
	if err != nil {
		serverError(w, err)
		return
	}
	ups = append(ups, firestore.Update{Path: "policy", Value: nd["policy"]}, firestore.Update{Path: "items", Value: nd["items"]}, firestore.Update{Path: "totalValue", Value: nd["totalValue"]})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "retur tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelReturn: POST /api/sales-returns/{id}/cancel {note}
func (h *Handler) CancelReturn(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colSReturns, "retur tidak ditemukan", []string{"draft", "revision", "rejected", "pending_approval", "approved"}, "cancelled", "cancel", true, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

type returnLineIn struct {
	SOLine      int      `json:"soLine"`
	ReceivedQty float64  `json:"receivedQty"`
	Disposition string   `json:"disposition"` // sellable | quarantine | reject
	BinID       string   `json:"binId"`
	LotNo       string   `json:"lotNo"`
	SerialNos   []string `json:"serialNos"`
	Note        string   `json:"note"`
}

func cleanSerials(in []string) []string {
	out := []string{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func stockInMove(d map[string]any, it map[string]any, qty float64, wh string, l returnLineIn, ref *firestore.DocumentRef, reason string) invMove {
	no := strField(d, "returnNumber")
	return invMove{
		ProductID: strField(it, "productId"), WarehouseID: wh, BinID: strings.TrimSpace(l.BinID), LotNo: strings.TrimSpace(l.LotNo), Serials: cleanSerials(l.SerialNos),
		SerialStatus: "in_stock", Qty: qty, CostFromAvg: true, AffectsTotal: true, Type: "stock_in", Reason: reason, Partner: strField(d, "customerName"),
		RefType: "sales_return", RefID: ref.ID, RefNumber: strField(d, "soNumber") + " / " + no, Date: ymd(todayWIB()),
	}
}

func (h *Handler) checkWarehouse(ctx context.Context, id string) (map[string]any, string, error) {
	if badID(id) {
		return nil, "pilih gudang penerima", nil
	}
	snap, err := h.FS.Collection(colWarehouses).Doc(id).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "gudang tidak ditemukan", nil
		}
		return nil, "", err
	}
	if snap.Data()["active"] == false {
		return nil, "gudang tidak aktif", nil
	}
	return snap.Data(), "", nil
}

// ReceiveReturn: POST /api/sales-returns/{id}/receive {warehouseId, note, lines[]} — gudang menerima & memutuskan disposisi.
func (h *Handler) ReceiveReturn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WarehouseID string         `json:"warehouseId"`
		Note        string         `json:"note"`
		Lines       []returnLineIn `json:"lines"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 300 {
		writeError(w, http.StatusBadRequest, "catatan maksimal 300 karakter")
		return
	}
	wh, msg, err := h.checkWarehouse(r.Context(), strings.TrimSpace(in.WarehouseID))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	byLine := map[int]returnLineIn{}
	for _, l := range in.Lines {
		if _, dup := byLine[l.SOLine]; dup {
			writeError(w, http.StatusBadRequest, "baris retur terduplikasi pada penerimaan")
			return
		}
		byLine[l.SOLine] = l
	}
	is, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colSReturns).Doc(r.PathValue("id"))
	var soID string
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if st := strField(d, "status"); st != "approved" || strField(d, "kind") != "goods" {
			return uerr(http.StatusConflict, "penerimaan hanya untuk retur barang yang sudah disetujui (status: "+strField(d, "status")+")")
		}
		soID = strField(d, "soId")
		items := anyList(d["items"])
		var moves []invMove
		var owner []int
		received := 0.0
		for i, it := range items {
			l := byLine[int(toInt(it["soLine"]))]
			q := l.ReceivedQty
			if q == 0 {
				it["disposition"], it["receivedQty"], it["acceptedQty"], it["heldQty"] = "none", int64(0), int64(0), int64(0)
				continue
			}
			if !isWhole(q) || q < 0 || q > toFloat(it["qty"]) {
				return uerr(http.StatusBadRequest, fmt.Sprintf("%s: qty diterima harus bilangan bulat 0..%v", strField(it, "name"), toFloat(it["qty"])))
			}
			if !inStrs([]string{"sellable", "quarantine", "reject"}, l.Disposition) {
				return uerr(http.StatusBadRequest, strField(it, "name")+": pilih disposisi (layak jual / karantina / tolak)")
			}
			received += q
			it["receivedQty"], it["disposition"], it["inspectNote"] = int64(q), l.Disposition, strings.TrimSpace(l.Note)
			switch l.Disposition {
			case "sellable":
				it["acceptedQty"], it["heldQty"] = int64(q), int64(0)
				moves = append(moves, stockInMove(d, it, q, in.WarehouseID, l, ref, "Retur penjualan "+strField(d, "returnNumber")))
				owner = append(owner, i)
			case "quarantine":
				it["acceptedQty"], it["heldQty"] = int64(q), int64(q)
			default:
				it["acceptedQty"], it["heldQty"] = int64(0), int64(0)
			}
		}
		if received == 0 {
			return uerr(http.StatusBadRequest, "isi minimal satu baris dengan qty diterima")
		}
		if len(moves) > 0 {
			res, err := h.postMoves(ctx, tx, moves, u, name, is)
			if err != nil {
				return err
			}
			for j, o := range owner {
				items[o]["stockValue"] = res[j].Value
			}
		}
		out := make([]any, len(items))
		for i, it := range items {
			out[i] = it
		}
		now := time.Now()
		return tx.Update(ref, []firestore.Update{
			{Path: "status", Value: "received"}, {Path: "items", Value: out}, {Path: "warehouseId", Value: in.WarehouseID}, {Path: "warehouseName", Value: strField(wh, "name")},
			{Path: "receivedAt", Value: now}, {Path: "receivedByName", Value: name},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "receive", "approved", "received", in.Note))}, {Path: "updatedAt", Value: now},
		})
	})
	if writeTxError(w, err, "retur tidak ditemukan") {
		return
	}
	h.refreshSO(r.Context(), soID)
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ResolveReturn: POST /api/sales-returns/{id}/resolve {soLine, decision: sellable|reject, binId, lotNo, serialNos, note} — barang karantina.
func (h *Handler) ResolveReturn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SOLine    int      `json:"soLine"`
		Decision  string   `json:"decision"`
		BinID     string   `json:"binId"`
		LotNo     string   `json:"lotNo"`
		SerialNos []string `json:"serialNos"`
		Note      string   `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if !inStrs([]string{"sellable", "reject"}, in.Decision) || in.Note == "" || len(in.Note) > 300 {
		writeError(w, http.StatusBadRequest, "keputusan harus sellable/reject dan catatan inspeksi wajib diisi (maks 300 karakter)")
		return
	}
	is, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colSReturns).Doc(r.PathValue("id"))
	var soID string
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if strField(d, "status") != "received" {
			return uerr(http.StatusConflict, "retur belum/ sudah tidak dalam status diterima")
		}
		soID = strField(d, "soId")
		items := anyList(d["items"])
		idx := -1
		for i, it := range items {
			if int(toInt(it["soLine"])) == in.SOLine && toFloat(it["heldQty"]) > 0 {
				idx = i
			}
		}
		if idx < 0 {
			return uerr(http.StatusBadRequest, "tidak ada barang karantina pada baris tersebut")
		}
		it := items[idx]
		held := toFloat(it["heldQty"])
		if in.Decision == "sellable" {
			l := returnLineIn{BinID: in.BinID, LotNo: in.LotNo, SerialNos: in.SerialNos}
			m := stockInMove(d, it, held, strField(d, "warehouseId"), l, ref, "Retur penjualan (lolos karantina) "+strField(d, "returnNumber"))
			res, err := h.postMoves(ctx, tx, []invMove{m}, u, name, is)
			if err != nil {
				return err
			}
			it["stockValue"] = toFloat(it["stockValue"]) + res[0].Value
		} else {
			it["acceptedQty"] = int64(toFloat(it["acceptedQty"]) - held)
		}
		it["heldQty"], it["resolveNote"], it["disposition"] = int64(0), in.Note, map[bool]string{true: "sellable", false: "reject"}[in.Decision == "sellable"]
		out := make([]any, len(items))
		for i, x := range items {
			out[i] = x
		}
		return tx.Update(ref, []firestore.Update{
			{Path: "items", Value: out},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "resolve", "received", "received", strField(it, "name")+": "+in.Decision+" — "+in.Note))},
			{Path: "updatedAt", Value: time.Now()},
		})
	})
	if writeTxError(w, err, "retur tidak ditemukan") {
		return
	}
	h.refreshSO(r.Context(), soID)
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ------------------------------- credit note ------------------------------- */

type cnItemInput struct {
	Description string  `json:"description"`
	Qty         float64 `json:"qty"`
	Price       float64 `json:"price"`
}

type cnInput struct {
	Type      string        `json:"type"` // return | price_correction | other
	InvoiceID string        `json:"invoiceId"`
	ReturnID  string        `json:"returnId"`
	Date      string        `json:"date"`
	Reason    string        `json:"reason"`
	Items     []cnItemInput `json:"items"`
}

// cnCommitted: total credit note aktif (belum batal/ditolak) pada sebuah invoice.
func (h *Handler) cnCommitted(ctx context.Context, invID, excludeID string) (float64, error) {
	list, err := h.docsWhere(ctx, colCreditNotes, "invoiceId", invID)
	if err != nil {
		return 0, err
	}
	sum := 0.0
	for _, c := range list {
		if strField(c, "id") == excludeID || inStrs([]string{"cancelled", "rejected"}, strField(c, "status")) {
			continue
		}
		sum += toFloat(c["total"])
	}
	return sum, nil
}

func (h *Handler) buildCreditNote(ctx context.Context, in *cnInput, excludeID string) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.Type, in.InvoiceID, in.ReturnID, in.Date, in.Reason = t(in.Type), t(in.InvoiceID), t(in.ReturnID), t(in.Date), t(in.Reason)
	if in.Type == "" {
		in.Type = "other"
	}
	if in.Date == "" {
		in.Date = ymd(todayWIB())
	}
	var ret map[string]any
	if in.ReturnID != "" {
		if badID(in.ReturnID) {
			return nil, "retur tidak valid", nil
		}
		rs, err := h.FS.Collection(colSReturns).Doc(in.ReturnID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "retur tidak ditemukan", nil
			}
			return nil, "", err
		}
		ret = rs.Data()
		in.Type = "return"
		okStatus := (strField(ret, "kind") == "goods" && strField(ret, "status") == "received") || (strField(ret, "kind") == "claim" && strField(ret, "status") == "approved")
		if !okStatus {
			return nil, "credit note dari retur hanya setelah barang diterima (retur barang) atau klaim disetujui (klaim nilai)", nil
		}
		for _, it := range anyList(ret["items"]) {
			if toFloat(it["heldQty"]) > 0 {
				return nil, "masih ada barang karantina pada retur; putuskan terlebih dahulu", nil
			}
		}
		if in.InvoiceID == "" {
			in.InvoiceID = strField(ret, "invoiceId")
		}
		others, err := h.docsWhere(ctx, colCreditNotes, "returnId", in.ReturnID)
		if err != nil {
			return nil, "", err
		}
		for _, c := range others {
			if strField(c, "id") != excludeID && !inStrs([]string{"cancelled", "rejected"}, strField(c, "status")) {
				return nil, "retur ini sudah memiliki credit note " + strField(c, "cnNumber"), nil
			}
		}
	}
	switch {
	case !inStrs([]string{"return", "price_correction", "other"}, in.Type):
		return nil, "jenis credit note tidak valid", nil
	case badID(in.InvoiceID):
		return nil, "pilih invoice yang dikoreksi", nil
	case !okDate(in.Date) || in.Date > ymd(todayWIB()):
		return nil, "tanggal credit note tidak valid atau di masa depan", nil
	case ret == nil && (in.Reason == "" || len(in.Reason) > 500):
		return nil, "alasan wajib diisi (maks 500 karakter)", nil
	}
	is, err := h.FS.Collection(colARInvoices).Doc(in.InvoiceID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "invoice tidak ditemukan", nil
		}
		return nil, "", err
	}
	inv := is.Data()
	if !inStrs([]string{"issued", "partial", "paid"}, strField(inv, "status")) {
		return nil, "credit note hanya untuk invoice yang sudah terbit (status: " + strField(inv, "status") + ")", nil
	}
	if ret != nil && strField(ret, "soId") != strField(inv, "soId") {
		return nil, "invoice dan retur harus berasal dari SO yang sama", nil
	}
	lines := []any{}
	subtotal := 0.0
	if ret != nil {
		if in.Reason == "" {
			in.Reason = strField(ret, "reasonNote")
		}
		for _, it := range anyList(ret["items"]) {
			q := toFloat(it["acceptedQty"])
			if strField(ret, "kind") == "claim" {
				q = toFloat(it["qty"])
			}
			if q <= 0 {
				continue
			}
			amt := round2(q * toFloat(it["price"]))
			subtotal += amt
			lines = append(lines, map[string]any{"description": strField(it, "name"), "productId": strField(it, "productId"), "soLine": toInt(it["soLine"]), "qty": q, "price": toFloat(it["price"]), "amount": amt})
		}
		if len(lines) == 0 {
			return nil, "tidak ada barang yang layak dikreditkan pada retur ini", nil
		}
	} else {
		if len(in.Items) == 0 || len(in.Items) > 50 {
			return nil, "isi 1-50 baris koreksi", nil
		}
		for i, it := range in.Items {
			desc := t(it.Description)
			if desc == "" || len(desc) > 200 || !isWhole(it.Qty) || it.Qty <= 0 || !validMoney(it.Price) || it.Price <= 0 {
				return nil, fmt.Sprintf("baris #%d: uraian wajib (maks 200), qty bilangan bulat > 0, harga > 0", i+1), nil
			}
			amt := round2(it.Qty * it.Price)
			subtotal += amt
			lines = append(lines, map[string]any{"description": desc, "qty": it.Qty, "price": it.Price, "amount": amt})
		}
	}
	taxPct := toFloat(inv["taxPercent"])
	subtotal = fmtMoney2(subtotal)
	tax := fmtMoney2(subtotal * taxPct / 100)
	total := fmtMoney2(subtotal + tax)
	committed, err := h.cnCommitted(ctx, in.InvoiceID, excludeID)
	if err != nil {
		return nil, "", err
	}
	if total+committed > toFloat(inv["total"])+0.005 {
		return nil, fmt.Sprintf("total credit note (%s) melebihi sisa nilai invoice yang dapat dikreditkan (%s)", fmtRp(total), fmtRp(toFloat(inv["total"])-committed)), nil
	}
	d := map[string]any{
		"type": in.Type, "date": in.Date, "reason": in.Reason, "invoiceId": in.InvoiceID, "invoiceNumber": strField(inv, "invoiceNumber"),
		"soId": strField(inv, "soId"), "soNumber": strField(inv, "soNumber"), "customerId": strField(inv, "customerId"), "customerName": strField(inv, "customerName"),
		"customerNpwp": strField(inv, "customerNpwp"), "items": lines, "subtotal": subtotal, "taxPercent": taxPct, "taxAmount": tax, "total": total,
		"returnId": in.ReturnID,
	}
	if ret != nil {
		d["returnNumber"] = strField(ret, "returnNumber")
	} else {
		d["returnNumber"] = ""
	}
	return d, "", nil
}

// ListCreditNotes: GET /api/credit-notes
func (h *Handler) ListCreditNotes(w http.ResponseWriter, r *http.Request) {
	h.listCol(w, r, colCreditNotes, nil)
}

// GetCreditNote: GET /api/credit-notes/{id}
func (h *Handler) GetCreditNote(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCreditNotes, "credit note tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateCreditNote: POST /api/credit-notes — nomor CN-YYYYMM-0001.
func (h *Handler) CreateCreditNote(w http.ResponseWriter, r *http.Request) {
	var in cnInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildCreditNote(r.Context(), &in, "")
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
	period := strings.ReplaceAll(periodOf(in.Date), "-", "")
	ref, _, err := h.createNumbered(r.Context(), colCreditNotes, "cn_"+period, "CN", period, "cnNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateCreditNote: PUT /api/credit-notes/{id} — draft/revision/rejected.
func (h *Handler) UpdateCreditNote(w http.ResponseWriter, r *http.Request) {
	var in cnInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colCreditNotes, "credit note tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "credit note berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	d, msg, err := h.buildCreditNote(r.Context(), &in, ref.ID)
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
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "credit note tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteCreditNote: DELETE /api/credit-notes/{id}
func (h *Handler) DeleteCreditNote(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCreditNotes, "credit note tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "cancelled" {
		writeError(w, http.StatusConflict, "hanya credit note draft/dibatalkan yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SubmitCreditNote: POST /api/credit-notes/{id}/submit — di bawah ambang langsung approved; selain itu approval.
func (h *Handler) SubmitCreditNote(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCreditNotes, "credit note tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "credit note berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	in := cnInput{Type: strField(d, "type"), InvoiceID: strField(d, "invoiceId"), ReturnID: strField(d, "returnId"), Date: strField(d, "date"), Reason: strField(d, "reason")}
	for _, it := range anyList(d["items"]) {
		in.Items = append(in.Items, cnItemInput{Description: strField(it, "description"), Qty: toFloat(it["qty"]), Price: toFloat(it["price"])})
	}
	if _, msg, err := h.buildCreditNote(r.Context(), &in, ref.ID); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	s, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	var ups []firestore.Update
	if toFloat(d["total"]) >= s.CreditNoteApprovalThreshold && s.CreditNoteApprovalThreshold > 0 {
		ups, err = h.beginApproval(r.Context(), dtCreditNote, d, u, name, toFloat(d["total"]), "")
		if err != nil {
			serverError(w, err)
			return
		}
	} else {
		now := time.Now()
		ups = []firestore.Update{
			{Path: "status", Value: "approved"}, {Path: "approvedAt", Value: now},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "approve", st, "approved", "Otomatis: di bawah ambang approval"))}, {Path: "updatedAt", Value: now},
		}
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "credit note tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelCreditNote: POST /api/credit-notes/{id}/cancel {note}
func (h *Handler) CancelCreditNote(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colCreditNotes, "credit note tidak ditemukan", []string{"draft", "revision", "rejected", "pending_approval", "approved"}, "cancelled", "cancel", true, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// IssueCreditNote: POST /api/credit-notes/{id}/issue — menerbitkan: piutang invoice berkurang (selebihnya menjadi saldo kredit pelanggan) + jurnal.
func (h *Handler) IssueCreditNote(w http.ResponseWriter, r *http.Request) {
	if _, ok := noteFromBody(w, r, false); !ok {
		return
	}
	ref := h.FS.Collection(colCreditNotes).Doc(r.PathValue("id"))
	snap, err := ref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "credit note tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	cn := snap.Data()
	closed, err := h.closedPeriods(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if closed[periodOf(strField(cn, "date"))] {
		writeError(w, http.StatusBadRequest, "periode "+periodOf(strField(cn, "date"))+" sudah ditutup")
		return
	}
	fs, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	invRef := h.FS.Collection(colARInvoices).Doc(strField(cn, "invoiceId"))
	var applied, credit float64
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		cs, err := tx.Get(ref)
		if err != nil {
			return err
		}
		c := cs.Data()
		if strField(c, "status") != "approved" {
			return uerr(http.StatusConflict, "credit note berstatus \""+strField(c, "status")+"\" tidak dapat diterbitkan (harus disetujui)")
		}
		is, err := tx.Get(invRef)
		if err != nil {
			if isNotFound(err) {
				return uerr(http.StatusConflict, "invoice tidak ditemukan")
			}
			return err
		}
		inv := is.Data()
		st := strField(inv, "status")
		if st != "issued" && st != "partial" && st != "paid" {
			return uerr(http.StatusConflict, "invoice berstatus \""+st+"\" tidak dapat dikreditkan")
		}
		total := toFloat(c["total"])
		out := toFloat(inv["outstanding"])
		applied = fmtMoney2(minFloat(total, out))
		credit = fmtMoney2(total - applied)
		rest := fmtMoney2(out - applied)
		newSt := st
		if applied > 0 {
			newSt = "partial"
			if rest <= 0.005 {
				rest, newSt = 0, "paid"
			}
		}
		cnList := anyList(inv["creditNotes"])
		cnList = append(cnList, map[string]any{"cnId": ref.ID, "cnNumber": strField(c, "cnNumber"), "amount": total, "applied": applied, "credit": credit, "date": strField(c, "date")})
		now := time.Now()
		if err := tx.Update(invRef, []firestore.Update{
			{Path: "outstanding", Value: rest}, {Path: "status", Value: newSt}, {Path: "creditNotes", Value: toAnyList(cnList)},
			{Path: "history", Value: appendHist(inv, histEntry(u, name, "credit_note", st, newSt, strField(c, "cnNumber")+" "+fmtRp(total)))}, {Path: "updatedAt", Value: now},
		}); err != nil {
			return err
		}
		return tx.Update(ref, []firestore.Update{
			{Path: "status", Value: "issued"}, {Path: "issuedAt", Value: now}, {Path: "appliedToInvoice", Value: applied}, {Path: "customerCredit", Value: credit},
			{Path: "history", Value: appendHist(c, histEntry(u, name, "issue", "approved", "issued", ""))}, {Path: "updatedAt", Value: now},
		})
	})
	if writeTxError(w, err, "credit note tidak ditemukan") {
		return
	}
	no := strField(cn, "cnNumber")
	subtotal, tax, total := toFloat(cn["subtotal"]), toFloat(cn["taxAmount"]), toFloat(cn["total"])
	lines := []jLine{{Account: fs.SalesAccount, Debit: subtotal}}
	if tax > 0 {
		lines = append(lines, jLine{Account: fs.VATOutAccount, Debit: tax})
	}
	if applied > 0 {
		lines = append(lines, jLine{Account: fs.ARAccount, Credit: applied})
	}
	if credit > 0.004 {
		lines = append(lines, jLine{Account: fs.CustomerCreditAccount, Credit: credit})
	}
	warn := ""
	if jn, jid, jerr := h.postJournal(r.Context(), u, name, &journalSpec{
		Date: strField(cn, "date"), Type: "auto", Description: "Credit note penjualan " + no + " — " + strField(cn, "customerName"), Lines: lines,
		SourceType: "credit_note", SourceID: ref.ID, SourceKey: "credit_note:" + ref.ID, SourceNumber: no,
	}); jerr != nil {
		if !isAlreadyExists(jerr) {
			warn = "jurnal gagal diposting: " + jerr.Error()
		}
	} else {
		_, _ = ref.Update(r.Context(), []firestore.Update{{Path: "journalId", Value: jid}, {Path: "journalNumber", Value: jn}})
	}
	if tax > 0 {
		_ = h.recordTaxEntry(r.Context(), u, name, taxEntrySpec{
			Kind: "output", DocType: "credit_note", DocID: ref.ID, DocNumber: no, Date: strField(cn, "date"), PartnerName: strField(cn, "customerName"),
			PartnerNPWP: strField(cn, "customerNpwp"), Base: -subtotal, Rate: toFloat(cn["taxPercent"]), Amount: -tax,
		})
	}
	_ = total
	if rid := strField(cn, "returnId"); rid != "" && !badID(rid) {
		rref := h.FS.Collection(colSReturns).Doc(rid)
		if rs, err := rref.Get(r.Context()); err == nil {
			_, _ = rref.Update(r.Context(), []firestore.Update{
				{Path: "status", Value: "completed"}, {Path: "creditNoteId", Value: ref.ID}, {Path: "creditNoteNumber", Value: no},
				{Path: "history", Value: appendHist(rs.Data(), histEntry(u, name, "complete", strField(rs.Data(), "status"), "completed", "Credit note "+no))}, {Path: "updatedAt", Value: time.Now()},
			})
		}
	}
	h.refreshSO(r.Context(), strField(cn, "soId"))
	snap, err = ref.Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	out := snapToMap(snap)
	if warn != "" {
		out["warning"] = warn
	}
	writeJSON(w, http.StatusOK, out)
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
