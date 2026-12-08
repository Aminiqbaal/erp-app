package handlers

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 8.2 Customer Contact History. Interaksi dicatat per customer / lead / opportunity: tanggal, kanal, topik, hasil,
// tindak lanjut + penanggung jawab. Catatan "private" hanya terlihat pembuatnya dan Manager/Admin.

var contactChannels = []string{"call", "email", "meeting", "whatsapp", "visit", "other"}
var contactRefCols = map[string]string{"customer": colCustomers, "lead": colLeads, "opportunity": colOpps}

type followUpInput struct {
	DueDate   string `json:"dueDate"`
	OwnerName string `json:"ownerName"`
	Note      string `json:"note"`
}

type contactInput struct {
	RefType    string         `json:"refType"`
	RefID      string         `json:"refId"`
	Date       string         `json:"date"`
	Channel    string         `json:"channel"`
	Topic      string         `json:"topic"`
	Summary    string         `json:"summary"`
	Outcome    string         `json:"outcome"`
	Visibility string         `json:"visibility"` // team | private
	FollowUp   *followUpInput `json:"followUp"`
}

func contactVisible(c map[string]any, u *middleware.User) bool {
	return strField(c, "visibility") != "private" || strField(c, "createdBy") == u.UID || isMgrUp(u)
}

func (h *Handler) buildContact(r *http.Request, in *contactInput) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.RefType, in.RefID, in.Date, in.Channel, in.Topic, in.Summary, in.Outcome, in.Visibility = t(in.RefType), t(in.RefID), t(in.Date), t(in.Channel), t(in.Topic), t(in.Summary), t(in.Outcome), t(in.Visibility)
	if in.Visibility == "" {
		in.Visibility = "team"
	}
	col, okType := contactRefCols[in.RefType]
	switch {
	case !okType || badID(in.RefID):
		return nil, "pilih customer, lead, atau peluang yang dihubungi", nil
	case !okDate(in.Date) || in.Date > ymd(todayWIB()):
		return nil, "tanggal interaksi tidak valid atau di masa depan", nil
	case !inStrs(contactChannels, in.Channel):
		return nil, "kanal harus call, email, meeting, whatsapp, visit, atau other", nil
	case in.Topic == "" || len(in.Topic) > 200:
		return nil, "topik wajib diisi (maks 200 karakter)", nil
	case in.Summary == "" || len(in.Summary) > 2000 || len(in.Outcome) > 1000:
		return nil, "ringkasan wajib (maks 2000) dan hasil maks 1000 karakter", nil
	case !inStrs([]string{"team", "private"}, in.Visibility):
		return nil, "visibilitas harus team atau private", nil
	}
	ref, err := h.FS.Collection(col).Doc(in.RefID).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			return nil, "data yang dihubungi tidak ditemukan", nil
		}
		return nil, "", err
	}
	rd := ref.Data()
	refName := firstNonEmpty(strField(rd, "company"), strField(rd, "name"))
	if in.RefType == "opportunity" {
		refName = strField(rd, "oppNumber") + " — " + strField(rd, "name")
	}
	d := map[string]any{
		"refType": in.RefType, "refId": in.RefID, "refName": refName, "customerId": "", "date": in.Date, "channel": in.Channel, "topic": in.Topic,
		"summary": in.Summary, "outcome": in.Outcome, "visibility": in.Visibility,
	}
	switch in.RefType {
	case "customer":
		d["customerId"] = in.RefID
	case "opportunity":
		d["customerId"] = strField(rd, "customerId")
	}
	if f := in.FollowUp; f != nil && (strings.TrimSpace(f.DueDate) != "" || strings.TrimSpace(f.Note) != "") {
		fu := followUpInput{DueDate: t(f.DueDate), OwnerName: t(f.OwnerName), Note: t(f.Note)}
		if !okDate(fu.DueDate) || fu.Note == "" || len(fu.Note) > 500 || len(fu.OwnerName) > 100 {
			return nil, "tindak lanjut: tanggal (YYYY-MM-DD) dan keterangan wajib (maks 500), PIC maks 100 karakter", nil
		}
		d["followUp"] = map[string]any{"dueDate": fu.DueDate, "ownerName": fu.OwnerName, "note": fu.Note, "done": false}
	} else {
		d["followUp"] = nil
	}
	return d, "", nil
}

// ListContacts: GET /api/crm/contacts?refType=&refId=
func (h *Handler) ListContacts(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	list, err := h.listDocs(r.Context(), colContacts)
	if err != nil {
		serverError(w, err)
		return
	}
	rt, rid := r.URL.Query().Get("refType"), r.URL.Query().Get("refId")
	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		if !contactVisible(c, u) || (rt != "" && strField(c, "refType") != rt) || (rid != "" && strField(c, "refId") != rid) {
			continue
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := strField(out[i], "date"), strField(out[j], "date"); a != b {
			return a > b
		}
		ti, _ := out[i]["createdAt"].(time.Time)
		tj, _ := out[j]["createdAt"].(time.Time)
		return ti.After(tj)
	})
	writeJSON(w, http.StatusOK, out)
}

// CreateContact: POST /api/crm/contacts
func (h *Handler) CreateContact(w http.ResponseWriter, r *http.Request) {
	var in contactInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildContact(r, &in)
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
	if fu, ok := d["followUp"].(map[string]any); ok && strField(fu, "ownerName") == "" {
		fu["ownerName"] = name
	}
	now := time.Now()
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.FS.Collection(colContacts).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateContact: PUT /api/crm/contacts/{id} — pembuat atau Manager/Admin.
func (h *Handler) UpdateContact(w http.ResponseWriter, r *http.Request) {
	var in contactInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colContacts, "catatan tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	if strField(old, "createdBy") != u.UID && !isMgrUp(u) {
		writeError(w, http.StatusForbidden, "hanya pembuat catatan atau Manager/Admin yang dapat mengubah")
		return
	}
	d, msg, err := h.buildContact(r, &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	if fu, ok := d["followUp"].(map[string]any); ok {
		if strField(fu, "ownerName") == "" {
			fu["ownerName"] = name
		}
		if of, ok2 := old["followUp"].(map[string]any); ok2 && of["done"] == true && strField(of, "dueDate") == strField(fu, "dueDate") && strField(of, "note") == strField(fu, "note") {
			fu["done"], fu["doneAt"], fu["doneNote"] = true, of["doneAt"], of["doneNote"]
		}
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

// DeleteContact: DELETE /api/crm/contacts/{id} — pembuat atau Manager/Admin.
func (h *Handler) DeleteContact(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colContacts, "catatan tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	if strField(d, "createdBy") != u.UID && !isMgrUp(u) {
		writeError(w, http.StatusForbidden, "hanya pembuat catatan atau Manager/Admin yang dapat menghapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CompleteFollowUp: POST /api/crm/contacts/{id}/followup-done {note}
func (h *Handler) CompleteFollowUp(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, false)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colContacts, "catatan tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	if !contactVisible(d, u) {
		writeError(w, http.StatusForbidden, "catatan bersifat private")
		return
	}
	fu, _ := d["followUp"].(map[string]any)
	if fu == nil || fu["done"] == true {
		writeError(w, http.StatusConflict, "tidak ada tindak lanjut terbuka pada catatan ini")
		return
	}
	fu["done"], fu["doneAt"], fu["doneNote"] = true, time.Now(), note
	if _, err := ref.Update(r.Context(), []firestore.Update{{Path: "followUp", Value: fu}, {Path: "updatedAt", Value: time.Now()}}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// Agenda: GET /api/crm/agenda?owner=NAMA — daftar tindak lanjut terbuka dari catatan kontak, lead, peluang, dan rencana retensi.
func (h *Handler) Agenda(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	owner := strings.TrimSpace(r.URL.Query().Get("owner"))
	today := ymd(todayWIB())
	items := []map[string]any{}
	add := func(typ, ref, name, due, ownerName, note, id string) {
		if due == "" || (owner != "" && ownerName != owner) {
			return
		}
		items = append(items, map[string]any{"type": typ, "ref": ref, "name": name, "dueDate": due, "ownerName": ownerName, "note": note, "id": id, "overdue": due < today})
	}
	contacts, err := h.listDocs(r.Context(), colContacts)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, c := range contacts {
		if fu, ok := c["followUp"].(map[string]any); ok && fu["done"] != true && contactVisible(c, u) {
			add("contact", strField(c, "topic"), strField(c, "refName"), strField(fu, "dueDate"), strField(fu, "ownerName"), strField(fu, "note"), strField(c, "id"))
		}
	}
	leads, err := h.listDocs(r.Context(), colLeads)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, l := range leads {
		if inStrs([]string{"new", "contacted", "qualified", "nurturing"}, strField(l, "status")) {
			add("lead", strField(l, "leadNumber"), firstNonEmpty(strField(l, "company"), strField(l, "name")), strField(l, "nextFollowUp"), strField(l, "ownerName"), strField(l, "followUpNote"), strField(l, "id"))
		}
	}
	opps, err := h.listDocs(r.Context(), colOpps)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, o := range opps {
		if strField(o, "status") == "open" {
			add("opportunity", strField(o, "oppNumber"), strField(o, "name"), strField(o, "nextStepDate"), strField(o, "ownerName"), strField(o, "nextStep"), strField(o, "id"))
		}
	}
	plans, err := h.listDocs(r.Context(), colRetPlans)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, p := range plans {
		if inStrs([]string{"planned", "in_progress"}, strField(p, "status")) {
			add("retention", strField(p, "planNumber"), strField(p, "customerName"), strField(p, "dueDate"), strField(p, "ownerName"), strField(p, "program"), strField(p, "id"))
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return strField(items[i], "dueDate") < strField(items[j], "dueDate") })
	writeJSON(w, http.StatusOK, items)
}

// ContactSummary: GET /api/crm/contacts/summary?from=&to= — evaluasi aktivitas (Manager/Admin).
func (h *Handler) ContactSummary(w http.ResponseWriter, r *http.Request) {
	today := ymd(todayWIB())
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if from == "" {
		from = today[:7] + "-01"
	}
	if to == "" {
		to = today
	}
	if !okDate(from) || !okDate(to) || to < from {
		writeError(w, http.StatusBadRequest, "periode tidak valid (YYYY-MM-DD)")
		return
	}
	contacts, err := h.listDocs(r.Context(), colContacts)
	if err != nil {
		serverError(w, err)
		return
	}
	byUser, byChannel := map[string]int64{}, map[string]int64{}
	touched := map[string]bool{}
	var total, fuOpen, fuDone, fuOverdue int64
	for _, c := range contacts {
		d := strField(c, "date")
		if d >= from && d <= to {
			total++
			byUser[strField(c, "createdByName")]++
			byChannel[strField(c, "channel")]++
			if cid := strField(c, "customerId"); cid != "" {
				touched[cid] = true
			}
		}
		if fu, ok := c["followUp"].(map[string]any); ok {
			due := strField(fu, "dueDate")
			if due >= from && due <= to {
				if fu["done"] == true {
					fuDone++
				} else {
					fuOpen++
					if due < today {
						fuOverdue++
					}
				}
			}
		}
	}
	custs, err := h.listDocs(r.Context(), colCustomers)
	if err != nil {
		serverError(w, err)
		return
	}
	silent := []map[string]any{}
	var active int64
	for _, c := range custs {
		if st := strField(c, "status"); st != "" && st != "active" {
			continue
		}
		active++
		if !touched[strField(c, "id")] && len(silent) < 50 {
			silent = append(silent, map[string]any{"id": strField(c, "id"), "code": strField(c, "code"), "name": strField(c, "name")})
		}
	}
	rate := 0.0
	if fuDone+fuOpen > 0 {
		rate = fmtMoney2(float64(fuDone) / float64(fuDone+fuOpen) * 100)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "total": total, "byUser": byUser, "byChannel": byChannel, "customersContacted": int64(len(touched)), "activeCustomers": active,
		"followUpDone": fuDone, "followUpOpen": fuOpen, "followUpOverdue": fuOverdue, "followUpDoneRate": rate, "silentCustomers": silent,
	})
}
