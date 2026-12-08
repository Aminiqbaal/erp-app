import React, { useState, useEffect } from 'react';
import { api } from '../api';
import { StatusBadge, btn, TabBar, Field, inputStyle, panel, fmtDate, monthNow, todayStr, hm, downloadCsv, isHRRole } from '../components/hrShared';

const WEEK = [['1', 'Sen'], ['2', 'Sel'], ['3', 'Rab'], ['4', 'Kam'], ['5', 'Jum'], ['6', 'Sab'], ['0', 'Min']];
const emptyShift = () => ({ name: '', startTime: '08:00', endTime: '17:00', breakMinutes: '60', lateToleranceMinutes: '0' });

/** HR/Manager: rekap kehadiran, laporan keterlambatan, jadwal shift, master shift, kalender kerja, koreksi. */
export default function AttendanceManageModule({ role }) {
  const isHR = isHRRole(role);
  const [tab, setTab] = useState('recap');
  const [month, setMonth] = useState(monthNow());
  const [recap, setRecap] = useState({ rows: [], validated: false });
  const [recs, setRecs] = useState([]);
  const [shifts, setShifts] = useState([]);
  const [emps, setEmps] = useState([]);
  const [depts, setDepts] = useState([]);
  const [settings, setSettings] = useState(null);
  const [holidays, setHolidays] = useState([]);
  const [year, setYear] = useState(String(new Date().getFullYear()));
  const [schedules, setSchedules] = useState([]);
  const [shiftForm, setShiftForm] = useState(null);
  const [hol, setHol] = useState({ date: '', name: '' });
  const [bulk, setBulk] = useState({ employeeIds: [], from: todayStr(), to: todayStr(), mode: 'shift', shiftId: '', onlyWorkDays: true });
  const [corrs, setCorrs] = useState([]);

  const safe = (p, set) => p.then(set).catch((e) => console.error(e));
  const loadBase = () => {
    safe(api.get('/shifts'), setShifts); safe(api.get('/employees'), (v) => setEmps(v.filter((e) => e.recordStatus === 'active')));
    safe(api.get('/departments'), setDepts); safe(api.get('/attendance/settings'), setSettings);
  };
  useEffect(loadBase, []);
  useEffect(() => { safe(api.get(`/attendance/summary?month=${month}`), setRecap); safe(api.get(`/attendance/records?month=${month}`), setRecs); }, [month]);
  useEffect(() => { safe(api.get(`/holidays?year=${year}`), setHolidays); }, [year]);
  useEffect(() => { if (tab === 'schedule') safe(api.get(`/shift-schedules?month=${month}`), setSchedules); if (tab === 'corr') safe(api.get('/attendance/corrections'), setCorrs); }, [tab, month]);

  const deptName = (id) => depts.find((d) => d.id === id)?.name || '-';
  const empName = (id) => emps.find((e) => e.id === id)?.fullName || id;
  const shiftName = (id) => shifts.find((s) => s.id === id)?.name || '-';
  const act = async (fn, ok) => { try { await fn(); if (ok) alert(ok); return true; } catch (error) { alert(error.message); return false; } };
  const reloadRecap = () => safe(api.get(`/attendance/summary?month=${month}`), setRecap);

  const exportRecap = () => downloadCsv(`rekap-kehadiran-${month}.csv`, [
    ['No', 'Nama', 'Departemen', 'Hari kerja', 'Hadir', 'Terlambat (kali)', 'Terlambat (menit)', 'Alpha', 'Cuti berbayar', 'Cuti tanpa gaji', 'Lembur hari kerja (jam)', 'Lembur hari libur (jam)', 'Jam kerja', 'Kurang jam (menit)'],
    ...recap.rows.map((r) => [r.employeeNo, r.name, deptName(r.departmentId), r.scheduledDays, r.presentDays, r.lateCount, r.lateMinutes, r.absentDays, r.paidLeaveDays, r.unpaidLeaveDays,
      (r.overtimeWeekdayMinutes / 60).toFixed(2), (r.overtimeRestMinutes / 60).toFixed(2), (r.workedMinutes / 60).toFixed(2), r.shortfallMinutes]),
  ]);
  const lateRows = recs.filter((r) => r.lateMinutes > 0);
  const exportLate = () => downloadCsv(`laporan-keterlambatan-${month}.csv`, [['Tanggal', 'No', 'Nama', 'Shift', 'Jadwal masuk', 'Jam masuk', 'Terlambat (menit)'],
    ...lateRows.map((r) => [r.date, r.employeeNo, r.employeeName, r.shiftName, `${String(Math.floor(r.startMin / 60)).padStart(2, '0')}:${String(r.startMin % 60).padStart(2, '0')}`, r.clockIn, r.lateMinutes])]);

  const validate = (v) => window.confirm(v ? `Validasi data kehadiran ${month}? Koreksi baru akan ditolak dan data siap diteruskan ke payroll.` : 'Buka kembali validasi periode ini?') &&
    act(() => api.post(`/attendance/periods/${month}/validate`, { validated: v })).then(reloadRecap);

  const saveShift = async (ev) => {
    ev.preventDefault();
    const body = { ...shiftForm, breakMinutes: Number(shiftForm.breakMinutes), lateToleranceMinutes: Number(shiftForm.lateToleranceMinutes) };
    if (await act(() => (shiftForm.id ? api.put(`/shifts/${shiftForm.id}`, body) : api.post('/shifts', body)))) { setShiftForm(null); loadBase(); }
  };
  const saveSettings = async (ev) => {
    ev.preventDefault();
    if (await act(() => api.put('/attendance/settings', { workDays: settings.workDays.map(Number), overtimeMinMinutes: Number(settings.overtimeMinMinutes), clockInEarlyMinutes: Number(settings.clockInEarlyMinutes) }), 'Pengaturan kalender kerja tersimpan.')) loadBase();
  };
  const toggleDay = (d) => setSettings((s) => ({ ...s, workDays: s.workDays.map(String).includes(d) ? s.workDays.filter((x) => String(x) !== d) : [...s.workDays, Number(d)] }));
  const addHoliday = async (ev) => {
    ev.preventDefault();
    if (await act(() => api.post('/holidays', hol))) { setHol({ date: '', name: '' }); safe(api.get(`/holidays?year=${year}`), setHolidays); }
  };
  const applyBulk = async () => {
    const body = { employeeIds: bulk.employeeIds, from: bulk.from, to: bulk.to, onlyWorkDays: bulk.onlyWorkDays, shiftId: bulk.mode === 'shift' ? bulk.shiftId : '', off: bulk.mode === 'off', clear: bulk.mode === 'clear' };
    if (await act(() => api.post('/shift-schedules/bulk', body).then((r) => alert(`${r.updated} jadwal diperbarui.`)))) safe(api.get(`/shift-schedules?month=${month}`), setSchedules);
  };
  const decide = async (c, action) => {
    let body = {};
    if (action === 'reject') { const n = window.prompt('Alasan menolak:'); if (n === null) return; if (!n.trim()) return alert('Alasan wajib diisi.'); body = { note: n }; }
    if (await act(() => api.post(`/attendance/corrections/${c.id}/${action}`, body))) safe(api.get('/attendance/corrections'), setCorrs);
  };

  const th = { background: '#eee' };
  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <h2 style={{ color: '#000', marginTop: 0 }}>Kelola Kehadiran & Shift</h2>
      <TabBar tabs={[['recap', 'Rekap Kehadiran'], ['late', 'Laporan Keterlambatan'], ['schedule', 'Jadwal Shift'], ['shifts', 'Master Shift'], ['calendar', 'Kalender Kerja'], ['corr', 'Koreksi']]} value={tab} onChange={setTab} />
      {['recap', 'late', 'schedule'].includes(tab) && <div style={{ marginBottom: '10px' }}><b>Bulan: </b><input type="month" value={month} onChange={(e) => setMonth(e.target.value)} style={{ padding: '6px' }} /></div>}

      {tab === 'recap' && (
        <>
          <div style={{ display: 'flex', gap: '10px', alignItems: 'center', marginBottom: '8px', flexWrap: 'wrap' }}>
            <span>Status periode: </span><span data-testid="period-status"><StatusBadge status={recap.validated ? 'approved' : 'pending'} /></span>
            <span style={{ fontSize: '12px', color: '#666' }}>{recap.validated ? 'Tervalidasi — data siap diteruskan ke payroll.' : 'Belum divalidasi.'}</span>
            <span style={{ marginLeft: 'auto', display: 'flex', gap: '8px' }}>
              {isHR && (recap.validated ? <button onClick={() => validate(false)} style={btn('#6c757d')}>Buka validasi</button> : <button data-testid="validate-btn" onClick={() => validate(true)} style={btn('#28a745')}>✔ Validasi periode</button>)}
              <button onClick={exportRecap} style={btn('#17a2b8')}>⬇ CSV</button>
            </span>
          </div>
          <div style={{ overflowX: 'auto' }}>
            <table border="1" cellPadding="6" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '12px' }} data-testid="recap-table">
              <thead><tr style={th}><th>Karyawan</th><th>Dept</th><th>Hari kerja</th><th>Hadir</th><th>Terlambat</th><th>Alpha</th><th>Cuti</th><th>Cuti tanpa gaji</th><th>Lembur</th><th>Jam kerja</th><th>Kurang jam</th></tr></thead>
              <tbody>
                {recap.rows.length === 0 ? <tr><td colSpan={11} style={{ textAlign: 'center' }}>Tidak ada data.</td></tr> : recap.rows.map((r) => (
                  <tr key={r.employeeId}>
                    <td><b>{r.name}</b><div style={{ color: '#888' }}>{r.employeeNo}</div></td><td>{deptName(r.departmentId)}</td><td style={{ textAlign: 'center' }}>{r.scheduledDays}</td><td style={{ textAlign: 'center' }}>{r.presentDays}</td>
                    <td style={{ textAlign: 'center' }}>{r.lateCount ? `${r.lateCount}× / ${r.lateMinutes} mnt` : '-'}</td><td style={{ textAlign: 'center', color: r.absentDays ? '#d32f2f' : undefined }}>{r.absentDays}</td>
                    <td style={{ textAlign: 'center' }}>{r.paidLeaveDays}</td><td style={{ textAlign: 'center' }}>{r.unpaidLeaveDays}</td>
                    <td style={{ textAlign: 'center' }}>{hm(r.overtimeWeekdayMinutes + r.overtimeRestMinutes)}</td><td style={{ textAlign: 'center' }}>{hm(r.workedMinutes)}</td><td style={{ textAlign: 'center' }}>{r.shortfallMinutes ? `${r.shortfallMinutes} mnt` : '-'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}

      {tab === 'late' && (
        <>
          <button onClick={exportLate} style={{ ...btn('#17a2b8'), marginBottom: '8px' }}>⬇ CSV</button>
          <table border="1" cellPadding="7" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
            <thead><tr style={th}><th>Tanggal</th><th>Karyawan</th><th>Shift</th><th>Jam masuk</th><th>Terlambat</th></tr></thead>
            <tbody>{lateRows.length === 0 ? <tr><td colSpan={5} style={{ textAlign: 'center' }}>Tidak ada keterlambatan.</td></tr> : lateRows.map((r) => <tr key={r.id}><td>{fmtDate(r.date)}</td><td>{r.employeeName} <span style={{ color: '#888' }}>{r.employeeNo}</span></td><td>{r.shiftName}</td><td>{r.clockIn}</td><td><b>{r.lateMinutes} menit</b></td></tr>)}</tbody>
          </table>
        </>
      )}

      {tab === 'schedule' && (
        <>
          {isHR && (
            <div style={panel} data-testid="bulk-form">
              <b>Atur jadwal massal</b>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px', margin: '10px 0' }}>
                <Field label="Dari" basis="150px"><input type="date" value={bulk.from} onChange={(e) => setBulk({ ...bulk, from: e.target.value })} style={inputStyle} /></Field>
                <Field label="Sampai" basis="150px"><input type="date" value={bulk.to} onChange={(e) => setBulk({ ...bulk, to: e.target.value })} style={inputStyle} /></Field>
                <Field label="Tindakan" basis="170px"><select value={bulk.mode} onChange={(e) => setBulk({ ...bulk, mode: e.target.value })} style={inputStyle}><option value="shift">Tetapkan shift</option><option value="off">Tetapkan libur</option><option value="clear">Hapus jadwal khusus</option></select></Field>
                {bulk.mode === 'shift' && <Field label="Shift" basis="200px"><select value={bulk.shiftId} onChange={(e) => setBulk({ ...bulk, shiftId: e.target.value })} style={inputStyle}><option value="">-- pilih --</option>{shifts.map((s) => <option key={s.id} value={s.id}>{s.name} ({s.startTime}-{s.endTime})</option>)}</select></Field>}
                <label style={{ alignSelf: 'end', fontSize: '13px' }}><input type="checkbox" checked={bulk.onlyWorkDays} onChange={(e) => setBulk({ ...bulk, onlyWorkDays: e.target.checked })} /> hanya hari kerja kalender</label>
              </div>
              <div style={{ maxHeight: '150px', overflowY: 'auto', border: '1px solid #ddd', background: '#fff', padding: '6px 10px', display: 'flex', flexWrap: 'wrap', gap: '4px 18px' }}>
                {emps.map((e) => <label key={e.id} style={{ fontSize: '13px', minWidth: '210px' }}><input type="checkbox" data-testid={`bulk-${e.employeeNo}`} checked={bulk.employeeIds.includes(e.id)} onChange={(ev) => setBulk({ ...bulk, employeeIds: ev.target.checked ? [...bulk.employeeIds, e.id] : bulk.employeeIds.filter((x) => x !== e.id) })} /> {e.fullName}</label>)}
              </div>
              <div style={{ marginTop: '10px' }}>
                <button onClick={() => setBulk({ ...bulk, employeeIds: emps.map((e) => e.id) })} style={btn('#6c757d')}>Pilih semua</button>
                <button data-testid="bulk-apply" disabled={bulk.employeeIds.length === 0 || (bulk.mode === 'shift' && !bulk.shiftId)} onClick={applyBulk} style={{ ...btn('#007bff'), padding: '7px 14px' }}>Terapkan ({bulk.employeeIds.length} karyawan)</button>
              </div>
            </div>
          )}
          <table border="1" cellPadding="6" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
            <thead><tr style={th}><th>Tanggal</th><th>Karyawan</th><th>Jadwal</th></tr></thead>
            <tbody>{schedules.length === 0 ? <tr><td colSpan={3} style={{ textAlign: 'center' }}>Tidak ada jadwal khusus bulan ini (memakai shift default karyawan & kalender kerja).</td></tr> : schedules.map((s) => <tr key={s.id}><td>{fmtDate(s.date)}</td><td>{empName(s.employeeId)}</td><td>{s.off ? 'Libur' : shiftName(s.shiftId)}</td></tr>)}</tbody>
          </table>
        </>
      )}

      {tab === 'shifts' && (
        <>
          {isHR && <button onClick={() => setShiftForm(emptyShift())} style={{ ...btn('#007bff'), padding: '8px 12px', fontWeight: 'bold' }}>➕ Tambah Shift</button>}
          {shiftForm && (
            <form onSubmit={saveShift} style={panel} data-testid="shift-form">
              <div style={{ display: 'flex', gap: '12px', flexWrap: 'wrap' }}>
                <Field label="Nama shift *" basis="200px"><input required value={shiftForm.name} onChange={(e) => setShiftForm({ ...shiftForm, name: e.target.value })} style={inputStyle} /></Field>
                <Field label="Jam masuk" basis="120px"><input type="time" required value={shiftForm.startTime} onChange={(e) => setShiftForm({ ...shiftForm, startTime: e.target.value })} style={inputStyle} /></Field>
                <Field label="Jam pulang" basis="120px"><input type="time" required value={shiftForm.endTime} onChange={(e) => setShiftForm({ ...shiftForm, endTime: e.target.value })} style={inputStyle} /></Field>
                <Field label="Istirahat (menit)" basis="130px"><input type="number" min="0" value={shiftForm.breakMinutes} onChange={(e) => setShiftForm({ ...shiftForm, breakMinutes: e.target.value })} style={inputStyle} /></Field>
                <Field label="Toleransi terlambat (menit)" basis="170px"><input type="number" min="0" value={shiftForm.lateToleranceMinutes} onChange={(e) => setShiftForm({ ...shiftForm, lateToleranceMinutes: e.target.value })} style={inputStyle} /></Field>
              </div>
              <div style={{ marginTop: '10px' }}><button type="submit" style={{ ...btn('#007bff'), padding: '8px 14px' }}>Simpan</button><button type="button" onClick={() => setShiftForm(null)} style={{ ...btn('#6c757d'), padding: '8px 14px' }}>Batal</button></div>
            </form>
          )}
          <table border="1" cellPadding="7" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px', marginTop: '12px' }}>
            <thead><tr style={th}><th>Shift</th><th>Jam</th><th>Istirahat</th><th>Toleransi</th><th>Aksi</th></tr></thead>
            <tbody>{shifts.length === 0 ? <tr><td colSpan={5} style={{ textAlign: 'center' }}>Belum ada shift.</td></tr> : shifts.map((s) => (
              <tr key={s.id}><td><b>{s.name}</b></td><td>{s.startTime} – {s.endTime}</td><td>{s.breakMinutes} mnt</td><td>{s.lateToleranceMinutes} mnt</td>
                <td>{isHR && <><button onClick={() => setShiftForm({ ...s, breakMinutes: String(s.breakMinutes), lateToleranceMinutes: String(s.lateToleranceMinutes) })} style={btn('#ffc107', '#000')}>Edit</button><button onClick={() => window.confirm(`Hapus shift ${s.name}?`) && act(() => api.del(`/shifts/${s.id}`)).then(loadBase)} style={btn('#dc3545')}>Hapus</button></>}</td></tr>
            ))}</tbody>
          </table>
        </>
      )}

      {tab === 'calendar' && settings && (
        <>
          <form onSubmit={saveSettings} style={panel} data-testid="cal-settings">
            <b>Hari kerja & aturan</b>
            <div style={{ display: 'flex', gap: '14px', flexWrap: 'wrap', margin: '10px 0' }}>
              {WEEK.map(([d, l]) => <label key={d} style={{ fontSize: '13px' }}><input type="checkbox" disabled={!isHR} checked={settings.workDays.map(String).includes(d)} onChange={() => toggleDay(d)} /> {l}</label>)}
            </div>
            <div style={{ display: 'flex', gap: '12px', flexWrap: 'wrap' }}>
              <Field label="Lembur dihitung mulai (menit)" basis="220px"><input type="number" min="1" disabled={!isHR} value={settings.overtimeMinMinutes} onChange={(e) => setSettings({ ...settings, overtimeMinMinutes: e.target.value })} style={inputStyle} /></Field>
              <Field label="Clock-in paling awal (menit sebelum shift)" basis="280px"><input type="number" min="0" disabled={!isHR} value={settings.clockInEarlyMinutes} onChange={(e) => setSettings({ ...settings, clockInEarlyMinutes: e.target.value })} style={inputStyle} /></Field>
            </div>
            {isHR && <div style={{ marginTop: '10px' }}><button type="submit" style={{ ...btn('#007bff'), padding: '8px 14px' }}>Simpan</button></div>}
          </form>
          <div style={{ display: 'flex', alignItems: 'center', gap: '10px', marginBottom: '8px' }}><b>Hari libur nasional / cuti bersama tahun</b><input type="number" value={year} onChange={(e) => setYear(e.target.value)} style={{ padding: '6px', width: '90px' }} /></div>
          {isHR && (
            <form onSubmit={addHoliday} style={{ display: 'flex', gap: '10px', marginBottom: '10px', flexWrap: 'wrap' }} data-testid="holiday-form">
              <input type="date" required value={hol.date} onChange={(e) => setHol({ ...hol, date: e.target.value })} style={{ padding: '7px' }} />
              <input required placeholder="Nama hari libur" value={hol.name} onChange={(e) => setHol({ ...hol, name: e.target.value })} style={{ padding: '7px', width: '260px' }} />
              <button type="submit" style={btn('#007bff')}>Tambah</button>
            </form>
          )}
          <table border="1" cellPadding="6" style={{ borderCollapse: 'collapse', fontSize: '13px', minWidth: '420px' }}>
            <thead><tr style={th}><th>Tanggal</th><th>Keterangan</th><th></th></tr></thead>
            <tbody>{holidays.length === 0 ? <tr><td colSpan={3} style={{ textAlign: 'center' }}>Belum ada hari libur terdaftar.</td></tr> : holidays.map((h) => <tr key={h.id}><td>{fmtDate(h.date)}</td><td>{h.name}</td><td>{isHR && <button onClick={() => act(() => api.del(`/holidays/${h.id}`)).then(() => safe(api.get(`/holidays?year=${year}`), setHolidays))} style={btn('#dc3545')}>Hapus</button>}</td></tr>)}</tbody>
          </table>
        </>
      )}

      {tab === 'corr' && (
        <table border="1" cellPadding="7" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
          <thead><tr style={th}><th>Karyawan</th><th>Tanggal</th><th>Koreksi</th><th>Alasan</th><th>Status</th><th>Aksi</th></tr></thead>
          <tbody>{corrs.length === 0 ? <tr><td colSpan={6} style={{ textAlign: 'center' }}>Belum ada koreksi.</td></tr> : corrs.map((c) => (
            <tr key={c.id}><td>{c.employeeName}</td><td>{fmtDate(c.date)}</td><td>{c.clockIn} – {c.clockOut || '-'}</td><td>{c.reason}</td><td><StatusBadge status={c.status} /></td>
              <td>{c.status === 'pending' && <><button onClick={() => decide(c, 'approve')} style={btn('#28a745')}>Setujui</button><button onClick={() => decide(c, 'reject')} style={btn('#dc3545')}>Tolak</button></>}</td></tr>
          ))}</tbody>
        </table>
      )}
    </div>
  );
}
