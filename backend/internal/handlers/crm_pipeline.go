package handlers

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 8.3 Sales Pipeline. Opportunity: tahap prospecting -> qualification -> proposal -> negotiation, lalu won / lost (atau tetap open).
// Probabilitas per tahap diatur di pengaturan CRM (dapat di-override per peluang). Nilai pipeline = nilai x probabilitas.
// Won: diteruskan ke proses penjualan dengan menautkan/membuat customer (draft) dan opsional quotation.

var oppStages = []string{"prospecting", "qualification", "proposal", "negotiation"}
var lostReasons = []string{"price", "competitor", "timing", "budget", "no_response", "requirement", "other"}

type oppInput struct {
	Name                string   `json:"name"`
	CustomerID          string   `json:"customerId"`
	AccountName         string   `json:"accountName"`
	Stage               string   `json:"stage"`
	ExpectedClose       string   `json:"expectedClose"`
	OwnerName           string   `json:"ownerName"`
	NextStep            string   `json:"nextStep"`
	NextStepDate        string   `json:"nextStepDate"`
	CampaignID          string   `json:"campaignId"`
	Notes               string   `json:"notes"`
	Value               float64  `json:"value"`
	ProbabilityOverride *float64 `json:"probabilityOverride"`
}

func (h *Handler) prepareOpp(ctx context.Context, in *oppInput) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.Name, in.CustomerID, in.AccountName, in.Stage, in.ExpectedClose = t(in.Name), t(in.CustomerID), t(in.AccountName), t(in.Stage), t(in.ExpectedClose)
	in.OwnerName, in.NextStep, in.NextStepDate, in.CampaignID, in.Notes = t(in.OwnerName), t(in.NextStep), t(in.NextStepDate), t(in.CampaignID), t(in.Notes)
	if in.Stage == "" {
		in.Stage = "prospecting"
	}
	switch {
	case in.Name == "" || len(in.Name) > 200:
		return nil, "nama peluang wajib diisi (maks 200 karakter)", nil
	case in.CustomerID == "" && in.AccountName == "":
		return nil, "pilih customer atau isi nama prospek", nil
	case len(in.AccountName) > 200 || len(in.OwnerName) > 100 || len(in.NextStep) > 300 || len(in.Notes) > 1000:
		return nil, "isian terlalu panjang", nil
	case !validMoney(in.Value):
		return nil, "nilai estimasi tidak valid", nil
	case !inStrs(oppStages, in.Stage):
		return nil, "tahap harus prospecting, qualification, proposal, atau negotiation", nil
	case !okDate(in.ExpectedClose):
		return nil, "perkiraan tanggal penutupan wajib (YYYY-MM-DD)", nil
	case in.NextStepDate != "" && !okDate(in.NextStepDate):
		return nil, "tanggal langkah berikutnya tidak valid", nil
	case in.ProbabilityOverride != nil && (badNumber(*in.ProbabilityOverride) || *in.ProbabilityOverride < 0 || *in.ProbabilityOverride > 100):
		return nil, "probabilitas harus 0-100", nil
	}
	custName := ""
	if in.CustomerID != "" {
		c, msg, err := h.loadCustomer(ctx, in.CustomerID)
		if err != nil || msg != "" {
			return nil, msg, err
		}
		custName = strField(c, "name")
	}
	campName := ""
	if in.CampaignID != "" {
		if badID(in.CampaignID) {
			return nil, "kampanye tidak valid", nil
		}
		cs, err := h.FS.Collection(colCampaigns).Doc(in.CampaignID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "kampanye tidak ditemukan", nil
			}
			return nil, "", err
		}
		campName = strField(cs.Data(), "name")
	}
	s, err := h.loadCrmSettings(ctx)
	if err != nil {
		return nil, "", err
	}
	prob, override := s.stageProb(in.Stage), false
	if in.ProbabilityOverride != nil {
		prob, override = *in.ProbabilityOverride, true
	}
	acct := in.AccountName
	if custName != "" {
		acct = custName
	}
	return map[string]any{
		"name": in.Name, "customerId": in.CustomerID, "customerName": custName, "accountName": acct, "value": in.Value, "stage": in.Stage,
		"probability": prob, "probabilityOverridden": override, "expectedClose": in.ExpectedClose, "ownerName": in.OwnerName, "nextStep": in.NextStep,
		"nextStepDate": in.NextStepDate, "campaignId": in.CampaignID, "campaignName": campName, "notes": in.Notes,
	}, "", nil
}

func (h *Handler) insertOpp(ctx context.Context, d map[string]any, u *middleware.User, name string) (*firestore.DocumentRef, string, error) {
	if strField(d, "ownerName") == "" {
		d["ownerName"] = name
	}
	now := time.Now()
	d["status"] = "open"
	d["stageChangedAt"] = now
	d["history"] = []any{histEntry(u, name, "create", "", strField(d, "stage"), "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"], d["ownerUid"] = now, now, u.UID, name, u.UID
	period := strings.ReplaceAll(periodOf(ymd(todayWIB())), "-", "")
	return h.createNumbered(ctx, colOpps, "opp_"+period, "OP", period, "oppNumber", d)
}

// ListOpps: GET /api/crm/opportunities
func (h *Handler) ListOpps(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colOpps)
	if err != nil {
		serverError(w, err)
		return
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

// GetOpp: GET /api/crm/opportunities/{id}
func (h *Handler) GetOpp(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colOpps, "peluang tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateOpp: POST /api/crm/opportunities — peluang langsung dari kebutuhan pelanggan.
func (h *Handler) CreateOpp(w http.ResponseWriter, r *http.Request) {
	var in oppInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.prepareOpp(r.Context(), &in)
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
	ref, _, err := h.insertOpp(r.Context(), d, u, name)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateOpp: PUT /api/crm/opportunities/{id} — hanya peluang open.
func (h *Handler) UpdateOpp(w http.ResponseWriter, r *http.Request) {
	var in oppInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colOpps, "peluang tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(old, "status"); st != "open" {
		writeError(w, http.StatusConflict, "peluang berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	d, msg, err := h.prepareOpp(r.Context(), &in)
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
	ups := make([]firestore.Update, 0, len(d)+4)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	hist := appendHist(old, histEntry(u, name, "update", strField(old, "stage"), strField(d, "stage"), ""))
	if strField(old, "stage") != strField(d, "stage") {
		ups = append(ups, firestore.Update{Path: "stageChangedAt", Value: time.Now()})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: hist}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{"open"}, ups); writeTxError(w, err, "peluang tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteOpp: DELETE /api/crm/opportunities/{id} — hanya open.
func (h *Handler) DeleteOpp(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colOpps, "peluang tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "open" {
		writeError(w, http.StatusConflict, "hanya peluang open yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// MoveOppStage: POST /api/crm/opportunities/{id}/stage {stage, note, nextStep, nextStepDate}
func (h *Handler) MoveOppStage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Stage        string `json:"stage"`
		Note         string `json:"note"`
		NextStep     string `json:"nextStep"`
		NextStepDate string `json:"nextStepDate"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Stage, in.Note, in.NextStep, in.NextStepDate = strings.TrimSpace(in.Stage), strings.TrimSpace(in.Note), strings.TrimSpace(in.NextStep), strings.TrimSpace(in.NextStepDate)
	if !inStrs(oppStages, in.Stage) || len(in.Note) > 500 || len(in.NextStep) > 300 || (in.NextStepDate != "" && !okDate(in.NextStepDate)) {
		writeError(w, http.StatusBadRequest, "tahap tidak valid, catatan maks 500, langkah berikutnya maks 300 karakter, tanggal YYYY-MM-DD")
		return
	}
	s, err := h.loadCrmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	ref, d, ok := h.loadDoc(w, r, colOpps, "peluang tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	cur := strField(d, "stage")
	if st != "open" || cur == in.Stage {
		writeError(w, http.StatusConflict, "peluang harus open dan tahap baru berbeda dari tahap saat ini")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "stage", Value: in.Stage}, {Path: "probability", Value: s.stageProb(in.Stage)}, {Path: "probabilityOverridden", Value: false}, {Path: "stageChangedAt", Value: now},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "stage", cur, in.Stage, in.Note))}, {Path: "updatedAt", Value: now},
	}
	if in.NextStep != "" {
		ups = append(ups, firestore.Update{Path: "nextStep", Value: in.NextStep}, firestore.Update{Path: "nextStepDate", Value: in.NextStepDate})
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"open"}, ups); writeTxError(w, err, "peluang tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ReviewOpp: POST /api/crm/opportunities/{id}/review {risk, note} — tinjauan Manager.
func (h *Handler) ReviewOpp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Risk string `json:"risk"`
		Note string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Risk, in.Note = strings.TrimSpace(in.Risk), strings.TrimSpace(in.Note)
	if !inStrs([]string{"low", "medium", "high"}, in.Risk) || in.Note == "" || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "risiko harus low/medium/high dan catatan tinjauan wajib (maks 500 karakter)")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colOpps, "peluang tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "open" {
		writeError(w, http.StatusConflict, "hanya peluang open yang dapat ditinjau")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	reviews := append(anyList(d["reviews"]), map[string]any{"at": now, "by": name, "risk": in.Risk, "note": in.Note})
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "risk", Value: in.Risk}, {Path: "reviewNote", Value: in.Note}, {Path: "reviewedAt", Value: now}, {Path: "reviews", Value: toAnyList(reviews)},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "review", "", "", in.Risk+": "+in.Note))}, {Path: "updatedAt", Value: now},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// LoseOpp: POST /api/crm/opportunities/{id}/lose {reason, note}
func (h *Handler) LoseOpp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
		Note   string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Reason, in.Note = strings.TrimSpace(in.Reason), strings.TrimSpace(in.Note)
	if !inStrs(lostReasons, in.Reason) || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "alasan kalah tidak valid; catatan maks 500 karakter")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colOpps, "peluang tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "open" {
		writeError(w, http.StatusConflict, "peluang berstatus \""+st+"\" tidak dapat ditutup")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "lost"}, {Path: "lastStage", Value: strField(d, "stage")}, {Path: "probability", Value: 0.0}, {Path: "lostReason", Value: in.Reason}, {Path: "lostNote", Value: in.Note},
		{Path: "closedDate", Value: ymd(todayWIB())}, {Path: "closedAt", Value: now},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "lose", "open", "lost", in.Reason+" "+in.Note))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"open"}, ups); writeTxError(w, err, "peluang tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ReopenOpp: POST /api/crm/opportunities/{id}/reopen {note} — hanya peluang lost.
func (h *Handler) ReopenOpp(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	s, err := h.loadCrmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	ref, d, ok := h.loadDoc(w, r, colOpps, "peluang tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "lost" {
		writeError(w, http.StatusConflict, "hanya peluang lost yang dapat dibuka kembali")
		return
	}
	stage := strField(d, "lastStage")
	if !inStrs(oppStages, stage) {
		stage = "prospecting"
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "open"}, {Path: "stage", Value: stage}, {Path: "probability", Value: s.stageProb(stage)}, {Path: "stageChangedAt", Value: now},
		{Path: "lostReason", Value: firestore.Delete}, {Path: "closedDate", Value: firestore.Delete},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "reopen", "lost", "open", note))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"lost"}, ups); writeTxError(w, err, "peluang tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// WinOpp: POST /api/crm/opportunities/{id}/win {customerId, quotationId, finalValue, note}
// Tanpa customerId, customer baru (draft) dibuat dari data lead/prospek — dilengkapi dan disetujui di Customer Management.
func (h *Handler) WinOpp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CustomerID  string   `json:"customerId"`
		QuotationID string   `json:"quotationId"`
		FinalValue  *float64 `json:"finalValue"`
		Note        string   `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.CustomerID, in.QuotationID, in.Note = strings.TrimSpace(in.CustomerID), strings.TrimSpace(in.QuotationID), strings.TrimSpace(in.Note)
	if len(in.Note) > 500 || (in.FinalValue != nil && !validMoney(*in.FinalValue)) {
		writeError(w, http.StatusBadRequest, "catatan maks 500 karakter dan nilai akhir tidak valid")
		return
	}
	ref, opp, ok := h.loadDoc(w, r, colOpps, "peluang tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(opp, "status"); st != "open" {
		writeError(w, http.StatusConflict, "peluang berstatus \""+st+"\" tidak dapat dimenangkan")
		return
	}
	custID := firstNonEmpty(in.CustomerID, strField(opp, "customerId"))
	custName := strField(opp, "customerName")
	var newCust *customerInput
	if custID != "" {
		c, msg, err := h.loadCustomer(r.Context(), custID)
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		custName = strField(c, "name")
	} else {
		ci := customerInput{Type: "company", Name: strField(opp, "accountName")}
		if lid := strField(opp, "leadId"); lid != "" && !badID(lid) {
			if ls, err := h.FS.Collection(colLeads).Doc(lid).Get(r.Context()); err == nil {
				l := ls.Data()
				ci.ContactPerson, ci.Phone, ci.Email, ci.Region = strField(l, "name"), strField(l, "phone"), strField(l, "email"), strField(l, "region")
			}
		}
		block, _, err := h.customerDuplicates(r.Context(), ci.Name, "", ci.Email, ci.Phone, "")
		if err != nil {
			serverError(w, err)
			return
		}
		if len(block) > 0 {
			writeError(w, http.StatusConflict, "customer mirip sudah ada ("+strings.Join(block, "; ")+"); pilih customer tersebut pada kolom customer lalu ulangi")
			return
		}
		newCust = &ci
	}
	if in.QuotationID != "" {
		if badID(in.QuotationID) {
			writeError(w, http.StatusBadRequest, "quotation tidak valid")
			return
		}
		qs, err := h.FS.Collection(colQuotations).Doc(in.QuotationID).Get(r.Context())
		if err != nil {
			if isNotFound(err) {
				writeError(w, http.StatusBadRequest, "quotation tidak ditemukan")
				return
			}
			serverError(w, err)
			return
		}
		if custID != "" && strField(qs.Data(), "customerId") != custID {
			writeError(w, http.StatusBadRequest, "quotation bukan milik customer tersebut")
			return
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	// kunci peluang lebih dulu agar tidak dimenangkan ganda
	if err := h.txUpdateIf(r.Context(), ref, []string{"open"}, []firestore.Update{{Path: "status", Value: "won"}, {Path: "updatedAt", Value: now}}); writeTxError(w, err, "peluang tidak ditemukan") {
		return
	}
	newCustNo := ""
	if newCust != nil {
		if s, err := h.loadSalesSettings(r.Context()); err == nil {
			newCust.PaymentTermDays = s.DefaultTermDays
		}
		cd := newCust.fields()
		cd["status"], cd["duplicateWarnings"] = "draft", []string{}
		cd["history"] = []any{histEntry(u, name, "create", "", "draft", "Dari peluang "+strField(opp, "oppNumber"))}
		cd["createdAt"], cd["updatedAt"], cd["createdBy"], cd["createdByName"] = now, now, u.UID, name
		cref, no, err := h.createNumbered(r.Context(), colCustomers, "customers", "CUST", "", "code", cd)
		if err != nil {
			_, _ = ref.Update(r.Context(), []firestore.Update{{Path: "status", Value: "open"}})
			serverError(w, err)
			return
		}
		custID, custName, newCustNo = cref.ID, newCust.Name, no
	}
	final := toFloat(opp["value"])
	if in.FinalValue != nil {
		final = *in.FinalValue
	}
	ups := []firestore.Update{
		{Path: "stage", Value: "won"}, {Path: "lastStage", Value: strField(opp, "stage")}, {Path: "probability", Value: 100.0}, {Path: "finalValue", Value: final},
		{Path: "customerId", Value: custID}, {Path: "customerName", Value: custName}, {Path: "quotationId", Value: in.QuotationID}, {Path: "newCustomerCode", Value: newCustNo},
		{Path: "wonNote", Value: in.Note}, {Path: "closedDate", Value: ymd(todayWIB())}, {Path: "closedAt", Value: now},
		{Path: "history", Value: appendHist(opp, histEntry(u, name, "win", "open", "won", strings.TrimSpace(newCustNo+" "+in.Note)))},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* -------------------------------- dashboard -------------------------------- */

// PipelineSummary: GET /api/crm/pipeline/summary?owner=NAMA — nilai pipeline per tahap, forecast, win rate, funnel, peluang macet.
func (h *Handler) PipelineSummary(w http.ResponseWriter, r *http.Request) {
	owner := strings.TrimSpace(r.URL.Query().Get("owner"))
	s, err := h.loadCrmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	opps, err := h.listDocs(r.Context(), colOpps)
	if err != nil {
		serverError(w, err)
		return
	}
	leads, err := h.listDocs(r.Context(), colLeads)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	yearAgo := addDays(today, -365)
	type agg struct {
		Count    int64   `json:"count"`
		Value    float64 `json:"value"`
		Weighted float64 `json:"weighted"`
	}
	stages := map[string]*agg{}
	for _, st := range oppStages {
		stages[st] = &agg{}
	}
	forecast := map[string]*agg{}
	reached := make([]int64, len(oppStages))
	stageIdx := map[string]int{}
	for i, st := range oppStages {
		stageIdx[st] = i
	}
	var openCount, wonN, lostN int64
	var openValue, weighted, wonValue float64
	var cycleDays, cycleN float64
	lostBy := map[string]int64{}
	stalled := []map[string]any{}
	for _, o := range opps {
		if owner != "" && strField(o, "ownerName") != owner {
			continue
		}
		st := strField(o, "status")
		// funnel: tahap tertinggi yang pernah dicapai
		maxIdx := stageIdx[strField(o, "stage")]
		if st != "open" {
			maxIdx = stageIdx[strField(o, "lastStage")]
		}
		if st == "won" {
			maxIdx = len(oppStages) - 1
		}
		for _, hh := range anyList(o["history"]) {
			if i, ok := stageIdx[strField(hh, "to")]; ok && i > maxIdx {
				maxIdx = i
			}
		}
		for i := 0; i <= maxIdx && i < len(reached); i++ {
			reached[i]++
		}
		switch st {
		case "open":
			v, p := toFloat(o["value"]), toFloat(o["probability"])
			openCount++
			openValue += v
			weighted += v * p / 100
			a := stages[strField(o, "stage")]
			if a != nil {
				a.Count++
				a.Value += v
				a.Weighted += v * p / 100
			}
			if ec := strField(o, "expectedClose"); len(ec) >= 7 {
				f := forecast[ec[:7]]
				if f == nil {
					f = &agg{}
					forecast[ec[:7]] = f
				}
				f.Count++
				f.Value += v
				f.Weighted += v * p / 100
			}
			upd, _ := o["updatedAt"].(time.Time)
			idle := 0
			if !upd.IsZero() {
				idle = int(time.Since(upd).Hours() / 24)
			}
			overdue := strField(o, "expectedClose") < today
			if idle > s.StalledDays || overdue {
				reason := "tanpa pembaruan " + strconv.Itoa(idle) + " hari"
				if overdue {
					reason = "melewati perkiraan penutupan " + strField(o, "expectedClose")
				}
				stalled = append(stalled, map[string]any{"id": strField(o, "id"), "oppNumber": strField(o, "oppNumber"), "name": strField(o, "name"), "ownerName": strField(o, "ownerName"), "value": v, "stage": strField(o, "stage"), "reason": reason})
			}
		case "won":
			if strField(o, "closedDate") >= yearAgo {
				wonN++
				wonValue += toFloat(o["finalValue"])
				if cr, ok := o["createdAt"].(time.Time); ok {
					if ca, ok2 := o["closedAt"].(time.Time); ok2 {
						cycleDays += ca.Sub(cr).Hours() / 24
						cycleN++
					}
				}
			}
		case "lost":
			if strField(o, "closedDate") >= yearAgo {
				lostN++
				lostBy[strField(o, "lostReason")]++
			}
		}
	}
	var leadTotal, leadConverted, leadQualified int64
	for _, l := range leads {
		if owner != "" && strField(l, "ownerName") != owner {
			continue
		}
		leadTotal++
		switch strField(l, "status") {
		case "converted":
			leadConverted++
			leadQualified++
		case "qualified":
			leadQualified++
		}
	}
	pct1 := func(a, b float64) float64 {
		if b == 0 {
			return 0
		}
		return fmtMoney2(a / b * 100)
	}
	funnel := []map[string]any{}
	for i, st := range oppStages {
		conv := 0.0
		if i > 0 {
			conv = pct1(float64(reached[i]), float64(reached[i-1]))
		}
		funnel = append(funnel, map[string]any{"stage": st, "reached": reached[i], "conversionFromPrev": conv})
	}
	months := make([]string, 0, len(forecast))
	for m := range forecast {
		months = append(months, m)
	}
	sort.Strings(months)
	fc := []map[string]any{}
	for _, m := range months {
		f := forecast[m]
		fc = append(fc, map[string]any{"month": m, "count": f.Count, "value": f.Value, "weighted": fmtMoney2(f.Weighted)})
	}
	avgCycle := 0.0
	if cycleN > 0 {
		avgCycle = fmtMoney2(cycleDays / cycleN)
	}
	sort.Slice(stalled, func(i, j int) bool { return toFloat(stalled[i]["value"]) > toFloat(stalled[j]["value"]) })
	writeJSON(w, http.StatusOK, map[string]any{
		"stages": stages, "openCount": openCount, "openValue": openValue, "weightedValue": fmtMoney2(weighted),
		"won12m": wonN, "wonValue12m": wonValue, "lost12m": lostN, "winRate": pct1(float64(wonN), float64(wonN+lostN)), "avgCycleDays": avgCycle,
		"leadTotal": leadTotal, "leadQualified": leadQualified, "leadConverted": leadConverted, "leadConversionRate": pct1(float64(leadConverted), float64(leadTotal)),
		"funnel": funnel, "forecast": fc, "lostReasons": lostBy, "stalled": stalled, "stalledDays": s.StalledDays,
	})
}
