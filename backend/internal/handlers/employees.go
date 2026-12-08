package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
	"erp-backend/internal/models"
)

// Employee Database: master karyawan, departemen, perubahan data (mutasi/promosi/status) dan histori.
//   recordStatus: draft -> pending_approval -> active -> inactive
// HR (admin) membuat & memverifikasi dokumen; Manager/Super Admin menyetujui. Karyawan aktif tidak
// diubah langsung untuk jabatan/departemen/atasan/status/gaji — lewat "Perubahan Data" (disetujui dulu).

const (
	colEmployees   = "employees"
	colDepartments = "departments"
	colEmpChanges  = "employee_changes"
	colEmpHistory  = "employee_history"
)

var (
	empStatuses  = map[string]bool{"permanent": true, "contract": true, "probation": true, "intern": true}
	ptkpStatuses = map[string]bool{"TK/0": true, "TK/1": true, "TK/2": true, "TK/3": true, "K/0": true, "K/1": true, "K/2": true, "K/3": true}
)

/* ------------------------------ departemen ------------------------------ */

type deptInput struct {
	Name           string `json:"name"`
	Code           string `json:"code"`
	HeadEmployeeID string `json:"headEmployeeId"`
	Description    string `json:"description"`
}

func (in *deptInput) validate() string {
	in.Name = strings.TrimSpace(in.Name)
	in.Code = strings.TrimSpace(in.Code)
	in.HeadEmployeeID = strings.TrimSpace(in.HeadEmployeeID)
	in.Description = strings.TrimSpace(in.Description)
	switch {
	case in.Name == "":
		return "nama departemen wajib diisi"
	case len(in.Name) > 100 || len(in.Code) > 20 || len(in.Description) > 300:
		return "nama (maks 100), kode (maks 20), atau deskripsi (maks 300) terlalu panjang"
	}
	return ""
}

func (h *Handler) listDocs(ctx context.Context, col string) ([]map[string]any, error) {
	it := h.FS.Collection(col).Documents(ctx)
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

// ListDepartments: GET /api/departments
func (h *Handler) ListDepartments(w http.ResponseWriter, r *http.Request) {
	out, err := h.listDocs(r.Context(), colDepartments)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(strField(out[i], "name")) < strings.ToLower(strField(out[j], "name"))
	})
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) deptNameTaken(ctx context.Context, name, exclude string) (bool, error) {
	all, err := h.listDocs(ctx, colDepartments)
	if err != nil {
		return false, err
	}
	for _, d := range all {
		if strings.EqualFold(strField(d, "name"), name) && strField(d, "id") != exclude {
			return true, nil
		}
	}
	return false, nil
}

// CreateDepartment: POST /api/departments (HR)
func (h *Handler) CreateDepartment(w http.ResponseWriter, r *http.Request) {
	var in deptInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if taken, err := h.deptNameTaken(r.Context(), in.Name, ""); err != nil {
		serverError(w, err)
		return
	} else if taken {
		writeError(w, http.StatusConflict, "nama departemen sudah ada")
		return
	}
	ref, _, err := h.FS.Collection(colDepartments).Add(r.Context(), map[string]any{
		"name": in.Name, "code": in.Code, "headEmployeeId": in.HeadEmployeeID, "description": in.Description,
		"createdAt": time.Now(),
	})
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateDepartment: PUT /api/departments/{id} (HR)
func (h *Handler) UpdateDepartment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in deptInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref := h.FS.Collection(colDepartments).Doc(id)
	if _, err := ref.Get(r.Context()); err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "departemen tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	if taken, err := h.deptNameTaken(r.Context(), in.Name, id); err != nil {
		serverError(w, err)
		return
	} else if taken {
		writeError(w, http.StatusConflict, "nama departemen sudah ada")
		return
	}
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "name", Value: in.Name}, {Path: "code", Value: in.Code},
		{Path: "headEmployeeId", Value: in.HeadEmployeeID}, {Path: "description", Value: in.Description},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteDepartment: DELETE /api/departments/{id} (HR) — ditolak bila masih dipakai karyawan.
func (h *Handler) DeleteDepartment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	it := h.FS.Collection(colEmployees).Where("departmentId", "==", id).Limit(1).Documents(r.Context())
	_, err := it.Next()
	it.Stop()
	if err == nil {
		writeError(w, http.StatusConflict, "departemen masih dipakai karyawan")
		return
	} else if err != iterator.Done {
		serverError(w, err)
		return
	}
	if _, err := h.FS.Collection(colDepartments).Doc(id).Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeDoc menulis satu dokumen apa adanya (dengan id).
func (h *Handler) writeDoc(w http.ResponseWriter, r *http.Request, ref *firestore.DocumentRef, code int) {
	snap, err := ref.Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, code, snapToMap(snap))
}

/* ------------------------------- karyawan ------------------------------- */

type amountLine struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
}

type docLine struct {
	Type     string `json:"type"`
	Note     string `json:"note"`
	Verified bool   `json:"verified"`
}

type empInput struct {
	FullName      string `json:"fullName"`
	Email         string `json:"email"`
	Phone         string `json:"phone"`
	NIK           string `json:"nik"`
	BirthDate     string `json:"birthDate"`
	Gender        string `json:"gender"`
	Address       string `json:"address"`
	MaritalStatus string `json:"maritalStatus"` // status PTKP: TK/0, K/1, ...
	NPWP          string `json:"npwp"`
	Bank          struct {
		Name    string `json:"name"`
		Account string `json:"account"`
		Holder  string `json:"holder"`
	} `json:"bank"`
	DepartmentID     string `json:"departmentId"`
	Position         string `json:"position"`
	EmploymentStatus string `json:"employmentStatus"`
	JoinDate         string `json:"joinDate"`
	EndDate          string `json:"endDate"`
	SupervisorID     string `json:"supervisorId"`
	UserID           string `json:"userId"`
	ShiftID          string `json:"shiftId"`
	Salary           struct {
		BaseSalary       float64      `json:"baseSalary"`
		Allowances       []amountLine `json:"allowances"`
		FixedDeductions  []amountLine `json:"fixedDeductions"`
		OvertimeEligible bool         `json:"overtimeEligible"`
	} `json:"salary"`
	Documents []docLine `json:"documents"`
}

func cleanLines(in []amountLine, what string) ([]map[string]any, string) {
	out := make([]map[string]any, 0, len(in))
	if len(in) > 20 {
		return nil, what + ": maksimal 20 baris"
	}
	for _, l := range in {
		name := strings.TrimSpace(l.Name)
		if name == "" && l.Amount == 0 {
			continue
		}
		if name == "" || len(name) > 60 {
			return nil, what + ": nama komponen wajib diisi (maks 60 karakter)"
		}
		if !validMoney(l.Amount) {
			return nil, what + ": nominal harus angka >= 0"
		}
		out = append(out, map[string]any{"name": name, "amount": round2(l.Amount)})
	}
	return out, ""
}

func (in *empInput) normalize() {
	for _, p := range []*string{&in.FullName, &in.Email, &in.Phone, &in.NIK, &in.BirthDate, &in.Gender, &in.Address,
		&in.MaritalStatus, &in.NPWP, &in.Bank.Name, &in.Bank.Account, &in.Bank.Holder, &in.DepartmentID, &in.Position,
		&in.EmploymentStatus, &in.JoinDate, &in.EndDate, &in.SupervisorID, &in.UserID, &in.ShiftID} {
		*p = strings.TrimSpace(*p)
	}
	in.Email = strings.ToLower(in.Email)
	if in.MaritalStatus == "" {
		in.MaritalStatus = "TK/0"
	}
	if in.EmploymentStatus == "" {
		in.EmploymentStatus = "permanent"
	}
}

// validateEmployee memeriksa input dan referensinya. selfID = id karyawan yang sedang diedit ("" saat baru).
func (h *Handler) validateEmployee(ctx context.Context, in *empInput, selfID string) (string, error) {
	in.normalize()
	switch {
	case in.FullName == "" || len(in.FullName) > 150:
		return "nama lengkap wajib diisi (maks 150 karakter)", nil
	case in.Position == "" || len(in.Position) > 100:
		return "jabatan wajib diisi (maks 100 karakter)", nil
	case !empStatuses[in.EmploymentStatus]:
		return "status kerja harus permanent, contract, probation, atau intern", nil
	case !ptkpStatuses[in.MaritalStatus]:
		return "status PTKP tidak valid (TK/0..TK/3, K/0..K/3)", nil
	case len(in.Address) > 500 || len(in.Phone) > 50 || len(in.NIK) > 32 || len(in.NPWP) > 32 || len(in.Gender) > 20:
		return "ada isian yang terlalu panjang", nil
	case len(in.Bank.Name) > 60 || len(in.Bank.Account) > 40 || len(in.Bank.Holder) > 100:
		return "data bank terlalu panjang", nil
	}
	if in.Email != "" {
		if _, err := mail.ParseAddress(in.Email); err != nil {
			return "format email tidak valid", nil
		}
	}
	jd, ok := parseDay(in.JoinDate)
	if !ok {
		return "tanggal masuk tidak valid (YYYY-MM-DD)", nil
	}
	if in.BirthDate != "" {
		if _, ok := parseDay(in.BirthDate); !ok {
			return "tanggal lahir tidak valid (YYYY-MM-DD)", nil
		}
	}
	if in.EndDate != "" {
		ed, ok := parseDay(in.EndDate)
		if !ok || ed.Before(jd) {
			return "tanggal berakhir tidak valid atau sebelum tanggal masuk", nil
		}
	}
	if !validMoney(in.Salary.BaseSalary) {
		return "gaji pokok harus angka >= 0", nil
	}
	if _, msg := cleanLines(in.Salary.Allowances, "tunjangan"); msg != "" {
		return msg, nil
	}
	if _, msg := cleanLines(in.Salary.FixedDeductions, "potongan tetap"); msg != "" {
		return msg, nil
	}
	if len(in.Documents) > 30 {
		return "maksimal 30 dokumen", nil
	}
	for i := range in.Documents {
		in.Documents[i].Type = strings.TrimSpace(in.Documents[i].Type)
		in.Documents[i].Note = strings.TrimSpace(in.Documents[i].Note)
		if in.Documents[i].Type == "" || len(in.Documents[i].Type) > 60 || len(in.Documents[i].Note) > 200 {
			return "jenis dokumen wajib diisi (maks 60 karakter), catatan maks 200", nil
		}
	}
	// referensi
	if in.DepartmentID != "" {
		if _, err := h.FS.Collection(colDepartments).Doc(in.DepartmentID).Get(ctx); err != nil {
			if isNotFound(err) {
				return "departemen tidak ditemukan", nil
			}
			return "", err
		}
	}
	if in.SupervisorID != "" {
		if in.SupervisorID == selfID {
			return "atasan tidak boleh diri sendiri", nil
		}
		sup, err := h.employeeByID(ctx, in.SupervisorID)
		if err != nil {
			return "", err
		}
		if sup == nil {
			return "atasan tidak ditemukan", nil
		}
	}
	if in.UserID != "" {
		if _, err := h.FS.Collection("users").Doc(in.UserID).Get(ctx); err != nil {
			if isNotFound(err) {
				return "akun user tidak ditemukan", nil
			}
			return "", err
		}
		other, err := h.employeeByUser(ctx, in.UserID)
		if err != nil {
			return "", err
		}
		if other != nil && other.ID != selfID {
			return "akun user ini sudah ditautkan ke karyawan " + other.str("employeeNo"), nil
		}
	}
	return "", nil
}

func (in *empInput) salaryMap() map[string]any {
	al, _ := cleanLines(in.Salary.Allowances, "")
	fd, _ := cleanLines(in.Salary.FixedDeductions, "")
	return map[string]any{
		"baseSalary": round2(in.Salary.BaseSalary), "allowances": al, "fixedDeductions": fd,
		"overtimeEligible": in.Salary.OvertimeEligible,
	}
}

func (in *empInput) toMap() map[string]any {
	return map[string]any{
		"fullName": in.FullName, "email": in.Email, "phone": in.Phone, "nik": in.NIK, "birthDate": in.BirthDate,
		"gender": in.Gender, "address": in.Address, "maritalStatus": in.MaritalStatus, "npwp": in.NPWP,
		"bank":         map[string]any{"name": in.Bank.Name, "account": in.Bank.Account, "holder": in.Bank.Holder},
		"departmentId": in.DepartmentID, "position": in.Position, "employmentStatus": in.EmploymentStatus,
		"joinDate": in.JoinDate, "endDate": in.EndDate, "supervisorId": in.SupervisorID, "userId": in.UserID,
		"shiftId": in.ShiftID, "salary": in.salaryMap(),
	}
}

// docsToMaps: simpan dokumen; verifiedBy/At dipertahankan bila sudah terverifikasi, diisi baru bila baru diverifikasi.
func docsToMaps(in []docLine, old []any, u *middleware.User) []map[string]any {
	prev := map[string]map[string]any{}
	for _, o := range old {
		if m, ok := o.(map[string]any); ok {
			prev[strField(m, "type")] = m
		}
	}
	out := make([]map[string]any, 0, len(in))
	for _, d := range in {
		m := map[string]any{"type": d.Type, "note": d.Note, "verified": d.Verified}
		if d.Verified {
			if p, ok := prev[d.Type]; ok && p["verified"] == true {
				m["verifiedBy"], m["verifiedAt"] = p["verifiedBy"], p["verifiedAt"]
			} else {
				m["verifiedBy"], m["verifiedAt"] = u.Email, time.Now()
			}
		}
		out = append(out, m)
	}
	return out
}

func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func (h *Handler) addHistory(ctx context.Context, empID, date, typ, title string, detail map[string]any, by *middleware.User) {
	if _, _, err := h.FS.Collection(colEmpHistory).Add(ctx, map[string]any{
		"employeeId": empID, "date": date, "type": typ, "title": title, "detail": detail,
		"by": by.UID, "byEmail": by.Email, "at": time.Now(),
	}); err != nil {
		log.Printf("peringatan: gagal mencatat histori kepegawaian %s: %v", empID, err)
	}
}

// insertEmployee membuat dokumen karyawan baru (nomor EMP-0001 otomatis) + histori. Dipakai CreateEmployee,
// import user, dan perekrutan kandidat.
func (h *Handler) insertEmployee(ctx context.Context, data map[string]any, u *middleware.User, histTitle string) (string, string, error) {
	seq, err := h.nextSeq(ctx, "employees")
	if err != nil {
		return "", "", err
	}
	no := fmt.Sprintf("EMP-%04d", seq)
	data["employeeNo"] = no
	data["createdAt"], data["updatedAt"], data["createdBy"] = time.Now(), time.Now(), u.UID
	ref, _, err := h.FS.Collection(colEmployees).Add(ctx, data)
	if err != nil {
		return "", "", err
	}
	h.addHistory(ctx, ref.ID, strField(data, "joinDate"), "created", histTitle, nil, u)
	return ref.ID, no, nil
}

// empMap: dokumen karyawan untuk respons (id + redaksi data sensitif).
func empMap(e empRec, full bool) map[string]any {
	m := make(map[string]any, len(e.D)+1)
	for k, v := range e.D {
		m[k] = v
	}
	m["id"] = e.ID
	redactEmployee(m, full)
	return m
}

// ListEmployees: GET /api/employees?status=
func (h *Handler) ListEmployees(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	emps, err := h.loadEmployees(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	filter := r.URL.Query().Get("status")
	out := make([]map[string]any, 0, len(emps))
	for _, e := range emps {
		if filter != "" && filter != "all" && e.str("recordStatus") != filter {
			continue
		}
		out = append(out, empMap(e, isHR(u) || e.str("userId") == u.UID))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetEmployee: GET /api/employees/{id}
func (h *Handler) GetEmployee(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	e, err := h.employeeByID(r.Context(), r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	if e == nil {
		writeError(w, http.StatusNotFound, "karyawan tidak ditemukan")
		return
	}
	writeJSON(w, http.StatusOK, empMap(*e, isHR(u) || e.str("userId") == u.UID))
}

// MyEmployee: GET /api/me/employee — data karyawan milik akun yang login (null bila belum ditautkan).
func (h *Handler) MyEmployee(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	e, err := h.employeeByUser(r.Context(), u.UID)
	if err != nil {
		serverError(w, err)
		return
	}
	if e == nil {
		writeJSON(w, http.StatusOK, map[string]any{"employee": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"employee": empMap(*e, true)})
}

// CreateEmployee: POST /api/employees (HR) — status awal draft.
func (h *Handler) CreateEmployee(w http.ResponseWriter, r *http.Request) {
	var in empInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	msg, err := h.validateEmployee(r.Context(), &in, "")
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	data := in.toMap()
	data["documents"] = docsToMaps(in.Documents, nil, u)
	data["recordStatus"] = "draft"
	id, _, err := h.insertEmployee(r.Context(), data, u, "Data karyawan dibuat")
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, h.FS.Collection(colEmployees).Doc(id), http.StatusCreated)
}

// restrictedChanged: field yang terkunci untuk karyawan aktif (harus lewat Perubahan Data).
func restrictedChanged(old map[string]any, in *empInput) []string {
	var bad []string
	for k, nv := range map[string]string{
		"departmentId": in.DepartmentID, "position": in.Position, "employmentStatus": in.EmploymentStatus,
		"supervisorId": in.SupervisorID, "joinDate": in.JoinDate, "endDate": in.EndDate,
	} {
		if strField(old, k) != nv {
			bad = append(bad, k)
		}
	}
	if !sameJSON(old["salary"], in.salaryMap()) {
		bad = append(bad, "salary")
	}
	sort.Strings(bad)
	return bad
}

// UpdateEmployee: PUT /api/employees/{id} (HR). Draft: semua field. Aktif: field terkunci ditolak.
func (h *Handler) UpdateEmployee(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in empInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	e, err := h.employeeByID(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	if e == nil {
		writeError(w, http.StatusNotFound, "karyawan tidak ditemukan")
		return
	}
	st := e.str("recordStatus")
	if st == "pending_approval" || st == "inactive" {
		writeError(w, http.StatusConflict, "data berstatus "+st+" tidak dapat diedit")
		return
	}
	msg, err := h.validateEmployee(r.Context(), &in, id)
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if st == "active" {
		if bad := restrictedChanged(e.D, &in); len(bad) > 0 {
			writeError(w, http.StatusConflict, "karyawan aktif: "+strings.Join(bad, ", ")+" hanya bisa diubah lewat Perubahan Data (perlu persetujuan)")
			return
		}
	}
	u := middleware.FromContext(r.Context())
	old, _ := e.D["documents"].([]any)
	data := in.toMap()
	data["documents"] = docsToMaps(in.Documents, old, u)
	data["updatedAt"] = time.Now()
	ups := make([]firestore.Update, 0, len(data))
	for k, v := range data {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ref := h.FS.Collection(colEmployees).Doc(id)
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// SubmitEmployee: POST /api/employees/{id}/submit (HR) — draft -> pending_approval.
// Syarat: minimal 1 dokumen dan semuanya sudah diverifikasi.
func (h *Handler) SubmitEmployee(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	e, err := h.employeeByID(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	if e == nil {
		writeError(w, http.StatusNotFound, "karyawan tidak ditemukan")
		return
	}
	if e.str("recordStatus") != "draft" {
		writeError(w, http.StatusConflict, "hanya data draft yang bisa diajukan")
		return
	}
	docs, _ := e.D["documents"].([]any)
	if len(docs) == 0 {
		writeError(w, http.StatusBadRequest, "tambahkan minimal 1 dokumen pendukung")
		return
	}
	for _, d := range docs {
		if m, ok := d.(map[string]any); ok && m["verified"] != true {
			writeError(w, http.StatusBadRequest, "dokumen \""+strField(m, "type")+"\" belum diverifikasi")
			return
		}
	}
	u := middleware.FromContext(r.Context())
	ref := h.FS.Collection(colEmployees).Doc(id)
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "recordStatus", Value: "pending_approval"}, {Path: "submittedBy", Value: u.UID},
		{Path: "submittedAt", Value: time.Now()}, {Path: "rejectionNote", Value: firestore.Delete},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ApproveEmployee: POST /api/employees/{id}/approve (manager / super_admin) — pending_approval -> active.
func (h *Handler) ApproveEmployee(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	id := r.PathValue("id")
	ref := h.FS.Collection(colEmployees).Doc(id)
	var name, joinDate string
	err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		if strField(d, "recordStatus") != "pending_approval" {
			return uerr(http.StatusConflict, "data tidak sedang menunggu persetujuan")
		}
		if strField(d, "submittedBy") == u.UID && !u.IsSuperAdmin() {
			return uerr(http.StatusForbidden, "tidak dapat menyetujui data yang Anda ajukan sendiri")
		}
		name, joinDate = strField(d, "fullName"), strField(d, "joinDate")
		return tx.Update(ref, []firestore.Update{
			{Path: "recordStatus", Value: "active"}, {Path: "approvedBy", Value: u.UID},
			{Path: "approvedAt", Value: time.Now()}, {Path: "updatedAt", Value: time.Now()},
		})
	})
	if writeTxError(w, err, "karyawan tidak ditemukan") {
		return
	}
	h.addHistory(r.Context(), id, joinDate, "activated", "Data disetujui & karyawan diaktifkan: "+name, nil, u)
	h.writeDoc(w, r, ref, http.StatusOK)
}

// RejectEmployee: POST /api/employees/{id}/reject {note} (manager / super_admin) — kembali ke draft.
func (h *Handler) RejectEmployee(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	note := strings.TrimSpace(req.Note)
	if note == "" || len(note) > 500 {
		writeError(w, http.StatusBadRequest, "alasan penolakan wajib diisi (maks 500 karakter)")
		return
	}
	ref := h.FS.Collection(colEmployees).Doc(r.PathValue("id"))
	err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		if strField(snap.Data(), "recordStatus") != "pending_approval" {
			return uerr(http.StatusConflict, "data tidak sedang menunggu persetujuan")
		}
		return tx.Update(ref, []firestore.Update{
			{Path: "recordStatus", Value: "draft"}, {Path: "rejectionNote", Value: note}, {Path: "updatedAt", Value: time.Now()},
		})
	})
	if writeTxError(w, err, "karyawan tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeactivateEmployee: POST /api/employees/{id}/deactivate {exitDate, reason, deactivateUser} (HR).
func (h *Handler) DeactivateEmployee(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExitDate       string `json:"exitDate"`
		Reason         string `json:"reason"`
		DeactivateUser bool   `json:"deactivateUser"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if _, ok := parseDay(req.ExitDate); !ok {
		writeError(w, http.StatusBadRequest, "tanggal keluar tidak valid (YYYY-MM-DD)")
		return
	}
	if req.Reason == "" || len(req.Reason) > 300 {
		writeError(w, http.StatusBadRequest, "alasan keluar wajib diisi (maks 300 karakter)")
		return
	}
	u := middleware.FromContext(r.Context())
	id := r.PathValue("id")
	e, err := h.employeeByID(r.Context(), id)
	if err != nil {
		serverError(w, err)
		return
	}
	if e == nil {
		writeError(w, http.StatusNotFound, "karyawan tidak ditemukan")
		return
	}
	if !e.active() {
		writeError(w, http.StatusConflict, "hanya karyawan aktif yang bisa dinonaktifkan")
		return
	}
	jd, _ := parseDay(e.str("joinDate"))
	if ed, _ := parseDay(req.ExitDate); ed.Before(jd) {
		writeError(w, http.StatusBadRequest, "tanggal keluar sebelum tanggal masuk")
		return
	}
	ref := h.FS.Collection(colEmployees).Doc(id)
	if _, err := ref.Update(r.Context(), []firestore.Update{
		{Path: "recordStatus", Value: "inactive"}, {Path: "endDate", Value: req.ExitDate},
		{Path: "exitReason", Value: req.Reason}, {Path: "updatedAt", Value: time.Now()},
	}); err != nil {
		serverError(w, err)
		return
	}
	h.addHistory(r.Context(), id, req.ExitDate, "exit", "Keluar: "+req.Reason, nil, u)
	if uid := e.str("userId"); req.DeactivateUser && uid != "" && uid != u.UID {
		if _, err := h.FS.Collection("users").Doc(uid).Update(r.Context(), []firestore.Update{
			{Path: "status", Value: models.StatusInactive}, {Path: "deactivated_at", Value: time.Now()}, {Path: "deactivated_by", Value: u.UID},
		}); err == nil {
			h.setAuthDisabled(r.Context(), uid, true)
		}
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// EmployeeHistory: GET /api/employees/{id}/history — histori kepegawaian (terbaru dulu).
func (h *Handler) EmployeeHistory(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	id := r.PathValue("id")
	if !isHR(u) && !u.IsManager() {
		me, err := h.employeeByUser(r.Context(), u.UID)
		if err != nil {
			serverError(w, err)
			return
		}
		if me == nil || me.ID != id {
			writeError(w, http.StatusForbidden, "akses ditolak")
			return
		}
	}
	it := h.FS.Collection(colEmpHistory).Where("employeeId", "==", id).Documents(r.Context())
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
	sort.SliceStable(out, func(i, j int) bool {
		a, b := strField(out[i], "date"), strField(out[j], "date")
		if a != b {
			return a > b
		}
		ti, _ := out[i]["at"].(time.Time)
		tj, _ := out[j]["at"].(time.Time)
		return ti.After(tj)
	})
	writeJSON(w, http.StatusOK, out)
}

// ImportUsersAsEmployees: POST /api/employees/import-users (HR).
// Membuat karyawan AKTIF dari user ber-role "karyawan" yang belum ditautkan (migrasi dari versi lama);
// gaji disalin dari employee_salaries bila ada.
func (h *Handler) ImportUsersAsEmployees(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	linked := map[string]bool{}
	emps, err := h.loadEmployees(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	for _, e := range emps {
		if uid := e.str("userId"); uid != "" {
			linked[uid] = true
		}
	}
	it := h.FS.Collection("users").Documents(r.Context())
	defer it.Stop()
	created, skipped := 0, 0
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			serverError(w, err)
			return
		}
		d := s.Data()
		if models.NormalizeRole(strField(d, "role_name")) != models.RoleKaryawan ||
			models.NormalizeStatus(strField(d, "status")) != models.StatusActive || linked[s.Ref.ID] {
			skipped++
			continue
		}
		join := todayWIB()
		if t, ok := d["created_at"].(time.Time); ok {
			join = t.In(wib)
		}
		sal := map[string]any{"baseSalary": float64(0), "allowances": []map[string]any{}, "fixedDeductions": []map[string]any{}, "overtimeEligible": false}
		if ss, err := h.FS.Collection(colSalaries).Doc(s.Ref.ID).Get(r.Context()); err == nil {
			sd := ss.Data()
			sal["baseSalary"] = toFloat(sd["baseSalary"])
			if a := toFloat(sd["allowance"]); a > 0 {
				sal["allowances"] = []map[string]any{{"name": "Tunjangan tetap", "amount": a}}
			}
			if f := toFloat(sd["deduction"]); f > 0 {
				sal["fixedDeductions"] = []map[string]any{{"name": "Potongan tetap", "amount": f}}
			}
		}
		name := strField(d, "name")
		if name == "" {
			name = strings.Split(strField(d, "email"), "@")[0]
		}
		_, _, err = h.insertEmployee(r.Context(), map[string]any{
			"fullName": name, "email": strField(d, "email"), "phone": "", "nik": "", "birthDate": "", "gender": "", "address": "",
			"maritalStatus": "TK/0", "npwp": "", "bank": map[string]any{"name": "", "account": "", "holder": ""},
			"departmentId": "", "position": "Karyawan", "employmentStatus": "permanent", "joinDate": ymd(join), "endDate": "",
			"supervisorId": "", "userId": s.Ref.ID, "shiftId": "", "salary": sal, "documents": []map[string]any{},
			"recordStatus": "active", "approvedBy": u.UID, "approvedAt": time.Now(),
		}, u, "Diimpor dari akun user (migrasi)")
		if err != nil {
			serverError(w, err)
			return
		}
		created++
	}
	writeJSON(w, http.StatusOK, map[string]any{"created": created, "skipped": skipped})
}
