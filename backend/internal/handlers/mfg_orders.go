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

// 5.4 Work Order & Production Order.
//
// status : draft -> pending_approval | approved -> released -> in_progress -> completed ; rejected | revision | cancelled
//   - Order yang berasal dari rencana produksi / MRP (sudah disetujui di hulu) langsung approved saat diajukan.
//   - Rilis (release) mensyaratkan gudang, kesiapan material di gudang, dan kapasitas work center.
//   - Pengambilan material (issue) memposting stok keluar (alasan "production") dan mencatat nilainya (WIP).
//   - Pelaporan hasil memposting stok masuk barang jadi pada biaya standar; produk yang wajib inspeksi (5.6) ditahan
//     (belum masuk stok) sampai ada keputusan QC.
//   - Penutupan: tidak ada inspeksi tertunda, ada laporan hasil, dan hasil+scrap memenuhi target (atau short-close dengan alasan).
// Material order = komponen langsung BOM aktif (struktur inline diurai); sub-rakitan yang punya BOM sendiri
// diproduksi lewat order terpisah (konsisten dengan MRP), kuantitas material dibulatkan ke atas ke bilangan bulat.

const prodOverTolerancePct = 10.0

var prodOpenStatuses = []string{"draft", "pending_approval", "approved", "released", "in_progress"}

type prodOrderInput struct {
	ProductID      string  `json:"productId"`
	Qty            float64 `json:"qty"`
	DueDate        string  `json:"dueDate"`
	PlannedStart   string  `json:"plannedStart"`
	Priority       string  `json:"priority"`
	WarehouseID    string  `json:"warehouseId"`
	WorkCenterID   string  `json:"workCenterId"`
	MinutesPerUnit float64 `json:"minutesPerUnit"`
	SetupMinutes   float64 `json:"setupMinutes"`
	Notes          string  `json:"notes"`
}

type prodOrderSpec struct {
	prodOrderInput
	PlanID, PlanNumber, MRPRunID, MRPRunNumber, Source string
	PlanLine                                           int64
	Schedule                                           []any // jadwal siap pakai (dari rencana produksi)
	PlannedEnd                                         string
}

func (in *prodOrderInput) validate(strictDates bool) string {
	t := strings.TrimSpace
	in.ProductID, in.DueDate, in.PlannedStart, in.WarehouseID, in.WorkCenterID, in.Notes = t(in.ProductID), t(in.DueDate), t(in.PlannedStart), t(in.WarehouseID), t(in.WorkCenterID), t(in.Notes)
	today := ymd(todayWIB())
	if in.PlannedStart == "" {
		in.PlannedStart = today
	}
	if in.Priority == "" {
		in.Priority = "normal"
	}
	in.MinutesPerUnit, in.SetupMinutes = round2(in.MinutesPerUnit), round2(in.SetupMinutes)
	switch {
	case badID(in.ProductID):
		return "pilih produk yang akan diproduksi"
	case !isWhole(in.Qty) || in.Qty <= 0 || in.Qty > 1_000_000:
		return "jumlah produksi harus bilangan bulat lebih dari 0"
	case in.DueDate == "" || !okDate(in.DueDate):
		return "tenggat wajib diisi (YYYY-MM-DD)"
	case !okDate(in.PlannedStart):
		return "tanggal mulai tidak valid"
	case strictDates && in.PlannedStart < today:
		return "tanggal mulai tidak boleh di masa lalu"
	case in.DueDate < in.PlannedStart:
		return "tenggat tidak boleh sebelum tanggal mulai"
	case planPriorityRank[in.Priority] == 0 && in.Priority != "urgent":
		return "prioritas harus urgent, high, normal, atau low"
	case badNumber(in.MinutesPerUnit) || in.MinutesPerUnit < 0 || in.MinutesPerUnit > 100000 || badNumber(in.SetupMinutes) || in.SetupMinutes < 0 || in.SetupMinutes > 100000:
		return "menit per unit dan menit setup 0-100000"
	case in.WarehouseID != "" && badID(in.WarehouseID), in.WorkCenterID != "" && badID(in.WorkCenterID):
		return "gudang/work center tidak valid"
	case in.WorkCenterID == "" && (in.MinutesPerUnit > 0 || in.SetupMinutes > 0):
		return "pilih work center bila waktu proses diisi"
	case len(in.Notes) > 500:
		return "catatan maksimal 500 karakter"
	}
	return ""
}

// loadOpenLoads: beban kapasitas (menit per tanggal) satu work center dari production order terbuka & rencana disetujui.
func (h *Handler) wcLoads(ctx context.Context, wcID, excludeOrderID string) (map[string]float64, error) {
	load := map[string]float64{}
	orders, err := h.docsWhere(ctx, colProdOrders, "workCenterId", wcID)
	if err != nil {
		return nil, err
	}
	for _, o := range orders {
		if strField(o, "id") == excludeOrderID || !inStrs([]string{"approved", "released", "in_progress"}, strField(o, "status")) {
			continue
		}
		for _, a := range anyList(o["schedule"]) {
			load[strField(a, "date")] += toFloat(a["minutes"])
		}
	}
	plans, err := h.listDocs(ctx, colPlans)
	if err != nil {
		return nil, err
	}
	for _, p := range plans {
		if strField(p, "status") != "approved" {
			continue
		}
		for _, l := range anyList(p["lines"]) {
			if strField(l, "workCenterId") != wcID {
				continue
			}
			for _, a := range anyList(l["allocations"]) {
				load[strField(a, "date")] += toFloat(a["minutes"])
			}
		}
	}
	return load, nil
}

// allocateCapacity menjadwalkan reqMin menit pada work center mulai tanggal from (kapasitas terbatas).
func (h *Handler) allocateCapacity(ctx context.Context, wc map[string]any, wcID string, reqMin float64, from, excludeOrderID string) ([]any, string, string, bool, error) {
	load, err := h.wcLoads(ctx, wcID, excludeOrderID)
	if err != nil {
		return nil, "", "", false, err
	}
	cal := wcCalendarOf(wc)
	allocs := []any{}
	start, end := "", ""
	remaining := reqMin
	date := from
	for i := 0; i < 400 && remaining > 0; i++ {
		if cal.isWorkday(date) {
			if free := cal.minutes - load[date]; free > 0 {
				take := math.Min(free, remaining)
				allocs = append(allocs, map[string]any{"date": date, "minutes": take})
				remaining -= take
				if start == "" {
					start = date
				}
				end = date
			}
		}
		date = addDays(date, 1)
	}
	return allocs, start, end, remaining <= 0, nil
}

// buildProdOrder memvalidasi master & menyusun dokumen production order (tanpa status/nomor).
func (h *Handler) buildProdOrder(ctx context.Context, sp *prodOrderSpec, selfID string) (map[string]any, string, error) {
	prods, err := h.idMap(ctx, "products")
	if err != nil {
		return nil, "", err
	}
	p, ok := prods[sp.ProductID]
	if !ok {
		return nil, "produk tidak ditemukan", nil
	}
	boms, err := h.docsWhere(ctx, colBOMs, "productId", sp.ProductID)
	if err != nil {
		return nil, "", err
	}
	today := ymd(todayWIB())
	bom := activeBOMOf(boms, sp.ProductID, sp.PlannedStart)
	if bom == nil {
		bom = activeBOMOf(boms, sp.ProductID, today)
	}
	if bom == nil {
		bom = activeBOMOf(boms, sp.ProductID, sp.DueDate)
	}
	if bom == nil {
		return nil, strField(p, "name") + " tidak memiliki BOM yang berlaku; buat dan setujui BOM terlebih dahulu", nil
	}
	whName := ""
	if sp.WarehouseID != "" {
		wh, err := h.FS.Collection(colWarehouses).Doc(sp.WarehouseID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "gudang tidak ditemukan", nil
			}
			return nil, "", err
		}
		if wh.Data()["active"] == false {
			return nil, "gudang tidak aktif", nil
		}
		whName = strField(wh.Data(), "name")
	}
	var wc map[string]any
	if sp.WorkCenterID != "" {
		snap, err := h.FS.Collection(colWorkCenters).Doc(sp.WorkCenterID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "work center tidak ditemukan", nil
			}
			return nil, "", err
		}
		wc = snap.Data()
		if wc["active"] == false {
			return nil, "work center " + strField(wc, "name") + " tidak aktif", nil
		}
	}
	reqMin := 0.0
	if sp.WorkCenterID != "" {
		reqMin = math.Ceil(sp.SetupMinutes + sp.Qty*sp.MinutesPerUnit)
	}
	schedule, start, end := sp.Schedule, sp.PlannedStart, sp.PlannedEnd
	if schedule == nil {
		schedule = []any{}
		if wc != nil && reqMin > 0 {
			al, s, e, fits, err := h.allocateCapacity(ctx, wc, sp.WorkCenterID, reqMin, sp.PlannedStart, selfID)
			if err != nil {
				return nil, "", err
			}
			if !fits {
				return nil, "kapasitas work center tidak cukup dalam 400 hari ke depan", nil
			}
			schedule, start, end = al, s, e
		}
	}
	if end == "" {
		end = start
	}
	mats := []any{}
	for _, c := range bomLeafReqs(bom, sp.Qty) {
		q := math.Ceil(round4(c.Required))
		if q <= 0 {
			continue
		}
		mats = append(mats, map[string]any{
			"productId": c.ProductID, "name": c.Name, "sku": c.SKU, "uom": c.UoM, "planQty": int64(q),
			"issuedQty": int64(0), "returnedQty": int64(0), "issuedValue": 0.0,
		})
	}
	if len(mats) == 0 {
		return nil, "BOM tidak memiliki kebutuhan material", nil
	}
	return map[string]any{
		"productId": sp.ProductID, "productName": strField(p, "name"), "sku": strField(p, "sku"), "qty": int64(sp.Qty), "uom": strField(bom, "uom"),
		"bomId": strField(bom, "id"), "bomNumber": strField(bom, "bomNumber"), "bomVersion": strField(bom, "versionLabel"),
		"dueDate": sp.DueDate, "plannedStart": start, "plannedEnd": end, "priority": sp.Priority,
		"warehouseId": sp.WarehouseID, "warehouseName": whName,
		"workCenterId": sp.WorkCenterID, "workCenterCode": strField(wc, "code"), "workCenterName": strField(wc, "name"),
		"minutesPerUnit": sp.MinutesPerUnit, "setupMinutes": sp.SetupMinutes, "requiredMinutes": reqMin, "schedule": schedule,
		"materials": mats, "notes": sp.Notes, "source": sp.Source,
		"planId": sp.PlanID, "planNumber": sp.PlanNumber, "planLine": sp.PlanLine, "mrpRunId": sp.MRPRunID, "mrpRunNumber": sp.MRPRunNumber,
		"goodQty": int64(0), "scrapQty": int64(0), "reworkQty": int64(0), "pendingQcQty": int64(0),
		"processMinutes": 0.0, "materialCost": 0.0, "fgValue": 0.0, "reports": []any{}, "issueLog": []any{},
	}, "", nil
}

// newProdOrder membuat dokumen draft bernomor dari spesifikasi.
func (h *Handler) newProdOrder(ctx context.Context, u *middleware.User, name string, sp *prodOrderSpec) (*firestore.DocumentRef, string, string, error) {
	d, msg, err := h.buildProdOrder(ctx, sp, "")
	if err != nil || msg != "" {
		return nil, "", msg, err
	}
	now := time.Now()
	hist := "dibuat manual"
	switch {
	case sp.PlanID != "":
		hist = "dari rencana " + sp.PlanNumber
	case sp.MRPRunID != "":
		hist = "dari MRP " + sp.MRPRunNumber
	}
	d["status"], d["history"] = "draft", []any{histEntry(u, name, "create", "", "draft", hist)}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	period := todayWIB().Format("200601")
	ref, num, err := h.createNumbered(ctx, colProdOrders, "pro_"+period, "PRO", period, "orderNumber", d)
	return ref, num, "", err
}

// defaultWarehouseID: gudang aktif tunggal (bila hanya ada satu); selain itu kosong dan dipilih sebelum rilis.
func (h *Handler) defaultWarehouseID(ctx context.Context) string {
	list, err := h.listDocs(ctx, colWarehouses)
	if err != nil {
		return ""
	}
	id, n := "", 0
	for _, w := range list {
		if w["active"] != false {
			id = strField(w, "id")
			n++
		}
	}
	if n == 1 {
		return id
	}
	return ""
}

// createProdOrderFromPlan: dipanggil saat rencana produksi dirilis (5.3).
func (h *Handler) createProdOrderFromPlan(ctx context.Context, u *middleware.User, name string, plan, line map[string]any) (string, string, error) {
	sp := &prodOrderSpec{
		prodOrderInput: prodOrderInput{
			ProductID: strField(line, "productId"), Qty: toFloat(line["produceQty"]), DueDate: strField(line, "dueDate"), PlannedStart: strField(line, "startDate"),
			Priority: strField(line, "priority"), WarehouseID: h.defaultWarehouseID(ctx), WorkCenterID: strField(line, "workCenterId"),
			MinutesPerUnit: toFloat(line["minutesPerUnit"]), SetupMinutes: toFloat(line["setupMinutes"]), Notes: "Rencana " + strField(plan, "planNumber"),
		},
		PlanID: strField(plan, "id"), PlanNumber: strField(plan, "planNumber"), PlanLine: toInt(line["lineNo"]), Source: "plan",
		Schedule: toAnyListAny(line["allocations"]), PlannedEnd: strField(line, "endDate"),
	}
	if sp.PlannedStart == "" {
		sp.PlannedStart = ymd(todayWIB())
	}
	if sp.Priority == "" {
		sp.Priority = "normal"
	}
	ref, num, msg, err := h.newProdOrder(ctx, u, name, sp)
	if err != nil {
		return "", "", err
	}
	if msg != "" {
		return "", "", uerr(http.StatusBadRequest, strField(line, "name")+": "+msg)
	}
	return num, ref.ID, nil
}

func toAnyListAny(v any) []any {
	l, ok := v.([]any)
	if !ok || len(l) == 0 {
		return nil
	}
	return l
}

// createProdOrdersFromMRP: dipanggil saat MRP run dikonversi (5.2) untuk planned order berjenis make.
func (h *Handler) createProdOrdersFromMRP(ctx context.Context, u *middleware.User, name string, run map[string]any, lines []map[string]any) ([]string, []string, error) {
	created, warns := []string{}, []string{}
	wh := h.defaultWarehouseID(ctx)
	today := ymd(todayWIB())
	for _, l := range lines {
		start := strField(l, "releaseDate")
		if start < today {
			start = today
		}
		due := strField(l, "needDate")
		if due < start {
			due = start
		}
		sp := &prodOrderSpec{
			prodOrderInput: prodOrderInput{ProductID: strField(l, "productId"), Qty: toFloat(l["qty"]), DueDate: due, PlannedStart: start, Priority: "normal", WarehouseID: wh, Notes: "MRP " + strField(run, "runNumber")},
			MRPRunID:       strField(run, "id"), MRPRunNumber: strField(run, "runNumber"), Source: "mrp",
		}
		if _, num, msg, err := h.newProdOrder(ctx, u, name, sp); err != nil {
			return nil, nil, err
		} else if msg != "" {
			warns = append(warns, strField(l, "name")+": "+msg)
		} else {
			created = append(created, "Production Order "+num)
		}
	}
	return created, warns, nil
}

/* --------------------------------- handlers --------------------------------- */

const prodNotFound = "production order tidak ditemukan"

func orderSlim(d map[string]any) map[string]any {
	out := make(map[string]any, len(d))
	for k, v := range d {
		if k == "history" || k == "reports" || k == "issueLog" || k == "schedule" || k == "materials" {
			continue
		}
		out[k] = v
	}
	return out
}

// ListProdOrders: GET /api/production-orders?status=&productId=
func (h *Handler) ListProdOrders(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colProdOrders)
	if err != nil {
		serverError(w, err)
		return
	}
	q := r.URL.Query()
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		if s := q.Get("status"); s != "" && strField(d, "status") != s {
			continue
		}
		if p := q.Get("productId"); p != "" && strField(d, "productId") != p {
			continue
		}
		out = append(out, orderSlim(d))
	}
	sortByTimeDesc(out, "createdAt")
	writeJSON(w, http.StatusOK, out)
}

// GetProdOrder: GET /api/production-orders/{id}
func (h *Handler) GetProdOrder(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

func (h *Handler) saveProdOrder(w http.ResponseWriter, r *http.Request, create bool) {
	var in prodOrderInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if create {
		ref, _, msg, err := h.newProdOrder(r.Context(), u, name, &prodOrderSpec{prodOrderInput: in, Source: "manual"})
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		h.writeDoc(w, r, ref, http.StatusCreated)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "order berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	if in.ProductID != strField(old, "productId") {
		writeError(w, http.StatusBadRequest, "produk pada order tidak dapat diubah")
		return
	}
	sp := &prodOrderSpec{prodOrderInput: in, Source: strField(old, "source"), PlanID: strField(old, "planId"), PlanNumber: strField(old, "planNumber"), PlanLine: toInt(old["planLine"]), MRPRunID: strField(old, "mrpRunId"), MRPRunNumber: strField(old, "mrpRunNumber")}
	d, msg, err := h.buildProdOrder(r.Context(), sp, ref.ID)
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
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, prodNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CreateProdOrder: POST /api/production-orders
func (h *Handler) CreateProdOrder(w http.ResponseWriter, r *http.Request) { h.saveProdOrder(w, r, true) }

// UpdateProdOrder: PUT /api/production-orders/{id}
func (h *Handler) UpdateProdOrder(w http.ResponseWriter, r *http.Request) {
	h.saveProdOrder(w, r, false)
}

// DeleteProdOrder: DELETE /api/production-orders/{id}
func (h *Handler) DeleteProdOrder(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected", "cancelled"}, st) {
		writeError(w, http.StatusConflict, "order berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SubmitProdOrder: POST /api/production-orders/{id}/submit
func (h *Handler) SubmitProdOrder(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "order berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	to, note := "pending_approval", ""
	if strField(d, "planId") != "" || strField(d, "mrpRunId") != "" {
		to, note = "approved", "otomatis disetujui: sudah disetujui pada rencana/MRP asal"
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: to},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "submit", st, to, note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, prodNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DecideProdOrder: POST /api/production-orders/{id}/{approve|reject|revise} {note}
func (h *Handler) DecideProdOrder(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		note, ok := noteFromBody(w, r, action != "approve")
		if !ok {
			return
		}
		ref, d, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
		if !ok {
			return
		}
		u := middleware.FromContext(r.Context())
		if strField(d, "status") != "pending_approval" {
			writeError(w, http.StatusConflict, "order tidak sedang menunggu persetujuan")
			return
		}
		if strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
			writeError(w, http.StatusForbidden, "pembuat order tidak dapat menyetujui/menolak miliknya sendiri")
			return
		}
		to := map[string]string{"approve": "approved", "reject": "rejected", "revise": "revision"}[action]
		name, _ := h.userIdentity(r.Context(), u)
		ups := []firestore.Update{
			{Path: "status", Value: to}, {Path: "decisionNote", Value: note}, {Path: "decidedByName", Value: name}, {Path: "decidedAt", Value: time.Now()},
			{Path: "history", Value: appendHist(d, histEntry(u, name, action, "pending_approval", to, note))},
			{Path: "updatedAt", Value: time.Now()},
		}
		if err := h.txUpdateIf(r.Context(), ref, []string{"pending_approval"}, ups); writeTxError(w, err, prodNotFound) {
			return
		}
		h.writeDoc(w, r, ref, http.StatusOK)
	}
}

// CancelProdOrder: POST /api/production-orders/{id}/cancel {note} — hanya sebelum ada pengambilan material.
func (h *Handler) CancelProdOrder(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "pending_approval", "approved", "released"}, st) {
		writeError(w, http.StatusConflict, "order berstatus \""+st+"\" tidak dapat dibatalkan (order berjalan ditutup lewat Tutup order)")
		return
	}
	for _, m := range anyList(d["materials"]) {
		if toFloat(m["issuedQty"]) > 0 {
			writeError(w, http.StatusConflict, "material sudah diambil; kembalikan material atau tutup order")
			return
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, prodNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// orderReadiness memeriksa kesiapan material di gudang order dan kapasitas work center.
func (h *Handler) orderReadiness(ctx context.Context, o map[string]any) (map[string]any, error) {
	wh := strField(o, "warehouseId")
	problems := []any{}
	mats := []any{}
	materialsReady := true
	if wh == "" {
		problems = append(problems, "gudang belum dipilih")
		materialsReady = false
	}
	for _, m := range anyList(o["materials"]) {
		pid := strField(m, "productId")
		need := toFloat(m["planQty"]) - (toFloat(m["issuedQty"]) - toFloat(m["returnedQty"]))
		if need < 0 {
			need = 0
		}
		avail := 0.0
		if wh != "" {
			bals, err := h.docsWhere(ctx, colBalances, "productId", pid)
			if err != nil {
				return nil, err
			}
			for _, b := range bals {
				if strField(b, "warehouseId") == wh {
					avail += toFloat(b["qty"])
				}
			}
		}
		short := math.Max(0, need-avail)
		if short > 0 {
			materialsReady = false
			problems = append(problems, fmt.Sprintf("%s kurang %v di gudang (butuh %v, ada %v)", strField(m, "name"), short, need, avail))
		}
		mats = append(mats, map[string]any{"productId": pid, "name": strField(m, "name"), "uom": strField(m, "uom"), "needed": need, "available": avail, "shortage": short})
	}
	capacityOk, conflicts := true, []any{}
	if wcID := strField(o, "workCenterId"); wcID != "" {
		snap, err := h.FS.Collection(colWorkCenters).Doc(wcID).Get(ctx)
		if err != nil && !isNotFound(err) {
			return nil, err
		}
		if err == nil {
			wc := snap.Data()
			cal := wcCalendarOf(wc)
			load, err := h.wcLoads(ctx, wcID, strField(o, "id"))
			if err != nil {
				return nil, err
			}
			for _, a := range anyList(o["schedule"]) {
				d := strField(a, "date")
				if load[d]+toFloat(a["minutes"]) > cal.minutes+1e-9 {
					capacityOk = false
					conflicts = append(conflicts, map[string]any{"date": d, "capacity": cal.minutes, "other": load[d], "order": toFloat(a["minutes"])})
					problems = append(problems, fmt.Sprintf("kapasitas %s pada %s terlampaui", strField(wc, "name"), d))
				}
			}
			if st := strField(wc, "status"); st == "maintenance" || st == "down" {
				capacityOk = false
				problems = append(problems, fmt.Sprintf("work center %s sedang %s", strField(wc, "name"), st))
			}
			if wc["active"] == false {
				capacityOk = false
				problems = append(problems, "work center tidak aktif")
			}
		}
	}
	return map[string]any{
		"ready": materialsReady && capacityOk, "materialsReady": materialsReady, "capacityOk": capacityOk,
		"materials": mats, "conflicts": conflicts, "problems": problems,
	}, nil
}

// ProdOrderReadiness: GET /api/production-orders/{id}/readiness
func (h *Handler) ProdOrderReadiness(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	out, err := h.orderReadiness(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// SetProdOrderWarehouse: POST /api/production-orders/{id}/warehouse {warehouseId} — pilih gudang untuk order approved/released
// (mis. order dari rencana/MRP saat ada lebih dari satu gudang aktif).
func (h *Handler) SetProdOrderWarehouse(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WarehouseID string `json:"warehouseId"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.WarehouseID = strings.TrimSpace(in.WarehouseID)
	ref, d, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "approved", "released"}, st) {
		writeError(w, http.StatusConflict, "gudang tidak dapat diubah pada status \""+st+"\"")
		return
	}
	for _, m := range anyList(d["materials"]) {
		if toFloat(m["issuedQty"]) > 0 {
			writeError(w, http.StatusConflict, "gudang tidak dapat diubah setelah material diambil")
			return
		}
	}
	if badID(in.WarehouseID) {
		writeError(w, http.StatusBadRequest, "pilih gudang")
		return
	}
	wh, err := h.FS.Collection(colWarehouses).Doc(in.WarehouseID).Get(r.Context())
	if err != nil || wh.Data()["active"] == false {
		writeError(w, http.StatusBadRequest, "gudang tidak ditemukan atau tidak aktif")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "warehouseId", Value: in.WarehouseID}, {Path: "warehouseName", Value: strField(wh.Data(), "name")},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "update", st, st, "gudang: "+strField(wh.Data(), "name")))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, prodNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ReleaseProdOrder: POST /api/production-orders/{id}/release — memeriksa material & kapasitas lalu merilis ke lantai produksi.
func (h *Handler) ReleaseProdOrder(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "approved" {
		writeError(w, http.StatusConflict, "hanya order yang sudah disetujui yang dapat dirilis (status: "+st+")")
		return
	}
	d["id"] = ref.ID
	rd, err := h.orderReadiness(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	if rd["ready"] != true {
		probs := []string{}
		for _, p := range rd["problems"].([]any) {
			probs = append(probs, fmt.Sprint(p))
		}
		sort.Strings(probs)
		writeError(w, http.StatusConflict, "order belum siap dirilis: "+strings.Join(probs, "; "))
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "released"}, {Path: "releasedAt", Value: time.Now()},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "release", "approved", "released", ""))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"approved"}, ups); writeTxError(w, err, prodNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
