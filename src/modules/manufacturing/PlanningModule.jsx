import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, todayISO, normRole, myUid,
} from '../procurement/procShared';

const APPROVER = ['manager', 'admin', 'super_admin'];
const num = (v) => (v === '' || v === null || v === undefined ? 0 : Number(v));
const fmtQty = (v) => Number(v || 0).toLocaleString('id-ID', { maximumFractionDigits: 4 });
const PRIO = { urgent: 'Urgent', high: 'Tinggi', normal: 'Normal', low: 'Rendah' };
const addDaysISO = (iso, n) => { const d = new Date(`${iso}T00:00:00`); d.setDate(d.getDate() + n); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; };

export default function PlanningModule({ role }) {
  const plans = useData('/production-plans');
  const products = useData('/products');
  const boms = useData('/boms');
  const wcs = useData('/work-centers');
  const [msg, setMsg] = useState(null);
  const [detail, setDetail] = useState(null);
  const [form, setForm] = useState(null); // { plan? }
  const r = normRole(role);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const makeable = products.data.filter((p) => boms.data.some((b) => b.productId === p.id && b.status === 'approved'));
  const open = async (id) => { try { setDetail(await api.get(`/production-plans/${id}`)); } catch (e) { err(e.message); } };
  const changed = async (doc, text) => {
    await plans.reload();
    setDetail(doc ? await api.get(`/production-plans/${doc.id}`).catch(() => doc) : null);
    if (text) ok(text);
  };

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🗓️ Production Planning</h2>
      <p style={{ color: '#666' }}>
        Tentukan apa yang diproduksi, berapa banyak, dan kapan. Sistem menghitung kebutuhan produksi dari stok &amp; produksi berjalan, memeriksa kapasitas work center,
        tenaga kerja, dan material, lalu menyusun jadwal berdasarkan prioritas. Rencana dengan peringatan perlu persetujuan sebelum dirilis menjadi production order.
      </p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {plans.error && <Notice msg={{ type: 'err', text: plans.error }} onClose={() => {}} />}
      <button onClick={() => setForm({})} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="plan-new">+ Rencana produksi baru</button>
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Nama', 'Periode', 'Baris', 'Total produksi', 'Peringatan', 'Dibuat oleh', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {plans.data.map((x) => (
            <tr key={x.id} data-testid={`plan-row-${x.planNumber}`}>
              <td style={cell}><b>{x.planNumber}</b></td><td style={cell}>{x.name}</td><td style={cell}>{fmtDate(x.startDate)} – {fmtDate(x.endDate)}</td>
              <td style={cell}>{x.summary?.lines ?? 0}</td><td style={cell}>{fmtQty(x.summary?.totalProduce)}</td>
              <td style={cell}>{x.hasWarnings ? <span style={{ color: '#a71d2a' }}>ada</span> : <span style={{ color: '#155724' }}>tidak ada</span>}</td>
              <td style={cell}>{x.createdByName}</td><td style={cell}><PStatus status={x.status} /></td>
              <td style={cell}><button onClick={() => open(x.id)} style={btn('#17a2b8')} data-testid={`plan-open-${x.planNumber}`}>Rincian</button></td>
            </tr>
          ))}
          {plans.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada rencana produksi.</td></tr>}
        </tbody>
      </table>
      {form && (
        <PlanForm
          plan={form.plan} products={makeable} wcs={wcs.data.filter((w) => w.active !== false)} onClose={() => setForm(null)} onError={err}
          onSaved={async (doc) => { setForm(null); await plans.reload(); setDetail(doc); ok(`Rencana ${doc.planNumber} tersimpan dan jadwal dihitung.`); }}
        />
      )}
      {detail && <PlanDetail plan={detail} role={r} onClose={() => setDetail(null)} onChanged={changed} onError={err} onEdit={() => { setForm({ plan: detail }); setDetail(null); }} />}
    </div>
  );
}

function PlanForm({ plan, products, wcs, onClose, onSaved, onError }) {
  const [f, setF] = useState({ name: plan?.name || '', startDate: plan?.startDate || todayISO(), endDate: plan?.endDate || addDaysISO(todayISO(), 14), ignoreStock: !!plan?.ignoreStock, notes: plan?.notes || '' });
  const [lines, setLines] = useState((plan?.lines || []).map((l) => ({
    productId: l.productId, targetQty: l.targetQty, dueDate: l.dueDate, priority: l.priority, workCenterId: l.workCenterId || '', minutesPerUnit: l.minutesPerUnit || 0,
    setupMinutes: l.setupMinutes || 0, workers: l.workers || 0, source: l.source || 'manual', refNumber: l.refNumber || '', note: l.note || '',
  })));
  const [busy, setBusy] = useState(false);
  const setL = (i, patch) => setLines(lines.map((l, k) => (k === i ? { ...l, ...patch } : l)));
  const blank = () => ({ productId: '', targetQty: 1, dueDate: f.endDate, priority: 'normal', workCenterId: '', minutesPerUnit: 0, setupMinutes: 0, workers: 0, source: 'manual', refNumber: '', note: '' });
  const suggest = async () => {
    try {
      const s = await api.get('/production-plans/suggestions?horizonDays=30');
      const add = s.filter((x) => x.suggestedQty > 0 && !lines.some((l) => l.productId === x.productId)).map((x) => ({ ...blank(), productId: x.productId, targetQty: x.suggestedQty, dueDate: x.dueDate < f.startDate ? f.startDate : x.dueDate > f.endDate ? f.endDate : x.dueDate, source: 'sales_order', refNumber: (x.refs || []).slice(0, 3).join(', ') }));
      if (add.length === 0) onError('Tidak ada usulan baru dari Sales Order terbuka (produk ber-BOM yang kekurangan stok).');
      else setLines([...lines, ...add]);
    } catch (e) { onError(e.message); }
  };
  const save = async () => {
    setBusy(true);
    try {
      const body = { ...f, lines: lines.map((l) => ({ ...l, targetQty: num(l.targetQty), minutesPerUnit: num(l.minutesPerUnit), setupMinutes: num(l.setupMinutes), workers: Math.trunc(num(l.workers)) })) };
      const doc = plan ? await api.put(`/production-plans/${plan.id}`, body) : await api.post('/production-plans', body);
      await onSaved(doc);
    } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  return (
    <Modal title={plan ? `Ubah ${plan.planNumber}` : 'Rencana produksi baru'} onClose={onClose} width={1250}>
      <Grid>
        <FormField label="Nama rencana *" basis="30%"><input value={f.name} maxLength={100} onChange={(e) => setF({ ...f, name: e.target.value })} style={inputStyle} data-testid="pf-name" /></FormField>
        <FormField label="Mulai *" basis="14%"><input type="date" min={todayISO()} value={f.startDate} onChange={(e) => setF({ ...f, startDate: e.target.value })} style={inputStyle} data-testid="pf-start" /></FormField>
        <FormField label="Sampai *" basis="14%"><input type="date" value={f.endDate} onChange={(e) => setF({ ...f, endDate: e.target.value })} style={inputStyle} data-testid="pf-end" /></FormField>
        <FormField label="Catatan" basis="32%"><input value={f.notes} maxLength={500} onChange={(e) => setF({ ...f, notes: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <label style={{ display: 'block', margin: '4px 0 8px' }}><input type="checkbox" checked={f.ignoreStock} onChange={(e) => setF({ ...f, ignoreStock: e.target.checked })} data-testid="pf-ignore" /> Produksi sebesar target penuh (abaikan stok &amp; produksi berjalan)</label>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['Produk (ber-BOM)', 'Target', 'Tenggat', 'Prioritas', 'Work center', 'Menit/unit', 'Setup (menit)', 'Tenaga kerja', 'Catatan', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {lines.map((l, i) => (
              <tr key={i}>
                <td style={cell}><select value={l.productId} onChange={(e) => setL(i, { productId: e.target.value })} style={{ padding: '5px', minWidth: '180px' }} data-testid={`pl-product-${i}`}><option value="">— pilih —</option>{products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select></td>
                <td style={cell}><input type="number" min="1" value={l.targetQty} onChange={(e) => setL(i, { targetQty: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`pl-qty-${i}`} /></td>
                <td style={cell}><input type="date" value={l.dueDate} onChange={(e) => setL(i, { dueDate: e.target.value })} style={inputStyle} data-testid={`pl-due-${i}`} /></td>
                <td style={cell}><select value={l.priority} onChange={(e) => setL(i, { priority: e.target.value })} style={{ padding: '5px' }} data-testid={`pl-prio-${i}`}>{Object.entries(PRIO).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></td>
                <td style={cell}><select value={l.workCenterId} onChange={(e) => setL(i, { workCenterId: e.target.value })} style={{ padding: '5px' }} data-testid={`pl-wc-${i}`}><option value="">— tanpa —</option>{wcs.map((w) => <option key={w.id} value={w.id}>{w.code} — {w.name}</option>)}</select></td>
                <td style={cell}><input type="number" min="0" step="any" value={l.minutesPerUnit} onChange={(e) => setL(i, { minutesPerUnit: e.target.value })} style={{ ...inputStyle, width: '75px' }} data-testid={`pl-mpu-${i}`} /></td>
                <td style={cell}><input type="number" min="0" step="any" value={l.setupMinutes} onChange={(e) => setL(i, { setupMinutes: e.target.value })} style={{ ...inputStyle, width: '75px' }} /></td>
                <td style={cell}><input type="number" min="0" value={l.workers} onChange={(e) => setL(i, { workers: e.target.value })} style={{ ...inputStyle, width: '65px' }} /></td>
                <td style={cell}><input value={l.note} maxLength={200} onChange={(e) => setL(i, { note: e.target.value })} style={inputStyle} /></td>
                <td style={cell}><button onClick={() => setLines(lines.filter((_, k) => k !== i))} style={btn('#dc3545')}>×</button></td>
              </tr>
            ))}
            {lines.length === 0 && <tr><td colSpan={10} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada target produksi.</td></tr>}
          </tbody>
        </table>
      </div>
      <div style={{ marginTop: '10px' }}>
        <button onClick={() => setLines([...lines, blank()])} style={btn('#17a2b8')} data-testid="pl-add">+ Target produksi</button>
        <button onClick={suggest} style={btn('#6f42c1')} data-testid="pl-suggest">Ambil usulan dari Sales Order</button>
        <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="pf-save">{busy ? 'Menghitung…' : 'Simpan & susun jadwal'}</button>
      </div>
    </Modal>
  );
}

function PlanDetail({ plan, role, onClose, onChanged, onError, onEdit }) {
  const [tab, setTab] = useState('schedule');
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState(null);
  const canDecide = APPROVER.includes(role) && (plan.createdBy !== myUid() || role === 'super_admin');
  const editable = ['draft', 'revision'].includes(plan.status);
  const run = async (fn, text) => { setBusy(true); try { const d = await fn(); await onChanged(d, text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (path, body, text) => run(() => api.post(`/production-plans/${plan.id}${path}`, body), text);
  const askNote = (label) => { const n = window.prompt(label); return n && n.trim() ? n.trim() : null; };
  const loadProgress = async () => { try { setProgress(await api.get(`/production-plans/${plan.id}/progress`)); } catch (e) { onError(e.message); } };
  const lines = plan.lines || [];

  return (
    <Modal title={`${plan.planNumber} — ${plan.name}`} onClose={onClose} width={1250}>
      <Grid>
        <KV label="Status"><PStatus status={plan.status} /></KV>
        <KV label="Periode">{fmtDate(plan.startDate)} – {fmtDate(plan.endDate)}</KV>
        <KV label="Total produksi">{fmtQty(plan.summary?.totalProduce)} unit</KV>
        <KV label="Baris terlambat">{plan.summary?.lateLines ?? 0}</KV>
        <KV label="Baris kurang material">{plan.summary?.materialIssueLines ?? 0}</KV>
        <KV label="Dibuat oleh">{plan.createdByName}</KV>
      </Grid>
      {plan.decisionNote && <p style={{ color: '#856404', margin: '4px 0' }}><b>Catatan keputusan:</b> {plan.decisionNote}</p>}
      {(plan.createdOrders || []).length > 0 && <p data-testid="plan-orders" style={{ margin: '4px 0' }}>Production order dibuat: <b>{plan.createdOrders.join(', ')}</b></p>}
      {(plan.warnings || []).length > 0 && <ul style={{ color: '#a71d2a', fontSize: '12px', margin: '4px 0' }} data-testid="plan-warnings">{plan.warnings.map((w, i) => <li key={i}>⚠ {w}</li>)}</ul>}

      <TabBar tabs={[['schedule', 'Jadwal produksi'], ['capacity', 'Rencana kapasitas'], ['progress', 'Realisasi']]} value={tab} onChange={(t) => { setTab(t); if (t === 'progress') loadProgress(); }} />

      {tab === 'schedule' && (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['#', 'Produk', 'Prioritas', 'Target', 'Tercukupi', 'Diproduksi', 'BOM', 'Work center', 'Mulai', 'Selesai', 'Tenggat', 'Catatan sistem'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {lines.map((l) => (
                <tr key={l.lineNo} style={{ background: l.late || (l.materialShortages || []).length ? '#fdf1f2' : undefined }} data-testid={`plan-line-${l.lineNo}`}>
                  <td style={cell}>{l.lineNo}</td><td style={cell}><b>{l.name}</b></td><td style={cell}>{PRIO[l.priority]}</td>
                  <td style={cell}>{l.targetQty}</td><td style={cell}>{fmtQty(l.coveredQty)}</td><td style={cell}><b>{l.produceQty}</b> {l.uom}</td>
                  <td style={cell}>{l.bomNumber} {l.bomVersion}</td><td style={cell}>{l.workCenterCode || '-'}<div style={{ fontSize: '11px', color: '#888' }}>{l.requiredMinutes ? `${fmtQty(l.requiredMinutes)} menit` : ''}</div></td>
                  <td style={cell}>{l.startDate ? fmtDate(l.startDate) : '-'}</td><td style={cell}>{l.endDate ? fmtDate(l.endDate) : '-'}</td><td style={cell}>{fmtDate(l.dueDate)}</td>
                  <td style={{ ...cell, fontSize: '12px' }}>
                    {(l.issues || []).map((s, i) => <div key={i}>• {s}</div>)}
                    {(l.materialShortages || []).map((m) => <div key={m.productId} style={{ color: '#a71d2a' }}>– {m.name}: kurang {fmtQty(m.shortage)} {m.uom} (butuh {fmtQty(m.required)}, ada {fmtQty(m.available)})</div>)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {tab === 'capacity' && (
        <div>
          {(plan.capacity || []).length === 0 && <p style={{ color: '#888' }}>Tidak ada baris yang memakai work center.</p>}
          {(plan.capacity || []).map((c) => (
            <div key={c.workCenterId} style={{ marginBottom: '14px' }}>
              <b>{c.code} — {c.name}</b>
              <table style={{ ...tableStyle, marginTop: '4px' }}>
                <thead><tr>{['Tanggal', 'Kapasitas (menit)', 'Beban lain', 'Rencana ini', 'Utilisasi'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
                <tbody>{(c.days || []).map((d) => {
                  const pct = Math.round(((d.other + d.planned) / d.capacity) * 100);
                  return <tr key={d.date}><td style={cell}>{fmtDate(d.date)}</td><td style={cell}>{fmtQty(d.capacity)}</td><td style={cell}>{fmtQty(d.other)}</td><td style={cell}>{fmtQty(d.planned)}</td><td style={{ ...cell, color: pct >= 100 ? '#a71d2a' : '#333' }}>{pct}%</td></tr>;
                })}</tbody>
              </table>
            </div>
          ))}
        </div>
      )}

      {tab === 'progress' && (
        <div>
          {!progress && <p style={{ color: '#888' }}>Memuat…</p>}
          {progress && (
            <table style={tableStyle}>
              <thead><tr>{['#', 'Produk', 'Direncanakan', 'Production order', 'Hasil baik', 'Scrap', 'Capaian', 'Status'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>{progress.lines.map((l) => (
                <tr key={l.lineNo} style={{ background: l.overdue ? '#fdf1f2' : undefined }}>
                  <td style={cell}>{l.lineNo}</td><td style={cell}>{l.name}</td><td style={cell}>{fmtQty(l.produceQty)}</td><td style={cell}>{l.orders.join(', ') || '-'}</td>
                  <td style={cell}>{fmtQty(l.goodQty)}</td><td style={cell}>{fmtQty(l.scrapQty)}</td><td style={cell}>{l.percent}%{l.overdue ? ' · terlambat' : ''}</td>
                  <td style={cell}>{l.status === 'not_released' ? '-' : <PStatus status={l.status} />}</td>
                </tr>
              ))}</tbody>
            </table>
          )}
        </div>
      )}

      <div style={{ margin: '14px 0' }}>
        {editable && <button disabled={busy} onClick={onEdit} style={btn('#007bff')} data-testid="plan-edit">Ubah</button>}
        {editable && <button disabled={busy} onClick={() => post('/submit', {}, 'Rencana diajukan (disetujui otomatis bila tanpa peringatan).')} style={btn('#28a745')} data-testid="plan-submit">Ajukan</button>}
        {plan.status === 'pending_approval' && canDecide && (
          <>
            <button disabled={busy} onClick={() => post('/approve', { note: window.prompt('Catatan persetujuan (opsional):') || '' }, 'Rencana disetujui.')} style={btn('#28a745')} data-testid="plan-approve">Setujui</button>
            <button disabled={busy} onClick={() => { const n = askNote('Alasan penolakan (wajib):'); if (n) post('/reject', { note: n }, 'Rencana ditolak.'); }} style={btn('#dc3545')}>Tolak</button>
            <button disabled={busy} onClick={() => { const n = askNote('Bagian yang perlu direvisi (wajib):'); if (n) post('/revise', { note: n }, 'Rencana dikembalikan untuk revisi.'); }} style={btn('#ffc107', '#333')}>Minta revisi</button>
          </>
        )}
        {plan.status === 'pending_approval' && !canDecide && <span style={{ color: '#856404', fontSize: '13px' }}>Menunggu persetujuan Manager/Admin.</span>}
        {plan.status === 'approved' && <button disabled={busy} onClick={() => post('/release', {}, 'Rencana dirilis menjadi production order draft.')} style={btn('#17a2b8')} data-testid="plan-release">Rilis ke production order</button>}
        {['approved', 'released'].includes(plan.status) && <button disabled={busy} onClick={() => { const n = askNote('Penyebab gangguan / alasan jadwal ulang (wajib):'); if (n) post('/reschedule', { note: n }, 'Jadwal disusun ulang.'); }} style={btn('#fd7e14')} data-testid="plan-resched">Susun ulang jadwal</button>}
        {['draft', 'revision', 'pending_approval', 'approved'].includes(plan.status) && <button disabled={busy} onClick={() => { const n = askNote('Alasan pembatalan (wajib):'); if (n) post('/cancel', { note: n }, 'Rencana dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>}
        {['draft', 'revision', 'rejected', 'cancelled'].includes(plan.status) && (
          <button disabled={busy} onClick={async () => { if (window.confirm('Hapus rencana ini?')) { setBusy(true); try { await api.del(`/production-plans/${plan.id}`); await onChanged(null, 'Rencana dihapus.'); } catch (e) { onError(e.message); } finally { setBusy(false); } } }} style={btn('#dc3545')}>Hapus</button>
        )}
      </div>
      <HistoryTable history={plan.history} />
    </Modal>
  );
}
