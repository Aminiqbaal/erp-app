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

	"erp-backend/internal/middleware"
)

// 9.1 Project Planning.
// Status proyek: draft -> pending_approval -> approved -> planning -> plan_review -> active (baseline) -> completed ; rejected | revision | cancelled.
// Setelah baseline, jadwal akhir, nilai kontrak, dan anggaran hanya berubah lewat change control (pm_changes).

var revenueMethods = []string{"percent_complete", "milestone", "invoiced"}

type projectInput struct {
	Name            string   `json:"name"`
	BusinessCase    string   `json:"businessCase"`
	Objectives      string   `json:"objectives"`
	OwnerName       string   `json:"ownerName"`
	CustomerID      string   `json:"customerId"`
	SOIDs           []string `json:"soIds"`
	StartDate       string   `json:"startDate"`
	EndDate         string   `json:"endDate"`
	CostCenterID    string   `json:"costCenterId"`
	RevenueMethod   string   `json:"revenueMethod"`
	Notes           string   `json:"notes"`
	ContractValue   float64  `json:"contractValue"`
	EstimatedCost   float64  `json:"estimatedCost"`
	ExpectedBenefit float64  `json:"expectedBenefit"`
	TargetMarginPct *float64 `json:"targetMarginPct"`
}

func (h *Handler) buildProject(ctx context.Context, in *projectInput) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.Name, in.BusinessCase, in.Objectives, in.OwnerName, in.CustomerID = t(in.Name), t(in.BusinessCase), t(in.Objectives), t(in.OwnerName), t(in.CustomerID)
	in.StartDate, in.EndDate, in.CostCenterID, in.RevenueMethod, in.Notes = t(in.StartDate), t(in.EndDate), t(in.CostCenterID), t(in.RevenueMethod), t(in.Notes)
	if in.RevenueMethod == "" {
		in.RevenueMethod = "percent_complete"
	}
	switch {
	case in.Name == "" || len(in.Name) > 200:
		return nil, "nama proyek wajib diisi (maks 200 karakter)", nil
	case in.BusinessCase == "" || len(in.BusinessCase) > 3000 || len(in.Objectives) > 2000 || len(in.Notes) > 1000:
		return nil, "business case wajib (maks 3000); tujuan maks 2000; catatan maks 1000 karakter", nil
	case in.OwnerName == "" || len(in.OwnerName) > 100:
		return nil, "project owner wajib diisi (maks 100 karakter)", nil
	case !okDate(in.StartDate) || !okDate(in.EndDate) || in.EndDate < in.StartDate:
		return nil, "jadwal tidak valid: tanggal mulai/selesai YYYY-MM-DD dan selesai tidak boleh sebelum mulai", nil
	case !validMoney(in.ContractValue) || !validMoney(in.EstimatedCost) || !validMoney(in.ExpectedBenefit):
		return nil, "nilai kontrak, estimasi biaya, dan manfaat tidak valid", nil
	case !inStrs(revenueMethods, in.RevenueMethod):
		return nil, "metode pengakuan pendapatan harus percent_complete, milestone, atau invoiced", nil
	case in.TargetMarginPct != nil && (badNumber(*in.TargetMarginPct) || *in.TargetMarginPct < -100 || *in.TargetMarginPct > 100):
		return nil, "target margin -100 s.d. 100%", nil
	case len(in.SOIDs) > 20:
		return nil, "maksimal 20 Sales Order terkait", nil
	}
	s, err := h.loadPmSettings(ctx)
	if err != nil {
		return nil, "", err
	}
	margin := s.DefaultMarginPct
	if in.TargetMarginPct != nil {
		margin = *in.TargetMarginPct
	}
	custName := ""
	if in.CustomerID != "" {
		c, msg, err := h.loadCustomer(ctx, in.CustomerID)
		if err != nil || msg != "" {
			return nil, msg, err
		}
		custName = strField(c, "name")
	}
	ccName := ""
	if in.CostCenterID != "" {
		if badID(in.CostCenterID) {
			return nil, "cost center tidak valid", nil
		}
		cs, err := h.FS.Collection(colCostCenters).Doc(in.CostCenterID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "cost center tidak ditemukan", nil
			}
			return nil, "", err
		}
		ccName = strField(cs.Data(), "name")
	}
	seen := map[string]bool{}
	sos := []any{}
	for _, id := range in.SOIDs {
		id = t(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if badID(id) {
			return nil, "Sales Order tidak valid", nil
		}
		ss, err := h.FS.Collection(colSO).Doc(id).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "Sales Order tidak ditemukan", nil
			}
			return nil, "", err
		}
		if in.CustomerID != "" && strField(ss.Data(), "customerId") != in.CustomerID {
			return nil, "Sales Order " + strField(ss.Data(), "soNumber") + " bukan milik customer proyek", nil
		}
		sos = append(sos, map[string]any{"id": id, "soNumber": strField(ss.Data(), "soNumber")})
	}
	return map[string]any{
		"name": in.Name, "businessCase": in.BusinessCase, "objectives": in.Objectives, "ownerName": in.OwnerName, "customerId": in.CustomerID, "customerName": custName,
		"soRefs": sos, "startDate": in.StartDate, "endDate": in.EndDate, "costCenterId": in.CostCenterID, "costCenterName": ccName, "revenueMethod": in.RevenueMethod,
		"notes": in.Notes, "contractValue": in.ContractValue, "estimatedCost": in.EstimatedCost, "expectedBenefit": in.ExpectedBenefit, "targetMarginPct": margin,
	}, "", nil
}

func wbsLess(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		x, e1 := strconv.Atoi(pa[i])
		y, e2 := strconv.Atoi(pb[i])
		if e1 == nil && e2 == nil {
			if x != y {
				return x < y
			}
			continue
		}
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return len(pa) < len(pb)
}

func sortByWBS(list []map[string]any) {
	sort.SliceStable(list, func(i, j int) bool { return wbsLess(strField(list[i], "wbsCode"), strField(list[j], "wbsCode")) })
}

// ListProjects: GET /api/pm/projects
func (h *Handler) ListProjects(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colPmProjects)
	if err != nil {
		serverError(w, err)
		return
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

// GetProject: GET /api/pm/projects/{id}
func (h *Handler) GetProject(w http.ResponseWriter, r *http.Request) {
	p, msg, err := h.pmLoadProject(r.Context(), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusNotFound, msg)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// CreateProject: POST /api/pm/projects — nomor PRJ-YYYYMM-0001, status draft.
func (h *Handler) CreateProject(w http.ResponseWriter, r *http.Request) {
	var in projectInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildProject(r.Context(), &in)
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
	d["status"], d["pmName"], d["revenueAdjust"] = "draft", "", 0.0
	d["deliverables"], d["stakeholders"], d["signoffs"] = []any{}, []any{}, []any{}
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	period := strings.ReplaceAll(periodOf(ymd(todayWIB())), "-", "")
	ref, _, err := h.createNumbered(r.Context(), colPmProjects, "prj_"+period, "PRJ", period, "projectNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateProject: PUT /api/pm/projects/{id}. Pada proyek aktif, jadwal/nilai kontrak/estimasi biaya hanya lewat change control.
func (h *Handler) UpdateProject(w http.ResponseWriter, r *http.Request) {
	var in projectInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colPmProjects, "proyek tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if !inStrs([]string{"draft", "revision", "rejected", "approved", "planning", "plan_review", "active"}, st) {
		writeError(w, http.StatusConflict, "proyek berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	d, msg, err := h.buildProject(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	if st == "active" || st == "plan_review" {
		if strField(d, "endDate") != strField(old, "endDate") || strField(d, "startDate") != strField(old, "startDate") || toFloat(d["contractValue"]) != toFloat(old["contractValue"]) || toFloat(d["estimatedCost"]) != toFloat(old["estimatedCost"]) {
			writeError(w, http.StatusConflict, "jadwal, nilai kontrak, dan estimasi biaya tidak dapat diubah langsung pada fase ini; ajukan change request")
			return
		}
	}
	if st != "draft" && st != "revision" && st != "rejected" && !h.pmIsPM(r.Context(), u, old) {
		writeError(w, http.StatusForbidden, "hanya project manager atau Manager/Admin yang dapat mengubah proyek pada fase ini")
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteProject: DELETE /api/pm/projects/{id} — draft/dibatalkan tanpa data turunan.
func (h *Handler) DeleteProject(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPmProjects, "proyek tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "cancelled" {
		writeError(w, http.StatusConflict, "hanya proyek draft/dibatalkan yang dapat dihapus")
		return
	}
	for _, col := range []string{colPmTasks, colPmAllocs, colPmTime, colPmCosts} {
		list, err := h.docsWhere(r.Context(), col, "projectId", ref.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		if len(list) > 0 {
			writeError(w, http.StatusConflict, "proyek sudah memiliki data turunan (task/alokasi/timesheet/biaya) dan tidak dapat dihapus")
			return
		}
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SubmitProject: POST /api/pm/projects/{id}/submit — evaluasi manfaat, biaya, dan kelayakan oleh manajemen (approval).
func (h *Handler) SubmitProject(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPmProjects, "proyek tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "proyek berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups, err := h.beginApproval(r.Context(), dtProject, d, u, name, toFloat(d["estimatedCost"]), "")
	if err != nil {
		serverError(w, err)
		return
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "proyek tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// AssignPM: POST /api/pm/projects/{id}/pm {pmName} (Manager/Admin) — penunjukan project manager.
func (h *Handler) AssignPM(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PMName string `json:"pmName"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.PMName = strings.TrimSpace(in.PMName)
	if in.PMName == "" || len(in.PMName) > 100 {
		writeError(w, http.StatusBadRequest, "nama project manager wajib (maks 100 karakter)")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPmProjects, "proyek tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"approved", "planning", "plan_review", "active"}, st) {
		writeError(w, http.StatusConflict, "PM ditunjuk setelah proyek disetujui (status: "+st+")")
		return
	}
	to := st
	if st == "approved" {
		to = "planning"
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "pmName", Value: in.PMName}, {Path: "status", Value: to}, {Path: "history", Value: appendHist(d, histEntry(u, name, "assign_pm", st, to, in.PMName))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "proyek tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

type deliverableInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	DueDate     string `json:"dueDate"`
}

type stakeholderInput struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

// UpdateProjectPlan: PUT /api/pm/projects/{id}/plan {scope, deliverables[], assumptions, stakeholders[]} — PM; saat plan_review kembali ke planning.
func (h *Handler) UpdateProjectPlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Scope        string             `json:"scope"`
		Assumptions  string             `json:"assumptions"`
		Deliverables []deliverableInput `json:"deliverables"`
		Stakeholders []stakeholderInput `json:"stakeholders"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Scope, in.Assumptions = strings.TrimSpace(in.Scope), strings.TrimSpace(in.Assumptions)
	if len(in.Scope) > 4000 || len(in.Assumptions) > 2000 || len(in.Deliverables) > 50 || len(in.Stakeholders) > 30 {
		writeError(w, http.StatusBadRequest, "scope maks 4000, asumsi maks 2000 karakter, deliverable maks 50, stakeholder maks 30")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPmProjects, "proyek tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "planning" && st != "plan_review" {
		writeError(w, http.StatusConflict, "rencana hanya dapat diubah saat fase perencanaan (setelah baseline gunakan change control)")
		return
	}
	u := middleware.FromContext(r.Context())
	if !h.pmIsPM(r.Context(), u, d) {
		writeError(w, http.StatusForbidden, "hanya project manager atau Manager/Admin yang dapat menyusun rencana")
		return
	}
	dels := []any{}
	for i, x := range in.Deliverables {
		x.Name, x.Description, x.DueDate = strings.TrimSpace(x.Name), strings.TrimSpace(x.Description), strings.TrimSpace(x.DueDate)
		if x.Name == "" || len(x.Name) > 200 || len(x.Description) > 500 || (x.DueDate != "" && (!okDate(x.DueDate) || x.DueDate > strField(d, "endDate"))) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("deliverable #%d: nama wajib (maks 200), deskripsi maks 500, tenggat YYYY-MM-DD dan tidak melewati akhir proyek", i+1))
			return
		}
		dels = append(dels, map[string]any{"name": x.Name, "description": x.Description, "dueDate": x.DueDate})
	}
	shs := []any{}
	seen := map[string]bool{}
	for i, x := range in.Stakeholders {
		x.Name, x.Role = strings.TrimSpace(x.Name), strings.TrimSpace(x.Role)
		if x.Name == "" || len(x.Name) > 100 || len(x.Role) > 100 || seen[strings.ToLower(x.Name)] {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("stakeholder #%d: nama wajib, unik, maks 100 karakter", i+1))
			return
		}
		seen[strings.ToLower(x.Name)] = true
		shs = append(shs, map[string]any{"name": x.Name, "role": x.Role})
	}
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "scope", Value: in.Scope}, {Path: "assumptions", Value: in.Assumptions}, {Path: "deliverables", Value: dels}, {Path: "stakeholders", Value: shs},
		{Path: "signoffs", Value: []any{}}, {Path: "status", Value: "planning"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "plan", st, "planning", ""))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"planning", "plan_review"}, ups); writeTxError(w, err, "proyek tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitProjectPlan: POST /api/pm/projects/{id}/plan/submit — rencana ditinjau stakeholder.
func (h *Handler) SubmitProjectPlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := noteFromBody(w, r, false); !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPmProjects, "proyek tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	if strField(d, "status") != "planning" {
		writeError(w, http.StatusConflict, "rencana diajukan saat fase perencanaan (status: "+strField(d, "status")+")")
		return
	}
	if !h.pmIsPM(r.Context(), u, d) {
		writeError(w, http.StatusForbidden, "hanya project manager atau Manager/Admin")
		return
	}
	var missing []string
	if strField(d, "scope") == "" {
		missing = append(missing, "scope")
	}
	if len(anyList(d["deliverables"])) == 0 {
		missing = append(missing, "deliverable")
	}
	shs := anyList(d["stakeholders"])
	if len(shs) == 0 {
		missing = append(missing, "stakeholder")
	}
	tasks, err := h.docsWhere(r.Context(), colPmTasks, "projectId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(tasks) == 0 {
		missing = append(missing, "WBS/task")
	}
	if bs, err := h.FS.Collection(colPmBudgets).Doc(ref.ID).Get(r.Context()); err != nil || strField(bs.Data(), "status") != "approved" {
		missing = append(missing, "anggaran yang sudah disetujui")
	}
	if len(missing) > 0 {
		writeError(w, http.StatusBadRequest, "rencana belum lengkap: "+strings.Join(missing, ", "))
		return
	}
	so := make([]any, len(shs))
	for i, s := range shs {
		so[i] = map[string]any{"name": strField(s, "name"), "role": strField(s, "role"), "status": "pending"}
	}
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "plan_review"}, {Path: "signoffs", Value: so},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "plan_submit", "planning", "plan_review", ""))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"planning"}, ups); writeTxError(w, err, "proyek tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SignoffPlan: POST /api/pm/projects/{id}/plan/signoff {name, approved, note} — hasil tinjauan stakeholder.
func (h *Handler) SignoffPlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Approved bool   `json:"approved"`
		Note     string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Name, in.Note = strings.TrimSpace(in.Name), strings.TrimSpace(in.Note)
	if in.Name == "" || len(in.Note) > 500 || (!in.Approved && in.Note == "") {
		writeError(w, http.StatusBadRequest, "pilih stakeholder; alasan wajib bila menolak (maks 500 karakter)")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPmProjects, "proyek tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "plan_review" {
		writeError(w, http.StatusConflict, "proyek tidak sedang dalam tinjauan rencana")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	so := anyList(d["signoffs"])
	found := false
	for _, s := range so {
		if strings.EqualFold(strField(s, "name"), in.Name) {
			found = true
			s["status"], s["note"], s["by"], s["at"] = map[bool]string{true: "approved", false: "rejected"}[in.Approved], in.Note, name, time.Now()
		}
	}
	if !found {
		writeError(w, http.StatusBadRequest, "stakeholder tidak ada dalam daftar tinjauan")
		return
	}
	ups := []firestore.Update{{Path: "signoffs", Value: toAnyList(so)}, {Path: "updatedAt", Value: time.Now()}}
	to := "plan_review"
	if !in.Approved {
		to = "planning"
		ups = append(ups, firestore.Update{Path: "status", Value: "planning"}, firestore.Update{Path: "reviewRejection", Value: in.Name + ": " + in.Note})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(d, histEntry(u, name, "signoff", "plan_review", to, in.Name+" "+in.Note))})
	if err := h.txUpdateIf(r.Context(), ref, []string{"plan_review"}, ups); writeTxError(w, err, "proyek tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// snapshotBaseline membekukan jadwal, bobot task, dan biaya sebagai baseline.
func (h *Handler) snapshotBaseline(ctx context.Context, proj map[string]any, version int64) error {
	id := strField(proj, "id")
	tasks, err := h.docsWhere(ctx, colPmTasks, "projectId", id)
	if err != nil {
		return err
	}
	batch, n := h.FS.Batch(), 0
	for _, t := range tasks {
		batch.Update(h.FS.Collection(colPmTasks).Doc(strField(t, "id")), []firestore.Update{
			{Path: "baseline", Value: map[string]any{"startDate": strField(t, "startDate"), "endDate": strField(t, "endDate"), "weight": taskWeight(t), "version": version}},
		})
		if n++; n == 400 {
			if _, err := batch.Commit(ctx); err != nil {
				return err
			}
			batch, n = h.FS.Batch(), 0
		}
	}
	if n > 0 {
		if _, err := batch.Commit(ctx); err != nil {
			return err
		}
	}
	ms, err := h.docsWhere(ctx, colPmMilestones, "projectId", id)
	if err != nil {
		return err
	}
	for _, m := range ms {
		if _, err := h.FS.Collection(colPmMilestones).Doc(strField(m, "id")).Update(ctx, []firestore.Update{{Path: "baselineDue", Value: strField(m, "dueDate")}}); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) doBaseline(w http.ResponseWriter, r *http.Request, rebaseline bool) {
	var in struct {
		Note string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 500 || (rebaseline && in.Note == "") {
		writeError(w, http.StatusBadRequest, "catatan maks 500 karakter; wajib untuk re-baseline")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colPmProjects, "proyek tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	st := strField(d, "status")
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if rebaseline {
		if st != "active" || !isMgrUp(u) {
			writeError(w, http.StatusConflict, "re-baseline hanya oleh Manager/Admin pada proyek aktif")
			return
		}
	} else {
		if st != "plan_review" {
			writeError(w, http.StatusConflict, "baseline ditetapkan setelah rencana ditinjau stakeholder (status: "+st+")")
			return
		}
		if !h.pmIsPM(r.Context(), u, d) {
			writeError(w, http.StatusForbidden, "hanya project manager atau Manager/Admin")
			return
		}
		for _, s := range anyList(d["signoffs"]) {
			if strField(s, "status") != "approved" {
				writeError(w, http.StatusConflict, "stakeholder "+strField(s, "name")+" belum menyetujui rencana")
				return
			}
		}
	}
	s, err := h.loadPmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	calc, err := h.pmCompute(r.Context(), d, s)
	if err != nil {
		serverError(w, err)
		return
	}
	if calc.BudgetStatus != "approved" {
		writeError(w, http.StatusConflict, "anggaran proyek belum disetujui")
		return
	}
	version := int64(1)
	if b, ok := d["baseline"].(map[string]any); ok {
		version = toInt(b["version"]) + 1
	}
	if err := h.snapshotBaseline(r.Context(), d, version); err != nil {
		serverError(w, err)
		return
	}
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "active"},
		{Path: "baseline", Value: map[string]any{"date": ymd(todayWIB()), "startDate": strField(d, "startDate"), "endDate": strField(d, "endDate"), "cost": calc.BAC, "version": version, "by": name, "note": in.Note}},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "baseline", st, "active", fmt.Sprintf("v%d %s", version, in.Note)))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "proyek tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SetBaseline: POST /api/pm/projects/{id}/baseline {note}
func (h *Handler) SetBaseline(w http.ResponseWriter, r *http.Request) { h.doBaseline(w, r, false) }

// Rebaseline: POST /api/pm/projects/{id}/rebaseline {note} (Manager/Admin)
func (h *Handler) Rebaseline(w http.ResponseWriter, r *http.Request) { h.doBaseline(w, r, true) }

// CompleteProject: POST /api/pm/projects/{id}/complete (Manager/Admin) — semua task selesai terverifikasi dan milestone tercapai.
func (h *Handler) CompleteProject(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPmProjects, "proyek tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	if st := strField(d, "status"); st != "active" {
		writeError(w, http.StatusConflict, "hanya proyek aktif yang dapat diselesaikan")
		return
	}
	s, err := h.loadPmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	c, err := h.pmCompute(r.Context(), d, s)
	if err != nil {
		serverError(w, err)
		return
	}
	var open []string
	for _, t := range c.Leaf {
		if toFloat(t["verifiedPct"]) < 100 || strField(t, "status") != "done" {
			open = append(open, strField(t, "wbsCode"))
		}
	}
	for _, m := range c.Milestones {
		if strField(m, "status") != "achieved" {
			open = append(open, "milestone "+strField(m, "name"))
		}
	}
	if len(open) > 0 {
		if len(open) > 8 {
			open = append(open[:8], "…")
		}
		writeError(w, http.StatusConflict, "pekerjaan belum tuntas: "+strings.Join(open, ", "))
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "completed"}, {Path: "completedDate", Value: ymd(todayWIB())},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "complete", "active", "completed", ""))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"active"}, ups); writeTxError(w, err, "proyek tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelProject: POST /api/pm/projects/{id}/cancel {note} (Manager/Admin)
func (h *Handler) CancelProject(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colPmProjects, "proyek tidak ditemukan", []string{"draft", "revision", "rejected", "pending_approval", "approved", "planning", "plan_review", "active"}, "cancelled", "cancel", true, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// Charter: GET /api/pm/projects/{id}/charter — project charter + WBS + milestone + anggaran untuk dicetak.
func (h *Handler) Charter(w http.ResponseWriter, r *http.Request) {
	p, msg, err := h.pmLoadProject(r.Context(), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusNotFound, msg)
		return
	}
	tasks, err := h.docsWhere(r.Context(), colPmTasks, "projectId", p["id"].(string))
	if err != nil {
		serverError(w, err)
		return
	}
	sortByWBS(tasks)
	ms, err := h.docsWhere(r.Context(), colPmMilestones, "projectId", p["id"].(string))
	if err != nil {
		serverError(w, err)
		return
	}
	sort.SliceStable(ms, func(i, j int) bool { return strField(ms[i], "dueDate") < strField(ms[j], "dueDate") })
	var budget map[string]any
	if bs, err := h.FS.Collection(colPmBudgets).Doc(p["id"].(string)).Get(r.Context()); err == nil {
		budget = bs.Data()
	}
	writeJSON(w, http.StatusOK, map[string]any{"project": p, "tasks": tasks, "milestones": ms, "budget": budget})
}

/* ------------------------------- change control ------------------------------- */

var changeTypes = []string{"schedule", "budget", "scope", "resource", "other"}

type pmChangeInput struct {
	ProjectID      string  `json:"projectId"`
	Type           string  `json:"type"`
	Title          string  `json:"title"`
	Reason         string  `json:"reason"`
	ImpactDays     int     `json:"impactDays"`
	ImpactCost     float64 `json:"impactCost"`
	RevenueDelta   float64 `json:"revenueDelta"`
	NewEndDate     string  `json:"newEndDate"`
	BudgetCategory string  `json:"budgetCategory"`
}

func (h *Handler) buildChange(ctx context.Context, in *pmChangeInput) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.ProjectID, in.Type, in.Title, in.Reason, in.NewEndDate, in.BudgetCategory = t(in.ProjectID), t(in.Type), t(in.Title), t(in.Reason), t(in.NewEndDate), t(in.BudgetCategory)
	p, msg, err := h.pmLoadProject(ctx, in.ProjectID)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	switch {
	case !pmWorkable(p):
		return nil, "change request hanya untuk proyek dalam fase perencanaan/aktif", nil
	case !inStrs(changeTypes, in.Type):
		return nil, "jenis perubahan tidak valid", nil
	case in.Title == "" || len(in.Title) > 200 || in.Reason == "" || len(in.Reason) > 2000:
		return nil, "judul wajib (maks 200) dan alasan wajib (maks 2000 karakter)", nil
	case in.ImpactDays < -3650 || in.ImpactDays > 3650 || badNumber(in.ImpactCost) || badNumber(in.RevenueDelta) || in.ImpactCost > 1e13 || in.ImpactCost < -1e13 || in.RevenueDelta > 1e13 || in.RevenueDelta < -1e13:
		return nil, "dampak jadwal/biaya/pendapatan tidak valid", nil
	case in.Type == "schedule" && (!okDate(in.NewEndDate) || in.NewEndDate < strField(p, "startDate")):
		return nil, "perubahan jadwal wajib menyertakan tanggal selesai baru yang valid (tidak sebelum mulai proyek)", nil
	case in.Type == "budget" && (in.ImpactCost == 0 || !inStrs(pmCostCategories, in.BudgetCategory)):
		return nil, "perubahan anggaran wajib berisi selisih biaya (tidak nol) dan kategori", nil
	}
	return map[string]any{
		"projectId": in.ProjectID, "projectNumber": strField(p, "projectNumber"), "projectName": strField(p, "name"), "type": in.Type, "name": in.Title, "title": in.Title, "reason": in.Reason,
		"impactDays": int64(in.ImpactDays), "impactCost": in.ImpactCost, "revenueDelta": in.RevenueDelta, "newEndDate": in.NewEndDate, "budgetCategory": in.BudgetCategory,
	}, "", nil
}

// ListChanges: GET /api/pm/changes?projectId=
func (h *Handler) ListChanges(w http.ResponseWriter, r *http.Request) {
	pid := r.URL.Query().Get("projectId")
	h.listCol(w, r, colPmChanges, func(m map[string]any) bool { return pid == "" || strField(m, "projectId") == pid })
}

// CreateChange: POST /api/pm/changes — nomor CH-YYYYMM-0001.
func (h *Handler) CreateChange(w http.ResponseWriter, r *http.Request) {
	var in pmChangeInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildChange(r.Context(), &in)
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
	ref, _, err := h.createNumbered(r.Context(), colPmChanges, "ch_"+period, "CH", period, "changeNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateChange: PUT /api/pm/changes/{id} — draft/revision/rejected.
func (h *Handler) UpdateChange(w http.ResponseWriter, r *http.Request) {
	var in pmChangeInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colPmChanges, "change request tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "change request berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	in.ProjectID = strField(old, "projectId")
	d, msg, err := h.buildChange(r.Context(), &in)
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
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "change request tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteChange: DELETE /api/pm/changes/{id} — draft/dibatalkan.
func (h *Handler) DeleteChange(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPmChanges, "change request tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "cancelled" {
		writeError(w, http.StatusConflict, "hanya change request draft/dibatalkan yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SubmitChange: POST /api/pm/changes/{id}/submit — approval (nilai = |dampak biaya|).
func (h *Handler) SubmitChange(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colPmChanges, "change request tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "change request berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	amt := toFloat(d["impactCost"])
	if amt < 0 {
		amt = -amt
	}
	ups, err := h.beginApproval(r.Context(), dtPMChange, d, u, name, amt, "")
	if err != nil {
		serverError(w, err)
		return
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "change request tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelChange: POST /api/pm/changes/{id}/cancel {note}
func (h *Handler) CancelChange(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colPmChanges, "change request tidak ditemukan", []string{"draft", "revision", "rejected", "pending_approval", "approved"}, "cancelled", "cancel", true, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ApplyChange: POST /api/pm/changes/{id}/apply — menerapkan perubahan yang sudah disetujui (jadwal akhir, anggaran, pendapatan).
func (h *Handler) ApplyChange(w http.ResponseWriter, r *http.Request) {
	if _, ok := noteFromBody(w, r, false); !ok {
		return
	}
	ref, c, ok := h.loadDoc(w, r, colPmChanges, "change request tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(c, "status"); st != "approved" {
		writeError(w, http.StatusConflict, "hanya change request yang disetujui yang dapat diterapkan (status: "+st+")")
		return
	}
	p, msg, err := h.pmLoadProject(r.Context(), strField(c, "projectId"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" || !pmWorkable(p) {
		writeError(w, http.StatusConflict, "proyek tidak ditemukan atau tidak dalam fase yang dapat diubah")
		return
	}
	u := middleware.FromContext(r.Context())
	if !h.pmIsPM(r.Context(), u, p) {
		writeError(w, http.StatusForbidden, "hanya project manager atau Manager/Admin yang menerapkan perubahan")
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	if err := h.txUpdateIf(r.Context(), ref, []string{"approved"}, []firestore.Update{{Path: "status", Value: "applied"}, {Path: "appliedAt", Value: now}, {Path: "updatedAt", Value: now}}); writeTxError(w, err, "change request tidak ditemukan") {
		return
	}
	revert := func() { _, _ = ref.Update(r.Context(), []firestore.Update{{Path: "status", Value: "approved"}}) }
	pref := h.FS.Collection(colPmProjects).Doc(strField(p, "id"))
	pups := []firestore.Update{{Path: "history", Value: appendHist(p, histEntry(u, name, "change", "", "", strField(c, "changeNumber")+" "+strField(c, "title")))}, {Path: "updatedAt", Value: now}}
	if strField(c, "type") == "schedule" && strField(c, "newEndDate") != "" {
		pups = append(pups, firestore.Update{Path: "endDate", Value: strField(c, "newEndDate")})
	}
	if rd := toFloat(c["revenueDelta"]); rd != 0 {
		pups = append(pups, firestore.Update{Path: "revenueAdjust", Value: toFloat(p["revenueAdjust"]) + rd})
	}
	if strField(c, "type") == "budget" {
		bref := h.FS.Collection(colPmBudgets).Doc(strField(p, "id"))
		bs, err := bref.Get(r.Context())
		if err != nil || strField(bs.Data(), "status") != "approved" {
			revert()
			writeError(w, http.StatusConflict, "anggaran proyek belum disetujui; perubahan anggaran tidak dapat diterapkan")
			return
		}
		adj := append(anyList(bs.Data()["adjustments"]), map[string]any{"changeId": ref.ID, "changeNumber": strField(c, "changeNumber"), "amount": toFloat(c["impactCost"]), "category": strField(c, "budgetCategory"), "date": ymd(todayWIB()), "reason": strField(c, "title")})
		if _, err := bref.Update(r.Context(), []firestore.Update{{Path: "adjustments", Value: toAnyList(adj)}, {Path: "updatedAt", Value: now}}); err != nil {
			revert()
			serverError(w, err)
			return
		}
	}
	if _, err := pref.Update(r.Context(), pups); err != nil {
		revert()
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
