package handlers

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Warehouse & Bin Location Management (3.7), serta saldo/putaway/picking.

var whTypes = []string{"main", "branch", "transit", "quarantine", "other"}

type warehouseInput struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Address string `json:"address"`
	City    string `json:"city"`
	Manager string `json:"manager"`
	Active  *bool  `json:"active"`
	Notes   string `json:"notes"`
}

func (in *warehouseInput) validate() string {
	t := strings.TrimSpace
	in.Code, in.Name, in.Address, in.City, in.Manager, in.Notes = strings.ToUpper(t(in.Code)), t(in.Name), t(in.Address), t(in.City), t(in.Manager), t(in.Notes)
	if in.Type == "" {
		in.Type = "main"
	}
	switch {
	case !validIdent(in.Code) || len(in.Code) > 20:
		return "kode gudang wajib diisi (maks 20 karakter, tanpa spasi atau /)"
	case in.Name == "" || len(in.Name) > 120:
		return "nama gudang wajib diisi (maks 120 karakter)"
	case !inStrs(whTypes, in.Type):
		return "jenis gudang tidak valid"
	case len(in.Address) > 300 || len(in.City) > 80 || len(in.Manager) > 100 || len(in.Notes) > 500:
		return "alamat maks 300, kota maks 80, penanggung jawab maks 100, catatan maks 500 karakter"
	}
	return ""
}

func (in *warehouseInput) fields() map[string]any {
	return map[string]any{
		"code": in.Code, "name": in.Name, "type": in.Type, "address": in.Address, "city": in.City, "manager": in.Manager,
		"notes": in.Notes, "active": in.Active == nil || *in.Active,
	}
}

func (h *Handler) codeTaken(ctx context.Context, col, field, value, excludeID string, extra func(map[string]any) bool) (bool, error) {
	list, err := h.docsWhere(ctx, col, field, value)
	if err != nil {
		return false, err
	}
	for _, d := range list {
		if strField(d, "id") != excludeID && (extra == nil || extra(d)) {
			return true, nil
		}
	}
	return false, nil
}

// ListWarehouses: GET /api/warehouses
func (h *Handler) ListWarehouses(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colWarehouses)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(list, func(i, j int) bool { return strField(list[i], "code") < strField(list[j], "code") })
	writeJSON(w, http.StatusOK, list)
}

// CreateWarehouse: POST /api/warehouses
func (h *Handler) CreateWarehouse(w http.ResponseWriter, r *http.Request) {
	var in warehouseInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if taken, err := h.codeTaken(r.Context(), colWarehouses, "code", in.Code, "", nil); err != nil {
		serverError(w, err)
		return
	} else if taken {
		writeError(w, http.StatusConflict, "kode gudang sudah dipakai")
		return
	}
	d := in.fields()
	now := time.Now()
	d["createdAt"], d["updatedAt"], d["createdBy"] = now, now, middleware.FromContext(r.Context()).UID
	ref, _, err := h.FS.Collection(colWarehouses).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateWarehouse: PUT /api/warehouses/{id}
func (h *Handler) UpdateWarehouse(w http.ResponseWriter, r *http.Request) {
	var in warehouseInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, _, ok := h.loadDoc(w, r, colWarehouses, "gudang tidak ditemukan")
	if !ok {
		return
	}
	if taken, err := h.codeTaken(r.Context(), colWarehouses, "code", in.Code, ref.ID, nil); err != nil {
		serverError(w, err)
		return
	} else if taken {
		writeError(w, http.StatusConflict, "kode gudang sudah dipakai")
		return
	}
	d := in.fields()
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

// DeleteWarehouse: DELETE /api/warehouses/{id} — ditolak bila punya bin atau saldo stok.
func (h *Handler) DeleteWarehouse(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colWarehouses, "gudang tidak ditemukan")
	if !ok {
		return
	}
	bins, err := h.docsWhere(r.Context(), colBins, "warehouseId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	bals, err := h.docsWhere(r.Context(), colBalances, "warehouseId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, b := range bals {
		if toFloat(b["qty"]) != 0 {
			writeError(w, http.StatusConflict, "gudang masih memiliki saldo stok; pindahkan stok terlebih dahulu atau nonaktifkan gudang")
			return
		}
	}
	if len(bins) > 0 {
		writeError(w, http.StatusConflict, "gudang masih memiliki bin location; hapus bin terlebih dahulu atau nonaktifkan gudang")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* --------------------------------- bin location --------------------------------- */

type binInput struct {
	WarehouseID  string   `json:"warehouseId"`
	Code         string   `json:"code"`
	Zone         string   `json:"zone"`
	Rack         string   `json:"rack"`
	Level        string   `json:"level"`
	Capacity     float64  `json:"capacity"` // unit; 0 = tanpa batas
	AllowedTypes []string `json:"allowedTypes"`
	Active       *bool    `json:"active"`
	Blocked      bool     `json:"blocked"`
	Notes        string   `json:"notes"`
}

func (in *binInput) validate() string {
	t := strings.TrimSpace
	in.WarehouseID, in.Code, in.Zone, in.Rack, in.Level, in.Notes = t(in.WarehouseID), strings.ToUpper(t(in.Code)), strings.ToUpper(t(in.Zone)), strings.ToUpper(t(in.Rack)), t(in.Level), t(in.Notes)
	switch {
	case badID(in.WarehouseID):
		return "gudang wajib dipilih"
	case !validIdent(in.Code) || len(in.Code) > 30:
		return "kode bin wajib diisi (maks 30 karakter, tanpa spasi atau /)"
	case len(in.Zone) > 30 || len(in.Rack) > 30 || len(in.Level) > 30 || len(in.Notes) > 300:
		return "zona/rak/level maks 30 dan catatan maks 300 karakter"
	case !isWhole(in.Capacity) || in.Capacity < 0:
		return "kapasitas harus bilangan bulat 0 atau lebih (0 = tanpa batas)"
	case len(in.AllowedTypes) > 30:
		return "maksimal 30 jenis material diizinkan"
	}
	clean := make([]string, 0, len(in.AllowedTypes))
	for _, x := range in.AllowedTypes {
		if x = t(x); x != "" && len(x) <= 80 {
			clean = append(clean, x)
		}
	}
	in.AllowedTypes = clean
	return ""
}

func (in *binInput) fields() map[string]any {
	at := make([]any, len(in.AllowedTypes))
	for i, x := range in.AllowedTypes {
		at[i] = x
	}
	return map[string]any{
		"warehouseId": in.WarehouseID, "code": in.Code, "zone": in.Zone, "rack": in.Rack, "level": in.Level,
		"capacity": in.Capacity, "allowedTypes": at, "active": in.Active == nil || *in.Active, "blocked": in.Blocked, "notes": in.Notes,
	}
}

// ListBins: GET /api/bin-locations?warehouseId=
func (h *Handler) ListBins(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colBins)
	if err != nil {
		serverError(w, err)
		return
	}
	wh := r.URL.Query().Get("warehouseId")
	out := []map[string]any{}
	for _, b := range list {
		if wh == "" || strField(b, "warehouseId") == wh {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a := strField(out[i], "zone") + "/" + strField(out[i], "rack") + "/" + strField(out[i], "code")
		b := strField(out[j], "zone") + "/" + strField(out[j], "rack") + "/" + strField(out[j], "code")
		return a < b
	})
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) binChecks(ctx context.Context, in *binInput, excludeID string) (string, error) {
	snap, err := h.FS.Collection(colWarehouses).Doc(in.WarehouseID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return "gudang tidak ditemukan", nil
		}
		return "", err
	}
	_ = snap
	taken, err := h.codeTaken(ctx, colBins, "warehouseId", in.WarehouseID, excludeID, func(d map[string]any) bool { return strField(d, "code") == in.Code })
	if err != nil {
		return "", err
	}
	if taken {
		return "kode bin sudah dipakai pada gudang ini", nil
	}
	return "", nil
}

// CreateBin: POST /api/bin-locations
func (h *Handler) CreateBin(w http.ResponseWriter, r *http.Request) {
	var in binInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	msg, err := h.binChecks(r.Context(), &in, "")
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	d := in.fields()
	now := time.Now()
	d["createdAt"], d["updatedAt"], d["createdBy"] = now, now, middleware.FromContext(r.Context()).UID
	ref, _, err := h.FS.Collection(colBins).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateBin: PUT /api/bin-locations/{id}
func (h *Handler) UpdateBin(w http.ResponseWriter, r *http.Request) {
	var in binInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colBins, "bin tidak ditemukan")
	if !ok {
		return
	}
	if strField(old, "warehouseId") != in.WarehouseID {
		writeError(w, http.StatusBadRequest, "bin tidak dapat dipindahkan ke gudang lain")
		return
	}
	msg, err := h.binChecks(r.Context(), &in, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if in.Capacity > 0 {
		bals, err := h.docsWhere(r.Context(), colBalances, "binId", ref.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		used := 0.0
		for _, b := range bals {
			used += toFloat(b["qty"])
		}
		if used > in.Capacity {
			writeError(w, http.StatusConflict, fmt.Sprintf("kapasitas baru (%v) lebih kecil dari isi bin saat ini (%v)", in.Capacity, used))
			return
		}
	}
	d := in.fields()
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

// DeleteBin: DELETE /api/bin-locations/{id} — hanya bin kosong.
func (h *Handler) DeleteBin(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colBins, "bin tidak ditemukan")
	if !ok {
		return
	}
	bals, err := h.docsWhere(r.Context(), colBalances, "binId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, b := range bals {
		if toFloat(b["qty"]) != 0 {
			writeError(w, http.StatusConflict, "bin masih berisi stok; pindahkan stok atau nonaktifkan bin")
			return
		}
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* ------------------------------ saldo, peta, ringkasan ------------------------------ */

func (h *Handler) idMap(ctx context.Context, col string) (map[string]map[string]any, error) {
	list, err := h.listDocs(ctx, col)
	if err != nil {
		return nil, err
	}
	out := make(map[string]map[string]any, len(list))
	for _, d := range list {
		out[strField(d, "id")] = d
	}
	return out, nil
}

// ListBalances: GET /api/inventory/balances?warehouseId=&binId=&productId=
func (h *Handler) ListBalances(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := h.listDocs(r.Context(), colBalances)
	if err != nil {
		serverError(w, err)
		return
	}
	prods, err := h.idMap(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	whs, err := h.idMap(r.Context(), colWarehouses)
	if err != nil {
		serverError(w, err)
		return
	}
	bins, err := h.idMap(r.Context(), colBins)
	if err != nil {
		serverError(w, err)
		return
	}
	lots, err := h.listDocs(r.Context(), colLots)
	if err != nil {
		serverError(w, err)
		return
	}
	lotBy := map[string]map[string]any{}
	for _, l := range lots {
		lotBy[strField(l, "productId")+"|"+strField(l, "lotNo")] = l
	}
	out := []map[string]any{}
	for _, b := range list {
		if toFloat(b["qty"]) == 0 {
			continue
		}
		if v := q.Get("warehouseId"); v != "" && strField(b, "warehouseId") != v {
			continue
		}
		if v := q.Get("binId"); v != "" && strField(b, "binId") != v {
			continue
		}
		if v := q.Get("productId"); v != "" && strField(b, "productId") != v {
			continue
		}
		p := prods[strField(b, "productId")]
		l := lotBy[strField(b, "productId")+"|"+strField(b, "lotNo")]
		out = append(out, map[string]any{
			"id": strField(b, "id"), "productId": strField(b, "productId"), "productName": strField(p, "name"), "sku": strField(p, "sku"),
			"productType": strField(p, "productType"), "warehouseId": strField(b, "warehouseId"), "warehouseName": strField(whs[strField(b, "warehouseId")], "name"),
			"binId": strField(b, "binId"), "binCode": strField(bins[strField(b, "binId")], "code"), "zone": strField(bins[strField(b, "binId")], "zone"),
			"lotNo": strField(b, "lotNo"), "expiryDate": strField(l, "expiryDate"), "lotStatus": strField(l, "status"), "qty": toFloat(b["qty"]),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		a := strField(out[i], "warehouseName") + strField(out[i], "binCode") + strField(out[i], "productName")
		b := strField(out[j], "warehouseName") + strField(out[j], "binCode") + strField(out[j], "productName")
		return a < b
	})
	writeJSON(w, http.StatusOK, out)
}

// StockSummary: GET /api/inventory/stock-summary — total, per gudang, belum dialokasikan, dalam perjalanan per produk.
func (h *Handler) StockSummary(w http.ResponseWriter, r *http.Request) {
	prods, err := h.listDocs(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	bals, err := h.listDocs(r.Context(), colBalances)
	if err != nil {
		serverError(w, err)
		return
	}
	tr, err := h.inTransitByProduct(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	params, err := h.idMap(r.Context(), colInvParams)
	if err != nil {
		serverError(w, err)
		return
	}
	perWh := map[string]map[string]float64{}
	alloc := map[string]float64{}
	for _, b := range bals {
		pid := strField(b, "productId")
		if perWh[pid] == nil {
			perWh[pid] = map[string]float64{}
		}
		perWh[pid][strField(b, "warehouseId")] += toFloat(b["qty"])
		alloc[pid] += toFloat(b["qty"])
	}
	out := []map[string]any{}
	for _, p := range prods {
		pid := strField(p, "id")
		total := toFloat(p["stock"])
		un := total - alloc[pid] - tr[pid]
		whMap := map[string]any{}
		for k, v := range perWh[pid] {
			whMap[k] = v
		}
		trk := strField(params[pid], "trackingType")
		if trk == "" {
			trk = "none"
		}
		out = append(out, map[string]any{
			"productId": pid, "name": strField(p, "name"), "sku": strField(p, "sku"), "productType": strField(p, "productType"),
			"total": total, "allocated": alloc[pid], "inTransit": tr[pid], "unallocated": un, "perWarehouse": whMap, "trackingType": trk,
		})
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "name") < strField(out[j], "name") })
	writeJSON(w, http.StatusOK, out)
}

// WarehouseMap: GET /api/warehouses/{id}/map — peta lokasi: zona > rak > bin beserta isi dan utilisasi.
func (h *Handler) WarehouseMap(w http.ResponseWriter, r *http.Request) {
	ref, wh, ok := h.loadDoc(w, r, colWarehouses, "gudang tidak ditemukan")
	if !ok {
		return
	}
	bins, err := h.docsWhere(r.Context(), colBins, "warehouseId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	bals, err := h.docsWhere(r.Context(), colBalances, "warehouseId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	prods, err := h.idMap(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	byBin := map[string][]map[string]any{}
	used := map[string]float64{}
	for _, b := range bals {
		q := toFloat(b["qty"])
		if q <= 0 {
			continue
		}
		bid := strField(b, "binId")
		used[bid] += q
		byBin[bid] = append(byBin[bid], map[string]any{
			"productId": strField(b, "productId"), "productName": strField(prods[strField(b, "productId")], "name"), "lotNo": strField(b, "lotNo"), "qty": q,
		})
	}
	type rackT struct {
		Rack string
		Bins []map[string]any
	}
	zones := map[string]map[string]*rackT{}
	var totalCap, totalUsed float64
	unbinned := used["-"] + used[""]
	for _, b := range bins {
		zone, rack := strField(b, "zone"), strField(b, "rack")
		if zone == "" {
			zone = "(tanpa zona)"
		}
		if zones[zone] == nil {
			zones[zone] = map[string]*rackT{}
		}
		if zones[zone][rack] == nil {
			zones[zone][rack] = &rackT{Rack: rack}
		}
		cap := toFloat(b["capacity"])
		u := used[strField(b, "id")]
		util := 0.0
		if cap > 0 {
			util = round2(u / cap * 100)
			totalCap += cap
		}
		totalUsed += u
		zones[zone][rack].Bins = append(zones[zone][rack].Bins, map[string]any{
			"id": strField(b, "id"), "code": strField(b, "code"), "level": strField(b, "level"), "capacity": cap, "used": u, "utilization": util,
			"allowedTypes": b["allowedTypes"], "active": b["active"] != false, "blocked": b["blocked"] == true, "contents": byBin[strField(b, "id")],
		})
	}
	zoneKeys := make([]string, 0, len(zones))
	for z := range zones {
		zoneKeys = append(zoneKeys, z)
	}
	sort.Strings(zoneKeys)
	outZones := []map[string]any{}
	for _, z := range zoneKeys {
		rackKeys := make([]string, 0, len(zones[z]))
		for rk := range zones[z] {
			rackKeys = append(rackKeys, rk)
		}
		sort.Strings(rackKeys)
		racks := []map[string]any{}
		for _, rk := range rackKeys {
			rt := zones[z][rk]
			sort.Slice(rt.Bins, func(i, j int) bool { return strField(rt.Bins[i], "code") < strField(rt.Bins[j], "code") })
			racks = append(racks, map[string]any{"rack": rt.Rack, "bins": rt.Bins})
		}
		outZones = append(outZones, map[string]any{"zone": z, "racks": racks})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"warehouse": wh, "zones": outZones, "unbinnedQty": unbinned,
		"totals": map[string]any{"bins": len(bins), "capacity": totalCap, "used": totalUsed},
	})
}

// Availability: GET /api/inventory/availability?warehouseId=&productId= — saldo per bin/batch (urut FEFO) untuk memilih barang keluar.
func (h *Handler) Availability(w http.ResponseWriter, r *http.Request) {
	rows, err := h.pickCandidates(r.Context(), r.URL.Query().Get("warehouseId"), r.URL.Query().Get("productId"))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

// pickCandidates: saldo tersedia (tanpa batch quarantine/recall) diurutkan FEFO lalu FIFO.
func (h *Handler) pickCandidates(ctx context.Context, whID, pid string) ([]map[string]any, error) {
	if badID(whID) || badID(pid) {
		return []map[string]any{}, nil
	}
	bals, err := h.docsWhere(ctx, colBalances, "productId", pid)
	if err != nil {
		return nil, err
	}
	lots, err := h.docsWhere(ctx, colLots, "productId", pid)
	if err != nil {
		return nil, err
	}
	lotBy := map[string]map[string]any{}
	for _, l := range lots {
		lotBy[strField(l, "lotNo")] = l
	}
	bins, err := h.idMap(ctx, colBins)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, b := range bals {
		q := toFloat(b["qty"])
		if q <= 0 || strField(b, "warehouseId") != whID {
			continue
		}
		l := lotBy[strField(b, "lotNo")]
		st := strField(l, "status")
		out = append(out, map[string]any{
			"binId": strField(b, "binId"), "binCode": strField(bins[strField(b, "binId")], "code"), "lotNo": strField(b, "lotNo"),
			"expiryDate": strField(l, "expiryDate"), "receivedDate": strField(l, "receivedDate"), "lotStatus": st, "qty": q,
			"available": st != "quarantine" && st != "recalled",
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		ei, ej := strField(out[i], "expiryDate"), strField(out[j], "expiryDate")
		if (ei == "") != (ej == "") {
			return ej == ""
		}
		if ei != ej {
			return ei < ej
		}
		if a, b := strField(out[i], "receivedDate"), strField(out[j], "receivedDate"); a != b {
			return a < b
		}
		return strField(out[i], "binCode") < strField(out[j], "binCode")
	})
	return out, nil
}

// PickSuggest: GET /api/inventory/pick-suggest?warehouseId=&productId=&qty= — instruksi picking (FEFO/FIFO).
func (h *Handler) PickSuggest(w http.ResponseWriter, r *http.Request) {
	need, _ := strconv.ParseFloat(r.URL.Query().Get("qty"), 64)
	if badNumber(need) || need <= 0 {
		writeError(w, http.StatusBadRequest, "qty harus lebih dari 0")
		return
	}
	rows, err := h.pickCandidates(r.Context(), r.URL.Query().Get("warehouseId"), r.URL.Query().Get("productId"))
	if err != nil {
		serverError(w, err)
		return
	}
	picks := []map[string]any{}
	left := need
	for _, c := range rows {
		if c["available"] != true || left <= 0 {
			continue
		}
		take := toFloat(c["qty"])
		if take > left {
			take = left
		}
		picks = append(picks, map[string]any{
			"binId": c["binId"], "binCode": c["binCode"], "lotNo": c["lotNo"], "expiryDate": c["expiryDate"], "available": c["qty"], "take": take,
		})
		left -= take
	}
	writeJSON(w, http.StatusOK, map[string]any{"picks": picks, "shortfall": left})
}

// PutawaySuggest: GET /api/inventory/putaway-suggest?warehouseId=&productId=&qty= — rekomendasi bin penempatan.
func (h *Handler) PutawaySuggest(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	whID, pid := q.Get("warehouseId"), q.Get("productId")
	qty, _ := strconv.ParseFloat(q.Get("qty"), 64)
	if badID(whID) || badID(pid) || badNumber(qty) || qty < 0 {
		writeError(w, http.StatusBadRequest, "warehouseId, productId, qty tidak valid")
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
	ptype := strField(psnap.Data(), "productType")
	bins, err := h.docsWhere(r.Context(), colBins, "warehouseId", whID)
	if err != nil {
		serverError(w, err)
		return
	}
	bals, err := h.docsWhere(r.Context(), colBalances, "warehouseId", whID)
	if err != nil {
		serverError(w, err)
		return
	}
	used := map[string]float64{}
	has := map[string]bool{}
	for _, b := range bals {
		bq := toFloat(b["qty"])
		if bq <= 0 {
			continue
		}
		used[strField(b, "binId")] += bq
		if strField(b, "productId") == pid {
			has[strField(b, "binId")] = true
		}
	}
	out := []map[string]any{}
	for _, b := range bins {
		if b["active"] == false {
			continue
		}
		id := strField(b, "id")
		capq, u := toFloat(b["capacity"]), used[id]
		reason := ""
		if b["blocked"] == true {
			reason = "bin diblokir"
		} else if allowed := strList(b["allowedTypes"]); len(allowed) > 0 && !inStrs(allowed, ptype) {
			reason = "jenis material tidak diizinkan"
		} else if capq > 0 && u+qty > capq {
			reason = fmt.Sprintf("kapasitas tidak cukup (sisa %v)", capq-u)
		}
		util := 0.0
		if capq > 0 {
			util = (u + qty) / capq * 100
		}
		score := 100 - util
		if capq == 0 {
			score = 50
		}
		if has[id] {
			score += 50
		}
		out = append(out, map[string]any{
			"binId": id, "code": strField(b, "code"), "zone": strField(b, "zone"), "rack": strField(b, "rack"), "capacity": capq, "used": u,
			"remaining": capq - u, "hasProduct": has[id], "feasible": reason == "", "reason": reason, "score": round2(score),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i]["feasible"] == true) != (out[j]["feasible"] == true) {
			return out[i]["feasible"] == true
		}
		return toFloat(out[i]["score"]) > toFloat(out[j]["score"])
	})
	writeJSON(w, http.StatusOK, out)
}

/* ------------------------------ putaway & pindah bin ------------------------------ */

type putawayInput struct {
	ProductID   string   `json:"productId"`
	WarehouseID string   `json:"warehouseId"`
	BinID       string   `json:"binId"`
	Qty         float64  `json:"qty"`
	LotNo       string   `json:"lotNo"`
	MfgDate     string   `json:"mfgDate"`
	ExpiryDate  string   `json:"expiryDate"`
	Supplier    string   `json:"supplier"`
	SerialNos   []string `json:"serialNos"`
	Note        string   `json:"note"`
}

func okDate(s string) bool {
	if s == "" {
		return true
	}
	_, ok := parseDay(s)
	return ok
}

// Putaway: POST /api/inventory/putaway — menempatkan stok yang belum dialokasikan (mis. hasil Goods Receipt / saldo awal) ke bin.
func (h *Handler) Putaway(w http.ResponseWriter, r *http.Request) {
	var in putawayInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if badID(in.ProductID) || !isWhole(in.Qty) || in.Qty <= 0 || len(in.Note) > 300 || !okDate(in.MfgDate) || !okDate(in.ExpiryDate) {
		writeError(w, http.StatusBadRequest, "produk, qty (bilangan bulat > 0), tanggal (YYYY-MM-DD), dan catatan (maks 300) harus valid")
		return
	}
	ps, err := h.FS.Collection("products").Doc(in.ProductID).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "produk tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	msg, err := h.validateLocation(r.Context(), newInvLoc(), in.WarehouseID, in.BinID, strField(ps.Data(), "productType"), in.Qty)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	un, err := h.unallocatedFor(r.Context(), in.ProductID)
	if err != nil {
		serverError(w, err)
		return
	}
	if in.Qty > un {
		writeError(w, http.StatusConflict, fmt.Sprintf("qty melebihi stok yang belum dialokasikan (%v)", un))
		return
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		_, err := h.postMoves(ctx, tx, []invMove{{
			ProductID: in.ProductID, WarehouseID: in.WarehouseID, BinID: in.BinID, LotNo: in.LotNo, Serials: in.SerialNos, Qty: in.Qty,
			AffectsTotal: false, Type: "putaway", Reason: "penempatan", RefType: "putaway", RefNumber: in.Note, Date: ymd(todayWIB()),
			Lot: invLotInfo{MfgDate: in.MfgDate, ExpiryDate: in.ExpiryDate, Supplier: in.Supplier},
		}}, u, name, s)
		return err
	})
	if writeTxError(w, err, "data tidak ditemukan") {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "unallocatedLeft": un - in.Qty})
}

// AllocateAll: POST /api/inventory/allocate-all {warehouseId, binId} — menempatkan seluruh stok belum dialokasikan
// produk non-batch/serial ke satu lokasi (saldo awal).
func (h *Handler) AllocateAll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WarehouseID string `json:"warehouseId"`
		BinID       string `json:"binId"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	lc := newInvLoc()
	if msg, err := h.validateLocation(r.Context(), lc, in.WarehouseID, in.BinID, "", 0); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	prods, err := h.listDocs(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	params, err := h.idMap(r.Context(), colInvParams)
	if err != nil {
		serverError(w, err)
		return
	}
	bals, err := h.allocatedByProduct(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	tr, err := h.inTransitByProduct(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	done, skipped := 0, 0
	for _, p := range prods {
		pid := strField(p, "id")
		if t := strField(params[pid], "trackingType"); t == "batch" || t == "serial" {
			skipped++
			continue
		}
		un := toFloat(p["stock"]) - bals[pid] - tr[pid]
		if un <= 0 || !isWhole(un) {
			continue
		}
		if msg, err := h.validateLocation(r.Context(), lc, in.WarehouseID, in.BinID, strField(p, "productType"), un); err != nil || msg != "" {
			skipped++
			continue
		}
		err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
			_, e := h.postMoves(ctx, tx, []invMove{{
				ProductID: pid, WarehouseID: in.WarehouseID, BinID: in.BinID, Qty: un, AffectsTotal: false, Type: "putaway",
				Reason: "saldo awal", RefType: "putaway", RefNumber: "alokasi saldo awal", Date: ymd(todayWIB()),
			}}, u, name, s)
			return e
		})
		if err != nil {
			skipped++
			continue
		}
		done++
	}
	writeJSON(w, http.StatusOK, map[string]any{"allocated": done, "skipped": skipped})
}

// BinMove: POST /api/inventory/bin-moves {warehouseId, productId, fromBinId, toBinId, qty, lotNo, serialNos, note}
func (h *Handler) BinMove(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WarehouseID string   `json:"warehouseId"`
		ProductID   string   `json:"productId"`
		FromBinID   string   `json:"fromBinId"`
		ToBinID     string   `json:"toBinId"`
		Qty         float64  `json:"qty"`
		LotNo       string   `json:"lotNo"`
		SerialNos   []string `json:"serialNos"`
		Note        string   `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if badID(in.ProductID) || !isWhole(in.Qty) || in.Qty <= 0 || in.FromBinID == in.ToBinID || len(in.Note) > 300 {
		writeError(w, http.StatusBadRequest, "produk, qty (bilangan bulat > 0), dan bin asal/tujuan yang berbeda wajib diisi")
		return
	}
	ps, err := h.FS.Collection("products").Doc(in.ProductID).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "produk tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	lc := newInvLoc()
	if msg, err := h.validateLocation(r.Context(), lc, in.WarehouseID, in.FromBinID, "", 0); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, "bin asal: "+msg)
		return
	}
	if msg, err := h.validateLocation(r.Context(), lc, in.WarehouseID, in.ToBinID, strField(ps.Data(), "productType"), in.Qty); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, "bin tujuan: "+msg)
		return
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := "bin move"
	if in.Note != "" {
		ref = in.Note
	}
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		_, e := h.postMoves(ctx, tx, []invMove{
			{ProductID: in.ProductID, WarehouseID: in.WarehouseID, BinID: in.FromBinID, LotNo: in.LotNo, Serials: in.SerialNos, SerialStatus: "in_stock", Qty: -in.Qty,
				AffectsTotal: false, Type: "bin_move", Reason: "pindah bin", RefType: "bin_move", RefNumber: ref, Date: ymd(todayWIB())},
			{ProductID: in.ProductID, WarehouseID: in.WarehouseID, BinID: in.ToBinID, LotNo: in.LotNo, Serials: in.SerialNos, SerialStatus: "in_stock", Qty: in.Qty,
				AffectsTotal: false, Type: "bin_move", Reason: "pindah bin", RefType: "bin_move", RefNumber: ref, Date: ymd(todayWIB())},
		}, u, name, s)
		return e
	})
	if writeTxError(w, err, "data tidak ditemukan") {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
