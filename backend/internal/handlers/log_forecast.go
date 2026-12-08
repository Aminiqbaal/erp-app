package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Demand Forecasting (7.5).
// status: draft -> pending_approval -> approved -> published (diteruskan ke MRP/procurement/inventory) ; rejected | revision
// Data historis diambil dari Sales Order (qty per produk per bulan).

var forecastMethods = []string{"moving_average", "weighted_ma", "exp_smoothing", "linear_trend"}

type forecastInput struct {
	Name          string   `json:"name"`
	Method        string   `json:"method"`
	Window        int      `json:"window"`
	Alpha         float64  `json:"alpha"`
	HistoryMonths int      `json:"historyMonths"`
	HorizonMonths int      `json:"horizonMonths"`
	ProductIDs    []string `json:"productIds"`
	Notes         string   `json:"notes"`
}

func (in *forecastInput) validate() string {
	in.Name, in.Notes = strings.TrimSpace(in.Name), strings.TrimSpace(in.Notes)
	if in.Window == 0 {
		in.Window = 3
	}
	if in.Alpha == 0 {
		in.Alpha = 0.3
	}
	if in.HistoryMonths == 0 {
		in.HistoryMonths = 12
	}
	if in.HorizonMonths == 0 {
		in.HorizonMonths = 3
	}
	switch {
	case in.Name == "" || len(in.Name) > 150 || len(in.Notes) > 1000:
		return "nama forecast wajib diisi (maks 150 karakter); catatan maks 1000"
	case !inStrs(forecastMethods, in.Method):
		return "metode harus moving_average, weighted_ma, exp_smoothing, atau linear_trend"
	case in.Window < 2 || in.Window > 12:
		return "jendela rata-rata 2-12 bulan"
	case badNumber(in.Alpha) || in.Alpha < 0.05 || in.Alpha > 0.95:
		return "alpha pemulusan 0,05-0,95"
	case in.HistoryMonths < 6 || in.HistoryMonths > 36:
		return "periode historis 6-36 bulan"
	case in.HorizonMonths < 1 || in.HorizonMonths > 12:
		return "horizon forecast 1-12 bulan"
	case len(in.ProductIDs) == 0 || len(in.ProductIDs) > 30:
		return "pilih 1-30 produk"
	}
	seen := map[string]bool{}
	for _, id := range in.ProductIDs {
		if badID(id) || seen[id] {
			return "daftar produk tidak valid atau terduplikasi"
		}
		seen[id] = true
	}
	return ""
}

func monthKey(t time.Time) string { return t.Format("2006-01") }

func addMonths(key string, n int) string {
	t, err := time.Parse("2006-01", key)
	if err != nil {
		return ""
	}
	return t.AddDate(0, n, 0).Format("2006-01")
}

// forecastBaseline menghitung proyeksi dasar sejumlah horizon periode.
func forecastBaseline(method string, hist []float64, horizon, window int, alpha float64) []float64 {
	out := make([]float64, horizon)
	n := len(hist)
	if n == 0 {
		return out
	}
	w := window
	if w > n {
		w = n
	}
	fill := func(v float64) {
		for i := range out {
			out[i] = v
		}
	}
	switch method {
	case "moving_average":
		s := 0.0
		for _, v := range hist[n-w:] {
			s += v
		}
		fill(s / float64(w))
	case "weighted_ma":
		s, ws := 0.0, 0.0
		for i, v := range hist[n-w:] {
			wt := float64(i + 1)
			s += v * wt
			ws += wt
		}
		fill(s / ws)
	case "exp_smoothing":
		level := hist[0]
		for _, v := range hist[1:] {
			level = alpha*v + (1-alpha)*level
		}
		fill(level)
	case "linear_trend":
		if n < 2 {
			fill(hist[0])
			break
		}
		tbar, ybar := float64(n-1)/2, 0.0
		for _, v := range hist {
			ybar += v
		}
		ybar /= float64(n)
		var num, den float64
		for i, v := range hist {
			dt := float64(i) - tbar
			num += dt * (v - ybar)
			den += dt * dt
		}
		b := num / den
		a := ybar - b*tbar
		for i := range out {
			out[i] = a + b*float64(n+i)
		}
	}
	for i := range out {
		out[i] = math.Max(0, math.Round(out[i]))
	}
	return out
}

// monthlyDemand: qty Sales Order per produk per bulan pada rentang [fromKey, toKey].
func (h *Handler) monthlyDemand(ctx context.Context, pids map[string]bool, fromKey, toKey string) (map[string]map[string]float64, error) {
	sos, err := h.listDocs(ctx, "sales_orders")
	if err != nil {
		return nil, err
	}
	sos = filterDemandSOs(sos)
	out := map[string]map[string]float64{}
	for _, so := range sos {
		od := strField(so, "orderDate")
		if len(od) < 7 {
			continue
		}
		k := od[:7]
		if k < fromKey || k > toKey {
			continue
		}
		for _, it := range anyList(so["items"]) {
			pid := strField(it, "productId")
			if !pids[pid] {
				continue
			}
			if out[pid] == nil {
				out[pid] = map[string]float64{}
			}
			out[pid][k] += toFloat(it["qty"])
		}
	}
	return out, nil
}

// forecastData membangun item forecast (historis + baseline) dari input.
func (h *Handler) forecastData(ctx context.Context, in *forecastInput) (map[string]any, string, error) {
	now := todayWIB()
	cur := monthKey(now)
	histEnd := addMonths(cur, -1)
	histStart := addMonths(histEnd, -(in.HistoryMonths - 1))
	periods := make([]string, in.HorizonMonths)
	for i := range periods {
		periods[i] = addMonths(cur, i)
	}
	refs := make([]*firestore.DocumentRef, len(in.ProductIDs))
	pset := map[string]bool{}
	for i, id := range in.ProductIDs {
		refs[i] = h.FS.Collection("products").Doc(id)
		pset[id] = true
	}
	snaps, err := h.FS.GetAll(ctx, refs)
	if err != nil {
		return nil, "", err
	}
	demand, err := h.monthlyDemand(ctx, pset, histStart, histEnd)
	if err != nil {
		return nil, "", err
	}
	items := make([]any, 0, len(snaps))
	for i, s := range snaps {
		if !s.Exists() {
			return nil, "produk tidak ditemukan", nil
		}
		p := s.Data()
		series := make([]float64, in.HistoryMonths)
		hist := make([]any, in.HistoryMonths)
		for m := 0; m < in.HistoryMonths; m++ {
			k := addMonths(histStart, m)
			series[m] = demand[refs[i].ID][k]
			hist[m] = map[string]any{"period": k, "qty": series[m]}
		}
		base := forecastBaseline(in.Method, series, in.HorizonMonths, in.Window, in.Alpha)
		bl := make([]any, len(base))
		for j, v := range base {
			bl[j] = map[string]any{"period": periods[j], "qty": v}
		}
		items = append(items, map[string]any{
			"productId": refs[i].ID, "name": strField(p, "name"), "sku": strField(p, "sku"),
			"stock": toFloat(p["stock"]), "history": hist, "baseline": bl,
		})
	}
	ps := make([]any, len(periods))
	for i, p := range periods {
		ps[i] = p
	}
	return map[string]any{
		"name": in.Name, "method": in.Method, "window": int64(in.Window), "alpha": in.Alpha,
		"historyMonths": int64(in.HistoryMonths), "horizonMonths": int64(in.HorizonMonths),
		"historyFrom": histStart, "historyTo": histEnd, "periods": ps, "items": items, "notes": in.Notes,
		"adjustments": []any{}, "salesPlan": []any{},
	}, "", nil
}

// forecastView menggabungkan baseline, penyesuaian planner, dan rencana penjualan.
func forecastView(d map[string]any) []map[string]any {
	adj := map[string]map[string]any{}
	for _, a := range anyList(d["adjustments"]) {
		adj[strField(a, "productId")+"|"+strField(a, "period")] = a
	}
	plan := map[string]float64{}
	for _, p := range anyList(d["salesPlan"]) {
		plan[strField(p, "productId")+"|"+strField(p, "period")] = toFloat(p["qty"])
	}
	var out []map[string]any
	for _, it := range anyList(d["items"]) {
		pid := strField(it, "productId")
		rows := []any{}
		for _, b := range anyList(it["baseline"]) {
			per := strField(b, "period")
			base := toFloat(b["qty"])
			pct, reason := 0.0, ""
			if a, ok := adj[pid+"|"+per]; ok {
				pct, reason = toFloat(a["pct"]), strField(a, "reason")
			}
			final := math.Max(0, math.Round(base*(1+pct/100)))
			row := map[string]any{"period": per, "baseline": base, "pct": pct, "reason": reason, "final": final}
			if pq, ok := plan[pid+"|"+per]; ok {
				row["salesPlan"], row["planVariance"] = pq, final-pq
			}
			rows = append(rows, row)
		}
		out = append(out, map[string]any{"productId": pid, "name": strField(it, "name"), "sku": strField(it, "sku"), "stock": it["stock"], "rows": rows})
	}
	return out
}

// ListForecasts: GET /api/forecasts
func (h *Handler) ListForecasts(w http.ResponseWriter, r *http.Request) { h.listCol(w, r, colForecasts, nil) }

// GetForecast: GET /api/forecasts/{id}
func (h *Handler) GetForecast(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colForecasts, "forecast tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	d["view"] = forecastView(d)
	writeJSON(w, http.StatusOK, d)
}

// CreateForecast: POST /api/forecasts — hitung baseline dari historis penjualan.
func (h *Handler) CreateForecast(w http.ResponseWriter, r *http.Request) {
	var in forecastInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	d, msg, err := h.forecastData(r.Context(), &in)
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
	period := todayWIB().Format("200601")
	d["status"] = "draft"
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.createNumbered(r.Context(), colForecasts, "fc_"+period, "FC", period, "forecastNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateForecast: PUT /api/forecasts/{id} — hitung ulang (draft/revision); penyesuaian direset.
func (h *Handler) UpdateForecast(w http.ResponseWriter, r *http.Request) {
	var in forecastInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colForecasts, "forecast tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "forecast berstatus \""+st+"\" tidak dapat dihitung ulang")
		return
	}
	d, msg, err := h.forecastData(r.Context(), &in)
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
		firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, "dihitung ulang"))},
		firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "forecast tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// AdjustForecast: POST /api/forecasts/{id}/adjust {adjustments:[{productId,period,pct,reason}], salesPlan:[{productId,period,qty}]}
func (h *Handler) AdjustForecast(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Adjustments []struct {
			ProductID string  `json:"productId"`
			Period    string  `json:"period"`
			Pct       float64 `json:"pct"`
			Reason    string  `json:"reason"`
		} `json:"adjustments"`
		SalesPlan []struct {
			ProductID string  `json:"productId"`
			Period    string  `json:"period"`
			Qty       float64 `json:"qty"`
		} `json:"salesPlan"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(in.Adjustments) > 400 || len(in.SalesPlan) > 400 {
		writeError(w, http.StatusBadRequest, "terlalu banyak baris penyesuaian")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colForecasts).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "forecast tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		st := strField(d, "status")
		if st != "draft" && st != "revision" {
			return nil, uerr(http.StatusConflict, "penyesuaian hanya dapat dilakukan saat draft/revisi (status: "+st+")")
		}
		pids := map[string]bool{}
		for _, it := range anyList(d["items"]) {
			pids[strField(it, "productId")] = true
		}
		periods := map[string]bool{}
		for _, p := range strList(d["periods"]) {
			periods[p] = true
		}
		adjs := []any{}
		seen := map[string]bool{}
		for _, a := range in.Adjustments {
			reason := strings.TrimSpace(a.Reason)
			key := a.ProductID + "|" + a.Period
			switch {
			case !pids[a.ProductID] || !periods[a.Period]:
				return nil, uerr(http.StatusBadRequest, "produk/periode penyesuaian tidak ada pada forecast")
			case badNumber(a.Pct) || a.Pct < -90 || a.Pct > 300:
				return nil, uerr(http.StatusBadRequest, "penyesuaian harus antara -90% dan +300%")
			case a.Pct != 0 && (reason == "" || len(reason) > 200):
				return nil, uerr(http.StatusBadRequest, "alasan penyesuaian wajib diisi (promo/musim/perubahan pasar; maks 200 karakter)")
			case seen[key]:
				return nil, uerr(http.StatusBadRequest, "penyesuaian terduplikasi untuk produk dan periode yang sama")
			}
			seen[key] = true
			if a.Pct != 0 {
				adjs = append(adjs, map[string]any{"productId": a.ProductID, "period": a.Period, "pct": a.Pct, "reason": reason})
			}
		}
		plan := []any{}
		seenP := map[string]bool{}
		for _, p := range in.SalesPlan {
			key := p.ProductID + "|" + p.Period
			if !pids[p.ProductID] || !periods[p.Period] || !validMoney(p.Qty) || seenP[key] {
				return nil, uerr(http.StatusBadRequest, "rencana penjualan tidak valid (produk/periode/qty)")
			}
			seenP[key] = true
			plan = append(plan, map[string]any{"productId": p.ProductID, "period": p.Period, "qty": p.Qty})
		}
		return []firestore.Update{
			{Path: "adjustments", Value: adjs}, {Path: "salesPlan", Value: plan},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "adjust", st, st, fmt.Sprintf("%d penyesuaian, %d rencana penjualan", len(adjs), len(plan))))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitForecast: POST /api/forecasts/{id}/submit
func (h *Handler) SubmitForecast(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colForecasts, "forecast tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "forecast berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups, err := h.beginApproval(r.Context(), dtForecast, d, u, name, 0, "")
	if err != nil {
		serverError(w, err)
		return
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision"}, ups); writeTxError(w, err, "forecast tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// PublishForecast: POST /api/forecasts/{id}/publish — meneruskan forecast yang disetujui ke MRP, procurement, dan inventory planning.
func (h *Handler) PublishForecast(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colForecasts, "forecast tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "published"}, {Path: "publishedAt", Value: now}, {Path: "publishedByName", Value: name},
		{Path: "forwardedTo", Value: []any{"mrp", "procurement", "inventory"}},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "publish", "approved", "published", "diteruskan ke MRP, procurement, inventory planning"))},
		{Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"approved"}, ups); writeTxError(w, err, "forecast tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteForecast: DELETE /api/forecasts/{id} — hanya draft.
func (h *Handler) DeleteForecast(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colForecasts, "forecast tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" {
		writeError(w, http.StatusConflict, "hanya forecast draft yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ForecastAccuracy: GET /api/forecasts/{id}/accuracy — bandingkan forecast akhir dengan permintaan aktual (periode yang sudah selesai).
func (h *Handler) ForecastAccuracy(w http.ResponseWriter, r *http.Request) {
	_, d, ok := h.loadDoc(w, r, colForecasts, "forecast tidak ditemukan")
	if !ok {
		return
	}
	cur := monthKey(todayWIB())
	var done []string
	for _, p := range strList(d["periods"]) {
		if p < cur {
			done = append(done, p)
		}
	}
	if len(done) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"completedPeriods": []string{}, "items": []any{}, "overall": nil,
			"message": "Belum ada periode forecast yang selesai; akurasi dapat diukur setelah bulan pertama berakhir."})
		return
	}
	pset := map[string]bool{}
	for _, it := range anyList(d["items"]) {
		pset[strField(it, "productId")] = true
	}
	actual, err := h.monthlyDemand(r.Context(), pset, done[0], done[len(done)-1])
	if err != nil {
		serverError(w, err)
		return
	}
	var tAbs, tAct, tFc float64
	items := []map[string]any{}
	for _, v := range forecastView(d) {
		pid := strField(v, "productId")
		var abs, act, fc, apeSum float64
		apeN := 0
		rows := []map[string]any{}
		for _, row := range v["rows"].([]any) {
			m := row.(map[string]any)
			per := strField(m, "period")
			if per >= cur {
				continue
			}
			f, a := toFloat(m["final"]), actual[pid][per]
			abs += math.Abs(a - f)
			act += a
			fc += f
			var ape any
			if a > 0 {
				ape = round2(math.Abs(a-f) / a * 100)
				apeSum += math.Abs(a-f) / a * 100
				apeN++
			}
			rows = append(rows, map[string]any{"period": per, "forecast": f, "actual": a, "error": f - a, "apePct": ape})
		}
		var mape, wape, bias any
		if apeN > 0 {
			mape = round2(apeSum / float64(apeN))
		}
		if act > 0 {
			wape = round2(abs / act * 100)
			bias = round2((fc - act) / act * 100)
		}
		items = append(items, map[string]any{"productId": pid, "name": strField(v, "name"), "rows": rows, "mapePct": mape, "wapePct": wape, "biasPct": bias})
		tAbs += abs
		tAct += act
		tFc += fc
	}
	var overall any
	if tAct > 0 {
		wape := tAbs / tAct * 100
		overall = map[string]any{
			"wapePct": round2(wape), "accuracyPct": round2(math.Max(0, 100-wape)), "biasPct": round2((tFc - tAct) / tAct * 100),
			"totalForecast": tFc, "totalActual": tAct,
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"completedPeriods": done, "items": items, "overall": overall})
}

// ForecastRequirements: GET /api/forecasts/{id}/requirements?safetyPct=10 — rencana kebutuhan untuk MRP/procurement/inventory.
func (h *Handler) ForecastRequirements(w http.ResponseWriter, r *http.Request) {
	_, d, ok := h.loadDoc(w, r, colForecasts, "forecast tidak ditemukan")
	if !ok {
		return
	}
	safetyPct := 10.0
	if v := r.URL.Query().Get("safetyPct"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || badNumber(f) || f < 0 || f > 200 {
			writeError(w, http.StatusBadRequest, "safetyPct harus 0-200")
			return
		}
		safetyPct = f
	}
	view := forecastView(d)
	refs := make([]*firestore.DocumentRef, len(view))
	for i, v := range view {
		refs[i] = h.FS.Collection("products").Doc(strField(v, "productId"))
	}
	var snaps []*firestore.DocumentSnapshot
	var err error
	if len(refs) > 0 {
		if snaps, err = h.FS.GetAll(r.Context(), refs); err != nil {
			serverError(w, err)
			return
		}
	}
	pos, err := h.listDocs(r.Context(), colPO)
	if err != nil {
		serverError(w, err)
		return
	}
	incoming := map[string]float64{}
	for _, po := range pos {
		if !inStrs([]string{"issued", "confirmed", "partially_received"}, strField(po, "status")) {
			continue
		}
		for _, it := range anyList(po["items"]) {
			if pid := strField(it, "productId"); pid != "" {
				if rest := toFloat(it["qty"]) - toFloat(it["receivedQty"]); rest > 0 {
					incoming[pid] += rest
				}
			}
		}
	}
	out := []map[string]any{}
	for i, v := range view {
		pid := strField(v, "productId")
		stock, lead := toFloat(v["stock"]), 14.0
		if snaps[i].Exists() {
			stock = toFloat(snaps[i].Data()["stock"])
			if l := toFloat(snaps[i].Data()["leadTimeDays"]); l > 0 {
				lead = l
			}
		}
		rows := v["rows"].([]any)
		sum := 0.0
		for _, row := range rows {
			sum += toFloat(row.(map[string]any)["final"])
		}
		safety := math.Round(sum / math.Max(1, float64(len(rows))) * safetyPct / 100)
		avail := stock + incoming[pid]
		periods := []map[string]any{}
		totalOrder := 0.0
		for _, row := range rows {
			m := row.(map[string]any)
			dem := toFloat(m["final"])
			after := avail - dem
			need := 0.0
			if after < safety {
				need = safety - after
			}
			per := strField(m, "period")
			periods = append(periods, map[string]any{
				"period": per, "demand": dem, "availableBefore": avail, "projectedAfter": after, "orderQty": need,
				"orderByDate": addDays(per+"-01", -int(lead)),
			})
			avail = after + need
			totalOrder += need
		}
		out = append(out, map[string]any{
			"productId": pid, "name": strField(v, "name"), "stock": stock, "incoming": incoming[pid], "leadTimeDays": lead,
			"safetyStock": safety, "periods": periods, "totalOrderQty": totalOrder,
		})
	}
	sort.Slice(out, func(i, j int) bool { return toFloat(out[i]["totalOrderQty"]) > toFloat(out[j]["totalOrderQty"]) })
	writeJSON(w, http.StatusOK, map[string]any{"safetyPct": safetyPct, "forecastNumber": strField(d, "forecastNumber"), "status": strField(d, "status"), "items": out})
}
