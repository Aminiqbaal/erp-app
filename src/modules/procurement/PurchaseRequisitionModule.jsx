import React, { useState } from 'react';
import { api } from '../../api';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, ItemsEditor, ReadItems, BudgetBox, ApprovalPanel, HistoryTable,
  btn, inputStyle, rupiah, fmtDate, cell, headCell, tableStyle, blankItem, itemsPayload, sumLines, myUid, todayISO, normRole, hasMenu, yearOf,
} from './procShared';

const emptyForm = () => ({ costCenterId: '', department: '', requiredDate: '', priority: 'normal', category: '', purpose: '', notes: '' });

export default function PurchaseRequisitionModule({ role, menus }) {
  const r = normRole(role);
  const prs = useData('/purchase-requisitions');
  const ccs = useData('/cost-centers');
  const products = useData('/products');
  const sups = useData('/suppliers', hasMenu(menus, 'purchase-orders'));

  const [msg, setMsg] = useState(null);
  const [showForm, setShowForm] = useState(false);
  const [editingId, setEditingId] = useState(null);
  const [form, setForm] = useState(emptyForm());
  const [items, setItems] = useState([blankItem()]);
  const [saving, setSaving] = useState(false);
  const [detail, setDetail] = useState(null);
  const [filter, setFilter] = useState('');
  const [search, setSearch] = useState('');

  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const uid = myUid();
  const activeCCs = ccs.data.filter((c) => c.active !== false);

  const openNew = () => { setEditingId(null); setForm(emptyForm()); setItems([blankItem()]); setShowForm(true); setMsg(null); };
  const openEdit = (pr) => {
    setEditingId(pr.id);
    setForm({ costCenterId: pr.costCenterId, department: pr.department || '', requiredDate: pr.requiredDate, priority: pr.priority, category: pr.category || '', purpose: pr.purpose, notes: pr.notes || '' });
    setItems((pr.items || []).map((it) => ({ productId: it.productId || '', name: it.name, itemType: it.itemType, uom: it.uom || '', qty: it.qty, price: it.estimatedPrice, specification: it.specification || '' })));
    setShowForm(true); setDetail(null); setMsg(null);
  };

  const save = async () => {
    setSaving(true); setMsg(null);
    try {
      const body = { ...form, items: itemsPayload(items, 'estimatedPrice') };
      const saved = editingId ? await api.put(`/purchase-requisitions/${editingId}`, body) : await api.post('/purchase-requisitions', body);
      await prs.reload(); setShowForm(false); setDetail(saved);
      ok(`PR ${saved.prNumber} tersimpan sebagai draft. Ajukan untuk approval dari rincian PR.`);
    } catch (e) { err(e.message); } finally { setSaving(false); }
  };

  const refreshDetail = async (id, text) => {
    await prs.reload();
    try { setDetail(await api.get(`/purchase-requisitions/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };

  const rows = prs.data.filter((p) => (!filter || p.status === filter) && (!search || `${p.prNumber} ${p.purpose} ${p.createdByName}`.toLowerCase().includes(search.toLowerCase())));
  const total = sumLines(items.map((i) => ({ ...i, price: i.price })), 'price');

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>📝 Purchase Requisition</h2>
      <p style={{ color: '#666' }}>Catat kebutuhan pembelian, ajukan ke approver, lalu teruskan ke procurement (RFQ / PO).</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {prs.error && <Notice msg={{ type: 'err', text: prs.error }} onClose={() => {}} />}

      {!showForm && (
        <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', marginBottom: '10px' }}>
          <button onClick={openNew} style={btn('#28a745')} data-testid="new-pr">+ Buat PR</button>
          <select value={filter} onChange={(e) => setFilter(e.target.value)} style={{ padding: '6px' }} data-testid="pr-filter">
            <option value="">Semua status</option>
            {['draft', 'pending_approval', 'approved', 'revision', 'rejected', 'cancelled'].map((s) => <option key={s} value={s}>{s}</option>)}
          </select>
          <input placeholder="Cari no. PR / alasan / pemohon" value={search} onChange={(e) => setSearch(e.target.value)} style={{ padding: '6px', minWidth: '240px' }} />
        </div>
      )}

      {showForm && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <h3 style={{ marginTop: 0 }}>{editingId ? 'Ubah PR' : 'PR Baru'}</h3>
          <Grid>
            <FormField label="Cost center *">
              <select value={form.costCenterId} onChange={(e) => setForm({ ...form, costCenterId: e.target.value })} style={inputStyle} data-testid="pr-cc">
                <option value="">— pilih —</option>
                {activeCCs.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}
              </select>
            </FormField>
            <FormField label="Tanggal dibutuhkan *"><input type="date" value={form.requiredDate} min={todayISO()} onChange={(e) => setForm({ ...form, requiredDate: e.target.value })} style={inputStyle} data-testid="pr-date" /></FormField>
            <FormField label="Prioritas">
              <select value={form.priority} onChange={(e) => setForm({ ...form, priority: e.target.value })} style={inputStyle}>
                <option value="normal">Normal</option><option value="urgent">Urgent</option>
              </select>
            </FormField>
            <FormField label="Departemen"><input value={form.department} onChange={(e) => setForm({ ...form, department: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Kategori"><input value={form.category} onChange={(e) => setForm({ ...form, category: e.target.value })} style={inputStyle} placeholder="mis. ATK, IT, Bahan baku" /></FormField>
            <FormField label="Alasan bisnis *" basis="100%"><textarea rows={2} value={form.purpose} onChange={(e) => setForm({ ...form, purpose: e.target.value })} style={inputStyle} data-testid="pr-purpose" /></FormField>
          </Grid>
          <ItemsEditor items={items} onChange={setItems} products={products.data} priceLabel="Estimasi harga" />
          <div style={{ textAlign: 'right', fontWeight: 'bold', margin: '8px 0' }}>Estimasi total: {rupiah(total)}</div>
          <BudgetBox costCenterId={form.costCenterId} year={yearOf(todayISO())} amount={total} excludePr={editingId || ''} />
          <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          <div style={{ marginTop: '12px' }}>
            <button disabled={saving} onClick={save} style={btn('#007bff')} data-testid="save-pr">{saving ? 'Menyimpan…' : 'Simpan draft'}</button>
            <button onClick={() => setShowForm(false)} style={btn('#6c757d')}>Batal</button>
          </div>
        </div>
      )}

      {prs.loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['No. PR', 'Tgl', 'Pemohon', 'Cost center', 'Alasan', 'Dibutuhkan', 'Estimasi', 'Status', 'Tindak lanjut', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {rows.map((p) => (
                <tr key={p.id} data-testid={`pr-row-${p.prNumber}`}>
                  <td style={cell}><b>{p.prNumber}</b> {p.priority === 'urgent' && <PStatus status="urgent" />}</td>
                  <td style={cell}>{fmtDate(p.requestDate)}</td><td style={cell}>{p.createdByName}</td>
                  <td style={cell}>{p.costCenterCode}</td><td style={cell}>{p.purpose}</td><td style={cell}>{fmtDate(p.requiredDate)}</td>
                  <td style={{ ...cell, textAlign: 'right' }}>{rupiah(p.estimatedTotal)}</td>
                  <td style={cell}><PStatus status={p.status} /></td>
                  <td style={cell}>{p.status === 'approved' ? <PStatus status={p.sourcing || 'open'} /> : '-'}</td>
                  <td style={cell}><button onClick={() => refreshDetail(p.id)} style={btn('#17a2b8')}>Rincian</button></td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td colSpan={10} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada PR.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {detail && (
        <PRDetail
          pr={detail} role={r} uid={uid} menus={menus} suppliers={sups.data}
          onClose={() => setDetail(null)} onEdit={() => openEdit(detail)}
          onChanged={(text) => refreshDetail(detail.id, text)} onError={err}
          onDeleted={async () => { await prs.reload(); setDetail(null); ok('PR dihapus.'); }}
        />
      )}
    </div>
  );
}

function PRDetail({ pr, role, uid, menus, suppliers, onClose, onEdit, onChanged, onError, onDeleted }) {
  const [exception, setException] = useState('');
  const [budget, setBudget] = useState(null);
  const [busy, setBusy] = useState(false);
  const [supplierId, setSupplierId] = useState('');
  const mine = pr.createdBy === uid || role === 'admin' || role === 'super_admin';
  const editable = pr.status === 'draft' || pr.status === 'revision';
  const needException = budget && !budget.enough && budget.mode === 'exception';
  const blocked = budget && !budget.enough && budget.mode === 'block';

  const run = async (fn, text) => {
    setBusy(true);
    try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  const submit = () => run(() => api.post(`/purchase-requisitions/${pr.id}/submit`, { exceptionReason: exception }), 'PR diajukan untuk approval.');
  const cancel = () => {
    const note = window.prompt('Alasan pembatalan (wajib):', '');
    if (note && note.trim()) run(() => api.post(`/purchase-requisitions/${pr.id}/cancel`, { note }), 'PR dibatalkan.');
  };
  const del = async () => {
    if (!window.confirm('Hapus draft PR ini?')) return;
    try { await api.del(`/purchase-requisitions/${pr.id}`); await onDeleted(); } catch (e) { onError(e.message); }
  };
  const makePO = () => run(async () => {
    const po = await api.post(`/purchase-requisitions/${pr.id}/create-po`, { supplierId });
    window.alert(`PO draft ${po.poNumber} dibuat. Lanjutkan di menu Purchase Order.`);
  }, 'PO draft berhasil dibuat dari PR.');

  return (
    <Modal title={`PR ${pr.prNumber}`} onClose={onClose}>
      <Grid>
        <KV label="Status"><PStatus status={pr.status} /></KV>
        <KV label="Tindak lanjut procurement">{pr.status === 'approved' ? <PStatus status={pr.sourcing || 'open'} /> : '-'}</KV>
        <KV label="Pemohon">{pr.createdByName}</KV><KV label="Departemen">{pr.department}</KV>
        <KV label="Cost center">{pr.costCenterCode} — {pr.costCenterName}</KV><KV label="Kategori">{pr.category}</KV>
        <KV label="Tgl dibutuhkan">{fmtDate(pr.requiredDate)}</KV><KV label="Prioritas"><PStatus status={pr.priority} /></KV>
        <KV label="Estimasi total"><b>{rupiah(pr.estimatedTotal)}</b></KV>
      </Grid>
      <KV label="Alasan bisnis">{pr.purpose}</KV>
      {pr.notes ? <KV label="Catatan">{pr.notes}</KV> : null}
      <ReadItems items={pr.items} priceKey="estimatedPrice" extra={[{ label: 'Stok saat diajukan', render: (it) => (it.stockAtRequest === undefined ? '-' : (<span style={{ color: it.stockCoversRequest ? '#a67c00' : '#333' }}>{it.stockAtRequest}{it.stockCoversRequest ? ' (stok cukup)' : ''}</span>)) }]} />
      {pr.items?.some((i) => i.stockCoversRequest) && <div style={{ color: '#856404', fontSize: '12px', marginTop: '4px' }}>⚠ Sebagian item sudah tersedia di stok — pertimbangkan pemenuhan dari gudang.</div>}

      {pr.budgetCheck && !editable && (
        <div style={{ fontSize: '12px', margin: '8px 0', color: pr.budgetCheck.enough ? '#155724' : '#a71d2a' }}>
          Cek anggaran saat diajukan: tersedia {rupiah(pr.budgetCheck.available)} dari {rupiah(pr.budgetCheck.budget)}.
          {pr.budgetCheck.warning ? ` ${pr.budgetCheck.warning}.` : ''}{pr.budgetCheck.exceptionReason ? ` Pengecualian: “${pr.budgetCheck.exceptionReason}”` : ''}
        </div>
      )}

      {editable && mine && (
        <div style={{ margin: '12px 0', padding: '10px', background: '#f3f8ff', borderRadius: '6px' }}>
          <BudgetBox costCenterId={pr.costCenterId} year={pr.budgetYear} amount={pr.estimatedTotal} excludePr={pr.id} onResult={setBudget} />
          {needException && (
            <FormField label="Alasan pengecualian anggaran * (akan menambah approval Admin)" basis="100%">
              <input value={exception} onChange={(e) => setException(e.target.value)} style={inputStyle} data-testid="exception-reason" />
            </FormField>
          )}
          <button disabled={busy || blocked || (needException && !exception.trim())} onClick={submit} style={btn('#28a745')} data-testid="submit-pr">Ajukan untuk approval</button>
          <button onClick={onEdit} style={btn('#007bff')}>Ubah</button>
          {pr.status === 'draft' && <button onClick={del} style={btn('#dc3545')}>Hapus</button>}
          {pr.status === 'revision' && <span style={{ color: '#a71d2a', fontSize: '12px' }}> Diminta revisi — perbaiki lalu ajukan ulang.</span>}
        </div>
      )}

      <ApprovalPanel type="pr" doc={pr} role={role} onDone={onChanged} onError={onError} />

      {pr.status === 'approved' && pr.sourcing === 'open' && hasMenu(menus, 'purchase-orders') && (
        <div style={{ margin: '12px 0', padding: '10px', background: '#f6fff6', borderRadius: '6px' }}>
          <b>Tindak lanjut procurement</b>
          <div style={{ fontSize: '12px', color: '#555', margin: '4px 0' }}>Untuk penawaran banyak supplier gunakan menu RFQ & Penawaran. Untuk pembelian langsung, pilih supplier aktif:</div>
          <select value={supplierId} onChange={(e) => setSupplierId(e.target.value)} style={{ padding: '6px', marginRight: '8px' }} data-testid="po-supplier">
            <option value="">— pilih supplier aktif —</option>
            {suppliers.filter((s) => s.status === 'active').map((s) => <option key={s.id} value={s.id}>{s.code} — {s.name}</option>)}
          </select>
          <button disabled={busy || !supplierId} onClick={makePO} style={btn('#17a2b8')} data-testid="make-po">Buat PO dari PR</button>
        </div>
      )}
      {mine && ['draft', 'revision', 'pending_approval', 'approved'].includes(pr.status) && pr.sourcing !== 'ordered' && pr.sourcing !== 'in_rfq' && (
        <button disabled={busy} onClick={cancel} style={btn('#6c757d')}>Batalkan PR</button>
      )}
      <HistoryTable history={pr.history} />
    </Modal>
  );
}
