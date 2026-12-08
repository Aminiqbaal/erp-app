package handlers

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 5.1 Bill of Materials (BOM).
//
// status : draft -> pending_approval -> approved | rejected | revision ; approved -> superseded | obsolete
// state  : status turunan untuk tampilan — active | scheduled | expired (khusus dokumen approved, menurut tanggal berlaku).
// Versioning: setiap produk punya nomor versi berurutan (counter atomik). Perubahan pada BOM yang sudah disetujui
// hanya lewat "versi baru" (salinan draft + alasan perubahan) yang harus disetujui; saat disetujui, versi sebelumnya
// otomatis berakhir sehari sebelum tanggal berlaku versi baru. Production order memakai BOM yang berlaku (activeBOMOf).
// Struktur: baris dengan parentLine = 0 adalah komponen langsung produk; parentLine > 0 membentuk sub-rakitan di dalam BOM
// (maks 5 tingkat). Komponen "daun" yang punya BOM aktif sendiri ikut diledakkan (multi-level) pada explode.

const colBOMs = "boms"

var bomOpenStatuses = []string{"draft", "pending_approval", "revision"}

type bomLineIn struct {
	LineNo     int     `json:"lineNo"`
	ParentLine int     `json:"parentLine"`
	ProductID  string  `json:"productId"`
	Qty        float64 `json:"qty"`
	UoM        string  `json:"uom"`
	ScrapPct   float64 `json:"scrapPct"`
	Note       string  `json:"note"`
	level      int
}

type bomInput struct {
	ProductID     string      `json:"productId"`
	BaseQty       float64     `json:"baseQty"`
	UoM           string      `json:"uom"`
	EffectiveFrom string      `json:"effectiveFrom"`
	Description   string      `json:"description"`
	ChangeReason  string      `json:"changeReason"`
	Items         []bomLineIn `json:"items"`
}

func (in *bomInput) validate() string {
	t := strings.TrimSpace
	in.ProductID, in.UoM, in.EffectiveFrom, in.Description, in.ChangeReason = t(in.ProductID), t(in.UoM), t(in.EffectiveFrom), t(in.Description), t(in.ChangeReason)
	in.BaseQty = round4(in.BaseQty)
	switch {
	case badID(in.ProductID):
		return "pilih produk yang akan dibuatkan BOM"
	case !validQty4(in.BaseQty):
		return "jumlah dasar produksi harus lebih dari 0"
	case !validUoM(in.UoM):
		return "satuan produk jadi wajib diisi (maks 20 karakter)"
	case in.EffectiveFrom == "" || !okDate(in.EffectiveFrom):
		return "tanggal berlaku wajib diisi (YYYY-MM-DD)"
	case len(in.Description) > 300 || len(in.ChangeReason) > 300:
		return "deskripsi dan alasan perubahan maksimal 300 karakter"
	case len(in.Items) == 0 || len(in.Items) > 200:
		return "isi 1-200 baris komponen"
	}
	lines := map[int]*bomLineIn{}
	seen := map[string]bool{}
	for i := range in.Items {
		it := &in.Items[i]
		it.ProductID, it.UoM, it.Note = t(it.ProductID), t(it.UoM), t(it.Note)
		it.Qty, it.ScrapPct = round4(it.Qty), round2(it.ScrapPct)
		n := i + 1
		switch {
		case it.LineNo <= 0 || it.LineNo > 9999:
			return fmt.Sprintf("baris #%d: nomor baris tidak valid", n)
		case lines[it.LineNo] != nil:
			return fmt.Sprintf("baris #%d: nomor baris %d terduplikasi", n, it.LineNo)
		case badID(it.ProductID):
			return fmt.Sprintf("baris #%d: pilih material/komponen", n)
		case it.ProductID == in.ProductID:
			return fmt.Sprintf("baris #%d: komponen tidak boleh sama dengan produk yang dibuat", n)
		case !validQty4(it.Qty):
			return fmt.Sprintf("baris #%d: kuantitas harus lebih dari 0", n)
		case badNumber(it.ScrapPct) || it.ScrapPct < 0 || it.ScrapPct > 100:
			return fmt.Sprintf("baris #%d: scrap harus 0-100%%", n)
		case !validUoM(it.UoM):
			return fmt.Sprintf("baris #%d: satuan wajib diisi (maks 20 karakter)", n)
		case len(it.Note) > 200:
			return fmt.Sprintf("baris #%d: catatan maksimal 200 karakter", n)
		}
		key := strconv.Itoa(it.ParentLine) + "|" + it.ProductID
		if seen[key] {
			return fmt.Sprintf("baris #%d: material yang sama sudah ada pada induk yang sama (gabungkan kuantitasnya)", n)
		}
		seen[key] = true
		lines[it.LineNo] = it
	}
	for i := range in.Items {
		it := &in.Items[i]
		depth, p := 1, it.ParentLine
		for p != 0 {
			par := lines[p]
			if par == nil {
				return fmt.Sprintf("baris #%d: induk (baris %d) tidak ditemukan", i+1, p)
			}
			depth++
			if depth > 5 {
				return fmt.Sprintf("baris #%d: struktur maksimal 5 tingkat dan tidak boleh melingkar", i+1)
			}
			p = par.ParentLine
		}
		it.level = depth
	}
	return ""
}

// bomState: status turunan dokumen approved menurut tanggal berlaku.
func bomState(d map[string]any, today string) string {
	st := strField(d, "status")
	if st != "approved" {
		return st
	}
	from, to := strField(d, "effectiveFrom"), strField(d, "effectiveTo")
	switch {
	case from > today:
		return "scheduled"
	case to != "" && to < today:
		return "expired"
	}
	return "active"
}

// activeBOMOf: BOM approved yang berlaku pada tanggal tertentu (versi tertinggi) dari daftar BOM.
func activeBOMOf(boms []map[string]any, pid, date string) map[string]any {
	var best map[string]any
	for _, b := range boms {
		if strField(b, "productId") != pid || strField(b, "status") != "approved" {
			continue
		}
		from, to := strField(b, "effectiveFrom"), strField(b, "effectiveTo")
		if from > date || (to != "" && to < date) {
			continue
		}
		if best == nil || toInt(b["version"]) > toInt(best["version"]) {
			best = b
		}
	}
	return best
}

// activeBOM: BOM yang berlaku untuk produk pada tanggal (dipakai modul MRP/perencanaan/production order).
func (h *Handler) activeBOM(ctx context.Context, pid, date string) (map[string]any, error) {
	list, err := h.docsWhere(ctx, colBOMs, "productId", pid)
	if err != nil {
		return nil, err
	}
	return activeBOMOf(list, pid, date), nil
}

// bomCycle: true bila salah satu komponen (secara rekursif lewat BOM lain) memakai produk target.
func bomCycle(target string, comps []string, byProd map[string][]map[string]any) bool {
	visited := map[string]bool{}
	var dfs func(pid string, depth int) bool
	dfs = func(pid string, depth int) bool {
		if pid == target {
			return true
		}
		if visited[pid] || depth > 12 {
			return false
		}
		visited[pid] = true
		for _, b := range byProd[pid] {
			for _, it := range anyList(b["items"]) {
				if dfs(strField(it, "productId"), depth+1) {
					return true
				}
			}
		}
		return false
	}
	for _, c := range comps {
		if dfs(c, 0) {
			return true
		}
	}
	return false
}

// bomsByProduct: BOM yang ikut dihitung untuk deteksi referensi melingkar (disetujui / menunggu persetujuan).
func (h *Handler) bomsByProduct(ctx context.Context, excludeID string) (map[string][]map[string]any, error) {
	list, err := h.listDocs(ctx, colBOMs)
	if err != nil {
		return nil, err
	}
	out := map[string][]map[string]any{}
	for _, b := range list {
		st := strField(b, "status")
		if strField(b, "id") == excludeID || (st != "approved" && st != "pending_approval") {
			continue
		}
		pid := strField(b, "productId")
		out[pid] = append(out[pid], b)
	}
	return out, nil
}

// buildBOM memvalidasi master material/satuan & referensi melingkar, lalu menyusun field dokumen.
func (h *Handler) buildBOM(ctx context.Context, in *bomInput, selfID string) (map[string]any, string, error) {
	prods, err := h.idMap(ctx, "products")
	if err != nil {
		return nil, "", err
	}
	prod, ok := prods[in.ProductID]
	if !ok {
		return nil, "produk tidak ditemukan", nil
	}
	if u := productUnit(prod); u != "" && !strings.EqualFold(u, in.UoM) {
		return nil, fmt.Sprintf("satuan produk jadi harus %q sesuai master produk", u), nil
	}
	items := make([]any, 0, len(in.Items))
	ids := make([]string, 0, len(in.Items))
	for i, it := range in.Items {
		p, ok := prods[it.ProductID]
		if !ok {
			return nil, fmt.Sprintf("baris #%d: material tidak ditemukan", i+1), nil
		}
		if u := productUnit(p); u != "" && !strings.EqualFold(u, it.UoM) {
			return nil, fmt.Sprintf("baris #%d: satuan %q tidak sesuai satuan master material (%q)", i+1, it.UoM, u), nil
		}
		ids = append(ids, it.ProductID)
		items = append(items, map[string]any{
			"lineNo": int64(it.LineNo), "parentLine": int64(it.ParentLine), "level": int64(it.level),
			"productId": it.ProductID, "name": strField(p, "name"), "sku": strField(p, "sku"), "productType": strField(p, "productType"),
			"qty": it.Qty, "uom": it.UoM, "scrapPct": it.ScrapPct, "note": it.Note,
		})
	}
	by, err := h.bomsByProduct(ctx, selfID)
	if err != nil {
		return nil, "", err
	}
	if bomCycle(in.ProductID, ids, by) {
		return nil, "terdeteksi referensi melingkar: salah satu komponen ternyata memakai produk ini pada BOM lain", nil
	}
	return map[string]any{
		"productId": in.ProductID, "productName": strField(prod, "name"), "productSku": strField(prod, "sku"),
		"baseQty": in.BaseQty, "uom": in.UoM, "effectiveFrom": in.EffectiveFrom, "description": in.Description,
		"changeReason": in.ChangeReason, "items": items, "itemCount": int64(len(items)),
	}, "", nil
}

// createBOMDoc membuat dokumen dengan nomor BOM global (BOM-0001) dan nomor versi per produk, secara atomik.
func (h *Handler) createBOMDoc(ctx context.Context, pid string, data map[string]any) (*firestore.DocumentRef, error) {
	numRef := h.FS.Collection("counters").Doc("bom")
	verRef := h.FS.Collection("counters").Doc("bomver_" + pid)
	ref := h.FS.Collection(colBOMs).NewDoc()
	err := h.FS.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		n, err := peekCounter(tx, numRef)
		if err != nil {
			return err
		}
		v, err := peekCounter(tx, verRef)
		if err != nil {
			return err
		}
		if err := tx.Set(numRef, map[string]any{"last": n}); err != nil {
			return err
		}
		if err := tx.Set(verRef, map[string]any{"last": v}); err != nil {
			return err
		}
		d := make(map[string]any, len(data)+3)
		for k, x := range data {
			d[k] = x
		}
		d["bomNumber"], d["version"], d["versionLabel"] = fmt.Sprintf("BOM-%04d", n), v, "V"+strconv.FormatInt(v, 10)
		return tx.Create(ref, d)
	})
	return ref, err
}

func (h *Handler) bomView(d map[string]any) map[string]any {
	d["state"] = bomState(d, ymd(todayWIB()))
	return d
}

const bomNotFound = "BOM tidak ditemukan"

// ListBOMs: GET /api/boms?productId=
func (h *Handler) ListBOMs(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colBOMs)
	if err != nil {
		serverError(w, err)
		return
	}
	pid := r.URL.Query().Get("productId")
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		if pid != "" && strField(d, "productId") != pid {
			continue
		}
		out = append(out, h.bomView(d))
	}
	sortByTimeDesc(out, "createdAt")
	writeJSON(w, http.StatusOK, out)
}

// GetBOM: GET /api/boms/{id}
func (h *Handler) GetBOM(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colBOMs, bomNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, h.bomView(d))
}

// ActiveBOMHandler: GET /api/boms/active?productId=&date=
func (h *Handler) ActiveBOMHandler(w http.ResponseWriter, r *http.Request) {
	pid := strings.TrimSpace(r.URL.Query().Get("productId"))
	date := strings.TrimSpace(r.URL.Query().Get("date"))
	if date == "" {
		date = ymd(todayWIB())
	}
	if badID(pid) || !okDate(date) {
		writeError(w, http.StatusBadRequest, "productId dan tanggal (YYYY-MM-DD) wajib valid")
		return
	}
	b, err := h.activeBOM(r.Context(), pid, date)
	if err != nil {
		serverError(w, err)
		return
	}
	if b == nil {
		writeError(w, http.StatusNotFound, "tidak ada BOM yang berlaku untuk produk ini pada tanggal tersebut")
		return
	}
	writeJSON(w, http.StatusOK, h.bomView(b))
}

// CreateBOM: POST /api/boms — draft versi pertama untuk sebuah produk.
func (h *Handler) CreateBOM(w http.ResponseWriter, r *http.Request) {
	var in bomInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	existing, err := h.docsWhere(r.Context(), colBOMs, "productId", in.ProductID)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(existing) > 0 {
		writeError(w, http.StatusConflict, "produk ini sudah memiliki BOM; perubahan dilakukan lewat \"Buat versi baru\" agar tercatat dalam kontrol perubahan")
		return
	}
	d, msg, err := h.buildBOM(r.Context(), &in, "")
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
	d["status"], d["effectiveTo"], d["previousVersionId"] = "draft", "", ""
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, err := h.createBOMDoc(r.Context(), in.ProductID, d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateBOM: PUT /api/boms/{id} — hanya draft/revision.
func (h *Handler) UpdateBOM(w http.ResponseWriter, r *http.Request) {
	var in bomInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colBOMs, bomNotFound)
	if !ok {
		return
	}
	st := strField(old, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "BOM berstatus \""+st+"\" tidak dapat diubah; gunakan \"Buat versi baru\"")
		return
	}
	if in.ProductID != strField(old, "productId") {
		writeError(w, http.StatusBadRequest, "produk pada BOM tidak dapat diubah")
		return
	}
	if prev := strField(old, "previousVersionId"); prev != "" {
		if ps, err := h.FS.Collection(colBOMs).Doc(prev).Get(r.Context()); err == nil && in.EffectiveFrom <= strField(ps.Data(), "effectiveFrom") {
			writeError(w, http.StatusBadRequest, "tanggal berlaku harus setelah tanggal berlaku versi sebelumnya ("+strField(ps.Data(), "effectiveFrom")+")")
			return
		}
	}
	d, msg, err := h.buildBOM(r.Context(), &in, ref.ID)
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
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, bomNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteBOM: DELETE /api/boms/{id} — draft/revision/rejected.
func (h *Handler) DeleteBOM(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colBOMs, bomNotFound)
	if !ok {
		return
	}
	if st := strField(d, "status"); !inStrs([]string{"draft", "revision", "rejected"}, st) {
		writeError(w, http.StatusConflict, "BOM berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SubmitBOM: POST /api/boms/{id}/submit — validasi ulang material & referensi melingkar sebelum ditinjau.
func (h *Handler) SubmitBOM(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colBOMs, bomNotFound)
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" {
		writeError(w, http.StatusConflict, "BOM berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	prods, err := h.idMap(r.Context(), "products")
	if err != nil {
		serverError(w, err)
		return
	}
	if _, ok := prods[strField(d, "productId")]; !ok {
		writeError(w, http.StatusBadRequest, "produk pada BOM sudah tidak ada")
		return
	}
	ids := []string{}
	for i, it := range anyList(d["items"]) {
		if _, ok := prods[strField(it, "productId")]; !ok {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("baris #%d: material sudah tidak ada di master produk", i+1))
			return
		}
		ids = append(ids, strField(it, "productId"))
	}
	by, err := h.bomsByProduct(r.Context(), ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if bomCycle(strField(d, "productId"), ids, by) {
		writeError(w, http.StatusBadRequest, "terdeteksi referensi melingkar pada struktur BOM")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: "pending_approval"},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "submit", st, "pending_approval", ""))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, bomNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DecideBOM: POST /api/boms/{id}/{approve|reject|revise} {note}
func (h *Handler) DecideBOM(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		note, ok := noteFromBody(w, r, action != "approve")
		if !ok {
			return
		}
		ref, d, ok := h.loadDoc(w, r, colBOMs, bomNotFound)
		if !ok {
			return
		}
		u := middleware.FromContext(r.Context())
		if strField(d, "status") != "pending_approval" {
			writeError(w, http.StatusConflict, "BOM tidak sedang menunggu persetujuan")
			return
		}
		if strField(d, "createdBy") == u.UID && !u.IsSuperAdmin() {
			writeError(w, http.StatusForbidden, "pembuat BOM tidak dapat menyetujui/menolak BOM miliknya sendiri")
			return
		}
		name, _ := h.userIdentity(r.Context(), u)
		now := time.Now()
		to := map[string]string{"approve": "approved", "reject": "rejected", "revise": "revision"}[action]
		if action != "approve" {
			ups := []firestore.Update{
				{Path: "status", Value: to}, {Path: "decisionNote", Value: note},
				{Path: "history", Value: appendHist(d, histEntry(u, name, action, "pending_approval", to, note))},
				{Path: "updatedAt", Value: now},
			}
			if err := h.txUpdateIf(r.Context(), ref, []string{"pending_approval"}, ups); writeTxError(w, err, bomNotFound) {
				return
			}
			h.writeDoc(w, r, ref, http.StatusOK)
			return
		}
		others, err := h.docsWhere(r.Context(), colBOMs, "productId", strField(d, "productId"))
		if err != nil {
			serverError(w, err)
			return
		}
		today := ymd(todayWIB())
		err = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
			snap, err := tx.Get(ref)
			if err != nil {
				return err
			}
			cur := snap.Data()
			if strField(cur, "status") != "pending_approval" {
				return uerr(http.StatusConflict, "BOM tidak sedang menunggu persetujuan")
			}
			from := strField(cur, "effectiveFrom")
			type prevDoc struct {
				ref *firestore.DocumentRef
			}
			var prevs []prevDoc
			for _, o := range others {
				oid := strField(o, "id")
				if oid == ref.ID {
					continue
				}
				pr := h.FS.Collection(colBOMs).Doc(oid)
				ps, err := tx.Get(pr)
				if err != nil {
					return err
				}
				pd := ps.Data()
				if strField(pd, "status") != "approved" {
					continue
				}
				if to := strField(pd, "effectiveTo"); to != "" && to < from {
					continue // sudah berakhir sebelum versi baru berlaku
				}
				if from <= strField(pd, "effectiveFrom") {
					return uerr(http.StatusConflict, fmt.Sprintf("tanggal berlaku harus setelah tanggal berlaku %s (%s)", strField(pd, "bomNumber"), strField(pd, "effectiveFrom")))
				}
				prevs = append(prevs, prevDoc{pr})
			}
			end := addDays(from, -1)
			for _, p := range prevs {
				ups := []firestore.Update{{Path: "effectiveTo", Value: end}, {Path: "supersededBy", Value: ref.ID}, {Path: "updatedAt", Value: now}}
				if end < today {
					ups = append(ups, firestore.Update{Path: "status", Value: "superseded"})
				}
				if err := tx.Update(p.ref, ups); err != nil {
					return err
				}
			}
			return tx.Update(ref, []firestore.Update{
				{Path: "status", Value: "approved"}, {Path: "approvedAt", Value: now}, {Path: "approvedBy", Value: u.UID}, {Path: "approvedByName", Value: name},
				{Path: "decisionNote", Value: note},
				{Path: "history", Value: appendHist(cur, histEntry(u, name, "approve", "pending_approval", "approved", note))},
				{Path: "updatedAt", Value: now},
			})
		})
		if writeTxError(w, err, bomNotFound) {
			return
		}
		h.writeDoc(w, r, ref, http.StatusOK)
	}
}

// NewBOMVersion: POST /api/boms/{id}/new-version {note} — salinan draft dari versi terbaru yang disetujui.
func (h *Handler) NewBOMVersion(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, src, ok := h.loadDoc(w, r, colBOMs, bomNotFound)
	if !ok {
		return
	}
	if st := strField(src, "status"); st != "approved" && st != "superseded" {
		writeError(w, http.StatusConflict, "versi baru hanya dapat dibuat dari BOM yang sudah disetujui")
		return
	}
	pid := strField(src, "productId")
	all, err := h.docsWhere(r.Context(), colBOMs, "productId", pid)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, o := range all {
		st := strField(o, "status")
		if inStrs(bomOpenStatuses, st) {
			writeError(w, http.StatusConflict, fmt.Sprintf("sudah ada %s (%s) berstatus %q yang masih berjalan; selesaikan terlebih dahulu", strField(o, "bomNumber"), strField(o, "versionLabel"), st))
			return
		}
		if (st == "approved" || st == "superseded") && toInt(o["version"]) > toInt(src["version"]) {
			writeError(w, http.StatusConflict, "buat versi baru dari versi terbaru ("+strField(o, "versionLabel")+")")
			return
		}
	}
	from := ymd(todayWIB())
	if from <= strField(src, "effectiveFrom") {
		from = addDays(strField(src, "effectiveFrom"), 1)
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	d := map[string]any{
		"productId": pid, "productName": src["productName"], "productSku": src["productSku"], "baseQty": src["baseQty"], "uom": src["uom"],
		"description": src["description"], "items": src["items"], "itemCount": src["itemCount"],
		"effectiveFrom": from, "effectiveTo": "", "changeReason": note, "previousVersionId": ref.ID, "status": "draft",
		"history":   []any{histEntry(u, name, "create", "", "draft", "Versi baru dari "+strField(src, "bomNumber")+" ("+strField(src, "versionLabel")+"): "+note)},
		"createdAt": now, "updatedAt": now, "createdBy": u.UID, "createdByName": name,
	}
	nref, err := h.createBOMDoc(r.Context(), pid, d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, nref, http.StatusCreated)
}

// ObsoleteBOM: POST /api/boms/{id}/obsolete {note} — BOM tidak boleh dipakai lagi.
func (h *Handler) ObsoleteBOM(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref, d, ok := h.loadDoc(w, r, colBOMs, bomNotFound)
	if !ok {
		return
	}
	if strField(d, "status") != "approved" {
		writeError(w, http.StatusConflict, "hanya BOM berstatus approved yang dapat dinyatakan obsolete")
		return
	}
	if used, err := h.bomInUse(r.Context(), ref.ID); err != nil {
		serverError(w, err)
		return
	} else if used != "" {
		writeError(w, http.StatusConflict, "BOM masih dipakai production order yang berjalan ("+used+"); selesaikan/batalkan order terlebih dahulu")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	today := ymd(todayWIB())
	to := strField(d, "effectiveTo")
	if to == "" || to > today {
		to = today
	}
	ups := []firestore.Update{
		{Path: "status", Value: "obsolete"}, {Path: "effectiveTo", Value: to}, {Path: "decisionNote", Value: note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "obsolete", "approved", "obsolete", note))},
		{Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"approved"}, ups); writeTxError(w, err, bomNotFound) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// bomInUse: nomor production order yang masih berjalan dan memakai BOM ini ("" bila tidak ada).
// Diisi penuh pada 5.4 (Production Order); di sini aman karena koleksi belum ada.
func (h *Handler) bomInUse(ctx context.Context, bomID string) (string, error) {
	list, err := h.docsWhere(ctx, colProdOrders, "bomId", bomID)
	if err != nil {
		return "", err
	}
	for _, o := range list {
		if inStrs([]string{"draft", "pending_approval", "approved", "released", "in_progress"}, strField(o, "status")) {
			return strField(o, "orderNumber"), nil
		}
	}
	return "", nil
}

/* ------------------------------ ledakan struktur ------------------------------ */

type matReq struct {
	ProductID, Name, SKU, UoM string
	Required                  float64
}

type bomExplosion struct {
	prods    map[string]map[string]any
	boms     []map[string]any
	date     string
	rows     []map[string]any
	mats     map[string]*matReq
	order    []string
	warnings []string
}

func (x *bomExplosion) addMat(it map[string]any, req float64) {
	pid := strField(it, "productId")
	m := x.mats[pid]
	if m == nil {
		m = &matReq{ProductID: pid, Name: strField(it, "name"), SKU: strField(it, "sku"), UoM: strField(it, "uom")}
		x.mats[pid] = m
		x.order = append(x.order, pid)
	}
	m.Required += req
}

// walk meledakkan satu BOM untuk jumlah produksi qty. Kuantitas baris = per 1 unit induknya
// (induk langsung = per jumlah dasar BOM); scrap menambah kebutuhan.
func (x *bomExplosion) walk(bom map[string]any, qty float64, baseLevel int, path map[string]bool) {
	base := toFloat(bom["baseQty"])
	if base <= 0 {
		base = 1
	}
	kids := map[int][]map[string]any{}
	for _, it := range anyList(bom["items"]) {
		p := int(toInt(it["parentLine"]))
		kids[p] = append(kids[p], it)
	}
	var rec func(parent int, factor float64, lvl int)
	rec = func(parent int, factor float64, lvl int) {
		for _, it := range kids[parent] {
			pid := strField(it, "productId")
			req := toFloat(it["qty"]) * (1 + toFloat(it["scrapPct"])/100) * factor
			ln := int(toInt(it["lineNo"]))
			row := map[string]any{
				"level": int64(baseLevel + lvl), "lineNo": int64(ln), "productId": pid, "name": strField(it, "name"), "sku": strField(it, "sku"),
				"uom": strField(it, "uom"), "qtyPer": toFloat(it["qty"]), "scrapPct": toFloat(it["scrapPct"]), "required": round4(req), "kind": "material",
			}
			if len(kids[ln]) > 0 {
				row["kind"] = "subassembly"
				x.rows = append(x.rows, row)
				rec(ln, req, lvl+1)
				continue
			}
			if path[pid] {
				x.warnings = append(x.warnings, "referensi melingkar pada "+strField(it, "name")+" diabaikan")
			} else if baseLevel+lvl < 6 {
				if sub := activeBOMOf(x.boms, pid, x.date); sub != nil {
					row["kind"], row["bomNumber"], row["bomVersion"] = "subassembly", strField(sub, "bomNumber"), strField(sub, "versionLabel")
					x.rows = append(x.rows, row)
					path[pid] = true
					x.walk(sub, req, baseLevel+lvl, path)
					delete(path, pid)
					continue
				}
			}
			x.rows = append(x.rows, row)
			x.addMat(it, req)
		}
	}
	rec(0, qty/base, 1)
}

// explodeBOM menghitung kebutuhan material (multi-level) satu BOM untuk jumlah produksi qty pada tanggal tertentu.
func (h *Handler) explodeBOM(ctx context.Context, bom map[string]any, qty float64, date string) (map[string]any, error) {
	boms, err := h.listDocs(ctx, colBOMs)
	if err != nil {
		return nil, err
	}
	prods, err := h.idMap(ctx, "products")
	if err != nil {
		return nil, err
	}
	x := &bomExplosion{prods: prods, boms: boms, date: date, mats: map[string]*matReq{}}
	x.walk(bom, qty, 0, map[string]bool{strField(bom, "productId"): true})
	mats := make([]map[string]any, 0, len(x.order))
	shortage := 0
	for _, pid := range x.order {
		m := x.mats[pid]
		stock := toFloat(prods[pid]["stock"])
		req := round4(m.Required)
		short := round4(maxF(0, req-stock))
		if short > 0 {
			shortage++
		}
		mats = append(mats, map[string]any{"productId": pid, "name": m.Name, "sku": m.SKU, "uom": m.UoM, "required": req, "stock": stock, "shortage": short})
	}
	return map[string]any{
		"bomId": strField(bom, "id"), "bomNumber": strField(bom, "bomNumber"), "versionLabel": strField(bom, "versionLabel"),
		"productId": strField(bom, "productId"), "productName": strField(bom, "productName"), "uom": strField(bom, "uom"),
		"qty": qty, "date": date, "rows": x.rows, "materials": mats, "shortageCount": shortage, "warnings": x.warnings,
	}, nil
}

// ExplodeBOM: GET /api/boms/{id}/explode?qty=&date=
func (h *Handler) ExplodeBOM(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colBOMs, bomNotFound)
	if !ok {
		return
	}
	d["id"] = ref.ID
	qty := toFloat(d["baseQty"])
	if s := strings.TrimSpace(r.URL.Query().Get("qty")); s != "" {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || !validQty4(v) {
			writeError(w, http.StatusBadRequest, "qty produksi harus angka lebih dari 0")
			return
		}
		qty = v
	}
	date := strings.TrimSpace(r.URL.Query().Get("date"))
	if date == "" {
		date = ymd(todayWIB())
	}
	if !okDate(date) {
		writeError(w, http.StatusBadRequest, "tanggal harus YYYY-MM-DD")
		return
	}
	out, err := h.explodeBOM(r.Context(), d, qty, date)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// BOMWhereUsed: GET /api/boms/where-used?productId= — BOM mana saja yang memakai suatu material.
func (h *Handler) BOMWhereUsed(w http.ResponseWriter, r *http.Request) {
	pid := strings.TrimSpace(r.URL.Query().Get("productId"))
	if badID(pid) {
		writeError(w, http.StatusBadRequest, "productId wajib diisi")
		return
	}
	list, err := h.listDocs(r.Context(), colBOMs)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	out := []map[string]any{}
	for _, b := range list {
		if inStrs([]string{"rejected", "obsolete", "superseded"}, strField(b, "status")) {
			continue
		}
		for _, it := range anyList(b["items"]) {
			if strField(it, "productId") == pid {
				out = append(out, map[string]any{
					"bomId": strField(b, "id"), "bomNumber": strField(b, "bomNumber"), "versionLabel": strField(b, "versionLabel"),
					"productId": strField(b, "productId"), "productName": strField(b, "productName"), "state": bomState(b, today),
					"qty": toFloat(it["qty"]), "uom": strField(it, "uom"),
				})
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}
