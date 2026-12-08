package handlers

import (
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

/* ------------------------------- pengaturan ------------------------------- */

// GetProcSettings: GET /api/procurement/settings
func (h *Handler) GetProcSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// PutProcSettings: PUT /api/procurement/settings (admin)
func (h *Handler) PutProcSettings(w http.ResponseWriter, r *http.Request) {
	var s procSettings
	if err := decode(w, r, &s); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := s.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	data := s.toMap()
	data["updatedAt"] = time.Now()
	data["updatedBy"] = middleware.FromContext(r.Context()).UID
	if _, err := h.FS.Collection(colProcSettings).Doc("main").Set(r.Context(), data); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

/* --------------------------- daftar user (approver) --------------------------- */

// ListProcUsers: GET /api/procurement/users — akun aktif (untuk memilih pemilik anggaran). Hanya data non-sensitif.
func (h *Handler) ListProcUsers(w http.ResponseWriter, r *http.Request) {
	it := h.FS.Collection("users").Documents(r.Context())
	defer it.Stop()
	out := []map[string]any{}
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
		if st := strField(d, "status"); st != "" && st != "active" {
			continue
		}
		if strField(d, "role_name") == "" {
			continue
		}
		out = append(out, map[string]any{
			"uid": s.Ref.ID, "name": strField(d, "name"), "email": strField(d, "email"), "role": strField(d, "role_name"),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(strField(out[i], "name")) < strings.ToLower(strField(out[j], "name"))
	})
	writeJSON(w, http.StatusOK, out)
}

/* -------------------------------- cost center -------------------------------- */

type costCenterInput struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	Department string `json:"department"`
	OwnerUID   string `json:"ownerUid"`
	Active     *bool  `json:"active"`
	Notes      string `json:"notes"`
}

func (in *costCenterInput) validate() string {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	in.Department = strings.TrimSpace(in.Department)
	in.OwnerUID = strings.TrimSpace(in.OwnerUID)
	in.Notes = strings.TrimSpace(in.Notes)
	switch {
	case in.Code == "" || len(in.Code) > 30 || strings.ContainsAny(in.Code, "/ "):
		return "kode cost center wajib diisi (maks 30 karakter, tanpa spasi atau /)"
	case in.Name == "" || len(in.Name) > 150:
		return "nama cost center wajib diisi (maks 150 karakter)"
	case len(in.Department) > 100 || len(in.Notes) > 500:
		return "departemen maks 100 dan catatan maks 500 karakter"
	case strings.Contains(in.OwnerUID, "/"):
		return "pemilik anggaran tidak valid"
	}
	return ""
}

func (h *Handler) ccFields(r *http.Request, in costCenterInput) (map[string]any, string, error) {
	d := map[string]any{
		"code": in.Code, "name": in.Name, "department": in.Department, "notes": in.Notes,
		"ownerUid": "", "ownerName": "", "ownerEmail": "", "active": in.Active == nil || *in.Active,
	}
	if in.OwnerUID != "" {
		snap, err := h.FS.Collection("users").Doc(in.OwnerUID).Get(r.Context())
		if err != nil {
			if isNotFound(err) {
				return nil, "pemilik anggaran (user) tidak ditemukan", nil
			}
			return nil, "", err
		}
		d["ownerUid"] = in.OwnerUID
		d["ownerName"] = strField(snap.Data(), "name")
		d["ownerEmail"] = strField(snap.Data(), "email")
	}
	return d, "", nil
}

func (h *Handler) ccCodeTaken(r *http.Request, code, excludeID string) (bool, error) {
	it := h.FS.Collection(colCostCenters).Where("code", "==", code).Limit(2).Documents(r.Context())
	defer it.Stop()
	for {
		s, err := it.Next()
		if err == iterator.Done {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if s.Ref.ID != excludeID {
			return true, nil
		}
	}
}

// ListCostCenters: GET /api/cost-centers
func (h *Handler) ListCostCenters(w http.ResponseWriter, r *http.Request) {
	it := h.FS.Collection(colCostCenters).Documents(r.Context())
	defer it.Stop()
	out := []map[string]any{}
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			serverError(w, err)
			return
		}
		out = append(out, snapToMap(s))
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "code") < strField(out[j], "code") })
	writeJSON(w, http.StatusOK, out)
}

// CreateCostCenter: POST /api/cost-centers
func (h *Handler) CreateCostCenter(w http.ResponseWriter, r *http.Request) {
	var in costCenterInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if taken, err := h.ccCodeTaken(r, in.Code, ""); err != nil {
		serverError(w, err)
		return
	} else if taken {
		writeError(w, http.StatusConflict, "kode cost center sudah dipakai")
		return
	}
	d, msg, err := h.ccFields(r, in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	now := time.Now()
	d["createdAt"], d["updatedAt"], d["createdBy"] = now, now, middleware.FromContext(r.Context()).UID
	ref, _, err := h.FS.Collection(colCostCenters).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateCostCenter: PUT /api/cost-centers/{id}
func (h *Handler) UpdateCostCenter(w http.ResponseWriter, r *http.Request) {
	var in costCenterInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, _, ok := h.loadDoc(w, r, colCostCenters, "cost center tidak ditemukan")
	if !ok {
		return
	}
	if taken, err := h.ccCodeTaken(r, in.Code, ref.ID); err != nil {
		serverError(w, err)
		return
	} else if taken {
		writeError(w, http.StatusConflict, "kode cost center sudah dipakai")
		return
	}
	d, msg, err := h.ccFields(r, in)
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

// DeleteCostCenter: DELETE /api/cost-centers/{id} — ditolak bila sudah dipakai dokumen.
func (h *Handler) DeleteCostCenter(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colCostCenters, "cost center tidak ditemukan")
	if !ok {
		return
	}
	for _, col := range []string{colPR, colPO, colBudgets} {
		it := h.FS.Collection(col).Where("costCenterId", "==", ref.ID).Limit(1).Documents(r.Context())
		_, err := it.Next()
		it.Stop()
		if err == nil {
			writeError(w, http.StatusConflict, "cost center sudah dipakai (PR/PO/anggaran); nonaktifkan saja")
			return
		}
		if err != iterator.Done {
			serverError(w, err)
			return
		}
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* ---------------------------------- anggaran ---------------------------------- */

// ListBudgets: GET /api/budgets?year=
func (h *Handler) ListBudgets(w http.ResponseWriter, r *http.Request) {
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	h.listCol(w, r, colBudgets, func(m map[string]any) bool {
		return year == 0 || int(toInt(m["year"])) == year
	})
}

// PutBudget: PUT /api/budgets/{costCenterId}/{year} {amount, notes}
func (h *Handler) PutBudget(w http.ResponseWriter, r *http.Request) {
	ccID := r.PathValue("costCenterId")
	year, err := strconv.Atoi(r.PathValue("year"))
	if err != nil || year < 2000 || year > 2100 {
		writeError(w, http.StatusBadRequest, "tahun anggaran tidak valid")
		return
	}
	var in struct {
		Amount float64 `json:"amount"`
		Notes  string  `json:"notes"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Notes = strings.TrimSpace(in.Notes)
	if !validMoney(in.Amount) || len(in.Notes) > 500 {
		writeError(w, http.StatusBadRequest, "nilai anggaran tidak valid atau catatan lebih dari 500 karakter")
		return
	}
	cc, msg, err := h.loadCostCenter(r.Context(), ccID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	ref := h.FS.Collection(colBudgets).Doc(fmt.Sprintf("%s_%d", ccID, year))
	if _, err := ref.Set(r.Context(), map[string]any{
		"costCenterId": ccID, "costCenterCode": strField(cc, "code"), "costCenterName": strField(cc, "name"),
		"year": int64(year), "amount": round2(in.Amount), "notes": in.Notes,
		"updatedAt": time.Now(), "updatedBy": u.UID, "updatedByEmail": u.Email,
	}, firestore.MergeAll); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteBudget: DELETE /api/budgets/{costCenterId}/{year}
func (h *Handler) DeleteBudget(w http.ResponseWriter, r *http.Request) {
	year, err := strconv.Atoi(r.PathValue("year"))
	if err != nil || badID(r.PathValue("costCenterId")) {
		writeError(w, http.StatusBadRequest, "anggaran tidak valid")
		return
	}
	if _, err := h.FS.Collection(colBudgets).Doc(fmt.Sprintf("%s_%d", r.PathValue("costCenterId"), year)).Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// BudgetCheck: GET /api/procurement/budget-check?costCenterId=&year=&amount=&excludePr=&excludePo=
// Dipakai FE untuk menampilkan ketersediaan anggaran sebelum dokumen diajukan.
func (h *Handler) BudgetCheck(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ccID := q.Get("costCenterId")
	year, err := strconv.Atoi(q.Get("year"))
	amount, _ := strconv.ParseFloat(q.Get("amount"), 64)
	if badID(ccID) || err != nil || year < 2000 || year > 2100 || badNumber(amount) || amount < 0 {
		writeError(w, http.StatusBadRequest, "parameter costCenterId, year, amount tidak valid")
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	excl := map[string]bool{}
	for _, id := range strings.Split(q.Get("excludePr"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			excl[id] = true
		}
	}
	b, err := h.budgetUsage(r.Context(), ccID, year, excl, q.Get("excludePo"))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, budgetInfo(b, year, amount, s.BudgetMode))
}

// BudgetReport: GET /api/procurement/reports/budget?year= — pemakaian anggaran per cost center.
func (h *Handler) BudgetReport(w http.ResponseWriter, r *http.Request) {
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	if year == 0 {
		year = todayWIB().Year()
	}
	ccs, err := h.listDocs(r.Context(), colCostCenters)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(ccs, func(i, j int) bool { return strField(ccs[i], "code") < strField(ccs[j], "code") })
	rows := []map[string]any{}
	var tBudget, tPR, tPO, tAct float64
	for _, cc := range ccs {
		id := strField(cc, "id")
		b, err := h.budgetUsage(r.Context(), id, year, nil, "")
		if err != nil {
			serverError(w, err)
			return
		}
		pct := 0.0
		if b.Budget > 0 {
			pct = round2(b.Used() / b.Budget * 100)
		}
		rows = append(rows, map[string]any{
			"costCenterId": id, "code": strField(cc, "code"), "name": strField(cc, "name"),
			"ownerName": strField(cc, "ownerName"), "active": cc["active"] != false,
			"defined": b.Defined, "budget": b.Budget, "prCommitted": b.PRCommitted, "poCommitted": b.POCommitted,
			"actual": b.Actual, "used": round2(b.Used()), "available": round2(b.Available()), "usedPct": pct,
		})
		tBudget += b.Budget
		tPR += b.PRCommitted
		tPO += b.POCommitted
		tAct += b.Actual
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"year": year, "rows": rows,
		"totals": map[string]any{
			"budget": round2(tBudget), "prCommitted": round2(tPR), "poCommitted": round2(tPO), "actual": round2(tAct),
			"available": round2(tBudget - tPR - tPO - tAct),
		},
	})
}

/* ------------------------------ aturan approval ------------------------------ */

type approvalRuleInput struct {
	DocType      string   `json:"docType"`
	Name         string   `json:"name"`
	MinAmount    float64  `json:"minAmount"`
	MaxAmount    float64  `json:"maxAmount"`
	CostCenterID string   `json:"costCenterId"`
	Category     string   `json:"category"`
	Steps        []string `json:"steps"`
	Active       *bool    `json:"active"`
}

func (in *approvalRuleInput) validate() string {
	in.Name = strings.TrimSpace(in.Name)
	in.Category = strings.TrimSpace(in.Category)
	in.CostCenterID = strings.TrimSpace(in.CostCenterID)
	if _, ok := procKinds[in.DocType]; !ok {
		return "jenis dokumen aturan tidak valid"
	}
	switch {
	case in.Name == "" || len(in.Name) > 100:
		return "nama aturan wajib diisi (maks 100 karakter)"
	case !validMoney(in.MinAmount) || !validMoney(in.MaxAmount):
		return "batas nominal tidak valid"
	case in.MaxAmount > 0 && in.MaxAmount <= in.MinAmount:
		return "nominal maksimum harus lebih besar dari minimum (0 = tanpa batas)"
	case len(in.Category) > 100 || strings.Contains(in.CostCenterID, "/"):
		return "kategori/cost center tidak valid"
	case len(in.Steps) == 0 || len(in.Steps) > 5:
		return "alur approval harus 1-5 tahap"
	}
	for _, s := range in.Steps {
		if !validApprover(s) {
			return "approver tidak dikenal: " + s
		}
	}
	return ""
}

func (in approvalRuleInput) fields() map[string]any {
	steps := make([]any, len(in.Steps))
	for i, s := range in.Steps {
		steps[i] = s
	}
	return map[string]any{
		"docType": in.DocType, "name": in.Name, "minAmount": in.MinAmount, "maxAmount": in.MaxAmount,
		"costCenterId": in.CostCenterID, "category": in.Category, "steps": steps,
		"active": in.Active == nil || *in.Active,
	}
}

// ListApprovalRules: GET /api/approval-rules
func (h *Handler) ListApprovalRules(w http.ResponseWriter, r *http.Request) {
	out, err := h.listDocs(r.Context(), colApprovalRules)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strField(out[i], "docType"), strField(out[j], "docType")
		if a != b {
			return a < b
		}
		return toFloat(out[i]["minAmount"]) < toFloat(out[j]["minAmount"])
	})
	writeJSON(w, http.StatusOK, out)
}

// CreateApprovalRule: POST /api/approval-rules
func (h *Handler) CreateApprovalRule(w http.ResponseWriter, r *http.Request) {
	var in approvalRuleInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	d := in.fields()
	now := time.Now()
	d["createdAt"], d["updatedAt"], d["createdBy"] = now, now, middleware.FromContext(r.Context()).UID
	ref, _, err := h.FS.Collection(colApprovalRules).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateApprovalRule: PUT /api/approval-rules/{id}
func (h *Handler) UpdateApprovalRule(w http.ResponseWriter, r *http.Request) {
	var in approvalRuleInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, _, ok := h.loadDoc(w, r, colApprovalRules, "aturan approval tidak ditemukan")
	if !ok {
		return
	}
	d := in.fields()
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

// DeleteApprovalRule: DELETE /api/approval-rules/{id}
func (h *Handler) DeleteApprovalRule(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colApprovalRules, "aturan approval tidak ditemukan")
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* ---------------------------- antrean approval ---------------------------- */

func procTitle(typ string, d map[string]any) string {
	switch typ {
	case dtPR:
		return strField(d, "purpose")
	case dtPO:
		return strField(d, "supplierName")
	case dtRFQ:
		return strField(d, "title")
	case dtGR:
		return strField(d, "poNumber") + " / " + strField(d, "supplierName")
	case dtInvoice:
		return strField(d, "supplierName") + " / " + strField(d, "supplierInvoiceNumber")
	case dtQuotation, dtSO:
		return strField(d, "customerName")
	case dtSReturn:
		return strField(d, "customerName") + " / " + strField(d, "soNumber")
	case dtCreditNote:
		return strField(d, "customerName") + " / " + strField(d, "invoiceNumber")
	}
	return strField(d, "name")
}

func procAmount(typ string, d map[string]any) float64 {
	switch typ {
	case dtPR:
		return toFloat(d["estimatedTotal"])
	case dtPO, dtInvoice, dtQuotation, dtSO, dtCreditNote:
		return toFloat(d["total"])
	case dtSReturn:
		return toFloat(d["totalValue"])
	case dtCampaign:
		return toFloat(d["budget"])
	case dtProject:
		return toFloat(d["estimatedCost"])
	case dtPMBudget:
		return toFloat(d["total"])
	case dtPMChange:
		if v := toFloat(d["impactCost"]); v < 0 {
			return -v
		} else {
			return v
		}
	case dtRFQ:
		return toFloat(d["awardedTotal"])
	case dtGR:
		return toFloat(d["receivedValue"])
	case dtStockDoc, dtTransfer, dtReplen:
		return toFloat(d["estimatedValue"])
	case dtCount:
		return toFloat(d["varianceValue"])
	}
	return 0
}

// ListApprovals: GET /api/procurement/approvals — semua dokumen yang sedang menunggu approval.
// canDecide=true bila pemanggil berwenang pada tahap yang sedang berjalan.
func (h *Handler) ListApprovals(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	type row struct {
		at time.Time
		m  map[string]any
	}
	var rows []row
	for _, kind := range procKinds {
		it := h.FS.Collection(kind.Col).Where("status", "==", "pending_approval").Documents(r.Context())
		for {
			s, err := it.Next()
			if err == iterator.Done {
				break
			}
			if err != nil {
				it.Stop()
				serverError(w, err)
				return
			}
			d := s.Data()
			steps, cur := approvalOf(d)
			if cur < 0 || cur >= len(steps) {
				continue
			}
			can := canDecideStep(steps[cur], u) && (strField(d, "createdBy") != u.UID || u.IsSuperAdmin())
			at, _ := d["submittedAt"].(time.Time)
			rows = append(rows, row{at: at, m: map[string]any{
				"type": kind.Type, "id": s.Ref.ID, "number": strField(d, kind.Number),
				"title": procTitle(kind.Type, d), "amount": procAmount(kind.Type, d),
				"costCenter": strField(d, "costCenterName"), "requestedBy": strField(d, "createdByName"),
				"submittedAt": at, "step": strField(steps[cur], "label"), "stepNo": cur + 1, "stepTotal": len(steps),
				"canDecide": can, "budgetCheck": d["budgetCheck"],
			}})
		}
		it.Stop()
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].at.After(rows[j].at) })
	out := make([]map[string]any, len(rows))
	for i := range rows {
		out[i] = rows[i].m
	}
	writeJSON(w, http.StatusOK, out)
}
