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

// Reorder Point & Safety Stock (3.6).
// Posisi persediaan = stok - reservasi + pesanan berjalan (PO terbuka + PR disetujui yang belum di-PO).
// Usulan replenishment: draft -> pending_approval -> approved -> converted (PR / transfer draft) ; rejected | revision | cancelled

// demandStatsAll: rata-rata dan simpangan baku permintaan harian 90 hari terakhir per produk (dari Sales Order).
func (h *Handler) demandStatsAll(ctx context.Context) (map[string][2]float64, error) {
	sos, err := h.listDocs(ctx, "sales_orders")
	if err != nil {
		return nil, err
	}
	sos = filterDemandSOs(sos)
	today := ymd(todayWIB())
	since := addDays(today, -89)
	daily := map[string]map[string]float64{}
	for _, so := range sos {
		od := strField(so, "orderDate")
		if od < since || od > today {
			continue
		}
		for _, it := range anyList(so["items"]) {
			pid := strField(it, "productId")
			if pid == "" {
				continue
			}
			if daily[pid] == nil {
				daily[pid] = map[string]float64{}
			}
			daily[pid][od] += toFloat(it["qty"])
		}
	}
	out := map[string][2]float64{}
	for pid, days := range daily {
		sum := 0.0
		for _, v := range days {
			sum += v
		}
		avg := sum / 90
		var sq float64
		cnt := 0
		for i := 0; i < 90; i++ {
			v := days[addDays(since, i)]
			sq += (v - avg) * (v - avg)
			cnt++
		}
		out[pid] = [2]float64{avg, math.Sqrt(sq / float64(cnt))}
	}
	return out, nil
}

// SuggestInvParams: GET /api/inventory/params/{productId}/suggest — usulan safety stock & reorder point dari histori permintaan.
func (h *Handler) SuggestInvParams(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("productId")
	if badID(pid) {
		writeError(w, http.StatusBadRequest, "produk tidak valid")
		return
	}
	psnap, err := h.FS.Collection("products").Doc(pid).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "produk tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	stats, err := h.demandStatsAll(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	lead := toFloat(psnap.Data()["leadTimeDays"])
	if ps, err := h.FS.Collection(colInvParams).Doc(pid).Get(r.Context()); err == nil {
		if l := toFloat(ps.Data()["leadTimeDays"]); l > 0 {
			lead = l
		}
	}
	if lead <= 0 {
		lead = 14
	}
	avg, sd := stats[pid][0], stats[pid][1]
	safety := math.Ceil(1.65 * sd * math.Sqrt(lead))
	writeJSON(w, http.StatusOK, map[string]any{
		"avgDailyDemand": round2(avg), "stdDevDaily": round2(sd), "leadTimeDays": lead, "safetyStock": safety,
		"reorderPoint": math.Ceil(avg*lead + safety), "basis": "permintaan harian 90 hari terakhir; safety stock = 1,65 × σ × √lead time (service level ≈ 95%)",
	})
}

// replenishmentRows menghitung posisi persediaan semua material yang memiliki parameter.
func (h *Handler) replenishmentRows(ctx context.Context) ([]map[string]any, error) {
	prods, err := h.listDocs(ctx, "products")
	if err != nil {
		return nil, err
	}
	params, err := h.idMap(ctx, colInvParams)
	if err != nil {
		return nil, err
	}
	stats, err := h.demandStatsAll(ctx)
	if err != nil {
		return nil, err
	}
	reserved := map[string]float64{}
	add := func(m map[string]float64, items []map[string]any, sign float64) {
		for _, it := range items {
			if pid := strField(it, "productId"); pid != "" {
				m[pid] += sign * toFloat(it["qty"])
			}
		}
	}
	ships, err := h.listDocs(ctx, colShipments)
	if err != nil {
		return nil, err
	}
	for _, s := range ships {
		if inStrs([]string{"requested", "planned", "approved"}, strField(s, "status")) {
			add(reserved, anyList(s["items"]), 1)
		}
	}
	docs, err := h.listDocs(ctx, colStockDocs)
	if err != nil {
		return nil, err
	}
	for _, d := range docs {
		if strField(d, "type") == "out" && inStrs([]string{"draft", "pending_approval", "revision"}, strField(d, "status")) {
			add(reserved, anyList(d["items"]), 1)
		}
	}
	trs, err := h.listDocs(ctx, colTransfers)
	if err != nil {
		return nil, err
	}
	for _, t := range trs {
		if inStrs([]string{"approved", "pending_approval"}, strField(t, "status")) {
			add(reserved, anyList(t["items"]), 1)
		}
	}
	poQty, prQty := map[string]float64{}, map[string]float64{}
	pos, err := h.listDocs(ctx, colPO)
	if err != nil {
		return nil, err
	}
	for _, po := range pos {
		if !inStrs([]string{"issued", "confirmed", "partially_received"}, strField(po, "status")) {
			continue
		}
		for _, it := range anyList(po["items"]) {
			if pid := strField(it, "productId"); pid != "" {
				if rest := toFloat(it["qty"]) - toFloat(it["receivedQty"]); rest > 0 {
					poQty[pid] += rest
				}
			}
		}
	}
	prs, err := h.listDocs(ctx, colPR)
	if err != nil {
		return nil, err
	}
	for _, pr := range prs {
		if strField(pr, "status") == "approved" && strField(pr, "sourcing") != "ordered" {
			add(prQty, anyList(pr["items"]), 1)
		}
	}
	props, err := h.listDocs(ctx, colReplen)
	if err != nil {
		return nil, err
	}
	inProp := map[string]float64{}
	for _, pp := range props {
		if inStrs([]string{"draft", "pending_approval", "approved", "revision"}, strField(pp, "status")) {
			for _, l := range anyList(pp["lines"]) {
				if l["action"] == "purchase" {
					inProp[strField(l, "productId")] += toFloat(l["qty"])
				}
			}
		}
	}
	bals, err := h.listDocs(ctx, colBalances)
	if err != nil {
		return nil, err
	}
	perWh := map[string]map[string]float64{}
	for _, b := range bals {
		pid := strField(b, "productId")
		if perWh[pid] == nil {
			perWh[pid] = map[string]float64{}
		}
		perWh[pid][strField(b, "warehouseId")] += toFloat(b["qty"])
	}
	out := []map[string]any{}
	for _, p := range prods {
		pid := strField(p, "id")
		pr := params[pid]
		rop := toFloat(pr["reorderPoint"])
		if pr == nil || rop <= 0 {
			continue
		}
		safety := toFloat(pr["safetyStock"])
		lead := toFloat(pr["leadTimeDays"])
		if lead <= 0 {
			lead = toFloat(p["leadTimeDays"])
		}
		if lead <= 0 {
			lead = 14
		}
		avg := toFloat(pr["avgDailyDemand"])
		if avg <= 0 {
			avg = stats[pid][0]
		}
		onHand := toFloat(p["stock"])
		avail := onHand - reserved[pid]
		position := avail + poQty[pid] + prQty[pid]
		status := "ok"
		switch {
		case avail <= 0 || position <= safety:
			status = "critical"
		case position <= rop:
			status = "reorder"
		}
		sug := 0.0
		if status != "ok" {
			target := toFloat(pr["maxStock"])
			if target <= 0 {
				target = rop + avg*lead
				if avg <= 0 {
					target = rop * 2
				}
			}
			sug = math.Max(numOr(pr, "minOrderQty", 1), math.Ceil(target-position))
		}
		wh := map[string]any{}
		for k, v := range perWh[pid] {
			wh[k] = v
		}
		out = append(out, map[string]any{
			"productId": pid, "name": strField(p, "name"), "sku": strField(p, "sku"), "productType": strField(p, "productType"), "onHand": onHand,
			"reserved": reserved[pid], "available": avail, "onOrderPO": poQty[pid], "onOrderPR": prQty[pid], "position": position,
			"reorderPoint": rop, "safetyStock": safety, "leadTimeDays": lead, "avgDailyDemand": round2(avg), "maxStock": toFloat(pr["maxStock"]),
			"status": status, "suggestedQty": sug, "inProposal": inProp[pid], "preferredSupplierId": strField(pr, "preferredSupplierId"),
			"warehouseStock": wh, "unitPrice": toFloat(p["price"]),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		rank := func(s string) int { return map[string]int{"critical": 0, "reorder": 1, "ok": 2}[s] }
		a, b := rank(strField(out[i], "status")), rank(strField(out[j], "status"))
		if a != b {
			return a < b
		}
		return strField(out[i], "name") < strField(out[j], "name")
	})
	return out, nil
}

// Replenishment: GET /api/inventory/replenishment — peringatan stok minimum & rekomendasi pengadaan.
func (h *Handler) Replenishment(w http.ResponseWriter, r *http.Request) {
	rows, err := h.replenishmentRows(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

/* ----------------------------------- usulan ----------------------------------- */

type replenLineIn struct {
	ProductID       string  `json:"productId"`
	Qty             float64 `json:"qty"`
	Action          string  `json:"action"` // purchase | transfer
	FromWarehouseID string  `json:"fromWarehouseId"`
	ToWarehouseID   string  `json:"toWarehouseId"`
	Note            string  `json:"note"`
}

type replenInput struct {
	Note  string         `json:"note"`
	Lines []replenLineIn `json:"lines"`
}

func (in *replenInput) validate() string {
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 500 || len(in.Lines) == 0 || len(in.Lines) > 60 {
		return "isi 1-60 baris usulan; catatan maksimal 500 karakter"
	}
	for i := range in.Lines {
		l := &in.Lines[i]
		l.ProductID, l.Note = strings.TrimSpace(l.ProductID), strings.TrimSpace(l.Note)
		l.FromWarehouseID, l.ToWarehouseID = strings.TrimSpace(l.FromWarehouseID), strings.TrimSpace(l.ToWarehouseID)
		n := i + 1
		switch {
		case badID(l.ProductID) || !isWhole(l.Qty) || l.Qty <= 0 || len(l.Note) > 200:
			return fmt.Sprintf("baris #%d: material, qty (bilangan bulat > 0), dan catatan (maks 200) harus valid", n)
		case l.Action != "purchase" && l.Action != "transfer":
			return fmt.Sprintf("baris #%d: tindakan harus purchase atau transfer", n)
		case l.Action == "transfer" && (badID(l.FromWarehouseID) || badID(l.ToWarehouseID) || l.FromWarehouseID == l.ToWarehouseID):
			return fmt.Sprintf("baris #%d: transfer memerlukan gudang asal dan tujuan yang berbeda", n)
		}
	}
	return ""
}

func (h *Handler) replenFields(ctx context.Context, in *replenInput) (map[string]any, string, error) {
	prods, err := h.idMap(ctx, "products")
	if err != nil {
		return nil, "", err
	}
	whs, err := h.idMap(ctx, colWarehouses)
	if err != nil {
		return nil, "", err
	}
	s, err := h.loadInvSettings(ctx)
	if err != nil {
		return nil, "", err
	}
	lines := make([]any, 0, len(in.Lines))
	est := 0.0
	for i, l := range in.Lines {
		p := prods[l.ProductID]
		if p == nil {
			return nil, fmt.Sprintf("baris #%d: material tidak ditemukan", i+1), nil
		}
		if l.Action == "transfer" && (whs[l.FromWarehouseID] == nil || whs[l.ToWarehouseID] == nil) {
			return nil, fmt.Sprintf("baris #%d: gudang tidak ditemukan", i+1), nil
		}
		cs, err := h.productCostState(ctx, l.ProductID, s.ValuationMethod == "fifo")
		if err != nil {
			return nil, "", err
		}
		unit := cs.avg()
		if unit <= 0 {
			unit = toFloat(p["price"])
		}
		est += l.Qty * unit
		lines = append(lines, map[string]any{
			"productId": l.ProductID, "name": strField(p, "name"), "sku": strField(p, "sku"), "qty": int64(l.Qty), "action": l.Action,
			"fromWarehouseId": l.FromWarehouseID, "fromWarehouseName": strField(whs[l.FromWarehouseID], "name"),
			"toWarehouseId": l.ToWarehouseID, "toWarehouseName": strField(whs[l.ToWarehouseID], "name"), "estUnitCost": round2(unit), "note": l.Note,
		})
	}
	return map[string]any{"name": fmt.Sprintf("Usulan replenishment (%d item)", len(lines)), "note": in.Note, "lines": lines, "estimatedValue": round2(est)}, "", nil
}

// ListReplens: GET /api/replenishments
func (h *Handler) ListReplens(w http.ResponseWriter, r *http.Request) { h.listCol(w, r, colReplen, nil) }

// GetReplen: GET /api/replenishments/{id}
func (h *Handler) GetReplen(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colReplen, "usulan replenishment tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateReplen: POST /api/replenishments
func (h *Handler) CreateReplen(w http.ResponseWriter, r *http.Request) {
	var in replenInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	d, msg, err := h.replenFields(r.Context(), &in)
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
	d["status"] = "draft"
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	period := todayWIB().Format("200601")
	ref, _, err := h.createNumbered(r.Context(), colReplen, "rpl_"+period, "RPL", period, "replenNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateReplen: PUT /api/replenishments/{id} — draft/revision.
func (h *Handler) UpdateReplen(w http.ResponseWriter, r *http.Request) {
	var in replenInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colReplen, "usulan replenishment tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "usulan berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	d, msg, err := h.replenFields(r.Context(), &in)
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
	ups := make([]firestore.Update, 0, len(d)+2)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups,
		firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", st, st, ""))},
		firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "usulan replenishment tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteReplen: DELETE /api/replenishments/{id}
func (h *Handler) DeleteReplen(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colReplen, "usulan replenishment tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected", "cancelled"}, st) {
		writeError(w, http.StatusConflict, "usulan berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CancelReplen: POST /api/replenishments/{id}/cancel {note}
func (h *Handler) CancelReplen(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colReplen, "usulan replenishment tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "pending_approval", "approved"}, st) {
		writeError(w, http.StatusConflict, "usulan berstatus \""+st+"\" tidak dapat dibatalkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "usulan replenishment tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitReplen: POST /api/replenishments/{id}/submit — masuk approval.
func (h *Handler) SubmitReplen(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colReplen, "usulan replenishment tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "usulan berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups, err := h.beginApproval(r.Context(), dtReplen, d, u, name, toFloat(d["estimatedValue"]), "")
	if err != nil {
		serverError(w, err)
		return
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision"}, ups); writeTxError(w, err, "usulan replenishment tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ConvertReplen: POST /api/replenishments/{id}/convert {costCenterId, requiredDate, category}
// Baris purchase menjadi satu PR draft; baris transfer menjadi transfer draft (bin dipilih otomatis).
func (h *Handler) ConvertReplen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CostCenterID string `json:"costCenterId"`
		RequiredDate string `json:"requiredDate"`
		Category     string `json:"category"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colReplen, "usulan replenishment tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "approved" {
		writeError(w, http.StatusConflict, "hanya usulan yang sudah disetujui yang dapat diteruskan (status: "+st+")")
		return
	}
	var purchase, transfer []map[string]any
	for _, l := range anyList(d["lines"]) {
		if l["action"] == "purchase" {
			purchase = append(purchase, l)
		} else {
			transfer = append(transfer, l)
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	created := []any{}
	warnings := []any{}
	now := time.Now()

	if len(purchase) > 0 {
		cc, msg, err := h.loadCostCenter(r.Context(), strings.TrimSpace(in.CostCenterID))
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		rd, okd := parseDay(in.RequiredDate)
		if !okd || rd.Before(todayWIB()) {
			writeError(w, http.StatusBadRequest, "tanggal kebutuhan PR wajib diisi dan tidak boleh di masa lalu")
			return
		}
		pri := make([]prItemInput, len(purchase))
		for i, l := range purchase {
			pri[i] = prItemInput{ProductID: strField(l, "productId"), ItemType: "goods", Qty: toFloat(l["qty"])}
		}
		items, total, msg2, err := h.buildPRItems(r.Context(), pri)
		if err != nil {
			serverError(w, err)
			return
		}
		if msg2 != "" {
			writeError(w, http.StatusBadRequest, msg2)
			return
		}
		today := todayWIB()
		period := today.Format("200601")
		_, num, err := h.createNumbered(r.Context(), colPR, "pr_"+period, "PR", period, "prNumber", map[string]any{
			"costCenterId": strings.TrimSpace(in.CostCenterID), "costCenterCode": strField(cc, "code"), "costCenterName": strField(cc, "name"),
			"department": "", "requiredDate": in.RequiredDate, "priority": "normal", "category": strings.TrimSpace(in.Category),
			"purpose": "Replenishment " + strField(d, "replenNumber") + ": stok di bawah reorder point", "notes": "", "items": items, "estimatedTotal": total,
			"status": "draft", "sourcing": "open", "requestDate": ymd(today), "budgetYear": int64(today.Year()),
			"history":   []any{histEntry(u, name, "create", "", "draft", "dari "+strField(d, "replenNumber"))},
			"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name, "createdByEmail": u.Email,
		})
		if err != nil {
			serverError(w, err)
			return
		}
		created = append(created, "PR "+num)
	}

	// transfer: kelompokkan per pasangan gudang
	groups := map[string][]map[string]any{}
	for _, l := range transfer {
		k := strField(l, "fromWarehouseId") + "|" + strField(l, "toWarehouseId")
		groups[k] = append(groups[k], l)
	}
	for k, ls := range groups {
		parts := strings.Split(k, "|")
		var items []trLineIn
		for _, l := range ls {
			fromBin, toBin, msg := h.autoBins(r.Context(), parts[0], parts[1], strField(l, "productId"), toFloat(l["qty"]))
			if msg != "" {
				warnings = append(warnings, strField(l, "name")+": "+msg)
				continue
			}
			items = append(items, trLineIn{ProductID: strField(l, "productId"), FromBinID: fromBin, ToBinID: toBin, Qty: toFloat(l["qty"])})
		}
		if len(items) == 0 {
			continue
		}
		ti := transferInput{FromWarehouseID: parts[0], ToWarehouseID: parts[1], Notes: "Dari " + strField(d, "replenNumber"), Items: items}
		td, msg, err := h.buildTransfer(r.Context(), &ti)
		if err != nil {
			serverError(w, err)
			return
		}
		if msg != "" {
			warnings = append(warnings, "transfer: "+msg)
			continue
		}
		td["status"], td["discrepancyStatus"] = "draft", "none"
		td["history"] = []any{histEntry(u, name, "create", "", "draft", "dari "+strField(d, "replenNumber"))}
		td["createdAt"], td["updatedAt"], td["createdBy"], td["createdByName"] = now, now, u.UID, name
		period := todayWIB().Format("200601")
		_, num, err := h.createNumbered(r.Context(), colTransfers, "trf_"+period, "TRF", period, "transferNumber", td)
		if err != nil {
			serverError(w, err)
			return
		}
		created = append(created, "Transfer "+num)
	}
	if len(created) == 0 {
		writeError(w, http.StatusConflict, "tidak ada dokumen yang dapat dibuat: "+fmt.Sprint(warnings))
		return
	}
	ups := []firestore.Update{
		{Path: "status", Value: "converted"}, {Path: "convertedAt", Value: now}, {Path: "createdDocs", Value: created}, {Path: "convertWarnings", Value: warnings},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "convert", "approved", "converted", fmt.Sprint(created)))},
		{Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"approved"}, ups); writeTxError(w, err, "usulan replenishment tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// autoBins memilih bin asal (saldo terbesar, tanpa batch) dan bin tujuan (yang layak) untuk transfer otomatis.
func (h *Handler) autoBins(ctx context.Context, fromWh, toWh, pid string, qty float64) (string, string, string) {
	bals, err := h.docsWhere(ctx, colBalances, "productId", pid)
	if err != nil {
		return "", "", "gagal membaca saldo"
	}
	fromBin, best := "", 0.0
	total := 0.0
	for _, b := range bals {
		if strField(b, "warehouseId") != fromWh || strField(b, "lotNo") != "" {
			continue
		}
		q := toFloat(b["qty"])
		total += q
		if q > best {
			best, fromBin = q, strField(b, "binId")
		}
	}
	if total < qty {
		return "", "", fmt.Sprintf("stok di gudang asal tidak mencukupi atau memakai batch (tersedia %v); buat transfer manual", total)
	}
	psnap, err := h.FS.Collection("products").Doc(pid).Get(ctx)
	if err != nil {
		return "", "", "produk tidak ditemukan"
	}
	ptype := strField(psnap.Data(), "productType")
	bins, err := h.docsWhere(ctx, colBins, "warehouseId", toWh)
	if err != nil {
		return "", "", "gagal membaca bin tujuan"
	}
	if len(bins) == 0 {
		return fromBin, "", ""
	}
	lc := newInvLoc()
	for _, b := range bins {
		id := strField(b, "id")
		if msg, err := h.validateLocation(ctx, lc, toWh, id, ptype, qty); err == nil && msg == "" {
			return fromBin, id, ""
		}
	}
	return "", "", "tidak ada bin tujuan yang layak; buat transfer manual"
}
