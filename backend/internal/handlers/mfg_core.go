package handlers

import (
	"math"
	"strings"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Manufacturing & Production (Manufaktur) — helper bersama.
//
//	5.1 BOM                      mfg_bom.go        (menu mfg-bom)
//	5.2 MRP                      mfg_mrp.go        (menu mfg-mrp)
//	5.3 Production Planning      mfg_planning.go   (menu mfg-planning)
//	5.4 Work/Production Order    mfg_orders.go     (menu mfg-orders)
//	5.5 Work Center              mfg_workcenter.go (menu mfg-workcenter)
//	5.6 Quality Control          mfg_quality.go    (menu mfg-quality)
//	5.7 Costing & Scrap          mfg_costing.go    (menu mfg-costing)
//
// Pola sama dengan modul lain: akses menu diatur Super Admin lewat modul Roles (h.Can),
// aksi persetujuan dibatasi role Manager/Admin/Super Admin, dan setiap dokumen punya history.
var MfgMenus = []string{"mfg-bom", "mfg-mrp", "mfg-planning", "mfg-orders", "mfg-workcenter", "mfg-quality", "mfg-costing"}

// Koleksi Firestore modul Manufaktur.
const (
	colProdOrders  = "production_orders"
	colWorkCenters = "work_centers"
)

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

// validQty4: jumlah positif (boleh pecahan hingga 4 desimal) dan wajar.
func validQty4(v float64) bool { return !badNumber(v) && v > 0 && v <= 1_000_000_000 }

func validUoM(s string) bool { return s != "" && len(s) <= 20 && !strings.ContainsAny(s, "/\n\t") }

// mfgApprover: yang berwenang menyetujui dokumen manufaktur.
func mfgApprover(u *middleware.User) bool { return u != nil && (u.IsManager() || u.IsAdmin()) }

// peekCounter membaca counter tanpa menulis (agar beberapa counter dapat dibaca sebelum penulisan pertama
// di dalam satu transaksi Firestore). Mengembalikan nilai berikutnya.
func peekCounter(tx *firestore.Transaction, ref *firestore.DocumentRef) (int64, error) {
	snap, err := tx.Get(ref)
	switch {
	case err == nil:
		return toInt(snap.Data()["last"]) + 1, nil
	case isNotFound(err):
		return 1, nil
	}
	return 0, err
}

// productUnit: satuan master material bila ada di atribut kustom produk (uom / satuan / unit).
func productUnit(p map[string]any) string {
	cf, _ := p["customFields"].(map[string]any)
	for k, v := range cf {
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "uom", "satuan", "unit":
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}
