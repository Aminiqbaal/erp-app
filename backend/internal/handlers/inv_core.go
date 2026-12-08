package handlers

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

// Inventory & Warehouse Management — mesin inti.
//
// Model data:
//   - products.stock            : total persediaan resmi (tetap dipakai modul lain; GR menambah, form produk bisa mengubah).
//   - stock_balances            : saldo per gudang/bin/produk/batch (rincian lokasi dari total).
//   - stock_movements           : buku besar pergerakan (kartu stok) — juga ditulis oleh Goods Receipt.
//   - stok belum dialokasikan   : products.stock - saldo di gudang - stok dalam perjalanan (transfer); ditempatkan lewat putaway.
// Nilai persediaan dihitung dari pergerakan yang memengaruhi total (FIFO atau weighted average, company-wide).

const (
	colWarehouses  = "warehouses"
	colBins        = "bin_locations"
	colBalances    = "stock_balances"
	colStockDocs   = "stock_docs"
	colTransfers   = "stock_transfers"
	colCounts      = "stock_counts"
	colLots        = "stock_lots"
	colSerials     = "stock_serials"
	colInvParams   = "inventory_params"
	colInvRecon    = "inventory_reconciliations"
	colReplen      = "replenishments"
	colInvSettings = "inventory_settings"
)

const (
	dtStockDoc = "stockdoc"
	dtTransfer = "transfer"
	dtCount    = "stockcount"
	dtReplen   = "replen"
)

var InvMenus = []string{"inv-warehouse", "inv-stock", "inv-transfer", "inv-count", "inv-valuation", "inv-lots", "inv-reorder"}

/* -------------------------------- pengaturan -------------------------------- */

type invSettings struct {
	ValuationMethod   string  `json:"valuationMethod"`   // average | fifo
	NegativeStock     string  `json:"negativeStock"`     // block | allow
	ApprovalThreshold float64 `json:"approvalThreshold"` // dokumen bernilai >= ini wajib approval
	AllocateFreight   bool    `json:"allocateFreight"`   // biaya tambahan stock-in dialokasikan ke harga pokok
	LotExpiryWarnDays int     `json:"lotExpiryWarnDays"` // peringatan batch mendekati kedaluwarsa
}

func defaultInvSettings() invSettings {
	return invSettings{ValuationMethod: "average", NegativeStock: "block", ApprovalThreshold: 5_000_000, AllocateFreight: true, LotExpiryWarnDays: 30}
}

func (h *Handler) loadInvSettings(ctx context.Context) (invSettings, error) {
	s := defaultInvSettings()
	snap, err := h.FS.Collection(colInvSettings).Doc("main").Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return s, nil
		}
		return s, err
	}
	d := snap.Data()
	if v := strField(d, "valuationMethod"); v != "" {
		s.ValuationMethod = v
	}
	if v := strField(d, "negativeStock"); v != "" {
		s.NegativeStock = v
	}
	s.ApprovalThreshold = numOr(d, "approvalThreshold", s.ApprovalThreshold)
	if v, ok := d["allocateFreight"].(bool); ok {
		s.AllocateFreight = v
	}
	s.LotExpiryWarnDays = int(numOr(d, "lotExpiryWarnDays", float64(s.LotExpiryWarnDays)))
	return s, nil
}

func (s invSettings) validate() string {
	switch {
	case s.ValuationMethod != "average" && s.ValuationMethod != "fifo":
		return "metode penilaian harus average atau fifo"
	case s.NegativeStock != "block" && s.NegativeStock != "allow":
		return "kebijakan stok negatif harus block atau allow"
	case !validMoney(s.ApprovalThreshold):
		return "ambang approval tidak valid"
	case s.LotExpiryWarnDays < 1 || s.LotExpiryWarnDays > 365:
		return "peringatan kedaluwarsa 1-365 hari"
	}
	return ""
}

/* ------------------------------ helper identitas ------------------------------ */

func validIdent(s string) bool {
	return s != "" && len(s) <= 60 && !strings.ContainsAny(s, "/ \t\n")
}

func balID(wh, bin, pid, lot string) string {
	if bin == "" {
		bin = "-"
	}
	if lot == "" {
		lot = "-"
	}
	return wh + "__" + bin + "__" + pid + "__" + lot
}

func lotDocID(pid, lot string) string   { return pid + "__" + lot }
func serialDocID(pid, sn string) string { return pid + "__" + sn }

func isWhole(v float64) bool {
	return !badNumber(v) && v == math.Trunc(v) && math.Abs(v) <= 10_000_000
}

/* ------------------------------ lapisan biaya ------------------------------ */

type costLayer struct{ qty, cost float64 }

type costState struct {
	fifo   bool
	qty    float64
	value  float64
	last   float64
	layers []costLayer
}

func (c *costState) avg() float64 {
	if c.qty > 0 {
		return c.value / c.qty
	}
	return c.last
}

func (c *costState) clone() *costState {
	n := *c
	n.layers = append([]costLayer{}, c.layers...)
	return &n
}

func (c *costState) in(q, cost float64) {
	if q <= 0 {
		return
	}
	c.qty += q
	c.value += q * cost
	if cost > 0 {
		c.last = cost
	}
	if c.fifo {
		c.layers = append(c.layers, costLayer{q, cost})
	}
}

// out mengurangi persediaan dan mengembalikan harga pokok per unit barang keluar.
func (c *costState) out(q float64) float64 {
	if q <= 0 {
		return c.avg()
	}
	if !c.fifo {
		uc := c.avg()
		c.qty -= q
		c.value -= q * uc
		if c.qty <= 0 {
			c.qty, c.value = 0, 0
		}
		return uc
	}
	need, total := q, 0.0
	for need > 1e-9 && len(c.layers) > 0 {
		l := &c.layers[0]
		take := math.Min(need, l.qty)
		total += take * l.cost
		l.qty -= take
		need -= take
		if l.qty <= 1e-9 {
			c.layers = c.layers[1:]
		}
	}
	if need > 1e-9 {
		total += need * c.last
	}
	c.qty -= q
	if c.qty < 0 {
		c.qty = 0
	}
	c.value = 0
	for _, l := range c.layers {
		c.value += l.qty * l.cost
	}
	return total / q
}

func signedQtyOf(m map[string]any) float64 {
	if v, ok := m["signedQty"]; ok {
		return toFloat(v)
	}
	return toFloat(m["qty"]) // pergerakan lama (Goods Receipt) selalu masuk
}

// replayMoves menghitung ulang lapisan biaya dari buku pergerakan satu produk.
func replayMoves(moves []map[string]any, fifo bool) *costState {
	sort.SliceStable(moves, func(i, j int) bool {
		ti, _ := moves[i]["createdAt"].(time.Time)
		tj, _ := moves[j]["createdAt"].(time.Time)
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return toInt(moves[i]["batchIdx"]) < toInt(moves[j]["batchIdx"])
	})
	c := &costState{fifo: fifo}
	for _, m := range moves {
		if m["affectsTotal"] == false {
			continue
		}
		q := signedQtyOf(m)
		if q > 0 {
			c.in(q, toFloat(m["unitCost"]))
		} else if q < 0 {
			c.out(-q)
		}
	}
	return c
}

func readMoves(it *firestore.DocumentIterator) ([]map[string]any, error) {
	defer it.Stop()
	var out []map[string]any
	for {
		s, err := it.Next()
		if err == iterator.Done {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, s.Data())
	}
}

// productCostState: keadaan biaya terkini (di luar transaksi).
func (h *Handler) productCostState(ctx context.Context, pid string, fifo bool) (*costState, error) {
	moves, err := readMoves(h.FS.Collection(colStockMoves).Where("productId", "==", pid).Documents(ctx))
	if err != nil {
		return nil, err
	}
	return replayMoves(moves, fifo), nil
}

/* ----------------------------- mesin pergerakan stok ----------------------------- */

type invLotInfo struct {
	MfgDate    string
	ExpiryDate string
	Supplier   string
}

type invMove struct {
	ProductID    string
	WarehouseID  string
	BinID        string
	LotNo        string
	Serials      []string
	SerialStatus string  // in_stock | issued | in_transit | scrapped
	Qty          float64 // bertanda: + masuk, - keluar
	UnitCost     float64
	CostFromAvg  bool // pakai harga pokok rata-rata saat ini bila UnitCost 0 (mis. barang ditemukan saat opname)
	AffectsTotal bool // false untuk perpindahan lokasi (transfer, bin move, putaway)
	NoBalance    bool // true bila tidak menyentuh saldo lokasi (mis. penghapusan stok dalam perjalanan)
	Type         string
	Reason       string
	Partner      string
	RefType      string
	RefID        string
	RefNumber    string
	Date         string
	Lot          invLotInfo
}

type invResult struct {
	UnitCost float64
	Value    float64
}

func txGetAll(tx *firestore.Transaction, refs map[string]*firestore.DocumentRef) (map[string]*firestore.DocumentSnapshot, error) {
	out := map[string]*firestore.DocumentSnapshot{}
	if len(refs) == 0 {
		return out, nil
	}
	keys := make([]string, 0, len(refs))
	list := make([]*firestore.DocumentRef, 0, len(refs))
	for k, r := range refs {
		keys = append(keys, k)
		list = append(list, r)
	}
	snaps, err := tx.GetAll(list)
	if err != nil {
		return nil, err
	}
	for i, s := range snaps {
		out[keys[i]] = s
	}
	return out, nil
}

func blocksQuarantine(typ string) bool {
	return typ == "stock_out" || typ == "transfer_out" || typ == "putaway"
}

// postMoves memposting sekumpulan pergerakan secara atomik di dalam transaksi:
// memvalidasi master/batch/serial, memeriksa kecukupan stok, menghitung harga pokok (FIFO/average),
// memperbarui saldo lokasi, total produk, data batch/serial, dan menulis buku pergerakan.
// Seluruh pembacaan dilakukan sebelum penulisan pertama (syarat transaksi Firestore).
func (h *Handler) postMoves(ctx context.Context, tx *firestore.Transaction, moves []invMove, u *middleware.User, name string, s invSettings) ([]invResult, error) {
	if len(moves) == 0 {
		return nil, uerr(400, "tidak ada baris untuk diposting")
	}
	if len(moves) > 80 {
		return nil, uerr(400, "maksimal 80 baris per dokumen")
	}
	balRefs := map[string]*firestore.DocumentRef{}
	prodRefs := map[string]*firestore.DocumentRef{}
	paramRefs := map[string]*firestore.DocumentRef{}
	lotRefs := map[string]*firestore.DocumentRef{}
	serialRefs := map[string]*firestore.DocumentRef{}
	writes := 0
	for i := range moves {
		m := &moves[i]
		m.LotNo = strings.TrimSpace(m.LotNo)
		if badID(m.ProductID) || badID(m.WarehouseID) || (m.BinID != "" && badID(m.BinID)) {
			return nil, uerr(400, fmt.Sprintf("baris #%d: produk/gudang/bin tidak valid", i+1))
		}
		if m.Qty == 0 || !isWhole(m.Qty) {
			return nil, uerr(400, fmt.Sprintf("baris #%d: qty harus bilangan bulat tidak nol", i+1))
		}
		if m.LotNo != "" && !validIdent(m.LotNo) {
			return nil, uerr(400, fmt.Sprintf("baris #%d: nomor batch maksimal 60 karakter tanpa spasi atau /", i+1))
		}
		if len(m.Serials) > 200 {
			return nil, uerr(400, "maksimal 200 serial per baris")
		}
		balRefs[balID(m.WarehouseID, m.BinID, m.ProductID, m.LotNo)] = h.FS.Collection(colBalances).Doc(balID(m.WarehouseID, m.BinID, m.ProductID, m.LotNo))
		prodRefs[m.ProductID] = h.FS.Collection("products").Doc(m.ProductID)
		paramRefs[m.ProductID] = h.FS.Collection(colInvParams).Doc(m.ProductID)
		if m.LotNo != "" {
			lotRefs[lotDocID(m.ProductID, m.LotNo)] = h.FS.Collection(colLots).Doc(lotDocID(m.ProductID, m.LotNo))
		}
		for _, sn := range m.Serials {
			sn = strings.TrimSpace(sn)
			if !validIdent(sn) {
				return nil, uerr(400, fmt.Sprintf("baris #%d: nomor serial %q tidak valid", i+1, sn))
			}
			serialRefs[serialDocID(m.ProductID, sn)] = h.FS.Collection(colSerials).Doc(serialDocID(m.ProductID, sn))
		}
		writes += 2 + len(m.Serials)
	}
	if writes > 450 {
		return nil, uerr(400, "dokumen terlalu besar (terlalu banyak baris/serial); pecah menjadi beberapa dokumen")
	}

	// ---- fase baca ----
	balSnaps, err := txGetAll(tx, balRefs)
	if err != nil {
		return nil, err
	}
	prodSnaps, err := txGetAll(tx, prodRefs)
	if err != nil {
		return nil, err
	}
	paramSnaps, err := txGetAll(tx, paramRefs)
	if err != nil {
		return nil, err
	}
	lotSnaps, err := txGetAll(tx, lotRefs)
	if err != nil {
		return nil, err
	}
	serialSnaps, err := txGetAll(tx, serialRefs)
	if err != nil {
		return nil, err
	}
	states := map[string]*costState{}
	for pid := range prodRefs {
		ms, err := readMoves(tx.Documents(h.FS.Collection(colStockMoves).Where("productId", "==", pid)))
		if err != nil {
			return nil, err
		}
		states[pid] = replayMoves(ms, s.ValuationMethod == "fifo")
	}

	// ---- fase hitung (memori) ----
	bal := map[string]float64{}
	balMeta := map[string]map[string]any{}
	for id, sn := range balSnaps {
		if sn.Exists() {
			bal[id] = toFloat(sn.Data()["qty"])
		}
	}
	lots := map[string]map[string]any{}
	for id, sn := range lotSnaps {
		if sn.Exists() {
			lots[id] = sn.Data()
		}
	}
	serials := map[string]map[string]any{}
	for id, sn := range serialSnaps {
		if sn.Exists() {
			serials[id] = sn.Data()
		}
	}
	lotWrites := map[string]map[string]any{}
	serialWrites := map[string]map[string]any{}
	prodDelta := map[string]float64{}
	results := make([]invResult, len(moves))
	now := time.Now()

	for i := range moves {
		m := &moves[i]
		ps := prodSnaps[m.ProductID]
		if ps == nil || !ps.Exists() {
			return nil, uerr(400, fmt.Sprintf("baris #%d: produk tidak ditemukan", i+1))
		}
		pname := strField(ps.Data(), "name")
		trk := "none"
		if pr := paramSnaps[m.ProductID]; pr != nil && pr.Exists() {
			if t := strField(pr.Data(), "trackingType"); t != "" {
				trk = t
			}
		}
		abs := math.Abs(m.Qty)
		lid := lotDocID(m.ProductID, m.LotNo)
		switch trk {
		case "batch":
			if m.LotNo == "" {
				return nil, uerr(400, pname+": nomor batch wajib diisi (produk dilacak per batch)")
			}
			if len(m.Serials) > 0 {
				return nil, uerr(400, pname+": produk dilacak per batch, bukan serial")
			}
			ld := lots[lid]
			if m.Qty > 0 {
				if ld != nil {
					if e := strField(ld, "expiryDate"); m.Lot.ExpiryDate != "" && e != "" && e != m.Lot.ExpiryDate {
						return nil, uerr(409, fmt.Sprintf("batch %s sudah terdaftar dengan tanggal kedaluwarsa %s", m.LotNo, e))
					}
					if strField(ld, "status") == "recalled" && m.Type == "stock_in" {
						return nil, uerr(409, fmt.Sprintf("batch %s berstatus recall dan tidak dapat diterima", m.LotNo))
					}
				} else {
					nd := map[string]any{
						"productId": m.ProductID, "productName": pname, "lotNo": m.LotNo, "mfgDate": m.Lot.MfgDate, "expiryDate": m.Lot.ExpiryDate,
						"supplier": m.Lot.Supplier, "receivedDate": m.Date, "firstRef": m.RefNumber, "status": "active", "createdAt": now,
					}
					lots[lid], lotWrites[lid] = nd, nd
				}
			} else {
				if ld == nil {
					return nil, uerr(409, fmt.Sprintf("%s: batch %s tidak ditemukan", pname, m.LotNo))
				}
				if st := strField(ld, "status"); (st == "quarantine" || st == "recalled") && blocksQuarantine(m.Type) {
					return nil, uerr(409, fmt.Sprintf("%s: batch %s berstatus %s dan tidak dapat dikeluarkan", pname, m.LotNo, st))
				}
			}
		case "serial":
			if int(abs) != len(m.Serials) {
				return nil, uerr(400, fmt.Sprintf("%s: jumlah nomor serial (%d) harus sama dengan qty (%v)", pname, len(m.Serials), abs))
			}
			seen := map[string]bool{}
			for _, sn := range m.Serials {
				sn = strings.TrimSpace(sn)
				if seen[sn] {
					return nil, uerr(400, fmt.Sprintf("%s: nomor serial %s terduplikasi pada baris yang sama", pname, sn))
				}
				seen[sn] = true
				sid := serialDocID(m.ProductID, sn)
				sd := serials[sid]
				hist, _ := sd["history"].([]any)
				entry := map[string]any{"at": now, "type": m.Type, "ref": m.RefNumber, "warehouseId": m.WarehouseID, "binId": m.BinID}
				if m.Qty > 0 {
					if sd != nil {
						st := strField(sd, "status")
						if st == "in_stock" && m.Type != "bin_move" {
							return nil, uerr(409, fmt.Sprintf("%s: serial %s sudah tercatat di stok", pname, sn))
						}
						if st == "in_transit" && m.Type != "transfer_in" && m.Type != "transfer_return" {
							return nil, uerr(409, fmt.Sprintf("%s: serial %s sedang dalam perjalanan transfer", pname, sn))
						}
					}
					status := m.SerialStatus
					if status == "" {
						status = "in_stock"
					}
					nd := map[string]any{
						"productId": m.ProductID, "productName": pname, "serialNo": sn, "status": status, "warehouseId": m.WarehouseID, "binId": m.BinID,
						"lotNo": m.LotNo, "updatedAt": now, "history": appendCap(hist, entry),
					}
					if sd == nil {
						nd["receivedDate"], nd["firstRef"], nd["supplier"], nd["warrantyUntil"] = m.Date, m.RefNumber, m.Lot.Supplier, m.Lot.ExpiryDate
						nd["createdAt"] = now
					}
					serials[sid], serialWrites[sid] = nd, nd
				} else {
					if sd == nil {
						return nil, uerr(409, fmt.Sprintf("%s: serial %s tidak ditemukan", pname, sn))
					}
					loss := m.Type == "transfer_loss" && strField(sd, "status") == "in_transit"
					if st := strField(sd, "status"); st != "in_stock" && !loss {
						return nil, uerr(409, fmt.Sprintf("%s: serial %s berstatus %s dan tidak tersedia", pname, sn, st))
					}
					if !loss && (strField(sd, "warehouseId") != m.WarehouseID || strField(sd, "binId") != m.BinID) {
						return nil, uerr(409, fmt.Sprintf("%s: serial %s tidak berada pada lokasi yang dipilih", pname, sn))
					}
					status := m.SerialStatus
					if status == "" {
						status = "issued"
					}
					nd := map[string]any{"status": status, "warehouseId": "", "binId": "", "updatedAt": now, "history": appendCap(hist, entry)}
					if m.RefType == "so" || m.Partner != "" {
						nd["issuedTo"], nd["issuedRef"] = m.Partner, m.RefNumber
					}
					serials[sid], serialWrites[sid] = mergeMaps(sd, nd), nd
				}
			}
		default:
			if m.LotNo != "" || len(m.Serials) > 0 {
				return nil, uerr(400, pname+": produk tidak dikonfigurasi dilacak batch/serial; atur di menu Lot/Serial terlebih dahulu")
			}
		}

		if !m.NoBalance {
			k := balID(m.WarehouseID, m.BinID, m.ProductID, m.LotNo)
			newBal := bal[k] + m.Qty
			if m.Qty < 0 && newBal < 0 && !(m.AffectsTotal && s.NegativeStock == "allow") {
				return nil, uerr(409, fmt.Sprintf("stok %s tidak mencukupi di lokasi ini (tersedia %v, dibutuhkan %v)", pname, bal[k], abs))
			}
			bal[k] = newBal
			balMeta[k] = map[string]any{"productId": m.ProductID, "warehouseId": m.WarehouseID, "binId": m.BinID, "lotNo": m.LotNo}
		}

		st := states[m.ProductID]
		var uc float64
		if m.AffectsTotal {
			if m.Qty > 0 {
				uc = m.UnitCost
				if uc <= 0 && m.CostFromAvg {
					uc = st.avg()
				}
				st.in(m.Qty, uc)
			} else {
				uc = st.out(abs)
			}
			prodDelta[m.ProductID] += m.Qty
		} else {
			uc = m.UnitCost
			if uc <= 0 {
				uc = st.avg()
			}
		}
		results[i] = invResult{UnitCost: uc, Value: round2(uc * abs)}
	}

	// ---- fase tulis ----
	for k, q := range bal {
		meta := balMeta[k]
		if meta == nil {
			continue
		}
		meta["qty"], meta["updatedAt"] = q, now
		if err := tx.Set(balRefs[k], meta); err != nil {
			return nil, err
		}
	}
	for pid, d := range prodDelta {
		if d == 0 {
			continue
		}
		if err := tx.Update(prodRefs[pid], []firestore.Update{{Path: "stock", Value: firestore.Increment(int64(d))}, {Path: "updatedAt", Value: now}}); err != nil {
			return nil, err
		}
	}
	for id, d := range lotWrites {
		if err := tx.Set(lotRefs[id], d, firestore.MergeAll); err != nil {
			return nil, err
		}
	}
	for id, d := range serialWrites {
		if err := tx.Set(serialRefs[id], d, firestore.MergeAll); err != nil {
			return nil, err
		}
	}
	for i, m := range moves {
		dir := "in"
		if m.Qty < 0 {
			dir = "out"
		}
		sn := make([]any, len(m.Serials))
		for j, x := range m.Serials {
			sn[j] = strings.TrimSpace(x)
		}
		date := m.Date
		if date == "" {
			date = ymd(todayWIB())
		}
		pname := strField(prodSnaps[m.ProductID].Data(), "name")
		if err := tx.Create(h.FS.Collection(colStockMoves).NewDoc(), map[string]any{
			"productId": m.ProductID, "productName": pname, "warehouseId": m.WarehouseID, "binId": m.BinID, "lotNo": m.LotNo, "serialNos": sn,
			"type": m.Type, "direction": dir, "qty": math.Abs(m.Qty), "signedQty": m.Qty, "unitCost": results[i].UnitCost, "value": results[i].Value,
			"affectsTotal": m.AffectsTotal, "reason": m.Reason, "partner": m.Partner, "refType": m.RefType, "refId": m.RefID,
			"refNumber": m.RefNumber, "date": date, "batchIdx": int64(i), "createdAt": now, "createdBy": u.UID, "createdByName": name,
		}); err != nil {
			return nil, err
		}
	}
	return results, nil
}

func appendCap(old []any, e map[string]any) []any {
	out := make([]any, 0, len(old)+1)
	out = append(out, old...)
	if len(out) >= 50 {
		out = out[len(out)-49:]
	}
	return append(out, e)
}

func mergeMaps(base, over map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(over))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		out[k] = v
	}
	return out
}

func invJournal(kind string, value float64) []any {
	v := round2(value)
	line := func(acc string, dr, cr float64) any { return map[string]any{"account": acc, "debit": dr, "credit": cr} }
	switch kind {
	case "cogs":
		return []any{line("Harga Pokok Penjualan / Biaya Pemakaian", v, 0), line("Persediaan", 0, v)}
	case "receipt":
		return []any{line("Persediaan", v, 0), line("Barang Diterima Belum Ditagih / Kas", 0, v)}
	case "gain":
		return []any{line("Persediaan", v, 0), line("Pendapatan Selisih Persediaan", 0, v)}
	case "loss":
		return []any{line("Kerugian Selisih Persediaan", v, 0), line("Persediaan", 0, v)}
	}
	return nil
}

/* ------------------------------ validasi lokasi ------------------------------ */

type invLoc struct {
	wh      map[string]map[string]any
	bins    map[string]map[string]any
	hasBins map[string]bool
	occ     map[string]float64
}

func newInvLoc() *invLoc {
	return &invLoc{wh: map[string]map[string]any{}, bins: map[string]map[string]any{}, hasBins: map[string]bool{}, occ: map[string]float64{}}
}

// validate memeriksa gudang, bin (wajib bila gudang punya bin aktif), jenis material yang diizinkan, dan kapasitas (untuk penerimaan).
// Mengembalikan pesan kesalahan validasi ("" bila valid).
func (h *Handler) validateLocation(ctx context.Context, lc *invLoc, whID, binID, ptype string, inbound float64) (string, error) {
	if badID(whID) {
		return "gudang wajib dipilih", nil
	}
	w, ok := lc.wh[whID]
	if !ok {
		snap, err := h.FS.Collection(colWarehouses).Doc(whID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return "gudang tidak ditemukan", nil
			}
			return "", err
		}
		w = snap.Data()
		lc.wh[whID] = w
	}
	if w["active"] == false {
		return "gudang " + strField(w, "name") + " tidak aktif", nil
	}
	if _, ok := lc.hasBins[whID]; !ok {
		bins, err := h.docsWhere(ctx, colBins, "warehouseId", whID)
		if err != nil {
			return "", err
		}
		anyBin := false
		for _, b := range bins {
			lc.bins[strField(b, "id")] = b
			if b["active"] != false {
				anyBin = true
			}
		}
		lc.hasBins[whID] = anyBin
	}
	if binID == "" {
		if lc.hasBins[whID] {
			return "bin lokasi wajib dipilih untuk gudang " + strField(w, "name"), nil
		}
		return "", nil
	}
	b, ok := lc.bins[binID]
	if !ok || strField(b, "warehouseId") != whID {
		return "bin tidak ditemukan pada gudang yang dipilih", nil
	}
	if b["active"] == false || b["blocked"] == true {
		return "bin " + strField(b, "code") + " tidak aktif/diblokir", nil
	}
	if inbound > 0 {
		if allowed := strList(b["allowedTypes"]); len(allowed) > 0 && ptype != "" && !inStrs(allowed, ptype) {
			return fmt.Sprintf("bin %s tidak menerima jenis material %q", strField(b, "code"), ptype), nil
		}
		if capq := toFloat(b["capacity"]); capq > 0 {
			if _, seen := lc.occ[binID]; !seen {
				bals, err := h.docsWhere(ctx, colBalances, "binId", binID)
				if err != nil {
					return "", err
				}
				sum := 0.0
				for _, x := range bals {
					sum += toFloat(x["qty"])
				}
				lc.occ[binID] = sum
			}
			if lc.occ[binID]+inbound > capq {
				return fmt.Sprintf("kapasitas bin %s terlampaui (terisi %v + %v > %v)", strField(b, "code"), lc.occ[binID], inbound, capq), nil
			}
			lc.occ[binID] += inbound
		}
	}
	return "", nil
}

/* ------------------------- ringkasan saldo & stok dalam perjalanan ------------------------- */

// inTransitByProduct: qty yang sudah keluar dari gudang asal tetapi belum diterima/diselesaikan.
func (h *Handler) inTransitByProduct(ctx context.Context) (map[string]float64, error) {
	list, err := h.listDocs(ctx, colTransfers)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for _, t := range list {
		st := strField(t, "status")
		for _, it := range anyList(t["items"]) {
			pid := strField(it, "productId")
			switch {
			case st == "in_transit":
				out[pid] += toFloat(it["sentQty"])
			case st == "received" && strField(t, "discrepancyStatus") == "open":
				out[pid] += toFloat(it["discrepancyQty"])
			}
		}
	}
	return out, nil
}

// allocatedByProduct: total saldo di gudang per produk.
func (h *Handler) allocatedByProduct(ctx context.Context) (map[string]float64, error) {
	list, err := h.listDocs(ctx, colBalances)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for _, b := range list {
		out[strField(b, "productId")] += toFloat(b["qty"])
	}
	return out, nil
}

// unallocatedFor: stok total - saldo gudang - dalam perjalanan (satu produk).
func (h *Handler) unallocatedFor(ctx context.Context, pid string) (float64, error) {
	snap, err := h.FS.Collection("products").Doc(pid).Get(ctx)
	if err != nil {
		return 0, err
	}
	bals, err := h.docsWhere(ctx, colBalances, "productId", pid)
	if err != nil {
		return 0, err
	}
	alloc := 0.0
	for _, b := range bals {
		alloc += toFloat(b["qty"])
	}
	tr, err := h.inTransitByProduct(ctx)
	if err != nil {
		return 0, err
	}
	return toFloat(snap.Data()["stock"]) - alloc - tr[pid], nil
}
