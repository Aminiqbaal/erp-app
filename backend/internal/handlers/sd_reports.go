package handlers

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 4.7 Sales Performance Reporting. Data: SO (pesanan), DO (pengiriman), invoice (penagihan), credit note (retur/koreksi), penerimaan.
// Definisi: nilai pesanan = subtotal SO sah (tanpa pajak, setelah diskon); penjualan bersih = invoice terbit - credit note terbit;
// margin = nilai kirim - harga pokok DO (hanya DO yang punya harga pokok).

type perfAgg struct {
	Key, Label                                     string
	Orders, OrderQty                               float64
	Delivered, DeliveredQty, DelCost, DelRevCosted float64
	Invoiced, Returns, Collected                   float64
	soSet                                          map[string]bool
	PrevOrders, PrevNet                            float64
}

type perfRec struct {
	date, cust, custName, region, sales, prod, prodName string
}

type perfBook struct {
	kind string
	rows map[string]*perfAgg
}

func (b *perfBook) row(r perfRec) *perfAgg {
	key, label := "", ""
	switch b.kind {
	case "product":
		key, label = r.prod, r.prodName
	case "customer":
		key, label = r.cust, r.custName
	case "region":
		key, label = r.region, r.region
		if key == "" {
			key, label = "(tanpa wilayah)", "(tanpa wilayah)"
		}
	case "sales":
		key, label = r.sales, r.sales
		if key == "" {
			key, label = "(tanpa sales)", "(tanpa sales)"
		}
	default:
		if len(r.date) >= 7 {
			key, label = r.date[:7], r.date[:7]
		}
	}
	if key == "" {
		key, label = "(lainnya)", "(lainnya)"
	}
	a := b.rows[key]
	if a == nil {
		a = &perfAgg{Key: key, Label: label, soSet: map[string]bool{}}
		b.rows[key] = a
	}
	return a
}

func (a *perfAgg) net() float64 { return a.Invoiced - a.Returns }

type perfData struct {
	sos, dos, invs, cns []map[string]any
	soByID              map[string]map[string]any
}

func (h *Handler) loadPerfData(r *http.Request) (*perfData, error) { return h.loadPerfDataCtx(r.Context()) }

func (h *Handler) loadPerfDataCtx(c context.Context) (*perfData, error) {
	p := &perfData{soByID: map[string]map[string]any{}}
	var err error
	if p.sos, err = h.listDocs(c, colSO); err != nil {
		return nil, err
	}
	if p.dos, err = h.listDocs(c, colDO); err != nil {
		return nil, err
	}
	if p.invs, err = h.listDocs(c, colARInvoices); err != nil {
		return nil, err
	}
	if p.cns, err = h.listDocs(c, colCreditNotes); err != nil {
		return nil, err
	}
	p.sos = filterDemandSOs(p.sos)
	for _, so := range p.sos {
		p.soByID[strField(so, "id")] = so
	}
	return p, nil
}

func inRange(d, from, to string) bool { return d != "" && d >= from && d <= to }

func (p *perfData) recOf(soID, date, prod, prodName string) perfRec {
	so := p.soByID[soID]
	return perfRec{date: date, cust: strField(so, "customerId"), custName: strField(so, "customerName"), region: strField(so, "customerRegion"), sales: strField(so, "createdByName"), prod: prod, prodName: prodName}
}

// aggregate menghitung seluruh metrik pada rentang tanggal untuk satu dimensi.
func (p *perfData) aggregate(kind, from, to string) (*perfBook, *perfAgg) {
	b := &perfBook{kind: kind, rows: map[string]*perfAgg{}}
	tot := &perfAgg{Key: "total", Label: "Total", soSet: map[string]bool{}}
	for _, so := range p.sos {
		od := strField(so, "orderDate")
		if !inRange(od, from, to) {
			continue
		}
		id := strField(so, "id")
		for _, it := range anyList(so["items"]) {
			r := p.recOf(id, od, strField(it, "productId"), strField(it, "name"))
			a := b.row(r)
			v, q := toFloat(it["subtotal"]), toFloat(it["qty"])
			a.Orders, a.OrderQty, tot.Orders, tot.OrderQty = a.Orders+v, a.OrderQty+q, tot.Orders+v, tot.OrderQty+q
			a.soSet[id], tot.soSet[id] = true, true
		}
	}
	for _, d := range p.dos {
		sd := strField(d, "shippedDate")
		if (strField(d, "status") != "shipped" && strField(d, "status") != "delivered") || !inRange(sd, from, to) {
			continue
		}
		for _, it := range anyList(d["items"]) {
			a := b.row(p.recOf(strField(d, "soId"), sd, strField(it, "productId"), strField(it, "name")))
			v, q, c := toFloat(it["price"])*toFloat(it["qty"]), toFloat(it["qty"]), toFloat(it["cogs"])
			a.Delivered, a.DeliveredQty, tot.Delivered, tot.DeliveredQty = a.Delivered+v, a.DeliveredQty+q, tot.Delivered+v, tot.DeliveredQty+q
			if c > 0 {
				a.DelCost, a.DelRevCosted, tot.DelCost, tot.DelRevCosted = a.DelCost+c, a.DelRevCosted+v, tot.DelCost+c, tot.DelRevCosted+v
			}
		}
	}
	for _, inv := range p.invs {
		st, idt := strField(inv, "status"), strField(inv, "invoiceDate")
		if st == "draft" || st == "cancelled" {
			continue
		}
		for _, it := range anyList(inv["items"]) {
			if !inRange(idt, from, to) {
				break
			}
			a := b.row(p.recOf(strField(inv, "soId"), idt, strField(it, "productId"), strField(it, "name")))
			v := toFloat(it["amount"])
			a.Invoiced, tot.Invoiced = a.Invoiced+v, tot.Invoiced+v
		}
		for _, rc := range anyList(inv["receipts"]) {
			rd := strField(rc, "date")
			if !inRange(rd, from, to) {
				continue
			}
			// penerimaan tidak dapat dipecah per produk: dialokasikan pada baris pertama dimensi (pelanggan/wilayah/sales/periode)
			if b.kind != "product" {
				a := b.row(p.recOf(strField(inv, "soId"), rd, "", ""))
				v := toFloat(rc["applied"])
				a.Collected, tot.Collected = a.Collected+v, tot.Collected+v
			} else {
				tot.Collected += toFloat(rc["applied"])
			}
		}
	}
	for _, cn := range p.cns {
		if strField(cn, "status") != "issued" || !inRange(strField(cn, "date"), from, to) {
			continue
		}
		for _, it := range anyList(cn["items"]) {
			prod, pn := strField(it, "productId"), strField(it, "description")
			if prod == "" {
				prod, pn = "(koreksi nilai)", "(koreksi nilai)"
			}
			a := b.row(p.recOf(strField(cn, "soId"), strField(cn, "date"), prod, pn))
			v := toFloat(it["amount"])
			a.Returns, tot.Returns = a.Returns+v, tot.Returns+v
		}
	}
	return b, tot
}

func pct(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return fmtMoney2(a / b * 100)
}

func aggMap(a *perfAgg, metric string) map[string]any {
	actual := a.Orders
	if metric == "net_sales" {
		actual = a.net()
	}
	m := map[string]any{
		"key": a.Key, "label": a.Label, "orderCount": int64(len(a.soSet)), "orderValue": fmtMoney2(a.Orders), "orderQty": a.OrderQty,
		"deliveredValue": fmtMoney2(a.Delivered), "deliveredQty": a.DeliveredQty, "invoicedValue": fmtMoney2(a.Invoiced),
		"returnsValue": fmtMoney2(a.Returns), "netSales": fmtMoney2(a.net()), "collected": fmtMoney2(a.Collected), "actual": fmtMoney2(actual),
	}
	if a.DelCost > 0 && a.DelRevCosted > 0 {
		m["margin"] = fmtMoney2(a.DelRevCosted - a.DelCost)
		m["marginPct"] = pct(a.DelRevCosted-a.DelCost, a.DelRevCosted)
	}
	return m
}

// SalesPerformance: GET /api/sales/reports/performance?from&to&groupBy=period|product|customer|region|sales&metric=order_value|net_sales&compare=1
func (h *Handler) SalesPerformance(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	today := ymd(todayWIB())
	from, to := q.Get("from"), q.Get("to")
	if from == "" {
		from = today[:7] + "-01"
	}
	if to == "" {
		to = today
	}
	kind, metric := q.Get("groupBy"), q.Get("metric")
	if kind == "" {
		kind = "period"
	}
	if metric == "" {
		metric = "order_value"
	}
	f1, ok1 := parseDay(from)
	t1, ok2 := parseDay(to)
	switch {
	case !okDate(from) || !okDate(to) || !ok1 || !ok2 || to < from:
		writeError(w, http.StatusBadRequest, "periode tidak valid (YYYY-MM-DD, akhir tidak boleh sebelum awal)")
		return
	case t1.Sub(f1) > 800*24*time.Hour:
		writeError(w, http.StatusBadRequest, "rentang periode maksimal 800 hari")
		return
	case !inStrs([]string{"period", "product", "customer", "region", "sales"}, kind):
		writeError(w, http.StatusBadRequest, "groupBy harus period, product, customer, region, atau sales")
		return
	case !inStrs([]string{"order_value", "net_sales"}, metric):
		writeError(w, http.StatusBadRequest, "metric harus order_value atau net_sales")
		return
	}
	p, err := h.loadPerfData(r)
	if err != nil {
		serverError(w, err)
		return
	}
	book, tot := p.aggregate(kind, from, to)
	days := int(t1.Sub(f1).Hours()/24) + 1
	prevTo := addDays(from, -1)
	prevFrom := addDays(from, -days)
	var prevBook *perfBook
	var prevTot *perfAgg
	if q.Get("compare") == "1" {
		prevBook, prevTot = p.aggregate(kind, prevFrom, prevTo)
	}
	// target
	targets, err := h.listDocs(r.Context(), colSalesTargets)
	if err != nil {
		serverError(w, err)
		return
	}
	fm, tm := from[:7], to[:7]
	targetFor := func(scope, key string) float64 {
		sum := 0.0
		for _, t := range targets {
			per := strField(t, "period")
			if per < fm || per > tm || strField(t, "metric") != metric || strField(t, "scope") != scope {
				continue
			}
			if scope != "all" && strField(t, "key") != key {
				continue
			}
			sum += toFloat(t["amount"])
		}
		return sum
	}
	rows := make([]map[string]any, 0, len(book.rows))
	for _, a := range book.rows {
		m := aggMap(a, metric)
		scope := kind
		if kind == "period" {
			scope = "all"
		}
		tg := 0.0
		if kind == "period" {
			for _, t := range targets {
				if strField(t, "period") == a.Key && strField(t, "metric") == metric && strField(t, "scope") == "all" {
					tg += toFloat(t["amount"])
				}
			}
		} else {
			tg = targetFor(scope, a.Key)
		}
		if tg > 0 {
			m["target"], m["achievementPct"] = tg, pct(toFloat(m["actual"]), tg)
		}
		if prevBook != nil {
			if pa := prevBook.rows[a.Key]; pa != nil {
				pv := pa.Orders
				if metric == "net_sales" {
					pv = pa.net()
				}
				m["previous"] = fmtMoney2(pv)
				if pv != 0 {
					m["deltaPct"] = pct(toFloat(m["actual"])-pv, pv)
				}
			} else {
				m["previous"] = 0.0
			}
		}
		rows = append(rows, m)
	}
	if kind == "period" {
		sort.Slice(rows, func(i, j int) bool { return strField(rows[i], "key") < strField(rows[j], "key") })
	} else {
		sort.Slice(rows, func(i, j int) bool { return toFloat(rows[i]["actual"]) > toFloat(rows[j]["actual"]) })
	}
	totals := aggMap(tot, metric)
	if tg := targetFor("all", ""); tg > 0 {
		totals["target"], totals["achievementPct"] = tg, pct(toFloat(totals["actual"]), tg)
	}
	if prevTot != nil {
		pv := prevTot.Orders
		if metric == "net_sales" {
			pv = prevTot.net()
		}
		totals["previous"] = fmtMoney2(pv)
		if pv != 0 {
			totals["deltaPct"] = pct(toFloat(totals["actual"])-pv, pv)
		}
	}
	if tot.Orders > 0 && len(tot.soSet) > 0 {
		totals["avgOrderValue"] = fmtMoney2(tot.Orders / float64(len(tot.soSet)))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "groupBy": kind, "metric": metric, "compare": prevBook != nil, "previousFrom": prevFrom, "previousTo": prevTo,
		"totals": totals, "rows": rows,
	})
}

/* ----------------------------- target & tindakan ----------------------------- */

type targetInput struct {
	Period string  `json:"period"` // YYYY-MM
	Scope  string  `json:"scope"`  // all | product | customer | region | sales
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Metric string  `json:"metric"` // order_value | net_sales
	Amount float64 `json:"amount"`
}

func (in *targetInput) validate() string {
	t := strings.TrimSpace
	in.Period, in.Scope, in.Key, in.Label, in.Metric = t(in.Period), t(in.Scope), t(in.Key), t(in.Label), t(in.Metric)
	if in.Metric == "" {
		in.Metric = "order_value"
	}
	switch {
	case len(in.Period) != 7 || !okDate(in.Period+"-01"):
		return "periode target harus berformat YYYY-MM"
	case !inStrs([]string{"all", "product", "customer", "region", "sales"}, in.Scope):
		return "cakupan target tidak valid"
	case in.Scope != "all" && (in.Key == "" || len(in.Key) > 200):
		return "kunci target wajib diisi (produk/customer: ID; wilayah/sales: nama)"
	case !inStrs([]string{"order_value", "net_sales"}, in.Metric):
		return "metrik target harus order_value atau net_sales"
	case !validMoney(in.Amount) || in.Amount <= 0:
		return "nilai target harus lebih dari 0"
	case len(in.Label) > 200:
		return "label maksimal 200 karakter"
	}
	if in.Scope == "all" {
		in.Key = ""
	}
	return ""
}

// ListTargets: GET /api/sales/targets
func (h *Handler) ListTargets(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colSalesTargets)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(list, func(i, j int) bool { return strField(list[i], "period") > strField(list[j], "period") })
	writeJSON(w, http.StatusOK, list)
}

func (h *Handler) targetDup(r *http.Request, in *targetInput, excludeID string) (bool, error) {
	list, err := h.listDocs(r.Context(), colSalesTargets)
	if err != nil {
		return false, err
	}
	for _, t := range list {
		if strField(t, "id") != excludeID && strField(t, "period") == in.Period && strField(t, "scope") == in.Scope && strField(t, "key") == in.Key && strField(t, "metric") == in.Metric {
			return true, nil
		}
	}
	return false, nil
}

// CreateTarget: POST /api/sales/targets (Manager/Admin)
func (h *Handler) CreateTarget(w http.ResponseWriter, r *http.Request) {
	var in targetInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if dup, err := h.targetDup(r, &in, ""); err != nil {
		serverError(w, err)
		return
	} else if dup {
		writeError(w, http.StatusConflict, "target untuk periode, cakupan, dan metrik tersebut sudah ada")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ref, _, err := h.FS.Collection(colSalesTargets).Add(r.Context(), map[string]any{
		"period": in.Period, "scope": in.Scope, "key": in.Key, "label": in.Label, "metric": in.Metric, "amount": in.Amount,
		"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name,
	})
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateTarget: PUT /api/sales/targets/{id}
func (h *Handler) UpdateTarget(w http.ResponseWriter, r *http.Request) {
	var in targetInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, _, ok := h.loadDoc(w, r, colSalesTargets, "target tidak ditemukan")
	if !ok {
		return
	}
	if dup, err := h.targetDup(r, &in, ref.ID); err != nil {
		serverError(w, err)
		return
	} else if dup {
		writeError(w, http.StatusConflict, "target untuk periode, cakupan, dan metrik tersebut sudah ada")
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "period", Value: in.Period}, {Path: "scope", Value: in.Scope}, {Path: "key", Value: in.Key}, {Path: "label", Value: in.Label},
		{Path: "metric", Value: in.Metric}, {Path: "amount", Value: in.Amount}, {Path: "updatedAt", Value: time.Now()},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteTarget: DELETE /api/sales/targets/{id}
func (h *Handler) DeleteTarget(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colSalesTargets, "target tidak ditemukan")
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type actionInput struct {
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	Scope       string `json:"scope"` // teks bebas: produk/pelanggan/wilayah/sales yang disorot
	Period      string `json:"period"`
	OwnerName   string `json:"ownerName"`
	DueDate     string `json:"dueDate"`
	Status      string `json:"status"` // open | in_progress | done
	ResultNote  string `json:"resultNote"`
}

func (in *actionInput) validate() string {
	t := strings.TrimSpace
	in.Title, in.Detail, in.Scope, in.Period, in.OwnerName, in.DueDate, in.Status, in.ResultNote = t(in.Title), t(in.Detail), t(in.Scope), t(in.Period), t(in.OwnerName), t(in.DueDate), t(in.Status), t(in.ResultNote)
	if in.Status == "" {
		in.Status = "open"
	}
	switch {
	case in.Title == "" || len(in.Title) > 200:
		return "judul tindakan wajib diisi (maks 200 karakter)"
	case len(in.Detail) > 1000 || len(in.ResultNote) > 1000 || len(in.Scope) > 200 || len(in.Period) > 40 || len(in.OwnerName) > 100:
		return "isian terlalu panjang"
	case in.OwnerName == "":
		return "penanggung jawab wajib diisi"
	case in.DueDate != "" && !okDate(in.DueDate):
		return "tenggat harus berformat YYYY-MM-DD"
	case !inStrs([]string{"open", "in_progress", "done"}, in.Status):
		return "status tindakan harus open, in_progress, atau done"
	}
	return ""
}

func (in *actionInput) fields() map[string]any {
	return map[string]any{"title": in.Title, "detail": in.Detail, "scope": in.Scope, "period": in.Period, "ownerName": in.OwnerName, "dueDate": in.DueDate, "status": in.Status, "resultNote": in.ResultNote}
}

// ListSalesActions: GET /api/sales/actions
func (h *Handler) ListSalesActions(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colSalesActions)
	if err != nil {
		serverError(w, err)
		return
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

// CreateSalesAction: POST /api/sales/actions
func (h *Handler) CreateSalesAction(w http.ResponseWriter, r *http.Request) {
	var in actionInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	d := in.fields()
	now := time.Now()
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.FS.Collection(colSalesActions).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateSalesAction: PUT /api/sales/actions/{id}
func (h *Handler) UpdateSalesAction(w http.ResponseWriter, r *http.Request) {
	var in actionInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, _, ok := h.loadDoc(w, r, colSalesActions, "tindakan tidak ditemukan")
	if !ok {
		return
	}
	d := in.fields()
	ups := make([]firestore.Update, 0, len(d)+1)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if in.Status == "done" {
		ups = append(ups, firestore.Update{Path: "doneAt", Value: time.Now()})
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteSalesAction: DELETE /api/sales/actions/{id}
func (h *Handler) DeleteSalesAction(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colSalesActions, "tindakan tidak ditemukan")
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var _ = fmt.Sprintf
