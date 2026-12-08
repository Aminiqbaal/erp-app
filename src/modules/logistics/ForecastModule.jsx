import React, { useState, useEffect } from 'react';
import { api } from '../../api';
import { TabBar, downloadCsv } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, ApprovalPanel, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle,
} from '../procurement/procShared';

const METHODS = {
  moving_average: 'Rata-rata bergerak', weighted_ma: 'Rata-rata bergerak berbobot', exp_smoothing: 'Pemulusan eksponensial', linear_trend: 'Tren linear (regresi)',
};
const empty = () => ({ name: '', method: 'moving_average', window: 3, alpha: 0.3, historyMonths: 12, horizonMonths: 3, notes: '' });

function Spark({ values, split }) {
  const w = 220, h = 40;
  const max = Math.max(1, ...values);
  const pts = values.map((v, i) => `${(i / Math.max(1, values.length - 1)) * w},${h - (v / max) * (h - 4) - 2}`);
  const sx = split !== undefined ? (split / Math.max(1, values.length - 1)) * w : null;
  return (
    <svg width={w} height={h} style={{ background: '#fafafa', border: '1px solid #eee' }}>
      <polyline fill="none" stroke="#17a2b8" strokeWidth="2" points={pts.join(' ')} />
      {sx !== null && <line x1={sx} x2={sx} y1="0" y2={h} stroke="#dc3545" strokeDasharray="3,3" />}
    </svg>
  );
}

export default function ForecastModule({ role }) {
  const fcs = useData('/forecasts');
  const products = useData('/products');
  const [msg, setMsg] = useState(null);
  const [show, setShow] = useState(false);
  const [editing, setEditing] = useState(null);
  const [form, setForm] = useState(empty());
  const [pids, setPids] = useState([]);
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const open = (f) => {
    setEditing(f ? f.id : null);
    setForm(f ? { name: f.name, method: f.method, window: f.window, alpha: f.alpha, historyMonths: f.historyMonths, horizonMonths: f.horizonMonths, notes: f.notes || '' } : empty());
    setPids(f ? (f.items || []).map((i) => i.productId) : []);
    setShow(true); setDetail(null); setMsg(null);
  };
  const save = async () => {
    try {
      const body = { ...form, window: Number(form.window), alpha: Number(form.alpha), historyMonths: Number(form.historyMonths), horizonMonths: Number(form.horizonMonths), productIds: pids };
      const saved = editing ? await api.put(`/forecasts/${editing}`, body) : await api.post('/forecasts', body);
      await fcs.reload(); setShow(false); setDetail(await api.get(`/forecasts/${saved.id}`)); ok(`Forecast ${saved.forecastNumber} dihitung dari data historis penjualan.`);
    } catch (e) { err(e.message); }
  };
  const reload = async (id, text) => {
    await fcs.reload();
    try { setDetail(await api.get(`/forecasts/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>📈 Demand Forecasting</h2>
      <p style={{ color: '#666' }}>Peramalan permintaan dari histori Sales Order, penyesuaian planner (promo/musim/pasar), approval, penerusan ke MRP/procurement/inventory, dan pengukuran akurasi.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {fcs.error && <Notice msg={{ type: 'err', text: fcs.error }} onClose={() => {}} />}
      {!show && <button onClick={() => open(null)} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="new-forecast">+ Forecast baru</button>}
      {show && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <h3 style={{ marginTop: 0 }}>{editing ? 'Hitung ulang forecast (penyesuaian direset)' : 'Forecast baru'}</h3>
          <Grid>
            <FormField label="Nama *" basis="30%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="fc-name" /></FormField>
            <FormField label="Metode" basis="24%"><select value={form.method} onChange={(e) => setForm({ ...form, method: e.target.value })} style={inputStyle} data-testid="fc-method">{Object.entries(METHODS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            {['moving_average', 'weighted_ma'].includes(form.method) && <FormField label="Jendela (bulan)" basis="12%"><input type="number" min="2" max="12" value={form.window} onChange={(e) => setForm({ ...form, window: e.target.value })} style={inputStyle} /></FormField>}
            {form.method === 'exp_smoothing' && <FormField label="Alpha (0,05–0,95)" basis="14%"><input type="number" step="0.05" min="0.05" max="0.95" value={form.alpha} onChange={(e) => setForm({ ...form, alpha: e.target.value })} style={inputStyle} /></FormField>}
            <FormField label="Histori (bulan)" basis="12%"><input type="number" min="6" max="36" value={form.historyMonths} onChange={(e) => setForm({ ...form, historyMonths: e.target.value })} style={inputStyle} data-testid="fc-hist" /></FormField>
            <FormField label="Horizon (bulan)" basis="12%"><input type="number" min="1" max="12" value={form.horizonMonths} onChange={(e) => setForm({ ...form, horizonMonths: e.target.value })} style={inputStyle} data-testid="fc-horizon" /></FormField>
          </Grid>
          <b>Produk (maks 30)</b>
          <div style={{ maxHeight: '170px', overflowY: 'auto', border: '1px solid #ddd', background: '#fff', margin: '6px 0' }}>
            {products.data.map((p) => (
              <label key={p.id} style={{ display: 'block', padding: '4px 8px', fontSize: '13px' }}>
                <input type="checkbox" checked={pids.includes(p.id)} onChange={() => setPids(pids.includes(p.id) ? pids.filter((x) => x !== p.id) : [...pids, p.id])} data-testid={`fc-pick-${p.sku || p.name}`} /> {p.sku ? `${p.sku} — ` : ''}{p.name} <span style={{ color: '#777' }}>(stok {p.stock})</span>
              </label>
            ))}
          </div>
          <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          <button onClick={save} disabled={!pids.length} style={btn('#007bff')} data-testid="save-forecast">Hitung forecast</button>
          <button onClick={() => setShow(false)} style={btn('#6c757d')}>Batal</button>
        </div>
      )}
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['No.', 'Nama', 'Metode', 'Produk', 'Periode', 'Dibuat oleh', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {fcs.data.map((f) => (
              <tr key={f.id} data-testid={`fc-row-${f.forecastNumber}`}>
                <td style={cell}><b>{f.forecastNumber}</b></td><td style={cell}>{f.name}</td><td style={cell}>{METHODS[f.method]}</td><td style={cell}>{(f.items || []).length}</td>
                <td style={cell}>{(f.periods || []).join(' … ')}</td><td style={cell}>{f.createdByName}</td><td style={cell}><PStatus status={f.status} /></td>
                <td style={cell}><button onClick={() => reload(f.id)} style={btn('#17a2b8')}>Rincian</button></td>
              </tr>
            ))}
            {fcs.data.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada forecast.</td></tr>}
          </tbody>
        </table>
      </div>
      {detail && <ForecastDetail f={detail} role={role} onClose={() => setDetail(null)} onRecalc={() => open(detail)} onChanged={(t) => reload(detail.id, t)} onError={err} onDeleted={async () => { await fcs.reload(); setDetail(null); ok('Forecast dihapus.'); }} />}
    </div>
  );
}

function ForecastDetail({ f, role, onClose, onRecalc, onChanged, onError, onDeleted }) {
  const [tab, setTab] = useState('fc');
  const [busy, setBusy] = useState(false);
  const [adj, setAdj] = useState({});
  const editable = ['draft', 'revision'].includes(f.status);
  useEffect(() => {
    const m = {};
    (f.view || []).forEach((it) => it.rows.forEach((r) => { m[`${it.productId}|${r.period}`] = { pct: r.pct || '', reason: r.reason || '', plan: r.salesPlan === undefined ? '' : r.salesPlan }; }));
    setAdj(m);
  }, [f]);
  const set = (k, patch) => setAdj({ ...adj, [k]: { ...adj[k], ...patch } });
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const saveAdj = () => {
    const adjustments = [], salesPlan = [];
    Object.entries(adj).forEach(([k, v]) => {
      const [productId, period] = k.split('|');
      if (Number(v.pct)) adjustments.push({ productId, period, pct: Number(v.pct), reason: v.reason });
      if (v.plan !== '' && v.plan !== undefined) salesPlan.push({ productId, period, qty: Number(v.plan) });
    });
    return run(() => api.post(`/forecasts/${f.id}/adjust`, { adjustments, salesPlan }), 'Penyesuaian & rencana penjualan tersimpan.');
  };
  const finalOf = (it, r) => Math.max(0, Math.round(r.baseline * (1 + Number(adj[`${it.productId}|${r.period}`]?.pct || 0) / 100)));

  return (
    <Modal title={`${f.forecastNumber} — ${f.name}`} onClose={onClose} width={1100}>
      <Grid>
        <KV label="Status"><PStatus status={f.status} /></KV><KV label="Metode">{METHODS[f.method]}{['moving_average', 'weighted_ma'].includes(f.method) ? ` (${f.window} bln)` : ''}{f.method === 'exp_smoothing' ? ` (α ${f.alpha})` : ''}</KV>
        <KV label="Histori">{f.historyFrom} s.d. {f.historyTo}</KV><KV label="Periode forecast">{(f.periods || []).join(', ')}</KV>
        {f.publishedAt ? <KV label="Diteruskan ke">MRP, Procurement, Inventory</KV> : null}
      </Grid>
      <TabBar tabs={[['fc', 'Forecast & penyesuaian'], ['acc', 'Akurasi'], ['req', 'Rencana kebutuhan']]} value={tab} onChange={setTab} />
      {tab === 'fc' && (
        <>
          {(f.view || []).map((it) => {
            const raw = (f.items || []).find((x) => x.productId === it.productId) || {};
            const hist = (raw.history || []).map((h) => h.qty);
            const fin = it.rows.map((r) => finalOf(it, r));
            return (
              <div key={it.productId} style={{ border: '1px solid #ddd', borderRadius: '6px', padding: '10px', margin: '8px 0' }} data-testid={`fc-item-${it.sku || it.name}`}>
                <div style={{ display: 'flex', gap: '16px', alignItems: 'center', flexWrap: 'wrap' }}>
                  <b>{it.sku ? `${it.sku} — ` : ''}{it.name}</b><span style={{ color: '#777', fontSize: '12px' }}>stok {it.stock}</span>
                  <Spark values={[...hist, ...fin]} split={hist.length - 0.5} />
                  <span style={{ fontSize: '11px', color: '#777' }}>histori {hist.length} bln | forecast {fin.length} bln</span>
                </div>
                <table style={{ ...tableStyle, marginTop: '6px' }}>
                  <thead><tr>{['Periode', 'Baseline', 'Penyesuaian %', 'Alasan (promo/musim/pasar)', 'Forecast akhir', 'Rencana penjualan', 'Selisih vs rencana'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
                  <tbody>
                    {it.rows.map((r) => {
                      const k = `${it.productId}|${r.period}`;
                      const a = adj[k] || {};
                      const fn = finalOf(it, r);
                      const plan = a.plan === '' || a.plan === undefined ? null : Number(a.plan);
                      return (
                        <tr key={k}>
                          <td style={cell}>{r.period}</td><td style={cell}>{r.baseline}</td>
                          <td style={cell}>{editable ? <input type="number" min="-90" max="300" value={a.pct ?? ''} onChange={(e) => set(k, { pct: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`adj-pct-${it.sku || it.name}-${r.period}`} /> : `${r.pct || 0}%`}</td>
                          <td style={cell}>{editable ? <input value={a.reason ?? ''} onChange={(e) => set(k, { reason: e.target.value })} style={inputStyle} data-testid={`adj-reason-${it.sku || it.name}-${r.period}`} /> : (r.reason || '-')}</td>
                          <td style={cell}><b>{fn}</b></td>
                          <td style={cell}>{editable ? <input type="number" min="0" value={a.plan ?? ''} onChange={(e) => set(k, { plan: e.target.value })} style={{ ...inputStyle, width: '90px' }} /> : (r.salesPlan ?? '-')}</td>
                          <td style={{ ...cell, color: plan !== null && fn - plan !== 0 ? '#a71d2a' : '#333' }}>{plan === null ? '-' : fn - plan}</td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            );
          })}
          <div style={{ margin: '10px 0' }}>
            {editable && <button disabled={busy} onClick={saveAdj} style={btn('#007bff')} data-testid="save-adj">Simpan penyesuaian</button>}
            {editable && <button disabled={busy} onClick={() => run(() => api.post(`/forecasts/${f.id}/submit`, {}), 'Forecast diajukan untuk approval.')} style={btn('#28a745')} data-testid="submit-forecast">Ajukan approval</button>}
            {editable && <button onClick={onRecalc} style={btn('#17a2b8')}>Hitung ulang (ubah metode/produk)</button>}
            {f.status === 'draft' && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus forecast ini?')) { try { await api.del(`/forecasts/${f.id}`); await onDeleted(); } catch (e) { onError(e.message); } } }} style={btn('#dc3545')}>Hapus</button>}
            {f.status === 'approved' && <button disabled={busy} onClick={() => run(() => api.post(`/forecasts/${f.id}/publish`, {}), 'Forecast diteruskan ke MRP, procurement, dan inventory planning.')} style={btn('#6f42c1')} data-testid="publish-forecast">Teruskan ke MRP / Procurement / Inventory</button>}
          </div>
          <ApprovalPanel type="forecast" doc={f} role={role} onDone={onChanged} onError={onError} />
          <HistoryTable history={f.history} />
        </>
      )}
      {tab === 'acc' && <Accuracy id={f.id} />}
      {tab === 'req' && <Requirements id={f.id} />}
    </Modal>
  );
}

function Accuracy({ id }) {
  const [a, setA] = useState(null);
  const [error, setError] = useState('');
  useEffect(() => { api.get(`/forecasts/${id}/accuracy`).then(setA).catch((e) => setError(e.message)); }, [id]);
  if (error) return <Notice msg={{ type: 'err', text: error }} onClose={() => setError('')} />;
  if (!a) return <p>Memuat…</p>;
  if (!a.overall) return <p style={{ color: '#856404' }}>{a.message || 'Belum ada permintaan aktual pada periode yang telah selesai.'}</p>;
  return (
    <div>
      <Grid>
        <KV label="Akurasi keseluruhan"><b style={{ fontSize: '20px' }}>{a.overall.accuracyPct}%</b></KV><KV label="WAPE">{a.overall.wapePct}%</KV>
        <KV label="Bias (+ over-forecast)">{a.overall.biasPct}%</KV><KV label="Total forecast / aktual">{a.overall.totalForecast} / {a.overall.totalActual}</KV>
      </Grid>
      <table style={tableStyle}>
        <thead><tr>{['Produk', 'Periode', 'Forecast', 'Aktual', 'Selisih', 'APE %', 'MAPE produk'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {a.items.flatMap((it) => it.rows.map((r, i) => (
            <tr key={`${it.productId}${r.period}`}><td style={cell}>{i === 0 ? it.name : ''}</td><td style={cell}>{r.period}</td><td style={cell}>{r.forecast}</td><td style={cell}>{r.actual}</td><td style={cell}>{r.error}</td>
              <td style={cell}>{r.apePct === null || r.apePct === undefined ? 'n/a' : `${r.apePct}%`}</td><td style={cell}>{i === 0 ? (it.mapePct === null || it.mapePct === undefined ? 'n/a' : `${it.mapePct}%`) : ''}</td></tr>
          )))}
        </tbody>
      </table>
    </div>
  );
}

function Requirements({ id }) {
  const [safety, setSafety] = useState(10);
  const [r, setR] = useState(null);
  const [error, setError] = useState('');
  useEffect(() => { api.get(`/forecasts/${id}/requirements?safetyPct=${safety}`).then((x) => { setR(x); setError(''); }).catch((e) => setError(e.message)); }, [id, safety]);
  const exportCsv = () => r && downloadCsv(`rencana-kebutuhan-${r.forecastNumber}.csv`, [
    ['Produk', 'Stok', 'PO masuk', 'Lead time (hari)', 'Safety stock', 'Periode', 'Permintaan', 'Proyeksi stok', 'Qty pesan', 'Pesan paling lambat'],
    ...r.items.flatMap((it) => it.periods.map((p) => [it.name, it.stock, it.incoming, it.leadTimeDays, it.safetyStock, p.period, p.demand, p.projectedAfter, p.orderQty, p.orderByDate])),
  ]);
  return (
    <div>
      <div style={{ display: 'flex', gap: '8px', alignItems: 'center', marginBottom: '8px' }}>
        <label>Safety stock (% dari rata-rata permintaan bulanan) <input type="number" min="0" max="200" value={safety} onChange={(e) => setSafety(Number(e.target.value))} style={{ padding: '5px', width: '80px' }} /></label>
        <button onClick={exportCsv} style={btn('#6c757d')} disabled={!r}>Ekspor CSV</button>
        {r && r.status !== 'published' && <span style={{ color: '#856404', fontSize: '12px' }}>Forecast berstatus {r.status}; rencana bersifat indikatif sampai dipublikasi.</span>}
      </div>
      {error && <Notice msg={{ type: 'err', text: error }} onClose={() => setError('')} />}
      {r && (
        <table style={tableStyle}>
          <thead><tr>{['Produk', 'Stok + PO masuk', 'Lead time', 'Safety', 'Periode', 'Permintaan', 'Proyeksi stok', 'Qty pesan', 'Pesan paling lambat'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {r.items.flatMap((it) => it.periods.map((p, i) => (
              <tr key={`${it.productId}${p.period}`} data-testid={`req-${it.name}-${p.period}`}>
                <td style={cell}>{i === 0 ? <b>{it.name}</b> : ''}</td><td style={cell}>{i === 0 ? `${it.stock} + ${it.incoming}` : ''}</td><td style={cell}>{i === 0 ? `${it.leadTimeDays} hari` : ''}</td><td style={cell}>{i === 0 ? it.safetyStock : ''}</td>
                <td style={cell}>{p.period}</td><td style={cell}>{p.demand}</td><td style={{ ...cell, color: p.projectedAfter < 0 ? '#a71d2a' : '#333' }}>{p.projectedAfter}</td>
                <td style={cell}>{p.orderQty > 0 ? <b>{p.orderQty}</b> : '-'}</td><td style={cell}>{p.orderQty > 0 ? fmtDate(p.orderByDate) : '-'}</td>
              </tr>
            )))}
          </tbody>
        </table>
      )}
    </div>
  );
}
