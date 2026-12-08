package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 10.3 Financial Reports. Neraca, laba rugi, arus kas, dan trial balance memakai laporan Finance yang sudah ada (General Ledger sebagai sumber),
// ditampilkan seragam dan dapat DITERBITKAN: snapshot laporan -> catatan tinjauan -> pemeriksaan periode ditutup -> approval -> terbit.

var finMenus = []string{"fin-gl", "fin-cash", "fin-budget", "fin-closing"}

func monthsBetween(from, to string) []string {
	out := []string{}
	f, ok1 := parseDay(from)
	t, ok2 := parseDay(to)
	if !ok1 || !ok2 {
		return out
	}
	for y, m := f.Year(), int(f.Month()); (y < t.Year() || (y == t.Year() && m <= int(t.Month()))) && len(out) < 60; {
		out = append(out, fmt.Sprintf("%04d-%02d", y, m))
		if m++; m > 12 {
			m, y = 1, y+1
		}
	}
	return out
}

func yearStart() string { return ymd(todayWIB())[:4] + "-01-01" }

func flattenSections(secs []map[string]any, rows *[]map[string]any) {
	for _, s := range secs {
		title := strField(s, "title")
		*rows = append(*rows, map[string]any{"section": title, "code": "", "name": "Total " + title, "amount": toFloat(s["total"]), "bold": true})
		for _, r := range asRows(s["rows"]) {
			*rows = append(*rows, map[string]any{"section": title, "code": strField(r, "code"), "name": strField(r, "name"), "amount": toFloat(r["amount"])})
		}
	}
}

func stmtColumns() []biCol {
	return []biCol{bcol("section", "Kelompok", "text"), bcol("code", "Kode", "text"), bcol("name", "Akun", "text"), bcol("amount", "Jumlah", "money")}
}

func init() {
	fp := func() []biParam { return rangeParams() }
	biReports = append(biReports,
		biReport{ID: "fin-trial-balance", Title: "Trial Balance", Category: "finance", Menus: finMenus, Params: append(fp(), biParam{Key: "includeZero", Label: "Akun saldo nol", Type: "select", Options: []biOpt{{"", "Sembunyikan"}, {"1", "Tampilkan"}}}),
			Description: "Saldo awal, mutasi, dan saldo akhir seluruh akun dari General Ledger.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				from, to := p.date("from", yearStart()), p.date("to", ymd(todayWIB()))
				out, err := h.callJSON(ctx, h.TrialBalance, url.Values{"from": {from}, "to": {to}, "includeZero": {p.str("includeZero", "")}})
				if err != nil {
					return nil, err
				}
				m := asMap(out)
				rows := []map[string]any{}
				for _, r := range asRows(m["rows"]) {
					rows = append(rows, map[string]any{"code": strField(r, "code"), "name": strField(r, "name"), "type": strField(r, "type"), "openDebit": toFloat(r["openDebit"]), "openCredit": toFloat(r["openCredit"]),
						"periodDebit": toFloat(r["periodDebit"]), "periodCredit": toFloat(r["periodCredit"]), "endDebit": toFloat(r["endDebit"]), "endCredit": toFloat(r["endCredit"])})
				}
				t := asMap(m["totals"])
				bal := fmtMoney2(toFloat(t["endDebit"])) == fmtMoney2(toFloat(t["endCredit"]))
				notes := []string{}
				if !bal {
					notes = append(notes, "PERHATIAN: total debit dan kredit akhir tidak seimbang — periksa jurnal sebelum laporan diterbitkan.")
				}
				return &biResult{Columns: []biCol{bcol("code", "Kode", "text"), bcol("name", "Akun", "text"), bcol("type", "Tipe", "text"), bcol("openDebit", "Awal D", "money"), bcol("openCredit", "Awal K", "money"), bcol("periodDebit", "Mutasi D", "money"), bcol("periodCredit", "Mutasi K", "money"), bcol("endDebit", "Akhir D", "money"), bcol("endCredit", "Akhir K", "money")},
					Rows: rows, Summary: []biKV{bkv("Total debit akhir", toFloat(t["endDebit"]), "money"), bkv("Total kredit akhir", toFloat(t["endCredit"]), "money"), bkv("Seimbang", map[bool]string{true: "Ya", false: "TIDAK"}[bal], "text")}, Notes: notes}, nil
			}},
		biReport{ID: "fin-income-statement", Title: "Laporan Laba Rugi", Category: "finance", Menus: finMenus, Params: append(fp(), biParam{Key: "costCenterId", Label: "ID cost center (opsional)", Type: "text"}),
			Description: "Pendapatan, harga pokok, beban, laba kotor, laba operasi, dan laba bersih periode.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				from, to := p.date("from", yearStart()), p.date("to", ymd(todayWIB()))
				out, err := h.callJSON(ctx, h.IncomeStatement, url.Values{"from": {from}, "to": {to}, "costCenterId": {p.str("costCenterId", "")}})
				if err != nil {
					return nil, err
				}
				m := asMap(out)
				rows := []map[string]any{}
				secs := asRows(m["sections"])
				flattenSections(secs, &rows)
				var rev float64
				for _, s := range secs {
					if strField(s, "key") == "revenue" {
						rev = toFloat(s["total"])
					}
				}
				rows = append(rows, map[string]any{"section": "Hasil", "name": "Laba kotor", "amount": toFloat(m["grossProfit"]), "bold": true}, map[string]any{"section": "Hasil", "name": "Laba operasi", "amount": toFloat(m["operatingIncome"]), "bold": true}, map[string]any{"section": "Hasil", "name": "Laba (rugi) bersih", "amount": toFloat(m["netIncome"]), "bold": true})
				return &biResult{Columns: stmtColumns(), Rows: rows, Summary: []biKV{bkv("Pendapatan usaha", rev, "money"), bkv("Laba kotor", toFloat(m["grossProfit"]), "money"), bkv("Laba operasi", toFloat(m["operatingIncome"]), "money"), bkv("Laba bersih", toFloat(m["netIncome"]), "money"), bkv("Margin laba bersih", pctOf(toFloat(m["netIncome"]), rev), "pct")}}, nil
			}},
		biReport{ID: "fin-balance-sheet", Title: "Neraca", Category: "finance", Menus: finMenus, Params: []biParam{{Key: "asOf", Label: "Per tanggal", Type: "date"}},
			Description: "Posisi aset, kewajiban, dan ekuitas per tanggal.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				asOf := p.date("asOf", ymd(todayWIB()))
				out, err := h.callJSON(ctx, h.BalanceSheet, url.Values{"asOf": {asOf}})
				if err != nil {
					return nil, err
				}
				m := asMap(out)
				rows := []map[string]any{}
				flattenSections(asRows(m["assets"]), &rows)
				flattenSections(asRows(m["liabilities"]), &rows)
				for _, r := range asRows(m["equityRows"]) {
					rows = append(rows, map[string]any{"section": "Ekuitas", "code": strField(r, "code"), "name": strField(r, "name"), "amount": toFloat(r["amount"])})
				}
				rows = append(rows, map[string]any{"section": "Ekuitas", "name": "Laba ditahan tahun lalu", "amount": toFloat(m["priorEarnings"])}, map[string]any{"section": "Ekuitas", "name": "Laba tahun berjalan", "amount": toFloat(m["currentEarnings"])})
				t := asMap(m["totals"])
				sum := []biKV{}
				keys := make([]string, 0, len(t))
				for k := range t {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					if v, ok := t[k].(float64); ok {
						sum = append(sum, bkv(k, v, "money"))
					}
				}
				return &biResult{Columns: stmtColumns(), Rows: rows, Summary: sum}, nil
			}},
		biReport{ID: "fin-cash-flow", Title: "Laporan Arus Kas", Category: "finance", Menus: finMenus, Params: fp(),
			Description: "Arus kas masuk dan keluar per kategori dari buku kas/bank.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				from, to := p.date("from", defaultFrom()), p.date("to", ymd(todayWIB()))
				out, err := h.callJSON(ctx, h.CashFlowReport, url.Values{"from": {from}, "to": {to}})
				if err != nil {
					return nil, err
				}
				m := asMap(out)
				rows := []map[string]any{}
				for _, r := range asRows(m["rows"]) {
					rows = append(rows, map[string]any{"category": strField(r, "category"), "label": strField(r, "label"), "inflow": toFloat(r["inflow"]), "outflow": toFloat(r["outflow"]), "net": toFloat(r["net"])})
				}
				return &biResult{Columns: []biCol{bcol("category", "Kategori", "text"), bcol("label", "Uraian", "text"), bcol("inflow", "Masuk", "money"), bcol("outflow", "Keluar", "money"), bcol("net", "Neto", "money")},
					Rows: rows, Summary: []biKV{bkv("Saldo awal", toFloat(m["opening"]), "money"), bkv("Kas masuk", toFloat(m["inflow"]), "money"), bkv("Kas keluar", toFloat(m["outflow"]), "money"), bkv("Arus kas neto", toFloat(m["net"]), "money"), bkv("Saldo akhir", toFloat(m["closing"]), "money")}}, nil
			}},
	)
}

/* ----------------------------- penerbitan laporan ----------------------------- */

func reportPeriodMonths(rep *biReport, p biParams) []string {
	if rep.ID == "fin-balance-sheet" {
		return monthsBetween(p.date("asOf", ymd(todayWIB())), p.date("asOf", ymd(todayWIB())))
	}
	return monthsBetween(p.date("from", yearStart()), p.date("to", ymd(todayWIB())))
}

func (h *Handler) unclosedMonths(ctx context.Context, rep *biReport, p biParams) ([]string, error) {
	closed, err := h.closedPeriods(ctx)
	if err != nil {
		return nil, err
	}
	var open []string
	for _, m := range reportPeriodMonths(rep, p) {
		if !closed[m] {
			open = append(open, m)
		}
	}
	return open, nil
}

// ListPublished: GET /api/bi/published
func (h *Handler) ListPublished(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colBiPublished)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, d := range list {
		delete(d, "resultJson")
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

// GetPublished: GET /api/bi/published/{id} — termasuk isi laporan (snapshot).
func (h *Handler) GetPublished(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colBiPublished, "laporan tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	var res any
	if err := json.Unmarshal([]byte(strField(d, "resultJson")), &res); err == nil {
		d["result"] = res
	}
	delete(d, "resultJson")
	writeJSON(w, http.StatusOK, d)
}

// CreatePublished: POST /api/bi/published {reportId, params} — membuat snapshot laporan keuangan (draft). Nomor FR-YYYYMM-0001.
func (h *Handler) CreatePublished(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ReportID string            `json:"reportId"`
		Params   map[string]string `json:"params"`
		Note     string            `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rep := biFind(in.ReportID)
	if rep == nil || rep.Category != "finance" {
		writeError(w, http.StatusBadRequest, "hanya laporan keuangan yang dapat diterbitkan")
		return
	}
	u := middleware.FromContext(r.Context())
	if !h.reportAllowed(r.Context(), u, rep) {
		writeError(w, http.StatusForbidden, "akses ditolak")
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "catatan maksimal 500 karakter")
		return
	}
	p := withPeriod(biParams(in.Params))
	res, err := h.runReport(r.Context(), rep, p)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	js, err := json.Marshal(res)
	if err != nil || len(js) > 900_000 {
		writeError(w, http.StatusBadRequest, "laporan terlalu besar untuk diterbitkan sebagai snapshot")
		return
	}
	open, err := h.unclosedMonths(r.Context(), rep, p)
	if err != nil {
		serverError(w, err)
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	label := firstNonEmpty(p.str("from", "")+" s.d. "+p.str("to", ""), "per "+p.str("asOf", ymd(todayWIB())))
	if p.str("from", "") == "" {
		label = "per " + p.str("asOf", ymd(todayWIB()))
	}
	now := time.Now()
	d := map[string]any{
		"reportId": rep.ID, "name": rep.Title + " " + label, "title": rep.Title, "periodLabel": label, "params": res.Params, "resultJson": string(js), "unclosedMonths": open,
		"status": "draft", "reviewNotes": []any{}, "note": in.Note, "history": []any{histEntry(u, name, "create", "", "draft", "")},
		"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name,
	}
	period := strings.ReplaceAll(periodOf(ymd(todayWIB())), "-", "")
	ref, _, err := h.createNumbered(r.Context(), colBiPublished, "fr_"+period, "FR", period, "reportNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	snap, err := ref.Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	out := snapToMap(snap)
	delete(out, "resultJson")
	writeJSON(w, http.StatusCreated, out)
}

// ReviewPublished: POST /api/bi/published/{id}/review {note} — catatan tinjauan Finance (saldo, perbandingan, transaksi tidak wajar).
func (h *Handler) ReviewPublished(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Note string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.Note == "" || len(in.Note) > 1000 {
		writeError(w, http.StatusBadRequest, "catatan tinjauan wajib (maks 1000 karakter)")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colBiPublished, "laporan tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "catatan hanya pada laporan draft/perlu revisi")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	notes := append(anyList(d["reviewNotes"]), map[string]any{"at": time.Now(), "by": name, "note": in.Note})
	if _, err := ref.Update(r.Context(), []firestore.Update{{Path: "reviewNotes", Value: toAnyList(notes)}, {Path: "updatedAt", Value: time.Now()}}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitPublished: POST /api/bi/published/{id}/submit — periode harus sudah ditutup (direkonsiliasi); lalu approval.
func (h *Handler) SubmitPublished(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colBiPublished, "laporan tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" && st != "rejected" {
		writeError(w, http.StatusConflict, "laporan berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	rep := biFind(strField(d, "reportId"))
	if rep == nil {
		writeError(w, http.StatusConflict, "definisi laporan tidak ditemukan")
		return
	}
	pm := biParams{}
	for k, v := range asMap(d["params"]) {
		if s, ok := v.(string); ok {
			pm[k] = s
		}
	}
	open, err := h.unclosedMonths(r.Context(), rep, pm)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(open) > 0 {
		writeError(w, http.StatusConflict, "periode berikut belum ditutup/direkonsiliasi: "+strings.Join(open, ", ")+" — tutup periode di Finance lebih dulu, lalu buat snapshot baru")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups, err := h.beginApproval(r.Context(), dtBIReport, d, u, name, 0, "")
	if err != nil {
		serverError(w, err)
		return
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "laporan tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelPublished: POST /api/bi/published/{id}/cancel {note}
func (h *Handler) CancelPublished(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colBiPublished, "laporan tidak ditemukan", []string{"draft", "revision", "rejected", "pending_approval"}, "cancelled", "cancel", true, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeletePublished: DELETE /api/bi/published/{id} — draft/dibatalkan.
func (h *Handler) DeletePublished(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colBiPublished, "laporan tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "cancelled" {
		writeError(w, http.StatusConflict, "hanya snapshot draft/dibatalkan yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
