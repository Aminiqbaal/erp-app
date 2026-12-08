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

// 1.1 General Ledger.
//
// Jurnal manual: draft -> (pending_approval) -> posted ; rejected | revision. Kebijakan approval (fin_settings):
//   journalApprovalMode: always | threshold (>= journalApprovalThreshold) | never ; kebijakan anggaran (1.4) dapat memaksa approval/memblokir.
// Setelah posted, jurnal tidak diubah; koreksi dilakukan dengan pembalikan (reversal). Jurnal penyesuaian dapat diberi autoReverse
// (dibalik otomatis pada hari pertama periode berikutnya). Jurnal otomatis (type=auto) berasal dari Sinkronisasi modul dan langsung posted.

/* ------------------------------- bagan akun ------------------------------- */

type accountIn struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Group       string `json:"group"`
	Description string `json:"description"`
	Active      *bool  `json:"active"`
}

func (in *accountIn) validate() string {
	t := strings.TrimSpace
	in.Code, in.Name, in.Type, in.Group, in.Description = t(in.Code), t(in.Name), t(in.Type), t(in.Group), t(in.Description)
	switch {
	case !coaCodeRe.MatchString(in.Code):
		return "kode akun harus berformat X-NNNN (mis. 1-1100)"
	case !inStrs(coaTypes, in.Type):
		return "jenis akun harus asset, liability, equity, revenue, atau expense"
	case in.Code[:1] != coaPrefix[in.Type]:
		return "digit pertama kode akun harus sesuai jenis (1 aset, 2 kewajiban, 3 ekuitas, 4 pendapatan, 5 beban)"
	case len(in.Name) < 2 || len(in.Name) > 100:
		return "nama akun 2-100 karakter"
	case len(in.Description) > 200:
		return "deskripsi maksimal 200 karakter"
	}
	if in.Group == "" {
		in.Group = coaGroups[in.Type][0]
	}
	if !inStrs(coaGroups[in.Type], in.Group) {
		return "kelompok laporan tidak sesuai jenis akun"
	}
	return ""
}

const accNotFound = "akun tidak ditemukan"

// ListAccounts: GET /api/finance/accounts?withBalance=1
func (h *Handler) ListAccounts(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colGLAccounts)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(list, func(i, j int) bool { return strField(list[i], "code") < strField(list[j], "code") })
	if r.URL.Query().Get("withBalance") == "1" {
		rows, err := h.postedRows(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		bal := balancesBetween(rows, "0000-01-01", ymd(todayWIB()), "")
		for _, a := range list {
			if b := bal[strField(a, "code")]; b != nil {
				a["balance"] = fmtMoney2(natural(strField(a, "type"), b.Open+b.Debit-b.Credit))
			} else {
				a["balance"] = 0.0
			}
		}
	}
	writeJSON(w, http.StatusOK, list)
}

// CreateAccount: POST /api/finance/accounts (admin)
func (h *Handler) CreateAccount(w http.ResponseWriter, r *http.Request) {
	var in accountIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	now := time.Now()
	ref := h.FS.Collection(colGLAccounts).Doc(in.Code)
	_, err := ref.Create(r.Context(), map[string]any{
		"code": in.Code, "name": in.Name, "type": in.Type, "group": in.Group, "description": in.Description, "active": in.Active == nil || *in.Active,
		"createdAt": now, "updatedAt": now,
	})
	if isAlreadyExists(err) {
		writeError(w, http.StatusConflict, "kode akun sudah dipakai")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateAccount: PUT /api/finance/accounts/{id} (admin) — kode & jenis tidak dapat diubah.
func (h *Handler) UpdateAccount(w http.ResponseWriter, r *http.Request) {
	var in accountIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colGLAccounts, accNotFound)
	if !ok {
		return
	}
	in.Code, in.Type = strField(old, "code"), strField(old, "type")
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ups := []firestore.Update{
		{Path: "name", Value: in.Name}, {Path: "group", Value: in.Group}, {Path: "description", Value: in.Description}, {Path: "updatedAt", Value: time.Now()},
	}
	if in.Active != nil {
		ups = append(ups, firestore.Update{Path: "active", Value: *in.Active})
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteAccount: DELETE /api/finance/accounts/{id} (admin) — hanya akun yang belum dipakai jurnal.
func (h *Handler) DeleteAccount(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colGLAccounts, accNotFound)
	if !ok {
		return
	}
	js, err := h.listDocs(r.Context(), colJournals)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, j := range js {
		for _, l := range anyList(j["lines"]) {
			if strField(l, "accountCode") == ref.ID {
				writeError(w, http.StatusConflict, "akun sudah dipakai jurnal; nonaktifkan saja")
				return
			}
		}
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SeedCOA: POST /api/finance/accounts/seed (admin) — mengisi bagan akun standar bila masih kosong.
func (h *Handler) SeedCOA(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colGLAccounts)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(list) > 0 {
		writeError(w, http.StatusConflict, "bagan akun sudah terisi")
		return
	}
	now := time.Now()
	for _, a := range defaultCOA {
		if _, err := h.FS.Collection(colGLAccounts).Doc(a.Code).Create(r.Context(), map[string]any{
			"code": a.Code, "name": a.Name, "type": a.Type, "group": a.Group, "description": "", "active": true, "createdAt": now, "updatedAt": now,
		}); err != nil && !isAlreadyExists(err) {
			serverError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"created": len(defaultCOA)})
}

/* -------------------------------- pemetaan akun -------------------------------- */

// GetAccountMap: GET /api/finance/account-map — pemetaan nama akun modul lama -> kode akun.
func (h *Handler) GetAccountMap(w http.ResponseWriter, r *http.Request) {
	custom, err := h.listDocs(r.Context(), colGLMap)
	if err != nil {
		serverError(w, err)
		return
	}
	def := []map[string]any{}
	for n, c := range defaultAccountMap {
		def = append(def, map[string]any{"name": n, "code": c})
	}
	sort.Slice(def, func(i, j int) bool { return strField(def[i], "name") < strField(def[j], "name") })
	writeJSON(w, http.StatusOK, map[string]any{"defaults": def, "custom": custom})
}

// PutAccountMap: PUT /api/finance/account-map {name, code} (admin)
func (h *Handler) PutAccountMap(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Code string `json:"code"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Name, in.Code = strings.TrimSpace(in.Name), strings.TrimSpace(in.Code)
	if in.Name == "" || len(in.Name) > 150 {
		writeError(w, http.StatusBadRequest, "nama akun sumber wajib diisi (maks 150 karakter)")
		return
	}
	snap, err := h.FS.Collection(colGLAccounts).Doc(in.Code).Get(r.Context())
	if err != nil || snap.Data()["active"] == false {
		writeError(w, http.StatusBadRequest, "kode akun tujuan tidak ditemukan atau tidak aktif")
		return
	}
	ref := h.FS.Collection(colGLMap).Doc(sanitizeKey(strings.ToLower(in.Name)))
	if _, err := ref.Set(r.Context(), map[string]any{"name": in.Name, "code": in.Code, "updatedAt": time.Now()}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteAccountMap: DELETE /api/finance/account-map/{id} (admin)
func (h *Handler) DeleteAccountMap(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colGLMap, "pemetaan tidak ditemukan")
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* --------------------------------- pengaturan --------------------------------- */

// GetFinSettings: GET /api/finance/settings
func (h *Handler) GetFinSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// PutFinSettings: PUT /api/finance/settings (admin)
func (h *Handler) PutFinSettings(w http.ResponseWriter, r *http.Request) {
	in := defaultFinSettings()
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	switch {
	case !inStrs([]string{"threshold", "always", "never"}, in.JournalApprovalMode):
		writeError(w, http.StatusBadRequest, "mode approval jurnal harus threshold, always, atau never")
		return
	case !inStrs([]string{"warn", "block", "approval"}, in.BudgetPolicy):
		writeError(w, http.StatusBadRequest, "kebijakan anggaran harus warn, block, atau approval")
		return
	case !validMoney(in.JournalApprovalThreshold) || !validMoney(in.CashApprovalThreshold) || !validMoney(in.ARWriteOffLimit) || in.ReminderGapDays < 1 || in.ReminderGapDays > 90:
		writeError(w, http.StatusBadRequest, "ambang approval/write-off harus angka >= 0 dan jeda pengingat 1-90 hari")
		return
	}
	coa, err := h.loadCOA(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	accts := map[string]string{
		"akun kas": in.DefaultCashAccount, "akun bank": in.DefaultBankAccount, "akun piutang": in.ARAccount, "akun utang": in.APAccount, "akun penjualan": in.SalesAccount,
		"akun PPN keluaran": in.VATOutAccount, "akun PPN masukan": in.VATInAccount, "akun kelebihan bayar": in.CustomerCreditAccount, "akun selisih pembayaran": in.WriteOffAccount,
		"akun biaya bank": in.BankFeeAccount, "akun laba ditahan": in.RetainedEarnings, "akun PPN lebih bayar": in.VATRefundAccount, "akun biaya masih harus dibayar": in.AccruedAccount,
		"akun biaya dibayar dimuka": in.PrepaidAccount, "akun laba pelepasan aset": in.AssetGainAccount, "akun rugi pelepasan aset": in.AssetLossAccount,
	}
	if len(coa.byCode) > 0 {
		for label, code := range accts {
			if coa.byCode[strings.TrimSpace(code)] == nil {
				writeError(w, http.StatusBadRequest, label+": kode akun "+code+" tidak ada di bagan akun")
				return
			}
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	data := map[string]any{
		"journalApprovalMode": in.JournalApprovalMode, "journalApprovalThreshold": in.JournalApprovalThreshold, "cashApprovalThreshold": in.CashApprovalThreshold,
		"budgetPolicy": in.BudgetPolicy, "arWriteOffLimit": in.ARWriteOffLimit, "reminderGapDays": int64(in.ReminderGapDays), "defaultCashAccount": in.DefaultCashAccount,
		"defaultBankAccount": in.DefaultBankAccount, "arAccount": in.ARAccount, "apAccount": in.APAccount, "salesAccount": in.SalesAccount, "vatOutAccount": in.VATOutAccount,
		"vatInAccount": in.VATInAccount, "customerCreditAccount": in.CustomerCreditAccount, "writeOffAccount": in.WriteOffAccount, "bankFeeAccount": in.BankFeeAccount,
		"retainedEarnings": in.RetainedEarnings, "vatRefundAccount": in.VATRefundAccount, "accruedAccount": in.AccruedAccount, "prepaidAccount": in.PrepaidAccount,
		"assetGainAccount": in.AssetGainAccount, "assetLossAccount": in.AssetLossAccount, "updatedAt": time.Now(), "updatedByName": name,
	}
	if _, err := h.FS.Collection(colFinSettings).Doc("finance").Set(r.Context(), data); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, in)
}

/* ---------------------------------- jurnal ---------------------------------- */

type journalIn struct {
	Date        string  `json:"date"`
	Type        string  `json:"type"` // manual | adjusting | opening
	Description string  `json:"description"`
	AutoReverse bool    `json:"autoReverse"`
	Lines       []jLine `json:"lines"`
}

const jrnNotFound = "jurnal tidak ditemukan"

func (h *Handler) journalDeps(ctx context.Context) (*coaIndex, map[string]bool, map[string]map[string]any, error) {
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	closed, err := h.closedPeriods(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	ccs, err := h.idMap(ctx, colCostCenters)
	return coa, closed, ccs, err
}

func (in *journalIn) spec() *journalSpec {
	t := in.Type
	if t != "adjusting" && t != "opening" {
		t = "manual"
	}
	return &journalSpec{Date: strings.TrimSpace(in.Date), Type: t, Description: in.Description, Lines: in.Lines, AutoReverse: in.AutoReverse && t == "adjusting"}
}

func journalSlim(j map[string]any) map[string]any {
	out := make(map[string]any, len(j))
	for k, v := range j {
		if k == "lines" || k == "history" {
			continue
		}
		out[k] = v
	}
	out["lineCount"] = int64(len(anyList(j["lines"])))
	return out
}

// ListJournals: GET /api/finance/journals?status=&type=&from=&to=&q=
func (h *Handler) ListJournals(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colJournals)
	if err != nil {
		serverError(w, err)
		return
	}
	q := r.URL.Query()
	text := strings.ToLower(strings.TrimSpace(q.Get("q")))
	out := make([]map[string]any, 0, len(list))
	for _, j := range list {
		d := strField(j, "date")
		switch {
		case q.Get("status") != "" && strField(j, "status") != q.Get("status"):
			continue
		case q.Get("type") != "" && strField(j, "type") != q.Get("type"):
			continue
		case q.Get("from") != "" && d < q.Get("from"), q.Get("to") != "" && d > q.Get("to"):
			continue
		case text != "" && !strings.Contains(strings.ToLower(strField(j, "journalNumber")+" "+strField(j, "description")+" "+strField(j, "sourceNumber")), text):
			continue
		}
		out = append(out, journalSlim(j))
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := strField(out[i], "date"), strField(out[j], "date"); a != b {
			return a > b
		}
		return strField(out[i], "journalNumber") > strField(out[j], "journalNumber")
	})
	if len(out) > 500 {
		out = out[:500]
	}
	writeJSON(w, http.StatusOK, out)
}

// GetJournal: GET /api/finance/journals/{id}
func (h *Handler) GetJournal(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colJournals, jrnNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

func (h *Handler) saveJournal(w http.ResponseWriter, r *http.Request, create bool) {
	var in journalIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	coa, closed, ccs, err := h.journalDeps(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	d, msg := h.buildJournal(r.Context(), coa, closed, ccs, in.spec())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	if create {
		d["status"] = "draft"
		d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
		d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
		ref, _, err := h.insertJournal(r.Context(), nil, d)
		if err != nil {
			serverError(w, err)
			return
		}
		h.writeDoc(w, r, ref, http.StatusCreated)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colJournals, jrnNotFound)
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "draft" && st != "revision" || strField(old, "type") == "auto" {
		writeError(w, http.StatusConflict, "jurnal berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups,
		firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))},
		firestore.Update{Path: "updatedAt", Value: now})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, jrnNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CreateJournal: POST /api/finance/journals
func (h *Handler) CreateJournal(w http.ResponseWriter, r *http.Request) { h.saveJournal(w, r, true) }

// UpdateJournal: PUT /api/finance/journals/{id}
func (h *Handler) UpdateJournal(w http.ResponseWriter, r *http.Request) { h.saveJournal(w, r, false) }

// DeleteJournal: DELETE /api/finance/journals/{id}
func (h *Handler) DeleteJournal(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colJournals, jrnNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected"}, st) || strField(d, "type") == "auto" {
		writeError(w, http.StatusConflict, "jurnal berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// finalizePost menandai jurnal draft sebagai posted dan membuat pembalikan otomatis bila diminta.
func (h *Handler) finalizePost(ctx context.Context, ref *firestore.DocumentRef, d map[string]any, from string, u *middleware.User, name, note string) error {
	closed, err := h.closedPeriods(ctx)
	if err != nil {
		return err
	}
	if closed[strField(d, "period")] {
		return uerr(http.StatusConflict, "periode "+strField(d, "period")+" sudah ditutup; jurnal tidak dapat diposting")
	}
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "posted"}, {Path: "postedAt", Value: now}, {Path: "postedBy", Value: u.UID}, {Path: "postedByName", Value: name},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "post", from, "posted", note))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(ctx, ref, []string{from}, ups); err != nil {
		return err
	}
	if d["autoReverse"] == true {
		d["id"] = ref.ID
		if _, err := h.reverseJournal(ctx, d, firstOfNextPeriod(strField(d, "period")), "pembalikan otomatis", "autorev:"+ref.ID, u, name); err != nil {
			_, _ = ref.Update(ctx, []firestore.Update{{Path: "autoReverseError", Value: err.Error()}})
		}
	}
	return nil
}

func firstOfNextPeriod(period string) string { return nextPeriod(period) + "-01" }

// reverseJournal membuat jurnal pembalik (debit/kredit ditukar) dan menautkannya pada jurnal asal.
func (h *Handler) reverseJournal(ctx context.Context, orig map[string]any, date, note, key string, u *middleware.User, name string) (string, error) {
	lines := []jLine{}
	for _, l := range anyList(orig["lines"]) {
		lines = append(lines, jLine{Account: strField(l, "accountCode"), Debit: toFloat(l["credit"]), Credit: toFloat(l["debit"]), Memo: strField(l, "memo"), CostCenterID: strField(l, "costCenterId")})
	}
	num, id, err := h.postJournal(ctx, u, name, &journalSpec{
		Date: date, Type: "reversal", Description: "Pembalikan " + strField(orig, "journalNumber") + ": " + note, Lines: lines,
		SourceType: "reversal", SourceID: strField(orig, "id"), SourceKey: key, SourceNumber: strField(orig, "journalNumber"),
	})
	if isAlreadyExists(err) {
		return "", uerr(http.StatusConflict, "jurnal ini sudah pernah dibalik")
	}
	if err != nil {
		return "", err
	}
	_, err = h.FS.Collection(colJournals).Doc(strField(orig, "id")).Update(ctx, []firestore.Update{
		{Path: "reversed", Value: true}, {Path: "reversedBy", Value: id}, {Path: "reversedByNumber", Value: num}, {Path: "updatedAt", Value: time.Now()},
	})
	return num, err
}

// SubmitJournal: POST /api/finance/journals/{id}/submit — diposting langsung atau diajukan menurut kebijakan.
func (h *Handler) SubmitJournal(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colJournals, jrnNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	st := strField(d, "status")
	if (st != "draft" && st != "revision") || strField(d, "type") == "auto" {
		writeError(w, http.StatusConflict, "jurnal berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	s, err := h.loadFinSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	warns, needApproval, block, err := h.finBudgetGate(r.Context(), strField(d, "date"), anyList(d["lines"]))
	if err != nil {
		serverError(w, err)
		return
	}
	if block != "" {
		writeError(w, http.StatusConflict, block)
		return
	}
	total := toFloat(d["totalDebit"])
	need := needApproval || s.JournalApprovalMode == "always" || (s.JournalApprovalMode == "threshold" && total >= s.JournalApprovalThreshold)
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if need {
		note := ""
		if needApproval {
			note = strings.Join(warns, "; ")
		}
		ups := []firestore.Update{
			{Path: "status", Value: "pending_approval"}, {Path: "budgetWarnings", Value: strsToAny(warns)},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "submit", st, "pending_approval", note))}, {Path: "updatedAt", Value: time.Now()},
		}
		if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, jrnNotFound) {
			return
		}
	} else {
		if err := h.finalizePost(r.Context(), ref, d, st, u, name, "diposting langsung (di bawah ambang approval)"); writeTxError(w, err, jrnNotFound) {
			return
		}
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DecideJournal: POST /api/finance/journals/{id}/{approve|reject|revise} {note}
func (h *Handler) DecideJournal(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		note, ok := noteFromBody(w, r, action != "approve")
		if !ok {
			return
		}
		ref, d, ok := h.loadDoc(w, r, colJournals, jrnNotFound)
		if !ok {
			return
		}
		d["id"] = ref.ID
		u := middleware.FromContext(r.Context())
		if strField(d, "status") != "pending_approval" {
			writeError(w, http.StatusConflict, "jurnal tidak sedang menunggu persetujuan")
			return
		}
		if strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
			writeError(w, http.StatusForbidden, "pembuat jurnal tidak dapat menyetujui/menolak jurnal miliknya sendiri")
			return
		}
		name, _ := h.userIdentity(r.Context(), u)
		if action == "approve" {
			if err := h.finalizePost(r.Context(), ref, d, "pending_approval", u, name, note); writeTxError(w, err, jrnNotFound) {
				return
			}
		} else {
			to := map[string]string{"reject": "rejected", "revise": "revision"}[action]
			ups := []firestore.Update{
				{Path: "status", Value: to}, {Path: "decisionNote", Value: note},
				{Path: "history", Value: appendHist(d, histEntry(u, name, action, "pending_approval", to, note))}, {Path: "updatedAt", Value: time.Now()},
			}
			if err := h.txUpdateIf(r.Context(), ref, []string{"pending_approval"}, ups); writeTxError(w, err, jrnNotFound) {
				return
			}
		}
		h.writeDoc(w, r, ref, http.StatusOK)
	}
}

// ReverseJournalHandler: POST /api/finance/journals/{id}/reverse {date, note} (Manager/Admin)
func (h *Handler) ReverseJournalHandler(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date string `json:"date"`
		Note string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Date, in.Note = strings.TrimSpace(in.Date), strings.TrimSpace(in.Note)
	ref, d, ok := h.loadDoc(w, r, colJournals, jrnNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	if in.Date == "" {
		in.Date = ymd(todayWIB())
	}
	switch {
	case strField(d, "status") != "posted" || strField(d, "type") == "reversal":
		writeError(w, http.StatusConflict, "hanya jurnal posted (bukan pembalik) yang dapat dibalik")
		return
	case d["reversed"] == true:
		writeError(w, http.StatusConflict, "jurnal ini sudah dibalik oleh "+strField(d, "reversedByNumber"))
		return
	case !okDate(in.Date) || in.Date < strField(d, "date"):
		writeError(w, http.StatusBadRequest, "tanggal pembalikan tidak valid atau sebelum tanggal jurnal asal")
		return
	case in.Note == "" || len(in.Note) > 200:
		writeError(w, http.StatusBadRequest, "alasan pembalikan wajib (maks 200 karakter)")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if _, err := h.reverseJournal(r.Context(), d, in.Date, in.Note, "reversal:"+ref.ID, u, name); writeTxError(w, err, jrnNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ----------------------- sinkronisasi dari modul lain ----------------------- */

type srcLine struct {
	Account      string
	Debit, Credit float64
	Memo         string
}

type srcEntry struct {
	Key, Date, Desc, Number, SourceType, SourceID, CostCenterID string
	Lines                                                       []srcLine
}

func srcLinesOf(v any) []srcLine {
	out := []srcLine{}
	for _, l := range anyList(v) {
		acc := strField(l, "account")
		if acc == "" {
			acc = strField(l, "name")
		}
		out = append(out, srcLine{Account: acc, Debit: toFloat(l["debit"]), Credit: toFloat(l["credit"]), Memo: strField(l, "memo")})
	}
	return out
}

func swapLines(in []srcLine) []srcLine {
	out := make([]srcLine, len(in))
	for i, l := range in {
		out[i] = srcLine{Account: l.Account, Debit: l.Credit, Credit: l.Debit, Memo: l.Memo}
	}
	return out
}

// collectSources membaca dokumen sumber dari modul lain dan menyusun entri jurnal kandidat.
func (h *Handler) collectSources(ctx context.Context, s finSettings) ([]srcEntry, error) {
	out := []srcEntry{}
	banks, err := h.idMap(ctx, colBankAccounts)
	if err != nil {
		return nil, err
	}
	// Invoice pembelian terposting + pembayarannya
	invs, err := h.listDocs(ctx, colPInvoices)
	if err != nil {
		return nil, err
	}
	for _, inv := range invs {
		if strField(inv, "status") != "posted" {
			continue
		}
		id, no := strField(inv, "id"), strField(inv, "invoiceNumber")
		date := dateOfAny(inv["invoiceDate"])
		if date == "" {
			date = dateOfAny(inv["postedAt"])
		}
		if ls := srcLinesOf(inv["journal"]); len(ls) > 0 && date != "" {
			out = append(out, srcEntry{Key: "purchase_invoice:" + id, Date: date, Desc: "Invoice pembelian " + no + " — " + strField(inv, "supplierName"), Number: no, SourceType: "purchase_invoice", SourceID: id, CostCenterID: strField(inv, "costCenterId"), Lines: ls})
		}
		for i, p := range anyList(inv["payments"]) {
			amt, pd := toFloat(p["amount"]), dateOfAny(p["date"])
			if amt <= 0 || pd == "" {
				continue
			}
			bankCode := s.DefaultBankAccount
			if strField(p, "method") == "cash" {
				bankCode = s.DefaultCashAccount
			}
			if b := banks[strField(p, "bankAccountId")]; b != nil {
				bankCode = strField(b, "glAccount")
			}
			out = append(out, srcEntry{
				Key: fmt.Sprintf("ap_payment:%s:%d", id, i), Date: pd, Desc: "Pembayaran invoice " + no + " — " + strField(inv, "supplierName"), Number: no, SourceType: "ap_payment", SourceID: id,
				Lines: []srcLine{{Account: s.APAccount, Debit: amt}, {Account: bankCode, Credit: amt}},
			})
		}
	}
	// Dokumen stok / transfer / opname yang sudah memiliki jurnal
	for _, c := range []struct{ col, typ, label, numField string }{
		{colStockDocs, "stock_doc", "Transaksi stok", "docNumber"}, {colCounts, "stock_count", "Stock opname", "countNumber"}, {colTransfers, "stock_transfer", "Transfer stok", "transferNumber"},
	} {
		docs, err := h.listDocs(ctx, c.col)
		if err != nil {
			return nil, err
		}
		for _, d := range docs {
			ls := srcLinesOf(d["journal"])
			if len(ls) == 0 {
				continue
			}
			if st := strField(d, "status"); c.col != colTransfers && st != "posted" {
				continue
			}
			date := ""
			if c.col == colStockDocs {
				date = dateOfAny(d["docDate"])
			}
			if date == "" {
				date = dateOfAny(d["postedAt"])
			}
			if date == "" {
				date = dateOfAny(d["updatedAt"])
			}
			no := strField(d, c.numField)
			if date != "" {
				out = append(out, srcEntry{Key: c.typ + ":" + strField(d, "id"), Date: date, Desc: c.label + " " + no, Number: no, SourceType: c.typ, SourceID: strField(d, "id"), Lines: ls})
			}
		}
	}
	// Payroll yang sudah ditutup
	pays, err := h.listDocs(ctx, colPayrolls)
	if err != nil {
		return nil, err
	}
	for _, p := range pays {
		if strField(p, "status") != payrollStatusClosed {
			continue
		}
		ls, date := srcLinesOf(p["journal"]), dateOfAny(p["journalDate"])
		if len(ls) > 0 && date != "" {
			out = append(out, srcEntry{Key: "payroll:" + strField(p, "id"), Date: date, Desc: "Payroll periode " + strField(p, "period"), Number: strField(p, "period"), SourceType: "payroll", SourceID: strField(p, "id"), Lines: ls})
		}
	}
	// Produksi: pengambilan/pengembalian material, hasil barang jadi, dan costing
	orders, err := h.listDocs(ctx, colProdOrders)
	if err != nil {
		return nil, err
	}
	for _, o := range orders {
		id, no := strField(o, "id"), strField(o, "orderNumber")
		for i, e := range anyList(o["issueLog"]) {
			if ls, d := srcLinesOf(e["journal"]), dateOfAny(e["at"]); len(ls) > 0 && d != "" {
				out = append(out, srcEntry{Key: fmt.Sprintf("prod_issue:%s:%d", id, i), Date: d, Desc: "Material produksi " + no, Number: no, SourceType: "production", SourceID: id, Lines: ls})
			}
		}
		for _, rep := range anyList(o["reports"]) {
			if ls, d := srcLinesOf(rep["journal"]), strField(rep, "workDate"); len(ls) > 0 && d != "" {
				out = append(out, srcEntry{Key: fmt.Sprintf("prod_output:%s:%d", id, toInt(rep["no"])), Date: d, Desc: "Hasil produksi " + no, Number: no, SourceType: "production", SourceID: id, Lines: ls})
			}
		}
	}
	costs, err := h.listDocs(ctx, colCostings)
	if err != nil {
		return nil, err
	}
	for _, c := range costs {
		ls, d := srcLinesOf(c["journal"]), strField(c, "postedDate")
		if len(ls) == 0 || d == "" {
			continue
		}
		id, no := strField(c, "id"), strField(c, "costingNumber")
		out = append(out, srcEntry{Key: "costing:" + id, Date: d, Desc: "Costing produksi " + no, Number: no, SourceType: "costing", SourceID: id, Lines: ls})
		if strField(c, "status") == "reversed" {
			if rd := dateOfAny(c["reversedAt"]); rd != "" {
				out = append(out, srcEntry{Key: "costing_rev:" + id, Date: rd, Desc: "Pembatalan costing " + no, Number: no, SourceType: "costing", SourceID: id, Lines: swapLines(ls)})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

type syncResult struct {
	Scanned int              `json:"scanned"`
	Posted  int              `json:"posted"`
	Already int              `json:"already"`
	Skipped []map[string]any `json:"skipped"`
	Unmapped []string        `json:"unmapped"`
	DryRun  bool             `json:"dryRun"`
}

// syncSources memposting entri sumber yang belum ada di GL (idempoten menurut kunci sumber).
func (h *Handler) syncSources(ctx context.Context, u *middleware.User, name, from, to string, dry bool) (*syncResult, error) {
	s, err := h.loadFinSettings(ctx)
	if err != nil {
		return nil, err
	}
	coa, closed, ccs, err := h.journalDeps(ctx)
	if err != nil {
		return nil, err
	}
	entries, err := h.collectSources(ctx, s)
	if err != nil {
		return nil, err
	}
	js, err := h.listDocs(ctx, colJournals)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, j := range js {
		if k := strField(j, "sourceKey"); k != "" {
			have[k] = true
		}
	}
	res := &syncResult{DryRun: dry, Skipped: []map[string]any{}, Unmapped: []string{}}
	unm := map[string]bool{}
	for _, e := range entries {
		if (from != "" && e.Date < from) || (to != "" && e.Date > to) {
			continue
		}
		res.Scanned++
		if have[e.Key] {
			res.Already++
			continue
		}
		lines := make([]jLine, 0, len(e.Lines))
		bad := false
		for _, l := range e.Lines {
			code, ok := coa.resolve(l.Account)
			if !ok {
				if !unm[l.Account] {
					unm[l.Account] = true
					res.Unmapped = append(res.Unmapped, l.Account)
				}
				bad = true
				continue
			}
			jl := jLine{Account: code, Debit: l.Debit, Credit: l.Credit, Memo: l.Memo}
			if e.CostCenterID != "" && l.Debit > 0 && strings.HasPrefix(code, "5") {
				jl.CostCenterID = e.CostCenterID
			}
			lines = append(lines, jl)
		}
		if bad {
			res.Skipped = append(res.Skipped, map[string]any{"key": e.Key, "number": e.Number, "reason": "akun belum dipetakan"})
			continue
		}
		sp := &journalSpec{Date: e.Date, Type: "auto", Description: e.Desc, Lines: lines, SourceType: e.SourceType, SourceID: e.SourceID, SourceKey: e.Key, SourceNumber: e.Number}
		d, msg := h.buildJournal(ctx, coa, closed, ccs, sp)
		if msg != "" {
			res.Skipped = append(res.Skipped, map[string]any{"key": e.Key, "number": e.Number, "reason": msg})
			continue
		}
		if dry {
			res.Posted++
			continue
		}
		now := time.Now()
		d["status"], d["postedAt"], d["postedBy"], d["postedByName"] = "posted", now, u.UID, name
		d["history"] = []any{histEntry(u, name, "sync", "", "posted", e.Key)}
		d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
		if _, _, err := h.insertJournal(ctx, h.FS.Collection(colJournals).Doc("src_"+sanitizeKey(e.Key)), d); err != nil {
			if isAlreadyExists(err) {
				res.Already++
				continue
			}
			return nil, err
		}
		res.Posted++
	}
	sort.Strings(res.Unmapped)
	return res, nil
}

// SyncGL: POST /api/finance/gl/sync {from, to, dryRun}
func (h *Handler) SyncGL(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From   string `json:"from"`
		To     string `json:"to"`
		DryRun bool   `json:"dryRun"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.From, in.To = strings.TrimSpace(in.From), strings.TrimSpace(in.To)
	if !okDate(in.From) || !okDate(in.To) {
		writeError(w, http.StatusBadRequest, "tanggal harus YYYY-MM-DD")
		return
	}
	coa, err := h.loadCOA(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if len(coa.byCode) == 0 {
		writeError(w, http.StatusConflict, "bagan akun masih kosong; isi bagan akun standar terlebih dahulu")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	res, err := h.syncSources(r.Context(), u, name, in.From, in.To, in.DryRun)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

/* ----------------------------------- laporan ----------------------------------- */

// TrialBalance: GET /api/finance/gl/trial-balance?from=&to=&includeZero=1
func (h *Handler) TrialBalance(w http.ResponseWriter, r *http.Request) {
	today := ymd(todayWIB())
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	if from == "" {
		from = today[:7] + "-01"
	}
	if to == "" {
		to = today
	}
	if !okDate(from) || !okDate(to) || to < from {
		writeError(w, http.StatusBadRequest, "rentang tanggal tidak valid")
		return
	}
	out, err := h.trialBalance(r.Context(), from, to, q.Get("includeZero") == "1")
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) trialBalance(ctx context.Context, from, to string, includeZero bool) (map[string]any, error) {
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.postedRows(ctx)
	if err != nil {
		return nil, err
	}
	bal := balancesBetween(rows, from, to, "")
	codes := make([]string, 0, len(coa.byCode))
	for c := range coa.byCode {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	var tOD, tOC, tD, tC, tED, tEC float64
	out := []map[string]any{}
	split := func(v float64) (float64, float64) {
		if v >= 0 {
			return fmtMoney2(v), 0
		}
		return 0, fmtMoney2(-v)
	}
	for _, c := range codes {
		b := bal[c]
		if b == nil {
			b = &acctBal{}
		}
		end := b.Open + b.Debit - b.Credit
		if !includeZero && math.Abs(b.Open) < 0.005 && b.Debit == 0 && b.Credit == 0 && math.Abs(end) < 0.005 {
			continue
		}
		a := coa.byCode[c]
		od, oc := split(b.Open)
		ed, ec := split(end)
		out = append(out, map[string]any{
			"code": c, "name": strField(a, "name"), "type": strField(a, "type"), "group": strField(a, "group"),
			"openDebit": od, "openCredit": oc, "periodDebit": fmtMoney2(b.Debit), "periodCredit": fmtMoney2(b.Credit), "endDebit": ed, "endCredit": ec,
		})
		tOD, tOC, tD, tC, tED, tEC = tOD+od, tOC+oc, tD+b.Debit, tC+b.Credit, tED+ed, tEC+ec
	}
	return map[string]any{
		"from": from, "to": to, "rows": out,
		"totals":   map[string]any{"openDebit": fmtMoney2(tOD), "openCredit": fmtMoney2(tOC), "periodDebit": fmtMoney2(tD), "periodCredit": fmtMoney2(tC), "endDebit": fmtMoney2(tED), "endCredit": fmtMoney2(tEC)},
		"balanced": math.Abs(tED-tEC) < 0.01 && math.Abs(tD-tC) < 0.01,
	}, nil
}

// Ledger: GET /api/finance/gl/ledger?account=&from=&to=&costCenterId=
func (h *Handler) Ledger(w http.ResponseWriter, r *http.Request) {
	today := ymd(todayWIB())
	q := r.URL.Query()
	code, from, to, cc := strings.TrimSpace(q.Get("account")), q.Get("from"), q.Get("to"), strings.TrimSpace(q.Get("costCenterId"))
	if from == "" {
		from = today[:7] + "-01"
	}
	if to == "" {
		to = today
	}
	if !okDate(from) || !okDate(to) || to < from || code == "" {
		writeError(w, http.StatusBadRequest, "akun dan rentang tanggal (YYYY-MM-DD) wajib valid")
		return
	}
	coa, err := h.loadCOA(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	a := coa.byCode[code]
	if a == nil {
		writeError(w, http.StatusNotFound, accNotFound)
		return
	}
	rows, err := h.postedRows(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	typ := strField(a, "type")
	open, run := 0.0, 0.0
	entries := []map[string]any{}
	var td, tc float64
	for _, row := range rows {
		if row.Code != code || (cc != "" && row.CostCenterID != cc) || row.Date > to {
			continue
		}
		if row.Date < from {
			open += row.Debit - row.Credit
			continue
		}
		if len(entries) == 0 {
			run = open
		}
		run += row.Debit - row.Credit
		td += row.Debit
		tc += row.Credit
		entries = append(entries, map[string]any{
			"date": row.Date, "journalId": row.JournalID, "journalNumber": row.JournalNumber, "type": row.Type, "description": row.Desc, "memo": row.Memo,
			"debit": row.Debit, "credit": row.Credit, "balance": fmtMoney2(natural(typ, run)),
		})
	}
	closing := open + td - tc
	writeJSON(w, http.StatusOK, map[string]any{
		"code": code, "name": strField(a, "name"), "type": typ, "from": from, "to": to, "opening": fmtMoney2(natural(typ, open)), "closing": fmtMoney2(natural(typ, closing)),
		"totalDebit": fmtMoney2(td), "totalCredit": fmtMoney2(tc), "entries": entries,
	})
}
