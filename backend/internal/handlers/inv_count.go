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

// Stock Opname (3.3).
// status: scheduled -> counting -> counted -> reviewed -> pending_approval -> posted ; rejected | revision | cancelled
// Saldo sistem baru berubah saat adjustment diposting setelah disetujui.

var countReasons = []string{"salah_catat", "hilang", "rusak", "kelebihan", "salah_lokasi", "kedaluwarsa", "lainnya"}

type countInput struct {
	Name          string   `json:"name"`
	WarehouseID   string   `json:"warehouseId"`
	BinIDs        []string `json:"binIds"`
	ProductIDs    []string `json:"productIds"`
	ScheduledDate string   `json:"scheduledDate"`
	Notes         string   `json:"notes"`
}

func (in *countInput) validate() string {
	t := strings.TrimSpace
	in.Name, in.WarehouseID, in.ScheduledDate, in.Notes = t(in.Name), t(in.WarehouseID), t(in.ScheduledDate), t(in.Notes)
	switch {
	case in.Name == "" || len(in.Name) > 150:
		return "nama jadwal opname wajib diisi (maks 150 karakter)"
	case badID(in.WarehouseID):
		return "gudang wajib dipilih"
	case len(in.BinIDs) > 100 || len(in.ProductIDs) > 100 || len(in.Notes) > 500:
		return "maksimal 100 bin/produk filter dan catatan 500 karakter"
	}
	if _, ok := parseDay(in.ScheduledDate); !ok {
		return "tanggal jadwal tidak valid (YYYY-MM-DD)"
	}
	for _, id := range append(append([]string{}, in.BinIDs...), in.ProductIDs...) {
		if badID(id) {
			return "filter bin/produk tidak valid"
		}
	}
	return ""
}

func (h *Handler) countFields(ctx context.Context, in *countInput) (map[string]any, string, error) {
	snap, err := h.FS.Collection(colWarehouses).Doc(in.WarehouseID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "gudang tidak ditemukan", nil
		}
		return nil, "", err
	}
	bins := make([]any, len(in.BinIDs))
	for i, x := range in.BinIDs {
		bins[i] = x
	}
	prods := make([]any, len(in.ProductIDs))
	for i, x := range in.ProductIDs {
		prods[i] = x
	}
	return map[string]any{
		"name": in.Name, "warehouseId": in.WarehouseID, "warehouseName": strField(snap.Data(), "name"),
		"binIds": bins, "productIds": prods, "scheduledDate": in.ScheduledDate, "notes": in.Notes,
	}, "", nil
}

// ListCounts: GET /api/stock-counts
func (h *Handler) ListCounts(w http.ResponseWriter, r *http.Request) { h.listCol(w, r, colCounts, nil) }

// GetCount: GET /api/stock-counts/{id}
func (h *Handler) GetCount(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCounts, "stock opname tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateCount: POST /api/stock-counts — jadwal opname.
func (h *Handler) CreateCount(w http.ResponseWriter, r *http.Request) {
	var in countInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	d, msg, err := h.countFields(r.Context(), &in)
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
	d["status"], d["lines"] = "scheduled", []any{}
	d["history"] = []any{histEntry(u, name, "create", "", "scheduled", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	period := todayWIB().Format("200601")
	ref, _, err := h.createNumbered(r.Context(), colCounts, "cnt_"+period, "CNT", period, "countNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateCount: PUT /api/stock-counts/{id} — hanya yang masih terjadwal.
func (h *Handler) UpdateCount(w http.ResponseWriter, r *http.Request) {
	var in countInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colCounts, "stock opname tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(old, "status"); st != "scheduled" {
		writeError(w, http.StatusConflict, "hanya jadwal yang belum dimulai yang dapat diubah")
		return
	}
	d, msg, err := h.countFields(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ups := make([]firestore.Update, 0, len(d)+1)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{"scheduled"}, ups); writeTxError(w, err, "stock opname tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteCount: DELETE /api/stock-counts/{id}
func (h *Handler) DeleteCount(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCounts, "stock opname tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "scheduled" && st != "cancelled" && st != "rejected" {
		writeError(w, http.StatusConflict, "stock opname berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CancelCount: POST /api/stock-counts/{id}/cancel {note}
func (h *Handler) CancelCount(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colCounts, "stock opname tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"scheduled", "counting", "counted", "reviewed", "revision", "pending_approval"}, st) {
		writeError(w, http.StatusConflict, "stock opname berstatus \""+st+"\" tidak dapat dibatalkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "stock opname tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// StartCount: POST /api/stock-counts/{id}/start — membekukan saldo sistem sebagai acuan penghitungan (saldo tidak diubah).
func (h *Handler) StartCount(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCounts, "stock opname tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "scheduled" {
		writeError(w, http.StatusConflict, "opname berstatus \""+st+"\" tidak dapat dimulai")
		return
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	bals, err := h.docsWhere(r.Context(), colBalances, "warehouseId", strField(d, "warehouseId"))
	if err != nil {
		serverError(w, err)
		return
	}
	prods, err := h.idMap(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	bins, err := h.idMap(r.Context(), colBins)
	if err != nil {
		serverError(w, err)
		return
	}
	params, err := h.idMap(r.Context(), colInvParams)
	if err != nil {
		serverError(w, err)
		return
	}
	binSet, prodSet := map[string]bool{}, map[string]bool{}
	for _, x := range strList(d["binIds"]) {
		binSet[x] = true
	}
	for _, x := range strList(d["productIds"]) {
		prodSet[x] = true
	}
	costs := map[string]float64{}
	lines := []any{}
	skippedSerial := map[string]bool{}
	for _, b := range bals {
		q := toFloat(b["qty"])
		pid := strField(b, "productId")
		if q <= 0 || (len(binSet) > 0 && !binSet[strField(b, "binId")]) || (len(prodSet) > 0 && !prodSet[pid]) {
			continue
		}
		if strField(params[pid], "trackingType") == "serial" {
			skippedSerial[strField(prods[pid], "name")] = true
			continue
		}
		uc, seen := costs[pid]
		if !seen {
			cs, err := h.productCostState(r.Context(), pid, s.ValuationMethod == "fifo")
			if err != nil {
				serverError(w, err)
				return
			}
			uc = round2(cs.avg())
			costs[pid] = uc
		}
		lines = append(lines, map[string]any{
			"key": strField(b, "id"), "binId": strField(b, "binId"), "binCode": strField(bins[strField(b, "binId")], "code"),
			"productId": pid, "name": strField(prods[pid], "name"), "sku": strField(prods[pid], "sku"), "lotNo": strField(b, "lotNo"),
			"systemQty": q, "countedQty": nil, "unitCost": uc,
		})
	}
	if len(lines) == 0 {
		writeError(w, http.StatusConflict, "tidak ada saldo stok pada lingkup (gudang/bin/material) yang dipilih")
		return
	}
	if len(lines) > 400 {
		writeError(w, http.StatusBadRequest, "lingkup terlalu besar (maks 400 baris); persempit dengan filter bin atau material")
		return
	}
	skipped := make([]any, 0, len(skippedSerial))
	for n := range skippedSerial {
		skipped = append(skipped, n)
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "counting"}, {Path: "lines", Value: lines}, {Path: "snapshotAt", Value: now}, {Path: "skippedSerialProducts", Value: skipped},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "start", "scheduled", "counting", fmt.Sprintf("%d baris dibekukan", len(lines))))},
		{Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"scheduled"}, ups); writeTxError(w, err, "stock opname tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SaveCounts: POST /api/stock-counts/{id}/counts {lines:[{key,countedQty,note}], extraLines:[{binId,productId,lotNo,countedQty}]}
// Hasil hitung disimpan tanpa mengubah saldo sistem.
func (h *Handler) SaveCounts(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lines []struct {
			Key        string   `json:"key"`
			CountedQty *float64 `json:"countedQty"`
			Note       string   `json:"note"`
		} `json:"lines"`
		ExtraLines []struct {
			BinID      string  `json:"binId"`
			ProductID  string  `json:"productId"`
			LotNo      string  `json:"lotNo"`
			CountedQty float64 `json:"countedQty"`
		} `json:"extraLines"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(in.Lines) > 500 || len(in.ExtraLines) > 50 {
		writeError(w, http.StatusBadRequest, "terlalu banyak baris")
		return
	}
	prods, err := h.idMap(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	bins, err := h.idMap(r.Context(), colBins)
	if err != nil {
		serverError(w, err)
		return
	}
	params, err := h.idMap(r.Context(), colInvParams)
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colCounts).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "stock opname tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if st := strField(d, "status"); st != "counting" {
			return nil, uerr(http.StatusConflict, "hasil hitung hanya dapat diinput saat opname berstatus counting (status: "+st+")")
		}
		lines := anyList(d["lines"])
		idx := map[string]map[string]any{}
		for _, l := range lines {
			idx[strField(l, "key")] = l
		}
		for _, x := range in.Lines {
			l := idx[x.Key]
			if l == nil {
				return nil, uerr(400, "baris tidak ditemukan: "+x.Key)
			}
			if x.CountedQty != nil {
				if !isWhole(*x.CountedQty) || *x.CountedQty < 0 {
					return nil, uerr(400, strField(l, "name")+": hasil hitung harus bilangan bulat 0 atau lebih")
				}
				l["countedQty"] = *x.CountedQty
			}
			if n := strings.TrimSpace(x.Note); len(n) <= 200 {
				l["countNote"] = n
			}
		}
		for i, x := range in.ExtraLines {
			p := prods[x.ProductID]
			if p == nil || badID(x.BinID) || !isWhole(x.CountedQty) || x.CountedQty <= 0 || (x.LotNo != "" && !validIdent(x.LotNo)) {
				return nil, uerr(400, fmt.Sprintf("baris tambahan #%d tidak valid", i+1))
			}
			if strField(params[x.ProductID], "trackingType") == "serial" {
				return nil, uerr(400, strField(p, "name")+": produk serial tidak dapat dihitung per kuantitas")
			}
			key := balID(strField(d, "warehouseId"), x.BinID, x.ProductID, x.LotNo)
			if l := idx[key]; l != nil {
				l["countedQty"] = x.CountedQty
				continue
			}
			nl := map[string]any{
				"key": key, "binId": x.BinID, "binCode": strField(bins[x.BinID], "code"), "productId": x.ProductID, "name": strField(p, "name"),
				"sku": strField(p, "sku"), "lotNo": x.LotNo, "systemQty": float64(0), "countedQty": x.CountedQty, "unitCost": float64(0), "extra": true,
			}
			lines = append(lines, nl)
			idx[key] = nl
		}
		return []firestore.Update{
			{Path: "lines", Value: toAnyList(lines)},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "count", "counting", "counting", ""))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

func varianceTotals(lines []map[string]any) (surplus, shortage, valueNet float64, varLines int) {
	for _, l := range lines {
		v := toFloat(l["variance"])
		if v == 0 {
			continue
		}
		varLines++
		valueNet += v * toFloat(l["unitCost"])
		if v > 0 {
			surplus += v
		} else {
			shortage -= v
		}
	}
	return
}

// FinishCount: POST /api/stock-counts/{id}/finish — penghitungan selesai; sistem membandingkan stok fisik dengan saldo tercatat.
func (h *Handler) FinishCount(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colCounts).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "stock opname tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if st := strField(d, "status"); st != "counting" {
			return nil, uerr(http.StatusConflict, "opname tidak sedang dalam penghitungan (status: "+st+")")
		}
		lines := anyList(d["lines"])
		for _, l := range lines {
			if l["countedQty"] == nil {
				return nil, uerr(400, fmt.Sprintf("baris %s / bin %s belum dihitung", strField(l, "name"), strField(l, "binCode")))
			}
			l["variance"] = toFloat(l["countedQty"]) - toFloat(l["systemQty"])
		}
		surplus, shortage, net, varLines := varianceTotals(lines)
		ups := []firestore.Update{
			{Path: "lines", Value: toAnyList(lines)}, {Path: "countedAt", Value: time.Now()},
			{Path: "summary", Value: map[string]any{"lines": len(lines), "varianceLines": varLines, "surplusQty": surplus, "shortageQty": shortage, "varianceValue": round2(net)}},
			{Path: "varianceValue", Value: round2(abs64(net))},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "finish_count", "counting", "counted", fmt.Sprintf("%d baris berselisih", varLines)))},
			{Path: "updatedAt", Value: time.Now()},
		}
		if varLines == 0 {
			ups = append(ups, firestore.Update{Path: "status", Value: "posted"}, firestore.Update{Path: "postedAt", Value: time.Now()},
				firestore.Update{Path: "journal", Value: []any{}}, firestore.Update{Path: "note", Value: "tidak ada selisih; tidak ada penyesuaian"})
		} else {
			ups = append(ups, firestore.Update{Path: "status", Value: "counted"})
		}
		return ups, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

func abs64(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// ReviewCount: POST /api/stock-counts/{id}/review {lines:[{key,reason,investigation}]} — peninjauan & investigasi selisih.
func (h *Handler) ReviewCount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lines []struct {
			Key           string `json:"key"`
			Reason        string `json:"reason"`
			Investigation string `json:"investigation"`
		} `json:"lines"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colCounts).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "stock opname tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		st := strField(d, "status")
		if st != "counted" && st != "reviewed" && st != "revision" {
			return nil, uerr(http.StatusConflict, "peninjauan hanya untuk opname yang sudah dihitung (status: "+st+")")
		}
		lines := anyList(d["lines"])
		idx := map[string]map[string]any{}
		for _, l := range lines {
			idx[strField(l, "key")] = l
		}
		for _, x := range in.Lines {
			l := idx[x.Key]
			inv := strings.TrimSpace(x.Investigation)
			if l == nil || toFloat(l["variance"]) == 0 || len(inv) > 500 || (x.Reason != "" && !inStrs(countReasons, x.Reason)) {
				return nil, uerr(400, "baris peninjauan tidak valid (alasan harus salah satu kode yang tersedia; investigasi maks 500 karakter)")
			}
			l["reason"], l["investigation"] = x.Reason, inv
		}
		missing := 0
		for _, l := range lines {
			if toFloat(l["variance"]) != 0 && strField(l, "reason") == "" {
				missing++
			}
		}
		next := "reviewed"
		if missing > 0 {
			next = "counted"
		}
		return []firestore.Update{
			{Path: "status", Value: next}, {Path: "lines", Value: toAnyList(lines)},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "review", st, next, fmt.Sprintf("%d selisih belum diberi alasan", missing)))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// RecountLines: POST /api/stock-counts/{id}/recount {keys:[...]} — hitung ulang baris tertentu saat investigasi.
func (h *Handler) RecountLines(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keys []string `json:"keys"`
	}
	if err := decode(w, r, &in); err != nil || len(in.Keys) == 0 {
		writeError(w, http.StatusBadRequest, "pilih baris yang akan dihitung ulang")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colCounts).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "stock opname tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		st := strField(d, "status")
		if st != "counted" && st != "reviewed" {
			return nil, uerr(http.StatusConflict, "hitung ulang hanya sebelum diajukan ke approval (status: "+st+")")
		}
		set := map[string]bool{}
		for _, k := range in.Keys {
			set[k] = true
		}
		lines := anyList(d["lines"])
		n := 0
		for _, l := range lines {
			if set[strField(l, "key")] {
				l["countedQty"], l["variance"], l["reason"], l["investigation"] = nil, nil, "", ""
				n++
			}
		}
		if n == 0 {
			return nil, uerr(400, "baris tidak ditemukan")
		}
		return []firestore.Update{
			{Path: "status", Value: "counting"}, {Path: "lines", Value: toAnyList(lines)},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "recount", st, "counting", fmt.Sprintf("%d baris dihitung ulang", n)))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ProposeAdjustment: POST /api/stock-counts/{id}/propose — mengajukan penyesuaian stok untuk approval.
func (h *Handler) ProposeAdjustment(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCounts, "stock opname tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "reviewed" {
		writeError(w, http.StatusConflict, "ajukan penyesuaian setelah semua selisih ditinjau (status: "+st+")")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups, err := h.beginApproval(r.Context(), dtCount, d, u, name, toFloat(d["varianceValue"]), "")
	if err != nil {
		serverError(w, err)
		return
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"reviewed"}, ups); writeTxError(w, err, "stock opname tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// postCountAdjustments memposting selisih sebagai stock adjustment (di dalam transaksi).
// Selisih dihitung terhadap saldo beku saat opname dan diterapkan ke saldo saat ini.
func (h *Handler) postCountAdjustments(ctx context.Context, tx *firestore.Transaction, ref *firestore.DocumentRef, d map[string]any, u *middleware.User) ([]firestore.Update, error) {
	s, err := h.loadInvSettings(ctx)
	if err != nil {
		return nil, err
	}
	name, _ := h.userIdentity(ctx, u)
	lines := anyList(d["lines"])
	var moves []invMove
	var idxs []int
	for i, l := range lines {
		v := toFloat(l["variance"])
		if v == 0 {
			continue
		}
		moves = append(moves, invMove{
			ProductID: strField(l, "productId"), WarehouseID: strField(d, "warehouseId"), BinID: strField(l, "binId"), LotNo: strField(l, "lotNo"),
			Qty: v, CostFromAvg: true, AffectsTotal: true, Type: "adjustment", Reason: "stock opname: " + strField(l, "reason"),
			RefType: "count", RefID: ref.ID, RefNumber: strField(d, "countNumber"), Date: ymd(todayWIB()), SerialStatus: "in_stock",
		})
		idxs = append(idxs, i)
	}
	if len(moves) == 0 {
		return []firestore.Update{{Path: "postedAt", Value: time.Now()}, {Path: "journal", Value: []any{}}}, nil
	}
	res, err := h.postMoves(ctx, tx, moves, u, name, s)
	if err != nil {
		return nil, err
	}
	gain, loss := 0.0, 0.0
	for k, i := range idxs {
		val := res[k].Value
		if moves[k].Qty < 0 {
			val = -val
			loss -= val
		} else {
			gain += val
		}
		lines[i]["adjustValue"], lines[i]["adjustedUnitCost"] = val, round2(res[k].UnitCost)
	}
	journal := append(invJournal("gain", gain), invJournal("loss", loss)...)
	if gain == 0 {
		journal = invJournal("loss", loss)
	} else if loss == 0 {
		journal = invJournal("gain", gain)
	}
	return []firestore.Update{
		{Path: "lines", Value: toAnyList(lines)}, {Path: "journal", Value: journal}, {Path: "gainValue", Value: round2(gain)}, {Path: "lossValue", Value: round2(loss)},
		{Path: "postedAt", Value: time.Now()}, {Path: "postedByName", Value: name},
	}, nil
}
