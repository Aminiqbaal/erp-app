package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/mail"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Transportation Management (7.2).
// transport_order.status: draft -> assigned (carrier/armada dipilih) -> docs_issued -> in_transit -> delivered -> closed (rekonsiliasi) ; cancelled

const reconcileTolerancePct = 10.0

type rateIn struct {
	ID          string  `json:"id"`
	Mode        string  `json:"mode"`
	Origin      string  `json:"origin"`
	Destination string  `json:"destination"`
	BaseCharge  float64 `json:"baseCharge"`
	PerKg       float64 `json:"perKg"`
	MinCharge   float64 `json:"minCharge"`
	TransitDays int     `json:"transitDays"`
	SlaDays     int     `json:"slaDays"`
	MaxKg       float64 `json:"maxKg"`
}

type carrierInput struct {
	Name        string   `json:"name"`
	ContactName string   `json:"contactName"`
	Phone       string   `json:"phone"`
	Email       string   `json:"email"`
	Status      string   `json:"status"`
	Notes       string   `json:"notes"`
	Rates       []rateIn `json:"rates"`
}

func (in *carrierInput) validate() string {
	t := strings.TrimSpace
	in.Name, in.ContactName, in.Phone, in.Email, in.Notes = t(in.Name), t(in.ContactName), t(in.Phone), t(in.Email), t(in.Notes)
	if in.Status == "" {
		in.Status = "active"
	}
	switch {
	case in.Name == "" || len(in.Name) > 150:
		return "nama carrier wajib diisi (maks 150 karakter)"
	case in.Status != "active" && in.Status != "inactive":
		return "status harus active atau inactive"
	case len(in.ContactName) > 100 || len(in.Phone) > 50 || len(in.Notes) > 500:
		return "kontak maks 100, telepon maks 50, catatan maks 500 karakter"
	case len(in.Rates) > 50:
		return "maksimal 50 baris tarif per carrier"
	}
	if in.Email != "" {
		if _, err := mail.ParseAddress(in.Email); err != nil {
			return "format email tidak valid"
		}
	}
	for i := range in.Rates {
		r := &in.Rates[i]
		r.Origin, r.Destination = t(r.Origin), t(r.Destination)
		n := i + 1
		switch {
		case !inStrs(shipModes, r.Mode):
			return fmt.Sprintf("tarif #%d: moda tidak valid", n)
		case len(r.Origin) > 80 || len(r.Destination) > 80:
			return fmt.Sprintf("tarif #%d: kota maks 80 karakter", n)
		case !validMoney(r.BaseCharge) || !validMoney(r.PerKg) || !validMoney(r.MinCharge) || !validMoney(r.MaxKg):
			return fmt.Sprintf("tarif #%d: nominal/kapasitas harus berupa angka valid", n)
		case r.BaseCharge == 0 && r.PerKg == 0 && r.MinCharge == 0:
			return fmt.Sprintf("tarif #%d: isi biaya dasar, tarif per kg, atau minimum charge", n)
		case r.TransitDays < 0 || r.TransitDays > 365 || r.SlaDays < 0 || r.SlaDays > 365:
			return fmt.Sprintf("tarif #%d: transit/SLA 0-365 hari", n)
		}
	}
	return ""
}

func (h *Handler) carrierFields(in *carrierInput) map[string]any {
	rates := make([]any, 0, len(in.Rates))
	for _, r := range in.Rates {
		id := r.ID
		if id == "" {
			id = h.FS.Collection("ids").NewDoc().ID
		}
		rates = append(rates, map[string]any{
			"id": id, "mode": r.Mode, "origin": r.Origin, "destination": r.Destination, "baseCharge": r.BaseCharge,
			"perKg": r.PerKg, "minCharge": r.MinCharge, "transitDays": int64(r.TransitDays), "slaDays": int64(r.SlaDays), "maxKg": r.MaxKg,
		})
	}
	return map[string]any{
		"name": in.Name, "contactName": in.ContactName, "phone": in.Phone, "email": in.Email,
		"status": in.Status, "notes": in.Notes, "rates": rates,
	}
}

func (h *Handler) carrierNameTaken(ctx context.Context, name, excludeID string) (bool, error) {
	list, err := h.docsWhere(ctx, colCarriers, "name", name)
	if err != nil {
		return false, err
	}
	for _, c := range list {
		if strField(c, "id") != excludeID {
			return true, nil
		}
	}
	return false, nil
}

// ListCarriers: GET /api/carriers
func (h *Handler) ListCarriers(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colCarriers)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(strField(list[i], "name")) < strings.ToLower(strField(list[j], "name")) })
	writeJSON(w, http.StatusOK, list)
}

// CreateCarrier: POST /api/carriers
func (h *Handler) CreateCarrier(w http.ResponseWriter, r *http.Request) {
	var in carrierInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if taken, err := h.carrierNameTaken(r.Context(), in.Name, ""); err != nil {
		serverError(w, err)
		return
	} else if taken {
		writeError(w, http.StatusConflict, "nama carrier sudah terdaftar")
		return
	}
	d := h.carrierFields(&in)
	now := time.Now()
	d["createdAt"], d["updatedAt"], d["createdBy"] = now, now, middleware.FromContext(r.Context()).UID
	ref, _, err := h.FS.Collection(colCarriers).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateCarrier: PUT /api/carriers/{id}
func (h *Handler) UpdateCarrier(w http.ResponseWriter, r *http.Request) {
	var in carrierInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, _, ok := h.loadDoc(w, r, colCarriers, "carrier tidak ditemukan")
	if !ok {
		return
	}
	if taken, err := h.carrierNameTaken(r.Context(), in.Name, ref.ID); err != nil {
		serverError(w, err)
		return
	} else if taken {
		writeError(w, http.StatusConflict, "nama carrier sudah terdaftar")
		return
	}
	d := h.carrierFields(&in)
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

// DeleteCarrier: DELETE /api/carriers/{id} — ditolak bila sudah dipakai transport order.
func (h *Handler) DeleteCarrier(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colCarriers, "carrier tidak ditemukan")
	if !ok {
		return
	}
	tos, err := h.docsWhere(r.Context(), colTransport, "carrierId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(tos) > 0 {
		writeError(w, http.StatusConflict, "carrier sudah dipakai transport order; nonaktifkan saja")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* ------------------------------ opsi & perbandingan ------------------------------ */

func rateCost(rt map[string]any, weightKg float64) float64 {
	c := toFloat(rt["baseCharge"]) + toFloat(rt["perKg"])*weightKg
	if m := toFloat(rt["minCharge"]); c < m {
		c = m
	}
	return round2(c)
}

func carrierOnTime(tos []map[string]any) map[string]any {
	type c struct{ ok, n int }
	m := map[string]*c{}
	for _, to := range tos {
		id := strField(to, "carrierId")
		if id == "" || (strField(to, "status") != "delivered" && strField(to, "status") != "closed") {
			continue
		}
		if _, has := to["onTime"]; !has {
			continue
		}
		if m[id] == nil {
			m[id] = &c{}
		}
		m[id].n++
		if to["onTime"] == true {
			m[id].ok++
		}
	}
	out := map[string]any{}
	for id, v := range m {
		out[id] = round2(float64(v.ok) / float64(v.n) * 100)
	}
	return out
}

// transportOptions membandingkan carrier (biaya, kapasitas, transit, SLA) dan armada sendiri untuk sebuah rencana.
func (h *Handler) transportOptions(ctx context.Context, plan map[string]any, selfTO string) ([]map[string]any, error) {
	weight, volume := toFloat(plan["totalWeightKg"]), toFloat(plan["totalVolumeM3"])
	mode := strField(plan, "mode")
	origin := strings.ToLower(strField(plan, "originCity"))
	dests := map[string]bool{}
	for _, c := range strList(plan["destCities"]) {
		dests[strings.ToLower(c)] = true
	}
	dist := toFloat(plan["distanceKm"])
	today := ymd(todayWIB())
	planned, _ := dayDiff(strField(plan, "plannedDepartDate"), strField(plan, "plannedArrivalDate"))

	carriers, err := h.listDocs(ctx, colCarriers)
	if err != nil {
		return nil, err
	}
	tos, err := h.listDocs(ctx, colTransport)
	if err != nil {
		return nil, err
	}
	hist := carrierOnTime(tos)
	var out []map[string]any
	for _, c := range carriers {
		if c["status"] == "inactive" {
			continue
		}
		for _, rt := range anyList(c["rates"]) {
			if strField(rt, "mode") != mode {
				continue
			}
			if o := strings.ToLower(strField(rt, "origin")); o != "" && o != origin {
				continue
			}
			if d := strings.ToLower(strField(rt, "destination")); d != "" && !dests[d] {
				continue
			}
			var reasons []any
			if mk := toFloat(rt["maxKg"]); mk > 0 && weight > mk {
				reasons = append(reasons, fmt.Sprintf("muatan %.0f kg melebihi kapasitas tarif %.0f kg", weight, mk))
			}
			var onTime any
			if v, ok := hist[strField(c, "id")]; ok {
				onTime = v
			}
			out = append(out, map[string]any{
				"type": "carrier", "carrierId": strField(c, "id"), "rateId": strField(rt, "id"), "name": strField(c, "name"),
				"mode": mode, "route": strings.TrimSpace(strField(rt, "origin") + " → " + strField(rt, "destination")),
				"estimatedCost": rateCost(rt, weight), "transitDays": toInt(rt["transitDays"]), "slaDays": toInt(rt["slaDays"]),
				"feasible": len(reasons) == 0, "reasons": reasons, "historicalOnTimeRate": onTime,
			})
		}
	}
	if mode == "road" || mode == "courier" {
		vehicles, err := h.listDocs(ctx, colVehicles)
		if err != nil {
			return nil, err
		}
		for _, v := range vehicles {
			if strField(v, "status") == "inactive" {
				continue
			}
			rs := vehicleBlockers(v, weight, volume, today, selfTO)
			reasons := make([]any, len(rs))
			for i, x := range rs {
				reasons[i] = x
			}
			var cost any
			if cpk := toFloat(v["costPerKm"]); dist > 0 && cpk > 0 {
				cost = round2(dist * cpk)
			}
			out = append(out, map[string]any{
				"type": "own_fleet", "vehicleId": strField(v, "id"), "plateNumber": strField(v, "plateNumber"),
				"name": "Armada sendiri — " + strField(v, "plateNumber"), "mode": mode, "route": "",
				"driverName": strField(v, "defaultDriver"), "estimatedCost": cost, "transitDays": int64(planned), "slaDays": int64(0),
				"feasible": len(rs) == 0, "reasons": reasons, "historicalOnTimeRate": nil,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		fi, fj := out[i]["feasible"] == true, out[j]["feasible"] == true
		if fi != fj {
			return fi
		}
		ci, oki := out[i]["estimatedCost"].(float64)
		cj, okj := out[j]["estimatedCost"].(float64)
		if oki != okj {
			return oki
		}
		return ci < cj
	})
	return out, nil
}

// TransportOptions: GET /api/transport-orders/options?planId=
func (h *Handler) TransportOptions(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("planId")
	if badID(id) {
		writeError(w, http.StatusBadRequest, "planId wajib diisi")
		return
	}
	snap, err := h.FS.Collection(colShipPlans).Doc(id).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "rencana pengiriman tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	opts, err := h.transportOptions(r.Context(), snap.Data(), r.URL.Query().Get("transportOrderId"))
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, opts)
}

/* ------------------------------- transport order ------------------------------- */

// ListTransportOrders: GET /api/transport-orders
func (h *Handler) ListTransportOrders(w http.ResponseWriter, r *http.Request) {
	h.listCol(w, r, colTransport, nil)
}

// GetTransportOrder: GET /api/transport-orders/{id}
func (h *Handler) GetTransportOrder(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colTransport, "transport order tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateTransportOrder: POST /api/transport-orders {planId} — dari rencana pengiriman yang disetujui.
func (h *Handler) CreateTransportOrder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PlanID string `json:"planId"`
		Notes  string `json:"notes"`
	}
	if err := decode(w, r, &in); err != nil || badID(in.PlanID) || len(in.Notes) > 500 {
		writeError(w, http.StatusBadRequest, "pilih rencana pengiriman (catatan maks 500 karakter)")
		return
	}
	snap, err := h.FS.Collection(colShipPlans).Doc(in.PlanID).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "rencana pengiriman tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	plan := snap.Data()
	if st := strField(plan, "status"); st != "approved" {
		writeError(w, http.StatusConflict, "hanya rencana yang sudah disetujui yang dapat dibuatkan transport order (status: "+st+")")
		return
	}
	existing, err := h.docsWhere(r.Context(), colTransport, "planId", in.PlanID)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, e := range existing {
		if s := strField(e, "status"); s != "cancelled" {
			writeError(w, http.StatusConflict, "rencana ini sudah memiliki transport order "+strField(e, "orderNumber"))
			return
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	period := todayWIB().Format("200601")
	d := map[string]any{
		"planId": in.PlanID, "planNumber": strField(plan, "planNumber"), "planName": strField(plan, "name"),
		"shipmentIds": plan["shipmentIds"], "shipmentNumbers": plan["shipmentNumbers"], "shipmentCount": plan["shipmentCount"],
		"mode": strField(plan, "mode"), "originCity": strField(plan, "originCity"), "destCities": plan["destCities"],
		"totalWeightKg": toFloat(plan["totalWeightKg"]), "totalVolumeM3": toFloat(plan["totalVolumeM3"]),
		"plannedDepartDate": strField(plan, "plannedDepartDate"), "plannedArrivalDate": strField(plan, "plannedArrivalDate"),
		"distanceKm": toFloat(plan["distanceKm"]), "notes": strings.TrimSpace(in.Notes),
		"status": "draft", "assignType": "", "vehicleId": "", "vehiclePlate": "", "driverName": "", "carrierId": "", "carrierName": "",
		"rateId": "", "estimatedCost": float64(0), "comparison": []any{}, "incidents": []any{},
		"history":   []any{histEntry(u, name, "create", "", "draft", "")},
		"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name,
	}
	ref, _, err := h.createNumbered(r.Context(), colTransport, "to_"+period, "TO", period, "orderNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// AssignTransport: POST /api/transport-orders/{id}/assign
// {assignType: carrier|own_fleet, carrierId, rateId, vehicleId, driverName, selectionNote}
func (h *Handler) AssignTransport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AssignType    string `json:"assignType"`
		CarrierID     string `json:"carrierId"`
		RateID        string `json:"rateId"`
		VehicleID     string `json:"vehicleId"`
		DriverName    string `json:"driverName"`
		SelectionNote string `json:"selectionNote"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.DriverName, in.SelectionNote = strings.TrimSpace(in.DriverName), strings.TrimSpace(in.SelectionNote)
	if (in.AssignType != "carrier" && in.AssignType != "own_fleet") || len(in.DriverName) > 100 || len(in.SelectionNote) > 500 ||
		strings.Contains(in.CarrierID+in.RateID+in.VehicleID, "/") {
		writeError(w, http.StatusBadRequest, "jenis penugasan harus carrier/own_fleet; pengemudi maks 100, catatan maks 500 karakter")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colTransport, "transport order tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "assigned" {
		writeError(w, http.StatusConflict, "penugasan hanya dapat diubah saat transport order draft/assigned (status: "+st+")")
		return
	}
	plan, err := h.FS.Collection(colShipPlans).Doc(strField(d, "planId")).Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	pd := plan.Data()
	opts, err := h.transportOptions(r.Context(), pd, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	var chosen map[string]any
	cheapest := math.MaxFloat64
	for _, o := range opts {
		if o["feasible"] == true {
			if c, ok := o["estimatedCost"].(float64); ok && c < cheapest {
				cheapest = c
			}
		}
		if in.AssignType == "carrier" && o["type"] == "carrier" && strField(o, "carrierId") == in.CarrierID && strField(o, "rateId") == in.RateID {
			chosen = o
		}
		if in.AssignType == "own_fleet" && o["type"] == "own_fleet" && strField(o, "vehicleId") == in.VehicleID {
			chosen = o
		}
	}
	if chosen == nil {
		writeError(w, http.StatusBadRequest, "opsi transportasi tidak ditemukan untuk rute/moda rencana ini")
		return
	}
	if chosen["feasible"] != true {
		reasons := make([]string, 0)
		for _, x := range chosen["reasons"].([]any) {
			reasons = append(reasons, fmt.Sprint(x))
		}
		if len(reasons) == 0 {
			reasons = append(reasons, "tidak memenuhi syarat")
		}
		writeError(w, http.StatusConflict, "opsi tidak layak: "+strings.Join(reasons, "; "))
		return
	}
	est, hasEst := chosen["estimatedCost"].(float64)
	if hasEst && cheapest < math.MaxFloat64 && est > cheapest+0.005 && in.SelectionNote == "" {
		writeError(w, http.StatusBadRequest, "carrier/armada yang dipilih bukan opsi termurah ("+fmtRp(cheapest)+"); isi alasan pemilihan")
		return
	}
	cmp := make([]any, 0, 8)
	for i, o := range opts {
		if i >= 8 {
			break
		}
		cmp = append(cmp, o)
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	driver := in.DriverName
	if driver == "" {
		driver = strField(chosen, "driverName")
	}
	oldVehicle := strField(d, "vehicleId")
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		cur, err := tx.Get(ref)
		if err != nil {
			return err
		}
		c := cur.Data()
		if cs := strField(c, "status"); cs != "draft" && cs != "assigned" {
			return uerr(http.StatusConflict, "status transport order sudah berubah; muat ulang")
		}
		var newRef, oldRef *firestore.DocumentRef
		var newSnap, oldSnap *firestore.DocumentSnapshot
		if in.AssignType == "own_fleet" {
			newRef = h.FS.Collection(colVehicles).Doc(in.VehicleID)
			if newSnap, err = tx.Get(newRef); err != nil {
				return err
			}
			if rs := vehicleBlockers(newSnap.Data(), toFloat(c["totalWeightKg"]), toFloat(c["totalVolumeM3"]), ymd(todayWIB()), ref.ID); len(rs) > 0 {
				return uerr(http.StatusConflict, "kendaraan tidak layak: "+strings.Join(rs, "; "))
			}
		}
		if oldVehicle != "" && oldVehicle != in.VehicleID {
			oldRef = h.FS.Collection(colVehicles).Doc(oldVehicle)
			if oldSnap, err = tx.Get(oldRef); err != nil {
				oldRef, oldSnap = nil, nil
			}
		}
		now := time.Now()
		if newRef != nil {
			if err := tx.Update(newRef, []firestore.Update{
				{Path: "status", Value: "assigned"}, {Path: "currentTransportOrderId", Value: ref.ID}, {Path: "updatedAt", Value: now},
			}); err != nil {
				return err
			}
		}
		if oldRef != nil && oldSnap != nil && strField(oldSnap.Data(), "currentTransportOrderId") == ref.ID {
			if err := tx.Update(oldRef, []firestore.Update{
				{Path: "status", Value: "available"}, {Path: "currentTransportOrderId", Value: ""}, {Path: "updatedAt", Value: now},
			}); err != nil {
				return err
			}
		}
		ups := []firestore.Update{
			{Path: "status", Value: "assigned"}, {Path: "assignType", Value: in.AssignType},
			{Path: "estimatedCost", Value: est}, {Path: "comparison", Value: cmp}, {Path: "selectionNote", Value: in.SelectionNote},
			{Path: "driverName", Value: driver}, {Path: "assignedAt", Value: now}, {Path: "assignedByName", Value: name},
			{Path: "history", Value: appendHist(c, histEntry(u, name, "assign", strField(c, "status"), "assigned", strField(chosen, "name")))},
			{Path: "updatedAt", Value: now},
		}
		if in.AssignType == "own_fleet" {
			ups = append(ups,
				firestore.Update{Path: "vehicleId", Value: in.VehicleID}, firestore.Update{Path: "vehiclePlate", Value: strField(chosen, "plateNumber")},
				firestore.Update{Path: "carrierId", Value: ""}, firestore.Update{Path: "carrierName", Value: ""}, firestore.Update{Path: "rateId", Value: ""},
				firestore.Update{Path: "contractRate", Value: nil})
		} else {
			var contract map[string]any
			if cs, err := h.FS.Collection(colCarriers).Doc(in.CarrierID).Get(ctx); err == nil {
				for _, rt := range anyList(cs.Data()["rates"]) {
					if strField(rt, "id") == in.RateID {
						contract = rt
					}
				}
			}
			ups = append(ups,
				firestore.Update{Path: "carrierId", Value: in.CarrierID}, firestore.Update{Path: "carrierName", Value: strField(chosen, "name")},
				firestore.Update{Path: "rateId", Value: in.RateID}, firestore.Update{Path: "contractRate", Value: contract},
				firestore.Update{Path: "vehicleId", Value: ""}, firestore.Update{Path: "vehiclePlate", Value: ""})
		}
		return tx.Update(ref, ups)
	})
	if writeTxError(w, err, "transport order tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// IssueTransportDocs: POST /api/transport-orders/{id}/issue-documents {instructions, onSiteContact}
// Menerbitkan dokumen perjalanan (surat jalan) beserta instruksi pengiriman.
func (h *Handler) IssueTransportDocs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Instructions  string `json:"instructions"`
		OnSiteContact string `json:"onSiteContact"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Instructions, in.OnSiteContact = strings.TrimSpace(in.Instructions), strings.TrimSpace(in.OnSiteContact)
	if len(in.Instructions) > 1000 || len(in.OnSiteContact) > 150 {
		writeError(w, http.StatusBadRequest, "instruksi maks 1000 dan kontak lapangan maks 150 karakter")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colTransport, "transport order tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "assigned" && st != "docs_issued" {
		writeError(w, http.StatusConflict, "dokumen hanya dapat diterbitkan setelah carrier/armada ditugaskan (status: "+st+")")
		return
	}
	ships, err := h.docsWhere(r.Context(), colShipments, "planId", strField(d, "planId"))
	if err != nil {
		serverError(w, err)
		return
	}
	snapshot := make([]any, 0, len(ships))
	for _, s := range ships {
		if st := strField(s, "status"); st != "approved" && st != "in_transit" {
			continue
		}
		items := make([]any, 0)
		for _, it := range anyList(s["items"]) {
			items = append(items, map[string]any{"name": strField(it, "name"), "qty": it["qty"]})
		}
		snapshot = append(snapshot, map[string]any{
			"shipmentNumber": strField(s, "shipmentNumber"), "trackingCode": strField(s, "trackingCode"),
			"customerName": strField(s, "customerName"), "destAddress": strField(s, "destAddress"), "destCity": strField(s, "destCity"),
			"requiredDate": strField(s, "requiredDate"), "totalWeightKg": s["totalWeightKg"], "items": items,
		})
	}
	if len(snapshot) == 0 {
		writeError(w, http.StatusConflict, "tidak ada pengiriman yang siap dikirim pada rencana ini")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	period := todayWIB().Format("200601")
	counterRef := h.FS.Collection("counters").Doc("sj_" + period)
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		cur, err := tx.Get(ref)
		if err != nil {
			return err
		}
		c := cur.Data()
		if cs := strField(c, "status"); cs != "assigned" && cs != "docs_issued" {
			return uerr(http.StatusConflict, "status transport order sudah berubah; muat ulang")
		}
		old := mapOf(c["documents"])
		number := strField(old, "number")
		if number == "" {
			next, err := nextCounter(tx, counterRef)
			if err != nil {
				return err
			}
			number = fmt.Sprintf("SJ-%s-%04d", period, next)
		}
		now := time.Now()
		return tx.Update(ref, []firestore.Update{
			{Path: "status", Value: "docs_issued"},
			{Path: "documents", Value: map[string]any{
				"number": number, "issuedAt": now, "issuedBy": name, "instructions": in.Instructions, "onSiteContact": in.OnSiteContact,
				"shipments": snapshot,
			}},
			{Path: "history", Value: appendHist(c, histEntry(u, name, "issue_documents", strField(c, "status"), "docs_issued", number))},
			{Path: "updatedAt", Value: now},
		})
	})
	if writeTxError(w, err, "transport order tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DepartTransport: POST /api/transport-orders/{id}/depart {note} — keberangkatan; pengiriman berstatus in_transit.
func (h *Handler) DepartTransport(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, false)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colTransport, "transport order tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "docs_issued" {
		writeError(w, http.StatusConflict, "keberangkatan memerlukan dokumen perjalanan terbit (status: "+st+")")
		return
	}
	ships, err := h.docsWhere(r.Context(), colShipments, "planId", strField(d, "planId"))
	if err != nil {
		serverError(w, err)
		return
	}
	var ready []map[string]any
	for _, s := range ships {
		if strField(s, "status") == "approved" {
			ready = append(ready, s)
		}
	}
	if len(ready) == 0 {
		writeError(w, http.StatusConflict, "tidak ada pengiriman berstatus approved pada rencana ini")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	today := ymd(todayWIB())
	ups := []firestore.Update{
		{Path: "status", Value: "in_transit"}, {Path: "departedAt", Value: now}, {Path: "departedDate", Value: today},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "depart", "docs_issued", "in_transit", note))},
		{Path: "updatedAt", Value: now},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"docs_issued"}, ups); writeTxError(w, err, "transport order tidak ditemukan") {
		return
	}
	_, _ = h.FS.Collection(colShipPlans).Doc(strField(d, "planId")).Update(r.Context(), []firestore.Update{
		{Path: "status", Value: "in_execution"}, {Path: "updatedAt", Value: now},
	})
	carrier := strField(d, "carrierName")
	if carrier == "" {
		carrier = "Armada sendiri " + strField(d, "vehiclePlate")
	}
	for _, s := range ready {
		upd := []firestore.Update{
			{Path: "status", Value: "in_transit"}, {Path: "departedAt", Value: now}, {Path: "departedDate", Value: today},
			{Path: "carrierName", Value: carrier},
			{Path: "events", Value: appendEvent(s, shipEvent("departed", strField(s, "originCity"), strings.TrimSpace("Berangkat bersama "+strField(d, "orderNumber")+" "+note), "manual", name))},
			{Path: "updatedAt", Value: now},
		}
		if strField(s, "eta") == "" {
			upd = append(upd, firestore.Update{Path: "eta", Value: strField(s, "plannedArrival")})
		}
		_, _ = h.FS.Collection(colShipments).Doc(strField(s, "id")).Update(r.Context(), upd)
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// AddTransportIncident: POST /api/transport-orders/{id}/incidents {type, note, location, delayHours}
func (h *Handler) AddTransportIncident(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type       string  `json:"type"`
		Note       string  `json:"note"`
		Location   string  `json:"location"`
		DelayHours float64 `json:"delayHours"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note, in.Location = strings.TrimSpace(in.Note), strings.TrimSpace(in.Location)
	if !inStrs([]string{"delay", "breakdown", "accident", "traffic", "weather", "other"}, in.Type) || in.Note == "" || len(in.Note) > 500 ||
		len(in.Location) > 150 || badNumber(in.DelayHours) || in.DelayHours < 0 || in.DelayHours > 720 {
		writeError(w, http.StatusBadRequest, "jenis hambatan valid, uraian wajib diisi (maks 500), lokasi maks 150, jam tunda 0-720")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colTransport).Doc(r.PathValue("id"))
	planID := ""
	orderNo := ""
	if !h.mutateDoc(w, r, ref, "transport order tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if st := strField(d, "status"); st != "in_transit" {
			return nil, uerr(http.StatusConflict, "hambatan hanya dapat dicatat saat perjalanan berlangsung (status: "+st+")")
		}
		planID, orderNo = strField(d, "planId"), strField(d, "orderNumber")
		inc := anyList(d["incidents"])
		inc = append(inc, map[string]any{
			"type": in.Type, "note": in.Note, "location": in.Location, "delayHours": in.DelayHours, "at": time.Now(), "by": name,
		})
		return []firestore.Update{
			{Path: "incidents", Value: toAnyList(inc)},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "incident", "in_transit", "in_transit", in.Type+": "+in.Note))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	ships, err := h.docsWhere(r.Context(), colShipments, "planId", planID)
	if err == nil {
		evType := "incident"
		if in.Type == "delay" || in.DelayHours > 0 {
			evType = "delay"
		}
		for _, s := range ships {
			if strField(s, "status") != "in_transit" {
				continue
			}
			upd := []firestore.Update{
				{Path: "events", Value: appendEvent(s, shipEvent(evType, in.Location, in.Type+": "+in.Note, "manual", name))},
				{Path: "updatedAt", Value: time.Now()},
			}
			if eta := strField(s, "eta"); in.DelayHours > 0 && eta != "" {
				newEta := addDays(eta, int(math.Ceil(in.DelayHours/24)))
				hist, _ := s["etaHistory"].([]any)
				hist = append(append([]any{}, hist...), map[string]any{"from": eta, "to": newEta, "reason": in.Type + ": " + in.Note + " (" + orderNo + ")", "at": time.Now(), "by": name})
				upd = append(upd, firestore.Update{Path: "eta", Value: newEta}, firestore.Update{Path: "etaHistory", Value: hist})
			}
			_, _ = h.FS.Collection(colShipments).Doc(strField(s, "id")).Update(r.Context(), upd)
		}
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

type costLineIn struct {
	Label  string  `json:"label"`
	Amount float64 `json:"amount"`
}

// RecordTransportActuals: POST /api/transport-orders/{id}/actuals
// {actualCost, costLines, distanceKm, fuelLiters, note} — biaya aktual & bukti pengiriman diterima.
func (h *Handler) RecordTransportActuals(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ActualCost float64      `json:"actualCost"`
		CostLines  []costLineIn `json:"costLines"`
		DistanceKm float64      `json:"distanceKm"`
		FuelLiters float64      `json:"fuelLiters"`
		Note       string       `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	total := in.ActualCost
	if len(in.CostLines) > 0 {
		if len(in.CostLines) > 30 {
			writeError(w, http.StatusBadRequest, "maksimal 30 baris biaya")
			return
		}
		total = 0
		for i := range in.CostLines {
			l := &in.CostLines[i]
			l.Label = strings.TrimSpace(l.Label)
			if l.Label == "" || len(l.Label) > 80 || !validMoney(l.Amount) {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("baris biaya #%d: uraian wajib diisi dan nominal valid", i+1))
				return
			}
			total += l.Amount
		}
	}
	if !validMoney(total) || !validMoney(in.DistanceKm) || !validMoney(in.FuelLiters) || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "biaya, jarak, dan liter harus berupa angka valid; catatan maks 500 karakter")
		return
	}
	total = round2(total)
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colTransport).Doc(r.PathValue("id"))
	var logVehicle, plate, orderID string
	logNeeded := false
	if !h.mutateDoc(w, r, ref, "transport order tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if st := strField(d, "status"); st != "delivered" {
			return nil, uerr(http.StatusConflict, "biaya aktual dicatat setelah semua pengiriman diterima (status: "+st+")")
		}
		prev := mapOf(d["actual"])
		lines := make([]any, len(in.CostLines))
		for i, l := range in.CostLines {
			lines[i] = map[string]any{"label": l.Label, "amount": l.Amount}
		}
		logged := prev["logged"] == true
		if !logged && strField(d, "vehicleId") != "" && in.DistanceKm > 0 {
			logNeeded, logVehicle, plate, orderID = true, strField(d, "vehicleId"), strField(d, "vehiclePlate"), strField(d, "orderNumber")
			logged = true
		}
		return []firestore.Update{
			{Path: "actual", Value: map[string]any{
				"cost": total, "lines": lines, "distanceKm": in.DistanceKm, "fuelLiters": in.FuelLiters, "note": in.Note,
				"recordedBy": name, "recordedAt": time.Now(), "logged": logged,
			}},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "actuals", "delivered", "delivered", fmtRp(total)))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	if logNeeded && !badID(logVehicle) {
		_, _, _ = h.FS.Collection(colVehicleLogs).Add(r.Context(), map[string]any{
			"vehicleId": logVehicle, "plateNumber": plate, "date": ymd(todayWIB()), "type": "trip", "km": in.DistanceKm,
			"liters": in.FuelLiters, "cost": total, "driverName": "", "transportOrderId": ref.ID,
			"notes": "Perjalanan " + orderID, "createdAt": time.Now(), "createdBy": u.UID, "createdByName": name,
		})
		_, _ = h.FS.Collection(colVehicles).Doc(logVehicle).Update(r.Context(), []firestore.Update{
			{Path: "odometerKm", Value: firestore.Increment(in.DistanceKm)}, {Path: "lastUsedAt", Value: time.Now()},
		})
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ReconcileTransport: POST /api/transport-orders/{id}/reconcile {note}
// Membandingkan biaya aktual dengan estimasi/kontrak; selisih di atas toleransi wajib dijelaskan.
func (h *Handler) ReconcileTransport(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, false)
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colTransport).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "transport order tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if st := strField(d, "status"); st != "delivered" {
			return nil, uerr(http.StatusConflict, "rekonsiliasi dilakukan setelah pengiriman diterima (status: "+st+")")
		}
		act := mapOf(d["actual"])
		if act == nil {
			return nil, uerr(http.StatusConflict, "catat biaya aktual terlebih dahulu")
		}
		actual, est := toFloat(act["cost"]), toFloat(d["estimatedCost"])
		contract := est
		if cr := mapOf(d["contractRate"]); cr != nil {
			contract = rateCost(cr, toFloat(d["totalWeightKg"]))
		}
		variance := round2(actual - est)
		pct := 0.0
		if est > 0 {
			pct = round2(variance / est * 100)
		}
		within := math.Abs(pct) <= reconcileTolerancePct
		if !within && note == "" {
			return nil, uerr(http.StatusBadRequest, fmt.Sprintf("selisih biaya %.1f%% melebihi toleransi %.0f%%; isi catatan penjelasan", pct, reconcileTolerancePct))
		}
		now := time.Now()
		return []firestore.Update{
			{Path: "status", Value: "closed"}, {Path: "closedAt", Value: now},
			{Path: "reconciliation", Value: map[string]any{
				"estimated": est, "contract": contract, "actual": actual, "variance": variance, "variancePct": pct,
				"withinTolerance": within, "tolerancePct": reconcileTolerancePct, "note": note, "by": name, "at": now,
			}},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "reconcile", "delivered", "closed", note))},
			{Path: "updatedAt", Value: now},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelTransportOrder: POST /api/transport-orders/{id}/cancel {note}
func (h *Handler) CancelTransportOrder(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colTransport).Doc(r.PathValue("id"))
	vehicleID := ""
	if !h.mutateDoc(w, r, ref, "transport order tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		st := strField(d, "status")
		if st != "draft" && st != "assigned" && st != "docs_issued" {
			return nil, uerr(http.StatusConflict, "transport order berstatus \""+st+"\" tidak dapat dibatalkan")
		}
		vehicleID = strField(d, "vehicleId")
		return []firestore.Update{
			{Path: "status", Value: "cancelled"},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	if vehicleID != "" && !badID(vehicleID) {
		vr := h.FS.Collection(colVehicles).Doc(vehicleID)
		if vs, err := vr.Get(r.Context()); err == nil && strField(vs.Data(), "currentTransportOrderId") == ref.ID {
			_, _ = vr.Update(r.Context(), []firestore.Update{{Path: "status", Value: "available"}, {Path: "currentTransportOrderId", Value: ""}, {Path: "updatedAt", Value: time.Now()}})
		}
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// TransportPerformance: GET /api/transport/performance — performa & biaya per carrier / armada sendiri.
func (h *Handler) TransportPerformance(w http.ResponseWriter, r *http.Request) {
	tos, err := h.listDocs(r.Context(), colTransport)
	if err != nil {
		serverError(w, err)
		return
	}
	type agg struct {
		orders, timed, onTime, incidents, closed int
		weight, actual, estimated, varPctSum     float64
	}
	by := map[string]*agg{}
	var keys []string
	for _, to := range tos {
		st := strField(to, "status")
		if st != "delivered" && st != "closed" {
			continue
		}
		key := strField(to, "carrierName")
		if key == "" {
			key = "Armada sendiri"
		}
		a := by[key]
		if a == nil {
			a = &agg{}
			by[key] = a
			keys = append(keys, key)
		}
		a.orders++
		a.weight += toFloat(to["totalWeightKg"])
		a.incidents += len(anyList(to["incidents"]))
		if _, has := to["onTime"]; has {
			a.timed++
			if to["onTime"] == true {
				a.onTime++
			}
		}
		if act := mapOf(to["actual"]); act != nil {
			a.actual += toFloat(act["cost"])
			a.estimated += toFloat(to["estimatedCost"])
		}
		if rc := mapOf(to["reconciliation"]); rc != nil {
			a.closed++
			a.varPctSum += toFloat(rc["variancePct"])
		}
	}
	rows := []map[string]any{}
	for _, k := range keys {
		a := by[k]
		var onTimeRate, cpk, avgVar any
		if a.timed > 0 {
			onTimeRate = round2(float64(a.onTime) / float64(a.timed) * 100)
		}
		if a.weight > 0 && a.actual > 0 {
			cpk = round2(a.actual / a.weight)
		}
		if a.closed > 0 {
			avgVar = round2(a.varPctSum / float64(a.closed))
		}
		rows = append(rows, map[string]any{
			"carrier": k, "orders": a.orders, "onTimeRate": onTimeRate, "incidents": a.incidents,
			"totalActual": round2(a.actual), "totalEstimated": round2(a.estimated), "costPerKg": cpk, "avgVariancePct": avgVar,
		})
	}
	sort.Slice(rows, func(i, j int) bool { return toInt(rows[i]["orders"]) > toInt(rows[j]["orders"]) })
	writeJSON(w, http.StatusOK, rows)
}
