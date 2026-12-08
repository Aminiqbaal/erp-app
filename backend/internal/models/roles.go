package models

import "strings"

const (
	RoleSuperAdmin = "super_admin"
	RoleAdmin      = "admin"
	RoleStaff      = "staff"
	RoleManager    = "manager"
	RoleKaryawan   = "karyawan"
)

// RoleIDs memetakan nama role ke role_id yang disimpan di koleksi users.
var RoleIDs = map[string]int64{
	RoleSuperAdmin: 1,
	RoleAdmin:      2,
	RoleStaff:      3,
	RoleManager:    4,
	RoleKaryawan:   5,
}

// NormalizeRole menyeragamkan "Super Admin", "super-admin", dst. menjadi "super_admin"
// (FE lama menyimpan kedua bentuk).
func NormalizeRole(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.NewReplacer(" ", "_", "-", "_").Replace(s)
}

func ValidRole(name string) bool {
	_, ok := RoleIDs[name]
	return ok
}

func IsAdminRole(name string) bool {
	return name == RoleSuperAdmin || name == RoleAdmin
}

// Status akun pada koleksi users. Dokumen lama tanpa field status dianggap aktif.
const (
	StatusActive   = "active"   // dapat memakai sistem
	StatusPending  = "pending"  // mendaftar sendiri, menunggu persetujuan Super Admin
	StatusRejected = "rejected" // pendaftaran ditolak
	StatusInactive = "inactive" // dinonaktifkan Super Admin (pengganti "hapus")
)

func NormalizeStatus(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return StatusActive
	}
	return s
}
