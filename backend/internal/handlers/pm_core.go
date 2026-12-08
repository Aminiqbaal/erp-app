package handlers

import (
	"context"
	"net/http"
	"time"

	"erp-backend/internal/middleware"
)

// Modul Project Management: Planning (charter, WBS, baseline, change control), Task & Milestone, Resource Allocation & timesheet,
// Budgeting, Cost Tracking, Progress Monitoring, dan Profitability. Terhubung ke Procurement (cost center), Finance (invoice AR),
// HR (karyawan, cuti), dan Sales (customer, SO).

const (
	colPmProjects   = "pm_projects"
	colPmTasks      = "pm_tasks"
	colPmMilestones = "pm_milestones"
	colPmResources  = "pm_resources"
	colPmAllocs     = "pm_allocations"
	colPmTime       = "pm_timesheets"
	colPmBudgets    = "pm_budgets"
	colPmCosts      = "pm_costs"
	colPmChanges    = "pm_changes"
	colPmIssues     = "pm_issues"
	colPmReports    = "pm_reports"
	colPmSettings   = "pm_settings"
)

const (
	dtProject  = "project"
	dtPMBudget = "pmbudget"
	dtPMChange = "pmchange"
	dtPMAlloc  = "pmalloc"
)

// PmMenus: menu modul Project Management.
var PmMenus = []string{"pm-projects", "pm-tasks", "pm-resources", "pm-budget", "pm-costs", "pm-progress", "pm-profit"}

func init() {
	procKinds[dtProject] = procKind{dtProject, colPmProjects, "proyek tidak ditemukan", "projectNumber", "approved", "rejected", "revision"}
	procKinds[dtPMBudget] = procKind{dtPMBudget, colPmBudgets, "anggaran proyek tidak ditemukan", "budgetNumber", "approved", "rejected", "revision"}
	procKinds[dtPMChange] = procKind{dtPMChange, colPmChanges, "change request tidak ditemukan", "changeNumber", "approved", "rejected", "revision"}
	procKinds[dtPMAlloc] = procKind{dtPMAlloc, colPmAllocs, "alokasi tidak ditemukan", "allocNumber", "approved", "rejected", "revision"}
}

var pmCostCategories = []string{"labor", "material", "service", "overhead", "travel", "other", "contingency", "change"}

/* ------------------------------- pengaturan ------------------------------- */

type pmSettings struct {
	OverheadPct            float64 `json:"overheadPct"`            // alokasi overhead (% dari biaya langsung aktual)
	WarnBudgetPct          float64 `json:"warnBudgetPct"`          // peringatan bila aktual+komitmen mencapai % ini dari anggaran
	IncludePRCommitment    bool    `json:"includePRCommitment"`    // PR yang belum menjadi PO dihitung sebagai komitmen
	IncludeLaborCommitment bool    `json:"includeLaborCommitment"` // sisa jam alokasi tenaga kerja dihitung sebagai komitmen
	OverloadMode           string  `json:"overloadMode"`           // block | warn
	DefaultCostRate        float64 `json:"defaultCostRate"`        // tarif jam bawaan sumber daya baru
	DefaultMarginPct       float64 `json:"defaultMarginPct"`       // target margin bawaan proyek (%)
	DeadlineWarnDays       int     `json:"deadlineWarnDays"`       // milestone/task dianggap mendekati tenggat
}

func defaultPmSettings() pmSettings {
	return pmSettings{OverheadPct: 0, WarnBudgetPct: 90, IncludePRCommitment: true, OverloadMode: "block", DefaultMarginPct: 15, DeadlineWarnDays: 14}
}

func (h *Handler) loadPmSettings(ctx context.Context) (pmSettings, error) {
	s := defaultPmSettings()
	snap, err := h.FS.Collection(colPmSettings).Doc("main").Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return s, nil
		}
		return s, err
	}
	d := snap.Data()
	s.OverheadPct = numOr(d, "overheadPct", s.OverheadPct)
	s.WarnBudgetPct = numOr(d, "warnBudgetPct", s.WarnBudgetPct)
	s.DefaultCostRate = numOr(d, "defaultCostRate", s.DefaultCostRate)
	s.DefaultMarginPct = numOr(d, "defaultMarginPct", s.DefaultMarginPct)
	s.DeadlineWarnDays = int(numOr(d, "deadlineWarnDays", float64(s.DeadlineWarnDays)))
	if v, ok := d["includePRCommitment"].(bool); ok {
		s.IncludePRCommitment = v
	}
	if v, ok := d["includeLaborCommitment"].(bool); ok {
		s.IncludeLaborCommitment = v
	}
	if v := strField(d, "overloadMode"); v != "" {
		s.OverloadMode = v
	}
	return s, nil
}

func (s *pmSettings) validate() string {
	switch {
	case badNumber(s.OverheadPct) || s.OverheadPct < 0 || s.OverheadPct > 100:
		return "alokasi overhead 0-100%"
	case badNumber(s.WarnBudgetPct) || s.WarnBudgetPct < 1 || s.WarnBudgetPct > 100:
		return "ambang peringatan anggaran 1-100%"
	case !inStrs([]string{"block", "warn"}, s.OverloadMode):
		return "mode kelebihan beban harus block atau warn"
	case !validMoney(s.DefaultCostRate):
		return "tarif bawaan tidak valid"
	case badNumber(s.DefaultMarginPct) || s.DefaultMarginPct < -100 || s.DefaultMarginPct > 100:
		return "target margin bawaan -100 s.d. 100%"
	case s.DeadlineWarnDays < 1 || s.DeadlineWarnDays > 90:
		return "peringatan tenggat 1-90 hari"
	}
	return ""
}

// GetPmSettings: GET /api/pm/settings
func (h *Handler) GetPmSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadPmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// PutPmSettings: PUT /api/pm/settings (Admin)
func (h *Handler) PutPmSettings(w http.ResponseWriter, r *http.Request) {
	s := defaultPmSettings()
	if err := decode(w, r, &s); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := s.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	d := map[string]any{
		"overheadPct": s.OverheadPct, "warnBudgetPct": s.WarnBudgetPct, "includePRCommitment": s.IncludePRCommitment, "includeLaborCommitment": s.IncludeLaborCommitment,
		"overloadMode": s.OverloadMode, "defaultCostRate": s.DefaultCostRate, "defaultMarginPct": s.DefaultMarginPct, "deadlineWarnDays": int64(s.DeadlineWarnDays),
		"updatedAt": time.Now(), "updatedByName": name,
	}
	if _, err := h.FS.Collection(colPmSettings).Doc("main").Set(r.Context(), d); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

/* --------------------------------- helper --------------------------------- */

func daysIncl(a, b string) int { return daysBetween(a, b) + 1 }

// eachWorkday memanggil fn untuk setiap hari kerja (Sen-Jum) dari from s.d. to (maks 800 hari).
func eachWorkday(from, to string, fn func(date string)) {
	t, ok1 := parseDay(from)
	e, ok2 := parseDay(to)
	if !ok1 || !ok2 {
		return
	}
	for n := 0; !t.After(e) && n < 800; n++ {
		if wd := t.Weekday(); wd != time.Saturday && wd != time.Sunday {
			fn(ymd(t))
		}
		t = t.AddDate(0, 0, 1)
	}
}

func maxStr(a, b string) string {
	if a > b {
		return a
	}
	return b
}

func minStr(a, b string) string {
	if a < b {
		return a
	}
	return b
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// pmIsPM: PM proyek (menurut nama) atau Manager/Admin.
func (h *Handler) pmIsPM(ctx context.Context, u *middleware.User, proj map[string]any) bool {
	if isMgrUp(u) {
		return true
	}
	name, _ := h.userIdentity(ctx, u)
	return name != "" && (name == strField(proj, "pmName") || u.UID == strField(proj, "pmUid"))
}

// pmLoadProject memuat proyek; (nil, pesan, nil) bila tidak ada.
func (h *Handler) pmLoadProject(ctx context.Context, id string) (map[string]any, string, error) {
	if badID(id) {
		return nil, "pilih proyek", nil
	}
	snap, err := h.FS.Collection(colPmProjects).Doc(id).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "proyek tidak ditemukan", nil
		}
		return nil, "", err
	}
	d := snap.Data()
	d["id"] = snap.Ref.ID
	return d, "", nil
}

func pmWorkable(p map[string]any) bool {
	return inStrs([]string{"planning", "plan_review", "active"}, strField(p, "status"))
}

// ccCommitActual: komitmen (PR belum jadi PO, sisa PO) dan realisasi (invoice posted) pada cost center.
func (h *Handler) ccCommitActual(ctx context.Context, ccID string, includePR bool) (prC, poC, actual float64, err error) {
	if ccID == "" {
		return 0, 0, 0, nil
	}
	prs, err := h.docsWhere(ctx, colPR, "costCenterId", ccID)
	if err != nil {
		return 0, 0, 0, err
	}
	if includePR {
		for _, d := range prs {
			if st := strField(d, "status"); (st == "pending_approval" || st == "approved") && strField(d, "sourcing") != "ordered" {
				prC += toFloat(d["estimatedTotal"])
			}
		}
	}
	pos, err := h.docsWhere(ctx, colPO, "costCenterId", ccID)
	if err != nil {
		return 0, 0, 0, err
	}
	for _, d := range pos {
		if inStrs(poCommitStatuses, strField(d, "status")) {
			if rest := toFloat(d["total"]) - toFloat(d["invoicedTotal"]); rest > 0 {
				poC += rest
			}
		}
	}
	invs, err := h.docsWhere(ctx, colPInvoices, "costCenterId", ccID)
	if err != nil {
		return 0, 0, 0, err
	}
	for _, d := range invs {
		if strField(d, "status") == "posted" {
			actual += toFloat(d["total"])
		}
	}
	return round2(prC), round2(poC), round2(actual), nil
}

/* ------------------------------ perhitungan proyek ------------------------------ */

type pmCalc struct {
	Tasks, Milestones []map[string]any
	Leaf              []map[string]any
	Progress, Planned float64 // 0..100
	BAC, BaselineBAC  float64
	Adjustments       float64
	BudgetStatus      string
	ByCategory        map[string]float64
	Labor, ProcActual, ProcCommitted, ManualActual, ManualCommitted, LaborCommitted, Overhead float64
	Actual, Committed                                                                         float64
	EV, PV, CPI, SPI, EAC, ETC, VAC                                                           float64
	HasBaseline                                                                               bool
}

func taskWeight(t map[string]any) float64 {
	if w := toFloat(t["estimateHours"]); w > 0 {
		return w
	}
	if d := daysIncl(strField(t, "startDate"), strField(t, "endDate")); d > 0 {
		return float64(d)
	}
	return 1
}

// pmCompute menghitung progres, earned value, dan biaya proyek.
func (h *Handler) pmCompute(ctx context.Context, proj map[string]any, st pmSettings) (*pmCalc, error) {
	id := strField(proj, "id")
	c := &pmCalc{ByCategory: map[string]float64{}}
	tasks, err := h.docsWhere(ctx, colPmTasks, "projectId", id)
	if err != nil {
		return nil, err
	}
	c.Tasks = tasks
	c.Milestones, err = h.docsWhere(ctx, colPmMilestones, "projectId", id)
	if err != nil {
		return nil, err
	}
	hasChild := map[string]bool{}
	for _, t := range tasks {
		if p := strField(t, "parentId"); p != "" {
			hasChild[p] = true
		}
	}
	today := ymd(todayWIB())
	var wSum, wDone, pvSum float64
	for _, t := range tasks {
		if hasChild[strField(t, "id")] {
			continue
		}
		c.Leaf = append(c.Leaf, t)
		w := taskWeight(t)
		wSum += w
		wDone += w * toFloat(t["verifiedPct"]) / 100
		bs, be, bw := strField(t, "startDate"), strField(t, "endDate"), w
		if b, ok := t["baseline"].(map[string]any); ok {
			bs, be, bw = strField(b, "startDate"), strField(b, "endDate"), toFloat(b["weight"])
			c.HasBaseline = true
		}
		span := daysIncl(bs, be)
		if span < 1 {
			continue
		}
		frac := clampF(float64(daysIncl(bs, today))/float64(span), 0, 1)
		if today < bs {
			frac = 0
		}
		pvSum += bw * frac
	}
	if wSum > 0 {
		c.Progress = fmtMoney2(wDone / wSum * 100)
		c.Planned = fmtMoney2(pvSum / wSum * 100)
	}
	if bud, err := h.FS.Collection(colPmBudgets).Doc(id).Get(ctx); err == nil {
		b := bud.Data()
		c.BudgetStatus = strField(b, "status")
		if c.BudgetStatus == "approved" {
			c.BAC = toFloat(b["approvedTotal"])
			for _, a := range anyList(b["adjustments"]) {
				c.Adjustments += toFloat(a["amount"])
			}
			c.BAC = fmtMoney2(c.BAC + c.Adjustments)
		}
	} else if !isNotFound(err) {
		return nil, err
	}
	if b, ok := proj["baseline"].(map[string]any); ok {
		c.BaselineBAC = toFloat(b["cost"])
	}
	// tenaga kerja: timesheet disetujui
	ts, err := h.docsWhere(ctx, colPmTime, "projectId", id)
	if err != nil {
		return nil, err
	}
	for _, t := range ts {
		if strField(t, "status") == "approved" {
			c.Labor += toFloat(t["cost"])
		}
	}
	if st.IncludeLaborCommitment {
		allocs, err := h.docsWhere(ctx, colPmAllocs, "projectId", id)
		if err != nil {
			return nil, err
		}
		for _, a := range allocs {
			if strField(a, "status") != "approved" || strField(a, "endDate") < today {
				continue
			}
			var hrs float64
			eachWorkday(maxStr(strField(a, "startDate"), today), strField(a, "endDate"), func(string) { hrs += toFloat(a["hoursPerDay"]) })
			c.LaborCommitted += hrs * toFloat(a["costRate"])
		}
	}
	// procurement lewat cost center proyek
	prC, poC, act, err := h.ccCommitActual(ctx, strField(proj, "costCenterId"), st.IncludePRCommitment)
	if err != nil {
		return nil, err
	}
	c.ProcActual, c.ProcCommitted = act, prC+poC
	// entri biaya manual yang sudah diverifikasi
	costs, err := h.docsWhere(ctx, colPmCosts, "projectId", id)
	if err != nil {
		return nil, err
	}
	for _, e := range costs {
		if strField(e, "status") != "verified" {
			continue
		}
		cat := strField(e, "category")
		if strField(e, "kind") == "committed" {
			c.ManualCommitted += toFloat(e["amount"])
		} else {
			c.ManualActual += toFloat(e["amount"])
			c.ByCategory[cat] += toFloat(e["amount"])
		}
	}
	direct := c.Labor + c.ProcActual + c.ManualActual
	c.Overhead = fmtMoney2(direct * st.OverheadPct / 100)
	c.ByCategory["labor"] += c.Labor
	c.ByCategory["procurement"] += c.ProcActual
	c.ByCategory["overhead"] += c.Overhead
	c.Actual = fmtMoney2(direct + c.Overhead)
	c.Committed = fmtMoney2(c.ProcCommitted + c.ManualCommitted + c.LaborCommitted)
	c.EV = fmtMoney2(c.BAC * c.Progress / 100)
	c.PV = fmtMoney2(c.BAC * c.Planned / 100)
	if c.Actual > 0 {
		c.CPI = fmtMoney2(c.EV / c.Actual)
	}
	if c.PV > 0 {
		c.SPI = fmtMoney2(c.EV / c.PV)
	}
	c.EAC = c.BAC
	if c.CPI > 0 {
		c.EAC = fmtMoney2(c.BAC / c.CPI)
	}
	if floor := c.Actual + c.Committed; c.EAC < floor {
		c.EAC = fmtMoney2(floor)
	}
	c.ETC = fmtMoney2(c.EAC - c.Actual)
	c.VAC = fmtMoney2(c.BAC - c.EAC)
	return c, nil
}

// ragOf: green/amber/red menurut indeks kinerja (SPI/CPI). 0 = belum ada data -> green.
func ragOf(idx float64) string {
	switch {
	case idx == 0 || idx >= 0.95:
		return "green"
	case idx >= 0.85:
		return "amber"
	}
	return "red"
}
