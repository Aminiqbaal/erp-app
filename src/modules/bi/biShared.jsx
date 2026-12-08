import React, { useState, useEffect, useMemo } from 'react';
import { api } from '../../api';
import { useData, Notice, FormField, Grid, btn, inputStyle, cell, headCell, tableStyle, fmtDate } from '../procurement/procShared';
import { Kpi } from '../crm/crmShared';

export { api, btn, Kpi };

const nf = (v, d = 0) => Number(v).toLocaleString('id-ID', { minimumFractionDigits: d, maximumFractionDigits: d });
export function fmtVal(type, v) {
  if (v === null || v === undefined || v === '') return '';
  const num = typeof v === 'number';
  switch (type) {
    case 'money': case 'int': return num ? nf(v, 0) : String(v);
    case 'num': return num ? nf(v, Number.isInteger(v) ? 0 : 2) : String(v);
    case 'pct': return num ? `${nf(v, 1)}%` : String(v);
    case 'date': return typeof v === 'string' && v.length === 10 ? fmtDate(v) : String(v);
    default: return String(v);
  }
}
export const isNumType = (t) => ['money', 'int', 'num', 'pct'].includes(t);

const PALETTE = ['#d32f2f', '#1976d2', '#388e3c', '#f57c00', '#7b1fa2'];
/** Grafik SVG sederhana (bar / line) dari hasil laporan. */
export function SimpleChart({ chart, rows }) {
  if (!chart || !rows?.length) return null;
  const data = rows.slice(0, chart.limit || 60);
  const w = 760, h = 220, pl = 56, pb = 34, pt = 12, pr = 12;
  const max = Math.max(1, ...data.flatMap((r) => chart.series.map((s) => Math.abs(Number(r[s.key]) || 0))));
  const iw = w - pl - pr, ih = h - pt - pb;
  const step = iw / data.length;
  const y = (v) => pt + ih - (Math.abs(Number(v) || 0) / max) * ih;
  return (
    <div style={{ overflowX: 'auto', margin: '10px 0' }} data-testid="bi-chart">
      <svg width={w} height={h} role="img" aria-label="grafik laporan">
        <line x1={pl} y1={pt + ih} x2={w - pr} y2={pt + ih} stroke="#bbb" />
        <text x={4} y={pt + 10} fontSize="10" fill="#666">{nf(max)}</text>
        {chart.type === 'line' ? chart.series.map((s, si) => (
          <polyline key={s.key} fill="none" stroke={PALETTE[si % PALETTE.length]} strokeWidth="2" points={data.map((r, i) => `${pl + step * i + step / 2},${y(r[s.key])}`).join(' ')} />
        )) : data.map((r, i) => chart.series.map((s, si) => {
          const bw = Math.max(3, (step * 0.7) / chart.series.length);
          return <rect key={`${i}-${s.key}`} x={pl + step * i + step * 0.15 + bw * si} y={y(r[s.key])} width={bw} height={pt + ih - y(r[s.key])} fill={PALETTE[si % PALETTE.length]} />;
        }))}
        {data.map((r, i) => (i % Math.ceil(data.length / 12) === 0 ? <text key={i} x={pl + step * i + step / 2} y={h - 18} fontSize="10" textAnchor="middle" fill="#555">{String(r[chart.xKey]).slice(0, 10)}</text> : null))}
      </svg>
      <div style={{ fontSize: '12px' }}>{chart.series.map((s, si) => <span key={s.key} style={{ marginRight: '14px' }}><span style={{ display: 'inline-block', width: '10px', height: '10px', background: PALETTE[si % PALETTE.length], marginRight: '4px' }} />{s.label}</span>)}</div>
    </div>
  );
}

const STATUS_COLOR = { 'Melewati toleransi': '#a71d2a', 'Terlambat': '#a71d2a', HABIS: '#a71d2a', Berisiko: '#856404', breached: '#a71d2a', at_risk: '#856404', red: '#a71d2a', amber: '#856404', green: '#155724' };

/** Tabel hasil laporan seragam: ringkasan, grafik, tabel, catatan. */
export function ResultView({ res, rowAction, actionLabel = 'Aksi' }) {
  if (!res) return null;
  return (
    <div data-testid="bi-result">
      <h3 style={{ margin: '12px 0 4px' }}>{res.title}</h3>
      <div style={{ fontSize: '12px', color: '#777' }}>{Object.entries(res.params || {}).map(([k, v]) => `${k}=${v}`).join(' · ') || 'parameter bawaan'} · dibuat {new Date(res.generatedAt).toLocaleString('id-ID')}</div>
      {res.summary?.length > 0 && (
        <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '10px 0' }}>
          {res.summary.map((s, i) => <Kpi key={i} testid={`bi-sum-${i}`} label={s.label} value={fmtVal(s.type, s.value)} />)}
        </div>
      )}
      <SimpleChart chart={res.chart} rows={res.rows} />
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle} data-testid="bi-table">
          <thead><tr>{res.columns.map((c) => <th key={c.key} style={{ ...headCell, textAlign: isNumType(c.type) ? 'right' : 'left' }}>{c.label}</th>)}{rowAction && <th style={headCell}>{actionLabel}</th>}</tr></thead>
          <tbody>
            {res.rows.map((r, i) => (
              <tr key={i} style={{ fontWeight: r.bold ? 700 : undefined, background: r.bold ? '#f6f7f9' : undefined }}>
                {res.columns.map((c) => {
                  const t = fmtVal(c.type, r[c.key]);
                  return <td key={c.key} style={{ ...cell, textAlign: isNumType(c.type) ? 'right' : 'left', color: STATUS_COLOR[t] || (isNumType(c.type) && Number(r[c.key]) < 0 ? '#a71d2a' : undefined) }}>{t}</td>;
                })}
                {rowAction && <td style={cell}>{rowAction(r)}</td>}
              </tr>
            ))}
            {res.rows.length === 0 && <tr><td style={cell} colSpan={res.columns.length + (rowAction ? 1 : 0)}>Tidak ada data pada parameter ini.</td></tr>}
          </tbody>
        </table>
      </div>
      {res.truncated && <p style={{ fontSize: '12px', color: '#856404' }}>Data dipotong karena terlalu banyak baris; persempit filter.</p>}
      {(res.notes || []).map((n, i) => <p key={i} style={{ fontSize: '12px', color: '#777', margin: '4px 0' }}>ⓘ {n}</p>)}
    </div>
  );
}

/** Form parameter laporan dari definisi katalog. */
export function ParamForm({ params, values, onChange }) {
  return (
    <Grid>
      {(params || []).map((p) => (
        <FormField key={p.key} label={p.label} basis="22%">
          {p.type === 'select' || p.type === 'period' ? (
            <select value={values[p.key] ?? p.default ?? ''} onChange={(e) => onChange({ ...values, [p.key]: e.target.value })} style={inputStyle} data-testid={`bp-${p.key}`}>
              {(p.options || []).map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
            </select>
          ) : (
            <input type={p.type === 'date' ? 'date' : p.type === 'number' ? 'number' : 'text'} value={values[p.key] ?? p.default ?? ''} onChange={(e) => onChange({ ...values, [p.key]: e.target.value })} style={inputStyle} data-testid={`bp-${p.key}`} />
          )}
        </FormField>
      ))}
    </Grid>
  );
}

export const cleanParams = (rep, values) => {
  const out = {};
  (rep?.params || []).forEach((p) => {
    const v = values[p.key] ?? p.default ?? '';
    if (v !== '') out[p.key] = v;
  });
  if (out.period) { delete out.from; delete out.to; }
  return out;
};
export const qs = (o) => new URLSearchParams(o).toString();

/** Pusat laporan: pilih laporan dari katalog (menurut kategori & izin), isi parameter, jalankan, ekspor. */
export function ReportCenter({ category = '', intro, rowAction, actionLabel, extraButtons, resultKey = 0, onRun, initialId }) {
  const { data: catalog, loading } = useData(`/bi/catalog${category ? `?category=${category}` : ''}`);
  const [id, setId] = useState('');
  const [values, setValues] = useState({});
  const [res, setRes] = useState(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState(null);
  const rep = useMemo(() => catalog.find((c) => c.id === id), [catalog, id]);
  useEffect(() => { if (!id && catalog.length > 0) setId(initialId && catalog.find((c) => c.id === initialId) ? initialId : catalog[0].id); }, [catalog]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { setValues({}); setRes(null); }, [id]);
  const params = cleanParams(rep, values);
  const run = async () => {
    setBusy(true); setMsg(null);
    try { const r = await api.get(`/bi/reports/${id}/run?${qs(params)}`); setRes(r); onRun?.(r, id, params); } catch (e) { setMsg({ type: 'err', text: e.message }); setRes(null); } finally { setBusy(false); }
  };
  useEffect(() => { if (resultKey && id) run(); }, [resultKey]); // eslint-disable-line react-hooks/exhaustive-deps
  const exp = async (format) => { try { await api.download(`/bi/reports/${id}/export?${qs({ ...params, format })}`, `${id}.${format}`); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  if (loading) return <p>Memuat…</p>;
  if (catalog.length === 0) return <p style={{ color: '#777' }}>Tidak ada laporan yang dapat Anda akses pada kategori ini (membutuhkan izin atas menu modul sumber datanya).</p>;
  return (
    <div data-testid="report-center">
      {intro && <p style={{ color: '#666', marginTop: 0 }}>{intro}</p>}
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ background: '#f9f9f9', border: '1px solid #ddd', borderRadius: '8px', padding: '12px', margin: '8px 0' }}>
        <FormField label="Laporan" basis="100%">
          <select value={id} onChange={(e) => setId(e.target.value)} style={inputStyle} data-testid="bi-report-select">
            {catalog.map((c) => <option key={c.id} value={c.id}>{c.title}</option>)}
          </select>
        </FormField>
        {rep?.description && <p style={{ fontSize: '12px', color: '#666', margin: '0 0 8px' }}>{rep.description}</p>}
        <ParamForm params={rep?.params} values={values} onChange={setValues} />
        <button disabled={busy || !id} onClick={run} style={btn('#28a745')} data-testid="bi-run">{busy ? 'Memuat…' : 'Tampilkan'}</button>
        <button disabled={!id} onClick={() => exp('xlsx')} style={btn('#17a2b8')} data-testid="bi-export-xlsx">⬇ Excel</button>
        <button disabled={!id} onClick={() => exp('pdf')} style={btn('#17a2b8')} data-testid="bi-export-pdf">⬇ PDF</button>
        <button disabled={!id} onClick={() => exp('csv')} style={btn('#6c757d')} data-testid="bi-export-csv">⬇ CSV</button>
        {extraButtons?.(rep, params, res)}
      </div>
      <ResultView res={res} rowAction={rowAction} actionLabel={actionLabel} />
    </div>
  );
}
