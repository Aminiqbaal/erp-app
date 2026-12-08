package handlers

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 9.4 Project Budgeting: anggaran per baris (kategori + work package/task); persetujuan lewat engine approval; total yang disetujui = baseline biaya.
// Setelah disetujui, perubahan hanya lewat change control (pm_changes jenis budget -> adjustments).
// 9.5 Cost Tracking: aktual & komitmen dari timesheet disetujui, procurement (via cost center proyek), dan entri biaya manual yang diverifikasi Finance/controller.

var manualCostCategories = []string{"material", "service", "overhead", "travel", "other"}

type budgetLineInput struct {
	TaskID      string  `json:"taskId"`
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Quantity    float64 `json:"quantity"`
	UnitCost    float64 `json:"unitCost"`
}

// GetProjectBudget: GET /api/pm/projects/{id}/budget
func (h *Handler) GetProjectBudget(w http.ResponseWriter, r *http.Request) {
	p, msg, err := h.pmLoadProject(r.Context(), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusNotFound, msg)
		return
	}
	snap, err := h.FS.Collection(colPmBudgets).Doc(strField(p, "id")).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeJSON(w, http.StatusOK, map[string]any{"id": strField(p, "id"), "projectId": strField(p, "id"), "status": "none", "lines": []any{}, "total": 0.0, "adjustments": []any{}, "estimatedCost": toFloat(p["estimatedCost"])})
			return
		}
		serverError(w, err)
		return
	}
	d := snapToMap(snap)
	d["estimatedCost"] = toFloat(p["estimatedCost"])
	writeJSON(w, http.StatusOK, d)
}

// SaveBudget: PUT /api/pm/projects/{id}/budget {lines[]} — pada fase perencanaan; belum disetujui/menunggu approval.
func (h *Handler) SaveBudget(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lines []budgetLineInput `json:"lines"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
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
	if strField(p, "status") != "planning" {
		writeError(w, http.StatusConflict, "anggaran disusun saat fase perencanaan; setelahnya gunakan change control")
		return
	}
	if !h.pmIsPM(r.Context(), u, p) {
		writeError(w, http.StatusForbidden, "hanya project manager atau Manager/Admin yang menyusun anggaran")
		return
	}
	if len(in.Lines) == 0 || len(in.Lines) > 300 {
		writeError(w, http.StatusBadRequest, "anggaran harus memiliki 1-300 baris")
		return
	}
	id := strField(p, "id")
	tasks, err := h.docsWhere(r.Context(), colPmTasks, "projectId", id)
	if err != nil {
		serverError(w, err)
		return
	}
	taskName := map[string]string{}
	for _, t := range tasks {
		taskName[strField(t, "id")] = strField(t, "wbsCode") + " " + strField(t, "name")
	}
	lines := make([]any, 0, len(in.Lines))
	total := 0.0
	for i, l := range in.Lines {
		n := i + 1
		l.Category, l.Description, l.TaskID = strings.TrimSpace(l.Category), strings.TrimSpace(l.Description), strings.TrimSpace(l.TaskID)
		switch {
		case !inStrs([]string{"labor", "material", "service", "overhead", "travel", "other", "contingency"}, l.Category):
			writeError(w, http.StatusBadRequest, fmt.Sprintf("baris #%d: kategori tidak valid", n))
			return
		case l.Description == "" || len(l.Description) > 200:
			writeError(w, http.StatusBadRequest, fmt.Sprintf("baris #%d: uraian wajib (maks 200 karakter)", n))
			return
		case badNumber(l.Quantity) || l.Quantity <= 0 || !validMoney(l.UnitCost):
			writeError(w, http.StatusBadRequest, fmt.Sprintf("baris #%d: kuantitas > 0 dan biaya satuan tidak negatif", n))
			return
		case l.TaskID != "" && taskName[l.TaskID] == "":
			writeError(w, http.StatusBadRequest, fmt.Sprintf("baris #%d: task/work package tidak ditemukan pada proyek ini", n))
			return
		}
		amt := round2(l.Quantity * l.UnitCost)
		total += amt
		lines = append(lines, map[string]any{"taskId": l.TaskID, "taskName": taskName[l.TaskID], "category": l.Category, "description": l.Description, "quantity": l.Quantity, "unitCost": l.UnitCost, "amount": amt})
	}
	total = round2(total)
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colPmBudgets).Doc(id)
	snap, err := ref.Get(r.Context())
	now := time.Now()
	if err != nil {
		if !isNotFound(err) {
			serverError(w, err)
			return
		}
		d := map[string]any{
			"projectId": id, "projectNumber": strField(p, "projectNumber"), "projectName": strField(p, "name"), "name": "Anggaran " + strField(p, "name"), "budgetNumber": strField(p, "projectNumber") + "-B",
			"lines": lines, "total": total, "status": "draft", "adjustments": []any{}, "approvedTotal": 0.0, "version": int64(1),
			"history": []any{histEntry(u, name, "create", "", "draft", "")}, "createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name,
		}
		if _, err := ref.Set(r.Context(), d); err != nil {
			serverError(w, err)
			return
		}
	} else {
		old := snap.Data()
		st := strField(old, "status")
		if !inStrs([]string{"draft", "revision", "rejected"}, st) {
			writeError(w, http.StatusConflict, "anggaran berstatus \""+st+"\" tidak dapat diubah (gunakan change control setelah disetujui)")
			return
		}
		ups := []firestore.Update{
			{Path: "lines", Value: lines}, {Path: "total", Value: total}, {Path: "version", Value: toInt(old["version"]) + 1},
			{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, fmt.Sprintf("total %.0f", total)))}, {Path: "updatedAt", Value: now},
		}
		if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "anggaran tidak ditemukan") {
			return
		}
	}
	h.GetProjectBudget(w, r)
}

// SubmitBudget: POST /api/pm/projects/{id}/budget/submit — ditinjau Finance dan manajemen (approval).
func (h *Handler) SubmitBudget(w http.ResponseWriter, r *http.Request) {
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
	u := middleware.FromContext(r.Context())
	if !h.pmIsPM(r.Context(), u, p) {
		writeError(w, http.StatusForbidden, "hanya project manager atau Manager/Admin")
		return
	}
	ref := h.FS.Collection(colPmBudgets).Doc(strField(p, "id"))
	snap, err := ref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusBadRequest, "susun anggaran terlebih dahulu")
			return
		}
		serverError(w, err)
		return
	}
	d := snap.Data()
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "anggaran berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	if toFloat(d["total"]) <= 0 {
		writeError(w, http.StatusBadRequest, "total anggaran harus lebih dari 0")
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	ups, err := h.beginApproval(r.Context(), dtPMBudget, d, u, name, toFloat(d["total"]), "")
	if err != nil {
		serverError(w, err)
		return
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "anggaran tidak ditemukan") {
		return
	}
	h.GetProjectBudget(w, r)
}

/* ------------------------------ entri biaya ------------------------------ */

type costInput struct {
	ProjectID   string  `json:"projectId"`
	Kind        string  `json:"kind"` // actual | committed
	Category    string  `json:"category"`
	Amount      float64 `json:"amount"`
	Date        string  `json:"date"`
	Description string  `json:"description"`
	Vendor      string  `json:"vendor"`
	Reference   string  `json:"reference"`
	TaskID      string  `json:"taskId"`
}

func (h *Handler) buildCost(r *http.Request, in *costInput) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.ProjectID, in.Kind, in.Category, in.Date, in.Description, in.Vendor, in.Reference, in.TaskID = t(in.ProjectID), t(in.Kind), t(in.Category), t(in.Date), t(in.Description), t(in.Vendor), t(in.Reference), t(in.TaskID)
	p, msg, err := h.pmLoadProject(r.Context(), in.ProjectID)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	switch {
	case !pmWorkable(p):
		return nil, "biaya dicatat saat proyek dalam fase perencanaan/aktif", nil
	case !inStrs([]string{"actual", "committed"}, in.Kind):
		return nil, "jenis biaya harus actual atau committed", nil
	case !inStrs(manualCostCategories, in.Category):
		return nil, "kategori biaya harus material, service, overhead, travel, atau other (tenaga kerja dari timesheet, pembelian dari procurement)", nil
	case badNumber(in.Amount) || in.Amount <= 0 || in.Amount > 1e13:
		return nil, "nilai biaya harus lebih dari 0", nil
	case !okDate(in.Date) || (in.Kind == "actual" && in.Date > ymd(todayWIB())):
		return nil, "tanggal tidak valid (biaya aktual tidak boleh di masa depan)", nil
	case in.Description == "" || len(in.Description) > 300 || len(in.Vendor) > 150 || len(in.Reference) > 100:
		return nil, "uraian wajib (maks 300); vendor maks 150; referensi maks 100 karakter", nil
	}
	taskName := ""
	if in.TaskID != "" {
		if badID(in.TaskID) {
			return nil, "aktivitas tidak valid", nil
		}
		ts, err := h.FS.Collection(colPmTasks).Doc(in.TaskID).Get(r.Context())
		if err != nil {
			if isNotFound(err) {
				return nil, "aktivitas tidak ditemukan", nil
			}
			return nil, "", err
		}
		if strField(ts.Data(), "projectId") != in.ProjectID {
			return nil, "aktivitas bukan milik proyek ini", nil
		}
		taskName = strField(ts.Data(), "wbsCode") + " " + strField(ts.Data(), "name")
	}
	return map[string]any{
		"projectId": in.ProjectID, "projectNumber": strField(p, "projectNumber"), "projectName": strField(p, "name"), "kind": in.Kind, "category": in.Category, "amount": round2(in.Amount),
		"date": in.Date, "description": in.Description, "vendor": in.Vendor, "reference": in.Reference, "taskId": in.TaskID, "taskName": taskName,
	}, "", nil
}

// ListCosts: GET /api/pm/costs?projectId=&status=
func (h *Handler) ListCosts(w http.ResponseWriter, r *http.Request) {
	pid, st := r.URL.Query().Get("projectId"), r.URL.Query().Get("status")
	list, err := h.listDocs(r.Context(), colPmCosts)
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		if (pid == "" || strField(e, "projectId") == pid) && (st == "" || strField(e, "status") == st) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strField(out[i], "date") > strField(out[j], "date") })
	writeJSON(w, http.StatusOK, out)
}

// CreateCost: POST /api/pm/costs — status submitted (menunggu verifikasi).
func (h *Handler) CreateCost(w http.ResponseWriter, r *http.Request) {
	var in costInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildCost(r, &in)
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
	d["status"] = "submitted"
	d["history"] = []any{histEntry(u, name, "create", "", "submitted", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.FS.Collection(colPmCosts).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateCost: PUT /api/pm/costs/{id} — submitted/rejected, oleh pembuat atau Manager.
func (h *Handler) UpdateCost(w http.ResponseWriter, r *http.Request) {
	var in costInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colPmCosts, "entri biaya tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	st := strField(old, "status")
	if st != "submitted" && st != "rejected" {
		writeError(w, http.StatusConflict, "entri biaya berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	if strField(old, "createdBy") != u.UID && !isMgrUp(u) {
		writeError(w, http.StatusForbidden, "hanya pembuat entri atau Manager/Admin yang dapat mengubah")
		return
	}
	in.ProjectID = strField(old, "projectId")
	d, msg, err := h.buildCost(r, &in)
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
	ups = append(ups, firestore.Update{Path: "status", Value: "submitted"}, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, "submitted", ""))}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{"submitted", "rejected"}, ups); writeTxError(w, err, "entri biaya tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteCost: DELETE /api/pm/costs/{id} — submitted/rejected.
func (h *Handler) DeleteCost(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPmCosts, "entri biaya tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	if st := strField(d, "status"); st != "submitted" && st != "rejected" {
		writeError(w, http.StatusConflict, "entri yang sudah diverifikasi tidak dapat dihapus")
		return
	}
	if strField(d, "createdBy") != u.UID && !isMgrUp(u) {
		writeError(w, http.StatusForbidden, "hanya pembuat entri atau Manager/Admin yang dapat menghapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// VerifyCost: POST /api/pm/costs/{id}/verify (Manager/Admin — Finance/controller) — kelengkapan & validitas.
func (h *Handler) VerifyCost(w http.ResponseWriter, r *http.Request) {
	if _, ok := noteFromBody(w, r, false); !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPmCosts, "entri biaya tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	if strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
		writeError(w, http.StatusForbidden, "entri biaya tidak dapat diverifikasi oleh pembuatnya sendiri")
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "verified"}, {Path: "verifiedBy", Value: name}, {Path: "verifiedAt", Value: now},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "verify", "submitted", "verified", ""))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"submitted"}, ups); writeTxError(w, err, "entri biaya tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// RejectCost: POST /api/pm/costs/{id}/reject {note}
func (h *Handler) RejectCost(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colPmCosts, "entri biaya tidak ditemukan", []string{"submitted"}, "rejected", "reject", true, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ------------------------------ laporan biaya ------------------------------ */

// CostReport: GET /api/pm/projects/{id}/costs — anggaran vs aktual vs komitmen, earned value, dan forecast biaya akhir.
func (h *Handler) CostReport(w http.ResponseWriter, r *http.Request) {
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
	budCat := map[string]float64{}
	if bs, err := h.FS.Collection(colPmBudgets).Doc(strField(p, "id")).Get(r.Context()); err == nil && strField(bs.Data(), "status") == "approved" {
		for _, l := range anyList(bs.Data()["lines"]) {
			budCat[strField(l, "category")] += toFloat(l["amount"])
		}
		for _, a := range anyList(bs.Data()["adjustments"]) {
			budCat[strField(a, "category")] += toFloat(a["amount"])
		}
	}
	// komitmen per kelompok
	committedBy := map[string]float64{"materialservice": c.ProcCommitted + 0, "labor": c.LaborCommitted}
	costs, err := h.docsWhere(r.Context(), colPmCosts, "projectId", strField(p, "id"))
	if err != nil {
		serverError(w, err)
		return
	}
	pending := int64(0)
	for _, e := range costs {
		switch strField(e, "status") {
		case "submitted":
			pending++
		case "verified":
			if strField(e, "kind") == "committed" {
				k := strField(e, "category")
				if k == "material" || k == "service" {
					k = "materialservice"
				}
				committedBy[k] += toFloat(e["amount"])
			}
		}
	}
	times, err := h.docsWhere(r.Context(), colPmTime, "projectId", strField(p, "id"))
	if err != nil {
		serverError(w, err)
		return
	}
	for _, t := range times {
		if strField(t, "status") == "submitted" {
			pending++
		}
	}
	actualBy := map[string]float64{
		"labor": c.Labor, "materialservice": c.ProcActual + c.ByCategory["material"] + c.ByCategory["service"], "overhead": c.ByCategory["overhead"],
		"travel": c.ByCategory["travel"], "other": c.ByCategory["other"],
	}
	budBy := map[string]float64{
		"labor": budCat["labor"], "materialservice": budCat["material"] + budCat["service"], "overhead": budCat["overhead"], "travel": budCat["travel"], "other": budCat["other"], "contingency": budCat["contingency"],
	}
	labels := map[string]string{"labor": "Tenaga kerja", "materialservice": "Material & jasa (termasuk pembelian)", "overhead": "Overhead", "travel": "Perjalanan", "other": "Lainnya", "contingency": "Kontingensi (cadangan)"}
	rows := []map[string]any{}
	for _, k := range []string{"labor", "materialservice", "overhead", "travel", "other", "contingency"} {
		used := actualBy[k] + committedBy[k]
		pct := 0.0
		if budBy[k] > 0 {
			pct = fmtMoney2(used / budBy[k] * 100)
		}
		rows = append(rows, map[string]any{"category": k, "label": labels[k], "budget": fmtMoney2(budBy[k]), "actual": fmtMoney2(actualBy[k]), "committed": fmtMoney2(committedBy[k]), "remaining": fmtMoney2(budBy[k] - used), "usedPct": pct})
	}
	usedPct := 0.0
	if c.BAC > 0 {
		usedPct = fmtMoney2((c.Actual + c.Committed) / c.BAC * 100)
	}
	alerts := []string{}
	if c.BAC > 0 && usedPct >= 100 {
		alerts = append(alerts, fmt.Sprintf("Aktual + komitmen (%.0f%%) telah melampaui anggaran", usedPct))
	} else if c.BAC > 0 && usedPct >= s.WarnBudgetPct {
		alerts = append(alerts, fmt.Sprintf("Aktual + komitmen mencapai %.0f%% anggaran (ambang %.0f%%)", usedPct, s.WarnBudgetPct))
	}
	if c.EAC > c.BAC && c.BAC > 0 {
		alerts = append(alerts, fmt.Sprintf("Forecast biaya akhir melampaui anggaran sebesar %.0f", c.EAC-c.BAC))
	}
	if c.CPI > 0 && c.CPI < 0.85 {
		alerts = append(alerts, fmt.Sprintf("CPI %.2f: biaya lebih tinggi dari nilai pekerjaan yang diselesaikan", c.CPI))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"projectId": strField(p, "id"), "projectName": strField(p, "name"), "status": strField(p, "status"), "budgetStatus": c.BudgetStatus, "bac": c.BAC, "baselineBac": c.BaselineBAC, "adjustments": c.Adjustments,
		"actual": c.Actual, "committed": c.Committed, "usedPct": usedPct, "remaining": fmtMoney2(c.BAC - c.Actual - c.Committed),
		"sources": map[string]any{"labor": c.Labor, "procurement": c.ProcActual, "manual": c.ManualActual, "overhead": c.Overhead},
		"committedSources": map[string]any{"procurement": c.ProcCommitted, "manual": c.ManualCommitted, "labor": c.LaborCommitted},
		"costCenter": strField(p, "costCenterName"), "rows": rows, "pendingVerification": pending, "alerts": alerts,
		"progress": c.Progress, "planned": c.Planned, "ev": c.EV, "pv": c.PV, "cpi": c.CPI, "spi": c.SPI, "eac": c.EAC, "etc": c.ETC, "vac": c.VAC, "costRag": ragOf(c.CPI),
		"hasBaseline": c.HasBaseline,
	})
}
