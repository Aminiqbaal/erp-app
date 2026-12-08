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

// 4.4 Delivery Order. draft -> picking -> packed -> shipped -> delivered ; cancelled (sebelum dikirim).
// - DO dibuat dari SO yang disetujui (atau SO lama): qty <= sisa SO (dikurangi DO terbuka), stok gudang diperiksa,
//   dan lokasi pengambilan (bin/batch) dialokasikan otomatis FEFO/FIFO.
// - Ship (setelah validasi petugas) memposting stock-out atomik lewat mesin inventory dan menambah qty terkirim pada SO.
// - Bukti serah terima dicatat saat tersedia (delivered).

type doItemInput struct {
	SOLine int     `json:"soLine"`
	Qty    float64 `json:"qty"`
}

type doInput struct {
	SOID        string        `json:"soId"`
	WarehouseID string        `json:"warehouseId"`
	PlannedDate string        `json:"plannedDate"`
	ShipTo      string        `json:"shipTo"`
	Carrier     string        `json:"carrier"`
	Notes       string        `json:"notes"`
	Items       []doItemInput `json:"items"`
}

// plannedByLine: qty per baris SO yang sudah dipegang DO terbuka (draft/picking/packed).
func (h *Handler) plannedByLine(ctx context.Context, soID, excludeID string) (map[int]float64, error) {
	list, err := h.docsWhere(ctx, colDO, "soId", soID)
	if err != nil {
		return nil, err
	}
	out := map[int]float64{}
	for _, d := range list {
		if strField(d, "id") == excludeID {
			continue
		}
		if st := strField(d, "status"); st != "draft" && st != "picking" && st != "packed" {
			continue
		}
		for _, it := range anyList(d["items"]) {
			out[int(toInt(it["soLine"]))] += toFloat(it["qty"])
		}
	}
	return out, nil
}

func soDeliverable(so map[string]any) bool {
	return inStrs([]string{"", "approved", "in_delivery"}, strField(so, "status"))
}

// buildDO memvalidasi dan menyusun DO (termasuk alokasi pick). excludeID = DO yang sedang diubah.
func (h *Handler) buildDO(ctx context.Context, in *doInput, excludeID string) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.SOID, in.WarehouseID, in.PlannedDate, in.ShipTo, in.Carrier, in.Notes = t(in.SOID), t(in.WarehouseID), t(in.PlannedDate), t(in.ShipTo), t(in.Carrier), t(in.Notes)
	if in.PlannedDate == "" {
		in.PlannedDate = ymd(todayWIB())
	}
	switch {
	case badID(in.SOID):
		return nil, "pilih Sales Order", nil
	case badID(in.WarehouseID):
		return nil, "pilih gudang asal pengiriman", nil
	case !okDate(in.PlannedDate):
		return nil, "tanggal kirim tidak valid (format YYYY-MM-DD)", nil
	case len(in.ShipTo) > 500 || len(in.Carrier) > 100 || len(in.Notes) > 500:
		return nil, "alamat maks 500, pengangkut maks 100, catatan maks 500 karakter", nil
	case len(in.Items) == 0 || len(in.Items) > 100:
		return nil, "pilih 1-100 baris untuk dikirim", nil
	}
	soSnap, err := h.FS.Collection(colSO).Doc(in.SOID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "Sales Order tidak ditemukan", nil
		}
		return nil, "", err
	}
	so := soSnap.Data()
	if !soDeliverable(so) {
		return nil, "SO berstatus \"" + strField(so, "status") + "\" tidak dapat dikirim (harus disetujui)", nil
	}
	if cust, msg, err := h.loadCustomer(ctx, strField(so, "customerId")); err != nil {
		return nil, "", err
	} else if msg == "" && !custUsable(cust) {
		return nil, "customer berstatus \"" + strField(cust, "status") + "\"; pengiriman ditahan", nil
	}
	whSnap, err := h.FS.Collection(colWarehouses).Doc(in.WarehouseID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, "gudang tidak ditemukan", nil
		}
		return nil, "", err
	}
	wh := whSnap.Data()
	if wh["active"] == false {
		return nil, "gudang tidak aktif", nil
	}
	shipTo := in.ShipTo
	if shipTo == "" {
		shipTo = firstNonEmpty(strField(so, "shipTo"), strField(so, "customerAddress"))
	}
	if shipTo == "" {
		return nil, "alamat pengiriman belum ada pada SO/customer; isi alamat pengiriman", nil
	}
	soItems := anyList(so["items"])
	planned, err := h.plannedByLine(ctx, in.SOID, excludeID)
	if err != nil {
		return nil, "", err
	}
	claimed, err := h.openDOClaims(ctx, in.WarehouseID, excludeID)
	if err != nil {
		return nil, "", err
	}
	items := make([]any, 0, len(in.Items))
	seen := map[int]bool{}
	total := 0.0
	for i, it := range in.Items {
		n := i + 1
		if it.SOLine < 0 || it.SOLine >= len(soItems) || seen[it.SOLine] {
			return nil, fmt.Sprintf("baris #%d: baris SO tidak valid atau terduplikasi", n), nil
		}
		seen[it.SOLine] = true
		s0 := soItems[it.SOLine]
		rest := toFloat(s0["qty"]) - toFloat(s0["delivered"]) - planned[it.SOLine]
		if !isWhole(it.Qty) || it.Qty <= 0 || it.Qty > rest {
			return nil, fmt.Sprintf("baris #%d (%s): qty harus bilangan bulat 1..%v (sisa yang belum dikirim/direncanakan)", n, strField(s0, "name"), rest), nil
		}
		pid := strField(s0, "productId")
		picks, short, err := h.warehousePicks(ctx, in.WarehouseID, pid, it.Qty, claimed)
		if err != nil {
			return nil, "", err
		}
		if short > 0 {
			return nil, fmt.Sprintf("baris #%d (%s): stok di gudang %s kurang %v (batch karantina/recall dan stok yang dipegang DO lain tidak dihitung)", n, strField(s0, "name"), strField(wh, "name"), short), nil
		}
		track := "none"
		if ps, err := h.FS.Collection(colInvParams).Doc(pid).Get(ctx); err == nil {
			if tt := strField(ps.Data(), "trackingType"); tt != "" {
				track = tt
			}
		}
		total += it.Qty
		items = append(items, map[string]any{
			"soLine": int64(it.SOLine), "productId": pid, "name": strField(s0, "name"), "sku": strField(s0, "sku"),
			"qty": int64(it.Qty), "price": toFloat(s0["price"]), "picks": picks, "tracking": track, "serialNos": []any{},
		})
	}
	return map[string]any{
		"soId": in.SOID, "soNumber": strField(so, "soNumber"), "customerId": strField(so, "customerId"), "customerName": strField(so, "customerName"),
		"customerCode": strField(so, "customerCode"), "shipTo": shipTo, "warehouseId": in.WarehouseID, "warehouseName": strField(wh, "name"),
		"plannedDate": in.PlannedDate, "carrier": in.Carrier, "notes": in.Notes, "items": items, "totalQty": total,
	}, "", nil
}

// ListDOs: GET /api/delivery-orders
func (h *Handler) ListDOs(w http.ResponseWriter, r *http.Request) {
	h.listCol(w, r, colDO, nil)
}

// GetDO: GET /api/delivery-orders/{id}
func (h *Handler) GetDO(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colDO, "delivery order tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// DeliverableOrders: GET /api/delivery-orders/deliverable — SO yang masih punya sisa qty untuk dikirim.
func (h *Handler) DeliverableOrders(w http.ResponseWriter, r *http.Request) {
	sos, err := h.listDocs(r.Context(), colSO)
	if err != nil {
		serverError(w, err)
		return
	}
	dos, err := h.listDocs(r.Context(), colDO)
	if err != nil {
		serverError(w, err)
		return
	}
	planned := map[string]map[int]float64{}
	for _, d := range dos {
		if st := strField(d, "status"); st != "draft" && st != "picking" && st != "packed" {
			continue
		}
		id := strField(d, "soId")
		if planned[id] == nil {
			planned[id] = map[int]float64{}
		}
		for _, it := range anyList(d["items"]) {
			planned[id][int(toInt(it["soLine"]))] += toFloat(it["qty"])
		}
	}
	prods, err := h.idMap(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	out := []map[string]any{}
	for _, so := range sos {
		if !soDeliverable(so) {
			continue
		}
		id := strField(so, "id")
		lines := []any{}
		for i, it := range anyList(so["items"]) {
			rest := toFloat(it["qty"]) - toFloat(it["delivered"]) - planned[id][i]
			if rest > 0 {
				lines = append(lines, map[string]any{
					"soLine": int64(i), "productId": strField(it, "productId"), "name": strField(it, "name"), "sku": strField(it, "sku"),
					"qty": toFloat(it["qty"]), "delivered": toFloat(it["delivered"]), "planned": planned[id][i], "remaining": rest,
					"stock": toFloat(prods[strField(it, "productId")]["stock"]),
				})
			}
		}
		if len(lines) > 0 {
			out = append(out, map[string]any{
				"soId": id, "soNumber": strField(so, "soNumber"), "customerName": strField(so, "customerName"), "orderDate": strField(so, "orderDate"),
				"deliveryDate": strField(so, "deliveryDate"), "shipTo": firstNonEmpty(strField(so, "shipTo"), strField(so, "customerAddress")), "lines": lines,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "soNumber") > strField(out[j], "soNumber") })
	writeJSON(w, http.StatusOK, out)
}

// CreateDO: POST /api/delivery-orders — nomor DO-YYYYMM-0001, status draft.
func (h *Handler) CreateDO(w http.ResponseWriter, r *http.Request) {
	var in doInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildDO(r.Context(), &in, "")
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
	period := strings.ReplaceAll(periodOf(ymd(todayWIB())), "-", "")
	ref, _, err := h.createNumbered(r.Context(), colDO, "do_"+period, "DO", period, "doNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateDO: PUT /api/delivery-orders/{id} — hanya draft.
func (h *Handler) UpdateDO(w http.ResponseWriter, r *http.Request) {
	var in doInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colDO, "delivery order tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(old, "status"); st != "draft" {
		writeError(w, http.StatusConflict, "DO berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	if in.SOID != strField(old, "soId") {
		writeError(w, http.StatusBadRequest, "Sales Order pada DO tidak dapat diubah")
		return
	}
	d, msg, err := h.buildDO(r.Context(), &in, ref.ID)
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
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", "draft", "draft", ""))}, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft"}, ups); writeTxError(w, err, "delivery order tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteDO: DELETE /api/delivery-orders/{id} — draft/dibatalkan.
func (h *Handler) DeleteDO(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colDO, "delivery order tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "cancelled" {
		writeError(w, http.StatusConflict, "hanya DO draft/dibatalkan yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PickDO: POST /api/delivery-orders/{id}/pick — mulai picking; stok & alokasi lokasi diperiksa ulang.
func (h *Handler) PickDO(w http.ResponseWriter, r *http.Request) {
	if _, ok := noteFromBody(w, r, false); !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colDO, "delivery order tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" {
		writeError(w, http.StatusConflict, "DO berstatus \""+st+"\" tidak dapat mulai picking")
		return
	}
	in := doInput{SOID: strField(d, "soId"), WarehouseID: strField(d, "warehouseId"), PlannedDate: strField(d, "plannedDate"), ShipTo: strField(d, "shipTo"), Carrier: strField(d, "carrier"), Notes: strField(d, "notes")}
	for _, it := range anyList(d["items"]) {
		in.Items = append(in.Items, doItemInput{SOLine: int(toInt(it["soLine"])), Qty: toFloat(it["qty"])})
	}
	nd, msg, err := h.buildDO(r.Context(), &in, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "items", Value: nd["items"]}, {Path: "status", Value: "picking"}, {Path: "pickedAt", Value: now}, {Path: "pickedByName", Value: name},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "pick", "draft", "picking", ""))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft"}, ups); writeTxError(w, err, "delivery order tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// PackDO: POST /api/delivery-orders/{id}/pack {packages, weightKg, note}
func (h *Handler) PackDO(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Packages int     `json:"packages"`
		WeightKg float64 `json:"weightKg"`
		Note     string  `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.Packages < 1 || in.Packages > 10000 || !validMoney(in.WeightKg) || len(in.Note) > 300 {
		writeError(w, http.StatusBadRequest, "jumlah kemasan 1-10000, berat tidak negatif, catatan maks 300 karakter")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colDO, "delivery order tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "picking" {
		writeError(w, http.StatusConflict, "DO berstatus \""+st+"\" tidak dapat dikemas (harus sedang picking)")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "packed"}, {Path: "packages", Value: int64(in.Packages)}, {Path: "weightKg", Value: in.WeightKg}, {Path: "packedAt", Value: now},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "pack", "picking", "packed", in.Note))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"picking"}, ups); writeTxError(w, err, "delivery order tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ShipDO: POST /api/delivery-orders/{id}/ship — validasi petugas, stock-out atomik, qty terkirim SO bertambah.
func (h *Handler) ShipDO(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Verified   bool   `json:"verified"`
		Carrier    string `json:"carrier"`
		TrackingNo string `json:"trackingNo"`
		VehicleNo  string `json:"vehicleNo"`
		DriverName string `json:"driverName"`
		Note       string `json:"note"`
		Lines      []struct {
			SOLine    int      `json:"soLine"`
			SerialNos []string `json:"serialNos"`
		} `json:"lines"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Carrier, in.TrackingNo, in.VehicleNo, in.DriverName, in.Note = t(in.Carrier), t(in.TrackingNo), t(in.VehicleNo), t(in.DriverName), t(in.Note)
	if !in.Verified {
		writeError(w, http.StatusBadRequest, "petugas wajib memvalidasi kesesuaian barang sebelum keluar (centang validasi)")
		return
	}
	if len(in.Carrier) > 100 || len(in.TrackingNo) > 100 || len(in.VehicleNo) > 30 || len(in.DriverName) > 100 || len(in.Note) > 300 {
		writeError(w, http.StatusBadRequest, "data pengangkut terlalu panjang")
		return
	}
	serialMap := map[int][]string{}
	for _, l := range in.Lines {
		for _, s := range l.SerialNos {
			if s = t(s); s != "" {
				serialMap[l.SOLine] = append(serialMap[l.SOLine], s)
			}
		}
	}
	is, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colDO).Doc(r.PathValue("id"))
	today := ymd(todayWIB())
	var soID string
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if st := strField(d, "status"); st != "packed" {
			return uerr(http.StatusConflict, "DO berstatus \""+st+"\" tidak dapat dikirim (harus sudah dikemas)")
		}
		soID = strField(d, "soId")
		soRef := h.FS.Collection(colSO).Doc(soID)
		soSnap, err := tx.Get(soRef)
		if err != nil {
			if isNotFound(err) {
				return uerr(http.StatusConflict, "Sales Order tidak ditemukan")
			}
			return err
		}
		so := soSnap.Data()
		if !soDeliverable(so) {
			return uerr(http.StatusConflict, "SO berstatus \""+strField(so, "status")+"\" tidak dapat dikirim")
		}
		soItems := anyList(so["items"])
		items := anyList(d["items"])
		doNo := strField(d, "doNumber")
		var moves []invMove
		var owner []int
		for i, it := range items {
			line := int(toInt(it["soLine"]))
			if line < 0 || line >= len(soItems) {
				return uerr(http.StatusConflict, "baris SO pada DO tidak valid")
			}
			qty := toFloat(it["qty"])
			if rest := toFloat(soItems[line]["qty"]) - toFloat(soItems[line]["delivered"]); qty > rest {
				return uerr(http.StatusConflict, fmt.Sprintf("%s: qty DO (%v) melebihi sisa SO (%v)", strField(it, "name"), qty, rest))
			}
			serials := serialMap[line]
			track := strField(it, "tracking")
			if track == "serial" && len(serials) != int(qty) {
				return uerr(http.StatusBadRequest, fmt.Sprintf("%s: isi %v nomor serial (terisi %d)", strField(it, "name"), qty, len(serials)))
			}
			sIdx := 0
			for _, p := range anyList(it["picks"]) {
				q := toFloat(p["qty"])
				m := invMove{
					ProductID: strField(it, "productId"), WarehouseID: strField(d, "warehouseId"), BinID: strField(p, "binId"), LotNo: strField(p, "lotNo"),
					Qty: -q, AffectsTotal: true, Type: "stock_out", SerialStatus: "issued", Reason: "Pengiriman " + doNo, Partner: strField(d, "customerName"),
					RefType: "delivery_order", RefID: ref.ID, RefNumber: strField(d, "soNumber") + " / " + doNo, Date: today,
				}
				if track == "serial" {
					m.Serials = serials[sIdx : sIdx+int(q)]
					sIdx += int(q)
				}
				moves = append(moves, m)
				owner = append(owner, i)
			}
		}
		res, err := h.postMoves(ctx, tx, moves, u, name, is)
		if err != nil {
			return err
		}
		costs := make([]float64, len(items))
		for j, o := range owner {
			costs[o] += res[j].Value
		}
		newItems := make([]any, len(items))
		total := 0.0
		for i, it := range items {
			it["cogs"] = round2(costs[i])
			if sn := serialMap[int(toInt(it["soLine"]))]; len(sn) > 0 {
				arr := make([]any, len(sn))
				for k, v := range sn {
					arr[k] = v
				}
				it["serialNos"] = arr
			}
			newItems[i] = it
			total += costs[i]
			line := int(toInt(it["soLine"]))
			soItems[line]["delivered"] = int64(toFloat(soItems[line]["delivered"]) + toFloat(it["qty"]))
		}
		soOut := make([]any, len(soItems))
		for i, it := range soItems {
			soOut[i] = it
		}
		if err := tx.Update(soRef, []firestore.Update{{Path: "items", Value: soOut}, {Path: "updatedAt", Value: time.Now()}}); err != nil {
			return err
		}
		now := time.Now()
		return tx.Update(ref, []firestore.Update{
			{Path: "status", Value: "shipped"}, {Path: "items", Value: newItems}, {Path: "cogsValue", Value: round2(total)}, {Path: "journal", Value: invJournal("cogs", total)},
			{Path: "carrier", Value: firstNonEmpty(in.Carrier, strField(d, "carrier"))}, {Path: "trackingNo", Value: in.TrackingNo}, {Path: "vehicleNo", Value: in.VehicleNo},
			{Path: "driverName", Value: in.DriverName}, {Path: "shippedAt", Value: now}, {Path: "shippedDate", Value: today},
			{Path: "validatedBy", Value: u.UID}, {Path: "validatedByName", Value: name},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "ship", "packed", "shipped", in.Note))}, {Path: "updatedAt", Value: now},
		})
	})
	if writeTxError(w, err, "delivery order tidak ditemukan") {
		return
	}
	h.refreshSO(r.Context(), soID)
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeliverDO: POST /api/delivery-orders/{id}/deliver {receiverName, receivedDate, proofRef, note} — bukti serah terima.
func (h *Handler) DeliverDO(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ReceiverName string `json:"receiverName"`
		ReceivedDate string `json:"receivedDate"`
		ProofRef     string `json:"proofRef"`
		Note         string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.ReceiverName, in.ReceivedDate, in.ProofRef, in.Note = t(in.ReceiverName), t(in.ReceivedDate), t(in.ProofRef), t(in.Note)
	if in.ReceivedDate == "" {
		in.ReceivedDate = ymd(todayWIB())
	}
	switch {
	case in.ReceiverName == "" || len(in.ReceiverName) > 100:
		writeError(w, http.StatusBadRequest, "nama penerima wajib diisi (maks 100 karakter)")
		return
	case !okDate(in.ReceivedDate) || in.ReceivedDate > ymd(todayWIB()):
		writeError(w, http.StatusBadRequest, "tanggal terima tidak valid atau di masa depan")
		return
	case len(in.ProofRef) > 200 || len(in.Note) > 300:
		writeError(w, http.StatusBadRequest, "referensi bukti maks 200, catatan maks 300 karakter")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colDO, "delivery order tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "shipped" {
		writeError(w, http.StatusConflict, "DO berstatus \""+st+"\" belum dapat dikonfirmasi diterima")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ups := []firestore.Update{
		{Path: "status", Value: "delivered"}, {Path: "deliveredAt", Value: now},
		{Path: "pod", Value: map[string]any{"receiverName": in.ReceiverName, "receivedDate": in.ReceivedDate, "proofRef": in.ProofRef, "note": in.Note, "recordedBy": name}},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "deliver", "shipped", "delivered", in.ReceiverName))}, {Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"shipped"}, ups); writeTxError(w, err, "delivery order tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelDO: POST /api/delivery-orders/{id}/cancel {note} — sebelum dikirim.
func (h *Handler) CancelDO(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.sdTransition(w, r, colDO, "delivery order tidak ditemukan", []string{"draft", "picking", "packed"}, "cancelled", "cancel", true, nil)
	if !ok {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
