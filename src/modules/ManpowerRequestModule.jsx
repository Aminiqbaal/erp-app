import React, { useState, useEffect } from 'react';
import { api } from '../api';
import { auth } from '../firebase';
import { StatusBadge, btn, Field, inputStyle, panel, isHRRole, isApproverRole, fmtDate, rupiah } from '../components/hrShared';

const REASONS = [['new', 'Posisi baru'], ['replacement', 'Penggantian'], ['expansion', 'Ekspansi']];
const TYPES = [['permanent', 'Tetap'], ['contract', 'Kontrak'], ['probation', 'Probation'], ['intern', 'Magang']];
const empty = () => ({ departmentId: '', position: '', headcount: '1', employmentType: 'permanent', reason: 'new', requirements: '', justification: '', targetDate: '', salaryMin: '', salaryMax: '' });

/**
 * Permintaan tenaga kerja: departemen mengajukan -> HR memvalidasi -> Manager/Super Admin menyetujui pembukaan posisi.
 * Permintaan yang disetujui menjadi dasar pembuatan lowongan di modul Recruitment.
 */
export default function ManpowerRequestModule({ role }) {
  const isHR = isHRRole(role);
  const isApprover = isApproverRole(role);
  const myUid = auth.currentUser?.uid;
  const [items, setItems] = useState([]);
  const [depts, setDepts] = useState([]);
  const [loading, setLoading] = useState(true);
  const [form, setForm] = useState(null);
  const [saving, setSaving] = useState(false);

  const load = async () => {
    const [a, b] = await Promise.allSettled([api.get('/manpower-requests'), api.get('/departments')]);
    if (a.status === 'fulfilled') setItems(a.value);
    if (b.status === 'fulfilled') setDepts(b.value);
    setLoading(false);
  };
  useEffect(() => { load(); }, []);

  const act = async (fn) => {
    try { await fn(); await load(); } catch (error) { alert(error.message); load(); }
  };

  const submit = async (ev) => {
    ev.preventDefault();
    setSaving(true);
    try {
      await api.post('/manpower-requests', {
        ...form, headcount: Number(form.headcount), salaryMin: Number(form.salaryMin) || 0, salaryMax: Number(form.salaryMax) || 0,
      });
      setForm(null);
      await load();
      alert('Permintaan tenaga kerja diajukan, menunggu validasi HR.');
    } catch (error) { alert(error.message); } finally { setSaving(false); }
  };

  const validate = (r) => {
    const hc = window.prompt(`Validasi ${r.requestNo}. Jumlah kebutuhan (kosongkan bila tidak diubah, saat ini ${r.headcount}):`, '');
    if (hc === null) return;
    const note = window.prompt('Catatan HR (opsional):', '') ?? '';
    act(() => api.post(`/manpower-requests/${r.id}/validate`, { headcount: Number(hc) || 0, note }));
  };
  const approve = (r) => window.confirm(`Setujui pembukaan posisi ${r.position} (${r.headcount} orang)?`) && act(() => api.post(`/manpower-requests/${r.id}/approve`, {}));
  const reject = (r) => {
    const note = window.prompt(`Alasan menolak ${r.requestNo}:`);
    if (note === null) return;
    if (!note.trim()) return alert('Alasan wajib diisi.');
    act(() => api.post(`/manpower-requests/${r.id}/reject`, { note }));
  };
  const cancel = (r) => window.confirm('Batalkan permintaan ini?') && act(() => api.post(`/manpower-requests/${r.id}/cancel`, {}));

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <div style={{ display: 'flex', alignItems: 'center' }}>
        <h2 style={{ color: '#000', margin: 0 }}>Permintaan Tenaga Kerja</h2>
        <button onClick={() => setForm(empty())} style={{ ...btn('#007bff'), marginLeft: 'auto', fontWeight: 'bold', padding: '8px 12px' }}>➕ Ajukan Kebutuhan</button>
      </div>
      <p style={{ fontSize: '13px', color: '#666' }}>Alur: departemen mengajukan → HR memvalidasi → Manager/Super Admin menyetujui pembukaan posisi → HR membuat lowongan.</p>

      {form && (
        <form onSubmit={submit} style={panel} data-testid="mpr-form">
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px' }}>
            <Field label="Departemen *">
              <select required value={form.departmentId} onChange={(e) => setForm({ ...form, departmentId: e.target.value })} style={inputStyle}><option value="">-- pilih --</option>{depts.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}</select>
            </Field>
            <Field label="Posisi *"><input required value={form.position} onChange={(e) => setForm({ ...form, position: e.target.value })} style={inputStyle} /></Field>
            <Field label="Jumlah (orang) *"><input type="number" min="1" max="50" required value={form.headcount} onChange={(e) => setForm({ ...form, headcount: e.target.value })} style={inputStyle} /></Field>
            <Field label="Jenis ikatan"><select value={form.employmentType} onChange={(e) => setForm({ ...form, employmentType: e.target.value })} style={inputStyle}>{TYPES.map(([v, l]) => <option key={v} value={v}>{l}</option>)}</select></Field>
            <Field label="Alasan"><select value={form.reason} onChange={(e) => setForm({ ...form, reason: e.target.value })} style={inputStyle}>{REASONS.map(([v, l]) => <option key={v} value={v}>{l}</option>)}</select></Field>
            <Field label="Target mulai kerja"><input type="date" value={form.targetDate} onChange={(e) => setForm({ ...form, targetDate: e.target.value })} style={inputStyle} /></Field>
            <Field label="Gaji min (Rp)"><input type="number" min="0" value={form.salaryMin} onChange={(e) => setForm({ ...form, salaryMin: e.target.value })} style={inputStyle} /></Field>
            <Field label="Gaji maks (Rp)"><input type="number" min="0" value={form.salaryMax} onChange={(e) => setForm({ ...form, salaryMax: e.target.value })} style={inputStyle} /></Field>
            <Field label="Kualifikasi" basis="100%"><textarea rows={2} value={form.requirements} onChange={(e) => setForm({ ...form, requirements: e.target.value })} style={{ ...inputStyle, fontFamily: 'inherit' }} /></Field>
            <Field label="Justifikasi kebutuhan *" basis="100%"><textarea required rows={2} value={form.justification} onChange={(e) => setForm({ ...form, justification: e.target.value })} style={{ ...inputStyle, fontFamily: 'inherit' }} /></Field>
          </div>
          <div style={{ marginTop: '12px' }}><button type="submit" disabled={saving} style={{ ...btn('#007bff'), padding: '8px 16px' }}>{saving ? 'Mengirim...' : 'Ajukan'}</button><button type="button" onClick={() => setForm(null)} style={{ ...btn('#6c757d'), padding: '8px 16px' }}>Batal</button></div>
        </form>
      )}

      <table border="1" cellPadding="8" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px', marginTop: '12px' }}>
        <thead><tr style={{ background: '#eee' }}><th>No</th><th>Departemen / Posisi</th><th>Kebutuhan</th><th>Alasan</th><th>Target</th><th>Pemohon</th><th>Status</th><th>Aksi</th></tr></thead>
        <tbody>
          {loading ? <tr><td colSpan={8} style={{ textAlign: 'center' }}>Memuat...</td></tr>
            : items.length === 0 ? <tr><td colSpan={8} style={{ textAlign: 'center' }}>Belum ada permintaan.</td></tr>
            : items.map((r) => (
              <tr key={r.id} style={{ verticalAlign: 'top' }}>
                <td>{r.requestNo}</td>
                <td><b>{r.position}</b><div style={{ fontSize: '11px', color: '#666' }}>{r.departmentName}</div>{r.salaryMax > 0 && <div style={{ fontSize: '11px', color: '#666' }}>{rupiah(r.salaryMin)} – {rupiah(r.salaryMax)}</div>}</td>
                <td style={{ textAlign: 'center' }}>{r.filled || 0} / {r.headcount}</td>
                <td>{REASONS.find(([v]) => v === r.reason)?.[1]}<div style={{ fontSize: '11px', color: '#666', maxWidth: '200px' }}>{r.justification}</div></td>
                <td>{r.targetDate ? fmtDate(r.targetDate) : '-'}</td>
                <td>{r.requestedByName}</td>
                <td><StatusBadge status={r.status} />{r.rejectionNote ? <div style={{ fontSize: '11px', color: '#a94442' }}>{r.rejectionNote}</div> : null}{r.hrNote ? <div style={{ fontSize: '11px', color: '#666' }}>HR: {r.hrNote}</div> : null}</td>
                <td style={{ whiteSpace: 'nowrap' }}>
                  {isHR && r.status === 'submitted' && <><button onClick={() => validate(r)} style={btn('#17a2b8')}>Validasi</button><button onClick={() => reject(r)} style={btn('#dc3545')}>Tolak</button></>}
                  {isApprover && r.status === 'validated' && <><button onClick={() => approve(r)} style={btn('#28a745')}>Setujui</button><button onClick={() => reject(r)} style={btn('#dc3545')}>Tolak</button></>}
                  {r.requestedBy === myUid && (r.status === 'submitted' || r.status === 'validated') && <button onClick={() => cancel(r)} style={btn('#6c757d')}>Batalkan</button>}
                </td>
              </tr>
            ))}
        </tbody>
      </table>
    </div>
  );
}
