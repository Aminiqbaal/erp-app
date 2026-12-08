package handlers

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 1.3 Cash & Bank Management.
//
// Rekening bank / kas (bank_accounts) terhubung ke akun GL (glAccount, unik per rekening). Saldo = saldo awal + transaksi terposting.
// Transaksi (cash_txns): receipt | payment | transfer. Manual: draft -> (pending_approval) -> posted ; rejected | revision ; posted -> voided.
//   Approval diwajibkan bila nominal >= cashApprovalThreshold, transfer antar-rekening, atau kebijakan anggaran meminta. Posting membuat jurnal GL.
//   Transaksi sistem (pembayaran AP / penerimaan AR / dari mutasi bank) langsung posted; jurnal GL-nya dibuat oleh modul asal (noGL).
// Rekonsiliasi: mutasi bank diimpor (bank_statement_lines), dicocokkan dengan transaksi ERP (otomatis berdasarkan nominal, tanggal +-3 hari,
//   referensi, atau manual). Mutasi yang tidak ada di ERP (biaya bank, bunga) dibuatkan transaksi. Rekonsiliasi diselesaikan bila selisih = 0.
//   Rumus: selisih = saldo bank - saldo buku - (mutasi bank belum tercatat ERP - transaksi ERP belum muncul di bank).

type bankAccountIn struct {
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	Type           string  `json:"type"` // bank | cash
	BankName       string  `json:"bankName"`
	AccountNumber  string  `json:"accountNumber"`
	GLAccount      string  `json:"glAccount"`
	OpeningBalance float64 `json:"openingBalance"`
	OpeningDate    string  `json:"openingDate"`
	Active         *bool   `json:"active"`
	Notes          string  `json:"notes"`
}

const bankNotFound = "rekening tidak ditemukan"

func (in *bankAccountIn) validate() string {
	t := strings.TrimSpace
	in.Code, in.Name, in.Type, in.BankName, in.AccountNumber, in.GLAccount, in.OpeningDate, in.Notes = strings.ToUpper(t(in.Code)), t(in.Name), t(in.Type), t(in.BankName), t(in.AccountNumber), t(in.GLAccount), t(in.OpeningDate), t(in.Notes)
	in.OpeningBalance = fmtMoney2(in.OpeningBalance)
	switch {
	case !wcCodeRe.MatchString(in.Code):
		return "kode rekening 2-20 karakter (huruf besar, angka, strip)"
	case len(in.Name) < 2 || len(in.Name) > 80:
		return "nama rekening 2-80 karakter"
	case in.Type != "bank" && in.Type != "cash":
		return "jenis harus bank atau cash"
	case len(in.BankName) > 80 || len(in.AccountNumber) > 40 || len(in.Notes) > 300:
		return "nama bank maks 80, nomor rekening maks 40, catatan maks 300 karakter"
	case in.Type == "bank" && in.AccountNumber == "":
		return "nomor rekening bank wajib diisi"
	case !coaCodeRe.MatchString(in.GLAccount):
		return "pilih akun GL (kas/bank)"
	case badNumber(in.OpeningBalance) || math.Abs(in.OpeningBalance) > 1e13:
		return "saldo awal tidak valid"
	case in.OpeningDate == "" || !okDate(in.OpeningDate):
		return "tanggal saldo awal wajib (YYYY-MM-DD)"
	}
	return ""
}

// loadBankAccount: rekening aktif untuk transaksi. msg != "" bila tidak ditemukan/nonaktif.
func (h *Handler) loadBankAccount(ctx context.Context, id string) (map[string]any, string, error) {
	id = strings.TrimSpace(id)
	if badID(id) {
		return nil, "pilih rekening bank/kas", nil
	}
	snap, err := h.FS.Collection(colBankAccounts).Doc(id).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, bankNotFound, nil
		}
		return nil, "", err
	}
	d := snap.Data()
	d["id"] = snap.Ref.ID
	if d["active"] == false {
		return nil, "rekening " + strField(d, "name") + " tidak aktif", nil
	}
	return d, "", nil
}

// bankBalances: saldo tiap rekening sampai tanggal asOf (kosong = semua).
func (h *Handler) bankBalances(ctx context.Context, asOf string) (map[string]float64, map[string]map[string]any, error) {
	accts, err := h.listDocs(ctx, colBankAccounts)
	if err != nil {
		return nil, nil, err
	}
	txns, err := h.listDocs(ctx, colCashTxns)
	if err != nil {
		return nil, nil, err
	}
	bal := map[string]float64{}
	idx := map[string]map[string]any{}
	for _, a := range accts {
		id := strField(a, "id")
		idx[id] = a
		bal[id] = toFloat(a["openingBalance"])
	}
	for _, t := range txns {
		if strField(t, "status") != "posted" || (asOf != "" && strField(t, "date") > asOf) {
			continue
		}
		amt := toFloat(t["amount"])
		switch strField(t, "type") {
		case "receipt":
			bal[strField(t, "accountId")] += amt
		case "payment":
			bal[strField(t, "accountId")] -= amt
		case "transfer":
			bal[strField(t, "accountId")] -= amt
			bal[strField(t, "toAccountId")] += amt
		}
	}
	return bal, idx, nil
}

// ListBankAccounts: GET /api/finance/bank-accounts
func (h *Handler) ListBankAccounts(w http.ResponseWriter, r *http.Request) {
	bal, idx, err := h.bankBalances(r.Context(), "")
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(idx))
	for id, a := range idx {
		a["balance"] = fmtMoney2(bal[id])
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "code") < strField(out[j], "code") })
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) saveBankAccount(w http.ResponseWriter, r *http.Request, create bool) {
	var in bankAccountIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	coa, err := h.loadCOA(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	a := coa.byCode[in.GLAccount]
	if a == nil || a["active"] == false || strField(a, "type") != "asset" {
		writeError(w, http.StatusBadRequest, "akun GL harus akun aset yang aktif (mis. 1-1200 Bank)")
		return
	}
	selfID := ""
	var ref *firestore.DocumentRef
	var old map[string]any
	if !create {
		var ok bool
		ref, old, ok = h.loadDoc(w, r, colBankAccounts, bankNotFound)
		if !ok {
			return
		}
		selfID = ref.ID
	}
	others, err := h.listDocs(r.Context(), colBankAccounts)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, o := range others {
		if strField(o, "id") == selfID {
			continue
		}
		if strField(o, "code") == in.Code {
			writeError(w, http.StatusConflict, "kode rekening sudah dipakai")
			return
		}
		if strField(o, "glAccount") == in.GLAccount && o["active"] != false {
			writeError(w, http.StatusConflict, "akun GL "+in.GLAccount+" sudah dipakai rekening "+strField(o, "name")+" (satu akun GL per rekening)")
			return
		}
	}
	now := time.Now()
	d := map[string]any{
		"code": in.Code, "name": in.Name, "type": in.Type, "bankName": in.BankName, "accountNumber": in.AccountNumber, "glAccount": in.GLAccount, "glAccountName": strField(a, "name"),
		"openingBalance": in.OpeningBalance, "openingDate": in.OpeningDate, "notes": in.Notes, "currency": "IDR", "updatedAt": now,
	}
	if in.Active != nil {
		d["active"] = *in.Active
	} else if create {
		d["active"] = true
	}
	if create {
		d["createdAt"] = now
		nref := h.FS.Collection(colBankAccounts).NewDoc()
		if _, err := nref.Create(r.Context(), d); err != nil {
			serverError(w, err)
			return
		}
		h.writeDoc(w, r, nref, http.StatusCreated)
		return
	}
	if toFloat(old["openingBalance"]) != in.OpeningBalance || strField(old, "openingDate") != in.OpeningDate {
		txns, err := h.docsWhere(r.Context(), colCashTxns, "accountId", ref.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		if len(txns) > 0 {
			writeError(w, http.StatusConflict, "saldo awal tidak dapat diubah karena rekening sudah memiliki transaksi")
			return
		}
	}
	ups := make([]firestore.Update, 0, len(d))
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CreateBankAccount: POST /api/finance/bank-accounts
func (h *Handler) CreateBankAccount(w http.ResponseWriter, r *http.Request) {
	h.saveBankAccount(w, r, true)
}

// UpdateBankAccount: PUT /api/finance/bank-accounts/{id}
func (h *Handler) UpdateBankAccount(w http.ResponseWriter, r *http.Request) {
	h.saveBankAccount(w, r, false)
}

/* ---------------------------------- transaksi ---------------------------------- */

type cashTxnIn struct {
	Type           string  `json:"type"`
	AccountID      string  `json:"accountId"`
	ToAccountID    string  `json:"toAccountId"`
	Date           string  `json:"date"`
	Amount         float64 `json:"amount"`
	Counterparty   string  `json:"counterparty"`
	Reference      string  `json:"reference"`
	Description    string  `json:"description"`
	CounterAccount string  `json:"counterAccount"`
	CostCenterID   string  `json:"costCenterId"`
	CFCategory     string  `json:"cfCategory"`
}

const txnNotFound = "transaksi kas/bank tidak ditemukan"

type cashSpec struct {
	AccountID, Type, Date, Counterparty, Reference, Description, Source, SourceID, SourceKey string
	Amount                                                                                  float64
}

// recordSystemCashTxn mencatat mutasi bank dari modul lain (idempoten menurut SourceKey). Jurnal GL dibuat oleh modul asal.
func (h *Handler) recordSystemCashTxn(ctx context.Context, u *middleware.User, name string, sp cashSpec) (string, error) {
	acct, msg, err := h.loadBankAccount(ctx, sp.AccountID)
	if err != nil {
		return "", err
	}
	if msg != "" {
		return "", fmt.Errorf("%s", msg)
	}
	now := time.Now()
	d := map[string]any{
		"type": sp.Type, "accountId": sp.AccountID, "accountName": strField(acct, "name"), "toAccountId": "", "date": sp.Date, "period": periodOf(sp.Date), "amount": fmtMoney2(sp.Amount),
		"counterparty": sp.Counterparty, "reference": sp.Reference, "description": sp.Description, "counterAccount": "", "cfCategory": "operating",
		"status": "posted", "source": sp.Source, "sourceId": sp.SourceID, "sourceKey": sp.SourceKey, "noGL": true, "reconciled": false,
		"history":   []any{histEntry(u, name, "post", "", "posted", sp.Source)},
		"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name, "postedAt": now,
	}
	period := strings.ReplaceAll(periodOf(sp.Date), "-", "")
	counter := h.FS.Collection("counters").Doc("cb_" + period)
	ref := h.FS.Collection(colCashTxns).Doc("sys_" + sanitizeKey(sp.SourceKey))
	number := ""
	err = h.FS.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		next, err := nextCounter(tx, counter)
		if err != nil {
			return err
		}
		number = fmt.Sprintf("CB-%s-%04d", period, next)
		nd := make(map[string]any, len(d)+1)
		for k, v := range d {
			nd[k] = v
		}
		nd["txnNumber"] = number
		return tx.Create(ref, nd)
	})
	if isAlreadyExists(err) {
		return "", nil
	}
	return number, err
}

func (h *Handler) buildCashTxn(ctx context.Context, in *cashTxnIn) (map[string]any, []string, string, error) {
	t := strings.TrimSpace
	in.Type, in.AccountID, in.ToAccountID, in.Date, in.Counterparty, in.Reference, in.Description, in.CounterAccount, in.CostCenterID, in.CFCategory =
		t(in.Type), t(in.AccountID), t(in.ToAccountID), t(in.Date), t(in.Counterparty), t(in.Reference), t(in.Description), t(in.CounterAccount), t(in.CostCenterID), t(in.CFCategory)
	in.Amount = fmtMoney2(in.Amount)
	if in.CFCategory == "" {
		in.CFCategory = "operating"
	}
	today := ymd(todayWIB())
	switch {
	case !inStrs([]string{"receipt", "payment", "transfer"}, in.Type):
		return nil, nil, "jenis harus receipt, payment, atau transfer", nil
	case in.Date == "" || !okDate(in.Date) || in.Date > today:
		return nil, nil, "tanggal wajib dan tidak boleh di masa depan", nil
	case !validMoney(in.Amount) || in.Amount <= 0:
		return nil, nil, "nominal harus lebih dari 0", nil
	case in.Description == "" || len(in.Description) > 300 || len(in.Counterparty) > 100 || len(in.Reference) > 100:
		return nil, nil, "keterangan wajib (maks 300); pihak/referensi maks 100 karakter", nil
	case !inStrs([]string{"operating", "investing", "financing"}, in.CFCategory):
		return nil, nil, "kategori arus kas harus operating, investing, atau financing", nil
	}
	acct, msg, err := h.loadBankAccount(ctx, in.AccountID)
	if err != nil || msg != "" {
		return nil, nil, msg, err
	}
	if in.Date < strField(acct, "openingDate") {
		return nil, nil, "tanggal transaksi sebelum tanggal saldo awal rekening (" + strField(acct, "openingDate") + ")", nil
	}
	d := map[string]any{
		"type": in.Type, "accountId": in.AccountID, "accountName": strField(acct, "name"), "accountGl": strField(acct, "glAccount"), "date": in.Date, "period": periodOf(in.Date),
		"amount": in.Amount, "counterparty": in.Counterparty, "reference": in.Reference, "description": in.Description, "cfCategory": in.CFCategory,
		"toAccountId": "", "toAccountName": "", "toAccountGl": "", "counterAccount": "", "counterAccountName": "", "costCenterId": in.CostCenterID,
	}
	if in.Type == "transfer" {
		to, m2, err := h.loadBankAccount(ctx, in.ToAccountID)
		if err != nil || m2 != "" {
			return nil, nil, "rekening tujuan: " + m2, err
		}
		if in.ToAccountID == in.AccountID {
			return nil, nil, "rekening tujuan harus berbeda dari rekening asal", nil
		}
		if in.Date < strField(to, "openingDate") {
			return nil, nil, "tanggal transaksi sebelum saldo awal rekening tujuan", nil
		}
		d["toAccountId"], d["toAccountName"], d["toAccountGl"] = in.ToAccountID, strField(to, "name"), strField(to, "glAccount")
		return d, nil, "", nil
	}
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	ca := coa.byCode[in.CounterAccount]
	switch {
	case ca == nil || ca["active"] == false:
		return nil, nil, "pilih akun lawan (akun GL) yang aktif", nil
	case in.CounterAccount == strField(acct, "glAccount"):
		return nil, nil, "akun lawan tidak boleh sama dengan akun rekening", nil
	}
	d["counterAccount"], d["counterAccountName"] = in.CounterAccount, strField(ca, "name")
	// kebijakan anggaran dievaluasi saat transaksi diajukan (finBudgetGate)
	return d, nil, "", nil
}

func (h *Handler) txnJournalSpec(d map[string]any) *journalSpec {
	amt := toFloat(d["amount"])
	no := strField(d, "txnNumber")
	sp := &journalSpec{Date: strField(d, "date"), Type: "auto", SourceType: "cash_txn", SourceID: strField(d, "id"), SourceKey: "cash_txn:" + strField(d, "id"), SourceNumber: no}
	desc := strField(d, "description")
	switch strField(d, "type") {
	case "receipt":
		sp.Description = "Penerimaan kas/bank " + no + ": " + desc
		sp.Lines = []jLine{{Account: strField(d, "accountGl"), Debit: amt}, {Account: strField(d, "counterAccount"), Credit: amt, CostCenterID: strField(d, "costCenterId")}}
	case "payment":
		sp.Description = "Pengeluaran kas/bank " + no + ": " + desc
		sp.Lines = []jLine{{Account: strField(d, "counterAccount"), Debit: amt, CostCenterID: strField(d, "costCenterId")}, {Account: strField(d, "accountGl"), Credit: amt}}
	default:
		sp.Description = "Transfer antar-rekening " + no + ": " + desc
		sp.Lines = []jLine{{Account: strField(d, "toAccountGl"), Debit: amt}, {Account: strField(d, "accountGl"), Credit: amt}}
	}
	return sp
}

// ListCashTxns: GET /api/finance/cash/txns?accountId=&status=&from=&to=
func (h *Handler) ListCashTxns(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colCashTxns)
	if err != nil {
		serverError(w, err)
		return
	}
	q := r.URL.Query()
	out := make([]map[string]any, 0, len(list))
	for _, t := range list {
		d := strField(t, "date")
		switch {
		case q.Get("accountId") != "" && strField(t, "accountId") != q.Get("accountId") && strField(t, "toAccountId") != q.Get("accountId"):
			continue
		case q.Get("status") != "" && strField(t, "status") != q.Get("status"):
			continue
		case q.Get("from") != "" && d < q.Get("from"), q.Get("to") != "" && d > q.Get("to"):
			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := strField(out[i], "date"), strField(out[j], "date"); a != b {
			return a > b
		}
		return strField(out[i], "txnNumber") > strField(out[j], "txnNumber")
	})
	if len(out) > 500 {
		out = out[:500]
	}
	writeJSON(w, http.StatusOK, out)
}

// GetCashTxn: GET /api/finance/cash/txns/{id}
func (h *Handler) GetCashTxn(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCashTxns, txnNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

func (h *Handler) saveCashTxn(w http.ResponseWriter, r *http.Request, create bool) {
	var in cashTxnIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, _, msg, err := h.buildCashTxn(r.Context(), &in)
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
	d["source"], d["noGL"], d["reconciled"] = "manual", false, false
	if create {
		d["status"], d["history"] = "draft", []any{histEntry(u, name, "create", "", "draft", "")}
		d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
		period := strings.ReplaceAll(periodOf(in.Date), "-", "")
		ref, _, err := h.createNumbered(r.Context(), colCashTxns, "cb_"+period, "CB", period, "txnNumber", d)
		if err != nil {
			serverError(w, err)
			return
		}
		h.writeDoc(w, r, ref, http.StatusCreated)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colCashTxns, txnNotFound)
	if !ok {
		return
	}
	st := strField(old, "status")
	if (st != "draft" && st != "revision") || strField(old, "source") != "manual" {
		writeError(w, http.StatusConflict, "transaksi berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))}, firestore.Update{Path: "updatedAt", Value: now})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, txnNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CreateCashTxn: POST /api/finance/cash/txns
func (h *Handler) CreateCashTxn(w http.ResponseWriter, r *http.Request) { h.saveCashTxn(w, r, true) }

// UpdateCashTxn: PUT /api/finance/cash/txns/{id}
func (h *Handler) UpdateCashTxn(w http.ResponseWriter, r *http.Request) { h.saveCashTxn(w, r, false) }

// DeleteCashTxn: DELETE /api/finance/cash/txns/{id}
func (h *Handler) DeleteCashTxn(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCashTxns, txnNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected"}, st) || strField(d, "source") != "manual" {
		writeError(w, http.StatusConflict, "transaksi berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// postCashTxn memposting jurnal GL lalu menandai transaksi posted.
func (h *Handler) postCashTxn(ctx context.Context, ref *firestore.DocumentRef, d map[string]any, from string, u *middleware.User, name, note string) (map[string]any, error) {
	d["id"] = ref.ID
	jn, jid, err := h.postJournal(ctx, u, name, h.txnJournalSpec(d))
	if err != nil && !isAlreadyExists(err) {
		return nil, err
	}
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "posted"}, {Path: "postedAt", Value: now}, {Path: "journalId", Value: jid}, {Path: "journalNumber", Value: jn},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "post", from, "posted", note))}, {Path: "updatedAt", Value: now},
	}
	return d, h.txUpdateIf(ctx, ref, []string{from}, ups)
}

// SubmitCashTxn: POST /api/finance/cash/txns/{id}/submit
func (h *Handler) SubmitCashTxn(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCashTxns, txnNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	st := strField(d, "status")
	if (st != "draft" && st != "revision") || strField(d, "source") != "manual" {
		writeError(w, http.StatusConflict, "transaksi berstatus \""+st+"\" tidak dapat diajukan")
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
	if closed[strField(d, "period")] {
		writeError(w, http.StatusConflict, "periode "+strField(d, "period")+" sudah ditutup")
		return
	}
	amt := toFloat(d["amount"])
	reasons := []string{}
	if amt >= s.CashApprovalThreshold {
		reasons = append(reasons, "nominal >= ambang approval")
	}
	if strField(d, "type") == "transfer" {
		reasons = append(reasons, "transfer antar-rekening")
	}
	warn := ""
	if strField(d, "type") != "receipt" {
		bal, _, err := h.bankBalances(r.Context(), "")
		if err != nil {
			serverError(w, err)
			return
		}
		if bal[strField(d, "accountId")] < amt {
			warn = fmt.Sprintf("saldo %s (%s) lebih kecil dari nominal", strField(d, "accountName"), fmtRp(bal[strField(d, "accountId")]))
		}
	}
	if strField(d, "type") == "payment" && strField(d, "costCenterId") != "" {
		warns, needApproval, block, err := h.finBudgetGate(r.Context(), strField(d, "date"), []map[string]any{{"accountCode": strField(d, "counterAccount"), "debit": amt, "credit": 0.0, "costCenterId": strField(d, "costCenterId")}})
		if err != nil {
			serverError(w, err)
			return
		}
		if block != "" {
			writeError(w, http.StatusConflict, block)
			return
		}
		if needApproval {
			reasons = append(reasons, strings.Join(warns, "; "))
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if len(reasons) > 0 {
		ups := []firestore.Update{
			{Path: "status", Value: "pending_approval"}, {Path: "approvalReason", Value: strings.Join(reasons, "; ")}, {Path: "warning", Value: warn},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "submit", st, "pending_approval", strings.Join(reasons, "; ")))}, {Path: "updatedAt", Value: time.Now()},
		}
		if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, txnNotFound) {
			return
		}
	} else if _, err := h.postCashTxn(r.Context(), ref, d, st, u, name, "diposting langsung"); writeTxError(w, err, txnNotFound) {
		return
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

// DecideCashTxn: POST /api/finance/cash/txns/{id}/{approve|reject|revise} {note}
func (h *Handler) DecideCashTxn(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		note, ok := noteFromBody(w, r, action != "approve")
		if !ok {
			return
		}
		ref, d, ok := h.loadDoc(w, r, colCashTxns, txnNotFound)
		if !ok {
			return
		}
		u := middleware.FromContext(r.Context())
		if strField(d, "status") != "pending_approval" {
			writeError(w, http.StatusConflict, "transaksi tidak sedang menunggu persetujuan")
			return
		}
		if strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
			writeError(w, http.StatusForbidden, "pembuat transaksi tidak dapat menyetujui/menolak miliknya sendiri")
			return
		}
		name, _ := h.userIdentity(r.Context(), u)
		if action == "approve" {
			if _, err := h.postCashTxn(r.Context(), ref, d, "pending_approval", u, name, note); writeTxError(w, err, txnNotFound) {
				return
			}
		} else {
			to := map[string]string{"reject": "rejected", "revise": "revision"}[action]
			ups := []firestore.Update{
				{Path: "status", Value: to}, {Path: "decisionNote", Value: note},
				{Path: "history", Value: appendHist(d, histEntry(u, name, action, "pending_approval", to, note))}, {Path: "updatedAt", Value: time.Now()},
			}
			if err := h.txUpdateIf(r.Context(), ref, []string{"pending_approval"}, ups); writeTxError(w, err, txnNotFound) {
				return
			}
		}
		h.writeDoc(w, r, ref, http.StatusOK)
	}
}

// VoidCashTxn: POST /api/finance/cash/txns/{id}/void {note} — membatalkan transaksi posted manual yang belum direkonsiliasi.
func (h *Handler) VoidCashTxn(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colCashTxns, txnNotFound)
	if !ok {
		return
	}
	if strField(d, "status") != "posted" || !inStrs([]string{"manual", "bank_import"}, strField(d, "source")) {
		writeError(w, http.StatusConflict, "hanya transaksi manual/mutasi bank berstatus posted yang dapat dibatalkan")
		return
	}
	if d["reconciled"] == true || strField(d, "matchedLineId") != "" {
		writeError(w, http.StatusConflict, "transaksi sudah dicocokkan/direkonsiliasi dengan mutasi bank; batalkan pencocokan terlebih dahulu")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if jid := strField(d, "journalId"); jid != "" {
		js, err := h.FS.Collection(colJournals).Doc(jid).Get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		orig := js.Data()
		orig["id"] = jid
		if _, err := h.reverseJournal(r.Context(), orig, ymd(todayWIB()), "pembatalan "+strField(d, "txnNumber")+": "+note, "reversal:"+jid, u, name); err != nil {
			writeTxError(w, err, txnNotFound)
			return
		}
	}
	ups := []firestore.Update{
		{Path: "status", Value: "voided"}, {Path: "voidNote", Value: note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "void", "posted", "voided", note))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"posted"}, ups); writeTxError(w, err, txnNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ------------------------------ mutasi bank & rekonsiliasi ------------------------------ */

type stmtLineIn struct {
	Date        string  `json:"date"`
	Description string  `json:"description"`
	Reference   string  `json:"reference"`
	Amount      float64 `json:"amount"` // + uang masuk, - uang keluar
}

// ImportStatement: POST /api/finance/bank/statements/import {accountId, lines:[{date,description,reference,amount}]}
func (h *Handler) ImportStatement(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AccountID string       `json:"accountId"`
		Lines     []stmtLineIn `json:"lines"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	acct, msg, err := h.loadBankAccount(r.Context(), in.AccountID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		return400(w, msg)
		return
	}
	if len(in.Lines) == 0 || len(in.Lines) > 1000 {
		return400(w, "isi 1-1000 baris mutasi")
		return
	}
	today := ymd(todayWIB())
	seen := map[string]int{}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	created, existing := 0, 0
	for i, l := range in.Lines {
		l.Date, l.Description, l.Reference = strings.TrimSpace(l.Date), strings.TrimSpace(l.Description), strings.TrimSpace(l.Reference)
		l.Amount = fmtMoney2(l.Amount)
		n := i + 1
		switch {
		case !okDate(l.Date) || l.Date == "" || l.Date > today:
			return400(w, fmt.Sprintf("baris #%d: tanggal tidak valid atau di masa depan", n))
			return
		case badNumber(l.Amount) || l.Amount == 0 || math.Abs(l.Amount) > 1e13:
			return400(w, fmt.Sprintf("baris #%d: nominal tidak valid (positif = uang masuk, negatif = uang keluar)", n))
			return
		case len(l.Description) > 200 || len(l.Reference) > 100:
			return400(w, fmt.Sprintf("baris #%d: uraian maks 200 dan referensi maks 100 karakter", n))
			return
		}
		base := fmt.Sprintf("%s|%s|%.2f|%s|%s", in.AccountID, l.Date, l.Amount, l.Reference, l.Description)
		seen[base]++
		sum := sha1.Sum([]byte(fmt.Sprintf("%s|%d", base, seen[base])))
		ref := h.FS.Collection(colBankLines).Doc("ln_" + hex.EncodeToString(sum[:10]))
		_, err := ref.Create(r.Context(), map[string]any{
			"accountId": in.AccountID, "accountName": strField(acct, "name"), "date": l.Date, "description": l.Description, "reference": l.Reference, "amount": l.Amount,
			"status": "unmatched", "matchedTxnId": "", "importedAt": time.Now(), "importedByName": name,
		})
		if isAlreadyExists(err) {
			existing++
			continue
		}
		if err != nil {
			serverError(w, err)
			return
		}
		created++
	}
	writeJSON(w, http.StatusOK, map[string]any{"imported": created, "duplicates": existing})
}

// ListStatementLines: GET /api/finance/bank/statement-lines?accountId=&status=
func (h *Handler) ListStatementLines(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := strings.TrimSpace(q.Get("accountId"))
	if badID(id) {
		return400(w, "accountId wajib")
		return
	}
	list, err := h.docsWhere(r.Context(), colBankLines, "accountId", id)
	if err != nil {
		serverError(w, err)
		return
	}
	out := []map[string]any{}
	for _, l := range list {
		if s := q.Get("status"); s != "" && strField(l, "status") != s {
			continue
		}
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "date") > strField(out[j], "date") })
	writeJSON(w, http.StatusOK, out)
}

// signedTxnAmount: pengaruh transaksi terhadap saldo suatu rekening (+ masuk, - keluar).
func signedTxnAmount(t map[string]any, accountID string) float64 {
	amt := toFloat(t["amount"])
	switch strField(t, "type") {
	case "receipt":
		if strField(t, "accountId") == accountID {
			return amt
		}
	case "payment":
		if strField(t, "accountId") == accountID {
			return -amt
		}
	case "transfer":
		if strField(t, "accountId") == accountID {
			return -amt
		}
		if strField(t, "toAccountId") == accountID {
			return amt
		}
	}
	return 0
}

func (h *Handler) unmatchedTxns(ctx context.Context, accountID, upTo string) ([]map[string]any, error) {
	list, err := h.listDocs(ctx, colCashTxns)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, t := range list {
		if strField(t, "status") != "posted" || t["reconciled"] == true || strField(t, "matchedLineId") != "" || (upTo != "" && strField(t, "date") > upTo) {
			continue
		}
		if signedTxnAmount(t, accountID) == 0 {
			continue
		}
		t["signed"] = signedTxnAmount(t, accountID)
		out = append(out, t)
	}
	return out, nil
}

func refSimilar(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	return a != "" && b != "" && (strings.Contains(a, b) || strings.Contains(b, a))
}

type matchPair struct {
	Line map[string]any
	Txn  map[string]any
	Gap  int
}

func (h *Handler) suggestMatches(ctx context.Context, accountID string, maxGap int) ([]matchPair, error) {
	lines, err := h.docsWhere(ctx, colBankLines, "accountId", accountID)
	if err != nil {
		return nil, err
	}
	txns, err := h.unmatchedTxns(ctx, accountID, "")
	if err != nil {
		return nil, err
	}
	sort.Slice(lines, func(i, j int) bool { return strField(lines[i], "date") < strField(lines[j], "date") })
	used := map[string]bool{}
	out := []matchPair{}
	for _, l := range lines {
		if strField(l, "status") != "unmatched" {
			continue
		}
		best, bestGap, bestRef := (map[string]any)(nil), 1000, false
		for _, t := range txns {
			if used[strField(t, "id")] || math.Abs(toFloat(t["signed"])-toFloat(l["amount"])) > 0.005 {
				continue
			}
			gap, _ := dayDiff(strField(l, "date"), strField(t, "date"))
			if gap < 0 {
				gap = -gap
			}
			sim := refSimilar(strField(l, "reference"), strField(t, "reference")) || refSimilar(strField(l, "description"), strField(t, "reference"))
			if gap > maxGap && !sim {
				continue
			}
			if best == nil || (sim && !bestRef) || (sim == bestRef && gap < bestGap) {
				best, bestGap, bestRef = t, gap, sim
			}
		}
		if best != nil {
			used[strField(best, "id")] = true
			out = append(out, matchPair{Line: l, Txn: best, Gap: bestGap})
		}
	}
	return out, nil
}

// SuggestMatches: GET /api/finance/bank/reconcile/suggest?accountId=
func (h *Handler) SuggestMatches(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("accountId"))
	if badID(id) {
		return400(w, "accountId wajib")
		return
	}
	pairs, err := h.suggestMatches(r.Context(), id, 3)
	if err != nil {
		serverError(w, err)
		return
	}
	out := []map[string]any{}
	for _, p := range pairs {
		out = append(out, map[string]any{"line": p.Line, "txn": p.Txn, "dayGap": int64(p.Gap)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) linkLineTxn(ctx context.Context, lineID, txnID string, u *middleware.User, name string) error {
	lref, tref := h.FS.Collection(colBankLines).Doc(lineID), h.FS.Collection(colCashTxns).Doc(txnID)
	return h.FS.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		ls, err := tx.Get(lref)
		if err != nil {
			return err
		}
		ts, err := tx.Get(tref)
		if err != nil {
			return err
		}
		l, t := ls.Data(), ts.Data()
		switch {
		case strField(l, "status") != "unmatched":
			return uerr(http.StatusConflict, "mutasi bank sudah dicocokkan/diabaikan")
		case strField(t, "status") != "posted" || t["reconciled"] == true || strField(t, "matchedLineId") != "":
			return uerr(http.StatusConflict, "transaksi ERP tidak tersedia untuk dicocokkan")
		case strField(l, "accountId") != strField(t, "accountId") && strField(l, "accountId") != strField(t, "toAccountId"):
			return uerr(http.StatusConflict, "mutasi dan transaksi berbeda rekening")
		case math.Abs(signedTxnAmount(t, strField(l, "accountId"))-toFloat(l["amount"])) > 0.005:
			return uerr(http.StatusConflict, "nominal mutasi bank tidak sama dengan transaksi ERP")
		}
		if err := tx.Update(lref, []firestore.Update{{Path: "status", Value: "matched"}, {Path: "matchedTxnId", Value: txnID}, {Path: "matchedBy", Value: name}, {Path: "matchedAt", Value: time.Now()}}); err != nil {
			return err
		}
		return tx.Update(tref, []firestore.Update{{Path: "matchedLineId", Value: lineID}})
	})
}

// MatchLine: POST /api/finance/bank/statement-lines/{id}/match {txnId}
func (h *Handler) MatchLine(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TxnID string `json:"txnId"`
	}
	if err := decode(w, r, &in); err != nil || badID(strings.TrimSpace(in.TxnID)) {
		return400(w, "txnId wajib")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if err := h.linkLineTxn(r.Context(), r.PathValue("id"), strings.TrimSpace(in.TxnID), u, name); writeTxError(w, err, "data tidak ditemukan") {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// AutoMatch: POST /api/finance/bank/reconcile/auto-match {accountId}
func (h *Handler) AutoMatch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AccountID string `json:"accountId"`
	}
	if err := decode(w, r, &in); err != nil || badID(strings.TrimSpace(in.AccountID)) {
		return400(w, "accountId wajib")
		return
	}
	pairs, err := h.suggestMatches(r.Context(), strings.TrimSpace(in.AccountID), 3)
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	n := 0
	for _, p := range pairs {
		if err := h.linkLineTxn(r.Context(), strField(p.Line, "id"), strField(p.Txn, "id"), u, name); err == nil {
			n++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"matched": n, "candidates": len(pairs)})
}

// UnmatchLine: POST /api/finance/bank/statement-lines/{id}/unmatch
func (h *Handler) UnmatchLine(w http.ResponseWriter, r *http.Request) {
	ref, l, ok := h.loadDoc(w, r, colBankLines, "mutasi bank tidak ditemukan")
	if !ok {
		return
	}
	if strField(l, "status") != "matched" {
		writeError(w, http.StatusConflict, "hanya mutasi berstatus matched yang dapat dibatalkan pencocokannya")
		return
	}
	txnID := strField(l, "matchedTxnId")
	err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		if err := tx.Update(ref, []firestore.Update{{Path: "status", Value: "unmatched"}, {Path: "matchedTxnId", Value: ""}}); err != nil {
			return err
		}
		return tx.Update(h.FS.Collection(colCashTxns).Doc(txnID), []firestore.Update{{Path: "matchedLineId", Value: ""}})
	})
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// IgnoreLine: POST /api/finance/bank/statement-lines/{id}/ignore {note}
func (h *Handler) IgnoreLine(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, l, ok := h.loadDoc(w, r, colBankLines, "mutasi bank tidak ditemukan")
	if !ok {
		return
	}
	if strField(l, "status") != "unmatched" {
		writeError(w, http.StatusConflict, "hanya mutasi unmatched yang dapat diabaikan")
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{{Path: "status", Value: "ignored"}, {Path: "ignoreNote", Value: note}}); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// CreateTxnFromLine: POST /api/finance/bank/statement-lines/{id}/create-txn {counterAccount, description, cfCategory}
// — mutasi yang belum ada di ERP (biaya bank, bunga, dll.) langsung dibuatkan transaksi posted dan dicocokkan.
func (h *Handler) CreateTxnFromLine(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CounterAccount string `json:"counterAccount"`
		Description    string `json:"description"`
		CFCategory     string `json:"cfCategory"`
		CostCenterID   string `json:"costCenterId"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	lref, l, ok := h.loadDoc(w, r, colBankLines, "mutasi bank tidak ditemukan")
	if !ok {
		return
	}
	if strField(l, "status") != "unmatched" {
		writeError(w, http.StatusConflict, "mutasi sudah dicocokkan/diabaikan")
		return
	}
	amt := toFloat(l["amount"])
	typ := "receipt"
	if amt < 0 {
		typ = "payment"
	}
	desc := strings.TrimSpace(in.Description)
	if desc == "" {
		desc = strField(l, "description")
	}
	txin := cashTxnIn{Type: typ, AccountID: strField(l, "accountId"), Date: strField(l, "date"), Amount: math.Abs(amt), Reference: strField(l, "reference"), Description: desc, CounterAccount: in.CounterAccount, CostCenterID: in.CostCenterID, CFCategory: in.CFCategory}
	d, _, msg, err := h.buildCashTxn(r.Context(), &txin)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		return400(w, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	d["source"], d["noGL"], d["reconciled"], d["status"] = "bank_import", false, false, "draft"
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "dari mutasi bank")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	period := strings.ReplaceAll(periodOf(txin.Date), "-", "")
	tref, _, err := h.createNumbered(r.Context(), colCashTxns, "cb_"+period, "CB", period, "txnNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	d["id"] = tref.ID
	snap, err := tref.Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	cur := snap.Data()
	if _, err := h.postCashTxn(r.Context(), tref, cur, "draft", u, name, "dari mutasi bank"); err != nil {
		_, _ = tref.Delete(r.Context())
		writeTxError(w, err, txnNotFound)
		return
	}
	if err := h.linkLineTxn(r.Context(), lref.ID, tref.ID, u, name); err != nil {
		writeTxError(w, err, "data tidak ditemukan")
		return
	}
	h.writeDoc(w, r, tref, http.StatusCreated)
}

// ReconcileSummary: GET /api/finance/bank/reconcile/summary?accountId=&statementDate=&statementBalance=
func (h *Handler) ReconcileSummary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, date := strings.TrimSpace(q.Get("accountId")), strings.TrimSpace(q.Get("statementDate"))
	var sb float64
	if _, err := fmt.Sscanf(q.Get("statementBalance"), "%g", &sb); err != nil || badNumber(sb) {
		return400(w, "statementBalance harus angka")
		return
	}
	out, msg, err := h.reconcileCompute(r.Context(), id, date, fmtMoney2(sb))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		return400(w, msg)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) reconcileCompute(ctx context.Context, id, date string, statement float64) (map[string]any, string, error) {
	if badID(id) || !okDate(date) {
		return nil, "rekening dan tanggal laporan bank (YYYY-MM-DD) wajib", nil
	}
	snap, err := h.FS.Collection(colBankAccounts).Doc(id).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, bankNotFound, nil
		}
		return nil, "", err
	}
	acct := snap.Data()
	bal, _, err := h.bankBalances(ctx, date)
	if err != nil {
		return nil, "", err
	}
	book := fmtMoney2(bal[id])
	unTx, err := h.unmatchedTxns(ctx, id, date)
	if err != nil {
		return nil, "", err
	}
	lines, err := h.docsWhere(ctx, colBankLines, "accountId", id)
	if err != nil {
		return nil, "", err
	}
	unLines := []map[string]any{}
	var sUnm, eUnm float64
	for _, l := range lines {
		if strField(l, "status") == "unmatched" && strField(l, "date") <= date {
			unLines = append(unLines, l)
			sUnm += toFloat(l["amount"])
		}
	}
	for _, t := range unTx {
		eUnm += toFloat(t["signed"])
	}
	diff := fmtMoney2(statement - book - (sUnm - eUnm))
	return map[string]any{
		"accountId": id, "accountName": strField(acct, "name"), "statementDate": date, "statementBalance": statement, "bookBalance": book,
		"unmatchedStatement": fmtMoney2(sUnm), "unmatchedBook": fmtMoney2(eUnm), "adjustedBank": fmtMoney2(statement - sUnm), "adjustedBook": fmtMoney2(book - eUnm),
		"difference": diff, "balanced": math.Abs(diff) < 0.01, "unmatchedLines": unLines, "unmatchedTxns": unTx,
	}, "", nil
}

// FinalizeReconciliation: POST /api/finance/bank/reconciliations {accountId, statementDate, statementBalance, note}
func (h *Handler) FinalizeReconciliation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AccountID        string  `json:"accountId"`
		StatementDate    string  `json:"statementDate"`
		StatementBalance float64 `json:"statementBalance"`
		Note             string  `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.AccountID, in.StatementDate, in.Note = strings.TrimSpace(in.AccountID), strings.TrimSpace(in.StatementDate), strings.TrimSpace(in.Note)
	if len(in.Note) > 300 {
		return400(w, "catatan maksimal 300 karakter")
		return
	}
	sum, msg, err := h.reconcileCompute(r.Context(), in.AccountID, in.StatementDate, fmtMoney2(in.StatementBalance))
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		return400(w, msg)
		return
	}
	if sum["balanced"] != true {
		writeError(w, http.StatusConflict, fmt.Sprintf("rekonsiliasi belum seimbang: selisih %s. Cocokkan, buat transaksi, atau abaikan mutasi yang belum tercatat", fmtRp(toFloat(sum["difference"]))))
		return
	}
	if len(sum["unmatchedLines"].([]map[string]any)) > 0 {
		writeError(w, http.StatusConflict, "masih ada mutasi bank yang belum dicocokkan/dibuatkan transaksi/diabaikan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	lines, err := h.docsWhere(r.Context(), colBankLines, "accountId", in.AccountID)
	if err != nil {
		serverError(w, err)
		return
	}
	now := time.Now()
	rdoc := map[string]any{
		"accountId": in.AccountID, "accountName": sum["accountName"], "statementDate": in.StatementDate, "period": periodOf(in.StatementDate), "statementBalance": sum["statementBalance"],
		"bookBalance": sum["bookBalance"], "outstandingBook": sum["unmatchedBook"], "difference": sum["difference"], "note": in.Note, "status": "reconciled",
		"createdAt": now, "createdBy": u.UID, "createdByName": name,
	}
	period := strings.ReplaceAll(periodOf(in.StatementDate), "-", "")
	rref, num, err := h.createNumbered(r.Context(), colBankRecons, "rec_"+period, "REC", period, "reconNumber", rdoc)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, l := range lines {
		st := strField(l, "status")
		if (st != "matched" && st != "ignored") || strField(l, "date") > in.StatementDate {
			continue
		}
		if st == "matched" {
			if tid := strField(l, "matchedTxnId"); tid != "" {
				_, _ = h.FS.Collection(colCashTxns).Doc(tid).Update(r.Context(), []firestore.Update{{Path: "reconciled", Value: true}, {Path: "reconId", Value: rref.ID}, {Path: "reconNumber", Value: num}})
			}
			_, _ = h.FS.Collection(colBankLines).Doc(strField(l, "id")).Update(r.Context(), []firestore.Update{{Path: "status", Value: "reconciled"}, {Path: "reconId", Value: rref.ID}})
		}
	}
	h.writeDoc(w, r, rref, http.StatusCreated)
}

// ListReconciliations: GET /api/finance/bank/reconciliations
func (h *Handler) ListReconciliations(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colBankRecons)
	if err != nil {
		serverError(w, err)
		return
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

/* ------------------------------ arus kas & likuiditas ------------------------------ */

// CashFlowReport: GET /api/finance/cash/flow?from=&to=
func (h *Handler) CashFlowReport(w http.ResponseWriter, r *http.Request) {
	today := ymd(todayWIB())
	from, to, msg := dateRange(r.URL.Query(), today[:7]+"-01", today)
	if msg != "" {
		return400(w, msg)
		return
	}
	openBal, idx, err := h.bankBalances(r.Context(), addDays(from, -1))
	if err != nil {
		serverError(w, err)
		return
	}
	closeBal, _, err := h.bankBalances(r.Context(), to)
	if err != nil {
		serverError(w, err)
		return
	}
	txns, err := h.listDocs(r.Context(), colCashTxns)
	if err != nil {
		serverError(w, err)
		return
	}
	type agg struct{ in, out float64 }
	cats := map[string]*agg{}
	label := func(t map[string]any) string {
		switch strField(t, "source") {
		case "ap_payment":
			return "Pembayaran kepada pemasok"
		case "ar_receipt":
			return "Penerimaan dari pelanggan"
		}
		if n := strField(t, "counterAccountName"); n != "" {
			return n
		}
		return "Lainnya"
	}
	var inflow, outflow, transfers float64
	for _, t := range txns {
		d := strField(t, "date")
		if strField(t, "status") != "posted" || d < from || d > to {
			continue
		}
		amt := toFloat(t["amount"])
		if strField(t, "type") == "transfer" {
			transfers += amt
			continue
		}
		key := strField(t, "cfCategory") + "|" + label(t)
		if cats[key] == nil {
			cats[key] = &agg{}
		}
		if strField(t, "type") == "receipt" {
			cats[key].in += amt
			inflow += amt
		} else {
			cats[key].out += amt
			outflow += amt
		}
	}
	rows := []map[string]any{}
	for k, a := range cats {
		parts := strings.SplitN(k, "|", 2)
		rows = append(rows, map[string]any{"category": parts[0], "label": parts[1], "inflow": fmtMoney2(a.in), "outflow": fmtMoney2(a.out), "net": fmtMoney2(a.in - a.out)})
	}
	sort.Slice(rows, func(i, j int) bool {
		if a, b := strField(rows[i], "category"), strField(rows[j], "category"); a != b {
			return a < b
		}
		return toFloat(rows[i]["net"]) > toFloat(rows[j]["net"])
	})
	accts := []map[string]any{}
	var to0, tc float64
	for id, a := range idx {
		accts = append(accts, map[string]any{"accountId": id, "name": strField(a, "name"), "type": strField(a, "type"), "opening": fmtMoney2(openBal[id]), "closing": fmtMoney2(closeBal[id])})
		to0 += openBal[id]
		tc += closeBal[id]
	}
	sort.Slice(accts, func(i, j int) bool { return strField(accts[i], "name") < strField(accts[j], "name") })
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "opening": fmtMoney2(to0), "closing": fmtMoney2(tc), "inflow": fmtMoney2(inflow), "outflow": fmtMoney2(outflow), "net": fmtMoney2(inflow - outflow),
		"transfers": fmtMoney2(transfers), "rows": rows, "accounts": accts,
	})
}

// LiquidityForecast: GET /api/finance/cash/forecast?days=60 — proyeksi saldo mingguan dari piutang & utang jatuh tempo.
func (h *Handler) LiquidityForecast(w http.ResponseWriter, r *http.Request) {
	days := 60
	if s := r.URL.Query().Get("days"); s != "" {
		if _, err := fmt.Sscanf(s, "%d", &days); err != nil || days < 7 || days > 180 {
			return400(w, "days 7-180")
			return
		}
	}
	today := ymd(todayWIB())
	bal, _, err := h.bankBalances(r.Context(), "")
	if err != nil {
		serverError(w, err)
		return
	}
	cash := 0.0
	for _, v := range bal {
		cash += v
	}
	ap, err := h.payablesOpen(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	ar, err := h.receivablesOpen(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	weeks := (days + 6) / 7
	type wk struct{ in, out float64 }
	ws := make([]wk, weeks)
	place := func(due string, amt float64, isIn bool) {
		gap, _ := dayDiff(today, due)
		if due == "" || gap < 0 {
			gap = 0
		}
		i := gap / 7
		if i >= weeks {
			return
		}
		if isIn {
			ws[i].in += amt
		} else {
			ws[i].out += amt
		}
	}
	for _, p := range ap {
		place(strField(p, "dueDate"), toFloat(p["outstanding"]), false)
	}
	for _, i := range ar {
		place(strField(i, "dueDate"), toFloat(i["outstanding"]), true)
	}
	rows := []map[string]any{}
	run, minBal := cash, cash
	for i, w0 := range ws {
		run += w0.in - w0.out
		if run < minBal {
			minBal = run
		}
		start := addDays(today, i*7)
		rows = append(rows, map[string]any{"weekStart": start, "weekEnd": addDays(start, 6), "inflow": fmtMoney2(w0.in), "outflow": fmtMoney2(w0.out), "projected": fmtMoney2(run), "overdueIncluded": i == 0})
	}
	writeJSON(w, http.StatusOK, map[string]any{"today": today, "currentBalance": fmtMoney2(cash), "rows": rows, "minimumBalance": fmtMoney2(minBal), "fundingNeed": fmtMoney2(math.Max(0, -minBal))})
}
