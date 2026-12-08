package handlers

import (
	"context"
	"net/http"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// Modul CRM: Lead & Prospect, Customer Contact History, Sales Pipeline, Customer Service & Complaint,
// Campaign Management, dan Customer Retention. Terhubung ke Customer, Quotation/SO, Invoice, dan Retur (modul Sales & Distribution).

const (
	colLeads       = "crm_leads"
	colContacts    = "crm_contacts"
	colOpps        = "crm_opportunities"
	colTickets     = "crm_tickets"
	colCampaigns   = "crm_campaigns"
	colCampTargets = "crm_campaign_targets"
	colRetPlans    = "crm_retention_plans"
	colCrmSettings = "crm_settings"
)

const dtCampaign = "campaign" // kampanye memakai engine approval Procurement

// CrmMenus: menu modul CRM.
var CrmMenus = []string{"crm-leads", "crm-contacts", "crm-pipeline", "crm-tickets", "crm-campaigns", "crm-retention"}

func init() {
	procKinds[dtCampaign] = procKind{dtCampaign, colCampaigns, "kampanye tidak ditemukan", "campaignNumber", "approved", "rejected", "revision"}
}

func isMgrUp(u *middleware.User) bool { return u.IsManager() || u.IsAdmin() }

/* ------------------------------- pengaturan ------------------------------- */

type slaRule struct {
	Response float64 `json:"response" firestore:"response"` // jam hingga respons pertama
	Resolve  float64 `json:"resolve" firestore:"resolve"`   // jam hingga penyelesaian
}

type crmSettings struct {
	ProbProspecting   float64            `json:"probProspecting" firestore:"probProspecting"`
	ProbQualification float64            `json:"probQualification" firestore:"probQualification"`
	ProbProposal      float64            `json:"probProposal" firestore:"probProposal"`
	ProbNegotiation   float64            `json:"probNegotiation" firestore:"probNegotiation"`
	StalledDays       int                `json:"stalledDays" firestore:"stalledDays"`     // peluang tanpa pembaruan > hari ini dianggap macet
	MinQualifyScore   int                `json:"minQualifyScore" firestore:"minQualifyScore"` // skor BANT minimum agar lead dapat dinyatakan qualified
	SLA               map[string]slaRule `json:"sla" firestore:"sla"`
	CategoryTeam      map[string]string  `json:"categoryTeam" firestore:"categoryTeam"`
	CategoryPriority  map[string]string  `json:"categoryPriority" firestore:"categoryPriority"`
	InactiveDays      int                `json:"inactiveDays" firestore:"inactiveDays"`   // tidak membeli > hari ini = berisiko
	ChurnDays         int                `json:"churnDays" firestore:"churnDays"`         // tidak membeli > hari ini = churn
	RevenueDropPct    float64            `json:"revenueDropPct" firestore:"revenueDropPct"` // penurunan nilai 12 bulan >= ini = berisiko
}

var ticketCategories = []string{"product_quality", "delivery", "billing", "service", "other"}
var ticketPriorities = []string{"low", "normal", "high", "urgent"}

func defaultCrmSettings() crmSettings {
	return crmSettings{
		ProbProspecting: 10, ProbQualification: 25, ProbProposal: 50, ProbNegotiation: 75, StalledDays: 14, MinQualifyScore: 50,
		SLA: map[string]slaRule{
			"urgent": {Response: 1, Resolve: 8}, "high": {Response: 4, Resolve: 24}, "normal": {Response: 8, Resolve: 72}, "low": {Response: 24, Resolve: 120},
		},
		CategoryTeam: map[string]string{
			"product_quality": "Quality Control", "delivery": "Logistik", "billing": "Finance", "service": "Customer Service", "other": "Customer Service",
		},
		CategoryPriority: map[string]string{
			"product_quality": "high", "delivery": "normal", "billing": "normal", "service": "normal", "other": "low",
		},
		InactiveDays: 60, ChurnDays: 180, RevenueDropPct: 30,
	}
}

func (h *Handler) loadCrmSettings(ctx context.Context) (crmSettings, error) {
	s := defaultCrmSettings()
	snap, err := h.FS.Collection(colCrmSettings).Doc("main").Get(ctx)
	if err != nil {
		if isNotFound(err) {
			return s, nil
		}
		return s, err
	}
	var stored crmSettings
	if err := snap.DataTo(&stored); err != nil {
		return s, err
	}
	// field yang tidak tersimpan tetap memakai nilai bawaan
	if stored.SLA != nil {
		s.SLA = stored.SLA
	}
	if stored.CategoryTeam != nil {
		s.CategoryTeam = stored.CategoryTeam
	}
	if stored.CategoryPriority != nil {
		s.CategoryPriority = stored.CategoryPriority
	}
	d := snap.Data()
	s.ProbProspecting = numOr(d, "probProspecting", s.ProbProspecting)
	s.ProbQualification = numOr(d, "probQualification", s.ProbQualification)
	s.ProbProposal = numOr(d, "probProposal", s.ProbProposal)
	s.ProbNegotiation = numOr(d, "probNegotiation", s.ProbNegotiation)
	s.StalledDays = int(numOr(d, "stalledDays", float64(s.StalledDays)))
	s.MinQualifyScore = int(numOr(d, "minQualifyScore", float64(s.MinQualifyScore)))
	s.InactiveDays = int(numOr(d, "inactiveDays", float64(s.InactiveDays)))
	s.ChurnDays = int(numOr(d, "churnDays", float64(s.ChurnDays)))
	s.RevenueDropPct = numOr(d, "revenueDropPct", s.RevenueDropPct)
	return s, nil
}

func (s *crmSettings) validate() string {
	p := []float64{s.ProbProspecting, s.ProbQualification, s.ProbProposal, s.ProbNegotiation}
	for i, v := range p {
		if badNumber(v) || v < 0 || v > 100 || (i > 0 && v < p[i-1]) {
			return "probabilitas tahap harus 0-100 dan tidak turun antar tahap"
		}
	}
	switch {
	case s.StalledDays < 1 || s.StalledDays > 365:
		return "batas peluang macet 1-365 hari"
	case s.MinQualifyScore < 0 || s.MinQualifyScore > 100:
		return "skor kualifikasi minimum 0-100"
	case s.InactiveDays < 1 || s.InactiveDays > 730 || s.ChurnDays <= s.InactiveDays || s.ChurnDays > 1460:
		return "batas tidak aktif 1-730 hari dan batas churn harus lebih besar (maks 1460)"
	case badNumber(s.RevenueDropPct) || s.RevenueDropPct < 1 || s.RevenueDropPct > 100:
		return "ambang penurunan nilai 1-100%"
	}
	for _, pr := range ticketPriorities {
		r, ok := s.SLA[pr]
		if !ok || badNumber(r.Response) || badNumber(r.Resolve) || r.Response <= 0 || r.Resolve < r.Response || r.Resolve > 24*60 {
			return "SLA prioritas " + pr + ": respons > 0 dan penyelesaian >= respons (maks 1440 jam)"
		}
	}
	for _, c := range ticketCategories {
		if t := s.CategoryTeam[c]; t == "" || len(t) > 60 {
			return "tim untuk kategori " + c + " wajib diisi (maks 60 karakter)"
		}
		if !inStrs(ticketPriorities, s.CategoryPriority[c]) {
			return "prioritas bawaan kategori " + c + " tidak valid"
		}
	}
	return ""
}

func (s crmSettings) stageProb(stage string) float64 {
	switch stage {
	case "prospecting":
		return s.ProbProspecting
	case "qualification":
		return s.ProbQualification
	case "proposal":
		return s.ProbProposal
	case "negotiation":
		return s.ProbNegotiation
	case "won":
		return 100
	}
	return 0
}

// GetCrmSettings: GET /api/crm/settings
func (h *Handler) GetCrmSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadCrmSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// PutCrmSettings: PUT /api/crm/settings (Admin)
func (h *Handler) PutCrmSettings(w http.ResponseWriter, r *http.Request) {
	s := defaultCrmSettings()
	if err := decode(w, r, &s); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := s.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colCrmSettings).Doc("main")
	if _, err := ref.Set(r.Context(), s); err != nil {
		serverError(w, err)
		return
	}
	_, _ = ref.Update(r.Context(), []firestore.Update{{Path: "updatedAt", Value: time.Now()}, {Path: "updatedByName", Value: name}})
	writeJSON(w, http.StatusOK, s)
}
