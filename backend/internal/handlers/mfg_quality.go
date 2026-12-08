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

// 5.6 Quality Control.
//
// Spesifikasi (qc_specs): per produk dan titik inspeksi (receiving | in_process | final | shipping) berisi parameter
// (numerik dengan batas min/maks, atau lulus/gagal; boleh ditandai kritis), ukuran sampel, dan batas penolakan.
// Titik "final" bersifat WAJIB untuk hasil produksi: hasil baik yang dilaporkan di production order (5.4) ditahan
// (belum masuk stok) dan otomatis dibuatkan inspeksi.
//
// Inspeksi (qc_inspections): pending -> passed | failed | recheck -> closed
//   - petugas memasukkan hasil ukur per sampel & parameter; sistem membandingkan dengan toleransi.
//   - semua lulus => passed dan otomatis diterima (closed).
//   - parameter kritis gagal, atau persentase gagal > batas penolakan spesifikasi => failed (barang dikarantina).
//   - ada kegagalan di bawah batas penolakan => recheck (periksa lanjutan: tambah/ubah hasil ukur, atau keputusan manajer).
//   - keputusan (Manager/Admin): accept, accept_conditional, rework, scrap, return_supplier (hanya non-produksi).
//     Pada hasil produksi: accept(+bersyarat) => stok masuk; scrap => dicatat sebagai scrap; rework => kembali ke WIP.
//     Pada batch bertracking: gagal => status batch quarantine; accept => batch kembali active.
//   - tindakan korektif (CAPA) dapat ditambahkan dan diselesaikan; seluruh keputusan tercatat di history.

const (
	colQCSpecs       = "qc_specs"
	colQCInspections = "qc_inspections"
)

var (
	qcPoints    = []string{"receiving", "in_process", "final", "shipping"}
	qcDecisions = []string{"accept", "accept_conditional", "rework", "scrap", "return_supplier"}
)

type qcParamIn struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"` // numeric | pass_fail
	Unit     string   `json:"unit"`
	Min      *float64 `json:"min"`
	Max      *float64 `json:"max"`
	Critical bool     `json:"critical"`
}

type qcSpecIn struct {
	ProductID   string      `json:"productId"`
	Point       string      `json:"point"`
	Name        string      `json:"name"`
	SampleMode  string      `json:"sampleMode"` // fixed | percent
	SampleValue float64     `json:"sampleValue"`
	RejectPct   float64     `json:"rejectPct"`
	Notes       string      `json:"notes"`
	Active      *bool       `json:"active"`
	Parameters  []qcParamIn `json:"parameters"`
}

func (in *qcSpecIn) validate() string {
	t := strings.TrimSpace
	in.ProductID, in.Point, in.Name, in.Notes = t(in.ProductID), t(in.Point), t(in.Name), t(in.Notes)
	in.RejectPct = round2(in.RejectPct)
	switch {
	case badID(in.ProductID):
		return "pilih produk"
	case !inStrs(qcPoints, in.Point):
		return "titik inspeksi harus receiving, in_process, final, atau shipping"
	case len(in.Name) < 2 || len(in.Name) > 100:
		return "nama spesifikasi 2-100 karakter"
	case in.SampleMode != "fixed" && in.SampleMode != "percent":
		return "mode sampel harus fixed atau percent"
	case badNumber(in.SampleValue) || in.SampleValue <= 0 || (in.SampleMode == "fixed" && (!isWhole(in.SampleValue) || in.SampleValue > 1000)) || (in.SampleMode == "percent" && in.SampleValue > 100):
		return "ukuran sampel: jumlah bulat 1-1000 (fixed) atau persen 0-100 (percent)"
	case badNumber(in.RejectPct) || in.RejectPct < 0 || in.RejectPct > 100:
		return "batas penolakan 0-100%"
	case len(in.Notes) > 500:
		return "catatan maksimal 500 karakter"
	case len(in.Parameters) == 0 || len(in.Parameters) > 30:
		return "isi 1-30 parameter inspeksi"
	}
	seen := map[string]bool{}
	for i := range in.Parameters {
		p := &in.Parameters[i]
		p.Name, p.Unit = t(p.Name), t(p.Unit)
		n := i + 1
		key := strings.ToLower(p.Name)
		switch {
		case p.Name == "" || len(p.Name) > 60 || seen[key]:
			return fmt.Sprintf("parameter #%d: nama wajib (maks 60 karakter) dan unik", n)
		case p.Type != "numeric" && p.Type != "pass_fail":
			return fmt.Sprintf("parameter #%d: jenis harus numeric atau pass_fail", n)
		case len(p.Unit) > 20:
			return fmt.Sprintf("parameter #%d: satuan maksimal 20 karakter", n)
		}
		seen[key] = true
		if p.Type == "numeric" {
			if p.Min == nil && p.Max == nil {
				return fmt.Sprintf("parameter #%d: isi batas minimum dan/atau maksimum", n)
			}
			for _, v := range []*float64{p.Min, p.Max} {
				if v != nil && (badNumber(*v) || math.Abs(*v) > 1e12) {
					return fmt.Sprintf("parameter #%d: batas tidak valid", n)
				}
			}
			if p.Min != nil && p.Max != nil && *p.Min > *p.Max {
				return fmt.Sprintf("parameter #%d: minimum tidak boleh lebih besar dari maksimum", n)
			}
		}
	}
	return ""
}

func (in *qcSpecIn) doc(pname string) map[string]any {
	ps := make([]any, len(in.Parameters))
	for i, p := range in.Parameters {
		m := map[string]any{"name": p.Name, "type": p.Type, "unit": p.Unit, "critical": p.Critical}
		if p.Type == "numeric" {
			if p.Min != nil {
				m["min"] = *p.Min
			}
			if p.Max != nil {
				m["max"] = *p.Max
			}
		}
		ps[i] = m
	}
	return map[string]any{
		"productId": in.ProductID, "productName": pname, "point": in.Point, "name": in.Name, "sampleMode": in.SampleMode, "sampleValue": in.SampleValue,
		"rejectPct": in.RejectPct, "notes": in.Notes, "parameters": ps,
	}
}

const qcSpecNotFound = "spesifikasi QC tidak ditemukan"

// ListQCSpecs: GET /api/qc/specs
func (h *Handler) ListQCSpecs(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colQCSpecs)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(list, func(i, j int) bool {
		if a, b := strField(list[i], "productName"), strField(list[j], "productName"); a != b {
			return a < b
		}
		return strField(list[i], "point") < strField(list[j], "point")
	})
	writeJSON(w, http.StatusOK, list)
}

func (h *Handler) saveQCSpec(w http.ResponseWriter, r *http.Request, create bool) {
	var in qcSpecIn
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	prods, err := h.idMap(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	p, ok := prods[in.ProductID]
	if !ok {
		writeError(w, http.StatusBadRequest, "produk tidak ditemukan")
		return
	}
	active := in.Active == nil || *in.Active
	selfID := ""
	var ref *firestore.DocumentRef
	var old map[string]any
	if !create {
		var ok bool
		ref, old, ok = h.loadDoc(w, r, colQCSpecs, qcSpecNotFound)
		if !ok {
			return
		}
		selfID = ref.ID
		if in.ProductID != strField(old, "productId") || in.Point != strField(old, "point") {
			writeError(w, http.StatusBadRequest, "produk dan titik inspeksi tidak dapat diubah; buat spesifikasi baru")
			return
		}
	}
	if active {
		others, err := h.docsWhere(r.Context(), colQCSpecs, "productId", in.ProductID)
		if err != nil {
			serverError(w, err)
			return
		}
		for _, o := range others {
			if strField(o, "id") != selfID && strField(o, "point") == in.Point && o["active"] != false {
				writeError(w, http.StatusConflict, "sudah ada spesifikasi aktif ("+strField(o, "name")+") untuk produk dan titik inspeksi ini; nonaktifkan terlebih dahulu")
				return
			}
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	d := in.doc(strField(p, "name"))
	d["active"], d["updatedAt"] = active, time.Now()
	if create {
		d["createdAt"], d["createdBy"], d["createdByName"] = time.Now(), u.UID, name
		d["history"] = []any{histEntry(u, name, "create", "", "active", "")}
		nref := h.FS.Collection(colQCSpecs).NewDoc()
		if _, err := nref.Create(r.Context(), d); err != nil {
			serverError(w, err)
			return
		}
		h.writeDoc(w, r, nref, http.StatusCreated)
		return
	}
	ups := make([]firestore.Update, 0, len(d)+1)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", "", "", ""))})
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CreateQCSpec: POST /api/qc/specs
func (h *Handler) CreateQCSpec(w http.ResponseWriter, r *http.Request) { h.saveQCSpec(w, r, true) }

// UpdateQCSpec: PUT /api/qc/specs/{id}
func (h *Handler) UpdateQCSpec(w http.ResponseWriter, r *http.Request) { h.saveQCSpec(w, r, false) }

// DeleteQCSpec: DELETE /api/qc/specs/{id} — ditolak bila sudah dipakai inspeksi (nonaktifkan saja).
func (h *Handler) DeleteQCSpec(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colQCSpecs, qcSpecNotFound)
	if !ok {
		return
	}
	used, err := h.docsWhere(r.Context(), colQCInspections, "specId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(used) > 0 {
		writeError(w, http.StatusConflict, "spesifikasi sudah dipakai inspeksi; nonaktifkan saja")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// activeQCSpec: spesifikasi aktif untuk produk dan titik inspeksi (nil bila tidak ada).
func (h *Handler) activeQCSpec(ctx context.Context, pid, point string) (map[string]any, error) {
	list, err := h.docsWhere(ctx, colQCSpecs, "productId", pid)
	if err != nil {
		return nil, err
	}
	for _, s := range list {
		if strField(s, "point") == point && s["active"] != false {
			return s, nil
		}
	}
	return nil, nil
}

// qcOutputRequirement: apakah hasil produksi produk ini wajib inspeksi final (dipakai production order, 5.4).
func (h *Handler) qcOutputRequirement(ctx context.Context, productID string) (string, bool, error) {
	s, err := h.activeQCSpec(ctx, productID, "final")
	if err != nil || s == nil {
		return "", false, err
	}
	return strField(s, "id"), true, nil
}

func qcSampleSize(spec map[string]any, qty float64) int {
	v := toFloat(spec["sampleValue"])
	n := 1
	if strField(spec, "sampleMode") == "percent" {
		n = int(math.Ceil(qty * v / 100))
	} else {
		n = int(v)
	}
	if n > int(qty) {
		n = int(qty)
	}
	if n < 1 {
		n = 1
	}
	return n
}

// newInspection membuat dokumen inspeksi bernomor dari spesifikasi dan sumber.
func (h *Handler) newInspection(ctx context.Context, u *middleware.User, name string, spec map[string]any, origin map[string]any, qty float64) (*firestore.DocumentRef, string, error) {
	now := time.Now()
	d := map[string]any{
		"specId": strField(spec, "id"), "specName": strField(spec, "name"), "point": strField(spec, "point"),
		"productId": strField(spec, "productId"), "productName": strField(spec, "productName"),
		"parameters": spec["parameters"], "rejectPct": toFloat(spec["rejectPct"]), "qty": int64(qty), "sampleSize": int64(qcSampleSize(spec, qty)),
		"measurements": []any{}, "totalMeasured": int64(0), "failedCount": int64(0), "criticalFailed": int64(0), "failRate": 0.0,
		"result": "", "status": "pending", "decision": "", "quarantine": false, "capa": []any{},
		"date": ymd(todayWIB()), "history": []any{histEntry(u, name, "create", "", "pending", "")},
		"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name,
	}
	for k, v := range origin {
		d[k] = v
	}
	period := todayWIB().Format("200601")
	ref, num, err := h.createNumbered(ctx, colQCInspections, "qci_"+period, "QCI", period, "inspectionNumber", d)
	return ref, num, err
}

// createOutputInspection membuat inspeksi final otomatis untuk laporan hasil produksi (5.4).
func (h *Handler) createOutputInspection(ctx context.Context, u *middleware.User, name string, o map[string]any, repNo int, qty float64) (string, error) {
	spec, err := h.activeQCSpec(ctx, strField(o, "productId"), "final")
	if err != nil {
		return "", err
	}
	if spec == nil {
		return "", uerr(http.StatusConflict, "spesifikasi inspeksi final tidak ditemukan")
	}
	lot := ""
	if reps := anyList(o["reports"]); repNo >= 1 && repNo <= len(reps) {
		lot = strField(reps[repNo-1], "lotNo")
	}
	_, num, err := h.newInspection(ctx, u, name, spec, map[string]any{
		"refType": "production", "refId": strField(o, "id"), "refNumber": strField(o, "orderNumber"), "reportNo": int64(repNo), "lotNo": lot,
		"warehouseId": strField(o, "warehouseId"),
	}, qty)
	return num, err
}

const qcInspNotFound = "inspeksi tidak ditemukan"

// ListInspections: GET /api/qc/inspections?status=&point=
func (h *Handler) ListInspections(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colQCInspections)
	if err != nil {
		serverError(w, err)
		return
	}
	q := r.URL.Query()
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		if s := q.Get("status"); s != "" && strField(d, "status") != s {
			continue
		}
		if p := q.Get("point"); p != "" && strField(d, "point") != p {
			continue
		}
		slim := make(map[string]any, len(d))
		for k, v := range d {
			if k != "measurements" && k != "history" && k != "parameters" {
				slim[k] = v
			}
		}
		out = append(out, slim)
	}
	sortByTimeDesc(out, "createdAt")
	writeJSON(w, http.StatusOK, out)
}

// GetInspection: GET /api/qc/inspections/{id}
func (h *Handler) GetInspection(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colQCInspections, qcInspNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateInspection: POST /api/qc/inspections — inspeksi manual (penerimaan, in-process, pre-shipment).
func (h *Handler) CreateInspection(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SpecID      string  `json:"specId"`
		RefType     string  `json:"refType"` // gr | so | production | manual
		RefNumber   string  `json:"refNumber"`
		RefID       string  `json:"refId"`
		LotNo       string  `json:"lotNo"`
		WarehouseID string  `json:"warehouseId"`
		Qty         float64 `json:"qty"`
		Note        string  `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.SpecID, in.RefType, in.RefNumber, in.RefID, in.LotNo, in.WarehouseID, in.Note = t(in.SpecID), t(in.RefType), t(in.RefNumber), t(in.RefID), t(in.LotNo), t(in.WarehouseID), t(in.Note)
	switch {
	case badID(in.SpecID):
		return400(w, "pilih spesifikasi inspeksi")
		return
	case !inStrs([]string{"gr", "so", "production", "manual"}, in.RefType):
		return400(w, "jenis dokumen sumber tidak valid")
		return
	case in.RefNumber == "" || len(in.RefNumber) > 60:
		return400(w, "nomor dokumen sumber wajib diisi (maks 60 karakter)")
		return
	case !isWhole(in.Qty) || in.Qty <= 0 || in.Qty > 10_000_000:
		return400(w, "jumlah yang diperiksa harus bilangan bulat lebih dari 0")
		return
	case len(in.LotNo) > 60 || len(in.Note) > 300:
		return400(w, "batch maks 60 dan catatan maks 300 karakter")
		return
	}
	snap, err := h.FS.Collection(colQCSpecs).Doc(in.SpecID).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			return400(w, "spesifikasi tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	spec := snap.Data()
	spec["id"] = snap.Ref.ID
	if spec["active"] == false {
		return400(w, "spesifikasi tidak aktif")
		return
	}
	if strField(spec, "point") == "final" && in.RefType == "production" {
		return400(w, "inspeksi final hasil produksi dibuat otomatis dari laporan hasil production order")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref, _, err := h.newInspection(r.Context(), u, name, spec, map[string]any{
		"refType": in.RefType, "refId": in.RefID, "refNumber": in.RefNumber, "lotNo": in.LotNo, "warehouseId": in.WarehouseID, "reportNo": int64(0), "note": in.Note,
	}, in.Qty)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

type qcMeasureIn struct {
	SampleNo int      `json:"sampleNo"`
	Param    string   `json:"param"`
	Value    *float64 `json:"value"`
	Pass     *bool    `json:"pass"`
}

func qcEvaluate(params, meas []map[string]any, sampleSize int) (total, failed, crit int, complete bool) {
	critical := map[string]bool{}
	for _, p := range params {
		critical[strField(p, "name")] = p["critical"] == true
	}
	for _, m := range meas {
		total++
		if m["pass"] != true {
			failed++
			if critical[strField(m, "param")] {
				crit++
			}
		}
	}
	complete = total >= sampleSize*len(params)
	return
}

func qcResultOf(total, failed, crit int, complete bool, rejectPct float64) string {
	if !complete {
		return ""
	}
	if crit > 0 {
		return "failed"
	}
	if failed == 0 {
		return "passed"
	}
	if float64(failed)/float64(total)*100 > rejectPct {
		return "failed"
	}
	return "recheck"
}

// quarantineLot menahan batch yang gagal inspeksi (bila batch terdaftar). Mengembalikan true bila batch ditandai.
func (h *Handler) setLotQC(ctx context.Context, u *middleware.User, name, pid, lot, to, note string) (bool, error) {
	if pid == "" || lot == "" {
		return false, nil
	}
	ref := h.FS.Collection(colLots).Doc(lotDocID(pid, lot))
	snap, err := ref.Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return false, nil
		}
		return false, err
	}
	d := snap.Data()
	cur := strField(d, "status")
	if cur == to || cur == "recalled" {
		return cur == to, nil
	}
	_, err = ref.Update(ctx, []firestore.Update{
		{Path: "status", Value: to}, {Path: "statusNote", Value: note}, {Path: "statusChangedAt", Value: time.Now()},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "lot_status", cur, to, note))},
	})
	return err == nil, err
}

// applyOrigin menerapkan keputusan pada dokumen asal inspeksi.
func (h *Handler) applyOrigin(ctx context.Context, u *middleware.User, name string, insp map[string]any, decision, note string) error {
	if strField(insp, "refType") == "production" && toInt(insp["reportNo"]) > 0 {
		if decision == "return_supplier" {
			return uerr(http.StatusBadRequest, "keputusan retur pemasok tidak berlaku untuk hasil produksi")
		}
		return h.applyQCDecision(ctx, u, name, strField(insp, "refId"), int(toInt(insp["reportNo"])), decision, note)
	}
	if decision == "accept" || decision == "accept_conditional" {
		_, err := h.setLotQC(ctx, u, name, strField(insp, "productId"), strField(insp, "lotNo"), "active", "lulus inspeksi "+strField(insp, "inspectionNumber"))
		return err
	}
	return nil
}

// RecordInspectionResults: POST /api/qc/inspections/{id}/results {measurements:[{sampleNo,param,value|pass}], note}
func (h *Handler) RecordInspectionResults(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Measurements []qcMeasureIn `json:"measurements"`
		Note         string        `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	ref, d, ok := h.loadDoc(w, r, colQCInspections, qcInspNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	st := strField(d, "status")
	if st != "pending" && st != "recheck" {
		writeError(w, http.StatusConflict, "hasil ukur hanya dapat dimasukkan saat inspeksi pending/recheck (status: "+st+")")
		return
	}
	if len(in.Measurements) == 0 || len(in.Measurements) > 2000 || len(in.Note) > 300 {
		writeError(w, http.StatusBadRequest, "isi 1-2000 hasil ukur; catatan maks 300 karakter")
		return
	}
	params := anyList(d["parameters"])
	pidx := map[string]map[string]any{}
	for _, p := range params {
		pidx[strField(p, "name")] = p
	}
	size := int(toInt(d["sampleSize"]))
	cur := anyList(d["measurements"])
	key := func(n int, p string) string { return strconv.Itoa(n) + "|" + p }
	pos := map[string]int{}
	for i, m := range cur {
		pos[key(int(toInt(m["sampleNo"])), strField(m, "param"))] = i
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	for i, m := range in.Measurements {
		p := pidx[strings.TrimSpace(m.Param)]
		n := i + 1
		if p == nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("hasil #%d: parameter \"%s\" tidak ada pada spesifikasi", n, m.Param))
			return
		}
		if m.SampleNo < 1 || m.SampleNo > size {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("hasil #%d: nomor sampel harus 1-%d", n, size))
			return
		}
		row := map[string]any{"sampleNo": int64(m.SampleNo), "param": strField(p, "name"), "at": time.Now(), "by": name}
		if strField(p, "type") == "numeric" {
			if m.Value == nil || badNumber(*m.Value) || math.Abs(*m.Value) > 1e12 {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("hasil #%d: nilai ukur %s wajib berupa angka", n, m.Param))
				return
			}
			pass := true
			if mn, has := p["min"]; has && *m.Value < toFloat(mn) {
				pass = false
			}
			if mx, has := p["max"]; has && *m.Value > toFloat(mx) {
				pass = false
			}
			row["value"], row["pass"] = *m.Value, pass
		} else {
			if m.Pass == nil {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("hasil #%d: %s wajib diisi lulus/gagal", n, m.Param))
				return
			}
			row["pass"], row["value"] = *m.Pass, nil
		}
		k := key(m.SampleNo, strField(p, "name"))
		if idx, exists := pos[k]; exists {
			cur[idx] = row
		} else {
			pos[k] = len(cur)
			cur = append(cur, row)
		}
	}
	total, failed, crit, complete := qcEvaluate(params, cur, size)
	result := qcResultOf(total, failed, crit, complete, toFloat(d["rejectPct"]))
	rate := 0.0
	if total > 0 {
		rate = math.Round(float64(failed)/float64(total)*1000) / 10
	}
	ups := []firestore.Update{
		{Path: "measurements", Value: toAnyList(cur)}, {Path: "totalMeasured", Value: int64(total)}, {Path: "failedCount", Value: int64(failed)},
		{Path: "criticalFailed", Value: int64(crit)}, {Path: "failRate", Value: rate}, {Path: "result", Value: result},
		{Path: "inspectorName", Value: name}, {Path: "updatedAt", Value: time.Now()},
	}
	newStatus := st
	note := fmt.Sprintf("%d/%d hasil terisi, gagal %d", total, size*len(params), failed)
	if in.Note != "" {
		note += " — " + in.Note
	}
	switch result {
	case "passed", "failed", "recheck":
		newStatus = result
	}
	if result == "failed" || result == "recheck" {
		q, err := h.setLotQC(r.Context(), u, name, strField(d, "productId"), strField(d, "lotNo"), "quarantine", "inspeksi "+strField(d, "inspectionNumber")+" "+result)
		if err != nil {
			serverError(w, err)
			return
		}
		ups = append(ups, firestore.Update{Path: "quarantine", Value: true}, firestore.Update{Path: "quarantineLot", Value: q})
	}
	ups = append(ups, firestore.Update{Path: "status", Value: newStatus},
		firestore.Update{Path: "history", Value: appendHist(d, histEntry(u, name, "results", st, newStatus, note))})
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, qcInspNotFound) {
		return
	}
	if result == "passed" { // lulus => otomatis diterima
		d["inspectionNumber"] = strField(d, "inspectionNumber")
		if err := h.closeInspection(r.Context(), u, name, ref, d, "accept", "lulus otomatis", true); err != nil {
			writeTxError(w, err, qcInspNotFound)
			return
		}
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// closeInspection menerapkan keputusan ke dokumen asal lalu menutup inspeksi.
func (h *Handler) closeInspection(ctx context.Context, u *middleware.User, name string, ref *firestore.DocumentRef, insp map[string]any, decision, note string, auto bool) error {
	if err := h.applyOrigin(ctx, u, name, insp, decision, note); err != nil {
		return err
	}
	fresh, err := ref.Get(ctx)
	if err != nil {
		return err
	}
	cur := fresh.Data()
	from := strField(cur, "status")
	by := name
	if auto {
		by = "sistem"
	}
	_, err = ref.Update(ctx, []firestore.Update{
		{Path: "status", Value: "closed"}, {Path: "decision", Value: decision}, {Path: "decisionNote", Value: note}, {Path: "decidedByName", Value: by}, {Path: "decidedAt", Value: time.Now()},
		{Path: "history", Value: appendHist(cur, histEntry(u, name, "decision", from, "closed", decision+": "+note))},
		{Path: "updatedAt", Value: time.Now()},
	})
	return err
}

// DecideInspection: POST /api/qc/inspections/{id}/decide {decision, note} (Manager/Admin)
func (h *Handler) DecideInspection(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Decision, in.Note = strings.TrimSpace(in.Decision), strings.TrimSpace(in.Note)
	if !inStrs(qcDecisions, in.Decision) || in.Note == "" || len(in.Note) > 300 {
		writeError(w, http.StatusBadRequest, "keputusan tidak valid atau alasan kosong (maks 300 karakter)")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colQCInspections, qcInspNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	st := strField(d, "status")
	if st != "failed" && st != "recheck" && !(st == "passed" && in.Decision == "accept") {
		writeError(w, http.StatusConflict, "inspeksi berstatus \""+st+"\" tidak dapat diputuskan")
		return
	}
	if st == "failed" && in.Decision == "accept" && toInt(d["criticalFailed"]) > 0 {
		writeError(w, http.StatusConflict, "parameter kritis gagal; gunakan terima bersyarat, rework, scrap, atau retur")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if err := h.closeInspection(r.Context(), u, name, ref, d, in.Decision, in.Note, false); writeTxError(w, err, qcInspNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelInspection: POST /api/qc/inspections/{id}/cancel {note} — hanya inspeksi manual yang masih pending.
func (h *Handler) CancelInspection(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colQCInspections, qcInspNotFound)
	if !ok {
		return
	}
	if strField(d, "status") != "pending" || toInt(d["reportNo"]) > 0 {
		writeError(w, http.StatusConflict, "hanya inspeksi manual berstatus pending yang dapat dibatalkan")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "cancelled"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "cancel", "pending", "cancelled", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"pending"}, ups); writeTxError(w, err, qcInspNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// AddCAPA: POST /api/qc/inspections/{id}/capa {action, owner, dueDate}
func (h *Handler) AddCAPA(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action  string `json:"action"`
		Owner   string `json:"owner"`
		DueDate string `json:"dueDate"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Action, in.Owner, in.DueDate = strings.TrimSpace(in.Action), strings.TrimSpace(in.Owner), strings.TrimSpace(in.DueDate)
	if in.Action == "" || len(in.Action) > 300 || len(in.Owner) > 80 || in.DueDate == "" || !okDate(in.DueDate) {
		writeError(w, http.StatusBadRequest, "tindakan wajib (maks 300), penanggung jawab maks 80, dan tenggat YYYY-MM-DD wajib")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colQCInspections, qcInspNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); st == "pending" || st == "cancelled" {
		writeError(w, http.StatusConflict, "tindakan korektif ditambahkan setelah ada hasil inspeksi")
		return
	}
	capa := anyListToAny(d["capa"])
	if len(capa) >= 30 {
		writeError(w, http.StatusConflict, "maksimal 30 tindakan korektif per inspeksi")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	entry := map[string]any{"no": int64(len(capa) + 1), "action": in.Action, "owner": in.Owner, "dueDate": in.DueDate, "status": "open", "createdAt": time.Now(), "createdByName": name}
	ups := []firestore.Update{
		{Path: "capa", Value: append(capa, entry)},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "capa_add", strField(d, "status"), strField(d, "status"), in.Action))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CompleteCAPA: POST /api/qc/inspections/{id}/capa/{no}/complete {note}
func (h *Handler) CompleteCAPA(w http.ResponseWriter, r *http.Request) {
	no, err := strconv.Atoi(r.PathValue("no"))
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colQCInspections, qcInspNotFound)
	if !ok {
		return
	}
	capa := anyListToAny(d["capa"])
	if err != nil || no < 1 || no > len(capa) {
		writeError(w, http.StatusNotFound, "tindakan korektif tidak ditemukan")
		return
	}
	c, _ := capa[no-1].(map[string]any)
	if c == nil || strField(c, "status") != "open" {
		writeError(w, http.StatusConflict, "tindakan korektif sudah selesai")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	c["status"], c["doneNote"], c["doneAt"], c["doneByName"] = "done", note, time.Now(), name
	capa[no-1] = c
	ups := []firestore.Update{
		{Path: "capa", Value: capa},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "capa_done", strField(d, "status"), strField(d, "status"), fmt.Sprintf("#%d %s", no, note)))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// QCDefectReport: GET /api/qc/reports/defects?from=&to= — laporan defect & tindakan korektif.
func (h *Handler) QCDefectReport(w http.ResponseWriter, r *http.Request) {
	today := ymd(todayWIB())
	from, to, msg := dateRange(r.URL.Query(), addDays(today, -29), today)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	list, err := h.listDocs(r.Context(), colQCInspections)
	if err != nil {
		serverError(w, err)
		return
	}
	type prodAgg struct{ total, passed, failed, recheck, defects, measured int }
	byProd := map[string]*prodAgg{}
	prodName := map[string]string{}
	byParam := map[string]int{}
	byDecision := map[string]int{}
	byPoint := map[string]int{}
	summary := map[string]int{}
	openCapa := 0
	overdue := []any{}
	for _, d := range list {
		st := strField(d, "status")
		if st == "cancelled" {
			continue
		}
		if dt := strField(d, "date"); dt < from || dt > to {
			continue
		}
		pid := strField(d, "productId")
		a := byProd[pid]
		if a == nil {
			a = &prodAgg{}
			byProd[pid] = a
			prodName[pid] = strField(d, "productName")
		}
		a.total++
		summary["total"]++
		byPoint[strField(d, "point")]++
		res := strField(d, "result")
		switch {
		case res == "passed":
			a.passed++
			summary["passed"]++
		case res == "failed":
			a.failed++
			summary["failed"]++
		case res == "recheck":
			a.recheck++
			summary["recheck"]++
		default:
			summary["pending"]++
		}
		a.defects += int(toInt(d["failedCount"]))
		a.measured += int(toInt(d["totalMeasured"]))
		for _, m := range anyList(d["measurements"]) {
			if m["pass"] != true {
				byParam[strField(d, "productName")+" · "+strField(m, "param")]++
			}
		}
		if dc := strField(d, "decision"); dc != "" {
			byDecision[dc]++
		}
		for _, c := range anyList(d["capa"]) {
			if strField(c, "status") == "open" {
				openCapa++
				if strField(c, "dueDate") < today {
					overdue = append(overdue, map[string]any{"inspection": strField(d, "inspectionNumber"), "product": strField(d, "productName"), "action": strField(c, "action"), "owner": strField(c, "owner"), "dueDate": strField(c, "dueDate")})
				}
			}
		}
	}
	prods := []map[string]any{}
	for pid, a := range byProd {
		rate := 0.0
		if a.measured > 0 {
			rate = math.Round(float64(a.defects)/float64(a.measured)*1000) / 10
		}
		prods = append(prods, map[string]any{"productId": pid, "productName": prodName[pid], "total": a.total, "passed": a.passed, "failed": a.failed, "recheck": a.recheck, "defects": a.defects, "defectRate": rate})
	}
	sort.Slice(prods, func(i, j int) bool { return toInt(prods[i]["failed"]) > toInt(prods[j]["failed"]) })
	type kv struct {
		K string
		V int
	}
	var pr []kv
	for k, v := range byParam {
		pr = append(pr, kv{k, v})
	}
	sort.Slice(pr, func(i, j int) bool { return pr[i].V > pr[j].V })
	params := []any{}
	for i, p := range pr {
		if i >= 15 {
			break
		}
		params = append(params, map[string]any{"param": p.K, "failures": p.V})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "summary": summary, "byProduct": prods, "byParameter": params, "byDecision": byDecision, "byPoint": byPoint,
		"openCapa": openCapa, "overdueCapa": overdue,
	})
}
