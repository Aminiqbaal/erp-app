package handlers

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Lot/Batch & Serial Number Tracking (3.5) + parameter material inventory (pelacakan, reorder point, safety stock).

var trackingTypes = []string{"none", "batch", "serial"}

type invParamInput struct {
	TrackingType        string  `json:"trackingType"`
	ReorderPoint        float64 `json:"reorderPoint"`
	SafetyStock         float64 `json:"safetyStock"`
	LeadTimeDays        int     `json:"leadTimeDays"`
	AvgDailyDemand      float64 `json:"avgDailyDemand"`
	MaxStock            float64 `json:"maxStock"`
	MinOrderQty         float64 `json:"minOrderQty"`
	PreferredSupplierID string  `json:"preferredSupplierId"`
}

func (in *invParamInput) validate() string {
	in.PreferredSupplierID = strings.TrimSpace(in.PreferredSupplierID)
	if in.TrackingType == "" {
		in.TrackingType = "none"
	}
	if in.MinOrderQty == 0 {
		in.MinOrderQty = 1
	}
	switch {
	case !inStrs(trackingTypes, in.TrackingType):
		return "jenis pelacakan harus none, batch, atau serial"
	case !validMoney(in.ReorderPoint) || !validMoney(in.SafetyStock) || !validMoney(in.AvgDailyDemand) || !validMoney(in.MaxStock) || !validMoney(in.MinOrderQty):
		return "parameter stok harus berupa angka valid"
	case in.LeadTimeDays < 0 || in.LeadTimeDays > 365:
		return "lead time 0-365 hari"
	case in.MaxStock > 0 && in.MaxStock < in.ReorderPoint:
		return "stok maksimum tidak boleh lebih kecil dari reorder point"
	case strings.Contains(in.PreferredSupplierID, "/"):
		return "supplier tidak valid"
	}
	return ""
}

// ListInvParams: GET /api/inventory/params — parameter per material (digabung dengan data produk).
func (h *Handler) ListInvParams(w http.ResponseWriter, r *http.Request) {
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
	out := []map[string]any{}
	for _, p := range prods {
		pid := strField(p, "id")
		pr := params[pid]
		trk := strField(pr, "trackingType")
		if trk == "" {
			trk = "none"
		}
		lead := toFloat(pr["leadTimeDays"])
		if lead == 0 {
			lead = toFloat(p["leadTimeDays"])
		}
		out = append(out, map[string]any{
			"productId": pid, "name": strField(p, "name"), "sku": strField(p, "sku"), "productType": strField(p, "productType"), "stock": toFloat(p["stock"]),
			"trackingType": trk, "reorderPoint": toFloat(pr["reorderPoint"]), "safetyStock": toFloat(pr["safetyStock"]), "leadTimeDays": lead,
			"avgDailyDemand": toFloat(pr["avgDailyDemand"]), "maxStock": toFloat(pr["maxStock"]), "minOrderQty": numOr(pr, "minOrderQty", 1),
			"preferredSupplierId": strField(pr, "preferredSupplierId"), "configured": pr != nil,
		})
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "name") < strField(out[j], "name") })
	writeJSON(w, http.StatusOK, out)
}

// PutInvParam: PUT /api/inventory/params/{productId}
func (h *Handler) PutInvParam(w http.ResponseWriter, r *http.Request) {
	var in invParamInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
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
	ref := h.FS.Collection(colInvParams).Doc(pid)
	cur := ""
	if cs, err := ref.Get(r.Context()); err == nil {
		cur = strField(cs.Data(), "trackingType")
	}
	if cur == "" {
		cur = "none"
	}
	if cur != in.TrackingType {
		bals, err := h.docsWhere(r.Context(), colBalances, "productId", pid)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, b := range bals {
			if toFloat(b["qty"]) != 0 {
				writeError(w, http.StatusConflict, "jenis pelacakan tidak dapat diubah selama masih ada saldo stok di gudang; kosongkan stok terlebih dahulu")
				return
			}
		}
		if toFloat(psnap.Data()["stock"]) != 0 {
			tr, err := h.inTransitByProduct(r.Context())
			if err != nil {
				serverError(w, err)
				return
			}
			if tr[pid] != 0 {
				writeError(w, http.StatusConflict, "jenis pelacakan tidak dapat diubah saat ada stok dalam perjalanan")
				return
			}
		}
	}
	u := middleware.FromContext(r.Context())
	if _, err := ref.Set(r.Context(), map[string]any{
		"productId": pid, "trackingType": in.TrackingType, "reorderPoint": in.ReorderPoint, "safetyStock": in.SafetyStock, "leadTimeDays": int64(in.LeadTimeDays),
		"avgDailyDemand": in.AvgDailyDemand, "maxStock": in.MaxStock, "minOrderQty": in.MinOrderQty, "preferredSupplierId": in.PreferredSupplierID,
		"updatedAt": time.Now(), "updatedBy": u.UID,
	}, firestore.MergeAll); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"productId": pid, "ok": true})
}

/* ----------------------------------- batch ----------------------------------- */

// ListLots: GET /api/inventory/lots?productId=
func (h *Handler) ListLots(w http.ResponseWriter, r *http.Request) {
	pid := r.URL.Query().Get("productId")
	var lots []map[string]any
	var err error
	if pid != "" {
		lots, err = h.docsWhere(r.Context(), colLots, "productId", pid)
	} else {
		lots, err = h.listDocs(r.Context(), colLots)
	}
	if err != nil {
		serverError(w, err)
		return
	}
	bals, err := h.listDocs(r.Context(), colBalances)
	if err != nil {
		serverError(w, err)
		return
	}
	onHand := map[string]float64{}
	for _, b := range bals {
		if l := strField(b, "lotNo"); l != "" {
			onHand[strField(b, "productId")+"|"+l] += toFloat(b["qty"])
		}
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	for _, l := range lots {
		l["onHand"] = onHand[strField(l, "productId")+"|"+strField(l, "lotNo")]
		l["daysToExpiry"] = nil
		if e := strField(l, "expiryDate"); e != "" {
			if n, ok := dayDiff(today, e); ok {
				l["daysToExpiry"] = n
				state := "ok"
				if n < 0 {
					state = "expired"
				} else if n <= s.LotExpiryWarnDays {
					state = "expiring"
				}
				l["expiryState"] = state
			}
		}
	}
	sort.SliceStable(lots, func(i, j int) bool {
		a, b := strField(lots[i], "expiryDate"), strField(lots[j], "expiryDate")
		if (a == "") != (b == "") {
			return b == ""
		}
		return a < b
	})
	writeJSON(w, http.StatusOK, lots)
}

// SetLotStatus: POST /api/inventory/lots/{id}/status {status: active|quarantine|recalled, note}
// Batch quarantine/recall tidak dapat dikeluarkan atau ditransfer; penelusuran barang terdampak tersedia di Traceability.
func (h *Handler) SetLotStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if !inStrs([]string{"active", "quarantine", "recalled"}, in.Status) || in.Note == "" || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "status harus active/quarantine/recalled dan alasan wajib diisi (maks 500 karakter)")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colLots).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "batch tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		cur := strField(d, "status")
		if cur == in.Status {
			return nil, uerr(http.StatusConflict, "batch sudah berstatus "+cur)
		}
		return []firestore.Update{
			{Path: "status", Value: in.Status}, {Path: "statusNote", Value: in.Note}, {Path: "statusChangedAt", Value: time.Now()},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "lot_status", cur, in.Status, in.Note))},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ----------------------------------- serial ----------------------------------- */

// ListSerials: GET /api/inventory/serials?productId=&status=
func (h *Handler) ListSerials(w http.ResponseWriter, r *http.Request) {
	pid, st := r.URL.Query().Get("productId"), r.URL.Query().Get("status")
	var list []map[string]any
	var err error
	if pid != "" {
		list, err = h.docsWhere(r.Context(), colSerials, "productId", pid)
	} else {
		list, err = h.listDocs(r.Context(), colSerials)
	}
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
	out := []map[string]any{}
	for _, s := range list {
		if st != "" && strField(s, "status") != st {
			continue
		}
		s["warehouseName"] = strField(whs[strField(s, "warehouseId")], "name")
		s["binCode"] = strField(bins[strField(s, "binId")], "code")
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "serialNo") < strField(out[j], "serialNo") })
	writeJSON(w, http.StatusOK, out)
}

// Traceability: GET /api/inventory/traceability?productId=&lotNo= | &serialNo=
// Menelusuri asal, lokasi saat ini, dan seluruh pergerakan keluar (barang terdampak) suatu batch/serial.
func (h *Handler) Traceability(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	pid, lot, serial := q.Get("productId"), strings.TrimSpace(q.Get("lotNo")), strings.TrimSpace(q.Get("serialNo"))
	if badID(pid) || (lot == "" && serial == "") {
		writeError(w, http.StatusBadRequest, "pilih material dan isi nomor batch atau serial")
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
	moves, err := h.docsWhere(r.Context(), colStockMoves, "productId", pid)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.SliceStable(moves, func(i, j int) bool {
		ti, _ := moves[i]["createdAt"].(time.Time)
		tj, _ := moves[j]["createdAt"].(time.Time)
		return ti.Before(tj)
	})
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
	match := func(m map[string]any) bool {
		if serial != "" {
			for _, s := range strList(m["serialNos"]) {
				if s == serial {
					return true
				}
			}
			return false
		}
		return strField(m, "lotNo") == lot
	}
	history := []map[string]any{}
	affected := []map[string]any{}
	var inQty, outQty float64
	for _, m := range moves {
		if !match(m) {
			continue
		}
		q := signedQtyOf(m)
		if serial != "" {
			q = map[bool]float64{true: 1, false: -1}[q > 0]
		}
		row := map[string]any{
			"date": strField(m, "date"), "type": strField(m, "type"), "reason": strField(m, "reason"), "qty": q, "ref": strField(m, "refNumber"),
			"partner": strField(m, "partner"), "warehouse": strField(whs[strField(m, "warehouseId")], "name"), "bin": strField(bins[strField(m, "binId")], "code"),
		}
		history = append(history, row)
		if m["affectsTotal"] != false {
			if q > 0 {
				inQty += q
			} else {
				outQty -= q
				affected = append(affected, row)
			}
		}
	}
	res := map[string]any{
		"productId": pid, "productName": strField(psnap.Data(), "name"), "lotNo": lot, "serialNo": serial,
		"history": history, "affectedOutbound": affected, "totalIn": inQty, "totalOut": outQty,
	}
	if serial != "" {
		sd, err := h.FS.Collection(colSerials).Doc(serialDocID(pid, serial)).Get(r.Context())
		if err != nil {
			if isNotFound(err) {
				writeError(w, http.StatusNotFound, "nomor serial tidak ditemukan")
				return
			}
			serverError(w, err)
			return
		}
		d := sd.Data()
		d["warehouseName"], d["binCode"] = strField(whs[strField(d, "warehouseId")], "name"), strField(bins[strField(d, "binId")], "code")
		res["serial"] = d
	} else {
		ld, err := h.FS.Collection(colLots).Doc(lotDocID(pid, lot)).Get(r.Context())
		if err != nil {
			if isNotFound(err) {
				writeError(w, http.StatusNotFound, "nomor batch tidak ditemukan")
				return
			}
			serverError(w, err)
			return
		}
		res["lot"] = ld.Data()
		bals, err := h.docsWhere(r.Context(), colBalances, "productId", pid)
		if err != nil {
			serverError(w, err)
			return
		}
		locs := []map[string]any{}
		remaining := 0.0
		for _, b := range bals {
			if strField(b, "lotNo") != lot || toFloat(b["qty"]) <= 0 {
				continue
			}
			remaining += toFloat(b["qty"])
			locs = append(locs, map[string]any{
				"warehouse": strField(whs[strField(b, "warehouseId")], "name"), "bin": strField(bins[strField(b, "binId")], "code"), "qty": toFloat(b["qty"]),
			})
		}
		res["currentLocations"], res["remainingQty"] = locs, remaining
		// transfer yang memuat batch ini
		trs, err := h.listDocs(r.Context(), colTransfers)
		if err != nil {
			serverError(w, err)
			return
		}
		tl := []map[string]any{}
		for _, t := range trs {
			for _, it := range anyList(t["items"]) {
				if strField(it, "productId") == pid && strField(it, "lotNo") == lot {
					tl = append(tl, map[string]any{"transferNumber": strField(t, "transferNumber"), "from": strField(t, "fromWarehouseName"), "to": strField(t, "toWarehouseName"), "status": strField(t, "status"), "qty": it["qty"]})
				}
			}
		}
		res["transfers"] = tl
	}
	writeJSON(w, http.StatusOK, res)
}

// LotAlerts: GET /api/inventory/lot-alerts — batch kedaluwarsa/mendekati kedaluwarsa/ditahan yang masih memiliki stok.
func (h *Handler) LotAlerts(w http.ResponseWriter, r *http.Request) {
	lots, err := h.listDocs(r.Context(), colLots)
	if err != nil {
		serverError(w, err)
		return
	}
	bals, err := h.listDocs(r.Context(), colBalances)
	if err != nil {
		serverError(w, err)
		return
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	onHand := map[string]float64{}
	for _, b := range bals {
		if l := strField(b, "lotNo"); l != "" {
			onHand[strField(b, "productId")+"|"+l] += toFloat(b["qty"])
		}
	}
	today := ymd(todayWIB())
	out := []map[string]any{}
	for _, l := range lots {
		q := onHand[strField(l, "productId")+"|"+strField(l, "lotNo")]
		if q <= 0 {
			continue
		}
		kind, sev, detail := "", "", ""
		if st := strField(l, "status"); st == "recalled" || st == "quarantine" {
			kind, sev, detail = "lot_"+st, "high", "batch berstatus "+st+" masih memiliki stok"
		} else if e := strField(l, "expiryDate"); e != "" {
			if n, ok := dayDiff(today, e); ok {
				switch {
				case n < 0:
					kind, sev, detail = "lot_expired", "high", fmt.Sprintf("kedaluwarsa %d hari lalu", -n)
				case n <= s.LotExpiryWarnDays:
					kind, sev, detail = "lot_expiring", "medium", fmt.Sprintf("kedaluwarsa dalam %d hari", n)
				}
			}
		}
		if kind == "" {
			continue
		}
		out = append(out, map[string]any{
			"lotId": strField(l, "id"), "productId": strField(l, "productId"), "productName": strField(l, "productName"), "lotNo": strField(l, "lotNo"),
			"expiryDate": strField(l, "expiryDate"), "qty": q, "kind": kind, "severity": sev, "detail": detail,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return severityRank(strField(out[i], "severity")) > severityRank(strField(out[j], "severity")) })
	writeJSON(w, http.StatusOK, out)
}
