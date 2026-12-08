package handlers

import (
	"context"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

// Helper bersama modul HR: tanggal, kalender kerja, data karyawan, nomor urut.

func parseDay(s string) (time.Time, bool) {
	t, err := time.Parse(dateLayout, strings.TrimSpace(s))
	return t, err == nil
}

func ymd(t time.Time) string { return t.Format(dateLayout) }

// monthBounds: "YYYY-MM" -> tanggal pertama & terakhir bulan itu.
func monthBounds(period string) (time.Time, time.Time, bool) {
	t, err := time.Parse("2006-01", period)
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	return t, t.AddDate(0, 1, -1), true
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func isHR(u *middleware.User) bool       { return u.IsAdmin() }
func isApprover(u *middleware.User) bool { return u.IsManager() || u.IsSuperAdmin() }

// nextSeq mengambil nomor urut atomik dari counters/{id}.
func (h *Handler) nextSeq(ctx context.Context, counterID string) (int64, error) {
	ref := h.FS.Collection("counters").Doc(counterID)
	var out int64
	err := h.FS.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		n, err := nextCounter(tx, ref)
		if err != nil {
			return err
		}
		out = n
		return nil
	})
	return out, err
}

/* ------------------------- kalender kerja ------------------------- */

type attSettings struct {
	WorkDays            []int // 0=Minggu .. 6=Sabtu
	OvertimeMinMinutes  int   // lembur dihitung bila >= menit ini
	ClockInEarlyMinutes int   // clock-in paling awal sebelum jadwal mulai
}

func defaultAttSettings() attSettings {
	return attSettings{WorkDays: []int{1, 2, 3, 4, 5}, OvertimeMinMinutes: 30, ClockInEarlyMinutes: 240}
}

type calendar struct {
	workDay  map[time.Weekday]bool
	holidays map[string]string
	settings attSettings
}

func (c *calendar) isWorkDay(d time.Time) bool {
	return c.workDay[d.Weekday()] && c.holidays[ymd(d)] == ""
}

func (c *calendar) workDaysBetween(a, b time.Time) int {
	n := 0
	for d := a; !d.After(b); d = d.AddDate(0, 0, 1) {
		if c.isWorkDay(d) {
			n++
		}
	}
	return n
}

// loadCalendar membaca pengaturan hari kerja + daftar hari libur.
func (h *Handler) loadCalendar(ctx context.Context) (*calendar, error) {
	st := defaultAttSettings()
	snap, err := h.FS.Collection("attendance_settings").Doc("default").Get(ctx)
	if err == nil {
		d := snap.Data()
		if raw, ok := d["workDays"].([]any); ok && len(raw) > 0 {
			st.WorkDays = nil
			for _, v := range raw {
				st.WorkDays = append(st.WorkDays, int(toInt(v)))
			}
		}
		if v := toInt(d["overtimeMinMinutes"]); v > 0 {
			st.OvertimeMinMinutes = int(v)
		}
		if v := toInt(d["clockInEarlyMinutes"]); v > 0 {
			st.ClockInEarlyMinutes = int(v)
		}
	} else if !isNotFound(err) {
		return nil, err
	}
	c := &calendar{workDay: map[time.Weekday]bool{}, holidays: map[string]string{}, settings: st}
	for _, wd := range st.WorkDays {
		c.workDay[time.Weekday(wd)] = true
	}
	it := h.FS.Collection("holidays").Documents(ctx)
	defer it.Stop()
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		c.holidays[strField(s.Data(), "date")] = strField(s.Data(), "name")
	}
	return c, nil
}

/* --------------------------- data karyawan --------------------------- */

type empRec struct {
	ID string
	D  map[string]any
}

func (e *empRec) str(k string) string { return strField(e.D, k) }
func (e *empRec) active() bool        { return e.str("recordStatus") == "active" }

func (h *Handler) loadEmployees(ctx context.Context) ([]empRec, error) {
	it := h.FS.Collection("employees").Documents(ctx)
	defer it.Stop()
	var out []empRec
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		out = append(out, empRec{ID: s.Ref.ID, D: s.Data()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].str("employeeNo") < out[j].str("employeeNo") })
	return out, nil
}

// employeeByID: (nil, nil) bila tidak ada.
func (h *Handler) employeeByID(ctx context.Context, id string) (*empRec, error) {
	if id == "" || strings.Contains(id, "/") {
		return nil, nil
	}
	s, err := h.FS.Collection("employees").Doc(id).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &empRec{ID: s.Ref.ID, D: s.Data()}, nil
}

// employeeByUser: karyawan yang ditautkan ke akun login (nil bila belum ada).
func (h *Handler) employeeByUser(ctx context.Context, uid string) (*empRec, error) {
	it := h.FS.Collection("employees").Where("userId", "==", uid).Limit(1).Documents(ctx)
	defer it.Stop()
	s, err := it.Next()
	if err == iterator.Done {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &empRec{ID: s.Ref.ID, D: s.Data()}, nil
}

// supervisorUserID: id akun login atasan langsung karyawan (kosong bila tidak ada/tak tertaut).
func (h *Handler) supervisorUserID(ctx context.Context, e *empRec) string {
	if e == nil || e.str("supervisorId") == "" {
		return ""
	}
	sup, err := h.employeeByID(ctx, e.str("supervisorId"))
	if err != nil || sup == nil {
		return ""
	}
	return sup.str("userId")
}

// redactEmployee menghapus data sensitif bila pemanggil bukan HR/pemilik data.
func redactEmployee(m map[string]any, full bool) {
	if full {
		return
	}
	for _, k := range []string{"salary", "nik", "npwp", "bank", "birthDate", "address", "maritalStatus"} {
		delete(m, k)
	}
}

