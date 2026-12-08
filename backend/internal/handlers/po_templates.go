package handlers

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

// Template report PO & SO memakai skema yang sama; hanya koleksinya berbeda
// (po_templates / so_templates), sehingga default & CRUD-nya terpisah per jenis dokumen.
//
// Template report: menentukan isi & tampilan PDF (header perusahaan, info dokumen,
// kolom tabel, total, catatan, syarat, tanda tangan, footer). PDF dirender di FE
// dari data PO + template ini.

type tplCompany struct {
	Show    bool   `json:"show" firestore:"show"`
	Name    string `json:"name" firestore:"name"`
	Address string `json:"address" firestore:"address"`
	Phone   string `json:"phone" firestore:"phone"`
	Email   string `json:"email" firestore:"email"`
}

type tplField struct {
	Key   string `json:"key" firestore:"key"`
	Label string `json:"label" firestore:"label"`
	Show  bool   `json:"show" firestore:"show"`
}

type tplSection struct {
	Show  bool   `json:"show" firestore:"show"`
	Label string `json:"label" firestore:"label"`
}

type tplTerms struct {
	Show  bool   `json:"show" firestore:"show"`
	Label string `json:"label" firestore:"label"`
	Text  string `json:"text" firestore:"text"`
}

type tplTotals struct {
	ShowSubtotal bool `json:"showSubtotal" firestore:"showSubtotal"`
	ShowTax      bool `json:"showTax" firestore:"showTax"`
	ShowTotal    bool `json:"showTotal" firestore:"showTotal"`
}

type tplSignatures struct {
	Show   bool     `json:"show" firestore:"show"`
	Labels []string `json:"labels" firestore:"labels"`
	Names  []string `json:"names" firestore:"names"` // nama terang, sejajar dengan Labels
}

// poTemplate dipakai sebagai input JSON sekaligus dokumen Firestore.
type poTemplate struct {
	Name           string        `json:"name" firestore:"name"`
	IsDefault      bool          `json:"isDefault" firestore:"isDefault"`
	Paper          string        `json:"paper" firestore:"paper"`
	Orientation    string        `json:"orientation" firestore:"orientation"`
	AccentColor    string        `json:"accentColor" firestore:"accentColor"`
	Title          string        `json:"title" firestore:"title"`
	CurrencyPrefix string        `json:"currencyPrefix" firestore:"currencyPrefix"`
	Footer         string        `json:"footer" firestore:"footer"`
	Company        tplCompany    `json:"company" firestore:"company"`
	Meta           []tplField    `json:"meta" firestore:"meta"`
	Supplier       tplSection    `json:"supplier" firestore:"supplier"`
	Columns        []tplField    `json:"columns" firestore:"columns"`
	Totals         tplTotals     `json:"totals" firestore:"totals"`
	Notes          tplSection    `json:"notes" firestore:"notes"`
	Terms          tplTerms      `json:"terms" firestore:"terms"`
	Signatures     tplSignatures `json:"signatures" firestore:"signatures"`

	CreatedAt time.Time `json:"-" firestore:"createdAt"`
	UpdatedAt time.Time `json:"-" firestore:"updatedAt"`
	CreatedBy string    `json:"-" firestore:"createdBy"`
}

var (
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

	tplPapers       = map[string]bool{"A4": true, "Letter": true}
	tplOrientations = map[string]bool{"portrait": true, "landscape": true}
	tplMetaKeys     = map[string]bool{"poNumber": true, "orderDate": true, "expectedDate": true, "createdBy": true}
	tplColumnKeys   = map[string]bool{"no": true, "name": true, "sku": true, "productType": true, "qty": true, "price": true, "subtotal": true}
)

func (t *poTemplate) validate() string {
	t.Name = strings.TrimSpace(t.Name)
	t.Title = strings.TrimSpace(t.Title)
	t.CurrencyPrefix = strings.TrimSpace(t.CurrencyPrefix)
	t.Footer = strings.TrimSpace(t.Footer)
	t.AccentColor = strings.TrimSpace(t.AccentColor)
	t.Company.Name = strings.TrimSpace(t.Company.Name)
	t.Company.Address = strings.TrimSpace(t.Company.Address)
	t.Company.Phone = strings.TrimSpace(t.Company.Phone)
	t.Company.Email = strings.TrimSpace(t.Company.Email)
	t.Supplier.Label = strings.TrimSpace(t.Supplier.Label)
	t.Notes.Label = strings.TrimSpace(t.Notes.Label)
	t.Terms.Label = strings.TrimSpace(t.Terms.Label)
	t.Terms.Text = strings.TrimSpace(t.Terms.Text)

	switch {
	case t.Name == "":
		return "nama template wajib diisi"
	case len(t.Name) > 100 || len(t.Title) > 100:
		return "nama template dan judul dokumen maksimal 100 karakter"
	case !tplPapers[t.Paper]:
		return "ukuran kertas harus A4 atau Letter"
	case !tplOrientations[t.Orientation]:
		return "orientasi harus portrait atau landscape"
	case !colorRe.MatchString(t.AccentColor):
		return "warna aksen harus berformat #RRGGBB"
	case len(t.CurrencyPrefix) > 10:
		return "simbol mata uang maksimal 10 karakter"
	case len(t.Footer) > 300:
		return "teks footer maksimal 300 karakter"
	case len(t.Company.Name) > 200 || len(t.Company.Address) > 500 || len(t.Company.Phone) > 50 || len(t.Company.Email) > 100:
		return "data perusahaan terlalu panjang"
	case len(t.Supplier.Label) > 60 || len(t.Notes.Label) > 60 || len(t.Terms.Label) > 60:
		return "label bagian maksimal 60 karakter"
	case len(t.Terms.Text) > 3000:
		return "syarat & ketentuan maksimal 3000 karakter"
	}

	if t.Meta == nil {
		t.Meta = []tplField{}
	}
	if msg := normalizeFields(t.Meta, tplMetaKeys, "info dokumen"); msg != "" {
		return msg
	}
	if len(t.Columns) == 0 {
		return "minimal 1 kolom tabel harus ada"
	}
	if msg := normalizeFields(t.Columns, tplColumnKeys, "kolom tabel"); msg != "" {
		return msg
	}
	visible := false
	for _, c := range t.Columns {
		if c.Show {
			visible = true
		}
	}
	if !visible {
		return "minimal 1 kolom tabel harus ditampilkan"
	}

	labels := make([]string, 0, len(t.Signatures.Labels))
	names := make([]string, 0, len(t.Signatures.Labels))
	for i, l := range t.Signatures.Labels {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		name := ""
		if i < len(t.Signatures.Names) {
			name = strings.TrimSpace(t.Signatures.Names[i])
		}
		if len(l) > 60 || len(name) > 100 {
			return "label tanda tangan maksimal 60 karakter dan nama terang maksimal 100 karakter"
		}
		labels = append(labels, l)
		names = append(names, name)
	}
	if len(labels) > 4 {
		return "maksimal 4 kolom tanda tangan"
	}
	t.Signatures.Labels = labels
	t.Signatures.Names = names
	return ""
}

// normalizeFields memastikan key dikenal & unik, label rapi dan tidak terlalu panjang.
func normalizeFields(fs []tplField, allowed map[string]bool, what string) string {
	seen := make(map[string]bool, len(fs))
	for i := range fs {
		f := &fs[i]
		f.Key = strings.TrimSpace(f.Key)
		f.Label = strings.TrimSpace(f.Label)
		switch {
		case !allowed[f.Key]:
			return what + ": kunci '" + f.Key + "' tidak dikenal"
		case seen[f.Key]:
			return what + ": kunci '" + f.Key + "' duplikat"
		case f.Label == "":
			return what + ": label tidak boleh kosong"
		case len(f.Label) > 60:
			return what + ": label maksimal 60 karakter"
		}
		seen[f.Key] = true
	}
	return ""
}

// clearDefaults mencabut status default dari semua template selain exceptID.
func (h *Handler) clearDefaults(ctx context.Context, col, exceptID string) error {
	it := h.FS.Collection(col).Where("isDefault", "==", true).Documents(ctx)
	defer it.Stop()
	for {
		snap, err := it.Next()
		if err == iterator.Done {
			return nil
		}
		if err != nil {
			return err
		}
		if snap.Ref.ID == exceptID {
			continue
		}
		if _, err := snap.Ref.Update(ctx, []firestore.Update{{Path: "isDefault", Value: false}}); err != nil {
			return err
		}
	}
}

// listTemplates: GET /api/{po|so}-templates (default dulu, lalu urut nama)
func (h *Handler) listTemplates(w http.ResponseWriter, r *http.Request, col string) {
	it := h.FS.Collection(col).OrderBy("name", firestore.Asc).Documents(r.Context())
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

// createTemplate: POST /api/{po|so}-templates (admin). Template pertama otomatis menjadi default.
func (h *Handler) createTemplate(w http.ResponseWriter, r *http.Request, col string) {
	var in poTemplate
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	it := h.FS.Collection(col).Limit(1).Documents(r.Context())
	_, err := it.Next()
	it.Stop()
	if err == iterator.Done {
		in.IsDefault = true
	} else if err != nil {
		serverError(w, err)
		return
	}

	now := time.Now()
	in.CreatedAt, in.UpdatedAt = now, now
	in.CreatedBy = middleware.FromContext(r.Context()).UID
	ref, _, err := h.FS.Collection(col).Add(r.Context(), in)
	if err != nil {
		serverError(w, err)
		return
	}
	if in.IsDefault {
		if err := h.clearDefaults(r.Context(), col, ref.ID); err != nil {
			serverError(w, err)
			return
		}
	}
	snap, err := ref.Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, snapToMap(snap))
}

// updateTemplate: PUT /api/{po|so}-templates/{id} (admin).
// Template yang sedang default tidak bisa "dicabut" lewat sini; jadikan template lain default.
func (h *Handler) updateTemplate(w http.ResponseWriter, r *http.Request, col string) {
	id := r.PathValue("id")
	var in poTemplate
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref := h.FS.Collection(col).Doc(id)
	old, err := ref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "template tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	if wasDefault, _ := old.Data()["isDefault"].(bool); wasDefault {
		in.IsDefault = true
	}

	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "name", Value: in.Name},
		{Path: "isDefault", Value: in.IsDefault},
		{Path: "paper", Value: in.Paper},
		{Path: "orientation", Value: in.Orientation},
		{Path: "accentColor", Value: in.AccentColor},
		{Path: "title", Value: in.Title},
		{Path: "currencyPrefix", Value: in.CurrencyPrefix},
		{Path: "footer", Value: in.Footer},
		{Path: "company", Value: in.Company},
		{Path: "meta", Value: in.Meta},
		{Path: "supplier", Value: in.Supplier},
		{Path: "columns", Value: in.Columns},
		{Path: "totals", Value: in.Totals},
		{Path: "notes", Value: in.Notes},
		{Path: "terms", Value: in.Terms},
		{Path: "signatures", Value: in.Signatures},
		{Path: "updatedAt", Value: time.Now()},
	}); err != nil {
		serverError(w, err)
		return
	}
	if in.IsDefault {
		if err := h.clearDefaults(r.Context(), col, id); err != nil {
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

// deleteTemplate: DELETE /api/{po|so}-templates/{id} (admin).
// Bila yang dihapus adalah default, template pertama yang tersisa dijadikan default.
func (h *Handler) deleteTemplate(w http.ResponseWriter, r *http.Request, col string) {
	id := r.PathValue("id")
	ref := h.FS.Collection(col).Doc(id)
	snap, err := ref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "template tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	wasDefault, _ := snap.Data()["isDefault"].(bool)
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	if wasDefault {
		it := h.FS.Collection(col).OrderBy("createdAt", firestore.Asc).Limit(1).Documents(r.Context())
		next, err := it.Next()
		it.Stop()
		if err == nil {
			if _, err := next.Ref.Update(r.Context(), []firestore.Update{{Path: "isDefault", Value: true}}); err != nil {
				serverError(w, err)
				return
			}
		} else if err != iterator.Done {
			serverError(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

const (
	colPOTemplates = "po_templates"
	colSOTemplates = "so_templates"
)

func (h *Handler) ListPOTemplates(w http.ResponseWriter, r *http.Request)   { h.listTemplates(w, r, colPOTemplates) }
func (h *Handler) CreatePOTemplate(w http.ResponseWriter, r *http.Request)  { h.createTemplate(w, r, colPOTemplates) }
func (h *Handler) UpdatePOTemplate(w http.ResponseWriter, r *http.Request)  { h.updateTemplate(w, r, colPOTemplates) }
func (h *Handler) DeletePOTemplate(w http.ResponseWriter, r *http.Request)  { h.deleteTemplate(w, r, colPOTemplates) }
func (h *Handler) ListSOTemplates(w http.ResponseWriter, r *http.Request)   { h.listTemplates(w, r, colSOTemplates) }
func (h *Handler) CreateSOTemplate(w http.ResponseWriter, r *http.Request)  { h.createTemplate(w, r, colSOTemplates) }
func (h *Handler) UpdateSOTemplate(w http.ResponseWriter, r *http.Request)  { h.updateTemplate(w, r, colSOTemplates) }
func (h *Handler) DeleteSOTemplate(w http.ResponseWriter, r *http.Request)  { h.deleteTemplate(w, r, colSOTemplates) }
