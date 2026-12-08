package handlers

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 9.3 Resource Allocation.
// pm_resources: master tenaga kerja (terhubung ke karyawan HR), peralatan, atau sumber daya lain: kompetensi, kapasitas jam/hari, tarif biaya/jam.
// pm_allocations: penugasan per proyek/periode/jam per hari (hari kerja Sen-Jum). Konflik = beban harian > kapasitas (cuti disetujui dari HR memotong kapasitas).
// pm_timesheets: aktual jam kerja; disetujui Manager, lalu menjadi biaya tenaga kerja proyek (jam x tarif).

var resourceTypes = []string{"labor", "equipment", "other"}

type resourceInput struct {
	Name                string   `json:"name"`
	Type                string   `json:"type"`
	EmployeeID          string   `json:"employeeId"`
	Competencies        []string `json:"competencies"`
	CapacityHoursPerDay float64  `json:"capacityHoursPerDay"`
	CostRate            float64  `json:"costRate"`
	Active              *bool    `json:"active"`
	Notes               string   `json:"notes"`
}

func (h *Handler) buildResource(ctx context.Context, in *resourceInput, excludeID string) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.Name, in.Type, in.EmployeeID, in.Notes = t(in.Name), t(in.Type), t(in.EmployeeID), t(in.Notes)
	if in.CapacityHoursPerDay == 0 {
		in.CapacityHoursPerDay = 8
	}
	comps := []any{}
	seen := map[string]bool{}
	for _, c := range in.Competencies {
		if c = t(c); c != "" && !seen[strings.ToLower(c)] {
			if len(c) > 60 {
				return nil, "kompetensi maksimal 60 karakter", nil
			}
			seen[strings.ToLower(c)] = true
			comps = append(comps, c)
		}
	}
	switch {
	case !inStrs(resourceTypes, in.Type):
		return nil, "jenis harus labor, equipment, atau other", nil
	case badNumber(in.CapacityHoursPerDay) || in.CapacityHoursPerDay <= 0 || in.CapacityHoursPerDay > 24:
		return nil, "kapasitas 0-24 jam per hari", nil
	case !validMoney(in.CostRate):
		return nil, "tarif biaya per jam tidak valid", nil
	case len(comps) > 20 || len(in.Notes) > 500:
		return nil, "maksimal 20 kompetensi; catatan maks 500 karakter", nil
	}
	empNo := ""
	if in.EmployeeID != "" {
		if in.Type != "labor" {
			return nil, "hanya sumber daya jenis labor yang dapat dikaitkan dengan karyawan", nil
		}
		if badID(in.EmployeeID) {
			return nil, "karyawan tidak valid", nil
		}
		es, err := h.FS.Collection(colEmployees).Doc(in.EmployeeID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "karyawan tidak ditemukan", nil
			}
			return nil, "", err
		}
		empNo = strField(es.Data(), "employeeNo")
		if in.Name == "" {
			in.Name = strField(es.Data(), "fullName")
		}
		others, err := h.docsWhere(ctx, colPmResources, "employeeId", in.EmployeeID)
		if err != nil {
			return nil, "", err
		}
		for _, o := range others {
			if strField(o, "id") != excludeID {
				return nil, "karyawan ini sudah terdaftar sebagai sumber daya " + strField(o, "name"), nil
			}
		}
	}
	if in.Name == "" || len(in.Name) > 150 {
		return nil, "nama sumber daya wajib (maks 150 karakter)", nil
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	return map[string]any{
		"name": in.Name, "type": in.Type, "employeeId": in.EmployeeID, "employeeNo": empNo, "competencies": comps, "capacityHoursPerDay": in.CapacityHoursPerDay,
		"costRate": in.CostRate, "active": active, "notes": in.Notes,
	}, "", nil
}

// EmployeeOptions: GET /api/pm/employee-options — daftar karyawan untuk dipilih sebagai sumber daya (tanpa data sensitif).
func (h *Handler) EmployeeOptions(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colEmployees)
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		out = append(out, map[string]any{"id": strField(e, "id"), "name": strField(e, "fullName"), "employeeNo": strField(e, "employeeNo")})
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "name") < strField(out[j], "name") })
	writeJSON(w, http.StatusOK, out)
}

// ListResources: GET /api/pm/resources
func (h *Handler) ListResources(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colPmResources)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(strField(list[i], "name")) < strings.ToLower(strField(list[j], "name")) })
	writeJSON(w, http.StatusOK, list)
}

// CreateResource: POST /api/pm/resources (Manager/Admin)
func (h *Handler) CreateResource(w http.ResponseWriter, r *http.Request) {
	var in resourceInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildResource(r.Context(), &in, "")
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	now := time.Now()
	d["createdAt"], d["updatedAt"] = now, now
	ref, _, err := h.FS.Collection(colPmResources).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateResource: PUT /api/pm/resources/{id} (Manager/Admin)
func (h *Handler) UpdateResource(w http.ResponseWriter, r *http.Request) {
	var in resourceInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, _, ok := h.loadDoc(w, r, colPmResources, "sumber daya tidak ditemukan")
	if !ok {
		return
	}
	d, msg, err := h.buildResource(r.Context(), &in, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ups := make([]firestore.Update, 0, len(d)+1)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteResource: DELETE /api/pm/resources/{id} — belum pernah dialokasikan.
func (h *Handler) DeleteResource(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colPmResources, "sumber daya tidak ditemukan")
	if !ok {
		return
	}
	for _, col := range []string{colPmAllocs, colPmTime} {
		l, err := h.docsWhere(r.Context(), col, "resourceId", ref.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		if len(l) > 0 {
			writeError(w, http.StatusConflict, "sumber daya sudah dipakai pada alokasi/timesheet; nonaktifkan saja")
			return
		}
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* --------------------------- beban & ketersediaan --------------------------- */

// leaveDays: tanggal cuti disetujui karyawan pada rentang (kapasitas 0 pada hari tersebut).
func (h *Handler) leaveDays(ctx context.Context, empID, from, to string) (map[string]bool, error) {
	out := map[string]bool{}
	if empID == "" {
		return out, nil
	}
	list, err := h.docsWhere(ctx, colLeaveRequests, "employeeId", empID)
	if err != nil {
		return nil, err
	}
	for _, l := range list {
		if strField(l, "status") != "approved" || strField(l, "endDate") < from || strField(l, "startDate") > to {
			continue
		}
		eachWorkday(maxStr(strField(l, "startDate"), from), minStr(strField(l, "endDate"), to), func(d string) { out[d] = true })
	}
	return out, nil
}

type loadDay struct {
	Date     string  `json:"date"`
	Load     float64 `json:"load"`
	Capacity float64 `json:"capacity"`
	Leave    bool    `json:"leave"`
}

// resourceLoad: beban harian sumber daya dari alokasi pending/approved (kecuali excludeID) dan kapasitas harian.
func (h *Handler) resourceLoad(ctx context.Context, res map[string]any, from, to, excludeID string) ([]loadDay, error) {
	allocs, err := h.docsWhere(ctx, colPmAllocs, "resourceId", strField(res, "id"))
	if err != nil {
		return nil, err
	}
	leave, err := h.leaveDays(ctx, strField(res, "employeeId"), from, to)
	if err != nil {
		return nil, err
	}
	load := map[string]float64{}
	for _, a := range allocs {
		if strField(a, "id") == excludeID || !inStrs([]string{"pending_approval", "approved"}, strField(a, "status")) || strField(a, "endDate") < from || strField(a, "startDate") > to {
			continue
		}
		eachWorkday(maxStr(strField(a, "startDate"), from), minStr(strField(a, "endDate"), to), func(d string) { load[d] += toFloat(a["hoursPerDay"]) })
	}
	cap := toFloat(res["capacityHoursPerDay"])
	var days []loadDay
	eachWorkday(from, to, func(d string) {
		c := cap
		if leave[d] {
			c = 0
		}
		days = append(days, loadDay{d, load[d], c, leave[d]})
	})
	return days, nil
}

// allocConflicts: hari dengan beban + alokasi baru > kapasitas.
func (h *Handler) allocConflicts(ctx context.Context, res map[string]any, from, to string, hours float64, excludeID string) ([]any, int, error) {
	days, err := h.resourceLoad(ctx, res, from, to, excludeID)
	if err != nil {
		return nil, 0, err
	}
	out := []any{}
	total := 0
	for _, d := range days {
		if d.Load+hours > d.Capacity+0.001 {
			total++
			if len(out) < 20 {
				out = append(out, map[string]any{"date": d.Date, "load": d.Load, "capacity": d.Capacity, "leave": d.Leave, "needed": d.Load + hours})
			}
		}
	}
	return out, total, nil
}

// ResourceLoad: GET /api/pm/resources/{id}/load?from=&to=
func (h *Handler) ResourceLoad(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if from == "" {
		from = ymd(todayWIB())
	}
	if to == "" {
		to = addDays(from, 30)
	}
	if !okDate(from) || !okDate(to) || to < from || daysIncl(from, to) > 400 {
		writeError(w, http.StatusBadRequest, "periode tidak valid (YYYY-MM-DD, maks 400 hari)")
		return
	}
	_, res, ok := h.loadDoc(w, r, colPmResources, "sumber daya tidak ditemukan")
	if !ok {
		return
	}
	res["id"] = r.PathValue("id")
	days, err := h.resourceLoad(r.Context(), res, from, to, "")
	if err != nil {
		serverError(w, err)
		return
	}
	if days == nil {
		days = []loadDay{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"resource": res, "from": from, "to": to, "days": days})
}

// PmAvailability: GET /api/pm/resources/availability?from=&to=&competency= — ketersediaan kapasitas per sumber daya.
func (h *Handler) PmAvailability(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to, comp := q.Get("from"), q.Get("to"), strings.ToLower(strings.TrimSpace(q.Get("competency")))
	if from == "" {
		from = ymd(todayWIB())
	}
	if to == "" {
		to = addDays(from, 29)
	}
	if !okDate(from) || !okDate(to) || to < from || daysIncl(from, to) > 400 {
		writeError(w, http.StatusBadRequest, "periode tidak valid (YYYY-MM-DD, maks 400 hari)")
		return
	}
	list, err := h.listDocs(r.Context(), colPmResources)
	if err != nil {
		serverError(w, err)
		return
	}
	out := []map[string]any{}
	for _, res := range list {
		if res["active"] == false {
			continue
		}
		if comp != "" {
			match := false
			for _, c := range anyListStr(res["competencies"]) {
				if strings.Contains(strings.ToLower(c), comp) {
					match = true
				}
			}
			if !match {
				continue
			}
		}
		days, err := h.resourceLoad(r.Context(), res, from, to, "")
		if err != nil {
			serverError(w, err)
			return
		}
		var capH, planned float64
		var over, leave int64
		for _, d := range days {
			capH += d.Capacity
			planned += d.Load
			if d.Leave {
				leave++
			}
			if d.Load > d.Capacity+0.001 {
				over++
			}
		}
		util := 0.0
		if capH > 0 {
			util = fmtMoney2(planned / capH * 100)
		}
		out = append(out, map[string]any{
			"id": strField(res, "id"), "name": strField(res, "name"), "type": strField(res, "type"), "competencies": res["competencies"], "costRate": toFloat(res["costRate"]),
			"capacityHours": fmtMoney2(capH), "plannedHours": fmtMoney2(planned), "availableHours": fmtMoney2(capH - planned), "utilizationPct": util, "overloadDays": over, "leaveDays": leave,
		})
	}
	sort.Slice(out, func(i, j int) bool { return toFloat(out[i]["availableHours"]) > toFloat(out[j]["availableHours"]) })
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "resources": out})
}

/* -------------------------------- alokasi -------------------------------- */

type allocInput struct {
	ProjectID     string  `json:"projectId"`
	ResourceID    string  `json:"resourceId"`
	TaskID        string  `json:"taskId"`
	Role          string  `json:"role"`
	StartDate     string  `json:"startDate"`
	EndDate       string  `json:"endDate"`
	HoursPerDay   float64 `json:"hoursPerDay"`
	Notes         string  `json:"notes"`
}

func (h *Handler) buildAlloc(ctx context.Context, in *allocInput, excludeID string) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.ProjectID, in.ResourceID, in.TaskID, in.Role, in.StartDate, in.EndDate, in.Notes = t(in.ProjectID), t(in.ResourceID), t(in.TaskID), t(in.Role), t(in.StartDate), t(in.EndDate), t(in.Notes)
	p, msg, err := h.pmLoadProject(ctx, in.ProjectID)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	switch {
	case !pmWorkable(p):
		return nil, "alokasi dibuat saat proyek dalam fase perencanaan/aktif", nil
	case badID(in.ResourceID):
		return nil, "pilih sumber daya", nil
	case !okDate(in.StartDate) || !okDate(in.EndDate) || in.EndDate < in.StartDate:
		return nil, "periode penugasan tidak valid (YYYY-MM-DD; selesai tidak boleh sebelum mulai)", nil
	case in.StartDate < strField(p, "startDate") || in.EndDate > strField(p, "endDate"):
		return nil, "periode penugasan harus berada dalam jadwal proyek (" + strField(p, "startDate") + " s.d. " + strField(p, "endDate") + ")", nil
	case daysIncl(in.StartDate, in.EndDate) > 800:
		return nil, "periode penugasan maksimal 800 hari", nil
	case badNumber(in.HoursPerDay) || in.HoursPerDay <= 0 || in.HoursPerDay > 24:
		return nil, "jam per hari harus lebih dari 0 dan maksimal 24", nil
	case len(in.Role) > 100 || len(in.Notes) > 500:
		return nil, "peran maks 100 dan catatan maks 500 karakter", nil
	}
	rs, err := h.FS.Collection(colPmResources).Doc(in.ResourceID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "sumber daya tidak ditemukan", nil
		}
		return nil, "", err
	}
	res := rs.Data()
	res["id"] = rs.Ref.ID
	if res["active"] == false {
		return nil, "sumber daya tidak aktif", nil
	}
	taskName := ""
	if in.TaskID != "" {
		if badID(in.TaskID) {
			return nil, "task tidak valid", nil
		}
		ts, err := h.FS.Collection(colPmTasks).Doc(in.TaskID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "task tidak ditemukan", nil
			}
			return nil, "", err
		}
		if strField(ts.Data(), "projectId") != in.ProjectID {
			return nil, "task bukan milik proyek ini", nil
		}
		taskName = strField(ts.Data(), "wbsCode") + " " + strField(ts.Data(), "name")
	}
	var wd int
	eachWorkday(in.StartDate, in.EndDate, func(string) { wd++ })
	if wd == 0 {
		return nil, "periode tidak mencakup hari kerja", nil
	}
	conf, nConf, err := h.allocConflicts(ctx, res, in.StartDate, in.EndDate, in.HoursPerDay, excludeID)
	if err != nil {
		return nil, "", err
	}
	return map[string]any{
		"projectId": in.ProjectID, "projectNumber": strField(p, "projectNumber"), "projectName": strField(p, "name"), "resourceId": in.ResourceID, "resourceName": strField(res, "name"),
		"resourceType": strField(res, "type"), "name": strField(res, "name") + " — " + strField(p, "name"), "costRate": toFloat(res["costRate"]), "taskId": in.TaskID, "taskName": taskName,
		"role": in.Role, "startDate": in.StartDate, "endDate": in.EndDate, "hoursPerDay": in.HoursPerDay, "workdays": int64(wd), "totalHours": fmtMoney2(float64(wd) * in.HoursPerDay),
		"notes": in.Notes, "conflicts": conf, "conflictDays": int64(nConf),
	}, "", nil
}

// ListAllocations: GET /api/pm/allocations?projectId=&resourceId=
func (h *Handler) ListAllocations(w http.ResponseWriter, r *http.Request) {
	pid, rid := r.URL.Query().Get("projectId"), r.URL.Query().Get("resourceId")
	h.listCol(w, r, colPmAllocs, func(m map[string]any) bool {
		return (pid == "" || strField(m, "projectId") == pid) && (rid == "" || strField(m, "resourceId") == rid)
	})
}

// CreateAllocation: POST /api/pm/allocations — nomor AL-YYYYMM-0001; konflik dicatat pada dokumen.
func (h *Handler) CreateAllocation(w http.ResponseWriter, r *http.Request) {
	var in allocInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildAlloc(r.Context(), &in, "")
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
	d["status"] = "draft"
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	period := strings.ReplaceAll(periodOf(ymd(todayWIB())), "-", "")
	ref, _, err := h.createNumbered(r.Context(), colPmAllocs, "al_"+period, "AL", period, "allocNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateAllocation: PUT /api/pm/allocations/{id} — draft/revision/rejected.
func (h *Handler) UpdateAllocation(w http.ResponseWriter, r *http.Request) {
	var in allocInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colPmAllocs, "alokasi tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "alokasi berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	d, msg, err := h.buildAlloc(r.Context(), &in, ref.ID)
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
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "alokasi tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteAllocation: DELETE /api/pm/allocations/{id} — draft/dibatalkan.
func (h *Handler) DeleteAllocation(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPmAllocs, "alokasi tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "cancelled" {
		writeError(w, http.StatusConflict, "hanya alokasi draft/dibatalkan yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func conflictMsg(conf []any, total int) string {
	var ds []string
	for i, c := range conf {
		if i == 3 {
			break
		}
		cm := c.(map[string]any)
		ds = append(ds, fmt.Sprintf("%s (beban %.1f dari kapasitas %.1f jam)", strField(cm, "date"), toFloat(cm["needed"]), toFloat(cm["capacity"])))
	}
	return fmt.Sprintf("%d hari melebihi kapasitas, mis. %s", total, strings.Join(ds, "; "))
}

// SubmitAllocation: POST /api/pm/allocations/{id}/submit {allowOverload} — konflik diperiksa ulang; kelebihan beban diblokir (mode block) kecuali Manager mengizinkan.
func (h *Handler) SubmitAllocation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AllowOverload bool `json:"allowOverload"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPmAllocs, "alokasi tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "alokasi berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	rs, err := h.FS.Collection(colPmResources).Doc(strField(d, "resourceId")).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusConflict, "sumber daya tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	res := rs.Data()
	res["id"] = rs.Ref.ID
	conf, nConf, err := h.allocConflicts(r.Context(), res, strField(d, "startDate"), strField(d, "endDate"), toFloat(d["hoursPerDay"]), ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	s, err := h.loadPmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	override := ""
	if nConf > 0 {
		if s.OverloadMode == "block" && !(in.AllowOverload && isMgrUp(u)) {
			writeError(w, http.StatusConflict, "konflik kapasitas: "+conflictMsg(conf, nConf)+" (Manager dapat mengizinkan kelebihan beban)")
			return
		}
		override = "kelebihan beban " + fmt.Sprint(nConf) + " hari"
	}
	ups, err := h.beginApproval(r.Context(), dtPMAlloc, d, u, name, 0, "")
	if err != nil {
		serverError(w, err)
		return
	}
	ups = append(ups, firestore.Update{Path: "conflicts", Value: conf}, firestore.Update{Path: "conflictDays", Value: int64(nConf)}, firestore.Update{Path: "overloadNote", Value: override})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "alokasi tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelAllocation: POST /api/pm/allocations/{id}/cancel {note}
func (h *Handler) CancelAllocation(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colPmAllocs, "alokasi tidak ditemukan", []string{"draft", "revision", "rejected", "pending_approval", "approved"}, "cancelled", "cancel", true, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// AdjustAllocation: POST /api/pm/allocations/{id}/adjust {startDate,endDate,hoursPerDay,reason,allowOverload} (Manager/Admin) — penyesuaian alokasi yang sudah disetujui.
func (h *Handler) AdjustAllocation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		StartDate     string  `json:"startDate"`
		EndDate       string  `json:"endDate"`
		HoursPerDay   float64 `json:"hoursPerDay"`
		Reason        string  `json:"reason"`
		AllowOverload bool    `json:"allowOverload"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.StartDate, in.EndDate, in.Reason = strings.TrimSpace(in.StartDate), strings.TrimSpace(in.EndDate), strings.TrimSpace(in.Reason)
	if in.Reason == "" || len(in.Reason) > 500 {
		writeError(w, http.StatusBadRequest, "alasan penyesuaian wajib (maks 500 karakter)")
		return
	}
	ref, old, ok := h.loadDoc(w, r, colPmAllocs, "alokasi tidak ditemukan")
	if !ok {
		return
	}
	if strField(old, "status") != "approved" {
		writeError(w, http.StatusConflict, "hanya alokasi yang disetujui yang dapat disesuaikan")
		return
	}
	a := allocInput{ProjectID: strField(old, "projectId"), ResourceID: strField(old, "resourceId"), TaskID: strField(old, "taskId"), Role: strField(old, "role"), StartDate: in.StartDate, EndDate: in.EndDate, HoursPerDay: in.HoursPerDay, Notes: strField(old, "notes")}
	d, msg, err := h.buildAlloc(r.Context(), &a, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	s, err := h.loadPmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if n := int(toInt(d["conflictDays"])); n > 0 && s.OverloadMode == "block" && !in.AllowOverload {
		writeError(w, http.StatusConflict, "konflik kapasitas: "+conflictMsg(d["conflicts"].([]any), n))
		return
	}
	d["costRate"] = toFloat(old["costRate"]) // tarif disetujui tidak berubah
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	adj := append(anyList(old["adjustments"]), map[string]any{
		"at": time.Now(), "by": name, "reason": in.Reason, "from": strField(old, "startDate") + "…" + strField(old, "endDate") + " @" + fmt.Sprint(toFloat(old["hoursPerDay"])) + "j",
		"to": in.StartDate + "…" + in.EndDate + " @" + fmt.Sprint(in.HoursPerDay) + "j",
	})
	ups := make([]firestore.Update, 0, len(d)+3)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "adjustments", Value: toAnyList(adj)}, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "adjust", "approved", "approved", in.Reason))}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{"approved"}, ups); writeTxError(w, err, "alokasi tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* -------------------------------- timesheet -------------------------------- */

type timeInput struct {
	ProjectID  string  `json:"projectId"`
	ResourceID string  `json:"resourceId"`
	TaskID     string  `json:"taskId"`
	Date       string  `json:"date"`
	Hours      float64 `json:"hours"`
	Note       string  `json:"note"`
}

func (h *Handler) buildTime(ctx context.Context, in *timeInput, excludeID string) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.ProjectID, in.ResourceID, in.TaskID, in.Date, in.Note = t(in.ProjectID), t(in.ResourceID), t(in.TaskID), t(in.Date), t(in.Note)
	p, msg, err := h.pmLoadProject(ctx, in.ProjectID)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	switch {
	case strField(p, "status") != "active":
		return nil, "timesheet dicatat saat proyek aktif", nil
	case badID(in.ResourceID):
		return nil, "pilih sumber daya", nil
	case !okDate(in.Date) || in.Date > ymd(todayWIB()) || in.Date < strField(p, "startDate"):
		return nil, "tanggal tidak valid: tidak di masa depan dan tidak sebelum proyek dimulai", nil
	case badNumber(in.Hours) || in.Hours <= 0 || in.Hours > 24:
		return nil, "jam kerja harus lebih dari 0 dan maksimal 24 per catatan", nil
	case len(in.Note) > 300:
		return nil, "catatan maksimal 300 karakter", nil
	}
	rs, err := h.FS.Collection(colPmResources).Doc(in.ResourceID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "sumber daya tidak ditemukan", nil
		}
		return nil, "", err
	}
	taskName := ""
	if in.TaskID != "" {
		if badID(in.TaskID) {
			return nil, "task tidak valid", nil
		}
		ts, err := h.FS.Collection(colPmTasks).Doc(in.TaskID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "task tidak ditemukan", nil
			}
			return nil, "", err
		}
		if strField(ts.Data(), "projectId") != in.ProjectID {
			return nil, "task bukan milik proyek ini", nil
		}
		taskName = strField(ts.Data(), "wbsCode") + " " + strField(ts.Data(), "name")
	}
	same, err := h.docsWhere(ctx, colPmTime, "resourceId", in.ResourceID)
	if err != nil {
		return nil, "", err
	}
	day := in.Hours
	for _, e := range same {
		if strField(e, "id") != excludeID && strField(e, "date") == in.Date && strField(e, "status") != "rejected" {
			day += toFloat(e["hours"])
		}
	}
	if day > 24.001 {
		return nil, fmt.Sprintf("total jam sumber daya pada %s menjadi %.1f (melebihi 24 jam)", in.Date, day), nil
	}
	allocs, err := h.docsWhere(ctx, colPmAllocs, "resourceId", in.ResourceID)
	if err != nil {
		return nil, "", err
	}
	planned := false
	rate := toFloat(rs.Data()["costRate"])
	for _, a := range allocs {
		if strField(a, "projectId") == in.ProjectID && strField(a, "status") == "approved" && strField(a, "startDate") <= in.Date && strField(a, "endDate") >= in.Date {
			planned, rate = true, toFloat(a["costRate"])
		}
	}
	return map[string]any{
		"projectId": in.ProjectID, "projectNumber": strField(p, "projectNumber"), "projectName": strField(p, "name"), "resourceId": in.ResourceID, "resourceName": strField(rs.Data(), "name"),
		"taskId": in.TaskID, "taskName": taskName, "date": in.Date, "hours": in.Hours, "note": in.Note, "planned": planned, "costRate": rate,
	}, "", nil
}

// ListTimesheets: GET /api/pm/timesheets?projectId=&resourceId=&status=
func (h *Handler) ListTimesheets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	pid, rid, st := q.Get("projectId"), q.Get("resourceId"), q.Get("status")
	list, err := h.listDocs(r.Context(), colPmTime)
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		if (pid == "" || strField(e, "projectId") == pid) && (rid == "" || strField(e, "resourceId") == rid) && (st == "" || strField(e, "status") == st) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strField(out[i], "date") > strField(out[j], "date") })
	writeJSON(w, http.StatusOK, out)
}

// CreateTimesheet: POST /api/pm/timesheets — status submitted.
func (h *Handler) CreateTimesheet(w http.ResponseWriter, r *http.Request) {
	var in timeInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildTime(r.Context(), &in, "")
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
	d["status"], d["cost"] = "submitted", 0.0
	d["history"] = []any{histEntry(u, name, "create", "", "submitted", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.FS.Collection(colPmTime).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateTimesheet: PUT /api/pm/timesheets/{id} — submitted/rejected, oleh pembuat atau Manager.
func (h *Handler) UpdateTimesheet(w http.ResponseWriter, r *http.Request) {
	var in timeInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colPmTime, "timesheet tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	if st := strField(old, "status"); st != "submitted" && st != "rejected" {
		writeError(w, http.StatusConflict, "timesheet berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	if strField(old, "createdBy") != u.UID && !isMgrUp(u) {
		writeError(w, http.StatusForbidden, "hanya pembuat timesheet atau Manager/Admin yang dapat mengubah")
		return
	}
	in.ProjectID = strField(old, "projectId")
	d, msg, err := h.buildTime(r.Context(), &in, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	ups := make([]firestore.Update, 0, len(d)+3)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "status", Value: "submitted"}, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", strField(old, "status"), "submitted", ""))}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{"submitted", "rejected"}, ups); writeTxError(w, err, "timesheet tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteTimesheet: DELETE /api/pm/timesheets/{id} — submitted/rejected, oleh pembuat atau Manager.
func (h *Handler) DeleteTimesheet(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPmTime, "timesheet tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	if st := strField(d, "status"); st != "submitted" && st != "rejected" {
		writeError(w, http.StatusConflict, "timesheet yang sudah disetujui tidak dapat dihapus")
		return
	}
	if strField(d, "createdBy") != u.UID && !isMgrUp(u) {
		writeError(w, http.StatusForbidden, "hanya pembuat timesheet atau Manager/Admin yang dapat menghapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ApproveTimesheet: POST /api/pm/timesheets/{id}/approve (Manager/Admin) — biaya = jam x tarif.
func (h *Handler) ApproveTimesheet(w http.ResponseWriter, r *http.Request) {
	if _, ok := noteFromBody(w, r, false); !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPmTime, "timesheet tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	if strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
		writeError(w, http.StatusForbidden, "timesheet tidak dapat disetujui oleh pembuatnya sendiri")
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	cost := fmtMoney2(toFloat(d["hours"]) * toFloat(d["costRate"]))
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "approved"}, {Path: "cost", Value: cost}, {Path: "approvedBy", Value: name}, {Path: "approvedAt", Value: now},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "approve", strField(d, "status"), "approved", ""))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"submitted"}, ups); writeTxError(w, err, "timesheet tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// RejectTimesheet: POST /api/pm/timesheets/{id}/reject {note} (Manager/Admin)
func (h *Handler) RejectTimesheet(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colPmTime, "timesheet tidak ditemukan", []string{"submitted"}, "rejected", "reject", true, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// Utilization: GET /api/pm/resources/utilization?from=&to=&projectId= — rencana vs aktual dan utilisasi.
func (h *Handler) Utilization(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	today := ymd(todayWIB())
	from, to, pid := q.Get("from"), q.Get("to"), q.Get("projectId")
	if from == "" {
		from = today[:7] + "-01"
	}
	if to == "" {
		to = today
	}
	if !okDate(from) || !okDate(to) || to < from || daysIncl(from, to) > 400 {
		writeError(w, http.StatusBadRequest, "periode tidak valid (YYYY-MM-DD, maks 400 hari)")
		return
	}
	resources, err := h.listDocs(r.Context(), colPmResources)
	if err != nil {
		serverError(w, err)
		return
	}
	allocs, err := h.listDocs(r.Context(), colPmAllocs)
	if err != nil {
		serverError(w, err)
		return
	}
	times, err := h.listDocs(r.Context(), colPmTime)
	if err != nil {
		serverError(w, err)
		return
	}
	type agg struct{ planned, actual, cost float64 }
	byRes := map[string]*agg{}
	byProj := map[string]map[string]float64{}
	get := func(id string) *agg {
		if byRes[id] == nil {
			byRes[id] = &agg{}
		}
		return byRes[id]
	}
	for _, a := range allocs {
		if strField(a, "status") != "approved" || (pid != "" && strField(a, "projectId") != pid) || strField(a, "endDate") < from || strField(a, "startDate") > to {
			continue
		}
		eachWorkday(maxStr(strField(a, "startDate"), from), minStr(strField(a, "endDate"), to), func(string) { get(strField(a, "resourceId")).planned += toFloat(a["hoursPerDay"]) })
	}
	for _, e := range times {
		if strField(e, "status") != "approved" || (pid != "" && strField(e, "projectId") != pid) || strField(e, "date") < from || strField(e, "date") > to {
			continue
		}
		g := get(strField(e, "resourceId"))
		g.actual += toFloat(e["hours"])
		g.cost += toFloat(e["cost"])
		if byProj[strField(e, "resourceId")] == nil {
			byProj[strField(e, "resourceId")] = map[string]float64{}
		}
		byProj[strField(e, "resourceId")][strField(e, "projectName")] += toFloat(e["hours"])
	}
	rows := []map[string]any{}
	var tCap, tPlan, tAct, tCost float64
	for _, res := range resources {
		id := strField(res, "id")
		a := byRes[id]
		if a == nil && res["active"] == false {
			continue
		}
		if a == nil {
			a = &agg{}
		}
		leave, err := h.leaveDays(r.Context(), strField(res, "employeeId"), from, to)
		if err != nil {
			serverError(w, err)
			return
		}
		var capH float64
		eachWorkday(from, to, func(d string) {
			if !leave[d] {
				capH += toFloat(res["capacityHoursPerDay"])
			}
		})
		if pid != "" && a.planned == 0 && a.actual == 0 {
			continue
		}
		util, acc := 0.0, 0.0
		if capH > 0 {
			util = fmtMoney2(a.actual / capH * 100)
		}
		if a.planned > 0 {
			acc = fmtMoney2(a.actual / a.planned * 100)
		}
		tCap, tPlan, tAct, tCost = tCap+capH, tPlan+a.planned, tAct+a.actual, tCost+a.cost
		rows = append(rows, map[string]any{
			"id": id, "name": strField(res, "name"), "type": strField(res, "type"), "capacityHours": fmtMoney2(capH), "plannedHours": fmtMoney2(a.planned), "actualHours": fmtMoney2(a.actual),
			"actualCost": fmtMoney2(a.cost), "utilizationPct": util, "planVsActualPct": acc, "byProject": byProj[id],
		})
	}
	sort.Slice(rows, func(i, j int) bool { return toFloat(rows[i]["utilizationPct"]) > toFloat(rows[j]["utilizationPct"]) })
	totalUtil := 0.0
	if tCap > 0 {
		totalUtil = fmtMoney2(tAct / tCap * 100)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "rows": rows,
		"totals": map[string]any{"capacityHours": fmtMoney2(tCap), "plannedHours": fmtMoney2(tPlan), "actualHours": fmtMoney2(tAct), "actualCost": fmtMoney2(tCost), "utilizationPct": totalUtil},
	})
}
