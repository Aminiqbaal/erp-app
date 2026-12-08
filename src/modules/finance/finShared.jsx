import React from 'react';
import { useData } from '../procurement/procShared';

export const num = (v) => (v === '' || v === null || v === undefined ? 0 : Number(v));
export const rp = (v) => `Rp ${Number(v || 0).toLocaleString('id-ID', { minimumFractionDigits: 0, maximumFractionDigits: 2 })}`;
export const fmtN = (v) => Number(v || 0).toLocaleString('id-ID', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
export const MGR = ['manager', 'admin', 'super_admin'];
export const ADMIN = ['admin', 'super_admin'];
export const monthStart = () => { const d = new Date(); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-01`; };
export const yearStart = () => `${new Date().getFullYear()}-01-01`;
export const daysFromNow = (n) => { const d = new Date(); d.setDate(d.getDate() + n); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; };
export const TYPE_LABEL = { asset: 'Aset', liability: 'Kewajiban', equity: 'Ekuitas', revenue: 'Pendapatan', expense: 'Beban' };

// Daftar akun aktif untuk pilihan <select>.
export function useAccounts() {
  const q = useData('/finance/accounts');
  return { ...q, active: q.data.filter((a) => a.active !== false) };
}

export function AccountSelect({ value, onChange, accounts, types, testid, style }) {
  const list = types ? accounts.filter((a) => types.includes(a.type)) : accounts;
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)} style={{ padding: '5px', minWidth: '210px', ...style }} data-testid={testid}>
      <option value="">— pilih akun —</option>
      {list.map((a) => <option key={a.code} value={a.code}>{a.code} — {a.name}</option>)}
    </select>
  );
}

export function RangeBar({ from, to, setFrom, setTo, onLoad, label = 'Tampilkan', children, testid }) {
  return (
    <div style={{ display: 'flex', gap: '10px', alignItems: 'flex-end', marginBottom: '10px', flexWrap: 'wrap' }}>
      <label style={{ fontSize: '12px', color: '#555' }}>Dari<br /><input type="date" value={from} onChange={(e) => setFrom(e.target.value)} style={{ padding: '6px' }} data-testid={testid ? `${testid}-from` : undefined} /></label>
      <label style={{ fontSize: '12px', color: '#555' }}>Sampai<br /><input type="date" value={to} onChange={(e) => setTo(e.target.value)} style={{ padding: '6px' }} data-testid={testid ? `${testid}-to` : undefined} /></label>
      {children}
      <button onClick={onLoad} style={{ padding: '7px 14px', background: '#17a2b8', color: '#fff', border: 'none', borderRadius: '4px', cursor: 'pointer' }} data-testid={testid ? `${testid}-load` : undefined}>{label}</button>
    </div>
  );
}
