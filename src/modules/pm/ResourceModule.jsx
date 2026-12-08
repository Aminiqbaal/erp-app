import React, { useState } from 'react';
import { TabBar } from '../../components/hrShared';
import { useData, Notice, Modal, FormField, Grid, KV, ApprovalPanel, HistoryTable, inputStyle, cell, headCell, tableStyle, fmtDate, normRole, rupiah as rp } from '../procurement/procShared';
import { Kpi, PmBadge, ProjectPicker, api, btn, todayStr, addDaysStr, askNote, pctTxt } from './pmShared';

const TYPE = { labor: 'Tenaga kerja', equipment: 'Peralatan', other: 'Lainnya' };
const A_STATUS = { draft: 'Draft', pending_approval: 'Menunggu approval', approved: 'Disetujui', rejected: 'Ditolak', revision: 'Perlu revisi', cancelled: 'Dibatalkan' };

// 9.3 Resource Allocation
export default function ResourceModule({ role }) {
  const mgr = ['manager', 'admin', 'super_admin'].includes(normRole(role));
  const [tab, setTab] = useState('alloc');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="resource-module">
      <h2 style={{ marginTop: 0 }}>👷 Resource Allocation</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Alokasikan tenaga kerja dan peralatan ke proyek. Sistem memeriksa konflik kapasitas (termasuk cuti disetujui dari HR), penugasan disetujui, aktual jam dicatat lewat timesheet, dan utilisasi dilaporkan.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['alloc', 'Alokasi'], ['avail', 'Ketersediaan'], ['time', 'Timesheet'], ['util', 'Utilisasi'], ...(mgr ? [['master', 'Master Sumber Daya']] : [])]} value={tab} onChange={setTab} />
      {tab === 'alloc' && <Allocations role={role} mgr={mgr} ok={ok} bad={bad} />}
      {tab === 'avail' && <Availability bad={bad} />}
      {tab === 'time' && <Timesheets mgr={mgr} ok={ok} bad={bad} />}
      {tab === 'util' && <Utilization bad={bad} />}
      {tab === 'master' && <Master ok={ok} bad={bad} />}
    </div>
  );
}

function Master({ ok, bad }) {
  const { data: list, reload } = useData('/pm/resources');
  const { data: emps } = useData('/pm/employee-options');
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const blank = () => ({ name: '', type: 'labor', employeeId: '', competencies: '', capacityHoursPerDay: 8, costRate: 0, active: true, notes: '' });
  const open = (r) => setForm(r ? { ...blank(), ...r, competencies: (r.competencies || []).join(', ') } : blank());
  const save = async () => {
    setBusy(true);
    const body = { ...form, competencies: form.competencies.split(',').map((s) => s.trim()).filter(Boolean), capacityHoursPerDay: Number(form.capacityHoursPerDay || 8), costRate: Number(form.costRate || 0) };
    try { if (form.id) await api.put(`/pm/resources/${form.id}`, body); else await api.post('/pm/resources', body); setForm(null); ok('Sumber daya disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const del = async (r) => { if (!window.confirm(`Hapus ${r.name}?`)) return; try { await api.del(`/pm/resources/${r.id}`); ok('Sumber daya dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  return (
    <div data-testid="master-tab">
      <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-resource">+ Sumber daya</button>
      <table style={{ ...tableStyle, marginTop: '10px' }}>
        <thead><tr><th style={headCell}>Nama</th><th style={headCell}>Jenis</th><th style={headCell}>Kompetensi</th><th style={headCell}>Kapasitas/hari</th><th style={headCell}>Tarif/jam</th><th style={headCell}>Aktif</th><th style={headCell} /></tr></thead>
        <tbody>
          {list.map((r) => (
            <tr key={r.id} data-testid={`res-row-${r.name}`}><td style={cell}><b>{r.name}</b>{r.employeeNo ? <div style={{ fontSize: '11px', color: '#777' }}>karyawan {r.employeeNo}</div> : null}</td><td style={cell}>{TYPE[r.type]}</td><td style={cell}>{(r.competencies || []).join(', ')}</td><td style={cell}>{r.capacityHoursPerDay} jam</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.costRate)}</td><td style={cell}>{r.active === false ? 'Tidak' : 'Ya'}</td>
              <td style={cell}><button onClick={() => open(r)} style={btn('#ffc107', '#000')}>Ubah</button><button onClick={() => del(r)} style={btn('#dc3545')}>Hapus</button></td></tr>
          ))}
          {list.length === 0 && <tr><td style={cell} colSpan={7}>Belum ada sumber daya.</td></tr>}
        </tbody>
      </table>
      {form && (
        <Modal title={form.id ? 'Ubah sumber daya' : 'Sumber daya baru'} onClose={() => setForm(null)} width={720}>
          <Grid>
            <FormField label="Jenis" basis="22%"><select value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value, employeeId: '' })} style={inputStyle} data-testid="rs-type">{Object.entries(TYPE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            {form.type === 'labor' && <FormField label="Karyawan (HR)" basis="40%"><select value={form.employeeId} onChange={(e) => { const em = emps.find((x) => x.id === e.target.value); setForm({ ...form, employeeId: e.target.value, name: em ? em.name : form.name }); }} style={inputStyle} data-testid="rs-employee"><option value="">— bukan karyawan / ketik nama —</option>{emps.map((x) => <option key={x.id} value={x.id}>{x.employeeNo} — {x.name}</option>)}</select></FormField>}
            <FormField label="Nama *" basis="36%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="rs-name" /></FormField>
            <FormField label="Kompetensi (pisahkan koma)" basis="45%"><input value={form.competencies} onChange={(e) => setForm({ ...form, competencies: e.target.value })} style={inputStyle} data-testid="rs-comp" /></FormField>
            <FormField label="Kapasitas jam/hari" basis="18%"><input type="number" min="1" max="24" value={form.capacityHoursPerDay} onChange={(e) => setForm({ ...form, capacityHoursPerDay: e.target.value })} style={inputStyle} data-testid="rs-cap" /></FormField>
            <FormField label="Tarif biaya/jam (Rp)" basis="22%"><input type="number" min="0" value={form.costRate} onChange={(e) => setForm({ ...form, costRate: e.target.value })} style={inputStyle} data-testid="rs-rate" /></FormField>
            <FormField label="Aktif" basis="12%"><label><input type="checkbox" checked={form.active !== false} onChange={(e) => setForm({ ...form, active: e.target.checked })} /> aktif</label></FormField>
          </Grid>
          <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-resource">Simpan</button>
        </Modal>
      )}
    </div>
  );
}

function Allocations({ role, mgr, ok, bad }) {
  const [pid, setPid] = useState('');
  const { data: list, reload } = useData(pid ? `/pm/allocations?projectId=${pid}` : '/pm/allocations');
  const { data: resources } = useData('/pm/resources');
  const { data: tasks } = useData(pid ? `/pm/tasks?projectId=${pid}` : '/pm/tasks?projectId=none');
  const [proj, setProj] = useState(null);
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const [adj, setAdj] = useState(null);
  const [busy, setBusy] = useState(false);
  const cur = detail && list.find((a) => a.id === detail);
  const blank = () => ({ resourceId: '', taskId: '', role: '', startDate: proj?.startDate || todayStr(), endDate: proj?.endDate || addDaysStr(todayStr(), 30), hoursPerDay: 8, notes: '' });
  const save = async () => {
    setBusy(true);
    const body = { ...form, projectId: pid, hoursPerDay: Number(form.hoursPerDay) };
    try { if (form.id) await api.put(`/pm/allocations/${form.id}`, body); else await api.post('/pm/allocations', body); setForm(null); ok('Alokasi disimpan sebagai draft (periksa konflik di rincian).'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const act = async (a, path, body, text) => { setBusy(true); try { await api.post(`/pm/allocations/${a.id}/${path}`, body || {}); ok(text); setAdj(null); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const del = async (a) => { if (!window.confirm('Hapus alokasi?')) return; try { await api.del(`/pm/allocations/${a.id}`); ok('Alokasi dihapus.'); setDetail(null); await reload(); } catch (e) { bad(e.message); } };
  return (
    <div data-testid="alloc-tab">
      <ProjectPicker value={pid} onChange={(id, p) => { setPid(id); setProj(p); }} statuses={['planning', 'plan_review', 'active']} testid="alloc-project" />
      {pid && <button onClick={() => setForm(blank())} style={btn('#28a745')} data-testid="add-alloc">+ Alokasi</button>}
      <table style={{ ...tableStyle, marginTop: '10px' }}>
        <thead><tr><th style={headCell}>No.</th><th style={headCell}>Sumber daya</th><th style={headCell}>Proyek / task</th><th style={headCell}>Periode</th><th style={headCell}>Jam/hari</th><th style={headCell}>Total jam</th><th style={headCell}>Konflik</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
        <tbody>
          {list.map((a) => (
            <tr key={a.id} data-testid={`al-row-${a.resourceName}`}>
              <td style={cell}><b>{a.allocNumber}</b></td><td style={cell}>{a.resourceName}<div style={{ fontSize: '11px', color: '#777' }}>{a.role}</div></td><td style={cell}>{a.projectName}{a.taskName ? <div style={{ fontSize: '11px', color: '#777' }}>{a.taskName}</div> : null}</td>
              <td style={cell}>{fmtDate(a.startDate)} – {fmtDate(a.endDate)}</td><td style={cell}>{a.hoursPerDay}</td><td style={cell}>{a.totalHours}</td>
              <td style={{ ...cell, color: a.conflictDays > 0 ? '#a71d2a' : '#155724' }}>{a.conflictDays > 0 ? `${a.conflictDays} hari` : 'tidak ada'}</td><td style={cell}><PmBadge status={a.status} /></td>
              <td style={cell}><button onClick={() => setDetail(a.id)} style={btn('#17a2b8')} data-testid={`al-open-${a.resourceName}`}>Rincian</button></td>
            </tr>
          ))}
          {list.length === 0 && <tr><td style={cell} colSpan={9}>Belum ada alokasi.</td></tr>}
        </tbody>
      </table>
      {form && (
        <Modal title={form.id ? `Ubah ${form.allocNumber}` : 'Alokasi baru'} onClose={() => setForm(null)} width={760}>
          <Grid>
            <FormField label="Sumber daya *" basis="40%"><select value={form.resourceId} onChange={(e) => setForm({ ...form, resourceId: e.target.value })} style={inputStyle} data-testid="al-resource"><option value="">— pilih —</option>{resources.filter((r) => r.active !== false).map((r) => <option key={r.id} value={r.id}>{r.name} ({TYPE[r.type]}{(r.competencies || []).length ? ` · ${r.competencies.join('/')}` : ''})</option>)}</select></FormField>
            <FormField label="Task (opsional)" basis="40%"><select value={form.taskId} onChange={(e) => setForm({ ...form, taskId: e.target.value })} style={inputStyle}><option value="">—</option>{tasks.map((t) => <option key={t.id} value={t.id}>{t.wbsCode} {t.name}</option>)}</select></FormField>
            <FormField label="Peran" basis="30%"><input value={form.role} onChange={(e) => setForm({ ...form, role: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Mulai *" basis="18%"><input type="date" value={form.startDate} onChange={(e) => setForm({ ...form, startDate: e.target.value })} style={inputStyle} data-testid="al-start" /></FormField>
            <FormField label="Selesai *" basis="18%"><input type="date" value={form.endDate} onChange={(e) => setForm({ ...form, endDate: e.target.value })} style={inputStyle} data-testid="al-end" /></FormField>
            <FormField label="Jam per hari *" basis="14%"><input type="number" min="0.5" max="24" step="0.5" value={form.hoursPerDay} onChange={(e) => setForm({ ...form, hoursPerDay: e.target.value })} style={inputStyle} data-testid="al-hours" /></FormField>
            <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-alloc">Simpan draft</button>
        </Modal>
      )}
      {cur && (
        <Modal title={`${cur.allocNumber} — ${cur.resourceName}`} onClose={() => setDetail(null)} width={820}>
          <Grid>
            <KV label="Status"><PmBadge status={cur.status} /></KV><KV label="Proyek">{cur.projectName}</KV><KV label="Task">{cur.taskName || '-'}</KV>
            <KV label="Periode">{fmtDate(cur.startDate)} – {fmtDate(cur.endDate)} ({cur.workdays} hari kerja)</KV><KV label="Beban">{cur.hoursPerDay} jam/hari · total {cur.totalHours} jam</KV><KV label="Tarif">{rp(cur.costRate)}/jam</KV>
          </Grid>
          {cur.conflictDays > 0 && <div style={{ background: '#f8d7da', color: '#721c24', padding: '8px 12px', borderRadius: '4px', fontSize: '13px', margin: '8px 0' }} data-testid="conflict-box"><b>{cur.conflictDays} hari melebihi kapasitas:</b> {(cur.conflicts || []).slice(0, 6).map((c) => `${c.date} (butuh ${c.needed}, kapasitas ${c.capacity}${c.leave ? ', cuti' : ''})`).join('; ')}{cur.conflictDays > 6 ? '…' : ''}</div>}
          {cur.overloadNote && <p style={{ fontSize: '13px', color: '#856404' }}>Disetujui dengan {cur.overloadNote}.</p>}
          {(cur.adjustments || []).length > 0 && <div style={{ fontSize: '12px' }}><b>Penyesuaian:</b>{cur.adjustments.map((x, i) => <div key={i}>{x.by}: {x.from} → {x.to} ({x.reason})</div>)}</div>}
          <ApprovalPanel type="pmalloc" doc={cur} role={role} onDone={async (m) => { ok(m); await reload(); }} onError={bad} />
          <div style={{ margin: '10px 0' }}>
            {['draft', 'revision', 'rejected'].includes(cur.status) && <><button onClick={() => { setForm({ ...cur }); setDetail(null); }} style={btn('#ffc107', '#000')}>Ubah</button><button disabled={busy} onClick={() => act(cur, 'submit', { allowOverload: false }, 'Alokasi diajukan.')} style={btn('#28a745')} data-testid="submit-alloc">Ajukan</button>{mgr && cur.conflictDays > 0 && <button disabled={busy} onClick={() => act(cur, 'submit', { allowOverload: true }, 'Alokasi diajukan dengan izin kelebihan beban.')} style={btn('#fd7e14')} data-testid="submit-overload">Ajukan (izinkan kelebihan beban)</button>}</>}
            {mgr && cur.status === 'approved' && <button onClick={() => setAdj({ a: cur, startDate: cur.startDate, endDate: cur.endDate, hoursPerDay: cur.hoursPerDay, reason: '', allowOverload: false })} style={btn('#6f42c1')} data-testid="adjust-alloc">Sesuaikan</button>}
            {['draft', 'revision', 'rejected', 'pending_approval', 'approved'].includes(cur.status) && <button disabled={busy} onClick={() => { const n = askNote('Alasan pembatalan (wajib):'); if (n) act(cur, 'cancel', { note: n }, 'Alokasi dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>}
            {['draft', 'cancelled'].includes(cur.status) && <button onClick={() => del(cur)} style={btn('#dc3545')}>Hapus</button>}
          </div>
          <HistoryTable history={cur.history} />
        </Modal>
      )}
      {adj && (
        <Modal title={`Sesuaikan ${adj.a.allocNumber}`} onClose={() => setAdj(null)} width={600}>
          <Grid>
            <FormField label="Mulai" basis="28%"><input type="date" value={adj.startDate} onChange={(e) => setAdj({ ...adj, startDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Selesai" basis="28%"><input type="date" value={adj.endDate} onChange={(e) => setAdj({ ...adj, endDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Jam/hari" basis="18%"><input type="number" min="0.5" max="24" step="0.5" value={adj.hoursPerDay} onChange={(e) => setAdj({ ...adj, hoursPerDay: e.target.value })} style={inputStyle} data-testid="adj-hours" /></FormField>
            <FormField label="Alasan *" basis="100%"><input value={adj.reason} onChange={(e) => setAdj({ ...adj, reason: e.target.value })} style={inputStyle} data-testid="adj-reason" /></FormField>
          </Grid>
          <label style={{ fontSize: '13px' }}><input type="checkbox" checked={adj.allowOverload} onChange={(e) => setAdj({ ...adj, allowOverload: e.target.checked })} /> izinkan kelebihan beban</label>
          <div style={{ marginTop: '10px' }}><button disabled={busy || !adj.reason.trim()} onClick={() => act(adj.a, 'adjust', { startDate: adj.startDate, endDate: adj.endDate, hoursPerDay: Number(adj.hoursPerDay), reason: adj.reason, allowOverload: adj.allowOverload }, 'Alokasi disesuaikan.')} style={btn('#28a745')} data-testid="confirm-adjust">Simpan</button></div>
        </Modal>
      )}
    </div>
  );
}

function Availability({ bad }) {
  const [f, setF] = useState({ from: todayStr(), to: addDaysStr(todayStr(), 29), competency: '' });
  const [res, setRes] = useState(null);
  const run = async () => { try { setRes(await api.get(`/pm/resources/availability?from=${f.from}&to=${f.to}&competency=${encodeURIComponent(f.competency)}`)); } catch (e) { bad(e.message); } };
  React.useEffect(() => { run(); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <div data-testid="avail-tab">
      <Grid>
        <FormField label="Dari" basis="16%"><input type="date" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Sampai" basis="16%"><input type="date" value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Kompetensi" basis="25%"><input value={f.competency} onChange={(e) => setF({ ...f, competency: e.target.value })} style={inputStyle} placeholder="mis. welding" data-testid="av-comp" /></FormField>
      </Grid>
      <button onClick={run} style={btn('#28a745')} data-testid="av-run">Tampilkan</button>
      {res && (
        <table style={{ ...tableStyle, marginTop: '10px' }} data-testid="avail-table">
          <thead><tr><th style={headCell}>Sumber daya</th><th style={headCell}>Kompetensi</th><th style={headCell}>Kapasitas</th><th style={headCell}>Terencana</th><th style={headCell}>Tersedia</th><th style={headCell}>Utilisasi</th><th style={headCell}>Cuti</th><th style={headCell}>Hari overload</th></tr></thead>
          <tbody>
            {res.resources.map((r) => (
              <tr key={r.id}><td style={cell}><b>{r.name}</b><div style={{ fontSize: '11px', color: '#777' }}>{TYPE[r.type]} · {rp(r.costRate)}/jam</div></td><td style={cell}>{(r.competencies || []).join(', ')}</td><td style={cell}>{r.capacityHours} jam</td><td style={cell}>{r.plannedHours} jam</td>
                <td style={{ ...cell, fontWeight: 'bold', color: r.availableHours < 0 ? '#a71d2a' : '#155724' }}>{r.availableHours} jam</td><td style={cell}>{pctTxt(r.utilizationPct)}</td><td style={cell}>{r.leaveDays} hari</td><td style={{ ...cell, color: r.overloadDays ? '#a71d2a' : undefined }}>{r.overloadDays}</td></tr>
            ))}
            {res.resources.length === 0 && <tr><td style={cell} colSpan={8}>Tidak ada sumber daya yang sesuai.</td></tr>}
          </tbody>
        </table>
      )}
    </div>
  );
}

function Timesheets({ mgr, ok, bad }) {
  const [pid, setPid] = useState('');
  const { data: list, reload } = useData(pid ? `/pm/timesheets?projectId=${pid}` : '/pm/timesheets');
  const { data: resources } = useData('/pm/resources');
  const { data: tasks } = useData(pid ? `/pm/tasks?projectId=${pid}` : '/pm/tasks?projectId=none');
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const blank = () => ({ resourceId: '', taskId: '', date: todayStr(), hours: 8, note: '' });
  const save = async () => {
    setBusy(true);
    const body = { ...form, projectId: pid, hours: Number(form.hours) };
    try { if (form.id) await api.put(`/pm/timesheets/${form.id}`, body); else await api.post('/pm/timesheets', body); setForm(null); ok('Timesheet dicatat.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const act = async (t, path, body, text) => { try { await api.post(`/pm/timesheets/${t.id}/${path}`, body || {}); ok(text); await reload(); } catch (e) { bad(e.message); } };
  const del = async (t) => { if (!window.confirm('Hapus timesheet?')) return; try { await api.del(`/pm/timesheets/${t.id}`); ok('Timesheet dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  return (
    <div data-testid="time-tab">
      <ProjectPicker value={pid} onChange={(id) => setPid(id)} statuses={['active']} testid="time-project" />
      {pid && <button onClick={() => setForm(blank())} style={btn('#28a745')} data-testid="add-time">+ Catat jam kerja</button>}
      <table style={{ ...tableStyle, marginTop: '10px' }}>
        <thead><tr><th style={headCell}>Tanggal</th><th style={headCell}>Sumber daya</th><th style={headCell}>Proyek / task</th><th style={headCell}>Jam</th><th style={headCell}>Biaya</th><th style={headCell}>Catatan</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
        <tbody>
          {list.map((t) => (
            <tr key={t.id} data-testid={`ts-row-${t.resourceName}-${t.date}`}>
              <td style={cell}>{fmtDate(t.date)}</td><td style={cell}>{t.resourceName}</td><td style={cell}>{t.projectName}{t.taskName ? <div style={{ fontSize: '11px', color: '#777' }}>{t.taskName}</div> : null}{!t.planned ? <div style={{ fontSize: '11px', color: '#856404' }}>tanpa alokasi</div> : null}</td>
              <td style={cell}>{t.hours}</td><td style={{ ...cell, textAlign: 'right' }}>{t.status === 'approved' ? rp(t.cost) : '-'}</td><td style={cell}>{t.note}</td><td style={cell}><PmBadge status={t.status === 'submitted' ? 'submitted' : t.status === 'approved' ? 'approved' : 'rejected'} /></td>
              <td style={cell}>
                {mgr && t.status === 'submitted' && <><button onClick={() => act(t, 'approve', {}, 'Timesheet disetujui; biaya tenaga kerja tercatat.')} style={btn('#28a745')} data-testid={`ts-approve-${t.resourceName}`}>Setujui</button><button onClick={() => { const n = askNote('Alasan penolakan (wajib):'); if (n) act(t, 'reject', { note: n }, 'Timesheet ditolak.'); }} style={btn('#dc3545')}>Tolak</button></>}
                {['submitted', 'rejected'].includes(t.status) && <><button onClick={() => setForm({ ...t })} style={btn('#ffc107', '#000')}>Ubah</button><button onClick={() => del(t)} style={btn('#6c757d')}>Hapus</button></>}
              </td>
            </tr>
          ))}
          {list.length === 0 && <tr><td style={cell} colSpan={8}>Belum ada timesheet.</td></tr>}
        </tbody>
      </table>
      {form && (
        <Modal title={form.id ? 'Ubah timesheet' : 'Catat jam kerja'} onClose={() => setForm(null)} width={620}>
          <Grid>
            <FormField label="Sumber daya *" basis="45%"><select value={form.resourceId} onChange={(e) => setForm({ ...form, resourceId: e.target.value })} style={inputStyle} data-testid="ts-resource"><option value="">— pilih —</option>{resources.filter((r) => r.active !== false).map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}</select></FormField>
            <FormField label="Task" basis="45%"><select value={form.taskId} onChange={(e) => setForm({ ...form, taskId: e.target.value })} style={inputStyle}><option value="">—</option>{tasks.map((t) => <option key={t.id} value={t.id}>{t.wbsCode} {t.name}</option>)}</select></FormField>
            <FormField label="Tanggal *" basis="22%"><input type="date" max={todayStr()} value={form.date} onChange={(e) => setForm({ ...form, date: e.target.value })} style={inputStyle} data-testid="ts-date" /></FormField>
            <FormField label="Jam *" basis="14%"><input type="number" min="0.25" max="24" step="0.25" value={form.hours} onChange={(e) => setForm({ ...form, hours: e.target.value })} style={inputStyle} data-testid="ts-hours" /></FormField>
            <FormField label="Catatan" basis="60%"><input value={form.note} onChange={(e) => setForm({ ...form, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-time">Simpan</button>
        </Modal>
      )}
    </div>
  );
}

function Utilization({ bad }) {
  const [f, setF] = useState({ from: `${todayStr().slice(0, 7)}-01`, to: todayStr() });
  const [res, setRes] = useState(null);
  const run = async () => { try { setRes(await api.get(`/pm/resources/utilization?from=${f.from}&to=${f.to}`)); } catch (e) { bad(e.message); } };
  React.useEffect(() => { run(); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <div data-testid="util-tab">
      <Grid>
        <FormField label="Dari" basis="16%"><input type="date" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} style={inputStyle} /></FormField>
        <FormField label="Sampai" basis="16%"><input type="date" value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <button onClick={run} style={btn('#28a745')} data-testid="ut-run">Tampilkan</button>
      {res && (
        <>
          <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '12px 0' }}>
            <Kpi testid="ut-cap" label="Kapasitas" value={`${res.totals.capacityHours} jam`} /><Kpi testid="ut-plan" label="Terencana" value={`${res.totals.plannedHours} jam`} /><Kpi testid="ut-act" label="Aktual (disetujui)" value={`${res.totals.actualHours} jam`} /><Kpi testid="ut-util" label="Utilisasi" value={pctTxt(res.totals.utilizationPct)} /><Kpi testid="ut-cost" label="Biaya tenaga kerja" value={rp(res.totals.actualCost)} />
          </div>
          <table style={tableStyle} data-testid="util-table">
            <thead><tr><th style={headCell}>Sumber daya</th><th style={headCell}>Kapasitas</th><th style={headCell}>Terencana</th><th style={headCell}>Aktual</th><th style={headCell}>Utilisasi</th><th style={headCell}>Aktual vs rencana</th><th style={headCell}>Biaya</th><th style={headCell}>Per proyek</th></tr></thead>
            <tbody>{res.rows.map((r) => <tr key={r.id}><td style={cell}>{r.name}</td><td style={cell}>{r.capacityHours}</td><td style={cell}>{r.plannedHours}</td><td style={cell}>{r.actualHours}</td><td style={cell}>{pctTxt(r.utilizationPct)}</td><td style={cell}>{r.plannedHours > 0 ? pctTxt(r.planVsActualPct) : '-'}</td><td style={{ ...cell, textAlign: 'right' }}>{rp(r.actualCost)}</td><td style={{ ...cell, fontSize: '12px' }}>{Object.entries(r.byProject || {}).map(([k, v]) => `${k}: ${v} jam`).join(' · ')}</td></tr>)}
              {res.rows.length === 0 && <tr><td style={cell} colSpan={8}>Tidak ada data.</td></tr>}</tbody>
          </table>
        </>
      )}
    </div>
  );
}
