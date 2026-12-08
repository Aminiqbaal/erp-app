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

// 9.6 Progress Monitoring: progres terverifikasi vs baseline jadwal (SPI), keterlambatan, milestone, issue/risk log, laporan status.
// 9.7 Project Profitability: pendapatan (percent complete / milestone / invoiced), biaya aktual per kategori, margin, dan proyeksi profit akhir.

var issueTypes = []string{"issue", "risk", "action"}
var issueSeverities = []string{"low", "medium", "high", "critical"}
var issueStatuses = []string{"open", "mitigating", "resolved", "closed"}

type issueInput struct {
	ProjectID   string `json:"projectId"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Severity    string `json:"severity"`
	Probability int    `json:"probability"`
	Impact      int    `json:"impact"`
	OwnerName   string `json:"ownerName"`
	DueDate     string `json:"dueDate"`
	Response    string `json:"response"`
	TaskID      string `json:"taskId"`
}

func (h *Handler) buildIssue(ctx context.Context, in *issueInput) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.ProjectID, in.Type, in.Title, in.Description, in.Severity, in.OwnerName, in.DueDate, in.Response, in.TaskID = t(in.ProjectID), t(in.Type), t(in.Title), t(in.Description), t(in.Severity), t(in.OwnerName), t(in.DueDate), t(in.Response), t(in.TaskID)
	p, msg, err := h.pmLoadProject(ctx, in.ProjectID)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	score := 0
	if in.Type == "risk" {
		if in.Probability < 1 || in.Probability > 5 || in.Impact < 1 || in.Impact > 5 {
			return nil, "risiko: probabilitas dan dampak harus 1-5", nil
		}
		score = in.Probability * in.Impact
		switch {
		case score >= 15:
			in.Severity = "critical"
		case score >= 10:
			in.Severity = "high"
		case score >= 5:
			in.Severity = "medium"
		default:
			in.Severity = "low"
		}
	}
	switch {
	case !inStrs([]string{"planning", "plan_review", "active"}, strField(p, "status")):
		return nil, "issue/risk dicatat saat proyek dalam fase perencanaan/aktif", nil
	case !inStrs(issueTypes, in.Type):
		return nil, "jenis harus issue, risk, atau action", nil
	case !inStrs(issueSeverities, in.Severity):
		return nil, "tingkat keparahan harus low, medium, high, atau critical", nil
	case in.Title == "" || len(in.Title) > 200 || len(in.Description) > 2000 || len(in.Response) > 2000:
		return nil, "judul wajib (maks 200); uraian dan rencana tindakan maks 2000 karakter", nil
	case len(in.OwnerName) > 100 || (in.DueDate != "" && !okDate(in.DueDate)):
		return nil, "PIC maks 100 karakter; tenggat YYYY-MM-DD", nil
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
	return map[string]any{
		"projectId": in.ProjectID, "projectNumber": strField(p, "projectNumber"), "projectName": strField(p, "name"), "type": in.Type, "title": in.Title, "description": in.Description,
		"severity": in.Severity, "probability": int64(in.Probability), "impact": int64(in.Impact), "score": int64(score), "ownerName": in.OwnerName, "dueDate": in.DueDate,
		"response": in.Response, "taskId": in.TaskID, "taskName": taskName,
	}, "", nil
}

// ListIssues: GET /api/pm/issues?projectId=&status=&type=
func (h *Handler) ListIssues(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	pid, st, tp := q.Get("projectId"), q.Get("status"), q.Get("type")
	list, err := h.listDocs(r.Context(), colPmIssues)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		if (pid != "" && strField(e, "projectId") != pid) || (st != "" && strField(e, "status") != st) || (tp != "" && strField(e, "type") != tp) {
			continue
		}
		e["overdue"] = inStrs([]string{"open", "mitigating"}, strField(e, "status")) && strField(e, "dueDate") != "" && strField(e, "dueDate") < today
		out = append(out, e)
	}
	rank := map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3}
	sort.SliceStable(out, func(i, j int) bool {
		oi, oj := inStrs([]string{"open", "mitigating"}, strField(out[i], "status")), inStrs([]string{"open", "mitigating"}, strField(out[j], "status"))
		if oi != oj {
			return oi
		}
		return rank[strField(out[i], "severity")] < rank[strField(out[j], "severity")]
	})
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) insertIssue(ctx context.Context, d map[string]any, u *middleware.User, name, source, key string) (*firestore.DocumentRef, error) {
	now := time.Now()
	d["status"], d["source"], d["sourceKey"] = "open", source, key
	if strField(d, "ownerName") == "" {
		d["ownerName"] = name
	}
	d["history"] = []any{histEntry(u, name, "create", "", "open", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.FS.Collection(colPmIssues).Add(ctx, d)
	return ref, err
}

// CreateIssue: POST /api/pm/issues
func (h *Handler) CreateIssue(w http.ResponseWriter, r *http.Request) {
	var in issueInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildIssue(r.Context(), &in)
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
	ref, err := h.insertIssue(r.Context(), d, u, name, "manual", "")
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateIssue: PUT /api/pm/issues/{id} — selama open/mitigating.
func (h *Handler) UpdateIssue(w http.ResponseWriter, r *http.Request) {
	var in issueInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colPmIssues, "issue tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "open" && st != "mitigating" {
		writeError(w, http.StatusConflict, "issue berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	in.ProjectID = strField(old, "projectId")
	d, msg, err := h.buildIssue(r.Context(), &in)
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
	if err := h.txUpdateIf(r.Context(), ref, []string{"open", "mitigating"}, ups); writeTxError(w, err, "issue tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SetIssueStatus: POST /api/pm/issues/{id}/status {status, note}
func (h *Handler) SetIssueStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Status, in.Note = strings.TrimSpace(in.Status), strings.TrimSpace(in.Note)
	if !inStrs(issueStatuses, in.Status) || len(in.Note) > 1000 || (inStrs([]string{"resolved", "closed"}, in.Status) && in.Note == "") {
		writeError(w, http.StatusBadRequest, "status tidak valid; catatan hasil wajib saat resolved/closed (maks 1000 karakter)")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPmIssues, "issue tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st == in.Status || st == "closed" {
		writeError(w, http.StatusConflict, "status tidak berubah atau issue sudah ditutup")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: in.Status}, {Path: "resolution", Value: in.Note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "status", st, in.Status, in.Note))}, {Path: "updatedAt", Value: now},
	}
	if inStrs([]string{"resolved", "closed"}, in.Status) {
		ups = append(ups, firestore.Update{Path: "resolvedDate", Value: ymd(todayWIB())})
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "issue tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteIssue: DELETE /api/pm/issues/{id} — open buatan manual.
func (h *Handler) DeleteIssue(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPmIssues, "issue tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "open" || strField(d, "source") != "manual" {
		writeError(w, http.StatusConflict, "hanya issue open yang dibuat manual yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ScanIssues: POST /api/pm/projects/{id}/issues/scan — mencatat keterlambatan, hambatan, dan pembengkakan biaya sebagai issue (tanpa duplikasi).
func (h *Handler) ScanIssues(w http.ResponseWriter, r *http.Request) {
	if _, ok := noteFromBody(w, r, false); !ok {
		return
	}
	p, msg, err := h.pmLoadProject(r.Context(), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusNotFound, msg)
		return
	}
	if strField(p, "status") != "active" {
		writeError(w, http.StatusConflict, "pemindaian dilakukan pada proyek aktif")
		return
	}
	s, err := h.loadPmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	c, err := h.pmCompute(r.Context(), p, s)
	if err != nil {
		serverError(w, err)
		return
	}
	existing, err := h.docsWhere(r.Context(), colPmIssues, "projectId", strField(p, "id"))
	if err != nil {
		serverError(w, err)
		return
	}
	openKeys := map[string]bool{}
	for _, e := range existing {
		if inStrs([]string{"open", "mitigating"}, strField(e, "status")) && strField(e, "sourceKey") != "" {
			openKeys[strField(e, "sourceKey")] = true
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	today := ymd(todayWIB())
	created := []string{}
	add := func(key, source, typ, title, desc, sev, owner, taskID string) error {
		if openKeys[key] {
			return nil
		}
		d := map[string]any{
			"projectId": strField(p, "id"), "projectNumber": strField(p, "projectNumber"), "projectName": strField(p, "name"), "type": typ, "title": title, "description": desc, "severity": sev,
			"probability": int64(0), "impact": int64(0), "score": int64(0), "ownerName": owner, "dueDate": "", "response": "", "taskId": taskID, "taskName": "",
		}
		if _, err := h.insertIssue(r.Context(), d, u, name, source, key); err != nil {
			return err
		}
		openKeys[key] = true
		created = append(created, title)
		return nil
	}
	for _, t := range c.Leaf {
		id, st := strField(t, "id"), strField(t, "status")
		label := strField(t, "wbsCode") + " " + strField(t, "name")
		if st != "done" && strField(t, "endDate") < today {
			days := daysBetween(strField(t, "endDate"), today)
			sev := "medium"
			if days > 14 {
				sev = "high"
			}
			if err := add("task-late:"+id, "schedule", "issue", fmt.Sprintf("Task terlambat %d hari: %s", days, label), "Tenggat "+strField(t, "endDate")+", progres terverifikasi "+fmt.Sprintf("%.0f%%", toFloat(t["verifiedPct"])), sev, strField(t, "picName"), id); err != nil {
				serverError(w, err)
				return
			}
		}
		if st == "blocked" {
			if err := add("task-blocked:"+id, "schedule", "issue", "Task terhambat: "+label, strField(t, "blocker"), "high", strField(t, "picName"), id); err != nil {
				serverError(w, err)
				return
			}
		}
	}
	for _, m := range c.Milestones {
		if strField(m, "status") != "achieved" && strField(m, "dueDate") < today {
			if err := add("ms-late:"+strField(m, "id"), "schedule", "issue", "Milestone melewati tenggat: "+strField(m, "name"), "Tenggat "+strField(m, "dueDate"), "high", strField(p, "pmName"), ""); err != nil {
				serverError(w, err)
				return
			}
		}
	}
	if c.BAC > 0 && (c.CPI > 0 && c.CPI < 0.85 || c.EAC > c.BAC) {
		if err := add("cost-overrun", "cost", "risk", "Risiko pembengkakan biaya", fmt.Sprintf("CPI %.2f; forecast biaya akhir %.0f vs anggaran %.0f", c.CPI, c.EAC, c.BAC), "high", strField(p, "pmName"), ""); err != nil {
			serverError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"created": int64(len(created)), "items": created})
}

/* --------------------------------- monitor --------------------------------- */

func worstRag(a, b string) string {
	rank := map[string]int{"green": 0, "amber": 1, "red": 2}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// monitorSummary: ringkasan jadwal untuk satu proyek.
func (h *Handler) monitorSummary(ctx context.Context, p map[string]any, c *pmCalc, s pmSettings) map[string]any {
	today := ymd(todayWIB())
	soon := addDays(today, s.DeadlineWarnDays)
	counts := map[string]int64{"todo": 0, "in_progress": 0, "blocked": 0, "review": 0, "done": 0}
	delayed := []map[string]any{}
	forecastEnd := ""
	awaiting := int64(0)
	for _, t := range c.Leaf {
		st := strField(t, "status")
		counts[st]++
		if st == "review" || (st != "done" && toFloat(t["reportedPct"]) > toFloat(t["verifiedPct"])) {
			awaiting++
		}
		if st == "done" {
			continue
		}
		end := strField(t, "endDate")
		if end < today {
			delayed = append(delayed, map[string]any{
				"id": strField(t, "id"), "wbsCode": strField(t, "wbsCode"), "name": strField(t, "name"), "picName": strField(t, "picName"), "endDate": end, "daysLate": int64(daysBetween(end, today)),
				"verifiedPct": toFloat(t["verifiedPct"]), "status": st, "blocker": strField(t, "blocker"),
			})
			end = today
		}
		if end > forecastEnd {
			forecastEnd = end
		}
	}
	sort.Slice(delayed, func(i, j int) bool { return toInt(delayed[i]["daysLate"]) > toInt(delayed[j]["daysLate"]) })
	slipDays := 0
	if forecastEnd != "" && forecastEnd > strField(p, "endDate") {
		slipDays = daysBetween(strField(p, "endDate"), forecastEnd)
	}
	var msAchieved, msTotal int64
	var upcoming []map[string]any
	for _, m := range c.Milestones {
		msTotal++
		if strField(m, "status") == "achieved" {
			msAchieved++
			continue
		}
		od := strField(m, "dueDate") < today
		if od || strField(m, "dueDate") <= soon {
			upcoming = append(upcoming, map[string]any{"id": strField(m, "id"), "name": strField(m, "name"), "dueDate": strField(m, "dueDate"), "overdue": od})
		}
	}
	sort.Slice(upcoming, func(i, j int) bool { return strField(upcoming[i], "dueDate") < strField(upcoming[j], "dueDate") })
	issues, _ := h.docsWhere(ctx, colPmIssues, "projectId", strField(p, "id"))
	var openIssues, critical int64
	for _, e := range issues {
		if inStrs([]string{"open", "mitigating"}, strField(e, "status")) {
			openIssues++
			if sv := strField(e, "severity"); sv == "critical" || sv == "high" {
				critical++
			}
		}
	}
	schedRag := ragOf(c.SPI)
	if slipDays > 14 {
		schedRag = "red"
	} else if slipDays > 0 {
		schedRag = worstRag(schedRag, "amber")
	}
	costRag := ragOf(c.CPI)
	return map[string]any{
		"progress": c.Progress, "planned": c.Planned, "spi": c.SPI, "cpi": c.CPI, "scheduleRag": schedRag, "costRag": costRag, "rag": worstRag(schedRag, costRag),
		"taskCounts": counts, "taskTotal": int64(len(c.Leaf)), "delayed": delayed, "delayedCount": int64(len(delayed)), "forecastEnd": forecastEnd, "slipDays": int64(slipDays),
		"milestonesAchieved": msAchieved, "milestonesTotal": msTotal, "upcomingMilestones": upcoming, "awaitingVerification": awaiting, "openIssues": openIssues, "highIssues": critical,
		"hasBaseline": c.HasBaseline, "bac": c.BAC, "actual": c.Actual, "eac": c.EAC,
	}
}

// Monitor: GET /api/pm/projects/{id}/monitor
func (h *Handler) Monitor(w http.ResponseWriter, r *http.Request) {
	p, msg, err := h.pmLoadProject(r.Context(), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusNotFound, msg)
		return
	}
	s, err := h.loadPmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	c, err := h.pmCompute(r.Context(), p, s)
	if err != nil {
		serverError(w, err)
		return
	}
	out := h.monitorSummary(r.Context(), p, c, s)
	out["project"] = map[string]any{"id": strField(p, "id"), "projectNumber": strField(p, "projectNumber"), "name": strField(p, "name"), "status": strField(p, "status"), "pmName": strField(p, "pmName"), "startDate": strField(p, "startDate"), "endDate": strField(p, "endDate")}
	reps, err := h.docsWhere(r.Context(), colPmReports, "projectId", strField(p, "id"))
	if err != nil {
		serverError(w, err)
		return
	}
	sort.SliceStable(reps, func(i, j int) bool { return strField(reps[i], "reportDate") > strField(reps[j], "reportDate") })
	if len(reps) > 5 {
		reps = reps[:5]
	}
	out["reports"] = reps
	writeJSON(w, http.StatusOK, out)
}

// PmDashboard: GET /api/pm/dashboard — seluruh proyek berjalan dengan status RAG.
func (h *Handler) PmDashboard(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colPmProjects)
	if err != nil {
		serverError(w, err)
		return
	}
	s, err := h.loadPmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	rows := []map[string]any{}
	rag := map[string]int64{"green": 0, "amber": 0, "red": 0}
	for _, p := range list {
		if !inStrs([]string{"planning", "plan_review", "active"}, strField(p, "status")) {
			continue
		}
		c, err := h.pmCompute(r.Context(), p, s)
		if err != nil {
			serverError(w, err)
			return
		}
		m := h.monitorSummary(r.Context(), p, c, s)
		m["id"], m["projectNumber"], m["name"], m["status"], m["pmName"], m["endDate"], m["customerName"] = strField(p, "id"), strField(p, "projectNumber"), strField(p, "name"), strField(p, "status"), strField(p, "pmName"), strField(p, "endDate"), strField(p, "customerName")
		if strField(p, "status") == "active" {
			rag[strField(m, "rag")]++
		}
		rows = append(rows, m)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		rk := map[string]int{"red": 0, "amber": 1, "green": 2}
		return rk[strField(rows[i], "rag")] < rk[strField(rows[j], "rag")]
	})
	writeJSON(w, http.StatusOK, map[string]any{"projects": rows, "rag": rag})
}

// CreateStatusReport: POST /api/pm/projects/{id}/reports {summary, accomplishments, nextSteps, decisions} — laporan ke stakeholder beserta snapshot metrik.
func (h *Handler) CreateStatusReport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Summary         string `json:"summary"`
		Accomplishments string `json:"accomplishments"`
		NextSteps       string `json:"nextSteps"`
		Decisions       string `json:"decisions"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Summary, in.Accomplishments, in.NextSteps, in.Decisions = t(in.Summary), t(in.Accomplishments), t(in.NextSteps), t(in.Decisions)
	if in.Summary == "" || len(in.Summary) > 3000 || len(in.Accomplishments) > 3000 || len(in.NextSteps) > 3000 || len(in.Decisions) > 3000 {
		writeError(w, http.StatusBadRequest, "ringkasan wajib; setiap bagian maks 3000 karakter")
		return
	}
	p, msg, err := h.pmLoadProject(r.Context(), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusNotFound, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	if !h.pmIsPM(r.Context(), u, p) {
		writeError(w, http.StatusForbidden, "hanya project manager atau Manager/Admin yang menyusun laporan status")
		return
	}
	s, err := h.loadPmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	c, err := h.pmCompute(r.Context(), p, s)
	if err != nil {
		serverError(w, err)
		return
	}
	m := h.monitorSummary(r.Context(), p, c, s)
	name, _ := h.userIdentity(r.Context(), u)
	d := map[string]any{
		"projectId": strField(p, "id"), "projectNumber": strField(p, "projectNumber"), "projectName": strField(p, "name"), "reportDate": ymd(todayWIB()), "summary": in.Summary,
		"accomplishments": in.Accomplishments, "nextSteps": in.NextSteps, "decisions": in.Decisions,
		"snapshot": map[string]any{
			"progress": c.Progress, "planned": c.Planned, "spi": c.SPI, "cpi": c.CPI, "bac": c.BAC, "actual": c.Actual, "eac": c.EAC, "rag": strField(m, "rag"),
			"openIssues": m["openIssues"], "delayedTasks": m["delayedCount"], "slipDays": m["slipDays"],
		},
		"createdAt": time.Now(), "createdBy": u.UID, "createdByName": name,
	}
	ref, _, err := h.FS.Collection(colPmReports).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// ListStatusReports: GET /api/pm/reports?projectId=
func (h *Handler) ListStatusReports(w http.ResponseWriter, r *http.Request) {
	pid := r.URL.Query().Get("projectId")
	list, err := h.listDocs(r.Context(), colPmReports)
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		if pid == "" || strField(e, "projectId") == pid {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strField(out[i], "reportDate") > strField(out[j], "reportDate") })
	writeJSON(w, http.StatusOK, out)
}

/* ------------------------------- profitabilitas ------------------------------- */

func (h *Handler) projectProfit(ctx context.Context, p map[string]any, c *pmCalc, s pmSettings) (map[string]any, error) {
	contract := toFloat(p["contractValue"]) + toFloat(p["revenueAdjust"])
	// tiga ukuran pendapatan
	pc := fmtMoney2(contract * c.Progress / 100)
	var msBill float64
	for _, m := range c.Milestones {
		if strField(m, "status") == "achieved" {
			msBill += toFloat(m["billingAmount"])
		}
	}
	msBill = fmtMoney2(minFloat(msBill, contract))
	var invoiced, credited float64
	for _, ref := range anyList(p["soRefs"]) {
		soID := strField(ref, "id")
		invs, err := h.docsWhere(ctx, colARInvoices, "soId", soID)
		if err != nil {
			return nil, err
		}
		for _, inv := range invs {
			if st := strField(inv, "status"); st != "draft" && st != "cancelled" {
				invoiced += toFloat(inv["subtotal"])
			}
		}
		cns, err := h.docsWhere(ctx, colCreditNotes, "soId", soID)
		if err != nil {
			return nil, err
		}
		for _, cn := range cns {
			if strField(cn, "status") == "issued" {
				credited += toFloat(cn["subtotal"])
			}
		}
	}
	invoiced = fmtMoney2(invoiced - credited)
	method := strField(p, "revenueMethod")
	recognized := pc
	switch method {
	case "milestone":
		recognized = msBill
	case "invoiced":
		recognized = invoiced
	}
	actual := c.Actual
	margin := fmtMoney2(recognized - actual)
	marginPct := 0.0
	if recognized > 0 {
		marginPct = fmtMoney2(margin / recognized * 100)
	}
	// proyeksi akhir
	forecastCost := c.EAC
	if forecastCost == 0 {
		forecastCost = toFloat(p["estimatedCost"])
	}
	forecastCost = fmtMoney2(pmMaxF(forecastCost, c.Actual+c.Committed))
	forecastProfit := fmtMoney2(contract - forecastCost)
	forecastPct := 0.0
	if contract > 0 {
		forecastPct = fmtMoney2(forecastProfit / contract * 100)
	}
	plannedCost := c.BAC
	if plannedCost == 0 {
		plannedCost = toFloat(p["estimatedCost"])
	}
	plannedPct := 0.0
	if contract > 0 {
		plannedPct = fmtMoney2((contract - plannedCost) / contract * 100)
	}
	target := toFloat(p["targetMarginPct"])
	status := "green"
	switch {
	case forecastProfit < 0 || forecastPct < target-5:
		status = "red"
	case forecastPct < target:
		status = "amber"
	}
	pnl := []map[string]any{
		{"label": "Pendapatan diakui (" + map[string]string{"percent_complete": "persentase penyelesaian", "milestone": "milestone tercapai", "invoiced": "invoice ditagihkan"}[method] + ")", "amount": recognized, "kind": "revenue"},
		{"label": "Biaya tenaga kerja (timesheet)", "amount": -c.Labor, "kind": "cost"},
		{"label": "Biaya pembelian (procurement)", "amount": -c.ProcActual, "kind": "cost"},
		{"label": "Material & jasa (entri manual)", "amount": -(c.ByCategory["material"] + c.ByCategory["service"]), "kind": "cost"},
		{"label": "Perjalanan & lainnya", "amount": -(c.ByCategory["travel"] + c.ByCategory["other"]), "kind": "cost"},
		{"label": fmt.Sprintf("Alokasi overhead (%.1f%%)", s.OverheadPct), "amount": -c.Overhead, "kind": "cost"},
	}
	return map[string]any{
		"projectId": strField(p, "id"), "projectNumber": strField(p, "projectNumber"), "name": strField(p, "name"), "status": strField(p, "status"), "customerName": strField(p, "customerName"),
		"revenueMethod": method, "contractValue": fmtMoney2(contract), "progress": c.Progress,
		"revenueMeasures": map[string]any{"percentComplete": pc, "milestone": msBill, "invoiced": invoiced},
		"recognizedRevenue": recognized, "actualCost": actual, "committedCost": c.Committed, "marginToDate": margin, "marginPctToDate": marginPct, "pnl": pnl,
		"budgetCost": fmtMoney2(plannedCost), "plannedMarginPct": plannedPct, "targetMarginPct": target,
		"forecastRevenue": fmtMoney2(contract), "forecastCost": forecastCost, "forecastProfit": forecastProfit, "forecastMarginPct": forecastPct, "marginVsTarget": fmtMoney2(forecastPct - target), "profitStatus": status,
		"cpi": c.CPI, "eac": c.EAC,
	}, nil
}

func pmMaxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// ProjectProfitability: GET /api/pm/projects/{id}/profitability
func (h *Handler) ProjectProfitability(w http.ResponseWriter, r *http.Request) {
	p, msg, err := h.pmLoadProject(r.Context(), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusNotFound, msg)
		return
	}
	s, err := h.loadPmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	c, err := h.pmCompute(r.Context(), p, s)
	if err != nil {
		serverError(w, err)
		return
	}
	out, err := h.projectProfit(r.Context(), p, c, s)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// PortfolioProfitability: GET /api/pm/profitability — seluruh proyek aktif/selesai.
func (h *Handler) PortfolioProfitability(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colPmProjects)
	if err != nil {
		serverError(w, err)
		return
	}
	s, err := h.loadPmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	rows := []map[string]any{}
	var rev, cost, fProfit, fRev float64
	for _, p := range list {
		if !inStrs([]string{"active", "completed"}, strField(p, "status")) {
			continue
		}
		c, err := h.pmCompute(r.Context(), p, s)
		if err != nil {
			serverError(w, err)
			return
		}
		m, err := h.projectProfit(r.Context(), p, c, s)
		if err != nil {
			serverError(w, err)
			return
		}
		rows = append(rows, m)
		rev += toFloat(m["recognizedRevenue"])
		cost += toFloat(m["actualCost"])
		fProfit += toFloat(m["forecastProfit"])
		fRev += toFloat(m["forecastRevenue"])
	}
	sort.SliceStable(rows, func(i, j int) bool { return toFloat(rows[i]["forecastMarginPct"]) < toFloat(rows[j]["forecastMarginPct"]) })
	fPct := 0.0
	if fRev > 0 {
		fPct = fmtMoney2(fProfit / fRev * 100)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"projects": rows, "totals": map[string]any{"recognizedRevenue": fmtMoney2(rev), "actualCost": fmtMoney2(cost), "marginToDate": fmtMoney2(rev - cost), "forecastProfit": fmtMoney2(fProfit), "forecastMarginPct": fPct},
	})
}
