package handlers

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

// Attendance & Shift: shift, kalender kerja/hari libur, jadwal, clock-in/out (waktu SERVER, identitas dari
// token), perhitungan terlambat/pulang cepat/kurang jam/lembur, koreksi (disetujui atasan), validasi periode.
// Catatan: 1 record per karyawan per tanggal mulai shift: attendance/{employeeId}_{YYYY-MM-DD}.

const (
	colShifts      = "shifts"
	colHolidays    = "holidays"
	colAttendance  = "attendance"
	colSchedules   = "shift_schedules"
	colAttCorrect  = "attendance_corrections"
	colAttPeriods  = "attendance_periods"
	colAttSettings = "attendance_settings"
)

/* ------------------------------- shift ------------------------------- */

type shiftDef struct {
	ID        string
	Name      string
	StartMin  int
	EndMin    int // bisa > 1440 bila shift melewati tengah malam
	Break     int
	Tolerance int
}

func (s *shiftDef) scheduledMinutes() int {
	n := s.EndMin - s.StartMin - s.Break
	if n < 0 {
		return 0
	}
	return n
}

func parseHM(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	hh, e1 := strconv.Atoi(s[:2])
	mm, e2 := strconv.Atoi(s[3:])
	if e1 != nil || e2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return hh*60 + mm, true
}

func fmtHM(min int) string {
	min = ((min % 1440) + 1440) % 1440
	return fmt.Sprintf("%02d:%02d", min/60, min%60)
}

func shiftFromDoc(id string, d map[string]any) *shiftDef {
	st, _ := parseHM(strField(d, "startTime"))
	en, _ := parseHM(strField(d, "endTime"))
	if en <= st {
		en += 1440
	}
	return &shiftDef{ID: id, Name: strField(d, "name"), StartMin: st, EndMin: en,
		Break: int(toInt(d["breakMinutes"])), Tolerance: int(toInt(d["lateToleranceMinutes"]))}
}

func (h *Handler) loadShifts(ctx context.Context) (map[string]*shiftDef, error) {
	it := h.FS.Collection(colShifts).Documents(ctx)
	defer it.Stop()
	out := map[string]*shiftDef{}
	for {
		s, err := it.Next()
		if err == iterator.Done {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out[s.Ref.ID] = shiftFromDoc(s.Ref.ID, s.Data())
	}
}

type shiftInput struct {
	Name                 string `json:"name"`
	StartTime            string `json:"startTime"`
	EndTime              string `json:"endTime"`
	BreakMinutes         int    `json:"breakMinutes"`
	LateToleranceMinutes int    `json:"lateToleranceMinutes"`
}

func (in *shiftInput) validate() string {
	in.Name = strings.TrimSpace(in.Name)
	_, ok1 := parseHM(in.StartTime)
	_, ok2 := parseHM(in.EndTime)
	switch {
	case in.Name == "" || len(in.Name) > 60:
		return "nama shift wajib diisi (maks 60 karakter)"
	case !ok1 || !ok2:
		return "jam mulai/selesai harus berformat HH:MM"
	case in.StartTime == in.EndTime:
		return "jam mulai dan selesai tidak boleh sama"
	case in.BreakMinutes < 0 || in.BreakMinutes > 240 || in.LateToleranceMinutes < 0 || in.LateToleranceMinutes > 120:
		return "istirahat 0-240 menit, toleransi terlambat 0-120 menit"
	}
	return ""
}

func (h *Handler) ListShifts(w http.ResponseWriter, r *http.Request) {
	out, err := h.listDocs(r.Context(), colShifts)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "startTime") < strField(out[j], "startTime") })
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) CreateShift(w http.ResponseWriter, r *http.Request) {
	var in shiftInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, _, err := h.FS.Collection(colShifts).Add(r.Context(), map[string]any{
		"name": in.Name, "startTime": in.StartTime, "endTime": in.EndTime,
		"breakMinutes": int64(in.BreakMinutes), "lateToleranceMinutes": int64(in.LateToleranceMinutes), "createdAt": time.Now(),
	})
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

func (h *Handler) UpdateShift(w http.ResponseWriter, r *http.Request) {
	var in shiftInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref := h.FS.Collection(colShifts).Doc(r.PathValue("id"))
	if _, err := ref.Get(r.Context()); err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "shift tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "name", Value: in.Name}, {Path: "startTime", Value: in.StartTime}, {Path: "endTime", Value: in.EndTime},
		{Path: "breakMinutes", Value: int64(in.BreakMinutes)}, {Path: "lateToleranceMinutes", Value: int64(in.LateToleranceMinutes)},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteShift: ditolak (409) bila masih jadi shift default karyawan atau dipakai jadwal.
func (h *Handler) DeleteShift(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, q := range []struct{ col, field string }{{colEmployees, "shiftId"}, {colSchedules, "shiftId"}} {
		it := h.FS.Collection(q.col).Where(q.field, "==", id).Limit(1).Documents(r.Context())
		_, err := it.Next()
		it.Stop()
		if err == nil {
			writeError(w, http.StatusConflict, "shift masih dipakai (shift default karyawan atau jadwal)")
			return
		} else if err != iterator.Done {
			serverError(w, err)
			return
		}
	}
	if _, err := h.FS.Collection(colShifts).Doc(id).Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* -------------------- pengaturan, hari libur, kalender -------------------- */

func (h *Handler) GetAttendanceSettings(w http.ResponseWriter, r *http.Request) {
	cal, err := h.loadCalendar(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workDays": cal.settings.WorkDays, "overtimeMinMinutes": cal.settings.OvertimeMinMinutes,
		"clockInEarlyMinutes": cal.settings.ClockInEarlyMinutes,
	})
}

func (h *Handler) PutAttendanceSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WorkDays            []int `json:"workDays"`
		OvertimeMinMinutes  int   `json:"overtimeMinMinutes"`
		ClockInEarlyMinutes int   `json:"clockInEarlyMinutes"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	seen := map[int]bool{}
	days := []int{}
	for _, d := range in.WorkDays {
		if d < 0 || d > 6 {
			writeError(w, http.StatusBadRequest, "hari kerja harus 0 (Minggu) sampai 6 (Sabtu)")
			return
		}
		if !seen[d] {
			seen[d] = true
			days = append(days, d)
		}
	}
	if len(days) == 0 {
		writeError(w, http.StatusBadRequest, "pilih minimal satu hari kerja")
		return
	}
	if in.OvertimeMinMinutes < 1 || in.OvertimeMinMinutes > 240 || in.ClockInEarlyMinutes < 0 || in.ClockInEarlyMinutes > 720 {
		writeError(w, http.StatusBadRequest, "lembur minimum 1-240 menit; batas clock-in awal 0-720 menit")
		return
	}
	sort.Ints(days)
	if _, err := h.FS.Collection(colAttSettings).Doc("default").Set(r.Context(), map[string]any{
		"workDays": days, "overtimeMinMinutes": int64(in.OvertimeMinMinutes), "clockInEarlyMinutes": int64(in.ClockInEarlyMinutes),
		"updatedAt": time.Now(),
	}); err != nil {
		serverError(w, err)
		return
	}
	h.GetAttendanceSettings(w, r)
}

func (h *Handler) ListHolidays(w http.ResponseWriter, r *http.Request) {
	out, err := h.listDocs(r.Context(), colHolidays)
	if err != nil {
		serverError(w, err)
		return
	}
	if y := r.URL.Query().Get("year"); y != "" {
		f := out[:0]
		for _, d := range out {
			if strings.HasPrefix(strField(d, "date"), y) {
				f = append(f, d)
			}
		}
		out = f
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "date") < strField(out[j], "date") })
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) CreateHoliday(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date string `json:"date"`
		Name string `json:"name"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if _, ok := parseDay(in.Date); !ok || in.Name == "" || len(in.Name) > 100 {
		writeError(w, http.StatusBadRequest, "tanggal (YYYY-MM-DD) dan nama hari libur wajib diisi")
		return
	}
	// 1 dokumen per tanggal: id = tanggal
	ref := h.FS.Collection(colHolidays).Doc(in.Date)
	if _, err := ref.Set(r.Context(), map[string]any{"date": in.Date, "name": in.Name}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

func (h *Handler) DeleteHoliday(w http.ResponseWriter, r *http.Request) {
	if _, err := h.FS.Collection(colHolidays).Doc(r.PathValue("id")).Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* ------------------------------ jadwal shift ------------------------------ */

// dayPlan: rencana kerja satu karyawan pada satu tanggal.
type dayPlan struct {
	Type        string // work | rest | holiday
	Shift       *shiftDef
	HolidayName string
}

func (h *Handler) loadSchedules(ctx context.Context, month string) (map[string]map[string]any, error) {
	it := h.FS.Collection(colSchedules).Where("month", "==", month).Documents(ctx)
	defer it.Stop()
	out := map[string]map[string]any{}
	for {
		s, err := it.Next()
		if err == iterator.Done {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out[s.Ref.ID] = s.Data()
	}
}

// resolveDay: jadwal eksplisit > hari libur > hari non-kerja > shift default karyawan.
func resolveDay(d time.Time, emp *empRec, cal *calendar, shifts map[string]*shiftDef, sched map[string]map[string]any) dayPlan {
	date := ymd(d)
	if sc, ok := sched[emp.ID+"_"+date]; ok {
		if sc["off"] == true {
			return dayPlan{Type: "rest"}
		}
		if sh := shifts[strField(sc, "shiftId")]; sh != nil {
			return dayPlan{Type: "work", Shift: sh}
		}
	}
	if name := cal.holidays[date]; name != "" {
		return dayPlan{Type: "holiday", HolidayName: name}
	}
	if !cal.workDay[d.Weekday()] {
		return dayPlan{Type: "rest"}
	}
	return dayPlan{Type: "work", Shift: shifts[emp.str("shiftId")]}
}

// ListSchedules: GET /api/shift-schedules?month=YYYY-MM
func (h *Handler) ListSchedules(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	if _, _, ok := monthBounds(month); !ok {
		writeError(w, http.StatusBadRequest, "month harus berformat YYYY-MM")
		return
	}
	m, err := h.loadSchedules(r.Context(), month)
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(m))
	for id, d := range m {
		c := map[string]any{"id": id}
		for k, v := range d {
			c[k] = v
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "id") < strField(out[j], "id") })
	writeJSON(w, http.StatusOK, out)
}

// BulkSchedule: POST /api/shift-schedules/bulk {employeeIds, from, to, shiftId | off | clear, onlyWorkDays}
func (h *Handler) BulkSchedule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		EmployeeIDs  []string `json:"employeeIds"`
		From         string   `json:"from"`
		To           string   `json:"to"`
		ShiftID      string   `json:"shiftId"`
		Off          bool     `json:"off"`
		Clear        bool     `json:"clear"`
		OnlyWorkDays bool     `json:"onlyWorkDays"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	from, ok1 := parseDay(in.From)
	to, ok2 := parseDay(in.To)
	switch {
	case !ok1 || !ok2 || to.Before(from):
		writeError(w, http.StatusBadRequest, "rentang tanggal tidak valid")
		return
	case to.Sub(from) > 62*24*time.Hour:
		writeError(w, http.StatusBadRequest, "rentang maksimal 62 hari")
		return
	case len(in.EmployeeIDs) == 0 || len(in.EmployeeIDs) > 200:
		writeError(w, http.StatusBadRequest, "pilih 1-200 karyawan")
		return
	case !in.Off && !in.Clear && in.ShiftID == "":
		writeError(w, http.StatusBadRequest, "pilih shift, libur, atau hapus jadwal")
		return
	}
	if in.ShiftID != "" {
		if _, err := h.FS.Collection(colShifts).Doc(in.ShiftID).Get(r.Context()); err != nil {
			if isNotFound(err) {
				writeError(w, http.StatusBadRequest, "shift tidak ditemukan")
				return
			}
			serverError(w, err)
			return
		}
	}
	cal, err := h.loadCalendar(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	emps, err := h.loadEmployees(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	valid := map[string]bool{}
	for _, e := range emps {
		valid[e.ID] = e.active()
	}
	batch := h.FS.Batch()
	n, total := 0, 0
	flush := func() error {
		if n == 0 {
			return nil
		}
		_, err := batch.Commit(r.Context())
		batch = h.FS.Batch()
		n = 0
		return err
	}
	for _, id := range in.EmployeeIDs {
		if !valid[id] {
			writeError(w, http.StatusBadRequest, "karyawan tidak ditemukan atau tidak aktif: "+id)
			return
		}
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			if in.OnlyWorkDays && !cal.isWorkDay(d) {
				continue
			}
			ref := h.FS.Collection(colSchedules).Doc(id + "_" + ymd(d))
			if in.Clear {
				batch.Delete(ref)
			} else {
				batch.Set(ref, map[string]any{
					"employeeId": id, "date": ymd(d), "month": d.Format("2006-01"), "shiftId": in.ShiftID, "off": in.Off,
				})
			}
			n++
			total++
			if n >= 400 {
				if err := flush(); err != nil {
					serverError(w, err)
					return
				}
			}
		}
	}
	if err := flush(); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": total})
}

/* ----------------------------- hitung kehadiran ----------------------------- */

type attMetrics struct {
	Late, Early, Worked, Shortfall, Overtime int
	OTKind                                   string // weekday | rest
}

// computeMetrics menghitung keterlambatan, pulang cepat, jam kerja, kekurangan jam, dan lembur.
func computeMetrics(plan dayPlan, in, out int, hasOut bool, cal *calendar) attMetrics {
	var m attMetrics
	sh := plan.Shift
	minOT := cal.settings.OvertimeMinMinutes
	if plan.Type == "work" && sh != nil {
		if l := in - sh.StartMin; l > sh.Tolerance {
			m.Late = l
		}
		if hasOut {
			gross := out - in
			if gross < 0 {
				gross = 0
			}
			m.Worked = gross
			if gross > sh.Break {
				m.Worked = gross - sh.Break
			}
			if out < sh.EndMin {
				m.Early = sh.EndMin - out
			}
			if ot := out - sh.EndMin; ot >= minOT {
				m.Overtime, m.OTKind = ot, "weekday"
			}
			if s := sh.scheduledMinutes(); m.Worked < s {
				m.Shortfall = s - m.Worked
			}
		}
		return m
	}
	if hasOut {
		gross := out - in
		if gross < 0 {
			gross = 0
		}
		m.Worked = gross
		if plan.Type != "work" && gross >= minOT { // bekerja di hari libur/non-kerja = lembur
			m.Overtime, m.OTKind = gross, "rest"
		}
	}
	return m
}

func buildRecord(e *empRec, date string, plan dayPlan, in, out int, hasOut bool, source string, cal *calendar) map[string]any {
	m := computeMetrics(plan, in, out, hasOut, cal)
	rec := map[string]any{
		"employeeId": e.ID, "employeeNo": e.str("employeeNo"), "employeeName": e.str("fullName"),
		"departmentId": e.str("departmentId"), "userId": e.str("userId"),
		"date": date, "month": date[:7], "dayType": plan.Type,
		"shiftId": "", "shiftName": "", "startMin": int64(0), "endMin": int64(0), "breakMin": int64(0), "toleranceMin": int64(0),
		"clockIn": fmtHM(in), "clockInMin": int64(in), "clockOut": "", "clockOutMin": int64(0),
		"lateMinutes": int64(m.Late), "earlyLeaveMinutes": int64(m.Early), "workedMinutes": int64(m.Worked),
		"shortfallMinutes": int64(m.Shortfall), "overtimeMinutes": int64(m.Overtime), "overtimeKind": m.OTKind,
		"open": !hasOut, "status": "present", "source": source, "updatedAt": time.Now(),
	}
	if sh := plan.Shift; sh != nil {
		rec["shiftId"], rec["shiftName"] = sh.ID, sh.Name
		rec["startMin"], rec["endMin"], rec["breakMin"], rec["toleranceMin"] = int64(sh.StartMin), int64(sh.EndMin), int64(sh.Break), int64(sh.Tolerance)
	}
	if hasOut {
		rec["clockOut"], rec["clockOutMin"] = fmtHM(out), int64(out)
	}
	if m.Late > 0 {
		rec["status"] = "late"
	}
	return rec
}

func planFromRecord(d map[string]any) dayPlan {
	p := dayPlan{Type: strField(d, "dayType")}
	if id := strField(d, "shiftId"); id != "" {
		p.Shift = &shiftDef{ID: id, Name: strField(d, "shiftName"), StartMin: int(toInt(d["startMin"])), EndMin: int(toInt(d["endMin"])),
			Break: int(toInt(d["breakMin"])), Tolerance: int(toInt(d["toleranceMin"]))}
	}
	return p
}

// requireEmployee: karyawan aktif milik akun pemanggil, atau menulis error.
func (h *Handler) requireEmployee(w http.ResponseWriter, r *http.Request) (*empRec, bool) {
	u := middleware.FromContext(r.Context())
	e, err := h.employeeByUser(r.Context(), u.UID)
	if err != nil {
		serverError(w, err)
		return nil, false
	}
	if e == nil {
		writeError(w, http.StatusBadRequest, "akun Anda belum ditautkan ke data karyawan; hubungi HR")
		return nil, false
	}
	if !e.active() {
		writeError(w, http.StatusBadRequest, "data karyawan Anda belum aktif")
		return nil, false
	}
	return e, true
}

// leaveCovering: cuti disetujui milik user yang mencakup tanggal tsb ("" bila tidak ada).
func (h *Handler) leaveCovering(ctx context.Context, userID, date string) (string, error) {
	if userID == "" {
		return "", nil
	}
	y, _ := strconv.Atoi(date[:4])
	it := h.FS.Collection(colLeaveRequests).Where("userId", "==", userID).Where("year", "==", y).Documents(ctx)
	defer it.Stop()
	for {
		s, err := it.Next()
		if err == iterator.Done {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		d := s.Data()
		if strField(d, "status") == statusApproved && strField(d, "startDate") <= date && date <= strField(d, "endDate") {
			return strField(d, "leaveType"), nil
		}
	}
}

func nowWIB() (time.Time, string, int) {
	n := time.Now().In(wib)
	return n, n.Format(dateLayout), n.Hour()*60 + n.Minute()
}

// TodayAttendance: GET /api/attendance/today — rencana kerja & status clock hari ini untuk pemanggil.
func (h *Handler) TodayAttendance(w http.ResponseWriter, r *http.Request) {
	e, ok := h.requireEmployee(w, r)
	if !ok {
		return
	}
	now, date, nowMin := nowWIB()
	cal, err := h.loadCalendar(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	shifts, err := h.loadShifts(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	sched, err := h.loadSchedules(r.Context(), date[:7])
	if err != nil {
		serverError(w, err)
		return
	}
	day, _ := time.Parse(dateLayout, date)
	plan := resolveDay(day, e, cal, shifts, sched)
	lv, err := h.leaveCovering(r.Context(), e.str("userId"), date)
	if err != nil {
		serverError(w, err)
		return
	}
	resp := map[string]any{
		"date": date, "now": fmtHM(nowMin), "serverTime": now.Format(time.RFC3339),
		"employee": map[string]any{"id": e.ID, "employeeNo": e.str("employeeNo"), "name": e.str("fullName")},
		"dayType":  plan.Type, "holidayName": plan.HolidayName, "onLeave": lv != "", "leaveType": lv, "record": nil,
	}
	if plan.Shift != nil {
		resp["shift"] = map[string]any{"id": plan.Shift.ID, "name": plan.Shift.Name, "start": fmtHM(plan.Shift.StartMin), "end": fmtHM(plan.Shift.EndMin)}
	}
	for _, d := range []string{date, ymd(day.AddDate(0, 0, -1))} { // hari ini, atau shift semalam yang belum clock-out
		s, err := h.FS.Collection(colAttendance).Doc(e.ID + "_" + d).Get(r.Context())
		if err == nil && (d == date || s.Data()["open"] == true) {
			resp["record"] = snapToMap(s)
			break
		} else if err != nil && !isNotFound(err) {
			serverError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// ClockIn: POST /api/attendance/clock-in
func (h *Handler) ClockIn(w http.ResponseWriter, r *http.Request) {
	e, ok := h.requireEmployee(w, r)
	if !ok {
		return
	}
	_, date, nowMin := nowWIB()
	cal, err := h.loadCalendar(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	shifts, err := h.loadShifts(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	sched, err := h.loadSchedules(r.Context(), date[:7])
	if err != nil {
		serverError(w, err)
		return
	}
	day, _ := time.Parse(dateLayout, date)
	plan := resolveDay(day, e, cal, shifts, sched)
	if lv, err := h.leaveCovering(r.Context(), e.str("userId"), date); err != nil {
		serverError(w, err)
		return
	} else if lv != "" {
		writeError(w, http.StatusConflict, "Anda sedang cuti hari ini; clock-in tidak diperlukan")
		return
	}
	if plan.Type == "work" && plan.Shift != nil && nowMin < plan.Shift.StartMin-cal.settings.ClockInEarlyMinutes {
		writeError(w, http.StatusBadRequest, "terlalu awal untuk clock-in (shift mulai "+fmtHM(plan.Shift.StartMin)+")")
		return
	}
	ref := h.FS.Collection(colAttendance).Doc(e.ID + "_" + date)
	rec := buildRecord(e, date, plan, nowMin, 0, false, "web", cal)
	rec["createdAt"] = time.Now()
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err == nil && strField(snap.Data(), "clockIn") != "" {
			return uerr(http.StatusConflict, "Anda sudah clock-in hari ini pukul "+strField(snap.Data(), "clockIn"))
		}
		if err != nil && !isNotFound(err) {
			return err
		}
		return tx.Set(ref, rec)
	})
	if writeTxError(w, err, "data tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// ClockOut: POST /api/attendance/clock-out
func (h *Handler) ClockOut(w http.ResponseWriter, r *http.Request) {
	e, ok := h.requireEmployee(w, r)
	if !ok {
		return
	}
	_, date, nowMin := nowWIB()
	cal, err := h.loadCalendar(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	day, _ := time.Parse(dateLayout, date)
	// cari record terbuka: hari ini, atau kemarin (shift melewati tengah malam)
	var ref *firestore.DocumentRef
	for i, d := range []string{date, ymd(day.AddDate(0, 0, -1))} {
		rr := h.FS.Collection(colAttendance).Doc(e.ID + "_" + d)
		s, err := rr.Get(r.Context())
		if err != nil {
			if isNotFound(err) {
				continue
			}
			serverError(w, err)
			return
		}
		if s.Data()["open"] == true && (i == 0 || toInt(s.Data()["endMin"]) > 1440) {
			ref = rr
			break
		}
	}
	if ref == nil {
		writeError(w, http.StatusConflict, "belum ada clock-in yang terbuka; lakukan clock-in terlebih dahulu")
		return
	}
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if d["open"] != true {
			return uerr(http.StatusConflict, "Anda sudah clock-out")
		}
		out := nowMin
		if strField(d, "date") != date { // shift semalam
			out += 1440
		}
		in := int(toInt(d["clockInMin"]))
		if out <= in {
			return uerr(http.StatusBadRequest, "waktu clock-out harus setelah clock-in")
		}
		rec := buildRecord(e, strField(d, "date"), planFromRecord(d), in, out, true, strField(d, "source"), cal)
		return tx.Set(ref, mergeKeep(rec, d, "createdAt"))
	})
	if writeTxError(w, err, "data tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// mergeKeep: salin field tertentu dari dokumen lama ke dokumen baru.
func mergeKeep(dst, old map[string]any, keys ...string) map[string]any {
	for _, k := range keys {
		if v, ok := old[k]; ok {
			dst[k] = v
		}
	}
	return dst
}

/* ------------------------------ data & rekap ------------------------------ */

func (h *Handler) loadAttendanceMonth(ctx context.Context, month string) ([]map[string]any, error) {
	it := h.FS.Collection(colAttendance).Where("month", "==", month).Documents(ctx)
	defer it.Stop()
	out := []map[string]any{}
	for {
		s, err := it.Next()
		if err == iterator.Done {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, snapToMap(s))
	}
}

// canSeeEmployee: HR/manager/super_admin, pemilik data, atau atasan langsung.
func (h *Handler) canSeeEmployee(ctx context.Context, u *middleware.User, target *empRec) (bool, error) {
	if isHR(u) || u.IsManager() || target.str("userId") == u.UID {
		return true, nil
	}
	me, err := h.employeeByUser(ctx, u.UID)
	if err != nil || me == nil {
		return false, err
	}
	return target.str("supervisorId") == me.ID, nil
}

// ListAttendance: GET /api/attendance/records?month=YYYY-MM&employeeId=
func (h *Handler) ListAttendance(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	month := r.URL.Query().Get("month")
	if _, _, ok := monthBounds(month); !ok {
		writeError(w, http.StatusBadRequest, "month harus berformat YYYY-MM")
		return
	}
	empID := r.URL.Query().Get("employeeId")
	if empID == "" && !(isHR(u) || u.IsManager()) {
		me, err := h.employeeByUser(r.Context(), u.UID)
		if err != nil {
			serverError(w, err)
			return
		}
		if me == nil {
			writeJSON(w, http.StatusOK, []any{})
			return
		}
		empID = me.ID
	}
	if empID != "" {
		t, err := h.employeeByID(r.Context(), empID)
		if err != nil {
			serverError(w, err)
			return
		}
		if t == nil {
			writeError(w, http.StatusNotFound, "karyawan tidak ditemukan")
			return
		}
		if ok, err := h.canSeeEmployee(r.Context(), u, t); err != nil {
			serverError(w, err)
			return
		} else if !ok {
			writeError(w, http.StatusForbidden, "akses ditolak")
			return
		}
	}
	all, err := h.loadAttendanceMonth(r.Context(), month)
	if err != nil {
		serverError(w, err)
		return
	}
	out := all[:0]
	for _, d := range all {
		if empID == "" || strField(d, "employeeId") == empID {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strField(out[i], "date"), strField(out[j], "date")
		if a != b {
			return a < b
		}
		return strField(out[i], "employeeNo") < strField(out[j], "employeeNo")
	})
	writeJSON(w, http.StatusOK, out)
}

type leaveSpan struct {
	start, end string
	paid       bool
}

// loadApprovedLeaves: cuti disetujui yang beririsan dengan bulan, per userId.
func (h *Handler) loadApprovedLeaves(ctx context.Context, month string) (map[string][]leaveSpan, error) {
	ms, me, _ := monthBounds(month)
	types, err := h.loadLeaveTypes(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]leaveSpan{}
	for _, y := range []int{ms.Year(), me.Year()} {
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
			d := s.Data()
			if strField(d, "status") != statusApproved || strField(d, "endDate") < ymd(ms) || strField(d, "startDate") > ymd(me) {
				continue
			}
			key := strField(d, "leaveType")
			if key == "" {
				key = "annual"
			}
			paid := true
			if t, ok := types[key]; ok {
				paid = t.Paid
			}
			uid := strField(d, "userId")
			out[uid] = append(out[uid], leaveSpan{strField(d, "startDate"), strField(d, "endDate"), paid})
		}
		it.Stop()
	}
	return out, nil
}

type attSummary struct {
	EmployeeID, EmployeeNo, Name, DepartmentID string
	ScheduledDays, PresentDays, LateCount       int
	LateMinutes, EarlyMinutes, AbsentDays        int
	PaidLeaveDays, UnpaidLeaveDays               int
	OTWeekdayMin, OTRestMin                      int
	OTWeekdayT1, OTWeekdayT2                     int // lembur hari kerja: 60 menit pertama & sisanya
	WorkedMinutes, ShortfallMinutes              int
}

func (s attSummary) toMap() map[string]any {
	return map[string]any{
		"employeeId": s.EmployeeID, "employeeNo": s.EmployeeNo, "name": s.Name, "departmentId": s.DepartmentID,
		"scheduledDays": s.ScheduledDays, "presentDays": s.PresentDays, "lateCount": s.LateCount, "lateMinutes": s.LateMinutes,
		"earlyMinutes": s.EarlyMinutes, "absentDays": s.AbsentDays, "paidLeaveDays": s.PaidLeaveDays, "unpaidLeaveDays": s.UnpaidLeaveDays,
		"overtimeWeekdayMinutes": s.OTWeekdayMin, "overtimeRestMinutes": s.OTRestMin,
		"workedMinutes": s.WorkedMinutes, "shortfallMinutes": s.ShortfallMinutes,
	}
}

// attendanceSummary: rekap bulanan per karyawan (dipakai laporan & payroll).
// Hanya tanggal s.d. hari ini yang dihitung, dan hanya selama masa kerja karyawan.
func (h *Handler) attendanceSummary(ctx context.Context, month string, emps []empRec, cal *calendar) (map[string]attSummary, error) {
	ms, me, ok := monthBounds(month)
	if !ok {
		return nil, uerr(http.StatusBadRequest, "month harus berformat YYYY-MM")
	}
	shifts, err := h.loadShifts(ctx)
	if err != nil {
		return nil, err
	}
	sched, err := h.loadSchedules(ctx, month)
	if err != nil {
		return nil, err
	}
	recs, err := h.loadAttendanceMonth(ctx, month)
	if err != nil {
		return nil, err
	}
	byKey := map[string]map[string]any{}
	for _, d := range recs {
		byKey[strField(d, "employeeId")+"_"+strField(d, "date")] = d
	}
	leaves, err := h.loadApprovedLeaves(ctx, month)
	if err != nil {
		return nil, err
	}
	today, _ := time.Parse(dateLayout, todayWIB().Format(dateLayout))
	out := map[string]attSummary{}
	for i := range emps {
		e := &emps[i]
		s := attSummary{EmployeeID: e.ID, EmployeeNo: e.str("employeeNo"), Name: e.str("fullName"), DepartmentID: e.str("departmentId")}
		jd, okj := parseDay(e.str("joinDate"))
		if !okj {
			out[e.ID] = s
			continue
		}
		from, to := maxTime(ms, jd), minTime(me, today)
		if ed, ok := parseDay(e.str("endDate")); ok && e.str("recordStatus") == "inactive" {
			to = minTime(to, ed)
		}
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			date := ymd(d)
			plan := resolveDay(d, e, cal, shifts, sched)
			rec := byKey[e.ID+"_"+date]
			if rec != nil {
				s.WorkedMinutes += int(toInt(rec["workedMinutes"]))
				s.ShortfallMinutes += int(toInt(rec["shortfallMinutes"]))
				s.EarlyMinutes += int(toInt(rec["earlyLeaveMinutes"]))
				if ot := int(toInt(rec["overtimeMinutes"])); ot > 0 {
					if strField(rec, "overtimeKind") == "rest" {
						s.OTRestMin += ot
					} else {
						s.OTWeekdayMin += ot
						t1 := ot
						if t1 > 60 {
							t1 = 60
						}
						s.OTWeekdayT1 += t1
						s.OTWeekdayT2 += ot - t1
					}
				}
			}
			if plan.Type != "work" {
				continue
			}
			s.ScheduledDays++
			var span *leaveSpan
			for k := range leaves[e.str("userId")] {
				l := leaves[e.str("userId")][k]
				if l.start <= date && date <= l.end {
					span = &l
					break
				}
			}
			switch {
			case span != nil && span.paid:
				s.PaidLeaveDays++
			case span != nil:
				s.UnpaidLeaveDays++
			case rec != nil && strField(rec, "clockIn") != "":
				s.PresentDays++
				if toInt(rec["lateMinutes"]) > 0 {
					s.LateCount++
					s.LateMinutes += int(toInt(rec["lateMinutes"]))
				}
			default:
				if d.Equal(today) { // hari berjalan belum berakhir: belum dihitung alpha
					s.ScheduledDays--
				} else {
					s.AbsentDays++
				}
			}
		}
		out[e.ID] = s
	}
	return out, nil
}

// AttendanceSummary: GET /api/attendance/summary?month=YYYY-MM (HR / manager)
func (h *Handler) AttendanceSummary(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	ms, me, ok := monthBounds(month)
	if !ok {
		writeError(w, http.StatusBadRequest, "month harus berformat YYYY-MM")
		return
	}
	all, err := h.loadEmployees(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	var emps []empRec
	for _, e := range all {
		if employedIn(&e, ms, me) {
			emps = append(emps, e)
		}
	}
	cal, err := h.loadCalendar(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	sum, err := h.attendanceSummary(r.Context(), month, emps, cal)
	if err != nil {
		writeTxError(w, err, "data tidak ditemukan")
		return
	}
	rows := make([]map[string]any, 0, len(emps))
	for _, e := range emps {
		rows = append(rows, sum[e.ID].toMap())
	}
	validated, err := h.attendanceValidated(r.Context(), month)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"month": month, "validated": validated, "rows": rows})
}

// employedIn: karyawan aktif/pernah aktif yang masa kerjanya beririsan dengan [ms, me].
func employedIn(e *empRec, ms, me time.Time) bool {
	st := e.str("recordStatus")
	if st != "active" && st != "inactive" {
		return false
	}
	jd, ok := parseDay(e.str("joinDate"))
	if !ok || jd.After(me) {
		return false
	}
	if ed, ok := parseDay(e.str("endDate")); ok && st == "inactive" && ed.Before(ms) {
		return false
	}
	return true
}

func (h *Handler) attendanceValidated(ctx context.Context, month string) (bool, error) {
	s, err := h.FS.Collection(colAttPeriods).Doc(month).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return s.Data()["validated"] == true, nil
}

// ValidateAttendancePeriod: POST /api/attendance/periods/{month}/validate {validated} (HR)
// Periode yang divalidasi dianggap final: koreksi baru ditolak, data diteruskan ke payroll.
func (h *Handler) ValidateAttendancePeriod(w http.ResponseWriter, r *http.Request) {
	month := r.PathValue("month")
	if _, _, ok := monthBounds(month); !ok {
		writeError(w, http.StatusBadRequest, "month harus berformat YYYY-MM")
		return
	}
	var in struct {
		Validated bool `json:"validated"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := middleware.FromContext(r.Context())
	if in.Validated {
		pend := h.FS.Collection(colAttCorrect).Where("month", "==", month).Where("status", "==", statusPending).Limit(1).Documents(r.Context())
		_, err := pend.Next()
		pend.Stop()
		if err == nil {
			writeError(w, http.StatusConflict, "masih ada koreksi kehadiran yang menunggu persetujuan pada bulan ini")
			return
		} else if err != iterator.Done {
			serverError(w, err)
			return
		}
	}
	if _, err := h.FS.Collection(colAttPeriods).Doc(month).Set(r.Context(), map[string]any{
		"validated": in.Validated, "validatedBy": u.UID, "validatedByEmail": u.Email, "validatedAt": time.Now(),
	}); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"month": month, "validated": in.Validated})
}

/* -------------------------------- koreksi -------------------------------- */

type correctionInput struct {
	EmployeeID string `json:"employeeId"` // kosong = diri sendiri
	Date       string `json:"date"`
	ClockIn    string `json:"clockIn"`
	ClockOut   string `json:"clockOut"`
	Reason     string `json:"reason"`
}

// CreateCorrection: POST /api/attendance/corrections — karyawan (diri sendiri) atau atasan/HR/manager (bawahan).
func (h *Handler) CreateCorrection(w http.ResponseWriter, r *http.Request) {
	var in correctionInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := middleware.FromContext(r.Context())
	in.Reason = strings.TrimSpace(in.Reason)
	day, okd := parseDay(in.Date)
	inMin, ok1 := parseHM(in.ClockIn)
	_, hasOut := parseHM(in.ClockOut)
	outMin, _ := parseHM(in.ClockOut)
	switch {
	case !okd:
		writeError(w, http.StatusBadRequest, "tanggal tidak valid (YYYY-MM-DD)")
		return
	case day.After(todayWIB()):
		writeError(w, http.StatusBadRequest, "tanggal koreksi tidak boleh di masa depan")
		return
	case todayWIB().Sub(day) > 62*24*time.Hour:
		writeError(w, http.StatusBadRequest, "koreksi maksimal 62 hari ke belakang")
		return
	case !ok1:
		writeError(w, http.StatusBadRequest, "jam masuk wajib diisi (HH:MM)")
		return
	case in.ClockOut != "" && !hasOut:
		writeError(w, http.StatusBadRequest, "jam pulang harus berformat HH:MM")
		return
	case in.Reason == "" || len(in.Reason) > 300:
		writeError(w, http.StatusBadRequest, "alasan koreksi wajib diisi (maks 300 karakter)")
		return
	}
	var target *empRec
	var err error
	if in.EmployeeID == "" {
		target, err = h.employeeByUser(r.Context(), u.UID)
	} else {
		target, err = h.employeeByID(r.Context(), in.EmployeeID)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if target == nil || !target.active() {
		writeError(w, http.StatusBadRequest, "karyawan tidak ditemukan atau belum aktif")
		return
	}
	if ok, err := h.canSeeEmployee(r.Context(), u, target); err != nil {
		serverError(w, err)
		return
	} else if !ok {
		writeError(w, http.StatusForbidden, "Anda hanya dapat mengajukan koreksi untuk diri sendiri atau bawahan")
		return
	}
	if v, err := h.attendanceValidated(r.Context(), in.Date[:7]); err != nil {
		serverError(w, err)
		return
	} else if v {
		writeError(w, http.StatusConflict, "periode kehadiran bulan ini sudah divalidasi")
		return
	}
	if hasOut && outMin <= inMin {
		outMin += 1440 // melewati tengah malam
		if outMin-inMin > 20*60 {
			writeError(w, http.StatusBadRequest, "jam pulang harus setelah jam masuk")
			return
		}
	}
	ref, _, err := h.FS.Collection(colAttCorrect).Add(r.Context(), map[string]any{
		"employeeId": target.ID, "employeeNo": target.str("employeeNo"), "employeeName": target.str("fullName"),
		"employeeUserId": target.str("userId"), "supervisorUserId": h.supervisorUserID(r.Context(), target),
		"date": in.Date, "month": in.Date[:7], "clockIn": in.ClockIn, "clockOut": in.ClockOut, "reason": in.Reason,
		"clockInMin": int64(inMin), "clockOutMin": int64(outMin), "hasOut": hasOut,
		"status": statusPending, "requestedBy": u.UID, "requestedByEmail": u.Email, "createdAt": time.Now(),
	})
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// ListCorrections: GET /api/attendance/corrections
func (h *Handler) ListCorrections(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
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
				out = append(out, snapToMap(s))
			}
		}
	}
	col := h.FS.Collection(colAttCorrect)
	var err error
	if isHR(u) || u.IsManager() {
		err = collect(col.Documents(r.Context()))
	} else {
		for _, f := range []string{"requestedBy", "supervisorUserId", "employeeUserId"} {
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

func (h *Handler) CancelCorrection(w http.ResponseWriter, r *http.Request) {
	h.cancelRequestBy(w, r, colAttCorrect, "koreksi tidak ditemukan", "requestedBy")
}

// canDecideCorrection: atasan langsung, manager, atau super_admin; bukan pemilik data sendiri (kecuali super_admin).
func canDecideCorrection(d map[string]any, u *middleware.User) bool {
	if strField(d, "employeeUserId") == u.UID && !u.IsSuperAdmin() {
		return false
	}
	return u.IsManager() || u.IsSuperAdmin() || (strField(d, "supervisorUserId") != "" && strField(d, "supervisorUserId") == u.UID)
}

func (h *Handler) RejectCorrection(w http.ResponseWriter, r *http.Request) {
	h.decideRequest(w, r, colAttCorrect, "koreksi tidak ditemukan", false, canDecideCorrection)
}

// ApproveCorrection: POST /api/attendance/corrections/{id}/approve — menerapkan koreksi ke data kehadiran.
func (h *Handler) ApproveCorrection(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	cref := h.FS.Collection(colAttCorrect).Doc(r.PathValue("id"))
	pre, err := cref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "koreksi tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	c := pre.Data()
	if !canDecideCorrection(c, u) {
		writeError(w, http.StatusForbidden, "Anda tidak berwenang memproses koreksi ini")
		return
	}
	if v, err := h.attendanceValidated(r.Context(), strField(c, "month")); err != nil {
		serverError(w, err)
		return
	} else if v {
		writeError(w, http.StatusConflict, "periode kehadiran sudah divalidasi")
		return
	}
	e, err := h.employeeByID(r.Context(), strField(c, "employeeId"))
	if err != nil {
		serverError(w, err)
		return
	}
	if e == nil {
		writeError(w, http.StatusConflict, "karyawan tidak ditemukan")
		return
	}
	cal, err := h.loadCalendar(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	shifts, err := h.loadShifts(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	date := strField(c, "date")
	sched, err := h.loadSchedules(r.Context(), date[:7])
	if err != nil {
		serverError(w, err)
		return
	}
	day, _ := parseDay(date)
	plan := resolveDay(day, e, cal, shifts, sched)
	rec := buildRecord(e, date, plan, int(toInt(c["clockInMin"])), int(toInt(c["clockOutMin"])), c["hasOut"] == true, "correction", cal)
	aref := h.FS.Collection(colAttendance).Doc(e.ID + "_" + date)
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		csnap, err := tx.Get(cref)
		if err != nil {
			return err
		}
		if strField(csnap.Data(), "status") != statusPending {
			return uerr(http.StatusConflict, "koreksi sudah diproses")
		}
		rec["correctionId"] = cref.ID
		if old, err := tx.Get(aref); err == nil {
			mergeKeep(rec, old.Data(), "createdAt")
		} else if !isNotFound(err) {
			return err
		}
		if _, ok := rec["createdAt"]; !ok {
			rec["createdAt"] = time.Now()
		}
		if err := tx.Set(aref, rec); err != nil {
			return err
		}
		return tx.Update(cref, []firestore.Update{
			{Path: "status", Value: statusApproved}, {Path: "decidedBy", Value: u.UID},
			{Path: "decidedByEmail", Value: u.Email}, {Path: "decidedAt", Value: time.Now()},
		})
	})
	if writeTxError(w, err, "koreksi tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, cref, http.StatusOK)
}
