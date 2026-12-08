package handlers

import (
	"context"
	"net/http"
	"net/mail"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

// Vendor/Supplier Management (2.3).
// Status: draft -> in_review (pengecekan dokumen) -> pending_approval -> active
//         ditolak -> rejected; diminta revisi -> revision; active <-> blocked / inactive.
// Hanya supplier berstatus active yang dapat diundang RFQ atau dipakai pada PO.

type supplierContact struct {
	Name     string `json:"name"`
	Position string `json:"position"`
	Phone    string `json:"phone"`
	Email    string `json:"email"`
}

type supplierBank struct {
	BankName      string `json:"bankName"`
	AccountNumber string `json:"accountNumber"`
	AccountName   string `json:"accountName"`
	Branch        string `json:"branch"`
}

type supplierInput struct {
	Name            string            `json:"name"`
	LegalName       string            `json:"legalName"`
	SupplierType    string            `json:"supplierType"` // goods | services | both
	Category        string            `json:"category"`
	NPWP            string            `json:"npwp"`
	IsPKP           bool              `json:"isPkp"`
	Address         string            `json:"address"`
	City            string            `json:"city"`
	Province        string            `json:"province"`
	Country         string            `json:"country"`
	Phone           string            `json:"phone"`
	Email           string            `json:"email"`
	Website         string            `json:"website"`
	PaymentTermDays int               `json:"paymentTermDays"`
	Source          string            `json:"source"` // procurement_proposal | self_registration
	Notes           string            `json:"notes"`
	Contacts        []supplierContact `json:"contacts"`
	BankAccounts    []supplierBank    `json:"bankAccounts"`
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (in *supplierInput) validate() string {
	t := strings.TrimSpace
	in.Name, in.LegalName, in.Category, in.NPWP = t(in.Name), t(in.LegalName), t(in.Category), t(in.NPWP)
	in.Address, in.City, in.Province, in.Country = t(in.Address), t(in.City), t(in.Province), t(in.Country)
	in.Phone, in.Email, in.Website, in.Notes = t(in.Phone), t(in.Email), t(in.Website), t(in.Notes)
	if in.SupplierType == "" {
		in.SupplierType = "goods"
	}
	if in.Source == "" {
		in.Source = "procurement_proposal"
	}
	if in.Country == "" {
		in.Country = "Indonesia"
	}
	switch {
	case in.Name == "" || len(in.Name) > 200:
		return "nama supplier wajib diisi (maks 200 karakter)"
	case len(in.LegalName) > 200 || len(in.Category) > 100:
		return "nama legal maks 200 dan kategori maks 100 karakter"
	case in.SupplierType != "goods" && in.SupplierType != "services" && in.SupplierType != "both":
		return "jenis supplier harus goods, services, atau both"
	case in.Source != "procurement_proposal" && in.Source != "self_registration":
		return "sumber pendaftaran tidak valid"
	case len(in.Address) > 500 || len(in.City) > 100 || len(in.Province) > 100 || len(in.Country) > 100:
		return "alamat maks 500; kota, provinsi, negara maks 100 karakter"
	case len(in.Phone) > 50 || len(in.Website) > 200 || len(in.Notes) > 1000:
		return "telepon maks 50, website maks 200, catatan maks 1000 karakter"
	case in.PaymentTermDays < 0 || in.PaymentTermDays > 365:
		return "termin pembayaran 0-365 hari"
	case len(in.Contacts) > 20 || len(in.BankAccounts) > 10:
		return "maksimal 20 kontak dan 10 rekening"
	}
	if in.Email != "" {
		if _, err := mail.ParseAddress(in.Email); err != nil || len(in.Email) > 150 {
			return "format email supplier tidak valid"
		}
	}
	if in.NPWP != "" {
		if n := len(digitsOnly(in.NPWP)); n != 15 && n != 16 {
			return "NPWP harus 15 atau 16 digit"
		}
	}
	contacts := make([]supplierContact, 0, len(in.Contacts))
	for _, c := range in.Contacts {
		c.Name, c.Position, c.Phone, c.Email = t(c.Name), t(c.Position), t(c.Phone), t(c.Email)
		if c.Name == "" && c.Phone == "" && c.Email == "" {
			continue
		}
		if c.Name == "" || len(c.Name) > 100 || len(c.Position) > 100 || len(c.Phone) > 50 {
			return "kontak: nama wajib diisi (maks 100), jabatan maks 100, telepon maks 50 karakter"
		}
		if c.Email != "" {
			if _, err := mail.ParseAddress(c.Email); err != nil {
				return "format email kontak " + c.Name + " tidak valid"
			}
		}
		contacts = append(contacts, c)
	}
	in.Contacts = contacts
	banks := make([]supplierBank, 0, len(in.BankAccounts))
	for _, b := range in.BankAccounts {
		b.BankName, b.AccountNumber, b.AccountName, b.Branch = t(b.BankName), t(b.AccountNumber), t(b.AccountName), t(b.Branch)
		if b.BankName == "" && b.AccountNumber == "" && b.AccountName == "" {
			continue
		}
		if b.BankName == "" || b.AccountNumber == "" || b.AccountName == "" {
			return "rekening: nama bank, nomor rekening, dan atas nama wajib diisi"
		}
		if len(b.BankName) > 100 || len(b.AccountNumber) > 50 || len(b.AccountName) > 150 || len(b.Branch) > 100 {
			return "data rekening terlalu panjang"
		}
		banks = append(banks, b)
	}
	in.BankAccounts = banks
	return ""
}

func (in *supplierInput) fields() map[string]any {
	contacts := make([]any, 0, len(in.Contacts))
	for _, c := range in.Contacts {
		contacts = append(contacts, map[string]any{"name": c.Name, "position": c.Position, "phone": c.Phone, "email": c.Email})
	}
	banks := make([]any, 0, len(in.BankAccounts))
	for _, b := range in.BankAccounts {
		banks = append(banks, map[string]any{"bankName": b.BankName, "accountNumber": b.AccountNumber, "accountName": b.AccountName, "branch": b.Branch})
	}
	return map[string]any{
		"name": in.Name, "legalName": in.LegalName, "supplierType": in.SupplierType, "category": in.Category,
		"npwp": in.NPWP, "npwpDigits": digitsOnly(in.NPWP), "isPkp": in.IsPKP,
		"address": in.Address, "city": in.City, "province": in.Province, "country": in.Country,
		"phone": in.Phone, "email": in.Email, "website": in.Website,
		"paymentTermDays": int64(in.PaymentTermDays), "source": in.Source, "notes": in.Notes,
		"contacts": contacts, "bankAccounts": banks,
	}
}

// supplierDup: apakah ada supplier lain dengan nilai field yang sama.
func (h *Handler) supplierDup(ctx context.Context, field, value, excludeID string) (bool, error) {
	if value == "" {
		return false, nil
	}
	it := h.FS.Collection(colSuppliers).Where(field, "==", value).Limit(3).Documents(ctx)
	defer it.Stop()
	for {
		s, err := it.Next()
		if err == iterator.Done {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if s.Ref.ID != excludeID {
			return true, nil
		}
	}
}

func (h *Handler) checkSupplierDup(ctx context.Context, in *supplierInput, excludeID string) (string, error) {
	if dup, err := h.supplierDup(ctx, "name", in.Name, excludeID); err != nil || dup {
		if err != nil {
			return "", err
		}
		return "nama supplier sudah terdaftar", nil
	}
	if dup, err := h.supplierDup(ctx, "npwpDigits", digitsOnly(in.NPWP), excludeID); err != nil || dup {
		if err != nil {
			return "", err
		}
		return "NPWP sudah terdaftar pada supplier lain", nil
	}
	return "", nil
}

// ListSuppliers: GET /api/suppliers
func (h *Handler) ListSuppliers(w http.ResponseWriter, r *http.Request) {
	it := h.FS.Collection(colSuppliers).Documents(r.Context())
	defer it.Stop()
	out := []map[string]any{}
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			serverError(w, err)
			return
		}
		out = append(out, snapToMap(s))
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(strField(out[i], "name")) < strings.ToLower(strField(out[j], "name"))
	})
	writeJSON(w, http.StatusOK, out)
}

// GetSupplier: GET /api/suppliers/{id}
func (h *Handler) GetSupplier(w http.ResponseWriter, r *http.Request) {
	snap, err := h.FS.Collection(colSuppliers).Doc(r.PathValue("id")).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "supplier tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapToMap(snap))
}

// CreateSupplier: POST /api/suppliers — dibuat sebagai draft; kode SUP-0001 otomatis.
func (h *Handler) CreateSupplier(w http.ResponseWriter, r *http.Request) {
	var in supplierInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	msg, err := h.checkSupplierDup(r.Context(), &in, "")
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	d := in.fields()
	d["status"] = "draft"
	d["documents"] = []any{}
	d["complaints"] = []any{}
	d["evaluations"] = []any{}
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
	d["createdAt"], d["updatedAt"] = now, now
	d["createdBy"], d["createdByName"] = u.UID, name
	ref, _, err := h.createNumbered(r.Context(), colSuppliers, "supplier", "SUP", "", "code", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateSupplier: PUT /api/suppliers/{id} — draft/revision/rejected (pembuat) atau supplier aktif (admin).
func (h *Handler) UpdateSupplier(w http.ResponseWriter, r *http.Request) {
	var in supplierInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, d, ok := h.loadDoc(w, r, colSuppliers, "supplier tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	st := strField(d, "status")
	newStatus := st
	switch {
	case st == "draft" || st == "revision":
	case st == "rejected":
		newStatus = "draft"
	case st == "active" && u.IsAdmin():
	default:
		writeError(w, http.StatusConflict, "supplier berstatus \""+st+"\" tidak dapat diubah")
		return
	}
	msg, err := h.checkSupplierDup(r.Context(), &in, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	f := in.fields()
	ups := make([]firestore.Update, 0, len(f)+3)
	for k, v := range f {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups,
		firestore.Update{Path: "status", Value: newStatus},
		firestore.Update{Path: "history", Value: appendHist(d, histEntry(u, name, "update", st, newStatus, "data master diubah"))},
		firestore.Update{Path: "updatedAt", Value: time.Now()},
	)
	if err := h.txUpdateIf(r.Context(), ref, []string{st}, ups); writeTxError(w, err, "supplier tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteSupplier: DELETE /api/suppliers/{id} — hanya draft/rejected.
func (h *Handler) DeleteSupplier(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colSuppliers, "supplier tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "draft" && st != "rejected" {
		writeError(w, http.StatusConflict, "hanya supplier draft/ditolak yang dapat dihapus; gunakan status nonaktif")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

/* ------------------------------ dokumen legal ------------------------------ */

type supplierDocInput struct {
	Type       string `json:"type"`
	Number     string `json:"number"`
	IssuedDate string `json:"issuedDate"`
	ExpiryDate string `json:"expiryDate"`
	Reference  string `json:"reference"` // tautan/lokasi arsip dokumen
	Note       string `json:"note"`
}

func docExpired(doc map[string]any, today string) bool {
	e := strField(doc, "expiryDate")
	return e != "" && e < today
}

// requiredDocProblems: daftar masalah dokumen wajib (belum ada / kedaluwarsa / belum terverifikasi).
func requiredDocProblems(d map[string]any, required []string, today string, needVerified bool) []string {
	docs := anyList(d["documents"])
	var problems []string
	for _, req := range required {
		found, ok := false, false
		for _, doc := range docs {
			if !strings.EqualFold(strField(doc, "type"), req) {
				continue
			}
			found = true
			if !docExpired(doc, today) && (!needVerified || doc["verified"] == true) {
				ok = true
				break
			}
		}
		switch {
		case !found:
			problems = append(problems, "dokumen "+req+" belum dilampirkan")
		case !ok && needVerified:
			problems = append(problems, "dokumen "+req+" belum terverifikasi atau sudah kedaluwarsa")
		case !ok:
			problems = append(problems, "dokumen "+req+" sudah kedaluwarsa")
		}
	}
	return problems
}

// AddSupplierDocument: POST /api/suppliers/{id}/documents
func (h *Handler) AddSupplierDocument(w http.ResponseWriter, r *http.Request) {
	var in supplierDocInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Type, in.Number, in.Reference, in.Note = t(in.Type), t(in.Number), t(in.Reference), t(in.Note)
	if in.Type == "" || len(in.Type) > 50 || len(in.Number) > 100 || len(in.Reference) > 300 || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "jenis dokumen wajib diisi; nomor maks 100, referensi maks 300, catatan maks 500 karakter")
		return
	}
	var iss, exp time.Time
	var ok1, ok2 bool
	if in.IssuedDate != "" {
		if iss, ok1 = parseDay(in.IssuedDate); !ok1 {
			writeError(w, http.StatusBadRequest, "tanggal terbit tidak valid (YYYY-MM-DD)")
			return
		}
	}
	if in.ExpiryDate != "" {
		if exp, ok2 = parseDay(in.ExpiryDate); !ok2 {
			writeError(w, http.StatusBadRequest, "tanggal kedaluwarsa tidak valid (YYYY-MM-DD)")
			return
		}
	}
	if ok1 && ok2 && exp.Before(iss) {
		writeError(w, http.StatusBadRequest, "tanggal kedaluwarsa tidak boleh sebelum tanggal terbit")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	docID := h.FS.Collection("ids").NewDoc().ID
	ref := h.FS.Collection(colSuppliers).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "supplier tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") == "pending_approval" {
			return nil, uerr(http.StatusConflict, "supplier sedang menunggu approval")
		}
		docs := anyList(d["documents"])
		if len(docs) >= 50 {
			return nil, uerr(http.StatusBadRequest, "maksimal 50 dokumen per supplier")
		}
		docs = append(docs, map[string]any{
			"id": docID, "type": in.Type, "number": in.Number, "issuedDate": in.IssuedDate, "expiryDate": in.ExpiryDate,
			"reference": in.Reference, "note": in.Note, "verified": false, "addedAt": time.Now(), "addedByName": name,
		})
		return []firestore.Update{
			{Path: "documents", Value: toAnyList(docs)},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "document_add", "", "", in.Type))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// VerifySupplierDocument: POST /api/suppliers/{id}/documents/{docId}/verify {verified, note}
func (h *Handler) VerifySupplierDocument(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Verified bool   `json:"verified"`
		Note     string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "catatan maksimal 500 karakter")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	docID := r.PathValue("docId")
	ref := h.FS.Collection(colSuppliers).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "supplier tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		docs := anyList(d["documents"])
		found := false
		for _, doc := range docs {
			if strField(doc, "id") == docID {
				found = true
				doc["verified"] = in.Verified
				doc["verifiedBy"], doc["verifiedAt"], doc["verifyNote"] = name, time.Now(), in.Note
				if !in.Verified {
					doc["verifiedBy"], doc["verifiedAt"] = "", nil
				}
			}
		}
		if !found {
			return nil, uerr(http.StatusNotFound, "dokumen tidak ditemukan")
		}
		act := "document_verify"
		if !in.Verified {
			act = "document_unverify"
		}
		return []firestore.Update{
			{Path: "documents", Value: toAnyList(docs)},
			{Path: "history", Value: appendHist(d, histEntry(u, name, act, "", "", in.Note))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteSupplierDocument: DELETE /api/suppliers/{id}/documents/{docId}
func (h *Handler) DeleteSupplierDocument(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	docID := r.PathValue("docId")
	ref := h.FS.Collection(colSuppliers).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "supplier tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") == "pending_approval" {
			return nil, uerr(http.StatusConflict, "supplier sedang menunggu approval")
		}
		docs := anyList(d["documents"])
		kept := make([]map[string]any, 0, len(docs))
		for _, doc := range docs {
			if strField(doc, "id") != docID {
				kept = append(kept, doc)
			}
		}
		if len(kept) == len(docs) {
			return nil, uerr(http.StatusNotFound, "dokumen tidak ditemukan")
		}
		return []firestore.Update{
			{Path: "documents", Value: toAnyList(kept)},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "document_delete", "", "", ""))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ---------------------------- kualifikasi supplier ---------------------------- */

func supplierCompleteness(d map[string]any) string {
	switch {
	case strField(d, "address") == "":
		return "alamat supplier wajib diisi sebelum diajukan"
	case len(anyList(d["contacts"])) == 0:
		return "minimal 1 kontak wajib diisi sebelum diajukan"
	case len(anyList(d["bankAccounts"])) == 0:
		return "minimal 1 rekening bank wajib diisi sebelum diajukan"
	}
	return ""
}

// SubmitSupplier: POST /api/suppliers/{id}/submit — draft/revision -> in_review (pemeriksaan dokumen).
func (h *Handler) SubmitSupplier(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colSuppliers).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "supplier tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		st := strField(d, "status")
		if st != "draft" && st != "revision" {
			return nil, uerr(http.StatusConflict, "hanya supplier draft/revisi yang dapat diajukan")
		}
		if msg := supplierCompleteness(d); msg != "" {
			return nil, uerr(http.StatusBadRequest, msg)
		}
		if p := requiredDocProblems(d, s.RequiredSupplierDocs, ymd(todayWIB()), false); len(p) > 0 {
			return nil, uerr(http.StatusBadRequest, strings.Join(p, "; "))
		}
		return []firestore.Update{
			{Path: "status", Value: "in_review"},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "submit", st, "in_review", ""))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CompleteSupplierReview: POST /api/suppliers/{id}/complete-review {score, note}
// Semua dokumen wajib harus terverifikasi & berlaku, lalu supplier masuk approval/kualifikasi.
func (h *Handler) CompleteSupplierReview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Score float64 `json:"score"`
		Note  string  `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if badNumber(in.Score) || in.Score < 0 || in.Score > 100 || len(in.Note) > 1000 {
		writeError(w, http.StatusBadRequest, "skor kualifikasi 0-100 dan catatan maks 1000 karakter")
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colSuppliers).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "supplier tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") != "in_review" {
			return nil, uerr(http.StatusConflict, "supplier tidak sedang dalam pemeriksaan dokumen")
		}
		if p := requiredDocProblems(d, s.RequiredSupplierDocs, ymd(todayWIB()), true); len(p) > 0 {
			return nil, uerr(http.StatusBadRequest, strings.Join(p, "; "))
		}
		ups, err := h.beginApproval(r.Context(), dtSupplier, d, u, name, 0, "")
		if err != nil {
			return nil, err
		}
		return append(ups, firestore.Update{Path: "qualification", Value: map[string]any{
			"score": round2(in.Score), "note": in.Note, "reviewedBy": name, "reviewedAt": time.Now(),
		}}), nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SetSupplierStatus: POST /api/suppliers/{id}/status {status, note} — active <-> blocked / inactive.
func (h *Handler) SetSupplierStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.Note == "" || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "alasan perubahan status wajib diisi (maks 500 karakter)")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colSuppliers).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "supplier tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		st := strField(d, "status")
		if err := supplierTransition(st, in.Status); err != nil {
			return nil, err
		}
		return []firestore.Update{
			{Path: "status", Value: in.Status},
			{Path: "statusNote", Value: in.Note},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "status", st, in.Status, in.Note))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

func supplierTransition(from, to string) error {
	ok := false
	switch from {
	case "active":
		ok = to == "blocked" || to == "inactive"
	case "blocked":
		ok = to == "active" || to == "inactive"
	case "inactive":
		ok = to == "active"
	}
	if !ok {
		return uerr(http.StatusConflict, "perubahan status \""+from+"\" ke \""+to+"\" tidak diizinkan")
	}
	return nil
}

/* ----------------------------------- komplain ----------------------------------- */

// AddSupplierComplaint: POST /api/suppliers/{id}/complaints {poId?, severity, description}
func (h *Handler) AddSupplierComplaint(w http.ResponseWriter, r *http.Request) {
	var in struct {
		POID        string `json:"poId"`
		Severity    string `json:"severity"`
		Description string `json:"description"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Description = strings.TrimSpace(in.Description)
	if in.Severity == "" {
		in.Severity = "medium"
	}
	if in.Description == "" || len(in.Description) > 1000 || (in.Severity != "low" && in.Severity != "medium" && in.Severity != "high") {
		writeError(w, http.StatusBadRequest, "deskripsi komplain wajib diisi (maks 1000); tingkat low/medium/high")
		return
	}
	poNumber := ""
	if in.POID != "" {
		if badID(in.POID) {
			writeError(w, http.StatusBadRequest, "PO tidak valid")
			return
		}
		ps, err := h.FS.Collection(colPO).Doc(in.POID).Get(r.Context())
		if err != nil {
			if isNotFound(err) {
				writeError(w, http.StatusBadRequest, "PO tidak ditemukan")
				return
			}
			serverError(w, err)
			return
		}
		poNumber = strField(ps.Data(), "poNumber")
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	cid := h.FS.Collection("ids").NewDoc().ID
	ref := h.FS.Collection(colSuppliers).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "supplier tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		list := anyList(d["complaints"])
		if len(list) >= 200 {
			return nil, uerr(http.StatusBadRequest, "jumlah komplain sudah mencapai batas")
		}
		list = append(list, map[string]any{
			"id": cid, "date": ymd(todayWIB()), "severity": in.Severity, "description": in.Description,
			"poId": in.POID, "poNumber": poNumber, "status": "open", "createdByName": name, "createdAt": time.Now(),
		})
		return []firestore.Update{
			{Path: "complaints", Value: toAnyList(list)},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "complaint", "", "", in.Description))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ResolveSupplierComplaint: POST /api/suppliers/{id}/complaints/{cid}/resolve {note}
func (h *Handler) ResolveSupplierComplaint(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	cid := r.PathValue("cid")
	ref := h.FS.Collection(colSuppliers).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "supplier tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		list := anyList(d["complaints"])
		found := false
		for _, c := range list {
			if strField(c, "id") == cid {
				found = true
				c["status"], c["resolution"], c["resolvedBy"], c["resolvedAt"] = "resolved", note, name, time.Now()
			}
		}
		if !found {
			return nil, uerr(http.StatusNotFound, "komplain tidak ditemukan")
		}
		return []firestore.Update{
			{Path: "complaints", Value: toAnyList(list)},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ---------------------------- evaluasi & performa ---------------------------- */

// AddSupplierEvaluation: POST /api/suppliers/{id}/evaluations
// {period, qualityScore, deliveryScore, priceScore, serviceScore (1-5), notes, statusAfter?}
func (h *Handler) AddSupplierEvaluation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Period        string  `json:"period"`
		QualityScore  float64 `json:"qualityScore"`
		DeliveryScore float64 `json:"deliveryScore"`
		PriceScore    float64 `json:"priceScore"`
		ServiceScore  float64 `json:"serviceScore"`
		Notes         string  `json:"notes"`
		StatusAfter   string  `json:"statusAfter"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Period, in.Notes = strings.TrimSpace(in.Period), strings.TrimSpace(in.Notes)
	if in.Period == "" || len(in.Period) > 30 || len(in.Notes) > 1000 {
		writeError(w, http.StatusBadRequest, "periode evaluasi wajib diisi (maks 30 karakter); catatan maks 1000")
		return
	}
	for _, sc := range []float64{in.QualityScore, in.DeliveryScore, in.PriceScore, in.ServiceScore} {
		if badNumber(sc) || sc < 1 || sc > 5 {
			writeError(w, http.StatusBadRequest, "setiap skor evaluasi harus antara 1 dan 5")
			return
		}
	}
	if in.StatusAfter != "" && in.StatusAfter != "active" && in.StatusAfter != "blocked" && in.StatusAfter != "inactive" {
		writeError(w, http.StatusBadRequest, "status setelah evaluasi harus active, blocked, atau inactive")
		return
	}
	s, err := h.loadProcSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	overall := round2((in.QualityScore + in.DeliveryScore + in.PriceScore + in.ServiceScore) / 4)
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	eid := h.FS.Collection("ids").NewDoc().ID
	ref := h.FS.Collection(colSuppliers).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "supplier tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		st := strField(d, "status")
		if st != "active" && st != "blocked" && st != "inactive" {
			return nil, uerr(http.StatusConflict, "hanya supplier yang sudah dikualifikasi yang dapat dievaluasi")
		}
		list := anyList(d["evaluations"])
		now := time.Now()
		list = append(list, map[string]any{
			"id": eid, "period": in.Period, "qualityScore": in.QualityScore, "deliveryScore": in.DeliveryScore,
			"priceScore": in.PriceScore, "serviceScore": in.ServiceScore, "overall": overall, "notes": in.Notes,
			"statusAfter": in.StatusAfter, "evaluatedBy": name, "evaluatedAt": now,
		})
		ups := []firestore.Update{
			{Path: "evaluations", Value: toAnyList(list)},
			{Path: "lastEvalOverall", Value: overall},
			{Path: "lastEvaluationAt", Value: now},
			{Path: "nextEvaluationDue", Value: ymd(now.AddDate(0, 0, s.EvalIntervalDays))},
			{Path: "updatedAt", Value: now},
		}
		hist := histEntry(u, name, "evaluation", st, st, in.Period+" — skor "+strconv.FormatFloat(overall, 'f', -1, 64))
		if in.StatusAfter != "" && in.StatusAfter != st {
			if err := supplierTransition(st, in.StatusAfter); err != nil {
				return nil, err
			}
			ups = append(ups, firestore.Update{Path: "status", Value: in.StatusAfter},
				firestore.Update{Path: "statusNote", Value: "hasil evaluasi " + in.Period})
			hist["to"] = in.StatusAfter
		}
		ups = append(ups, firestore.Update{Path: "history", Value: appendHist(d, hist)})
		return ups, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// computeSupplierMetrics menghitung performa dari histori PO, penerimaan, komplain, dan evaluasi.
func computeSupplierMetrics(sup map[string]any, pos, grs []map[string]any) map[string]any {
	poCount := 0
	poValue, ordered, received := 0.0, 0.0, 0.0
	for _, p := range pos {
		if !inStrs(poLiveStatuses, strField(p, "status")) {
			continue
		}
		poCount++
		poValue += toFloat(p["total"])
		for _, it := range anyList(p["items"]) {
			q, rc := toFloat(it["qty"]), toFloat(it["receivedQty"])
			if rc > q {
				rc = q
			}
			ordered += q
			received += rc
		}
	}
	grCount, onTime, withDue := 0, 0, 0
	recvQty, accQty := 0.0, 0.0
	for _, g := range grs {
		if strField(g, "status") != "posted" {
			continue
		}
		grCount++
		if due := strField(g, "expectedDate"); due != "" {
			withDue++
			if strField(g, "receiptDate") <= due {
				onTime++
			}
		}
		for _, it := range anyList(g["items"]) {
			recvQty += toFloat(it["receivedQty"])
			accQty += toFloat(it["acceptedQty"])
		}
	}
	rate := func(num, den float64) any {
		if den <= 0 {
			return nil
		}
		return round2(num / den * 100)
	}
	valOr := func(v any, def float64) float64 {
		if f, ok := v.(float64); ok {
			return f
		}
		return def
	}
	onTimeRate := rate(float64(onTime), float64(withDue))
	qualityRate := rate(accQty, recvQty)

	complaints := anyList(sup["complaints"])
	open, recent := 0, 0
	cutoff := ymd(todayWIB().AddDate(-1, 0, 0))
	for _, c := range complaints {
		if strField(c, "status") == "open" {
			open++
		}
		if strField(c, "date") >= cutoff {
			recent++
		}
	}
	complaintScore := 100 - 20*float64(recent)
	if complaintScore < 0 {
		complaintScore = 0
	}
	score := round2(0.4*valOr(onTimeRate, 100) + 0.4*valOr(qualityRate, 100) + 0.2*complaintScore)
	grade := "D"
	switch {
	case score >= 85:
		grade = "A"
	case score >= 70:
		grade = "B"
	case score >= 50:
		grade = "C"
	}
	evals := anyList(sup["evaluations"])
	var last any
	if len(evals) > 0 {
		last = evals[len(evals)-1]
	}
	due := strField(sup, "nextEvaluationDue")
	return map[string]any{
		"supplierId": strField(sup, "id"), "code": strField(sup, "code"), "name": strField(sup, "name"),
		"status": strField(sup, "status"), "poCount": poCount, "poValue": round2(poValue),
		"fulfillmentRate": rate(received, ordered), "onTimeRate": onTimeRate, "onTimeSample": withDue,
		"qualityRate": qualityRate, "grCount": grCount,
		"complaintsTotal": len(complaints), "complaintsOpen": open, "complaintsRecent": recent,
		"performanceScore": score, "grade": grade, "lastEvaluation": last, "evaluationCount": len(evals),
		"nextEvaluationDue": due, "evaluationOverdue": due != "" && due < ymd(todayWIB()),
	}
}

// docsBySupplier mengelompokkan dokumen menurut field supplierId.
func docsBySupplier(list []map[string]any) map[string][]map[string]any {
	out := map[string][]map[string]any{}
	for _, d := range list {
		id := strField(d, "supplierId")
		out[id] = append(out[id], d)
	}
	return out
}

// GetSupplierPerformance: GET /api/suppliers/{id}/performance
func (h *Handler) GetSupplierPerformance(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colSuppliers, "supplier tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	pos, err := h.docsWhere(r.Context(), colPO, "supplierId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	grs, err := h.docsWhere(r.Context(), colGR, "supplierId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, computeSupplierMetrics(d, pos, grs))
}

// SupplierPerformanceReport: GET /api/procurement/reports/supplier-performance
func (h *Handler) SupplierPerformanceReport(w http.ResponseWriter, r *http.Request) {
	sups, err := h.listDocs(r.Context(), colSuppliers)
	if err != nil {
		serverError(w, err)
		return
	}
	pos, err := h.listDocs(r.Context(), colPO)
	if err != nil {
		serverError(w, err)
		return
	}
	grs, err := h.listDocs(r.Context(), colGR)
	if err != nil {
		serverError(w, err)
		return
	}
	poBy, grBy := docsBySupplier(pos), docsBySupplier(grs)
	out := []map[string]any{}
	for _, s := range sups {
		st := strField(s, "status")
		if st == "draft" || st == "in_review" || st == "pending_approval" || st == "rejected" || st == "revision" {
			continue
		}
		id := strField(s, "id")
		out = append(out, computeSupplierMetrics(s, poBy[id], grBy[id]))
	}
	sort.Slice(out, func(i, j int) bool { return toFloat(out[i]["performanceScore"]) > toFloat(out[j]["performanceScore"]) })
	writeJSON(w, http.StatusOK, out)
}

// docsWhere: dokumen koleksi dengan field == value (id disertakan).
func (h *Handler) docsWhere(ctx context.Context, col, field, value string) ([]map[string]any, error) {
	it := h.FS.Collection(col).Where(field, "==", value).Documents(ctx)
	defer it.Stop()
	out := []map[string]any{}
	for {
		s, err := it.Next()
		if err == iterator.Done {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, snapToMap(s))
	}
}
