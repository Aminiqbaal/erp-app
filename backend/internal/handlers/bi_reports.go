package handlers

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// 10.2 Operational Reports, 10.4 Sales & Inventory Reports, dan pemeriksaan kualitas data (10.5).

type invLayer struct {
	date      string
	qty, cost float64
}

type invStat struct {
	OpenQty, OpenVal, CloseQty, CloseVal, InQty, OutQty, InVal, OutVal float64
	LastOut, LastIn                                                    string
	Layers                                                             []invLayer
	Moves                                                              int
}

func sortMoves(ms []map[string]any) {
	sort.SliceStable(ms, func(i, j int) bool {
		if a, b := strField(ms[i], "date"), strField(ms[j], "date"); a != b {
			return a < b
		}
		ti, _ := ms[i]["createdAt"].(interface{ UnixNano() int64 })
		tj, _ := ms[j]["createdAt"].(interface{ UnixNano() int64 })
		if ti != nil && tj != nil {
			return ti.UnixNano() < tj.UnixNano()
		}
		return false
	})
}

// biReplay memutar mutasi stok sebuah produk (FIFO): saldo awal/akhir periode, masuk/keluar, dan lapisan tersisa.
func biReplay(moves []map[string]any, from, to string) invStat {
	var st invStat
	var layers []invLayer
	sum := func() (q, v float64) {
		for _, l := range layers {
			q += l.qty
			v += l.qty * l.cost
		}
		return
	}
	openDone := false
	for _, m := range moves {
		if m["affectsTotal"] != true {
			continue
		}
		d := strField(m, "date")
		if !openDone && d >= from {
			st.OpenQty, st.OpenVal = sum()
			openDone = true
		}
		if d > to {
			break
		}
		q, cost := toFloat(m["signedQty"]), toFloat(m["unitCost"])
		inRange := d >= from
		st.Moves++
		if q > 0 {
			layers = append(layers, invLayer{d, q, cost})
			if inRange {
				st.InQty += q
				st.InVal += q * cost
			}
			st.LastIn = d
		} else if q < 0 {
			need, val := -q, 0.0
			for need > 0 && len(layers) > 0 {
				take := layers[0].qty
				if take > need {
					take = need
				}
				val += take * layers[0].cost
				layers[0].qty -= take
				need -= take
				if layers[0].qty <= 1e-9 {
					layers = layers[1:]
				}
			}
			val += need * cost
			if inRange {
				st.OutQty += -q
				st.OutVal += val
			}
			st.LastOut = d
		}
	}
	if !openDone {
		st.OpenQty, st.OpenVal = sum()
	}
	st.CloseQty, st.CloseVal = sum()
	st.Layers = layers
	return st
}

func (h *Handler) movesByProduct(ctx context.Context) (map[string][]map[string]any, error) {
	list, err := h.listDocs(ctx, colStockMoves)
	if err != nil {
		return nil, err
	}
	out := map[string][]map[string]any{}
	for _, m := range list {
		pid := strField(m, "productId")
		out[pid] = append(out[pid], m)
	}
	for _, ms := range out {
		sortMoves(ms)
	}
	return out, nil
}

func defaultFrom() string { return ymd(todayWIB())[:7] + "-01" }

func periodSelect() biParam {
	return biParam{Key: "period", Label: "Periode", Type: "period", Options: []biOpt{
		{"", "Kustom (dari–sampai)"}, {"this_month", "Bulan ini"}, {"last_month", "Bulan lalu"}, {"this_quarter", "Kuartal ini"}, {"last_quarter", "Kuartal lalu"},
		{"ytd", "Tahun berjalan"}, {"last_year", "Tahun lalu"}, {"last_30d", "30 hari terakhir"}, {"last_90d", "90 hari terakhir"}, {"last_12m", "12 bulan terakhir"},
	}}
}

func rangeParams() []biParam {
	return []biParam{periodSelect(), {Key: "from", Label: "Dari", Type: "date"}, {Key: "to", Label: "Sampai", Type: "date"}}
}

func rowsSortDesc(rows []map[string]any, key string) {
	sort.SliceStable(rows, func(i, j int) bool { return toFloat(rows[i][key]) > toFloat(rows[j][key]) })
}

func init() {
	biReports = append(biReports,
		biReport{ID: "ops-open-so", Title: "Sales Order Outstanding (belum terkirim)", Category: "ops", Menus: []string{"sales-orders", "sd-delivery", "sd-reports"},
			Description: "SO disetujui yang masih memiliki sisa qty untuk dikirim; keterlambatan terhadap tanggal kirim.",
			Params:      []biParam{{Key: "onlyOverdue", Label: "Tampilkan", Type: "select", Options: []biOpt{{"", "Semua outstanding"}, {"1", "Hanya yang terlambat"}}}},
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				sos, err := h.listDocs(ctx, colSO)
				if err != nil {
					return nil, err
				}
				today := ymd(todayWIB())
				rows := []map[string]any{}
				var rest, val float64
				for _, so := range sos {
					if st := strField(so, "status"); st != "approved" && st != "in_delivery" {
						continue
					}
					var ord, del float64
					for _, it := range anyList(so["items"]) {
						ord += toFloat(it["qty"])
						del += toFloat(it["delivered"])
					}
					if ord-del <= 0 {
						continue
					}
					od := 0
					if dd := strField(so, "deliveryDate"); dd != "" && dd < today {
						od = daysBetween(dd, today)
					}
					if p.str("onlyOverdue", "") == "1" && od == 0 {
						continue
					}
					rest += ord - del
					val += toFloat(so["total"])
					rows = append(rows, map[string]any{"soNumber": strField(so, "soNumber"), "customerName": strField(so, "customerName"), "orderDate": strField(so, "orderDate"), "deliveryDate": strField(so, "deliveryDate"),
						"status": strField(so, "status"), "ordered": ord, "delivered": del, "remaining": ord - del, "total": toFloat(so["total"]), "overdueDays": int64(od)})
				}
				rowsSortDesc(rows, "overdueDays")
				return &biResult{Columns: []biCol{bcol("soNumber", "No. SO", "text"), bcol("customerName", "Customer", "text"), bcol("orderDate", "Tanggal", "date"), bcol("deliveryDate", "Tgl kirim", "date"), bcol("status", "Status", "text"),
					bcol("ordered", "Dipesan", "int"), bcol("delivered", "Terkirim", "int"), bcol("remaining", "Sisa", "int"), bcol("total", "Nilai SO", "money"), bcol("overdueDays", "Terlambat (hari)", "int")},
					Rows: rows, Summary: []biKV{bkv("Jumlah SO", len(rows), "int"), bkv("Sisa qty", rest, "int"), bkv("Nilai SO", val, "money")}}, nil
			}},
		biReport{ID: "ops-so-unbilled", Title: "Pengiriman Belum Ditagih", Category: "ops", Menus: []string{"sd-invoices", "sales-orders", "fin-apar"},
			Description: "SO yang sudah terkirim tetapi belum seluruhnya ditagih.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				sos, err := h.listDocs(ctx, colSO)
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				var tot float64
				for _, so := range sos {
					if !inStrs([]string{"approved", "in_delivery", "delivered", "closed"}, strField(so, "status")) {
						continue
					}
					var dq, iq, v float64
					for _, it := range anyList(so["items"]) {
						if u := toFloat(it["delivered"]) - toFloat(it["invoiced"]); u > 0 {
							dq += toFloat(it["delivered"])
							iq += toFloat(it["invoiced"])
							v += u * toFloat(it["price"])
						}
					}
					if v <= 0 {
						continue
					}
					tot += v
					rows = append(rows, map[string]any{"soNumber": strField(so, "soNumber"), "customerName": strField(so, "customerName"), "orderDate": strField(so, "orderDate"), "delivered": dq, "invoiced": iq, "unbilledValue": fmtMoney2(v)})
				}
				rowsSortDesc(rows, "unbilledValue")
				return &biResult{Columns: []biCol{bcol("soNumber", "No. SO", "text"), bcol("customerName", "Customer", "text"), bcol("orderDate", "Tgl SO", "date"), bcol("delivered", "Qty terkirim", "int"), bcol("invoiced", "Qty ditagih", "int"), bcol("unbilledValue", "Nilai belum ditagih (tanpa pajak)", "money")},
					Rows: rows, Summary: []biKV{bkv("Jumlah SO", len(rows), "int"), bkv("Total belum ditagih", fmtMoney2(tot), "money")}}, nil
			}},
		biReport{ID: "ops-ar-overdue", Title: "Piutang Jatuh Tempo", Category: "ops", Menus: []string{"fin-apar", "sd-invoices"},
			Description: "Invoice penjualan yang melewati jatuh tempo dan masih memiliki sisa piutang.",
			Params:      []biParam{{Key: "asOf", Label: "Per tanggal", Type: "date"}},
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				asOf := p.date("asOf", ymd(todayWIB()))
				list, err := h.listDocs(ctx, colARInvoices)
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				var tot float64
				for _, inv := range list {
					if st := strField(inv, "status"); (st != "issued" && st != "partial") || strField(inv, "dueDate") == "" || strField(inv, "dueDate") >= asOf || toFloat(inv["outstanding"]) <= 0 {
						continue
					}
					d := daysBetween(strField(inv, "dueDate"), asOf)
					b := "1-30"
					switch {
					case d > 90:
						b = ">90"
					case d > 60:
						b = "61-90"
					case d > 30:
						b = "31-60"
					}
					tot += toFloat(inv["outstanding"])
					rows = append(rows, map[string]any{"invoiceNumber": strField(inv, "invoiceNumber"), "customerName": strField(inv, "customerName"), "invoiceDate": strField(inv, "invoiceDate"), "dueDate": strField(inv, "dueDate"),
						"daysOverdue": int64(d), "bucket": b, "total": toFloat(inv["total"]), "outstanding": toFloat(inv["outstanding"])})
				}
				rowsSortDesc(rows, "daysOverdue")
				return &biResult{Columns: []biCol{bcol("invoiceNumber", "No. invoice", "text"), bcol("customerName", "Customer", "text"), bcol("invoiceDate", "Tgl invoice", "date"), bcol("dueDate", "Jatuh tempo", "date"), bcol("daysOverdue", "Terlambat (hari)", "int"), bcol("bucket", "Umur", "text"), bcol("total", "Total", "money"), bcol("outstanding", "Sisa piutang", "money")},
					Rows: rows, Summary: []biKV{bkv("Jumlah invoice", len(rows), "int"), bkv("Total piutang jatuh tempo", fmtMoney2(tot), "money")}}, nil
			}},
		biReport{ID: "ops-ap-overdue", Title: "Hutang Jatuh Tempo", Category: "ops", Menus: []string{"fin-apar", "proc-invoices"},
			Description: "Invoice supplier terposting yang melewati jatuh tempo dan belum lunas.",
			Params:      []biParam{{Key: "asOf", Label: "Per tanggal", Type: "date"}},
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				asOf := p.date("asOf", ymd(todayWIB()))
				list, err := h.listDocs(ctx, colPInvoices)
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				var tot float64
				for _, inv := range list {
					if strField(inv, "status") != "posted" || strField(inv, "dueDate") == "" || strField(inv, "dueDate") >= asOf || toFloat(inv["outstanding"]) <= 0 {
						continue
					}
					tot += toFloat(inv["outstanding"])
					rows = append(rows, map[string]any{"invoiceNumber": firstNonEmpty(strField(inv, "supplierInvoiceNumber"), strField(inv, "invoiceNumber")), "supplierName": strField(inv, "supplierName"), "invoiceDate": strField(inv, "invoiceDate"),
						"dueDate": strField(inv, "dueDate"), "daysOverdue": int64(daysBetween(strField(inv, "dueDate"), asOf)), "total": toFloat(inv["total"]), "outstanding": toFloat(inv["outstanding"])})
				}
				rowsSortDesc(rows, "daysOverdue")
				return &biResult{Columns: []biCol{bcol("invoiceNumber", "No. invoice supplier", "text"), bcol("supplierName", "Supplier", "text"), bcol("invoiceDate", "Tgl invoice", "date"), bcol("dueDate", "Jatuh tempo", "date"), bcol("daysOverdue", "Terlambat (hari)", "int"), bcol("total", "Total", "money"), bcol("outstanding", "Sisa hutang", "money")},
					Rows: rows, Summary: []biKV{bkv("Jumlah invoice", len(rows), "int"), bkv("Total hutang jatuh tempo", fmtMoney2(tot), "money")}}, nil
			}},
		biReport{ID: "ops-open-po", Title: "Purchase Order Outstanding", Category: "ops", Menus: []string{"purchase-orders", "proc-receipts"},
			Description: "PO yang masih terbuka (belum diterima penuh) dan keterlambatan terhadap tanggal harapan.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				list, err := h.listDocs(ctx, colPO)
				if err != nil {
					return nil, err
				}
				today := ymd(todayWIB())
				rows := []map[string]any{}
				var tot float64
				for _, po := range list {
					if !inStrs(poCommitStatuses, strField(po, "status")) {
						continue
					}
					var q, rq float64
					for _, it := range anyList(po["items"]) {
						q += toFloat(it["qty"])
						rq += toFloat(it["receivedQty"])
					}
					if q > 0 && rq >= q {
						continue
					}
					od := 0
					if ed := strField(po, "expectedDate"); ed != "" && ed < today {
						od = daysBetween(ed, today)
					}
					tot += toFloat(po["total"])
					rows = append(rows, map[string]any{"poNumber": strField(po, "poNumber"), "supplierName": strField(po, "supplierName"), "orderDate": strField(po, "orderDate"), "expectedDate": strField(po, "expectedDate"),
						"status": strField(po, "status"), "receivedPct": pctOf(rq, q), "total": toFloat(po["total"]), "invoicedTotal": toFloat(po["invoicedTotal"]), "overdueDays": int64(od)})
				}
				rowsSortDesc(rows, "overdueDays")
				return &biResult{Columns: []biCol{bcol("poNumber", "No. PO", "text"), bcol("supplierName", "Supplier", "text"), bcol("orderDate", "Tgl PO", "date"), bcol("expectedDate", "Tgl harapan", "date"), bcol("status", "Status", "text"), bcol("receivedPct", "Diterima", "pct"),
					bcol("total", "Nilai PO", "money"), bcol("invoicedTotal", "Ditagih", "money"), bcol("overdueDays", "Terlambat (hari)", "int")},
					Rows: rows, Summary: []biKV{bkv("Jumlah PO terbuka", len(rows), "int"), bkv("Nilai PO terbuka", fmtMoney2(tot), "money")}}, nil
			}},
		biReport{ID: "ops-do-exceptions", Title: "Pengecualian Pengiriman (DO)", Category: "ops", Menus: []string{"sd-delivery", "log-shipments"},
			Description: "DO yang lewat rencana kirim namun belum dikirim, dan DO terkirim tanpa bukti serah terima > 3 hari.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				list, err := h.listDocs(ctx, colDO)
				if err != nil {
					return nil, err
				}
				today := ymd(todayWIB())
				rows := []map[string]any{}
				for _, d := range list {
					st, issue, late := strField(d, "status"), "", 0
					switch {
					case inStrs([]string{"draft", "picking", "packed"}, st) && strField(d, "plannedDate") < today:
						issue, late = "Lewat rencana kirim, belum dikirim", daysBetween(strField(d, "plannedDate"), today)
					case st == "shipped" && strField(d, "shippedDate") != "" && daysBetween(strField(d, "shippedDate"), today) > 3:
						issue, late = "Terkirim tanpa bukti serah terima", daysBetween(strField(d, "shippedDate"), today)
					default:
						continue
					}
					rows = append(rows, map[string]any{"doNumber": strField(d, "doNumber"), "soNumber": strField(d, "soNumber"), "customerName": strField(d, "customerName"), "plannedDate": strField(d, "plannedDate"), "status": st, "issue": issue, "daysLate": int64(late)})
				}
				rowsSortDesc(rows, "daysLate")
				return &biResult{Columns: []biCol{bcol("doNumber", "No. DO", "text"), bcol("soNumber", "SO", "text"), bcol("customerName", "Customer", "text"), bcol("plannedDate", "Rencana kirim", "date"), bcol("status", "Status", "text"), bcol("issue", "Masalah", "text"), bcol("daysLate", "Hari", "int")},
					Rows: rows, Summary: []biKV{bkv("Jumlah pengecualian", len(rows), "int")}}, nil
			}},
		biReport{ID: "ops-tickets-open", Title: "Ticket Keluhan Terbuka & SLA", Category: "ops", Menus: []string{"crm-tickets"},
			Description: "Ticket yang belum selesai beserta status SLA dan sisa waktu.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				list, err := h.listDocs(ctx, colTickets)
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				breached := 0
				for _, t := range list {
					if !inStrs(ticketOpenStatuses, strField(t, "status")) {
						continue
					}
					ticketTime(t)
					if t["slaState"] == "breached" {
						breached++
					}
					rows = append(rows, map[string]any{"ticketNumber": strField(t, "ticketNumber"), "customerName": strField(t, "customerName"), "subject": strField(t, "subject"), "priority": strField(t, "priority"), "team": strField(t, "team"),
						"assignee": strField(t, "assignee"), "status": strField(t, "status"), "slaState": strField(t, "slaState"), "remainingHours": toFloat(t["remainingHours"])})
				}
				sort.SliceStable(rows, func(i, j int) bool { return toFloat(rows[i]["remainingHours"]) < toFloat(rows[j]["remainingHours"]) })
				return &biResult{Columns: []biCol{bcol("ticketNumber", "No. ticket", "text"), bcol("customerName", "Customer", "text"), bcol("subject", "Subjek", "text"), bcol("priority", "Prioritas", "text"), bcol("team", "Tim", "text"), bcol("assignee", "PIC", "text"),
					bcol("status", "Status", "text"), bcol("slaState", "SLA", "text"), bcol("remainingHours", "Sisa jam", "num")},
					Rows: rows, Summary: []biKV{bkv("Ticket terbuka", len(rows), "int"), bkv("SLA terlewat", breached, "int")}}, nil
			}},
		biReport{ID: "ops-tasks-late", Title: "Task Proyek Terlambat", Category: "ops", Menus: []string{"pm-tasks", "pm-progress"},
			Description: "Task proyek aktif yang melewati tenggat dan belum selesai terverifikasi.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				tasks, err := h.listDocs(ctx, colPmTasks)
				if err != nil {
					return nil, err
				}
				projs, err := h.idMap(ctx, colPmProjects)
				if err != nil {
					return nil, err
				}
				hasChild := map[string]bool{}
				for _, t := range tasks {
					if pid := strField(t, "parentId"); pid != "" {
						hasChild[pid] = true
					}
				}
				today := ymd(todayWIB())
				rows := []map[string]any{}
				for _, t := range tasks {
					pr := projs[strField(t, "projectId")]
					if hasChild[strField(t, "id")] || strField(t, "status") == "done" || strField(t, "endDate") >= today || strField(pr, "status") != "active" {
						continue
					}
					rows = append(rows, map[string]any{"project": strField(pr, "projectNumber") + " " + strField(pr, "name"), "wbsCode": strField(t, "wbsCode"), "name": strField(t, "name"), "picName": strField(t, "picName"),
						"endDate": strField(t, "endDate"), "daysLate": int64(daysBetween(strField(t, "endDate"), today)), "verifiedPct": toFloat(t["verifiedPct"]), "status": strField(t, "status")})
				}
				rowsSortDesc(rows, "daysLate")
				return &biResult{Columns: []biCol{bcol("project", "Proyek", "text"), bcol("wbsCode", "WBS", "text"), bcol("name", "Task", "text"), bcol("picName", "PIC", "text"), bcol("endDate", "Tenggat", "date"), bcol("daysLate", "Terlambat (hari)", "int"), bcol("verifiedPct", "Progres terverifikasi", "pct"), bcol("status", "Status", "text")},
					Rows: rows, Summary: []biKV{bkv("Task terlambat", len(rows), "int")}}, nil
			}},
		biReport{ID: "ops-low-stock", Title: "Stok di Bawah Titik Pemesanan Ulang", Category: "ops", Menus: []string{"inv-reorder", "inv-stock"},
			Description: "Produk dengan stok ≤ titik pemesanan ulang yang diatur pada parameter inventory.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				params, err := h.listDocs(ctx, colInvParams)
				if err != nil {
					return nil, err
				}
				prods, err := h.idMap(ctx, "products")
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				for _, ip := range params {
					rp := toFloat(ip["reorderPoint"])
					pr := prods[strField(ip, "id")]
					if rp <= 0 || pr == nil || toFloat(pr["stock"]) > rp {
						continue
					}
					rows = append(rows, map[string]any{"sku": strField(pr, "sku"), "name": strField(pr, "name"), "stock": toFloat(pr["stock"]), "reorderPoint": rp, "safetyStock": toFloat(ip["safetyStock"]), "shortfall": rp - toFloat(pr["stock"])})
				}
				rowsSortDesc(rows, "shortfall")
				return &biResult{Columns: []biCol{bcol("sku", "SKU", "text"), bcol("name", "Produk", "text"), bcol("stock", "Stok", "int"), bcol("reorderPoint", "Titik pesan ulang", "int"), bcol("safetyStock", "Safety stock", "int"), bcol("shortfall", "Kekurangan", "int")},
					Rows: rows, Summary: []biKV{bkv("Produk perlu dipesan ulang", len(rows), "int")}}, nil
			}},
		biReport{ID: "ops-approvals-pending", Title: "Dokumen Menunggu Approval", Category: "ops", Menus: []string{"proc-approvals"},
			Description: "Seluruh dokumen lintas modul yang sedang menunggu persetujuan.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				today := ymd(todayWIB())
				rows := []map[string]any{}
				for typ, k := range procKinds {
					list, err := h.docsWhere(ctx, k.Col, "status", "pending_approval")
					if err != nil {
						return nil, err
					}
					for _, d := range list {
						created := dateOf(d, "createdAt")
						rows = append(rows, map[string]any{"type": typ, "number": strField(d, k.Number), "title": procTitle(typ, d), "amount": procAmount(typ, d), "createdByName": strField(d, "createdByName"), "createdAt": created, "waitingDays": int64(daysBetween(created, today))})
					}
				}
				rowsSortDesc(rows, "waitingDays")
				return &biResult{Columns: []biCol{bcol("type", "Jenis", "text"), bcol("number", "Nomor", "text"), bcol("title", "Uraian", "text"), bcol("amount", "Nilai", "money"), bcol("createdByName", "Pengaju", "text"), bcol("createdAt", "Diajukan", "date"), bcol("waitingDays", "Menunggu (hari)", "int")},
					Rows: rows, Summary: []biKV{bkv("Dokumen menunggu", len(rows), "int")}}, nil
			}},

		biReport{ID: "sales-summary", Title: "Laporan Penjualan", Category: "salesinv", Menus: []string{"sd-reports", "sales-orders", "sd-invoices"},
			Description: "Pesanan, pengiriman, invoice, retur, dan penjualan bersih per periode/produk/pelanggan/wilayah/sales, dengan pembanding periode sebelumnya.",
			Params: append(rangeParams(), biParam{Key: "groupBy", Label: "Analisis per", Type: "select", Default: "product", Options: []biOpt{{"period", "Bulan"}, {"product", "Produk"}, {"customer", "Pelanggan"}, {"region", "Wilayah"}, {"sales", "Sales"}}}),
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				from, to := p.date("from", defaultFrom()), p.date("to", ymd(todayWIB()))
				if to < from {
					return nil, fmt.Errorf("tanggal akhir tidak boleh sebelum tanggal awal")
				}
				kind := p.str("groupBy", "product")
				if !inStrs([]string{"period", "product", "customer", "region", "sales"}, kind) {
					return nil, fmt.Errorf("analisis per tidak valid")
				}
				pd, err := h.loadPerfDataCtx(ctx)
				if err != nil {
					return nil, err
				}
				book, tot := pd.aggregate(kind, from, to)
				pf, pt := prevRange(from, to)
				pbook, ptot := pd.aggregate(kind, pf, pt)
				rows := []map[string]any{}
				for _, a := range book.rows {
					m := aggMap(a, "order_value")
					prev := 0.0
					if pa := pbook.rows[a.Key]; pa != nil {
						prev = pa.Orders
					}
					m["prevOrderValue"], m["growthPct"] = fmtMoney2(prev), 0.0
					if prev != 0 {
						m["growthPct"] = pctOf(a.Orders-prev, prev)
					}
					rows = append(rows, m)
				}
				if kind == "period" {
					sort.SliceStable(rows, func(i, j int) bool { return strField(rows[i], "key") < strField(rows[j], "key") })
				} else {
					rowsSortDesc(rows, "orderValue")
				}
				g := 0.0
				if ptot.Orders != 0 {
					g = pctOf(tot.Orders-ptot.Orders, ptot.Orders)
				}
				return &biResult{Columns: []biCol{bcol("label", map[string]string{"period": "Bulan", "product": "Produk", "customer": "Pelanggan", "region": "Wilayah", "sales": "Sales"}[kind], "text"), bcol("orderCount", "Jml SO", "int"), bcol("orderValue", "Nilai pesanan", "money"),
					bcol("prevOrderValue", "Periode lalu", "money"), bcol("growthPct", "Pertumbuhan", "pct"), bcol("deliveredValue", "Nilai kirim", "money"), bcol("invoicedValue", "Invoice", "money"), bcol("returnsValue", "Retur/CN", "money"), bcol("netSales", "Penjualan bersih", "money")},
					Rows: rows, Summary: []biKV{bkv("Nilai pesanan", fmtMoney2(tot.Orders), "money"), bkv("Periode sebelumnya ("+pf+" s.d. "+pt+")", fmtMoney2(ptot.Orders), "money"), bkv("Pertumbuhan", g, "pct"), bkv("Penjualan bersih", fmtMoney2(tot.net()), "money"), bkv("Jumlah SO", len(tot.soSet), "int")},
					Chart: &biChart{Type: "bar", XKey: "label", Series: []biCol{bcol("orderValue", "Periode ini", "money"), bcol("prevOrderValue", "Periode lalu", "money")}, Limit: 12},
					Notes: []string{"Nilai tanpa pajak. Pembanding = periode sebelumnya dengan panjang hari yang sama."}}, nil
			}},
		biReport{ID: "sales-returns", Title: "Laporan Retur & Klaim Penjualan", Category: "salesinv", Menus: []string{"sd-returns", "sd-reports"},
			Description: "Retur/klaim pada periode beserta alasan, nilai, dan statusnya.", Params: rangeParams(),
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				from, to := p.date("from", defaultFrom()), p.date("to", ymd(todayWIB()))
				list, err := h.listDocs(ctx, colSReturns)
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				var tot float64
				for _, r := range list {
					d := strField(r, "returnDate")
					if d < from || d > to || strField(r, "status") == "cancelled" {
						continue
					}
					tot += toFloat(r["totalValue"])
					rows = append(rows, map[string]any{"returnNumber": strField(r, "returnNumber"), "returnDate": d, "customerName": strField(r, "customerName"), "soNumber": strField(r, "soNumber"), "kind": strField(r, "kind"), "reasonCode": strField(r, "reasonCode"), "totalValue": toFloat(r["totalValue"]), "status": strField(r, "status")})
				}
				sort.SliceStable(rows, func(i, j int) bool { return strField(rows[i], "returnDate") > strField(rows[j], "returnDate") })
				return &biResult{Columns: []biCol{bcol("returnNumber", "No. retur", "text"), bcol("returnDate", "Tanggal", "date"), bcol("customerName", "Customer", "text"), bcol("soNumber", "SO", "text"), bcol("kind", "Jenis", "text"), bcol("reasonCode", "Alasan", "text"), bcol("totalValue", "Nilai", "money"), bcol("status", "Status", "text")},
					Rows: rows, Summary: []biKV{bkv("Jumlah retur/klaim", len(rows), "int"), bkv("Nilai", fmtMoney2(tot), "money")}}, nil
			}},
		biReport{ID: "inv-stock-movement", Title: "Laporan Pergerakan Stok", Category: "salesinv", Menus: []string{"inv-stock", "inv-warehouse"},
			Description: "Saldo awal, masuk, keluar (harga pokok), dan saldo akhir per produk pada periode (FIFO).", Params: append(rangeParams(), biParam{Key: "productType", Label: "Tipe produk", Type: "text"}),
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				from, to := p.date("from", defaultFrom()), p.date("to", ymd(todayWIB()))
				mv, err := h.movesByProduct(ctx)
				if err != nil {
					return nil, err
				}
				prods, err := h.idMap(ctx, "products")
				if err != nil {
					return nil, err
				}
				ptype := strings.ToLower(p.str("productType", ""))
				rows := []map[string]any{}
				var tin, tout, tclose float64
				for pid, ms := range mv {
					pr := prods[pid]
					if pr == nil || (ptype != "" && strings.ToLower(strField(pr, "productType")) != ptype) {
						continue
					}
					st := biReplay(ms, from, to)
					if st.InQty == 0 && st.OutQty == 0 && st.OpenQty == 0 && st.CloseQty == 0 {
						continue
					}
					tin += st.InVal
					tout += st.OutVal
					tclose += st.CloseVal
					rows = append(rows, map[string]any{"sku": strField(pr, "sku"), "name": strField(pr, "name"), "openQty": st.OpenQty, "inQty": st.InQty, "outQty": st.OutQty, "closeQty": st.CloseQty,
						"inValue": fmtMoney2(st.InVal), "outValue": fmtMoney2(st.OutVal), "closeValue": fmtMoney2(st.CloseVal)})
				}
				rowsSortDesc(rows, "outValue")
				return &biResult{Columns: []biCol{bcol("sku", "SKU", "text"), bcol("name", "Produk", "text"), bcol("openQty", "Saldo awal", "num"), bcol("inQty", "Masuk", "num"), bcol("outQty", "Keluar", "num"), bcol("closeQty", "Saldo akhir", "num"),
					bcol("inValue", "Nilai masuk", "money"), bcol("outValue", "Harga pokok keluar", "money"), bcol("closeValue", "Nilai akhir", "money")},
					Rows: rows, Summary: []biKV{bkv("Nilai masuk", fmtMoney2(tin), "money"), bkv("Harga pokok keluar", fmtMoney2(tout), "money"), bkv("Nilai persediaan akhir", fmtMoney2(tclose), "money")},
					Notes: []string{"Hanya mutasi yang mengubah total stok (transfer antar gudang tidak dihitung)."}}, nil
			}},
		biReport{ID: "inv-slow-moving", Title: "Persediaan Slow-Moving", Category: "salesinv", Menus: []string{"inv-stock"},
			Description: "Produk yang masih berstok tetapi tidak ada pengeluaran selama ≥ N hari.", Params: []biParam{{Key: "days", Label: "Tidak bergerak ≥ (hari)", Type: "number", Default: "90"}},
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				days := int(p.num("days", 90))
				if days < 1 || days > 3650 {
					return nil, fmt.Errorf("jumlah hari 1-3650")
				}
				today := ymd(todayWIB())
				mv, err := h.movesByProduct(ctx)
				if err != nil {
					return nil, err
				}
				prods, err := h.idMap(ctx, "products")
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				var slow, all float64
				for pid, ms := range mv {
					pr := prods[pid]
					st := biReplay(ms, "0000-01-01", today)
					if pr == nil || st.CloseQty <= 0 {
						continue
					}
					all += st.CloseVal
					since := 99999
					if st.LastOut != "" {
						since = daysBetween(st.LastOut, today)
					} else if st.LastIn != "" {
						since = daysBetween(st.LastIn, today)
					}
					if since < days {
						continue
					}
					slow += st.CloseVal
					rows = append(rows, map[string]any{"sku": strField(pr, "sku"), "name": strField(pr, "name"), "stock": st.CloseQty, "value": fmtMoney2(st.CloseVal), "lastIn": st.LastIn, "lastOut": st.LastOut, "daysSinceOut": int64(since)})
				}
				rowsSortDesc(rows, "value")
				return &biResult{Columns: []biCol{bcol("sku", "SKU", "text"), bcol("name", "Produk", "text"), bcol("stock", "Stok", "num"), bcol("value", "Nilai", "money"), bcol("lastIn", "Masuk terakhir", "date"), bcol("lastOut", "Keluar terakhir", "date"), bcol("daysSinceOut", "Hari tanpa keluar", "int")},
					Rows: rows, Summary: []biKV{bkv("Produk slow-moving", len(rows), "int"), bkv("Nilai slow-moving", fmtMoney2(slow), "money"), bkv("Porsi dari total persediaan", pctOf(slow, all), "pct")}}, nil
			}},
		biReport{ID: "inv-aging", Title: "Inventory Aging", Category: "salesinv", Menus: []string{"inv-stock"},
			Description: "Umur persediaan (FIFO) menurut tanggal masuk: 0-30, 31-60, 61-90, 91-180, >180 hari.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				today := ymd(todayWIB())
				mv, err := h.movesByProduct(ctx)
				if err != nil {
					return nil, err
				}
				prods, err := h.idMap(ctx, "products")
				if err != nil {
					return nil, err
				}
				bk := []string{"b0", "b1", "b2", "b3", "b4"}
				tot := map[string]float64{}
				rows := []map[string]any{}
				for pid, ms := range mv {
					pr := prods[pid]
					st := biReplay(ms, "0000-01-01", today)
					if pr == nil || st.CloseQty <= 0 {
						continue
					}
					b := map[string]float64{}
					for _, l := range st.Layers {
						a := daysBetween(l.date, today)
						k := bk[4]
						switch {
						case a <= 30:
							k = bk[0]
						case a <= 60:
							k = bk[1]
						case a <= 90:
							k = bk[2]
						case a <= 180:
							k = bk[3]
						}
						b[k] += l.qty * l.cost
					}
					row := map[string]any{"sku": strField(pr, "sku"), "name": strField(pr, "name"), "qty": st.CloseQty, "value": fmtMoney2(st.CloseVal)}
					for _, k := range bk {
						row[k] = fmtMoney2(b[k])
						tot[k] += b[k]
					}
					rows = append(rows, row)
				}
				rowsSortDesc(rows, "value")
				var all float64
				for _, k := range bk {
					all += tot[k]
				}
				return &biResult{Columns: []biCol{bcol("sku", "SKU", "text"), bcol("name", "Produk", "text"), bcol("qty", "Qty", "num"), bcol("value", "Nilai", "money"), bcol("b0", "0-30 hr", "money"), bcol("b1", "31-60 hr", "money"), bcol("b2", "61-90 hr", "money"), bcol("b3", "91-180 hr", "money"), bcol("b4", ">180 hr", "money")},
					Rows: rows, Summary: []biKV{bkv("Total persediaan", fmtMoney2(all), "money"), bkv("0-30 hari", fmtMoney2(tot["b0"]), "money"), bkv("31-90 hari", fmtMoney2(tot["b1"]+tot["b2"]), "money"), bkv("91-180 hari", fmtMoney2(tot["b3"]), "money"), bkv("> 180 hari", fmtMoney2(tot["b4"]), "money")}}, nil
			}},
		biReport{ID: "inv-turnover", Title: "Perputaran Persediaan", Category: "salesinv", Menus: []string{"inv-stock"},
			Description: "Harga pokok keluar ÷ rata-rata nilai persediaan, dan hari persediaan (days on hand).", Params: rangeParams(),
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				from, to := p.date("from", addDays(ymd(todayWIB()), -89)), p.date("to", ymd(todayWIB()))
				if to < from {
					return nil, fmt.Errorf("tanggal akhir tidak boleh sebelum tanggal awal")
				}
				mv, err := h.movesByProduct(ctx)
				if err != nil {
					return nil, err
				}
				prods, err := h.idMap(ctx, "products")
				if err != nil {
					return nil, err
				}
				n := float64(daysIncl(from, to))
				rows := []map[string]any{}
				var cogs, avgInv float64
				for pid, ms := range mv {
					pr := prods[pid]
					st := biReplay(ms, from, to)
					avg := (st.OpenVal + st.CloseVal) / 2
					if pr == nil || (st.OutVal == 0 && avg == 0) {
						continue
					}
					turn, doh := 0.0, 0.0
					if avg > 0 {
						turn = fmtMoney2(st.OutVal / avg)
						if turn > 0 {
							doh = fmtMoney2(n / turn)
						}
					}
					cogs += st.OutVal
					avgInv += avg
					rows = append(rows, map[string]any{"sku": strField(pr, "sku"), "name": strField(pr, "name"), "cogs": fmtMoney2(st.OutVal), "avgInventory": fmtMoney2(avg), "turnover": turn, "daysOnHand": doh})
				}
				rowsSortDesc(rows, "cogs")
				tt := 0.0
				if avgInv > 0 {
					tt = fmtMoney2(cogs / avgInv)
				}
				return &biResult{Columns: []biCol{bcol("sku", "SKU", "text"), bcol("name", "Produk", "text"), bcol("cogs", "Harga pokok keluar", "money"), bcol("avgInventory", "Rata-rata persediaan", "money"), bcol("turnover", "Perputaran (x)", "num"), bcol("daysOnHand", "Hari persediaan", "num")},
					Rows: rows, Summary: []biKV{bkv("Harga pokok keluar", fmtMoney2(cogs), "money"), bkv("Rata-rata persediaan", fmtMoney2(avgInv), "money"), bkv("Perputaran total (x) pada periode", tt, "num")}}, nil
			}},
		biReport{ID: "inv-stockout-risk", Title: "Risiko Kehabisan Stok", Category: "salesinv", Menus: []string{"inv-stock", "inv-reorder"},
			Description: "Produk dengan cakupan stok (hari) di bawah ambang berdasarkan rata-rata pengeluaran harian.",
			Params:      []biParam{{Key: "coverDays", Label: "Cakupan stok < (hari)", Type: "number", Default: "30"}, {Key: "lookback", Label: "Dasar rata-rata (hari ke belakang)", Type: "number", Default: "90"}},
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				cover, look := p.num("coverDays", 30), int(p.num("lookback", 90))
				if look < 7 || look > 730 || cover < 1 || cover > 365 {
					return nil, fmt.Errorf("cakupan 1-365 hari dan dasar rata-rata 7-730 hari")
				}
				today := ymd(todayWIB())
				from := addDays(today, -look+1)
				mv, err := h.movesByProduct(ctx)
				if err != nil {
					return nil, err
				}
				prods, err := h.idMap(ctx, "products")
				if err != nil {
					return nil, err
				}
				rows := []map[string]any{}
				for pid, ms := range mv {
					pr := prods[pid]
					st := biReplay(ms, from, today)
					if pr == nil || st.OutQty <= 0 {
						continue
					}
					daily := st.OutQty / float64(look)
					stock := toFloat(pr["stock"])
					cd := stock / daily
					if cd >= cover {
						continue
					}
					rows = append(rows, map[string]any{"sku": strField(pr, "sku"), "name": strField(pr, "name"), "stock": stock, "avgDailyOut": fmtMoney2(daily), "coverDays": fmtMoney2(cd), "state": map[bool]string{true: "HABIS", false: "Berisiko"}[stock <= 0]})
				}
				sort.SliceStable(rows, func(i, j int) bool { return toFloat(rows[i]["coverDays"]) < toFloat(rows[j]["coverDays"]) })
				return &biResult{Columns: []biCol{bcol("sku", "SKU", "text"), bcol("name", "Produk", "text"), bcol("stock", "Stok", "num"), bcol("avgDailyOut", "Rata-rata keluar/hari", "num"), bcol("coverDays", "Cakupan (hari)", "num"), bcol("state", "Status", "text")},
					Rows: rows, Summary: []biKV{bkv("Produk berisiko", len(rows), "int")}}, nil
			}},
		biReport{ID: "dq-master-data", Title: "Pemeriksaan Kualitas Data Master", Category: "analytics", Menus: []string{"products", "customers"},
			Description: "Menghitung catatan master yang tidak lengkap atau berpotensi duplikat sebelum dipakai untuk analisis.",
			Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
				prods, err := h.listDocs(ctx, "products")
				if err != nil {
					return nil, err
				}
				custs, err := h.listDocs(ctx, colCustomers)
				if err != nil {
					return nil, err
				}
				sos, err := h.listDocs(ctx, colSO)
				if err != nil {
					return nil, err
				}
				type chk struct {
					entity, name string
					n            int
					sample       []string
				}
				var checks []*chk
				add := func(entity, name string, bad func() []string) {
					s := bad()
					c := &chk{entity: entity, name: name, n: len(s)}
					if len(s) > 5 {
						s = s[:5]
					}
					c.sample = s
					checks = append(checks, c)
				}
				each := func(list []map[string]any, cond func(map[string]any) bool, label func(map[string]any) string) func() []string {
					return func() (o []string) {
						for _, x := range list {
							if cond(x) {
								o = append(o, label(x))
							}
						}
						return
					}
				}
				pname := func(x map[string]any) string { return strField(x, "name") }
				activeCust := func(x map[string]any) bool { st := strField(x, "status"); return st == "" || st == "active" }
				add("Produk", "Tanpa SKU", each(prods, func(x map[string]any) bool { return strField(x, "sku") == "" }, pname))
				add("Produk", "Harga jual 0 / kosong", each(prods, func(x map[string]any) bool { return toFloat(x["price"]) <= 0 }, pname))
				add("Produk", "Tanpa tipe produk", each(prods, func(x map[string]any) bool { return strField(x, "productType") == "" }, pname))
				add("Produk", "Stok negatif", each(prods, func(x map[string]any) bool { return toFloat(x["stock"]) < 0 }, pname))
				seenP := map[string]bool{}
				add("Produk", "Nama produk terduplikasi", each(prods, func(x map[string]any) bool {
					k := strings.ToLower(strings.TrimSpace(strField(x, "name")))
					dup := seenP[k]
					seenP[k] = true
					return dup
				}, pname))
				add("Customer", "Tanpa wilayah", each(custs, func(x map[string]any) bool { return activeCust(x) && strField(x, "region") == "" }, pname))
				add("Customer", "Tanpa status pajak / NPWP untuk PKP", each(custs, func(x map[string]any) bool {
					return activeCust(x) && (strField(x, "taxStatus") == "" || (strField(x, "taxStatus") == "pkp" && strField(x, "npwp") == ""))
				}, pname))
				seenC := map[string]bool{}
				add("Customer", "Nama customer mirip (berpotensi duplikat)", each(custs, func(x map[string]any) bool {
					k := normName(strField(x, "name"))
					dup := k != "" && seenC[k]
					seenC[k] = true
					return dup
				}, pname))
				add("Sales Order", "Tanpa tanggal kirim (SO sah)", each(filterDemandSOs(sos), func(x map[string]any) bool { return strField(x, "deliveryDate") == "" }, func(x map[string]any) string { return strField(x, "soNumber") }))
				rows := []map[string]any{}
				bad := 0
				for _, c := range checks {
					bad += c.n
					rows = append(rows, map[string]any{"entity": c.entity, "check": c.name, "issues": int64(c.n), "sample": strings.Join(c.sample, "; ")})
				}
				rowsSortDesc(rows, "issues")
				return &biResult{Columns: []biCol{bcol("entity", "Entitas", "text"), bcol("check", "Pemeriksaan", "text"), bcol("issues", "Temuan", "int"), bcol("sample", "Contoh (maks 5)", "text")},
					Rows: rows, Summary: []biKV{bkv("Pemeriksaan dijalankan", len(checks), "int"), bkv("Total temuan", bad, "int")}}, nil
			}},
	)
}
