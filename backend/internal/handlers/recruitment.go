package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/mail"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

// Recruitment & Onboarding.
//   Permintaan tenaga kerja: submitted -> validated (HR) -> approved (Manager/Super Admin) -> closed (terpenuhi)
//   Lowongan: draft -> published -> closed (dibuat dari permintaan yang sudah approved)
//   Kandidat: administrative -> test -> interview -> evaluation -> offer -> accepted -> hired
//             (tiap tahap dinilai lulus/tidak; tidak lulus = rejected; penawaran bisa ditolak = declined)
//   Perekrutan membuat data karyawan (draft, perlu verifikasi & persetujuan di Employee Database)
//   dan checklist onboarding.

const (
	colManpower    = "manpower_requests"
	colPostings    = "job_postings"
	colCandidates  = "candidates"
	colOnboardings = "onboardings"
)

var selectionStages = []string{"administrative", "test", "interview", "evaluation"}

var requiredCandidateDocs = []string{"KTP", "Ijazah", "CV", "Pas Foto", "Rekening Bank"}
var optionalCandidateDocs = []string{"NPWP", "BPJS Kesehatan", "BPJS Ketenagakerjaan", "Surat Keterangan Sehat", "SKCK"}

// mutateDoc: baca-ubah-tulis dokumen dalam satu transaksi. fn mengembalikan update, atau uerr(...).
func (h *Handler) mutateDoc(w http.ResponseWriter, r *http.Request, ref *firestore.DocumentRef, notFound string,
	fn func(d map[string]any) ([]firestore.Update, error)) bool {
	err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		ups, err := fn(snap.Data())
		if err != nil {
			return err
		}
		return tx.Update(ref, ups)
	})
	return !writeTxError(w, err, notFound)
}

func noteFromBody(w http.ResponseWriter, r *http.Request, required bool) (string, bool) {
	var req struct {
		Note string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	n := strings.TrimSpace(req.Note)
	if (required && n == "") || len(n) > 500 {
		writeError(w, http.StatusBadRequest, "catatan/alasan wajib diisi (maks 500 karakter)")
		return "", false
	}
	return n, true
}

/* ------------------------- permintaan tenaga kerja ------------------------- */

type mprInput struct {
	DepartmentID   string  `json:"departmentId"`
	Position       string  `json:"position"`
	Headcount      int     `json:"headcount"`
	EmploymentType string  `json:"employmentType"`
	Reason         string  `json:"reason"` // new | replacement | expansion
	Requirements   string  `json:"requirements"`
	Justification  string  `json:"justification"`
	TargetDate     string  `json:"targetDate"`
	SalaryMin      float64 `json:"salaryMin"`
	SalaryMax      float64 `json:"salaryMax"`
}

// ListManpowerRequests: GET /api/manpower-requests — HR/manager: semua; lainnya: miliknya.
func (h *Handler) ListManpowerRequests(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	var it *firestore.DocumentIterator
	if isHR(u) || u.IsManager() {
		it = h.FS.Collection(colManpower).Documents(r.Context())
	} else {
		it = h.FS.Collection(colManpower).Where("requestedBy", "==", u.UID).Documents(r.Context())
	}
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
		ti, _ := out[i]["createdAt"].(time.Time)
		tj, _ := out[j]["createdAt"].(time.Time)
		return ti.After(tj)
	})
	writeJSON(w, http.StatusOK, out)
}

// CreateManpowerRequest: POST /api/manpower-requests — departemen mengajukan kebutuhan tenaga kerja.
func (h *Handler) CreateManpowerRequest(w http.ResponseWriter, r *http.Request) {
	var in mprInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Position, in.Requirements, in.Justification = strings.TrimSpace(in.Position), strings.TrimSpace(in.Requirements), strings.TrimSpace(in.Justification)
	if in.EmploymentType == "" {
		in.EmploymentType = "permanent"
	}
	switch {
	case in.DepartmentID == "":
		writeError(w, http.StatusBadRequest, "departemen wajib dipilih")
		return
	case in.Position == "" || len(in.Position) > 100:
		writeError(w, http.StatusBadRequest, "posisi wajib diisi (maks 100 karakter)")
		return
	case in.Headcount < 1 || in.Headcount > 50:
		writeError(w, http.StatusBadRequest, "jumlah kebutuhan 1-50 orang")
		return
	case !empStatuses[in.EmploymentType]:
		writeError(w, http.StatusBadRequest, "jenis ikatan kerja tidak valid")
		return
	case in.Reason != "new" && in.Reason != "replacement" && in.Reason != "expansion":
		writeError(w, http.StatusBadRequest, "alasan harus new, replacement, atau expansion")
		return
	case in.Justification == "" || len(in.Justification) > 1000 || len(in.Requirements) > 2000:
		writeError(w, http.StatusBadRequest, "justifikasi wajib diisi (maks 1000), kualifikasi maks 2000 karakter")
		return
	case !validMoney(in.SalaryMin) || !validMoney(in.SalaryMax) || (in.SalaryMax > 0 && in.SalaryMax < in.SalaryMin):
		writeError(w, http.StatusBadRequest, "rentang gaji tidak valid")
		return
	}
	if in.TargetDate != "" {
		if _, ok := parseDay(in.TargetDate); !ok {
			writeError(w, http.StatusBadRequest, "target tanggal tidak valid (YYYY-MM-DD)")
			return
		}
	}
	dep, err := h.FS.Collection(colDepartments).Doc(in.DepartmentID).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusBadRequest, "departemen tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	period := time.Now().In(wib).Format("200601")
	seq, err := h.nextSeq(r.Context(), "mpr_"+period)
	if err != nil {
		serverError(w, err)
		return
	}
	ref, _, err := h.FS.Collection(colManpower).Add(r.Context(), map[string]any{
		"requestNo": fmt.Sprintf("MPR-%s-%04d", period, seq), "departmentId": in.DepartmentID, "departmentName": strField(dep.Data(), "name"),
		"position": in.Position, "headcount": int64(in.Headcount), "employmentType": in.EmploymentType, "reason": in.Reason,
		"requirements": in.Requirements, "justification": in.Justification, "targetDate": in.TargetDate,
		"salaryMin": round2(in.SalaryMin), "salaryMax": round2(in.SalaryMax), "filled": int64(0),
		"status": "submitted", "requestedBy": u.UID, "requestedByName": name, "requestedByEmail": u.Email,
		"createdAt": time.Now(), "updatedAt": time.Now(),
	})
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// ValidateManpowerRequest: POST /api/manpower-requests/{id}/validate {headcount?, note} (HR)
func (h *Handler) ValidateManpowerRequest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Headcount int    `json:"headcount"`
		Note      string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Headcount < 0 || req.Headcount > 50 || len(req.Note) > 500 {
		writeError(w, http.StatusBadRequest, "jumlah 1-50 (kosongkan untuk tidak mengubah), catatan maks 500")
		return
	}
	u := middleware.FromContext(r.Context())
	ref := h.FS.Collection(colManpower).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "permintaan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") != "submitted" {
			return nil, uerr(http.StatusConflict, "permintaan tidak sedang menunggu validasi HR")
		}
		ups := []firestore.Update{{Path: "status", Value: "validated"}, {Path: "hrNote", Value: strings.TrimSpace(req.Note)},
			{Path: "validatedBy", Value: u.Email}, {Path: "validatedAt", Value: time.Now()}, {Path: "updatedAt", Value: time.Now()}}
		if req.Headcount > 0 {
			ups = append(ups, firestore.Update{Path: "headcount", Value: int64(req.Headcount)})
		}
		return ups, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ApproveManpowerRequest: POST /api/manpower-requests/{id}/approve (manager / super_admin) — persetujuan pembukaan posisi.
func (h *Handler) ApproveManpowerRequest(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	ref := h.FS.Collection(colManpower).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "permintaan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") != "validated" {
			return nil, uerr(http.StatusConflict, "permintaan belum divalidasi HR")
		}
		if strField(d, "requestedBy") == u.UID && !u.IsSuperAdmin() {
			return nil, uerr(http.StatusForbidden, "tidak dapat menyetujui permintaan sendiri")
		}
		return []firestore.Update{{Path: "status", Value: "approved"}, {Path: "approvedBy", Value: u.Email},
			{Path: "approvedAt", Value: time.Now()}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// RejectManpowerRequest: POST /api/manpower-requests/{id}/reject {note} — HR (saat submitted) atau approver (saat validated).
func (h *Handler) RejectManpowerRequest(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	ref := h.FS.Collection(colManpower).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "permintaan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		switch strField(d, "status") {
		case "submitted":
			if !isHR(u) {
				return nil, uerr(http.StatusForbidden, "penolakan tahap validasi dilakukan HR")
			}
		case "validated":
			if !isApprover(u) {
				return nil, uerr(http.StatusForbidden, "penolakan tahap persetujuan dilakukan Manager/Super Admin")
			}
		default:
			return nil, uerr(http.StatusConflict, "permintaan sudah diproses")
		}
		return []firestore.Update{{Path: "status", Value: "rejected"}, {Path: "rejectionNote", Value: note},
			{Path: "rejectedBy", Value: u.Email}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CancelManpowerRequest: POST /api/manpower-requests/{id}/cancel — pemohon, selama belum disetujui.
func (h *Handler) CancelManpowerRequest(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	ref := h.FS.Collection(colManpower).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "permintaan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "requestedBy") != u.UID {
			return nil, uerr(http.StatusForbidden, "hanya pemohon yang dapat membatalkan")
		}
		if st := strField(d, "status"); st != "submitted" && st != "validated" {
			return nil, uerr(http.StatusConflict, "permintaan sudah diproses")
		}
		return []firestore.Update{{Path: "status", Value: "cancelled"}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* -------------------------------- lowongan -------------------------------- */

type postingInput struct {
	RequestID      string `json:"requestId"`
	Title          string `json:"title"`
	Location       string `json:"location"`
	EmploymentType string `json:"employmentType"`
	Description    string `json:"description"`
	Requirements   string `json:"requirements"`
	OpenDate       string `json:"openDate"`
	CloseDate      string `json:"closeDate"`
}

func (in *postingInput) validate() string {
	in.Title, in.Location, in.Description, in.Requirements = strings.TrimSpace(in.Title), strings.TrimSpace(in.Location),
		strings.TrimSpace(in.Description), strings.TrimSpace(in.Requirements)
	if in.EmploymentType == "" {
		in.EmploymentType = "permanent"
	}
	switch {
	case in.Title == "" || len(in.Title) > 150:
		return "judul lowongan wajib diisi (maks 150 karakter)"
	case len(in.Location) > 100 || len(in.Description) > 4000 || len(in.Requirements) > 3000:
		return "lokasi maks 100, deskripsi maks 4000, kualifikasi maks 3000 karakter"
	case !empStatuses[in.EmploymentType]:
		return "jenis ikatan kerja tidak valid"
	}
	od, ok1 := parseDay(in.OpenDate)
	if in.OpenDate != "" && !ok1 {
		return "tanggal buka tidak valid"
	}
	if in.CloseDate != "" {
		cd, ok := parseDay(in.CloseDate)
		if !ok || (ok1 && cd.Before(od)) {
			return "tanggal tutup tidak valid atau sebelum tanggal buka"
		}
	}
	return ""
}

// ListPostings: GET /api/job-postings — HR/manager: semua; lainnya: yang published.
func (h *Handler) ListPostings(w http.ResponseWriter, r *http.Request) {
	u := middleware.FromContext(r.Context())
	all, err := h.listDocs(r.Context(), colPostings)
	if err != nil {
		serverError(w, err)
		return
	}
	out := all[:0]
	for _, p := range all {
		if isHR(u) || u.IsManager() || strField(p, "status") == "published" {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ti, _ := out[i]["createdAt"].(time.Time)
		tj, _ := out[j]["createdAt"].(time.Time)
		return ti.After(tj)
	})
	writeJSON(w, http.StatusOK, out)
}

// CreatePosting: POST /api/job-postings (HR) — hanya dari permintaan yang sudah disetujui.
func (h *Handler) CreatePosting(w http.ResponseWriter, r *http.Request) {
	var in postingInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	mp, err := h.FS.Collection(colManpower).Doc(in.RequestID).Get(r.Context())
	if err != nil {
		if isNotFound(err) || in.RequestID == "" {
			writeError(w, http.StatusBadRequest, "pilih permintaan tenaga kerja yang sudah disetujui")
			return
		}
		serverError(w, err)
		return
	}
	md := mp.Data()
	if strField(md, "status") != "approved" {
		writeError(w, http.StatusBadRequest, "lowongan hanya dapat dibuat dari permintaan yang sudah disetujui")
		return
	}
	it := h.FS.Collection(colPostings).Where("requestId", "==", in.RequestID).Documents(r.Context())
	for {
		s, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			it.Stop()
			serverError(w, err)
			return
		}
		if strField(s.Data(), "status") != "closed" {
			it.Stop()
			writeError(w, http.StatusConflict, "sudah ada lowongan aktif untuk permintaan ini")
			return
		}
	}
	it.Stop()
	seq, err := h.nextSeq(r.Context(), "job_postings")
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	ref, _, err := h.FS.Collection(colPostings).Add(r.Context(), map[string]any{
		"postingNo": fmt.Sprintf("JOB-%04d", seq), "requestId": in.RequestID, "requestNo": strField(md, "requestNo"),
		"departmentId": strField(md, "departmentId"), "departmentName": strField(md, "departmentName"), "position": strField(md, "position"),
		"headcount": toInt(md["headcount"]), "title": in.Title, "location": in.Location, "employmentType": in.EmploymentType,
		"description": in.Description, "requirements": in.Requirements, "openDate": in.OpenDate, "closeDate": in.CloseDate,
		"status": "draft", "createdBy": u.UID, "createdAt": time.Now(), "updatedAt": time.Now(),
	})
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdatePosting: PUT /api/job-postings/{id} (HR)
func (h *Handler) UpdatePosting(w http.ResponseWriter, r *http.Request) {
	var in postingInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref := h.FS.Collection(colPostings).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "lowongan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") == "closed" {
			return nil, uerr(http.StatusConflict, "lowongan yang ditutup tidak dapat diubah")
		}
		return []firestore.Update{{Path: "title", Value: in.Title}, {Path: "location", Value: in.Location},
			{Path: "employmentType", Value: in.EmploymentType}, {Path: "description", Value: in.Description},
			{Path: "requirements", Value: in.Requirements}, {Path: "openDate", Value: in.OpenDate},
			{Path: "closeDate", Value: in.CloseDate}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// PublishPosting / ClosePosting (HR)
func (h *Handler) PublishPosting(w http.ResponseWriter, r *http.Request) {
	ref := h.FS.Collection(colPostings).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "lowongan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") != "draft" {
			return nil, uerr(http.StatusConflict, "hanya lowongan draft yang bisa dipublikasikan")
		}
		ups := []firestore.Update{{Path: "status", Value: "published"}, {Path: "publishedAt", Value: time.Now()}, {Path: "updatedAt", Value: time.Now()}}
		if strField(d, "openDate") == "" {
			ups = append(ups, firestore.Update{Path: "openDate", Value: ymd(todayWIB())})
		}
		return ups, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

func (h *Handler) ClosePosting(w http.ResponseWriter, r *http.Request) {
	ref := h.FS.Collection(colPostings).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "lowongan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") == "closed" {
			return nil, uerr(http.StatusConflict, "lowongan sudah ditutup")
		}
		return []firestore.Update{{Path: "status", Value: "closed"}, {Path: "closedAt", Value: time.Now()}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* -------------------------------- kandidat -------------------------------- */

func defaultCandidateDocs() []map[string]any {
	out := []map[string]any{}
	for _, t := range requiredCandidateDocs {
		out = append(out, map[string]any{"type": t, "required": true, "received": false, "note": ""})
	}
	for _, t := range optionalCandidateDocs {
		out = append(out, map[string]any{"type": t, "required": false, "received": false, "note": ""})
	}
	return out
}

// ListCandidates: GET /api/candidates?postingId= (HR / manager)
func (h *Handler) ListCandidates(w http.ResponseWriter, r *http.Request) {
	var it *firestore.DocumentIterator
	if p := r.URL.Query().Get("postingId"); p != "" {
		it = h.FS.Collection(colCandidates).Where("postingId", "==", p).Documents(r.Context())
	} else {
		it = h.FS.Collection(colCandidates).Documents(r.Context())
	}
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
	sort.SliceStable(out, func(i, j int) bool { return strField(out[i], "candidateNo") < strField(out[j], "candidateNo") })
	writeJSON(w, http.StatusOK, out)
}

// RegisterCandidate: POST /api/candidates (HR) — meregistrasi kandidat pada lowongan yang dipublikasikan.
func (h *Handler) RegisterCandidate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PostingID      string  `json:"postingId"`
		Name           string  `json:"name"`
		Email          string  `json:"email"`
		Phone          string  `json:"phone"`
		Source         string  `json:"source"`
		ResumeURL      string  `json:"resumeUrl"`
		ExpectedSalary float64 `json:"expectedSalary"`
		Notes          string  `json:"notes"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Name, in.Email, in.Phone = strings.TrimSpace(in.Name), strings.ToLower(strings.TrimSpace(in.Email)), strings.TrimSpace(in.Phone)
	in.Source, in.ResumeURL, in.Notes = strings.TrimSpace(in.Source), strings.TrimSpace(in.ResumeURL), strings.TrimSpace(in.Notes)
	switch {
	case in.Name == "" || len(in.Name) > 150:
		writeError(w, http.StatusBadRequest, "nama kandidat wajib diisi (maks 150 karakter)")
		return
	case len(in.Phone) > 50 || len(in.Source) > 60 || len(in.ResumeURL) > 300 || len(in.Notes) > 1000 || !validMoney(in.ExpectedSalary):
		writeError(w, http.StatusBadRequest, "ada isian yang terlalu panjang atau tidak valid")
		return
	}
	if in.Email != "" {
		if _, err := mail.ParseAddress(in.Email); err != nil {
			writeError(w, http.StatusBadRequest, "format email tidak valid")
			return
		}
	}
	ps, err := h.FS.Collection(colPostings).Doc(in.PostingID).Get(r.Context())
	if err != nil {
		if isNotFound(err) || in.PostingID == "" {
			writeError(w, http.StatusBadRequest, "lowongan tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	pd := ps.Data()
	if strField(pd, "status") != "published" {
		writeError(w, http.StatusBadRequest, "kandidat hanya dapat didaftarkan pada lowongan yang dipublikasikan")
		return
	}
	// cegah duplikasi kandidat (email sama) pada lowongan yang sama
	if in.Email != "" {
		it := h.FS.Collection(colCandidates).Where("postingId", "==", in.PostingID).Where("email", "==", in.Email).Limit(1).Documents(r.Context())
		_, err := it.Next()
		it.Stop()
		if err == nil {
			writeError(w, http.StatusConflict, "kandidat dengan email ini sudah terdaftar pada lowongan tersebut")
			return
		} else if err != iterator.Done {
			serverError(w, err)
			return
		}
	}
	seq, err := h.nextSeq(r.Context(), "candidates")
	if err != nil {
		serverError(w, err)
		return
	}
	u := middleware.FromContext(r.Context())
	ref, _, err := h.FS.Collection(colCandidates).Add(r.Context(), map[string]any{
		"candidateNo": fmt.Sprintf("CND-%04d", seq), "postingId": in.PostingID, "postingTitle": strField(pd, "title"),
		"requestId": strField(pd, "requestId"), "departmentId": strField(pd, "departmentId"), "position": strField(pd, "position"),
		"name": in.Name, "email": in.Email, "phone": in.Phone, "source": in.Source, "resumeUrl": in.ResumeURL,
		"expectedSalary": round2(in.ExpectedSalary), "notes": in.Notes,
		"stage": "administrative", "status": "active", "stages": []map[string]any{}, "offer": nil,
		"documents": defaultCandidateDocs(), "registeredBy": u.UID, "createdAt": time.Now(), "updatedAt": time.Now(),
	})
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

func nextStage(cur string) string {
	for i, s := range selectionStages {
		if s == cur {
			if i+1 < len(selectionStages) {
				return selectionStages[i+1]
			}
			return "offer"
		}
	}
	return ""
}

// AdvanceCandidate: POST /api/candidates/{id}/advance {result, score, notes} (HR)
// Mencatat hasil tahap berjalan. pass -> tahap berikut; fail -> kandidat ditolak.
func (h *Handler) AdvanceCandidate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Result string  `json:"result"`
		Score  float64 `json:"score"`
		Notes  string  `json:"notes"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Notes = strings.TrimSpace(in.Notes)
	if (in.Result != "pass" && in.Result != "fail") || badNumber(in.Score) || in.Score < 0 || in.Score > 100 || len(in.Notes) > 1000 {
		writeError(w, http.StatusBadRequest, "hasil harus pass/fail, nilai 0-100, catatan maks 1000 karakter")
		return
	}
	u := middleware.FromContext(r.Context())
	ref := h.FS.Collection(colCandidates).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "kandidat tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		stage := strField(d, "stage")
		if strField(d, "status") != "active" || nextStage(stage) == "" {
			return nil, uerr(http.StatusConflict, "kandidat tidak sedang dalam tahap seleksi")
		}
		hist := lineList(d["stages"])
		hist = append(hist, map[string]any{"stage": stage, "result": in.Result, "score": in.Score, "notes": in.Notes, "by": u.Email, "at": time.Now()})
		ups := []firestore.Update{{Path: "stages", Value: hist}, {Path: "updatedAt", Value: time.Now()}}
		if in.Result == "pass" {
			ups = append(ups, firestore.Update{Path: "stage", Value: nextStage(stage)})
		} else {
			ups = append(ups, firestore.Update{Path: "status", Value: "rejected"}, firestore.Update{Path: "rejectionReason", Value: "Tidak lulus tahap " + stage})
		}
		return ups, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// RejectCandidate: POST /api/candidates/{id}/reject {note} (HR) — menolak/menarik kandidat di tahap manapun.
func (h *Handler) RejectCandidate(w http.ResponseWriter, r *http.Request) {
	note, ok := noteFromBody(w, r, true)
	if !ok {
		return
	}
	ref := h.FS.Collection(colCandidates).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "kandidat tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") != "active" {
			return nil, uerr(http.StatusConflict, "kandidat sudah tidak aktif")
		}
		return []firestore.Update{{Path: "status", Value: "rejected"}, {Path: "rejectionReason", Value: note}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// OfferCandidate: POST /api/candidates/{id}/offer {position, salary, startDate, notes} (HR)
func (h *Handler) OfferCandidate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Position  string  `json:"position"`
		Salary    float64 `json:"salary"`
		StartDate string  `json:"startDate"`
		Notes     string  `json:"notes"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Position, in.Notes = strings.TrimSpace(in.Position), strings.TrimSpace(in.Notes)
	if _, ok := parseDay(in.StartDate); !ok || in.Position == "" || len(in.Position) > 100 || !validMoney(in.Salary) || in.Salary <= 0 || len(in.Notes) > 1000 {
		writeError(w, http.StatusBadRequest, "posisi, gaji (> 0), dan tanggal mulai kerja (YYYY-MM-DD) wajib diisi")
		return
	}
	u := middleware.FromContext(r.Context())
	ref := h.FS.Collection(colCandidates).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "kandidat tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") != "active" || strField(d, "stage") != "offer" {
			return nil, uerr(http.StatusConflict, "penawaran hanya untuk kandidat yang lulus seluruh tahap seleksi")
		}
		return []firestore.Update{{Path: "offer", Value: map[string]any{
			"position": in.Position, "salary": round2(in.Salary), "startDate": in.StartDate, "notes": in.Notes,
			"status": "sent", "offeredBy": u.Email, "offeredAt": time.Now(),
		}}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// OfferResponse: POST /api/candidates/{id}/offer-response {accepted, note} (HR mencatat jawaban kandidat)
func (h *Handler) OfferResponse(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Accepted bool   `json:"accepted"`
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
	ref := h.FS.Collection(colCandidates).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "kandidat tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		offer, _ := d["offer"].(map[string]any)
		if strField(d, "status") != "active" || strField(offer, "status") != "sent" {
			return nil, uerr(http.StatusConflict, "belum ada penawaran yang menunggu jawaban")
		}
		offer["status"], offer["respondedAt"], offer["responseNote"] = "declined", time.Now(), in.Note
		ups := []firestore.Update{{Path: "offer", Value: offer}, {Path: "updatedAt", Value: time.Now()}}
		if in.Accepted {
			offer["status"] = "accepted"
			ups = append(ups, firestore.Update{Path: "stage", Value: "accepted"})
		} else {
			ups = append(ups, firestore.Update{Path: "status", Value: "declined"}, firestore.Update{Path: "rejectionReason", Value: "Penawaran ditolak kandidat"})
		}
		return ups, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CandidateDocuments: PUT /api/candidates/{id}/documents {documents:[{type, received, note}]} (HR)
func (h *Handler) CandidateDocuments(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Documents []struct {
			Type     string `json:"type"`
			Required bool   `json:"required"`
			Received bool   `json:"received"`
			Note     string `json:"note"`
		} `json:"documents"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(in.Documents) == 0 || len(in.Documents) > 30 {
		writeError(w, http.StatusBadRequest, "daftar dokumen 1-30 item")
		return
	}
	docs := make([]map[string]any, 0, len(in.Documents))
	for _, d := range in.Documents {
		t, n := strings.TrimSpace(d.Type), strings.TrimSpace(d.Note)
		if t == "" || len(t) > 60 || len(n) > 200 {
			writeError(w, http.StatusBadRequest, "jenis dokumen wajib diisi (maks 60), catatan maks 200")
			return
		}
		req := d.Required
		for _, rt := range requiredCandidateDocs { // dokumen wajib standar tidak bisa dijadikan opsional
			if rt == t {
				req = true
			}
		}
		docs = append(docs, map[string]any{"type": t, "required": req, "received": d.Received, "note": n})
	}
	ref := h.FS.Collection(colCandidates).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "kandidat tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		return []firestore.Update{{Path: "documents", Value: docs}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ------------------------- perekrutan & onboarding ------------------------- */

type taskTpl struct {
	Category, Title, Owner string
	Offset                 int
}

var onboardingTemplate = []taskTpl{
	{"Administrasi", "Penandatanganan kontrak kerja", "HR", 0},
	{"Administrasi", "Pendaftaran rekening gaji & BPJS", "HR", 3},
	{"Orientasi", "Orientasi perusahaan, budaya & kebijakan", "HR", 0},
	{"Orientasi", "Perkenalan dengan tim dan atasan", "Atasan", 0},
	{"Orientasi", "Penjelasan uraian tugas & target awal", "Atasan", 1},
	{"Pelatihan", "Pelatihan K3 & tata tertib", "HR", 7},
	{"Pelatihan", "Pelatihan penggunaan sistem ERP", "IT", 7},
	{"Pelatihan", "Pelatihan teknis sesuai posisi", "Atasan", 14},
	{"Akses", "Pembuatan email & akun sistem", "IT", 0},
	{"Akses", "Pemberian akses/role di ERP", "IT", 0},
	{"Akses", "Penyerahan ID card & akses gedung", "GA", 0},
	{"Akses", "Penyerahan perangkat kerja", "IT", 0},
	{"Evaluasi", "Evaluasi akhir masa orientasi", "Atasan", 30},
}

func progressOf(tasks []map[string]any) int {
	if len(tasks) == 0 {
		return 0
	}
	done := 0
	for _, t := range tasks {
		if t["done"] == true {
			done++
		}
	}
	return done * 100 / len(tasks)
}

// HireCandidate: POST /api/candidates/{id}/hire (HR) — kandidat yang menerima penawaran & dokumen wajib lengkap
// dijadikan data karyawan (draft) + checklist onboarding.
func (h *Handler) HireCandidate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DepartmentID     string  `json:"departmentId"`
		Position         string  `json:"position"`
		EmploymentStatus string  `json:"employmentStatus"`
		JoinDate         string  `json:"joinDate"`
		BaseSalary       float64 `json:"baseSalary"`
		SupervisorID     string  `json:"supervisorId"`
		MaritalStatus    string  `json:"maritalStatus"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := middleware.FromContext(r.Context())
	cref := h.FS.Collection(colCandidates).Doc(r.PathValue("id"))
	cs, err := cref.Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "kandidat tidak ditemukan")
			return
		}
		serverError(w, err)
		return
	}
	c := cs.Data()
	offer, _ := c["offer"].(map[string]any)
	if strField(c, "status") != "active" || strField(c, "stage") != "accepted" {
		writeError(w, http.StatusConflict, "kandidat belum menerima penawaran")
		return
	}
	for _, d := range lineList(c["documents"]) {
		if d["required"] == true && d["received"] != true {
			writeError(w, http.StatusBadRequest, "dokumen wajib belum lengkap: "+strField(d, "type"))
			return
		}
	}
	if in.Position == "" {
		in.Position = strField(offer, "position")
	}
	if in.JoinDate == "" {
		in.JoinDate = strField(offer, "startDate")
	}
	if in.DepartmentID == "" {
		in.DepartmentID = strField(c, "departmentId")
	}
	if in.BaseSalary == 0 {
		in.BaseSalary = toFloat(offer["salary"])
	}
	// susun data karyawan lewat validasi yang sama dengan form karyawan
	var ei empInput
	ei.FullName, ei.Email, ei.Phone = strField(c, "name"), strField(c, "email"), strField(c, "phone")
	ei.DepartmentID, ei.Position, ei.EmploymentStatus, ei.JoinDate = in.DepartmentID, in.Position, in.EmploymentStatus, in.JoinDate
	ei.SupervisorID, ei.MaritalStatus = in.SupervisorID, in.MaritalStatus
	ei.Salary.BaseSalary = in.BaseSalary
	msg, err := h.validateEmployee(r.Context(), &ei, "")
	if err != nil {
		serverError(w, err)
		return
	}
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// klaim kandidat agar tidak direkrut ganda
	claimed := h.mutateDoc(w, r, cref, "kandidat tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") != "active" || strField(d, "stage") != "accepted" {
			return nil, uerr(http.StatusConflict, "kandidat sudah diproses")
		}
		return []firestore.Update{{Path: "status", Value: "hiring"}}, nil
	})
	if !claimed {
		return
	}
	revert := func() {
		_, _ = cref.Update(r.Context(), []firestore.Update{{Path: "status", Value: "active"}})
	}
	docs := []map[string]any{}
	for _, d := range lineList(c["documents"]) {
		if d["received"] == true {
			docs = append(docs, map[string]any{"type": strField(d, "type"), "note": strField(d, "note"), "verified": false})
		}
	}
	data := ei.toMap()
	data["documents"] = docs
	data["recordStatus"] = "draft"
	data["candidateId"] = cs.Ref.ID
	empID, empNo, err := h.insertEmployee(r.Context(), data, u, "Direkrut dari kandidat "+strField(c, "candidateNo"))
	if err != nil {
		revert()
		serverError(w, err)
		return
	}
	start, _ := parseDay(ei.JoinDate)
	tasks := make([]map[string]any, 0, len(onboardingTemplate))
	for i, t := range onboardingTemplate {
		tasks = append(tasks, map[string]any{
			"id": fmt.Sprintf("t%d", i+1), "category": t.Category, "title": t.Title, "owner": t.Owner,
			"dueDate": ymd(start.AddDate(0, 0, t.Offset)), "done": false, "doneBy": "", "note": "",
		})
	}
	oref, _, err := h.FS.Collection(colOnboardings).Add(r.Context(), map[string]any{
		"employeeId": empID, "employeeNo": empNo, "employeeName": strField(c, "name"), "position": ei.Position,
		"departmentId": ei.DepartmentID, "candidateId": cs.Ref.ID, "startDate": ei.JoinDate, "tasks": tasks,
		"progress": int64(0), "status": "in_progress", "createdAt": time.Now(), "updatedAt": time.Now(),
	})
	if err != nil {
		serverError(w, err)
		return
	}
	if _, err := cref.Update(r.Context(), []firestore.Update{
		{Path: "status", Value: "hired"}, {Path: "stage", Value: "hired"}, {Path: "employeeId", Value: empID},
		{Path: "onboardingId", Value: oref.ID}, {Path: "onboardingStatus", Value: "in_progress"}, {Path: "hiredAt", Value: time.Now()},
		{Path: "updatedAt", Value: time.Now()},
	}); err != nil {
		serverError(w, err)
		return
	}
	// perbarui jumlah terpenuhi pada permintaan tenaga kerja
	if rid := strField(c, "requestId"); rid != "" {
		mref := h.FS.Collection(colManpower).Doc(rid)
		_ = h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
			ms, err := tx.Get(mref)
			if err != nil {
				return err
			}
			md := ms.Data()
			filled := toInt(md["filled"]) + 1
			ups := []firestore.Update{{Path: "filled", Value: filled}, {Path: "updatedAt", Value: time.Now()}}
			if filled >= toInt(md["headcount"]) {
				ups = append(ups, firestore.Update{Path: "status", Value: "closed"})
			}
			return tx.Update(mref, ups)
		})
	}
	h.writeDoc(w, r, cref, http.StatusOK)
}

// ListOnboardings: GET /api/onboardings (HR / manager)
func (h *Handler) ListOnboardings(w http.ResponseWriter, r *http.Request) {
	out, err := h.listDocs(r.Context(), colOnboardings)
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

// UpdateOnboardingTask: POST /api/onboardings/{id}/tasks/{taskId} {done, note} (HR / manager)
func (h *Handler) UpdateOnboardingTask(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Done bool   `json:"done"`
		Note string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 300 {
		writeError(w, http.StatusBadRequest, "catatan maksimal 300 karakter")
		return
	}
	u := middleware.FromContext(r.Context())
	taskID := r.PathValue("taskId")
	ref := h.FS.Collection(colOnboardings).Doc(r.PathValue("id"))
	var candidateID, status string
	if !h.mutateDoc(w, r, ref, "onboarding tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		tasks := lineList(d["tasks"])
		found := false
		for _, t := range tasks {
			if strField(t, "id") == taskID {
				found = true
				t["done"], t["note"] = in.Done, in.Note
				if in.Done {
					t["doneBy"], t["doneAt"] = u.Email, time.Now()
				} else {
					t["doneBy"], t["doneAt"] = "", nil
				}
			}
		}
		if !found {
			return nil, uerr(http.StatusNotFound, "tugas tidak ditemukan")
		}
		prog := progressOf(tasks)
		status = "in_progress"
		ups := []firestore.Update{{Path: "tasks", Value: tasks}, {Path: "progress", Value: int64(prog)}, {Path: "updatedAt", Value: time.Now()}}
		if prog == 100 {
			status = "completed"
			ups = append(ups, firestore.Update{Path: "completedAt", Value: time.Now()})
		} else {
			ups = append(ups, firestore.Update{Path: "completedAt", Value: firestore.Delete})
		}
		ups = append(ups, firestore.Update{Path: "status", Value: status})
		candidateID = strField(d, "candidateId")
		return ups, nil
	}) {
		return
	}
	if candidateID != "" { // status kandidat ikut diperbarui
		_, _ = h.FS.Collection(colCandidates).Doc(candidateID).Update(r.Context(), []firestore.Update{{Path: "onboardingStatus", Value: status}})
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// AddOnboardingTask: POST /api/onboardings/{id}/tasks {title, category, owner, dueDate} (HR)
func (h *Handler) AddOnboardingTask(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title    string `json:"title"`
		Category string `json:"category"`
		Owner    string `json:"owner"`
		DueDate  string `json:"dueDate"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Title, in.Category, in.Owner = strings.TrimSpace(in.Title), strings.TrimSpace(in.Category), strings.TrimSpace(in.Owner)
	if _, ok := parseDay(in.DueDate); in.Title == "" || len(in.Title) > 150 || len(in.Category) > 40 || len(in.Owner) > 40 || !ok {
		writeError(w, http.StatusBadRequest, "judul wajib diisi dan tenggat harus berformat YYYY-MM-DD")
		return
	}
	if in.Category == "" {
		in.Category = "Lainnya"
	}
	if in.Owner == "" {
		in.Owner = "HR"
	}
	ref := h.FS.Collection(colOnboardings).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "onboarding tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		tasks := lineList(d["tasks"])
		tasks = append(tasks, map[string]any{"id": fmt.Sprintf("t%d", time.Now().UnixNano()), "category": in.Category, "title": in.Title,
			"owner": in.Owner, "dueDate": in.DueDate, "done": false, "doneBy": "", "note": ""})
		return []firestore.Update{{Path: "tasks", Value: tasks}, {Path: "progress", Value: int64(progressOf(tasks))},
			{Path: "status", Value: "in_progress"}, {Path: "completedAt", Value: firestore.Delete}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}
