import React, { useState, useEffect, useCallback } from 'react';
import { api } from '../../api';
import { TabBar, downloadCsv } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, btn, inputStyle, rupiah, fmtDate, cell, headCell, tableStyle, todayISO,
} from '../procurement/procShared';

const TYPES = { truck: 'Truk', van: 'Van', pickup: 'Pickup', car: 'Mobil', motorcycle: 'Motor', other: 'Lainnya' };
const DOC_TYPES = ['STNK', 'KIR', 'Pajak Kendaraan', 'Asuransi', 'SIM Pengemudi', 'Lainnya'];
const empty = () => ({ plateNumber: '', type: 'truck', brand: '', model: '', year: '', fuelType: 'Solar', capacityKg: '', capacityM3: '', odometerKm: '', costPerKm: '', defaultDriver: '', notes: '' });

export default function FleetModule() {
  const [tab, setTab] = useState('fleet');
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🚛 Fleet Management</h2>
      <p style={{ color: '#666' }}>Register armada, dokumen & masa berlaku, jadwal perawatan, pencatatan penggunaan (jarak, BBM, kejadian), serta utilisasi dan biaya armada.</p>
      <TabBar tabs={[['fleet', 'Register armada'], ['alerts', 'Pengingat servis & dokumen'], ['report', 'Utilisasi & biaya']]} value={tab} onChange={setTab} />
      {tab === 'fleet' && <Register />}
      {tab === 'alerts' && <Alerts />}
      {tab === 'report' && <Report />}
    </div>
  );
}

function Register() {
  const vs = useData('/vehicles');
  const alerts = useData('/fleet/alerts');
  const [msg, setMsg] = useState(null);
  const [show, setShow] = useState(false);
  const [editing, setEditing] = useState(null);
  const [form, setForm] = useState(empty());
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const cnt = (id) => alerts.data.filter((a) => a.vehicleId === id).length;

  const open = (v) => {
    setEditing(v ? v.id : null);
    setForm(v ? { plateNumber: v.plateNumber, type: v.type, brand: v.brand || '', model: v.model || '', year: v.year || '', fuelType: v.fuelType || '', capacityKg: v.capacityKg || '', capacityM3: v.capacityM3 || '', odometerKm: v.odometerKm || '', costPerKm: v.costPerKm || '', defaultDriver: v.defaultDriver || '', notes: v.notes || '' } : empty());
    setShow(true); setDetail(null); setMsg(null);
  };
  const save = async () => {
    try {
      const n = (x) => Number(x || 0);
      const body = { ...form, year: n(form.year), capacityKg: n(form.capacityKg), capacityM3: n(form.capacityM3), odometerKm: n(form.odometerKm), costPerKm: n(form.costPerKm) };
      const saved = editing ? await api.put(`/vehicles/${editing}`, body) : await api.post('/vehicles', body);
      await vs.reload(); setShow(false); setDetail(saved); ok(`Kendaraan ${saved.plateNumber} tersimpan.`);
    } catch (e) { err(e.message); }
  };
  const reload = async (id, text) => {
    await Promise.all([vs.reload(), alerts.reload()]);
    try { setDetail(await api.get(`/vehicles/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };
  const f = (k, label, basis = '16%', type = 'text') => (
    <FormField label={label} basis={basis}><input type={type} value={form[k]} onChange={(e) => setForm({ ...form, [k]: e.target.value })} style={inputStyle} data-testid={`veh-${k}`} /></FormField>
  );

  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {vs.error && <Notice msg={{ type: 'err', text: vs.error }} onClose={() => {}} />}
      {!show && <button onClick={() => open(null)} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="new-vehicle">+ Kendaraan</button>}
      {show && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <h3 style={{ marginTop: 0 }}>{editing ? 'Ubah kendaraan' : 'Kendaraan baru'}</h3>
          <Grid>
            {f('plateNumber', 'Nomor polisi *', '16%')}
            <FormField label="Jenis" basis="14%"><select value={form.type} onChange={(e) => setForm({ ...form, type: e.target.value })} style={inputStyle}>{Object.entries(TYPES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            {f('brand', 'Merek', '14%')}{f('model', 'Model', '14%')}{f('year', 'Tahun', '8%', 'number')}{f('fuelType', 'Bahan bakar', '12%')}
            {f('capacityKg', 'Kapasitas (kg)', '14%', 'number')}{f('capacityM3', 'Kapasitas (m³)', '14%', 'number')}{f('odometerKm', 'Odometer (km)', '14%', 'number')}
            {f('costPerKm', 'Biaya per km (Rp)', '14%', 'number')}{f('defaultDriver', 'Pengemudi utama', '20%')}{f('notes', 'Catatan', '30%')}
          </Grid>
          <button onClick={save} style={btn('#007bff')} data-testid="save-vehicle">Simpan</button>
          <button onClick={() => setShow(false)} style={btn('#6c757d')}>Batal</button>
        </div>
      )}
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['No. polisi', 'Jenis', 'Merek/model', 'Kapasitas', 'Odometer', 'Pengemudi', 'Status', 'Pengingat', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {vs.data.map((v) => (
              <tr key={v.id} data-testid={`veh-row-${v.plateNumber}`}>
                <td style={cell}><b>{v.plateNumber}</b></td><td style={cell}>{TYPES[v.type]}</td><td style={cell}>{v.brand} {v.model}</td>
                <td style={cell}>{v.capacityKg || 0} kg / {v.capacityM3 || 0} m³</td><td style={cell}>{Number(v.odometerKm || 0).toLocaleString('id-ID')} km</td>
                <td style={cell}>{v.defaultDriver || '-'}</td><td style={cell}><PStatus status={v.status} /></td>
                <td style={cell}>{cnt(v.id) > 0 ? <span style={{ color: '#a71d2a' }}>⚠ {cnt(v.id)}</span> : '-'}</td>
                <td style={cell}><button onClick={() => reload(v.id)} style={btn('#17a2b8')}>Rincian</button></td>
              </tr>
            ))}
            {vs.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada kendaraan.</td></tr>}
          </tbody>
        </table>
      </div>
      {detail && <VehicleDetail v={detail} onClose={() => setDetail(null)} onEdit={() => open(detail)} onChanged={(t) => reload(detail.id, t)} onError={err} onDeleted={async () => { await vs.reload(); setDetail(null); ok('Kendaraan dihapus.'); }} />}
    </div>
  );
}

function VehicleDetail({ v, onClose, onEdit, onChanged, onError, onDeleted }) {
  const [tab, setTab] = useState('info');
  const [busy, setBusy] = useState(false);
  const [logs, setLogs] = useState([]);
  const [doc, setDoc] = useState({ type: 'STNK', number: '', issuedDate: '', expiryDate: '' });
  const [sch, setSch] = useState({ type: 'Servis berkala', intervalKm: 10000, intervalDays: 180, lastDate: '', lastKm: '' });
  const [mt, setMt] = useState({ type: '', notes: '' });
  const [done, setDone] = useState({ date: todayISO(), cost: '', odometerKm: '', vendor: '', notes: '' });
  const [lg, setLg] = useState({ date: todayISO(), type: 'trip', km: '', liters: '', cost: '', driverName: '', notes: '' });
  const today = todayISO();
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (path, body, text) => run(() => api.post(`/vehicles/${v.id}${path}`, body), text);
  const loadLogs = useCallback(() => api.get(`/vehicles/${v.id}/logs`).then(setLogs).catch(() => {}), [v.id]);
  useEffect(() => { loadLogs(); }, [loadLogs, v.odometerKm, v.status]);
  const n = (x) => Number(x || 0);
  const tabs = [['info', 'Profil & status'], ['docs', `Dokumen (${(v.documents || []).length})`], ['mnt', 'Perawatan'], ['logs', 'Penggunaan']];

  return (
    <Modal title={`${v.plateNumber} — ${TYPES[v.type]}`} onClose={onClose} width={1040}>
      <div style={{ marginBottom: '8px' }}><PStatus status={v.status} /></div>
      <TabBar tabs={tabs} value={tab} onChange={setTab} />
      {tab === 'info' && (
        <>
          <Grid>
            <KV label="Merek/model">{v.brand} {v.model} {v.year || ''}</KV><KV label="Bahan bakar">{v.fuelType}</KV><KV label="Kapasitas">{v.capacityKg || 0} kg / {v.capacityM3 || 0} m³</KV>
            <KV label="Odometer">{Number(v.odometerKm || 0).toLocaleString('id-ID')} km</KV><KV label="Biaya per km">{rupiah(v.costPerKm)}</KV><KV label="Pengemudi utama">{v.defaultDriver}</KV>
            {v.status === 'assigned' ? <KV label="Transport order aktif">{v.currentTransportOrderId}</KV> : null}
          </Grid>
          <div style={{ margin: '10px 0' }}>
            <button onClick={onEdit} style={btn('#007bff')}>Ubah data</button>
            {v.status === 'available' && <button disabled={busy} onClick={() => { const x = window.prompt('Alasan menonaktifkan (wajib):'); if (x && x.trim()) post('/status', { status: 'inactive', note: x }, 'Kendaraan dinonaktifkan.'); }} style={btn('#6c757d')}>Nonaktifkan</button>}
            {v.status === 'inactive' && <button disabled={busy} onClick={() => { const x = window.prompt('Alasan mengaktifkan (wajib):'); if (x && x.trim()) post('/status', { status: 'available', note: x }, 'Kendaraan diaktifkan.'); }} style={btn('#28a745')}>Aktifkan</button>}
            {['available', 'inactive'].includes(v.status) && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus kendaraan ini?')) { try { await api.del(`/vehicles/${v.id}`); await onDeleted(); } catch (e) { onError(e.message); } } }} style={btn('#dc3545')}>Hapus</button>}
          </div>
        </>
      )}
      {tab === 'docs' && (
        <div>
          <table style={tableStyle}>
            <thead><tr>{['Jenis', 'Nomor', 'Terbit', 'Kedaluwarsa', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {(v.documents || []).map((d) => (
                <tr key={d.id}>
                  <td style={cell}>{d.type}</td><td style={cell}>{d.number || '-'}</td><td style={cell}>{d.issuedDate ? fmtDate(d.issuedDate) : '-'}</td>
                  <td style={{ ...cell, color: d.expiryDate && d.expiryDate < today ? '#a71d2a' : '#333' }}>{d.expiryDate ? `${fmtDate(d.expiryDate)}${d.expiryDate < today ? ' (kedaluwarsa)' : ''}` : '-'}</td>
                  <td style={cell}><button disabled={busy} onClick={() => run(() => api.del(`/vehicles/${v.id}/documents/${d.id}`), 'Dokumen dihapus.')} style={btn('#dc3545')}>Hapus</button></td>
                </tr>
              ))}
              {!(v.documents || []).length && <tr><td colSpan={5} style={{ ...cell, color: '#888', textAlign: 'center' }}>Belum ada dokumen. STNK/KIR/Pajak yang kedaluwarsa memblokir penugasan.</td></tr>}
            </tbody>
          </table>
          <div style={{ background: '#f9f9f9', padding: '10px', marginTop: '10px', borderRadius: '6px' }}>
            <Grid>
              <FormField label="Jenis" basis="18%"><input list="veh-doc-types" value={doc.type} onChange={(e) => setDoc({ ...doc, type: e.target.value })} style={inputStyle} data-testid="vdoc-type" /><datalist id="veh-doc-types">{DOC_TYPES.map((t) => <option key={t} value={t} />)}</datalist></FormField>
              <FormField label="Nomor" basis="22%"><input value={doc.number} onChange={(e) => setDoc({ ...doc, number: e.target.value })} style={inputStyle} /></FormField>
              <FormField label="Terbit" basis="16%"><input type="date" value={doc.issuedDate} onChange={(e) => setDoc({ ...doc, issuedDate: e.target.value })} style={inputStyle} /></FormField>
              <FormField label="Kedaluwarsa" basis="16%"><input type="date" value={doc.expiryDate} onChange={(e) => setDoc({ ...doc, expiryDate: e.target.value })} style={inputStyle} data-testid="vdoc-exp" /></FormField>
            </Grid>
            <button disabled={busy} onClick={() => post('/documents', doc, 'Dokumen ditambahkan.')} style={btn('#17a2b8')} data-testid="add-vdoc">+ Tambah dokumen</button>
          </div>
        </div>
      )}
      {tab === 'mnt' && (
        <div>
          <b>Jadwal perawatan berkala</b>
          <table style={tableStyle}>
            <thead><tr>{['Jenis', 'Interval', 'Terakhir', 'Berikutnya', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {(v.schedules || []).map((s) => {
                const nd = s.intervalDays > 0 && s.lastDate ? new Date(new Date(s.lastDate).getTime() + s.intervalDays * 86400000).toISOString().slice(0, 10) : null;
                const nk = s.intervalKm > 0 ? Number(s.lastKm || 0) + Number(s.intervalKm) : null;
                return (
                  <tr key={s.id}>
                    <td style={cell}>{s.type}</td><td style={cell}>{s.intervalKm ? `${s.intervalKm} km` : ''} {s.intervalDays ? `${s.intervalDays} hari` : ''}</td>
                    <td style={cell}>{s.lastDate ? fmtDate(s.lastDate) : '-'} {s.lastKm ? `@ ${s.lastKm} km` : ''}</td>
                    <td style={cell}>{nd ? fmtDate(nd) : ''} {nk ? `/ ${nk} km` : ''}</td>
                    <td style={cell}><button disabled={busy} onClick={() => run(() => api.del(`/vehicles/${v.id}/schedules/${s.id}`), 'Jadwal dihapus.')} style={btn('#dc3545')}>Hapus</button></td>
                  </tr>
                );
              })}
              {!(v.schedules || []).length && <tr><td colSpan={5} style={{ ...cell, color: '#888', textAlign: 'center' }}>Belum ada jadwal.</td></tr>}
            </tbody>
          </table>
          <div style={{ background: '#f9f9f9', padding: '10px', margin: '8px 0', borderRadius: '6px' }}>
            <Grid>
              <FormField label="Jenis perawatan" basis="22%"><input value={sch.type} onChange={(e) => setSch({ ...sch, type: e.target.value })} style={inputStyle} data-testid="sch-type" /></FormField>
              <FormField label="Interval (km)" basis="14%"><input type="number" min="0" value={sch.intervalKm} onChange={(e) => setSch({ ...sch, intervalKm: e.target.value })} style={inputStyle} data-testid="sch-km" /></FormField>
              <FormField label="Interval (hari)" basis="14%"><input type="number" min="0" value={sch.intervalDays} onChange={(e) => setSch({ ...sch, intervalDays: e.target.value })} style={inputStyle} data-testid="sch-days" /></FormField>
              <FormField label="Servis terakhir" basis="16%"><input type="date" value={sch.lastDate} onChange={(e) => setSch({ ...sch, lastDate: e.target.value })} style={inputStyle} data-testid="sch-last" /></FormField>
              <FormField label="Odometer saat itu" basis="14%"><input type="number" min="0" value={sch.lastKm} onChange={(e) => setSch({ ...sch, lastKm: e.target.value })} style={inputStyle} data-testid="sch-lastkm" /></FormField>
            </Grid>
            <button disabled={busy} onClick={() => post('/schedules', { ...sch, intervalKm: n(sch.intervalKm), intervalDays: n(sch.intervalDays), lastKm: n(sch.lastKm) }, 'Jadwal ditambahkan.')} style={btn('#17a2b8')} data-testid="add-sch">+ Jadwal</button>
          </div>
          {v.status === 'available' && (
            <div style={{ background: '#fffaf0', padding: '10px', borderRadius: '6px' }}>
              <b>Jadwalkan perawatan sekarang</b> (kendaraan tidak tersedia untuk penugasan selama perawatan)
              <Grid>
                <FormField label="Jenis" basis="25%"><input value={mt.type} onChange={(e) => setMt({ ...mt, type: e.target.value })} style={inputStyle} placeholder="sama dengan jadwal agar tercatat" data-testid="mt-type" /></FormField>
                <FormField label="Catatan" basis="40%"><input value={mt.notes} onChange={(e) => setMt({ ...mt, notes: e.target.value })} style={inputStyle} /></FormField>
              </Grid>
              <button disabled={busy || !mt.type.trim()} onClick={() => post('/maintenance/start', mt, 'Kendaraan masuk perawatan.')} style={btn('#ffc107', '#000')} data-testid="mt-start">Mulai perawatan</button>
            </div>
          )}
          {v.status === 'maintenance' && (
            <div style={{ background: '#f6fff6', padding: '10px', borderRadius: '6px' }}>
              <b>Selesaikan perawatan: {v.maintenanceOpen?.type}</b>
              <Grid>
                <FormField label="Tanggal" basis="15%"><input type="date" max={today} value={done.date} onChange={(e) => setDone({ ...done, date: e.target.value })} style={inputStyle} /></FormField>
                <FormField label="Biaya (Rp)" basis="15%"><input type="number" min="0" value={done.cost} onChange={(e) => setDone({ ...done, cost: e.target.value })} style={inputStyle} data-testid="mt-cost" /></FormField>
                <FormField label="Odometer (km)" basis="15%"><input type="number" min="0" value={done.odometerKm} onChange={(e) => setDone({ ...done, odometerKm: e.target.value })} style={inputStyle} data-testid="mt-odo" /></FormField>
                <FormField label="Bengkel" basis="20%"><input value={done.vendor} onChange={(e) => setDone({ ...done, vendor: e.target.value })} style={inputStyle} /></FormField>
              </Grid>
              <button disabled={busy} onClick={() => post('/maintenance/complete', { ...done, cost: n(done.cost), odometerKm: n(done.odometerKm) }, 'Perawatan selesai; kendaraan tersedia kembali.')} style={btn('#28a745')} data-testid="mt-done">Selesai & aktifkan kembali</button>
            </div>
          )}
          {(v.maintenanceLog || []).length > 0 && (
            <table style={{ ...tableStyle, marginTop: '10px' }}>
              <thead><tr>{['Tanggal', 'Jenis', 'Biaya', 'Odometer', 'Bengkel'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>{[...v.maintenanceLog].reverse().map((m, i) => <tr key={i}><td style={cell}>{fmtDate(m.date)}</td><td style={cell}>{m.type}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(m.cost)}</td><td style={cell}>{m.odometerKm} km</td><td style={cell}>{m.vendor || '-'}</td></tr>)}</tbody>
            </table>
          )}
        </div>
      )}
      {tab === 'logs' && (
        <div>
          <div style={{ background: '#f9f9f9', padding: '10px', borderRadius: '6px', marginBottom: '10px' }}>
            <b>Catat penggunaan</b>
            <Grid>
              <FormField label="Tanggal" basis="14%"><input type="date" max={today} value={lg.date} onChange={(e) => setLg({ ...lg, date: e.target.value })} style={inputStyle} /></FormField>
              <FormField label="Jenis" basis="14%"><select value={lg.type} onChange={(e) => setLg({ ...lg, type: e.target.value })} style={inputStyle} data-testid="log-type"><option value="trip">Perjalanan</option><option value="fuel">BBM</option><option value="incident">Kejadian</option><option value="other">Lainnya</option></select></FormField>
              <FormField label="Jarak (km)" basis="11%"><input type="number" min="0" value={lg.km} onChange={(e) => setLg({ ...lg, km: e.target.value })} style={inputStyle} data-testid="log-km" /></FormField>
              <FormField label="BBM (liter)" basis="11%"><input type="number" min="0" value={lg.liters} onChange={(e) => setLg({ ...lg, liters: e.target.value })} style={inputStyle} data-testid="log-liters" /></FormField>
              <FormField label="Biaya (Rp)" basis="13%"><input type="number" min="0" value={lg.cost} onChange={(e) => setLg({ ...lg, cost: e.target.value })} style={inputStyle} data-testid="log-cost" /></FormField>
              <FormField label="Pengemudi" basis="16%"><input value={lg.driverName} onChange={(e) => setLg({ ...lg, driverName: e.target.value })} style={inputStyle} /></FormField>
              <FormField label="Catatan / uraian kejadian" basis="100%"><input value={lg.notes} onChange={(e) => setLg({ ...lg, notes: e.target.value })} style={inputStyle} /></FormField>
            </Grid>
            <button disabled={busy} onClick={() => post('/logs', { ...lg, km: n(lg.km), liters: n(lg.liters), cost: n(lg.cost) }, 'Catatan penggunaan tersimpan.')} style={btn('#28a745')} data-testid="add-log">Simpan catatan</button>
          </div>
          <table style={tableStyle}>
            <thead><tr>{['Tanggal', 'Jenis', 'Jarak', 'Liter', 'Biaya', 'Pengemudi', 'Catatan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {logs.map((l) => <tr key={l.id}><td style={cell}>{fmtDate(l.date)}</td><td style={cell}>{l.type}</td><td style={cell}>{l.km || '-'}</td><td style={cell}>{l.liters || '-'}</td><td style={{ ...cell, textAlign: 'right' }}>{l.cost ? rupiah(l.cost) : '-'}</td><td style={cell}>{l.driverName || '-'}</td><td style={cell}>{l.notes || '-'}</td></tr>)}
              {logs.length === 0 && <tr><td colSpan={7} style={{ ...cell, color: '#888', textAlign: 'center' }}>Belum ada catatan.</td></tr>}
            </tbody>
          </table>
        </div>
      )}
    </Modal>
  );
}

function Alerts() {
  const a = useData('/fleet/alerts');
  return (
    <div style={{ overflowX: 'auto' }}>
      {a.error && <Notice msg={{ type: 'err', text: a.error }} onClose={() => {}} />}
      <table style={tableStyle}>
        <thead><tr>{['Tingkat', 'Kendaraan', 'Pengingat', 'Jatuh tempo', 'Keterangan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {a.data.map((x, i) => <tr key={i} data-testid={`alert-${i}`}><td style={cell}><PStatus status={x.severity} /></td><td style={cell}><b>{x.plateNumber}</b></td><td style={cell}>{x.title}</td><td style={cell}>{x.dueDate ? fmtDate(x.dueDate) : '-'}</td><td style={cell}>{x.detail}</td></tr>)}
          {a.data.length === 0 && <tr><td colSpan={5} style={{ ...cell, textAlign: 'center', color: '#155724' }}>✅ Tidak ada dokumen/servis yang perlu ditindaklanjuti.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}

function Report() {
  const now = new Date();
  const [from, setFrom] = useState(`${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-01`);
  const [to, setTo] = useState(todayISO());
  const [rep, setRep] = useState(null);
  const [error, setError] = useState('');
  const load = useCallback(async () => { try { setRep(await api.get(`/fleet/report?from=${from}&to=${to}`)); setError(''); } catch (e) { setError(e.message); } }, [from, to]);
  useEffect(() => { load(); }, [load]);
  const exportCsv = () => rep && downloadCsv(`biaya-armada-${rep.from}_${rep.to}.csv`, [
    ['No. polisi', 'Jenis', 'Perjalanan', 'Jarak km', 'BBM liter', 'Biaya BBM', 'Biaya perawatan', 'Biaya lain', 'Total biaya', 'Biaya/km', 'Km/liter', 'Hari aktif', 'Utilisasi %'],
    ...rep.rows.map((r) => [r.plateNumber, r.type, r.trips, r.km, r.fuelLiters, r.fuelCost, r.maintenanceCost, r.otherCost, r.totalCost, r.costPerKm, r.kmPerLiter, r.activeDays, r.utilizationPct]),
  ]);
  return (
    <div>
      <div style={{ display: 'flex', gap: '8px', alignItems: 'center', marginBottom: '10px' }}>
        <label>Dari <input type="date" value={from} onChange={(e) => setFrom(e.target.value)} style={{ padding: '5px' }} /></label>
        <label>Sampai <input type="date" value={to} onChange={(e) => setTo(e.target.value)} style={{ padding: '5px' }} /></label>
        <button onClick={exportCsv} style={btn('#6c757d')} disabled={!rep}>Ekspor CSV</button>
      </div>
      {error && <Notice msg={{ type: 'err', text: error }} onClose={() => setError('')} />}
      {rep && (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['No. polisi', 'Perjalanan', 'Jarak (km)', 'BBM (L)', 'Biaya BBM', 'Perawatan', 'Lain-lain', 'Total biaya', 'Biaya/km', 'Km/L', 'Utilisasi'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {rep.rows.map((r) => (
                <tr key={r.vehicleId} data-testid={`fr-${r.plateNumber}`}>
                  <td style={cell}><b>{r.plateNumber}</b></td><td style={cell}>{r.trips}</td><td style={cell}>{r.km}</td><td style={cell}>{r.fuelLiters}</td>
                  <td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.fuelCost)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.maintenanceCost)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.otherCost)}</td>
                  <td style={{ ...cell, textAlign: 'right' }}><b>{rupiah(r.totalCost)}</b></td><td style={cell}>{r.costPerKm ? rupiah(r.costPerKm) : '-'}</td><td style={cell}>{r.kmPerLiter || '-'}</td>
                  <td style={cell}>{r.utilizationPct}% <span style={{ fontSize: '11px', color: '#777' }}>({r.activeDays}/{rep.days} hari)</span></td>
                </tr>
              ))}
              <tr style={{ background: '#f1f1f1', fontWeight: 'bold' }}><td style={cell} colSpan={2}>Total</td><td style={cell}>{rep.totals.km}</td><td style={cell} colSpan={4} /><td style={{ ...cell, textAlign: 'right' }}>{rupiah(rep.totals.cost)}</td><td style={cell} colSpan={3} /></tr>
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
