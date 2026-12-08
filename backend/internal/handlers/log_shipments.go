package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Shipment & Delivery Planning (7.1) dan Shipment Tracking (7.4).
// shipment.status: requested -> planned (masuk rencana) -> approved (rencana disetujui) -> in_transit -> delivered | failed ; cancelled
// plan.status: draft -> pending_approval -> approved -> in_execution -> completed ; rejected | revision | cancelled

var shipModes = []string{"road", "sea", "air", "rail", "courier"}

type shipItemIn struct {
	ProductID string  `json:"productId"`
	Name      string  `json:"name"`
	Qty       float64 `json:"qty"`
	WeightKg  float64 `json:"weightKg"` // per unit
	VolumeM3  float64 `json:"volumeM3"` // per unit
}

type shipmentInput struct {
	SOID          string       `json:"soId"`
	CustomerName  string       `json:"customerName"`
	OriginName    string       `json:"originName"`
	OriginAddress string       `json:"originAddress"`
	OriginCity    string       `json:"originCity"`
	DestName      string       `json:"destName"`
	DestAddress   string       `json:"destAddress"`
	DestCity      string       `json:"destCity"`
	RequiredDate  string       `json:"requiredDate"`
	Priority      string       `json:"priority"` // normal | urgent | express
	Notes         string       `json:"notes"`
	Items         []shipItemIn `json:"items"`
}

func (in *shipmentInput) validate(isNew bool) string {
	t := strings.TrimSpace
	in.SOID, in.CustomerName, in.RequiredDate, in.Notes = t(in.SOID), t(in.CustomerName), t(in.RequiredDate), t(in.Notes)
	in.OriginName, in.OriginAddress, in.OriginCity = t(in.OriginName), t(in.OriginAddress), t(in.OriginCity)
	in.DestName, in.DestAddress, in.DestCity = t(in.DestName), t(in.DestAddress), t(in.DestCity)
	if in.Priority == "" {
		in.Priority = "normal"
	}
	switch {
	case in.Priority != "normal" && in.Priority != "urgent" && in.Priority != "express":
		return "prioritas harus normal, urgent, atau express"
	case in.CustomerName == "" || len(in.CustomerName) > 150:
		return "nama penerima/customer wajib diisi (maks 150 karakter)"
	case in.OriginAddress == "" || in.OriginCity == "" || in.DestAddress == "" || in.DestCity == "":
		return "alamat dan kota asal serta tujuan wajib diisi"
	case len(in.OriginAddress) > 300 || len(in.DestAddress) > 300 || len(in.OriginCity) > 80 || len(in.DestCity) > 80 || len(in.OriginName) > 100 || len(in.DestName) > 100:
		return "alamat maks 300, kota maks 80, nama lokasi maks 100 karakter"
	case len(in.Notes) > 1000 || strings.Contains(in.SOID, "/"):
		return "catatan maksimal 1000 karakter"
	}
	rd, ok := parseDay(in.RequiredDate)
	if !ok {
		return "tanggal dibutuhkan tidak valid (YYYY-MM-DD)"
	}
	if isNew && rd.Before(todayWIB()) {
		return "tanggal dibutuhkan tidak boleh di masa lalu"
	}
	if len(in.Items) == 0 || len(in.Items) > 100 {
		return "isi 1-100 baris barang"
	}
	for i := range in.Items {
		it := &in.Items[i]
		it.ProductID, it.Name = t(it.ProductID), t(it.Name)
		n := i + 1
		switch {
		case it.ProductID == "" && (it.Name == "" || len(it.Name) > 200):
			return fmt.Sprintf("barang #%d: nama wajib diisi (maks 200 karakter)", n)
		case strings.Contains(it.ProductID, "/"):
			return fmt.Sprintf("barang #%d: produk tidak valid", n)
		case !isWholeQty(it.Qty) || it.Qty == 0:
			return fmt.Sprintf("barang #%d: qty harus bilangan bulat lebih dari 0", n)
		case !validMoney(it.WeightKg) || !validMoney(it.VolumeM3):
			return fmt.Sprintf("barang #%d: berat dan volume per unit harus berupa angka valid", n)
		}
	}
	return ""
}

func (h *Handler) buildShipItems(ctx context.Context, in []shipItemIn) ([]map[string]any, string, error) {
	var refs []*firestore.DocumentRef
	for _, it := range in {
		if it.ProductID != "" {
			refs = append(refs, h.FS.Collection("products").Doc(it.ProductID))
		}
	}
	prod := map[string]map[string]any{}
	if len(refs) > 0 {
		snaps, err := h.FS.GetAll(ctx, refs)
		if err != nil {
			return nil, "", err
		}
		for i, s := range snaps {
			if s.Exists() {
				prod[refs[i].ID] = s.Data()
			}
		}
	}
	out := make([]map[string]any, 0, len(in))
	for i, it := range in {
		name, sku := it.Name, ""
		if it.ProductID != "" {
			p, ok := prod[it.ProductID]
			if !ok {
				return nil, fmt.Sprintf("barang #%d: produk tidak ditemukan", i+1), nil
			}
			name, sku = strField(p, "name"), strField(p, "sku")
		}
		out = append(out, map[string]any{
			"productId": it.ProductID, "name": name, "sku": sku, "qty": int64(it.Qty),
			"weightKg": it.WeightKg, "volumeM3": it.VolumeM3,
		})
	}
	return out, "", nil
}

func shipEvent(typ, location, note, source, by string) map[string]any {
	if source == "" {
		source = "manual"
	}
	return map[string]any{"at": time.Now(), "type": typ, "location": location, "note": note, "source": source, "by": by}
}

func appendEvent(d map[string]any, e map[string]any) []any {
	old, _ := d["events"].([]any)
	out := make([]any, 0, len(old)+1)
	out = append(out, old...)
	if len(out) >= 300 {
		out = out[len(out)-299:]
	}
	return append(out, e)
}

func (h *Handler) shipmentFields(in *shipmentInput, items []map[string]any, soNumber string) map[string]any {
	w, v := shipTotals(items)
	return map[string]any{
		"soId": in.SOID, "soNumber": soNumber, "customerName": in.CustomerName,
		"originName": in.OriginName, "originAddress": in.OriginAddress, "originCity": in.OriginCity,
		"destName": in.DestName, "destAddress": in.DestAddress, "destCity": in.DestCity,
		"requiredDate": in.RequiredDate, "priority": in.Priority, "notes": in.Notes,
		"items": items, "totalWeightKg": w, "totalVolumeM3": v,
	}
}

// soDefaults mengisi data dari Sales Order bila soId diberikan.
func (h *Handler) soDefaults(ctx context.Context, in *shipmentInput) (string, string, error) {
	if in.SOID == "" {
		return "", "", nil
	}
	snap, err := h.FS.Collection("sales_orders").Doc(in.SOID).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return "", "sales order tidak ditemukan", nil
		}
		return "", "", err
	}
	so := snap.Data()
	if in.CustomerName == "" {
		in.CustomerName = strField(so, "customerName")
	}
	if strings.TrimSpace(in.DestAddress) == "" {
		in.DestAddress = strField(so, "customerAddress")
	}
	if strings.TrimSpace(in.RequiredDate) == "" {
		in.RequiredDate = strField(so, "deliveryDate")
	}
	return strField(so, "soNumber"), "", nil
}

// ListShipments: GET /api/shipments
func (h *Handler) ListShipments(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colShipments)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	for _, d := range list {
		d["delay"] = delayMap(shipmentDelay(d, today))
	}
	sortByTimeDesc(list, "createdAt")
	writeJSON(w, http.StatusOK, list)
}

// GetShipment: GET /api/shipments/{id}
func (h *Handler) GetShipment(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colShipments, "pengiriman tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	d["delay"] = delayMap(shipmentDelay(d, ymd(todayWIB())))
	writeJSON(w, http.StatusOK, d)
}

// CreateShipment: POST /api/shipments — permintaan pengiriman (opsional dari Sales Order).
func (h *Handler) CreateShipment(w http.ResponseWriter, r *http.Request) {
	var in shipmentInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	soNumber, msg, err := h.soDefaults(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := in.validate(true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	items, msg, err := h.buildShipItems(r.Context(), in.Items)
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
	period := todayWIB().Format("200601")
	d := h.shipmentFields(&in, items, soNumber)
	d["trackingCode"] = "TRK-" + strings.ToUpper(h.FS.Collection("ids").NewDoc().ID[:8])
	d["status"], d["planId"], d["planNumber"] = "requested", "", ""
	d["eta"], d["plannedArrival"], d["plannedDepartDate"], d["mode"], d["carrierName"] = "", "", "", "", ""
	d["events"] = []any{shipEvent("ready", in.OriginCity, "Permintaan pengiriman dibuat; barang siap diproses", "manual", name)}
	d["history"] = []any{histEntry(u, name, "create", "", "requested", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.createNumbered(r.Context(), colShipments, "shp_"+period, "SHP", period, "shipmentNumber", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateShipment: PUT /api/shipments/{id} — hanya status requested.
func (h *Handler) UpdateShipment(w http.ResponseWriter, r *http.Request) {
	var in shipmentInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, d, ok := h.loadDoc(w, r, colShipments, "pengiriman tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "requested" {
		writeError(w, http.StatusConflict, "hanya permintaan berstatus requested yang dapat diubah (status: "+st+")")
		return
	}
	soNumber, msg, err := h.soDefaults(r.Context(), &in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := in.validate(false); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	items, msg, err := h.buildShipItems(r.Context(), in.Items)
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
	f := h.shipmentFields(&in, items, soNumber)
	ups := make([]firestore.Update, 0, len(f)+2)
	for k, v := range f {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups,
		firestore.Update{Path: "history", Value: appendHist(d, histEntry(u, name, "update", "requested", "requested", ""))},
		firestore.Update{Path: "updatedAt", Value: time.Now()})
	if err := h.txUpdateIf(r.Context(), ref, []string{"requested"}, ups); writeTxError(w, err, "pengiriman tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteShipment: DELETE /api/shipments/{id} — hanya requested.
func (h *Handler) DeleteShipment(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colShipments, "pengiriman tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "requested" && st != "cancelled" {
		writeError(w, http.StatusConflict, "pengiriman berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CancelShipment: POST /api/shipments/{id}/cancel {note} — hanya requested (keluarkan dari rencana lebih dulu).
func (h *Handler) CancelShipment(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colShipments, "pengiriman tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "events", Value: appendEvent(d, shipEvent("cancelled", "", note, "manual", name))},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", "requested", "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"requested"}, ups); writeTxError(w, err, "pengiriman tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ------------------------------- tracking (7.4) ------------------------------- */

// AddShipmentEvent: POST /api/shipments/{id}/events {type, location, lat, lng, note, source, newEta}
func (h *Handler) AddShipmentEvent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type     string  `json:"type"`
		Location string  `json:"location"`
		Lat      float64 `json:"lat"`
		Lng      float64 `json:"lng"`
		Note     string  `json:"note"`
		Source   string  `json:"source"`
		NewETA   string  `json:"newEta"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Location, in.Note, in.NewETA = t(in.Location), t(in.Note), t(in.NewETA)
	if in.Source == "" {
		in.Source = "manual"
	}
	switch {
	case !inStrs([]string{"checkpoint", "delay", "incident", "arrived"}, in.Type):
		writeError(w, http.StatusBadRequest, "jenis event harus checkpoint, delay, incident, atau arrived")
		return
	case !inStrs([]string{"manual", "gps", "app", "carrier"}, in.Source):
		writeError(w, http.StatusBadRequest, "sumber harus manual, gps, app, atau carrier")
		return
	case len(in.Location) > 150 || len(in.Note) > 500 || math.IsNaN(in.Lat) || math.IsNaN(in.Lng) || math.Abs(in.Lat) > 90 || math.Abs(in.Lng) > 180:
		writeError(w, http.StatusBadRequest, "lokasi maks 150, catatan maks 500, koordinat harus valid")
		return
	case (in.Type == "delay" || in.Type == "incident") && in.Note == "":
		writeError(w, http.StatusBadRequest, "uraian wajib diisi untuk event keterlambatan/kejadian")
		return
	}
	if in.NewETA != "" {
		if _, ok := parseDay(in.NewETA); !ok {
			writeError(w, http.StatusBadRequest, "ETA baru tidak valid (YYYY-MM-DD)")
			return
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colShipments).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "pengiriman tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if st := strField(d, "status"); st != "in_transit" && st != "approved" {
			return nil, uerr(http.StatusConflict, "event hanya dapat dicatat saat pengiriman disetujui/dalam perjalanan (status: "+st+")")
		}
		e := shipEvent(in.Type, in.Location, in.Note, in.Source, name)
		if in.Lat != 0 || in.Lng != 0 {
			e["lat"], e["lng"] = in.Lat, in.Lng
		}
		now := time.Now()
		ups := []firestore.Update{{Path: "updatedAt", Value: now}}
		if in.Location != "" {
			ups = append(ups, firestore.Update{Path: "lastLocation", Value: in.Location}, firestore.Update{Path: "lastLocationAt", Value: now})
		}
		if in.Type == "arrived" {
			ups = append(ups, firestore.Update{Path: "arrivedAt", Value: now})
		}
		evs := appendEvent(d, e)
		if in.NewETA != "" && in.NewETA != strField(d, "eta") {
			hist, _ := d["etaHistory"].([]any)
			hist = append(append([]any{}, hist...), map[string]any{"from": strField(d, "eta"), "to": in.NewETA, "reason": in.Note, "at": now, "by": name})
			ups = append(ups, firestore.Update{Path: "eta", Value: in.NewETA}, firestore.Update{Path: "etaHistory", Value: hist})
		}
		return append(ups, firestore.Update{Path: "events", Value: evs}), nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// UpdateShipmentETA: POST /api/shipments/{id}/eta {eta, reason}
func (h *Handler) UpdateShipmentETA(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ETA    string `json:"eta"`
		Reason string `json:"reason"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.ETA, in.Reason = strings.TrimSpace(in.ETA), strings.TrimSpace(in.Reason)
	if _, ok := parseDay(in.ETA); !ok || in.Reason == "" || len(in.Reason) > 500 {
		writeError(w, http.StatusBadRequest, "ETA baru (YYYY-MM-DD) dan alasan perubahan wajib diisi (maks 500 karakter)")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colShipments).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "pengiriman tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if st := strField(d, "status"); st != "in_transit" && st != "approved" && st != "planned" {
			return nil, uerr(http.StatusConflict, "ETA tidak dapat diubah pada status \""+st+"\"")
		}
		now := time.Now()
		hist, _ := d["etaHistory"].([]any)
		hist = append(append([]any{}, hist...), map[string]any{"from": strField(d, "eta"), "to": in.ETA, "reason": in.Reason, "at": now, "by": name})
		return []firestore.Update{
			{Path: "eta", Value: in.ETA}, {Path: "etaHistory", Value: hist},
			{Path: "events", Value: appendEvent(d, shipEvent("eta_updated", "", "ETA diperbarui ke "+in.ETA+": "+in.Reason, "manual", name))},
			{Path: "updatedAt", Value: now},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeliverShipment: POST /api/shipments/{id}/deliver {receiverName, receivedDate, condition, note, proofRef}
func (h *Handler) DeliverShipment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ReceiverName string `json:"receiverName"`
		ReceivedDate string `json:"receivedDate"`
		Condition    string `json:"condition"`
		Note         string `json:"note"`
		ProofRef     string `json:"proofRef"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.ReceiverName, in.ReceivedDate, in.Note, in.ProofRef = t(in.ReceiverName), t(in.ReceivedDate), t(in.Note), t(in.ProofRef)
	if in.ReceivedDate == "" {
		in.ReceivedDate = ymd(todayWIB())
	}
	if in.Condition == "" {
		in.Condition = "good"
	}
	rd, ok := parseDay(in.ReceivedDate)
	switch {
	case in.ReceiverName == "" || len(in.ReceiverName) > 100:
		writeError(w, http.StatusBadRequest, "nama penerima wajib diisi (maks 100 karakter)")
		return
	case !ok || rd.After(todayWIB()):
		writeError(w, http.StatusBadRequest, "tanggal terima tidak valid atau di masa depan")
		return
	case !inStrs([]string{"good", "partial", "damaged"}, in.Condition):
		writeError(w, http.StatusBadRequest, "kondisi harus good, partial, atau damaged")
		return
	case len(in.Note) > 500 || len(in.ProofRef) > 300:
		writeError(w, http.StatusBadRequest, "catatan maks 500 dan referensi bukti maks 300 karakter")
		return
	case in.Condition != "good" && in.Note == "":
		writeError(w, http.StatusBadRequest, "catatan wajib diisi bila barang diterima sebagian/rusak")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colShipments).Doc(r.PathValue("id"))
	planID := ""
	if !h.mutateDoc(w, r, ref, "pengiriman tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if st := strField(d, "status"); st != "in_transit" {
			return nil, uerr(http.StatusConflict, "hanya pengiriman dalam perjalanan yang dapat dikonfirmasi diterima (status: "+st+")")
		}
		planID = strField(d, "planId")
		now := time.Now()
		return []firestore.Update{
			{Path: "status", Value: "delivered"}, {Path: "deliveredDate", Value: in.ReceivedDate}, {Path: "deliveredAt", Value: now},
			{Path: "pod", Value: map[string]any{
				"receiverName": in.ReceiverName, "receivedDate": in.ReceivedDate, "condition": in.Condition,
				"note": in.Note, "proofRef": in.ProofRef, "recordedBy": name, "recordedAt": now,
			}},
			{Path: "events", Value: appendEvent(d, shipEvent("delivered", strField(d, "destCity"), "Diterima oleh "+in.ReceiverName+" ("+in.Condition+")", "manual", name))},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "deliver", "in_transit", "delivered", in.Note))},
			{Path: "updatedAt", Value: now},
		}, nil
	}) {
		return
	}
	h.completePlanIfDone(r.Context(), planID)
	h.writeDoc(w, r, ref, http.StatusOK)
}

// FailShipment: POST /api/shipments/{id}/fail {note} — pengiriman gagal (mis. ditolak/alamat tidak ditemukan).
func (h *Handler) FailShipment(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colShipments).Doc(r.PathValue("id"))
	planID := ""
	if !h.mutateDoc(w, r, ref, "pengiriman tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if st := strField(d, "status"); st != "in_transit" {
			return nil, uerr(http.StatusConflict, "hanya pengiriman dalam perjalanan yang dapat ditandai gagal (status: "+st+")")
		}
		planID = strField(d, "planId")
		return []firestore.Update{
			{Path: "status", Value: "failed"},
			{Path: "events", Value: appendEvent(d, shipEvent("failed", "", note, "manual", name))},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "fail", "in_transit", "failed", note))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.completePlanIfDone(r.Context(), planID)
	h.writeDoc(w, r, ref, http.StatusOK)
}

// TrackShipment: GET /api/shipments/track/{code}
func (h *Handler) TrackShipment(w http.ResponseWriter, r *http.Request) {
	list, err := h.docsWhere(r.Context(), colShipments, "trackingCode", strings.ToUpper(strings.TrimSpace(r.PathValue("code"))))
	if err != nil {
		serverError(w, err)
		return
	}
	if len(list) == 0 {
		writeError(w, http.StatusNotFound, "kode tracking tidak ditemukan")
		return
	}
	d := list[0]
	d["delay"] = delayMap(shipmentDelay(d, ymd(todayWIB())))
	writeJSON(w, http.StatusOK, d)
}

// TrackingAlerts: GET /api/logistics/tracking/alerts — pengiriman aktif yang menyimpang dari jadwal.
func (h *Handler) TrackingAlerts(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colShipments)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	out := []map[string]any{}
	for _, d := range list {
		st := strField(d, "status")
		if st == "delivered" || st == "failed" || st == "cancelled" {
			continue
		}
		di := shipmentDelay(d, today)
		if !di.Delayed {
			continue
		}
		msg := ""
		switch di.Kind {
		case "eta_lewat":
			msg = fmt.Sprintf("ETA %s terlewat %d hari — investigasi dan perbarui estimasi kedatangan", strField(d, "eta"), di.Days)
		default:
			msg = fmt.Sprintf("Belum berangkat, tanggal dibutuhkan %s sudah lewat %d hari", strField(d, "requiredDate"), di.Days)
		}
		out = append(out, map[string]any{
			"id": strField(d, "id"), "shipmentNumber": strField(d, "shipmentNumber"), "trackingCode": strField(d, "trackingCode"),
			"customerName": strField(d, "customerName"), "destCity": strField(d, "destCity"), "status": st,
			"eta": strField(d, "eta"), "requiredDate": strField(d, "requiredDate"), "lastLocation": strField(d, "lastLocation"),
			"delayDays": di.Days, "kind": di.Kind, "message": msg, "priority": strField(d, "priority"),
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return toInt(out[i]["delayDays"]) > toInt(out[j]["delayDays"]) })
	writeJSON(w, http.StatusOK, out)
}

// DelayReport: GET /api/logistics/tracking/delay-report?from=&to= — laporan ketepatan waktu pengiriman.
func (h *Handler) DelayReport(w http.ResponseWriter, r *http.Request) {
	to := r.URL.Query().Get("to")
	from := r.URL.Query().Get("from")
	if to == "" {
		to = ymd(todayWIB())
	}
	if from == "" {
		from = addDays(to, -90)
	}
	if n, ok := dayDiff(from, to); !ok || n < 0 || n > 3660 {
		writeError(w, http.StatusBadRequest, "rentang tanggal tidak valid (YYYY-MM-DD)")
		return
	}
	list, err := h.listDocs(r.Context(), colShipments)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	rows := []map[string]any{}
	onTime, late, lateDays, failed, currentDelayed := 0, 0, 0, 0, 0
	byCity := map[string]map[string]int{}
	for _, d := range list {
		st := strField(d, "status")
		if st == "in_transit" || st == "approved" || st == "planned" || st == "requested" {
			if shipmentDelay(d, today).Delayed {
				currentDelayed++
			}
			continue
		}
		dd := strField(d, "deliveredDate")
		if st == "failed" {
			if u, ok := d["updatedAt"].(time.Time); ok && wibDate(u) >= from && wibDate(u) <= to {
				failed++
			}
			continue
		}
		if st != "delivered" || dd < from || dd > to {
			continue
		}
		di := shipmentDelay(d, today)
		delayEvents := 0
		for _, e := range anyList(d["events"]) {
			if t := strField(e, "type"); t == "delay" || t == "incident" {
				delayEvents++
			}
		}
		target := strField(d, "plannedArrival")
		if target == "" {
			target = strField(d, "requiredDate")
		}
		c := strField(d, "destCity")
		if byCity[c] == nil {
			byCity[c] = map[string]int{}
		}
		byCity[c]["total"]++
		if di.Delayed {
			late++
			lateDays += di.Days
			byCity[c]["late"]++
		} else {
			onTime++
		}
		rows = append(rows, map[string]any{
			"shipmentNumber": strField(d, "shipmentNumber"), "customerName": strField(d, "customerName"), "destCity": c,
			"carrierName": strField(d, "carrierName"), "target": target, "deliveredDate": dd, "lateDays": di.Days,
			"onTime": !di.Delayed, "delayEvents": delayEvents, "condition": strField(mapOf(d["pod"]), "condition"),
		})
	}
	sort.SliceStable(rows, func(i, j int) bool { return toInt(rows[i]["lateDays"]) > toInt(rows[j]["lateDays"]) })
	total := onTime + late
	rate, avg := 0.0, 0.0
	if total > 0 {
		rate = round2(float64(onTime) / float64(total) * 100)
	}
	if late > 0 {
		avg = round2(float64(lateDays) / float64(late))
	}
	cities := []map[string]any{}
	for c, m := range byCity {
		cities = append(cities, map[string]any{"city": c, "total": m["total"], "late": m["late"]})
	}
	sort.Slice(cities, func(i, j int) bool { return toInt(cities[i]["late"]) > toInt(cities[j]["late"]) })
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "rows": rows, "byCity": cities,
		"summary": map[string]any{
			"delivered": total, "onTime": onTime, "late": late, "onTimeRate": rate, "avgLateDays": avg,
			"failed": failed, "currentlyDelayed": currentDelayed,
		},
	})
}

func mapOf(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

/* ------------------------------ rencana pengiriman ------------------------------ */

type planInput struct {
	Name               string   `json:"name"`
	RouteName          string   `json:"routeName"`
	Mode               string   `json:"mode"`
	PlannedDepartDate  string   `json:"plannedDepartDate"`
	PlannedArrivalDate string   `json:"plannedArrivalDate"`
	VehicleID          string   `json:"vehicleId"`
	DistanceKm         float64  `json:"distanceKm"`
	Notes              string   `json:"notes"`
	ShipmentIDs        []string `json:"shipmentIds"`
}

func (in *planInput) validate(isNew bool) string {
	t := strings.TrimSpace
	in.Name, in.RouteName, in.Notes, in.VehicleID = t(in.Name), t(in.RouteName), t(in.Notes), t(in.VehicleID)
	in.PlannedDepartDate, in.PlannedArrivalDate = t(in.PlannedDepartDate), t(in.PlannedArrivalDate)
	if in.Mode == "" {
		in.Mode = "road"
	}
	switch {
	case in.Name == "" || len(in.Name) > 150:
		return "nama rencana wajib diisi (maks 150 karakter)"
	case len(in.RouteName) > 150 || len(in.Notes) > 1000 || strings.Contains(in.VehicleID, "/"):
		return "rute maks 150 dan catatan maks 1000 karakter"
	case !inStrs(shipModes, in.Mode):
		return "moda transportasi harus road, sea, air, rail, atau courier"
	case !validMoney(in.DistanceKm):
		return "jarak (km) tidak valid"
	case len(in.ShipmentIDs) == 0 || len(in.ShipmentIDs) > 100:
		return "pilih 1-100 pengiriman untuk dimasukkan ke rencana"
	}
	dep, ok1 := parseDay(in.PlannedDepartDate)
	arr, ok2 := parseDay(in.PlannedArrivalDate)
	if !ok1 || !ok2 {
		return "tanggal berangkat dan tiba rencana wajib diisi (YYYY-MM-DD)"
	}
	if arr.Before(dep) {
		return "tanggal tiba tidak boleh sebelum tanggal berangkat"
	}
	if isNew && dep.Before(todayWIB()) {
		return "tanggal berangkat tidak boleh di masa lalu"
	}
	seen := map[string]bool{}
	for _, id := range in.ShipmentIDs {
		if badID(id) || seen[id] {
			return "daftar pengiriman tidak valid atau terduplikasi"
		}
		seen[id] = true
	}
	return ""
}

// planValidation menghitung muatan, kapasitas, kesiapan barang (stok), dan ketersediaan transportasi.
// Mengembalikan (hasil, pesanKesalahanKeras, error).
func (h *Handler) planValidation(ctx context.Context, ships []map[string]any, in planInput) (map[string]any, string, error) {
	var weight, volume float64
	need := map[string]float64{}
	names := map[string]string{}
	for _, s := range ships {
		w, v := shipTotals(anyList(s["items"]))
		weight += w
		volume += v
		for _, it := range anyList(s["items"]) {
			if pid := strField(it, "productId"); pid != "" {
				need[pid] += toFloat(it["qty"])
				names[pid] = strField(it, "name")
			}
		}
	}
	weight, volume = round2(weight), round2(volume)
	issues := []any{}
	if len(need) > 0 {
		refs := make([]*firestore.DocumentRef, 0, len(need))
		for pid := range need {
			refs = append(refs, h.FS.Collection("products").Doc(pid))
		}
		snaps, err := h.FS.GetAll(ctx, refs)
		if err != nil {
			return nil, "", err
		}
		for i, s := range snaps {
			pid := refs[i].ID
			if !s.Exists() {
				issues = append(issues, names[pid]+": produk tidak ditemukan di master")
				continue
			}
			if stock := toFloat(s.Data()["stock"]); need[pid] > stock {
				issues = append(issues, fmt.Sprintf("%s: kebutuhan %v melebihi stok %v", names[pid], need[pid], stock))
			}
		}
	}
	res := map[string]any{
		"totalWeightKg": weight, "totalVolumeM3": volume, "shipmentCount": len(ships),
		"vehicleReasons": []any{}, "overCapacity": false, "transportOk": true, "transportNote": "",
		"readinessIssues": issues, "checkedAt": time.Now(),
	}
	today := ymd(todayWIB())
	if in.VehicleID != "" {
		snap, err := h.FS.Collection(colVehicles).Doc(in.VehicleID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "kendaraan tidak ditemukan", nil
			}
			return nil, "", err
		}
		v := snap.Data()
		reasons := vehicleBlockers(v, weight, volume, today, "")
		rs := make([]any, len(reasons))
		over := false
		for i, x := range reasons {
			rs[i] = x
			if strings.Contains(x, "melebihi kapasitas") {
				over = true
			}
		}
		res["vehicleReasons"], res["overCapacity"], res["vehiclePlate"] = rs, over, strField(v, "plateNumber")
		res["capacityKg"], res["capacityM3"] = toFloat(v["capacityKg"]), toFloat(v["capacityM3"])
		res["transportOk"] = len(reasons) == 0
		if len(reasons) > 0 {
			res["transportNote"] = "kendaraan tidak layak: " + strings.Join(reasons, "; ")
		}
	} else {
		carriers, err := h.listDocs(ctx, colCarriers)
		if err != nil {
			return nil, "", err
		}
		found := false
		for _, c := range carriers {
			if c["status"] == "inactive" {
				continue
			}
			for _, rt := range anyList(c["rates"]) {
				if strField(rt, "mode") == in.Mode {
					found = true
				}
			}
		}
		res["transportOk"] = found
		if !found {
			res["transportNote"] = "belum ada carrier aktif dengan tarif untuk moda " + in.Mode + " (atau pilih kendaraan armada sendiri)"
		}
	}
	return res, "", nil
}

func (h *Handler) loadShipments(ctx context.Context, ids []string, planID string) ([]map[string]any, string, error) {
	refs := make([]*firestore.DocumentRef, len(ids))
	for i, id := range ids {
		refs[i] = h.FS.Collection(colShipments).Doc(id)
	}
	snaps, err := h.FS.GetAll(ctx, refs)
	if err != nil {
		return nil, "", err
	}
	out := make([]map[string]any, 0, len(ids))
	for i, s := range snaps {
		if !s.Exists() {
			return nil, "pengiriman tidak ditemukan", nil
		}
		d := s.Data()
		d["id"] = refs[i].ID
		st := strField(d, "status")
		if !(st == "requested" || (planID != "" && strField(d, "planId") == planID && st == "planned")) {
			return nil, fmt.Sprintf("pengiriman %s tidak tersedia untuk rencana (status: %s)", strField(d, "shipmentNumber"), st), nil
		}
		out = append(out, d)
	}
	return out, "", nil
}

func planSummaryFields(in planInput, ships []map[string]any, validation map[string]any, vehiclePlate string) map[string]any {
	ids := make([]any, len(ships))
	nums := make([]any, len(ships))
	cities := map[string]bool{}
	origin := ""
	for i, s := range ships {
		ids[i], nums[i] = strField(s, "id"), strField(s, "shipmentNumber")
		cities[strField(s, "destCity")] = true
		if origin == "" {
			origin = strField(s, "originCity")
		}
	}
	dest := make([]any, 0, len(cities))
	for c := range cities {
		dest = append(dest, c)
	}
	return map[string]any{
		"name": in.Name, "routeName": in.RouteName, "mode": in.Mode, "plannedDepartDate": in.PlannedDepartDate,
		"plannedArrivalDate": in.PlannedArrivalDate, "vehicleId": in.VehicleID, "vehiclePlate": vehiclePlate,
		"distanceKm": in.DistanceKm, "notes": in.Notes, "shipmentIds": ids, "shipmentNumbers": nums,
		"shipmentCount": len(ships), "originCity": origin, "destCities": dest,
		"totalWeightKg": validation["totalWeightKg"], "totalVolumeM3": validation["totalVolumeM3"], "validation": validation,
	}
}

// savePlan membuat/memperbarui rencana dan menandai pengiriman terkait (satu transaksi).
func (h *Handler) savePlan(ctx context.Context, planID string, in planInput, u *middleware.User, name string) (*firestore.DocumentRef, string, error) {
	ships, msg, err := h.loadShipments(ctx, in.ShipmentIDs, planID)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	validation, msg, err := h.planValidation(ctx, ships, in)
	if err != nil || msg != "" {
		return nil, msg, err
	}
	fields := planSummaryFields(in, ships, validation, strField(validation, "vehiclePlate"))
	period := todayWIB().Format("200601")
	counterRef := h.FS.Collection("counters").Doc("plan_" + period)
	var planRef *firestore.DocumentRef
	if planID != "" {
		planRef = h.FS.Collection(colShipPlans).Doc(planID)
	} else {
		planRef = h.FS.Collection(colShipPlans).NewDoc()
	}
	refs := make([]*firestore.DocumentRef, len(in.ShipmentIDs))
	for i, id := range in.ShipmentIDs {
		refs[i] = h.FS.Collection(colShipments).Doc(id)
	}
	err = h.FS.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		snaps, err := tx.GetAll(refs)
		if err != nil {
			return err
		}
		for _, s := range snaps {
			d := s.Data()
			st := strField(d, "status")
			if !(st == "requested" || (planID != "" && strField(d, "planId") == planID && st == "planned")) {
				return uerr(http.StatusConflict, "pengiriman "+strField(d, "shipmentNumber")+" sudah berubah status; muat ulang")
			}
		}
		now := time.Now()
		number := ""
		var removed []string
		if planID != "" {
			ps, err := tx.Get(planRef)
			if err != nil {
				return err
			}
			old := ps.Data()
			if st := strField(old, "status"); st != "draft" && st != "revision" {
				return uerr(http.StatusConflict, "rencana berstatus \""+st+"\" tidak dapat diubah")
			}
			number = strField(old, "planNumber")
			keep := map[string]bool{}
			for _, id := range in.ShipmentIDs {
				keep[id] = true
			}
			for _, id := range strList(old["shipmentIds"]) {
				if !keep[id] {
					removed = append(removed, id)
				}
			}
			ups := []firestore.Update{{Path: "history", Value: appendHist(old, histEntry(u, name, "update", strField(old, "status"), strField(old, "status"), ""))},
				{Path: "updatedAt", Value: now}}
			for k, v := range fields {
				ups = append(ups, firestore.Update{Path: k, Value: v})
			}
			if err := tx.Update(planRef, ups); err != nil {
				return err
			}
		} else {
			next, err := nextCounter(tx, counterRef)
			if err != nil {
				return err
			}
			number = fmt.Sprintf("PLN-%s-%04d", period, next)
			d := map[string]any{}
			for k, v := range fields {
				d[k] = v
			}
			d["planNumber"], d["status"] = number, "draft"
			d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
			d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
			if err := tx.Create(planRef, d); err != nil {
				return err
			}
		}
		for i, s := range snaps {
			if err := tx.Update(refs[i], []firestore.Update{
				{Path: "status", Value: "planned"}, {Path: "planId", Value: planRef.ID}, {Path: "planNumber", Value: number},
				{Path: "plannedDepartDate", Value: in.PlannedDepartDate}, {Path: "plannedArrival", Value: in.PlannedArrivalDate},
				{Path: "eta", Value: in.PlannedArrivalDate}, {Path: "mode", Value: in.Mode},
				{Path: "events", Value: appendEvent(s.Data(), shipEvent("planned", "", "Masuk rencana "+number+", jadwal tiba "+in.PlannedArrivalDate, "manual", name))},
				{Path: "updatedAt", Value: now},
			}); err != nil {
				return err
			}
		}
		for _, id := range removed {
			if err := tx.Update(h.FS.Collection(colShipments).Doc(id), []firestore.Update{
				{Path: "status", Value: "requested"}, {Path: "planId", Value: ""}, {Path: "planNumber", Value: ""},
				{Path: "plannedDepartDate", Value: ""}, {Path: "plannedArrival", Value: ""}, {Path: "eta", Value: ""},
				{Path: "mode", Value: ""}, {Path: "updatedAt", Value: now},
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return planRef, "", err
}

// releaseShipments mengembalikan pengiriman anggota rencana ke status requested.
func (h *Handler) releaseShipments(ctx context.Context, planID string) {
	list, err := h.docsWhere(ctx, colShipments, "planId", planID)
	if err != nil {
		return
	}
	for _, s := range list {
		if st := strField(s, "status"); st != "planned" && st != "approved" {
			continue
		}
		_, _ = h.FS.Collection(colShipments).Doc(strField(s, "id")).Update(ctx, []firestore.Update{
			{Path: "status", Value: "requested"}, {Path: "planId", Value: ""}, {Path: "planNumber", Value: ""},
			{Path: "plannedDepartDate", Value: ""}, {Path: "plannedArrival", Value: ""}, {Path: "eta", Value: ""},
			{Path: "mode", Value: ""}, {Path: "updatedAt", Value: time.Now()},
		})
	}
}

// afterPlanDecision dipanggil setelah status rencana berubah oleh engine approval.
func (h *Handler) afterPlanDecision(ctx context.Context, ref *firestore.DocumentRef) {
	snap, err := ref.Get(ctx)
	if err != nil {
		return
	}
	switch strField(snap.Data(), "status") {
	case "approved":
		list, err := h.docsWhere(ctx, colShipments, "planId", ref.ID)
		if err != nil {
			return
		}
		for _, s := range list {
			if strField(s, "status") == "planned" {
				_, _ = h.FS.Collection(colShipments).Doc(strField(s, "id")).Update(ctx, []firestore.Update{
					{Path: "status", Value: "approved"},
					{Path: "events", Value: appendEvent(s, shipEvent("approved", "", "Rencana pengiriman disetujui", "manual", ""))},
					{Path: "updatedAt", Value: time.Now()},
				})
			}
		}
	case "rejected", "cancelled":
		h.releaseShipments(ctx, ref.ID)
	}
}

// completePlanIfDone: bila semua pengiriman dalam rencana selesai (delivered/failed), tutup rencana & transport order.
func (h *Handler) completePlanIfDone(ctx context.Context, planID string) {
	if planID == "" || badID(planID) {
		return
	}
	ships, err := h.docsWhere(ctx, colShipments, "planId", planID)
	if err != nil || len(ships) == 0 {
		return
	}
	allOnTime, last := true, ""
	for _, s := range ships {
		switch strField(s, "status") {
		case "delivered":
			if shipmentDelay(s, ymd(todayWIB())).Delayed {
				allOnTime = false
			}
			if d := strField(s, "deliveredDate"); d > last {
				last = d
			}
		case "failed":
			allOnTime = false
		default:
			return
		}
	}
	now := time.Now()
	planRef := h.FS.Collection(colShipPlans).Doc(planID)
	if ps, err := planRef.Get(ctx); err == nil && strField(ps.Data(), "status") == "in_execution" {
		_, _ = planRef.Update(ctx, []firestore.Update{{Path: "status", Value: "completed"}, {Path: "completedAt", Value: now}, {Path: "updatedAt", Value: now}})
	}
	tos, err := h.docsWhere(ctx, colTransport, "planId", planID)
	if err != nil {
		return
	}
	for _, to := range tos {
		if strField(to, "status") != "in_transit" {
			continue
		}
		toRef := h.FS.Collection(colTransport).Doc(strField(to, "id"))
		_, _ = toRef.Update(ctx, []firestore.Update{
			{Path: "status", Value: "delivered"}, {Path: "deliveredAt", Value: now}, {Path: "deliveredDate", Value: last},
			{Path: "onTime", Value: allOnTime}, {Path: "updatedAt", Value: now},
		})
		if vid := strField(to, "vehicleId"); vid != "" && !badID(vid) {
			vr := h.FS.Collection(colVehicles).Doc(vid)
			if vs, err := vr.Get(ctx); err == nil && strField(vs.Data(), "status") == "assigned" && strField(vs.Data(), "currentTransportOrderId") == strField(to, "id") {
				_, _ = vr.Update(ctx, []firestore.Update{{Path: "status", Value: "available"}, {Path: "currentTransportOrderId", Value: ""}, {Path: "updatedAt", Value: now}})
			}
		}
	}
}

// ListPlans: GET /api/shipment-plans
func (h *Handler) ListPlans(w http.ResponseWriter, r *http.Request) { h.listCol(w, r, colShipPlans, nil) }

// GetPlan: GET /api/shipment-plans/{id}
func (h *Handler) GetPlan(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colShipPlans, "rencana pengiriman tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreatePlan: POST /api/shipment-plans
func (h *Handler) CreatePlan(w http.ResponseWriter, r *http.Request) {
	var in planInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref, msg, err := h.savePlan(r.Context(), "", in, u, name)
	if writeTxError(w, err, "") {
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdatePlan: PUT /api/shipment-plans/{id} — draft/revision.
func (h *Handler) UpdatePlan(w http.ResponseWriter, r *http.Request) {
	var in planInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(false); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref, msg, err := h.savePlan(r.Context(), r.PathValue("id"), in, u, name)
	if writeTxError(w, err, "rencana pengiriman tidak ditemukan") {
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitPlan: POST /api/shipment-plans/{id}/submit {overrideReason?}
// Validasi ulang: kapasitas, kesiapan barang (stok), dan ketersediaan transportasi; lalu masuk approval.
func (h *Handler) SubmitPlan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OverrideReason string `json:"overrideReason"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.OverrideReason = strings.TrimSpace(req.OverrideReason)
	ref, d, ok := h.loadDoc(w, r, colShipPlans, "rencana pengiriman tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "rencana berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	in := planInput{Name: strField(d, "name"), Mode: strField(d, "mode"), VehicleID: strField(d, "vehicleId"), ShipmentIDs: strList(d["shipmentIds"])}
	ships, msg, err := h.loadShipments(r.Context(), in.ShipmentIDs, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	v, msg, err := h.planValidation(r.Context(), ships, in)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	switch {
	case v["overCapacity"] == true:
		writeError(w, http.StatusConflict, "muatan melebihi kapasitas kendaraan; kurangi pengiriman atau pilih kendaraan lain")
		return
	case v["transportOk"] != true:
		writeError(w, http.StatusConflict, strField(v, "transportNote"))
		return
	case len(v["readinessIssues"].([]any)) > 0 && req.OverrideReason == "":
		writeError(w, http.StatusConflict, "kesiapan barang belum terpenuhi (stok kurang); isi alasan pengecualian untuk melanjutkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups, err := h.beginApproval(r.Context(), dtShipPlan, d, u, name, 0, "")
	if err != nil {
		serverError(w, err)
		return
	}
	ups = append(ups, firestore.Update{Path: "validation", Value: v}, firestore.Update{Path: "overrideReason", Value: req.OverrideReason})
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision"}, ups); writeTxError(w, err, "rencana pengiriman tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelPlan: POST /api/shipment-plans/{id}/cancel {note}
func (h *Handler) CancelPlan(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colShipPlans, "rencana pengiriman tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if !inStrs([]string{"draft", "revision", "pending_approval", "approved"}, st) {
		writeError(w, http.StatusConflict, "rencana berstatus \""+st+"\" tidak dapat dibatalkan")
		return
	}
	tos, err := h.docsWhere(r.Context(), colTransport, "planId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, to := range tos {
		if s := strField(to, "status"); s != "cancelled" && s != "closed" {
			writeError(w, http.StatusConflict, "rencana memiliki transport order aktif ("+strField(to, "orderNumber")+"); batalkan transport order terlebih dahulu")
			return
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", st, "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "rencana pengiriman tidak ditemukan") {
		return
	}
	h.releaseShipments(r.Context(), ref.ID)
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeletePlan: DELETE /api/shipment-plans/{id} — hanya draft.
func (h *Handler) DeletePlan(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colShipPlans, "rencana pengiriman tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "cancelled" {
		writeError(w, http.StatusConflict, "hanya rencana draft/dibatalkan yang dapat dihapus")
		return
	}
	h.releaseShipments(r.Context(), ref.ID)
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SuggestGroups: GET /api/shipment-plans/suggest?by=route|priority|capacity&capacityKg=
// Mengelompokkan pengiriman berstatus requested berdasarkan rute, prioritas, atau kapasitas kendaraan.
func (h *Handler) SuggestGroups(w http.ResponseWriter, r *http.Request) {
	by := r.URL.Query().Get("by")
	if by == "" {
		by = "route"
	}
	capKg, _ := strconv.ParseFloat(r.URL.Query().Get("capacityKg"), 64)
	if by != "route" && by != "priority" && by != "capacity" {
		writeError(w, http.StatusBadRequest, "pengelompokan harus route, priority, atau capacity")
		return
	}
	if by == "capacity" && (badNumber(capKg) || capKg <= 0) {
		writeError(w, http.StatusBadRequest, "isi kapasitas kendaraan (kg) untuk pengelompokan berdasarkan kapasitas")
		return
	}
	list, err := h.docsWhere(r.Context(), colShipments, "status", "requested")
	if err != nil {
		serverError(w, err)
		return
	}
	sort.SliceStable(list, func(i, j int) bool {
		if a, b := strField(list[i], "requiredDate"), strField(list[j], "requiredDate"); a != b {
			return a < b
		}
		return toFloat(list[i]["totalWeightKg"]) > toFloat(list[j]["totalWeightKg"])
	})
	type grp struct {
		key, label string
		ids, nums  []any
		w, v       float64
	}
	var groups []*grp
	add := func(g *grp, s map[string]any) {
		g.ids = append(g.ids, strField(s, "id"))
		g.nums = append(g.nums, strField(s, "shipmentNumber"))
		g.w += toFloat(s["totalWeightKg"])
		g.v += toFloat(s["totalVolumeM3"])
	}
	index := map[string]*grp{}
	for _, s := range list {
		switch by {
		case "route":
			key := strField(s, "originCity") + " → " + strField(s, "destCity")
			g := index[key]
			if g == nil {
				g = &grp{key: key, label: key}
				index[key] = g
				groups = append(groups, g)
			}
			add(g, s)
		case "priority":
			key := strField(s, "priority")
			g := index[key]
			if g == nil {
				g = &grp{key: key, label: "Prioritas " + key}
				index[key] = g
				groups = append(groups, g)
			}
			add(g, s)
		default:
			city := strField(s, "destCity")
			wgt := toFloat(s["totalWeightKg"])
			var target *grp
			for _, g := range groups {
				if strings.HasPrefix(g.key, city+"#") && g.w+wgt <= capKg {
					target = g
					break
				}
			}
			if target == nil {
				n := 1
				for _, g := range groups {
					if strings.HasPrefix(g.key, city+"#") {
						n++
					}
				}
				target = &grp{key: fmt.Sprintf("%s#%d", city, n), label: fmt.Sprintf("%s — muatan %d (≤ %.0f kg)", city, n, capKg)}
				groups = append(groups, target)
			}
			add(target, s)
		}
	}
	out := make([]map[string]any, 0, len(groups))
	for _, g := range groups {
		out = append(out, map[string]any{
			"key": g.key, "label": g.label, "shipmentIds": g.ids, "shipmentNumbers": g.nums, "count": len(g.ids),
			"totalWeightKg": round2(g.w), "totalVolumeM3": round2(g.v),
		})
	}
	writeJSON(w, http.StatusOK, out)
}
