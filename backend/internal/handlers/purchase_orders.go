package handlers

import (
	"context"
	"fmt"
	"math"
	"strings"

	"cloud.google.com/go/firestore"
)

const dateLayout = "2006-01-02"

type poItemInput struct {
	ProductID string   `json:"productId"`
	Qty       float64  `json:"qty"`
	Price     *float64 `json:"price"` // nil => pakai harga produk saat ini
}


func round2(v float64) float64 { return math.Round(v*100) / 100 }

func badNumber(v float64) bool { return math.IsNaN(v) || math.IsInf(v, 0) }

func toFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	}
	return 0
}

func toInt(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}


// validateLineItems: minimal 1 produk, produk unik, qty bilangan bulat > 0 (0 ditolak), harga >= 0.
// Dipakai bersama oleh Purchase Order dan Sales Order.
func validateLineItems(items []poItemInput) string {
	if len(items) == 0 {
		return "minimal 1 produk harus dipilih"
	}
	if len(items) > 200 {
		return "maksimal 200 produk per dokumen"
	}
	seen := make(map[string]bool, len(items))
	for i := range items {
		it := &items[i]
		n := i + 1
		it.ProductID = strings.TrimSpace(it.ProductID)
		switch {
		case it.ProductID == "" || strings.Contains(it.ProductID, "/"):
			return fmt.Sprintf("item #%d: produk tidak valid", n)
		case seen[it.ProductID]:
			return fmt.Sprintf("item #%d: produk yang sama dipilih lebih dari sekali", n)
		case it.Qty == 0:
			return fmt.Sprintf("item #%d: qty tidak boleh 0", n)
		case badNumber(it.Qty) || it.Qty < 0 || it.Qty != math.Trunc(it.Qty) || it.Qty > 1_000_000:
			return fmt.Sprintf("item #%d: qty harus bilangan bulat lebih dari 0", n)
		case it.Price != nil && (badNumber(*it.Price) || *it.Price < 0):
			return fmt.Sprintf("item #%d: harga tidak boleh negatif", n)
		}
		seen[it.ProductID] = true
	}
	return ""
}

// nextCounter menaikkan counter atomik (dalam transaksi) dan mengembalikan nilai barunya.
func nextCounter(tx *firestore.Transaction, ref *firestore.DocumentRef) (int64, error) {
	next := int64(1)
	snap, err := tx.Get(ref)
	switch {
	case err == nil:
		next = toInt(snap.Data()["last"]) + 1
	case !isNotFound(err):
		return 0, err
	}
	return next, tx.Set(ref, map[string]any{"last": next})
}

// buildLineItems membaca produk dari Firestore, mengambil snapshot nama/SKU/tipe,
// dan menghitung subtotal di server (total dari klien tidak dipercaya).
// Mengembalikan (items, subtotal, pesanValidasi, error).
func (h *Handler) buildLineItems(ctx context.Context, in []poItemInput) ([]map[string]any, float64, string, error) {
	refs := make([]*firestore.DocumentRef, len(in))
	for i, it := range in {
		refs[i] = h.FS.Collection("products").Doc(it.ProductID)
	}
	snaps, err := h.FS.GetAll(ctx, refs)
	if err != nil {
		return nil, 0, "", err
	}

	items := make([]map[string]any, 0, len(in))
	var subtotal float64
	for i, it := range in {
		s := snaps[i]
		if !s.Exists() {
			return nil, 0, fmt.Sprintf("item #%d: produk tidak ditemukan (mungkin sudah dihapus)", i+1), nil
		}
		d := s.Data()
		name, _ := d["name"].(string)
		sku, _ := d["sku"].(string)
		ptype, _ := d["productType"].(string)

		price := toFloat(d["price"])
		if it.Price != nil {
			price = *it.Price
		}
		qty := int64(it.Qty)
		line := round2(float64(qty) * price)
		subtotal += line

		items = append(items, map[string]any{
			"productId":   it.ProductID,
			"name":        name,
			"sku":         sku,
			"productType": ptype,
			"qty":         qty,
			"price":       price,
			"subtotal":    line,
		})
	}
	return items, round2(subtotal), "", nil
}

