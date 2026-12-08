import React, { useState } from 'react';
import { api } from '../api';
import PdfPreviewModal from '../components/PdfPreviewModal';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, ItemsEditor, ReadItems, BudgetBox, ApprovalPanel, HistoryTable,
  btn, inputStyle, rupiah, fmtDate, fmtTime, cell, headCell, tableStyle, blankItem, itemsPayload, sumLines, todayISO, normRole, hasMenu, yearOf,
} from './procurement/procShared';

const emptyForm = () => ({
  supplierId: '', supplierName: '', supplierAddress: '', supplierPhone: '', costCenterId: '', category: '', orderDate: todayISO(), expectedDate: '',
  deliveryAddress: '', paymentTerms: '', paymentTermDays: '', taxPercent: 11, notes: '',
});

export default function PurchaseOrderModule({ role, menus }) {
  const r = normRole(role);
  const pos = useData('/purchase-orders');
  const sups = useData('/suppliers');
  const ccs = useData('/cost-centers');
  const products = useData('/products');
  const templates = useData('/po-templates', hasMenu(menus, 'purchase-orders', 'po-templates'));
  const [msg, setMsg] = useState(null);
  const [showForm, setShowForm] = useState(false);
  const [editing, setEditing] = useState(null);
  const [legacy, setLegacy] = useState(false);
  const [form, setForm] = useState(emptyForm());
  const [items, setItems] = useState([blankItem()]);
  const [saving, setSaving] = useState(false);
  const [detail, setDetail] = useState(null);
  const [pdfOrder, setPdfOrder] = useState(null);
  const [filter, setFilter] = useState('');
  const [search, setSearch] = useState('');
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const activeSups = sups.data.filter((s) => s.status === 'active');
  const activeCCs = ccs.data.filter((c) => c.active !== false);

  const openNew = () => { setEditing(null); setLegacy(false); setForm(emptyForm()); setItems([blankItem()]); setShowForm(true); setMsg(null); };
  const openEdit = (po) => {
    setEditing(po.id); setLegacy(!po.status);
    setForm({
      supplierId: po.supplierId || '', supplierName: po.supplierName || '', supplierAddress: po.supplierAddress || '', supplierPhone: po.supplierPhone || '',
      costCenterId: po.costCenterId || '', category: po.category || '', orderDate: po.orderDate, expectedDate: po.expectedDate || '',
      deliveryAddress: po.deliveryAddress || '', paymentTerms: po.paymentTerms || '', paymentTermDays: po.paymentTermDays ?? '', taxPercent: po.taxPercent ?? 0, notes: po.notes || '',
    });
    setItems((po.items || []).map((it) => ({ productId: it.productId || '', name: it.name, itemType: it.itemType || 'goods', uom: it.uom || '', qty: it.qty, price: it.price, specification: it.specification || '' })));
    setShowForm(true); setDetail(null); setMsg(null);
  };
  const onSupplier = (id) => {
    const s = sups.data.find((x) => x.id === id);
    setForm({ ...form, supplierId: id, paymentTermDays: s ? s.paymentTermDays : form.paymentTermDays, paymentTerms: '' });
  };
  const save = async () => {
    setSaving(true); setMsg(null);
    try {
      const body = {
        ...form, taxPercent: Number(form.taxPercent), items: itemsPayload(items, 'price'),
        paymentTermDays: form.paymentTermDays === '' ? undefined : Number(form.paymentTermDays),
      };
      const saved = editing ? await api.put(`/purchase-orders/${editing}`, body) : await api.post('/purchase-orders', body);
      await pos.reload(); setShowForm(false); setDetail(saved);
      ok(`PO ${saved.poNumber} tersimpan${saved.status === 'draft' ? ' sebagai draft. Ajukan untuk approval dari rincian PO.' : '.'}`);
    } catch (e) { err(e.message); } finally { setSaving(false); }
  };
  const reloadDetail = async (id, text) => {
    await pos.reload();
    try { setDetail(await api.get(`/purchase-orders/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };

  const subtotal = sumLines(items, 'price');
  const tax = subtotal * (Number(form.taxPercent) || 0) / 100;
  const rows = pos.data.filter((p) => (!filter || (p.status || 'legacy') === filter) && (!search || `${p.poNumber} ${p.supplierName}`.toLowerCase().includes(search.toLowerCase())));

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🧾 Purchase Order</h2>
      <p style={{ color: '#666' }}>Komitmen pembelian resmi ke supplier: validasi supplier & anggaran, approval, penerbitan, lalu pemantauan pemenuhan.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {pos.error && <Notice msg={{ type: 'err', text: pos.error }} onClose={() => {}} />}

      {!showForm && (
        <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', marginBottom: '10px' }}>
          <button onClick={openNew} style={btn('#28a745')} data-testid="new-po">+ Buat PO</button>
          <select value={filter} onChange={(e) => setFilter(e.target.value)} style={{ padding: '6px' }}>
            <option value="">Semua status</option>
            {['draft', 'pending_approval', 'approved', 'issued', 'confirmed', 'partially_received', 'received', 'closed', 'revision', 'rejected', 'cancelled', 'legacy'].map((s) => <option key={s} value={s}>{s}</option>)}
          </select>
          <input placeholder="Cari no. PO / supplier" value={search} onChange={(e) => setSearch(e.target.value)} style={{ padding: '6px', minWidth: '220px' }} />
        </div>
      )}

      {showForm && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <h3 style={{ marginTop: 0 }}>{editing ? 'Ubah PO' : 'PO Baru'}</h3>
          <Grid>
            {!legacy ? (
              <FormField label="Supplier (aktif) *" basis="48%">
                <select value={form.supplierId} onChange={(e) => onSupplier(e.target.value)} style={inputStyle} data-testid="po-form-supplier">
                  <option value="">— pilih supplier —</option>
                  {activeSups.map((s) => <option key={s.id} value={s.id}>{s.code} — {s.name}</option>)}
                </select>
              </FormField>
            ) : (
              <>
                <FormField label="Nama supplier *"><input value={form.supplierName} onChange={(e) => setForm({ ...form, supplierName: e.target.value })} style={inputStyle} /></FormField>
                <FormField label="Alamat supplier"><input value={form.supplierAddress} onChange={(e) => setForm({ ...form, supplierAddress: e.target.value })} style={inputStyle} /></FormField>
                <FormField label="Telepon"><input value={form.supplierPhone} onChange={(e) => setForm({ ...form, supplierPhone: e.target.value })} style={inputStyle} /></FormField>
              </>
            )}
            <FormField label={`Cost center${legacy ? '' : ' *'}`} basis="48%">
              <select value={form.costCenterId} onChange={(e) => setForm({ ...form, costCenterId: e.target.value })} style={inputStyle} data-testid="po-form-cc">
                <option value="">— pilih —</option>
                {activeCCs.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}
              </select>
            </FormField>
            <FormField label="Tanggal PO *"><input type="date" value={form.orderDate} onChange={(e) => setForm({ ...form, orderDate: e.target.value })} style={inputStyle} data-testid="po-form-date" /></FormField>
            <FormField label="Pengiriman diharapkan"><input type="date" value={form.expectedDate} onChange={(e) => setForm({ ...form, expectedDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Kategori"><input value={form.category} onChange={(e) => setForm({ ...form, category: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Termin pembayaran (hari)"><input type="number" min="0" max="365" value={form.paymentTermDays} onChange={(e) => setForm({ ...form, paymentTermDays: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Syarat pembayaran (teks)"><input value={form.paymentTerms} onChange={(e) => setForm({ ...form, paymentTerms: e.target.value })} style={inputStyle} placeholder="otomatis: Net N hari" /></FormField>
            <FormField label="Pajak (%)"><input type="number" min="0" max="100" value={form.taxPercent} onChange={(e) => setForm({ ...form, taxPercent: e.target.value })} style={inputStyle} data-testid="po-form-tax" /></FormField>
            <FormField label="Alamat pengiriman" basis="100%"><input value={form.deliveryAddress} onChange={(e) => setForm({ ...form, deliveryAddress: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <ItemsEditor items={items} onChange={setItems} products={products.data} />
          <div style={{ textAlign: 'right', margin: '8px 0' }}>
            Subtotal {rupiah(subtotal)} · Pajak {rupiah(tax)} · <b>Total {rupiah(subtotal + tax)}</b>
          </div>
          {!legacy && <BudgetBox costCenterId={form.costCenterId} year={yearOf(form.orderDate)} amount={subtotal + tax} excludePo={editing || ''} />}
          <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          <div style={{ marginTop: '12px' }}>
            <button disabled={saving} onClick={save} style={btn('#007bff')} data-testid="save-po">{saving ? 'Menyimpan…' : 'Simpan'}</button>
            <button onClick={() => setShowForm(false)} style={btn('#6c757d')}>Batal</button>
          </div>
        </div>
      )}

      {pos.loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['No. PO', 'Tanggal', 'Supplier', 'Cost center', 'Total', 'Status', 'Pemenuhan', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {rows.map((p) => (
                <tr key={p.id} data-testid={`po-row-${p.poNumber}`}>
                  <td style={cell}><b>{p.poNumber}</b></td><td style={cell}>{fmtDate(p.orderDate)}</td><td style={cell}>{p.supplierName}</td>
                  <td style={cell}>{p.costCenterCode || '-'}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(p.total)}</td>
                  <td style={cell}><PStatus status={p.status || 'legacy'} /></td>
                  <td style={cell}>{p.fulfillment ? `${p.fulfillment.receivedQty}/${p.fulfillment.orderedQty} (${p.fulfillment.percent}%)` : '-'}</td>
                  <td style={cell}>
                    <button onClick={() => reloadDetail(p.id)} style={btn('#17a2b8')}>Rincian</button>
                    <button onClick={() => setPdfOrder(p)} style={btn('#6f42c1')}>PDF</button>
                  </td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada PO.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {detail && <PODetail po={detail} role={r} onClose={() => setDetail(null)} onEdit={() => openEdit(detail)} onPdf={() => setPdfOrder(detail)} onChanged={(t) => reloadDetail(detail.id, t)} onError={err} onDeleted={async () => { await pos.reload(); setDetail(null); ok('PO dihapus.'); }} />}
      {pdfOrder && <PdfPreviewModal po={pdfOrder} templates={templates.data} onClose={() => setPdfOrder(null)} />}
    </div>
  );
}

function PODetail({ po, role, onClose, onEdit, onPdf, onChanged, onError, onDeleted }) {
  const [exception, setException] = useState('');
  const [budget, setBudget] = useState(null);
  const [busy, setBusy] = useState(false);
  const [conf, setConf] = useState({ result: 'confirmed', reference: '', note: '' });
  const st = po.status || '';
  const legacy = st === '';
  const hasRcv = (po.items || []).some((i) => Number(i.receivedQty) > 0);
  const needException = budget && !budget.enough && budget.mode === 'exception';
  const blocked = budget && !budget.enough && budget.mode === 'block';
  const priv = role === 'admin' || role === 'super_admin';
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (path, body, text) => run(() => api.post(`/purchase-orders/${po.id}${path}`, body), text);
  const ask = (q, path, text) => { const n = window.prompt(q, ''); if (n && n.trim()) post(path, { note: n }, text); };

  return (
    <Modal title={`PO ${po.poNumber}`} onClose={onClose} width={1040}>
      <Grid>
        <KV label="Status"><PStatus status={st || 'legacy'} /></KV>
        <KV label="Supplier">{po.supplierCode ? `${po.supplierCode} — ` : ''}{po.supplierName}</KV><KV label="Alamat supplier">{po.supplierAddress}</KV>
        <KV label="Tanggal PO">{fmtDate(po.orderDate)}</KV><KV label="Pengiriman diharapkan">{po.expectedDate ? fmtDate(po.expectedDate) : '-'}</KV>
        <KV label="Alamat pengiriman">{po.deliveryAddress}</KV><KV label="Termin">{po.paymentTerms}</KV>
        <KV label="Cost center">{po.costCenterCode ? `${po.costCenterCode} — ${po.costCenterName}` : '-'}</KV>
        <KV label="Sumber">{[...(po.prNumbers || []), po.rfqNumber].filter(Boolean).join(', ') || 'Manual'}</KV>
      </Grid>
      <ReadItems items={po.items} extra={[
        { label: 'Diterima', render: (it) => it.receivedQty ?? 0 },
        { label: 'Ditagih', render: (it) => it.invoicedQty ?? 0 },
      ]} />
      <div style={{ textAlign: 'right', margin: '8px 0' }}>
        Subtotal {rupiah(po.subtotal)} · Pajak ({po.taxPercent}%) {rupiah(po.taxAmount)} · <b>Total {rupiah(po.total)}</b>
        {po.invoicedTotal ? <> · Ditagih {rupiah(po.invoicedTotal)}</> : null}
      </div>
      {po.fulfillment && (
        <div style={{ margin: '6px 0 12px' }}>
          <div style={{ fontSize: '12px', color: '#555' }}>Pemenuhan: {po.fulfillment.receivedQty} dari {po.fulfillment.orderedQty} (sisa {po.fulfillment.remainingQty})</div>
          <div style={{ background: '#e9ecef', borderRadius: '4px', height: '10px' }}><div style={{ width: `${Math.min(100, po.fulfillment.percent)}%`, background: '#28a745', height: '10px', borderRadius: '4px' }} /></div>
        </div>
      )}
      {po.notes ? <KV label="Catatan">{po.notes}</KV> : null}
      {po.supplierConfirmation && po.supplierConfirmation.status !== 'pending' && (
        <p style={{ fontSize: '13px' }}>Konfirmasi supplier: <b>{po.supplierConfirmation.status === 'confirmed' ? 'Dikonfirmasi' : 'Ditolak'}</b> ({fmtTime(po.supplierConfirmation.at)}) {po.supplierConfirmation.reference ? `ref ${po.supplierConfirmation.reference}` : ''} {po.supplierConfirmation.note || ''}</p>
      )}
      {po.budgetCheck && (
        <div style={{ fontSize: '12px', color: po.budgetCheck.enough ? '#155724' : '#a71d2a' }}>
          Cek anggaran saat diajukan: tersedia {rupiah(po.budgetCheck.available)}, dibutuhkan {rupiah(po.budgetCheck.required)}.
          {po.budgetCheck.warning ? ` ${po.budgetCheck.warning}.` : ''}{po.budgetCheck.exceptionReason ? ` Pengecualian: “${po.budgetCheck.exceptionReason}”` : ''}
        </div>
      )}

      {['draft', 'revision'].includes(st) && (
        <div style={{ margin: '12px 0', padding: '10px', background: '#f3f8ff', borderRadius: '6px' }}>
          <BudgetBox costCenterId={po.costCenterId} year={po.budgetYear} amount={po.total} excludePo={po.id} excludePr={(po.prIds || []).join(',')} onResult={setBudget} />
          {needException && <FormField label="Alasan pengecualian anggaran * (menambah approval Admin)" basis="100%"><input value={exception} onChange={(e) => setException(e.target.value)} style={inputStyle} data-testid="exception-reason" /></FormField>}
          <button disabled={busy || blocked || (needException && !exception.trim())} onClick={() => post('/submit', { exceptionReason: exception }, 'PO diajukan untuk approval.')} style={btn('#28a745')} data-testid="submit-po">Ajukan untuk approval</button>
        </div>
      )}

      <div style={{ margin: '10px 0' }}>
        {(['draft', 'revision'].includes(st) || (legacy && !hasRcv)) && <button onClick={onEdit} style={btn('#007bff')}>Ubah</button>}
        {st === 'approved' && <button disabled={busy} onClick={() => post('/issue', {}, 'PO diterbitkan kepada supplier.')} style={btn('#28a745')} data-testid="issue-po">Terbitkan ke supplier</button>}
        <button onClick={onPdf} style={btn('#6f42c1')}>Pratinjau PDF</button>
        {['draft', 'revision', 'pending_approval', 'approved', 'issued', 'confirmed'].includes(st) && !hasRcv && <button disabled={busy} onClick={() => ask('Alasan pembatalan (wajib):', '/cancel', 'PO dibatalkan.')} style={btn('#6c757d')}>Batalkan PO</button>}
        {priv && ['issued', 'confirmed', 'partially_received', 'received'].includes(st) && <button disabled={busy} onClick={() => ask('Alasan menutup PO (sisa tidak dikirim/ditagih):', '/close', 'PO ditutup.')} style={btn('#343a40')}>Tutup PO</button>}
        {(legacy || ['draft', 'revision', 'rejected', 'cancelled'].includes(st)) && !hasRcv && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus PO ini?')) { try { await api.del(`/purchase-orders/${po.id}`); await onDeleted(); } catch (e) { onError(e.message); } } }} style={btn('#dc3545')}>Hapus</button>}
      </div>

      {st === 'issued' && (
        <div style={{ background: '#fffaf0', padding: '10px', borderRadius: '6px', margin: '10px 0' }}>
          <b>Konfirmasi dari supplier</b>
          <Grid>
            <FormField label="Hasil" basis="20%"><select value={conf.result} onChange={(e) => setConf({ ...conf, result: e.target.value })} style={inputStyle}><option value="confirmed">Dikonfirmasi</option><option value="rejected">Ditolak</option></select></FormField>
            <FormField label="No. referensi supplier" basis="25%"><input value={conf.reference} onChange={(e) => setConf({ ...conf, reference: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Catatan" basis="40%"><input value={conf.note} onChange={(e) => setConf({ ...conf, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => post('/confirm', conf, 'Konfirmasi supplier dicatat.')} style={btn('#17a2b8')} data-testid="confirm-po">Catat konfirmasi</button>
        </div>
      )}

      <ApprovalPanel type="po" doc={po} role={role} onDone={onChanged} onError={onError} />
      <HistoryTable history={po.history} />
    </Modal>
  );
}
