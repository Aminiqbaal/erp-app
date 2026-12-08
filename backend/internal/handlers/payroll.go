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
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

// Payroll & Benefits. Alur periode (1 dokumen per bulan, id = "YYYY-MM"):
//   draft -> submitted (diajukan, HR) -> approved (Manager/Super Admin) -> paid (pembayaran) -> closed (jurnal & tutup)
// Data diambil dari Employee Database (struktur gaji), Attendance (hadir, alpha, lembur, terlambat) dan
// Leave (cuti tanpa gaji). Potongan kas bon (cicilan) diterapkan saat status paid.

const (
	colPayrolls         = "payrolls"
	colSalaries         = "employee_salaries" // legacy (versi lama), hanya dipakai saat impor
	colPayrollSettings  = "payroll_settings"
	maxMoney            = 1e12
	payrollStatusDraft  = "draft"
	payrollStatusSubmit = "submitted"
	payrollStatusAppr   = "approved"
	payrollStatusPaid   = "paid"
	payrollStatusClosed = "closed"
)

var periodRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

func validMoney(v float64) bool { return !badNumber(v) && v >= 0 && v <= maxMoney }

/* ------------------------------ aturan payroll ------------------------------ */

type payrollRule struct {
	Name          string  `json:"name"`
	Rate          float64 `json:"rate"` // persen
	Cap           float64 `json:"cap"`  // batas dasar perhitungan (0 = tanpa batas)
	Base          string  `json:"base"` // base (gaji pokok prorata) | gross
	TaxDeductible bool    `json:"taxDeductible"` // iuran pensiun/JHT yang mengurangi dasar pajak
}

type payrollSettings struct {
	HourlyDivisor        float64       `json:"hourlyDivisor"`
	OTFirstMult          float64       `json:"overtimeFirstHourMultiplier"`
	OTNextMult           float64       `json:"overtimeNextMultiplier"`
	OTRestMult           float64       `json:"overtimeRestDayMultiplier"`
	LatePenaltyPerMinute float64       `json:"latePenaltyPerMinute"`
	AbsentDeduction      bool          `json:"absentDeduction"`
	TaxEnabled           bool          `json:"taxEnabled"`
	CompanyName          string        `json:"companyName"`
	CompanyAddress       string        `json:"companyAddress"`
	Rules                []payrollRule `json:"rules"`
}

func defaultPayrollSettings() payrollSettings {
	return payrollSettings{
		HourlyDivisor: 173, OTFirstMult: 1.5, OTNextMult: 2, OTRestMult: 2,
		LatePenaltyPerMinute: 0, AbsentDeduction: true, TaxEnabled: true,
		Rules: []payrollRule{
			{Name: "BPJS Kesehatan (karyawan)", Rate: 1, Cap: 12000000, Base: "base"},
			{Name: "BPJS JHT (karyawan)", Rate: 2, Base: "base", TaxDeductible: true},
			{Name: "BPJS JP (karyawan)", Rate: 1, Base: "base", TaxDeductible: true},
		},
	}
}

func (s payrollSettings) toMap() map[string]any {
	rules := make([]map[string]any, 0, len(s.Rules))
	for _, r := range s.Rules {
		rules = append(rules, map[string]any{"name": r.Name, "rate": r.Rate, "cap": r.Cap, "base": r.Base, "taxDeductible": r.TaxDeductible})
	}
	return map[string]any{
		"hourlyDivisor": s.HourlyDivisor, "overtimeFirstHourMultiplier": s.OTFirstMult, "overtimeNextMultiplier": s.OTNextMult,
		"overtimeRestDayMultiplier": s.OTRestMult, "latePenaltyPerMinute": s.LatePenaltyPerMinute,
		"absentDeduction": s.AbsentDeduction, "taxEnabled": s.TaxEnabled, "rules": rules,
		"companyName": s.CompanyName, "companyAddress": s.CompanyAddress,
	}
}

func (h *Handler) loadPayrollSettings(ctx context.Context) (payrollSettings, error) {
	snap, err := h.FS.Collection(colPayrollSettings).Doc("default").Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return defaultPayrollSettings(), nil
		}
		return payrollSettings{}, err
	}
	d := snap.Data()
	s := payrollSettings{
		HourlyDivisor: toFloat(d["hourlyDivisor"]), OTFirstMult: toFloat(d["overtimeFirstHourMultiplier"]),
		OTNextMult: toFloat(d["overtimeNextMultiplier"]), OTRestMult: toFloat(d["overtimeRestDayMultiplier"]),
		LatePenaltyPerMinute: toFloat(d["latePenaltyPerMinute"]), AbsentDeduction: d["absentDeduction"] != false,
		TaxEnabled: d["taxEnabled"] != false, CompanyName: strField(d, "companyName"), CompanyAddress: strField(d, "companyAddress"),
	}
	raw, _ := d["rules"].([]any)
	for _, v := range raw {
		if m, ok := v.(map[string]any); ok {
			s.Rules = append(s.Rules, payrollRule{Name: strField(m, "name"), Rate: toFloat(m["rate"]), Cap: toFloat(m["cap"]),
				Base: strField(m, "base"), TaxDeductible: m["taxDeductible"] == true})
		}
	}
	if s.HourlyDivisor <= 0 {
		s.HourlyDivisor = 173
	}
	return s, nil
}

// GetPayrollSettings: GET /api/payroll/settings
func (h *Handler) GetPayrollSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadPayrollSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.toMap())
}

// PutPayrollSettings: PUT /api/payroll/settings (admin)
func (h *Handler) PutPayrollSettings(w http.ResponseWriter, r *http.Request) {
	var in payrollSettings
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mults := []float64{in.OTFirstMult, in.OTNextMult, in.OTRestMult}
	for _, m := range mults {
		if badNumber(m) || m < 1 || m > 5 {
			writeError(w, http.StatusBadRequest, "pengali lembur harus antara 1 dan 5")
			return
		}
	}
	if badNumber(in.HourlyDivisor) || in.HourlyDivisor < 1 || in.HourlyDivisor > 400 || !validMoney(in.LatePenaltyPerMinute) {
		writeError(w, http.StatusBadRequest, "pembagi upah per jam 1-400 dan denda terlambat harus >= 0")
		return
	}
	in.CompanyName, in.CompanyAddress = strings.TrimSpace(in.CompanyName), strings.TrimSpace(in.CompanyAddress)
	if len(in.CompanyName) > 150 || len(in.CompanyAddress) > 300 {
		writeError(w, http.StatusBadRequest, "nama perusahaan maks 150 dan alamat maks 300 karakter")
		return
	}
	if len(in.Rules) > 20 {
		writeError(w, http.StatusBadRequest, "maksimal 20 aturan potongan")
		return
	}
	for i := range in.Rules {
		ru := &in.Rules[i]
		ru.Name = strings.TrimSpace(ru.Name)
		if ru.Name == "" || len(ru.Name) > 60 || badNumber(ru.Rate) || ru.Rate < 0 || ru.Rate > 100 || !validMoney(ru.Cap) {
			writeError(w, http.StatusBadRequest, "aturan potongan: nama wajib, tarif 0-100%, batas >= 0")
			return
		}
		if ru.Base != "gross" {
			ru.Base = "base"
		}
	}
	data := in.toMap()
	data["updatedAt"] = time.Now()
	if _, err := h.FS.Collection(colPayrollSettings).Doc("default").Set(r.Context(), data); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, in.toMap())
}

/* ------------------------------ pajak (PPh 21) ------------------------------ */

// PTKP tahunan (PMK 101/2016). Perhitungan pajak di sini ESTIMASI SEDERHANA: penghasilan bulanan
// dianualisasi (x12), dikurangi biaya jabatan 5% (maks Rp 6 juta/tahun), iuran pensiun/JHT, dan PTKP, lalu tarif
// progresif Pasal 17 dibagi 12 (tanpa true-up akhir tahun, tanpa tarif NPWP tambahan).
var ptkpAnnual = map[string]float64{
	"TK/0": 54000000, "TK/1": 58500000, "TK/2": 63000000, "TK/3": 67500000,
	"K/0": 58500000, "K/1": 63000000, "K/2": 67500000, "K/3": 72000000,
}

func progressiveTax(pkp float64) float64 {
	brackets := []struct{ limit, rate float64 }{{60e6, 0.05}, {250e6, 0.15}, {500e6, 0.25}, {5e9, 0.30}, {math.MaxFloat64, 0.35}}
	tax, prev := 0.0, 0.0
	for _, b := range brackets {
		if pkp > b.limit {
			tax += (b.limit - prev) * b.rate
			prev = b.limit
			continue
		}
		tax += (pkp - prev) * b.rate
		break
	}
	return tax
}

func pph21Monthly(gross float64, ptkp string, deductibleMonthly float64) float64 {
	annual := gross * 12
	jabatan := math.Min(annual*0.05, 6000000)
	pkp := annual - jabatan - deductibleMonthly*12 - ptkpAnnual[ptkp]
	if pkp <= 0 {
		return 0
	}
	pkp = math.Floor(pkp/1000) * 1000
	return round2(progressiveTax(pkp) / 12)
}

/* ----------------------------- struktur gaji karyawan ----------------------------- */

func sumLines(v any) float64 {
	raw, _ := v.([]any)
	t := 0.0
	for _, x := range raw {
		if m, ok := x.(map[string]any); ok {
			t += toFloat(m["amount"])
		}
	}
	return t
}

// ListPayrollEmployees: GET /api/payroll/employees — karyawan aktif beserta struktur gaji & rekening.
func (h *Handler) ListPayrollEmployees(w http.ResponseWriter, r *http.Request) {
	emps, err := h.loadEmployees(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	out := []map[string]any{}
	for _, e := range emps {
		if !e.active() {
			continue
		}
		m := empMap(e, true)
		sal, _ := e.D["salary"].(map[string]any)
		m["configured"] = sal != nil && toFloat(sal["baseSalary"]) > 0
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, out)
}

// PutEmployeeSalary: PUT /api/payroll/salary/{employeeId} (admin) — ubah struktur gaji; dicatat di histori.
func (h *Handler) PutEmployeeSalary(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BaseSalary       float64      `json:"baseSalary"`
		Allowances       []amountLine `json:"allowances"`
		FixedDeductions  []amountLine `json:"fixedDeductions"`
		OvertimeEligible bool         `json:"overtimeEligible"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !validMoney(in.BaseSalary) {
		writeError(w, http.StatusBadRequest, "gaji pokok harus angka >= 0")
		return
	}
	al, msg := cleanLines(in.Allowances, "tunjangan")
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	fd, msg := cleanLines(in.FixedDeductions, "potongan tetap")
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	id := r.PathValue("employeeId")
	e, err := h.employeeByID(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	if e == nil || (e.str("recordStatus") != "active" && e.str("recordStatus") != "draft") {
		writeError(w, http.StatusBadRequest, "karyawan tidak ditemukan atau tidak aktif")
		return
	}
	sal := map[string]any{"baseSalary": round2(in.BaseSalary), "allowances": al, "fixedDeductions": fd, "overtimeEligible": in.OvertimeEligible}
	ref := h.FS.Collection(colEmployees).Doc(id)
	if _, err := ref.Update(r.Context(), []firestore.Update{{Path: "salary", Value: sal}, {Path: "updatedAt", Value: time.Now()}}); err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	var old float64
	if o, ok := e.D["salary"].(map[string]any); ok {
		old = toFloat(o["baseSalary"])
	}
	h.addHistory(r.Context(), id, ymd(todayWIB()), "salary_update", "Struktur gaji diperbarui",
		map[string]any{"from": old, "to": round2(in.BaseSalary)}, u)
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ------------------------------- perhitungan -------------------------------- */

// advanceRec = kas bon aktif (approved & masih ada sisa) milik seorang user.
type advanceRec struct {
	ID          string
	UserID      string
	Installment float64
	Remaining   float64
	CreatedAt   time.Time
}

func (h *Handler) loadActiveAdvances(ctx context.Context) (map[string][]advanceRec, error) {
	it := h.FS.Collection(colCashAdvances).Where("status", "==", statusApproved).Documents(ctx)
	defer it.Stop()
	out := map[string][]advanceRec{}
	for {
		snap, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		d := snap.Data()
		rem := toFloat(d["remaining"])
		if rem <= 0 {
			continue
		}
		created, _ := d["createdAt"].(time.Time)
		uid := strField(d, "userId")
		out[uid] = append(out[uid], advanceRec{ID: snap.Ref.ID, UserID: uid, Installment: toFloat(d["installmentAmount"]), Remaining: rem, CreatedAt: created})
	}
	for uid := range out {
		recs := out[uid]
		sort.Slice(recs, func(i, j int) bool { return recs[i].CreatedAt.Before(recs[j].CreatedAt) })
	}
	return out, nil
}

type payrollAdj struct {
	Bonus          float64
	OtherDeduction float64
	Note           string
}

func lineList(v any) []map[string]any {
	raw, _ := v.([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, x := range raw {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// buildPayroll menghitung semua item untuk satu periode dari data terkini.
// adj = penyesuaian manual per karyawan (bonus, potongan lain, catatan).
func (h *Handler) buildPayroll(ctx context.Context, period string, adj map[string]payrollAdj) ([]map[string]any, map[string]any, error) {
	ms, me, ok := monthBounds(period)
	if !ok {
		return nil, nil, uerr(http.StatusBadRequest, "periode harus berformat YYYY-MM")
	}
	cal, err := h.loadCalendar(ctx)
	if err != nil {
		return nil, nil, err
	}
	st, err := h.loadPayrollSettings(ctx)
	if err != nil {
		return nil, nil, err
	}
	all, err := h.loadEmployees(ctx)
	if err != nil {
		return nil, nil, err
	}
	var emps []empRec
	for _, e := range all {
		if employedIn(&e, ms, me) {
			emps = append(emps, e)
		}
	}
	if len(emps) == 0 {
		return nil, nil, uerr(http.StatusBadRequest, "belum ada karyawan aktif pada periode ini; buat/aktifkan data karyawan dulu")
	}
	sum, err := h.attendanceSummary(ctx, period, emps, cal)
	if err != nil {
		return nil, nil, err
	}
	adv, err := h.loadActiveAdvances(ctx)
	if err != nil {
		return nil, nil, err
	}
	validated, err := h.attendanceValidated(ctx, period)
	if err != nil {
		return nil, nil, err
	}
	prevNet, err := h.previousNets(ctx, period)
	if err != nil {
		return nil, nil, err
	}
	W := cal.workDaysBetween(ms, me)
	if W <= 0 {
		W = 1
	}

	items := make([]map[string]any, 0, len(emps))
	for i := range emps {
		e := &emps[i]
		sal, _ := e.D["salary"].(map[string]any)
		baseFull := toFloat(sal["baseSalary"])
		jd, _ := parseDay(e.str("joinDate"))
		from, to := maxTime(ms, jd), me
		if ed, ok := parseDay(e.str("endDate")); ok && e.str("recordStatus") == "inactive" {
			to = minTime(to, ed)
		}
		empDays := cal.workDaysBetween(from, to)
		fraction := math.Min(1, float64(empDays)/float64(W))
		base := round2(baseFull * fraction)
		allow := round2(sumLines(sal["allowances"]) * fraction)
		fixed := round2(sumLines(sal["fixedDeductions"]))
		at := sum[e.ID]
		a := adj[e.ID]

		otPay := 0.0
		otMin := at.OTWeekdayMin + at.OTRestMin
		if sal["overtimeEligible"] == true && baseFull > 0 {
			hourly := baseFull / st.HourlyDivisor
			otPay = round2(hourly * (float64(at.OTWeekdayT1)/60*st.OTFirstMult + float64(at.OTWeekdayT2)/60*st.OTNextMult + float64(at.OTRestMin)/60*st.OTRestMult))
		}
		daily := baseFull / float64(W)
		absentDed, unpaidDed := 0.0, round2(daily*float64(at.UnpaidLeaveDays))
		if st.AbsentDeduction {
			absentDed = round2(daily * float64(at.AbsentDays))
		}
		lateDed := round2(st.LatePenaltyPerMinute * float64(at.LateMinutes))
		gross := round2(base + allow + otPay + a.Bonus - absentDed - unpaidDed - lateDed)

		rules := []map[string]any{}
		rulesTotal, taxDeductible := 0.0, 0.0
		for _, ru := range st.Rules {
			dasar := base
			if ru.Base == "gross" {
				dasar = gross
			}
			if ru.Cap > 0 && dasar > ru.Cap {
				dasar = ru.Cap
			}
			amt := round2(math.Max(0, dasar) * ru.Rate / 100)
			rules = append(rules, map[string]any{"name": ru.Name, "amount": amt})
			rulesTotal += amt
			if ru.TaxDeductible {
				taxDeductible += amt
			}
		}
		tax := 0.0
		if st.TaxEnabled && gross > 0 {
			ptkp := e.str("maritalStatus")
			if ptkp == "" {
				ptkp = "TK/0"
			}
			tax = pph21Monthly(gross, ptkp, taxDeductible)
		}
		available := math.Max(0, gross-rulesTotal-tax-fixed-a.OtherDeduction)
		kas := []map[string]any{}
		kasTotal := 0.0
		for _, ad := range adv[e.str("userId")] {
			if e.str("userId") == "" {
				break
			}
			amt := round2(math.Min(math.Min(ad.Installment, ad.Remaining), available-kasTotal))
			if amt <= 0 {
				continue
			}
			kas = append(kas, map[string]any{"id": ad.ID, "amount": amt})
			kasTotal += amt
		}
		totalDed := round2(rulesTotal + tax + fixed + a.OtherDeduction + kasTotal)
		net := round2(gross - totalDed)

		anomalies := []map[string]any{}
		add := func(level, msg string) { anomalies = append(anomalies, map[string]any{"level": level, "message": msg}) }
		if net < 0 {
			add("error", "gaji bersih negatif")
		}
		if baseFull == 0 {
			add("warn", "gaji pokok belum diatur")
		}
		if bank, _ := e.D["bank"].(map[string]any); strField(bank, "account") == "" {
			add("warn", "rekening bank belum diisi")
		}
		if at.AbsentDays >= 3 {
			add("warn", fmt.Sprintf("%d hari alpha", at.AbsentDays))
		}
		if otMin > 40*60 {
			add("warn", fmt.Sprintf("lembur %d jam melebihi 40 jam", otMin/60))
		}
		if at.ScheduledDays == 0 && fraction > 0 {
			add("warn", "tidak ada hari kerja terjadwal pada periode ini")
		}
		if p, ok := prevNet[e.ID]; ok && p > 0 && math.Abs(net-p)/p > 0.3 {
			add("warn", fmt.Sprintf("gaji bersih berubah %.0f%% dari periode sebelumnya", (net-p)/p*100))
		}
		bank, _ := e.D["bank"].(map[string]any)
		items = append(items, map[string]any{
			"employeeId": e.ID, "employeeNo": e.str("employeeNo"), "userId": e.str("userId"), "name": e.str("fullName"),
			"departmentId": e.str("departmentId"), "position": e.str("position"), "ptkp": e.str("maritalStatus"),
			"bankName": strField(bank, "name"), "bankAccount": strField(bank, "account"), "bankHolder": strField(bank, "holder"),
			"workDays": W, "employedDays": empDays, "fraction": round2(fraction),
			"baseSalary": base, "baseSalaryFull": baseFull, "allowanceTotal": allow,
			"scheduledDays": at.ScheduledDays, "presentDays": at.PresentDays, "paidLeaveDays": at.PaidLeaveDays,
			"overtimeMinutes": otMin, "overtimePay": otPay, "bonus": a.Bonus,
			"absentDays": at.AbsentDays, "absentDeduction": absentDed, "unpaidLeaveDays": at.UnpaidLeaveDays, "unpaidLeaveDeduction": unpaidDed,
			"lateMinutes": at.LateMinutes, "lateDeduction": lateDed, "gross": gross,
			"rules": rules, "bpjsTotal": round2(rulesTotal), "tax": tax, "fixedDeduction": fixed, "otherDeduction": a.OtherDeduction,
			"cashAdvanceDeduction": round2(kasTotal), "cashAdvances": kas, "totalDeductions": totalDed, "net": net,
			"note": a.Note, "anomalies": anomalies, "missingSalary": baseFull == 0,
		})
	}
	meta := map[string]any{"workDays": W, "attendanceValidated": validated, "settings": st.toMap()}
	return items, meta, nil
}

// previousNets: gaji bersih per karyawan pada payroll terakhir (paid/closed) sebelum periode ini.
func (h *Handler) previousNets(ctx context.Context, period string) (map[string]float64, error) {
	it := h.FS.Collection(colPayrolls).Where("status", "in", []string{payrollStatusPaid, payrollStatusClosed}).Documents(ctx)
	defer it.Stop()
	best := ""
	var bestItems []any
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		p := strField(s.Data(), "period")
		if p < period && p > best {
			best = p
			bestItems, _ = s.Data()["items"].([]any)
		}
	}
	out := map[string]float64{}
	for _, v := range bestItems {
		if m, ok := v.(map[string]any); ok {
			out[strField(m, "employeeId")] = toFloat(m["net"])
		}
	}
	return out, nil
}

func payrollTotals(items []map[string]any) map[string]any {
	var gross, bpjs, tax, other, kas, net float64
	errs, warns := 0, 0
	for _, it := range items {
		gross += toFloat(it["gross"])
		bpjs += toFloat(it["bpjsTotal"])
		tax += toFloat(it["tax"])
		other += toFloat(it["fixedDeduction"]) + toFloat(it["otherDeduction"])
		kas += toFloat(it["cashAdvanceDeduction"])
		net += toFloat(it["net"])
		for _, a := range it["anomalies"].([]map[string]any) {
			if a["level"] == "error" {
				errs++
			} else {
				warns++
			}
		}
	}
	return map[string]any{"gross": round2(gross), "bpjs": round2(bpjs), "tax": round2(tax), "otherDeductions": round2(other),
		"cashAdvance": round2(kas), "net": round2(net), "employeeCount": len(items), "errors": errs, "warnings": warns}
}

/* ----------------------------------- alur ----------------------------------- */

// itemsOf membaca item payroll tersimpan; adjOf mengambil penyesuaian manualnya.
func adjOf(doc map[string]any) map[string]payrollAdj {
	out := map[string]payrollAdj{}
	raw, _ := doc["items"].([]any)
	for _, v := range raw {
		if m, ok := v.(map[string]any); ok {
			out[strField(m, "employeeId")] = payrollAdj{Bonus: toFloat(m["bonus"]), OtherDeduction: toFloat(m["otherDeduction"]), Note: strField(m, "note")}
		}
	}
	return out
}

// ListPayrolls: GET /api/payrolls — ringkasan.
func (h *Handler) ListPayrolls(w http.ResponseWriter, r *http.Request) {
	it := h.FS.Collection(colPayrolls).OrderBy("period", firestore.Desc).Documents(r.Context())
	defer it.Stop()
	out := []map[string]any{}
	for {
		snap, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			serverError(w, err)
			return
		}
		m := snapToMap(snap)
		delete(m, "items")
		delete(m, "journal")
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, out)
}

// GetPayroll: GET /api/payrolls/{id}
func (h *Handler) GetPayroll(w http.ResponseWriter, r *http.Request) {
	snap, err := h.FS.Collection(colPayrolls).Doc(r.PathValue("id")).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "penggajian tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapToMap(snap))
}

func (h *Handler) savePayroll(ctx context.Context, ref *firestore.DocumentRef, period string, adj map[string]payrollAdj, extra map[string]any, create bool) error {
	items, meta, err := h.buildPayroll(ctx, period, adj)
	if err != nil {
		return err
	}
	data := map[string]any{"items": items, "totals": payrollTotals(items), "workDays": meta["workDays"],
		"attendanceValidated": meta["attendanceValidated"], "settings": meta["settings"], "updatedAt": time.Now()}
	for k, v := range extra {
		data[k] = v
	}
	if create {
		_, err = ref.Create(ctx, data)
		return err
	}
	ups := make([]firestore.Update, 0, len(data))
	for k, v := range data {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	_, err = ref.Update(ctx, ups)
	return err
}

// CreatePayroll: POST /api/payrolls {period:"YYYY-MM"} (admin) — draft untuk semua karyawan pada periode.
func (h *Handler) CreatePayroll(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Period string `json:"period"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	period := strings.TrimSpace(req.Period)
	if !periodRe.MatchString(period) {
		writeError(w, http.StatusBadRequest, "periode harus berformat YYYY-MM")
		return
	}
	if period > todayWIB().Format("2006-01") {
		writeError(w, http.StatusBadRequest, "periode di masa depan belum dapat diproses")
		return
	}
	u := middleware.FromContext(r.Context())
	ref := h.FS.Collection(colPayrolls).Doc(period)
	err := h.savePayroll(r.Context(), ref, period, nil, map[string]any{
		"period": period, "status": payrollStatusDraft, "createdAt": time.Now(), "createdBy": u.UID, "createdByEmail": u.Email,
	}, true)
	if writeTxError(w, err, "data tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// loadPayrollDoc membaca payroll dan memastikan statusnya sesuai.
func (h *Handler) loadPayrollDoc(w http.ResponseWriter, r *http.Request, want ...string) (*firestore.DocumentRef, map[string]any, bool) {
	ref := h.FS.Collection(colPayrolls).Doc(r.PathValue("id"))
	snap, err := ref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "penggajian tidak ditemukan")
		} else {
			serverError(w, err)
		}
		return nil, nil, false
	}
	d := snap.Data()
	for _, st := range want {
		if strField(d, "status") == st {
			return ref, d, true
		}
	}
	writeError(w, http.StatusConflict, "status penggajian saat ini ("+strField(d, "status")+") tidak mengizinkan aksi ini")
	return nil, nil, false
}

// UpdatePayroll: PUT /api/payrolls/{id} (admin, draft) — simpan bonus/potongan lain/catatan, hitung ulang semua data.
func (h *Handler) UpdatePayroll(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Items []struct {
			EmployeeID     string  `json:"employeeId"`
			Bonus          float64 `json:"bonus"`
			OtherDeduction float64 `json:"otherDeduction"`
			Note           string  `json:"note"`
		} `json:"items"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, doc, ok := h.loadPayrollDoc(w, r, payrollStatusDraft)
	if !ok {
		return
	}
	adj := adjOf(doc)
	for _, in := range req.Items {
		if !validMoney(in.Bonus) || !validMoney(in.OtherDeduction) {
			writeError(w, http.StatusBadRequest, "bonus dan potongan lain harus angka >= 0")
			return
		}
		if len(in.Note) > 200 {
			writeError(w, http.StatusBadRequest, "catatan per karyawan maksimal 200 karakter")
			return
		}
		adj[in.EmployeeID] = payrollAdj{Bonus: round2(in.Bonus), OtherDeduction: round2(in.OtherDeduction), Note: strings.TrimSpace(in.Note)}
	}
	if err := h.savePayroll(r.Context(), ref, strField(doc, "period"), adj, nil, false); writeTxError(w, err, "penggajian tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitPayroll: POST /api/payrolls/{id}/submit {confirmWarnings} (admin) — draft -> submitted.
// Ditolak bila ada anomali berlevel error; peringatan harus dikonfirmasi.
func (h *Handler) SubmitPayroll(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ConfirmWarnings bool `json:"confirmWarnings"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, doc, ok := h.loadPayrollDoc(w, r, payrollStatusDraft)
	if !ok {
		return
	}
	// hitung ulang agar yang diajukan adalah data terbaru
	if err := h.savePayroll(r.Context(), ref, strField(doc, "period"), adjOf(doc), nil, false); writeTxError(w, err, "penggajian tidak ditemukan") {
		return
	}
	snap, err := ref.Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	t, _ := snap.Data()["totals"].(map[string]any)
	if toInt(t["errors"]) > 0 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("masih ada %d anomali error (mis. gaji bersih negatif); perbaiki sebelum diajukan", toInt(t["errors"])))
		return
	}
	if toInt(t["warnings"]) > 0 && !req.ConfirmWarnings {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("ada %d peringatan anomali; periksa lalu konfirmasi untuk melanjutkan", toInt(t["warnings"])))
		return
	}
	u := middleware.FromContext(r.Context())
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "status", Value: payrollStatusSubmit}, {Path: "submittedBy", Value: u.UID}, {Path: "submittedByEmail", Value: u.Email},
		{Path: "submittedAt", Value: time.Now()}, {Path: "rejectionNote", Value: firestore.Delete},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ApprovePayroll: POST /api/payrolls/{id}/approve (manager / super_admin) — submitted -> approved.
func (h *Handler) ApprovePayroll(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	ref, doc, ok := h.loadPayrollDoc(w, r, payrollStatusSubmit)
	if !ok {
		return
	}
	if strField(doc, "submittedBy") == u.UID && !u.IsSuperAdmin() {
		writeError(w, http.StatusForbidden, "tidak dapat menyetujui payroll yang Anda ajukan sendiri")
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "status", Value: payrollStatusAppr}, {Path: "approvedBy", Value: u.UID}, {Path: "approvedByEmail", Value: u.Email},
		{Path: "approvedAt", Value: time.Now()},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// RejectPayroll: POST /api/payrolls/{id}/reject {note} — kembali ke draft.
func (h *Handler) RejectPayroll(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	note := strings.TrimSpace(req.Note)
	if note == "" || len(note) > 500 {
		writeError(w, http.StatusBadRequest, "alasan penolakan wajib diisi (maks 500 karakter)")
		return
	}
	ref, _, ok := h.loadPayrollDoc(w, r, payrollStatusSubmit)
	if !ok {
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "status", Value: payrollStatusDraft}, {Path: "rejectionNote", Value: note}, {Path: "updatedAt", Value: time.Now()},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// PayPayroll: POST /api/payrolls/{id}/pay {paymentDate, reference} (admin) — approved -> paid.
// Atomik: cicilan kas bon dipotong dari saldo (lunas bila habis) bersama perubahan status.
func (h *Handler) PayPayroll(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PaymentDate string `json:"paymentDate"`
		Reference   string `json:"reference"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Reference = strings.TrimSpace(req.Reference)
	if _, ok := parseDay(req.PaymentDate); !ok || len(req.Reference) > 100 {
		writeError(w, http.StatusBadRequest, "tanggal pembayaran tidak valid (YYYY-MM-DD); referensi maks 100 karakter")
		return
	}
	u := middleware.FromContext(r.Context())
	ref := h.FS.Collection(colPayrolls).Doc(r.PathValue("id"))
	now := time.Now()
	err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if strField(d, "status") != payrollStatusAppr {
			return uerr(http.StatusConflict, "hanya payroll yang sudah disetujui yang dapat dibayar")
		}
		period := strField(d, "period")
		type adv struct {
			ref       *firestore.DocumentRef
			paid, rem float64
			amount    float64
		}
		var advs []adv
		for _, it := range lineList(d["items"]) {
			if toFloat(it["net"]) < 0 {
				return uerr(http.StatusBadRequest, "gaji bersih "+strField(it, "name")+" negatif")
			}
			for _, c := range lineList(it["cashAdvances"]) {
				aref := h.FS.Collection(colCashAdvances).Doc(strField(c, "id"))
				asnap, err := tx.Get(aref)
				if err != nil {
					return err
				}
				ad := asnap.Data()
				rem := toFloat(ad["remaining"])
				if strField(ad, "status") != statusApproved || rem+0.005 < toFloat(c["amount"]) {
					return uerr(http.StatusConflict, "saldo kas bon "+strField(it, "name")+" berubah; kembalikan ke draft & hitung ulang")
				}
				advs = append(advs, adv{ref: aref, paid: toFloat(ad["paid"]), rem: rem, amount: toFloat(c["amount"])})
			}
		}
		for _, a := range advs {
			newRem := round2(a.rem - a.amount)
			ups := []firestore.Update{
				{Path: "paid", Value: round2(a.paid + a.amount)}, {Path: "remaining", Value: newRem}, {Path: "updatedAt", Value: now},
				{Path: "repayments", Value: firestore.ArrayUnion(map[string]any{"payroll": period, "amount": a.amount, "date": req.PaymentDate})},
			}
			if newRem <= 0.004 {
				ups = append(ups, firestore.Update{Path: "status", Value: "lunas"})
			}
			if err := tx.Update(a.ref, ups); err != nil {
				return err
			}
		}
		return tx.Update(ref, []firestore.Update{
			{Path: "status", Value: payrollStatusPaid}, {Path: "paymentDate", Value: req.PaymentDate}, {Path: "paymentReference", Value: req.Reference},
			{Path: "paidBy", Value: u.UID}, {Path: "paidByEmail", Value: u.Email}, {Path: "paidAt", Value: now},
		})
	})
	if writeTxError(w, err, "penggajian tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// journalFor menyusun jurnal payroll (debit = kredit).
func journalFor(items []map[string]any, period string) []map[string]any {
	var gross, net, bpjs, tax, other, kas float64
	for _, it := range items {
		gross += toFloat(it["gross"])
		net += toFloat(it["net"])
		bpjs += toFloat(it["bpjsTotal"])
		tax += toFloat(it["tax"])
		other += toFloat(it["fixedDeduction"]) + toFloat(it["otherDeduction"])
		kas += toFloat(it["cashAdvanceDeduction"])
	}
	lines := []map[string]any{{"account": "5-1100", "name": "Beban Gaji & Tunjangan", "debit": round2(gross), "credit": 0.0}}
	add := func(acc, name string, v float64) {
		if v > 0.004 || acc == "2-1100" {
			lines = append(lines, map[string]any{"account": acc, "name": name, "debit": 0.0, "credit": round2(v)})
		}
	}
	add("2-1100", "Hutang Gaji", net)
	add("2-1200", "Hutang BPJS (potongan karyawan)", bpjs)
	add("2-1300", "Hutang PPh 21", tax)
	add("2-1400", "Hutang Potongan Lainnya", other)
	add("1-1500", "Piutang Karyawan (Kas Bon)", kas)
	for _, l := range lines {
		l["memo"] = "Payroll " + period
	}
	return lines
}

// ClosePayroll: POST /api/payrolls/{id}/close (admin) — paid -> closed; jurnal dibuat dan dikunci.
func (h *Handler) ClosePayroll(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	ref, doc, ok := h.loadPayrollDoc(w, r, payrollStatusPaid)
	if !ok {
		return
	}
	lines := journalFor(lineList(doc["items"]), strField(doc, "period"))
	var d, c float64
	for _, l := range lines {
		d += toFloat(l["debit"])
		c += toFloat(l["credit"])
	}
	if math.Abs(d-c) > 0.05 {
		serverError(w, fmt.Errorf("jurnal payroll %s tidak seimbang: debit %.2f kredit %.2f", strField(doc, "period"), d, c))
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "status", Value: payrollStatusClosed}, {Path: "journal", Value: lines}, {Path: "journalDate", Value: ymd(todayWIB())},
		{Path: "closedBy", Value: u.UID}, {Path: "closedByEmail", Value: u.Email}, {Path: "closedAt", Value: time.Now()},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeletePayroll: DELETE /api/payrolls/{id} (admin, hanya draft).
func (h *Handler) DeletePayroll(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadPayrollDoc(w, r, payrollStatusDraft)
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MyPayslips: GET /api/my/payslips — slip gaji milik pemanggil dari payroll yang sudah dibayar/ditutup.
func (h *Handler) MyPayslips(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	e, err := h.employeeByUser(r.Context(), u.UID)
	if err != nil {
		serverError(w, err)
		return
	}
	out := []map[string]any{}
	if e == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	it := h.FS.Collection(colPayrolls).Where("status", "in", []string{payrollStatusPaid, payrollStatusClosed}).Documents(r.Context())
	defer it.Stop()
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			serverError(w, err)
			return
		}
		d := s.Data()
		for _, item := range lineList(d["items"]) {
			if strField(item, "employeeId") == e.ID {
				out = append(out, map[string]any{
					"payrollId": s.Ref.ID, "period": strField(d, "period"), "status": strField(d, "status"),
					"paymentDate": strField(d, "paymentDate"), "item": item,
					"employee": map[string]any{"employeeNo": e.str("employeeNo"), "name": e.str("fullName"), "position": e.str("position")},
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "period") > strField(out[j], "period") })
	writeJSON(w, http.StatusOK, out)
}
