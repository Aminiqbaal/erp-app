package handlers

import (
	"net/http"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

type productTypeInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (in *productTypeInput) validate() string {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" {
		return "nama tipe produk wajib diisi"
	}
	if len(in.Name) > 100 || len(in.Description) > 500 {
		return "nama maksimal 100 karakter, deskripsi maksimal 500 karakter"
	}
	return ""
}

// ListProductTypes: GET /api/product-types
func (h *Handler) ListProductTypes(w http.ResponseWriter, r *http.Request) {
	it := h.FS.Collection("product_type").Documents(r.Context())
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
		out = append(out, snapToMap(snap))
	}
	writeJSON(w, http.StatusOK, out)
}

// nameTaken memeriksa apakah nama tipe sudah dipakai dokumen lain.
func (h *Handler) typeNameTaken(r *http.Request, name, excludeID string) (bool, error) {
	it := h.FS.Collection("product_type").Where("name", "==", name).Limit(2).Documents(r.Context())
	defer it.Stop()
	for {
		snap, err := it.Next()
		if err == iterator.Done {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if snap.Ref.ID != excludeID {
			return true, nil
		}
	}
}

// CreateProductType: POST /api/product-types
func (h *Handler) CreateProductType(w http.ResponseWriter, r *http.Request) {
	var in productTypeInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	taken, err := h.typeNameTaken(r, in.Name, "")
	if err != nil {
		serverError(w, err)
		return
	}
	if taken {
		writeError(w, http.StatusConflict, "nama tipe produk sudah ada")
		return
	}
	now := time.Now()
	ref, _, err := h.FS.Collection("product_type").Add(r.Context(), map[string]any{
		"name": in.Name, "description": in.Description,
		"createdAt": now, "createdBy": middleware.FromContext(r.Context()).UID,
	})
	if err != nil {
		serverError(w, err)
		return
	}
	snap, err := ref.Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, snapToMap(snap))
}

// UpdateProductType: PUT /api/product-types/{id}.
// Karena products menyimpan nama tipe (bukan ID), perubahan nama ikut dipropagasi ke products.
func (h *Handler) UpdateProductType(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in productTypeInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref := h.FS.Collection("product_type").Doc(id)
	old, err := ref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "tipe produk tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	oldName, _ := old.Data()["name"].(string)
	if oldName != in.Name {
		taken, err := h.typeNameTaken(r, in.Name, id)
		if err != nil {
			serverError(w, err)
			return
		}
		if taken {
			writeError(w, http.StatusConflict, "nama tipe produk sudah ada")
			return
		}
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "name", Value: in.Name},
		{Path: "description", Value: in.Description},
		{Path: "updatedAt", Value: time.Now()},
	}); err != nil {
		serverError(w, err)
		return
	}
	if oldName != in.Name && oldName != "" {
		if err := h.renameTypeInProducts(r, oldName, in.Name); err != nil {
			serverError(w, err)
			return
		}
	}
	snap, err := ref.Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapToMap(snap))
}

func (h *Handler) renameTypeInProducts(r *http.Request, oldName, newName string) error {
	it := h.FS.Collection("products").Where("productType", "==", oldName).Documents(r.Context())
	defer it.Stop()
	bw := h.FS.BulkWriter(r.Context())
	var jobs []*firestore.BulkWriterJob
	for {
		snap, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			bw.End()
			return err
		}
		job, err := bw.Update(snap.Ref, []firestore.Update{{Path: "productType", Value: newName}})
		if err != nil {
			bw.End()
			return err
		}
		jobs = append(jobs, job)
	}
	bw.End()
	for _, j := range jobs {
		if _, err := j.Results(); err != nil {
			return err
		}
	}
	return nil
}

// DeleteProductType: DELETE /api/product-types/{id} — ditolak bila masih dipakai produk.
func (h *Handler) DeleteProductType(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ref := h.FS.Collection("product_type").Doc(id)
	snap, err := ref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "tipe produk tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	name, _ := snap.Data()["name"].(string)
	it := h.FS.Collection("products").Where("productType", "==", name).Limit(1).Documents(r.Context())
	defer it.Stop()
	if _, err := it.Next(); err == nil {
		writeError(w, http.StatusConflict, "tipe produk masih dipakai oleh produk lain")
		return
	} else if err != iterator.Done {
		serverError(w, err)
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
