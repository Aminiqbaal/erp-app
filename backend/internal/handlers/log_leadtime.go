package handlers

import (
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Supplier Lead Time (7.6).
// Lead time aktual = selisih hari antara titik mulai (PO diterbitkan / dikonfirmasi supplier / tanggal PO)
// dan titik akhir (penerimaan pertama / penerimaan penuh), dihitung dari PO dan Goods Receipt yang sudah ada.

var leadStatuses = []string{"issued", "confirmed", "partially_received", "received", "closed"}

func leadStart(po map[string]any, mode string) string {
	switch mode {
	case "order":
		return strField(po, "orderDate")
	case "confirmed":
		if sc := mapOf(po["supplierConfirmation"]); sc != nil && strField(sc, "status") == "confirmed" {
			if t, ok := sc["at"].(time.Time); ok {
				return wibDate(t)
			}
		}
	}
	if t, ok := po["issuedAt"].(time.Time); ok {
		return wibDate(t)
	}
	return strField(po, "orderDate")
}

type ltStat struct {
	days []float64
	onT  int
	onN  int
	diff []float64
}

func (s *ltStat) summary() map[string]any {
	n := len(s.days)
	if n == 0 {
		return map[string]any{"samples": 0}
	}
	sum, mn, mx := 0.0, s.days[0], s.days[0]
	for _, d := range s.days {
		sum += d
		mn, mx = math.Min(mn, d), math.Max(mx, d)
	}
	avg := sum / float64(n)
	var sq float64
	for _, d := range s.days {
		sq += (d - avg) * (d - avg)
	}
	var onTime any
	if s.onN > 0 {
		onTime = round2(float64(s.onT) / float64(s.onN) * 100)
	}
	return map[string]any{
		"samples": n, "avgDays": round2(avg), "minDays": mn, "maxDays": mx, "stdDevDays": round2(math.Sqrt(sq / float64(n))), "onTimeRate": onTime,
	}
}

// LeadTimes: GET /api/logistics/lead-times?start=issued|confirmed|order&end=first|full&from=&to=&supplierId=
func (h *Handler) LeadTimes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	start, end := q.Get("start"), q.Get("end")
	if start == "" {
		start = "issued"
	}
	if end == "" {
		end = "first"
	}
	if !inStrs([]string{"issued", "confirmed", "order"}, start) || (end != "first" && end != "full") {
		writeError(w, http.StatusBadRequest, "start harus issued/confirmed/order dan end harus first/full")
		return
	}
	from, to, onlySup := q.Get("from"), q.Get("to"), q.Get("supplierId")
	for _, d := range []string{from, to} {
		if d != "" {
			if _, ok := parseDay(d); !ok {
				writeError(w, http.StatusBadRequest, "format tanggal harus YYYY-MM-DD")
				return
			}
		}
	}
	pos, err := h.listDocs(r.Context(), colPO)
	if err != nil {
		serverError(w, err)
		return
	}
	grs, err := h.listDocs(r.Context(), colGR)
	if err != nil {
		serverError(w, err)
		return
	}
	sups, err := h.listDocs(r.Context(), colSuppliers)
	if err != nil {
		serverError(w, err)
		return
	}
	supBy := map[string]map[string]any{}
	for _, s := range sups {
		supBy[strField(s, "id")] = s
	}
	grDates := map[string][]string{}
	for _, g := range grs {
		if strField(g, "status") == "posted" {
			grDates[strField(g, "poId")] = append(grDates[strField(g, "poId")], strField(g, "receiptDate"))
		}
	}
	today := ymd(todayWIB())
	rows := []map[string]any{}
	bySup := map[string]*ltStat{}
	byProd := map[string]*ltStat{}
	prodName := map[string]string{}
	prodSup := map[string]map[string]bool{}
	for _, po := range pos {
		st := strField(po, "status")
		sid := strField(po, "supplierId")
		if !inStrs(leadStatuses, st) || sid == "" || (onlySup != "" && sid != onlySup) {
			continue
		}
		sd := leadStart(po, start)
		if sd == "" || (from != "" && sd < from) || (to != "" && sd > to) {
			continue
		}
		dates := append([]string{}, grDates[strField(po, "id")]...)
		sort.Strings(dates)
		ed := ""
		if len(dates) > 0 {
			if end == "first" {
				ed = dates[0]
			} else if st == "received" || st == "closed" {
				ed = dates[len(dates)-1]
			}
		}
		sup := supBy[sid]
		standard := toInt(sup["standardLeadTimeDays"])
		row := map[string]any{
			"poId": strField(po, "id"), "poNumber": strField(po, "poNumber"), "supplierId": sid, "supplierName": strField(po, "supplierName"),
			"status": st, "startDate": sd, "endDate": ed, "expectedDate": strField(po, "expectedDate"),
			"standardDays": standard, "open": ed == "",
		}
		var committed any
		cd := 0
		hasCommit := false
		if ex := strField(po, "expectedDate"); ex != "" {
			if n, ok := dayDiff(sd, ex); ok {
				cd, hasCommit = n, true
				committed = n
			}
		}
		row["committedDays"] = committed
		if ed != "" {
			n, _ := dayDiff(sd, ed)
			row["actualDays"] = n
			if hasCommit {
				row["varianceDays"] = n - cd
				row["onTime"] = n <= cd
			}
			if standard > 0 {
				row["vsStandardDays"] = int64(n) - standard
			}
			if bySup[sid] == nil {
				bySup[sid] = &ltStat{}
			}
			bySup[sid].days = append(bySup[sid].days, float64(n))
			if hasCommit {
				bySup[sid].onN++
				if n <= cd {
					bySup[sid].onT++
				}
			}
			for _, it := range anyList(po["items"]) {
				pid := strField(it, "productId")
				if pid == "" {
					continue
				}
				if byProd[pid] == nil {
					byProd[pid] = &ltStat{}
					prodSup[pid] = map[string]bool{}
				}
				byProd[pid].days = append(byProd[pid].days, float64(n))
				prodName[pid] = strField(it, "name")
				prodSup[pid][sid] = true
			}
		} else {
			if n, ok := dayDiff(sd, today); ok {
				row["openDays"] = n
			}
			row["overdue"] = hasCommit && strField(po, "expectedDate") < today && st != "received" && st != "closed"
		}
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return strField(rows[i], "startDate") > strField(rows[j], "startDate") })

	suppliers := []map[string]any{}
	for sid, s := range bySup {
		m := s.summary()
		m["supplierId"], m["supplierName"] = sid, strField(supBy[sid], "name")
		std := toInt(supBy[sid]["standardLeadTimeDays"])
		m["standardDays"] = std
		if std > 0 {
			m["avgVsStandard"] = round2(toFloat(m["avgDays"]) - float64(std))
		}
		suppliers = append(suppliers, m)
	}
	sort.Slice(suppliers, func(i, j int) bool { return toFloat(suppliers[i]["avgDays"]) > toFloat(suppliers[j]["avgDays"]) })
	products := []map[string]any{}
	for pid, s := range byProd {
		m := s.summary()
		m["productId"], m["productName"], m["supplierCount"] = pid, prodName[pid], len(prodSup[pid])
		products = append(products, m)
	}
	sort.Slice(products, func(i, j int) bool { return toFloat(products[i]["avgDays"]) > toFloat(products[j]["avgDays"]) })
	writeJSON(w, http.StatusOK, map[string]any{
		"definition": map[string]any{"start": start, "end": end}, "rows": rows, "suppliers": suppliers, "products": products,
	})
}

// SetSupplierStandardLeadTime: POST /api/logistics/lead-times/standard {supplierId, standardLeadTimeDays}
// Menetapkan lead time standar/komitmen supplier sebagai acuan evaluasi.
func (h *Handler) SetSupplierStandardLeadTime(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SupplierID string `json:"supplierId"`
		Days       int    `json:"standardLeadTimeDays"`
	}
	if err := decode(w, r, &in); err != nil || badID(in.SupplierID) || in.Days < 0 || in.Days > 365 {
		writeError(w, http.StatusBadRequest, "pilih supplier dan isi lead time standar 0-365 hari")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colSuppliers).Doc(in.SupplierID)
	if !h.mutateDoc(w, r, ref, "supplier tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		return []firestore.Update{
			{Path: "standardLeadTimeDays", Value: int64(in.Days)},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "lead_time", strField(d, "status"), strField(d, "status"), "lead time standar "+strconv.Itoa(in.Days)+" hari"))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"supplierId": in.SupplierID, "standardLeadTimeDays": in.Days})
}

// ApplyProductLeadTime: POST /api/logistics/lead-times/product {productId, leadTimeDays}
// Memperbarui parameter perencanaan stok (lead time produk) yang dipakai forecast & monitoring.
func (h *Handler) ApplyProductLeadTime(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProductID string `json:"productId"`
		Days      int    `json:"leadTimeDays"`
	}
	if err := decode(w, r, &in); err != nil || badID(in.ProductID) || in.Days < 1 || in.Days > 365 {
		writeError(w, http.StatusBadRequest, "pilih produk dan isi lead time 1-365 hari")
		return
	}
	ref := h.FS.Collection("products").Doc(in.ProductID)
	if _, err := ref.Get(r.Context()); err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "produk tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "leadTimeDays", Value: int64(in.Days)}, {Path: "leadTimeUpdatedAt", Value: time.Now()},
	}); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"productId": in.ProductID, "leadTimeDays": in.Days})
}
