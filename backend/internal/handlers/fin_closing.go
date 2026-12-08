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

// 1.7 Financial Closing & Reconciliation.
//
// Penutupan dilakukan per bulan dan berurutan (periode sebelumnya harus sudah ditutup). Alur dokumen penutupan (fin_closings):
//   in_progress -> pending_approval -> closed ; revision | rejected | cancelled ; closed -> reopened (Admin, hanya periode tertutup terakhir).
//  1. Finance memulai penutupan periode yang sudah berakhir; sistem membuat checklist manual (penyelesaian tiap departemen, accrual, pajak, tinjauan).
//  2. "Validasi" menjalankan pemeriksaan otomatis: jurnal/transaksi kas tertunda, invoice AP/AR belum final, penyusutan aset tertunda, dokumen modul belum
//     disinkronkan ke GL, rekonsiliasi bank, subledger AP/AR vs GL, persediaan vs GL (peringatan), register aset vs GL, trial balance seimbang, pajak, amortisasi prepaid.
//     Severity error memblokir pengajuan; warn memerlukan catatan pengakuan.
//  3. Jurnal penyesuaian: accrual (dibalik otomatis awal periode berikutnya) dan amortisasi biaya dibayar dimuka.
//  4. Diajukan -> disetujui (Manager/Admin; pembuat tidak dapat menyetujui sendiri). Saat disetujui: validasi ulang, jurnal penutup tahun (bila Desember),
//     snapshot laporan final (trial balance, laba rugi bulan & YTD, neraca), periode ditutup (semua jalur posting menolak), dan periode berikutnya dibuka.
//  5. Buka kembali (Admin) hanya untuk periode tertutup terakhir; jurnal penutup tahun ikut dibalik.

type closeItem struct {
	Key, Label string
}

var closingTemplate = []closeItem{
	{"dept", "Setiap departemen telah menyelesaikan transaksi dan dokumen yang tertunda"},
	{"accrual", "Accrual, biaya dibayar dimuka, dan jurnal penyesuaian lain telah dicatat"},
	{"tax", "Pajak periode ini telah direkonsiliasi (dan dilaporkan bila jatuh tempo)"},
	{"review", "Laporan sementara (trial balance, laba rugi, neraca) telah ditinjau Finance"},
}

const closingNotFound = "penutupan periode tidak ditemukan"

func monthIndex(period string) int {
	var y, m int
	fmt.Sscanf(period, "%d-%d", &y, &m)
	return y*12 + m
}

func (h *Handler) latestClosedPeriod(ctx context.Context) (string, error) {
	closed, err := h.closedPeriods(ctx)
	if err != nil {
		return "", err
	}
	last := ""
	for p := range closed {
		if p > last {
			last = p
		}
	}
	return last, nil
}

/* --------------------------------- periode --------------------------------- */

// ListPeriods: GET /api/finance/periods — status periode akuntansi (36 bulan terakhir sampai bulan berjalan).
func (h *Handler) ListPeriods(w http.ResponseWriter, r *http.Request) {
	docs, err := h.listDocs(r.Context(), colGLPeriods)
	if err != nil {
		serverError(w, err)
		return
	}
	cls, err := h.listDocs(r.Context(), colClosings)
	if err != nil {
		serverError(w, err)
		return
	}
	closed, err := h.closedPeriods(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	pd := map[string]map[string]any{}
	for _, d := range docs {
		pd[strField(d, "period")] = d
	}
	active := map[string]map[string]any{}
	for _, c := range cls {
		if inStrs([]string{"in_progress", "pending_approval", "revision", "closed"}, strField(c, "status")) {
			active[strField(c, "period")] = c
		}
	}
	today := ymd(todayWIB())
	cur := today[:7]
	out := []map[string]any{}
	p := cur
	for i := 0; i < 36; i++ {
		_, to := monthRange(p)
		prev := ""
		if t, ok := parseDay(p + "-01"); ok {
			prev = t.AddDate(0, -1, 0).Format("2006-01")
		}
		row := map[string]any{"period": p, "status": "open", "ended": to < today, "closingId": "", "closingNumber": "", "closingStatus": ""}
		if closed[p] {
			row["status"] = "closed"
		}
		if d := pd[p]; d != nil {
			row["closedAt"], row["closedByName"] = d["closedAt"], strField(d, "closedByName")
		}
		if c := active[p]; c != nil {
			row["closingId"], row["closingNumber"], row["closingStatus"] = strField(c, "id"), strField(c, "closingNumber"), strField(c, "status")
		}
		row["previousClosed"] = prev == "" || closed[prev]
		out = append(out, row)
		p = prev
	}
	writeJSON(w, http.StatusOK, out)
}

/* ------------------------------ pemeriksaan otomatis ------------------------------ */

func (h *Handler) closingChecks(ctx context.Context, period string) ([]map[string]any, error) {
	from, to := monthRange(period)
	s, err := h.loadFinSettings(ctx)
	if err != nil {
		return nil, err
	}
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.postedRows(ctx)
	if err != nil {
		return nil, err
	}
	checks := []map[string]any{}
	add := func(key, label, sev, detail string, n int) {
		checks = append(checks, map[string]any{"key": key, "label": label, "severity": sev, "detail": detail, "count": int64(n)})
	}
	sevN := func(n int, bad string) string {
		if n > 0 {
			return bad
		}
		return "ok"
	}

	// jurnal tertunda
	js, err := h.listDocs(ctx, colJournals)
	if err != nil {
		return nil, err
	}
	n := 0
	for _, j := range js {
		if strField(j, "period") == period && inStrs([]string{"draft", "pending_approval", "revision"}, strField(j, "status")) {
			n++
		}
	}
	add("journals", "Jurnal belum diposting (draft / menunggu approval)", sevN(n, "error"), fmt.Sprintf("%d jurnal", n), n)

	// transaksi kas tertunda
	txs, err := h.listDocs(ctx, colCashTxns)
	if err != nil {
		return nil, err
	}
	n = 0
	for _, t := range txs {
		if strField(t, "period") == period && inStrs([]string{"draft", "pending_approval", "revision"}, strField(t, "status")) {
			n++
		}
	}
	add("cash", "Transaksi kas/bank belum diposting", sevN(n, "error"), fmt.Sprintf("%d transaksi", n), n)

	// invoice pembelian belum final, payment run belum dieksekusi, invoice AR draft
	invs, err := h.listDocs(ctx, colPInvoices)
	if err != nil {
		return nil, err
	}
	n = 0
	for _, i := range invs {
		if d := dateOfAny(i["invoiceDate"]); d >= from && d <= to && !inStrs([]string{"posted", "cancelled", "rejected"}, strField(i, "status")) {
			n++
		}
	}
	add("ap_pending", "Invoice pembelian belum diposting (matching/approval belum selesai)", sevN(n, "warn"), fmt.Sprintf("%d invoice", n), n)
	runs, err := h.listDocs(ctx, colAPRuns)
	if err != nil {
		return nil, err
	}
	n = 0
	for _, r := range runs {
		if strField(r, "status") == "approved" && strField(r, "paymentDate") <= to {
			n++
		}
	}
	add("ap_runs", "Payment run disetujui tetapi belum dieksekusi", sevN(n, "warn"), fmt.Sprintf("%d payment run", n), n)
	ars, err := h.listDocs(ctx, colARInvoices)
	if err != nil {
		return nil, err
	}
	n = 0
	for _, i := range ars {
		if d := strField(i, "invoiceDate"); strField(i, "status") == "draft" && d >= from && d <= to {
			n++
		}
	}
	add("ar_draft", "Invoice pelanggan masih draft", sevN(n, "warn"), fmt.Sprintf("%d invoice", n), n)

	// aset: persetujuan & penyusutan
	assets, err := h.listDocs(ctx, colAssets)
	if err != nil {
		return nil, err
	}
	n = 0
	for _, a := range assets {
		if inStrs([]string{"draft", "pending_approval", "revision"}, strField(a, "status")) && strField(a, "acquisitionDate") <= to {
			n++
		}
	}
	add("asset_pending", "Aset belum disetujui / belum masuk register", sevN(n, "warn"), fmt.Sprintf("%d aset", n), n)
	due := h.dueDepreciations(assets, period)
	add("depreciation", "Penyusutan aset sampai periode ini sudah diposting", sevN(len(due), "error"), fmt.Sprintf("%d entri penyusutan tertunda", len(due)), len(due))

	// dokumen modul belum masuk GL
	res, err := h.syncSources(ctx, nil, "", from, to, true)
	if err != nil {
		return nil, err
	}
	add("sync", "Dokumen modul lain sudah disinkronkan ke GL", sevN(res.Posted, "error"), fmt.Sprintf("%d dokumen belum masuk GL", res.Posted), res.Posted)
	add("unmapped", "Seluruh akun modul sudah dipetakan ke bagan akun", sevN(len(res.Unmapped), "error"), strings.Join(res.Unmapped, ", "), len(res.Unmapped))

	// rekonsiliasi bank
	banks, err := h.listDocs(ctx, colBankAccounts)
	if err != nil {
		return nil, err
	}
	recs, err := h.listDocs(ctx, colBankRecons)
	if err != nil {
		return nil, err
	}
	missing := []string{}
	for _, b := range banks {
		if b["active"] == false || strField(b, "type") != "bank" || strField(b, "openingDate") > to {
			continue
		}
		ok := false
		for _, r := range recs {
			if strField(r, "accountId") == strField(b, "id") && strField(r, "status") == "reconciled" && strField(r, "statementDate") >= to {
				ok = true
				break
			}
		}
		if !ok {
			missing = append(missing, strField(b, "name"))
		}
	}
	add("bank", "Rekonsiliasi bank selesai sampai akhir periode", sevN(len(missing), "error"), strings.Join(missing, ", "), len(missing))

	// subledger AP vs GL
	apSub := 0.0
	for _, i := range invs {
		if strField(i, "status") != "posted" || dateOfAny(i["invoiceDate"]) > to {
			continue
		}
		bal := toFloat(i["total"])
		for _, p := range anyList(i["payments"]) {
			if dateOfAny(p["date"]) <= to {
				bal -= toFloat(p["amount"])
			}
		}
		apSub += bal
	}
	apGL := accountBalanceAsOf(rows, coa, s.APAccount, to)
	dAP := fmtMoney2(apSub - apGL)
	add("ap_recon", "Subledger utang usaha = saldo GL", map[bool]string{true: "ok", false: "error"}[math.Abs(dAP) < 1], fmt.Sprintf("subledger %s, GL %s, selisih %s", fmtRp(apSub), fmtRp(apGL), fmtRp(dAP)), int(math.Min(1, math.Abs(dAP))))

	// subledger AR vs GL
	arSub := 0.0
	for _, i := range ars {
		if inStrs([]string{"draft", "cancelled"}, strField(i, "status")) || strField(i, "invoiceDate") > to {
			continue
		}
		bal := toFloat(i["total"])
		for _, r := range anyList(i["receipts"]) {
			if strField(r, "date") <= to {
				bal -= toFloat(r["applied"])
			}
		}
		for _, w := range anyList(i["writeOffs"]) {
			if strField(w, "date") <= to {
				bal -= toFloat(w["amount"])
			}
		}
		arSub += bal
	}
	arGL := accountBalanceAsOf(rows, coa, s.ARAccount, to)
	dAR := fmtMoney2(arSub - arGL)
	add("ar_recon", "Subledger piutang usaha = saldo GL", map[bool]string{true: "ok", false: "error"}[math.Abs(dAR) < 1], fmt.Sprintf("subledger %s, GL %s, selisih %s", fmtRp(arSub), fmtRp(arGL), fmtRp(dAR)), int(math.Min(1, math.Abs(dAR))))

	// persediaan vs GL (nilai persediaan saat ini; hanya indikatif)
	if _, sum, err := h.valuationRows(ctx); err == nil {
		inv := toFloat(sum["totalValue"])
		gl := accountBalanceAsOf(rows, coa, "1-1400", to)
		d := fmtMoney2(inv - gl)
		add("inventory", "Nilai persediaan (modul Inventory) mendekati saldo GL 1-1400", map[bool]string{true: "ok", false: "warn"}[math.Abs(d) < 1], fmt.Sprintf("inventory %s, GL %s, selisih %s (nilai persediaan saat ini)", fmtRp(inv), fmtRp(gl), fmtRp(d)), int(math.Min(1, math.Abs(d))))
	}

	// register aset vs GL
	if rc, err := h.assetRecon(ctx, to); err == nil {
		add("asset_recon", "Register aset = saldo GL (aset & akumulasi penyusutan)", map[bool]string{true: "ok", false: "error"}[rc["ok"] == true], "", map[bool]int{true: 0, false: 1}[rc["ok"] == true])
	}

	// trial balance
	tb, err := h.trialBalance(ctx, from, to, false)
	if err != nil {
		return nil, err
	}
	add("tb", "Trial balance seimbang", map[bool]string{true: "ok", false: "error"}[tb["balanced"] == true], "", map[bool]int{true: 0, false: 1}[tb["balanced"] == true])

	// pajak
	entries, err := h.listDocs(ctx, colTaxEntries)
	if err != nil {
		return nil, err
	}
	ne := len(entriesOf(entries, period, ""))
	filings, err := h.docsWhere(ctx, colTaxFilings, "period", period)
	if err != nil {
		return nil, err
	}
	filed := false
	for _, f := range filings {
		if strField(f, "taxType") == "ppn" && inStrs([]string{"paid", "reported"}, strField(f, "status")) {
			filed = true
		}
	}
	taxSev := "ok"
	if ne > 0 && !filed {
		taxSev = "warn"
	}
	add("tax", "PPN periode ini sudah disetor/dilaporkan", taxSev, fmt.Sprintf("%d entri pajak", ne), map[bool]int{true: 1, false: 0}[taxSev == "warn"])

	// amortisasi prepaid
	pre, err := h.listDocs(ctx, colPrepaids)
	if err != nil {
		return nil, err
	}
	n = 0
	for _, p := range pre {
		if p["active"] != false && prepaidDue(p, period) {
			n++
		}
	}
	add("prepaid", "Amortisasi biaya dibayar dimuka periode ini telah dijalankan", sevN(n, "warn"), fmt.Sprintf("%d item belum diamortisasi", n), n)
	return checks, nil
}

func summarizeChecks(checks []map[string]any) (int, int) {
	e, w := 0, 0
	for _, c := range checks {
		switch strField(c, "severity") {
		case "error":
			e++
		case "warn":
			w++
		}
	}
	return e, w
}

/* ----------------------------- biaya dibayar dimuka ----------------------------- */

type prepaidIn struct {
	Description    string  `json:"description"`
	TotalAmount    float64 `json:"totalAmount"`
	StartPeriod    string  `json:"startPeriod"`
	Months         int     `json:"months"`
	ExpenseAccount string  `json:"expenseAccount"`
	PrepaidAccount string  `json:"prepaidAccount"`
}

// prepaidDue: apakah amortisasi periode tersebut masih harus dijalankan.
func prepaidDue(p map[string]any, period string) bool {
	start := strField(p, "startPeriod")
	idx := monthIndex(period) - monthIndex(start)
	if idx < 0 || idx >= int(toInt(p["months"])) {
		return false
	}
	am, _ := p["amortized"].(map[string]any)
	_, done := am[period]
	return !done
}

func prepaidAmount(p map[string]any, period string) float64 {
	months, total := int(toInt(p["months"])), toFloat(p["totalAmount"])
	idx := monthIndex(period) - monthIndex(strField(p, "startPeriod"))
	base := math.Floor(total/float64(months)*100) / 100
	if idx == months-1 {
		return fmtMoney2(total - base*float64(months-1))
	}
	return base
}

// ListPrepaids: GET /api/finance/prepaids
func (h *Handler) ListPrepaids(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colPrepaids)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, p := range list {
		am, _ := p["amortized"].(map[string]any)
		done := 0.0
		for _, v := range am {
			if m, ok := v.(map[string]any); ok {
				done += toFloat(m["amount"])
			}
		}
		p["amortizedTotal"], p["remaining"] = fmtMoney2(done), fmtMoney2(toFloat(p["totalAmount"]) - done)
	}
	sort.Slice(list, func(i, j int) bool { return strField(list[i], "startPeriod") > strField(list[j], "startPeriod") })
	writeJSON(w, http.StatusOK, list)
}

// CreatePrepaid: POST /api/finance/prepaids — jadwal amortisasi biaya dibayar dimuka (pembayaran awal dicatat terpisah ke akun biaya dibayar dimuka).
func (h *Handler) CreatePrepaid(w http.ResponseWriter, r *http.Request) {
	var in prepaidIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Description, in.StartPeriod, in.ExpenseAccount, in.PrepaidAccount = t(in.Description), t(in.StartPeriod), t(in.ExpenseAccount), t(in.PrepaidAccount)
	in.TotalAmount = fmtMoney2(in.TotalAmount)
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if in.PrepaidAccount == "" {
		in.PrepaidAccount = s.PrepaidAccount
	}
	switch {
	case in.Description == "" || len(in.Description) > 200:
		return400(w, "deskripsi wajib (maks 200 karakter)")
		return
	case !validMoney(in.TotalAmount) || in.TotalAmount <= 0:
		return400(w, "total biaya harus lebih dari 0")
		return
	case len(in.StartPeriod) != 7 || !okDate(in.StartPeriod+"-01"):
		return400(w, "periode mulai harus YYYY-MM")
		return
	case in.Months < 2 || in.Months > 120:
		return400(w, "jumlah bulan amortisasi 2-120")
		return
	}
	coa, err := h.loadCOA(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if e := coa.byCode[in.ExpenseAccount]; e == nil || strField(e, "type") != "expense" || e["active"] == false {
		return400(w, "pilih akun beban yang aktif")
		return
	}
	if p := coa.byCode[in.PrepaidAccount]; p == nil || strField(p, "type") != "asset" || p["active"] == false {
		return400(w, "akun biaya dibayar dimuka harus akun aset yang aktif")
		return
	}
	closed, err := h.closedPeriods(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if closed[in.StartPeriod] {
		return400(w, "periode mulai sudah ditutup")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ref := h.FS.Collection(colPrepaids).NewDoc()
	if _, err := ref.Create(r.Context(), map[string]any{
		"description": in.Description, "totalAmount": in.TotalAmount, "startPeriod": in.StartPeriod, "months": int64(in.Months), "expenseAccount": in.ExpenseAccount,
		"prepaidAccount": in.PrepaidAccount, "active": true, "amortized": map[string]any{}, "createdAt": now, "createdBy": u.UID, "createdByName": name,
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// DeactivatePrepaid: POST /api/finance/prepaids/{id}/deactivate
func (h *Handler) DeactivatePrepaid(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colPrepaids, "biaya dibayar dimuka tidak ditemukan")
	if !ok {
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{{Path: "active", Value: false}}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* -------------------------------- dokumen penutupan -------------------------------- */

func closingSlim(c map[string]any) map[string]any {
	out := make(map[string]any, len(c))
	for k, v := range c {
		if k != "checks" && k != "reports" && k != "history" && k != "checklist" && k != "adjustments" {
			out[k] = v
		}
	}
	return out
}

// ListClosings: GET /api/finance/closing
func (h *Handler) ListClosings(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colClosings)
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		out = append(out, closingSlim(c))
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "period") > strField(out[j], "period") })
	writeJSON(w, http.StatusOK, out)
}

// GetClosing: GET /api/finance/closing/{id}
func (h *Handler) GetClosing(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colClosings, closingNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// StartClosing: POST /api/finance/closing {period}
func (h *Handler) StartClosing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Period string `json:"period"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Period = strings.TrimSpace(in.Period)
	if len(in.Period) != 7 || !okDate(in.Period+"-01") {
		return400(w, "periode harus YYYY-MM")
		return
	}
	_, to := monthRange(in.Period)
	if to >= ymd(todayWIB()) {
		return400(w, "periode belum berakhir; penutupan dilakukan setelah akhir bulan")
		return
	}
	closed, err := h.closedPeriods(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if closed[in.Period] {
		writeError(w, http.StatusConflict, "periode sudah ditutup")
		return
	}
	// periode sebelumnya yang memiliki jurnal harus sudah ditutup
	js, err := h.listDocs(r.Context(), colJournals)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, j := range js {
		if p := strField(j, "period"); p != "" && p < in.Period && strField(j, "status") == "posted" && !closed[p] {
			writeError(w, http.StatusConflict, "tutup periode "+p+" terlebih dahulu (penutupan harus berurutan)")
			return
		}
	}
	existing, err := h.docsWhere(r.Context(), colClosings, "period", in.Period)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, c := range existing {
		if inStrs([]string{"in_progress", "pending_approval", "revision"}, strField(c, "status")) {
			writeError(w, http.StatusConflict, "sudah ada proses penutupan "+strField(c, "closingNumber")+" untuk periode ini")
			return
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	items := make([]any, len(closingTemplate))
	for i, t := range closingTemplate {
		items[i] = map[string]any{"key": t.Key, "label": t.Label, "type": "template", "done": false, "assignee": "", "note": ""}
	}
	d := map[string]any{
		"period": in.Period, "status": "in_progress", "checklist": items, "checks": []any{}, "adjustments": []any{}, "reports": map[string]any{},
		"history": []any{histEntry(u, name, "start", "", "in_progress", in.Period)}, "createdAt": time.Now(), "updatedAt": time.Now(), "createdBy": u.UID, "createdByName": name,
	}
	period := strings.ReplaceAll(in.Period, "-", "")
	ref, _, err := h.createNumbered(r.Context(), colClosings, "cls_"+period, "CLS", period, "closingNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

func closingEditable(st string) bool { return st == "in_progress" || st == "revision" }

// UpdateChecklist: POST /api/finance/closing/{id}/checklist {items:[{key,done,assignee,note}], add:"label"}
func (h *Handler) UpdateChecklist(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []struct {
			Key      string `json:"key"`
			Done     bool   `json:"done"`
			Assignee string `json:"assignee"`
			Note     string `json:"note"`
		} `json:"items"`
		Add string `json:"add"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colClosings, closingNotFound)
	if !ok {
		return
	}
	if !closingEditable(strField(d, "status")) {
		writeError(w, http.StatusConflict, "checklist hanya dapat diubah saat penutupan berjalan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	list := anyList(d["checklist"])
	for _, it := range in.Items {
		for _, c := range list {
			if strField(c, "key") == it.Key {
				if len(it.Assignee) > 80 || len(it.Note) > 200 {
					return400(w, "penanggung jawab maks 80 dan catatan maks 200 karakter")
					return
				}
				if it.Done && c["done"] != true {
					c["doneBy"], c["doneAt"] = name, time.Now()
				}
				c["done"], c["assignee"], c["note"] = it.Done, strings.TrimSpace(it.Assignee), strings.TrimSpace(it.Note)
			}
		}
	}
	if add := strings.TrimSpace(in.Add); add != "" {
		if len(add) > 200 || len(list) >= 30 {
			return400(w, "butir checklist maks 200 karakter dan 30 butir")
			return
		}
		list = append(list, map[string]any{"key": fmt.Sprintf("custom_%d", time.Now().UnixNano()), "label": add, "type": "custom", "done": false, "assignee": "", "note": ""})
	}
	ups := []firestore.Update{{Path: "checklist", Value: toAnyList(list)}, {Path: "updatedAt", Value: time.Now()}}
	if err := h.txUpdateIf(r.Context(), ref, []string{strField(d, "status")}, ups); writeTxError(w, err, closingNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ValidateClosing: POST /api/finance/closing/{id}/validate
func (h *Handler) ValidateClosing(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colClosings, closingNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if !closingEditable(st) {
		writeError(w, http.StatusConflict, "validasi hanya saat penutupan berjalan")
		return
	}
	checks, err := h.closingChecks(r.Context(), strField(d, "period"))
	if err != nil {
		serverError(w, err)
		return
	}
	e, wn := summarizeChecks(checks)
	ups := []firestore.Update{{Path: "checks", Value: toAnyList(checks)}, {Path: "errorCount", Value: int64(e)}, {Path: "warnCount", Value: int64(wn)}, {Path: "validatedAt", Value: time.Now()}, {Path: "updatedAt", Value: time.Now()}}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, closingNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// AccrualClosing: POST /api/finance/closing/{id}/accrual {description, expenseAccount, amount, costCenterId}
// — accrual dibukukan akhir periode (Dr beban / Cr biaya yang masih harus dibayar) dan dibalik otomatis awal periode berikutnya.
func (h *Handler) AccrualClosing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Description    string  `json:"description"`
		ExpenseAccount string  `json:"expenseAccount"`
		Amount         float64 `json:"amount"`
		CostCenterID   string  `json:"costCenterId"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Description, in.ExpenseAccount, in.Amount = strings.TrimSpace(in.Description), strings.TrimSpace(in.ExpenseAccount), fmtMoney2(in.Amount)
	ref, d, ok := h.loadDoc(w, r, colClosings, closingNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if !closingEditable(st) {
		writeError(w, http.StatusConflict, "accrual hanya saat penutupan berjalan")
		return
	}
	if in.Description == "" || len(in.Description) > 200 || !validMoney(in.Amount) || in.Amount <= 0 {
		return400(w, "uraian wajib (maks 200) dan nominal harus lebih dari 0")
		return
	}
	coa, err := h.loadCOA(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if e := coa.byCode[in.ExpenseAccount]; e == nil || strField(e, "type") != "expense" {
		return400(w, "pilih akun beban")
		return
	}
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	period := strField(d, "period")
	_, to := monthRange(period)
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	jn, jid, err := h.postJournal(r.Context(), u, name, &journalSpec{
		Date: to, Type: "adjusting", AutoReverse: true, Description: "Accrual " + period + ": " + in.Description,
		Lines:      []jLine{{Account: in.ExpenseAccount, Debit: in.Amount, CostCenterID: in.CostCenterID}, {Account: s.AccruedAccount, Credit: in.Amount}},
		SourceType: "closing_accrual", SourceID: ref.ID, SourceNumber: strField(d, "closingNumber"),
	})
	if err != nil {
		writeTxError(w, err, closingNotFound)
		return
	}
	revNo := ""
	if js, err := h.FS.Collection(colJournals).Doc(jid).Get(r.Context()); err == nil {
		orig := js.Data()
		orig["id"] = jid
		if n, e := h.reverseJournal(r.Context(), orig, firstOfNextPeriod(period), "pembalikan accrual otomatis", "autorev:"+jid, u, name); e == nil {
			revNo = n
		}
	}
	adj := anyList(d["adjustments"])
	adj = append(adj, map[string]any{"kind": "accrual", "description": in.Description, "amount": in.Amount, "journalId": jid, "journalNumber": jn, "reversalNumber": revNo, "by": name, "at": time.Now()})
	ups := []firestore.Update{
		{Path: "adjustments", Value: toAnyList(adj)}, {Path: "history", Value: appendHist(d, histEntry(u, name, "adjust", st, st, "accrual "+jn))}, {Path: "updatedAt", Value: time.Now()},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// PrepaidRunClosing: POST /api/finance/closing/{id}/prepaid-run — amortisasi biaya dibayar dimuka untuk periode ini.
func (h *Handler) PrepaidRunClosing(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colClosings, closingNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if !closingEditable(st) {
		writeError(w, http.StatusConflict, "amortisasi hanya saat penutupan berjalan")
		return
	}
	period := strField(d, "period")
	_, to := monthRange(period)
	list, err := h.listDocs(r.Context(), colPrepaids)
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	adj := anyList(d["adjustments"])
	posted, total := 0, 0.0
	for _, p := range list {
		if p["active"] == false || !prepaidDue(p, period) {
			continue
		}
		amt := prepaidAmount(p, period)
		if amt <= 0 {
			continue
		}
		id := strField(p, "id")
		jn, _, err := h.postJournal(r.Context(), u, name, &journalSpec{
			Date: to, Type: "adjusting", Description: "Amortisasi biaya dibayar dimuka " + period + ": " + strField(p, "description"),
			Lines:      []jLine{{Account: strField(p, "expenseAccount"), Debit: amt}, {Account: strField(p, "prepaidAccount"), Credit: amt}},
			SourceType: "prepaid", SourceID: id, SourceKey: "prepaid:" + id + ":" + period, SourceNumber: strField(d, "closingNumber"),
		})
		if err != nil && !isAlreadyExists(err) {
			writeTxError(w, err, closingNotFound)
			return
		}
		if _, err := h.FS.Collection(colPrepaids).Doc(id).Update(r.Context(), []firestore.Update{{Path: "amortized." + period, Value: map[string]any{"amount": amt, "journalNumber": jn}}}); err != nil {
			serverError(w, err)
			return
		}
		adj = append(adj, map[string]any{"kind": "prepaid", "description": strField(p, "description"), "amount": amt, "journalNumber": jn, "by": name, "at": time.Now()})
		posted++
		total += amt
	}
	ups := []firestore.Update{
		{Path: "adjustments", Value: toAnyList(adj)}, {Path: "history", Value: appendHist(d, histEntry(u, name, "adjust", st, st, fmt.Sprintf("amortisasi prepaid %d item, %s", posted, fmtRp(total))))}, {Path: "updatedAt", Value: time.Now()},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"posted": posted, "total": fmtMoney2(total)})
}

// SubmitClosing: POST /api/finance/closing/{id}/submit {ackNote}
func (h *Handler) SubmitClosing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AckNote string `json:"ackNote"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.AckNote = strings.TrimSpace(in.AckNote)
	ref, d, ok := h.loadDoc(w, r, colClosings, closingNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if !closingEditable(st) {
		writeError(w, http.StatusConflict, "penutupan berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	for _, c := range anyList(d["checklist"]) {
		if c["done"] != true {
			writeError(w, http.StatusConflict, "checklist belum selesai: "+strField(c, "label"))
			return
		}
	}
	checks, err := h.closingChecks(r.Context(), strField(d, "period"))
	if err != nil {
		serverError(w, err)
		return
	}
	e, wn := summarizeChecks(checks)
	if e > 0 {
		bad := []string{}
		for _, c := range checks {
			if strField(c, "severity") == "error" {
				bad = append(bad, strField(c, "label"))
			}
		}
		_, _ = ref.Update(r.Context(), []firestore.Update{{Path: "checks", Value: toAnyList(checks)}, {Path: "errorCount", Value: int64(e)}, {Path: "warnCount", Value: int64(wn)}})
		writeError(w, http.StatusConflict, "penutupan diblokir validasi: "+strings.Join(bad, "; "))
		return
	}
	if wn > 0 && (in.AckNote == "" || len(in.AckNote) > 300) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("ada %d peringatan; isi catatan pengakuan (maks 300 karakter)", wn))
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "pending_approval"}, {Path: "checks", Value: toAnyList(checks)}, {Path: "errorCount", Value: int64(e)}, {Path: "warnCount", Value: int64(wn)},
		{Path: "ackNote", Value: in.AckNote}, {Path: "validatedAt", Value: time.Now()},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "submit", st, "pending_approval", in.AckNote))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, closingNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// yearEndJournal membuat jurnal penutup tahun (pendapatan & beban -> laba ditahan). Mengembalikan nomor & id ("" bila tidak ada saldo).
func (h *Handler) yearEndJournal(ctx context.Context, period string, u *middleware.User, name string) (string, string, error) {
	s, err := h.loadFinSettings(ctx)
	if err != nil {
		return "", "", err
	}
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return "", "", err
	}
	rows, err := h.postedRows(ctx)
	if err != nil {
		return "", "", err
	}
	year, bal := period[:4], map[string]float64{}
	for _, g := range rows {
		if strings.HasPrefix(g.Date, year) && g.Type != "closing" {
			if t := strField(coa.byCode[g.Code], "type"); t == "revenue" || t == "expense" {
				bal[g.Code] += g.Debit - g.Credit
			}
		}
	}
	codes := make([]string, 0, len(bal))
	for c := range bal {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	lines := []jLine{}
	net := 0.0
	for _, c := range codes {
		v := fmtMoney2(bal[c])
		if math.Abs(v) < 0.005 {
			continue
		}
		if v > 0 { // saldo debit (beban) -> kredit untuk menutup
			lines = append(lines, jLine{Account: c, Credit: v})
		} else {
			lines = append(lines, jLine{Account: c, Debit: -v})
		}
		net -= v // laba positif bila kredit lebih besar
	}
	if len(lines) == 0 {
		return "", "", nil
	}
	net = fmtMoney2(net)
	if net > 0 {
		lines = append(lines, jLine{Account: s.RetainedEarnings, Credit: net})
	} else if net < 0 {
		lines = append(lines, jLine{Account: s.RetainedEarnings, Debit: -net})
	}
	_, to := monthRange(period)
	n, id, err := h.postJournal(ctx, u, name, &journalSpec{
		Date: to, Type: "closing", Description: "Jurnal penutup tahun " + year + " (laba rugi ke laba ditahan)", Lines: lines,
		SourceType: "year_end", SourceID: year, SourceKey: "year_end:" + year, SourceNumber: year,
	})
	if isAlreadyExists(err) {
		return "", "", nil
	}
	return n, id, err
}

// DecideClosing: POST /api/finance/closing/{id}/{approve|reject|revise} {note}
func (h *Handler) DecideClosing(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		note, ok := noteFromBody(w, r, action != "approve")
		if !ok {
			return
		}
		ref, d, ok := h.loadDoc(w, r, colClosings, closingNotFound)
		if !ok {
			return
		}
		u := middleware.FromContext(r.Context())
		if strField(d, "status") != "pending_approval" {
			writeError(w, http.StatusConflict, "penutupan tidak sedang menunggu persetujuan")
			return
		}
		if strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
			writeError(w, http.StatusForbidden, "pembuat penutupan tidak dapat menyetujui/menolak penutupannya sendiri")
			return
		}
		name, _ := h.userIdentity(r.Context(), u)
		now := time.Now()
		if action != "approve" {
			to := map[string]string{"reject": "rejected", "revise": "revision"}[action]
			ups := []firestore.Update{
				{Path: "status", Value: to}, {Path: "decisionNote", Value: note},
				{Path: "history", Value: appendHist(d, histEntry(u, name, action, "pending_approval", to, note))}, {Path: "updatedAt", Value: now},
			}
			if err := h.txUpdateIf(r.Context(), ref, []string{"pending_approval"}, ups); writeTxError(w, err, closingNotFound) {
				return
			}
			h.writeDoc(w, r, ref, http.StatusOK)
			return
		}
		period := strField(d, "period")
		checks, err := h.closingChecks(r.Context(), period)
		if err != nil {
			serverError(w, err)
			return
		}
		if e, _ := summarizeChecks(checks); e > 0 {
			writeError(w, http.StatusConflict, "validasi ulang menemukan kesalahan; kembalikan penutupan untuk diperbaiki")
			return
		}
		from, to := monthRange(period)
		yeNum, yeID := "", ""
		if period[5:] == "12" {
			if yeNum, yeID, err = h.yearEndJournal(r.Context(), period, u, name); err != nil {
				writeTxError(w, err, closingNotFound)
				return
			}
		}
		tb, err := h.trialBalance(r.Context(), from, to, false)
		if err != nil {
			serverError(w, err)
			return
		}
		isM, err := h.incomeStatement(r.Context(), from, to, "")
		if err != nil {
			serverError(w, err)
			return
		}
		isY, err := h.incomeStatement(r.Context(), period[:4]+"-01-01", to, "")
		if err != nil {
			serverError(w, err)
			return
		}
		bs, err := h.balanceSheet(r.Context(), to)
		if err != nil {
			serverError(w, err)
			return
		}
		// tutup periode, lalu buka periode berikutnya
		if _, err := h.FS.Collection(colGLPeriods).Doc(period).Set(r.Context(), map[string]any{
			"period": period, "status": "closed", "closingId": ref.ID, "closedAt": now, "closedBy": u.UID, "closedByName": name,
		}); err != nil {
			serverError(w, err)
			return
		}
		if next := nextPeriod(period); next != "" {
			if _, err := h.FS.Collection(colGLPeriods).Doc(next).Create(r.Context(), map[string]any{"period": next, "status": "open", "openedAt": now}); err != nil && !isAlreadyExists(err) {
				serverError(w, err)
				return
			}
		}
		ups := []firestore.Update{
			{Path: "status", Value: "closed"}, {Path: "checks", Value: toAnyList(checks)}, {Path: "closedAt", Value: now}, {Path: "approvedByName", Value: name}, {Path: "decisionNote", Value: note},
			{Path: "yearEndJournal", Value: yeNum}, {Path: "yearEndJournalId", Value: yeID},
			{Path: "reports", Value: map[string]any{"trialBalance": tb, "incomeStatementMonth": isM, "incomeStatementYTD": isY, "balanceSheet": bs}},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "approve", "pending_approval", "closed", note))}, {Path: "updatedAt", Value: now},
		}
		if err := h.txUpdateIf(r.Context(), ref, []string{"pending_approval"}, ups); writeTxError(w, err, closingNotFound) {
			return
		}
		h.writeDoc(w, r, ref, http.StatusOK)
	}
}

// CancelClosing: POST /api/finance/closing/{id}/cancel {note}
func (h *Handler) CancelClosing(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colClosings, closingNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"in_progress", "revision", "pending_approval"}, st) {
		writeError(w, http.StatusConflict, "penutupan berstatus \""+st+"\" tidak dapat dibatalkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{{Path: "status", Value: "cancelled"}, {Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))}, {Path: "updatedAt", Value: time.Now()}}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, closingNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ReopenClosing: POST /api/finance/closing/{id}/reopen {note} (Admin) — hanya periode tertutup terakhir.
func (h *Handler) ReopenClosing(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colClosings, closingNotFound)
	if !ok {
		return
	}
	period := strField(d, "period")
	if strField(d, "status") != "closed" {
		writeError(w, http.StatusConflict, "hanya penutupan berstatus closed yang dapat dibuka kembali")
		return
	}
	last, err := h.latestClosedPeriod(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if last != period {
		writeError(w, http.StatusConflict, "hanya periode tertutup terakhir ("+last+") yang dapat dibuka kembali")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	// buka dulu agar jurnal pembalik penutup tahun dapat diposting
	if _, err := h.FS.Collection(colGLPeriods).Doc(period).Set(r.Context(), map[string]any{"period": period, "status": "open", "reopenedAt": now, "reopenedByName": name, "reopenNote": note, "closingId": ""}); err != nil {
		serverError(w, err)
		return
	}
	if jid := strField(d, "yearEndJournalId"); jid != "" {
		if js, err := h.FS.Collection(colJournals).Doc(jid).Get(r.Context()); err == nil {
			orig := js.Data()
			orig["id"] = jid
			_, _ = h.reverseJournal(r.Context(), orig, strField(orig, "date"), "pembukaan kembali periode "+period+": "+note, "reversal:"+jid, u, name)
		}
	}
	ups := []firestore.Update{
		{Path: "status", Value: "reopened"}, {Path: "reopenNote", Value: note}, {Path: "reopenedAt", Value: now},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "reopen", "closed", "reopened", note))}, {Path: "updatedAt", Value: now},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
