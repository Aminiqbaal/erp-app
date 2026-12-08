package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 1.2 Accounts Payable & Accounts Receivable.
//
// AP: memakai invoice pembelian yang sudah diposting (matching 3 arah, pajak, duplikasi sudah ditangani modul Procurement).
//     Finance mendapat daftar utang terbuka, aging, dan jadwal pembayaran. Pembayaran dilakukan lewat Payment Run:
//     draft -> pending_approval -> approved -> executed (rev/rejected/cancelled). Eksekusi mengurangi sisa utang invoice,
//     mencatat mutasi bank dan memposting jurnal (Dr Utang Usaha / Cr Kas-Bank) ke GL.
// AR: invoice pelanggan dibuat dari Sales Order (dapat bertahap per qty): draft -> issued -> partial -> paid (cancelled bila dibatalkan).
//     Terbit => jurnal (Dr Piutang / Cr Penjualan + PPN Keluaran). Penerimaan dicocokkan ke invoice; kelebihan bayar menjadi uang muka
//     pelanggan; kekurangan kecil dapat di-write-off (batas di pengaturan); pengingat bertingkat dicatat; aging per pelanggan.

var agingKeys = []string{"current", "d1_30", "d31_60", "d61_90", "d90p"}

func agingBucket(days int) string {
	switch {
	case days <= 0:
		return "current"
	case days <= 30:
		return "d1_30"
	case days <= 60:
		return "d31_60"
	case days <= 90:
		return "d61_90"
	}
	return "d90p"
}

func overdueDays(due, asOf string) int {
	if due == "" || !okDate(due) {
		return 0
	}
	n, ok := dayDiff(due, asOf)
	if !ok {
		return 0
	}
	return n
}

func asOfParam(q map[string][]string) (string, string) {
	today := ymd(todayWIB())
	v := today
	if a := q["asOf"]; len(a) > 0 && strings.TrimSpace(a[0]) != "" {
		v = strings.TrimSpace(a[0])
	}
	if !okDate(v) {
		return "", "tanggal asOf tidak valid (YYYY-MM-DD)"
	}
	return v, ""
}

type agingAgg struct {
	id, name string
	b        map[string]float64
	total    float64
	items    []map[string]any
}

func buildAging(items []map[string]any, partyID, partyName, dueKey, outKey, asOf string) map[string]any {
	by := map[string]*agingAgg{}
	tot := map[string]float64{}
	grand := 0.0
	for _, it := range items {
		out := toFloat(it[outKey])
		if out <= 0.005 {
			continue
		}
		key := strField(it, partyID)
		if key == "" {
			key = "name:" + strField(it, partyName)
		}
		a := by[key]
		if a == nil {
			a = &agingAgg{id: key, name: strField(it, partyName), b: map[string]float64{}}
			by[key] = a
		}
		days := overdueDays(strField(it, dueKey), asOf)
		bk := agingBucket(days)
		a.b[bk] += out
		a.total += out
		tot[bk] += out
		grand += out
		row := map[string]any{}
		for k, v := range it {
			row[k] = v
		}
		row["daysOverdue"], row["bucket"] = int64(math.Max(0, float64(days))), bk
		a.items = append(a.items, row)
	}
	rows := []map[string]any{}
	for _, a := range by {
		r := map[string]any{"partyId": a.id, "partyName": a.name, "total": fmtMoney2(a.total), "items": a.items}
		for _, k := range agingKeys {
			r[k] = fmtMoney2(a.b[k])
		}
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return toFloat(rows[i]["total"]) > toFloat(rows[j]["total"]) })
	totals := map[string]any{"total": fmtMoney2(grand)}
	for _, k := range agingKeys {
		totals[k] = fmtMoney2(tot[k])
	}
	return map[string]any{"asOf": asOf, "rows": rows, "totals": totals}
}

/* ============================== ACCOUNTS PAYABLE ============================== */

// payablesOpen: invoice pembelian terposting yang masih memiliki sisa utang.
func (h *Handler) payablesOpen(ctx context.Context) ([]map[string]any, error) {
	invs, err := h.listDocs(ctx, colPInvoices)
	if err != nil {
		return nil, err
	}
	runs, err := h.listDocs(ctx, colAPRuns)
	if err != nil {
		return nil, err
	}
	busy := map[string]string{}
	for _, r := range runs {
		if inStrs([]string{"draft", "pending_approval", "approved", "revision"}, strField(r, "status")) {
			for _, it := range anyList(r["items"]) {
				if it["executed"] != true {
					busy[strField(it, "invoiceId")] = strField(r, "runNumber")
				}
			}
		}
	}
	out := []map[string]any{}
	for _, inv := range invs {
		if strField(inv, "status") != "posted" {
			continue
		}
		out0 := toFloat(inv["outstanding"])
		if out0 <= 0.005 {
			continue
		}
		id := strField(inv, "id")
		out = append(out, map[string]any{
			"invoiceId": id, "invoiceNumber": strField(inv, "invoiceNumber"), "supplierInvoiceNumber": strField(inv, "supplierInvoiceNumber"),
			"supplierId": strField(inv, "supplierId"), "supplierName": strField(inv, "supplierName"), "poNumber": strField(inv, "poNumber"),
			"invoiceDate": strField(inv, "invoiceDate"), "dueDate": strField(inv, "dueDate"), "amount": toFloat(inv["total"]), "outstanding": out0,
			"paymentStatus": strField(inv, "paymentStatus"), "inRun": busy[id],
		})
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "dueDate") < strField(out[j], "dueDate") })
	return out, nil
}

// ListAPOpen: GET /api/finance/ap/open?asOf=
func (h *Handler) ListAPOpen(w http.ResponseWriter, r *http.Request) {
	asOf, msg := asOfParam(r.URL.Query())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	list, err := h.payablesOpen(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	for _, p := range list {
		d := overdueDays(strField(p, "dueDate"), asOf)
		p["daysOverdue"], p["bucket"] = int64(math.Max(0, float64(d))), agingBucket(d)
	}
	writeJSON(w, http.StatusOK, list)
}

// APAging: GET /api/finance/ap/aging?asOf=
func (h *Handler) APAging(w http.ResponseWriter, r *http.Request) {
	asOf, msg := asOfParam(r.URL.Query())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	list, err := h.payablesOpen(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, buildAging(list, "supplierId", "supplierName", "dueDate", "outstanding", asOf))
}

// APSchedule: GET /api/finance/ap/schedule?days=30 — jadwal pembayaran: terlambat + jatuh tempo dalam N hari ke depan.
func (h *Handler) APSchedule(w http.ResponseWriter, r *http.Request) {
	days := 30
	if s := r.URL.Query().Get("days"); s != "" {
		if _, err := fmt.Sscanf(s, "%d", &days); err != nil || days < 1 || days > 180 {
			writeError(w, http.StatusBadRequest, "days 1-180")
			return
		}
	}
	today := ymd(todayWIB())
	end := addDays(today, days)
	list, err := h.payablesOpen(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	overdue, upcoming := []map[string]any{}, []map[string]any{}
	var tOver, tUp float64
	for _, p := range list {
		due := strField(p, "dueDate")
		switch {
		case due != "" && due < today:
			overdue = append(overdue, p)
			tOver += toFloat(p["outstanding"])
		case due == "" || due <= end:
			upcoming = append(upcoming, p)
			tUp += toFloat(p["outstanding"])
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"today": today, "until": end, "overdue": overdue, "upcoming": upcoming, "overdueTotal": fmtMoney2(tOver), "upcomingTotal": fmtMoney2(tUp)})
}

type apRunIn struct {
	PaymentDate   string `json:"paymentDate"`
	BankAccountID string `json:"bankAccountId"`
	Method        string `json:"method"`
	Notes         string `json:"notes"`
	Items         []struct {
		InvoiceID string  `json:"invoiceId"`
		Amount    float64 `json:"amount"`
	} `json:"items"`
}

const apRunNotFound = "payment run tidak ditemukan"

func (h *Handler) buildAPRun(ctx context.Context, in *apRunIn, selfID string) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.PaymentDate, in.BankAccountID, in.Method, in.Notes = t(in.PaymentDate), t(in.BankAccountID), t(in.Method), t(in.Notes)
	if in.Method == "" {
		in.Method = "transfer"
	}
	today := ymd(todayWIB())
	switch {
	case in.PaymentDate == "" || !okDate(in.PaymentDate) || in.PaymentDate < today:
		return nil, "tanggal rencana bayar wajib dan tidak boleh di masa lalu", nil
	case !inStrs([]string{"transfer", "cash", "giro"}, in.Method):
		return nil, "metode harus transfer, cash, atau giro", nil
	case len(in.Notes) > 500:
		return nil, "catatan maksimal 500 karakter", nil
	case len(in.Items) == 0 || len(in.Items) > 100:
		return nil, "pilih 1-100 invoice", nil
	}
	bank, msg, err := h.loadBankAccount(ctx, in.BankAccountID)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	if (in.Method == "cash") != (strField(bank, "type") == "cash") {
		return nil, "metode cash harus memakai akun kas, dan transfer/giro memakai rekening bank", nil
	}
	open, err := h.payablesOpen(ctx)
	if err != nil {
		return nil, "", err
	}
	idx := map[string]map[string]any{}
	for _, p := range open {
		idx[strField(p, "invoiceId")] = p
	}
	runs, err := h.listDocs(ctx, colAPRuns)
	if err != nil {
		return nil, "", err
	}
	used := map[string]string{}
	for _, r := range runs {
		if strField(r, "id") == selfID || !inStrs([]string{"draft", "pending_approval", "approved", "revision"}, strField(r, "status")) {
			continue
		}
		for _, it := range anyList(r["items"]) {
			if it["executed"] != true {
				used[strField(it, "invoiceId")] = strField(r, "runNumber")
			}
		}
	}
	items := []any{}
	total := 0.0
	seen := map[string]bool{}
	for i, it := range in.Items {
		n := i + 1
		inv := idx[strings.TrimSpace(it.InvoiceID)]
		amt := fmtMoney2(it.Amount)
		switch {
		case inv == nil:
			return nil, fmt.Sprintf("invoice #%d tidak ditemukan atau sudah lunas", n), nil
		case seen[it.InvoiceID]:
			return nil, fmt.Sprintf("invoice #%d terduplikasi", n), nil
		case used[it.InvoiceID] != "":
			return nil, fmt.Sprintf("%s sudah ada pada payment run %s", strField(inv, "invoiceNumber"), used[it.InvoiceID]), nil
		case !validMoney(amt) || amt <= 0 || amt > toFloat(inv["outstanding"])+0.005:
			return nil, fmt.Sprintf("%s: nominal harus 0 < nominal <= sisa utang (%s)", strField(inv, "invoiceNumber"), fmtRp(toFloat(inv["outstanding"]))), nil
		}
		seen[it.InvoiceID] = true
		total += amt
		items = append(items, map[string]any{
			"invoiceId": it.InvoiceID, "invoiceNumber": strField(inv, "invoiceNumber"), "supplierName": strField(inv, "supplierName"), "dueDate": strField(inv, "dueDate"),
			"outstanding": toFloat(inv["outstanding"]), "amount": amt, "executed": false,
		})
	}
	return map[string]any{
		"paymentDate": in.PaymentDate, "bankAccountId": in.BankAccountID, "bankAccountName": strField(bank, "name"), "bankGl": strField(bank, "glAccount"), "method": in.Method,
		"notes": in.Notes, "items": items, "total": fmtMoney2(total), "itemCount": int64(len(items)),
	}, "", nil
}

// ListAPRuns: GET /api/finance/ap/runs
func (h *Handler) ListAPRuns(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colAPRuns)
	if err != nil {
		serverError(w, err)
		return
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

func (h *Handler) saveAPRun(w http.ResponseWriter, r *http.Request, create bool) {
	var in apRunIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	if create {
		d, msg, err := h.buildAPRun(r.Context(), &in, "")
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		d["status"], d["history"] = "draft", []any{histEntry(u, name, "create", "", "draft", "")}
		d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
		period := todayWIB().Format("200601")
		ref, _, err := h.createNumbered(r.Context(), colAPRuns, "apr_"+period, "APR", period, "runNumber", d)
		if err != nil {
			serverError(w, err)
			return
		}
		h.writeDoc(w, r, ref, http.StatusCreated)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colAPRuns, apRunNotFound)
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "payment run berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	d, msg, err := h.buildAPRun(r.Context(), &in, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))}, firestore.Update{Path: "updatedAt", Value: now})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, apRunNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CreateAPRun: POST /api/finance/ap/runs
func (h *Handler) CreateAPRun(w http.ResponseWriter, r *http.Request) { h.saveAPRun(w, r, true) }

// UpdateAPRun: PUT /api/finance/ap/runs/{id}
func (h *Handler) UpdateAPRun(w http.ResponseWriter, r *http.Request) { h.saveAPRun(w, r, false) }

// GetAPRun: GET /api/finance/ap/runs/{id}
func (h *Handler) GetAPRun(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colAPRuns, apRunNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// DeleteAPRun: DELETE /api/finance/ap/runs/{id}
func (h *Handler) DeleteAPRun(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colAPRuns, apRunNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected", "cancelled"}, st) {
		writeError(w, http.StatusConflict, "payment run berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) apRunMove(w http.ResponseWriter, r *http.Request, from []string, to, action, note string, needNote bool) {
	ref, d, ok := h.loadDoc(w, r, colAPRuns, apRunNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs(from, st) {
		writeError(w, http.StatusConflict, "payment run berstatus \""+st+"\" tidak dapat diproses")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: to}, {Path: "decisionNote", Value: note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, action, st, to, note))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, from, ups); writeTxError(w, err, apRunNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitAPRun: POST /api/finance/ap/runs/{id}/submit — pembayaran selalu melalui approval.
func (h *Handler) SubmitAPRun(w http.ResponseWriter, r *http.Request) {
	h.apRunMove(w, r, []string{"draft", "revision"}, "pending_approval", "submit", "", false)
}

// CancelAPRun: POST /api/finance/ap/runs/{id}/cancel {note}
func (h *Handler) CancelAPRun(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	h.apRunMove(w, r, []string{"draft", "revision", "pending_approval", "approved"}, "cancelled", "cancel", note, true)
}

// DecideAPRun: POST /api/finance/ap/runs/{id}/{approve|reject|revise} {note}
func (h *Handler) DecideAPRun(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		note, ok := noteFromBody(w, r, action != "approve")
		if !ok {
			return
		}
		ref, d, ok := h.loadDoc(w, r, colAPRuns, apRunNotFound)
		if !ok {
			return
		}
		u := middleware.FromContext(r.Context())
		if strField(d, "status") == "pending_approval" && strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
			writeError(w, http.StatusForbidden, "pembuat payment run tidak dapat menyetujui/menolak miliknya sendiri")
			return
		}
		_ = ref
		to := map[string]string{"approve": "approved", "reject": "rejected", "revise": "revision"}[action]
		h.apRunMove(w, r, []string{"pending_approval"}, to, action, note, action != "approve")
	}
}

// applyAPPayment mencatat pembayaran pada invoice pembelian (mengurangi sisa utang & buku utang). Mengembalikan indeks pembayaran.
func (h *Handler) applyAPPayment(ctx context.Context, invID string, amount float64, date, method, reference, bankID, runID string, u *middleware.User, name string) (int, error) {
	ref := h.FS.Collection(colPInvoices).Doc(invID)
	idx := -1
	err := h.FS.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if strField(d, "status") != "posted" {
			return uerr(http.StatusConflict, "invoice "+strField(d, "invoiceNumber")+" belum diposting")
		}
		out := toFloat(d["outstanding"])
		if amount > out+0.005 {
			return uerr(http.StatusConflict, "nominal melebihi sisa utang "+strField(d, "invoiceNumber")+" ("+fmtRp(out)+")")
		}
		var apRef *firestore.DocumentRef
		if id := strField(d, "apEntryId"); id != "" {
			apRef = h.FS.Collection(colAPLedger).Doc(id)
			if _, err := tx.Get(apRef); err != nil {
				return err
			}
		}
		rest, ps := fmtMoney2(out-amount), "partial"
		if rest <= 0.005 {
			rest, ps = 0, "paid"
		}
		pays := anyList(d["payments"])
		idx = len(pays)
		now := time.Now()
		pays = append(pays, map[string]any{
			"amount": amount, "date": date, "method": method, "reference": reference, "note": "payment run", "paidBy": name, "recordedAt": now,
			"bankAccountId": bankID, "payRunId": runID,
		})
		if apRef != nil {
			st := "open"
			if ps == "paid" {
				st = "paid"
			}
			if err := tx.Update(apRef, []firestore.Update{{Path: "outstanding", Value: rest}, {Path: "status", Value: st}}); err != nil {
				return err
			}
		}
		return tx.Update(ref, []firestore.Update{
			{Path: "payments", Value: toAnyList(pays)}, {Path: "outstanding", Value: rest}, {Path: "paymentStatus", Value: ps},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "payment", "posted", "posted", fmtRp(amount)+" via "+reference))}, {Path: "updatedAt", Value: now},
		})
	})
	return idx, err
}

// ExecuteAPRun: POST /api/finance/ap/runs/{id}/execute — membayar invoice pada run yang sudah disetujui.
func (h *Handler) ExecuteAPRun(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colAPRuns, apRunNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "approved" {
		writeError(w, http.StatusConflict, "hanya payment run yang sudah disetujui yang dapat dieksekusi (status: "+st+")")
		return
	}
	today := ymd(todayWIB())
	closed, err := h.closedPeriods(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if closed[periodOf(today)] {
		writeError(w, http.StatusConflict, "periode "+periodOf(today)+" sudah ditutup; pembayaran tidak dapat diposting")
		return
	}
	bank, msg, err := h.loadBankAccount(r.Context(), strField(d, "bankAccountId"))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusConflict, "rekening pembayaran: "+msg)
		return
	}
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	method, runNo := strField(d, "method"), strField(d, "runNumber")
	items := anyList(d["items"])
	errs := []any{}
	paid := 0.0
	for i, it := range items {
		if it["executed"] == true {
			continue
		}
		amt, invID := toFloat(it["amount"]), strField(it, "invoiceId")
		idx, err := h.applyAPPayment(r.Context(), invID, amt, today, method, runNo, ref.ID, ref.ID, u, name)
		if err != nil {
			errs = append(errs, strField(it, "invoiceNumber")+": "+err.Error())
			continue
		}
		jn, _, jerr := h.postJournal(r.Context(), u, name, &journalSpec{
			Date: today, Type: "auto", Description: "Pembayaran invoice " + strField(it, "invoiceNumber") + " — " + strField(it, "supplierName") + " (" + runNo + ")",
			Lines:      []jLine{{Account: s.APAccount, Debit: amt}, {Account: strField(bank, "glAccount"), Credit: amt}},
			SourceType: "ap_payment", SourceID: invID, SourceKey: fmt.Sprintf("ap_payment:%s:%d", invID, idx), SourceNumber: strField(it, "invoiceNumber"),
		})
		if jerr != nil && !isAlreadyExists(jerr) {
			errs = append(errs, strField(it, "invoiceNumber")+": dibayar tetapi jurnal gagal ("+jerr.Error()+"); jalankan sinkronisasi GL")
		}
		tn, terr := h.recordSystemCashTxn(r.Context(), u, name, cashSpec{
			AccountID: strField(d, "bankAccountId"), Type: "payment", Date: today, Amount: amt, Counterparty: strField(it, "supplierName"), Reference: runNo,
			Description: "Pembayaran invoice " + strField(it, "invoiceNumber"), Source: "ap_payment", SourceID: invID, SourceKey: fmt.Sprintf("ap_payment:%s:%d", invID, idx),
		})
		if terr != nil {
			errs = append(errs, strField(it, "invoiceNumber")+": mutasi bank gagal dicatat ("+terr.Error()+")")
		}
		it["executed"], it["paidDate"], it["journalNumber"], it["cashTxnNumber"] = true, today, jn, tn
		items[i] = it
		paid += amt
	}
	done := true
	for _, it := range items {
		if it["executed"] != true {
			done = false
		}
	}
	to := "approved"
	if done {
		to = "executed"
	}
	ups := []firestore.Update{
		{Path: "items", Value: toAnyList(items)}, {Path: "status", Value: to}, {Path: "executeErrors", Value: errs}, {Path: "executedAt", Value: time.Now()},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "execute", "approved", to, fmt.Sprintf("dibayar %s, %d kesalahan", fmtRp(paid), len(errs))))}, {Path: "updatedAt", Value: time.Now()},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* =========================== ACCOUNTS RECEIVABLE =========================== */

const arNotFound = "invoice pelanggan tidak ditemukan"

type arInput struct {
	SOID        string `json:"soId"`
	DOID        string `json:"doId"` // opsional: dasar penagihan Delivery Order
	InvoiceDate string `json:"invoiceDate"`
	DueDate     string `json:"dueDate"`
	TermDays    int    `json:"termDays"`
	Notes       string `json:"notes"`
	Reference   string `json:"reference"`
	Items       []struct {
		SOLine int     `json:"soLine"`
		Qty    float64 `json:"qty"`
	} `json:"items"`
}

// invoicedBySO: qty yang sudah ditagihkan per (soId|baris), tidak termasuk invoice batal dan invoice yang sedang diedit.
func (h *Handler) invoicedBySO(ctx context.Context, soID, excludeID string) (map[int]float64, error) {
	list, err := h.docsWhere(ctx, colARInvoices, "soId", soID)
	if err != nil {
		return nil, err
	}
	out := map[int]float64{}
	for _, inv := range list {
		if strField(inv, "id") == excludeID || strField(inv, "status") == "cancelled" {
			continue
		}
		for _, it := range anyList(inv["items"]) {
			out[int(toInt(it["soLine"]))] += toFloat(it["qty"])
		}
	}
	return out, nil
}

func (h *Handler) buildARInvoice(ctx context.Context, in *arInput, selfID string) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.SOID, in.InvoiceDate, in.DueDate, in.Notes, in.Reference = t(in.SOID), t(in.InvoiceDate), t(in.DueDate), t(in.Notes), t(in.Reference)
	in.DOID = t(in.DOID)
	if in.TermDays == 0 {
		in.TermDays = 30
	}
	if in.DueDate == "" && okDate(in.InvoiceDate) {
		in.DueDate = addDays(in.InvoiceDate, in.TermDays)
	}
	switch {
	case badID(in.SOID):
		return nil, "pilih Sales Order", nil
	case in.InvoiceDate == "" || !okDate(in.InvoiceDate):
		return nil, "tanggal invoice wajib (YYYY-MM-DD)", nil
	case !okDate(in.DueDate) || in.DueDate < in.InvoiceDate:
		return nil, "jatuh tempo tidak valid atau sebelum tanggal invoice", nil
	case in.TermDays < 0 || in.TermDays > 365 || len(in.Notes) > 500 || len(in.Reference) > 100:
		return nil, "termin 0-365 hari, catatan maks 500, referensi maks 100 karakter", nil
	case len(in.Items) == 0 || len(in.Items) > 100:
		return nil, "pilih 1-100 baris untuk ditagihkan", nil
	}
	snap, err := h.FS.Collection("sales_orders").Doc(in.SOID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "Sales Order tidak ditemukan", nil
		}
		return nil, "", err
	}
	so := snap.Data()
	soItems := anyList(so["items"])
	if inStrs([]string{"draft", "pending_approval", "rejected", "revision", "cancelled"}, strField(so, "status")) {
		return nil, "SO berstatus \"" + strField(so, "status") + "\" belum dapat ditagih", nil
	}
	ss, err := h.loadSalesSettings(ctx)
	if err != nil {
		return nil, "", err
	}
	// Dasar penagihan: qty terkirim (default) atau qty pesanan; SO lama tanpa status mengikuti qty pesanan.
	byDelivery := ss.BillingBasis == "delivery" && strField(so, "status") != ""
	var doDoc map[string]any
	doQty := map[int]float64{}
	if in.DOID != "" {
		if badID(in.DOID) {
			return nil, "Delivery Order tidak valid", nil
		}
		ds, err := h.FS.Collection(colDO).Doc(in.DOID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "Delivery Order tidak ditemukan", nil
			}
			return nil, "", err
		}
		doDoc = ds.Data()
		if strField(doDoc, "soId") != in.SOID || (strField(doDoc, "status") != "shipped" && strField(doDoc, "status") != "delivered") {
			return nil, "Delivery Order harus milik SO ini dan sudah dikirim", nil
		}
		for _, di := range anyList(doDoc["items"]) {
			doQty[int(toInt(di["soLine"]))] += toFloat(di["qty"])
		}
	}
	done, err := h.invoicedBySO(ctx, in.SOID, selfID)
	if err != nil {
		return nil, "", err
	}
	items := []any{}
	subtotal := 0.0
	seen := map[int]bool{}
	for i, it := range in.Items {
		n := i + 1
		if it.SOLine < 0 || it.SOLine >= len(soItems) || seen[it.SOLine] {
			return nil, fmt.Sprintf("baris #%d: baris SO tidak valid atau terduplikasi", n), nil
		}
		seen[it.SOLine] = true
		so0 := soItems[it.SOLine]
		limit := toFloat(so0["qty"])
		if byDelivery {
			limit = toFloat(so0["delivered"])
		}
		rest := limit - done[it.SOLine]
		if !isWhole(it.Qty) || it.Qty <= 0 || it.Qty > rest {
			return nil, fmt.Sprintf("baris #%d (%s): qty harus bilangan bulat 1..%v (sisa terkirim/terpesan yang belum ditagih)", n, strField(so0, "name"), rest), nil
		}
		if doDoc != nil {
			if dq, found := doQty[it.SOLine]; !found || it.Qty > dq {
				return nil, fmt.Sprintf("baris #%d (%s): qty melebihi qty pada Delivery Order %s", n, strField(so0, "name"), strField(doDoc, "doNumber")), nil
			}
		}
		amt := fmtMoney2(it.Qty * toFloat(so0["price"]))
		subtotal += amt
		items = append(items, map[string]any{"soLine": int64(it.SOLine), "productId": strField(so0, "productId"), "name": strField(so0, "name"), "sku": strField(so0, "sku"), "qty": it.Qty, "price": toFloat(so0["price"]), "amount": amt})
	}
	taxPct := toFloat(so["taxPercent"])
	tax := fmtMoney2(subtotal * taxPct / 100)
	npwp := ""
	if cs, err := h.FS.Collection("customers").Doc(strField(so, "customerId")).Get(ctx); err == nil {
		npwp = strField(cs.Data(), "npwp")
	}
	return map[string]any{
		"soId": in.SOID, "soNumber": strField(so, "soNumber"), "doId": in.DOID, "doNumber": strField(doDoc, "doNumber"), "customerId": strField(so, "customerId"), "customerName": strField(so, "customerName"), "customerNpwp": npwp,
		"invoiceDate": in.InvoiceDate, "dueDate": in.DueDate, "termDays": int64(in.TermDays), "notes": in.Notes, "reference": in.Reference,
		"items": items, "subtotal": fmtMoney2(subtotal), "taxPercent": taxPct, "taxAmount": tax, "total": fmtMoney2(subtotal + tax),
	}, "", nil
}

// ListARInvoices: GET /api/finance/ar/invoices
func (h *Handler) ListARInvoices(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colARInvoices)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	for _, inv := range list {
		if st := strField(inv, "status"); (st == "issued" || st == "partial") && toFloat(inv["outstanding"]) > 0.005 {
			inv["daysOverdue"] = int64(math.Max(0, float64(overdueDays(strField(inv, "dueDate"), today))))
		}
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

// GetARInvoice: GET /api/finance/ar/invoices/{id}
func (h *Handler) GetARInvoice(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colARInvoices, arNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// BillableOrders: GET /api/finance/ar/billable-orders — SO dengan sisa qty yang dapat ditagih (menurut dasar penagihan),
// beserta daftar Delivery Order terkirim sebagai dasar penagihan alternatif.
func (h *Handler) BillableOrders(w http.ResponseWriter, r *http.Request) {
	sos, err := h.listDocs(r.Context(), "sales_orders")
	if err != nil {
		serverError(w, err)
		return
	}
	invs, err := h.listDocs(r.Context(), colARInvoices)
	if err != nil {
		serverError(w, err)
		return
	}
	dos, err := h.listDocs(r.Context(), colDO)
	if err != nil {
		serverError(w, err)
		return
	}
	ss, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	done := map[string]map[int]float64{}
	for _, inv := range invs {
		if strField(inv, "status") == "cancelled" {
			continue
		}
		id := strField(inv, "soId")
		if done[id] == nil {
			done[id] = map[int]float64{}
		}
		for _, it := range anyList(inv["items"]) {
			done[id][int(toInt(it["soLine"]))] += toFloat(it["qty"])
		}
	}
	doBySO := map[string][]any{}
	for _, d := range dos {
		if st := strField(d, "status"); st != "shipped" && st != "delivered" {
			continue
		}
		lines := []any{}
		for _, it := range anyList(d["items"]) {
			lines = append(lines, map[string]any{"soLine": toInt(it["soLine"]), "qty": toFloat(it["qty"])})
		}
		doBySO[strField(d, "soId")] = append(doBySO[strField(d, "soId")], map[string]any{"id": strField(d, "id"), "doNumber": strField(d, "doNumber"), "shippedDate": strField(d, "shippedDate"), "lines": lines})
	}
	out := []map[string]any{}
	for _, so := range sos {
		st := strField(so, "status")
		if inStrs([]string{"draft", "pending_approval", "rejected", "revision", "cancelled"}, st) {
			continue
		}
		byDelivery := ss.BillingBasis == "delivery" && st != ""
		id := strField(so, "id")
		lines := []any{}
		for i, it := range anyList(so["items"]) {
			limit := toFloat(it["qty"])
			if byDelivery {
				limit = toFloat(it["delivered"])
			}
			if rest := limit - done[id][i]; rest > 0 {
				lines = append(lines, map[string]any{"soLine": int64(i), "name": strField(it, "name"), "qty": toFloat(it["qty"]), "delivered": toFloat(it["delivered"]), "remaining": rest, "price": toFloat(it["price"])})
			}
		}
		if len(lines) > 0 {
			out = append(out, map[string]any{"soId": id, "soNumber": strField(so, "soNumber"), "customerId": strField(so, "customerId"), "customerName": strField(so, "customerName"), "orderDate": strField(so, "orderDate"), "taxPercent": toFloat(so["taxPercent"]), "paymentTermDays": toInt(so["paymentTermDays"]), "basis": ss.BillingBasis, "byDelivery": byDelivery, "deliveries": doBySO[id], "lines": lines})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "soNumber") > strField(out[j], "soNumber") })
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) saveARInvoice(w http.ResponseWriter, r *http.Request, create bool) {
	var in arInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	if create {
		d, msg, err := h.buildARInvoice(r.Context(), &in, "")
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		d["status"], d["outstanding"], d["receipts"], d["reminders"], d["writeOffs"] = "draft", 0.0, []any{}, []any{}, []any{}
		d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
		d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
		period := strings.ReplaceAll(periodOf(in.InvoiceDate), "-", "")
		ref, _, err := h.createNumbered(r.Context(), colARInvoices, "inv_"+period, "INV", period, "invoiceNumber", d)
		if err != nil {
			serverError(w, err)
			return
		}
		h.writeDoc(w, r, ref, http.StatusCreated)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colARInvoices, arNotFound)
	if !ok {
		return
	}
	if st := strField(old, "status"); st != "draft" {
		writeError(w, http.StatusConflict, "invoice berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	if in.SOID != strField(old, "soId") {
		writeError(w, http.StatusBadRequest, "Sales Order pada invoice tidak dapat diubah")
		return
	}
	d, msg, err := h.buildARInvoice(r.Context(), &in, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", "draft", "draft", ""))}, firestore.Update{Path: "updatedAt", Value: now})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft"}, ups); writeTxError(w, err, arNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CreateARInvoice: POST /api/finance/ar/invoices
func (h *Handler) CreateARInvoice(w http.ResponseWriter, r *http.Request) {
	h.saveARInvoice(w, r, true)
}

// UpdateARInvoice: PUT /api/finance/ar/invoices/{id}
func (h *Handler) UpdateARInvoice(w http.ResponseWriter, r *http.Request) {
	h.saveARInvoice(w, r, false)
}

// DeleteARInvoice: DELETE /api/finance/ar/invoices/{id}
func (h *Handler) DeleteARInvoice(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colARInvoices, arNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "cancelled" {
		writeError(w, http.StatusConflict, "hanya invoice draft/batal yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// IssueARInvoice: POST /api/finance/ar/invoices/{id}/issue — menerbitkan invoice, mencatat piutang dan jurnal.
func (h *Handler) IssueARInvoice(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colARInvoices, arNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	if st := strField(d, "status"); st != "draft" {
		writeError(w, http.StatusConflict, "hanya invoice draft yang dapat diterbitkan")
		return
	}
	// validasi ulang qty terhadap SO (invoice lain mungkin terbit sejak draft dibuat)
	in := arInput{SOID: strField(d, "soId"), InvoiceDate: strField(d, "invoiceDate"), DueDate: strField(d, "dueDate"), TermDays: int(toInt(d["termDays"])), Notes: strField(d, "notes"), Reference: strField(d, "reference")}
	for _, it := range anyList(d["items"]) {
		in.Items = append(in.Items, struct {
			SOLine int     `json:"soLine"`
			Qty    float64 `json:"qty"`
		}{int(toInt(it["soLine"])), toFloat(it["qty"])})
	}
	if _, msg, err := h.buildARInvoice(r.Context(), &in, ref.ID); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	subtotal, tax, total := toFloat(d["subtotal"]), toFloat(d["taxAmount"]), toFloat(d["total"])
	lines := []jLine{{Account: s.ARAccount, Debit: total}, {Account: s.SalesAccount, Credit: subtotal}}
	if tax > 0 {
		lines = append(lines, jLine{Account: s.VATOutAccount, Credit: tax})
	}
	no := strField(d, "invoiceNumber")
	jn, jid, err := h.postJournal(r.Context(), u, name, &journalSpec{
		Date: strField(d, "invoiceDate"), Type: "auto", Description: "Invoice penjualan " + no + " — " + strField(d, "customerName"), Lines: lines,
		SourceType: "ar_invoice", SourceID: ref.ID, SourceKey: "ar_invoice:" + ref.ID, SourceNumber: no,
	})
	if err != nil {
		if isAlreadyExists(err) {
			writeError(w, http.StatusConflict, "jurnal invoice sudah ada")
			return
		}
		writeTxError(w, err, arNotFound)
		return
	}
	if tax > 0 {
		_ = h.recordTaxEntry(r.Context(), u, name, taxEntrySpec{
			Kind: "output", DocType: "ar_invoice", DocID: ref.ID, DocNumber: no, Date: strField(d, "invoiceDate"), PartnerName: strField(d, "customerName"),
			PartnerNPWP: strField(d, "customerNpwp"), Base: subtotal, Rate: toFloat(d["taxPercent"]), Amount: tax,
		})
	}
	ups := []firestore.Update{
		{Path: "status", Value: "issued"}, {Path: "outstanding", Value: total}, {Path: "issuedAt", Value: time.Now()}, {Path: "journalId", Value: jid}, {Path: "journalNumber", Value: jn},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "issue", "draft", "issued", jn))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft"}, ups); writeTxError(w, err, arNotFound) {
		return
	}
	h.refreshSO(r.Context(), strField(d, "soId"))
	h.writeDoc(w, r, ref, http.StatusOK)
}

// VoidARInvoice: POST /api/finance/ar/invoices/{id}/void {note} — batalkan invoice terbit tanpa penerimaan (jurnal dibalik).
func (h *Handler) VoidARInvoice(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colARInvoices, arNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if st == "draft" {
		writeError(w, http.StatusConflict, "invoice draft cukup dihapus")
		return
	}
	if st != "issued" || len(anyList(d["receipts"])) > 0 || len(anyList(d["writeOffs"])) > 0 {
		writeError(w, http.StatusConflict, "hanya invoice terbit tanpa penerimaan/write-off yang dapat dibatalkan")
		return
	}
	jsnap, err := h.FS.Collection(colJournals).Doc(strField(d, "journalId")).Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	orig := jsnap.Data()
	orig["id"] = jsnap.Ref.ID
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if _, err := h.reverseJournal(r.Context(), orig, ymd(todayWIB()), "pembatalan invoice "+strField(d, "invoiceNumber")+": "+note, "reversal:"+jsnap.Ref.ID, u, name); err != nil {
		writeTxError(w, err, arNotFound)
		return
	}
	h.voidTaxEntries(r.Context(), "ar_invoice", ref.ID)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"}, {Path: "outstanding", Value: 0.0}, {Path: "voidNote", Value: note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "void", st, "cancelled", note))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"issued"}, ups); writeTxError(w, err, arNotFound) {
		return
	}
	h.refreshSO(r.Context(), strField(d, "soId"))
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ReceiptARInvoice: POST /api/finance/ar/invoices/{id}/receipts {amount,date,method,bankAccountId,reference,note}
func (h *Handler) ReceiptARInvoice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Amount        float64 `json:"amount"`
		Date          string  `json:"date"`
		Method        string  `json:"method"`
		BankAccountID string  `json:"bankAccountId"`
		Reference     string  `json:"reference"`
		Note          string  `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Date, in.Method, in.BankAccountID, in.Reference, in.Note = t(in.Date), t(in.Method), t(in.BankAccountID), t(in.Reference), t(in.Note)
	if in.Method == "" {
		in.Method = "transfer"
	}
	in.Amount = fmtMoney2(in.Amount)
	today := ymd(todayWIB())
	switch {
	case !validMoney(in.Amount) || in.Amount <= 0:
		return400(w, "nominal penerimaan harus lebih dari 0")
		return
	case in.Date == "" || !okDate(in.Date) || in.Date > today:
		return400(w, "tanggal penerimaan wajib dan tidak boleh di masa depan")
		return
	case !inStrs([]string{"transfer", "cash", "giro"}, in.Method):
		return400(w, "metode harus transfer, cash, atau giro")
		return
	case len(in.Reference) > 100 || len(in.Note) > 300:
		return400(w, "referensi maks 100 dan catatan maks 300 karakter")
		return
	}
	bank, msg, err := h.loadBankAccount(r.Context(), in.BankAccountID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		return400(w, "rekening penerima: "+msg)
		return
	}
	if (in.Method == "cash") != (strField(bank, "type") == "cash") {
		return400(w, "metode cash harus memakai akun kas, dan transfer/giro memakai rekening bank")
		return
	}
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	closed, err := h.closedPeriods(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if closed[periodOf(in.Date)] {
		return400(w, "periode "+periodOf(in.Date)+" sudah ditutup")
		return
	}
	ref := h.FS.Collection(colARInvoices).Doc(r.PathValue("id"))
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	var inv map[string]any
	idx, applied, excess := 0, 0.0, 0.0
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if st := strField(d, "status"); st != "issued" && st != "partial" {
			return uerr(http.StatusConflict, "penerimaan hanya untuk invoice terbit/sebagian (status: "+st+")")
		}
		out := toFloat(d["outstanding"])
		applied, excess = math.Min(in.Amount, out), math.Max(0, in.Amount-out)
		rest := fmtMoney2(out - applied)
		st := "partial"
		if rest <= 0.005 {
			rest, st = 0, "paid"
		}
		rcs := anyList(d["receipts"])
		idx = len(rcs)
		rcs = append(rcs, map[string]any{"amount": in.Amount, "applied": applied, "excess": excess, "date": in.Date, "method": in.Method, "bankAccountId": in.BankAccountID, "reference": in.Reference, "note": in.Note, "by": name, "recordedAt": time.Now()})
		inv = d
		return tx.Update(ref, []firestore.Update{
			{Path: "receipts", Value: toAnyList(rcs)}, {Path: "outstanding", Value: rest}, {Path: "status", Value: st},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "receipt", strField(d, "status"), st, fmtRp(in.Amount)))}, {Path: "updatedAt", Value: time.Now()},
		})
	})
	if writeTxError(w, err, arNotFound) {
		return
	}
	no := strField(inv, "invoiceNumber")
	lines := []jLine{{Account: strField(bank, "glAccount"), Debit: in.Amount}, {Account: s.ARAccount, Credit: applied}}
	if excess > 0.004 {
		lines = append(lines, jLine{Account: s.CustomerCreditAccount, Credit: fmtMoney2(excess)})
	}
	warn := ""
	if _, _, jerr := h.postJournal(r.Context(), u, name, &journalSpec{
		Date: in.Date, Type: "auto", Description: "Penerimaan invoice " + no + " — " + strField(inv, "customerName"), Lines: lines,
		SourceType: "ar_receipt", SourceID: ref.ID, SourceKey: fmt.Sprintf("ar_receipt:%s:%d", ref.ID, idx), SourceNumber: no,
	}); jerr != nil && !isAlreadyExists(jerr) {
		warn = "jurnal gagal diposting: " + jerr.Error()
	}
	if _, terr := h.recordSystemCashTxn(r.Context(), u, name, cashSpec{
		AccountID: in.BankAccountID, Type: "receipt", Date: in.Date, Amount: in.Amount, Counterparty: strField(inv, "customerName"), Reference: firstNonEmpty(in.Reference, no),
		Description: "Penerimaan invoice " + no, Source: "ar_receipt", SourceID: ref.ID, SourceKey: fmt.Sprintf("ar_receipt:%s:%d", ref.ID, idx),
	}); terr != nil && warn == "" {
		warn = "mutasi bank gagal dicatat: " + terr.Error()
	}
	snap, err := ref.Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	out := snapToMap(snap)
	if warn != "" {
		out["warning"] = warn
	}
	writeJSON(w, http.StatusOK, out)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// WriteOffARInvoice: POST /api/finance/ar/invoices/{id}/writeoff {amount, reason} (Manager/Admin) — selisih kecil sesuai batas pengaturan.
func (h *Handler) WriteOffARInvoice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Amount float64 `json:"amount"`
		Reason string  `json:"reason"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Reason, in.Amount = strings.TrimSpace(in.Reason), fmtMoney2(in.Amount)
	if !validMoney(in.Amount) || in.Amount <= 0 || in.Reason == "" || len(in.Reason) > 300 {
		return400(w, "nominal > 0 dan alasan wajib (maks 300 karakter)")
		return
	}
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if in.Amount > s.ARWriteOffLimit {
		return400(w, "write-off melebihi batas "+fmtRp(s.ARWriteOffLimit)+" (Admin dapat mengubah batas di pengaturan)")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colARInvoices, arNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	out := toFloat(d["outstanding"])
	if (st != "issued" && st != "partial") || in.Amount > out+0.005 {
		writeError(w, http.StatusConflict, "write-off hanya untuk invoice berjalan dan tidak boleh melebihi sisa piutang ("+fmtRp(out)+")")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	wos := anyList(d["writeOffs"])
	idx := len(wos)
	no := strField(d, "invoiceNumber")
	if _, _, err := h.postJournal(r.Context(), u, name, &journalSpec{
		Date: ymd(todayWIB()), Type: "auto", Description: "Write-off selisih piutang " + no + ": " + in.Reason,
		Lines:      []jLine{{Account: s.WriteOffAccount, Debit: in.Amount}, {Account: s.ARAccount, Credit: in.Amount}},
		SourceType: "ar_writeoff", SourceID: ref.ID, SourceKey: fmt.Sprintf("ar_writeoff:%s:%d", ref.ID, idx), SourceNumber: no,
	}); err != nil {
		writeTxError(w, err, arNotFound)
		return
	}
	rest, nst := fmtMoney2(out-in.Amount), st
	if rest <= 0.005 {
		rest, nst = 0, "paid"
	}
	wos = append(wos, map[string]any{"amount": in.Amount, "reason": in.Reason, "date": ymd(todayWIB()), "by": name})
	ups := []firestore.Update{
		{Path: "writeOffs", Value: toAnyList(wos)}, {Path: "outstanding", Value: rest}, {Path: "status", Value: nst},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "writeoff", st, nst, fmtRp(in.Amount)+": "+in.Reason))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, arNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ReminderARInvoice: POST /api/finance/ar/invoices/{id}/reminder {channel, note} — mencatat pengingat penagihan bertingkat (1-3).
func (h *Handler) ReminderARInvoice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Channel string `json:"channel"`
		Note    string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Channel, in.Note = strings.TrimSpace(in.Channel), strings.TrimSpace(in.Note)
	if !inStrs([]string{"email", "phone", "whatsapp", "letter", "visit"}, in.Channel) || len(in.Note) > 300 {
		return400(w, "kanal harus email, phone, whatsapp, letter, atau visit; catatan maks 300 karakter")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colARInvoices, arNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if (st != "issued" && st != "partial") || overdueDays(strField(d, "dueDate"), ymd(todayWIB())) <= 0 {
		writeError(w, http.StatusConflict, "pengingat hanya untuk invoice yang sudah melewati jatuh tempo dan belum lunas")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	rem := anyList(d["reminders"])
	level := len(rem) + 1
	if level > 3 {
		level = 3
	}
	rem = append(rem, map[string]any{"level": int64(level), "date": ymd(todayWIB()), "channel": in.Channel, "note": in.Note, "by": name})
	ups := []firestore.Update{
		{Path: "reminders", Value: toAnyList(rem)}, {Path: "lastReminderDate", Value: ymd(todayWIB())},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "reminder", st, st, fmt.Sprintf("tingkat %d via %s", level, in.Channel)))}, {Path: "updatedAt", Value: time.Now()},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

func (h *Handler) receivablesOpen(ctx context.Context) ([]map[string]any, error) {
	list, err := h.listDocs(ctx, colARInvoices)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, inv := range list {
		if st := strField(inv, "status"); (st == "issued" || st == "partial") && toFloat(inv["outstanding"]) > 0.005 {
			out = append(out, map[string]any{
				"invoiceId": strField(inv, "id"), "invoiceNumber": strField(inv, "invoiceNumber"), "customerId": strField(inv, "customerId"), "customerName": strField(inv, "customerName"),
				"soNumber": strField(inv, "soNumber"), "invoiceDate": strField(inv, "invoiceDate"), "dueDate": strField(inv, "dueDate"), "amount": toFloat(inv["total"]),
				"outstanding": toFloat(inv["outstanding"]), "reminders": int64(len(anyList(inv["reminders"]))), "lastReminderDate": strField(inv, "lastReminderDate"),
			})
		}
	}
	return out, nil
}

// ARAging: GET /api/finance/ar/aging?asOf=
func (h *Handler) ARAging(w http.ResponseWriter, r *http.Request) {
	asOf, msg := asOfParam(r.URL.Query())
	if msg != "" {
		return400(w, msg)
		return
	}
	list, err := h.receivablesOpen(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, buildAging(list, "customerId", "customerName", "dueDate", "outstanding", asOf))
}

// ARReminders: GET /api/finance/ar/reminders — invoice jatuh tempo yang perlu diingatkan (belum diingatkan dalam jeda pengaturan).
func (h *Handler) ARReminders(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	list, err := h.receivablesOpen(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	out := []map[string]any{}
	for _, inv := range list {
		days := overdueDays(strField(inv, "dueDate"), today)
		if days <= 0 {
			continue
		}
		last := strField(inv, "lastReminderDate")
		if last != "" {
			if gap, ok := dayDiff(last, today); ok && gap < s.ReminderGapDays {
				continue
			}
		}
		lvl := int(toInt(inv["reminders"])) + 1
		if lvl > 3 {
			lvl = 3
		}
		inv["daysOverdue"], inv["nextLevel"] = int64(days), int64(lvl)
		out = append(out, inv)
	}
	sort.Slice(out, func(i, j int) bool { return toInt(out[i]["daysOverdue"]) > toInt(out[j]["daysOverdue"]) })
	writeJSON(w, http.StatusOK, out)
}
