import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle, todayISO, normRole, myUid,
} from '../procurement/procShared';

const unitOf = (p) => {
  const cf = p?.customFields || {};
  const k = Object.keys(cf).find((x) => ['uom', 'satuan', 'unit'].includes(x.trim().toLowerCase()));
  return k ? String(cf[k]).trim() : '';
};
const APPROVER = ['manager', 'admin', 'super_admin'];
const num = (v) => (v === '' || v === null || v === undefined ? 0 : Number(v));
const fmtQty = (v) => Number(v || 0).toLocaleString('id-ID', { maximumFractionDigits: 4 });

export default function BomModule({ role }) {
  const [tab, setTab] = useState('list');
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🧩 Bill of Materials (BOM)</h2>
      <p style={{ color: '#666' }}>
        Definisi komponen, kuantitas, satuan, dan tingkat struktur produk. BOM ditinjau lalu disetujui, diberi versi &amp; tanggal berlaku; production order memakai BOM yang berlaku.
        Perubahan BOM yang sudah disetujui dilakukan lewat versi baru (kontrol perubahan).
      </p>
      <TabBar tabs={[['list', 'Daftar BOM'], ['where', 'Where-used (pemakaian material)']]} value={tab} onChange={setTab} />
      {tab === 'list' && <BomList role={normRole(role)} />}
      {tab === 'where' && <WhereUsed />}
    </div>
  );
}

function BomList({ role }) {
  const boms = useData('/boms');
  const products = useData('/products');
  const [msg, setMsg] = useState(null);
  const [detail, setDetail] = useState(null);
  const [form, setForm] = useState(null); // { bom? }
  const [q, setQ] = useState('');
  const [statusF, setStatusF] = useState('');

  const shown = boms.data.filter((b) => {
    const text = `${b.bomNumber} ${b.productName} ${b.productSku}`.toLowerCase();
    return (!q || text.includes(q.toLowerCase())) && (!statusF || b.state === statusF);
  });
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const changed = async (doc, text) => {
    await boms.reload();
    setDetail(doc ? { ...doc, state: doc.state || doc.status } : null);
    if (doc) { try { setDetail(await api.get(`/boms/${doc.id}`)); } catch { /* biarkan */ } }
    if (text) ok(text);
  };

  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {boms.error && <Notice msg={{ type: 'err', text: boms.error }} onClose={() => {}} />}
      <div style={{ display: 'flex', gap: '8px', marginBottom: '10px', flexWrap: 'wrap' }}>
        <input placeholder="Cari nomor / produk…" value={q} onChange={(e) => setQ(e.target.value)} style={{ ...inputStyle, width: '260px' }} data-testid="bom-search" />
        <select value={statusF} onChange={(e) => setStatusF(e.target.value)} style={{ padding: '6px' }} data-testid="bom-filter">
          <option value="">Semua status</option>
          {['draft', 'pending_approval', 'revision', 'rejected', 'active', 'scheduled', 'expired', 'superseded', 'obsolete'].map((s) => <option key={s} value={s}>{s}</option>)}
        </select>
        <button onClick={() => setForm({})} style={btn('#28a745')} data-testid="bom-new">+ BOM baru</button>
      </div>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['No. BOM', 'Produk', 'Versi', 'Jumlah dasar', 'Berlaku', 'Komponen', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {shown.map((b) => (
              <tr key={b.id} data-testid={`bom-row-${b.bomNumber}`}>
                <td style={cell}><b>{b.bomNumber}</b></td>
                <td style={cell}>{b.productName}<div style={{ fontSize: '11px', color: '#888' }}>{b.productSku}</div></td>
                <td style={cell}>{b.versionLabel}</td>
                <td style={cell}>{fmtQty(b.baseQty)} {b.uom}</td>
                <td style={cell}>{fmtDate(b.effectiveFrom)} – {b.effectiveTo ? fmtDate(b.effectiveTo) : 'seterusnya'}</td>
                <td style={cell}>{b.itemCount}</td>
                <td style={cell}><PStatus status={b.state} /></td>
                <td style={cell}><button onClick={() => setDetail(b)} style={btn('#17a2b8')} data-testid={`bom-open-${b.bomNumber}`}>Rincian</button></td>
              </tr>
            ))}
            {shown.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada BOM.</td></tr>}
          </tbody>
        </table>
      </div>
      {detail && (
        <BomDetail
          b={detail} role={role} all={boms.data}
          onClose={() => setDetail(null)} onChanged={changed} onError={err}
          onEdit={() => { setForm({ bom: detail }); setDetail(null); }}
        />
      )}
      {form && (
        <BomForm
          bom={form.bom} products={products.data} onClose={() => setForm(null)} onError={err}
          onSaved={async (doc) => { setForm(null); await boms.reload(); setDetail(doc); ok(`BOM ${doc.bomNumber} (${doc.versionLabel}) tersimpan sebagai draft.`); }}
        />
      )}
    </div>
  );
}

function BomDetail({ b, role, all, onClose, onChanged, onError, onEdit }) {
  const [busy, setBusy] = useState(false);
  const [qty, setQty] = useState(b.baseQty || 1);
  const [date, setDate] = useState(todayISO());
  const [ex, setEx] = useState(null);
  const run = async (fn, text) => { setBusy(true); try { const d = await fn(); await onChanged(d, text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (path, body, text) => run(() => api.post(`/boms/${b.id}${path}`, body), text);
  const askNote = (label) => { const n = window.prompt(label); return n && n.trim() ? n.trim() : null; };

  const sameProduct = all.filter((x) => x.productId === b.productId).sort((x, y) => y.version - x.version);
  const openOne = sameProduct.find((x) => ['draft', 'pending_approval', 'revision'].includes(x.status));
  const latestFinal = sameProduct.find((x) => ['approved', 'superseded'].includes(x.status));
  const canDecide = APPROVER.includes(role) && (b.createdBy !== myUid() || role === 'super_admin');
  const editable = ['draft', 'revision'].includes(b.status);

  const explode = async () => {
    try { setEx(await api.get(`/boms/${b.id}/explode?qty=${num(qty)}&date=${date}`)); } catch (e) { onError(e.message); }
  };

  return (
    <Modal title={`${b.bomNumber} — ${b.productName} (${b.versionLabel})`} onClose={onClose} width={1040}>
      <Grid>
        <KV label="Status"><PStatus status={b.state || b.status} /></KV>
        <KV label="Jumlah dasar produksi">{fmtQty(b.baseQty)} {b.uom}</KV>
        <KV label="Berlaku">{fmtDate(b.effectiveFrom)} – {b.effectiveTo ? fmtDate(b.effectiveTo) : 'seterusnya'}</KV>
        <KV label="Dibuat oleh">{b.createdByName}</KV>
        <KV label="Disetujui oleh">{b.approvedByName}</KV>
      </Grid>
      {b.description && <p style={{ margin: '4px 0' }}><b>Deskripsi:</b> {b.description}</p>}
      {b.changeReason && <p style={{ margin: '4px 0' }}><b>Alasan perubahan:</b> {b.changeReason}</p>}
      {b.decisionNote && <p style={{ margin: '4px 0', color: '#856404' }}><b>Catatan keputusan:</b> {b.decisionNote}</p>}

      <h4 style={{ marginBottom: '6px' }}>Struktur komponen</h4>
      <table style={tableStyle}>
        <thead><tr>{['Baris', 'Komponen', 'Qty', 'Satuan', 'Scrap %', 'Catatan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {(b.items || []).map((it) => (
            <tr key={it.lineNo}>
              <td style={cell}>{it.lineNo}{it.parentLine ? ` ↳${it.parentLine}` : ''}</td>
              <td style={{ ...cell, paddingLeft: `${8 + (it.level - 1) * 18}px` }}>{it.level > 1 ? '↳ ' : ''}<b>{it.name}</b> <span style={{ color: '#888', fontSize: '11px' }}>{it.sku}</span></td>
              <td style={{ ...cell, textAlign: 'right' }}>{fmtQty(it.qty)}</td><td style={cell}>{it.uom}</td><td style={{ ...cell, textAlign: 'right' }}>{it.scrapPct || 0}</td><td style={cell}>{it.note || '-'}</td>
            </tr>
          ))}
        </tbody>
      </table>

      <div style={{ margin: '12px 0' }}>
        {editable && <button disabled={busy} onClick={onEdit} style={btn('#007bff')} data-testid="bom-edit">Ubah</button>}
        {editable && <button disabled={busy} onClick={() => post('/submit', {}, 'BOM diajukan untuk ditinjau.')} style={btn('#28a745')} data-testid="bom-submit">Ajukan persetujuan</button>}
        {b.status === 'pending_approval' && canDecide && (
          <>
            <button disabled={busy} onClick={() => post('/approve', { note: window.prompt('Catatan persetujuan (opsional):') || '' }, 'BOM disetujui dan berlaku sesuai tanggal efektif.')} style={btn('#28a745')} data-testid="bom-approve">Setujui</button>
            <button disabled={busy} onClick={() => { const n = askNote('Alasan penolakan (wajib):'); if (n) post('/reject', { note: n }, 'BOM ditolak.'); }} style={btn('#dc3545')} data-testid="bom-reject">Tolak</button>
            <button disabled={busy} onClick={() => { const n = askNote('Bagian yang perlu direvisi (wajib):'); if (n) post('/revise', { note: n }, 'BOM dikembalikan untuk revisi.'); }} style={btn('#ffc107', '#333')} data-testid="bom-revise">Minta revisi</button>
          </>
        )}
        {b.status === 'pending_approval' && !canDecide && <span style={{ color: '#856404', fontSize: '13px' }}>Menunggu persetujuan Manager/Admin (pembuat tidak dapat menyetujui sendiri).</span>}
        {['approved', 'superseded'].includes(b.status) && latestFinal?.id === b.id && !openOne && (
          <button disabled={busy} onClick={() => { const n = askNote('Alasan perubahan BOM (wajib):'); if (n) post('/new-version', { note: n }, 'Versi baru dibuat sebagai draft.'); }} style={btn('#17a2b8')} data-testid="bom-newver">Buat versi baru</button>
        )}
        {b.status === 'approved' && APPROVER.includes(role) && (
          <button disabled={busy} onClick={() => { const n = askNote('Alasan menyatakan obsolete (wajib):'); if (n) post('/obsolete', { note: n }, 'BOM dinyatakan obsolete.'); }} style={btn('#6c757d')} data-testid="bom-obsolete">Obsolete</button>
        )}
        {['draft', 'revision', 'rejected'].includes(b.status) && (
          <button disabled={busy} onClick={async () => { if (window.confirm('Hapus BOM ini?')) { setBusy(true); try { await api.del(`/boms/${b.id}`); await onChanged(null, 'BOM dihapus.'); } catch (e) { onError(e.message); } finally { setBusy(false); } } }} style={btn('#dc3545')}>Hapus</button>
        )}
      </div>

      <div style={{ background: '#f6fbff', padding: '12px', borderRadius: '6px', margin: '10px 0' }}>
        <b>Ledakan struktur &amp; kebutuhan material</b>
        <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', margin: '8px 0', flexWrap: 'wrap' }}>
          <FormField label={`Jumlah produksi (${b.uom})`} basis="20%"><input type="number" min="0" step="any" value={qty} onChange={(e) => setQty(e.target.value)} style={inputStyle} data-testid="ex-qty" /></FormField>
          <FormField label="Tanggal" basis="20%"><input type="date" value={date} onChange={(e) => setDate(e.target.value)} style={inputStyle} /></FormField>
          <button onClick={explode} style={btn('#17a2b8')} data-testid="ex-run">Hitung kebutuhan</button>
        </div>
        {ex && (
          <div data-testid="ex-result">
            {(ex.warnings || []).map((w, i) => <div key={i} style={{ color: '#856404', fontSize: '12px' }}>⚠ {w}</div>)}
            <table style={tableStyle}>
              <thead><tr>{['Tingkat', 'Komponen', 'Jenis', 'Kebutuhan', 'Satuan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>{(ex.rows || []).map((r, i) => (
                <tr key={i}><td style={cell}>{r.level}</td><td style={{ ...cell, paddingLeft: `${8 + (r.level - 1) * 18}px` }}>{r.name}{r.bomNumber ? <span style={{ fontSize: '11px', color: '#888' }}> ({r.bomNumber} {r.bomVersion})</span> : null}</td>
                  <td style={cell}>{r.kind === 'subassembly' ? 'Sub-rakitan' : 'Material'}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtQty(r.required)}</td><td style={cell}>{r.uom}</td></tr>
              ))}</tbody>
            </table>
            <h5 style={{ margin: '10px 0 4px' }}>Total kebutuhan material baku vs stok</h5>
            <table style={tableStyle}>
              <thead><tr>{['Material', 'Kebutuhan', 'Stok', 'Kekurangan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>{(ex.materials || []).map((m) => (
                <tr key={m.productId} style={{ background: m.shortage > 0 ? '#fdf1f2' : undefined }}><td style={cell}>{m.name}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtQty(m.required)} {m.uom}</td><td style={{ ...cell, textAlign: 'right' }}>{fmtQty(m.stock)}</td><td style={{ ...cell, textAlign: 'right', color: m.shortage > 0 ? '#a71d2a' : '#155724' }}>{m.shortage > 0 ? fmtQty(m.shortage) : 'cukup'}</td></tr>
              ))}</tbody>
            </table>
          </div>
        )}
      </div>

      <h4 style={{ marginBottom: '6px' }}>Riwayat versi produk ini</h4>
      <table style={tableStyle}>
        <thead><tr>{['No. BOM', 'Versi', 'Berlaku', 'Status', 'Alasan perubahan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>{sameProduct.map((v) => (
          <tr key={v.id} style={{ background: v.id === b.id ? '#fffbe6' : undefined }}><td style={cell}>{v.bomNumber}</td><td style={cell}>{v.versionLabel}</td><td style={cell}>{fmtDate(v.effectiveFrom)} – {v.effectiveTo ? fmtDate(v.effectiveTo) : 'seterusnya'}</td><td style={cell}><PStatus status={v.state} /></td><td style={cell}>{v.changeReason || '-'}</td></tr>
        ))}</tbody>
      </table>
      <HistoryTable history={b.history} />
    </Modal>
  );
}

function BomForm({ bom, products, onClose, onSaved, onError }) {
  const isEdit = !!bom?.id;
  const [f, setF] = useState({
    productId: bom?.productId || '', baseQty: bom?.baseQty ?? 1, uom: bom?.uom || '', effectiveFrom: bom?.effectiveFrom || todayISO(),
    description: bom?.description || '', changeReason: bom?.changeReason || '',
  });
  const [items, setItems] = useState(() => (bom?.items || []).map((i) => ({ lineNo: i.lineNo, parentLine: i.parentLine || 0, productId: i.productId, qty: i.qty, uom: i.uom, scrapPct: i.scrapPct || 0, note: i.note || '' })));
  const [saving, setSaving] = useState(false);
  const versioned = !!bom?.previousVersionId;

  const setItem = (lineNo, patch) => setItems(items.map((i) => (i.lineNo === lineNo ? { ...i, ...patch } : i)));
  const addItem = () => setItems([...items, { lineNo: items.reduce((m, i) => Math.max(m, i.lineNo), 0) + 1, parentLine: 0, productId: '', qty: 1, uom: '', scrapPct: 0, note: '' }]);
  const removeItem = (lineNo) => setItems(items.filter((i) => i.lineNo !== lineNo).map((i) => (i.parentLine === lineNo ? { ...i, parentLine: 0 } : i)));
  const pickProduct = (lineNo, pid) => {
    const p = products.find((x) => x.id === pid);
    const cur = items.find((i) => i.lineNo === lineNo);
    setItem(lineNo, { productId: pid, uom: unitOf(p) || cur?.uom || '' });
  };
  const pickFinished = (pid) => {
    const p = products.find((x) => x.id === pid);
    setF({ ...f, productId: pid, uom: unitOf(p) || f.uom });
  };
  const nameOf = (id) => products.find((p) => p.id === id)?.name || '(pilih material)';

  const save = async () => {
    setSaving(true);
    try {
      const body = {
        productId: f.productId, baseQty: num(f.baseQty), uom: f.uom.trim(), effectiveFrom: f.effectiveFrom, description: f.description, changeReason: f.changeReason,
        items: items.map((i) => ({ lineNo: i.lineNo, parentLine: Number(i.parentLine) || 0, productId: i.productId, qty: num(i.qty), uom: i.uom.trim(), scrapPct: num(i.scrapPct), note: i.note })),
      };
      const doc = isEdit ? await api.put(`/boms/${bom.id}`, body) : await api.post('/boms', body);
      await onSaved(doc);
    } catch (e) { onError(e.message); } finally { setSaving(false); }
  };

  return (
    <Modal title={isEdit ? `Ubah ${bom.bomNumber} (${bom.versionLabel})` : 'BOM baru'} onClose={onClose} width={1100}>
      <datalist id="bom-uoms">{['pcs', 'unit', 'set', 'kg', 'g', 'liter', 'ml', 'm', 'cm', 'box', 'roll', 'lembar'].map((u) => <option key={u} value={u} />)}</datalist>
      <Grid>
        <FormField label="Produk yang dibuat *" basis="34%">
          <select value={f.productId} disabled={isEdit} onChange={(e) => pickFinished(e.target.value)} style={inputStyle} data-testid="bf-product">
            <option value="">— pilih produk —</option>{products.map((p) => <option key={p.id} value={p.id}>{p.name}{p.sku ? ` (${p.sku})` : ''}</option>)}
          </select>
        </FormField>
        <FormField label="Jumlah dasar *" basis="14%"><input type="number" min="0" step="any" value={f.baseQty} onChange={(e) => setF({ ...f, baseQty: e.target.value })} style={inputStyle} data-testid="bf-base" /></FormField>
        <FormField label="Satuan *" basis="14%"><input list="bom-uoms" value={f.uom} onChange={(e) => setF({ ...f, uom: e.target.value })} style={inputStyle} data-testid="bf-uom" /></FormField>
        <FormField label="Berlaku mulai *" basis="18%"><input type="date" value={f.effectiveFrom} onChange={(e) => setF({ ...f, effectiveFrom: e.target.value })} style={inputStyle} data-testid="bf-from" /></FormField>
      </Grid>
      <Grid>
        <FormField label="Deskripsi" basis="48%"><input value={f.description} maxLength={300} onChange={(e) => setF({ ...f, description: e.target.value })} style={inputStyle} /></FormField>
        {versioned && <FormField label="Alasan perubahan" basis="48%"><input value={f.changeReason} maxLength={300} onChange={(e) => setF({ ...f, changeReason: e.target.value })} style={inputStyle} /></FormField>}
      </Grid>

      <h4 style={{ margin: '8px 0' }}>Komponen &amp; struktur</h4>
      <p style={{ fontSize: '12px', color: '#777', margin: '0 0 6px' }}>Kuantitas = per 1 unit induknya (induk langsung = per jumlah dasar). Pilih “Induk” untuk membentuk sub-rakitan (maks 5 tingkat).</p>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['#', 'Induk', 'Material / komponen', 'Qty', 'Satuan', 'Scrap %', 'Catatan', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {items.map((it) => (
              <tr key={it.lineNo} data-testid={`bf-row-${it.lineNo}`}>
                <td style={cell}>{it.lineNo}</td>
                <td style={cell}>
                  <select value={it.parentLine} onChange={(e) => setItem(it.lineNo, { parentLine: Number(e.target.value) })} style={{ padding: '5px', maxWidth: '170px' }} data-testid={`bf-parent-${it.lineNo}`}>
                    <option value={0}>(produk jadi)</option>
                    {items.filter((x) => x.lineNo !== it.lineNo).map((x) => <option key={x.lineNo} value={x.lineNo}>#{x.lineNo} {nameOf(x.productId)}</option>)}
                  </select>
                </td>
                <td style={cell}>
                  <select value={it.productId} onChange={(e) => pickProduct(it.lineNo, e.target.value)} style={{ padding: '5px', minWidth: '200px' }} data-testid={`bf-mat-${it.lineNo}`}>
                    <option value="">— pilih —</option>{products.filter((p) => p.id !== f.productId).map((p) => <option key={p.id} value={p.id}>{p.name}{p.sku ? ` (${p.sku})` : ''}</option>)}
                  </select>
                </td>
                <td style={cell}><input type="number" min="0" step="any" value={it.qty} onChange={(e) => setItem(it.lineNo, { qty: e.target.value })} style={{ ...inputStyle, width: '90px' }} data-testid={`bf-qty-${it.lineNo}`} /></td>
                <td style={cell}><input list="bom-uoms" value={it.uom} onChange={(e) => setItem(it.lineNo, { uom: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`bf-iuom-${it.lineNo}`} /></td>
                <td style={cell}><input type="number" min="0" max="100" step="any" value={it.scrapPct} onChange={(e) => setItem(it.lineNo, { scrapPct: e.target.value })} style={{ ...inputStyle, width: '70px' }} /></td>
                <td style={cell}><input value={it.note} maxLength={200} onChange={(e) => setItem(it.lineNo, { note: e.target.value })} style={inputStyle} /></td>
                <td style={cell}><button onClick={() => removeItem(it.lineNo)} style={btn('#dc3545')}>×</button></td>
              </tr>
            ))}
            {items.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada komponen.</td></tr>}
          </tbody>
        </table>
      </div>
      <div style={{ marginTop: '10px' }}>
        <button onClick={addItem} style={btn('#17a2b8')} data-testid="bf-add">+ Komponen</button>
        <button disabled={saving} onClick={save} style={btn('#28a745')} data-testid="bf-save">{saving ? 'Menyimpan…' : 'Simpan draft'}</button>
      </div>
    </Modal>
  );
}

function WhereUsed() {
  const products = useData('/products');
  const [pid, setPid] = useState('');
  const [rows, setRows] = useState(null);
  const [msg, setMsg] = useState(null);
  const run = async () => {
    try { setRows(await api.get(`/boms/where-used?productId=${pid}`)); } catch (e) { setMsg({ type: 'err', text: e.message }); }
  };
  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <p style={{ color: '#666' }}>Cari BOM mana saja yang memakai suatu material — berguna untuk menilai dampak perubahan atau penggantian material.</p>
      <div style={{ display: 'flex', gap: '10px', marginBottom: '10px' }}>
        <select value={pid} onChange={(e) => { setPid(e.target.value); setRows(null); }} style={{ ...inputStyle, width: '320px' }} data-testid="wu-product">
          <option value="">— pilih material —</option>{products.data.map((p) => <option key={p.id} value={p.id}>{p.name}{p.sku ? ` (${p.sku})` : ''}</option>)}
        </select>
        <button disabled={!pid} onClick={run} style={btn('#17a2b8')} data-testid="wu-run">Cari</button>
      </div>
      {rows && (
        <table style={tableStyle}>
          <thead><tr>{['No. BOM', 'Produk jadi', 'Versi', 'Qty per unit', 'Status'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {rows.map((r) => <tr key={r.bomId}><td style={cell}>{r.bomNumber}</td><td style={cell}>{r.productName}</td><td style={cell}>{r.versionLabel}</td><td style={cell}>{fmtQty(r.qty)} {r.uom}</td><td style={cell}><PStatus status={r.state} /></td></tr>)}
            {rows.length === 0 && <tr><td colSpan={5} style={{ ...cell, textAlign: 'center', color: '#888' }}>Material ini belum dipakai di BOM mana pun.</td></tr>}
          </tbody>
        </table>
      )}
    </div>
  );
}
