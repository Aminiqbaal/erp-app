package handlers

import (
	"context"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"firebase.google.com/go/v4/auth"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
	"erp-backend/internal/models"
)

type registerRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	RoleName string `json:"role_name"`
}

func (h *Handler) usersCollectionEmpty(ctx context.Context) (bool, error) {
	it := h.FS.Collection("users").Limit(1).Documents(ctx)
	defer it.Stop()
	_, err := it.Next()
	if err == iterator.Done {
		return true, nil
	}
	return false, err
}

func (h *Handler) writeProfile(ctx context.Context, uid, email, name, roleName string) error {
	return h.writeProfileWithStatus(ctx, uid, email, name, roleName, models.StatusActive)
}

func (h *Handler) writeProfileWithStatus(ctx context.Context, uid, email, name, roleName, st string) error {
	_, err := h.FS.Collection("users").Doc(uid).Set(ctx, map[string]any{
		"name":       name,
		"email":      email,
		"role_id":    models.RoleIDs[roleName], // 0 bila belum punya role (menunggu persetujuan)
		"role_name":  roleName,
		"status":     st,
		"created_at": time.Now(),
	})
	return err
}

// Register: POST /api/auth/register (publik).
//   - Pengguna pertama di sistem otomatis menjadi super_admin (aktif).
//   - Pemanggil super_admin membuat user langsung aktif; role boleh ditentukan (default staff).
//   - Pendaftar mandiri lainnya berstatus "pending" TANPA role sampai disetujui Super Admin
//     (role dari klien diabaikan). Persetujuan: POST /api/registrations/{id}/approve.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "nama wajib diisi")
		return
	}
	if _, err := mail.ParseAddress(req.Email); err != nil {
		writeError(w, http.StatusBadRequest, "format email tidak valid")
		return
	}
	if len(req.Password) < 6 {
		writeError(w, http.StatusBadRequest, "password minimal 6 karakter")
		return
	}

	role, st := "", models.StatusPending
	empty, err := h.usersCollectionEmpty(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	if empty {
		role, st = models.RoleSuperAdmin, models.StatusActive
	} else if caller := middleware.FromContext(r.Context()); caller != nil && caller.IsSuperAdmin() {
		role, st = models.RoleStaff, models.StatusActive
		if req.RoleName != "" {
			role = models.NormalizeRole(req.RoleName)
			if !models.ValidRole(role) {
				writeError(w, http.StatusBadRequest, "role tidak valid (super_admin, admin, staff, manager, karyawan)")
				return
			}
		}
	}

	rec, err := h.Auth.CreateUser(r.Context(), (&auth.UserToCreate{}).
		Email(req.Email).Password(req.Password).DisplayName(req.Name))
	if err != nil {
		if auth.IsEmailAlreadyExists(err) {
			writeError(w, http.StatusConflict, "email sudah terdaftar")
			return
		}
		serverError(w, err)
		return
	}
	if err := h.writeProfileWithStatus(r.Context(), rec.UID, req.Email, req.Name, role, st); err != nil {
		_ = h.Auth.DeleteUser(r.Context(), rec.UID) // rollback agar tidak ada akun tanpa profil
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": rec.UID, "name": req.Name, "email": req.Email,
		"role_id": models.RoleIDs[role], "role_name": role, "status": st,
	})
}

// Session: POST /api/auth/session — dipanggil FE setelah login untuk mencatat last_login.
func (h *Handler) Session(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	h.touchUser(w, r, u.UID, []firestore.Update{{Path: "last_login", Value: time.Now()}})
}

// Activity: POST /api/activity {"menu": "..."} — mencatat menu terakhir yang dibuka.
func (h *Handler) Activity(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Menu string `json:"menu"`
	}
	if err := decode(w, r, &req); err != nil || strings.TrimSpace(req.Menu) == "" {
		writeError(w, http.StatusBadRequest, "menu wajib diisi")
		return
	}
	if len(req.Menu) > 100 {
		req.Menu = req.Menu[:100]
	}
	u := middleware.FromContext(r.Context())
	h.touchUser(w, r, u.UID, []firestore.Update{{
		Path:  "last_activity",
		Value: map[string]any{"menu": req.Menu, "timestamp": time.Now()},
	}})
}

func (h *Handler) touchUser(w http.ResponseWriter, r *http.Request, uid string, ups []firestore.Update) {
	_, err := h.FS.Collection("users").Doc(uid).Update(r.Context(), ups)
	if err != nil && !isNotFound(err) { // profil belum ada: abaikan, dibuat saat GET /api/me
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
