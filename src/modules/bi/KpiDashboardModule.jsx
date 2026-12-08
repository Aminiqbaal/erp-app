import React, { useState, useEffect, useCallback } from 'react';
import { TabBar } from '../../components/hrShared';
import { useData, Notice, Modal, FormField, Grid, KV, inputStyle, cell, headCell, tableStyle, fmtDate, normRole } from '../procurement/procShared';
import { api, btn, Kpi, ResultView, SimpleChart, fmtVal } from './biShared';
import { todayStr, addDaysStr, pctTxt } from '../crm/crmShared';

const STATUS = { green: ['Tercapai', '#d4edda', '#155724'], amber: ['Perlu perhatian', '#fff3cd', '#856404'], red: ['Di bawah target', '#f8d7da', '#721c24'], nodata: ['Belum ada data', '#e2e3e5', '#383d41'], notarget: ['Tanpa target', '#e2e3e5', '#383d41'] };
const CAT = { finance: 'Keuangan', procurement: 'Pengadaan', inventory: 'Persediaan', sales: 'Penjualan', logistics: 'Logistik', manufacturing: 'Manufaktur', crm: 'CRM', project: 'Proyek' };
const PERIODS = [['', 'Sesuai definisi KPI'], ['this_month', 'Bulan ini'], ['last_month', 'Bulan lalu'], ['this_quarter', 'Kuartal ini'], ['last_quarter', 'Kuartal lalu'], ['ytd', 'Tahun berjalan'], ['last_30d', '30 hari terakhir'], ['last_12m', '12 bulan terakhir']];
const UNIT = { money: 'money', pct: 'pct', num: 'num' };

// 10.1 Dashboard KPI
export default function KpiDashboardModule({ role }) {
  const r = normRole(role);
  const mgr = ['manager', 'admin', 'super_admin'].includes(r);
  const admin = ['admin', 'super_admin'].includes(r);
  const [tab, setTab] = useState('dash');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="kpi-module">
      <h2 style={{ marginTop: 0 }}>🎯 Dashboard KPI</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Indikator kinerja utama lintas modul: nilai aktual vs target dan periode sebelumnya, status pencapaian, drill-down ke transaksi pembentuk nilai, dan tindak lanjut atas penyimpangan.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['dash', 'Dashboard'], ['actions', 'Tindak Lanjut'], ...(mgr ? [['defs', 'Definisi KPI']] : []), ...(admin ? [['settings', 'Pengaturan BI']] : [])]} value={tab} onChange={setTab} />
      {tab === 'dash' && <Dash mgr={mgr} admin={admin} ok={ok} bad={bad} onDefs={() => setTab('defs')} />}
      {tab === 'actions' && <Actions mgr={mgr} ok={ok} bad={bad} />}
      {tab === 'defs' && <Defs admin={admin} ok={ok} bad={bad} />}
      {tab === 'settings' && <Settings ok={ok} bad={bad} />}
    </div>
  );
}

function Dash({ mgr, admin, ok, bad, onDefs }) {
  const [period, setPeriod] = useState('');
  const [cat, setCat] = useState('');
  const [d, setD] = useState(null);
  const [detail, setDetail] = useState(null);
  const [act, setAct] = useState(null);
  const [busy, setBusy] = useState(false);
  const load = useCallback(async () => {
    try { setD(await api.get(`/bi/kpis/dashboard?period=${period}&category=${cat}`)); } catch (e) { bad(e.message); }
  }, [period, cat]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { load(); }, [load]);
  const open = async (k) => { try { setDetail(await api.get(`/bi/kpis/${k.id}/detail?period=${period}`)); } catch (e) { bad(e.message); } };
  const seed = async () => { setBusy(true); try { const r = await api.post('/bi/kpis/seed', {}); ok(`${r.created} KPI contoh dibuat.`); await load(); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const saveAct = async () => {
    setBusy(true);
    try { await api.post('/bi/actions', { kpiId: act.k.id, period: `${d.from} s.d. ${d.to}`, title: act.title, ownerName: act.owner, dueDate: act.due, note: act.note }); setAct(null); ok('Tindak lanjut dicatat.'); await load(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  if (!d) return <p>Memuat…</p>;
  return (
    <div>
      <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', margin: '8px 0' }}>
        <select value={period} onChange={(e) => setPeriod(e.target.value)} style={{ ...inputStyle, width: '220px' }} data-testid="kpi-period">{PERIODS.map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
        <select value={cat} onChange={(e) => setCat(e.target.value)} style={{ ...inputStyle, width: '200px' }} data-testid="kpi-cat"><option value="">Semua kategori</option>{Object.entries(CAT).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
        <button onClick={load} style={btn('#17a2b8')}>Muat ulang</button>
      </div>
      <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', marginBottom: '10px' }}>
        <Kpi testid="kc-green" label="Tercapai" value={d.counts.green || 0} />
        <Kpi testid="kc-amber" label="Perlu perhatian" value={d.counts.amber || 0} />
        <Kpi testid="kc-red" label="Di bawah target" value={d.counts.red || 0} tone={d.counts.red ? '#fff4f4' : undefined} />
        <Kpi testid="kc-attention" label="Butuh tindak lanjut" value={d.attention.length} sub="merah/kuning tanpa tindakan terbuka" tone={d.attention.length ? '#fff8e1' : undefined} />
      </div>
      {d.errors.length > 0 && <div style={{ background: '#f8d7da', color: '#721c24', padding: '6px 10px', borderRadius: '4px', fontSize: '13px', marginBottom: '8px' }}>Sebagian KPI gagal dihitung: {d.errors.join('; ')}</div>}
      {d.kpis.length === 0 && (
        <div style={{ padding: '16px', border: '1px dashed #bbb', borderRadius: '8px' }}>
          Belum ada KPI. {mgr ? <button onClick={onDefs} style={btn('#17a2b8')}>Buat definisi KPI</button> : null} {admin ? <button disabled={busy} onClick={seed} style={btn('#28a745')} data-testid="seed-kpis">Buat KPI contoh per modul</button> : null}
        </div>
      )}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill,minmax(250px,1fr))', gap: '10px' }}>
        {d.kpis.map((k) => {
          const [label, bg, fg] = STATUS[k.status] || STATUS.nodata;
          return (
            <div key={k.id} style={{ border: `1px solid ${fg}33`, borderLeft: `5px solid ${fg}`, borderRadius: '8px', padding: '10px 12px', background: '#fff' }} data-testid={`kpi-card-${k.code}`}>
              <div style={{ fontSize: '11px', color: '#777' }}>{k.code} · {CAT[k.category] || k.category}</div>
              <div style={{ fontWeight: 'bold' }}>{k.name}</div>
              <div style={{ fontSize: '22px', fontWeight: 'bold', margin: '4px 0' }} data-testid={`kpi-value-${k.code}`}>{k.hasData ? fmtVal(UNIT[k.unit] || 'num', k.value) : '—'}</div>
              <div style={{ fontSize: '12px', color: '#555' }}>Target {k.target > 0 ? fmtVal(UNIT[k.unit] || 'num', k.target) : '—'} ({k.direction === 'lower' ? 'makin rendah makin baik' : 'makin tinggi makin baik'})</div>
              <div style={{ fontSize: '12px' }}>{k.achievementPct ? `Capaian ${pctTxt(k.achievementPct)}` : ''} {k.hasPrev ? `· vs lalu ${k.changePct > 0 ? '+' : ''}${pctTxt(k.changePct)}` : ''}</div>
              <div style={{ margin: '6px 0' }}><span style={{ background: bg, color: fg, padding: '2px 8px', borderRadius: '10px', fontSize: '11px', fontWeight: 'bold' }} data-testid={`kpi-status-${k.code}`}>{label}</span>{k.openActions ? <span style={{ fontSize: '11px', marginLeft: '6px' }}>{k.openActions} tindakan terbuka</span> : null}</div>
              <button onClick={() => open(k)} style={btn('#17a2b8')} data-testid={`kpi-open-${k.code}`}>Detail & drill-down</button>
              {(k.status === 'red' || k.status === 'amber') && <button onClick={() => setAct({ k, title: '', owner: k.owner || '', due: addDaysStr(todayStr(), 14), note: '' })} style={btn('#fd7e14')} data-testid={`kpi-act-${k.code}`}>Tindak lanjut</button>}
            </div>
          );
        })}
      </div>
      {detail && (
        <Modal title={`${detail.kpi.code} — ${detail.kpi.name}`} onClose={() => setDetail(null)} width={980}>
          <Grid>
            <KV label="Periode">{fmtDate(detail.from)} – {fmtDate(detail.to)}</KV><KV label="Nilai">{detail.kpi.hasData ? fmtVal(UNIT[detail.kpi.unit] || 'num', detail.kpi.value) : '—'}</KV>
            <KV label="Target">{detail.kpi.target > 0 ? fmtVal(UNIT[detail.kpi.unit] || 'num', detail.kpi.target) : '—'}</KV><KV label="Pemilik">{detail.kpi.owner || '-'}</KV>
          </Grid>
          <p style={{ fontSize: '13px' }}><b>Definisi:</b> {detail.kpi.definition}{detail.kpi.note ? ` — ${detail.kpi.note}` : ''}</p>
          <b style={{ fontSize: '13px' }}>Tren 6 bulan</b>
          <SimpleChart chart={{ type: 'bar', xKey: 'month', series: [{ key: 'value', label: detail.kpi.name }] }} rows={detail.trend.map((t) => ({ ...t, value: t.hasData ? t.value : 0 }))} />
          <b style={{ fontSize: '13px' }}>Transaksi pembentuk nilai (drill-down)</b>
          <ResultView res={{ title: '', columns: detail.drill?.columns || [], rows: detail.drill?.rows || [], summary: [], notes: [], params: {}, generatedAt: new Date().toISOString() }} />
        </Modal>
      )}
      {act && (
        <Modal title={`Tindak lanjut — ${act.k.name}`} onClose={() => setAct(null)} width={620}>
          <Grid>
            <FormField label="Tindakan *" basis="100%"><input value={act.title} onChange={(e) => setAct({ ...act, title: e.target.value })} style={inputStyle} data-testid="act-title" /></FormField>
            <FormField label="Penanggung jawab *" basis="45%"><input value={act.owner} onChange={(e) => setAct({ ...act, owner: e.target.value })} style={inputStyle} data-testid="act-owner" /></FormField>
            <FormField label="Tenggat" basis="25%"><input type="date" value={act.due} onChange={(e) => setAct({ ...act, due: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Catatan" basis="100%"><input value={act.note} onChange={(e) => setAct({ ...act, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy || !act.title.trim() || !act.owner.trim()} onClick={saveAct} style={btn('#28a745')} data-testid="save-kpi-action">Simpan</button>
        </Modal>
      )}
    </div>
  );
}

function Actions({ mgr, ok, bad }) {
  const { data: list, reload } = useData('/bi/actions');
  const set = async (a, status) => {
    const note = status === 'done' ? window.prompt('Hasil tindak lanjut (opsional):', a.note || '') : a.note;
    if (note === null) return;
    try { await api.put(`/bi/actions/${a.id}`, { kpiId: a.kpiId, period: a.period, title: a.title, ownerName: a.ownerName, dueDate: a.dueDate, status, note }); ok('Status diperbarui.'); await reload(); } catch (e) { bad(e.message); }
  };
  const del = async (a) => { if (!window.confirm('Hapus tindak lanjut?')) return; try { await api.del(`/bi/actions/${a.id}`); ok('Dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  return (
    <table style={tableStyle} data-testid="kpi-actions">
      <thead><tr><th style={headCell}>KPI</th><th style={headCell}>Tindakan</th><th style={headCell}>PIC</th><th style={headCell}>Tenggat</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
      <tbody>
        {list.map((a) => (
          <tr key={a.id} style={{ background: a.overdue ? '#fff4f4' : undefined }}>
            <td style={cell}>{a.kpiCode} {a.kpiName}<div style={{ fontSize: '11px', color: '#777' }}>{a.period}</div></td><td style={cell}>{a.title}<div style={{ fontSize: '12px', color: '#666' }}>{a.note}</div></td><td style={cell}>{a.ownerName}</td>
            <td style={cell}>{a.dueDate ? fmtDate(a.dueDate) : '-'}{a.overdue ? ' (terlambat)' : ''}</td><td style={cell}>{{ open: 'Terbuka', in_progress: 'Berjalan', done: 'Selesai' }[a.status]}</td>
            <td style={cell}>{a.status !== 'in_progress' && a.status !== 'done' && <button onClick={() => set(a, 'in_progress')} style={btn('#17a2b8')}>Mulai</button>}{a.status !== 'done' && <button onClick={() => set(a, 'done')} style={btn('#28a745')} data-testid={`act-done-${a.title}`}>Selesai</button>}{mgr && <button onClick={() => del(a)} style={btn('#dc3545')}>Hapus</button>}</td>
          </tr>
        ))}
        {list.length === 0 && <tr><td style={cell} colSpan={6}>Belum ada tindak lanjut KPI.</td></tr>}
      </tbody>
    </table>
  );
}

function Defs({ admin, ok, bad }) {
  const { data: list, reload } = useData('/bi/kpis');
  const { data: metrics } = useData('/bi/kpi-metrics');
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const blank = () => ({ code: '', name: '', metric: '', target: '', direction: '', periodType: 'month', owner: '', definition: '', active: true });
  const save = async () => {
    setBusy(true);
    const body = { ...form, target: Number(form.target || 0) };
    try { if (form.id) await api.put(`/bi/kpis/${form.id}`, body); else await api.post('/bi/kpis', body); setForm(null); ok('Definisi KPI disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const del = async (k) => { if (!window.confirm(`Hapus KPI ${k.code}?`)) return; try { await api.del(`/bi/kpis/${k.id}`); ok('KPI dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  const m = metrics.find((x) => x.key === form?.metric);
  return (
    <div data-testid="kpi-defs">
      <button onClick={() => setForm(blank())} style={btn('#28a745')} data-testid="add-kpi">+ KPI</button>
      <table style={{ ...tableStyle, marginTop: '10px' }}>
        <thead><tr><th style={headCell}>Kode</th><th style={headCell}>Nama</th><th style={headCell}>Metrik</th><th style={headCell}>Target</th><th style={headCell}>Periode</th><th style={headCell}>Pemilik</th><th style={headCell}>Aktif</th><th style={headCell} /></tr></thead>
        <tbody>
          {list.map((k) => (
            <tr key={k.id}><td style={cell}>{k.code}</td><td style={cell}>{k.name}<div style={{ fontSize: '11px', color: '#777' }}>{CAT[k.category]}</div></td><td style={cell}>{metrics.find((x) => x.key === k.metric)?.label || k.metric}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtVal(UNIT[k.unit] || 'num', k.target)}</td>
              <td style={cell}>{{ month: 'Bulan ini', quarter: 'Kuartal ini', year: 'Tahun berjalan', rolling30: '30 hari' }[k.periodType]}</td><td style={cell}>{k.owner}</td><td style={cell}>{k.active === false ? 'Tidak' : 'Ya'}</td>
              <td style={cell}><button onClick={() => setForm({ ...blank(), ...k })} style={btn('#ffc107', '#000')}>Ubah</button><button onClick={() => del(k)} style={btn('#dc3545')}>Hapus</button></td></tr>
          ))}
          {list.length === 0 && <tr><td style={cell} colSpan={8}>Belum ada KPI.</td></tr>}
        </tbody>
      </table>
      {form && (
        <Modal title={form.id ? `Ubah ${form.code}` : 'KPI baru'} onClose={() => setForm(null)} width={760}>
          <Grid>
            <FormField label="Kode *" basis="16%"><input value={form.code} onChange={(e) => setForm({ ...form, code: e.target.value })} style={inputStyle} data-testid="kd-code" /></FormField>
            <FormField label="Nama KPI *" basis="45%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="kd-name" /></FormField>
            <FormField label="Metrik (sumber data) *" basis="100%"><select value={form.metric} onChange={(e) => setForm({ ...form, metric: e.target.value })} style={inputStyle} data-testid="kd-metric"><option value="">— pilih metrik —</option>{metrics.map((x) => <option key={x.key} value={x.key}>{CAT[x.category]} — {x.label}</option>)}</select></FormField>
            {m && <p style={{ fontSize: '12px', color: '#666', margin: '0 0 8px' }}>{m.definition}</p>}
            <FormField label={`Target${m ? ` (${m.unit === 'pct' ? '%' : m.unit === 'money' ? 'Rp' : 'angka'})` : ''}`} basis="22%"><input type="number" min="0" step="any" value={form.target} onChange={(e) => setForm({ ...form, target: e.target.value })} style={inputStyle} data-testid="kd-target" /></FormField>
            <FormField label="Arah" basis="26%"><select value={form.direction} onChange={(e) => setForm({ ...form, direction: e.target.value })} style={inputStyle}><option value="">Bawaan metrik{m ? ` (${m.direction === 'lower' ? 'makin rendah baik' : 'makin tinggi baik'})` : ''}</option><option value="higher">Makin tinggi makin baik</option><option value="lower">Makin rendah makin baik</option></select></FormField>
            <FormField label="Periode ukur" basis="22%"><select value={form.periodType} onChange={(e) => setForm({ ...form, periodType: e.target.value })} style={inputStyle}><option value="month">Bulan berjalan</option><option value="quarter">Kuartal berjalan</option><option value="year">Tahun berjalan</option><option value="rolling30">30 hari terakhir</option></select></FormField>
            <FormField label="Pemilik KPI" basis="30%"><input value={form.owner} onChange={(e) => setForm({ ...form, owner: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Aktif" basis="12%"><label><input type="checkbox" checked={form.active !== false} onChange={(e) => setForm({ ...form, active: e.target.checked })} /> aktif</label></FormField>
            <FormField label="Catatan definisi (opsional)" basis="100%"><input value={form.definition} onChange={(e) => setForm({ ...form, definition: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-kpi">Simpan</button>
        </Modal>
      )}
    </div>
  );
}

function Settings({ ok, bad }) {
  const [f, setF] = useState(null);
  useEffect(() => { api.get('/bi/settings').then(setF).catch((e) => bad(e.message)); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  if (!f) return <p>Memuat…</p>;
  const n = (k) => (e) => setF({ ...f, [k]: e.target.value === '' ? '' : Number(e.target.value) });
  const save = async () => { try { setF(await api.put('/bi/settings', f)); ok('Pengaturan BI disimpan.'); } catch (e) { bad(e.message); } };
  return (
    <div data-testid="bi-settings">
      <Grid>
        <FormField label="Ambang kuning KPI (% dari target)" basis="26%"><input type="number" value={f.kpiWarnPct} onChange={n('kpiWarnPct')} style={inputStyle} data-testid="set-warn" /></FormField>
        <FormField label="Toleransi selisih anggaran (%)" basis="26%"><input type="number" value={f.variancePct} onChange={n('variancePct')} style={inputStyle} data-testid="set-variance" /></FormField>
        <FormField label="Ambang anomali (z-score)" basis="22%"><input type="number" step="0.1" value={f.anomalyZ} onChange={n('anomalyZ')} style={inputStyle} /></FormField>
        <FormField label="Batas baris ekspor" basis="22%"><input type="number" value={f.maxExportRows} onChange={n('maxExportRows')} style={inputStyle} /></FormField>
        <FormField label="Jadwal dinonaktifkan setelah gagal (kali)" basis="26%"><input type="number" value={f.maxFailures} onChange={n('maxFailures')} style={inputStyle} /></FormField>
        <FormField label="Scheduler dalam proses" basis="22%"><label><input type="checkbox" checked={f.schedulerEnabled} onChange={(e) => setF({ ...f, schedulerEnabled: e.target.checked })} /> aktif</label></FormField>
      </Grid>
      <button onClick={save} style={btn('#28a745')} data-testid="save-bi-settings">Simpan</button>
    </div>
  );
}
