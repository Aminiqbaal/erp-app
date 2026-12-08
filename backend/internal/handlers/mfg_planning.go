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

// 5.3 Production Planning.
//
// Alur: planner menyusun target produksi (produk, jumlah, tenggat, prioritas, work center) -> sistem menghitung kebutuhan produksi
// dari stok & produksi berjalan -> memeriksa kapasitas work center, tenaga kerja, dan material (BOM aktif) -> menyusun jadwal
// berdasarkan prioritas dengan kapasitas terbatas (finite capacity, maju dari tanggal mulai) -> diajukan untuk persetujuan bila ada
// peringatan (terlambat / material kurang / tenaga kerja kurang) -> dirilis menjadi production order -> realisasi dipantau dan jadwal
// dapat disusun ulang bila ada gangguan.
//
// status: draft -> pending_approval | approved -> released ; rejected | revision | cancelled
// Plan tanpa peringatan langsung berstatus approved saat diajukan ("jadwal diajukan untuk persetujuan jika diperlukan").
// Kapasitas work center: minutesPerDay x hari kerja (work_centers, lihat 5.5), dikurangi beban production order berjalan dan plan lain yang sudah disetujui.

const colPlans = "production_plans"

var planPriorityRank = map[string]int{"urgent": 0, "high": 1, "normal": 2, "low": 3}

type planLineIn struct {
	ProductID      string  `json:"productId"`
	TargetQty      float64 `json:"targetQty"`
	DueDate        string  `json:"dueDate"`
	Priority       string  `json:"priority"`
	WorkCenterID   string  `json:"workCenterId"`
	MinutesPerUnit float64 `json:"minutesPerUnit"`
	SetupMinutes   float64 `json:"setupMinutes"`
	Workers        int     `json:"workers"`
	Source         string  `json:"source"` // manual | sales_order | mrp
	RefNumber      string  `json:"refNumber"`
	Note           string  `json:"note"`
}

type prodPlanInput struct {
	Name        string       `json:"name"`
	StartDate   string       `json:"startDate"`
	EndDate     string       `json:"endDate"`
	IgnoreStock bool         `json:"ignoreStock"` // true: produksi sebesar target penuh (tanpa mengurangi stok & produksi berjalan)
	Notes       string       `json:"notes"`
	Lines       []planLineIn `json:"lines"`
}

func (in *prodPlanInput) validate() string {
	t := strings.TrimSpace
	in.Name, in.StartDate, in.EndDate, in.Notes = t(in.Name), t(in.StartDate), t(in.EndDate), t(in.Notes)
	today := ymd(todayWIB())
	switch {
	case in.Name == "" || len(in.Name) > 100:
		return "nama rencana wajib diisi (maks 100 karakter)"
	case in.StartDate == "" || !okDate(in.StartDate) || in.StartDate < today:
		return "tanggal mulai wajib diisi dan tidak boleh di masa lalu"
	case in.EndDate == "" || !okDate(in.EndDate) || in.EndDate < in.StartDate:
		return "tanggal akhir wajib diisi dan tidak boleh sebelum tanggal mulai"
	case func() bool { n, _ := dayDiff(in.StartDate, in.EndDate); return n > 366 }():
		return "periode rencana maksimal 366 hari"
	case len(in.Notes) > 500:
		return "catatan maksimal 500 karakter"
	case len(in.Lines) == 0 || len(in.Lines) > 100:
		return "isi 1-100 baris target produksi"
	}
	for i := range in.Lines {
		l := &in.Lines[i]
		l.ProductID, l.DueDate, l.WorkCenterID, l.RefNumber, l.Note = t(l.ProductID), t(l.DueDate), t(l.WorkCenterID), t(l.RefNumber), t(l.Note)
		if l.Priority == "" {
			l.Priority = "normal"
		}
		if l.Source != "sales_order" && l.Source != "mrp" {
			l.Source = "manual"
		}
		l.MinutesPerUnit, l.SetupMinutes = round2(l.MinutesPerUnit), round2(l.SetupMinutes)
		n := i + 1
		switch {
		case badID(l.ProductID):
			return fmt.Sprintf("baris #%d: pilih produk", n)
		case !isWhole(l.TargetQty) || l.TargetQty <= 0:
			return fmt.Sprintf("baris #%d: target harus bilangan bulat lebih dari 0", n)
		case l.DueDate == "" || !okDate(l.DueDate) || l.DueDate < in.StartDate || l.DueDate > in.EndDate:
			return fmt.Sprintf("baris #%d: tenggat harus berada dalam periode rencana (%s s/d %s)", n, in.StartDate, in.EndDate)
		case planPriorityRank[l.Priority] == 0 && l.Priority != "urgent":
			return fmt.Sprintf("baris #%d: prioritas harus urgent, high, normal, atau low", n)
		case badNumber(l.MinutesPerUnit) || l.MinutesPerUnit < 0 || l.MinutesPerUnit > 100000 || badNumber(l.SetupMinutes) || l.SetupMinutes < 0 || l.SetupMinutes > 100000:
			return fmt.Sprintf("baris #%d: menit per unit dan menit setup 0-100000", n)
		case l.Workers < 0 || l.Workers > 1000:
			return fmt.Sprintf("baris #%d: jumlah tenaga kerja 0-1000", n)
		case l.WorkCenterID != "" && badID(l.WorkCenterID):
			return fmt.Sprintf("baris #%d: work center tidak valid", n)
		case l.WorkCenterID == "" && (l.MinutesPerUnit > 0 || l.SetupMinutes > 0):
			return fmt.Sprintf("baris #%d: pilih work center bila waktu proses diisi", n)
		case len(l.RefNumber) > 60 || len(l.Note) > 200:
			return fmt.Sprintf("baris #%d: referensi maks 60 dan catatan maks 200 karakter", n)
		}
	}
	return ""
}

// wcCalendar: parameter kapasitas harian sebuah work center.
type wcCal struct {
	minutes  float64
	workDays map[int]bool
	holidays map[string]bool
}

func wcCalendarOf(wc map[string]any) wcCal {
	c := wcCal{minutes: toFloat(wc["minutesPerDay"]), workDays: map[int]bool{}, holidays: map[string]bool{}}
	if c.minutes <= 0 {
		c.minutes = 480
	}
	raw, _ := wc["workDays"].([]any)
	for _, v := range raw {
		c.workDays[int(toInt(v))] = true
	}
	if len(c.workDays) == 0 {
		for d := 1; d <= 5; d++ {
			c.workDays[d] = true
		}
	}
	for _, s := range strList(wc["holidays"]) {
		c.holidays[s] = true
	}
	return c
}

func (c wcCal) isWorkday(date string) bool {
	t, ok := parseDay(date)
	if !ok || c.holidays[date] {
		return false
	}
	wd := int(t.Weekday())
	if wd == 0 {
		wd = 7
	}
	return c.workDays[wd]
}

func openOrderStatus(st string) bool {
	return inStrs([]string{"draft", "pending_approval", "approved", "released", "in_progress"}, st)
}

// computePlan menyusun baris, jadwal, pemeriksaan kapasitas/tenaga kerja/material, dan peringatan.
func (h *Handler) computePlan(ctx context.Context, in *prodPlanInput, selfID string) (map[string]any, string, error) {
	today := ymd(todayWIB())
	prods, err := h.idMap(ctx, "products")
	if err != nil {
		return nil, "", err
	}
	boms, err := h.listDocs(ctx, colBOMs)
	if err != nil {
		return nil, "", err
	}
	wcs, err := h.idMap(ctx, colWorkCenters)
	if err != nil {
		return nil, "", err
	}
	orders, err := h.listDocs(ctx, colProdOrders)
	if err != nil {
		return nil, "", err
	}
	plans, err := h.listDocs(ctx, colPlans)
	if err != nil {
		return nil, "", err
	}
	recv, err := h.mrpReceipts(ctx, today)
	if err != nil {
		return nil, "", err
	}

	// beban kapasitas yang sudah terpakai & produksi yang sudah dijanjikan
	load := map[string]map[string]float64{} // wc -> date -> menit
	addLoad := func(wc, date string, m float64) {
		if wc == "" {
			return
		}
		if load[wc] == nil {
			load[wc] = map[string]float64{}
		}
		load[wc][date] += m
	}
	cover := map[string]float64{} // stok + produksi berjalan per produk
	if !in.IgnoreStock {
		for pid, p := range prods {
			cover[pid] = toFloat(p["stock"])
		}
	}
	for _, o := range orders {
		st := strField(o, "status")
		if !openOrderStatus(st) {
			continue
		}
		if strField(o, "planId") == selfID && selfID != "" && inStrs([]string{"draft", "pending_approval", "approved", "released"}, st) {
			continue // akan dijadwalkan ulang oleh plan ini
		}
		for _, a := range anyList(o["schedule"]) {
			addLoad(strField(o, "workCenterId"), strField(a, "date"), toFloat(a["minutes"]))
		}
		if !in.IgnoreStock {
			if rest := toFloat(o["qty"]) - toFloat(o["goodQty"]); rest > 0 {
				cover[strField(o, "productId")] += rest
			}
		}
	}
	for _, p := range plans {
		if strField(p, "id") == selfID || strField(p, "status") != "approved" {
			continue
		}
		for _, l := range anyList(p["lines"]) {
			for _, a := range anyList(l["allocations"]) {
				addLoad(strField(l, "workCenterId"), strField(a, "date"), toFloat(a["minutes"]))
			}
			if !in.IgnoreStock {
				cover[strField(l, "productId")] += toFloat(l["produceQty"])
			}
		}
	}

	type work struct {
		idx  int
		in   planLineIn
		prio int
	}
	ws := make([]work, len(in.Lines))
	for i, l := range in.Lines {
		ws[i] = work{i, l, planPriorityRank[l.Priority]}
	}
	sort.SliceStable(ws, func(a, b int) bool {
		if ws[a].prio != ws[b].prio {
			return ws[a].prio < ws[b].prio
		}
		return ws[a].in.DueDate < ws[b].in.DueDate
	})

	lines := make([]map[string]any, len(in.Lines))
	planned := map[string]map[string]float64{} // wc -> date -> menit milik rencana ini
	consumed := map[string]float64{}
	warnings := []string{}
	late, matIssue, totalProduce := 0, 0, 0.0
	for _, wk := range ws {
		l := wk.in
		n := wk.idx + 1
		p, ok := prods[l.ProductID]
		if !ok {
			return nil, fmt.Sprintf("baris #%d: produk tidak ditemukan", n), nil
		}
		pname := strField(p, "name")
		bom := activeBOMOf(boms, l.ProductID, l.DueDate)
		if bom == nil {
			bom = activeBOMOf(boms, l.ProductID, in.StartDate)
		}
		if bom == nil {
			return nil, fmt.Sprintf("baris #%d: %s tidak memiliki BOM yang berlaku; buat dan setujui BOM terlebih dahulu", n, pname), nil
		}
		var wc map[string]any
		if l.WorkCenterID != "" {
			wc = wcs[l.WorkCenterID]
			if wc == nil {
				return nil, fmt.Sprintf("baris #%d: work center tidak ditemukan", n), nil
			}
			if wc["active"] == false {
				return nil, fmt.Sprintf("baris #%d: work center %s tidak aktif", n, strField(wc, "name")), nil
			}
		}
		use := math.Min(cover[l.ProductID], l.TargetQty)
		cover[l.ProductID] -= use
		produce := l.TargetQty - use
		totalProduce += produce
		issues := []string{}
		line := map[string]any{
			"lineNo": int64(n), "productId": l.ProductID, "name": pname, "sku": strField(p, "sku"), "targetQty": int64(l.TargetQty),
			"coveredQty": use, "produceQty": int64(produce), "uom": strField(bom, "uom"),
			"bomId": strField(bom, "id"), "bomNumber": strField(bom, "bomNumber"), "bomVersion": strField(bom, "versionLabel"),
			"dueDate": l.DueDate, "priority": l.Priority, "workCenterId": l.WorkCenterID, "workCenterCode": strField(wc, "code"), "workCenterName": strField(wc, "name"),
			"minutesPerUnit": l.MinutesPerUnit, "setupMinutes": l.SetupMinutes, "workers": int64(l.Workers),
			"source": l.Source, "refNumber": l.RefNumber, "note": l.Note,
		}
		// ---- jadwal & kapasitas ----
		start, end := "", ""
		allocs := []any{}
		reqMin := 0.0
		if produce > 0 {
			reqMin = math.Ceil(l.SetupMinutes + produce*l.MinutesPerUnit)
		}
		switch {
		case produce <= 0:
			issues = append(issues, "kebutuhan tercukupi stok/produksi berjalan; tidak perlu produksi")
		case wc == nil || reqMin <= 0:
			start, end = in.StartDate, l.DueDate
			issues = append(issues, "tanpa work center/estimasi waktu: kapasitas tidak diperiksa")
		default:
			cal := wcCalendarOf(wc)
			if st := strField(wc, "status"); st == "maintenance" || st == "down" {
				issues = append(issues, "work center sedang "+st+"; jadwal bisa bergeser")
			}
			if cw := int(toInt(wc["workers"])); cw > 0 && l.Workers > cw {
				issues = append(issues, fmt.Sprintf("tenaga kerja dibutuhkan %d melebihi kapasitas work center (%d)", l.Workers, cw))
			}
			remaining := reqMin
			date := in.StartDate
			for i := 0; i < 400 && remaining > 0; i++ {
				if cal.isWorkday(date) {
					free := cal.minutes - load[l.WorkCenterID][date] - planned[l.WorkCenterID][date]
					if free > 0 {
						take := math.Min(free, remaining)
						allocs = append(allocs, map[string]any{"date": date, "minutes": take})
						if planned[l.WorkCenterID] == nil {
							planned[l.WorkCenterID] = map[string]float64{}
						}
						planned[l.WorkCenterID][date] += take
						remaining -= take
						if start == "" {
							start = date
						}
						end = date
					}
				}
				date = addDays(date, 1)
			}
			if remaining > 0 {
				issues = append(issues, "kapasitas work center tidak cukup dalam 400 hari ke depan")
				if start == "" {
					start = in.StartDate
				}
				if end == "" {
					end = in.StartDate
				}
			}
		}
		isLate := produce > 0 && end != "" && end > l.DueDate
		if isLate {
			late++
			issues = append(issues, fmt.Sprintf("selesai %s, melewati tenggat %s", end, l.DueDate))
		}
		// ---- material (BOM aktif, urut jadwal) ----
		shortages := []any{}
		if produce > 0 {
			x := &bomExplosion{prods: prods, boms: boms, date: l.DueDate, mats: map[string]*matReq{}}
			x.walk(bom, produce, 0, map[string]bool{l.ProductID: true})
			upTo := start
			if upTo == "" {
				upTo = in.StartDate
			}
			for _, pid := range x.order {
				m := x.mats[pid]
				avail := toFloat(prods[pid]["stock"])
				for _, r := range recv[pid] {
					if r.date <= upTo {
						avail += r.qty
					}
				}
				avail -= consumed[pid]
				need := round4(m.Required)
				short := round4(maxF(0, need-maxF(avail, 0)))
				consumed[pid] += need
				if short > 0 {
					shortages = append(shortages, map[string]any{"productId": pid, "name": m.Name, "uom": m.UoM, "required": need, "available": round4(maxF(avail, 0)), "shortage": short})
				}
			}
			if len(shortages) > 0 {
				matIssue++
				issues = append(issues, fmt.Sprintf("%d material kurang pada tanggal mulai produksi", len(shortages)))
			}
		}
		line["startDate"], line["endDate"], line["requiredMinutes"], line["allocations"] = start, end, reqMin, allocs
		line["late"], line["materialShortages"], line["issues"] = isLate, shortages, strsToAny(issues)
		for _, is := range issues {
			if !strings.HasPrefix(is, "kebutuhan tercukupi") && !strings.HasPrefix(is, "tanpa work center") {
				warnings = append(warnings, fmt.Sprintf("#%d %s: %s", n, pname, is))
			}
		}
		lines[wk.idx] = line
	}

	// ---- tampilan kapasitas per work center ----
	capView := []any{}
	wcIDs := make([]string, 0, len(planned))
	for id := range planned {
		wcIDs = append(wcIDs, id)
	}
	sort.Strings(wcIDs)
	for _, id := range wcIDs {
		cal := wcCalendarOf(wcs[id])
		dates := make([]string, 0, len(planned[id]))
		for d := range planned[id] {
			dates = append(dates, d)
		}
		sort.Strings(dates)
		days := make([]any, 0, len(dates))
		for _, d := range dates {
			days = append(days, map[string]any{"date": d, "capacity": cal.minutes, "other": load[id][d], "planned": planned[id][d]})
		}
		capView = append(capView, map[string]any{"workCenterId": id, "code": strField(wcs[id], "code"), "name": strField(wcs[id], "name"), "days": days})
	}
	out := make([]any, len(lines))
	for i, l := range lines {
		out[i] = l
	}
	return map[string]any{
		"name": in.Name, "startDate": in.StartDate, "endDate": in.EndDate, "ignoreStock": in.IgnoreStock, "notes": in.Notes,
		"lines": out, "capacity": capView, "warnings": strsToAny(warnings), "hasWarnings": len(warnings) > 0,
		"summary": map[string]any{"lines": int64(len(lines)), "totalProduce": totalProduce, "lateLines": int64(late), "materialIssueLines": int64(matIssue)},
		"computedAt": time.Now(),
	}, "", nil
}

func planInputFromDoc(d map[string]any) prodPlanInput {
	in := prodPlanInput{Name: strField(d, "name"), StartDate: strField(d, "startDate"), EndDate: strField(d, "endDate"), IgnoreStock: d["ignoreStock"] == true, Notes: strField(d, "notes")}
	for _, l := range anyList(d["lines"]) {
		in.Lines = append(in.Lines, planLineIn{
			ProductID: strField(l, "productId"), TargetQty: toFloat(l["targetQty"]), DueDate: strField(l, "dueDate"), Priority: strField(l, "priority"),
			WorkCenterID: strField(l, "workCenterId"), MinutesPerUnit: toFloat(l["minutesPerUnit"]), SetupMinutes: toFloat(l["setupMinutes"]),
			Workers: int(toInt(l["workers"])), Source: strField(l, "source"), RefNumber: strField(l, "refNumber"), Note: strField(l, "note"),
		})
	}
	return in
}

/* --------------------------------- handlers --------------------------------- */

const planNotFound = "rencana produksi tidak ditemukan"

func planSlim(d map[string]any) map[string]any {
	out := make(map[string]any, len(d))
	for k, v := range d {
		if k == "lines" || k == "capacity" || k == "history" || k == "warnings" {
			continue
		}
		out[k] = v
	}
	return out
}

// ListProdPlans: GET /api/production-plans
func (h *Handler) ListProdPlans(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colPlans)
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		out = append(out, planSlim(d))
	}
	sortByTimeDesc(out, "createdAt")
	writeJSON(w, http.StatusOK, out)
}

// GetProdPlan: GET /api/production-plans/{id}
func (h *Handler) GetProdPlan(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPlans, planNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// PlanSuggestions: GET /api/production-plans/suggestions?horizonDays= — usulan target dari Sales Order terbuka (produk ber-BOM).
func (h *Handler) PlanSuggestions(w http.ResponseWriter, r *http.Request) {
	days := 30
	if s := strings.TrimSpace(r.URL.Query().Get("horizonDays")); s != "" {
		if _, err := fmt.Sscanf(s, "%d", &days); err != nil || days < 7 || days > 180 {
			writeError(w, http.StatusBadRequest, "horizonDays 7-180")
			return
		}
	}
	today := ymd(todayWIB())
	sos, _, err := h.mrpSalesDemand(r.Context(), today, addDays(today, days), nil)
	if err != nil {
		serverError(w, err)
		return
	}
	boms, err := h.listDocs(r.Context(), colBOMs)
	if err != nil {
		serverError(w, err)
		return
	}
	prods, err := h.idMap(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	orders, err := h.listDocs(r.Context(), colProdOrders)
	if err != nil {
		serverError(w, err)
		return
	}
	inProd := map[string]float64{}
	for _, o := range orders {
		if inStrs([]string{"approved", "released", "in_progress"}, strField(o, "status")) {
			inProd[strField(o, "productId")] += maxF(0, toFloat(o["qty"])-toFloat(o["goodQty"]))
		}
	}
	type agg struct {
		qty  float64
		due  string
		refs []string
	}
	by := map[string]*agg{}
	order := []string{}
	for _, d := range sos {
		pid := strField(d, "productId")
		if activeBOMOf(boms, pid, strField(d, "requiredDate")) == nil && activeBOMOf(boms, pid, today) == nil {
			continue
		}
		a := by[pid]
		if a == nil {
			a = &agg{due: strField(d, "requiredDate")}
			by[pid] = a
			order = append(order, pid)
		}
		a.qty += toFloat(d["qty"])
		if dd := strField(d, "requiredDate"); dd < a.due {
			a.due = dd
		}
		a.refs = append(a.refs, strField(d, "refNumber"))
	}
	out := []map[string]any{}
	for _, pid := range order {
		a := by[pid]
		stock := toFloat(prods[pid]["stock"])
		out = append(out, map[string]any{
			"productId": pid, "name": strField(prods[pid], "name"), "demand": a.qty, "onHand": stock, "inProduction": inProd[pid],
			"suggestedQty": math.Ceil(maxF(0, a.qty-stock-inProd[pid])), "dueDate": a.due, "refs": a.refs,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) saveProdPlan(w http.ResponseWriter, r *http.Request, create bool) {
	var in prodPlanInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if create {
		d, msg, err := h.computePlan(r.Context(), &in, "")
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		now := time.Now()
		d["status"] = "draft"
		d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
		d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
		period := todayWIB().Format("200601")
		ref, _, err := h.createNumbered(r.Context(), colPlans, "pln_"+period, "PLN", period, "planNumber", d)
		if err != nil {
			serverError(w, err)
			return
		}
		h.writeDoc(w, r, ref, http.StatusCreated)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colPlans, planNotFound)
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "rencana berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	d, msg, err := h.computePlan(r.Context(), &in, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups,
		firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))},
		firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, planNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CreateProdPlan: POST /api/production-plans
func (h *Handler) CreateProdPlan(w http.ResponseWriter, r *http.Request) { h.saveProdPlan(w, r, true) }

// UpdateProdPlan: PUT /api/production-plans/{id}
func (h *Handler) UpdateProdPlan(w http.ResponseWriter, r *http.Request) { h.saveProdPlan(w, r, false) }

// DeleteProdPlan: DELETE /api/production-plans/{id}
func (h *Handler) DeleteProdPlan(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPlans, planNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected", "cancelled"}, st) {
		writeError(w, http.StatusConflict, "rencana berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SubmitProdPlan: POST /api/production-plans/{id}/submit — langsung approved bila tanpa peringatan.
func (h *Handler) SubmitProdPlan(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPlans, planNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "rencana berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	// hitung ulang agar peringatan/kapasitas mutakhir sebelum diputuskan
	in := planInputFromDoc(d)
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg+" (perbarui rencana terlebih dahulu)")
		return
	}
	fresh, msg, err := h.computePlan(r.Context(), &in, ref.ID)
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
	to, note := "pending_approval", "ada peringatan: butuh persetujuan"
	if fresh["hasWarnings"] != true {
		to, note = "approved", "otomatis disetujui (tanpa peringatan kapasitas/material/tenggat)"
	}
	ups := []firestore.Update{
		{Path: "lines", Value: fresh["lines"]}, {Path: "capacity", Value: fresh["capacity"]}, {Path: "warnings", Value: fresh["warnings"]},
		{Path: "hasWarnings", Value: fresh["hasWarnings"]}, {Path: "summary", Value: fresh["summary"]}, {Path: "computedAt", Value: time.Now()},
		{Path: "status", Value: to},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "submit", st, to, note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, planNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DecidePlan: POST /api/production-plans/{id}/{approve|reject|revise} {note}
func (h *Handler) DecidePlan(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		note, ok := noteFromBody(w, r, action != "approve")
		if !ok {
			return
		}
		ref, d, ok := h.loadDoc(w, r, colPlans, planNotFound)
		if !ok {
			return
		}
		u := middleware.FromContext(r.Context())
		if strField(d, "status") != "pending_approval" {
			writeError(w, http.StatusConflict, "rencana tidak sedang menunggu persetujuan")
			return
		}
		if strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
			writeError(w, http.StatusForbidden, "pembuat rencana tidak dapat menyetujui/menolak miliknya sendiri")
			return
		}
		to := map[string]string{"approve": "approved", "reject": "rejected", "revise": "revision"}[action]
		name, _ := h.userIdentity(r.Context(), u)
		ups := []firestore.Update{
			{Path: "status", Value: to}, {Path: "decisionNote", Value: note}, {Path: "decidedByName", Value: name}, {Path: "decidedAt", Value: time.Now()},
			{Path: "history", Value: appendHist(d, histEntry(u, name, action, "pending_approval", to, note))},
			{Path: "updatedAt", Value: time.Now()},
		}
		if err := h.txUpdateIf(r.Context(), ref, []string{"pending_approval"}, ups); writeTxError(w, err, planNotFound) {
			return
		}
		h.writeDoc(w, r, ref, http.StatusOK)
	}
}

// CancelProdPlan: POST /api/production-plans/{id}/cancel {note}
func (h *Handler) CancelProdPlan(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPlans, planNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "pending_approval", "approved"}, st) {
		writeError(w, http.StatusConflict, "rencana berstatus \""+st+"\" tidak dapat dibatalkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, planNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ReleasePlan: POST /api/production-plans/{id}/release — rencana disetujui -> production order draft per baris.
func (h *Handler) ReleasePlan(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPlans, planNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "approved" {
		writeError(w, http.StatusConflict, "hanya rencana yang sudah disetujui yang dapat dirilis (status: "+st+")")
		return
	}
	d["id"] = ref.ID
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	created := []any{}
	lines := anyList(d["lines"])
	for i, l := range lines {
		if toFloat(l["produceQty"]) <= 0 {
			continue
		}
		num, orderID, err := h.createProdOrderFromPlan(r.Context(), u, name, d, l)
		if err != nil {
			serverError(w, err)
			return
		}
		l["orderId"], l["orderNumber"] = orderID, num
		lines[i] = l
		created = append(created, num)
	}
	if len(created) == 0 {
		writeError(w, http.StatusConflict, "tidak ada baris yang perlu diproduksi (seluruh target tercukupi stok)")
		return
	}
	ups := []firestore.Update{
		{Path: "status", Value: "released"}, {Path: "releasedAt", Value: time.Now()}, {Path: "lines", Value: toAnyList(lines)}, {Path: "createdOrders", Value: created},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "release", "approved", "released", fmt.Sprint(created)))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"approved"}, ups); writeTxError(w, err, planNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// PlanProgress: GET /api/production-plans/{id}/progress — realisasi per baris dari production order terkait.
func (h *Handler) PlanProgress(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPlans, planNotFound)
	if !ok {
		return
	}
	orders, err := h.docsWhere(r.Context(), colProdOrders, "planId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	byLine := map[int64][]map[string]any{}
	for _, o := range orders {
		byLine[toInt(o["planLine"])] = append(byLine[toInt(o["planLine"])], o)
	}
	out := []map[string]any{}
	for _, l := range anyList(d["lines"]) {
		os := byLine[toInt(l["lineNo"])]
		qty, good, scrap := 0.0, 0.0, 0.0
		status := "not_released"
		nums := []string{}
		for _, o := range os {
			if strField(o, "status") == "cancelled" {
				continue
			}
			qty += toFloat(o["qty"])
			good += toFloat(o["goodQty"])
			scrap += toFloat(o["scrapQty"])
			nums = append(nums, strField(o, "orderNumber"))
			status = strField(o, "status")
		}
		pct := 0.0
		if qty > 0 {
			pct = math.Round(good / qty * 1000 / 10)
		}
		out = append(out, map[string]any{
			"lineNo": l["lineNo"], "name": strField(l, "name"), "produceQty": toFloat(l["produceQty"]), "orderQty": qty, "goodQty": good, "scrapQty": scrap,
			"percent": pct, "orders": nums, "status": status, "dueDate": strField(l, "dueDate"), "endDate": strField(l, "endDate"),
			"overdue": strField(l, "dueDate") < today && status != "completed" && status != "closed" && toFloat(l["produceQty"]) > 0,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"planId": ref.ID, "planNumber": strField(d, "planNumber"), "lines": out})
}

// ReschedulePlan: POST /api/production-plans/{id}/reschedule {note} — susun ulang jadwal setelah ada gangguan
// (work center down, material terlambat, dsb.). Production order yang belum berjalan ikut diperbarui tanggalnya.
func (h *Handler) ReschedulePlan(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPlans, planNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "approved" && st != "released" {
		writeError(w, http.StatusConflict, "penjadwalan ulang hanya untuk rencana yang disetujui/dirilis")
		return
	}
	in := planInputFromDoc(d)
	if today := ymd(todayWIB()); in.StartDate < today {
		in.StartDate = today
	}
	if in.EndDate < in.StartDate {
		in.EndDate = addDays(in.StartDate, 1)
	}
	for i := range in.Lines {
		if in.Lines[i].DueDate < in.StartDate {
			in.Lines[i].DueDate = in.StartDate
		}
		if in.Lines[i].DueDate > in.EndDate {
			in.EndDate = in.Lines[i].DueDate
		}
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	fresh, msg, err := h.computePlan(r.Context(), &in, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// pertahankan tautan production order pada baris baru & perbarui order yang belum berjalan
	oldLines := map[int64]map[string]any{}
	for _, l := range anyList(d["lines"]) {
		oldLines[toInt(l["lineNo"])] = l
	}
	newLines := anyList(fresh["lines"])
	now := time.Now()
	moved := 0
	for i, nl := range newLines {
		ol := oldLines[toInt(nl["lineNo"])]
		if ol == nil || strField(ol, "orderId") == "" {
			continue
		}
		nl["orderId"], nl["orderNumber"] = ol["orderId"], ol["orderNumber"]
		newLines[i] = nl
		oref := h.FS.Collection(colProdOrders).Doc(strField(ol, "orderId"))
		osnap, err := oref.Get(r.Context())
		if err != nil || !inStrs([]string{"draft", "approved", "released"}, strField(osnap.Data(), "status")) {
			continue
		}
		if _, err := oref.Update(r.Context(), []firestore.Update{
			{Path: "plannedStart", Value: strField(nl, "startDate")}, {Path: "plannedEnd", Value: strField(nl, "endDate")},
			{Path: "schedule", Value: nl["allocations"]}, {Path: "updatedAt", Value: now},
		}); err == nil {
			moved++
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "lines", Value: toAnyList(newLines)}, {Path: "capacity", Value: fresh["capacity"]}, {Path: "warnings", Value: fresh["warnings"]},
		{Path: "hasWarnings", Value: fresh["hasWarnings"]}, {Path: "summary", Value: fresh["summary"]}, {Path: "computedAt", Value: now},
		{Path: "startDate", Value: in.StartDate}, {Path: "endDate", Value: in.EndDate},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "reschedule", st, st, fmt.Sprintf("%s (%d production order diperbarui)", note, moved)))},
		{Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, planNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
