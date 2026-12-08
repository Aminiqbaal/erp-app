import React, { useState, useEffect, useMemo } from 'react';
import { api } from '../api';
import { auth } from '../firebase';
import { StatusBadge, btn, TabBar, Field, inputStyle, panel, fmtDate, monthNow, todayStr, hm } from '../components/hrShared';

const DAY_LABEL = { work: 'Hari kerja', rest: 'Hari libur/akhir pekan', holiday: 'Libur nasional' };

/**
 * Absensi saya: clock-in/out (waktu & identitas ditentukan server), riwayat bulanan, dan koreksi.
 * Koreksi diajukan karyawan/atasan dan disetujui atasan langsung atau Manager.
 */
export default function AttendanceModule({ role }) {
  const myUid = auth.currentUser?.uid;
  const [tab, setTab] = useState('today');
  const [today, setToday] = useState(null);
  const [todayErr, setTodayErr] = useState('');
  const [month, setMonth] = useState(monthNow());
  const [records, setRecords] = useState([]);
  const [corrs, setCorrs] = useState([]);
  const [emps, setEmps] = useState([]);
  const [busy, setBusy] = useState(false);
  const [form, setForm] = useState(null);

  const loadToday = async () => {
    try { setToday(await api.get('/attendance/today')); setTodayErr(''); } catch (error) { setToday(null); setTodayErr(error.message); }
  };
  const loadRecords = async () => { try { setRecords(await api.get(`/attendance/records?month=${month}`)); } catch { setRecords([]); } };
  const loadCorrs = async () => { try { setCorrs(await api.get('/attendance/corrections')); } catch { setCorrs([]); } };
  useEffect(() => { loadToday(); loadCorrs(); api.get('/employees').then(setEmps).catch(() => {}); }, []);
  useEffect(() => { loadRecords(); }, [month]);

  const clock = async (kind) => {
    setBusy(true);
    try {
      await api.post(`/attendance/${kind}`, {});
      await Promise.all([loadToday(), loadRecords()]);
    } catch (error) { alert(error.message); loadToday(); } finally { setBusy(false); }
  };

  const rec = today?.record;
  const canIn = today && !today.onLeave && !rec;
  const canOut = today && rec && rec.open === true;

  const stats = useMemo(() => {
    const present = records.filter((r) => r.clockIn).length;
    const late = records.filter((r) => r.lateMinutes > 0);
    return {
      present, lateCount: late.length, lateMin: late.reduce((a, r) => a + r.lateMinutes, 0),
      ot: records.reduce((a, r) => a + (r.overtimeMinutes || 0), 0), worked: records.reduce((a, r) => a + (r.workedMinutes || 0), 0),
    };
  }, [records]);

  const subs = emps.filter((e) => today && e.supervisorId === today.employee.id && e.recordStatus === 'active');
  const openForm = (date = todayStr(), r = null) => setForm({ employeeId: '', date, clockIn: r?.clockIn || '', clockOut: r?.clockOut || '', reason: '' });
  const submitCorr = async (ev) => {
    ev.preventDefault();
    try {
      await api.post('/attendance/corrections', form);
      setForm(null);
      await loadCorrs();
      alert('Koreksi diajukan, menunggu persetujuan atasan.');
    } catch (error) { alert(error.message); }
  };
  const decide = async (c, action) => {
    let body = {};
    if (action === 'reject') { const n = window.prompt('Alasan menolak koreksi:'); if (n === null) return; if (!n.trim()) return alert('Alasan wajib diisi.'); body = { note: n }; }
    else if (!window.confirm(`Setujui koreksi ${c.employeeName} tanggal ${fmtDate(c.date)}?`)) return;
    try { await api.post(`/attendance/corrections/${c.id}/${action}`, body); await Promise.all([loadCorrs(), loadRecords()]); } catch (error) { alert(error.message); loadCorrs(); }
  };
  const canDecide = (c) => c.status === 'pending' && (c.employeeUserId !== myUid || role === 'super_admin') && (role === 'manager' || role === 'super_admin' || c.supervisorUserId === myUid);

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <h2 style={{ color: '#000', marginTop: 0 }}>Absensi</h2>
      <TabBar tabs={[['today', 'Hari Ini & Riwayat'], ['corr', `Koreksi${corrs.filter((c) => c.status === 'pending').length ? ` (${corrs.filter((c) => c.status === 'pending').length})` : ''}`]]} value={tab} onChange={setTab} />

      {tab === 'today' && (
        <>
          {todayErr ? (
            <div style={{ background: '#fff3cd', color: '#856404', padding: '12px 16px', borderRadius: '6px' }}>{todayErr}</div>
          ) : today && (
            <div style={{ ...panel, display: 'flex', gap: '24px', alignItems: 'center', flexWrap: 'wrap' }} data-testid="today-card">
              <div>
                <div style={{ fontSize: '13px', color: '#666' }}>{fmtDate(today.date)} · {DAY_LABEL[today.dayType]}{today.holidayName ? ` (${today.holidayName})` : ''}</div>
                <div style={{ fontSize: '30px', fontWeight: 'bold' }}>{today.now} <span style={{ fontSize: '12px', color: '#888', fontWeight: 'normal' }}>WIB (waktu server)</span></div>
                <div style={{ fontSize: '13px' }}>{today.shift ? <>Shift <b>{today.shift.name}</b> {today.shift.start}–{today.shift.end}</> : 'Tidak ada shift terjadwal'}</div>
                {today.onLeave && <div style={{ color: '#d32f2f', fontSize: '13px', marginTop: '4px' }}>Anda sedang cuti hari ini.</div>}
                {today.dayType !== 'work' && !today.onLeave && <div style={{ color: '#856404', fontSize: '12px', marginTop: '4px' }}>Hari non-kerja: kehadiran dihitung sebagai lembur.</div>}
              </div>
              <div style={{ fontSize: '13px' }}>
                {rec ? (<>Masuk: <b>{rec.clockIn}</b>{rec.clockOut ? <> · Pulang: <b>{rec.clockOut}</b></> : <> · <i>belum pulang</i></>}{rec.lateMinutes > 0 && <div style={{ color: '#856404' }}>Terlambat {rec.lateMinutes} menit</div>}{rec.overtimeMinutes > 0 && <div>Lembur {hm(rec.overtimeMinutes)}</div>}</>) : 'Belum clock-in hari ini.'}
              </div>
              <div style={{ marginLeft: 'auto', display: 'flex', gap: '10px' }}>
                <button data-testid="clock-in" disabled={!canIn || busy} onClick={() => clock('clock-in')} style={{ ...btn(canIn ? '#28a745' : '#9bc9a6'), padding: '12px 22px', fontSize: '15px', fontWeight: 'bold', cursor: canIn ? 'pointer' : 'not-allowed' }}>⏱ Clock-in</button>
                <button data-testid="clock-out" disabled={!canOut || busy} onClick={() => clock('clock-out')} style={{ ...btn(canOut ? '#dc3545' : '#e5a5ab'), padding: '12px 22px', fontSize: '15px', fontWeight: 'bold', cursor: canOut ? 'pointer' : 'not-allowed' }}>⏹ Clock-out</button>
              </div>
            </div>
          )}

          <div style={{ display: 'flex', alignItems: 'center', gap: '10px', margin: '8px 0' }}>
            <b>Riwayat bulan:</b><input type="month" value={month} onChange={(e) => setMonth(e.target.value)} style={{ padding: '6px' }} />
            <button onClick={() => openForm()} style={{ ...btn('#17a2b8'), marginLeft: 'auto', padding: '7px 12px' }}>✏ Ajukan Koreksi</button>
          </div>
          <div style={{ display: 'flex', gap: '12px', flexWrap: 'wrap', marginBottom: '12px' }} data-testid="att-stats">
            {[['Hari hadir', stats.present], ['Terlambat', `${stats.lateCount}× (${stats.lateMin} mnt)`], ['Lembur', hm(stats.ot)], ['Jam kerja', hm(stats.worked)]].map(([l, v]) => (
              <div key={l} style={{ background: '#f4f6f8', borderRadius: '8px', padding: '10px 18px' }}><div style={{ fontSize: '12px', color: '#666' }}>{l}</div><div style={{ fontSize: '18px', fontWeight: 'bold' }}>{v}</div></div>
            ))}
          </div>

          {form && (
            <form onSubmit={submitCorr} style={panel} data-testid="corr-form">
              <div style={{ display: 'flex', gap: '12px', flexWrap: 'wrap' }}>
                {subs.length > 0 && (
                  <Field label="Untuk" basis="200px"><select value={form.employeeId} onChange={(e) => setForm({ ...form, employeeId: e.target.value })} style={inputStyle}><option value="">Saya sendiri</option>{subs.map((s) => <option key={s.id} value={s.id}>{s.fullName}</option>)}</select></Field>
                )}
                <Field label="Tanggal" basis="160px"><input type="date" required max={todayStr()} value={form.date} onChange={(e) => setForm({ ...form, date: e.target.value })} style={inputStyle} /></Field>
                <Field label="Jam masuk" basis="120px"><input type="time" required value={form.clockIn} onChange={(e) => setForm({ ...form, clockIn: e.target.value })} style={inputStyle} /></Field>
                <Field label="Jam pulang" basis="120px"><input type="time" value={form.clockOut} onChange={(e) => setForm({ ...form, clockOut: e.target.value })} style={inputStyle} /></Field>
                <Field label="Alasan *" basis="320px"><input required value={form.reason} onChange={(e) => setForm({ ...form, reason: e.target.value })} style={inputStyle} /></Field>
              </div>
              <div style={{ marginTop: '10px' }}><button type="submit" style={{ ...btn('#007bff'), padding: '8px 14px' }}>Ajukan</button><button type="button" onClick={() => setForm(null)} style={{ ...btn('#6c757d'), padding: '8px 14px' }}>Batal</button></div>
            </form>
          )}

          <table border="1" cellPadding="7" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
            <thead><tr style={{ background: '#eee' }}><th>Tanggal</th><th>Shift</th><th>Masuk</th><th>Pulang</th><th>Terlambat</th><th>Jam kerja</th><th>Lembur</th><th>Status</th><th></th></tr></thead>
            <tbody>
              {records.length === 0 ? <tr><td colSpan={9} style={{ textAlign: 'center' }}>Belum ada data kehadiran bulan ini.</td></tr> : records.map((r) => (
                <tr key={r.id}>
                  <td>{fmtDate(r.date)}</td><td>{r.shiftName || '-'}</td><td>{r.clockIn || '-'}</td><td>{r.clockOut || (r.open ? '…' : '-')}</td>
                  <td style={{ textAlign: 'center' }}>{r.lateMinutes ? `${r.lateMinutes} mnt` : '-'}</td><td>{hm(r.workedMinutes)}</td><td>{r.overtimeMinutes ? hm(r.overtimeMinutes) : '-'}</td>
                  <td><StatusBadge status={r.status} />{r.source === 'correction' ? <span style={{ fontSize: '10px', color: '#888' }}> (koreksi)</span> : null}</td>
                  <td><button onClick={() => openForm(r.date, r)} style={btn('#6c757d')}>Koreksi</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}

      {tab === 'corr' && (
        <table border="1" cellPadding="7" style={{ width: '100%', borderCollapse: 'collapse', fontSize: '13px' }}>
          <thead><tr style={{ background: '#eee' }}><th>Karyawan</th><th>Tanggal</th><th>Koreksi</th><th>Alasan</th><th>Status</th><th>Aksi</th></tr></thead>
          <tbody>
            {corrs.length === 0 ? <tr><td colSpan={6} style={{ textAlign: 'center' }}>Belum ada pengajuan koreksi.</td></tr> : corrs.map((c) => (
              <tr key={c.id}>
                <td><b>{c.employeeName}</b><div style={{ fontSize: '11px', color: '#777' }}>diajukan {c.requestedByEmail}</div></td><td>{fmtDate(c.date)}</td>
                <td>{c.clockIn} – {c.clockOut || '(tanpa pulang)'}</td><td>{c.reason}</td>
                <td><StatusBadge status={c.status} />{c.decisionNote ? <div style={{ fontSize: '11px', color: '#a94442' }}>{c.decisionNote}</div> : null}</td>
                <td style={{ whiteSpace: 'nowrap' }}>
                  {canDecide(c) && <><button onClick={() => decide(c, 'approve')} style={btn('#28a745')}>Setujui</button><button onClick={() => decide(c, 'reject')} style={btn('#dc3545')}>Tolak</button></>}
                  {c.status === 'pending' && c.requestedBy === myUid && <button onClick={async () => { try { await api.post(`/attendance/corrections/${c.id}/cancel`, {}); loadCorrs(); } catch (error) { alert(error.message); } }} style={btn('#6c757d')}>Batalkan</button>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}
