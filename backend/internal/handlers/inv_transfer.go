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

// Stock Transfer antar-gudang (3.2).
// status: draft -> (pending_approval) -> approved -> in_transit -> received ; rejected | revision | cancelled
// received + discrepancyStatus: none | open | resolved (selisih/kerusakan diinvestigasi lalu diselesaikan).

type trLineIn struct {
	ProductID string   `json:"productId"`
	FromBinID string   `json:"fromBinId"`
	ToBinID   string   `json:"toBinId"`
	LotNo     string   `json:"lotNo"`
	Qty       float64  `json:"qty"`
	SerialNos []string `json:"serialNos"`
	Note      string   `json:"note"`
}

type transferInput struct {
	FromWarehouseID string     `json:"fromWarehouseId"`
	ToWarehouseID   string     `json:"toWarehouseId"`
	NeededDate      string     `json:"neededDate"`
	Notes           string     `json:"notes"`
	Items           []trLineIn `json:"items"`
}

func (in *transferInput) validate() string {
	t := strings.TrimSpace
	in.FromWarehouseID, in.ToWarehouseID, in.NeededDate, in.Notes = t(in.FromWarehouseID), t(in.ToWarehouseID), t(in.NeededDate), t(in.Notes)
	switch {
	case badID(in.FromWarehouseID) || badID(in.ToWarehouseID):
		return "gudang asal dan tujuan wajib dipilih"
	case in.FromWarehouseID == in.ToWarehouseID:
		return "gudang asal dan tujuan harus berbeda (gunakan pindah bin untuk perpindahan dalam satu gudang)"
	case len(in.Notes) > 500:
		return "catatan maksimal 500 karakter"
	case len(in.Items) == 0 || len(in.Items) > 60:
		return "isi 1-60 baris barang"
	case !okDate(in.NeededDate):
		return "tanggal dibutuhkan harus YYYY-MM-DD"
	}
	for i := range in.Items {
		it := &in.Items[i]
		it.ProductID, it.FromBinID, it.ToBinID, it.LotNo, it.Note = t(it.ProductID), t(it.FromBinID), t(it.ToBinID), t(it.LotNo), t(it.Note)
		if badID(it.ProductID) || !isWhole(it.Qty) || it.Qty <= 0 || len(it.Note) > 200 || len(it.SerialNos) > 200 {
			return fmt.Sprintf("baris #%d: material, qty (bilangan bulat > 0), dan catatan (maks 200) harus valid", i+1)
		}
	}
	return ""
}

func (h *Handler) buildTransfer(ctx context.Context, in *transferInput) (map[string]any, string, error) {
	whs, err := h.idMap(ctx, colWarehouses)
	if err != nil {
		return nil, "", err
	}
	from, to := whs[in.FromWarehouseID], whs[in.ToWarehouseID]
	if from == nil || to == nil {
		return nil, "gudang asal/tujuan tidak ditemukan", nil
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
	costs := map[string]*costState{}
	items := make([]any, 0, len(in.Items))
	est := 0.0
	for i, it := range in.Items {
		p, ok := prods[it.ProductID]
		if !ok {
			return nil, fmt.Sprintf("baris #%d: material tidak ditemukan", i+1), nil
		}
		if msg, err := h.validateLocation(ctx, lc, in.FromWarehouseID, it.FromBinID, "", 0); err != nil {
			return nil, "", err
		} else if msg != "" {
			return nil, fmt.Sprintf("baris #%d (asal): %s", i+1, msg), nil
		}
		if msg, err := h.validateLocation(ctx, lc, in.ToWarehouseID, it.ToBinID, strField(p, "productType"), 0); err != nil {
			return nil, "", err
		} else if msg != "" {
			return nil, fmt.Sprintf("baris #%d (tujuan): %s", i+1, msg), nil
		}
		cs := costs[it.ProductID]
		if cs == nil {
			if cs, err = h.productCostState(ctx, it.ProductID, s.ValuationMethod == "fifo"); err != nil {
				return nil, "", err
			}
			costs[it.ProductID] = cs
		}
		est += it.Qty * cs.avg()
		sn := make([]any, len(it.SerialNos))
		for j, x := range it.SerialNos {
			sn[j] = strings.TrimSpace(x)
		}
		items = append(items, map[string]any{
			"productId": it.ProductID, "name": strField(p, "name"), "sku": strField(p, "sku"), "productType": strField(p, "productType"),
			"fromBinId": it.FromBinID, "fromBinCode": strField(bins[it.FromBinID], "code"), "toBinId": it.ToBinID, "toBinCode": strField(bins[it.ToBinID], "code"),
			"lotNo": it.LotNo, "serialNos": sn, "qty": int64(it.Qty), "note": it.Note,
		})
	}
	return map[string]any{
		"name": "Transfer " + strField(from, "name") + " → " + strField(to, "name"),
		"fromWarehouseId": in.FromWarehouseID, "fromWarehouseName": strField(from, "name"),
		"toWarehouseId": in.ToWarehouseID, "toWarehouseName": strField(to, "name"),
		"neededDate": in.NeededDate, "notes": in.Notes, "items": items, "estimatedValue": round2(est),
	}, "", nil
}

// ListTransfers: GET /api/stock-transfers
func (h *Handler) ListTransfers(w http.ResponseWriter, r *http.Request) { h.listCol(w, r, colTransfers, nil) }

// GetTransfer: GET /api/stock-transfers/{id}
func (h *Handler) GetTransfer(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colTransfers, "transfer tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateTransfer: POST /api/stock-transfers — permintaan transfer (draft).
func (h *Handler) CreateTransfer(w http.ResponseWriter, r *http.Request) {
	var in transferInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	d, msg, err := h.buildTransfer(r.Context(), &in)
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
	d["status"], d["discrepancyStatus"] = "draft", "none"
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	period := todayWIB().Format("200601")
	ref, _, err := h.createNumbered(r.Context(), colTransfers, "trf_"+period, "TRF", period, "transferNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateTransfer: PUT /api/stock-transfers/{id} — draft/revision.
func (h *Handler) UpdateTransfer(w http.ResponseWriter, r *http.Request) {
	var in transferInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colTransfers, "transfer tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "transfer berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	d, msg, err := h.buildTransfer(r.Context(), &in)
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
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "transfer tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteTransfer: DELETE /api/stock-transfers/{id}
func (h *Handler) DeleteTransfer(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colTransfers, "transfer tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected", "cancelled"}, st) {
		writeError(w, http.StatusConflict, "transfer berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CancelTransfer: POST /api/stock-transfers/{id}/cancel {note} — sebelum barang dikirim.
func (h *Handler) CancelTransfer(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colTransfers, "transfer tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "pending_approval", "approved"}, st) {
		writeError(w, http.StatusConflict, "transfer berstatus \""+st+"\" tidak dapat dibatalkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "transfer tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitTransfer: POST /api/stock-transfers/{id}/submit — cek ketersediaan stok & validitas lokasi; approval bila di atas ambang.
func (h *Handler) SubmitTransfer(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colTransfers, "transfer tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "transfer berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	bals, err := h.docsWhere(r.Context(), colBalances, "warehouseId", strField(d, "fromWarehouseId"))
	if err != nil {
		serverError(w, err)
		return
	}
	have := map[string]float64{}
	for _, b := range bals {
		have[balID(strField(b, "warehouseId"), strField(b, "binId"), strField(b, "productId"), strField(b, "lotNo"))] = toFloat(b["qty"])
	}
	need := map[string]float64{}
	for i, it := range anyList(d["items"]) {
		k := balID(strField(d, "fromWarehouseId"), strField(it, "fromBinId"), strField(it, "productId"), strField(it, "lotNo"))
		need[k] += toFloat(it["qty"])
		if need[k] > have[k] {
			writeError(w, http.StatusConflict, fmt.Sprintf("baris #%d: stok %s di gudang asal tidak mencukupi (tersedia %v, diminta %v)", i+1, strField(it, "name"), have[k], need[k]))
			return
		}
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	value := toFloat(d["estimatedValue"])
	var ups []firestore.Update
	if s.ApprovalThreshold > 0 && value >= s.ApprovalThreshold {
		if ups, err = h.beginApproval(r.Context(), dtTransfer, d, u, name, value, ""); err != nil {
			serverError(w, err)
			return
		}
	} else {
		now := time.Now()
		ups = []firestore.Update{
			{Path: "status", Value: "approved"}, {Path: "approvedAt", Value: now}, {Path: "submittedAt", Value: now},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "submit", st, "approved", "disetujui otomatis (di bawah ambang approval)"))},
			{Path: "updatedAt", Value: now},
		}
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision"}, ups); writeTxError(w, err, "transfer tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DispatchTransfer: POST /api/stock-transfers/{id}/dispatch {note} — gudang asal mengeluarkan barang; stok berstatus in transit.
func (h *Handler) DispatchTransfer(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, false)
	if !ok {
		return
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colTransfers).Doc(r.PathValue("id"))
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if st := strField(d, "status"); st != "approved" {
			return uerr(http.StatusConflict, "hanya transfer yang sudah disetujui yang dapat dikirim (status: "+st+")")
		}
		items := anyList(d["items"])
		moves := make([]invMove, 0, len(items))
		for _, it := range items {
			moves = append(moves, invMove{
				ProductID: strField(it, "productId"), WarehouseID: strField(d, "fromWarehouseId"), BinID: strField(it, "fromBinId"), LotNo: strField(it, "lotNo"),
				Serials: strList(it["serialNos"]), SerialStatus: "in_transit", Qty: -toFloat(it["qty"]), AffectsTotal: false, Type: "transfer_out",
				Reason: "transfer", RefType: "transfer", RefID: ref.ID, RefNumber: strField(d, "transferNumber"), Date: ymd(todayWIB()),
			})
		}
		res, err := h.postMoves(ctx, tx, moves, u, name, s)
		if err != nil {
			return err
		}
		total := 0.0
		out := make([]any, len(items))
		for i, it := range items {
			out[i] = mergeMaps(it, map[string]any{"sentQty": toFloat(it["qty"]), "unitCost": round2(res[i].UnitCost), "value": res[i].Value})
			total += res[i].Value
		}
		now := time.Now()
		return tx.Update(ref, []firestore.Update{
			{Path: "status", Value: "in_transit"}, {Path: "items", Value: out}, {Path: "totalValue", Value: round2(total)},
			{Path: "dispatchedAt", Value: now}, {Path: "dispatchedByName", Value: name},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "dispatch", "approved", "in_transit", note))},
			{Path: "updatedAt", Value: now},
		})
	})
	if writeTxError(w, err, "transfer tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

type trReceiveLine struct {
	Index        int      `json:"index"`
	ReceivedQty  float64  `json:"receivedQty"`
	DamagedQty   float64  `json:"damagedQty"`
	ToBinID      string   `json:"toBinId"`
	SerialNos    []string `json:"serialNos"` // serial yang diterima dalam kondisi baik
	Note         string   `json:"note"`
}

// ReceiveTransfer: POST /api/stock-transfers/{id}/receive {items:[{index, receivedQty, damagedQty, toBinId, serialNos, note}], note}
// Stok tujuan bertambah sebesar jumlah baik yang benar-benar diterima; selisih/kerusakan dicatat sebagai discrepancy.
func (h *Handler) ReceiveTransfer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []trReceiveLine `json:"items"`
		Note  string          `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "catatan maksimal 500 karakter")
		return
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	prods, err := h.idMap(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colTransfers).Doc(r.PathValue("id"))
	lc := newInvLoc()
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if st := strField(d, "status"); st != "in_transit" {
			return uerr(http.StatusConflict, "hanya transfer yang sedang dalam perjalanan yang dapat diterima (status: "+st+")")
		}
		items := anyList(d["items"])
		byIdx := map[int]trReceiveLine{}
		for _, l := range in.Items {
			if l.Index < 0 || l.Index >= len(items) {
				return uerr(400, "baris penerimaan tidak valid")
			}
			byIdx[l.Index] = l
		}
		var moves []invMove
		out := make([]any, len(items))
		hasDisc := false
		for i, it := range items {
			l, given := byIdx[i]
			sent := toFloat(it["sentQty"])
			if !given {
				l = trReceiveLine{Index: i, ReceivedQty: sent, SerialNos: strList(it["serialNos"])}
			}
			if !isWhole(l.ReceivedQty) || !isWhole(l.DamagedQty) || l.ReceivedQty < 0 || l.DamagedQty < 0 {
				return uerr(400, fmt.Sprintf("%s: qty diterima/rusak harus bilangan bulat 0 atau lebih", strField(it, "name")))
			}
			if l.ReceivedQty > sent {
				return uerr(400, fmt.Sprintf("%s: qty diterima (%v) melebihi qty dikirim (%v)", strField(it, "name"), l.ReceivedQty, sent))
			}
			if l.DamagedQty > l.ReceivedQty {
				return uerr(400, fmt.Sprintf("%s: qty rusak melebihi qty diterima", strField(it, "name")))
			}
			accepted := l.ReceivedQty - l.DamagedQty
			disc := sent - accepted
			bin := strings.TrimSpace(l.ToBinID)
			if bin == "" {
				bin = strField(it, "toBinId")
			}
			if accepted > 0 {
				if msg, err := h.validateLocation(ctx, lc, strField(d, "toWarehouseId"), bin, strField(prods[strField(it, "productId")], "productType"), accepted); err != nil {
					return err
				} else if msg != "" {
					return uerr(400, fmt.Sprintf("%s: %s", strField(it, "name"), msg))
				}
				moves = append(moves, invMove{
					ProductID: strField(it, "productId"), WarehouseID: strField(d, "toWarehouseId"), BinID: bin, LotNo: strField(it, "lotNo"),
					Serials: l.SerialNos, SerialStatus: "in_stock", Qty: accepted, UnitCost: toFloat(it["unitCost"]), AffectsTotal: false,
					Type: "transfer_in", Reason: "transfer", RefType: "transfer", RefID: ref.ID, RefNumber: strField(d, "transferNumber"), Date: ymd(todayWIB()),
				})
			}
			pending := []any{}
			if disc > 0 {
				hasDisc = true
				got := map[string]bool{}
				for _, sn := range l.SerialNos {
					got[strings.TrimSpace(sn)] = true
				}
				for _, sn := range strList(it["serialNos"]) {
					if !got[sn] {
						pending = append(pending, sn)
					}
				}
			}
			out[i] = mergeMaps(it, map[string]any{
				"receivedQty": l.ReceivedQty, "damagedQty": l.DamagedQty, "acceptedQty": accepted, "shortageQty": sent - l.ReceivedQty,
				"discrepancyQty": disc, "receiveBinId": bin, "receiveNote": strings.TrimSpace(l.Note), "pendingSerials": pending,
			})
		}
		if len(moves) > 0 {
			if _, err := h.postMoves(ctx, tx, moves, u, name, s); err != nil {
				return err
			}
		}
		ds := "none"
		if hasDisc {
			ds = "open"
		}
		now := time.Now()
		return tx.Update(ref, []firestore.Update{
			{Path: "status", Value: "received"}, {Path: "items", Value: out}, {Path: "discrepancyStatus", Value: ds},
			{Path: "receivedAt", Value: now}, {Path: "receivedByName", Value: name}, {Path: "receiveNote", Value: in.Note},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "receive", "in_transit", "received", in.Note))},
			{Path: "updatedAt", Value: now},
		})
	})
	if writeTxError(w, err, "transfer tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ResolveTransferDiscrepancy: POST /api/stock-transfers/{id}/resolve {action: write_off|return_to_source, note, binId?}
func (h *Handler) ResolveTransferDiscrepancy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
		Note   string `json:"note"`
		BinID  string `json:"binId"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if (in.Action != "write_off" && in.Action != "return_to_source") || in.Note == "" || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "tindakan harus write_off atau return_to_source, dan hasil investigasi wajib diisi (maks 500 karakter)")
		return
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colTransfers).Doc(r.PathValue("id"))
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if strField(d, "status") != "received" || strField(d, "discrepancyStatus") != "open" {
			return uerr(http.StatusConflict, "tidak ada selisih terbuka pada transfer ini")
		}
		var moves []invMove
		for _, it := range anyList(d["items"]) {
			dq := toFloat(it["discrepancyQty"])
			if dq <= 0 {
				continue
			}
			base := invMove{
				ProductID: strField(it, "productId"), LotNo: strField(it, "lotNo"), Serials: strList(it["pendingSerials"]), Qty: dq,
				RefType: "transfer", RefID: ref.ID, RefNumber: strField(d, "transferNumber"), Date: ymd(todayWIB()), UnitCost: toFloat(it["unitCost"]),
			}
			if in.Action == "write_off" {
				base.WarehouseID, base.BinID = strField(d, "fromWarehouseId"), strField(it, "fromBinId")
				base.Qty, base.AffectsTotal, base.NoBalance, base.Type, base.Reason, base.SerialStatus = -dq, true, true, "transfer_loss", "selisih transfer (dihapuskan)", "scrapped"
			} else {
				bin := strings.TrimSpace(in.BinID)
				if bin == "" {
					bin = strField(it, "fromBinId")
				}
				base.WarehouseID, base.BinID = strField(d, "fromWarehouseId"), bin
				base.AffectsTotal, base.Type, base.Reason, base.SerialStatus = false, "transfer_return", "barang dikembalikan ke gudang asal", "in_stock"
			}
			moves = append(moves, base)
		}
		if len(moves) == 0 {
			return uerr(http.StatusConflict, "tidak ada selisih yang perlu diselesaikan")
		}
		res, err := h.postMoves(ctx, tx, moves, u, name, s)
		if err != nil {
			return err
		}
		value := 0.0
		for _, x := range res {
			value += x.Value
		}
		upd := []firestore.Update{
			{Path: "discrepancyStatus", Value: "resolved"},
			{Path: "resolution", Value: map[string]any{"action": in.Action, "note": in.Note, "value": round2(value), "by": name, "at": time.Now()}},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "resolve", "received", "received", in.Action+": "+in.Note))},
			{Path: "updatedAt", Value: time.Now()},
		}
		if in.Action == "write_off" {
			upd = append(upd, firestore.Update{Path: "journal", Value: invJournal("loss", value)})
		}
		return tx.Update(ref, upd)
	})
	if writeTxError(w, err, "transfer tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// InTransitReport: GET /api/inventory/in-transit — stok dalam perjalanan antar-gudang.
func (h *Handler) InTransitReport(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colTransfers)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	out := []map[string]any{}
	for _, t := range list {
		st := strField(t, "status")
		open := st == "received" && strField(t, "discrepancyStatus") == "open"
		if st != "in_transit" && !open {
			continue
		}
		qty, val := 0.0, 0.0
		for _, it := range anyList(t["items"]) {
			q := toFloat(it["sentQty"])
			if open {
				q = toFloat(it["discrepancyQty"])
			}
			qty += q
			val += q * toFloat(it["unitCost"])
		}
		since := ""
		if at, ok := t["dispatchedAt"].(time.Time); ok {
			since = wibDate(at)
		}
		age, _ := dayDiff(since, today)
		out = append(out, map[string]any{
			"id": strField(t, "id"), "transferNumber": strField(t, "transferNumber"), "from": strField(t, "fromWarehouseName"), "to": strField(t, "toWarehouseName"),
			"status": st, "discrepancyOpen": open, "qty": qty, "value": round2(val), "dispatchedDate": since, "ageDays": age, "neededDate": strField(t, "neededDate"),
		})
	}
	sort.Slice(out, func(i, j int) bool { return toInt(out[i]["ageDays"]) > toInt(out[j]["ageDays"]) })
	writeJSON(w, http.StatusOK, out)
}
