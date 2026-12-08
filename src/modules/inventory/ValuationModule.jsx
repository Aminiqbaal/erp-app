import React, { useState, useEffect, useCallback } from 'react';
import { api } from '../../api';
import { TabBar, downloadCsv } from '../../components/hrShared';
import { useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, rupiah, fmtDate, cell, headCell, tableStyle, todayISO, normRole } from '../procurement/procShared';
import { useInvRef } from './invShared';

const METHOD = { average: 'Rata-rata tertimbang (weighted average)', fifo: 'FIFO (first in first out)' };
const TYPE = { stock_out: 'Pengeluaran barang (HPP)', adjustment: 'Penyesuaian / selisih opname', transfer_loss: 'Kehilangan transfer', sales: 'Penjualan' };

export default function ValuationModule({ role }) {
  const [tab, setTab] = useState('val');
  const r = normRole(role);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>💰 Inventory Valuation</h2>
      <p style={{ color: '#666' }}>Nilai persediaan (FIFO atau rata-rata tertimbang), harga pokok barang keluar, alokasi biaya tambahan, dan rekonsiliasi dengan buku besar.</p>
      <TabBar tabs={[['val', 'Nilai persediaan'], ['cogs', 'Harga pokok keluar'], ['recon', 'Rekonsiliasi buku besar']]} value={tab} onChange={setTab} />
      {tab === 'val' && <Valuation admin={r === 'admin' || r === 'super_admin'} />}
      {tab === 'cogs' && <Cogs />}
      {tab === 'recon' && <Recon canWrite={['manager', 'admin', 'super_admin'].includes(r)} />}
    </div>
  );
}

function Valuation({ admin }) {
  const ref = useInvRef();
  const [data, setData] = useState(null);
  const [set, setSet] = useState(null);
  const [detail, setDetail] = useState(null);
  const [msg, setMsg] = useState(null);
  const [q, setQ] = useState('');
  const load = useCallback(async () => {
    try { const [v, s] = await Promise.all([api.get('/inventory/valuation'), api.get('/inventory/settings')]); setData(v); setSet(s); } catch (e) { setMsg({ type: 'err', text: e.message }); }
  }, []);
  useEffect(() => { load(); }, [load]);
  const saveSet = async () => {
    try { await api.put('/inventory/settings', { ...set, approvalThreshold: Number(set.approvalThreshold), lotExpiryWarnDays: Number(set.lotExpiryWarnDays) }); setMsg({ type: 'ok', text: 'Kebijakan persediaan tersimpan.' }); await load(); } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  const open = async (r) => { try { setDetail(await api.get(`/inventory/valuation/${r.productId}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  const rows = (data?.rows || []).filter((r) => !q || `${r.name} ${r.sku}`.toLowerCase().includes(q.toLowerCase()));
  const whName = (id) => ref.allWhs.find((w) => w.id === id)?.code || id;
  const exportCsv = () => data && downloadCsv('nilai-persediaan.csv', [
    ['Material', 'SKU', 'Jenis', 'Qty', 'Harga pokok/unit', 'Nilai', 'Dasar', 'Belum dialokasikan', 'Dalam perjalanan'],
    ...data.rows.map((r) => [r.name, r.sku, r.productType, r.qty, r.unitCost, r.value, r.basis, r.unallocatedQty, r.inTransitQty]),
  ]);

  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {set && (
        <div style={{ background: '#f9f9f9', padding: '10px 14px', border: '1px solid #ddd', borderRadius: '6px', marginBottom: '12px' }}>
          <b>Kebijakan persediaan</b>{!admin && <span style={{ fontSize: '12px', color: '#777' }}> (hanya Admin yang dapat mengubah)</span>}
          <Grid>
            <FormField label="Metode penilaian" basis="30%"><select disabled={!admin} value={set.valuationMethod} onChange={(e) => setSet({ ...set, valuationMethod: e.target.value })} style={inputStyle} data-testid="set-method">{Object.entries(METHOD).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Stok negatif" basis="16%"><select disabled={!admin} value={set.negativeStock} onChange={(e) => setSet({ ...set, negativeStock: e.target.value })} style={inputStyle}><option value="block">Blokir</option><option value="allow">Izinkan</option></select></FormField>
            <FormField label="Ambang approval dokumen (Rp; 0 = tanpa approval)" basis="26%"><input disabled={!admin} type="number" min="0" value={set.approvalThreshold} onChange={(e) => setSet({ ...set, approvalThreshold: e.target.value })} style={inputStyle} data-testid="set-threshold" /></FormField>
            <FormField label="Alokasi ongkos angkut ke harga pokok" basis="16%"><label><input disabled={!admin} type="checkbox" checked={!!set.allocateFreight} onChange={(e) => setSet({ ...set, allocateFreight: e.target.checked })} /> Ya</label></FormField>
            <FormField label="Peringatan kedaluwarsa (hari)" basis="12%"><input disabled={!admin} type="number" min="1" value={set.lotExpiryWarnDays} onChange={(e) => setSet({ ...set, lotExpiryWarnDays: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          {admin && <button onClick={saveSet} style={btn('#007bff')} data-testid="save-inv-settings">Simpan kebijakan</button>}
          <span style={{ fontSize: '12px', color: '#777' }}> Metode tidak dapat diubah setelah ada barang keluar tercatat.</span>
        </div>
      )}
      {data && (
        <>
          <Grid>
            <KV label="Total nilai persediaan"><b style={{ fontSize: '22px' }} data-testid="total-value">{rupiah(data.totals.totalValue)}</b></KV>
            <KV label="Total unit">{data.totals.totalQty}</KV><KV label="Metode">{METHOD[data.totals.method]}</KV>
            <KV label="Per jenis material">{data.totals.byType.map((t) => `${t.productType || '-'}: ${rupiah(t.value)}`).join(' · ')}</KV>
          </Grid>
          <div style={{ display: 'flex', gap: '8px', marginBottom: '8px' }}>
            <input placeholder="Cari material / SKU" value={q} onChange={(e) => setQ(e.target.value)} style={{ padding: '6px', minWidth: '240px' }} /><button onClick={exportCsv} style={btn('#6c757d')}>Ekspor CSV</button>
          </div>
          <div style={{ overflowX: 'auto' }}>
            <table style={tableStyle}>
              <thead><tr>{['Material', 'Qty', 'Harga pokok/unit', 'Nilai', 'Per gudang', 'Belum dialokasikan', 'Dasar nilai', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.productId} data-testid={`val-${r.name}`}>
                    <td style={cell}><b>{r.name}</b> <span style={{ color: '#777', fontSize: '11px' }}>{r.sku}</span></td><td style={cell}>{r.qty}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.unitCost)}</td>
                    <td style={{ ...cell, textAlign: 'right' }}><b>{rupiah(r.value)}</b></td>
                    <td style={{ ...cell, fontSize: '12px' }}>{Object.entries(r.perWarehouse).map(([w, x]) => `${whName(w)}: ${x.qty} (${rupiah(x.value)})`).join(' · ') || '-'}</td>
                    <td style={cell}>{r.unallocatedQty ? `${r.unallocatedQty} (${rupiah(r.unallocatedValue)})` : '-'}</td>
                    <td style={{ ...cell, fontSize: '11px', color: r.basis === 'histori biaya' ? '#155724' : '#856404' }}>{r.basis}</td>
                    <td style={cell}><button onClick={() => open(r)} style={btn('#17a2b8')}>Lapisan</button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
      {detail && (
        <Modal title={`Lapisan biaya — ${detail.name}`} onClose={() => setDetail(null)} width={860}>
          <Grid><KV label="Metode">{METHOD[detail.method]}</KV><KV label="Stok sistem">{detail.systemStock}</KV><KV label="Qty menurut histori">{detail.ledgerQty}</KV><KV label="Nilai menurut histori">{rupiah(detail.ledgerValue)}</KV><KV label="Harga pokok rata-rata">{rupiah(detail.avgCost)}</KV></Grid>
          {detail.method === 'fifo' && (
            <table style={tableStyle}>
              <thead><tr><th style={headCell}>Lapisan (urut tertua)</th><th style={headCell}>Qty sisa</th><th style={headCell}>Harga/unit</th><th style={headCell}>Nilai</th></tr></thead>
              <tbody>{detail.layers.map((l, i) => <tr key={i}><td style={cell}>#{i + 1}</td><td style={cell}>{l.qty}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(l.unitCost)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(l.value)}</td></tr>)}</tbody>
            </table>
          )}
          <h4>Pergerakan bernilai terakhir</h4>
          <table style={tableStyle}>
            <thead><tr>{['Tanggal', 'Jenis', 'Referensi', 'Qty', 'Harga/unit', 'Nilai'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{detail.movements.map((m, i) => <tr key={i}><td style={cell}>{m.date ? fmtDate(m.date) : '-'}</td><td style={cell}>{m.type}</td><td style={cell}>{m.ref || '-'}</td><td style={{ ...cell, color: m.qty > 0 ? '#155724' : '#a71d2a' }}>{m.qty}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(m.unitCost)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(m.value)}</td></tr>)}</tbody>
          </table>
        </Modal>
      )}
    </div>
  );
}

function Cogs() {
  const [f, setF] = useState({ from: '', to: '' });
  const [res, setRes] = useState(null);
  const [error, setError] = useState('');
  const load = useCallback(async () => { try { setRes(await api.get(`/inventory/cogs?from=${f.from}&to=${f.to}`)); setError(''); } catch (e) { setError(e.message); } }, [f]);
  useEffect(() => { load(); }, [load]);
  return (
    <div>
      <div style={{ display: 'flex', gap: '8px', alignItems: 'center', marginBottom: '8px' }}>
        <label>Dari <input type="date" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} style={{ padding: '4px' }} /></label>
        <label>Sampai <input type="date" value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} style={{ padding: '4px' }} /></label>
        <span style={{ fontSize: '12px', color: '#777' }}>(kosong = 1 bulan terakhir)</span>
        <button disabled={!res} onClick={() => downloadCsv(`hpp-${res.from}_${res.to}.csv`, [['Tanggal', 'Material', 'Jenis', 'Alasan', 'Qty', 'Harga/unit', 'Nilai', 'Referensi'], ...res.rows.map((r) => [r.date, r.productName, r.type, r.reason, r.qty, r.unitCost, r.value, r.ref])])} style={btn('#6c757d')}>Ekspor CSV</button>
      </div>
      {error && <Notice msg={{ type: 'err', text: error }} onClose={() => setError('')} />}
      {res && (
        <>
          <Grid><KV label="Total harga pokok barang keluar"><b style={{ fontSize: '20px' }}>{rupiah(res.total)}</b></KV>{res.byType.map((t) => <KV key={t.type} label={TYPE[t.type] || t.type}>{rupiah(t.value)}</KV>)}</Grid>
          <table style={{ ...tableStyle, marginBottom: '10px' }}>
            <thead><tr><th style={headCell}>Material</th><th style={headCell}>Qty keluar</th><th style={headCell}>Harga pokok</th></tr></thead>
            <tbody>{res.byProduct.map((p) => <tr key={p.productId}><td style={cell}>{p.name}</td><td style={cell}>{p.qty}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(p.value)}</td></tr>)}</tbody>
          </table>
          <table style={tableStyle}>
            <thead><tr>{['Tanggal', 'Material', 'Jenis', 'Alasan', 'Qty', 'Harga/unit', 'Nilai', 'Referensi'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {res.rows.map((r, i) => <tr key={i}><td style={cell}>{fmtDate(r.date)}</td><td style={cell}>{r.productName}</td><td style={cell}>{TYPE[r.type] || r.type}</td><td style={cell}>{r.reason}</td><td style={cell}>{r.qty}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.unitCost)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.value)}</td><td style={cell}>{r.ref}</td></tr>)}
              {res.rows.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada barang keluar pada periode ini.</td></tr>}
            </tbody>
          </table>
        </>
      )}
    </div>
  );
}

function Recon({ canWrite }) {
  const recs = useData('/inventory/reconciliations');
  const [f, setF] = useState({ asOf: todayISO(), glAccount: '1-1300 Persediaan', glBalance: '', analysis: '' });
  const [sys, setSys] = useState(null);
  const [msg, setMsg] = useState(null);
  const [detail, setDetail] = useState(null);
  useEffect(() => { api.get('/inventory/valuation').then((v) => setSys(v.totals.totalValue)).catch(() => {}); }, []);
  const diff = f.glBalance === '' || sys === null ? null : Math.round((sys - Number(f.glBalance)) * 100) / 100;
  const save = async () => {
    try { const r = await api.post('/inventory/reconciliations', { ...f, glBalance: Number(f.glBalance) }); await recs.reload(); setMsg({ type: 'ok', text: `Rekonsiliasi ${r.reconNumber} tersimpan (${r.status === 'balanced' ? 'seimbang' : 'ada selisih'}).` }); setF({ ...f, analysis: '' }); } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  const resolve = async (r) => {
    const n = window.prompt('Tindakan perbaikan yang dilakukan (wajib):');
    if (!n || !n.trim()) return;
    try { await api.post(`/inventory/reconciliations/${r.id}/resolve`, { note: n }); await recs.reload(); setDetail(null); setMsg({ type: 'ok', text: 'Selisih ditandai selesai.' }); } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {canWrite ? (
        <div style={{ background: '#f9f9f9', padding: '12px', border: '1px solid #ddd', borderRadius: '6px', marginBottom: '12px' }}>
          <Grid>
            <FormField label="Per tanggal" basis="16%"><input type="date" max={todayISO()} value={f.asOf} onChange={(e) => setF({ ...f, asOf: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Akun buku besar" basis="26%"><input value={f.glAccount} onChange={(e) => setF({ ...f, glAccount: e.target.value })} style={inputStyle} data-testid="rec-account" /></FormField>
            <FormField label="Saldo buku besar (Rp)" basis="20%"><input type="number" min="0" value={f.glBalance} onChange={(e) => setF({ ...f, glBalance: e.target.value })} style={inputStyle} data-testid="rec-gl" /></FormField>
            <FormField label="Nilai persediaan sistem" basis="20%"><b>{sys === null ? '…' : rupiah(sys)}</b></FormField>
          </Grid>
          {diff !== null && <div style={{ color: Math.abs(diff) > 1 ? '#a71d2a' : '#155724', fontWeight: 'bold', marginBottom: '6px' }} data-testid="rec-diff">{Math.abs(diff) > 1 ? `Selisih ${rupiah(diff)} (sistem − buku besar)` : 'Seimbang'}</div>}
          <FormField label="Analisis selisih (wajib bila berselisih)" basis="100%"><input value={f.analysis} onChange={(e) => setF({ ...f, analysis: e.target.value })} style={inputStyle} data-testid="rec-analysis" /></FormField>
          <button disabled={f.glBalance === ''} onClick={save} style={{ ...btn('#28a745'), marginTop: '8px' }} data-testid="save-recon">Simpan rekonsiliasi</button>
        </div>
      ) : <p style={{ color: '#777' }}>Rekonsiliasi dilakukan oleh Finance (Manager/Admin).</p>}
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Per tanggal', 'Akun', 'Nilai sistem', 'Buku besar', 'Selisih', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {recs.data.map((r) => (
            <tr key={r.id} data-testid={`rec-row-${r.reconNumber}`}>
              <td style={cell}><b>{r.reconNumber}</b></td><td style={cell}>{fmtDate(r.asOf)}</td><td style={cell}>{r.glAccount}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.systemValue)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.glBalance)}</td>
              <td style={{ ...cell, textAlign: 'right', color: Math.abs(r.difference) > 1 ? '#a71d2a' : '#155724' }}>{rupiah(r.difference)}</td><td style={cell}><PStatus status={r.status} /></td>
              <td style={cell}><button onClick={() => setDetail(r)} style={btn('#17a2b8')}>Rincian</button></td>
            </tr>
          ))}
          {recs.data.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada rekonsiliasi.</td></tr>}
        </tbody>
      </table>
      {detail && (
        <Modal title={`Rekonsiliasi ${detail.reconNumber}`} onClose={() => setDetail(null)} width={760}>
          <Grid><KV label="Status"><PStatus status={detail.status} /></KV><KV label="Metode">{METHOD[detail.method]}</KV><KV label="Selisih">{rupiah(detail.difference)}</KV></Grid>
          <p><b>Analisis:</b> {detail.analysis || '-'}</p>{detail.resolution ? <p><b>Perbaikan:</b> {detail.resolution}</p> : null}
          <table style={tableStyle}><thead><tr><th style={headCell}>Material (nilai terbesar)</th><th style={headCell}>Qty</th><th style={headCell}>Nilai</th></tr></thead>
            <tbody>{(detail.topProducts || []).map((p, i) => <tr key={i}><td style={cell}>{p.name}</td><td style={cell}>{p.qty}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(p.value)}</td></tr>)}</tbody></table>
          {detail.status === 'variance' && canWrite && <button onClick={() => resolve(detail)} style={{ ...btn('#28a745'), marginTop: '8px' }}>Tandai selisih sudah diperbaiki</button>}
          <HistoryTable history={detail.history} />
        </Modal>
      )}
    </div>
  );
}
