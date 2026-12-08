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

// Stock In & Stock Out (3.1).
// status: draft -> (pending_approval) -> posted ; rejected | revision | cancelled
// Penerimaan PO dicatat lewat Goods Receipt (stok masuk sebagai "belum dialokasikan"), lalu ditempatkan dengan putaway.

var stockInReasons = []string{"purchase_direct", "sales_return", "production", "opening", "other"}
var stockOutReasons = []string{"sales", "usage", "purchase_return", "damaged", "sample", "other"}

type stockLineIn struct {
	ProductID  string   `json:"productId"`
	BinID      string   `json:"binId"`
	Qty        float64  `json:"qty"`
	UnitCost   float64  `json:"unitCost"`
	LotNo      string   `json:"lotNo"`
	MfgDate    string   `json:"mfgDate"`
	ExpiryDate string   `json:"expiryDate"`
	SerialNos  []string `json:"serialNos"`
	Note       string   `json:"note"`
}

type stockDocInput struct {
	Type           string        `json:"type"` // in | out
	WarehouseID    string        `json:"warehouseId"`
	Reason         string        `json:"reason"`
	RefType        string        `json:"refType"` // manual | so | other
	RefID          string        `json:"refId"`
	RefNumber      string        `json:"refNumber"`
	Partner        string        `json:"partner"`
	DocDate        string        `json:"docDate"`
	AdditionalCost float64       `json:"additionalCost"`
	Notes          string        `json:"notes"`
	Items          []stockLineIn `json:"items"`
}

func (in *stockDocInput) validate() string {
	t := strings.TrimSpace
	in.WarehouseID, in.RefID, in.RefNumber, in.Partner, in.Notes, in.DocDate = t(in.WarehouseID), t(in.RefID), t(in.RefNumber), t(in.Partner), t(in.Notes), t(in.DocDate)
	if in.RefType == "" {
		in.RefType = "manual"
	}
	if in.DocDate == "" {
		in.DocDate = ymd(todayWIB())
	}
	reasons := stockInReasons
	if in.Type == "out" {
		reasons = stockOutReasons
	}
	switch {
	case in.Type != "in" && in.Type != "out":
		return "jenis transaksi harus in atau out"
	case !inStrs(reasons, in.Reason):
		return "alasan transaksi tidak valid untuk jenis ini"
	case in.RefType == "po" || in.RefType == "gr":
		return "penerimaan dari PO dicatat melalui Goods Receipt; gunakan menu Penempatan (putaway) untuk mengalokasikannya ke bin"
	case in.RefType != "manual" && in.RefType != "so" && in.RefType != "other":
		return "jenis referensi harus manual, so, atau other"
	case in.RefType == "so" && badID(in.RefID):
		return "pilih Sales Order sebagai dokumen sumber"
	case in.RefType != "so" && (in.RefNumber == "" || len(in.RefNumber) > 100):
		return "nomor referensi dokumen wajib diisi (maks 100 karakter)"
	case len(in.Partner) > 150 || len(in.Notes) > 500:
		return "pihak terkait maks 150 dan catatan maks 500 karakter"
	case !validMoney(in.AdditionalCost) || (in.Type == "out" && in.AdditionalCost != 0):
		return "biaya tambahan hanya untuk penerimaan dan harus berupa angka valid"
	case len(in.Items) == 0 || len(in.Items) > 60:
		return "isi 1-60 baris barang"
	}
	d, ok := parseDay(in.DocDate)
	if !ok || d.After(todayWIB()) {
		return "tanggal transaksi tidak valid atau di masa depan"
	}
	for i := range in.Items {
		it := &in.Items[i]
		it.ProductID, it.BinID, it.LotNo, it.Note = t(it.ProductID), t(it.BinID), t(it.LotNo), t(it.Note)
		n := i + 1
		switch {
		case badID(it.ProductID):
			return fmt.Sprintf("baris #%d: pilih material", n)
		case !isWhole(it.Qty) || it.Qty <= 0:
			return fmt.Sprintf("baris #%d: qty harus bilangan bulat lebih dari 0", n)
		case !validMoney(it.UnitCost) || len(it.Note) > 200:
			return fmt.Sprintf("baris #%d: harga satuan valid dan catatan maks 200 karakter", n)
		case !okDate(it.MfgDate) || !okDate(it.ExpiryDate):
			return fmt.Sprintf("baris #%d: tanggal produksi/kedaluwarsa harus YYYY-MM-DD", n)
		case it.MfgDate != "" && it.ExpiryDate != "" && it.ExpiryDate < it.MfgDate:
			return fmt.Sprintf("baris #%d: kedaluwarsa tidak boleh sebelum tanggal produksi", n)
		case len(it.SerialNos) > 200:
			return fmt.Sprintf("baris #%d: maksimal 200 serial", n)
		}
	}
	return ""
}

// buildStockDoc memvalidasi master & lokasi lalu menyusun field dokumen.
func (h *Handler) buildStockDoc(ctx context.Context, in *stockDocInput) (map[string]any, string, error) {
	partner, soNumber := in.Partner, in.RefNumber
	if in.RefType == "so" {
		snap, err := h.FS.Collection("sales_orders").Doc(in.RefID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "sales order tidak ditemukan", nil
			}
			return nil, "", err
		}
		soNumber = strField(snap.Data(), "soNumber")
		if partner == "" {
			partner = strField(snap.Data(), "customerName")
		}
	}
	wh, err := h.FS.Collection(colWarehouses).Doc(in.WarehouseID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "gudang tidak ditemukan", nil
		}
		return nil, "", err
	}
	prods, err := h.idMap(ctx, "products")
	if err != nil {
		return nil, "", err
	}
	bins, err := h.idMap(ctx, colBins)
	if err != nil {
		return nil, "", err
	}
	s, err := h.loadInvSettings(ctx)
	if err != nil {
		return nil, "", err
	}
	lc := newInvLoc()
	items := make([]any, 0, len(in.Items))
	est := 0.0
	costs := map[string]*costState{}
	for i, it := range in.Items {
		p, ok := prods[it.ProductID]
		if !ok {
			return nil, fmt.Sprintf("baris #%d: material tidak ditemukan", i+1), nil
		}
		inb := 0.0
		if in.Type == "in" {
			inb = it.Qty
		}
		if msg, err := h.validateLocation(ctx, lc, in.WarehouseID, it.BinID, strField(p, "productType"), inb); err != nil {
			return nil, "", err
		} else if msg != "" {
			return nil, fmt.Sprintf("baris #%d: %s", i+1, msg), nil
		}
		unit := it.UnitCost
		if in.Type == "out" || unit == 0 {
			cs := costs[it.ProductID]
			if cs == nil {
				if cs, err = h.productCostState(ctx, it.ProductID, s.ValuationMethod == "fifo"); err != nil {
					return nil, "", err
				}
				costs[it.ProductID] = cs
			}
			if in.Type == "out" {
				unit = cs.avg()
			} else if unit == 0 {
				unit = cs.avg()
			}
		}
		est += it.Qty * unit
		sn := make([]any, len(it.SerialNos))
		for j, x := range it.SerialNos {
			sn[j] = strings.TrimSpace(x)
		}
		items = append(items, map[string]any{
			"productId": it.ProductID, "name": strField(p, "name"), "sku": strField(p, "sku"), "productType": strField(p, "productType"),
			"binId": it.BinID, "binCode": strField(bins[it.BinID], "code"), "lotNo": it.LotNo, "mfgDate": it.MfgDate, "expiryDate": it.ExpiryDate,
			"serialNos": sn, "qty": int64(it.Qty), "unitCost": it.UnitCost, "note": it.Note,
		})
	}
	title := "Stock In"
	if in.Type == "out" {
		title = "Stock Out"
	}
	return map[string]any{
		"name": title + " — " + strField(wh.Data(), "name"), "type": in.Type, "warehouseId": in.WarehouseID, "warehouseName": strField(wh.Data(), "name"),
		"reason": in.Reason, "refType": in.RefType, "refId": in.RefID, "refNumber": soNumber, "partner": partner, "docDate": in.DocDate,
		"additionalCost": in.AdditionalCost, "notes": in.Notes, "items": items, "estimatedValue": round2(est),
	}, "", nil
}

// ListStockDocs: GET /api/stock-docs
func (h *Handler) ListStockDocs(w http.ResponseWriter, r *http.Request) { h.listCol(w, r, colStockDocs, nil) }

// GetStockDoc: GET /api/stock-docs/{id}
func (h *Handler) GetStockDoc(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colStockDocs, "transaksi stok tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateStockDoc: POST /api/stock-docs — draft; nomor SIN/SOUT-YYYYMM-0001.
func (h *Handler) CreateStockDoc(w http.ResponseWriter, r *http.Request) {
	var in stockDocInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	d, msg, err := h.buildStockDoc(r.Context(), &in)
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
	prefix, period := "SIN", todayWIB().Format("200601")
	if in.Type == "out" {
		prefix = "SOUT"
	}
	ref, _, err := h.createNumbered(r.Context(), colStockDocs, strings.ToLower(prefix)+"_"+period, prefix, period, "docNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateStockDoc: PUT /api/stock-docs/{id} — draft/revision.
func (h *Handler) UpdateStockDoc(w http.ResponseWriter, r *http.Request) {
	var in stockDocInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colStockDocs, "transaksi stok tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "transaksi berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	if strField(old, "type") != in.Type {
		writeError(w, http.StatusBadRequest, "jenis transaksi tidak dapat diubah")
		return
	}
	d, msg, err := h.buildStockDoc(r.Context(), &in)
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
	ups = append(ups,
		firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))},
		firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "transaksi stok tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteStockDoc: DELETE /api/stock-docs/{id}
func (h *Handler) DeleteStockDoc(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colStockDocs, "transaksi stok tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected", "cancelled"}, st) {
		writeError(w, http.StatusConflict, "transaksi berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CancelStockDoc: POST /api/stock-docs/{id}/cancel {note}
func (h *Handler) CancelStockDoc(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colStockDocs, "transaksi stok tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "pending_approval"}, st) {
		writeError(w, http.StatusConflict, "transaksi berstatus \""+st+"\" tidak dapat dibatalkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "transaksi stok tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// postStockDoc memposting dokumen stok (di dalam transaksi). Mengembalikan update untuk dokumen
// (tanpa status/approval/history/updatedAt).
func (h *Handler) postStockDoc(ctx context.Context, tx *firestore.Transaction, ref *firestore.DocumentRef, d map[string]any, u *middleware.User) ([]firestore.Update, error) {
	s, err := h.loadInvSettings(ctx)
	if err != nil {
		return nil, err
	}
	name, _ := h.userIdentity(ctx, u)
	isOut := strField(d, "type") == "out"
	items := anyList(d["items"])
	// alokasi biaya tambahan (freight) ke harga pokok penerimaan
	extra := toFloat(d["additionalCost"])
	alloc := make([]float64, len(items))
	if !isOut && extra > 0 && s.AllocateFreight {
		base, totalQty := 0.0, 0.0
		for _, it := range items {
			base += toFloat(it["qty"]) * toFloat(it["unitCost"])
			totalQty += toFloat(it["qty"])
		}
		for i, it := range items {
			if base > 0 {
				alloc[i] = extra * toFloat(it["qty"]) * toFloat(it["unitCost"]) / base
			} else if totalQty > 0 {
				alloc[i] = extra * toFloat(it["qty"]) / totalQty
			}
		}
	}
	moves := make([]invMove, 0, len(items))
	for i, it := range items {
		q := toFloat(it["qty"])
		m := invMove{
			ProductID: strField(it, "productId"), WarehouseID: strField(d, "warehouseId"), BinID: strField(it, "binId"), LotNo: strField(it, "lotNo"),
			Serials: strList(it["serialNos"]), AffectsTotal: true, Reason: strField(d, "reason"), Partner: strField(d, "partner"),
			RefType: strField(d, "refType"), RefID: strField(d, "refId"), RefNumber: strField(d, "refNumber") + " / " + strField(d, "docNumber"), Date: strField(d, "docDate"),
			Lot: invLotInfo{MfgDate: strField(it, "mfgDate"), ExpiryDate: strField(it, "expiryDate"), Supplier: strField(d, "partner")},
		}
		if isOut {
			m.Qty, m.Type, m.SerialStatus = -q, "stock_out", "issued"
		} else {
			m.Qty, m.Type, m.SerialStatus = q, "stock_in", "in_stock"
			m.UnitCost = toFloat(it["unitCost"]) + alloc[i]/q
			m.CostFromAvg = toFloat(it["unitCost"]) == 0 && extra == 0
		}
		moves = append(moves, m)
	}
	res, err := h.postMoves(ctx, tx, moves, u, name, s)
	if err != nil {
		return nil, err
	}
	total := 0.0
	out := make([]any, len(items))
	for i, it := range items {
		nit := mergeMaps(it, map[string]any{"finalUnitCost": round2(res[i].UnitCost), "value": res[i].Value})
		out[i] = nit
		total += res[i].Value
	}
	kind := "receipt"
	if isOut {
		kind = "cogs"
	}
	return []firestore.Update{
		{Path: "items", Value: out}, {Path: "totalValue", Value: round2(total)}, {Path: "journal", Value: invJournal(kind, total)},
		{Path: "postedAt", Value: time.Now()}, {Path: "postedByName", Value: name},
	}, nil
}

// SubmitStockDoc: POST /api/stock-docs/{id}/submit — langsung diposting bila di bawah ambang approval.
func (h *Handler) SubmitStockDoc(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colStockDocs, "transaksi stok tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "transaksi berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	// validasi ulang lokasi & kecukupan stok (stock out) sebelum diajukan
	prods, err := h.idMap(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	lc := newInvLoc()
	isOut := strField(d, "type") == "out"
	for i, it := range anyList(d["items"]) {
		inb := 0.0
		if !isOut {
			inb = toFloat(it["qty"])
		}
		if msg, err := h.validateLocation(r.Context(), lc, strField(d, "warehouseId"), strField(it, "binId"), strField(prods[strField(it, "productId")], "productType"), inb); err != nil {
			serverError(w, err)
			return
		} else if msg != "" {
			writeError(w, http.StatusConflict, fmt.Sprintf("baris #%d: %s", i+1, msg))
			return
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	value := toFloat(d["estimatedValue"])
	if s.ApprovalThreshold > 0 && value >= s.ApprovalThreshold {
		ups, err := h.beginApproval(r.Context(), dtStockDoc, d, u, name, value, "")
		if err != nil {
			serverError(w, err)
			return
		}
		if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision"}, ups); writeTxError(w, err, "transaksi stok tidak ditemukan") {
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
			return uerr(http.StatusConflict, "status transaksi sudah berubah; muat ulang")
		}
		extra, err := h.postStockDoc(ctx, tx, ref, cur, u)
		if err != nil {
			return err
		}
		now := time.Now()
		ups := []firestore.Update{
			{Path: "status", Value: "posted"}, {Path: "submittedAt", Value: now},
			{Path: "history", Value: appendHist(cur, histEntry(u, name, "post", st, "posted", "diposting otomatis (di bawah ambang approval)"))},
			{Path: "updatedAt", Value: now},
		}
		return tx.Update(ref, append(ups, extra...))
	})
	if writeTxError(w, err, "transaksi stok tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// StockCard: GET /api/inventory/stock-card?productId=&warehouseId=&from=&to= — kartu stok dengan saldo berjalan.
func (h *Handler) StockCard(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	pid, wh, from, to := q.Get("productId"), q.Get("warehouseId"), q.Get("from"), q.Get("to")
	if badID(pid) {
		writeError(w, http.StatusBadRequest, "pilih material")
		return
	}
	for _, d := range []string{from, to} {
		if !okDate(d) {
			writeError(w, http.StatusBadRequest, "format tanggal harus YYYY-MM-DD")
			return
		}
	}
	snap, err := h.FS.Collection("products").Doc(pid).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "produk tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	moves, err := h.docsWhere(r.Context(), colStockMoves, "productId", pid)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.SliceStable(moves, func(i, j int) bool {
		ti, _ := moves[i]["createdAt"].(time.Time)
		tj, _ := moves[j]["createdAt"].(time.Time)
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return toInt(moves[i]["batchIdx"]) < toInt(moves[j]["batchIdx"])
	})
	whs, err := h.idMap(r.Context(), colWarehouses)
	if err != nil {
		serverError(w, err)
		return
	}
	bins, err := h.idMap(r.Context(), colBins)
	if err != nil {
		serverError(w, err)
		return
	}
	opening, run := 0.0, 0.0
	rows := []map[string]any{}
	for _, m := range moves {
		if wh != "" {
			if strField(m, "warehouseId") != wh {
				continue
			}
		} else if m["affectsTotal"] == false {
			continue
		}
		t, _ := m["createdAt"].(time.Time)
		date := strField(m, "date")
		if date == "" {
			date = wibDate(t)
		}
		sq := signedQtyOf(m)
		if from != "" && date < from {
			opening += sq
			run += sq
			continue
		}
		if to != "" && date > to {
			continue
		}
		run += sq
		rows = append(rows, map[string]any{
			"date": date, "at": t, "type": strField(m, "type"), "reason": strField(m, "reason"), "qtyIn": maxF(sq, 0), "qtyOut": maxF(-sq, 0),
			"unitCost": toFloat(m["unitCost"]), "value": toFloat(m["value"]), "warehouse": strField(whs[strField(m, "warehouseId")], "name"),
			"bin": strField(bins[strField(m, "binId")], "code"), "lotNo": strField(m, "lotNo"), "serialNos": m["serialNos"],
			"ref": strField(m, "refNumber"), "partner": strField(m, "partner"), "balance": run, "affectsTotal": m["affectsTotal"] != false,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"productId": pid, "productName": strField(snap.Data(), "name"), "sku": strField(snap.Data(), "sku"), "currentStock": toFloat(snap.Data()["stock"]),
		"opening": opening, "closing": run, "rows": rows, "scope": map[string]any{"warehouseId": wh, "from": from, "to": to},
	})
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
