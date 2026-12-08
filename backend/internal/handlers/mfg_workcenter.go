package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 5.5 Work Center Management.
//
// Work center = mesin / lini / area kerja. Kapasitas harian = total durasi shift (dikurangi istirahat) x efisiensi,
// berlaku pada hari kerja dan di luar hari libur. Jadwal (production order disetujui/berjalan & rencana produksi yang
// disetujui) dialokasikan pada kapasitas ini (lihat 5.3/5.4). Modul ini menyediakan:
//   - master data (kapasitas, shift, kalender, tenaga kerja, tarif tenaga kerja & overhead per jam untuk costing 5.7)
//   - pengecekan benturan jadwal & kapasitas per hari
//   - pencatatan downtime (breakdown, perawatan, setup, tunggu material, dll.) dan perubahan status
//   - analisis utilisasi, availability, Pareto downtime, dan deteksi bottleneck
//   - penyusunan ulang jadwal order yang belum berjalan setelah kapasitas berubah
// Waktu jalan (run time) diambil dari laporan hasil production order (menit proses per tanggal kerja).

const colWCDowntimes = "wc_downtimes"

var (
	wcCodeRe      = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{1,19}$`)
	hmRe          = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	wcTypes       = []string{"machine", "line", "area"}
	wcStatuses    = []string{"available", "maintenance", "down"}
	downtimeKinds = []string{"breakdown", "maintenance", "setup", "material_wait", "no_operator", "power", "quality", "other"}
)

type wcShiftIn struct {
	Name         string  `json:"name"`
	Start        string  `json:"start"`
	End          string  `json:"end"`
	BreakMinutes float64 `json:"breakMinutes"`
}

type wcInput struct {
	Code            string      `json:"code"`
	Name            string      `json:"name"`
	Type            string      `json:"type"`
	Description     string      `json:"description"`
	MachineModel    string      `json:"machineModel"`
	MaxUnitsPerHour float64     `json:"maxUnitsPerHour"`
	Shifts          []wcShiftIn `json:"shifts"`
	WorkDays        []int       `json:"workDays"`
	Holidays        []string    `json:"holidays"`
	EfficiencyPct   float64     `json:"efficiencyPct"`
	Workers         int         `json:"workers"`
	SetupMinutes    float64     `json:"setupMinutes"`
	LaborRate       float64     `json:"laborRatePerHour"`
	OverheadRate    float64     `json:"overheadRatePerHour"`
	Active          *bool       `json:"active"`
}

func hmMinutes(s string) int {
	var h, m int
	fmt.Sscanf(s, "%d:%d", &h, &m)
	return h*60 + m
}

func (in *wcInput) validate() (string, float64) {
	t := strings.TrimSpace
	in.Code, in.Name, in.Type, in.Description, in.MachineModel = strings.ToUpper(t(in.Code)), t(in.Name), t(in.Type), t(in.Description), t(in.MachineModel)
	if in.EfficiencyPct == 0 {
		in.EfficiencyPct = 85
	}
	in.EfficiencyPct, in.SetupMinutes = round2(in.EfficiencyPct), round2(in.SetupMinutes)
	switch {
	case !wcCodeRe.MatchString(in.Code):
		return "kode work center 2-20 karakter (huruf besar, angka, strip)", 0
	case len(in.Name) < 2 || len(in.Name) > 80:
		return "nama work center 2-80 karakter", 0
	case !inStrs(wcTypes, in.Type):
		return "jenis harus machine, line, atau area", 0
	case len(in.Description) > 300 || len(in.MachineModel) > 100:
		return "deskripsi maks 300 dan model mesin maks 100 karakter", 0
	case badNumber(in.EfficiencyPct) || in.EfficiencyPct < 10 || in.EfficiencyPct > 100:
		return "efisiensi 10-100%", 0
	case in.Workers < 0 || in.Workers > 1000:
		return "jumlah tenaga kerja 0-1000", 0
	case badNumber(in.SetupMinutes) || in.SetupMinutes < 0 || in.SetupMinutes > 100000:
		return "waktu setup standar 0-100000 menit", 0
	case badNumber(in.MaxUnitsPerHour) || in.MaxUnitsPerHour < 0 || in.MaxUnitsPerHour > 1e9,
		badNumber(in.LaborRate) || in.LaborRate < 0 || in.LaborRate > 1e9,
		badNumber(in.OverheadRate) || in.OverheadRate < 0 || in.OverheadRate > 1e9:
		return "kapasitas unit/jam dan tarif harus angka 0 atau lebih", 0
	case len(in.Shifts) == 0 || len(in.Shifts) > 4:
		return "isi 1-4 shift", 0
	case len(in.WorkDays) == 0 || len(in.WorkDays) > 7:
		return "pilih hari kerja", 0
	case len(in.Holidays) > 366:
		return "maksimal 366 hari libur", 0
	}
	total := 0.0
	type span struct{ s, e int }
	var spans []span
	for i := range in.Shifts {
		sh := &in.Shifts[i]
		sh.Name, sh.Start, sh.End = t(sh.Name), t(sh.Start), t(sh.End)
		n := i + 1
		if sh.Name == "" || len(sh.Name) > 30 {
			return fmt.Sprintf("shift #%d: nama wajib (maks 30 karakter)", n), 0
		}
		if !hmRe.MatchString(sh.Start) || !hmRe.MatchString(sh.End) {
			return fmt.Sprintf("shift #%d: jam harus berformat HH:MM", n), 0
		}
		s, e := hmMinutes(sh.Start), hmMinutes(sh.End)
		if e <= s {
			return fmt.Sprintf("shift #%d: jam selesai harus setelah jam mulai (shift lewat tengah malam dipecah menjadi dua shift)", n), 0
		}
		if badNumber(sh.BreakMinutes) || sh.BreakMinutes < 0 || sh.BreakMinutes > 240 || int(sh.BreakMinutes) >= e-s {
			return fmt.Sprintf("shift #%d: istirahat 0-240 menit dan lebih singkat dari durasi shift", n), 0
		}
		for _, o := range spans {
			if s < o.e && o.s < e {
				return fmt.Sprintf("shift #%d: bertabrakan dengan shift lain", n), 0
			}
		}
		spans = append(spans, span{s, e})
		total += float64(e-s) - sh.BreakMinutes
	}
	seen := map[int]bool{}
	for _, d := range in.WorkDays {
		if d < 1 || d > 7 || seen[d] {
			return "hari kerja harus 1 (Senin) sampai 7 (Minggu) tanpa duplikat", 0
		}
		seen[d] = true
	}
	hs := map[string]bool{}
	for i := range in.Holidays {
		in.Holidays[i] = t(in.Holidays[i])
		if in.Holidays[i] == "" || !okDate(in.Holidays[i]) || hs[in.Holidays[i]] {
			return "tanggal libur harus YYYY-MM-DD tanpa duplikat", 0
		}
		hs[in.Holidays[i]] = true
	}
	return "", math.Round(total * in.EfficiencyPct / 100)
}

func (in *wcInput) doc(minutesPerDay float64) map[string]any {
	shifts := make([]any, len(in.Shifts))
	for i, s := range in.Shifts {
		shifts[i] = map[string]any{"name": s.Name, "start": s.Start, "end": s.End, "breakMinutes": s.BreakMinutes}
	}
	days := make([]any, len(in.WorkDays))
	sorted := append([]int{}, in.WorkDays...)
	sort.Ints(sorted)
	for i, d := range sorted {
		days[i] = int64(d)
	}
	hol := make([]any, len(in.Holidays))
	hs := append([]string{}, in.Holidays...)
	sort.Strings(hs)
	for i, d := range hs {
		hol[i] = d
	}
	return map[string]any{
		"code": in.Code, "name": in.Name, "type": in.Type, "description": in.Description, "machineModel": in.MachineModel, "maxUnitsPerHour": in.MaxUnitsPerHour,
		"shifts": shifts, "workDays": days, "holidays": hol, "efficiencyPct": in.EfficiencyPct, "minutesPerDay": minutesPerDay,
		"workers": int64(in.Workers), "setupMinutes": in.SetupMinutes, "laborRatePerHour": in.LaborRate, "overheadRatePerHour": in.OverheadRate,
	}
}

const wcNotFound = "work center tidak ditemukan"

// ListWorkCenters: GET /api/work-centers
func (h *Handler) ListWorkCenters(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colWorkCenters)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(list, func(i, j int) bool { return strField(list[i], "code") < strField(list[j], "code") })
	writeJSON(w, http.StatusOK, list)
}

// GetWorkCenter: GET /api/work-centers/{id}
func (h *Handler) GetWorkCenter(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colWorkCenters, wcNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

func (h *Handler) wcCodeTaken(ctx context.Context, code, selfID string) (bool, error) {
	list, err := h.docsWhere(ctx, colWorkCenters, "code", code)
	if err != nil {
		return false, err
	}
	for _, d := range list {
		if strField(d, "id") != selfID {
			return true, nil
		}
	}
	return false, nil
}

// CreateWorkCenter: POST /api/work-centers (admin)
func (h *Handler) CreateWorkCenter(w http.ResponseWriter, r *http.Request) {
	var in wcInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	msg, mpd := in.validate()
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if taken, err := h.wcCodeTaken(r.Context(), in.Code, ""); err != nil {
		serverError(w, err)
		return
	} else if taken {
		writeError(w, http.StatusConflict, "kode work center sudah dipakai")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	d := in.doc(mpd)
	now := time.Now()
	d["active"], d["status"], d["statusNote"] = true, "available", ""
	d["history"] = []any{histEntry(u, name, "create", "", "available", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref := h.FS.Collection(colWorkCenters).NewDoc()
	if _, err := ref.Create(r.Context(), d); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateWorkCenter: PUT /api/work-centers/{id} (admin) — kapasitas/kalender baru berlaku untuk penjadwalan berikutnya.
func (h *Handler) UpdateWorkCenter(w http.ResponseWriter, r *http.Request) {
	var in wcInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	msg, mpd := in.validate()
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colWorkCenters, wcNotFound)
	if !ok {
		return
	}
	if taken, err := h.wcCodeTaken(r.Context(), in.Code, ref.ID); err != nil {
		serverError(w, err)
		return
	} else if taken {
		writeError(w, http.StatusConflict, "kode work center sudah dipakai")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	d := in.doc(mpd)
	note := "data diperbarui"
	if mpd != toFloat(old["minutesPerDay"]) {
		note = fmt.Sprintf("kapasitas harian %v -> %v menit", toFloat(old["minutesPerDay"]), mpd)
	}
	ups := make([]firestore.Update, 0, len(d)+3)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	if in.Active != nil {
		ups = append(ups, firestore.Update{Path: "active", Value: *in.Active})
	}
	ups = append(ups,
		firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", strField(old, "status"), strField(old, "status"), note))},
		firestore.Update{Path: "updatedAt", Value: time.Now()})
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteWorkCenter: DELETE /api/work-centers/{id} (admin) — ditolak bila sudah dipakai.
func (h *Handler) DeleteWorkCenter(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colWorkCenters, wcNotFound)
	if !ok {
		return
	}
	orders, err := h.docsWhere(r.Context(), colProdOrders, "workCenterId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	dts, err := h.docsWhere(r.Context(), colWCDowntimes, "workCenterId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(orders) > 0 || len(dts) > 0 {
		writeError(w, http.StatusConflict, "work center sudah dipakai production order/log downtime; nonaktifkan saja")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetWorkCenterStatus: POST /api/work-centers/{id}/status {status, note}
func (h *Handler) SetWorkCenterStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Status, in.Note = strings.TrimSpace(in.Status), strings.TrimSpace(in.Note)
	if !inStrs(wcStatuses, in.Status) {
		writeError(w, http.StatusBadRequest, "status harus available, maintenance, atau down")
		return
	}
	if in.Status != "available" && in.Note == "" {
		writeError(w, http.StatusBadRequest, "alasan wajib diisi untuk status maintenance/down")
		return
	}
	if len(in.Note) > 300 {
		writeError(w, http.StatusBadRequest, "catatan maksimal 300 karakter")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colWorkCenters, wcNotFound)
	if !ok {
		return
	}
	from := strField(d, "status")
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: in.Status}, {Path: "statusNote", Value: in.Note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "status", from, in.Status, in.Note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ------------------------------ jadwal & kapasitas ------------------------------ */

func dateRange(q map[string][]string, defFrom, defTo string) (string, string, string) {
	get := func(k string) string {
		if v := q[k]; len(v) > 0 {
			return strings.TrimSpace(v[0])
		}
		return ""
	}
	from, to := get("from"), get("to")
	if from == "" {
		from = defFrom
	}
	if to == "" {
		to = defTo
	}
	if !okDate(from) || !okDate(to) || to < from {
		return "", "", "rentang tanggal tidak valid (from/to YYYY-MM-DD)"
	}
	if n, _ := dayDiff(from, to); n > 92 {
		return "", "", "rentang maksimal 92 hari"
	}
	return from, to, ""
}

// WorkCenterSchedule: GET /api/work-centers/{id}/schedule?from=&to= — jadwal harian, beban vs kapasitas, benturan.
func (h *Handler) WorkCenterSchedule(w http.ResponseWriter, r *http.Request) {
	ref, wc, ok := h.loadDoc(w, r, colWorkCenters, wcNotFound)
	if !ok {
		return
	}
	today := ymd(todayWIB())
	from, to, msg := dateRange(r.URL.Query(), today, addDays(today, 13))
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	cal := wcCalendarOf(wc)
	type item struct {
		Type, Number, Status, Product string
		Minutes                       float64
	}
	items := map[string][]item{}
	orders, err := h.docsWhere(r.Context(), colProdOrders, "workCenterId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, o := range orders {
		if !inStrs([]string{"approved", "released", "in_progress"}, strField(o, "status")) {
			continue
		}
		for _, a := range anyList(o["schedule"]) {
			d := strField(a, "date")
			items[d] = append(items[d], item{"order", strField(o, "orderNumber"), strField(o, "status"), strField(o, "productName"), toFloat(a["minutes"])})
		}
	}
	plans, err := h.listDocs(r.Context(), colPlans)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, p := range plans {
		if strField(p, "status") != "approved" {
			continue
		}
		for _, l := range anyList(p["lines"]) {
			if strField(l, "workCenterId") != ref.ID {
				continue
			}
			for _, a := range anyList(l["allocations"]) {
				d := strField(a, "date")
				items[d] = append(items[d], item{"plan", strField(p, "planNumber"), "approved", strField(l, "name"), toFloat(a["minutes"])})
			}
		}
	}
	dts, err := h.docsWhere(r.Context(), colWCDowntimes, "workCenterId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	down := map[string]float64{}
	for _, d := range dts {
		down[strField(d, "date")] += toFloat(d["minutes"])
	}
	days := []any{}
	conflicts := 0
	for d := from; d <= to; d = addDays(d, 1) {
		work := cal.isWorkday(d)
		load := 0.0
		its := []any{}
		for _, it := range items[d] {
			load += it.Minutes
			its = append(its, map[string]any{"type": it.Type, "number": it.Number, "status": it.Status, "product": it.Product, "minutes": it.Minutes})
		}
		capm := 0.0
		if work {
			capm = cal.minutes
		}
		eff := math.Max(0, capm-down[d])
		over := load > eff+1e-9
		if over {
			conflicts++
		}
		days = append(days, map[string]any{"date": d, "workday": work, "capacity": capm, "downtime": down[d], "effectiveCapacity": eff, "load": load, "overloaded": over, "items": its})
	}
	writeJSON(w, http.StatusOK, map[string]any{"workCenterId": ref.ID, "code": strField(wc, "code"), "name": strField(wc, "name"), "from": from, "to": to, "conflicts": conflicts, "days": days})
}

/* ----------------------------------- downtime ----------------------------------- */

type downtimeIn struct {
	Date      string  `json:"date"`
	Kind      string  `json:"kind"`
	Minutes   float64 `json:"minutes"`
	StartTime string  `json:"startTime"`
	OrderID   string  `json:"orderId"`
	Note      string  `json:"note"`
}

// ListDowntimes: GET /api/work-centers/{id}/downtimes?from=&to=
func (h *Handler) ListDowntimes(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if badID(id) {
		writeError(w, http.StatusBadRequest, "id tidak valid")
		return
	}
	list, err := h.docsWhere(r.Context(), colWCDowntimes, "workCenterId", id)
	if err != nil {
		serverError(w, err)
		return
	}
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		dt := strField(d, "date")
		if (from != "" && dt < from) || (to != "" && dt > to) {
			continue
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "date") > strField(out[j], "date") })
	writeJSON(w, http.StatusOK, out)
}

// CreateDowntime: POST /api/work-centers/{id}/downtimes — produksi mencatat downtime.
func (h *Handler) CreateDowntime(w http.ResponseWriter, r *http.Request) {
	var in downtimeIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Date, in.Kind, in.StartTime, in.OrderID, in.Note = t(in.Date), t(in.Kind), t(in.StartTime), t(in.OrderID), t(in.Note)
	in.Minutes = round2(in.Minutes)
	today := ymd(todayWIB())
	switch {
	case in.Date == "" || !okDate(in.Date) || in.Date > today:
		return400(w, "tanggal downtime wajib dan tidak boleh di masa depan")
		return
	case !inStrs(downtimeKinds, in.Kind):
		return400(w, "jenis downtime tidak valid")
		return
	case badNumber(in.Minutes) || in.Minutes <= 0 || in.Minutes > 1440:
		return400(w, "durasi downtime 1-1440 menit")
		return
	case in.StartTime != "" && !hmRe.MatchString(in.StartTime):
		return400(w, "jam mulai harus HH:MM")
		return
	case len(in.Note) > 300 || (in.Note == "" && in.Kind == "other"):
		return400(w, "catatan wajib untuk jenis 'other' (maks 300 karakter)")
		return
	}
	ref, wc, ok := h.loadDoc(w, r, colWorkCenters, wcNotFound)
	if !ok {
		return
	}
	orderNo := ""
	if in.OrderID != "" {
		if badID(in.OrderID) {
			return400(w, "order tidak valid")
			return
		}
		o, err := h.FS.Collection(colProdOrders).Doc(in.OrderID).Get(r.Context())
		if err != nil || strField(o.Data(), "workCenterId") != ref.ID {
			return400(w, "production order tidak ditemukan pada work center ini")
			return
		}
		orderNo = strField(o.Data(), "orderNumber")
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	d := map[string]any{
		"workCenterId": ref.ID, "workCenterCode": strField(wc, "code"), "workCenterName": strField(wc, "name"), "date": in.Date, "kind": in.Kind, "minutes": in.Minutes,
		"startTime": in.StartTime, "orderId": in.OrderID, "orderNumber": orderNo, "note": in.Note, "createdAt": time.Now(), "createdBy": u.UID, "createdByName": name,
	}
	nref := h.FS.Collection(colWCDowntimes).NewDoc()
	if _, err := nref.Create(r.Context(), d); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, nref, http.StatusCreated)
}

func return400(w http.ResponseWriter, msg string) { writeError(w, http.StatusBadRequest, msg) }

// DeleteDowntime: DELETE /api/wc-downtimes/{id} (manager/admin) — koreksi salah input.
func (h *Handler) DeleteDowntime(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colWCDowntimes, "log downtime tidak ditemukan")
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* --------------------------- utilisasi, downtime, bottleneck --------------------------- */

// WorkCenterUtilization: GET /api/work-centers/utilization?from=&to= — analisis supervisor.
func (h *Handler) WorkCenterUtilization(w http.ResponseWriter, r *http.Request) {
	today := ymd(todayWIB())
	from, to, msg := dateRange(r.URL.Query(), addDays(today, -29), today)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	wcs, err := h.listDocs(r.Context(), colWorkCenters)
	if err != nil {
		serverError(w, err)
		return
	}
	orders, err := h.listDocs(r.Context(), colProdOrders)
	if err != nil {
		serverError(w, err)
		return
	}
	dts, err := h.listDocs(r.Context(), colWCDowntimes)
	if err != nil {
		serverError(w, err)
		return
	}
	plans, err := h.listDocs(r.Context(), colPlans)
	if err != nil {
		serverError(w, err)
		return
	}
	horizonEnd := addDays(today, 13)
	out := []map[string]any{}
	for _, wc := range wcs {
		id := strField(wc, "id")
		cal := wcCalendarOf(wc)
		avail, cap14 := 0.0, 0.0
		for d := from; d <= to; d = addDays(d, 1) {
			if cal.isWorkday(d) {
				avail += cal.minutes
			}
		}
		for d := today; d <= horizonEnd; d = addDays(d, 1) {
			if cal.isWorkday(d) {
				cap14 += cal.minutes
			}
		}
		run, planned14 := 0.0, 0.0
		for _, o := range orders {
			if strField(o, "workCenterId") != id {
				continue
			}
			for _, rep := range anyList(o["reports"]) {
				if d := strField(rep, "workDate"); d >= from && d <= to {
					run += toFloat(rep["minutes"])
				}
			}
			if inStrs([]string{"approved", "released", "in_progress"}, strField(o, "status")) {
				for _, a := range anyList(o["schedule"]) {
					if d := strField(a, "date"); d >= today && d <= horizonEnd {
						planned14 += toFloat(a["minutes"])
					}
				}
			}
		}
		for _, p := range plans {
			if strField(p, "status") != "approved" {
				continue
			}
			for _, l := range anyList(p["lines"]) {
				if strField(l, "workCenterId") != id {
					continue
				}
				for _, a := range anyList(l["allocations"]) {
					if d := strField(a, "date"); d >= today && d <= horizonEnd {
						planned14 += toFloat(a["minutes"])
					}
				}
			}
		}
		down := 0.0
		byKind := map[string]float64{}
		for _, d := range dts {
			if strField(d, "workCenterId") != id {
				continue
			}
			if dt := strField(d, "date"); dt >= from && dt <= to {
				down += toFloat(d["minutes"])
				byKind[strField(d, "kind")] += toFloat(d["minutes"])
			}
		}
		down = math.Min(down, avail)
		pct := func(a, b float64) float64 {
			if b <= 0 {
				return 0
			}
			return math.Round(a/b*1000) / 10
		}
		type kv struct {
			K string
			V float64
		}
		var pareto []kv
		for k, v := range byKind {
			pareto = append(pareto, kv{k, v})
		}
		sort.Slice(pareto, func(i, j int) bool { return pareto[i].V > pareto[j].V })
		top := []any{}
		for _, p := range pareto {
			top = append(top, map[string]any{"kind": p.K, "minutes": p.V, "percent": pct(p.V, down)})
		}
		load14 := pct(planned14, cap14)
		util := pct(run, avail)
		out = append(out, map[string]any{
			"workCenterId": id, "code": strField(wc, "code"), "name": strField(wc, "name"), "type": strField(wc, "type"), "status": strField(wc, "status"), "active": wc["active"] != false,
			"availableMinutes": avail, "downtimeMinutes": down, "runMinutes": run, "idleMinutes": math.Max(0, avail-down-run),
			"utilizationPct": util, "availabilityPct": pct(avail-down, avail), "plannedLoad14": planned14, "capacity14": cap14, "loadPct14": load14,
			"bottleneck": load14 >= 90 || util >= 90, "topDowntime": top,
		})
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "code") < strField(out[j], "code") })
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "rows": out})
}

/* ------------------------------ penyusunan ulang jadwal ------------------------------ */

// RescheduleWorkCenter: POST /api/work-centers/{id}/reschedule {note} — susun ulang jadwal production order yang belum berjalan
// (approved/released, belum ada pengambilan material) mengikuti kapasitas & kalender terbaru; urut prioritas lalu tenggat.
func (h *Handler) RescheduleWorkCenter(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, wc, ok := h.loadDoc(w, r, colWorkCenters, wcNotFound)
	if !ok {
		return
	}
	orders, err := h.docsWhere(r.Context(), colProdOrders, "workCenterId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	plans, err := h.listDocs(r.Context(), colPlans)
	if err != nil {
		serverError(w, err)
		return
	}
	load := map[string]float64{}
	var movable []map[string]any
	for _, o := range orders {
		st := strField(o, "status")
		issued := false
		for _, m := range anyList(o["materials"]) {
			if toFloat(m["issuedQty"]) > 0 {
				issued = true
			}
		}
		switch {
		case (st == "approved" || st == "released") && !issued:
			movable = append(movable, o)
		case st == "in_progress" || st == "approved" || st == "released":
			for _, a := range anyList(o["schedule"]) {
				load[strField(a, "date")] += toFloat(a["minutes"])
			}
		}
	}
	for _, p := range plans {
		if strField(p, "status") != "approved" {
			continue
		}
		for _, l := range anyList(p["lines"]) {
			if strField(l, "workCenterId") == ref.ID {
				for _, a := range anyList(l["allocations"]) {
					load[strField(a, "date")] += toFloat(a["minutes"])
				}
			}
		}
	}
	if len(movable) == 0 {
		writeError(w, http.StatusConflict, "tidak ada production order yang dapat dijadwalkan ulang (hanya approved/released tanpa pengambilan material)")
		return
	}
	sort.SliceStable(movable, func(i, j int) bool {
		a, b := planPriorityRank[strField(movable[i], "priority")], planPriorityRank[strField(movable[j], "priority")]
		if a != b {
			return a < b
		}
		return strField(movable[i], "dueDate") < strField(movable[j], "dueDate")
	})
	cal := wcCalendarOf(wc)
	today := ymd(todayWIB())
	now := time.Now()
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	moved, late := 0, []any{}
	for _, o := range movable {
		req := toFloat(o["requiredMinutes"])
		from := strField(o, "plannedStart")
		if from < today {
			from = today
		}
		allocs := []any{}
		start, end := "", ""
		remaining := req
		date := from
		for i := 0; i < 400 && remaining > 0; i++ {
			if cal.isWorkday(date) {
				if free := cal.minutes - load[date]; free > 0 {
					take := math.Min(free, remaining)
					allocs = append(allocs, map[string]any{"date": date, "minutes": take})
					load[date] += take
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
			writeError(w, http.StatusConflict, "kapasitas tidak cukup untuk menjadwalkan "+strField(o, "orderNumber")+" dalam 400 hari")
			return
		}
		if start == "" {
			start, end = from, from
		}
		ups := []firestore.Update{
			{Path: "schedule", Value: allocs}, {Path: "plannedStart", Value: start}, {Path: "plannedEnd", Value: end},
			{Path: "history", Value: appendHist(o, histEntry(u, name, "reschedule", strField(o, "status"), strField(o, "status"), "work center: "+note))},
			{Path: "updatedAt", Value: now},
		}
		if _, err := h.FS.Collection(colProdOrders).Doc(strField(o, "id")).Update(r.Context(), ups); err != nil {
			serverError(w, err)
			return
		}
		moved++
		if end > strField(o, "dueDate") {
			late = append(late, strField(o, "orderNumber")+" selesai "+end+" (tenggat "+strField(o, "dueDate")+")")
		}
	}
	hist := fmt.Sprintf("%s (%d order dijadwalkan ulang)", note, moved)
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "history", Value: appendHist(wc, histEntry(u, name, "reschedule", strField(wc, "status"), strField(wc, "status"), hist))},
		{Path: "updatedAt", Value: now},
	}); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"moved": moved, "late": late})
}
