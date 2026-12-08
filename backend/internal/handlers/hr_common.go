package handlers

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"erp-backend/internal/middleware"
)

// Helper bersama untuk pengajuan Kas Bon & Cuti:
//   status: pending -> approved | rejected (oleh Manager) | cancelled (oleh pemohon)

const (
	statusPending   = "pending"
	statusApproved  = "approved"
	statusRejected  = "rejected"
	statusCancelled = "cancelled"
)

// WIB tanpa bergantung pada tzdata di server/container.
var wib = time.FixedZone("WIB", 7*60*60)

// todayWIB mengembalikan tanggal hari ini (WIB) pada 00:00 UTC agar bisa dibandingkan dengan time.Parse.
func todayWIB() time.Time {
	n := time.Now().In(wib)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

// userError: error yang aman ditampilkan ke klien beserta status HTTP-nya.
type userError struct {
	code int
	msg  string
}

func (e *userError) Error() string { return e.msg }

func uerr(code int, msg string) error { return &userError{code: code, msg: msg} }

// writeTxError menerjemahkan error dari transaksi. Mengembalikan true bila sudah menulis respons.
func writeTxError(w http.ResponseWriter, err error, notFoundMsg string) bool {
	if err == nil {
		return false
	}
	var ue *userError
	switch {
	case errors.As(err, &ue):
		writeError(w, ue.code, ue.msg)
	case isNotFound(err):
		writeError(w, http.StatusNotFound, notFoundMsg)
	case status.Code(err) == codes.FailedPrecondition || status.Code(err) == codes.Aborted:
		writeError(w, http.StatusConflict, "data baru saja berubah, muat ulang lalu coba lagi")
	case status.Code(err) == codes.AlreadyExists:
		writeError(w, http.StatusConflict, "data sudah ada")
	default:
		serverError(w, err)
	}
	return true
}

func canViewAllRequests(u *middleware.User) bool { return u.IsManager() || u.IsAdmin() }

// userIdentity mengambil nama tampilan pemanggil dari koleksi users.
func (h *Handler) userIdentity(ctx context.Context, u *middleware.User) (name, email string) {
	email = u.Email
	if snap, err := h.FS.Collection("users").Doc(u.UID).Get(ctx); err == nil {
		name = strField(snap.Data(), "name")
	}
	if strings.TrimSpace(name) == "" {
		name = strings.Split(email, "@")[0]
	}
	return name, email
}

// listRequests: Manager/admin melihat semua; karyawan hanya miliknya sendiri.
// (Tanpa OrderBy pada query per-user agar tidak butuh composite index; diurutkan di memori.)
func (h *Handler) listRequests(w http.ResponseWriter, r *http.Request, colName string) {
	u := middleware.FromContext(r.Context())
	col := h.FS.Collection(colName)
	var it *firestore.DocumentIterator
	if canViewAllRequests(u) {
		it = col.OrderBy("createdAt", firestore.Desc).Documents(r.Context())
	} else {
		it = col.Where("userId", "==", u.UID).Documents(r.Context())
	}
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
	sort.SliceStable(out, func(i, j int) bool {
		ti, _ := out[i]["createdAt"].(time.Time)
		tj, _ := out[j]["createdAt"].(time.Time)
		return ti.After(tj)
	})
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) writeRequest(w http.ResponseWriter, r *http.Request, ref *firestore.DocumentRef, code int) {
	snap, err := ref.Get(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, code, snapToMap(snap))
}

// cancelRequest: pemohon membatalkan pengajuannya selama masih pending.
func (h *Handler) cancelRequest(w http.ResponseWriter, r *http.Request, colName, notFoundMsg string) {
	h.cancelRequestBy(w, r, colName, notFoundMsg, "userId")
}

// cancelRequestBy: sama seperti cancelRequest; ownerField = field berisi uid pemohon.
func (h *Handler) cancelRequestBy(w http.ResponseWriter, r *http.Request, colName, notFoundMsg, ownerField string) {
	u := middleware.FromContext(r.Context())
	ref := h.FS.Collection(colName).Doc(r.PathValue("id"))
	err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		switch {
		case strField(d, ownerField) != u.UID:
			return uerr(http.StatusForbidden, "hanya pemohon yang dapat membatalkan pengajuan")
		case strField(d, "status") != statusPending:
			return uerr(http.StatusConflict, "hanya pengajuan berstatus pending yang bisa dibatalkan")
		}
		return tx.Update(ref, []firestore.Update{
			{Path: "status", Value: statusCancelled},
			{Path: "updatedAt", Value: time.Now()},
		})
	})
	if writeTxError(w, err, notFoundMsg) {
		return
	}
	h.writeRequest(w, r, ref, http.StatusOK)
}

// decideRequest: menyetujui/menolak pengajuan pending milik orang lain. Penolakan wajib beralasan.
// allow (opsional) menentukan siapa yang berwenang menurut data pengajuan (mis. atasan langsung);
// nil = hanya dibatasi oleh guard route.
func (h *Handler) decideRequest(w http.ResponseWriter, r *http.Request, colName, notFoundMsg string, approve bool,
	allow func(d map[string]any, u *middleware.User) bool) {
	var req struct {
		Note string `json:"note"`
	}
	if err := decode(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	note := strings.TrimSpace(req.Note)
	if len(note) > 500 {
		writeError(w, http.StatusBadRequest, "catatan maksimal 500 karakter")
		return
	}
	if !approve && note == "" {
		writeError(w, http.StatusBadRequest, "alasan penolakan wajib diisi")
		return
	}
	u := middleware.FromContext(r.Context())
	name, email := h.userIdentity(r.Context(), u)
	newStatus := statusRejected
	if approve {
		newStatus = statusApproved
	}
	ref := h.FS.Collection(colName).Doc(r.PathValue("id"))
	now := time.Now()
	err := h.FS.RunTransaction(r.Context(), func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		switch {
		case strField(d, "status") != statusPending:
			return uerr(http.StatusConflict, "pengajuan sudah diproses sebelumnya")
		case strField(d, "userId") == u.UID:
			return uerr(http.StatusForbidden, "tidak dapat memproses pengajuan sendiri")
		case allow != nil && !allow(d, u):
			return uerr(http.StatusForbidden, "Anda tidak berwenang memproses pengajuan ini")
		}
		return tx.Update(ref, []firestore.Update{
			{Path: "status", Value: newStatus},
			{Path: "decidedBy", Value: u.UID},
			{Path: "decidedByName", Value: name},
			{Path: "decidedByEmail", Value: email},
			{Path: "decidedAt", Value: now},
			{Path: "decisionNote", Value: note},
			{Path: "updatedAt", Value: now},
		})
	})
	if writeTxError(w, err, notFoundMsg) {
		return
	}
	h.writeRequest(w, r, ref, http.StatusOK)
}
