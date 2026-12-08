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

// 8.6 Customer Retention. Risiko dihitung dari histori transaksi (SO sah), komplain, dan interaksi dengan aturan di pengaturan CRM.
// Skor: tidak membeli > batas (+40) atau melewati pola pembelian (+30); nilai 12 bulan turun >= ambang (+25); ticket terbuka (+15) / >=3 dalam 90 hari (+10);
// tanpa interaksi > 60 hari (+10); retur >= 2 dalam 90 hari (+10). >= 60 tinggi, >= 30 sedang. Tidak membeli > batas churn = churn.

var retentionPrograms = []string{"discount", "service_visit", "loyalty", "bundle", "call", "other"}

type orderRec struct {
	Date string
	Val  float64
}

type custStats struct {
	Orders  []orderRec
	Rev12   float64
	RevPrev float64
	N12     int
	Last    string
}

// customerSalesStats: ringkasan pembelian per customer dari SO yang sah.
func (h *Handler) customerSalesStats(ctx context.Context) (map[string]*custStats, error) {
	sos, err := h.listDocs(ctx, colSO)
	if err != nil {
		return nil, err
	}
	sos = filterDemandSOs(sos)
	today := ymd(todayWIB())
	y1, y2 := addDays(today, -365), addDays(today, -730)
	out := map[string]*custStats{}
	for _, so := range sos {
		cid := strField(so, "customerId")
		d := strField(so, "orderDate")
		if cid == "" || d == "" {
			continue
		}
		v := toFloat(so["subtotal"])
		if v == 0 {
			v = toFloat(so["total"])
		}
		cs := out[cid]
		if cs == nil {
			cs = &custStats{}
			out[cid] = cs
		}
		cs.Orders = append(cs.Orders, orderRec{d, v})
		if d > cs.Last {
			cs.Last = d
		}
		switch {
		case d > y1:
			cs.Rev12 += v
			cs.N12++
		case d > y2:
			cs.RevPrev += v
		}
	}
	for _, cs := range out {
		sort.Slice(cs.Orders, func(i, j int) bool { return cs.Orders[i].Date < cs.Orders[j].Date })
	}
	return out, nil
}

func daysBetween(a, b string) int {
	ta, ok1 := parseDay(a)
	tb, ok2 := parseDay(b)
	if !ok1 || !ok2 {
		return 0
	}
	return int(tb.Sub(ta).Hours() / 24)
}

// retentionRows menghitung risiko untuk seluruh customer aktif.
func (h *Handler) retentionRows(ctx context.Context) ([]map[string]any, error) {
	s, err := h.loadCrmSettings(ctx)
	if err != nil {
		return nil, err
	}
	custs, err := h.listDocs(ctx, colCustomers)
	if err != nil {
		return nil, err
	}
	stats, err := h.customerSalesStats(ctx)
	if err != nil {
		return nil, err
	}
	tickets, err := h.listDocs(ctx, colTickets)
	if err != nil {
		return nil, err
	}
	contacts, err := h.listDocs(ctx, colContacts)
	if err != nil {
		return nil, err
	}
	invs, err := h.listDocs(ctx, colARInvoices)
	if err != nil {
		return nil, err
	}
	rets, err := h.listDocs(ctx, colSReturns)
	if err != nil {
		return nil, err
	}
	plans, err := h.listDocs(ctx, colRetPlans)
	if err != nil {
		return nil, err
	}
	today := ymd(todayWIB())
	d90 := addDays(today, -90)
	openT, t90 := map[string]int{}, map[string]int{}
	for _, t := range tickets {
		cid := strField(t, "customerId")
		if inStrs(ticketOpenStatuses, strField(t, "status")) {
			openT[cid]++
		}
		if ca, ok := t["createdAt"].(time.Time); ok && wibDate(ca) >= d90 {
			t90[cid]++
		}
	}
	lastContact := map[string]string{}
	for _, c := range contacts {
		if cid := strField(c, "customerId"); cid != "" && strField(c, "date") > lastContact[cid] {
			lastContact[cid] = strField(c, "date")
		}
	}
	overdue := map[string]float64{}
	for _, inv := range invs {
		if st := strField(inv, "status"); (st == "issued" || st == "partial") && strField(inv, "dueDate") != "" && strField(inv, "dueDate") < today {
			overdue[strField(inv, "customerId")] += toFloat(inv["outstanding"])
		}
	}
	ret90 := map[string]int{}
	for _, rt := range rets {
		if st := strField(rt, "status"); st != "draft" && st != "cancelled" && st != "rejected" && strField(rt, "returnDate") >= d90 {
			ret90[strField(rt, "customerId")]++
		}
	}
	planOf := map[string]map[string]any{}
	for _, p := range plans {
		if inStrs([]string{"planned", "in_progress"}, strField(p, "status")) {
			planOf[strField(p, "customerId")] = p
		}
	}
	rows := make([]map[string]any, 0, len(custs))
	for _, c := range custs {
		if st := strField(c, "status"); st != "" && st != "active" {
			continue
		}
		id := strField(c, "id")
		cs := stats[id]
		row := map[string]any{
			"id": id, "code": strField(c, "code"), "name": strField(c, "name"), "region": strField(c, "region"), "segment": strField(c, "segment"), "salesName": strField(c, "salesName"),
			"openTickets": int64(openT[id]), "tickets90": int64(t90[id]), "lastContact": lastContact[id], "overdueAR": fmtMoney2(overdue[id]), "returns90": int64(ret90[id]),
		}
		if p := planOf[id]; p != nil {
			row["planId"], row["planNumber"] = strField(p, "id"), strField(p, "planNumber")
		}
		reasons := []string{}
		if cs == nil || len(cs.Orders) == 0 {
			row["level"], row["score"], row["reasons"], row["neverOrdered"], row["churned"] = "new", int64(0), reasons, true, false
			row["daysSince"], row["orders12"], row["rev12"], row["revPrev"], row["changePct"], row["lastOrder"] = int64(-1), int64(0), 0.0, 0.0, 0.0, ""
			rows = append(rows, row)
			continue
		}
		since := daysBetween(cs.Last, today)
		score := 0
		churned := since > s.ChurnDays
		switch {
		case churned:
			score = 100
			reasons = append(reasons, fmt.Sprintf("tidak bertransaksi %d hari (melewati batas churn %d hari)", since, s.ChurnDays))
		case since > s.InactiveDays:
			score += 40
			reasons = append(reasons, fmt.Sprintf("tidak membeli %d hari (batas %d hari)", since, s.InactiveDays))
		case len(cs.Orders) >= 3:
			avg := float64(daysBetween(cs.Orders[0].Date, cs.Last)) / float64(len(cs.Orders)-1)
			if avg >= 1 && float64(since) > avg*1.5 && since > 30 {
				score += 30
				reasons = append(reasons, fmt.Sprintf("melewati pola pembelian (rata-rata tiap %.0f hari, sudah %d hari)", avg, since))
			}
		}
		change := 0.0
		if cs.RevPrev > 0 {
			change = fmtMoney2((cs.Rev12 - cs.RevPrev) / cs.RevPrev * 100)
			if -change >= s.RevenueDropPct && !churned {
				score += 25
				reasons = append(reasons, fmt.Sprintf("nilai pembelian 12 bulan turun %.0f%%", -change))
			}
		}
		if openT[id] > 0 && !churned {
			score += 15
			reasons = append(reasons, fmt.Sprintf("%d keluhan masih terbuka", openT[id]))
		}
		if t90[id] >= 3 && !churned {
			score += 10
			reasons = append(reasons, fmt.Sprintf("%d keluhan dalam 90 hari", t90[id]))
		}
		if !churned && (lastContact[id] == "" || daysBetween(lastContact[id], today) > 60) {
			score += 10
			reasons = append(reasons, "tidak ada interaksi tercatat > 60 hari")
		}
		if ret90[id] >= 2 && !churned {
			score += 10
			reasons = append(reasons, fmt.Sprintf("%d retur/klaim dalam 90 hari", ret90[id]))
		}
		if score > 100 {
			score = 100
		}
		level := "low"
		if score >= 60 {
			level = "high"
		} else if score >= 30 {
			level = "medium"
		}
		row["level"], row["score"], row["reasons"], row["neverOrdered"], row["churned"] = level, int64(score), reasons, false, churned
		row["daysSince"], row["orders12"], row["rev12"], row["revPrev"], row["changePct"], row["lastOrder"] = int64(since), int64(cs.N12), fmtMoney2(cs.Rev12), fmtMoney2(cs.RevPrev), change, cs.Last
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return toFloat(rows[i]["score"]) > toFloat(rows[j]["score"]) })
	return rows, nil
}

// RetentionOverview: GET /api/crm/retention/overview — pelanggan berisiko + ringkasan.
func (h *Handler) RetentionOverview(w http.ResponseWriter, r *http.Request) {
	rows, err := h.retentionRows(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	lv := map[string]int64{}
	var churned, with12, repeat int64
	var rev12, revPrev, atRisk float64
	for _, row := range rows {
		lv[strField(row, "level")]++
		if row["churned"] == true {
			churned++
		}
		if toInt(row["orders12"]) >= 1 {
			with12++
		}
		if toInt(row["orders12"]) >= 2 {
			repeat++
		}
		rev12 += toFloat(row["rev12"])
		revPrev += toFloat(row["revPrev"])
		if l := strField(row, "level"); l == "high" || l == "medium" {
			atRisk += toFloat(row["rev12"])
		}
	}
	rate, change := 0.0, 0.0
	if with12 > 0 {
		rate = fmtMoney2(float64(repeat) / float64(with12) * 100)
	}
	if revPrev > 0 {
		change = fmtMoney2((rev12 - revPrev) / revPrev * 100)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"customers": rows, "levels": lv, "churned": churned, "customersWithOrders12m": with12, "repurchaseRate": rate,
		"revenue12m": fmtMoney2(rev12), "revenuePrev12m": fmtMoney2(revPrev), "revenueChangePct": change, "atRiskRevenue": fmtMoney2(atRisk),
	})
}

type retPlanInput struct {
	CustomerID string `json:"customerId"`
	OwnerName  string `json:"ownerName"`
	Program    string `json:"program"`
	Offer      string `json:"offer"`
	DueDate    string `json:"dueDate"`
	Notes      string `json:"notes"`
}

func (in *retPlanInput) validate() string {
	t := strings.TrimSpace
	in.CustomerID, in.OwnerName, in.Program, in.Offer, in.DueDate, in.Notes = t(in.CustomerID), t(in.OwnerName), t(in.Program), t(in.Offer), t(in.DueDate), t(in.Notes)
	switch {
	case badID(in.CustomerID):
		return "pilih customer"
	case in.OwnerName == "" || len(in.OwnerName) > 100:
		return "account manager penanggung jawab wajib (maks 100 karakter)"
	case !inStrs(retentionPrograms, in.Program):
		return "program retensi tidak valid"
	case in.Offer == "" || len(in.Offer) > 1000 || len(in.Notes) > 1000:
		return "solusi/penawaran wajib (maks 1000 karakter); catatan maks 1000"
	case !okDate(in.DueDate):
		return "tenggat wajib berformat YYYY-MM-DD"
	}
	return ""
}

// CreateRetentionPlan: POST /api/crm/retention/plans — snapshot risiko saat rencana dibuat.
func (h *Handler) CreateRetentionPlan(w http.ResponseWriter, r *http.Request) {
	var in retPlanInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	c, msg, err := h.loadCustomer(r.Context(), in.CustomerID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	plans, err := h.docsWhere(r.Context(), colRetPlans, "customerId", in.CustomerID)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, p := range plans {
		if inStrs([]string{"planned", "in_progress"}, strField(p, "status")) {
			writeError(w, http.StatusConflict, "customer ini sudah memiliki rencana retensi aktif "+strField(p, "planNumber"))
			return
		}
	}
	rows, err := h.retentionRows(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	level, score, reasons := "low", int64(0), []string{}
	var rev12 float64
	last := ""
	for _, row := range rows {
		if strField(row, "id") == in.CustomerID {
			level, score, rev12, last = strField(row, "level"), toInt(row["score"]), toFloat(row["rev12"]), strField(row, "lastOrder")
			if rs, ok := row["reasons"].([]string); ok {
				reasons = rs
			}
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	d := map[string]any{
		"customerId": in.CustomerID, "customerName": strField(c, "name"), "ownerName": in.OwnerName, "program": in.Program, "offer": in.Offer, "dueDate": in.DueDate, "notes": in.Notes,
		"riskLevel": level, "riskScore": score, "riskReasons": reasons, "baselineRev12": rev12, "baselineLastOrder": last, "baselineDate": ymd(todayWIB()),
		"status": "planned", "outcome": "pending", "followups": []any{}, "history": []any{histEntry(u, name, "create", "", "planned", "")},
		"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name,
	}
	period := strings.ReplaceAll(periodOf(ymd(todayWIB())), "-", "")
	ref, _, err := h.createNumbered(r.Context(), colRetPlans, "rp_"+period, "RP", period, "planNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// ListRetentionPlans: GET /api/crm/retention/plans
func (h *Handler) ListRetentionPlans(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colRetPlans)
	if err != nil {
		serverError(w, err)
		return
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

// UpdateRetentionPlan: PUT /api/crm/retention/plans/{id} — planned/in_progress.
func (h *Handler) UpdateRetentionPlan(w http.ResponseWriter, r *http.Request) {
	var in retPlanInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colRetPlans, "rencana tidak ditemukan")
	if !ok {
		return
	}
	if in.CustomerID != strField(old, "customerId") {
		writeError(w, http.StatusBadRequest, "customer pada rencana tidak dapat diubah")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	st := strField(old, "status")
	ups := []firestore.Update{
		{Path: "ownerName", Value: in.OwnerName}, {Path: "program", Value: in.Program}, {Path: "offer", Value: in.Offer}, {Path: "dueDate", Value: in.DueDate}, {Path: "notes", Value: in.Notes},
		{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"planned", "in_progress"}, ups); writeTxError(w, err, "rencana tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteRetentionPlan: DELETE /api/crm/retention/plans/{id} — hanya planned.
func (h *Handler) DeleteRetentionPlan(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colRetPlans, "rencana tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "planned" {
		writeError(w, http.StatusConflict, "hanya rencana yang belum berjalan yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// FollowUpRetentionPlan: POST /api/crm/retention/plans/{id}/followup {note, response} — respons & hasil tindak lanjut.
func (h *Handler) FollowUpRetentionPlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Note     string `json:"note"`
		Response string `json:"response"` // positive | neutral | negative
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note, in.Response = strings.TrimSpace(in.Note), strings.TrimSpace(in.Response)
	if in.Note == "" || len(in.Note) > 1000 || !inStrs([]string{"positive", "neutral", "negative"}, in.Response) {
		writeError(w, http.StatusBadRequest, "catatan wajib (maks 1000) dan respons harus positive/neutral/negative")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colRetPlans, "rencana tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "planned" && st != "in_progress" {
		writeError(w, http.StatusConflict, "rencana berstatus \""+st+"\" tidak dapat ditindaklanjuti")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	fl := append(anyList(d["followups"]), map[string]any{"at": now, "by": name, "note": in.Note, "response": in.Response})
	ups := []firestore.Update{
		{Path: "status", Value: "in_progress"}, {Path: "followups", Value: toAnyList(fl)},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "followup", st, "in_progress", in.Response+": "+in.Note))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"planned", "in_progress"}, ups); writeTxError(w, err, "rencana tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CompleteRetentionPlan: POST /api/crm/retention/plans/{id}/complete {outcome: retained|churned|cancelled, note}
func (h *Handler) CompleteRetentionPlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Outcome string `json:"outcome"`
		Note    string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Outcome, in.Note = strings.TrimSpace(in.Outcome), strings.TrimSpace(in.Note)
	if !inStrs([]string{"retained", "churned", "cancelled"}, in.Outcome) || in.Note == "" || len(in.Note) > 1000 {
		writeError(w, http.StatusBadRequest, "hasil harus retained/churned/cancelled dan catatan wajib (maks 1000 karakter)")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colRetPlans, "rencana tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "planned" && st != "in_progress" {
		writeError(w, http.StatusConflict, "rencana sudah "+st)
		return
	}
	to, outcome := "done", in.Outcome
	if in.Outcome == "cancelled" {
		to, outcome = "cancelled", "pending"
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: to}, {Path: "outcome", Value: outcome}, {Path: "resultNote", Value: in.Note}, {Path: "completedAt", Value: now}, {Path: "completedDate", Value: ymd(todayWIB())},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "complete", st, to, in.Outcome+": "+in.Note))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"planned", "in_progress"}, ups); writeTxError(w, err, "rencana tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// RetentionReport: GET /api/crm/retention/report — evaluasi program: pembelian ulang setelah rencana dibuat dan hasil yang dicatat.
func (h *Handler) RetentionReport(w http.ResponseWriter, r *http.Request) {
	plans, err := h.listDocs(r.Context(), colRetPlans)
	if err != nil {
		serverError(w, err)
		return
	}
	stats, err := h.customerSalesStats(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	type prog struct {
		Plans, Done, Retained, Churned, Repurchased int64
		RevenueAfter                              float64
	}
	by := map[string]*prog{}
	tot := &prog{}
	for _, p := range plans {
		st := strField(p, "status")
		if st == "cancelled" {
			continue
		}
		pr := by[strField(p, "program")]
		if pr == nil {
			pr = &prog{}
			by[strField(p, "program")] = pr
		}
		base := strField(p, "baselineDate")
		var after float64
		bought := false
		if cs := stats[strField(p, "customerId")]; cs != nil {
			for _, o := range cs.Orders {
				if o.Date > base {
					after += o.Val
					bought = true
				}
			}
		}
		for _, x := range []*prog{pr, tot} {
			x.Plans++
			x.RevenueAfter += after
			if bought {
				x.Repurchased++
			}
			if st == "done" {
				x.Done++
				switch strField(p, "outcome") {
				case "retained":
					x.Retained++
				case "churned":
					x.Churned++
				}
			}
		}
	}
	rate := func(a, b int64) float64 {
		if b == 0 {
			return 0
		}
		return fmtMoney2(float64(a) / float64(b) * 100)
	}
	out := []map[string]any{}
	for k, v := range by {
		out = append(out, map[string]any{"program": k, "plans": v.Plans, "done": v.Done, "retained": v.Retained, "churned": v.Churned, "repurchased": v.Repurchased, "repurchaseRate": rate(v.Repurchased, v.Plans), "revenueAfter": fmtMoney2(v.RevenueAfter)})
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "program") < strField(out[j], "program") })
	writeJSON(w, http.StatusOK, map[string]any{
		"programs": out, "plans": tot.Plans, "done": tot.Done, "retained": tot.Retained, "churned": tot.Churned, "repurchased": tot.Repurchased,
		"repurchaseRate": rate(tot.Repurchased, tot.Plans), "retainedRate": rate(tot.Retained, tot.Done), "revenueAfter": fmtMoney2(tot.RevenueAfter),
	})
}
