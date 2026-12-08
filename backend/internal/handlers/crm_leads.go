package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 8.1 Lead & Prospect Management.
// Status: new -> contacted -> qualified | unqualified | nurturing(ditunda) -> converted (jadi opportunity) ; closed.
// Kualifikasi memakai skor BANT (Budget, Authority, Need, Timeline; 25 poin masing-masing).

var leadSources = []string{"website", "campaign", "referral", "sales", "event", "other"}

type leadInput struct {
	Name           string  `json:"name"`
	Company        string  `json:"company"`
	Phone          string  `json:"phone"`
	Email          string  `json:"email"`
	Source         string  `json:"source"`
	CampaignID     string  `json:"campaignId"`
	ReferredBy     string  `json:"referredBy"`
	Need           string  `json:"need"`
	Region         string  `json:"region"`
	OwnerName      string  `json:"ownerName"`
	EstimatedValue float64 `json:"estimatedValue"`
	NextFollowUp   string  `json:"nextFollowUp"`
	FollowUpNote   string  `json:"followUpNote"`
}

func (in *leadInput) validate() string {
	t := strings.TrimSpace
	in.Name, in.Company, in.Phone, in.Email, in.Source, in.CampaignID = t(in.Name), t(in.Company), t(in.Phone), t(in.Email), t(in.Source), t(in.CampaignID)
	in.ReferredBy, in.Need, in.Region, in.OwnerName, in.NextFollowUp, in.FollowUpNote = t(in.ReferredBy), t(in.Need), t(in.Region), t(in.OwnerName), t(in.NextFollowUp), t(in.FollowUpNote)
	switch {
	case in.Name == "" || len(in.Name) > 150:
		return "nama kontak wajib diisi (maks 150 karakter)"
	case len(in.Company) > 200 || len(in.Phone) > 50 || len(in.ReferredBy) > 150 || len(in.Region) > 100 || len(in.OwnerName) > 100:
		return "isian terlalu panjang (perusahaan 200, telepon 50, referral 150, wilayah/PIC 100)"
	case in.Phone == "" && in.Email == "":
		return "isi telepon atau email agar lead dapat dihubungi"
	case !inStrs(leadSources, in.Source):
		return "sumber lead harus website, campaign, referral, sales, event, atau other"
	case in.Source == "referral" && in.ReferredBy == "":
		return "isi nama pemberi referral"
	case len(in.Need) > 1000 || len(in.FollowUpNote) > 500:
		return "kebutuhan maks 1000 dan catatan tindak lanjut maks 500 karakter"
	case !validMoney(in.EstimatedValue):
		return "estimasi nilai tidak valid"
	case in.NextFollowUp != "" && !okDate(in.NextFollowUp):
		return "tanggal tindak lanjut harus berformat YYYY-MM-DD"
	}
	if in.Email != "" {
		if _, err := mail.ParseAddress(in.Email); err != nil || len(in.Email) > 150 {
			return "format email tidak valid"
		}
	}
	return ""
}

// prepareLead memvalidasi, memeriksa duplikasi, dan menyusun field lead. Mengembalikan (field, pesan, error).
func (h *Handler) prepareLead(ctx context.Context, in *leadInput, excludeID string) (map[string]any, string, error) {
	if msg := in.validate(); msg != "" {
		return nil, msg, nil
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
	leads, err := h.listDocs(ctx, colLeads)
	if err != nil {
		return nil, "", err
	}
	ne, np := strings.ToLower(in.Email), digitsOnly(in.Phone)
	for _, l := range leads {
		if strField(l, "id") == excludeID || strField(l, "status") == "closed" {
			continue
		}
		if ne != "" && strings.ToLower(strField(l, "email")) == ne {
			return nil, "email sudah dipakai lead " + strField(l, "leadNumber") + " (" + strField(l, "name") + ")", nil
		}
		if len(np) >= 8 && digitsOnly(strField(l, "phone")) == np {
			return nil, "telepon sudah dipakai lead " + strField(l, "leadNumber") + " (" + strField(l, "name") + ")", nil
		}
	}
	warn := []string{}
	custs, err := h.listDocs(ctx, colCustomers)
	if err != nil {
		return nil, "", err
	}
	for _, c := range custs {
		if (ne != "" && strings.ToLower(strField(c, "email")) == ne) || (len(np) >= 8 && digitsOnly(strField(c, "phone")) == np) {
			warn = append(warn, "sudah menjadi customer "+strField(c, "code")+" "+strField(c, "name"))
		}
	}
	return map[string]any{
		"name": in.Name, "company": in.Company, "phone": in.Phone, "email": in.Email, "source": in.Source, "campaignId": in.CampaignID, "campaignName": campName,
		"referredBy": in.ReferredBy, "need": in.Need, "region": in.Region, "ownerName": in.OwnerName, "estimatedValue": in.EstimatedValue,
		"nextFollowUp": in.NextFollowUp, "followUpNote": in.FollowUpNote, "duplicateWarnings": warn,
	}, "", nil
}

// insertLead menyimpan lead baru (dipakai form lead dan respons kampanye).
func (h *Handler) insertLead(ctx context.Context, d map[string]any, u *middleware.User, name string) (*firestore.DocumentRef, string, error) {
	if strField(d, "ownerName") == "" {
		d["ownerName"] = name
	}
	now := time.Now()
	d["status"] = "new"
	d["history"] = []any{histEntry(u, name, "create", "", "new", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"], d["ownerUid"] = now, now, u.UID, name, u.UID
	period := strings.ReplaceAll(periodOf(ymd(todayWIB())), "-", "")
	return h.createNumbered(ctx, colLeads, "ld_"+period, "LD", period, "leadNumber", d)
}

// ListLeads: GET /api/crm/leads
func (h *Handler) ListLeads(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colLeads)
	if err != nil {
		serverError(w, err)
		return
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

// GetLead: GET /api/crm/leads/{id}
func (h *Handler) GetLead(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colLeads, "lead tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateLead: POST /api/crm/leads — nomor LD-YYYYMM-0001.
func (h *Handler) CreateLead(w http.ResponseWriter, r *http.Request) {
	var in leadInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.prepareLead(r.Context(), &in, "")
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
	ref, _, err := h.insertLead(r.Context(), d, u, name)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateLead: PUT /api/crm/leads/{id} — selama belum dikonversi/ditutup.
func (h *Handler) UpdateLead(w http.ResponseWriter, r *http.Request) {
	var in leadInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colLeads, "lead tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if st == "converted" || st == "closed" {
		writeError(w, http.StatusConflict, "lead berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	d, msg, err := h.prepareLead(r.Context(), &in, ref.ID)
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
	if err := h.txUpdateIf(r.Context(), ref, []string{"new", "contacted", "qualified", "unqualified", "nurturing"}, ups); writeTxError(w, err, "lead tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteLead: DELETE /api/crm/leads/{id} — hanya lead baru/ditutup/tidak qualified, dan bukan hasil konversi.
func (h *Handler) DeleteLead(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colLeads, "lead tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"new", "closed", "unqualified"}, st) {
		writeError(w, http.StatusConflict, "lead berstatus \""+st+"\" tidak dapat dihapus (tutup saja)")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetLeadStatus: POST /api/crm/leads/{id}/status {status: contacted|closed, note}
func (h *Handler) SetLeadStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Status, in.Note = strings.TrimSpace(in.Status), strings.TrimSpace(in.Note)
	if !inStrs([]string{"contacted", "closed"}, in.Status) || len(in.Note) > 500 || (in.Status == "closed" && in.Note == "") {
		writeError(w, http.StatusBadRequest, "status harus contacted atau closed; alasan penutupan wajib (maks 500 karakter)")
		return
	}
	allowed := []string{"new", "nurturing", "contacted"}
	if in.Status == "closed" {
		allowed = []string{"new", "contacted", "qualified", "unqualified", "nurturing"}
	}
	ref, d, ok := h.loadDoc(w, r, colLeads, "lead tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs(allowed, st) || st == in.Status {
		writeError(w, http.StatusConflict, "lead berstatus \""+st+"\" tidak dapat diubah menjadi \""+in.Status+"\"")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: in.Status}, {Path: "statusNote", Value: in.Note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "status", st, in.Status, in.Note))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, allowed, ups); writeTxError(w, err, "lead tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SetLeadFollowUp: POST /api/crm/leads/{id}/followup {date, note} — rencana tindak lanjut.
func (h *Handler) SetLeadFollowUp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date string `json:"date"`
		Note string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Date, in.Note = strings.TrimSpace(in.Date), strings.TrimSpace(in.Note)
	if !okDate(in.Date) || in.Note == "" || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "tanggal (YYYY-MM-DD) dan rencana tindak lanjut wajib diisi (maks 500 karakter)")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colLeads, "lead tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st == "converted" || st == "closed" {
		writeError(w, http.StatusConflict, "lead sudah "+st)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "nextFollowUp", Value: in.Date}, {Path: "followUpNote", Value: in.Note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "followup", st, st, in.Date+": "+in.Note))}, {Path: "updatedAt", Value: time.Now()},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// QualifyLead: POST /api/crm/leads/{id}/qualify {budget,authority,need,timeline,note,result: qualified|unqualified|nurturing}
func (h *Handler) QualifyLead(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Budget    bool   `json:"budget"`
		Authority bool   `json:"authority"`
		Need      bool   `json:"need"`
		Timeline  bool   `json:"timeline"`
		Note      string `json:"note"`
		Result    string `json:"result"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note, in.Result = strings.TrimSpace(in.Note), strings.TrimSpace(in.Result)
	if !inStrs([]string{"qualified", "unqualified", "nurturing"}, in.Result) || len(in.Note) > 500 || (in.Result != "qualified" && in.Note == "") {
		writeError(w, http.StatusBadRequest, "hasil harus qualified/unqualified/nurturing; alasan wajib untuk unqualified dan nurturing (maks 500 karakter)")
		return
	}
	score := 0
	for _, b := range []bool{in.Budget, in.Authority, in.Need, in.Timeline} {
		if b {
			score += 25
		}
	}
	s, err := h.loadCrmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if in.Result == "qualified" && score < s.MinQualifyScore {
		writeError(w, http.StatusConflict, fmt.Sprintf("skor kualifikasi %d di bawah minimum %d; nyatakan nurturing/unqualified atau lengkapi kriteria", score, s.MinQualifyScore))
		return
	}
	ref, d, ok := h.loadDoc(w, r, colLeads, "lead tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"new", "contacted", "qualified", "unqualified", "nurturing"}, st) {
		writeError(w, http.StatusConflict, "lead berstatus \""+st+"\" tidak dapat dikualifikasi")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	q := map[string]any{"budget": in.Budget, "authority": in.Authority, "need": in.Need, "timeline": in.Timeline, "score": int64(score), "note": in.Note, "by": name, "at": now}
	ups := []firestore.Update{
		{Path: "status", Value: in.Result}, {Path: "qualification", Value: q}, {Path: "qualifiedAt", Value: now},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "qualify", st, in.Result, fmt.Sprintf("skor %d. %s", score, in.Note)))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"new", "contacted", "qualified", "unqualified", "nurturing"}, ups); writeTxError(w, err, "lead tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ConvertLead: POST /api/crm/leads/{id}/convert {name, value, expectedClose, customerId, note} — membuat opportunity.
func (h *Handler) ConvertLead(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name          string   `json:"name"`
		Value         *float64 `json:"value"`
		ExpectedClose string   `json:"expectedClose"`
		CustomerID    string   `json:"customerId"`
		Note          string   `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, lead, ok := h.loadDoc(w, r, colLeads, "lead tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(lead, "status"); st != "qualified" {
		writeError(w, http.StatusConflict, "hanya lead berstatus qualified yang dapat dikonversi (status: "+st+")")
		return
	}
	acct := firstNonEmpty(strField(lead, "company"), strField(lead, "name"))
	oi := oppInput{
		Name: firstNonEmpty(strings.TrimSpace(in.Name), "Peluang "+acct), CustomerID: strings.TrimSpace(in.CustomerID), AccountName: acct, Stage: "qualification",
		ExpectedClose: firstNonEmpty(strings.TrimSpace(in.ExpectedClose), addDays(ymd(todayWIB()), 30)), OwnerName: strField(lead, "ownerName"), NextStep: strField(lead, "followUpNote"),
		NextStepDate: strField(lead, "nextFollowUp"), CampaignID: strField(lead, "campaignId"), Notes: strField(lead, "need"), Value: toFloat(lead["estimatedValue"]),
	}
	if in.Value != nil {
		oi.Value = *in.Value
	}
	if oi.NextStepDate != "" && oi.NextStepDate < ymd(todayWIB()) {
		oi.NextStepDate = ""
	}
	d, msg, err := h.prepareOpp(r.Context(), &oi)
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
	lock := []firestore.Update{{Path: "status", Value: "converted"}, {Path: "updatedAt", Value: time.Now()}}
	if err := h.txUpdateIf(r.Context(), ref, []string{"qualified"}, lock); writeTxError(w, err, "lead tidak ditemukan") {
		return
	}
	d["leadId"], d["leadNumber"] = ref.ID, strField(lead, "leadNumber")
	opRef, opNo, err := h.insertOpp(r.Context(), d, u, name)
	if err != nil {
		_, _ = ref.Update(r.Context(), []firestore.Update{{Path: "status", Value: "qualified"}})
		serverError(w, err)
		return
	}
	_, _ = ref.Update(r.Context(), []firestore.Update{
		{Path: "opportunityId", Value: opRef.ID}, {Path: "opportunityNumber", Value: opNo}, {Path: "convertedAt", Value: time.Now()},
		{Path: "history", Value: appendHist(lead, histEntry(u, name, "convert", "qualified", "converted", opNo+" "+strings.TrimSpace(in.Note)))},
	})
	h.writeDoc(w, r, opRef, http.StatusCreated)
}
