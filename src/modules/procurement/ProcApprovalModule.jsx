import React, { useState, useEffect, useCallback } from 'react';
import { api } from '../../api';
import { TabBar, downloadCsv } from '../../components/hrShared';
import { useData, PStatus, Notice, btn, rupiah, fmtDate, fmtTime, cell, headCell, tableStyle } from './procShared';

const TYPE_LABEL = { pr: 'Purchase Requisition', po: 'Purchase Order', rfq: 'Pemenang RFQ', gr: 'Goods Receipt', invoice: 'Purchase Invoice', supplier: 'Kualifikasi Supplier', shipplan: 'Rencana Pengiriman', forecast: 'Demand Forecast', stockdoc: 'Transaksi Stock In/Out', transfer: 'Transfer Antar-Gudang', stockcount: 'Penyesuaian Stock Opname', replen: 'Usulan Replenishment', campaign: 'Kampanye', bireport: 'Laporan Keuangan', project: 'Proyek', pmbudget: 'Anggaran Proyek', pmchange: 'Change Request Proyek', pmalloc: 'Alokasi Sumber Daya', customer: 'Aktivasi Customer', quotation: 'Quotation', so: 'Sales Order', sreturn: 'Retur Penjualan', creditnote: 'Credit Note Penjualan' };

export default function ProcApprovalModule() {
  const [tab, setTab] = useState('queue');
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>✅ Approval & Budget Control</h2>
      <p style={{ color: '#666' }}>Antrean persetujuan lintas dokumen pembelian, serta laporan penggunaan anggaran dan performa supplier.</p>
      <TabBar tabs={[['queue', 'Antrean approval'], ['budget', 'Penggunaan anggaran'], ['perf', 'Performa supplier']]} value={tab} onChange={setTab} />
      {tab === 'queue' && <Queue />}
      {tab === 'budget' && <BudgetReport />}
      {tab === 'perf' && <Performance />}
    </div>
  );
}

function Queue() {
  const q = useData('/procurement/approvals');
  const [mine, setMine] = useState(true);
  const [msg, setMsg] = useState(null);
  const [busy, setBusy] = useState(false);
  const decide = async (row, action) => {
    const note = window.prompt(action === 'approve' ? 'Catatan persetujuan (opsional):' : 'Alasan (wajib):', '');
    if (note === null) return;
    if (action !== 'approve' && !note.trim()) { setMsg({ type: 'err', text: 'Alasan wajib diisi' }); return; }
    setBusy(true);
    try { await api.post(`/procurement/approvals/${row.type}/${row.id}/${action}`, { note }); setMsg({ type: 'ok', text: `${row.number}: keputusan tercatat.` }); await q.reload(); } catch (e) { setMsg({ type: 'err', text: e.message }); } finally { setBusy(false); }
  };
  const rows = q.data.filter((r) => !mine || r.canDecide);
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {q.error && <Notice msg={{ type: 'err', text: q.error }} onClose={() => {}} />}
      <label style={{ display: 'block', marginBottom: '8px' }}><input type="checkbox" checked={mine} onChange={(e) => setMine(e.target.checked)} data-testid="only-mine" /> Hanya yang menunggu keputusan saya ({q.data.filter((r) => r.canDecide).length} dari {q.data.length})</label>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['Jenis', 'Nomor', 'Uraian', 'Cost center', 'Nominal', 'Pengaju', 'Diajukan', 'Tahap', 'Anggaran', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {rows.map((r) => (
              <tr key={`${r.type}-${r.id}`} data-testid={`queue-${r.number}`}>
                <td style={cell}>{TYPE_LABEL[r.type]}</td><td style={cell}><b>{r.number}</b></td><td style={cell}>{r.title}</td><td style={cell}>{r.costCenter || '-'}</td>
                <td style={{ ...cell, textAlign: 'right' }}>{r.amount ? rupiah(r.amount) : '-'}</td><td style={cell}>{r.requestedBy}</td><td style={cell}>{fmtTime(r.submittedAt)}</td>
                <td style={cell}>{r.step} ({r.stepNo}/{r.stepTotal})</td>
                <td style={cell}>{r.budgetCheck ? <span style={{ color: r.budgetCheck.enough ? '#155724' : '#a71d2a' }}>{r.budgetCheck.enough ? 'Cukup' : (r.budgetCheck.exceptionReason ? 'Pengecualian' : 'Tidak cukup')}</span> : '-'}</td>
                <td style={cell}>
                  {r.canDecide ? (
                    <>
                      <button disabled={busy} onClick={() => decide(r, 'approve')} style={btn('#28a745')}>Setujui</button>
                      <button disabled={busy} onClick={() => decide(r, 'revise')} style={btn('#ffc107', '#000')}>Revisi</button>
                      <button disabled={busy} onClick={() => decide(r, 'reject')} style={btn('#dc3545')}>Tolak</button>
                    </>
                  ) : <span style={{ color: '#888', fontSize: '12px' }}>bukan giliran Anda</span>}
                </td>
              </tr>
            ))}
            {rows.length === 0 && <tr><td colSpan={10} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada dokumen menunggu approval.</td></tr>}
          </tbody>
        </table>
      </div>
      <p style={{ fontSize: '12px', color: '#777' }}>Detail dokumen & histori keputusan tersedia pada modul masing-masing (PR, PO, RFQ, dst.).</p>
    </div>
  );
}

function BudgetReport() {
  const [year, setYear] = useState(new Date().getFullYear());
  const [rep, setRep] = useState(null);
  const [error, setError] = useState('');
  const load = useCallback(async () => {
    try { setRep(await api.get(`/procurement/reports/budget?year=${year}`)); setError(''); } catch (e) { setError(e.message); }
  }, [year]);
  useEffect(() => { load(); }, [load]);
  const exportCsv = () => {
    if (!rep) return;
    downloadCsv(`penggunaan-anggaran-${rep.year}.csv`, [
      ['Kode', 'Cost center', 'Pemilik', 'Anggaran', 'Komitmen PR', 'Komitmen PO', 'Realisasi', 'Terpakai', 'Tersedia', '% terpakai'],
      ...rep.rows.map((r) => [r.code, r.name, r.ownerName, r.budget, r.prCommitted, r.poCommitted, r.actual, r.used, r.available, r.usedPct]),
      ['TOTAL', '', '', rep.totals.budget, rep.totals.prCommitted, rep.totals.poCommitted, rep.totals.actual, '', rep.totals.available, ''],
    ]);
  };
  return (
    <div>
      <div style={{ display: 'flex', gap: '8px', alignItems: 'center', marginBottom: '10px' }}>
        <label>Tahun <input type="number" value={year} onChange={(e) => setYear(Number(e.target.value))} style={{ padding: '6px', width: '90px' }} data-testid="budget-year" /></label>
        <button onClick={load} style={btn('#17a2b8')}>Muat</button>
        <button onClick={exportCsv} style={btn('#6c757d')} disabled={!rep}>Ekspor CSV</button>
      </div>
      {error && <Notice msg={{ type: 'err', text: error }} onClose={() => setError('')} />}
      {rep && (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['Cost center', 'Pemilik', 'Anggaran', 'Komitmen PR', 'Komitmen PO', 'Realisasi (invoice)', 'Tersedia', 'Pemakaian'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {rep.rows.map((r) => (
                <tr key={r.costCenterId} data-testid={`budget-row-${r.code}`}>
                  <td style={cell}><b>{r.code}</b> — {r.name}{r.active ? '' : ' (nonaktif)'}</td><td style={cell}>{r.ownerName || '-'}</td>
                  <td style={{ ...cell, textAlign: 'right' }}>{r.defined ? rupiah(r.budget) : <i style={{ color: '#a71d2a' }}>belum ditetapkan</i>}</td>
                  <td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.prCommitted)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.poCommitted)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.actual)}</td>
                  <td style={{ ...cell, textAlign: 'right', color: r.available < 0 ? '#a71d2a' : '#155724' }}><b>{rupiah(r.available)}</b></td>
                  <td style={{ ...cell, minWidth: '130px' }}>
                    <div style={{ background: '#e9ecef', height: '10px', borderRadius: '4px' }}><div style={{ width: `${Math.min(100, r.usedPct)}%`, background: r.usedPct > 100 ? '#dc3545' : r.usedPct > 80 ? '#ffc107' : '#28a745', height: '10px', borderRadius: '4px' }} /></div>
                    <span style={{ fontSize: '11px' }}>{r.usedPct}%</span>
                  </td>
                </tr>
              ))}
              <tr style={{ background: '#f1f1f1', fontWeight: 'bold' }}>
                <td style={cell} colSpan={2}>Total</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(rep.totals.budget)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(rep.totals.prCommitted)}</td>
                <td style={{ ...cell, textAlign: 'right' }}>{rupiah(rep.totals.poCommitted)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(rep.totals.actual)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(rep.totals.available)}</td><td style={cell} />
              </tr>
            </tbody>
          </table>
        </div>
      )}
      <p style={{ fontSize: '12px', color: '#777' }}>Komitmen PR = PR menunggu/disetujui yang belum di-PO · Komitmen PO = nilai PO aktif dikurangi yang sudah ditagih · Realisasi = invoice yang sudah diposting.</p>
    </div>
  );
}

function Performance() {
  const p = useData('/procurement/reports/supplier-performance');
  const pct = (v) => (v === null || v === undefined ? 'n/a' : `${v}%`);
  return (
    <div>
      {p.error && <Notice msg={{ type: 'err', text: p.error }} onClose={() => {}} />}
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['Supplier', 'Status', 'PO', 'Nilai PO', 'Tepat waktu', 'Kualitas', 'Pemenuhan', 'Komplain terbuka', 'Skor', 'Grade', 'Evaluasi berikutnya'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {p.data.map((r) => (
              <tr key={r.supplierId}>
                <td style={cell}><b>{r.code}</b> — {r.name}</td><td style={cell}><PStatus status={r.status} /></td><td style={cell}>{r.poCount}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.poValue)}</td>
                <td style={cell}>{pct(r.onTimeRate)}</td><td style={cell}>{pct(r.qualityRate)}</td><td style={cell}>{pct(r.fulfillmentRate)}</td><td style={cell}>{r.complaintsOpen}</td>
                <td style={cell}><b>{r.performanceScore}</b></td><td style={cell}>{r.grade}</td>
                <td style={{ ...cell, color: r.evaluationOverdue ? '#a71d2a' : '#333' }}>{r.nextEvaluationDue ? fmtDate(r.nextEvaluationDue) : '-'}{r.evaluationOverdue ? ' (terlambat)' : ''}</td>
              </tr>
            ))}
            {p.data.length === 0 && <tr><td colSpan={11} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada supplier terkualifikasi.</td></tr>}
          </tbody>
        </table>
      </div>
    </div>
  );
}
