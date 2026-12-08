package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 5.4 (lanjutan) — eksekusi di lantai produksi: ambil material, kembalikan material, lapor hasil/scrap, keputusan QC, tutup order.
// Seluruh pergerakan stok memakai mesin inventory (postMoves) sehingga saldo gudang/bin, batch, serial, kartu stok, dan
// penilaian persediaan tetap konsisten.

const prodMaterialTolerancePct = 20.0

var scrapReasons = []string{"material_defect", "machine", "operator", "process", "other"}

func prodJournal(kind string, value float64) []any {
	v := round2(value)
	line := func(acc string, dr, cr float64) any { return map[string]any{"account": acc, "debit": dr, "credit": cr} }
	switch kind {
	case "issue":
		return []any{line("Barang Dalam Proses (WIP)", v, 0), line("Persediaan Bahan Baku", 0, v)}
	case "return":
		return []any{line("Persediaan Bahan Baku", v, 0), line("Barang Dalam Proses (WIP)", 0, v)}
	case "fg":
		return []any{line("Persediaan Barang Jadi", v, 0), line("Barang Dalam Proses (WIP)", 0, v)}
	}
	return nil
}

type orderMatLine struct {
	ProductID string   `json:"productId"`
	Qty       float64  `json:"qty"`
	BinID     string   `json:"binId"`
	LotNo     string   `json:"lotNo"`
	SerialNos []string `json:"serialNos"`
}

func matIndex(mats []map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, m := range mats {
		out[strField(m, "productId")] = m
	}
	return out
}

// materialMoves: validasi baris & lokasi untuk pengambilan/pengembalian material.
func (h *Handler) validateMaterialLines(ctx context.Context, wh string, lines []orderMatLine, mats map[string]map[string]any, inbound bool) (string, error) {
	if len(lines) == 0 || len(lines) > 60 {
		return "isi 1-60 baris material", nil
	}
	prods, err := h.idMap(ctx, "products")
	if err != nil {
		return "", err
	}
	lc := newInvLoc()
	for i := range lines {
		l := &lines[i]
		l.ProductID, l.BinID, l.LotNo = strings.TrimSpace(l.ProductID), strings.TrimSpace(l.BinID), strings.TrimSpace(l.LotNo)
		n := i + 1
		if mats[l.ProductID] == nil {
			return fmt.Sprintf("baris #%d: material tidak termasuk dalam order ini", n), nil
		}
		if !isWhole(l.Qty) || l.Qty <= 0 {
			return fmt.Sprintf("baris #%d: qty harus bilangan bulat lebih dari 0", n), nil
		}
		inb := 0.0
		if inbound {
			inb = l.Qty
		}
		if msg, err := h.validateLocation(ctx, lc, wh, l.BinID, strField(prods[l.ProductID], "productType"), inb); err != nil {
			return "", err
		} else if msg != "" {
			return fmt.Sprintf("baris #%d: %s", n, msg), nil
		}
	}
	return "", nil
}

// IssueMaterials: POST /api/production-orders/{id}/issue {lines:[{productId,qty,binId,lotNo,serialNos}]}
func (h *Handler) IssueMaterials(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lines []orderMatLine `json:"lines"`
		Note  string         `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, o, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	o["id"] = ref.ID
	if st := strField(o, "status"); st != "released" && st != "in_progress" {
		writeError(w, http.StatusConflict, "material hanya dapat diambil untuk order yang sudah dirilis (status: "+st+")")
		return
	}
	wh := strField(o, "warehouseId")
	if wh == "" {
		writeError(w, http.StatusConflict, "gudang order belum dipilih")
		return
	}
	mats := anyList(o["materials"])
	idx := matIndex(mats)
	if msg, err := h.validateMaterialLines(r.Context(), wh, in.Lines, idx, false); err != nil {
		serverError(w, err)
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// batas pengambilan: rencana + toleransi
	sum := map[string]float64{}
	for _, l := range in.Lines {
		sum[l.ProductID] += l.Qty
	}
	for pid, q := range sum {
		m := idx[pid]
		net := toFloat(m["issuedQty"]) - toFloat(m["returnedQty"])
		if limit := math.Ceil(toFloat(m["planQty"]) * (1 + prodMaterialTolerancePct/100)); net+q > limit {
			writeError(w, http.StatusConflict, fmt.Sprintf("%s: pengambilan melebihi kebutuhan order (rencana %v, batas %v, sudah diambil %v)", strField(m, "name"), toFloat(m["planQty"]), limit, net))
			return
		}
	}
	s, err := h.loadInvSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		cur := snap.Data()
		st := strField(cur, "status")
		if st != "released" && st != "in_progress" {
			return uerr(http.StatusConflict, "status order sudah berubah menjadi \""+st+"\"")
		}
		moves := make([]invMove, 0, len(in.Lines))
		for _, l := range in.Lines {
			moves = append(moves, invMove{
				ProductID: l.ProductID, WarehouseID: wh, BinID: l.BinID, LotNo: l.LotNo, Serials: l.SerialNos, SerialStatus: "issued",
				Qty: -l.Qty, AffectsTotal: true, Type: "stock_out", Reason: "production", RefType: "production", RefID: ref.ID,
				RefNumber: strField(cur, "orderNumber"), Date: ymd(todayWIB()),
			})
		}
		res, err := h.postMoves(ctx, tx, moves, u, name, s)
		if err != nil {
			return err
		}
		curMats := anyList(cur["materials"])
		ci := matIndex(curMats)
		logLines := make([]any, 0, len(in.Lines))
		total := 0.0
		for i, l := range in.Lines {
			m := ci[l.ProductID]
			m["issuedQty"] = int64(toFloat(m["issuedQty"]) + l.Qty)
			m["issuedValue"] = round2(toFloat(m["issuedValue"]) + res[i].Value)
			total += res[i].Value
			logLines = append(logLines, map[string]any{"productId": l.ProductID, "name": strField(m, "name"), "qty": int64(l.Qty), "binId": l.BinID, "lotNo": l.LotNo, "unitCost": round2(res[i].UnitCost), "value": res[i].Value})
		}
		cost := 0.0
		for _, m := range curMats {
			cost += toFloat(m["issuedValue"])
		}
		entry := map[string]any{"at": time.Now(), "by": u.UID, "byName": name, "note": strings.TrimSpace(in.Note), "lines": logLines, "value": round2(total), "journal": prodJournal("issue", total)}
		ups := []firestore.Update{
			{Path: "materials", Value: toAnyList(curMats)}, {Path: "materialCost", Value: round2(cost)},
			{Path: "issueLog", Value: appendCap(anyListToAny(cur["issueLog"]), entry)},
			{Path: "status", Value: "in_progress"},
			{Path: "history", Value: appendHist(cur, histEntry(u, name, "issue_material", st, "in_progress", fmt.Sprintf("%d baris material, nilai %s", len(in.Lines), fmtRp(total))))},
			{Path: "updatedAt", Value: time.Now()},
		}
		if st == "released" {
			ups = append(ups, firestore.Update{Path: "actualStart", Value: time.Now()})
		}
		return tx.Update(ref, ups)
	})
	if writeTxError(w, err, prodNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

func anyListToAny(v any) []any {
	l, _ := v.([]any)
	return l
}

// ReturnMaterials: POST /api/production-orders/{id}/return {lines:[{productId,qty,binId,lotNo}]} — sisa material kembali ke gudang.
func (h *Handler) ReturnMaterials(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lines []orderMatLine `json:"lines"`
		Note  string         `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, o, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	if st := strField(o, "status"); st != "in_progress" {
		writeError(w, http.StatusConflict, "material hanya dapat dikembalikan saat order berjalan (status: "+st+")")
		return
	}
	wh := strField(o, "warehouseId")
	idx := matIndex(anyList(o["materials"]))
	if msg, err := h.validateMaterialLines(r.Context(), wh, in.Lines, idx, true); err != nil {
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
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		cur := snap.Data()
		if st := strField(cur, "status"); st != "in_progress" {
			return uerr(http.StatusConflict, "status order sudah berubah menjadi \""+st+"\"")
		}
		curMats := anyList(cur["materials"])
		ci := matIndex(curMats)
		need := map[string]float64{}
		for _, l := range in.Lines {
			need[l.ProductID] += l.Qty
		}
		avg := map[string]float64{}
		for pid, q := range need {
			m := ci[pid]
			net := toFloat(m["issuedQty"]) - toFloat(m["returnedQty"])
			if q > net {
				return uerr(http.StatusConflict, fmt.Sprintf("%s: pengembalian (%v) melebihi material yang sedang dipakai order (%v)", strField(m, "name"), q, net))
			}
			if net > 0 {
				avg[pid] = toFloat(m["issuedValue"]) / net
			}
		}
		moves := make([]invMove, 0, len(in.Lines))
		for _, l := range in.Lines {
			moves = append(moves, invMove{
				ProductID: l.ProductID, WarehouseID: wh, BinID: l.BinID, LotNo: l.LotNo, Serials: l.SerialNos, SerialStatus: "in_stock",
				Qty: l.Qty, UnitCost: avg[l.ProductID], CostFromAvg: true, AffectsTotal: true, Type: "production_return", Reason: "production_return",
				RefType: "production", RefID: ref.ID, RefNumber: strField(cur, "orderNumber"), Date: ymd(todayWIB()),
			})
		}
		res, err := h.postMoves(ctx, tx, moves, u, name, s)
		if err != nil {
			return err
		}
		total := 0.0
		for i, l := range in.Lines {
			m := ci[l.ProductID]
			m["returnedQty"] = int64(toFloat(m["returnedQty"]) + l.Qty)
			m["issuedValue"] = round2(math.Max(0, toFloat(m["issuedValue"])-res[i].Value))
			total += res[i].Value
		}
		cost := 0.0
		for _, m := range curMats {
			cost += toFloat(m["issuedValue"])
		}
		entry := map[string]any{"at": time.Now(), "by": u.UID, "byName": name, "note": strings.TrimSpace(in.Note), "return": true, "value": round2(total), "journal": prodJournal("return", total)}
		return tx.Update(ref, []firestore.Update{
			{Path: "materials", Value: toAnyList(curMats)}, {Path: "materialCost", Value: round2(cost)},
			{Path: "issueLog", Value: appendCap(anyListToAny(cur["issueLog"]), entry)},
			{Path: "history", Value: appendHist(cur, histEntry(u, name, "return", "in_progress", "in_progress", fmt.Sprintf("pengembalian material, nilai %s", fmtRp(total))))},
			{Path: "updatedAt", Value: time.Now()},
		})
	})
	if writeTxError(w, err, prodNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

type prodOutputIn struct {
	WorkDate    string   `json:"workDate"`
	GoodQty     float64  `json:"goodQty"`
	ScrapQty    float64  `json:"scrapQty"`
	ReworkQty   float64  `json:"reworkQty"`
	Minutes     float64  `json:"minutes"`
	ScrapReason string   `json:"scrapReason"`
	BinID       string   `json:"binId"`
	LotNo       string   `json:"lotNo"`
	MfgDate     string   `json:"mfgDate"`
	ExpiryDate  string   `json:"expiryDate"`
	SerialNos   []string `json:"serialNos"`
	Note        string   `json:"note"`
}

func (in *prodOutputIn) validate() string {
	t := strings.TrimSpace
	in.WorkDate, in.ScrapReason, in.BinID, in.LotNo, in.MfgDate, in.ExpiryDate, in.Note = t(in.WorkDate), t(in.ScrapReason), t(in.BinID), t(in.LotNo), t(in.MfgDate), t(in.ExpiryDate), t(in.Note)
	today := ymd(todayWIB())
	if in.WorkDate == "" {
		in.WorkDate = today
	}
	in.Minutes = round2(in.Minutes)
	switch {
	case !okDate(in.WorkDate) || in.WorkDate > today:
		return "tanggal kerja tidak valid atau di masa depan"
	case !isWhole(in.GoodQty) || !isWhole(in.ScrapQty) || !isWhole(in.ReworkQty) || in.GoodQty < 0 || in.ScrapQty < 0 || in.ReworkQty < 0:
		return "hasil baik, scrap, dan rework harus bilangan bulat >= 0"
	case in.GoodQty+in.ScrapQty+in.ReworkQty == 0:
		return "isi minimal satu jumlah hasil (baik, scrap, atau rework)"
	case badNumber(in.Minutes) || in.Minutes < 0 || in.Minutes > 100000:
		return "waktu proses 0-100000 menit"
	case in.ScrapQty > 0 && !inStrs(scrapReasons, in.ScrapReason):
		return "alasan scrap wajib dipilih (material_defect, machine, operator, process, other)"
	case len(in.Note) > 300:
		return "catatan maksimal 300 karakter"
	case !okDate(in.MfgDate) || !okDate(in.ExpiryDate) || (in.MfgDate != "" && in.ExpiryDate != "" && in.ExpiryDate < in.MfgDate):
		return "tanggal produksi/kedaluwarsa harus YYYY-MM-DD dan kedaluwarsa tidak boleh sebelum produksi"
	case len(in.SerialNos) > 200:
		return "maksimal 200 serial"
	}
	return ""
}

// postReportToStock memposting hasil baik sebuah laporan sebagai stok masuk barang jadi (di dalam transaksi).
func (h *Handler) postReportToStock(ctx context.Context, tx *firestore.Transaction, o, rep map[string]any, qty, stdUnit float64, u *middleware.User, name string) (float64, error) {
	s, err := h.loadInvSettings(ctx)
	if err != nil {
		return 0, err
	}
	res, err := h.postMoves(ctx, tx, []invMove{{
		ProductID: strField(o, "productId"), WarehouseID: strField(o, "warehouseId"), BinID: strField(rep, "binId"), LotNo: strField(rep, "lotNo"),
		Serials: strList(rep["serialNos"]), SerialStatus: "in_stock", Qty: qty, UnitCost: stdUnit, CostFromAvg: stdUnit <= 0, AffectsTotal: true,
		Type: "production_output", Reason: "production", RefType: "production", RefID: strField(o, "id"), RefNumber: strField(o, "orderNumber"), Date: strField(rep, "workDate"),
		Lot: invLotInfo{MfgDate: strField(rep, "mfgDate"), ExpiryDate: strField(rep, "expiryDate")},
	}}, u, name, s)
	if err != nil {
		return 0, err
	}
	return res[0].Value, nil
}

// ReportOutput: POST /api/production-orders/{id}/output — operator mencatat hasil baik, scrap, rework, dan waktu proses.
func (h *Handler) ReportOutput(w http.ResponseWriter, r *http.Request) {
	var in prodOutputIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, o, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	o["id"] = ref.ID
	if st := strField(o, "status"); st != "in_progress" {
		writeError(w, http.StatusConflict, "hasil hanya dapat dilaporkan untuk order yang berjalan; ambil material terlebih dahulu (status: "+st+")")
		return
	}
	qty := toFloat(o["qty"])
	accounted := toFloat(o["goodQty"]) + toFloat(o["pendingQcQty"]) + toFloat(o["scrapQty"])
	if limit := math.Floor(qty * (1 + prodOverTolerancePct/100)); accounted+in.GoodQty+in.ScrapQty > limit {
		writeError(w, http.StatusConflict, fmt.Sprintf("hasil melebihi target order (target %v, batas toleransi %v, sudah tercatat %v)", qty, limit, accounted))
		return
	}
	var stdUnit float64
	qcPlan, qcRequired := "", false
	if in.GoodQty > 0 {
		if strField(o, "warehouseId") == "" {
			writeError(w, http.StatusConflict, "gudang order belum dipilih")
			return
		}
		prods, err := h.idMap(r.Context(), "products")
		if err != nil {
			serverError(w, err)
			return
		}
		if msg, err := h.validateLocation(r.Context(), newInvLoc(), strField(o, "warehouseId"), in.BinID, strField(prods[strField(o, "productId")], "productType"), in.GoodQty); err != nil {
			serverError(w, err)
			return
		} else if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		if stdUnit, err = h.productionStdCost(r.Context(), o); err != nil {
			serverError(w, err)
			return
		}
		if qcPlan, qcRequired, err = h.qcOutputRequirement(r.Context(), strField(o, "productId")); err != nil {
			serverError(w, err)
			return
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	repNo := 0
	err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		cur := snap.Data()
		cur["id"] = ref.ID
		if st := strField(cur, "status"); st != "in_progress" {
			return uerr(http.StatusConflict, "status order sudah berubah menjadi \""+st+"\"")
		}
		reports := anyListToAny(cur["reports"])
		repNo = len(reports) + 1
		rep := map[string]any{
			"no": int64(repNo), "workDate": in.WorkDate, "at": time.Now(), "by": u.UID, "byName": name,
			"goodQty": int64(in.GoodQty), "scrapQty": int64(in.ScrapQty), "reworkQty": int64(in.ReworkQty), "minutes": in.Minutes,
			"scrapReason": in.ScrapReason, "binId": in.BinID, "lotNo": in.LotNo, "mfgDate": in.MfgDate, "expiryDate": in.ExpiryDate,
			"serialNos": strsToAny(in.SerialNos), "note": in.Note, "workCenterId": strField(cur, "workCenterId"),
			"qc": "none", "postedQty": int64(0), "unitCost": round2(stdUnit), "value": 0.0, "qcPlanId": qcPlan,
		}
		goodAdd, pendAdd, fgAdd := 0.0, 0.0, 0.0
		if in.GoodQty > 0 {
			if qcRequired {
				rep["qc"] = "pending"
				pendAdd = in.GoodQty
			} else {
				val, err := h.postReportToStock(ctx, tx, cur, rep, in.GoodQty, stdUnit, u, name)
				if err != nil {
					return err
				}
				rep["postedQty"], rep["value"], rep["journal"] = int64(in.GoodQty), val, prodJournal("fg", val)
				goodAdd, fgAdd = in.GoodQty, val
			}
		}
		return tx.Update(ref, []firestore.Update{
			{Path: "reports", Value: appendCap(reports, rep)},
			{Path: "goodQty", Value: int64(toFloat(cur["goodQty"]) + goodAdd)}, {Path: "pendingQcQty", Value: int64(toFloat(cur["pendingQcQty"]) + pendAdd)},
			{Path: "scrapQty", Value: int64(toFloat(cur["scrapQty"]) + in.ScrapQty)}, {Path: "reworkQty", Value: int64(toFloat(cur["reworkQty"]) + in.ReworkQty)},
			{Path: "processMinutes", Value: round2(toFloat(cur["processMinutes"]) + in.Minutes)}, {Path: "fgValue", Value: round2(toFloat(cur["fgValue"]) + fgAdd)},
			{Path: "history", Value: appendHist(cur, histEntry(u, name, "output", "in_progress", "in_progress", fmt.Sprintf("laporan #%d: baik %v, scrap %v, rework %v", repNo, in.GoodQty, in.ScrapQty, in.ReworkQty)))},
			{Path: "updatedAt", Value: time.Now()},
		})
	})
	if writeTxError(w, err, prodNotFound) {
		return
	}
	if qcRequired && in.GoodQty > 0 {
		fresh, err := ref.Get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		fo := fresh.Data()
		fo["id"] = ref.ID
		num, err := h.createOutputInspection(r.Context(), u, name, fo, repNo, in.GoodQty)
		if err != nil {
			serverError(w, err)
			return
		}
		reps := anyListToAny(fo["reports"])
		if repNo >= 1 && repNo <= len(reps) {
			if m, ok := reps[repNo-1].(map[string]any); ok {
				m["inspectionNumber"] = num
				if _, err := ref.Update(r.Context(), []firestore.Update{{Path: "reports", Value: reps}}); err != nil {
					serverError(w, err)
					return
				}
			}
		}
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// applyQCDecision menerapkan keputusan inspeksi (5.6) pada laporan hasil yang menunggu QC:
// accept / accept_conditional -> stok masuk ; scrap -> dicatat sebagai scrap ; rework -> kembali ke WIP.
func (h *Handler) applyQCDecision(ctx context.Context, u *middleware.User, name, orderID string, repNo int, decision, note string) error {
	ref := h.FS.Collection(colProdOrders).Doc(orderID)
	pre, err := ref.Get(ctx)
	if err != nil {
		return err
	}
	o := pre.Data()
	o["id"] = orderID
	stdUnit := 0.0
	if decision == "accept" || decision == "accept_conditional" {
		if stdUnit, err = h.productionStdCost(ctx, o); err != nil {
			return err
		}
		reps := anyListToAny(o["reports"])
		if repNo >= 1 && repNo <= len(reps) {
			if rep, ok := reps[repNo-1].(map[string]any); ok {
				prods, err := h.idMap(ctx, "products")
				if err != nil {
					return err
				}
				if msg, err := h.validateLocation(ctx, newInvLoc(), strField(o, "warehouseId"), strField(rep, "binId"), strField(prods[strField(o, "productId")], "productType"), toFloat(rep["goodQty"])); err != nil {
					return err
				} else if msg != "" {
					return uerr(http.StatusConflict, "lokasi penempatan hasil tidak valid: "+msg)
				}
			}
		}
	}
	return h.FS.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		cur := snap.Data()
		cur["id"] = orderID
		reports := anyListToAny(cur["reports"])
		if repNo < 1 || repNo > len(reports) {
			return uerr(http.StatusNotFound, "laporan hasil produksi tidak ditemukan")
		}
		rep, _ := reports[repNo-1].(map[string]any)
		if rep == nil || strField(rep, "qc") != "pending" {
			return uerr(http.StatusConflict, "laporan hasil tidak sedang menunggu keputusan QC")
		}
		qty := toFloat(rep["goodQty"])
		ups := []firestore.Update{{Path: "pendingQcQty", Value: int64(math.Max(0, toFloat(cur["pendingQcQty"])-qty))}}
		switch decision {
		case "accept", "accept_conditional":
			val, err := h.postReportToStock(ctx, tx, cur, rep, qty, stdUnit, u, name)
			if err != nil {
				return err
			}
			rep["qc"] = "passed"
			if decision == "accept_conditional" {
				rep["qc"] = "accepted_conditional"
			}
			rep["postedQty"], rep["value"], rep["unitCost"], rep["journal"] = int64(qty), val, round2(stdUnit), prodJournal("fg", val)
			ups = append(ups, firestore.Update{Path: "goodQty", Value: int64(toFloat(cur["goodQty"]) + qty)}, firestore.Update{Path: "fgValue", Value: round2(toFloat(cur["fgValue"]) + val)})
		case "scrap":
			rep["qc"], rep["scrapReason"] = "scrapped", "qc_reject"
			ups = append(ups, firestore.Update{Path: "scrapQty", Value: int64(toFloat(cur["scrapQty"]) + qty)})
		case "rework":
			rep["qc"] = "rework"
			ups = append(ups, firestore.Update{Path: "reworkQty", Value: int64(toFloat(cur["reworkQty"]) + qty)})
		default:
			return uerr(http.StatusBadRequest, "keputusan QC tidak dikenal")
		}
		reports[repNo-1] = rep
		ups = append(ups,
			firestore.Update{Path: "reports", Value: reports},
			firestore.Update{Path: "history", Value: appendHist(cur, histEntry(u, name, "qc_decision", "in_progress", strField(cur, "status"), fmt.Sprintf("laporan #%d: %s %s", repNo, decision, note)))},
			firestore.Update{Path: "updatedAt", Value: time.Now()})
		return tx.Update(ref, ups)
	})
}

// CloseProdOrder: POST /api/production-orders/{id}/close {note, shortClose}
func (h *Handler) CloseProdOrder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Note       string `json:"note"`
		ShortClose bool   `json:"shortClose"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 300 {
		writeError(w, http.StatusBadRequest, "catatan maksimal 300 karakter")
		return
	}
	ref, o, ok := h.loadDoc(w, r, colProdOrders, prodNotFound)
	if !ok {
		return
	}
	if st := strField(o, "status"); st != "in_progress" {
		writeError(w, http.StatusConflict, "hanya order yang berjalan yang dapat ditutup (status: "+st+")")
		return
	}
	if len(anyListToAny(o["reports"])) == 0 {
		writeError(w, http.StatusConflict, "belum ada laporan hasil produksi")
		return
	}
	if toFloat(o["pendingQcQty"]) > 0 {
		writeError(w, http.StatusConflict, "masih ada hasil yang menunggu keputusan inspeksi QC")
		return
	}
	qty, done := toFloat(o["qty"]), toFloat(o["goodQty"])+toFloat(o["scrapQty"])
	short := done < qty
	if short && !in.ShortClose {
		writeError(w, http.StatusConflict, fmt.Sprintf("hasil baru %v dari target %v; tutup dengan opsi short-close dan alasan bila produksi memang dihentikan", done, qty))
		return
	}
	if short && in.Note == "" {
		writeError(w, http.StatusBadRequest, "alasan short-close wajib diisi")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "completed"}, {Path: "completedAt", Value: time.Now()}, {Path: "shortClosed", Value: short}, {Path: "closeNote", Value: in.Note},
		{Path: "history", Value: appendHist(o, histEntry(u, name, "close_order", "in_progress", "completed", in.Note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"in_progress"}, ups); writeTxError(w, err, prodNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
