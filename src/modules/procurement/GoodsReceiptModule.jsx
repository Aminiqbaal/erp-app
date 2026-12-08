import React, { useState } from 'react';
import { api } from '../../api';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, ApprovalPanel, HistoryTable, btn, inputStyle, rupiah, fmtDate,
  cell, headCell, tableStyle, todayISO, normRole,
} from './procShared';

const RECEIVABLE = ['', 'issued', 'confirmed', 'partially_received'];
const EXC_LABEL = { shortage: 'Kekurangan vs surat jalan', over_receipt: 'Kelebihan penerimaan', damaged: 'Rusak', wrong_item: 'Salah barang', expired: 'Kedaluwarsa', rejected: 'Ditolak pemeriksaan' };
const emptyHead = () => ({ poId: '', receiptDate: todayISO(), deliveryNoteNumber: '', warehouse: '', notes: '' });

export default function GoodsReceiptModule({ role }) {
  const r = normRole(role);
  const grs = useData('/goods-receipts');
  const pos = useData('/purchase-orders');
  const [msg, setMsg] = useState(null);
  const [showForm, setShowForm] = useState(false);
  const [editing, setEditing] = useState(null);
  const [head, setHead] = useState(emptyHead());
  const [po, setPo] = useState(null);
  const [lines, setLines] = useState([]);
  const [saving, setSaving] = useState(false);
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const receivable = pos.data.filter((p) => RECEIVABLE.includes(p.status || '') && (p.items || []).some((i) => Number(i.qty) > Number(i.receivedQty || 0)));
  const mkLines = (p, existing) => (p.items || []).map((it, i) => {
    const ex = (existing || []).find((x) => Number(x.poLine) === i);
    return ex
      ? { poLine: i, dn: ex.deliveryNoteQty, recv: ex.receivedQty, cond: ex.condition, acc: ex.acceptedQty, note: ex.note || '' }
      : { poLine: i, dn: '', recv: '', cond: 'good', acc: '', note: '' };
  });
  const pickPO = async (id) => {
    setHead({ ...head, poId: id });
    if (!id) { setPo(null); setLines([]); return; }
    try { const p = await api.get(`/purchase-orders/${id}`); setPo(p); setLines(mkLines(p)); } catch (e) { err(e.message); }
  };
  const openNew = () => { setEditing(null); setHead(emptyHead()); setPo(null); setLines([]); setShowForm(true); setMsg(null); };
  const openEdit = async (gr) => {
    try {
      const p = await api.get(`/purchase-orders/${gr.poId}`);
      setEditing(gr.id); setPo(p);
      setHead({ poId: gr.poId, receiptDate: gr.receiptDate, deliveryNoteNumber: gr.deliveryNoteNumber, warehouse: gr.warehouse || '', notes: gr.notes || '' });
      setLines(mkLines(p, gr.items)); setShowForm(true); setDetail(null); setMsg(null);
    } catch (e) { err(e.message); }
  };
  const setLine = (i, patch) => setLines(lines.map((l, idx) => (idx === i ? { ...l, ...patch } : l)));
  const payload = () => ({
    ...head,
    items: lines.filter((l) => Number(l.recv) > 0 || Number(l.dn) > 0).map((l) => ({
      poLine: l.poLine, receivedQty: Number(l.recv || 0), deliveryNoteQty: l.dn === '' ? undefined : Number(l.dn),
      acceptedQty: l.acc === '' ? undefined : Number(l.acc), condition: l.cond, note: l.note,
    })),
  });
  const save = async () => {
    setSaving(true); setMsg(null);
    try {
      const saved = editing ? await api.put(`/goods-receipts/${editing}`, payload()) : await api.post('/goods-receipts', payload());
      await grs.reload(); setShowForm(false); setDetail(saved);
      ok(`GR ${saved.grNumber} tersimpan sebagai draft${saved.hasExceptions ? ' (ada exception)' : ''}. Ajukan/posting dari rincian GR.`);
    } catch (e) { err(e.message); } finally { setSaving(false); }
  };
  const reloadDetail = async (id, text) => {
    await Promise.all([grs.reload(), pos.reload()]);
    try { setDetail(await api.get(`/goods-receipts/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };

  const remaining = (i) => Number(po.items[i].qty) - Number(po.items[i].receivedQty || 0);
  const flag = (l, i) => {
    const out = [];
    const recv = Number(l.recv || 0);
    const dn = l.dn === '' ? recv : Number(l.dn);
    const acc = l.acc === '' ? (l.cond === 'good' ? recv : 0) : Number(l.acc);
    if (dn > recv) out.push(`kurang ${dn - recv}`);
    if (recv > remaining(i)) out.push(`lebih ${recv - remaining(i)}`);
    if (recv - acc > 0 || (l.cond !== 'good' && recv > 0)) out.push(`ditolak ${recv - acc}`);
    return out.join(', ');
  };

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>📥 Goods Receipt</h2>
      <p style={{ color: '#666' }}>Catat penerimaan barang terhadap PO. Selisih, kerusakan, dan kekurangan tercatat sebagai exception; stok bertambah sebesar qty yang lolos pemeriksaan.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {grs.error && <Notice msg={{ type: 'err', text: grs.error }} onClose={() => {}} />}
      {!showForm && <button onClick={openNew} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="new-gr">+ Penerimaan baru</button>}

      {showForm && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <h3 style={{ marginTop: 0 }}>{editing ? 'Ubah penerimaan' : 'Penerimaan baru'}</h3>
          <Grid>
            <FormField label="Purchase Order *" basis="40%">
              <select disabled={!!editing} value={head.poId} onChange={(e) => pickPO(e.target.value)} style={inputStyle} data-testid="gr-po">
                <option value="">— pilih PO yang dapat diterima —</option>
                {receivable.concat(po && !receivable.some((x) => x.id === po.id) ? [po] : []).map((p) => <option key={p.id} value={p.id}>{p.poNumber} — {p.supplierName}</option>)}
              </select>
            </FormField>
            <FormField label="Tgl penerimaan *" basis="18%"><input type="date" max={todayISO()} value={head.receiptDate} onChange={(e) => setHead({ ...head, receiptDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="No. surat jalan *" basis="20%"><input value={head.deliveryNoteNumber} onChange={(e) => setHead({ ...head, deliveryNoteNumber: e.target.value })} style={inputStyle} data-testid="gr-dn" /></FormField>
            <FormField label="Gudang" basis="15%"><input value={head.warehouse} onChange={(e) => setHead({ ...head, warehouse: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          {po && (
            <div style={{ overflowX: 'auto' }}>
              <table style={tableStyle}>
                <thead><tr>{['Item', 'Dipesan', 'Sudah diterima', 'Sisa', 'Qty surat jalan', 'Qty diterima', 'Kondisi', 'Qty lolos periksa', 'Catatan', 'Exception'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
                <tbody>
                  {po.items.map((it, i) => (
                    <tr key={i}>
                      <td style={cell}>{it.name}{it.itemType === 'service' ? ' (jasa)' : ''}</td><td style={cell}>{it.qty}</td><td style={cell}>{it.receivedQty || 0}</td><td style={cell}><b>{remaining(i)}</b></td>
                      <td style={cell}><input type="number" min="0" value={lines[i]?.dn ?? ''} onChange={(e) => setLine(i, { dn: e.target.value })} style={{ ...inputStyle, width: '80px' }} /></td>
                      <td style={cell}><input type="number" min="0" value={lines[i]?.recv ?? ''} onChange={(e) => setLine(i, { recv: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`gr-recv-${i}`} /></td>
                      <td style={cell}>
                        <select value={lines[i]?.cond || 'good'} onChange={(e) => setLine(i, { cond: e.target.value })} style={inputStyle} data-testid={`gr-cond-${i}`}>
                          <option value="good">Baik</option><option value="damaged">Rusak</option><option value="wrong_item">Salah barang</option><option value="expired">Kedaluwarsa</option>
                        </select>
                      </td>
                      <td style={cell}><input type="number" min="0" placeholder="otomatis" value={lines[i]?.acc ?? ''} onChange={(e) => setLine(i, { acc: e.target.value })} style={{ ...inputStyle, width: '90px' }} data-testid={`gr-acc-${i}`} /></td>
                      <td style={cell}><input value={lines[i]?.note || ''} onChange={(e) => setLine(i, { note: e.target.value })} style={inputStyle} /></td>
                      <td style={{ ...cell, color: '#a71d2a', fontSize: '12px' }}>{lines[i] ? flag(lines[i], i) : ''}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <FormField label="Catatan" basis="100%"><input value={head.notes} onChange={(e) => setHead({ ...head, notes: e.target.value })} style={inputStyle} /></FormField>
          <div style={{ marginTop: '12px' }}>
            <button disabled={saving || !po} onClick={save} style={btn('#007bff')} data-testid="save-gr">{saving ? 'Menyimpan…' : 'Simpan draft'}</button>
            <button onClick={() => setShowForm(false)} style={btn('#6c757d')}>Batal</button>
          </div>
        </div>
      )}

      {grs.loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['No. GR', 'Tgl', 'PO', 'Supplier', 'Surat jalan', 'Nilai diterima', 'Exception', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {grs.data.map((g) => (
                <tr key={g.id} data-testid={`gr-row-${g.grNumber}`}>
                  <td style={cell}><b>{g.grNumber}</b></td><td style={cell}>{fmtDate(g.receiptDate)}</td><td style={cell}>{g.poNumber}</td><td style={cell}>{g.supplierName}</td>
                  <td style={cell}>{g.deliveryNoteNumber}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(g.receivedValue)}</td>
                  <td style={cell}>{g.hasExceptions ? <span style={{ color: '#a71d2a' }}>⚠ {(g.exceptions || []).length}</span> : '-'}</td>
                  <td style={cell}><PStatus status={g.status} /></td>
                  <td style={cell}><button onClick={() => reloadDetail(g.id)} style={btn('#17a2b8')}>Rincian</button></td>
                </tr>
              ))}
              {grs.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada penerimaan.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {detail && <GRDetail g={detail} role={r} onClose={() => setDetail(null)} onEdit={() => openEdit(detail)} onChanged={(t) => reloadDetail(detail.id, t)} onError={err} onDeleted={async () => { await grs.reload(); setDetail(null); ok('GR dihapus.'); }} />}
    </div>
  );
}

function GRDetail({ g, role, onClose, onEdit, onChanged, onError, onDeleted }) {
  const [busy, setBusy] = useState(false);
  const editable = ['draft', 'revision'].includes(g.status);
  const submit = async () => {
    setBusy(true);
    try { const res = await api.post(`/goods-receipts/${g.id}/submit`, {}); await onChanged(res.status === 'posted' ? 'GR diposting; stok dan PO diperbarui.' : 'GR diajukan untuk approval.'); } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  return (
    <Modal title={`Goods Receipt ${g.grNumber}`} onClose={onClose} width={1040}>
      <Grid>
        <KV label="Status"><PStatus status={g.status} /></KV><KV label="PO">{g.poNumber}</KV><KV label="Supplier">{g.supplierName}</KV>
        <KV label="Tgl penerimaan">{fmtDate(g.receiptDate)}</KV><KV label="No. surat jalan">{g.deliveryNoteNumber}</KV><KV label="Gudang">{g.warehouse}</KV>
        <KV label="Nilai diterima"><b>{rupiah(g.receivedValue)}</b></KV><KV label="Dibuat oleh">{g.createdByName}</KV>
        {g.status === 'posted' ? <KV label="Stok diperbarui">{g.stockUpdated} produk</KV> : null}
      </Grid>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['Item', 'Dipesan', 'Sisa sebelumnya', 'Surat jalan', 'Diterima', 'Lolos periksa', 'Ditolak', 'Kondisi', 'Catatan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {(g.items || []).map((it, i) => (
              <tr key={i}><td style={cell}>{it.name}</td><td style={cell}>{it.orderedQty}</td><td style={cell}>{it.remainingBefore}</td><td style={cell}>{it.deliveryNoteQty}</td><td style={cell}>{it.receivedQty}</td>
                <td style={cell}><b>{it.acceptedQty}</b></td><td style={cell}>{it.rejectedQty}</td><td style={cell}><PStatus status={it.condition} /></td><td style={cell}>{it.note || '-'}</td></tr>
            ))}
          </tbody>
        </table>
      </div>
      {(g.exceptions || []).length > 0 && (
        <div style={{ background: '#fdf1f2', border: '1px solid #f1b0b7', borderRadius: '6px', padding: '8px 12px', margin: '10px 0' }}>
          <b>Exception penerimaan</b>
          <ul style={{ margin: '4px 0 0 18px' }}>{g.exceptions.map((e, i) => <li key={i}>{EXC_LABEL[e.type] || e.type}: {e.itemName} — {e.qty}{e.note ? ` (${e.note})` : ''}</li>)}</ul>
        </div>
      )}
      {g.notes ? <KV label="Catatan">{g.notes}</KV> : null}
      {editable && (
        <div style={{ margin: '10px 0' }}>
          <button disabled={busy} onClick={submit} style={btn('#28a745')} data-testid="submit-gr">{g.hasExceptions ? 'Ajukan approval' : 'Posting penerimaan'}</button>
          <button onClick={onEdit} style={btn('#007bff')}>Ubah</button>
          <button onClick={async () => { if (window.confirm('Hapus GR ini?')) { try { await api.del(`/goods-receipts/${g.id}`); await onDeleted(); } catch (e) { onError(e.message); } } }} style={btn('#dc3545')}>Hapus</button>
        </div>
      )}
      <ApprovalPanel type="gr" doc={g} role={role} onDone={onChanged} onError={onError} />
      <HistoryTable history={g.history} />
    </Modal>
  );
}
