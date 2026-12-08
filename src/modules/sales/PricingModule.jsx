import React, { useState, useEffect } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, Notice, Modal, FormField, Grid, btn, inputStyle, cell, headCell, tableStyle, rupiah, fmtDate, fmtTime, normRole,
} from '../procurement/procShared';

const SCOPE = { all: 'Semua pelanggan', customer: 'Customer tertentu', segment: 'Segmen', region: 'Wilayah' };
const blankList = () => ({ name: '', scope: 'all', customerId: '', segment: '', region: '', validFrom: '', validTo: '', active: true, notes: '', lines: [{ productId: '', price: '', minQty: 1 }] });
const blankRule = () => ({ name: '', customerId: '', segment: '', region: '', productId: '', productType: '', minQty: 0, minAmount: 0, discountPct: '', validFrom: '', validTo: '', active: true });
const AUDIT = { pricelist_create: 'Price list dibuat', pricelist_update: 'Price list diubah', pricelist_delete: 'Price list dihapus', discount_create: 'Aturan diskon dibuat', discount_update: 'Aturan diskon diubah', discount_delete: 'Aturan diskon dihapus', settings: 'Kebijakan diubah' };

// 4.3 Pricing & Discount Management
export default function PricingModule({ role }) {
  const r = normRole(role);
  const mgr = ['manager', 'admin', 'super_admin'].includes(r);
  const admin = ['admin', 'super_admin'].includes(r);
  const [tab, setTab] = useState('lists');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="pricing-module">
      <h2 style={{ marginTop: 0 }}>🏷️ Pricing & Discount Management</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Harga jual konsisten lewat price list, diskon lewat aturan komersial, dan batas kewenangan diskon. Semua perubahan tercatat di audit trail.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['lists', 'Price List'], ['rules', 'Aturan Diskon'], ['policy', 'Kewenangan & Margin'], ['audit', 'Audit Trail']]} value={tab} onChange={setTab} />
      {tab === 'lists' && <PriceLists mgr={mgr} ok={ok} bad={bad} />}
      {tab === 'rules' && <Rules mgr={mgr} ok={ok} bad={bad} />}
      {tab === 'policy' && <Policy admin={admin} ok={ok} bad={bad} />}
      {tab === 'audit' && <Audit />}
    </div>
  );
}

function ScopeFields({ f, set, customers }) {
  return (
    <>
      {f.scope === 'customer' && <FormField label="Customer *"><select value={f.customerId} onChange={(e) => set({ customerId: e.target.value })} style={inputStyle}><option value="">— pilih —</option>{customers.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>}
      {f.scope === 'segment' && <FormField label="Segmen *"><input value={f.segment} onChange={(e) => set({ segment: e.target.value })} style={inputStyle} /></FormField>}
      {f.scope === 'region' && <FormField label="Wilayah *"><input value={f.region} onChange={(e) => set({ region: e.target.value })} style={inputStyle} /></FormField>}
    </>
  );
}

function PriceLists({ mgr, ok, bad }) {
  const { data: lists, reload } = useData('/sales/price-lists');
  const { data: customers } = useData('/customers');
  const { data: products } = useData('/products');
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const setF = (p) => setForm({ ...form, ...p });
  const setLine = (i, p) => setF({ lines: form.lines.map((l, idx) => (idx === i ? { ...l, ...p } : l)) });
  const open = (x) => setForm(x ? { id: x.id, name: x.name, scope: x.scope, customerId: x.customerId || '', segment: x.segment || '', region: x.region || '', validFrom: x.validFrom || '', validTo: x.validTo || '', active: x.active !== false, notes: x.notes || '', lines: (x.lines || []).map((l) => ({ productId: l.productId, price: l.price, minQty: l.minQty })) } : blankList());
  const save = async () => {
    setBusy(true);
    const body = { ...form, lines: form.lines.map((l) => ({ productId: l.productId, price: Number(l.price), minQty: Number(l.minQty || 1) })) };
    try { if (form.id) await api.put(`/sales/price-lists/${form.id}`, body); else await api.post('/sales/price-lists', body); setForm(null); ok('Price list disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const del = async (x) => { if (!window.confirm(`Hapus price list ${x.name}?`)) return; try { await api.del(`/sales/price-lists/${x.id}`); ok('Price list dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  return (
    <div>
      {mgr && <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-pricelist">+ Price list baru</button>}
      <div style={{ overflowX: 'auto', marginTop: '10px' }}>
        <table style={tableStyle}>
          <thead><tr><th style={headCell}>Kode</th><th style={headCell}>Nama</th><th style={headCell}>Cakupan</th><th style={headCell}>Periode</th><th style={headCell}>Baris</th><th style={headCell}>Aktif</th><th style={headCell}>Aksi</th></tr></thead>
          <tbody>
            {lists.map((x) => (
              <tr key={x.id}>
                <td style={cell}>{x.code}</td><td style={cell}><b>{x.name}</b></td>
                <td style={cell}>{SCOPE[x.scope]}{x.scope === 'customer' ? `: ${x.customerName}` : x.scope === 'segment' ? `: ${x.segment}` : x.scope === 'region' ? `: ${x.region}` : ''}</td>
                <td style={cell}>{x.validFrom ? fmtDate(x.validFrom) : 'sejak awal'} – {x.validTo ? fmtDate(x.validTo) : 'tanpa batas'}</td>
                <td style={cell}>{(x.lines || []).length}</td><td style={cell}>{x.active === false ? 'Tidak' : 'Ya'}</td>
                <td style={cell}>{mgr && <><button onClick={() => open(x)} style={btn('#ffc107', '#000')}>Ubah</button><button onClick={() => del(x)} style={btn('#dc3545')}>Hapus</button></>}</td>
              </tr>
            ))}
            {lists.length === 0 && <tr><td style={cell} colSpan={7}>Belum ada price list — harga mengikuti harga master produk.</td></tr>}
          </tbody>
        </table>
      </div>
      {form && (
        <Modal title={form.id ? 'Ubah price list' : 'Price list baru'} onClose={() => setForm(null)}>
          <Grid>
            <FormField label="Nama *" basis="40%"><input value={form.name} onChange={(e) => setF({ name: e.target.value })} style={inputStyle} data-testid="pl-name" /></FormField>
            <FormField label="Cakupan"><select value={form.scope} onChange={(e) => setF({ scope: e.target.value })} style={inputStyle} data-testid="pl-scope">{Object.entries(SCOPE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <ScopeFields f={form} set={setF} customers={customers} />
            <FormField label="Berlaku dari"><input type="date" value={form.validFrom} onChange={(e) => setF({ validFrom: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Berlaku sampai"><input type="date" value={form.validTo} onChange={(e) => setF({ validTo: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Aktif"><label><input type="checkbox" checked={form.active} onChange={(e) => setF({ active: e.target.checked })} /> aktif</label></FormField>
          </Grid>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>Produk</th><th style={headCell}>Harga</th><th style={headCell}>Qty minimum</th><th style={headCell} /></tr></thead>
            <tbody>
              {form.lines.map((l, i) => (
                <tr key={i}>
                  <td style={cell}><select value={l.productId} onChange={(e) => setLine(i, { productId: e.target.value })} style={inputStyle} data-testid={`pl-product-${i}`}><option value="">— pilih —</option>{products.map((p) => <option key={p.id} value={p.id}>{p.sku ? `${p.sku} — ` : ''}{p.name} (master {rupiah(p.price)})</option>)}</select></td>
                  <td style={cell}><input type="number" min="0" value={l.price} onChange={(e) => setLine(i, { price: e.target.value })} style={{ ...inputStyle, width: '140px' }} data-testid={`pl-price-${i}`} /></td>
                  <td style={cell}><input type="number" min="1" step="1" value={l.minQty} onChange={(e) => setLine(i, { minQty: e.target.value })} style={{ ...inputStyle, width: '100px' }} /></td>
                  <td style={cell}><button onClick={() => setF({ lines: form.lines.filter((_, idx) => idx !== i) })} style={btn('#dc3545')}>Hapus</button></td>
                </tr>
              ))}
            </tbody>
          </table>
          <button onClick={() => setF({ lines: [...form.lines, { productId: '', price: '', minQty: 1 }] })} style={{ ...btn('#17a2b8'), marginTop: '8px' }}>+ Baris harga</button>
          <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setF({ notes: e.target.value })} style={inputStyle} /></FormField>
          <div style={{ marginTop: '12px' }}><button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-pricelist">Simpan</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
        </Modal>
      )}
    </div>
  );
}

function Rules({ mgr, ok, bad }) {
  const { data: rules, reload } = useData('/sales/discount-rules');
  const { data: customers } = useData('/customers');
  const { data: products } = useData('/products');
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const setF = (p) => setForm({ ...form, ...p });
  const open = (x) => setForm(x ? { id: x.id, name: x.name, customerId: x.customerId || '', segment: x.segment || '', region: x.region || '', productId: x.productId || '', productType: x.productType || '', minQty: x.minQty || 0, minAmount: x.minAmount || 0, discountPct: x.discountPct, validFrom: x.validFrom || '', validTo: x.validTo || '', active: x.active !== false } : blankRule());
  const save = async () => {
    setBusy(true);
    const body = { ...form, minQty: Number(form.minQty || 0), minAmount: Number(form.minAmount || 0), discountPct: Number(form.discountPct) };
    try { if (form.id) await api.put(`/sales/discount-rules/${form.id}`, body); else await api.post('/sales/discount-rules', body); setForm(null); ok('Aturan diskon disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const del = async (x) => { if (!window.confirm(`Hapus aturan ${x.name}?`)) return; try { await api.del(`/sales/discount-rules/${x.id}`); ok('Aturan dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  const cond = (x) => [x.customerName && `customer ${x.customerName}`, x.segment && `segmen ${x.segment}`, x.region && `wilayah ${x.region}`, x.productName && `produk ${x.productName}`, x.productType && `tipe ${x.productType}`, x.minQty > 0 && `qty ≥ ${x.minQty}`, x.minAmount > 0 && `nilai ≥ ${rupiah(x.minAmount)}`].filter(Boolean).join(' · ') || 'semua transaksi';
  return (
    <div>
      <p style={{ fontSize: '13px', color: '#666' }}>Diskon otomatis diterapkan pada SO/quotation bila syarat terpenuhi (diskon terbesar yang berlaku, tidak ditumpuk). Diskon manual di atas aturan dibatasi kewenangan.</p>
      {mgr && <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-rule">+ Aturan diskon</button>}
      <div style={{ overflowX: 'auto', marginTop: '10px' }}>
        <table style={tableStyle}>
          <thead><tr><th style={headCell}>Nama</th><th style={headCell}>Diskon</th><th style={headCell}>Syarat</th><th style={headCell}>Periode</th><th style={headCell}>Aktif</th><th style={headCell}>Aksi</th></tr></thead>
          <tbody>
            {rules.map((x) => (
              <tr key={x.id}><td style={cell}><b>{x.name}</b></td><td style={cell}>{x.discountPct}%</td><td style={cell}>{cond(x)}</td><td style={cell}>{x.validFrom ? fmtDate(x.validFrom) : 'sejak awal'} – {x.validTo ? fmtDate(x.validTo) : 'tanpa batas'}</td><td style={cell}>{x.active === false ? 'Tidak' : 'Ya'}</td>
                <td style={cell}>{mgr && <><button onClick={() => open(x)} style={btn('#ffc107', '#000')}>Ubah</button><button onClick={() => del(x)} style={btn('#dc3545')}>Hapus</button></>}</td></tr>
            ))}
            {rules.length === 0 && <tr><td style={cell} colSpan={6}>Belum ada aturan diskon.</td></tr>}
          </tbody>
        </table>
      </div>
      {form && (
        <Modal title={form.id ? 'Ubah aturan diskon' : 'Aturan diskon baru'} onClose={() => setForm(null)} width={760}>
          <Grid>
            <FormField label="Nama *" basis="45%"><input value={form.name} onChange={(e) => setF({ name: e.target.value })} style={inputStyle} data-testid="rule-name" /></FormField>
            <FormField label="Diskon (%) *"><input type="number" min="0" max="100" step="0.1" value={form.discountPct} onChange={(e) => setF({ discountPct: e.target.value })} style={inputStyle} data-testid="rule-pct" /></FormField>
            <FormField label="Customer"><select value={form.customerId} onChange={(e) => setF({ customerId: e.target.value })} style={inputStyle}><option value="">— semua —</option>{customers.map((c) => <option key={c.id} value={c.id}>{c.code} — {c.name}</option>)}</select></FormField>
            <FormField label="Segmen"><input value={form.segment} onChange={(e) => setF({ segment: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Wilayah"><input value={form.region} onChange={(e) => setF({ region: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Produk"><select value={form.productId} onChange={(e) => setF({ productId: e.target.value })} style={inputStyle}><option value="">— semua —</option>{products.map((p) => <option key={p.id} value={p.id}>{p.sku ? `${p.sku} — ` : ''}{p.name}</option>)}</select></FormField>
            <FormField label="Tipe produk"><input value={form.productType} onChange={(e) => setF({ productType: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Qty minimum"><input type="number" min="0" value={form.minQty} onChange={(e) => setF({ minQty: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Nilai minimum (Rp)"><input type="number" min="0" value={form.minAmount} onChange={(e) => setF({ minAmount: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Berlaku dari"><input type="date" value={form.validFrom} onChange={(e) => setF({ validFrom: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Berlaku sampai"><input type="date" value={form.validTo} onChange={(e) => setF({ validTo: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Aktif"><label><input type="checkbox" checked={form.active} onChange={(e) => setF({ active: e.target.checked })} /> aktif</label></FormField>
          </Grid>
          <div style={{ marginTop: '12px' }}><button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-rule">Simpan</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
        </Modal>
      )}
    </div>
  );
}

function Policy({ admin, ok, bad }) {
  const [f, setF] = useState(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => { api.get('/sales/settings').then(setF).catch((e) => bad(e.message)); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  if (!f) return <p>Memuat…</p>;
  const set = (p) => setF({ ...f, ...p });
  const n = (k) => (e) => set({ [k]: e.target.value === '' ? '' : Number(e.target.value) });
  const save = async () => { setBusy(true); try { setF(await api.put('/sales/settings', f)); ok('Kebijakan penjualan disimpan.'); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const dis = !admin;
  return (
    <div>
      {!admin && <p style={{ color: '#777' }}>Hanya Admin yang dapat mengubah kebijakan.</p>}
      <h4>Batas kewenangan diskon manual</h4>
      <Grid>
        <FormField label="Staff s.d. (%)"><input type="number" disabled={dis} value={f.discountLimitStaff} onChange={n('discountLimitStaff')} style={inputStyle} data-testid="lim-staff" /></FormField>
        <FormField label="Manager s.d. (%)"><input type="number" disabled={dis} value={f.discountLimitManager} onChange={n('discountLimitManager')} style={inputStyle} data-testid="lim-mgr" /></FormField>
        <FormField label="Admin s.d. (%) — di atasnya Super Admin"><input type="number" disabled={dis} value={f.discountLimitAdmin} onChange={n('discountLimitAdmin')} style={inputStyle} data-testid="lim-adm" /></FormField>
        <FormField label="Margin minimum (%) — 0 = tidak diperiksa"><input type="number" disabled={dis} value={f.minMarginPct} onChange={n('minMarginPct')} style={inputStyle} /></FormField>
      </Grid>
      <h4>Kebijakan transaksi</h4>
      <Grid>
        <FormField label="Batas kredit terlampaui"><select disabled={dis} value={f.creditMode} onChange={(e) => set({ creditMode: e.target.value })} style={inputStyle}><option value="block">Blokir</option><option value="warn">Peringatan saja</option><option value="exception">Perlu approval Admin</option></select></FormField>
        <FormField label="Stok tidak cukup"><select disabled={dis} value={f.stockMode} onChange={(e) => set({ stockMode: e.target.value })} style={inputStyle}><option value="block">Blokir</option><option value="warn">Peringatan saja</option><option value="off">Tidak diperiksa</option></select></FormField>
        <FormField label="Dasar penagihan"><select disabled={dis} value={f.billingBasis} onChange={(e) => set({ billingBasis: e.target.value })} style={inputStyle}><option value="delivery">Qty terkirim (DO)</option><option value="order">Qty pesanan (SO)</option></select></FormField>
        <FormField label="SO wajib approval mulai (Rp, 0 = hanya bila ada pelanggaran)"><input type="number" disabled={dis} value={f.soApprovalThreshold} onChange={n('soApprovalThreshold')} style={inputStyle} /></FormField>
        <FormField label="Masa berlaku quotation (hari)"><input type="number" disabled={dis} value={f.quotationValidDays} onChange={n('quotationValidDays')} style={inputStyle} /></FormField>
        <FormField label="Termin bawaan (hari)"><input type="number" disabled={dis} value={f.defaultTermDays} onChange={n('defaultTermDays')} style={inputStyle} /></FormField>
        <FormField label="Periode klaim retur (hari sejak kirim)"><input type="number" disabled={dis} value={f.returnWindowDays} onChange={n('returnWindowDays')} style={inputStyle} /></FormField>
        <FormField label="Credit note wajib approval mulai (Rp)"><input type="number" disabled={dis} value={f.creditNoteApprovalThreshold} onChange={n('creditNoteApprovalThreshold')} style={inputStyle} /></FormField>
        <FormField label="Customer baru"><label><input type="checkbox" disabled={dis} checked={f.customerApproval} onChange={(e) => set({ customerApproval: e.target.checked })} /> wajib approval sebelum aktif</label></FormField>
      </Grid>
      {admin && <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-policy">Simpan kebijakan</button>}
    </div>
  );
}

function Audit() {
  const { data, loading } = useData('/sales/price-audit');
  if (loading) return <p>Memuat…</p>;
  return (
    <div style={{ overflowX: 'auto' }}>
      <table style={tableStyle}>
        <thead><tr><th style={headCell}>Waktu</th><th style={headCell}>Oleh</th><th style={headCell}>Aksi</th><th style={headCell}>Objek</th><th style={headCell}>Rincian</th></tr></thead>
        <tbody>
          {data.map((a) => (
            <tr key={a.id}>
              <td style={cell}>{fmtTime(a.at)}</td><td style={cell}>{a.byName}</td><td style={cell}>{AUDIT[a.action] || a.action}</td><td style={cell}>{a.refNumber ? `${a.refNumber} — ` : ''}{a.note}</td>
              <td style={{ ...cell, fontSize: '12px' }}>{(a.detail?.changes || []).map((c, i) => <div key={i}>{c.product} (≥{c.minQty}): {c.old === null || c.old === undefined ? 'baru' : rupiah(c.old)} → {c.new === null || c.new === undefined ? 'dihapus' : rupiah(c.new)}</div>)}{a.detail?.oldPct !== undefined ? `${a.detail.oldPct}% → ${a.detail.newPct}%` : ''}</td>
            </tr>
          ))}
          {data.length === 0 && <tr><td style={cell} colSpan={5}>Belum ada catatan.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}
