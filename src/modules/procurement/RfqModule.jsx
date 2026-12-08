import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, ItemsEditor, ReadItems, ApprovalPanel, HistoryTable, btn, inputStyle, rupiah, fmtDate,
  cell, headCell, tableStyle, itemsPayload, normRole, todayISO,
} from './procShared';

const emptyForm = () => ({ title: '', issueDate: todayISO(), deadline: '', deliveryAddress: '', paymentTerms: '', notes: '', soleSourceReason: '' });

function mergeItems(prs) {
  const map = new Map();
  prs.forEach((pr) => (pr.items || []).forEach((it) => {
    const key = it.productId || `${it.name}|${it.itemType}`;
    const cur = map.get(key);
    if (cur) cur.qty += Number(it.qty);
    else map.set(key, { productId: it.productId || '', name: it.name, itemType: it.itemType, uom: it.uom || '', qty: Number(it.qty), price: '', specification: it.specification || '' });
  }));
  return [...map.values()];
}

export default function RfqModule({ role }) {
  const r = normRole(role);
  const rfqs = useData('/rfqs');
  const prs = useData('/purchase-requisitions');
  const sups = useData('/suppliers');
  const products = useData('/products');
  const [msg, setMsg] = useState(null);
  const [showForm, setShowForm] = useState(false);
  const [editing, setEditing] = useState(null);
  const [form, setForm] = useState(emptyForm());
  const [prIds, setPrIds] = useState([]);
  const [supIds, setSupIds] = useState([]);
  const [items, setItems] = useState([]);
  const [saving, setSaving] = useState(false);
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const available = prs.data.filter((p) => p.status === 'approved' && p.sourcing !== 'ordered');
  const activeSups = sups.data.filter((s) => s.status === 'active');

  const togglePR = (id) => {
    const next = prIds.includes(id) ? prIds.filter((x) => x !== id) : [...prIds, id];
    setPrIds(next);
    setItems(mergeItems(prs.data.filter((p) => next.includes(p.id))));
  };
  const openNew = () => { setEditing(null); setForm(emptyForm()); setPrIds([]); setSupIds([]); setItems([]); setShowForm(true); setMsg(null); };
  const openEdit = (x) => {
    setEditing(x.id);
    setForm({ title: x.title, issueDate: x.issueDate, deadline: x.deadline, deliveryAddress: x.deliveryAddress || '', paymentTerms: x.paymentTerms || '', notes: x.notes || '', soleSourceReason: x.soleSourceReason || '' });
    setPrIds(x.prIds || []); setSupIds((x.invitedSuppliers || []).map((s) => s.supplierId));
    setItems((x.items || []).map((it) => ({ productId: it.productId || '', name: it.name, itemType: it.itemType, uom: it.uom || '', qty: it.qty, price: '', specification: it.specification || '' })));
    setShowForm(true); setDetail(null); setMsg(null);
  };
  const save = async () => {
    setSaving(true); setMsg(null);
    try {
      const body = { ...form, prIds, supplierIds: supIds, items: itemsPayload(items, null) };
      const saved = editing ? await api.put(`/rfqs/${editing}`, body) : await api.post('/rfqs', body);
      await Promise.all([rfqs.reload(), prs.reload()]); setShowForm(false); setDetail(saved);
      ok(`RFQ ${saved.rfqNumber} tersimpan sebagai draft.`);
    } catch (e) { err(e.message); } finally { setSaving(false); }
  };
  const reloadDetail = async (id, text) => {
    await Promise.all([rfqs.reload(), prs.reload()]);
    try { setDetail(await api.get(`/rfqs/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>📨 RFQ & Penawaran</h2>
      <p style={{ color: '#666' }}>Minta penawaran dari beberapa supplier, bandingkan harga/kualitas/lead time/termin, lalu tetapkan pemenang sebagai dasar PO.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {rfqs.error && <Notice msg={{ type: 'err', text: rfqs.error }} onClose={() => {}} />}
      {!showForm && <button onClick={openNew} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="new-rfq">+ Buat RFQ</button>}

      {showForm && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <h3 style={{ marginTop: 0 }}>{editing ? 'Ubah RFQ' : 'RFQ Baru'}</h3>
          <b>1. Pilih PR yang disetujui (cost center harus sama)</b>
          <div style={{ maxHeight: '170px', overflowY: 'auto', border: '1px solid #ddd', background: '#fff', margin: '6px 0 12px' }}>
            {available.concat(prs.data.filter((p) => prIds.includes(p.id) && !available.some((a) => a.id === p.id))).map((p) => (
              <label key={p.id} style={{ display: 'block', padding: '5px 8px', borderBottom: '1px solid #eee', fontSize: '13px' }}>
                <input type="checkbox" checked={prIds.includes(p.id)} onChange={() => togglePR(p.id)} data-testid={`pick-pr-${p.prNumber}`} /> <b>{p.prNumber}</b> · {p.costCenterCode} · {p.purpose} · {rupiah(p.estimatedTotal)}
              </label>
            ))}
            {available.length === 0 && <div style={{ padding: '8px', color: '#888' }}>Tidak ada PR yang disetujui dan belum di-PO.</div>}
          </div>
          <Grid>
            <FormField label="Judul RFQ *" basis="48%"><input value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} style={inputStyle} data-testid="rfq-title" /></FormField>
            <FormField label="Tgl terbit *" basis="15%"><input type="date" value={form.issueDate} onChange={(e) => setForm({ ...form, issueDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Tenggat penawaran *" basis="15%"><input type="date" value={form.deadline} onChange={(e) => setForm({ ...form, deadline: e.target.value })} style={inputStyle} data-testid="rfq-deadline" /></FormField>
            <FormField label="Alamat pengiriman" basis="48%"><input value={form.deliveryAddress} onChange={(e) => setForm({ ...form, deliveryAddress: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Termin pembayaran diminta" basis="48%"><input value={form.paymentTerms} onChange={(e) => setForm({ ...form, paymentTerms: e.target.value })} style={inputStyle} placeholder="mis. Net 30" /></FormField>
          </Grid>
          <b>2. Spesifikasi / item</b>
          <ItemsEditor items={items} onChange={setItems} products={products.data} withPrice={false} />
          <b style={{ display: 'block', marginTop: '12px' }}>3. Supplier yang diundang (hanya supplier aktif)</b>
          <div style={{ maxHeight: '140px', overflowY: 'auto', border: '1px solid #ddd', background: '#fff', margin: '6px 0' }}>
            {activeSups.map((s) => (
              <label key={s.id} style={{ display: 'block', padding: '4px 8px', fontSize: '13px' }}>
                <input type="checkbox" checked={supIds.includes(s.id)} onChange={() => setSupIds(supIds.includes(s.id) ? supIds.filter((x) => x !== s.id) : [...supIds, s.id])} data-testid={`pick-sup-${s.code}`} /> {s.code} — {s.name}
              </label>
            ))}
            {activeSups.length === 0 && <div style={{ padding: '8px', color: '#888' }}>Belum ada supplier aktif.</div>}
          </div>
          <FormField label="Alasan sole source (bila supplier diundang kurang dari kebijakan minimal)" basis="100%"><input value={form.soleSourceReason} onChange={(e) => setForm({ ...form, soleSourceReason: e.target.value })} style={inputStyle} /></FormField>
          <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          <div style={{ marginTop: '12px' }}>
            <button disabled={saving} onClick={save} style={btn('#007bff')} data-testid="save-rfq">{saving ? 'Menyimpan…' : 'Simpan draft'}</button>
            <button onClick={() => setShowForm(false)} style={btn('#6c757d')}>Batal</button>
          </div>
        </div>
      )}

      {rfqs.loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['No. RFQ', 'Judul', 'PR', 'Tenggat', 'Supplier', 'Penawaran', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {rfqs.data.map((x) => (
                <tr key={x.id} data-testid={`rfq-row-${x.rfqNumber}`}>
                  <td style={cell}><b>{x.rfqNumber}</b></td><td style={cell}>{x.title}</td><td style={cell}>{(x.prNumbers || []).join(', ')}</td>
                  <td style={cell}>{fmtDate(x.deadline)}</td><td style={cell}>{(x.invitedSuppliers || []).length}</td>
                  <td style={cell}>{(x.quotations || []).filter((q) => q.status === 'received').length}</td>
                  <td style={cell}><PStatus status={x.status} /></td>
                  <td style={cell}><button onClick={() => reloadDetail(x.id)} style={btn('#17a2b8')}>Rincian</button></td>
                </tr>
              ))}
              {rfqs.data.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada RFQ.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {detail && <RfqDetail x={detail} role={r} suppliers={activeSups} onClose={() => setDetail(null)} onEdit={() => openEdit(detail)} onChanged={(t) => reloadDetail(detail.id, t)} onError={err} onDeleted={async () => { await Promise.all([rfqs.reload(), prs.reload()]); setDetail(null); ok('RFQ dihapus.'); }} />}
    </div>
  );
}

function RfqDetail({ x, role, suppliers, onClose, onEdit, onChanged, onError, onDeleted }) {
  const [tab, setTab] = useState('info');
  const [busy, setBusy] = useState(false);
  const [invite, setInvite] = useState('');
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (path, body, text) => run(() => api.post(`/rfqs/${x.id}${path}`, body), text);
  const received = (x.quotations || []).filter((q) => q.status === 'received');
  const canQuote = ['issued', 'evaluating'].includes(x.status);
  const tabs = [['info', 'Ringkasan'], ['quotes', `Penawaran (${received.length})`], ['eval', 'Evaluasi & pemenang']];

  return (
    <Modal title={`RFQ ${x.rfqNumber} — ${x.title}`} onClose={onClose} width={1040}>
      <div style={{ marginBottom: '8px' }}><PStatus status={x.status} /></div>
      <TabBar tabs={tabs} value={tab} onChange={setTab} />
      {tab === 'info' && (
        <>
          <Grid>
            <KV label="PR sumber">{(x.prNumbers || []).join(', ')}</KV><KV label="Cost center">{x.costCenterCode} — {x.costCenterName}</KV>
            <KV label="Terbit">{fmtDate(x.issueDate)}</KV><KV label="Tenggat penawaran">{fmtDate(x.deadline)}</KV>
            <KV label="Alamat kirim">{x.deliveryAddress}</KV><KV label="Termin diminta">{x.paymentTerms}</KV>
            {x.soleSourceReason ? <KV label="Alasan sole source">{x.soleSourceReason}</KV> : null}
            {x.poNumber ? <KV label="PO">{x.poNumber}</KV> : null}
          </Grid>
          <ReadItems items={x.items} priceKey={null} />
          <b style={{ display: 'block', marginTop: '10px' }}>Supplier diundang</b>
          <table style={tableStyle}><tbody>
            {(x.invitedSuppliers || []).map((s) => <tr key={s.supplierId}><td style={cell}>{s.code} — {s.name}</td><td style={cell}>{s.email || s.phone || '-'}</td><td style={cell}><PStatus status={s.status} /></td></tr>)}
          </tbody></table>
          {['draft', 'issued'].includes(x.status) && (
            <div style={{ margin: '8px 0' }}>
              <select value={invite} onChange={(e) => setInvite(e.target.value)} style={{ padding: '6px', marginRight: '6px' }}>
                <option value="">— tambah supplier —</option>
                {suppliers.filter((s) => !(x.invitedSuppliers || []).some((i) => i.supplierId === s.id)).map((s) => <option key={s.id} value={s.id}>{s.code} — {s.name}</option>)}
              </select>
              <button disabled={busy || !invite} onClick={() => { post('/invite', { supplierIds: [invite] }, 'Supplier diundang.'); setInvite(''); }} style={btn('#17a2b8')}>Undang</button>
            </div>
          )}
          <div style={{ margin: '12px 0' }}>
            {x.status === 'draft' && <>
              <button onClick={onEdit} style={btn('#007bff')}>Ubah</button>
              <button disabled={busy} onClick={() => post('/issue', {}, 'RFQ diterbitkan ke supplier.')} style={btn('#28a745')} data-testid="issue-rfq">Terbitkan RFQ</button>
              <button disabled={busy} onClick={async () => { if (window.confirm('Hapus draft RFQ?')) { try { await api.del(`/rfqs/${x.id}`); await onDeleted(); } catch (e) { onError(e.message); } } }} style={btn('#dc3545')}>Hapus</button>
            </>}
            {['draft', 'issued', 'evaluating', 'awarded', 'pending_approval'].includes(x.status) && (
              <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) post('/cancel', { note: n }, 'RFQ dibatalkan.'); }} style={btn('#6c757d')}>Batalkan RFQ</button>
            )}
            {x.status === 'awarded' && <button disabled={busy} onClick={() => run(async () => { const po = await api.post(`/rfqs/${x.id}/create-po`, {}); window.alert(`PO draft ${po.poNumber} dibuat. Lanjutkan di menu Purchase Order.`); }, 'PO draft dibuat dari penawaran pemenang.')} style={btn('#17a2b8')} data-testid="rfq-create-po">Buat PO dari pemenang</button>}
          </div>
          <ApprovalPanel type="rfq" doc={x} role={role} onDone={onChanged} onError={onError} />
          <HistoryTable history={x.history} />
        </>
      )}
      {tab === 'quotes' && <QuoteTab x={x} canQuote={canQuote} busy={busy} post={post} />}
      {tab === 'eval' && <EvalTab x={x} role={role} busy={busy} post={post} received={received} canEval={canQuote} />}
    </Modal>
  );
}

function QuoteTab({ x, canQuote, busy, post }) {
  const [sid, setSid] = useState('');
  const [f, setF] = useState({ quotationNumber: '', receivedDate: todayISO(), validUntil: '', leadTimeDays: 7, paymentTermDays: 30, paymentTerms: '', taxPercent: 11, shippingCost: 0, notes: '' });
  const [prices, setPrices] = useState({});
  const load = (id) => {
    setSid(id);
    const q = (x.quotations || []).find((z) => z.supplierId === id && z.status === 'received');
    if (q) {
      setF({ quotationNumber: q.quotationNumber || '', receivedDate: q.receivedDate, validUntil: q.validUntil || '', leadTimeDays: q.leadTimeDays, paymentTermDays: q.paymentTermDays, paymentTerms: q.paymentTerms || '', taxPercent: q.taxPercent, shippingCost: q.shippingCost, notes: q.notes || '' });
      setPrices(Object.fromEntries((q.lines || []).map((l) => [l.line, l.price])));
    } else setPrices({});
  };
  const build = (declined) => ({
    supplierId: sid, ...f, leadTimeDays: Number(f.leadTimeDays), paymentTermDays: Number(f.paymentTermDays), taxPercent: Number(f.taxPercent), shippingCost: Number(f.shippingCost),
    declined, items: declined ? [] : (x.items || []).map((_, i) => ({ line: i, price: Number(prices[i] || 0) })),
  });
  return (
    <div>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['Supplier', 'No. penawaran', 'Diterima', 'Berlaku s.d.', 'Lead time', 'Termin', 'Pajak', 'Ongkir', 'Total', 'Status'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {(x.quotations || []).map((q) => (
              <tr key={q.supplierId}>
                <td style={cell}>{q.supplierName}</td><td style={cell}>{q.quotationNumber || '-'}</td><td style={cell}>{fmtDate(q.receivedDate)}</td><td style={cell}>{q.validUntil ? fmtDate(q.validUntil) : '-'}</td>
                <td style={cell}>{q.status === 'received' ? `${q.leadTimeDays} hari` : '-'}</td><td style={cell}>{q.status === 'received' ? `Net ${q.paymentTermDays}` : '-'}</td>
                <td style={cell}>{q.status === 'received' ? `${q.taxPercent}%` : '-'}</td><td style={{ ...cell, textAlign: 'right' }}>{q.status === 'received' ? rupiah(q.shippingCost) : '-'}</td>
                <td style={{ ...cell, textAlign: 'right' }}><b>{q.status === 'received' ? rupiah(q.total) : '-'}</b></td>
                <td style={cell}><PStatus status={q.status === 'received' ? 'received_q' : 'declined'} /></td>
              </tr>
            ))}
            {!(x.quotations || []).length && <tr><td colSpan={10} style={{ ...cell, color: '#888', textAlign: 'center' }}>Belum ada penawaran.</td></tr>}
          </tbody>
        </table>
      </div>
      {canQuote && (
        <div style={{ background: '#f9f9f9', padding: '12px', marginTop: '12px', borderRadius: '6px' }}>
          <b>Catat / perbarui penawaran supplier</b>
          <Grid>
            <FormField label="Supplier" basis="30%">
              <select value={sid} onChange={(e) => load(e.target.value)} style={inputStyle} data-testid="quote-supplier">
                <option value="">— pilih —</option>
                {(x.invitedSuppliers || []).map((s) => <option key={s.supplierId} value={s.supplierId}>{s.name}</option>)}
              </select>
            </FormField>
            <FormField label="No. penawaran" basis="18%"><input value={f.quotationNumber} onChange={(e) => setF({ ...f, quotationNumber: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Tgl diterima" basis="15%"><input type="date" value={f.receivedDate} onChange={(e) => setF({ ...f, receivedDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Berlaku s.d." basis="15%"><input type="date" value={f.validUntil} onChange={(e) => setF({ ...f, validUntil: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Lead time (hari)" basis="12%"><input type="number" min="0" value={f.leadTimeDays} onChange={(e) => setF({ ...f, leadTimeDays: e.target.value })} style={inputStyle} data-testid="quote-lead" /></FormField>
            <FormField label="Termin (hari)" basis="12%"><input type="number" min="0" value={f.paymentTermDays} onChange={(e) => setF({ ...f, paymentTermDays: e.target.value })} style={inputStyle} data-testid="quote-term" /></FormField>
            <FormField label="Pajak (%)" basis="10%"><input type="number" min="0" value={f.taxPercent} onChange={(e) => setF({ ...f, taxPercent: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Ongkos kirim" basis="15%"><input type="number" min="0" value={f.shippingCost} onChange={(e) => setF({ ...f, shippingCost: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Syarat pembayaran (teks)" basis="30%"><input value={f.paymentTerms} onChange={(e) => setF({ ...f, paymentTerms: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>Item</th><th style={headCell}>Qty</th><th style={headCell}>Harga satuan penawaran</th></tr></thead>
            <tbody>
              {(x.items || []).map((it, i) => (
                <tr key={i}><td style={cell}>{it.name}</td><td style={cell}>{it.qty} {it.uom}</td>
                  <td style={cell}><input type="number" min="0" value={prices[i] ?? ''} onChange={(e) => setPrices({ ...prices, [i]: e.target.value })} style={{ ...inputStyle, width: '160px' }} data-testid={`quote-price-${i}`} /></td></tr>
              ))}
            </tbody>
          </table>
          <div style={{ marginTop: '10px' }}>
            <button disabled={busy || !sid} onClick={() => post('/quotations', build(false), 'Penawaran dicatat.')} style={btn('#28a745')} data-testid="save-quote">Simpan penawaran</button>
            <button disabled={busy || !sid} onClick={() => post('/quotations', build(true), 'Supplier dicatat menolak.')} style={btn('#6c757d')}>Supplier menolak</button>
          </div>
        </div>
      )}
    </div>
  );
}

function EvalTab({ x, role, busy, post, received, canEval }) {
  const ev = x.evaluation;
  const [quality, setQuality] = useState({});
  const [notes, setNotes] = useState('');
  const [winner, setWinner] = useState('');
  const [just, setJust] = useState('');
  const rows = ev?.rows || [];
  const q = (id, def) => (quality[id] !== undefined ? quality[id] : def);
  return (
    <div>
      {canEval && received.length > 0 && (
        <div style={{ background: '#f9f9f9', padding: '12px', borderRadius: '6px', marginBottom: '12px' }}>
          <b>Skor kualitas (1-5) per supplier — default dari evaluasi terakhir supplier, atau 3</b>
          <Grid>
            {received.map((r) => (
              <FormField key={r.supplierId} label={r.supplierName} basis="22%">
                <input type="number" min="1" max="5" step="0.5" value={q(r.supplierId, rows.find((z) => z.supplierId === r.supplierId)?.qualityScore ?? 3)} onChange={(e) => setQuality({ ...quality, [r.supplierId]: Number(e.target.value) })} style={inputStyle} data-testid={`quality-${r.supplierName}`} />
              </FormField>
            ))}
            <FormField label="Catatan evaluasi" basis="100%"><input value={notes} onChange={(e) => setNotes(e.target.value)} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => post('/evaluate', { qualityScores: quality, notes }, 'Evaluasi komersial dihitung.')} style={btn('#007bff')} data-testid="run-eval">Hitung / perbarui evaluasi</button>
        </div>
      )}
      {rows.length > 0 && (
        <>
          <div style={{ fontSize: '12px', color: '#555', marginBottom: '4px' }}>
            Bobot: harga {ev.weights.price} · kualitas {ev.weights.quality} · lead time {ev.weights.leadTime} · termin {ev.weights.terms}. Dievaluasi oleh {ev.evaluatedBy}.
          </div>
          <div style={{ overflowX: 'auto' }}>
            <table style={tableStyle}>
              <thead><tr>{['#', 'Supplier', 'Total', 'Lead time', 'Termin', 'Skor harga', 'Skor kualitas', 'Skor lead time', 'Skor termin', 'Skor total', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.supplierId} style={{ background: r.supplierId === x.awardedSupplierId ? '#e7f7ea' : undefined }} data-testid={`eval-row-${r.name}`}>
                    <td style={cell}>{r.rank}</td>
                    <td style={cell}>{r.name} {r.lowestPrice && <span title="Harga terendah">💲</span>} {r.supplierId === ev.recommendedSupplierId && <span title="Rekomendasi sistem">⭐</span>}</td>
                    <td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.total)}</td><td style={cell}>{r.leadTimeDays} hari</td><td style={cell}>Net {r.paymentTermDays}</td>
                    <td style={cell}>{r.scores.price}</td><td style={cell}>{r.scores.quality}</td><td style={cell}>{r.scores.leadTime}</td><td style={cell}>{r.scores.terms}</td>
                    <td style={cell}><b>{r.totalScore}</b></td>
                    <td style={cell}>{x.status === 'evaluating' && <input type="radio" name="winner" checked={winner === r.supplierId} onChange={() => setWinner(r.supplierId)} data-testid={`winner-${r.name}`} />}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {x.status === 'evaluating' && (
            <div style={{ marginTop: '10px' }}>
              <FormField label="Justifikasi (wajib bila pemenang bukan termurah / skor tertinggi)" basis="100%"><input value={just} onChange={(e) => setJust(e.target.value)} style={inputStyle} data-testid="award-just" /></FormField>
              <button disabled={busy || !winner} onClick={() => post('/award', { supplierId: winner, justification: just }, 'Pemenang ditetapkan.')} style={{ ...btn('#28a745'), marginTop: '8px' }} data-testid="award-btn">Tetapkan pemenang</button>
              <span style={{ fontSize: '12px', color: '#777' }}> Nilai ≥ ambang kebijakan atau bukan termurah akan memerlukan approval.</span>
            </div>
          )}
        </>
      )}
      {x.awardedSupplierName && <p>🏆 Pemenang: <b>{x.awardedSupplierName}</b> ({rupiah(x.awardedTotal)}){x.awardJustification ? ` — ${x.awardJustification}` : ''}</p>}
      {rows.length === 0 && <p style={{ color: '#888' }}>Belum ada hasil evaluasi.</p>}
      {x.status === 'pending_approval' && <p style={{ color: '#856404' }}>Penetapan pemenang menunggu approval — lihat tab Ringkasan.</p>}
    </div>
  );
}
