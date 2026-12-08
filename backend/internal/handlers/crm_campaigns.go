package handlers

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 8.5 Campaign Management.
// Status: draft -> pending_approval -> approved -> running -> completed ; rejected | revision | cancelled.
// Target dibentuk dari segmen (customer aktif dan/atau lead) lalu respons dicatat; lead/opportunity hasil kampanye ditautkan lewat campaignId.

var campaignChannels = []string{"email", "whatsapp", "sms", "social", "event", "ads", "call", "other"}

type segmentInput struct {
	Region           string  `json:"region"`
	Segment          string  `json:"segment"`
	InactiveDays     int     `json:"inactiveDays"`  // customer yang tidak membeli > hari ini (0 = abaikan)
	MinRevenue12m    float64 `json:"minRevenue12m"` // customer dengan nilai pembelian 12 bulan >= ini
	IncludeCustomers bool    `json:"includeCustomers"`
	IncludeLeads     bool    `json:"includeLeads"`
}

type campaignInput struct {
	Name          string       `json:"name"`
	Objective     string       `json:"objective"`
	Content       string       `json:"content"`
	StartDate     string       `json:"startDate"`
	EndDate       string       `json:"endDate"`
	OwnerName     string       `json:"ownerName"`
	Notes         string       `json:"notes"`
	TargetLeads   int          `json:"targetLeads"`
	TargetRevenue float64      `json:"targetRevenue"`
	Budget        float64      `json:"budget"`
	Channels      []string     `json:"channels"`
	Segment       segmentInput `json:"segment"`
}

func (in *campaignInput) validate() string {
	t := strings.TrimSpace
	in.Name, in.Objective, in.Content, in.StartDate, in.EndDate, in.OwnerName, in.Notes = t(in.Name), t(in.Objective), t(in.Content), t(in.StartDate), t(in.EndDate), t(in.OwnerName), t(in.Notes)
	in.Segment.Region, in.Segment.Segment = t(in.Segment.Region), t(in.Segment.Segment)
	switch {
	case in.Name == "" || len(in.Name) > 200:
		return "nama kampanye wajib diisi (maks 200 karakter)"
	case in.Objective == "" || len(in.Objective) > 1000 || len(in.Content) > 3000 || len(in.Notes) > 1000:
		return "tujuan wajib (maks 1000); konten maks 3000; catatan maks 1000 karakter"
	case in.OwnerName == "" || len(in.OwnerName) > 100:
		return "penanggung jawab wajib (maks 100 karakter)"
	case !okDate(in.StartDate) || !okDate(in.EndDate) || in.EndDate < in.StartDate:
		return "jadwal tidak valid: tanggal mulai/selesai YYYY-MM-DD dan selesai tidak boleh sebelum mulai"
	case in.TargetLeads < 0 || in.TargetLeads > 1_000_000 || !validMoney(in.TargetRevenue) || !validMoney(in.Budget):
		return "target lead, target pendapatan, dan anggaran tidak valid"
	case len(in.Channels) == 0 || len(in.Channels) > len(campaignChannels):
		return "pilih minimal satu kanal pemasaran"
	case !in.Segment.IncludeCustomers && !in.Segment.IncludeLeads:
		return "segmen harus mencakup customer dan/atau lead"
	case in.Segment.InactiveDays < 0 || in.Segment.InactiveDays > 3650 || !validMoney(in.Segment.MinRevenue12m) || len(in.Segment.Region) > 100 || len(in.Segment.Segment) > 100:
		return "kriteria segmen tidak valid"
	}
	seen := map[string]bool{}
	for _, c := range in.Channels {
		if !inStrs(campaignChannels, c) || seen[c] {
			return "kanal tidak valid atau terduplikasi: " + c
		}
		seen[c] = true
	}
	return ""
}

func (in *campaignInput) fields() map[string]any {
	ch := make([]any, len(in.Channels))
	for i, c := range in.Channels {
		ch[i] = c
	}
	return map[string]any{
		"name": in.Name, "objective": in.Objective, "content": in.Content, "startDate": in.StartDate, "endDate": in.EndDate, "ownerName": in.OwnerName, "notes": in.Notes,
		"targetLeads": int64(in.TargetLeads), "targetRevenue": in.TargetRevenue, "budget": in.Budget, "channels": ch,
		"segment": map[string]any{
			"region": in.Segment.Region, "segment": in.Segment.Segment, "inactiveDays": int64(in.Segment.InactiveDays), "minRevenue12m": in.Segment.MinRevenue12m,
			"includeCustomers": in.Segment.IncludeCustomers, "includeLeads": in.Segment.IncludeLeads,
		},
	}
}

// ListCampaigns: GET /api/crm/campaigns
func (h *Handler) ListCampaigns(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colCampaigns)
	if err != nil {
		serverError(w, err)
		return
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

// GetCampaign: GET /api/crm/campaigns/{id}
func (h *Handler) GetCampaign(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCampaigns, "kampanye tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateCampaign: POST /api/crm/campaigns — nomor CP-YYYYMM-0001.
func (h *Handler) CreateCampaign(w http.ResponseWriter, r *http.Request) {
	var in campaignInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	d := in.fields()
	d["status"], d["targetCount"], d["actualCost"] = "draft", int64(0), 0.0
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	period := strings.ReplaceAll(periodOf(ymd(todayWIB())), "-", "")
	ref, _, err := h.createNumbered(r.Context(), colCampaigns, "cp_"+period, "CP", period, "campaignNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateCampaign: PUT /api/crm/campaigns/{id} — draft/revision/rejected. Perubahan segmen mengosongkan daftar target (buat ulang).
func (h *Handler) UpdateCampaign(w http.ResponseWriter, r *http.Request) {
	var in campaignInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colCampaigns, "kampanye tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "kampanye berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	d := in.fields()
	ups := make([]firestore.Update, 0, len(d)+3)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "kampanye tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteCampaign: DELETE /api/crm/campaigns/{id} — draft/dibatalkan; target ikut dihapus.
func (h *Handler) DeleteCampaign(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCampaigns, "kampanye tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "cancelled" {
		writeError(w, http.StatusConflict, "hanya kampanye draft/dibatalkan yang dapat dihapus")
		return
	}
	if err := h.clearTargets(r, ref.ID, false); err != nil {
		serverError(w, err)
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// clearTargets menghapus target kampanye (hanya yang belum direspons bila onlyPending).
func (h *Handler) clearTargets(r *http.Request, campID string, onlyPending bool) error {
	list, err := h.docsWhere(r.Context(), colCampTargets, "campaignId", campID)
	if err != nil {
		return err
	}
	batch := h.FS.Batch()
	n := 0
	for _, t := range list {
		if onlyPending && strField(t, "status") != "pending" {
			continue
		}
		batch.Delete(h.FS.Collection(colCampTargets).Doc(strField(t, "id")))
		n++
		if n == 400 {
			if _, err := batch.Commit(r.Context()); err != nil {
				return err
			}
			batch, n = h.FS.Batch(), 0
		}
	}
	if n > 0 {
		_, err = batch.Commit(r.Context())
	}
	return err
}

// GenerateTargets: POST /api/crm/campaigns/{id}/targets/generate — membentuk daftar target dari segmen (target pending diganti).
func (h *Handler) GenerateTargets(w http.ResponseWriter, r *http.Request) {
	if _, ok := noteFromBody(w, r, false); !ok {
		return
	}
	ref, c, ok := h.loadDoc(w, r, colCampaigns, "kampanye tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(c, "status"); !inStrs([]string{"draft", "revision", "rejected", "approved"}, st) {
		writeError(w, http.StatusConflict, "daftar target hanya dapat dibentuk sebelum kampanye berjalan (status: "+st+")")
		return
	}
	seg, _ := c["segment"].(map[string]any)
	region, segment := strings.ToLower(strField(seg, "region")), strings.ToLower(strField(seg, "segment"))
	inactive, minRev := int(toInt(seg["inactiveDays"])), toFloat(seg["minRevenue12m"])
	today := ymd(todayWIB())
	type tgt struct{ kind, id, name, contact, region string }
	var list []tgt
	if seg["includeCustomers"] == true {
		custs, err := h.listDocs(r.Context(), colCustomers)
		if err != nil {
			serverError(w, err)
			return
		}
		stats, err := h.customerSalesStats(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		for _, cu := range custs {
			if st := strField(cu, "status"); st != "" && st != "active" {
				continue
			}
			if (region != "" && strings.ToLower(strField(cu, "region")) != region) || (segment != "" && strings.ToLower(strField(cu, "segment")) != segment) {
				continue
			}
			cs := stats[strField(cu, "id")]
			if inactive > 0 && cs != nil && daysBetween(cs.Last, today) <= inactive {
				continue
			}
			if inactive > 0 && cs == nil {
				continue // belum pernah membeli: bukan sasaran reaktivasi
			}
			if minRev > 0 && (cs == nil || cs.Rev12 < minRev) {
				continue
			}
			list = append(list, tgt{"customer", strField(cu, "id"), strField(cu, "name"), firstNonEmpty(strField(cu, "email"), strField(cu, "phone")), strField(cu, "region")})
		}
	}
	if seg["includeLeads"] == true {
		leads, err := h.listDocs(r.Context(), colLeads)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, l := range leads {
			if !inStrs([]string{"new", "contacted", "qualified", "nurturing"}, strField(l, "status")) {
				continue
			}
			if region != "" && strings.ToLower(strField(l, "region")) != region {
				continue
			}
			list = append(list, tgt{"lead", strField(l, "id"), firstNonEmpty(strField(l, "company"), strField(l, "name")), firstNonEmpty(strField(l, "email"), strField(l, "phone")), strField(l, "region")})
		}
	}
	if len(list) > 1000 {
		writeError(w, http.StatusBadRequest, "segmen menghasilkan lebih dari 1000 target; persempit kriteria")
		return
	}
	// pertahankan target yang sudah direspons; ganti yang pending
	existing, err := h.docsWhere(r.Context(), colCampTargets, "campaignId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	kept := map[string]bool{}
	for _, e := range existing {
		if strField(e, "status") != "pending" {
			kept[strField(e, "kind")+"|"+strField(e, "refId")] = true
		}
	}
	if err := h.clearTargets(r, ref.ID, true); err != nil {
		serverError(w, err)
		return
	}
	batch, n, added := h.FS.Batch(), 0, 0
	for _, t := range list {
		if kept[t.kind+"|"+t.id] {
			continue
		}
		batch.Create(h.FS.Collection(colCampTargets).NewDoc(), map[string]any{
			"campaignId": ref.ID, "kind": t.kind, "refId": t.id, "name": t.name, "contact": t.contact, "region": t.region, "status": "pending", "createdAt": time.Now(),
		})
		n++
		added++
		if n == 400 {
			if _, err := batch.Commit(r.Context()); err != nil {
				serverError(w, err)
				return
			}
			batch, n = h.FS.Batch(), 0
		}
	}
	if n > 0 {
		if _, err := batch.Commit(r.Context()); err != nil {
			serverError(w, err)
			return
		}
	}
	total := int64(added + len(kept))
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	st := strField(c, "status")
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "targetCount", Value: total}, {Path: "targetsGeneratedAt", Value: time.Now()},
		{Path: "history", Value: appendHist(c, histEntry(u, name, "targets", st, st, "target dibentuk: "+strconv.FormatInt(total, 10)))},
		{Path: "updatedAt", Value: time.Now()},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ListTargets: GET /api/crm/campaigns/{id}/targets
func (h *Handler) ListCampaignTargets(w http.ResponseWriter, r *http.Request) {
	list, err := h.docsWhere(r.Context(), colCampTargets, "campaignId", r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	sort.SliceStable(list, func(i, j int) bool { return strField(list[i], "name") < strField(list[j], "name") })
	writeJSON(w, http.StatusOK, list)
}

// SubmitCampaign: POST /api/crm/campaigns/{id}/submit — pemeriksaan & persetujuan (anggaran sebagai nilai approval).
func (h *Handler) SubmitCampaign(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCampaigns, "kampanye tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "kampanye berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	if toInt(d["targetCount"]) == 0 {
		writeError(w, http.StatusBadRequest, "bentuk daftar target dari segmen terlebih dahulu")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups, err := h.beginApproval(r.Context(), dtCampaign, d, u, name, toFloat(d["budget"]), "")
	if err != nil {
		serverError(w, err)
		return
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "kampanye tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

func (h *Handler) campaignAct(w http.ResponseWriter, r *http.Request, allowed []string, to, action string, needNote bool) {
	ref, _, ok := h.sdTransition(w, r, colCampaigns, "kampanye tidak ditemukan", allowed, to, action, needNote, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// StartCampaign: POST /api/crm/campaigns/{id}/start
func (h *Handler) StartCampaign(w http.ResponseWriter, r *http.Request) {
	h.campaignAct(w, r, []string{"approved"}, "running", "start", false)
}

// CompleteCampaign: POST /api/crm/campaigns/{id}/complete
func (h *Handler) CompleteCampaign(w http.ResponseWriter, r *http.Request) {
	h.campaignAct(w, r, []string{"running"}, "completed", "complete", false)
}

// CancelCampaign: POST /api/crm/campaigns/{id}/cancel {note}
func (h *Handler) CancelCampaign(w http.ResponseWriter, r *http.Request) {
	h.campaignAct(w, r, []string{"draft", "revision", "rejected", "pending_approval", "approved", "running"}, "cancelled", "cancel", true)
}

// SetCampaignCost: POST /api/crm/campaigns/{id}/cost {actualCost}
func (h *Handler) SetCampaignCost(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ActualCost float64 `json:"actualCost"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !validMoney(in.ActualCost) {
		writeError(w, http.StatusBadRequest, "biaya aktual tidak valid")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colCampaigns, "kampanye tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "running" && st != "completed" {
		writeError(w, http.StatusConflict, "biaya aktual dicatat saat kampanye berjalan/selesai")
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{{Path: "actualCost", Value: in.ActualCost}, {Path: "updatedAt", Value: time.Now()}}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// RespondTarget: POST /api/crm/campaigns/{id}/targets/{tid}/respond {status: contacted|responded|converted|opted_out, note}
func (h *Handler) RespondTarget(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Status, in.Note = strings.TrimSpace(in.Status), strings.TrimSpace(in.Note)
	if !inStrs([]string{"contacted", "responded", "converted", "opted_out"}, in.Status) || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "status harus contacted/responded/converted/opted_out; catatan maks 500 karakter")
		return
	}
	cs, err := h.FS.Collection(colCampaigns).Doc(r.PathValue("id")).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "kampanye tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	if st := strField(cs.Data(), "status"); st != "running" && st != "completed" {
		writeError(w, http.StatusConflict, "respons dicatat saat kampanye berjalan (status: "+st+")")
		return
	}
	tref := h.FS.Collection(colCampTargets).Doc(r.PathValue("tid"))
	ts, err := tref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "target tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	if strField(ts.Data(), "campaignId") != r.PathValue("id") {
		writeError(w, http.StatusNotFound, "target bukan bagian kampanye ini")
		return
	}
	if _, err := tref.Update(r.Context(), []firestore.Update{{Path: "status", Value: in.Status}, {Path: "responseNote", Value: in.Note}, {Path: "respondedAt", Value: time.Now()}}); err != nil {
		serverError(w, err)
		return
	}
	snap, _ := tref.Get(r.Context())
	writeJSON(w, http.StatusOK, snapToMap(snap))
}

// AddCampaignResponse: POST /api/crm/campaigns/{id}/responses {name, company, phone, email, need} — respons baru menjadi lead untuk sales.
func (h *Handler) AddCampaignResponse(w http.ResponseWriter, r *http.Request) {
	var in leadInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cref, c, ok := h.loadDoc(w, r, colCampaigns, "kampanye tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(c, "status"); st != "running" && st != "completed" {
		writeError(w, http.StatusConflict, "respons dicatat saat kampanye berjalan (status: "+st+")")
		return
	}
	in.Source, in.CampaignID, in.OwnerName = "campaign", cref.ID, strField(c, "ownerName")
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
	lref, no, err := h.insertLead(r.Context(), d, u, name)
	if err != nil {
		serverError(w, err)
		return
	}
	_, _, _ = h.FS.Collection(colCampTargets).Add(r.Context(), map[string]any{
		"campaignId": cref.ID, "kind": "new", "refId": lref.ID, "name": firstNonEmpty(in.Company, in.Name), "contact": firstNonEmpty(in.Email, in.Phone),
		"status": "responded", "leadId": lref.ID, "leadNumber": no, "createdAt": time.Now(), "respondedAt": time.Now(),
	})
	h.writeDoc(w, r, lref, http.StatusCreated)
}

// CampaignReport: GET /api/crm/campaigns/report?id= — efektivitas (biaya, respons, lead, peluang, penjualan, ROI).
func (h *Handler) CampaignReport(w http.ResponseWriter, r *http.Request) {
	only := r.URL.Query().Get("id")
	camps, err := h.listDocs(r.Context(), colCampaigns)
	if err != nil {
		serverError(w, err)
		return
	}
	targets, err := h.listDocs(r.Context(), colCampTargets)
	if err != nil {
		serverError(w, err)
		return
	}
	leads, err := h.listDocs(r.Context(), colLeads)
	if err != nil {
		serverError(w, err)
		return
	}
	opps, err := h.listDocs(r.Context(), colOpps)
	if err != nil {
		serverError(w, err)
		return
	}
	pc := func(a, b float64) float64 {
		if b == 0 {
			return 0
		}
		return fmtMoney2(a / b * 100)
	}
	out := []map[string]any{}
	for _, c := range camps {
		id := strField(c, "id")
		if (only != "" && id != only) || !inStrs([]string{"approved", "running", "completed"}, strField(c, "status")) {
			continue
		}
		var tTotal, reached, responded, converted, optedOut float64
		for _, t := range targets {
			if strField(t, "campaignId") != id {
				continue
			}
			tTotal++
			switch strField(t, "status") {
			case "contacted":
				reached++
			case "responded":
				reached++
				responded++
			case "converted":
				reached++
				responded++
				converted++
			case "opted_out":
				reached++
				optedOut++
			}
		}
		var nLeads, nQual, nOpps, nWon float64
		var wonValue float64
		for _, l := range leads {
			if strField(l, "campaignId") == id {
				nLeads++
				if st := strField(l, "status"); st == "qualified" || st == "converted" {
					nQual++
				}
			}
		}
		for _, o := range opps {
			if strField(o, "campaignId") != id {
				continue
			}
			nOpps++
			if strField(o, "status") == "won" {
				nWon++
				wonValue += toFloat(o["finalValue"])
			}
		}
		cost := toFloat(c["actualCost"])
		if cost == 0 {
			cost = toFloat(c["budget"])
		}
		roi, cpl := 0.0, 0.0
		if cost > 0 {
			roi = fmtMoney2((wonValue - cost) / cost * 100)
		}
		if nLeads > 0 {
			cpl = fmtMoney2(cost / nLeads)
		}
		out = append(out, map[string]any{
			"id": id, "campaignNumber": strField(c, "campaignNumber"), "name": strField(c, "name"), "status": strField(c, "status"), "budget": toFloat(c["budget"]), "actualCost": toFloat(c["actualCost"]),
			"cost": cost, "targets": int64(tTotal), "reached": int64(reached), "responded": int64(responded), "converted": int64(converted), "optedOut": int64(optedOut),
			"contactRate": pc(reached, tTotal), "responseRate": pc(responded, tTotal), "leads": int64(nLeads), "qualifiedLeads": int64(nQual), "opportunities": int64(nOpps),
			"won": int64(nWon), "wonValue": fmtMoney2(wonValue), "costPerLead": cpl, "roiPct": roi,
			"targetLeads": toInt(c["targetLeads"]), "leadAchievementPct": pc(nLeads, toFloat(c["targetLeads"])), "targetRevenue": toFloat(c["targetRevenue"]), "revenueAchievementPct": pc(wonValue, toFloat(c["targetRevenue"])),
		})
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "campaignNumber") > strField(out[j], "campaignNumber") })
	writeJSON(w, http.StatusOK, out)
}
