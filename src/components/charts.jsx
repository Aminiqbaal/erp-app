import React from 'react';

// Grafik SVG ringan (tanpa dependency). Semua ukuran memakai viewBox sehingga responsif.

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'Mei', 'Jun', 'Jul', 'Agu', 'Sep', 'Okt', 'Nov', 'Des'];
export const monthLabel = (key, withYear = true) => {
  const [y, m] = key.split('-');
  return withYear ? `${MONTHS[+m - 1]} ${y.slice(2)}` : MONTHS[+m - 1];
};
export const monthLabelFull = (key) => {
  const [y, m] = key.split('-');
  return `${MONTHS[+m - 1]} ${y}`;
};

export const rupiahFull = (n) => `Rp ${Number(n || 0).toLocaleString('id-ID', { maximumFractionDigits: 0 })}`;

// 1.250.000 -> "1,25 jt"; 3.400 -> "3,4 rb"
export const compact = (n) => {
  const v = Number(n || 0);
  const abs = Math.abs(v);
  const f = (x, unit) => `${(Math.round(x * 100) / 100).toLocaleString('id-ID')} ${unit}`;
  if (abs >= 1e12) return f(v / 1e12, 'T');
  if (abs >= 1e9) return f(v / 1e9, 'M');
  if (abs >= 1e6) return f(v / 1e6, 'jt');
  if (abs >= 1e3) return f(v / 1e3, 'rb');
  return String(Math.round(v * 100) / 100);
};

// Batas atas sumbu dengan 4 interval yang bulat (mis. 6 → 12 → 18 → 24 jt, bukan 6,25 → 12,5 → ...).
// integer=true: langkah minimal 1 (untuk hitungan unit/stok).
export const niceMax = (max, integer = false) => {
  if (!(max > 0)) return integer ? 4 : 1;
  const raw = max / 4;
  const p = Math.pow(10, Math.floor(Math.log10(raw)));
  const n = raw / p;
  const step = [1, 2, 2.5, 3, 4, 5, 6, 8, 10].find((c) => n <= c + 1e-9) * p;
  return 4 * (integer ? Math.max(1, Math.ceil(step)) : step);
};

const TXT = '#555';
const GRID = '#e6e6e6';

/**
 * Grafik batang vertikal.
 * data: [{ key, label, value, tip }]  format: fungsi untuk label nilai & sumbu
 */
export function ColumnChart({ data, color = '#d32f2f', highlightLast = true, format = compact, testId }) {
  const W = 520, H = 250, ml = 54, mr = 12, mt = 20, mb = 30;
  const pw = W - ml - mr, ph = H - mt - mb;
  const max = niceMax(Math.max(0, ...data.map((d) => d.value)));
  const y = (v) => mt + ph - (v / max) * ph;
  const slot = pw / Math.max(data.length, 1);
  const bw = Math.min(42, slot * 0.62);
  const ticks = [0, 1, 2, 3, 4].map((i) => (max * i) / 4);

  return (
    <svg viewBox={`0 0 ${W} ${H}`} width="100%" role="img" data-testid={testId} style={{ display: 'block' }}>
      {ticks.map((t) => (
        <g key={t}>
          <line x1={ml} x2={W - mr} y1={y(t)} y2={y(t)} stroke={GRID} />
          <text x={ml - 6} y={y(t) + 3} fontSize="10" fill={TXT} textAnchor="end">{format(t)}</text>
        </g>
      ))}
      {data.map((d, i) => {
        const x = ml + slot * i + (slot - bw) / 2;
        const h = (d.value / max) * ph;
        const last = highlightLast && i === data.length - 1;
        return (
          <g key={d.key} data-testid={`${testId}-bar`} data-value={d.value}>
            <title>{d.tip}</title>
            <rect x={x} y={y(d.value)} width={bw} height={Math.max(h, d.value > 0 ? 1 : 0)} rx="3" fill={color} opacity={last ? 1 : 0.55} />
            {d.value > 0 && <text x={x + bw / 2} y={y(d.value) - 5} fontSize="9.5" fill="#333" textAnchor="middle" fontWeight={last ? 'bold' : 'normal'}>{format(d.value)}</text>}
            <text x={x + bw / 2} y={H - 10} fontSize="9.5" fill={TXT} textAnchor="middle">{d.label}</text>
          </g>
        );
      })}
    </svg>
  );
}

/**
 * Grafik batang horizontal (untuk daftar bernama, mis. stok per produk).
 * data: [{ key, label, value, tip, color }]
 */
export function HBarChart({ data, format = (v) => v.toLocaleString('id-ID'), testId }) {
  const rowH = 26, W = 520, ml = 150, mr = 52, mt = 6, mb = 20;
  const H = mt + mb + data.length * rowH;
  const pw = W - ml - mr;
  const max = niceMax(Math.max(0, ...data.map((d) => d.value)), true);
  const x = (v) => ml + (v / max) * pw;
  const cut = (s) => (s.length > 24 ? `${s.slice(0, 23)}…` : s);
  const ticks = [0, 1, 2, 3, 4].map((i) => (max * i) / 4);

  return (
    <svg viewBox={`0 0 ${W} ${H}`} width="100%" role="img" data-testid={testId} style={{ display: 'block' }}>
      {ticks.map((t) => (
        <g key={t}>
          <line x1={x(t)} x2={x(t)} y1={mt} y2={H - mb} stroke={GRID} />
          <text x={x(t)} y={H - 6} fontSize="10" fill={TXT} textAnchor="middle">{format(t)}</text>
        </g>
      ))}
      {data.map((d, i) => {
        const yy = mt + i * rowH;
        const w = Math.max(x(d.value) - ml, d.value > 0 ? 1 : 0);
        return (
          <g key={d.key} data-testid={`${testId}-bar`} data-value={d.value}>
            <title>{d.tip}</title>
            <text x={ml - 8} y={yy + rowH / 2 + 3} fontSize="10.5" fill="#333" textAnchor="end">{cut(d.label)}</text>
            <rect x={ml} y={yy + 4} width={w} height={rowH - 9} rx="3" fill={d.color || '#1976d2'} />
            <text x={ml + w + 5} y={yy + rowH / 2 + 3} fontSize="10.5" fill="#333" fontWeight="bold">{format(d.value)}</text>
          </g>
        );
      })}
    </svg>
  );
}

export function EmptyChart({ text = 'Belum ada data.' }) {
  return <div style={{ height: '160px', display: 'flex', alignItems: 'center', justifyContent: 'center', color: '#999', fontSize: '13px' }}>{text}</div>;
}
