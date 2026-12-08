package handlers

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"

	"erp-backend/internal/middleware"
)

// Fleet Management (7.3).
// status kendaraan: available | assigned (ditugaskan ke transport order) | maintenance | inactive.

var vehicleTypes = []string{"truck", "van", "pickup", "car", "motorcycle", "other"}

type vehicleInput struct {
	PlateNumber   string  `json:"plateNumber"`
	Type          string  `json:"type"`
	Brand         string  `json:"brand"`
	Model         string  `json:"model"`
	Year          int     `json:"year"`
	FuelType      string  `json:"fuelType"`
	CapacityKg    float64 `json:"capacityKg"`
	CapacityM3    float64 `json:"capacityM3"`
	OdometerKm    float64 `json:"odometerKm"`
	CostPerKm     float64 `json:"costPerKm"`
	DefaultDriver string  `json:"defaultDriver"`
	Notes         string  `json:"notes"`
}

func (in *vehicleInput) validate() string {
	t := strings.TrimSpace
	in.PlateNumber = strings.ToUpper(strings.Join(strings.Fields(in.PlateNumber), " "))
	in.Brand, in.Model, in.FuelType, in.DefaultDriver, in.Notes = t(in.Brand), t(in.Model), t(in.FuelType), t(in.DefaultDriver), t(in.Notes)
	if in.Type == "" {
		in.Type = "truck"
	}
	switch {
	case in.PlateNumber == "" || len(in.PlateNumber) > 15:
		return "nomor polisi wajib diisi (maks 15 karakter)"
	case !inStrs(vehicleTypes, in.Type):
		return "jenis kendaraan tidak valid"
	case len(in.Brand) > 60 || len(in.Model) > 60 || len(in.FuelType) > 30 || len(in.DefaultDriver) > 100 || len(in.Notes) > 500:
		return "merek/model maks 60, bahan bakar maks 30, pengemudi maks 100, catatan maks 500 karakter"
	case in.Year != 0 && (in.Year < 1980 || in.Year > time.Now().Year()+1):
		return "tahun kendaraan tidak valid"
	case !validMoney(in.CapacityKg) || !validMoney(in.CapacityM3) || !validMoney(in.OdometerKm) || !validMoney(in.CostPerKm):
		return "kapasitas, odometer, dan biaya per km harus berupa angka valid"
	}
	return ""
}

func (in *vehicleInput) fields() map[string]any {
	return map[string]any{
		"plateNumber": in.PlateNumber, "type": in.Type, "brand": in.Brand, "model": in.Model, "year": int64(in.Year),
		"fuelType": in.FuelType, "capacityKg": in.CapacityKg, "capacityM3": in.CapacityM3, "costPerKm": in.CostPerKm,
		"defaultDriver": in.DefaultDriver, "notes": in.Notes,
	}
}

func (h *Handler) plateTaken(r *http.Request, plate, excludeID string) (bool, error) {
	it := h.FS.Collection(colVehicles).Where("plateNumber", "==", plate).Limit(2).Documents(r.Context())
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

// ListVehicles: GET /api/vehicles
func (h *Handler) ListVehicles(w http.ResponseWriter, r *http.Request) {
	it := h.FS.Collection(colVehicles).Documents(r.Context())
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
	sort.Slice(out, func(i, j int) bool { return strField(out[i], "plateNumber") < strField(out[j], "plateNumber") })
	writeJSON(w, http.StatusOK, out)
}

// GetVehicle: GET /api/vehicles/{id}
func (h *Handler) GetVehicle(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colVehicles, "kendaraan tidak ditemukan")
	if !ok {
		return
	}
	d["id"] = ref.ID
	writeJSON(w, http.StatusOK, d)
}

// CreateVehicle: POST /api/vehicles
func (h *Handler) CreateVehicle(w http.ResponseWriter, r *http.Request) {
	var in vehicleInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if taken, err := h.plateTaken(r, in.PlateNumber, ""); err != nil {
		serverError(w, err)
		return
	} else if taken {
		writeError(w, http.StatusConflict, "nomor polisi sudah terdaftar")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	d := in.fields()
	d["odometerKm"] = in.OdometerKm
	d["status"], d["currentTransportOrderId"] = "available", ""
	d["documents"], d["schedules"], d["maintenanceLog"] = []any{}, []any{}, []any{}
	d["history"] = []any{histEntry(u, name, "create", "", "available", "")}
	d["createdAt"], d["updatedAt"], d["createdBy"] = now, now, u.UID
	ref, _, err := h.FS.Collection(colVehicles).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateVehicle: PUT /api/vehicles/{id}
func (h *Handler) UpdateVehicle(w http.ResponseWriter, r *http.Request) {
	var in vehicleInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if msg := in.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ref, d, ok := h.loadDoc(w, r, colVehicles, "kendaraan tidak ditemukan")
	if !ok {
		return
	}
	if taken, err := h.plateTaken(r, in.PlateNumber, ref.ID); err != nil {
		serverError(w, err)
		return
	} else if taken {
		writeError(w, http.StatusConflict, "nomor polisi sudah terdaftar")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	f := in.fields()
	f["odometerKm"] = in.OdometerKm
	ups := make([]firestore.Update, 0, len(f)+2)
	for k, v := range f {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups,
		firestore.Update{Path: "history", Value: appendHist(d, histEntry(u, name, "update", strField(d, "status"), strField(d, "status"), "data kendaraan diubah"))},
		firestore.Update{Path: "updatedAt", Value: time.Now()})
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteVehicle: DELETE /api/vehicles/{id} — hanya kendaraan tersedia/nonaktif tanpa catatan penggunaan.
func (h *Handler) DeleteVehicle(w http.ResponseWriter, r *http.Request) {
	ref, d, ok := h.loadDoc(w, r, colVehicles, "kendaraan tidak ditemukan")
	if !ok {
		return
	}
	if st := strField(d, "status"); st != "available" && st != "inactive" {
		writeError(w, http.StatusConflict, "kendaraan berstatus \""+st+"\" tidak dapat dihapus")
		return
	}
	logs, err := h.docsWhere(r.Context(), colVehicleLogs, "vehicleId", ref.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(logs) > 0 {
		writeError(w, http.StatusConflict, "kendaraan sudah memiliki catatan penggunaan; nonaktifkan saja")
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetVehicleStatus: POST /api/vehicles/{id}/status {status: available|inactive, note}
func (h *Handler) SetVehicleStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if (in.Status != "available" && in.Status != "inactive") || in.Note == "" || len(in.Note) > 500 {
		writeError(w, http.StatusBadRequest, "status harus available/inactive dan alasan wajib diisi (maks 500 karakter)")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colVehicles).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "kendaraan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		st := strField(d, "status")
		if st != "available" && st != "inactive" {
			return nil, uerr(http.StatusConflict, "kendaraan berstatus \""+st+"\" tidak dapat diubah manual")
		}
		return []firestore.Update{
			{Path: "status", Value: in.Status},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "status", st, in.Status, in.Note))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* -------------------------- dokumen & jadwal perawatan -------------------------- */

// AddVehicleDocument: POST /api/vehicles/{id}/documents {type, number, issuedDate, expiryDate, note}
func (h *Handler) AddVehicleDocument(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type       string `json:"type"`
		Number     string `json:"number"`
		IssuedDate string `json:"issuedDate"`
		ExpiryDate string `json:"expiryDate"`
		Note       string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t := strings.TrimSpace
	in.Type, in.Number, in.Note = t(in.Type), t(in.Number), t(in.Note)
	if in.Type == "" || len(in.Type) > 50 || len(in.Number) > 100 || len(in.Note) > 300 {
		writeError(w, http.StatusBadRequest, "jenis dokumen wajib diisi (maks 50); nomor maks 100, catatan maks 300 karakter")
		return
	}
	for _, dt := range []string{in.IssuedDate, in.ExpiryDate} {
		if dt != "" {
			if _, ok := parseDay(dt); !ok {
				writeError(w, http.StatusBadRequest, "format tanggal harus YYYY-MM-DD")
				return
			}
		}
	}
	if in.IssuedDate != "" && in.ExpiryDate != "" && in.ExpiryDate < in.IssuedDate {
		writeError(w, http.StatusBadRequest, "tanggal kedaluwarsa tidak boleh sebelum tanggal terbit")
		return
	}
	docID := h.FS.Collection("ids").NewDoc().ID
	ref := h.FS.Collection(colVehicles).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "kendaraan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		docs := anyList(d["documents"])
		if len(docs) >= 30 {
			return nil, uerr(http.StatusBadRequest, "maksimal 30 dokumen per kendaraan")
		}
		docs = append(docs, map[string]any{
			"id": docID, "type": in.Type, "number": in.Number, "issuedDate": in.IssuedDate, "expiryDate": in.ExpiryDate,
			"note": in.Note, "addedAt": time.Now(),
		})
		return []firestore.Update{{Path: "documents", Value: toAnyList(docs)}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteVehicleDocument: DELETE /api/vehicles/{id}/documents/{docId}
func (h *Handler) DeleteVehicleDocument(w http.ResponseWriter, r *http.Request) {
	docID := r.PathValue("docId")
	ref := h.FS.Collection(colVehicles).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "kendaraan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		docs := anyList(d["documents"])
		kept := make([]map[string]any, 0, len(docs))
		for _, x := range docs {
			if strField(x, "id") != docID {
				kept = append(kept, x)
			}
		}
		if len(kept) == len(docs) {
			return nil, uerr(http.StatusNotFound, "dokumen tidak ditemukan")
		}
		return []firestore.Update{{Path: "documents", Value: toAnyList(kept)}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// AddVehicleSchedule: POST /api/vehicles/{id}/schedules {type, intervalKm, intervalDays, lastDate, lastKm}
func (h *Handler) AddVehicleSchedule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type         string  `json:"type"`
		IntervalKm   float64 `json:"intervalKm"`
		IntervalDays int     `json:"intervalDays"`
		LastDate     string  `json:"lastDate"`
		LastKm       float64 `json:"lastKm"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Type = strings.TrimSpace(in.Type)
	switch {
	case in.Type == "" || len(in.Type) > 80:
		writeError(w, http.StatusBadRequest, "jenis perawatan wajib diisi (maks 80 karakter)")
		return
	case !validMoney(in.IntervalKm) || !validMoney(in.LastKm) || in.IntervalDays < 0 || in.IntervalDays > 3650:
		writeError(w, http.StatusBadRequest, "interval harus berupa angka valid")
		return
	case in.IntervalKm == 0 && in.IntervalDays == 0:
		writeError(w, http.StatusBadRequest, "isi interval jarak (km) dan/atau interval hari")
		return
	}
	if in.LastDate != "" {
		if _, ok := parseDay(in.LastDate); !ok {
			writeError(w, http.StatusBadRequest, "tanggal servis terakhir tidak valid")
			return
		}
	}
	sid := h.FS.Collection("ids").NewDoc().ID
	ref := h.FS.Collection(colVehicles).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "kendaraan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		list := anyList(d["schedules"])
		if len(list) >= 20 {
			return nil, uerr(http.StatusBadRequest, "maksimal 20 jadwal perawatan")
		}
		list = append(list, map[string]any{
			"id": sid, "type": in.Type, "intervalKm": in.IntervalKm, "intervalDays": int64(in.IntervalDays),
			"lastDate": in.LastDate, "lastKm": in.LastKm,
		})
		return []firestore.Update{{Path: "schedules", Value: toAnyList(list)}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteVehicleSchedule: DELETE /api/vehicles/{id}/schedules/{sid}
func (h *Handler) DeleteVehicleSchedule(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("sid")
	ref := h.FS.Collection(colVehicles).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "kendaraan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		list := anyList(d["schedules"])
		kept := make([]map[string]any, 0, len(list))
		for _, x := range list {
			if strField(x, "id") != sid {
				kept = append(kept, x)
			}
		}
		if len(kept) == len(list) {
			return nil, uerr(http.StatusNotFound, "jadwal tidak ditemukan")
		}
		return []firestore.Update{{Path: "schedules", Value: toAnyList(kept)}, {Path: "updatedAt", Value: time.Now()}}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// StartMaintenance: POST /api/vehicles/{id}/maintenance/start {type, notes}
func (h *Handler) StartMaintenance(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type  string `json:"type"`
		Notes string `json:"notes"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Type, in.Notes = strings.TrimSpace(in.Type), strings.TrimSpace(in.Notes)
	if in.Type == "" || len(in.Type) > 80 || len(in.Notes) > 500 {
		writeError(w, http.StatusBadRequest, "jenis perawatan wajib diisi (maks 80); catatan maks 500 karakter")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colVehicles).Doc(r.PathValue("id"))
	if !h.mutateDoc(w, r, ref, "kendaraan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		st := strField(d, "status")
		if st != "available" {
			return nil, uerr(http.StatusConflict, "hanya kendaraan berstatus tersedia yang dapat dijadwalkan perawatan (status: "+st+")")
		}
		return []firestore.Update{
			{Path: "status", Value: "maintenance"},
			{Path: "maintenanceOpen", Value: map[string]any{"type": in.Type, "notes": in.Notes, "startedAt": time.Now(), "startedBy": name}},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "maintenance_start", st, "maintenance", in.Type))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// CompleteMaintenance: POST /api/vehicles/{id}/maintenance/complete {date, cost, odometerKm, vendor, notes}
func (h *Handler) CompleteMaintenance(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date       string  `json:"date"`
		Cost       float64 `json:"cost"`
		OdometerKm float64 `json:"odometerKm"`
		Vendor     string  `json:"vendor"`
		Notes      string  `json:"notes"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Vendor, in.Notes = strings.TrimSpace(in.Vendor), strings.TrimSpace(in.Notes)
	if in.Date == "" {
		in.Date = ymd(todayWIB())
	}
	if dt, ok := parseDay(in.Date); !ok || dt.After(todayWIB()) {
		writeError(w, http.StatusBadRequest, "tanggal servis tidak valid atau di masa depan")
		return
	}
	if !validMoney(in.Cost) || !validMoney(in.OdometerKm) || len(in.Vendor) > 100 || len(in.Notes) > 500 {
		writeError(w, http.StatusBadRequest, "biaya/odometer harus valid; bengkel maks 100, catatan maks 500 karakter")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	ref := h.FS.Collection(colVehicles).Doc(r.PathValue("id"))
	var plate, mtype string
	if !h.mutateDoc(w, r, ref, "kendaraan tidak ditemukan", func(d map[string]any) ([]firestore.Update, error) {
		if strField(d, "status") != "maintenance" {
			return nil, uerr(http.StatusConflict, "kendaraan tidak sedang dalam perawatan")
		}
		open, _ := d["maintenanceOpen"].(map[string]any)
		mtype = strField(open, "type")
		plate = strField(d, "plateNumber")
		odo := toFloat(d["odometerKm"])
		if in.OdometerKm > 0 {
			if in.OdometerKm < odo {
				return nil, uerr(http.StatusBadRequest, fmt.Sprintf("odometer tidak boleh lebih kecil dari catatan terakhir (%.0f km)", odo))
			}
			odo = in.OdometerKm
		}
		scheds := anyList(d["schedules"])
		for _, s := range scheds {
			if strings.EqualFold(strField(s, "type"), mtype) {
				s["lastDate"], s["lastKm"] = in.Date, odo
			}
		}
		log := anyList(d["maintenanceLog"])
		log = append(log, map[string]any{
			"date": in.Date, "type": mtype, "cost": in.Cost, "odometerKm": odo, "vendor": in.Vendor, "notes": in.Notes,
			"startedAt": open["startedAt"], "completedBy": name, "completedAt": time.Now(),
		})
		if len(log) > 200 {
			log = log[len(log)-200:]
		}
		return []firestore.Update{
			{Path: "status", Value: "available"}, {Path: "maintenanceOpen", Value: nil}, {Path: "odometerKm", Value: odo},
			{Path: "schedules", Value: toAnyList(scheds)}, {Path: "maintenanceLog", Value: toAnyList(log)},
			{Path: "history", Value: appendHist(d, histEntry(u, name, "maintenance_done", "maintenance", "available", mtype))},
			{Path: "updatedAt", Value: time.Now()},
		}, nil
	}) {
		return
	}
	// biaya perawatan masuk laporan biaya armada
	_, _, _ = h.FS.Collection(colVehicleLogs).Add(r.Context(), map[string]any{
		"vehicleId": ref.ID, "plateNumber": plate, "date": in.Date, "type": "maintenance", "km": float64(0), "liters": float64(0),
		"cost": in.Cost, "driverName": "", "transportOrderId": "", "notes": mtype + " " + in.Notes,
		"createdAt": time.Now(), "createdBy": u.UID, "createdByName": name,
	})
	h.writeDoc(w, r, ref, http.StatusOK)
}

/* ------------------------------ log penggunaan ------------------------------ */

// AddVehicleLog: POST /api/vehicles/{id}/logs {date, type: trip|fuel|incident|other, km, liters, cost, driverName, transportOrderId, notes}
func (h *Handler) AddVehicleLog(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date             string  `json:"date"`
		Type             string  `json:"type"`
		Km               float64 `json:"km"`
		Liters           float64 `json:"liters"`
		Cost             float64 `json:"cost"`
		DriverName       string  `json:"driverName"`
		TransportOrderID string  `json:"transportOrderId"`
		Notes            string  `json:"notes"`
	}
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.DriverName, in.Notes = strings.TrimSpace(in.DriverName), strings.TrimSpace(in.Notes)
	if in.Date == "" {
		in.Date = ymd(todayWIB())
	}
	if dt, ok := parseDay(in.Date); !ok || dt.After(todayWIB()) {
		writeError(w, http.StatusBadRequest, "tanggal tidak valid atau di masa depan")
		return
	}
	switch {
	case in.Type != "trip" && in.Type != "fuel" && in.Type != "incident" && in.Type != "other":
		writeError(w, http.StatusBadRequest, "jenis catatan harus trip, fuel, incident, atau other")
		return
	case !validMoney(in.Km) || !validMoney(in.Liters) || !validMoney(in.Cost):
		writeError(w, http.StatusBadRequest, "jarak, liter, dan biaya harus berupa angka valid")
		return
	case in.Type == "trip" && in.Km <= 0:
		writeError(w, http.StatusBadRequest, "jarak tempuh perjalanan harus lebih dari 0")
		return
	case in.Type == "fuel" && in.Liters <= 0:
		writeError(w, http.StatusBadRequest, "jumlah liter bahan bakar harus lebih dari 0")
		return
	case in.Type == "incident" && in.Notes == "":
		writeError(w, http.StatusBadRequest, "uraian kejadian wajib diisi")
		return
	case len(in.DriverName) > 100 || len(in.Notes) > 500 || strings.Contains(in.TransportOrderID, "/"):
		writeError(w, http.StatusBadRequest, "pengemudi maks 100 dan catatan maks 500 karakter")
		return
	}
	ref, v, ok := h.loadDoc(w, r, colVehicles, "kendaraan tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	if _, _, err := h.FS.Collection(colVehicleLogs).Add(r.Context(), map[string]any{
		"vehicleId": ref.ID, "plateNumber": strField(v, "plateNumber"), "date": in.Date, "type": in.Type,
		"km": in.Km, "liters": in.Liters, "cost": in.Cost, "driverName": in.DriverName,
		"transportOrderId": in.TransportOrderID, "notes": in.Notes,
		"createdAt": time.Now(), "createdBy": u.UID, "createdByName": name,
	}); err != nil {
		serverError(w, err)
		return
	}
	ups := []firestore.Update{{Path: "lastUsedAt", Value: time.Now()}, {Path: "updatedAt", Value: time.Now()}}
	if in.Type == "trip" {
		ups = append(ups, firestore.Update{Path: "odometerKm", Value: firestore.Increment(in.Km)})
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// ListVehicleLogs: GET /api/vehicles/{id}/logs
func (h *Handler) ListVehicleLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := h.docsWhere(r.Context(), colVehicleLogs, "vehicleId", r.PathValue("id"))
	if err != nil {
		serverError(w, err)
		return
	}
	sort.SliceStable(logs, func(i, j int) bool {
		if a, b := strField(logs[i], "date"), strField(logs[j], "date"); a != b {
			return a > b
		}
		ti, _ := logs[i]["createdAt"].(time.Time)
		tj, _ := logs[j]["createdAt"].(time.Time)
		return ti.After(tj)
	})
	writeJSON(w, http.StatusOK, logs)
}

// AvailableVehicles: GET /api/vehicles/available?weightKg=&volumeM3= — pemeriksaan ketersediaan sebelum penugasan.
func (h *Handler) AvailableVehicles(w http.ResponseWriter, r *http.Request) {
	wkg, _ := strconv.ParseFloat(r.URL.Query().Get("weightKg"), 64)
	vol, _ := strconv.ParseFloat(r.URL.Query().Get("volumeM3"), 64)
	list, err := h.listDocs(r.Context(), colVehicles)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	out := []map[string]any{}
	for _, v := range list {
		if strField(v, "status") == "inactive" {
			continue
		}
		reasons := vehicleBlockers(v, wkg, vol, today, r.URL.Query().Get("transportOrderId"))
		out = append(out, map[string]any{
			"id": strField(v, "id"), "plateNumber": strField(v, "plateNumber"), "type": strField(v, "type"),
			"capacityKg": v["capacityKg"], "capacityM3": v["capacityM3"], "status": strField(v, "status"),
			"defaultDriver": strField(v, "defaultDriver"), "costPerKm": v["costPerKm"],
			"available": len(reasons) == 0, "reasons": reasons,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i]["available"] != out[j]["available"] {
			return out[i]["available"] == true
		}
		return strField(out[i], "plateNumber") < strField(out[j], "plateNumber")
	})
	writeJSON(w, http.StatusOK, out)
}

// FleetAlerts: GET /api/fleet/alerts — pengingat servis & dokumen.
func (h *Handler) FleetAlerts(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colVehicles)
	if err != nil {
		serverError(w, err)
		return
	}
	today := ymd(todayWIB())
	out := []map[string]any{}
	for _, v := range list {
		if strField(v, "status") == "inactive" {
			continue
		}
		out = append(out, vehicleAlerts(v, today)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return severityRank(strField(out[i], "severity")) > severityRank(strField(out[j], "severity")) })
	writeJSON(w, http.StatusOK, out)
}

// FleetReport: GET /api/fleet/report?from=&to= — utilisasi & biaya armada per kendaraan.
func (h *Handler) FleetReport(w http.ResponseWriter, r *http.Request) {
	now := todayWIB()
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	if from == "" {
		from = ymd(time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()))
	}
	if to == "" {
		to = ymd(now)
	}
	days, ok := dayDiff(from, to)
	if !ok || days < 0 || days > 3660 {
		writeError(w, http.StatusBadRequest, "rentang tanggal tidak valid (YYYY-MM-DD)")
		return
	}
	days++
	vehicles, err := h.listDocs(r.Context(), colVehicles)
	if err != nil {
		serverError(w, err)
		return
	}
	logs, err := h.listDocs(r.Context(), colVehicleLogs)
	if err != nil {
		serverError(w, err)
		return
	}
	type agg struct {
		trips                                        int
		km, liters, fuelCost, mntCost, otherCost     float64
		active                                       map[string]bool
		incidents                                    int
	}
	by := map[string]*agg{}
	for _, l := range logs {
		d := strField(l, "date")
		if d < from || d > to {
			continue
		}
		id := strField(l, "vehicleId")
		a := by[id]
		if a == nil {
			a = &agg{active: map[string]bool{}}
			by[id] = a
		}
		switch strField(l, "type") {
		case "trip":
			a.trips++
			a.km += toFloat(l["km"])
			a.liters += toFloat(l["liters"])
			a.otherCost += toFloat(l["cost"])
			a.active[d] = true
		case "fuel":
			a.liters += toFloat(l["liters"])
			a.fuelCost += toFloat(l["cost"])
		case "maintenance":
			a.mntCost += toFloat(l["cost"])
		case "incident":
			a.incidents++
			a.otherCost += toFloat(l["cost"])
		default:
			a.otherCost += toFloat(l["cost"])
		}
	}
	rows := []map[string]any{}
	var tKm, tCost float64
	for _, v := range vehicles {
		id := strField(v, "id")
		a := by[id]
		if a == nil {
			a = &agg{active: map[string]bool{}}
		}
		total := a.fuelCost + a.mntCost + a.otherCost
		cpk, kpl := 0.0, 0.0
		if a.km > 0 {
			cpk = round2(total / a.km)
		}
		if a.liters > 0 {
			kpl = round2(a.km / a.liters)
		}
		rows = append(rows, map[string]any{
			"vehicleId": id, "plateNumber": strField(v, "plateNumber"), "type": strField(v, "type"), "status": strField(v, "status"),
			"trips": a.trips, "km": round2(a.km), "fuelLiters": round2(a.liters), "fuelCost": round2(a.fuelCost),
			"maintenanceCost": round2(a.mntCost), "otherCost": round2(a.otherCost), "totalCost": round2(total),
			"costPerKm": cpk, "kmPerLiter": kpl, "activeDays": len(a.active),
			"utilizationPct": round2(float64(len(a.active)) / float64(days) * 100), "incidents": a.incidents,
		})
		tKm += a.km
		tCost += total
	}
	sort.Slice(rows, func(i, j int) bool { return toFloat(rows[i]["totalCost"]) > toFloat(rows[j]["totalCost"]) })
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "days": days, "rows": rows,
		"totals": map[string]any{"km": round2(tKm), "cost": round2(tCost)},
	})
}
