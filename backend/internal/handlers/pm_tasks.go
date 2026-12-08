package handlers

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 9.2 Task & Milestone Management.
// Task (hasil WBS): PIC, durasi, estimasi jam, prioritas, dependensi finish-to-start, progres dilaporkan PIC dan DIVERIFIKASI Manager (bukti wajib untuk 100%).
// Status: todo -> in_progress <-> blocked -> review -> done (setelah verifikasi). Milestone: kriteria penerimaan; tercapai bila semua kriteria terpenuhi dan task terkait selesai.

var taskPriorities = []string{"low", "normal", "high", "critical"}

type taskInput struct {
	ProjectID     string   `json:"projectId"`
	WBSCode       string   `json:"wbsCode"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	ParentID      string   `json:"parentId"`
	PicName       string   `json:"picName"`
	ResourceID    string   `json:"resourceId"`
	StartDate     string   `json:"startDate"`
	EndDate       string   `json:"endDate"`
	EstimateHours float64  `json:"estimateHours"`
	Priority      string   `json:"priority"`
	Predecessors  []string `json:"predecessors"`
	MilestoneID   string   `json:"milestoneId"`
	Deliverable   string   `json:"deliverable"`
}

func (h *Handler) buildTask(ctx context.Context, in *taskInput, excludeID string) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.ProjectID, in.WBSCode, in.Name, in.Description, in.ParentID, in.PicName = t(in.ProjectID), t(in.WBSCode), t(in.Name), t(in.Description), t(in.ParentID), t(in.PicName)
	in.ResourceID, in.StartDate, in.EndDate, in.Priority, in.MilestoneID, in.Deliverable = t(in.ResourceID), t(in.StartDate), t(in.EndDate), t(in.Priority), t(in.MilestoneID), t(in.Deliverable)
	if in.Priority == "" {
		in.Priority = "normal"
	}
	p, msg, err := h.pmLoadProject(ctx, in.ProjectID)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	switch {
	case !pmWorkable(p):
		return nil, "task dibuat saat proyek dalam fase perencanaan/aktif (status: " + strField(p, "status") + ")", nil
	case in.WBSCode == "" || len(in.WBSCode) > 40 || strings.Trim(in.WBSCode, "0123456789.") != "":
		return nil, "kode WBS wajib berupa angka bertitik, mis. 1.2.3", nil
	case in.Name == "" || len(in.Name) > 200 || len(in.Description) > 2000 || len(in.Deliverable) > 300:
		return nil, "nama task wajib (maks 200); deskripsi maks 2000; deliverable maks 300 karakter", nil
	case !okDate(in.StartDate) || !okDate(in.EndDate) || in.EndDate < in.StartDate:
		return nil, "jadwal task tidak valid (YYYY-MM-DD; selesai tidak boleh sebelum mulai)", nil
	case in.StartDate < strField(p, "startDate") || in.EndDate > strField(p, "endDate"):
		return nil, "jadwal task harus berada dalam jadwal proyek (" + strField(p, "startDate") + " s.d. " + strField(p, "endDate") + ")", nil
	case badNumber(in.EstimateHours) || in.EstimateHours < 0 || in.EstimateHours > 100000:
		return nil, "estimasi jam tidak valid", nil
	case !inStrs(taskPriorities, in.Priority):
		return nil, "prioritas harus low, normal, high, atau critical", nil
	case len(in.Predecessors) > 20:
		return nil, "maksimal 20 predecessor", nil
	case len(in.PicName) > 100:
		return nil, "nama PIC maksimal 100 karakter", nil
	}
	tasks, err := h.docsWhere(ctx, colPmTasks, "projectId", in.ProjectID)
	if err != nil {
		return nil, "", err
	}
	byID := map[string]map[string]any{}
	for _, tk := range tasks {
		byID[strField(tk, "id")] = tk
		if strField(tk, "id") != excludeID && strField(tk, "wbsCode") == in.WBSCode {
			return nil, "kode WBS " + in.WBSCode + " sudah dipakai task \"" + strField(tk, "name") + "\"", nil
		}
	}
	if in.ParentID != "" {
		if in.ParentID == excludeID || byID[in.ParentID] == nil {
			return nil, "task induk tidak valid", nil
		}
		for cur, n := in.ParentID, 0; cur != "" && n < 100; n++ {
			if cur == excludeID && excludeID != "" {
				return nil, "task induk membentuk siklus", nil
			}
			cur = strField(byID[cur], "parentId")
		}
	}
	preds := []any{}
	seen := map[string]bool{}
	for _, pid := range in.Predecessors {
		pid = t(pid)
		if pid == "" || seen[pid] {
			continue
		}
		seen[pid] = true
		pt := byID[pid]
		if pt == nil || pid == excludeID {
			return nil, "predecessor tidak valid", nil
		}
		if in.StartDate <= strField(pt, "endDate") {
			return nil, "task harus mulai setelah predecessor \"" + strField(pt, "name") + "\" selesai (" + strField(pt, "endDate") + ")", nil
		}
		preds = append(preds, pid)
	}
	if excludeID != "" {
		// siklus dependensi: telusuri predecessor dari predecessor baru
		visited := map[string]bool{}
		var walk func(id string) bool
		walk = func(id string) bool {
			if id == excludeID {
				return true
			}
			if visited[id] {
				return false
			}
			visited[id] = true
			for _, x := range anyListStr(byID[id]["predecessors"]) {
				if walk(x) {
					return true
				}
			}
			return false
		}
		for _, pid := range preds {
			if walk(pid.(string)) {
				return nil, "dependensi membentuk siklus", nil
			}
		}
		// task yang bergantung pada task ini harus tetap mulai setelah selesainya
		for _, tk := range tasks {
			for _, x := range anyListStr(tk["predecessors"]) {
				if x == excludeID && strField(tk, "startDate") <= in.EndDate {
					return nil, "task turunan \"" + strField(tk, "name") + "\" mulai " + strField(tk, "startDate") + " dan harus setelah task ini selesai", nil
				}
			}
		}
	}
	msName := ""
	if in.MilestoneID != "" {
		if badID(in.MilestoneID) {
			return nil, "milestone tidak valid", nil
		}
		ms, err := h.FS.Collection(colPmMilestones).Doc(in.MilestoneID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "milestone tidak ditemukan", nil
			}
			return nil, "", err
		}
		if strField(ms.Data(), "projectId") != in.ProjectID {
			return nil, "milestone bukan milik proyek ini", nil
		}
		msName = strField(ms.Data(), "name")
	}
	if in.ResourceID != "" {
		if badID(in.ResourceID) {
			return nil, "sumber daya tidak valid", nil
		}
		rs, err := h.FS.Collection(colPmResources).Doc(in.ResourceID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "sumber daya tidak ditemukan", nil
			}
			return nil, "", err
		}
		if in.PicName == "" {
			in.PicName = strField(rs.Data(), "name")
		}
	}
	if in.PicName == "" {
		return nil, "PIC wajib diisi", nil
	}
	return map[string]any{
		"projectId": in.ProjectID, "wbsCode": in.WBSCode, "name": in.Name, "description": in.Description, "parentId": in.ParentID, "picName": in.PicName, "resourceId": in.ResourceID,
		"startDate": in.StartDate, "endDate": in.EndDate, "estimateHours": in.EstimateHours, "priority": in.Priority, "predecessors": preds, "milestoneId": in.MilestoneID,
		"milestoneName": msName, "deliverable": in.Deliverable, "durationDays": int64(daysIncl(in.StartDate, in.EndDate)),
	}, "", nil
}

func anyListStr(v any) []string {
	out := []string{}
	if l, ok := v.([]any); ok {
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// decorateTask menambahkan informasi terhitung: keterlambatan dan predecessor yang menghambat.
func decorateTask(t map[string]any, byID map[string]map[string]any, today string) {
	done := strField(t, "status") == "done"
	late := !done && strField(t, "endDate") < today
	t["late"] = late
	t["daysLate"] = int64(0)
	if late {
		t["daysLate"] = int64(daysBetween(strField(t, "endDate"), today))
	}
	blocking := []any{}
	if !done && strField(t, "status") == "todo" && strField(t, "startDate") <= today {
		for _, pid := range anyListStr(t["predecessors"]) {
			if pt := byID[pid]; pt != nil && strField(pt, "status") != "done" {
				blocking = append(blocking, strField(pt, "wbsCode")+" "+strField(pt, "name"))
			}
		}
	}
	t["waitingFor"] = blocking
}

// ListTasks: GET /api/pm/tasks?projectId=
func (h *Handler) ListTasks(w http.ResponseWriter, r *http.Request) {
	pid := r.URL.Query().Get("projectId")
	var list []map[string]any
	var err error
	if pid != "" {
		list, err = h.docsWhere(r.Context(), colPmTasks, "projectId", pid)
	} else {
		list, err = h.listDocs(r.Context(), colPmTasks)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	byID := map[string]map[string]any{}
	for _, t := range list {
		byID[strField(t, "id")] = t
	}
	today := ymd(todayWIB())
	for _, t := range list {
		decorateTask(t, byID, today)
	}
	sortByWBS(list)
	writeJSON(w, http.StatusOK, list)
}

// CreateTask: POST /api/pm/tasks
func (h *Handler) CreateTask(w http.ResponseWriter, r *http.Request) {
	var in taskInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildTask(r.Context(), &in, "")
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
	d["status"], d["reportedPct"], d["verifiedPct"], d["evidence"], d["blocker"] = "todo", 0.0, 0.0, "", ""
	d["history"] = []any{histEntry(u, name, "create", "", "todo", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.FS.Collection(colPmTasks).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateTask: PUT /api/pm/tasks/{id} — task yang sudah done tidak dapat diubah.
func (h *Handler) UpdateTask(w http.ResponseWriter, r *http.Request) {
	var in taskInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colPmTasks, "task tidak ditemukan")
	if !ok {
		return
	}
	if strField(old, "status") == "done" {
		writeError(w, http.StatusConflict, "task yang sudah selesai terverifikasi tidak dapat diubah")
		return
	}
	in.ProjectID = strField(old, "projectId")
	d, msg, err := h.buildTask(r.Context(), &in, ref.ID)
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
	st := strField(old, "status")
	note := ""
	if strField(old, "endDate") != strField(d, "endDate") {
		note = "jadwal selesai " + strField(old, "endDate") + " → " + strField(d, "endDate")
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, note))}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteTask: DELETE /api/pm/tasks/{id} — todo, tanpa turunan/dependen, dan belum masuk baseline.
func (h *Handler) DeleteTask(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPmTasks, "task tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "todo" || d["baseline"] != nil {
		writeError(w, http.StatusConflict, "hanya task todo yang belum masuk baseline yang dapat dihapus")
		return
	}
	all, err := h.docsWhere(r.Context(), colPmTasks, "projectId", strField(d, "projectId"))
	if err != nil {
		serverError(w, err)
		return
	}
	for _, t := range all {
		if strField(t, "parentId") == ref.ID {
			writeError(w, http.StatusConflict, "task memiliki sub-task")
			return
		}
		for _, p := range anyListStr(t["predecessors"]) {
			if p == ref.ID {
				writeError(w, http.StatusConflict, "task menjadi predecessor \""+strField(t, "name")+"\"")
				return
			}
		}
	}
	for _, col := range []string{colPmAllocs, colPmTime} {
		l, err := h.docsWhere(r.Context(), col, "taskId", ref.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		if len(l) > 0 {
			writeError(w, http.StatusConflict, "task sudah dipakai pada alokasi/timesheet")
			return
		}
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ReportTaskProgress: POST /api/pm/tasks/{id}/progress {status, reportedPct, evidence, blocker, note} — oleh PIC.
func (h *Handler) ReportTaskProgress(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status      string  `json:"status"`
		ReportedPct float64 `json:"reportedPct"`
		Evidence    string  `json:"evidence"`
		Blocker     string  `json:"blocker"`
		Note        string  `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Status, in.Evidence, in.Blocker, in.Note = strings.TrimSpace(in.Status), strings.TrimSpace(in.Evidence), strings.TrimSpace(in.Blocker), strings.TrimSpace(in.Note)
	switch {
	case !inStrs([]string{"in_progress", "blocked", "review"}, in.Status):
		writeError(w, http.StatusBadRequest, "status harus in_progress, blocked, atau review (verifikasi Manager)")
		return
	case badNumber(in.ReportedPct) || in.ReportedPct < 0 || in.ReportedPct > 100:
		writeError(w, http.StatusBadRequest, "progres harus 0-100%")
		return
	case len(in.Evidence) > 1000 || len(in.Blocker) > 500 || len(in.Note) > 500:
		writeError(w, http.StatusBadRequest, "bukti maks 1000; hambatan dan catatan maks 500 karakter")
		return
	case in.Status == "blocked" && in.Blocker == "":
		writeError(w, http.StatusBadRequest, "uraikan hambatan pada status blocked")
		return
	case in.Status == "review" && in.Evidence == "":
		writeError(w, http.StatusBadRequest, "lampirkan bukti/deliverable (referensi) untuk diverifikasi")
		return
	}
	if in.Status == "review" {
		in.ReportedPct = 100
	}
	ref, d, ok := h.loadDoc(w, r, colPmTasks, "task tidak ditemukan")
	if !ok {
		return
	}
	p, msg, err := h.pmLoadProject(r.Context(), strField(d, "projectId"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" || strField(p, "status") != "active" {
		writeError(w, http.StatusConflict, "progres dilaporkan saat proyek aktif (baseline ditetapkan)")
		return
	}
	st := strField(d, "status")
	if st == "done" || st == "review" {
		writeError(w, http.StatusConflict, "task berstatus \""+st+"\" tidak dapat diperbarui (menunggu verifikasi atau sudah selesai)")
		return
	}
	if st == "todo" {
		all, err := h.docsWhere(r.Context(), colPmTasks, "projectId", strField(d, "projectId"))
		if err != nil {
			serverError(w, err)
			return
		}
		byID := map[string]map[string]any{}
		for _, t := range all {
			byID[strField(t, "id")] = t
		}
		for _, pid := range anyListStr(d["predecessors"]) {
			if pt := byID[pid]; pt != nil && strField(pt, "status") != "done" {
				writeError(w, http.StatusConflict, "predecessor \""+strField(pt, "name")+"\" belum selesai")
				return
			}
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: in.Status}, {Path: "reportedPct", Value: in.ReportedPct}, {Path: "evidence", Value: in.Evidence}, {Path: "blocker", Value: in.Blocker},
		{Path: "lastReportAt", Value: now}, {Path: "lastReportBy", Value: name},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "progress", st, in.Status, fmt.Sprintf("%.0f%% %s", in.ReportedPct, firstNonEmpty(in.Blocker, in.Note))))}, {Path: "updatedAt", Value: now},
	}
	if in.Status != "blocked" {
		ups[3] = firestore.Update{Path: "blocker", Value: ""}
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "task tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// VerifyTask: POST /api/pm/tasks/{id}/verify {approve, verifiedPct, note} (Manager/Admin) — validasi progres berdasarkan bukti.
func (h *Handler) VerifyTask(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Approve     bool     `json:"approve"`
		VerifiedPct *float64 `json:"verifiedPct"`
		Note        string   `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 500 || (!in.Approve && in.Note == "") || (in.VerifiedPct != nil && (badNumber(*in.VerifiedPct) || *in.VerifiedPct < 0 || *in.VerifiedPct > 100)) {
		writeError(w, http.StatusBadRequest, "progres terverifikasi 0-100%; catatan maks 500 karakter dan wajib saat menolak")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPmTasks, "task tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st == "done" || st == "todo" {
		writeError(w, http.StatusConflict, "task berstatus \""+st+"\" tidak dapat diverifikasi")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	to, ver := "in_progress", toFloat(d["verifiedPct"])
	if in.Approve {
		ver = toFloat(d["reportedPct"])
		if in.VerifiedPct != nil {
			ver = *in.VerifiedPct
		}
		if ver > toFloat(d["reportedPct"]) {
			writeError(w, http.StatusBadRequest, "progres terverifikasi tidak boleh melebihi progres yang dilaporkan PIC")
			return
		}
		if ver >= 100 {
			if strField(d, "evidence") == "" {
				writeError(w, http.StatusConflict, "bukti/deliverable belum dilampirkan; tidak dapat memverifikasi 100%")
				return
			}
			to = "done"
		}
	}
	ups := []firestore.Update{
		{Path: "status", Value: to}, {Path: "verifiedPct", Value: ver}, {Path: "verifiedBy", Value: name}, {Path: "verifiedAt", Value: now}, {Path: "verifyNote", Value: in.Note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, map[bool]string{true: "verify", false: "reject"}[in.Approve], st, to, fmt.Sprintf("%.0f%% %s", ver, in.Note)))}, {Path: "updatedAt", Value: now},
	}
	if to == "done" {
		ups = append(ups, firestore.Update{Path: "doneDate", Value: ymd(todayWIB())})
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "task tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* -------------------------------- milestone -------------------------------- */

type milestoneInput struct {
	ProjectID     string   `json:"projectId"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	DueDate       string   `json:"dueDate"`
	Criteria      []string `json:"criteria"`
	BillingAmount float64  `json:"billingAmount"`
}

func (h *Handler) buildMilestone(ctx context.Context, in *milestoneInput) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.ProjectID, in.Name, in.Description, in.DueDate = t(in.ProjectID), t(in.Name), t(in.Description), t(in.DueDate)
	p, msg, err := h.pmLoadProject(ctx, in.ProjectID)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	crit := []any{}
	for _, c := range in.Criteria {
		if c = t(c); c != "" {
			if len(c) > 300 {
				return nil, "kriteria penerimaan maksimal 300 karakter", nil
			}
			crit = append(crit, map[string]any{"text": c, "met": false})
		}
	}
	switch {
	case !pmWorkable(p):
		return nil, "milestone dibuat saat proyek dalam fase perencanaan/aktif", nil
	case in.Name == "" || len(in.Name) > 200 || len(in.Description) > 1000:
		return nil, "nama milestone wajib (maks 200); deskripsi maks 1000 karakter", nil
	case !okDate(in.DueDate) || in.DueDate < strField(p, "startDate") || in.DueDate > strField(p, "endDate"):
		return nil, "tenggat harus berada dalam jadwal proyek", nil
	case len(crit) == 0 || len(crit) > 20:
		return nil, "isi 1-20 kriteria penerimaan", nil
	case !validMoney(in.BillingAmount):
		return nil, "nilai penagihan tidak valid", nil
	}
	return map[string]any{
		"projectId": in.ProjectID, "name": in.Name, "description": in.Description, "dueDate": in.DueDate, "criteria": crit, "billingAmount": in.BillingAmount,
	}, "", nil
}

// ListMilestones: GET /api/pm/milestones?projectId= — dengan jumlah task terkait dan peringatan tenggat.
func (h *Handler) ListMilestones(w http.ResponseWriter, r *http.Request) {
	pid := r.URL.Query().Get("projectId")
	var list, tasks []map[string]any
	var err error
	if pid != "" {
		list, err = h.docsWhere(r.Context(), colPmMilestones, "projectId", pid)
	} else {
		list, err = h.listDocs(r.Context(), colPmMilestones)
	}
	if err == nil {
		if pid != "" {
			tasks, err = h.docsWhere(r.Context(), colPmTasks, "projectId", pid)
		} else {
			tasks, err = h.listDocs(r.Context(), colPmTasks)
		}
	}
	if err != nil {
		serverError(w, err)
		return
	}
	s, err := h.loadPmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	soon := addDays(today, s.DeadlineWarnDays)
	for _, m := range list {
		var n, done int64
		for _, t := range tasks {
			if strField(t, "milestoneId") == strField(m, "id") {
				n++
				if strField(t, "status") == "done" {
					done++
				}
			}
		}
		ach := strField(m, "status") == "achieved"
		m["taskCount"], m["taskDone"] = n, done
		m["overdue"] = !ach && strField(m, "dueDate") < today
		m["dueSoon"] = !ach && strField(m, "dueDate") >= today && strField(m, "dueDate") <= soon
	}
	sortByTimeAsc(list, "dueDate")
	writeJSON(w, http.StatusOK, list)
}

func sortByTimeAsc(list []map[string]any, field string) {
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && strField(list[j], field) < strField(list[j-1], field); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

// CreateMilestone: POST /api/pm/milestones
func (h *Handler) CreateMilestone(w http.ResponseWriter, r *http.Request) {
	var in milestoneInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildMilestone(r.Context(), &in)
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
	d["status"] = "pending"
	d["history"] = []any{histEntry(u, name, "create", "", "pending", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.FS.Collection(colPmMilestones).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateMilestone: PUT /api/pm/milestones/{id} — selama belum tercapai. Kriteria yang berubah mengulang status terpenuhi.
func (h *Handler) UpdateMilestone(w http.ResponseWriter, r *http.Request) {
	var in milestoneInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colPmMilestones, "milestone tidak ditemukan")
	if !ok {
		return
	}
	if strField(old, "status") == "achieved" {
		writeError(w, http.StatusConflict, "milestone yang sudah tercapai tidak dapat diubah")
		return
	}
	in.ProjectID = strField(old, "projectId")
	d, msg, err := h.buildMilestone(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// pertahankan status terpenuhi pada kriteria yang teksnya tidak berubah
	metBefore := map[string]bool{}
	for _, c := range anyList(old["criteria"]) {
		metBefore[strField(c, "text")] = c["met"] == true
	}
	for _, c := range d["criteria"].([]any) {
		cm := c.(map[string]any)
		cm["met"] = metBefore[strField(cm, "text")]
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", "pending", "pending", ""))}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteMilestone: DELETE /api/pm/milestones/{id} — pending tanpa task terkait.
func (h *Handler) DeleteMilestone(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPmMilestones, "milestone tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "pending" {
		writeError(w, http.StatusConflict, "milestone yang sudah tercapai tidak dapat dihapus")
		return
	}
	tasks, err := h.docsWhere(r.Context(), colPmTasks, "milestoneId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(tasks) > 0 {
		writeError(w, http.StatusConflict, "milestone masih dikaitkan dengan task")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetMilestoneCriterion: POST /api/pm/milestones/{id}/criteria {index, met} (Manager/Admin) — verifikasi kriteria penerimaan.
func (h *Handler) SetMilestoneCriterion(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Index int  `json:"index"`
		Met   bool `json:"met"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPmMilestones, "milestone tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "pending" {
		writeError(w, http.StatusConflict, "milestone sudah tercapai")
		return
	}
	crit := anyList(d["criteria"])
	if in.Index < 0 || in.Index >= len(crit) {
		writeError(w, http.StatusBadRequest, "kriteria tidak ditemukan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	crit[in.Index]["met"], crit[in.Index]["by"], crit[in.Index]["at"] = in.Met, name, time.Now()
	if _, err := ref.Update(r.Context(), []firestore.Update{{Path: "criteria", Value: toAnyList(crit)}, {Path: "updatedAt", Value: time.Now()}}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// AchieveMilestone: POST /api/pm/milestones/{id}/achieve {note} (Manager/Admin)
func (h *Handler) AchieveMilestone(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, false)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPmMilestones, "milestone tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "pending" {
		writeError(w, http.StatusConflict, "milestone sudah tercapai")
		return
	}
	for _, c := range anyList(d["criteria"]) {
		if c["met"] != true {
			writeError(w, http.StatusConflict, "kriteria penerimaan belum seluruhnya terpenuhi: "+strField(c, "text"))
			return
		}
	}
	tasks, err := h.docsWhere(r.Context(), colPmTasks, "milestoneId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, t := range tasks {
		if strField(t, "status") != "done" {
			writeError(w, http.StatusConflict, "task terkait belum selesai: "+strField(t, "wbsCode")+" "+strField(t, "name"))
			return
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "achieved"}, {Path: "achievedDate", Value: ymd(todayWIB())}, {Path: "achievedBy", Value: name},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "achieve", "pending", "achieved", note))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"pending"}, ups); writeTxError(w, err, "milestone tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
