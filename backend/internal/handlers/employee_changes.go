package handlers

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
	"erp-backend/internal/models"
)

// Perubahan data kepegawaian (promosi, mutasi, perubahan status/jabatan/gaji): diajukan HR,
// disetujui Manager/Super Admin, lalu diterapkan ke data karyawan dan dicatat di histori.
// Perubahan role akun (hak akses sistem) hanya boleh disetujui Super Admin.

type changeInput struct {
	EmployeeID    string `json:"employeeId"`
	Type          string `json:"type"`
	EffectiveDate string `json:"effectiveDate"`
	Reason        string `json:"reason"`
	Changes       struct {
		DepartmentID     *string  `json:"departmentId"`
		Position         *string  `json:"position"`
		EmploymentStatus *string  `json:"employmentStatus"`
		SupervisorID     *string  `json:"supervisorId"`
		BaseSalary       *float64 `json:"baseSalary"`
		EndDate          *string  `json:"endDate"`
	} `json:"changes"`
	RoleName string `json:"roleName"` // opsional: ubah role akun login yang tertaut
}

var changeFields = map[string][]string{
	"promotion":       {"position", "baseSalary", "supervisorId"},
	"transfer":        {"departmentId", "supervisorId", "position"},
	"status_change":   {"employmentStatus", "endDate"},
	"salary_change":   {"baseSalary"},
	"position_change": {"position"},
}

var changeTitles = map[string]string{
	"promotion": "Promosi", "transfer": "Mutasi", "status_change": "Perubahan status kerja",
	"salary_change": "Perubahan gaji pokok", "position_change": "Perubahan jabatan",
}

func (c *changeInput) toMap() map[string]any {
	m := map[string]any{}
	if p := c.Changes.DepartmentID; p != nil {
		m["departmentId"] = strings.TrimSpace(*p)
	}
	if p := c.Changes.Position; p != nil {
		m["position"] = strings.TrimSpace(*p)
	}
	if p := c.Changes.EmploymentStatus; p != nil {
		m["employmentStatus"] = strings.TrimSpace(*p)
	}
	if p := c.Changes.SupervisorID; p != nil {
		m["supervisorId"] = strings.TrimSpace(*p)
	}
	if p := c.Changes.BaseSalary; p != nil {
		m["baseSalary"] = round2(*p)
	}
	if p := c.Changes.EndDate; p != nil {
		m["endDate"] = strings.TrimSpace(*p)
	}
	return m
}

// ListEmployeeChanges: GET /api/employee-changes (terbaru dulu)
func (h *Handler) ListEmployeeChanges(w http.ResponseWriter, r *http.Request) {
	out, err := h.listDocs(r.Context(), colEmpChanges)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.SliceStable(out, func(i, j int) bool {
		ti, _ := out[i]["createdAt"].(time.Time)
		tj, _ := out[j]["createdAt"].(time.Time)
		return ti.After(tj)
	})
	writeJSON(w, http.StatusOK, out)
}

// CreateEmployeeChange: POST /api/employee-changes (HR)
func (h *Handler) CreateEmployeeChange(w http.ResponseWriter, r *http.Request) {
	var in changeInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	in.RoleName = strings.TrimSpace(in.RoleName)
	allowed, known := changeFields[in.Type]
	to := in.toMap()
	switch {
	case !known:
		writeError(w, http.StatusBadRequest, "jenis perubahan tidak dikenal")
		return
	case len(to) == 0:
		writeError(w, http.StatusBadRequest, "isi minimal satu data yang diubah")
		return
	case in.Reason == "" || len(in.Reason) > 300:
		writeError(w, http.StatusBadRequest, "alasan wajib diisi (maks 300 karakter)")
		return
	}
	if _, ok := parseDay(in.EffectiveDate); !ok {
		writeError(w, http.StatusBadRequest, "tanggal efektif tidak valid (YYYY-MM-DD)")
		return
	}
	for k := range to {
		okField := false
		for _, a := range allowed {
			if a == k {
				okField = true
			}
		}
		if !okField {
			writeError(w, http.StatusBadRequest, "field "+k+" tidak boleh diubah pada jenis perubahan ini")
			return
		}
	}
	if in.RoleName != "" && !models.ValidRole(models.NormalizeRole(in.RoleName)) {
		writeError(w, http.StatusBadRequest, "role tidak valid")
		return
	}
	e, err := h.employeeByID(r.Context(), in.EmployeeID)
	if err != nil {
		serverError(w, err)
		return
	}
	if e == nil || !e.active() {
		writeError(w, http.StatusBadRequest, "karyawan tidak ditemukan atau belum aktif")
		return
	}
	if in.RoleName != "" && e.str("userId") == "" {
		writeError(w, http.StatusBadRequest, "karyawan ini belum ditautkan ke akun login, role tidak bisa diubah")
		return
	}
	// validasi nilai
	if v, ok := to["departmentId"].(string); ok {
		if v == "" {
			writeError(w, http.StatusBadRequest, "pilih departemen tujuan")
			return
		}
		if _, err := h.FS.Collection(colDepartments).Doc(v).Get(r.Context()); err != nil {
			if isNotFound(err) {
				writeError(w, http.StatusBadRequest, "departemen tidak ditemukan")
				return
			}
			serverError(w, err)
			return
		}
	}
	if v, ok := to["supervisorId"].(string); ok && v != "" {
		if v == e.ID {
			writeError(w, http.StatusBadRequest, "atasan tidak boleh diri sendiri")
			return
		}
		if sup, err := h.employeeByID(r.Context(), v); err != nil {
			serverError(w, err)
			return
		} else if sup == nil {
			writeError(w, http.StatusBadRequest, "atasan tidak ditemukan")
			return
		}
	}
	if v, ok := to["position"].(string); ok && (v == "" || len(v) > 100) {
		writeError(w, http.StatusBadRequest, "jabatan wajib diisi (maks 100 karakter)")
		return
	}
	if v, ok := to["employmentStatus"].(string); ok && !empStatuses[v] {
		writeError(w, http.StatusBadRequest, "status kerja tidak valid")
		return
	}
	if v, ok := to["baseSalary"].(float64); ok && !validMoney(v) {
		writeError(w, http.StatusBadRequest, "gaji pokok harus angka >= 0")
		return
	}
	if v, ok := to["endDate"].(string); ok && v != "" {
		if _, okd := parseDay(v); !okd {
			writeError(w, http.StatusBadRequest, "tanggal berakhir tidak valid")
			return
		}
	}
	// nilai sebelum perubahan
	from := map[string]any{}
	for k := range to {
		if k == "baseSalary" {
			if sal, ok := e.D["salary"].(map[string]any); ok {
				from[k] = toFloat(sal["baseSalary"])
			} else {
				from[k] = float64(0)
			}
			continue
		}
		from[k] = e.str(k)
	}
	u := middleware.FromContext(r.Context())
	ref, _, err := h.FS.Collection(colEmpChanges).Add(r.Context(), map[string]any{
		"employeeId": e.ID, "employeeNo": e.str("employeeNo"), "employeeName": e.str("fullName"),
		"type": in.Type, "effectiveDate": in.EffectiveDate, "reason": in.Reason,
		"from": from, "to": to, "roleName": models.NormalizeRole(in.RoleName),
		"status": statusPending, "requestedBy": u.UID, "requestedByEmail": u.Email, "createdAt": time.Now(),
	})
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// ApproveEmployeeChange: POST /api/employee-changes/{id}/approve (manager / super_admin)
func (h *Handler) ApproveEmployeeChange(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	cref := h.FS.Collection(colEmpChanges).Doc(r.PathValue("id"))
	err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		csnap, err := tx.Get(cref)
		if err != nil {
			return err
		}
		c := csnap.Data()
		if strField(c, "status") != statusPending {
			return uerr(http.StatusConflict, "pengajuan sudah diproses")
		}
		if strField(c, "requestedBy") == u.UID && !u.IsSuperAdmin() {
			return uerr(http.StatusForbidden, "tidak dapat menyetujui pengajuan sendiri")
		}
		eref := h.FS.Collection(colEmployees).Doc(strField(c, "employeeId"))
		esnap, err := tx.Get(eref)
		if err != nil {
			return err
		}
		ed := esnap.Data()
		if strField(ed, "recordStatus") != "active" {
			return uerr(http.StatusConflict, "karyawan tidak aktif")
		}
		role := strField(c, "roleName")
		userID := strField(ed, "userId")
		if role != "" && userID != "" && !u.IsSuperAdmin() {
			return uerr(http.StatusForbidden, "perubahan role akun hanya dapat disetujui Super Admin")
		}
		to, _ := c["to"].(map[string]any)
		ups := []firestore.Update{{Path: "updatedAt", Value: time.Now()}}
		for k, v := range to {
			path := k
			if k == "baseSalary" {
				path = "salary.baseSalary"
			}
			ups = append(ups, firestore.Update{Path: path, Value: v})
		}
		if err := tx.Update(eref, ups); err != nil {
			return err
		}
		if role != "" && userID != "" {
			if err := tx.Update(h.FS.Collection("users").Doc(userID), []firestore.Update{
				{Path: "role_name", Value: role}, {Path: "role_id", Value: models.RoleIDs[role]},
			}); err != nil {
				return err
			}
		}
		title := changeTitles[strField(c, "type")]
		if err := tx.Create(h.FS.Collection(colEmpHistory).NewDoc(), map[string]any{
			"employeeId": strField(c, "employeeId"), "date": strField(c, "effectiveDate"), "type": strField(c, "type"),
			"title": title + ": " + strField(c, "reason"), "detail": map[string]any{"from": c["from"], "to": c["to"], "roleName": role},
			"by": u.UID, "byEmail": u.Email, "at": time.Now(),
		}); err != nil {
			return err
		}
		return tx.Update(cref, []firestore.Update{
			{Path: "status", Value: statusApproved}, {Path: "decidedBy", Value: u.UID},
			{Path: "decidedByEmail", Value: u.Email}, {Path: "decidedAt", Value: time.Now()},
		})
	})
	if writeTxError(w, err, "pengajuan tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, cref, http.StatusOK)
}

// RejectEmployeeChange: POST /api/employee-changes/{id}/reject {note}
func (h *Handler) RejectEmployeeChange(w http.ResponseWriter, r *http.Request) {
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
	u := middleware.FromContext(r.Context())
	cref := h.FS.Collection(colEmpChanges).Doc(r.PathValue("id"))
	err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(cref)
		if err != nil {
			return err
		}
		if strField(snap.Data(), "status") != statusPending {
			return uerr(http.StatusConflict, "pengajuan sudah diproses")
		}
		return tx.Update(cref, []firestore.Update{
			{Path: "status", Value: statusRejected}, {Path: "decisionNote", Value: note},
			{Path: "decidedBy", Value: u.UID}, {Path: "decidedByEmail", Value: u.Email}, {Path: "decidedAt", Value: time.Now()},
		})
	})
	if writeTxError(w, err, "pengajuan tidak ditemukan") {
		return
	}
	h.writeDoc(w, r, cref, http.StatusOK)
}
