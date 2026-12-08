import React, { useState, useEffect } from 'react';
import { api } from '../../api';
import { TabBar, downloadCsv } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, ApprovalPanel, HistoryTable, btn, inputStyle, rupiah, fmtDate, fmtTime, cell, headCell,
  tableStyle, todayISO, normRole, hasMenu,
} from '../procurement/procShared';
import { useInvRef, parseList, TRACK_LABEL } from './invShared';

const IN_REASONS = { purchase_direct: 'Pembelian langsung (tanpa PO/GR)', sales_return: 'Retur penjualan', production: 'Hasil produksi', opening: 'Saldo awal', other: 'Lainnya' };
const OUT_REASONS = { sales: 'Penjualan / pengiriman', usage: 'Pemakaian internal', purchase_return: 'Retur ke supplier', damaged: 'Rusak / kedaluwarsa', sample: 'Sampel', other: 'Lainnya' };
const blankLine = () => ({ productId: '', binId: '', qty: '', unitCost: '', lotNo: '', mfgDate: '', expiryDate: '', serials: '', note: '' });
const emptyForm = (type) => ({ type, warehouseId: '', reason: type === 'in' ? 'purchase_direct' : 'sales', refType: 'manual', refId: '', refNumber: '', partner: '', docDate: todayISO(), additionalCost: '', notes: '' });

export default function StockMovementModule({ role, menus }) {
  const [tab, setTab] = useState('docs');
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>📦 Stock In / Stock Out</h2>
      <p style={{ color: '#666' }}>Catat barang masuk dan keluar per gudang/bin dengan referensi dokumen, validasi stok tersedia, kartu stok, dan saldo persediaan.</p>
      <TabBar tabs={[['docs', 'Transaksi'], ['card', 'Kartu stok'], ['sum', 'Saldo persediaan']]} value={tab} onChange={setTab} />
      {tab === 'docs' && <Docs role={normRole(role)} menus={menus} />}
      {tab === 'card' && <Card />}
      {tab === 'sum' && <Summary />}
    </div>
  );
}

function Docs({ role, menus }) {
  const ref = useInvRef();
  const docs = useData('/stock-docs');
  const sos = useData('/sales-orders', hasMenu(menus, 'sales-orders', 'inv-stock'));
  const [msg, setMsg] = useState(null);
  const [show, setShow] = useState(false);
  const [editing, setEditing] = useState(null);
  const [form, setForm] = useState(emptyForm('in'));
  const [lines, setLines] = useState([blankLine()]);
  const [avail, setAvail] = useState({});
  const [serials, setSerials] = useState({});
  const [detail, setDetail] = useState(null);
  const [filter, setFilter] = useState('');
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const open = (type, d) => {
    if (d) {
      setEditing(d.id);
      setForm({ type: d.type, warehouseId: d.warehouseId, reason: d.reason, refType: d.refType, refId: d.refId || '', refNumber: d.refNumber || '', partner: d.partner || '', docDate: d.docDate, additionalCost: d.additionalCost || '', notes: d.notes || '' });
      setLines((d.items || []).map((it) => ({ productId: it.productId, binId: it.binId || '', qty: it.qty, unitCost: it.unitCost || '', lotNo: it.lotNo || '', mfgDate: it.mfgDate || '', expiryDate: it.expiryDate || '', serials: (it.serialNos || []).join(', '), note: it.note || '' })));
    } else { setEditing(null); setForm(emptyForm(type)); setLines([blankLine()]); }
    setAvail({}); setShow(true); setDetail(null); setMsg(null);
  };
  const setLine = (i, patch) => setLines(lines.map((l, k) => (k === i ? { ...l, ...patch } : l)));
  const loadAvail = async (pid, wh) => {
    if (!pid || !wh) return;
    try {
      const rows = await api.get(`/inventory/availability?warehouseId=${wh}&productId=${pid}`);
      setAvail((a) => ({ ...a, [pid]: rows }));
      if (ref.trackOf(pid) === 'serial') {
        const sr = await api.get(`/inventory/serials?productId=${pid}&status=in_stock`);
        setSerials((s) => ({ ...s, [pid]: sr.filter((x) => x.warehouseId === wh) }));
      }
    } catch { /* abaikan */ }
  };
  useEffect(() => { if (form.type === 'out') lines.forEach((l) => loadAvail(l.productId, form.warehouseId)); /* eslint-disable-next-line */ }, [form.warehouseId, form.type]);
  const pickProduct = (i, pid) => { setLine(i, { productId: pid, binId: '', lotNo: '' }); if (form.type === 'out') loadAvail(pid, form.warehouseId); };

  const save = async () => {
    try {
      const body = {
        ...form, additionalCost: Number(form.additionalCost || 0),
        items: lines.map((l) => ({ productId: l.productId, binId: l.binId, qty: Number(l.qty), unitCost: Number(l.unitCost || 0), lotNo: l.lotNo, mfgDate: l.mfgDate, expiryDate: l.expiryDate, serialNos: parseList(l.serials), note: l.note })),
      };
      const saved = editing ? await api.put(`/stock-docs/${editing}`, body) : await api.post('/stock-docs', body);
      await docs.reload(); setShow(false); setDetail(saved); ok(`Transaksi ${saved.docNumber} tersimpan sebagai draft.`);
    } catch (e) { err(e.message); }
  };
  const reload = async (id, text) => {
    await Promise.all([docs.reload(), ref.reload()]);
    try { setDetail(await api.get(`/stock-docs/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };
  const isOut = form.type === 'out';
  const rows = docs.data.filter((d) => !filter || d.status === filter || d.type === filter);

  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {docs.error && <Notice msg={{ type: 'err', text: docs.error }} onClose={() => {}} />}
      {!show && (
        <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', marginBottom: '10px' }}>
          <button onClick={() => open('in')} style={btn('#28a745')} data-testid="new-stock-in">+ Stock In</button>
          <button onClick={() => open('out')} style={btn('#dc3545')} data-testid="new-stock-out">+ Stock Out</button>
          <select value={filter} onChange={(e) => setFilter(e.target.value)} style={{ padding: '6px' }}>
            <option value="">Semua</option><option value="in">Stock In</option><option value="out">Stock Out</option>
            {['draft', 'pending_approval', 'posted', 'revision', 'rejected', 'cancelled'].map((s) => <option key={s} value={s}>{s}</option>)}
          </select>
        </div>
      )}
      {show && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <h3 style={{ marginTop: 0 }}>{editing ? 'Ubah' : 'Baru'} — {isOut ? 'Stock Out (barang keluar)' : 'Stock In (barang masuk)'}</h3>
          <Grid>
            <FormField label="Gudang *" basis="22%"><select value={form.warehouseId} onChange={(e) => setForm({ ...form, warehouseId: e.target.value })} style={inputStyle} data-testid="sd-wh"><option value="">— pilih —</option>{ref.whs.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></FormField>
            <FormField label="Alasan *" basis="26%"><select value={form.reason} onChange={(e) => setForm({ ...form, reason: e.target.value })} style={inputStyle} data-testid="sd-reason">{Object.entries(isOut ? OUT_REASONS : IN_REASONS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Tanggal *" basis="14%"><input type="date" max={todayISO()} value={form.docDate} onChange={(e) => setForm({ ...form, docDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Dokumen sumber" basis="16%"><select value={form.refType} onChange={(e) => setForm({ ...form, refType: e.target.value, refId: '' })} style={inputStyle} data-testid="sd-reftype"><option value="manual">Manual / surat jalan</option><option value="so">Sales Order</option><option value="other">Lainnya</option></select></FormField>
            {form.refType === 'so' ? (
              <FormField label="Sales Order *" basis="26%"><select value={form.refId} onChange={(e) => setForm({ ...form, refId: e.target.value })} style={inputStyle} data-testid="sd-so"><option value="">— pilih —</option>{sos.data.map((s) => <option key={s.id} value={s.id}>{s.soNumber} — {s.customerName}</option>)}</select></FormField>
            ) : (
              <FormField label="No. referensi *" basis="24%"><input value={form.refNumber} onChange={(e) => setForm({ ...form, refNumber: e.target.value })} style={inputStyle} data-testid="sd-refno" /></FormField>
            )}
            <FormField label={isOut ? 'Tujuan / penerima' : 'Sumber / pemasok'} basis="24%"><input value={form.partner} onChange={(e) => setForm({ ...form, partner: e.target.value })} style={inputStyle} /></FormField>
            {!isOut && <FormField label="Biaya tambahan (ongkos angkut)" basis="18%"><input type="number" min="0" value={form.additionalCost} onChange={(e) => setForm({ ...form, additionalCost: e.target.value })} style={inputStyle} data-testid="sd-freight" /></FormField>}
          </Grid>
          <div style={{ overflowX: 'auto' }}>
            <table style={tableStyle}>
              <thead><tr>{['Material', isOut ? 'Stok tersedia (bin · batch)' : 'Bin', 'Qty', ...(isOut ? [] : ['Harga satuan']), 'Batch / serial', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>
                {lines.map((l, i) => {
                  const trk = ref.trackOf(l.productId);
                  const av = avail[l.productId] || [];
                  return (
                    <tr key={i}>
                      <td style={cell}>
                        <select value={l.productId} onChange={(e) => pickProduct(i, e.target.value)} style={inputStyle} data-testid={`sd-prod-${i}`}><option value="">— pilih —</option>{ref.products.map((p) => <option key={p.id} value={p.id}>{p.sku ? `${p.sku} — ` : ''}{p.name}</option>)}</select>
                        {l.productId && <div style={{ fontSize: '11px', color: '#777' }}>{TRACK_LABEL[trk]}</div>}
                      </td>
                      <td style={cell}>
                        {isOut ? (
                          <select value={`${l.binId}|${l.lotNo}`} onChange={(e) => { const [b, lot] = e.target.value.split('|'); setLine(i, { binId: b, lotNo: lot }); }} style={inputStyle} data-testid={`sd-avail-${i}`}>
                            <option value="|">— pilih —</option>
                            {av.filter((a) => a.available).map((a, k) => <option key={k} value={`${a.binId}|${a.lotNo}`}>{a.binCode || 'tanpa bin'} · {a.lotNo || '-'} · {a.qty}{a.expiryDate ? ` · exp ${a.expiryDate}` : ''}</option>)}
                          </select>
                        ) : (
                          <select value={l.binId} onChange={(e) => setLine(i, { binId: e.target.value })} style={inputStyle} data-testid={`sd-bin-${i}`}><option value="">— pilih —</option>{ref.binsOf(form.warehouseId).map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}</select>
                        )}
                      </td>
                      <td style={cell}><input type="number" min="1" value={l.qty} onChange={(e) => setLine(i, { qty: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`sd-qty-${i}`} /></td>
                      {!isOut && <td style={cell}><input type="number" min="0" value={l.unitCost} onChange={(e) => setLine(i, { unitCost: e.target.value })} style={{ ...inputStyle, width: '110px' }} data-testid={`sd-cost-${i}`} /></td>}
                      <td style={cell}>
                        {trk === 'batch' && !isOut && <>
                          <input placeholder="No. batch" value={l.lotNo} onChange={(e) => setLine(i, { lotNo: e.target.value })} style={{ ...inputStyle, width: '120px' }} data-testid={`sd-lot-${i}`} />
                          <input type="date" title="Tgl produksi" value={l.mfgDate} onChange={(e) => setLine(i, { mfgDate: e.target.value })} style={{ ...inputStyle, width: '130px', marginLeft: '4px' }} />
                          <input type="date" title="Kedaluwarsa" value={l.expiryDate} onChange={(e) => setLine(i, { expiryDate: e.target.value })} style={{ ...inputStyle, width: '130px', marginLeft: '4px' }} data-testid={`sd-exp-${i}`} />
                        </>}
                        {trk === 'batch' && isOut && <span style={{ fontSize: '12px' }}>{l.lotNo || 'pilih batch dari stok tersedia'}</span>}
                        {trk === 'serial' && (
                          <>
                            <textarea rows={2} placeholder="Nomor serial (pisah koma/baris)" value={l.serials} onChange={(e) => setLine(i, { serials: e.target.value })} style={{ ...inputStyle, width: '240px' }} data-testid={`sd-serials-${i}`} />
                            {isOut && <div style={{ fontSize: '11px', color: '#777' }}>Tersedia: {(serials[l.productId] || []).filter((s) => !l.binId || s.binId === l.binId).map((s) => s.serialNo).join(', ') || '-'}</div>}
                          </>
                        )}
                        {trk === 'none' && '-'}
                      </td>
                      <td style={cell}><button onClick={() => setLines(lines.filter((_, k) => k !== i))} style={btn('#dc3545')}>×</button></td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          <button onClick={() => setLines([...lines, blankLine()])} style={{ ...btn('#17a2b8'), marginTop: '6px' }} data-testid="sd-add-line">+ Baris</button>
          <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          <div style={{ marginTop: '10px' }}><button onClick={save} style={btn('#007bff')} data-testid="sd-save">Simpan draft</button><button onClick={() => setShow(false)} style={btn('#6c757d')}>Batal</button></div>
        </div>
      )}
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['No.', 'Jenis', 'Gudang', 'Alasan', 'Referensi', 'Tanggal', 'Nilai', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {rows.map((d) => (
              <tr key={d.id} data-testid={`sd-row-${d.docNumber}`}>
                <td style={cell}><b>{d.docNumber}</b></td><td style={cell}>{d.type === 'in' ? '⬇ Masuk' : '⬆ Keluar'}</td><td style={cell}>{d.warehouseName}</td>
                <td style={cell}>{(d.type === 'in' ? IN_REASONS : OUT_REASONS)[d.reason]}</td><td style={cell}>{d.refNumber}</td><td style={cell}>{fmtDate(d.docDate)}</td>
                <td style={{ ...cell, textAlign: 'right' }}>{rupiah(d.totalValue ?? d.estimatedValue)}</td><td style={cell}><PStatus status={d.status} /></td>
                <td style={cell}><button onClick={() => reload(d.id)} style={btn('#17a2b8')}>Rincian</button></td>
              </tr>
            ))}
            {rows.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada transaksi.</td></tr>}
          </tbody>
        </table>
      </div>
      {detail && <DocDetail d={detail} role={role} onClose={() => setDetail(null)} onEdit={() => open(detail.type, detail)} onChanged={(t) => reload(detail.id, t)} onError={err} onDeleted={async () => { await docs.reload(); setDetail(null); ok('Transaksi dihapus.'); }} />}
    </div>
  );
}

function DocDetail({ d, role, onClose, onEdit, onChanged, onError, onDeleted }) {
  const [busy, setBusy] = useState(false);
  const editable = ['draft', 'revision'].includes(d.status);
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  return (
    <Modal title={`${d.docNumber} — ${d.name}`} onClose={onClose} width={1000}>
      <Grid>
        <KV label="Status"><PStatus status={d.status} /></KV><KV label="Tanggal">{fmtDate(d.docDate)}</KV><KV label="Referensi">{d.refType === 'so' ? 'SO ' : ''}{d.refNumber}</KV>
        <KV label="Pihak terkait">{d.partner}</KV><KV label="Biaya tambahan">{d.additionalCost ? rupiah(d.additionalCost) : '-'}</KV><KV label="Nilai">{rupiah(d.totalValue ?? d.estimatedValue)}{d.totalValue === undefined ? ' (estimasi)' : ''}</KV>
      </Grid>
      <table style={tableStyle}>
        <thead><tr>{['Material', 'Bin', 'Batch', 'Serial', 'Qty', 'Harga pokok/unit', 'Nilai'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {(d.items || []).map((it, i) => <tr key={i}><td style={cell}>{it.name}</td><td style={cell}>{it.binCode || '-'}</td><td style={cell}>{it.lotNo || '-'}{it.expiryDate ? ` (exp ${it.expiryDate})` : ''}</td><td style={cell}>{(it.serialNos || []).join(', ') || '-'}</td><td style={cell}>{it.qty}</td>
            <td style={{ ...cell, textAlign: 'right' }}>{it.finalUnitCost !== undefined ? rupiah(it.finalUnitCost) : (it.unitCost ? rupiah(it.unitCost) : '-')}</td><td style={{ ...cell, textAlign: 'right' }}>{it.value !== undefined ? rupiah(it.value) : '-'}</td></tr>)}
        </tbody>
      </table>
      {(d.journal || []).length > 0 && (
        <table style={{ ...tableStyle, marginTop: '8px' }}>
          <thead><tr><th style={headCell}>Jurnal persediaan</th><th style={headCell}>Debit</th><th style={headCell}>Kredit</th></tr></thead>
          <tbody>{d.journal.map((j, i) => <tr key={i}><td style={cell}>{j.account}</td><td style={{ ...cell, textAlign: 'right' }}>{j.debit ? rupiah(j.debit) : ''}</td><td style={{ ...cell, textAlign: 'right' }}>{j.credit ? rupiah(j.credit) : ''}</td></tr>)}</tbody>
        </table>
      )}
      <div style={{ margin: '10px 0' }}>
        {editable && <button disabled={busy} onClick={() => run(() => api.post(`/stock-docs/${d.id}/submit`, {}), 'Transaksi diproses (diposting atau masuk approval).')} style={btn('#28a745')} data-testid="sd-submit">Ajukan / posting</button>}
        {editable && <button onClick={onEdit} style={btn('#007bff')}>Ubah</button>}
        {editable && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus transaksi ini?')) { try { await api.del(`/stock-docs/${d.id}`); await onDeleted(); } catch (e) { onError(e.message); } } }} style={btn('#dc3545')}>Hapus</button>}
        {['draft', 'revision', 'pending_approval'].includes(d.status) && <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) run(() => api.post(`/stock-docs/${d.id}/cancel`, { note: n }), 'Transaksi dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>}
      </div>
      <ApprovalPanel type="stockdoc" doc={d} role={role} onDone={onChanged} onError={onError} />
      <HistoryTable history={d.history} />
    </Modal>
  );
}

function Card() {
  const ref = useInvRef();
  const [f, setF] = useState({ productId: '', warehouseId: '', from: '', to: '' });
  const [res, setRes] = useState(null);
  const [error, setError] = useState('');
  const load = async () => {
    try { setRes(await api.get(`/inventory/stock-card?productId=${f.productId}&warehouseId=${f.warehouseId}&from=${f.from}&to=${f.to}`)); setError(''); } catch (e) { setError(e.message); }
  };
  const exportCsv = () => res && downloadCsv(`kartu-stok-${res.productName}.csv`, [
    ['Tanggal', 'Jenis', 'Referensi', 'Pihak', 'Gudang', 'Bin', 'Batch', 'Masuk', 'Keluar', 'Harga/unit', 'Nilai', 'Saldo'],
    ...res.rows.map((r) => [r.date, r.type, r.ref, r.partner, r.warehouse, r.bin, r.lotNo, r.qtyIn, r.qtyOut, r.unitCost, r.value, r.balance]),
  ]);
  return (
    <div>
      <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', marginBottom: '8px', alignItems: 'center' }}>
        <select value={f.productId} onChange={(e) => setF({ ...f, productId: e.target.value })} style={{ padding: '6px', minWidth: '240px' }} data-testid="card-prod"><option value="">— pilih material —</option>{ref.products.map((p) => <option key={p.id} value={p.id}>{p.sku ? `${p.sku} — ` : ''}{p.name}</option>)}</select>
        <select value={f.warehouseId} onChange={(e) => setF({ ...f, warehouseId: e.target.value })} style={{ padding: '6px' }} data-testid="card-wh"><option value="">Seluruh persediaan (total)</option>{ref.whs.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select>
        <label>Dari <input type="date" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} style={{ padding: '4px' }} /></label>
        <label>Sampai <input type="date" value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} style={{ padding: '4px' }} /></label>
        <button disabled={!f.productId} onClick={load} style={btn('#17a2b8')} data-testid="card-load">Tampilkan</button>
        <button disabled={!res} onClick={exportCsv} style={btn('#6c757d')}>Ekspor CSV</button>
      </div>
      {error && <Notice msg={{ type: 'err', text: error }} onClose={() => setError('')} />}
      {res && (
        <>
          <p style={{ fontSize: '13px' }}><b>{res.productName}</b> · saldo awal {res.opening} · saldo akhir <b>{res.closing}</b> · stok sistem saat ini {res.currentStock}{!f.warehouseId && res.closing !== res.currentStock ? ' (selisih = perubahan stok tanpa histori, mis. edit manual di data produk)' : ''}</p>
          <div style={{ overflowX: 'auto' }}>
            <table style={tableStyle}>
              <thead><tr>{['Tanggal', 'Jenis', 'Referensi', 'Pihak', 'Gudang', 'Bin', 'Batch', 'Masuk', 'Keluar', 'Harga/unit', 'Saldo'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>
                {res.rows.map((r, i) => (
                  <tr key={i} style={{ background: r.affectsTotal ? undefined : '#f5f5ff' }}>
                    <td style={cell}>{fmtDate(r.date)}</td><td style={cell}>{r.type}</td><td style={cell}>{r.ref || '-'}</td><td style={cell}>{r.partner || '-'}</td><td style={cell}>{r.warehouse || '-'}</td><td style={cell}>{r.bin || '-'}</td><td style={cell}>{r.lotNo || '-'}</td>
                    <td style={{ ...cell, color: '#155724' }}>{r.qtyIn || ''}</td><td style={{ ...cell, color: '#a71d2a' }}>{r.qtyOut || ''}</td><td style={{ ...cell, textAlign: 'right' }}>{r.unitCost ? rupiah(r.unitCost) : '-'}</td><td style={{ ...cell, textAlign: 'right' }}><b>{r.balance}</b></td>
                  </tr>
                ))}
                {res.rows.length === 0 && <tr><td colSpan={11} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada pergerakan pada filter ini.</td></tr>}
              </tbody>
            </table>
          </div>
        </>
      )}
    </div>
  );
}

function Summary() {
  const ref = useInvRef();
  const sum = useData('/inventory/stock-summary');
  const [q, setQ] = useState('');
  const rows = sum.data.filter((s) => !q || `${s.name} ${s.sku}`.toLowerCase().includes(q.toLowerCase()));
  return (
    <div>
      <input placeholder="Cari material / SKU" value={q} onChange={(e) => setQ(e.target.value)} style={{ padding: '6px', minWidth: '260px', marginBottom: '8px' }} />
      {sum.error && <Notice msg={{ type: 'err', text: sum.error }} onClose={() => {}} />}
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr><th style={headCell}>Material</th><th style={headCell}>Pelacakan</th><th style={headCell}>Total</th>{ref.whs.map((w) => <th key={w.id} style={headCell}>{w.code}</th>)}<th style={headCell}>Dalam perjalanan</th><th style={headCell}>Belum dialokasikan</th></tr></thead>
          <tbody>
            {rows.map((s) => (
              <tr key={s.productId} data-testid={`sum-${s.name}`}>
                <td style={cell}><b>{s.name}</b> <span style={{ color: '#777', fontSize: '11px' }}>{s.sku}</span></td><td style={cell}>{TRACK_LABEL[s.trackingType]}</td><td style={cell}><b>{s.total}</b></td>
                {ref.whs.map((w) => <td key={w.id} style={cell}>{s.perWarehouse[w.id] || 0}</td>)}
                <td style={cell}>{s.inTransit || 0}</td><td style={{ ...cell, color: s.unallocated < 0 ? '#a71d2a' : '#333' }}>{s.unallocated}{s.unallocated < 0 ? ' ⚠' : ''}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p style={{ fontSize: '12px', color: '#777' }}>Belum dialokasikan = total stok − saldo di gudang − dalam perjalanan. Nilai negatif berarti total stok produk berkurang di luar modul ini (mis. edit manual); sesuaikan lewat Stock Opname.</p>
    </div>
  );
}
