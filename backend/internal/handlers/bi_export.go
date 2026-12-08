package handlers

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/mail"
	"net/smtp"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"cloud.google.com/go/firestore"

	"erp-backend/internal/middleware"
)

// 10.7 Export Excel/PDF dan Scheduled Reports.
// Semua laporan katalog dapat diekspor ke .xlsx (asli), .pdf, atau .csv dari hasil yang sama dengan tampilan layar.
// Jadwal (bi_schedules): frekuensi, waktu (WIB), penerima, format. Scheduler dalam proses menjalankan jadwal jatuh tempo (dengan kunci agar tidak ganda);
// hasil dikirim ke inbox aplikasi dan/atau email (SMTP via env), dan setiap pembuatan/pengiriman dicatat di bi_runs.

var wibLoc = time.FixedZone("WIB", 7*3600)

/* ------------------------------------ format angka ------------------------------------ */

func fmtNumID(v float64, dec int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.FormatFloat(v, 'f', dec, 64)
	ip, frac := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		ip, frac = s[:i], s[i+1:]
	}
	var b strings.Builder
	for i, c := range ip {
		if i > 0 && (len(ip)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	out := b.String()
	if frac != "" {
		out += "," + frac
	}
	if neg && strings.Trim(out, "0.,") != "" {
		out = "-" + out
	}
	return out
}

func isNum(v any) bool {
	switch v.(type) {
	case float64, float32, int, int64, int32:
		return true
	}
	return false
}

func cellText(c biCol, v any) string {
	if v == nil {
		return ""
	}
	switch c.Type {
	case "money", "int":
		if isNum(v) {
			return fmtNumID(toFloat(v), 0)
		}
	case "num":
		if isNum(v) {
			f := toFloat(v)
			if f == math.Trunc(f) {
				return fmtNumID(f, 0)
			}
			return fmtNumID(f, 2)
		}
	case "pct":
		if isNum(v) {
			return fmtNumID(toFloat(v), 1) + "%"
		}
	case "date":
		if s, ok := v.(string); ok && len(s) == 10 && s[4] == '-' {
			return s[8:10] + "/" + s[5:7] + "/" + s[0:4]
		}
	}
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func paramLine(res *biResult) string {
	keys := make([]string, 0, len(res.Params))
	for k := range res.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := []string{}
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", k, res.Params[k]))
	}
	if len(parts) == 0 {
		return "Parameter: (bawaan)"
	}
	return "Parameter: " + strings.Join(parts, ", ")
}

func metaLine(res *biResult, who string) string {
	return fmt.Sprintf("Dibuat oleh %s pada %s WIB", firstNonEmpty(who, "sistem"), res.GeneratedAt.In(wibLoc).Format("02/01/2006 15:04"))
}

/* -------------------------------------- XLSX -------------------------------------- */

func xmlEsc(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"':
			b.WriteString("&quot;")
		case r < 32 && r != '\t' && r != '\n' && r != '\r':
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func colName(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

func xlsxStyle(typ string) int {
	switch typ {
	case "money":
		return 2
	case "num":
		return 3
	case "pct":
		return 4
	case "int":
		return 8
	}
	return 5
}

func xlsxBytes(res *biResult, who string) ([]byte, error) {
	var sh strings.Builder
	row := 0
	strCell := func(r, c, style int, s string) string {
		return fmt.Sprintf(`<c r="%s%d" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, colName(c), r, style, xmlEsc(s))
	}
	numCell := func(r, c, style int, v float64) string {
		return fmt.Sprintf(`<c r="%s%d" s="%d"><v>%s</v></c>`, colName(c), r, style, strconv.FormatFloat(v, 'f', -1, 64))
	}
	widths := make([]float64, len(res.Columns))
	for i, c := range res.Columns {
		widths[i] = float64(len([]rune(c.Label))) + 3
		for _, r := range res.Rows {
			if l := float64(len([]rune(cellText(c, r[c.Key])))) + 2; l > widths[i] {
				widths[i] = l
			}
		}
		widths[i] = math.Min(widths[i], 55)
	}
	if len(widths) > 0 && widths[0] < 18 {
		widths[0] = 18
	}
	sh.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	sh.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="5" topLeftCell="A6" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><sheetFormatPr defaultRowHeight="15"/><cols>`)
	for i, w := range widths {
		fmt.Fprintf(&sh, `<col min="%d" max="%d" width="%.1f" customWidth="1"/>`, i+1, i+1, w)
	}
	sh.WriteString(`</cols><sheetData>`)
	addRow := func(cells string) {
		row++
		fmt.Fprintf(&sh, `<row r="%d">%s</row>`, row, cells)
	}
	_ = row
	row = 0
	r1 := func(s string, style int) {
		addRow(strCell(row+1, 0, style, s))
	}
	r1(res.Title, 6)
	r1(paramLine(res), 0)
	r1(metaLine(res, who), 0)
	addRow("")
	hdr := ""
	for i, c := range res.Columns {
		hdr += strCell(row+1, i, 1, c.Label)
	}
	addRow(hdr)
	for _, r := range res.Rows {
		cells := ""
		for i, c := range res.Columns {
			v := r[c.Key]
			if c.Type != "text" && c.Type != "date" && isNum(v) {
				cells += numCell(row+1, i, xlsxStyle(c.Type), toFloat(v))
			} else {
				cells += strCell(row+1, i, 5, cellText(c, v))
			}
		}
		addRow(cells)
	}
	if len(res.Summary) > 0 {
		addRow("")
		r1("Ringkasan", 7)
		for _, kv := range res.Summary {
			c := biCol{Type: kv.Type}
			cells := strCell(row+1, 0, 7, kv.Label)
			if kv.Type != "text" && isNum(kv.Value) {
				cells += numCell(row+1, 1, xlsxStyle(kv.Type)+0, toFloat(kv.Value))
			} else {
				cells += strCell(row+1, 1, 0, cellText(c, kv.Value))
			}
			addRow(cells)
		}
	}
	for _, n := range res.Notes {
		r1("Catatan: "+n, 0)
	}
	if res.Truncated {
		r1("Catatan: data dipotong karena melebihi batas baris.", 0)
	}
	sh.WriteString(`</sheetData></worksheet>`)

	styles := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		`<numFmts count="1"><numFmt numFmtId="165" formatCode="0.0&quot;%&quot;"/></numFmts>` +
		`<fonts count="3"><font><sz val="10"/><name val="Arial"/></font><font><b/><sz val="10"/><name val="Arial"/></font><font><b/><sz val="14"/><name val="Arial"/></font></fonts>` +
		`<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FFD9D9D9"/></patternFill></fill></fills>` +
		`<borders count="2"><border><left/><right/><top/><bottom/><diagonal/></border><border><left style="thin"><color rgb="FFBBBBBB"/></left><right style="thin"><color rgb="FFBBBBBB"/></right><top style="thin"><color rgb="FFBBBBBB"/></top><bottom style="thin"><color rgb="FFBBBBBB"/></bottom><diagonal/></border></borders>` +
		`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="9">` +
		`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>` +
		`<xf numFmtId="0" fontId="1" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1"/>` +
		`<xf numFmtId="3" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1"/>` +
		`<xf numFmtId="4" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1"/>` +
		`<xf numFmtId="165" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1"/>` +
		`<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1"/>` +
		`<xf numFmtId="0" fontId="2" fillId="0" borderId="0" xfId="0" applyFont="1"/>` +
		`<xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/>` +
		`<xf numFmtId="1" fontId="0" fillId="0" borderId="1" xfId="0" applyNumberFormat="1" applyBorder="1"/>` +
		`</cellXfs></styleSheet>`
	files := []struct{ name, body string }{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Laporan" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`},
		{"xl/styles.xml", styles},
		{"xl/worksheets/sheet1.xml", sh.String()},
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(f.body)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

/* --------------------------------------- PDF --------------------------------------- */

func pdfEsc(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '—', '–':
			r = '-'
		case '’', '‘':
			r = '\''
		case '“', '”':
			r = '"'
		case '…':
			b.WriteString("...")
			continue
		case '→':
			b.WriteString("->")
			continue
		case '≤':
			b.WriteString("<=")
			continue
		case '≥':
			b.WriteString(">=")
			continue
		case '✔':
			r = 'v'
		case '✘':
			r = 'x'
		case '\n', '\r', '\t':
			r = ' '
		}
		switch {
		case r == '(' || r == ')' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 32:
		case r < 127:
			b.WriteRune(r)
		case r <= 255:
			fmt.Fprintf(&b, "\\%03o", r)
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}

func pdfLen(s string) int { return len([]rune(strings.TrimSpace(s))) }

func pdfBytes(res *biResult, who string) []byte {
	const pw, ph, mg, fs, rowH = 842.0, 595.0, 30.0, 8.0, 13.0
	cw := 0.52 * fs
	var pages []*strings.Builder
	var cur *strings.Builder
	var y float64
	newPage := func() {
		cur = &strings.Builder{}
		pages = append(pages, cur)
		y = ph - mg
	}
	text := func(x, yy, size float64, bold bool, s string) {
		f := "F1"
		if bold {
			f = "F2"
		}
		fmt.Fprintf(cur, "BT /%s %.1f Tf %.1f %.1f Td (%s) Tj ET\n", f, size, x, yy, pdfEsc(s))
	}
	newPage()
	text(mg, y-12, 14, true, res.Title)
	y -= 22
	text(mg, y-8, fs, false, paramLine(res))
	y -= 11
	text(mg, y-8, fs, false, metaLine(res, who))
	y -= 16
	for _, kv := range res.Summary {
		text(mg, y-8, fs, true, kv.Label+": ")
		text(mg+190, y-8, fs, false, cellText(biCol{Type: kv.Type}, kv.Value))
		y -= 11
	}
	if len(res.Summary) > 0 {
		y -= 6
	}
	n := len(res.Columns)
	widths := make([]float64, n)
	var sum float64
	for i, c := range res.Columns {
		w := float64(pdfLen(c.Label))*cw + 10
		for _, r := range res.Rows {
			if l := float64(pdfLen(cellText(c, r[c.Key])))*cw + 10; l > w {
				w = l
			}
		}
		widths[i] = math.Min(w, 200)
		sum += widths[i]
	}
	avail := pw - 2*mg
	if sum > avail && sum > 0 {
		f := avail / sum
		for i := range widths {
			widths[i] = math.Max(widths[i]*f, 28)
		}
	}
	header := func() {
		x := mg
		var tw float64
		for _, w := range widths {
			tw += w
		}
		fmt.Fprintf(cur, "0.85 g %.1f %.1f %.1f %.1f re f 0 g\n", mg, y-rowH, tw, rowH)
		for i, c := range res.Columns {
			text(x+3, y-9, fs, true, trunc(c.Label, int((widths[i]-6)/cw)))
			x += widths[i]
		}
		y -= rowH
	}
	if n > 0 {
		header()
	}
	for _, r := range res.Rows {
		if y-rowH < mg+18 {
			newPage()
			header()
		}
		x := mg
		for i, c := range res.Columns {
			s := trunc(cellText(c, r[c.Key]), int((widths[i]-6)/cw))
			tx := x + 3
			if c.Type == "money" || c.Type == "int" || c.Type == "num" || c.Type == "pct" {
				tx = x + widths[i] - 3 - float64(pdfLen(s))*cw
			}
			text(tx, y-9, fs, false, s)
			x += widths[i]
		}
		fmt.Fprintf(cur, "0.8 G 0.4 w %.1f %.1f m %.1f %.1f l S\n", mg, y-rowH, pw-mg, y-rowH)
		y -= rowH
	}
	if len(res.Rows) == 0 {
		text(mg+3, y-9, fs, false, "Tidak ada data pada parameter ini.")
		y -= rowH
	}
	for _, nt := range res.Notes {
		if y-rowH < mg+18 {
			newPage()
		}
		y -= 4
		text(mg, y-8, fs, false, "Catatan: "+trunc(nt, 170))
		y -= 11
	}
	if res.Truncated {
		text(mg, y-8, fs, false, "Catatan: data dipotong karena melebihi batas baris.")
	}
	var out bytes.Buffer
	offs := []int{}
	obj := func(body string) {
		offs = append(offs, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offs), body)
	}
	out.WriteString("%PDF-1.4\n")
	kids := make([]string, len(pages))
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 5+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	for i, pg := range pages {
		fmt.Fprintf(pg, "BT /F1 7 Tf %.1f 15 Td (Halaman %d/%d - %s) Tj ET\n", mg, i+1, len(pages), pdfEsc(trunc(res.Title, 80)))
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.0f %.0f] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>", pw, ph, 6+2*i))
		body := pg.String()
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(body), body))
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, xref)
	return out.Bytes()
}

func trunc(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if n < 3 {
		n = 3
	}
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-2]) + ".."
}

func csvBytes(res *biResult) []byte {
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	hdr := make([]string, len(res.Columns))
	for i, c := range res.Columns {
		hdr[i] = c.Label
	}
	_ = w.Write(hdr)
	for _, r := range res.Rows {
		rec := make([]string, len(res.Columns))
		for i, c := range res.Columns {
			v := r[c.Key]
			if c.Type != "text" && c.Type != "date" && isNum(v) {
				rec[i] = strconv.FormatFloat(toFloat(v), 'f', -1, 64)
			} else {
				rec[i] = cellText(c, v)
			}
		}
		_ = w.Write(rec)
	}
	w.Flush()
	return buf.Bytes()
}

// renderReport menghasilkan file dari hasil laporan.
func renderReport(res *biResult, format, who string, maxRows int) ([]byte, string, string, error) {
	if maxRows > 0 && len(res.Rows) > maxRows {
		cp := *res
		cp.Rows, cp.Truncated = res.Rows[:maxRows], true
		res = &cp
	}
	switch format {
	case "xlsx":
		b, err := xlsxBytes(res, who)
		return b, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "xlsx", err
	case "pdf":
		return pdfBytes(res, who), "application/pdf", "pdf", nil
	case "csv":
		return csvBytes(res), "text/csv; charset=utf-8", "csv", nil
	}
	return nil, "", "", fmt.Errorf("format harus xlsx, pdf, atau csv")
}

func fileSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

/* ------------------------------------ ekspor manual ------------------------------------ */

func (h *Handler) logRun(ctx context.Context, d map[string]any) string {
	d["at"] = time.Now()
	ref, _, err := h.FS.Collection(colBiRuns).Add(ctx, d)
	if err != nil {
		return ""
	}
	return ref.ID
}

func writeFile(w http.ResponseWriter, data []byte, mime, name string) {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// ExportReport: GET /api/bi/reports/{id}/export?format=xlsx|pdf|csv&...parameter laporan
func (h *Handler) ExportReport(w http.ResponseWriter, r *http.Request) {
	rep := biFind(r.PathValue("id"))
	if rep == nil {
		writeError(w, http.StatusNotFound, "laporan tidak ditemukan")
		return
	}
	u := middleware.FromContext(r.Context())
	if !h.reportAllowed(r.Context(), u, rep) {
		writeError(w, http.StatusForbidden, "akses ditolak: Anda tidak memiliki izin atas data sumber laporan ini")
		return
	}
	format := strings.ToLower(r.URL.Query().Get("format"))
	name, _ := h.userIdentity(r.Context(), u)
	s, err := h.loadBiSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	log := map[string]any{"scheduleId": "", "reportId": rep.ID, "reportTitle": rep.Title, "format": format, "trigger": "manual", "byName": name, "createdBy": u.UID}
	res, err := h.runReport(r.Context(), rep, queryParams(r))
	if err != nil {
		log["status"], log["error"] = "failed", err.Error()
		h.logRun(r.Context(), log)
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	data, mime, ext, err := renderReport(res, format, name, s.MaxExportRows)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	fn := fileSlug(rep.ID) + "-" + ymd(todayWIB()) + "." + ext
	log["status"], log["fileName"], log["size"], log["rowCount"] = "success", fn, int64(len(data)), int64(len(res.Rows))
	h.logRun(r.Context(), log)
	writeFile(w, data, mime, fn)
}

// ExportPublished: GET /api/bi/published/{id}/export?format= — dari snapshot laporan keuangan yang diterbitkan.
func (h *Handler) ExportPublished(w http.ResponseWriter, r *http.Request) {
	_, d, ok := h.loadDoc(w, r, colBiPublished, "laporan tidak ditemukan")
	if !ok {
		return
	}
	var res biResult
	if err := json.Unmarshal([]byte(strField(d, "resultJson")), &res); err != nil {
		writeError(w, http.StatusInternalServerError, "snapshot laporan rusak")
		return
	}
	u := middleware.FromContext(r.Context())
	name, _ := h.userIdentity(r.Context(), u)
	res.Title = strField(d, "reportNumber") + " — " + res.Title + " (" + strField(d, "status") + ")"
	s, err := h.loadBiSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	data, mime, ext, err := renderReport(&res, strings.ToLower(r.URL.Query().Get("format")), name, s.MaxExportRows)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeFile(w, data, mime, fileSlug(strField(d, "reportNumber"))+"."+ext)
}

// ExportConfig: GET /api/bi/export-config
func (h *Handler) ExportConfig(w http.ResponseWriter, r *http.Request) {
	s, err := h.loadBiSettings(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"emailConfigured": os.Getenv("SMTP_HOST") != "", "maxRows": s.MaxExportRows, "schedulerEnabled": s.SchedulerEnabled, "formats": []string{"xlsx", "pdf", "csv"}})
}

/* -------------------------------------- email -------------------------------------- */

func sendMail(to, subject, body, attName, mime string, att []byte) error {
	host, port := os.Getenv("SMTP_HOST"), firstNonEmpty(os.Getenv("SMTP_PORT"), "587")
	if host == "" {
		return fmt.Errorf("SMTP belum dikonfigurasi (set SMTP_HOST, SMTP_PORT, SMTP_USER, SMTP_PASS, SMTP_FROM)")
	}
	from := firstNonEmpty(os.Getenv("SMTP_FROM"), os.Getenv("SMTP_USER"))
	if from == "" {
		return fmt.Errorf("SMTP_FROM belum diisi")
	}
	boundary := "bi-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	var m bytes.Buffer
	fmt.Fprintf(&m, "From: %s\r\nTo: %s\r\nSubject: =?UTF-8?B?%s?=\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=%s\r\n\r\n", from, to, base64.StdEncoding.EncodeToString([]byte(subject)), boundary)
	fmt.Fprintf(&m, "--%s\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n", boundary, wrap76(base64.StdEncoding.EncodeToString([]byte(body))))
	if att != nil {
		fmt.Fprintf(&m, "--%s\r\nContent-Type: %s; name=\"%s\"\r\nContent-Disposition: attachment; filename=\"%s\"\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n", boundary, mime, attName, attName, wrap76(base64.StdEncoding.EncodeToString(att)))
	}
	fmt.Fprintf(&m, "--%s--\r\n", boundary)
	var auth smtp.Auth
	if u := os.Getenv("SMTP_USER"); u != "" {
		auth = smtp.PlainAuth("", u, os.Getenv("SMTP_PASS"), host)
	}
	return smtp.SendMail(host+":"+port, auth, from, []string{to}, m.Bytes())
}

func wrap76(s string) string {
	var b strings.Builder
	for len(s) > 76 {
		b.WriteString(s[:76] + "\r\n")
		s = s[76:]
	}
	return b.String() + s
}

/* -------------------------------------- jadwal -------------------------------------- */

func computeNextRun(freq, hhmm string, weekday, monthDay int, after time.Time) time.Time {
	hh, mm := 8, 0
	fmt.Sscanf(hhmm, "%d:%d", &hh, &mm)
	a := after.In(wibLoc)
	cand := time.Date(a.Year(), a.Month(), a.Day(), hh, mm, 0, 0, wibLoc)
	switch freq {
	case "weekly":
		wd := int(cand.Weekday())
		if wd == 0 {
			wd = 7
		}
		cand = cand.AddDate(0, 0, (weekday-wd+7)%7)
		if !cand.After(a) {
			cand = cand.AddDate(0, 0, 7)
		}
	case "monthly":
		cand = time.Date(a.Year(), a.Month(), monthDay, hh, mm, 0, 0, wibLoc)
		if !cand.After(a) {
			cand = time.Date(a.Year(), a.Month()+1, monthDay, hh, mm, 0, 0, wibLoc)
		}
	default:
		if !cand.After(a) {
			cand = cand.AddDate(0, 0, 1)
		}
	}
	return cand.UTC()
}

type scheduleInput struct {
	Name       string            `json:"name"`
	ReportID   string            `json:"reportId"`
	Params     map[string]string `json:"params"`
	Format     string            `json:"format"`
	Frequency  string            `json:"frequency"`
	Time       string            `json:"time"`
	Weekday    int               `json:"weekday"`
	MonthDay   int               `json:"monthDay"`
	Channels   []string          `json:"channels"`
	Recipients []string          `json:"recipients"`
	Active     *bool             `json:"active"`
}

func (h *Handler) buildSchedule(ctx context.Context, u *middleware.User, in *scheduleInput) (map[string]any, string) {
	in.Name, in.ReportID, in.Format, in.Frequency, in.Time = strings.TrimSpace(in.Name), strings.TrimSpace(in.ReportID), strings.ToLower(strings.TrimSpace(in.Format)), strings.TrimSpace(in.Frequency), strings.TrimSpace(in.Time)
	rep := biFind(in.ReportID)
	switch {
	case in.Name == "" || len(in.Name) > 120:
		return nil, "nama jadwal wajib (maks 120 karakter)"
	case rep == nil:
		return nil, "pilih laporan"
	case !h.reportAllowed(ctx, u, rep):
		return nil, "Anda tidak memiliki izin atas data sumber laporan ini"
	case !inStrs([]string{"xlsx", "pdf", "csv"}, in.Format):
		return nil, "format harus xlsx, pdf, atau csv"
	case !inStrs([]string{"daily", "weekly", "monthly"}, in.Frequency):
		return nil, "frekuensi harus daily, weekly, atau monthly"
	case len(in.Time) != 5 || in.Time[2] != ':':
		return nil, "waktu harus berformat HH:MM (WIB)"
	case in.Frequency == "weekly" && (in.Weekday < 1 || in.Weekday > 7):
		return nil, "hari mingguan 1 (Senin) - 7 (Minggu)"
	case in.Frequency == "monthly" && (in.MonthDay < 1 || in.MonthDay > 28):
		return nil, "tanggal bulanan 1-28"
	case len(in.Channels) == 0:
		return nil, "pilih minimal satu kanal distribusi (inbox/email)"
	}
	var hh, mm int
	if n, _ := fmt.Sscanf(in.Time, "%d:%d", &hh, &mm); n != 2 || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return nil, "waktu tidak valid"
	}
	chans := []any{}
	hasEmail := false
	for _, c := range in.Channels {
		if !inStrs([]string{"inbox", "email"}, c) {
			return nil, "kanal tidak dikenal: " + c
		}
		chans = append(chans, c)
		hasEmail = hasEmail || c == "email"
	}
	rcpt := []any{}
	seen := map[string]bool{}
	for _, e := range in.Recipients {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" || seen[e] {
			continue
		}
		if _, err := mail.ParseAddress(e); err != nil || len(e) > 150 {
			return nil, "email penerima tidak valid: " + e
		}
		seen[e] = true
		rcpt = append(rcpt, e)
	}
	if len(rcpt) > 20 || (hasEmail && len(rcpt) == 0) {
		return nil, "isi 1-20 email penerima untuk kanal email"
	}
	params := map[string]any{}
	for k, v := range in.Params {
		if v = strings.TrimSpace(v); v != "" {
			if len(k) > 40 || len(v) > 100 {
				return nil, "parameter terlalu panjang"
			}
			params[k] = v
		}
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	return map[string]any{
		"name": in.Name, "reportId": rep.ID, "reportTitle": rep.Title, "params": params, "format": in.Format, "frequency": in.Frequency, "time": in.Time, "weekday": int64(in.Weekday), "monthDay": int64(in.MonthDay),
		"channels": chans, "recipients": rcpt, "active": active, "nextRunAt": computeNextRun(in.Frequency, in.Time, in.Weekday, in.MonthDay, time.Now()),
	}, ""
}

// ListBiSchedules: GET /api/bi/schedules
func (h *Handler) ListBiSchedules(w http.ResponseWriter, r *http.Request) {
	list, err := h.listDocs(r.Context(), colBiSchedules)
	if err != nil {
		serverError(w, err)
		return
	}
	sort.SliceStable(list, func(i, j int) bool { return strField(list[i], "name") < strField(list[j], "name") })
	writeJSON(w, http.StatusOK, list)
}

// CreateSchedule: POST /api/bi/schedules (Admin)
func (h *Handler) CreateSchedule(w http.ResponseWriter, r *http.Request) {
	var in scheduleInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := middleware.FromContext(r.Context())
	d, msg := h.buildSchedule(r.Context(), u, &in)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	name, _ := h.userIdentity(r.Context(), u)
	now := time.Now()
	d["consecutiveFailures"], d["lastStatus"], d["lastError"] = int64(0), "", ""
	d["createdAt"], d["updatedAt"], d["createdBy"], d["createdByName"], d["createdByRole"], d["createdByEmail"] = now, now, u.UID, name, u.RoleName, u.Email
	ref, _, err := h.FS.Collection(colBiSchedules).Add(r.Context(), d)
	if err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusCreated)
}

// UpdateSchedule: PUT /api/bi/schedules/{id} (Admin) — mengaktifkan kembali jadwal juga mengulang hitungan gagal.
func (h *Handler) UpdateSchedule(w http.ResponseWriter, r *http.Request) {
	var in scheduleInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, _, ok := h.loadDoc(w, r, colBiSchedules, "jadwal tidak ditemukan")
	if !ok {
		return
	}
	u := middleware.FromContext(r.Context())
	d, msg := h.buildSchedule(r.Context(), u, &in)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	ups := make([]firestore.Update, 0, len(d)+4)
	for k, v := range d {
		ups = append(ups, firestore.Update{Path: k, Value: v})
	}
	ups = append(ups, firestore.Update{Path: "updatedAt", Value: time.Now()}, firestore.Update{Path: "createdByRole", Value: u.RoleName}, firestore.Update{Path: "lockedUntil", Value: firestore.Delete})
	if d["active"] == true {
		ups = append(ups, firestore.Update{Path: "consecutiveFailures", Value: int64(0)}, firestore.Update{Path: "disabledReason", Value: ""})
	}
	if _, err := ref.Update(r.Context(), ups); err != nil {
		serverError(w, err)
		return
	}
	h.writeDoc(w, r, ref, http.StatusOK)
}

// DeleteSchedule: DELETE /api/bi/schedules/{id} (Admin)
func (h *Handler) DeleteSchedule(w http.ResponseWriter, r *http.Request) {
	ref, _, ok := h.loadDoc(w, r, colBiSchedules, "jadwal tidak ditemukan")
	if !ok {
		return
	}
	if _, err := ref.Delete(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// executeSchedule membuat laporan, menyimpan file, mendistribusikan, dan mencatat hasilnya. Mengembalikan dokumen run.
func (h *Handler) executeSchedule(ctx context.Context, sch map[string]any, trigger string) map[string]any {
	start := time.Now()
	run := map[string]any{"scheduleId": strField(sch, "id"), "scheduleName": strField(sch, "name"), "reportId": strField(sch, "reportId"), "reportTitle": strField(sch, "reportTitle"), "format": strField(sch, "format"), "trigger": trigger, "deliveries": []any{}}
	fail := func(msg string) map[string]any {
		run["status"], run["error"], run["durationMs"] = "failed", msg, time.Since(start).Milliseconds()
		run["id"] = h.logRun(ctx, run)
		h.finishSchedule(ctx, sch, "failed", msg)
		return run
	}
	u := &middleware.User{UID: strField(sch, "createdBy"), Email: strField(sch, "createdByEmail"), RoleName: strField(sch, "createdByRole"), Status: "active"}
	uctx := middleware.WithUser(ctx, u)
	rep := biFind(strField(sch, "reportId"))
	if rep == nil {
		return fail("definisi laporan tidak ditemukan")
	}
	if !h.reportAllowed(uctx, u, rep) {
		return fail("pembuat jadwal tidak lagi memiliki izin atas data sumber laporan")
	}
	p := biParams{}
	for k, v := range asMap(sch["params"]) {
		if s, ok := v.(string); ok {
			p[k] = s
		}
	}
	res, err := h.runReport(uctx, rep, p)
	if err != nil {
		return fail("pembuatan laporan gagal: " + err.Error())
	}
	s, err := h.loadBiSettings(ctx)
	if err != nil {
		return fail(err.Error())
	}
	data, mime, ext, err := renderReport(res, strField(sch, "format"), "Scheduler ("+strField(sch, "createdByName")+")", s.MaxExportRows)
	if err != nil {
		return fail("pembuatan file gagal: " + err.Error())
	}
	fn := fileSlug(rep.ID) + "-" + ymd(todayWIB()) + "." + ext
	run["fileName"], run["size"], run["rowCount"] = fn, int64(len(data)), int64(len(res.Rows))
	deliveries := []any{}
	failed, ok := 0, 0
	for _, c := range anyListStr(sch["channels"]) {
		switch c {
		case "inbox":
			deliveries = append(deliveries, map[string]any{"channel": "inbox", "to": "Inbox aplikasi", "status": "delivered"})
			ok++
		case "email":
			for _, to := range anyListStr(sch["recipients"]) {
				subj := fmt.Sprintf("[Laporan] %s — %s", rep.Title, ymd(todayWIB()))
				body := fmt.Sprintf("Laporan terjadwal \"%s\" terlampir (%s).\n%s\n\nDibuat otomatis oleh sistem ERP.", strField(sch, "name"), fn, paramLine(res))
				d := map[string]any{"channel": "email", "to": to}
				if err := sendMail(to, subj, body, fn, mime, data); err != nil {
					d["status"], d["error"] = "failed", err.Error()
					failed++
				} else {
					d["status"] = "delivered"
					ok++
				}
				deliveries = append(deliveries, d)
			}
		}
	}
	run["deliveries"] = deliveries
	status := "success"
	switch {
	case failed > 0 && ok == 0:
		status = "failed"
		run["error"] = "seluruh pengiriman gagal"
	case failed > 0:
		status = "partial"
		run["error"] = fmt.Sprintf("%d pengiriman gagal", failed)
	}
	run["status"], run["durationMs"] = status, time.Since(start).Milliseconds()
	id := h.logRun(ctx, run)
	run["id"] = id
	if id != "" && len(data) <= 900_000 {
		_, _ = h.FS.Collection(colBiFiles).Doc(id).Set(ctx, map[string]any{"runId": id, "name": fn, "mime": mime, "data": data, "at": time.Now()})
	} else if id != "" {
		_, _ = h.FS.Collection(colBiRuns).Doc(id).Update(ctx, []firestore.Update{{Path: "fileStored", Value: false}})
	}
	h.finishSchedule(ctx, sch, status, strField(run, "error"))
	return run
}

// finishSchedule memperbarui hitungan gagal, jadwal berikutnya, dan menonaktifkan jadwal yang terus gagal.
func (h *Handler) finishSchedule(ctx context.Context, sch map[string]any, status, errMsg string) {
	id := strField(sch, "id")
	if badID(id) {
		return
	}
	s, _ := h.loadBiSettings(ctx)
	fails := toInt(sch["consecutiveFailures"])
	if status == "failed" {
		fails++
	} else {
		fails = 0
	}
	ups := []firestore.Update{
		{Path: "lastRunAt", Value: time.Now()}, {Path: "lastStatus", Value: status}, {Path: "lastError", Value: errMsg}, {Path: "consecutiveFailures", Value: fails},
		{Path: "nextRunAt", Value: computeNextRun(strField(sch, "frequency"), strField(sch, "time"), int(toInt(sch["weekday"])), int(toInt(sch["monthDay"])), time.Now())},
		{Path: "lockedUntil", Value: firestore.Delete},
	}
	if int(fails) >= s.MaxFailures && s.MaxFailures > 0 {
		ups = append(ups, firestore.Update{Path: "active", Value: false}, firestore.Update{Path: "disabledReason", Value: fmt.Sprintf("Dinonaktifkan otomatis setelah %d kegagalan berturut-turut: %s", fails, errMsg)})
	}
	_, _ = h.FS.Collection(colBiSchedules).Doc(id).Update(ctx, ups)
}

// claimSchedule mengunci jadwal agar hanya satu instance yang menjalankannya.
func (h *Handler) claimSchedule(ctx context.Context, id string, force bool) (map[string]any, bool) {
	ref := h.FS.Collection(colBiSchedules).Doc(id)
	var out map[string]any
	err := h.FS.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err != nil {
			return err
		}
		d := snap.Data()
		now := time.Now()
		if lu, ok := d["lockedUntil"].(time.Time); ok && lu.After(now) {
			return fmt.Errorf("terkunci")
		}
		if !force {
			if d["active"] != true {
				return fmt.Errorf("nonaktif")
			}
			if nr, ok := d["nextRunAt"].(time.Time); !ok || nr.After(now) {
				return fmt.Errorf("belum waktunya")
			}
		}
		d["id"] = snap.Ref.ID
		out = d
		return tx.Update(ref, []firestore.Update{{Path: "lockedUntil", Value: now.Add(15 * time.Minute)}})
	})
	return out, err == nil
}

// RunDueSchedules menjalankan seluruh jadwal aktif yang sudah jatuh tempo. Mengembalikan jumlah yang dijalankan.
func (h *Handler) RunDueSchedules(ctx context.Context) (int, error) {
	list, err := h.listDocs(ctx, colBiSchedules)
	if err != nil {
		return 0, err
	}
	n := 0
	now := time.Now()
	for _, s := range list {
		if s["active"] != true {
			continue
		}
		if nr, ok := s["nextRunAt"].(time.Time); !ok || nr.After(now) {
			continue
		}
		if sch, ok := h.claimSchedule(ctx, strField(s, "id"), false); ok {
			h.executeSchedule(ctx, sch, "scheduler")
			n++
		}
	}
	return n, nil
}

// StartScheduler menjalankan pemeriksaan jadwal setiap menit (dalam proses). Untuk Cloud Run, jaga minimal 1 instance
// atau panggil POST /api/bi/schedules/run-due secara berkala dari penjadwal eksternal.
func (h *Handler) StartScheduler() {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for range t.C {
			func() {
				defer func() { _ = recover() }()
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
				defer cancel()
				if s, err := h.loadBiSettings(ctx); err == nil && s.SchedulerEnabled {
					_, _ = h.RunDueSchedules(ctx)
				}
			}()
		}
	}()
}

// RunDue: POST /api/bi/schedules/run-due (Admin)
func (h *Handler) RunDue(w http.ResponseWriter, r *http.Request) {
	if _, ok := noteFromBody(w, r, false); !ok {
		return
	}
	n, err := h.RunDueSchedules(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ran": int64(n)})
}

// RunScheduleNow: POST /api/bi/schedules/{id}/run (Admin) — jalankan sekarang tanpa menunggu jadwal.
func (h *Handler) RunScheduleNow(w http.ResponseWriter, r *http.Request) {
	if _, ok := noteFromBody(w, r, false); !ok {
		return
	}
	sch, ok := h.claimSchedule(r.Context(), r.PathValue("id"), true)
	if !ok {
		writeError(w, http.StatusConflict, "jadwal tidak ditemukan atau sedang berjalan")
		return
	}
	writeJSON(w, http.StatusOK, h.executeSchedule(r.Context(), sch, "manual"))
}

// ListRuns: GET /api/bi/runs?scheduleId=&status= — log pembuatan & pengiriman (200 terbaru).
func (h *Handler) ListRuns(w http.ResponseWriter, r *http.Request) {
	sid, st := r.URL.Query().Get("scheduleId"), r.URL.Query().Get("status")
	list, err := h.listDocs(r.Context(), colBiRuns)
	if err != nil {
		serverError(w, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		if (sid == "" || strField(d, "scheduleId") == sid) && (st == "" || strField(d, "status") == st) {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, _ := out[i]["at"].(time.Time)
		b, _ := out[j]["at"].(time.Time)
		return a.After(b)
	})
	if len(out) > 200 {
		out = out[:200]
	}
	writeJSON(w, http.StatusOK, out)
}

// DownloadRun: GET /api/bi/runs/{id}/download
func (h *Handler) DownloadRun(w http.ResponseWriter, r *http.Request) {
	snap, err := h.FS.Collection(colBiFiles).Doc(r.PathValue("id")).Get(r.Context())
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "file tidak tersimpan (terlalu besar atau run manual); jalankan ulang laporannya")
			return
		}
		serverError(w, err)
		return
	}
	d := snap.Data()
	data, _ := d["data"].([]byte)
	writeFile(w, data, firstNonEmpty(strField(d, "mime"), "application/octet-stream"), strField(d, "name"))
}

// RetryRun: POST /api/bi/runs/{id}/retry (Admin) — mengulang pembuatan/pengiriman dari run yang gagal.
func (h *Handler) RetryRun(w http.ResponseWriter, r *http.Request) {
	if _, ok := noteFromBody(w, r, false); !ok {
		return
	}
	_, run, ok := h.loadDoc(w, r, colBiRuns, "run tidak ditemukan")
	if !ok {
		return
	}
	if strField(run, "scheduleId") == "" {
		writeError(w, http.StatusConflict, "run manual tidak dapat diulang; ekspor ulang dari laporan")
		return
	}
	sch, ok := h.claimSchedule(r.Context(), strField(run, "scheduleId"), true)
	if !ok {
		writeError(w, http.StatusConflict, "jadwal tidak ditemukan atau sedang berjalan")
		return
	}
	writeJSON(w, http.StatusOK, h.executeSchedule(r.Context(), sch, "retry"))
}

// ScheduleHealth: GET /api/bi/schedules/health — ringkasan pemantauan (7 hari terakhir).
func (h *Handler) ScheduleHealth(w http.ResponseWriter, r *http.Request) {
	runs, err := h.listDocs(r.Context(), colBiRuns)
	if err != nil {
		serverError(w, err)
		return
	}
	scs, err := h.listDocs(r.Context(), colBiSchedules)
	if err != nil {
		serverError(w, err)
		return
	}
	cut := time.Now().AddDate(0, 0, -7)
	var ok, partial, failed int64
	for _, d := range runs {
		if at, _ := d["at"].(time.Time); at.Before(cut) || strField(d, "scheduleId") == "" {
			continue
		}
		switch strField(d, "status") {
		case "success":
			ok++
		case "partial":
			partial++
		case "failed":
			failed++
		}
	}
	var active, disabled int64
	for _, s := range scs {
		if s["active"] == true {
			active++
		} else {
			disabled++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"success7d": ok, "partial7d": partial, "failed7d": failed, "activeSchedules": active, "disabledSchedules": disabled, "emailConfigured": os.Getenv("SMTP_HOST") != ""})
}

func init() {
	biReports = append(biReports, biReport{ID: "kpi-scorecard", Title: "Scorecard KPI", Category: "kpi", Description: "Seluruh KPI aktif: nilai, target, pencapaian, perubahan vs periode sebelumnya, dan status.",
		Params: []biParam{periodSelect()},
		Run: func(h *Handler, ctx context.Context, p biParams) (*biResult, error) {
			s, err := h.loadBiSettings(ctx)
			if err != nil {
				return nil, err
			}
			kpis, err := h.listDocs(ctx, colBiKpis)
			if err != nil {
				return nil, err
			}
			rows := []map[string]any{}
			counts := map[string]int{}
			for _, k := range kpis {
				if k["active"] == false {
					continue
				}
				from, to := kpiRange(strField(k, "periodType"), ymd(todayWIB()))
				if p["from"] != "" && p["to"] != "" {
					from, to = p["from"], p["to"]
				}
				ev, _, err := h.evalKPI(ctx, k, from, to, s, true)
				if err != nil {
					rows = append(rows, map[string]any{"code": strField(k, "code"), "name": strField(k, "name"), "status": "error: " + err.Error()})
					continue
				}
				c := biCol{Type: ev.Unit}
				counts[ev.Status]++
				rows = append(rows, map[string]any{"code": ev.Code, "name": ev.Name, "category": ev.Category, "value": cellText(c, ev.Value), "target": cellText(c, ev.Target), "achievement": ev.AchievementPct, "change": ev.ChangePct, "status": ev.Status, "owner": ev.Owner})
			}
			return &biResult{Columns: []biCol{bcol("code", "Kode", "text"), bcol("name", "KPI", "text"), bcol("category", "Kategori", "text"), bcol("value", "Nilai", "text"), bcol("target", "Target", "text"), bcol("achievement", "Pencapaian", "pct"), bcol("change", "vs periode lalu", "pct"), bcol("status", "Status", "text"), bcol("owner", "Pemilik", "text")},
				Rows: rows, Summary: []biKV{bkv("Hijau", counts["green"], "int"), bkv("Kuning", counts["amber"], "int"), bkv("Merah", counts["red"], "int"), bkv("Tanpa data/target", counts["nodata"]+counts["notarget"], "int")}}, nil
		}})
}
