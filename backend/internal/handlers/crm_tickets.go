package handlers

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 8.4 Customer Service & Complaint Handling.
// Status: open -> investigating -> (escalated) -> solution_provided -> resolved (dikonfirmasi) -> closed.
// Prioritas & tim ditentukan otomatis dari kategori (pengaturan CRM); SLA respons/penyelesaian dihitung dari prioritas.

var ticketChannels = []string{"phone", "email", "whatsapp", "web", "visit", "other"}
var rootCauseCats = []string{"product_defect", "packaging", "shipping_delay", "wrong_item", "billing_error", "service_attitude", "system", "customer_issue", "other"}
var ticketOpenStatuses = []string{"open", "investigating", "escalated", "solution_provided"}

type ticketInput struct {
	CustomerID   string `json:"customerId"`
	ContactName  string `json:"contactName"`
	ContactPhone string `json:"contactPhone"`
	Channel      string `json:"channel"`
	Category     string `json:"category"`
	Priority     string `json:"priority"` // kosong = otomatis dari kategori
	Subject      string `json:"subject"`
	Description  string `json:"description"`
	SOID         string `json:"soId"`
	InvoiceID    string `json:"invoiceId"`
}

func hoursDur(h float64) time.Duration { return time.Duration(h * float64(time.Hour)) }

func (h *Handler) buildTicket(r *http.Request, in *ticketInput, s crmSettings) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.CustomerID, in.ContactName, in.ContactPhone, in.Channel, in.Category, in.Priority = t(in.CustomerID), t(in.ContactName), t(in.ContactPhone), t(in.Channel), t(in.Category), t(in.Priority)
	in.Subject, in.Description, in.SOID, in.InvoiceID = t(in.Subject), t(in.Description), t(in.SOID), t(in.InvoiceID)
	switch {
	case badID(in.CustomerID):
		return nil, "pilih customer", nil
	case !inStrs(ticketChannels, in.Channel):
		return nil, "kanal harus phone, email, whatsapp, web, visit, atau other", nil
	case !inStrs(ticketCategories, in.Category):
		return nil, "kategori tidak valid", nil
	case in.Priority != "" && !inStrs(ticketPriorities, in.Priority):
		return nil, "prioritas tidak valid", nil
	case in.Subject == "" || len(in.Subject) > 200:
		return nil, "subjek wajib diisi (maks 200 karakter)", nil
	case in.Description == "" || len(in.Description) > 3000:
		return nil, "uraian keluhan wajib diisi (maks 3000 karakter)", nil
	case len(in.ContactName) > 100 || len(in.ContactPhone) > 50:
		return nil, "nama kontak maks 100 dan telepon maks 50 karakter", nil
	}
	c, msg, err := h.loadCustomer(r.Context(), in.CustomerID)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	soNo, invNo := "", ""
	if in.SOID != "" {
		if badID(in.SOID) {
			return nil, "Sales Order tidak valid", nil
		}
		ss, err := h.FS.Collection(colSO).Doc(in.SOID).Get(r.Context())
		if err != nil {
			if isNotFound(err) {
				return nil, "Sales Order tidak ditemukan", nil
			}
			return nil, "", err
		}
		if strField(ss.Data(), "customerId") != in.CustomerID {
			return nil, "Sales Order bukan milik customer tersebut", nil
		}
		soNo = strField(ss.Data(), "soNumber")
	}
	if in.InvoiceID != "" {
		if badID(in.InvoiceID) {
			return nil, "invoice tidak valid", nil
		}
		is, err := h.FS.Collection(colARInvoices).Doc(in.InvoiceID).Get(r.Context())
		if err != nil {
			if isNotFound(err) {
				return nil, "invoice tidak ditemukan", nil
			}
			return nil, "", err
		}
		if strField(is.Data(), "customerId") != in.CustomerID {
			return nil, "invoice bukan milik customer tersebut", nil
		}
		invNo = strField(is.Data(), "invoiceNumber")
	}
	auto := in.Priority == ""
	if auto {
		in.Priority = s.CategoryPriority[in.Category]
	}
	return map[string]any{
		"customerId": in.CustomerID, "customerCode": strField(c, "code"), "customerName": strField(c, "name"), "contactName": in.ContactName, "contactPhone": in.ContactPhone,
		"channel": in.Channel, "category": in.Category, "priority": in.Priority, "priorityAuto": auto, "team": s.CategoryTeam[in.Category],
		"subject": in.Subject, "description": in.Description, "soId": in.SOID, "soNumber": soNo, "invoiceId": in.InvoiceID, "invoiceNumber": invNo,
	}, "", nil
}

// withSLA menambahkan status SLA terhitung (tidak disimpan).
func withSLA(t map[string]any) map[string]any {
	now := time.Now()
	respDue, _ := t["responseDueAt"].(time.Time)
	resDue, _ := t["resolveDueAt"].(time.Time)
	first, _ := t["firstResponseAt"].(time.Time)
	resolved, _ := t["resolvedAt"].(time.Time)
	st := strField(t, "status")
	done := st == "resolved" || st == "closed"
	respBreached := (!first.IsZero() && first.After(respDue)) || (first.IsZero() && !respDue.IsZero() && now.After(respDue) && !done)
	resBreached := false
	remaining := 0.0
	switch {
	case done && !resolved.IsZero():
		resBreached = resolved.After(resDue)
	case !done && !resDue.IsZero():
		resBreached = now.After(resDue)
		remaining = resDue.Sub(now).Hours()
	}
	state := "ok"
	switch {
	case done && !resBreached && !respBreached:
		state = "met"
	case done:
		state = "breached"
	case resBreached || respBreached:
		state = "breached"
	case !resDue.IsZero() && !t["createdAt"].(time.Time).IsZero() && remaining < resDue.Sub(t["createdAt"].(time.Time)).Hours()*0.2:
		state = "at_risk"
	}
	t["slaState"], t["respBreached"], t["resolveBreached"], t["remainingHours"] = state, respBreached, resBreached, fmtMoney2(remaining)
	t["needsEscalation"] = !done && state == "breached" && st != "escalated"
	return t
}

func ticketTime(t map[string]any) map[string]any {
	if _, ok := t["createdAt"].(time.Time); !ok {
		t["createdAt"] = time.Time{}
	}
	return withSLA(t)
}

func (h *Handler) insertTicket(r *http.Request, d map[string]any, s crmSettings) (*firestore.DocumentRef, error) {
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	rule := s.SLA[strField(d, "priority")]
	d["status"] = "open"
	d["responseDueAt"], d["resolveDueAt"] = now.Add(hoursDur(rule.Response)), now.Add(hoursDur(rule.Resolve))
	d["reopenCount"], d["notes"] = int64(0), []any{}
	d["history"] = []any{histEntry(u, name, "create", "", "open", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	period := strings.ReplaceAll(periodOf(ymd(todayWIB())), "-", "")
	ref, _, err := h.createNumbered(r.Context(), colTickets, "tk_"+period, "TK", period, "ticketNumber", d)
	return ref, err
}

// ListTickets: GET /api/crm/tickets
func (h *Handler) ListTickets(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colTickets)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, t := range list {
		ticketTime(t)
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

// GetTicket: GET /api/crm/tickets/{id}
func (h *Handler) GetTicket(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colTickets, "ticket tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, ticketTime(d))
}

// CreateTicket: POST /api/crm/tickets — nomor TK-YYYYMM-0001; prioritas, tim, dan SLA otomatis.
func (h *Handler) CreateTicket(w http.ResponseWriter, r *http.Request) {
	var in ticketInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s, err := h.loadCrmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	d, msg, err := h.buildTicket(r, &in, s)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, err := h.insertTicket(r, d, s)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateTicket: PUT /api/crm/tickets/{id} — selama open/investigating; kategori/prioritas berubah => tim & SLA dihitung ulang dari waktu dibuat.
func (h *Handler) UpdateTicket(w http.ResponseWriter, r *http.Request) {
	var in ticketInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colTickets, "ticket tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "open" && st != "investigating" {
		writeError(w, http.StatusConflict, "ticket berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	s, err := h.loadCrmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	d, msg, err := h.buildTicket(r, &in, s)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if strField(old, "assignee") != "" {
		d["team"] = firstNonEmpty(strField(old, "team"), strField(d, "team"))
	}
	created, _ := old["createdAt"].(time.Time)
	rule := s.SLA[strField(d, "priority")]
	d["responseDueAt"], d["resolveDueAt"] = created.Add(hoursDur(rule.Response)), created.Add(hoursDur(rule.Resolve))
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{"open", "investigating"}, ups); writeTxError(w, err, "ticket tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteTicket: DELETE /api/crm/tickets/{id} — open tanpa catatan penanganan.
func (h *Handler) DeleteTicket(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colTickets, "ticket tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "open" || len(anyList(d["notes"])) > 0 || strField(d, "assignee") != "" {
		writeError(w, http.StatusConflict, "hanya ticket open yang belum ditangani yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ticketAct menjalankan transisi ticket: memuat dokumen, memeriksa status, dan menulis hasil.
func (h *Handler) ticketAct(w http.ResponseWriter, r *http.Request, allowed []string, to, action, note string, extra func(d map[string]any, now time.Time) []firestore.Update) {
	ref, d, ok := h.loadDoc(w, r, colTickets, "ticket tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs(allowed, st) {
		writeError(w, http.StatusConflict, "ticket berstatus \""+st+"\" tidak dapat diproses untuk aksi ini")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	newSt := to
	if newSt == "" {
		newSt = st
	}
	ups := []firestore.Update{
		{Path: "status", Value: newSt}, {Path: "history", Value: appendHist(d, histEntry(u, name, action, st, newSt, note))}, {Path: "updatedAt", Value: now},
	}
	if extra != nil {
		ups = append(ups, extra(d, now)...)
	}
	if err := h.txUpdateIf(r.Context(), ref, allowed, ups); writeTxError(w, err, "ticket tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

func firstResponseUpd(d map[string]any, now time.Time) []firestore.Update {
	if f, ok := d["firstResponseAt"].(time.Time); ok && !f.IsZero() {
		return nil
	}
	return []firestore.Update{{Path: "firstResponseAt", Value: now}}
}

// AssignTicket: POST /api/crm/tickets/{id}/assign {assignee, team, note}
func (h *Handler) AssignTicket(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Assignee string `json:"assignee"`
		Team     string `json:"team"`
		Note     string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Assignee, in.Team, in.Note = strings.TrimSpace(in.Assignee), strings.TrimSpace(in.Team), strings.TrimSpace(in.Note)
	if in.Assignee == "" || len(in.Assignee) > 100 || len(in.Team) > 60 || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "penanggung jawab wajib diisi (maks 100), tim maks 60, catatan maks 500 karakter")
		return
	}
	h.ticketAct(w, r, []string{"open", "investigating", "escalated"}, "investigating", "assign", in.Assignee+" "+in.Note, func(d map[string]any, now time.Time) []firestore.Update {
		ups := append(firstResponseUpd(d, now), firestore.Update{Path: "assignee", Value: in.Assignee})
		if in.Team != "" {
			ups = append(ups, firestore.Update{Path: "team", Value: in.Team})
		}
		return ups
	})
}

// NoteTicket: POST /api/crm/tickets/{id}/note {note, internal} — investigasi/koordinasi/komunikasi ke pelanggan.
func (h *Handler) NoteTicket(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Note     string `json:"note"`
		Internal bool   `json:"internal"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.Note == "" || len(in.Note) > 2000 {
		writeError(w, http.StatusBadRequest, "catatan wajib diisi (maks 2000 karakter)")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	h.ticketAct(w, r, ticketOpenStatuses, "", "note", "", func(d map[string]any, now time.Time) []firestore.Update {
		notes := append(anyList(d["notes"]), map[string]any{"at": now, "by": name, "text": in.Note, "internal": in.Internal})
		ups := []firestore.Update{{Path: "notes", Value: toAnyList(notes)}}
		if !in.Internal {
			ups = append(ups, firstResponseUpd(d, now)...)
		}
		return ups
	})
}

// EscalateTicket: POST /api/crm/tickets/{id}/escalate {reason, supervisor}
func (h *Handler) EscalateTicket(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason     string `json:"reason"`
		Supervisor string `json:"supervisor"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Reason, in.Supervisor = strings.TrimSpace(in.Reason), strings.TrimSpace(in.Supervisor)
	if in.Reason == "" || len(in.Reason) > 500 || len(in.Supervisor) > 100 {
		writeError(w, http.StatusBadRequest, "alasan eskalasi wajib (maks 500 karakter); supervisor maks 100 karakter")
		return
	}
	h.ticketAct(w, r, []string{"open", "investigating"}, "escalated", "escalate", in.Reason, func(d map[string]any, now time.Time) []firestore.Update {
		return []firestore.Update{{Path: "escalatedAt", Value: now}, {Path: "escalationReason", Value: in.Reason}, {Path: "escalatedTo", Value: firstNonEmpty(in.Supervisor, "Supervisor")}}
	})
}

// SolveTicket: POST /api/crm/tickets/{id}/solution {solution}
func (h *Handler) SolveTicket(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Solution string `json:"solution"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Solution = strings.TrimSpace(in.Solution)
	if in.Solution == "" || len(in.Solution) > 2000 {
		writeError(w, http.StatusBadRequest, "solusi wajib diisi (maks 2000 karakter)")
		return
	}
	h.ticketAct(w, r, []string{"open", "investigating", "escalated"}, "solution_provided", "solution", in.Solution, func(d map[string]any, now time.Time) []firestore.Update {
		return append(firstResponseUpd(d, now), firestore.Update{Path: "solution", Value: in.Solution}, firestore.Update{Path: "solutionAt", Value: now})
	})
}

// ConfirmTicket: POST /api/crm/tickets/{id}/confirm {by: customer|staff, note, satisfaction 0-5}
func (h *Handler) ConfirmTicket(w http.ResponseWriter, r *http.Request) {
	var in struct {
		By           string `json:"by"`
		Note         string `json:"note"`
		Satisfaction int    `json:"satisfaction"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.By, in.Note = strings.TrimSpace(in.By), strings.TrimSpace(in.Note)
	if !inStrs([]string{"customer", "staff"}, in.By) || len(in.Note) > 500 || in.Satisfaction < 0 || in.Satisfaction > 5 {
		writeError(w, http.StatusBadRequest, "konfirmasi oleh customer/staff, catatan maks 500, kepuasan 0-5")
		return
	}
	h.ticketAct(w, r, []string{"solution_provided"}, "resolved", "confirm", in.By+": "+in.Note, func(d map[string]any, now time.Time) []firestore.Update {
		return []firestore.Update{{Path: "resolvedAt", Value: now}, {Path: "confirmedBy", Value: in.By}, {Path: "confirmNote", Value: in.Note}, {Path: "satisfaction", Value: int64(in.Satisfaction)}}
	})
}

// ReopenTicket: POST /api/crm/tickets/{id}/reopen {note} — solusi ditolak/masalah berulang.
func (h *Handler) ReopenTicket(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	h.ticketAct(w, r, []string{"solution_provided", "resolved", "closed"}, "investigating", "reopen", note, func(d map[string]any, now time.Time) []firestore.Update {
		return []firestore.Update{{Path: "resolvedAt", Value: firestore.Delete}, {Path: "reopenCount", Value: toInt(d["reopenCount"]) + 1}, {Path: "closedAt", Value: firestore.Delete}}
	})
}

// CloseTicket: POST /api/crm/tickets/{id}/close {rootCauseCategory, rootCause, preventiveAction}
func (h *Handler) CloseTicket(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RootCauseCategory string `json:"rootCauseCategory"`
		RootCause         string `json:"rootCause"`
		PreventiveAction  string `json:"preventiveAction"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.RootCauseCategory, in.RootCause, in.PreventiveAction = strings.TrimSpace(in.RootCauseCategory), strings.TrimSpace(in.RootCause), strings.TrimSpace(in.PreventiveAction)
	if !inStrs(rootCauseCats, in.RootCauseCategory) || in.RootCause == "" || len(in.RootCause) > 1000 || len(in.PreventiveAction) > 1000 {
		writeError(w, http.StatusBadRequest, "kategori & uraian akar masalah wajib (maks 1000 karakter); tindakan pencegahan maks 1000")
		return
	}
	h.ticketAct(w, r, []string{"resolved"}, "closed", "close", in.RootCauseCategory, func(d map[string]any, now time.Time) []firestore.Update {
		return []firestore.Update{{Path: "rootCauseCategory", Value: in.RootCauseCategory}, {Path: "rootCause", Value: in.RootCause}, {Path: "preventiveAction", Value: in.PreventiveAction}, {Path: "closedAt", Value: now}}
	})
}

// TicketReport: GET /api/crm/tickets/report?from=&to= — SLA, histori keluhan, dan akar masalah.
func (h *Handler) TicketReport(w http.ResponseWriter, r *http.Request) {
	today := ymd(todayWIB())
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if from == "" {
		from = addDays(today, -90)
	}
	if to == "" {
		to = today
	}
	if !okDate(from) || !okDate(to) || to < from {
		writeError(w, http.StatusBadRequest, "periode tidak valid (YYYY-MM-DD)")
		return
	}
	list, err := h.listDocs(r.Context(), colTickets)
	if err != nil {
		serverError(w, err)
		return
	}
	byCat, byPrio, backlog, causes := map[string]int64{}, map[string]int64{}, map[string]int64{}, map[string]int64{}
	perCust := map[string]int64{}
	custName := map[string]string{}
	var created, resolvedN, breached, escalated, reopened, openN int64
	var respSum, respN, resSum, resN, satSum, satN float64
	for _, t := range list {
		ca, _ := t["createdAt"].(time.Time)
		if d := wibDate(ca); d < from || d > to {
			continue
		}
		created++
		ticketTime(t)
		byCat[strField(t, "category")]++
		byPrio[strField(t, "priority")]++
		perCust[strField(t, "customerId")]++
		custName[strField(t, "customerId")] = strField(t, "customerName")
		if strField(t, "escalatedTo") != "" {
			escalated++
		}
		if toInt(t["reopenCount"]) > 0 {
			reopened++
		}
		if t["slaState"] == "breached" {
			breached++
		}
		if f, ok := t["firstResponseAt"].(time.Time); ok && !f.IsZero() {
			respSum += f.Sub(ca).Hours()
			respN++
		}
		st := strField(t, "status")
		if st == "resolved" || st == "closed" {
			resolvedN++
			if rs, ok := t["resolvedAt"].(time.Time); ok && !rs.IsZero() {
				resSum += rs.Sub(ca).Hours()
				resN++
			}
			if sa := toFloat(t["satisfaction"]); sa > 0 {
				satSum += sa
				satN++
			}
		} else {
			openN++
			backlog[strField(t, "team")]++
		}
		if rc := strField(t, "rootCauseCategory"); rc != "" {
			causes[rc]++
		}
	}
	avg := func(s, n float64) float64 {
		if n == 0 {
			return 0
		}
		return fmtMoney2(s / n)
	}
	compl := 0.0
	if created > 0 {
		compl = fmtMoney2(float64(created-breached) / float64(created) * 100)
	}
	type rc struct {
		Name  string `json:"name"`
		Count int64  `json:"count"`
	}
	rep := []rc{}
	for id, n := range perCust {
		if n >= 2 {
			rep = append(rep, rc{custName[id], n})
		}
	}
	sort.Slice(rep, func(i, j int) bool { return rep[i].Count > rep[j].Count })
	if len(rep) > 20 {
		rep = rep[:20]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "created": created, "open": openN, "resolved": resolvedN, "slaBreached": breached, "slaCompliancePct": compl,
		"avgFirstResponseHours": avg(respSum, respN), "avgResolutionHours": avg(resSum, resN), "avgSatisfaction": avg(satSum, satN),
		"escalated": escalated, "reopened": reopened, "byCategory": byCat, "byPriority": byPrio, "openByTeam": backlog, "rootCauses": causes, "repeatCustomers": rep,
	})
}
