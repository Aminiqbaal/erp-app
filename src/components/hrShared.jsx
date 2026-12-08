import React from 'react';

export const rupiah = (n) => `Rp ${Number(n || 0).toLocaleString('id-ID', { maximumFractionDigits: 2 })}`;

// 'YYYY-MM-DD' -> '21 Okt 2026' (tanpa konversi zona waktu)
export const fmtDate = (s) => {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(s || '');
  if (!m) return s || '-';
  return new Date(+m[1], +m[2] - 1, +m[3]).toLocaleDateString('id-ID', { day: 'numeric', month: 'short', year: 'numeric' });
};

const pad = (n) => String(n).padStart(2, '0');
export const todayStr = () => {
  const d = new Date();
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
};

// Hari kerja Senin-Jumat dari start s.d. end (inklusif) — aturan sama dengan backend.
export const countWeekdays = (start, end) => {
  const a = /^(\d{4})-(\d{2})-(\d{2})$/.exec(start || '');
  const b = /^(\d{4})-(\d{2})-(\d{2})$/.exec(end || '');
  if (!a || !b) return 0;
  const s = new Date(+a[1], +a[2] - 1, +a[3]);
  const e = new Date(+b[1], +b[2] - 1, +b[3]);
  let n = 0;
  for (let d = new Date(s); d <= e; d.setDate(d.getDate() + 1)) {
    if (d.getDay() !== 0 && d.getDay() !== 6) n++;
  }
  return n;
};

const STATUS = {
  pending: { label: 'Menunggu', bg: '#fff3cd', fg: '#856404' },
  approved: { label: 'Disetujui', bg: '#d4edda', fg: '#155724' },
  rejected: { label: 'Ditolak', bg: '#f8d7da', fg: '#721c24' },
  cancelled: { label: 'Dibatalkan', bg: '#e2e3e5', fg: '#383d41' },
  lunas: { label: 'Lunas', bg: '#cce5ff', fg: '#004085' },
  draft: { label: 'Draft', bg: '#fff3cd', fg: '#856404' },
  final: { label: 'Final', bg: '#d4edda', fg: '#155724' },
  submitted: { label: 'Diajukan', bg: '#fff3cd', fg: '#856404' },
  validated: { label: 'Divalidasi HR', bg: '#d1ecf1', fg: '#0c5460' },
  paid: { label: 'Dibayar', bg: '#cce5ff', fg: '#004085' },
  closed: { label: 'Ditutup', bg: '#d4edda', fg: '#155724' },
  pending_approval: { label: 'Menunggu persetujuan', bg: '#fff3cd', fg: '#856404' },
  active: { label: 'Aktif', bg: '#d4edda', fg: '#155724' },
  inactive: { label: 'Nonaktif', bg: '#e2e3e5', fg: '#383d41' },
  published: { label: 'Dipublikasikan', bg: '#d4edda', fg: '#155724' },
  in_progress: { label: 'Berjalan', bg: '#fff3cd', fg: '#856404' },
  completed: { label: 'Selesai', bg: '#d4edda', fg: '#155724' },
  hired: { label: 'Direkrut', bg: '#cce5ff', fg: '#004085' },
  declined: { label: 'Menolak tawaran', bg: '#f8d7da', fg: '#721c24' },
  late: { label: 'Terlambat', bg: '#fff3cd', fg: '#856404' },
  present: { label: 'Hadir', bg: '#d4edda', fg: '#155724' },
};

export function StatusBadge({ status }) {
  const s = STATUS[status] || { label: status, bg: '#eee', fg: '#333' };
  return (
    <span style={{ background: s.bg, color: s.fg, padding: '3px 9px', borderRadius: '10px', fontSize: '12px', fontWeight: 'bold', whiteSpace: 'nowrap' }}>
      {s.label}
    </span>
  );
}

// Catatan keputusan Manager di bawah status.
export function DecisionInfo({ item }) {
  if (!item.decidedByName && !item.decisionNote) return null;
  return (
    <div style={{ fontSize: '11px', color: '#666', marginTop: '3px', maxWidth: '220px' }}>
      {item.decidedByName ? `oleh ${item.decidedByName}` : ''}
      {item.decisionNote ? ` — “${item.decisionNote}”` : ''}
    </div>
  );
}

export const btn = (bg, fg = '#fff') => ({ background: bg, color: fg, border: 'none', padding: '5px 9px', cursor: 'pointer', borderRadius: '3px', marginRight: '5px' });

export const inputStyle = { width: '100%', padding: '8px', boxSizing: 'border-box' };

export const monthNow = () => todayStr().slice(0, 7);

export function TabBar({ tabs, value, onChange }) {
  return (
    <div style={{ borderBottom: '1px solid #ddd', marginBottom: '16px', display: 'flex', flexWrap: 'wrap' }}>
      {tabs.map(([id, label]) => (
        <button
          key={id}
          data-testid={`tab-${id}`}
          onClick={() => onChange(id)}
          style={{ padding: '8px 14px', border: 'none', borderBottom: value === id ? '3px solid #d32f2f' : '3px solid transparent', background: 'transparent', cursor: 'pointer', fontWeight: value === id ? 'bold' : 'normal', color: value === id ? '#d32f2f' : '#333' }}
        >
          {label}
        </button>
      ))}
    </div>
  );
}

export function Field({ label, children, basis = '31%' }) {
  return (
    <div style={{ flexBasis: basis, flexGrow: 1, minWidth: '150px' }}>
      <label style={{ display: 'block', marginBottom: '4px', fontSize: '13px' }}><b>{label}</b></label>
      {children}
    </div>
  );
}

export const panel = { background: '#f9f9f9', padding: '18px', borderRadius: '8px', border: '1px solid #ddd', margin: '12px 0 18px' };
export const th = { background: '#eee' };

export const normRole = (r) => String(r || '').trim().toLowerCase().replace(/[\s-]+/g, '_');
export const isHRRole = (r) => r === 'admin' || r === 'super_admin';
export const isApproverRole = (r) => r === 'manager' || r === 'super_admin';

// Unduh baris sebagai CSV (UTF-8 + BOM agar Excel membaca benar).
export function downloadCsv(filename, rows) {
  const esc = (v) => {
    const s = v === null || v === undefined ? '' : String(v);
    return /[",\n;]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
  };
  const text = '\ufeff' + rows.map((r) => r.map(esc).join(',')).join('\r\n');
  const url = URL.createObjectURL(new Blob([text], { type: 'text/csv;charset=utf-8' }));
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export const hm = (min) => `${Math.floor((min || 0) / 60)}j ${String((min || 0) % 60).padStart(2, '0')}m`;

/** Editor daftar komponen bernilai (tunjangan/potongan): [{name, amount}] */
export function LinesEditor({ title, lines, onChange, disabled }) {
  const set = (i, patch) => onChange(lines.map((l, j) => (j === i ? { ...l, ...patch } : l)));
  return (
    <div style={{ flexBasis: '48%', flexGrow: 1, minWidth: '260px' }}>
      <b style={{ fontSize: '13px' }}>{title}</b>
      {lines.map((l, i) => (
        <div key={i} style={{ display: 'flex', gap: '6px', marginTop: '5px' }}>
          <input placeholder="Nama komponen" value={l.name} disabled={disabled} onChange={(e) => set(i, { name: e.target.value })} style={{ ...inputStyle, flex: 2 }} />
          <input type="number" min="0" placeholder="Nominal" value={l.amount} disabled={disabled} onChange={(e) => set(i, { amount: e.target.value })} style={{ ...inputStyle, flex: 1 }} />
          {!disabled && <button type="button" onClick={() => onChange(lines.filter((_, j) => j !== i))} style={btn('#dc3545')}>✕</button>}
        </div>
      ))}
      {!disabled && <button type="button" onClick={() => onChange([...lines, { name: '', amount: '' }])} style={{ ...btn('#6c757d'), marginTop: '6px' }}>+ Tambah</button>}
    </div>
  );
}
