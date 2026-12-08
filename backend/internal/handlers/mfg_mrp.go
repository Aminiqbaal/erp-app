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

// 5.2 Material Requirements Planning (MRP).
//
// Alur: planner memasukkan demand (manual / jadwal produksi) dan/atau mengambil Sales Order terbuka -> sistem membaca BOM aktif,
// stok, safety stock, lead time, dan pesanan berjalan (PO terbuka, PR disetujui, production order berjalan) -> kebutuhan bersih
// dihitung per tanggal dan per tingkat BOM (low-level code) -> planned order (buy / make) dengan offset lead time ->
// planner meninjau/menyesuaikan -> approval -> dikonversi menjadi PR, transfer draft, atau production order draft.
//
// status run: draft -> pending_approval -> approved -> converted ; rejected | revision | cancelled
// Catatan perhitungan:
//   - Stok awal = products.stock (stok total resmi). Reservasi dokumen lain tidak dikurangkan.
//   - Sales Order tidak punya status penyelesaian: sisa permintaan = qty SO - qty stock-out terposting yang mereferensikan SO itu.
//     SO yang tanggal kirimnya (atau order+7 hari) lebih lama dari 14 hari lalu dianggap basi dan diabaikan; yang terlambat <= 14 hari dianggap jatuh tempo hari ini.
//   - Item yang punya BOM aktif pada tanggal kebutuhan => "make" (kebutuhan komponennya diturunkan pada tanggal rilis); selain itu "buy".
//   - Lead time: parameter inventory (leadTimeDays) > lead time produk > bawaan (make 3 hari, buy 7 hari).

const colMRPRuns = "mrp_runs"

type mrpDemandIn struct {
	ProductID    string  `json:"productId"`
	Qty          float64 `json:"qty"`
	RequiredDate string  `json:"requiredDate"`
	Source       string  `json:"source"` // manual | production_plan
	RefNumber    string  `json:"refNumber"`
	Note         string  `json:"note"`
}

type mrpRunInput struct {
	Name               string        `json:"name"`
	HorizonDays        int           `json:"horizonDays"`
	IncludeSalesOrders bool          `json:"includeSalesOrders"`
	IncludeSafetyStock bool          `json:"includeSafetyStock"`
	ExcludedSO         []string      `json:"excludedSO"` // "soId|productId" yang dikeluarkan planner
	Notes              string        `json:"notes"`
	Demands            []mrpDemandIn `json:"demands"`
}

func (in *mrpRunInput) validate() string {
	t := strings.TrimSpace
	in.Name, in.Notes = t(in.Name), t(in.Notes)
	if in.HorizonDays == 0 {
		in.HorizonDays = 90
	}
	today := ymd(todayWIB())
	switch {
	case in.Name == "" || len(in.Name) > 100:
		return "nama MRP run wajib diisi (maks 100 karakter)"
	case in.HorizonDays < 7 || in.HorizonDays > 365:
		return "horizon perencanaan 7-365 hari"
	case len(in.Notes) > 500:
		return "catatan maksimal 500 karakter"
	case len(in.Demands) > 200:
		return "maksimal 200 baris demand"
	case len(in.ExcludedSO) > 500:
		return "terlalu banyak demand yang dikeluarkan"
	case len(in.Demands) == 0 && !in.IncludeSalesOrders:
		return "isi minimal satu demand atau aktifkan pengambilan Sales Order terbuka"
	}
	end := addDays(today, in.HorizonDays)
	for i := range in.Demands {
		d := &in.Demands[i]
		d.ProductID, d.RequiredDate, d.RefNumber, d.Note = t(d.ProductID), t(d.RequiredDate), t(d.RefNumber), t(d.Note)
		d.Qty = round4(d.Qty)
		if d.Source != "production_plan" {
			d.Source = "manual"
		}
		n := i + 1
		switch {
		case badID(d.ProductID):
			return fmt.Sprintf("demand #%d: pilih produk", n)
		case !validQty4(d.Qty):
			return fmt.Sprintf("demand #%d: qty harus lebih dari 0", n)
		case d.RequiredDate == "" || !okDate(d.RequiredDate):
			return fmt.Sprintf("demand #%d: tanggal kebutuhan wajib (YYYY-MM-DD)", n)
		case d.RequiredDate < today || d.RequiredDate > end:
			return fmt.Sprintf("demand #%d: tanggal kebutuhan harus dari hari ini sampai %s (horizon)", n, end)
		case len(d.RefNumber) > 60 || len(d.Note) > 200:
			return fmt.Sprintf("demand #%d: referensi maks 60 dan catatan maks 200 karakter", n)
		}
	}
	return ""
}

/* ------------------------------- mesin MRP ------------------------------- */

type mrpGross struct {
	date, source, ref string
	qty               float64
}

type mrpRecv struct {
	date, ref string
	qty       float64
}

type mrpEngine struct {
	today, horizonEnd string
	safety            bool
	prods, params     map[string]map[string]any
	boms              []map[string]any
	gross             map[string][]mrpGross
	recv              map[string][]mrpRecv
	level             map[string]int
	lines             []map[string]any
	items             []map[string]any
	warnings          []string
}

func (e *mrpEngine) addGross(pid, date string, qty float64, source, ref string) {
	if date < e.today {
		date = e.today
	}
	e.gross[pid] = append(e.gross[pid], mrpGross{date: date, qty: qty, source: source, ref: ref})
}

func (e *mrpEngine) computeLevels() {
	type edge struct{ p, c string }
	var edges []edge
	for _, b := range e.boms {
		if strField(b, "status") != "approved" {
			continue
		}
		p := strField(b, "productId")
		for _, it := range anyList(b["items"]) {
			edges = append(edges, edge{p, strField(it, "productId")})
		}
	}
	for i := 0; i < 25; i++ {
		changed := false
		for _, ed := range edges {
			if e.level[ed.c] < e.level[ed.p]+1 {
				e.level[ed.c] = e.level[ed.p] + 1
				changed = true
			}
		}
		if !changed {
			break
		}
	}
}

// bomLeafReqs: kebutuhan komponen "daun" satu BOM (struktur inline diurai, BOM lain tidak diledakkan).
func bomLeafReqs(bom map[string]any, qty float64) []matReq {
	base := toFloat(bom["baseQty"])
	if base <= 0 {
		base = 1
	}
	kids := map[int][]map[string]any{}
	for _, it := range anyList(bom["items"]) {
		kids[int(toInt(it["parentLine"]))] = append(kids[int(toInt(it["parentLine"]))], it)
	}
	acc := map[string]*matReq{}
	var order []string
	var rec func(parent int, factor float64)
	rec = func(parent int, factor float64) {
		for _, it := range kids[parent] {
			req := toFloat(it["qty"]) * (1 + toFloat(it["scrapPct"])/100) * factor
			ln := int(toInt(it["lineNo"]))
			if len(kids[ln]) > 0 {
				rec(ln, req)
				continue
			}
			pid := strField(it, "productId")
			m := acc[pid]
			if m == nil {
				m = &matReq{ProductID: pid, Name: strField(it, "name"), SKU: strField(it, "sku"), UoM: strField(it, "uom")}
				acc[pid] = m
				order = append(order, pid)
			}
			m.Required += req
		}
	}
	rec(0, qty/base)
	out := make([]matReq, 0, len(order))
	for _, pid := range order {
		out = append(out, *acc[pid])
	}
	return out
}

func (e *mrpEngine) planProduct(pid string) {
	prod, par := e.prods[pid], e.params[pid]
	name := strField(prod, "name")
	stock := toFloat(prod["stock"])
	safety := 0.0
	if e.safety {
		safety = toFloat(par["safetyStock"])
	}
	minQty := toFloat(par["minOrderQty"])
	leadCfg := int(toFloat(par["leadTimeDays"]))
	if leadCfg <= 0 {
		leadCfg = int(toFloat(prod["leadTimeDays"]))
	}

	gMap, rMap := map[string]float64{}, map[string]float64{}
	dateSet := map[string]bool{}
	grossTotal, schedTotal, plannedTotal := 0.0, 0.0, 0.0
	for _, g := range e.gross[pid] {
		gMap[g.date] += g.qty
		dateSet[g.date] = true
		grossTotal += g.qty
	}
	for _, r := range e.recv[pid] {
		rMap[r.date] += r.qty
		dateSet[r.date] = true
		schedTotal += r.qty
	}
	dates := make([]string, 0, len(dateSet))
	for d := range dateSet {
		dates = append(dates, d)
	}
	sort.Strings(dates)

	projected := stock
	timeline := []map[string]any{}
	itemType := "buy"
	leadUsed := leadCfg
	for _, d := range dates {
		projected += rMap[d] - gMap[d]
		planned := 0.0
		if projected < safety-1e-9 {
			need := math.Ceil(safety - projected - 1e-9)
			if minQty > need {
				need = math.Ceil(minQty)
			}
			if need > 0 {
				planned = need
			}
		}
		if planned > 0 {
			bom := activeBOMOf(e.boms, pid, d)
			if bom == nil {
				bom = activeBOMOf(e.boms, pid, e.today)
			}
			typ, lead := "buy", leadCfg
			if bom != nil {
				typ = "make"
			}
			if lead <= 0 {
				lead = 7
				if typ == "make" {
					lead = 3
				}
			}
			itemType, leadUsed = typ, lead
			release := addDays(d, -lead)
			pastDue := release < e.today
			if pastDue {
				release = e.today
			}
			line := map[string]any{
				"productId": pid, "name": name, "sku": strField(prod, "sku"), "productType": strField(prod, "productType"),
				"type": typ, "qty": int64(planned), "uom": "", "needDate": d, "releaseDate": release, "leadTimeDays": int64(lead),
				"pastDue": pastDue, "level": int64(e.level[pid]), "supplierId": strField(par, "preferredSupplierId"),
				"fromWarehouseId": "", "toWarehouseId": "", "note": "", "adjusted": false, "excluded": false,
			}
			if bom != nil {
				line["bomId"], line["bomNumber"], line["bomVersion"], line["uom"] = strField(bom, "id"), strField(bom, "bomNumber"), strField(bom, "versionLabel"), strField(bom, "uom")
				rb := activeBOMOf(e.boms, pid, release)
				if rb == nil {
					rb = bom
				}
				for _, c := range bomLeafReqs(rb, planned) {
					e.addGross(c.ProductID, release, c.Required, "dependent", name)
				}
			}
			if pastDue {
				e.warnings = append(e.warnings, fmt.Sprintf("%s: tanggal rilis terlewati (lead time %d hari); rilis hari ini, barang diperkirakan terlambat dari %s", name, lead, d))
			}
			e.lines = append(e.lines, line)
			plannedTotal += planned
			projected += planned
		}
		if len(timeline) < 60 {
			timeline = append(timeline, map[string]any{"date": d, "gross": round4(gMap[d]), "receipts": round4(rMap[d]), "planned": planned, "projected": round4(projected)})
		}
	}
	if len(dates) > 0 && itemType == "buy" && activeBOMOf(e.boms, pid, dates[0]) != nil {
		itemType = "make"
	}
	e.items = append(e.items, map[string]any{
		"productId": pid, "name": name, "sku": strField(prod, "sku"), "level": int64(e.level[pid]), "type": itemType,
		"onHand": stock, "safetyStock": safety, "leadTimeDays": int64(leadUsed), "grossTotal": round4(grossTotal), "scheduledTotal": round4(schedTotal),
		"netRequirement": round4(maxF(0, grossTotal+safety-stock-schedTotal)), "plannedTotal": plannedTotal, "timeline": timeline,
	})
}

// salesDemand: sisa permintaan dari Sales Order (qty SO - stock-out terposting) dalam horizon.
func (h *Handler) mrpSalesDemand(ctx context.Context, today, horizonEnd string, excluded map[string]bool) ([]map[string]any, int, error) {
	sos, err := h.listDocs(ctx, "sales_orders")
	if err != nil {
		return nil, 0, err
	}
	sos = filterDemandSOs(sos)
	docs, err := h.listDocs(ctx, colStockDocs)
	if err != nil {
		return nil, 0, err
	}
	shipped := map[string]float64{}
	for _, d := range docs {
		if strField(d, "type") == "out" && strField(d, "status") == "posted" && strField(d, "refType") == "so" {
			for _, it := range anyList(d["items"]) {
				shipped[strField(d, "refId")+"|"+strField(it, "productId")] += toFloat(it["qty"])
			}
		}
	}
	cutoff := addDays(today, -14)
	stale := 0
	out := []map[string]any{}
	for _, so := range sos {
		date := strField(so, "deliveryDate")
		if date == "" {
			date = addDays(strField(so, "orderDate"), 7)
		}
		if date == "" {
			continue
		}
		if date < cutoff {
			stale++
			continue
		}
		if date < today {
			date = today
		}
		if date > horizonEnd {
			continue
		}
		for _, it := range anyList(so["items"]) {
			pid := strField(it, "productId")
			key := strField(so, "id") + "|" + pid
			// qty terkirim lewat Delivery Order dicatat pada baris SO (delivered); stock-out manual terpisah
			rest := toFloat(it["qty"]) - shipped[key] - toFloat(it["delivered"])
			if pid == "" || rest <= 0 {
				continue
			}
			out = append(out, map[string]any{
				"source": "sales_order", "refNumber": strField(so, "soNumber"), "soId": strField(so, "id"), "key": key, "productId": pid,
				"productName": strField(it, "name"), "qty": rest, "requiredDate": date, "customer": strField(so, "customerName"), "excluded": excluded[key],
			})
		}
	}
	return out, stale, nil
}

// mrpReceipts: pesanan berjalan yang akan menambah stok (PO terbuka, PR disetujui, production order berjalan).
func (h *Handler) mrpReceipts(ctx context.Context, today string) (map[string][]mrpRecv, error) {
	out := map[string][]mrpRecv{}
	clamp := func(d string) string {
		if d == "" || d < today {
			return today
		}
		return d
	}
	pos, err := h.listDocs(ctx, colPO)
	if err != nil {
		return nil, err
	}
	for _, po := range pos {
		if !inStrs([]string{"issued", "confirmed", "partially_received"}, strField(po, "status")) {
			continue
		}
		for _, it := range anyList(po["items"]) {
			if rest := toFloat(it["qty"]) - toFloat(it["receivedQty"]); rest > 0 && strField(it, "productId") != "" {
				pid := strField(it, "productId")
				out[pid] = append(out[pid], mrpRecv{date: clamp(strField(po, "expectedDate")), qty: rest, ref: strField(po, "poNumber")})
			}
		}
	}
	prs, err := h.listDocs(ctx, colPR)
	if err != nil {
		return nil, err
	}
	for _, pr := range prs {
		if strField(pr, "status") == "approved" && strField(pr, "sourcing") != "ordered" {
			for _, it := range anyList(pr["items"]) {
				if pid := strField(it, "productId"); pid != "" && toFloat(it["qty"]) > 0 {
					out[pid] = append(out[pid], mrpRecv{date: clamp(strField(pr, "requiredDate")), qty: toFloat(it["qty"]), ref: strField(pr, "prNumber")})
				}
			}
		}
	}
	pros, err := h.listDocs(ctx, colProdOrders)
	if err != nil {
		return nil, err
	}
	for _, po := range pros {
		if !inStrs([]string{"approved", "released", "in_progress"}, strField(po, "status")) {
			continue
		}
		if rest := toFloat(po["qty"]) - toFloat(po["goodQty"]); rest > 0 && strField(po, "productId") != "" {
			pid := strField(po, "productId")
			out[pid] = append(out[pid], mrpRecv{date: clamp(strField(po, "dueDate")), qty: rest, ref: strField(po, "orderNumber")})
		}
	}
	return out, nil
}

// computeMRP menjalankan perhitungan dan mengembalikan field hasil untuk disimpan pada dokumen run.
func (h *Handler) computeMRP(ctx context.Context, in *mrpRunInput) (map[string]any, string, error) {
	today := ymd(todayWIB())
	end := addDays(today, in.HorizonDays)
	prods, err := h.idMap(ctx, "products")
	if err != nil {
		return nil, "", err
	}
	params, err := h.idMap(ctx, colInvParams)
	if err != nil {
		return nil, "", err
	}
	boms, err := h.listDocs(ctx, colBOMs)
	if err != nil {
		return nil, "", err
	}
	recv, err := h.mrpReceipts(ctx, today)
	if err != nil {
		return nil, "", err
	}
	e := &mrpEngine{
		today: today, horizonEnd: end, safety: in.IncludeSafetyStock, prods: prods, params: params, boms: boms,
		gross: map[string][]mrpGross{}, recv: recv, level: map[string]int{},
	}
	demands := []map[string]any{}
	for i, d := range in.Demands {
		p, ok := prods[d.ProductID]
		if !ok {
			return nil, fmt.Sprintf("demand #%d: produk tidak ditemukan", i+1), nil
		}
		e.addGross(d.ProductID, d.RequiredDate, d.Qty, d.Source, d.RefNumber)
		demands = append(demands, map[string]any{
			"source": d.Source, "refNumber": d.RefNumber, "productId": d.ProductID, "productName": strField(p, "name"),
			"qty": d.Qty, "requiredDate": d.RequiredDate, "note": d.Note,
		})
	}
	stale := 0
	if in.IncludeSalesOrders {
		excl := map[string]bool{}
		for _, k := range in.ExcludedSO {
			excl[k] = true
		}
		so, st, err := h.mrpSalesDemand(ctx, today, end, excl)
		if err != nil {
			return nil, "", err
		}
		stale = st
		for _, d := range so {
			pid := strField(d, "productId")
			p, ok := prods[pid]
			if !ok {
				continue
			}
			d["productName"] = strField(p, "name")
			if d["excluded"] != true {
				e.addGross(pid, strField(d, "requiredDate"), toFloat(d["qty"]), "sales_order", strField(d, "refNumber"))
			}
			demands = append(demands, d)
		}
		if stale > 0 {
			e.warnings = append(e.warnings, fmt.Sprintf("%d Sales Order dengan tanggal kirim > 14 hari lalu dan belum ada stock-out diabaikan (dianggap basi)", stale))
		}
	}
	if len(e.gross) == 0 {
		return nil, "tidak ada kebutuhan untuk dihitung (demand kosong atau seluruh Sales Order dikeluarkan/sudah terpenuhi)", nil
	}
	e.computeLevels()
	done := map[string]bool{}
	for L := 0; L <= 30; L++ {
		var pids []string
		for pid := range e.gross {
			if e.level[pid] == L && !done[pid] {
				pids = append(pids, pid)
			}
		}
		sort.Slice(pids, func(i, j int) bool { return strField(prods[pids[i]], "name") < strField(prods[pids[j]], "name") })
		for _, pid := range pids {
			e.planProduct(pid)
			done[pid] = true
		}
	}
	for pid := range e.gross { // pengaman bila ada anomali tingkat (mis. referensi melingkar)
		if !done[pid] {
			e.planProduct(pid)
			done[pid] = true
			e.warnings = append(e.warnings, "struktur BOM tidak konsisten pada "+strField(prods[pid], "name")+"; periksa referensi melingkar")
		}
	}
	if len(e.lines) > 400 {
		return nil, "hasil MRP melebihi 400 planned order; persempit horizon atau demand", nil
	}
	sort.SliceStable(e.lines, func(i, j int) bool {
		if a, b := strField(e.lines[i], "releaseDate"), strField(e.lines[j], "releaseDate"); a != b {
			return a < b
		}
		return strField(e.lines[i], "name") < strField(e.lines[j], "name")
	})
	lines := make([]any, len(e.lines))
	buy, make_ := 0, 0
	for i, l := range e.lines {
		l["lineNo"] = int64(i + 1)
		lines[i] = l
		if l["type"] == "make" {
			make_++
		} else {
			buy++
		}
	}
	sort.SliceStable(e.items, func(i, j int) bool { return toInt(e.items[i]["level"]) < toInt(e.items[j]["level"]) })
	manual := make([]any, len(in.Demands))
	for i, d := range in.Demands {
		manual[i] = map[string]any{"productId": d.ProductID, "qty": d.Qty, "requiredDate": d.RequiredDate, "source": d.Source, "refNumber": d.RefNumber, "note": d.Note}
	}
	ex := make([]any, len(in.ExcludedSO))
	for i, k := range in.ExcludedSO {
		ex[i] = k
	}
	return map[string]any{
		"name": in.Name, "horizonDays": int64(in.HorizonDays), "horizonStart": today, "horizonEnd": end,
		"includeSalesOrders": in.IncludeSalesOrders, "includeSafetyStock": in.IncludeSafetyStock, "excludedSO": ex, "notes": in.Notes,
		"inputDemands": manual, "demands": toAnyList(demands), "lines": lines, "items": toAnyList(e.items), "warnings": strsToAny(e.warnings),
		"summary": map[string]any{"total": int64(len(lines)), "buy": int64(buy), "make": int64(make_), "transfer": int64(0)}, "computedAt": time.Now(),
	}, "", nil
}

func strsToAny(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}

/* --------------------------------- handlers --------------------------------- */

const mrpNotFound = "MRP run tidak ditemukan"

func mrpSlim(d map[string]any) map[string]any {
	out := make(map[string]any, len(d))
	for k, v := range d {
		if k == "lines" || k == "items" || k == "demands" || k == "inputDemands" || k == "history" {
			continue
		}
		out[k] = v
	}
	return out
}

// ListMRPRuns: GET /api/mrp/runs
func (h *Handler) ListMRPRuns(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colMRPRuns)
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		out = append(out, mrpSlim(d))
	}
	sortByTimeDesc(out, "createdAt")
	writeJSON(w, http.StatusOK, out)
}

// GetMRPRun: GET /api/mrp/runs/{id}
func (h *Handler) GetMRPRun(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colMRPRuns, mrpNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateMRPRun: POST /api/mrp/runs — menghitung MRP dan menyimpannya sebagai draft.
func (h *Handler) CreateMRPRun(w http.ResponseWriter, r *http.Request) {
	var in mrpRunInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	d, msg, err := h.computeMRP(r.Context(), &in)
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
	period := todayWIB().Format("200601")
	ref, _, err := h.createNumbered(r.Context(), colMRPRuns, "mrp_"+period, "MRP", period, "runNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateMRPRun: PUT /api/mrp/runs/{id} — ubah masukan lalu hitung ulang (draft/revision). Penyesuaian manual direset.
func (h *Handler) UpdateMRPRun(w http.ResponseWriter, r *http.Request) {
	var in mrpRunInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colMRPRuns, mrpNotFound)
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "MRP run berstatus \""+st+"\" tidak dapat dihitung ulang")
		return
	}
	d, msg, err := h.computeMRP(r.Context(), &in)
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
		firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "recalc", st, st, "perhitungan ulang"))},
		firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, mrpNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteMRPRun: DELETE /api/mrp/runs/{id}
func (h *Handler) DeleteMRPRun(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colMRPRuns, mrpNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected", "cancelled"}, st) {
		writeError(w, http.StatusConflict, "MRP run berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type mrpLineAdj struct {
	LineNo          int     `json:"lineNo"`
	Type            string  `json:"type"`
	Qty             float64 `json:"qty"`
	NeedDate        string  `json:"needDate"`
	ReleaseDate     string  `json:"releaseDate"`
	SupplierID      string  `json:"supplierId"`
	FromWarehouseID string  `json:"fromWarehouseId"`
	ToWarehouseID   string  `json:"toWarehouseId"`
	Excluded        bool    `json:"excluded"`
	Note            string  `json:"note"`
}

func mrpSummary(lines []map[string]any) map[string]any {
	buy, mk, tr, total := 0, 0, 0, 0
	for _, l := range lines {
		if l["excluded"] == true {
			continue
		}
		total++
		switch strField(l, "type") {
		case "make":
			mk++
		case "transfer":
			tr++
		default:
			buy++
		}
	}
	return map[string]any{"total": int64(total), "buy": int64(buy), "make": int64(mk), "transfer": int64(tr)}
}

// AdjustMRPRun: POST /api/mrp/runs/{id}/adjust {lines:[...]} — planner menyesuaikan usulan (qty, tanggal, jenis, supplier, hapus).
func (h *Handler) AdjustMRPRun(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lines []mrpLineAdj `json:"lines"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colMRPRuns, mrpNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "usulan hanya dapat disesuaikan saat draft/revisi")
		return
	}
	if len(in.Lines) == 0 {
		writeError(w, http.StatusBadRequest, "tidak ada perubahan")
		return
	}
	adj := map[int]mrpLineAdj{}
	for _, a := range in.Lines {
		adj[a.LineNo] = a
	}
	whs, err := h.idMap(r.Context(), colWarehouses)
	if err != nil {
		serverError(w, err)
		return
	}
	boms, err := h.listDocs(r.Context(), colBOMs)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	lines := anyList(d["lines"])
	changed := 0
	for i, l := range lines {
		a, has := adj[int(toInt(l["lineNo"]))]
		if !has {
			continue
		}
		n := int(toInt(l["lineNo"]))
		if a.Type != "buy" && a.Type != "make" && a.Type != "transfer" {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("baris %d: jenis harus buy, make, atau transfer", n))
			return
		}
		if !isWhole(a.Qty) || a.Qty < 0 {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("baris %d: qty harus bilangan bulat >= 0", n))
			return
		}
		a.NeedDate, a.ReleaseDate, a.Note = strings.TrimSpace(a.NeedDate), strings.TrimSpace(a.ReleaseDate), strings.TrimSpace(a.Note)
		if a.NeedDate == "" || a.ReleaseDate == "" || !okDate(a.NeedDate) || !okDate(a.ReleaseDate) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("baris %d: tanggal kebutuhan dan rilis wajib (YYYY-MM-DD)", n))
			return
		}
		if a.ReleaseDate > a.NeedDate {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("baris %d: tanggal rilis tidak boleh setelah tanggal kebutuhan", n))
			return
		}
		if len(a.Note) > 200 {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("baris %d: catatan maksimal 200 karakter", n))
			return
		}
		pid := strField(l, "productId")
		switch a.Type {
		case "make":
			bom := activeBOMOf(boms, pid, a.ReleaseDate)
			if bom == nil {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("baris %d: tidak ada BOM yang berlaku pada %s untuk dijadikan produksi", n, a.ReleaseDate))
				return
			}
			l["bomId"], l["bomNumber"], l["bomVersion"], l["uom"] = strField(bom, "id"), strField(bom, "bomNumber"), strField(bom, "versionLabel"), strField(bom, "uom")
		case "transfer":
			if !a.Excluded && a.Qty > 0 {
				f, t := whs[a.FromWarehouseID], whs[a.ToWarehouseID]
				if f == nil || t == nil || a.FromWarehouseID == a.ToWarehouseID {
					writeError(w, http.StatusBadRequest, fmt.Sprintf("baris %d: pilih gudang asal dan tujuan yang berbeda untuk transfer", n))
					return
				}
				l["fromWarehouseName"], l["toWarehouseName"] = strField(f, "name"), strField(t, "name")
			}
		}
		l["type"], l["qty"], l["needDate"], l["releaseDate"] = a.Type, int64(a.Qty), a.NeedDate, a.ReleaseDate
		l["supplierId"], l["fromWarehouseId"], l["toWarehouseId"], l["note"] = strings.TrimSpace(a.SupplierID), a.FromWarehouseID, a.ToWarehouseID, a.Note
		l["excluded"] = a.Excluded || a.Qty == 0
		l["pastDue"] = a.ReleaseDate < today
		l["adjusted"] = true
		lines[i] = l
		changed++
	}
	if changed == 0 {
		writeError(w, http.StatusBadRequest, "nomor baris tidak ditemukan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "lines", Value: toAnyList(lines)}, {Path: "summary", Value: mrpSummary(lines)},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "adjust", st, st, fmt.Sprintf("%d baris disesuaikan", changed)))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, mrpNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitMRPRun: POST /api/mrp/runs/{id}/submit
func (h *Handler) SubmitMRPRun(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colMRPRuns, mrpNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "MRP run berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	if toInt(mrpSummary(anyList(d["lines"]))["total"]) == 0 {
		writeError(w, http.StatusBadRequest, "tidak ada planned order aktif untuk diajukan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "pending_approval"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "submit", st, "pending_approval", ""))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, mrpNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DecideMRPRun: POST /api/mrp/runs/{id}/{approve|reject|revise} {note}
func (h *Handler) DecideMRPRun(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		note, ok := noteFromBody(w, r, action != "approve")
		if !ok {
			return
		}
		ref, d, ok := h.loadDoc(w, r, colMRPRuns, mrpNotFound)
		if !ok {
			return
		}
		u := middleware.FromContext(r.Context())
		if strField(d, "status") != "pending_approval" {
			writeError(w, http.StatusConflict, "MRP run tidak sedang menunggu persetujuan")
			return
		}
		if strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
			writeError(w, http.StatusForbidden, "pembuat MRP run tidak dapat menyetujui/menolak miliknya sendiri")
			return
		}
		to := map[string]string{"approve": "approved", "reject": "rejected", "revise": "revision"}[action]
		name, _ := h.userIdentity(r.Context(), u)
		ups := []firestore.Update{
			{Path: "status", Value: to}, {Path: "decisionNote", Value: note}, {Path: "decidedBy", Value: u.UID}, {Path: "decidedByName", Value: name}, {Path: "decidedAt", Value: time.Now()},
			{Path: "history", Value: appendHist(d, histEntry(u, name, action, "pending_approval", to, note))},
			{Path: "updatedAt", Value: time.Now()},
		}
		if err := h.txUpdateIf(r.Context(), ref, []string{"pending_approval"}, ups); writeTxError(w, err, mrpNotFound) {
			return
		}
		h.writeDoc(w, r, ref, http.StatusOK)
	}
}

// CancelMRPRun: POST /api/mrp/runs/{id}/cancel {note}
func (h *Handler) CancelMRPRun(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colMRPRuns, mrpNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "pending_approval", "approved"}, st) {
		writeError(w, http.StatusConflict, "MRP run berstatus \""+st+"\" tidak dapat dibatalkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, mrpNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ConvertMRPRun: POST /api/mrp/runs/{id}/convert {costCenterId, category} — planned order disetujui -> dokumen operasional draft.
func (h *Handler) ConvertMRPRun(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CostCenterID string `json:"costCenterId"`
		Category     string `json:"category"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colMRPRuns, mrpNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "approved" {
		writeError(w, http.StatusConflict, "hanya MRP run yang sudah disetujui yang dapat dikonversi (status: "+st+")")
		return
	}
	var buy, make_, transfer []map[string]any
	for _, l := range anyList(d["lines"]) {
		if l["excluded"] == true || toFloat(l["qty"]) <= 0 {
			continue
		}
		switch strField(l, "type") {
		case "make":
			make_ = append(make_, l)
		case "transfer":
			transfer = append(transfer, l)
		default:
			buy = append(buy, l)
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	created, warnings := []any{}, []any{}
	runNo := strField(d, "runNumber")

	if len(buy) > 0 {
		cc, msg, err := h.loadCostCenter(r.Context(), strings.TrimSpace(in.CostCenterID))
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			writeError(w, http.StatusBadRequest, "cost center PR: "+msg)
			return
		}
		today := ymd(todayWIB())
		required := ""
		pri := make([]prItemInput, 0, len(buy))
		for _, l := range buy {
			nd := strField(l, "needDate")
			if required == "" || nd < required {
				required = nd
			}
			pri = append(pri, prItemInput{ProductID: strField(l, "productId"), ItemType: "goods", Qty: toFloat(l["qty"])})
		}
		if required < today {
			required = today
		}
		items, total, msg2, err := h.buildPRItems(r.Context(), pri)
		if err != nil {
			serverError(w, err)
			return
		}
		if msg2 != "" {
			writeError(w, http.StatusBadRequest, msg2)
			return
		}
		td := todayWIB()
		period := td.Format("200601")
		_, num, err := h.createNumbered(r.Context(), colPR, "pr_"+period, "PR", period, "prNumber", map[string]any{
			"costCenterId": strings.TrimSpace(in.CostCenterID), "costCenterCode": strField(cc, "code"), "costCenterName": strField(cc, "name"),
			"department": "", "requiredDate": required, "priority": "normal", "category": strings.TrimSpace(in.Category),
			"purpose": "Kebutuhan material hasil MRP " + runNo, "notes": "", "items": items, "estimatedTotal": total,
			"status": "draft", "sourcing": "open", "requestDate": ymd(td), "budgetYear": int64(td.Year()),
			"history":   []any{histEntry(u, name, "create", "", "draft", "dari "+runNo)},
			"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name, "createdByEmail": u.Email,
		})
		if err != nil {
			serverError(w, err)
			return
		}
		created = append(created, "PR "+num)
	}

	groups := map[string][]map[string]any{}
	for _, l := range transfer {
		k := strField(l, "fromWarehouseId") + "|" + strField(l, "toWarehouseId")
		groups[k] = append(groups[k], l)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts := strings.Split(k, "|")
		var items []trLineIn
		for _, l := range groups[k] {
			fromBin, toBin, msg := h.autoBins(r.Context(), parts[0], parts[1], strField(l, "productId"), toFloat(l["qty"]))
			if msg != "" {
				warnings = append(warnings, strField(l, "name")+": "+msg)
				continue
			}
			items = append(items, trLineIn{ProductID: strField(l, "productId"), FromBinID: fromBin, ToBinID: toBin, Qty: toFloat(l["qty"])})
		}
		if len(items) == 0 {
			continue
		}
		ti := transferInput{FromWarehouseID: parts[0], ToWarehouseID: parts[1], Notes: "Dari " + runNo, Items: items}
		td, msg, err := h.buildTransfer(r.Context(), &ti)
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			warnings = append(warnings, "transfer: "+msg)
			continue
		}
		td["status"], td["discrepancyStatus"] = "draft", "none"
		td["history"] = []any{histEntry(u, name, "create", "", "draft", "dari "+runNo)}
		td["createdAt"], td["updatedAt"], td["createdBy"], td["createdByName"] = now, now, u.UID, name
		period := todayWIB().Format("200601")
		_, num, err := h.createNumbered(r.Context(), colTransfers, "trf_"+period, "TRF", period, "transferNumber", td)
		if err != nil {
			serverError(w, err)
			return
		}
		created = append(created, "Transfer "+num)
	}

	if len(make_) > 0 {
		nums, warns, err := h.createProdOrdersFromMRP(r.Context(), u, name, d, make_)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, n := range nums {
			created = append(created, n)
		}
		for _, wmsg := range warns {
			warnings = append(warnings, wmsg)
		}
	}
	if len(created) == 0 {
		writeError(w, http.StatusConflict, "tidak ada dokumen yang dapat dibuat: "+fmt.Sprint(warnings))
		return
	}
	ups := []firestore.Update{
		{Path: "status", Value: "converted"}, {Path: "convertedAt", Value: now}, {Path: "createdDocs", Value: created}, {Path: "convertWarnings", Value: warnings},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "convert", "approved", "converted", fmt.Sprint(created)))},
		{Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"approved"}, ups); writeTxError(w, err, mrpNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
