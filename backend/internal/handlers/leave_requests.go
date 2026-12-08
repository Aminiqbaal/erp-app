package handlers

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

// Leave Management berbasis kebijakan:
//   - Jenis cuti & kuota diatur HR (leave_types). Kuota 0 = tanpa batas saldo.
//   - Akumulasi: "upfront" (kuota penuh di awal tahun) atau "monthly" (kuota/12 per bulan berjalan);
//     masa kerja minimum, carry-over, maks hari per pengajuan, dan batas % tim yang cuti bersamaan.
//   - Hari yang dihitung = hari kerja menurut kalender kerja (hari libur & akhir pekan tidak dihitung).
//   - Persetujuan: atasan langsung (dari data karyawan), Manager, atau Super Admin.
//   - Saldo = kuota - (pengajuan pending + disetujui) pada tahun yang sama, sehingga selalu sinkron;
//     cuti disetujui otomatis muncul di kalender ketidakhadiran, rekap kehadiran, dan payroll (cuti tanpa gaji).

const (
	colLeaveRequests = "leave_requests"
	colLeaveTypes    = "leave_types"
)

type leaveType struct {
	Key                 string
	Name                string
	Quota               int
	Paid                bool
	Accrual             string
	CarryOverMax        int
	MinServiceMonths    int
	MaxPerRequest       int
	MaxConcurrentPct    int
	AllowBackdate       bool
	Active              bool
}

var defaultLeaveTypes = []leaveType{
	{Key: "annual", Name: "Cuti Tahunan", Quota: 12, Paid: true, Accrual: "upfront", Active: true},
	{Key: "sick", Name: "Cuti Sakit", Quota: 0, Paid: true, Accrual: "upfront", AllowBackdate: true, Active: true},
	{Key: "special", Name: "Izin Khusus", Quota: 0, Paid: true, Accrual: "upfront", MaxPerRequest: 3, Active: true},
	{Key: "unpaid", Name: "Cuti Tanpa Gaji", Quota: 0, Paid: false, Accrual: "upfront", Active: true},
}

var leaveKeyRe = regexp.MustCompile(`^[a-z0-9_-]{2,30}$`)

func leaveTypeFromDoc(key string, d map[string]any) leaveType {
	t := leaveType{
		Key: key, Name: strField(d, "name"), Quota: int(toInt(d["quota"])), Paid: d["paid"] != false,
		Accrual: strField(d, "accrual"), CarryOverMax: int(toInt(d["carryOverMax"])),
		MinServiceMonths: int(toInt(d["minServiceMonths"])), MaxPerRequest: int(toInt(d["maxPerRequest"])),
		MaxConcurrentPct: int(toInt(d["maxConcurrentPercent"])), AllowBackdate: d["allowBackdate"] == true, Active: d["active"] != false,
	}
	if t.Accrual != "monthly" {
		t.Accrual = "upfront"
	}
	return t
}

func (t leaveType) toMap() map[string]any {
	return map[string]any{
		"name": t.Name, "quota": int64(t.Quota), "paid": t.Paid, "accrual": t.Accrual, "carryOverMax": int64(t.CarryOverMax),
		"minServiceMonths": int64(t.MinServiceMonths), "maxPerRequest": int64(t.MaxPerRequest),
		"maxConcurrentPercent": int64(t.MaxConcurrentPct), "allowBackdate": t.AllowBackdate, "active": t.Active,
	}
}

// loadLeaveTypeList: jenis cuti dari koleksi; bila kosong dipakai bawaan.
func (h *Handler) loadLeaveTypeList(ctx context.Context) ([]leaveType, bool, error) {
	it := h.FS.Collection(colLeaveTypes).Documents(ctx)
	defer it.Stop()
	var out []leaveType
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, false, err
		}
		out = append(out, leaveTypeFromDoc(s.Ref.ID, s.Data()))
	}
	if len(out) == 0 {
		return append([]leaveType(nil), defaultLeaveTypes...), true, nil
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, false, nil
}

func (h *Handler) loadLeaveTypes(ctx context.Context) (map[string]leaveType, error) {
	list, _, err := h.loadLeaveTypeList(ctx)
	if err != nil {
		return nil, err
	}
	m := make(map[string]leaveType, len(list))
	for _, t := range list {
		m[t.Key] = t
	}
	return m, nil
}

// ListLeaveTypes: GET /api/leave-types
func (h *Handler) ListLeaveTypes(w http.ResponseWriter, r *http.Request) {
	list, isDefault, err := h.loadLeaveTypeList(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, t := range list {
		m := t.toMap()
		m["key"] = t.Key
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"types": out, "isDefault": isDefault})
}

// PutLeaveType: PUT /api/leave-types/{key} (HR) — buat/ubah jenis cuti. Pada penyimpanan pertama,
// jenis bawaan disalin dulu ke koleksi agar tidak hilang.
func (h *Handler) PutLeaveType(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var in struct {
		Name                 string `json:"name"`
		Quota                int    `json:"quota"`
		Paid                 bool   `json:"paid"`
		Accrual              string `json:"accrual"`
		CarryOverMax         int    `json:"carryOverMax"`
		MinServiceMonths     int    `json:"minServiceMonths"`
		MaxPerRequest        int    `json:"maxPerRequest"`
		MaxConcurrentPercent int    `json:"maxConcurrentPercent"`
		AllowBackdate        bool   `json:"allowBackdate"`
		Active               bool   `json:"active"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case !leaveKeyRe.MatchString(key):
		writeError(w, http.StatusBadRequest, "kode jenis cuti: huruf kecil/angka/-/_ (2-30 karakter)")
		return
	case in.Name == "" || len(in.Name) > 60:
		writeError(w, http.StatusBadRequest, "nama jenis cuti wajib diisi (maks 60 karakter)")
		return
	case in.Accrual != "upfront" && in.Accrual != "monthly":
		writeError(w, http.StatusBadRequest, "akumulasi harus upfront atau monthly")
		return
	case in.Quota < 0 || in.Quota > 366 || in.CarryOverMax < 0 || in.CarryOverMax > 366 || in.MinServiceMonths < 0 || in.MinServiceMonths > 60 ||
		in.MaxPerRequest < 0 || in.MaxPerRequest > 366 || in.MaxConcurrentPercent < 0 || in.MaxConcurrentPercent > 100:
		writeError(w, http.StatusBadRequest, "nilai di luar batas (kuota/carry-over/maks hari 0-366, masa kerja 0-60 bulan, persen 0-100)")
		return
	}
	list, isDefault, err := h.loadLeaveTypeList(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if isDefault {
		for _, t := range list {
			if _, err := h.FS.Collection(colLeaveTypes).Doc(t.Key).Set(r.Context(), t.toMap()); err != nil {
				serverError(w, err)
				return
			}
		}
	}
	t := leaveType{Key: key, Name: in.Name, Quota: in.Quota, Paid: in.Paid, Accrual: in.Accrual, CarryOverMax: in.CarryOverMax,
		MinServiceMonths: in.MinServiceMonths, MaxPerRequest: in.MaxPerRequest, MaxConcurrentPct: in.MaxConcurrentPercent,
		AllowBackdate: in.AllowBackdate, Active: in.Active}
	ref := h.FS.Collection(colLeaveTypes).Doc(key)
	if _, err := ref.Set(r.Context(), t.toMap()); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteLeaveType: DELETE /api/leave-types/{key} (HR) — ditolak bila sudah dipakai pengajuan.
func (h *Handler) DeleteLeaveType(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	it := h.FS.Collection(colLeaveRequests).Where("leaveType", "==", key).Limit(1).Documents(r.Context())
	_, err := it.Next()
	it.Stop()
	if err == nil {
		writeError(w, http.StatusConflict, "jenis cuti sudah dipakai pengajuan; nonaktifkan saja")
		return
	} else if err != iterator.Done {
		serverError(w, err)
		return
	}
	if _, err := h.FS.Collection(colLeaveTypes).Doc(key).Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* ------------------------------- saldo cuti ------------------------------- */

func reqType(d map[string]any) string {
	if k := strField(d, "leaveType"); k != "" {
		return k
	}
	return "annual" // data lama sebelum ada jenis cuti
}

// loadLeaveRequestsByYear: semua pengajuan pada tahun-tahun tsb.
func (h *Handler) loadLeaveRequestsByYear(ctx context.Context, years ...int) (map[int][]map[string]any, error) {
	out := map[int][]map[string]any{}
	for _, y := range years {
		it := h.FS.Collection(colLeaveRequests).Where("year", "==", y).Documents(ctx)
		for {
			s, err := it.Next()
			if err == iterator.Done {
				break
			}
			if err != nil {
				it.Stop()
				return nil, err
			}
			out[y] = append(out[y], snapToMap(s))
		}
		it.Stop()
	}
	return out, nil
}

func sumDays(reqs []map[string]any, uid, key string, statuses ...string) int {
	n := 0
	for _, d := range reqs {
		if strField(d, "userId") != uid || reqType(d) != key {
			continue
		}
		for _, st := range statuses {
			if strField(d, "status") == st {
				n += int(toInt(d["days"]))
			}
		}
	}
	return n
}

// entitlement: hak cuti pada tanggal ref (termasuk carry-over). eligible=false bila belum memenuhi masa kerja.
func entitlement(t leaveType, join time.Time, hasJoin bool, ref time.Time, carry int) (int, bool) {
	if t.Quota == 0 {
		return 0, true
	}
	elig := time.Date(ref.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	if hasJoin && t.MinServiceMonths > 0 {
		elig = join.AddDate(0, t.MinServiceMonths, 0)
	}
	if elig.After(ref) {
		return 0, false
	}
	base := t.Quota
	if t.Accrual == "monthly" {
		startMonth := 1
		if elig.Year() == ref.Year() {
			startMonth = int(elig.Month())
		}
		months := int(ref.Month()) - startMonth + 1
		if months < 0 {
			months = 0
		}
		if months > 12 {
			months = 12
		}
		base = t.Quota * months / 12
	}
	return base + carry, true
}

// carryOver: sisa jatah tahun lalu (maks CarryOverMax).
func carryOver(t leaveType, reqs map[int][]map[string]any, uid string, year int) int {
	if t.Quota == 0 || t.CarryOverMax == 0 {
		return 0
	}
	left := t.Quota - sumDays(reqs[year-1], uid, t.Key, statusPending, statusApproved)
	if left < 0 {
		left = 0
	}
	if left > t.CarryOverMax {
		left = t.CarryOverMax
	}
	return left
}

func balanceFor(t leaveType, uid string, join time.Time, hasJoin bool, year int, ref time.Time, reqs map[int][]map[string]any) map[string]any {
	approved := sumDays(reqs[year], uid, t.Key, statusApproved)
	pending := sumDays(reqs[year], uid, t.Key, statusPending)
	ent, eligible := entitlement(t, join, hasJoin, ref, carryOver(t, reqs, uid, year))
	b := map[string]any{
		"key": t.Key, "name": t.Name, "paid": t.Paid, "unlimited": t.Quota == 0, "quota": t.Quota, "accrual": t.Accrual,
		"entitled": ent, "approved": approved, "pending": pending, "eligible": eligible, "active": t.Active,
	}
	if t.Quota == 0 {
		b["remaining"] = nil
	} else {
		b["remaining"] = ent - approved - pending
	}
	return b
}

func refDate(year int) time.Time {
	today := todayWIB()
	if year == today.Year() {
		return today
	}
	if year < today.Year() {
		return time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)
	}
	return time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
}

// GetLeaveBalance: GET /api/leave-balance?year=YYYY — saldo semua jenis cuti milik pemanggil.
func (h *Handler) GetLeaveBalance(w http.ResponseWriter, r *http.Request) {
	year := time.Now().In(wib).Year()
	if y := r.URL.Query().Get("year"); y != "" {
		n, err := strconv.Atoi(y)
		if err != nil || n < 2000 || n > 2100 {
			writeError(w, http.StatusBadRequest, "tahun tidak valid")
			return
		}
		year = n
	}
	u := middleware.FromContext(r.Context())
	types, _, err := h.loadLeaveTypeList(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	reqs, err := h.loadLeaveRequestsByYear(r.Context(), year, year-1)
	if err != nil {
		serverError(w, err)
		return
	}
	emp, err := h.employeeByUser(r.Context(), u.UID)
	if err != nil {
		serverError(w, err)
		return
	}
	var join time.Time
	hasJoin := false
	if emp != nil {
		join, hasJoin = parseDay(emp.str("joinDate"))
	}
	out := []map[string]any{}
	for _, t := range types {
		if t.Active {
			out = append(out, balanceFor(t, u.UID, join, hasJoin, year, refDate(year), reqs))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"year": year, "balances": out})
}

// ListLeaveBalances: GET /api/leave-balances?year= (HR / manager) — saldo semua karyawan aktif yang punya akun.
func (h *Handler) ListLeaveBalances(w http.ResponseWriter, r *http.Request) {
	year := time.Now().In(wib).Year()
	if y := r.URL.Query().Get("year"); y != "" {
		n, err := strconv.Atoi(y)
		if err != nil || n < 2000 || n > 2100 {
			writeError(w, http.StatusBadRequest, "tahun tidak valid")
			return
		}
		year = n
	}
	types, _, err := h.loadLeaveTypeList(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	reqs, err := h.loadLeaveRequestsByYear(r.Context(), year, year-1)
	if err != nil {
		serverError(w, err)
		return
	}
	emps, err := h.loadEmployees(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	rows := []map[string]any{}
	for _, e := range emps {
		if !e.active() || e.str("userId") == "" {
			continue
		}
		join, hasJoin := parseDay(e.str("joinDate"))
		bs := []map[string]any{}
		for _, t := range types {
			if t.Active {
				bs = append(bs, balanceFor(t, e.str("userId"), join, hasJoin, year, refDate(year), reqs))
			}
		}
		rows = append(rows, map[string]any{"employeeId": e.ID, "employeeNo": e.str("employeeNo"), "name": e.str("fullName"),
			"departmentId": e.str("departmentId"), "balances": bs})
	}
	writeJSON(w, http.StatusOK, map[string]any{"year": year, "rows": rows})
}

/* ------------------------------ pengajuan cuti ------------------------------ */

type leaveInput struct {
	LeaveType string `json:"leaveType"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
	Reason    string `json:"reason"`
}

// ListLeaveRequests: GET /api/leave-requests — manager/admin: semua; lainnya: milik sendiri + bawahan langsung.
func (h *Handler) ListLeaveRequests(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	col := h.FS.Collection(colLeaveRequests)
	seen := map[string]bool{}
	out := []map[string]any{}
	collect := func(it *firestore.DocumentIterator) error {
		defer it.Stop()
		for {
			s, err := it.Next()
			if err == iterator.Done {
				return nil
			}
			if err != nil {
				return err
			}
			if !seen[s.Ref.ID] {
				seen[s.Ref.ID] = true
				m := snapToMap(s)
				m["leaveType"] = reqType(m)
				out = append(out, m)
			}
		}
	}
	var err error
	if canViewAllRequests(u) {
		err = collect(col.Documents(r.Context()))
	} else {
		for _, f := range []string{"userId", "supervisorUserId"} {
			if err = collect(col.Where(f, "==", u.UID).Documents(r.Context())); err != nil {
				break
			}
		}
	}
	if err != nil {
		serverError(w, err)
		return
	}
	sort.SliceStable(out, func(i, j int) bool {
		ti, _ := out[i]["createdAt"].(time.Time)
		tj, _ := out[j]["createdAt"].(time.Time)
		return ti.After(tj)
	})
	writeJSON(w, http.StatusOK, out)
}

// CreateLeaveRequest: POST /api/leave-requests. Pemeriksaan: jenis aktif, tanggal, hari kerja (kalender),
// maks hari/pengajuan, bentrok dengan cuti sendiri, saldo/kuota, dan batas cuti bersamaan di departemen.
func (h *Handler) CreateLeaveRequest(w http.ResponseWriter, r *http.Request) {
	var in leaveInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.LeaveType = strings.TrimSpace(in.LeaveType)
	if in.LeaveType == "" {
		in.LeaveType = "annual"
	}
	in.StartDate, in.EndDate, in.Reason = strings.TrimSpace(in.StartDate), strings.TrimSpace(in.EndDate), strings.TrimSpace(in.Reason)
	types, err := h.loadLeaveTypes(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	t, ok := types[in.LeaveType]
	if !ok || !t.Active {
		writeError(w, http.StatusBadRequest, "jenis cuti tidak tersedia")
		return
	}
	start, ok1 := parseDay(in.StartDate)
	end, ok2 := parseDay(in.EndDate)
	switch {
	case !ok1 || !ok2:
		writeError(w, http.StatusBadRequest, "tanggal tidak valid (format YYYY-MM-DD)")
		return
	case end.Before(start):
		writeError(w, http.StatusBadRequest, "tanggal selesai tidak boleh sebelum tanggal mulai")
		return
	case start.Before(todayWIB()) && !t.AllowBackdate:
		writeError(w, http.StatusBadRequest, "tanggal mulai tidak boleh di masa lalu untuk jenis cuti ini")
		return
	case start.Year() != end.Year():
		writeError(w, http.StatusBadRequest, "cuti lintas tahun harus diajukan terpisah per tahun")
		return
	case end.Sub(start) > 366*24*time.Hour:
		writeError(w, http.StatusBadRequest, "rentang tanggal terlalu panjang")
		return
	case in.Reason == "" || len(in.Reason) > 500:
		writeError(w, http.StatusBadRequest, "alasan wajib diisi (maks 500 karakter)")
		return
	}
	cal, err := h.loadCalendar(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	days := cal.workDaysBetween(start, end)
	if days == 0 {
		writeError(w, http.StatusBadRequest, "rentang tanggal tidak mengandung hari kerja (akhir pekan/hari libur)")
		return
	}
	if t.MaxPerRequest > 0 && days > t.MaxPerRequest {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("%s maksimal %d hari kerja per pengajuan", t.Name, t.MaxPerRequest))
		return
	}

	year := start.Year()
	u := middleware.FromContext(r.Context())
	name, email := h.userIdentity(r.Context(), u)
	emp, err := h.employeeByUser(r.Context(), u.UID)
	if err != nil {
		serverError(w, err)
		return
	}
	var join time.Time
	hasJoin := false
	dept, empID, empNo, supUID := "", "", "", ""
	if emp != nil {
		join, hasJoin = parseDay(emp.str("joinDate"))
		dept, empID, empNo = emp.str("departmentId"), emp.ID, emp.str("employeeNo")
		supUID = h.supervisorUserID(r.Context(), emp)
	}
	reqs, err := h.loadLeaveRequestsByYear(r.Context(), year, year-1)
	if err != nil {
		serverError(w, err)
		return
	}
	// batas cuti bersamaan per departemen (pemeriksaan di luar transaksi)
	if t.MaxConcurrentPct > 0 && dept != "" {
		if msg, err := h.concurrentLeaveCheck(r.Context(), t, dept, u.UID, start, end, cal, reqs[year]); err != nil {
			serverError(w, err)
			return
		} else if msg != "" {
			writeError(w, http.StatusConflict, msg)
			return
		}
	}
	carry := carryOver(t, reqs, u.UID, year)
	ent, eligible := entitlement(t, join, hasJoin, start, carry)
	if t.Quota > 0 && !eligible {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("Anda belum memenuhi masa kerja minimum %d bulan untuk %s", t.MinServiceMonths, t.Name))
		return
	}

	now := time.Now()
	ref := h.FS.Collection(colLeaveRequests).NewDoc()
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		it := tx.Documents(h.FS.Collection(colLeaveRequests).Where("userId", "==", u.UID).Where("year", "==", year))
		defer it.Stop()
		used := 0
		for {
			snap, err := it.Next()
			if err == iterator.Done {
				break
			}
			if err != nil {
				return err
			}
			d := snap.Data()
			if st := strField(d, "status"); st != statusPending && st != statusApproved {
				continue
			}
			if in.StartDate <= strField(d, "endDate") && in.EndDate >= strField(d, "startDate") {
				return uerr(http.StatusConflict, fmt.Sprintf("tanggal bentrok dengan pengajuan cuti lain (%s s.d. %s)",
					strField(d, "startDate"), strField(d, "endDate")))
			}
			if reqType(d) == t.Key {
				used += int(toInt(d["days"]))
			}
		}
		if t.Quota > 0 && used+days > ent {
			return uerr(http.StatusBadRequest, fmt.Sprintf(
				"sisa jatah %s tahun %d tinggal %d hari, sedangkan pengajuan ini %d hari kerja", t.Name, year, ent-used, days))
		}
		return tx.Create(ref, map[string]any{
			"userId": u.UID, "userName": name, "userEmail": email,
			"employeeId": empID, "employeeNo": empNo, "departmentId": dept, "supervisorUserId": supUID,
			"leaveType": t.Key, "leaveTypeName": t.Name, "paid": t.Paid,
			"startDate": in.StartDate, "endDate": in.EndDate, "days": int64(days), "year": int64(year),
			"reason": in.Reason, "status": statusPending, "createdAt": now, "updatedAt": now,
		})
	})
	if writeTxError(w, err, "data tidak ditemukan") {
		return
	}
	h.writeRequest(w, r, ref, http.StatusCreated)
}

// concurrentLeaveCheck: pada tiap hari kerja dalam rentang, jumlah karyawan satu departemen yang cuti
// (pending/disetujui) + pemohon tidak boleh melebihi t.MaxConcurrentPct % dari karyawan aktif departemen.
func (h *Handler) concurrentLeaveCheck(ctx context.Context, t leaveType, dept, uid string, start, end time.Time, cal *calendar, yearReqs []map[string]any) (string, error) {
	emps, err := h.loadEmployees(ctx)
	if err != nil {
		return "", err
	}
	deptUsers := map[string]bool{}
	headcount := 0
	for _, e := range emps {
		if e.active() && e.str("departmentId") == dept {
			headcount++
			if e.str("userId") != "" {
				deptUsers[e.str("userId")] = true
			}
		}
	}
	if headcount == 0 {
		return "", nil
	}
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if !cal.isWorkDay(d) {
			continue
		}
		date := ymd(d)
		others := map[string]bool{}
		for _, q := range yearReqs {
			st := strField(q, "status")
			if (st == statusPending || st == statusApproved) && deptUsers[strField(q, "userId")] && strField(q, "userId") != uid &&
				strField(q, "startDate") <= date && date <= strField(q, "endDate") {
				others[strField(q, "userId")] = true
			}
		}
		if (len(others)+1)*100 > t.MaxConcurrentPct*headcount {
			return fmt.Sprintf("batas cuti bersamaan departemen (%d%%) terlampaui pada %s", t.MaxConcurrentPct, date), nil
		}
	}
	return "", nil
}

const leaveNotFound = "pengajuan cuti tidak ditemukan"

func (h *Handler) CancelLeaveRequest(w http.ResponseWriter, r *http.Request) {
	h.cancelRequest(w, r, colLeaveRequests, leaveNotFound)
}

// canDecideLeave: atasan langsung pemohon, Manager, atau Super Admin (bukan pemohon sendiri; dicek di decideRequest).
func canDecideLeave(d map[string]any, u *middleware.User) bool {
	return u.IsManager() || u.IsSuperAdmin() || (strField(d, "supervisorUserId") != "" && strField(d, "supervisorUserId") == u.UID)
}

func (h *Handler) ApproveLeaveRequest(w http.ResponseWriter, r *http.Request) {
	h.decideRequest(w, r, colLeaveRequests, leaveNotFound, true, canDecideLeave)
}
func (h *Handler) RejectLeaveRequest(w http.ResponseWriter, r *http.Request) {
	h.decideRequest(w, r, colLeaveRequests, leaveNotFound, false, canDecideLeave)
}

// LeaveCalendar: GET /api/leave-calendar?month=YYYY-MM — kalender ketidakhadiran.
// Manager/HR melihat semua; lainnya melihat departemennya sendiri.
func (h *Handler) LeaveCalendar(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	month := r.URL.Query().Get("month")
	ms, me, ok := monthBounds(month)
	if !ok {
		writeError(w, http.StatusBadRequest, "month harus berformat YYYY-MM")
		return
	}
	cal, err := h.loadCalendar(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	scopeDept := ""
	if !(isHR(u) || u.IsManager()) {
		me2, err := h.employeeByUser(r.Context(), u.UID)
		if err != nil {
			serverError(w, err)
			return
		}
		if me2 != nil {
			scopeDept = me2.str("departmentId")
		}
	}
	reqs, err := h.loadLeaveRequestsByYear(r.Context(), ms.Year(), me.Year())
	if err != nil {
		serverError(w, err)
		return
	}
	items := []map[string]any{}
	seen := map[string]bool{}
	for _, y := range []int{ms.Year(), me.Year()} {
		for _, q := range reqs[y] {
			st := strField(q, "status")
			id := strField(q, "id")
			if seen[id] || (st != statusPending && st != statusApproved) || strField(q, "endDate") < ymd(ms) || strField(q, "startDate") > ymd(me) {
				continue
			}
			if scopeDept != "" || !(isHR(u) || u.IsManager()) {
				if strField(q, "userId") != u.UID && (scopeDept == "" || strField(q, "departmentId") != scopeDept) {
					continue
				}
			}
			seen[id] = true
			items = append(items, map[string]any{
				"id": id, "userName": strField(q, "userName"), "employeeNo": strField(q, "employeeNo"), "departmentId": strField(q, "departmentId"),
				"leaveType": reqType(q), "leaveTypeName": strField(q, "leaveTypeName"), "paid": q["paid"] != false,
				"startDate": strField(q, "startDate"), "endDate": strField(q, "endDate"), "days": toInt(q["days"]), "status": st,
			})
		}
	}
	hol := []map[string]any{}
	for d, n := range cal.holidays {
		if d >= ymd(ms) && d <= ymd(me) {
			hol = append(hol, map[string]any{"date": d, "name": n})
		}
	}
	sort.Slice(hol, func(i, j int) bool { return strField(hol[i], "date") < strField(hol[j], "date") })
	wd := make([]int, 0, len(cal.settings.WorkDays))
	wd = append(wd, cal.settings.WorkDays...)
	writeJSON(w, http.StatusOK, map[string]any{"month": month, "items": items, "holidays": hol, "workDays": wd})
}
