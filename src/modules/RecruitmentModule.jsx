import React, { useState, useEffect, useMemo } from 'react';
import { api } from '../api';
import { StatusBadge, btn, TabBar, Field, inputStyle, panel, downloadCsv, fmtDate, rupiah, todayStr } from '../components/hrShared';

const STAGES = [
  ['administrative', 'Seleksi Administrasi'], ['test', 'Tes'], ['interview', 'Wawancara'], ['evaluation', 'Evaluasi'],
  ['offer', 'Penawaran'], ['accepted', 'Diterima (siap rekrut)'], ['hired', 'Direkrut'],
];
const SELECTION = ['administrative', 'test', 'interview', 'evaluation'];
const stageLabel = (s) => STAGES.find(([k]) => k === s)?.[1] || s;
const TYPES = [['permanent', 'Tetap'], ['contract', 'Kontrak'], ['probation', 'Probation'], ['intern', 'Magang']];

const avgScore = (c) => {
  const s = (c.stages || []).filter((x) => typeof x.score === 'number' && x.score > 0);
  return s.length ? Math.round((s.reduce((a, b) => a + b.score, 0) / s.length) * 10) / 10 : null;
};
const finalStatus = (c) => (c.status === 'hired' ? 'Direkrut' : c.status === 'rejected' ? `Ditolak — ${c.rejectionReason || ''}` : c.status === 'declined' ? 'Menolak penawaran' : c.status === 'hiring' ? 'Proses rekrut' : `Dalam proses: ${stageLabel(c.stage)}`);

/** Panel aksi untuk satu kandidat, sesuai tahap saat ini. */
function CandidatePanel({ c, depts, emps, onClose, reload }) {
  const [res, setRes] = useState({ result: 'pass', score: '', notes: '' });
  const [offer, setOffer] = useState({ position: c.position || '', salary: '', startDate: '', notes: '' });
  const [ans, setAns] = useState('');
  const [docs, setDocs] = useState(c.documents || []);
  const [hire, setHire] = useState({ departmentId: c.departmentId || '', position: c.offer?.position || c.position || '', employmentStatus: 'permanent', joinDate: c.offer?.startDate || todayStr(), baseSalary: String(c.offer?.salary || ''), supervisorId: '', maritalStatus: 'TK/0' });
  const [busy, setBusy] = useState(false);
  const run = async (fn, ok) => {
    setBusy(true);
    try { await fn(); if (ok) alert(ok); await reload(); } catch (error) { alert(error.message); } finally { setBusy(false); }
  };
  const active = c.status === 'active';
  const requiredMissing = docs.filter((d) => d.required && !d.received).length;

  return (
    <div style={{ ...panel, borderColor: '#d32f2f' }} data-testid="cand-panel">
      <div style={{ display: 'flex', alignItems: 'center', gap: '10px' }}>
        <h3 style={{ margin: 0 }}>{c.name} <span style={{ color: '#888', fontSize: '12px' }}>{c.candidateNo}</span></h3>
        <StatusBadge status={c.status === 'active' ? 'in_progress' : c.status} />
        <span style={{ fontSize: '13px' }}>Tahap: <b>{stageLabel(c.stage)}</b></span>
        <button onClick={onClose} style={{ ...btn('#6c757d'), marginLeft: 'auto' }}>Tutup</button>
      </div>
      <div style={{ fontSize: '13px', color: '#555', margin: '6px 0' }}>{[c.email, c.phone, c.source && `sumber: ${c.source}`, c.resumeUrl].filter(Boolean).join(' · ')}{c.expectedSalary > 0 ? ` · harapan ${rupiah(c.expectedSalary)}` : ''}</div>

      {(c.stages || []).length > 0 && (
        <table border="1" cellPadding="5" style={{ borderCollapse: 'collapse', fontSize: '12px', marginBottom: '10px' }}>
          <thead><tr style={{ background: '#eee' }}><th>Tahap</th><th>Hasil</th><th>Nilai</th><th>Catatan</th><th>Oleh</th></tr></thead>
          <tbody>{c.stages.map((s, i) => <tr key={i}><td>{stageLabel(s.stage)}</td><td>{s.result === 'pass' ? '✅ Lulus' : '❌ Tidak lulus'}</td><td>{s.score || '-'}</td><td>{s.notes}</td><td>{s.by}</td></tr>)}</tbody>
        </table>
      )}

      {active && SELECTION.includes(c.stage) && (
        <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', alignItems: 'flex-end' }}>
          <Field label={`Hasil ${stageLabel(c.stage)}`} basis="150px">
            <select value={res.result} onChange={(e) => setRes({ ...res, result: e.target.value })} style={inputStyle}><option value="pass">Lulus</option><option value="fail">Tidak lulus</option></select>
          </Field>
          <Field label="Nilai (0-100)" basis="110px"><input type="number" min="0" max="100" value={res.score} onChange={(e) => setRes({ ...res, score: e.target.value })} style={inputStyle} /></Field>
          <Field label="Catatan penilai" basis="320px"><input value={res.notes} onChange={(e) => setRes({ ...res, notes: e.target.value })} style={inputStyle} /></Field>
          <button disabled={busy} onClick={() => run(() => api.post(`/candidates/${c.id}/advance`, { result: res.result, score: Number(res.score) || 0, notes: res.notes }))} style={{ ...btn('#007bff'), padding: '9px 14px' }}>Simpan hasil</button>
        </div>
      )}

      {active && c.stage === 'offer' && (!c.offer || c.offer.status !== 'sent') && (
        <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', alignItems: 'flex-end' }}>
          <Field label="Posisi ditawarkan" basis="200px"><input value={offer.position} onChange={(e) => setOffer({ ...offer, position: e.target.value })} style={inputStyle} /></Field>
          <Field label="Gaji pokok (Rp)" basis="150px"><input type="number" min="1" value={offer.salary} onChange={(e) => setOffer({ ...offer, salary: e.target.value })} style={inputStyle} /></Field>
          <Field label="Mulai kerja" basis="150px"><input type="date" value={offer.startDate} onChange={(e) => setOffer({ ...offer, startDate: e.target.value })} style={inputStyle} /></Field>
          <Field label="Catatan" basis="240px"><input value={offer.notes} onChange={(e) => setOffer({ ...offer, notes: e.target.value })} style={inputStyle} /></Field>
          <button disabled={busy} onClick={() => run(() => api.post(`/candidates/${c.id}/offer`, { ...offer, salary: Number(offer.salary) }), 'Penawaran dikirim.')} style={{ ...btn('#28a745'), padding: '9px 14px' }}>Kirim penawaran</button>
        </div>
      )}

      {active && c.stage === 'offer' && c.offer?.status === 'sent' && (
        <div>
          <div style={{ fontSize: '13px', marginBottom: '6px' }}>Penawaran: <b>{c.offer.position}</b>, {rupiah(c.offer.salary)}, mulai {fmtDate(c.offer.startDate)} — menunggu jawaban kandidat.</div>
          <input placeholder="Catatan jawaban (opsional)" value={ans} onChange={(e) => setAns(e.target.value)} style={{ ...inputStyle, width: '300px', marginRight: '8px' }} />
          <button disabled={busy} onClick={() => run(() => api.post(`/candidates/${c.id}/offer-response`, { accepted: true, note: ans }), 'Penawaran diterima.')} style={btn('#28a745')}>Kandidat menerima</button>
          <button disabled={busy} onClick={() => run(() => api.post(`/candidates/${c.id}/offer-response`, { accepted: false, note: ans }))} style={btn('#dc3545')}>Kandidat menolak</button>
        </div>
      )}

      {active && c.stage === 'accepted' && (
        <>
          <b style={{ fontSize: '13px' }}>Kelengkapan dokumen {requiredMissing > 0 ? <span style={{ color: '#d32f2f' }}>({requiredMissing} dokumen wajib belum lengkap)</span> : <span style={{ color: '#28a745' }}>(lengkap)</span>}</b>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '4px 18px', margin: '6px 0' }}>
            {docs.map((d, i) => (
              <label key={d.type} style={{ fontSize: '13px' }}>
                <input type="checkbox" data-testid={`cdoc-${d.type}`} checked={!!d.received} onChange={(e) => setDocs(docs.map((x, j) => (j === i ? { ...x, received: e.target.checked } : x)))} /> {d.type}{d.required ? ' *' : ''}
              </label>
            ))}
          </div>
          <button disabled={busy} onClick={() => run(() => api.put(`/candidates/${c.id}/documents`, { documents: docs }), 'Dokumen tersimpan.')} style={btn('#6c757d')}>Simpan dokumen</button>

          <div style={{ marginTop: '12px', paddingTop: '10px', borderTop: '1px solid #ddd' }}>
            <b style={{ fontSize: '13px' }}>Jadikan karyawan (data awal berstatus draft, lalu diverifikasi di Employee Database)</b>
            <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', alignItems: 'flex-end', marginTop: '6px' }}>
              <Field label="Departemen" basis="180px"><select value={hire.departmentId} onChange={(e) => setHire({ ...hire, departmentId: e.target.value })} style={inputStyle}><option value="">-</option>{depts.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}</select></Field>
              <Field label="Jabatan" basis="170px"><input value={hire.position} onChange={(e) => setHire({ ...hire, position: e.target.value })} style={inputStyle} /></Field>
              <Field label="Status kerja" basis="130px"><select value={hire.employmentStatus} onChange={(e) => setHire({ ...hire, employmentStatus: e.target.value })} style={inputStyle}>{TYPES.map(([v, l]) => <option key={v} value={v}>{l}</option>)}</select></Field>
              <Field label="Tanggal masuk" basis="150px"><input type="date" value={hire.joinDate} onChange={(e) => setHire({ ...hire, joinDate: e.target.value })} style={inputStyle} /></Field>
              <Field label="Gaji pokok" basis="140px"><input type="number" value={hire.baseSalary} onChange={(e) => setHire({ ...hire, baseSalary: e.target.value })} style={inputStyle} /></Field>
              <Field label="Atasan" basis="180px"><select value={hire.supervisorId} onChange={(e) => setHire({ ...hire, supervisorId: e.target.value })} style={inputStyle}><option value="">-</option>{emps.filter((e) => e.recordStatus === 'active').map((e) => <option key={e.id} value={e.id}>{e.fullName}</option>)}</select></Field>
              <button disabled={busy || requiredMissing > 0} data-testid="hire-btn" onClick={() => run(() => api.post(`/candidates/${c.id}/hire`, { ...hire, baseSalary: Number(hire.baseSalary) || 0 }), 'Data karyawan & checklist onboarding dibuat.')} style={{ ...btn(requiredMissing ? '#9bbbe0' : '#007bff'), padding: '9px 14px', cursor: requiredMissing ? 'not-allowed' : 'pointer' }}>Rekrut</button>
            </div>
          </div>
        </>
      )}

      {c.status === 'hired' && <div style={{ fontSize: '13px' }}>✅ Sudah direkrut. Onboarding: <b>{c.onboardingStatus === 'completed' ? 'selesai' : 'berjalan'}</b> (lihat menu Onboarding).</div>}
      {active && <div style={{ marginTop: '10px' }}><button disabled={busy} onClick={() => { const n = window.prompt(`Alasan menolak/menarik ${c.name}:`); if (n === null) return; if (!n.trim()) return alert('Alasan wajib diisi.'); run(() => api.post(`/candidates/${c.id}/reject`, { note: n })); }} style={btn('#dc3545')}>Tolak kandidat</button></div>}
    </div>
  );
}

export default function RecruitmentModule({ role }) {
  const [tab, setTab] = useState('postings');
  const [postings, setPostings] = useState([]);
  const [cands, setCands] = useState([]);
  const [reqs, setReqs] = useState([]);
  const [depts, setDepts] = useState([]);
  const [emps, setEmps] = useState([]);
  const [postingId, setPostingId] = useState('');
  const [selId, setSelId] = useState(null);
  const [pForm, setPForm] = useState(null);
  const [cForm, setCForm] = useState(null);
  const canWrite = role === 'admin' || role === 'super_admin';

  const load = async () => {
    const [p, c, r, d, e] = await Promise.allSettled([api.get('/job-postings'), api.get('/candidates'), api.get('/manpower-requests'), api.get('/departments'), api.get('/employees')]);
    if (p.status === 'fulfilled') { setPostings(p.value); setPostingId((cur) => cur || p.value.find((x) => x.status === 'published')?.id || p.value[0]?.id || ''); }
    if (c.status === 'fulfilled') setCands(c.value);
    if (r.status === 'fulfilled') setReqs(r.value);
    if (d.status === 'fulfilled') setDepts(d.value);
    if (e.status === 'fulfilled') setEmps(e.value);
  };
  useEffect(() => { load(); }, []);

  const act = async (fn, ok) => { try { await fn(); if (ok) alert(ok); await load(); return true; } catch (error) { alert(error.message); return false; } };

  const approvedFree = reqs.filter((r) => r.status === 'approved' && !postings.some((p) => p.requestId === r.id && p.status !== 'closed'));
  const posting = postings.find((p) => p.id === postingId);
  const pc = useMemo(() => cands.filter((c) => c.postingId === postingId), [cands, postingId]);
  const sel = cands.find((c) => c.id === selId);
  const countFor = (id) => cands.filter((c) => c.postingId === id).length;

  const savePosting = async (ev) => {
    ev.preventDefault();
    const ok = await act(() => (pForm.id ? api.put(`/job-postings/${pForm.id}`, pForm) : api.post('/job-postings', pForm)), 'Lowongan tersimpan.');
    if (ok) setPForm(null);
  };
  const newPosting = () => setPForm({ requestId: '', title: '', location: '', employmentType: 'permanent', description: '', requirements: '', openDate: '', closeDate: '' });
  const pickRequest = (id) => { const r = reqs.find((x) => x.id === id); setPForm({ ...pForm, requestId: id, title: r ? r.position : '', employmentType: r?.employmentType || 'permanent', requirements: r?.requirements || '' }); };

  const saveCand = async (ev) => {
    ev.preventDefault();
    const ok = await act(() => api.post('/candidates', { ...cForm, postingId, expectedSalary: Number(cForm.expectedSalary) || 0 }), 'Kandidat didaftarkan.');
    if (ok) setCForm(null);
  };

  const resultRows = pc.map((c) => {
    const by = Object.fromEntries((c.stages || []).map((s) => [s.stage, s]));
    return { c, by, avg: avgScore(c) };
  });
  const exportResults = () => downloadCsv(`hasil-seleksi-${posting?.postingNo || 'lowongan'}.csv`, [
    ['No Kandidat', 'Nama', 'Email', ...SELECTION.map(stageLabel), 'Rata-rata nilai', 'Status akhir'],
    ...resultRows.map(({ c, by, avg }) => [c.candidateNo, c.name, c.email, ...SELECTION.map((s) => (by[s] ? `${by[s].result === 'pass' ? 'Lulus' : 'Gagal'} (${by[s].score || 0})` : '-')), avg ?? '', finalStatus(c)]),
  ]);

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <h2 style={{ color: '#000', marginTop: 0 }}>Recruitment</h2>
      <TabBar tabs={[['postings', 'Lowongan'], ['pipeline', 'Pipeline Kandidat'], ['results', 'Hasil Seleksi']]} value={tab} onChange={setTab} />

      {tab === 'postings' && (
        <>
          {canWrite && <button onClick={newPosting} style={{ ...btn('#007bff'), padding: '8px 12px', fontWeight: 'bold' }}>➕ Buat Lowongan</button>}
          {pForm && (
            <form onSubmit={savePosting} style={panel} data-testid="posting-form">
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px' }}>
                {!pForm.id && (
                  <Field label="Dari permintaan yang disetujui *" basis="100%">
                    <select required value={pForm.requestId} onChange={(e) => pickRequest(e.target.value)} style={inputStyle}>
                      <option value="">-- pilih permintaan --</option>{approvedFree.map((r) => <option key={r.id} value={r.id}>{r.requestNo} — {r.position} ({r.departmentName}, {r.headcount} orang)</option>)}
                    </select>
                    {approvedFree.length === 0 && <div style={{ fontSize: '12px', color: '#d32f2f' }}>Belum ada permintaan tenaga kerja yang disetujui tanpa lowongan aktif.</div>}
                  </Field>
                )}
                <Field label="Judul lowongan *" basis="48%"><input required value={pForm.title} onChange={(e) => setPForm({ ...pForm, title: e.target.value })} style={inputStyle} /></Field>
                <Field label="Lokasi" basis="23%"><input value={pForm.location} onChange={(e) => setPForm({ ...pForm, location: e.target.value })} style={inputStyle} /></Field>
                <Field label="Jenis ikatan" basis="23%"><select value={pForm.employmentType} onChange={(e) => setPForm({ ...pForm, employmentType: e.target.value })} style={inputStyle}>{TYPES.map(([v, l]) => <option key={v} value={v}>{l}</option>)}</select></Field>
                <Field label="Dibuka" basis="23%"><input type="date" value={pForm.openDate} onChange={(e) => setPForm({ ...pForm, openDate: e.target.value })} style={inputStyle} /></Field>
                <Field label="Ditutup" basis="23%"><input type="date" value={pForm.closeDate} onChange={(e) => setPForm({ ...pForm, closeDate: e.target.value })} style={inputStyle} /></Field>
                <Field label="Deskripsi pekerjaan" basis="100%"><textarea rows={2} value={pForm.description} onChange={(e) => setPForm({ ...pForm, description: e.target.value })} style={{ ...inputStyle, fontFamily: 'inherit' }} /></Field>
                <Field label="Kualifikasi" basis="100%"><textarea rows={2} value={pForm.requirements} onChange={(e) => setPForm({ ...pForm, requirements: e.target.value })} style={{ ...inputStyle, fontFamily: 'inherit' }} /></Field>
              </div>
              <div style={{ marginTop: '12px' }}><button type="submit" style={{ ...btn('#007bff'), padding: '8px 16px' }}>Simpan</button><button type="button" onClick={() => setPForm(null)} style={{ ...btn('#6c757d'), padding: '8px 16px' }}>Batal</button></div>
            </form>
          )}
          <table border="1" cellPadding="8" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px', marginTop: '12px' }}>
            <thead><tr style={{ background: '#eee' }}><th>No</th><th>Lowongan</th><th>Departemen</th><th>Kebutuhan</th><th>Kandidat</th><th>Periode</th><th>Status</th><th>Aksi</th></tr></thead>
            <tbody>
              {postings.length === 0 ? <tr><td colSpan={8} style={{ textAlign: 'center' }}>Belum ada lowongan.</td></tr> : postings.map((p) => (
                <tr key={p.id}>
                  <td>{p.postingNo}</td><td><b>{p.title}</b><div style={{ fontSize: '11px', color: '#666' }}>{p.requestNo}</div></td><td>{p.departmentName}</td>
                  <td style={{ textAlign: 'center' }}>{p.headcount}</td><td style={{ textAlign: 'center' }}>{countFor(p.id)}</td>
                  <td>{p.openDate ? fmtDate(p.openDate) : '-'} – {p.closeDate ? fmtDate(p.closeDate) : '...'}</td><td><StatusBadge status={p.status} /></td>
                  <td style={{ whiteSpace: 'nowrap' }}>
                    {canWrite && p.status !== 'closed' && <button onClick={() => setPForm({ ...p })} style={btn('#ffc107', '#000')}>Edit</button>}
                    {canWrite && p.status === 'draft' && <button onClick={() => act(() => api.post(`/job-postings/${p.id}/publish`, {}), 'Lowongan dipublikasikan.')} style={btn('#28a745')}>Publikasikan</button>}
                    {canWrite && p.status !== 'closed' && <button onClick={() => window.confirm('Tutup lowongan ini?') && act(() => api.post(`/job-postings/${p.id}/close`, {}))} style={btn('#6c757d')}>Tutup</button>}
                    <button onClick={() => { setPostingId(p.id); setTab('pipeline'); }} style={btn('#17a2b8')}>Pipeline</button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}

      {(tab === 'pipeline' || tab === 'results') && (
        <div style={{ marginBottom: '12px', display: 'flex', gap: '10px', alignItems: 'center', flexWrap: 'wrap' }}>
          <b>Lowongan:</b>
          <select value={postingId} onChange={(e) => { setPostingId(e.target.value); setSelId(null); }} style={{ padding: '7px', minWidth: '260px' }} aria-label="Pilih lowongan">
            {postings.map((p) => <option key={p.id} value={p.id}>{p.postingNo} — {p.title} ({p.status})</option>)}
          </select>
          {tab === 'pipeline' && canWrite && posting?.status === 'published' && <button onClick={() => setCForm({ name: '', email: '', phone: '', source: '', resumeUrl: '', expectedSalary: '', notes: '' })} style={{ ...btn('#007bff'), padding: '8px 12px' }}>➕ Daftarkan Kandidat</button>}
        </div>
      )}

      {tab === 'pipeline' && (
        <>
          {cForm && (
            <form onSubmit={saveCand} style={panel} data-testid="cand-form">
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px' }}>
                <Field label="Nama *" basis="31%"><input required value={cForm.name} onChange={(e) => setCForm({ ...cForm, name: e.target.value })} style={inputStyle} /></Field>
                <Field label="Email" basis="31%"><input value={cForm.email} onChange={(e) => setCForm({ ...cForm, email: e.target.value })} style={inputStyle} /></Field>
                <Field label="Telepon" basis="31%"><input value={cForm.phone} onChange={(e) => setCForm({ ...cForm, phone: e.target.value })} style={inputStyle} /></Field>
                <Field label="Sumber (JobStreet, referral, ...)" basis="31%"><input value={cForm.source} onChange={(e) => setCForm({ ...cForm, source: e.target.value })} style={inputStyle} /></Field>
                <Field label="Tautan CV" basis="31%"><input value={cForm.resumeUrl} onChange={(e) => setCForm({ ...cForm, resumeUrl: e.target.value })} style={inputStyle} /></Field>
                <Field label="Harapan gaji (Rp)" basis="31%"><input type="number" min="0" value={cForm.expectedSalary} onChange={(e) => setCForm({ ...cForm, expectedSalary: e.target.value })} style={inputStyle} /></Field>
              </div>
              <div style={{ marginTop: '12px' }}><button type="submit" style={{ ...btn('#007bff'), padding: '8px 16px' }}>Daftarkan</button><button type="button" onClick={() => setCForm(null)} style={{ ...btn('#6c757d'), padding: '8px 16px' }}>Batal</button></div>
            </form>
          )}
          {sel && <CandidatePanel key={sel.id + sel.stage + sel.status + (sel.offer?.status || '')} c={sel} depts={depts} emps={emps} onClose={() => setSelId(null)} reload={load} />}
          <div style={{ display: 'flex', gap: '10px', overflowX: 'auto', paddingBottom: '8px' }}>
            {STAGES.map(([key, label]) => {
              const list = pc.filter((c) => c.stage === key && (c.status === 'active' || c.status === 'hired' || c.status === 'hiring'));
              return (
                <div key={key} data-testid={`col-${key}`} style={{ minWidth: '170px', flex: '1 0 170px', background: '#f4f6f8', borderRadius: '6px', padding: '8px' }}>
                  <div style={{ fontSize: '12px', fontWeight: 'bold', marginBottom: '6px' }}>{label} <span style={{ background: '#999', color: '#fff', borderRadius: '10px', padding: '0 6px' }}>{list.length}</span></div>
                  {list.map((c) => (
                    <div key={c.id} onClick={() => setSelId(c.id)} style={{ background: '#fff', border: selId === c.id ? '2px solid #d32f2f' : '1px solid #ddd', borderRadius: '4px', padding: '6px 8px', marginBottom: '6px', cursor: 'pointer', fontSize: '12px' }}>
                      <b>{c.name}</b><div style={{ color: '#888' }}>{c.candidateNo}{avgScore(c) ? ` · nilai ${avgScore(c)}` : ''}</div>
                    </div>
                  ))}
                </div>
              );
            })}
          </div>
          {pc.some((c) => c.status === 'rejected' || c.status === 'declined') && (
            <div style={{ marginTop: '10px', fontSize: '13px' }}>
              <b>Tidak lanjut:</b>
              {pc.filter((c) => c.status === 'rejected' || c.status === 'declined').map((c) => <div key={c.id} style={{ color: '#666' }}>• {c.name} ({c.candidateNo}) — {c.rejectionReason}</div>)}
            </div>
          )}
        </>
      )}

      {tab === 'results' && (
        <>
          <div style={{ marginBottom: '8px' }}><button onClick={exportResults} style={btn('#28a745')}>⬇ Ekspor CSV</button></div>
          <table border="1" cellPadding="8" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }} data-testid="results-table">
            <thead><tr style={{ background: '#eee' }}><th>Kandidat</th>{SELECTION.map((s) => <th key={s}>{stageLabel(s)}</th>)}<th>Rata-rata</th><th>Status Akhir</th></tr></thead>
            <tbody>
              {resultRows.length === 0 ? <tr><td colSpan={7} style={{ textAlign: 'center' }}>Belum ada kandidat pada lowongan ini.</td></tr> : resultRows.map(({ c, by, avg }) => (
                <tr key={c.id}>
                  <td><b>{c.name}</b><div style={{ fontSize: '11px', color: '#777' }}>{c.candidateNo}</div></td>
                  {SELECTION.map((s) => <td key={s} style={{ textAlign: 'center' }}>{by[s] ? `${by[s].result === 'pass' ? '✅' : '❌'} ${by[s].score || ''}` : '-'}</td>)}
                  <td style={{ textAlign: 'center' }}>{avg ?? '-'}</td><td>{finalStatus(c)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </div>
  );
}
