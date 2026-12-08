import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, todayISO, normRole, myUid,
} from '../procurement/procShared';

const APPROVER = ['manager', 'admin', 'super_admin'];
const num = (v) => (v === '' || v === null || v === undefined ? 0 : Number(v));
const fmtQty = (v) => Number(v || 0).toLocaleString('id-ID', { maximumFractionDigits: 4 });
const TYPE_LABEL = { buy: 'Beli (PR)', make: 'Produksi', transfer: 'Transfer' };
const SRC_LABEL = { manual: 'Manual', sales_order: 'Sales Order', production_plan: 'Jadwal produksi' };

export default function MrpModule({ role }) {
  const runs = useData('/mrp/runs');
  const products = useData('/products');
  const [msg, setMsg] = useState(null);
  const [detail, setDetail] = useState(null);
  const [form, setForm] = useState(false);
  const r = normRole(role);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const open = async (id) => { try { setDetail(await api.get(`/mrp/runs/${id}`)); } catch (e) { err(e.message); } };
  const changed = async (doc, text) => {
    await runs.reload();
    setDetail(doc ? await api.get(`/mrp/runs/${doc.id}`).catch(() => doc) : null);
    if (text) ok(text);
  };

  return (
    <div>
      <h2 style={{ marginTop: 0 }}>📐 Material Requirements Planning (MRP)</h2>
      <p style={{ color: '#666' }}>
        Menghitung kebutuhan bersih material dari demand, BOM aktif, stok, safety stock, lead time, dan pesanan berjalan (PO, PR disetujui, production order).
        Hasilnya planned order (beli / produksi / transfer) yang ditinjau, disetujui, lalu dikonversi menjadi dokumen operasional.
      </p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {runs.error && <Notice msg={{ type: 'err', text: runs.error }} onClose={() => {}} />}
      <button onClick={() => setForm(true)} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="mrp-new">+ Jalankan MRP baru</button>
      <table style={tableStyle}>
        <thead><tr>{['No.', 'Nama', 'Horizon', 'Planned order', 'Beli / Produksi / Transfer', 'Dibuat oleh', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {runs.data.map((x) => (
            <tr key={x.id} data-testid={`mrp-row-${x.runNumber}`}>
              <td style={cell}><b>{x.runNumber}</b></td><td style={cell}>{x.name}</td>
              <td style={cell}>{fmtDate(x.horizonStart)} – {fmtDate(x.horizonEnd)}</td>
              <td style={cell}>{x.summary?.total ?? 0}</td>
              <td style={cell}>{x.summary?.buy ?? 0} / {x.summary?.make ?? 0} / {x.summary?.transfer ?? 0}</td>
              <td style={cell}>{x.createdByName}</td><td style={cell}><PStatus status={x.status} /></td>
              <td style={cell}><button onClick={() => open(x.id)} style={btn('#17a2b8')} data-testid={`mrp-open-${x.runNumber}`}>Rincian</button></td>
            </tr>
          ))}
          {runs.data.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada MRP run.</td></tr>}
        </tbody>
      </table>
      {form && (
        <MrpForm
          products={products.data} onClose={() => setForm(false)} onError={err}
          onSaved={async (doc) => { setForm(false); await runs.reload(); setDetail(doc); ok(`MRP ${doc.runNumber} dihitung dan disimpan sebagai draft.`); }}
        />
      )}
      {detail && <MrpDetail run={detail} role={r} products={products.data} onClose={() => setDetail(null)} onChanged={changed} onError={err} />}
    </div>
  );
}

function MrpForm({ products, run, onClose, onSaved, onError }) {
  const [f, setF] = useState({
    name: run?.name || '', horizonDays: run?.horizonDays || 90, includeSalesOrders: run ? !!run.includeSalesOrders : true,
    includeSafetyStock: run ? !!run.includeSafetyStock : true, notes: run?.notes || '',
  });
  const [demands, setDemands] = useState((run?.inputDemands || []).map((d) => ({ ...d })));
  const [busy, setBusy] = useState(false);
  const setD = (i, patch) => setDemands(demands.map((d, k) => (k === i ? { ...d, ...patch } : d)));
  const save = async () => {
    setBusy(true);
    try {
      const body = {
        ...f, horizonDays: Number(f.horizonDays), excludedSO: run?.excludedSO || [],
        demands: demands.map((d) => ({ productId: d.productId, qty: num(d.qty), requiredDate: d.requiredDate, source: d.source || 'manual', refNumber: d.refNumber || '', note: d.note || '' })),
      };
      const doc = run ? await api.put(`/mrp/runs/${run.id}`, body) : await api.post('/mrp/runs', body);
      await onSaved(doc);
    } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  return (
    <Modal title={run ? `Ubah masukan ${run.runNumber}` : 'Jalankan MRP baru'} onClose={onClose} width={980}>
      {run && <p style={{ color: '#856404', fontSize: '13px' }}>Menyimpan akan menghitung ulang seluruh hasil; penyesuaian manual pada planned order akan hilang.</p>}
      <Grid>
        <FormField label="Nama run *" basis="34%"><input value={f.name} maxLength={100} onChange={(e) => setF({ ...f, name: e.target.value })} style={inputStyle} data-testid="mf-name" /></FormField>
        <FormField label="Horizon (hari) *" basis="14%"><input type="number" min="7" max="365" value={f.horizonDays} onChange={(e) => setF({ ...f, horizonDays: e.target.value })} style={inputStyle} data-testid="mf-horizon" /></FormField>
        <FormField label="Catatan" basis="40%"><input value={f.notes} maxLength={500} onChange={(e) => setF({ ...f, notes: e.target.value })} style={inputStyle} /></FormField>
      </Grid>
      <label style={{ display: 'block', margin: '6px 0' }}><input type="checkbox" checked={f.includeSalesOrders} onChange={(e) => setF({ ...f, includeSalesOrders: e.target.checked })} data-testid="mf-so" /> Ambil Sales Order terbuka (sisa qty yang belum di-stock-out, tanggal kirim dalam horizon)</label>
      <label style={{ display: 'block', margin: '6px 0' }}><input type="checkbox" checked={f.includeSafetyStock} onChange={(e) => setF({ ...f, includeSafetyStock: e.target.checked })} data-testid="mf-safety" /> Pertahankan safety stock (parameter di Reorder Point &amp; Replenishment)</label>

      <h4 style={{ margin: '10px 0 6px' }}>Demand manual / jadwal produksi</h4>
      <table style={tableStyle}>
        <thead><tr>{['Produk', 'Qty', 'Dibutuhkan tanggal', 'Referensi', 'Catatan', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {demands.map((d, i) => (
            <tr key={i}>
              <td style={cell}><select value={d.productId} onChange={(e) => setD(i, { productId: e.target.value })} style={{ padding: '5px', minWidth: '200px' }} data-testid={`md-product-${i}`}><option value="">— pilih —</option>{products.map((p) => <option key={p.id} value={p.id}>{p.name}{p.sku ? ` (${p.sku})` : ''}</option>)}</select></td>
              <td style={cell}><input type="number" min="0" step="any" value={d.qty} onChange={(e) => setD(i, { qty: e.target.value })} style={{ ...inputStyle, width: '90px' }} data-testid={`md-qty-${i}`} /></td>
              <td style={cell}><input type="date" min={todayISO()} value={d.requiredDate} onChange={(e) => setD(i, { requiredDate: e.target.value })} style={inputStyle} data-testid={`md-date-${i}`} /></td>
              <td style={cell}><input value={d.refNumber || ''} maxLength={60} onChange={(e) => setD(i, { refNumber: e.target.value })} style={inputStyle} /></td>
              <td style={cell}><input value={d.note || ''} maxLength={200} onChange={(e) => setD(i, { note: e.target.value })} style={inputStyle} /></td>
              <td style={cell}><button onClick={() => setDemands(demands.filter((_, k) => k !== i))} style={btn('#dc3545')}>×</button></td>
            </tr>
          ))}
          {demands.length === 0 && <tr><td colSpan={6} style={{ ...cell, textAlign: 'center', color: '#888' }}>Tidak ada demand manual.</td></tr>}
        </tbody>
      </table>
      <div style={{ marginTop: '10px' }}>
        <button onClick={() => setDemands([...demands, { productId: '', qty: 1, requiredDate: todayISO(), source: 'manual', refNumber: '', note: '' }])} style={btn('#17a2b8')} data-testid="md-add">+ Demand</button>
        <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="mf-run">{busy ? 'Menghitung…' : run ? 'Simpan & hitung ulang' : 'Jalankan MRP'}</button>
      </div>
    </Modal>
  );
}

function MrpDetail({ run, role, products, onClose, onChanged, onError }) {
  const [tab, setTab] = useState('lines');
  const [busy, setBusy] = useState(false);
  const [edit, setEdit] = useState({});
  const [recalc, setRecalc] = useState(false);
  const [cv, setCv] = useState({ costCenterId: '', category: '' });
  const ccs = useData('/cost-centers');
  const whs = useData('/warehouses');
  const [excl, setExcl] = useState(run.excludedSO || []);
  const editable = ['draft', 'revision'].includes(run.status);
  const canDecide = APPROVER.includes(role) && (run.createdBy !== myUid() || role === 'super_admin');
  const lines = run.lines || [];
  const val = (l, k) => (edit[l.lineNo]?.[k] !== undefined ? edit[l.lineNo][k] : l[k]);
  const setE = (l, k, v) => setEdit({ ...edit, [l.lineNo]: { ...edit[l.lineNo], [k]: v } });
  const dirty = Object.keys(edit).length > 0;

  const run_ = async (fn, text) => { setBusy(true); try { const d = await fn(); await onChanged(d, text); setEdit({}); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (path, body, text) => run_(() => api.post(`/mrp/runs/${run.id}${path}`, body), text);
  const askNote = (label) => { const n = window.prompt(label); return n && n.trim() ? n.trim() : null; };

  const saveAdjust = () => {
    const payload = Object.keys(edit).map((no) => {
      const l = lines.find((x) => String(x.lineNo) === no);
      const g = (k) => val(l, k);
      return { lineNo: l.lineNo, type: g('type'), qty: num(g('qty')), needDate: g('needDate'), releaseDate: g('releaseDate'), supplierId: g('supplierId') || '', fromWarehouseId: g('fromWarehouseId') || '', toWarehouseId: g('toWarehouseId') || '', excluded: !!g('excluded'), note: g('note') || '' };
    });
    post('/adjust', { lines: payload }, 'Penyesuaian tersimpan.');
  };
  const recompute = async (excludedSO) => {
    setBusy(true);
    try {
      const body = {
        name: run.name, horizonDays: run.horizonDays, includeSalesOrders: run.includeSalesOrders, includeSafetyStock: run.includeSafetyStock, notes: run.notes || '', excludedSO,
        demands: (run.inputDemands || []).map((d) => ({ ...d })),
      };
      const d = await api.put(`/mrp/runs/${run.id}`, body);
      await onChanged(d, 'MRP dihitung ulang.');
    } catch (e) { onError(e.message); } finally { setBusy(false); }
  };
  const hasBuy = lines.some((l) => l.type === 'buy' && !l.excluded && l.qty > 0);
  const soDemands = (run.demands || []).filter((d) => d.source === 'sales_order');
  const toggleSO = (key) => setExcl(excl.includes(key) ? excl.filter((k) => k !== key) : [...excl, key]);

  return (
    <Modal title={`${run.runNumber} — ${run.name}`} onClose={onClose} width={1200}>
      <Grid>
        <KV label="Status"><PStatus status={run.status} /></KV>
        <KV label="Horizon">{fmtDate(run.horizonStart)} – {fmtDate(run.horizonEnd)}</KV>
        <KV label="Safety stock">{run.includeSafetyStock ? 'Dipertahankan' : 'Diabaikan'}</KV>
        <KV label="Sales Order">{run.includeSalesOrders ? 'Diambil' : 'Tidak diambil'}</KV>
        <KV label="Dibuat oleh">{run.createdByName}</KV>
      </Grid>
      {run.decisionNote && <p style={{ color: '#856404', margin: '4px 0' }}><b>Catatan keputusan:</b> {run.decisionNote}</p>}
      {(run.createdDocs || []).length > 0 && <p data-testid="mrp-created" style={{ margin: '4px 0' }}>Dokumen dibuat: <b>{run.createdDocs.join(', ')}</b></p>}
      {(run.convertWarnings || []).length > 0 && <ul style={{ color: '#856404', fontSize: '12px' }}>{run.convertWarnings.map((w, i) => <li key={i}>{w}</li>)}</ul>}
      {(run.warnings || []).length > 0 && <ul style={{ color: '#856404', fontSize: '12px', margin: '4px 0' }}>{run.warnings.map((w, i) => <li key={i}>⚠ {w}</li>)}</ul>}

      <TabBar tabs={[['lines', `Planned order (${lines.length})`], ['items', 'Kebutuhan per material'], ['demand', `Demand (${(run.demands || []).length})`]]} value={tab} onChange={setTab} />

      {tab === 'lines' && (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['#', 'Material', 'Tingkat', 'Jenis', 'Qty', 'Rilis', 'Dibutuhkan', 'Lead time', 'Keterangan', 'Hapus'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {lines.map((l) => {
                const ex = !!val(l, 'excluded');
                const t = val(l, 'type');
                return (
                  <tr key={l.lineNo} style={{ background: ex ? '#f2f2f2' : l.pastDue ? '#fffaf0' : undefined, opacity: ex ? 0.6 : 1 }} data-testid={`mrp-line-${l.lineNo}`}>
                    <td style={cell}>{l.lineNo}</td>
                    <td style={cell}><b>{l.name}</b><div style={{ fontSize: '11px', color: '#888' }}>{l.sku}{l.bomNumber ? ` · ${l.bomNumber} ${l.bomVersion}` : ''}</div></td>
                    <td style={cell}>{l.level}</td>
                    <td style={cell}>
                      {editable ? (
                        <>
                          <select value={t} onChange={(e) => setE(l, 'type', e.target.value)} style={{ padding: '4px' }} data-testid={`mrp-type-${l.lineNo}`}>{Object.entries(TYPE_LABEL).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
                          {t === 'transfer' && (
                            <div style={{ marginTop: '4px' }}>
                              <select value={val(l, 'fromWarehouseId') || ''} onChange={(e) => setE(l, 'fromWarehouseId', e.target.value)} style={{ padding: '3px' }}><option value="">dari…</option>{whs.data.filter((w) => w.active !== false).map((w) => <option key={w.id} value={w.id}>{w.code}</option>)}</select>
                              <select value={val(l, 'toWarehouseId') || ''} onChange={(e) => setE(l, 'toWarehouseId', e.target.value)} style={{ padding: '3px' }}><option value="">ke…</option>{whs.data.filter((w) => w.active !== false).map((w) => <option key={w.id} value={w.id}>{w.code}</option>)}</select>
                            </div>
                          )}
                        </>
                      ) : TYPE_LABEL[t]}
                    </td>
                    <td style={cell}>{editable ? <input type="number" min="0" value={val(l, 'qty')} onChange={(e) => setE(l, 'qty', e.target.value)} style={{ ...inputStyle, width: '80px' }} data-testid={`mrp-qty-${l.lineNo}`} /> : l.qty} {l.uom}</td>
                    <td style={cell}>{editable ? <input type="date" value={val(l, 'releaseDate')} onChange={(e) => setE(l, 'releaseDate', e.target.value)} style={inputStyle} /> : fmtDate(l.releaseDate)}{l.pastDue && <div style={{ fontSize: '11px', color: '#856404' }}>terlambat</div>}</td>
                    <td style={cell}>{editable ? <input type="date" value={val(l, 'needDate')} onChange={(e) => setE(l, 'needDate', e.target.value)} style={inputStyle} /> : fmtDate(l.needDate)}</td>
                    <td style={cell}>{l.leadTimeDays} hr</td>
                    <td style={cell}>{l.adjusted ? 'Disesuaikan' : 'Otomatis'}{l.note ? ` — ${l.note}` : ''}</td>
                    <td style={cell}>{editable ? <input type="checkbox" checked={ex} onChange={(e) => setE(l, 'excluded', e.target.checked)} data-testid={`mrp-excl-${l.lineNo}`} /> : ex ? 'ya' : ''}</td>
                  </tr>
                );
              })}
              {lines.length === 0 && <tr><td colSpan={10} style={{ ...cell, textAlign: 'center', color: '#155724' }}>✅ Tidak ada kekurangan — seluruh kebutuhan tercukupi stok & pesanan berjalan.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {tab === 'items' && (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr>{['Material', 'Tingkat', 'Jenis', 'Stok', 'Safety', 'Kebutuhan kotor', 'Pesanan berjalan', 'Kebutuhan bersih', 'Direncanakan', 'Lead time'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {(run.items || []).map((it) => (
                <React.Fragment key={it.productId}>
                  <tr><td style={cell}><b>{it.name}</b><div style={{ fontSize: '11px', color: '#888' }}>{it.sku}</div></td><td style={cell}>{it.level}</td><td style={cell}>{it.type === 'make' ? 'Produksi' : 'Beli'}</td><td style={cell}>{fmtQty(it.onHand)}</td><td style={cell}>{fmtQty(it.safetyStock)}</td><td style={cell}>{fmtQty(it.grossTotal)}</td><td style={cell}>{fmtQty(it.scheduledTotal)}</td><td style={{ ...cell, color: it.netRequirement > 0 ? '#a71d2a' : '#155724' }}>{fmtQty(it.netRequirement)}</td><td style={cell}>{fmtQty(it.plannedTotal)}</td><td style={cell}>{it.leadTimeDays} hr</td></tr>
                  <tr><td colSpan={10} style={{ ...cell, background: '#fafafa', fontSize: '12px' }}>
                    {(it.timeline || []).map((t) => <span key={t.date} style={{ display: 'inline-block', marginRight: '12px' }}>{fmtDate(t.date)}: −{fmtQty(t.gross)} +{fmtQty(t.receipts)}{t.planned > 0 ? ` ▶ plan ${t.planned}` : ''} = <b>{fmtQty(t.projected)}</b></span>)}
                  </td></tr>
                </React.Fragment>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {tab === 'demand' && (
        <div>
          <table style={tableStyle}>
            <thead><tr>{['Sumber', 'Referensi', 'Produk', 'Qty', 'Dibutuhkan', 'Keterangan', editable ? 'Keluarkan' : ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {(run.demands || []).map((d, i) => {
                const key = d.key;
                const out = key && excl.includes(key);
                return (
                  <tr key={i} style={{ opacity: out ? 0.5 : 1 }}>
                    <td style={cell}>{SRC_LABEL[d.source] || d.source}</td><td style={cell}>{d.refNumber || '-'}</td><td style={cell}>{d.productName}</td><td style={cell}>{fmtQty(d.qty)}</td><td style={cell}>{fmtDate(d.requiredDate)}</td><td style={cell}>{d.customer || d.note || ''}</td>
                    <td style={cell}>{editable && key ? <input type="checkbox" checked={!!out} onChange={() => toggleSO(key)} data-testid={`mrp-so-excl-${i}`} /> : ''}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {editable && (
            <div style={{ marginTop: '10px' }}>
              {soDemands.length > 0 && <button disabled={busy} onClick={() => recompute(excl)} style={btn('#17a2b8')} data-testid="mrp-recalc-so">Hitung ulang dengan pengecualian SO</button>}
              <button disabled={busy} onClick={() => setRecalc(true)} style={btn('#007bff')} data-testid="mrp-edit-input">Ubah masukan &amp; hitung ulang</button>
            </div>
          )}
        </div>
      )}

      <div style={{ margin: '14px 0' }}>
        {editable && <button disabled={busy || !dirty} onClick={saveAdjust} style={btn('#007bff')} data-testid="mrp-save-adjust">Simpan penyesuaian</button>}
        {editable && <button disabled={busy || dirty} onClick={() => post('/submit', {}, 'MRP diajukan untuk persetujuan.')} style={btn('#28a745')} data-testid="mrp-submit">Ajukan persetujuan</button>}
        {run.status === 'pending_approval' && canDecide && (
          <>
            <button disabled={busy} onClick={() => post('/approve', { note: window.prompt('Catatan persetujuan (opsional):') || '' }, 'MRP disetujui.')} style={btn('#28a745')} data-testid="mrp-approve">Setujui</button>
            <button disabled={busy} onClick={() => { const n = askNote('Alasan penolakan (wajib):'); if (n) post('/reject', { note: n }, 'MRP ditolak.'); }} style={btn('#dc3545')}>Tolak</button>
            <button disabled={busy} onClick={() => { const n = askNote('Bagian yang perlu direvisi (wajib):'); if (n) post('/revise', { note: n }, 'MRP dikembalikan untuk revisi.'); }} style={btn('#ffc107', '#333')}>Minta revisi</button>
          </>
        )}
        {run.status === 'pending_approval' && !canDecide && <span style={{ color: '#856404', fontSize: '13px' }}>Menunggu persetujuan Manager/Admin.</span>}
        {['draft', 'revision', 'pending_approval', 'approved'].includes(run.status) && (
          <button disabled={busy} onClick={() => { const n = askNote('Alasan pembatalan (wajib):'); if (n) post('/cancel', { note: n }, 'MRP dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>
        )}
        {['draft', 'revision', 'rejected', 'cancelled'].includes(run.status) && (
          <button disabled={busy} onClick={async () => { if (window.confirm('Hapus MRP run ini?')) { setBusy(true); try { await api.del(`/mrp/runs/${run.id}`); await onChanged(null, 'MRP run dihapus.'); } catch (e) { onError(e.message); } finally { setBusy(false); } } }} style={btn('#dc3545')}>Hapus</button>
        )}
      </div>

      {run.status === 'approved' && (
        <div style={{ background: '#f6fff6', padding: '12px', borderRadius: '6px', margin: '10px 0' }}>
          <b>Konversi menjadi dokumen operasional</b>
          <p style={{ fontSize: '12px', color: '#666', margin: '4px 0' }}>Beli → satu PR draft · Produksi → production order draft · Transfer → transfer draft.</p>
          {hasBuy && (
            <Grid>
              <FormField label="Cost center PR *" basis="30%"><select value={cv.costCenterId} onChange={(e) => setCv({ ...cv, costCenterId: e.target.value })} style={inputStyle} data-testid="mrp-cc"><option value="">— pilih —</option>{ccs.data.filter((c) => c.active !== false).map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>
              <FormField label="Kategori" basis="20%"><input value={cv.category} onChange={(e) => setCv({ ...cv, category: e.target.value })} style={inputStyle} /></FormField>
            </Grid>
          )}
          <button disabled={busy || (hasBuy && !cv.costCenterId)} onClick={() => post('/convert', cv, 'Dokumen draft berhasil dibuat.')} style={btn('#17a2b8')} data-testid="mrp-convert">Buat dokumen draft</button>
        </div>
      )}
      <HistoryTable history={run.history} />
      {recalc && (
        <MrpForm
          run={run} products={products} onClose={() => setRecalc(false)} onError={onError}
          onSaved={async (doc) => { setRecalc(false); await onChanged(doc, 'MRP dihitung ulang.'); }}
        />
      )}
    </Modal>
  );
}
