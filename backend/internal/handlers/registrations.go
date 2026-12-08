package handlers

import (
	"context"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"firebase.google.com/go/v4/auth"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
	"erp-backend/internal/models"
)

// Persetujuan pendaftaran user (super_admin). Pendaftar mandiri berstatus "pending" tanpa role;
// Super Admin menyetujui sambil memilih role, atau menolak.

// setAuthDisabled mengaktifkan/menonaktifkan akun Firebase Auth (best effort: akses sebenarnya
// sudah diblokir middleware lewat status di Firestore).
func (h *Handler) setAuthDisabled(ctx context.Context, uid string, disabled bool) {
	if _, err := h.Auth.UpdateUser(ctx, uid, (&auth.UserToUpdate{}).Disabled(disabled)); err != nil && !isAuthNotFound(err) {
		log.Printf("peringatan: gagal mengubah status Firebase Auth %s: %v", uid, err)
	}
}

// ListRegistrations: GET /api/registrations?status=pending|rejected|all (default pending)
func (h *Handler) ListRegistrations(w http.ResponseWriter, r *http.Request) {
	filter := r.URL.Query().Get("status")
	if filter != "rejected" && filter != "all" {
		filter = models.StatusPending
	}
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
		st := models.NormalizeStatus(strField(snap.Data(), "status"))
		if st != models.StatusPending && st != models.StatusRejected {
			continue
		}
		if filter != "all" && st != filter {
			continue
		}
		m := snapToMap(snap)
		m["status"] = st
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ti, _ := out[i]["created_at"].(time.Time)
		tj, _ := out[j]["created_at"].(time.Time)
		return ti.After(tj)
	})
	writeJSON(w, http.StatusOK, out)
}

// ApproveRegistration: POST /api/registrations/{id}/approve {role_name}
// Menyetujui pendaftar (pending) atau menyetujui ulang yang pernah ditolak, dengan role pilihan Super Admin.
func (h *Handler) ApproveRegistration(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RoleName string `json:"role_name"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	role := models.NormalizeRole(req.RoleName)
	if !models.ValidRole(role) {
		writeError(w, http.StatusBadRequest, "pilih role yang valid (super_admin, admin, staff, manager, karyawan)")
		return
	}
	id := r.PathValue("id")
	ref := h.FS.Collection("users").Doc(id)
	snap, err := ref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "pendaftar tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	if st := models.NormalizeStatus(strField(snap.Data(), "status")); st != models.StatusPending && st != models.StatusRejected {
		writeError(w, http.StatusConflict, "akun ini tidak sedang menunggu persetujuan")
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "status", Value: models.StatusActive},
		{Path: "role_name", Value: role},
		{Path: "role_id", Value: models.RoleIDs[role]},
		{Path: "approved_by", Value: middleware.FromContext(r.Context()).UID},
		{Path: "approved_at", Value: time.Now()},
		{Path: "rejection_note", Value: firestore.Delete},
	}, firestore.LastUpdateTime(snap.UpdateTime)); err != nil {
		writeTxError(w, err, "pendaftar tidak ditemukan")
		return
	}
	h.setAuthDisabled(r.Context(), id, false)
	h.writeUser(w, r, ref, http.StatusOK)
}

// RejectRegistration: POST /api/registrations/{id}/reject {note?}
func (h *Handler) RejectRegistration(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	note := strings.TrimSpace(req.Note)
	if len(note) > 500 {
		writeError(w, http.StatusBadRequest, "catatan maksimal 500 karakter")
		return
	}
	ref := h.FS.Collection("users").Doc(r.PathValue("id"))
	snap, err := ref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "pendaftar tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	if models.NormalizeStatus(strField(snap.Data(), "status")) != models.StatusPending {
		writeError(w, http.StatusConflict, "hanya pendaftar berstatus pending yang bisa ditolak")
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "status", Value: models.StatusRejected},
		{Path: "rejection_note", Value: note},
		{Path: "rejected_by", Value: middleware.FromContext(r.Context()).UID},
		{Path: "rejected_at", Value: time.Now()},
	}, firestore.LastUpdateTime(snap.UpdateTime)); err != nil {
		writeTxError(w, err, "pendaftar tidak ditemukan")
		return
	}
	h.writeUser(w, r, ref, http.StatusOK)
}

// writeUser menulis dokumen user terbaru (dengan status ternormalisasi).
func (h *Handler) writeUser(w http.ResponseWriter, r *http.Request, ref *firestore.DocumentRef, code int) {
	snap, err := ref.Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	m := snapToMap(snap)
	m["status"] = models.NormalizeStatus(strField(m, "status"))
	writeJSON(w, code, m)
}
