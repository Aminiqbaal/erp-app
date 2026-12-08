package handlers

import (
	"net/http"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Modul yang boleh punya pengaturan layout (sesuai kunci di FE: `${uid}_products`, `${uid}_product_type`).
var settingsModules = map[string]bool{"products": true, "product_type": true}

type moduleSettingsInput struct {
	CustomAttributes *[]string          `json:"customAttributes"`
	FieldWidths      *map[string]string `json:"fieldWidths"`
	CustomFieldWidth *map[string]string `json:"customFieldWidths"`
	FieldOrder       *[]string          `json:"fieldOrder"`
}

func (h *Handler) settingsRef(r *http.Request, module string) *firestore.DocumentRef {
	u := middleware.FromContext(r.Context())
	return h.FS.Collection("module_settings").Doc(u.UID + "_" + module)
}

// GetModuleSettings: GET /api/module-settings/{module} — {} bila belum pernah disimpan.
func (h *Handler) GetModuleSettings(w http.ResponseWriter, r *http.Request) {
	module := r.PathValue("module")
	if !settingsModules[module] {
		writeError(w, http.StatusNotFound, "modul tidak dikenal")
		return
	}
	snap, err := h.settingsRef(r, module).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeJSON(w, http.StatusOK, map[string]any{})
			return
		}
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap.Data())
}

// PutModuleSettings: PUT /api/module-settings/{module}.
// Hanya field yang dikirim yang diganti (nilainya diganti utuh, bukan digabung per-key).
func (h *Handler) PutModuleSettings(w http.ResponseWriter, r *http.Request) {
	module := r.PathValue("module")
	if !settingsModules[module] {
		writeError(w, http.StatusNotFound, "modul tidak dikenal")
		return
	}
	var in moduleSettingsInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	data := map[string]any{}
	var paths []firestore.FieldPath
	add := func(key string, v any) {
		data[key] = v
		paths = append(paths, firestore.FieldPath{key})
	}
	if in.CustomAttributes != nil {
		add("customAttributes", *in.CustomAttributes)
	}
	if in.FieldWidths != nil {
		add("fieldWidths", *in.FieldWidths)
	}
	if in.CustomFieldWidth != nil {
		add("customFieldWidths", *in.CustomFieldWidth)
	}
	if in.FieldOrder != nil {
		add("fieldOrder", *in.FieldOrder)
	}
	if len(paths) == 0 {
		writeError(w, http.StatusBadRequest, "tidak ada pengaturan yang dikirim")
		return
	}
	if _, err := h.settingsRef(r, module).Set(r.Context(), data, firestore.Merge(paths...)); err != nil {
		serverError(w, err)
		return
	}
	h.GetModuleSettings(w, r)
}
