package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"erp-backend/internal/middleware"
)

// Modul Reporting & Business Intelligence.
// Katalog laporan (bi_reports*.go) menghasilkan tabel seragam (biResult) dari data modul sumber; hasil yang sama dipakai tampilan,
// ekspor Excel/PDF/CSV, dan laporan terjadwal. KPI, analitik, dan budget vs actual membaca data modul sumber (tidak menyalin data).

const (
	colBiKpis      = "bi_kpis"
	colBiActions   = "bi_actions"
	colBiPublished = "bi_published"
	colBiVariance  = "bi_variance"
	colBiDecisions = "bi_decisions"
	colBiSchedules = "bi_schedules"
	colBiRuns      = "bi_runs"
	colBiFiles     = "bi_files"
	colBiSettings  = "bi_settings"
)

const dtBIReport = "bireport" // laporan keuangan final yang diterbitkan memakai engine approval

// BiMenus: menu modul Reporting & BI.
var BiMenus = []string{"bi-dashboard", "bi-ops", "bi-finance", "bi-sales-inv", "bi-analytics", "bi-budget", "bi-export"}

func init() {
	procKinds[dtBIReport] = procKind{dtBIReport, colBiPublished, "laporan tidak ditemukan", "reportNumber", "approved", "rejected", "revision"}
}

/* --------------------------------- tipe hasil --------------------------------- */

type biCol struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Type  string `json:"type"` // text | int | num | money | pct | date
}

type biKV struct {
	Label string `json:"label"`
	Value any    `json:"value"`
	Type  string `json:"type"`
}

type biChart struct {
	Type   string  `json:"type"` // bar | line
	XKey   string  `json:"xKey"`
	Series []biCol `json:"series"`
	Limit  int     `json:"limit"`
}

type biResult struct {
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	Columns     []biCol          `json:"columns"`
	Rows        []map[string]any `json:"rows"`
	Summary     []biKV           `json:"summary"`
	Notes       []string         `json:"notes"`
	Chart       *biChart         `json:"chart,omitempty"`
	Params      map[string]any   `json:"params"`
	GeneratedAt time.Time        `json:"generatedAt"`
	Truncated   bool             `json:"truncated"`
}

type biOpt struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type biParam struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Type    string  `json:"type"` // date | select | number | text | period
	Options []biOpt `json:"options,omitempty"`
	Default string  `json:"default"`
}

type biParams map[string]string

func (p biParams) str(k, def string) string {
	if v := strings.TrimSpace(p[k]); v != "" {
		return v
	}
	return def
}

func (p biParams) num(k string, def float64) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(p[k]), 64)
	if err != nil || badNumber(v) {
		return def
	}
	return v
}

func (p biParams) date(k, def string) string {
	if v := strings.TrimSpace(p[k]); okDate(v) {
		return v
	}
	return def
}

type biReport struct {
	ID          string
	Title       string
	Category    string // ops | finance | salesinv | analytics | budget
	Description string
	Menus       []string // izin menu modul sumber (salah satu cukup); kosong = cukup izin menu BI
	Params      []biParam
	Run         func(h *Handler, ctx context.Context, p biParams) (*biResult, error)
}

var biReports []biReport

func biFind(id string) *biReport {
	for i := range biReports {
		if biReports[i].ID == id {
			return &biReports[i]
		}
	}
	return nil
}

// resolvePeriod: spesifikasi periode relatif -> (from, to).
func resolvePeriod(spec, today string) (string, string, bool) {
	t, ok := parseDay(today)
	if !ok {
		return "", "", false
	}
	first := func(y int, m time.Month) time.Time { return time.Date(y, m, 1, 0, 0, 0, 0, t.Location()) }
	y, m := t.Year(), t.Month()
	switch spec {
	case "this_month":
		return ymd(first(y, m)), today, true
	case "last_month":
		return ymd(first(y, m).AddDate(0, -1, 0)), ymd(first(y, m).AddDate(0, 0, -1)), true
	case "this_quarter":
		return ymd(first(y, time.Month((int(m)-1)/3*3+1))), today, true
	case "last_quarter":
		qm := first(y, time.Month((int(m)-1)/3*3+1))
		return ymd(qm.AddDate(0, -3, 0)), ymd(qm.AddDate(0, 0, -1)), true
	case "ytd":
		return ymd(first(y, 1)), today, true
	case "last_year":
		return ymd(first(y-1, 1)), ymd(first(y, 1).AddDate(0, 0, -1)), true
	case "last_7d":
		return addDays(today, -6), today, true
	case "last_30d":
		return addDays(today, -29), today, true
	case "last_90d":
		return addDays(today, -89), today, true
	case "last_12m":
		return ymd(first(y, m).AddDate(-1, 1, 0)), today, true
	}
	return "", "", false
}

// withPeriod menerapkan p["period"] (bila ada) ke p["from"]/p["to"].
func withPeriod(p biParams) biParams {
	if spec := strings.TrimSpace(p["period"]); spec != "" {
		if f, t, ok := resolvePeriod(spec, ymd(todayWIB())); ok {
			q := biParams{}
			for k, v := range p {
				q[k] = v
			}
			q["from"], q["to"] = f, t
			return q
		}
	}
	return p
}

// prevRange: rentang dengan panjang sama tepat sebelum from.
func prevRange(from, to string) (string, string) {
	n := daysIncl(from, to)
	return addDays(from, -n), addDays(from, -1)
}

/* ----------------------------------- pengaturan ----------------------------------- */

type biSettings struct {
	VariancePct      float64 `json:"variancePct"`      // toleransi selisih anggaran (%)
	KpiWarnPct       float64 `json:"kpiWarnPct"`       // KPI di bawah target tetapi >= ambang ini = kuning
	MaxExportRows    int     `json:"maxExportRows"`    // batas baris pada ekspor
	SchedulerEnabled bool    `json:"schedulerEnabled"` // jalankan scheduler dalam proses
	MaxFailures      int     `json:"maxFailures"`      // jadwal dinonaktifkan setelah gagal berturut-turut
	AnomalyZ         float64 `json:"anomalyZ"`         // ambang z-score anomali
}

func defaultBiSettings() biSettings {
	return biSettings{VariancePct: 10, KpiWarnPct: 90, MaxExportRows: 20000, SchedulerEnabled: true, MaxFailures: 5, AnomalyZ: 2.5}
}

func (h *Handler) loadBiSettings(ctx context.Context) (biSettings, error) {
	s := defaultBiSettings()
	snap, err := h.FS.Collection(colBiSettings).Doc("main").Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return s, nil
		}
		return s, err
	}
	d := snap.Data()
	s.VariancePct = numOr(d, "variancePct", s.VariancePct)
	s.KpiWarnPct = numOr(d, "kpiWarnPct", s.KpiWarnPct)
	s.MaxExportRows = int(numOr(d, "maxExportRows", float64(s.MaxExportRows)))
	s.MaxFailures = int(numOr(d, "maxFailures", float64(s.MaxFailures)))
	s.AnomalyZ = numOr(d, "anomalyZ", s.AnomalyZ)
	if v, ok := d["schedulerEnabled"].(bool); ok {
		s.SchedulerEnabled = v
	}
	return s, nil
}

func (s *biSettings) validate() string {
	switch {
	case badNumber(s.VariancePct) || s.VariancePct < 0 || s.VariancePct > 100:
		return "toleransi selisih 0-100%"
	case badNumber(s.KpiWarnPct) || s.KpiWarnPct < 1 || s.KpiWarnPct > 100:
		return "ambang kuning KPI 1-100%"
	case s.MaxExportRows < 100 || s.MaxExportRows > 100000:
		return "batas baris ekspor 100-100000"
	case s.MaxFailures < 1 || s.MaxFailures > 50:
		return "batas gagal berturut-turut 1-50"
	case badNumber(s.AnomalyZ) || s.AnomalyZ < 1 || s.AnomalyZ > 6:
		return "ambang z-score anomali 1-6"
	}
	return ""
}

// GetBiSettings: GET /api/bi/settings
func (h *Handler) GetBiSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadBiSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// PutBiSettings: PUT /api/bi/settings (Admin)
func (h *Handler) PutBiSettings(w http.ResponseWriter, r *http.Request) {
	s := defaultBiSettings()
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
		"variancePct": s.VariancePct, "kpiWarnPct": s.KpiWarnPct, "maxExportRows": int64(s.MaxExportRows), "schedulerEnabled": s.SchedulerEnabled,
		"maxFailures": int64(s.MaxFailures), "anomalyZ": s.AnomalyZ, "updatedAt": time.Now(), "updatedByName": name,
	}
	if _, err := h.FS.Collection(colBiSettings).Doc("main").Set(r.Context(), d); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

/* ------------------------------- eksekusi & akses ------------------------------- */

// callJSON memanggil handler HTTP internal (laporan Finance yang sudah ada) dan mengembalikan JSON-nya.
func (h *Handler) callJSON(ctx context.Context, fn http.HandlerFunc, q url.Values) (any, error) {
	req := httptest.NewRequest(http.MethodGet, "/internal?"+q.Encode(), nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	fn(rec, req)
	var out any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		return nil, fmt.Errorf("respons laporan internal tidak valid")
	}
	if rec.Code >= 400 {
		if m, ok := out.(map[string]any); ok {
			return nil, fmt.Errorf("%v", m["error"])
		}
		return nil, fmt.Errorf("laporan internal gagal (%d)", rec.Code)
	}
	return out, nil
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

func asRows(v any) []map[string]any {
	out := []map[string]any{}
	if l, ok := v.([]any); ok {
		for _, x := range l {
			if m, ok := x.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}

// reportAllowed: Admin/Super Admin melihat semua; lainnya harus punya salah satu menu modul sumber laporan tersebut.
func (h *Handler) reportAllowed(ctx context.Context, u *middleware.User, rep *biReport) bool {
	if u == nil {
		return false
	}
	if len(rep.Menus) == 0 || u.IsAdmin() {
		return true
	}
	set, err := h.configuredMenus(ctx, u.RoleName)
	if err != nil {
		return false
	}
	for _, m := range rep.Menus {
		if set[m] {
			return true
		}
	}
	return false
}

// runReport menjalankan laporan dan menormalkan hasilnya.
func (h *Handler) runReport(ctx context.Context, rep *biReport, p biParams) (*biResult, error) {
	p = withPeriod(p)
	res, err := rep.Run(h, ctx, p)
	if err != nil {
		return nil, err
	}
	res.ID, res.Title, res.GeneratedAt = rep.ID, firstNonEmpty(res.Title, rep.Title), time.Now()
	if res.Columns == nil {
		res.Columns = []biCol{}
	}
	if res.Rows == nil {
		res.Rows = []map[string]any{}
	}
	if res.Summary == nil {
		res.Summary = []biKV{}
	}
	if res.Notes == nil {
		res.Notes = []string{}
	}
	pm := map[string]any{}
	for k, v := range p {
		if v != "" {
			pm[k] = v
		}
	}
	res.Params = pm
	s, err := h.loadBiSettings(ctx)
	if err != nil {
		return nil, err
	}
	if len(res.Rows) > s.MaxExportRows*2 {
		res.Rows, res.Truncated = res.Rows[:s.MaxExportRows*2], true
	}
	return res, nil
}

func queryParams(r *http.Request) biParams {
	p := biParams{}
	for k, v := range r.URL.Query() {
		if len(v) > 0 {
			p[k] = v[0]
		}
	}
	return p
}

type catalogItem struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
	Params      []biParam `json:"params"`
}

// ListReportCatalog: GET /api/bi/catalog?category= — laporan yang boleh diakses user.
func (h *Handler) ListReportCatalog(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	cat := r.URL.Query().Get("category")
	out := []catalogItem{}
	for i := range biReports {
		rep := &biReports[i]
		if (cat != "" && rep.Category != cat) || !h.reportAllowed(r.Context(), u, rep) {
			continue
		}
		out = append(out, catalogItem{rep.ID, rep.Title, rep.Category, rep.Description, rep.Params})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	writeJSON(w, http.StatusOK, out)
}

// RunReport: GET /api/bi/reports/{id}/run?...
func (h *Handler) RunReport(w http.ResponseWriter, r *http.Request) {
	rep := biFind(r.PathValue("id"))
	if rep == nil {
		writeError(w, http.StatusNotFound, "laporan tidak ditemukan")
		return
	}
	if !h.reportAllowed(r.Context(), middleware.FromContext(r.Context()), rep) {
		writeError(w, http.StatusForbidden, "akses ditolak: Anda tidak memiliki izin atas data sumber laporan ini")
		return
	}
	res, err := h.runReport(r.Context(), rep, queryParams(r))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

/* --------------------------------- helper hasil --------------------------------- */

func bcol(key, label, typ string) biCol { return biCol{key, label, typ} }

func bkv(label string, v any, typ string) biKV { return biKV{label, v, typ} }

func dateOf(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		if len(v) >= 10 {
			return v[:10]
		}
		return v
	case time.Time:
		return wibDate(v)
	}
	return ""
}

func ymKey(date string) string {
	if len(date) >= 7 {
		return date[:7]
	}
	return ""
}

func avgOf(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	s := 0.0
	for _, v := range vals {
		s += v
	}
	return s / float64(len(vals))
}

func stdOf(vals []float64) float64 {
	if len(vals) < 2 {
		return 0
	}
	m := avgOf(vals)
	s := 0.0
	for _, v := range vals {
		s += (v - m) * (v - m)
	}
	return sqrtF(s / float64(len(vals)))
}

func sqrtF(x float64) float64 {
	if x <= 0 {
		return 0
	}
	z := x
	for i := 0; i < 40; i++ {
		z = (z + x/z) / 2
	}
	return z
}

func pctOf(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return fmtMoney2(a / b * 100)
}
