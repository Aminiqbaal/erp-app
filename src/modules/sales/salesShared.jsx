import React, { useState, useEffect } from 'react';
import { api } from '../../api';
import { rupiah, btn, inputStyle, cell, headCell, tableStyle, num, todayISO } from '../procurement/procShared';

export { todayISO };

export const FLOW = { customer: 'Aktivasi customer', quotation: 'Quotation', so: 'Sales Order', sreturn: 'Retur', creditnote: 'Credit note' };

/** Baris kosong untuk editor item penjualan. price/discountPct kosong = ikuti price list / aturan diskon. */
export const blankSalesItem = () => ({ productId: '', qty: 1, price: '', discountPct: '', note: '' });

export const salesItemsPayload = (items) => items.map((it) => ({
  productId: it.productId,
  qty: Number(it.qty),
  ...(it.price === '' ? {} : { price: Number(it.price) }),
  ...(it.discountPct === '' ? {} : { discountPct: Number(it.discountPct) }),
  note: it.note || '',
}));

/** Memuat ulang baris dari dokumen tersimpan agar bisa diedit. */
export const salesItemsFromDoc = (items) => (items || []).map((it) => ({
  productId: it.productId, qty: it.qty,
  price: it.overridden ? it.basePrice : '',
  discountPct: Number(it.discountPct) > 0 ? it.discountPct : '',
  note: it.note || '',
}));

const validItems = (items) => items.length > 0 && items.every((it) => it.productId && Number.isInteger(Number(it.qty)) && Number(it.qty) > 0
  && (it.price === '' || Number(it.price) >= 0) && (it.discountPct === '' || (Number(it.discountPct) >= 0 && Number(it.discountPct) <= 100)));

/**
 * Editor item Quotation/SO dengan pratinjau harga dari server (price list + aturan diskon + kewenangan).
 * onPricing menerima hasil perhitungan terakhir ({items, subtotal, needsApproval, reasons, tier}) atau null.
 */
export function PricedItemsEditor({ customerId, date, items, onChange, products, disabled = false, onPricing }) {
  const [calc, setCalc] = useState(null);
  const [err, setErr] = useState('');
  const set = (i, patch) => onChange(items.map((it, idx) => (idx === i ? { ...it, ...patch } : it)));
  const key = JSON.stringify([customerId, date, salesItemsPayload(items)]);
  useEffect(() => {
    if (!customerId || !date || !validItems(items)) { setCalc(null); setErr(''); onPricing?.(null); return undefined; }
    const t = setTimeout(async () => {
      try {
        const r = await api.post('/sales/pricing/calculate', { customerId, date, items: salesItemsPayload(items) });
        setCalc(r); setErr(''); onPricing?.(r);
      } catch (e) { setCalc(null); setErr(e.message); onPricing?.(null); }
    }, 400);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key]);
  const L = calc?.items || [];
  return (
    <div>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead>
            <tr>
              <th style={headCell}>#</th><th style={headCell}>Produk</th><th style={headCell}>Qty</th><th style={headCell}>Harga price list</th>
              <th style={headCell}>Harga khusus</th><th style={headCell}>Diskon %</th><th style={headCell}>Harga bersih</th><th style={headCell}>Subtotal</th><th style={headCell} />
            </tr>
          </thead>
          <tbody>
            {items.map((it, i) => {
              const l = L[i];
              return (
                <tr key={i}>
                  <td style={cell}>{i + 1}</td>
                  <td style={{ ...cell, minWidth: '220px' }}>
                    <select disabled={disabled} value={it.productId} onChange={(e) => set(i, { productId: e.target.value })} style={inputStyle} data-testid={`sitem-product-${i}`}>
                      <option value="">— pilih produk —</option>
                      {products.map((p) => <option key={p.id} value={p.id}>{p.sku ? `${p.sku} — ` : ''}{p.name} (stok {p.stock ?? 0})</option>)}
                    </select>
                    {l && <div style={{ fontSize: '11px', color: '#777' }}>{l.priceSource}{l.ruleName ? ` · diskon aturan: ${l.ruleName}` : ''}</div>}
                  </td>
                  <td style={cell}><input disabled={disabled} type="number" min="1" step="1" value={it.qty} onChange={(e) => set(i, { qty: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`sitem-qty-${i}`} /></td>
                  <td style={{ ...cell, textAlign: 'right' }}>{l ? rupiah(l.listPrice) : '-'}</td>
                  <td style={cell}><input disabled={disabled} type="number" min="0" placeholder="ikuti list" value={it.price} onChange={(e) => set(i, { price: e.target.value })} style={{ ...inputStyle, width: '120px' }} data-testid={`sitem-price-${i}`} /></td>
                  <td style={cell}><input disabled={disabled} type="number" min="0" max="100" step="0.1" placeholder={l?.ruleName ? 'otomatis' : '0'} value={it.discountPct} onChange={(e) => set(i, { discountPct: e.target.value })} style={{ ...inputStyle, width: '90px' }} data-testid={`sitem-disc-${i}`} />{l && l.discountPct > 0 && it.discountPct === '' ? <div style={{ fontSize: '11px', color: '#777' }}>{l.discountPct}%</div> : null}</td>
                  <td style={{ ...cell, textAlign: 'right' }}>{l ? rupiah(l.price) : '-'}</td>
                  <td style={{ ...cell, textAlign: 'right' }}>{l ? rupiah(l.subtotal) : '-'}</td>
                  <td style={cell}>{!disabled && <button onClick={() => onChange(items.filter((_, idx) => idx !== i))} style={btn('#dc3545')}>Hapus</button>}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
        {!disabled && <button onClick={() => onChange([...items, blankSalesItem()])} style={{ ...btn('#17a2b8'), marginTop: '8px' }} data-testid="add-sitem">+ Tambah baris</button>}
      </div>
      {err && <div style={{ background: '#f8d7da', color: '#721c24', padding: '8px 12px', borderRadius: '4px', marginTop: '8px' }}>{err}</div>}
      {calc?.needsApproval && (
        <div data-testid="pricing-flags" style={{ border: '1px solid #ffc107', background: '#fff8e1', borderRadius: '6px', padding: '10px 14px', marginTop: '10px', fontSize: '13px' }}>
          <b>Harga/diskon melewati kewenangan — transaksi akan meminta approval{calc.tier === 'super_admin' ? ' Super Admin' : calc.tier === 'admin' ? ' Admin' : ' Manager'}:</b>
          <ul style={{ margin: '4px 0 0 18px', padding: 0 }}>{calc.reasons.map((r, i) => <li key={i}>{r}</li>)}</ul>
        </div>
      )}
    </div>
  );
}

export function Totals({ subtotal, taxPercent }) {
  const sub = Number(subtotal || 0);
  const tax = Math.round(sub * num(taxPercent)) / 100;
  return (
    <div style={{ textAlign: 'right', marginTop: '10px', fontSize: '14px' }}>
      <div>Subtotal: <b>{rupiah(sub)}</b></div>
      <div>Pajak ({num(taxPercent)}%): <b>{rupiah(tax)}</b></div>
      <div style={{ fontSize: '16px' }}>Total: <b>{rupiah(sub + tax)}</b></div>
    </div>
  );
}

/** Tabel item tersimpan (Quotation/SO) dengan harga price list, diskon, dan kolom tambahan. */
export function SalesItemsTable({ items, extra = [] }) {
  return (
    <div style={{ overflowX: 'auto' }}>
      <table style={tableStyle}>
        <thead>
          <tr>
            <th style={headCell}>#</th><th style={headCell}>Produk</th><th style={headCell}>Qty</th><th style={headCell}>Harga list</th><th style={headCell}>Diskon</th>
            <th style={headCell}>Harga bersih</th><th style={headCell}>Subtotal</th>{extra.map((e) => <th key={e.label} style={headCell}>{e.label}</th>)}
          </tr>
        </thead>
        <tbody>
          {(items || []).map((it, i) => (
            <tr key={i}>
              <td style={cell}>{i + 1}</td>
              <td style={cell}>{it.name}{it.sku ? <div style={{ fontSize: '11px', color: '#777' }}>{it.sku}</div> : null}</td>
              <td style={cell}>{it.qty}</td>
              <td style={{ ...cell, textAlign: 'right' }}>{it.listPrice !== undefined ? rupiah(it.listPrice) : '-'}</td>
              <td style={cell}>{Number(it.discountPct) > 0 ? `${it.discountPct}%` : '-'}{it.overridden ? ' · harga khusus' : ''}</td>
              <td style={{ ...cell, textAlign: 'right' }}>{rupiah(it.price)}</td>
              <td style={{ ...cell, textAlign: 'right' }}>{rupiah(it.subtotal)}</td>
              {extra.map((e) => <td key={e.label} style={cell}>{e.render(it)}</td>)}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** Filter + pencarian sederhana: status dan teks. */
export function FilterBar({ q, setQ, status, setStatus, statuses, placeholder = 'Cari nomor / nama…' }) {
  return (
    <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap', margin: '10px 0' }}>
      <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={placeholder} style={{ ...inputStyle, width: '260px' }} data-testid="filter-q" />
      <select value={status} onChange={(e) => setStatus(e.target.value)} style={{ ...inputStyle, width: '200px' }} data-testid="filter-status">
        <option value="">Semua status</option>
        {statuses.map(([k, v]) => <option key={k} value={k}>{v}</option>)}
      </select>
    </div>
  );
}

export const matches = (doc, q, fields) => !q || fields.some((f) => String(doc[f] || '').toLowerCase().includes(q.toLowerCase()));

/** Pesan kebijakan penjualan untuk ditampilkan (dibaca dari /sales/settings). */
export function useSalesSettings() {
  const [s, setS] = useState(null);
  useEffect(() => { api.get('/sales/settings').then(setS).catch(() => setS(null)); }, []);
  return s;
}
