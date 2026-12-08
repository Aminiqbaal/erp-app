package handlers

import (
	"net/http"
	"strings"

	"erp-backend/internal/middleware"
	"erp-backend/internal/models"
)

// GetMe: GET /api/me. Bila akun Firebase Auth belum punya profil di Firestore, profil dibuat:
// super_admin (aktif) jika belum ada user sama sekali, selain itu "pending" tanpa role
// (menunggu persetujuan Super Admin).
// Respons ditambah: status, menus (id menu yang boleh diakses role ini), dan untuk super_admin
// pending_registrations (jumlah pendaftar menunggu).
func (h *Handler) GetMe(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	ref := h.FS.Collection("users").Doc(u.UID)
	snap, err := ref.Get(r.Context())
	if err != nil && !isNotFound(err) {
		serverError(w, err)
		return
	}
	if err != nil { // profil belum ada
		role, st := "", models.StatusPending
		empty, err := h.usersCollectionEmpty(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		if empty {
			role, st = models.RoleSuperAdmin, models.StatusActive
		}
		name := strings.Split(u.Email, "@")[0]
		if err := h.writeProfileWithStatus(r.Context(), u.UID, u.Email, name, role, st); err != nil {
			serverError(w, err)
			return
		}
		snap, err = ref.Get(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
	}

	m := snapToMap(snap)
	role := models.NormalizeRole(strField(m, "role_name"))
	st := models.NormalizeStatus(strField(m, "status"))
	m["status"] = st
	menus := []string{}
	if st == models.StatusActive && role != "" {
		menus, err = h.roleMenus(r.Context(), role)
		if err != nil {
			serverError(w, err)
			return
		}
	}
	m["menus"] = menus
	if st == models.StatusActive && role == models.RoleSuperAdmin {
		n, err := h.countByStatus(r.Context(), models.StatusPending)
		if err != nil {
			serverError(w, err)
			return
		}
		m["pending_registrations"] = n
	}
	writeJSON(w, http.StatusOK, m)
}

// UpdateMe: PUT /api/me — hanya nama yang boleh diubah sendiri. Role tidak bisa diubah lewat endpoint ini.
func (h *Handler) UpdateMe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "nama wajib diisi")
		return
	}
	u := middleware.FromContext(r.Context())
	if _, err := h.FS.Collection("users").Doc(u.UID).Set(r.Context(),
		map[string]any{"name": req.Name}, firestoreMergeAll); err != nil {
		serverError(w, err)
		return
	}
	h.GetMe(w, r)
}
