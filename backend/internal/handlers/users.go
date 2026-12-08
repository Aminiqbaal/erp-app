package handlers

import (
	"net/http"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
	"erp-backend/internal/models"
)

var firestoreMergeAll = firestore.MergeAll

// ListUsers: GET /api/users (admin).
func (h *Handler) ListUsers(w http.ResponseWriter, r *http.Request) {
	it := h.FS.Collection("users").Documents(r.Context())
	defer it.Stop()
	out := []map[string]any{}
	for {
		snap, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			serverError(w, err)
			return
		}
		m := snapToMap(snap)
		m["status"] = models.NormalizeStatus(strField(m, "status"))
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, out)
}

// UpdateUser: PUT /api/users/{id} (super_admin) — ubah nama dan/atau role.
func (h *Handler) UpdateUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Name     *string `json:"name"`
		RoleName *string `json:"role_name"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	caller := middleware.FromContext(r.Context())
	ups := []firestore.Update{}
	if req.Name != nil {
		n := strings.TrimSpace(*req.Name)
		if n == "" {
			writeError(w, http.StatusBadRequest, "nama tidak boleh kosong")
			return
		}
		ups = append(ups, firestore.Update{Path: "name", Value: n})
	}
	if req.RoleName != nil {
		role := models.NormalizeRole(*req.RoleName)
		if !models.ValidRole(role) {
			writeError(w, http.StatusBadRequest, "role tidak valid (super_admin, admin, staff, manager, karyawan)")
			return
		}
		if id == caller.UID && role != models.RoleSuperAdmin {
			writeError(w, http.StatusBadRequest, "tidak dapat menurunkan role akun sendiri")
			return
		}
		ups = append(ups,
			firestore.Update{Path: "role_name", Value: role},
			firestore.Update{Path: "role_id", Value: models.RoleIDs[role]})
	}
	if len(ups) == 0 {
		writeError(w, http.StatusBadRequest, "tidak ada perubahan")
		return
	}
	ref := h.FS.Collection("users").Doc(id)
	if _, err := ref.Update(r.Context(), ups); err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "user tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	snap, err := ref.Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapToMap(snap))
}

// DeleteUser: DELETE /api/users/{id} (super_admin).
// "Hapus" = NONAKTIFKAN: akun tidak dihapus, hanya ditandai inactive (data & riwayat tetap ada) dan
// tidak bisa login/memakai API. Dapat diaktifkan kembali lewat POST /api/users/{id}/activate.
func (h *Handler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	caller := middleware.FromContext(r.Context())
	if id == caller.UID {
		writeError(w, http.StatusBadRequest, "tidak dapat menonaktifkan akun sendiri")
		return
	}
	ref := h.FS.Collection("users").Doc(id)
	snap, err := ref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "user tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	if models.NormalizeStatus(strField(snap.Data(), "status")) == models.StatusInactive {
		writeError(w, http.StatusConflict, "akun sudah nonaktif")
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "status", Value: models.StatusInactive},
		{Path: "deactivated_at", Value: time.Now()},
		{Path: "deactivated_by", Value: caller.UID},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.setAuthDisabled(r.Context(), id, true)
	_ = h.Auth.RevokeRefreshTokens(r.Context(), id)
	h.writeUser(w, r, ref, http.StatusOK)
}

// ActivateUser: POST /api/users/{id}/activate (super_admin) — aktifkan kembali akun nonaktif.
func (h *Handler) ActivateUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ref := h.FS.Collection("users").Doc(id)
	snap, err := ref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "user tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	if models.NormalizeStatus(strField(snap.Data(), "status")) != models.StatusInactive {
		writeError(w, http.StatusConflict, "hanya akun nonaktif yang bisa diaktifkan kembali")
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "status", Value: models.StatusActive},
		{Path: "reactivated_at", Value: time.Now()},
		{Path: "reactivated_by", Value: middleware.FromContext(r.Context()).UID},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.setAuthDisabled(r.Context(), id, false)
	h.writeUser(w, r, ref, http.StatusOK)
}
