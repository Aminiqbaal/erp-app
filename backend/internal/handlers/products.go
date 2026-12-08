package handlers

import (
	"math"
	"net/http"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

type productInput struct {
	Name         string            `json:"name"`
	SKU          string            `json:"sku"`
	ProductType  string            `json:"productType"`
	Price        float64           `json:"price"`
	Stock        float64           `json:"stock"`
	CustomFields map[string]string `json:"customFields"`
}

func (in *productInput) validate() string {
	in.Name = strings.TrimSpace(in.Name)
	in.SKU = strings.TrimSpace(in.SKU)
	in.ProductType = strings.TrimSpace(in.ProductType)
	switch {
	case in.Name == "":
		return "nama produk wajib diisi"
	case in.ProductType == "":
		return "tipe produk wajib diisi"
	case len(in.Name) > 200 || len(in.SKU) > 100:
		return "nama maksimal 200 karakter, SKU maksimal 100 karakter"
	case in.Price < 0 || math.IsNaN(in.Price) || math.IsInf(in.Price, 0):
		return "harga tidak boleh negatif"
	case in.Stock < 0 || in.Stock != math.Trunc(in.Stock):
		return "stok harus bilangan bulat >= 0"
	case len(in.CustomFields) > 50:
		return "maksimal 50 atribut kustom"
	}
	if in.CustomFields == nil {
		in.CustomFields = map[string]string{}
	}
	for k, v := range in.CustomFields {
		// nama field Firestore tidak boleh kosong; nilai kosong dibuang (perilaku sama dengan FE lama)
		if strings.TrimSpace(k) == "" {
			return "nama atribut kustom tidak boleh kosong"
		}
		if strings.TrimSpace(v) == "" {
			delete(in.CustomFields, k)
		}
	}
	return ""
}

// ListProducts: GET /api/products
func (h *Handler) ListProducts(w http.ResponseWriter, r *http.Request) {
	it := h.FS.Collection("products").Documents(r.Context())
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

// GetProduct: GET /api/products/{id}
func (h *Handler) GetProduct(w http.ResponseWriter, r *http.Request) {
	snap, err := h.FS.Collection("products").Doc(r.PathValue("id")).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "produk tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapToMap(snap))
}

func (h *Handler) skuTaken(r *http.Request, sku, excludeID string) (bool, error) {
	if sku == "" {
		return false, nil
	}
	it := h.FS.Collection("products").Where("sku", "==", sku).Limit(2).Documents(r.Context())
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

func (h *Handler) typeExists(r *http.Request, name string) (bool, error) {
	it := h.FS.Collection("product_type").Where("name", "==", name).Limit(1).Documents(r.Context())
	defer it.Stop()
	_, err := it.Next()
	if err == iterator.Done {
		return false, nil
	}
	return err == nil, err
}

// checkRefs memvalidasi relasi/keunikan; mengembalikan (status, pesan) bila gagal.
func (h *Handler) checkProductRefs(r *http.Request, in *productInput, excludeID string) (int, string, error) {
	ok, err := h.typeExists(r, in.ProductType)
	if err != nil {
		return 0, "", err
	}
	if !ok {
		return http.StatusBadRequest, "tipe produk tidak ditemukan", nil
	}
	taken, err := h.skuTaken(r, in.SKU, excludeID)
	if err != nil {
		return 0, "", err
	}
	if taken {
		return http.StatusConflict, "SKU sudah dipakai produk lain", nil
	}
	return 0, "", nil
}

// CreateProduct: POST /api/products
func (h *Handler) CreateProduct(w http.ResponseWriter, r *http.Request) {
	var in productInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if code, msg, err := h.checkProductRefs(r, &in, ""); err != nil {
		serverError(w, err)
		return
	} else if code != 0 {
		writeError(w, code, msg)
		return
	}
	now := time.Now()
	ref, _, err := h.FS.Collection("products").Add(r.Context(), map[string]any{
		"name": in.Name, "sku": in.SKU, "productType": in.ProductType,
		"price": in.Price, "stock": int64(in.Stock), "customFields": in.CustomFields,
		"createdAt": now, "updatedAt": now,
		"createdBy": middleware.FromContext(r.Context()).UID,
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

// UpdateProduct: PUT /api/products/{id}
func (h *Handler) UpdateProduct(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in productInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref := h.FS.Collection("products").Doc(id)
	if _, err := ref.Get(r.Context()); err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "produk tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	if code, msg, err := h.checkProductRefs(r, &in, id); err != nil {
		serverError(w, err)
		return
	} else if code != 0 {
		writeError(w, code, msg)
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "name", Value: in.Name},
		{Path: "sku", Value: in.SKU},
		{Path: "productType", Value: in.ProductType},
		{Path: "price", Value: in.Price},
		{Path: "stock", Value: int64(in.Stock)},
		{Path: "customFields", Value: in.CustomFields},
		{Path: "updatedAt", Value: time.Now()},
	}); err != nil {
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

// DeleteProduct: DELETE /api/products/{id}
func (h *Handler) DeleteProduct(w http.ResponseWriter, r *http.Request) {
	ref := h.FS.Collection("products").Doc(r.PathValue("id"))
	if _, err := ref.Get(r.Context()); err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "produk tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
