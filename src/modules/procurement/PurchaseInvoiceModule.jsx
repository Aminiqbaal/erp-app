import React, { useState } from 'react';
import { api } from '../../api';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, ApprovalPanel, HistoryTable, btn, inputStyle, rupiah, fmtDate, fmtTime,
  cell, headCell, tableStyle, todayISO, normRole,
} from './procShared';

const INVOICABLE = ['', 'issued', 'confirmed', 'partially_received', 'received', 'closed'];
const emptyHead = () => ({ poId: '', supplierInvoiceNumber: '', invoiceDate: todayISO(), dueDate: '', taxInvoiceNumber: '', taxAmount: '', notes: '' });

function MatchTable({ m }) {
  if (!m) return null;
  return (
    <div style={{ margin: '10px 0' }}>
      <div style={{ marginBottom: '4px' }}>Hasil matching ({m.mode === '3way' ? 'PO + Penerimaan + Invoice' : 'PO + Invoice'}): <PStatus status={m.status} /></div>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['Item', 'Qty PO', 'Diterima', 'Sudah ditagih', 'Qty tagihan', 'Harga PO', 'Harga invoice', 'Selisih harga', 'Qty', 'Harga'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {(m.lines || []).map((l, i) => (
              <tr key={i} style={{ background: l.qtyOk && l.priceOk ? undefined : '#fdf1f2' }}>
                <td style={cell}>{l.name}</td><td style={cell}>{l.poQty}</td><td style={cell}>{l.receivedQty}</td><td style={cell}>{l.invoicedBefore}</td><td style={cell}>{l.invoiceQty}</td>
                <td style={{ ...cell, textAlign: 'right' }}>{rupiah(l.poPrice)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(l.invoicePrice)}</td><td style={cell}>{l.priceVariancePct}%</td>
                <td style={cell}>{l.qtyOk ? '✅' : '❌'}</td><td style={cell}>{l.priceOk ? '✅' : '❌'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div style={{ fontSize: '12px', marginTop: '4px' }}>Pajak dihitung PO: {rupiah(m.taxExpected)} · selisih {rupiah(m.taxVariance)}</div>
      {(m.issues || []).length > 0 && <ul style={{ color: '#a71d2a', margin: '6px 0 0 18px', fontSize: '13px' }}>{m.issues.map((x, i) => <li key={i}>{x}</li>)}</ul>}
    </div>
  );
}

export default function PurchaseInvoiceModule({ role }) {
  const r = normRole(role);
  const invs = useData('/purchase-invoices');
  const pos = useData('/purchase-orders');
  const [msg, setMsg] = useState(null);
  const [showForm, setShowForm] = useState(false);
  const [editing, setEditing] = useState(null);
  const [head, setHead] = useState(emptyHead());
  const [po, setPo] = useState(null);
  const [lines, setLines] = useState([]);
  const [preview, setPreview] = useState(null);
  const [saving, setSaving] = useState(false);
  const [detail, setDetail] = useState(null);
  const [filter, setFilter] = useState('');
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const invoicable = pos.data.filter((p) => INVOICABLE.includes(p.status || ''));
  const mkLines = (p, existing) => (p.items || []).map((it, i) => {
    const ex = (existing || []).find((x) => Number(x.poLine) === i);
    if (ex) return { poLine: i, on: true, qty: ex.qty, price: ex.price };
    const open = Math.max(0, Number(it.receivedQty || 0) - Number(it.invoicedQty || 0));
    return { poLine: i, on: open > 0, qty: open || '', price: it.price };
  });
  const pickPO = async (id) => {
    setHead({ ...head, poId: id }); setPreview(null);
    if (!id) { setPo(null); setLines([]); return; }
    try { const p = await api.get(`/purchase-orders/${id}`); setPo(p); setLines(mkLines(p)); } catch (e) { err(e.message); }
  };
  const openNew = () => { setEditing(null); setHead(emptyHead()); setPo(null); setLines([]); setPreview(null); setShowForm(true); setMsg(null); };
  const openEdit = async (inv) => {
    try {
      const p = await api.get(`/purchase-orders/${inv.poId}`);
      setEditing(inv.id); setPo(p); setPreview(null);
      setHead({ poId: inv.poId, supplierInvoiceNumber: inv.supplierInvoiceNumber, invoiceDate: inv.invoiceDate, dueDate: inv.dueDate, taxInvoiceNumber: inv.taxInvoiceNumber || '', taxAmount: inv.taxAmount, notes: inv.notes || '' });
      setLines(mkLines(p, inv.items)); setShowForm(true); setDetail(null); setMsg(null);
    } catch (e) { err(e.message); }
  };
  const setLine = (i, patch) => setLines(lines.map((l, idx) => (idx === i ? { ...l, ...patch } : l)));
  const payload = () => ({
    ...head, taxAmount: head.taxAmount === '' ? undefined : Number(head.taxAmount),
    items: lines.filter((l) => l.on).map((l) => ({ poLine: l.poLine, qty: Number(l.qty), price: Number(l.price) })),
  });
  const doPreview = async () => {
    try { const res = await api.post('/purchase-invoices/preview', payload()); setPreview(res); setMsg(null); } catch (e) { err(e.message); }
  };
  const save = async () => {
    setSaving(true); setMsg(null);
    try {
      const saved = editing ? await api.put(`/purchase-invoices/${editing}`, payload()) : await api.post('/purchase-invoices', payload());
      await invs.reload(); setShowForm(false); setDetail(saved);
      ok(`Invoice ${saved.invoiceNumber} diregistrasi — hasil matching: ${saved.matchStatus === 'matched' ? 'sesuai' : 'TIDAK sesuai'}.`);
    } catch (e) { err(e.message); } finally { setSaving(false); }
  };
  const reloadDetail = async (id, text) => {
    await Promise.all([invs.reload(), pos.reload()]);
    try { setDetail(await api.get(`/purchase-invoices/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };

  const today = todayISO();
  const posted = invs.data.filter((i) => i.status === 'posted' && Number(i.outstanding) > 0);
  const outstanding = posted.reduce((a, i) => a + Number(i.outstanding), 0);
  const overdue = posted.filter((i) => i.dueDate < today).reduce((a, i) => a + Number(i.outstanding), 0);
  const rows = invs.data.filter((i) => !filter || i.status === filter || i.paymentStatus === filter);
  const sub = lines.filter((l) => l.on).reduce((a, l) => a + Number(l.qty || 0) * Number(l.price || 0), 0);

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🧮 Purchase Invoice</h2>
      <p style={{ color: '#666' }}>Registrasi tagihan supplier, pencocokan otomatis dengan PO & penerimaan, pencatatan utang usaha, dan pembayaran.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {invs.error && <Notice msg={{ type: 'err', text: invs.error }} onClose={() => {}} />}
      <Grid>
        <KV label="Utang usaha belum dibayar"><b>{rupiah(outstanding)}</b></KV>
        <KV label="Jatuh tempo terlewati"><b style={{ color: overdue ? '#a71d2a' : '#333' }}>{rupiah(overdue)}</b></KV>
        <KV label="Invoice menunggu approval">{invs.data.filter((i) => i.status === 'pending_approval').length}</KV>
      </Grid>
      {!showForm && (
        <div style={{ display: 'flex', gap: '8px', marginBottom: '10px' }}>
          <button onClick={openNew} style={btn('#28a745')} data-testid="new-invoice">+ Registrasi invoice</button>
          <select value={filter} onChange={(e) => setFilter(e.target.value)} style={{ padding: '6px' }}>
            <option value="">Semua</option>
            {['draft', 'pending_approval', 'posted', 'revision', 'rejected', 'cancelled', 'unpaid', 'partial', 'paid'].map((s) => <option key={s} value={s}>{s}</option>)}
          </select>
        </div>
      )}

      {showForm && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <h3 style={{ marginTop: 0 }}>{editing ? 'Ubah invoice' : 'Registrasi invoice supplier'}</h3>
          <Grid>
            <FormField label="Purchase Order *" basis="40%">
              <select disabled={!!editing} value={head.poId} onChange={(e) => pickPO(e.target.value)} style={inputStyle} data-testid="inv-po">
                <option value="">— pilih PO —</option>
                {invoicable.concat(po && !invoicable.some((x) => x.id === po.id) ? [po] : []).map((p) => <option key={p.id} value={p.id}>{p.poNumber} — {p.supplierName}</option>)}
              </select>
            </FormField>
            <FormField label="No. invoice supplier *" basis="22%"><input value={head.supplierInvoiceNumber} onChange={(e) => setHead({ ...head, supplierInvoiceNumber: e.target.value })} style={inputStyle} data-testid="inv-number" /></FormField>
            <FormField label="Tgl invoice *" basis="15%"><input type="date" max={today} value={head.invoiceDate} onChange={(e) => setHead({ ...head, invoiceDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Jatuh tempo (kosong = sesuai termin PO)" basis="20%"><input type="date" value={head.dueDate} onChange={(e) => setHead({ ...head, dueDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="No. faktur pajak" basis="22%"><input value={head.taxInvoiceNumber} onChange={(e) => setHead({ ...head, taxInvoiceNumber: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Nominal pajak di invoice (kosong = hitung otomatis)" basis="25%"><input type="number" min="0" value={head.taxAmount} onChange={(e) => setHead({ ...head, taxAmount: e.target.value })} style={inputStyle} data-testid="inv-tax" /></FormField>
          </Grid>
          {po && (
            <div style={{ overflowX: 'auto' }}>
              <table style={tableStyle}>
                <thead><tr>{['Tagih', 'Item', 'Qty PO', 'Diterima', 'Sudah ditagih', 'Qty tagihan', 'Harga invoice', 'Subtotal'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
                <tbody>
                  {po.items.map((it, i) => (
                    <tr key={i}>
                      <td style={cell}><input type="checkbox" checked={!!lines[i]?.on} onChange={(e) => setLine(i, { on: e.target.checked })} data-testid={`inv-on-${i}`} /></td>
                      <td style={cell}>{it.name}</td><td style={cell}>{it.qty}</td><td style={cell}>{it.receivedQty || 0}</td><td style={cell}>{it.invoicedQty || 0}</td>
                      <td style={cell}><input type="number" min="0" value={lines[i]?.qty ?? ''} onChange={(e) => setLine(i, { qty: e.target.value })} style={{ ...inputStyle, width: '90px' }} data-testid={`inv-qty-${i}`} /></td>
                      <td style={cell}><input type="number" min="0" value={lines[i]?.price ?? ''} onChange={(e) => setLine(i, { price: e.target.value })} style={{ ...inputStyle, width: '130px' }} data-testid={`inv-price-${i}`} /></td>
                      <td style={{ ...cell, textAlign: 'right' }}>{lines[i]?.on ? rupiah(Number(lines[i].qty || 0) * Number(lines[i].price || 0)) : '-'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              <div style={{ textAlign: 'right', margin: '6px 0' }}>Subtotal tagihan {rupiah(sub)}</div>
            </div>
          )}
          {preview && <><MatchTable m={preview.matching} /><div>Total invoice: <b>{rupiah(preview.total)}</b> (pajak {rupiah(preview.taxAmount)}) · jatuh tempo {fmtDate(preview.dueDate)}</div></>}
          <FormField label="Catatan" basis="100%"><input value={head.notes} onChange={(e) => setHead({ ...head, notes: e.target.value })} style={inputStyle} /></FormField>
          <div style={{ marginTop: '12px' }}>
            <button disabled={!po} onClick={doPreview} style={btn('#17a2b8')} data-testid="preview-match">Cek matching</button>
            <button disabled={saving || !po} onClick={save} style={btn('#007bff')} data-testid="save-invoice">{saving ? 'Menyimpan…' : 'Simpan invoice'}</button>
            <button onClick={() => setShowForm(false)} style={btn('#6c757d')}>Batal</button>
          </div>
        </div>
      )}

      {invs.loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['No. internal', 'Invoice supplier', 'Supplier', 'PO', 'Tgl', 'Jatuh tempo', 'Total', 'Matching', 'Status', 'Pembayaran', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {rows.map((i) => (
                <tr key={i.id} data-testid={`inv-row-${i.invoiceNumber}`}>
                  <td style={cell}><b>{i.invoiceNumber}</b></td><td style={cell}>{i.supplierInvoiceNumber}</td><td style={cell}>{i.supplierName}</td><td style={cell}>{i.poNumber}</td>
                  <td style={cell}>{fmtDate(i.invoiceDate)}</td>
                  <td style={{ ...cell, color: i.status === 'posted' && i.paymentStatus !== 'paid' && i.dueDate < today ? '#a71d2a' : '#333' }}>{fmtDate(i.dueDate)}</td>
                  <td style={{ ...cell, textAlign: 'right' }}>{rupiah(i.total)}</td>
                  <td style={cell}><PStatus status={i.matchStatus} /></td><td style={cell}><PStatus status={i.status} /></td>
                  <td style={cell}>{i.status === 'posted' ? <PStatus status={i.paymentStatus} /> : '-'}</td>
                  <td style={cell}><button onClick={() => reloadDetail(i.id)} style={btn('#17a2b8')}>Rincian</button></td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td colSpan={11} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada invoice.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {detail && <InvoiceDetail inv={detail} role={r} onClose={() => setDetail(null)} onEdit={() => openEdit(detail)} onChanged={(t) => reloadDetail(detail.id, t)} onError={err} onDeleted={async () => { await invs.reload(); setDetail(null); ok('Invoice dihapus.'); }} />}
    </div>
  );
}

function InvoiceDetail({ inv, role, onClose, onEdit, onChanged, onError, onDeleted }) {
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState('');
  const [pay, setPay] = useState({ amount: '', paymentDate: todayISO(), method: 'transfer', reference: '', note: '' });
  const editable = ['draft', 'revision'].includes(inv.status);
  const mismatch = inv.matchStatus === 'mismatch';
  const canPay = inv.status === 'posted' && Number(inv.outstanding) > 0 && ['admin', 'super_admin'].includes(role);
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };

  return (
    <Modal title={`Invoice ${inv.invoiceNumber}`} onClose={onClose} width={1040}>
      <Grid>
        <KV label="Status"><PStatus status={inv.status} /></KV><KV label="Matching"><PStatus status={inv.matchStatus} /></KV>
        <KV label="Pembayaran">{inv.status === 'posted' ? <PStatus status={inv.paymentStatus} /> : '-'}</KV>
        <KV label="Supplier">{inv.supplierName}</KV><KV label="PO">{inv.poNumber}</KV><KV label="No. invoice supplier">{inv.supplierInvoiceNumber}</KV>
        <KV label="Tgl invoice">{fmtDate(inv.invoiceDate)}</KV><KV label="Jatuh tempo">{fmtDate(inv.dueDate)}</KV><KV label="Faktur pajak">{inv.taxInvoiceNumber}</KV>
        <KV label="Subtotal">{rupiah(inv.subtotal)}</KV><KV label="Pajak">{rupiah(inv.taxAmount)}</KV><KV label="Total"><b>{rupiah(inv.total)}</b></KV>
        {inv.status === 'posted' ? <KV label="Sisa utang"><b>{rupiah(inv.outstanding)}</b></KV> : null}
      </Grid>
      <MatchTable m={inv.matching} />
      {inv.mismatchNote ? <p style={{ fontSize: '13px' }}>Catatan pengecualian: “{inv.mismatchNote}”</p> : null}

      {editable && (
        <div style={{ background: '#f3f8ff', padding: '10px', borderRadius: '6px', margin: '10px 0' }}>
          {mismatch && <FormField label="Alasan pengecualian (wajib karena tidak sesuai; menambah approval Admin)" basis="100%"><input value={note} onChange={(e) => setNote(e.target.value)} style={inputStyle} data-testid="mismatch-note" /></FormField>}
          <button disabled={busy || (mismatch && !note.trim())} onClick={() => run(async () => { await api.post(`/purchase-invoices/${inv.id}/submit`, { note }); }, 'Invoice diproses (diposting atau masuk approval).')} style={btn('#28a745')} data-testid="submit-invoice">Ajukan / posting</button>
          <button onClick={onEdit} style={btn('#007bff')}>Ubah</button>
          <button disabled={busy} onClick={async () => { if (window.confirm('Hapus invoice ini?')) { try { await api.del(`/purchase-invoices/${inv.id}`); await onDeleted(); } catch (e) { onError(e.message); } } }} style={btn('#dc3545')}>Hapus</button>
        </div>
      )}
      {['draft', 'revision', 'pending_approval'].includes(inv.status) && (
        <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) run(() => api.post(`/purchase-invoices/${inv.id}/cancel`, { note: n }), 'Invoice dibatalkan.'); }} style={btn('#6c757d')}>Batalkan invoice</button>
      )}

      <ApprovalPanel type="invoice" doc={inv} role={role} onDone={onChanged} onError={onError} />

      {inv.status === 'posted' && (
        <div style={{ margin: '12px 0' }}>
          <b>Pencatatan utang usaha (jurnal)</b>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>Akun</th><th style={headCell}>Debit</th><th style={headCell}>Kredit</th></tr></thead>
            <tbody>{(inv.journal || []).map((j, i) => <tr key={i}><td style={cell}>{j.account}</td><td style={{ ...cell, textAlign: 'right' }}>{j.debit ? rupiah(j.debit) : ''}</td><td style={{ ...cell, textAlign: 'right' }}>{j.credit ? rupiah(j.credit) : ''}</td></tr>)}</tbody>
          </table>
          <b style={{ display: 'block', marginTop: '10px' }}>Pembayaran</b>
          <table style={tableStyle}>
            <thead><tr>{['Tanggal', 'Nominal', 'Metode', 'Referensi', 'Oleh'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {(inv.payments || []).map((p, i) => <tr key={i}><td style={cell}>{fmtDate(p.date)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(p.amount)}</td><td style={cell}>{p.method}</td><td style={cell}>{p.reference || '-'}</td><td style={cell}>{p.paidBy} · {fmtTime(p.recordedAt)}</td></tr>)}
              {!(inv.payments || []).length && <tr><td colSpan={5} style={{ ...cell, color: '#888', textAlign: 'center' }}>Belum ada pembayaran.</td></tr>}
            </tbody>
          </table>
          {canPay && (
            <div style={{ background: '#f6fff6', padding: '10px', borderRadius: '6px', marginTop: '8px' }}>
              <Grid>
                <FormField label="Nominal" basis="20%"><input type="number" min="0" value={pay.amount} onChange={(e) => setPay({ ...pay, amount: e.target.value })} placeholder={String(inv.outstanding)} style={inputStyle} data-testid="pay-amount" /></FormField>
                <FormField label="Tanggal" basis="16%"><input type="date" max={todayISO()} value={pay.paymentDate} onChange={(e) => setPay({ ...pay, paymentDate: e.target.value })} style={inputStyle} /></FormField>
                <FormField label="Metode" basis="14%"><select value={pay.method} onChange={(e) => setPay({ ...pay, method: e.target.value })} style={inputStyle}><option value="transfer">Transfer</option><option value="cash">Tunai</option><option value="giro">Giro</option></select></FormField>
                <FormField label="Referensi" basis="25%"><input value={pay.reference} onChange={(e) => setPay({ ...pay, reference: e.target.value })} style={inputStyle} /></FormField>
              </Grid>
              <button disabled={busy} onClick={() => run(() => api.post(`/purchase-invoices/${inv.id}/payments`, { ...pay, amount: Number(pay.amount || inv.outstanding) }), 'Pembayaran dicatat.')} style={btn('#28a745')} data-testid="pay-btn">Catat pembayaran</button>
            </div>
          )}
        </div>
      )}
      <HistoryTable history={inv.history} />
    </Modal>
  );
}
