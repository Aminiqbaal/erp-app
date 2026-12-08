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

// 10.5 Data Analytics. Analisis tren + proyeksi, segmentasi pelanggan (RFM), klasifikasi produk (ABC), deteksi anomali (z-score / IQR),
// korelasi antar deret bulanan, kualitas data, dan rekomendasi berbasis aturan. Keputusan yang diambil dicatat dan efeknya dipantau (bi_decisions).

var seriesLabels = map[string]string{"revenue": "Penjualan bersih", "orders": "Jumlah SO", "returns": "Retur/credit note", "complaints": "Keluhan pelanggan", "leads": "Lead baru"}

// monthlySeries mengumpulkan deret bulanan (months bulan terakhir termasuk bulan berjalan).
func (h *Handler) monthlySeries(ctx context.Context, months int) ([]string, map[string][]float64, error) {
	if months < 3 || months > 36 {
		return nil, nil, fmt.Errorf("jumlah bulan 3-36")
	}
	t0, _ := parseDay(ymd(todayWIB()))
	labels := make([]string, months)
	pos := map[string]int{}
	for i := 0; i < months; i++ {
		first := time.Date(t0.Year(), t0.Month(), 1, 0, 0, 0, 0, t0.Location()).AddDate(0, -(months - 1 - i), 0)
		labels[i] = ymd(first)[:7]
		pos[labels[i]] = i
	}
	s := map[string][]float64{}
	for k := range seriesLabels {
		s[k] = make([]float64, months)
	}
	add := func(key, date string, v float64) {
		if i, ok := pos[ymKey(date)]; ok {
			s[key][i] += v
		}
	}
	invs, err := h.listDocs(ctx, colARInvoices)
	if err != nil {
		return nil, nil, err
	}
	for _, i := range invs {
		if st := strField(i, "status"); st != "draft" && st != "cancelled" {
			add("revenue", strField(i, "invoiceDate"), toFloat(i["subtotal"]))
		}
	}
	cns, err := h.listDocs(ctx, colCreditNotes)
	if err != nil {
		return nil, nil, err
	}
	for _, c := range cns {
		if strField(c, "status") == "issued" {
			add("revenue", strField(c, "date"), -toFloat(c["subtotal"]))
			add("returns", strField(c, "date"), toFloat(c["subtotal"]))
		}
	}
	sos, err := h.listDocs(ctx, colSO)
	if err != nil {
		return nil, nil, err
	}
	for _, so := range filterDemandSOs(sos) {
		add("orders", strField(so, "orderDate"), 1)
	}
	tks, err := h.listDocs(ctx, colTickets)
	if err != nil {
		return nil, nil, err
	}
	for _, t := range tks {
		if ca, ok := t["createdAt"].(time.Time); ok {
			add("complaints", wibDate(ca), 1)
		}
	}
	lds, err := h.listDocs(ctx, colLeads)
	if err != nil {
		return nil, nil, err
	}
	for _, l := range lds {
		if ca, ok := l["createdAt"].(time.Time); ok {
			add("leads", wibDate(ca), 1)
		}
	}
	return labels, s, nil
}

// linReg: regresi linear y = a + b·x (x = 0..n-1).
func linReg(y []float64) (a, b float64) {
	n := float64(len(y))
	if n < 2 {
		return avgOf(y), 0
	}
	var sx, sy, sxy, sxx float64
	for i, v := range y {
		x := float64(i)
		sx, sy, sxy, sxx = sx+x, sy+v, sxy+x*v, sxx+x*x
	}
	d := n*sxx - sx*sx
	if d == 0 {
		return sy / n, 0
	}
	b = (n*sxy - sx*sy) / d
	return (sy - b*sx) / n, b
}

func pearson(a, b []float64) float64 {
	n := len(a)
	if n < 3 || n != len(b) {
		return 0
	}
	ma, mb := avgOf(a), avgOf(b)
	var sab, saa, sbb float64
	for i := 0; i < n; i++ {
		sab += (a[i] - ma) * (b[i] - mb)
		saa += (a[i] - ma) * (a[i] - ma)
		sbb += (b[i] - mb) * (b[i] - mb)
	}
	if saa == 0 || sbb == 0 {
		return 0
	}
	return sab / math.Sqrt(saa*sbb)
}

type rfmRow struct {
	ID, Name, Segment string
	R, F, M           int
	Days              int
	Orders            int
	Revenue           float64
}

func quintile(vals []float64, v float64, higherBetter bool) int {
	if len(vals) == 0 {
		return 3
	}
	sorted := append([]float64(nil), vals...)
	sort.Float64s(sorted)
	rank := sort.SearchFloat64s(sorted, v)
	frac := float64(rank) / float64(len(sorted))
	sc := int(frac*5) + 1
	if sc > 5 {
		sc = 5
	}
	if !higherBetter {
		sc = 6 - sc
	}
	return sc
}

func (h *Handler) rfmData(ctx context.Context) ([]rfmRow, error) {
	custs, err := h.listDocs(ctx, colCustomers)
	if err != nil {
		return nil, err
	}
	stats, err := h.customerSalesStats(ctx)
	if err != nil {
		return nil, err
	}
	today := ymd(todayWIB())
	var rows []rfmRow
	var rv, fv, mv []float64
	for _, c := range custs {
		if st := strField(c, "status"); st != "" && st != "active" {
			continue
		}
		cs := stats[strField(c, "id")]
		if cs == nil || len(cs.Orders) == 0 {
			continue
		}
		r := rfmRow{ID: strField(c, "id"), Name: strField(c, "name"), Days: daysBetween(cs.Last, today), Orders: cs.N12, Revenue: fmtMoney2(cs.Rev12)}
		rows = append(rows, r)
		rv, fv, mv = append(rv, float64(r.Days)), append(fv, float64(r.Orders)), append(mv, r.Revenue)
	}
	for i := range rows {
		r := &rows[i]
		r.R, r.F, r.M = quintile(rv, float64(r.Days), false), quintile(fv, float64(r.Orders), true), quintile(mv, r.Revenue, true)
		switch {
		case r.Orders == 0:
			r.Segment = "Tidak aktif 12 bulan"
		case r.R >= 4 && r.F >= 4 && r.M >= 4:
			r.Segment = "Champions"
		case r.R >= 3 && (r.F >= 4 || r.M >= 4):
			r.Segment = "Loyal"
		case r.R >= 4 && r.F <= 2:
			r.Segment = "Baru / potensial"
		case r.R <= 2 && r.F >= 3:
			r.Segment = "Berisiko"
		case r.R <= 2:
			r.Segment = "Hibernasi"
		default:
			r.Segment = "Menengah"
		}
	}
	return rows, nil
}

type abcRow struct {
	ID, Name, Class string
	Revenue, Share, Cum float64
}

func (h *Handler) abcData(ctx context.Context, from, to string) ([]abcRow, float64, error) {
	invs, err := h.listDocs(ctx, colARInvoices)
	if err != nil {
		return nil, 0, err
	}
	rev := map[string]float64{}
	name := map[string]string{}
	var total float64
	for _, i := range invs {
		if st := strField(i, "status"); st == "draft" || st == "cancelled" {
			continue
		}
		if d := strField(i, "invoiceDate"); d < from || d > to {
			continue
		}
		for _, it := range anyList(i["items"]) {
			pid := firstNonEmpty(strField(it, "productId"), strField(it, "name"))
			rev[pid] += toFloat(it["amount"])
			name[pid] = strField(it, "name")
			total += toFloat(it["amount"])
		}
	}
	rows := make([]abcRow, 0, len(rev))
	for id, v := range rev {
		rows = append(rows, abcRow{ID: id, Name: name[id], Revenue: fmtMoney2(v)})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Revenue > rows[j].Revenue })
	cum := 0.0
	for i := range rows {
		cum += rows[i].Revenue
		rows[i].Share = pctOf(rows[i].Revenue, total)
		rows[i].Cum = pctOf(cum, total)
		switch {
		case rows[i].Cum-rows[i].Share < 80:
			rows[i].Class = "A"
		case rows[i].Cum-rows[i].Share < 95:
			rows[i].Class = "B"
		default:
			rows[i].Class = "C"
		}
	}
	return rows, total, nil
}

func (h *Handler) anomalyData(ctx context.Context, z float64) ([]map[string]any, error) {
	rows := []map[string]any{}
	labels, ser, err := h.monthlySeries(ctx, 12)
	if err != nil {
		return nil, err
	}
	rev := ser["revenue"]
	m, sd := avgOf(rev), stdOf(rev)
	for i, v := range rev {
		if sd > 0 {
			if zs := (v - m) / sd; math.Abs(zs) >= z {
				rows = append(rows, map[string]any{"type": "Penjualan bulanan", "ref": labels[i], "date": labels[i] + "-01", "value": fmtMoney2(v), "expected": fmtMoney2(m), "score": fmtMoney2(zs), "note": "Penjualan bersih menyimpang dari rata-rata 12 bulan"})
			}
		}
	}
	sos, err := h.listDocs(ctx, colSO)
	if err != nil {
		return nil, err
	}
	var disc []float64
	type dl struct {
		so, date string
		v        float64
	}
	var lines []dl
	cut := addDays(ymd(todayWIB()), -365)
	for _, so := range filterDemandSOs(sos) {
		if strField(so, "orderDate") < cut {
			continue
		}
		for _, it := range anyList(so["items"]) {
			if d := toFloat(it["discountPct"]); d > 0 {
				disc = append(disc, d)
				lines = append(lines, dl{strField(so, "soNumber"), strField(so, "orderDate"), d})
			}
		}
	}
	dm, ds := avgOf(disc), stdOf(disc)
	for _, l := range lines {
		if ds > 0 {
			if zs := (l.v - dm) / ds; zs >= z {
				rows = append(rows, map[string]any{"type": "Diskon SO", "ref": l.so, "date": l.date, "value": l.v, "expected": fmtMoney2(dm), "score": fmtMoney2(zs), "note": "Diskon baris jauh di atas rata-rata"})
			}
		}
	}
	invs, err := h.listDocs(ctx, colARInvoices)
	if err != nil {
		return nil, err
	}
	var amts []float64
	var ivs []map[string]any
	for _, i := range invs {
		if st := strField(i, "status"); st != "draft" && st != "cancelled" && strField(i, "invoiceDate") >= cut {
			amts = append(amts, toFloat(i["subtotal"]))
			ivs = append(ivs, i)
		}
	}
	if len(amts) >= 8 {
		s := append([]float64(nil), amts...)
		sort.Float64s(s)
		q1, q3 := s[len(s)/4], s[len(s)*3/4]
		upper := q3 + 1.5*(q3-q1)
		for _, i := range ivs {
			if v := toFloat(i["subtotal"]); v > upper && upper > 0 {
				rows = append(rows, map[string]any{"type": "Nilai invoice", "ref": strField(i, "invoiceNumber") + " " + strField(i, "customerName"), "date": strField(i, "invoiceDate"), "value": v, "expected": fmtMoney2(q3), "score": fmtMoney2((v - q3) / math.Max(q3-q1, 1)), "note": "Di atas batas IQR (Q3 + 1,5×IQR)"})
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return math.Abs(toFloat(rows[i]["score"])) > math.Abs(toFloat(rows[j]["score"])) })
	return rows, nil
}

func init() {
	months := biParam{Key: "months", Label: "Jumlah bulan", Type: "number", Default: "12"}
	seriesOpts := []biOpt{}
	for _, k := range []string{"revenue", "orders", "returns", "complaints", "leads"} {
		seriesOpts = append(seriesOpts, biOpt{k, seriesLabels[k]})
	}
	biReports = append(biReports,
		biReport{ID: "an-trend", Title: "Analisis Tren & Proyeksi", Category: "analytics", Menus: []string{"sd-reports", "sales-orders", "sd-invoices"},
			Description: "Tren bulanan penjualan, pesanan, keluhan; pertumbuhan, rata-rata bergerak 3 bulan, dan proyeksi 3 bulan (regresi linear).", Params: []biParam{months},
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				n := int(p.num("months", 12))
				labels, ser, err := h.monthlySeries(ctx, n)
				if err != nil {
					return nil, err
				}
				rev := ser["revenue"]
				rows := []map[string]any{}
				for i, l := range labels {
					g, ma := 0.0, 0.0
					if i > 0 && rev[i-1] != 0 {
						g = pctOf(rev[i]-rev[i-1], math.Abs(rev[i-1]))
					}
					if i >= 2 {
						ma = fmtMoney2(avgOf(rev[i-2 : i+1]))
					}
					aov := 0.0
					if ser["orders"][i] > 0 {
						aov = fmtMoney2(rev[i] / ser["orders"][i])
					}
					rows = append(rows, map[string]any{"month": l, "revenue": fmtMoney2(rev[i]), "movAvg": ma, "growth": g, "orders": ser["orders"][i], "avgOrder": aov, "complaints": ser["complaints"][i], "kind": "Aktual"})
				}
				a, b := linReg(rev)
				t0, _ := parseDay(ymd(todayWIB()))
				for k := 1; k <= 3; k++ {
					first := time.Date(t0.Year(), t0.Month(), 1, 0, 0, 0, 0, t0.Location()).AddDate(0, k, 0)
					f := math.Max(0, a+b*float64(len(rev)-1+k))
					rows = append(rows, map[string]any{"month": ymd(first)[:7], "revenue": fmtMoney2(f), "kind": "Proyeksi"})
				}
				dir := "datar"
				if b > 0.01*math.Max(avgOf(rev), 1) {
					dir = "naik"
				} else if b < -0.01*math.Max(avgOf(rev), 1) {
					dir = "turun"
				}
				return &biResult{Columns: []biCol{bcol("month", "Bulan", "text"), bcol("revenue", "Penjualan bersih", "money"), bcol("movAvg", "Rata-rata bergerak 3 bln", "money"), bcol("growth", "Pertumbuhan m/m", "pct"), bcol("orders", "Jumlah SO", "int"), bcol("avgOrder", "Rata-rata nilai SO", "money"), bcol("complaints", "Keluhan", "int"), bcol("kind", "Jenis", "text")},
					Rows: rows, Summary: []biKV{bkv("Arah tren (regresi)", dir, "text"), bkv("Perubahan rata-rata per bulan", fmtMoney2(b), "money"), bkv("Rata-rata bulanan", fmtMoney2(avgOf(rev)), "money")},
					Chart: &biChart{Type: "line", XKey: "month", Series: []biCol{bcol("revenue", "Penjualan bersih", "money"), bcol("movAvg", "Rata-rata bergerak", "money")}},
					Notes: []string{"Proyeksi adalah ekstrapolasi linear sederhana dan tidak memperhitungkan musiman atau rencana bisnis."}}, nil
			}},
		biReport{ID: "an-rfm", Title: "Segmentasi Pelanggan (RFM)", Category: "analytics", Menus: []string{"customers", "crm-retention", "sd-reports"},
			Description: "Pelanggan dikelompokkan menurut keterbaruan (Recency), frekuensi (Frequency), dan nilai (Monetary) pembelian 12 bulan.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				data, err := h.rfmData(ctx)
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				segN, segV := map[string]int{}, map[string]float64{}
				var tot float64
				for _, r := range data {
					segN[r.Segment]++
					segV[r.Segment] += r.Revenue
					tot += r.Revenue
					rows = append(rows, map[string]any{"name": r.Name, "segment": r.Segment, "days": int64(r.Days), "orders": int64(r.Orders), "revenue": r.Revenue, "score": fmt.Sprintf("R%d F%d M%d", r.R, r.F, r.M)})
				}
				rowsSortDesc(rows, "revenue")
				sum := []biKV{bkv("Pelanggan dianalisis", len(data), "int")}
				segs := make([]string, 0, len(segN))
				for k := range segN {
					segs = append(segs, k)
				}
				sort.Strings(segs)
				for _, k := range segs {
					sum = append(sum, bkv(fmt.Sprintf("%s: %d pelanggan", k, segN[k]), fmtMoney2(segV[k]), "money"))
				}
				return &biResult{Columns: []biCol{bcol("name", "Pelanggan", "text"), bcol("segment", "Segmen", "text"), bcol("days", "Hari sejak beli", "int"), bcol("orders", "Order 12 bln", "int"), bcol("revenue", "Nilai 12 bln", "money"), bcol("score", "Skor", "text")},
					Rows: rows, Summary: sum, Notes: []string{"Skor 1-5 berbasis peringkat (kuintil) di antara pelanggan yang pernah bertransaksi."}}, nil
			}},
		biReport{ID: "an-abc", Title: "Analisis ABC Produk", Category: "analytics", Menus: []string{"sd-reports", "products"}, Params: rangeParams(),
			Description: "Produk diurutkan menurut kontribusi penjualan: A (hingga 80%), B (80-95%), C (sisanya).",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				from, to := p.date("from", addDays(ymd(todayWIB()), -364)), p.date("to", ymd(todayWIB()))
				data, total, err := h.abcData(ctx, from, to)
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				cn, cv := map[string]int{}, map[string]float64{}
				for _, r := range data {
					cn[r.Class]++
					cv[r.Class] += r.Revenue
					rows = append(rows, map[string]any{"name": r.Name, "class": r.Class, "revenue": r.Revenue, "share": r.Share, "cum": r.Cum})
				}
				return &biResult{Columns: []biCol{bcol("name", "Produk", "text"), bcol("class", "Kelas", "text"), bcol("revenue", "Penjualan", "money"), bcol("share", "Kontribusi %", "pct"), bcol("cum", "Kumulatif %", "pct")},
					Rows: rows, Summary: []biKV{bkv("Total penjualan", fmtMoney2(total), "money"), bkv(fmt.Sprintf("Kelas A: %d produk", cn["A"]), fmtMoney2(cv["A"]), "money"), bkv(fmt.Sprintf("Kelas B: %d produk", cn["B"]), fmtMoney2(cv["B"]), "money"), bkv(fmt.Sprintf("Kelas C: %d produk", cn["C"]), fmtMoney2(cv["C"]), "money")}}, nil
			}},
		biReport{ID: "an-anomaly", Title: "Deteksi Anomali", Category: "analytics", Menus: []string{"sd-reports", "sales-orders", "sd-invoices"},
			Description: "Penjualan bulanan, diskon SO, dan nilai invoice yang menyimpang (z-score / IQR) pada 12 bulan terakhir.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				s, err := h.loadBiSettings(ctx)
				if err != nil {
					return nil, err
				}
				rows, err := h.anomalyData(ctx, s.AnomalyZ)
				if err != nil {
					return nil, err
				}
				return &biResult{Columns: []biCol{bcol("type", "Jenis", "text"), bcol("ref", "Referensi", "text"), bcol("date", "Tanggal", "date"), bcol("value", "Nilai", "num"), bcol("expected", "Pembanding", "num"), bcol("score", "Skor", "num"), bcol("note", "Catatan", "text")},
					Rows: rows, Summary: []biKV{bkv("Temuan anomali", len(rows), "int"), bkv("Ambang z-score", s.AnomalyZ, "num")}, Notes: []string{"Anomali adalah indikasi untuk diperiksa, bukan bukti kesalahan."}}, nil
			}},
		biReport{ID: "an-correlation", Title: "Hubungan Antar Indikator (Korelasi)", Category: "analytics", Menus: []string{"sd-reports", "crm-tickets", "crm-leads"},
			Description: "Korelasi Pearson antara dua deret bulanan, mis. penjualan vs keluhan.",
			Params: []biParam{{Key: "a", Label: "Indikator A", Type: "select", Options: seriesOpts, Default: "revenue"}, {Key: "b", Label: "Indikator B", Type: "select", Options: seriesOpts, Default: "complaints"}, months},
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				a, b := p.str("a", "revenue"), p.str("b", "complaints")
				if seriesLabels[a] == "" || seriesLabels[b] == "" {
					return nil, fmt.Errorf("indikator tidak dikenal")
				}
				labels, ser, err := h.monthlySeries(ctx, int(p.num("months", 12)))
				if err != nil {
					return nil, err
				}
				r := pearson(ser[a], ser[b])
				interp := "hubungan lemah/tidak jelas"
				switch ar := math.Abs(r); {
				case ar >= 0.7:
					interp = "hubungan kuat"
				case ar >= 0.4:
					interp = "hubungan sedang"
				}
				if r > 0 {
					interp += " (searah)"
				} else if r < 0 {
					interp += " (berlawanan arah)"
				}
				rows := []map[string]any{}
				for i, l := range labels {
					rows = append(rows, map[string]any{"month": l, "a": ser[a][i], "b": ser[b][i]})
				}
				return &biResult{Columns: []biCol{bcol("month", "Bulan", "text"), bcol("a", seriesLabels[a], "num"), bcol("b", seriesLabels[b], "num")}, Rows: rows,
					Summary: []biKV{bkv("Koefisien korelasi (r)", fmtMoney2(r*100)/100, "num"), bkv("Interpretasi", interp, "text"), bkv("Jumlah bulan", len(labels), "int")},
					Chart:   &biChart{Type: "line", XKey: "month", Series: []biCol{bcol("a", seriesLabels[a], "num"), bcol("b", seriesLabels[b], "num")}},
					Notes:   []string{"Korelasi tidak membuktikan sebab-akibat; uji lebih lanjut sebelum mengambil keputusan."}}, nil
			}},
	)
}

/* ------------------------------ rekomendasi & keputusan ------------------------------ */

type insight struct {
	ID             string `json:"id"`
	Area           string `json:"area"`
	Severity       string `json:"severity"` // high | medium | info
	Finding        string `json:"finding"`
	Recommendation string `json:"recommendation"`
	Metric         string `json:"metric"`
}

// Insights: GET /api/bi/analytics/insights — temuan dan rekomendasi berbasis aturan dari data terkini.
func (h *Handler) Insights(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadBiSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	out := []insight{}
	labels, ser, err := h.monthlySeries(r.Context(), 12)
	if err != nil {
		serverError(w, err)
		return
	}
	rev := ser["revenue"]
	n := len(rev)
	if n >= 4 && rev[n-1] < rev[n-2] && rev[n-2] < rev[n-3] && rev[n-3] > 0 {
		out = append(out, insight{"trend-down", "Penjualan", "high", fmt.Sprintf("Penjualan bersih turun 3 bulan berturut-turut (%s → %s).", labels[n-3], labels[n-1]), "Tinjau harga, ketersediaan stok, dan efektivitas kampanye; pertimbangkan promosi untuk produk kelas A.", "sales_growth"})
	}
	cp := ser["complaints"]
	if sd := stdOf(cp); sd > 0 && n >= 4 {
		if cp[n-1] > avgOf(cp[:n-1])+sd {
			out = append(out, insight{"complaint-spike", "Layanan pelanggan", "medium", fmt.Sprintf("Keluhan bulan ini (%.0f) di atas rata-rata + 1σ.", cp[n-1]), "Telusuri akar masalah di laporan keluhan dan tetapkan tindakan pencegahan.", "crm_sla"})
		}
	}
	rfm, err := h.rfmData(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	var risk, all float64
	for _, x := range rfm {
		all += x.Revenue
		if x.Segment == "Berisiko" || x.Segment == "Hibernasi" {
			risk += x.Revenue
		}
	}
	if all > 0 && pctOf(risk, all) > 20 {
		out = append(out, insight{"rfm-risk", "Pelanggan", "high", fmt.Sprintf("%.0f%% nilai penjualan 12 bulan berasal dari pelanggan berisiko/hibernasi.", pctOf(risk, all)), "Susun rencana retensi (menu Customer Retention) dan hubungi pelanggan prioritas.", "sales_revenue"})
	}
	abc, tot, err := h.abcData(r.Context(), addDays(ymd(todayWIB()), -364), ymd(todayWIB()))
	if err != nil {
		serverError(w, err)
		return
	}
	if len(abc) >= 3 && tot > 0 && pctOf(abc[0].Revenue+abc[1].Revenue+abc[2].Revenue, tot) > 60 {
		out = append(out, insight{"abc-concentration", "Produk", "medium", "Tiga produk teratas menyumbang lebih dari 60% penjualan.", "Kurangi ketergantungan: kembangkan produk pendamping dan amankan pasokan produk kelas A.", ""})
	}
	an, err := h.anomalyData(r.Context(), s.AnomalyZ)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(an) > 0 {
		out = append(out, insight{"anomaly", "Kontrol", "medium", fmt.Sprintf("%d anomali terdeteksi (penjualan, diskon, atau nilai invoice).", len(an)), "Periksa transaksi pada laporan Deteksi Anomali; pastikan diskon sesuai kewenangan.", ""})
	}
	if m := kpiMetrics["fin_ar_overdue_pct"]; m != nil {
		if o, err := m.Run(h, r.Context(), "", ymd(todayWIB())); err == nil && o.HasData && o.Value > 20 {
			out = append(out, insight{"ar-overdue", "Keuangan", "high", fmt.Sprintf("%.0f%% piutang berjalan sudah jatuh tempo.", o.Value), "Intensifkan penagihan pelanggan dengan umur piutang >30 hari dan tinjau limit kredit.", "fin_ar_overdue_pct"})
		}
	}
	mv, err := h.movesByProduct(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	var slow, inv float64
	for _, ms := range mv {
		st := biReplay(ms, "0000-01-01", today)
		if st.CloseQty <= 0 {
			continue
		}
		inv += st.CloseVal
		last := firstNonEmpty(st.LastOut, st.LastIn)
		if last == "" || daysBetween(last, today) >= 90 {
			slow += st.CloseVal
		}
	}
	if inv > 0 && pctOf(slow, inv) > 15 {
		out = append(out, insight{"slow-moving", "Persediaan", "medium", fmt.Sprintf("%.0f%% nilai persediaan tidak bergerak ≥ 90 hari.", pctOf(slow, inv)), "Rencanakan promosi/bundling, hentikan pembelian ulang, dan evaluasi titik pemesanan ulang.", "inv_turnover"})
	}
	if len(out) == 0 {
		out = append(out, insight{"none", "Umum", "info", "Tidak ada temuan menonjol berdasarkan aturan yang berlaku.", "Pertahankan pemantauan KPI rutin.", ""})
	}
	writeJSON(w, http.StatusOK, out)
}

type decisionInput struct {
	Title          string `json:"title"`
	Finding        string `json:"finding"`
	Recommendation string `json:"recommendation"`
	Decision       string `json:"decision"`
	OwnerName      string `json:"ownerName"`
	ReviewDate     string `json:"reviewDate"`
	MetricKey      string `json:"metricKey"`
}

// ListDecisions: GET /api/bi/decisions
func (h *Handler) ListDecisions(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colBiDecisions)
	if err != nil {
		serverError(w, err)
		return
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

// CreateDecision: POST /api/bi/decisions — mencatat keputusan dan nilai dasar (baseline) metrik pemantauan.
func (h *Handler) CreateDecision(w http.ResponseWriter, r *http.Request) {
	var in decisionInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Title, in.Finding, in.Recommendation, in.Decision, in.OwnerName, in.ReviewDate, in.MetricKey = t(in.Title), t(in.Finding), t(in.Recommendation), t(in.Decision), t(in.OwnerName), t(in.ReviewDate), t(in.MetricKey)
	switch {
	case in.Title == "" || len(in.Title) > 200 || in.Decision == "" || len(in.Decision) > 1500 || len(in.Finding) > 1500 || len(in.Recommendation) > 1500:
		writeError(w, http.StatusBadRequest, "judul dan keputusan wajib; temuan/rekomendasi/keputusan maks 1500 karakter")
		return
	case in.OwnerName == "" || len(in.OwnerName) > 100:
		writeError(w, http.StatusBadRequest, "penanggung jawab wajib diisi")
		return
	case !okDate(in.ReviewDate) || in.ReviewDate < ymd(todayWIB()):
		writeError(w, http.StatusBadRequest, "tanggal tinjauan hasil wajib (YYYY-MM-DD, tidak di masa lalu)")
		return
	case in.MetricKey != "" && kpiMetrics[in.MetricKey] == nil:
		writeError(w, http.StatusBadRequest, "metrik pemantauan tidak dikenal")
		return
	}
	d := map[string]any{"title": in.Title, "finding": in.Finding, "recommendation": in.Recommendation, "decision": in.Decision, "ownerName": in.OwnerName, "reviewDate": in.ReviewDate, "metricKey": in.MetricKey, "status": "planned"}
	if in.MetricKey != "" {
		today := ymd(todayWIB())
		from, to := addDays(today, -29), today
		o, err := kpiMetrics[in.MetricKey].Run(h, r.Context(), from, to)
		if err != nil {
			writeError(w, http.StatusBadRequest, "gagal mengambil nilai dasar metrik: "+err.Error())
			return
		}
		d["baselineValue"], d["baselineHasData"], d["baselinePeriod"] = o.Value, o.HasData, from+" s.d. "+to
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.FS.Collection(colBiDecisions).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// ReviewDecision: POST /api/bi/decisions/{id}/review {status, outcomeNote} — mengukur efek keputusan terhadap metrik.
func (h *Handler) ReviewDecision(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status      string `json:"status"` // implemented | reviewed | dropped
		OutcomeNote string `json:"outcomeNote"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Status, in.OutcomeNote = strings.TrimSpace(in.Status), strings.TrimSpace(in.OutcomeNote)
	if !inStrs([]string{"implemented", "reviewed", "dropped"}, in.Status) || len(in.OutcomeNote) > 1500 || (in.Status != "implemented" && in.OutcomeNote == "") {
		writeError(w, http.StatusBadRequest, "status harus implemented/reviewed/dropped; catatan hasil wajib untuk reviewed/dropped (maks 1500 karakter)")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colBiDecisions, "keputusan tidak ditemukan")
	if !ok {
		return
	}
	ups := []firestore.Update{{Path: "status", Value: in.Status}, {Path: "outcomeNote", Value: in.OutcomeNote}, {Path: "updatedAt", Value: time.Now()}}
	if in.Status == "reviewed" && strField(d, "metricKey") != "" {
		m := kpiMetrics[strField(d, "metricKey")]
		today := ymd(todayWIB())
		o, err := m.Run(h, r.Context(), addDays(today, -29), today)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		base, now := toFloat(d["baselineValue"]), o.Value
		eff := "tidak ada data"
		if o.HasData && d["baselineHasData"] == true {
			better := now > base
			if m.Direction == "lower" {
				better = now < base
			}
			switch {
			case math.Abs(now-base) < 1e-9:
				eff = "tidak berubah"
			case better:
				eff = "membaik"
			default:
				eff = "memburuk"
			}
		}
		ups = append(ups, firestore.Update{Path: "reviewValue", Value: now}, firestore.Update{Path: "reviewHasData", Value: o.HasData}, firestore.Update{Path: "effectiveness", Value: eff}, firestore.Update{Path: "reviewedAt", Value: time.Now()})
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteDecision: DELETE /api/bi/decisions/{id} (Manager/Admin)
func (h *Handler) DeleteDecision(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colBiDecisions, "keputusan tidak ditemukan")
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
