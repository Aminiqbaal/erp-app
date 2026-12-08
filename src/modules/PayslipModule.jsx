import React, { useState, useEffect } from 'react';
import { api } from '../api';
import { StatusBadge, btn, rupiah, fmtDate } from '../components/hrShared';
import { generatePayslipsPdf, downloadPdfBytes } from '../payslipPdf';

const MONTHS = ['Januari', 'Februari', 'Maret', 'April', 'Mei', 'Juni', 'Juli', 'Agustus', 'September', 'Oktober', 'November', 'Desember'];

/** Slip gaji milik sendiri (dari payroll yang sudah dibayar). */
export default function PayslipModule() {
  const [list, setList] = useState([]);
  const [loading, setLoading] = useState(true);
  useEffect(() => { api.get('/my/payslips').then(setList).catch((e) => alert(e.message)).finally(() => setLoading(false)); }, []);

  const download = async (p) => {
    try {
      const settings = await api.get(`/payrolls/${p.payrollId}`).then((d) => d.settings || {}).catch(() => ({}));
      const bytes = await generatePayslipsPdf([{ item: p.item, period: p.period, paymentDate: p.paymentDate ? fmtDate(p.paymentDate) : '-', employee: p.employee }],
        { companyName: settings.companyName, companyAddress: settings.companyAddress });
      downloadPdfBytes(bytes, `slip-gaji-${p.period}.pdf`);
    } catch (error) { alert(error.message); }
  };

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <h2 style={{ color: '#000', marginTop: 0 }}>Slip Gaji Saya</h2>
      <p style={{ fontSize: '13px', color: '#666' }}>Slip tersedia setelah payroll periode tersebut dibayarkan HR.</p>
      <table border="1" cellPadding="9" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
        <thead><tr style={{ background: '#eee' }}><th>Periode</th><th>Tanggal bayar</th><th>Pendapatan bruto</th><th>Potongan</th><th>Gaji bersih</th><th>Status</th><th></th></tr></thead>
        <tbody>
          {loading ? <tr><td colSpan={7} style={{ textAlign: 'center' }}>Memuat...</td></tr> : list.length === 0 ? <tr><td colSpan={7} style={{ textAlign: 'center' }}>Belum ada slip gaji.</td></tr> : list.map((p) => (
            <tr key={p.payrollId}>
              <td><b>{MONTHS[+p.period.slice(5) - 1]} {p.period.slice(0, 4)}</b></td><td>{p.paymentDate ? fmtDate(p.paymentDate) : '-'}</td>
              <td style={{ textAlign: 'right' }}>{rupiah(p.item.gross)}</td><td style={{ textAlign: 'right' }}>{rupiah(p.item.totalDeductions)}</td>
              <td style={{ textAlign: 'right', fontWeight: 'bold' }}>{rupiah(p.item.net)}</td><td><StatusBadge status={p.status} /></td>
              <td><button data-testid={`slip-${p.period}`} onClick={() => download(p)} style={btn('#007bff')}>📄 Unduh PDF</button></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
