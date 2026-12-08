import React, { useState } from 'react';
import { api } from '../../api';
import { downloadCsv } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, ApprovalPanel, HistoryTable, btn, inputStyle, rupiah, fmtDate, fmtTime, cell, headCell,
  tableStyle, todayISO, normRole,
} from '../procurement/procShared';
import { useInvRef } from './invShared';

const REASONS = { salah_catat: 'Salah pencatatan', hilang: 'Hilang', rusak: 'Rusak', kelebihan: 'Kelebihan / ditemukan', salah_lokasi: 'Salah lokasi', kedaluwarsa: 'Kedaluwarsa', lainnya: 'Lainnya' };

export default function StockCountModule({ role }) {
  const r = normRole(role);
  const ref = useInvRef();
  const counts = useData('/stock-counts');
  const [msg, setMsg] = useState(null);
  const [show, setShow] = useState(false);
  const [editing, setEditing] = useState(null);
  const [form, setForm] = useState({ name: '', warehouseId: '', binIds: [], productIds: [], scheduledDate: todayISO(), notes: '' });
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const open = (c) => {
    setEditing(c ? c.id : null);
    setForm(c ? { name: c.name, warehouseId: c.warehouseId, binIds: c.binIds || [], productIds: c.productIds || [], scheduledDate: c.scheduledDate, notes: c.notes || '' } : { name: '', warehouseId: '', binIds: [], productIds: [], scheduledDate: todayISO(), notes: '' });
    setShow(true); setDetail(null); setMsg(null);
  };
  const toggle = (key, id) => setForm({ ...form, [key]: form[key].includes(id) ? form[key].filter((x) => x !== id) : [...form[key], id] });
  const save = async () => {
    try {
      const saved = editing ? await api.put(`/stock-counts/${editing}`, form) : await api.post('/stock-counts', form);
      await counts.reload(); setShow(false); setDetail(saved); ok(`Jadwal opname ${saved.countNumber} dibuat.`);
    } catch (e) { err(e.message); }
  };
  const reload = async (id, text) => {
    await counts.reload();
    try { setDetail(await api.get(`/stock-counts/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🧮 Stock Opname</h2>
      <p style={{ color: '#666' }}>Jadwalkan penghitungan fisik, input hasil hitung tanpa mengubah saldo, tinjau selisih, ajukan penyesuaian untuk approval, lalu posting stock adjustment.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {counts.error && <Notice msg={{ type: 'err', text: counts.error }} onClose={() => {}} />}
      {!show && <button onClick={() => open(null)} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="new-count">+ Jadwal opname</button>}
      {show && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <Grid>
            <FormField label="Nama *" basis="30%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="cnt-name" /></FormField>
            <FormField label="Gudang *" basis="24%"><select value={form.warehouseId} onChange={(e) => setForm({ ...form, warehouseId: e.target.value, binIds: [] })} style={inputStyle} data-testid="cnt-wh"><option value="">— pilih —</option>{ref.whs.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></FormField>
            <FormField label="Tanggal jadwal *" basis="16%"><input type="date" value={form.scheduledDate} onChange={(e) => setForm({ ...form, scheduledDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Catatan" basis="26%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <b style={{ fontSize: '13px' }}>Lokasi (kosong = seluruh bin gudang)</b>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '8px', margin: '4px 0 10px' }}>
            {ref.binsOf(form.warehouseId).map((b) => <label key={b.id} style={{ fontSize: '13px' }}><input type="checkbox" checked={form.binIds.includes(b.id)} onChange={() => toggle('binIds', b.id)} /> {b.code}</label>)}
          </div>
          <b style={{ fontSize: '13px' }}>Material (kosong = semua material pada lokasi)</b>
          <div style={{ maxHeight: '110px', overflowY: 'auto', border: '1px solid #ddd', background: '#fff', padding: '4px 8px', margin: '4px 0 10px' }}>
            {ref.products.map((p) => <label key={p.id} style={{ display: 'inline-block', width: '33%', fontSize: '13px' }}><input type="checkbox" checked={form.productIds.includes(p.id)} onChange={() => toggle('productIds', p.id)} /> {p.name}</label>)}
          </div>
          <button onClick={save} style={btn('#007bff')} data-testid="save-count">Simpan jadwal</button><button onClick={() => setShow(false)} style={btn('#6c757d')}>Batal</button>
        </div>
      )}
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['No.', 'Nama', 'Gudang', 'Jadwal', 'Baris', 'Selisih', 'Nilai selisih', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {counts.data.map((c) => (
              <tr key={c.id} data-testid={`cnt-row-${c.countNumber}`}>
                <td style={cell}><b>{c.countNumber}</b></td><td style={cell}>{c.name}</td><td style={cell}>{c.warehouseName}</td><td style={cell}>{fmtDate(c.scheduledDate)}</td>
                <td style={cell}>{(c.lines || []).length || '-'}</td><td style={cell}>{c.summary ? c.summary.varianceLines : '-'}</td>
                <td style={{ ...cell, textAlign: 'right' }}>{c.summary ? rupiah(c.summary.varianceValue) : '-'}</td><td style={cell}><PStatus status={c.status} /></td>
                <td style={cell}><button onClick={() => reload(c.id)} style={btn('#17a2b8')}>Rincian</button></td>
              </tr>
            ))}
            {counts.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada jadwal opname.</td></tr>}
          </tbody>
        </table>
      </div>
      {detail && <CountDetail c={detail} role={r} ref2={ref} onClose={() => setDetail(null)} onEdit={() => open(detail)} onChanged={(t) => reload(detail.id, t)} onError={err} onDeleted={async () => { await counts.reload(); setDetail(null); ok('Jadwal dihapus.'); }} />}
    </div>
  );
}

function CountDetail({ c, role, ref2, onClose, onEdit, onChanged, onError, onDeleted }) {
  const [busy, setBusy] = useState(false);
  const [vals, setVals] = useState(() => Object.fromEntries((c.lines || []).map((l) => [l.key, l.countedQty ?? ''])));
  const [rev, setRev] = useState(() => Object.fromEntries((c.lines || []).map((l) => [l.key, { reason: l.reason || '', investigation: l.investigation || '' }])));
  const [recount, setRecount] = useState([]);
  const [extra, setExtra] = useState({ binId: '', productId: '', lotNo: '', countedQty: '' });
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (path, body, text) => run(() => api.post(`/stock-counts/${c.id}${path}`, body), text);
  const lines = c.lines || [];
  const counting = c.status === 'counting';
  const reviewable = ['counted', 'reviewed', 'revision'].includes(c.status);
  const showSystem = !counting;
  const varLines = lines.filter((l) => l.variance);
  const sum = c.summary;
  const byReason = {};
  varLines.forEach((l) => { const k = REASONS[l.reason] || 'Belum ditinjau'; byReason[k] = (byReason[k] || 0) + Math.abs(l.variance * (l.unitCost || 0)); });
  const accuracy = lines.length && c.countedAt ? Math.round(((lines.length - varLines.length) / lines.length) * 1000) / 10 : null;
  const saveCounts = () => post('/counts', { lines: lines.map((l) => ({ key: l.key, countedQty: vals[l.key] === '' ? null : Number(vals[l.key]) })), extraLines: [] }, 'Hasil hitung disimpan (saldo sistem tidak berubah).');
  const exportCsv = () => downloadCsv(`opname-${c.countNumber}.csv`, [
    ['Bin', 'Material', 'Batch', 'Saldo sistem', 'Hasil hitung', 'Selisih', 'Harga pokok', 'Nilai selisih', 'Alasan', 'Investigasi'],
    ...lines.map((l) => [l.binCode, l.name, l.lotNo, l.systemQty, l.countedQty, l.variance, l.unitCost, (l.variance || 0) * (l.unitCost || 0), REASONS[l.reason] || '', l.investigation || '']),
  ]);

  return (
    <Modal title={`${c.countNumber} — ${c.name}`} onClose={onClose} width={1120}>
      <Grid>
        <KV label="Status"><PStatus status={c.status} /></KV><KV label="Gudang">{c.warehouseName}</KV><KV label="Jadwal">{fmtDate(c.scheduledDate)}</KV>
        {c.snapshotAt && <KV label="Saldo dibekukan">{fmtTime(c.snapshotAt)}</KV>}{c.countedAt && <KV label="Selesai dihitung">{fmtTime(c.countedAt)}</KV>}
        {(c.skippedSerialProducts || []).length > 0 && <KV label="Dikecualikan (serial)">{c.skippedSerialProducts.join(', ')}</KV>}
      </Grid>

      {c.status === 'scheduled' && (
        <div style={{ margin: '8px 0' }}>
          <button disabled={busy} onClick={() => post('/start', {}, 'Opname dimulai; saldo sistem dibekukan sebagai acuan.')} style={btn('#28a745')} data-testid="start-count">Mulai opname (bekukan saldo sistem)</button>
          <button onClick={onEdit} style={btn('#007bff')}>Ubah</button>
          <button onClick={async () => { if (window.confirm('Hapus jadwal ini?')) { try { await api.del(`/stock-counts/${c.id}`); await onDeleted(); } catch (e) { onError(e.message); } } }} style={btn('#dc3545')}>Hapus</button>
        </div>
      )}

      {lines.length > 0 && (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{[...(reviewable ? [''] : []), 'Bin', 'Material', 'Batch', 'Saldo sistem', 'Hasil hitung', 'Selisih', 'Nilai selisih', ...(reviewable || ['pending_approval', 'posted'].includes(c.status) ? ['Alasan', 'Investigasi'] : [])].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {lines.map((l) => {
                const v = l.variance;
                const base = counting ? null : v;
                return (
                  <tr key={l.key} style={{ background: base ? '#fff8e1' : undefined }} data-testid={`cl-${l.name}-${l.binCode}`}>
                    {reviewable && <td style={cell}>{v !== 0 && v !== undefined && v !== null && <input type="checkbox" checked={recount.includes(l.key)} onChange={() => setRecount(recount.includes(l.key) ? recount.filter((x) => x !== l.key) : [...recount, l.key])} title="hitung ulang" />}</td>}
                    <td style={cell}>{l.binCode || '-'}</td><td style={cell}>{l.name}{l.extra ? ' (temuan)' : ''}</td><td style={cell}>{l.lotNo || '-'}</td>
                    <td style={cell}>{showSystem ? l.systemQty : '•••'}</td>
                    <td style={cell}>{counting ? <input type="number" min="0" value={vals[l.key] ?? ''} onChange={(e) => setVals({ ...vals, [l.key]: e.target.value })} style={{ ...inputStyle, width: '90px' }} data-testid={`cnt-in-${l.name}-${l.binCode}`} /> : (l.countedQty ?? '-')}</td>
                    <td style={{ ...cell, color: v > 0 ? '#155724' : v < 0 ? '#a71d2a' : '#333' }}>{counting || v === undefined || v === null ? '-' : v}</td>
                    <td style={{ ...cell, textAlign: 'right' }}>{!counting && v ? rupiah(v * (l.unitCost || 0)) : '-'}</td>
                    {(reviewable || ['pending_approval', 'posted'].includes(c.status)) && (
                      <>
                        <td style={cell}>{reviewable && v ? <select value={rev[l.key]?.reason || ''} onChange={(e) => setRev({ ...rev, [l.key]: { ...rev[l.key], reason: e.target.value } })} style={inputStyle} data-testid={`rev-reason-${l.name}-${l.binCode}`}><option value="">— alasan —</option>{Object.entries(REASONS).map(([k, t]) => <option key={k} value={k}>{t}</option>)}</select> : (REASONS[l.reason] || '-')}</td>
                        <td style={cell}>{reviewable && v ? <input value={rev[l.key]?.investigation || ''} onChange={(e) => setRev({ ...rev, [l.key]: { ...rev[l.key], investigation: e.target.value } })} style={inputStyle} /> : (l.investigation || '-')}</td>
                      </>
                    )}
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {counting && (
        <div style={{ margin: '10px 0' }}>
          <button disabled={busy} onClick={saveCounts} style={btn('#007bff')} data-testid="save-counts">Simpan hasil hitung</button>
          <button disabled={busy} onClick={() => run(async () => { await api.post(`/stock-counts/${c.id}/counts`, { lines: lines.map((l) => ({ key: l.key, countedQty: vals[l.key] === '' ? null : Number(vals[l.key]) })), extraLines: [] }); await api.post(`/stock-counts/${c.id}/finish`, {}); }, 'Penghitungan selesai; selisih dihitung.')} style={btn('#28a745')} data-testid="finish-count">Selesai menghitung & bandingkan</button>
          <div style={{ background: '#f9f9f9', padding: '8px', marginTop: '8px', borderRadius: '6px' }}>
            <b style={{ fontSize: '13px' }}>Temuan barang di luar daftar</b>
            <div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap', marginTop: '4px' }}>
              <select value={extra.binId} onChange={(e) => setExtra({ ...extra, binId: e.target.value })} style={{ padding: '5px' }}><option value="">bin…</option>{ref2.binsOf(c.warehouseId).map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}</select>
              <select value={extra.productId} onChange={(e) => setExtra({ ...extra, productId: e.target.value })} style={{ padding: '5px' }}><option value="">material…</option>{ref2.products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select>
              <input placeholder="batch" value={extra.lotNo} onChange={(e) => setExtra({ ...extra, lotNo: e.target.value })} style={{ padding: '5px', width: '90px' }} />
              <input type="number" min="1" placeholder="qty" value={extra.countedQty} onChange={(e) => setExtra({ ...extra, countedQty: e.target.value })} style={{ padding: '5px', width: '80px' }} />
              <button disabled={busy || !extra.binId || !extra.productId || !extra.countedQty} onClick={() => post('/counts', { lines: [], extraLines: [{ ...extra, countedQty: Number(extra.countedQty) }] }, 'Temuan ditambahkan.')} style={btn('#17a2b8')}>Tambah</button>
            </div>
          </div>
        </div>
      )}

      {reviewable && (
        <div style={{ margin: '10px 0' }}>
          <button disabled={busy} onClick={() => post('/review', { lines: varLines.map((l) => ({ key: l.key, reason: rev[l.key]?.reason || '', investigation: rev[l.key]?.investigation || '' })) }, 'Peninjauan disimpan.')} style={btn('#007bff')} data-testid="save-review">Simpan peninjauan</button>
          <button disabled={busy || recount.length === 0} onClick={() => post('/recount', { keys: recount }, 'Baris yang dipilih dikembalikan untuk dihitung ulang.')} style={btn('#ffc107', '#000')}>Hitung ulang baris terpilih</button>
          {c.status === 'reviewed' && <button disabled={busy} onClick={() => post('/propose', {}, 'Penyesuaian diajukan untuk approval.')} style={btn('#28a745')} data-testid="propose-adj">Ajukan penyesuaian stok</button>}
          {c.status === 'counted' && <span style={{ fontSize: '12px', color: '#856404' }}> Beri alasan pada semua baris berselisih, lalu simpan peninjauan.</span>}
        </div>
      )}
      {['draft', 'scheduled', 'counting', 'counted', 'reviewed', 'revision', 'pending_approval'].includes(c.status) && c.status !== 'scheduled' && (
        <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) post('/cancel', { note: n }, 'Opname dibatalkan.'); }} style={btn('#6c757d')}>Batalkan opname</button>
      )}

      {sum && (
        <div style={{ background: '#f1f8ff', padding: '10px 14px', borderRadius: '6px', margin: '12px 0' }} data-testid="count-summary">
          <b>Laporan selisih</b>
          <Grid>
            <KV label="Baris dihitung">{sum.lines}</KV><KV label="Baris berselisih">{sum.varianceLines}</KV><KV label="Akurasi baris">{accuracy}%</KV>
            <KV label="Lebih (unit)">{sum.surplusQty}</KV><KV label="Kurang (unit)">{sum.shortageQty}</KV><KV label="Nilai selisih bersih"><b style={{ color: sum.varianceValue < 0 ? '#a71d2a' : '#155724' }}>{rupiah(sum.varianceValue)}</b></KV>
          </Grid>
          {Object.keys(byReason).length > 0 && <div style={{ fontSize: '12px' }}>Menurut alasan: {Object.entries(byReason).map(([k, v]) => `${k} ${rupiah(v)}`).join(' · ')}</div>}
          <button onClick={exportCsv} style={{ ...btn('#6c757d'), marginTop: '6px' }}>Ekspor CSV</button>
        </div>
      )}
      {(c.journal || []).length > 0 && (
        <table style={tableStyle}>
          <thead><tr><th style={headCell}>Jurnal penyesuaian persediaan</th><th style={headCell}>Debit</th><th style={headCell}>Kredit</th></tr></thead>
          <tbody>{c.journal.map((j, i) => <tr key={i}><td style={cell}>{j.account}</td><td style={{ ...cell, textAlign: 'right' }}>{j.debit ? rupiah(j.debit) : ''}</td><td style={{ ...cell, textAlign: 'right' }}>{j.credit ? rupiah(j.credit) : ''}</td></tr>)}</tbody>
        </table>
      )}
      <ApprovalPanel type="stockcount" doc={c} role={role} onDone={onChanged} onError={onError} />
      <HistoryTable history={c.history} />
    </Modal>
  );
}
