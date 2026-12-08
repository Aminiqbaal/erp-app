package handlers

import (
	"context"
	"net/http"
	"time"

	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
	"erp-backend/internal/models"
)

// Modul Roles (super_admin): atur menu/modul apa saja yang boleh dipakai tiap role.

// roleEntry menyusun data satu role untuk FE.
func (h *Handler) roleEntry(ctx context.Context, role string, userCount int) (map[string]any, error) {
	menus, custom, err := h.rolePermDoc(ctx, role)
	if err != nil {
		return nil, err
	}
	if !custom {
		menus = defaultRoleMenus[role]
	}
	if role == models.RoleSuperAdmin {
		menus, custom = allMenuIDs, false
	}
	if menus == nil {
		menus = []string{}
	}
	return map[string]any{
		"role":      role,
		"label":     roleLabels[role],
		"roleId":    models.RoleIDs[role],
		"menus":     menus,
		"custom":    custom,
		"locked":    role == models.RoleSuperAdmin,
		"userCount": userCount,
	}, nil
}

// activeUserCounts: jumlah user AKTIF per role.
func (h *Handler) activeUserCounts(ctx context.Context) (map[string]int, error) {
	it := h.FS.Collection("users").Documents(ctx)
	defer it.Stop()
	out := map[string]int{}
	for {
		snap, err := it.Next()
		if err == iterator.Done {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		d := snap.Data()
		if models.NormalizeStatus(strField(d, "status")) != models.StatusActive {
			continue
		}
		out[models.NormalizeRole(strField(d, "role_name"))]++
	}
}

// ListRoles: GET /api/roles (super_admin)
func (h *Handler) ListRoles(w http.ResponseWriter, r *http.Request) {
	counts, err := h.activeUserCounts(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	roles := make([]map[string]any, 0, len(roleOrder))
	for _, role := range roleOrder {
		e, err := h.roleEntry(r.Context(), role, counts[role])
		if err != nil {
			serverError(w, err)
			return
		}
		roles = append(roles, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"catalog": menuModules,
		"system":  systemMenus,
		"roles":   roles,
	})
}

func roleFromPath(r *http.Request) (string, bool) {
	role := models.NormalizeRole(r.PathValue("role"))
	return role, models.ValidRole(role)
}

// UpdateRole: PUT /api/roles/{role} {menus:[id,...]} (super_admin)
func (h *Handler) UpdateRole(w http.ResponseWriter, r *http.Request) {
	role, ok := roleFromPath(r)
	if !ok {
		writeError(w, http.StatusNotFound, "role tidak ditemukan")
		return
	}
	if role == models.RoleSuperAdmin {
		writeError(w, http.StatusBadRequest, "Super Admin selalu memiliki akses penuh dan tidak dapat diubah")
		return
	}
	var req struct {
		Menus []string `json:"menus"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	want := map[string]bool{}
	for _, id := range req.Menus {
		if !isConfigurableMenu(id) {
			writeError(w, http.StatusBadRequest, "menu tidak dikenal: "+id)
			return
		}
		want[id] = true
	}
	menus := []string{} // urut sesuai katalog, tanpa duplikat
	for _, id := range allMenuIDs {
		if want[id] {
			menus = append(menus, id)
		}
	}
	if _, err := h.FS.Collection(colRolePerms).Doc(role).Set(r.Context(), map[string]any{
		"menus":     menus,
		"updatedAt": time.Now(),
		"updatedBy": middleware.FromContext(r.Context()).UID,
	}); err != nil {
		serverError(w, err)
		return
	}
	invalidatePerms(role)
	h.writeRole(w, r, role)
}

// ResetRole: POST /api/roles/{role}/reset (super_admin) — kembali ke pengaturan bawaan.
func (h *Handler) ResetRole(w http.ResponseWriter, r *http.Request) {
	role, ok := roleFromPath(r)
	if !ok {
		writeError(w, http.StatusNotFound, "role tidak ditemukan")
		return
	}
	if role == models.RoleSuperAdmin {
		writeError(w, http.StatusBadRequest, "Super Admin selalu memiliki akses penuh dan tidak dapat diubah")
		return
	}
	if _, err := h.FS.Collection(colRolePerms).Doc(role).Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	invalidatePerms(role)
	h.writeRole(w, r, role)
}

func (h *Handler) writeRole(w http.ResponseWriter, r *http.Request, role string) {
	counts, err := h.activeUserCounts(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	e, err := h.roleEntry(r.Context(), role, counts[role])
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

// countByStatus: jumlah user dengan status tertentu (mis. pending untuk badge registrasi).
func (h *Handler) countByStatus(ctx context.Context, st string) (int, error) {
	it := h.FS.Collection("users").Where("status", "==", st).Documents(ctx)
	defer it.Stop()
	n := 0
	for {
		_, err := it.Next()
		if err == iterator.Done {
			return n, nil
		}
		if err != nil {
			return 0, err
		}
		n++
	}
}

