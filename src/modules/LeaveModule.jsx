import React, { useState, useEffect, useMemo } from 'react';
import { api } from '../api';
import { auth } from '../firebase';
import { StatusBadge, DecisionInfo, btn, TabBar, Field, inputStyle, panel, fmtDate, todayStr, monthNow, isHRRole } from '../components/hrShared';

const emptyType = () => ({ key: '', name: '', quota: '0', paid: true, accrual: 'upfront', carryOverMax: '0', minServiceMonths: '0', maxPerRequest: '0', maxConcurrentPercent: '0', allowBackdate: false, active: true });
const monthsBetween = (a, b) => {
  const out = [];
  if (!a || !b || b < a) return out;
  const d = new Date(`${a.slice(0, 7)}-01T00:00:00`);
  const end = new Date(`${b.slice(0, 7)}-01T00:00:00`);
  while (d <= end && out.length < 13) { out.push(`${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`); d.setMonth(d.getMonth() + 1); }
  return out;
};

/**
 * Leave Management: kebijakan cuti (HR), pengajuan dengan pemeriksaan saldo & kalender kerja,
 * persetujuan atasan langsung/Manager, saldo karyawan, dan kalender ketidakhadiran.
 */
export default function LeaveModule({ role }) {
  const myUid = auth.currentUser?.uid;
  const isHR = isHRRole(role);
  const isMgr = role === 'manager' || role === 'super_admin';
  const [tab, setTab] = useState('request');
  const [types, setTypes] = useState([]);
  const [typesDefault, setTypesDefault] = useState(false);
  const [balances, setBalances] = useState({ year: new Date().getFullYear(), balances: [] });
  const [reqs, setReqs] = useState([]);
  const [loading, setLoading] = useState(true);
  const [form, setForm] = useState({ leaveType: 'annual', startDate: '', endDate: '', reason: '' });
  const [saving, setSaving] = useState(false);
  const [cal, setCal] = useState({}); // month -> {workDays, holidays:Set}
  const [onlyPending, setOnlyPending] = useState(false);

  const loadAll = async () => {
    const [t, b, r] = await Promise.allSettled([api.get('/leave-types'), api.get('/leave-balance'), api.get('/leave-requests')]);
    if (t.status === 'fulfilled') { setTypes(t.value.types); setTypesDefault(t.value.isDefault); }
    if (b.status === 'fulfilled') setBalances(b.value);
    if (r.status === 'fulfilled') setReqs(r.value);
    setLoading(false);
  };
  useEffect(() => { loadAll(); }, []);

  // kalender kerja bulan-bulan yang dipakai untuk menghitung pratinjau hari kerja
  useEffect(() => {
    monthsBetween(form.startDate, form.endDate).filter((m) => !cal[m]).forEach(async (m) => {
      try {
        const c = await api.get(`/leave-calendar?month=${m}`);
        setCal((p) => ({ ...p, [m]: { workDays: c.workDays, holidays: new Set(c.holidays.map((h) => h.date)) } }));
      } catch { setCal((p) => ({ ...p, [m]: { workDays: [1, 2, 3, 4, 5], holidays: new Set() } })); }
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [form.startDate, form.endDate]);

  const preview = useMemo(() => {
    const ms = monthsBetween(form.startDate, form.endDate);
    if (!ms.length || ms.some((m) => !cal[m])) return null;
    let n = 0;
    for (let d = new Date(`${form.startDate}T00:00:00`); d <= new Date(`${form.endDate}T00:00:00`); d.setDate(d.getDate() + 1)) {
      const iso = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
      const c = cal[iso.slice(0, 7)];
      if (c.workDays.includes(d.getDay()) && !c.holidays.has(iso)) n++;
    }
    return n;
  }, [form.startDate, form.endDate, cal]);

  const activeTypes = types.filter((t) => t.active);
  const type = types.find((t) => t.key === form.leaveType);
  const bal = balances.balances.find((b) => b.key === form.leaveType);
  let block = '';
  if (!form.startDate || !form.endDate) block = 'Isi tanggal mulai dan selesai.';
  else if (form.endDate < form.startDate) block = 'Tanggal selesai tidak boleh sebelum tanggal mulai.';
  else if (form.startDate.slice(0, 4) !== form.endDate.slice(0, 4)) block = 'Cuti lintas tahun harus diajukan terpisah per tahun.';
  else if (form.startDate < todayStr() && !type?.allowBackdate) block = 'Tanggal mulai tidak boleh di masa lalu untuk jenis cuti ini.';
  else if (preview === 0) block = 'Rentang tanggal tidak mengandung hari kerja (akhir pekan/hari libur).';
  else if (preview !== null && type?.maxPerRequest > 0 && preview > type.maxPerRequest) block = `${type.name} maksimal ${type.maxPerRequest} hari kerja per pengajuan.`;
  else if (preview !== null && bal && !bal.unlimited && bal.eligible === false) block = `Anda belum memenuhi masa kerja minimum untuk ${type.name}.`;
  else if (preview !== null && bal && !bal.unlimited && preview > bal.remaining) block = `Sisa jatah ${type.name} ${bal.remaining} hari, pengajuan ${preview} hari.`;
  else if (!form.reason.trim()) block = 'Alasan wajib diisi.';

  const submit = async (ev) => {
    ev.preventDefault();
    if (block) return alert(block);
    setSaving(true);
    try {
      await api.post('/leave-requests', form);
      setForm({ ...form, startDate: '', endDate: '', reason: '' });
      alert('Pengajuan cuti terkirim, menunggu persetujuan atasan.');
      await loadAll();
    } catch (error) { alert(error.message); } finally { setSaving(false); }
  };
  const decide = async (r, action) => {
    let body = {};
    if (action === 'reject') { const n = window.prompt(`Alasan menolak cuti ${r.userName}:`); if (n === null) return; if (!n.trim()) return alert('Alasan wajib diisi.'); body = { note: n }; }
    else if (!window.confirm(`Setujui cuti ${r.userName} (${r.days} hari)?`)) return;
    try { await api.post(`/leave-requests/${r.id}/${action}`, body); } catch (error) { alert(error.message); }
    loadAll();
  };
  const cancel = async (r) => { if (!window.confirm('Batalkan pengajuan cuti ini?')) return; try { await api.post(`/leave-requests/${r.id}/cancel`, {}); } catch (error) { alert(error.message); } loadAll(); };
  const canDecide = (r) => r.status === 'pending' && r.userId !== myUid && (isMgr || r.supervisorUserId === myUid);

  /* ---- kalender ---- */
  const [calMonth, setCalMonth] = useState(monthNow());
  const [calData, setCalData] = useState({ items: [], holidays: [], workDays: [1, 2, 3, 4, 5] });
  useEffect(() => { if (tab === 'calendar') api.get(`/leave-calendar?month=${calMonth}`).then(setCalData).catch(() => {}); }, [tab, calMonth]);
  const calCells = useMemo(() => {
    const first = new Date(`${calMonth}-01T00:00:00`);
    const days = new Date(first.getFullYear(), first.getMonth() + 1, 0).getDate();
    const cells = Array.from({ length: first.getDay() }, () => null);
    for (let d = 1; d <= days; d++) {
      const iso = `${calMonth}-${String(d).padStart(2, '0')}`;
      const dow = new Date(`${iso}T00:00:00`).getDay();
      cells.push({ d, iso, dow, off: !calData.workDays.includes(dow), hol: calData.holidays.find((h) => h.date === iso)?.name, people: calData.items.filter((i) => i.startDate <= iso && iso <= i.endDate) });
    }
    return cells;
  }, [calMonth, calData]);

  /* ---- saldo karyawan ---- */
  const [allBal, setAllBal] = useState(null);
  const [depts, setDepts] = useState([]);
  useEffect(() => { if (tab === 'balances') { api.get('/leave-balances').then(setAllBal).catch((e) => alert(e.message)); api.get('/departments').then(setDepts).catch(() => {}); } }, [tab]);

  /* ---- kebijakan ---- */
  const [tForm, setTForm] = useState(null);
  const saveType = async (ev) => {
    ev.preventDefault();
    const n = (v) => Number(v) || 0;
    try {
      await api.put(`/leave-types/${tForm.key}`, { ...tForm, quota: n(tForm.quota), carryOverMax: n(tForm.carryOverMax), minServiceMonths: n(tForm.minServiceMonths), maxPerRequest: n(tForm.maxPerRequest), maxConcurrentPercent: n(tForm.maxConcurrentPercent) });
      setTForm(null); await loadAll();
    } catch (error) { alert(error.message); }
  };
  const delType = async (t) => { if (!window.confirm(`Hapus jenis cuti ${t.name}?`)) return; try { await api.del(`/leave-types/${t.key}`); await loadAll(); } catch (error) { alert(error.message); } };

  const shown = onlyPending ? reqs.filter((r) => r.status === 'pending') : reqs;
  const pendingForMe = reqs.filter((r) => canDecide(r)).length;
  const tabs = [['request', `Pengajuan & Persetujuan${pendingForMe ? ` (${pendingForMe})` : ''}`], ['calendar', 'Kalender Ketidakhadiran']];
  if (isHR || isMgr) tabs.push(['balances', 'Saldo Karyawan']);
  tabs.push(['policy', 'Kebijakan Cuti']);

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <h2 style={{ color: '#000', marginTop: 0 }}>Leave Management</h2>
      <TabBar tabs={tabs} value={tab} onChange={setTab} />

      {tab === 'request' && (
        <>
          <div style={{ display: 'flex', gap: '12px', marginBottom: '16px', flexWrap: 'wrap' }} data-testid="balance-cards">
            {balances.balances.filter((b) => b.active).map((b) => (
              <div key={b.key} style={{ background: b.paid ? '#e8f4fd' : '#f1f1f1', borderRadius: '8px', padding: '10px 16px', minWidth: '150px' }}>
                <div style={{ fontSize: '12px', color: '#555' }}>{b.name} {balances.year}</div>
                {b.unlimited ? <div style={{ fontSize: '15px', fontWeight: 'bold' }}>tanpa batas saldo</div> : <div style={{ fontSize: '22px', fontWeight: 'bold' }}>{b.remaining}<span style={{ fontSize: '12px', fontWeight: 'normal' }}> / {b.entitled} hari</span></div>}
                <div style={{ fontSize: '11px', color: '#777' }}>dipakai {b.approved} · menunggu {b.pending}{!b.eligible ? ' · belum eligible' : ''}</div>
              </div>
            ))}
          </div>

          <form onSubmit={submit} style={panel} data-testid="leave-form">
            <b>Ajukan Cuti</b>
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px', marginTop: '8px' }}>
              <Field label="Jenis cuti" basis="190px"><select value={form.leaveType} onChange={(e) => setForm({ ...form, leaveType: e.target.value })} style={inputStyle}>{activeTypes.map((t) => <option key={t.key} value={t.key}>{t.name}{t.paid ? '' : ' (tanpa gaji)'}</option>)}</select></Field>
              <Field label="Mulai" basis="150px"><input type="date" value={form.startDate} onChange={(e) => setForm({ ...form, startDate: e.target.value })} style={inputStyle} /></Field>
              <Field label="Selesai" basis="150px"><input type="date" min={form.startDate} value={form.endDate} onChange={(e) => setForm({ ...form, endDate: e.target.value })} style={inputStyle} /></Field>
              <div style={{ alignSelf: 'end', fontSize: '14px' }}>Hari kerja: <b data-testid="leave-days">{preview === null ? '…' : preview}</b> <span style={{ fontSize: '11px', color: '#777' }}>(libur & akhir pekan tidak dihitung)</span></div>
              <Field label="Alasan *" basis="100%"><input value={form.reason} onChange={(e) => setForm({ ...form, reason: e.target.value })} style={inputStyle} /></Field>
            </div>
            {block && form.startDate && form.endDate && <div style={{ color: '#d32f2f', fontSize: '13px', fontWeight: 'bold', marginTop: '8px' }}>⚠ {block}</div>}
            <button type="submit" disabled={saving || !!block} style={{ ...btn(block ? '#b0b0b0' : '#007bff'), marginTop: '10px', padding: '9px 18px', fontWeight: 'bold', cursor: block ? 'not-allowed' : 'pointer' }}>{saving ? 'Mengirim...' : 'Kirim Pengajuan'}</button>
          </form>

          <div style={{ display: 'flex', alignItems: 'center', margin: '8px 0' }}><b>Pengajuan cuti</b><label style={{ marginLeft: 'auto', fontSize: '13px' }}><input type="checkbox" checked={onlyPending} onChange={(e) => setOnlyPending(e.target.checked)} /> hanya menunggu</label></div>
          <table border="1" cellPadding="8" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
            <thead><tr style={{ background: '#eee' }}><th>Karyawan</th><th>Jenis</th><th>Periode</th><th>Hari</th><th>Alasan</th><th>Status</th><th>Aksi</th></tr></thead>
            <tbody>
              {loading ? <tr><td colSpan={7} style={{ textAlign: 'center' }}>Memuat...</td></tr> : shown.length === 0 ? <tr><td colSpan={7} style={{ textAlign: 'center' }}>Belum ada pengajuan cuti.</td></tr> : shown.map((r) => (
                <tr key={r.id} style={{ verticalAlign: 'top' }}>
                  <td><b>{r.userName}</b>{r.userId === myUid ? ' (saya)' : ''}</td><td>{r.leaveTypeName || types.find((t) => t.key === r.leaveType)?.name || 'Cuti Tahunan'}</td>
                  <td>{fmtDate(r.startDate)}{r.endDate !== r.startDate ? ` – ${fmtDate(r.endDate)}` : ''}</td><td style={{ textAlign: 'center' }}>{r.days}</td><td style={{ maxWidth: '220px' }}>{r.reason}</td>
                  <td><StatusBadge status={r.status} /><DecisionInfo item={r} /></td>
                  <td style={{ whiteSpace: 'nowrap' }}>
                    {canDecide(r) && <><button onClick={() => decide(r, 'approve')} style={btn('#28a745')}>Setujui</button><button onClick={() => decide(r, 'reject')} style={btn('#dc3545')}>Tolak</button></>}
                    {r.status === 'pending' && r.userId === myUid && <button onClick={() => cancel(r)} style={btn('#6c757d')}>Batalkan</button>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}

      {tab === 'calendar' && (
        <>
          <div style={{ display: 'flex', gap: '10px', alignItems: 'center', marginBottom: '10px' }}>
            <b>Bulan:</b><input type="month" value={calMonth} onChange={(e) => setCalMonth(e.target.value)} style={{ padding: '6px' }} />
            <span style={{ fontSize: '12px', color: '#666' }}><span style={{ background: '#d4edda', padding: '1px 6px' }}>disetujui</span> <span style={{ background: '#fff3cd', padding: '1px 6px' }}>menunggu</span></span>
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(7, 1fr)', gap: '3px', fontSize: '12px' }} data-testid="leave-calendar">
            {['Min', 'Sen', 'Sel', 'Rab', 'Kam', 'Jum', 'Sab'].map((d) => <div key={d} style={{ fontWeight: 'bold', textAlign: 'center', background: '#eee', padding: '4px' }}>{d}</div>)}
            {calCells.map((c, i) => c === null ? <div key={`e${i}`} /> : (
              <div key={c.iso} style={{ minHeight: '78px', border: '1px solid #ddd', padding: '3px', background: c.hol ? '#ffe9e9' : c.off ? '#f5f5f5' : '#fff' }}>
                <div style={{ fontWeight: 'bold', color: c.hol || c.dow === 0 ? '#d32f2f' : '#333' }}>{c.d}</div>
                {c.hol && <div style={{ fontSize: '10px', color: '#d32f2f' }}>{c.hol}</div>}
                {c.people.slice(0, 3).map((p) => <div key={p.id} title={`${p.userName} — ${p.leaveTypeName}`} style={{ background: p.status === 'approved' ? '#d4edda' : '#fff3cd', borderRadius: '3px', padding: '1px 4px', marginTop: '2px', overflow: 'hidden', whiteSpace: 'nowrap', textOverflow: 'ellipsis' }}>{p.userName}</div>)}
                {c.people.length > 3 && <div style={{ fontSize: '10px', color: '#666' }}>+{c.people.length - 3} lainnya</div>}
              </div>
            ))}
          </div>
        </>
      )}

      {tab === 'balances' && (
        <table border="1" cellPadding="7" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }} data-testid="balances-table">
          <thead><tr style={{ background: '#eee' }}><th>Karyawan</th><th>Departemen</th>{allBal?.rows?.[0]?.balances.map((b) => <th key={b.key}>{b.name}</th>)}</tr></thead>
          <tbody>{!allBal ? <tr><td colSpan={3} style={{ textAlign: 'center' }}>Memuat...</td></tr> : allBal.rows.length === 0 ? <tr><td colSpan={3} style={{ textAlign: 'center' }}>Belum ada karyawan aktif dengan akun login.</td></tr> : allBal.rows.map((r) => (
            <tr key={r.employeeId}><td><b>{r.name}</b><div style={{ fontSize: '11px', color: '#777' }}>{r.employeeNo}</div></td><td>{depts.find((d) => d.id === r.departmentId)?.name || '-'}</td>
              {r.balances.map((b) => <td key={b.key} style={{ textAlign: 'center' }}>{b.unlimited ? `${b.approved} hari terpakai` : `${b.remaining} / ${b.entitled}`}</td>)}</tr>
          ))}</tbody>
        </table>
      )}

      {tab === 'policy' && (
        <>
          {typesDefault && <div style={{ background: '#fff3cd', padding: '8px 12px', borderRadius: '4px', fontSize: '13px', marginBottom: '10px' }}>Memakai kebijakan bawaan. Menyimpan perubahan pertama akan menyalin seluruh jenis cuti bawaan ke pengaturan Anda.</div>}
          {isHR && <button onClick={() => setTForm(emptyType())} style={{ ...btn('#007bff'), padding: '8px 12px', fontWeight: 'bold' }}>➕ Tambah Jenis Cuti</button>}
          {tForm && (
            <form onSubmit={saveType} style={panel} data-testid="type-form">
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px' }}>
                <Field label="Kode *" basis="130px"><input required disabled={types.some((t) => t.key === tForm.key && tForm.fromList)} value={tForm.key} onChange={(e) => setTForm({ ...tForm, key: e.target.value.toLowerCase() })} style={inputStyle} /></Field>
                <Field label="Nama *" basis="200px"><input required value={tForm.name} onChange={(e) => setTForm({ ...tForm, name: e.target.value })} style={inputStyle} /></Field>
                <Field label="Kuota/tahun (0 = tanpa batas)" basis="190px"><input type="number" min="0" value={tForm.quota} onChange={(e) => setTForm({ ...tForm, quota: e.target.value })} style={inputStyle} /></Field>
                <Field label="Akumulasi" basis="190px"><select value={tForm.accrual} onChange={(e) => setTForm({ ...tForm, accrual: e.target.value })} style={inputStyle}><option value="upfront">Penuh di awal tahun</option><option value="monthly">Bertambah per bulan</option></select></Field>
                <Field label="Carry-over maks (hari)" basis="160px"><input type="number" min="0" value={tForm.carryOverMax} onChange={(e) => setTForm({ ...tForm, carryOverMax: e.target.value })} style={inputStyle} /></Field>
                <Field label="Masa kerja minimum (bulan)" basis="190px"><input type="number" min="0" value={tForm.minServiceMonths} onChange={(e) => setTForm({ ...tForm, minServiceMonths: e.target.value })} style={inputStyle} /></Field>
                <Field label="Maks hari/pengajuan (0 = bebas)" basis="200px"><input type="number" min="0" value={tForm.maxPerRequest} onChange={(e) => setTForm({ ...tForm, maxPerRequest: e.target.value })} style={inputStyle} /></Field>
                <Field label="Maks % tim cuti bersamaan (0 = off)" basis="220px"><input type="number" min="0" max="100" value={tForm.maxConcurrentPercent} onChange={(e) => setTForm({ ...tForm, maxConcurrentPercent: e.target.value })} style={inputStyle} /></Field>
                <label style={{ alignSelf: 'end', fontSize: '13px' }}><input type="checkbox" checked={tForm.paid} onChange={(e) => setTForm({ ...tForm, paid: e.target.checked })} /> berbayar</label>
                <label style={{ alignSelf: 'end', fontSize: '13px' }}><input type="checkbox" checked={tForm.allowBackdate} onChange={(e) => setTForm({ ...tForm, allowBackdate: e.target.checked })} /> boleh tanggal lampau</label>
                <label style={{ alignSelf: 'end', fontSize: '13px' }}><input type="checkbox" checked={tForm.active} onChange={(e) => setTForm({ ...tForm, active: e.target.checked })} /> aktif</label>
              </div>
              <div style={{ marginTop: '10px' }}><button type="submit" style={{ ...btn('#007bff'), padding: '8px 14px' }}>Simpan</button><button type="button" onClick={() => setTForm(null)} style={{ ...btn('#6c757d'), padding: '8px 14px' }}>Batal</button></div>
            </form>
          )}
          <table border="1" cellPadding="7" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px', marginTop: '12px' }}>
            <thead><tr style={{ background: '#eee' }}><th>Jenis</th><th>Kuota</th><th>Akumulasi</th><th>Carry-over</th><th>Masa kerja</th><th>Aturan lain</th><th>Status</th><th></th></tr></thead>
            <tbody>{types.map((t) => (
              <tr key={t.key} style={{ opacity: t.active ? 1 : 0.5 }}>
                <td><b>{t.name}</b><div style={{ fontSize: '11px', color: '#777' }}>{t.key} · {t.paid ? 'berbayar' : 'tanpa gaji'}</div></td><td>{t.quota === 0 ? 'tanpa batas' : `${t.quota} hari`}</td>
                <td>{t.accrual === 'monthly' ? 'per bulan' : 'awal tahun'}</td><td>{t.carryOverMax || '-'}</td><td>{t.minServiceMonths ? `${t.minServiceMonths} bln` : '-'}</td>
                <td style={{ fontSize: '12px' }}>{[t.maxPerRequest > 0 && `maks ${t.maxPerRequest} hr/pengajuan`, t.maxConcurrentPercent > 0 && `tim maks ${t.maxConcurrentPercent}%`, t.allowBackdate && 'boleh lampau'].filter(Boolean).join(', ') || '-'}</td>
                <td>{t.active ? 'Aktif' : 'Nonaktif'}</td>
                <td style={{ whiteSpace: 'nowrap' }}>{isHR && <><button onClick={() => setTForm({ ...t, fromList: true, quota: String(t.quota), carryOverMax: String(t.carryOverMax), minServiceMonths: String(t.minServiceMonths), maxPerRequest: String(t.maxPerRequest), maxConcurrentPercent: String(t.maxConcurrentPercent) })} style={btn('#ffc107', '#000')}>Edit</button><button onClick={() => delType(t)} style={btn('#dc3545')}>Hapus</button></>}</td>
              </tr>
            ))}</tbody>
          </table>
        </>
      )}
    </div>
  );
}
