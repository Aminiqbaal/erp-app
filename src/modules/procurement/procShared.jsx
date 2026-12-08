import React, { useState, useEffect, useCallback } from 'react';
import { api } from '../../api';
import { auth } from '../../firebase';
import { rupiah, fmtDate, btn, inputStyle, normRole } from '../../components/hrShared';

export { rupiah, fmtDate, btn, inputStyle, normRole };

/* ---------- status ---------- */
const Y = ['#fff3cd', '#856404'];
const G = ['#d4edda', '#155724'];
const R = ['#f8d7da', '#721c24'];
const B = ['#cce5ff', '#004085'];
const X = ['#e2e3e5', '#383d41'];
const C = ['#d1ecf1', '#0c5460'];
export const PST = {
  draft: ['Draft', ...Y], pending_approval: ['Menunggu approval', ...Y], approved: ['Disetujui', ...G],
  rejected: ['Ditolak', ...R], revision: ['Perlu revisi', ...R], cancelled: ['Dibatalkan', ...X],
  open: ['Terbuka', ...X], in_rfq: ['Dalam RFQ', ...C], ordered: ['Sudah di-PO', ...B],
  issued: ['Terbit', ...C], evaluating: ['Evaluasi', ...Y], awarded: ['Pemenang dipilih', ...G], po_created: ['PO dibuat', ...B],
  confirmed: ['Dikonfirmasi', ...G], partially_received: ['Diterima sebagian', ...Y], received: ['Diterima penuh', ...G],
  closed: ['Ditutup', ...X], posted: ['Diposting', ...G], active: ['Aktif', ...G], inactive: ['Nonaktif', ...X],
  blocked: ['Diblokir', ...R], in_review: ['Pemeriksaan dokumen', ...C], matched: ['Sesuai', ...G], mismatch: ['Tidak sesuai', ...R],
  unpaid: ['Belum dibayar', ...Y], partial: ['Dibayar sebagian', ...C], paid: ['Lunas', ...B], pending: ['Menunggu', ...Y],
  invited: ['Diundang', ...X], quoted: ['Sudah menawar', ...G], declined: ['Menolak', ...R], received_q: ['Diterima', ...G],
  good: ['Baik', ...G], damaged: ['Rusak', ...R], wrong_item: ['Salah barang', ...R], expired: ['Kedaluwarsa', ...R],
  requested: ['Diminta', ...X], planned: ['Direncanakan', ...Y], in_transit: ['Dalam perjalanan', ...C], delivered: ['Diterima', ...G],
  failed: ['Gagal', ...R], assigned: ['Ditugaskan', ...B], docs_issued: ['Dokumen terbit', ...C], in_execution: ['Dijalankan', ...C],
  completed: ['Selesai', ...G], published: ['Dipublikasi', ...B], maintenance: ['Perawatan', ...Y], available: ['Tersedia', ...G],
  in_progress: ['Berjalan', ...C], done: ['Selesai', ...G], critical: ['Kritis', ...R], high: ['Tinggi', ...R], medium: ['Sedang', ...Y], low: ['Rendah', ...X],
  scheduled: ['Terjadwal', ...X], counting: ['Sedang dihitung', ...C], counted: ['Selesai dihitung', ...Y], reviewed: ['Ditinjau', ...B],
  converted: ['Diteruskan', ...B], balanced: ['Seimbang', ...G], resolved: ['Diselesaikan', ...G], quarantine: ['Karantina', ...Y], recalled: ['Recall', ...R],
  in_stock: ['Di stok', ...G], scrapped: ['Dihapuskan', ...R], reorder: ['Perlu dipesan', ...Y], ok: ['Aman', ...G],
  superseded: ['Digantikan', ...X], released: ['Dirilis', ...B], awaiting_qc: ['Menunggu QC', ...Y], obsolete: ['Obsolete', ...X],
  express: ['Express', ...R], legacy: ['PO lama', ...X], urgent: ['Urgent', ...R], normal: ['Normal', ...X], '': ['PO lama', ...X],
  sent: ['Terkirim ke pelanggan', ...C], accepted: ['Disepakati pelanggan', ...G], in_delivery: ['Dalam pengiriman', ...C], picking: ['Picking', ...Y],
  packed: ['Dikemas', ...B], shipped: ['Dikirim', ...C], full: ['Penuh', ...G], none: ['Belum', ...X], sellable: ['Layak jual', ...G], reject: ['Ditolak', ...R],
};
export function PStatus({ status }) {
  const s = PST[status] || [status || '-', '#eee', '#333'];
  return (
    <span style={{ background: s[1], color: s[2], padding: '3px 9px', borderRadius: '10px', fontSize: '12px', fontWeight: 'bold', whiteSpace: 'nowrap' }}>
      {s[0]}
    </span>
  );
}

export const fmtTime = (s) => {
  if (!s) return '-';
  const d = new Date(s);
  return Number.isNaN(d.getTime()) ? '-' : d.toLocaleString('id-ID', { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' });
};

export const ACTION_LABEL = {
  create: 'Dibuat', update: 'Diubah', submit: 'Diajukan', approve: 'Disetujui', reject: 'Ditolak', revise: 'Diminta revisi',
  cancel: 'Dibatalkan', issue: 'Diterbitkan', close: 'Ditutup', receipt: 'Penerimaan barang', invoiced: 'Ditagih',
  supplier_confirmed: 'Dikonfirmasi supplier', supplier_rejected: 'Ditolak supplier', post: 'Diposting', register: 'Diregistrasi',
  payment: 'Pembayaran', evaluate: 'Dievaluasi', award: 'Pemenang ditetapkan', quotation: 'Penawaran dicatat', invite: 'Supplier diundang',
  create_po: 'PO dibuat', document_add: 'Dokumen ditambah', document_verify: 'Dokumen diverifikasi', document_unverify: 'Verifikasi dicabut',
  reverse: 'Posting dibatalkan', results: 'Hasil ukur dicatat', decision: 'Keputusan', capa_add: 'Tindakan korektif ditambahkan', capa_done: 'Tindakan korektif selesai', costing_post: 'Costing diposting', costing_reverse: 'Costing dibatalkan', recalc: 'Dihitung ulang', release: 'Dirilis', reschedule: 'Jadwal disusun ulang', issue_material: 'Material diambil', return: 'Material dikembalikan', output: 'Hasil produksi dilaporkan', qc_decision: 'Keputusan QC', close_order: 'Order ditutup', obsolete: 'Dinyatakan obsolete', document_delete: 'Dokumen dihapus', dispatch: 'Barang dikirim', receive: 'Barang diterima', resolve: 'Selisih diselesaikan', start: 'Dimulai', count: 'Hasil hitung disimpan', finish_count: 'Penghitungan selesai', review: 'Ditinjau', recount: 'Hitung ulang', convert: 'Diteruskan ke PR/transfer', lot_status: 'Status batch diubah', assign: 'Carrier/armada ditugaskan', issue_documents: 'Dokumen perjalanan terbit', depart: 'Berangkat', incident: 'Hambatan dicatat', actuals: 'Biaya aktual dicatat', reconcile: 'Rekonsiliasi', deliver: 'Diterima', fail: 'Gagal kirim', adjust: 'Penyesuaian forecast', publish: 'Dipublikasi', maintenance_start: 'Mulai perawatan', maintenance_done: 'Perawatan selesai', progress: 'Progres tindakan', lead_time: 'Lead time standar', status: 'Status diubah', send: 'Dikirim ke pelanggan', accept: 'Disepakati pelanggan', decline: 'Ditolak pelanggan', pick: 'Mulai picking', pack: 'Dikemas', ship: 'Barang dikirim', credit_note: 'Credit note diterapkan', complete: 'Selesai', complaint: 'Komplain dicatat', evaluation: 'Evaluasi berkala',
};

/* ---------- data ---------- */
export function useData(path, enabled = true) {
  const [data, setData] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const reload = useCallback(async () => {
    if (!enabled || !path) { setLoading(false); return; }
    try { setData(await api.get(path)); setError(''); } catch (e) { setError(e.message); } finally { setLoading(false); }
  }, [path, enabled]);
  useEffect(() => { reload(); }, [reload]);
  return { data, reload, loading, error };
}

export const hasMenu = (menus, ...ids) => !menus || ids.some((i) => menus.includes(i));
export const myUid = () => auth.currentUser?.uid || '';
export const num = (v) => (v === '' || v === null || v === undefined ? 0 : Number(v));
export const sumLines = (items, key = 'price') => items.reduce((a, it) => a + num(it.qty) * num(it[key]), 0);

/* ---------- UI kecil ---------- */
export function Notice({ msg, onClose }) {
  if (!msg) return null;
  const ok = msg.type === 'ok';
  return (
    <div style={{ background: ok ? '#d4edda' : '#f8d7da', color: ok ? '#155724' : '#721c24', padding: '8px 12px', borderRadius: '4px', margin: '8px 0', display: 'flex', justifyContent: 'space-between' }}>
      <span>{msg.text}</span>
      <button onClick={onClose} style={{ border: 'none', background: 'transparent', cursor: 'pointer', fontWeight: 'bold' }}>×</button>
    </div>
  );
}

export function Modal({ title, onClose, children, width = 960 }) {
  return (
    <div style={{ position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.45)', zIndex: 1000, display: 'flex', alignItems: 'flex-start', justifyContent: 'center', overflowY: 'auto', padding: '30px 12px' }}>
      <div style={{ background: '#fff', borderRadius: '8px', width: '100%', maxWidth: `${width}px`, padding: '18px 22px', boxShadow: '0 8px 30px rgba(0,0,0,0.3)' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '10px' }}>
          <h3 style={{ margin: 0 }}>{title}</h3>
          <button onClick={onClose} style={{ ...btn('#6c757d'), marginRight: 0 }}>Tutup</button>
        </div>
        {children}
      </div>
    </div>
  );
}

export const cell = { border: '1px solid #ddd', padding: '6px 8px', fontSize: '13px', verticalAlign: 'top' };
export const headCell = { ...cell, background: '#eee', textAlign: 'left' };
export const tableStyle = { width: '100%', borderCollapse: 'collapse', background: '#fff' };

export function KV({ label, children }) {
  return (
    <div style={{ minWidth: '170px', flex: '1 1 200px', marginBottom: '8px' }}>
      <div style={{ fontSize: '12px', color: '#777' }}>{label}</div>
      <div style={{ fontSize: '14px' }}>{children || '-'}</div>
    </div>
  );
}

export function Grid({ children }) {
  return <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px', marginBottom: '10px' }}>{children}</div>;
}

export function FormField({ label, children, basis = '31%' }) {
  return (
    <div style={{ flexBasis: basis, flexGrow: 1, minWidth: '160px' }}>
      <label style={{ display: 'block', marginBottom: '4px', fontSize: '13px' }}><b>{label}</b></label>
      {children}
    </div>
  );
}

/* ---------- editor item ---------- */
export const blankItem = () => ({ productId: '', name: '', itemType: 'goods', uom: '', qty: 1, price: '', specification: '' });

export function ItemsEditor({ items, onChange, products, withPrice = true, priceLabel = 'Harga', disabled = false }) {
  const set = (i, patch) => onChange(items.map((it, idx) => (idx === i ? { ...it, ...patch } : it)));
  const pick = (i, pid) => {
    if (!pid) { set(i, { productId: '', name: '', itemType: 'goods' }); return; }
    const p = products.find((x) => x.id === pid);
    set(i, { productId: pid, name: p?.name || '', itemType: 'goods', price: p ? p.price : '', stock: p?.stock });
  };
  return (
    <div style={{ overflowX: 'auto' }}>
      <table style={tableStyle}>
        <thead>
          <tr>
            <th style={headCell}>#</th><th style={headCell}>Barang / Jasa</th><th style={headCell}>Jenis</th><th style={headCell}>Satuan</th>
            <th style={headCell}>Qty</th>{withPrice && <th style={headCell}>{priceLabel}</th>}
            <th style={headCell}>Spesifikasi</th>{withPrice && <th style={headCell}>Subtotal</th>}<th style={headCell} />
          </tr>
        </thead>
        <tbody>
          {items.map((it, i) => (
            <tr key={i}>
              <td style={cell}>{i + 1}</td>
              <td style={{ ...cell, minWidth: '220px' }}>
                <select disabled={disabled} value={it.productId} onChange={(e) => pick(i, e.target.value)} style={inputStyle} data-testid={`item-product-${i}`}>
                  <option value="">— Non-katalog (jasa / barang lain) —</option>
                  {products.map((p) => <option key={p.id} value={p.id}>{p.sku ? `${p.sku} — ` : ''}{p.name}</option>)}
                </select>
                {!it.productId && (
                  <input disabled={disabled} placeholder="Nama barang/jasa" value={it.name} onChange={(e) => set(i, { name: e.target.value })} style={{ ...inputStyle, marginTop: '4px' }} data-testid={`item-name-${i}`} />
                )}
                {it.productId && it.stock !== undefined && <div style={{ fontSize: '11px', color: '#777' }}>Stok saat ini: {it.stock}</div>}
              </td>
              <td style={cell}>
                {it.productId ? 'Barang' : (
                  <select disabled={disabled} value={it.itemType} onChange={(e) => set(i, { itemType: e.target.value })} style={inputStyle}>
                    <option value="goods">Barang</option><option value="service">Jasa</option>
                  </select>
                )}
              </td>
              <td style={cell}><input disabled={disabled} value={it.uom} onChange={(e) => set(i, { uom: e.target.value })} style={{ ...inputStyle, width: '70px' }} /></td>
              <td style={cell}><input disabled={disabled} type="number" min="1" step="1" value={it.qty} onChange={(e) => set(i, { qty: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`item-qty-${i}`} /></td>
              {withPrice && <td style={cell}><input disabled={disabled} type="number" min="0" value={it.price} onChange={(e) => set(i, { price: e.target.value })} style={{ ...inputStyle, width: '120px' }} data-testid={`item-price-${i}`} /></td>}
              <td style={cell}><input disabled={disabled} value={it.specification} onChange={(e) => set(i, { specification: e.target.value })} style={{ ...inputStyle, minWidth: '140px' }} /></td>
              {withPrice && <td style={{ ...cell, textAlign: 'right' }}>{rupiah(num(it.qty) * num(it.price))}</td>}
              <td style={cell}>{!disabled && <button onClick={() => onChange(items.filter((_, idx) => idx !== i))} style={btn('#dc3545')}>Hapus</button>}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {!disabled && <button onClick={() => onChange([...items, blankItem()])} style={{ ...btn('#17a2b8'), marginTop: '8px' }} data-testid="add-item">+ Tambah baris</button>}
    </div>
  );
}

export function itemsPayload(items, priceKey = 'price') {
  return items.map((it) => ({
    productId: it.productId, name: it.name, itemType: it.productId ? 'goods' : it.itemType, uom: it.uom,
    qty: Number(it.qty), specification: it.specification,
    ...(priceKey ? { [priceKey]: it.price === '' || it.price === undefined ? undefined : Number(it.price) } : {}),
  }));
}

export function ReadItems({ items, priceKey = 'price', extra }) {
  return (
    <div style={{ overflowX: 'auto' }}>
      <table style={tableStyle}>
        <thead>
          <tr>
            <th style={headCell}>#</th><th style={headCell}>Barang / Jasa</th><th style={headCell}>Satuan</th><th style={headCell}>Qty</th>
            {priceKey && <th style={headCell}>Harga</th>}{priceKey && <th style={headCell}>Subtotal</th>}
            {extra && extra.map((e) => <th key={e.label} style={headCell}>{e.label}</th>)}<th style={headCell}>Spesifikasi</th>
          </tr>
        </thead>
        <tbody>
          {(items || []).map((it, i) => (
            <tr key={i}>
              <td style={cell}>{i + 1}</td>
              <td style={cell}>{it.name}{it.sku ? <div style={{ fontSize: '11px', color: '#777' }}>{it.sku}</div> : null}{it.itemType === 'service' ? ' (jasa)' : ''}</td>
              <td style={cell}>{it.uom || '-'}</td><td style={cell}>{it.qty}</td>
              {priceKey && <td style={{ ...cell, textAlign: 'right' }}>{rupiah(it[priceKey])}</td>}
              {priceKey && <td style={{ ...cell, textAlign: 'right' }}>{rupiah(it.subtotal)}</td>}
              {extra && extra.map((e) => <td key={e.label} style={cell}>{e.render(it)}</td>)}
              <td style={cell}>{it.specification || '-'}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/* ---------- cek anggaran ---------- */
export function BudgetBox({ costCenterId, year, amount, excludePr, excludePo, onResult }) {
  const [info, setInfo] = useState(null);
  useEffect(() => {
    if (!costCenterId || !year) { setInfo(null); onResult?.(null); return undefined; }
    const t = setTimeout(async () => {
      try {
        const q = new URLSearchParams({ costCenterId, year: String(year), amount: String(num(amount)) });
        if (excludePr) q.set('excludePr', excludePr);
        if (excludePo) q.set('excludePo', excludePo);
        const r = await api.get(`/procurement/budget-check?${q.toString()}`);
        setInfo(r); onResult?.(r);
      } catch { setInfo(null); onResult?.(null); }
    }, 400);
    return () => clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [costCenterId, year, amount, excludePr, excludePo]);
  if (!info) return null;
  const policy = { block: 'diblokir', warn: 'peringatan saja', exception: 'perlu pengecualian + approval Admin' }[info.mode] || info.mode;
  return (
    <div data-testid="budget-box" style={{ border: `1px solid ${info.enough ? '#28a745' : '#dc3545'}`, background: info.enough ? '#f1fbf3' : '#fdf1f2', borderRadius: '6px', padding: '10px 14px', margin: '10px 0', fontSize: '13px' }}>
      <b>Kontrol anggaran {info.year}</b> — {info.defined ? '' : 'anggaran belum ditetapkan · '}
      Anggaran {rupiah(info.budget)} · Komitmen PR {rupiah(info.prCommitted)} · Komitmen PO {rupiah(info.poCommitted)} · Realisasi {rupiah(info.actual)} ·{' '}
      <b>Tersedia {rupiah(info.available)}</b> · Dibutuhkan {rupiah(info.required)}
      {!info.enough && <div style={{ color: '#a71d2a', marginTop: '4px' }}>Anggaran tidak mencukupi — kebijakan: {policy}.</div>}
    </div>
  );
}

/* ---------- approval ---------- */
export function canDecideClient(doc, role) {
  const uid = myUid();
  const steps = doc.approval?.steps || [];
  const step = steps[doc.approval?.current || 0];
  if (doc.status !== 'pending_approval' || !step) return false;
  if (doc.createdBy === uid && role !== 'super_admin') return false;
  if (role === 'super_admin') return true;
  if (step.approver === 'manager') return role === 'manager';
  if (step.approver === 'admin') return role === 'admin';
  if (step.approver === 'budget_owner') return step.ownerUid ? uid === step.ownerUid : role === 'manager';
  return false;
}

export function ApprovalPanel({ type, doc, role, onDone, onError }) {
  const [busy, setBusy] = useState(false);
  const [hist, setHist] = useState(false);
  const steps = doc.approval?.steps || [];
  const cur = doc.approval?.current || 0;
  const can = canDecideClient(doc, normRole(role));
  const decide = async (action) => {
    const note = window.prompt(action === 'approve' ? 'Catatan persetujuan (opsional):' : 'Alasan (wajib):', '');
    if (note === null) return;
    if (action !== 'approve' && !note.trim()) { onError?.('Alasan wajib diisi'); return; }
    setBusy(true);
    try { await api.post(`/procurement/approvals/${type}/${doc.id}/${action}`, { note }); await onDone?.(`Dokumen berhasil diproses (${action}).`); } catch (e) { onError?.(e.message); } finally { setBusy(false); }
  };
  if (!steps.length && !(doc.history || []).length) return null;
  const icon = { approved: '✅', rejected: '❌', revision: '↩️', pending: '⏳' };
  return (
    <div style={{ border: '1px solid #ddd', borderRadius: '6px', padding: '10px 14px', margin: '12px 0', background: '#fafafa' }}>
      <b>Approval</b>{doc.approval?.rule ? <span style={{ color: '#777', fontSize: '12px' }}> — aturan: {doc.approval.rule}</span> : null}
      <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '8px 0' }}>
        {steps.map((s, i) => (
          <div key={i} style={{ border: '1px solid #ccc', borderRadius: '5px', padding: '6px 10px', background: doc.status === 'pending_approval' && i === cur ? '#fff8e1' : '#fff', fontSize: '13px' }}>
            {icon[s.status] || '⏳'} <b>{i + 1}. {s.label}</b>
            {s.decidedByName ? <div style={{ fontSize: '11px', color: '#555' }}>{s.decidedByName} · {fmtTime(s.decidedAt)}</div> : null}
            {s.note ? <div style={{ fontSize: '11px', color: '#555' }}>“{s.note}”</div> : null}
          </div>
        ))}
      </div>
      {can && (
        <div>
          <button disabled={busy} onClick={() => decide('approve')} style={btn('#28a745')} data-testid="approve-btn">Setujui</button>
          <button disabled={busy} onClick={() => decide('revise')} style={btn('#ffc107', '#000')} data-testid="revise-btn">Minta revisi</button>
          <button disabled={busy} onClick={() => decide('reject')} style={btn('#dc3545')} data-testid="reject-btn">Tolak</button>
        </div>
      )}
      {doc.status === 'pending_approval' && !can && <div style={{ fontSize: '12px', color: '#777' }}>Menunggu keputusan {steps[cur]?.label || 'approver'}.</div>}
      <button onClick={() => setHist(!hist)} style={{ ...btn('#6c757d'), marginTop: '8px' }}>{hist ? 'Sembunyikan' : 'Lihat'} histori keputusan</button>
      {hist && (
        <table style={{ ...tableStyle, marginTop: '6px' }}>
          <thead><tr><th style={headCell}>Waktu</th><th style={headCell}>Oleh</th><th style={headCell}>Aksi</th><th style={headCell}>Status</th><th style={headCell}>Catatan</th></tr></thead>
          <tbody>
            {[...(doc.history || [])].reverse().map((h, i) => (
              <tr key={i}>
                <td style={cell}>{fmtTime(h.at)}</td><td style={cell}>{h.byName || h.byEmail}</td>
                <td style={cell}>{ACTION_LABEL[h.action] || h.action}{h.step ? ` (${h.step})` : ''}</td>
                <td style={cell}>{h.from || '-'} → {h.to || '-'}</td><td style={cell}>{h.note || '-'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

export function HistoryTable({ history }) {
  const [open, setOpen] = useState(false);
  if (!history?.length) return null;
  return (
    <div style={{ margin: '10px 0' }}>
      <button onClick={() => setOpen(!open)} style={btn('#6c757d')}>{open ? 'Sembunyikan' : 'Lihat'} histori dokumen</button>
      {open && (
        <table style={{ ...tableStyle, marginTop: '6px' }}>
          <thead><tr><th style={headCell}>Waktu</th><th style={headCell}>Oleh</th><th style={headCell}>Aksi</th><th style={headCell}>Catatan</th></tr></thead>
          <tbody>
            {[...history].reverse().map((h, i) => (
              <tr key={i}><td style={cell}>{fmtTime(h.at)}</td><td style={cell}>{h.byName}</td><td style={cell}>{ACTION_LABEL[h.action] || h.action}</td><td style={cell}>{h.note || '-'}</td></tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

export const yearOf = (dateStr) => Number(String(dateStr || '').slice(0, 4)) || new Date().getFullYear();
export const todayISO = () => {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
};
