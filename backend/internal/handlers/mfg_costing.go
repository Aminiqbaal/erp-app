package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 5.7 Production Costing & Scrap Management.
//
// Biaya standar per unit = material (BOM aktif x biaya rata-rata/FIFO terkini, atau nilai tetap di cost_standards) +
// tenaga kerja + overhead (nilai tetap di cost_standards, atau otomatis dari tarif work center x menit standar per unit order).
// Barang jadi masuk stok pada biaya standar (lihat postReportToStock). Biaya aktual order:
//   material = nilai material yang diambil dikurangi yang dikembalikan,
//   tenaga kerja / overhead = menit proses yang dilaporkan x tarif per jam work center.
// Kebijakan scrap (mfg_settings/costing.scrapPolicy):
//   expense = biaya scrap dibebankan terpisah (Beban Scrap Produksi), unit baik menyerap sisanya;
//   absorb  = biaya scrap diserap unit baik sehingga tampil sebagai selisih terhadap standar.
// Selisih (variance) = biaya aktual unit baik - biaya standar yang diserap (nilai barang jadi): positif = tidak menguntungkan.
// Posting costing (Finance/Manager/Admin) hanya untuk order completed dan membentuk jurnal rekapitulasi; dapat dibatalkan (reverse) untuk dihitung ulang.

const (
	colCostStandards = "cost_standards"
	colCostings      = "production_costings"
	colMfgSettings   = "mfg_settings"
)

type costPolicy struct {
	ScrapPolicy         string  `json:"scrapPolicy"`
	VarianceThresholdPc float64 `json:"varianceThresholdPct"`
}

func (h *Handler) loadCostPolicy(ctx context.Context) (costPolicy, error) {
	p := costPolicy{ScrapPolicy: "expense", VarianceThresholdPc: 5}
	snap, err := h.FS.Collection(colMfgSettings).Doc("costing").Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return p, nil
		}
		return p, err
	}
	d := snap.Data()
	if s := strField(d, "scrapPolicy"); s == "expense" || s == "absorb" {
		p.ScrapPolicy = s
	}
	if v, ok := d["varianceThresholdPct"]; ok {
		p.VarianceThresholdPc = toFloat(v)
	}
	return p, nil
}

// GetCostPolicy: GET /api/costing/policy
func (h *Handler) GetCostPolicy(w http.ResponseWriter, r *http.Request) {
	p, err := h.loadCostPolicy(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// PutCostPolicy: PUT /api/costing/policy (admin)
func (h *Handler) PutCostPolicy(w http.ResponseWriter, r *http.Request) {
	var in costPolicy
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if (in.ScrapPolicy != "expense" && in.ScrapPolicy != "absorb") || badNumber(in.VarianceThresholdPc) || in.VarianceThresholdPc < 0 || in.VarianceThresholdPc > 100 {
		writeError(w, http.StatusBadRequest, "kebijakan scrap harus expense atau absorb dan ambang selisih 0-100%")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	_, err := h.FS.Collection(colMfgSettings).Doc("costing").Set(r.Context(), map[string]any{
		"scrapPolicy": in.ScrapPolicy, "varianceThresholdPct": round2(in.VarianceThresholdPc), "updatedAt": time.Now(), "updatedBy": u.UID, "updatedByName": name,
	})
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

/* ------------------------------- biaya standar ------------------------------- */

// materialUnitCost: biaya per unit material terkini (rata-rata atau FIFO sesuai pengaturan inventory).
func (h *Handler) materialUnitCost(ctx context.Context, pid string, fifo bool) (float64, error) {
	st, err := h.productCostState(ctx, pid, fifo)
	if err != nil {
		return 0, err
	}
	if a := st.avg(); a > 0 {
		return a, nil
	}
	return st.last, nil
}

// bomMaterialPerUnit: biaya material per 1 unit produk jadi menurut BOM pada biaya material terkini.
func (h *Handler) bomMaterialPerUnit(ctx context.Context, bom map[string]any, fifo bool) (float64, error) {
	if bom == nil {
		return 0, nil
	}
	base := toFloat(bom["baseQty"])
	if base <= 0 {
		base = 1
	}
	total := 0.0
	for _, c := range bomLeafReqs(bom, base) {
		uc, err := h.materialUnitCost(ctx, c.ProductID, fifo)
		if err != nil {
			return 0, err
		}
		total += c.Required * uc
	}
	return total / base, nil
}

// standardBreakdown: biaya standar per unit (material, tenaga kerja, overhead) dan sumbernya.
func (h *Handler) standardBreakdown(ctx context.Context, o map[string]any) (mat, lab, oh float64, src string, err error) {
	s, err := h.loadInvSettings(ctx)
	if err != nil {
		return 0, 0, 0, "", err
	}
	fifo := s.ValuationMethod == "fifo"
	pid := strField(o, "productId")
	var bom map[string]any
	if id := strField(o, "bomId"); id != "" {
		if snap, e := h.FS.Collection(colBOMs).Doc(id).Get(ctx); e == nil {
			bom = snap.Data()
		}
	}
	autoMat, err := h.bomMaterialPerUnit(ctx, bom, fifo)
	if err != nil {
		return 0, 0, 0, "", err
	}
	if snap, e := h.FS.Collection(colCostStandards).Doc(pid).Get(ctx); e == nil {
		d := snap.Data()
		mat = toFloat(d["materialPerUnit"])
		if mat <= 0 {
			mat = autoMat
		}
		return mat, toFloat(d["laborPerUnit"]), toFloat(d["overheadPerUnit"]), "standar", nil
	} else if !isNotFound(e) {
		return 0, 0, 0, "", e
	}
	lab, oh = h.wcUnitRates(ctx, o)
	return autoMat, lab, oh, "otomatis", nil
}

// wcUnitRates: tenaga kerja & overhead per unit = menit/unit x tarif per jam work center / 60.
func (h *Handler) wcUnitRates(ctx context.Context, o map[string]any) (float64, float64) {
	wcID := strField(o, "workCenterId")
	if wcID == "" {
		return 0, 0
	}
	snap, err := h.FS.Collection(colWorkCenters).Doc(wcID).Get(ctx)
	if err != nil {
		return 0, 0
	}
	wc := snap.Data()
	mpu := toFloat(o["minutesPerUnit"])
	return mpu / 60 * toFloat(wc["laborRatePerHour"]), mpu / 60 * toFloat(wc["overheadRatePerHour"])
}

// productionStdCost: biaya standar total per unit barang jadi (dipakai saat hasil produksi masuk stok, 5.4).
func (h *Handler) productionStdCost(ctx context.Context, o map[string]any) (float64, error) {
	m, l, oh, _, err := h.standardBreakdown(ctx, o)
	if err != nil {
		return 0, err
	}
	return round2(m + l + oh), nil
}

const stdNotFound = "biaya standar tidak ditemukan"

// ListCostStandards: GET /api/costing/standards
func (h *Handler) ListCostStandards(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colCostStandards)
	if err != nil {
		serverError(w, err)
		return
	}
	prods, err := h.idMap(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	for _, d := range list {
		pid := strField(d, "id")
		d["productId"], d["productName"], d["sku"] = pid, strField(prods[pid], "name"), strField(prods[pid], "sku")
	}
	sort.Slice(list, func(i, j int) bool { return strField(list[i], "productName") < strField(list[j], "productName") })
	writeJSON(w, http.StatusOK, list)
}

// SuggestCostStandard: GET /api/costing/standards/{productId}/suggest?workCenterId=&minutesPerUnit=
func (h *Handler) SuggestCostStandard(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("productId")
	if badID(pid) {
		writeError(w, http.StatusBadRequest, "productId tidak valid")
		return
	}
	boms, err := h.docsWhere(r.Context(), colBOMs, "productId", pid)
	if err != nil {
		serverError(w, err)
		return
	}
	bom := activeBOMOf(boms, pid, ymd(todayWIB()))
	if bom == nil {
		writeError(w, http.StatusNotFound, "produk belum memiliki BOM yang berlaku")
		return
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	mat, err := h.bomMaterialPerUnit(r.Context(), bom, s.ValuationMethod == "fifo")
	if err != nil {
		serverError(w, err)
		return
	}
	lab, oh := 0.0, 0.0
	q := r.URL.Query()
	if wcID := strings.TrimSpace(q.Get("workCenterId")); wcID != "" {
		var mpu float64
		if _, e := fmt.Sscanf(q.Get("minutesPerUnit"), "%g", &mpu); e != nil || badNumber(mpu) || mpu < 0 || mpu > 100000 {
			writeError(w, http.StatusBadRequest, "minutesPerUnit tidak valid")
			return
		}
		lab, oh = h.wcUnitRates(r.Context(), map[string]any{"workCenterId": wcID, "minutesPerUnit": mpu})
	}
	writeJSON(w, http.StatusOK, map[string]any{"productId": pid, "bomNumber": strField(bom, "bomNumber"), "materialPerUnit": round2(mat), "laborPerUnit": round2(lab), "overheadPerUnit": round2(oh)})
}

// PutCostStandard: PUT /api/costing/standards/{productId} {materialPerUnit, laborPerUnit, overheadPerUnit, note}
func (h *Handler) PutCostStandard(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("productId")
	var in struct {
		MaterialPerUnit float64 `json:"materialPerUnit"`
		LaborPerUnit    float64 `json:"laborPerUnit"`
		OverheadPerUnit float64 `json:"overheadPerUnit"`
		Note            string  `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	for _, v := range []float64{in.MaterialPerUnit, in.LaborPerUnit, in.OverheadPerUnit} {
		if badNumber(v) || v < 0 || v > 1e12 {
			writeError(w, http.StatusBadRequest, "biaya standar harus angka 0 atau lebih")
			return
		}
	}
	if badID(pid) || len(in.Note) > 300 {
		writeError(w, http.StatusBadRequest, "produk tidak valid atau catatan melebihi 300 karakter")
		return
	}
	prods, err := h.idMap(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	if _, ok := prods[pid]; !ok {
		writeError(w, http.StatusNotFound, "produk tidak ditemukan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colCostStandards).Doc(pid)
	var hist []any
	if snap, e := ref.Get(r.Context()); e == nil {
		hist = anyListToAny(snap.Data()["history"])
	}
	entry := map[string]any{"at": time.Now(), "by": u.UID, "byName": name, "material": round2(in.MaterialPerUnit), "labor": round2(in.LaborPerUnit), "overhead": round2(in.OverheadPerUnit), "note": in.Note}
	if _, err := ref.Set(r.Context(), map[string]any{
		"materialPerUnit": round2(in.MaterialPerUnit), "laborPerUnit": round2(in.LaborPerUnit), "overheadPerUnit": round2(in.OverheadPerUnit), "note": in.Note,
		"updatedAt": time.Now(), "updatedByName": name, "history": appendCap(hist, entry),
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteCostStandard: DELETE /api/costing/standards/{productId} — kembali ke perhitungan otomatis.
func (h *Handler) DeleteCostStandard(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colCostStandards, stdNotFound)
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* ------------------------------- biaya aktual order ------------------------------- */

// calcOrderCost menghitung biaya aktual vs standar, selisih, dan scrap untuk satu production order.
func (h *Handler) calcOrderCost(ctx context.Context, o map[string]any) (map[string]any, error) {
	pol, err := h.loadCostPolicy(ctx)
	if err != nil {
		return nil, err
	}
	sMat, sLab, sOH, src, err := h.standardBreakdown(ctx, o)
	if err != nil {
		return nil, err
	}
	good, scrap := toFloat(o["goodQty"]), toFloat(o["scrapQty"])
	laborRate, ohRate := 0.0, 0.0
	if wcID := strField(o, "workCenterId"); wcID != "" {
		if snap, e := h.FS.Collection(colWorkCenters).Doc(wcID).Get(ctx); e == nil {
			laborRate, ohRate = toFloat(snap.Data()["laborRatePerHour"]), toFloat(snap.Data()["overheadRatePerHour"])
		}
	}
	mins := toFloat(o["processMinutes"])
	aMat, aLab, aOH := toFloat(o["materialCost"]), mins/60*laborRate, mins/60*ohRate
	aTotal := aMat + aLab + aOH
	produced := good + scrap
	share := 0.0
	if pol.ScrapPolicy == "expense" && produced > 0 {
		share = scrap / produced
	}
	scrapCost := aTotal * share
	gMat, gLab, gOH := aMat*(1-share), aLab*(1-share), aOH*(1-share)
	goodCost := gMat + gLab + gOH
	stdUnit := sMat + sLab + sOH
	stdAbsorbed := toFloat(o["fgValue"])
	if stdAbsorbed <= 0 && good > 0 {
		stdAbsorbed = stdUnit * good
	}
	var fMat, fLab, fOH float64
	if stdUnit > 0 {
		fMat, fLab, fOH = stdAbsorbed*sMat/stdUnit, stdAbsorbed*sLab/stdUnit, stdAbsorbed*sOH/stdUnit
	}
	vMat, vLab, vOH := gMat-fMat, gLab-fLab, gOH-fOH
	vTotal := goodCost - stdAbsorbed
	vPct := 0.0
	if stdAbsorbed > 0 {
		vPct = vTotal / stdAbsorbed * 100
	}
	unit := 0.0
	if good > 0 {
		unit = goodCost / good
	}
	mats := []any{}
	for _, m := range anyList(o["materials"]) {
		net := toFloat(m["issuedQty"]) - toFloat(m["returnedQty"])
		avg := 0.0
		if net > 0 {
			avg = toFloat(m["issuedValue"]) / net
		}
		mats = append(mats, map[string]any{
			"productId": strField(m, "productId"), "name": strField(m, "name"), "uom": strField(m, "uom"), "planQty": toFloat(m["planQty"]), "usedQty": net,
			"usageVarianceQty": net - toFloat(m["planQty"]), "unitCost": round2(avg), "value": round2(toFloat(m["issuedValue"])), "usageVarianceValue": round2((net - toFloat(m["planQty"])) * avg),
		})
	}
	scrapBy := map[string]float64{}
	for _, rep := range anyList(o["reports"]) {
		if q := toFloat(rep["scrapQty"]); q > 0 {
			scrapBy[strField(rep, "scrapReason")] += q
		}
		if strField(rep, "qc") == "scrapped" {
			scrapBy["qc_reject"] += toFloat(rep["goodQty"])
		}
	}
	scrapUnit := 0.0
	if produced > 0 {
		scrapUnit = aTotal / produced
	}
	reasons := []any{}
	for k, v := range scrapBy {
		reasons = append(reasons, map[string]any{"reason": k, "qty": v, "cost": round2(v * scrapUnit)})
	}
	sort.Slice(reasons, func(i, j int) bool { return toFloat(reasons[i].(map[string]any)["qty"]) > toFloat(reasons[j].(map[string]any)["qty"]) })
	return map[string]any{
		"orderId": strField(o, "id"), "orderNumber": strField(o, "orderNumber"), "productId": strField(o, "productId"), "productName": strField(o, "productName"),
		"status": strField(o, "status"), "workCenterName": strField(o, "workCenterName"), "goodQty": good, "scrapQty": scrap, "targetQty": toFloat(o["qty"]), "processMinutes": mins,
		"standard": map[string]any{"source": src, "material": round2(sMat), "labor": round2(sLab), "overhead": round2(sOH), "unit": round2(stdUnit), "absorbed": round2(stdAbsorbed)},
		"actual":   map[string]any{"material": round2(aMat), "labor": round2(aLab), "overhead": round2(aOH), "total": round2(aTotal), "laborRate": laborRate, "overheadRate": ohRate, "goodCost": round2(goodCost), "unitCost": round2(unit)},
		"scrap":    map[string]any{"policy": pol.ScrapPolicy, "qty": scrap, "cost": round2(scrapCost), "unitCost": round2(scrapUnit), "reasons": reasons},
		"variance": map[string]any{"material": round2(vMat), "labor": round2(vLab), "overhead": round2(vOH), "total": round2(vTotal), "percent": round2(vPct), "flagged": math.Abs(vPct) > pol.VarianceThresholdPc && stdAbsorbed > 0, "threshold": pol.VarianceThresholdPc},
		"materials": mats,
		"costingId": strField(o, "costingId"), "costingNumber": strField(o, "costingNumber"),
	}, nil
}

// costJournal: jurnal rekapitulasi biaya produksi (informasional).
func costJournal(c map[string]any) []any {
	line := func(acc string, dr, cr float64) any { return map[string]any{"account": acc, "debit": round2(dr), "credit": round2(cr)} }
	act, sc, vr := c["actual"].(map[string]any), c["scrap"].(map[string]any), c["variance"].(map[string]any)
	out := []any{}
	if v := toFloat(act["labor"]); v > 0 {
		out = append(out, line("Barang Dalam Proses (WIP)", v, 0), line("Biaya Tenaga Kerja Langsung Dibebankan", 0, v))
	}
	if v := toFloat(act["overhead"]); v > 0 {
		out = append(out, line("Barang Dalam Proses (WIP)", v, 0), line("Overhead Pabrik Dibebankan", 0, v))
	}
	if v := toFloat(sc["cost"]); v > 0 {
		out = append(out, line("Beban Scrap Produksi", v, 0), line("Barang Dalam Proses (WIP)", 0, v))
	}
	if v := toFloat(vr["total"]); v > 0 {
		out = append(out, line("Selisih Biaya Produksi (Unfavorable)", v, 0), line("Barang Dalam Proses (WIP)", 0, v))
	} else if v < 0 {
		out = append(out, line("Barang Dalam Proses (WIP)", -v, 0), line("Selisih Biaya Produksi (Favorable)", 0, -v))
	}
	return out
}

// ListCostingOrders: GET /api/costing/orders?status= — ringkasan biaya order selesai/berjalan.
func (h *Handler) ListCostingOrders(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colProdOrders)
	if err != nil {
		serverError(w, err)
		return
	}
	pol, err := h.loadCostPolicy(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	only := r.URL.Query().Get("status")
	out := []map[string]any{}
	for _, o := range list {
		st := strField(o, "status")
		if (st != "completed" && st != "in_progress") || (only != "" && st != only) {
			continue
		}
		good, scrap := toFloat(o["goodQty"]), toFloat(o["scrapQty"])
		mins := toFloat(o["processMinutes"])
		laborRate, ohRate := 0.0, 0.0
		if wcID := strField(o, "workCenterId"); wcID != "" {
			if snap, e := h.FS.Collection(colWorkCenters).Doc(wcID).Get(r.Context()); e == nil {
				laborRate, ohRate = toFloat(snap.Data()["laborRatePerHour"]), toFloat(snap.Data()["overheadRatePerHour"])
			}
		}
		actual := toFloat(o["materialCost"]) + mins/60*(laborRate+ohRate)
		share := 0.0
		if pol.ScrapPolicy == "expense" && good+scrap > 0 {
			share = scrap / (good + scrap)
		}
		goodCost := actual * (1 - share)
		out = append(out, map[string]any{
			"id": strField(o, "id"), "orderNumber": strField(o, "orderNumber"), "productName": strField(o, "productName"), "status": st, "targetQty": toFloat(o["qty"]),
			"goodQty": good, "scrapQty": scrap, "actualTotal": round2(actual), "scrapCost": round2(actual * share), "stdAbsorbed": round2(toFloat(o["fgValue"])),
			"variance": round2(goodCost - toFloat(o["fgValue"])), "costingNumber": strField(o, "costingNumber"), "completedAt": o["completedAt"],
		})
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "orderNumber") > strField(out[j], "orderNumber") })
	writeJSON(w, http.StatusOK, out)
}

// GetOrderCost: GET /api/costing/orders/{id}
func (h *Handler) GetOrderCost(w http.ResponseWriter, r *http.Request) {
	ref, o, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	o["id"] = ref.ID
	c, err := h.calcOrderCost(r.Context(), o)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

const costingNotFound = "costing tidak ditemukan"

// PostCosting: POST /api/costing/orders/{id}/post — hasil costing diposting (order harus completed).
func (h *Handler) PostCosting(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, false)
	if !ok {
		return
	}
	ref, o, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	o["id"] = ref.ID
	if st := strField(o, "status"); st != "completed" {
		writeError(w, http.StatusConflict, "costing hanya dapat diposting untuk order yang sudah ditutup (status: "+st+")")
		return
	}
	if strField(o, "costingId") != "" {
		writeError(w, http.StatusConflict, "order sudah diposting ("+strField(o, "costingNumber")+"); batalkan posting untuk menghitung ulang")
		return
	}
	c, err := h.calcOrderCost(r.Context(), o)
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	c["journal"], c["note"], c["status"] = costJournal(c), note, "posted"
	c["postedAt"], c["postedDate"], c["postedBy"], c["postedByName"] = now, ymd(todayWIB()), u.UID, name
	c["history"] = []any{histEntry(u, name, "post", "", "posted", note)}
	period := todayWIB().Format("200601")
	cref, num, err := h.createNumbered(r.Context(), colCostings, "cst_"+period, "CST", period, "costingNumber", c)
	if err != nil {
		serverError(w, err)
		return
	}
	ups := []firestore.Update{
		{Path: "costingId", Value: cref.ID}, {Path: "costingNumber", Value: num},
		{Path: "history", Value: appendHist(o, histEntry(u, name, "costing_post", "completed", "completed", num))}, {Path: "updatedAt", Value: now},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, cref, http.StatusCreated)
}

// ListCostings: GET /api/costing/records
func (h *Handler) ListCostings(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colCostings)
	if err != nil {
		serverError(w, err)
		return
	}
	sortByTimeDesc(list, "postedAt")
	writeJSON(w, http.StatusOK, list)
}

// GetCosting: GET /api/costing/records/{id}
func (h *Handler) GetCosting(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCostings, costingNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// ReverseCosting: POST /api/costing/records/{id}/reverse {note} — batalkan posting agar order dapat dihitung ulang.
func (h *Handler) ReverseCosting(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colCostings, costingNotFound)
	if !ok {
		return
	}
	if strField(d, "status") != "posted" {
		writeError(w, http.StatusConflict, "costing sudah dibatalkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "reversed"}, {Path: "reversedAt", Value: now}, {Path: "reversalNote", Value: note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "reverse", "posted", "reversed", note))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"posted"}, ups); writeTxError(w, err, costingNotFound) {
		return
	}
	if oid := strField(d, "orderId"); oid != "" {
		oref := h.FS.Collection(colProdOrders).Doc(oid)
		if osnap, err := oref.Get(r.Context()); err == nil && strField(osnap.Data(), "costingId") == ref.ID {
			_, _ = oref.Update(r.Context(), []firestore.Update{
				{Path: "costingId", Value: ""}, {Path: "costingNumber", Value: ""},
				{Path: "history", Value: appendHist(osnap.Data(), histEntry(u, name, "costing_reverse", "completed", "completed", note))}, {Path: "updatedAt", Value: now},
			})
		}
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ---------------------------------- laporan ---------------------------------- */

// CostVarianceReport: GET /api/costing/reports/variance?from=&to= — rekap selisih biaya dari costing yang diposting.
func (h *Handler) CostVarianceReport(w http.ResponseWriter, r *http.Request) {
	today := ymd(todayWIB())
	from, to, msg := dateRange(r.URL.Query(), addDays(today, -89), today)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	list, err := h.listDocs(r.Context(), colCostings)
	if err != nil {
		serverError(w, err)
		return
	}
	type agg struct {
		name                                                         string
		orders                                                       int
		good, stdAbs, actual, vMat, vLab, vOH, vTot, scrapCost, scrp float64
	}
	by := map[string]*agg{}
	tot := &agg{}
	flagged := []any{}
	for _, c := range list {
		if strField(c, "status") != "posted" {
			continue
		}
		if d := strField(c, "postedDate"); d < from || d > to {
			continue
		}
		pid := strField(c, "productId")
		a := by[pid]
		if a == nil {
			a = &agg{name: strField(c, "productName")}
			by[pid] = a
		}
		act, std, vr, sc := c["actual"].(map[string]any), c["standard"].(map[string]any), c["variance"].(map[string]any), c["scrap"].(map[string]any)
		for _, x := range []*agg{a, tot} {
			x.orders++
			x.good += toFloat(c["goodQty"])
			x.stdAbs += toFloat(std["absorbed"])
			x.actual += toFloat(act["goodCost"])
			x.vMat += toFloat(vr["material"])
			x.vLab += toFloat(vr["labor"])
			x.vOH += toFloat(vr["overhead"])
			x.vTot += toFloat(vr["total"])
			x.scrapCost += toFloat(sc["cost"])
			x.scrp += toFloat(sc["qty"])
		}
		if vr["flagged"] == true {
			flagged = append(flagged, map[string]any{"costingNumber": strField(c, "costingNumber"), "orderNumber": strField(c, "orderNumber"), "productName": strField(c, "productName"), "variance": toFloat(vr["total"]), "percent": toFloat(vr["percent"])})
		}
	}
	row := func(id string, a *agg) map[string]any {
		unit := 0.0
		if a.good > 0 {
			unit = a.actual / a.good
		}
		return map[string]any{
			"productId": id, "productName": a.name, "orders": a.orders, "goodQty": a.good, "standardAbsorbed": round2(a.stdAbs), "actualCost": round2(a.actual), "actualUnitCost": round2(unit),
			"materialVariance": round2(a.vMat), "laborVariance": round2(a.vLab), "overheadVariance": round2(a.vOH), "totalVariance": round2(a.vTot), "scrapQty": a.scrp, "scrapCost": round2(a.scrapCost),
		}
	}
	rows := []map[string]any{}
	for id, a := range by {
		rows = append(rows, row(id, a))
	}
	sort.Slice(rows, func(i, j int) bool { return math.Abs(toFloat(rows[i]["totalVariance"])) > math.Abs(toFloat(rows[j]["totalVariance"])) })
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "total": row("", tot), "rows": rows, "flagged": flagged})
}

// ScrapReport: GET /api/costing/reports/scrap?from=&to= — scrap per alasan, produk, dan work center (tanggal kerja laporan hasil).
func (h *Handler) ScrapReport(w http.ResponseWriter, r *http.Request) {
	today := ymd(todayWIB())
	from, to, msg := dateRange(r.URL.Query(), addDays(today, -29), today)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	orders, err := h.listDocs(r.Context(), colProdOrders)
	if err != nil {
		serverError(w, err)
		return
	}
	type agg struct{ qty, cost float64 }
	byReason, byProduct, byWC := map[string]*agg{}, map[string]*agg{}, map[string]*agg{}
	add := func(m map[string]*agg, k string, q, c float64) {
		if m[k] == nil {
			m[k] = &agg{}
		}
		m[k].qty += q
		m[k].cost += c
	}
	totalQty, totalCost, prodQty := 0.0, 0.0, 0.0
	for _, o := range orders {
		unit := 0.0 // estimasi biaya per unit scrap
		if g := toFloat(o["goodQty"]); g > 0 && toFloat(o["fgValue"]) > 0 {
			unit = toFloat(o["fgValue"]) / g
		}
		for _, rep := range anyList(o["reports"]) {
			d := strField(rep, "workDate")
			if d < from || d > to {
				continue
			}
			prodQty += toFloat(rep["goodQty"]) + toFloat(rep["scrapQty"])
			type item struct {
				reason string
				qty    float64
			}
			var items []item
			if q := toFloat(rep["scrapQty"]); q > 0 {
				items = append(items, item{strField(rep, "scrapReason"), q})
			}
			if strField(rep, "qc") == "scrapped" {
				items = append(items, item{"qc_reject", toFloat(rep["goodQty"])})
			}
			for _, it := range items {
				c := it.qty * unit
				add(byReason, it.reason, it.qty, c)
				add(byProduct, strField(o, "productName"), it.qty, c)
				wcn := strField(o, "workCenterName")
				if wcn == "" {
					wcn = "(tanpa work center)"
				}
				add(byWC, wcn, it.qty, c)
				totalQty += it.qty
				totalCost += c
			}
		}
	}
	flat := func(m map[string]*agg, key string) []map[string]any {
		out := []map[string]any{}
		for k, a := range m {
			out = append(out, map[string]any{key: k, "qty": a.qty, "cost": round2(a.cost)})
		}
		sort.Slice(out, func(i, j int) bool { return toFloat(out[i]["qty"]) > toFloat(out[j]["qty"]) })
		return out
	}
	rate := 0.0
	if prodQty > 0 {
		rate = math.Round(totalQty/prodQty*1000) / 10
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "totalQty": totalQty, "estimatedCost": round2(totalCost), "scrapRatePct": rate,
		"byReason": flat(byReason, "reason"), "byProduct": flat(byProduct, "product"), "byWorkCenter": flat(byWC, "workCenter"),
		"note": "Biaya scrap diestimasi dari nilai barang jadi per unit pada order terkait (tanpa nilai bila belum ada hasil baik).",
	})
}
