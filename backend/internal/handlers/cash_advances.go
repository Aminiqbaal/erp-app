package handlers

import (
	"math"
	"net/http"
	"strings"
	"time"

	"erp-backend/internal/middleware"
)

// Kas bon (piutang karyawan). Karyawan mengajukan, Manager menyetujui/menolak.
// Kas bon yang disetujui dipotong otomatis per cicilan saat gaji difinalisasi (lihat payroll.go).

const colCashAdvances = "cash_advances"

type cashAdvanceInput struct {
	Amount       float64 `json:"amount"`
	Installments int     `json:"installments"`
	Reason       string  `json:"reason"`
}

func (in *cashAdvanceInput) validate() string {
	in.Reason = strings.TrimSpace(in.Reason)
	switch {
	case badNumber(in.Amount) || in.Amount <= 0 || in.Amount != math.Trunc(in.Amount):
		return "jumlah kas bon harus bilangan bulat lebih dari 0"
	case in.Amount > 1_000_000_000:
		return "jumlah kas bon maksimal Rp 1.000.000.000"
	case in.Installments < 1 || in.Installments > 12:
		return "lama cicilan harus 1 sampai 12 bulan"
	case in.Reason == "":
		return "alasan pengajuan wajib diisi"
	case len(in.Reason) > 500:
		return "alasan maksimal 500 karakter"
	}
	return ""
}

// ListCashAdvances: GET /api/cash-advances
func (h *Handler) ListCashAdvances(w http.ResponseWriter, r *http.Request) {
	h.listRequests(w, r, colCashAdvances)
}

// CreateCashAdvance: POST /api/cash-advances (karyawan)
func (h *Handler) CreateCashAdvance(w http.ResponseWriter, r *http.Request) {
	var in cashAdvanceInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, email := h.userIdentity(r.Context(), u)
	now := time.Now()
	ref, _, err := h.FS.Collection(colCashAdvances).Add(r.Context(), map[string]any{
		"userId":            u.UID,
		"userName":          name,
		"userEmail":         email,
		"amount":            in.Amount,
		"installments":      int64(in.Installments),
		"installmentAmount": math.Ceil(in.Amount / float64(in.Installments)),
		"reason":            in.Reason,
		"requestDate":       now.In(wib).Format(dateLayout),
		"status":            statusPending,
		"paid":              float64(0),
		"remaining":         in.Amount,
		"createdAt":         now,
		"updatedAt":         now,
	})
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeRequest(w, r, ref, http.StatusCreated)
}

const cashAdvanceNotFound = "pengajuan kas bon tidak ditemukan"

func (h *Handler) CancelCashAdvance(w http.ResponseWriter, r *http.Request) {
	h.cancelRequest(w, r, colCashAdvances, cashAdvanceNotFound)
}
func (h *Handler) ApproveCashAdvance(w http.ResponseWriter, r *http.Request) {
	h.decideRequest(w, r, colCashAdvances, cashAdvanceNotFound, true, nil)
}
func (h *Handler) RejectCashAdvance(w http.ResponseWriter, r *http.Request) {
	h.decideRequest(w, r, colCashAdvances, cashAdvanceNotFound, false, nil)
}
