import React, { useState, useEffect, useCallback } from 'react';
import { api } from '../../api';
import { TabBar, downloadCsv } from '../../components/hrShared';
import { useData, Notice, btn, inputStyle, fmtDate, cell, headCell, tableStyle } from '../procurement/procShared';

const START = { issued: 'PO diterbitkan', confirmed: 'PO dikonfirmasi supplier', order: 'Tanggal PO' };
const END = { first: 'Penerimaan pertama', full: 'Penerimaan penuh' };

export default function LeadTimeModule() {
  const sups = useData('/suppliers');
  const products = useData('/products');
  const [f, setF] = useState({ start: 'issued', end: 'first', from: '', to: '', supplierId: '' });
  const [data, setData] = useState(null);
  const [tab, setTab] = useState('sup');
  const [msg, setMsg] = useState(null);
  const [std, setStd] = useState({});
  const [pl, setPl] = useState({});
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const load = useCallback(async () => {
    try {
      const q = new URLSearchParams({ start: f.start, end: f.end });
      ['from', 'to', 'supplierId'].forEach((k) => f[k] && q.set(k, f[k]));
      setData(await api.get(`/logistics/lead-times?${q.toString()}`));
    } catch (e) { setMsg({ type: 'err', text: e.message }); }
  }, [f]);
  useEffect(() => { load(); }, [load]);

  const saveStd = async (s) => {
    try { await api.post('/logistics/lead-times/standard', { supplierId: s.supplierId, standardLeadTimeDays: Number(std[s.supplierId]) }); await load(); ok(`Lead time standar ${s.supplierName} diperbarui.`); } catch (e) { err(e.message); }
  };
  const applyProd = async (p) => {
    try { await api.post('/logistics/lead-times/product', { productId: p.productId, leadTimeDays: Number(pl[p.productId]) }); ok(`Parameter lead time ${p.productName} diperbarui (dipakai forecast & monitoring stok).`); } catch (e) { err(e.message); }
  };
  const exportCsv = () => data && downloadCsv('lead-time-supplier.csv', [
    ['PO', 'Supplier', 'Mulai', 'Selesai', 'Aktual (hari)', 'Komitmen (hari)', 'Selisih', 'Standar', 'Tepat waktu', 'Status'],
    ...data.rows.map((r) => [r.poNumber, r.supplierName, r.startDate, r.endDate, r.actualDays ?? '', r.committedDays ?? '', r.varianceDays ?? '', r.standardDays || '', r.onTime === undefined ? '' : (r.onTime ? 'ya' : 'tidak'), r.status]),
  ]);
  const pct = (v) => (v === null || v === undefined ? 'n/a' : `${v}%`);
  const prodCur = (id) => products.data.find((p) => p.id === id)?.leadTimeDays;

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>⏱️ Supplier Lead Time</h2>
      <p style={{ color: '#666' }}>Lead time aktual dihitung dari PO dan penerimaan barang; bandingkan dengan komitmen/standar supplier dan perbarui parameter perencanaan.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ background: '#f9f9f9', padding: '10px', border: '1px solid #ddd', borderRadius: '6px', marginBottom: '10px', display: 'flex', gap: '10px', flexWrap: 'wrap', alignItems: 'center' }}>
        <label>Mulai dihitung dari <select value={f.start} onChange={(e) => setF({ ...f, start: e.target.value })} style={{ padding: '5px' }} data-testid="lt-start">{Object.entries(START).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></label>
        <label>Berakhir pada <select value={f.end} onChange={(e) => setF({ ...f, end: e.target.value })} style={{ padding: '5px' }} data-testid="lt-end">{Object.entries(END).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></label>
        <label>Supplier <select value={f.supplierId} onChange={(e) => setF({ ...f, supplierId: e.target.value })} style={{ padding: '5px' }}><option value="">Semua</option>{sups.data.filter((s) => s.status === 'active').map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}</select></label>
        <label>Dari <input type="date" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} style={{ padding: '4px' }} /></label>
        <label>Sampai <input type="date" value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} style={{ padding: '4px' }} /></label>
        <button onClick={exportCsv} style={btn('#6c757d')} disabled={!data}>Ekspor CSV</button>
      </div>
      <TabBar tabs={[['sup', 'Per supplier'], ['prod', 'Per produk'], ['po', 'Rincian PO']]} value={tab} onChange={setTab} />
      {data && tab === 'sup' && (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['Supplier', 'PO selesai', 'Rata-rata', 'Min', 'Maks', 'Simpangan', 'Tepat waktu', 'Standar (hari)', 'Selisih vs standar', 'Atur standar'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {data.suppliers.map((s) => (
                <tr key={s.supplierId} data-testid={`lt-sup-${s.supplierName}`}>
                  <td style={cell}><b>{s.supplierName}</b></td><td style={cell}>{s.samples}</td><td style={cell}><b>{s.avgDays}</b> hari</td><td style={cell}>{s.minDays}</td><td style={cell}>{s.maxDays}</td><td style={cell}>±{s.stdDevDays}</td>
                  <td style={cell}>{pct(s.onTimeRate)}</td><td style={cell}>{s.standardDays || '-'}</td>
                  <td style={{ ...cell, color: s.avgVsStandard > 0 ? '#a71d2a' : '#155724' }}>{s.avgVsStandard === undefined ? '-' : `${s.avgVsStandard > 0 ? '+' : ''}${s.avgVsStandard} hari`}</td>
                  <td style={cell}><input type="number" min="0" placeholder="hari" value={std[s.supplierId] ?? ''} onChange={(e) => setStd({ ...std, [s.supplierId]: e.target.value })} style={{ ...inputStyle, width: '70px' }} data-testid={`std-${s.supplierName}`} /> <button disabled={!std[s.supplierId]} onClick={() => saveStd(s)} style={btn('#28a745')}>Simpan</button></td>
                </tr>
              ))}
              {data.suppliers.length === 0 && <tr><td colSpan={10} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada PO yang selesai diterima untuk definisi ini.</td></tr>}
            </tbody>
          </table>
        </div>
      )}
      {data && tab === 'prod' && (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['Produk', 'Sampel', 'Rata-rata (hari)', 'Min', 'Maks', 'Supplier', 'Parameter saat ini', 'Terapkan ke perencanaan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {data.products.map((p) => (
                <tr key={p.productId}>
                  <td style={cell}><b>{p.productName}</b></td><td style={cell}>{p.samples}</td><td style={cell}><b>{p.avgDays}</b></td><td style={cell}>{p.minDays}</td><td style={cell}>{p.maxDays}</td><td style={cell}>{p.supplierCount}</td>
                  <td style={cell}>{prodCur(p.productId) ? `${prodCur(p.productId)} hari` : 'default 14 hari'}</td>
                  <td style={cell}><input type="number" min="1" value={pl[p.productId] ?? Math.ceil(p.avgDays)} onChange={(e) => setPl({ ...pl, [p.productId]: e.target.value })} style={{ ...inputStyle, width: '70px' }} data-testid={`pl-${p.productName}`} /> <button onClick={() => applyProd(p)} style={btn('#17a2b8')}>Terapkan</button></td>
                </tr>
              ))}
              {data.products.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada data.</td></tr>}
            </tbody>
          </table>
        </div>
      )}
      {data && tab === 'po' && (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['PO', 'Supplier', 'Mulai', 'Selesai', 'Aktual', 'Komitmen', 'Selisih', 'Hasil'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {data.rows.map((r) => (
                <tr key={r.poId} style={{ background: r.overdue ? '#fdf1f2' : undefined }} data-testid={`lt-po-${r.poNumber}`}>
                  <td style={cell}><b>{r.poNumber}</b></td><td style={cell}>{r.supplierName}</td><td style={cell}>{fmtDate(r.startDate)}</td><td style={cell}>{r.endDate ? fmtDate(r.endDate) : '—'}</td>
                  <td style={cell}>{r.actualDays !== undefined ? `${r.actualDays} hari` : `berjalan ${r.openDays ?? '-'} hari`}</td>
                  <td style={cell}>{r.committedDays === null || r.committedDays === undefined ? '-' : `${r.committedDays} hari`}</td>
                  <td style={{ ...cell, color: r.varianceDays > 0 ? '#a71d2a' : '#155724' }}>{r.varianceDays === undefined ? '-' : `${r.varianceDays > 0 ? '+' : ''}${r.varianceDays}`}</td>
                  <td style={cell}>{r.overdue ? '⚠ Terlambat (belum diterima)' : r.onTime === undefined ? (r.open ? 'Menunggu' : '-') : (r.onTime ? '✅ Tepat waktu' : '❌ Terlambat')}</td>
                </tr>
              ))}
              {data.rows.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada PO pada filter ini.</td></tr>}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
