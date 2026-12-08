package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

// 4.1 Customer Management. Satu sumber data pelanggan: identitas, alamat penagihan (address/city),
// alamat pengiriman, pajak, termin, limit kredit, status, dan histori perubahan.
// Status: draft -> pending_approval -> active | rejected | revision; active <-> blocked; inactive.
// Dokumen lama tanpa status dianggap active.

type shipAddrInput struct {
	Label     string `json:"label"`
	Recipient string `json:"recipient"`
	Phone     string `json:"phone"`
	Address   string `json:"address"`
	City      string `json:"city"`
	Default   bool   `json:"default"`
}

type customerInput struct {
	Type              string          `json:"type"` // company | individual
	Name              string          `json:"name"`
	ContactPerson     string          `json:"contactPerson"`
	Phone             string          `json:"phone"`
	Email             string          `json:"email"`
	Address           string          `json:"address"` // alamat penagihan
	City              string          `json:"city"`
	NPWP              string          `json:"npwp"`
	TaxStatus         string          `json:"taxStatus"` // pkp | non_pkp
	PaymentTermDays   int             `json:"paymentTermDays"`
	CreditLimit       float64         `json:"creditLimit"`
	Region            string          `json:"region"`
	Segment           string          `json:"segment"`
	SalesName         string          `json:"salesName"`
	Notes             string          `json:"notes"`
	ShippingAddresses []shipAddrInput `json:"shippingAddresses"`
}

func (in *customerInput) validate() string {
	t := strings.TrimSpace
	in.Type, in.Name, in.ContactPerson, in.Phone, in.Email = t(in.Type), t(in.Name), t(in.ContactPerson), t(in.Phone), t(in.Email)
	in.Address, in.City, in.NPWP, in.TaxStatus, in.Notes = t(in.Address), t(in.City), t(in.NPWP), t(in.TaxStatus), t(in.Notes)
	in.Region, in.Segment, in.SalesName = t(in.Region), t(in.Segment), t(in.SalesName)
	if in.Type == "" {
		in.Type = "company"
	}
	switch {
	case in.Name == "":
		return "nama customer wajib diisi"
	case !inStrs([]string{"company", "individual"}, in.Type):
		return "tipe customer harus company atau individual"
	case in.TaxStatus != "" && !inStrs([]string{"pkp", "non_pkp"}, in.TaxStatus):
		return "status pajak harus pkp atau non_pkp"
	case len(in.Name) > 200:
		return "nama customer maksimal 200 karakter"
	case len(in.ContactPerson) > 100 || len(in.City) > 100 || len(in.Region) > 100 || len(in.Segment) > 100 || len(in.SalesName) > 100:
		return "kontak person, kota, wilayah, segmen, dan nama sales maksimal 100 karakter"
	case len(in.Phone) > 50 || len(in.NPWP) > 50:
		return "telepon dan NPWP maksimal 50 karakter"
	case len(in.Address) > 500:
		return "alamat maksimal 500 karakter"
	case len(in.Notes) > 1000:
		return "catatan maksimal 1000 karakter"
	case in.PaymentTermDays < 0 || in.PaymentTermDays > 365:
		return "termin pembayaran 0-365 hari"
	case !validMoney(in.CreditLimit):
		return "limit kredit tidak valid"
	case len(in.ShippingAddresses) > 20:
		return "maksimal 20 alamat pengiriman"
	}
	if in.Email != "" {
		if _, err := mail.ParseAddress(in.Email); err != nil || len(in.Email) > 150 {
			return "format email tidak valid"
		}
	}
	defaults := 0
	for i := range in.ShippingAddresses {
		a := &in.ShippingAddresses[i]
		a.Label, a.Recipient, a.Phone, a.Address, a.City = t(a.Label), t(a.Recipient), t(a.Phone), t(a.Address), t(a.City)
		if a.Address == "" || len(a.Address) > 500 || len(a.Label) > 60 || len(a.Recipient) > 100 || len(a.Phone) > 50 || len(a.City) > 100 {
			return fmt.Sprintf("alamat pengiriman #%d: alamat wajib (maks 500) dan label/penerima/telepon/kota tidak terlalu panjang", i+1)
		}
		if a.Default {
			defaults++
		}
	}
	if defaults > 1 {
		return "hanya satu alamat pengiriman yang boleh menjadi default"
	}
	return ""
}

// missingFields: kelengkapan data minimal agar pelanggan dapat diajukan/diaktifkan.
func (in *customerInput) missingFields() []string {
	var m []string
	if in.Address == "" {
		m = append(m, "alamat penagihan")
	}
	if in.City == "" {
		m = append(m, "kota")
	}
	if in.Phone == "" && in.Email == "" {
		m = append(m, "telepon atau email")
	}
	if in.TaxStatus == "" {
		m = append(m, "status pajak")
	}
	if in.TaxStatus == "pkp" && in.NPWP == "" {
		m = append(m, "NPWP (wajib untuk PKP)")
	}
	return m
}

func custInputFromDoc(d map[string]any) customerInput {
	in := customerInput{
		Type: strField(d, "type"), Name: strField(d, "name"), ContactPerson: strField(d, "contactPerson"), Phone: strField(d, "phone"),
		Email: strField(d, "email"), Address: strField(d, "address"), City: strField(d, "city"), NPWP: strField(d, "npwp"),
		TaxStatus: strField(d, "taxStatus"), PaymentTermDays: int(toInt(d["paymentTermDays"])), CreditLimit: toFloat(d["creditLimit"]),
	}
	return in
}

func normName(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool { return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') }) {
		switch tok {
		case "pt", "cv", "ud", "tbk", "persero", "fa", "pd":
			continue
		}
		b.WriteString(tok)
	}
	return b.String()
}

// customerDuplicates membandingkan dengan pelanggan lain: block = nama/NPWP sama; warn = email/telepon sama.
func (h *Handler) customerDuplicates(ctx context.Context, name, npwp, email, phone, excludeID string) (block, warn []string, err error) {
	list, err := h.listDocs(ctx, colCustomers)
	if err != nil {
		return nil, nil, err
	}
	nn, np, ne, ph := normName(name), digitsOnly(npwp), strings.ToLower(strings.TrimSpace(email)), digitsOnly(phone)
	for _, c := range list {
		if strField(c, "id") == excludeID {
			continue
		}
		label := strField(c, "code") + " " + strField(c, "name")
		switch {
		case nn != "" && normName(strField(c, "name")) == nn:
			block = append(block, "nama mirip/sama dengan "+label)
		case np != "" && len(np) >= 10 && digitsOnly(strField(c, "npwp")) == np:
			block = append(block, "NPWP sama dengan "+label)
		case ne != "" && strings.ToLower(strField(c, "email")) == ne:
			warn = append(warn, "email sama dengan "+label)
		case len(ph) >= 6 && digitsOnly(strField(c, "phone")) == ph:
			warn = append(warn, "telepon sama dengan "+label)
		}
	}
	return block, warn, nil
}

func shipAddrsToAny(list []shipAddrInput) []any {
	out := make([]any, 0, len(list))
	for _, a := range list {
		out = append(out, map[string]any{"label": a.Label, "recipient": a.Recipient, "phone": a.Phone, "address": a.Address, "city": a.City, "default": a.Default})
	}
	return out
}

func (in *customerInput) fields() map[string]any {
	return map[string]any{
		"type": in.Type, "name": in.Name, "contactPerson": in.ContactPerson, "phone": in.Phone, "email": in.Email,
		"address": in.Address, "city": in.City, "npwp": in.NPWP, "taxStatus": in.TaxStatus, "paymentTermDays": int64(in.PaymentTermDays),
		"creditLimit": in.CreditLimit, "region": in.Region, "segment": in.Segment, "salesName": in.SalesName, "notes": in.Notes,
		"shippingAddresses": shipAddrsToAny(in.ShippingAddresses),
	}
}

// changedFields: nama field yang berubah (untuk histori).
func changedFields(old, nw map[string]any) []string {
	labels := []struct{ k, l string }{
		{"name", "nama"}, {"type", "tipe"}, {"contactPerson", "kontak"}, {"phone", "telepon"}, {"email", "email"}, {"address", "alamat penagihan"}, {"city", "kota"},
		{"npwp", "NPWP"}, {"taxStatus", "status pajak"}, {"region", "wilayah"}, {"segment", "segmen"}, {"salesName", "sales"}, {"notes", "catatan"},
	}
	var out []string
	for _, f := range labels {
		if strField(old, f.k) != strField(nw, f.k) {
			out = append(out, f.l)
		}
	}
	if toInt(old["paymentTermDays"]) != toInt(nw["paymentTermDays"]) {
		out = append(out, "termin")
	}
	if toFloat(old["creditLimit"]) != toFloat(nw["creditLimit"]) {
		out = append(out, "limit kredit")
	}
	if fmt.Sprint(old["shippingAddresses"]) != fmt.Sprint(nw["shippingAddresses"]) {
		out = append(out, "alamat pengiriman")
	}
	return out
}

func (h *Handler) customerNameTaken(ctx context.Context, name, excludeID string) (bool, error) {
	it := h.FS.Collection(colCustomers).Where("name", "==", name).Limit(2).Documents(ctx)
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

// ListCustomers: GET /api/customers (urut nama)
func (h *Handler) ListCustomers(w http.ResponseWriter, r *http.Request) {
	it := h.FS.Collection(colCustomers).OrderBy("name", firestore.Asc).Documents(r.Context())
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
		if strField(m, "status") == "" {
			m["status"] = "active"
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, out)
}

// GetCustomer: GET /api/customers/{id}
func (h *Handler) GetCustomer(w http.ResponseWriter, r *http.Request) {
	snap, err := h.FS.Collection(colCustomers).Doc(r.PathValue("id")).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "customer tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	m := snapToMap(snap)
	if strField(m, "status") == "" {
		m["status"] = "active"
	}
	writeJSON(w, http.StatusOK, m)
}

// CheckCustomerDuplicates: POST /api/customers/check-duplicates {id,name,npwp,email,phone}
func (h *Handler) CheckCustomerDuplicates(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID, Name, NPWP, Email, Phone string
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	block, warn, err := h.customerDuplicates(r.Context(), in.Name, in.NPWP, in.Email, in.Phone, in.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"block": block, "warn": warn})
}

// CreateCustomer: POST /api/customers. Kode otomatis CUST-0001. Dokumen baru berstatus draft.
func (h *Handler) CreateCustomer(w http.ResponseWriter, r *http.Request) {
	var in customerInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	block, warn, err := h.customerDuplicates(r.Context(), in.Name, in.NPWP, in.Email, in.Phone, "")
	if err != nil {
		serverError(w, err)
		return
	}
	if len(block) > 0 {
		writeError(w, http.StatusConflict, "kemungkinan duplikasi: "+strings.Join(block, "; "))
		return
	}
	if in.PaymentTermDays == 0 {
		if s, err := h.loadSalesSettings(r.Context()); err == nil {
			in.PaymentTermDays = s.DefaultTermDays
		}
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	d := in.fields()
	d["status"], d["duplicateWarnings"] = "draft", warn
	d["history"] = []any{histEntry(u, name, "create", "", "draft", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"] = now, now, u.UID, name
	ref, _, err := h.createNumbered(r.Context(), colCustomers, "customers", "CUST", "", "code", d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateCustomer: PUT /api/customers/{id}. SO lama tidak berubah (memakai snapshot). Perubahan dicatat di history.
func (h *Handler) UpdateCustomer(w http.ResponseWriter, r *http.Request) {
	var in customerInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, old, ok := h.loadDoc(w, r, colCustomers, "customer tidak ditemukan")
	if !ok {
		return
	}
	st := strField(old, "status")
	if st == "pending_approval" {
		writeError(w, http.StatusConflict, "customer sedang menunggu approval dan tidak dapat diubah")
		return
	}
	u := middleware.FromContext(r.Context())
	if (toFloat(old["creditLimit"]) != in.CreditLimit || toInt(old["paymentTermDays"]) != int64(in.PaymentTermDays)) && !(u.IsManager() || u.IsAdmin()) {
		writeError(w, http.StatusForbidden, "limit kredit dan termin pembayaran hanya dapat diubah oleh Manager/Admin")
		return
	}
	block, warn, err := h.customerDuplicates(r.Context(), in.Name, in.NPWP, in.Email, in.Phone, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(block) > 0 {
		writeError(w, http.StatusConflict, "kemungkinan duplikasi: "+strings.Join(block, "; "))
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	d := in.fields()
	ch := changedFields(old, d)
	note := ""
	if len(ch) > 0 {
		note = "Diubah: " + strings.Join(ch, ", ")
	}
	ups := make([]firestore.Update, 0, len(d)+4)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	cur := st
	if cur == "" {
		cur = "active"
	}
	ups = append(ups, firestore.Update{Path: "duplicateWarnings", Value: warn},
		firestore.Update{Path: "history", Value: appendHist(old, histEntry(u, name, "update", cur, cur, note))},
		firestore.Update{Path: "updatedAt", Value: time.Now()}, firestore.Update{Path: "updatedBy", Value: u.UID})
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitCustomer: POST /api/customers/{id}/submit — periksa kelengkapan & duplikasi, lalu approval (atau langsung aktif).
func (h *Handler) SubmitCustomer(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colCustomers, "customer tidak ditemukan")
	if !ok {
		return
	}
	st := strField(d, "status")
	if st != "draft" && st != "revision" && st != "rejected" {
		writeError(w, http.StatusConflict, "customer berstatus \""+st+"\" tidak dapat diajukan")
		return
	}
	in := custInputFromDoc(d)
	if miss := in.missingFields(); len(miss) > 0 {
		writeError(w, http.StatusBadRequest, "data belum lengkap: "+strings.Join(miss, ", "))
		return
	}
	block, _, err := h.customerDuplicates(r.Context(), in.Name, in.NPWP, in.Email, in.Phone, ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(block) > 0 {
		writeError(w, http.StatusConflict, "kemungkinan duplikasi: "+strings.Join(block, "; "))
		return
	}
	s, err := h.loadSalesSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	var ups []firestore.Update
	if s.CustomerApproval {
		ups, err = h.beginApproval(r.Context(), dtCustomer, d, u, name, 0, "")
		if err != nil {
			serverError(w, err)
			return
		}
	} else {
		now := time.Now()
		ups = []firestore.Update{
			{Path: "status", Value: "active"}, {Path: "activatedAt", Value: now},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "approve", st, "active", "Aktif otomatis (approval tidak diwajibkan)"))},
			{Path: "updatedAt", Value: now},
		}
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{"draft", "revision", "rejected"}, ups); writeTxError(w, err, "customer tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SetCustomerStatus: POST /api/customers/{id}/status {status: active|blocked|inactive, note}
func (h *Handler) SetCustomerStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Status, in.Note = strings.TrimSpace(in.Status), strings.TrimSpace(in.Note)
	if !inStrs([]string{"active", "blocked", "inactive"}, in.Status) || in.Note == "" || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "status harus active/blocked/inactive dan alasan wajib diisi (maks 500 karakter)")
		return
	}
	ref, d, ok := h.loadDoc(w, r, colCustomers, "customer tidak ditemukan")
	if !ok {
		return
	}
	cur := strField(d, "status")
	if cur == "" {
		cur = "active"
	}
	if !inStrs([]string{"active", "blocked", "inactive"}, cur) {
		writeError(w, http.StatusConflict, "status \""+cur+"\" hanya dapat diubah lewat proses pengajuan")
		return
	}
	if cur == in.Status {
		writeError(w, http.StatusConflict, "customer sudah berstatus tersebut")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ups := []firestore.Update{
		{Path: "status", Value: in.Status}, {Path: "statusNote", Value: in.Note},
		{Path: "history", Value: appendHist(d, histEntry(u, name, "status", cur, in.Status, in.Note))}, {Path: "updatedAt", Value: time.Now()},
	}
	if err := h.txUpdateIf(r.Context(), ref, []string{cur, ""}, ups); writeTxError(w, err, "customer tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteCustomer: DELETE /api/customers/{id}. Ditolak (409) bila sudah dipakai di quotation/Sales Order.
func (h *Handler) DeleteCustomer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ref := h.FS.Collection(colCustomers).Doc(id)
	if _, err := ref.Get(r.Context()); err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "customer tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	for _, col := range []string{colSO, colQuotations} {
		it := h.FS.Collection(col).Where("customerId", "==", id).Limit(1).Documents(r.Context())
		_, err := it.Next()
		it.Stop()
		if err == nil {
			writeError(w, http.StatusConflict, "customer sudah dipakai di quotation/Sales Order dan tidak bisa dihapus (nonaktifkan saja)")
			return
		} else if err != iterator.Done {
			serverError(w, err)
			return
		}
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
