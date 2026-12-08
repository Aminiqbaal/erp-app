package handlers

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Finance & Accounting — inti bersama.
//
//	1.1 General Ledger          fin_gl.go        (menu fin-gl)
//	1.2 AP & AR                 fin_apar.go      (menu fin-apar)
//	1.3 Cash & Bank             fin_cash.go      (menu fin-cash)
//	1.4 Budgeting & Reporting   fin_budget.go    (menu fin-budget)
//	1.5 Tax Management          fin_tax.go       (menu fin-tax)
//	1.6 Asset & Depreciation    fin_assets.go    (menu fin-assets)
//	1.7 Closing & Reconciliation fin_closing.go  (menu fin-closing)
//
// Prinsip:
//   - Semua jurnal berada di koleksi gl_journals dengan kode akun dari gl_accounts (bagan akun).
//   - Modul Finance memposting jurnal langsung. Modul lama (invoice pembelian, stok, payroll, produksi) yang menyimpan jurnal
//     berbasis nama/kode akun dibawa ke GL lewat "Sinkronisasi dari modul" yang idempoten (kunci sumber unik = ID dokumen jurnal),
//     memakai pemetaan akun (gl_account_map). Dokumen dengan akun belum terpetakan atau periode tertutup dilewati dan dilaporkan.
//   - Periode akuntansi (gl_periods) yang ditutup menolak jurnal baru dari semua jalur.

const (
	colGLAccounts   = "gl_accounts"
	colGLMap        = "gl_account_map"
	colJournals     = "gl_journals"
	colGLPeriods    = "gl_periods"
	colFinSettings  = "fin_settings"
	colBankAccounts = "bank_accounts"
	colCashTxns     = "cash_txns"
	colBankLines    = "bank_statement_lines"
	colBankRecons   = "bank_reconciliations"
	colARInvoices   = "ar_invoices"
	colAPRuns       = "ap_payment_runs"
	colFinBudgets   = "fin_budgets"
	colTaxCodes     = "tax_codes"
	colTaxEntries   = "tax_entries"
	colTaxFilings   = "tax_filings"
	colAssetCats    = "asset_categories"
	colAssets       = "fixed_assets"
	colAssetDeps    = "asset_depreciations"
	colClosings     = "fin_closings"
	colPrepaids     = "prepaid_expenses"
)

var FinMenus = []string{"fin-gl", "fin-apar", "fin-cash", "fin-budget", "fin-tax", "fin-assets", "fin-closing"}

var (
	coaCodeRe  = regexp.MustCompile(`^[1-5]-[0-9]{4}$`)
	coaTypes   = []string{"asset", "liability", "equity", "revenue", "expense"}
	coaPrefix  = map[string]string{"asset": "1", "liability": "2", "equity": "3", "revenue": "4", "expense": "5"}
	coaGroups  = map[string][]string{
		"asset":     {"cash_bank", "receivable", "inventory", "other_current_asset", "fixed_asset", "other_asset"},
		"liability": {"payable", "tax_payable", "other_current_liability", "long_term_liability"},
		"equity":    {"equity"},
		"revenue":   {"operating_revenue", "other_income"},
		"expense":   {"cogs", "operating_expense", "other_expense"},
	}
)

func fmtMoney2(v float64) float64 { return math.Round(v*100) / 100 }

func isDebitNormal(t string) bool { return t == "asset" || t == "expense" }

func periodOf(date string) string {
	if len(date) >= 7 {
		return date[:7]
	}
	return ""
}

func monthRange(period string) (string, string) {
	t, ok := parseDay(period + "-01")
	if !ok {
		return "", ""
	}
	return period + "-01", ymd(t.AddDate(0, 1, -1))
}

func nextPeriod(period string) string {
	t, ok := parseDay(period + "-01")
	if !ok {
		return ""
	}
	return t.AddDate(0, 1, 0).Format("2006-01")
}

// dateOfAny: tanggal (YYYY-MM-DD, WIB) dari time.Time atau string tanggal.
func dateOfAny(v any) string {
	switch x := v.(type) {
	case time.Time:
		return ymd(x.In(todayWIB().Location()))
	case string:
		if len(x) >= 10 && okDate(x[:10]) {
			return x[:10]
		}
	}
	return ""
}

func sanitizeKey(k string) string {
	r := strings.NewReplacer("/", "_", ":", "_", " ", "_", ".", "_")
	return r.Replace(k)
}

/* --------------------------------- pengaturan --------------------------------- */

type finSettings struct {
	JournalApprovalMode      string  `json:"journalApprovalMode"` // threshold | always | never
	JournalApprovalThreshold float64 `json:"journalApprovalThreshold"`
	CashApprovalThreshold    float64 `json:"cashApprovalThreshold"`
	BudgetPolicy             string  `json:"budgetPolicy"` // warn | block | approval
	ARWriteOffLimit          float64 `json:"arWriteOffLimit"`
	ReminderGapDays          int     `json:"reminderGapDays"`
	DefaultCashAccount       string  `json:"defaultCashAccount"`
	DefaultBankAccount       string  `json:"defaultBankAccount"`
	ARAccount                string  `json:"arAccount"`
	APAccount                string  `json:"apAccount"`
	SalesAccount             string  `json:"salesAccount"`
	VATOutAccount            string  `json:"vatOutAccount"`
	VATInAccount             string  `json:"vatInAccount"`
	CustomerCreditAccount    string  `json:"customerCreditAccount"`
	WriteOffAccount          string  `json:"writeOffAccount"`
	BankFeeAccount           string  `json:"bankFeeAccount"`
	RetainedEarnings         string  `json:"retainedEarnings"`
	VATRefundAccount         string  `json:"vatRefundAccount"`
	AccruedAccount           string  `json:"accruedAccount"`
	PrepaidAccount           string  `json:"prepaidAccount"`
	AssetGainAccount         string  `json:"assetGainAccount"`
	AssetLossAccount         string  `json:"assetLossAccount"`
}

func defaultFinSettings() finSettings {
	return finSettings{
		JournalApprovalMode: "threshold", JournalApprovalThreshold: 50_000_000, CashApprovalThreshold: 25_000_000, BudgetPolicy: "warn", ARWriteOffLimit: 5000, ReminderGapDays: 7,
		DefaultCashAccount: "1-1100", DefaultBankAccount: "1-1200", ARAccount: "1-1300", APAccount: "2-1500", SalesAccount: "4-1100", VATOutAccount: "2-1600", VATInAccount: "1-1600",
		CustomerCreditAccount: "2-1800", WriteOffAccount: "5-2600", BankFeeAccount: "5-2300", RetainedEarnings: "3-2100", VATRefundAccount: "1-1650", AccruedAccount: "2-1900",
		PrepaidAccount: "1-1700", AssetGainAccount: "4-2300", AssetLossAccount: "5-2500",
	}
}

func (h *Handler) loadFinSettings(ctx context.Context) (finSettings, error) {
	s := defaultFinSettings()
	snap, err := h.FS.Collection(colFinSettings).Doc("finance").Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return s, nil
		}
		return s, err
	}
	d := snap.Data()
	str := func(k string, dst *string) {
		if v := strField(d, k); v != "" {
			*dst = v
		}
	}
	str("journalApprovalMode", &s.JournalApprovalMode)
	str("budgetPolicy", &s.BudgetPolicy)
	str("defaultCashAccount", &s.DefaultCashAccount)
	str("defaultBankAccount", &s.DefaultBankAccount)
	str("arAccount", &s.ARAccount)
	str("apAccount", &s.APAccount)
	str("salesAccount", &s.SalesAccount)
	str("vatOutAccount", &s.VATOutAccount)
	str("vatInAccount", &s.VATInAccount)
	str("customerCreditAccount", &s.CustomerCreditAccount)
	str("writeOffAccount", &s.WriteOffAccount)
	str("bankFeeAccount", &s.BankFeeAccount)
	str("retainedEarnings", &s.RetainedEarnings)
	str("vatRefundAccount", &s.VATRefundAccount)
	str("accruedAccount", &s.AccruedAccount)
	str("prepaidAccount", &s.PrepaidAccount)
	str("assetGainAccount", &s.AssetGainAccount)
	str("assetLossAccount", &s.AssetLossAccount)
	if v, ok := d["journalApprovalThreshold"]; ok {
		s.JournalApprovalThreshold = toFloat(v)
	}
	if v, ok := d["cashApprovalThreshold"]; ok {
		s.CashApprovalThreshold = toFloat(v)
	}
	if v, ok := d["arWriteOffLimit"]; ok {
		s.ARWriteOffLimit = toFloat(v)
	}
	if v, ok := d["reminderGapDays"]; ok && toInt(v) > 0 {
		s.ReminderGapDays = int(toInt(v))
	}
	return s, nil
}

/* ----------------------------- bagan akun (COA) ----------------------------- */

type coaIndex struct {
	byCode     map[string]map[string]any
	nameToCode map[string]string
}

func (c *coaIndex) resolve(acc string) (string, bool) {
	acc = strings.TrimSpace(acc)
	if _, ok := c.byCode[acc]; ok {
		return acc, true
	}
	if code, ok := c.nameToCode[strings.ToLower(acc)]; ok {
		return code, true
	}
	return "", false
}

func (h *Handler) loadCOA(ctx context.Context) (*coaIndex, error) {
	accts, err := h.listDocs(ctx, colGLAccounts)
	if err != nil {
		return nil, err
	}
	c := &coaIndex{byCode: map[string]map[string]any{}, nameToCode: map[string]string{}}
	for _, a := range accts {
		code := strField(a, "code")
		c.byCode[code] = a
		c.nameToCode[strings.ToLower(strField(a, "name"))] = code
	}
	maps, err := h.listDocs(ctx, colGLMap)
	if err != nil {
		return nil, err
	}
	for _, m := range maps {
		if code := strField(m, "code"); c.byCode[code] != nil {
			c.nameToCode[strings.ToLower(strField(m, "name"))] = code
		}
	}
	for name, code := range defaultAccountMap {
		if _, has := c.nameToCode[strings.ToLower(name)]; !has && c.byCode[code] != nil {
			c.nameToCode[strings.ToLower(name)] = code
		}
	}
	return c, nil
}

type seedAccount struct{ Code, Name, Type, Group string }

var defaultCOA = []seedAccount{
	{"1-1100", "Kas", "asset", "cash_bank"}, {"1-1200", "Bank", "asset", "cash_bank"}, {"1-1300", "Piutang Usaha", "asset", "receivable"},
	{"1-1400", "Persediaan", "asset", "inventory"}, {"1-1410", "Persediaan Bahan Baku", "asset", "inventory"}, {"1-1420", "Barang Dalam Proses (WIP)", "asset", "inventory"},
	{"1-1430", "Persediaan Barang Jadi", "asset", "inventory"}, {"1-1500", "Piutang Karyawan (Kas Bon)", "asset", "receivable"}, {"1-1600", "PPN Masukan", "asset", "other_current_asset"},
	{"1-1650", "Pajak Dibayar Dimuka / PPN Lebih Bayar", "asset", "other_current_asset"}, {"1-1700", "Biaya Dibayar Dimuka", "asset", "other_current_asset"},
	{"1-2100", "Aset Tetap - Tanah dan Bangunan", "asset", "fixed_asset"}, {"1-2190", "Akumulasi Penyusutan Tanah dan Bangunan", "asset", "fixed_asset"},
	{"1-2200", "Aset Tetap - Mesin dan Peralatan", "asset", "fixed_asset"}, {"1-2290", "Akumulasi Penyusutan Mesin dan Peralatan", "asset", "fixed_asset"},
	{"1-2300", "Aset Tetap - Kendaraan", "asset", "fixed_asset"}, {"1-2390", "Akumulasi Penyusutan Kendaraan", "asset", "fixed_asset"},
	{"1-2400", "Aset Tetap - Peralatan Kantor", "asset", "fixed_asset"}, {"1-2490", "Akumulasi Penyusutan Peralatan Kantor", "asset", "fixed_asset"},
	{"2-1100", "Hutang Gaji", "liability", "other_current_liability"}, {"2-1200", "Hutang BPJS (potongan karyawan)", "liability", "other_current_liability"},
	{"2-1300", "Hutang PPh 21", "liability", "tax_payable"}, {"2-1400", "Hutang Potongan Lainnya", "liability", "other_current_liability"},
	{"2-1500", "Utang Usaha", "liability", "payable"}, {"2-1510", "Barang Diterima Belum Ditagih", "liability", "payable"}, {"2-1600", "PPN Keluaran", "liability", "tax_payable"},
	{"2-1700", "Utang PPh Lainnya (PPh 23/4(2))", "liability", "tax_payable"}, {"2-1800", "Uang Muka / Kelebihan Bayar Pelanggan", "liability", "other_current_liability"},
	{"2-1900", "Biaya yang Masih Harus Dibayar", "liability", "other_current_liability"}, {"2-2100", "Utang Jangka Panjang", "liability", "long_term_liability"},
	{"3-1100", "Modal Disetor", "equity", "equity"}, {"3-2100", "Laba Ditahan", "equity", "equity"}, {"3-9000", "Ikhtisar Laba Rugi", "equity", "equity"},
	{"4-1100", "Penjualan", "revenue", "operating_revenue"}, {"4-1900", "Retur dan Potongan Penjualan", "revenue", "operating_revenue"},
	{"4-2100", "Pendapatan Lain-lain", "revenue", "other_income"}, {"4-2200", "Pendapatan Selisih Persediaan", "revenue", "other_income"}, {"4-2300", "Laba Pelepasan Aset", "revenue", "other_income"},
	{"5-1010", "Harga Pokok Penjualan / Biaya Pemakaian", "expense", "cogs"}, {"5-1030", "Biaya Tenaga Kerja Langsung Dibebankan", "expense", "cogs"},
	{"5-1040", "Overhead Pabrik Dibebankan", "expense", "cogs"}, {"5-1050", "Selisih Biaya Produksi", "expense", "cogs"}, {"5-1060", "Beban Scrap Produksi", "expense", "cogs"},
	{"5-1100", "Beban Gaji & Tunjangan", "expense", "operating_expense"}, {"5-2100", "Beban Penyusutan", "expense", "operating_expense"},
	{"5-2200", "Beban Operasional Lainnya", "expense", "operating_expense"}, {"5-2300", "Beban Administrasi Bank", "expense", "operating_expense"},
	{"5-2400", "Kerugian Selisih Persediaan", "expense", "other_expense"}, {"5-2500", "Rugi Pelepasan Aset", "expense", "other_expense"},
	{"5-2600", "Beban Selisih Pembayaran", "expense", "other_expense"}, {"5-2800", "Beban Pajak", "expense", "other_expense"},
}

// Pemetaan nama akun yang dipakai jurnal modul lama -> kode akun.
// Akun persediaan sengaja dipetakan ke satu akun (1-1400) agar saldo GL sejalan dengan nilai persediaan modul Inventory.
var defaultAccountMap = map[string]string{
	"Persediaan": "1-1400", "Persediaan Bahan Baku": "1-1400", "Persediaan Barang Jadi": "1-1400", "Barang Dalam Proses (WIP)": "1-1420",
	"Harga Pokok Penjualan / Biaya Pemakaian": "5-1010", "Barang Diterima Belum Ditagih / Kas": "2-1510", "Persediaan / Biaya Pembelian": "2-1510",
	"Utang Usaha": "2-1500", "PPN Masukan": "1-1600", "Pendapatan Selisih Persediaan": "4-2200", "Kerugian Selisih Persediaan": "5-2400",
	"Selisih Biaya Produksi (Unfavorable)": "5-1050", "Selisih Biaya Produksi (Favorable)": "5-1050", "Overhead Pabrik Dibebankan": "5-1040",
	"Biaya Tenaga Kerja Langsung Dibebankan": "5-1030", "Beban Scrap Produksi": "5-1060",
}

/* ----------------------------------- periode ----------------------------------- */

func (h *Handler) closedPeriods(ctx context.Context) (map[string]bool, error) {
	list, err := h.listDocs(ctx, colGLPeriods)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, p := range list {
		if strField(p, "status") == "closed" {
			out[strField(p, "period")] = true
		}
	}
	return out, nil
}

/* ------------------------------------ jurnal ------------------------------------ */

type jLine struct {
	Account      string  `json:"accountCode"`
	Debit        float64 `json:"debit"`
	Credit       float64 `json:"credit"`
	Memo         string  `json:"memo"`
	CostCenterID string  `json:"costCenterId"`
}

type journalSpec struct {
	Date, Type, Description                                  string
	Lines                                                    []jLine
	SourceType, SourceID, SourceKey, SourceNumber            string
	AutoReverse                                              bool
	AllowClosedPeriod                                        bool
}

// buildJournal memvalidasi dan menyusun dokumen jurnal (tanpa nomor/status). msg != "" bila ada kesalahan validasi.
func (h *Handler) buildJournal(ctx context.Context, coa *coaIndex, closed map[string]bool, ccs map[string]map[string]any, sp *journalSpec) (map[string]any, string) {
	sp.Description = strings.TrimSpace(sp.Description)
	switch {
	case sp.Date == "" || !okDate(sp.Date):
		return nil, "tanggal jurnal wajib diisi (YYYY-MM-DD)"
	case !sp.AllowClosedPeriod && closed[periodOf(sp.Date)]:
		return nil, "periode " + periodOf(sp.Date) + " sudah ditutup"
	case sp.Description == "" || len(sp.Description) > 300:
		return nil, "keterangan jurnal wajib diisi (maks 300 karakter)"
	case len(sp.Lines) < 2 || len(sp.Lines) > 100:
		return nil, "jurnal harus memiliki 2-100 baris"
	}
	lines := make([]any, 0, len(sp.Lines))
	var td, tc float64
	for i, l := range sp.Lines {
		n := i + 1
		code, ok := coa.resolve(l.Account)
		if !ok {
			return nil, fmt.Sprintf("baris #%d: akun \"%s\" tidak ditemukan", n, l.Account)
		}
		a := coa.byCode[code]
		if a["active"] == false {
			return nil, fmt.Sprintf("baris #%d: akun %s tidak aktif", n, code)
		}
		d, c := fmtMoney2(l.Debit), fmtMoney2(l.Credit)
		switch {
		case badNumber(d) || badNumber(c) || d < 0 || c < 0 || d > 1e13 || c > 1e13:
			return nil, fmt.Sprintf("baris #%d: nominal tidak valid", n)
		case (d > 0) == (c > 0):
			return nil, fmt.Sprintf("baris #%d: isi salah satu debit atau kredit (lebih dari 0)", n)
		case len(l.Memo) > 200:
			return nil, fmt.Sprintf("baris #%d: memo maksimal 200 karakter", n)
		}
		row := map[string]any{
			"accountCode": code, "accountName": strField(a, "name"), "accountType": strField(a, "type"), "debit": d, "credit": c, "memo": strings.TrimSpace(l.Memo),
			"costCenterId": "", "costCenterName": "",
		}
		if cc := strings.TrimSpace(l.CostCenterID); cc != "" {
			c2 := ccs[cc]
			if c2 == nil {
				return nil, fmt.Sprintf("baris #%d: cost center tidak ditemukan", n)
			}
			row["costCenterId"], row["costCenterName"] = cc, strField(c2, "name")
		}
		lines = append(lines, row)
		td += d
		tc += c
	}
	if math.Abs(td-tc) > 0.005 {
		return nil, fmt.Sprintf("jurnal tidak seimbang: debit %.2f, kredit %.2f", td, tc)
	}
	if td <= 0 {
		return nil, "nominal jurnal harus lebih dari 0"
	}
	if sp.Type == "" {
		sp.Type = "manual"
	}
	return map[string]any{
		"date": sp.Date, "period": periodOf(sp.Date), "type": sp.Type, "description": sp.Description, "lines": lines,
		"totalDebit": fmtMoney2(td), "totalCredit": fmtMoney2(tc), "autoReverse": sp.AutoReverse,
		"sourceType": sp.SourceType, "sourceId": sp.SourceID, "sourceKey": sp.SourceKey, "sourceNumber": sp.SourceNumber,
	}, ""
}

// insertJournal menyimpan jurnal bernomor (JV-YYYYMM-0001). ref nil => ID otomatis; ref tertentu => idempoten (error AlreadyExists bila sudah ada).
func (h *Handler) insertJournal(ctx context.Context, ref *firestore.DocumentRef, d map[string]any) (*firestore.DocumentRef, string, error) {
	if ref == nil {
		ref = h.FS.Collection(colJournals).NewDoc()
	}
	period := strings.ReplaceAll(strField(d, "period"), "-", "")
	if len(period) != 6 {
		period = todayWIB().Format("200601")
	}
	counterRef := h.FS.Collection("counters").Doc("gl_" + period)
	number := ""
	err := h.FS.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		next, err := nextCounter(tx, counterRef)
		if err != nil {
			return err
		}
		number = fmt.Sprintf("JV-%s-%04d", period, next)
		nd := make(map[string]any, len(d)+1)
		for k, v := range d {
			nd[k] = v
		}
		nd["journalNumber"] = number
		return tx.Create(ref, nd)
	})
	return ref, number, err
}

func isAlreadyExists(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "alreadyexists")
}

// postJournal: validasi + simpan jurnal berstatus posted (dipakai modul Finance lain). Mengembalikan nomor & ID.
func (h *Handler) postJournal(ctx context.Context, u *middleware.User, name string, sp *journalSpec) (string, string, error) {
	coa, err := h.loadCOA(ctx)
	if err != nil {
		return "", "", err
	}
	closed, err := h.closedPeriods(ctx)
	if err != nil {
		return "", "", err
	}
	ccs, err := h.idMap(ctx, colCostCenters)
	if err != nil {
		return "", "", err
	}
	d, msg := h.buildJournal(ctx, coa, closed, ccs, sp)
	if msg != "" {
		return "", "", uerr(400, msg)
	}
	now := time.Now()
	d["status"], d["postedAt"], d["postedBy"], d["postedByName"] = "posted", now, u.UID, name
	d["history"] = []any{histEntry(u, name, "post", "", "posted", sp.SourceNumber)}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	var ref *firestore.DocumentRef
	if sp.SourceKey != "" {
		ref = h.FS.Collection(colJournals).Doc("src_" + sanitizeKey(sp.SourceKey))
	}
	ref, num, err := h.insertJournal(ctx, ref, d)
	if err != nil {
		return "", "", err
	}
	return num, ref.ID, nil
}

/* ------------------------------ saldo & laporan dasar ------------------------------ */

type glRow struct {
	Date, Period, Code, Memo, JournalID, JournalNumber, Type, Desc, CostCenterID, SourceType string
	Debit, Credit                                                                           float64
}

// postedRows: seluruh baris jurnal berstatus posted (urut tanggal, nomor).
func (h *Handler) postedRows(ctx context.Context) ([]glRow, error) {
	js, err := h.listDocs(ctx, colJournals)
	if err != nil {
		return nil, err
	}
	rows := []glRow{}
	for _, j := range js {
		if strField(j, "status") != "posted" {
			continue
		}
		for _, l := range anyList(j["lines"]) {
			rows = append(rows, glRow{
				Date: strField(j, "date"), Period: strField(j, "period"), Code: strField(l, "accountCode"), Memo: strField(l, "memo"), JournalID: strField(j, "id"),
				JournalNumber: strField(j, "journalNumber"), Type: strField(j, "type"), Desc: strField(j, "description"), CostCenterID: strField(l, "costCenterId"),
				SourceType: strField(j, "sourceType"), Debit: toFloat(l["debit"]), Credit: toFloat(l["credit"]),
			})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Date != rows[j].Date {
			return rows[i].Date < rows[j].Date
		}
		return rows[i].JournalNumber < rows[j].JournalNumber
	})
	return rows, nil
}

type acctBal struct{ Open, Debit, Credit float64 }

// balancesBetween: saldo awal (sebelum from), mutasi (from..to) per akun. includeClosing=false mengabaikan jurnal penutup tahun.
func balancesBetween(rows []glRow, from, to string, skipType string) map[string]*acctBal {
	out := map[string]*acctBal{}
	for _, r := range rows {
		if r.Date > to || (skipType != "" && r.Type == skipType) {
			continue
		}
		b := out[r.Code]
		if b == nil {
			b = &acctBal{}
			out[r.Code] = b
		}
		if r.Date < from {
			b.Open += r.Debit - r.Credit
		} else {
			b.Debit += r.Debit
			b.Credit += r.Credit
		}
	}
	return out
}

// natural: saldo menurut sisi normal akun.
func natural(t string, v float64) float64 {
	if isDebitNormal(t) {
		return v
	}
	return -v
}

// accountBalanceAsOf: saldo (sisi normal) satu akun sampai tanggal tertentu.
func accountBalanceAsOf(rows []glRow, coa *coaIndex, code, asOf string) float64 {
	sum := 0.0
	for _, r := range rows {
		if r.Code == code && r.Date <= asOf {
			sum += r.Debit - r.Credit
		}
	}
	return fmtMoney2(natural(strField(coa.byCode[code], "type"), sum))
}
