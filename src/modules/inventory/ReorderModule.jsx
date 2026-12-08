import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, ApprovalPanel, HistoryTable, btn, inputStyle, rupiah, fmtDate, cell, headCell, tableStyle,
  todayISO, normRole,
} from '../procurement/procShared';
import { useInvRef, saveParam } from './invShared';

export default function ReorderModule({ role }) {
  const [tab, setTab] = useState('rec');
  const [jump, setJump] = useState(null);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🔔 Reorder Point & Replenishment</h2>
      <p style={{ color: '#666' }}>Posisi persediaan = stok − reservasi + pesanan berjalan (PO terbuka & PR disetujui). Peringatan saat melewati reorder point/safety stock, lalu usulan disetujui dan diteruskan menjadi PR atau transfer.</p>
      <TabBar tabs={[['rec', 'Peringatan & rekomendasi'], ['param', 'Parameter material'], ['prop', 'Usulan replenishment']]} value={tab} onChange={(t) => { setTab(t); setJump(null); }} />
      {tab === 'rec' && <Recommendations onCreated={(p) => { setJump(p); setTab('prop'); }} />}
      {tab === 'param' && <Params />}
      {tab === 'prop' && <Proposals role={normRole(role)} jump={jump} />}
    </div>
  );
}

function Recommendations({ onCreated }) {
  const ref = useInvRef();
  const rows = useData('/inventory/replenishment');
  const [sel, setSel] = useState({});
  const [msg, setMsg] = useState(null);
  const [filter, setFilter] = useState('alert');
  const shown = rows.data.filter((r) => (filter === 'alert' ? r.status !== 'ok' : filter === 'all' || r.status === filter));
  const toggle = (r) => setSel(sel[r.productId] ? Object.fromEntries(Object.entries(sel).filter(([k]) => k !== r.productId)) : { ...sel, [r.productId]: { qty: r.suggestedQty || r.reorderPoint, action: 'purchase', fromWarehouseId: '', toWarehouseId: '' } });
  const setS = (pid, patch) => setSel({ ...sel, [pid]: { ...sel[pid], ...patch } });
  const create = async () => {
    try {
      const lines = Object.entries(sel).map(([productId, v]) => ({ productId, qty: Number(v.qty), action: v.action, fromWarehouseId: v.fromWarehouseId, toWarehouseId: v.toWarehouseId }));
      const p = await api.post('/replenishments', { note: '', lines });
      setSel({}); await rows.reload(); onCreated(p);
    } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  const crit = rows.data.filter((r) => r.status === 'critical').length;
  const reo = rows.data.filter((r) => r.status === 'reorder').length;

  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {rows.error && <Notice msg={{ type: 'err', text: rows.error }} onClose={() => {}} />}
      <Grid>
        <KV label="Kritis (≤ safety stock / habis)"><b style={{ color: crit ? '#a71d2a' : '#155724', fontSize: '20px' }} data-testid="crit-count">{crit}</b></KV>
        <KV label="Perlu dipesan (≤ reorder point)"><b style={{ color: reo ? '#856404' : '#155724', fontSize: '20px' }} data-testid="reo-count">{reo}</b></KV>
        <KV label="Material berparameter">{rows.data.length}</KV>
      </Grid>
      <div style={{ display: 'flex', gap: '8px', marginBottom: '8px' }}>
        <select value={filter} onChange={(e) => setFilter(e.target.value)} style={{ padding: '6px' }}><option value="alert">Perlu tindakan</option><option value="all">Semua</option><option value="critical">Kritis</option><option value="reorder">Perlu dipesan</option></select>
        <button disabled={Object.keys(sel).length === 0} onClick={create} style={btn('#28a745')} data-testid="make-proposal">Buat usulan dari {Object.keys(sel).length} material terpilih</button>
      </div>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['', 'Material', 'Stok', 'Reservasi', 'Tersedia', 'PO berjalan', 'PR disetujui', 'Posisi', 'ROP', 'Safety', 'Status', 'Usulan qty', 'Tindakan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {shown.map((r) => {
              const s = sel[r.productId];
              return (
                <tr key={r.productId} style={{ background: r.status === 'critical' ? '#fdf1f2' : r.status === 'reorder' ? '#fffaf0' : undefined }} data-testid={`rec-${r.name}`}>
                  <td style={cell}>{r.status !== 'ok' && <input type="checkbox" checked={!!s} onChange={() => toggle(r)} data-testid={`rec-pick-${r.name}`} />}</td>
                  <td style={cell}><b>{r.name}</b>{r.inProposal > 0 && <div style={{ fontSize: '11px', color: '#856404' }}>sudah di usulan: {r.inProposal}</div>}</td>
                  <td style={cell}>{r.onHand}</td><td style={cell}>{r.reserved}</td><td style={cell}>{r.available}</td><td style={cell}>{r.onOrderPO}</td><td style={cell}>{r.onOrderPR}</td><td style={cell}><b>{r.position}</b></td>
                  <td style={cell}>{r.reorderPoint}</td><td style={cell}>{r.safetyStock}</td><td style={cell}><PStatus status={r.status} /></td>
                  <td style={cell}>{s ? <input type="number" min="1" value={s.qty} onChange={(e) => setS(r.productId, { qty: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`rec-qty-${r.name}`} /> : (r.suggestedQty || '-')}</td>
                  <td style={cell}>
                    {s ? (
                      <>
                        <select value={s.action} onChange={(e) => setS(r.productId, { action: e.target.value })} style={{ padding: '4px' }} data-testid={`rec-action-${r.name}`}><option value="purchase">Beli (PR)</option><option value="transfer">Transfer</option></select>
                        {s.action === 'transfer' && <>
                          <select value={s.fromWarehouseId} onChange={(e) => setS(r.productId, { fromWarehouseId: e.target.value })} style={{ padding: '4px' }}><option value="">dari…</option>{ref.whs.map((w) => <option key={w.id} value={w.id}>{w.code} ({r.warehouseStock?.[w.id] || 0})</option>)}</select>
                          <select value={s.toWarehouseId} onChange={(e) => setS(r.productId, { toWarehouseId: e.target.value })} style={{ padding: '4px' }}><option value="">ke…</option>{ref.whs.map((w) => <option key={w.id} value={w.id}>{w.code}</option>)}</select>
                        </>}
                      </>
                    ) : '-'}
                  </td>
                </tr>
              );
            })}
            {shown.length === 0 && <tr><td colSpan={13} style={{ ...cell, textAlign: 'center', color: '#155724' }}>✅ Tidak ada material di bawah reorder point (atau belum ada parameter; atur di tab Parameter material).</td></tr>}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function Params() {
  const params = useData('/inventory/params');
  const [edit, setEdit] = useState({});
  const [msg, setMsg] = useState(null);
  const val = (r, k) => (edit[r.productId]?.[k] !== undefined ? edit[r.productId][k] : r[k]);
  const set = (r, k, v) => setEdit({ ...edit, [r.productId]: { ...edit[r.productId], [k]: v } });
  const save = async (r) => {
    const e = edit[r.productId] || {};
    try {
      await saveParam(r, Object.fromEntries(Object.entries(e).map(([k, v]) => [k, Number(v)])));
      setEdit({ ...edit, [r.productId]: {} }); await params.reload(); setMsg({ type: 'ok', text: `Parameter ${r.name} tersimpan.` });
    } catch (x) { setMsg({ type: 'err', text: x.message }); }
  };
  const suggest = async (r) => {
    try {
      const s = await api.get(`/inventory/params/${r.productId}/suggest`);
      setEdit({ ...edit, [r.productId]: { ...edit[r.productId], reorderPoint: s.reorderPoint, safetyStock: s.safetyStock, avgDailyDemand: s.avgDailyDemand, leadTimeDays: s.leadTimeDays } });
      setMsg({ type: 'ok', text: `Usulan ${r.name}: ${s.basis}. Periksa lalu simpan.` });
    } catch (x) { setMsg({ type: 'err', text: x.message }); }
  };
  const inp = (r, k, w = 80) => <input type="number" min="0" value={val(r, k) ?? ''} onChange={(e) => set(r, k, e.target.value)} style={{ ...inputStyle, width: `${w}px` }} data-testid={`par-${k}-${r.name}`} />;
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['Material', 'Stok', 'Reorder point', 'Safety stock', 'Lead time (hari)', 'Permintaan/hari', 'Stok maks (opsional)', 'Qty pesan min', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {params.data.map((r) => (
              <tr key={r.productId} data-testid={`par-row-${r.name}`}>
                <td style={cell}><b>{r.name}</b></td><td style={cell}>{r.stock}</td><td style={cell}>{inp(r, 'reorderPoint')}</td><td style={cell}>{inp(r, 'safetyStock')}</td><td style={cell}>{inp(r, 'leadTimeDays')}</td>
                <td style={cell}>{inp(r, 'avgDailyDemand')}</td><td style={cell}>{inp(r, 'maxStock')}</td><td style={cell}>{inp(r, 'minOrderQty')}</td>
                <td style={cell}><button onClick={() => suggest(r)} style={btn('#17a2b8')} data-testid={`par-suggest-${r.name}`}>Hitung usulan</button><button disabled={!Object.keys(edit[r.productId] || {}).length} onClick={() => save(r)} style={btn('#28a745')} data-testid={`par-save-${r.name}`}>Simpan</button></td>
              </tr>
            ))}
            {params.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada material.</td></tr>}
          </tbody>
        </table>
      </div>
      <p style={{ fontSize: '12px', color: '#777' }}>“Hitung usulan”: permintaan harian dan simpangan baku 90 hari dari Sales Order; safety stock = 1,65 × σ × √lead time; reorder point = permintaan/hari × lead time + safety stock.</p>
    </div>
  );
}

function Proposals({ role, jump }) {
  const props = useData('/replenishments');
  const ccs = useData('/cost-centers');
  const [msg, setMsg] = useState(null);
  const [detail, setDetail] = useState(jump || null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const reload = async (id, text) => {
    await props.reload();
    try { setDetail(await api.get(`/replenishments/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Uraian', 'Baris', 'Estimasi nilai', 'Dibuat oleh', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {props.data.map((p) => (
            <tr key={p.id} data-testid={`prop-row-${p.replenNumber}`}><td style={cell}><b>{p.replenNumber}</b></td><td style={cell}>{p.name}</td><td style={cell}>{(p.lines || []).length}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(p.estimatedValue)}</td><td style={cell}>{p.createdByName}</td><td style={cell}><PStatus status={p.status} /></td>
              <td style={cell}><button onClick={() => reload(p.id)} style={btn('#17a2b8')}>Rincian</button></td></tr>
          ))}
          {props.data.length === 0 && <tr><td colSpan={7} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada usulan.</td></tr>}
        </tbody>
      </table>
      {detail && <PropDetail p={detail} role={role} ccs={ccs.data.filter((c) => c.active !== false)} onClose={() => setDetail(null)} onChanged={(t) => reload(detail.id, t)} onError={err} onDeleted={async () => { await props.reload(); setDetail(null); ok('Usulan dihapus.'); }} />}
    </div>
  );
}

function PropDetail({ p, role, ccs, onClose, onChanged, onError, onDeleted }) {
  const [busy, setBusy] = useState(false);
  const [cv, setCv] = useState({ costCenterId: '', requiredDate: '', category: '' });
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (path, body, text) => run(() => api.post(`/replenishments/${p.id}${path}`, body), text);
  const hasPurchase = (p.lines || []).some((l) => l.action === 'purchase');
  return (
    <Modal title={`${p.replenNumber} — ${p.name}`} onClose={onClose} width={960}>
      <Grid><KV label="Status"><PStatus status={p.status} /></KV><KV label="Estimasi nilai">{rupiah(p.estimatedValue)}</KV><KV label="Dibuat oleh">{p.createdByName}</KV></Grid>
      <table style={tableStyle}>
        <thead><tr>{['Material', 'Qty', 'Tindakan', 'Dari', 'Ke', 'Est. harga/unit'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{(p.lines || []).map((l, i) => <tr key={i}><td style={cell}>{l.name}</td><td style={cell}>{l.qty}</td><td style={cell}>{l.action === 'purchase' ? 'Pembelian (PR)' : 'Transfer'}</td><td style={cell}>{l.fromWarehouseName || '-'}</td><td style={cell}>{l.toWarehouseName || '-'}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(l.estUnitCost)}</td></tr>)}</tbody>
      </table>
      <div style={{ margin: '10px 0' }}>
        {['draft', 'revision'].includes(p.status) && <button disabled={busy} onClick={() => post('/submit', {}, 'Usulan diajukan untuk approval.')} style={btn('#28a745')} data-testid="submit-proposal">Ajukan approval</button>}
        {p.status === 'draft' && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus usulan ini?')) { try { await api.del(`/replenishments/${p.id}`); await onDeleted(); } catch (e) { onError(e.message); } } }} style={btn('#dc3545')}>Hapus</button>}
        {['draft', 'revision', 'pending_approval', 'approved'].includes(p.status) && <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) post('/cancel', { note: n }, 'Usulan dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>}
      </div>
      {p.status === 'approved' && (
        <div style={{ background: '#f6fff6', padding: '12px', borderRadius: '6px', margin: '10px 0' }}>
          <b>Teruskan menjadi dokumen pengadaan</b>
          {hasPurchase && (
            <Grid>
              <FormField label="Cost center PR *" basis="28%"><select value={cv.costCenterId} onChange={(e) => setCv({ ...cv, costCenterId: e.target.value })} style={inputStyle} data-testid="cv-cc"><option value="">— pilih —</option>{ccs.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>
              <FormField label="Tanggal dibutuhkan *" basis="18%"><input type="date" min={todayISO()} value={cv.requiredDate} onChange={(e) => setCv({ ...cv, requiredDate: e.target.value })} style={inputStyle} data-testid="cv-date" /></FormField>
              <FormField label="Kategori" basis="18%"><input value={cv.category} onChange={(e) => setCv({ ...cv, category: e.target.value })} style={inputStyle} /></FormField>
            </Grid>
          )}
          <button disabled={busy} onClick={() => post('/convert', cv, 'Dokumen PR/transfer draft berhasil dibuat.')} style={btn('#17a2b8')} data-testid="convert-btn">Buat PR / transfer draft</button>
        </div>
      )}
      {(p.createdDocs || []).length > 0 && <p style={{ fontSize: '13px' }} data-testid="created-docs">Dokumen dibuat: <b>{p.createdDocs.join(', ')}</b></p>}
      {(p.convertWarnings || []).length > 0 && <ul style={{ color: '#856404', fontSize: '12px' }}>{p.convertWarnings.map((w, i) => <li key={i}>{w}</li>)}</ul>}
      <ApprovalPanel type="replen" doc={p} role={role} onDone={onChanged} onError={onError} />
      <HistoryTable history={p.history} />
    </Modal>
  );
}
