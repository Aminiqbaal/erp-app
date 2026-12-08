package handlers

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

// Supply Chain Monitoring (7.7).
// Data dipadukan dari procurement (PR/PO/supplier), inventory (produk/stok), sales (permintaan), dan logistics (pengiriman/armada).
// Modul produksi belum tersedia di aplikasi ini, sehingga indikator produksi ditandai belum terintegrasi.

// SupplyChainMonitor: GET /api/logistics/monitor — KPI, daftar exception, dan ringkasan risiko operasional.
func (h *Handler) SupplyChainMonitor(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	today := ymd(todayWIB())
	products, err := h.listDocs(ctx, "products")
	if err != nil {
		serverError(w, err)
		return
	}
	sos, err := h.listDocs(ctx, "sales_orders")
	if err != nil {
		serverError(w, err)
		return
	}
	sos = filterDemandSOs(sos)
	pos, err := h.listDocs(ctx, colPO)
	if err != nil {
		serverError(w, err)
		return
	}
	ships, err := h.listDocs(ctx, colShipments)
	if err != nil {
		serverError(w, err)
		return
	}
	vehicles, err := h.listDocs(ctx, colVehicles)
	if err != nil {
		serverError(w, err)
		return
	}
	actions, err := h.listDocs(ctx, colSCActions)
	if err != nil {
		serverError(w, err)
		return
	}

	var exc []map[string]any
	add := func(typ, sev, refID, refNo, title, detail string, days int) {
		exc = append(exc, map[string]any{
			"key": typ + ":" + refID, "type": typ, "severity": sev, "refId": refID, "refNumber": refNo,
			"title": title, "detail": detail, "days": days,
		})
	}

	// ---- permintaan 90 hari terakhir & stok masuk (open PO) ----
	since := addDays(today, -90)
	demand := map[string]float64{}
	for _, so := range sos {
		if od := strField(so, "orderDate"); od >= since && od <= today {
			for _, it := range anyList(so["items"]) {
				if pid := strField(it, "productId"); pid != "" {
					demand[pid] += toFloat(it["qty"])
				}
			}
		}
	}
	incoming := map[string]float64{}
	openPOs, latePOs := 0, 0
	for _, po := range pos {
		st := strField(po, "status")
		if !inStrs([]string{"issued", "confirmed", "partially_received"}, st) {
			continue
		}
		openPOs++
		remaining := 0.0
		for _, it := range anyList(po["items"]) {
			rest := toFloat(it["qty"]) - toFloat(it["receivedQty"])
			if rest > 0 {
				remaining += rest
				if pid := strField(it, "productId"); pid != "" {
					incoming[pid] += rest
				}
			}
		}
		if ex := strField(po, "expectedDate"); ex != "" && ex < today && remaining > 0 {
			n, _ := dayDiff(ex, today)
			latePOs++
			sev := "low"
			if n > 14 {
				sev = "high"
			} else if n > 7 {
				sev = "medium"
			}
			add("supplier_delay", sev, strField(po, "id"), strField(po, "poNumber"), "Pengiriman supplier terlambat: "+strField(po, "supplierName"),
				fmt.Sprintf("Seharusnya tiba %s, terlambat %d hari; sisa %.0f unit belum diterima", ex, n, remaining), n)
		}
	}

	// ---- risiko stockout ----
	stockoutRisk := 0
	for _, p := range products {
		pid := strField(p, "id")
		avg := demand[pid] / 90
		if avg <= 0 {
			continue
		}
		stock := toFloat(p["stock"])
		lead := toFloat(p["leadTimeDays"])
		if lead <= 0 {
			lead = 14
		}
		cover := 0.0
		if stock > 0 {
			cover = stock / avg
		}
		withIncoming := (stock + incoming[pid]) / avg
		sev := ""
		switch {
		case stock <= 0:
			sev = "critical"
		case cover < lead && withIncoming < lead:
			sev = "high"
		case cover < lead:
			sev = "medium"
		case cover < lead*1.5:
			sev = "low"
		}
		if sev == "" {
			continue
		}
		stockoutRisk++
		add("stockout_risk", sev, pid, strField(p, "sku"), "Risiko kehabisan stok: "+strField(p, "name"),
			fmt.Sprintf("Stok %.0f (cukup %.0f hari), permintaan rata-rata %.1f/hari, lead time %.0f hari, PO masuk %.0f", stock, cover, avg, lead, incoming[pid]), int(cover))
	}

	// ---- pengiriman ----
	inTransit, delayedShip, delivered90, onTime90 := 0, 0, 0, 0
	for _, s := range ships {
		st := strField(s, "status")
		di := shipmentDelay(s, today)
		switch st {
		case "in_transit":
			inTransit++
		case "delivered":
			if dd := strField(s, "deliveredDate"); dd >= since {
				delivered90++
				if !di.Delayed {
					onTime90++
				}
			}
		}
		if di.Delayed && st != "delivered" {
			delayedShip++
			sev := "medium"
			if di.Days > 3 || strField(s, "priority") != "normal" {
				sev = "high"
			}
			title := "Pengiriman terlambat: "
			if di.Kind == "melewati_kebutuhan" {
				title = "Pengiriman belum berangkat: "
			}
			add("shipment_delay", sev, strField(s, "id"), strField(s, "shipmentNumber"), title+strField(s, "customerName"),
				fmt.Sprintf("Tujuan %s, status %s, terlambat %d hari dari jadwal", strField(s, "destCity"), st, di.Days), di.Days)
		}
	}

	// ---- armada ----
	availVeh, totalVeh := 0, 0
	for _, v := range vehicles {
		if strField(v, "status") == "inactive" {
			continue
		}
		totalVeh++
		if strField(v, "status") == "available" {
			availVeh++
		}
		for _, a := range vehicleAlerts(v, today) {
			add("fleet", strField(a, "severity"), strField(v, "id")+"-"+strField(a, "kind")+"-"+strField(a, "title"), strField(a, "plateNumber"),
				strField(a, "title")+" — "+strField(a, "plateNumber"), strField(a, "detail"), 0)
		}
	}

	// ---- approval tertahan ----
	pendingApprovals := 0
	for _, col := range []string{colPR, colPO, colShipPlans, colForecasts} {
		it := h.FS.Collection(col).Where("status", "==", "pending_approval").Documents(ctx)
		for {
			s, err := it.Next()
			if err == iterator.Done {
				break
			}
			if err != nil {
				it.Stop()
				serverError(w, err)
				return
			}
			pendingApprovals++
			d := s.Data()
			at, _ := d["submittedAt"].(time.Time)
			if at.IsZero() {
				continue
			}
			if n, ok := dayDiff(wibDate(at), today); ok && n >= 3 {
				sev := "medium"
				if n >= 7 {
					sev = "high"
				}
				ref := strField(d, "prNumber") + strField(d, "poNumber") + strField(d, "planNumber") + strField(d, "forecastNumber")
				add("approval", sev, s.Ref.ID, ref, "Approval tertahan "+ref, fmt.Sprintf("Menunggu keputusan %d hari", n), n)
			}
		}
		it.Stop()
	}

	// ---- tindakan mitigasi ----
	openBy := map[string]int{}
	openActions := 0
	for _, a := range actions {
		if strField(a, "status") != "done" {
			openActions++
			openBy[strField(a, "exceptionKey")]++
		}
	}
	for _, e := range exc {
		e["openActions"] = openBy[strField(e, "key")]
	}
	sort.SliceStable(exc, func(i, j int) bool {
		a, b := severityRank(strField(exc[i], "severity")), severityRank(strField(exc[j], "severity"))
		if a != b {
			return a > b
		}
		return toInt(exc[i]["days"]) > toInt(exc[j]["days"])
	})

	// ---- ringkasan risiko ----
	types := map[string]map[string]int{}
	bySev := map[string]int{}
	for _, e := range exc {
		t, s := strField(e, "type"), strField(e, "severity")
		if types[t] == nil {
			types[t] = map[string]int{}
		}
		types[t]["total"]++
		types[t][s]++
		bySev[s]++
	}
	byType := []map[string]any{}
	for t, m := range types {
		byType = append(byType, map[string]any{"type": t, "total": m["total"], "critical": m["critical"], "high": m["high"], "medium": m["medium"], "low": m["low"]})
	}
	sort.Slice(byType, func(i, j int) bool { return toInt(byType[i]["total"]) > toInt(byType[j]["total"]) })

	var otr any
	if delivered90 > 0 {
		otr = round2(float64(onTime90) / float64(delivered90) * 100)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"generatedAt": time.Now(),
		"kpis": map[string]any{
			"openPOs": openPOs, "latePOs": latePOs, "shipmentsInTransit": inTransit, "delayedShipments": delayedShip,
			"onTimeDeliveryRate": otr, "delivered90d": delivered90, "stockoutRisk": stockoutRisk,
			"fleetAvailable": availVeh, "fleetTotal": totalVeh, "pendingApprovals": pendingApprovals, "openActions": openActions,
			"production": map[string]any{"integrated": false, "note": "Modul produksi belum tersedia pada aplikasi ini"},
		},
		"exceptions": exc,
		"summary":    map[string]any{"total": len(exc), "bySeverity": bySev, "byType": byType},
	})
}

/* --------------------------- tindakan mitigasi (7.7) --------------------------- */

// ListSCActions: GET /api/sc-actions
func (h *Handler) ListSCActions(w http.ResponseWriter, r *http.Request) { h.listCol(w, r, colSCActions, nil) }

// CreateSCAction: POST /api/sc-actions {exceptionKey, exceptionType, title, description, ownerName, dueDate, severity}
func (h *Handler) CreateSCAction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExceptionKey  string `json:"exceptionKey"`
		ExceptionType string `json:"exceptionType"`
		RefNumber     string `json:"refNumber"`
		Title         string `json:"title"`
		Description   string `json:"description"`
		OwnerName     string `json:"ownerName"`
		DueDate       string `json:"dueDate"`
		Severity      string `json:"severity"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.ExceptionKey, in.ExceptionType, in.RefNumber = t(in.ExceptionKey), t(in.ExceptionType), t(in.RefNumber)
	in.Title, in.Description, in.OwnerName = t(in.Title), t(in.Description), t(in.OwnerName)
	if in.Severity == "" {
		in.Severity = "medium"
	}
	due, ok := parseDay(in.DueDate)
	switch {
	case in.Title == "" || len(in.Title) > 200:
		writeError(w, http.StatusBadRequest, "judul tindakan wajib diisi (maks 200 karakter)")
		return
	case in.OwnerName == "" || len(in.OwnerName) > 100:
		writeError(w, http.StatusBadRequest, "penanggung jawab wajib diisi (maks 100 karakter)")
		return
	case !ok || due.Before(todayWIB()):
		writeError(w, http.StatusBadRequest, "tenggat tindakan wajib diisi dan tidak boleh di masa lalu")
		return
	case len(in.Description) > 1000 || len(in.ExceptionKey) > 200 || len(in.ExceptionType) > 50 || len(in.RefNumber) > 100:
		writeError(w, http.StatusBadRequest, "deskripsi maks 1000 karakter; referensi terlalu panjang")
		return
	case !inStrs([]string{"critical", "high", "medium", "low"}, in.Severity):
		writeError(w, http.StatusBadRequest, "tingkat risiko tidak valid")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	ref, _, err := h.createNumbered(r.Context(), colSCActions, "sc_action", "ACT", "", "actionNumber", map[string]any{
		"exceptionKey": in.ExceptionKey, "exceptionType": in.ExceptionType, "refNumber": in.RefNumber, "title": in.Title,
		"description": in.Description, "ownerName": in.OwnerName, "dueDate": in.DueDate, "severity": in.Severity, "status": "open",
		"history":   []any{histEntry(u, name, "create", "", "open", "")},
		"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name,
	})
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// ProgressSCAction: POST /api/sc-actions/{id}/progress {status: in_progress|done, note}
func (h *Handler) ProgressSCAction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if (in.Status != "in_progress" && in.Status != "done") || len(in.Note) > 500 || (in.Status == "done" && in.Note == "") {
		writeError(w, http.StatusBadRequest, "status harus in_progress/done; catatan hasil wajib saat selesai (maks 500 karakter)")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colSCActions).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "tindakan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		st := strField(d, "status")
		if st == "done" || (st == "in_progress" && in.Status == "in_progress") {
			return nil, uerr(http.StatusConflict, "tindakan berstatus \""+st+"\" tidak dapat diubah ke "+in.Status)
		}
		now := time.Now()
		ups := []firestore.Update{
			{Path: "status", Value: in.Status},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "progress", st, in.Status, in.Note))},
			{Path: "updatedAt", Value: now},
		}
		if in.Status == "done" {
			ups = append(ups, firestore.Update{Path: "doneAt", Value: now}, firestore.Update{Path: "outcome", Value: in.Note})
		}
		return ups, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// EvaluateSCAction: POST /api/sc-actions/{id}/evaluate {result: effective|partial|ineffective, note}
func (h *Handler) EvaluateSCAction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Result string `json:"result"`
		Note   string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if !inStrs([]string{"effective", "partial", "ineffective"}, in.Result) || in.Note == "" || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "hasil evaluasi harus effective/partial/ineffective dan catatan wajib diisi (maks 500 karakter)")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colSCActions).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "tindakan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if st := strField(d, "status"); st != "done" {
			return nil, uerr(http.StatusConflict, "evaluasi hanya dapat dilakukan setelah tindakan selesai")
		}
		now := time.Now()
		return []firestore.Update{
			{Path: "evaluation", Value: map[string]any{"result": in.Result, "note": in.Note, "by": name, "at": now}},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "evaluate", "done", "done", in.Result+": "+in.Note))},
			{Path: "updatedAt", Value: now},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteSCAction: DELETE /api/sc-actions/{id} — hanya yang masih open.
func (h *Handler) DeleteSCAction(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colSCActions, "tindakan tidak ditemukan")
	if !ok {
		return
	}
	if strField(d, "status") != "open" {
		writeError(w, http.StatusConflict, "hanya tindakan yang belum dimulai yang dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
