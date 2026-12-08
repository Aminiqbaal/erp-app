import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, todayISO, normRole,
} from '../procurement/procShared';

const MGR = ['manager', 'admin', 'super_admin'];
const num = (v) => (v === '' || v === null || v === undefined ? 0 : Number(v));
const fmtQty = (v) => Number(v || 0).toLocaleString('id-ID', { maximumFractionDigits: 4 });
const POINT = { receiving: 'Penerimaan barang', in_process: 'Dalam proses', final: 'Final (hasil produksi)', shipping: 'Sebelum pengiriman' };
const DECISION = { accept: 'Terima', accept_conditional: 'Terima bersyarat', rework: 'Rework', scrap: 'Scrap', return_supplier: 'Retur ke pemasok' };
const REF = { gr: 'Goods Receipt', so: 'Sales Order / pengiriman', production: 'Production Order', manual: 'Lainnya' };
const QSTYLE = {
  pending: ['#fff3cd', '#856404', 'Menunggu hasil'], passed: ['#d4edda', '#155724', 'Lulus'], failed: ['#f8d7da', '#721c24', 'Gagal'],
  recheck: ['#ffe5d0', '#8a4b08', 'Periksa lanjutan'], closed: ['#e2e3e5', '#383d41', 'Selesai'], cancelled: ['#e2e3e5', '#383d41', 'Dibatalkan'],
};
const QStatus = ({ s }) => { const x = QSTYLE[s] || ['#eee', '#333', s]; return <span style={{ background: x[0], color: x[1], padding: '2px 8px', borderRadius: '10px', fontSize: '12px' }}>{x[2]}</span>; };

export default function QualityModule({ role }) {
  const [tab, setTab] = useState('insp');
  const r = normRole(role);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>✅ Quality Control</h2>
      <p style={{ color: '#666' }}>
        Spesifikasi &amp; parameter inspeksi, titik inspeksi (penerimaan, dalam proses, final, sebelum pengiriman), pencatatan hasil uji dengan pembandingan toleransi otomatis,
        karantina barang gagal, keputusan (terima / bersyarat / rework / scrap / retur), dan tindakan korektif. Hasil produksi untuk produk ber-spesifikasi final ditahan sampai lulus inspeksi.
      </p>
      <TabBar tabs={[['insp', 'Inspeksi'], ['spec', 'Spesifikasi'], ['report', 'Laporan defect']]} value={tab} onChange={setTab} />
      {tab === 'insp' && <Inspections role={r} />}
      {tab === 'spec' && <Specs />}
      {tab === 'report' && <DefectReport />}
    </div>
  );
}

/* --------------------------------- Spesifikasi --------------------------------- */
function Specs() {
  const specs = useData('/qc/specs');
  const products = useData('/products');
  const [form, setForm] = useState(null);
  const [msg, setMsg] = useState(null);
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {specs.error && <Notice msg={{ type: 'err', text: specs.error }} onClose={() => {}} />}
      <button onClick={() => setForm({})} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="qs-new">+ Spesifikasi baru</button>
      <table style={tableStyle}>
        <thead><tr>{['Produk', 'Titik inspeksi', 'Nama', 'Parameter', 'Sampel', 'Batas tolak', 'Aktif', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {specs.data.map((s) => (
            <tr key={s.id} data-testid={`qs-row-${s.name}`} style={{ opacity: s.active === false ? 0.55 : 1 }}>
              <td style={cell}>{s.productName}</td><td style={cell}>{POINT[s.point]}</td><td style={cell}>{s.name}</td>
              <td style={{ ...cell, fontSize: '12px' }}>{(s.parameters || []).map((p) => `${p.name}${p.critical ? '*' : ''}${p.type === 'numeric' ? ` [${p.min ?? '…'}–${p.max ?? '…'} ${p.unit || ''}]` : ' [lulus/gagal]'}`).join('; ')}</td>
              <td style={cell}>{s.sampleMode === 'percent' ? `${s.sampleValue}%` : `${s.sampleValue} unit`}</td><td style={cell}>{s.rejectPct}%</td><td style={cell}>{s.active === false ? 'Tidak' : 'Ya'}</td>
              <td style={cell}><button onClick={() => setForm({ spec: s })} style={btn('#17a2b8')}>Ubah</button><button onClick={async () => { if (window.confirm('Hapus spesifikasi ini?')) { try { await api.del(`/qc/specs/${s.id}`); await specs.reload(); } catch (e) { setMsg({ type: 'err', text: e.message }); } } }} style={btn('#6c757d')}>Hapus</button></td>
            </tr>
          ))}
          {specs.data.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada spesifikasi. (* = parameter kritis)</td></tr>}
        </tbody>
      </table>
      {form && <SpecForm spec={form.spec} products={products.data} onClose={() => setForm(null)} onError={(t) => setMsg({ type: 'err', text: t })} onSaved={async () => { setForm(null); await specs.reload(); setMsg({ type: 'ok', text: 'Spesifikasi tersimpan.' }); }} />}
    </div>
  );
}

function SpecForm({ spec, products, onClose, onSaved, onError }) {
  const [f, setF] = useState({ productId: spec?.productId || '', point: spec?.point || 'final', name: spec?.name || '', sampleMode: spec?.sampleMode || 'fixed', sampleValue: spec?.sampleValue || 1, rejectPct: spec?.rejectPct ?? 10, notes: spec?.notes || '', active: spec ? spec.active !== false : true });
  const [params, setParams] = useState((spec?.parameters || []).map((p) => ({ name: p.name, type: p.type, unit: p.unit || '', min: p.min ?? '', max: p.max ?? '', critical: !!p.critical })));
  const [busy, setBusy] = useState(false);
  const setP = (i, patch) => setParams(params.map((p, k) => (k === i ? { ...p, ...patch } : p)));
  const save = async () => {
    setBusy(true);
    try {
      const body = {
        ...f, sampleValue: num(f.sampleValue), rejectPct: num(f.rejectPct),
        parameters: params.map((p) => ({ name: p.name, type: p.type, unit: p.unit, critical: p.critical, ...(p.type === 'numeric' ? { min: p.min === '' ? null : Number(p.min), max: p.max === '' ? null : Number(p.max) } : {}) })),
      };
      if (spec) await api.put(`/qc/specs/${spec.id}`, body); else await api.post('/qc/specs', body);
      await onSaved();
    } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  return (
    <Modal title={spec ? 'Ubah spesifikasi' : 'Spesifikasi inspeksi baru'} onClose={onClose} width={980}>
      <Grid>
        <FormField label="Produk *" basis="28%"><select value={f.productId} disabled={!!spec} onChange={(e) => setF({ ...f, productId: e.target.value })} style={inputStyle} data-testid="sf-product"><option value="">— pilih —</option>{products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select></FormField>
        <FormField label="Titik inspeksi *" basis="22%"><select value={f.point} disabled={!!spec} onChange={(e) => setF({ ...f, point: e.target.value })} style={inputStyle} data-testid="sf-point">{Object.entries(POINT).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
        <FormField label="Nama spesifikasi *" basis="30%"><input value={f.name} maxLength={100} onChange={(e) => setF({ ...f, name: e.target.value })} style={inputStyle} data-testid="sf-name" /></FormField>
        {spec && <FormField label="Aktif" basis="10%"><select value={f.active ? '1' : '0'} onChange={(e) => setF({ ...f, active: e.target.value === '1' })} style={inputStyle}><option value="1">Ya</option><option value="0">Tidak</option></select></FormField>}
      </Grid>
      <Grid>
        <FormField label="Mode sampel" basis="18%"><select value={f.sampleMode} onChange={(e) => setF({ ...f, sampleMode: e.target.value })} style={inputStyle} data-testid="sf-mode"><option value="fixed">Jumlah tetap (unit)</option><option value="percent">Persentase lot</option></select></FormField>
        <FormField label={f.sampleMode === 'percent' ? 'Sampel (% dari lot)' : 'Sampel (unit)'} basis="16%"><input type="number" min="1" step="any" value={f.sampleValue} onChange={(e) => setF({ ...f, sampleValue: e.target.value })} style={inputStyle} data-testid="sf-sample" /></FormField>
        <FormField label="Batas penolakan (% hasil ukur gagal)" basis="24%"><input type="number" min="0" max="100" step="any" value={f.rejectPct} onChange={(e) => setF({ ...f, rejectPct: e.target.value })} style={inputStyle} data-testid="sf-reject" /></FormField>
        <FormField label="Catatan" basis="36%"><input value={f.notes} maxLength={500} onChange={(e) => setF({ ...f, notes: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <table style={tableStyle}>
        <thead><tr>{['Parameter', 'Jenis', 'Satuan', 'Min', 'Maks', 'Kritis', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{params.map((p, i) => (
          <tr key={i}>
            <td style={cell}><input value={p.name} maxLength={60} onChange={(e) => setP(i, { name: e.target.value })} style={inputStyle} data-testid={`sp-name-${i}`} /></td>
            <td style={cell}><select value={p.type} onChange={(e) => setP(i, { type: e.target.value })} style={{ padding: '5px' }} data-testid={`sp-type-${i}`}><option value="numeric">Numerik</option><option value="pass_fail">Lulus/gagal</option></select></td>
            <td style={cell}><input value={p.unit} maxLength={20} disabled={p.type !== 'numeric'} onChange={(e) => setP(i, { unit: e.target.value })} style={{ ...inputStyle, width: '80px' }} /></td>
            <td style={cell}><input type="number" step="any" value={p.min} disabled={p.type !== 'numeric'} onChange={(e) => setP(i, { min: e.target.value })} style={{ ...inputStyle, width: '90px' }} data-testid={`sp-min-${i}`} /></td>
            <td style={cell}><input type="number" step="any" value={p.max} disabled={p.type !== 'numeric'} onChange={(e) => setP(i, { max: e.target.value })} style={{ ...inputStyle, width: '90px' }} data-testid={`sp-max-${i}`} /></td>
            <td style={cell}><input type="checkbox" checked={p.critical} onChange={(e) => setP(i, { critical: e.target.checked })} data-testid={`sp-crit-${i}`} /></td>
            <td style={cell}><button onClick={() => setParams(params.filter((_, k) => k !== i))} style={btn('#dc3545')}>×</button></td>
          </tr>
        ))}</tbody>
      </table>
      <div style={{ marginTop: '10px' }}>
        <button onClick={() => setParams([...params, { name: '', type: 'numeric', unit: '', min: '', max: '', critical: false }])} style={btn('#17a2b8')} data-testid="sp-add">+ Parameter</button>
        <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="sf-save">{busy ? 'Menyimpan…' : 'Simpan'}</button>
      </div>
    </Modal>
  );
}

/* ---------------------------------- Inspeksi ---------------------------------- */
function Inspections({ role }) {
  const insps = useData('/qc/inspections');
  const specs = useData('/qc/specs');
  const [msg, setMsg] = useState(null);
  const [detail, setDetail] = useState(null);
  const [form, setForm] = useState(false);
  const [statusF, setStatusF] = useState('');
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const open = async (id) => { try { setDetail(await api.get(`/qc/inspections/${id}`)); } catch (e) { err(e.message); } };
  const changed = async (doc, text) => { await insps.reload(); setDetail(doc ? await api.get(`/qc/inspections/${doc.id}`).catch(() => doc) : null); if (text) ok(text); };
  const shown = insps.data.filter((i) => !statusF || i.status === statusF);
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {insps.error && <Notice msg={{ type: 'err', text: insps.error }} onClose={() => {}} />}
      <div style={{ display: 'flex', gap: '8px', marginBottom: '10px' }}>
        <button onClick={() => setForm(true)} style={btn('#28a745')} data-testid="qi-new">+ Inspeksi manual</button>
        <select value={statusF} onChange={(e) => setStatusF(e.target.value)} style={{ padding: '6px' }} data-testid="qi-filter">
          <option value="">Semua status</option>{Object.keys(QSTYLE).map((s) => <option key={s} value={s}>{QSTYLE[s][2]}</option>)}
        </select>
      </div>
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Produk', 'Titik', 'Sumber', 'Batch', 'Lot / sampel', 'Hasil ukur', 'Gagal', 'Status', 'Keputusan', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {shown.map((i) => (
            <tr key={i.id} data-testid={`qi-row-${i.inspectionNumber}`}>
              <td style={cell}><b>{i.inspectionNumber}</b></td><td style={cell}>{i.productName}</td><td style={cell}>{POINT[i.point]}</td><td style={cell}>{REF[i.refType]} {i.refNumber}</td><td style={cell}>{i.lotNo || '-'}</td>
              <td style={cell}>{i.qty} / {i.sampleSize}</td><td style={cell}>{i.totalMeasured}</td><td style={cell}>{i.failedCount} ({i.failRate}%)</td><td style={cell}><QStatus s={i.status} />{i.quarantine && i.status !== 'closed' ? <span title="Dikarantina" style={{ marginLeft: '4px' }}>🔒</span> : null}</td>
              <td style={cell}>{DECISION[i.decision] || '-'}</td>
              <td style={cell}><button onClick={() => open(i.id)} style={btn('#17a2b8')} data-testid={`qi-open-${i.inspectionNumber}`}>Rincian</button></td>
            </tr>
          ))}
          {shown.length === 0 && <tr><td colSpan={11} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada inspeksi.</td></tr>}
        </tbody>
      </table>
      {form && <InspForm specs={specs.data.filter((s) => s.active !== false)} onClose={() => setForm(false)} onError={err} onSaved={async (doc) => { setForm(false); await insps.reload(); setDetail(doc); ok(`Inspeksi ${doc.inspectionNumber} dibuat.`); }} />}
      {detail && <InspDetail insp={detail} role={role} onClose={() => setDetail(null)} onChanged={changed} onError={err} />}
    </div>
  );
}

function InspForm({ specs, onClose, onSaved, onError }) {
  const manualSpecs = specs.filter((s) => s.point !== 'final');
  const [f, setF] = useState({ specId: '', refType: 'gr', refNumber: '', lotNo: '', qty: 1, note: '' });
  const [busy, setBusy] = useState(false);
  const save = async () => { setBusy(true); try { await onSaved(await api.post('/qc/inspections', { ...f, qty: num(f.qty) })); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  return (
    <Modal title="Inspeksi manual" onClose={onClose} width={760}>
      <p style={{ fontSize: '13px', color: '#666', margin: '0 0 8px' }}>Untuk penerimaan barang, pemeriksaan dalam proses, atau sebelum pengiriman. Inspeksi final hasil produksi dibuat otomatis dari laporan hasil production order.</p>
      <Grid>
        <FormField label="Spesifikasi *" basis="46%"><select value={f.specId} onChange={(e) => setF({ ...f, specId: e.target.value })} style={inputStyle} data-testid="if-spec"><option value="">— pilih —</option>{manualSpecs.map((s) => <option key={s.id} value={s.id}>{s.productName} — {POINT[s.point]} — {s.name}</option>)}</select></FormField>
        <FormField label="Jenis dokumen sumber" basis="24%"><select value={f.refType} onChange={(e) => setF({ ...f, refType: e.target.value })} style={inputStyle} data-testid="if-reftype">{Object.entries(REF).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
        <FormField label="No. dokumen sumber *" basis="24%"><input value={f.refNumber} maxLength={60} onChange={(e) => setF({ ...f, refNumber: e.target.value })} style={inputStyle} data-testid="if-refno" /></FormField>
        <FormField label="No. batch (bila ada)" basis="24%"><input value={f.lotNo} maxLength={60} onChange={(e) => setF({ ...f, lotNo: e.target.value })} style={inputStyle} data-testid="if-lot" /></FormField>
        <FormField label="Jumlah lot *" basis="16%"><input type="number" min="1" value={f.qty} onChange={(e) => setF({ ...f, qty: e.target.value })} style={inputStyle} data-testid="if-qty" /></FormField>
        <FormField label="Catatan" basis="52%"><input value={f.note} maxLength={300} onChange={(e) => setF({ ...f, note: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="if-save">{busy ? 'Menyimpan…' : 'Buat inspeksi'}</button>
    </Modal>
  );
}

function InspDetail({ insp: i, role, onClose, onChanged, onError }) {
  const [busy, setBusy] = useState(false);
  const meas = {};
  (i.measurements || []).forEach((m) => { meas[`${m.sampleNo}|${m.param}`] = m; });
  const [vals, setVals] = useState({});
  const [dec, setDec] = useState({ decision: 'accept_conditional', note: '' });
  const [capa, setCapa] = useState({ action: '', owner: '', dueDate: todayISO() });
  const [note, setNote] = useState('');
  const params = i.parameters || [];
  const size = i.sampleSize || 0;
  const canEnter = ['pending', 'recheck'].includes(i.status);
  const canDecide = MGR.includes(role) && (['failed', 'recheck'].includes(i.status) || i.status === 'passed');
  const run = async (fn, text) => { setBusy(true); try { const d = await fn(); await onChanged(d, text); setVals({}); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const cellVal = (n, p) => (vals[`${n}|${p.name}`] !== undefined ? vals[`${n}|${p.name}`] : (meas[`${n}|${p.name}`] ? (p.type === 'numeric' ? String(meas[`${n}|${p.name}`].value) : meas[`${n}|${p.name}`].pass ? 'pass' : 'fail') : ''));
  const submit = () => {
    const out = [];
    Object.entries(vals).forEach(([k, v]) => {
      if (v === '') return;
      const [n, ...rest] = k.split('|');
      const pname = rest.join('|');
      const p = params.find((x) => x.name === pname);
      out.push(p.type === 'numeric' ? { sampleNo: Number(n), param: pname, value: Number(v) } : { sampleNo: Number(n), param: pname, pass: v === 'pass' });
    });
    if (out.length === 0) { onError('Belum ada hasil ukur yang diisi.'); return; }
    run(() => api.post(`/qc/inspections/${i.id}/results`, { measurements: out, note }), 'Hasil ukur disimpan dan dievaluasi.');
  };
  const decisions = i.refType === 'production' && i.reportNo > 0 ? ['accept', 'accept_conditional', 'rework', 'scrap'] : Object.keys(DECISION);

  return (
    <Modal title={`${i.inspectionNumber} — ${i.productName}`} onClose={onClose} width={1150}>
      <Grid>
        <KV label="Status"><QStatus s={i.status} /></KV><KV label="Titik">{POINT[i.point]}</KV><KV label="Spesifikasi">{i.specName}</KV>
        <KV label="Sumber">{REF[i.refType]} {i.refNumber}{i.reportNo ? ` (laporan #${i.reportNo})` : ''}</KV><KV label="Batch">{i.lotNo || '-'}</KV><KV label="Lot / sampel">{i.qty} / {i.sampleSize}</KV>
        <KV label="Hasil ukur gagal">{i.failedCount} dari {i.totalMeasured} ({i.failRate}%)</KV><KV label="Batas tolak">{i.rejectPct}%</KV><KV label="Keputusan">{DECISION[i.decision] || '-'}</KV>
      </Grid>
      {i.quarantine && i.status !== 'closed' && <p style={{ color: '#a71d2a', margin: '4px 0' }} data-testid="qi-quarantine">🔒 Barang dikarantina dan tidak boleh dipakai/dikirim sampai ada keputusan.</p>}
      {i.decisionNote && <p style={{ margin: '4px 0' }}><b>Catatan keputusan:</b> {i.decisionNote} <span style={{ color: '#888' }}>({i.decidedByName})</span></p>}

      <h4 style={{ margin: '10px 0 4px' }}>Hasil pengukuran</h4>
      <div style={{ overflow: 'auto', maxHeight: '320px' }}>
        <table style={tableStyle}>
          <thead><tr><th style={headCell}>Sampel</th>{params.map((p) => <th key={p.name} style={headCell}>{p.name}{p.critical ? '*' : ''}<div style={{ fontWeight: 'normal', fontSize: '11px', color: '#777' }}>{p.type === 'numeric' ? `${p.min ?? '…'} – ${p.max ?? '…'} ${p.unit || ''}` : 'lulus/gagal'}</div></th>)}</tr></thead>
          <tbody>
            {Array.from({ length: size }, (_, k) => k + 1).map((n) => (
              <tr key={n}><td style={cell}>#{n}</td>
                {params.map((p) => {
                  const m = meas[`${n}|${p.name}`];
                  const bg = vals[`${n}|${p.name}`] !== undefined ? '#fffbe6' : m ? (m.pass ? '#f1fbf3' : '#fdf1f2') : undefined;
                  return (
                    <td key={p.name} style={{ ...cell, background: bg }}>
                      {canEnter ? (p.type === 'numeric'
                        ? <input type="number" step="any" value={cellVal(n, p)} onChange={(e) => setVals({ ...vals, [`${n}|${p.name}`]: e.target.value })} style={{ ...inputStyle, width: '90px' }} data-testid={`qm-${n}-${p.name}`} />
                        : <select value={cellVal(n, p)} onChange={(e) => setVals({ ...vals, [`${n}|${p.name}`]: e.target.value })} style={{ padding: '5px' }} data-testid={`qm-${n}-${p.name}`}><option value="">—</option><option value="pass">Lulus</option><option value="fail">Gagal</option></select>)
                        : (m ? (p.type === 'numeric' ? `${m.value} ${m.pass ? '✓' : '✗'}` : m.pass ? 'Lulus ✓' : 'Gagal ✗') : '-')}
                    </td>
                  );
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {canEnter && (
        <div style={{ margin: '8px 0' }}>
          <input placeholder="Catatan inspeksi (opsional)" value={note} onChange={(e) => setNote(e.target.value)} style={{ ...inputStyle, width: '340px', marginRight: '8px' }} />
          <button disabled={busy} onClick={submit} style={btn('#007bff')} data-testid="qm-save">Simpan hasil ukur</button>
          {i.status === 'pending' && i.reportNo === 0 && <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) run(() => api.post(`/qc/inspections/${i.id}/cancel`, { note: n.trim() }), 'Inspeksi dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>}
        </div>
      )}

      {canDecide && (
        <div style={{ background: '#fff7f0', padding: '12px', borderRadius: '6px', margin: '10px 0' }} data-testid="qi-decide">
          <b>Keputusan {i.status === 'passed' ? '(terapkan ulang penerimaan)' : 'untuk barang yang tidak lulus'}</b>
          <Grid>
            <FormField label="Keputusan" basis="26%"><select value={dec.decision} onChange={(e) => setDec({ ...dec, decision: e.target.value })} style={inputStyle} data-testid="qd-decision">{(i.status === 'passed' ? ['accept'] : decisions).map((k) => <option key={k} value={k}>{DECISION[k]}</option>)}</select></FormField>
            <FormField label="Alasan / dasar keputusan *" basis="60%"><input value={dec.note} maxLength={300} onChange={(e) => setDec({ ...dec, note: e.target.value })} style={inputStyle} data-testid="qd-note" /></FormField>
          </Grid>
          <button disabled={busy} onClick={() => run(() => api.post(`/qc/inspections/${i.id}/decide`, dec), 'Keputusan diterapkan.')} style={btn('#fd7e14')} data-testid="qd-submit">Terapkan keputusan</button>
        </div>
      )}
      {['failed', 'recheck'].includes(i.status) && !MGR.includes(role) && <p style={{ color: '#856404', fontSize: '13px' }}>Menunggu keputusan Manager/Admin.</p>}

      {!['pending', 'cancelled'].includes(i.status) && (
        <div style={{ margin: '10px 0' }}>
          <h4 style={{ margin: '0 0 4px' }}>Tindakan korektif</h4>
          <table style={tableStyle}>
            <thead><tr>{['#', 'Tindakan', 'Penanggung jawab', 'Tenggat', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {(i.capa || []).map((c) => (
                <tr key={c.no}><td style={cell}>{c.no}</td><td style={cell}>{c.action}</td><td style={cell}>{c.owner || '-'}</td><td style={cell}>{fmtDate(c.dueDate)}</td><td style={cell}>{c.status === 'done' ? <PStatus status="completed" /> : 'Terbuka'}</td>
                  <td style={cell}>{c.status === 'open' && <button disabled={busy} onClick={() => { const n = window.prompt('Hasil penyelesaian (wajib):'); if (n && n.trim()) run(() => api.post(`/qc/inspections/${i.id}/capa/${c.no}/complete`, { note: n.trim() }), 'Tindakan korektif diselesaikan.'); }} style={btn('#28a745')}>Selesai</button>}</td></tr>
              ))}
              {(i.capa || []).length === 0 && <tr><td colSpan={6} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada tindakan korektif.</td></tr>}
            </tbody>
          </table>
          <div style={{ display: 'flex', gap: '8px', marginTop: '6px', flexWrap: 'wrap' }}>
            <input placeholder="Tindakan korektif" value={capa.action} maxLength={300} onChange={(e) => setCapa({ ...capa, action: e.target.value })} style={{ ...inputStyle, width: '300px' }} data-testid="ca-action" />
            <input placeholder="Penanggung jawab" value={capa.owner} maxLength={80} onChange={(e) => setCapa({ ...capa, owner: e.target.value })} style={{ ...inputStyle, width: '160px' }} data-testid="ca-owner" />
            <input type="date" value={capa.dueDate} onChange={(e) => setCapa({ ...capa, dueDate: e.target.value })} style={{ ...inputStyle, width: '150px' }} />
            <button disabled={busy || !capa.action.trim()} onClick={() => run(() => api.post(`/qc/inspections/${i.id}/capa`, capa).then((d) => { setCapa({ action: '', owner: '', dueDate: todayISO() }); return d; }), 'Tindakan korektif ditambahkan.')} style={btn('#17a2b8')} data-testid="ca-add">+ Tambah</button>
          </div>
        </div>
      )}
      <HistoryTable history={i.history} />
    </Modal>
  );
}

/* ---------------------------------- Laporan ---------------------------------- */
function DefectReport() {
  const [from, setFrom] = useState(() => { const d = new Date(); d.setDate(d.getDate() - 29); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; });
  const [to, setTo] = useState(todayISO());
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/qc/reports/defects?from=${from}&to=${to}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <FormField label="Dari" basis="18%"><input type="date" value={from} onChange={(e) => setFrom(e.target.value)} style={inputStyle} /></FormField>
        <FormField label="Sampai" basis="18%"><input type="date" value={to} onChange={(e) => setTo(e.target.value)} style={inputStyle} /></FormField>
        <button onClick={load} style={btn('#17a2b8')} data-testid="qr-load">Tampilkan</button>
      </div>
      {data && (
        <div data-testid="qr-result">
          <p>Total inspeksi <b>{data.summary.total || 0}</b> · lulus <b>{data.summary.passed || 0}</b> · gagal <b>{data.summary.failed || 0}</b> · periksa lanjutan <b>{data.summary.recheck || 0}</b> · menunggu <b>{data.summary.pending || 0}</b> · tindakan korektif terbuka <b>{data.openCapa}</b></p>
          <h4>Per produk</h4>
          <table style={tableStyle}>
            <thead><tr>{['Produk', 'Inspeksi', 'Lulus', 'Gagal', 'Lanjutan', 'Hasil ukur gagal', 'Defect rate'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{data.byProduct.map((p) => <tr key={p.productId}><td style={cell}>{p.productName}</td><td style={cell}>{p.total}</td><td style={cell}>{p.passed}</td><td style={cell}>{p.failed}</td><td style={cell}>{p.recheck}</td><td style={cell}>{p.defects}</td><td style={cell}>{p.defectRate}%</td></tr>)}</tbody>
          </table>
          <h4>Parameter paling sering gagal</h4>
          <table style={tableStyle}>
            <thead><tr>{['Produk · parameter', 'Jumlah kegagalan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{data.byParameter.map((p) => <tr key={p.param}><td style={cell}>{p.param}</td><td style={cell}>{p.failures}</td></tr>)}
              {data.byParameter.length === 0 && <tr><td colSpan={2} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada kegagalan pada periode ini.</td></tr>}</tbody>
          </table>
          <h4>Keputusan</h4>
          <p>{Object.entries(data.byDecision).map(([k, v]) => `${DECISION[k] || k}: ${v}`).join(' · ') || '-'}</p>
          {data.overdueCapa.length > 0 && (
            <>
              <h4 style={{ color: '#a71d2a' }}>Tindakan korektif melewati tenggat</h4>
              <table style={tableStyle}>
                <thead><tr>{['Inspeksi', 'Produk', 'Tindakan', 'PJ', 'Tenggat'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
                <tbody>{data.overdueCapa.map((c, k) => <tr key={k}><td style={cell}>{c.inspection}</td><td style={cell}>{c.product}</td><td style={cell}>{c.action}</td><td style={cell}>{c.owner || '-'}</td><td style={cell}>{fmtDate(c.dueDate)}</td></tr>)}</tbody>
              </table>
            </>
          )}
        </div>
      )}
    </div>
  );
}
