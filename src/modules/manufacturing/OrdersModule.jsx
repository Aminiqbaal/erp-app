import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import { useInvRef, parseList } from '../inventory/invShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, todayISO, normRole, myUid,
} from '../procurement/procShared';

const APPROVER = ['manager', 'admin', 'super_admin'];
const num = (v) => (v === '' || v === null || v === undefined ? 0 : Number(v));
const fmtQty = (v) => Number(v || 0).toLocaleString('id-ID', { maximumFractionDigits: 4 });
const rp = (v) => `Rp ${Number(v || 0).toLocaleString('id-ID', { maximumFractionDigits: 0 })}`;
const PRIO = { urgent: 'Urgent', high: 'Tinggi', normal: 'Normal', low: 'Rendah' };
const SCRAP = { material_defect: 'Cacat material', machine: 'Mesin', operator: 'Operator', process: 'Proses', other: 'Lainnya', qc_reject: 'Ditolak QC' };
const QC_LABEL = { none: '-', pending: 'Menunggu QC', passed: 'Lulus QC', accepted_conditional: 'Diterima bersyarat', scrapped: 'Di-scrap QC', rework: 'Rework' };

export default function OrdersModule({ role }) {
  const orders = useData('/production-orders');
  const ref = useInvRef();
  const boms = useData('/boms');
  const wcs = useData('/work-centers');
  const [msg, setMsg] = useState(null);
  const [detail, setDetail] = useState(null);
  const [form, setForm] = useState(null);
  const [statusF, setStatusF] = useState('');
  const r = normRole(role);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const makeable = ref.products.filter((p) => boms.data.some((b) => b.productId === p.id && b.status === 'approved'));
  const open = async (id) => { try { setDetail(await api.get(`/production-orders/${id}`)); } catch (e) { err(e.message); } };
  const changed = async (doc, text) => {
    await orders.reload();
    setDetail(doc ? await api.get(`/production-orders/${doc.id}`).catch(() => doc) : null);
    if (text) ok(text);
  };
  const shown = orders.data.filter((o) => !statusF || o.status === statusF);

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🏭 Work Order &amp; Production Order</h2>
      <p style={{ color: '#666' }}>
        Perintah produksi yang dapat dieksekusi dan dilacak: produk, jumlah target, BOM, dan jadwal. Cek kesiapan material &amp; kapasitas → persetujuan → rilis → operator mengambil material
        dan mencatat hasil, waktu proses, serta scrap → QC bila diwajibkan → order ditutup.
      </p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {orders.error && <Notice msg={{ type: 'err', text: orders.error }} onClose={() => {}} />}
      <div style={{ display: 'flex', gap: '8px', marginBottom: '10px' }}>
        <button onClick={() => setForm({})} style={btn('#28a745')} data-testid="po-new">+ Production order baru</button>
        <select value={statusF} onChange={(e) => setStatusF(e.target.value)} style={{ padding: '6px' }} data-testid="po-filter">
          <option value="">Semua status</option>
          {['draft', 'pending_approval', 'approved', 'released', 'in_progress', 'completed', 'rejected', 'revision', 'cancelled'].map((s) => <option key={s} value={s}>{s}</option>)}
        </select>
      </div>
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Produk', 'Target', 'Hasil baik', 'Scrap', 'Jadwal', 'Tenggat', 'Prioritas', 'Asal', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {shown.map((o) => (
            <tr key={o.id} data-testid={`po-row-${o.orderNumber}`}>
              <td style={cell}><b>{o.orderNumber}</b></td><td style={cell}>{o.productName}</td><td style={cell}>{o.qty} {o.uom}</td>
              <td style={cell}>{o.goodQty}{o.pendingQcQty > 0 ? ` (+${o.pendingQcQty} QC)` : ''}</td><td style={cell}>{o.scrapQty}</td>
              <td style={cell}>{fmtDate(o.plannedStart)} – {fmtDate(o.plannedEnd)}</td><td style={cell}>{fmtDate(o.dueDate)}</td><td style={cell}>{PRIO[o.priority]}</td>
              <td style={cell}>{o.planNumber || o.mrpRunNumber || 'Manual'}</td><td style={cell}><PStatus status={o.status} /></td>
              <td style={cell}><button onClick={() => open(o.id)} style={btn('#17a2b8')} data-testid={`po-open-${o.orderNumber}`}>Rincian</button></td>
            </tr>
          ))}
          {shown.length === 0 && <tr><td colSpan={11} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada production order.</td></tr>}
        </tbody>
      </table>
      {form && (
        <OrderForm
          order={form.order} products={makeable} whs={ref.whs} wcs={wcs.data.filter((w) => w.active !== false)} onClose={() => setForm(null)} onError={err}
          onSaved={async (doc) => { setForm(null); await orders.reload(); setDetail(doc); ok(`Production order ${doc.orderNumber} tersimpan sebagai draft.`); }}
        />
      )}
      {detail && <OrderDetail order={detail} role={r} ref_={ref} onClose={() => setDetail(null)} onChanged={changed} onError={err} onEdit={() => { setForm({ order: detail }); setDetail(null); }} />}
    </div>
  );
}

function OrderForm({ order, products, whs, wcs, onClose, onSaved, onError }) {
  const [f, setF] = useState({
    productId: order?.productId || '', qty: order?.qty || 1, dueDate: order?.dueDate || todayISO(), plannedStart: order?.plannedStart || todayISO(), priority: order?.priority || 'normal',
    warehouseId: order?.warehouseId || '', workCenterId: order?.workCenterId || '', minutesPerUnit: order?.minutesPerUnit || 0, setupMinutes: order?.setupMinutes || 0, notes: order?.notes || '',
  });
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    try {
      const body = { ...f, qty: num(f.qty), minutesPerUnit: num(f.minutesPerUnit), setupMinutes: num(f.setupMinutes) };
      const doc = order ? await api.put(`/production-orders/${order.id}`, body) : await api.post('/production-orders', body);
      await onSaved(doc);
    } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  return (
    <Modal title={order ? `Ubah ${order.orderNumber}` : 'Production order baru'} onClose={onClose} width={980}>
      <Grid>
        <FormField label="Produk (ber-BOM aktif) *" basis="32%"><select value={f.productId} disabled={!!order} onChange={(e) => setF({ ...f, productId: e.target.value })} style={inputStyle} data-testid="of-product"><option value="">— pilih —</option>{products.map((p) => <option key={p.id} value={p.id}>{p.name}{p.sku ? ` (${p.sku})` : ''}</option>)}</select></FormField>
        <FormField label="Jumlah target *" basis="12%"><input type="number" min="1" value={f.qty} onChange={(e) => setF({ ...f, qty: e.target.value })} style={inputStyle} data-testid="of-qty" /></FormField>
        <FormField label="Mulai *" basis="14%"><input type="date" min={todayISO()} value={f.plannedStart} onChange={(e) => setF({ ...f, plannedStart: e.target.value })} style={inputStyle} data-testid="of-start" /></FormField>
        <FormField label="Tenggat *" basis="14%"><input type="date" value={f.dueDate} onChange={(e) => setF({ ...f, dueDate: e.target.value })} style={inputStyle} data-testid="of-due" /></FormField>
        <FormField label="Prioritas" basis="14%"><select value={f.priority} onChange={(e) => setF({ ...f, priority: e.target.value })} style={inputStyle}>{Object.entries(PRIO).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
      </Grid>
      <Grid>
        <FormField label="Gudang (material & hasil)" basis="26%"><select value={f.warehouseId} onChange={(e) => setF({ ...f, warehouseId: e.target.value })} style={inputStyle} data-testid="of-wh"><option value="">— pilih —</option>{whs.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></FormField>
        <FormField label="Work center" basis="26%"><select value={f.workCenterId} onChange={(e) => setF({ ...f, workCenterId: e.target.value })} style={inputStyle} data-testid="of-wc"><option value="">— tanpa —</option>{wcs.map((w) => <option key={w.id} value={w.id}>{w.code} — {w.name}</option>)}</select></FormField>
        <FormField label="Menit/unit" basis="12%"><input type="number" min="0" step="any" value={f.minutesPerUnit} onChange={(e) => setF({ ...f, minutesPerUnit: e.target.value })} style={inputStyle} data-testid="of-mpu" /></FormField>
        <FormField label="Setup (menit)" basis="12%"><input type="number" min="0" step="any" value={f.setupMinutes} onChange={(e) => setF({ ...f, setupMinutes: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <FormField label="Catatan" basis="100%"><input value={f.notes} maxLength={500} onChange={(e) => setF({ ...f, notes: e.target.value })} style={inputStyle} /></FormField>
      <p style={{ fontSize: '12px', color: '#777' }}>Material dihitung otomatis dari BOM yang berlaku; jadwal dialokasikan pada kapasitas work center bila waktu proses diisi.</p>
      <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="of-save">{busy ? 'Menyimpan…' : 'Simpan draft'}</button>
    </Modal>
  );
}

function OrderDetail({ order: o, role, ref_, onClose, onChanged, onError, onEdit }) {
  const [tab, setTab] = useState('materials');
  const [panel, setPanel] = useState(null); // issue | return | output | close
  const [busy, setBusy] = useState(false);
  const [rd, setRd] = useState(null);
  const canDecide = APPROVER.includes(role) && (o.createdBy !== myUid() || role === 'super_admin');
  const run = async (fn, text) => { setBusy(true); try { const d = await fn(); setPanel(null); await onChanged(d, text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (path, body, text) => run(() => api.post(`/production-orders/${o.id}${path}`, body), text);
  const askNote = (label) => { const n = window.prompt(label); return n && n.trim() ? n.trim() : null; };
  const readiness = async () => { try { setRd(await api.get(`/production-orders/${o.id}/readiness`)); } catch (e) { onError(e.message); } };
  const mats = o.materials || [];
  const running = ['released', 'in_progress'].includes(o.status);
  const issuedAny = mats.some((m) => m.issuedQty > 0);

  return (
    <Modal title={`${o.orderNumber} — ${o.productName}`} onClose={onClose} width={1200}>
      <Grid>
        <KV label="Status"><PStatus status={o.status} /></KV>
        <KV label="Target">{o.qty} {o.uom}</KV>
        <KV label="Hasil baik">{o.goodQty}{o.pendingQcQty > 0 ? ` (+${o.pendingQcQty} menunggu QC)` : ''}</KV>
        <KV label="Scrap / Rework">{o.scrapQty} / {o.reworkQty}</KV>
        <KV label="BOM">{o.bomNumber} {o.bomVersion}</KV>
        <KV label="Jadwal">{fmtDate(o.plannedStart)} – {fmtDate(o.plannedEnd)}</KV>
        <KV label="Tenggat">{fmtDate(o.dueDate)}</KV>
        <KV label="Work center">{o.workCenterCode ? `${o.workCenterCode} — ${o.workCenterName}` : '-'}</KV>
        <KV label="Gudang">{o.warehouseName || '-'}</KV>
        <KV label="Biaya material">{rp(o.materialCost)}</KV>
        <KV label="Nilai barang jadi">{rp(o.fgValue)}</KV>
        <KV label="Waktu proses">{fmtQty(o.processMinutes)} menit</KV>
      </Grid>
      {o.decisionNote && <p style={{ color: '#856404', margin: '4px 0' }}><b>Catatan keputusan:</b> {o.decisionNote}</p>}
      {o.closeNote && <p style={{ margin: '4px 0' }}><b>Catatan penutupan:</b> {o.closeNote}{o.shortClosed ? ' (short-close)' : ''}</p>}

      <TabBar tabs={[['materials', 'Material'], ['reports', `Hasil produksi (${(o.reports || []).length})`], ['issues', 'Riwayat material'], ['schedule', 'Jadwal']]} value={tab} onChange={setTab} />

      {tab === 'materials' && (
        <table style={tableStyle}>
          <thead><tr>{['Material', 'Rencana', 'Diambil', 'Dikembalikan', 'Terpakai', 'Nilai'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>{mats.map((m) => (
            <tr key={m.productId}><td style={cell}>{m.name}<div style={{ fontSize: '11px', color: '#888' }}>{m.sku}</div></td><td style={cell}>{m.planQty} {m.uom}</td><td style={cell}>{m.issuedQty}</td><td style={cell}>{m.returnedQty}</td><td style={cell}>{m.issuedQty - m.returnedQty}</td><td style={cell}>{rp(m.issuedValue)}</td></tr>
          ))}</tbody>
        </table>
      )}
      {tab === 'reports' && (
        <table style={tableStyle}>
          <thead><tr>{['#', 'Tanggal', 'Baik', 'Scrap', 'Rework', 'Menit', 'Alasan scrap', 'Batch', 'QC', 'Nilai', 'Oleh'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>{(o.reports || []).map((rep) => (
            <tr key={rep.no}><td style={cell}>{rep.no}</td><td style={cell}>{fmtDate(rep.workDate)}</td><td style={cell}>{rep.goodQty}</td><td style={cell}>{rep.scrapQty}</td><td style={cell}>{rep.reworkQty}</td><td style={cell}>{fmtQty(rep.minutes)}</td><td style={cell}>{SCRAP[rep.scrapReason] || '-'}</td><td style={cell}>{rep.lotNo || '-'}</td>
              <td style={cell}>{QC_LABEL[rep.qc]}{rep.inspectionNumber ? ` · ${rep.inspectionNumber}` : ''}</td><td style={cell}>{rp(rep.value)}</td><td style={cell}>{rep.byName}</td></tr>
          ))}
          {(o.reports || []).length === 0 && <tr><td colSpan={11} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada laporan hasil.</td></tr>}</tbody>
        </table>
      )}
      {tab === 'issues' && (
        <table style={tableStyle}>
          <thead><tr>{['Waktu', 'Jenis', 'Nilai', 'Oleh', 'Rincian'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>{(o.issueLog || []).map((e, i) => (
            <tr key={i}><td style={cell}>{new Date(e.at).toLocaleString('id-ID')}</td><td style={cell}>{e.return ? 'Pengembalian' : 'Pengambilan'}</td><td style={cell}>{rp(e.value)}</td><td style={cell}>{e.byName}</td>
              <td style={{ ...cell, fontSize: '12px' }}>{(e.lines || []).map((l) => `${l.name} ×${l.qty}${l.lotNo ? ` (${l.lotNo})` : ''}`).join('; ') || e.note || '-'}</td></tr>
          ))}</tbody>
        </table>
      )}
      {tab === 'schedule' && (
        <table style={tableStyle}>
          <thead><tr>{['Tanggal', 'Menit dialokasikan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>{(o.schedule || []).map((a) => <tr key={a.date}><td style={cell}>{fmtDate(a.date)}</td><td style={cell}>{fmtQty(a.minutes)}</td></tr>)}
            {(o.schedule || []).length === 0 && <tr><td colSpan={2} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada alokasi kapasitas.</td></tr>}</tbody>
        </table>
      )}

      {rd && (
        <div data-testid="po-readiness" style={{ background: rd.ready ? '#f1fbf3' : '#fff7f0', padding: '10px 12px', borderRadius: '6px', margin: '10px 0' }}>
          <b>{rd.ready ? '✅ Order siap dirilis' : '⚠ Order belum siap'}</b>
          <ul style={{ margin: '6px 0', fontSize: '13px' }}>{(rd.problems || []).map((p, i) => <li key={i}>{p}</li>)}</ul>
          <table style={tableStyle}>
            <thead><tr>{['Material', 'Dibutuhkan', 'Tersedia di gudang', 'Kekurangan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{(rd.materials || []).map((m) => <tr key={m.productId}><td style={cell}>{m.name}</td><td style={cell}>{m.needed} {m.uom}</td><td style={cell}>{m.available}</td><td style={{ ...cell, color: m.shortage > 0 ? '#a71d2a' : '#155724' }}>{m.shortage > 0 ? m.shortage : 'cukup'}</td></tr>)}</tbody>
          </table>
        </div>
      )}

      <div style={{ margin: '14px 0' }}>
        {['draft', 'revision'].includes(o.status) && <button disabled={busy} onClick={onEdit} style={btn('#007bff')} data-testid="po-edit">Ubah</button>}
        {['draft', 'revision'].includes(o.status) && <button disabled={busy} onClick={() => post('/submit', {}, 'Order diajukan.')} style={btn('#28a745')} data-testid="po-submit">Ajukan</button>}
        {o.status === 'pending_approval' && canDecide && (
          <>
            <button disabled={busy} onClick={() => post('/approve', { note: window.prompt('Catatan persetujuan (opsional):') || '' }, 'Order disetujui.')} style={btn('#28a745')} data-testid="po-approve">Setujui</button>
            <button disabled={busy} onClick={() => { const n = askNote('Alasan penolakan (wajib):'); if (n) post('/reject', { note: n }, 'Order ditolak.'); }} style={btn('#dc3545')}>Tolak</button>
            <button disabled={busy} onClick={() => { const n = askNote('Bagian yang perlu direvisi (wajib):'); if (n) post('/revise', { note: n }, 'Order dikembalikan untuk revisi.'); }} style={btn('#ffc107', '#333')}>Minta revisi</button>
          </>
        )}
        {o.status === 'pending_approval' && !canDecide && <span style={{ color: '#856404', fontSize: '13px' }}>Menunggu persetujuan Manager/Admin.</span>}
        {['draft', 'revision', 'approved', 'released'].includes(o.status) && !issuedAny && (
          <select value={o.warehouseId || ''} onChange={(e) => e.target.value && post('/warehouse', { warehouseId: e.target.value }, 'Gudang order diperbarui.')} style={{ padding: '7px', marginRight: '6px' }} data-testid="po-setwh">
            <option value="">{o.warehouseId ? `Gudang: ${o.warehouseName}` : '— pilih gudang —'}</option>{ref_.whs.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
          </select>
        )}
        {o.status === 'approved' && <button disabled={busy} onClick={readiness} style={btn('#17a2b8')} data-testid="po-check">Cek kesiapan</button>}
        {o.status === 'approved' && <button disabled={busy} onClick={() => post('/release', {}, 'Order dirilis ke lantai produksi.')} style={btn('#28a745')} data-testid="po-release">Rilis</button>}
        {running && <button disabled={busy} onClick={() => setPanel(panel === 'issue' ? null : 'issue')} style={btn('#fd7e14')} data-testid="po-issue-open">Ambil material</button>}
        {o.status === 'in_progress' && <button disabled={busy} onClick={() => setPanel(panel === 'return' ? null : 'return')} style={btn('#6c757d')} data-testid="po-return-open">Kembalikan material</button>}
        {o.status === 'in_progress' && <button disabled={busy} onClick={() => setPanel(panel === 'output' ? null : 'output')} style={btn('#007bff')} data-testid="po-output-open">Lapor hasil</button>}
        {o.status === 'in_progress' && <button disabled={busy} onClick={() => setPanel(panel === 'close' ? null : 'close')} style={btn('#343a40')} data-testid="po-close-open">Tutup order</button>}
        {['draft', 'revision', 'pending_approval', 'approved', 'released'].includes(o.status) && !issuedAny && <button disabled={busy} onClick={() => { const n = askNote('Alasan pembatalan (wajib):'); if (n) post('/cancel', { note: n }, 'Order dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>}
        {['draft', 'revision', 'rejected', 'cancelled'].includes(o.status) && (
          <button disabled={busy} onClick={async () => { if (window.confirm('Hapus order ini?')) { setBusy(true); try { await api.del(`/production-orders/${o.id}`); await onChanged(null, 'Order dihapus.'); } catch (e) { onError(e.message); } finally { setBusy(false); } } }} style={btn('#dc3545')}>Hapus</button>
        )}
      </div>

      {panel === 'issue' && <IssuePanel o={o} busy={busy} onSubmit={(lines, note) => post('/issue', { lines, note }, 'Material diambil dan stok dikurangi.')} />}
      {panel === 'return' && <ReturnPanel o={o} ref_={ref_} busy={busy} onSubmit={(lines, note) => post('/return', { lines, note }, 'Material dikembalikan ke gudang.')} />}
      {panel === 'output' && <OutputPanel o={o} ref_={ref_} busy={busy} onSubmit={(body) => post('/output', body, 'Hasil produksi dicatat.')} />}
      {panel === 'close' && <ClosePanel o={o} busy={busy} onSubmit={(body) => post('/close', body, 'Order ditutup.')} />}
      <HistoryTable history={o.history} />
    </Modal>
  );
}

function IssuePanel({ o, busy, onSubmit }) {
  const [avail, setAvail] = useState({});
  const [rows, setRows] = useState(() => (o.materials || []).map((m) => ({ productId: m.productId, name: m.name, binLot: '', qty: Math.max(0, m.planQty - (m.issuedQty - m.returnedQty)), serials: '' })).filter((r) => r.qty > 0));
  const [note, setNote] = useState('');
  const load = async (pid) => {
    if (avail[pid]) return;
    try { const a = await api.get(`/inventory/availability?warehouseId=${o.warehouseId}&productId=${pid}`); setAvail((x) => ({ ...x, [pid]: a })); } catch { setAvail((x) => ({ ...x, [pid]: [] })); }
  };
  React.useEffect(() => { rows.forEach((r) => load(r.productId)); /* eslint-disable-next-line react-hooks/exhaustive-deps */ }, []);
  const setRow = (i, patch) => setRows(rows.map((r, k) => (k === i ? { ...r, ...patch } : r)));
  const submit = () => onSubmit(rows.filter((r) => num(r.qty) > 0).map((r) => { const [binId, lotNo] = (r.binLot || '|').split('|'); return { productId: r.productId, qty: num(r.qty), binId: binId || '', lotNo: lotNo || '', serialNos: parseList(r.serials) }; }), note);
  return (
    <div style={{ background: '#fffaf0', padding: '12px', borderRadius: '6px', marginBottom: '10px' }} data-testid="po-issue-panel">
      <b>Pengambilan material dari gudang {o.warehouseName}</b>
      <table style={{ ...tableStyle, marginTop: '6px' }}>
        <thead><tr>{['Material', 'Stok tersedia (bin · batch)', 'Qty diambil', 'Serial (bila dilacak)', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{rows.map((r, i) => (
          <tr key={i}>
            <td style={cell}>{r.name}</td>
            <td style={cell}><select value={r.binLot} onChange={(e) => setRow(i, { binLot: e.target.value })} style={{ padding: '5px', minWidth: '220px' }} data-testid={`ip-avail-${i}`}>
              <option value="">{(avail[r.productId] || []).length ? '— pilih —' : 'tanpa bin / memuat…'}</option>
              {(avail[r.productId] || []).filter((a) => a.available).map((a, k) => <option key={k} value={`${a.binId || ''}|${a.lotNo || ''}`}>{a.binCode || 'tanpa bin'} · {a.lotNo || '-'} · {a.qty}{a.expiryDate ? ` · exp ${a.expiryDate}` : ''}</option>)}
            </select></td>
            <td style={cell}><input type="number" min="0" value={r.qty} onChange={(e) => setRow(i, { qty: e.target.value })} style={{ ...inputStyle, width: '90px' }} data-testid={`ip-qty-${i}`} /></td>
            <td style={cell}><input value={r.serials} onChange={(e) => setRow(i, { serials: e.target.value })} placeholder="SN1, SN2" style={inputStyle} /></td>
            <td style={cell}><button onClick={() => setRows([...rows.slice(0, i + 1), { ...r, qty: 0, binLot: '' }, ...rows.slice(i + 1)])} style={btn('#17a2b8')} title="Tambah baris (bin/batch lain)">+</button></td>
          </tr>
        ))}</tbody>
      </table>
      <input placeholder="Catatan (opsional)" value={note} onChange={(e) => setNote(e.target.value)} style={{ ...inputStyle, margin: '8px 0' }} />
      <button disabled={busy} onClick={submit} style={btn('#fd7e14')} data-testid="ip-submit">Posting pengambilan material</button>
    </div>
  );
}

function ReturnPanel({ o, ref_, busy, onSubmit }) {
  const bins = ref_.binsOf(o.warehouseId);
  const [rows, setRows] = useState(() => (o.materials || []).filter((m) => m.issuedQty - m.returnedQty > 0).map((m) => ({ productId: m.productId, name: m.name, max: m.issuedQty - m.returnedQty, qty: 0, binId: '', lotNo: '', serials: '' })));
  const [note, setNote] = useState('');
  const setRow = (i, patch) => setRows(rows.map((r, k) => (k === i ? { ...r, ...patch } : r)));
  return (
    <div style={{ background: '#f5f5f5', padding: '12px', borderRadius: '6px', marginBottom: '10px' }} data-testid="po-return-panel">
      <b>Pengembalian sisa material ke gudang</b>
      <table style={{ ...tableStyle, marginTop: '6px' }}>
        <thead><tr>{['Material', 'Sedang dipakai', 'Qty kembali', 'Bin', 'Batch', 'Serial'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{rows.map((r, i) => (
          <tr key={r.productId}><td style={cell}>{r.name}</td><td style={cell}>{r.max}</td>
            <td style={cell}><input type="number" min="0" max={r.max} value={r.qty} onChange={(e) => setRow(i, { qty: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`rp-qty-${i}`} /></td>
            <td style={cell}><select value={r.binId} onChange={(e) => setRow(i, { binId: e.target.value })} style={{ padding: '5px' }}><option value="">— bin —</option>{bins.map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}</select></td>
            <td style={cell}><input value={r.lotNo} onChange={(e) => setRow(i, { lotNo: e.target.value })} style={{ ...inputStyle, width: '110px' }} /></td>
            <td style={cell}><input value={r.serials} onChange={(e) => setRow(i, { serials: e.target.value })} style={inputStyle} /></td></tr>
        ))}</tbody>
      </table>
      <input placeholder="Catatan (opsional)" value={note} onChange={(e) => setNote(e.target.value)} style={{ ...inputStyle, margin: '8px 0' }} />
      <button disabled={busy} onClick={() => onSubmit(rows.filter((r) => num(r.qty) > 0).map((r) => ({ productId: r.productId, qty: num(r.qty), binId: r.binId, lotNo: r.lotNo, serialNos: parseList(r.serials) })), note)} style={btn('#6c757d')} data-testid="rp-submit">Posting pengembalian</button>
    </div>
  );
}

function OutputPanel({ o, ref_, busy, onSubmit }) {
  const bins = ref_.binsOf(o.warehouseId);
  const trk = ref_.trackOf(o.productId);
  const [f, setF] = useState({ workDate: todayISO(), goodQty: 0, scrapQty: 0, reworkQty: 0, minutes: 0, scrapReason: '', binId: '', lotNo: '', mfgDate: '', expiryDate: '', serials: '', note: '' });
  const set = (k, v) => setF({ ...f, [k]: v });
  return (
    <div style={{ background: '#f0f7ff', padding: '12px', borderRadius: '6px', marginBottom: '10px' }} data-testid="po-output-panel">
      <b>Laporan hasil produksi</b>
      <Grid>
        <FormField label="Tanggal kerja" basis="16%"><input type="date" max={todayISO()} value={f.workDate} onChange={(e) => set('workDate', e.target.value)} style={inputStyle} /></FormField>
        <FormField label="Hasil baik" basis="12%"><input type="number" min="0" value={f.goodQty} onChange={(e) => set('goodQty', e.target.value)} style={inputStyle} data-testid="op-good" /></FormField>
        <FormField label="Scrap" basis="12%"><input type="number" min="0" value={f.scrapQty} onChange={(e) => set('scrapQty', e.target.value)} style={inputStyle} data-testid="op-scrap" /></FormField>
        <FormField label="Alasan scrap" basis="18%"><select value={f.scrapReason} onChange={(e) => set('scrapReason', e.target.value)} style={inputStyle} data-testid="op-reason"><option value="">—</option>{Object.entries(SCRAP).filter(([k]) => k !== 'qc_reject').map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
        <FormField label="Rework" basis="10%"><input type="number" min="0" value={f.reworkQty} onChange={(e) => set('reworkQty', e.target.value)} style={inputStyle} /></FormField>
        <FormField label="Waktu proses (menit)" basis="16%"><input type="number" min="0" step="any" value={f.minutes} onChange={(e) => set('minutes', e.target.value)} style={inputStyle} data-testid="op-min" /></FormField>
      </Grid>
      {num(f.goodQty) > 0 && (
        <Grid>
          <FormField label="Bin penempatan" basis="22%"><select value={f.binId} onChange={(e) => set('binId', e.target.value)} style={inputStyle} data-testid="op-bin"><option value="">— bin —</option>{bins.map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}</select></FormField>
          {trk === 'batch' && <FormField label="No. batch *" basis="18%"><input value={f.lotNo} onChange={(e) => set('lotNo', e.target.value)} style={inputStyle} data-testid="op-lot" /></FormField>}
          {trk !== 'none' && <FormField label="Tgl produksi" basis="14%"><input type="date" value={f.mfgDate} onChange={(e) => set('mfgDate', e.target.value)} style={inputStyle} /></FormField>}
          {trk !== 'none' && <FormField label="Kedaluwarsa" basis="14%"><input type="date" value={f.expiryDate} onChange={(e) => set('expiryDate', e.target.value)} style={inputStyle} /></FormField>}
          {trk === 'serial' && <FormField label="Serial number *" basis="30%"><input value={f.serials} onChange={(e) => set('serials', e.target.value)} placeholder="SN1, SN2, …" style={inputStyle} /></FormField>}
        </Grid>
      )}
      <FormField label="Catatan" basis="100%"><input value={f.note} maxLength={300} onChange={(e) => set('note', e.target.value)} style={inputStyle} /></FormField>
      <button disabled={busy} onClick={() => onSubmit({ workDate: f.workDate, goodQty: num(f.goodQty), scrapQty: num(f.scrapQty), reworkQty: num(f.reworkQty), minutes: num(f.minutes), scrapReason: f.scrapReason, binId: f.binId, lotNo: f.lotNo, mfgDate: f.mfgDate, expiryDate: f.expiryDate, serialNos: parseList(f.serials), note: f.note })} style={{ ...btn('#007bff'), marginTop: '8px' }} data-testid="op-submit">Simpan laporan</button>
    </div>
  );
}

function ClosePanel({ o, busy, onSubmit }) {
  const [note, setNote] = useState('');
  const [short, setShort] = useState(false);
  const done = (o.goodQty || 0) + (o.scrapQty || 0);
  return (
    <div style={{ background: '#f2f2f2', padding: '12px', borderRadius: '6px', marginBottom: '10px' }} data-testid="po-close-panel">
      <b>Tutup order</b>
      <p style={{ fontSize: '13px', margin: '6px 0' }}>Tercatat {done} dari target {o.qty}. {o.pendingQcQty > 0 ? `${o.pendingQcQty} unit masih menunggu keputusan QC.` : ''}</p>
      {done < o.qty && <label style={{ display: 'block', margin: '4px 0' }}><input type="checkbox" checked={short} onChange={(e) => setShort(e.target.checked)} data-testid="cl-short" /> Short-close (hentikan produksi walau target belum tercapai)</label>}
      <input placeholder="Catatan / alasan" value={note} onChange={(e) => setNote(e.target.value)} style={{ ...inputStyle, margin: '6px 0' }} data-testid="cl-note" />
      <button disabled={busy} onClick={() => onSubmit({ note, shortClose: short })} style={btn('#343a40')} data-testid="cl-submit">Tutup order</button>
    </div>
  );
}
