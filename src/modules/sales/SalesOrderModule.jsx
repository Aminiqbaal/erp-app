import React, { useState } from 'react';
import { api } from '../../api';
import PdfPreviewModal from '../../components/PdfPreviewModal';
import {
  useData, Notice, Modal, PStatus, FormField, Grid, KV, ApprovalPanel, HistoryTable, btn, inputStyle, cell, headCell, tableStyle, rupiah, fmtDate, todayISO,
} from '../procurement/procShared';
import { PricedItemsEditor, Totals, SalesItemsTable, FilterBar, matches, blankSalesItem, salesItemsPayload, salesItemsFromDoc } from './salesShared';

const STATUS = [['draft', 'Draft'], ['pending_approval', 'Menunggu approval'], ['approved', 'Disetujui'], ['in_delivery', 'Dalam pengiriman'], ['delivered', 'Terkirim penuh'], ['closed', 'Selesai'], ['rejected', 'Ditolak'], ['revision', 'Perlu revisi'], ['cancelled', 'Dibatalkan'], ['legacy', 'SO lama']];
const SoStatus = ({ status }) => (status ? <PStatus status={status} /> : <span style={{ background: '#e2e3e5', color: '#383d41', padding: '3px 9px', borderRadius: '10px', fontSize: '12px', fontWeight: 'bold' }}>SO lama</span>);

// 4.2 Sales Order: dari quotation atau dibuat langsung; stok, batas kredit, harga, dan tanggal diperiksa saat diajukan.
export default function SalesOrderModule({ role }) {
  const { data: list, reload, loading } = useData('/sales-orders');
  const { data: customers } = useData('/customers');
  const { data: products } = useData('/products');
  const { data: templates } = useData('/so-templates');
  const [q, setQ] = useState('');
  const [st, setSt] = useState('');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null);
  const [pricing, setPricing] = useState(null);
  const [detail, setDetail] = useState(null);
  const [check, setCheck] = useState(null);
  const [pdfOrder, setPdfOrder] = useState(null);
  const [busy, setBusy] = useState(false);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  const usable = customers.filter((c) => !c.status || c.status === 'active');
  const rows = list.filter((x) => (!st || (st === 'legacy' ? !x.status : x.status === st)) && matches(x, q, ['soNumber', 'customerName', 'customerPo']));
  const editable = (x) => ['', 'draft', 'revision', 'rejected'].includes(x.status || '');

  const open = (x) => {
    setPricing(null);
    if (!x) { setForm({ customerId: '', orderDate: todayISO(), deliveryDate: '', shipTo: '', customerPo: '', paymentTermDays: '', taxPercent: '11', notes: '', items: [blankSalesItem()] }); return; }
    setForm({ id: x.id, customerId: x.customerId, orderDate: x.orderDate, deliveryDate: x.deliveryDate || '', shipTo: x.shipTo || '', customerPo: x.customerPo || '', paymentTermDays: x.paymentTermDays ?? '', taxPercent: String(x.taxPercent ?? 0), notes: x.notes || '', items: salesItemsFromDoc(x.items) });
  };
  const body = (f) => ({
    customerId: f.customerId, orderDate: f.orderDate, deliveryDate: f.deliveryDate, shipTo: f.shipTo, customerPo: f.customerPo,
    ...(f.paymentTermDays === '' ? {} : { paymentTermDays: Number(f.paymentTermDays) }), taxPercent: Number(f.taxPercent || 0), notes: f.notes, items: salesItemsPayload(f.items),
  });
  const pickCustomer = (id) => {
    const c = customers.find((x) => x.id === id);
    const ship = (c?.shippingAddresses || []).find((a) => a.default)?.address || c?.address || '';
    setForm({ ...form, customerId: id, shipTo: ship });
  };
  const save = async () => {
    setBusy(true);
    try {
      if (form.id) await api.put(`/sales-orders/${form.id}`, body(form)); else await api.post('/sales-orders', body(form));
      setForm(null); ok('Sales Order disimpan.'); await reload();
    } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const act = async (x, path, text, withNote) => {
    let note;
    if (withNote) { note = window.prompt(withNote, ''); if (note === null) return; }
    setBusy(true);
    try { await api.post(`/sales-orders/${x.id}/${path}`, withNote ? { note } : {}); ok(text); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const doCheck = async (x) => { try { setCheck(await api.get(`/sales-orders/${x.id}/check`)); } catch (e) { bad(e.message); } };
  const del = async (x) => { if (!window.confirm(`Hapus ${x.soNumber}?`)) return; try { await api.del(`/sales-orders/${x.id}`); ok('Sales Order dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  const openPdf = async (x) => { try { await api.get('/so-templates'); } catch { /* pakai template yang sudah dimuat */ } setPdfOrder(x); };

  const Actions = ({ x }) => (
    <>
      {editable(x) && <button onClick={() => open(x)} style={btn('#ffc107', '#000')}>Ubah</button>}
      {['draft', 'revision', 'rejected'].includes(x.status) && <button disabled={busy} onClick={() => act(x, 'submit', 'Sales Order diproses (lihat statusnya).')} style={btn('#28a745')} data-testid={`so-submit-${x.soNumber}`}>Ajukan</button>}
      {['draft', 'revision', 'rejected', 'pending_approval', 'approved'].includes(x.status) && <button disabled={busy} onClick={() => act(x, 'cancel', 'Sales Order dibatalkan.', 'Alasan pembatalan (wajib):')} style={btn('#6c757d')}>Batalkan</button>}
      {['', 'draft', 'cancelled'].includes(x.status || '') && <button onClick={() => del(x)} style={btn('#dc3545')}>Hapus</button>}
      <button onClick={() => openPdf(x)} style={btn('#17a2b8')}>📄 PDF</button>
    </>
  );

  return (
    <div data-testid="so-module">
      <h2 style={{ marginTop: 0 }}>🛒 Sales Order</h2>
      <p style={{ color: '#666', marginTop: 0 }}>SO yang disetujui menjadi dasar alokasi stok, pengiriman, dan penagihan. Saat diajukan sistem memeriksa stok, batas kredit, harga, dan tanggal kirim.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-so">+ Sales Order baru</button>
      <FilterBar q={q} setQ={setQ} status={st} setStatus={setSt} statuses={STATUS} placeholder="Cari no. SO / customer / PO customer…" />
      {loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>No. SO</th><th style={headCell}>Tanggal</th><th style={headCell}>Customer</th><th style={headCell}>Kirim</th><th style={headCell}>Total</th><th style={headCell}>Pemenuhan</th><th style={headCell}>Status</th><th style={headCell}>Aksi</th></tr></thead>
            <tbody>
              {rows.map((x) => (
                <tr key={x.id} data-testid={`so-row-${x.soNumber}`}>
                  <td style={cell}><b>{x.soNumber}</b>{x.quotationNumber ? <div style={{ fontSize: '11px' }}>dari {x.quotationNumber}</div> : null}</td>
                  <td style={cell}>{fmtDate(x.orderDate)}</td><td style={cell}>{x.customerName}{x.customerPo ? <div style={{ fontSize: '11px', color: '#777' }}>PO: {x.customerPo}</div> : null}</td>
                  <td style={cell}>{x.deliveryDate ? fmtDate(x.deliveryDate) : '-'}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(x.total)}</td>
                  <td style={cell}>{x.orderedQty !== undefined ? <span style={{ fontSize: '12px' }}>Kirim {x.deliveredQty || 0}/{x.orderedQty}<br />Tagih {x.invoicedQty || 0}/{x.orderedQty}</span> : '-'}</td>
                  <td style={cell}><SoStatus status={x.status} /></td>
                  <td style={cell}><button onClick={() => { setCheck(null); setDetail(x); }} style={btn('#17a2b8')} data-testid={`so-detail-${x.soNumber}`}>Detail</button><Actions x={x} /></td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td style={cell} colSpan={8}>Tidak ada Sales Order.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {form && (
        <Modal title={form.id ? 'Ubah Sales Order' : 'Sales Order baru'} onClose={() => setForm(null)} width={1100}>
          <Grid>
            <FormField label="Customer *" basis="34%"><select value={form.customerId} onChange={(e) => pickCustomer(e.target.value)} style={inputStyle} data-testid="so-customer"><option value="">— pilih customer aktif —</option>{usable.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>
            <FormField label="Tanggal order"><input type="date" value={form.orderDate} onChange={(e) => setForm({ ...form, orderDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Tanggal kirim"><input type="date" value={form.deliveryDate} onChange={(e) => setForm({ ...form, deliveryDate: e.target.value })} style={inputStyle} data-testid="so-delivery-date" /></FormField>
            <FormField label="No. PO customer"><input value={form.customerPo} onChange={(e) => setForm({ ...form, customerPo: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Termin (hari)"><input type="number" min="0" placeholder="ikuti customer" value={form.paymentTermDays} onChange={(e) => setForm({ ...form, paymentTermDays: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Pajak (%)"><input type="number" min="0" max="100" value={form.taxPercent} onChange={(e) => setForm({ ...form, taxPercent: e.target.value })} style={inputStyle} data-testid="so-tax" /></FormField>
            <FormField label="Alamat pengiriman" basis="100%"><input value={form.shipTo} onChange={(e) => setForm({ ...form, shipTo: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <PricedItemsEditor customerId={form.customerId} date={form.orderDate} items={form.items} onChange={(items) => setForm({ ...form, items })} products={products} onPricing={setPricing} />
          <Totals subtotal={pricing?.subtotal} taxPercent={form.taxPercent} />
          <FormField label="Catatan" basis="100%"><textarea value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={{ ...inputStyle, minHeight: '56px' }} /></FormField>
          <div style={{ marginTop: '12px' }}><button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-so">Simpan</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
        </Modal>
      )}

      {detail && (() => {
        const x = list.find((r) => r.id === detail.id) || detail;
        const ck = x.checks;
        return (
          <Modal title={`Sales Order ${x.soNumber}`} onClose={() => setDetail(null)} width={1100}>
            <Grid>
              <KV label="Status"><SoStatus status={x.status} /></KV><KV label="Customer">{x.customerName}</KV><KV label="Tanggal">{fmtDate(x.orderDate)}</KV>
              <KV label="Tanggal kirim">{x.deliveryDate ? fmtDate(x.deliveryDate) : '-'}</KV><KV label="Alamat kirim">{x.shipTo || x.customerAddress}</KV><KV label="Termin">{x.paymentTermDays ?? '-'} hari</KV>
              <KV label="PO customer">{x.customerPo}</KV><KV label="Dari quotation">{x.quotationNumber}</KV><KV label="Harga">{x.priceLocked ? '🔒 terkunci' : 'belum dikunci'}</KV>
            </Grid>
            <SalesItemsTable items={x.items} extra={[{ label: 'Terkirim', render: (it) => it.delivered ?? 0 }, { label: 'Ditagih', render: (it) => it.invoiced ?? 0 }, { label: 'Retur', render: (it) => it.returned ?? 0 }]} />
            <Totals subtotal={x.subtotal} taxPercent={x.taxPercent} />
            {x.notes && <p style={{ fontSize: '13px' }}>Catatan: {x.notes}</p>}
            {ck && (
              <div style={{ border: '1px solid #ddd', borderRadius: '6px', padding: '8px 12px', margin: '10px 0', fontSize: '13px', background: '#fafafa' }} data-testid="so-checks">
                <b>Hasil pemeriksaan saat diajukan</b>
                {(ck.reasons || []).length > 0 && <ul style={{ margin: '4px 0 0 18px', padding: 0, color: '#856404' }}>{ck.reasons.map((r, i) => <li key={i}>{r}</li>)}</ul>}
                {(ck.warnings || []).length > 0 && <ul style={{ margin: '4px 0 0 18px', padding: 0, color: '#a71d2a' }}>{ck.warnings.map((r, i) => <li key={i}>Peringatan: {r}</li>)}</ul>}
                {ck.credit?.limit > 0 && <div>Kredit: limit {rupiah(ck.credit.limit)} · piutang {rupiah(ck.credit.outstanding)} · SO terbuka {rupiah(ck.credit.openOrders)} · SO ini {rupiah(ck.credit.thisOrder)} · eksposur <b>{rupiah(ck.credit.exposure)}</b></div>}
                {(ck.shortages || []).length > 0 && <div>Stok kurang: {ck.shortages.map((s) => `${s.name} (butuh ${s.qty}, tersedia ${s.available})`).join('; ')}</div>}
              </div>
            )}
            {check && (
              <div style={{ border: `1px solid ${check.block ? '#dc3545' : '#28a745'}`, background: check.block ? '#fdf1f2' : '#f1fbf3', borderRadius: '6px', padding: '8px 12px', margin: '10px 0', fontSize: '13px' }} data-testid="so-check-result">
                <b>Pratinjau pemeriksaan sekarang:</b> {check.block ? `DIBLOKIR — ${check.block}` : (check.reasons.length ? 'perlu approval' : 'lolos tanpa approval')}
                {check.reasons.length > 0 && <ul style={{ margin: '4px 0 0 18px', padding: 0 }}>{check.reasons.map((r, i) => <li key={i}>{r}</li>)}</ul>}
                {check.warnings.length > 0 && <ul style={{ margin: '4px 0 0 18px', padding: 0, color: '#a71d2a' }}>{check.warnings.map((r, i) => <li key={i}>Peringatan: {r}</li>)}</ul>}
                {check.credit?.limit > 0 && <div>Eksposur kredit {rupiah(check.credit.exposure)} dari limit {rupiah(check.credit.limit)}</div>}
              </div>
            )}
            <ApprovalPanel type="so" doc={x} role={role} onDone={async (m) => { ok(m); await reload(); }} onError={bad} />
            <div style={{ margin: '10px 0' }}>
              {['draft', 'revision', 'rejected'].includes(x.status) && <button onClick={() => doCheck(x)} style={btn('#6f42c1')} data-testid="so-check-btn">Periksa stok & kredit</button>}
              <Actions x={x} />
            </div>
            <HistoryTable history={x.history} />
          </Modal>
        );
      })()}
      {pdfOrder && <PdfPreviewModal po={pdfOrder} kind="so" templates={templates} onClose={() => setPdfOrder(null)} />}
    </div>
  );
}
