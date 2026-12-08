package handlers

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Inventory Valuation (3.4): FIFO / weighted average, harga pokok barang keluar, rekonsiliasi dengan buku besar.

// GetInvSettings: GET /api/inventory/settings
func (h *Handler) GetInvSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// PutInvSettings: PUT /api/inventory/settings (admin)
func (h *Handler) PutInvSettings(w http.ResponseWriter, r *http.Request) {
	var in invSettings
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	cur, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if cur.ValuationMethod != in.ValuationMethod {
		outs, err := h.docsWhere(r.Context(), colStockMoves, "direction", "out")
		if err != nil {
			serverError(w, err)
			return
		}
		if len(outs) > 0 {
			writeError(w, http.StatusConflict, "metode penilaian tidak dapat diubah setelah ada barang keluar tercatat (harga pokok sudah terbentuk)")
			return
		}
	}
	if _, err := h.FS.Collection(colInvSettings).Doc("main").Set(r.Context(), map[string]any{
		"valuationMethod": in.ValuationMethod, "negativeStock": in.NegativeStock, "approvalThreshold": in.ApprovalThreshold,
		"allocateFreight": in.AllocateFreight, "lotExpiryWarnDays": int64(in.LotExpiryWarnDays),
		"updatedAt": time.Now(), "updatedBy": middleware.FromContext(r.Context()).UID,
	}); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

func scaledState(st *costState, stock float64) *costState {
	c := st.clone()
	switch {
	case stock < c.qty:
		c.out(c.qty - stock)
	case stock > c.qty:
		c.in(stock-c.qty, c.last)
	}
	return c
}

// valuationRows menghitung nilai persediaan seluruh produk dari buku pergerakan.
func (h *Handler) valuationRows(ctx context.Context) ([]map[string]any, map[string]any, error) {
	s, err := h.loadInvSettings(ctx)
	if err != nil {
		return nil, nil, err
	}
	prods, err := h.listDocs(ctx, "products")
	if err != nil {
		return nil, nil, err
	}
	moves, err := h.listDocs(ctx, colStockMoves)
	if err != nil {
		return nil, nil, err
	}
	bals, err := h.listDocs(ctx, colBalances)
	if err != nil {
		return nil, nil, err
	}
	tr, err := h.inTransitByProduct(ctx)
	if err != nil {
		return nil, nil, err
	}
	byProd := map[string][]map[string]any{}
	for _, m := range moves {
		byProd[strField(m, "productId")] = append(byProd[strField(m, "productId")], m)
	}
	perWh := map[string]map[string]float64{}
	alloc := map[string]float64{}
	for _, b := range bals {
		pid := strField(b, "productId")
		if perWh[pid] == nil {
			perWh[pid] = map[string]float64{}
		}
		perWh[pid][strField(b, "warehouseId")] += toFloat(b["qty"])
		alloc[pid] += toFloat(b["qty"])
	}
	rows := []map[string]any{}
	var totalValue, totalQty float64
	byType := map[string]float64{}
	for _, p := range prods {
		pid := strField(p, "id")
		stock := toFloat(p["stock"])
		st := replayMoves(byProd[pid], s.ValuationMethod == "fifo")
		c := scaledState(st, stock)
		uc := c.avg()
		value := round2(stock * uc)
		basis := "histori biaya"
		if len(byProd[pid]) == 0 || st.qty != stock {
			basis = "estimasi (stok tanpa histori biaya lengkap)"
		}
		whv := map[string]any{}
		for wh, q := range perWh[pid] {
			whv[wh] = map[string]any{"qty": q, "value": round2(q * uc)}
		}
		un := stock - alloc[pid] - tr[pid]
		rows = append(rows, map[string]any{
			"productId": pid, "name": strField(p, "name"), "sku": strField(p, "sku"), "productType": strField(p, "productType"),
			"qty": stock, "unitCost": round2(uc), "value": value, "basis": basis, "diffQty": stock - st.qty, "perWarehouse": whv,
			"unallocatedQty": un, "unallocatedValue": round2(un * uc), "inTransitQty": tr[pid], "inTransitValue": round2(tr[pid] * uc),
		})
		totalValue += value
		totalQty += stock
		byType[strField(p, "productType")] += value
	}
	sort.Slice(rows, func(i, j int) bool { return toFloat(rows[i]["value"]) > toFloat(rows[j]["value"]) })
	bt := []map[string]any{}
	for k, v := range byType {
		bt = append(bt, map[string]any{"productType": k, "value": round2(v)})
	}
	sort.Slice(bt, func(i, j int) bool { return toFloat(bt[i]["value"]) > toFloat(bt[j]["value"]) })
	return rows, map[string]any{"method": s.ValuationMethod, "totalValue": round2(totalValue), "totalQty": totalQty, "byType": bt}, nil
}

// Valuation: GET /api/inventory/valuation — nilai persediaan akhir per material.
func (h *Handler) Valuation(w http.ResponseWriter, r *http.Request) {
	rows, totals, err := h.valuationRows(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "totals": totals})
}

// ValuationDetail: GET /api/inventory/valuation/{productId} — lapisan biaya (FIFO) atau rata-rata beserta pergerakan bernilai.
func (h *Handler) ValuationDetail(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("productId")
	if badID(pid) {
		writeError(w, http.StatusBadRequest, "produk tidak valid")
		return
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
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	moves, err := h.docsWhere(r.Context(), colStockMoves, "productId", pid)
	if err != nil {
		serverError(w, err)
		return
	}
	st := replayMoves(append([]map[string]any{}, moves...), s.ValuationMethod == "fifo")
	layers := []map[string]any{}
	for _, l := range st.layers {
		layers = append(layers, map[string]any{"qty": l.qty, "unitCost": round2(l.cost), "value": round2(l.qty * l.cost)})
	}
	vm := []map[string]any{}
	sort.SliceStable(moves, func(i, j int) bool {
		ti, _ := moves[i]["createdAt"].(time.Time)
		tj, _ := moves[j]["createdAt"].(time.Time)
		return ti.After(tj)
	})
	for _, m := range moves {
		if m["affectsTotal"] == false {
			continue
		}
		vm = append(vm, map[string]any{
			"date": strField(m, "date"), "type": strField(m, "type"), "qty": signedQtyOf(m), "unitCost": toFloat(m["unitCost"]),
			"value": toFloat(m["value"]), "ref": strField(m, "refNumber"),
		})
		if len(vm) >= 100 {
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"productId": pid, "name": strField(snap.Data(), "name"), "method": s.ValuationMethod, "systemStock": toFloat(snap.Data()["stock"]),
		"ledgerQty": st.qty, "ledgerValue": round2(st.value), "avgCost": round2(st.avg()), "layers": layers, "movements": vm,
	})
}

// COGSReport: GET /api/inventory/cogs?from=&to= — harga pokok barang keluar & kerugian persediaan pada periode.
func (h *Handler) COGSReport(w http.ResponseWriter, r *http.Request) {
	to := r.URL.Query().Get("to")
	from := r.URL.Query().Get("from")
	if to == "" {
		to = ymd(todayWIB())
	}
	if from == "" {
		from = ymd(todayWIB().AddDate(0, -1, 0))
	}
	if !okDate(from) || !okDate(to) {
		writeError(w, http.StatusBadRequest, "format tanggal harus YYYY-MM-DD")
		return
	}
	moves, err := h.listDocs(r.Context(), colStockMoves)
	if err != nil {
		serverError(w, err)
		return
	}
	type agg struct {
		name         string
		qty, value   float64
	}
	byProd := map[string]*agg{}
	byType := map[string]float64{}
	rows := []map[string]any{}
	var total float64
	for _, m := range moves {
		if m["affectsTotal"] == false || signedQtyOf(m) >= 0 || strField(m, "direction") != "out" {
			continue
		}
		d := strField(m, "date")
		if d < from || d > to {
			continue
		}
		v := toFloat(m["value"])
		pid := strField(m, "productId")
		if byProd[pid] == nil {
			byProd[pid] = &agg{name: strField(m, "productName")}
		}
		byProd[pid].qty += toFloat(m["qty"])
		byProd[pid].value += v
		byType[strField(m, "type")] += v
		total += v
		rows = append(rows, map[string]any{
			"date": d, "productName": strField(m, "productName"), "type": strField(m, "type"), "reason": strField(m, "reason"), "qty": toFloat(m["qty"]),
			"unitCost": toFloat(m["unitCost"]), "value": v, "ref": strField(m, "refNumber"),
		})
	}
	sort.SliceStable(rows, func(i, j int) bool { return strField(rows[i], "date") > strField(rows[j], "date") })
	prods := []map[string]any{}
	for pid, a := range byProd {
		prods = append(prods, map[string]any{"productId": pid, "name": a.name, "qty": a.qty, "value": round2(a.value)})
	}
	sort.Slice(prods, func(i, j int) bool { return toFloat(prods[i]["value"]) > toFloat(prods[j]["value"]) })
	types := []map[string]any{}
	for k, v := range byType {
		types = append(types, map[string]any{"type": k, "value": round2(v)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "total": round2(total), "byProduct": prods, "byType": types, "rows": rows})
}

// ListRecons: GET /api/inventory/reconciliations
func (h *Handler) ListRecons(w http.ResponseWriter, r *http.Request) { h.listCol(w, r, colInvRecon, nil) }

// CreateRecon: POST /api/inventory/reconciliations {asOf, glAccount, glBalance, analysis, note}
// Membandingkan nilai persediaan sistem dengan saldo akun buku besar; selisih wajib dianalisis.
func (h *Handler) CreateRecon(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AsOf      string  `json:"asOf"`
		GLAccount string  `json:"glAccount"`
		GLBalance float64 `json:"glBalance"`
		Analysis  string  `json:"analysis"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.AsOf, in.GLAccount, in.Analysis = strings.TrimSpace(in.AsOf), strings.TrimSpace(in.GLAccount), strings.TrimSpace(in.Analysis)
	if in.AsOf == "" {
		in.AsOf = ymd(todayWIB())
	}
	if !okDate(in.AsOf) || in.GLAccount == "" || len(in.GLAccount) > 100 || len(in.Analysis) > 1000 || badNumber(in.GLBalance) || in.GLBalance < 0 || in.GLBalance > maxMoney {
		writeError(w, http.StatusBadRequest, "tanggal, akun buku besar (maks 100), saldo buku besar, dan analisis (maks 1000) harus valid")
		return
	}
	rows, totals, err := h.valuationRows(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	sys := toFloat(totals["totalValue"])
	diff := round2(sys - in.GLBalance)
	status := "balanced"
	if diff > 1 || diff < -1 {
		status = "variance"
		if in.Analysis == "" {
			writeError(w, http.StatusBadRequest, "terdapat selisih "+fmtRp(diff)+" antara sistem dan buku besar; isi analisis selisih")
			return
		}
	}
	top := []any{}
	for i, x := range rows {
		if i >= 15 {
			break
		}
		top = append(top, map[string]any{"name": x["name"], "qty": x["qty"], "value": x["value"]})
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ref, _, err := h.createNumbered(r.Context(), colInvRecon, "inv_recon", "REC", "", "reconNumber", map[string]any{
		"asOf": in.AsOf, "glAccount": in.GLAccount, "glBalance": in.GLBalance, "systemValue": sys, "difference": diff, "status": status,
		"method": totals["method"], "analysis": in.Analysis, "topProducts": top, "byType": totals["byType"],
		"history":   []any{histEntry(u, name, "create", "", status, in.Analysis)},
		"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name,
	})
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// ResolveRecon: POST /api/inventory/reconciliations/{id}/resolve {note} — selisih telah dianalisis dan diperbaiki.
func (h *Handler) ResolveRecon(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colInvRecon).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "rekonsiliasi tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") != "variance" {
			return nil, uerr(http.StatusConflict, "hanya rekonsiliasi berselisih yang dapat ditandai selesai")
		}
		return []firestore.Update{
			{Path: "status", Value: "resolved"}, {Path: "resolution", Value: note}, {Path: "resolvedAt", Value: time.Now()},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "resolve", "variance", "resolved", note))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
