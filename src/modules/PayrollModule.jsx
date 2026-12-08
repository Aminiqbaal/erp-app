import React, { useState, useEffect } from 'react';
import { api } from '../api';
import { auth } from '../firebase';
import { rupiah, StatusBadge, btn, TabBar, Field, inputStyle, panel, downloadCsv, fmtDate, monthNow, todayStr, isHRRole, LinesEditor } from '../components/hrShared';
import { generatePayslipsPdf, downloadPdfBytes } from '../payslipPdf';

const numIn = { width: '95px', padding: '4px', boxSizing: 'border-box', textAlign: 'right' };
const STATUS_HELP = {
  draft: 'Draft: periksa anomali, isi bonus/potongan lain, lalu ajukan approval.',
  submitted: 'Diajukan: menunggu persetujuan Manager/Super Admin.',
  approved: 'Disetujui: lakukan pembayaran (unduh file bank), lalu catat pembayaran.',
  paid: 'Dibayar: slip gaji terbit. Tutup periode untuk membuat jurnal payroll.',
  closed: 'Ditutup: periode final, jurnal sudah dibuat.',
};

/**
 * Payroll & Benefits: struktur gaji, aturan perhitungan, dan payroll per periode dengan alur
 * draft -> diajukan -> disetujui -> dibayar -> ditutup (jurnal).
 */
export default function PayrollModule({ role }) {
  const myUid = auth.currentUser?.uid;
  const isHR = isHRRole(role);
  const isApprover = role === 'manager' || role === 'super_admin';
  const [tab, setTab] = useState('runs');
  const [payrolls, setPayrolls] = useState([]);
  const [depts, setDepts] = useState([]);
  const [period, setPeriod] = useState(monthNow());
  const [detail, setDetail] = useState(null);
  const [edits, setEdits] = useState({});
  const [busy, setBusy] = useState(false);

  const loadList = () => api.get('/payrolls').then(setPayrolls).catch((e) => console.error(e));
  useEffect(() => { loadList(); api.get('/departments').then(setDepts).catch(() => {}); }, []);
  const deptName = (id) => depts.find((d) => d.id === id)?.name || '-';

  const open = (doc) => {
    if (!doc.totals || !Array.isArray(doc.items) || (doc.items[0] && !doc.items[0].employeeId)) {
      alert('Payroll periode ini dibuat dengan versi lama (sebelum Employee Database) dan tidak dapat dibuka di tampilan baru. Datanya tetap tersimpan.');
      return;
    }
    setDetail(doc);
    setEdits(Object.fromEntries((doc.items || []).map((i) => [i.employeeId, { bonus: String(i.bonus), otherDeduction: String(i.otherDeduction), note: i.note || '' }])));
  };
  const run = async (fn, okMsg) => {
    setBusy(true);
    try { const r = await fn(); if (okMsg) alert(okMsg); await loadList(); return r; } catch (error) { alert(error.message); return null; } finally { setBusy(false); }
  };
  const reopen = async (id) => { const d = await api.get(`/payrolls/${id}`); open(d); };

  const create = async () => {
    if (!/^\d{4}-\d{2}$/.test(period)) return alert('Pilih periode.');
    const d = await run(() => api.post('/payrolls', { period }));
    if (d) open(d);
  };
  const itemsPayload = () => detail.items.map((i) => ({ employeeId: i.employeeId, bonus: Number(edits[i.employeeId]?.bonus) || 0, otherDeduction: Number(edits[i.employeeId]?.otherDeduction) || 0, note: edits[i.employeeId]?.note || '' }));
  const save = async () => { const d = await run(() => api.put(`/payrolls/${detail.id}`, { items: itemsPayload() }), 'Tersimpan & dihitung ulang.'); if (d !== null) await reopen(detail.id); };
  const submit = async () => {
    const t = detail.totals || {};
    if (t.warnings > 0 && !window.confirm(`Ada ${t.warnings} peringatan anomali. Sudah diperiksa dan ingin tetap mengajukan?`)) return;
    await run(() => api.put(`/payrolls/${detail.id}`, { items: itemsPayload() }));
    const d = await run(() => api.post(`/payrolls/${detail.id}/submit`, { confirmWarnings: true }), 'Payroll diajukan untuk approval.');
    if (d !== null) await reopen(detail.id);
  };
  const approve = async () => { if (window.confirm(`Setujui payroll ${detail.period}?`)) { await run(() => api.post(`/payrolls/${detail.id}/approve`, {})); await reopen(detail.id); } };
  const reject = async () => {
    const n = window.prompt('Alasan menolak payroll:');
    if (n === null) return;
    if (!n.trim()) return alert('Alasan wajib diisi.');
    await run(() => api.post(`/payrolls/${detail.id}/reject`, { note: n })); await reopen(detail.id);
  };
  const pay = async () => {
    const date = window.prompt('Tanggal pembayaran (YYYY-MM-DD):', todayStr());
    if (date === null) return;
    const reference = window.prompt('Referensi pembayaran / batch bank (opsional):', '') ?? '';
    if (!window.confirm('Catat pembayaran? Cicilan kas bon akan dipotong dari saldo dan tidak bisa dibatalkan.')) return;
    const d = await run(() => api.post(`/payrolls/${detail.id}/pay`, { paymentDate: date, reference }), 'Pembayaran dicatat. Slip gaji terbit.');
    if (d !== null) await reopen(detail.id);
  };
  const close = async () => { if (window.confirm('Tutup periode dan buat jurnal payroll?')) { const d = await run(() => api.post(`/payrolls/${detail.id}/close`, {}), 'Periode ditutup, jurnal dibuat.'); if (d !== null) await reopen(detail.id); } };
  const remove = async () => { if (window.confirm(`Hapus draft ${detail.period}?`)) { await run(() => api.del(`/payrolls/${detail.id}`)); setDetail(null); } };

  /* ---- ekspor ---- */
  const exportRegister = () => downloadCsv(`payroll-register-${detail.period}.csv`, [
    ['No', 'Nama', 'Departemen', 'Gaji pokok', 'Tunjangan', 'Lembur', 'Bonus', 'Pot. alpha', 'Pot. cuti tanpa gaji', 'Pot. terlambat', 'Bruto', 'BPJS', 'PPh 21', 'Pot. tetap', 'Pot. lain', 'Kas bon', 'Gaji bersih'],
    ...detail.items.map((i) => [i.employeeNo, i.name, deptName(i.departmentId), i.baseSalary, i.allowanceTotal, i.overtimePay, i.bonus, i.absentDeduction, i.unpaidLeaveDeduction, i.lateDeduction, i.gross, i.bpjsTotal, i.tax, i.fixedDeduction, i.otherDeduction, i.cashAdvanceDeduction, i.net]),
    ['', 'TOTAL', '', '', '', '', '', '', '', '', detail.totals.gross, detail.totals.bpjs, detail.totals.tax, '', detail.totals.otherDeductions, detail.totals.cashAdvance, detail.totals.net],
  ]);
  const exportBank = () => downloadCsv(`pembayaran-gaji-${detail.period}.csv`, [
    ['No Pegawai', 'Nama', 'Bank', 'No Rekening', 'Atas Nama', 'Jumlah', 'Berita'],
    ...detail.items.filter((i) => i.net > 0).map((i) => [i.employeeNo, i.name, i.bankName, i.bankAccount, i.bankHolder || i.name, i.net, `Gaji ${detail.period}`]),
  ]);
  const exportJournal = () => downloadCsv(`jurnal-payroll-${detail.period}.csv`, [['Tanggal', 'Akun', 'Nama akun', 'Debit', 'Kredit', 'Memo'], ...(detail.journal || []).map((l) => [detail.journalDate, l.account, l.name, l.debit, l.credit, l.memo])]);
  const slips = async (items) => {
    try {
      const entries = items.map((i) => ({ item: i, period: detail.period, paymentDate: detail.paymentDate ? fmtDate(detail.paymentDate) : '-', departmentName: deptName(i.departmentId), employee: { employeeNo: i.employeeNo, name: i.name, position: i.position } }));
      const bytes = await generatePayslipsPdf(entries, { companyName: detail.settings?.companyName, companyAddress: detail.settings?.companyAddress });
      downloadPdfBytes(bytes, items.length === 1 ? `slip-${items[0].employeeNo}-${detail.period}.pdf` : `slip-gaji-${detail.period}.pdf`);
    } catch (error) { alert(error.message); }
  };

  /* ---- struktur gaji ---- */
  const [emps, setEmps] = useState([]);
  const [sal, setSal] = useState(null);
  const loadEmps = () => api.get('/payroll/employees').then(setEmps).catch((e) => console.error(e));
  useEffect(() => { if (tab === 'salary') loadEmps(); }, [tab]);
  const editSalary = (e) => setSal({ id: e.id, name: e.fullName, baseSalary: String(e.salary?.baseSalary || 0), overtimeEligible: !!e.salary?.overtimeEligible,
    allowances: (e.salary?.allowances || []).map((l) => ({ name: l.name, amount: String(l.amount) })), fixedDeductions: (e.salary?.fixedDeductions || []).map((l) => ({ name: l.name, amount: String(l.amount) })) });
  const saveSalary = async (ev) => {
    ev.preventDefault();
    const num = (l) => l.map((x) => ({ name: x.name, amount: Number(x.amount) || 0 }));
    try { await api.put(`/payroll/salary/${sal.id}`, { baseSalary: Number(sal.baseSalary) || 0, overtimeEligible: sal.overtimeEligible, allowances: num(sal.allowances), fixedDeductions: num(sal.fixedDeductions) }); setSal(null); loadEmps(); } catch (error) { alert(error.message); }
  };

  /* ---- aturan ---- */
  const [st, setSt] = useState(null);
  useEffect(() => { if (tab === 'rules') api.get('/payroll/settings').then((s) => setSt(s)).catch((e) => console.error(e)); }, [tab]);
  const saveRules = async (ev) => {
    ev.preventDefault();
    const n = (v) => Number(v) || 0;
    try {
      await api.put('/payroll/settings', { ...st, hourlyDivisor: n(st.hourlyDivisor), overtimeFirstHourMultiplier: n(st.overtimeFirstHourMultiplier), overtimeNextMultiplier: n(st.overtimeNextMultiplier),
        overtimeRestDayMultiplier: n(st.overtimeRestDayMultiplier), latePenaltyPerMinute: n(st.latePenaltyPerMinute), rules: st.rules.map((r) => ({ ...r, rate: n(r.rate), cap: n(r.cap) })) });
      alert('Aturan payroll tersimpan.');
    } catch (error) { alert(error.message); }
  };
  const setRule = (i, patch) => setSt({ ...st, rules: st.rules.map((r, j) => (j === i ? { ...r, ...patch } : r)) });

  const isDraft = detail?.status === 'draft';
  const t = detail?.totals;
  const anomalyCount = (i) => (i.anomalies || []).length;

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <h2 style={{ color: '#000', marginTop: 0 }}>Payroll & Benefits</h2>
      <TabBar tabs={[['runs', '💵 Payroll Periode'], ['salary', '🧾 Struktur Gaji'], ['rules', '⚙ Aturan Payroll']]} value={tab} onChange={setTab} />

      {tab === 'runs' && !detail && (
        <>
          {isHR && (
            <div style={{ ...panel, margin: '0 0 16px', display: 'flex', gap: '12px', alignItems: 'center', flexWrap: 'wrap' }}>
              <b>Buat payroll periode:</b><input type="month" max={monthNow()} value={period} onChange={(e) => setPeriod(e.target.value)} style={{ padding: '7px' }} />
              <button data-testid="create-payroll" disabled={busy} onClick={create} style={{ ...btn('#007bff'), padding: '8px 14px', fontWeight: 'bold' }}>➕ Hitung Payroll</button>
              <span style={{ fontSize: '12px', color: '#666' }}>Mengambil data karyawan aktif, kehadiran, lembur, cuti, dan kas bon pada periode tersebut.</span>
            </div>
          )}
          <table border="1" cellPadding="9" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
            <thead><tr style={{ background: '#eee' }}><th>Periode</th><th>Status</th><th>Karyawan</th><th>Bruto</th><th>Gaji bersih</th><th>Anomali</th><th></th></tr></thead>
            <tbody>{payrolls.length === 0 ? <tr><td colSpan={7} style={{ textAlign: 'center' }}>Belum ada payroll.</td></tr> : payrolls.map((p) => (
              <tr key={p.id}><td><b>{p.period}</b></td><td style={{ textAlign: 'center' }}><StatusBadge status={p.status} /></td><td style={{ textAlign: 'center' }}>{p.totals?.employeeCount}</td>
                <td style={{ textAlign: 'right' }}>{rupiah(p.totals?.gross)}</td><td style={{ textAlign: 'right', fontWeight: 'bold' }}>{rupiah(p.totals?.net)}</td>
                <td style={{ textAlign: 'center' }}>{p.totals?.errors ? `⛔ ${p.totals.errors} ` : ''}{p.totals?.warnings ? `⚠ ${p.totals.warnings}` : ''}{!p.totals?.errors && !p.totals?.warnings ? '-' : ''}</td>
                <td><button onClick={() => reopen(p.id)} style={btn('#17a2b8')}>Buka</button></td></tr>
            ))}</tbody>
          </table>
        </>
      )}

      {tab === 'runs' && detail && (
        <div data-testid="payroll-detail">
          <div style={{ display: 'flex', alignItems: 'center', gap: '10px', flexWrap: 'wrap', marginBottom: '8px' }}>
            <button onClick={() => { setDetail(null); loadList(); }} style={btn('#6c757d')}>← Kembali</button>
            <h3 style={{ margin: 0 }}>Payroll {detail.period}</h3><StatusBadge status={detail.status} />
            <span style={{ fontSize: '12px', color: '#666' }}>{STATUS_HELP[detail.status]}</span>
          </div>
          {!detail.attendanceValidated && detail.status === 'draft' && <div style={{ background: '#fff3cd', color: '#856404', padding: '8px 12px', borderRadius: '4px', fontSize: '13px', marginBottom: '8px' }}>⚠ Data kehadiran periode ini belum divalidasi di Kelola Kehadiran. Payroll tetap dihitung dari data yang ada.</div>}
          {detail.rejectionNote && detail.status === 'draft' && <div style={{ background: '#f8d7da', color: '#721c24', padding: '8px 12px', borderRadius: '4px', fontSize: '13px', marginBottom: '8px' }}>Ditolak approver: {detail.rejectionNote}</div>}

          <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', marginBottom: '12px' }} data-testid="payroll-totals">
            {[['Bruto', t.gross], ['BPJS', t.bpjs], ['PPh 21 (estimasi)', t.tax], ['Potongan lain', t.otherDeductions], ['Kas bon', t.cashAdvance], ['Gaji bersih', t.net]].map(([l, v]) => (
              <div key={l} style={{ background: l === 'Gaji bersih' ? '#e8f4fd' : '#f4f6f8', borderRadius: '8px', padding: '8px 14px' }}><div style={{ fontSize: '11px', color: '#666' }}>{l}</div><div style={{ fontWeight: 'bold' }}>{rupiah(v)}</div></div>
            ))}
            {(t.errors > 0 || t.warnings > 0) && <div style={{ background: '#fff3cd', borderRadius: '8px', padding: '8px 14px', fontSize: '13px' }}>{t.errors > 0 && <div style={{ color: '#d32f2f' }}>⛔ {t.errors} error</div>}{t.warnings > 0 && <div>⚠ {t.warnings} peringatan</div>}</div>}
          </div>

          <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', marginBottom: '10px' }}>
            {isDraft && isHR && <><button disabled={busy} onClick={save} style={{ ...btn('#007bff'), padding: '8px 12px' }}>💾 Simpan & Hitung Ulang</button><button data-testid="submit-payroll" disabled={busy} onClick={submit} style={{ ...btn('#28a745'), padding: '8px 12px' }}>📤 Ajukan Approval</button><button onClick={remove} style={{ ...btn('#dc3545'), padding: '8px 12px' }}>Hapus draft</button></>}
            {detail.status === 'submitted' && isApprover && detail.submittedBy !== myUid || detail.status === 'submitted' && role === 'super_admin' ? <><button data-testid="approve-payroll" disabled={busy} onClick={approve} style={{ ...btn('#28a745'), padding: '8px 12px' }}>✔ Setujui</button><button disabled={busy} onClick={reject} style={{ ...btn('#dc3545'), padding: '8px 12px' }}>✖ Tolak</button></> : null}
            {detail.status === 'approved' && isHR && <button data-testid="pay-payroll" disabled={busy} onClick={pay} style={{ ...btn('#007bff'), padding: '8px 12px' }}>💳 Catat Pembayaran</button>}
            {detail.status === 'paid' && isHR && <button data-testid="close-payroll" disabled={busy} onClick={close} style={{ ...btn('#6c757d'), padding: '8px 12px' }}>🔒 Tutup Periode & Buat Jurnal</button>}
            <button onClick={exportRegister} style={{ ...btn('#17a2b8'), padding: '8px 12px' }}>⬇ Payroll Register (CSV)</button>
            {['approved', 'paid', 'closed'].includes(detail.status) && <button data-testid="bank-file" onClick={exportBank} style={{ ...btn('#17a2b8'), padding: '8px 12px' }}>🏦 File Bank (CSV)</button>}
            {['paid', 'closed'].includes(detail.status) && <button data-testid="slips-all" onClick={() => slips(detail.items)} style={{ ...btn('#17a2b8'), padding: '8px 12px' }}>📄 Semua Slip Gaji (PDF)</button>}
          </div>

          <div style={{ overflowX: 'auto' }}>
            <table border="1" cellPadding="6" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '12px' }} data-testid="payroll-items">
              <thead><tr style={{ background: '#eee' }}><th>Karyawan</th><th>Gaji pokok</th><th>Tunjangan</th><th>Lembur</th><th>Bonus</th><th>Pot. kehadiran</th><th>Bruto</th><th>BPJS</th><th>PPh 21</th><th>Pot. tetap</th><th>Pot. lain</th><th>Kas bon</th><th>Gaji bersih</th><th>Anomali</th>{['paid', 'closed'].includes(detail.status) && <th>Slip</th>}</tr></thead>
              <tbody>{detail.items.map((i) => (
                <tr key={i.employeeId} style={{ verticalAlign: 'top', background: (i.anomalies || []).some((a) => a.level === 'error') ? '#fdecea' : undefined }}>
                  <td><b>{i.name}</b><div style={{ color: '#888' }}>{i.employeeNo} · {i.fraction < 1 ? `prorata ${Math.round(i.fraction * 100)}%` : `${i.presentDays}/${i.scheduledDays} hadir`}</div>
                    {isDraft && isHR && <input placeholder="catatan" maxLength={200} value={edits[i.employeeId]?.note ?? ''} onChange={(e) => setEdits({ ...edits, [i.employeeId]: { ...edits[i.employeeId], note: e.target.value } })} style={{ width: '120px', fontSize: '11px', marginTop: '3px' }} />}</td>
                  <td style={{ textAlign: 'right' }}>{rupiah(i.baseSalary)}</td><td style={{ textAlign: 'right' }}>{rupiah(i.allowanceTotal)}</td>
                  <td style={{ textAlign: 'right' }}>{rupiah(i.overtimePay)}<div style={{ color: '#888' }}>{(i.overtimeMinutes / 60).toFixed(1)} jam</div></td>
                  <td style={{ textAlign: 'right' }}>{isDraft && isHR ? <input data-testid={`bonus-${i.employeeNo}`} type="number" min="0" value={edits[i.employeeId]?.bonus ?? ''} onChange={(e) => setEdits({ ...edits, [i.employeeId]: { ...edits[i.employeeId], bonus: e.target.value } })} style={numIn} /> : rupiah(i.bonus)}</td>
                  <td style={{ textAlign: 'right', color: '#a94442' }}>{i.absentDeduction + i.unpaidLeaveDeduction + i.lateDeduction > 0 ? `-${rupiah(i.absentDeduction + i.unpaidLeaveDeduction + i.lateDeduction)}` : '-'}<div style={{ color: '#888' }}>{i.absentDays} alpha · {i.unpaidLeaveDays} cuti</div></td>
                  <td style={{ textAlign: 'right', fontWeight: 'bold' }}>{rupiah(i.gross)}</td><td style={{ textAlign: 'right' }}>{rupiah(i.bpjsTotal)}</td><td style={{ textAlign: 'right' }}>{rupiah(i.tax)}</td><td style={{ textAlign: 'right' }}>{rupiah(i.fixedDeduction)}</td>
                  <td style={{ textAlign: 'right' }}>{isDraft && isHR ? <input type="number" min="0" value={edits[i.employeeId]?.otherDeduction ?? ''} onChange={(e) => setEdits({ ...edits, [i.employeeId]: { ...edits[i.employeeId], otherDeduction: e.target.value } })} style={numIn} /> : rupiah(i.otherDeduction)}</td>
                  <td style={{ textAlign: 'right' }}>{rupiah(i.cashAdvanceDeduction)}</td><td data-testid={`net-${i.employeeNo}`} style={{ textAlign: 'right', fontWeight: 'bold', color: i.net < 0 ? '#d32f2f' : '#000' }}>{rupiah(i.net)}</td>
                  <td style={{ fontSize: '11px' }}>{anomalyCount(i) === 0 ? '-' : (i.anomalies || []).map((a, k) => <div key={k} style={{ color: a.level === 'error' ? '#d32f2f' : '#856404' }}>{a.level === 'error' ? '⛔' : '⚠'} {a.message}</div>)}</td>
                  {['paid', 'closed'].includes(detail.status) && <td><button onClick={() => slips([i])} style={btn('#007bff')}>PDF</button></td>}
                </tr>
              ))}</tbody>
            </table>
          </div>

          {detail.status === 'closed' && (
            <div style={{ marginTop: '16px' }} data-testid="journal">
              <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}><b>Jurnal Payroll {detail.period}</b><span style={{ fontSize: '12px', color: '#666' }}>tanggal {fmtDate(detail.journalDate)}</span><button onClick={exportJournal} style={btn('#17a2b8')}>⬇ CSV</button></div>
              <table border="1" cellPadding="6" style={{ borderCollapse: 'collapse', fontSize: '13px', marginTop: '6px', minWidth: '560px' }}>
                <thead><tr style={{ background: '#eee' }}><th>Akun</th><th>Nama akun</th><th>Debit</th><th>Kredit</th></tr></thead>
                <tbody>{(detail.journal || []).map((l, k) => <tr key={k}><td>{l.account}</td><td>{l.name}</td><td style={{ textAlign: 'right' }}>{l.debit ? rupiah(l.debit) : ''}</td><td style={{ textAlign: 'right' }}>{l.credit ? rupiah(l.credit) : ''}</td></tr>)}</tbody>
                <tfoot><tr style={{ fontWeight: 'bold', background: '#f5f5f5' }}><td colSpan={2}>Total</td><td style={{ textAlign: 'right' }}>{rupiah((detail.journal || []).reduce((a, l) => a + l.debit, 0))}</td><td style={{ textAlign: 'right' }}>{rupiah((detail.journal || []).reduce((a, l) => a + l.credit, 0))}</td></tr></tfoot>
              </table>
            </div>
          )}
          <div style={{ marginTop: '14px', fontSize: '12px', color: '#666' }}>
            {detail.submittedByEmail && <div>Diajukan: {detail.submittedByEmail}</div>}{detail.approvedByEmail && <div>Disetujui: {detail.approvedByEmail}</div>}
            {detail.paidByEmail && <div>Dibayar: {detail.paidByEmail} · {fmtDate(detail.paymentDate)}{detail.paymentReference ? ` · ref ${detail.paymentReference}` : ''}</div>}{detail.closedByEmail && <div>Ditutup: {detail.closedByEmail}</div>}
          </div>
        </div>
      )}

      {tab === 'salary' && (
        <>
          {sal && (
            <form onSubmit={saveSalary} style={panel} data-testid="salary-form">
              <b>Struktur gaji — {sal.name}</b>
              <div style={{ display: 'flex', gap: '12px', flexWrap: 'wrap', marginTop: '10px' }}>
                <Field label="Gaji pokok (Rp)" basis="200px"><input type="number" min="0" value={sal.baseSalary} onChange={(e) => setSal({ ...sal, baseSalary: e.target.value })} style={inputStyle} /></Field>
                <label style={{ alignSelf: 'end', fontSize: '13px' }}><input type="checkbox" checked={sal.overtimeEligible} onChange={(e) => setSal({ ...sal, overtimeEligible: e.target.checked })} /> berhak lembur</label>
                <LinesEditor title="Tunjangan tetap" lines={sal.allowances} onChange={(l) => setSal({ ...sal, allowances: l })} />
                <LinesEditor title="Potongan tetap" lines={sal.fixedDeductions} onChange={(l) => setSal({ ...sal, fixedDeductions: l })} />
              </div>
              <div style={{ marginTop: '10px' }}><button type="submit" style={{ ...btn('#007bff'), padding: '8px 14px' }}>Simpan</button><button type="button" onClick={() => setSal(null)} style={{ ...btn('#6c757d'), padding: '8px 14px' }}>Batal</button></div>
            </form>
          )}
          <table border="1" cellPadding="8" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
            <thead><tr style={{ background: '#eee' }}><th>Karyawan</th><th>Jabatan</th><th>Gaji pokok</th><th>Tunjangan</th><th>Potongan tetap</th><th>Lembur</th><th>Rekening</th><th></th></tr></thead>
            <tbody>{emps.length === 0 ? <tr><td colSpan={8} style={{ textAlign: 'center' }}>Belum ada karyawan aktif.</td></tr> : emps.map((e) => {
              const s = e.salary || {};
              const sum = (l) => (l || []).reduce((a, x) => a + x.amount, 0);
              return (
                <tr key={e.id}><td><b>{e.fullName}</b><div style={{ fontSize: '11px', color: '#777' }}>{e.employeeNo}</div>{!e.configured && <div style={{ fontSize: '11px', color: '#d32f2f' }}>⚠ gaji belum diatur</div>}</td><td>{e.position}</td>
                  <td style={{ textAlign: 'right' }}>{rupiah(s.baseSalary)}</td><td style={{ textAlign: 'right' }}>{rupiah(sum(s.allowances))}</td><td style={{ textAlign: 'right' }}>{rupiah(sum(s.fixedDeductions))}</td>
                  <td style={{ textAlign: 'center' }}>{s.overtimeEligible ? 'ya' : '-'}</td><td style={{ fontSize: '12px' }}>{e.bank?.account ? `${e.bank.name} ${e.bank.account}` : <span style={{ color: '#d32f2f' }}>belum diisi</span>}</td>
                  <td>{isHR && <button onClick={() => editSalary(e)} style={btn('#ffc107', '#000')}>Edit</button>}</td></tr>
              );
            })}</tbody>
          </table>
        </>
      )}

      {tab === 'rules' && st && (
        <form onSubmit={saveRules} style={panel} data-testid="rules-form">
          <b>Identitas pada slip gaji</b>
          <div style={{ display: 'flex', gap: '12px', flexWrap: 'wrap', margin: '8px 0 14px' }}>
            <Field label="Nama perusahaan" basis="40%"><input disabled={!isHR} value={st.companyName || ''} onChange={(e) => setSt({ ...st, companyName: e.target.value })} style={inputStyle} /></Field>
            <Field label="Alamat" basis="55%"><input disabled={!isHR} value={st.companyAddress || ''} onChange={(e) => setSt({ ...st, companyAddress: e.target.value })} style={inputStyle} /></Field>
          </div>
          <b>Lembur & kehadiran</b>
          <div style={{ display: 'flex', gap: '12px', flexWrap: 'wrap', margin: '8px 0 14px' }}>
            <Field label="Pembagi upah per jam (1/173)" basis="190px"><input type="number" disabled={!isHR} value={st.hourlyDivisor} onChange={(e) => setSt({ ...st, hourlyDivisor: e.target.value })} style={inputStyle} /></Field>
            <Field label="Pengali jam lembur pertama" basis="190px"><input type="number" step="0.1" disabled={!isHR} value={st.overtimeFirstHourMultiplier} onChange={(e) => setSt({ ...st, overtimeFirstHourMultiplier: e.target.value })} style={inputStyle} /></Field>
            <Field label="Pengali jam berikutnya" basis="170px"><input type="number" step="0.1" disabled={!isHR} value={st.overtimeNextMultiplier} onChange={(e) => setSt({ ...st, overtimeNextMultiplier: e.target.value })} style={inputStyle} /></Field>
            <Field label="Pengali lembur hari libur" basis="190px"><input type="number" step="0.1" disabled={!isHR} value={st.overtimeRestDayMultiplier} onChange={(e) => setSt({ ...st, overtimeRestDayMultiplier: e.target.value })} style={inputStyle} /></Field>
            <Field label="Denda terlambat (Rp/menit)" basis="190px"><input type="number" min="0" disabled={!isHR} value={st.latePenaltyPerMinute} onChange={(e) => setSt({ ...st, latePenaltyPerMinute: e.target.value })} style={inputStyle} /></Field>
            <label style={{ alignSelf: 'end', fontSize: '13px' }}><input type="checkbox" disabled={!isHR} checked={st.absentDeduction} onChange={(e) => setSt({ ...st, absentDeduction: e.target.checked })} /> potong gaji untuk alpha</label>
            <label style={{ alignSelf: 'end', fontSize: '13px' }}><input type="checkbox" disabled={!isHR} checked={st.taxEnabled} onChange={(e) => setSt({ ...st, taxEnabled: e.target.checked })} /> hitung PPh 21 (estimasi)</label>
          </div>
          <b>Potongan berbasis tarif (BPJS, iuran, dll.)</b>
          <div style={{ fontSize: '12px', color: '#777', margin: '4px 0 6px' }}>Batas dasar 0 = tanpa batas. Sesuaikan tarif & batas upah dengan ketentuan terbaru. “Mengurangi pajak” untuk iuran JHT/JP.</div>
          {st.rules.map((r, i) => (
            <div key={i} style={{ display: 'flex', gap: '8px', marginBottom: '5px', alignItems: 'center', flexWrap: 'wrap' }}>
              <input disabled={!isHR} placeholder="Nama" value={r.name} onChange={(e) => setRule(i, { name: e.target.value })} style={{ ...inputStyle, width: '230px' }} />
              <input disabled={!isHR} type="number" step="0.01" title="Tarif %" value={r.rate} onChange={(e) => setRule(i, { rate: e.target.value })} style={{ ...inputStyle, width: '80px' }} />%
              <select disabled={!isHR} value={r.base} onChange={(e) => setRule(i, { base: e.target.value })} style={{ padding: '7px' }}><option value="base">dari gaji pokok</option><option value="gross">dari bruto</option></select>
              <input disabled={!isHR} type="number" title="Batas dasar" placeholder="batas" value={r.cap} onChange={(e) => setRule(i, { cap: e.target.value })} style={{ ...inputStyle, width: '130px' }} />
              <label style={{ fontSize: '12px' }}><input disabled={!isHR} type="checkbox" checked={!!r.taxDeductible} onChange={(e) => setRule(i, { taxDeductible: e.target.checked })} /> mengurangi pajak</label>
              {isHR && <button type="button" onClick={() => setSt({ ...st, rules: st.rules.filter((_, j) => j !== i) })} style={btn('#dc3545')}>✕</button>}
            </div>
          ))}
          {isHR && <><button type="button" onClick={() => setSt({ ...st, rules: [...st.rules, { name: '', rate: 0, cap: 0, base: 'base', taxDeductible: false }] })} style={btn('#6c757d')}>+ Aturan</button><div style={{ marginTop: '12px' }}><button type="submit" style={{ ...btn('#007bff'), padding: '8px 16px', fontWeight: 'bold' }}>Simpan Aturan</button></div></>}
        </form>
      )}
    </div>
  );
}
