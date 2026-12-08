import React, { useState } from 'react';
import { api } from '../../api';
import {
  useData, Notice, Modal, PStatus, FormField, Grid, KV, ApprovalPanel, HistoryTable, btn, inputStyle, cell, headCell, tableStyle, rupiah, fmtDate, todayISO,
} from '../procurement/procShared';
import { PricedItemsEditor, Totals, SalesItemsTable, FilterBar, matches, blankSalesItem, salesItemsPayload, salesItemsFromDoc, useSalesSettings } from './salesShared';

const STATUS = [['draft', 'Draft'], ['pending_approval', 'Menunggu approval'], ['approved', 'Disetujui (siap kirim)'], ['sent', 'Terkirim ke pelanggan'], ['accepted', 'Disepakati'], ['converted', 'Sudah jadi SO'], ['declined', 'Ditolak pelanggan'], ['rejected', 'Ditolak approver'], ['revision', 'Perlu revisi'], ['cancelled', 'Dibatalkan']];
const addDays = (d, n) => { const t = new Date(`${d}T00:00:00`); t.setDate(t.getDate() + n); return `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, '0')}-${String(t.getDate()).padStart(2, '0')}`; };

// 4.2 Quotation → Sales Order
export default function QuotationModule({ role, onOpenSO }) {
  const { data: list, reload, loading } = useData('/quotations');
  const { data: customers } = useData('/customers');
  const { data: products } = useData('/products');
  const settings = useSalesSettings();
  const [q, setQ] = useState('');
  const [st, setSt] = useState('');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null);
  const [pricing, setPricing] = useState(null);
  const [detail, setDetail] = useState(null);
  const [busy, setBusy] = useState(false);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  const usable = customers.filter((c) => !c.status || c.status === 'active');
  const rows = list.filter((x) => (!st || (st === 'expired' ? x.expired : x.status === st)) && matches(x, q, ['quotationNumber', 'customerName']));

  const open = (x) => {
    setPricing(null);
    if (!x) { const d = todayISO(); setForm({ customerId: '', quotationDate: d, validUntil: addDays(d, settings?.quotationValidDays || 14), deliveryDate: '', paymentTermDays: '', taxPercent: '11', notes: '', items: [blankSalesItem()] }); return; }
    setForm({ id: x.id, customerId: x.customerId, quotationDate: x.quotationDate, validUntil: x.validUntil || '', deliveryDate: x.deliveryDate || '', paymentTermDays: x.paymentTermDays ?? '', taxPercent: String(x.taxPercent ?? 0), notes: x.notes || '', items: salesItemsFromDoc(x.items) });
  };
  const body = (f) => ({
    customerId: f.customerId, quotationDate: f.quotationDate, validUntil: f.validUntil, deliveryDate: f.deliveryDate,
    ...(f.paymentTermDays === '' ? {} : { paymentTermDays: Number(f.paymentTermDays) }), taxPercent: Number(f.taxPercent || 0), notes: f.notes, items: salesItemsPayload(f.items),
  });
  const save = async () => {
    setBusy(true);
    try {
      if (form.id) await api.put(`/quotations/${form.id}`, body(form)); else await api.post('/quotations', body(form));
      setForm(null); ok('Quotation disimpan sebagai draft.'); await reload();
    } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const act = async (x, path, text, withNote) => {
    let note;
    if (withNote) { note = window.prompt(withNote, ''); if (note === null) return; }
    setBusy(true);
    try {
      const r = await api.post(`/quotations/${x.id}/${path}`, withNote ? { note } : {});
      ok(path === 'convert' ? `Sales Order ${r.soNumber} dibuat (draft).` : text); await reload(); setDetail(null);
      if (path === 'convert') onOpenSO?.(r);
    } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const del = async (x) => { if (!window.confirm(`Hapus ${x.quotationNumber}?`)) return; try { await api.del(`/quotations/${x.id}`); ok('Quotation dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  const editable = (x) => ['draft', 'revision', 'rejected'].includes(x.status);

  const Actions = ({ x }) => (
    <>
      {editable(x) && <button onClick={() => open(x)} style={btn('#ffc107', '#000')}>Ubah</button>}
      {editable(x) && <button disabled={busy} onClick={() => act(x, 'submit', 'Quotation diajukan.')} style={btn('#28a745')} data-testid={`qt-submit-${x.quotationNumber}`}>Ajukan</button>}
      {x.status === 'approved' && !x.expired && <button disabled={busy} onClick={() => act(x, 'send', 'Quotation ditandai terkirim.')} style={btn('#17a2b8')}>Kirim ke pelanggan</button>}
      {x.status === 'sent' && !x.expired && <button disabled={busy} onClick={() => act(x, 'accept', 'Persetujuan pelanggan dicatat.')} style={btn('#28a745')} data-testid={`qt-accept-${x.quotationNumber}`}>Pelanggan setuju</button>}
      {['sent', 'approved'].includes(x.status) && <button disabled={busy} onClick={() => act(x, 'decline', 'Penolakan pelanggan dicatat.', 'Alasan penolakan pelanggan (wajib):')} style={btn('#dc3545')}>Pelanggan menolak</button>}
      {x.status === 'accepted' && !x.expired && <button disabled={busy} onClick={() => act(x, 'convert', '')} style={btn('#6f42c1')} data-testid={`qt-convert-${x.quotationNumber}`}>Jadikan Sales Order</button>}
      {['draft', 'revision', 'rejected', 'pending_approval', 'approved', 'sent', 'accepted'].includes(x.status) && <button disabled={busy} onClick={() => act(x, 'cancel', 'Quotation dibatalkan.', 'Alasan pembatalan (wajib):')} style={btn('#6c757d')}>Batalkan</button>}
      {['draft', 'cancelled'].includes(x.status) && <button onClick={() => del(x)} style={btn('#dc3545')}>Hapus</button>}
    </>
  );

  return (
    <div data-testid="quotation-module">
      <h2 style={{ marginTop: 0 }}>📨 Quotation</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Penawaran harga berisi produk, kuantitas, harga, diskon, dan masa berlaku. Harga dihitung server dari price list dan aturan diskon; di luar kewenangan perlu approval.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-quotation">+ Quotation baru</button>
      <FilterBar q={q} setQ={setQ} status={st} setStatus={setSt} statuses={[...STATUS, ['expired', 'Kedaluwarsa']]} />
      {loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>No. Quotation</th><th style={headCell}>Tanggal</th><th style={headCell}>Berlaku s.d.</th><th style={headCell}>Customer</th><th style={headCell}>Total</th><th style={headCell}>Status</th><th style={headCell}>Aksi</th></tr></thead>
            <tbody>
              {rows.map((x) => (
                <tr key={x.id}>
                  <td style={cell}><b>{x.quotationNumber}</b>{x.soNumber ? <div style={{ fontSize: '11px' }}>→ {x.soNumber}</div> : null}</td>
                  <td style={cell}>{fmtDate(x.quotationDate)}</td>
                  <td style={cell}>{fmtDate(x.validUntil)}{x.expired ? <div style={{ color: '#a71d2a', fontSize: '11px', fontWeight: 'bold' }}>Kedaluwarsa</div> : null}</td>
                  <td style={cell}>{x.customerName}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(x.total)}</td>
                  <td style={cell}><PStatus status={x.status} /></td>
                  <td style={cell}><button onClick={() => setDetail(x)} style={btn('#17a2b8')}>Detail</button><Actions x={x} /></td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td style={cell} colSpan={7}>Tidak ada quotation.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {form && (
        <Modal title={form.id ? 'Ubah quotation' : 'Quotation baru'} onClose={() => setForm(null)} width={1100}>
          <Grid>
            <FormField label="Customer *" basis="34%"><select value={form.customerId} onChange={(e) => setForm({ ...form, customerId: e.target.value })} style={inputStyle} data-testid="qt-customer"><option value="">— pilih customer aktif —</option>{usable.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>
            <FormField label="Tanggal"><input type="date" value={form.quotationDate} onChange={(e) => setForm({ ...form, quotationDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Berlaku sampai"><input type="date" value={form.validUntil} onChange={(e) => setForm({ ...form, validUntil: e.target.value })} style={inputStyle} data-testid="qt-valid" /></FormField>
            <FormField label="Rencana kirim"><input type="date" value={form.deliveryDate} onChange={(e) => setForm({ ...form, deliveryDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Termin (hari)"><input type="number" min="0" placeholder="ikuti customer" value={form.paymentTermDays} onChange={(e) => setForm({ ...form, paymentTermDays: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Pajak (%)"><input type="number" min="0" max="100" value={form.taxPercent} onChange={(e) => setForm({ ...form, taxPercent: e.target.value })} style={inputStyle} data-testid="qt-tax" /></FormField>
          </Grid>
          <PricedItemsEditor customerId={form.customerId} date={form.quotationDate} items={form.items} onChange={(items) => setForm({ ...form, items })} products={products} onPricing={setPricing} />
          <Totals subtotal={pricing?.subtotal} taxPercent={form.taxPercent} />
          <FormField label="Catatan / syarat penjualan" basis="100%"><textarea value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={{ ...inputStyle, minHeight: '56px' }} /></FormField>
          <div style={{ marginTop: '12px' }}><button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-quotation">Simpan draft</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
        </Modal>
      )}

      {detail && (() => {
        const x = list.find((r) => r.id === detail.id) || detail;
        return (
          <Modal title={`Quotation ${x.quotationNumber}`} onClose={() => setDetail(null)} width={1100}>
            <Grid>
              <KV label="Status"><PStatus status={x.status} /></KV><KV label="Customer">{x.customerName}</KV><KV label="Tanggal">{fmtDate(x.quotationDate)}</KV>
              <KV label="Berlaku s.d.">{fmtDate(x.validUntil)}{x.expired ? ' (kedaluwarsa)' : ''}</KV><KV label="Rencana kirim">{x.deliveryDate ? fmtDate(x.deliveryDate) : '-'}</KV><KV label="Termin">{x.paymentTermDays} hari</KV>
              <KV label="Sales Order">{x.soNumber}</KV>
            </Grid>
            <SalesItemsTable items={x.items} />
            <Totals subtotal={x.subtotal} taxPercent={x.taxPercent} />
            {x.notes && <p style={{ fontSize: '13px' }}>Catatan: {x.notes}</p>}
            {x.pricingFlags?.needsApproval && <div style={{ border: '1px solid #ffc107', background: '#fff8e1', borderRadius: '6px', padding: '8px 12px', fontSize: '13px' }}><b>Alasan approval:</b><ul style={{ margin: '4px 0 0 18px', padding: 0 }}>{x.pricingFlags.reasons.map((r, i) => <li key={i}>{r}</li>)}</ul></div>}
            <ApprovalPanel type="quotation" doc={x} role={role} onDone={async (m) => { ok(m); await reload(); }} onError={bad} />
            <div style={{ margin: '10px 0' }}><Actions x={x} /></div>
            <HistoryTable history={x.history} />
          </Modal>
        );
      })()}
    </div>
  );
}
