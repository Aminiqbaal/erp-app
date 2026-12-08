import React from 'react';
import { api } from '../../api';
import { useData, btn, rupiah } from '../procurement/procShared';

const C = { g: ['#d4edda', '#155724'], r: ['#f8d7da', '#721c24'], y: ['#fff3cd', '#856404'], b: ['#cce5ff', '#004085'], x: ['#e2e3e5', '#383d41'], t: ['#d1ecf1', '#0c5460'] };
const BADGE = {
  new: ['Baru', C.b], contacted: ['Dihubungi', C.t], qualified: ['Qualified', C.g], unqualified: ['Tidak qualified', C.r], nurturing: ['Ditunda (nurturing)', C.y], converted: ['Jadi peluang', C.g], closed: ['Ditutup', C.x],
  open: ['Terbuka', C.b], won: ['Won', C.g], lost: ['Lost', C.r],
  investigating: ['Diinvestigasi', C.t], escalated: ['Eskalasi', C.r], solution_provided: ['Solusi disampaikan', C.y], resolved: ['Terselesaikan', C.g],
  draft: ['Draft', C.x], pending_approval: ['Menunggu approval', C.y], approved: ['Disetujui', C.g], running: ['Berjalan', C.t], completed: ['Selesai', C.g], rejected: ['Ditolak', C.r], revision: ['Perlu revisi', C.y], cancelled: ['Dibatalkan', C.x],
  planned: ['Direncanakan', C.b], in_progress: ['Berjalan', C.t], done: ['Selesai', C.g],
  high: ['Tinggi', C.r], medium: ['Sedang', C.y], low: ['Rendah', C.g], urgent: ['Urgent', C.r], normal: ['Normal', C.b],
  met: ['SLA terpenuhi', C.g], breached: ['SLA terlewat', C.r], at_risk: ['Hampir lewat', C.y], ok: ['Dalam SLA', C.b],
  pending: ['Belum dihubungi', C.x], responded: ['Merespons', C.t], opted_out: ['Menolak', C.r],
};
export function CrmBadge({ status }) {
  const [label, [bg, fg]] = BADGE[status] || [status || '-', C.x];
  return <span style={{ background: bg, color: fg, padding: '3px 9px', borderRadius: '10px', fontSize: '12px', fontWeight: 'bold', whiteSpace: 'nowrap' }}>{label}</span>;
}

export const SOURCE = { website: 'Website', campaign: 'Kampanye', referral: 'Referral', sales: 'Aktivitas sales', event: 'Event', other: 'Lainnya' };
export const CHANNEL = { call: 'Telepon', email: 'Email', meeting: 'Pertemuan', whatsapp: 'WhatsApp', visit: 'Kunjungan', other: 'Lainnya', phone: 'Telepon', web: 'Web' };
export const STAGE = { prospecting: 'Prospecting', qualification: 'Qualification', proposal: 'Proposal', negotiation: 'Negotiation', won: 'Won' };
export const STAGES = ['prospecting', 'qualification', 'proposal', 'negotiation'];
export const CATEGORY = { product_quality: 'Kualitas produk', delivery: 'Pengiriman', billing: 'Penagihan', service: 'Layanan', other: 'Lainnya' };
export const PRIORITY = { low: 'Rendah', normal: 'Normal', high: 'Tinggi', urgent: 'Urgent' };
export const ROOT_CAUSE = { product_defect: 'Cacat produk', packaging: 'Pengemasan', shipping_delay: 'Keterlambatan kirim', wrong_item: 'Salah barang', billing_error: 'Kesalahan tagihan', service_attitude: 'Sikap layanan', system: 'Sistem', customer_issue: 'Faktor pelanggan', other: 'Lainnya' };
export const LOST_REASON = { price: 'Harga', competitor: 'Kalah dari kompetitor', timing: 'Waktu tidak tepat', budget: 'Anggaran', no_response: 'Tidak ada respons', requirement: 'Kebutuhan tidak sesuai', other: 'Lainnya' };
export const PROGRAM = { discount: 'Diskon / promo', service_visit: 'Kunjungan layanan', loyalty: 'Program loyalitas', bundle: 'Paket bundling', call: 'Telepon retensi', other: 'Lainnya' };

export const pctTxt = (v) => (v === undefined || v === null ? '-' : `${Number(v).toLocaleString('id-ID', { maximumFractionDigits: 1 })}%`);

export function Kpi({ label, value, sub, testid, tone }) {
  return (
    <div style={{ flex: '1 1 170px', border: '1px solid #ddd', borderRadius: '8px', padding: '10px 14px', background: tone || '#fff' }} data-testid={testid}>
      <div style={{ fontSize: '12px', color: '#777' }}>{label}</div>
      <div style={{ fontSize: '18px', fontWeight: 'bold' }}>{value}</div>
      {sub ? <div style={{ fontSize: '11px', color: '#777' }}>{sub}</div> : null}
    </div>
  );
}

/** Daftar nama sales/PIC untuk dipilih: dari data lead & peluang yang sudah ada, ditambah input bebas. */
export function useOwners(extra = []) {
  const { data: leads } = useData('/crm/leads');
  const { data: opps } = useData('/crm/opportunities');
  const set = new Set(extra.filter(Boolean));
  leads.forEach((l) => l.ownerName && set.add(l.ownerName));
  opps.forEach((o) => o.ownerName && set.add(o.ownerName));
  return [...set].sort();
}

export const addDaysStr = (d, n) => { const t = new Date(`${d}T00:00:00`); t.setDate(t.getDate() + n); return `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, '0')}-${String(t.getDate()).padStart(2, '0')}`; };
export const todayStr = () => { const d = new Date(); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; };
export { api, btn, rupiah };

/** Pesan pop-up kecil untuk aksi bercatatan wajib. */
export const askNote = (text, required = true) => {
  const v = window.prompt(text, '');
  if (v === null) return null;
  if (required && !v.trim()) return null;
  return v.trim();
};
