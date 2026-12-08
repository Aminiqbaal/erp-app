import React, { useState, useEffect, useMemo } from 'react';
import { api } from '../api';
import { StatusBadge, btn, TabBar, Field, inputStyle, panel, isHRRole, isApproverRole, rupiah, fmtDate, todayStr } from '../components/hrShared';

const EMP_STATUS = [['permanent', 'Tetap'], ['contract', 'Kontrak'], ['probation', 'Probation'], ['intern', 'Magang']];
const PTKP = ['TK/0', 'TK/1', 'TK/2', 'TK/3', 'K/0', 'K/1', 'K/2', 'K/3'];
const DOC_SUGGEST = ['KTP', 'NPWP', 'Ijazah', 'CV', 'Pas Foto', 'Kartu Keluarga', 'Rekening Bank', 'BPJS Kesehatan', 'BPJS Ketenagakerjaan', 'Surat Keterangan Sehat', 'SKCK'];
const CHANGE_TYPES = {
  promotion: ['Promosi', ['position', 'baseSalary', 'supervisorId']],
  transfer: ['Mutasi', ['departmentId', 'supervisorId', 'position']],
  status_change: ['Perubahan status kerja', ['employmentStatus', 'endDate']],
  salary_change: ['Perubahan gaji pokok', ['baseSalary']],
  position_change: ['Perubahan jabatan', ['position']],
};
const FIELD_LABEL = { position: 'Jabatan baru', baseSalary: 'Gaji pokok baru', supervisorId: 'Atasan baru', departmentId: 'Departemen baru', employmentStatus: 'Status kerja baru', endDate: 'Tanggal berakhir kontrak' };
const ROLE_OPTIONS = [['', '— tidak diubah —'], ['admin', 'Admin'], ['manager', 'Manager'], ['staff', 'Staff'], ['karyawan', 'Karyawan']];
const statusLabel = (v) => EMP_STATUS.find(([k]) => k === v)?.[1] || v;

const emptyEmp = () => ({
  fullName: '', email: '', phone: '', nik: '', birthDate: '', gender: '', address: '', maritalStatus: 'TK/0', npwp: '',
  bank: { name: '', account: '', holder: '' }, departmentId: '', position: '', employmentStatus: 'permanent', joinDate: todayStr(),
  endDate: '', supervisorId: '', userId: '', shiftId: '',
  salary: { baseSalary: '0', allowances: [], fixedDeductions: [], overtimeEligible: false }, documents: [],
});

const fromEmp = (e) => ({
  ...emptyEmp(), ...e,
  bank: { name: '', account: '', holder: '', ...(e.bank || {}) },
  salary: {
    baseSalary: String(e.salary?.baseSalary ?? 0),
    allowances: (e.salary?.allowances || []).map((l) => ({ name: l.name, amount: String(l.amount) })),
    fixedDeductions: (e.salary?.fixedDeductions || []).map((l) => ({ name: l.name, amount: String(l.amount) })),
    overtimeEligible: !!e.salary?.overtimeEligible,
  },
  documents: (e.documents || []).map((d) => ({ type: d.type, note: d.note || '', verified: !!d.verified })),
});

const toPayload = (f) => ({
  fullName: f.fullName, email: f.email, phone: f.phone, nik: f.nik, birthDate: f.birthDate, gender: f.gender, address: f.address,
  maritalStatus: f.maritalStatus, npwp: f.npwp, bank: f.bank, departmentId: f.departmentId, position: f.position,
  employmentStatus: f.employmentStatus, joinDate: f.joinDate, endDate: f.endDate, supervisorId: f.supervisorId, userId: f.userId, shiftId: f.shiftId,
  salary: {
    baseSalary: Number(f.salary.baseSalary) || 0,
    allowances: f.salary.allowances.map((l) => ({ name: l.name, amount: Number(l.amount) || 0 })),
    fixedDeductions: f.salary.fixedDeductions.map((l) => ({ name: l.name, amount: Number(l.amount) || 0 })),
    overtimeEligible: f.salary.overtimeEligible,
  },
  documents: f.documents,
});

/** Editor daftar komponen (tunjangan / potongan): [{name, amount}] */
function LinesEditor({ title, lines, onChange, disabled }) {
  const set = (i, patch) => onChange(lines.map((l, j) => (j === i ? { ...l, ...patch } : l)));
  return (
    <div style={{ flexBasis: '48%', flexGrow: 1, minWidth: '260px' }}>
      <b style={{ fontSize: '13px' }}>{title}</b>
      {lines.map((l, i) => (
        <div key={i} style={{ display: 'flex', gap: '6px', marginTop: '5px' }}>
          <input placeholder="Nama komponen" value={l.name} disabled={disabled} onChange={(e) => set(i, { name: e.target.value })} style={{ ...inputStyle, flex: 2 }} />
          <input type="number" min="0" placeholder="Nominal" value={l.amount} disabled={disabled} onChange={(e) => set(i, { amount: e.target.value })} style={{ ...inputStyle, flex: 1 }} />
          {!disabled && <button type="button" onClick={() => onChange(lines.filter((_, j) => j !== i))} style={btn('#dc3545')}>✕</button>}
        </div>
      ))}
      {!disabled && <button type="button" onClick={() => onChange([...lines, { name: '', amount: '' }])} style={{ ...btn('#6c757d'), marginTop: '6px' }}>+ Tambah</button>}
    </div>
  );
}

export default function EmployeeModule({ role }) {
  const isHR = isHRRole(role);
  const isApprover = isApproverRole(role);
  const [tab, setTab] = useState('list');
  const [emps, setEmps] = useState([]);
  const [depts, setDepts] = useState([]);
  const [users, setUsers] = useState([]);
  const [shifts, setShifts] = useState([]);
  const [changes, setChanges] = useState([]);
  const [loading, setLoading] = useState(true);
  const [filter, setFilter] = useState('all');
  const [search, setSearch] = useState('');
  const [form, setForm] = useState(null); // null = tertutup
  const [editingId, setEditingId] = useState(null);
  const [detail, setDetail] = useState(null);
  const [history, setHistory] = useState([]);
  const [saving, setSaving] = useState(false);

  const loadAll = async () => {
    const [e, d, u, s, c] = await Promise.allSettled([
      api.get('/employees'), api.get('/departments'), isHR ? api.get('/users') : Promise.resolve([]), api.get('/shifts'),
      isHR || isApprover ? api.get('/employee-changes') : Promise.resolve([]),
    ]);
    if (e.status === 'fulfilled') setEmps(e.value);
    if (d.status === 'fulfilled') setDepts(d.value);
    if (u.status === 'fulfilled') setUsers(u.value);
    if (s.status === 'fulfilled') setShifts(s.value);
    if (c.status === 'fulfilled') setChanges(c.value);
    setLoading(false);
  };
  useEffect(() => {
    loadAll();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const deptName = (id) => depts.find((d) => d.id === id)?.name || '-';
  const empName = (id) => emps.find((e) => e.id === id)?.fullName || '-';

  const act = async (fn, okMsg) => {
    try {
      await fn();
      if (okMsg) alert(okMsg);
      await loadAll();
      return true;
    } catch (error) {
      alert(error.message);
      return false;
    }
  };

  /* ---------------- daftar & form ---------------- */
  const q = search.trim().toLowerCase();
  const shown = emps.filter((e) => (filter === 'all' || e.recordStatus === filter) &&
    (!q || [e.fullName, e.employeeNo, e.position, e.email].some((v) => (v || '').toLowerCase().includes(q))));

  const openNew = () => { setEditingId(null); setForm(emptyEmp()); setDetail(null); };
  const openEdit = (e) => { setEditingId(e.id); setForm(fromEmp(e)); setDetail(null); };
  const openDetail = async (e) => {
    setDetail(e);
    setForm(null);
    try { setHistory(await api.get(`/employees/${e.id}/history`)); } catch { setHistory([]); }
  };
  const set = (k, v) => setForm((f) => ({ ...f, [k]: v }));
  const setSal = (k, v) => setForm((f) => ({ ...f, salary: { ...f.salary, [k]: v } }));
  const setBank = (k, v) => setForm((f) => ({ ...f, bank: { ...f.bank, [k]: v } }));

  const locked = editingId && form?.recordStatus === 'active'; // field kepegawaian terkunci → Perubahan Data

  const save = async (ev) => {
    ev.preventDefault();
    setSaving(true);
    try {
      if (editingId) await api.put(`/employees/${editingId}`, toPayload(form));
      else await api.post('/employees', toPayload(form));
      setForm(null);
      await loadAll();
      alert('Data karyawan tersimpan.');
    } catch (error) {
      alert(error.message);
    } finally {
      setSaving(false);
    }
  };

  const submitEmp = (e) => act(() => api.post(`/employees/${e.id}/submit`, {}), 'Data diajukan untuk persetujuan.');
  const approveEmp = (e) => window.confirm(`Setujui & aktifkan ${e.fullName}?`) && act(() => api.post(`/employees/${e.id}/approve`, {}), 'Karyawan diaktifkan.');
  const rejectEmp = (e) => {
    const note = window.prompt(`Alasan menolak data ${e.fullName}:`);
    if (note === null) return;
    if (!note.trim()) return alert('Alasan wajib diisi.');
    act(() => api.post(`/employees/${e.id}/reject`, { note }));
  };
  const deactivate = (e) => {
    const exitDate = window.prompt(`Tanggal keluar ${e.fullName} (YYYY-MM-DD):`, todayStr());
    if (exitDate === null) return;
    const reason = window.prompt('Alasan keluar (resign/PHK/habis kontrak):');
    if (reason === null) return;
    const deactivateUser = e.userId ? window.confirm('Nonaktifkan juga akun login karyawan ini?') : false;
    act(() => api.post(`/employees/${e.id}/deactivate`, { exitDate, reason, deactivateUser }), 'Karyawan dinonaktifkan.');
  };
  const importUsers = async () => {
    if (!window.confirm('Buat data karyawan aktif dari semua user ber-role Karyawan yang belum tertaut?')) return;
    try {
      const r = await api.post('/employees/import-users', {});
      alert(`${r.created} karyawan dibuat, ${r.skipped} dilewati.`);
      loadAll();
    } catch (error) { alert(error.message); }
  };

  const linkedIds = new Set(emps.filter((e) => e.userId && e.id !== editingId).map((e) => e.userId));
  const linkable = users.filter((u) => u.status === 'active' && !linkedIds.has(u.id));

  /* ---------------- departemen ---------------- */
  const [deptForm, setDeptForm] = useState(null);
  const saveDept = async (ev) => {
    ev.preventDefault();
    const ok = await act(() => (deptForm.id ? api.put(`/departments/${deptForm.id}`, deptForm) : api.post('/departments', deptForm)));
    if (ok) setDeptForm(null);
  };
  const delDept = (d) => window.confirm(`Hapus departemen ${d.name}?`) && act(() => api.del(`/departments/${d.id}`));

  /* ---------------- struktur organisasi ---------------- */
  const orgTree = useMemo(() => {
    const active = emps.filter((e) => e.recordStatus === 'active');
    const groups = {};
    active.forEach((e) => { (groups[e.departmentId || ''] ||= []).push(e); });
    const render = (list, e, depth, seen) => {
      if (seen.has(e.id)) return null;
      seen.add(e.id);
      const kids = list.filter((x) => x.supervisorId === e.id);
      return (
        <div key={e.id} style={{ marginLeft: depth * 22, borderLeft: depth ? '2px solid #ddd' : 'none', paddingLeft: depth ? 10 : 0, margin: '4px 0' }}>
          <span style={{ fontWeight: depth === 0 ? 'bold' : 'normal' }}>{e.fullName}</span>{' '}
          <span style={{ color: '#666', fontSize: '12px' }}>— {e.position} ({e.employeeNo})</span>
          {kids.map((k) => render(list, k, depth + 1, seen))}
        </div>
      );
    };
    return Object.entries(groups).map(([deptId, list]) => {
      const ids = new Set(list.map((e) => e.id));
      const seen = new Set();
      const roots = list.filter((e) => !e.supervisorId || !ids.has(e.supervisorId));
      return (
        <div key={deptId} style={{ border: '1px solid #ddd', borderRadius: '6px', padding: '10px 14px', marginBottom: '10px', background: '#fff' }}>
          <b>{deptId ? deptName(deptId) : 'Tanpa departemen'}</b> <span style={{ color: '#888', fontSize: '12px' }}>({list.length} orang)</span>
          {roots.map((r) => render(list, r, 0, seen))}
        </div>
      );
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [emps, depts]);

  /* ---------------- perubahan data ---------------- */
  const [chForm, setChForm] = useState(null);
  const newChange = () => setChForm({ employeeId: '', type: 'promotion', effectiveDate: todayStr(), reason: '', changes: {}, roleName: '' });
  const chEmp = chForm ? emps.find((e) => e.id === chForm.employeeId) : null;
  const saveChange = async (ev) => {
    ev.preventDefault();
    const changes2 = {};
    Object.entries(chForm.changes).forEach(([k, v]) => { changes2[k] = k === 'baseSalary' ? Number(v) : v; });
    const ok = await act(() => api.post('/employee-changes', { ...chForm, changes: changes2 }), 'Perubahan diajukan untuk persetujuan.');
    if (ok) setChForm(null);
  };
  const approveChange = (c) => window.confirm(`Setujui ${CHANGE_TYPES[c.type]?.[0]} untuk ${c.employeeName}?`) && act(() => api.post(`/employee-changes/${c.id}/approve`, {}), 'Perubahan diterapkan.');
  const rejectChange = (c) => {
    const note = window.prompt('Alasan menolak:');
    if (note === null) return;
    if (!note.trim()) return alert('Alasan wajib diisi.');
    act(() => api.post(`/employee-changes/${c.id}/reject`, { note }));
  };
  const fmtVal = (k, v) => (k === 'baseSalary' ? rupiah(v) : k === 'departmentId' ? deptName(v) : k === 'supervisorId' ? (v ? empName(v) : '(tanpa atasan)') : k === 'employmentStatus' ? statusLabel(v) : v || '-');

  const pendingChanges = changes.filter((c) => c.status === 'pending').length;
  const tabs = [['list', 'Master Karyawan'], ['dept', 'Departemen'], ['org', 'Struktur Organisasi']];
  if (isHR || isApprover) tabs.push(['changes', `Perubahan Data${pendingChanges ? ` (${pendingChanges})` : ''}`]);

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <h2 style={{ color: '#000', marginTop: 0 }}>Employee Database</h2>
      <TabBar tabs={tabs} value={tab} onChange={setTab} />

      {tab === 'list' && (
        <>
          <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', alignItems: 'center' }}>
            <input placeholder="Cari nama / nomor / jabatan..." value={search} onChange={(e) => setSearch(e.target.value)} style={{ padding: '7px', width: '260px' }} />
            <select value={filter} onChange={(e) => setFilter(e.target.value)} style={{ padding: '7px' }} aria-label="Filter status data">
              <option value="all">Semua status</option>
              <option value="draft">Draft</option>
              <option value="pending_approval">Menunggu persetujuan</option>
              <option value="active">Aktif</option>
              <option value="inactive">Nonaktif</option>
            </select>
            {isHR && (
              <span style={{ marginLeft: 'auto', display: 'flex', gap: '8px' }}>
                <button onClick={importUsers} style={btn('#6c757d')}>⬇ Impor dari user Karyawan</button>
                <button onClick={openNew} style={{ ...btn('#007bff'), fontWeight: 'bold' }}>➕ Tambah Karyawan</button>
              </span>
            )}
          </div>

          {form && (
            <form onSubmit={save} style={panel} data-testid="emp-form">
              <h3 style={{ marginTop: 0 }}>{editingId ? `Edit ${form.employeeNo || 'Karyawan'}` : 'Karyawan Baru'}</h3>
              {locked && <div style={{ background: '#fff3cd', padding: '8px 12px', borderRadius: '4px', marginBottom: '10px', fontSize: '13px' }}>Karyawan aktif: jabatan, departemen, atasan, status kerja, tanggal, dan gaji dikunci. Ubah lewat tab <b>Perubahan Data</b> (perlu persetujuan).</div>}
              {form.rejectionNote && <div style={{ background: '#f8d7da', padding: '8px 12px', borderRadius: '4px', marginBottom: '10px', fontSize: '13px' }}>Ditolak: {form.rejectionNote}</div>}

              <b>Data Pribadi</b>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px', margin: '8px 0 14px' }}>
                <Field label="Nama lengkap *" basis="31%"><input required value={form.fullName} onChange={(e) => set('fullName', e.target.value)} style={inputStyle} /></Field>
                <Field label="Email"><input value={form.email} onChange={(e) => set('email', e.target.value)} style={inputStyle} /></Field>
                <Field label="Telepon"><input value={form.phone} onChange={(e) => set('phone', e.target.value)} style={inputStyle} /></Field>
                <Field label="NIK (KTP)"><input value={form.nik} onChange={(e) => set('nik', e.target.value)} style={inputStyle} /></Field>
                <Field label="Tanggal lahir"><input type="date" value={form.birthDate} onChange={(e) => set('birthDate', e.target.value)} style={inputStyle} /></Field>
                <Field label="Jenis kelamin">
                  <select value={form.gender} onChange={(e) => set('gender', e.target.value)} style={inputStyle}><option value="">-</option><option>Laki-laki</option><option>Perempuan</option></select>
                </Field>
                <Field label="Status PTKP"><select value={form.maritalStatus} onChange={(e) => set('maritalStatus', e.target.value)} style={inputStyle}>{PTKP.map((p) => <option key={p}>{p}</option>)}</select></Field>
                <Field label="NPWP"><input value={form.npwp} onChange={(e) => set('npwp', e.target.value)} style={inputStyle} /></Field>
                <Field label="Alamat" basis="48%"><input value={form.address} onChange={(e) => set('address', e.target.value)} style={inputStyle} /></Field>
              </div>

              <b>Kepegawaian</b>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px', margin: '8px 0 14px' }}>
                <Field label="Jabatan *"><input required disabled={locked} value={form.position} onChange={(e) => set('position', e.target.value)} style={inputStyle} /></Field>
                <Field label="Departemen">
                  <select disabled={locked} value={form.departmentId} onChange={(e) => set('departmentId', e.target.value)} style={inputStyle}>
                    <option value="">-</option>{depts.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}
                  </select>
                </Field>
                <Field label="Status kerja">
                  <select disabled={locked} value={form.employmentStatus} onChange={(e) => set('employmentStatus', e.target.value)} style={inputStyle}>{EMP_STATUS.map(([v, l]) => <option key={v} value={v}>{l}</option>)}</select>
                </Field>
                <Field label="Tanggal masuk *"><input type="date" required disabled={locked} value={form.joinDate} onChange={(e) => set('joinDate', e.target.value)} style={inputStyle} /></Field>
                <Field label="Tanggal berakhir (kontrak)"><input type="date" disabled={locked} value={form.endDate} onChange={(e) => set('endDate', e.target.value)} style={inputStyle} /></Field>
                <Field label="Atasan langsung">
                  <select disabled={locked} value={form.supervisorId} onChange={(e) => set('supervisorId', e.target.value)} style={inputStyle}>
                    <option value="">-</option>{emps.filter((x) => x.id !== editingId && x.recordStatus !== 'inactive').map((x) => <option key={x.id} value={x.id}>{x.fullName} — {x.position}</option>)}
                  </select>
                </Field>
                <Field label="Akun login tertaut">
                  <select value={form.userId} onChange={(e) => set('userId', e.target.value)} style={inputStyle}>
                    <option value="">(belum ditautkan)</option>
                    {form.userId && !linkable.some((u) => u.id === form.userId) && <option value={form.userId}>(akun saat ini)</option>}
                    {linkable.map((u) => <option key={u.id} value={u.id}>{u.name || u.email} — {u.email}</option>)}
                  </select>
                </Field>
                <Field label="Shift default">
                  <select value={form.shiftId} onChange={(e) => set('shiftId', e.target.value)} style={inputStyle}>
                    <option value="">(tanpa shift)</option>{shifts.map((s) => <option key={s.id} value={s.id}>{s.name} ({s.startTime}-{s.endTime})</option>)}
                  </select>
                </Field>
              </div>

              <b>Struktur Gaji & Rekening</b>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px', margin: '8px 0 14px' }}>
                <Field label="Gaji pokok (Rp)"><input type="number" min="0" disabled={locked} value={form.salary.baseSalary} onChange={(e) => setSal('baseSalary', e.target.value)} style={inputStyle} /></Field>
                <Field label="Berhak lembur">
                  <label style={{ fontSize: '13px' }}><input type="checkbox" disabled={locked} checked={form.salary.overtimeEligible} onChange={(e) => setSal('overtimeEligible', e.target.checked)} /> ya</label>
                </Field>
                <LinesEditor title="Tunjangan tetap" lines={form.salary.allowances} disabled={locked} onChange={(l) => setSal('allowances', l)} />
                <LinesEditor title="Potongan tetap" lines={form.salary.fixedDeductions} disabled={locked} onChange={(l) => setSal('fixedDeductions', l)} />
                <Field label="Bank"><input value={form.bank.name} onChange={(e) => setBank('name', e.target.value)} style={inputStyle} /></Field>
                <Field label="No. rekening"><input value={form.bank.account} onChange={(e) => setBank('account', e.target.value)} style={inputStyle} /></Field>
                <Field label="Atas nama"><input value={form.bank.holder} onChange={(e) => setBank('holder', e.target.value)} style={inputStyle} /></Field>
              </div>

              <b>Dokumen Pendukung</b>
              <datalist id="doc-types">{DOC_SUGGEST.map((d) => <option key={d} value={d} />)}</datalist>
              {form.documents.map((d, i) => (
                <div key={i} style={{ display: 'flex', gap: '8px', marginTop: '6px', alignItems: 'center' }}>
                  <input list="doc-types" placeholder="Jenis dokumen" value={d.type} onChange={(e) => set('documents', form.documents.map((x, j) => (j === i ? { ...x, type: e.target.value } : x)))} style={{ ...inputStyle, width: '220px' }} />
                  <input placeholder="Catatan" value={d.note} onChange={(e) => set('documents', form.documents.map((x, j) => (j === i ? { ...x, note: e.target.value } : x)))} style={{ ...inputStyle, width: '260px' }} />
                  <label style={{ fontSize: '13px', whiteSpace: 'nowrap' }}><input type="checkbox" checked={d.verified} onChange={(e) => set('documents', form.documents.map((x, j) => (j === i ? { ...x, verified: e.target.checked } : x)))} /> terverifikasi</label>
                  <button type="button" onClick={() => set('documents', form.documents.filter((_, j) => j !== i))} style={btn('#dc3545')}>✕</button>
                </div>
              ))}
              <button type="button" onClick={() => set('documents', [...form.documents, { type: '', note: '', verified: false }])} style={{ ...btn('#6c757d'), marginTop: '8px' }}>+ Tambah dokumen</button>

              <div style={{ display: 'flex', gap: '10px', marginTop: '16px' }}>
                <button type="submit" disabled={saving} style={{ ...btn('#007bff'), padding: '9px 18px', fontWeight: 'bold' }}>{saving ? 'Menyimpan...' : 'Simpan'}</button>
                <button type="button" onClick={() => setForm(null)} style={{ ...btn('#6c757d'), padding: '9px 18px' }}>Batal</button>
              </div>
            </form>
          )}

          {detail && (
            <div style={panel} data-testid="emp-detail">
              <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
                <h3 style={{ margin: 0 }}>{detail.fullName} <span style={{ color: '#888', fontSize: '13px' }}>{detail.employeeNo}</span></h3>
                <StatusBadge status={detail.recordStatus} />
                <button onClick={() => setDetail(null)} style={{ ...btn('#6c757d'), marginLeft: 'auto' }}>Tutup</button>
              </div>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '6px 30px', margin: '10px 0', fontSize: '13px' }}>
                <span>Jabatan: <b>{detail.position}</b></span><span>Departemen: <b>{deptName(detail.departmentId)}</b></span>
                <span>Status kerja: <b>{statusLabel(detail.employmentStatus)}</b></span><span>Masuk: <b>{fmtDate(detail.joinDate)}</b></span>
                <span>Atasan: <b>{detail.supervisorId ? empName(detail.supervisorId) : '-'}</b></span><span>Akun login: <b>{detail.userId ? 'tertaut' : 'belum'}</b></span>
                {detail.salary && <span>Gaji pokok: <b>{rupiah(detail.salary.baseSalary)}</b></span>}
                {detail.bank?.account && <span>Rekening: <b>{detail.bank.name} {detail.bank.account}</b></span>}
              </div>
              <b style={{ fontSize: '13px' }}>Histori Kepegawaian</b>
              <div style={{ marginTop: '6px' }}>
                {history.length === 0 ? <div style={{ color: '#888', fontSize: '13px' }}>Belum ada histori.</div> : history.map((h2) => (
                  <div key={h2.id} style={{ borderLeft: '3px solid #d32f2f', padding: '2px 0 2px 10px', margin: '6px 0', fontSize: '13px' }}>
                    <b>{fmtDate(h2.date)}</b> — {h2.title} <span style={{ color: '#888' }}>({h2.byEmail})</span>
                  </div>
                ))}
              </div>
            </div>
          )}

          <table border="1" cellPadding="8" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px', marginTop: '12px' }}>
            <thead><tr style={{ background: '#eee' }}><th>No</th><th>Nama</th><th>Jabatan</th><th>Departemen</th><th>Atasan</th><th>Status Kerja</th><th>Status Data</th><th>Aksi</th></tr></thead>
            <tbody>
              {loading ? <tr><td colSpan={8} style={{ textAlign: 'center' }}>Memuat...</td></tr>
                : shown.length === 0 ? <tr><td colSpan={8} style={{ textAlign: 'center' }}>Belum ada data karyawan.</td></tr>
                : shown.map((e) => (
                  <tr key={e.id} style={{ opacity: e.recordStatus === 'inactive' ? 0.55 : 1 }}>
                    <td>{e.employeeNo}</td>
                    <td><b>{e.fullName}</b>{e.rejectionNote && e.recordStatus === 'draft' ? <div style={{ fontSize: '11px', color: '#a94442' }}>ditolak: {e.rejectionNote}</div> : null}</td>
                    <td>{e.position}</td><td>{deptName(e.departmentId)}</td><td>{e.supervisorId ? empName(e.supervisorId) : '-'}</td>
                    <td>{statusLabel(e.employmentStatus)}</td><td><StatusBadge status={e.recordStatus} /></td>
                    <td style={{ whiteSpace: 'nowrap' }}>
                      <button onClick={() => openDetail(e)} style={btn('#17a2b8')}>Detail</button>
                      {isHR && (e.recordStatus === 'draft' || e.recordStatus === 'active') && <button onClick={() => openEdit(e)} style={btn('#ffc107', '#000')}>Edit</button>}
                      {isHR && e.recordStatus === 'draft' && <button onClick={() => submitEmp(e)} style={btn('#007bff')}>Ajukan</button>}
                      {isApprover && e.recordStatus === 'pending_approval' && (<><button onClick={() => approveEmp(e)} style={btn('#28a745')}>Setujui</button><button onClick={() => rejectEmp(e)} style={btn('#dc3545')}>Tolak</button></>)}
                      {isHR && e.recordStatus === 'active' && <button onClick={() => deactivate(e)} style={btn('#6c757d')}>Nonaktifkan</button>}
                    </td>
                  </tr>
                ))}
            </tbody>
          </table>
        </>
      )}

      {tab === 'dept' && (
        <>
          {isHR && <button onClick={() => setDeptForm({ name: '', code: '', headEmployeeId: '', description: '' })} style={{ ...btn('#007bff'), fontWeight: 'bold' }}>➕ Tambah Departemen</button>}
          {deptForm && (
            <form onSubmit={saveDept} style={panel}>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px' }}>
                <Field label="Nama departemen *"><input required value={deptForm.name} onChange={(e) => setDeptForm({ ...deptForm, name: e.target.value })} style={inputStyle} /></Field>
                <Field label="Kode"><input value={deptForm.code} onChange={(e) => setDeptForm({ ...deptForm, code: e.target.value })} style={inputStyle} /></Field>
                <Field label="Kepala departemen">
                  <select value={deptForm.headEmployeeId} onChange={(e) => setDeptForm({ ...deptForm, headEmployeeId: e.target.value })} style={inputStyle}>
                    <option value="">-</option>{emps.filter((x) => x.recordStatus === 'active').map((x) => <option key={x.id} value={x.id}>{x.fullName}</option>)}
                  </select>
                </Field>
                <Field label="Deskripsi" basis="100%"><input value={deptForm.description} onChange={(e) => setDeptForm({ ...deptForm, description: e.target.value })} style={inputStyle} /></Field>
              </div>
              <div style={{ marginTop: '12px' }}><button type="submit" style={{ ...btn('#007bff'), padding: '8px 16px' }}>Simpan</button><button type="button" onClick={() => setDeptForm(null)} style={{ ...btn('#6c757d'), padding: '8px 16px' }}>Batal</button></div>
            </form>
          )}
          <table border="1" cellPadding="8" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px', marginTop: '12px' }}>
            <thead><tr style={{ background: '#eee' }}><th>Kode</th><th>Departemen</th><th>Kepala</th><th>Karyawan Aktif</th><th>Aksi</th></tr></thead>
            <tbody>
              {depts.length === 0 ? <tr><td colSpan={5} style={{ textAlign: 'center' }}>Belum ada departemen.</td></tr> : depts.map((d) => (
                <tr key={d.id}>
                  <td>{d.code || '-'}</td><td><b>{d.name}</b><div style={{ fontSize: '11px', color: '#777' }}>{d.description}</div></td>
                  <td>{d.headEmployeeId ? empName(d.headEmployeeId) : '-'}</td>
                  <td style={{ textAlign: 'center' }}>{emps.filter((e) => e.departmentId === d.id && e.recordStatus === 'active').length}</td>
                  <td>{isHR && (<><button onClick={() => setDeptForm({ ...d })} style={btn('#ffc107', '#000')}>Edit</button><button onClick={() => delDept(d)} style={btn('#dc3545')}>Hapus</button></>)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}

      {tab === 'org' && <div data-testid="org-tree">{orgTree.length === 0 ? <div style={{ color: '#888' }}>Belum ada karyawan aktif.</div> : orgTree}</div>}

      {tab === 'changes' && (
        <>
          {isHR && <button onClick={newChange} style={{ ...btn('#007bff'), fontWeight: 'bold' }}>➕ Ajukan Perubahan Data</button>}
          {chForm && (
            <form onSubmit={saveChange} style={panel} data-testid="change-form">
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px' }}>
                <Field label="Karyawan *">
                  <select required value={chForm.employeeId} onChange={(e) => setChForm({ ...chForm, employeeId: e.target.value, changes: {}, roleName: '' })} style={inputStyle}>
                    <option value="">-- pilih --</option>{emps.filter((x) => x.recordStatus === 'active').map((x) => <option key={x.id} value={x.id}>{x.employeeNo} — {x.fullName}</option>)}
                  </select>
                </Field>
                <Field label="Jenis perubahan">
                  <select value={chForm.type} onChange={(e) => setChForm({ ...chForm, type: e.target.value, changes: {} })} style={inputStyle}>{Object.entries(CHANGE_TYPES).map(([k, [l]]) => <option key={k} value={k}>{l}</option>)}</select>
                </Field>
                <Field label="Tanggal efektif"><input type="date" required value={chForm.effectiveDate} onChange={(e) => setChForm({ ...chForm, effectiveDate: e.target.value })} style={inputStyle} /></Field>
                {CHANGE_TYPES[chForm.type][1].map((k) => (
                  <Field key={k} label={FIELD_LABEL[k]}>
                    {k === 'departmentId' ? (
                      <select value={chForm.changes[k] ?? ''} onChange={(e) => setChForm({ ...chForm, changes: { ...chForm.changes, [k]: e.target.value } })} style={inputStyle}><option value="">(tidak diubah)</option>{depts.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}</select>
                    ) : k === 'supervisorId' ? (
                      <select value={chForm.changes[k] ?? '__keep'} onChange={(e) => { const { [k]: _drop, ...rest } = chForm.changes; setChForm({ ...chForm, changes: e.target.value === '__keep' ? rest : { ...rest, [k]: e.target.value } }); }} style={inputStyle}>
                        <option value="__keep">(tidak diubah)</option><option value="">(tanpa atasan)</option>{emps.filter((x) => x.recordStatus === 'active' && x.id !== chForm.employeeId).map((x) => <option key={x.id} value={x.id}>{x.fullName}</option>)}
                      </select>
                    ) : k === 'employmentStatus' ? (
                      <select value={chForm.changes[k] ?? ''} onChange={(e) => setChForm({ ...chForm, changes: { ...chForm.changes, [k]: e.target.value } })} style={inputStyle}><option value="">(tidak diubah)</option>{EMP_STATUS.map(([v, l]) => <option key={v} value={v}>{l}</option>)}</select>
                    ) : (
                      <input type={k === 'baseSalary' ? 'number' : k === 'endDate' ? 'date' : 'text'} value={chForm.changes[k] ?? ''} onChange={(e) => { const { [k]: _d, ...rest } = chForm.changes; setChForm({ ...chForm, changes: e.target.value === '' && k !== 'endDate' ? rest : { ...rest, [k]: e.target.value } }); }} style={inputStyle} />
                    )}
                    {chEmp && <div style={{ fontSize: '11px', color: '#777' }}>sekarang: {fmtVal(k, k === 'baseSalary' ? chEmp.salary?.baseSalary : chEmp[k])}</div>}
                  </Field>
                ))}
                {chEmp?.userId && (
                  <Field label="Ubah role akun login (opsional)">
                    <select value={chForm.roleName} onChange={(e) => setChForm({ ...chForm, roleName: e.target.value })} style={inputStyle}>{ROLE_OPTIONS.map(([v, l]) => <option key={v} value={v}>{l}</option>)}</select>
                    <div style={{ fontSize: '11px', color: '#777' }}>Hanya Super Admin yang dapat menyetujui perubahan role.</div>
                  </Field>
                )}
                <Field label="Alasan *" basis="100%"><input required value={chForm.reason} onChange={(e) => setChForm({ ...chForm, reason: e.target.value })} style={inputStyle} /></Field>
              </div>
              <div style={{ marginTop: '12px' }}><button type="submit" style={{ ...btn('#007bff'), padding: '8px 16px' }}>Ajukan</button><button type="button" onClick={() => setChForm(null)} style={{ ...btn('#6c757d'), padding: '8px 16px' }}>Batal</button></div>
            </form>
          )}
          <table border="1" cellPadding="8" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px', marginTop: '12px' }}>
            <thead><tr style={{ background: '#eee' }}><th>Karyawan</th><th>Jenis</th><th>Efektif</th><th>Perubahan</th><th>Alasan</th><th>Status</th><th>Aksi</th></tr></thead>
            <tbody>
              {changes.length === 0 ? <tr><td colSpan={7} style={{ textAlign: 'center' }}>Belum ada perubahan data.</td></tr> : changes.map((c) => (
                <tr key={c.id} style={{ verticalAlign: 'top' }}>
                  <td><b>{c.employeeName}</b><div style={{ fontSize: '11px', color: '#777' }}>{c.employeeNo}</div></td>
                  <td>{CHANGE_TYPES[c.type]?.[0] || c.type}</td><td>{fmtDate(c.effectiveDate)}</td>
                  <td>{Object.keys(c.to || {}).map((k) => <div key={k}>{FIELD_LABEL[k]?.replace(' baru', '') || k}: {fmtVal(k, c.from?.[k])} → <b>{fmtVal(k, c.to[k])}</b></div>)}{c.roleName ? <div>Role akun → <b>{c.roleName}</b></div> : null}</td>
                  <td>{c.reason}{c.decisionNote ? <div style={{ fontSize: '11px', color: '#a94442' }}>ditolak: {c.decisionNote}</div> : null}</td>
                  <td><StatusBadge status={c.status} /></td>
                  <td>{c.status === 'pending' && isApprover && (<><button onClick={() => approveChange(c)} style={btn('#28a745')}>Setujui</button><button onClick={() => rejectChange(c)} style={btn('#dc3545')}>Tolak</button></>)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </div>
  );
}
