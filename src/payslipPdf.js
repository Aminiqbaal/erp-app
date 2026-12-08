import { PDFDocument, StandardFonts, rgb } from 'pdf-lib';

const num = (n) => Number(n || 0).toLocaleString('id-ID', { maximumFractionDigits: 2 });
const rp = (n) => `Rp ${num(n)}`;
const GRAY = rgb(0.4, 0.4, 0.4);
const DARK = rgb(0.1, 0.1, 0.1);
const ACCENT = rgb(0.17, 0.4, 0.75);
const LINE = rgb(0.82, 0.82, 0.82);
const MONTHS = ['Januari', 'Februari', 'Maret', 'April', 'Mei', 'Juni', 'Juli', 'Agustus', 'September', 'Oktober', 'November', 'Desember'];
const periodLabel = (p) => { const [y, m] = (p || '').split('-'); return m ? `${MONTHS[+m - 1]} ${y}` : p; };

/** Susun baris pendapatan & potongan dari satu item payroll (sama dengan perhitungan server). */
export function payslipLines(it) {
  const earnings = [['Gaji pokok', it.baseSalary], ['Tunjangan tetap', it.allowanceTotal], ['Lembur', it.overtimePay], ['Bonus / pendapatan lain', it.bonus]]
    .filter(([l, v], i) => i === 0 || v > 0);
  const deductions = [
    [`Potongan alpha (${it.absentDays || 0} hari)`, it.absentDeduction], [`Potongan cuti tanpa gaji (${it.unpaidLeaveDays || 0} hari)`, it.unpaidLeaveDeduction],
    ['Potongan keterlambatan', it.lateDeduction], ...(it.rules || []).map((r) => [r.name, r.amount]), ['PPh 21 (estimasi)', it.tax],
    ['Potongan tetap', it.fixedDeduction], ['Potongan lain', it.otherDeduction], ['Cicilan kas bon', it.cashAdvanceDeduction],
  ].filter(([, v]) => v > 0);
  const totalEarn = earnings.reduce((a, [, v]) => a + (v || 0), 0);
  const totalDed = deductions.reduce((a, [, v]) => a + (v || 0), 0);
  return { earnings, deductions, totalEarn, totalDed };
}

/**
 * Slip gaji PDF, 1 halaman per entri.
 * entries: [{ item, period, paymentDate, employee: {employeeNo, name, position}, departmentName }]
 * opts: { companyName, companyAddress }
 */
export async function generatePayslipsPdf(entries, opts = {}) {
  const doc = await PDFDocument.create();
  const font = await doc.embedFont(StandardFonts.Helvetica);
  const bold = await doc.embedFont(StandardFonts.HelveticaBold);
  const allowed = new Set(font.getCharacterSet());
  const safe = (s) => Array.from(String(s ?? '')).map((c) => (allowed.has(c.codePointAt(0)) ? c : '?')).join('');
  const W = 595.28, H = 841.89, M = 40, CW = W - M * 2;

  for (const e of entries) {
    const it = e.item;
    const page = doc.addPage([W, H]);
    const text = (s, x, y, size = 9.5, f = font, color = DARK, align = 'left', w = 0) => {
      const t = safe(s);
      let px = x;
      if (align === 'right') px = x + w - f.widthOfTextAtSize(t, size);
      else if (align === 'center') px = x + (w - f.widthOfTextAtSize(t, size)) / 2;
      page.drawText(t, { x: px, y: H - y - size, size, font: f, color });
    };
    const hline = (y, x1 = M, x2 = M + CW, t = 0.6, c = LINE) => page.drawLine({ start: { x: x1, y: H - y }, end: { x: x2, y: H - y }, thickness: t, color: c });

    let y = M;
    text(opts.companyName || 'Perusahaan', M, y, 14, bold);
    if (opts.companyAddress) text(opts.companyAddress.split('\n')[0], M, y + 19, 8.5, font, GRAY);
    text('SLIP GAJI', M, y, 20, bold, ACCENT, 'right', CW);
    text(`Periode ${periodLabel(e.period)}`, M, y + 26, 10, font, GRAY, 'right', CW);
    y += 46;
    hline(y, M, M + CW, 1.5, ACCENT);
    y += 14;

    const left = [['No. Pegawai', e.employee?.employeeNo || it.employeeNo], ['Nama', it.name], ['Jabatan', e.employee?.position || it.position], ['Departemen', e.departmentName || '-']];
    const right = [['Rekening', it.bankAccount ? `${it.bankName} ${it.bankAccount}` : '-'], ['Status PTKP', it.ptkp || '-'], ['Tanggal bayar', e.paymentDate || '-'], ['Hari kerja periode', `${it.workDays}`]];
    left.forEach(([k, v], i) => { text(k, M, y + i * 15, 9, font, GRAY); text(`: ${v}`, M + 85, y + i * 15, 9.5, bold); });
    right.forEach(([k, v], i) => { text(k, M + CW / 2 + 10, y + i * 15, 9, font, GRAY); text(`: ${v}`, M + CW / 2 + 100, y + i * 15, 9.5, bold); });
    y += 70;

    const { earnings, deductions, totalEarn, totalDed } = payslipLines(it);
    const colW = CW / 2 - 8;
    const xR = M + CW / 2 + 8;
    page.drawRectangle({ x: M, y: H - y - 18, width: colW, height: 18, color: ACCENT });
    page.drawRectangle({ x: xR, y: H - y - 18, width: colW, height: 18, color: ACCENT });
    text('PENDAPATAN', M + 6, y + 4, 9.5, bold, rgb(1, 1, 1));
    text('POTONGAN', xR + 6, y + 4, 9.5, bold, rgb(1, 1, 1));
    y += 24;
    const rows = Math.max(earnings.length, deductions.length);
    for (let i = 0; i < rows; i++) {
      if (earnings[i]) { text(earnings[i][0], M + 6, y + i * 16, 9); text(rp(earnings[i][1]), M, y + i * 16, 9, font, DARK, 'right', colW - 6); }
      if (deductions[i]) { text(deductions[i][0], xR + 6, y + i * 16, 9); text(rp(deductions[i][1]), xR, y + i * 16, 9, font, DARK, 'right', colW - 6); }
    }
    y += rows * 16 + 4;
    hline(y, M, M + colW, 0.8, DARK); hline(y, xR, xR + colW, 0.8, DARK);
    text('Total pendapatan', M + 6, y + 5, 9.5, bold); text(rp(totalEarn), M, y + 5, 9.5, bold, DARK, 'right', colW - 6);
    text('Total potongan', xR + 6, y + 5, 9.5, bold); text(rp(totalDed), xR, y + 5, 9.5, bold, DARK, 'right', colW - 6);
    y += 34;

    page.drawRectangle({ x: M, y: H - y - 34, width: CW, height: 34, color: rgb(0.93, 0.96, 1), borderColor: ACCENT, borderWidth: 1 });
    text('GAJI BERSIH (Take Home Pay)', M + 12, y + 11, 11, bold, ACCENT);
    text(rp(it.net), M, y + 9, 14, bold, ACCENT, 'right', CW - 12);
    y += 52;

    text('Rekap kehadiran', M, y, 10, bold, ACCENT);
    y += 16;
    const att = [['Hari kerja terjadwal', it.scheduledDays], ['Hadir', it.presentDays], ['Alpha', it.absentDays], ['Cuti berbayar', it.paidLeaveDays],
      ['Cuti tanpa gaji', it.unpaidLeaveDays], ['Terlambat (menit)', it.lateMinutes], ['Lembur (jam)', ((it.overtimeMinutes || 0) / 60).toFixed(1)]];
    att.forEach(([k, v], i) => {
      const cx = M + (i % 4) * (CW / 4);
      const cy = y + Math.floor(i / 4) * 28;
      text(k, cx, cy, 8, font, GRAY);
      text(String(v ?? 0), cx, cy + 11, 11, bold);
    });
    y += 66;
    if (it.fraction < 1) { text(`Gaji dihitung prorata ${Math.round(it.fraction * 100)}% (${it.employedDays} dari ${it.workDays} hari kerja).`, M, y, 8.5, font, GRAY); y += 14; }
    if (it.note) { text(`Catatan: ${it.note}`, M, y, 8.5, font, GRAY); }

    text('Dokumen ini dihasilkan oleh sistem dan bersifat rahasia. PPh 21 merupakan estimasi sederhana.', M, H - 40, 7.5, font, GRAY);
  }
  doc.getPages().forEach((p, i, all) => {
    const t = `Halaman ${i + 1} / ${all.length}`;
    p.drawText(t, { x: W - M - font.widthOfTextAtSize(t, 7.5), y: 30, size: 7.5, font, color: GRAY });
  });
  doc.setTitle('Slip Gaji');
  doc.setProducer('ERP System');
  return doc.save();
}

/** Unduh bytes PDF di browser. */
export function downloadPdfBytes(bytes, filename) {
  const url = URL.createObjectURL(new Blob([bytes], { type: 'application/pdf' }));
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 2000);
}
