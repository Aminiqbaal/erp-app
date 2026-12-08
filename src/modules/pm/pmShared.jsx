import React from 'react';
import { api } from '../../api';
import { useData, btn, rupiah, inputStyle } from '../procurement/procShared';
import { todayStr, addDaysStr, askNote, pctTxt, Kpi } from '../crm/crmShared';

export { api, btn, rupiah, inputStyle, todayStr, addDaysStr, askNote, pctTxt, Kpi };

const C = { g: ['#d4edda', '#155724'], r: ['#f8d7da', '#721c24'], y: ['#fff3cd', '#856404'], b: ['#cce5ff', '#004085'], x: ['#e2e3e5', '#383d41'], t: ['#d1ecf1', '#0c5460'] };
const BADGE = {
  draft: ['Draft', C.x], pending_approval: ['Menunggu approval', C.y], approved: ['Disetujui', C.g], planning: ['Perencanaan', C.b], plan_review: ['Tinjauan stakeholder', C.y], active: ['Aktif', C.t],
  completed: ['Selesai', C.g], rejected: ['Ditolak', C.r], revision: ['Perlu revisi', C.y], cancelled: ['Dibatalkan', C.x], applied: ['Diterapkan', C.g], none: ['Belum disusun', C.x],
  todo: ['To do', C.x], in_progress: ['Berjalan', C.t], blocked: ['Terhambat', C.r], review: ['Menunggu verifikasi', C.y], done: ['Selesai', C.g],
  pending: ['Menunggu', C.x], achieved: ['Tercapai', C.g], submitted: ['Menunggu verifikasi', C.y], verified: ['Terverifikasi', C.g],
  open: ['Terbuka', C.b], mitigating: ['Ditangani', C.t], resolved: ['Teratasi', C.g], closed: ['Ditutup', C.x],
  green: ['Hijau', C.g], amber: ['Kuning', C.y], red: ['Merah', C.r], low: ['Rendah', C.g], medium: ['Sedang', C.y], high: ['Tinggi', C.r], critical: ['Kritis', C.r], normal: ['Normal', C.b],
};
export function PmBadge({ status }) {
  const [label, [bg, fg]] = BADGE[status] || [status || '-', C.x];
  return <span style={{ background: bg, color: fg, padding: '3px 9px', borderRadius: '10px', fontSize: '12px', fontWeight: 'bold', whiteSpace: 'nowrap' }}>{label}</span>;
}
export const Rag = ({ value }) => {
  const col = { green: '#28a745', amber: '#ffc107', red: '#dc3545' }[value] || '#adb5bd';
  return <span title={value} style={{ display: 'inline-block', width: '14px', height: '14px', borderRadius: '50%', background: col, verticalAlign: 'middle' }} data-rag={value} />;
};

export const COST_CAT = { labor: 'Tenaga kerja', material: 'Material', service: 'Jasa', overhead: 'Overhead', travel: 'Perjalanan', other: 'Lainnya', contingency: 'Kontingensi' };
export const PRIORITY = { low: 'Rendah', normal: 'Normal', high: 'Tinggi', critical: 'Kritis' };
export const REV_METHOD = { percent_complete: 'Persentase penyelesaian', milestone: 'Milestone tercapai', invoiced: 'Invoice ditagihkan' };
export const idx = (v) => (v === undefined || v === null || v === 0 ? '-' : Number(v).toFixed(2));

/** Pilihan proyek (otomatis memilih yang pertama bila tersedia). */
export function ProjectPicker({ value, onChange, statuses, label = 'Proyek', testid = 'project-picker' }) {
  const { data: projects } = useData('/pm/projects');
  const list = projects.filter((p) => !statuses || statuses.includes(p.status));
  React.useEffect(() => { if (!value && list.length > 0) onChange(list[0].id, list[0]); }, [list.length]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <div style={{ margin: '8px 0' }}>
      <label style={{ fontSize: '13px', fontWeight: 'bold', marginRight: '8px' }}>{label}</label>
      <select value={value || ''} onChange={(e) => onChange(e.target.value, list.find((p) => p.id === e.target.value))} style={{ ...inputStyle, width: '420px', display: 'inline-block' }} data-testid={testid}>
        <option value="">— pilih proyek —</option>
        {list.map((p) => <option key={p.id} value={p.id}>{p.projectNumber} — {p.name} ({(BADGE[p.status] || [p.status])[0]})</option>)}
      </select>
    </div>
  );
}

/** Gantt sederhana: batang jadwal + overlay baseline. */
export function Gantt({ tasks, start, end }) {
  const total = Math.max(1, (new Date(end) - new Date(start)) / 86400000 + 1);
  const pos = (d) => Math.min(100, Math.max(0, ((new Date(d) - new Date(start)) / 86400000) / total * 100));
  const w = (a, b) => Math.max(0.8, ((new Date(b) - new Date(a)) / 86400000 + 1) / total * 100);
  const today = todayStr();
  return (
    <div style={{ overflowX: 'auto', fontSize: '12px' }} data-testid="gantt">
      <div style={{ minWidth: '720px' }}>
        {tasks.map((t) => (
          <div key={t.id} style={{ display: 'flex', alignItems: 'center', borderBottom: '1px solid #f0f0f0', padding: '2px 0' }}>
            <div style={{ width: '230px', flex: '0 0 230px', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }} title={t.name}><b>{t.wbsCode}</b> {t.name}</div>
            <div style={{ position: 'relative', flex: 1, height: '16px', background: '#f6f7f9' }}>
              {t.baseline && <div style={{ position: 'absolute', left: `${pos(t.baseline.startDate)}%`, width: `${w(t.baseline.startDate, t.baseline.endDate)}%`, top: '11px', height: '4px', background: '#adb5bd' }} title="baseline" />}
              <div style={{ position: 'absolute', left: `${pos(t.startDate)}%`, width: `${w(t.startDate, t.endDate)}%`, top: '1px', height: '10px', background: t.late ? '#dc3545' : t.status === 'done' ? '#28a745' : '#17a2b8', borderRadius: '2px' }} title={`${t.startDate} – ${t.endDate}`}>
                <div style={{ width: `${t.verifiedPct || 0}%`, height: '100%', background: 'rgba(0,0,0,.28)' }} />
              </div>
              {today >= start && today <= end && <div style={{ position: 'absolute', left: `${pos(today)}%`, top: 0, bottom: 0, width: '1px', background: '#d32f2f' }} />}
            </div>
          </div>
        ))}
        <div style={{ display: 'flex', fontSize: '11px', color: '#777', marginTop: '4px' }}><div style={{ width: '230px' }} /><div style={{ flex: 1, display: 'flex', justifyContent: 'space-between' }}><span>{start}</span><span>garis merah = hari ini · garis abu = baseline</span><span>{end}</span></div></div>
      </div>
    </div>
  );
}

export function printHtml(title, bodyHtml) {
  const w = window.open('', '_blank');
  if (!w) return;
  w.document.write(`<html><head><title>${title}</title><style>body{font-family:Arial,sans-serif;font-size:13px;padding:24px}table{border-collapse:collapse;width:100%;margin:8px 0}td,th{border:1px solid #999;padding:4px 6px;text-align:left}h1{font-size:20px}h2{font-size:15px;margin-top:18px}</style></head><body>${bodyHtml}</body></html>`);
  w.document.close();
  w.focus();
  w.print();
}
export const esc = (s) => String(s ?? '').replace(/[&<>]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' }[c]));
