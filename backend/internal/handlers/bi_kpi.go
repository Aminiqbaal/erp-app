package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 10.1 Dashboard KPI. Definisi KPI (bi_kpis) menunjuk satu metrik bawaan (registry di bawah) yang dihitung dari data modul sumber,
// dibandingkan dengan target dan periode sebelumnya, dilengkapi drill-down transaksi pembentuk nilai dan tindak lanjut (bi_actions).

type kpiOut struct {
	Value   float64
	HasData bool
	Drill   *biResult
	Note    string
}

type kpiMetric struct {
	Key, Label, Category, Unit, Direction, Definition string
	Run                                               func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error)
}

var kpiMetrics = map[string]*kpiMetric{}
var kpiOrder []string

func regKpi(m *kpiMetric) {
	kpiMetrics[m.Key] = m
	kpiOrder = append(kpiOrder, m.Key)
}

func drillOf(cols []biCol, rows []map[string]any) *biResult {
	return &biResult{Columns: cols, Rows: rows, Summary: []biKV{}, Notes: []string{}}
}

// netRevenue: invoice penjualan terbit (subtotal) dikurangi credit note terbit pada rentang tanggal.
func (h *Handler) netRevenue(ctx context.Context, from, to string, withRows bool) (float64, []map[string]any, error) {
	invs, err := h.listDocs(ctx, colARInvoices)
	if err != nil {
		return 0, nil, err
	}
	cns, err := h.listDocs(ctx, colCreditNotes)
	if err != nil {
		return 0, nil, err
	}
	var sum float64
	var rows []map[string]any
	for _, i := range invs {
		if st := strField(i, "status"); st == "draft" || st == "cancelled" {
			continue
		}
		if d := strField(i, "invoiceDate"); d >= from && d <= to {
			sum += toFloat(i["subtotal"])
			if withRows {
				rows = append(rows, map[string]any{"doc": strField(i, "invoiceNumber"), "date": d, "party": strField(i, "customerName"), "amount": toFloat(i["subtotal"])})
			}
		}
	}
	for _, c := range cns {
		if strField(c, "status") != "issued" {
			continue
		}
		if d := strField(c, "date"); d >= from && d <= to {
			sum -= toFloat(c["subtotal"])
			if withRows {
				rows = append(rows, map[string]any{"doc": strField(c, "cnNumber"), "date": d, "party": strField(c, "customerName"), "amount": -toFloat(c["subtotal"])})
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return strField(rows[i], "date") > strField(rows[j], "date") })
	return fmtMoney2(sum), rows, nil
}

var docCols = []biCol{bcol("doc", "Dokumen", "text"), bcol("date", "Tanggal", "date"), bcol("party", "Pihak", "text"), bcol("amount", "Nilai", "money")}

func init() {
	regKpi(&kpiMetric{Key: "fin_net_margin", Label: "Margin laba bersih", Category: "finance", Unit: "pct", Direction: "higher", Definition: "Laba bersih ÷ pendapatan usaha pada periode (General Ledger).",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			out, err := h.callJSON(ctx, h.IncomeStatement, url.Values{"from": {from}, "to": {to}})
			if err != nil {
				return nil, err
			}
			m := asMap(out)
			secs := asRows(m["sections"])
			var rev float64
			for _, s := range secs {
				if strField(s, "key") == "revenue" {
					rev = toFloat(s["total"])
				}
			}
			rows := []map[string]any{}
			flattenSections(secs, &rows)
			rows = append(rows, map[string]any{"section": "Hasil", "name": "Laba bersih", "amount": toFloat(m["netIncome"])})
			return &kpiOut{Value: pctOf(toFloat(m["netIncome"]), rev), HasData: rev > 0, Drill: drillOf(stmtColumns(), rows)}, nil
		}})
	regKpi(&kpiMetric{Key: "fin_net_cash_flow", Label: "Arus kas neto", Category: "finance", Unit: "money", Direction: "higher", Definition: "Kas masuk dikurangi kas keluar pada periode (buku kas/bank).",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			out, err := h.callJSON(ctx, h.CashFlowReport, url.Values{"from": {from}, "to": {to}})
			if err != nil {
				return nil, err
			}
			m := asMap(out)
			rows := []map[string]any{}
			for _, r := range asRows(m["rows"]) {
				rows = append(rows, map[string]any{"category": strField(r, "category"), "label": strField(r, "label"), "inflow": toFloat(r["inflow"]), "outflow": toFloat(r["outflow"]), "net": toFloat(r["net"])})
			}
			return &kpiOut{Value: toFloat(m["net"]), HasData: len(rows) > 0, Drill: drillOf([]biCol{bcol("category", "Kategori", "text"), bcol("label", "Uraian", "text"), bcol("inflow", "Masuk", "money"), bcol("outflow", "Keluar", "money"), bcol("net", "Neto", "money")}, rows)}, nil
		}})
	arOver := func(h *Handler, ctx context.Context, to string, pct bool) (*kpiOut, error) {
		list, err := h.listDocs(ctx, colARInvoices)
		if err != nil {
			return nil, err
		}
		var over, all float64
		rows := []map[string]any{}
		for _, i := range list {
			if st := strField(i, "status"); st != "issued" && st != "partial" {
				continue
			}
			o := toFloat(i["outstanding"])
			all += o
			if dd := strField(i, "dueDate"); dd != "" && dd < to && o > 0 {
				over += o
				rows = append(rows, map[string]any{"doc": strField(i, "invoiceNumber"), "date": dd, "party": strField(i, "customerName"), "amount": o})
			}
		}
		rowsSortDesc(rows, "amount")
		v := over
		if pct {
			v = pctOf(over, all)
		}
		return &kpiOut{Value: fmtMoney2(v), HasData: all > 0 || !pct, Drill: drillOf([]biCol{bcol("doc", "Invoice", "text"), bcol("date", "Jatuh tempo", "date"), bcol("party", "Customer", "text"), bcol("amount", "Sisa piutang jatuh tempo", "money")}, rows)}, nil
	}
	regKpi(&kpiMetric{Key: "fin_ar_overdue", Label: "Piutang jatuh tempo", Category: "finance", Unit: "money", Direction: "lower", Definition: "Sisa piutang invoice yang lewat jatuh tempo per akhir periode.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			return arOver(h, ctx, to, false)
		}})
	regKpi(&kpiMetric{Key: "fin_ar_overdue_pct", Label: "Porsi piutang jatuh tempo", Category: "finance", Unit: "pct", Direction: "lower", Definition: "Piutang jatuh tempo ÷ total piutang berjalan per akhir periode.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			return arOver(h, ctx, to, true)
		}})

	regKpi(&kpiMetric{Key: "sales_revenue", Label: "Penjualan bersih", Category: "sales", Unit: "money", Direction: "higher", Definition: "Subtotal invoice terbit dikurangi credit note terbit (tanpa pajak).",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			v, rows, err := h.netRevenue(ctx, from, to, true)
			if err != nil {
				return nil, err
			}
			return &kpiOut{Value: v, HasData: len(rows) > 0, Drill: drillOf(docCols, rows)}, nil
		}})
	regKpi(&kpiMetric{Key: "sales_achievement", Label: "Pencapaian target penjualan", Category: "sales", Unit: "pct", Direction: "higher", Definition: "Penjualan bersih ÷ total target penjualan bulanan (metrik penjualan bersih) pada periode.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			v, rows, err := h.netRevenue(ctx, from, to, true)
			if err != nil {
				return nil, err
			}
			targets, err := h.listDocs(ctx, colSalesTargets)
			if err != nil {
				return nil, err
			}
			var tg float64
			fm, tm := ymKey(from), ymKey(to)
			for _, t := range targets {
				if per := strField(t, "period"); strField(t, "scope") == "all" && strField(t, "metric") == "net_sales" && per >= fm && per <= tm {
					tg += toFloat(t["amount"])
				}
			}
			return &kpiOut{Value: pctOf(v, tg), HasData: tg > 0, Drill: drillOf(docCols, rows), Note: fmt.Sprintf("Target periode %.0f", tg)}, nil
		}})
	regKpi(&kpiMetric{Key: "sales_growth", Label: "Pertumbuhan penjualan", Category: "sales", Unit: "pct", Direction: "higher", Definition: "Perubahan penjualan bersih dibanding periode sebelumnya yang sama panjang.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			cur, rows, err := h.netRevenue(ctx, from, to, true)
			if err != nil {
				return nil, err
			}
			pf, pt := prevRange(from, to)
			prev, _, err := h.netRevenue(ctx, pf, pt, false)
			if err != nil {
				return nil, err
			}
			return &kpiOut{Value: pctOf(cur-prev, prev), HasData: prev > 0, Drill: drillOf(docCols, rows), Note: fmt.Sprintf("Periode lalu (%s s.d. %s): %.0f", pf, pt, prev)}, nil
		}})

	regKpi(&kpiMetric{Key: "proc_otd", Label: "Ketepatan waktu pengiriman supplier", Category: "procurement", Unit: "pct", Direction: "higher", Definition: "Penerimaan barang pada/sebelum tanggal harapan PO ÷ seluruh penerimaan pada periode.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			grs, err := h.listDocs(ctx, colGR)
			if err != nil {
				return nil, err
			}
			pos, err := h.idMap(ctx, colPO)
			if err != nil {
				return nil, err
			}
			var n, ok float64
			rows := []map[string]any{}
			for _, g := range grs {
				d := strField(g, "receiptDate")
				po := pos[strField(g, "poId")]
				if d < from || d > to || po == nil || strField(po, "expectedDate") == "" {
					continue
				}
				n++
				late := d > strField(po, "expectedDate")
				if !late {
					ok++
				}
				rows = append(rows, map[string]any{"doc": strField(po, "poNumber"), "date": d, "party": strField(po, "supplierName"), "expected": strField(po, "expectedDate"), "late": map[bool]string{true: "Terlambat", false: "Tepat waktu"}[late]})
			}
			return &kpiOut{Value: pctOf(ok, n), HasData: n > 0, Drill: drillOf([]biCol{bcol("doc", "PO", "text"), bcol("date", "Tgl terima", "date"), bcol("party", "Supplier", "text"), bcol("expected", "Tgl harapan", "date"), bcol("late", "Hasil", "text")}, rows)}, nil
		}})
	regKpi(&kpiMetric{Key: "proc_cost_variance", Label: "Selisih biaya pembelian", Category: "procurement", Unit: "pct", Direction: "lower", Definition: "|Nilai tertagih − nilai PO| ÷ nilai PO untuk PO periode tersebut yang sudah ditagih.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			pos, err := h.listDocs(ctx, colPO)
			if err != nil {
				return nil, err
			}
			var tot, inv float64
			rows := []map[string]any{}
			for _, po := range pos {
				d := strField(po, "orderDate")
				if d < from || d > to || toFloat(po["invoicedTotal"]) <= 0 {
					continue
				}
				tot += toFloat(po["total"])
				inv += toFloat(po["invoicedTotal"])
				rows = append(rows, map[string]any{"doc": strField(po, "poNumber"), "date": d, "party": strField(po, "supplierName"), "po": toFloat(po["total"]), "invoiced": toFloat(po["invoicedTotal"]), "variance": toFloat(po["invoicedTotal"]) - toFloat(po["total"])})
			}
			return &kpiOut{Value: math.Abs(pctOf(inv-tot, tot)), HasData: tot > 0, Drill: drillOf([]biCol{bcol("doc", "PO", "text"), bcol("date", "Tgl PO", "date"), bcol("party", "Supplier", "text"), bcol("po", "Nilai PO", "money"), bcol("invoiced", "Ditagih", "money"), bcol("variance", "Selisih", "money")}, rows)}, nil
		}})

	regKpi(&kpiMetric{Key: "inv_turnover", Label: "Perputaran persediaan", Category: "inventory", Unit: "num", Direction: "higher", Definition: "Harga pokok keluar ÷ rata-rata nilai persediaan (FIFO) pada periode (tidak disetahunkan).",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			mv, err := h.movesByProduct(ctx)
			if err != nil {
				return nil, err
			}
			prods, err := h.idMap(ctx, "products")
			if err != nil {
				return nil, err
			}
			var cogs, avg float64
			rows := []map[string]any{}
			for pid, ms := range mv {
				st := biReplay(ms, from, to)
				a := (st.OpenVal + st.CloseVal) / 2
				cogs += st.OutVal
				avg += a
				if st.OutVal > 0 {
					rows = append(rows, map[string]any{"sku": strField(prods[pid], "sku"), "name": strField(prods[pid], "name"), "cogs": fmtMoney2(st.OutVal), "avg": fmtMoney2(a)})
				}
			}
			rowsSortDesc(rows, "cogs")
			return &kpiOut{Value: fmtMoney2(cogs / math.Max(avg, 1e-9)), HasData: avg > 0, Drill: drillOf([]biCol{bcol("sku", "SKU", "text"), bcol("name", "Produk", "text"), bcol("cogs", "Harga pokok keluar", "money"), bcol("avg", "Rata-rata persediaan", "money")}, rows)}, nil
		}})
	regKpi(&kpiMetric{Key: "inv_stockout_rate", Label: "Tingkat stockout", Category: "inventory", Unit: "pct", Direction: "lower", Definition: "Produk berstok habis (≤ 0) ÷ produk yang ada pengeluaran dalam 90 hari terakhir sampai akhir periode.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			mv, err := h.movesByProduct(ctx)
			if err != nil {
				return nil, err
			}
			prods, err := h.idMap(ctx, "products")
			if err != nil {
				return nil, err
			}
			var act, out float64
			rows := []map[string]any{}
			for pid, ms := range mv {
				st := biReplay(ms, addDays(to, -89), to)
				if st.OutQty <= 0 || prods[pid] == nil {
					continue
				}
				act++
				if st.CloseQty <= 0 {
					out++
					rows = append(rows, map[string]any{"sku": strField(prods[pid], "sku"), "name": strField(prods[pid], "name"), "outQty": st.OutQty, "stock": st.CloseQty})
				}
			}
			return &kpiOut{Value: pctOf(out, act), HasData: act > 0, Drill: drillOf([]biCol{bcol("sku", "SKU", "text"), bcol("name", "Produk", "text"), bcol("outQty", "Keluar 90 hr", "num"), bcol("stock", "Stok", "num")}, rows)}, nil
		}})
	regKpi(&kpiMetric{Key: "inv_accuracy", Label: "Akurasi stok (stock count)", Category: "inventory", Unit: "pct", Direction: "higher", Definition: "100% − Σ|selisih hitung| ÷ Σ qty sistem pada stock count terposting dalam periode.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			cs, err := h.listDocs(ctx, colCounts)
			if err != nil {
				return nil, err
			}
			var sys, diff float64
			rows := []map[string]any{}
			for _, c := range cs {
				if strField(c, "status") != "posted" && c["posted"] != true {
					continue
				}
				d := firstNonEmpty(dateOf(c, "countDate"), dateOf(c, "postedAt"), dateOf(c, "createdAt"))
				if d < from || d > to {
					continue
				}
				lines := anyList(c["lines"])
				if len(lines) == 0 {
					lines = anyList(c["items"])
				}
				var s, df float64
				for _, l := range lines {
					s += math.Abs(toFloat(l["systemQty"]))
					df += math.Abs(toFloat(l["variance"]))
				}
				sys += s
				diff += df
				rows = append(rows, map[string]any{"doc": firstNonEmpty(strField(c, "countNumber"), strField(c, "number"), strField(c, "id")), "date": d, "system": s, "variance": df})
			}
			return &kpiOut{Value: fmtMoney2(100 - pctOf(diff, sys)), HasData: sys > 0, Drill: drillOf([]biCol{bcol("doc", "Dokumen", "text"), bcol("date", "Tanggal", "date"), bcol("system", "Qty sistem", "num"), bcol("variance", "Σ|selisih|", "num")}, rows)}, nil
		}})

	regKpi(&kpiMetric{Key: "log_otd", Label: "Ketepatan waktu pengiriman (logistik)", Category: "logistics", Unit: "pct", Direction: "higher", Definition: "Pengiriman tiba pada/sebelum tanggal dibutuhkan (atau ETA) ÷ seluruh pengiriman diterima pada periode.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			list, err := h.listDocs(ctx, colShipments)
			if err != nil {
				return nil, err
			}
			var n, ok float64
			rows := []map[string]any{}
			for _, s := range list {
				d := strField(s, "deliveredDate")
				due := firstNonEmpty(strField(s, "requiredDate"), strField(s, "eta"))
				if strField(s, "status") != "delivered" || d < from || d > to || due == "" {
					continue
				}
				n++
				if d <= due {
					ok++
				}
				rows = append(rows, map[string]any{"doc": firstNonEmpty(strField(s, "shipmentNumber"), strField(s, "number")), "date": d, "due": due, "result": map[bool]string{true: "Tepat waktu", false: "Terlambat"}[d <= due]})
			}
			return &kpiOut{Value: pctOf(ok, n), HasData: n > 0, Drill: drillOf([]biCol{bcol("doc", "Pengiriman", "text"), bcol("date", "Tgl diterima", "date"), bcol("due", "Tgl dibutuhkan", "date"), bcol("result", "Hasil", "text")}, rows)}, nil
		}})
	regKpi(&kpiMetric{Key: "log_cost_per_shipment", Label: "Biaya transportasi per pengiriman", Category: "logistics", Unit: "money", Direction: "lower", Definition: "Rata-rata biaya aktual pengiriman yang diterima pada periode (yang memiliki biaya aktual).",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			list, err := h.listDocs(ctx, colShipments)
			if err != nil {
				return nil, err
			}
			var n, sum float64
			rows := []map[string]any{}
			for _, s := range list {
				d := strField(s, "deliveredDate")
				if strField(s, "status") != "delivered" || d < from || d > to || toFloat(s["actualCost"]) <= 0 {
					continue
				}
				n++
				sum += toFloat(s["actualCost"])
				rows = append(rows, map[string]any{"doc": firstNonEmpty(strField(s, "shipmentNumber"), strField(s, "number")), "date": d, "cost": toFloat(s["actualCost"])})
			}
			rowsSortDesc(rows, "cost")
			return &kpiOut{Value: fmtMoney2(sum / math.Max(n, 1)), HasData: n > 0, Drill: drillOf([]biCol{bcol("doc", "Pengiriman", "text"), bcol("date", "Tgl diterima", "date"), bcol("cost", "Biaya aktual", "money")}, rows)}, nil
		}})

	mfgSums := func(h *Handler, ctx context.Context, from, to string) (good, scrap, rework, plan float64, rows []map[string]any, err error) {
		list, err := h.listDocs(ctx, colProdOrders)
		if err != nil {
			return
		}
		for _, o := range list {
			d := dateOf(o, "completedAt")
			if strField(o, "status") != "completed" || d < from || d > to {
				continue
			}
			good += toFloat(o["goodQty"])
			scrap += toFloat(o["scrapQty"])
			rework += toFloat(o["reworkQty"])
			plan += toFloat(o["qty"])
			rows = append(rows, map[string]any{"doc": firstNonEmpty(strField(o, "orderNumber"), strField(o, "woNumber"), strField(o, "number")), "date": d, "plan": toFloat(o["qty"]), "good": toFloat(o["goodQty"]), "scrap": toFloat(o["scrapQty"]), "rework": toFloat(o["reworkQty"])})
		}
		return
	}
	mfgCols := []biCol{bcol("doc", "Order produksi", "text"), bcol("date", "Selesai", "date"), bcol("plan", "Rencana", "num"), bcol("good", "Baik", "num"), bcol("scrap", "Scrap", "num"), bcol("rework", "Rework", "num")}
	regKpi(&kpiMetric{Key: "mfg_efficiency", Label: "Efisiensi produksi", Category: "manufacturing", Unit: "pct", Direction: "higher", Definition: "Jumlah baik ÷ jumlah rencana pada order produksi selesai dalam periode.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			g, _, _, pl, rows, err := mfgSums(h, ctx, from, to)
			if err != nil {
				return nil, err
			}
			return &kpiOut{Value: pctOf(g, pl), HasData: pl > 0, Drill: drillOf(mfgCols, rows)}, nil
		}})
	regKpi(&kpiMetric{Key: "mfg_defect_rate", Label: "Tingkat cacat produksi", Category: "manufacturing", Unit: "pct", Direction: "lower", Definition: "(Scrap + rework) ÷ total hasil produksi pada order selesai dalam periode.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			g, s, rw, _, rows, err := mfgSums(h, ctx, from, to)
			if err != nil {
				return nil, err
			}
			return &kpiOut{Value: pctOf(s+rw, g+s+rw), HasData: g+s+rw > 0, Drill: drillOf(mfgCols, rows)}, nil
		}})

	regKpi(&kpiMetric{Key: "crm_sla", Label: "Kepatuhan SLA keluhan", Category: "crm", Unit: "pct", Direction: "higher", Definition: "Ticket yang dibuat pada periode dan tidak melewati SLA ÷ seluruh ticket pada periode.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			list, err := h.listDocs(ctx, colTickets)
			if err != nil {
				return nil, err
			}
			var n, bad float64
			rows := []map[string]any{}
			for _, t := range list {
				ca, _ := t["createdAt"].(time.Time)
				if d := wibDate(ca); d < from || d > to {
					continue
				}
				ticketTime(t)
				n++
				if t["slaState"] == "breached" {
					bad++
					rows = append(rows, map[string]any{"doc": strField(t, "ticketNumber"), "date": wibDate(ca), "party": strField(t, "customerName"), "subject": strField(t, "subject")})
				}
			}
			return &kpiOut{Value: pctOf(n-bad, n), HasData: n > 0, Drill: drillOf([]biCol{bcol("doc", "Ticket (SLA terlewat)", "text"), bcol("date", "Dibuat", "date"), bcol("party", "Customer", "text"), bcol("subject", "Subjek", "text")}, rows)}, nil
		}})
	regKpi(&kpiMetric{Key: "crm_win_rate", Label: "Win rate peluang penjualan", Category: "crm", Unit: "pct", Direction: "higher", Definition: "Peluang won ÷ (won + lost) yang ditutup pada periode.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			list, err := h.listDocs(ctx, colOpps)
			if err != nil {
				return nil, err
			}
			var won, lost float64
			rows := []map[string]any{}
			for _, o := range list {
				d := strField(o, "closedDate")
				st := strField(o, "status")
				if (st != "won" && st != "lost") || d < from || d > to {
					continue
				}
				if st == "won" {
					won++
				} else {
					lost++
				}
				rows = append(rows, map[string]any{"doc": strField(o, "oppNumber"), "date": d, "party": strField(o, "accountName"), "status": st, "value": toFloat(o["value"])})
			}
			return &kpiOut{Value: pctOf(won, won+lost), HasData: won+lost > 0, Drill: drillOf([]biCol{bcol("doc", "Peluang", "text"), bcol("date", "Ditutup", "date"), bcol("party", "Akun", "text"), bcol("status", "Hasil", "text"), bcol("value", "Nilai", "money")}, rows)}, nil
		}})
	regKpi(&kpiMetric{Key: "pm_spi", Label: "Indeks kinerja jadwal proyek (SPI)", Category: "project", Unit: "num", Direction: "higher", Definition: "Rata-rata SPI proyek aktif (progres terverifikasi ÷ rencana baseline), saat ini.",
		Run: func(h *Handler, ctx context.Context, from, to string) (*kpiOut, error) {
			list, err := h.listDocs(ctx, colPmProjects)
			if err != nil {
				return nil, err
			}
			s, err := h.loadPmSettings(ctx)
			if err != nil {
				return nil, err
			}
			var vals []float64
			rows := []map[string]any{}
			for _, p := range list {
				if strField(p, "status") != "active" {
					continue
				}
				c, err := h.pmCompute(ctx, p, s)
				if err != nil {
					return nil, err
				}
				if c.SPI > 0 {
					vals = append(vals, c.SPI)
				}
				rows = append(rows, map[string]any{"project": strField(p, "projectNumber") + " " + strField(p, "name"), "progress": c.Progress, "planned": c.Planned, "spi": c.SPI, "cpi": c.CPI})
			}
			return &kpiOut{Value: fmtMoney2(avgOf(vals)), HasData: len(vals) > 0, Drill: drillOf([]biCol{bcol("project", "Proyek", "text"), bcol("progress", "Progres", "pct"), bcol("planned", "Rencana", "pct"), bcol("spi", "SPI", "num"), bcol("cpi", "CPI", "num")}, rows)}, nil
		}})
}

/* -------------------------------- definisi & evaluasi -------------------------------- */

type kpiEval struct {
	ID             string  `json:"id"`
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	Category       string  `json:"category"`
	Metric         string  `json:"metric"`
	Unit           string  `json:"unit"`
	Direction      string  `json:"direction"`
	Owner          string  `json:"owner"`
	Definition     string  `json:"definition"`
	Target         float64 `json:"target"`
	Value          float64 `json:"value"`
	Prev           float64 `json:"prev"`
	HasData        bool    `json:"hasData"`
	HasPrev        bool    `json:"hasPrev"`
	AchievementPct float64 `json:"achievementPct"`
	ChangePct      float64 `json:"changePct"`
	Status         string  `json:"status"` // green | amber | red | nodata | notarget
	OpenActions    int     `json:"openActions"`
	Note           string  `json:"note"`
	PeriodType     string  `json:"periodType"`
}

func kpiRange(periodType, today string) (string, string) {
	spec := map[string]string{"month": "this_month", "quarter": "this_quarter", "year": "ytd", "rolling30": "last_30d"}[periodType]
	if spec == "" {
		spec = "this_month"
	}
	f, t, _ := resolvePeriod(spec, today)
	return f, t
}

func kpiStatus(dir string, value, target float64, hasData bool, warn float64) (string, float64) {
	if !hasData {
		return "nodata", 0
	}
	if target <= 0 {
		return "notarget", 0
	}
	ach := 0.0
	if dir == "lower" {
		if value <= 0 {
			ach = 100
		} else {
			ach = target / value * 100
		}
	} else {
		ach = value / target * 100
	}
	ach = fmtMoney2(ach)
	switch {
	case ach >= 100:
		return "green", ach
	case ach >= warn:
		return "amber", ach
	}
	return "red", ach
}

func (h *Handler) evalKPI(ctx context.Context, k map[string]any, from, to string, s biSettings, withPrev bool) (*kpiEval, *kpiOut, error) {
	m := kpiMetrics[strField(k, "metric")]
	if m == nil {
		return nil, nil, fmt.Errorf("metrik %q tidak dikenal", strField(k, "metric"))
	}
	out, err := m.Run(h, ctx, from, to)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %v", strField(k, "name"), err)
	}
	ev := &kpiEval{ID: strField(k, "id"), Code: strField(k, "code"), Name: strField(k, "name"), Category: strField(k, "category"), Metric: m.Key, Unit: m.Unit, Direction: firstNonEmpty(strField(k, "direction"), m.Direction),
		Owner: strField(k, "owner"), Definition: firstNonEmpty(strField(k, "definition"), m.Definition), Target: toFloat(k["target"]), Value: out.Value, HasData: out.HasData, Note: out.Note, PeriodType: strField(k, "periodType")}
	ev.Status, ev.AchievementPct = kpiStatus(ev.Direction, ev.Value, ev.Target, ev.HasData, s.KpiWarnPct)
	if withPrev {
		pf, pt := prevRange(from, to)
		if po, err := m.Run(h, ctx, pf, pt); err == nil && po.HasData {
			ev.Prev, ev.HasPrev = po.Value, true
			if po.Value != 0 {
				ev.ChangePct = pctOf(out.Value-po.Value, math.Abs(po.Value))
			}
		}
	}
	return ev, out, nil
}

// KpiMetricCatalog: GET /api/bi/kpi-metrics
func (h *Handler) KpiMetricCatalog(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	for _, k := range kpiOrder {
		m := kpiMetrics[k]
		out = append(out, map[string]any{"key": m.Key, "label": m.Label, "category": m.Category, "unit": m.Unit, "direction": m.Direction, "definition": m.Definition})
	}
	writeJSON(w, http.StatusOK, out)
}

type kpiInput struct {
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	Category   string  `json:"category"`
	Metric     string  `json:"metric"`
	Direction  string  `json:"direction"`
	Target     float64 `json:"target"`
	PeriodType string  `json:"periodType"`
	Owner      string  `json:"owner"`
	Definition string  `json:"definition"`
	Active     *bool   `json:"active"`
}

func (h *Handler) buildKpi(ctx context.Context, in *kpiInput, excludeID string) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.Code, in.Name, in.Category, in.Metric, in.Direction, in.PeriodType, in.Owner, in.Definition = strings.ToUpper(t(in.Code)), t(in.Name), t(in.Category), t(in.Metric), t(in.Direction), t(in.PeriodType), t(in.Owner), t(in.Definition)
	m := kpiMetrics[in.Metric]
	if in.PeriodType == "" {
		in.PeriodType = "month"
	}
	switch {
	case in.Code == "" || len(in.Code) > 30 || in.Name == "" || len(in.Name) > 150:
		return nil, "kode (maks 30) dan nama KPI (maks 150) wajib diisi", nil
	case m == nil:
		return nil, "pilih metrik bawaan KPI", nil
	case in.Direction != "" && !inStrs([]string{"higher", "lower"}, in.Direction):
		return nil, "arah KPI harus higher atau lower", nil
	case badNumber(in.Target) || in.Target < 0 || in.Target > 1e15:
		return nil, "target tidak valid", nil
	case !inStrs([]string{"month", "quarter", "year", "rolling30"}, in.PeriodType):
		return nil, "periode pengukuran harus month, quarter, year, atau rolling30", nil
	case len(in.Owner) > 100 || len(in.Definition) > 1000:
		return nil, "pemilik maks 100 dan definisi maks 1000 karakter", nil
	}
	others, err := h.docsWhere(ctx, colBiKpis, "code", in.Code)
	if err != nil {
		return nil, "", err
	}
	for _, o := range others {
		if strField(o, "id") != excludeID {
			return nil, "kode KPI sudah dipakai", nil
		}
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	return map[string]any{
		"code": in.Code, "name": in.Name, "category": firstNonEmpty(in.Category, m.Category), "metric": in.Metric, "direction": firstNonEmpty(in.Direction, m.Direction), "target": in.Target,
		"periodType": in.PeriodType, "owner": in.Owner, "definition": in.Definition, "active": active, "unit": m.Unit,
	}, "", nil
}

// ListKpis: GET /api/bi/kpis
func (h *Handler) ListKpis(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colBiKpis)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.SliceStable(list, func(i, j int) bool { return strField(list[i], "code") < strField(list[j], "code") })
	writeJSON(w, http.StatusOK, list)
}

// CreateKpi: POST /api/bi/kpis (Manager/Admin)
func (h *Handler) CreateKpi(w http.ResponseWriter, r *http.Request) {
	var in kpiInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildKpi(r.Context(), &in, "")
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
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.FS.Collection(colBiKpis).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateKpi: PUT /api/bi/kpis/{id} (Manager/Admin)
func (h *Handler) UpdateKpi(w http.ResponseWriter, r *http.Request) {
	var in kpiInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, _, ok := h.loadDoc(w, r, colBiKpis, "KPI tidak ditemukan")
	if !ok {
		return
	}
	d, msg, err := h.buildKpi(r.Context(), &in, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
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

// DeleteKpi: DELETE /api/bi/kpis/{id} (Manager/Admin)
func (h *Handler) DeleteKpi(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colBiKpis, "KPI tidak ditemukan")
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var defaultKpis = []kpiInput{
	{Code: "FIN-01", Name: "Margin laba bersih", Metric: "fin_net_margin", Target: 10, PeriodType: "ytd"},
	{Code: "FIN-02", Name: "Porsi piutang jatuh tempo", Metric: "fin_ar_overdue_pct", Target: 15, PeriodType: "month"},
	{Code: "FIN-03", Name: "Arus kas neto", Metric: "fin_net_cash_flow", Target: 1, PeriodType: "month"},
	{Code: "PRC-01", Name: "Ketepatan waktu pengiriman supplier", Metric: "proc_otd", Target: 90, PeriodType: "quarter"},
	{Code: "PRC-02", Name: "Selisih biaya pembelian", Metric: "proc_cost_variance", Target: 3, PeriodType: "quarter"},
	{Code: "INV-01", Name: "Perputaran persediaan", Metric: "inv_turnover", Target: 1, PeriodType: "quarter"},
	{Code: "INV-02", Name: "Tingkat stockout", Metric: "inv_stockout_rate", Target: 5, PeriodType: "month"},
	{Code: "INV-03", Name: "Akurasi stok", Metric: "inv_accuracy", Target: 98, PeriodType: "quarter"},
	{Code: "SLS-01", Name: "Pencapaian target penjualan", Metric: "sales_achievement", Target: 100, PeriodType: "month"},
	{Code: "SLS-02", Name: "Pertumbuhan penjualan", Metric: "sales_growth", Target: 5, PeriodType: "month"},
	{Code: "LOG-01", Name: "Ketepatan waktu pengiriman", Metric: "log_otd", Target: 90, PeriodType: "month"},
	{Code: "LOG-02", Name: "Biaya transportasi per pengiriman", Metric: "log_cost_per_shipment", Target: 500000, PeriodType: "month"},
	{Code: "MFG-01", Name: "Efisiensi produksi", Metric: "mfg_efficiency", Target: 95, PeriodType: "month"},
	{Code: "MFG-02", Name: "Tingkat cacat produksi", Metric: "mfg_defect_rate", Target: 3, PeriodType: "month"},
	{Code: "CRM-01", Name: "Kepatuhan SLA keluhan", Metric: "crm_sla", Target: 90, PeriodType: "month"},
	{Code: "PRJ-01", Name: "SPI proyek aktif", Metric: "pm_spi", Target: 1, PeriodType: "month"},
}

// SeedKpis: POST /api/bi/kpis/seed (Admin) — membuat set KPI contoh per modul (lewati kode yang sudah ada).
func (h *Handler) SeedKpis(w http.ResponseWriter, r *http.Request) {
	if _, ok := noteFromBody(w, r, false); !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	created := 0
	for _, k := range defaultKpis {
		in := k
		d, msg, err := h.buildKpi(r.Context(), &in, "")
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			continue // kode sudah ada
		}
		now := time.Now()
		d["owner"], d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = "", now, now, u.UID, name
		if _, _, err := h.FS.Collection(colBiKpis).Add(r.Context(), d); err != nil {
			serverError(w, err)
			return
		}
		created++
	}
	writeJSON(w, http.StatusOK, map[string]any{"created": int64(created), "total": int64(len(defaultKpis))})
}

func kpiPeriodFromRequest(r *http.Request, periodType string) (string, string, string) {
	q := r.URL.Query()
	today := ymd(todayWIB())
	if spec := q.Get("period"); spec != "" {
		if f, t, ok := resolvePeriod(spec, today); ok {
			return f, t, spec
		}
	}
	if f, t := q.Get("from"), q.Get("to"); okDate(f) && okDate(t) && t >= f && daysIncl(f, t) <= 800 {
		return f, t, "custom"
	}
	f, t := kpiRange(periodType, today)
	return f, t, periodType
}

// KpiDashboard: GET /api/bi/kpis/dashboard?period=&from=&to=&category= — nilai aktual vs target vs periode sebelumnya.
func (h *Handler) KpiDashboard(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadBiSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	kpis, err := h.listDocs(r.Context(), colBiKpis)
	if err != nil {
		serverError(w, err)
		return
	}
	acts, err := h.listDocs(r.Context(), colBiActions)
	if err != nil {
		serverError(w, err)
		return
	}
	open := map[string]int{}
	for _, a := range acts {
		if strField(a, "status") != "done" {
			open[strField(a, "kpiId")]++
		}
	}
	cat := r.URL.Query().Get("category")
	items := []*kpiEval{}
	errs := []string{}
	var rf, rt string
	for _, k := range kpis {
		if k["active"] == false || (cat != "" && strField(k, "category") != cat) {
			continue
		}
		from, to, _ := kpiPeriodFromRequest(r, strField(k, "periodType"))
		if rf == "" {
			rf, rt = from, to
		}
		ev, _, err := h.evalKPI(r.Context(), k, from, to, s, true)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		ev.OpenActions = open[ev.ID]
		items = append(items, ev)
	}
	rank := map[string]int{"red": 0, "amber": 1, "green": 2, "notarget": 3, "nodata": 4}
	sort.SliceStable(items, func(i, j int) bool {
		if rank[items[i].Status] != rank[items[j].Status] {
			return rank[items[i].Status] < rank[items[j].Status]
		}
		return items[i].Code < items[j].Code
	})
	counts := map[string]int{}
	attention := []*kpiEval{}
	for _, it := range items {
		counts[it.Status]++
		if (it.Status == "red" || it.Status == "amber") && it.OpenActions == 0 {
			attention = append(attention, it)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"kpis": items, "counts": counts, "attention": attention, "errors": errs, "from": rf, "to": rt})
}

// KpiDetail: GET /api/bi/kpis/{id}/detail?period=&from=&to= — drill-down transaksi dan tren 6 bulan.
func (h *Handler) KpiDetail(w http.ResponseWriter, r *http.Request) {
	ref, k, ok := h.loadDoc(w, r, colBiKpis, "KPI tidak ditemukan")
	if !ok {
		return
	}
	k["id"] = ref.ID
	s, err := h.loadBiSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	from, to, _ := kpiPeriodFromRequest(r, strField(k, "periodType"))
	ev, out, err := h.evalKPI(r.Context(), k, from, to, s, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	m := kpiMetrics[ev.Metric]
	trend := []map[string]any{}
	today := ymd(todayWIB())
	t0, _ := parseDay(today)
	for i := 5; i >= 0; i-- {
		first := time.Date(t0.Year(), t0.Month(), 1, 0, 0, 0, 0, t0.Location()).AddDate(0, -i, 0)
		last := first.AddDate(0, 1, -1)
		if i == 0 {
			last = t0
		}
		o, err := m.Run(h, r.Context(), ymd(first), ymd(last))
		if err != nil {
			continue
		}
		st, _ := kpiStatus(ev.Direction, o.Value, ev.Target, o.HasData, s.KpiWarnPct)
		trend = append(trend, map[string]any{"month": ymd(first)[:7], "value": o.Value, "hasData": o.HasData, "status": st})
	}
	writeJSON(w, http.StatusOK, map[string]any{"kpi": ev, "from": from, "to": to, "drill": out.Drill, "trend": trend})
}

/* ---------------------------------- tindak lanjut ---------------------------------- */

type biActionInput struct {
	KpiID     string `json:"kpiId"`
	Period    string `json:"period"`
	Title     string `json:"title"`
	OwnerName string `json:"ownerName"`
	DueDate   string `json:"dueDate"`
	Status    string `json:"status"`
	Note      string `json:"note"`
}

func (h *Handler) buildBiAction(ctx context.Context, in *biActionInput) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.KpiID, in.Period, in.Title, in.OwnerName, in.DueDate, in.Status, in.Note = t(in.KpiID), t(in.Period), t(in.Title), t(in.OwnerName), t(in.DueDate), t(in.Status), t(in.Note)
	if in.Status == "" {
		in.Status = "open"
	}
	switch {
	case badID(in.KpiID):
		return nil, "pilih KPI", nil
	case in.Title == "" || len(in.Title) > 200 || in.OwnerName == "" || len(in.OwnerName) > 100:
		return nil, "tindakan wajib (maks 200) dan penanggung jawab wajib (maks 100 karakter)", nil
	case in.DueDate != "" && !okDate(in.DueDate):
		return nil, "tenggat harus berformat YYYY-MM-DD", nil
	case !inStrs([]string{"open", "in_progress", "done"}, in.Status) || len(in.Note) > 1000 || len(in.Period) > 40:
		return nil, "status tidak valid; catatan maks 1000 karakter", nil
	}
	ks, err := h.FS.Collection(colBiKpis).Doc(in.KpiID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "KPI tidak ditemukan", nil
		}
		return nil, "", err
	}
	return map[string]any{"kpiId": in.KpiID, "kpiName": strField(ks.Data(), "name"), "kpiCode": strField(ks.Data(), "code"), "period": in.Period, "title": in.Title, "ownerName": in.OwnerName, "dueDate": in.DueDate, "status": in.Status, "note": in.Note}, "", nil
}

// ListBiActions: GET /api/bi/actions?kpiId=
func (h *Handler) ListBiActions(w http.ResponseWriter, r *http.Request) {
	kid := r.URL.Query().Get("kpiId")
	list, err := h.listDocs(r.Context(), colBiActions)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	out := make([]map[string]any, 0, len(list))
	for _, a := range list {
		if kid != "" && strField(a, "kpiId") != kid {
			continue
		}
		a["overdue"] = strField(a, "status") != "done" && strField(a, "dueDate") != "" && strField(a, "dueDate") < today
		out = append(out, a)
	}
	sortByTimeDesc(out, "createdAt")
	writeJSON(w, http.StatusOK, out)
}

// CreateBiAction: POST /api/bi/actions
func (h *Handler) CreateBiAction(w http.ResponseWriter, r *http.Request) {
	var in biActionInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildBiAction(r.Context(), &in)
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
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.FS.Collection(colBiActions).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateBiAction: PUT /api/bi/actions/{id}
func (h *Handler) UpdateBiAction(w http.ResponseWriter, r *http.Request) {
	var in biActionInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, _, ok := h.loadDoc(w, r, colBiActions, "tindak lanjut tidak ditemukan")
	if !ok {
		return
	}
	d, msg, err := h.buildBiAction(r.Context(), &in)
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
	ups = append(ups, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if in.Status == "done" {
		ups = append(ups, firestore.Update{Path: "doneDate", Value: ymd(todayWIB())})
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteBiAction: DELETE /api/bi/actions/{id}
func (h *Handler) DeleteBiAction(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colBiActions, "tindak lanjut tidak ditemukan")
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
