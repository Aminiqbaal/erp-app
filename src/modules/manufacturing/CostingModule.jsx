import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, todayISO, normRole,
} from '../procurement/procShared';

const MGR = ['manager', 'admin', 'super_admin'];
const num = (v) => (v === '' || v === null || v === undefined ? 0 : Number(v));
const fmtQty = (v) => Number(v || 0).toLocaleString('id-ID', { maximumFractionDigits: 4 });
const rp = (v) => `Rp ${Number(v || 0).toLocaleString('id-ID', { maximumFractionDigits: 0 })}`;
const SCRAP = { material_defect: 'Cacat material', machine: 'Mesin', operator: 'Operator', process: 'Proses', other: 'Lainnya', qc_reject: 'Ditolak QC', '': '(tanpa alasan)' };
const varColor = (v) => (v > 0.005 ? '#a71d2a' : v < -0.005 ? '#155724' : '#333');
const Var = ({ v }) => <span style={{ color: varColor(v), fontWeight: 600 }}>{v > 0 ? '▲ ' : v < 0 ? '▼ ' : ''}{rp(Math.abs(v))}</span>;
const daysAgo = (n) => { const d = new Date(); d.setDate(d.getDate() - n); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; };

export default function CostingModule({ role }) {
  const [tab, setTab] = useState('orders');
  const r = normRole(role);
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>💰 Production Costing &amp; Scrap</h2>
      <p style={{ color: '#666' }}>
        Biaya standar (material, tenaga kerja, overhead) vs biaya aktual per production order, analisis selisih, pengukuran scrap, dan posting hasil costing.
        Selisih ▲ (merah) = biaya aktual lebih besar dari standar (tidak menguntungkan); ▼ (hijau) = lebih hemat.
      </p>
      <TabBar tabs={[['orders', 'Biaya per order'], ['posted', 'Costing terposting'], ['standards', 'Biaya standar & kebijakan'], ['variance', 'Laporan selisih'], ['scrap', 'Laporan scrap']]} value={tab} onChange={setTab} />
      {tab === 'orders' && <OrderCosts role={r} />}
      {tab === 'posted' && <Posted role={r} />}
      {tab === 'standards' && <Standards role={r} />}
      {tab === 'variance' && <VarianceReport />}
      {tab === 'scrap' && <ScrapReport />}
    </div>
  );
}

function OrderCosts({ role }) {
  const rows = useData('/costing/orders');
  const [detail, setDetail] = useState(null);
  const [msg, setMsg] = useState(null);
  const open = async (id) => { try { setDetail(await api.get(`/costing/orders/${id}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  const post = async (c) => {
    const note = window.prompt('Catatan posting (opsional):');
    if (note === null) return;
    try {
      const doc = await api.post(`/costing/orders/${c.orderId}/post`, { note });
      setMsg({ type: 'ok', text: `Costing ${doc.costingNumber} diposting.` });
      await rows.reload();
      setDetail(await api.get(`/costing/orders/${c.orderId}`));
    } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {rows.error && <Notice msg={{ type: 'err', text: rows.error }} onClose={() => {}} />}
      <table style={tableStyle}>
        <thead><tr>{['Order', 'Produk', 'Status', 'Target', 'Baik', 'Scrap', 'Biaya aktual', 'Biaya scrap', 'Standar diserap', 'Selisih', 'Costing', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {rows.data.map((o) => (
            <tr key={o.id} data-testid={`oc-row-${o.orderNumber}`}>
              <td style={cell}><b>{o.orderNumber}</b></td><td style={cell}>{o.productName}</td><td style={cell}><PStatus status={o.status} /></td><td style={cell}>{o.targetQty}</td><td style={cell}>{o.goodQty}</td><td style={cell}>{o.scrapQty}</td>
              <td style={cell}>{rp(o.actualTotal)}</td><td style={cell}>{rp(o.scrapCost)}</td><td style={cell}>{rp(o.stdAbsorbed)}</td><td style={cell}><Var v={o.variance} /></td><td style={cell}>{o.costingNumber || '-'}</td>
              <td style={cell}><button onClick={() => open(o.id)} style={btn('#17a2b8')} data-testid={`oc-open-${o.orderNumber}`}>Rincian</button></td>
            </tr>
          ))}
          {rows.data.length === 0 && <tr><td colSpan={12} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada order berjalan/selesai.</td></tr>}
        </tbody>
      </table>
      {detail && (
        <Modal title={`Costing ${detail.orderNumber} — ${detail.productName}`} onClose={() => setDetail(null)} width={1050}>
          <Grid>
            <KV label="Status order"><PStatus status={detail.status} /></KV><KV label="Hasil baik / scrap">{detail.goodQty} / {detail.scrapQty} (target {detail.targetQty})</KV>
            <KV label="Waktu proses">{fmtQty(detail.processMinutes)} menit</KV><KV label="Work center">{detail.workCenterName || '-'}</KV>
            <KV label="Sumber standar">{detail.standard.source}</KV><KV label="Costing">{detail.costingNumber || 'belum diposting'}</KV>
          </Grid>
          <table style={{ ...tableStyle, marginTop: '10px' }} data-testid="oc-breakdown">
            <thead><tr>{['Komponen', 'Standar / unit', 'Standar diserap', 'Aktual (unit baik)', 'Selisih'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {[['Material', 'material'], ['Tenaga kerja', 'labor'], ['Overhead', 'overhead']].map(([label, k]) => {
                const share = detail.standard.unit > 0 ? detail.standard.absorbed * (detail.standard[k] / detail.standard.unit) : 0;
                return <tr key={k}><td style={cell}>{label}</td><td style={cell}>{rp(detail.standard[k])}</td><td style={cell}>{rp(share)}</td><td style={cell}>{rp(detail.actual[k] * (detail.actual.total > 0 ? detail.actual.goodCost / detail.actual.total : 1))}</td><td style={cell}><Var v={detail.variance[k]} /></td></tr>;
              })}
              <tr style={{ background: '#f6f6f6', fontWeight: 600 }}><td style={cell}>Total</td><td style={cell}>{rp(detail.standard.unit)}</td><td style={cell}>{rp(detail.standard.absorbed)}</td><td style={cell}>{rp(detail.actual.goodCost)}</td><td style={cell} data-testid="oc-variance"><Var v={detail.variance.total} /> ({detail.variance.percent}%)</td></tr>
            </tbody>
          </table>
          {detail.variance.flagged && <p style={{ color: '#a71d2a' }}>⚠ Selisih melebihi ambang {detail.variance.threshold}% — perlu analisis.</p>}
          <p style={{ margin: '8px 0' }}>Biaya aktual total <b>{rp(detail.actual.total)}</b> (material {rp(detail.actual.material)} · tenaga kerja {rp(detail.actual.labor)} · overhead {rp(detail.actual.overhead)}) · biaya aktual per unit baik <b>{rp(detail.actual.unitCost)}</b> vs standar <b>{rp(detail.standard.unit)}</b></p>
          <p style={{ margin: '8px 0' }}><b>Scrap</b> ({detail.scrap.policy === 'expense' ? 'dibebankan terpisah' : 'diserap unit baik'}): {detail.scrap.qty} unit, biaya {rp(detail.scrap.cost)} · {detail.scrap.reasons.map((x) => `${SCRAP[x.reason] ?? x.reason} ${x.qty}`).join(', ') || 'tanpa scrap'}</p>
          <h4 style={{ margin: '8px 0 4px' }}>Pemakaian material</h4>
          <table style={tableStyle}>
            <thead><tr>{['Material', 'Rencana', 'Terpakai', 'Selisih qty', 'Biaya/unit', 'Nilai', 'Selisih nilai'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{detail.materials.map((m) => <tr key={m.productId}><td style={cell}>{m.name}</td><td style={cell}>{fmtQty(m.planQty)}</td><td style={cell}>{fmtQty(m.usedQty)}</td><td style={{ ...cell, color: varColor(m.usageVarianceQty) }}>{fmtQty(m.usageVarianceQty)}</td><td style={cell}>{rp(m.unitCost)}</td><td style={cell}>{rp(m.value)}</td><td style={cell}><Var v={m.usageVarianceValue} /></td></tr>)}</tbody>
          </table>
          <div style={{ margin: '12px 0' }}>
            {MGR.includes(role) && detail.status === 'completed' && !detail.costingId && <button onClick={() => post(detail)} style={btn('#28a745')} data-testid="oc-post">Posting hasil costing</button>}
            {detail.status !== 'completed' && <span style={{ color: '#856404', fontSize: '13px' }}>Order masih berjalan: angka bersifat sementara. Posting dilakukan setelah order ditutup.</span>}
          </div>
        </Modal>
      )}
    </div>
  );
}

function Posted({ role }) {
  const list = useData('/costing/records');
  const [detail, setDetail] = useState(null);
  const [msg, setMsg] = useState(null);
  const reverse = async (c) => {
    const note = window.prompt('Alasan pembatalan posting (wajib):');
    if (!note || !note.trim()) return;
    try { await api.post(`/costing/records/${c.id}/reverse`, { note: note.trim() }); setMsg({ type: 'ok', text: 'Posting dibatalkan; order dapat dihitung ulang.' }); await list.reload(); setDetail(null); } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <table style={tableStyle}>
        <thead><tr>{['No. costing', 'Order', 'Produk', 'Biaya aktual / unit', 'Standar / unit', 'Selisih', 'Scrap', 'Diposting', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {list.data.map((c) => (
            <tr key={c.id} data-testid={`cr-row-${c.costingNumber}`}>
              <td style={cell}><b>{c.costingNumber}</b></td><td style={cell}>{c.orderNumber}</td><td style={cell}>{c.productName}</td><td style={cell}>{rp(c.actual?.unitCost)}</td><td style={cell}>{rp(c.standard?.unit)}</td>
              <td style={cell}><Var v={c.variance?.total || 0} /></td><td style={cell}>{c.scrapQty} ({rp(c.scrap?.cost)})</td><td style={cell}>{fmtDate(c.postedDate)} · {c.postedByName}</td>
              <td style={cell}><PStatus status={c.status === 'posted' ? 'completed' : 'cancelled'} /></td>
              <td style={cell}><button onClick={() => setDetail(c)} style={btn('#17a2b8')} data-testid={`cr-open-${c.costingNumber}`}>Jurnal</button></td>
            </tr>
          ))}
          {list.data.length === 0 && <tr><td colSpan={10} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada costing yang diposting.</td></tr>}
        </tbody>
      </table>
      {detail && (
        <Modal title={`${detail.costingNumber} — jurnal rekapitulasi`} onClose={() => setDetail(null)} width={760}>
          <table style={tableStyle}>
            <thead><tr>{['Akun', 'Debit', 'Kredit'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{(detail.journal || []).map((j, i) => <tr key={i}><td style={cell}>{j.account}</td><td style={cell}>{j.debit ? rp(j.debit) : ''}</td><td style={cell}>{j.credit ? rp(j.credit) : ''}</td></tr>)}
              {(detail.journal || []).length === 0 && <tr><td colSpan={3} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada jurnal penyesuaian (biaya aktual = standar).</td></tr>}</tbody>
          </table>
          <p style={{ fontSize: '12px', color: '#777' }}>Jurnal ini adalah rekapitulasi informasional untuk diteruskan ke akuntansi; pergerakan persediaan sudah tercatat pada kartu stok.</p>
          {detail.status === 'posted' && MGR.includes(role) && <button onClick={() => reverse(detail)} style={btn('#dc3545')} data-testid="cr-reverse">Batalkan posting</button>}
          {detail.reversalNote && <p style={{ color: '#856404' }}>Dibatalkan: {detail.reversalNote}</p>}
          <HistoryTable history={detail.history} />
        </Modal>
      )}
    </div>
  );
}

function Standards({ role }) {
  const stds = useData('/costing/standards');
  const products = useData('/products');
  const wcs = useData('/work-centers');
  const policy = useData('/costing/policy');
  const pol = Array.isArray(policy.data) ? {} : policy.data || {};
  const [f, setF] = useState({ productId: '', materialPerUnit: 0, laborPerUnit: 0, overheadPerUnit: 0, note: '', wcId: '', mpu: 0 });
  const [pf, setPf] = useState(null);
  const [msg, setMsg] = useState(null);
  const isMgr = MGR.includes(role);
  const isAdmin = ['admin', 'super_admin'].includes(role);
  const err = (e) => setMsg({ type: 'err', text: e.message || e });
  const suggest = async () => {
    try {
      const q = f.wcId ? `?workCenterId=${f.wcId}&minutesPerUnit=${num(f.mpu)}` : '';
      const s = await api.get(`/costing/standards/${f.productId}/suggest${q}`);
      setF({ ...f, materialPerUnit: s.materialPerUnit, laborPerUnit: s.laborPerUnit, overheadPerUnit: s.overheadPerUnit });
      setMsg({ type: 'ok', text: `Saran dihitung dari ${s.bomNumber} dan biaya material terkini.` });
    } catch (e) { err(e); }
  };
  const save = async () => {
    try {
      await api.put(`/costing/standards/${f.productId}`, { materialPerUnit: num(f.materialPerUnit), laborPerUnit: num(f.laborPerUnit), overheadPerUnit: num(f.overheadPerUnit), note: f.note });
      setMsg({ type: 'ok', text: 'Biaya standar tersimpan.' }); await stds.reload();
    } catch (e) { err(e); }
  };
  const savePolicy = async () => { try { await api.put('/costing/policy', { scrapPolicy: pf.scrapPolicy, varianceThresholdPct: num(pf.varianceThresholdPct) }); setPf(null); await policy.reload(); setMsg({ type: 'ok', text: 'Kebijakan tersimpan.' }); } catch (e) { err(e); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ background: '#f9f9f9', padding: '12px', borderRadius: '6px', marginBottom: '12px' }} data-testid="cp-box">
        <b>Kebijakan costing</b>: scrap {pol.scrapPolicy === 'absorb' ? 'diserap unit baik' : 'dibebankan terpisah (expense)'} · ambang selisih {pol.varianceThresholdPct ?? 5}%
        {isAdmin && <button onClick={() => setPf({ scrapPolicy: pol.scrapPolicy || 'expense', varianceThresholdPct: pol.varianceThresholdPct ?? 5 })} style={{ ...btn('#17a2b8'), marginLeft: '10px' }} data-testid="cp-edit">Ubah</button>}
        {pf && (
          <div style={{ marginTop: '8px' }}>
            <select value={pf.scrapPolicy} onChange={(e) => setPf({ ...pf, scrapPolicy: e.target.value })} style={{ padding: '6px' }} data-testid="cp-policy"><option value="expense">Expense — biaya scrap dibebankan terpisah</option><option value="absorb">Absorb — biaya scrap diserap unit baik</option></select>
            <input type="number" min="0" max="100" step="any" value={pf.varianceThresholdPct} onChange={(e) => setPf({ ...pf, varianceThresholdPct: e.target.value })} style={{ ...inputStyle, width: '90px', margin: '0 8px' }} data-testid="cp-threshold" /> % ambang
            <button onClick={savePolicy} style={btn('#28a745')} data-testid="cp-save">Simpan</button>
          </div>
        )}
      </div>
      {isMgr && (
        <div style={{ background: '#f6fbff', padding: '12px', borderRadius: '6px', marginBottom: '12px' }}>
          <b>Tetapkan biaya standar per unit</b>
          <p style={{ fontSize: '12px', color: '#666', margin: '4px 0' }}>Tanpa biaya standar tersimpan, sistem memakai perhitungan otomatis: material dari BOM × biaya material terkini; tenaga kerja &amp; overhead dari tarif work center × menit per unit pada order. Isi material 0 untuk tetap otomatis.</p>
          <Grid>
            <FormField label="Produk *" basis="26%"><select value={f.productId} onChange={(e) => setF({ ...f, productId: e.target.value })} style={inputStyle} data-testid="cs-product"><option value="">— pilih —</option>{products.data.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select></FormField>
            <FormField label="Work center (untuk saran)" basis="22%"><select value={f.wcId} onChange={(e) => setF({ ...f, wcId: e.target.value })} style={inputStyle} data-testid="cs-wc"><option value="">—</option>{wcs.data.map((w) => <option key={w.id} value={w.id}>{w.code}</option>)}</select></FormField>
            <FormField label="Menit/unit" basis="10%"><input type="number" min="0" step="any" value={f.mpu} onChange={(e) => setF({ ...f, mpu: e.target.value })} style={inputStyle} data-testid="cs-mpu" /></FormField>
            <div style={{ alignSelf: 'flex-end' }}><button disabled={!f.productId} onClick={suggest} style={btn('#6f42c1')} data-testid="cs-suggest">Hitung saran</button></div>
          </Grid>
          <Grid>
            <FormField label="Material / unit" basis="18%"><input type="number" min="0" step="any" value={f.materialPerUnit} onChange={(e) => setF({ ...f, materialPerUnit: e.target.value })} style={inputStyle} data-testid="cs-mat" /></FormField>
            <FormField label="Tenaga kerja / unit" basis="18%"><input type="number" min="0" step="any" value={f.laborPerUnit} onChange={(e) => setF({ ...f, laborPerUnit: e.target.value })} style={inputStyle} data-testid="cs-lab" /></FormField>
            <FormField label="Overhead / unit" basis="18%"><input type="number" min="0" step="any" value={f.overheadPerUnit} onChange={(e) => setF({ ...f, overheadPerUnit: e.target.value })} style={inputStyle} data-testid="cs-oh" /></FormField>
            <FormField label="Catatan" basis="30%"><input value={f.note} maxLength={300} onChange={(e) => setF({ ...f, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={!f.productId} onClick={save} style={btn('#28a745')} data-testid="cs-save">Simpan biaya standar</button>
        </div>
      )}
      <table style={tableStyle}>
        <thead><tr>{['Produk', 'Material', 'Tenaga kerja', 'Overhead', 'Total / unit', 'Diperbarui', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {stds.data.map((s) => (
            <tr key={s.id} data-testid={`cs-row-${s.productName}`}>
              <td style={cell}>{s.productName}</td><td style={cell}>{s.materialPerUnit > 0 ? rp(s.materialPerUnit) : 'otomatis (BOM)'}</td><td style={cell}>{rp(s.laborPerUnit)}</td><td style={cell}>{rp(s.overheadPerUnit)}</td>
              <td style={cell}>{rp((s.materialPerUnit || 0) + (s.laborPerUnit || 0) + (s.overheadPerUnit || 0))}</td><td style={cell}>{s.updatedByName}</td>
              <td style={cell}>{isMgr && <><button onClick={() => setF({ productId: s.id, materialPerUnit: s.materialPerUnit, laborPerUnit: s.laborPerUnit, overheadPerUnit: s.overheadPerUnit, note: s.note || '', wcId: '', mpu: 0 })} style={btn('#17a2b8')}>Ubah</button><button onClick={async () => { if (window.confirm('Hapus biaya standar (kembali ke otomatis)?')) { try { await api.del(`/costing/standards/${s.id}`); await stds.reload(); } catch (e) { err(e); } } }} style={btn('#6c757d')}>Hapus</button></>}</td>
            </tr>
          ))}
          {stds.data.length === 0 && <tr><td colSpan={7} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada biaya standar tersimpan (memakai perhitungan otomatis).</td></tr>}
        </tbody>
      </table>
    </div>
  );
}

function useRange(days) {
  const [from, setFrom] = useState(daysAgo(days));
  const [to, setTo] = useState(todayISO());
  return { from, to, setFrom, setTo };
}

function VarianceReport() {
  const rg = useRange(89);
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/costing/reports/variance?from=${rg.from}&to=${rg.to}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <FormField label="Dari" basis="18%"><input type="date" value={rg.from} onChange={(e) => rg.setFrom(e.target.value)} style={inputStyle} /></FormField>
        <FormField label="Sampai" basis="18%"><input type="date" value={rg.to} onChange={(e) => rg.setTo(e.target.value)} style={inputStyle} /></FormField>
        <button onClick={load} style={btn('#17a2b8')} data-testid="vr-load">Tampilkan</button>
      </div>
      {data && (
        <div data-testid="vr-result">
          <p>{data.total.orders} order terposting · biaya aktual unit baik <b>{rp(data.total.actualCost)}</b> vs standar <b>{rp(data.total.standardAbsorbed)}</b> · selisih total <b data-testid="vr-total"><Var v={data.total.totalVariance} /></b> · biaya scrap {rp(data.total.scrapCost)}</p>
          <table style={tableStyle}>
            <thead><tr>{['Produk', 'Order', 'Unit baik', 'Aktual / unit', 'Selisih material', 'Selisih tenaga kerja', 'Selisih overhead', 'Selisih total', 'Scrap'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{data.rows.map((r) => <tr key={r.productId}><td style={cell}>{r.productName}</td><td style={cell}>{r.orders}</td><td style={cell}>{fmtQty(r.goodQty)}</td><td style={cell}>{rp(r.actualUnitCost)}</td><td style={cell}><Var v={r.materialVariance} /></td><td style={cell}><Var v={r.laborVariance} /></td><td style={cell}><Var v={r.overheadVariance} /></td><td style={cell}><Var v={r.totalVariance} /></td><td style={cell}>{fmtQty(r.scrapQty)} ({rp(r.scrapCost)})</td></tr>)}
              {data.rows.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada costing terposting pada periode ini.</td></tr>}</tbody>
          </table>
          {data.flagged.length > 0 && (
            <>
              <h4 style={{ color: '#a71d2a' }}>Selisih melebihi ambang</h4>
              <ul>{data.flagged.map((f) => <li key={f.costingNumber}>{f.costingNumber} · {f.orderNumber} · {f.productName}: {rp(f.variance)} ({f.percent}%)</li>)}</ul>
            </>
          )}
        </div>
      )}
    </div>
  );
}

function ScrapReport() {
  const rg = useRange(29);
  const [data, setData] = useState(null);
  const [msg, setMsg] = useState(null);
  const load = async () => { try { setData(await api.get(`/costing/reports/scrap?from=${rg.from}&to=${rg.to}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); } };
  const Tbl = ({ title, rows, k, label }) => (
    <div style={{ flex: 1, minWidth: '260px' }}>
      <h4 style={{ margin: '8px 0 4px' }}>{title}</h4>
      <table style={tableStyle}>
        <thead><tr>{[label, 'Qty', 'Est. biaya'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{rows.map((r) => <tr key={r[k]}><td style={cell}>{SCRAP[r[k]] ?? r[k]}</td><td style={cell}>{fmtQty(r.qty)}</td><td style={cell}>{rp(r.cost)}</td></tr>)}
          {rows.length === 0 && <tr><td colSpan={3} style={{ ...cell, textAlign: 'center', color: '#888' }}>-</td></tr>}</tbody>
      </table>
    </div>
  );
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px' }}>
        <FormField label="Dari" basis="18%"><input type="date" value={rg.from} onChange={(e) => rg.setFrom(e.target.value)} style={inputStyle} /></FormField>
        <FormField label="Sampai" basis="18%"><input type="date" value={rg.to} onChange={(e) => rg.setTo(e.target.value)} style={inputStyle} /></FormField>
        <button onClick={load} style={btn('#17a2b8')} data-testid="sr-load">Tampilkan</button>
      </div>
      {data && (
        <div data-testid="sr-result">
          <p>Total scrap <b data-testid="sr-total">{fmtQty(data.totalQty)}</b> unit · estimasi biaya <b>{rp(data.estimatedCost)}</b> · tingkat scrap <b>{data.scrapRatePct}%</b> dari total output</p>
          <div style={{ display: 'flex', gap: '16px', flexWrap: 'wrap' }}>
            <Tbl title="Per alasan" rows={data.byReason} k="reason" label="Alasan" />
            <Tbl title="Per produk" rows={data.byProduct} k="product" label="Produk" />
            <Tbl title="Per work center" rows={data.byWorkCenter} k="workCenter" label="Work center" />
          </div>
          <p style={{ fontSize: '12px', color: '#777' }}>{data.note}</p>
        </div>
      )}
    </div>
  );
}
