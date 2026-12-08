package handlers

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Logistics & Supply Chain Management: konstanta dan helper bersama.

const (
	colShipments   = "shipments"
	colShipPlans   = "shipment_plans"
	colCarriers    = "carriers"
	colTransport   = "transport_orders"
	colVehicles    = "vehicles"
	colVehicleLogs = "vehicle_logs"
	colForecasts   = "forecasts"
	colSCActions   = "sc_actions"
)

// Jenis dokumen logistik yang memakai engine approval bersama (lihat procKinds).
const (
	dtShipPlan = "shipplan"
	dtForecast = "forecast"
)

// Menu logistik (dipakai untuk data referensi lintas modul).
var LogMenus = []string{
	"log-shipments", "log-transport", "log-fleet", "log-tracking", "log-forecast", "log-leadtime", "log-monitor",
}

// dayDiff: selisih hari (to - from) untuk tanggal YYYY-MM-DD.
func dayDiff(from, to string) (int, bool) {
	a, ok1 := parseDay(from)
	b, ok2 := parseDay(to)
	if !ok1 || !ok2 {
		return 0, false
	}
	return int(math.Round(b.Sub(a).Hours() / 24)), true
}

func addDays(date string, n int) string {
	t, ok := parseDay(date)
	if !ok {
		return ""
	}
	return ymd(t.AddDate(0, 0, n))
}

// wibDate: time.Time (UTC dari Firestore) -> tanggal WIB (UTC+7).
func wibDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Add(7 * time.Hour).Format(dateLayout)
}

func shipTotals(items []map[string]any) (weight, volume float64) {
	for _, it := range items {
		q := toFloat(it["qty"])
		weight += q * toFloat(it["weightKg"])
		volume += q * toFloat(it["volumeM3"])
	}
	return round2(weight), round2(volume)
}

// Dokumen kendaraan yang bila kedaluwarsa memblokir penugasan.
var mandatoryVehicleDocs = []string{"STNK", "KIR", "PAJAK KENDARAAN"}

// vehicleBlockers: alasan kendaraan tidak layak ditugaskan (kosong = layak).
// selfTO: ID transport order yang sedang menugaskan (kendaraan yang sudah dipesan untuk TO itu tetap dianggap tersedia).
func vehicleBlockers(v map[string]any, weightKg, volumeM3 float64, today, selfTO string) []string {
	var out []string
	st := strField(v, "status")
	own := st == "assigned" && selfTO != "" && strField(v, "currentTransportOrderId") == selfTO
	if st != "available" && !own {
		out = append(out, "status kendaraan: "+st)
	}
	for _, d := range anyList(v["documents"]) {
		if inStrs(mandatoryVehicleDocs, strings.ToUpper(strField(d, "type"))) {
			if e := strField(d, "expiryDate"); e != "" && e < today {
				out = append(out, "dokumen "+strField(d, "type")+" kedaluwarsa")
			}
		}
	}
	if c := toFloat(v["capacityKg"]); weightKg > 0 && c > 0 && weightKg > c {
		out = append(out, fmt.Sprintf("muatan %.0f kg melebihi kapasitas %.0f kg", weightKg, c))
	}
	if c := toFloat(v["capacityM3"]); volumeM3 > 0 && c > 0 && volumeM3 > c {
		out = append(out, fmt.Sprintf("volume %.2f m3 melebihi kapasitas %.2f m3", volumeM3, c))
	}
	return out
}

// vehicleAlerts: pengingat dokumen akan/sudah kedaluwarsa dan servis jatuh tempo.
func vehicleAlerts(v map[string]any, today string) []map[string]any {
	var out []map[string]any
	plate := strField(v, "plateNumber")
	id := strField(v, "id")
	add := func(kind, title, sev, due, detail string) {
		out = append(out, map[string]any{
			"vehicleId": id, "plateNumber": plate, "kind": kind, "title": title, "severity": sev, "dueDate": due, "detail": detail,
		})
	}
	for _, d := range anyList(v["documents"]) {
		e := strField(d, "expiryDate")
		if e == "" {
			continue
		}
		n, ok := dayDiff(today, e)
		if !ok {
			continue
		}
		t := strField(d, "type")
		switch {
		case n < 0:
			add("document_expired", "Dokumen "+t+" kedaluwarsa", "high", e, fmt.Sprintf("lewat %d hari", -n))
		case n <= 30:
			add("document_expiring", "Dokumen "+t+" segera kedaluwarsa", "medium", e, fmt.Sprintf("%d hari lagi", n))
		}
	}
	odo := toFloat(v["odometerKm"])
	for _, s := range anyList(v["schedules"]) {
		t := strField(s, "type")
		if days := int(toInt(s["intervalDays"])); days > 0 && strField(s, "lastDate") != "" {
			next := addDays(strField(s, "lastDate"), days)
			if n, ok := dayDiff(today, next); ok {
				switch {
				case n < 0:
					add("service_overdue", "Servis "+t+" terlambat", "high", next, fmt.Sprintf("lewat %d hari", -n))
				case n <= 14:
					add("service_due", "Servis "+t+" segera jatuh tempo", "medium", next, fmt.Sprintf("%d hari lagi", n))
				}
			}
		}
		if km := toFloat(s["intervalKm"]); km > 0 {
			next := toFloat(s["lastKm"]) + km
			switch rest := next - odo; {
			case rest <= 0:
				add("service_overdue", "Servis "+t+" melewati batas jarak", "high", "", fmt.Sprintf("lewat %.0f km (jatuh tempo di %.0f km)", -rest, next))
			case rest <= 500:
				add("service_due", "Servis "+t+" segera jatuh tempo", "medium", "", fmt.Sprintf("%.0f km lagi (di %.0f km)", rest, next))
			}
		}
	}
	return out
}

type delayInfo struct {
	Delayed bool
	Days    int
	Kind    string
}

// shipmentDelay: penyimpangan pengiriman terhadap jadwal.
func shipmentDelay(d map[string]any, today string) delayInfo {
	switch strField(d, "status") {
	case "in_transit":
		if eta := strField(d, "eta"); eta != "" {
			if n, ok := dayDiff(eta, today); ok && n > 0 {
				return delayInfo{true, n, "eta_lewat"}
			}
		}
	case "requested", "planned", "approved":
		if req := strField(d, "requiredDate"); req != "" {
			if n, ok := dayDiff(req, today); ok && n > 0 {
				return delayInfo{true, n, "melewati_kebutuhan"}
			}
		}
	case "delivered":
		target := strField(d, "plannedArrival")
		if target == "" {
			target = strField(d, "requiredDate")
		}
		if target != "" {
			if n, ok := dayDiff(target, strField(d, "deliveredDate")); ok && n > 0 {
				return delayInfo{true, n, "terlambat_tiba"}
			}
		}
	}
	return delayInfo{}
}

func severityRank(s string) int {
	switch s {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	}
	return 1
}

func delayMap(di delayInfo) map[string]any {
	return map[string]any{"delayed": di.Delayed, "days": di.Days, "kind": di.Kind}
}
