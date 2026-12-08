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

// 1.4 Budgeting & Financial Reporting.
//
// Anggaran (budgets) disusun per tahun dan per cost center (kosong = tingkat perusahaan), berisi baris akun pendapatan/beban dengan nilai
// 12 bulan. Alur: draft -> submitted (departemen mengajukan) -> reviewed (Finance memeriksa asumsi & konsolidasi) -> approved (manajemen:
// Admin/Super Admin) ; revision | rejected. Anggaran approved dikunci; perubahan lewat versi baru, dan saat versi baru disetujui versi lama
// berstatus superseded. Hanya satu anggaran approved per (tahun, cost center).
// Kontrol anggaran (finBudgetGate) dievaluasi pada jurnal manual dan pengeluaran kas ber-cost center: realisasi tahun berjalan (GL) + transaksi
// dibandingkan total anggaran tahunan akun tersebut. Kebijakan (fin_settings.budgetPolicy): warn = peringatan, approval = wajib approval, block = ditolak.
// Laporan: budget vs actual (YTD per akun/cost center), laba rugi, dan neraca dari GL.

type budgetLineIn struct {
	AccountCode string    `json:"accountCode"`
	Months      []float64 `json:"months"`
	Note        string    `json:"note"`
}

type budgetIn struct {
	Year         int            `json:"year"`
	CostCenterID string         `json:"costCenterId"`
	Title        string         `json:"title"`
	Assumptions  string         `json:"assumptions"`
	Lines        []budgetLineIn `json:"lines"`
}

const budNotFound = "anggaran tidak ditemukan"

func (h *Handler) buildBudget(ctx context.Context, in *budgetIn) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.CostCenterID, in.Title, in.Assumptions = t(in.CostCenterID), t(in.Title), t(in.Assumptions)
	cy := todayWIB().Year()
	switch {
	case in.Year < cy-1 || in.Year > cy+3:
		return nil, fmt.Sprintf("tahun anggaran harus antara %d dan %d", cy-1, cy+3), nil
	case len(in.Title) < 2 || len(in.Title) > 100:
		return nil, "judul anggaran 2-100 karakter", nil
	case len(in.Assumptions) > 1000:
		return nil, "asumsi maksimal 1000 karakter", nil
	case len(in.Lines) == 0 || len(in.Lines) > 200:
		return nil, "isi 1-200 baris akun anggaran", nil
	}
	ccName := "Perusahaan (tanpa cost center)"
	if in.CostCenterID != "" {
		ccs, err := h.idMap(ctx, colCostCenters)
		if err != nil {
			return nil, "", err
		}
		cc := ccs[in.CostCenterID]
		if cc == nil {
			return nil, "cost center tidak ditemukan", nil
		}
		ccName = strField(cc, "code") + " — " + strField(cc, "name")
	}
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return nil, "", err
	}
	lines := []any{}
	seen := map[string]bool{}
	var rev, exp float64
	for i, l := range in.Lines {
		n := i + 1
		code := t(l.AccountCode)
		a := coa.byCode[code]
		switch {
		case a == nil || a["active"] == false:
			return nil, fmt.Sprintf("baris #%d: akun tidak ditemukan/tidak aktif", n), nil
		case strField(a, "type") != "revenue" && strField(a, "type") != "expense":
			return nil, fmt.Sprintf("baris #%d: anggaran hanya untuk akun pendapatan atau beban", n), nil
		case seen[code]:
			return nil, fmt.Sprintf("baris #%d: akun %s terduplikasi", n, code), nil
		case len(l.Months) != 12:
			return nil, fmt.Sprintf("baris #%d: isi 12 nilai bulanan", n), nil
		case len(l.Note) > 200:
			return nil, fmt.Sprintf("baris #%d: catatan maksimal 200 karakter", n), nil
		}
		seen[code] = true
		months := make([]any, 12)
		total := 0.0
		for k, v := range l.Months {
			v = fmtMoney2(v)
			if badNumber(v) || v < 0 || v > 1e13 {
				return nil, fmt.Sprintf("baris #%d: nilai bulan %d tidak valid (0 atau lebih)", n, k+1), nil
			}
			months[k] = v
			total += v
		}
		if total <= 0 {
			return nil, fmt.Sprintf("baris #%d: total anggaran harus lebih dari 0", n), nil
		}
		if strField(a, "type") == "revenue" {
			rev += total
		} else {
			exp += total
		}
		lines = append(lines, map[string]any{"accountCode": code, "accountName": strField(a, "name"), "accountType": strField(a, "type"), "months": months, "total": fmtMoney2(total), "note": strings.TrimSpace(l.Note)})
	}
	return map[string]any{
		"year": int64(in.Year), "costCenterId": in.CostCenterID, "costCenterName": ccName, "title": in.Title, "assumptions": in.Assumptions, "lines": lines,
		"totalRevenue": fmtMoney2(rev), "totalExpense": fmtMoney2(exp), "plannedResult": fmtMoney2(rev - exp),
	}, "", nil
}

func budgetSlim(d map[string]any) map[string]any {
	out := make(map[string]any, len(d))
	for k, v := range d {
		if k != "lines" && k != "history" {
			out[k] = v
		}
	}
	out["lineCount"] = int64(len(anyList(d["lines"])))
	return out
}

// ListFinBudgets: GET /api/finance/budgets?year=
func (h *Handler) ListFinBudgets(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colFinBudgets)
	if err != nil {
		serverError(w, err)
		return
	}
	y := r.URL.Query().Get("year")
	out := []map[string]any{}
	for _, b := range list {
		if y != "" && strconv.FormatInt(toInt(b["year"]), 10) != y {
			continue
		}
		out = append(out, budgetSlim(b))
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := toInt(out[i]["year"]), toInt(out[j]["year"]); a != b {
			return a > b
		}
		return strField(out[i], "costCenterName") < strField(out[j], "costCenterName")
	})
	writeJSON(w, http.StatusOK, out)
}

// GetBudget: GET /api/finance/budgets/{id}
func (h *Handler) GetBudget(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colFinBudgets, budNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

func (h *Handler) saveBudget(w http.ResponseWriter, r *http.Request, create bool) {
	var in budgetIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildBudget(r.Context(), &in)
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
	if create {
		existing, err := h.docsWhere(r.Context(), colFinBudgets, "costCenterId", in.CostCenterID)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, e := range existing {
			if toInt(e["year"]) == int64(in.Year) && inStrs([]string{"draft", "submitted", "reviewed", "revision", "approved"}, strField(e, "status")) {
				writeError(w, http.StatusConflict, fmt.Sprintf("sudah ada anggaran %s untuk %s tahun %d; gunakan versi baru", strField(e, "budgetNumber"), strField(d, "costCenterName"), in.Year))
				return
			}
		}
		d["status"], d["version"], d["previousId"] = "draft", int64(1), ""
		d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
		d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
		period := strconv.Itoa(in.Year)
		ref, _, err := h.createNumbered(r.Context(), colFinBudgets, "bud_"+period, "BUD", period, "budgetNumber", d)
		if err != nil {
			serverError(w, err)
			return
		}
		h.writeDoc(w, r, ref, http.StatusCreated)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colFinBudgets, budNotFound)
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "anggaran berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	if toInt(old["year"]) != int64(in.Year) || strField(old, "costCenterId") != in.CostCenterID {
		writeError(w, http.StatusBadRequest, "tahun dan cost center tidak dapat diubah")
		return
	}
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))}, firestore.Update{Path: "updatedAt", Value: now})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, budNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CreateBudget: POST /api/finance/budgets
func (h *Handler) CreateBudget(w http.ResponseWriter, r *http.Request) { h.saveBudget(w, r, true) }

// UpdateBudget: PUT /api/finance/budgets/{id}
func (h *Handler) UpdateBudget(w http.ResponseWriter, r *http.Request) { h.saveBudget(w, r, false) }

// DeleteFinBudget: DELETE /api/finance/budgets/{id}
func (h *Handler) DeleteFinBudget(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colFinBudgets, budNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "anggaran berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// BudgetFlow memproses transisi status anggaran. from -> to dengan aturan pemisahan tugas.
func (h *Handler) BudgetFlow(action string) http.HandlerFunc {
	type rule struct {
		from     []string
		to       string
		needNote bool
		sod      bool
	}
	rules := map[string]rule{
		"submit":  {[]string{"draft", "revision"}, "submitted", false, false},
		"review":  {[]string{"submitted"}, "reviewed", false, true},
		"approve": {[]string{"reviewed"}, "approved", false, true},
		"reject":  {[]string{"submitted", "reviewed"}, "rejected", true, true},
		"revise":  {[]string{"submitted", "reviewed"}, "revision", true, true},
	}
	return func(w http.ResponseWriter, r *http.Request) {
		ru := rules[action]
		note := ""
		if action != "submit" {
			var ok bool
			if note, ok = noteFromBody(w, r, ru.needNote); !ok {
				return
			}
		}
		ref, d, ok := h.loadDoc(w, r, colFinBudgets, budNotFound)
		if !ok {
			return
		}
		st := strField(d, "status")
		if !inStrs(ru.from, st) {
			writeError(w, http.StatusConflict, "anggaran berstatus \""+st+"\" tidak dapat diproses")
			return
		}
		u := middleware.FromContext(r.Context())
		if ru.sod && strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
			writeError(w, http.StatusForbidden, "pembuat anggaran tidak dapat memproses anggarannya sendiri")
			return
		}
		name, _ := h.userIdentity(r.Context(), u)
		now := time.Now()
		ups := []firestore.Update{
			{Path: "status", Value: ru.to}, {Path: "decisionNote", Value: note},
			{Path: "history", Value: appendHist(d, histEntry(u, name, action, st, ru.to, note))}, {Path: "updatedAt", Value: now},
		}
		switch action {
		case "review":
			ups = append(ups, firestore.Update{Path: "reviewedByName", Value: name}, firestore.Update{Path: "reviewedAt", Value: now})
		case "approve":
			ups = append(ups, firestore.Update{Path: "approvedByName", Value: name}, firestore.Update{Path: "approvedAt", Value: now})
			// versi lama untuk tahun & cost center yang sama menjadi superseded
			others, err := h.docsWhere(r.Context(), colFinBudgets, "costCenterId", strField(d, "costCenterId"))
			if err != nil {
				serverError(w, err)
				return
			}
			for _, o := range others {
				if strField(o, "id") != ref.ID && toInt(o["year"]) == toInt(d["year"]) && strField(o, "status") == "approved" {
					if _, err := h.FS.Collection(colFinBudgets).Doc(strField(o, "id")).Update(r.Context(), []firestore.Update{{Path: "status", Value: "superseded"}, {Path: "supersededBy", Value: ref.ID}, {Path: "updatedAt", Value: now}}); err != nil {
						serverError(w, err)
						return
					}
				}
			}
		}
		if err := h.txUpdateIf(r.Context(), ref, ru.from, ups); writeTxError(w, err, budNotFound) {
			return
		}
		h.writeDoc(w, r, ref, http.StatusOK)
	}
}

// NewBudgetVersion: POST /api/finance/budgets/{id}/new-version {note} — salinan draft dari anggaran approved.
func (h *Handler) NewBudgetVersion(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colFinBudgets, budNotFound)
	if !ok {
		return
	}
	if strField(d, "status") != "approved" {
		writeError(w, http.StatusConflict, "versi baru hanya dari anggaran yang sudah disetujui")
		return
	}
	others, err := h.docsWhere(r.Context(), colFinBudgets, "costCenterId", strField(d, "costCenterId"))
	if err != nil {
		serverError(w, err)
		return
	}
	for _, o := range others {
		if toInt(o["year"]) == toInt(d["year"]) && inStrs([]string{"draft", "submitted", "reviewed", "revision"}, strField(o, "status")) {
			writeError(w, http.StatusConflict, "sudah ada versi anggaran yang masih berjalan ("+strField(o, "budgetNumber")+")")
			return
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	nd := map[string]any{}
	for _, k := range []string{"year", "costCenterId", "costCenterName", "title", "assumptions", "lines", "totalRevenue", "totalExpense", "plannedResult"} {
		nd[k] = d[k]
	}
	nd["status"], nd["version"], nd["previousId"], nd["revisionReason"] = "draft", toInt(d["version"])+1, ref.ID, note
	nd["history"] = []any{histEntry(u, name, "create", "", "draft", "versi baru dari "+strField(d, "budgetNumber")+": "+note)}
	nd["createdAt"], nd["updatedAt"], nd["createdBy"], nd["createdByName"] = now, now, u.UID, name
	period := strconv.FormatInt(toInt(d["year"]), 10)
	nref, _, err := h.createNumbered(r.Context(), colFinBudgets, "bud_"+period, "BUD", period, "budgetNumber", nd)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, nref, http.StatusCreated)
}

/* --------------------------------- konsolidasi --------------------------------- */

// BudgetConsolidated: GET /api/finance/budgets/consolidated?year=&include=approved|pipeline
func (h *Handler) BudgetConsolidated(w http.ResponseWriter, r *http.Request) {
	year, include := r.URL.Query().Get("year"), r.URL.Query().Get("include")
	if year == "" {
		year = strconv.Itoa(todayWIB().Year())
	}
	list, err := h.listDocs(r.Context(), colFinBudgets)
	if err != nil {
		serverError(w, err)
		return
	}
	statuses := []string{"approved"}
	if include == "pipeline" {
		statuses = []string{"submitted", "reviewed", "approved"}
	}
	type acc struct {
		code, name, typ string
		months          [12]float64
	}
	byAcc := map[string]*acc{}
	byCC := []map[string]any{}
	used := []string{}
	var rev, exp float64
	for _, b := range list {
		if strconv.FormatInt(toInt(b["year"]), 10) != year || !inStrs(statuses, strField(b, "status")) {
			continue
		}
		used = append(used, strField(b, "budgetNumber"))
		byCC = append(byCC, map[string]any{"budgetId": strField(b, "id"), "budgetNumber": strField(b, "budgetNumber"), "costCenterName": strField(b, "costCenterName"), "status": strField(b, "status"), "revenue": toFloat(b["totalRevenue"]), "expense": toFloat(b["totalExpense"]), "result": toFloat(b["plannedResult"]), "assumptions": strField(b, "assumptions")})
		rev += toFloat(b["totalRevenue"])
		exp += toFloat(b["totalExpense"])
		for _, l := range anyList(b["lines"]) {
			c := strField(l, "accountCode")
			a := byAcc[c]
			if a == nil {
				a = &acc{code: c, name: strField(l, "accountName"), typ: strField(l, "accountType")}
				byAcc[c] = a
			}
			if ms, ok := l["months"].([]any); ok {
				for i := 0; i < 12 && i < len(ms); i++ {
					a.months[i] += toFloat(ms[i])
				}
			}
		}
	}
	rows := []map[string]any{}
	for _, a := range byAcc {
		tot := 0.0
		ms := make([]any, 12)
		for i, v := range a.months {
			ms[i] = fmtMoney2(v)
			tot += v
		}
		rows = append(rows, map[string]any{"accountCode": a.code, "accountName": a.name, "accountType": a.typ, "months": ms, "total": fmtMoney2(tot)})
	}
	sort.Slice(rows, func(i, j int) bool { return strField(rows[i], "accountCode") < strField(rows[j], "accountCode") })
	writeJSON(w, http.StatusOK, map[string]any{"year": year, "include": include, "budgets": used, "byCostCenter": byCC, "rows": rows, "totalRevenue": fmtMoney2(rev), "totalExpense": fmtMoney2(exp), "plannedResult": fmtMoney2(rev - exp)})
}

/* ------------------------------ kontrol anggaran ------------------------------ */

func (h *Handler) approvedBudgetIndex(ctx context.Context, year int64) (map[string]map[string]float64, map[string]string, error) {
	list, err := h.listDocs(ctx, colFinBudgets)
	if err != nil {
		return nil, nil, err
	}
	idx := map[string]map[string]float64{}
	names := map[string]string{}
	for _, b := range list {
		if strField(b, "status") != "approved" || toInt(b["year"]) != year {
			continue
		}
		cc := strField(b, "costCenterId")
		idx[cc] = map[string]float64{}
		names[cc] = strField(b, "costCenterName")
		for _, l := range anyList(b["lines"]) {
			idx[cc][strField(l, "accountCode")] = toFloat(l["total"])
		}
	}
	return idx, names, nil
}

// finBudgetGate mengevaluasi baris transaksi (accountCode, debit, credit, costCenterId) terhadap anggaran approved tahun transaksi.
func (h *Handler) finBudgetGate(ctx context.Context, date string, lines []map[string]any) ([]string, bool, string, error) {
	if !okDate(date) {
		return nil, false, "", nil
	}
	year := int64(0)
	fmt.Sscanf(date[:4], "%d", &year)
	idx, names, err := h.approvedBudgetIndex(ctx, year)
	if err != nil {
		return nil, false, "", err
	}
	if len(idx) == 0 {
		return nil, false, "", nil
	}
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return nil, false, "", err
	}
	pending := map[string]float64{}
	for _, l := range lines {
		cc, code := strField(l, "costCenterId"), strField(l, "accountCode")
		if cc == "" || strField(coa.byCode[code], "type") != "expense" {
			continue
		}
		if net := toFloat(l["debit"]) - toFloat(l["credit"]); net > 0 {
			pending[cc+"|"+code] += net
		}
	}
	if len(pending) == 0 {
		return nil, false, "", nil
	}
	rows, err := h.postedRows(ctx)
	if err != nil {
		return nil, false, "", err
	}
	actual := map[string]float64{}
	yp := date[:4]
	for _, r := range rows {
		if r.CostCenterID != "" && strings.HasPrefix(r.Date, yp) {
			actual[r.CostCenterID+"|"+r.Code] += r.Debit - r.Credit
		}
	}
	s, err := h.loadFinSettings(ctx)
	if err != nil {
		return nil, false, "", err
	}
	warns := []string{}
	keys := make([]string, 0, len(pending))
	for k := range pending {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts := strings.SplitN(k, "|", 2)
		cc, code := parts[0], parts[1]
		lineBud, has := idx[cc]
		if !has {
			continue // cost center tidak punya anggaran approved: tidak dikontrol
		}
		budget, ok := lineBud[code]
		an := strField(coa.byCode[code], "name")
		switch {
		case !ok:
			warns = append(warns, fmt.Sprintf("%s tidak dianggarkan pada %s tahun %d", an, names[cc], year))
		case actual[k]+pending[k] > budget+0.005:
			warns = append(warns, fmt.Sprintf("anggaran %s %s terlampaui: anggaran %s, realisasi %s + transaksi ini %s", an, names[cc], fmtRp(budget), fmtRp(actual[k]), fmtRp(pending[k])))
		}
	}
	if len(warns) == 0 {
		return nil, false, "", nil
	}
	switch s.BudgetPolicy {
	case "block":
		return warns, false, "Transaksi diblokir kebijakan anggaran: " + strings.Join(warns, "; "), nil
	case "approval":
		return warns, true, "", nil
	}
	return warns, false, "", nil
}

// FinBudgetCheck: GET /api/finance/budgets/check?accountCode=&costCenterId=&date=&amount=
func (h *Handler) FinBudgetCheck(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var amt float64
	if _, err := fmt.Sscanf(q.Get("amount"), "%g", &amt); err != nil || badNumber(amt) || amt <= 0 {
		return400(w, "amount harus angka > 0")
		return
	}
	date := q.Get("date")
	if date == "" {
		date = ymd(todayWIB())
	}
	warns, need, block, err := h.finBudgetGate(r.Context(), date, []map[string]any{{"accountCode": q.Get("accountCode"), "debit": amt, "credit": 0.0, "costCenterId": q.Get("costCenterId")}})
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"warnings": warns, "needApproval": need, "blocked": block != "", "message": block})
}

/* ------------------------------- budget vs actual ------------------------------- */

// BudgetVsActual: GET /api/finance/budgets/vs-actual?year=&month=&costCenterId=
func (h *Handler) BudgetVsActual(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	today := todayWIB()
	year := int64(today.Year())
	if y := q.Get("year"); y != "" {
		if _, err := fmt.Sscanf(y, "%d", &year); err != nil || year < 2000 || year > 2100 {
			return400(w, "tahun tidak valid")
			return
		}
	}
	month := 12
	if int(year) == today.Year() {
		month = int(today.Month())
	}
	if m := q.Get("month"); m != "" {
		if _, err := fmt.Sscanf(m, "%d", &month); err != nil || month < 1 || month > 12 {
			return400(w, "bulan 1-12")
			return
		}
	}
	ccFilter, hasCC := q["costCenterId"]
	cc := ""
	if hasCC && len(ccFilter) > 0 {
		cc = strings.TrimSpace(ccFilter[0])
	}
	budgets, err := h.listDocs(r.Context(), colFinBudgets)
	if err != nil {
		serverError(w, err)
		return
	}
	rowsGL, err := h.postedRows(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	type key struct{ cc, code string }
	actual := map[key]*[12]float64{}
	yp := strconv.FormatInt(year, 10)
	coa, err := h.loadCOA(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	for _, g := range rowsGL {
		if !strings.HasPrefix(g.Date, yp) || g.Type == "closing" {
			continue
		}
		t := strField(coa.byCode[g.Code], "type")
		if t != "revenue" && t != "expense" {
			continue
		}
		m := int(g.Date[5]-'0')*10 + int(g.Date[6]-'0')
		k := key{g.CostCenterID, g.Code}
		if actual[k] == nil {
			actual[k] = &[12]float64{}
		}
		actual[k][m-1] += natural(t, g.Debit-g.Credit)
	}
	out := []map[string]any{}
	var tRevB, tRevA, tExpB, tExpA float64
	for _, b := range budgets {
		if strField(b, "status") != "approved" || toInt(b["year"]) != year || (hasCC && strField(b, "costCenterId") != cc) {
			continue
		}
		for _, l := range anyList(b["lines"]) {
			code := strField(l, "accountCode")
			k := key{strField(b, "costCenterId"), code}
			ms, _ := l["months"].([]any)
			var bud, act float64
			bm, am := make([]any, 12), make([]any, 12)
			for i := 0; i < 12; i++ {
				bv := 0.0
				if i < len(ms) {
					bv = toFloat(ms[i])
				}
				av := 0.0
				if a := actual[k]; a != nil {
					av = a[i]
				}
				bm[i], am[i] = bv, fmtMoney2(av)
				if i < month {
					bud += bv
					act += av
				}
			}
			annual := toFloat(l["total"])
			typ := strField(l, "accountType")
			variance := bud - act // beban: positif = hemat
			if typ == "revenue" {
				variance = act - bud // pendapatan: positif = melebihi target
				tRevB += bud
				tRevA += act
			} else {
				tExpB += bud
				tExpA += act
			}
			pct := 0.0
			if bud > 0 {
				pct = math.Round(act/bud*1000) / 10
			}
			out = append(out, map[string]any{
				"costCenterId": strField(b, "costCenterId"), "costCenterName": strField(b, "costCenterName"), "accountCode": code, "accountName": strField(l, "accountName"), "type": typ,
				"budgetYTD": fmtMoney2(bud), "actualYTD": fmtMoney2(act), "variance": fmtMoney2(variance), "favorable": variance >= 0, "utilizationPct": pct, "annualBudget": annual,
				"remaining": fmtMoney2(annual - act), "budgetMonths": bm, "actualMonths": am,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := strField(out[i], "costCenterName"), strField(out[j], "costCenterName"); a != b {
			return a < b
		}
		return strField(out[i], "accountCode") < strField(out[j], "accountCode")
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"year": year, "month": month, "rows": out,
		"summary": map[string]any{"revenueBudget": fmtMoney2(tRevB), "revenueActual": fmtMoney2(tRevA), "expenseBudget": fmtMoney2(tExpB), "expenseActual": fmtMoney2(tExpA), "resultBudget": fmtMoney2(tRevB - tExpB), "resultActual": fmtMoney2(tRevA - tExpA)},
	})
}

/* ------------------------------- laporan keuangan ------------------------------- */

type stmtAcc struct {
	Code, Name string
	Amount     float64
}

func sectionOf(accs map[string]float64, coa *coaIndex, typ string, groups ...string) ([]map[string]any, float64) {
	rows := []map[string]any{}
	total := 0.0
	codes := make([]string, 0, len(accs))
	for c := range accs {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for _, c := range codes {
		a := coa.byCode[c]
		if a == nil || strField(a, "type") != typ || (len(groups) > 0 && !inStrs(groups, strField(a, "group"))) {
			continue
		}
		v := fmtMoney2(accs[c])
		if math.Abs(v) < 0.005 {
			continue
		}
		rows = append(rows, map[string]any{"code": c, "name": strField(a, "name"), "amount": v})
		total += v
	}
	return rows, fmtMoney2(total)
}

// incomeStatement menyusun laba rugi periode [from,to] (jurnal penutup tahun diabaikan).
func (h *Handler) incomeStatement(ctx context.Context, from, to, cc string) (map[string]any, error) {
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.postedRows(ctx)
	if err != nil {
		return nil, err
	}
	acc := map[string]float64{}
	for _, g := range rows {
		if g.Date < from || g.Date > to || g.Type == "closing" || (cc != "" && g.CostCenterID != cc) {
			continue
		}
		t := strField(coa.byCode[g.Code], "type")
		if t == "revenue" || t == "expense" {
			acc[g.Code] += natural(t, g.Debit-g.Credit)
		}
	}
	opRev, tOpRev := sectionOf(acc, coa, "revenue", "operating_revenue")
	cogs, tCogs := sectionOf(acc, coa, "expense", "cogs")
	opEx, tOpEx := sectionOf(acc, coa, "expense", "operating_expense")
	othInc, tOthInc := sectionOf(acc, coa, "revenue", "other_income")
	othExp, tOthExp := sectionOf(acc, coa, "expense", "other_expense")
	gross := fmtMoney2(tOpRev - tCogs)
	opInc := fmtMoney2(gross - tOpEx)
	net := fmtMoney2(opInc + tOthInc - tOthExp)
	return map[string]any{
		"from": from, "to": to,
		"sections": []map[string]any{
			{"key": "revenue", "title": "Pendapatan Usaha", "rows": opRev, "total": tOpRev},
			{"key": "cogs", "title": "Harga Pokok Penjualan", "rows": cogs, "total": tCogs},
			{"key": "opex", "title": "Beban Operasional", "rows": opEx, "total": tOpEx},
			{"key": "other_income", "title": "Pendapatan Lain-lain", "rows": othInc, "total": tOthInc},
			{"key": "other_expense", "title": "Beban Lain-lain", "rows": othExp, "total": tOthExp},
		},
		"grossProfit": gross, "operatingIncome": opInc, "netIncome": net,
	}, nil
}

// IncomeStatement: GET /api/finance/reports/income-statement?from=&to=&costCenterId=&compare=1
func (h *Handler) IncomeStatement(w http.ResponseWriter, r *http.Request) {
	today := ymd(todayWIB())
	from, to, msg := dateRange(r.URL.Query(), today[:4]+"-01-01", today)
	if msg != "" {
		return400(w, msg)
		return
	}
	cc := strings.TrimSpace(r.URL.Query().Get("costCenterId"))
	cur, err := h.incomeStatement(r.Context(), from, to, cc)
	if err != nil {
		serverError(w, err)
		return
	}
	if r.URL.Query().Get("compare") == "1" {
		n, _ := dayDiff(from, to)
		pTo := addDays(from, -1)
		pFrom := addDays(pTo, -n)
		prev, err := h.incomeStatement(r.Context(), pFrom, pTo, cc)
		if err != nil {
			serverError(w, err)
			return
		}
		cur["previous"] = prev
	}
	writeJSON(w, http.StatusOK, cur)
}

// BalanceSheetData menyusun neraca per tanggal (laba rugi yang belum ditutup ditampilkan sebagai komponen ekuitas).
func (h *Handler) balanceSheet(ctx context.Context, asOf string) (map[string]any, error) {
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.postedRows(ctx)
	if err != nil {
		return nil, err
	}
	bal := map[string]float64{}
	var prior, current float64
	yearStart := asOf[:4] + "-01-01"
	for _, g := range rows {
		if g.Date > asOf {
			continue
		}
		t := strField(coa.byCode[g.Code], "type")
		switch t {
		case "revenue", "expense":
			v := g.Credit - g.Debit // laba positif
			if g.Date < yearStart {
				prior += v
			} else {
				current += v
			}
		default:
			bal[g.Code] += natural(t, g.Debit-g.Credit)
		}
	}
	cash, tCash := sectionOf(bal, coa, "asset", "cash_bank")
	recv, tRecv := sectionOf(bal, coa, "asset", "receivable")
	inv, tInv := sectionOf(bal, coa, "asset", "inventory")
	oca, tOCA := sectionOf(bal, coa, "asset", "other_current_asset")
	fa, tFA := sectionOf(bal, coa, "asset", "fixed_asset")
	oa, tOA := sectionOf(bal, coa, "asset", "other_asset")
	pay, tPay := sectionOf(bal, coa, "liability", "payable")
	tax, tTax := sectionOf(bal, coa, "liability", "tax_payable")
	ocl, tOCL := sectionOf(bal, coa, "liability", "other_current_liability")
	lt, tLT := sectionOf(bal, coa, "liability", "long_term_liability")
	eq, tEq := sectionOf(bal, coa, "equity")
	assets := fmtMoney2(tCash + tRecv + tInv + tOCA + tFA + tOA)
	liab := fmtMoney2(tPay + tTax + tOCL + tLT)
	equity := fmtMoney2(tEq + prior + current)
	return map[string]any{
		"asOf": asOf,
		"assets": []map[string]any{
			{"title": "Kas & Bank", "rows": cash, "total": tCash}, {"title": "Piutang", "rows": recv, "total": tRecv}, {"title": "Persediaan", "rows": inv, "total": tInv},
			{"title": "Aset Lancar Lainnya", "rows": oca, "total": tOCA}, {"title": "Aset Tetap (neto)", "rows": fa, "total": tFA}, {"title": "Aset Lainnya", "rows": oa, "total": tOA},
		},
		"liabilities": []map[string]any{
			{"title": "Utang Usaha", "rows": pay, "total": tPay}, {"title": "Utang Pajak", "rows": tax, "total": tTax}, {"title": "Kewajiban Lancar Lainnya", "rows": ocl, "total": tOCL}, {"title": "Kewajiban Jangka Panjang", "rows": lt, "total": tLT},
		},
		"equityRows": eq, "equityAccounts": tEq, "priorEarnings": fmtMoney2(prior), "currentEarnings": fmtMoney2(current),
		"totalAssets": assets, "totalLiabilities": liab, "totalEquity": equity, "totalLiabEquity": fmtMoney2(liab + equity), "balanced": math.Abs(assets-liab-equity) < 0.01,
	}, nil
}

// BalanceSheet: GET /api/finance/reports/balance-sheet?asOf=
func (h *Handler) BalanceSheet(w http.ResponseWriter, r *http.Request) {
	asOf, msg := asOfParam(r.URL.Query())
	if msg != "" {
		return400(w, msg)
		return
	}
	out, err := h.balanceSheet(r.Context(), asOf)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
