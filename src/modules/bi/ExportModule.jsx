import React, { useState, useEffect, useCallback } from 'react';
import { TabBar } from '../../components/hrShared';
import { useData, Notice, Modal, FormField, Grid, inputStyle, cell, headCell, tableStyle, fmtTime, normRole } from '../procurement/procShared';
import { api, btn, Kpi, ReportCenter, ParamForm, cleanParams } from './biShared';

const FREQ = { daily: 'Harian', weekly: 'Mingguan', monthly: 'Bulanan' };
const DAYS = ['Senin', 'Selasa', 'Rabu', 'Kamis', 'Jumat', 'Sabtu', 'Minggu'];
const RUN = { success: ['Berhasil', '#155724'], partial: ['Sebagian gagal', '#856404'], failed: ['Gagal', '#a71d2a'] };

// 10.7 Export Excel/PDF dan Scheduled Reports
export default function ExportModule({ role }) {
  const admin = ['admin', 'super_admin'].includes(normRole(role));
  const [tab, setTab] = useState('export');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="export-module">
      <h2 style={{ marginTop: 0 }}>📤 Export & Scheduled Reports</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Ekspor laporan apa pun ke Excel (.xlsx), PDF, atau CSV sesuai hak akses Anda, dan jadwalkan distribusi rutin ke inbox aplikasi atau email beserta log pembuatan dan pengiriman.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['export', 'Ekspor Laporan'], ['schedules', 'Jadwal'], ['log', 'Log & Pemantauan']]} value={tab} onChange={setTab} />
      {tab === 'export' && <ReportCenter category="" intro="Pilih laporan, atur periode/filter, lalu unduh. Setiap ekspor tercatat di log." />}
      {tab === 'schedules' && <Schedules admin={admin} ok={ok} bad={bad} />}
      {tab === 'log' && <Log admin={admin} ok={ok} bad={bad} />}
    </div>
  );
}

function Schedules({ admin, ok, bad }) {
  const { data: list, reload } = useData('/bi/schedules');
  const { data: catalog } = useData('/bi/catalog');
  const [cfg, setCfg] = useState(null);
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => { api.get('/bi/export-config').then(setCfg).catch(() => {}); }, []);
  const blank = () => ({ name: '', reportId: catalog[0]?.id || '', params: {}, format: 'xlsx', frequency: 'weekly', time: '07:00', weekday: 1, monthDay: 1, channels: ['inbox'], recipients: '', active: true });
  const open = (s) => setForm(s ? { ...blank(), ...s, recipients: (s.recipients || []).join(', '), params: s.params || {}, weekday: Number(s.weekday) || 1, monthDay: Number(s.monthDay) || 1 } : blank());
  const rep = catalog.find((c) => c.id === form?.reportId);
  const toggleCh = (c) => setForm({ ...form, channels: form.channels.includes(c) ? form.channels.filter((x) => x !== c) : [...form.channels, c] });
  const save = async () => {
    setBusy(true);
    const body = { name: form.name, reportId: form.reportId, params: cleanParams(rep, form.params), format: form.format, frequency: form.frequency, time: form.time, weekday: Number(form.weekday), monthDay: Number(form.monthDay), channels: form.channels, recipients: form.recipients.split(/[\s,;]+/).filter(Boolean), active: form.active };
    try { if (form.id) await api.put(`/bi/schedules/${form.id}`, body); else await api.post('/bi/schedules', body); setForm(null); ok('Jadwal disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const run = async (s) => { setBusy(true); try { const r = await api.post(`/bi/schedules/${s.id}/run`, {}); ok(`Dijalankan: ${RUN[r.status]?.[0] || r.status}${r.error ? ` — ${r.error}` : ''}`); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const runDue = async () => { try { const r = await api.post('/bi/schedules/run-due', {}); ok(`${r.ran} jadwal jatuh tempo dijalankan.`); await reload(); } catch (e) { bad(e.message); } };
  const del = async (s) => { if (!window.confirm(`Hapus jadwal ${s.name}?`)) return; try { await api.del(`/bi/schedules/${s.id}`); ok('Jadwal dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  const toggle = async (s) => {
    try { await api.put(`/bi/schedules/${s.id}`, { name: s.name, reportId: s.reportId, params: s.params || {}, format: s.format, frequency: s.frequency, time: s.time, weekday: Number(s.weekday) || 1, monthDay: Number(s.monthDay) || 1, channels: s.channels, recipients: s.recipients || [], active: s.active === false }); ok(s.active === false ? 'Jadwal diaktifkan.' : 'Jadwal dinonaktifkan.'); await reload(); } catch (e) { bad(e.message); }
  };
  return (
    <div data-testid="schedules-tab">
      {cfg && !cfg.emailConfigured && <div style={{ background: '#fff3cd', color: '#856404', padding: '6px 10px', borderRadius: '4px', fontSize: '13px', marginBottom: '8px' }}>Email belum dikonfigurasi di server (SMTP_HOST, SMTP_PORT, SMTP_USER, SMTP_PASS, SMTP_FROM) — pengiriman email akan tercatat gagal; kanal inbox tetap berfungsi.</div>}
      {admin && <><button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-schedule">+ Jadwal laporan</button><button onClick={runDue} style={btn('#17a2b8')} data-testid="run-due">Jalankan yang jatuh tempo</button></>}
      {!admin && <p style={{ fontSize: '13px', color: '#777' }}>Jadwal ditetapkan oleh Admin; Anda dapat melihat jadwal dan log distribusinya.</p>}
      <table style={{ ...tableStyle, marginTop: '10px' }}>
        <thead><tr><th style={headCell}>Jadwal</th><th style={headCell}>Laporan</th><th style={headCell}>Frekuensi</th><th style={headCell}>Kanal / penerima</th><th style={headCell}>Berikutnya</th><th style={headCell}>Terakhir</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
        <tbody>
          {list.map((s) => (
            <tr key={s.id} data-testid={`sch-row-${s.name}`} style={{ background: s.active === false ? '#f4f4f4' : undefined }}>
              <td style={cell}><b>{s.name}</b><div style={{ fontSize: '11px', color: '#777' }}>{String(s.format).toUpperCase()}</div></td><td style={cell}>{s.reportTitle}</td>
              <td style={cell}>{FREQ[s.frequency]} {s.time}{s.frequency === 'weekly' ? ` (${DAYS[(Number(s.weekday) || 1) - 1]})` : s.frequency === 'monthly' ? ` (tgl ${s.monthDay})` : ''} WIB</td>
              <td style={cell}>{(s.channels || []).join(', ')}<div style={{ fontSize: '11px', color: '#777' }}>{(s.recipients || []).join(', ')}</div></td>
              <td style={cell}>{s.active === false ? '-' : fmtTime(s.nextRunAt)}</td><td style={cell}>{s.lastRunAt ? fmtTime(s.lastRunAt) : '-'}</td>
              <td style={cell}>{s.active === false ? <span style={{ color: '#a71d2a' }}>Nonaktif{s.disabledReason ? `: ${s.disabledReason}` : ''}</span> : s.lastStatus ? <span style={{ color: RUN[s.lastStatus]?.[1] }}>{RUN[s.lastStatus]?.[0]}{s.lastError ? ` — ${s.lastError}` : ''}</span> : 'Menunggu'}</td>
              <td style={cell}>{admin && <><button disabled={busy} onClick={() => run(s)} style={btn('#28a745')} data-testid={`sch-run-${s.name}`}>Jalankan</button><button onClick={() => open(s)} style={btn('#ffc107', '#000')}>Ubah</button><button onClick={() => toggle(s)} style={btn('#6c757d')}>{s.active === false ? 'Aktifkan' : 'Nonaktifkan'}</button><button onClick={() => del(s)} style={btn('#dc3545')}>Hapus</button></>}</td>
            </tr>
          ))}
          {list.length === 0 && <tr><td style={cell} colSpan={8}>Belum ada jadwal laporan.</td></tr>}
        </tbody>
      </table>
      {form && (
        <Modal title={form.id ? 'Ubah jadwal' : 'Jadwal laporan baru'} onClose={() => setForm(null)} width={860}>
          <Grid>
            <FormField label="Nama jadwal *" basis="40%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="sc-name" /></FormField>
            <FormField label="Laporan *" basis="55%"><select value={form.reportId} onChange={(e) => setForm({ ...form, reportId: e.target.value, params: {} })} style={inputStyle} data-testid="sc-report">{catalog.map((c) => <option key={c.id} value={c.id}>{c.title}</option>)}</select></FormField>
          </Grid>
          <p style={{ fontSize: '12px', color: '#666', margin: '0 0 6px' }}>Untuk laporan berperiode, pilih <b>Periode</b> relatif (mis. Bulan lalu) agar rentangnya mengikuti waktu eksekusi.</p>
          <ParamForm params={rep?.params} values={form.params} onChange={(p) => setForm({ ...form, params: p })} />
          <Grid>
            <FormField label="Format" basis="14%"><select value={form.format} onChange={(e) => setForm({ ...form, format: e.target.value })} style={inputStyle} data-testid="sc-format"><option value="xlsx">Excel</option><option value="pdf">PDF</option><option value="csv">CSV</option></select></FormField>
            <FormField label="Frekuensi" basis="16%"><select value={form.frequency} onChange={(e) => setForm({ ...form, frequency: e.target.value })} style={inputStyle} data-testid="sc-freq"><option value="daily">Harian</option><option value="weekly">Mingguan</option><option value="monthly">Bulanan</option></select></FormField>
            <FormField label="Jam (WIB)" basis="12%"><input type="time" value={form.time} onChange={(e) => setForm({ ...form, time: e.target.value })} style={inputStyle} data-testid="sc-time" /></FormField>
            {form.frequency === 'weekly' && <FormField label="Hari" basis="16%"><select value={form.weekday} onChange={(e) => setForm({ ...form, weekday: e.target.value })} style={inputStyle}>{DAYS.map((d, i) => <option key={d} value={i + 1}>{d}</option>)}</select></FormField>}
            {form.frequency === 'monthly' && <FormField label="Tanggal (1-28)" basis="14%"><input type="number" min="1" max="28" value={form.monthDay} onChange={(e) => setForm({ ...form, monthDay: e.target.value })} style={inputStyle} /></FormField>}
            <FormField label="Aktif" basis="10%"><label><input type="checkbox" checked={form.active !== false} onChange={(e) => setForm({ ...form, active: e.target.checked })} /> aktif</label></FormField>
          </Grid>
          <div style={{ margin: '6px 0' }}><b style={{ fontSize: '13px' }}>Kanal distribusi: </b>
            <label style={{ marginRight: '14px' }}><input type="checkbox" checked={form.channels.includes('inbox')} onChange={() => toggleCh('inbox')} data-testid="sc-ch-inbox" /> Inbox aplikasi</label>
            <label><input type="checkbox" checked={form.channels.includes('email')} onChange={() => toggleCh('email')} data-testid="sc-ch-email" /> Email</label>
          </div>
          <FormField label="Email penerima (pisahkan koma)" basis="100%"><input value={form.recipients} onChange={(e) => setForm({ ...form, recipients: e.target.value })} style={inputStyle} data-testid="sc-recipients" /></FormField>
          <button disabled={busy || !form.name.trim() || !form.reportId || form.channels.length === 0} onClick={save} style={btn('#28a745')} data-testid="save-schedule">Simpan jadwal</button>
        </Modal>
      )}
    </div>
  );
}

function Log({ admin, ok, bad }) {
  const [st, setSt] = useState('');
  const [runs, setRuns] = useState([]);
  const [h, setH] = useState(null);
  const load = useCallback(async () => {
    try { const [r, hh] = await Promise.all([api.get(`/bi/runs?status=${st}`), api.get('/bi/schedules/health')]); setRuns(r); setH(hh); } catch (e) { bad(e.message); }
  }, [st]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { load(); }, [load]);
  const retry = async (r) => { try { const x = await api.post(`/bi/runs/${r.id}/retry`, {}); ok(`Diulang: ${RUN[x.status]?.[0] || x.status}`); await load(); } catch (e) { bad(e.message); } };
  return (
    <div data-testid="log-tab">
      {h && (
        <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '8px 0 12px' }}>
          <Kpi testid="lg-ok" label="Berhasil (7 hari)" value={h.success7d} /><Kpi testid="lg-partial" label="Sebagian gagal" value={h.partial7d} /><Kpi testid="lg-failed" label="Gagal" value={h.failed7d} tone={h.failed7d ? '#fff4f4' : undefined} />
          <Kpi testid="lg-active" label="Jadwal aktif" value={h.activeSchedules} sub={`${h.disabledSchedules} nonaktif`} /><Kpi testid="lg-email" label="Email" value={h.emailConfigured ? 'Terkonfigurasi' : 'Belum'} />
        </div>
      )}
      <select value={st} onChange={(e) => setSt(e.target.value)} style={{ ...inputStyle, width: '220px', marginBottom: '8px' }} data-testid="log-status"><option value="">Semua status</option><option value="success">Berhasil</option><option value="partial">Sebagian gagal</option><option value="failed">Gagal</option></select>
      <button onClick={load} style={btn('#17a2b8')}>Muat ulang</button>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr><th style={headCell}>Waktu</th><th style={headCell}>Laporan</th><th style={headCell}>Pemicu</th><th style={headCell}>File</th><th style={headCell}>Pengiriman</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
          <tbody>
            {runs.map((r) => (
              <tr key={r.id} data-testid={`run-row-${r.reportId}`}>
                <td style={cell}>{fmtTime(r.at)}<div style={{ fontSize: '11px', color: '#777' }}>{r.durationMs ? `${r.durationMs} ms` : ''}</div></td><td style={cell}>{r.reportTitle}{r.scheduleName ? <div style={{ fontSize: '11px', color: '#777' }}>jadwal: {r.scheduleName}</div> : null}</td>
                <td style={cell}>{{ scheduler: 'Scheduler', manual: r.scheduleId ? 'Dijalankan manual' : `Ekspor ${r.byName || ''}`, retry: 'Ulang' }[r.trigger] || r.trigger}</td>
                <td style={cell}>{r.fileName || '-'}{r.size ? <div style={{ fontSize: '11px', color: '#777' }}>{Math.round(r.size / 1024)} KB · {r.rowCount} baris</div> : null}</td>
                <td style={{ ...cell, fontSize: '12px' }}>{(r.deliveries || []).map((d, i) => <div key={i} style={{ color: d.status === 'failed' ? '#a71d2a' : undefined }}>{d.channel === 'email' ? `✉ ${d.to}` : '📥 inbox'}: {d.status === 'failed' ? `gagal (${d.error})` : 'terkirim'}</div>)}{r.error && !(r.deliveries || []).length ? <span style={{ color: '#a71d2a' }}>{r.error}</span> : null}</td>
                <td style={cell}><span style={{ color: RUN[r.status]?.[1], fontWeight: 'bold' }}>{RUN[r.status]?.[0] || r.status}</span></td>
                <td style={cell}>{r.fileName && r.scheduleId && r.fileStored !== false && r.status !== 'failed' && <button onClick={() => api.download(`/bi/runs/${r.id}/download`, r.fileName).catch((e) => bad(e.message))} style={btn('#17a2b8')} data-testid={`run-dl-${r.reportId}`}>⬇ Unduh</button>}{admin && r.scheduleId && r.status !== 'success' && <button onClick={() => retry(r)} style={btn('#fd7e14')} data-testid={`run-retry-${r.reportId}`}>Ulangi</button>}</td>
              </tr>
            ))}
            {runs.length === 0 && <tr><td style={cell} colSpan={7}>Belum ada log.</td></tr>}
          </tbody>
        </table>
      </div>
    </div>
  );
}
