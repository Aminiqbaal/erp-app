package handlers

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 10.6 Budget vs Actual Analysis. Anggaran yang disetujui dibandingkan dengan realisasi dari transaksi tercatat:
//  - bva-gl: anggaran akun/cost center (modul Finance) vs saldo General Ledger;
//  - bva-project: anggaran proyek (BAC) vs aktual + komitmen + forecast;
//  - bva-sales: target penjualan vs penjualan bersih.
// Selisih di luar toleransi ditandai; pemilik anggaran menjelaskan penyebab, manajemen menetapkan tindakan korektif / permintaan revisi (bi_variance).

func (h *Handler) varianceIndex(ctx context.Context, source string) (map[string]map[string]any, error) {
	list, err := h.docsWhere(ctx, colBiVariance, "source", source)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	for _, d := range list {
		out[strField(d, "key")] = d
	}
	return out, nil
}

func varCols() []biCol {
	return []biCol{bcol("explanation", "Penjelasan pemilik", "text"), bcol("actionState", "Tindak lanjut", "text")}
}

func varianceFields(idx map[string]map[string]any, key string, row map[string]any) {
	row["key"] = key
	row["explanation"], row["actionState"] = "", ""
	if v := idx[key]; v != nil {
		row["explanation"] = strField(v, "explanation")
		switch {
		case strField(v, "status") == "closed":
			row["actionState"] = "Selesai"
		case v["revisionRequested"] == true:
			row["actionState"] = "Revisi diajukan"
		case strField(v, "action") != "":
			row["actionState"] = "Tindakan: " + strField(v, "action")
		case strField(v, "explanation") != "":
			row["actionState"] = "Dijelaskan"
		}
	}
}

func init() {
	yearOpts := func() []biOpt {
		y := todayWIB().Year()
		return []biOpt{{fmt.Sprint(y), fmt.Sprint(y)}, {fmt.Sprint(y - 1), fmt.Sprint(y - 1)}, {fmt.Sprint(y - 2), fmt.Sprint(y - 2)}}
	}
	biReports = append(biReports,
		biReport{ID: "bva-gl", Title: "Budget vs Actual — Anggaran Keuangan (GL)", Category: "budget", Menus: []string{"fin-budget", "fin-gl"},
			Description: "Anggaran akun/cost center yang disetujui vs realisasi General Ledger sampai bulan terpilih, dengan tanda selisih di luar toleransi.",
			Params: []biParam{{Key: "year", Label: "Tahun", Type: "select", Options: yearOpts(), Default: fmt.Sprint(todayWIB().Year())},
				{Key: "month", Label: "s.d. bulan", Type: "number", Default: fmt.Sprint(int(todayWIB().Month()))}},
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				s, err := h.loadBiSettings(ctx)
				if err != nil {
					return nil, err
				}
				year, month := p.str("year", fmt.Sprint(todayWIB().Year())), p.str("month", fmt.Sprint(int(todayWIB().Month())))
				out, err := h.callJSON(ctx, h.BudgetVsActual, url.Values{"year": {year}, "month": {month}})
				if err != nil {
					return nil, err
				}
				m := asMap(out)
				idx, err := h.varianceIndex(ctx, "bva-gl")
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				flagged := 0
				for _, r := range asRows(m["rows"]) {
					bud, act := toFloat(r["budgetYTD"]), toFloat(r["actualYTD"])
					v := act - bud
					pct := pctOf(v, bud)
					fav := r["favorable"] == true
					over := bud > 0 && !fav && math.Abs(pct) > s.VariancePct
					flag := ""
					if over {
						flag = "Melewati toleransi"
						flagged++
					}
					row := map[string]any{"costCenter": strField(r, "costCenterName"), "account": strField(r, "accountCode") + " " + strField(r, "accountName"), "type": strField(r, "type"),
						"budget": bud, "actual": act, "variance": fmtMoney2(v), "variancePct": pct, "utilizationPct": toFloat(r["utilizationPct"]), "flag": flag}
					varianceFields(idx, "gl|"+year+"-"+month+"|"+strField(r, "costCenterId")+"|"+strField(r, "accountCode"), row)
					rows = append(rows, row)
				}
				sort.SliceStable(rows, func(i, j int) bool {
					if (rows[i]["flag"] != "") != (rows[j]["flag"] != "") {
						return rows[i]["flag"] != ""
					}
					return math.Abs(toFloat(rows[i]["variancePct"])) > math.Abs(toFloat(rows[j]["variancePct"]))
				})
				sm := asMap(m["summary"])
				return &biResult{Columns: append([]biCol{bcol("costCenter", "Cost center", "text"), bcol("account", "Akun", "text"), bcol("type", "Tipe", "text"), bcol("budget", "Anggaran s.d. bulan", "money"), bcol("actual", "Realisasi", "money"), bcol("variance", "Selisih", "money"),
					bcol("variancePct", "Selisih %", "pct"), bcol("utilizationPct", "Serapan %", "pct"), bcol("flag", "Status", "text")}, varCols()...),
					Rows: rows, Summary: []biKV{bkv("Anggaran pendapatan", toFloat(sm["revenueBudget"]), "money"), bkv("Realisasi pendapatan", toFloat(sm["revenueActual"]), "money"), bkv("Anggaran beban", toFloat(sm["expenseBudget"]), "money"), bkv("Realisasi beban", toFloat(sm["expenseActual"]), "money"),
						bkv("Baris melewati toleransi", flagged, "int")}, Notes: []string{fmt.Sprintf("Toleransi selisih tidak menguntungkan: %.0f%%. Anggaran yang dipakai adalah versi yang telah disetujui di modul Finance.", s.VariancePct)}}, nil
			}},
		biReport{ID: "bva-project", Title: "Budget vs Actual — Anggaran Proyek", Category: "budget", Menus: []string{"pm-budget", "pm-costs", "pm-profit"},
			Description: "Anggaran proyek disetujui (BAC) vs biaya aktual, komitmen, dan forecast akhir (EAC).",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				s, err := h.loadBiSettings(ctx)
				if err != nil {
					return nil, err
				}
				ps, err := h.loadPmSettings(ctx)
				if err != nil {
					return nil, err
				}
				list, err := h.listDocs(ctx, colPmProjects)
				if err != nil {
					return nil, err
				}
				idx, err := h.varianceIndex(ctx, "bva-project")
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				var tb, ta, tc, te float64
				flagged := 0
				for _, pr := range list {
					if !inStrs([]string{"active", "completed"}, strField(pr, "status")) {
						continue
					}
					c, err := h.pmCompute(ctx, pr, ps)
					if err != nil {
						return nil, err
					}
					if c.BAC <= 0 {
						continue
					}
					v := c.EAC - c.BAC
					pct := pctOf(v, c.BAC)
					flag := ""
					if pct > s.VariancePct || c.Actual+c.Committed > c.BAC {
						flag = "Melewati toleransi"
						flagged++
					}
					tb, ta, tc, te = tb+c.BAC, ta+c.Actual, tc+c.Committed, te+c.EAC
					row := map[string]any{"project": strField(pr, "projectNumber") + " " + strField(pr, "name"), "budget": c.BAC, "actual": c.Actual, "committed": c.Committed, "eac": c.EAC,
						"variance": fmtMoney2(v), "variancePct": pct, "usedPct": pctOf(c.Actual+c.Committed, c.BAC), "progress": c.Progress, "flag": flag}
					varianceFields(idx, "pm|"+strField(pr, "id"), row)
					rows = append(rows, row)
				}
				sort.SliceStable(rows, func(i, j int) bool { return toFloat(rows[i]["variancePct"]) > toFloat(rows[j]["variancePct"]) })
				return &biResult{Columns: append([]biCol{bcol("project", "Proyek", "text"), bcol("budget", "Anggaran (BAC)", "money"), bcol("actual", "Aktual", "money"), bcol("committed", "Komitmen", "money"), bcol("eac", "Forecast (EAC)", "money"),
					bcol("variance", "EAC − BAC", "money"), bcol("variancePct", "Selisih %", "pct"), bcol("usedPct", "Terpakai %", "pct"), bcol("progress", "Progres", "pct"), bcol("flag", "Status", "text")}, varCols()...),
					Rows: rows, Summary: []biKV{bkv("Total anggaran", fmtMoney2(tb), "money"), bkv("Total aktual", fmtMoney2(ta), "money"), bkv("Total komitmen", fmtMoney2(tc), "money"), bkv("Total forecast", fmtMoney2(te), "money"), bkv("Proyek melewati toleransi", flagged, "int")}}, nil
			}},
		biReport{ID: "bva-sales", Title: "Target vs Realisasi Penjualan", Category: "budget", Menus: []string{"sd-reports"},
			Description: "Target penjualan bulanan (penjualan bersih) vs realisasi invoice dikurangi credit note.",
			Params:      []biParam{{Key: "year", Label: "Tahun", Type: "select", Options: yearOpts(), Default: fmt.Sprint(todayWIB().Year())}},
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				s, err := h.loadBiSettings(ctx)
				if err != nil {
					return nil, err
				}
				year := p.str("year", fmt.Sprint(todayWIB().Year()))
				targets, err := h.listDocs(ctx, colSalesTargets)
				if err != nil {
					return nil, err
				}
				idx, err := h.varianceIndex(ctx, "bva-sales")
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				var tt, ta float64
				flagged := 0
				today := ymd(todayWIB())
				for mth := 1; mth <= 12; mth++ {
					per := fmt.Sprintf("%s-%02d", year, mth)
					var tg float64
					for _, t := range targets {
						if strField(t, "period") == per && strField(t, "scope") == "all" && strField(t, "metric") == "net_sales" {
							tg += toFloat(t["amount"])
						}
					}
					from := per + "-01"
					if from > today {
						break
					}
					ft, _ := parseDay(from)
					to := ymd(ft.AddDate(0, 1, -1))
					act, _, err := h.netRevenue(ctx, from, to, false)
					if err != nil {
						return nil, err
					}
					if tg == 0 && act == 0 {
						continue
					}
					v := act - tg
					pct := pctOf(v, tg)
					flag := ""
					if tg > 0 && v < 0 && math.Abs(pct) > s.VariancePct {
						flag = "Melewati toleransi"
						flagged++
					}
					tt, ta = tt+tg, ta+act
					row := map[string]any{"period": per, "target": tg, "actual": act, "variance": fmtMoney2(v), "variancePct": pct, "achievementPct": pctOf(act, tg), "flag": flag}
					varianceFields(idx, "sales|"+per, row)
					rows = append(rows, row)
				}
				return &biResult{Columns: append([]biCol{bcol("period", "Bulan", "text"), bcol("target", "Target", "money"), bcol("actual", "Realisasi", "money"), bcol("variance", "Selisih", "money"), bcol("variancePct", "Selisih %", "pct"), bcol("achievementPct", "Pencapaian %", "pct"), bcol("flag", "Status", "text")}, varCols()...),
					Rows: rows, Summary: []biKV{bkv("Total target", fmtMoney2(tt), "money"), bkv("Total realisasi", fmtMoney2(ta), "money"), bkv("Pencapaian", pctOf(ta, tt), "pct"), bkv("Bulan melewati toleransi", flagged, "int")},
					Chart: &biChart{Type: "bar", XKey: "period", Series: []biCol{bcol("target", "Target", "money"), bcol("actual", "Realisasi", "money")}, Limit: 12}}, nil
			}},
	)
}

/* ---------------------- penjelasan selisih & tindakan korektif ---------------------- */

// ListVariance: GET /api/bi/variance?source=
func (h *Handler) ListVariance(w http.ResponseWriter, r *http.Request) {
	src := r.URL.Query().Get("source")
	list, err := h.listDocs(r.Context(), colBiVariance)
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		if src == "" || strField(d, "source") == src {
			out = append(out, d)
		}
	}
	sortByTimeDesc(out, "updatedAt")
	writeJSON(w, http.StatusOK, out)
}

// SaveVariance: POST /api/bi/variance — upsert per (source,key). Pemilik anggaran mengisi penjelasan; tindakan, permintaan revisi, dan penutupan oleh Manager/Admin.
func (h *Handler) SaveVariance(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source            string  `json:"source"`
		Key               string  `json:"key"`
		Label             string  `json:"label"`
		Variance          float64 `json:"variance"`
		Explanation       string  `json:"explanation"`
		Action            string  `json:"action"`
		ActionOwner       string  `json:"actionOwner"`
		DueDate           string  `json:"dueDate"`
		RevisionRequested bool    `json:"revisionRequested"`
		RevisionNote      string  `json:"revisionNote"`
		Close             bool    `json:"close"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Source, in.Key, in.Label, in.Explanation, in.Action, in.ActionOwner, in.DueDate, in.RevisionNote = t(in.Source), t(in.Key), t(in.Label), t(in.Explanation), t(in.Action), t(in.ActionOwner), t(in.DueDate), t(in.RevisionNote)
	switch {
	case !inStrs([]string{"bva-gl", "bva-project", "bva-sales"}, in.Source) || in.Key == "" || len(in.Key) > 300:
		writeError(w, http.StatusBadRequest, "sumber dan kunci baris wajib")
		return
	case len(in.Explanation) > 2000 || len(in.Action) > 1000 || len(in.ActionOwner) > 100 || len(in.RevisionNote) > 1000 || len(in.Label) > 300:
		writeError(w, http.StatusBadRequest, "isian terlalu panjang")
		return
	case in.DueDate != "" && !okDate(in.DueDate):
		writeError(w, http.StatusBadRequest, "tenggat harus berformat YYYY-MM-DD")
		return
	case in.RevisionRequested && in.RevisionNote == "":
		writeError(w, http.StatusBadRequest, "alasan permintaan revisi anggaran wajib diisi")
		return
	}
	u := middleware.FromContext(r.Context())
	if (in.Action != "" || in.RevisionRequested || in.Close) && !isMgrUp(u) {
		writeError(w, http.StatusForbidden, "tindakan korektif, permintaan revisi, dan penutupan ditetapkan oleh Manager/Admin")
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	existing, err := h.docsWhere(r.Context(), colBiVariance, "key", in.Key)
	if err != nil {
		serverError(w, err)
		return
	}
	var cur map[string]any
	for _, e := range existing {
		if strField(e, "source") == in.Source {
			cur = e
		}
	}
	now := time.Now()
	status := "explained"
	switch {
	case in.Close:
		status = "closed"
	case in.RevisionRequested:
		status = "revision"
	case in.Action != "":
		status = "action_set"
	case in.Explanation == "":
		status = "open"
	}
	if cur == nil {
		d := map[string]any{"source": in.Source, "key": in.Key, "label": in.Label, "variance": in.Variance, "explanation": in.Explanation, "explainedBy": name, "action": in.Action, "actionOwner": in.ActionOwner, "dueDate": in.DueDate,
			"revisionRequested": in.RevisionRequested, "revisionNote": in.RevisionNote, "status": status, "createdAt": now, "updatedAt": now, "createdByName": name}
		ref, _, err := h.FS.Collection(colBiVariance).Add(r.Context(), d)
		if err != nil {
			serverError(w, err)
			return
		}
		h.writeDoc(w, r, ref, http.StatusCreated)
		return
	}
	ref := h.FS.Collection(colBiVariance).Doc(strField(cur, "id"))
	ups := []firestore.Update{{Path: "status", Value: status}, {Path: "updatedAt", Value: now}}
	if in.Explanation != "" {
		ups = append(ups, firestore.Update{Path: "explanation", Value: in.Explanation}, firestore.Update{Path: "explainedBy", Value: name})
	}
	if in.Action != "" || in.RevisionRequested || in.Close {
		ups = append(ups, firestore.Update{Path: "action", Value: in.Action}, firestore.Update{Path: "actionOwner", Value: in.ActionOwner}, firestore.Update{Path: "dueDate", Value: in.DueDate},
			firestore.Update{Path: "revisionRequested", Value: in.RevisionRequested}, firestore.Update{Path: "revisionNote", Value: in.RevisionNote}, firestore.Update{Path: "decidedBy", Value: name})
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
