import React, { useState, useEffect, useMemo } from 'react';
import { api } from '../api';
import { ColumnChart, HBarChart, EmptyChart, monthLabel, monthLabelFull, rupiahFull, compact } from './charts';

const LOW_STOCK = 10; // stok <= angka ini dianggap menipis

const pad = (n) => String(n).padStart(2, '0');

// [{key:'2026-05'}, ... bulan berjalan] sebanyak n bulan
const lastMonths = (n) => {
  const now = new Date();
  const out = [];
  for (let i = n - 1; i >= 0; i--) {
    const d = new Date(now.getFullYear(), now.getMonth() - i, 1);
    out.push(`${d.getFullYear()}-${pad(d.getMonth() + 1)}`);
  }
  return out;
};

// Jumlahkan total & hitung dokumen per bulan (berdasar orderDate).
const byMonth = (docs, months) => {
  const acc = Object.fromEntries(months.map((m) => [m, { total: 0, count: 0 }]));
  docs.forEach((d) => {
    const k = String(d.orderDate || '').slice(0, 7);
    if (acc[k]) {
      acc[k].total += Number(d.total || 0);
      acc[k].count += 1;
    }
  });
  return months.map((k) => ({
    key: k,
    label: monthLabel(k),
    value: acc[k].total,
    count: acc[k].count,
    tip: `${monthLabelFull(k)}: ${rupiahFull(acc[k].total)} (${acc[k].count} dokumen)`,
  }));
};

const card = { background: '#fff', borderRadius: '8px', boxShadow: '0 2px 4px rgba(0,0,0,0.05)', padding: '16px 18px' };
const selectStyle = { padding: '4px 6px', fontSize: '12px' };

function Stat({ label, value, sub, color = '#222' }) {
  return (
    <div style={{ ...card, flex: '1 1 190px', padding: '14px 16px' }}>
      <div style={{ fontSize: '12px', color: '#777' }}>{label}</div>
      <div style={{ fontSize: '22px', fontWeight: 'bold', color, margin: '2px 0' }}>{value}</div>
      <div style={{ fontSize: '11px', color: '#999' }}>{sub}</div>
    </div>
  );
}

function ChartCard({ title, right, children, note }) {
  return (
    <div style={{ ...card, flex: '1 1 380px', minWidth: 0 }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '8px', gap: '8px' }}>
        <b style={{ color: '#333', fontSize: '15px' }}>{title}</b>
        {right}
      </div>
      {children}
      {note && <div style={{ fontSize: '11px', color: '#888', marginTop: '6px' }}>{note}</div>}
    </div>
  );
}

/**
 * Grafik di home dashboard: Sales Order, Purchase Order (total per bulan) dan Stok Produk.
 * Data diambil ulang setiap tab Dashboard diaktifkan. Tiap grafik hanya tampil bila role pengguna
 * memiliki menu terkait (sales-orders / purchase-orders / products) — diatur di modul Roles.
 */
export default function DashboardCharts({ menus = [], active }) {
  const [so, setSo] = useState({ data: [], error: false });
  const [po, setPo] = useState({ data: [], error: false });
  const [products, setProducts] = useState({ data: [], error: false });
  const [loading, setLoading] = useState(true);
  const [monthsCount, setMonthsCount] = useState(6);
  const [stockMode, setStockMode] = useState('low');
  const canSO = menus.includes('sales-orders');
  const canPO = menus.includes('purchase-orders');
  const canStock = menus.includes('products');
  const allowed = canSO || canPO || canStock;

  const load = async () => {
    setLoading(true);
    const none = Promise.resolve([]);
    const [s, p, pr] = await Promise.allSettled([
      canSO ? api.get('/sales-orders') : none,
      canPO ? api.get('/purchase-orders') : none,
      canStock ? api.get('/products') : none,
    ]);
    const pick = (r) => (r.status === 'fulfilled' ? { data: r.value, error: false } : { data: [], error: true });
    setSo(pick(s));
    setPo(pick(p));
    setProducts(pick(pr));
    setLoading(false);
  };

  useEffect(() => {
    if (allowed && active) load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [allowed, active, canSO, canPO, canStock]);

  const months = useMemo(() => lastMonths(monthsCount), [monthsCount]);
  const soSeries = useMemo(() => byMonth(so.data, months), [so.data, months]);
  // Hanya PO yang sudah menjadi komitmen (bukan draft/menunggu approval/ditolak/dibatalkan) yang dihitung.
  const poSeries = useMemo(
    () => byMonth(po.data.filter((o) => !['draft', 'pending_approval', 'revision', 'rejected', 'cancelled'].includes(o.status)), months),
    [po.data, months],
  );

  const stock = useMemo(() => {
    const list = products.data.map((p) => ({ name: p.name || '-', type: p.productType || 'Tanpa tipe', stock: Number(p.stock) || 0 }));
    if (stockMode === 'type') {
      const t = {};
      list.forEach((p) => { t[p.type] = (t[p.type] || 0) + p.stock; });
      return Object.entries(t)
        .sort((a, b) => b[1] - a[1])
        .slice(0, 10)
        .map(([name, value]) => ({ key: name, label: name, value, tip: `${name}: ${value.toLocaleString('id-ID')} unit`, color: '#1976d2' }));
    }
    const sorted = [...list].sort((a, b) => (stockMode === 'low' ? a.stock - b.stock : b.stock - a.stock)).slice(0, 10);
    return sorted.map((p, i) => ({
      key: `${p.name}-${i}`, label: p.name, value: p.stock,
      tip: `${p.name}: ${p.stock.toLocaleString('id-ID')} unit${p.stock <= LOW_STOCK ? ' (menipis)' : ''}`,
      color: p.stock <= LOW_STOCK ? '#d32f2f' : '#2e7d32',
    }));
  }, [products.data, stockMode]);

  if (!allowed) return null;

  const cur = months[months.length - 1];
  const soNow = soSeries.find((m) => m.key === cur);
  const poNow = poSeries.find((m) => m.key === cur);
  const totalStock = products.data.reduce((s, p) => s + (Number(p.stock) || 0), 0);
  const lowCount = products.data.filter((p) => (Number(p.stock) || 0) <= LOW_STOCK).length;

  const monthSelect = (
    <select value={monthsCount} onChange={(e) => setMonthsCount(Number(e.target.value))} style={selectStyle} aria-label="Rentang bulan">
      <option value={6}>6 bulan</option>
      <option value={12}>12 bulan</option>
    </select>
  );

  const monthChart = (res, series, color, label) => {
    if (res.error) return <EmptyChart text={`Gagal memuat data ${label}.`} />;
    if (loading && res.data.length === 0) return <EmptyChart text="Memuat..." />;
    if (series.every((s) => s.value === 0)) return <EmptyChart text={`Belum ada ${label} pada ${monthsCount} bulan terakhir.`} />;
    return <ColumnChart data={series} color={color} testId={`chart-${label}`} />;
  };

  return (
<div style={{ marginTop: '20px' }} data-testid="dashboard-charts">
  <div style={{ display: 'flex', alignItems: 'center', marginBottom: '12px' }}>
    <h3 style={{ margin: 0, color: '#000000' }}>Ringkasan</h3>
    <button
      onClick={load}
      disabled={loading}
      style={{
        marginLeft: 'auto',
        padding: '5px 10px',
        fontSize: '12px',
        color: '#000000',
        cursor: 'pointer',
        border: '1px solid #ccc',
        background: '#0000',
        borderRadius: '4px',
      }}
    >
      {loading ? 'Memuat...' : '🔄 Muat ulang'}
    </button>
  </div>

      <div style={{ display: 'flex', flexWrap: 'wrap', gap: '14px', marginBottom: '14px' }}>
        {canSO && <Stat label="Penjualan bulan ini (SO)" value={rupiahFull(soNow?.value)} sub={`${soNow?.count || 0} Sales Order`} color="#d32f2f" />}
        {canPO && <Stat label="Pembelian bulan ini (PO)" value={rupiahFull(poNow?.value)} sub={`${poNow?.count || 0} Purchase Order`} color="#1976d2" />}
        {canStock && <Stat label="Total stok produk" value={totalStock.toLocaleString('id-ID')} sub={`${products.data.length} produk`} />}
        {canStock && <Stat label={`Stok menipis (≤ ${LOW_STOCK})`} value={lowCount} sub="produk perlu restock" color={lowCount > 0 ? '#d32f2f' : '#2e7d32'} />}
      </div>

      {(canSO || canPO) && (
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: '14px', marginBottom: '14px' }}>
          {canSO && (
            <ChartCard title="🛒 Sales Order per Bulan" right={monthSelect} note="Total nilai SO (termasuk pajak) menurut tanggal SO.">
              {monthChart(so, soSeries, '#d32f2f', 'SO')}
            </ChartCard>
          )}
          {canPO && (
            <ChartCard title="🧾 Purchase Order per Bulan" right={monthSelect} note="Total nilai PO (termasuk pajak) menurut tanggal PO.">
              {monthChart(po, poSeries, '#1976d2', 'PO')}
            </ChartCard>
          )}
        </div>
      )}

      {canStock && (
      <ChartCard
        title="📦 Stok Produk"
        right={
          <select value={stockMode} onChange={(e) => setStockMode(e.target.value)} style={selectStyle} aria-label="Mode stok">
            <option value="low">10 stok terendah</option>
            <option value="high">10 stok tertinggi</option>
            <option value="type">Total per tipe produk</option>
          </select>
        }
        note={stockMode === 'type' ? 'Jumlah unit stok dijumlahkan per tipe produk.' : `Merah = stok ≤ ${LOW_STOCK} unit (menipis), hijau = aman.`}
      >
        {products.error ? <EmptyChart text="Gagal memuat data produk." /> : stock.length === 0 ? <EmptyChart text="Belum ada produk." /> : <div style={{ maxWidth: '760px', margin: '0 auto' }}><HBarChart data={stock} testId="chart-stock" format={compact} /></div>}
      </ChartCard>
      )}
    </div>
  );
}
