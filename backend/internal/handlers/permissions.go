package handlers

import (
	"context"
	"net/http"
	"sync"
	"time"

	"erp-backend/internal/middleware"
	"erp-backend/internal/models"
)

// Hak akses menu per role. Super Admin mengatur lewat modul Roles.
//   - Menu "bisa diatur" (menuModules): Super Admin memilih menu/modul apa yang boleh dipakai tiap role.
//     Disimpan di role_permissions/{role}; tanpa dokumen => memakai defaultRoleMenus.
//   - Menu sistem (systemMenus): tetap, tidak bisa diatur (Users: admin+super_admin;
//     User Registration & Roles: hanya super_admin).
//   - super_admin selalu memiliki semua menu sehingga tidak mungkin terkunci.
// Penegakan di server lewat h.can(...) pada route; FE hanya menyembunyikan menu.

const colRolePerms = "role_permissions"

type menuItem struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type menuModule struct {
	Key   string     `json:"key"`
	Label string     `json:"label"`
	Items []menuItem `json:"items"`
}

type systemMenu struct {
	ID    string   `json:"id"`
	Label string   `json:"label"`
	Roles []string `json:"roles"`
}

var menuModules = []menuModule{
	{Key: "sales", Label: "Modul Sales & Distribution", Items: []menuItem{
		{ID: "customers", Label: "Customer Management"},
		{ID: "sd-quotations", Label: "Quotation"},
		{ID: "sales-orders", Label: "Sales Order"},
		{ID: "sd-pricing", Label: "Pricing & Discount"},
		{ID: "sd-delivery", Label: "Delivery Order"},
		{ID: "sd-invoices", Label: "Sales Invoice"},
		{ID: "sd-returns", Label: "Return & Credit Note"},
		{ID: "sd-reports", Label: "Sales Performance Report"},
		{ID: "so-templates", Label: "Template Report SO"},
	}},
	{Key: "crm", Label: "Modul CRM", Items: []menuItem{
		{ID: "crm-leads", Label: "Lead & Prospect"},
		{ID: "crm-contacts", Label: "Customer Contact History"},
		{ID: "crm-pipeline", Label: "Sales Pipeline"},
		{ID: "crm-tickets", Label: "Customer Service & Complaint"},
		{ID: "crm-campaigns", Label: "Campaign Management"},
		{ID: "crm-retention", Label: "Customer Retention"},
	}},
	{Key: "pm", Label: "Modul Project Management", Items: []menuItem{
		{ID: "pm-projects", Label: "Project Planning"},
		{ID: "pm-tasks", Label: "Task & Milestone"},
		{ID: "pm-resources", Label: "Resource Allocation"},
		{ID: "pm-budget", Label: "Project Budgeting"},
		{ID: "pm-costs", Label: "Cost Tracking"},
		{ID: "pm-progress", Label: "Progress Monitoring"},
		{ID: "pm-profit", Label: "Project Profitability"},
	}},
	{Key: "bi", Label: "Modul Reporting & BI", Items: []menuItem{
		{ID: "bi-dashboard", Label: "Dashboard KPI"},
		{ID: "bi-ops", Label: "Operational Reports"},
		{ID: "bi-finance", Label: "Financial Reports"},
		{ID: "bi-sales-inv", Label: "Sales & Inventory Reports"},
		{ID: "bi-analytics", Label: "Data Analytics"},
		{ID: "bi-budget", Label: "Budget vs Actual"},
		{ID: "bi-export", Label: "Export & Scheduled Reports"},
	}},
	{Key: "procurement", Label: "Modul Procurement & Purchasing", Items: []menuItem{
		{ID: "proc-requisitions", Label: "Purchase Requisition"},
		{ID: "proc-rfq", Label: "RFQ & Penawaran"},
		{ID: "proc-suppliers", Label: "Master Supplier"},
		{ID: "purchase-orders", Label: "Purchase Order"},
		{ID: "proc-receipts", Label: "Goods Receipt"},
		{ID: "proc-invoices", Label: "Purchase Invoice"},
		{ID: "proc-approvals", Label: "Approval & Budget Control"},
		{ID: "proc-budget", Label: "Anggaran & Aturan Approval"},
		{ID: "po-templates", Label: "Template Report PO"},
	}},
	{Key: "logistics", Label: "Modul Logistics & Supply Chain", Items: []menuItem{
		{ID: "log-shipments", Label: "Shipment & Delivery Planning"},
		{ID: "log-transport", Label: "Transportation Management"},
		{ID: "log-fleet", Label: "Fleet Management"},
		{ID: "log-tracking", Label: "Shipment Tracking"},
		{ID: "log-forecast", Label: "Demand Forecasting"},
		{ID: "log-leadtime", Label: "Supplier Lead Time"},
		{ID: "log-monitor", Label: "Supply Chain Monitoring"},
	}},
	{Key: "inventory", Label: "Modul Inventory & Warehouse", Items: []menuItem{
		{ID: "products", Label: "Products (Master Barang)"},
		{ID: "product-type", Label: "Products Type"},
		{ID: "inv-warehouse", Label: "Warehouse & Bin Location"},
		{ID: "inv-stock", Label: "Stock In / Stock Out"},
		{ID: "inv-transfer", Label: "Stock Transfer Antar-Gudang"},
		{ID: "inv-count", Label: "Stock Opname"},
		{ID: "inv-valuation", Label: "Inventory Valuation"},
		{ID: "inv-lots", Label: "Lot/Batch & Serial Number"},
		{ID: "inv-reorder", Label: "Reorder Point & Replenishment"},
	}},
	{Key: "finance", Label: "Modul Finance & Accounting", Items: []menuItem{
		{ID: "fin-gl", Label: "General Ledger (GL)"},
		{ID: "fin-apar", Label: "Accounts Payable & Receivable"},
		{ID: "fin-cash", Label: "Cash & Bank Management"},
		{ID: "fin-budget", Label: "Budgeting & Financial Reporting"},
		{ID: "fin-tax", Label: "Tax Management"},
		{ID: "fin-assets", Label: "Asset Management & Depreciation"},
		{ID: "fin-closing", Label: "Financial Closing & Reconciliation"},
	}},
	{Key: "manufacturing", Label: "Modul Manufacturing & Production", Items: []menuItem{
		{ID: "mfg-bom", Label: "Bill of Materials (BOM)"},
		{ID: "mfg-mrp", Label: "Material Requirements Planning (MRP)"},
		{ID: "mfg-planning", Label: "Production Planning"},
		{ID: "mfg-orders", Label: "Work Order & Production Order"},
		{ID: "mfg-workcenter", Label: "Work Center Management"},
		{ID: "mfg-quality", Label: "Quality Control"},
		{ID: "mfg-costing", Label: "Production Costing & Scrap"},
	}},
	{Key: "hr-employee", Label: "HR – Employee Database", Items: []menuItem{
		{ID: "employees", Label: "Master Karyawan & Organisasi"},
	}},
	{Key: "hr-recruit", Label: "HR – Recruitment & Onboarding", Items: []menuItem{
		{ID: "manpower-requests", Label: "Permintaan Tenaga Kerja"},
		{ID: "recruitment", Label: "Lowongan & Pipeline Kandidat"},
		{ID: "onboarding", Label: "Onboarding"},
	}},
	{Key: "hr-attendance", Label: "HR – Attendance & Shift", Items: []menuItem{
		{ID: "attendance", Label: "Absensi Saya"},
		{ID: "attendance-manage", Label: "Kelola Kehadiran & Shift"},
	}},
	{Key: "hr-leave", Label: "HR – Leave Management", Items: []menuItem{
		{ID: "leave", Label: "Cuti"},
	}},
	{Key: "hr-payroll", Label: "HR – Payroll & Benefits", Items: []menuItem{
		{ID: "payroll", Label: "Penggajian"},
		{ID: "payslips", Label: "Slip Gaji Saya"},
		{ID: "cash-advances", Label: "Kas Bon (Piutang)"},
	}},
}

var systemMenus = []systemMenu{
	{ID: "users", Label: "Users", Roles: []string{models.RoleSuperAdmin, models.RoleAdmin}},
	{ID: "user-registrations", Label: "User Registration", Roles: []string{models.RoleSuperAdmin}},
	{ID: "roles", Label: "Roles", Roles: []string{models.RoleSuperAdmin}},
}

// Urutan role untuk tampilan & label.
var roleOrder = []string{models.RoleSuperAdmin, models.RoleAdmin, models.RoleManager, models.RoleStaff, models.RoleKaryawan}

var roleLabels = map[string]string{
	models.RoleSuperAdmin: "Super Admin",
	models.RoleAdmin:      "Admin",
	models.RoleManager:    "Manager",
	models.RoleStaff:      "Staff",
	models.RoleKaryawan:   "Karyawan",
}

// allMenuIDs: semua id menu yang bisa diatur, urut seperti katalog.
var allMenuIDs = func() []string {
	var ids []string
	for _, m := range menuModules {
		for _, it := range m.Items {
			ids = append(ids, it.ID)
		}
	}
	return ids
}()

// defaultRoleMenus = perilaku bawaan (sebelum ada pengaturan kustom).
var defaultRoleMenus = map[string][]string{
	models.RoleAdmin: allMenuIDs,
	models.RoleManager: {
		"products", "product-type", "customers", "sd-quotations", "sales-orders", "sd-pricing", "sd-delivery", "sd-invoices", "sd-returns", "sd-reports", "crm-leads", "crm-contacts", "crm-pipeline", "crm-tickets", "crm-campaigns", "crm-retention", "pm-projects", "pm-tasks", "pm-resources", "pm-budget", "pm-costs", "pm-progress", "pm-profit", "bi-dashboard", "bi-ops", "bi-finance", "bi-sales-inv", "bi-analytics", "bi-budget", "bi-export", "so-templates", "purchase-orders", "po-templates",
		"proc-requisitions", "proc-rfq", "proc-suppliers", "proc-receipts", "proc-invoices", "proc-approvals",
		"log-shipments", "log-transport", "log-fleet", "log-tracking", "log-forecast", "log-leadtime", "log-monitor",
		"inv-warehouse", "inv-stock", "inv-transfer", "inv-count", "inv-valuation", "inv-lots", "inv-reorder",
		"mfg-bom", "mfg-mrp", "mfg-planning", "mfg-orders", "mfg-workcenter", "mfg-quality", "mfg-costing",
		"fin-gl", "fin-apar", "fin-cash", "fin-budget", "fin-tax", "fin-assets", "fin-closing",
		"employees", "manpower-requests", "recruitment", "onboarding", "attendance", "attendance-manage",
		"leave", "payroll", "payslips", "cash-advances",
	},
	models.RoleStaff: {
		"products", "product-type", "customers", "sd-quotations", "sales-orders", "sd-delivery", "sd-returns", "crm-leads", "crm-contacts", "crm-pipeline", "crm-tickets", "pm-tasks", "pm-resources", "pm-progress", "bi-dashboard", "bi-ops", "bi-sales-inv", "so-templates", "purchase-orders", "po-templates",
		"proc-requisitions", "proc-rfq", "proc-suppliers", "proc-receipts",
		"log-shipments", "log-transport", "log-fleet", "log-tracking",
		"inv-warehouse", "inv-stock", "inv-transfer", "inv-count", "inv-lots", "inv-reorder",
		"mfg-bom", "mfg-mrp", "mfg-planning", "mfg-orders", "mfg-workcenter", "mfg-quality",
		"manpower-requests", "attendance", "leave", "payslips",
	},
	models.RoleKaryawan: {"attendance", "leave", "payslips", "cash-advances"},
}

func isConfigurableMenu(id string) bool {
	for _, v := range allMenuIDs {
		if v == id {
			return true
		}
	}
	return false
}

type permEntry struct {
	set map[string]bool
	at  time.Time
}

const permTTL = 15 * time.Second

var (
	permMu    sync.RWMutex
	permCache = map[string]permEntry{}
)

func invalidatePerms(role string) {
	permMu.Lock()
	delete(permCache, role)
	permMu.Unlock()
}

// rolePermDoc membaca pengaturan kustom role; exists=false bila belum pernah diatur.
func (h *Handler) rolePermDoc(ctx context.Context, role string) (menus []string, exists bool, err error) {
	snap, err := h.FS.Collection(colRolePerms).Doc(role).Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	raw, _ := snap.Data()["menus"].([]any)
	for _, v := range raw {
		if s, ok := v.(string); ok && isConfigurableMenu(s) {
			menus = append(menus, s)
		}
	}
	return menus, true, nil
}

// configuredMenus: himpunan id menu (yang bisa diatur) yang diizinkan untuk role. Di-cache singkat.
func (h *Handler) configuredMenus(ctx context.Context, role string) (map[string]bool, error) {
	if role == models.RoleSuperAdmin {
		set := make(map[string]bool, len(allMenuIDs))
		for _, id := range allMenuIDs {
			set[id] = true
		}
		return set, nil
	}
	permMu.RLock()
	e, ok := permCache[role]
	permMu.RUnlock()
	if ok && time.Since(e.at) < permTTL {
		return e.set, nil
	}
	if !models.ValidRole(role) {
		return map[string]bool{}, nil
	}
	menus, exists, err := h.rolePermDoc(ctx, role)
	if err != nil {
		return nil, err
	}
	if !exists {
		menus = defaultRoleMenus[role]
	}
	set := make(map[string]bool, len(menus))
	for _, id := range menus {
		set[id] = true
	}
	permMu.Lock()
	permCache[role] = permEntry{set: set, at: time.Now()}
	permMu.Unlock()
	return set, nil
}

// roleMenus: daftar id menu untuk FE (menu bisa-diatur sesuai katalog + menu sistem untuk role itu).
func (h *Handler) roleMenus(ctx context.Context, role string) ([]string, error) {
	set, err := h.configuredMenus(ctx, role)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, id := range allMenuIDs {
		if set[id] {
			out = append(out, id)
		}
	}
	for _, sm := range systemMenus {
		for _, r := range sm.Roles {
			if r == role {
				out = append(out, sm.ID)
			}
		}
	}
	return out, nil
}

// can mengizinkan request bila role pemanggil memiliki SALAH SATU menu yang disebut.
// Contoh: h.can("customers", "sales-orders") — data customer dibutuhkan juga oleh form Sales Order.
func (h *Handler) Can(keys ...string) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			u := middleware.FromContext(r.Context())
			if u == nil || u.RoleName == "" {
				writeError(w, http.StatusForbidden, "akses ditolak: akun belum memiliki role")
				return
			}
			set, err := h.configuredMenus(r.Context(), u.RoleName)
			if err != nil {
				serverError(w, err)
				return
			}
			for _, k := range keys {
				if set[k] {
					next(w, r)
					return
				}
			}
			writeError(w, http.StatusForbidden, "akses ditolak: menu ini tidak diizinkan untuk role Anda")
		}
	}
}
