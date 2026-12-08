import React, { useState } from 'react';
import { api } from '../../api';
import {
  useData, Notice, Modal, PStatus, FormField, Grid, KV, HistoryTable, btn, inputStyle, cell, headCell, tableStyle, rupiah, fmtDate, todayISO, num, normRole,
} from '../procurement/procShared';
import { FilterBar, matches, useSalesSettings } from './salesShared';

const STATUS = [['draft', 'Draft'], ['issued', 'Terbit'], ['partial', 'Dibayar sebagian'], ['paid', 'Lunas'], ['cancelled', 'Dibatalkan']];

// 4.5 Sales Invoice: memakai mesin piutang (AR) Finance. Dasar penagihan: qty terkirim (DO) atau qty pesanan, sesuai kebijakan penjualan.
export default function SalesInvoiceModule({ role }) {
  const mgr = ['manager', 'admin', 'super_admin'].includes(normRole(role));
  const { data: list, reload, loading } = useData('/finance/ar/invoices');
  const settings = useSalesSettings();
  const [q, setQ] = useState('');
  const [st, setSt] = useState('');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null);
  const [orders, setOrders] = useState([]);
  const [detail, setDetail] = useState(null);
  const [busy, setBusy] = useState(false);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  const rows = list.filter((x) => (!st || x.status === st) && matches(x, q, ['invoiceNumber', 'soNumber', 'customerName', 'doNumber']));

  const openNew = async () => {
    try { setOrders(await api.get('/finance/ar/billable-orders')); } catch (e) { bad(e.message); return; }
    setForm({ soId: '', doId: '', invoiceDate: todayISO(), termDays: 30, dueDate: '', reference: '', notes: '', qty: {} });
  };
  const order = form && orders.find((o) => o.soId === form.soId);
  const prefill = (o, doId) => {
    const d = (o?.deliveries || []).find((x) => x.id === doId);
    const qty = {};
    (o?.lines || []).forEach((l) => {
      const dq = d ? (d.lines.find((x) => Number(x.soLine) === Number(l.soLine))?.qty || 0) : l.remaining;
      qty[l.soLine] = Math.min(dq, l.remaining);
    });
    return qty;
  };
  const pickSO = (soId) => {
    const o = orders.find((x) => x.soId === soId);
    setForm({ ...form, soId, doId: '', termDays: o?.paymentTermDays ?? 30, qty: prefill(o, '') });
  };
  const pickDO = (doId) => setForm({ ...form, doId, qty: prefill(order, doId) });
  const subtotal = order ? order.lines.reduce((a, l) => a + num(form.qty[l.soLine]) * l.price, 0) : 0;
  const save = async () => {
    setBusy(true);
    try {
      const items = order.lines.filter((l) => num(form.qty[l.soLine]) > 0).map((l) => ({ soLine: l.soLine, qty: num(form.qty[l.soLine]) }));
      const inv = await api.post('/finance/ar/invoices', { soId: form.soId, doId: form.doId, invoiceDate: form.invoiceDate, termDays: num(form.termDays), dueDate: form.dueDate, reference: form.reference, notes: form.notes, items });
      setForm(null); ok(`Invoice ${inv.invoiceNumber} tersimpan sebagai draft.`); await reload(); setDetail(inv);
    } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const post = async (inv, path, body, text) => {
    setBusy(true);
    try { await api.post(`/finance/ar/invoices/${inv.id}/${path}`, body || {}); ok(text); await reload(); setDetail(await api.get(`/finance/ar/invoices/${inv.id}`)); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const del = async (inv) => { if (!window.confirm('Hapus invoice?')) return; try { await api.del(`/finance/ar/invoices/${inv.id}`); ok('Invoice dihapus.'); setDetail(null); await reload(); } catch (e) { bad(e.message); } };

  return (
    <div data-testid="sinv-module">
      <h2 style={{ marginTop: 0 }}>🧮 Sales Invoice</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Menagihkan barang yang benar-benar dapat ditagih{settings ? ` (dasar penagihan saat ini: ${settings.billingBasis === 'delivery' ? 'qty terkirim' : 'qty pesanan'})` : ''}. Invoice terbit mencatat piutang dan jurnal; penerimaan pembayaran dicatat di Finance → Piutang.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <button onClick={openNew} style={btn('#28a745')} data-testid="add-sinv">+ Invoice baru</button>
      <FilterBar q={q} setQ={setQ} status={st} setStatus={setSt} statuses={STATUS} placeholder="Cari no. invoice / SO / DO / customer…" />
      {loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>No. invoice</th><th style={headCell}>SO / DO</th><th style={headCell}>Customer</th><th style={headCell}>Tanggal</th><th style={headCell}>Jatuh tempo</th><th style={headCell}>Total</th><th style={headCell}>Sisa piutang</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
            <tbody>
              {rows.map((i) => (
                <tr key={i.id} data-testid={`sinv-row-${i.invoiceNumber}`} style={{ background: i.daysOverdue > 0 ? '#fff7f0' : undefined }}>
                  <td style={cell}><b>{i.invoiceNumber}</b></td><td style={cell}>{i.soNumber}{i.doNumber ? ` / ${i.doNumber}` : ''}</td><td style={cell}>{i.customerName}</td>
                  <td style={cell}>{fmtDate(i.invoiceDate)}</td><td style={cell}>{fmtDate(i.dueDate)}{i.daysOverdue > 0 ? ` (${i.daysOverdue} hr)` : ''}</td>
                  <td style={{ ...cell, textAlign: 'right' }}>{rupiah(i.total)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(i.outstanding)}</td><td style={cell}><PStatus status={i.status} /></td>
                  <td style={cell}><button onClick={() => setDetail(i)} style={btn('#17a2b8')} data-testid={`sinv-open-${i.invoiceNumber}`}>Rincian</button></td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td style={cell} colSpan={9}>Belum ada invoice.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {form && (
        <Modal title="Invoice penjualan baru" onClose={() => setForm(null)} width={900}>
          <Grid>
            <FormField label="Sales Order *" basis="40%"><select value={form.soId} onChange={(e) => pickSO(e.target.value)} style={inputStyle} data-testid="sinv-so"><option value="">— pilih SO yang dapat ditagih —</option>{orders.map((o) => <option key={o.soId} value={o.soId}>{o.soNumber} — {o.customerName}</option>)}</select></FormField>
            <FormField label="Dasar: Delivery Order" basis="30%"><select value={form.doId} onChange={(e) => pickDO(e.target.value)} style={inputStyle} disabled={!order} data-testid="sinv-do"><option value="">Semua sisa yang dapat ditagih</option>{(order?.deliveries || []).map((d) => <option key={d.id} value={d.id}>{d.doNumber} ({fmtDate(d.shippedDate)})</option>)}</select></FormField>
            <FormField label="Tanggal invoice *" basis="16%"><input type="date" value={form.invoiceDate} onChange={(e) => setForm({ ...form, invoiceDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Termin (hari)" basis="12%"><input type="number" min="0" value={form.termDays} onChange={(e) => setForm({ ...form, termDays: e.target.value, dueDate: '' })} style={inputStyle} data-testid="sinv-term" /></FormField>
            <FormField label="Jatuh tempo (opsional)" basis="20%"><input type="date" value={form.dueDate} onChange={(e) => setForm({ ...form, dueDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Referensi pelanggan (no. PO)" basis="35%"><input value={form.reference} maxLength={100} onChange={(e) => setForm({ ...form, reference: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Catatan" basis="40%"><input value={form.notes} maxLength={500} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>Barang</th><th style={headCell}>Dipesan</th><th style={headCell}>Terkirim</th><th style={headCell}>Dapat ditagih</th><th style={headCell}>Qty ditagih</th><th style={headCell}>Harga</th><th style={headCell}>Jumlah</th></tr></thead>
            <tbody>
              {(order?.lines || []).map((l) => (
                <tr key={l.soLine}><td style={cell}>{l.name}</td><td style={cell}>{l.qty}</td><td style={cell}>{l.delivered}</td><td style={cell}>{l.remaining}</td>
                  <td style={cell}><input type="number" min="0" max={l.remaining} step="1" value={form.qty[l.soLine] ?? ''} onChange={(e) => setForm({ ...form, qty: { ...form.qty, [l.soLine]: e.target.value } })} style={{ ...inputStyle, width: '90px' }} data-testid={`sinv-qty-${l.soLine}`} /></td>
                  <td style={{ ...cell, textAlign: 'right' }}>{rupiah(l.price)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(num(form.qty[l.soLine]) * l.price)}</td></tr>
              ))}
              {!order && <tr><td style={cell} colSpan={7}>Pilih Sales Order.</td></tr>}
            </tbody>
          </table>
          <p style={{ margin: '8px 0' }}>Subtotal {rupiah(subtotal)} · pajak {order?.taxPercent || 0}% · <b>Total {rupiah(subtotal * (1 + (order?.taxPercent || 0) / 100))}</b></p>
          <button disabled={busy || !form.soId} onClick={save} style={btn('#28a745')} data-testid="save-sinv">Simpan draft</button>
        </Modal>
      )}

      {detail && (() => {
        const i = list.find((r) => r.id === detail.id) || detail;
        return (
          <Modal title={`${i.invoiceNumber} — ${i.customerName}`} onClose={() => setDetail(null)} width={900}>
            <Grid>
              <KV label="Status"><PStatus status={i.status} /></KV><KV label="Sales Order">{i.soNumber}</KV><KV label="Delivery Order">{i.doNumber}</KV>
              <KV label="Tanggal / jatuh tempo">{fmtDate(i.invoiceDate)} / {fmtDate(i.dueDate)}</KV><KV label="Total"><b>{rupiah(i.total)}</b></KV><KV label="Sisa piutang"><b>{rupiah(i.outstanding)}</b></KV>
              <KV label="Jurnal">{i.journalNumber}</KV><KV label="Referensi">{i.reference}</KV>
            </Grid>
            <table style={tableStyle}>
              <thead><tr><th style={headCell}>Barang</th><th style={headCell}>Qty</th><th style={headCell}>Harga</th><th style={headCell}>Jumlah</th></tr></thead>
              <tbody>
                {(i.items || []).map((it) => <tr key={it.soLine}><td style={cell}>{it.name}</td><td style={cell}>{it.qty}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(it.price)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(it.amount)}</td></tr>)}
                <tr><td colSpan={3} style={{ ...cell, textAlign: 'right' }}>Subtotal</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(i.subtotal)}</td></tr>
                <tr><td colSpan={3} style={{ ...cell, textAlign: 'right' }}>Pajak {i.taxPercent}%</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(i.taxAmount)}</td></tr>
                <tr style={{ fontWeight: 600 }}><td colSpan={3} style={{ ...cell, textAlign: 'right' }}>Total</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(i.total)}</td></tr>
              </tbody>
            </table>
            {(i.receipts || []).length > 0 && <p style={{ fontSize: '13px' }}>Pembayaran: {i.receipts.map((r) => `${fmtDate(r.date)} ${rupiah(r.applied)}`).join(' · ')}</p>}
            {(i.creditNotes || []).length > 0 && <p style={{ fontSize: '13px' }}>Credit note: {i.creditNotes.map((c) => `${c.cnNumber} ${rupiah(c.amount)}`).join(' · ')}</p>}
            <div style={{ margin: '12px 0' }}>
              {i.status === 'draft' && <button disabled={busy} onClick={() => post(i, 'issue', {}, 'Invoice diterbitkan; piutang dan jurnal tercatat.')} style={btn('#28a745')} data-testid="sinv-issue">Terbitkan</button>}
              {i.status === 'issued' && mgr && <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) post(i, 'void', { note: n.trim() }, 'Invoice dibatalkan.'); }} style={btn('#dc3545')}>Batalkan</button>}
              {['draft', 'cancelled'].includes(i.status) && <button disabled={busy} onClick={() => del(i)} style={btn('#6c757d')}>Hapus</button>}
            </div>
            <HistoryTable history={i.history} />
          </Modal>
        );
      })()}
    </div>
  );
}
