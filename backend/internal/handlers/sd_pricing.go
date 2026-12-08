package handlers

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 4.3 Pricing & Discount Management.
// - price_lists: harga per produk menurut cakupan (semua / pelanggan / segmen / wilayah), periode, dan qty minimum.
// - discount_rules: diskon otomatis (pelanggan/segmen/wilayah/produk/tipe produk, qty/nilai minimum, periode).
// - Perhitungan harga SELALU di server (priceItems); diskon manual di atas aturan dibatasi kewenangan
//   (batas Staff/Manager/Admin pada kebijakan penjualan) dan margin minimum terhadap harga pokok.
// - price_audit: audit trail perubahan price list, aturan, kebijakan.

// sdItemInput: baris Quotation/SO dari klien.
type sdItemInput struct {
	ProductID   string   `json:"productId"`
	Qty         float64  `json:"qty"`
	Price       *float64 `json:"price"`       // harga satuan khusus (nil = harga price list)
	DiscountPct *float64 `json:"discountPct"` // diskon manual (%) (nil = diskon aturan)
	Note        string   `json:"note"`
}

type priceFlags struct {
	Reasons []string
	Tier    string // "" | manager | admin | super_admin: tingkat approval tertinggi yang dituntut
}

func (f *priceFlags) add(tier, format string, a ...any) {
	f.Reasons = append(f.Reasons, fmt.Sprintf(format, a...))
	f.Tier = raiseTier(f.Tier, tier)
}

func (f *priceFlags) toMap() map[string]any {
	r := f.Reasons
	if r == nil {
		r = []string{}
	}
	return map[string]any{"needsApproval": len(r) > 0, "reasons": r, "tier": f.Tier}
}

func inPeriod(from, to, date string) bool {
	return (from == "" || from <= date) && (to == "" || to >= date)
}

// scopeScore: kecocokan price list terhadap pelanggan (-1 = tidak berlaku).
func scopeScore(pl, cust map[string]any, custID string) int {
	switch strField(pl, "scope") {
	case "customer":
		if strField(pl, "customerId") == custID {
			return 3
		}
	case "segment":
		if s := strField(pl, "segment"); s != "" && strings.EqualFold(s, strField(cust, "segment")) {
			return 2
		}
	case "region":
		if s := strField(pl, "region"); s != "" && strings.EqualFold(s, strField(cust, "region")) {
			return 1
		}
	case "all", "":
		return 0
	}
	return -1
}

type priceCand struct {
	score      int
	validFrom  string
	price      float64
	listID     string
	listName   string
	listNumber string
}

// priceItems memvalidasi baris, menghitung harga/diskon di server, dan menandai pelanggaran kewenangan.
// Mengembalikan (items, subtotal, flags, pesanValidasi, error).
func (h *Handler) priceItems(ctx context.Context, custID, date string, in []sdItemInput) ([]map[string]any, float64, *priceFlags, string, error) {
	flags := &priceFlags{}
	chk := make([]poItemInput, len(in))
	for i, it := range in {
		chk[i] = poItemInput{ProductID: it.ProductID, Qty: it.Qty, Price: it.Price}
		if it.DiscountPct != nil && (badNumber(*it.DiscountPct) || *it.DiscountPct < 0 || *it.DiscountPct > 100) {
			return nil, 0, nil, fmt.Sprintf("item #%d: diskon harus 0-100%%", i+1), nil
		}
		if len(strings.TrimSpace(it.Note)) > 200 {
			return nil, 0, nil, fmt.Sprintf("item #%d: catatan maksimal 200 karakter", i+1), nil
		}
	}
	if msg := validateLineItems(chk); msg != "" {
		return nil, 0, nil, msg, nil
	}
	for i := range in {
		in[i].ProductID = chk[i].ProductID
	}
	cust, msg, err := h.loadCustomer(ctx, custID)
	if err != nil || msg != "" {
		return nil, 0, nil, msg, err
	}
	s, err := h.loadSalesSettings(ctx)
	if err != nil {
		return nil, 0, nil, "", err
	}
	lists, err := h.listDocs(ctx, colPriceLists)
	if err != nil {
		return nil, 0, nil, "", err
	}
	rules, err := h.listDocs(ctx, colDiscRules)
	if err != nil {
		return nil, 0, nil, "", err
	}
	prods, err := h.idMap(ctx, "products")
	if err != nil {
		return nil, 0, nil, "", err
	}
	fifo := false
	if s.MinMarginPct > 0 {
		if is, err := h.loadInvSettings(ctx); err == nil {
			fifo = is.ValuationMethod == "fifo"
		}
	}
	items := make([]map[string]any, 0, len(in))
	subtotal := 0.0
	for i, it := range in {
		n := i + 1
		p := prods[it.ProductID]
		if p == nil {
			return nil, 0, nil, fmt.Sprintf("item #%d: produk tidak ditemukan (mungkin sudah dihapus)", n), nil
		}
		qty := it.Qty
		// harga price list terbaik
		listPrice, src, listID := toFloat(p["price"]), "Harga master produk", ""
		var best *priceCand
		for _, pl := range lists {
			if pl["active"] == false || !inPeriod(strField(pl, "validFrom"), strField(pl, "validTo"), date) {
				continue
			}
			sc := scopeScore(pl, cust, custID)
			if sc < 0 {
				continue
			}
			var line map[string]any
			for _, ln := range anyList(pl["lines"]) {
				if strField(ln, "productId") != it.ProductID || toFloat(ln["minQty"]) > qty {
					continue
				}
				if line == nil || toFloat(ln["minQty"]) > toFloat(line["minQty"]) {
					line = ln
				}
			}
			if line == nil {
				continue
			}
			c := &priceCand{sc, strField(pl, "validFrom"), toFloat(line["price"]), strField(pl, "id"), strField(pl, "name"), strField(pl, "code")}
			if best == nil || c.score > best.score || (c.score == best.score && c.validFrom > best.validFrom) {
				best = c
			}
		}
		if best != nil {
			listPrice, src, listID = best.price, "Price list "+best.listNumber+" — "+best.listName, best.listID
		}
		// diskon aturan terbaik
		ruleDisc, ruleName := 0.0, ""
		for _, ru := range rules {
			if ru["active"] == false || !inPeriod(strField(ru, "validFrom"), strField(ru, "validTo"), date) {
				continue
			}
			if c := strField(ru, "customerId"); c != "" && c != custID {
				continue
			}
			if c := strField(ru, "region"); c != "" && !strings.EqualFold(c, strField(cust, "region")) {
				continue
			}
			if c := strField(ru, "segment"); c != "" && !strings.EqualFold(c, strField(cust, "segment")) {
				continue
			}
			if c := strField(ru, "productId"); c != "" && c != it.ProductID {
				continue
			}
			if c := strField(ru, "productType"); c != "" && c != strField(p, "productType") {
				continue
			}
			if qty < toFloat(ru["minQty"]) || qty*listPrice < toFloat(ru["minAmount"]) {
				continue
			}
			if d := toFloat(ru["discountPct"]); d > ruleDisc {
				ruleDisc, ruleName = d, strField(ru, "name")
			}
		}
		base := listPrice
		overridden := false
		if it.Price != nil && round2(*it.Price) != round2(listPrice) {
			base, overridden = round2(*it.Price), true
		}
		disc := ruleDisc
		manual := overridden
		if it.DiscountPct != nil {
			disc = *it.DiscountPct
			manual = manual || math.Abs(disc-ruleDisc) > 0.0001
		}
		net := round2(base * (1 - disc/100))
		eff := 0.0
		if listPrice > 0 && net < listPrice {
			eff = (listPrice - net) / listPrice * 100
		}
		pname := strField(p, "name")
		if manual && eff > ruleDisc+0.0001 {
			switch {
			case eff > s.DiscountLimitAdmin:
				flags.add("super_admin", "%s: diskon efektif %.1f%% melebihi batas Admin (%.0f%%)", pname, eff, s.DiscountLimitAdmin)
			case eff > s.DiscountLimitManager:
				flags.add("admin", "%s: diskon efektif %.1f%% melebihi batas Manager (%.0f%%)", pname, eff, s.DiscountLimitManager)
			case eff > s.DiscountLimitStaff:
				flags.add("manager", "%s: diskon efektif %.1f%% melebihi batas Staff (%.0f%%)", pname, eff, s.DiscountLimitStaff)
			}
		}
		if s.MinMarginPct > 0 && net > 0 {
			if cs, err := h.productCostState(ctx, it.ProductID, fifo); err == nil && cs != nil {
				if cost := cs.avg(); cost > 0 {
					if net < cost {
						flags.add("admin", "%s: harga jual %s di bawah harga pokok %s", pname, fmtRp(net), fmtRp(cost))
					} else if mg := (net - cost) / net * 100; mg < s.MinMarginPct {
						flags.add("manager", "%s: margin %.1f%% di bawah minimum %.1f%%", pname, mg, s.MinMarginPct)
					}
				}
			}
		}
		line := round2(qty * net)
		subtotal += line
		items = append(items, map[string]any{
			"productId": it.ProductID, "name": pname, "sku": strField(p, "sku"), "productType": strField(p, "productType"),
			"qty": int64(qty), "listPrice": listPrice, "priceSource": src, "priceListId": listID, "basePrice": base,
			"discountPct": disc, "ruleName": ruleName, "overridden": overridden, "price": net, "subtotal": line,
			"discountAmount": round2(qty * (listPrice - net)), "delivered": int64(0), "note": strings.TrimSpace(it.Note),
		})
	}
	return items, round2(subtotal), flags, "", nil
}

// CalculatePricing: POST /api/sales/pricing/calculate {customerId,date,items} — pratinjau harga & kewenangan.
func (h *Handler) CalculatePricing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CustomerID string        `json:"customerId"`
		Date       string        `json:"date"`
		Items      []sdItemInput `json:"items"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.Date == "" {
		in.Date = ymd(todayWIB())
	}
	if !okDate(in.Date) || badID(in.CustomerID) {
		writeError(w, http.StatusBadRequest, "customer wajib dipilih dan tanggal harus YYYY-MM-DD")
		return
	}
	items, subtotal, flags, msg, err := h.priceItems(r.Context(), in.CustomerID, in.Date, in.Items)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	out := flags.toMap()
	out["items"], out["subtotal"] = items, subtotal
	writeJSON(w, http.StatusOK, out)
}

/* ------------------------------- price list ------------------------------- */

type priceLineInput struct {
	ProductID string  `json:"productId"`
	Price     float64 `json:"price"`
	MinQty    float64 `json:"minQty"`
}

type priceListInput struct {
	Name       string           `json:"name"`
	Scope      string           `json:"scope"` // all | customer | segment | region
	CustomerID string           `json:"customerId"`
	Segment    string           `json:"segment"`
	Region     string           `json:"region"`
	ValidFrom  string           `json:"validFrom"`
	ValidTo    string           `json:"validTo"`
	Active     *bool            `json:"active"`
	Notes      string           `json:"notes"`
	Lines      []priceLineInput `json:"lines"`
}

func (h *Handler) buildPriceList(ctx context.Context, in *priceListInput) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.Name, in.Scope, in.CustomerID, in.Segment, in.Region = t(in.Name), t(in.Scope), t(in.CustomerID), t(in.Segment), t(in.Region)
	in.ValidFrom, in.ValidTo, in.Notes = t(in.ValidFrom), t(in.ValidTo), t(in.Notes)
	if in.Scope == "" {
		in.Scope = "all"
	}
	switch {
	case in.Name == "" || len(in.Name) > 120:
		return nil, "nama price list wajib (maks 120 karakter)", nil
	case !inStrs([]string{"all", "customer", "segment", "region"}, in.Scope):
		return nil, "cakupan harus all, customer, segment, atau region", nil
	case in.Scope == "customer" && badID(in.CustomerID):
		return nil, "pilih customer untuk price list khusus customer", nil
	case in.Scope == "segment" && in.Segment == "":
		return nil, "segmen wajib diisi", nil
	case in.Scope == "region" && in.Region == "":
		return nil, "wilayah wajib diisi", nil
	case (in.ValidFrom != "" && !okDate(in.ValidFrom)) || (in.ValidTo != "" && !okDate(in.ValidTo)):
		return nil, "periode berlaku harus berformat YYYY-MM-DD", nil
	case in.ValidFrom != "" && in.ValidTo != "" && in.ValidTo < in.ValidFrom:
		return nil, "tanggal akhir tidak boleh sebelum tanggal mulai", nil
	case len(in.Notes) > 500:
		return nil, "catatan maksimal 500 karakter", nil
	case len(in.Lines) == 0 || len(in.Lines) > 500:
		return nil, "price list harus memiliki 1-500 baris harga", nil
	}
	custName := ""
	if in.Scope == "customer" {
		c, msg, err := h.loadCustomer(ctx, in.CustomerID)
		if err != nil || msg != "" {
			return nil, msg, err
		}
		custName = strField(c, "name")
	} else {
		in.CustomerID = ""
	}
	prods, err := h.idMap(ctx, "products")
	if err != nil {
		return nil, "", err
	}
	seen := map[string]bool{}
	lines := make([]any, 0, len(in.Lines))
	for i, ln := range in.Lines {
		n := i + 1
		p := prods[strings.TrimSpace(ln.ProductID)]
		if p == nil {
			return nil, fmt.Sprintf("baris #%d: produk tidak ditemukan", n), nil
		}
		if ln.MinQty == 0 {
			ln.MinQty = 1
		}
		key := fmt.Sprintf("%s|%v", ln.ProductID, ln.MinQty)
		switch {
		case !validMoney(ln.Price):
			return nil, fmt.Sprintf("baris #%d: harga tidak valid", n), nil
		case badNumber(ln.MinQty) || ln.MinQty < 1 || ln.MinQty != math.Trunc(ln.MinQty):
			return nil, fmt.Sprintf("baris #%d: qty minimum harus bilangan bulat >= 1", n), nil
		case seen[key]:
			return nil, fmt.Sprintf("baris #%d: kombinasi produk dan qty minimum terduplikasi", n), nil
		}
		seen[key] = true
		lines = append(lines, map[string]any{
			"productId": ln.ProductID, "productName": strField(p, "name"), "sku": strField(p, "sku"),
			"price": ln.Price, "minQty": ln.MinQty,
		})
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	return map[string]any{
		"name": in.Name, "scope": in.Scope, "customerId": in.CustomerID, "customerName": custName, "segment": in.Segment, "region": in.Region,
		"validFrom": in.ValidFrom, "validTo": in.ValidTo, "active": active, "notes": in.Notes, "lines": lines,
	}, "", nil
}

// priceDiff: perubahan harga antara dua versi baris price list (untuk audit trail).
func priceDiff(old, nw []map[string]any) []any {
	key := func(m map[string]any) string { return strField(m, "productId") + "|" + fmt.Sprint(toFloat(m["minQty"])) }
	om := map[string]map[string]any{}
	for _, l := range old {
		om[key(l)] = l
	}
	out := []any{}
	seen := map[string]bool{}
	for _, l := range nw {
		seen[key(l)] = true
		o, ok := om[key(l)]
		switch {
		case !ok:
			out = append(out, map[string]any{"product": strField(l, "productName"), "minQty": toFloat(l["minQty"]), "old": nil, "new": toFloat(l["price"])})
		case toFloat(o["price"]) != toFloat(l["price"]):
			out = append(out, map[string]any{"product": strField(l, "productName"), "minQty": toFloat(l["minQty"]), "old": toFloat(o["price"]), "new": toFloat(l["price"])})
		}
	}
	for k, o := range om {
		if !seen[k] {
			out = append(out, map[string]any{"product": strField(o, "productName"), "minQty": toFloat(o["minQty"]), "old": toFloat(o["price"]), "new": nil})
		}
	}
	if len(out) > 50 {
		out = out[:50]
	}
	return out
}

// ListPriceLists: GET /api/sales/price-lists
func (h *Handler) ListPriceLists(w http.ResponseWriter, r *http.Request) {
	h.listCol(w, r, colPriceLists, nil)
}

// CreatePriceList: POST /api/sales/price-lists
func (h *Handler) CreatePriceList(w http.ResponseWriter, r *http.Request) {
	var in priceListInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildPriceList(r.Context(), &in)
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
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, no, err := h.createNumbered(r.Context(), colPriceLists, "pricelists", "PL", "", "code", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.priceAudit(r.Context(), u, name, "pricelist_create", "price_list", ref.ID, no, strField(d, "name"), map[string]any{"lines": int64(len(in.Lines))})
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdatePriceList: PUT /api/sales/price-lists/{id}
func (h *Handler) UpdatePriceList(w http.ResponseWriter, r *http.Request) {
	var in priceListInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colPriceLists, "price list tidak ditemukan")
	if !ok {
		return
	}
	d, msg, err := h.buildPriceList(r.Context(), &in)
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
	ups = append(ups, firestore.Update{Path: "updatedAt", Value: time.Now()}, firestore.Update{Path: "updatedBy", Value: u.UID})
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.priceAudit(r.Context(), u, name, "pricelist_update", "price_list", ref.ID, strField(old, "code"), strField(d, "name"),
		map[string]any{"changes": priceDiff(anyList(old["lines"]), anyList(d["lines"])), "active": d["active"]})
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeletePriceList: DELETE /api/sales/price-lists/{id}
func (h *Handler) DeletePriceList(w http.ResponseWriter, r *http.Request) {
	ref, old, ok := h.loadDoc(w, r, colPriceLists, "price list tidak ditemukan")
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	h.priceAudit(r.Context(), u, name, "pricelist_delete", "price_list", ref.ID, strField(old, "code"), strField(old, "name"), nil)
	w.WriteHeader(http.StatusNoContent)
}

/* ------------------------------ aturan diskon ------------------------------ */

type discountRuleInput struct {
	Name        string  `json:"name"`
	CustomerID  string  `json:"customerId"`
	Segment     string  `json:"segment"`
	Region      string  `json:"region"`
	ProductID   string  `json:"productId"`
	ProductType string  `json:"productType"`
	MinQty      float64 `json:"minQty"`
	MinAmount   float64 `json:"minAmount"`
	DiscountPct float64 `json:"discountPct"`
	ValidFrom   string  `json:"validFrom"`
	ValidTo     string  `json:"validTo"`
	Active      *bool   `json:"active"`
}

func (h *Handler) buildDiscountRule(ctx context.Context, in *discountRuleInput) (map[string]any, string, error) {
	t := strings.TrimSpace
	in.Name, in.CustomerID, in.Segment, in.Region, in.ProductID, in.ProductType = t(in.Name), t(in.CustomerID), t(in.Segment), t(in.Region), t(in.ProductID), t(in.ProductType)
	in.ValidFrom, in.ValidTo = t(in.ValidFrom), t(in.ValidTo)
	switch {
	case in.Name == "" || len(in.Name) > 120:
		return nil, "nama aturan wajib (maks 120 karakter)", nil
	case badNumber(in.DiscountPct) || in.DiscountPct <= 0 || in.DiscountPct > 100:
		return nil, "diskon harus lebih dari 0 dan maksimal 100%", nil
	case badNumber(in.MinQty) || in.MinQty < 0 || !validMoney(in.MinAmount):
		return nil, "qty/nilai minimum tidak valid", nil
	case (in.ValidFrom != "" && !okDate(in.ValidFrom)) || (in.ValidTo != "" && !okDate(in.ValidTo)) || (in.ValidFrom != "" && in.ValidTo != "" && in.ValidTo < in.ValidFrom):
		return nil, "periode berlaku tidak valid", nil
	case len(in.Segment) > 100 || len(in.Region) > 100 || len(in.ProductType) > 100:
		return nil, "segmen, wilayah, dan tipe produk maksimal 100 karakter", nil
	}
	custName, prodName := "", ""
	if in.CustomerID != "" {
		c, msg, err := h.loadCustomer(ctx, in.CustomerID)
		if err != nil || msg != "" {
			return nil, msg, err
		}
		custName = strField(c, "name")
	}
	if in.ProductID != "" {
		if badID(in.ProductID) {
			return nil, "produk tidak valid", nil
		}
		ps, err := h.FS.Collection("products").Doc(in.ProductID).Get(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, "produk tidak ditemukan", nil
			}
			return nil, "", err
		}
		prodName = strField(ps.Data(), "name")
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	return map[string]any{
		"name": in.Name, "customerId": in.CustomerID, "customerName": custName, "segment": in.Segment, "region": in.Region,
		"productId": in.ProductID, "productName": prodName, "productType": in.ProductType, "minQty": in.MinQty, "minAmount": in.MinAmount,
		"discountPct": in.DiscountPct, "validFrom": in.ValidFrom, "validTo": in.ValidTo, "active": active,
	}, "", nil
}

// ListDiscountRules: GET /api/sales/discount-rules
func (h *Handler) ListDiscountRules(w http.ResponseWriter, r *http.Request) {
	h.listCol(w, r, colDiscRules, nil)
}

// CreateDiscountRule: POST /api/sales/discount-rules
func (h *Handler) CreateDiscountRule(w http.ResponseWriter, r *http.Request) {
	var in discountRuleInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d, msg, err := h.buildDiscountRule(r.Context(), &in)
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
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.FS.Collection(colDiscRules).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.priceAudit(r.Context(), u, name, "discount_create", "discount_rule", ref.ID, "", in.Name, map[string]any{"discountPct": in.DiscountPct})
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateDiscountRule: PUT /api/sales/discount-rules/{id}
func (h *Handler) UpdateDiscountRule(w http.ResponseWriter, r *http.Request) {
	var in discountRuleInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, old, ok := h.loadDoc(w, r, colDiscRules, "aturan diskon tidak ditemukan")
	if !ok {
		return
	}
	d, msg, err := h.buildDiscountRule(r.Context(), &in)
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
	ups := make([]firestore.Update, 0, len(d)+1)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "updatedAt", Value: time.Now()})
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.priceAudit(r.Context(), u, name, "discount_update", "discount_rule", ref.ID, "", in.Name,
		map[string]any{"oldPct": toFloat(old["discountPct"]), "newPct": in.DiscountPct})
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteDiscountRule: DELETE /api/sales/discount-rules/{id}
func (h *Handler) DeleteDiscountRule(w http.ResponseWriter, r *http.Request) {
	ref, old, ok := h.loadDoc(w, r, colDiscRules, "aturan diskon tidak ditemukan")
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	h.priceAudit(r.Context(), u, name, "discount_delete", "discount_rule", ref.ID, "", strField(old, "name"), nil)
	w.WriteHeader(http.StatusNoContent)
}

// ListPriceAudit: GET /api/sales/price-audit — audit trail harga/diskon (terbaru dulu, maks 300).
func (h *Handler) ListPriceAudit(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colPriceAudit)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(list, func(i, j int) bool {
		a, _ := list[i]["at"].(time.Time)
		b, _ := list[j]["at"].(time.Time)
		return a.After(b)
	})
	if len(list) > 300 {
		list = list[:300]
	}
	writeJSON(w, http.StatusOK, list)
}
