import React, { useState, useEffect, useCallback } from 'react';
import { TabBar } from '../../components/hrShared';
import {
  useData, Notice, Modal, FormField, Grid, KV, ApprovalPanel, HistoryTable, inputStyle, cell, headCell, tableStyle, fmtDate, normRole, rupiah as rp,
} from '../procurement/procShared';
import { FilterBar, matches } from '../sales/salesShared';
import { PmBadge, Gantt, REV_METHOD, COST_CAT, api, btn, todayStr, addDaysStr, askNote, printHtml, esc } from './pmShared';

const STATUS = [['draft', 'Draft'], ['pending_approval', 'Menunggu approval'], ['approved', 'Disetujui'], ['planning', 'Perencanaan'], ['plan_review', 'Tinjauan stakeholder'], ['active', 'Aktif'], ['completed', 'Selesai'], ['rejected', 'Ditolak'], ['revision', 'Perlu revisi'], ['cancelled', 'Dibatalkan']];
const CHANGE_TYPE = { schedule: 'Jadwal', budget: 'Anggaran', scope: 'Lingkup', resource: 'Sumber daya', other: 'Lainnya' };
const blank = () => ({ name: '', businessCase: '', objectives: '', ownerName: '', customerId: '', soIds: [], startDate: addDaysStr(todayStr(), 14), endDate: addDaysStr(todayStr(), 180), estimatedCost: 0, contractValue: 0, expectedBenefit: 0, targetMarginPct: '', revenueMethod: 'percent_complete', costCenterId: '', notes: '' });

// 9.1 Project Planning
export default function ProjectModule({ role }) {
  const mgr = ['manager', 'admin', 'super_admin'].includes(normRole(role));
  const { data: list, reload, loading } = useData('/pm/projects');
  const [q, setQ] = useState('');
  const [st, setSt] = useState('');
  const [msg, setMsg] = useState(null);
  const [sel, setSel] = useState(null);
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  const rows = list.filter((p) => (!st || p.status === st) && matches(p, q, ['projectNumber', 'name', 'pmName', 'customerName', 'ownerName']));
  const cur = sel && (list.find((p) => p.id === sel) || null);

  const save = async () => {
    setBusy(true);
    const body = { ...form, estimatedCost: Number(form.estimatedCost || 0), contractValue: Number(form.contractValue || 0), expectedBenefit: Number(form.expectedBenefit || 0), targetMarginPct: form.targetMarginPct === '' ? null : Number(form.targetMarginPct) };
    try { const r = form.id ? await api.put(`/pm/projects/${form.id}`, body) : await api.post('/pm/projects', body); setForm(null); ok('Proyek disimpan.'); await reload(); setSel(r.id || form.id); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  return (
    <div data-testid="project-module">
      <h2 style={{ marginTop: 0 }}>🗂️ Project Planning</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Dari pengajuan proyek dan business case, evaluasi manajemen, penunjukan PM, penyusunan scope/WBS/jadwal/anggaran, tinjauan stakeholder, sampai baseline. Perubahan setelah baseline lewat change control.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {!cur ? (
        <>
          <button onClick={() => setForm(blank())} style={btn('#28a745')} data-testid="add-project">+ Ajukan proyek</button>
          <FilterBar q={q} setQ={setQ} status={st} setStatus={setSt} statuses={STATUS} placeholder="Cari no. / nama proyek / PM / customer…" />
          {loading ? <p>Memuat…</p> : (
            <div style={{ overflowX: 'auto' }}>
              <table style={tableStyle}>
                <thead><tr><th style={headCell}>No.</th><th style={headCell}>Proyek</th><th style={headCell}>Customer</th><th style={headCell}>Jadwal</th><th style={headCell}>Est. biaya</th><th style={headCell}>Nilai kontrak</th><th style={headCell}>PM</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
                <tbody>
                  {rows.map((p) => (
                    <tr key={p.id} data-testid={`prj-row-${p.name}`}>
                      <td style={cell}><b>{p.projectNumber}</b></td><td style={cell}>{p.name}</td><td style={cell}>{p.customerName || '-'}</td><td style={cell}>{fmtDate(p.startDate)} – {fmtDate(p.endDate)}</td>
                      <td style={{ ...cell, textAlign: 'right' }}>{rp(p.estimatedCost)}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(p.contractValue)}</td><td style={cell}>{p.pmName || '-'}</td><td style={cell}><PmBadge status={p.status} /></td>
                      <td style={cell}><button onClick={() => setSel(p.id)} style={btn('#17a2b8')} data-testid={`prj-open-${p.name}`}>Buka</button></td>
                    </tr>
                  ))}
                  {rows.length === 0 && <tr><td style={cell} colSpan={9}>Belum ada proyek.</td></tr>}
                </tbody>
              </table>
            </div>
          )}
        </>
      ) : <Detail p={cur} mgr={mgr} role={role} reload={reload} ok={ok} bad={bad} onBack={() => setSel(null)} onEdit={() => setForm({ ...blank(), ...cur, soIds: (cur.soRefs || []).map((s) => s.id), targetMarginPct: cur.targetMarginPct ?? '' })} />}
      {form && <ProjectForm form={form} setForm={setForm} save={save} busy={busy} />}
    </div>
  );
}

function ProjectForm({ form, setForm, save, busy }) {
  const { data: customers } = useData('/customers');
  const { data: ccs } = useData('/cost-centers');
  const { data: sos } = useData('/sales-orders');
  const mySOs = sos.filter((s) => form.customerId && s.customerId === form.customerId && !['draft', 'cancelled'].includes(s.status));
  const toggleSO = (id) => setForm({ ...form, soIds: form.soIds.includes(id) ? form.soIds.filter((x) => x !== id) : [...form.soIds, id] });
  return (
    <Modal title={form.id ? `Ubah ${form.projectNumber}` : 'Pengajuan proyek baru'} onClose={() => setForm(null)} width={960}>
      <Grid>
        <FormField label="Nama proyek *" basis="48%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="pf-name" /></FormField>
        <FormField label="Project owner *" basis="24%"><input value={form.ownerName} onChange={(e) => setForm({ ...form, ownerName: e.target.value })} style={inputStyle} data-testid="pf-owner" /></FormField>
        <FormField label="Business case *" basis="100%"><textarea value={form.businessCase} onChange={(e) => setForm({ ...form, businessCase: e.target.value })} style={{ ...inputStyle, minHeight: '64px' }} data-testid="pf-case" /></FormField>
        <FormField label="Tujuan" basis="100%"><input value={form.objectives} onChange={(e) => setForm({ ...form, objectives: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Mulai *" basis="16%"><input type="date" value={form.startDate} onChange={(e) => setForm({ ...form, startDate: e.target.value })} style={inputStyle} data-testid="pf-start" /></FormField>
        <FormField label="Selesai *" basis="16%"><input type="date" value={form.endDate} onChange={(e) => setForm({ ...form, endDate: e.target.value })} style={inputStyle} data-testid="pf-end" /></FormField>
        <FormField label="Estimasi biaya (Rp)" basis="20%"><input type="number" min="0" value={form.estimatedCost} onChange={(e) => setForm({ ...form, estimatedCost: e.target.value })} style={inputStyle} data-testid="pf-cost" /></FormField>
        <FormField label="Nilai kontrak / pendapatan (Rp)" basis="24%"><input type="number" min="0" value={form.contractValue} onChange={(e) => setForm({ ...form, contractValue: e.target.value })} style={inputStyle} data-testid="pf-contract" /></FormField>
        <FormField label="Manfaat lain (Rp)" basis="16%"><input type="number" min="0" value={form.expectedBenefit} onChange={(e) => setForm({ ...form, expectedBenefit: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Customer" basis="36%"><select value={form.customerId} onChange={(e) => setForm({ ...form, customerId: e.target.value, soIds: [] })} style={inputStyle}><option value="">— proyek internal —</option>{customers.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>
        <FormField label="Cost center (biaya procurement)" basis="30%"><select value={form.costCenterId} onChange={(e) => setForm({ ...form, costCenterId: e.target.value })} style={inputStyle} data-testid="pf-cc"><option value="">— tidak ditautkan —</option>{ccs.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>
        <FormField label="Pengakuan pendapatan" basis="28%"><select value={form.revenueMethod} onChange={(e) => setForm({ ...form, revenueMethod: e.target.value })} style={inputStyle} data-testid="pf-method">{Object.entries(REV_METHOD).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
        <FormField label="Target margin (%)" basis="16%"><input type="number" value={form.targetMarginPct} placeholder="bawaan" onChange={(e) => setForm({ ...form, targetMarginPct: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      {mySOs.length > 0 && <div style={{ margin: '6px 0', fontSize: '13px' }}><b>Sales Order terkait (sumber penagihan):</b> {mySOs.map((s) => <label key={s.id} style={{ marginRight: '12px' }}><input type="checkbox" checked={form.soIds.includes(s.id)} onChange={() => toggleSO(s.id)} /> {s.soNumber}</label>)}</div>}
      <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
      <div style={{ marginTop: '12px' }}><button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-project">Simpan</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
    </Modal>
  );
}

function Detail({ p, mgr, role, reload, ok, bad, onBack, onEdit }) {
  const [tab, setTab] = useState('summary');
  const [busy, setBusy] = useState(false);
  const post = async (path, body, text) => { setBusy(true); try { await api.post(`/pm/projects/${p.id}/${path}`, body || {}); ok(text); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const del = async () => { if (!window.confirm('Hapus proyek?')) return; try { await api.del(`/pm/projects/${p.id}`); ok('Proyek dihapus.'); onBack(); await reload(); } catch (e) { bad(e.message); } };
  const charter = async () => {
    try {
      const c = await api.get(`/pm/projects/${p.id}/charter`);
      const pr = c.project;
      printHtml(`Charter ${pr.projectNumber}`, `<h1>Project Charter — ${esc(pr.projectNumber)} ${esc(pr.name)}</h1>
        <table><tr><th>Project owner</th><td>${esc(pr.ownerName)}</td><th>Project manager</th><td>${esc(pr.pmName)}</td></tr>
        <tr><th>Jadwal</th><td>${esc(pr.startDate)} s.d. ${esc(pr.endDate)}</td><th>Customer</th><td>${esc(pr.customerName)}</td></tr>
        <tr><th>Estimasi biaya</th><td>${esc(rp(pr.estimatedCost))}</td><th>Nilai kontrak</th><td>${esc(rp(pr.contractValue))}</td></tr></table>
        <h2>Business case</h2><p>${esc(pr.businessCase)}</p><h2>Tujuan</h2><p>${esc(pr.objectives)}</p><h2>Scope</h2><p>${esc(pr.scope)}</p><h2>Asumsi</h2><p>${esc(pr.assumptions)}</p>
        <h2>Deliverable</h2><table><tr><th>Deliverable</th><th>Deskripsi</th><th>Tenggat</th></tr>${(pr.deliverables || []).map((d) => `<tr><td>${esc(d.name)}</td><td>${esc(d.description)}</td><td>${esc(d.dueDate)}</td></tr>`).join('')}</table>
        <h2>Stakeholder</h2><table>${(pr.stakeholders || []).map((s) => `<tr><td>${esc(s.name)}</td><td>${esc(s.role)}</td></tr>`).join('')}</table>
        <h2>WBS & jadwal</h2><table><tr><th>WBS</th><th>Task</th><th>PIC</th><th>Mulai</th><th>Selesai</th><th>Jam</th></tr>${c.tasks.map((t) => `<tr><td>${esc(t.wbsCode)}</td><td>${esc(t.name)}</td><td>${esc(t.picName)}</td><td>${esc(t.startDate)}</td><td>${esc(t.endDate)}</td><td>${esc(t.estimateHours)}</td></tr>`).join('')}</table>
        <h2>Milestone</h2><table>${c.milestones.map((m) => `<tr><td>${esc(m.name)}</td><td>${esc(m.dueDate)}</td><td>${(m.criteria || []).map((x) => esc(x.text)).join('; ')}</td></tr>`).join('')}</table>
        <h2>Anggaran</h2><p>${c.budget ? `Total ${esc(rp(c.budget.total))} (${esc(c.budget.status)})` : 'Belum disusun'}</p>${pr.baseline ? `<p>Baseline v${pr.baseline.version} ditetapkan ${esc(pr.baseline.date)} — biaya ${esc(rp(pr.baseline.cost))}</p>` : ''}`);
    } catch (e) { bad(e.message); }
  };
  const editable = ['draft', 'revision', 'rejected', 'approved', 'planning', 'plan_review', 'active'].includes(p.status);
  return (
    <div>
      <button onClick={onBack} style={btn('#6c757d')} data-testid="back-list">← Daftar proyek</button>
      <h3 style={{ margin: '10px 0 4px' }}>{p.projectNumber} — {p.name} <PmBadge status={p.status} /></h3>
      <TabBar tabs={[['summary', 'Ringkasan & Charter'], ['plan', 'Rencana & Baseline'], ['wbs', 'WBS & Jadwal'], ['changes', 'Change Control']]} value={tab} onChange={setTab} />
      {tab === 'summary' && (
        <div>
          <Grid>
            <KV label="Project owner">{p.ownerName}</KV><KV label="Project manager">{p.pmName || '-'}</KV><KV label="Customer">{p.customerName || 'Internal'}</KV>
            <KV label="Jadwal">{fmtDate(p.startDate)} – {fmtDate(p.endDate)}</KV><KV label="Estimasi biaya">{rp(p.estimatedCost)}</KV><KV label="Nilai kontrak">{rp(p.contractValue)}{p.revenueAdjust ? ` (+${rp(p.revenueAdjust)} perubahan)` : ''}</KV>
            <KV label="Target margin">{p.targetMarginPct}%</KV><KV label="Pengakuan pendapatan">{REV_METHOD[p.revenueMethod]}</KV><KV label="Cost center">{p.costCenterName || '-'}</KV>
            <KV label="Sales Order">{(p.soRefs || []).map((s) => s.soNumber).join(', ') || '-'}</KV><KV label="Manfaat lain">{rp(p.expectedBenefit)}</KV>
            {p.baseline && <KV label="Baseline">{`v${p.baseline.version} · ${fmtDate(p.baseline.date)} · biaya ${rp(p.baseline.cost)}`}</KV>}
          </Grid>
          <p style={{ fontSize: '13px' }}><b>Business case:</b> {p.businessCase}</p>
          {p.objectives && <p style={{ fontSize: '13px' }}><b>Tujuan:</b> {p.objectives}</p>}
          <ApprovalPanel type="project" doc={p} role={role} onDone={async (m) => { ok(m); await reload(); }} onError={bad} />
          <div style={{ margin: '10px 0' }}>
            {editable && <button onClick={onEdit} style={btn('#ffc107', '#000')} data-testid="edit-project">Ubah</button>}
            {['draft', 'revision', 'rejected'].includes(p.status) && <button disabled={busy} onClick={() => post('submit', {}, 'Proyek diajukan untuk evaluasi manajemen.')} style={btn('#28a745')} data-testid="submit-project">Ajukan untuk persetujuan</button>}
            {mgr && ['approved', 'planning', 'plan_review', 'active'].includes(p.status) && <button onClick={() => { const n = askNote('Nama project manager:', true); if (n) post('pm', { pmName: n }, 'Project manager ditunjuk.'); }} style={btn('#6f42c1')} data-testid="assign-pm">{p.pmName ? 'Ganti PM' : 'Tunjuk PM'}</button>}
            {mgr && p.status === 'active' && <button disabled={busy} onClick={() => { const n = askNote('Alasan re-baseline (wajib):'); if (n) post('rebaseline', { note: n }, 'Baseline baru ditetapkan.'); }} style={btn('#fd7e14')}>Re-baseline</button>}
            {mgr && p.status === 'active' && <button disabled={busy} onClick={() => { if (window.confirm('Selesaikan proyek?')) post('complete', {}, 'Proyek diselesaikan.'); }} style={btn('#28a745')} data-testid="complete-project">Selesaikan proyek</button>}
            {mgr && !['completed', 'cancelled'].includes(p.status) && <button disabled={busy} onClick={() => { const n = askNote('Alasan pembatalan (wajib):'); if (n) post('cancel', { note: n }, 'Proyek dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>}
            {['draft', 'cancelled'].includes(p.status) && <button onClick={del} style={btn('#dc3545')}>Hapus</button>}
            <button onClick={charter} style={btn('#17a2b8')} data-testid="print-charter">🖨 Cetak charter</button>
          </div>
          <HistoryTable history={p.history} />
        </div>
      )}
      {tab === 'plan' && <Plan p={p} reload={reload} ok={ok} bad={bad} />}
      {tab === 'wbs' && <Wbs p={p} />}
      {tab === 'changes' && <Changes p={p} role={role} ok={ok} bad={bad} />}
    </div>
  );
}

function Plan({ p, reload, ok, bad }) {
  const [f, setF] = useState({ scope: p.scope || '', assumptions: p.assumptions || '', deliverables: p.deliverables || [], stakeholders: p.stakeholders || [] });
  const [ready, setReady] = useState({ tasks: 0, budget: 'none' });
  const [busy, setBusy] = useState(false);
  useEffect(() => { setF({ scope: p.scope || '', assumptions: p.assumptions || '', deliverables: p.deliverables || [], stakeholders: p.stakeholders || [] }); }, [p.id, p.status, p.updatedAt]); // eslint-disable-line react-hooks/exhaustive-deps
  const load = useCallback(async () => {
    try { const [t, b] = await Promise.all([api.get(`/pm/tasks?projectId=${p.id}`), api.get(`/pm/projects/${p.id}/budget`)]); setReady({ tasks: t.length, budget: b.status }); } catch { /* abaikan */ }
  }, [p.id]);
  useEffect(() => { load(); }, [load, p.status]);
  const edit = ['planning', 'plan_review'].includes(p.status);
  const act = async (fn, text) => { setBusy(true); try { await fn(); ok(text); await reload(); await load(); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const savePlan = () => act(() => api.put(`/pm/projects/${p.id}/plan`, f), 'Rencana disimpan.');
  const sign = (name, approved) => { const note = approved ? '' : askNote('Alasan penolakan (wajib):'); if (!approved && !note) return; act(() => api.post(`/pm/projects/${p.id}/plan/signoff`, { name, approved, note: note || '' }), approved ? 'Stakeholder menyetujui.' : 'Rencana dikembalikan ke perencanaan.'); };
  const allSigned = (p.signoffs || []).length > 0 && p.signoffs.every((s) => s.status === 'approved');
  return (
    <div data-testid="plan-tab">
      {!edit && !['approved'].includes(p.status) && <p style={{ color: '#777', fontSize: '13px' }}>Rencana hanya dapat disusun pada fase perencanaan{p.status === 'active' ? ' — setelah baseline gunakan Change Control' : ''}.</p>}
      {p.status === 'approved' && <p style={{ color: '#a71d2a', fontSize: '13px' }}>Tunjuk project manager terlebih dahulu (tab Ringkasan) untuk memulai perencanaan.</p>}
      {p.reviewRejection && p.status === 'planning' && <div style={{ background: '#fff3cd', padding: '8px 12px', borderRadius: '4px', fontSize: '13px', marginBottom: '8px' }}>Ditolak stakeholder: {p.reviewRejection}</div>}
      <FormField label="Scope proyek" basis="100%"><textarea disabled={!edit} value={f.scope} onChange={(e) => setF({ ...f, scope: e.target.value })} style={{ ...inputStyle, minHeight: '70px' }} data-testid="plan-scope" /></FormField>
      <FormField label="Asumsi & batasan" basis="100%"><textarea disabled={!edit} value={f.assumptions} onChange={(e) => setF({ ...f, assumptions: e.target.value })} style={{ ...inputStyle, minHeight: '48px' }} /></FormField>
      <h4>Deliverable</h4>
      {f.deliverables.map((d, i) => (
        <Grid key={i}>
          <FormField label="Nama" basis="30%"><input disabled={!edit} value={d.name} onChange={(e) => setF({ ...f, deliverables: f.deliverables.map((x, k) => (k === i ? { ...x, name: e.target.value } : x)) })} style={inputStyle} data-testid={`dl-name-${i}`} /></FormField>
          <FormField label="Deskripsi" basis="40%"><input disabled={!edit} value={d.description} onChange={(e) => setF({ ...f, deliverables: f.deliverables.map((x, k) => (k === i ? { ...x, description: e.target.value } : x)) })} style={inputStyle} /></FormField>
          <FormField label="Tenggat" basis="16%"><input type="date" disabled={!edit} value={d.dueDate} onChange={(e) => setF({ ...f, deliverables: f.deliverables.map((x, k) => (k === i ? { ...x, dueDate: e.target.value } : x)) })} style={inputStyle} /></FormField>
          {edit && <button onClick={() => setF({ ...f, deliverables: f.deliverables.filter((_, k) => k !== i) })} style={btn('#dc3545')}>Hapus</button>}
        </Grid>
      ))}
      {edit && <button onClick={() => setF({ ...f, deliverables: [...f.deliverables, { name: '', description: '', dueDate: '' }] })} style={btn('#17a2b8')} data-testid="add-deliverable">+ Deliverable</button>}
      <h4>Stakeholder peninjau</h4>
      {f.stakeholders.map((s, i) => (
        <Grid key={i}>
          <FormField label="Nama" basis="30%"><input disabled={!edit} value={s.name} onChange={(e) => setF({ ...f, stakeholders: f.stakeholders.map((x, k) => (k === i ? { ...x, name: e.target.value } : x)) })} style={inputStyle} data-testid={`sh-name-${i}`} /></FormField>
          <FormField label="Peran" basis="30%"><input disabled={!edit} value={s.role} onChange={(e) => setF({ ...f, stakeholders: f.stakeholders.map((x, k) => (k === i ? { ...x, role: e.target.value } : x)) })} style={inputStyle} /></FormField>
          {edit && <button onClick={() => setF({ ...f, stakeholders: f.stakeholders.filter((_, k) => k !== i) })} style={btn('#dc3545')}>Hapus</button>}
        </Grid>
      ))}
      {edit && <button onClick={() => setF({ ...f, stakeholders: [...f.stakeholders, { name: '', role: '' }] })} style={btn('#17a2b8')} data-testid="add-stakeholder">+ Stakeholder</button>}
      <div style={{ margin: '12px 0' }}>
        {edit && <button disabled={busy} onClick={savePlan} style={btn('#28a745')} data-testid="save-plan">Simpan rencana</button>}
        {p.status === 'planning' && <button disabled={busy} onClick={() => act(() => api.post(`/pm/projects/${p.id}/plan/submit`, {}), 'Rencana diajukan untuk tinjauan stakeholder.')} style={btn('#6f42c1')} data-testid="submit-plan">Ajukan tinjauan stakeholder</button>}
        {p.status === 'plan_review' && <button disabled={busy || !allSigned} onClick={() => act(() => api.post(`/pm/projects/${p.id}/baseline`, {}), 'Baseline proyek ditetapkan; proyek aktif.')} style={btn('#28a745')} data-testid="set-baseline">Tetapkan baseline</button>}
      </div>
      <div style={{ fontSize: '13px', color: '#555' }}>Kesiapan: {ready.tasks} task WBS · anggaran <PmBadge status={ready.budget} /> · {(p.deliverables || []).length} deliverable · {(p.stakeholders || []).length} stakeholder</div>
      {p.status === 'plan_review' && (
        <div style={{ marginTop: '10px' }}>
          <h4>Tinjauan stakeholder</h4>
          <table style={tableStyle} data-testid="signoff-table">
            <thead><tr><th style={headCell}>Stakeholder</th><th style={headCell}>Status</th><th style={headCell}>Catatan</th><th style={headCell} /></tr></thead>
            <tbody>{(p.signoffs || []).map((s) => (
              <tr key={s.name}><td style={cell}>{s.name} <span style={{ color: '#777', fontSize: '12px' }}>{s.role}</span></td><td style={cell}><PmBadge status={s.status === 'approved' ? 'approved' : s.status === 'rejected' ? 'rejected' : 'pending'} /></td><td style={cell}>{s.note}</td>
                <td style={cell}>{s.status !== 'approved' && <><button onClick={() => sign(s.name, true)} style={btn('#28a745')} data-testid={`signoff-ok-${s.name}`}>Setujui</button><button onClick={() => sign(s.name, false)} style={btn('#dc3545')}>Tolak</button></>}</td></tr>
            ))}</tbody>
          </table>
        </div>
      )}
    </div>
  );
}

function Wbs({ p }) {
  const { data: tasks, loading } = useData(`/pm/tasks?projectId=${p.id}`);
  if (loading) return <p>Memuat…</p>;
  const depth = (t) => (t.wbsCode || '').split('.').length - 1;
  return (
    <div>
      <p style={{ fontSize: '13px', color: '#666' }}>WBS dikelola di menu <b>Task & Milestone</b>. Berikut ringkasan jadwal proyek.</p>
      {tasks.length === 0 ? <p>Belum ada task.</p> : <Gantt tasks={tasks} start={p.startDate} end={p.endDate} />}
      <table style={{ ...tableStyle, marginTop: '10px' }} data-testid="wbs-table">
        <thead><tr><th style={headCell}>WBS</th><th style={headCell}>Task</th><th style={headCell}>PIC</th><th style={headCell}>Mulai</th><th style={headCell}>Selesai</th><th style={headCell}>Jam</th><th style={headCell}>Status</th></tr></thead>
        <tbody>{tasks.map((t) => <tr key={t.id}><td style={cell}>{t.wbsCode}</td><td style={{ ...cell, paddingLeft: `${8 + depth(t) * 16}px` }}>{t.name}</td><td style={cell}>{t.picName}</td><td style={cell}>{fmtDate(t.startDate)}</td><td style={cell}>{fmtDate(t.endDate)}</td><td style={cell}>{t.estimateHours}</td><td style={cell}><PmBadge status={t.status} /></td></tr>)}</tbody>
      </table>
    </div>
  );
}

function Changes({ p, role, ok, bad }) {
  const { data: list, reload } = useData(`/pm/changes?projectId=${p.id}`);
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const blankCh = () => ({ type: 'schedule', title: '', reason: '', impactDays: 0, impactCost: 0, revenueDelta: 0, newEndDate: p.endDate, budgetCategory: 'other' });
  const open = (c) => setForm(c ? { ...blankCh(), ...c } : blankCh());
  const save = async () => {
    setBusy(true);
    const body = { ...form, projectId: p.id, impactDays: Number(form.impactDays || 0), impactCost: Number(form.impactCost || 0), revenueDelta: Number(form.revenueDelta || 0) };
    try { if (form.id) await api.put(`/pm/changes/${form.id}`, body); else await api.post('/pm/changes', body); setForm(null); ok('Change request disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const act = async (c, path, text, note) => { let n; if (note) { n = askNote(note); if (!n) return; } try { await api.post(`/pm/changes/${c.id}/${path}`, note ? { note: n } : {}); ok(text); await reload(); } catch (e) { bad(e.message); } };
  const workable = ['planning', 'plan_review', 'active'].includes(p.status);
  return (
    <div data-testid="changes-tab">
      {workable && <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-change">+ Change request</button>}
      <table style={{ ...tableStyle, marginTop: '10px' }}>
        <thead><tr><th style={headCell}>No.</th><th style={headCell}>Jenis</th><th style={headCell}>Perubahan</th><th style={headCell}>Dampak</th><th style={headCell}>Status</th><th style={headCell}>Aksi</th></tr></thead>
        <tbody>
          {list.map((c) => (
            <React.Fragment key={c.id}>
              <tr data-testid={`ch-row-${c.title}`}>
                <td style={cell}><b>{c.changeNumber}</b></td><td style={cell}>{CHANGE_TYPE[c.type]}</td><td style={cell}>{c.title}<div style={{ fontSize: '12px', color: '#666' }}>{c.reason}</div></td>
                <td style={cell}>{c.impactDays ? `${c.impactDays} hari` : ''} {c.impactCost ? rp(c.impactCost) : ''} {c.newEndDate && c.type === 'schedule' ? `→ ${fmtDate(c.newEndDate)}` : ''}{c.revenueDelta ? ` · pendapatan ${rp(c.revenueDelta)}` : ''}</td>
                <td style={cell}><PmBadge status={c.status} /></td>
                <td style={cell}>
                  {['draft', 'revision', 'rejected'].includes(c.status) && <><button onClick={() => open(c)} style={btn('#ffc107', '#000')}>Ubah</button><button onClick={() => act(c, 'submit', 'Change request diajukan.')} style={btn('#28a745')} data-testid={`ch-submit-${c.title}`}>Ajukan</button></>}
                  {c.status === 'approved' && <button onClick={() => act(c, 'apply', 'Perubahan diterapkan pada proyek.')} style={btn('#6f42c1')} data-testid={`ch-apply-${c.title}`}>Terapkan</button>}
                  {['draft', 'revision', 'rejected', 'pending_approval', 'approved'].includes(c.status) && <button onClick={() => act(c, 'cancel', 'Change request dibatalkan.', 'Alasan pembatalan (wajib):')} style={btn('#6c757d')}>Batalkan</button>}
                </td>
              </tr>
              {c.status === 'pending_approval' && <tr><td colSpan={6} style={cell}><ApprovalPanel type="pmchange" doc={c} role={role} onDone={async (m) => { ok(m); await reload(); }} onError={bad} /></td></tr>}
            </React.Fragment>
          ))}
          {list.length === 0 && <tr><td style={cell} colSpan={6}>Belum ada change request.</td></tr>}
        </tbody>
      </table>
      {form && (
        <Modal title={form.id ? `Ubah ${form.changeNumber}` : 'Change request baru'} onClose={() => setForm(null)} width={760}>
          <Grid>
            <FormField label="Jenis" basis="22%"><select value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value })} style={inputStyle} data-testid="ch-type">{Object.entries(CHANGE_TYPE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Judul *" basis="70%"><input value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} style={inputStyle} data-testid="ch-title" /></FormField>
            <FormField label="Alasan *" basis="100%"><textarea value={form.reason} onChange={(e) => setForm({ ...form, reason: e.target.value })} style={{ ...inputStyle, minHeight: '56px' }} data-testid="ch-reason" /></FormField>
            {form.type === 'schedule' && <FormField label="Tanggal selesai baru *" basis="25%"><input type="date" value={form.newEndDate} onChange={(e) => setForm({ ...form, newEndDate: e.target.value })} style={inputStyle} data-testid="ch-enddate" /></FormField>}
            {form.type === 'budget' && <FormField label="Kategori anggaran *" basis="25%"><select value={form.budgetCategory} onChange={(e) => setForm({ ...form, budgetCategory: e.target.value })} style={inputStyle}>{Object.entries(COST_CAT).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>}
            <FormField label="Dampak jadwal (hari)" basis="20%"><input type="number" value={form.impactDays} onChange={(e) => setForm({ ...form, impactDays: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Dampak biaya (Rp, boleh negatif)" basis="25%"><input type="number" value={form.impactCost} onChange={(e) => setForm({ ...form, impactCost: e.target.value })} style={inputStyle} data-testid="ch-cost" /></FormField>
            <FormField label="Dampak pendapatan (Rp)" basis="25%"><input type="number" value={form.revenueDelta} onChange={(e) => setForm({ ...form, revenueDelta: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-change">Simpan</button>
        </Modal>
      )}
    </div>
  );
}
