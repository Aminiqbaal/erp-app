import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, todayISO, normRole,
} from '../procurement/procShared';

const num = (v) => (v === '' || v === null || v === undefined ? 0 : Number(v));
const fmtQty = (v) => Number(v || 0).toLocaleString('id-ID', { maximumFractionDigits: 2 });
const DAYS = [[1, 'Sen'], [2, 'Sel'], [3, 'Rab'], [4, 'Kam'], [5, 'Jum'], [6, 'Sab'], [7, 'Min']];
const TYPE = { machine: 'Mesin', line: 'Lini produksi', area: 'Area kerja' };
const WSTAT = { available: 'Tersedia', maintenance: 'Perawatan', down: 'Rusak / berhenti' };
const KIND = { breakdown: 'Kerusakan mesin', maintenance: 'Perawatan', setup: 'Setup / ganti produk', material_wait: 'Menunggu material', no_operator: 'Tanpa operator', power: 'Listrik / utilitas', quality: 'Masalah kualitas', other: 'Lainnya' };
const addDaysISO = (iso, n) => { const d = new Date(`${iso}T00:00:00`); d.setDate(d.getDate() + n); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; };

const WSTYLE = { available: ['#d4edda', '#155724'], maintenance: ['#fff3cd', '#856404'], down: ['#f8d7da', '#721c24'] };
const WStatus = ({ s }) => <span style={{ background: (WSTYLE[s] || WSTYLE.available)[0], color: (WSTYLE[s] || WSTYLE.available)[1], padding: '2px 8px', borderRadius: '10px', fontSize: '12px' }}>{WSTAT[s] || s}</span>;

export default function WorkCenterModule({ role }) {
  const [tab, setTab] = useState('list');
  const wcs = useData('/work-centers');
  const r = normRole(role);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>⚙️ Work Center Management</h2>
      <p style={{ color: '#666' }}>
        Kelola mesin, lini, atau area kerja sebagai sumber daya produksi: kapasitas &amp; kalender, benturan jadwal, downtime, utilisasi, dan hambatan (bottleneck).
      </p>
      {wcs.error && <Notice msg={{ type: 'err', text: wcs.error }} onClose={() => {}} />}
      <TabBar tabs={[['list', 'Daftar work center'], ['schedule', 'Jadwal & kapasitas'], ['downtime', 'Downtime'], ['util', 'Utilisasi & bottleneck']]} value={tab} onChange={setTab} />
      {tab === 'list' && <WcList wcs={wcs} role={r} />}
      {tab === 'schedule' && <WcSchedule wcs={wcs.data} role={r} />}
      {tab === 'downtime' && <WcDowntime wcs={wcs.data} role={r} />}
      {tab === 'util' && <WcUtil />}
    </div>
  );
}

function WcList({ wcs, role }) {
  const isAdmin = ['admin', 'super_admin'].includes(role);
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const refresh = async (doc, text) => { await wcs.reload(); setDetail(doc ? await api.get(`/work-centers/${doc.id}`).catch(() => doc) : null); if (text) ok(text); };

  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {isAdmin && <button onClick={() => setForm({})} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="wc-new">+ Work center baru</button>}
      <table style={tableStyle}>
        <thead><tr>{['Kode', 'Nama', 'Jenis', 'Kapasitas/hari', 'Hari kerja', 'Tenaga kerja', 'Tarif/jam (TK + OH)', 'Status', 'Aktif', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {wcs.data.map((w) => (
            <tr key={w.id} data-testid={`wc-row-${w.code}`} style={{ opacity: w.active === false ? 0.55 : 1 }}>
              <td style={cell}><b>{w.code}</b></td><td style={cell}>{w.name}</td><td style={cell}>{TYPE[w.type]}</td><td style={cell}>{fmtQty(w.minutesPerDay)} menit</td>
              <td style={cell}>{(w.workDays || []).map((d) => DAYS.find((x) => x[0] === d)?.[1]).join(' ')}</td><td style={cell}>{w.workers}</td>
              <td style={cell}>{fmtQty(w.laborRatePerHour)} + {fmtQty(w.overheadRatePerHour)}</td><td style={cell}><WStatus s={w.status} /></td><td style={cell}>{w.active === false ? 'Tidak' : 'Ya'}</td>
              <td style={cell}><button onClick={() => api.get(`/work-centers/${w.id}`).then(setDetail).catch((e) => err(e.message))} style={btn('#17a2b8')} data-testid={`wc-open-${w.code}`}>Rincian</button></td>
            </tr>
          ))}
          {wcs.data.length === 0 && <tr><td colSpan={10} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada work center.</td></tr>}
        </tbody>
      </table>
      {form && <WcForm wc={form.wc} onClose={() => setForm(null)} onError={err} onSaved={async (doc) => { setForm(null); await refresh(doc, `Work center ${doc.code} tersimpan.`); }} />}
      {detail && <WcDetail wc={detail} role={role} onClose={() => setDetail(null)} onChanged={refresh} onError={err} onEdit={() => { setForm({ wc: detail }); setDetail(null); }} />}
    </div>
  );
}

function WcForm({ wc, onClose, onSaved, onError }) {
  const [f, setF] = useState({
    code: wc?.code || '', name: wc?.name || '', type: wc?.type || 'machine', description: wc?.description || '', machineModel: wc?.machineModel || '',
    maxUnitsPerHour: wc?.maxUnitsPerHour || 0, efficiencyPct: wc?.efficiencyPct || 85, workers: wc?.workers || 0, setupMinutes: wc?.setupMinutes || 0,
    laborRatePerHour: wc?.laborRatePerHour || 0, overheadRatePerHour: wc?.overheadRatePerHour || 0, active: wc ? wc.active !== false : true,
  });
  const [shifts, setShifts] = useState(wc?.shifts?.length ? wc.shifts.map((s) => ({ ...s })) : [{ name: 'Shift 1', start: '08:00', end: '16:00', breakMinutes: 60 }]);
  const [days, setDays] = useState(wc?.workDays?.length ? wc.workDays : [1, 2, 3, 4, 5]);
  const [holidays, setHolidays] = useState((wc?.holidays || []).join('\n'));
  const [busy, setBusy] = useState(false);
  const set = (k, v) => setF({ ...f, [k]: v });
  const setS = (i, patch) => setShifts(shifts.map((s, k) => (k === i ? { ...s, ...patch } : s)));
  const preview = Math.round(shifts.reduce((a, s) => {
    const m = (x) => { const [h, mm] = String(x).split(':').map(Number); return h * 60 + mm; };
    const d = m(s.end) - m(s.start) - num(s.breakMinutes);
    return a + (Number.isFinite(d) && d > 0 ? d : 0);
  }, 0) * num(f.efficiencyPct) / 100);
  const save = async () => {
    setBusy(true);
    try {
      const body = {
        ...f, maxUnitsPerHour: num(f.maxUnitsPerHour), efficiencyPct: num(f.efficiencyPct), workers: Math.trunc(num(f.workers)), setupMinutes: num(f.setupMinutes),
        laborRatePerHour: num(f.laborRatePerHour), overheadRatePerHour: num(f.overheadRatePerHour),
        shifts: shifts.map((s) => ({ ...s, breakMinutes: num(s.breakMinutes) })), workDays: days, holidays: holidays.split(/[\s,;]+/).filter(Boolean),
      };
      const doc = wc ? await api.put(`/work-centers/${wc.id}`, body) : await api.post('/work-centers', body);
      await onSaved(doc);
    } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  return (
    <Modal title={wc ? `Ubah ${wc.code}` : 'Work center baru'} onClose={onClose} width={980}>
      <Grid>
        <FormField label="Kode *" basis="14%"><input value={f.code} maxLength={20} onChange={(e) => set('code', e.target.value.toUpperCase())} style={inputStyle} data-testid="wf-code" /></FormField>
        <FormField label="Nama *" basis="28%"><input value={f.name} maxLength={80} onChange={(e) => set('name', e.target.value)} style={inputStyle} data-testid="wf-name" /></FormField>
        <FormField label="Jenis *" basis="16%"><select value={f.type} onChange={(e) => set('type', e.target.value)} style={inputStyle} data-testid="wf-type">{Object.entries(TYPE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
        <FormField label="Model / spesifikasi mesin" basis="26%"><input value={f.machineModel} maxLength={100} onChange={(e) => set('machineModel', e.target.value)} style={inputStyle} /></FormField>
        <FormField label="Maks unit/jam" basis="12%"><input type="number" min="0" step="any" value={f.maxUnitsPerHour} onChange={(e) => set('maxUnitsPerHour', e.target.value)} style={inputStyle} /></FormField>
      </Grid>
      <Grid>
        <FormField label="Efisiensi (%)" basis="12%"><input type="number" min="10" max="100" value={f.efficiencyPct} onChange={(e) => set('efficiencyPct', e.target.value)} style={inputStyle} data-testid="wf-eff" /></FormField>
        <FormField label="Tenaga kerja" basis="12%"><input type="number" min="0" value={f.workers} onChange={(e) => set('workers', e.target.value)} style={inputStyle} data-testid="wf-workers" /></FormField>
        <FormField label="Setup standar (menit)" basis="16%"><input type="number" min="0" step="any" value={f.setupMinutes} onChange={(e) => set('setupMinutes', e.target.value)} style={inputStyle} /></FormField>
        <FormField label="Tarif tenaga kerja / jam" basis="18%"><input type="number" min="0" step="any" value={f.laborRatePerHour} onChange={(e) => set('laborRatePerHour', e.target.value)} style={inputStyle} data-testid="wf-labor" /></FormField>
        <FormField label="Tarif overhead / jam" basis="18%"><input type="number" min="0" step="any" value={f.overheadRatePerHour} onChange={(e) => set('overheadRatePerHour', e.target.value)} style={inputStyle} data-testid="wf-oh" /></FormField>
        {wc && <FormField label="Aktif" basis="10%"><select value={f.active ? '1' : '0'} onChange={(e) => set('active', e.target.value === '1')} style={inputStyle}><option value="1">Ya</option><option value="0">Tidak</option></select></FormField>}
      </Grid>
      <h4 style={{ margin: '8px 0 4px' }}>Shift kerja <span style={{ fontWeight: 'normal', color: '#666', fontSize: '13px' }}>— kapasitas harian ≈ <b data-testid="wf-capacity">{preview}</b> menit</span></h4>
      <table style={tableStyle}>
        <thead><tr>{['Nama', 'Mulai', 'Selesai', 'Istirahat (menit)', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{shifts.map((s, i) => (
          <tr key={i}>
            <td style={cell}><input value={s.name} maxLength={30} onChange={(e) => setS(i, { name: e.target.value })} style={inputStyle} data-testid={`ws-name-${i}`} /></td>
            <td style={cell}><input type="time" value={s.start} onChange={(e) => setS(i, { start: e.target.value })} style={inputStyle} data-testid={`ws-start-${i}`} /></td>
            <td style={cell}><input type="time" value={s.end} onChange={(e) => setS(i, { end: e.target.value })} style={inputStyle} data-testid={`ws-end-${i}`} /></td>
            <td style={cell}><input type="number" min="0" value={s.breakMinutes} onChange={(e) => setS(i, { breakMinutes: e.target.value })} style={{ ...inputStyle, width: '90px' }} data-testid={`ws-break-${i}`} /></td>
            <td style={cell}>{shifts.length > 1 && <button onClick={() => setShifts(shifts.filter((_, k) => k !== i))} style={btn('#dc3545')}>×</button>}</td>
          </tr>
        ))}</tbody>
      </table>
      {shifts.length < 4 && <button onClick={() => setShifts([...shifts, { name: `Shift ${shifts.length + 1}`, start: '16:00', end: '23:00', breakMinutes: 30 }])} style={{ ...btn('#17a2b8'), marginTop: '6px' }}>+ Shift</button>}
      <div style={{ margin: '10px 0' }}>
        <b style={{ fontSize: '13px' }}>Hari kerja: </b>
        {DAYS.map(([n, l]) => <label key={n} style={{ marginRight: '10px' }}><input type="checkbox" checked={days.includes(n)} onChange={() => setDays(days.includes(n) ? days.filter((x) => x !== n) : [...days, n])} data-testid={`wd-${n}`} /> {l}</label>)}
      </div>
      <FormField label="Hari libur (YYYY-MM-DD, pisahkan dengan spasi/koma/baris baru)" basis="100%"><textarea value={holidays} onChange={(e) => setHolidays(e.target.value)} rows={2} style={{ ...inputStyle, fontFamily: 'inherit' }} /></FormField>
      <FormField label="Deskripsi" basis="100%"><input value={f.description} maxLength={300} onChange={(e) => set('description', e.target.value)} style={inputStyle} /></FormField>
      <button disabled={busy} onClick={save} style={{ ...btn('#28a745'), marginTop: '8px' }} data-testid="wf-save">{busy ? 'Menyimpan…' : 'Simpan'}</button>
    </Modal>
  );
}

function WcDetail({ wc, role, onClose, onChanged, onError, onEdit }) {
  const isAdmin = ['admin', 'super_admin'].includes(role);
  const isMgr = ['manager', 'admin', 'super_admin'].includes(role);
  const [busy, setBusy] = useState(false);
  const act = async (fn, text) => { setBusy(true); try { const d = await fn(); await onChanged(d, text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const setStatus = (s) => {
    const note = s === 'available' ? '' : window.prompt('Alasan (wajib):');
    if (s !== 'available' && !(note && note.trim())) return;
    act(() => api.post(`/work-centers/${wc.id}/status`, { status: s, note: note || '' }), `Status diubah menjadi ${WSTAT[s]}.`);
  };
  return (
    <Modal title={`${wc.code} — ${wc.name}`} onClose={onClose} width={900}>
      <Grid>
        <KV label="Jenis">{TYPE[wc.type]}</KV><KV label="Status"><WStatus s={wc.status} /></KV><KV label="Kapasitas/hari">{fmtQty(wc.minutesPerDay)} menit (efisiensi {wc.efficiencyPct}%)</KV>
        <KV label="Tenaga kerja">{wc.workers}</KV><KV label="Setup standar">{wc.setupMinutes} menit</KV><KV label="Maks unit/jam">{wc.maxUnitsPerHour || '-'}</KV>
        <KV label="Tarif tenaga kerja/jam">{fmtQty(wc.laborRatePerHour)}</KV><KV label="Tarif overhead/jam">{fmtQty(wc.overheadRatePerHour)}</KV><KV label="Model mesin">{wc.machineModel || '-'}</KV>
      </Grid>
      {wc.statusNote && <p style={{ color: '#856404' }}><b>Catatan status:</b> {wc.statusNote}</p>}
      <p style={{ margin: '6px 0' }}><b>Shift:</b> {(wc.shifts || []).map((s) => `${s.name} ${s.start}–${s.end} (istirahat ${s.breakMinutes} mnt)`).join(' · ')}</p>
      <p style={{ margin: '6px 0' }}><b>Hari libur:</b> {(wc.holidays || []).map(fmtDate).join(', ') || '-'}</p>
      <div style={{ margin: '12px 0' }}>
        {isAdmin && <button disabled={busy} onClick={onEdit} style={btn('#007bff')} data-testid="wc-edit">Ubah</button>}
        {wc.status !== 'available' && <button disabled={busy} onClick={() => setStatus('available')} style={btn('#28a745')} data-testid="wc-avail">Tandai tersedia</button>}
        {wc.status !== 'maintenance' && <button disabled={busy} onClick={() => setStatus('maintenance')} style={btn('#ffc107', '#333')} data-testid="wc-maint">Mulai perawatan</button>}
        {wc.status !== 'down' && <button disabled={busy} onClick={() => setStatus('down')} style={btn('#dc3545')} data-testid="wc-down">Tandai rusak</button>}
        {isMgr && <button disabled={busy} onClick={() => { const n = window.prompt('Alasan penjadwalan ulang (mis. kapasitas berubah):'); if (n && n.trim()) act(async () => { const r = await api.post(`/work-centers/${wc.id}/reschedule`, { note: n.trim() }); window.alert(`${r.moved} order dijadwalkan ulang.${r.late?.length ? `\nTerlambat:\n${r.late.join('\n')}` : ''}`); return wc; }, 'Jadwal work center disusun ulang.'); }} style={btn('#fd7e14')} data-testid="wc-resched">Susun ulang jadwal order</button>}
        {isAdmin && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus work center ini?')) { setBusy(true); try { await api.del(`/work-centers/${wc.id}`); await onChanged(null, 'Work center dihapus.'); } catch (e) { onError(e.message); } finally { setBusy(false); } } }} style={btn('#6c757d')}>Hapus</button>}
      </div>
      <HistoryTable history={wc.history} />
    </Modal>
  );
}

function WcSchedule({ wcs }) {
  const [id, setId] = useState('');
  const [from, setFrom] = useState(todayISO());
  const [to, setTo] = useState(addDaysISO(todayISO(), 13));
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/work-centers/${id}/schedule?from=${from}&to=${to}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px', flexWrap: 'wrap' }}>
        <FormField label="Work center" basis="28%"><select value={id} onChange={(e) => { setId(e.target.value); setData(null); }} style={inputStyle} data-testid="sc-wc"><option value="">— pilih —</option>{wcs.map((w) => <option key={w.id} value={w.id}>{w.code} — {w.name}</option>)}</select></FormField>
        <FormField label="Dari" basis="16%"><input type="date" value={from} onChange={(e) => setFrom(e.target.value)} style={inputStyle} /></FormField>
        <FormField label="Sampai" basis="16%"><input type="date" value={to} onChange={(e) => setTo(e.target.value)} style={inputStyle} /></FormField>
        <button disabled={!id} onClick={load} style={btn('#17a2b8')} data-testid="sc-load">Tampilkan</button>
      </div>
      {data && (
        <>
          <p style={{ color: data.conflicts ? '#a71d2a' : '#155724' }} data-testid="sc-conflicts">{data.conflicts ? `⚠ ${data.conflicts} hari terjadi benturan beban melebihi kapasitas.` : '✅ Tidak ada benturan jadwal pada rentang ini.'}</p>
          <table style={tableStyle}>
            <thead><tr>{['Tanggal', 'Kapasitas', 'Downtime', 'Beban', 'Utilisasi', 'Pekerjaan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{data.days.map((d) => {
              const pct = d.effectiveCapacity > 0 ? Math.round((d.load / d.effectiveCapacity) * 100) : d.load > 0 ? 999 : 0;
              return (
                <tr key={d.date} style={{ background: d.overloaded ? '#fdf1f2' : !d.workday ? '#f6f6f6' : undefined }}>
                  <td style={cell}>{fmtDate(d.date)}</td><td style={cell}>{d.workday ? fmtQty(d.capacity) : 'libur'}</td><td style={cell}>{fmtQty(d.downtime)}</td><td style={cell}>{fmtQty(d.load)}</td>
                  <td style={cell}><div style={{ background: '#e9ecef', width: '110px', height: '10px', borderRadius: '5px', display: 'inline-block', marginRight: '6px' }}><div style={{ width: `${Math.min(100, pct)}%`, height: '10px', borderRadius: '5px', background: pct > 100 ? '#dc3545' : pct >= 85 ? '#ffc107' : '#28a745' }} /></div>{pct > 900 ? '∞' : `${pct}%`}</td>
                  <td style={{ ...cell, fontSize: '12px' }}>{d.items.map((it, i) => <div key={i}>{it.type === 'plan' ? '🗓' : '🏭'} {it.number} · {it.product} · {fmtQty(it.minutes)} mnt</div>)}</td>
                </tr>
              );
            })}</tbody>
          </table>
        </>
      )}
    </div>
  );
}

function WcDowntime({ wcs, role }) {
  const isMgr = ['manager', 'admin', 'super_admin'].includes(role);
  const [id, setId] = useState('');
  const [rows, setRows] = useState([]);
  const [f, setF] = useState({ date: todayISO(), kind: 'breakdown', minutes: 30, startTime: '', note: '' });
  const [msg, setMsg] = useState(null);
  const load = async (wid) => { try { setRows(wid ? await api.get(`/work-centers/${wid}/downtimes`) : []); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  const add = async () => {
    try { await api.post(`/work-centers/${id}/downtimes`, { ...f, minutes: num(f.minutes) }); setMsg({ type: 'ok', text: 'Downtime dicatat.' }); await load(id); } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  const total = rows.reduce((a, r) => a + (r.minutes || 0), 0);
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <FormField label="Work center" basis="30%"><select value={id} onChange={(e) => { setId(e.target.value); load(e.target.value); }} style={inputStyle} data-testid="dt-wc"><option value="">— pilih —</option>{wcs.map((w) => <option key={w.id} value={w.id}>{w.code} — {w.name}</option>)}</select></FormField>
      {id && (
        <div style={{ background: '#f9f9f9', padding: '12px', borderRadius: '6px', margin: '10px 0' }}>
          <b>Catat downtime</b>
          <Grid>
            <FormField label="Tanggal" basis="16%"><input type="date" max={todayISO()} value={f.date} onChange={(e) => setF({ ...f, date: e.target.value })} style={inputStyle} data-testid="dt-date" /></FormField>
            <FormField label="Jenis" basis="22%"><select value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })} style={inputStyle} data-testid="dt-kind">{Object.entries(KIND).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Durasi (menit)" basis="14%"><input type="number" min="1" value={f.minutes} onChange={(e) => setF({ ...f, minutes: e.target.value })} style={inputStyle} data-testid="dt-min" /></FormField>
            <FormField label="Jam mulai" basis="12%"><input type="time" value={f.startTime} onChange={(e) => setF({ ...f, startTime: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Catatan" basis="30%"><input value={f.note} maxLength={300} onChange={(e) => setF({ ...f, note: e.target.value })} style={inputStyle} data-testid="dt-note" /></FormField>
          </Grid>
          <button onClick={add} style={btn('#dc3545')} data-testid="dt-add">Simpan downtime</button>
        </div>
      )}
      {id && (
        <>
          <p style={{ color: '#666' }}>Total tercatat: <b>{fmtQty(total)} menit</b></p>
          <table style={tableStyle}>
            <thead><tr>{['Tanggal', 'Jenis', 'Menit', 'Jam mulai', 'Order', 'Catatan', 'Dicatat oleh', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{rows.map((r) => (
              <tr key={r.id}><td style={cell}>{fmtDate(r.date)}</td><td style={cell}>{KIND[r.kind]}</td><td style={cell}>{fmtQty(r.minutes)}</td><td style={cell}>{r.startTime || '-'}</td><td style={cell}>{r.orderNumber || '-'}</td><td style={cell}>{r.note || '-'}</td><td style={cell}>{r.createdByName}</td>
                <td style={cell}>{isMgr && <button onClick={async () => { if (window.confirm('Hapus log downtime ini?')) { try { await api.del(`/wc-downtimes/${r.id}`); await load(id); } catch (e) { setMsg({ type: 'err', text: e.message }); } } }} style={btn('#6c757d')}>Hapus</button>}</td></tr>
            ))}
            {rows.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada downtime tercatat.</td></tr>}</tbody>
          </table>
        </>
      )}
    </div>
  );
}

function WcUtil() {
  const [from, setFrom] = useState(addDaysISO(todayISO(), -29));
  const [to, setTo] = useState(todayISO());
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/work-centers/utilization?from=${from}&to=${to}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <FormField label="Dari" basis="18%"><input type="date" value={from} onChange={(e) => setFrom(e.target.value)} style={inputStyle} data-testid="ut-from" /></FormField>
        <FormField label="Sampai" basis="18%"><input type="date" value={to} onChange={(e) => setTo(e.target.value)} style={inputStyle} data-testid="ut-to" /></FormField>
        <button onClick={load} style={btn('#17a2b8')} data-testid="ut-load">Analisis</button>
      </div>
      {data && (
        <table style={tableStyle}>
          <thead><tr>{['Work center', 'Status', 'Kapasitas tersedia', 'Downtime', 'Waktu jalan', 'Idle', 'Utilisasi', 'Availability', 'Beban 14 hari', 'Penyebab downtime utama'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>{data.rows.map((r) => (
            <tr key={r.workCenterId} style={{ background: r.bottleneck ? '#fff7f0' : undefined }} data-testid={`ut-row-${r.code}`}>
              <td style={cell}><b>{r.code}</b> {r.name}{r.bottleneck && <span style={{ marginLeft: '6px', color: '#a71d2a', fontSize: '12px' }} data-testid={`ut-bottleneck-${r.code}`}>● BOTTLENECK</span>}</td>
              <td style={cell}><WStatus s={r.status} /></td><td style={cell}>{fmtQty(r.availableMinutes)}</td><td style={cell}>{fmtQty(r.downtimeMinutes)}</td><td style={cell}>{fmtQty(r.runMinutes)}</td><td style={cell}>{fmtQty(r.idleMinutes)}</td>
              <td style={cell}>{r.utilizationPct}%</td><td style={cell}>{r.availabilityPct}%</td><td style={cell}>{r.loadPct14}% ({fmtQty(r.plannedLoad14)}/{fmtQty(r.capacity14)})</td>
              <td style={{ ...cell, fontSize: '12px' }}>{(r.topDowntime || []).slice(0, 3).map((t) => `${KIND[t.kind]} ${t.percent}%`).join(', ') || '-'}</td>
            </tr>
          ))}</tbody>
        </table>
      )}
      <p style={{ fontSize: '12px', color: '#777', marginTop: '8px' }}>Utilisasi = waktu jalan (laporan hasil production order) ÷ kapasitas tersedia. Bottleneck bila utilisasi atau beban terjadwal 14 hari ke depan ≥ 90%.</p>
    </div>
  );
}
