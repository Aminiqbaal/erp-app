import React, { useState } from 'react';
import { TabBar } from '../../components/hrShared';
import { useData, Notice, Modal, FormField, Grid, KV, HistoryTable, inputStyle, cell, headCell, tableStyle, fmtDate, normRole } from '../procurement/procShared';
import { PmBadge, ProjectPicker, Gantt, PRIORITY, api, btn, todayStr, askNote } from './pmShared';

const COLS = [['todo', 'To do'], ['in_progress', 'Berjalan'], ['blocked', 'Terhambat'], ['review', 'Menunggu verifikasi'], ['done', 'Selesai']];
const blankTask = () => ({ wbsCode: '', name: '', description: '', parentId: '', picName: '', resourceId: '', startDate: '', endDate: '', estimateHours: 0, priority: 'normal', predecessors: [], milestoneId: '', deliverable: '' });

// 9.2 Task & Milestone Management
export default function TaskModule({ role }) {
  const mgr = ['manager', 'admin', 'super_admin'].includes(normRole(role));
  const [pid, setPid] = useState('');
  const [proj, setProj] = useState(null);
  const [tab, setTab] = useState('board');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="task-module">
      <h2 style={{ marginTop: 0 }}>✅ Task & Milestone Management</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Pecah pekerjaan dari WBS menjadi task dengan PIC, durasi, prioritas, dan dependensi. PIC melaporkan progres, Manager memverifikasi berdasarkan bukti; milestone tercapai setelah kriteria penerimaan terpenuhi.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <ProjectPicker value={pid} onChange={(id, p) => { setPid(id); setProj(p); }} statuses={['planning', 'plan_review', 'active', 'completed']} testid="task-project" />
      {pid && proj && (
        <>
          <TabBar tabs={[['board', 'Task Board'], ['wbs', 'WBS & Jadwal'], ['milestones', 'Milestone Tracker']]} value={tab} onChange={setTab} />
          {tab === 'board' && <Board pid={pid} proj={proj} mgr={mgr} ok={ok} bad={bad} />}
          {tab === 'wbs' && <WbsView pid={pid} proj={proj} ok={ok} bad={bad} />}
          {tab === 'milestones' && <Milestones pid={pid} proj={proj} mgr={mgr} ok={ok} bad={bad} />}
        </>
      )}
    </div>
  );
}

function Board({ pid, proj, mgr, ok, bad }) {
  const { data: tasks, reload } = useData(`/pm/tasks?projectId=${pid}`);
  const [det, setDet] = useState(null);
  const [dlg, setDlg] = useState(null);
  const [busy, setBusy] = useState(false);
  const cur = det && (tasks.find((t) => t.id === det) || null);
  const leaf = tasks.filter((t) => !tasks.some((x) => x.parentId === t.id));
  const post = async (t, path, body, text) => { setBusy(true); try { await api.post(`/pm/tasks/${t.id}/${path}`, body); ok(text); setDlg(null); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const Card = ({ t }) => (
    <div style={{ border: '1px solid #ddd', borderLeft: `4px solid ${t.late ? '#dc3545' : '#17a2b8'}`, borderRadius: '6px', padding: '6px 8px', margin: '6px 0', background: '#fff' }} data-testid={`tcard-${t.name}`}>
      <div style={{ fontSize: '12px', color: '#777' }}>{t.wbsCode} · {PRIORITY[t.priority]}</div>
      <div style={{ fontWeight: 'bold', fontSize: '13px' }}>{t.name}</div>
      <div style={{ fontSize: '12px' }}>{t.picName} · s.d. {fmtDate(t.endDate)}{t.late ? <b style={{ color: '#a71d2a' }}> (+{t.daysLate} hr)</b> : null}</div>
      <div style={{ fontSize: '12px', color: '#555' }}>Verifikasi {Math.round(t.verifiedPct || 0)}% · lapor {Math.round(t.reportedPct || 0)}%</div>
      {(t.waitingFor || []).length > 0 && <div style={{ fontSize: '11px', color: '#856404' }}>menunggu: {t.waitingFor.join(', ')}</div>}
      <button onClick={() => setDet(t.id)} style={btn('#17a2b8')} data-testid={`topen-${t.name}`}>Buka</button>
    </div>
  );
  return (
    <div>
      {proj.status === 'active' && <p style={{ fontSize: '12px', color: '#666' }}>Papan menampilkan task paling bawah (leaf) dari WBS.</p>}
      <div style={{ display: 'flex', gap: '10px', overflowX: 'auto' }}>
        {COLS.map(([k, label]) => (
          <div key={k} style={{ flex: '1 0 210px', background: '#f6f7f9', borderRadius: '8px', padding: '8px' }} data-testid={`tcol-${k}`}>
            <b>{label}</b> <span style={{ color: '#777', fontSize: '12px' }}>({leaf.filter((t) => t.status === k).length})</span>
            {leaf.filter((t) => t.status === k).map((t) => <Card key={t.id} t={t} />)}
          </div>
        ))}
      </div>
      {cur && (
        <Modal title={`${cur.wbsCode} — ${cur.name}`} onClose={() => setDet(null)} width={860}>
          <Grid>
            <KV label="Status"><PmBadge status={cur.status} /></KV><KV label="PIC">{cur.picName}</KV><KV label="Prioritas">{PRIORITY[cur.priority]}</KV>
            <KV label="Jadwal">{fmtDate(cur.startDate)} – {fmtDate(cur.endDate)} ({cur.durationDays} hari)</KV><KV label="Estimasi">{cur.estimateHours} jam</KV><KV label="Milestone">{cur.milestoneName || '-'}</KV>
            <KV label="Progres dilaporkan">{Math.round(cur.reportedPct || 0)}%</KV><KV label="Progres terverifikasi">{Math.round(cur.verifiedPct || 0)}%{cur.verifiedBy ? ` oleh ${cur.verifiedBy}` : ''}</KV>
            <KV label="Deliverable">{cur.deliverable || '-'}</KV>
          </Grid>
          {cur.description && <p style={{ fontSize: '13px' }}>{cur.description}</p>}
          {cur.blocker && <div style={{ background: '#f8d7da', padding: '8px 12px', borderRadius: '4px', fontSize: '13px', margin: '6px 0' }}><b>Hambatan:</b> {cur.blocker}</div>}
          {cur.evidence && <div style={{ background: '#f1fbf3', padding: '8px 12px', borderRadius: '4px', fontSize: '13px', margin: '6px 0' }}><b>Bukti / deliverable:</b> {cur.evidence}</div>}
          {cur.verifyNote && <p style={{ fontSize: '12px', color: '#555' }}>Catatan verifikasi: {cur.verifyNote}</p>}
          <div style={{ margin: '10px 0' }}>
            {proj.status === 'active' && ['todo', 'in_progress', 'blocked'].includes(cur.status) && <button onClick={() => setDlg({ kind: 'progress', t: cur, status: cur.status === 'todo' ? 'in_progress' : cur.status === 'blocked' ? 'in_progress' : 'in_progress', pct: cur.reportedPct || 0, evidence: cur.evidence || '', blocker: '', note: '' })} style={btn('#17a2b8')} data-testid="report-progress">Laporkan progres</button>}
            {mgr && ['in_progress', 'blocked', 'review'].includes(cur.status) && <button onClick={() => setDlg({ kind: 'verify', t: cur, approve: true, pct: cur.reportedPct || 0, note: '' })} style={btn('#28a745')} data-testid="verify-task">Verifikasi (Manager)</button>}
          </div>
          <HistoryTable history={cur.history} />
        </Modal>
      )}
      {dlg?.kind === 'progress' && (
        <Modal title={`Progres ${dlg.t.wbsCode}`} onClose={() => setDlg(null)} width={620}>
          <Grid>
            <FormField label="Status" basis="30%"><select value={dlg.status} onChange={(e) => setDlg({ ...dlg, status: e.target.value })} style={inputStyle} data-testid="pg-status"><option value="in_progress">Berjalan</option><option value="blocked">Terhambat</option><option value="review">Selesai — minta verifikasi</option></select></FormField>
            {dlg.status !== 'review' && <FormField label="Progres (%)" basis="20%"><input type="number" min="0" max="100" value={dlg.pct} onChange={(e) => setDlg({ ...dlg, pct: e.target.value })} style={inputStyle} data-testid="pg-pct" /></FormField>}
            {dlg.status === 'blocked' && <FormField label="Hambatan *" basis="100%"><input value={dlg.blocker} onChange={(e) => setDlg({ ...dlg, blocker: e.target.value })} style={inputStyle} data-testid="pg-blocker" /></FormField>}
            <FormField label={`Bukti / referensi deliverable${dlg.status === 'review' ? ' *' : ''}`} basis="100%"><input value={dlg.evidence} onChange={(e) => setDlg({ ...dlg, evidence: e.target.value })} style={inputStyle} data-testid="pg-evidence" /></FormField>
            <FormField label="Catatan" basis="100%"><input value={dlg.note} onChange={(e) => setDlg({ ...dlg, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => post(dlg.t, 'progress', { status: dlg.status, reportedPct: Number(dlg.pct || 0), evidence: dlg.evidence, blocker: dlg.blocker, note: dlg.note }, 'Progres dilaporkan.')} style={btn('#28a745')} data-testid="confirm-progress">Kirim</button>
        </Modal>
      )}
      {dlg?.kind === 'verify' && (
        <Modal title={`Verifikasi ${dlg.t.wbsCode}`} onClose={() => setDlg(null)} width={560}>
          <p style={{ fontSize: '13px' }}>Dilaporkan PIC: <b>{Math.round(dlg.t.reportedPct || 0)}%</b>. Bukti: {dlg.t.evidence || <i>belum ada</i>}</p>
          <Grid>
            <FormField label="Keputusan" basis="30%"><select value={dlg.approve ? 'ok' : 'no'} onChange={(e) => setDlg({ ...dlg, approve: e.target.value === 'ok' })} style={inputStyle} data-testid="vf-decision"><option value="ok">Setujui</option><option value="no">Tolak / kembalikan</option></select></FormField>
            {dlg.approve && <FormField label="Progres terverifikasi (%)" basis="30%"><input type="number" min="0" max="100" value={dlg.pct} onChange={(e) => setDlg({ ...dlg, pct: e.target.value })} style={inputStyle} data-testid="vf-pct" /></FormField>}
            <FormField label={`Catatan${dlg.approve ? '' : ' *'}`} basis="100%"><input value={dlg.note} onChange={(e) => setDlg({ ...dlg, note: e.target.value })} style={inputStyle} data-testid="vf-note" /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => post(dlg.t, 'verify', { approve: dlg.approve, verifiedPct: dlg.approve ? Number(dlg.pct) : undefined, note: dlg.note }, dlg.approve ? 'Progres diverifikasi.' : 'Task dikembalikan ke PIC.')} style={btn('#28a745')} data-testid="confirm-verify">Simpan</button>
        </Modal>
      )}
    </div>
  );
}

function WbsView({ pid, proj, ok, bad }) {
  const { data: tasks, reload } = useData(`/pm/tasks?projectId=${pid}`);
  const { data: resources } = useData('/pm/resources');
  const { data: milestones } = useData(`/pm/milestones?projectId=${pid}`);
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const canEdit = ['planning', 'plan_review', 'active'].includes(proj.status);
  const depth = (t) => (t.wbsCode || '').split('.').length - 1;
  const open = (t) => setForm(t ? { ...blankTask(), ...t, predecessors: t.predecessors || [] } : { ...blankTask(), startDate: proj.startDate, endDate: proj.startDate });
  const save = async () => {
    setBusy(true);
    const body = { ...form, projectId: pid, estimateHours: Number(form.estimateHours || 0) };
    try { if (form.id) await api.put(`/pm/tasks/${form.id}`, body); else await api.post('/pm/tasks', body); setForm(null); ok('Task disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const del = async (t) => { if (!window.confirm(`Hapus task ${t.wbsCode}?`)) return; try { await api.del(`/pm/tasks/${t.id}`); ok('Task dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  const togglePred = (id) => setForm({ ...form, predecessors: form.predecessors.includes(id) ? form.predecessors.filter((x) => x !== id) : [...form.predecessors, id] });
  return (
    <div>
      {canEdit && <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-task">+ Task</button>}
      {tasks.length > 0 && <div style={{ margin: '10px 0' }}><Gantt tasks={tasks} start={proj.startDate} end={proj.endDate} /></div>}
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle} data-testid="task-table">
          <thead><tr><th style={headCell}>WBS</th><th style={headCell}>Task</th><th style={headCell}>PIC</th><th style={headCell}>Jadwal</th><th style={headCell}>Jam</th><th style={headCell}>Prioritas</th><th style={headCell}>Predecessor</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
          <tbody>
            {tasks.map((t) => (
              <tr key={t.id} data-testid={`trow-${t.name}`} style={{ background: t.late ? '#fff4f4' : undefined }}>
                <td style={cell}>{t.wbsCode}</td><td style={{ ...cell, paddingLeft: `${8 + depth(t) * 16}px` }}>{t.name}{t.milestoneName ? <div style={{ fontSize: '11px', color: '#777' }}>◆ {t.milestoneName}</div> : null}</td>
                <td style={cell}>{t.picName}</td><td style={cell}>{fmtDate(t.startDate)} – {fmtDate(t.endDate)}</td><td style={cell}>{t.estimateHours}</td><td style={cell}>{PRIORITY[t.priority]}</td>
                <td style={cell}>{(t.predecessors || []).map((id) => tasks.find((x) => x.id === id)?.wbsCode).filter(Boolean).join(', ') || '-'}</td><td style={cell}><PmBadge status={t.status} /></td>
                <td style={cell}>{canEdit && t.status !== 'done' && <><button onClick={() => open(t)} style={btn('#ffc107', '#000')}>Ubah</button>{t.status === 'todo' && <button onClick={() => del(t)} style={btn('#dc3545')}>Hapus</button>}</>}</td>
              </tr>
            ))}
            {tasks.length === 0 && <tr><td style={cell} colSpan={9}>Belum ada task.</td></tr>}
          </tbody>
        </table>
      </div>
      {form && (
        <Modal title={form.id ? `Ubah task ${form.wbsCode}` : 'Task baru'} onClose={() => setForm(null)} width={900}>
          <Grid>
            <FormField label="Kode WBS *" basis="12%"><input value={form.wbsCode} placeholder="1.1" onChange={(e) => setForm({ ...form, wbsCode: e.target.value })} style={inputStyle} data-testid="tk-wbs" /></FormField>
            <FormField label="Nama task *" basis="40%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="tk-name" /></FormField>
            <FormField label="Task induk" basis="26%"><select value={form.parentId} onChange={(e) => setForm({ ...form, parentId: e.target.value })} style={inputStyle}><option value="">— level atas —</option>{tasks.filter((t) => t.id !== form.id).map((t) => <option key={t.id} value={t.id}>{t.wbsCode} {t.name}</option>)}</select></FormField>
            <FormField label="Mulai *" basis="16%"><input type="date" value={form.startDate} onChange={(e) => setForm({ ...form, startDate: e.target.value })} style={inputStyle} data-testid="tk-start" /></FormField>
            <FormField label="Selesai *" basis="16%"><input type="date" value={form.endDate} onChange={(e) => setForm({ ...form, endDate: e.target.value })} style={inputStyle} data-testid="tk-end" /></FormField>
            <FormField label="Estimasi jam" basis="14%"><input type="number" min="0" value={form.estimateHours} onChange={(e) => setForm({ ...form, estimateHours: e.target.value })} style={inputStyle} data-testid="tk-hours" /></FormField>
            <FormField label="Prioritas" basis="16%"><select value={form.priority} onChange={(e) => setForm({ ...form, priority: e.target.value })} style={inputStyle}>{Object.entries(PRIORITY).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Sumber daya (PIC)" basis="28%"><select value={form.resourceId} onChange={(e) => { const r = resources.find((x) => x.id === e.target.value); setForm({ ...form, resourceId: e.target.value, picName: r ? r.name : form.picName }); }} style={inputStyle}><option value="">— ketik nama PIC —</option>{resources.filter((r) => r.active !== false).map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}</select></FormField>
            <FormField label="Nama PIC *" basis="24%"><input value={form.picName} onChange={(e) => setForm({ ...form, picName: e.target.value })} style={inputStyle} data-testid="tk-pic" /></FormField>
            <FormField label="Milestone" basis="28%"><select value={form.milestoneId} onChange={(e) => setForm({ ...form, milestoneId: e.target.value })} style={inputStyle}><option value="">—</option>{milestones.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}</select></FormField>
            <FormField label="Deliverable" basis="100%"><input value={form.deliverable} onChange={(e) => setForm({ ...form, deliverable: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Deskripsi" basis="100%"><input value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <div style={{ margin: '6px 0', fontSize: '13px', maxHeight: '120px', overflow: 'auto' }}><b>Predecessor (harus selesai sebelum task ini mulai):</b><br />{tasks.filter((t) => t.id !== form.id).map((t) => <label key={t.id} style={{ marginRight: '12px', whiteSpace: 'nowrap' }}><input type="checkbox" checked={form.predecessors.includes(t.id)} onChange={() => togglePred(t.id)} data-testid={`pred-${t.wbsCode}`} /> {t.wbsCode} {t.name}</label>)}</div>
          <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-task">Simpan</button>
        </Modal>
      )}
    </div>
  );
}

function Milestones({ pid, proj, mgr, ok, bad }) {
  const { data: list, reload } = useData(`/pm/milestones?projectId=${pid}`);
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const canEdit = ['planning', 'plan_review', 'active'].includes(proj.status);
  const blank = () => ({ name: '', description: '', dueDate: proj.endDate, criteria: [''], billingAmount: 0 });
  const open = (m) => setForm(m ? { ...blank(), ...m, criteria: (m.criteria || []).map((c) => c.text) } : blank());
  const save = async () => {
    setBusy(true);
    const body = { projectId: pid, name: form.name, description: form.description, dueDate: form.dueDate, criteria: form.criteria, billingAmount: Number(form.billingAmount || 0) };
    try { if (form.id) await api.put(`/pm/milestones/${form.id}`, body); else await api.post('/pm/milestones', body); setForm(null); ok('Milestone disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const act = async (fn, text) => { try { await fn(); ok(text); await reload(); } catch (e) { bad(e.message); } };
  return (
    <div data-testid="milestone-tab">
      {canEdit && <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-milestone">+ Milestone</button>}
      <table style={{ ...tableStyle, marginTop: '10px' }}>
        <thead><tr><th style={headCell}>Milestone</th><th style={headCell}>Tenggat</th><th style={headCell}>Task</th><th style={headCell}>Kriteria penerimaan</th><th style={headCell}>Tagihan</th><th style={headCell}>Status</th><th style={headCell}>Aksi</th></tr></thead>
        <tbody>
          {list.map((m) => (
            <tr key={m.id} data-testid={`ms-row-${m.name}`} style={{ background: m.overdue ? '#fff4f4' : m.dueSoon ? '#fffbe6' : undefined }}>
              <td style={cell}><b>{m.name}</b><div style={{ fontSize: '12px', color: '#666' }}>{m.description}</div></td>
              <td style={cell}>{fmtDate(m.dueDate)}{m.overdue ? <div style={{ color: '#a71d2a', fontSize: '11px', fontWeight: 'bold' }}>Terlambat</div> : m.dueSoon ? <div style={{ color: '#856404', fontSize: '11px' }}>Mendekati tenggat</div> : null}</td>
              <td style={cell}>{m.taskDone}/{m.taskCount}</td>
              <td style={cell}>{(m.criteria || []).map((c, i) => <div key={i} style={{ fontSize: '12px' }}>{mgr && m.status === 'pending' ? <input type="checkbox" checked={!!c.met} onChange={(e) => act(() => api.post(`/pm/milestones/${m.id}/criteria`, { index: i, met: e.target.checked }), 'Kriteria diperbarui.')} data-testid={`crit-${m.name}-${i}`} /> : (c.met ? '✔ ' : '✘ ')} {c.text}</div>)}</td>
              <td style={{ ...cell, textAlign: 'right' }}>{m.billingAmount ? `Rp ${Number(m.billingAmount).toLocaleString('id-ID')}` : '-'}</td>
              <td style={cell}><PmBadge status={m.status} />{m.achievedDate ? <div style={{ fontSize: '11px' }}>{fmtDate(m.achievedDate)}</div> : null}</td>
              <td style={cell}>
                {canEdit && m.status === 'pending' && <><button onClick={() => open(m)} style={btn('#ffc107', '#000')}>Ubah</button>{m.taskCount === 0 && <button onClick={() => { if (window.confirm('Hapus milestone?')) act(() => api.del(`/pm/milestones/${m.id}`), 'Milestone dihapus.'); }} style={btn('#dc3545')}>Hapus</button>}</>}
                {mgr && m.status === 'pending' && <button onClick={() => act(() => api.post(`/pm/milestones/${m.id}/achieve`, {}), 'Milestone dinyatakan tercapai.')} style={btn('#28a745')} data-testid={`achieve-${m.name}`}>Nyatakan tercapai</button>}
              </td>
            </tr>
          ))}
          {list.length === 0 && <tr><td style={cell} colSpan={7}>Belum ada milestone.</td></tr>}
        </tbody>
      </table>
      {form && (
        <Modal title={form.id ? 'Ubah milestone' : 'Milestone baru'} onClose={() => setForm(null)} width={720}>
          <Grid>
            <FormField label="Nama *" basis="50%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="ms-name" /></FormField>
            <FormField label="Tenggat *" basis="20%"><input type="date" value={form.dueDate} onChange={(e) => setForm({ ...form, dueDate: e.target.value })} style={inputStyle} data-testid="ms-due" /></FormField>
            <FormField label="Nilai penagihan (Rp)" basis="22%"><input type="number" min="0" value={form.billingAmount} onChange={(e) => setForm({ ...form, billingAmount: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Deskripsi" basis="100%"><input value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <b style={{ fontSize: '13px' }}>Kriteria penerimaan *</b>
          {form.criteria.map((c, i) => (
            <div key={i} style={{ display: 'flex', gap: '6px', margin: '4px 0' }}>
              <input value={c} onChange={(e) => setForm({ ...form, criteria: form.criteria.map((x, k) => (k === i ? e.target.value : x)) })} style={inputStyle} data-testid={`ms-crit-${i}`} />
              <button onClick={() => setForm({ ...form, criteria: form.criteria.filter((_, k) => k !== i) })} style={btn('#dc3545')}>Hapus</button>
            </div>
          ))}
          <button onClick={() => setForm({ ...form, criteria: [...form.criteria, ''] })} style={btn('#17a2b8')} data-testid="add-criterion">+ Kriteria</button>
          <div style={{ marginTop: '12px' }}><button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-milestone">Simpan</button></div>
        </Modal>
      )}
    </div>
  );
}
